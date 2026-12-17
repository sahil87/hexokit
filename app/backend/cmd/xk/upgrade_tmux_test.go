package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"hexokit/internal/daemon"
	"hexokit/internal/snapshot"
	"hexokit/internal/tmux"
)

type upgradeTmuxTestHarness struct {
	binaryVersion tmux.Version
	binaryOK      bool
	liveServers   []string
	listErr       error
	serverVers    map[string]tmux.Version
	captures      map[string]*snapshot.Snapshot
	captureErr    map[string]error
	isTTY         bool
	storeDir      string
	logsDir       string
	stableExe     string

	spawnCalled        bool
	spawnBin           string
	spawnLog           string
	spawnNonDaemon     []string
	spawnIncludeDaemon bool
	spawnNoResume      bool
	spawnDelayMS       int
	spawnErr           error
}

func setupUpgradeTmuxTest(t *testing.T) *upgradeTmuxTestHarness {
	t.Helper()
	tmp := t.TempDir()
	h := &upgradeTmuxTestHarness{
		binaryVersion: tmux.Version{Major: 3, Minor: 8, Fork: 3, Raw: "3.8a-hk3"},
		binaryOK:      true,
		serverVers:    map[string]tmux.Version{},
		captures:      map[string]*snapshot.Snapshot{},
		captureErr:    map[string]error{},
		storeDir:      filepath.Join(tmp, "snapshots"),
		logsDir:       filepath.Join(tmp, "logs"),
		stableExe:     "/fake/bin/hexokit",
	}

	origCur := upgradeTmuxCurrentVersionFn
	origList := upgradeTmuxListServersFn
	origSrvVer := upgradeTmuxServerVersionFn
	origCapture := upgradeTmuxCaptureServerFn
	origTTY := upgradeTmuxStdinTTYFn
	origLogs := upgradeTmuxLogsDirFn
	origExe := upgradeTmuxStableExeFn
	origSpawn := upgradeTmuxSpawnDetachedFn
	origStore := newSnapshotStore

	upgradeTmuxCurrentVersionFn = func(context.Context) (tmux.Version, bool) {
		return h.binaryVersion, h.binaryOK
	}
	upgradeTmuxListServersFn = func(context.Context) ([]string, error) {
		if h.listErr != nil {
			return nil, h.listErr
		}
		return h.liveServers, nil
	}
	upgradeTmuxServerVersionFn = func(_ context.Context, server string) (tmux.Version, bool) {
		v, ok := h.serverVers[server]
		return v, ok
	}
	upgradeTmuxCaptureServerFn = func(_ context.Context, server string) (*snapshot.Snapshot, error) {
		if err := h.captureErr[server]; err != nil {
			return nil, err
		}
		if snap, ok := h.captures[server]; ok {
			return snap, nil
		}
		return &snapshot.Snapshot{
			Server:  server,
			TakenAt: time.Now().UTC(),
			Sessions: []snapshot.Session{
				{
					Name: "main",
					Windows: []snapshot.Window{
						{Index: 0, ID: "@0", Name: "shell", Panes: []snapshot.Pane{{Index: 0, Cwd: "/tmp"}}},
					},
				},
			},
		}, nil
	}
	upgradeTmuxStdinTTYFn = func(io.Reader) bool { return h.isTTY }
	upgradeTmuxLogsDirFn = func() (string, error) { return h.logsDir, nil }
	upgradeTmuxStableExeFn = func() (string, error) { return h.stableExe, nil }
	upgradeTmuxSpawnDetachedFn = func(binPath, logPath string, nonDaemon []string, includeDaemon, noResume bool, delayMS int) error {
		h.spawnCalled = true
		h.spawnBin = binPath
		h.spawnLog = logPath
		h.spawnNonDaemon = append([]string(nil), nonDaemon...)
		h.spawnIncludeDaemon = includeDaemon
		h.spawnNoResume = noResume
		h.spawnDelayMS = delayMS
		return h.spawnErr
	}
	newSnapshotStore = func() (*snapshot.Store, error) {
		return snapshot.NewStore(h.storeDir), nil
	}

	t.Cleanup(func() {
		upgradeTmuxCurrentVersionFn = origCur
		upgradeTmuxListServersFn = origList
		upgradeTmuxServerVersionFn = origSrvVer
		upgradeTmuxCaptureServerFn = origCapture
		upgradeTmuxStdinTTYFn = origTTY
		upgradeTmuxLogsDirFn = origLogs
		upgradeTmuxStableExeFn = origExe
		upgradeTmuxSpawnDetachedFn = origSpawn
		newSnapshotStore = origStore
	})
	return h
}

