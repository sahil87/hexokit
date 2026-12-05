package cron

import (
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

func TestOnceDueAtItsTime(t *testing.T) {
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
		if got := onceDue(e, nil, tc.now); got != tc.want {
			t.Errorf("%s: onceDue = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestOnceSpentByOutcome: every logged outcome spends a one-shot except a
// successful respawn, which leaves the payload still to deliver.
func TestOnceSpentByOutcome(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	cases := []struct {
		outcome string
		spent   bool
	}{
		{"delivered", true},
		{"failed: probe", true},
		{"skipped-busy: active", true},
		{"skipped-absent", true},
		{"notified-absent", true},
		{"rate-capped", true},
		{"respawn-failed: exit status 1", true},
		{"no-deliverer", true},
		{"respawned", false},
		{"respawned (kickoff undelivered: timeout)", false},
	}
	for _, tc := range cases {
		log := []LogLine{{TS: at.Unix(), Entry: e.ID, Outcome: tc.outcome}}
		if got := onceSpent(e, log); got != tc.spent {
			t.Errorf("%q: onceSpent = %v, want %v", tc.outcome, got, tc.spent)
		}
		if got := onceDue(e, log, at.Add(time.Minute)); got == tc.spent {
			t.Errorf("%q: onceDue = %v, want %v", tc.outcome, got, !tc.spent)
		}
	}
}

func TestOnceSpentIgnoresOtherEntries(t *testing.T) {
	e := onceEntry(backoffBase)
	log := []LogLine{{TS: backoffBase.Unix(), Entry: "zzzz", Outcome: "delivered"}}
	if onceSpent(e, log) {
		t.Error("another entry's delivery spent the one-shot")
	}
}

// TestOnceSpentCutsAtRescheduled: an edit that re-arms the timer logs
// `rescheduled`; lines from the entry's earlier schedule do not spend it.
func TestOnceSpentCutsAtRescheduled(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	log := []LogLine{
		{TS: at.Add(-3 * time.Hour).Unix(), Entry: e.ID, Outcome: "delivered"},
		{TS: at.Add(-2 * time.Hour).Unix(), Entry: e.ID, Reason: "edit", Outcome: "rescheduled"},
	}
	if onceSpent(e, log) {
		t.Fatal("a delivery before the rescheduled line spent the re-armed one-shot")
	}
	if !onceDue(e, log, at) {
		t.Error("re-armed one-shot is not due at its new time")
	}
	log = append(log, LogLine{TS: at.Unix(), Entry: e.ID, Outcome: "delivered"})
	if !onceSpent(e, log) {
		t.Error("a delivery after the rescheduled line did not spend the one-shot")
	}
}

func TestOnceLate(t *testing.T) {
	at := backoffBase
	e := onceEntry(at)
	if got := onceLate(e, at.Add(-time.Minute)); got != 0 {
		t.Errorf("early: late = %d, want 0", got)
	}
	if got := onceLate(e, at); got != 0 {
		t.Errorf("on time: late = %d, want 0", got)
	}
	if got := onceLate(e, at.Add(10*time.Minute)); got != 600 {
		t.Errorf("late = %d, want 600", got)
	}
}

func TestValidateOnceTime(t *testing.T) {
	now := backoffBase
	if err := ValidateOnceTime(now.Add(time.Second).Unix(), now); err != nil {
		t.Errorf("future time rejected: %v", err)
	}
	for _, at := range []int64{now.Unix(), now.Add(-time.Hour).Unix()} {
		err := ValidateOnceTime(at, now)
		if err == nil || !strings.Contains(err.Error(), "must be in the future") {
			t.Errorf("at=%d: err = %v, want a must-be-in-the-future error", at, err)
		}
	}
}
