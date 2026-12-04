package coordinator

import (
	"os"
	"path/filepath"
	"testing"

	"rk/internal/cron"
)

func TestReminderTargetsCoordinatorAndReconcilesOnlyExactDeadline(t *testing.T) {
	dir := t.TempDir()
	shift := Shift{ID: "a", Expires: "2031-06-05T14:42:39Z"}
	run := func(s *Shift, id string) error { return updateReminder(dir, "work", s, id) }
	if err := run(&shift, ""); err != nil {
		t.Fatal(err)
	}
	if err := run(&shift, ""); err != nil {
		t.Fatal(err)
	}
	path, _ := cron.EntriesPath(dir, "work")
	e, d := cron.LoadEntries(path)
	if len(d) != 0 || len(e) != 1 || e[0].Target.Role != "coordinator" || e[0].Schedule.Expr != "CRON_TZ=UTC 43 14 5 6 *" || len(e[0].Respawn) != 0 {
		t.Fatal("incorrect advisory cron entry", e, d)
	}
	changed := shift
	changed.Expires = "2031-06-05T15:43:00Z"
	if run(&changed, "") == nil {
		t.Fatal("accepted earlier deadline")
	}
	changed = shift
	changed.ID = "b"
	if run(&changed, "") == nil {
		t.Fatal("accepted earlier shift")
	}
	if run(nil, "b") == nil {
		t.Fatal("cancelled another shift's reminder")
	}
	if err := run(nil, "a"); err != nil {
		t.Fatal(err)
	}
	if err := run(nil, "a"); err != nil {
		t.Fatal(err)
	}
	e, d = cron.LoadEntries(path)
	if len(e) != 0 || len(d) != 0 {
		t.Fatal("reminder survived closure")
	}
	if err := os.WriteFile(filepath.Join(dir, "work.yaml"), []byte("corrupt: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(&shift, ""); err == nil {
		t.Fatal("ignored ambiguous cron file")
	}
}
