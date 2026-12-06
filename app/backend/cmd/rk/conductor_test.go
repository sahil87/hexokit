package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rk/internal/apphome"
	"rk/internal/filelock"
	"rk/internal/inject"
	"rk/internal/riff"
	"rk/internal/tmux"

	"github.com/spf13/cobra"
)

const conductorTestServer = "rk-test-conductor"

func stubConductor(t *testing.T) (dir string, exit *int) {
	t.Helper()
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", "6123")
	oldServer, oldDaemon := conductorHomeServer, conductorDaemonRunningFn
	oldFind, oldLaunch := conductorFindFn, conductorLaunchFn
	oldPreset, oldAgent := conductorResolvePresetFn, operatorResolveAgentFn
	oldDeliver, oldExit := conductorDeliverFn, exitFn
	t.Cleanup(func() {
		conductorHomeServer, conductorDaemonRunningFn = oldServer, oldDaemon
		conductorFindFn, conductorLaunchFn = oldFind, oldLaunch
		conductorResolvePresetFn, operatorResolveAgentFn = oldPreset, oldAgent
		conductorDeliverFn, exitFn = oldDeliver, oldExit
	})

	conductorHomeServer = conductorTestServer
	conductorDaemonRunningFn = func() bool { return true }
	conductorFindFn = func(context.Context, string) (string, string, error) {
		t.Error("unexpected window lookup")
		return "", "", errors.New("unexpected find")
	}
	conductorLaunchFn = func(context.Context, string, string, string) (tmux.WindowBirth, error) {
		t.Error("unexpected window launch")
		return tmux.WindowBirth{}, errors.New("unexpected launch")
	}
	conductorResolvePresetFn = func(context.Context, string, string, string, string) string { return "" }
	operatorResolveAgentFn = func(context.Context, string, string, string, string) riff.ResolvedAgent {
		return riff.ResolvedAgent{Launcher: "test-agent"}
	}
	conductorDeliverFn = func(context.Context, *inject.Engine, inject.Tmux, string, string, string, inject.ReadyOpts) (inject.Readiness, error) {
		t.Error("unexpected kickoff delivery")
		return inject.Readiness(0), nil
	}
	exit = new(int)
	exitFn = func(code int) { *exit = code }
	return filepath.Join(stateHome, apphome.Name, "conductor"), exit
}

func conductorTestCommand(ctx context.Context, jsonOutput bool) (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	cmd := &cobra.Command{}
	stdout, stderr := new(bytes.Buffer), new(bytes.Buffer)
	cmd.SetContext(ctx)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.Flags().Bool("json", jsonOutput, "")
	return cmd, stdout, stderr
}

