package riff

import (
	"bytes"
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"hexokit/internal/testutil"
)

func withGig(t *testing.T, g testutil.GigStub) (calls func() []testutil.GigCall) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	_, log := testutil.GigOnPath(t, g)
	return func() []testutil.GigCall { return testutil.ReadGigCalls(t, log) }
}

func TestResolveAgent_GigWhoLauncherAndPrefix(t *testing.T) {
	calls := withGig(t, testutil.GigStub{Who: testutil.GigWho{Start: []string{"/opt/bin/codex", "-m", "gpt-6-astra"}, SkillPrefix: "$"}})
	repo := t.TempDir()

	got, err := ResolveAgent(context.Background(), repo, "session", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := (ResolvedAgent{Launcher: "gig start session --", SkillPrefix: "$", Provider: "codex", CLI: "codex"}); got != want {
		t.Fatalf("ResolveAgent = %+v, want %+v", got, want)
	}
	cs := calls()
	if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, []string{"who", "session", "--json"}) {
		t.Fatalf("gig calls = %+v, want one `who session --json`", cs)
	}
	if want, _ := filepath.EvalSymlinks(repo); cs[0].Cwd != want && cs[0].Cwd != repo {
		t.Errorf("gig cwd = %q, want the repo root %q", cs[0].Cwd, repo)
	}
}

func TestResolveAgent_DoesNotRebuildStartArgvOrEnv(t *testing.T) {
	withGig(t, testutil.GigStub{Who: testutil.GigWho{
		Start: []string{"kimi", "--auto", "--note", "a b"},
		Env:   map[string]string{"OPENAI_API_KEY": "$MOONSHOT_KEY", "ALPHA": "$BETA"},
	}})
	got, err := ResolveAgent(context.Background(), t.TempDir(), "session", "")
	if err != nil {
		t.Fatal(err)
	}
	if want := "gig start session --"; got.Launcher != want {
		t.Errorf("Launcher = %q, want %q", got.Launcher, want)
	}
	if got.Provider != "kimi" {
		t.Errorf("Provider = %q, want kimi", got.Provider)
	}
}

func TestResolveAgent_EmptyRoleIsSession(t *testing.T) {
	calls := withGig(t, testutil.GigStub{})
	if _, err := ResolveAgent(context.Background(), t.TempDir(), "", ""); err != nil {
		t.Fatal(err)
	}
	cs := calls()
	if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, []string{"who", "session", "--json"}) {
		t.Errorf("gig calls = %+v, want `who session --json`", cs)
	}
}

func TestResolveAgent_PresetArgument(t *testing.T) {
	cases := []struct {
		name, preset string
		want         []string
		wantLauncher string
	}{
		{"named preset", "claude-codex", []string{"who", "worker", "--preset", "claude-codex", "--json"}, "gig start worker --preset claude-codex --"},
		{"no preset leaves gig's own chain", "", []string{"who", "worker", "--json"}, "gig start worker --"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := withGig(t, testutil.GigStub{})
			got, err := ResolveAgent(context.Background(), t.TempDir(), "worker", tc.preset)
			if err != nil {
				t.Fatal(err)
			}
			if got.Launcher != tc.wantLauncher {
				t.Errorf("Launcher = %q, want %q", got.Launcher, tc.wantLauncher)
			}
			cs := calls()
			if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, tc.want) {
				t.Errorf("gig calls = %+v, want one %v", cs, tc.want)
			}
		})
	}
}

func TestResolveAgent_NoneUsesGigsBuiltin(t *testing.T) {
	calls := withGig(t, testutil.GigStub{PresetLs: testutil.GigPresetsWithBuiltin("house", "claude", "house")})
	repo := t.TempDir()
	got, err := ResolveAgent(context.Background(), repo, "session", "none")
	if err != nil {
		t.Fatal(err)
	}
	if want := "gig start session --preset house --"; got.Launcher != want {
		t.Errorf("Launcher = %q, want %q", got.Launcher, want)
	}
	cs := calls()
	if len(cs) != 2 || !reflect.DeepEqual(cs[0].Argv, []string{"preset", "ls", "--json"}) ||
		!reflect.DeepEqual(cs[1].Argv, []string{"who", "session", "--preset", "house", "--json"}) {
		t.Fatalf("gig calls = %+v, want preset ls then who with house", cs)
	}
	if want, _ := filepath.EvalSymlinks(repo); cs[0].Cwd != want && cs[0].Cwd != repo {
		t.Errorf("gig preset ls cwd = %q, want %q", cs[0].Cwd, repo)
	}
}

