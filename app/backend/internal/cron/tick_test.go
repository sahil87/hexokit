package cron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"hexokit/internal/inject"
	"hexokit/internal/tmux"
)

// fakeDeliverer records every delivered fire.
type fakeDeliverer struct {
	fires []Fire
}

func (f *fakeDeliverer) Deliver(ctx context.Context, fire Fire) Outcome {
	f.fires = append(f.fires, fire)
	return Outcome{Status: "delivered"}
}

// writeEntryFile writes an entries file for slug into dir.
func writeEntryFile(t *testing.T, dir, slug, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, slug+".yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

const tickEntryYAML = `
entries:
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%%42" }
    payload: "sweep"
    deliver: immediate
    if_absent: skip
    created_by: { session: 4fe2, pane: "%%42", at: %d }
`

// TestTickDeadServerUntouched is the A-016 pin: entry files exist for live1
// and dead1, only live1 enumerates, and the tick issues ZERO tmux commands for
// dead1 — the seam fake fails the test if any call targets it.
func TestTickDeadServerUntouched(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	writeEntryFile(t, dir, "live1", sprintfTick(T))
	writeEntryFile(t, dir, "dead1", sprintfTick(T))

	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	fk.alive["live1"] = map[string]bool{"%42": true}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: T.Unix()}}

	del := &fakeDeliverer{}
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:      fk,
		Deliverer: del,
	})
	if err != nil {
		t.Fatal(err)
	}
	if fk.callsFor("dead1") != 0 {
		t.Fatalf("tmux calls targeted dead1: %v — a dead socket must never be touched", fk.calls)
	}
	if fk.callsFor("live1") == 0 {
		t.Error("no tmux calls for live1 — facts were never gathered")
	}
	if !hasDiag(res.Diags, "server-not-live") {
		t.Errorf("diags = %v, want a server-not-live diagnostic for dead1", diagReasons(res.Diags))
	}
	if res.Fires != 1 {
		t.Fatalf("fires = %d, want 1 (live1's overdue every entry)", res.Fires)
	}
	if res.Servers != 1 {
		t.Errorf("servers = %d, want 1 (only live1 is swept; dead1 is skipped)", res.Servers)
	}
}

func sprintfTick(T time.Time) string {
	return fmt.Sprintf(tickEntryYAML, T.Add(-2*time.Hour).Unix())
}

// heldAwareDeliverer returns a scripted outcome per call.
type heldAwareDeliverer struct {
	outcomes []Outcome
	calls    int
}

func (d *heldAwareDeliverer) Deliver(ctx context.Context, fire Fire) Outcome {
	o := d.outcomes[min(d.calls, len(d.outcomes)-1)]
	d.calls++
	return o
}

// livePaneRig builds the one-live-server/one-due-entry rig shared by the
// delivery-outcome tests: entry a3f9 (every 1h, anchored 2h back) targeting
// the resolved pane %42 on live1.
func livePaneRig(t *testing.T, dir string, T time.Time) *fakeTmux {
	t.Helper()
	writeEntryFile(t, dir, "live1", sprintfTick(T))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	fk.alive["live1"] = map[string]bool{"%42": true}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: T.Unix()}}
	return fk
}

func tickOnce(t *testing.T, dir string, T time.Time, fk *fakeTmux, deliverer Deliverer) TickResult {
	t.Helper()
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:      fk,
		Deliverer: deliverer,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestTickHeldOutcomeSkipsLog: a held (when-idle, busy) outcome appends NO log
// line — the `every` anchor is unchanged, so the fire is due again next tick —
// while delivered and failed outcomes append.
func TestTickHeldOutcomeSkipsLog(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	fk := livePaneRig(t, dir, T)
	logPath := filepath.Join(dir, "live1.log")

	// Tick 1: the deliverer holds (busy pane).
	del := &heldAwareDeliverer{outcomes: []Outcome{
		{Status: "held-busy", Detail: "active", Held: true},
		{Status: "delivered"},
		{Status: "failed", Detail: "probe"},
	}}
	res := tickOnce(t, dir, T, fk, del)
	if res.Fires != 0 {
		t.Errorf("held tick: fires = %d, want 0 (nothing delivered)", res.Fires)
	}
	if lines := ReadLog(logPath); len(lines) != 0 {
		t.Fatalf("held tick appended %d log lines, want 0 — a held attempt must never advance the anchor", len(lines))
	}
	if !hasDiag(res.Diags, "delivery-held") {
		t.Errorf("held tick: diags = %v, want delivery-held", diagReasons(res.Diags))
	}

	// Tick 2 (one interval later): the same entry is still due — the anchor
	// never moved — and now delivers.
	res = tickOnce(t, dir, T.Add(30*time.Second), fk, del)
	if res.Fires != 1 {
		t.Fatalf("retry tick: fires = %d, want 1 (the held fire re-fired)", res.Fires)
	}
	lines := ReadLog(logPath)
	if len(lines) != 1 || lines[0].Outcome != "delivered" {
		t.Fatalf("log after retry = %+v, want one delivered line", lines)
	}

	// Tick 3 (past the next due point): a failed delivery appends.
	res = tickOnce(t, dir, T.Add(2*time.Hour), fk, del)
	if res.Fires != 1 {
		t.Fatalf("failed tick: fires = %d, want 1", res.Fires)
	}
	lines = ReadLog(logPath)
	if len(lines) != 2 || lines[1].Outcome != "failed: probe" {
		t.Fatalf("log after failure = %+v, want the failed outcome appended", lines)
	}
}

// TestTickSkippedBusyAdvancesAnchor: a non-held skipped-busy outcome IS
// logged, and the append is the mechanism — the anchor moves to the skip, so
// the next attempt lands one full interval later, never on the next 30s poll.
func TestTickSkippedBusyAdvancesAnchor(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	fk := livePaneRig(t, dir, T)
	// An every-5m entry anchored at T; deliver: skip-if-busy.
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    name: frequent sweep
    schedule: { kind: every, interval: 5m }
    target: { kind: pane, pane: "%%42" }
    payload: "sweep"
    deliver: skip-if-busy
    created_by: { session: 4fe2, pane: "%%42", at: %d }
`, T.Unix()))
	logPath := filepath.Join(dir, "live1.log")

	del := &heldAwareDeliverer{outcomes: []Outcome{
		{Status: "skipped-busy", Detail: "active"},
		{Status: "delivered"},
	}}

	// Tick at T+5m: due, busy pane — one logged skipped-busy line, no
	// delivery-held diagnostic (the skip is not a hold).
	res := tickOnce(t, dir, T.Add(5*time.Minute), fk, del)
	if res.Fires != 1 {
		t.Errorf("skip tick: fires = %d, want 1 (the skip is logged)", res.Fires)
	}
	if hasDiag(res.Diags, "delivery-held") {
		t.Errorf("skip tick: diags = %v, want no delivery-held (Held is unset)", diagReasons(res.Diags))
	}
	lines := ReadLog(logPath)
	if len(lines) != 1 || lines[0].Outcome != "skipped-busy: active" {
		t.Fatalf("log after skip = %+v, want one skipped-busy: active line", lines)
	}

	// Tick at T+5m30s: the anchor moved to T+5m, so the entry is not due —
	// nothing appended, no deliverer call.
	res = tickOnce(t, dir, T.Add(5*time.Minute+30*time.Second), fk, del)
	if res.Fires != 0 {
		t.Errorf("next-poll tick: fires = %d, want 0 (the anchor advanced)", res.Fires)
	}
	if lines := ReadLog(logPath); len(lines) != 1 {
		t.Fatalf("log after next poll = %+v, want the same one skip line", lines)
	}
	if del.calls != 1 {
		t.Errorf("deliverer calls = %d, want 1 (no re-fire on the next poll)", del.calls)
	}

	// Tick at T+10m: due again — one full interval after the skip — and the
	// now-free pane delivers.
	res = tickOnce(t, dir, T.Add(10*time.Minute), fk, del)
	if res.Fires != 1 {
		t.Errorf("next-interval tick: fires = %d, want 1", res.Fires)
	}
	lines = ReadLog(logPath)
	if len(lines) != 2 || lines[1].Outcome != "delivered" {
		t.Fatalf("log after next interval = %+v, want the skip line plus the delivery", lines)
	}
}

// fakeNotifier records notify calls and can be scripted to fail.
type fakeNotifier struct {
	calls []notifyCall
	err   error
}

type notifyCall struct{ title, body, url string }

func (n *fakeNotifier) notify(ctx context.Context, title, body, url string) error {
	n.calls = append(n.calls, notifyCall{title, body, url})
	return n.err
}

// absentEntryYAML is one due every-1h entry anchored 2h back whose session
// target never resolves (no pane carries the session id).
const absentEntryYAML = `
entries:
  - id: a3f9
    name: sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: session, session: dead }
    payload: "sweep"
    if_absent: %s
    created_by: { session: s, pane: "%%42", at: %d }
`

// absentRig builds the live1 rig for the if_absent tests: the entry's session
// target resolves to no pane, so the due fire lands in EvalResult.Absent.
func absentRig(t *testing.T, dir string, T time.Time, ifAbsent string) *fakeTmux {
	t.Helper()
	writeEntryFile(t, dir, "live1", fmt.Sprintf(absentEntryYAML, ifAbsent, T.Add(-2*time.Hour).Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	return fk
}

func tickOnceN(t *testing.T, dir string, T time.Time, fk *fakeTmux, deliverer Deliverer, notifier func(context.Context, string, string, string) error) TickResult {
	t.Helper()
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:      fk,
		Deliverer: deliverer,
		Notifier:  notifier,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// seedLog appends n lines for the given entry/target/outcome at ts.
func seedLog(t *testing.T, path string, n int, entry, target, outcome string, ts int64) {
	t.Helper()
	for range n {
		if err := AppendLog(path, LogLine{TS: ts, Entry: entry, Target: target, Reason: "schedule", Outcome: outcome}); err != nil {
			t.Fatal(err)
		}
	}
}

// captureSlog routes slog through a buffer for the rate-cap visibility pin,
// restoring the previous default on cleanup.
func captureSlog(t *testing.T) *strings.Builder {
	t.Helper()
	var buf strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// cronTickEntryYAML is one cron-kind daily-9am entry targeting the resolved
// pane %42 on live1.
const cronTickEntryYAML = `
entries:
  - id: c909
    name: standup
    schedule: { kind: cron, expr: "0 9 * * *" }
    target: { kind: pane, pane: "%%42" }
    payload: "standup"
    created_by: { session: s, pane: "%%42", at: %d }
`

// cronPaneRig builds the live1 rig for the cron tick tests.
func cronPaneRig(t *testing.T, dir string, createdAt time.Time) *fakeTmux {
	t.Helper()
	writeEntryFile(t, dir, "live1", fmt.Sprintf(cronTickEntryYAML, createdAt.Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	fk.alive["live1"] = map[string]bool{"%42": true}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: createdAt.Unix()}}
	return fk
}

// TestTickCronMissedOneLinePerGap: a daemon gap over a cron occurrence logs
// exactly one `missed` line — the append advances the anchor, so a consecutive
// tick over the same gap logs nothing, and the next occurrence fires normally.
func TestTickCronMissedOneLinePerGap(t *testing.T) {
	dir := t.TempDir()
	createdAt := localTime(2026, 9, 8, 8, 0, 0)
	fk := cronPaneRig(t, dir, createdAt)
	logPath := filepath.Join(dir, "live1.log")

	// Tick at 11:00 — the 9am occurrence is 2h stale, past the grace window.
	del := &fakeDeliverer{}
	res := tickOnce(t, dir, localTime(2026, 9, 9, 11, 0, 0), fk, del)
	if len(del.fires) != 0 {
		t.Errorf("deliverer got %d fires, want 0 (the stale occurrence is logged, not delivered)", len(del.fires))
	}
	lines := ReadLog(logPath)
	if len(lines) != 1 || lines[0].Outcome != "missed" || lines[0].Entry != "c909" {
		t.Fatalf("log = %+v, want one missed line for c909", lines)
	}
	if lines[0].Target != "" {
		t.Errorf("missed line target = %q, want empty (schedule history, not delivery)", lines[0].Target)
	}
	if res.Fires != 1 {
		t.Errorf("fires = %d, want 1 (the missed line counts as activity)", res.Fires)
	}

	// A consecutive tick over the same gap appends nothing — one line per gap,
	// not per tick.
	res = tickOnce(t, dir, localTime(2026, 9, 9, 11, 0, 30), fk, del)
	if lines := ReadLog(logPath); len(lines) != 1 {
		t.Fatalf("log after the second tick = %+v, want the same one missed line", lines)
	}
	if res.Fires != 0 {
		t.Errorf("second tick fires = %d, want 0", res.Fires)
	}

	// The next occurrence (tomorrow 9am, in grace) fires and delivers.
	res = tickOnce(t, dir, localTime(2026, 9, 10, 9, 0, 45), fk, del)
	if len(del.fires) != 1 {
		t.Fatalf("deliverer got %d fires, want the 9am fire", len(del.fires))
	}
	if want := localTime(2026, 9, 10, 9, 0, 0); !del.fires[0].DueAt.Equal(want) {
		t.Errorf("fire DueAt = %v, want the occurrence %v", del.fires[0].DueAt, want)
	}
	lines = ReadLog(logPath)
	if len(lines) != 2 || lines[1].Outcome != "delivered" {
		t.Fatalf("log = %+v, want the missed line plus the delivery", lines)
	}
}

// TestTickCronCatchUpFiresOnceLate: with catch_up: once a stale occurrence
// fires late exactly once (DueAt = now), and the delivery's log line
// re-anchors the entry — the next tick is quiet until the next occurrence.
func TestTickCronCatchUpFiresOnceLate(t *testing.T) {
	dir := t.TempDir()
	createdAt := localTime(2026, 9, 8, 8, 0, 0)
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: c909
    name: standup
    schedule: { kind: cron, expr: "0 9 * * *", catch_up: once }
    target: { kind: pane, pane: "%%42" }
    payload: "standup"
    created_by: { session: s, pane: "%%42", at: %d }
`, createdAt.Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	fk.alive["live1"] = map[string]bool{"%42": true}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: createdAt.Unix()}}

	now := localTime(2026, 9, 9, 11, 0, 0)
	del := &fakeDeliverer{}
	tickOnce(t, dir, now, fk, del)
	if len(del.fires) != 1 {
		t.Fatalf("deliverer got %d fires, want the one catch-up fire", len(del.fires))
	}
	if !del.fires[0].DueAt.Equal(now) {
		t.Errorf("catch-up DueAt = %v, want now (%v) — late fires opt out of the hold bound", del.fires[0].DueAt, now)
	}
	lines := ReadLog(filepath.Join(dir, "live1.log"))
	if len(lines) != 1 || lines[0].Outcome != "delivered" {
		t.Fatalf("log = %+v, want the catch-up delivery", lines)
	}

	// The gap is closed: a same-day tick fires nothing more.
	tickOnce(t, dir, localTime(2026, 9, 9, 12, 0, 0), fk, del)
	if len(del.fires) != 1 {
		t.Errorf("deliverer got %d fires total, want 1 (at most one late fire per gap)", len(del.fires))
	}
}

