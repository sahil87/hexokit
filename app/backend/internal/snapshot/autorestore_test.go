package snapshot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestRunAutorestoreOnBoot_SkipGuards(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	seedStore := func(t *testing.T, cohortBoot string, servers []string) *Store {
		t.Helper()
		s := NewStore(t.TempDir())
		for _, srv := range servers {
			if _, err := s.Write(testSnap(srv, t0, "main")); err != nil {
				t.Fatal(err)
			}
		}
		if len(servers) > 0 {
			if err := s.WriteShutdownCohort(&ShutdownCohort{
				BootID:     cohortBoot,
				ShutdownAt: t0,
				Servers:    servers,
			}); err != nil {
				t.Fatal(err)
			}
		}
		return s
	}

	neverRestore := func(t *testing.T) func(context.Context, string, *Snapshot, RestoreOptions) (*Report, error) {
		return func(_ context.Context, server string, _ *Snapshot, _ RestoreOptions) (*Report, error) {
			t.Fatalf("RestoreFn unexpectedly called for %q", server)
			return nil, nil
		}
	}

	t.Run("disabled setting", func(t *testing.T) {
		s := seedStore(t, "boot-1", []string{"kit"})
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          false,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "disabled" {
			t.Errorf("Skipped = %q, want disabled", got.Skipped)
		}
	})

	t.Run("disabled autostart", func(t *testing.T) {
		s := seedStore(t, "boot-1", []string{"kit"})
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: false,
			CurrentBootID:    "boot-2",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "disabled" {
			t.Errorf("Skipped = %q, want disabled", got.Skipped)
		}
	})

	t.Run("nil store", func(t *testing.T) {
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "no-store" {
			t.Errorf("Skipped = %q, want no-store", got.Skipped)
		}
	})

	t.Run("empty boot ID", func(t *testing.T) {
		s := seedStore(t, "boot-1", []string{"kit"})
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "  ",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "unknown-boot-id" {
			t.Errorf("Skipped = %q, want unknown-boot-id", got.Skipped)
		}
	})

	t.Run("absent shutdown cohort", func(t *testing.T) {
		s := NewStore(t.TempDir())
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "empty-cohort" {
			t.Errorf("Skipped = %q, want empty-cohort", got.Skipped)
		}
	})

	t.Run("corrupt shutdown cohort", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, shutdownCohortFile), []byte("{bad"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            NewStore(dir),
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "empty-cohort" {
			t.Errorf("Skipped = %q, want empty-cohort", got.Skipped)
		}
	})

	t.Run("same boot ID leaves cohort untouched", func(t *testing.T) {
		s := seedStore(t, "boot-1", []string{"kit"})
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-1",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "same-boot" {
			t.Errorf("Skipped = %q, want same-boot", got.Skipped)
		}
		cohort, err := s.LoadShutdownCohort()
		if err != nil || cohort == nil || !reflect.DeepEqual(cohort.Servers, []string{"kit"}) {
			t.Errorf("cohort modified on same-boot skip: %+v, %v", cohort, err)
		}
	})

	t.Run("empty cohort boot ID counts as same-boot", func(t *testing.T) {
		s := seedStore(t, "  ", []string{"kit"})
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "same-boot" {
			t.Errorf("Skipped = %q, want same-boot", got.Skipped)
		}
	})

	t.Run("already attempted on current boot", func(t *testing.T) {
		s := seedStore(t, "boot-1", []string{"kit"})
		if err := s.WriteAutorestoreState(AutorestoreState{
			BootID:      "boot-2",
			AttemptedAt: t0,
		}); err != nil {
			t.Fatal(err)
		}
		got := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            s,
			RestoreFn:        neverRestore(t),
		})
		if got.Skipped != "already-attempted" {
			t.Errorf("Skipped = %q, want already-attempted", got.Skipped)
		}
	})
}

