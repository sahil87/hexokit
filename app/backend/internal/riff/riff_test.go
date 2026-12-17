package riff

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"hexokit/internal/settings"
	"hexokit/internal/testutil"
)

// testRef is the standard chat id the riff tests compose references from.
const testRef = "5d80479e-8f25-46cd-a0d4-e51435508a37"

// TestBuildSkillShellString asserts the three-layer skill-pane shell string
// composition (the task-injection seam the HTTP endpoint reuses). Pure — no
// tmux/exec. Replaces the old cmd/xk TestBuildNewWindowArgs, which asserted the
// same shell string wrapped in a new-window argv (buildNewWindowArgs was a
// back-compat argv seam not carried into the engine; buildSpawnArgvs /
// buildNewWindowCaptureArgs are the live argv builders and have their own tests).
func TestBuildSkillShellString(t *testing.T) {
	cases := []struct {
		name     string
		launcher string
		cmdArg   string
		want     string
	}{
		{
			name:     "launcher with skill arg",
			launcher: "claude --dangerously-skip-permissions",
			cmdArg:   "/fab-discuss",
			want:     `${SHELL:-/bin/sh} -i -c 'claude --dangerously-skip-permissions '\''/fab-discuss'\''` + "\nexit'; exec \"${SHELL:-/bin/sh}\"",
		},
		{
			name:     "cmdArg with single quote",
			launcher: "claude",
			cmdArg:   "it's a test",
			want:     `${SHELL:-/bin/sh} -i -c 'claude '\''it'\''\'\'''\''s a test'\''` + "\nexit'; exec \"${SHELL:-/bin/sh}\"",
		},
		{
			name:     "empty launcher tolerated",
			launcher: "",
			cmdArg:   "/x",
			want:     `${SHELL:-/bin/sh} -i -c ' '\''/x'\''` + "\nexit'; exec \"${SHELL:-/bin/sh}\"",
		},
		{
			name:     "bare skill (empty cmdArg) — no quoted positional",
			launcher: "claude",
			cmdArg:   "",
			want:     `${SHELL:-/bin/sh} -i -c 'claude` + "\nexit'; exec \"${SHELL:-/bin/sh}\"",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildSkillShellString(tc.launcher, StartPromptNone, tc.cmdArg)
			if got != tc.want {
				t.Errorf("buildSkillShellString(%q, %q) =\n  %q\nwant\n  %q", tc.launcher, tc.cmdArg, got, tc.want)
			}
			// The flag form: a start prompt behind a flag lands ahead of the
			// quoted argument.
			if tc.cmdArg != "" {
				flagged := buildSkillShellString(tc.launcher, StartPrompt("--prompt"), tc.cmdArg)
				if !strings.Contains(flagged, tc.launcher+" --prompt ") {
					t.Errorf("buildSkillShellString(%q, flag, %q) = %q, want the flag ahead of the argument", tc.launcher, tc.cmdArg, flagged)
				}
			}
		})
	}
}

// TestSkillPaneCommand pins the exported seam as a byte-identical delegate of
// buildSkillShellString — cmd/xk (rk tutorial) composes its pane command
// through it, so a drift here silently splits the task-injection composition.
func TestSkillPaneCommand(t *testing.T) {
	cases := []struct {
		launcher string
		prompt   string
	}{
		{"claude --dangerously-skip-permissions", "Run rk skill tutorial and follow it exactly"},
		{"claude", "it's quoted"},
		{"claude", ""},
		{"", "/x"},
	}
	for _, tc := range cases {
		got := SkillPaneCommand(tc.launcher, StartPromptArgument, tc.prompt)
		want := buildSkillShellString(tc.launcher, StartPromptArgument, tc.prompt)
		if got != want {
			t.Errorf("SkillPaneCommand(%q, %q) =\n  %q\nwant byte-identical to buildSkillShellString\n  %q", tc.launcher, tc.prompt, got, want)
		}
	}
}

// TestRenderSkillRef covers the provider-prefix renderer: slash-led
// skill-shaped values get the prefix swapped (arguments verbatim); everything
// else — prose, empty, already-$, paths — passes through unchanged; an empty
// or "/" prefix is the identity.
func TestRenderSkillRef(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		value  string
		want   string
	}{
		{"swap on a bare invocation", "$", "/fab-discuss", "$fab-discuss"},
		{"arguments preserved verbatim", "$", "/fab-clarify resolve the auth question", "$fab-clarify resolve the auth question"},
		{"argument whitespace preserved", "$", "/fab-x  double  space", "$fab-x  double  space"},
		{"underscore is name charset", "$", "/fab_discuss", "$fab_discuss"},
		{"a multiline argument tail is still one invocation", "$", "/fab-new fix it\n\nThen run `fab status x`.", "$fab-new fix it\n\nThen run `fab status x`."},
		{"a newline straight after the name is not an invocation", "$", "/fab-new\nfix it", "/fab-new\nfix it"},
		{"prose task passes through", "$", "fix the flaky test in internal/tmux", "fix the flaky test in internal/tmux"},
		{"empty value passes through", "$", "", ""},
		{"already-$-prefixed passes through", "$", "$fab-discuss", "$fab-discuss"},
		{"a path is not an invocation", "$", "/tmp/x", "/tmp/x"},
		{"uppercase fails the name charset", "$", "/Fab-Discuss", "/Fab-Discuss"},
		{"slash-only is not an invocation", "$", "/", "/"},
		{"slash prefix is the identity", "/", "/fab-discuss", "/fab-discuss"},
		{"slash prefix leaves prose untouched", "/", "fix the bug", "fix the bug"},
		{"empty prefix behaves as slash", "", "/fab-discuss", "/fab-discuss"},
		{"empty prefix leaves prose untouched", "", "fix the bug", "fix the bug"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RenderSkillRef(tc.prefix, tc.value); got != tc.want {
				t.Errorf("RenderSkillRef(%q, %q) = %q, want %q", tc.prefix, tc.value, got, tc.want)
			}
		})
	}
}

func TestResolveWindowName(t *testing.T) {
	cases := []struct {
		name     string
		existing []string
		base     string
		want     string
	}{
		{
			name:     "no collision returns base",
			existing: []string{"other-window", "unrelated"},
			base:     "riff-alpha",
			want:     "riff-alpha",
		},
		{
			name:     "one collision returns base-2",
			existing: []string{"riff-alpha"},
			base:     "riff-alpha",
			want:     "riff-alpha-2",
		},
		{
			name:     "three collisions return base-4",
			existing: []string{"riff-alpha", "riff-alpha-2", "riff-alpha-3"},
			base:     "riff-alpha",
			want:     "riff-alpha-4",
		},
		{
			name:     "empty existing-list returns base",
			existing: nil,
			base:     "riff-alpha",
			want:     "riff-alpha",
		},
		{
			name:     "gap at base-2 filled before base-3",
			existing: []string{"riff-alpha", "riff-alpha-3"},
			base:     "riff-alpha",
			want:     "riff-alpha-2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveWindowName(tc.existing, tc.base)
			if got != tc.want {
				t.Errorf("resolveWindowName(%v, %q) = %q, want %q", tc.existing, tc.base, got, tc.want)
			}
		})
	}
}