// TestTickRateCapTrips: at DefaultTargetRatePerHour counted deliveries to the
// pane within the trailing hour (across ALL entries), the due fire is
// suppressed — nothing typed, a rate-capped line lands, and a Warn names the
// trip. One below the cap, the fire delivers.
func TestTickRateCapTrips(t *testing.T) {
	t.Run("at the cap the fire is suppressed", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := livePaneRig(t, dir, T)
		logPath := filepath.Join(dir, "live1.log")
		// Another entry's deliveries to the same pane fill the window; a3f9's
		// own anchor is untouched, so it stays due.
		seedLog(t, logPath, DefaultTargetRatePerHour, "zzzz", "%42", "delivered", T.Add(-30*time.Minute).Unix())

		warns := captureSlog(t)
		del := &fakeDeliverer{}
		res := tickOnce(t, dir, T, fk, del)
		if len(del.fires) != 0 {
			t.Errorf("deliverer got %d fires, want 0 (rate-capped)", len(del.fires))
		}
		lines := ReadLog(logPath)
		last := lines[len(lines)-1]
		if last.Outcome != "rate-capped" || last.Entry != "a3f9" || last.Target != "%42" {
			t.Errorf("last log line = %+v, want the rate-capped line for a3f9/%%42", last)
		}
		if !strings.Contains(warns.String(), "rate-capped") {
			t.Errorf("no Warn-level rate-capped message; log = %q", warns.String())
		}
		if res.Fires != 1 {
			t.Errorf("fires = %d, want 1 (the capped suppression is logged)", res.Fires)
		}
	})

	t.Run("one below the cap delivers", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := livePaneRig(t, dir, T)
		seedLog(t, filepath.Join(dir, "live1.log"), DefaultTargetRatePerHour-1, "zzzz", "%42", "delivered", T.Add(-30*time.Minute).Unix())

		del := &fakeDeliverer{}
		tickOnce(t, dir, T, fk, del)
		if len(del.fires) != 1 {
			t.Errorf("deliverer got %d fires, want 1 (below the cap)", len(del.fires))
		}
	})

	t.Run("old lines fall out of the window", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := livePaneRig(t, dir, T)
		seedLog(t, filepath.Join(dir, "live1.log"), DefaultTargetRatePerHour, "zzzz", "%42", "delivered", T.Add(-2*rateWindow).Unix())

		del := &fakeDeliverer{}
		tickOnce(t, dir, T, fk, del)
		if len(del.fires) != 1 {
			t.Errorf("deliverer got %d fires, want 1 (lines older than the window don't count)", len(del.fires))
		}
	})
}

// TestTickRateCapOutcomeClasses: only delivery-attempt outcomes count —
// suppressions (rate-capped), recorded misses (skipped-absent, missed),
// expired holds (held-expired), busy-pane skips (skipped-busy — a dropped
// fire, not an attempt), and schedule history (rescheduled) do not, and held
// outcomes never reach the log at all.
func TestTickRateCapOutcomeClasses(t *testing.T) {
	for _, outcome := range []string{"rate-capped", "skipped-absent", "missed", "held-expired", "skipped-busy: active", "rescheduled"} {
		t.Run(outcome+" does not count", func(t *testing.T) {
			dir := t.TempDir()
			T := backoffBase
			fk := livePaneRig(t, dir, T)
			seedLog(t, filepath.Join(dir, "live1.log"), DefaultTargetRatePerHour, "zzzz", "%42", outcome, T.Add(-30*time.Minute).Unix())

			del := &fakeDeliverer{}
			tickOnce(t, dir, T, fk, del)
			if len(del.fires) != 1 {
				t.Errorf("deliverer got %d fires, want 1 (%q lines must not trip the cap)", len(del.fires), outcome)
			}
		})
	}
}

