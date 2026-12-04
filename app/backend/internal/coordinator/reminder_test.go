package coordinator

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"rk/internal/cron"
)

func TestReminderTargetsCoordinatorAndReconcilesOnlyExactDeadline(t *testing.T) {
	dir := t.TempDir()
	shift := Shift{ID: "a", Expires: "2031-06-05T14:42:39Z"}
	run := func(s Shift, present bool) error { return updateReminder(dir, "work", s, present) }
	if err := run(shift, true); err != nil {
		t.Fatal(err)
	}
	if err := run(shift, true); err != nil {
		t.Fatal(err)
	}
	path, _ := cron.EntriesPath(dir, "work")
	e, d := cron.LoadEntries(path)
	if len(d) != 0 || len(e) != 1 || e[0].Target.Role != "coordinator" || e[0].Schedule.Expr != "CRON_TZ=UTC 43 14 5 6 *" || len(e[0].Respawn) != 0 {
		t.Fatal("incorrect advisory cron entry", e, d)
	}
	changed := shift
	changed.Expires = "2031-06-05T15:43:00Z"
	if run(changed, true) == nil {
		t.Fatal("accepted earlier deadline")
	}
	if run(changed, false) == nil {
		t.Fatal("removed reminder with different deadline")
	}
	after, _ := cron.LoadEntries(path)
	if len(after) != 1 || after[0].ID != e[0].ID {
		t.Fatal("changed the mismatched reminder")
	}
	changed = shift
	changed.ID = "b"
	if run(changed, true) == nil {
		t.Fatal("accepted earlier shift")
	}
	if run(changed, false) == nil {
		t.Fatal("cancelled another shift's reminder")
	}
	if err := run(shift, false); err != nil {
		t.Fatal(err)
	}
	if err := run(shift, false); err != nil {
		t.Fatal(err)
	}
	e, d = cron.LoadEntries(path)
	if len(e) != 0 || len(d) != 0 {
		t.Fatal("reminder survived closure")
	}
	if err := os.WriteFile(filepath.Join(dir, "work.yaml"), []byte("corrupt: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(shift, true); err == nil {
		t.Fatal("ignored ambiguous cron file")
	}
}

func TestConcurrentOrdinaryCronAddAndReminder(t *testing.T) {
	dir := t.TempDir()
	const server = "work"
	ordinary := cron.Entry{Name: "ordinary", Target: cron.Target{Kind: cron.TargetRole, Role: "operator"}, Payload: "check", Schedule: cron.Schedule{Kind: cron.ScheduleEvery, Interval: cron.Duration{Duration: time.Hour}}}
	first, err := cron.Add(dir, server, ordinary)
	if err != nil {
		t.Fatal(err)
	}
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 3)
	go func() {
		_, _, err := cron.Update(dir, server, first.ID, func(e *cron.Entry) { close(locked); <-release; e.Name = "updated" })
		done <- err
	}()
	<-locked
	go func() { _, err := cron.Add(dir, server, ordinary); done <- err }()
	go func() { done <- updateReminder(dir, server, Shift{ID: "a", Expires: "2031-06-05T14:42:39Z"}, true) }()
	select {
	case err := <-done:
		close(release)
		t.Fatalf("a writer bypassed the in-flight entry transaction: %v", err)
	case <-time.After(100 * time.Millisecond):
		close(release)
	}
	for range 3 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	path, _ := cron.EntriesPath(dir, server)
	entries, diags := cron.LoadEntries(path)
	if len(diags) != 0 || len(entries) != 3 {
		t.Fatalf("lost concurrent entry update: %+v %v", entries, diags)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Name] = true
	}
	if !seen["updated"] || !seen["ordinary"] || !seen[reminderName+" a"] {
		t.Fatal(seen)
	}
}
