package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"hexokit/internal/inject"
	"hexokit/internal/riff"

	"github.com/spf13/cobra"
)

// NOTE (tmux safety): these tests never start, attach to, or kill any tmux
// server. Every tmux invocation routes through the
// tutorialRunFn/tutorialRunOutputFn seams, which the tests stub; the $TMUX
// seam (tutorialOriginalTMUXFn) is stubbed likewise because the real
// tmux.OriginalTMUX is fixed at package-init time. The kickoff delivery routes
// through the tutorialDeliverFn seam (the inject composite), stubbed with a
// recorder. The suite must also pass under `env -u TMUX -u TMUX_PANE go test
// ./cmd/xk/` (ambient-env false-green guard) — no test may read the ambient
// tmux env.

// tutorialTestSocket is the fake $TMUX the seam serves so every test runs the
// inside-tmux path deterministically.
const tutorialTestSocket = "/tmp/rk-test.sock,1234,0"

// tutorialTestPane is the pane id the stubbed new-window prints; the delivery
// must target it.
const tutorialTestPane = "%42"

// tutorialCall is one recorded seam invocation: the tmux argv and the child
// env it ran with.
type tutorialCall struct {
	args []string
	env  []string
}

// tutorialStub owns the stubbed seam state for one test: recorded tmux calls,
// the list-windows probe output, the launcher-resolution inputs, and the
// recorded kickoff delivery.
type tutorialStub struct {
	calls      []tutorialCall
	listOutput string
	repoRoot   string
	tier       string

	deliverErr   error
	deliverCalls []tutorialDelivery
}

// tutorialDelivery records one tutorialDeliverFn invocation.
type tutorialDelivery struct {
	server, paneID, text string
}

// stubTutorialSeams installs recording stubs for the tmux + launcher +
// delivery seams and the inside-tmux $TMUX seam.
func stubTutorialSeams(t *testing.T, listOutput string) *tutorialStub {
	t.Helper()
	s := &tutorialStub{listOutput: listOutput}

	origTMUX := tutorialOriginalTMUXFn
	tutorialOriginalTMUXFn = func() string { return tutorialTestSocket }
	origRun, origOut := tutorialRunFn, tutorialRunOutputFn
	origResolve := tutorialResolveAgentFn
	origDeliver := tutorialDeliverFn
	tutorialRunFn = func(_ context.Context, args, env []string) error {
		s.calls = append(s.calls, tutorialCall{args: args, env: env})
		return nil
	}
	tutorialRunOutputFn = func(_ context.Context, args, env []string) ([]byte, error) {
		s.calls = append(s.calls, tutorialCall{args: args, env: env})
		switch args[0] {
		case "list-windows":
			return []byte(s.listOutput), nil
		case "new-window":
			return []byte(tutorialTestPane + "\n"), nil
		}
		return nil, fmt.Errorf("unexpected RunOutput verb %q", args[0])
	}
	tutorialResolveAgentFn = func(_ context.Context, rr, tr string) (riff.ResolvedAgent, error) {
		s.repoRoot = rr
		s.tier = tr
		// fast is claude-backed: the argument opening-prompt form, so the
		// kickoff rides the launch argv unless a test overrides the stub.
		return riff.ResolvedAgent{Launcher: "gig start fast --", SkillPrefix: "/", StartPrompt: riff.StartPromptArgument}, nil
	}
	tutorialDeliverFn = func(_ context.Context, _ *inject.Engine, _ inject.Tmux, server, paneID, text string, _ inject.ReadyOpts) (inject.Readiness, error) {
		s.deliverCalls = append(s.deliverCalls, tutorialDelivery{server: server, paneID: paneID, text: text})
		return inject.ReadyByEcho, s.deliverErr
	}
	t.Cleanup(func() {
		tutorialOriginalTMUXFn = origTMUX
		tutorialRunFn, tutorialRunOutputFn = origRun, origOut
		tutorialResolveAgentFn = origResolve
		tutorialDeliverFn = origDeliver
	})
	return s
}