func TestResolveAgent_NoneFallsBackWhenTheBuiltinIsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name string
		stub testutil.GigStub
	}{
		{"unreadable list", testutil.GigStub{PresetLsExit: 1}},
		{"no marked row", testutil.GigStub{PresetLs: testutil.GigPresets("claude", "house")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := withGig(t, tc.stub)
			var warnings bytes.Buffer
			logger := slog.Default()
			logWriter, logFlags := log.Writer(), log.Flags()
			slog.SetDefault(slog.New(slog.NewTextHandler(&warnings, nil)))
			t.Cleanup(func() {
				slog.SetDefault(logger)
				log.SetOutput(logWriter)
				log.SetFlags(logFlags)
			})

			got, err := ResolveAgent(context.Background(), t.TempDir(), "session", "none")
			if err != nil {
				t.Fatal(err)
			}
			if want := "gig start session --"; got.Launcher != want {
				t.Errorf("Launcher = %q, want %q", got.Launcher, want)
			}
			cs := calls()
			if len(cs) != 2 || !reflect.DeepEqual(cs[0].Argv, []string{"preset", "ls", "--json"}) ||
				!reflect.DeepEqual(cs[1].Argv, []string{"who", "session", "--json"}) {
				t.Errorf("gig calls = %+v, want preset ls then who without a preset", cs)
			}
			if got := warnings.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "built-in preset") {
				t.Errorf("warning = %q, want a warning about the built-in preset", got)
			}
		})
	}
}

func TestResolveAgent_CLIArgument(t *testing.T) {
	calls := withGig(t, testutil.GigStub{Who: testutil.GigWho{Start: []string{"codex"}, SkillPrefix: "$"}})
	got, err := resolveAgent(context.Background(), t.TempDir(), "session", "review", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if want := "gig start session --preset review --cli codex --"; got.Launcher != want {
		t.Errorf("Launcher = %q, want %q", got.Launcher, want)
	}
	cs := calls()
	if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, []string{"who", "session", "--preset", "review", "--cli", "codex", "--json"}) {
		t.Errorf("gig calls = %+v, want one who call with --cli", cs)
	}
}

func TestResolveLauncherUsesGigStart(t *testing.T) {
	withGig(t, testutil.GigStub{})
	launcher, err := ResolveLauncher(context.Background(), t.TempDir(), "fast", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := launcher, "gig start fast --"; got != want {
		t.Errorf("ResolveLauncher = %q, want %q", got, want)
	}
}

func TestResolveAgent_StalePresetRetriesOnceWithoutPreset(t *testing.T) {
	calls := withGig(t, testutil.GigStub{
		FailPreset: "codex-review",
		Who:        testutil.GigWho{Start: []string{"claude", "--fallback"}},
	})
	got, err := ResolveAgent(context.Background(), t.TempDir(), "session", "codex-review")
	if err != nil {
		t.Fatal(err)
	}
	if got.Launcher != "gig start session --" {
		t.Errorf("Launcher = %q, want the retry's launcher without --preset", got.Launcher)
	}
	cs := calls()
	if len(cs) != 2 {
		t.Fatalf("gig calls = %+v, want exactly 2 (preset, then retry)", cs)
	}
	if !reflect.DeepEqual(cs[0].Argv, []string{"who", "session", "--preset", "codex-review", "--json"}) ||
		!reflect.DeepEqual(cs[1].Argv, []string{"who", "session", "--json"}) {
		t.Errorf("argvs = %v then %v", cs[0].Argv, cs[1].Argv)
	}
}

func TestResolveAgentOr_RegisteredRole(t *testing.T) {
	for _, preset := range []string{"", "review"} {
		name := preset
		if name == "" {
			name = "no preset"
		}
		t.Run(name, func(t *testing.T) {
			calls := withGig(t, testutil.GigStub{Who: testutil.GigWho{Start: []string{"/opt/bin/codex"}, SkillPrefix: "$"}})
			wantLauncher := "gig start orchestrator --"
			wantArgs := []string{"who", "orchestrator"}
			if preset != "" {
				wantLauncher = "gig start orchestrator --preset review --"
				wantArgs = append(wantArgs, "--preset", "review")
			}
			wantArgs = append(wantArgs, "--json")

			got, err := ResolveAgentOr(context.Background(), t.TempDir(), RoleOrchestrator, DefaultRole, preset)
			if err != nil {
				t.Fatal(err)
			}
			if want := (ResolvedAgent{Launcher: wantLauncher, SkillPrefix: "$", Provider: "codex", CLI: "codex"}); got != want {
				t.Errorf("ResolveAgentOr = %+v, want %+v", got, want)
			}
			if cs := calls(); len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, wantArgs) {
				t.Errorf("gig calls = %+v, want one %v", cs, wantArgs)
			}
		})
	}
}