// TestTickRateCapAbsentKeysOnEntry: an absent fire's cap key is the entry id
// (its log lines carry no pane) — past the cap, the notify disposition is
// suppressed with a rate-capped line.
func TestTickRateCapAbsentKeysOnEntry(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	fk := absentRig(t, dir, T, "notify")
	logPath := filepath.Join(dir, "live1.log")
	// The entry's own notified-absent history fills the window; the 1m
	// interval keeps it due despite the advanced anchor.
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    name: sweep
    schedule: { kind: every, interval: 1m }
    target: { kind: session, session: dead }
    payload: "sweep"
    if_absent: notify
    created_by: { session: s, pane: "%%42", at: %d }
`, T.Add(-2*time.Hour).Unix()))
	seedLog(t, logPath, DefaultTargetRatePerHour, "a3f9", "", "notified-absent", T.Add(-30*time.Minute).Unix())

	nt := &fakeNotifier{}
	tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
	if len(nt.calls) != 0 {
		t.Errorf("notify calls = %d, want 0 (rate-capped)", len(nt.calls))
	}
	lines := ReadLog(logPath)
	if last := lines[len(lines)-1]; last.Outcome != "rate-capped" || last.Entry != "a3f9" {
		t.Errorf("last log line = %+v, want the rate-capped line for a3f9", last)
	}
}

// TestTickRateCapAbsentOtherEntryUnaffected: another entry's notified-absent
// lines do not count against this entry's absent cap.
func TestTickRateCapAbsentOtherEntryUnaffected(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	fk := absentRig(t, dir, T, "notify")
	seedLog(t, filepath.Join(dir, "live1.log"), DefaultTargetRatePerHour, "zzzz", "", "notified-absent", T.Add(-30*time.Minute).Unix())

	nt := &fakeNotifier{}
	tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
	if len(nt.calls) != 1 {
		t.Errorf("notify calls = %d, want 1 (another entry's lines must not trip this entry's cap)", len(nt.calls))
	}
}

// TestTickIfAbsentDispositions: skip (and empty) log skipped-absent; notify
// calls the notifier and logs notified-absent; a respawn policy with no
// respawn command degrades to notify with a respawn-uncommanded diagnostic.
func TestTickIfAbsentDispositions(t *testing.T) {
	cases := []struct {
		ifAbsent    string
		wantOutcome string
		wantNotify  bool
		wantDiag    string
	}{
		{"skip", "skipped-absent", false, ""},
		{"notify", "notified-absent", true, ""},
		{"respawn", "notified-absent", true, "respawn-uncommanded"},
	}
	for _, tc := range cases {
		t.Run(tc.ifAbsent, func(t *testing.T) {
			dir := t.TempDir()
			T := backoffBase
			fk := absentRig(t, dir, T, tc.ifAbsent)
			nt := &fakeNotifier{}
			res := tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)

			lines := ReadLog(filepath.Join(dir, "live1.log"))
			if len(lines) != 1 || lines[0].Outcome != tc.wantOutcome {
				t.Fatalf("log = %+v, want one %s line", lines, tc.wantOutcome)
			}
			if lines[0].Entry != "a3f9" || lines[0].Target != "" {
				t.Errorf("log line = %+v, want entry a3f9 with no target", lines[0])
			}
			if got := len(nt.calls); (got == 1) != tc.wantNotify {
				t.Errorf("notify calls = %d, wantNotify=%v", got, tc.wantNotify)
			}
			if tc.wantNotify {
				call := nt.calls[0]
				if call.title != "cron: sweep" || !strings.Contains(call.body, "live1") {
					t.Errorf("notify = %+v, want title `cron: sweep`, body naming the server", call)
				}
			}
			if tc.wantDiag != "" && !hasDiag(res.Diags, tc.wantDiag) {
				t.Errorf("diags = %v, want %s", diagReasons(res.Diags), tc.wantDiag)
			}
		})
	}

	t.Run("empty if_absent behaves as skip", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRig(t, dir, T, "")
		nt := &fakeNotifier{}
		tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "skipped-absent" {
			t.Fatalf("log = %+v, want one skipped-absent line", lines)
		}
		if len(nt.calls) != 0 {
			t.Errorf("notify calls = %d, want 0", len(nt.calls))
		}
	})
}

// TestTickIfAbsentNotifyOncePerDuePeriod: the notified-absent log line
// advances the anchor, so a dead target notifies once per due period, not once
// per tick.
func TestTickIfAbsentNotifyOncePerDuePeriod(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	fk := absentRig(t, dir, T, "notify")
	nt := &fakeNotifier{}

	tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
	// One tick later: the entry is not due again (anchor advanced to T).
	res := tickOnceN(t, dir, T.Add(30*time.Second), fk, &fakeDeliverer{}, nt.notify)
	if len(nt.calls) != 1 {
		t.Errorf("notify calls = %d, want 1 — the anchor advance must throttle notify to once per due period", len(nt.calls))
	}
	if lines := ReadLog(filepath.Join(dir, "live1.log")); len(lines) != 1 {
		t.Errorf("log lines = %d, want 1", len(lines))
	}
	if res.Fires != 0 {
		t.Errorf("second tick fires = %d, want 0 (not due)", res.Fires)
	}

	// Past the next due point the entry notifies again.
	tickOnceN(t, dir, T.Add(time.Hour), fk, &fakeDeliverer{}, nt.notify)
	if len(nt.calls) != 2 {
		t.Errorf("notify calls = %d, want 2 after the next due period", len(nt.calls))
	}
}

// TestTickIfAbsentNotifyFailSilent: a notify failure is a diagnostic, never a
// tick error, and the notified-absent line still lands (the anchor advance is
// the notify throttle).
func TestTickIfAbsentNotifyFailSilent(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	fk := absentRig(t, dir, T, "notify")
	nt := &fakeNotifier{err: errors.New("push service unreachable")}
	res := tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
	if !hasDiag(res.Diags, "notify-failed") {
		t.Errorf("diags = %v, want notify-failed", diagReasons(res.Diags))
	}
	lines := ReadLog(filepath.Join(dir, "live1.log"))
	if len(lines) != 1 || lines[0].Outcome != "notified-absent" {
		t.Fatalf("log = %+v, want the notified-absent line even on notify failure", lines)
	}
}

// TestTickIfAbsentNotifyDeepLink: the notify carries the operator window's
// cron-log-tab deep link when a role:operator window resolves on the server,
// and an empty url (tick completing normally) when none does.
func TestTickIfAbsentNotifyDeepLink(t *testing.T) {
	t.Run("operator window resolves", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRig(t, dir, T, "notify")
		fk.windows["live1"]["work"] = append(fk.windows["live1"]["work"], tmux.WindowInfo{WindowID: "@7", Role: RoleOperator})

		nt := &fakeNotifier{}
		tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
		if len(nt.calls) != 1 {
			t.Fatalf("notify calls = %d, want 1", len(nt.calls))
		}
		if want := "/live1/7?tab=cron"; nt.calls[0].url != want {
			t.Errorf("notify url = %q, want %q", nt.calls[0].url, want)
		}
	})

	t.Run("no operator window fires URL-less and the tick completes", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRig(t, dir, T, "notify")

		nt := &fakeNotifier{}
		res := tickOnceN(t, dir, T, fk, &fakeDeliverer{}, nt.notify)
		if len(nt.calls) != 1 || nt.calls[0].url != "" {
			t.Errorf("notify calls = %+v, want one URL-less call", nt.calls)
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "notified-absent" {
			t.Fatalf("log = %+v, want the notified-absent line", lines)
		}
		if res.Fires != 1 {
			t.Errorf("fires = %d, want 1 (the tick completes normally)", res.Fires)
		}
	})
}

// TestTickDeliverLogCursor: one due entry delivers through the seam exactly
// once, the log gains exactly one line with the outcome, and the cursor file
// is written (R15).
func TestTickDeliverLogCursor(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	writeEntryFile(t, dir, "live1", sprintfTick(T))

	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	fk.alive["live1"] = map[string]bool{"%42": true}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: T.Unix()}}

	del := &fakeDeliverer{}
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:      fk,
		Deliverer: del,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fires != 1 {
		t.Fatalf("fires = %d, want 1", res.Fires)
	}
	if len(del.fires) != 1 {
		t.Fatalf("deliverer got %d fires, want exactly 1", len(del.fires))
	}
	fire := del.fires[0]
	if fire.Entry.ID != "a3f9" || fire.PaneID != "%42" || fire.Reason != FireSchedule || fire.Server != "live1" {
		t.Errorf("fire = %+v", fire)
	}

	// Exactly one log line with the fake's outcome.
	lines := ReadLog(filepath.Join(dir, "live1.log"))
	if len(lines) != 1 {
		t.Fatalf("log lines = %d, want 1", len(lines))
	}
	line := lines[0]
	if line.Entry != "a3f9" || line.Target != "%42" || line.Reason != "schedule" ||
		line.Outcome != "delivered" || line.TS != T.Unix() {
		t.Errorf("log line = %+v", line)
	}

	// The wake cursor was persisted (no wake entries ⇒ empty-but-valid file).
	cursorPath := filepath.Join(dir, "live1.cursor.yaml")
	if _, err := os.Stat(cursorPath); err != nil {
		t.Errorf("cursor not written: %v", err)
	}
}

// TestTickLockContention is the A-017 pin: with the lock held, a tick returns
// immediately — no fires, no log writes, no cursor writes, no error.
func TestTickLockContention(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	writeEntryFile(t, dir, "live1", sprintfTick(T))

	release, err := acquireLock(LockPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	del := &fakeDeliverer{}
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			t.Error("ListServers called under contention — the lock must gate everything")
			return []string{"live1"}, nil
		},
		Tmux:      newFakeTmux(),
		Deliverer: del,
	})
	if err != nil {
		t.Fatalf("contended tick returned error: %v", err)
	}
	if !res.Held {
		t.Error("contended tick: Held = false, want true so invokers can stay quiet")
	}
	if res.Fires != 0 || len(res.Diags) != 0 || len(del.fires) != 0 {
		t.Errorf("contended tick: fires=%d diags=%v delivered=%d, want all zero", res.Fires, res.Diags, len(del.fires))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "live1.yaml" && e.Name() != ".lock" {
			t.Errorf("contended tick wrote %s", e.Name())
		}
	}
}

// TestTickCorruptEntryFileNeverAborts: a corrupt entry file for a live server
// is a diagnostic, and the tick continues (A-019).
func TestTickCorruptEntryFileNeverAborts(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	writeEntryFile(t, dir, "live1", "{{{{ not yaml")

	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{}
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:      fk,
		Deliverer: &fakeDeliverer{},
	})
	if err != nil {
		t.Fatalf("tick aborted on a corrupt entry file: %v", err)
	}
	if !hasDiag(res.Diags, "entry-file-corrupt") {
		t.Errorf("diags = %v, want entry-file-corrupt", diagReasons(res.Diags))
	}
	if res.Fires != 0 {
		t.Errorf("fires = %d, want 0", res.Fires)
	}
}

// TestTickToleratesRetiredKeysEndToEnd: an entry file written by an older rk
// (carrying the retired anchor:/suppress_while: keys) loads with zero
// diagnostics, fires when due, and a tick never rewrites the file — the keys
// disappear only on the next mutation.
func TestTickToleratesRetiredKeysEndToEnd(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	body := fmt.Sprintf(`
entries:
  - id: a3f9
    schedule: { kind: every, interval: 1h }
    suppress_while: [operator-loop-fresh, nothing-tracked]
    target: { kind: pane, pane: "%%42" }
    payload: "sweep"
    created_by: { session: s, pane: "%%42", at: %d }
`, T.Add(-2*time.Hour).Unix())
	writeEntryFile(t, dir, "live1", body)

	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	fk.alive["live1"] = map[string]bool{"%42": true}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: T.Unix()}}

	del := &fakeDeliverer{}
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:      fk,
		Deliverer: del,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Fires != 1 || len(del.fires) != 1 {
		t.Errorf("retired-key entry did not fire: fires=%d delivered=%d", res.Fires, len(del.fires))
	}
	if len(res.Diags) != 0 {
		t.Errorf("diags = %v, want none (retired keys load silently)", diagReasons(res.Diags))
	}
	if lines := ReadLog(filepath.Join(dir, "live1.log")); len(lines) != 1 {
		t.Errorf("log lines = %d, want 1 (the delivery)", len(lines))
	}
	after, err := os.ReadFile(filepath.Join(dir, "live1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != body {
		t.Error("a tick rewrote the entry file — reads must never mutate")
	}
}

// absentRoleEntryYAML is one due every-1h entry whose role:operator target
// never resolves (no window carries @rk_win_role=operator in the rig) and
// which carries no respawn command.
const absentRoleEntryYAML = `
entries:
  - id: a3f9
    name: operator tick
    schedule: { kind: every, interval: 1h }
    target: { kind: role, role: operator }
    payload: "operator tick"
    if_absent: respawn
    created_by: { pane: "%%42", at: %d }
`

// absentRoleRespawnEntryYAML is absentRoleEntryYAML plus the caller-supplied
// respawn argv (the seeded operator-tick shape).
const absentRoleRespawnEntryYAML = `
entries:
  - id: a3f9
    name: operator tick
    schedule: { kind: every, interval: 1h }
    target: { kind: role, role: operator }
    payload: "operator tick"
    if_absent: respawn
    respawn: ["rk", "operator", "-L", "{server}"]
    created_by: { pane: "%%42", at: %d }
`

// absentRoleRig builds the live1 rig for the role-target respawn tests: the
// due fire lands in EvalResult.Absent because no window carries the role.
func absentRoleRig(t *testing.T, dir string, T time.Time) *fakeTmux {
	t.Helper()
	writeEntryFile(t, dir, "live1", fmt.Sprintf(absentRoleEntryYAML, T.Add(-2*time.Hour).Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	return fk
}

func absentRoleRespawnRig(t *testing.T, dir string, T time.Time) *fakeTmux {
	t.Helper()
	writeEntryFile(t, dir, "live1", fmt.Sprintf(absentRoleRespawnEntryYAML, T.Add(-2*time.Hour).Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	return fk
}

// fakeRespawner records every SessionRespawner call and returns a scripted
// outcome.
type fakeRespawner struct {
	calls   []Fire
	outcome Outcome
}

func (r *fakeRespawner) respawn(ctx context.Context, fire Fire) Outcome {
	r.calls = append(r.calls, fire)
	return r.outcome
}

// fakeRunRespawn records every RunRespawn invocation and returns scripted
// output/error.
type fakeRunRespawn struct {
	argvs  [][]string
	dirs   []string
	output []byte
	err    error
}

func (r *fakeRunRespawn) run(ctx context.Context, argv []string, dir string) ([]byte, error) {
	r.argvs = append(r.argvs, argv)
	r.dirs = append(r.dirs, dir)
	return r.output, r.err
}

// tickOnceR is tickOnceN plus the RunRespawn seam.
func tickOnceR(t *testing.T, dir string, T time.Time, fk *fakeTmux, notifier func(context.Context, string, string, string) error, runRespawn RunRespawnFunc) TickResult {
	t.Helper()
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:       fk,
		Notifier:   notifier,
		RunRespawn: runRespawn,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestTickIfAbsentRespawnRoleArgv: an absent role fire whose entry carries a
// respawn argv runs it through the RunRespawn seam with {server} substituted —
// no notify, no respawn-uncommanded diagnostic, NO delivery that tick. Exit 0
// logs respawned; a non-zero exit logs respawn-failed with the output tail.
// The logged line advances the anchor: an immediate re-tick does not re-fire.
func TestTickIfAbsentRespawnRoleArgv(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRoleRespawnRig(t, dir, T)
		rr := &fakeRunRespawn{}
		nt := &fakeNotifier{}

		res := tickOnceR(t, dir, T, fk, nt.notify, rr.run)
		if len(rr.argvs) != 1 {
			t.Fatalf("RunRespawn calls = %d, want 1", len(rr.argvs))
		}
		if want := []string{"rk", "operator", "-L", "live1"}; !reflect.DeepEqual(rr.argvs[0], want) {
			t.Errorf("argv = %v, want %v ({server} substituted with the stamped server)", rr.argvs[0], want)
		}
		home, err := os.UserHomeDir()
		if err == nil && rr.dirs[0] != home {
			t.Errorf("dir = %q, want the user's home %q", rr.dirs[0], home)
		}
		if len(nt.calls) != 0 {
			t.Errorf("notify calls = %d, want 0 (the respawn path never degrades to notify)", len(nt.calls))
		}
		if hasDiag(res.Diags, "respawn-uncommanded") {
			t.Errorf("diags = %v, want no respawn-uncommanded", diagReasons(res.Diags))
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "respawned" {
			t.Fatalf("log = %+v, want one respawned line", lines)
		}

		// The logged disposition advanced the anchor: not due again at T.
		rr.argvs = nil
		res = tickOnceR(t, dir, T, fk, nt.notify, rr.run)
		if len(rr.argvs) != 0 || res.Fires != 0 {
			t.Errorf("immediate re-tick: RunRespawn calls = %d fires = %d, want 0/0 (anchor advanced)", len(rr.argvs), res.Fires)
		}
	})

	t.Run("failure folds the output tail into the detail", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRoleRespawnRig(t, dir, T)
		rr := &fakeRunRespawn{output: []byte("boom"), err: errors.New("exit status 1")}
		nt := &fakeNotifier{}

		tickOnceR(t, dir, T, fk, nt.notify, rr.run)
		if len(rr.argvs) != 1 {
			t.Fatalf("RunRespawn calls = %d, want 1", len(rr.argvs))
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "respawn-failed: exit status 1: boom" {
			t.Fatalf("log = %+v, want respawn-failed: exit status 1: boom", lines)
		}
		if len(nt.calls) != 0 {
			t.Errorf("notify calls = %d, want 0 (a failed argv respawn does not degrade to notify)", len(nt.calls))
		}
	})
}

// TestTickIfAbsentRespawnDegradeUncommanded: outside the argv branch the
// notify + respawn-uncommanded degrade holds — a role target without a
// respawn command, and a pane target even with one (a dead pane id never
// re-resolves, so a respawn could never land its payload); RunRespawn is
// never invoked for either.
func TestTickIfAbsentRespawnDegradeUncommanded(t *testing.T) {
	t.Run("role target without a respawn command", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRoleRig(t, dir, T)
		rr := &fakeRunRespawn{}
		nt := &fakeNotifier{}
		res := tickOnceR(t, dir, T, fk, nt.notify, rr.run)
		if len(rr.argvs) != 0 {
			t.Errorf("RunRespawn calls = %d, want 0 (no command to run)", len(rr.argvs))
		}
		if len(nt.calls) != 1 {
			t.Errorf("notify calls = %d, want 1 (the degrade path)", len(nt.calls))
		}
		if !hasDiag(res.Diags, "respawn-uncommanded") {
			t.Errorf("diags = %v, want respawn-uncommanded", diagReasons(res.Diags))
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "notified-absent" {
			t.Errorf("log = %+v, want one notified-absent line", lines)
		}
	})

	t.Run("pane target with a respawn command still degrades", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    name: pane sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%%99" }
    payload: "sweep"
    if_absent: respawn
    respawn: ["rk", "operator", "-L", "{server}"]
    created_by: { pane: "%%42", at: %d }
`, T.Add(-2*time.Hour).Unix()))
		fk := newFakeTmux()
		fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
		fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}

		rr := &fakeRunRespawn{}
		nt := &fakeNotifier{}
		res := tickOnceR(t, dir, T, fk, nt.notify, rr.run)
		if len(rr.argvs) != 0 {
			t.Errorf("RunRespawn calls = %d, want 0 (pane targets never respawn)", len(rr.argvs))
		}
		if len(nt.calls) != 1 {
			t.Errorf("notify calls = %d, want 1 (the degrade path)", len(nt.calls))
		}
		if !hasDiag(res.Diags, "respawn-uncommanded") {
			t.Errorf("diags = %v, want respawn-uncommanded", diagReasons(res.Diags))
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "notified-absent" {
			t.Errorf("log = %+v, want one notified-absent line", lines)
		}
	})
}

// tickOnceS is tickOnceN plus the SessionRespawner seam.
func tickOnceS(t *testing.T, dir string, T time.Time, fk *fakeTmux, notifier func(context.Context, string, string, string) error, sessionRespawner func(context.Context, Fire) Outcome) TickResult {
	t.Helper()
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:             fk,
		Notifier:         notifier,
		SessionRespawner: sessionRespawner,
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestTickIfAbsentRespawnSessionTarget: a session-target respawn entry without
// a respawn command and a wired SessionRespawner calls it (no notify, no
// respawn-uncommanded diagnostic) and logs the returned outcome — both success
// and failure.
func TestTickIfAbsentRespawnSessionTarget(t *testing.T) {
	cases := []struct {
		name        string
		outcome     Outcome
		wantOutcome string
	}{
		{"success", Outcome{Status: "respawned"}, "respawned"},
		{"failure", Outcome{Status: "respawn-failed", Detail: "no closed record"}, "respawn-failed: no closed record"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			T := backoffBase
			fk := absentRig(t, dir, T, "respawn")
			rs := &fakeRespawner{outcome: tc.outcome}
			nt := &fakeNotifier{}

			res := tickOnceS(t, dir, T, fk, nt.notify, rs.respawn)
			if len(rs.calls) != 1 {
				t.Fatalf("session respawn calls = %d, want 1", len(rs.calls))
			}
			if got := rs.calls[0]; got.Entry.ID != "a3f9" || got.Server != "live1" {
				t.Errorf("respawn fire = entry %q server %q, want a3f9/live1", got.Entry.ID, got.Server)
			}
			if len(nt.calls) != 0 {
				t.Errorf("notify calls = %d, want 0 (the respawn path never degrades to notify)", len(nt.calls))
			}
			if hasDiag(res.Diags, "respawn-uncommanded") {
				t.Errorf("diags = %v, want no respawn-uncommanded", diagReasons(res.Diags))
			}
			lines := ReadLog(filepath.Join(dir, "live1.log"))
			if len(lines) != 1 || lines[0].Outcome != tc.wantOutcome {
				t.Fatalf("log = %+v, want one %q line", lines, tc.wantOutcome)
			}
		})
	}
}

// TestTickIfAbsentRespawnSessionArgvOverridesResume: a session-target entry
// carrying a respawn argv runs it through RunRespawn — the caller's command
// overrides the session-resume default, so SessionRespawner is never called.
func TestTickIfAbsentRespawnSessionArgvOverridesResume(t *testing.T) {
	dir := t.TempDir()
	T := backoffBase
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    name: sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: session, session: dead }
    payload: "sweep"
    if_absent: respawn
    respawn: ["rk", "operator", "-L", "{server}"]
    created_by: { session: s, pane: "%%42", at: %d }