func readConductorReceipt(t *testing.T, stdout []byte, created bool) {
	t.Helper()
	var receipt struct {
		OK     bool           `json:"ok"`
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(stdout, &receipt); err != nil || !receipt.OK || len(receipt.Result) != 4 {
		t.Fatalf("receipt = %s, err %v, want one success document with four result keys", stdout, err)
	}
	for key, want := range map[string]any{"server": conductorTestServer, "window": "@5", "pane": "%7", "created": created} {
		if got := receipt.Result[key]; got != want {
			t.Errorf("receipt %s = %v, want %v", key, got, want)
		}
	}
}

func TestConductorDaemonDown(t *testing.T) {
	dir, exit := stubConductor(t)
	conductorDaemonRunningFn = func() bool { return false }
	cmd, stdout, stderr := conductorTestCommand(t.Context(), true)
	if err := runConductorWithExitCode(cmd, nil); err == nil || *exit != 1 {
		t.Fatalf("error = %v, exit = %d, want exit 1", err, *exit)
	}
	if !strings.Contains(stderr.String(), "daemon is not running") || !strings.Contains(stderr.String(), "rk daemon start") {
		t.Errorf("stderr = %q, want the daemon failure and start command", stderr)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("working directory touched before daemon gate: stat error = %v", err)
	}
	if !strings.Contains(stdout.String(), `"ok": false`) {
		t.Errorf("stdout = %q, want an error envelope", stdout)
	}
}

func TestConductorHit(t *testing.T) {
	_, exit := stubConductor(t)
	conductorFindFn = func(_ context.Context, server string) (string, string, error) {
		if server != conductorTestServer {
			t.Errorf("find server = %q, want %q", server, conductorTestServer)
		}
		return "@5", "%7", nil
	}
	for _, jsonOutput := range []bool{true, false} {
		cmd, stdout, stderr := conductorTestCommand(t.Context(), jsonOutput)
		if err := runConductorWithExitCode(cmd, nil); err != nil || *exit != 0 || stderr.Len() != 0 {
			t.Fatalf("error = %v, exit = %d, stderr = %q", err, *exit, stderr)
		}
		if jsonOutput {
			readConductorReceipt(t, stdout.Bytes(), false)
		} else if want := "Conductor already running: window @5, pane %7 on rk-test-conductor.\nOpen it: http://127.0.0.1:6123/rk-test-conductor/5\n"; stdout.String() != want {
			t.Errorf("stdout = %q, want %q", stdout, want)
		}
	}
}

func TestConductorCreate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		deliveryErr error
	}{
		{"delivered", nil},
		{"timeout", inject.ErrNotReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, exit := stubConductor(t)
			cmd, stdout, stderr := conductorTestCommand(t.Context(), true)
			calls := stubConductorCreate(t, dir, stdout, tc.deliveryErr)
			if err := runConductorWithExitCode(cmd, nil); err != nil || *exit != 0 {
				t.Fatalf("error = %v, exit = %d, want success", err, *exit)
			}
			readConductorReceipt(t, stdout.Bytes(), true)
			if *calls != 1 {
				t.Errorf("kickoff calls = %d, want 1", *calls)
			}
			if tc.deliveryErr == nil {
				if stderr.Len() != 0 {
					t.Errorf("unexpected stderr: %q", stderr)
				}
				return
			}
			line := fmt.Sprintf("kickoff: undelivered reason=timeout prompt=%q dir=%q\n", conductorKickoff, dir)
			if !strings.Contains(stderr.String(), conductorKickoff) || !strings.HasSuffix(stderr.String(), line) {
				t.Errorf("stderr = %q, want the paste note followed by %q", stderr, line)
			}
		})
	}
}

func stubConductorCreate(t *testing.T, dir string, stdout *bytes.Buffer, deliveryErr error) *int {
	t.Helper()
	conductorFindFn = func(context.Context, string) (string, string, error) { return "", "", nil }
	conductorResolvePresetFn = func(_ context.Context, explicit, server, session, callerTMUX string) string {
		if explicit != "" || server != conductorTestServer || session != tmux.ConductorSessionName || callerTMUX != "" {
			t.Errorf("preset lookup got (%q, %q, %q, %q)", explicit, server, session, callerTMUX)
		}
		return "demo-preset"
	}
	operatorResolveAgentFn = func(_ context.Context, root string, role, fallback, preset string) riff.ResolvedAgent {
		if root != "" || role != riff.RoleOrchestrator || fallback != riff.DefaultRole || preset != "demo-preset" {
			t.Errorf("agent lookup got (%q, %q, %q, %q)", root, role, fallback, preset)
		}
		return riff.ResolvedAgent{Launcher: "test-agent"}
	}
	conductorLaunchFn = func(_ context.Context, server, cwd, shell string) (tmux.WindowBirth, error) {
		if server != conductorTestServer || cwd != dir || shell != riff.SkillPaneCommand("test-agent", "") {
			t.Errorf("launch got (%q, %q, %q)", server, cwd, shell)
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Errorf("working directory stat = %v, err = %v, want a 0700 directory", info, err)
		}
		return tmux.WindowBirth{Session: tmux.ConductorSessionName, WindowID: "@5", PaneID: "%7"}, nil
	}
	calls := new(int)
	conductorDeliverFn = func(ctx context.Context, _ *inject.Engine, _ inject.Tmux, server, pane, prompt string, opts inject.ReadyOpts) (inject.Readiness, error) {
		*calls++
		const wantPrompt = "Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop."
		if server != conductorTestServer || pane != "%7" || prompt != wantPrompt {
			t.Errorf("kickoff got (%q, %q, %q)", server, pane, prompt)
		}
		if opts.Deadline != operatorServerDeliverDeadline || !opts.WaitThroughWalls || opts.IsGone == nil || !opts.IsGone(errors.New("can't find pane")) {
			t.Errorf("unexpected readiness options: %+v", opts)
		}
		readConductorReceipt(t, stdout.Bytes(), true)
		lock, err := os.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		lockCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if err := filelock.Exclusive(lockCtx, lock); err != nil {
			t.Errorf("working directory is still locked during kickoff: %v", err)
		}
		return inject.Readiness(0), deliveryErr
	}
	return calls
}