func TestResolveAgentOr_UnregisteredRole(t *testing.T) {
	unregistered := testutil.GigWho{Unregistered: true, Start: []string{"kimi"}}.JSON()
	session := testutil.GigWho{Start: []string{"/opt/bin/codex"}, SkillPrefix: "$"}.JSON()
	cases := []struct {
		name, preset string
		rules        []testutil.GigRule
		wantLauncher string
	}{
		{
			name:   "explicit false carries the accepted preset",
			preset: "review",
			rules: []testutil.GigRule{
				{Match: "who orchestrator --preset review --json", Stdout: unregistered, Stderr: "unknown role"},
				{Match: "who session --preset review --json", Stdout: session},
			},
			wantLauncher: "gig start session --preset review --",
		},
		{
			name: "missing registered key",
			rules: []testutil.GigRule{
				{Match: "who orchestrator --json", Stdout: `{"schema":1,"result":{"command":{"start":["kimi"]}}}`},
				{Match: "who session --json", Stdout: session},
			},
			wantLauncher: "gig start session --",
		},
		{
			name:   "stale preset is retried before fallback",
			preset: "stale",
			rules: []testutil.GigRule{
				{Match: "who orchestrator --preset stale --json", Exit: 1},
				{Match: "who orchestrator --json", Stdout: unregistered},
				{Match: "who session --json", Stdout: session},
			},
			wantLauncher: "gig start session --",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, callLog := testutil.GigScriptOnPath(t, tc.rules)
			var warnings bytes.Buffer
			logger := slog.Default()
			logWriter, logFlags := log.Writer(), log.Flags()
			slog.SetDefault(slog.New(slog.NewTextHandler(&warnings, nil)))
			t.Cleanup(func() {
				slog.SetDefault(logger)
				log.SetOutput(logWriter)
				log.SetFlags(logFlags)
			})

			got, err := ResolveAgentOr(context.Background(), t.TempDir(), RoleOrchestrator, DefaultRole, tc.preset)
			if err != nil {
				t.Fatal(err)
			}
			if want := (ResolvedAgent{Launcher: tc.wantLauncher, SkillPrefix: "$", Provider: "codex", CLI: "codex"}); got != want {
				t.Errorf("ResolveAgentOr = %+v, want %+v", got, want)
			}
			calls := testutil.ReadGigCalls(t, callLog)
			if len(calls) != len(tc.rules) {
				t.Fatalf("gig calls = %+v, want %d calls", calls, len(tc.rules))
			}
			for i, rule := range tc.rules {
				if got := strings.Join(calls[i].Argv, " "); got != rule.Match {
					t.Errorf("gig call %d = %q, want %q", i, got, rule.Match)
				}
			}
			if got := warnings.String(); strings.Count(got, "level=WARN msg=\"gig does not know the agent role; run gig update\" role=orchestrator fallback=session") != 1 {
				t.Errorf("warnings = %q, want one unknown-role warning naming gig update", got)
			}
		})
	}
}

func TestResolveAgent_StripsTmuxEnvFromGig(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	t.Setenv("TMUX", "/tmp/x,1,0")
	t.Setenv("FAB_AGENT_PRESET", "ambient")
	calls := withGig(t, testutil.GigStub{})
	if _, err := ResolveAgent(context.Background(), t.TempDir(), "session", "claude"); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveHeadlessAgent(context.Background(), t.TempDir(), "fast", ""); err != nil {
		t.Fatal(err)
	}
	cs := calls()
	if len(cs) != 2 {
		t.Fatalf("gig calls = %d, want 2", len(cs))
	}
	for i, c := range cs {
		if _, ok := c.Env["TMUX_PANE"]; ok {
			t.Errorf("call %d saw TMUX_PANE; the context hook would answer for the caller's pane", i)
		}
		if _, ok := c.Env["TMUX"]; ok {
			t.Errorf("call %d saw TMUX", i)
		}
	}
}

