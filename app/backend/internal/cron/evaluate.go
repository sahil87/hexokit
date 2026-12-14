package cron

import (
	"fmt"
	"slices"
	"time"

	"hexokit/internal/tmux"
)

// Diagnostic is a structured skip/suppression note — never an error. Ticks and
// loads surface these (and log them at debug level); nothing about a
// diagnostic aborts evaluation.
type Diagnostic struct {
	Server  string
	EntryID string
	Reason  string
	Detail  string
}

// Diagnostic reasons for one-shots: DiagOnceSpent marks one skipped because
// its fire is already logged, DiagOnceRemoveFailed a spent one the tick could
// not remove (it retries on the next tick).
const (
	DiagOnceSpent        = "once-spent"
	DiagOnceRemoveFailed = "once-remove-failed"
	// DiagOnceHistoryUnreadable marks a one-shot held back because the
	// delivery log could not be read: whether it has already fired is unknown.
	DiagOnceHistoryUnreadable = "once-history-unreadable"
	// DiagLogUnreadable marks a server whose delivery log exists but could not
	// be read this tick.
	DiagLogUnreadable = "log-unreadable"
	// DiagEventsUnreadable marks subscriptions held while their server event file cannot be read.
	DiagEventsUnreadable = "events-unreadable"
)

// FireReason is why a fire is due: the schedule predicate, the wake edge, or a
// trigger marker (TriggerFireReason).
type FireReason string

const (
	FireSchedule FireReason = "schedule"
	FireWake     FireReason = "wake"
)

// TriggerFireReason is the fire reason of a loop fire caused by a trigger
// marker: `trigger:<marker reason>`.
func TriggerFireReason(reason string) FireReason {
	return FireReason(TriggerReasonPrefix + reason)
}

// EventFireReason is the reason for a fire caused by a durable event.
func EventFireReason(kind EventKind) FireReason {
	return FireReason("event:" + string(kind))
}

// TargetFacts describes one entry's resolved target or pending operator-loop
// deadline. Unresolved carries a resolution failure that blocks target delivery.
type TargetFacts struct {
	PaneID string
	// Only role targets carry an enumerated window and its pane count.
	WindowID    string
	WindowPanes int
	// AgentState and StateEpoch are the target pane's reconciled
	// @rk_pane_agent_state read — StateEpoch is the backoff anchor input (the
	// raw idle epoch joined against the delivery log).
	AgentState tmux.AgentState
	StateEpoch int64
	Unresolved string
	// LoopRecheckAt is the pending idle-floor crossing for loop projections.
	LoopRecheckAt time.Time
}

// Resolved reports whether the target resolved to a live pane.
func (f TargetFacts) Resolved() bool { return f.Unresolved == "" }

// Fire is one due delivery: the entry, the resolved reason, and the resolved
// target pane.
type Fire struct {
	Server string
	Entry  Entry
	Reason FireReason
	PaneID string
	// Rung is the backoff ladder rung being fired (0 for wake fires and
	// other schedules).
	Rung int
	// DueAt is the schedule point or the original observation time of a
	// held wake. The deliverer measures its hold bound from this time.
	DueAt time.Time
	At    time.Time
	Event *Event
	// IdleFor is set on fires classified as stale.
	IdleFor time.Duration
	// Non-zero when an agent-state wake contributed to this fire, even
	// if the schedule won the reason. Held delivery preserves this wake.
	wakeDueAt time.Time
}

// TargetServer returns the tmux server for delivery or respawn.
func (f Fire) TargetServer() string { return f.Entry.Target.ServerOr(f.Server) }

// EvalInput is everything the stateless evaluator needs, all disk-derivable:
// the server's entries, per-entry resolved target facts, the server agent-state
// map (pane id → state; each wake_on entry fingerprints its own view of it),
// the parsed delivery log, the previous wake cursor, and now.
type EvalInput struct {
	Server  string
	Now     time.Time
	Entries []Entry
	Facts   map[string]TargetFacts
	States  map[string]string
	Log     []LogLine
	Cursor  WakeCursor
	// RunPanes is the set of pane ids inside operator-run windows. A loop
	// entry's wake fingerprint excludes them so the run's own agent going idle
	// or vanishing never wakes the loop that launched it.
	RunPanes map[string]bool
	// RunInFlight reports a live operator-run window on the server: a loop
	// entry does not fire while its run is going (the runner's own busy gate
	// stays as the race backstop).
	RunInFlight bool
	// LoopRecheckAt caps the loop's next scheduled check when non-zero.
	LoopRecheckAt time.Time
	// LogUnreadable reports that the delivery log exists but could not be read,
	// so Log is empty for want of access, not for want of history. One-shots
	// are held back while it is set: their receipts live only in the log.
	LogUnreadable    bool
	Events           []Event
	EventsUnreadable bool
	// TriggerReason is the pending trigger marker's reason ("" when none). It
	// makes the server's loop entry due once — after the muted and in-flight
	// suppressions, which still win.
	TriggerReason string
}