func TestConductorTmuxFailure(t *testing.T) {
	_, exit := stubConductor(t)
	conductorFindFn = func(context.Context, string) (string, string, error) {
		return "", "", errors.New("tmux failed")
	}
	cmd, stdout, stderr := conductorTestCommand(t.Context(), true)
	if err := runConductorWithExitCode(cmd, nil); err == nil || *exit != 3 {
		t.Fatalf("error = %v, exit = %d, want exit 3", err, *exit)
	}
	var reply envelopeFail
	if err := json.Unmarshal(stdout.Bytes(), &reply); err != nil || reply.OK || reply.Error == nil || reply.Error.Code != envelopeCodeOperational {
		t.Fatalf("stdout = %q, err = %v, want an operational error envelope", stdout, err)
	}
	if !strings.Contains(reply.Error.Message, "tmux failed") || !strings.Contains(stderr.String(), "tmux failed") {
		t.Errorf("expected the tmux diagnostic in the envelope and stderr, got %q and %q", stdout, stderr)
	}
}

func TestConductorConcurrent(t *testing.T) {
	_, _ = stubConductor(t)
	var launches atomic.Int32
	var exists atomic.Bool
	started := make(chan struct{}, 2)
	crossedGate := make(chan struct{}, 2)
	release := make(chan struct{})
	conductorDaemonRunningFn = func() bool {
		crossedGate <- struct{}{}
		return true
	}
	conductorFindFn = func(context.Context, string) (string, string, error) {
		if exists.Load() {
			return "@5", "%7", nil
		}
		return "", "", nil
	}
	conductorLaunchFn = func(context.Context, string, string, string) (tmux.WindowBirth, error) {
		launches.Add(1)
		started <- struct{}{}
		<-release
		exists.Store(true)
		return tmux.WindowBirth{WindowID: "@5", PaneID: "%7"}, nil
	}
	conductorDeliverFn = func(context.Context, *inject.Engine, inject.Tmux, string, string, string, inject.ReadyOpts) (inject.Readiness, error) {
		return inject.Readiness(0), nil
	}

	type outcome struct {
		output []byte
		err    error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			cmd, stdout, _ := conductorTestCommand(t.Context(), true)
			err := runConductor(cmd)
			results <- outcome{output: stdout.Bytes(), err: err}
		}()
	}
	<-crossedGate
	<-crossedGate
	<-started
	select {
	case <-started:
		t.Error("a second launch entered while the first still held the lock")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)

	created := 0
	for range 2 {
		result := <-results
		if result.err != nil {
			t.Error(result.err)
			continue
		}
		isCreate := bytes.Contains(result.output, []byte(`"created": true`))
		readConductorReceipt(t, result.output, isCreate)
		if isCreate {
			created++
		}
	}
	if got := launches.Load(); got != 1 || created != 1 {
		t.Errorf("launches = %d, created receipts = %d, want one of each", got, created)
	}
}