func runUpgradeTmuxCmd(t *testing.T, stdin string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(append([]string{"mux", "upgrade-tmux"}, args...))
	err = root.Execute()
	return outBuf.String(), errBuf.String(), err
}

func TestMuxUpgradeTmuxUsageValidation(t *testing.T) {
	setupUpgradeTmuxTest(t)

	cases := []struct {
		name string
		args []string
	}{
		{"neither server nor --all", nil},
		{"both server and --all", []string{"work", "--all"}},
		{"too many positionals", []string{"work", "notes"}},
		{"invalid server name", []string{"bad.name"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runUpgradeTmuxCmd(t, "", tc.args...)
			if err == nil {
				t.Fatalf("expected usage error, got nil")
			}
			if got := exitCode(err); got != 2 {
				t.Errorf("exitCode = %d, want 2 (err=%v)", got, err)
			}
		})
	}

	t.Run("rejects inherited -L flag", func(t *testing.T) {
		root := newRootCmd()
		var outBuf, errBuf bytes.Buffer
		root.SetOut(&outBuf)
		root.SetErr(&errBuf)
		root.SetArgs([]string{"mux", "-L", "work", "upgrade-tmux", "--all", "--yes"})
		err := root.Execute()
		if err == nil || exitCode(err) != 2 {
			t.Fatalf("expected exit 2 on inherited -L, got err=%v code=%d", err, exitCode(err))
		}
	})

	t.Run("internal worker flags are hidden from --help", func(t *testing.T) {
		stdout, _, err := runUpgradeTmuxCmd(t, "", "--help")
		if err != nil {
			t.Fatalf("--help failed: %v", err)
		}
		for _, hidden := range []string{"_detached-run", "_include-daemon", "_delay-ms"} {
			if strings.Contains(stdout, hidden) {
				t.Errorf("--help leaked hidden flag %q:\n%s", hidden, stdout)
			}
		}
	})
}

func TestMuxUpgradeTmuxFilteringAndAlreadyCurrent(t *testing.T) {
	t.Run("already current exits 0 without prompting or spawning", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.liveServers = []string{"work", daemon.ServerSocket}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 3, Raw: "3.8a-hk3"}
		h.serverVers[daemon.ServerSocket] = tmux.Version{Major: 3, Minor: 8, Fork: 3, Raw: "3.8a-hk3"}

		stdout, _, err := runUpgradeTmuxCmd(t, "", "--all")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if h.spawnCalled {
			t.Error("detached worker must not spawn when all servers are already current")
		}
		if !strings.Contains(stdout, "All tmux servers are already on 3.8a-hk3.") {
			t.Errorf("stdout = %q, want already-current message", stdout)
		}
	})

	t.Run("already current --json emits detached:false receipt", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.liveServers = []string{"work"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 3, Raw: "3.8a-hk3"}

		stdout, _, err := runUpgradeTmuxCmd(t, "", "--all", "--json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		var env struct {
			OK     bool               `json:"ok"`
			Result upgradeTmuxReceipt `json:"result"`
		}
		if err := json.Unmarshal([]byte(stdout), &env); err != nil {
			t.Fatalf("unmarshal json: %v (stdout=%q)", err, stdout)
		}
		if !env.OK || env.Result.Detached || len(env.Result.Servers) != 0 || env.Result.TargetVersion != "3.8a-hk3" {
			t.Errorf("unexpected receipt: %+v", env)
		}
	})

	t.Run("--all selects older user servers and rk-daemon, skips current and rk-test-*", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.liveServers = []string{"work", "fresh", daemon.ServerSocket, "rk-test-e2e-1"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"}
		h.serverVers["fresh"] = tmux.Version{Major: 3, Minor: 8, Fork: 3, Raw: "3.8a-hk3"}
		h.serverVers[daemon.ServerSocket] = tmux.Version{Major: 3, Minor: 8, Fork: 1, Raw: "3.8a-hk1"}
		h.serverVers["rk-test-e2e-1"] = tmux.Version{Major: 3, Minor: 4, Fork: 0, Raw: "3.4"}

		stdout, _, err := runUpgradeTmuxCmd(t, "", "--all", "--yes")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !h.spawnCalled {
			t.Fatal("expected detached worker spawn")
		}
		if !reflect.DeepEqual(h.spawnNonDaemon, []string{"work"}) {
			t.Errorf("spawnNonDaemon = %v, want [work]", h.spawnNonDaemon)
		}
		if !h.spawnIncludeDaemon {
			t.Error("expected spawnIncludeDaemon = true")
		}
		if h.spawnNoResume {
			t.Error("expected spawnNoResume = false by default")
		}
		if !strings.Contains(stdout, "Upgrading tmux servers (rk-daemon, work)") && !strings.Contains(stdout, "Upgrading tmux servers (work, rk-daemon)") {
			t.Errorf("stdout = %q, want upgrading servers feedback", stdout)
		}
	})

	t.Run("named server not live exits 1", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.liveServers = []string{"work"}
		_, _, err := runUpgradeTmuxCmd(t, "", "missing", "--yes")
		if err == nil || exitCode(err) != 1 {
			t.Fatalf("expected exit 1 for dead server, got err=%v code=%d", err, exitCode(err))
		}
	})

	t.Run("unknown binary version exits 1", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.binaryOK = false
		_, _, err := runUpgradeTmuxCmd(t, "", "--all", "--yes")
		if err == nil || exitCode(err) != 1 {
			t.Fatalf("expected exit 1 for unknown tmux binary, got err=%v code=%d", err, exitCode(err))
		}
	})
}

