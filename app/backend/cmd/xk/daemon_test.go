package main

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"hexokit/internal/daemon"
	"hexokit/internal/ports"

	"github.com/spf13/cobra"
)

// withPortOwnerStub swaps findPortOwnerFn to the given stub for the test's
// duration. Tests use this to drive --force paths without spawning lsof/ss.
func withPortOwnerStub(t *testing.T, stub func(ctx context.Context, host string, port int) (*ports.PortOwner, error)) {
	t.Helper()
	orig := findPortOwnerFn
	findPortOwnerFn = stub
	t.Cleanup(func() { findPortOwnerFn = orig })
}

// withOwnerIsDaemon swaps ownerIsDaemonFn to a stub returning the given verdict.
func withOwnerIsDaemon(t *testing.T, isDaemon bool) {
	t.Helper()
	orig := ownerIsDaemonFn
	ownerIsDaemonFn = func(*ports.PortOwner) bool { return isDaemon }
	t.Cleanup(func() { ownerIsDaemonFn = orig })
}

// pinFreePort sets RK_HOST/RK_PORT to a known-free port for the duration of
// the test. Mirrors the pattern used in daemon_test.go.
func pinFreePort(t *testing.T) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatalf("listener Close: %v", err)
	}
	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", fmt.Sprintf("%d", port))
	return "127.0.0.1", port
}

// findChildCmd returns the immediate child cobra command of parent with the
// given name, or nil when no match is found.
func findChildCmd(parent *cobra.Command, name string) *cobra.Command {
	for _, c := range parent.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return nil
}

func TestDaemonCmdRegistered(t *testing.T) {
	dCmd := findChildCmd(rootCmd, "daemon")
	if dCmd == nil {
		t.Fatal("rootCmd has no 'daemon' subcommand")
	}
	for _, want := range []string{"start", "stop", "restart", "status"} {
		if findChildCmd(dCmd, want) == nil {
			t.Errorf("daemon subcommand %q not registered", want)
		}
	}
}

func TestDaemonStatus_RejectsForceFlag(t *testing.T) {
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs([]string{"daemon", "status", "--force"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("rk daemon status --force returned nil; expected unknown-flag error")
	}
	if !strings.Contains(err.Error(), "unknown flag") {
		t.Errorf("error = %q, want it to contain 'unknown flag'", err)
	}
}

func TestDaemonStatusJSON_ShapeIsValid(t *testing.T) {
	if daemon.IsRunning() {
		t.Skip("skipping — production daemon is running")
	}
	pinFreePort(t)
	withPortOwnerStub(t, func(ctx context.Context, host string, port int) (*ports.PortOwner, error) {
		return nil, nil
	})

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs([]string{"daemon", "status", "--json"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rk daemon status --json failed: %v, want exit 0", err)
	}

	var got statusReport
	unwrapEnvelopeResult(t, buf.String(), &got)
	if got.Daemon.Running {
		t.Errorf("expected daemon.running=false (no production daemon), got true")
	}
	if got.Port.State != portStateFree {
		t.Errorf("expected port.state=%q, got %q", portStateFree, got.Port.State)
	}
	if got.Port.Port == 0 {
		t.Error("expected port.port to be populated")
	}
}

func TestDaemonStart_ForceRefusesSelfKill(t *testing.T) {
	if daemon.IsRunning() {
		t.Skip("skipping — production daemon is running")
	}

	// Bind to a port we control so daemon.Start()'s port-probe refuses with
	// the substring isPortInUseErr looks for. Keep the listener open across
	// the test so the probe stays true.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", fmt.Sprintf("%d", port))

	// Stub the owner lookup to report a holder and the self-recognition
	// predicate to identify it as the daemon itself.
	const fakePID = 42424
	withPortOwnerStub(t, func(ctx context.Context, host string, port int) (*ports.PortOwner, error) {
		return &ports.PortOwner{PID: fakePID, Command: "rk", Source: "test"}, nil
	})
	withOwnerIsDaemon(t, true)

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs([]string{"daemon", "start", "--force"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })

	err = rootCmd.Execute()
	if err == nil {
		t.Fatal("expected --force-kill-self refusal, got nil")
	}
	if !strings.Contains(err.Error(), "refusing to --force-kill self") {
		t.Errorf("error = %q; want it to contain 'refusing to --force-kill self'", err)
	}
}
