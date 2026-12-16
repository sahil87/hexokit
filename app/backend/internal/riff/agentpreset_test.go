package riff

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hexokit/internal/testutil"
)

func TestPickAgentPreset(t *testing.T) {
	cases := []struct {
		name                      string
		explicit, session, server string
		wantName, wantFrom        string
	}{
		{"explicit beats both options", "claude", "codex-review", "codex-workers", "claude", agentPresetFromExplicit},
		{"explicit none is still explicit", "none", "codex-review", "", "none", agentPresetFromExplicit},
		{"group beats workspace", "", "codex-review", "claude", "codex-review", AgentPresetFromGroup},
		{"workspace when the group has none", "", "", "claude", "claude", AgentPresetFromWorkspace},
		{"nothing set", "", "", "", "", ""},
		{"garbage group option is skipped, ladder continues", "", "a;b", "claude", "claude", AgentPresetFromWorkspace},
		{"leading-hyphen group option is skipped", "", "--evil", "", "", ""},
		{"garbage workspace option is skipped", "", "", "x y", "", ""},
		{"stale but well-formed name is kept (no membership check)", "", "removed-preset", "", "removed-preset", AgentPresetFromGroup},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			name, from := PickAgentPreset(tc.explicit, tc.session, tc.server)
			if name != tc.wantName || from != tc.wantFrom {
				t.Errorf("PickAgentPreset(%q, %q, %q) = (%q, %q), want (%q, %q)", tc.explicit, tc.session, tc.server, name, from, tc.wantName, tc.wantFrom)
			}
		})
	}
}

func stubPresetOptions(t *testing.T, sess, srv string, calls *int) {
	t.Helper()
	orig := readAgentPresetOptions
	readAgentPresetOptions = func(_ context.Context, server, session, callerTMUX string) (string, string) {
		*calls++
		return sess, srv
	}
	t.Cleanup(func() { readAgentPresetOptions = orig })
}

func TestResolveAgentPreset_skipsReadsForAnExplicitPick(t *testing.T) {
	var calls int
	stubPresetOptions(t, "codex-review", "claude", &calls)
	if got := ResolveAgentPreset(context.Background(), "none", "s", "g", ""); got != "none" || calls != 0 {
		t.Errorf("explicit: got %q after %d reads, want none after 0", got, calls)
	}
	if got := ResolveAgentPreset(context.Background(), "", "s", "g", ""); got != "codex-review" || calls != 1 {
		t.Errorf("ladder: got %q after %d reads, want codex-review after 1", got, calls)
	}
}

func TestSpawnAgentPreset(t *testing.T) {
	var calls int
	stubPresetOptions(t, "codex-review", "", &calls)
	ctx := context.Background()

	// A chat spawn (resume or fork) runs no ladder and passes nothing, even
	// with an explicit pick or a group option set.
	for _, o := range []Options{
		{Chat: "claude:0b9f3a64-1f3d-4d4e-8c3a-9b1f2a3c4d5e", ChatMode: ChatFork},
		{Chat: "claude:0b9f3a64-1f3d-4d4e-8c3a-9b1f2a3c4d5e", ChatMode: ChatResume, AgentPreset: "claude"},
	} {
		if got, err := spawnAgentPreset(ctx, o); got != "" || err != nil || calls != 0 {
			t.Errorf("chat spawn: got (%q, %v) after %d reads, want empty and no reads", got, err, calls)
		}
	}

	if got, err := spawnAgentPreset(ctx, Options{Server: "s", Session: "g"}); got != "codex-review" || err != nil {
		t.Errorf("fresh spawn: got (%q, %v), want the group option", got, err)
	}
	if got, err := spawnAgentPreset(ctx, Options{Server: "s", Session: "g", AgentPreset: "claude"}); got != "claude" || err != nil {
		t.Errorf("explicit pick: got (%q, %v), want claude", got, err)
	}
	if _, err := spawnAgentPreset(ctx, Options{AgentPreset: "--x"}); err == nil {
		t.Error("an explicit pick failing the allowlist must be a validation error")
	}
}

// stubTmuxLogAll logs every tmux call (`$*`, one per line) and answers the
// handful a checkout spawn makes. set-option exits setOptionExit.
func stubTmuxLogAll(log string, setOptionExit int) string {
	return "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> " + log + "\n" +
		"case \"$1\" in\n" +
		"  list-windows) exit 0 ;;\n" +
		"  new-window) echo '%1' ;;\n" +
		"  display-message) echo '@7' ;;\n" +
		"  set-option) exit " + itoaForTest(setOptionExit) + " ;;\n" +
		"  *) exit 0 ;;\n" +
		"esac\n"
}

func itoaForTest(n int) string { return strconv.Itoa(n) }