`, T.Add(-2*time.Hour).Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}

	rr := &fakeRunRespawn{}
	rs := &fakeRespawner{outcome: Outcome{Status: "respawned"}}
	nt := &fakeNotifier{}
	res, err := Tick(context.Background(), Deps{
		Dir: dir,
		Now: func() time.Time { return T },
		ListServers: func(ctx context.Context) ([]string, error) {
			return []string{"live1"}, nil
		},
		Tmux:             fk,
		Notifier:         nt.notify,
		RunRespawn:       rr.run,
		SessionRespawner: rs.respawn,
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"rk", "operator", "-L", "live1"}; len(rr.argvs) != 1 || !reflect.DeepEqual(rr.argvs[0], want) {
		t.Errorf("RunRespawn calls = %v, want one call with %v", rr.argvs, want)
	}
	if len(rs.calls) != 0 {
		t.Errorf("SessionRespawner calls = %d, want 0 (the argv overrides the resume default)", len(rs.calls))
	}
	if len(nt.calls) != 0 || hasDiag(res.Diags, "respawn-uncommanded") {
		t.Errorf("notify calls = %d diags = %v, want neither", len(nt.calls), diagReasons(res.Diags))
	}
	lines := ReadLog(filepath.Join(dir, "live1.log"))
	if len(lines) != 1 || lines[0].Outcome != "respawned" {
		t.Fatalf("log = %+v, want one respawned line", lines)
	}
}

// TestTickIfAbsentRespawnSessionDegradeUnchanged: outside the session-seam
// branch the notify + respawn-uncommanded degrade holds — a nil session seam,
// and a pane target even with the seam wired (pane targets can never respawn)
// both degrade verbatim and never call the seam.
func TestTickIfAbsentRespawnSessionDegradeUnchanged(t *testing.T) {
	t.Run("session target, session respawner nil", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		fk := absentRig(t, dir, T, "respawn")
		nt := &fakeNotifier{}
		res := tickOnceS(t, dir, T, fk, nt.notify, nil)
		if len(nt.calls) != 1 {
			t.Errorf("notify calls = %d, want 1 (the degrade path)", len(nt.calls))
		}
		if !hasDiag(res.Diags, "respawn-uncommanded") {
			t.Errorf("diags = %v, want respawn-uncommanded", diagReasons(res.Diags))
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "notified-absent" {
			t.Errorf("log = %+v, want one notified-absent line", lines)
		}
	})

	t.Run("pane target, session respawner wired but never called", func(t *testing.T) {
		dir := t.TempDir()
		T := backoffBase
		writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    name: pane sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%%99" }
    payload: "sweep"
    if_absent: respawn
    created_by: { pane: "%%42", at: %d }
`, T.Add(-2*time.Hour).Unix()))
		fk := newFakeTmux()
		fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
		fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}

		rs := &fakeRespawner{outcome: Outcome{Status: "respawned"}}
		nt := &fakeNotifier{}
		res := tickOnceS(t, dir, T, fk, nt.notify, rs.respawn)
		if len(rs.calls) != 0 {
			t.Errorf("session respawn calls = %d, want 0 (pane targets never respawn)", len(rs.calls))
		}
		if len(nt.calls) != 1 {
			t.Errorf("notify calls = %d, want 1 (the degrade path)", len(nt.calls))
		}
		if !hasDiag(res.Diags, "respawn-uncommanded") {
			t.Errorf("diags = %v, want respawn-uncommanded", diagReasons(res.Diags))
		}
		lines := ReadLog(filepath.Join(dir, "live1.log"))
		if len(lines) != 1 || lines[0].Outcome != "notified-absent" {
			t.Errorf("log = %+v, want one notified-absent line", lines)
		}
	})
}

