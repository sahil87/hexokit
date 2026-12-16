package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hexokit/internal/cron"
)

// NOTE (tmux safety): edit touches disk only (entry file, delivery log, tick
// flock) — server resolution routes through the stubCronTMUX seam, so these
// tests never spawn a tmux subprocess.

const cronEditFixture = `
entries:
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%42" }
    payload: "sweep"
    deliver: immediate
    if_absent: skip
    created_by: { pane: "%42", at: 1756999999 }
  - id: b8k1
    name: op tick
    schedule: { kind: backoff, min: 60s, max: 30m }
    target: { kind: role, role: operator }
    payload: "tick"
`

// cronEditLogLines reads the delivery log for slug from dir.
func cronEditLogLines(t *testing.T, dir, slug string) []cron.LogLine {
	t.Helper()
	return cron.ReadLog(filepath.Join(dir, slug+".log"))
}

// wantRescheduledLine asserts exactly one log line: the edit's anchor reset
// (Reason: edit, Outcome: rescheduled, no target).
func wantRescheduledLine(t *testing.T, dir, slug, id string) {
	t.Helper()
	lines := cronEditLogLines(t, dir, slug)
	if len(lines) != 1 {
		t.Fatalf("log lines = %+v, want exactly one rescheduled line", lines)
	}
	l := lines[0]
	if l.Entry != id || l.Reason != "edit" || l.Outcome != "rescheduled" || l.Target != "" {
		t.Errorf("log line = %+v, want {entry %s, reason edit, outcome rescheduled, no target}", l, id)
	}
}

// TestCronEditSchedule: --idle-every rewrites the stored schedule to the flat
// ladder, appends one rescheduled line (the anchor reset), and prints the
// edited data line with the new schedule summary.
func TestCronEditSchedule(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	stdout, _, err := runCronCmd(t, "edit", "a3f9", "--idle-every", "3m")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	s := entries[0].Schedule
	if s.Kind != cron.ScheduleBackoff ||
		s.Min.Duration != 3*time.Minute || s.Max.Duration != 3*time.Minute {
		t.Errorf("schedule = %+v, want the flat ladder backoff 3m→3m", s)
	}
	if entries[0].Payload != "sweep" || entries[0].Target.Pane != "%42" {
		t.Errorf("entry = %+v, want payload/target untouched", entries[0])
	}
	wantRescheduledLine(t, dir, "work", "a3f9")
	if !strings.Contains(stdout, "edited a3f9 hourly sweep [backoff 3m→3m -> pane:%42]") {
		t.Errorf("stdout = %q, want the edited data line with the backoff 3m→3m summary", stdout)
	}
}

// TestCronEditDeliverOnly: a deliver-only edit changes the field and logs the
// rescheduled line (the deliver policy anchors the schedule kinds too).
func TestCronEditDeliverOnly(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	stdout, _, err := runCronCmd(t, "edit", "a3f9", "--deliver", "skip-if-busy")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	if entries[0].Deliver != cron.DeliverSkipIfBusy {
		t.Errorf("deliver = %q, want skip-if-busy", entries[0].Deliver)
	}
	if entries[0].Schedule.Kind != cron.ScheduleEvery || entries[0].Schedule.Interval.Duration != time.Hour {
		t.Errorf("schedule = %+v, want the stored every 1h kept", entries[0].Schedule)
	}
	wantRescheduledLine(t, dir, "work", "a3f9")
	if !strings.Contains(stdout, "edited a3f9 hourly sweep [every 1h -> pane:%42]") {
		t.Errorf("stdout = %q, want the edited data line with the kept schedule", stdout)
	}
}