func TestMuxUpgradeTmuxConfirmationAndSnapshotFailClosed(t *testing.T) {
	t.Run("non-TTY without --yes refuses naming --yes", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.isTTY = false
		h.liveServers = []string{"work"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"}

		_, _, err := runUpgradeTmuxCmd(t, "", "work")
		if err == nil || exitCode(err) != 1 || !strings.Contains(err.Error(), "--yes") {
			t.Fatalf("expected exit 1 naming --yes, got err=%v code=%d", err, exitCode(err))
		}
		if h.spawnCalled {
			t.Error("must not spawn after non-TTY refusal")
		}
	})

	t.Run("TTY decline prints blast radius on stderr and aborts without spawning", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.isTTY = true
		h.liveServers = []string{"work"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"}

		stdout, stderr, err := runUpgradeTmuxCmd(t, "n\n", "work")
		if err == nil || !strings.Contains(err.Error(), "aborted") {
			t.Fatalf("expected aborted error, got %v", err)
		}
		if h.spawnCalled {
			t.Error("must not spawn after user declines")
		}
		if stdout != "" {
			t.Errorf("interactive prompt must not write to stdout, got %q", stdout)
		}
		if !strings.Contains(stderr, "1 session(s), 1 tab(s)") || !strings.Contains(stderr, "Continue? [y/N]") {
			t.Errorf("stderr prompt missing blast radius:\n%s", stderr)
		}
	})

	t.Run("TTY accept proceeds and writes snapshot before spawning", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.isTTY = true
		h.liveServers = []string{"work"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"}

		_, _, err := runUpgradeTmuxCmd(t, "y\n", "work")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !h.spawnCalled {
			t.Fatal("expected spawn after TTY confirmation")
		}
		store := snapshot.NewStore(h.storeDir)
		snap, err := store.LoadLatest("work")
		if err != nil || snap == nil {
			t.Fatalf("expected persisted pre-detach snapshot, got snap=%v err=%v", snap, err)
		}
	})

	t.Run("snapshot failure aborts fail-closed before spawning", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.liveServers = []string{"work"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"}
		h.captureErr["work"] = errors.New("tmux capture hung")

		_, _, err := runUpgradeTmuxCmd(t, "", "work", "--yes")
		if err == nil {
			t.Fatal("expected snapshot failure error")
		}
		if h.spawnCalled {
			t.Error("detached worker must never spawn when pre-detach snapshot fails")
		}
	})

	t.Run("--no-resume and --json receipt propagate cleanly", func(t *testing.T) {
		h := setupUpgradeTmuxTest(t)
		h.liveServers = []string{"work"}
		h.serverVers["work"] = tmux.Version{Major: 3, Minor: 8, Fork: 0, Raw: "3.8a"}

		stdout, _, err := runUpgradeTmuxCmd(t, "", "work", "--no-resume", "--yes", "--json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !h.spawnCalled || !h.spawnNoResume {
			t.Fatalf("expected spawn with noResume=true, got called=%v noResume=%v", h.spawnCalled, h.spawnNoResume)
		}
		var env struct {
			OK     bool               `json:"ok"`
			Result upgradeTmuxReceipt `json:"result"`
		}
		if err := json.Unmarshal([]byte(stdout), &env); err != nil {
			t.Fatalf("unmarshal json: %v", err)
		}
		if !env.OK || !env.Result.Detached || env.Result.Resume || !reflect.DeepEqual(env.Result.Servers, []string{"work"}) || !strings.HasSuffix(env.Result.LogPath, upgradeTmuxLogFileName) {
			t.Errorf("unexpected receipt: %+v", env)
		}
	})
}

