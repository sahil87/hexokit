package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/apphome"
	"hexokit/internal/daemon"
	"hexokit/internal/filelock"
	"hexokit/internal/gigfacts"
	"hexokit/internal/gigfacts/gigfactstest"
	"hexokit/internal/hosts"
	"hexokit/internal/inject"
	"hexokit/internal/promptscan"
	"hexokit/internal/riff"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

const conductorTestServer = "rk-test-conductor"

func stubConductor(t *testing.T) (dir string, exit *int) {
	t.Helper()
	stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{}, false, "loom2", "")
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	if err := os.Mkdir(tmux.SocketDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RK_HOST", "127.0.0.1")
	t.Setenv("RK_PORT", "6123")
	oldServer, oldDaemon := conductorHomeServer, conductorDaemonSessionFn
	oldFind, oldLaunch := conductorFindFn, conductorLaunchFn
	oldPreset, oldAgent := conductorResolvePresetFn, operatorResolveAgentFn
	oldDeliver, oldExit := conductorDeliverFn, exitFn
	t.Cleanup(func() {
		conductorHomeServer, conductorDaemonSessionFn = oldServer, oldDaemon
		conductorFindFn, conductorLaunchFn = oldFind, oldLaunch
		conductorResolvePresetFn, operatorResolveAgentFn = oldPreset, oldAgent
		conductorDeliverFn, exitFn = oldDeliver, oldExit
	})

	conductorHomeServer = conductorTestServer
	conductorDaemonSessionFn = func(context.Context, string) (string, error) { return daemon.SessionName, nil }
	conductorFindFn = func(context.Context, string) (string, string, error) {
		t.Error("unexpected window lookup")
		return "", "", errors.New("unexpected find")
	}
	conductorLaunchFn = func(context.Context, string, string, string, string) (tmux.WindowBirth, error) {
		t.Error("unexpected window launch")
		return tmux.WindowBirth{}, errors.New("unexpected launch")
	}
	conductorResolvePresetFn = func(context.Context, string, string, string, string) string { return "" }
	operatorResolveAgentFn = func(context.Context, string, string, string, string) (riff.ResolvedAgent, error) {
		return riff.ResolvedAgent{Launcher: "test-agent"}, nil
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
	if err := json.Unmarshal(stdout, &receipt); err != nil || !receipt.OK || len(receipt.Result) != 5 {
		t.Fatalf("receipt = %s, err %v, want one success document with five result keys", stdout, err)
	}
	wantURL := fmt.Sprintf("http://127.0.0.1:6123/%s/5", conductorTestServer)
	for key, want := range map[string]any{
		"server":  conductorTestServer,
		"window":  "@5",
		"pane":    "%7",
		"created": created,
		"url":     wantURL,
	} {
		if got := receipt.Result[key]; got != want {
			t.Errorf("receipt %s = %v, want %v", key, got, want)
		}
	}
}

func TestConductorDaemonDown(t *testing.T) {
	dir, exit := stubConductor(t)
	conductorDaemonSessionFn = func(context.Context, string) (string, error) { return "", nil }
	cmd, stdout, stderr := conductorTestCommand(t.Context(), true)
	if err := runConductorWithExitCode(cmd, nil); err == nil || *exit != 1 {
		t.Fatalf("error = %v, exit = %d, want exit 1", err, *exit)
	}
	if !strings.Contains(stderr.String(), "daemon is not running") || !strings.Contains(stderr.String(), "xk daemon start") {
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

	// Canonical URL from daemon health appears on both --json and human output.
	stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{
		Status:       "ok",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")
	for _, jsonOutput := range []bool{true, false} {
		cmd, stdout, stderr := conductorTestCommand(t.Context(), jsonOutput)
		if err := runConductorWithExitCode(cmd, nil); err != nil || *exit != 0 || stderr.Len() != 0 {
			t.Fatalf("canonical error = %v, exit = %d, stderr = %q", err, *exit, stderr)
		}
		if jsonOutput {
			if !strings.Contains(stdout.String(), `"url": "https://hk-loom2.tail1234.ts.net/rk-test-conductor/5"`) {
				t.Errorf("canonical json stdout = %q", stdout.String())
			}
		} else if want := "Conductor already running: window @5, pane %7 on rk-test-conductor.\nOpen it: https://hk-loom2.tail1234.ts.net/rk-test-conductor/5\n"; stdout.String() != want {
			t.Errorf("canonical human stdout = %q, want %q", stdout, want)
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

// TestConductorKickoffLoadsScreenFacts: the kickoff's unattended send can
// only identify the agent's input once gig's screen facts are applied, so the
// command loads them itself rather than relying on an earlier install.
func TestConductorKickoffLoadsScreenFacts(t *testing.T) {
	dir, exit := stubConductor(t)
	promptscan.ClearComposerGlyphs()
	t.Cleanup(func() {
		facts, err := gigfacts.Parse(gigfactstest.ClisFullT(t))
		if err != nil {
			t.Fatal(err)
		}
		applyGigFacts(facts)
	})
	cmd, stdout, _ := conductorTestCommand(t.Context(), true)
	calls := stubConductorCreate(t, dir, stdout, nil)
	deliver := conductorDeliverFn
	conductorDeliverFn = func(ctx context.Context, e *inject.Engine, tm inject.Tmux, server, pane, prompt string, opts inject.ReadyOpts) (inject.Readiness, error) {
		if !promptscan.ScanComposerAtCursor("❯ \n", 0, 0).Found {
			t.Error("kickoff delivered without gig's composer facts applied")
		}
		return deliver(ctx, e, tm, server, pane, prompt, opts)
	}
	if err := runConductorWithExitCode(cmd, nil); err != nil || *exit != 0 {
		t.Fatalf("error = %v, exit = %d, want success", err, *exit)
	}
	if *calls != 1 {
		t.Errorf("kickoff calls = %d, want 1", *calls)
	}
}

// TestConductorStopsWithoutGig: with no gig there are no screen facts, so the
// command stops with the install hint before probing or launching anything.
func TestConductorStopsWithoutGig(t *testing.T) {
	dir, _ := stubConductor(t)
	stubNoGig(t)
	conductorDaemonSessionFn = func(context.Context, string) (string, error) {
		t.Error("daemon probed without gig")
		return daemon.SessionName, nil
	}
	cmd, _, _ := conductorTestCommand(t.Context(), false)
	err := runConductor(cmd)
	if err == nil || !strings.Contains(err.Error(), "gig is required for xk conductor") {
		t.Fatalf("error = %v, want the install hint", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("working directory touched without gig: stat error = %v", err)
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
	operatorResolveAgentFn = func(_ context.Context, root string, role, fallback, preset string) (riff.ResolvedAgent, error) {
		if root != "" || role != riff.RoleOrchestrator || fallback != riff.DefaultRole || preset != "demo-preset" {
			t.Errorf("agent lookup got (%q, %q, %q, %q)", root, role, fallback, preset)
		}
		return riff.ResolvedAgent{Launcher: "test-agent"}, nil
	}
	conductorLaunchFn = func(_ context.Context, server, cwd, shell, daemonSession string) (tmux.WindowBirth, error) {
		if server != conductorTestServer || cwd != dir || shell != riff.SkillPaneCommand("test-agent", riff.StartPromptNone, "") || daemonSession != daemon.SessionName {
			t.Errorf("launch got (%q, %q, %q, %q)", server, cwd, shell, daemonSession)
		}
		if info, err := os.Stat(cwd); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Errorf("working directory stat = %v, err = %v, want a 0700 directory", info, err)
		}
		return tmux.WindowBirth{Session: tmux.ConductorSessionName, WindowID: "@5", PaneID: "%7"}, nil
	}
	calls := new(int)
	conductorDeliverFn = func(ctx context.Context, _ *inject.Engine, _ inject.Tmux, server, pane, prompt string, opts inject.ReadyOpts) (inject.Readiness, error) {
		*calls++
		const wantPrompt = "Run `xk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop."
		if server != conductorTestServer || pane != "%7" || prompt != wantPrompt {
			t.Errorf("kickoff got (%q, %q, %q)", server, pane, prompt)
		}
		if opts.Deadline != operatorServerDeliverDeadline || !opts.WaitThroughWalls || opts.IsGone == nil || !opts.IsGone(errors.New("can't find pane")) {
			t.Errorf("unexpected readiness options: %+v", opts)
		}
		readConductorReceipt(t, stdout.Bytes(), true)
		lock, err := os.Open(tmux.SocketDir())
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		lockCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if err := filelock.Exclusive(lockCtx, lock); err != nil {
			t.Errorf("tmux socket directory is still locked during kickoff: %v", err)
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
	requireConductorTmuxError(t, exit, "tmux failed")
}

func requireConductorTmuxError(t *testing.T, exit *int, diagnostic string) {
	t.Helper()
	cmd, stdout, stderr := conductorTestCommand(t.Context(), true)
	if err := runConductorWithExitCode(cmd, nil); err == nil || *exit != 3 {
		t.Fatalf("error = %v, exit = %d, want exit 3", err, *exit)
	}
	var reply envelopeFail
	if err := json.Unmarshal(stdout.Bytes(), &reply); err != nil || reply.OK || reply.Error == nil || reply.Error.Code != envelopeCodeOperational {
		t.Fatalf("stdout = %q, err = %v, want an operational error envelope", stdout, err)
	}
	if !strings.Contains(reply.Error.Message, diagnostic) || !strings.Contains(stderr.String(), diagnostic) {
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
	conductorDaemonSessionFn = func(context.Context, string) (string, error) {
		crossedGate <- struct{}{}
		return daemon.SessionName, nil
	}
	conductorFindFn = func(context.Context, string) (string, string, error) {
		if exists.Load() {
			return "@5", "%7", nil
		}
		return "", "", nil
	}
	conductorLaunchFn = func(context.Context, string, string, string, string) (tmux.WindowBirth, error) {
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

func TestConductorDaemonProbeFailure(t *testing.T) {
	for _, tc := range []struct {
		name, diagnostic string
	}{
		{"protocol mismatch", "tmux client: protocol version mismatch"},
		{"missing delegate", "tmux: line 2: /missing/bin/tmux: No such file or directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, exit := stubConductor(t)
			bin := t.TempDir()
			script := "#!/bin/sh\nprintf '%s\\n' \"$RK_TEST_TMUX_DIAGNOSTIC\" >&2\nexit 1\n"
			if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("RK_TEST_TMUX_DIAGNOSTIC", tc.diagnostic)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			conductorDaemonSessionFn = daemon.ProbeRunningSession
			requireConductorTmuxError(t, exit, tc.diagnostic)
		})
	}
}

func TestConductorRejectsLaunchWhenRoleLandsOnAnotherWindow(t *testing.T) {
	_, exit := stubConductor(t)
	server := startConductorTestDaemon(t)
	conductorHomeServer, conductorDaemonSessionFn = server, daemon.ProbeRunningSession
	conductorFindFn, conductorLaunchFn = tmux.FindConductorWindow, tmux.LaunchConductorWindow
	operatorResolveAgentFn = func(context.Context, string, string, string, string) (riff.ResolvedAgent, error) {
		return riff.ResolvedAgent{Launcher: "sleep 30"}, nil
	}
	hook := "new-window -t =_rk-conductor: -n notes 'sleep 30'"
	if err := conductorTestTmux(t.Context(), server, "set-hook", "-g", "after-new-session", hook); err != nil {
		t.Fatal(err)
	}
	requireConductorTmuxError(t, exit, "conductor role missing from window")
	if window, _, err := tmux.FindConductorWindow(t.Context(), server); err != nil || window != "" {
		t.Fatalf("failed launch left a Conductor window %q: %v", window, err)
	}
}

func TestConductorDaemonStopsDuringLaunch(t *testing.T) {
	for _, target := range []string{"kill-server", "kill-session"} {
		t.Run(target, func(t *testing.T) {
			_, exit := stubConductor(t)
			server := startConductorTestDaemon(t)
			conductorHomeServer, conductorDaemonSessionFn = server, daemon.ProbeRunningSession
			conductorFindFn, conductorLaunchFn = tmux.FindConductorWindow, tmux.LaunchConductorWindow
			if err := conductorTestTmux(t.Context(), server, "new-session", "-d", "-s", "work"); err != nil {
				t.Fatal(err)
			}
			conductorResolvePresetFn = func(ctx context.Context, _, server, _, _ string) string {
				args := []string{target}
				if target == "kill-session" {
					args = append(args, "-t", "="+daemon.SessionName)
				}
				if err := conductorTestTmux(ctx, server, args...); err != nil {
					t.Fatal(err)
				}
				return ""
			}
			if target == "kill-server" {
				requireConductorTmuxError(t, exit, tmux.SocketDir())
				if err := tmux.ServerAlive(t.Context(), server); !tmux.IsServerGone(err) {
					t.Fatalf("tmux server unexpectedly present: %v", err)
				}
			} else {
				requireConductorTmuxError(t, exit, "can't find session")
				if window, _, err := tmux.FindConductorWindow(t.Context(), server); err != nil || window != "" {
					t.Fatalf("conductor unexpectedly present: window %q, error %v", window, err)
				}
			}
		})
	}
}

func startConductorTestDaemon(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux unavailable")
	}
	root, err := os.MkdirTemp("", "rk-conductor-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	t.Setenv("TMUX_TMPDIR", root)
	server := fmt.Sprintf("rk-test-conductor-%d-%d", os.Getpid(), time.Now().UnixNano())
	if err := conductorTestTmux(t.Context(), server, "new-session", "-d", "-s", daemon.SessionName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conductorTestTmux(context.Background(), server, "kill-server") })
	return server
}

func conductorTestTmux(ctx context.Context, server string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
	defer cancel()
	return tmux.Run(ctx, append([]string{"-L", server, "-f", "/dev/null"}, args...), tmux.RunOpts{})
}

const conductorProcessTestServer = "RK_CONDUCTOR_PROCESS_TEST_SERVER"

func TestConductorDistinctStateHomes(t *testing.T) {
	if server := os.Getenv(conductorProcessTestServer); tmux.IsTestServerName(server) && os.Getenv("TMUX_TMPDIR") != "" {
		runConductorProcessTest(server)
		return
	}
	server := startConductorTestDaemon(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var receipts [2]conductorReceipt
	var outputs [2]bytes.Buffer
	var commands [2]*exec.Cmd
	for i := range commands {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestConductorDistinctStateHomes$")
		cmd.Env = append(os.Environ(), "XDG_STATE_HOME="+t.TempDir(), conductorProcessTestServer+"="+server)
		cmd.Stdout, cmd.Stderr = &outputs[i], &outputs[i]
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		commands[i] = cmd
	}
	for i, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("launcher %d: %v\n%s", i, err, &outputs[i])
		}
		var envelope struct {
			OK     bool             `json:"ok"`
			Result conductorReceipt `json:"result"`
		}
		if err := json.Unmarshal(outputs[i].Bytes(), &envelope); err != nil || !envelope.OK {
			t.Fatalf("launcher %d: %q, error %v", i, &outputs[i], err)
		}
		receipts[i] = envelope.Result
	}
	first, second := receipts[0], receipts[1]
	if first.Server != server || second.Server != server || first.Window == "" || first.Pane == "" ||
		first.Window != second.Window || first.Pane != second.Pane || first.Created == second.Created {
		t.Fatalf("receipts = %+v, want matching identities and exactly one creation", receipts)
	}
	windows, err := tmux.ListWindows(t.Context(), tmux.ConductorSessionName, server)
	if err != nil || len(windows) != 1 || windows[0].WindowID != first.Window {
		t.Fatalf("conductor windows = %+v, error %v", windows, err)
	}
}

func runConductorProcessTest(server string) {
	conductorHomeServer = server
	conductorResolvePresetFn = func(context.Context, string, string, string, string) string {
		// Hold the find-to-launch interval open for the other process.
		time.Sleep(300 * time.Millisecond)
		return ""
	}
	conductorResolveAgentFn = func(context.Context, string, string) (riff.ResolvedAgent, error) {
		return riff.ResolvedAgent{Launcher: "sleep 30"}, nil
	}
	conductorDeliverFn = func(context.Context, *inject.Engine, inject.Tmux, string, string, string, inject.ReadyOpts) (inject.Readiness, error) {
		return inject.Readiness(0), nil
	}
	cmd, _, _ := conductorTestCommand(context.Background(), true)
	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	if err := runConductorWithExitCode(cmd, nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