// TestResolveAgent_ErrsWithNoFallback: gig is required — a missing gig, a
// failing or unreadable answer is an error, never a silent default launcher.
// A missing gig is the shared install-hint error wrapping ErrGigMissing;
// every other failure names the role and what gig said.
func TestResolveAgent_ErrsWithNoFallback(t *testing.T) {
	cases := []struct {
		name   string
		gig    *testutil.GigStub
		wantIn string
	}{
		{"gig absent from PATH", nil, "gig is required for starting an agent"},
		{"gig exits non-zero", &testutil.GigStub{WhoExit: 1}, "resolve the"},
		{"malformed JSON", &testutil.GigStub{Who: testutil.GigWho{Raw: "not json"}}, "resolve the"},
		{"unsupported schema", &testutil.GigStub{Who: testutil.GigWho{Raw: `{"schema":2,"result":{"command":{"start":["x"]}}}`}}, "resolve the"},
		{"missing result", &testutil.GigStub{Who: testutil.GigWho{Raw: `{"schema":1}`}}, "resolve the"},
		{"empty command.start", &testutil.GigStub{Who: testutil.GigWho{Raw: `{"schema":1,"result":{"command":{"start":[]}}}`}}, "resolve the"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			if tc.gig == nil {
				t.Setenv("PATH", t.TempDir())
			} else {
				testutil.GigOnPath(t, *tc.gig)
			}
			for _, resolve := range []struct {
				name string
				call func() error
			}{
				{"ResolveAgent", func() error { _, err := ResolveAgent(context.Background(), "", "session", ""); return err }},
				{"ResolveAgentOr", func() error {
					_, err := ResolveAgentOr(context.Background(), "", RoleOrchestrator, DefaultRole, "")
					return err
				}},
				{"ResolveLauncher", func() error { _, err := ResolveLauncher(context.Background(), "", "session", ""); return err }},
				{"ResolveHeadlessAgent", func() error { _, err := ResolveHeadlessAgent(context.Background(), "", "fast", ""); return err }},
			} {
				if err := resolve.call(); err == nil {
					t.Errorf("%s returned nil, want an error (no fallback launcher)", resolve.name)
				} else if !strings.Contains(err.Error(), tc.wantIn) {
					t.Errorf("%s error = %q, want it to carry %q", resolve.name, err.Error(), tc.wantIn)
				}
			}
			// The gig-missing class stays recognizable: errors.Is finds
			// ErrGigMissing through the install-hint error.
			if tc.gig == nil {
				if _, err := ResolveAgent(context.Background(), "", "session", ""); !errors.Is(err, ErrGigMissing) {
					t.Errorf("gig-missing error = %v, want it to wrap ErrGigMissing", err)
				}
			}
		})
	}
}

// TestResolveAgent_FailingPresetRetriesThenErrs: a preset gig refuses is
// retried once without it; a failure on the retry too is an error.
func TestResolveAgent_FailingPresetRetriesThenErrs(t *testing.T) {
	calls := withGig(t, testutil.GigStub{WhoExit: 1})
	if _, err := ResolveAgent(context.Background(), t.TempDir(), "session", "claude-codex"); err == nil {
		t.Error("ResolveAgent returned nil, want an error")
	}
	if n := len(calls()); n != 2 {
		t.Errorf("gig calls = %d, want 2 (with --preset, then the one retry)", n)
	}
}

func TestResolveAgent_TimeoutErrs(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteStub(t, dir, "gig", "#!/bin/sh\nexec sleep 5\n")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := ResolveAgent(ctx, "", "session", ""); err == nil {
		t.Error("ResolveAgent returned nil on a timeout, want an error")
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("resolution took %v; the exec must honor the context deadline", time.Since(start))
	}
}

func TestResolveHeadlessAgent_LaunchesThroughGigRun(t *testing.T) {
	cases := []struct {
		name string
		who  testutil.GigWho
	}{
		{"stdin", testutil.GigWho{Run: []string{"codex", "exec", "-m", "x"}, Prompt: "stdin"}},
		{"argument", testutil.GigWho{Run: []string{"agy", "--print"}, Prompt: "argument"}},
		{"flag", testutil.GigWho{Run: []string{"kimi"}, Prompt: "flag:-p"}},
		{"env references", testutil.GigWho{Run: []string{"kimi"}, Prompt: "flag:-p", Env: map[string]string{"OPENAI_API_KEY": "$MOONSHOT_KEY"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := withGig(t, testutil.GigStub{Who: tc.who})
			launcher, err := ResolveHeadlessAgent(context.Background(), t.TempDir(), "fast", "")
			if err != nil {
				t.Fatal(err)
			}
			if got, want := launcher, "gig run fast"; got != want {
				t.Errorf("ResolveHeadlessAgent = %q, want %q", got, want)
			}
			cs := calls()
			if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, []string{"who", "fast", "--json"}) {
				t.Errorf("gig calls = %+v, want `who fast --json`", cs)
			}
		})
	}
}