func tutorialTestCmd() (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	outBuf, errBuf := &bytes.Buffer{}, &bytes.Buffer{}
	cmd := &cobra.Command{}
	cmd.SetOut(outBuf)
	cmd.SetErr(errBuf)
	return cmd, outBuf, errBuf
}

// resetTutorialRole restores the --role flag to its default after a test
// mutates it.
func resetTutorialRole(t *testing.T) {
	t.Helper()
	f := tutorialCmd.Flags().Lookup("role")
	if f == nil {
		return
	}
	orig := f.Value.String()
	t.Cleanup(func() { _ = tutorialCmd.Flags().Set("role", orig) })
}

// Outside tmux the command fails as an operational error (exit 1) with
// dashboard-pointing guidance and runs zero tmux subprocesses.
func TestTutorialOutsideTmuxErrors(t *testing.T) {
	s := stubTutorialSeams(t, "")
	origTMUX := tutorialOriginalTMUXFn
	tutorialOriginalTMUXFn = func() string { return "" }
	t.Cleanup(func() { tutorialOriginalTMUXFn = origTMUX })

	cmd, _, _ := tutorialTestCmd()
	err := runTutorial(cmd)
	if err == nil {
		t.Fatal("runTutorial() = nil, want a precondition error")
	}
	var ece *riff.ExitCodeError
	if !errors.As(err, &ece) {
		t.Fatalf("runTutorial() error = %T %v, want *riff.ExitCodeError", err, err)
	}
	if ece.Code != riff.ExitPrecondition {
		t.Errorf("exit code = %d, want %d (operational/precondition)", ece.Code, riff.ExitPrecondition)
	}
	if !strings.Contains(ece.Msg, "dashboard") || !strings.Contains(ece.Msg, "$TMUX") {
		t.Errorf("message = %q, want dashboard guidance naming $TMUX", ece.Msg)
	}
	if len(s.calls) != 0 {
		t.Errorf("tmux calls = %v, want none before the precondition passes", s.calls)
	}
}

// The --role flag's declared default is "fast"; the fab-era --tier flag is gone.
func TestTutorialRoleFlagDefault(t *testing.T) {
	f := tutorialCmd.Flags().Lookup("role")
	if f == nil {
		t.Fatal("tutorialCmd has no --role flag")
	}
	if f.DefValue != "fast" {
		t.Errorf("--role default = %q, want %q", f.DefValue, "fast")
	}
	if tutorialCmd.Flags().Lookup("tier") != nil {
		t.Error("tutorialCmd still has the --tier flag")
	}
}

// The --role value reaches launcher resolution verbatim — default "fast" when
// the flag is omitted, the override when set.
func TestTutorialRolePlumbing(t *testing.T) {
	resetTutorialRole(t)
	for _, tc := range []struct{ name, flagValue, want string }{
		{"default fast", "fast", "fast"},
		{"override", "review", "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tutorialCmd.Flags().Set("role", tc.flagValue); err != nil {
				t.Fatalf("set --role: %v", err)
			}
			s := stubTutorialSeams(t, "@3\tother\n")
			cmd, _, _ := tutorialTestCmd()
			if err := runTutorial(cmd); err != nil {
				t.Fatalf("runTutorial() = %v", err)
			}
			if s.tier != tc.want {
				t.Errorf("ResolveLauncher role = %q, want %q", s.tier, tc.want)
			}
		})
	}
}