// TestTickRateCapCountsRespawn: respawned/respawn-failed log lines count
// toward the per-target rate cap (keyed on the entry id, like every absent
// disposition) — a persistently-dead operator cannot storm respawns.
func TestTickRateCapCountsRespawn(t *testing.T) {
	for _, outcome := range []string{"respawned", "respawned (kickoff undelivered: parked)", "respawn-failed: parked"} {
		t.Run(outcome, func(t *testing.T) {
			dir := t.TempDir()
			T := backoffBase
			// The 1m interval keeps the entry due despite the seeded lines
			// advancing its anchor (the absent-cap test's shape).
			writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    name: operator tick
    schedule: { kind: every, interval: 1m }
    target: { kind: role, role: operator }
    payload: "operator tick"
    if_absent: respawn
    respawn: ["rk", "operator", "-L", "{server}"]
    created_by: { pane: "%%42", at: %d }
`, T.Add(-2*time.Hour).Unix()))
			fk := newFakeTmux()
			fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
			fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
			seedLog(t, filepath.Join(dir, "live1.log"), DefaultTargetRatePerHour, "a3f9", "", outcome, T.Add(-30*time.Minute).Unix())

			rr := &fakeRunRespawn{}
			tickOnceR(t, dir, T, fk, (&fakeNotifier{}).notify, rr.run)
			if len(rr.argvs) != 0 {
				t.Errorf("RunRespawn calls = %d, want 0 (rate-capped)", len(rr.argvs))
			}
			lines := ReadLog(filepath.Join(dir, "live1.log"))
			if last := lines[len(lines)-1]; last.Outcome != "rate-capped" || last.Entry != "a3f9" {
				t.Errorf("last log line = %+v, want the rate-capped line for a3f9", last)
			}
		})
	}
}

// quietLoopLog makes the rig's loop entry not otherwise due at T.
func quietLoopLog(t *testing.T, dir string, entry Entry, T time.Time) {
	t.Helper()
	logPath, _ := LogPath(dir, "dev")
	seedLog(t, logPath, 1, entry.ID, "", OutcomeNoChange, T.Add(-time.Minute).Unix())
}

func wakeMarkerPresent(t *testing.T, dir, slug string) bool {
	t.Helper()
	_, ok, err := ReadWakeMarker(dir, slug)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// TestTickTriggerConsumedExactlyOnce: a marker fires the loop once with the
// trigger reason in the fire and the logged line, the marker is gone before the
// runner returns, and a second tick does not fire again.
func TestTickTriggerConsumedExactlyOnce(t *testing.T) {
	T := backoffBase
	dir, entry, tick := loopTickRig(t, T)
	quietLoopLog(t, dir, entry, T)
	if err := WriteWakeMarker(dir, "dev", "manual", T); err != nil {
		t.Fatal(err)
	}
	var fires []Fire
	markerAtRun := true
	runner := func(ctx context.Context, f Fire) Outcome {
		fires = append(fires, f)
		markerAtRun = wakeMarkerPresent(t, dir, "dev")
		return Outcome{Status: OutcomeNoChange}
	}
	tick(Deps{LoopRunner: runner})
	if len(fires) != 1 || fires[0].Reason != "trigger:manual" {
		t.Fatalf("fires = %+v", fires)
	}
	if markerAtRun {
		t.Error("marker still on disk when the runner was invoked")
	}
	if wakeMarkerPresent(t, dir, "dev") {
		t.Error("marker survived consumption")
	}
	log := readDevLog(t, dir)
	if last := log[len(log)-1]; last.Reason != "trigger:manual" || last.Outcome != OutcomeNoChange {
		t.Errorf("last line = %+v", last)
	}
	tick(Deps{LoopRunner: runner})
	if len(fires) != 1 {
		t.Fatalf("second tick fired again: %+v", fires)
	}
}

// TestTickLoopLineCarriesOutcomeFire: the runner's fire id lands on the loop
// line it produced, and a line from an outcome without one carries none.
func TestTickLoopLineCarriesOutcomeFire(t *testing.T) {
	T := backoffBase
	dir, entry, tick := loopTickRig(t, T)
	quietLoopLog(t, dir, entry, T)
	if err := WriteWakeMarker(dir, "dev", "manual", T); err != nil {
		t.Fatal(err)
	}
	tick(Deps{LoopRunner: func(context.Context, Fire) Outcome {
		return Outcome{Status: OutcomeNoChange, Fire: "20261112T101500-ab12"}
	}})
	if err := WriteWakeMarker(dir, "dev", "manual", T); err != nil {
		t.Fatal(err)
	}
	tick(Deps{LoopRunner: func(context.Context, Fire) Outcome {
		return Outcome{Status: OutcomeSkippedBusy("r")}
	}})
	log := readDevLog(t, dir)
	if len(log) < 3 {
		t.Fatalf("log = %+v", log)
	}
	if got := log[len(log)-2]; got.Fire != "20261112T101500-ab12" || got.Outcome != OutcomeNoChange {
		t.Errorf("no change line = %+v, want the fire id", got)
	}
	if got := log[len(log)-1]; got.Fire != "" {
		t.Errorf("skipped-busy line = %+v, want no fire", got)
	}
}

func TestTickTriggerLeftInPlace(t *testing.T) {
	T := backoffBase
	t.Run("dead server", func(t *testing.T) {
		dir, entry, _ := loopTickRig(t, T)
		quietLoopLog(t, dir, entry, T)
		if err := WriteWakeMarker(dir, "dev", "x", T); err != nil {
			t.Fatal(err)
		}
		ran := false
		_, err := Tick(context.Background(), Deps{
			Dir: dir, Now: func() time.Time { return T }, Tmux: newFakeTmux(),
			ListServers: func(context.Context) ([]string, error) { return []string{"other"}, nil },
			LoopRunner:  func(context.Context, Fire) Outcome { ran = true; return Outcome{Status: OutcomeNoChange} },
		})
		if err != nil {
			t.Fatal(err)
		}
		if ran || !wakeMarkerPresent(t, dir, "dev") {
			t.Errorf("dead server: ran=%v marker present=%v, want untouched", ran, wakeMarkerPresent(t, dir, "dev"))
		}
	})

	t.Run("run in flight", func(t *testing.T) {
		dir, entry, _ := loopTickRig(t, T)
		quietLoopLog(t, dir, entry, T)
		if err := WriteWakeMarker(dir, "dev", "x", T); err != nil {
			t.Fatal(err)
		}
		fk := newFakeTmux()
		fk.sessions["dev"] = []tmux.SessionInfo{{Name: tmux.OperatorSessionName}}
		fk.windows["dev"] = map[string][]tmux.WindowInfo{
			tmux.OperatorSessionName: {{WindowID: "@1", Role: tmux.RoleOperatorRun}},
		}
		fk.runWins["dev"] = []tmux.RunWindow{{WindowID: "@1", Session: tmux.OperatorSessionName, RunID: "20261112T101500-ab12", PaneIDs: []string{"%9"}}}
		ran := false
		_, err := Tick(context.Background(), Deps{
			Dir: dir, Now: func() time.Time { return T }, Tmux: fk,
			ListServers: func(context.Context) ([]string, error) { return []string{"dev"}, nil },
			LoopRunner:  func(context.Context, Fire) Outcome { ran = true; return Outcome{Status: OutcomeNoChange} },
		})
		if err != nil {
			t.Fatal(err)
		}
		if ran || !wakeMarkerPresent(t, dir, "dev") {
			t.Errorf("run in flight: ran=%v marker present=%v", ran, wakeMarkerPresent(t, dir, "dev"))
		}
	})

	t.Run("muted loop entry", func(t *testing.T) {
		dir, entry, tick := loopTickRig(t, T)
		quietLoopLog(t, dir, entry, T)
		if _, err := SetMuted(dir, "dev", entry.ID, true); err != nil {
			t.Fatal(err)
		}
		if err := WriteWakeMarker(dir, "dev", "x", T); err != nil {
			t.Fatal(err)
		}
		ran := false
		tick(Deps{LoopRunner: func(context.Context, Fire) Outcome { ran = true; return Outcome{Status: OutcomeNoChange} }})
		if ran || !wakeMarkerPresent(t, dir, "dev") {
			t.Errorf("muted: ran=%v marker present=%v", ran, wakeMarkerPresent(t, dir, "dev"))
		}
	})

	t.Run("no loop entry", func(t *testing.T) {
		dir := t.TempDir()
		writeEntryFile(t, dir, "dev", sprintfTick(T))
		if err := WriteWakeMarker(dir, "dev", "x", T); err != nil {
			t.Fatal(err)
		}
		fk := newFakeTmux()
		fk.sessions["dev"] = []tmux.SessionInfo{{Name: "work"}}
		fk.windows["dev"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
		fk.alive["dev"] = map[string]bool{"%42": true}
		ran := false
		_, err := Tick(context.Background(), Deps{
			Dir: dir, Now: func() time.Time { return T }, Tmux: fk,
			ListServers: func(context.Context) ([]string, error) { return []string{"dev"}, nil },
			LoopRunner:  func(context.Context, Fire) Outcome { ran = true; return Outcome{Status: OutcomeNoChange} },
		})
		if err != nil {
			t.Fatal(err)
		}
		if ran || !wakeMarkerPresent(t, dir, "dev") {
			t.Errorf("no loop entry: ran=%v marker present=%v", ran, wakeMarkerPresent(t, dir, "dev"))
		}
	})
}

// TestTickTriggerRateCappedStillConsumed: the rate cap suppresses the trigger
// fire, but the marker is consumed and the `rate-capped` line carries the
// trigger reason.
func TestTickTriggerRateCappedStillConsumed(t *testing.T) {
	T := backoffBase
	dir, entry, tick := loopTickRig(t, T)
	logPath, _ := LogPath(dir, "dev")
	seedLog(t, logPath, DefaultTargetRatePerHour, entry.ID, "", OutcomeRan("x", time.Second), T.Add(-30*time.Minute).Unix())
	quietLoopLog(t, dir, entry, T)
	if err := WriteWakeMarker(dir, "dev", "note", T); err != nil {
		t.Fatal(err)
	}
	ran := false
	tick(Deps{LoopRunner: func(context.Context, Fire) Outcome { ran = true; return Outcome{Status: OutcomeNoChange} }})
	if ran {
		t.Fatal("runner called past the rate cap")
	}
	if wakeMarkerPresent(t, dir, "dev") {
		t.Error("rate-capped trigger left the marker behind")
	}
	log := readDevLog(t, dir)
	if last := log[len(log)-1]; last.Outcome != "rate-capped" || last.Reason != "trigger:note" {
		t.Errorf("last line = %+v", last)
	}
}

// TestTickTriggerRemoveFailureIsDiagnostic: a marker that cannot be deleted
// is reported and never fails the tick.
func TestTickTriggerRemoveFailureIsDiagnostic(t *testing.T) {
	T := backoffBase
	dir, entry, tick := loopTickRig(t, T)
	quietLoopLog(t, dir, entry, T)
	// A non-empty directory at the marker path reads as an error and cannot be
	// removed, which stands in for any delete failure.
	markerDir := filepath.Join(dir, "dev.wake")
	if err := os.MkdirAll(filepath.Join(markerDir, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if diags := consumeTrigger(dir, "dev", WakeMarker{Reason: "x"}, []Fire{{Entry: entry, Reason: TriggerFireReason("x")}}); !hasDiag(diags, "wake-marker-remove-failed") {
		t.Fatalf("diags = %v", diagReasons(diags))
	}
	res := tick(Deps{LoopRunner: func(context.Context, Fire) Outcome { return Outcome{Status: OutcomeNoChange} }})
	if !hasDiag(res.Diags, "wake-marker-read-failed") {
		t.Errorf("an unreadable marker must surface a diagnostic: %v", diagReasons(res.Diags))
	}
}

// onceTickYAML is one one-shot aimed at the live pane %42; the format args are
// the deliver policy, the fire time and created_by.at.
const onceTickYAML = `
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once, at: %[2]d }
    target: { kind: pane, pane: "%%42" }
    payload: "re-check the deploy"
    deliver: %[1]s
    created_by: { pane: "%%42", at: %[3]d }
`

// onceRig is livePaneRig with the entry file replaced by one one-shot due at
// `at`.
func onceRig(t *testing.T, dir string, at time.Time, deliver string) *fakeTmux {
	t.Helper()
	fk := livePaneRig(t, dir, at)
	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceTickYAML, deliver, at.Unix(), at.Add(-20*time.Minute).Unix()))
	return fk
}

func loadTickEntries(t *testing.T, dir string) []Entry {
	t.Helper()
	entries, diags := LoadEntries(filepath.Join(dir, "live1.yaml"))
	if len(diags) != 0 {
		t.Fatalf("load diags = %+v", diags)
	}
	return entries
}

// TestTickOnceFiresThenRemovesEntry: nothing happens before the time; the
// first tick after it delivers, stamps the line with the entry's name and
// lateness, and removes the entry.
func TestTickOnceFiresThenRemovesEntry(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := onceRig(t, dir, at, DeliverWhenIdle)
	del := &fakeDeliverer{}
	logPath := filepath.Join(dir, "live1.log")

	if res := tickOnce(t, dir, at.Add(-time.Minute), fk, del); res.Fires != 0 || len(del.fires) != 0 {
		t.Fatalf("early tick: fires = %d deliveries = %d, want 0/0", res.Fires, len(del.fires))
	}
	if got := loadTickEntries(t, dir); len(got) != 1 {
		t.Fatalf("early tick removed the entry: %+v", got)
	}

	now := at.Add(10 * time.Minute)
	if res := tickOnce(t, dir, now, fk, del); res.Fires != 1 || len(del.fires) != 1 {
		t.Fatalf("due tick: fires = %d deliveries = %d, want 1/1", res.Fires, len(del.fires))
	}
	if !del.fires[0].DueAt.Equal(now) {
		t.Errorf("fire DueAt = %v, want the tick time %v (no hold bound)", del.fires[0].DueAt, now)
	}
	lines := ReadLog(logPath)
	if len(lines) != 1 {
		t.Fatalf("log = %+v, want one line", lines)
	}
	if got := lines[0]; got.Outcome != "delivered" || got.Name != "re-check" || got.Late != 600 || got.Target != "%42" ||
		got.At != at.Unix() || got.Pending {
		t.Errorf("line = %+v, want delivered / name re-check / late 600 / target %%42 / at %d / not pending", got, at.Unix())
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Fatalf("entries after the fire = %+v, want none", got)
	}

	// A later tick finds nothing to do.
	if res := tickOnce(t, dir, now.Add(time.Hour), fk, del); res.Fires != 0 || len(del.fires) != 1 {
		t.Errorf("later tick: fires = %d deliveries = %d, want 0/1", res.Fires, len(del.fires))
	}
}

// TestTickOnceHeldKeepsEntry: a busy-pane hold logs nothing and keeps the
// entry; the fire lands on a later tick and the entry is then removed.
func TestTickOnceHeldKeepsEntry(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := onceRig(t, dir, at, DeliverWhenIdle)
	del := &heldAwareDeliverer{outcomes: []Outcome{
		{Status: "held-busy", Detail: "active", Held: true},
		{Status: "held-busy", Detail: "active", Held: true},
		{Status: "delivered"},
	}}
	logPath := filepath.Join(dir, "live1.log")

	// Three hours of holding is past the when-idle bound of any other kind.
	for _, now := range []time.Time{at, at.Add(3 * time.Hour)} {
		tickOnce(t, dir, now, fk, del)
		if lines := ReadLog(logPath); len(lines) != 0 {
			t.Fatalf("held tick at %v logged %+v, want nothing", now, lines)
		}
		if got := loadTickEntries(t, dir); len(got) != 1 {
			t.Fatalf("held tick at %v removed the entry", now)
		}
	}

	tickOnce(t, dir, at.Add(3*time.Hour+30*time.Second), fk, del)
	lines := ReadLog(logPath)
	if len(lines) != 1 || lines[0].Outcome != "delivered" || lines[0].Late != 3*3600+30 {
		t.Fatalf("log = %+v, want one delivered line 10830s late", lines)
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Errorf("entries after delivery = %+v, want none", got)
	}
}

// TestTickOnceFinalOutcomesRemoveEntry: a busy-pane drop and a failed send
// are each the one-shot's single logged outcome, so the entry goes with them.
func TestTickOnceFinalOutcomesRemoveEntry(t *testing.T) {
	cases := []struct {
		name    string
		deliver string
		outcome Outcome
		want    string
	}{
		{"skip-if-busy drop", DeliverSkipIfBusy, Outcome{Status: "skipped-busy", Detail: "active"}, "skipped-busy: active"},
		{"failed send", DeliverImmediate, Outcome{Status: "failed", Detail: "probe"}, "failed: probe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			at := backoffBase
			fk := onceRig(t, dir, at, tc.deliver)
			del := &heldAwareDeliverer{outcomes: []Outcome{tc.outcome}}

			tickOnce(t, dir, at, fk, del)
			lines := ReadLog(filepath.Join(dir, "live1.log"))
			if len(lines) != 1 || lines[0].Outcome != tc.want || lines[0].Name != "re-check" {
				t.Fatalf("log = %+v, want one %q line carrying the name", lines, tc.want)
			}
			if got := loadTickEntries(t, dir); len(got) != 0 {
				t.Fatalf("entries = %+v, want none", got)
			}
			tickOnce(t, dir, at.Add(time.Minute), fk, del)
			if del.calls != 1 {
				t.Errorf("deliverer calls = %d, want 1 (no second attempt)", del.calls)
			}
		})
	}
}

// TestTickOnceSpentEntryRemovedWithoutRefire: a daemon that died between the
// log append and the removal leaves a spent one-shot behind; the next tick
// removes it and does not fire it again.
func TestTickOnceSpentEntryRemovedWithoutRefire(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := onceRig(t, dir, at, DeliverWhenIdle)
	logPath := filepath.Join(dir, "live1.log")
	if err := AppendLog(logPath, LogLine{TS: at.Unix(), Entry: "k7q2", Target: "%42", Reason: string(FireSchedule), Outcome: "delivered", Name: "re-check", At: at.Unix()}); err != nil {
		t.Fatal(err)
	}
	del := &fakeDeliverer{}

	res := tickOnce(t, dir, at.Add(time.Minute), fk, del)
	if len(del.fires) != 0 || res.Fires != 0 {
		t.Fatalf("spent one-shot fired again: deliveries = %d fires = %d", len(del.fires), res.Fires)
	}
	if !hasDiag(res.Diags, DiagOnceSpent) {
		t.Errorf("diags = %v, want %s", diagReasons(res.Diags), DiagOnceSpent)
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Errorf("entries = %+v, want the spent one-shot removed", got)
	}
	if lines := ReadLog(logPath); len(lines) != 1 {
		t.Errorf("log = %+v, want the one original line (removal logs nothing)", lines)
	}
}

// TestTickOnceRemovalLeavesReArmedEntry: the removal guard compares the
// stored schedule, so a one-shot re-armed to a new time is left alone.
func TestTickOnceRemovalLeavesReArmedEntry(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	onceRig(t, dir, at, DeliverWhenIdle)
	stale := loadTickEntries(t, dir)
	spent := []LogLine{{TS: at.Unix(), Entry: "k7q2", Outcome: "delivered", At: at.Unix()}}

	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceTickYAML, DeliverWhenIdle, at.Add(time.Hour).Unix(), at.Add(-20*time.Minute).Unix()))
	if diags := removeSpentOnce(dir, "live1", stale, spent); len(diags) != 0 {
		t.Fatalf("diags = %+v", diags)
	}
	if got := loadTickEntries(t, dir); len(got) != 1 || got[0].Schedule.At != at.Add(time.Hour).Unix() {
		t.Fatalf("entries = %+v, want the re-armed one-shot kept", got)
	}
}

// onceAbsentYAML is one due one-shot whose session target resolves to no
// pane; the format args are the if_absent policy and the fire time.
const onceAbsentYAML = `
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once, at: %[2]d }
    target: { kind: session, session: dead }
    payload: "re-check the deploy"
    deliver: when-idle
    if_absent: %[1]s
    created_by: { pane: "%%42", at: %[2]d }
`

func onceAbsentRig(t *testing.T, dir string, at time.Time, ifAbsent string) *fakeTmux {
	t.Helper()
	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceAbsentYAML, ifAbsent, at.Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	return fk
}

// TestTickOnceAbsentDispositionsRemoveEntry: with the target gone, skip and
// notify are each the one-shot's single logged outcome.
func TestTickOnceAbsentDispositionsRemoveEntry(t *testing.T) {
	for ifAbsent, want := range map[string]string{IfAbsentSkip: "skipped-absent", IfAbsentNotify: "notified-absent"} {
		t.Run(ifAbsent, func(t *testing.T) {
			dir := t.TempDir()
			at := backoffBase
			fk := onceAbsentRig(t, dir, at, ifAbsent)
			nt := &fakeNotifier{}

			tickOnceN(t, dir, at.Add(time.Minute), fk, &fakeDeliverer{}, nt.notify)
			lines := ReadLog(filepath.Join(dir, "live1.log"))
			if len(lines) != 1 || lines[0].Outcome != want || lines[0].Late != 60 {
				t.Fatalf("log = %+v, want one %s line 60s late", lines, want)
			}
			if got := loadTickEntries(t, dir); len(got) != 0 {
				t.Errorf("entries = %+v, want none", got)
			}
		})
	}
}

// onceRoleRespawnYAML is one due one-shot aimed at a role no window carries,
// with a respawn command; the format arg is the fire time.
const onceRoleRespawnYAML = `
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once, at: %[1]d }
    target: { kind: role, role: operator }
    payload: "re-check the deploy"
    deliver: when-idle
    if_absent: respawn
    respawn: ["rk", "operator", "-L", "{server}"]
    created_by: { pane: "%%42", at: %[1]d }
`

// TestTickOnceRespawnCommandKeepsEntryUntilDelivered: a respawn command
// brings the target back and delivers nothing, so its line is marked pending
// and the one-shot stays; the next tick finds the revived target, delivers,
// and removes the entry.
func TestTickOnceRespawnCommandKeepsEntryUntilDelivered(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceRoleRespawnYAML, at.Unix()))
	fk := newFakeTmux()
	fk.sessions["live1"] = []tmux.SessionInfo{{Name: "work"}}
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5"}}}
	rr := &fakeRunRespawn{}
	nt := &fakeNotifier{}
	logPath := filepath.Join(dir, "live1.log")

	tickOnceR(t, dir, at, fk, nt.notify, rr.run)
	lines := ReadLog(logPath)
	if len(rr.argvs) != 1 || len(lines) != 1 || lines[0].Outcome != "respawned" || !lines[0].Pending || lines[0].At != at.Unix() {
		t.Fatalf("respawn calls = %d log = %+v, want one pending respawned receipt", len(rr.argvs), lines)
	}
	if got := loadTickEntries(t, dir); len(got) != 1 {
		t.Fatalf("entries after the respawn = %+v, want the one-shot kept", got)
	}

	// The respawned window now carries the role and an idle agent pane.
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5", Role: RoleOperator}}}
	fk.agent["live1"] = map[string]string{"@5": "%42"}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: at.Unix()}}
	del := &fakeDeliverer{}
	tickOnce(t, dir, at.Add(30*time.Second), fk, del)
	if len(del.fires) != 1 {
		t.Fatalf("deliveries after the respawn = %d, want 1", len(del.fires))
	}
	lines = ReadLog(logPath)
	if len(lines) != 2 || lines[1].Outcome != "delivered" || lines[1].Pending {
		t.Fatalf("log = %+v, want the pending respawn then a settling delivery", lines)
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Errorf("entries after delivery = %+v, want none", got)
	}
}

// TestTickOnceSessionResumeSettlesTheTimer: resuming a closed session types
// the payload as part of the resume, so its `respawned` line is the one-shot's
// delivery — the entry goes, and the revived session is not sent the payload
// a second time.
func TestTickOnceSessionResumeSettlesTheTimer(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := onceAbsentRig(t, dir, at, IfAbsentRespawn)
	nt := &fakeNotifier{}
	rs := &fakeRespawner{outcome: Outcome{Status: "respawned", Detail: "resumed dead in @7"}}
	logPath := filepath.Join(dir, "live1.log")

	tickOnceS(t, dir, at, fk, nt.notify, rs.respawn)
	lines := ReadLog(logPath)
	if len(rs.calls) != 1 || len(lines) != 1 || lines[0].Outcome != "respawned: resumed dead in @7" || lines[0].Pending {
		t.Fatalf("respawner calls = %d log = %+v, want one settled respawned line", len(rs.calls), lines)
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Fatalf("entries after the resume = %+v, want the one-shot removed", got)
	}

	// The resumed session now resolves; nothing is left to deliver to it.
	fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{
		WindowID: "@5",
		Panes:    []tmux.PaneInfo{{PaneID: "%42", AgentState: tmux.AgentStateIdle, AgentSessionRef: "dead"}},
	}}}
	fk.panes["live1"] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle, AgentStateEpoch: at.Unix()}}
	del := &fakeDeliverer{}
	tickOnce(t, dir, at.Add(30*time.Second), fk, del)
	if len(del.fires) != 0 {
		t.Errorf("deliveries after the resume = %d, want 0 (the resume already typed the payload)", len(del.fires))
	}
}

// onceBesideEveryYAML is a one-shot and an hourly entry on the same pane; the
// format args are the one-shot's time and the hourly entry's created_by.at.
const onceBesideEveryYAML = `
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once, at: %[1]d }
    target: { kind: pane, pane: "%%42" }
    payload: "re-check the deploy"
    deliver: when-idle
    created_by: { pane: "%%42", at: %[1]d }
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%%42" }
    payload: "sweep"
    deliver: immediate
    created_by: { pane: "%%42", at: %[2]d }