// TestBuildWtCreateArgs covers the worktree argv: every create carries `--json`;
// an empty name yields the plain `create --json --non-interactive --open skip` argv; a name in worktree mode
// prepends `--name <name>`; a name in checkout mode is defensively ignored
// (checkout never reaches wt, and the name is rejected at the API).
func TestBuildWtCreateArgs(t *testing.T) {
	cases := []struct {
		name        string
		where       string
		wtName      string
		wtBase      string
		wtBranch    string
		checkout    string
		wtPR        string
		wtTemp      string
		fetch       bool
		noInit      bool
		wtInit      bool
		passthrough []string
		want        []string
	}{
		{
			name:   "fetch rides beside the base",
			where:  "worktree",
			wtName: "ab12",
			wtBase: "origin/main",
			fetch:  true,
			want:   []string{"create", "--name", "ab12", "--base", "origin/main", "--fetch", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "no fetch unless requested",
			where:  "worktree",
			wtBase: "origin/main",
			want:   []string{"create", "--base", "origin/main", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:     "fetch is dropped with an existing-branch checkout",
			where:    "worktree",
			checkout: "feat/x",
			fetch:    true,
			want:     []string{"create", "--checkout", "feat/x", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "fetch is dropped in checkout mode",
			where:  "checkout",
			wtBase: "origin/main",
			fetch:  true,
			want:   []string{"create", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:        "passthrough follows riff's own flags verbatim and the branch stays last",
			where:       "worktree",
			wtBase:      "origin/main",
			wtBranch:    "feat-y",
			fetch:       true,
			passthrough: []string{"--reuse", "--name", "x"},
			want:        []string{"create", "--base", "origin/main", "--fetch", "--json", "--non-interactive", "--open", "skip", "--reuse", "--name", "x", "feat-y"},
		},
		{
			name:     "new branch rides as the trailing positional",
			where:    "worktree",
			wtName:   "ab12",
			wtBase:   "3c51d29",
			wtBranch: "260101-ab12-x",
			want:     []string{"create", "--name", "ab12", "--base", "3c51d29", "--json", "--non-interactive", "--open", "skip", "260101-ab12-x"},
		},
		{
			name:     "existing-branch checkout drops base and positional",
			where:    "worktree",
			wtName:   "ab12",
			wtBase:   "3c51d29",
			wtBranch: "ignored",
			checkout: "feat/x",
			want:     []string{"create", "--name", "ab12", "--checkout", "feat/x", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:     "checkout mode ignores branch fields",
			where:    "checkout",
			wtBranch: "x",
			checkout: "y",
			want:     []string{"create", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name: "no name → plain argv",
			want: []string{"create", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "worktree mode with name",
			where:  "worktree",
			wtName: "my-agent",
			want:   []string{"create", "--name", "my-agent", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:        "name + passthrough",
			where:       "worktree",
			wtName:      "my-agent",
			passthrough: []string{"--base", "main"},
			want:        []string{"create", "--name", "my-agent", "--json", "--non-interactive", "--open", "skip", "--base", "main"},
		},
		{
			name:   "checkout mode ignores name",
			where:  "checkout",
			wtName: "ignored",
			want:   []string{"create", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "worktree mode with base",
			where:  "worktree",
			wtBase: "3c51d29",
			want:   []string{"create", "--base", "3c51d29", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "checkout mode ignores base",
			where:  "checkout",
			wtBase: "3c51d29",
			want:   []string{"create", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "pr mode with no-init drops fetch and positional branch",
			where:  "worktree",
			wtPR:   "1421",
			noInit: true,
			fetch:  true,
			want:   []string{"create", "--pr", "1421", "--no-init", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "temp mode with init and fetch",
			where:  "worktree",
			wtTemp: "v3.26.0",
			wtInit: true,
			fetch:  true,
			want:   []string{"create", "--temp", "v3.26.0", "--fetch", "--init", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "temp mode drops no-init and base/branch",
			where:  "worktree",
			wtTemp: "HEAD~1",
			wtBase: "origin/main",
			wtBranch: "ignored",
			noInit: true,
			want:   []string{"create", "--temp", "HEAD~1", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "base mode with no-init drops init",
			where:  "worktree",
			wtBase: "origin/main",
			noInit: true,
			wtInit: true,
			want:   []string{"create", "--base", "origin/main", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:   "base mode with no-init",
			where:  "worktree",
			wtBase: "origin/main",
			noInit: true,
			want:   []string{"create", "--base", "origin/main", "--no-init", "--json", "--non-interactive", "--open", "skip"},
		},
		{
			name:     "checkout mode ignores pr, temp, init, and no-init",
			where:    "checkout",
			wtPR:     "1421",
			wtTemp:   "v3.26.0",
			noInit:   true,
			wtInit:   true,
			want:     []string{"create", "--json", "--non-interactive", "--open", "skip"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := EffectiveSpec{
				Where:          tc.where,
				WorktreeName:   tc.wtName,
				WorktreeBase:   tc.wtBase,
				WorktreeBranch: tc.wtBranch,
				CheckoutBranch: tc.checkout,
				WorktreePR:     tc.wtPR,
				WorktreeTemp:   tc.wtTemp,
				WorktreeFetch:  tc.fetch,
				WorktreeNoInit: tc.noInit,
				WorktreeInit:   tc.wtInit,
			}
			got := buildWtCreateArgs(spec, tc.passthrough)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("buildWtCreateArgs() = %#v\nwant %#v", got, tc.want)
			}
		})
	}
}

// TestSpawn_WhereModes exercises the Spawn isolation branch end-to-end against
// stub `wt`/`tmux`/`fab` executables on a temp-dir PATH. It asserts the two facts
// the checkout branch (T003/T010) is responsible for:
//
//   - checkout mode issues NO `wt` call (the stub wt fails the test if invoked)
//     and roots the window at opts.RepoRoot with base `riff-<repoRoot-basename>`;
//   - worktree mode DOES invoke `wt create` and roots the window at the
//     wt-reported Path with base `riff-<worktree-basename>`.
//
// The stub tmux logs its `new-window` argv so the test reads back the `-n <name>`
// (base) and `-c <root>` (working dir) the engine chose. Server is "" so tmux
// argv carries no `-L` prefix; a single bare skill pane means only new-window +
// select-pane + display-message run (no split/select-layout).
func TestSpawn_WhereModes(t *testing.T) {
	t.Run("checkout mode skips wt and roots at repoRoot", func(t *testing.T) {
		dir := t.TempDir()
		repoRoot := filepath.Join(t.TempDir(), "my-checkout")
		if err := os.MkdirAll(repoRoot, 0o755); err != nil {
			t.Fatalf("mkdir repoRoot: %v", err)
		}
		newWindowLog := filepath.Join(dir, "new-window.log")

		// wt MUST NOT be invoked in checkout mode — if it is, mark a sentinel the
		// test asserts against (a non-zero exit alone would surface as a spawn
		// error, but the explicit marker names the violation clearly). The marker
		// is written via shell redirection, not `touch` — PATH is restricted to
		// the stub dir, so external commands are unavailable inside the stubs.
		wtCalled := filepath.Join(dir, "wt-called")
		testutil.WriteStub(t, dir, "wt", "#!/bin/sh\n: > "+wtCalled+"\necho 'wt should not be called in checkout mode' >&2\nexit 1\n")
		testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
		// fab resolves the launcher; a plain single-line print keeps ResolveLauncher happy.
		testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{Start: strings.Fields("claude")}})
		t.Setenv("PATH", dir)

		res, err := Spawn(context.Background(), Options{
			Server:   "", // CLI-style targeting so tmux argv has no -L prefix
			Session:  "",
			RepoRoot: repoRoot,
			Where:    "checkout",
		})
		if err != nil {
			t.Fatalf("Spawn(checkout) error: %v", err)
		}
		if _, statErr := os.Stat(wtCalled); statErr == nil {
			t.Error("checkout mode invoked wt create; it must skip wt entirely")
		}
		gotName, gotRoot := readNewWindowArgs(t, newWindowLog)
		if want := "riff-my-checkout"; gotName != want {
			t.Errorf("checkout window name (base) = %q, want %q", gotName, want)
		}
		if gotRoot != repoRoot {
			t.Errorf("checkout window root (-c) = %q, want repoRoot %q", gotRoot, repoRoot)
		}
		if res.WindowName != "riff-my-checkout" {
			t.Errorf("Result.WindowName = %q, want riff-my-checkout", res.WindowName)
		}
	})

	t.Run("worktree mode invokes wt and roots at the wt path", func(t *testing.T) {
		dir := t.TempDir()
		repoRoot := t.TempDir()
		worktree := filepath.Join(t.TempDir(), "swift-fox")
		if err := os.MkdirAll(worktree, 0o755); err != nil {
			t.Fatalf("mkdir worktree: %v", err)
		}
		newWindowLog := filepath.Join(dir, "new-window.log")
		wtCalled := filepath.Join(dir, "wt-called")

		// wt create prints the `Path:` line the engine parses for the window root.
		// The marker uses shell redirection (not `touch`) — PATH is stub-only.
		testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, ": > "+wtCalled, ""))
		testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
		testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{Start: strings.Fields("claude")}})
		t.Setenv("PATH", dir)

		res, err := Spawn(context.Background(), Options{
			RepoRoot: repoRoot,
			Where:    "worktree",
		})
		if err != nil {
			t.Fatalf("Spawn(worktree) error: %v", err)
		}
		if _, statErr := os.Stat(wtCalled); statErr != nil {
			t.Error("worktree mode did not invoke wt create")
		}
		gotName, gotRoot := readNewWindowArgs(t, newWindowLog)
		if want := "riff-swift-fox"; gotName != want {
			t.Errorf("worktree window name (base) = %q, want %q", gotName, want)
		}
		if gotRoot != worktree {
			t.Errorf("worktree window root (-c) = %q, want the wt path %q", gotRoot, worktree)
		}
		if res.WindowName != "riff-swift-fox" {
			t.Errorf("Result.WindowName = %q, want riff-swift-fox", res.WindowName)
		}
	})
}

// A PrepareWorktree failure deletes the worktree and opens no window.
func TestSpawn_PrepareWorktreeFailureRollsBack(t *testing.T) {
	dir := t.TempDir()
	worktree := filepath.Join(t.TempDir(), "swift-fox")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	newWindowLog := filepath.Join(dir, "new-window.log")
	deleteLog := filepath.Join(dir, "wt-delete.log")
	testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", `echo "$*" >> `+deleteLog))
	testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
	testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{Start: strings.Fields("claude")}})
	t.Setenv("PATH", dir)

	var gotPath string
	_, err := SpawnPrepared(context.Background(), Options{RepoRoot: t.TempDir()}, func(_ context.Context, path string) error {
		gotPath = path
		return fmt.Errorf("cherry-pick conflict")
	})
	if err == nil || !strings.Contains(err.Error(), "cherry-pick conflict") {
		t.Fatalf("Spawn err = %v, want the hook's error", err)
	}
	if gotPath != worktree {
		t.Errorf("hook path = %q, want %q", gotPath, worktree)
	}
	del, _ := os.ReadFile(deleteLog)
	if !strings.Contains(string(del), "delete --non-interactive swift-fox") {
		t.Errorf("worktree not rolled back; wt delete log = %q", del)
	}
	if _, statErr := os.Stat(newWindowLog); statErr == nil {
		t.Error("a window was opened for a failed worktree")
	}
}

// TestParseChatMode covers the closed set: the three known modes parse, every
// other value is an error naming them.
func TestParseChatMode(t *testing.T) {
	for _, m := range []ChatMode{ChatResume, ChatFork, ChatSwitch} {
		got, err := ParseChatMode(string(m))
		if err != nil || got != m {
			t.Errorf("ParseChatMode(%q) = %q, %v", m, got, err)
		}
	}
	for _, raw := range []string{"", "resume ", "Fork", "branch", "resume\n"} {
		if _, err := ParseChatMode(raw); err == nil {
			t.Errorf("ParseChatMode(%q) succeeded, want an error", raw)
		}
	}
}

// TestParseStartPrompt covers the opening-prompt closed set: the empty value
// and argument parse as themselves, flag:<name> yields the flag spelling, and
// a name failing the flag grammar (or any other value) parses as none.
func TestParseStartPrompt(t *testing.T) {
	cases := []struct {
		raw  string
		want StartPrompt
	}{
		{"", StartPromptNone},
		{"argument", StartPromptArgument},
		{"flag:--prompt", "--prompt"},
		{"flag:-p", "-p"},
		{"flag:--prompt-interactive", "--prompt-interactive"},
		{"flag:--bad name", StartPromptNone},
		{"flag:", StartPromptNone},
		{"flag:--;rm -rf", StartPromptNone},
		{"carrier-pigeon", StartPromptNone},
	}
	for _, tc := range cases {
		if got := ParseStartPrompt(tc.raw); got != tc.want {
			t.Errorf("ParseStartPrompt(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if !(StartPrompt("--prompt")).IsFlag() || StartPromptArgument.IsFlag() || StartPromptNone.IsFlag() {
		t.Error("IsFlag misclassifies")
	}
	if !ParseStartPrompt("argument").TakesOpeningPrompt() || !ParseStartPrompt("flag:-p").TakesOpeningPrompt() || ParseStartPrompt("").TakesOpeningPrompt() {
		t.Error("TakesOpeningPrompt misclassifies")
	}
}

// TestSpawn_ChatFloorRefusedLocally: a chat reference failing the
// provider-agnostic floor never reaches a subprocess — no gig call, no wt, no
// tmux — and the missing-mode form is the same class.
func TestSpawn_ChatFloorRefusedLocally(t *testing.T) {
	dir := t.TempDir()
	repoRoot := t.TempDir()
	gigLog := testutil.WriteGig(t, dir, testutil.GigStub{})
	wtCalled := filepath.Join(dir, "wt-called")
	tmuxCalled := filepath.Join(dir, "tmux-called")
	testutil.WriteStub(t, dir, "wt", "#!/bin/sh\n: > "+wtCalled+"\nexit 1\n")
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n: > "+tmuxCalled+"\nexit 1\n")
	t.Setenv("PATH", dir)

	for name, opts := range map[string]Options{
		"shell-bearing ref": {RepoRoot: repoRoot, Where: "checkout", Chat: "claude:../etc", ChatMode: ChatFork},
		"overlong ref":      {RepoRoot: repoRoot, Where: "checkout", Chat: "claude:" + strings.Repeat("a", 129), ChatMode: ChatResume},
		"missing chat mode": {RepoRoot: repoRoot, Where: "checkout", Chat: "claude:" + testRef},
		"mode without chat": {RepoRoot: repoRoot, Where: "checkout", ChatMode: ChatFork},
	} {
		_, err := Spawn(context.Background(), opts)
		var ec *ExitCodeError
		if !errors.As(err, &ec) || ec.Code != ExitValidation {
			t.Errorf("%s: Spawn error = %v, want an ExitValidation ExitCodeError", name, err)
			continue
		}
		if _, statErr := os.Stat(wtCalled); statErr == nil {
			t.Errorf("%s: wt was invoked; nothing must be created", name)
		}
		if _, statErr := os.Stat(tmuxCalled); statErr == nil {
			t.Errorf("%s: tmux was invoked; nothing must be created", name)
		}
	}
	if calls := testutil.ReadGigCalls(t, gigLog); len(calls) != 0 {
		t.Errorf("gig ran for floor-failing options: %+v", calls)
	}
}

// TestSpawn_ChatFork is the end-to-end fork composition: a checkout-mode
// Spawn carrying Chat + ChatFork must (a) skip wt entirely, (b) name the
// window from the explicit base, (c) root the window at the repo root (the
// SAME directory as the source), and (d) compose `gig start session --fork
// <chat> --` as the pane's shell string — the resume flag a gig start flag,
// never an argument after the passthrough `--`.
func TestSpawn_ChatFork(t *testing.T) {
	chat := "claude:" + testRef
	dir := t.TempDir()
	repoRoot := filepath.Join(t.TempDir(), "my-checkout")
	if err := os.MkdirAll(repoRoot, 0o755); err != nil {
		t.Fatalf("mkdir repoRoot: %v", err)
	}
	newWindowLog := filepath.Join(dir, "new-window.log")

	wtCalled := filepath.Join(dir, "wt-called")
	testutil.WriteStub(t, dir, "wt", "#!/bin/sh\n: > "+wtCalled+"\nexit 1\n")
	testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
	// The stub's derived fork answer for a claude ref (fixture row: resume +
	// fork argv, `$`-free prefix).
	testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("PATH", dir)

	res, err := Spawn(context.Background(), Options{
		RepoRoot:       repoRoot,
		Where:          "checkout",
		Chat:           chat,
		ChatMode:       ChatFork,
		WindowNameBase: "feature-work-fork",
	})
	if err != nil {
		t.Fatalf("Spawn(fork) error: %v", err)
	}
	if _, statErr := os.Stat(wtCalled); statErr == nil {
		t.Error("a fork invoked wt create; a same-directory fork must skip wt entirely")
	}

	gotName, gotRoot := readNewWindowArgs(t, newWindowLog)
	if want := "feature-work-fork"; gotName != want {
		t.Errorf("fork window name = %q, want %q", gotName, want)
	}
	if gotRoot != repoRoot {
		t.Errorf("fork window root (-c) = %q, want the SAME repo root %q", gotRoot, repoRoot)
	}
	if res.WindowName != "feature-work-fork" {
		t.Errorf("Result.WindowName = %q, want feature-work-fork", res.WindowName)
	}

	logged, readErr := os.ReadFile(newWindowLog)
	if readErr != nil {
		t.Fatalf("read new-window log: %v", readErr)
	}
	wantFragment := "gig start session --fork " + chat + " --"
	if !strings.Contains(string(logged), wantFragment) {
		t.Errorf("new-window argv missing %q; got %q", wantFragment, string(logged))
	}
}

// TestSpawn_ChatResume: the plain-resume form composes `gig start session
// --resume <chat> --` with no fork flag anywhere.
func TestSpawn_ChatResume(t *testing.T) {
	chat := "claude:" + testRef
	dir := t.TempDir()
	repoRoot := t.TempDir()
	newWindowLog := filepath.Join(dir, "new-window.log")

	testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
	testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("PATH", dir)

	_, err := Spawn(context.Background(), Options{
		RepoRoot: repoRoot,
		Where:    "checkout",
		Chat:     chat,
		ChatMode: ChatResume,
	})
	if err != nil {
		t.Fatalf("Spawn(resume) error: %v", err)
	}

	logged, readErr := os.ReadFile(newWindowLog)
	if readErr != nil {
		t.Fatalf("read new-window log: %v", readErr)
	}
	wantFragment := "gig start session --resume " + chat + " --"
	if !strings.Contains(string(logged), wantFragment) {
		t.Errorf("new-window argv missing %q; got %q", wantFragment, string(logged))
	}
	if strings.Contains(string(logged), "--fork") {
		t.Errorf("new-window argv must not carry a fork flag in resume mode; got %q", string(logged))
	}
}

// TestSpawn_ChatForkCodex: the codex fork — the chat's CLI selects the agent,
// so the $ prefix comes from the chat's `gig who --fork` answer, never a
// provider table.
func TestSpawn_ChatForkCodex(t *testing.T) {
	chat := "codex:" + strings.ToUpper(testRef)
	dir := t.TempDir()
	repoRoot := t.TempDir()
	newWindowLog := filepath.Join(dir, "new-window.log")

	testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
	testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("PATH", dir)

	res, err := Spawn(context.Background(), Options{
		RepoRoot:       repoRoot,
		Where:          "checkout",
		Chat:           chat,
		ChatMode:       ChatFork,
		WindowNameBase: "codex-work-fork",
	})
	if err != nil {
		t.Fatalf("Spawn(codex fork) error: %v", err)
	}
	if res.WindowName != "codex-work-fork" {
		t.Errorf("Result.WindowName = %q, want codex-work-fork", res.WindowName)
	}
	logged, readErr := os.ReadFile(newWindowLog)
	if readErr != nil {
		t.Fatalf("read new-window log: %v", readErr)
	}
	wantFragment := "gig start session --fork " + chat + " --"
	if !strings.Contains(string(logged), wantFragment) {
		t.Errorf("new-window argv missing %q; got %q", wantFragment, string(logged))
	}
}

// TestSpawn_ChatCapabilityRefusal: gig refusing the chat — a CLI without the
// requested capability (kimi cannot fork, gemini cannot resume) — fails the
// spawn with ExitValidation carrying gig's message, before any creation
// subprocess.
func TestSpawn_ChatCapabilityRefusal(t *testing.T) {
	for _, tc := range []struct {
		name string
		chat string
		mode ChatMode
		want string
	}{
		{"kimi cannot fork", "kimi:session_" + testRef, ChatFork, "kimi cannot fork a chat"},
		{"gemini cannot resume", "gemini:" + testRef, ChatResume, "gemini cannot resume a chat"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			wtCalled := filepath.Join(dir, "wt-called")
			tmuxCalled := filepath.Join(dir, "tmux-called")
			testutil.WriteStub(t, dir, "wt", "#!/bin/sh\n: > "+wtCalled+"\nexit 1\n")
			testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n: > "+tmuxCalled+"\nexit 1\n")
			testutil.WriteGig(t, dir, testutil.GigStub{})
			t.Setenv("PATH", dir)

			_, err := Spawn(context.Background(), Options{
				RepoRoot: t.TempDir(),
				Where:    "checkout",
				Chat:     tc.chat,
				ChatMode: tc.mode,
			})
			var ec *ExitCodeError
			if !errors.As(err, &ec) || ec.Code != ExitValidation {
				t.Fatalf("Spawn error = %v, want an ExitValidation ExitCodeError", err)
			}
			if !strings.Contains(ec.Msg, tc.want) {
				t.Errorf("error message = %q, want it to carry gig's %q", ec.Msg, tc.want)
			}
			if _, statErr := os.Stat(wtCalled); statErr == nil {
				t.Error("wt was invoked on the refusal path; nothing must be created")
			}
			if _, statErr := os.Stat(tmuxCalled); statErr == nil {
				t.Error("tmux was invoked on the refusal path; nothing must be created")
			}
		})
	}
}

// TestSpawn_ChatGigMissing: no gig on PATH is the install-hint error wrapping
// ErrGigMissing — the CLI exits 1 with the hint, the API maps a 500, and no
// fallback launcher runs.
func TestSpawn_ChatGigMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Spawn(context.Background(), Options{
		RepoRoot: t.TempDir(),
		Where:    "checkout",
		Chat:     "claude:" + testRef,
		ChatMode: ChatFork,
	})
	if err == nil {
		t.Fatal("Spawn returned nil without gig, want the install-hint error")
	}
	if !strings.Contains(err.Error(), "gig is required for starting an agent") {
		t.Errorf("error = %v, want the install hint", err)
	}
	if !errors.Is(err, ErrGigMissing) {
		t.Errorf("error = %v, want it to wrap ErrGigMissing", err)
	}
}

// TestSpawn_ChatResolvesNoPreset: a chat spawn makes exactly one gig call —
// the chat preflight — never the preset ladder or a plain role lookup, and
// stamps no agent preset.
func TestSpawn_ChatResolvesNoPreset(t *testing.T) {
	dir := t.TempDir()
	log := testutil.WriteGigScript(t, dir, []testutil.GigRule{
		{Match: "who session --fork", Stdout: (testutil.GigWho{Start: []string{"codex", "--yolo"}, SkillPrefix: "$", StartPrompt: "argument"}).JSON()},
	})
	newWindowLog := filepath.Join(dir, "new-window.log")
	testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())

	chat := "codex:" + strings.ToUpper(testRef)
	agent, err := resolveChatAgent(context.Background(), dir, chat, ChatFork)
	if err != nil {
		t.Fatalf("resolveChatAgent: %v", err)
	}
	if want := "gig start session --fork " + chat + " --"; agent.Launcher != want {
		t.Errorf("Launcher = %q, want %q", agent.Launcher, want)
	}
	if agent.SkillPrefix != "$" || agent.Provider != "codex" || agent.CLI != "codex" {
		t.Errorf("agent = %+v, want the codex facts from the chat answer", agent)
	}
	if agent.StartPrompt != StartPromptArgument {
		t.Errorf("StartPrompt = %q, want argument", agent.StartPrompt)
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 || !reflect.DeepEqual(calls[0].Argv, []string{"who", "session", "--fork", chat, "--json"}) {
		t.Fatalf("gig calls = %+v, want exactly the chat preflight", calls)
	}
}

// stubTmuxScript returns a `tmux` stub that satisfies the single-bare-skill-pane
// spawn sequence (list-windows → new-window -P → select-pane → display-message)
// and appends the `new-window` invocation's args to newWindowLog so the test can
// read back the chosen -n/-c values. Any unhandled subcommand exits 0 (a no-op)
// so a future extra tmux call never wedges the test on this stub.
func stubTmuxScript(newWindowLog string) string {
	return "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  list-windows) exit 0 ;;\n" + // no existing windows → base is free
		"  new-window) printf '%s\\n' \"$*\" >> " + newWindowLog + "; echo '%1' ;;\n" +
		"  select-pane) exit 0 ;;\n" +
		"  display-message) echo '@7' ;;\n" +
		"  *) exit 0 ;;\n" +
		"esac\n"
}

// readNewWindowArgs parses the stub tmux new-window log and returns the value
// following `-n` (the window name/base) and the value following `-c` (the working
// dir). The logged line is the space-joined `$*` of the new-window invocation.
func readNewWindowArgs(t *testing.T, logPath string) (name, root string) {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read new-window log: %v", err)
	}
	fields := strings.Fields(strings.TrimSpace(string(data)))
	// Take the FIRST occurrence of each flag: the engine emits `-n <base>` and
	// `-c <root>` BEFORE the trailing shell-string positional, which itself
	// contains a `-c` (`… -i -c 'claude' …`) that a last-wins scan would pick up.
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "-n" && name == "" {
			name = fields[i+1]
		}
		if fields[i] == "-c" && root == "" {
			root = fields[i+1]
		}
	}
	if name == "" || root == "" {
		t.Fatalf("new-window log missing -n/-c: %q", string(data))
	}
	return name, root
}

// TestResolveLayout covers canonical-name passthrough, shortform resolution, and
// unknown-value error rules.
func TestResolveLayout(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		want      string
		wantError bool
	}{
		{name: "canonical tiled", in: "tiled", want: "tiled"},
		{name: "canonical even-horizontal", in: "even-horizontal", want: "even-horizontal"},
		{name: "canonical even-vertical", in: "even-vertical", want: "even-vertical"},
		{name: "canonical main-horizontal", in: "main-horizontal", want: "main-horizontal"},
		{name: "canonical main-vertical", in: "main-vertical", want: "main-vertical"},
		{name: "canonical auto", in: "auto", want: "auto"},
		{name: "shortform t", in: "t", want: "tiled"},
		{name: "shortform h", in: "h", want: "even-horizontal"},
		{name: "shortform v", in: "v", want: "even-vertical"},
		{name: "shortform deck-h", in: "deck-h", want: "main-horizontal"},
		{name: "shortform deck-v", in: "deck-v", want: "main-vertical"},
		{name: "shortform a", in: "a", want: "auto"},
		{name: "unknown value errors", in: "diagonal", wantError: true},
		{name: "empty string errors", in: "", wantError: true},
		{name: "uppercase errors", in: "TILED", wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveLayout(tc.in)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error, got nil (got = %q)", got)
				}
				msg := err.Error()
				for _, want := range []string{"auto", "tiled", "even-horizontal", "even-vertical", "main-horizontal", "main-vertical", "a", "t", "h", "v", "deck-h", "deck-v"} {
					if !strings.Contains(msg, want) {
						t.Errorf("error message missing %q (msg = %q)", want, msg)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("ResolveLayout(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestAutoLayout(t *testing.T) {
	cases := []struct {
		count int
		want  string
	}{
		{0, ""},
		{1, ""},
		{2, "even-horizontal"},
		{3, "tiled"},
		{4, "tiled"},
		{10, "tiled"},
	}
	for _, tc := range cases {
		got := autoLayout(tc.count)
		if got != tc.want {
			t.Errorf("autoLayout(%d) = %q, want %q", tc.count, got, tc.want)
		}
	}
}

// TestResolveActiveRiffPreset covers positional match, positional non-match,
// --riff-preset resolution, conflict, unknown riff preset, and no-preset-available.
func TestResolveActiveRiffPreset(t *testing.T) {
	presets := map[string]string{
		"ship":        "/fab-fff",
		"investigate": "/fab-discuss",
	}
	t.Run("positional match consumes arg", func(t *testing.T) {
		p, rem, err := ResolveActiveRiffPreset([]string{"ship", "--", "--base", "main"}, "ship", "", presets)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p == nil || p.Name != "ship" || p.Skill != "/fab-fff" {
			t.Errorf("preset = %#v, want ship", p)
		}
		if !reflect.DeepEqual(rem, []string{"--", "--base", "main"}) {
			t.Errorf("remaining = %v", rem)
		}
	})
	t.Run("positional non-match leaves args untouched", func(t *testing.T) {
		p, rem, err := ResolveActiveRiffPreset([]string{"nosuch"}, "nosuch", "", presets)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p != nil {
			t.Errorf("preset = %#v, want nil", p)
		}
		if !reflect.DeepEqual(rem, []string{"nosuch"}) {
			t.Errorf("remaining = %v", rem)
		}
	})
	t.Run("--riff-preset flag resolves", func(t *testing.T) {
		p, _, err := ResolveActiveRiffPreset(nil, "", "investigate", presets)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p == nil || p.Name != "investigate" || p.Skill != "/fab-discuss" {
			t.Errorf("preset = %#v, want investigate", p)
		}
	})
	t.Run("conflict positional + --riff-preset", func(t *testing.T) {
		_, _, err := ResolveActiveRiffPreset([]string{"ship"}, "ship", "investigate", presets)
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "mutually exclusive") {
			t.Errorf("error missing 'mutually exclusive': %v", err)
		}
	})
	t.Run("unknown riff preset via --riff-preset", func(t *testing.T) {
		_, _, err := ResolveActiveRiffPreset(nil, "", "nope", presets)
		if err == nil {
			t.Fatalf("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "unknown riff preset") {
			t.Errorf("error missing 'unknown riff preset': %v", err)
		}
		if !strings.Contains(err.Error(), "ship") || !strings.Contains(err.Error(), "investigate") {
			t.Errorf("error should list defined presets: %v", err)
		}
	})
	t.Run("no preset available returns nil", func(t *testing.T) {
		p, rem, err := ResolveActiveRiffPreset([]string{"ship"}, "ship", "", nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p != nil {
			t.Errorf("preset = %#v, want nil", p)
		}
		if !reflect.DeepEqual(rem, []string{"ship"}) {
			t.Errorf("remaining = %v", rem)
		}
	})
}

// TestResolveEffectiveSpec covers pane/layout/passthrough resolution rules.
func TestResolveEffectiveSpec(t *testing.T) {
	t.Run("preset pane used when no CLI panes", func(t *testing.T) {
		preset := &RiffPreset{Name: "incognito", Skill: "/fab-incognito"}
		spec, err := ResolveEffectiveSpec(nil, false, "auto", 1, preset, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		want := []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-incognito"}}
		if !reflect.DeepEqual(spec.Panes, want) {
			t.Errorf("panes = %#v, want %#v", spec.Panes, want)
		}
	})
	t.Run("CLI panes replace preset panes", func(t *testing.T) {
		preset := &RiffPreset{Name: "incognito", Skill: "/fab-incognito"}
		cli := []PaneSpec{{Kind: PaneKindSkill, Value: "/review"}}
		spec, err := ResolveEffectiveSpec(cli, false, "auto", 1, preset, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if len(spec.Panes) != 1 || spec.Panes[0].Value != "/review" {
			t.Errorf("panes = %#v, want 1 review pane", spec.Panes)
		}
	})
	t.Run("explicit CLI layout wins", func(t *testing.T) {
		cli := []PaneSpec{
			{Kind: PaneKindSkill, Value: "/a"},
			{Kind: PaneKindCmd, Value: "x"},
		}
		spec, err := ResolveEffectiveSpec(cli, true, "even-vertical", 1, nil, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if spec.Layout != "even-vertical" {
			t.Errorf("layout = %q, want even-vertical", spec.Layout)
		}
	})
	t.Run("explicit --layout auto resolves auto-by-count", func(t *testing.T) {
		cli := []PaneSpec{
			{Kind: PaneKindSkill, Value: "/a"},
			{Kind: PaneKindCmd, Value: "x"},
		}
		spec, err := ResolveEffectiveSpec(cli, true, "auto", 1, nil, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if spec.Layout != "even-horizontal" {
			t.Errorf("layout = %q, want even-horizontal (auto for 2 panes)", spec.Layout)
		}
	})
	t.Run("single-pane window suppresses layout regardless of source", func(t *testing.T) {
		cli := []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-fff"}}
		spec, err := ResolveEffectiveSpec(cli, true, "main-horizontal", 1, nil, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if spec.Layout != "" {
			t.Errorf("layout = %q, want empty (1-pane suppression)", spec.Layout)
		}
	})
	t.Run("preset with empty skill yields one bare pane and empty layout", func(t *testing.T) {
		preset := &RiffPreset{Name: "blank", Skill: ""}
		spec, err := ResolveEffectiveSpec(nil, false, "auto", 1, preset, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		want := []PaneSpec{{Kind: PaneKindSkill, Value: ""}}
		if !reflect.DeepEqual(spec.Panes, want) {
			t.Errorf("panes = %#v, want %#v (one bare skill pane)", spec.Panes, want)
		}
		if spec.Layout != "" {
			t.Errorf("layout = %q, want empty", spec.Layout)
		}
	})
	t.Run("passthrough is exactly the user's -- args", func(t *testing.T) {
		preset := &RiffPreset{Name: "blank", Skill: ""}
		spec, err := ResolveEffectiveSpec(nil, false, "auto", 1, preset, []string{"--base", "main", "--reuse"})
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		want := []string{"--base", "main", "--reuse"}
		if !reflect.DeepEqual(spec.Passthrough, want) {
			t.Errorf("passthrough = %v, want %v", spec.Passthrough, want)
		}
	})
	t.Run("no panes anywhere defaults to single /fab-discuss pane", func(t *testing.T) {
		spec, err := ResolveEffectiveSpec(nil, false, "auto", 1, nil, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		want := []PaneSpec{{Kind: PaneKindSkill, Value: DefaultRiffSkill}}
		if !reflect.DeepEqual(spec.Panes, want) {
			t.Errorf("panes = %#v, want %#v", spec.Panes, want)
		}
	})
	t.Run("count respects CLI value", func(t *testing.T) {
		spec, err := ResolveEffectiveSpec(nil, false, "auto", 5, nil, nil)
		if err != nil {
			t.Fatalf("err: %v", err)
		}
		if spec.Count != 5 {
			t.Errorf("count = %d, want 5", spec.Count)
		}
	})
}

// TestApplySkillPrefix covers the spec-finalization normalization: every skill
// pane's non-empty value is rendered through the prefix exactly once, cmd panes
// and bare skill panes are untouched, an empty prefix is the identity, and the
// input spec's slice is never mutated (copy-on-write).
func TestApplySkillPrefix(t *testing.T) {
	cases := []struct {
		name   string
		prefix string
		panes  []PaneSpec
		want   []PaneSpec
	}{
		{
			name:   "codex prefix renders every skill pane",
			prefix: "$",
			panes: []PaneSpec{
				{Kind: PaneKindSkill, Value: "/fab-discuss"},
				{Kind: PaneKindCmd, Value: "just dev"},
				{Kind: PaneKindSkill, Value: "/fab-continue finish it"},
			},
			want: []PaneSpec{
				{Kind: PaneKindSkill, Value: "$fab-discuss"},
				{Kind: PaneKindCmd, Value: "just dev"},
				{Kind: PaneKindSkill, Value: "$fab-continue finish it"},
			},
		},
		{
			name:   "prose tasks and bare skill panes pass through",
			prefix: "$",
			panes: []PaneSpec{
				{Kind: PaneKindSkill, Value: "fix the bug in X"},
				{Kind: PaneKindSkill, Value: ""},
			},
			want: []PaneSpec{
				{Kind: PaneKindSkill, Value: "fix the bug in X"},
				{Kind: PaneKindSkill, Value: ""},
			},
		},
		{
			name:   "empty prefix is the identity",
			prefix: "",
			panes:  []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-discuss"}},
			want:   []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-discuss"}},
		},
		{
			name:   "slash prefix is byte-identical",
			prefix: "/",
			panes: []PaneSpec{
				{Kind: PaneKindSkill, Value: "/fab-discuss"},
				{Kind: PaneKindCmd, Value: "htop"},
			},
			want: []PaneSpec{
				{Kind: PaneKindSkill, Value: "/fab-discuss"},
				{Kind: PaneKindCmd, Value: "htop"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := EffectiveSpec{SkillPrefix: tc.prefix, Panes: tc.panes}
			orig := append([]PaneSpec(nil), tc.panes...)
			got := ApplySkillPrefix(spec)
			if !reflect.DeepEqual(got.Panes, tc.want) {
				t.Errorf("ApplySkillPrefix() panes = %#v, want %#v", got.Panes, tc.want)
			}
			if !reflect.DeepEqual(spec.Panes, orig) {
				t.Errorf("input spec mutated: %#v (was %#v)", spec.Panes, orig)
			}
		})
	}
}

// TestComposePanes covers the endpoint's (task, preset) → CLI-pane mapping — in
// particular the blank-agent-vs-/fab-discuss distinction the CLI default does
// NOT share. A nil result means "defer to preset/default"; a non-nil result
// means "these panes replace the preset's".
func TestComposePanes(t *testing.T) {
	preset := &RiffPreset{Name: "incognito", Skill: "/fab-incognito"}
	barePreset := &RiffPreset{Name: "blank", Skill: ""}

	cases := []struct {
		name   string
		task   string
		preset *RiffPreset
		want   []PaneSpec
	}{
		{
			name: "task only → single task skill pane",
			task: "fix the bug",
			want: []PaneSpec{{Kind: PaneKindSkill, Value: "fix the bug"}},
		},
		{
			name:   "task + preset → task pane replaces the preset's pane",
			task:   "ship it",
			preset: preset,
			want:   []PaneSpec{{Kind: PaneKindSkill, Value: "ship it"}},
		},
		{
			name:   "empty task + preset → nil (defer to the preset's pane)",
			task:   "",
			preset: preset,
			want:   nil,
		},
		{
			name:   "empty task + bare preset → nil (defer to the preset's bare pane)",
			task:   "",
			preset: barePreset,
			want:   nil,
		},
		{
			name: "empty task + no preset → single BARE skill pane (blank agent, NOT /fab-discuss)",
			task: "",
			want: []PaneSpec{{Kind: PaneKindSkill, Value: ""}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := composePanes(tc.task, tc.preset)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("composePanes(%q, %v) = %#v, want %#v", tc.task, tc.preset, got, tc.want)
			}
			// Guard the blank-agent invariant explicitly: the endpoint's default
			// pane must never be the CLI's /fab-discuss fallback.
			for _, p := range got {
				if p.Value == DefaultRiffSkill {
					t.Errorf("composePanes must not emit the CLI /fab-discuss default; got %#v", got)
				}
			}
		})
	}
}

// TestBuildSpawnArgvs exercises the pure argv-construction helper. select-pane
// is no longer emitted by buildSpawnArgvs — it is constructed at runtime by the
// caller from the captured pane id. The server prefix is NOT included
// here either (tmuxArgv adds it at exec time).
func TestBuildSpawnArgvs(t *testing.T) {
	worktree := "/tmp/wt/alpha"
	name := "riff-alpha"
	launcher := "claude"

	t.Run("single skill pane (auto layout → no select-layout)", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes:    []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-discuss"}},
			Layout:   "",
			Launcher: launcher,
			Provider: "claude",
		}
		got := buildSpawnArgvs(worktree, name, spec)
		if len(got) != 1 {
			t.Fatalf("got %d argvs, want 1 (new-window only)", len(got))
		}
		if got[0][0] != "new-window" {
			t.Errorf("argv[0][0] = %q, want new-window", got[0][0])
		}
		for _, argv := range got {
			if argv[0] == "select-pane" {
				t.Errorf("buildSpawnArgvs unexpectedly returned a select-pane row: %v", argv)
			}
		}
	})

	t.Run("2 panes (skill + cmd) with auto → even-horizontal", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes: []PaneSpec{
				{Kind: PaneKindSkill, Value: "/a"},
				{Kind: PaneKindCmd, Value: "just dev"},
			},
			Layout:   "even-horizontal",
			Launcher: launcher,
			Provider: "claude",
		}
		got := buildSpawnArgvs(worktree, name, spec)
		if len(got) != 3 {
			t.Fatalf("got %d argvs, want 3 (new-window + split-window + select-layout)", len(got))
		}
		if got[0][0] != "new-window" {
			t.Errorf("argv[0][0] = %q, want new-window", got[0][0])
		}
		if got[1][0] != "split-window" {
			t.Errorf("argv[1][0] = %q, want split-window", got[1][0])
		}
		if got[2][0] != "select-layout" || got[2][len(got[2])-1] != "even-horizontal" {
			t.Errorf("select-layout argv = %v", got[2])
		}
		cmdShell := got[1][len(got[1])-1]
		if !strings.Contains(cmdShell, "just dev") {
			t.Errorf("split-window shell string missing 'just dev': %q", cmdShell)
		}
		if strings.Contains(cmdShell, "${SHELL:-/bin/sh} -i -c") {
			t.Errorf("split-window cmd pane should NOT have interactive wrap: %q", cmdShell)
		}
	})

	t.Run("4 panes interleaved with tiled", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes: []PaneSpec{
				{Kind: PaneKindCmd, Value: ""},
				{Kind: PaneKindSkill, Value: "/fab-discuss"},
				{Kind: PaneKindCmd, Value: "htop"},
				{Kind: PaneKindSkill, Value: ""},
			},
			Layout:   "tiled",
			Launcher: launcher,
			Provider: "claude",
		}
		got := buildSpawnArgvs(worktree, name, spec)
		if len(got) != 5 {
			t.Fatalf("got %d argvs, want 5", len(got))
		}
		pane0 := got[0][len(got[0])-1]
		if !strings.Contains(pane0, `exec "${SHELL:-/bin/sh}"`) {
			t.Errorf("pane 0 bare-cmd shell string = %q", pane0)
		}
		pane3 := got[3][len(got[3])-1]
		if !strings.Contains(pane3, "${SHELL:-/bin/sh} -i -c 'claude\nexit'") {
			t.Errorf("pane 3 bare-skill shell missing interactive wrap around bare launcher: %q", pane3)
		}
	})

	t.Run("bare --skill alone", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes:    []PaneSpec{{Kind: PaneKindSkill, Value: ""}},
			Layout:   "",
			Launcher: launcher,
			Provider: "claude",
		}
		got := buildSpawnArgvs(worktree, name, spec)
		if len(got) != 1 {
			t.Fatalf("got %d argvs, want 1", len(got))
		}
		shell := got[0][len(got[0])-1]
		if strings.Contains(shell, "claude '") {
			t.Errorf("bare --skill should NOT produce claude '<arg>': %q", shell)
		}
	})

	t.Run("bare --cmd alone", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes:    []PaneSpec{{Kind: PaneKindCmd, Value: ""}},
			Layout:   "",
			Launcher: launcher,
			Provider: "claude",
		}
		got := buildSpawnArgvs(worktree, name, spec)
		if len(got) != 1 {
			t.Fatalf("got %d argvs, want 1", len(got))
		}
		shell := got[0][len(got[0])-1]
		if shell != `exec "${SHELL:-/bin/sh}"` {
			t.Errorf("bare --cmd shell = %q, want the exec-only form", shell)
		}
	})

	t.Run("daemon path (session → -t =<session>: on new-window, =<session>:<name> on split/layout)", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes: []PaneSpec{
				{Kind: PaneKindSkill, Value: "/a"},
				{Kind: PaneKindCmd, Value: "just dev"},
			},
			Layout:      "even-horizontal",
			Launcher:    launcher,
			Provider:    "claude",
			StartPrompt: StartPromptArgument,
			Session:     "work",
		}
		got := buildSpawnArgvs(worktree, name, spec)
		if len(got) != 3 {
			t.Fatalf("got %d argvs, want 3 (new-window + split-window + select-layout)", len(got))
		}
		// new-window carries `-t =work:` (exact-session form) so the window lands in the requested session.
		wantNewWindow := []string{
			"new-window",
			"-t", "=work:",
			"-n", name,
			"-c", worktree,
			paneShellString(spec, spec.Panes[0]),
		}
		if !reflect.DeepEqual(got[0], wantNewWindow) {
			t.Errorf("new-window argv =\n  %#v\nwant\n  %#v", got[0], wantNewWindow)
		}
		// A prompt flag on the resolved start command reaches EVERY skill pane,
		// not just pane 0 (agy/opencode-style flag delivery).
		flagged := spec
		flagged.StartPrompt = StartPrompt("--prompt")
		flagged.Panes = []PaneSpec{
			{Kind: PaneKindSkill, Value: "/a"},
			{Kind: PaneKindSkill, Value: "/b"},
		}
		if got := buildSpawnArgvs(worktree, name, flagged); !strings.Contains(strings.Join(got[1], " "), "--prompt") {
			t.Errorf("a flagged start prompt did not reach the split skill pane: %v", got[1])
		}
		// split-window + select-layout target the session-scoped window `=work:<name>`.
		wantSplit := []string{
			"split-window",
			"-h",
			"-t", "=work:" + name,
			"-c", worktree,
			paneShellString(spec, spec.Panes[1]),
		}
		if !reflect.DeepEqual(got[1], wantSplit) {
			t.Errorf("split-window argv =\n  %#v\nwant\n  %#v", got[1], wantSplit)
		}
		wantLayout := []string{"select-layout", "-t", "=work:" + name, "even-horizontal"}
		if !reflect.DeepEqual(got[2], wantLayout) {
			t.Errorf("select-layout argv =\n  %#v\nwant\n  %#v", got[2], wantLayout)
		}
	})
}

// TestPlanFanOutRollback exercises the pure rollback-plan builder.
func TestPlanFanOutRollback(t *testing.T) {
	t.Run("all succeeded except index 1", func(t *testing.T) {
		results := []fanOutResult{
			{Index: 0, WorktreePath: "/tmp/wt/a", WindowName: "riff-a", Err: nil},
			{Index: 1, WorktreePath: "", WindowName: "", Err: errTestFail},
			{Index: 2, WorktreePath: "/tmp/wt/c", WindowName: "riff-c", Err: nil},
		}
		plan := planFanOutRollback(results, 1)
		if !reflect.DeepEqual(plan.Worktrees, []string{"a", "c"}) {
			t.Errorf("worktrees = %v, want [a c]", plan.Worktrees)
		}
		if !reflect.DeepEqual(plan.Windows, []string{"riff-a", "riff-c"}) {
			t.Errorf("windows = %v, want [riff-a riff-c]", plan.Windows)
		}
	})
	t.Run("partial success — worktree created but window failed", func(t *testing.T) {
		results := []fanOutResult{
			{Index: 0, WorktreePath: "/tmp/wt/a", WindowName: "riff-a", Err: nil},
			{Index: 1, WorktreePath: "/tmp/wt/b", WindowName: "", Err: errTestFail},
		}
		plan := planFanOutRollback(results, 1)
		if !reflect.DeepEqual(plan.Worktrees, []string{"a"}) {
			t.Errorf("worktrees = %v, want [a] (index 1's partial worktree excluded)", plan.Worktrees)
		}
		if !reflect.DeepEqual(plan.Windows, []string{"riff-a"}) {
			t.Errorf("windows = %v, want [riff-a]", plan.Windows)
		}
	})
	t.Run("no failures — plan includes all (caller shouldn't invoke)", func(t *testing.T) {
		results := []fanOutResult{
			{Index: 0, WorktreePath: "/tmp/wt/a", WindowName: "riff-a", Err: nil},
		}
		plan := planFanOutRollback(results, -1)
		if len(plan.Worktrees) != 1 || plan.Worktrees[0] != "a" {
			t.Errorf("worktrees = %v", plan.Worktrees)
		}
	})
}

var errTestFail = &ExitCodeError{Code: ExitSubprocess, Msg: "test"}

// stubLoadRiffPresets points the preset-source seam at a fixed table for the
// test's duration, so Spawn's preset resolution never touches the config root.
func stubLoadRiffPresets(t *testing.T, presets []settings.RiffPreset) {
	t.Helper()
	orig := loadRiffPresets
	loadRiffPresets = func() []settings.RiffPreset { return presets }
	t.Cleanup(func() { loadRiffPresets = orig })
}

// TestSpawn_PresetFromSettings covers Spawn's settings-backed preset resolution:
// the blank built-in composes a launcher-only shell string (no positional, no
// typed delivery), the incognito built-in renders /fab-incognito through
// ApplySkillPrefix, a user addition resolves through the same seam, and an
// unknown name is a ValidationErr listing the defined names.
func TestSpawn_PresetFromSettings(t *testing.T) {
	userPresets := append(append([]settings.RiffPreset{}, settings.BuiltinRiffPresets...),
		settings.RiffPreset{Name: "review", Skill: "/code-review high"})

	setup := func(t *testing.T) (repoRoot, newWindowLog string) {
		t.Helper()
		dir := t.TempDir()
		repoRoot = filepath.Join(t.TempDir(), "my-checkout")
		if err := os.MkdirAll(repoRoot, 0o755); err != nil {
			t.Fatalf("mkdir repoRoot: %v", err)
		}
		newWindowLog = filepath.Join(dir, "new-window.log")
		testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
		testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{Start: strings.Fields("claude"), StartPrompt: "argument"}})
		t.Setenv("PATH", dir)
		stubLoadRiffPresets(t, userPresets)
		return repoRoot, newWindowLog
	}

	t.Run("blank built-in spawns the bare launcher", func(t *testing.T) {
		repoRoot, newWindowLog := setup(t)
		_, err := Spawn(context.Background(), Options{RepoRoot: repoRoot, Where: "checkout", RiffPreset: "blank"})
		if err != nil {
			t.Fatalf("Spawn(blank) error: %v", err)
		}
		logged, readErr := os.ReadFile(newWindowLog)
		if readErr != nil {
			t.Fatalf("read new-window log: %v", readErr)
		}
		if !strings.Contains(string(logged), "-i -c 'gig start session --\nexit'") {
			t.Errorf("blank shell string = %q, want the bare launcher wrap", string(logged))
		}
		if strings.Contains(string(logged), "gig start session -- '\\''") {
			t.Errorf("blank shell string carries a quoted positional: %q", string(logged))
		}
	})

	t.Run("incognito built-in renders /fab-incognito", func(t *testing.T) {
		repoRoot, newWindowLog := setup(t)
		_, err := Spawn(context.Background(), Options{RepoRoot: repoRoot, Where: "checkout", RiffPreset: "incognito"})
		if err != nil {
			t.Fatalf("Spawn(incognito) error: %v", err)
		}
		logged, readErr := os.ReadFile(newWindowLog)
		if readErr != nil {
			t.Fatalf("read new-window log: %v", readErr)
		}
		if !strings.Contains(string(logged), `gig start session -- '\''/fab-incognito'\''`) {
			t.Errorf("incognito shell string missing the quoted skill positional: %q", string(logged))
		}
	})

	t.Run("user addition resolves through the same seam", func(t *testing.T) {
		repoRoot, newWindowLog := setup(t)
		_, err := Spawn(context.Background(), Options{RepoRoot: repoRoot, Where: "checkout", RiffPreset: "review"})
		if err != nil {
			t.Fatalf("Spawn(review) error: %v", err)
		}
		logged, readErr := os.ReadFile(newWindowLog)
		if readErr != nil {
			t.Fatalf("read new-window log: %v", readErr)
		}
		if !strings.Contains(string(logged), "/code-review high") {
			t.Errorf("review shell string missing the user skill: %q", string(logged))
		}
	})

	t.Run("unknown preset is a ValidationErr listing the defined names", func(t *testing.T) {
		repoRoot, _ := setup(t)
		_, err := Spawn(context.Background(), Options{RepoRoot: repoRoot, Where: "checkout", RiffPreset: "nope"})
		var ec *ExitCodeError
		if !errors.As(err, &ec) || ec.Code != ExitValidation {
			t.Fatalf("Spawn(nope) error = %v, want an ExitValidation ExitCodeError", err)
		}
		if !strings.Contains(ec.Msg, `unknown riff preset "nope" (defined: blank, discuss, incognito, review)`) {
			t.Errorf("error message = %q, want the sorted defined-names list", ec.Msg)
		}
	})
}

// TestParsePaneID covers the trimmed-single-line parse rule for the stdout of
// `tmux new-window -P -F '#{pane_id}'`. Pure.
func TestParsePaneID(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		want      string
		wantError bool
	}{
		{name: "typical pane id with newline", in: "%87\n", want: "%87"},
		{name: "leading and trailing whitespace", in: "  %12  \n", want: "%12"},
		{name: "no trailing newline", in: "%3", want: "%3"},
		{name: "tabs trimmed", in: "\t%99\t\n", want: "%99"},
		{name: "empty input errors", in: "", wantError: true},
		{name: "whitespace-only input errors", in: "   \n\t", wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePaneID(tc.in)
			if tc.wantError {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("parsePaneID(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestBuildNewWindowCaptureArgs asserts the argv shape passed to
// `tmux new-window -P -F '#{pane_id}' …` for the first-pane capture step. Pure.
func TestBuildNewWindowCaptureArgs(t *testing.T) {
	shell := `${SHELL:-/bin/sh} -i -c 'claude '\''/fab-discuss'\''` + "\nexit'; exec \"${SHELL:-/bin/sh}\""

	t.Run("CLI path (empty session → no -t target)", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes:       []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-discuss"}},
			Layout:      "",
			Launcher:    "claude",
			Provider:    "claude",
			StartPrompt: StartPromptArgument,
		}
		got := buildNewWindowCaptureArgs("/tmp/wt/alpha", "riff-alpha", spec)
		want := []string{
			"new-window",
			"-P",
			"-F", "#{pane_id}",
			"-n", "riff-alpha",
			"-c", "/tmp/wt/alpha",
			shell,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("buildNewWindowCaptureArgs =\n  %#v\nwant\n  %#v", got, want)
		}
	})

	t.Run("daemon path (session → -t =<session>: creates window in it)", func(t *testing.T) {
		spec := EffectiveSpec{
			Panes:       []PaneSpec{{Kind: PaneKindSkill, Value: "/fab-discuss"}},
			Layout:      "",
			Launcher:    "claude",
			Provider:    "claude",
			StartPrompt: StartPromptArgument,
			Session:     "work",
		}
		got := buildNewWindowCaptureArgs("/tmp/wt/alpha", "riff-alpha", spec)
		want := []string{
			"new-window",
			"-P",
			"-F", "#{pane_id}",
			"-t", "=work:",
			"-n", "riff-alpha",
			"-c", "/tmp/wt/alpha",
			shell,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("buildNewWindowCaptureArgs =\n  %#v\nwant\n  %#v", got, want)
		}
	})
}

// TestBuildWtDeleteArgs asserts the argv shape for the rollback `wt delete`
// subprocess: `--non-interactive` present, name positional, no deprecated
// `--worktree-name`.
func TestBuildWtDeleteArgs(t *testing.T) {
	got := buildWtDeleteArgs("pacing-canyon")
	want := []string{"delete", "--non-interactive", "pacing-canyon"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildWtDeleteArgs(%q) = %v, want %v", "pacing-canyon", got, want)
	}
	for _, tok := range got {
		if tok == "--worktree-name" {
			t.Errorf("argv must not contain deprecated --worktree-name flag: %v", got)
		}
	}
	hasNonInteractive := false
	for _, tok := range got {
		if tok == "--non-interactive" {
			hasNonInteractive = true
			break
		}
	}
	if !hasNonInteractive {
		t.Errorf("argv must contain --non-interactive: %v", got)
	}
}

// TestTmuxArgv asserts the server-prefix seam: an empty server label adds no
// `-L` prefix (CLI path, targeting via restored $TMUX), a non-empty label
// prepends `-L <server>` (daemon path).
func TestTmuxArgv(t *testing.T) {
	t.Run("empty server → no prefix", func(t *testing.T) {
		got := tmuxArgv(EffectiveSpec{Server: ""}, "list-windows", "-F", "#W")
		want := []string{"list-windows", "-F", "#W"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("tmuxArgv(empty) = %v, want %v", got, want)
		}
	})
	t.Run("non-empty server → -L prefix", func(t *testing.T) {
		got := tmuxArgv(EffectiveSpec{Server: "myserver"}, "list-windows")
		want := []string{"-L", "myserver", "list-windows"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("tmuxArgv(myserver) = %v, want %v", got, want)
		}
	})
}

// stubTmuxWithPanesScript extends stubTmuxScript with a list-panes answer so
// the receipt's pane collection can be pinned (pane 0 first).
func stubTmuxWithPanesScript(newWindowLog, panes string) string {
	return "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  list-windows) exit 0 ;;\n" +
		"  new-window) printf '%s\\n' \"$*\" >> " + newWindowLog + "; echo '%20' ;;\n" +
		"  select-pane) exit 0 ;;\n" +
		"  display-message) echo '@9' ;;\n" +
		"  list-panes) printf '%s\\n' " + panes + " ;;\n" +
		"  *) exit 0 ;;\n" +
		"esac\n"
}

// TestRunReceiptCountOne: a count-1 Run returns one SpawnReceipt carrying the
// resolved window id/name, the full pane list (pane 0 first), the worktree
// path, and the branch from wt's receipt.
func TestRunReceiptCountOne(t *testing.T) {
	dir := t.TempDir()
	worktree := t.TempDir()
	newWindowLog := filepath.Join(dir, "new-window.log")

	testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", ""))
	testutil.WriteStub(t, dir, "tmux", stubTmuxWithPanesScript(newWindowLog, "'%20' '%21'"))
	t.Setenv("PATH", dir)
	stubDeliverTask(t, func(int) error { return nil })

	spec := EffectiveSpec{
		Count:    1,
		Panes:    []PaneSpec{{Kind: PaneKindSkill, Value: "do X"}},
		Launcher: "kimi --auto",
		RepoRoot: t.TempDir(),
	}
	receipts, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if len(receipts) != 1 {
		t.Fatalf("receipts = %d, want 1", len(receipts))
	}
	r := receipts[0]
	if r.WindowID != "@9" || r.WindowName != "riff-"+filepath.Base(worktree) {
		t.Errorf("receipt window = %q/%q, want @9/riff-%s", r.WindowID, r.WindowName, filepath.Base(worktree))
	}
	if len(r.PaneIDs) != 2 || r.PaneIDs[0] != "%20" || r.PaneIDs[1] != "%21" {
		t.Errorf("panes = %v, want [%%20 %%21] (pane 0 first)", r.PaneIDs)
	}
	if r.WorktreePath != worktree || r.Branch != filepath.Base(worktree) {
		t.Errorf("worktree/branch = %q/%q, want %q/%s", r.WorktreePath, r.Branch, worktree, filepath.Base(worktree))
	}
}

// TestRunReceiptDegraded: a failed list-panes leaves the captured pane-0 id
// and does not fail the spawn.
func TestRunReceiptDegraded(t *testing.T) {
	dir := t.TempDir()
	worktree := t.TempDir()
	newWindowLog := filepath.Join(dir, "new-window.log")

	testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", ""))
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n"+
		"case \"$1\" in\n"+
		"  list-windows) exit 0 ;;\n"+
		"  new-window) printf '%s\\n' \"$*\" >> "+newWindowLog+"; echo '%20' ;;\n"+
		"  select-pane) exit 0 ;;\n"+
		"  display-message) echo '@9' ;;\n"+
		"  list-panes) exit 1 ;;\n"+
		"  *) exit 0 ;;\n"+
		"esac\n")
	t.Setenv("PATH", dir)
	stubDeliverTask(t, func(int) error { return nil })

	spec := EffectiveSpec{
		Count:    1,
		Panes:    []PaneSpec{{Kind: PaneKindSkill, Value: "do X"}},
		Launcher: "kimi --auto",
		RepoRoot: t.TempDir(),
	}
	receipts, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("Run() = %v, want nil (a pane-list failure never fails the spawn)", err)
	}
	r := receipts[0]
	if len(r.PaneIDs) != 1 || r.PaneIDs[0] != "%20" {
		t.Errorf("panes = %v, want the degraded [%%20]", r.PaneIDs)
	}
}

// TestRunReceiptFanOutOrder: a count-2 fan-out returns one receipt per window
// in index order.
func TestRunReceiptFanOutOrder(t *testing.T) {
	dir := t.TempDir()
	worktree := t.TempDir()
	newWindowLog := filepath.Join(dir, "new-window.log")

	testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", ""))
	testutil.WriteStub(t, dir, "tmux", stubTmuxWithPanesScript(newWindowLog, "'%20'"))
	t.Setenv("PATH", dir)
	stubDeliverTask(t, func(int) error { return nil })

	spec := EffectiveSpec{
		Count:    2,
		Panes:    []PaneSpec{{Kind: PaneKindSkill, Value: "do X"}},
		Launcher: "kimi --auto",
		RepoRoot: t.TempDir(),
	}
	receipts, err := Run(context.Background(), spec)
	if err != nil {
		t.Fatalf("Run() = %v", err)
	}
	if len(receipts) != 2 {
		t.Fatalf("receipts = %d, want 2", len(receipts))
	}
	for i, r := range receipts {
		if r.WindowID != "@9" || r.WorktreePath != worktree || r.Branch != filepath.Base(worktree) {
			t.Errorf("receipt %d = %+v", i, r)
		}
	}
}

// TestWorktreeWindowRoot: a fork's repo-relative subdir roots the window inside
// the new worktree when that directory exists there, else the worktree root.
func TestWorktreeWindowRoot(t *testing.T) {
	wt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wt, "app", "backend"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ subdir, want string }{
		{"", wt},
		{".", wt},
		{filepath.Join("app", "backend"), filepath.Join(wt, "app", "backend")},
		{"untracked-only", wt},
	}
	for _, tc := range cases {
		if got := worktreeWindowRoot(wt, tc.subdir); got != tc.want {
			t.Errorf("worktreeWindowRoot(%q) = %q, want %q", tc.subdir, got, tc.want)
		}
	}
}

