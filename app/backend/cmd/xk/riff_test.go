package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"hexokit/internal/config"
	"hexokit/internal/hosts"
	"hexokit/internal/riff"
	"hexokit/internal/settings"
	"hexokit/internal/testutil"
)

// These tests cover the CLI FRONTEND surface that stays in cmd/xk after the
// spawn engine was extracted to internal/riff (260713-sbk1): the repeatable
// pane-flag argv grammar (rewrite + paneFlag parsing), the --count flag, the
// post-rename --fan-out rejection, and --list-presets rendering. The engine's
// pure helpers (layout/spec/shell/launcher) are tested in internal/riff.

// chdir changes into dir and returns a restore function. Used by TestPrintPresets
// to run the ordered-read fallback path in a directory with no fab config.
func chdir(t *testing.T, dir string) func() {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", dir, err)
	}
	if err := os.Chdir(resolved); err != nil {
		t.Fatalf("Chdir(%q): %v", resolved, err)
	}
	return func() {
		if err := os.Chdir(orig); err != nil {
			t.Fatalf("Chdir(restore): %v", err)
		}
	}
}

// TestRewritePaneSpaceForm covers the argv pre-processor that translates
// `--skill VAL` / `--cmd VAL` into equals-form before cobra parses.
func TestRewritePaneSpaceForm(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "bare --cmd at end",
			in:   []string{"--cmd"},
			want: []string{"--cmd"},
		},
		{
			name: "space-form --cmd htop",
			in:   []string{"--cmd", "htop"},
			want: []string{"--cmd=htop"},
		},
		{
			name: "bare --cmd followed by another flag",
			in:   []string{"--cmd", "--skill", "/foo"},
			want: []string{"--cmd", "--skill=/foo"},
		},
		{
			name: "equals form preserved",
			in:   []string{"--cmd=htop"},
			want: []string{"--cmd=htop"},
		},
		{
			name: "interleaved",
			in:   []string{"--cmd", "--skill", "/fab-discuss", "--cmd", "htop", "--skill"},
			want: []string{"--cmd", "--skill=/fab-discuss", "--cmd=htop", "--skill"},
		},
		{
			name: "after -- separator tokens preserved verbatim",
			in:   []string{"--skill", "/foo", "--", "--cmd", "something"},
			want: []string{"--skill=/foo", "--", "--cmd", "something"},
		},
		{
			name: "unrelated flags untouched",
			in:   []string{"--layout", "tiled", "--count", "3"},
			want: []string{"--layout", "tiled", "--count", "3"},
		},
		{
			name: "next token is bare --",
			in:   []string{"--skill", "--", "foo"},
			want: []string{"--skill", "--", "foo"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := rewritePaneSpaceForm(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("rewritePaneSpaceForm(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestPaneFlagParsing exercises the full argv-rewrite + pflag.Parse round trip
// to assert that interleaved --skill/--cmd occurrences produce the correct
// ordered riff.PaneSpec slice.
func TestPaneFlagParsing(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want []riff.PaneSpec
	}{
		{
			name: "single bare skill",
			argv: []string{"--skill"},
			want: []riff.PaneSpec{{Kind: riff.PaneKindSkill, Value: ""}},
		},
		{
			name: "single skill with value",
			argv: []string{"--skill", "/fab-discuss"},
			want: []riff.PaneSpec{{Kind: riff.PaneKindSkill, Value: "/fab-discuss"}},
		},
		{
			name: "single cmd with equals",
			argv: []string{"--cmd=htop"},
			want: []riff.PaneSpec{{Kind: riff.PaneKindCmd, Value: "htop"}},
		},
		{
			name: "bare cmd followed by flag",
			argv: []string{"--cmd", "--skill", "/foo"},
			want: []riff.PaneSpec{
				{Kind: riff.PaneKindCmd, Value: ""},
				{Kind: riff.PaneKindSkill, Value: "/foo"},
			},
		},
		{
			name: "interleaved four-pane",
			argv: []string{"--cmd", "--skill", "/fab-discuss", "--cmd", "htop", "--skill"},
			want: []riff.PaneSpec{
				{Kind: riff.PaneKindCmd, Value: ""},
				{Kind: riff.PaneKindSkill, Value: "/fab-discuss"},
				{Kind: riff.PaneKindCmd, Value: "htop"},
				{Kind: riff.PaneKindSkill, Value: ""},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := []riff.PaneSpec{}
			skill := &paneFlag{kind: riff.PaneKindSkill, target: &got}
			cmd := &paneFlag{kind: riff.PaneKindCmd, target: &got}
			fs := freshPaneFlagSet(skill, cmd)
			rewritten := rewritePaneSpaceForm(tc.argv)
			if err := fs.Parse(rewritten); err != nil {
				t.Fatalf("Parse(%v): %v", rewritten, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("panes = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// freshPaneFlagSet sets up a standalone FlagSet with the two pane flags
// registered, so tests don't touch the package-level riffCmd state.
func freshPaneFlagSet(skill, cmd *paneFlag) *pflag.FlagSet {
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.SetInterspersed(false)
	fs.Var(skill, "skill", "")
	fs.Lookup("skill").NoOptDefVal = paneBareSentinel
	fs.Var(cmd, "cmd", "")
	fs.Lookup("cmd").NoOptDefVal = paneBareSentinel
	return fs
}

// TestPrintPresets covers the merged-list rendering (CLI-side): the built-in
// markers in canonical order, the overridden marker, a user addition without a
// marker, and the bare "" skill rendering.
func TestPrintPresets(t *testing.T) {
	t.Run("built-ins carry the marker in canonical order", func(t *testing.T) {
		var buf bytes.Buffer
		if err := printRiffPresets(settings.BuiltinRiffPresets, &buf); err != nil {
			t.Fatalf("err: %v", err)
		}
		want := `discuss: (built-in)
  panes:
    - skill: /fab-discuss

incognito: (built-in)
  panes:
    - skill: /fab-incognito

blank: (built-in)
  panes:
    - skill: ""
`
		if buf.String() != want {
			t.Errorf("output = %q, want %q", buf.String(), want)
		}
	})

	t.Run("overridden built-in and user addition", func(t *testing.T) {
		presets := append([]settings.RiffPreset{}, settings.BuiltinRiffPresets...)
		presets[2].Skill = "/fab-discuss" // blank overridden to a real skill
		presets = append(presets, settings.RiffPreset{Name: "review", Skill: "/code-review high"})
		var buf bytes.Buffer
		if err := printRiffPresets(presets, &buf); err != nil {
			t.Fatalf("err: %v", err)
		}
		out := buf.String()
		for _, want := range []string{
			"blank: (built-in, overridden)",
			"review:\n  panes:\n    - skill: /code-review high",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("output missing %q; got: %s", want, out)
			}
		}
		if strings.Contains(out, "review: (built-in)") {
			t.Errorf("user addition must not carry a built-in marker; got: %s", out)
		}
		if strings.Contains(out, "layout:") || strings.Contains(out, "wt_args:") {
			t.Errorf("output must not carry layout/wt_args lines; got: %s", out)
		}
	})

	t.Run("an empty config still lists the built-ins", func(t *testing.T) {
		t.Setenv("RK_CONFIG_DIR", t.TempDir())
		var buf bytes.Buffer
		if err := printRiffPresets(settings.LoadRiffPresets(), &buf); err != nil {
			t.Fatalf("err: %v", err)
		}
		for _, name := range []string{"discuss: (built-in)", "incognito: (built-in)", "blank: (built-in)"} {
			if !strings.Contains(buf.String(), name) {
				t.Errorf("output missing %q; got: %s", name, buf.String())
			}
		}
	})
}

// TestRiffCountShortForm verifies pflag's `-N` short-form parses into the same
// integer value that `--count` populates.
func TestRiffCountShortForm(t *testing.T) {
	cases := []struct {
		name string
		argv []string
		want int
	}{
		{name: "short form -N 3", argv: []string{"-N", "3"}, want: 3},
		{name: "long form --count 3", argv: []string{"--count", "3"}, want: 3},
		{name: "equals form --count=3", argv: []string{"--count=3"}, want: 3},
		{name: "default when omitted", argv: nil, want: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got int
			fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
			fs.IntVarP(&got, "count", "N", 1, "Spawn N worktree/window pairs in parallel (N >= 1)")
			if err := fs.Parse(tc.argv); err != nil {
				t.Fatalf("Parse(%v): %v", tc.argv, err)
			}
			if got != tc.want {
				t.Errorf("count = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestRiffFanOutFlagRejected asserts the post-rename hard-rename contract:
// `--fan-out` is no longer a registered flag.
func TestRiffFanOutFlagRejected(t *testing.T) {
	var count int
	fs := pflag.NewFlagSet("test", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVarP(&count, "count", "N", 1, "Spawn N worktree/window pairs in parallel (N >= 1)")
	err := fs.Parse([]string{"--fan-out", "2"})
	if err == nil {
		t.Fatalf("expected parse error for --fan-out, got nil")
	}
	if !strings.Contains(err.Error(), "fan-out") {
		t.Errorf("error message should reference 'fan-out': %v", err)
	}
}

// wtReceiptStub is a wt stand-in for the CLI tests: `--version` answers v0.1.8,
// `create` runs logCmd then prints the success receipt for worktree on branch
// feature-x.
func wtReceiptStub(worktree, logCmd string) string {
	doc := `{"ok":true,"result":{"path":"` + worktree + `","name":"swift-fox","branch":"feature-x","base_ref":null,"base_sha":null,"mode":"new","init":"ok"}}`
	return "#!/bin/sh\ncase \"$1\" in\n" +
		"  --version) echo 'wt version v0.1.8';;\n" +
		"  create) " + logCmd + "; printf '%s\\n' '" + doc + "';;\n" +
		"esac\n"
}

// riffTargetFixture wires the stub-binaries harness for the -L/--repo/--json
// path: wt/tmux/git/fab stubs on PATH (tmux logs its argv), a temp repo with a
// .git dir, and the riff flag vars reset on cleanup.
func riffTargetFixture(t *testing.T) (repoRoot, tmuxLog, wtLog string) {
	t.Helper()
	stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{}, false, "loom2", "")
	dir := t.TempDir()
	repoRoot = filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	worktree := filepath.Join(t.TempDir(), "swift-fox")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatalf("mkdir worktree: %v", err)
	}
	tmuxLog = filepath.Join(dir, "tmux.log")
	wtLog = filepath.Join(dir, "wt.log")
	testutil.WriteStub(t, dir, "wt", wtReceiptStub(worktree, `printf '%s\n' "$PWD" >> `+wtLog))
	// One call per log line: pane commands carry a newline (shellq.Interactive's
	// trailing exit), so it is folded to a space before logging. tr is named by
	// absolute path because PATH holds only the stub dir.
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\nprintf '%s\n' \"$(printf '%s' \"$*\" | /usr/bin/tr '\\n' ' ')\" >> "+tmuxLog+"\n"+
		"last=\"${!#}\"\n"+
		"case \" $* \" in\n"+
		"  *\" list-windows \"*) exit 0 ;;\n"+
		"esac\n"+
		"case \"$1\" in\n"+
		"  -L) shift 2 ;;\n"+
		"esac\n"+
		"case \"$1\" in\n"+
		"  list-windows) exit 0 ;;\n"+
		"  new-window) echo '%20' ;;\n"+
		"  select-pane) exit 0 ;;\n"+
		"  display-message) echo '@9' ;;\n"+
		"  list-panes) printf '%s\n' '%20' '%21' ;;\n"+
		"  *) exit 0 ;;\n"+
		"esac\n")
	// Match real claude's gig fact (start_prompt: "argument") so tests that
	// exercise targeting/receipts rather than typed post-boot delivery do not
	// block waiting on inject.DeliverWhenReady's readiness timeout against the
	// fake tmux stub.
	testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{StartPrompt: "argument"}})
	t.Setenv("PATH", dir)

	origServer, origSession, origRepo, origJSON := riffServerFlag, riffSessionFlag, riffRepoFlag, riffJSONFlag
	origSess := riffCurrentSessionFn
	riffCurrentSessionFn = func(_ context.Context, _ string) (string, error) { return "boot", nil }
	t.Cleanup(func() {
		riffServerFlag, riffSessionFlag, riffRepoFlag, riffJSONFlag = origServer, origSession, origRepo, origJSON
		riffCurrentSessionFn = origSess
	})
	return repoRoot, tmuxLog, wtLog
}

// TestRiffTargetingFlagsJSONReceipt pins the R10/R9 contract: with $TMUX
// unusable (the -L form), `rk riff -L scratch --repo <root> --json` skips the
// $TMUX precondition (wt on PATH still required — the stubs provide it),
// addresses every tmux call with -L scratch, runs wt create with Dir = the
// --repo root, and prints exactly one envelope whose windows[0] carries the
// spawned window's id, panes, worktree, and branch.
func TestRiffTargetingFlagsJSONReceipt(t *testing.T) {
	repoRoot, tmuxLog, wtLog := riffTargetFixture(t)
	riffServerFlag = "scratch"
	riffRepoFlag = repoRoot
	riffJSONFlag = true
	riffPaneSpecs = nil
	riffLayoutFlag = "auto"
	riffCountFlag = 1

	var stdout bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&stdout)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetContext(context.Background())

	if err := runRiff(cmd, nil, nil); err != nil {
		t.Fatalf("runRiff: %v", err)
	}

	var doc struct {
		OK     bool `json:"ok"`
		Result struct {
			Windows []struct {
				ID       string   `json:"id"`
				Name     string   `json:"name"`
				Server   string   `json:"server"`
				Panes    []string `json:"panes"`
				Worktree string   `json:"worktree"`
				Branch   string   `json:"branch"`
				URL      string   `json:"url"`
			} `json:"windows"`
		} `json:"result"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v (%q)", err, stdout.String())
	}
	if !doc.OK || len(doc.Result.Windows) != 1 {
		t.Fatalf("receipt = %q, want ok:true with one window", stdout.String())
	}
	w := doc.Result.Windows[0]
	if w.ID != "@9" || w.Server != "scratch" || w.Branch != "feature-x" || w.URL != "http://127.0.0.1:6123/scratch/9" {
		t.Errorf("window = %+v, want id @9, server scratch, branch feature-x, url http://127.0.0.1:6123/scratch/9", w)
	}
	if len(w.Panes) != 2 || w.Panes[0] != "%20" || w.Panes[1] != "%21" {
		t.Errorf("panes = %v, want [%%20 %%21]", w.Panes)
	}
	if !strings.HasSuffix(w.Worktree, "swift-fox") {
		t.Errorf("worktree = %q, want the wt-created path", w.Worktree)
	}

	tmuxData, err := os.ReadFile(tmuxLog)
	if err != nil {
		t.Fatalf("read tmux log: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(tmuxData)), "\n") {
		if !strings.HasPrefix(line, "-L scratch ") {
			t.Errorf("tmux call lacks the -L scratch prefix: %q", line)
		}
	}
	wtData, err := os.ReadFile(wtLog)
	if err != nil {
		t.Fatalf("read wt log: %v", err)
	}
	if got := strings.TrimSpace(string(wtData)); got != repoRoot {
		t.Errorf("wt create ran in %q, want the --repo root %q", got, repoRoot)
	}

	// Ready canonicalUrl from daemon health overrides localhost fallback in windows[].url.
	stubLocalSelfIdentity(t, "http://127.0.0.1:6123", hosts.HealthInfo{
		Status:       "ok",
		CanonicalURL: "https://hk-loom2.tail1234.ts.net",
	}, true, "loom2", "")
	stdout.Reset()
	if err := runRiff(cmd, nil, nil); err != nil {
		t.Fatalf("runRiff (canonical): %v", err)
	}
	doc.Result.Windows = nil
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &doc); err != nil {
		t.Fatalf("canonical stdout decode: %v (%q)", err, stdout.String())
	}
	if len(doc.Result.Windows) != 1 || doc.Result.Windows[0].URL != "https://hk-loom2.tail1234.ts.net/scratch/9" {
		t.Errorf("canonical windows = %+v, want url https://hk-loom2.tail1234.ts.net/scratch/9", doc.Result.Windows)
	}
}

// TestRiffCmdOnlySpawnNeedsNoGigFacts: a command-only riff launches shell
// panes and performs no agent delivery, so it must not require gig's facts —
// while a spawn with a skill pane (an agent launch) still stops with the
// install hint when gig is missing.
func TestRiffCmdOnlySpawnNeedsNoGigFacts(t *testing.T) {
	repoRoot, _, _ := riffTargetFixture(t)
	// Drop the stub gig: no gig on PATH at all.
	if err := os.Remove(filepath.Join(os.Getenv("PATH"), "gig")); err != nil {
		t.Fatalf("remove stub gig: %v", err)
	}
	stubNoGig(t)
	riffServerFlag = "scratch"
	riffRepoFlag = repoRoot
	riffLayoutFlag = "auto"
	riffCountFlag = 1
	riffRiffPresetFlag = ""
	riffJSONFlag = false
	t.Cleanup(func() { riffServerFlag, riffRepoFlag, riffJSONFlag = "", "", false })

	cmd := &cobra.Command{}
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetContext(context.Background())

	// A command-only spawn runs without gig's facts.
	riffPaneSpecs = []riff.PaneSpec{{Kind: riff.PaneKindCmd, Value: "true"}}
	if err := runRiff(cmd, nil, nil); err != nil {
		t.Fatalf("command-only riff without gig: %v", err)
	}

	// A spawn with an agent pane still stops with the install hint — the
	// agent resolution's, which runs before the delivery-facts load.
	riffPaneSpecs = []riff.PaneSpec{{Kind: riff.PaneKindSkill, Value: "/fab-discuss"}}
	err := runRiff(cmd, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "gig is required for starting an agent") {
		t.Fatalf("skill-pane riff without gig: err = %v, want the install hint", err)
	}
}

// TestRiffSessionFlagValidation: --session without the =S exact form and
// --repo naming a non-toplevel directory are usage errors (exit 2) before any
// subprocess.
func TestRiffSessionFlagValidation(t *testing.T) {
	repoRoot, _, _ := riffTargetFixture(t)

	bare := &cobra.Command{}
	bare.SetContext(context.Background())
	riffSessionFlag = "boot" // no "=" prefix
	if err := runRiff(bare, nil, nil); err == nil || exitCode(err) != exitUsage {
		t.Errorf("--session boot: err = %v (code %d), want exit 2", err, exitCode(err))
	}
	riffSessionFlag = ""

	riffRepoFlag = filepath.Join(repoRoot, "sub")
	if err := os.MkdirAll(riffRepoFlag, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := runRiff(bare, nil, nil); err == nil || exitCode(err) != exitUsage {
		t.Errorf("--repo <subdir>: err = %v (code %d), want exit 2", err, exitCode(err))
	}
}

// TestRiffJSONPreconditionEnvelope: `rk riff --json` with $TMUX unset and no
// -L writes the operational error envelope to stdout before the wrapper's
// os.Exit — observed out of process (the RK_RIFF_SUBPROC re-exec pattern).
func TestRiffJSONPreconditionEnvelope(t *testing.T) {
	if os.Getenv("RK_RIFF_SUBPROC") == "json-precondition" {
		rootCmd.SetArgs([]string{"riff", "--json"})
		execute()
		os.Exit(0) // unreachable when the precondition fired
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^TestRiffJSONPreconditionEnvelope$")
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "TMUX=") || strings.HasPrefix(kv, "TMUX_PANE=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "RK_RIFF_SUBPROC=json-precondition")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("expected the child to exit non-zero, got err=%v (stdout %q)", err, stdout.String())
	}
	if got := ee.ExitCode(); got != 1 {
		t.Errorf("exit code = %d, want 1 (precondition)", got)
	}
	var doc struct {
		OK    bool `json:"ok"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if jsonErr := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &doc); jsonErr != nil {
		t.Fatalf("child stdout is not one JSON document: %v (%q)", jsonErr, stdout.String())
	}
	if doc.OK || doc.Error.Code != "operational" || !strings.Contains(doc.Error.Message, "not inside a tmux session") {
		t.Errorf("envelope = %q, want ok:false operational naming the precondition", stdout.String())
	}
}

// riffNonGitFixture returns a temp cwd outside any git repo and a PATH dir whose
// wt/tmux/fab stubs append their name to the returned log when invoked — the
// git-repo precondition must fire before any of them runs.
func riffNonGitFixture(t *testing.T) (cwd, binDir, invokedLog string) {
	t.Helper()
	cwd = t.TempDir()
	if root := config.FindGitRoot(cwd); root != "" {
		t.Skipf("temp dir %q is inside git repo %q", cwd, root)
	}
	binDir = t.TempDir()
	invokedLog = filepath.Join(binDir, "invoked.log")
	for _, name := range []string{"wt", "tmux", "gig"} {
		testutil.WriteStub(t, binDir, name, "#!/bin/sh\necho "+name+" >> "+invokedLog+"\nexit 1\n")
	}
	return cwd, binDir, invokedLog
}

// TestRiffGitRepoPrecondition: with no --repo and a cwd outside any git repo,
// runRiff fails with ExitPrecondition naming the fix, before any subprocess.
// -L waives the $TMUX check so only the git-repo precondition can fire.
func TestRiffGitRepoPrecondition(t *testing.T) {
	cwd, binDir, invokedLog := riffNonGitFixture(t)
	t.Setenv("PATH", binDir)
	defer chdir(t, cwd)()

	origServer, origRepo, origList := riffServerFlag, riffRepoFlag, riffListRiffPresetsFlag
	riffServerFlag = "scratch"
	riffRepoFlag = ""
	riffListRiffPresetsFlag = false
	t.Cleanup(func() { riffServerFlag, riffRepoFlag, riffListRiffPresetsFlag = origServer, origRepo, origList })

	cmd := &cobra.Command{}
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetContext(context.Background())
	err := runRiff(cmd, nil, nil)

	var ece *riff.ExitCodeError
	if !errors.As(err, &ece) || ece.Code != riff.ExitPrecondition {
		t.Fatalf("runRiff err = %v, want ExitCodeError{Code: ExitPrecondition}", err)
	}
	if !strings.Contains(ece.Msg, "not inside a git repository") || !strings.Contains(ece.Msg, "--repo") {
		t.Errorf("message = %q, want it to name the git-repo precondition and --repo", ece.Msg)
	}
	if data, readErr := os.ReadFile(invokedLog); readErr == nil {
		t.Errorf("subprocesses ran before the precondition: %q", data)
	}

	t.Run("--list-riff-presets still works outside a repo", func(t *testing.T) {
		t.Setenv("RK_CONFIG_DIR", t.TempDir())
		riffListRiffPresetsFlag = true
		defer func() { riffListRiffPresetsFlag = false }()
		if err := runRiff(cmd, nil, nil); err != nil {
			t.Errorf("runRiff --list-riff-presets: %v", err)
		}
	})
}

// TestRiffJSONGitRepoPreconditionEnvelope: `rk riff -L scratch --json` from a
// non-git cwd exits 1 with the operational envelope on stdout — observed out of
// process because the wrapper os.Exits.
func TestRiffJSONGitRepoPreconditionEnvelope(t *testing.T) {
	if os.Getenv("RK_RIFF_SUBPROC") == "json-git-precondition" {
		rootCmd.SetArgs([]string{"riff", "-L", "scratch", "--json"})
		execute()
		os.Exit(0) // unreachable when the precondition fired
	}
	cwd, binDir, invokedLog := riffNonGitFixture(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.Command(exe, "-test.run", "^TestRiffJSONGitRepoPreconditionEnvelope$")
	cmd.Dir = cwd
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "PATH=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "PATH="+binDir, "RK_RIFF_SUBPROC=json-git-precondition")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("expected the child to exit non-zero, got err=%v (stdout %q, stderr %q)", err, stdout.String(), stderr.String())
	}
	if got := ee.ExitCode(); got != 1 {
		t.Errorf("exit code = %d, want 1 (precondition); stderr %q", got, stderr.String())
	}
	var doc struct {
		OK    bool `json:"ok"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if jsonErr := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &doc); jsonErr != nil {
		t.Fatalf("child stdout is not one JSON document: %v (%q)", jsonErr, stdout.String())
	}
	if doc.OK || doc.Error.Code != "operational" || !strings.Contains(doc.Error.Message, "not inside a git repository") {
		t.Errorf("envelope = %q, want ok:false operational naming the git-repo precondition", stdout.String())
	}
	if data, readErr := os.ReadFile(invokedLog); readErr == nil {
		t.Errorf("subprocesses ran before the precondition: %q", data)
	}
}

// TestSplitAtSeparator pins the argv split at the first `--`: the head is
// flag-parsed and preset-resolved, the tail forwards verbatim to `wt create`.
func TestSplitAtSeparator(t *testing.T) {
	cases := []struct {
		name     string
		argv     []string
		wantHead []string
		wantTail []string
	}{
		{name: "no separator", argv: []string{"discuss", "--count", "3"}, wantHead: []string{"discuss", "--count", "3"}, wantTail: nil},
		{name: "separator only", argv: []string{"--"}, wantHead: []string{}, wantTail: []string{}},
		{name: "preset-named token after separator", argv: []string{"--", "discuss"}, wantHead: []string{}, wantTail: []string{"discuss"}},
		{name: "head and tail", argv: []string{"discuss", "--", "--base", "main"}, wantHead: []string{"discuss"}, wantTail: []string{"--base", "main"}},
		{name: "first separator wins", argv: []string{"--", "--", "x"}, wantHead: []string{}, wantTail: []string{"--", "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			head, tail := splitAtSeparator(tc.argv)
			if !reflect.DeepEqual(head, tc.wantHead) {
				t.Errorf("head = %v, want %v", head, tc.wantHead)
			}
			if !reflect.DeepEqual(tail, tc.wantTail) {
				t.Errorf("tail = %v, want %v", tail, tc.wantTail)
			}
		})
	}
}

// TestRiffPassthroughBoundary pins the `--` passthrough contract at the
// runRiff level: wtArgs tokens are NEVER preset candidates — a preset-named
// tail token (`rk riff -- discuss`) reaches wt create verbatim, and a tail
// token cannot trigger the positional/--riff-preset mutual-exclusion error.
func TestRiffPassthroughBoundary(t *testing.T) {
	dir := t.TempDir()
	repoRoot := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	worktree := filepath.Join(t.TempDir(), "swift-fox")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatalf("mkdir worktree: %v", err)
	}
	wtLog := filepath.Join(dir, "wt.log")
	testutil.WriteStub(t, dir, "wt", wtReceiptStub(worktree, `printf '%s\n' "$*" >> `+wtLog))
	testutil.WriteStub(t, dir, "tmux", "#!/bin/sh\n"+
		"case \"$1\" in\n"+
		"  -L) shift 2 ;;\n"+
		"esac\n"+
		"case \"$1\" in\n"+
		"  list-windows) exit 0 ;;\n"+
		"  new-window) echo '%20' ;;\n"+
		"  select-pane) exit 0 ;;\n"+
		"  display-message) echo '@9' ;;\n"+
		"  list-panes) printf '%s\n' '%20' ;;\n"+
		"  *) exit 0 ;;\n"+
		"esac\n")
	testutil.WriteGig(t, dir, testutil.GigStub{Who: testutil.GigWho{StartPrompt: "argument"}})
	t.Setenv("PATH", dir)

	// -L waives the $TMUX precondition so the test is independent of whether the
	// suite itself runs inside tmux (CI does not); the session seam stands in for
	// the server's current-session lookup that -L without $TMUX triggers.
	origRepo, origPreset, origServer := riffRepoFlag, riffRiffPresetFlag, riffServerFlag
	origSess := riffCurrentSessionFn
	riffRepoFlag = repoRoot
	riffServerFlag = "scratch"
	riffCurrentSessionFn = func(_ context.Context, _ string) (string, error) { return "boot", nil }
	t.Cleanup(func() {
		riffRepoFlag, riffRiffPresetFlag, riffServerFlag = origRepo, origPreset, origServer
		riffCurrentSessionFn = origSess
	})

	wtArgv := func(t *testing.T) string {
		t.Helper()
		data, err := os.ReadFile(wtLog)
		if err != nil {
			t.Fatalf("read wt log: %v", err)
		}
		return string(data)
	}

	newCmd := func() *cobra.Command {
		cmd := &cobra.Command{}
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetContext(context.Background())
		return cmd
	}

	t.Run("preset-named tail token forwards to wt", func(t *testing.T) {
		riffPaneSpecs = nil
		if err := runRiff(newCmd(), nil, []string{"discuss"}); err != nil {
			t.Fatalf("runRiff: %v", err)
		}
		got := wtArgv(t)
		if !strings.Contains(got, "discuss") {
			t.Errorf("wt argv = %q, want the tail token forwarded verbatim", got)
		}
	})

	t.Run("preset head token plus tail", func(t *testing.T) {
		riffPaneSpecs = nil
		if err := os.Remove(wtLog); err != nil {
			t.Fatal(err)
		}
		if err := runRiff(newCmd(), []string{"discuss"}, []string{"--base", "main"}); err != nil {
			t.Fatalf("runRiff: %v", err)
		}
		got := wtArgv(t)
		if !strings.Contains(got, "--base main") {
			t.Errorf("wt argv = %q, want the --base main passthrough", got)
		}
	})

	t.Run("--riff-preset plus preset-named tail token does not conflict", func(t *testing.T) {
		riffPaneSpecs = nil
		riffRiffPresetFlag = "discuss"
		defer func() { riffRiffPresetFlag = "" }()
		if err := runRiff(newCmd(), nil, []string{"discuss"}); err != nil {
			t.Fatalf("runRiff: %v", err)
		}
	})
}

// runRiffArgv drives the real flag-parse path (riffCmd's own flag set, the
// deprecation notices, the legacy-flag merge) and returns what the command
// wrote to stdout and stderr.
func runRiffArgv(t *testing.T, argv ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	riffCmd.SetOut(&out)
	riffCmd.SetErr(&errBuf)
	riffCmd.SetContext(context.Background())
	t.Cleanup(func() { riffCmd.SetOut(nil); riffCmd.SetErr(nil) })
	err = runRiffWithExitCode(riffCmd, argv)
	return out.String(), errBuf.String(), err
}

// TestRiffPresetDeprecatedAliases pins the one-release compatibility window:
// --preset and --list-presets behave exactly like --riff-preset and
// --list-riff-presets, announce the deprecation on stderr only, and a pair that
// disagrees is a usage error before anything spawns.
func TestRiffPresetDeprecatedAliases(t *testing.T) {
	t.Run("--preset spawns like --riff-preset and warns on stderr", func(t *testing.T) {
		repoRoot, tmuxLog, _ := riffTargetFixture(t)
		t.Setenv("RK_CONFIG_DIR", t.TempDir())
		base := []string{"-L", "scratch", "--repo", repoRoot, "--json"}

		newOut, newErr, err := runRiffArgv(t, append([]string{"--riff-preset", "blank"}, base...)...)
		if err != nil {
			t.Fatalf("--riff-preset: %v", err)
		}
		newTmux, _ := os.ReadFile(tmuxLog)
		if err := os.Remove(tmuxLog); err != nil {
			t.Fatal(err)
		}

		oldOut, oldErr, err := runRiffArgv(t, append([]string{"--preset", "blank"}, base...)...)
		if err != nil {
			t.Fatalf("--preset: %v", err)
		}
		oldTmux, _ := os.ReadFile(tmuxLog)

		if oldOut != newOut {
			t.Errorf("stdout differs:\n--preset:      %q\n--riff-preset: %q", oldOut, newOut)
		}
		if string(oldTmux) != string(newTmux) {
			t.Errorf("tmux argv differs:\n--preset:      %q\n--riff-preset: %q", oldTmux, newTmux)
		}
		if newErr != "" {
			t.Errorf("--riff-preset wrote to stderr: %q", newErr)
		}
		if !strings.Contains(oldErr, "--preset") || !strings.Contains(oldErr, "--riff-preset") {
			t.Errorf("stderr = %q, want a deprecation notice naming --preset and --riff-preset", oldErr)
		}
	})

	t.Run("--list-presets lists like --list-riff-presets and warns on stderr", func(t *testing.T) {
		t.Setenv("RK_CONFIG_DIR", t.TempDir())
		newOut, newErr, err := runRiffArgv(t, "--list-riff-presets")
		if err != nil {
			t.Fatalf("--list-riff-presets: %v", err)
		}
		oldOut, oldErr, err := runRiffArgv(t, "--list-presets")
		if err != nil {
			t.Fatalf("--list-presets: %v", err)
		}
		if newOut == "" || oldOut != newOut {
			t.Errorf("list output differs:\n--list-presets:      %q\n--list-riff-presets: %q", oldOut, newOut)
		}
		if newErr != "" {
			t.Errorf("--list-riff-presets wrote to stderr: %q", newErr)
		}
		if !strings.Contains(oldErr, "--list-presets") || !strings.Contains(oldErr, "--list-riff-presets") {
			t.Errorf("stderr = %q, want a deprecation notice naming --list-presets and --list-riff-presets", oldErr)
		}
	})

	t.Run("disagreeing --preset and --riff-preset exit 2 before any subprocess", func(t *testing.T) {
		repoRoot, tmuxLog, wtLog := riffTargetFixture(t)
		_, _, err := runRiffArgv(t, "--preset", "discuss", "--riff-preset", "blank", "-L", "scratch", "--repo", repoRoot)
		if err == nil {
			t.Fatal("expected a usage error, got nil")
		}
		if got := exitCode(err); got != exitUsage {
			t.Errorf("exit code = %d, want %d (usage)", got, exitUsage)
		}
		for _, log := range []string{tmuxLog, wtLog} {
			if data, readErr := os.ReadFile(log); readErr == nil {
				t.Errorf("subprocess ran despite the usage error: %q", data)
			}
		}
	})

	t.Run("equal --preset and --riff-preset are accepted", func(t *testing.T) {
		repoRoot, _, _ := riffTargetFixture(t)
		t.Setenv("RK_CONFIG_DIR", t.TempDir())
		if _, _, err := runRiffArgv(t, "--preset", "blank", "--riff-preset", "blank", "-L", "scratch", "--repo", repoRoot); err != nil {
			t.Errorf("equal pair rejected: %v", err)
		}
	})

	t.Run("the deprecated flags are hidden from help", func(t *testing.T) {
		for _, name := range []string{"preset", "list-presets"} {
			f := riffCmd.Flags().Lookup(name)
			if f == nil || !f.Hidden || f.Deprecated == "" {
				t.Errorf("--%s: hidden/deprecated not set (%+v)", name, f)
			}
		}
	})
}

// agentPresetRiffRun drives runRiff against the stub-binaries fixture with an
// explicit --agent-preset value and the preset-list/tmux seams stubbed,
// returning the run's error plus the tmux and gig logs.
func agentPresetRiffRun(t *testing.T, pick string, presets []riff.GigPreset, listErr error) (err error, tmuxLog, gigLog string) {
	t.Helper()
	repoRoot, tmuxLog, _ := riffTargetFixture(t)
	gigLog = filepath.Join(filepath.Dir(tmuxLog), "gig-calls.log")

	g := testutil.GigStub{
		Who:      testutil.GigWho{StartPrompt: "argument"},
		PresetLs: testutil.GigPresets(presetNames(presets)...),
	}
	if listErr != nil {
		g = testutil.GigStub{
			Who:          testutil.GigWho{StartPrompt: "argument"},
			PresetLsExit: 1,
		}
	}
	testutil.WriteGig(t, filepath.Dir(tmuxLog), g)
	// A fab that fails the test when invoked: the spawn path never calls it.
	fabLog := filepath.Join(filepath.Dir(tmuxLog), "fab-called.log")
	testutil.WriteStub(t, filepath.Dir(tmuxLog), "fab", "#!/bin/sh\necho \"$*\" >> "+fabLog+"\nexit 1\n")
	t.Cleanup(func() {
		if data, err := os.ReadFile(fabLog); err == nil {
			t.Errorf("the spawn path invoked fab: %q", data)
		}
	})
	origLadder, origPick := riffResolveAgentPresetFn, riffAgentPresetFlag
	t.Cleanup(func() { riffResolveAgentPresetFn, riffAgentPresetFlag = origLadder, origPick })
	riffServerFlag, riffRepoFlag, riffAgentPresetFlag = "scratch", repoRoot, pick
	riffPaneSpecs, riffLayoutFlag, riffCountFlag = nil, "auto", 1

	cmd := &cobra.Command{}
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetContext(context.Background())
	return runRiff(cmd, nil, nil), tmuxLog, gigLog
}

// gigPresetArgs returns the --preset values the fake gig was asked for, and
// whether any call carried FAB_AGENT_PRESET.
func presetNames(presets []riff.GigPreset) []string {
	names := make([]string, 0, len(presets))
	for _, p := range presets {
		names = append(names, p.Name)
	}
	return names
}

func gigPresetArgs(t *testing.T, gigLog string) (presets []string, sawEnv bool) {
	t.Helper()
	for _, c := range testutil.ReadGigCalls(t, gigLog) {
		for i, a := range c.Argv {
			if a == "--preset" && i+1 < len(c.Argv) {
				presets = append(presets, c.Argv[i+1])
			}
		}
		if _, ok := c.Env["FAB_AGENT_PRESET"]; ok {
			sawEnv = true
		}
	}
	return presets, sawEnv
}

func TestRiffAgentPresetValidation(t *testing.T) {
	listed := []riff.GigPreset{{Name: "claude"}, {Name: "codex-review"}}
	cases := []struct {
		name     string
		pick     string
		presets  []riff.GigPreset
		listErr  error
		wantCode int
		wantMsg  string
	}{
		{"bad charset", "a;b", listed, nil, exitUsage, "--agent-preset"},
		{"leading hyphen", "--x", listed, nil, exitUsage, "must not start with a hyphen"},
		{"unknown name", "bogus", listed, nil, riff.ExitValidation, `unknown agent preset "bogus" (available: claude, codex-review)`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err, tmuxLog, gigLog := agentPresetRiffRun(t, tc.pick, tc.presets, tc.listErr)
			if err == nil || !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantMsg)
			}
			got := exitCode(err)
			var ece *riff.ExitCodeError
			if errors.As(err, &ece) {
				got = ece.Code
			}
			if got != tc.wantCode {
				t.Errorf("exit code = %d, want %d", got, tc.wantCode)
			}
			if data, readErr := os.ReadFile(tmuxLog); readErr == nil {
				t.Errorf("tmux ran despite the rejection: %q", data)
			}
			for _, c := range testutil.ReadGigCalls(t, gigLog) {
				if len(c.Argv) < 2 || c.Argv[0] != "preset" || c.Argv[1] != "ls" {
					t.Errorf("gig ran %v despite the rejection; only the preset list may", c.Argv)
				}
			}
		})
	}
}

// A valid explicit pick reaches gig as --preset and is stamped on the new tab's
// option; an inherited name reaches gig but is never stamped; no spawn carries
// an environment variable.
func TestRiffAgentPresetPassThrough(t *testing.T) {
	listed := []riff.GigPreset{{Name: "claude"}, {Name: "codex-review"}}

	t.Run("explicit pick", func(t *testing.T) {
		err, tmuxLog, gigLog := agentPresetRiffRun(t, "codex-review", listed, nil)
		if err != nil {
			t.Fatalf("runRiff: %v", err)
		}
		presets, sawEnv := gigPresetArgs(t, gigLog)
		if !reflect.DeepEqual(presets, []string{"codex-review"}) || sawEnv {
			t.Errorf("gig --preset = %v (env seen: %v), want [codex-review] and no env", presets, sawEnv)
		}
		tmuxData, _ := os.ReadFile(tmuxLog)
		if !strings.Contains(string(tmuxData), "@rk_win_agent_preset codex-review") {
			t.Errorf("tmux log lacks the tab-option stamp:\n%s", tmuxData)
		}
		if strings.Contains(string(tmuxData), "FAB_AGENT_PRESET") || strings.Contains(string(tmuxData), " -e ") {
			t.Errorf("tmux log carries an env:\n%s", tmuxData)
		}
	})

	t.Run("ladder from the caller's session and server is not stamped", func(t *testing.T) {
		var gotExplicit, gotServer, gotSession string
		repoRoot, tmuxLog, _ := riffTargetFixture(t)
		gigLog := filepath.Join(filepath.Dir(tmuxLog), "gig-calls.log")
		riffResolveAgentPresetFn = func(_ context.Context, explicit, server, session, _ string) string {
			gotExplicit, gotServer, gotSession = explicit, server, session
			return "claude"
		}
		t.Cleanup(func() { riffResolveAgentPresetFn = riff.ResolveAgentPreset })
		riffServerFlag, riffRepoFlag, riffAgentPresetFlag = "scratch", repoRoot, ""
		riffPaneSpecs, riffLayoutFlag, riffCountFlag = nil, "auto", 1
		cmd := &cobra.Command{}
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetContext(context.Background())
		if err := runRiff(cmd, nil, nil); err != nil {
			t.Fatalf("runRiff: %v", err)
		}
		// The session is "boot" when the process has no $TMUX (the -L default
		// rule) and "" (the caller's current session) when it does.
		if gotExplicit != "" || gotServer != "scratch" || (gotSession != "boot" && gotSession != "") {
			t.Errorf("ladder ran for (%q, %q, %q), want no pick on server scratch and the caller's session", gotExplicit, gotServer, gotSession)
		}
		if presets, _ := gigPresetArgs(t, gigLog); !reflect.DeepEqual(presets, []string{"claude"}) {
			t.Errorf("gig --preset = %v, want the ladder's [claude]", presets)
		}
		if data, _ := os.ReadFile(tmuxLog); strings.Contains(string(data), "@rk_win_agent_preset") {
			t.Errorf("an inherited name was stamped on the tab:\n%s", data)
		}
	})

	t.Run("nothing resolved leaves gig's own chain and the argv unchanged", func(t *testing.T) {
		repoRoot, tmuxLog, _ := riffTargetFixture(t)
		gigLog := filepath.Join(filepath.Dir(tmuxLog), "gig-calls.log")
		riffResolveAgentPresetFn = func(context.Context, string, string, string, string) string { return "" }
		t.Cleanup(func() { riffResolveAgentPresetFn = riff.ResolveAgentPreset })
		riffServerFlag, riffRepoFlag, riffAgentPresetFlag = "scratch", repoRoot, ""
		riffPaneSpecs, riffLayoutFlag, riffCountFlag = nil, "auto", 1
		cmd := &cobra.Command{}
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetContext(context.Background())
		t.Setenv("FAB_AGENT_PRESET", "")
		_ = os.Unsetenv("FAB_AGENT_PRESET")
		if err := runRiff(cmd, nil, nil); err != nil {
			t.Fatalf("runRiff: %v", err)
		}
		calls := testutil.ReadGigCalls(t, gigLog)
		if len(calls) != 1 || !reflect.DeepEqual(calls[0].Argv, []string{"who", "session", "--json"}) {
			t.Errorf("gig calls = %+v, want one `who session --json`", calls)
		}
		if data, _ := os.ReadFile(tmuxLog); strings.Contains(string(data), "FAB_AGENT_PRESET") || strings.Contains(string(data), " -e ") || strings.Contains(string(data), "@rk_win_agent_preset") {
			t.Errorf("tmux log carries an env or a stamp for a spawn with no pick:\n%s", data)
		}
	})
}

// With gig unable to list presets the membership check is skipped: the pick is
// stamped and gig's stale-preset retry covers a name it refuses.
func TestRiffAgentPresetWithoutAGigListSkipsTheCheck(t *testing.T) {
	err, tmuxLog, gigLog := agentPresetRiffRun(t, "claude-codex", nil, errors.New("gig preset ls failed"))
	if err != nil {
		t.Fatalf("runRiff: %v", err)
	}
	if presets, _ := gigPresetArgs(t, gigLog); !reflect.DeepEqual(presets, []string{"claude-codex"}) {
		t.Errorf("gig --preset = %v, want [claude-codex]", presets)
	}
	if data, _ := os.ReadFile(tmuxLog); !strings.Contains(string(data), "@rk_win_agent_preset claude-codex") {
		t.Errorf("tmux log lacks the tab-option stamp:\n%s", data)
	}
}

// none is always accepted, even when gig lists no preset by that name.
func TestRiffAgentPresetNoneIsAlwaysAccepted(t *testing.T) {
	err, tmuxLog, gigLog := agentPresetRiffRun(t, "none", []riff.GigPreset{{Name: "claude"}}, nil)
	if err != nil {
		t.Fatalf("runRiff: %v", err)
	}
	if presets, _ := gigPresetArgs(t, gigLog); len(presets) != 0 {
		t.Errorf("gig --preset = %v, want gig's own chain when no row is marked built-in", presets)
	}
	if data, _ := os.ReadFile(tmuxLog); !strings.Contains(string(data), "@rk_win_agent_preset none") {
		t.Errorf("tmux log lacks the tab-option stamp:\n%s", data)
	}
}

func TestRiffAgentPresetFlagRegistered(t *testing.T) {
	f := riffCmd.Flags().Lookup("agent-preset")
	if f == nil || f.Hidden || !strings.Contains(f.Usage, "agent preset") {
		t.Fatalf("--agent-preset flag = %+v, want a visible flag with usage text", f)
	}
}

func TestRiffDaemonRefused(t *testing.T) {
	resetRiffFlags := func() {
		riffPaneSpecs = nil
		riffLayoutFlag = "auto"
		riffCountFlag = 1
		riffRiffPresetFlag = ""
		riffAgentPresetFlag = ""
		riffListRiffPresetsFlag = false
		riffLegacyPresetFlag = ""
		riffLegacyListPresetsFlag = false
		riffServerFlag = ""
		riffSessionFlag = ""
		riffRepoFlag = ""
		riffJSONFlag = false
	}

	t.Run("explicit -L rk-daemon refused", func(t *testing.T) {
		resetRiffFlags()
		t.Cleanup(resetRiffFlags)
		riffServerFlag = "rk-daemon"
		cmd := &cobra.Command{}
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetContext(context.Background())

		err := runRiff(cmd, nil, nil)
		var ece *riff.ExitCodeError
		if !errors.As(err, &ece) || ece.Code != riff.ExitPrecondition {
			t.Fatalf("err = %v, want ExitPrecondition", err)
		}
		if !strings.Contains(ece.Msg, "system workspace") {
			t.Errorf("msg = %q, want system workspace", ece.Msg)
		}
	})

	t.Run("implicit $TMUX pointing at rk-daemon refused", func(t *testing.T) {
		resetRiffFlags()
		t.Cleanup(resetRiffFlags)
		setOriginalTMUX(t, "/tmp/tmux-1000/rk-daemon,123,0")
		cmd := &cobra.Command{}
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetContext(context.Background())

		err := runRiff(cmd, nil, nil)
		var ece *riff.ExitCodeError
		if !errors.As(err, &ece) || ece.Code != riff.ExitPrecondition {
			t.Fatalf("err = %v, want ExitPrecondition", err)
		}
		if !strings.Contains(ece.Msg, "system workspace") {
			t.Errorf("msg = %q, want system workspace", ece.Msg)
		}
	})
}
