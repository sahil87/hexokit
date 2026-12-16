package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hexokit/internal/snapshot"
	"hexokit/internal/tmux"
)

func seedTestSnapshot(server string) *snapshot.Snapshot {
	return &snapshot.Snapshot{
		Server:  server,
		TakenAt: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC),
		Sessions: []snapshot.Session{{
			Name: "main",
			Windows: []snapshot.Window{{
				Index: 0,
				Name:  "shell",
				Panes: []snapshot.Pane{{Index: 0, Cwd: "/tmp"}},
			}},
		}},
	}
}

func assertFileExists(t *testing.T, path string, want bool) {
	t.Helper()
	_, err := os.Stat(path)
	got := err == nil
	if got != want {
		t.Errorf("marker %q exists = %v, want %v (stat err: %v)", path, got, want, err)
	}
}

func TestSeedHomeWorkspaceIfFresh_AllowlistSkipsWithoutMarker(t *testing.T) {
	t.Run("via env var", func(t *testing.T) {
		t.Setenv(tmux.ServerAllowlistEnv, "rk-test-e2e-abc-*")
		marker := filepath.Join(t.TempDir(), "state", "home-seeded")
		called := false

		seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
			MarkerPath: marker,
			SnapStore:  snapshot.NewStore(t.TempDir()),
			CreateSession: func(string, string, string, string) error {
				called = true
				return nil
			},
		})
		if err != nil || seeded {
			t.Fatalf("got (%v, %v), want (false, nil)", seeded, err)
		}
		if called {
			t.Error("CreateSession should not be called when allowlist is active")
		}
		assertFileExists(t, marker, false)
	})

	t.Run("via option flag", func(t *testing.T) {
		t.Setenv(tmux.ServerAllowlistEnv, "")
		marker := filepath.Join(t.TempDir(), "state", "home-seeded")
		called := false

		seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
			AllowlistActive: true,
			MarkerPath:      marker,
			SnapStore:       snapshot.NewStore(t.TempDir()),
			CreateSession: func(string, string, string, string) error {
				called = true
				return nil
			},
		})
		if err != nil || seeded {
			t.Fatalf("got (%v, %v), want (false, nil)", seeded, err)
		}
		if called {
			t.Error("CreateSession should not be called when AllowlistActive is true")
		}
		assertFileExists(t, marker, false)
	})
}

func TestSeedHomeWorkspaceIfFresh_ExistingMarkerSkips(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "")
	marker := filepath.Join(t.TempDir(), "home-seeded")
	if err := os.WriteFile(marker, []byte("status=seeded\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false

	seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath: marker,
		SnapStore:  snapshot.NewStore(t.TempDir()),
		CreateSession: func(string, string, string, string) error {
			called = true
			return nil
		},
	})
	if err != nil || seeded {
		t.Fatalf("got (%v, %v), want (false, nil)", seeded, err)
	}
	if called {
		t.Error("CreateSession should not be called when marker already exists")
	}
}

func TestSeedHomeWorkspaceIfFresh_ExistingLiveWorkspaceWritesMarkerAndSkips(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "")
	marker := filepath.Join(t.TempDir(), "nested", "home-seeded")
	called := false

	seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath:  marker,
		LiveServers: []string{ServerSocket, "work"},
		SnapStore:   snapshot.NewStore(t.TempDir()),
		CreateSession: func(string, string, string, string) error {
			called = true
			return nil
		},
	})
	if err != nil || seeded {
		t.Fatalf("got (%v, %v), want (false, nil)", seeded, err)
	}
	if called {
		t.Error("CreateSession should not be called when a non-infra user workspace is live")
	}
	assertFileExists(t, marker, true)
}

