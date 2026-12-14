package snapshot

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestStoreListIgnoresDotPrefixedCohortFiles(t *testing.T) {
	s := NewStore(t.TempDir())
	base := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	if _, err := s.Write(testSnap("kit", base, "serve")); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteActiveCohort("boot-1", base, []string{"kit"}); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteShutdownCohort(&ShutdownCohort{
		BootID:     "boot-0",
		ShutdownAt: base.Add(-time.Hour),
		Servers:    []string{"work"},
	}); err != nil {
		t.Fatal(err)
	}

	entries, err := s.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Server != "kit" {
		t.Fatalf("Store.List = %+v, want only [kit]", entries)
	}
}

func TestReconcileOnStartup_SealsDeadCohortAndAutoTombstonesStrays(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	tActive := time.Date(2026, 12, 14, 11, 55, 0, 0, time.UTC)

	// kit and work were active before shutdown; old-empty was a frozen
	// _rk-ctl-only server whose last session closed earlier.
	for _, srv := range []string{"kit", "work", "old-empty"} {
		if _, err := s.Write(testSnap(srv, t0, "main")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.WriteActiveCohort("boot-1", tActive, []string{"work", "kit", "rk-daemon"}); err != nil {
		t.Fatal(err)
	}

	if err := s.ReconcileOnStartup(nil, "boot-2"); err != nil {
		t.Fatalf("ReconcileOnStartup: %v", err)
	}

	shutdown, err := s.LoadShutdownCohort()
	if err != nil || shutdown == nil {
		t.Fatalf("LoadShutdownCohort = %+v, %v", shutdown, err)
	}
	if shutdown.BootID != "boot-1" || !shutdown.ShutdownAt.Equal(tActive) {
		t.Errorf("shutdown metadata = %+v, want boot-1 @ %v", shutdown, tActive)
	}
	if !reflect.DeepEqual(shutdown.Servers, []string{"kit", "work"}) {
		t.Errorf("shutdown servers = %v, want [kit work]", shutdown.Servers)
	}

	// old-empty must be auto-tombstoned (auditedKill: true).
	entries, err := s.List("old-empty")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].DiedAt == nil || !entries[0].AuditedKill {
		t.Errorf("old-empty entries = %+v, want audited tombstone", entries)
	}

	// .active.json reset for boot-2 with no live active servers.
	active, err := s.LoadActiveCohort()
	if err != nil || active == nil {
		t.Fatalf("LoadActiveCohort = %+v, %v", active, err)
	}
	if active.BootID != "boot-2" || len(active.Servers) != 0 {
		t.Errorf("active = %+v, want boot-2 with []", active)
	}

	// Back-to-back empty reboot before anything becomes active preserves
	// .last-shutdown.json.
	if err := s.ReconcileOnStartup(nil, "boot-3"); err != nil {
		t.Fatalf("second ReconcileOnStartup: %v", err)
	}
	shutdown2, err := s.LoadShutdownCohort()
	if err != nil || shutdown2 == nil || !reflect.DeepEqual(shutdown2.Servers, []string{"kit", "work"}) {
		t.Fatalf("second reboot clobbered shutdown cohort: %+v, %v", shutdown2, err)
	}
}

func TestReconcileOnStartup_NormalRestartPreservesLiveAndCreatesNoShutdown(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	for _, srv := range []string{"kit", "work"} {
		if _, err := s.Write(testSnap(srv, t0, "main")); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.WriteActiveCohort("boot-1", t0, []string{"kit", "work"}); err != nil {
		t.Fatal(err)
	}

	// Daemon restarted under KillMode=process — both servers are still live.
	if err := s.ReconcileOnStartup([]string{"kit", "work"}, "boot-1"); err != nil {
		t.Fatal(err)
	}
	shutdown, err := s.LoadShutdownCohort()
	if err != nil {
		t.Fatal(err)
	}
	if shutdown != nil {
		t.Errorf("shutdown cohort created on normal daemon restart: %+v", shutdown)
	}
	active, err := s.LoadActiveCohort()
	if err != nil || active == nil || !reflect.DeepEqual(active.Servers, []string{"kit", "work"}) {
		t.Errorf("active = %+v, %v, want [kit work]", active, err)
	}
}

func TestReconcileOnStartup_PreUpgradeFirstBootAndCorruptFiles(t *testing.T) {
	t.Run("pre-upgrade store with no .active.json preserves snapshots", func(t *testing.T) {
		s := NewStore(t.TempDir())
		if _, err := s.Write(testSnap("kit", time.Now().UTC(), "main")); err != nil {
			t.Fatal(err)
		}
		if err := s.ReconcileOnStartup(nil, "boot-1"); err != nil {
			t.Fatal(err)
		}
		if s.HasActiveCohort() {
			t.Error(".active.json should remain absent on pre-upgrade first boot")
		}
		latest, err := s.LoadLatest("kit")
		if err != nil || latest == nil {
			t.Errorf("pre-upgrade snapshot lost: %+v, %v", latest, err)
		}
	})

	t.Run("corrupt .active.json degrades cleanly", func(t *testing.T) {
		dir := t.TempDir()
		s := NewStore(dir)
		if err := os.WriteFile(filepath.Join(dir, activeCohortFile), []byte("{corrupt"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := s.ReconcileOnStartup(nil, "boot-1"); err != nil {
			t.Errorf("ReconcileOnStartup on corrupt file should degrade, got %v", err)
		}
	})
}

func TestDismissAndRemoveFromShutdownCohort(t *testing.T) {
	s := NewStore(t.TempDir())
	t0 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	if _, err := s.Write(testSnap("kit", t0, "main")); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteShutdownCohort(&ShutdownCohort{
		BootID:     "boot-1",
		ShutdownAt: t0,
		Servers:    []string{"kit", "work"},
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.Dismiss("kit"); err != nil {
		t.Fatalf("Dismiss(kit): %v", err)
	}
	c, err := s.LoadShutdownCohort()
	if err != nil || c == nil || !reflect.DeepEqual(c.Servers, []string{"work"}) {
		t.Fatalf("after Dismiss(kit): %+v, %v, want [work]", c, err)
	}

	// Dismissing the remaining entry removes .last-shutdown.json even when no
	// {server}.json exists for it.
	if err := s.Dismiss("work"); err != nil {
		t.Fatalf("Dismiss(work): %v", err)
	}
	c, err = s.LoadShutdownCohort()
	if err != nil || c != nil {
		t.Fatalf("after Dismiss(work): %+v, %v, want nil (file removed)", c, err)
	}
}