func tmuxLines(t *testing.T, log string) []string {
	t.Helper()
	data, _ := os.ReadFile(log)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func stampCalls(lines []string) []string {
	var out []string
	for _, l := range lines {
		if strings.HasPrefix(l, "set-option") && strings.Contains(l, "@rk_win_agent_preset") {
			out = append(out, l)
		}
	}
	return out
}

// TestSpawn_AgentPresetHandoff drives Spawn through stub gig and tmux binaries.
// The ladder name reaches gig as --preset; only an explicit pick is stamped on
// the new window's tab option; nothing carries an environment variable.
func TestSpawn_AgentPresetHandoff(t *testing.T) {
	const ref = "0b9f3a64-1f3d-4d4e-8c3a-9b1f2a3c4d5e"
	cases := []struct {
		name       string
		opts       Options
		wantPreset string // --preset passed to gig ("" = flag omitted)
		wantStamp  string // value stamped on the window ("" = no stamp)
	}{
		{"group option reaches gig but is not stamped", Options{}, "codex-review", ""},
		{"explicit pick beats the option and is stamped", Options{AgentPreset: "claude-codex"}, "claude-codex", "claude-codex"},
		{"explicit none is stamped and resolves to the built-in for gig", Options{AgentPreset: "none"}, "house", "none"},
		{"resume resolves and stamps nothing", Options{Chat: "claude:" + ref, ChatMode: ChatResume, AgentPreset: "claude"}, "", ""},
		{"fork resolves and stamps nothing", Options{Chat: "claude:" + ref, ChatMode: ChatFork}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tmuxLog := filepath.Join(dir, "tmux.log")
			testutil.WriteStub(t, dir, "tmux", stubTmuxLogAll(tmuxLog, 0))
			gigLog := testutil.WriteGig(t, dir, testutil.GigStub{PresetLs: testutil.GigPresetsWithBuiltin("house", "house")})
			t.Setenv("PATH", dir)
			t.Setenv("HOME", t.TempDir())
			var calls int
			stubPresetOptions(t, "codex-review", "", &calls)

			opts := tc.opts
			opts.RepoRoot = t.TempDir()
			opts.Where = "checkout"
			if _, err := Spawn(context.Background(), opts); err != nil {
				t.Fatalf("Spawn: %v", err)
			}

			var gotPreset string
			for _, c := range testutil.ReadGigCalls(t, gigLog) {
				for i, a := range c.Argv {
					if a == "--preset" && i+1 < len(c.Argv) {
						gotPreset = c.Argv[i+1]
					}
				}
				if _, set := c.Env["FAB_AGENT_PRESET"]; set {
					t.Errorf("gig saw FAB_AGENT_PRESET")
				}
			}
			if gotPreset != tc.wantPreset {
				t.Errorf("gig --preset = %q, want %q", gotPreset, tc.wantPreset)
			}

			lines := tmuxLines(t, tmuxLog)
			for _, l := range lines {
				if strings.HasPrefix(l, "new-window") && (strings.Contains(l, " -e ") || strings.Contains(l, "FAB_AGENT_PRESET")) {
					t.Errorf("new-window carries an env it must not: %q", l)
				}
			}
			stamps := stampCalls(lines)
			if tc.wantStamp == "" {
				if len(stamps) != 0 {
					t.Errorf("unexpected tab-option stamp(s): %v", stamps)
				}
			} else {
				if len(stamps) != 1 || !strings.HasPrefix(stamps[0], "set-option -w -t ") || !strings.HasSuffix(stamps[0], " @rk_win_agent_preset "+tc.wantStamp) {
					t.Errorf("stamps = %v, want one `set-option -w -t <window> @rk_win_agent_preset %s`", stamps, tc.wantStamp)
				}
			}
			if tc.opts.Chat != "" && calls != 0 {
				t.Errorf("a chat spawn read the preset options %d times, want 0", calls)
			}
		})
	}
}