// TestSpawnRejectsNonLocalWorktreeSubdir: a subdir escaping the worktree is a
// validation error before any subprocess runs.
func TestSpawnRejectsNonLocalWorktreeSubdir(t *testing.T) {
	for _, subdir := range []string{"../elsewhere", "/abs/path"} {
		_, err := Spawn(context.Background(), Options{RepoRoot: t.TempDir(), WorktreeSubdir: subdir})
		var ece *ExitCodeError
		if !errors.As(err, &ece) || ece.Code != ExitValidation {
			t.Errorf("Spawn(subdir=%q) err = %v, want a validation ExitCodeError", subdir, err)
		}
	}
}

func TestSpawnObservedRecordsPaneBeforeLaterFailure(t *testing.T) {
	for _, failHook := range []bool{false, true} {
		t.Run(fmt.Sprint(failHook), func(t *testing.T) {
			dir := t.TempDir()
			root := t.TempDir()
			log := filepath.Join(dir, "new-window.log")
			script := strings.Replace(stubTmuxScript(log), "select-pane) exit 0", "select-pane) exit 1", 1)
			testutil.WriteStub(t, dir, "tmux", script)
			testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{Start: strings.Fields("claude")}})
			t.Setenv("PATH", dir)
			calls := 0
			_, err := SpawnObserved(context.Background(), Options{RepoRoot: root, Where: "checkout"}, nil, func(_ context.Context, w OpenedWindow) error {
				calls++
				if w.PaneID != "%1" || w.WindowID != "@7" || w.WorktreePath != root || w.Branch != "" || w.BaseSHA != "" {
					t.Fatalf("opened = %+v", w)
				}
				if _, err := os.Stat(log); err != nil {
					t.Fatal("callback before window creation")
				}
				if failHook {
					return fmt.Errorf("record failed")
				}
				return nil
			})
			if err == nil || calls != 1 {
				t.Fatalf("error = %v, callbacks = %d", err, calls)
			}
			if failHook && !strings.Contains(err.Error(), "record failed") {
				t.Fatal(err)
			}
		})
	}
}