// EvalResult carries the due fires, the due-but-target-unresolved fires, the
// skip diagnostics, and the next wake cursor (to be persisted by the tick
// driver).
type EvalResult struct {
	Fires []Fire
	Stale []Fire
	// Absent carries due fires whose target did not resolve (empty PaneID),
	// emitted exactly like resolved fires — the tick driver applies the
	// entry's if_absent policy to each.
	Absent []Fire
	// Missed carries one fire per cron-kind entry whose latest occurrence fell
	// stale past its window without catch_up — schedule history, not delivery:
	// emitted through the same muted gating as fires but regardless of target
	// resolution. The tick appends one `missed` log line per entry, advancing
	// the anchor past the gap.
	Missed     []Fire
	Diags      []Diagnostic
	NextCursor WakeCursor
}

// Evaluate is the pure core (R4): no package-level mutable state, no I/O —
// equal inputs return deep-equal results. Composition order per entry (R9):
// muted (flag or live lease) → schedule/wake due math → target resolution →
// emit.
func Evaluate(in EvalInput) EvalResult {
	res := EvalResult{NextCursor: in.Cursor.clone()}
	triggerPending := in.TriggerReason != ""
	for i, e := range in.Entries {
		// Eval-time defense of the per-server entry cap: a hand-edited file
		// past the cap processes only its first cap-many entries.
		if i >= MaxEntriesPerServer {
			res.Diags = append(res.Diags, Diagnostic{Server: in.Server, EntryID: e.ID, Reason: "entry-cap-exceeded",
				Detail: fmt.Sprintf("entry beyond the %d-per-server cap; skipped", MaxEntriesPerServer)})
			continue
		}
		diag := func(reason, detail string) {
			res.Diags = append(res.Diags, Diagnostic{Server: in.Server, EntryID: e.ID, Reason: reason, Detail: detail})
		}

		// A spent one-shot is only waiting for the tick to remove it. The check
		// precedes the muted gate so removal never depends on the mute state.
		// With the log unreadable, spent cannot be told from unspent, and a
		// late fire is the lesser harm than a second one.
		if e.Schedule.Kind == ScheduleOnce {
			if in.LogUnreadable {
				diag(DiagOnceHistoryUnreadable, "delivery log unreadable; the one-shot waits until its history can be read")
				continue
			}
			if onceSpent(e, in.Log) {
				diag(DiagOnceSpent, "the one-shot's fire is logged; removal pending")
				continue
			}
		}

		if e.EffectivelyMuted(in.Now) {
			detail := "entry is muted"
			if !e.Muted {
				detail = "entry is muted until " + time.Unix(e.MutedUntil, 0).Format(time.RFC3339)
			}
			diag("muted", detail)
			continue
		}

		if e.IsLoop() && in.RunInFlight {
			// A launch is Held and writes no line, so without this the entry
			// stays due and the next tick adds a skipped-busy row for a run
			// that is simply still going. The wake cursor is left untouched:
			// a pending edge fires once the run is over.
			diag("run-in-flight", "operator run window alive")
			continue
		}
		facts := in.Facts[e.ID]
		if e.IsLoop() {
			// A loop entry fires a Go function: there is no target to resolve,
			// so it can never reach Absent or trigger if_absent.
			facts = TargetFacts{}
		}

		// Schedule predicate. dueAt tracks when the due fire came due on its own
		// schedule; missedAt marks a stale cron occurrence (logged, not fired).
		schedDue := false
		missed := false
		dueAt := in.Now
		rung := 0
		switch e.Schedule.Kind {
		case ScheduleEvery:
			var anchor time.Time
			schedDue, anchor = everyDue(e, in.Log, in.Now)
			dueAt = anchor.Add(e.Schedule.Interval.Duration)
		case ScheduleBackoff:
			switch {
			case e.IsLoop():
				ladder := LoopLadder(e, in.Log)
				dueAt = loopNextFire(e.Schedule, ladder, in.LoopRecheckAt)
				schedDue = !in.Now.Before(dueAt)
				rung = ladder.Rung + 1
			case !facts.Resolved():
				// Diagnosed unconditionally: backoff due-ness is unknowable
				// without the epoch, so the anchor gap is reported every tick.
				diag("anchor-unavailable", "backoff target unresolved: "+facts.Unresolved)
			case facts.StateEpoch <= 0:
				diag("anchor-unavailable", "target pane carries no agent-state epoch")
			default:
				ladder := JoinAnchor(facts.StateEpoch, ScheduleHistory(in.Log, e.ID),
					e.Schedule.Min.Duration, e.Schedule.Max.Duration)
				schedDue = ladder.Due(in.Now, e.Schedule.Min.Duration, e.Schedule.Max.Duration)
				dueAt = ladder.NextFire(e.Schedule.Min.Duration, e.Schedule.Max.Duration)
				rung = ladder.Rung + 1
			}
		case ScheduleCron:
			schedDue, missed, dueAt = cronScheduleDue(e, in.Log, in.Now)
		case ScheduleOnce:
			// A spent one-shot never reaches this switch. dueAt stays now: a
			// one-shot is never dropped for lateness, so it opts out of the
			// when-idle hold bound.
			schedDue = onceTimePassed(e, in.Now)
		default:
			diag("unknown-schedule-kind", e.Schedule.Kind)
		}

		// Wake predicate (OR'd with the schedule). The entry's local target pane
		// is excluded from its fingerprint: a delivery makes the target busy,
		// and that flip must never read as the next edge (the wake analogue of
		// the anchor-join rule). The hold window runs from the entry's newest
		// own log line — the only moment "our own effect" can date from.
		wakeDue := false
		var wakeDueAt time.Time
		var event *Event
		if e.WakeOn != nil {
			switch e.WakeOn.Event {
			case WakePlanDone:
				if in.EventsUnreadable {
					diag(DiagEventsUnreadable, "event file unreadable; the subscription waits")
					continue
				}
				event = oldestPlanEvent(e, in.Events)
				wakeDue = event != nil
			case WakeAgentStateChange:
				obs, hasObs := in.Cursor.Entries[e.ID]
				exclude := ""
				if e.Target.ServerOr(in.Server) == in.Server {
					exclude = facts.PaneID
				}
				fp := fingerprintExcluding(in.States, exclude)
				if e.IsLoop() {
					fp = fingerprintExcludingSet(in.States, in.RunPanes)
				}
				pending := obs.pendingTime()
				if !pending.IsZero() && in.LogUnreadable {
					diag(DiagLogUnreadable, "pending wake waits until its disposition can be read")
					continue
				}
				if obs.settledBy(in.Log, e.ID) {
					// Reconstruct the same cursor the settling tick would have written.
					obs = obs.withoutPending()
					pending = time.Time{}
				}
				var lastDelivery time.Time
				last, hasDelivery := LastDelivery(in.Log, e.ID)
				if hasDelivery {
					lastDelivery = time.Unix(last.TS, 0)
				}
				edge, next, wd := wakeEdge(e.WakeOn.Debounce.Duration, fp, obs, hasObs, lastDelivery, hasDelivery, in.Now)
				res.NextCursor.Entries[e.ID] = next
				if wd != "" {
					diag(wd, "wake_on "+WakeAgentStateChange)
				}
				wakeDue = edge
				if edge {
					wakeDueAt = in.Now
					if !pending.IsZero() {
						wakeDueAt = pending
					}
				}
			default:
				diag("unknown-wake-event", e.WakeOn.Event)
			}
		}

		// One trigger fire per marker: the first loop entry that reaches this
		// point (past the muted and in-flight gates) takes it.
		triggerDue := triggerPending && e.IsLoop()
		if triggerDue {
			triggerPending = false
		}

		if !schedDue && !wakeDue && !missed && !triggerDue {
			continue
		}

		resolved := facts.Resolved()
		if !resolved && (schedDue || wakeDue) {
			diag("target-unresolved", facts.Unresolved)
		}

		if missed {
			// Schedule history, not delivery: no PaneID, no if_absent
			// disposition — the tick logs one `missed` line and moves on.
			res.Missed = append(res.Missed, Fire{
				Server: in.Server,
				Entry:  e,
				Reason: FireSchedule,
				DueAt:  dueAt,
				At:     in.Now,
			})
		}
		if !schedDue && !wakeDue && !triggerDue {
			continue
		}

		reason := FireSchedule
		switch {
		case triggerDue:
			// The trigger is the most specific "why" when several are due.
			reason = TriggerFireReason(in.TriggerReason)
			rung = 0
			dueAt = in.Now
		case event != nil:
			reason = EventFireReason(event.Kind)
		case !schedDue:
			reason = FireWake
			rung = 0
			dueAt = wakeDueAt
		}
		fire := Fire{
			Server:    in.Server,
			Entry:     e,
			Reason:    reason,
			PaneID:    facts.PaneID,
			Event:     event,
			Rung:      rung,
			DueAt:     dueAt,
			At:        in.Now,
			wakeDueAt: wakeDueAt,
		}
		if !resolved {
			res.Absent = append(res.Absent, fire)
			continue
		}
		if idle := staleIdleDuration(e, facts, in.Now, in.Log); idle > 0 {
			fire.IdleFor = idle
			res.Stale = append(res.Stale, fire)
			continue
		}
		res.Fires = append(res.Fires, fire)
	}
	return res
}

func staleIdleDuration(e Entry, facts TargetFacts, now time.Time, log []LogLine) time.Duration {
	if e.FreshAfter.Duration <= 0 || facts.AgentState != tmux.AgentStateIdle || facts.StateEpoch <= 0 {
		return 0
	}
	idle := now.Sub(time.Unix(facts.StateEpoch, 0))
	if idle < e.FreshAfter.Duration || slices.ContainsFunc(log, func(l LogLine) bool {
		return l.Pending && onceReceipt(e, l)
	}) {
		return 0
	}
	return idle
}
