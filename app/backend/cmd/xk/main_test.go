package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"hexokit/internal/daemon/autostart"
	"hexokit/internal/gigfacts"
	"hexokit/internal/gigfacts/gigfactstest"
	"hexokit/internal/riff"
	"hexokit/internal/tailnet"
	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// TestMain post-sweeps dead-PID test sockets AFTER all tests run, self-healing
// residue this run leaked when a test was SIGKILLed / panicked / OOMed before
// its t.Cleanup(kill-server) could fire. There is no pre-sweep: each run reaps
// its OWN residue on the way out, so cross-run janitoring is never load-bearing.
//
// The sweep is PID-scoped: a socket is reaped only when its embedded PID parses
// AND is dead, so a concurrently running `go test ./...` package (a separate
// live process) is never killed.
//
// The sweep logic is duplicated from internal/tmux/main_test.go: Go _test.go
// symbols are package-private and cannot be shared across packages, and a small
// duplicated helper beats exporting test-only logic from production code.
//
// It also installs a package-wide autostartStatusFn fake: every test that runs
// runDoctorChecks would otherwise reach the real service manager
// (systemctl/loginctl) through the doctor autostart row. The doctor gig
// seams also keep unrelated tests off the host's gig binary and config.
// fixtureGigDir is the fake gig on every child process's PATH (see TestMain).
var fixtureGigDir string

var (
	sharedBinOnce      sync.Once
	sharedBinDir       string
	sharedBinPath      string
	sharedBinErr       error
	sharedBinTmuxSeed  bool
	sharedBinTmuxPath  string
)

// sharedTestBinary builds the plain `./cmd/xk` binary once per `go test` run
// so e2e tests share one linked binary instead of invoking `go build` three
// times serially.
func sharedTestBinary(t *testing.T) string {
	t.Helper()
	sharedBinOnce.Do(func() {
		confPath := filepath.Join("..", "..", "build", "tmux.conf")
		if _, err := os.Stat(confPath); os.IsNotExist(err) {
			src, readErr := os.ReadFile(filepath.Join("..", "..", "..", "configs", "tmux", "default.conf"))
			if readErr != nil {
				sharedBinErr = fmt.Errorf("read canonical tmux.conf: %w", readErr)
				return
			}
			if writeErr := os.WriteFile(confPath, src, 0o644); writeErr != nil {
				sharedBinErr = fmt.Errorf("seed build/tmux.conf: %w", writeErr)
				return
			}
			sharedBinTmuxSeed = true
			sharedBinTmuxPath = confPath
		}
		dir, err := os.MkdirTemp("", "rk-test-bin-")
		if err != nil {
			sharedBinErr = fmt.Errorf("mktemp for test binary: %w", err)
			return
		}
		sharedBinDir = dir
		bin := filepath.Join(dir, "rk")
		buildCtx, buildCancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer buildCancel()
		if out, err := exec.CommandContext(buildCtx, "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
			sharedBinErr = fmt.Errorf("go build: %w\n%s", err, string(out))
			return
		}
		sharedBinPath = bin
	})
	if sharedBinErr != nil {
		t.Fatalf("%v", sharedBinErr)
	}
	return sharedBinPath
}