// TestSpawn_ChatSwitchPresetStamping verifies ChatSwitch stamps
// @rk_win_agent_preset when AgentPreset is non-empty and skips the stamp when
// AgentPreset is empty (same-CLI switch).
func TestSpawn_ChatSwitchPresetStamping(t *testing.T) {
	const ref = "0b9f3a64-1f3d-4d4e-8c3a-9b1f2a3c4d5e"
	chat := "agy:" + ref
	for _, tc := range []struct {
		name        string
		agentPreset string
		wantStamp   string
	}{
		{"cross-preset switch stamps preset", "codex", "codex"},
		{"auto same-CLI switch omits stamp", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			tmuxLog := filepath.Join(dir, "tmux.log")
			testutil.WriteStub(t, dir, "tmux", stubTmuxLogAll(tmuxLog, 0))
			testutil.WriteGig(t, dir, testutil.GigStub{
				Switch: map[string]testutil.GigSwitch{
					chat: {
						Mode: "prompt",
						CLI:  "codex",
						Argv: []string{"codex", "resume", "abc"},
					},
				},
			})
			t.Setenv("PATH", dir)
			t.Setenv("HOME", t.TempDir())
			var calls int
			stubPresetOptions(t, "ignored-group-preset", "ignored-srv-preset", &calls)

			if _, err := Spawn(context.Background(), Options{
				RepoRoot:    t.TempDir(),
				Where:       "checkout",
				Chat:        chat,
				ChatMode:    ChatSwitch,
				AgentPreset: tc.agentPreset,
			}); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			if calls != 0 {
				t.Errorf("ChatSwitch must not read group/workspace preset options, got %d calls", calls)
			}
			stamps := stampCalls(tmuxLines(t, tmuxLog))
			if tc.wantStamp == "" {
				if len(stamps) != 0 {
					t.Errorf("unexpected tab-option stamp(s): %v", stamps)
				}
			} else if len(stamps) != 1 || !strings.HasSuffix(stamps[0], " @rk_win_agent_preset "+tc.wantStamp) {
				t.Errorf("stamps = %v, want @rk_win_agent_preset %s", stamps, tc.wantStamp)
			}
		})
	}
}

// A failing stamp is a warning: the window exists and the spawn succeeds.
func TestSpawn_TabStampFailureIsNotFatal(t *testing.T) {
	dir := t.TempDir()
	tmuxLog := filepath.Join(dir, "tmux.log")
	testutil.WriteStub(t, dir, "tmux", stubTmuxLogAll(tmuxLog, 1))
	testutil.WriteGig(t, dir, testutil.GigStub{})
	t.Setenv("PATH", dir)
	t.Setenv("HOME", t.TempDir())
	var calls int
	stubPresetOptions(t, "", "", &calls)

	res, err := Spawn(context.Background(), Options{RepoRoot: t.TempDir(), Where: "checkout", AgentPreset: "claude-codex"})
	if err != nil {
		t.Fatalf("Spawn failed on a stamp failure: %v", err)
	}
	if res.WindowID == "" {
		t.Errorf("Result = %+v, want the created window", res)
	}
	if len(stampCalls(tmuxLines(t, tmuxLog))) != 1 {
		t.Errorf("the stamp was not attempted")
	}
}

// The dialog's role reaches gig; no role means session.
func TestSpawn_RolePassthrough(t *testing.T) {
	for _, tc := range []struct{ role, want string }{{"", "session"}, {"review", "review"}} {
		t.Run("role="+tc.role, func(t *testing.T) {
			dir := t.TempDir()
			testutil.WriteStub(t, dir, "tmux", stubTmuxLogAll(filepath.Join(dir, "tmux.log"), 0))
			gigLog := testutil.WriteGig(t, dir, testutil.GigStub{})
			t.Setenv("PATH", dir)
			t.Setenv("HOME", t.TempDir())
			var calls int
			stubPresetOptions(t, "", "", &calls)
			if _, err := Spawn(context.Background(), Options{RepoRoot: t.TempDir(), Where: "checkout", Role: tc.role}); err != nil {
				t.Fatalf("Spawn: %v", err)
			}
			cs := testutil.ReadGigCalls(t, gigLog)
			if len(cs) == 0 || len(cs[0].Argv) < 2 || cs[0].Argv[0] != "who" || cs[0].Argv[1] != tc.want {
				t.Errorf("gig calls = %+v, want `who %s …`", cs, tc.want)
			}
		})
	}
}

// With a preset set on the spec, no pane of the tab is created with an
// environment variable: spawn argvs carry no -e.
func TestSpawnArgvsCarryNoEnv(t *testing.T) {
	spec := EffectiveSpec{
		Panes:       []PaneSpec{{Kind: PaneKindSkill, Value: "/a"}, {Kind: PaneKindCmd, Value: "just dev"}},
		Layout:      "even-horizontal",
		Launcher:    "claude",
		Provider:    "claude",
		Session:     "work",
		AgentPreset: "codex-workers",
	}
	for _, argv := range buildSpawnArgvs("/tmp/wt/alpha", "riff-alpha", spec) {
		if slices.Contains(argv, "-e") || strings.Contains(strings.Join(argv, " "), "FAB_AGENT_PRESET") {
			t.Errorf("spawn argv carries an env: %v", argv)
		}
	}
	capture := buildNewWindowCaptureArgs("/tmp/wt/alpha", "riff-alpha", spec)
	if slices.Contains(capture, "-e") || strings.Contains(strings.Join(capture, " "), "FAB_AGENT_PRESET") {
		t.Errorf("capture argv carries an env: %v", capture)
	}
}