`

// fillLogBelowCap appends lines for another entry until the log is within one
// short line of its cap, so the next append of any real line crosses it and
// everything already in the log sits in the half a trim drops.
func fillLogBelowCap(t *testing.T, logPath string) {
	t.Helper()
	size := func() int64 {
		st, err := os.Stat(logPath)
		if err != nil {
			t.Fatal(err)
		}
		return st.Size()
	}
	appendWhileRoom := func(line LogLine) {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		for size()+int64(len(data))+1 <= logCapBytes {
			if err := appendLogLine(logPath, line); err != nil {
				t.Fatal(err)
			}
		}
	}
	appendWhileRoom(LogLine{Entry: "zz99", Target: "%7", Reason: "schedule", Outcome: "failed: " + strings.Repeat("x", 400)})
	appendWhileRoom(LogLine{Entry: "zz99"})
}

func countEntryLines(lines []LogLine, entryID string) int {
	n := 0
	for _, l := range lines {
		if l.Entry == entryID {
			n++
		}
	}
	return n
}

// TestTickOnceReceiptSurvivesLogTrim: while a spent one-shot's removal is
// held up by the entry lock, another entry's delivery rotates the log through
// the tick itself. The tick exempts the one-shot's receipt from that trim, so
// the timer stays spent and is never delivered a second time.
func TestTickOnceReceiptSurvivesLogTrim(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := livePaneRig(t, dir, at)
	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceBesideEveryYAML, at.Unix(), at.Unix()))
	del := &fakeDeliverer{}
	logPath := filepath.Join(dir, "live1.log")
	lock := holdEntryLock(t, dir)
	deliveriesOf := func(id string) int {
		n := 0
		for _, f := range del.fires {
			if f.Entry.ID == id {
				n++
			}
		}
		return n
	}

	// Tick 1: the one-shot fires; its removal waits on the entry lock.
	tickOnce(t, dir, at, fk, del)
	if deliveriesOf("k7q2") != 1 || deliveriesOf("a3f9") != 0 {
		t.Fatalf("tick 1 deliveries = %d one-shot / %d hourly, want 1 / 0", deliveriesOf("k7q2"), deliveriesOf("a3f9"))
	}

	// The log fills to the brim behind the receipt, then tick 2's hourly
	// delivery crosses the cap and trims — with the lock still held.
	fillLogBelowCap(t, logPath)
	tickOnce(t, dir, at.Add(time.Hour), fk, del)
	if deliveriesOf("a3f9") != 1 {
		t.Fatalf("tick 2 hourly deliveries = %d, want 1", deliveriesOf("a3f9"))
	}
	st, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := ReadLog(logPath)
	if st.Size() > logCapBytes/2+4096 {
		t.Fatalf("log is %d bytes after tick 2, want it trimmed to about half the cap", st.Size())
	}
	if countEntryLines(lines, "k7q2") != 1 {
		t.Fatalf("one-shot lines after the trim = %d, want its receipt kept", countEntryLines(lines, "k7q2"))
	}
	if deliveriesOf("k7q2") != 1 {
		t.Fatalf("one-shot deliveries after tick 2 = %d, want 1", deliveriesOf("k7q2"))
	}

	// Tick 3, lock released: the one-shot is removed, not fired again.
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	tickOnce(t, dir, at.Add(time.Hour+DefaultTickInterval), fk, del)
	if deliveriesOf("k7q2") != 1 {
		t.Errorf("one-shot deliveries = %d, want 1 (the receipt outlived the trim)", deliveriesOf("k7q2"))
	}
	entries := loadTickEntries(t, dir)
	if len(entries) != 1 || entries[0].ID != "a3f9" {
		t.Errorf("entries = %+v, want only the hourly entry left", entries)
	}
}

// TestTickOnceHeldBackWhileLogUnreadable: a log that exists but cannot be read
// hides whether a one-shot has fired, so the tick holds it back instead of
// treating the missing history as "never fired"; once the log reads again the
// spent timer is removed without a second delivery.
func TestTickOnceHeldBackWhileLogUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not restrict root")
	}
	dir := t.TempDir()
	at := backoffBase
	fk := onceRig(t, dir, at, DeliverWhenIdle)
	del := &fakeDeliverer{}
	logPath := filepath.Join(dir, "live1.log")
	lock := holdEntryLock(t, dir)

	tickOnce(t, dir, at, fk, del)
	if len(del.fires) != 1 {
		t.Fatalf("deliveries = %d, want 1", len(del.fires))
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(logPath, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(logPath, 0o600) })
	res := tickOnce(t, dir, at.Add(DefaultTickInterval), fk, del)
	if len(del.fires) != 1 {
		t.Fatalf("deliveries with the log unreadable = %d, want 1 (no second send)", len(del.fires))
	}
	if !hasDiag(res.Diags, DiagOnceHistoryUnreadable) || !hasDiag(res.Diags, DiagLogUnreadable) {
		t.Errorf("diags = %v, want %s and %s", diagReasons(res.Diags), DiagOnceHistoryUnreadable, DiagLogUnreadable)
	}
	if got := loadTickEntries(t, dir); len(got) != 1 {
		t.Fatalf("entries with the log unreadable = %+v, want the one-shot kept", got)
	}

	if err := os.Chmod(logPath, 0o600); err != nil {
		t.Fatal(err)
	}
	tickOnce(t, dir, at.Add(2*DefaultTickInterval), fk, del)
	if len(del.fires) != 1 {
		t.Errorf("deliveries after the log reads again = %d, want 1", len(del.fires))
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Errorf("entries = %+v, want the spent one-shot removed", got)
	}
}

// TestTickOnceRemovalRetriesBusyEntries: with the entry lock held, the fire
// is still logged and the removal waits; the next tick removes the entry
// without firing it a second time.
func TestTickOnceRemovalRetriesBusyEntries(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := onceRig(t, dir, at, DeliverWhenIdle)
	del := &fakeDeliverer{}
	lock := holdEntryLock(t, dir)

	res := tickOnce(t, dir, at, fk, del)
	if res.Fires != 1 || len(del.fires) != 1 {
		t.Fatalf("busy tick: fires = %d deliveries = %d, want 1/1", res.Fires, len(del.fires))
	}
	if hasDiag(res.Diags, DiagOnceRemoveFailed) {
		t.Errorf("busy tick reported a removal failure: %v", diagReasons(res.Diags))
	}
	if got := loadTickEntries(t, dir); len(got) != 1 {
		t.Fatal("tick removed the one-shot while the entry lock was held")
	}

	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	tickOnce(t, dir, at.Add(DefaultTickInterval), fk, del)
	if len(del.fires) != 1 {
		t.Errorf("deliveries = %d, want 1 (the retry must not fire again)", len(del.fires))
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Errorf("entries = %+v, want the one-shot removed once the lock was released", got)
	}
}

// onceBesideUnreadableYAML is a valid one-shot beside a sibling whose time
// cannot be decoded; the format arg is the valid one-shot's time.
const onceBesideUnreadableYAML = `
entries:
  - id: k7q2
    name: re-check
    schedule: { kind: once, at: %[1]d }
    target: { kind: pane, pane: "%%42" }
    payload: "re-check the deploy"
    deliver: when-idle
    created_by: { pane: "%%42", at: %[1]d }
  - id: brk1
    name: typo
    schedule: { kind: once, at: later }
    target: { kind: pane, pane: "%%42" }
    payload: "never loads"
`

// TestTickOnceReceiptStampedFromFiredEntry: a sibling entry the file cannot
// decode must not change the receipt of a one-shot that does fire — the line
// carries the fired entry's own name and time, so the timer is spent and is
// never delivered again. The removal waits (a file with an undecodable entry
// refuses to be rewritten) and lands once the sibling is repaired.
func TestTickOnceReceiptStampedFromFiredEntry(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := livePaneRig(t, dir, at)
	writeEntryFile(t, dir, "live1", fmt.Sprintf(onceBesideUnreadableYAML, at.Unix()))
	del := &fakeDeliverer{}
	entryFile := func() string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "live1.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	res := tickOnce(t, dir, at.Add(time.Minute), fk, del)
	lines := ReadLog(filepath.Join(dir, "live1.log"))
	if len(del.fires) != 1 || len(lines) != 1 {
		t.Fatalf("deliveries = %d log = %+v, want one delivery and its line", len(del.fires), lines)
	}
	if got := lines[0]; got.Entry != "k7q2" || got.Name != "re-check" || got.At != at.Unix() || got.Late != 60 {
		t.Errorf("line = %+v, want the fired entry's name, time and lateness", got)
	}
	if !hasDiag(res.Diags, DiagOnceRemoveFailed) {
		t.Errorf("diags = %v, want %s while the file refuses to be rewritten", diagReasons(res.Diags), DiagOnceRemoveFailed)
	}

	tickOnce(t, dir, at.Add(time.Minute+DefaultTickInterval), fk, del)
	if len(del.fires) != 1 {
		t.Fatalf("deliveries after the next tick = %d, want 1 (the receipt spends the timer)", len(del.fires))
	}
	if !strings.Contains(entryFile(), "id: k7q2") {
		t.Fatal("the fired one-shot left the file although the file could not be rewritten")
	}

	// The sibling's time is put right: the spent one-shot is now removed, and
	// still not delivered a second time.
	writeEntryFile(t, dir, "live1", strings.Replace(entryFile(), "at: later", fmt.Sprintf("at: %d", at.Add(24*time.Hour).Unix()), 1))
	tickOnce(t, dir, at.Add(time.Minute+2*DefaultTickInterval), fk, del)
	if len(del.fires) != 1 {
		t.Errorf("deliveries after the repair = %d, want 1", len(del.fires))
	}
	if got := entryFile(); strings.Contains(got, "id: k7q2") || !strings.Contains(got, "id: brk1") {
		t.Errorf("entry file = %s, want the fired one-shot removed and the sibling left", got)
	}
}

// TestTickTranscribedRunLineIsNeverAOneShotReceipt: a finished operator run
// is logged under the id its entry had when it launched. If that id now
// belongs to a one-shot, the run's line must not pick up the timer's name and
// time — it would read as the timer's receipt and remove it unfired.
func TestTickTranscribedRunLineIsNeverAOneShotReceipt(t *testing.T) {
	dir := t.TempDir()
	at := backoffBase
	fk := onceRig(t, dir, at, DeliverWhenIdle)
	del := &fakeDeliverer{}
	logPath := filepath.Join(dir, "live1.log")
	transcribed := false

	tick := func(now time.Time) {
		t.Helper()
		if _, err := Tick(context.Background(), Deps{
			Dir:         dir,
			Now:         func() time.Time { return now },
			ListServers: func(context.Context) ([]string, error) { return []string{"live1"}, nil },
			Tmux:        fk,
			Deliverer:   del,
			LoopTranscribe: func(context.Context, string) []LogLine {
				if transcribed {
					return nil
				}
				transcribed = true
				return []LogLine{{Entry: "k7q2", Reason: string(FireSchedule), Outcome: "ran: no change", Run: "run-1"}}
			},
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Twenty minutes before the timer's time, the old run's outcome lands.
	tick(at.Add(-20 * time.Minute))
	lines := ReadLog(logPath)
	if len(lines) != 1 || lines[0].Run != "run-1" {
		t.Fatalf("log = %+v, want the one transcribed run line", lines)
	}
	if got := lines[0]; got.At != 0 || got.Name != "" || got.Late != 0 {
		t.Errorf("run line = %+v, want no one-shot fields", got)
	}
	if got := loadTickEntries(t, dir); len(got) != 1 {
		t.Fatalf("entries = %+v, want the unfired one-shot kept", got)
	}

	tick(at)
	if len(del.fires) != 1 {
		t.Errorf("deliveries at the timer's time = %d, want 1", len(del.fires))
	}
	if got := loadTickEntries(t, dir); len(got) != 0 {
		t.Errorf("entries after the fire = %+v, want none", got)
	}
}

func TestTickPlanSubscription(t *testing.T) {
	for _, policy := range []string{"hold", IfAbsentRespawn, IfAbsentSkip} {
		t.Run(policy, func(t *testing.T) {
			dir := t.TempDir()
			at := backoffBase
			fk := livePaneRig(t, dir, at)
			writeEntryFile(t, dir, "live1", "entries: []\n")
			e := planSubscription(at)
			e.Name, e.Payload = "auth completed", "Review the plan."
			e.Deliver = DeliverWhenIdle
			if policy != "hold" {
				e.Target = Target{Kind: TargetRole, Role: RoleOperator}
				e.IfAbsent = policy
			}
			if policy == IfAbsentRespawn {
				e.Respawn = []string{"rk", "operator", "-L", "{server}"}
			}
			e, err := Add(dir, "live1", e)
			if err != nil {
				t.Fatal(err)
			}
			ev := Event{ID: "plan-done:auth:1", Kind: EventPlanDone, TS: at.Unix(), Group: "auth", Items: 2}
			if err := AppendEvent(dir, "live1", ev); err != nil {
				t.Fatal(err)
			}
			logPath := filepath.Join(dir, "live1.log")
			rr := &fakeRunRespawn{}
			switch policy {
			case "hold":
				del := &heldAwareDeliverer{outcomes: []Outcome{{Status: "held-busy", Held: true}}}
				tickOnce(t, dir, at, fk, del)
				if lines := OwnDeliveries(ReadLog(logPath), e.ID); len(lines) != 0 {
					t.Fatalf("held tick logged %+v", lines)
				}
			case IfAbsentRespawn:
				tickOnceR(t, dir, at, fk, (&fakeNotifier{}).notify, rr.run)
				lines := OwnDeliveries(ReadLog(logPath), e.ID)
				if len(rr.argvs) != 1 || len(lines) != 1 || !lines[0].Pending || lines[0].Event != ev.ID {
					t.Fatalf("respawn calls = %v, log = %+v", rr.argvs, lines)
				}
			}
			if !entryPresent(loadTickEntries(t, dir), e.ID) {
				t.Fatal("entry removed before a final outcome")
			}

			if policy == IfAbsentRespawn {
				fk.windows["live1"] = map[string][]tmux.WindowInfo{"work": {{WindowID: "@5", Role: RoleOperator}}}
				fk.agent["live1"] = map[string]string{"@5": "%42"}
			}
			del := &fakeDeliverer{}
			tickOnce(t, dir, at.Add(time.Minute), fk, del)
			lines := OwnDeliveries(ReadLog(logPath), e.ID)
			if len(lines) == 0 {
				t.Fatal("no final receipt")
			}
			wantOutcome := "delivered"
			if policy == IfAbsentSkip {
				wantOutcome = "skipped-absent"
			} else if len(del.fires) != 1 || del.fires[0].Text() != "Review the plan.\n\n[rk event] plan-done server=live1 group=auth items=2 prs=none" {
				t.Fatalf("deliveries = %+v", del.fires)
			}
			last := lines[len(lines)-1]
			if last.Outcome != wantOutcome || last.Pending || last.Event != ev.ID || last.Name != e.Name ||
				last.Reason != "event:plan-done" || last.At != 0 || last.Late != 60 {
				t.Fatalf("bad final receipt: %+v", last)
			}
			if entryPresent(loadTickEntries(t, dir), e.ID) {
				t.Fatal("entry survived its final receipt")
			}
		})
	}
}

func entryPresent(entries []Entry, id string) bool {
	for _, e := range entries {
		if e.ID == id {
			return true
		}
	}
	return false
}

func TestReworkTickRetainsHeldAgentStateWake(t *testing.T) {
	dir := t.TempDir()
	now := backoffBase
	fk := livePaneRig(t, dir, now)
	writeEntryFile(t, dir, "live1", `