func TestMuxUpgradeTmuxDetachedWorkerOrderAndResilience(t *testing.T) {
	t.Run("executes strict [6n6g] teardown and restore order", func(t *testing.T) {
		tmp := t.TempDir()
		store := snapshot.NewStore(tmp)
		for _, srv := range []string{"work", "notes"} {
			if _, err := store.Write(&snapshot.Snapshot{
				Server:  srv,
				TakenAt: time.Now().UTC(),
				Sessions: []snapshot.Session{{
					Name:    "s",
					Windows: []snapshot.Window{{Index: 0, ID: "@0", Name: "w", Panes: []snapshot.Pane{{Index: 0, Cwd: "/tmp"}}}},
				}},
			}); err != nil {
				t.Fatalf("seed snapshot %s: %v", srv, err)
			}
		}

		var events []string
		var gotResume []bool

		origStore := newSnapshotStore
		origIsRun := upgradeTmuxDaemonIsRunningFn
		origStop := upgradeTmuxDaemonStopFn
		origStart := upgradeTmuxDaemonStartFn
		origKill := upgradeTmuxKillServerFn
		origWait := upgradeTmuxSocketWaitFn
		origRestore := upgradeTmuxRestoreFn
		t.Cleanup(func() {
			newSnapshotStore = origStore
			upgradeTmuxDaemonIsRunningFn = origIsRun
			upgradeTmuxDaemonStopFn = origStop
			upgradeTmuxDaemonStartFn = origStart
			upgradeTmuxKillServerFn = origKill
			upgradeTmuxSocketWaitFn = origWait
			upgradeTmuxRestoreFn = origRestore
		})

		newSnapshotStore = func() (*snapshot.Store, error) { return store, nil }
		upgradeTmuxDaemonIsRunningFn = func() bool { return true }
		upgradeTmuxDaemonStopFn = func() error {
			events = append(events, "daemon.stop")
			return nil
		}
		upgradeTmuxKillServerFn = func(s string) error {
			events = append(events, "kill:"+s)
			return nil
		}
		upgradeTmuxSocketWaitFn = func(_ context.Context, servers []string, _ func(string, ...any)) {
			events = append(events, "wait:"+strings.Join(servers, ","))
		}
		upgradeTmuxRestoreFn = func(_ context.Context, s string, _ *snapshot.Snapshot, opts snapshot.RestoreOptions) (*snapshot.Report, error) {
			events = append(events, "restore:"+s)
			gotResume = append(gotResume, opts.ResumeAgents)
			return &snapshot.Report{}, nil
		}
		upgradeTmuxDaemonStartFn = func() error {
			events = append(events, "daemon.start")
			return nil
		}

		var logBuf bytes.Buffer
		err := runUpgradeTmuxDetached(context.Background(), &logBuf, []string{"work", "notes"}, true, false, 0)
		if err != nil {
			t.Fatalf("unexpected error: %v (log=%s)", err, logBuf.String())
		}

		want := []string{
			"daemon.stop",
			"kill:work",
			"kill:notes",
			"kill:" + daemon.ServerSocket,
			"wait:work,notes," + daemon.ServerSocket,
			"restore:work",
			"restore:notes",
			"daemon.start",
		}
		if !reflect.DeepEqual(events, want) {
			t.Errorf("events = %v\nwant   = %v", events, want)
		}
		if !reflect.DeepEqual(gotResume, []bool{true, true}) {
			t.Errorf("gotResume = %v, want [true true]", gotResume)
		}
	})

	t.Run("one failing restore still restores remaining servers and restarts daemon", func(t *testing.T) {
		tmp := t.TempDir()
		store := snapshot.NewStore(tmp)
		for _, srv := range []string{"work", "notes"} {
			_, _ = store.Write(&snapshot.Snapshot{
				Server:  srv,
				TakenAt: time.Now().UTC(),
				Sessions: []snapshot.Session{{
					Name:    "s",
					Windows: []snapshot.Window{{Index: 0, ID: "@0", Name: "w", Panes: []snapshot.Pane{{Index: 0, Cwd: "/tmp"}}}},
				}},
			})
		}

		var restored []string
		var daemonStarted bool
		var gotResume bool

		origStore := newSnapshotStore
		origIsRun := upgradeTmuxDaemonIsRunningFn
		origStop := upgradeTmuxDaemonStopFn
		origStart := upgradeTmuxDaemonStartFn
		origKill := upgradeTmuxKillServerFn
		origWait := upgradeTmuxSocketWaitFn
		origRestore := upgradeTmuxRestoreFn
		t.Cleanup(func() {
			newSnapshotStore = origStore
			upgradeTmuxDaemonIsRunningFn = origIsRun
			upgradeTmuxDaemonStopFn = origStop
			upgradeTmuxDaemonStartFn = origStart
			upgradeTmuxKillServerFn = origKill
			upgradeTmuxSocketWaitFn = origWait
			upgradeTmuxRestoreFn = origRestore
		})

		newSnapshotStore = func() (*snapshot.Store, error) { return store, nil }
		upgradeTmuxDaemonIsRunningFn = func() bool { return true }
		upgradeTmuxDaemonStopFn = func() error { return nil }
		upgradeTmuxKillServerFn = func(string) error { return nil }
		upgradeTmuxSocketWaitFn = func(context.Context, []string, func(string, ...any)) {}
		upgradeTmuxRestoreFn = func(_ context.Context, s string, _ *snapshot.Snapshot, opts snapshot.RestoreOptions) (*snapshot.Report, error) {
			gotResume = opts.ResumeAgents
			if s == "work" {
				return nil, errors.New("boom")
			}
			restored = append(restored, s)
			return &snapshot.Report{}, nil
		}
		upgradeTmuxDaemonStartFn = func() error {
			daemonStarted = true
			return nil
		}

		var logBuf bytes.Buffer
		err := runUpgradeTmuxDetached(context.Background(), &logBuf, []string{"work", "notes"}, false, true, 0)
		if err == nil {
			t.Fatal("expected error summarizing failed restore")
		}
		if !reflect.DeepEqual(restored, []string{"notes"}) {
			t.Errorf("restored = %v, want [notes]", restored)
		}
		if gotResume {
			t.Error("expected ResumeAgents=false under --no-resume")
		}
		if !daemonStarted {
			t.Error("expected daemon.Start even after partial restore failure")
		}
	})
}