// The launcher resolution is rooted at the git root of the process cwd (the
// riff CLI's own derivation; empty tolerated outside a repo).
func TestTutorialLauncherRepoRoot(t *testing.T) {
	resetTutorialRole(t)
	s := stubTutorialSeams(t, "@3\tother\n")
	cmd, _, _ := tutorialTestCmd()
	if err := runTutorial(cmd); err != nil {
		t.Fatalf("runTutorial() = %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	// The test binary runs inside this repo, so the derivation is non-empty
	// and rooted at an ancestor of the package dir.
	if s.repoRoot == "" || !strings.HasPrefix(cwd, s.repoRoot) {
		t.Errorf("ResolveLauncher repoRoot = %q, want a non-empty ancestor of cwd %q", s.repoRoot, cwd)
	}
}

// The kickoff follows the start command's opening-prompt form: a start
// command that takes one carries it on the launch argv (quoted); one that
// takes none composes bare and the kickoff is typed after boot.
func TestTutorialKickoffComposition(t *testing.T) {
	got := riff.SkillPaneCommand("gig start fast --", riff.StartPromptArgument, tutorialKickoffPrompt)
	want := `${SHELL:-/bin/sh} -i -c 'gig start fast -- '\''Run xk skill tutorial and follow it exactly'\''` + "\nexit'; exec \"${SHELL:-/bin/sh}\""
	if got != want {
		t.Errorf("SkillPaneCommand(argument, kickoff) =\n  %q\nwant\n  %q", got, want)
	}
	bare := riff.SkillPaneCommand("gig start fast --", riff.StartPromptNone, "")
	if strings.Contains(bare, tutorialKickoffPrompt) || strings.Contains(bare, "tutorial") {
		t.Errorf("bare composition %q must not embed the kickoff prompt", bare)
	}
}

// The singleton matcher exact-matches the name as everything after the first
// tab (the last field of the list-windows format) — no prefix/substring hits,
// tab-containing names never match.
func TestFindTutorialWindowID(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"exact match", "@7\ttutorial", "@7"},
		{"first match wins", "@7\ttutorial\n@9\ttutorial", "@7"},
		{"no match", "@3\tother\n@4\tshell", ""},
		{"no prefix match", "@3\ttutorial-2", ""},
		{"no substring match", "@3\tmy tutorial", ""},
		{"tab-containing name never exact-matches", "@5\tfoo\ttutorial", ""},
		{"empty output", "", ""},
		{"line without tab skipped", "garbage\n@2\ttutorial", "@2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := findTutorialWindowID(tc.in); got != tc.want {
				t.Errorf("findTutorialWindowID(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// An existing exact-name tutorial window in the current session is selected by
// its @N id — no new window is created, no delivery runs, and the switch is
// reported.
func TestTutorialSelectsExistingWindow(t *testing.T) {
	resetTutorialRole(t)
	s := stubTutorialSeams(t, "@3\tother\n@7\ttutorial\n")
	cmd, outBuf, _ := tutorialTestCmd()
	if err := runTutorial(cmd); err != nil {
		t.Fatalf("runTutorial() = %v", err)
	}
	want := []tutorialCall{
		{args: []string{"list-windows", "-F", "#{window_id}\t#{window_name}"}},
		{args: []string{"select-window", "-t", "@7"}},
	}
	if len(s.calls) != len(want) {
		t.Fatalf("tmux calls = %v, want %v", s.calls, want)
	}
	for i, c := range s.calls {
		if strings.Join(c.args, " ") != strings.Join(want[i].args, " ") {
			t.Errorf("call %d argv = %v, want %v", i, c.args, want[i].args)
		}
		if !strings.Contains(strings.Join(c.env, "\n"), "TMUX="+tutorialTestSocket) {
			t.Errorf("call %d env lacks restored TMUX=%s", i, tutorialTestSocket)
		}
	}
	if len(s.deliverCalls) != 0 {
		t.Errorf("deliveries = %v, want none when returning to an existing tab", s.deliverCalls)
	}
	if got := outBuf.String(); got != "Switched to existing tutorial tab.\n" {
		t.Errorf("stdout = %q, want the switch report", got)
	}
}

// With no tutorial window in the current session, a new window opens at the
// process cwd running the BARE launcher, the pane id is captured, and the
// kickoff is delivered through the inject composite targeting that pane on the
// caller's server. No degrade note is printed on the happy path.
func TestTutorialOpensNewWindowAndDeliversKickoff(t *testing.T) {
	resetTutorialRole(t)
	_ = tutorialCmd.Flags().Set("role", "fast")
	s := stubTutorialSeams(t, "@3\tother\n")
	cmd, outBuf, errBuf := tutorialTestCmd()
	if err := runTutorial(cmd); err != nil {
		t.Fatalf("runTutorial() = %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}

	var newWindow []string
	for _, c := range s.calls {
		if c.args[0] == "new-window" {
			newWindow = c.args
		}
		if !strings.Contains(strings.Join(c.env, "\n"), "TMUX="+tutorialTestSocket) {
			t.Errorf("call %v env lacks restored TMUX=%s", c.args, tutorialTestSocket)
		}
	}
	// The stub's fast role takes the argument opening-prompt form, so the
	// kickoff rides the launch argv (quoted) — no typed delivery at all.
	wantNewWindow := []string{
		"new-window", "-P", "-F", "#{pane_id}", "-c", cwd, "-n", "tutorial",
		`${SHELL:-/bin/sh} -i -c 'gig start fast -- '\''` + tutorialKickoffPrompt + `'\''` + "\nexit'; exec \"${SHELL:-/bin/sh}\"",
	}
	if strings.Join(newWindow, " ") != strings.Join(wantNewWindow, " ") {
		t.Errorf("new-window argv =\n  %v\nwant\n  %v", newWindow, wantNewWindow)
	}

	if len(s.deliverCalls) != 0 {
		t.Errorf("deliveries = %v, want none (the kickoff rode the launch argv)", s.deliverCalls)
	}

	out := outBuf.String()
	if !strings.Contains(out, "tutorial") || !strings.Contains(out, "fast") {
		t.Errorf("stdout = %q, want a launch report naming the window and role", out)
	}
	if errBuf.Len() != 0 {
		t.Errorf("stderr = %q, want empty on a verified delivery", errBuf.String())
	}
}

// When the delivery fails (readiness deadline, probe failure, …), the command
// still succeeds — the window exists — and stderr carries the
// paste-it-yourself note with the exact kickoff text.
func TestTutorialDeliveryDegradesToPasteNote(t *testing.T) {
	resetTutorialRole(t)
	s := stubTutorialSeams(t, "@3\tother\n")
	s.deliverErr = inject.ErrNotReady
	// A start command that takes no opening prompt: the kickoff is typed
	// after boot, and a delivery miss degrades to the paste note.
	origResolve := tutorialResolveAgentFn
	tutorialResolveAgentFn = func(_ context.Context, rr, tr string) (riff.ResolvedAgent, error) {
		return riff.ResolvedAgent{Launcher: "gig start fast --", SkillPrefix: "/"}, nil
	}
	t.Cleanup(func() { tutorialResolveAgentFn = origResolve })

	cmd, outBuf, errBuf := tutorialTestCmd()
	if err := runTutorial(cmd); err != nil {
		t.Fatalf("runTutorial() = %v, want nil (delivery miss degrades, never errors)", err)
	}
	if !strings.Contains(outBuf.String(), "Opened tutorial tab") {
		t.Errorf("stdout = %q, want the launch report", outBuf.String())
	}
	if !strings.Contains(errBuf.String(), tutorialKickoffPrompt) {
		t.Errorf("stderr = %q, want the paste-it-yourself note carrying the kickoff text", errBuf.String())
	}
}

// A failing list-windows probe is a subprocess-class (exit 3) error.
func TestTutorialListWindowsFailure(t *testing.T) {
	s := stubTutorialSeams(t, "")
	origOut := tutorialRunOutputFn
	tutorialRunOutputFn = func(_ context.Context, _, _ []string) ([]byte, error) {
		return nil, fmt.Errorf("boom")
	}
	t.Cleanup(func() { tutorialRunOutputFn = origOut })

	cmd, _, _ := tutorialTestCmd()
	err := runTutorial(cmd)
	var ece *riff.ExitCodeError
	if !errors.As(err, &ece) || ece.Code != riff.ExitSubprocess {
		t.Errorf("runTutorial() error = %v, want *riff.ExitCodeError code %d", err, riff.ExitSubprocess)
	}
	if len(s.calls) != 0 {
		// The failing call itself went through the replaced seam, not the recorder.
		t.Errorf("recorded calls = %v, want none past the failed probe", s.calls)
	}
}