func TestResolveHeadlessAgent_CarriesTheAcceptedPreset(t *testing.T) {
	for _, tc := range []struct {
		preset, wantWho string
		wantCalls       [][]string
	}{
		{"codex-review", "codex-review", [][]string{{"who", "fast", "--preset", "codex-review", "--json"}}},
		{"none", "house", [][]string{{"preset", "ls", "--json"}, {"who", "fast", "--preset", "house", "--json"}}},
	} {
		t.Run(tc.preset, func(t *testing.T) {
			calls := withGig(t, testutil.GigStub{PresetLs: testutil.GigPresetsWithBuiltin("house", "house")})
			want := "gig run fast --preset " + tc.wantWho
			launcher, err := ResolveHeadlessAgent(context.Background(), t.TempDir(), "fast", tc.preset)
			if err != nil {
				t.Fatal(err)
			}
			if got := launcher; got != want {
				t.Errorf("ResolveHeadlessAgent = %q, want %q", got, want)
			}
			var argv [][]string
			for _, call := range calls() {
				argv = append(argv, call.Argv)
			}
			if !reflect.DeepEqual(argv, tc.wantCalls) {
				t.Errorf("gig calls = %v, want %v", argv, tc.wantCalls)
			}
		})
	}
}

func TestResolveHeadlessAgent_EmptyRoleIsSession(t *testing.T) {
	withGig(t, testutil.GigStub{})
	launcher, err := ResolveHeadlessAgent(context.Background(), t.TempDir(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := launcher, "gig run session"; got != want {
		t.Errorf("ResolveHeadlessAgent = %q, want %q", got, want)
	}
}

// TestResolveHeadlessAgent_CannotRunErrs: a CLI with no headless form is an
// error naming the role — no default launcher floor.
func TestResolveHeadlessAgent_CannotRunErrs(t *testing.T) {
	withGig(t, testutil.GigStub{Who: testutil.GigWho{NoRun: true}})
	_, err := ResolveHeadlessAgent(context.Background(), t.TempDir(), "fast", "")
	if err == nil || !strings.Contains(err.Error(), "fast") || !strings.Contains(err.Error(), "no headless form") {
		t.Errorf("can.run=false error = %v, want one naming the fast role's missing headless form", err)
	}
}

func TestResolveHeadlessAgent_StalePresetRetries(t *testing.T) {
	calls := withGig(t, testutil.GigStub{FailPreset: "gone"})
	launcher, err := ResolveHeadlessAgent(context.Background(), t.TempDir(), "fast", "gone")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := launcher, "gig run fast"; got != want {
		t.Errorf("ResolveHeadlessAgent = %q, want %q (the refused preset dropped, as in the retry)", got, want)
	}
	if n := len(calls()); n != 2 {
		t.Errorf("gig calls = %d, want 2", n)
	}
}

func TestListRolesFromGig(t *testing.T) {
	withGig(t, testutil.GigStub{RoleLs: `{"schema":1,"result":[{"name":"session","source":"shipped"},{"name":"worker","source":"shipped"},{"name":"review","source":"shipped"},{"name":"fast","source":"shipped"},{"name":"triage","source":"registered","by":"fab"}]}`})
	got := ListRoles(context.Background(), t.TempDir())
	if want := []string{"session", "worker", "review", "fast", "triage"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListRoles = %v, want %v (gig's order)", got, want)
	}
}

func TestListRolesDegradesToEmpty(t *testing.T) {
	t.Run("gig absent", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got := ListRoles(context.Background(), ""); got == nil || len(got) != 0 {
			t.Errorf("ListRoles = %#v, want an empty non-nil slice", got)
		}
	})
	t.Run("gig fails", func(t *testing.T) {
		withGig(t, testutil.GigStub{RoleLsExit: 1})
		if got := ListRoles(context.Background(), ""); got == nil || len(got) != 0 {
			t.Errorf("ListRoles = %#v, want an empty non-nil slice", got)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		withGig(t, testutil.GigStub{RoleLs: "nope"})
		if got := ListRoles(context.Background(), ""); got == nil || len(got) != 0 {
			t.Errorf("ListRoles = %#v, want an empty non-nil slice", got)
		}
	})
}

func TestNoFabAgentExecAnywhere(t *testing.T) {
	// A fab on PATH that records any call: the spawn path must never run it.
	dir := t.TempDir()
	log := filepath.Join(dir, "fab.log")
	testutil.WriteStub(t, dir, "fab", "#!/bin/sh\necho \"$*\" >> "+log+"\nexit 1\n")
	testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())
	ResolveAgent(context.Background(), dir, "session", "claude")
	ResolveHeadlessAgent(context.Background(), dir, "fast", "")
	if data, _ := os.ReadFile(log); strings.TrimSpace(string(data)) != "" {
		t.Errorf("fab was invoked: %q", data)
	}
}

func TestListPresetsFromGig(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	t.Setenv("TMUX", "/tmp/x,1,0")
	calls := withGig(t, testutil.GigStub{PresetLs: `{"schema":1,"result":[{"name":"claude","source":"shipped","description":"Claude","default":false},{"name":"claude-codex","source":"shipped","description":"Session on Claude","extends":"claude","default":true},{"name":"mine","source":"user","default":false}]}`})
	repo := t.TempDir()
	got, err := ListPresets(context.Background(), repo)
	if err != nil {
		t.Fatalf("ListPresets: %v", err)
	}
	want := []GigPreset{
		{Name: "claude", Description: "Claude", Source: "shipped"},
		{Name: "claude-codex", Description: "Session on Claude", Source: "shipped"},
		{Name: "mine", Source: "user"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ListPresets = %+v, want %+v (gig's order)", got, want)
	}
	cs := calls()
	if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, []string{"preset", "ls", "--json"}) {
		t.Fatalf("gig calls = %+v, want one `preset ls --json`", cs)
	}
	if _, ok := cs[0].Env["TMUX_PANE"]; ok {
		t.Error("gig saw TMUX_PANE")
	}
	if _, ok := cs[0].Env["TMUX"]; ok {
		t.Error("gig saw TMUX")
	}
}

func TestListPresetsErrors(t *testing.T) {
	t.Run("gig absent", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if _, err := ListPresets(context.Background(), ""); !errors.Is(err, ErrGigMissing) {
			t.Errorf("err = %v, want ErrGigMissing", err)
		}
	})
	t.Run("gig fails", func(t *testing.T) {
		withGig(t, testutil.GigStub{PresetLsExit: 1})
		if _, err := ListPresets(context.Background(), ""); err == nil || errors.Is(err, ErrGigMissing) {
			t.Errorf("err = %v, want gig's failure", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		withGig(t, testutil.GigStub{PresetLs: "nope"})
		if _, err := ListPresets(context.Background(), ""); err == nil {
			t.Error("want an error for unreadable output")
		}
	})
	t.Run("unsupported schema", func(t *testing.T) {
		withGig(t, testutil.GigStub{PresetLs: `{"schema":2,"result":[]}`})
		if _, err := ListPresets(context.Background(), ""); err == nil {
			t.Error("want an error for schema 2")
		}
	})
}

// TestResolveAgent_PresetUsageErrorDoesNotRetry: the stale-preset retry is for
// exit 1 (gig refused the preset); a usage error (exit 2) is gig rejecting
// the argv and must surface — never silently drop the requested preset and
// spawn something else.
func TestResolveAgent_PresetUsageErrorDoesNotRetry(t *testing.T) {
	dir := t.TempDir()
	log := testutil.WriteGigScript(t, dir, []testutil.GigRule{
		{Match: "who session --preset stale --json", Stdout: testutil.GigRefusal("usage", "bad flags"), Exit: 2},
		{Match: "who session --json", Stdout: (testutil.GigWho{Start: []string{"claude"}}).JSON()},
	})
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())

	if _, err := ResolveAgent(context.Background(), t.TempDir(), "session", "stale"); err == nil {
		t.Fatal("ResolveAgent succeeded despite a usage error on the requested preset")
	}
	calls := testutil.ReadGigCalls(t, log)
	if len(calls) != 1 {
		t.Errorf("gig calls = %+v, want exactly one (no retry on exit 2)", calls)
	}
}

func TestParseTransferMode(t *testing.T) {
	for _, m := range []TransferMode{TransferModeFork, TransferModeNative, TransferModeCanonical, TransferModePrompt} {
		got, err := ParseTransferMode(string(m))
		if err != nil || got != m {
			t.Errorf("ParseTransferMode(%q) = (%q, %v), want %q", m, got, err, m)
		}
	}
	for _, raw := range []string{"", "auto", "Native", "canonical ", "switch"} {
		if _, err := ParseTransferMode(raw); err == nil {
			t.Errorf("ParseTransferMode(%q) succeeded, want error", raw)
		}
	}
}

func TestSwitchLauncher(t *testing.T) {
	t.Run("no env quotes argv directly", func(t *testing.T) {
		got, err := switchLauncher([]string{"codex", "resume", "abc", "-m", "gpt-6.3-astra"}, nil)
		if err != nil {
			t.Fatalf("switchLauncher: %v", err)
		}
		want := "'codex' 'resume' 'abc' '-m' 'gpt-6.3-astra'"
		if got != want {
			t.Errorf("switchLauncher = %q, want %q", got, want)
		}
	})

	t.Run("env keys sorted and quoted via env", func(t *testing.T) {
		got, err := switchLauncher([]string{"codex", "resume", "abc"}, map[string]string{"Z_VAR": "two words", "A_VAR": "1"})
		if err != nil {
			t.Fatalf("switchLauncher: %v", err)
		}
		want := "'env' 'A_VAR=1' 'Z_VAR=two words' 'codex' 'resume' 'abc'"
		if got != want {
			t.Errorf("switchLauncher = %q, want %q", got, want)
		}
	})

	t.Run("empty argv rejected", func(t *testing.T) {
		if _, err := switchLauncher(nil, nil); err == nil {
			t.Error("expected error on empty argv")
		}
	})

	t.Run("invalid env key rejected", func(t *testing.T) {
		for _, bad := range []string{"", "1ABC", "FOO-BAR", "FOO=BAR", "FOO;rm"} {
			if _, err := switchLauncher([]string{"codex"}, map[string]string{bad: "x"}); err == nil {
				t.Errorf("expected error for invalid env key %q", bad)
			}
		}
	})
}

func TestPrepareChatSwitch(t *testing.T) {
	const chatRef = "claude:6f1c2a9e-0000-4000-8000-000000000001"

	t.Run("preset switch canonical with env and null prompt", func(t *testing.T) {
		repo := t.TempDir()
		targetDir := t.TempDir()
		t.Setenv("TMUX", "/tmp/tmux-1000/default,1,0")
		t.Setenv("TMUX_PANE", "%7")
		calls := withGig(t, testutil.GigStub{
			Switch: map[string]testutil.GigSwitch{
				chatRef + "|codex": {
					Mode:        "canonical",
					ExportID:    "261215-k8m2p4",
					CLI:         "codex",
					Model:       "gpt-6.3-astra",
					Effort:      "high",
					Chat:        "codex:9a12b3c4-0000-4000-8000-000000000002",
					Path:        "/home/u/.codex/sessions/rollout.jsonl",
					Argv:        []string{"codex", "resume", "9a12b3c4-0000-4000-8000-000000000002", "-m", "gpt-6.3-astra"},
					Env:         map[string]string{"CODEX_FLAG": "1"},
					StartPrompt: "argument",
				},
			},
		})

		got, err := PrepareChatSwitch(context.Background(), repo, chatRef, "codex", "claude", targetDir)
		if err != nil {
			t.Fatalf("PrepareChatSwitch: %v", err)
		}
		if got.Mode != TransferModeCanonical || got.CLI != "codex" || got.ExportID != "261215-k8m2p4" ||
			got.Model != "gpt-6.3-astra" || got.Effort != "high" ||
			got.Chat != "codex:9a12b3c4-0000-4000-8000-000000000002" ||
			got.StartPrompt != StartPromptArgument || got.Prompt != "" ||
			got.Cwd != targetDir || !reflect.DeepEqual(got.Env, map[string]string{"CODEX_FLAG": "1"}) {
			t.Errorf("prepared = %+v", got)
		}
		cs := calls()
		wantArgv := []string{"switch", chatRef, "--preset", "codex", "--cwd", targetDir, "--prepare", "--json"}
		if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, wantArgv) {
			t.Fatalf("gig calls = %+v, want %v", cs, wantArgv)
		}
		if _, ok := cs[0].Env["TMUX"]; ok {
			t.Error("gig saw TMUX")
		}
		if _, ok := cs[0].Env["TMUX_PANE"]; ok {
			t.Error("gig saw TMUX_PANE")
		}
	})

	t.Run("empty preset falls back to --cli", func(t *testing.T) {
		repo := t.TempDir()
		targetDir := t.TempDir()
		calls := withGig(t, testutil.GigStub{
			Switch: map[string]testutil.GigSwitch{
				"agy:6f1c2a9e-0000-4000-8000-000000000001|--cli:agy": {
					Mode:        "prompt",
					CLI:         "agy",
					Argv:        []string{"agy", "--prompt-interactive", "Load transcript"},
					StartPrompt: "flag:--prompt-interactive",
					Prompt:      "Load transcript",
				},
			},
		})
		got, err := PrepareChatSwitch(context.Background(), repo, "agy:6f1c2a9e-0000-4000-8000-000000000001", "", "agy", targetDir)
		if err != nil {
			t.Fatalf("PrepareChatSwitch: %v", err)
		}
		if got.Mode != TransferModePrompt || got.CLI != "agy" || got.Chat != "" || got.StartPrompt != "--prompt-interactive" || got.Prompt != "Load transcript" {
			t.Errorf("prepared = %+v", got)
		}
		cs := calls()
		wantArgv := []string{"switch", "agy:6f1c2a9e-0000-4000-8000-000000000001", "--cli", "agy", "--cwd", targetDir, "--prepare", "--json"}
		if len(cs) != 1 || !reflect.DeepEqual(cs[0].Argv, wantArgv) {
			t.Fatalf("gig calls = %+v, want %v", cs, wantArgv)
		}
	})

	t.Run("preset none resolves built-in via whoPreset", func(t *testing.T) {
		repo := t.TempDir()
		targetDir := t.TempDir()
		calls := withGig(t, testutil.GigStub{
			PresetLs: testutil.GigPresetsWithBuiltin("house", "claude", "house"),
			Switch: map[string]testutil.GigSwitch{
				chatRef + "|house": {
					Mode: "native",
					CLI:  "claude",
					Argv: []string{"claude", "--resume", "abc"},
				},
			},
		})
		got, err := PrepareChatSwitch(context.Background(), repo, chatRef, "none", "claude", targetDir)
		if err != nil {
			t.Fatalf("PrepareChatSwitch: %v", err)
		}
		if got.Mode != TransferModeNative || got.CLI != "claude" {
			t.Errorf("prepared = %+v", got)
		}
		cs := calls()
		if len(cs) != 2 || !reflect.DeepEqual(cs[0].Argv, []string{"preset", "ls", "--json"}) ||
			!reflect.DeepEqual(cs[1].Argv, []string{"switch", chatRef, "--preset", "house", "--cwd", targetDir, "--prepare", "--json"}) {
			t.Fatalf("gig calls = %+v", cs)
		}
	})

	t.Run("validation errors before exec", func(t *testing.T) {
		calls := withGig(t, testutil.GigStub{})
		for name, fn := range map[string]func() error{
			"bad chat ref":     func() error { _, e := PrepareChatSwitch(context.Background(), t.TempDir(), "../bad", "codex", "", "/tmp"); return e },
			"empty targetDir":  func() error { _, e := PrepareChatSwitch(context.Background(), t.TempDir(), chatRef, "codex", "", ""); return e },
			"bad preset name":  func() error { _, e := PrepareChatSwitch(context.Background(), t.TempDir(), chatRef, "--evil", "", "/tmp"); return e },
			"missing target":   func() error { _, e := PrepareChatSwitch(context.Background(), t.TempDir(), chatRef, "", "", "/tmp"); return e },
		} {
			err := fn()
			var ece *ExitCodeError
			if !errors.As(err, &ece) || ece.Code != ExitValidation {
				t.Errorf("%s: err = %v, want ExitValidation", name, err)
			}
		}
		if len(calls()) != 0 {
			t.Errorf("gig was called on validation failures: %+v", calls())
		}
	})

	t.Run("refusal exit 1 and 2 map to ValidationErr", func(t *testing.T) {
		for _, exitCode := range []int{1, 2} {
			withGig(t, testutil.GigStub{
				Switch: map[string]testutil.GigSwitch{
					chatRef: {Exit: exitCode, Message: "preset does not exist"},
				},
			})
			_, err := PrepareChatSwitch(context.Background(), t.TempDir(), chatRef, "codex", "", t.TempDir())
			var ece *ExitCodeError
			if !errors.As(err, &ece) || ece.Code != ExitValidation || !strings.Contains(ece.Msg, "preset does not exist") {
				t.Errorf("exit %d: err = %v, want ExitValidation carrying gig message", exitCode, err)
			}
		}
	})

	t.Run("missing gig maps to ErrGigMissing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := PrepareChatSwitch(context.Background(), t.TempDir(), chatRef, "codex", "", t.TempDir())
		if !errors.Is(err, ErrGigMissing) {
			t.Errorf("err = %v, want ErrGigMissing", err)
		}
	})

	t.Run("malformed, wrong schema, empty argv, invalid mode, invalid env key map to SubprocessErr", func(t *testing.T) {
		for name, sw := range map[string]testutil.GigSwitch{
			"bad json":        {Raw: "not json"},
			"wrong schema":    {Raw: `{"schema":2,"result":{"mode":"canonical","argv":["codex"]}}`},
			"missing result":  {Raw: `{"schema":1}`},
			"empty argv":      {Raw: `{"schema":1,"result":{"mode":"canonical","cli":"codex","argv":[]}}`},
			"invalid mode":    {Mode: "fork", Argv: []string{"codex"}},
			"unknown mode":    {Mode: "bogus", Argv: []string{"codex"}},
			"invalid env key": {Mode: "canonical", Argv: []string{"codex"}, Env: map[string]string{"BAD-KEY": "1"}},
		} {
			t.Run(name, func(t *testing.T) {
				withGig(t, testutil.GigStub{Switch: map[string]testutil.GigSwitch{chatRef: sw}})
				_, err := PrepareChatSwitch(context.Background(), t.TempDir(), chatRef, "codex", "", t.TempDir())
				var ece *ExitCodeError
				if !errors.As(err, &ece) || ece.Code != ExitSubprocess {
					t.Errorf("%s: err = %v, want ExitSubprocess", name, err)
				}
			})
		}
	})
}