func TestSeedHomeWorkspaceIfFresh_SnapshotHistoryWritesMarkerAndSkips(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, store *snapshot.Store)
	}{
		{
			name: "active cohort",
			setup: func(t *testing.T, store *snapshot.Store) {
				if err := store.WriteActiveCohort("boot-1", time.Now().UTC(), []string{"work"}); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "shutdown cohort",
			setup: func(t *testing.T, store *snapshot.Store) {
				if err := store.WriteShutdownCohort(&snapshot.ShutdownCohort{
					BootID:     "boot-0",
					ShutdownAt: time.Now().UTC(),
					Servers:    []string{"kit"},
				}); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "live latest snapshot",
			setup: func(t *testing.T, store *snapshot.Store) {
				if _, err := store.Write(seedTestSnapshot("kit")); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "died tombstone",
			setup: func(t *testing.T, store *snapshot.Store) {
				if _, err := store.Write(seedTestSnapshot("kit")); err != nil {
					t.Fatal(err)
				}
				if _, err := store.Tombstone("kit", time.Now().UTC(), true); err != nil {
					t.Fatal(err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tmux.ServerAllowlistEnv, "")
			store := snapshot.NewStore(t.TempDir())
			tc.setup(t, store)

			marker := filepath.Join(t.TempDir(), "state", "home-seeded")
			called := false
			seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
				MarkerPath:  marker,
				LiveServers: []string{ServerSocket},
				SnapStore:   store,
				CreateSession: func(string, string, string, string) error {
					called = true
					return nil
				},
			})
			if err != nil || seeded {
				t.Fatalf("got (%v, %v), want (false, nil)", seeded, err)
			}
			if called {
				t.Error("CreateSession should not be called when snapshot history exists")
			}
			assertFileExists(t, marker, true)
		})
	}
}

func TestSeedHomeWorkspaceIfFresh_CorruptShutdownCohortFailsClosed(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "")
	snapDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(snapDir, ".last-shutdown.json"), []byte("{not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "home-seeded")
	called := false

	seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath: marker,
		SnapStore:  snapshot.NewStore(snapDir),
		CreateSession: func(string, string, string, string) error {
			called = true
			return nil
		},
	})
	if err != nil || seeded {
		t.Fatalf("got (%v, %v), want (false, nil)", seeded, err)
	}
	if called {
		t.Error("CreateSession should not be called on corrupt shutdown cohort")
	}
	assertFileExists(t, marker, false)
}

func TestSeedHomeWorkspaceIfFresh_FreshInstallSeedsAndWritesMarker(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "")
	// Brand-new state directory does not exist yet — must be created before fsatomic.WriteFile.
	marker := filepath.Join(t.TempDir(), "new-state-home", "home-seeded")
	var gotServer, gotSession, gotWindow, gotCWD string

	seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath:  marker,
		LiveServers: []string{ServerSocket, "rk-jobs", "rk-code-server", "rk-test-e2e-1"},
		SnapStore:   snapshot.NewStore(t.TempDir()),
		HomeDir:     func() string { return "/Users/tester" },
		CreateSession: func(server, session, window, cwd string) error {
			gotServer, gotSession, gotWindow, gotCWD = server, session, window, cwd
			return nil
		},
	})
	if err != nil || !seeded {
		t.Fatalf("got (%v, %v), want (true, nil)", seeded, err)
	}
	if gotServer != DefaultHomeServer || gotSession != DefaultHomeSession || gotWindow != DefaultHomeWindow || gotCWD != "/Users/tester" {
		t.Errorf("CreateSession(%q, %q, %q, %q), want (%q, %q, %q, %q)",
			gotServer, gotSession, gotWindow, gotCWD,
			DefaultHomeServer, DefaultHomeSession, DefaultHomeWindow, "/Users/tester")
	}
	assertFileExists(t, marker, true)

	// Re-running after deletion of `home` must not re-seed.
	secondCalls := 0
	seeded2, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath: marker,
		SnapStore:  snapshot.NewStore(t.TempDir()),
		CreateSession: func(string, string, string, string) error {
			secondCalls++
			return nil
		},
	})
	if err != nil || seeded2 || secondCalls != 0 {
		t.Fatalf("second run = (%v, %v, calls=%d), want (false, nil, 0)", seeded2, err, secondCalls)
	}
}

func TestSeedHomeWorkspaceIfFresh_CreateFailureLeavesMarkerUnwritten(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "")
	marker := filepath.Join(t.TempDir(), "state", "home-seeded")
	boom := errors.New("tmux unavailable")

	seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath: marker,
		SnapStore:  snapshot.NewStore(t.TempDir()),
		HomeDir:    func() string { return "/Users/tester" },
		CreateSession: func(string, string, string, string) error {
			return boom
		},
	})
	if !errors.Is(err, boom) || seeded {
		t.Fatalf("got (%v, %v), want (false, %v)", seeded, err, boom)
	}
	assertFileExists(t, marker, false)
}

func TestSeedHomeWorkspaceIfFresh_MarkerStatErrorFailsClosed(t *testing.T) {
	t.Setenv(tmux.ServerAllowlistEnv, "")
	// Place a regular file where the marker's parent directory would be so
	// os.Stat(marker) returns ENOTDIR (non-NotExist error).
	blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(blockingFile, "home-seeded")
	called := false

	seeded, err := SeedHomeWorkspaceIfFresh(context.Background(), SeedHomeOptions{
		MarkerPath: marker,
		SnapStore:  snapshot.NewStore(t.TempDir()),
		CreateSession: func(string, string, string, string) error {
			called = true
			return nil
		},
	})
	if err == nil || seeded {
		t.Fatalf("got (%v, %v), want (false, non-nil error)", seeded, err)
	}
	if called {
		t.Error("CreateSession should not be called when marker stat fails")
	}
}