func TestWaitUpgradeTmuxSocketsDeadUnlinksLingeringSocket(t *testing.T) {
	sockDir := t.TempDir()
	sockPath := filepath.Join(sockDir, "work")
	if err := os.WriteFile(sockPath, nil, 0o600); err != nil {
		t.Fatalf("create placeholder socket: %v", err)
	}

	origDir := upgradeTmuxSocketDirFn
	origAlive := upgradeTmuxServerAliveFn
	t.Cleanup(func() {
		upgradeTmuxSocketDirFn = origDir
		upgradeTmuxServerAliveFn = origAlive
	})

	calls := 0
	upgradeTmuxSocketDirFn = func() string { return sockDir }
	upgradeTmuxServerAliveFn = func(context.Context, string) error {
		calls++
		if calls == 1 {
			return nil // alive on first poll
		}
		return errors.New("no server running")
	}

	waitUpgradeTmuxSocketsDead(context.Background(), []string{"work"}, func(string, ...any) {})
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Errorf("expected dead socket file %q to be removed, stat err=%v", sockPath, err)
	}
}

func TestMuxUpgradeTmuxLiveTmuxIntegration(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}

	for _, tc := range []struct {
		name     string
		noResume bool
	}{
		{name: "resume_default", noResume: false},
		{name: "no_resume", noResume: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			socket := fmt.Sprintf("rk-test-upgtmux-%s-%d-%d", tc.name, os.Getpid(), time.Now().UnixNano())
			t.Cleanup(func() {
				_ = tmux.KillServer(socket)
				if dir := tmux.SocketDir(); dir != "" {
					_ = os.Remove(filepath.Join(dir, socket))
				}
			})

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			// Seed a real throwaway tmux server with two windows and a HexoKit option.
			if out, err := exec.CommandContext(ctx, "tmux", "-L", socket,
				"new-session", "-d", "-s", "alpha", "-n", "main", "-c", t.TempDir()).CombinedOutput(); err != nil {
				t.Fatalf("start throwaway tmux server: %v\n%s", err, out)
			}
			if out, err := exec.CommandContext(ctx, "tmux", "-L", socket,
				"new-window", "-d", "-t", "=alpha:", "-n", "agent", "-c", t.TempDir()).CombinedOutput(); err != nil {
				t.Fatalf("create second window: %v\n%s", err, out)
			}
			if out, err := exec.CommandContext(ctx, "tmux", "-L", socket,
				"set-option", "-w", "-t", "=alpha:agent", "@rk_win_note", "1700000000:keep me").CombinedOutput(); err != nil {
				t.Fatalf("stamp @rk_win_note: %v\n%s", err, out)
			}

			// Point snapshot store at a temp dir and stub daemon lifecycle so the host's
			// real rk-daemon is never touched, while CaptureServer/KillServer/ServerAlive/
			// RestoreWithOptions all execute against the real throwaway tmux server.
			storeDir := t.TempDir()
			origStore := newSnapshotStore
			origIsRun := upgradeTmuxDaemonIsRunningFn
			origStop := upgradeTmuxDaemonStopFn
			origStart := upgradeTmuxDaemonStartFn
			t.Cleanup(func() {
				newSnapshotStore = origStore
				upgradeTmuxDaemonIsRunningFn = origIsRun
				upgradeTmuxDaemonStopFn = origStop
				upgradeTmuxDaemonStartFn = origStart
			})
			newSnapshotStore = func() (*snapshot.Store, error) { return snapshot.NewStore(storeDir), nil }
			upgradeTmuxDaemonIsRunningFn = func() bool { return false }
			upgradeTmuxDaemonStopFn = func() error { return nil }
			upgradeTmuxDaemonStartFn = func() error { return nil }

			if err := snapshotUpgradeTmuxTargets(ctx, []string{socket}); err != nil {
				t.Fatalf("pre-detach snapshot failed: %v", err)
			}

			var logBuf bytes.Buffer
			if err := runUpgradeTmuxDetached(ctx, &logBuf, []string{socket}, false, tc.noResume, 0); err != nil {
				t.Fatalf("detached worker failed: %v\nlog:\n%s", err, logBuf.String())
			}

			wantLog := fmt.Sprintf("resume=%v", !tc.noResume)
			if !strings.Contains(logBuf.String(), wantLog) {
				t.Errorf("worker log missing %q:\n%s", wantLog, logBuf.String())
			}

			after, err := snapshot.CaptureServer(ctx, socket)
			if err != nil {
				t.Fatalf("capture restored server: %v", err)
			}
			if len(after.Sessions) != 1 || after.Sessions[0].Name != "alpha" {
				t.Fatalf("restored sessions = %+v, want single session alpha", after.Sessions)
			}
			if len(after.Sessions[0].Windows) != 2 {
				t.Fatalf("restored window count = %d, want 2", len(after.Sessions[0].Windows))
			}
			var sawNote bool
			for _, w := range after.Sessions[0].Windows {
				if w.Name == "agent" && w.Note == "1700000000:keep me" {
					sawNote = true
				}
			}
			if !sawNote {
				t.Errorf("restored windows missing @rk_win_note on agent window: %+v", after.Sessions[0].Windows)
			}
		})
	}
}