entries:
  - id: a3f9
    schedule: {kind: every, interval: 1h}
    target: {kind: pane, pane: "%42"}
    wake_on: {event: agent-state-change, scope: server, debounce: 1s}
    payload: "sweep"
    deliver: when-idle
    created_by: {at: 1700000000}
    if_absent: skip
`)
	worker := func(state tmux.AgentState) {
		fk.windows["live1"]["work"] = []tmux.WindowInfo{{WindowID: "@5", Panes: []tmux.PaneInfo{{PaneID: "%8", AgentState: state}}}}
	}
	deliverer := &heldAwareDeliverer{outcomes: []Outcome{{Status: "held-busy", Detail: "draft present", Held: true}, {Status: "delivered"}}}
	worker(tmux.AgentStateActive)
	tickOnce(t, dir, now, fk, deliverer)
	worker(tmux.AgentStateIdle)
	res := tickOnce(t, dir, now.Add(time.Second), fk, deliverer)
	if deliverer.calls != 1 || !hasDiag(res.Diags, "delivery-held") {
		t.Fatalf("first wake was not held: %d calls, diagnostics %v", deliverer.calls, diagReasons(res.Diags))
	}
	worker(tmux.AgentStateActive)
	for i := 2; i <= 3; i++ {
		tickOnce(t, dir, now.Add(time.Duration(i)*time.Second), fk, deliverer)
	}
	lines := ReadLog(filepath.Join(dir, "live1.log"))
	if deliverer.calls != 2 || len(lines) != 1 || lines[0].Outcome != "delivered" {
		t.Fatalf("held wake did not settle exactly once: %d calls, log %+v", deliverer.calls, lines)
	}
}

func TestReworkTickKeepsRestoredSessionAfterSkippedPayload(t *testing.T) {
	dir := t.TempDir()
	now := backoffBase
	fk := absentRig(t, dir, now, IfAbsentRespawn)
	writeEntryFile(t, dir, "live1", fmt.Sprintf(`
entries:
  - id: a3f9
    schedule: {kind: every, interval: 1h}
    target: {kind: session, session: dead}
    payload: "sweep"
    deliver: skip-if-busy
    if_absent: respawn
    created_by: {session: s, pane: "%%42", at: %d}
