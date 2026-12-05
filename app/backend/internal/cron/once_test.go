package cron

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func onceEntry(at time.Time) Entry {
	return Entry{
		ID:        "k7q2",
		Name:      "re-check",
		Schedule:  Schedule{Kind: ScheduleOnce, At: at.Unix()},
		Target:    Target{Kind: TargetPane, Pane: "%42"},
		Payload:   "re-check the deploy",
		Deliver:   DeliverWhenIdle,
		CreatedBy: CreatedBy{At: at.Add(-20 * time.Minute).Unix()},
	}
}

// onceLine is a receipt for e: a line carrying e's id and time.
func onceLine(e Entry, ts time.Time, outcome string) LogLine {
	return LogLine{TS: ts.Unix(), Entry: e.ID, Outcome: outcome, At: e.Schedule.At}
}

func TestOnceTimePassed(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	cases := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"before", at.Add(-time.Second), false},
		{"at", at, true},
		{"after", at.Add(time.Second), true},
		{"hours late", at.Add(72 * time.Hour), true},
	}
	for _, tc := range cases {
		if got := onceTimePassed(e, tc.now); got != tc.want {
			t.Errorf("%s: onceTimePassed = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestOnceSpentByOutcome: every receipt spends a one-shot, whatever its
// outcome; the pending mark is the only thing that keeps the timer armed.
func TestOnceSpentByOutcome(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	for _, outcome := range []string{
		"delivered",
		"failed: probe",
		"skipped-busy: active",
		"skipped-absent",
		"notified-absent",
		"rate-capped",
		"respawn-failed: exit status 1",
		"respawned: resumed 4fe2 in @7",
		"no-deliverer",
	} {
		if !onceSpent(e, []LogLine{onceLine(e, at, outcome)}) {
			t.Errorf("%q: onceSpent = false, want true", outcome)
		}
	}

	pending := onceLine(e, at, "respawned")
	pending.Pending = true
	if onceSpent(e, []LogLine{pending}) {
		t.Error("a pending respawn line spent the one-shot")
	}
	if !onceSpent(e, []LogLine{pending, onceLine(e, at.Add(time.Minute), "delivered")}) {
		t.Error("a delivery after a pending respawn did not spend the one-shot")
	}
}

// TestOnceSpentBindsReceiptToTheTimer: only a line carrying this entry's id
// AND this timer's time is its receipt — another entry's line, a removed
// entry that had the same id, and the same entry's deliveries under an
// earlier schedule all leave it armed.
func TestOnceSpentBindsReceiptToTheTimer(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	cases := []struct {
		name string
		line LogLine
	}{
		{"another entry", LogLine{TS: at.Unix(), Entry: "zzzz", Outcome: "delivered", At: e.Schedule.At}},
		{"a reused id whose old timer had another time", LogLine{TS: at.Add(-48 * time.Hour).Unix(), Entry: e.ID, Outcome: "delivered", At: at.Add(-48 * time.Hour).Unix()}},
		{"this entry's delivery as a repeating schedule", LogLine{TS: at.Add(-time.Hour).Unix(), Entry: e.ID, Outcome: "delivered"}},
		{"an edit's rescheduled line", LogLine{TS: at.Add(-time.Hour).Unix(), Entry: e.ID, Reason: "edit", Outcome: "rescheduled"}},
	}
	for _, tc := range cases {
		if onceSpent(e, []LogLine{tc.line}) {
			t.Errorf("%s spent the one-shot", tc.name)
		}
	}
}

func TestOnceLate(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	if got := onceLate(e.Schedule.At, at.Add(-time.Minute)); got != 0 {
		t.Errorf("early: late = %d, want 0", got)
	}
	if got := onceLate(e.Schedule.At, at); got != 0 {
		t.Errorf("on time: late = %d, want 0", got)
	}
	if got := onceLate(e.Schedule.At, at.Add(10*time.Minute)); got != 600 {
		t.Errorf("late = %d, want 600", got)
	}
}

func TestValidateOnceTime(t *testing.T) {
	now := backoffBase
	if err := ValidateOnceTime(now.Add(time.Second).Unix(), now); err != nil {
		t.Errorf("future time rejected: %v", err)
	}
	for _, at := range []int64{now.Unix(), now.Add(-time.Hour).Unix(), 0, -5} {
		err := ValidateOnceTime(at, now)
		if err == nil || !strings.Contains(err.Error(), "must be in the future") {
			t.Errorf("at=%d: err = %v, want a must-be-in-the-future error", at, err)
		}
	}
}

// TestParseOnceTime: the RFC 3339 grammar, not time.Parse's looser reading of
// it — two-digit fields throughout and a zone offset inside a day.
func TestParseOnceTime(t *testing.T) {
	want := time.Date(2030, 1, 1, 3, 55, 0, 0, time.UTC).Unix()
	for _, s := range []string{
		"2030-01-01T09:25:00+05:30",
		"2030-01-01T03:55:00Z",
		"2030-01-01T03:55:00.250Z",
		"2030-01-01T03:55:00-00:00",
	} {
		got, err := ParseOnceTime(s)
		if err != nil || got != want {
			t.Errorf("ParseOnceTime(%q) = %d, %v; want %d", s, got, err, want)
		}
	}
	for _, s := range []string{
		"",
		"tomorrow 9am",
		"2030-01-01T09:25:00",       // no zone
		"2030-01-01 09:25:00Z",      // space separator
		"2030-01-01T9:25:00Z",       // one-digit hour
		"2030-01-01T09:25:00+24:60", // offset outside a day
		"2030-01-01T09:25:00+0530",  // offset without a colon
		"2030-01-01T24:00:00Z",      // hour out of range
		"2030-02-30T09:25:00Z",      // no such day
		"2030-01-01T09:25:00Z ",     // trailing space
	} {
		if got, err := ParseOnceTime(s); err == nil {
			t.Errorf("ParseOnceTime(%q) = %d, want an error", s, got)
		}
	}
}

// TestAppendLogKeepingExemptsFromTrim: when an append trips the trim, lines
// in the dropped half that the caller exempts are carried over ahead of the
// tail; without an exemption they are dropped with the rest.
func TestAppendLogKeepingExemptsFromTrim(t *testing.T) {
	filler := LogLine{Entry: "a3f9", Target: "%42", Reason: "schedule", Outcome: "delivered: " + strings.Repeat("x", 400)}
	fill := func(path string) {
		t.Helper()
		// The receipt goes in first, then enough lines to fill the cap twice
		// over, so the receipt sits in the half a trim drops.
		if err := appendLogLine(path, LogLine{TS: 1, Entry: "k7q2", Outcome: "delivered", At: 99}); err != nil {
			t.Fatal(err)
		}
		for size := int64(0); size <= logCapBytes; {
			if err := appendLogLine(path, filler); err != nil {
				t.Fatal(err)
			}
			st, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			size = st.Size()
		}
	}
	isReceipt := func(l LogLine) bool { return l.Entry == "k7q2" && l.At == 99 }
	count := func(path string) (receipts, total int) {
		for _, l := range ReadLog(path) {
			total++
			if isReceipt(l) {
				receipts++
			}
		}
		return receipts, total
	}

	kept := filepath.Join(t.TempDir(), "kept.log")
	fill(kept)
	if err := appendLogKeeping(kept, filler, isReceipt); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(kept); st.Size() > logCapBytes {
		t.Fatalf("log is %d bytes after the trim, want under the cap", st.Size())
	}
	if receipts, total := count(kept); receipts != 1 || total < 2 {
		t.Errorf("exempted: receipts = %d of %d lines, want the one receipt kept beside the tail", receipts, total)
	}
	if lines := ReadLog(kept); !isReceipt(lines[0]) {
		t.Errorf("first line = %+v, want the kept receipt ahead of the tail", lines[0])
	}

	dropped := filepath.Join(t.TempDir(), "dropped.log")
	fill(dropped)
	if err := AppendLog(dropped, filler); err != nil {
		t.Fatal(err)
	}
	if receipts, _ := count(dropped); receipts != 0 {
		t.Errorf("not exempted: receipts = %d, want the old line trimmed", receipts)
	}
}

// TestLoadStoredEntryIDs: the id set comes from the raw file and reads nothing
// but ids, so it includes entries the tolerant load skips — a bad policy, a
// missing or unreadable time; an absent file is empty and a file that cannot
// be decoded is an error, never an empty set.
func TestLoadStoredEntryIDs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dev.yaml")

	ids, err := loadStoredEntryIDs(path)
	if err != nil || len(ids) != 0 {
		t.Fatalf("absent file: ids = %v, err = %v; want empty, nil", ids, err)
	}

	body := `
entries:
  - id: k7q2
    schedule: { kind: once, at: 1796475600 }
    target: { kind: role, role: conductor }
    payload: x
  - id: bad1
    schedule: { kind: once, at: 1796479200 }
    target: { kind: role, role: conductor }
    payload: x
    deliver: sometimes
  - id: noat
    schedule: { kind: once }
    target: { kind: role, role: conductor }
    payload: x
  - id: late
    schedule: { kind: once, at: later }
    target: { kind: role, role: conductor }
    payload: x
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if valid, _ := LoadEntries(path); len(valid) != 1 {
		t.Fatalf("tolerant load = %+v, want only the one valid entry", valid)
	}
	ids, err = loadStoredEntryIDs(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"k7q2", "bad1", "noat", "late"} {
		if !ids[id] {
			t.Errorf("ids[%q] = false, want every stored entry", id)
		}
		if !ids.keepsReceipt(LogLine{Entry: id, At: 1796475600, Outcome: "delivered"}) {
			t.Errorf("a receipt for stored entry %q is not kept", id)
		}
	}
	if ids.keepsReceipt(LogLine{Entry: "gone", At: 1796475600}) {
		t.Error("a receipt for an entry no longer in the file is kept")
	}
	if ids.keepsReceipt(LogLine{Entry: "k7q2", Outcome: "delivered"}) {
		t.Error("a line that is not a receipt is kept")
	}

	for name, body := range map[string]string{
		"corrupt file":       "entries: [unterminated\n",
		"entry with no id":   "entries: [ {schedule: {kind: once, at: 5}} ]\n",
		"entry not a record": "entries: [ just-a-string ]\n",
	} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := loadStoredEntryIDs(path); err == nil {
			t.Errorf("%s: ids = %v, want an error", name, got)
		}
	}
}

func planSubscription(created time.Time) Entry {
	e := onceEntry(created)
	e.Schedule.At = 0
	e.WakeOn = &WakeOn{Event: WakePlanDone, Group: "auth"}
	e.CreatedBy.At = created.Unix()
	return e
}

func TestEvaluatePlanSubscription(t *testing.T) {
	e := planSubscription(backoffBase)
	if onceTimePassed(e, backoffBase.Add(time.Hour)) {
		t.Fatal("subscription became time-due")
	}
	in := EvalInput{Server: "work", Now: backoffBase.Add(time.Hour), Entries: []Entry{e}}
	for _, ev := range []Event{
		{ID: "old", Kind: EventPlanDone, Group: "auth", TS: e.CreatedBy.At - 1},
		{ID: "other", Kind: EventPlanDone, Group: "other", TS: e.CreatedBy.At},
	} {
		in.Events = append(in.Events, ev)
	}
	if res := Evaluate(in); len(res.Fires) != 0 {
		t.Fatalf("unrelated events fired: %+v", res)
	}

	in.Events = append(in.Events,
		Event{ID: "later", Kind: EventPlanDone, Group: "auth", TS: e.CreatedBy.At + 1},
		Event{ID: "first", Kind: EventPlanDone, Group: "auth", TS: e.CreatedBy.At},
		Event{ID: "tied", Kind: EventPlanDone, Group: "auth", TS: e.CreatedBy.At},
	)
	in.Entries[0].Muted = true
	if res := Evaluate(in); len(res.Fires) != 0 || !hasDiag(res.Diags, "muted") {
		t.Fatalf("muted subscription: %+v", res)
	}
	in.Entries[0].Muted = false
	in.EventsUnreadable = true
	if res := Evaluate(in); len(res.Fires) != 0 || !hasDiag(res.Diags, DiagEventsUnreadable) {
		t.Fatalf("unreadable event file: %+v", res)
	}
	in.EventsUnreadable = false
	in.Log = []LogLine{{Entry: e.ID, Outcome: "rescheduled"}}
	res := Evaluate(in)
	if len(res.Fires) != 1 || res.Fires[0].Event == nil || res.Fires[0].Event.ID != "first" ||
		res.Fires[0].Reason != "event:plan-done" || res.Fires[0].DueAt != in.Now ||
		len(res.NextCursor.Entries) != 0 {
		t.Fatalf("expected oldest pending event after unmute: %+v", res)
	}
	in.Log = append(in.Log, LogLine{Entry: e.ID, Event: "first", Outcome: "delivered"})
	if res := Evaluate(in); len(res.Fires) != 0 || !hasDiag(res.Diags, DiagOnceSpent) {
		t.Fatalf("event receipt failed to spend subscription: %+v", res)
	}
	if !(storedEntryIDs{e.ID: true}).keepsReceipt(in.Log[1]) {
		t.Fatal("trim would drop the stored subscription's receipt")
	}
}
