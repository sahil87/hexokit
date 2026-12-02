package operator

import (
	"strings"
	"time"
)

// Condition keys: the strings stored in TrackedItem.Reported. due@ and
// unknown_dep: are prefixes completed with the base timestamp / dependency id.
const (
	condDone         = "done"
	condPaneDeath    = "pane_death"
	condPaneMismatch = "pane_mismatch"
	condAgentExited  = "agent_exited"
	condAgentWaiting = "agent:waiting"
	condAgentIdle    = "agent:idle"
	// The waiting key carries a reminder-ladder index (`agent:waiting:aged:1`
	// at an hour; see waitingLadderIndex), so an unanswered prompt is a change
	// again at each rung; the idle key has none and fires once per stretch.
	condAgentWaitingAged = "agent:waiting:aged"
	condAgentIdleAged    = "agent:idle:aged"
	condPaused           = "paused"
	condStale            = "stale"
	condDuePrefix        = "due@"
	condUnknownDepPrefix = "unknown_dep:"
	// condNotePrefix is completed with the unanswered instruction note's own
	// `at`, so a newer user or chat note is a new condition.
	condNotePrefix = "note@"
	// condFailedPrefix is completed with the unanswered failure note's own
	// `at`, so a second failure is a new condition.
	condFailedPrefix = "failed@"
)

// agentAgedAfter is how long an agent may stay waiting or idle before the
// check first reports it again as agent_aged: a standing condition is a change
// only once, so without this a prompt a run left open, or an agent nobody
// moved, would never start another run — and a run that could not resolve it
// must get another chance to escalate until it moves. It is the ladder's first
// rung and matches the brief rules' 30-minute idle auto-default.
const agentAgedAfter = 30 * time.Minute

// waitingLadderStep is the spacing of the waiting reminder ladder's tail: the
// rungs are agentAgedAfter, 1 h, 2 h and 4 h, then one every waitingLadderStep.
// A prompt the user has not answered in two hours does not need a reminder
// every half hour, but it never goes quiet.
const waitingLadderStep = 4 * time.Hour

// waitingLadderRungs are the fixed rungs below the +4 h tail, ascending.
var waitingLadderRungs = [...]time.Duration{agentAgedAfter, time.Hour, 2 * time.Hour, waitingLadderStep}

// waitingLadderIndex is the 0-based ladder rung a waiting pane held for held
// has reached: 0 for [30 m, 1 h), 1 for [1 h, 2 h), 2 for [2 h, 4 h), 3 for
// [4 h, 8 h), then one more per further 4 h. It is -1 below the first rung.
func waitingLadderIndex(held time.Duration) int {
	if held < waitingLadderRungs[0] {
		return -1
	}
	if last := len(waitingLadderRungs) - 1; held >= waitingLadderRungs[last] {
		return last + int((held-waitingLadderRungs[last])/waitingLadderStep)
	}
	idx := 0
	for i, rung := range waitingLadderRungs {
		if held >= rung {
			idx = i
		}
	}
	return idx
}

// idleFloor is how long an agent must stay idle before agent:idle is a
// condition. A /fab-fff parent idles ~30 s between stages while its worker
// runs; that pause is not the work stopping, and reporting it costs a run.
const idleFloor = 3 * time.Minute

// condDelta is one standing condition with the delta that reports it.
type condDelta struct {
	key   string
	delta CheckDelta
}

// paneConditionKeys filters keys down to the ones a pane diff produces.
func paneConditionKeys(keys []string) []string {
	var out []string
	for _, k := range keys {
		switch k {
		case condPaneDeath, condPaneMismatch, condAgentExited, condAgentWaiting, condAgentIdle:
			out = append(out, k)
		default:
			if strings.HasPrefix(k, condAgentWaitingAged) || strings.HasPrefix(k, condAgentIdleAged) {
				out = append(out, k)
			}
		}
	}
	return out
}

// openDelta is the delta as listed once its condition is already reported.
// An agent_state transition has no "from" once the baseline equals the
// observed state.
func (c condDelta) openDelta() CheckDelta {
	d := c.delta
	if d.Kind == DeltaAgentState {
		d.From = nil
	}
	return d
}

// itemConditions derives the item's current condition set, in emission order:
// the state conditions, then the unanswered-note and unanswered-failure
// conditions, which every item carries — a user instruction or a failed run is
// never inert, whatever the item's state.
func itemConditions(items []TrackedItem, it TrackedItem, pane []condDelta, now time.Time) []condDelta {
	conds := stateConditions(items, it, pane, now)
	if at, ok := PendingInstruction(it.Notes); ok {
		conds = append(conds, condDelta{condNotePrefix + at, CheckDelta{Kind: DeltaNote, ID: it.ID, At: at}})
	}
	if at, ok := PendingFailure(it.Notes); ok {
		conds = append(conds, condDelta{condFailedPrefix + at, CheckDelta{Kind: DeltaFailed, ID: it.ID, At: at}})
	}
	return conds
}

// stateConditions: a done item is inert beyond done and unknown dependencies;
// a paused item reports only the failure-cap pause; the rest carries its pane
// conditions and the agent-item due/stale conditions.
func stateConditions(items []TrackedItem, it TrackedItem, pane []condDelta, now time.Time) []condDelta {
	conds := unknownDepConditions(items, it)
	switch {
	case itemDone(it):
		return append(conds, condDelta{condDone, CheckDelta{Kind: DeltaDone, ID: it.ID, Then: it.Then}})
	case it.Paused:
		if it.Failures >= failurePauseCap {
			conds = append(conds, condDelta{condPaused, CheckDelta{
				Kind: DeltaPaused, ID: it.ID, Error: pausedErrorText(it.Failures),
				Failures: it.Failures, Paused: true,
			}})
		}
		return conds
	}
	conds = append(conds, pane...)
	return append(conds, agentItemConditions(it, now)...)
}

func unknownDepConditions(items []TrackedItem, it TrackedItem) []condDelta {
	var conds []condDelta
	for _, dep := range it.DependsOn {
		if indexOf(items, dep) < 0 {
			conds = append(conds, condDelta{condUnknownDepPrefix + dep, CheckDelta{Kind: DeltaUnknownDep, ID: it.ID, Dep: dep}})
		}
	}
	return conds
}

// agentItemConditions covers linear/slack items, which Check never queries:
// stale past twice check_every, and due once check_every has passed since the
// last check (added_at when never checked). The due key carries the base
// timestamp, so it fires once per due period and again after the next observe.
func agentItemConditions(it TrackedItem, now time.Time) []condDelta {
	if it.Probe.Mode != probeAgent {
		return nil
	}
	base := agentBase(it)
	age := checkAge(base, now)
	var conds []condDelta
	if itemStale(it, now) {
		conds = append(conds, condDelta{condStale, CheckDelta{Kind: DeltaStale, ID: it.ID, Age: age}})
	}
	if cadenceElapsed(it, base, now) {
		conds = append(conds, condDelta{condDuePrefix + base, CheckDelta{
			Kind: DeltaDue, ID: it.ID, Age: age, Instruction: it.Probe.Instruction,
		}})
	}
	return conds
}

func agentBase(it TrackedItem) string {
	if it.CheckedAt != nil && *it.CheckedAt != "" {
		return *it.CheckedAt
	}
	return it.AddedAt
}

// checkAge renders the age since base for the stale/due delta.
func checkAge(base string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, base)
	if err != nil {
		return formatAge(0)
	}
	return formatAge(now.Sub(t))
}
