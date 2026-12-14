package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"hexokit/internal/daemon"
)

type restartCLISeams struct {
	calls []string
	opts  daemon.RestartOptions
}

func stubRestartCLISeams(t *testing.T) *restartCLISeams {
	t.Helper()
	s := &restartCLISeams{}

	origRestart := daemonRestartFn
	t.Cleanup(func() { daemonRestartFn = origRestart })

	daemonRestartFn = func(opts daemon.RestartOptions) error {
		s.calls = append(s.calls, "restart")
		s.opts = opts
		return nil
	}
	return s
}

func execDaemonRestart(t *testing.T, flags ...string) (string, error) {
	t.Helper()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs(append([]string{"daemon", "restart"}, flags...))
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		_ = daemonRestartCmd.Flags().Set("full", "false")
		_ = daemonRestartCmd.Flags().Set("force", "false")
		_ = daemonRestartCmd.Flags().Set(viaLaunchdFlag, "false")
	})
	err := rootCmd.Execute()
	return buf.String(), err
}

func TestDaemonRestart_FlagsBecomeRestartOptions(t *testing.T) {
	s := stubRestartCLISeams(t)

	if _, err := execDaemonRestart(t, "--full", "--force"); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !s.opts.Full || !s.opts.Force {
		t.Errorf("opts = %+v, want {Full:true, Force:true}", s.opts)
	}
}

func TestDaemonRestart_RestartErrorPropagates(t *testing.T) {
	s := stubRestartCLISeams(t)
	daemonRestartFn = func(opts daemon.RestartOptions) error {
		s.calls = append(s.calls, "restart")
		s.opts = opts
		return os.ErrPermission
	}

	_, err := execDaemonRestart(t, "--full")
	if err == nil {
		t.Fatal("expected the restart error to propagate, got nil")
	}
}

func TestDaemonRestart_ViaLaunchdRoutesOnlyTheStartStep(t *testing.T) {
	s := stubRestartCLISeams(t)
	stubViaLaunchd(t, "darwin", nil)
	var launchdCalls int
	startViaLaunchdFn = func(ctx context.Context) (string, error) {
		launchdCalls++
		return "job log line", nil
	}
	daemonRestartFn = func(opts daemon.RestartOptions) error {
		s.calls = append(s.calls, "restart")
		s.opts = opts
		if opts.Start == nil {
			t.Fatal("RestartOptions.Start is nil under --via-launchd")
		}
		return opts.Start()
	}

	out, err := execDaemonRestart(t, "--full", "--force", "--via-launchd")
	if err != nil {
		t.Fatalf("Execute: %v (output: %s)", err, out)
	}
	if !s.opts.Full || !s.opts.Force {
		t.Errorf("opts = %+v, want --full and --force kept in-process", s.opts)
	}
	if launchdCalls != 1 {
		t.Errorf("launchd start ran %d times, want 1", launchdCalls)
	}
	if !strings.Contains(out, "job log line") || !strings.Contains(out, "HexoKit daemon started") {
		t.Errorf("output = %q, want the relayed job log and the started line", out)
	}
}

func TestDaemonRestart_WithoutViaLaunchdLeavesStartUnset(t *testing.T) {
	s := stubRestartCLISeams(t)

	if _, err := execDaemonRestart(t); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if s.opts.Start != nil {
		t.Error("RestartOptions.Start set without --via-launchd")
	}
}

func TestDaemonRestart_ViaLaunchdOffMacFailsBeforeAnyWork(t *testing.T) {
	s := stubRestartCLISeams(t)
	stubViaLaunchd(t, "linux", nil)

	_, err := execDaemonRestart(t, "--full", "--via-launchd")
	if err == nil || !strings.Contains(err.Error(), "--via-launchd is only available on macOS") {
		t.Fatalf("err = %v, want the macOS-only error", err)
	}
	if len(s.calls) != 0 {
		t.Errorf("calls = %v, want none", s.calls)
	}
}

func TestDaemonRestart_ViaLaunchdStartFailureSurfaces(t *testing.T) {
	stubRestartCLISeams(t)
	stubViaLaunchd(t, "darwin", errors.New("daemon start job exited 1"))
	daemonRestartFn = func(opts daemon.RestartOptions) error { return opts.Start() }

	_, err := execDaemonRestart(t, "--via-launchd")
	if err == nil || !strings.Contains(err.Error(), "exited 1") {
		t.Fatalf("err = %v, want the launchd start failure", err)
	}
}