func TestSpawn_PrepareFailureReportsRollbackFailure(t *testing.T) {
	dir := t.TempDir()
	worktree := filepath.Join(t.TempDir(), "swift-fox")
	if err := os.MkdirAll(worktree, 0755); err != nil {
		t.Fatal(err)
	}
	newWindowLog := filepath.Join(dir, "new-window.log")
	testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", `echo 'cannot delete worktree' >&2; exit 1`))
	testutil.WriteStub(t, dir, "tmux", stubTmuxScript(newWindowLog))
	testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{Start: strings.Fields("claude")}})
	t.Setenv("PATH", dir)
	_, err := SpawnPrepared(context.Background(), Options{RepoRoot: t.TempDir()}, func(context.Context, string) error { return fmt.Errorf("prepare failed") })
	if err == nil || !strings.Contains(err.Error(), "prepare failed") || !strings.Contains(err.Error(), "worktree rollback failed") {
		t.Fatalf("rollback failure hidden: %v", err)
	}
	if _, err := os.Stat(newWindowLog); !os.IsNotExist(err) {
		t.Fatal("failed preparation opened a window")
	}
}

func TestParseSpawnKind(t *testing.T) {
	cases := []struct {
		raw     string
		want    SpawnKind
		wantErr bool
	}{
		{"", SpawnKindAgent, false},
		{"agent", SpawnKindAgent, false},
		{"shell", SpawnKindShell, false},
		{"bogus", "", true},
	}
	for _, tc := range cases {
		got, err := ParseSpawnKind(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseSpawnKind(%q) err=%v, wantErr=%v", tc.raw, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseSpawnKind(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestBuildNewWindowCaptureArgs_Detached(t *testing.T) {
	spec := EffectiveSpec{
		Session:  "dev",
		Panes:    []PaneSpec{{Kind: PaneKindCmd, Value: ""}},
		Detached: true,
	}
	got := buildNewWindowCaptureArgs("/tmp/wt", "riff-wt", spec)
	want := []string{
		"new-window", "-P", "-F", "#{pane_id}", "-d",
		"-t", "=dev:", "-n", "riff-wt", "-c", "/tmp/wt",
		`exec "${SHELL:-/bin/sh}"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buildNewWindowCaptureArgs(detached) =\n  %#v\nwant\n  %#v", got, want)
	}
}

// TestSpawnShellKindSkipsGig verifies kind="shell" spawns a bare shell window
// even when gig is absent from PATH, and passes -d when Detached is true.
func TestSpawnShellKindSkipsGig(t *testing.T) {
	dir := t.TempDir()
	worktree := filepath.Join(t.TempDir(), "swift-fox")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	newWindowLog := filepath.Join(dir, "new-window.log")
	testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", ""))
	testutil.WriteStub(t, dir, "tmux", stubTmuxScriptServerLabel(newWindowLog))
	// Deliberately NO gig binary on PATH.
	t.Setenv("PATH", dir)

	res, err := Spawn(context.Background(), Options{
		Server:   "work",
		Session:  "dev",
		RepoRoot: t.TempDir(),
		Where:    "worktree",
		Kind:     SpawnKindShell,
		Detached: true,
	})
	if err != nil {
		t.Fatalf("Spawn shell failed without gig: %v", err)
	}
	if res.WindowID != "@7" || res.WorktreePath != worktree {
		t.Errorf("result = %+v, want WindowID=@7 WorktreePath=%q", res, worktree)
	}
	raw, err := os.ReadFile(newWindowLog)
	if err != nil {
		t.Fatalf("read new-window log: %v", err)
	}
	logged := string(raw)
	if !strings.Contains(logged, "-d") {
		t.Errorf("new-window args %q missing -d for detached", logged)
	}
	if !strings.Contains(logged, `exec "${SHELL:-/bin/sh}"`) {
		t.Errorf("new-window args %q missing bare shell command", logged)
	}
}

func TestSpawn_ChatSwitchCheckout(t *testing.T) {
	chat := "claude:" + testRef
	dir := t.TempDir()
	repoRoot := t.TempDir()
	newWindowLog := filepath.Join(dir, "new-window.log")
	wtCalled := filepath.Join(dir, "wt-called")
	testutil.WriteStub(t, dir, "wt", "#!/bin/sh\n: > "+wtCalled+"\nexit 1\n")
	testutil.WriteStub(t, dir, "tmux", stubTmuxScriptServerLabel(newWindowLog))
	testutil.WriteGig(t, dir, testutil.GigStub{
		Switch: map[string]testutil.GigSwitch{
			chat + "|codex": {
				Mode:        "canonical",
				CLI:         "codex",
				Argv:        []string{"codex", "resume", "9a12b3c4-0000-4000-8000-000000000002", "-m", "gpt-6.3-astra"},
				Env:         map[string]string{"FOO": "bar"},
				StartPrompt: "argument",
			},
		},
	})
	t.Setenv("PATH", dir)
	async := stubAsyncDelivery(t)

	res, err := Spawn(context.Background(), Options{
		Server:         "work",
		Session:        "dev",
		RepoRoot:       repoRoot,
		Where:          "checkout",
		Chat:           chat,
		ChatMode:       ChatSwitch,
		AgentPreset:    "codex",
		WindowNameBase: "feature-codex",
	})
	if err != nil {
		t.Fatalf("Spawn(switch checkout) error: %v", err)
	}
	if _, statErr := os.Stat(wtCalled); statErr == nil {
		t.Error("checkout switch invoked wt")
	}
	if res.TransferMode != TransferModeCanonical || res.TargetCLI != "codex" || res.WindowName != "feature-codex" {
		t.Errorf("Result = %+v", res)
	}
	if len(*async) != 0 {
		t.Errorf("canonical switch triggered typed delivery: %+v", *async)
	}
	raw, _ := os.ReadFile(newWindowLog)
	if !strings.Contains(string(raw), "env") || !strings.Contains(string(raw), "FOO=bar") || !strings.Contains(string(raw), "codex") {
		t.Errorf("new-window args missing prepared env/argv: %s", raw)
	}
}

func TestSpawn_ChatSwitchCheckoutFailureMakesZeroTmuxCalls(t *testing.T) {
	dir := t.TempDir()
	tmuxCalled := filepath.Join(dir, "tmux-called")
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n: > "+tmuxCalled+"\nexit 1\n")
	testutil.WriteGig(t, dir, testutil.GigStub{
		Switch: map[string]testutil.GigSwitch{
			"claude:" + testRef: {Exit: 1, Message: "preset missing"},
		},
	})
	t.Setenv("PATH", dir)

	_, err := Spawn(context.Background(), Options{
		Server:      "work",
		Session:     "dev",
		RepoRoot:    t.TempDir(),
		Where:       "checkout",
		Chat:        "claude:" + testRef,
		ChatMode:    ChatSwitch,
		AgentPreset: "codex",
	})
	var ece *ExitCodeError
	if !errors.As(err, &ece) || ece.Code != ExitValidation {
		t.Fatalf("err = %v, want ExitValidation", err)
	}
	if _, statErr := os.Stat(tmuxCalled); statErr == nil {
		t.Error("tmux was called despite PrepareChatSwitch failure")
	}
}

func TestSpawn_ChatSwitchWorktreeWithSubdirAndRollback(t *testing.T) {
	chat := "claude:" + testRef

	t.Run("worktree mode passes windowRoot (with subdir) as --cwd", func(t *testing.T) {
		dir := t.TempDir()
		worktree := filepath.Join(t.TempDir(), "wt-switch")
		subdir := filepath.Join("app", "backend")
		if err := os.MkdirAll(filepath.Join(worktree, subdir), 0o755); err != nil {
			t.Fatal(err)
		}
		newWindowLog := filepath.Join(dir, "new-window.log")
		testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", ""))
		testutil.WriteStub(t, dir, "tmux", stubTmuxScriptServerLabel(newWindowLog))
		gigLog := testutil.WriteGig(t, dir, testutil.GigStub{
			Switch: map[string]testutil.GigSwitch{
				chat + "|codex": {
					Mode: "canonical",
					CLI:  "codex",
					Argv: []string{"codex", "resume", "9a12b3c4-0000-4000-8000-000000000002"},
				},
			},
		})
		t.Setenv("PATH", dir)

		res, err := Spawn(context.Background(), Options{
			Server:         "work",
			Session:        "dev",
			RepoRoot:       t.TempDir(),
			Where:          "worktree",
			WorktreeSubdir: subdir,
			Chat:           chat,
			ChatMode:       ChatSwitch,
			AgentPreset:    "codex",
		})
		if err != nil {
			t.Fatalf("Spawn(switch worktree): %v", err)
		}
		if res.WorktreePath != worktree || res.TransferMode != TransferModeCanonical || res.TargetCLI != "codex" {
			t.Errorf("Result = %+v", res)
		}
		cs := testutil.ReadGigCalls(t, gigLog)
		wantCwd := filepath.Join(worktree, subdir)
		if len(cs) != 1 || !slices.Contains(cs[0].Argv, wantCwd) {
			t.Errorf("gig switch calls = %+v, want --cwd %q", cs, wantCwd)
		}
	})

	t.Run("worktree prepare failure rolls back worktree and preserves ExitCodeError", func(t *testing.T) {
		dir := t.TempDir()
		worktree := filepath.Join(t.TempDir(), "wt-rollback")
		if err := os.MkdirAll(worktree, 0o755); err != nil {
			t.Fatal(err)
		}
		wtDeleteLog := filepath.Join(dir, "wt-delete.log")
		tmuxCalled := filepath.Join(dir, "tmux-called")
		testutil.WriteStub(t, dir, "wt", wtStubScript(worktree, "", "printf '%s\\n' \"$*\" >> "+wtDeleteLog))
		testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n: > "+tmuxCalled+"\nexit 1\n")
		testutil.WriteGig(t, dir, testutil.GigStub{
			Switch: map[string]testutil.GigSwitch{
				chat + "|codex": {Exit: 1, Message: "switch refused"},
			},
		})
		t.Setenv("PATH", dir)

		res, err := Spawn(context.Background(), Options{
			Server:      "work",
			Session:     "dev",
			RepoRoot:    t.TempDir(),
			Where:       "worktree",
			Chat:        chat,
			ChatMode:    ChatSwitch,
			AgentPreset: "codex",
		})
		var ece *ExitCodeError
		if !errors.As(err, &ece) || ece.Code != ExitValidation {
			t.Fatalf("err = %v, want ExitValidation preserved across errors.Join", err)
		}
		if res.WorktreePath != worktree {
			t.Errorf("res.WorktreePath = %q, want %q", res.WorktreePath, worktree)
		}
		if _, statErr := os.Stat(tmuxCalled); statErr == nil {
			t.Error("tmux was called despite worktree switch failure")
		}
		delRaw, readErr := os.ReadFile(wtDeleteLog)
		if readErr != nil || !strings.Contains(string(delRaw), "delete --non-interactive wt-rollback") {
			t.Errorf("wt delete log = %q (err=%v), want rollback delete", string(delRaw), readErr)
		}
	})
}

func TestSpawn_ChatSwitchPromptDelivery(t *testing.T) {
	chat := "claude:" + testRef

	t.Run("kimi prompt mode with empty start_prompt triggers typed delivery", func(t *testing.T) {
		dir := t.TempDir()
		newWindowLog := filepath.Join(dir, "new-window.log")
		testutil.WriteStub(t, dir, "tmux", stubTmuxScriptServerLabel(newWindowLog))
		testutil.WriteGig(t, dir, testutil.GigStub{
			Switch: map[string]testutil.GigSwitch{
				chat + "|kimi": {
					Mode:        "prompt",
					CLI:         "kimi",
					Argv:        []string{"kimi", "--auto"},
					StartPrompt: "",
					Prompt:      "Read /tmp/transcript.md and continue.",
				},
			},
		})
		t.Setenv("PATH", dir)
		async := stubAsyncDelivery(t)

		res, err := Spawn(context.Background(), Options{
			Server:      "work",
			Session:     "dev",
			RepoRoot:    t.TempDir(),
			Where:       "checkout",
			Chat:        chat,
			ChatMode:    ChatSwitch,
			AgentPreset: "kimi",
		})
		if err != nil {
			t.Fatalf("Spawn(kimi switch): %v", err)
		}
		if res.TransferMode != TransferModePrompt || res.TargetCLI != "kimi" {
			t.Errorf("Result = %+v", res)
		}
		if len(*async) != 1 || (*async)[0].paneID != "%9" || (*async)[0].task != "Read /tmp/transcript.md and continue." {
			t.Fatalf("async deliveries = %+v, want one typed delivery with prompt", *async)
		}
		raw, _ := os.ReadFile(newWindowLog)
		if strings.Contains(string(raw), "Read /tmp/transcript.md") {
			t.Errorf("kimi pane 0 must launch bare, not embed prompt in argv: %s", raw)
		}
	})

	t.Run("opencode prompt mode with flag start_prompt skips typed delivery", func(t *testing.T) {
		dir := t.TempDir()
		newWindowLog := filepath.Join(dir, "new-window.log")
		testutil.WriteStub(t, dir, "tmux", stubTmuxScriptServerLabel(newWindowLog))
		testutil.WriteGig(t, dir, testutil.GigStub{
			Switch: map[string]testutil.GigSwitch{
				chat + "|opencode": {
					Mode:        "prompt",
					CLI:         "opencode",
					Argv:        []string{"opencode", "--auto", "--prompt", "Read /tmp/transcript.md"},
					StartPrompt: "flag:--prompt",
					Prompt:      "Read /tmp/transcript.md",
				},
			},
		})
		t.Setenv("PATH", dir)
		async := stubAsyncDelivery(t)

		res, err := Spawn(context.Background(), Options{
			Server:      "work",
			Session:     "dev",
			RepoRoot:    t.TempDir(),
			Where:       "checkout",
			Chat:        chat,
			ChatMode:    ChatSwitch,
			AgentPreset: "opencode",
		})
		if err != nil {
			t.Fatalf("Spawn(opencode switch): %v", err)
		}
		if res.TransferMode != TransferModePrompt || res.TargetCLI != "opencode" {
			t.Errorf("Result = %+v", res)
		}
		if len(*async) != 0 {
			t.Errorf("opencode must not trigger typed delivery (argv already carries --prompt): %+v", *async)
		}
	})

	t.Run("native ChatFork sets TransferModeFork and TargetCLI", func(t *testing.T) {
		dir := t.TempDir()
		newWindowLog := filepath.Join(dir, "new-window.log")
		testutil.WriteStub(t, dir, "tmux", stubTmuxScriptServerLabel(newWindowLog))
		testutil.WriteGig(t, dir, testutil.GigStub{})
		t.Setenv("PATH", dir)

		res, err := Spawn(context.Background(), Options{
			Server:   "work",
			Session:  "dev",
			RepoRoot: t.TempDir(),
			Where:    "checkout",
			Chat:     chat,
			ChatMode: ChatFork,
		})
		if err != nil {
			t.Fatalf("Spawn(fork): %v", err)
		}
		if res.TransferMode != TransferModeFork || res.TargetCLI != "claude" {
			t.Errorf("Result = %+v, want TransferMode=fork TargetCLI=claude", res)
		}
	})
}