func TestMain(m *testing.M) {
	autostartStatusFn = func(context.Context) (autostart.Status, error) {
		return autostart.Status{}, nil
	}
	gigHooksFn = func(context.Context) ([]riff.GigHook, error) { return nil, riff.ErrGigMissing }
	gigVersionFn = func(context.Context) (string, error) { return "v0.5.17", nil }
	// The doctor agent-hooks row reads gig's status; the package default answers
	// "no rows" without running the host's gig, and the row's tests inject their
	// own reader.
	eventsStatusFn = func(context.Context) ([]gigfacts.EventsStatusRow, error) { return nil, nil }
	installedEventCLIsFn = func(context.Context) ([]string, error) { return nil, nil }
	// Keep unrelated doctor tests off any live daemon on the host.
	tailscaleDoctorStatusFn = func(context.Context) (*tailnet.Status, error) {
		return nil, errors.New("stubbed daemon unreachable")
	}
	// Keep update tests off the host's ambient shll binary; shll-delegation
	// tests explicitly stub lookShllForUpdateFn.
	lookShllForUpdateFn = func(string) (string, error) { return "", exec.ErrNotFound }
	// Keep unrelated shim/shell-init tests off the host's pinned 3.8a-hk5 tmux
	// and real $HOME; guarded-tmux and shell-init tests override these seams.
	probeRealTmuxVersionFn = func(string) (tmux.Version, bool) { return tmux.Version{}, false }
	tmuxShimPresentFn = func() bool { return false }
	// gig facts: every verb test runs against the committed v0.5.3 facts, so no
	// test reaches the host's gig. Tests of the loading paths override the seams.
	facts, err := gigfacts.Parse(gigfactstest.ClisFullMain())
	if err != nil {
		panic(err)
	}
	gigFactsCacheFn = func() (gigfacts.Facts, error) { return facts, nil }
	gigFactsCurrentCacheFn = func() (gigfacts.Facts, error) { return facts, nil }
	gigFactsReloadFn = func(context.Context) (gigfacts.Facts, error) { return facts, nil }
	gigFactsLoadFn = func(context.Context) (gigfacts.Facts, error) { return facts, nil }
	gigSkillDirsFn = fixtureSkillDirs
	applyGigFacts(facts)
	isHookSubproc := os.Getenv("RK_HOOK_SUBPROC") != "" ||
		os.Getenv("RK_CODEX_RUNTIME_CHILD") == "1" ||
		os.Getenv("RK_CODEX_RUNTIME_TEST") == "1"
	if !isHookSubproc {
		// Isolate unit tests from the developer's ambient tmux session: no test
		// may touch a live pane via inherited $TMUX / $TMUX_PANE, and any
		// unmocked agent-hook tmux write fails loudly instead of silently
		// mutating the caller's server (or falling back to the default socket).
		tmux.OriginalTMUX = ""
		_ = os.Unsetenv("TMUX_PANE")
		agentHookTmuxOutput = func(context.Context, []string) ([]byte, error) { return nil, nil }
		agentHookTmuxRunIsDefault = true
		agentHookTmuxRun = func(_ context.Context, args []string) error {
			panic(fmt.Sprintf("unmocked agentHookTmuxRun in unit test: tmux %v (stub agentHookTmuxRun)", args))
		}
	}

	// A fixture gig for CHILD processes: the restore e2e tests build and run
	// the real binary with a bare PATH, and the verbs they exercise load facts.
	fixtureGigDir, err = os.MkdirTemp("", "rk-test-gig-")
	if err != nil {
		panic(err)
	}
	testutil.WriteGigMain(fixtureGigDir, testutil.GigStub{})

	code := m.Run()
	_ = os.RemoveAll(fixtureGigDir)
	if sharedBinDir != "" {
		_ = os.RemoveAll(sharedBinDir)
	}
	if sharedBinTmuxSeed {
		_ = os.Remove(sharedBinTmuxPath)
	}
	sweepDeadTestSockets()
	os.Exit(code)
}