func TestRunAutorestoreOnBoot_RestoresCohortRetainsFailuresAndDedupes(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	s := NewStore(dir)

	for _, srv := range []string{"alpha", "beta", "gamma"} {
		if _, err := s.Write(testSnap(srv, t0, "main")); err != nil {
			t.Fatal(err)
		}
	}
	// Include "missing" which has no {server}.json snapshot, and "alpha" which
	// is already live on this boot.
	if err := s.WriteShutdownCohort(&ShutdownCohort{
		BootID:     "boot-1",
		ShutdownAt: t0,
		Servers:    []string{"alpha", "beta", "gamma", "missing"},
	}); err != nil {
		t.Fatal(err)
	}
	// Seed a corrupt .autorestore.json to verify graceful degradation.
	if err := os.WriteFile(filepath.Join(dir, autorestoreStateFile), []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls []string
	summary := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
		Enabled:          true,
		AutostartEnabled: true,
		CurrentBootID:    "boot-2",
		Store:            s,
		LiveServers:      []string{"alpha"},
		RestoreFn: func(ctx context.Context, server string, snap *Snapshot, ropts RestoreOptions) (*Report, error) {
			// Pre-restore marker must already exist on disk before any restore starts.
			st, err := s.LoadAutorestoreState()
			if err != nil || st == nil || st.BootID != "boot-2" {
				t.Fatalf("pre-restore boot marker missing during RestoreFn(%q): %+v, %v", server, st, err)
			}
			if _, ok := ctx.Deadline(); !ok {
				t.Errorf("RestoreFn(%q) context has no deadline", server)
			}
			if !ropts.ResumeAgents {
				t.Errorf("RestoreFn(%q) ResumeAgents = false, want true", server)
			}
			if snap == nil || snap.Server != server {
				t.Errorf("RestoreFn(%q) got unexpected snap %+v", server, snap)
			}
			calls = append(calls, server)
			if server == "gamma" {
				return nil, errors.New("tmux boom")
			}
			return &Report{Server: server}, nil
		},
	})

	if summary.Skipped != "" {
		t.Fatalf("Skipped = %q, want empty", summary.Skipped)
	}
	if !reflect.DeepEqual(calls, []string{"beta", "gamma"}) {
		t.Errorf("RestoreFn calls = %v, want [beta gamma]", calls)
	}
	if !reflect.DeepEqual(summary.Restored, []string{"beta"}) {
		t.Errorf("Restored = %v, want [beta]", summary.Restored)
	}
	if !reflect.DeepEqual(summary.Failed, []string{"gamma", "missing"}) {
		t.Errorf("Failed = %v, want [gamma missing]", summary.Failed)
	}

	// alpha (live) and beta (restored) removed; gamma and missing retained.
	cohort, err := s.LoadShutdownCohort()
	if err != nil || cohort == nil {
		t.Fatalf("LoadShutdownCohort = %+v, %v", cohort, err)
	}
	if !reflect.DeepEqual(cohort.Servers, []string{"gamma", "missing"}) {
		t.Errorf("remaining cohort = %v, want [gamma missing]", cohort.Servers)
	}

	// .autorestore.json persisted with final Restored + Failed.
	st, err := s.LoadAutorestoreState()
	if err != nil || st == nil {
		t.Fatalf("LoadAutorestoreState = %+v, %v", st, err)
	}
	if st.BootID != "boot-2" || !reflect.DeepEqual(st.Restored, []string{"beta"}) || !reflect.DeepEqual(st.Failed, []string{"gamma", "missing"}) {
		t.Errorf("persisted state = %+v", st)
	}

	// Store.List must ignore .autorestore.json.
	entries, err := s.List("")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Errorf("Store.List returned %d entries, want 3 (dotfile must be skipped)", len(entries))
	}

	// A second invocation on boot-2 is deduped without calling RestoreFn.
	second := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
		Enabled:          true,
		AutostartEnabled: true,
		CurrentBootID:    "boot-2",
		Store:            s,
		RestoreFn: func(context.Context, string, *Snapshot, RestoreOptions) (*Report, error) {
			t.Fatal("RestoreFn called on second invocation for same boot")
			return nil, nil
		},
	})
	if second.Skipped != "already-attempted" {
		t.Errorf("second invocation Skipped = %q, want already-attempted", second.Skipped)
	}
}

func TestRunAutorestoreOnBoot_ContextCancelAndTimeout(t *testing.T) {
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	t.Run("parent cancel stops remaining servers and retains them in cohort", func(t *testing.T) {
		s := NewStore(t.TempDir())
		for _, srv := range []string{"a", "b", "c"} {
			if _, err := s.Write(testSnap(srv, t0, "main")); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.WriteShutdownCohort(&ShutdownCohort{
			BootID:     "boot-1",
			ShutdownAt: t0,
			Servers:    []string{"a", "b", "c"},
		}); err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithCancel(context.Background())
		summary := RunAutorestoreOnBoot(ctx, AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            s,
			RestoreFn: func(_ context.Context, server string, _ *Snapshot, _ RestoreOptions) (*Report, error) {
				if server == "a" {
					cancel()
					return &Report{Server: "a"}, nil
				}
				t.Fatalf("RestoreFn unexpectedly called after cancel for %q", server)
				return nil, nil
			},
		})
		if !reflect.DeepEqual(summary.Restored, []string{"a"}) {
			t.Errorf("Restored = %v, want [a]", summary.Restored)
		}
		if !reflect.DeepEqual(summary.Failed, []string{"b", "c"}) {
			t.Errorf("Failed = %v, want [b c]", summary.Failed)
		}
		cohort, err := s.LoadShutdownCohort()
		if err != nil || cohort == nil || !reflect.DeepEqual(cohort.Servers, []string{"b", "c"}) {
			t.Errorf("remaining cohort = %+v, %v, want [b c]", cohort, err)
		}
	})

	t.Run("per-server timeout bounds slow restore", func(t *testing.T) {
		s := NewStore(t.TempDir())
		if _, err := s.Write(testSnap("slow", t0, "main")); err != nil {
			t.Fatal(err)
		}
		if err := s.WriteShutdownCohort(&ShutdownCohort{
			BootID:     "boot-1",
			ShutdownAt: t0,
			Servers:    []string{"slow"},
		}); err != nil {
			t.Fatal(err)
		}

		summary := RunAutorestoreOnBoot(context.Background(), AutorestoreOptions{
			Enabled:          true,
			AutostartEnabled: true,
			CurrentBootID:    "boot-2",
			Store:            s,
			PerServerTimeout: 20 * time.Millisecond,
			RestoreFn: func(ctx context.Context, _ string, _ *Snapshot, _ RestoreOptions) (*Report, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		})
		if !reflect.DeepEqual(summary.Failed, []string{"slow"}) {
			t.Errorf("Failed = %v, want [slow]", summary.Failed)
		}
	})
}
