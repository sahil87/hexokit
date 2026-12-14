package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"hexokit/internal/daemon"
)

// stubViaLaunchd pins the platform gate and replaces the launchd start and
// the already-running probe, so no test reaches launchctl or tmux. It
// returns the launchd start's call count.
func stubViaLaunchd(t *testing.T, goos string, startErr error) *int {
	t.Helper()
	origGOOS, origStart, origRunning := viaLaunchdGOOS, startViaLaunchdFn, daemonIsRunningFn
	t.Cleanup(func() {
		viaLaunchdGOOS, startViaLaunchdFn, daemonIsRunningFn = origGOOS, origStart, origRunning
	})
	calls := new(int)
	viaLaunchdGOOS = goos
	daemonIsRunningFn = func() bool { return false }
	startViaLaunchdFn = func(ctx context.Context) (string, error) {
		*calls++
		return "HexoKit daemon started (rk-daemon/rk-daemon/serve)", startErr
	}
	return calls
}

func execDaemonStart(t *testing.T, flags ...string) (string, error) {
	t.Helper()
	origStart := daemonStartFn
	t.Cleanup(func() { daemonStartFn = origStart })
	daemonStartFn = func() error {
		t.Error("in-process daemon.Start ran; the launchd path must not call it")
		return nil
	}
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs(append([]string{"daemon", "start"}, flags...))
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		for _, name := range []string{"force", "if-not-running", viaLaunchdFlag} {
			f := daemonStartCmd.Flags().Lookup(name)
			_ = f.Value.Set("false")
			f.Changed = false // flag-group validation reads Changed, not the value
		}
	})
	err := rootCmd.Execute()
	return buf.String(), err
}

func TestDaemonStart_ViaLaunchdRunsTheJobAndRelaysItsLog(t *testing.T) {
	calls := stubViaLaunchd(t, "darwin", nil)

	out, err := execDaemonStart(t, "--via-launchd")
	if err != nil {
		t.Fatalf("Execute: %v (output: %s)", err, out)
	}
	if *calls != 1 {
		t.Errorf("launchd start ran %d times, want 1", *calls)
	}
	if !strings.Contains(out, "HexoKit daemon started (rk-daemon/rk-daemon/serve)") {
		t.Errorf("output = %q, want the job's log relayed", out)
	}
}

func TestDaemonStart_ViaLaunchdOffMacFailsWithoutLaunchd(t *testing.T) {
	calls := stubViaLaunchd(t, "linux", nil)

	_, err := execDaemonStart(t, "--via-launchd")
	if err == nil || !strings.Contains(err.Error(), "--via-launchd is only available on macOS") {
		t.Fatalf("err = %v, want the macOS-only error", err)
	}
	if *calls != 0 {
		t.Errorf("launchd start ran %d times off macOS", *calls)
	}
}

func TestDaemonStart_ViaLaunchdExcludesForce(t *testing.T) {
	calls := stubViaLaunchd(t, "darwin", nil)

	_, err := execDaemonStart(t, "--via-launchd", "--force")
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Fatalf("err = %v, want cobra's mutually-exclusive flag error", err)
	}
	if *calls != 0 {
		t.Errorf("launchd start ran %d times despite the usage error", *calls)
	}
}

func TestDaemonStart_ViaLaunchdAlreadyRunning(t *testing.T) {
	calls := stubViaLaunchd(t, "darwin", nil)
	daemonIsRunningFn = func() bool { return true }

	if _, err := execDaemonStart(t, "--via-launchd"); err == nil || !strings.Contains(err.Error(), daemon.ErrAlreadyRunning.Error()) {
		t.Fatalf("err = %v, want ErrAlreadyRunning", err)
	}
	out, err := execDaemonStart(t, "--via-launchd", "--if-not-running")
	if err != nil {
		t.Fatalf("--if-not-running with a running daemon: %v", err)
	}
	if !strings.Contains(out, "HexoKit daemon already running") {
		t.Errorf("output = %q, want the already-running line", out)
	}
	if *calls != 0 {
		t.Errorf("launchd start ran %d times for a running daemon", *calls)
	}
}

func TestDaemonStart_ViaLaunchdFailureSurfaces(t *testing.T) {
	stubViaLaunchd(t, "darwin", context.DeadlineExceeded)

	if _, err := execDaemonStart(t, "--via-launchd"); err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
		t.Fatalf("err = %v, want the job failure", err)
	}
}