`, now.Add(-OrphanTTL-time.Hour).Unix()))
	outcome := BlockedDelivery(Fire{Entry: Entry{Deliver: DeliverSkipIfBusy}}, now, "draft present")
	outcome.Restored = true
	respawner := &fakeRespawner{outcome: outcome}
	tickOnceS(t, dir, now, fk, (&fakeNotifier{}).notify, respawner.respawn)
	entries, diags := LoadEntries(filepath.Join(dir, "live1.yaml"))
	if len(diags) != 0 || len(respawner.calls) != 1 || len(entries) != 1 {
		t.Fatalf("restored session lost its schedule: calls=%d entries=%+v diagnostics=%v", len(respawner.calls), entries, diags)
	}
}

func TestReworkCycleTwoWakeSettledBeforeCursorWrite(t *testing.T) {
	now := backoffBase
	dir := t.TempDir()
	fk := livePaneRig(t, dir, now)
	yaml := strings.Replace(tickEntryYAML, "    deliver: immediate", "    deliver: immediate\n    wake_on: { event: agent-state-change, scope: server, debounce: 60s }", 1)
	writeEntryFile(t, dir, "live1", fmt.Sprintf(yaml, now.Unix()))
	worker := []tmux.PaneInfo{{PaneID: "%20", AgentState: tmux.AgentStateActive}}
	fk.windows["live1"]["work"][0].Panes = worker
	d := &heldAwareDeliverer{outcomes: []Outcome{{Held: true, Status: "held-busy"}, {Status: "delivered"}}}
	tickOnce(t, dir, now, fk, d)
	worker[0].AgentState = tmux.AgentStateIdle
	due := now.Add(time.Second + 100*time.Millisecond)
	tickOnce(t, dir, due, fk, d)
	cursorPath := filepath.Join(dir, "live1.cursor.yaml")
	held, ok := ReadWakeCursor(cursorPath)
	if !ok || !held.Entries["a3f9"].pendingTime().Equal(due) || d.calls != 1 {
		t.Fatalf("initial fixture not pending: %+v %d", held, d.calls)
	}
	logPath := filepath.Join(dir, "live1.log")
	// A different receipt in the same second must leave this wake pending.
	if err := AppendLog(logPath, LogLine{
		TS: due.Unix(), Entry: "a3f9", Outcome: "delivered", Reason: string(FireWake),
		WakeAt: due.Add(-time.Millisecond),
	}); err != nil {
		t.Fatal(err)
	}
	tickOnce(t, dir, now.Add(2*time.Second), fk, d)
	lines := ReadLog(logPath)
	if d.calls != 2 || len(lines) != 2 || !lines[1].WakeAt.Equal(due) {
		t.Fatalf("no matching disposition before restart: attempts=%d log=%+v", d.calls, lines)
	}
	// The log append is durable, then the service exits before WriteWakeCursor.
	if err := WriteWakeCursor(cursorPath, held); err != nil {
		t.Fatal(err)
	}
	tickOnce(t, dir, now.Add(3*time.Second), fk, d)
	if lines := ReadLog(logPath); d.calls != 2 || len(lines) != 2 {
		t.Fatalf("same wake was delivered again inside debounce; attempts=%d log=%+v", d.calls, lines)
	}
}

func TestReworkCycleThreeNextWakeAfterReceipt(t *testing.T) {
	for _, crash := range []bool{false, true} {
		t.Run(fmt.Sprintf("restart=%t", crash), func(t *testing.T) {
			now, dir := backoffBase, t.TempDir()
			fk := livePaneRig(t, dir, now)
			data := strings.Replace(tickEntryYAML, "    deliver: immediate", "    deliver: immediate\n    wake_on: { event: agent-state-change, scope: server, debounce: 60s }", 1)
			writeEntryFile(t, dir, "live1", fmt.Sprintf(data, now.Unix()))
			workers := []tmux.PaneInfo{{PaneID: "%20", AgentState: tmux.AgentStateActive}, {PaneID: "%21", AgentState: tmux.AgentStateActive}}
			fk.windows["live1"]["work"][0].Panes = workers
			d := &heldAwareDeliverer{outcomes: []Outcome{{Held: true, Status: "held-busy"}, {Status: "delivered"}}}
			tickOnce(t, dir, now, fk, d)
			workers[0].AgentState = tmux.AgentStateIdle
			tickOnce(t, dir, now.Add(time.Second), fk, d)
			path := filepath.Join(dir, "live1.cursor.yaml")
			held, ok := ReadWakeCursor(path)
			if !ok || held.Entries["a3f9"].pendingTime().IsZero() {
				t.Fatal("fixture did not hold initial wake")
			}
			tickOnce(t, dir, now.Add(2*time.Second), fk, d)
			if d.calls != 2 {
				t.Fatal("initial wake failed to settle")
			}
			if crash {
				if err := WriteWakeCursor(path, held); err != nil {
					t.Fatal(err)
				}
			}
			workers[1].AgentState = tmux.AgentStateIdle
			tickOnce(t, dir, now.Add(3*time.Second), fk, d)
			if d.calls != 2 {
				t.Fatal("debounce did not hold second worker's wake")
			}
			tickOnce(t, dir, now.Add(65*time.Second), fk, d)
			if d.calls != 3 {
				t.Fatalf("second worker wake missing after debounce: attempts=%d, log=%+v", d.calls, ReadLog(filepath.Join(dir, "live1.log")))
			}
		})
	}
}

func TestTickAbsentForeignTargets(t *testing.T) {
	for _, tc := range []struct {
		name, policy, kind, wantOutcome string
		argv, targetLive, wantNotify    bool
	}{
		{"skip", IfAbsentSkip, TargetRole, "skipped-absent", false, false, false},
		{"notify", IfAbsentNotify, TargetRole, "notified-absent", false, false, true},
		{"argv", IfAbsentRespawn, TargetRole, "respawned", true, false, false},
		{"resume dead", IfAbsentRespawn, TargetSession, "notified-absent", false, false, true},
		{"resume live", IfAbsentRespawn, TargetSession, "respawned", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			now := backoffBase
			entry := Entry{
				Schedule:  Schedule{Kind: ScheduleEvery, Interval: Duration{time.Hour}},
				Target:    Target{Kind: tc.kind, Role: "conductor", Session: "ref", Server: "home"},
				Payload:   "tick",
				IfAbsent:  tc.policy,
				CreatedBy: CreatedBy{At: now.Add(-2 * time.Hour).Unix()},
			}
			if tc.argv {
				entry.Respawn = []string{"rk", "operator", "-L", "{server}"}
			}
			if _, err := Add(dir, "work", entry); err != nil {
				t.Fatal(err)
			}
			fk := newFakeTmux()
			fk.sessions["work"] = []tmux.SessionInfo{{Name: "operator"}}
			fk.windows["work"] = map[string][]tmux.WindowInfo{"operator": {{WindowID: "@1", Role: RoleOperator}}}
			exec := &fakeRunRespawn{}
			resume := &fakeRespawner{outcome: Outcome{Status: "respawned"}}
			live := []string{"work"}
			if tc.targetLive {
				live = append(live, "home")
			}
			var notified int
			result, err := Tick(context.Background(), Deps{
				Dir: dir, Now: func() time.Time { return now }, Tmux: fk,
				ListServers:      func(context.Context) ([]string, error) { return live, nil },
				RunRespawn:       exec.run,
				SessionRespawner: resume.respawn,
				Notifier: func(_ context.Context, _, body, url string) error {
					notified++
					if body != "target absent on home (entry on work)" || url != "/work/1?tab=cron" {
						t.Errorf("notify body = %q, URL = %q", body, url)
					}
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			lines := ReadLog(filepath.Join(dir, "work.log"))
			if len(lines) != 1 || lines[0].Outcome != tc.wantOutcome || lines[0].TargetServer != "home" {
				t.Fatalf("lines = %+v, want %q for home", lines, tc.wantOutcome)
			}
			if (notified == 1) != tc.wantNotify || (len(resume.calls) == 1) != tc.targetLive ||
				(len(exec.argvs) == 1) != tc.argv {
				t.Errorf("notified = %d, resume calls = %v, argv calls = %v", notified, resume.calls, exec.argvs)
			}
			if tc.argv && !reflect.DeepEqual(exec.argvs, [][]string{{"rk", "operator", "-L", "home"}}) {
				t.Errorf("respawn argv = %v", exec.argvs)
			}
			if tc.targetLive && len(resume.calls) == 1 && resume.calls[0].TargetServer() != "home" {
				t.Errorf("resume fire = %+v", resume.calls[0])
			}
			if !tc.targetLive && fk.callsFor("home") != 0 {
				t.Errorf("dead target received tmux calls: %v", fk.calls)
			}
			if tc.kind == TargetSession && !tc.targetLive && !hasDiag(result.Diags, "respawn-server-not-live") {
				t.Errorf("missing degrade diagnostic: %+v", result.Diags)
			}
		})
	}
}

func TestTickRateCapUsesTargetServerAndPane(t *testing.T) {
	for _, tc := range []struct {
		targetServer, loggedServer, wantOutcome string
	}{
		{"home", "", "delivered"},
		{"home", "home", "rate-capped"},
		{"live1", "", "rate-capped"},
	} {
		t.Run(tc.targetServer+"/"+tc.loggedServer, func(t *testing.T) {
			dir := t.TempDir()
			now := backoffBase
			body := strings.Replace(sprintfTick(now), `pane: "%42" }`, `pane: "%42", server: `+tc.targetServer+` }`, 1)
			writeEntryFile(t, dir, "live1", body)
			fk := newFakeTmux()
			fk.alive[tc.targetServer] = map[string]bool{"%42": true}
			fk.panes[tc.targetServer] = map[string]tmux.PaneFacts{"%42": {AgentState: tmux.AgentStateIdle}}
			logPath := filepath.Join(dir, "live1.log")
			for range DefaultTargetRatePerHour {
				line := LogLine{
					TS: now.Add(-time.Minute).Unix(), Entry: "zzzz", Target: "%42",
					TargetServer: tc.loggedServer, Outcome: "delivered",
				}
				if err := AppendLog(logPath, line); err != nil {
					t.Fatal(err)
				}
			}
			del := &fakeDeliverer{}
			_, err := Tick(context.Background(), Deps{
				Dir: dir, Now: func() time.Time { return now }, Tmux: fk, Deliverer: del,
				ListServers: func(context.Context) ([]string, error) { return []string{"live1", "home"}, nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			lines := ReadLog(logPath)
			last := lines[len(lines)-1]
			wantServer := tc.targetServer
			if wantServer == "live1" {
				wantServer = ""
			}
			if last.Entry != "a3f9" || last.Outcome != tc.wantOutcome || last.TargetServer != wantServer ||
				(len(del.fires) == 1) != (tc.wantOutcome == "delivered") {
				t.Fatalf("last line = %+v, deliveries = %+v; want %s on %q", last, del.fires, tc.wantOutcome, wantServer)
			}
		})
	}
}

func setFreshRoleWindow(f *fakeTmux, server, window, pane string, epoch int64) {
	f.sessions[server] = []tmux.SessionInfo{{Name: "agents"}}
	f.windows[server] = map[string][]tmux.WindowInfo{"agents": {{
		WindowID: window, Role: "conductor", Panes: []tmux.PaneInfo{{PaneID: pane}},
	}}}
	f.agent[server] = map[string]string{window: pane}
	f.panes[server] = map[string]tmux.PaneFacts{pane: {AgentState: tmux.AgentStateIdle, AgentStateEpoch: epoch}}
}

func freshTickRig(t *testing.T, target string) (Deps, *fakeTmux, *fakeDeliverer) {
	t.Helper()
	dir := t.TempDir()
	e := freshTestEntry(backoffBase.Unix())
	e.Deliver = DeliverWhenIdle
	servers := []string{"live1"}
	if target != "live1" {
		e.Target.Server = target
		servers = append(servers, target)
	}
	if err := saveEntries(filepath.Join(dir, "live1.yaml"), []Entry{e}); err != nil {
		t.Fatal(err)
	}
	f, del := newFakeTmux(), &fakeDeliverer{}
	setFreshRoleWindow(f, target, "@3", "%4", backoffBase.Add(-2*time.Hour).Unix())
	return Deps{
		Dir: dir, Now: func() time.Time { return backoffBase.Add(500 * time.Millisecond) },
		ListServers: func(context.Context) ([]string, error) { return servers, nil },
		Tmux:        f, Deliverer: del,
	}, f, del
}

func freshTick(t *testing.T, deps Deps) TickResult {
	t.Helper()
	res, err := Tick(context.Background(), deps)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestTickFreshRestart(t *testing.T) {
	for _, tc := range []struct {
		name, target, output, outcome string
	}{
		{"local", "live1", "", "respawned (fresh: idle 2h0m0s)"},
		{"foreign with missed kickoff", "home", "kickoff: undelivered reason=parked\n",
			"respawned (fresh: idle 2h0m0s; kickoff undelivered: parked)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps, f, del := freshTickRig(t, tc.target)
			var calls int
			deps.RunRespawn = func(ctx context.Context, argv []string, cwd string) ([]byte, error) {
				calls++
				wantOrder := []string{"PaneFacts " + tc.target + " %4", "PaneFacts " + tc.target + " %4",
					"KillWindow " + tc.target + " @3"}
				var actions []string
				for _, call := range f.calls {
					if strings.HasPrefix(call, "PaneFacts ") || strings.HasPrefix(call, "KillWindow ") {
						actions = append(actions, call)
					}
				}
				if !slices.Equal(actions, wantOrder) {
					t.Errorf("tmux actions before respawn = %v, want %v", actions, wantOrder)
				}
				if want := []string{"rk", "conductor", "-L", tc.target}; !slices.Equal(argv, want) {
					t.Errorf("argv = %v, want %v", argv, want)
				}
				if home, err := os.UserHomeDir(); err != nil || cwd != home {
					t.Errorf("cwd = %q, want %q (home error: %v)", cwd, home, err)
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Error("respawn has no deadline")
				}
				return []byte(tc.output), nil
			}
			freshTick(t, deps)
			logPath := filepath.Join(deps.Dir, "live1.log")
			lines := ReadLog(logPath)
			targetServer := ""
			if tc.target != "live1" {
				targetServer = tc.target
			}
			if calls != 1 || len(del.fires) != 0 || len(lines) != 1 ||
				lines[0].Outcome != tc.outcome || !lines[0].Pending || lines[0].Target != "%4" ||
				lines[0].TargetServer != targetServer || lines[0].At != backoffBase.Unix() || lines[0].Reason != "schedule" {
				t.Fatalf("first tick: respawns=%d deliveries=%+v log=%+v", calls, del.fires, lines)
			}
			if len(loadTickEntries(t, deps.Dir)) != 1 {
				t.Fatal("pending restart removed the entry")
			}

			// Even if the new pane qualifies as stale, the pending receipt makes it deliver.
			setFreshRoleWindow(f, tc.target, "@5", "%6", backoffBase.Add(-2*time.Hour).Unix())
			freshTick(t, deps)
			lines = ReadLog(logPath)
			if calls != 1 || len(del.fires) != 1 || del.fires[0].PaneID != "%6" ||
				del.fires[0].TargetServer() != tc.target || del.fires[0].Entry.Deliver != DeliverWhenIdle ||
				len(lines) != 2 || lines[1].Outcome != "delivered" || lines[1].Pending ||
				len(loadTickEntries(t, deps.Dir)) != 0 {
				t.Fatalf("second tick: respawns=%d deliveries=%+v log=%+v", calls, del.fires, lines)
			}
		})
	}
}

type freshRecheckTmux struct {
	*fakeTmux
	recheck func(tmux.PaneFacts) (tmux.PaneFacts, error)
	reads   int
}

func (f *freshRecheckTmux) PaneFacts(ctx context.Context, pane, server string) (tmux.PaneFacts, error) {
	pf, err := f.fakeTmux.PaneFacts(ctx, pane, server)
	f.reads++
	if err == nil && f.reads == 2 && f.recheck != nil {
		return f.recheck(pf)
	}
	return pf, err
}

func TestTickFreshDeclined(t *testing.T) {
	for _, tc := range []struct {
		name, detail          string
		recheck               func(tmux.PaneFacts) (tmux.PaneFacts, error)
		otherPanes, killError bool
	}{
		{name: "state moved", detail: "pane %4 is no longer idle", recheck: func(pf tmux.PaneFacts) (tmux.PaneFacts, error) {
			pf.AgentState = tmux.AgentStateActive
			return pf, nil
		}},
		{name: "epoch moved", detail: "pane %4 idle epoch changed", recheck: func(pf tmux.PaneFacts) (tmux.PaneFacts, error) {
			pf.AgentStateEpoch++
			return pf, nil
		}},
		{name: "other panes", detail: "window @3 has other panes", otherPanes: true},
		{name: "kill error", detail: "killing window @3: tmux failed", killError: true},
		{name: "recheck error", detail: "rechecking pane %4: tmux failed", recheck: func(tmux.PaneFacts) (tmux.PaneFacts, error) {
			return tmux.PaneFacts{}, errors.New("tmux failed")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps, f, del := freshTickRig(t, "live1")
			deps.Tmux = &freshRecheckTmux{fakeTmux: f, recheck: tc.recheck}
			if tc.otherPanes {
				w := &f.windows["live1"]["agents"][0]
				w.Panes = append(w.Panes, tmux.PaneInfo{PaneID: "%20"})
			}
			if tc.killError {
				f.killErr = errors.New("tmux failed")
			}
			deps.RunRespawn = func(context.Context, []string, string) ([]byte, error) {
				t.Fatal("declined restart tried to respawn")
				return nil, nil
			}
			res := freshTick(t, deps)
			if killed := slices.Contains(f.calls, "KillWindow live1 @3"); killed != tc.killError {
				t.Errorf("attempted kill = %v, want %v", killed, tc.killError)
			}
			if !slices.ContainsFunc(res.Diags, func(d Diagnostic) bool {
				return d.Reason == "fresh-declined" && d.Detail == tc.detail
			}) {
				t.Errorf("diagnostics = %+v, want fresh-declined with %q", res.Diags, tc.detail)
			}
			lines := ReadLog(filepath.Join(deps.Dir, "live1.log"))
			if len(del.fires) != 1 || del.fires[0].PaneID != "%4" ||
				len(lines) != 1 || lines[0].Outcome != "delivered" || lines[0].Pending {
				t.Errorf("deliveries = %+v, log = %+v", del.fires, lines)
			}
		})
	}
}

func TestTickFreshRespawnFailureLeavesOneShotPending(t *testing.T) {
	deps, f, del := freshTickRig(t, "live1")
	rr := &fakeRunRespawn{output: []byte("launcher down"), err: errors.New("exit status 1")}
	deps.RunRespawn = rr.run
	freshTick(t, deps)
	logPath := filepath.Join(deps.Dir, "live1.log")
	lines := ReadLog(logPath)
	if len(rr.argvs) != 1 || len(lines) != 1 || lines[0].Outcome != "respawn-failed: exit status 1: launcher down" ||
		!lines[0].Pending || lines[0].Target != "%4" || len(loadTickEntries(t, deps.Dir)) != 1 ||
		!slices.Contains(f.calls, "KillWindow live1 @3") || len(del.fires) != 0 {
		t.Fatalf("after retire: respawns=%+v log=%+v calls=%v deliveries=%+v", rr.argvs, lines, f.calls, del.fires)
	}

	delete(f.windows, "live1")
	f.calls = nil
	freshTick(t, deps)
	lines = ReadLog(logPath)
	if len(rr.argvs) != 2 || len(lines) != 2 || lines[1].Outcome != lines[0].Outcome ||
		lines[1].Pending || lines[1].Target != "" || len(loadTickEntries(t, deps.Dir)) != 0 ||
		slices.Contains(f.calls, "KillWindow live1 @3") || len(del.fires) != 0 {
		t.Errorf("absent retry: respawns=%+v log=%+v calls=%v deliveries=%+v", rr.argvs, lines, f.calls, del.fires)
	}
}

type retiringTmux struct{ *fakeTmux }

func (f retiringTmux) KillWindow(ctx context.Context, windowID, server string) error {
	if err := f.fakeTmux.KillWindow(ctx, windowID, server); err != nil {
		return err
	}
	delete(f.panes[server], f.agent[server][windowID])
	delete(f.agent[server], windowID)
	for session, windows := range f.windows[server] {
		f.windows[server][session] = slices.DeleteFunc(windows, func(w tmux.WindowInfo) bool {
			return w.WindowID == windowID
		})
	}
	return nil
}

func freshTickEngine(seam TmuxSeam, deliveries *[]string) *EngineDeliverer {
	d := NewEngineDeliverer()
	d.readState = func(ctx context.Context, pane, server string) (tmux.AgentState, error) {
		facts, err := seam.PaneFacts(ctx, pane, server)
		return facts.AgentState, err
	}
	d.send = func(_ context.Context, _ inject.Tmux, server, pane, text string, _ inject.SendOpts) error {
		// Submission can finish before a hook publishes the agent's active state.
		*deliveries = append(*deliveries, server+" "+pane+" "+text)
		return nil
	}
	return d
}

func TestTickFreshRestartHoldsOtherOneShotForRetiredPane(t *testing.T) {
	deps, f, _ := freshTickRig(t, "live1")
	deps.Tmux = retiringTmux{f}
	var deliveries []string
	deps.Deliverer = freshTickEngine(deps.Tmux, &deliveries)
	timer := loadTickEntries(t, deps.Dir)[0]
	subscription := timer
	subscription.ID, subscription.Payload = "f002", "Review auth."
	subscription.Schedule.At = 0
	subscription.WakeOn = &WakeOn{Event: WakePlanDone, Group: "auth"}
	if err := saveEntries(filepath.Join(deps.Dir, "live1.yaml"), []Entry{timer, subscription}); err != nil {
		t.Fatal(err)
	}
	event := Event{ID: "plan-done:auth:1", Kind: EventPlanDone, TS: backoffBase.Unix(), Group: "auth", Items: 1}
	if err := AppendEvent(deps.Dir, "live1", event); err != nil {
		t.Fatal(err)
	}
	var respawns int
	deps.RunRespawn = func(context.Context, []string, string) ([]byte, error) {
		respawns++
		if _, ok := f.panes["live1"]["%4"]; ok {
			t.Fatal("the retired pane still resolves")
		}
		setFreshRoleWindow(f, "live1", "@5", "%6", backoffBase.Unix())
		return nil, nil
	}

	res := freshTick(t, deps)
	logPath := filepath.Join(deps.Dir, "live1.log")
	lines := ReadLog(logPath)
	stored := loadTickEntries(t, deps.Dir)
	if respawns != 1 || len(deliveries) != 0 || len(lines) != 1 || lines[0].Entry != timer.ID ||
		!lines[0].Pending || len(stored) != 2 {
		t.Fatalf("first tick: respawns=%d deliveries=%v log=%+v entries=%+v", respawns, deliveries, lines, stored)
	}
	if !slices.ContainsFunc(res.Diags, func(d Diagnostic) bool {
		return d.EntryID == subscription.ID && d.Reason == "delivery-held" && d.Detail == "held-target-retired"
	}) {
		t.Errorf("missing held diagnostic for the subscription: %+v", res.Diags)
	}

	freshTick(t, deps)
	lines = ReadLog(logPath)
	if respawns != 1 || len(deliveries) != 2 || !strings.HasPrefix(deliveries[0], "live1 %6 "+timer.Payload) ||
		!strings.HasPrefix(deliveries[1], "live1 %6 "+subscription.Payload) ||
		len(lines) != 3 || lines[1].Entry != timer.ID || lines[1].Outcome != "delivered" ||
		lines[2].Entry != subscription.ID || lines[2].Event != event.ID || lines[2].Outcome != "delivered" ||
		len(loadTickEntries(t, deps.Dir)) != 0 {
		t.Fatalf("second tick: respawns=%d deliveries=%v log=%+v", respawns, deliveries, lines)
	}
}

func TestTickFreshRestartDeclinesAfterDeliveryAttempt(t *testing.T) {
	for _, entryServer := range []string{"live1", "earlier"} {
		t.Run(entryServer, func(t *testing.T) {
			deps, f, _ := freshTickRig(t, "live1")
			deps.Tmux = retiringTmux{f}
			var deliveries []string
			deps.Deliverer = freshTickEngine(deps.Tmux, &deliveries)
			stale := loadTickEntries(t, deps.Dir)[0]
			ordinary := stale
			ordinary.ID, ordinary.Payload, ordinary.FreshAfter = "f002", "Ordinary prompt.", Duration{}
			entries := []Entry{ordinary}
			if entryServer == "live1" {
				entries = []Entry{stale, ordinary}
			} else {
				entries[0].Target.Server = "live1"
				deps.ListServers = func(context.Context) ([]string, error) { return []string{"earlier", "live1"}, nil }
			}
			if err := saveEntries(filepath.Join(deps.Dir, entryServer+".yaml"), entries); err != nil {
				t.Fatal(err)
			}
			deps.RunRespawn = func(context.Context, []string, string) ([]byte, error) {
				t.Fatal("retired the pane after a delivery attempt")
				return nil, nil
			}

			res := freshTick(t, deps)
			if want := []string{"live1 %4 " + ordinary.Payload, "live1 %4 " + stale.Payload}; !slices.Equal(deliveries, want) {
				t.Errorf("deliveries = %v, want %v", deliveries, want)
			}
			if slices.Contains(f.calls, "KillWindow live1 @3") ||
				!slices.ContainsFunc(res.Diags, func(d Diagnostic) bool {
					return d.EntryID == stale.ID && d.Reason == "fresh-declined" &&
						d.Detail == "pane %4 received a delivery attempt this tick"
				}) {
				t.Errorf("calls=%v diags=%+v, want retirement declined", f.calls, res.Diags)
			}
		})
	}
}