// withFixtureGigPath replaces env's PATH with the fixture gig directory ahead
// of the caller's PATH, so a child binary can load agent-CLI facts on a host
// without gig.
func withFixtureGigPath(env []string) []string {
	path := os.Getenv("PATH")
	if fixtureGigDir != "" {
		path = fixtureGigDir + string(os.PathListSeparator) + path
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PATH="+path)
}

// fixtureSkillDirs answers `gig skills dirs [<cli>]` from the committed v0.5.3
// fixture, using the shared decode that expands each definition's directory
// templates against the test's HOME at call time.
func fixtureSkillDirs(_ context.Context, cli string) ([]gigfacts.SkillDirs, error) {
	clis, err := gigfactstest.FactCLIsFixture()
	if err != nil {
		return nil, err
	}
	rows := []gigfacts.SkillDirs{}
	for _, c := range clis {
		if cli != "" && c.Name != cli {
			continue
		}
		if cli == "" && !c.Installed {
			continue
		}
		rows = append(rows, gigfacts.SkillDirs{CLI: c.Name, Dirs: c.Dirs, Project: c.Project})
	}
	if cli != "" && len(rows) == 0 {
		return nil, fmt.Errorf("unknown CLI %q", cli)
	}
	return rows, nil
}

// testSocketPrefix is the single umbrella prefix every test socket carries.
const testSocketPrefix = "rk-test-"

// testSocketE2EPrefix anchors the Playwright e2e socket family, which owns its
// own teardown chain (scripts/test-e2e.sh's EXIT trap, global-teardown.ts,
// `rk mux reap`). A secondary's embedded pid is the Playwright WORKER pid, and
// a worker respawn (retries: 1) leaves a still-in-use server owned by a dead
// pid, so the PID rule alone would reap it mid-run.
const testSocketE2EPrefix = "rk-test-e2e-"

// parseTestSocketPID extracts the embedded PID from a unified test socket name
// of the form rk-test-<role>-<pid>-<ns>, where <role> MAY contain hyphens. The
// PID is the SECOND-TO-LAST hyphen field. Returns ok=false for a missing
// prefix, too few fields, or a non-numeric PID field.
func parseTestSocketPID(name string) (int, bool) {
	if !strings.HasPrefix(name, testSocketPrefix) {
		return 0, false
	}
	fields := strings.Split(name, "-")
	if len(fields) < 5 {
		return 0, false
	}
	pid, err := strconv.Atoi(fields[len(fields)-2])
	if err != nil {
		return 0, false
	}
	return pid, true
}

// testPIDAlive is biased toward "alive" on any non-ESRCH ambiguity (EPERM, etc.)
// so the post-sweep leaks rather than reaps a socket whose owner may still be
// running. A non-positive pid is treated as dead: a real socket embeds
// os.Getpid() (>= 1), and syscall.Kill(0, 0) / negative pids target a process
// group (not a single process) and would otherwise be misread as a live owner.
func testPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return !errors.Is(err, syscall.ESRCH)
}

// sweepDeadTestSockets enumerates /tmp/tmux-<uid>/ and reaps (kill-server + file removal) every
// rk-test-* socket this run should reap at TestMain exit: sockets embedding OUR
// OWN pid (os.Getpid() — we are exiting, so they are residue, even though our
// pid is still "alive" during the post-sweep) and sockets embedding a DEAD pid.
// A socket owned by a DIFFERENT live process (a concurrent `go test ./...`
// package) is spared, as is the whole rk-test-e2e- family
// (testSocketE2EPrefix). PID-scoped, never a blanket rk-test-* wipe.
// Best-effort: enumeration, kill, or removal failures ignored.
func sweepDeadTestSockets() {
	self := os.Getpid()
	socketDir := "/tmp/tmux-" + strconv.Itoa(os.Getuid())
	entries, err := os.ReadDir(socketDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		// Checked BEFORE the PID parse: an e2e secondary's embedded pid can be a
		// dead respawned worker while its server is still in use.
		if strings.HasPrefix(name, testSocketE2EPrefix) {
			continue
		}
		pid, ok := parseTestSocketPID(name)
		if !ok {
			continue
		}
		// Spare only OTHER live processes' sockets; reap our own (we are exiting).
		if pid != self && testPIDAlive(pid) {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = exec.CommandContext(ctx, "tmux", "-L", name, "kill-server").Run()
		cancel()
		// tmux does not unlink a killed (or already-dead) server's socket, so
		// remove the file too — leaked files accumulate in /tmp/tmux-<uid>/ and
		// /api/servers probes every one of them per request.
		_ = os.Remove(filepath.Join(socketDir, name))
	}
}