// TestCronEditNameOnlyNoLogLine: a name-only edit appends no rescheduled line
// (the schedule anchor must not move).
func TestCronEditNameOnlyNoLogLine(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	if _, _, err := runCronCmd(t, "edit", "a3f9", "--name", "renamed"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	if entries[0].Name != "renamed" {
		t.Errorf("name = %q, want renamed", entries[0].Name)
	}
	if lines := cronEditLogLines(t, dir, "work"); len(lines) != 0 {
		t.Errorf("log lines = %+v, want none for a name-only edit", lines)
	}
}

func TestCronEditTargetServer(t *testing.T) {
	for _, tc := range []struct{ server, want string }{
		{"work", "role:operator"},
		{"home", "role:operator@home"},
	} {
		t.Run(tc.server, func(t *testing.T) {
			dir := stubCronDir(t)
			stubCronTMUX(t)
			body := strings.Replace(cronEditFixture, "role: operator }", "role: operator, server: "+tc.server+" }", 1)
			writeCronFixture(t, dir, "work", body)

			out, _, err := runCronCmd(t, "edit", "b8k1", "--name", "renamed")
			if err != nil || !strings.HasSuffix(strings.TrimSpace(out), " -> "+tc.want+"]") {
				t.Fatalf("edit stdout = %q, err = %v", out, err)
			}
			if got := loadCronEntries(t, dir, "work")[1]; got.Name != "renamed" || got.Target.Server != tc.server {
				t.Fatalf("stored entry = %+v, want renamed entry with target server %q", got, tc.server)
			}
		})
	}
}

// TestCronEditNoopNoLogLine: re-giving the stored schedule is a no-op merge —
// no rescheduled line (a spurious reset would silently delay a due fire).
func TestCronEditNoopNoLogLine(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	if _, _, err := runCronCmd(t, "edit", "a3f9", "--every", "1h"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	if lines := cronEditLogLines(t, dir, "work"); len(lines) != 0 {
		t.Errorf("log lines = %+v, want none for a no-op schedule edit", lines)
	}
}

// TestCronEditFlagMatrix: the usage-error classes — bare edit, two schedule
// flags, --min without --backoff (even on a stored backoff entry), the
// immutable target flags (cobra's unknown-flag path, exit 2), a bad --deliver,
// --respawn without the respawn policy, and the wake matrix (bad enum, knobs
// without --wake-on, knobs with the none clear form). All exit 2 and leave the
// entry file byte-identical.
func TestCronEditFlagMatrix(t *testing.T) {
	cases := []struct {
		name      string
		args      []string
		wantInErr string
	}{
		{"bare edit", []string{"edit", "a3f9"}, "nothing to edit"},
		{"two schedule flags", []string{"edit", "a3f9", "--every", "1h", "--backoff"}, "exactly one schedule flag"},
		{"min without backoff on a backoff entry", []string{"edit", "b8k1", "--min", "1m"}, "--min/--max only apply with --backoff"},
		{"role is immutable", []string{"edit", "a3f9", "--role", "operator"}, "unknown flag"},
		{"session is immutable", []string{"edit", "a3f9", "--session", "abc123"}, "unknown flag"},
		{"pane is immutable", []string{"edit", "a3f9", "--pane", "%9"}, "unknown flag"},
		{"bad deliver", []string{"edit", "a3f9", "--deliver", "sometimes"}, "invalid --deliver value"},
		{"in with every", []string{"edit", "a3f9", "--in", "5m", "--every", "1h"}, "exactly one schedule flag"},
		{"zero in", []string{"edit", "a3f9", "--in", "0s"}, "--in must be a positive duration"},
		{"at in the past", []string{"edit", "a3f9", "--at", "2020-01-01T00:00:00Z"}, "must be in the future"},
		{"at not RFC 3339", []string{"edit", "a3f9", "--at", "noon"}, "want an RFC 3339 time"},
		{"in with wake-on", []string{"edit", "a3f9", "--in", "5m", "--wake-on", "agent-state-change"}, "--wake-on does not apply with --in/--at"},
		{"respawn without if-absent respawn", []string{"edit", "a3f9", "--respawn", "rk"}, "--respawn only applies with --if-absent respawn"},
		{"bare edit names --wake-on", []string{"edit", "a3f9"}, "--wake-on"},
		{"bad wake-on event", []string{"edit", "a3f9", "--wake-on", "foo"}, "invalid --wake-on value"},
		{"bad wake-scope", []string{"edit", "a3f9", "--wake-on", "agent-state-change", "--wake-scope", "pane"}, "invalid --wake-scope value"},
		{"negative wake-debounce", []string{"edit", "a3f9", "--wake-on", "agent-state-change", "--wake-debounce", "-1s"}, "--wake-debounce must not be negative"},
		{"wake-scope without wake-on", []string{"edit", "a3f9", "--wake-scope", "server"}, "--wake-scope/--wake-debounce only apply with --wake-on"},
		{"wake-debounce without wake-on", []string{"edit", "a3f9", "--wake-debounce", "2m"}, "--wake-scope/--wake-debounce only apply with --wake-on"},
		{"none with wake-scope", []string{"edit", "a3f9", "--wake-on", "none", "--wake-scope", "server"}, "--wake-scope/--wake-debounce do not apply with --wake-on none"},
		{"none with wake-debounce", []string{"edit", "a3f9", "--wake-on", "none", "--wake-debounce", "2m"}, "--wake-scope/--wake-debounce do not apply with --wake-on none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := stubCronDir(t)
			stubCronTMUX(t)
			writeCronFixture(t, dir, "work", cronEditFixture)
			before, _ := os.ReadFile(filepath.Join(dir, "work.yaml"))

			_, _, err := runCronCmd(t, tc.args...)
			if err == nil || !strings.Contains(err.Error(), tc.wantInErr) {
				t.Fatalf("%v: err = %v, want %q", tc.args, err, tc.wantInErr)
			}
			if code := exitCode(err); code != exitUsage {
				t.Errorf("%v: exit code = %d, want %d", tc.args, code, exitUsage)
			}
			after, _ := os.ReadFile(filepath.Join(dir, "work.yaml"))
			if string(after) != string(before) {
				t.Errorf("%v: entry file changed on a usage error", tc.args)
			}
			if lines := cronEditLogLines(t, dir, "work"); len(lines) != 0 {
				t.Errorf("%v: log lines = %+v, want none", tc.args, lines)
			}
		})
	}
}

// TestCronEditUnknownID: an unknown id is the rm/mute/pin shape — `no entry
// <id>` on the error stream, exit 1.
func TestCronEditUnknownID(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	_, _, err := runCronCmd(t, "edit", "zz9z", "--name", "x")
	if err == nil || !strings.Contains(err.Error(), "no entry zz9z") {
		t.Fatalf("err = %v, want no entry zz9z", err)
	}
	if code := exitCode(err); code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

// TestCronEditIfAbsentClearsRespawn: setting a non-respawn --if-absent clears
// the stored respawn argv (an argv without the policy is dead weight), and an
// if-absent-only edit logs no rescheduled line.
func TestCronEditIfAbsentClearsRespawn(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", `
entries:
  - id: r5p1
    name: respawner
    schedule: { kind: every, interval: 1h }
    target: { kind: session, session: 4fe2abc }
    payload: "tick"
    if_absent: respawn
    respawn: [rk, operator]
`)

	if _, _, err := runCronCmd(t, "edit", "r5p1", "--if-absent", "skip"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].IfAbsent != cron.IfAbsentSkip {
		t.Errorf("if_absent = %q, want skip", entries[0].IfAbsent)
	}
	if len(entries[0].Respawn) != 0 {
		t.Errorf("respawn = %v, want cleared", entries[0].Respawn)
	}
	if lines := cronEditLogLines(t, dir, "work"); len(lines) != 0 {
		t.Errorf("log lines = %+v, want none for an if-absent-only edit", lines)
	}
}

// TestCronEditPreservesFlagsAndCreator: mute/pin/created_by/target survive a
// schedule edit byte-for-byte — edit never touches identity or flag fields.
func TestCronEditPreservesFlagsAndCreator(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", `
entries:
  - id: a3f9
    name: hourly sweep
    schedule: { kind: every, interval: 1h }
    target: { kind: pane, pane: "%42" }
    payload: "sweep"
    pinned: true
    muted: true
    created_by: { session: 4fe2abc, pane: "%42", at: 1756999999 }
`)

	if _, _, err := runCronCmd(t, "edit", "a3f9", "--every", "30m"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	e := entries[0]
	if e.Schedule.Interval.Duration != 30*time.Minute {
		t.Errorf("schedule = %+v, want every 30m", e.Schedule)
	}
	want := cron.CreatedBy{Session: "4fe2abc", Pane: "%42", At: 1756999999}
	if !e.Pinned || !e.Muted || e.CreatedBy != want || e.Target.Pane != "%42" || e.Payload != "sweep" {
		t.Errorf("entry = %+v, want pinned/muted/created_by/target/payload preserved", e)
	}
	wantRescheduledLine(t, dir, "work", "a3f9")
}

// TestCronEditWakeOnAdds: an entry without a wake_on block gains one from
// --wake-on, with --wake-scope/--wake-debounce refining and the server default
// filling the knob not given.
func TestCronEditWakeOnAdds(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	if _, _, err := runCronCmd(t, "edit", "a3f9", "--wake-on", "agent-state-change", "--wake-debounce", "2m"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	want := &cron.WakeOn{Event: cron.WakeAgentStateChange, Scope: cron.WakeScopeServer, Debounce: cron.Duration{Duration: 2 * time.Minute}}
	if got := entries[0].WakeOn; got == nil || *got != *want {
		t.Errorf("wake_on = %+v, want %+v", got, want)
	}
}

// TestCronEditWakeOnReplacesWholeBlock: --wake-on replaces the whole block —
// the defaults refill every knob not given, so a stored 2m debounce drops back
// to 60s when --wake-debounce is omitted (the --backoff --min/--max ladder
// precedent).
func TestCronEditWakeOnReplacesWholeBlock(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", `
entries:
  - id: w8k2
    name: waking
    schedule: { kind: every, interval: 1h }
    wake_on: { event: agent-state-change, scope: server, debounce: 2m }
    target: { kind: pane, pane: "%42" }
    payload: "tick"
`)

	if _, _, err := runCronCmd(t, "edit", "w8k2", "--wake-on", "agent-state-change"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	want := &cron.WakeOn{Event: cron.WakeAgentStateChange, Scope: cron.WakeScopeServer, Debounce: cron.Duration{Duration: 60 * time.Second}}
	if got := entries[0].WakeOn; got == nil || *got != *want {
		t.Errorf("wake_on = %+v, want %+v (whole-block replace, debounce back at the default)", got, want)
	}
}

// TestCronEditWakeOnClears: --wake-on none (and the off alias) nils the block,
// the file drops the key, and every other field survives untouched.
func TestCronEditWakeOnClears(t *testing.T) {
	for _, clear := range []string{"none", "off"} {
		t.Run(clear, func(t *testing.T) {
			dir := stubCronDir(t)
			stubCronTMUX(t)
			writeCronFixture(t, dir, "work", `
entries:
  - id: w8k2
    name: waking
    schedule: { kind: every, interval: 1h }
    wake_on: { event: agent-state-change, scope: server, debounce: 2m }
    target: { kind: pane, pane: "%42" }
    payload: "tick"
    deliver: skip-if-busy
    pinned: true
`)

			if _, _, err := runCronCmd(t, "edit", "w8k2", "--wake-on", clear); err != nil {
				t.Fatalf("edit --wake-on %s: %v", clear, err)
			}
			entries := loadCronEntries(t, dir, "work")
			if len(entries) != 1 || entries[0].WakeOn != nil {
				t.Fatalf("entries = %+v, want wake_on nil after --wake-on %s", entries, clear)
			}
			e := entries[0]
			if e.Name != "waking" || e.Schedule.Kind != cron.ScheduleEvery || e.Schedule.Interval.Duration != time.Hour ||
				e.Deliver != cron.DeliverSkipIfBusy || e.Target.Pane != "%42" || e.Payload != "tick" || !e.Pinned {
				t.Errorf("entry = %+v, want every other field untouched by the clear", e)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "work.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "wake_on:") {
				t.Errorf("entry file still carries wake_on: after --wake-on %s:\n%s", clear, raw)
			}
		})
	}
}

// TestCronEditWakeOnlyNoLogLine: a wake_on-only edit appends no rescheduled
// line — wake_on carries no schedule anchor (the name-only precedent).
func TestCronEditWakeOnlyNoLogLine(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)

	if _, _, err := runCronCmd(t, "edit", "a3f9", "--wake-on", "agent-state-change"); err != nil {
		t.Fatalf("edit: %v", err)
	}
	entries := loadCronEntries(t, dir, "work")
	if entries[0].WakeOn == nil || entries[0].WakeOn.Event != cron.WakeAgentStateChange {
		t.Errorf("wake_on = %+v, want the block added", entries[0].WakeOn)
	}
	if lines := cronEditLogLines(t, dir, "work"); len(lines) != 0 {
		t.Errorf("log lines = %+v, want none for a wake-only edit", lines)
	}
}

// TestCronEditHelpText: the verb's help states the replace semantics and the
// target/creator immutability rule, the parent lists the new verb, and the
// wake flags appear in Use/Long/Example with the replace-block and none-clear
// semantics.
func TestCronEditHelpText(t *testing.T) {
	cronCmd := newCronCmd()
	cronEditCmd := findSubcmd(t, cronCmd, "edit")
	if !strings.Contains(cronEditCmd.Use, "edit <id>") {
		t.Errorf("edit Use = %q, want the <id> positional", cronEditCmd.Use)
	}
	for _, want := range []string{
		"to retarget, add a new entry — a target change is a different entry",
		"REPLACES",
		"rescheduled",
		"--wake-on",
	} {
		if !strings.Contains(cronEditCmd.Long, want) {
			t.Errorf("edit Long missing %q", want)
		}
	}
	if !strings.Contains(cronEditCmd.Use, "--wake-on <event>|none") {
		t.Errorf("edit Use = %q, want the --wake-on alternation", cronEditCmd.Use)
	}
	for _, want := range []string{
		`xk cron edit a3f9 --wake-on agent-state-change --wake-debounce 2m`,
		`xk cron edit a3f9 --wake-on none`,
	} {
		if !strings.Contains(cronEditCmd.Example, want) {
			t.Errorf("edit Example missing %q", want)
		}
	}
	if !strings.Contains(cronCmd.Short, "edit") {
		t.Errorf("cron parent Short = %q, want edit in the verb list", cronCmd.Short)
	}
	if !strings.Contains(cronCmd.Long, "`edit`") {
		t.Errorf("cron parent Long = %q, want the edit sentence", cronCmd.Long)
	}
	if f := cronEditCmd.Flags().Lookup("role"); f != nil {
		t.Error("edit must not define --role — the target is immutable")
	}
	if f := cronEditCmd.Flags().Lookup("session"); f != nil {
		t.Error("edit must not define --session — the target is immutable")
	}
	if f := cronEditCmd.Flags().Lookup("pane"); f != nil {
		t.Error("edit must not define --pane — the target is immutable")
	}
}

// TestCronEditInReArms: --in replaces the schedule with a one-shot fixed
// against the clock, keeps the stored deliver policy, and logs the
// rescheduled line that separates the entry's earlier deliveries from the
// new timer.
func TestCronEditInReArms(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronEditFixture)
	origNow := cronNowFn
	cronNowFn = func() time.Time { return time.Unix(cronAddFixedNow, 0) }
	t.Cleanup(func() { cronNowFn = origNow })

	stdout, _, err := runCronCmd(t, "edit", "a3f9", "--in", "45m")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	e := loadCronEntries(t, dir, "work")[0]
	wantAt := int64(cronAddFixedNow + 45*60)
	if e.Schedule != (cron.Schedule{Kind: cron.ScheduleOnce, At: wantAt}) {
		t.Errorf("schedule = %+v, want once at %d", e.Schedule, wantAt)
	}
	if e.Deliver != cron.DeliverImmediate {
		t.Errorf("deliver = %q, want the stored immediate kept", e.Deliver)
	}
	wantRescheduledLine(t, dir, "work", "a3f9")
	if want := "edited a3f9 hourly sweep [once " + time.Unix(wantAt, 0).Format(time.RFC3339) + " -> pane:%42]"; !strings.Contains(stdout, want) {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

const cronSubscriptionFixture = `
entries:
  - id: p3x8
    name: auth plan finished
    schedule: {kind: once}
    wake_on: {event: plan-done, group: auth}
    target: {kind: role, role: conductor}
    payload: "Review the auth PRs."
    created_by: {at: 1756999999}
`

func TestCronEditPlanSubscription(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	writeCronFixture(t, dir, "work", cronSubscriptionFixture)
	for wake, want := range map[string]string{"plan-done": "xk cron add --once", "none": "xk cron rm"} {
		_, _, err := runCronCmd(t, "edit", "p3x8", "--wake-on", wake)
		if err == nil || exitCode(err) != exitUsage || !strings.Contains(err.Error(), want) {
			t.Fatalf("edit %s = %v, want usage containing %q", wake, err, want)
		}
	}
	out, _, err := runCronCmd(t, "edit", "p3x8", "--name", "auth PRs", "--deliver", "immediate")
	if err != nil || !strings.Contains(out, "auth PRs [once on plan-done auth") {
		t.Fatalf("edit = %q, %v", out, err)
	}
	e := loadCronEntries(t, dir, "work")[0]
	if !e.IsPlanSubscription() || e.Deliver != cron.DeliverImmediate {
		t.Fatalf("edited entry = %+v", e)
	}
	wantRescheduledLine(t, dir, "work", e.ID)
	if _, _, err := runCronCmd(t, "edit", e.ID, "--wake-on", "none", "--in", "20m"); err != nil {
		t.Fatal(err)
	}
	e = loadCronEntries(t, dir, "work")[0]
	if e.Schedule.Kind != cron.ScheduleOnce || e.Schedule.At == 0 || e.WakeOn != nil {
		t.Fatalf("converted entry = %+v", e)
	}
}

func TestCronEditFreshAfter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		want    time.Duration
		wantErr string
	}{
		{name: "replace", args: []string{"--fresh-after", "2h"}, want: 2 * time.Hour},
		{name: "clear", args: []string{"--fresh-after", "0"}},
		{name: "clear with policy", args: []string{"--if-absent", "notify"}},
		{name: "clear takes precedence", args: []string{"--if-absent", "notify", "--fresh-after", "2h"}},
		{name: "clear with policy even if argv supplied", args: []string{"--if-absent", "notify", "--respawn", "rk"}},
		{name: "incompatible schedule", args: []string{"--every", "1h"}, wantErr: "fresh_after only applies to a one-shot"},
		{name: "negative", args: []string{"--fresh-after", "-2h"}, wantErr: "fresh_after must be positive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := stubCronDir(t)
			stubCronTMUX(t)
			writeCronFixture(t, dir, "work", `entries:
  - {id: f001, schedule: {kind: once, at: 1757000001}, target: {kind: role, role: conductor}, payload: x, if_absent: respawn, respawn: [rk], fresh_after: 1h}
`)
			_, _, err := runCronCmd(t, append([]string{"edit", "f001"}, tc.args...)...)
			entries := loadCronEntries(t, dir, "work")
			if tc.wantErr != "" {
				if err == nil || exitCode(err) != exitUsage || !strings.Contains(err.Error(), tc.wantErr) ||
					!strings.Contains(err.Error(), "--fresh-after 0") || entries[0].FreshAfter.Duration != time.Hour {
					t.Fatalf("entry = %+v, error = %v, want unchanged intent and %q usage", entries, err, tc.wantErr)
				}
			} else {
				if err != nil || entries[0].FreshAfter.Duration != tc.want {
					t.Fatalf("entry = %+v, error = %v, want fresh_after %s", entries, err, tc.want)
				}
				if entries[0].IfAbsent == cron.IfAbsentNotify && len(entries[0].Respawn) != 0 {
					t.Errorf("respawn = %v, want cleared", entries[0].Respawn)
				}
			}
			if lines := cronEditLogLines(t, dir, "work"); len(lines) != 0 {
				t.Errorf("edit logged %+v", lines)
			}
		})
	}
}

func TestCronEditFreshAfterNeedsRespawnPolicy(t *testing.T) {
	dir := stubCronDir(t)
	stubCronTMUX(t)
	const fixture = `entries:
  - {id: f001, schedule: {kind: once, at: 1757000001}, target: {kind: role, role: conductor}, payload: x, if_absent: notify}
`
	writeCronFixture(t, dir, "work", fixture)
	for _, args := range [][]string{
		{"--fresh-after", "1h"},
		{"--fresh-after", "1h", "--if-absent", "notify"},
	} {
		_, _, err := runCronCmd(t, append([]string{"edit", "f001"}, args...)...)
		if err == nil || exitCode(err) != exitUsage ||
			!strings.Contains(err.Error(), "fresh_after needs if_absent respawn with a respawn command") ||
			strings.Contains(err.Error(), "--fresh-after 0") {
			t.Fatalf("edit %v returned %v, want the missing prerequisite as a usage error", args, err)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "work.yaml")); err != nil || string(data) != fixture {
		t.Fatalf("rejected edits changed the entry: %q, %v", data, err)
	}
}
