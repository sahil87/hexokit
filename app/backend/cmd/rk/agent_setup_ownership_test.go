package main

import (
	"strings"
	"testing"
)

func TestHookOwnershipMatchesCompleteInstallerWrappers(t *testing.T) {
	const guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
	const set = `tmux set-option -pt "$TMUX_PANE" @rk_agent_state "idle:$(date +%s)`
	const end = `" 2>/dev/null || true'`
	const gen2 = guard + `"/opt/test/rk" agent-hook --agent claude idle 2>/dev/null || true'`
	for name, command := range map[string]string{
		"inline":               guard + set + end,
		"inline parent pid":    guard + set + ":$PPID" + end,
		"inline ancestor walk": guard + legacyPIDWalk + set + "${p:+:$p}" + end,
		"delegated":            gen2,
		"absolute shell":       "/bin/" + gen2,
		"family":               legacyAgentStateHookCommand("", "/opt/test/rk", "idle", "codex"),
		"family fallback":      legacyAgentStateHookCommand("/opt/test/launcher", "/opt/test/rk", "stamp", "claude"),
		"JSON":                 legacyAgentStateHookCommandJSON("", "/opt/test/rk", "active", "agy"),
		"JSON fallback":        legacyAgentStateHookCommandJSON("/opt/test/launcher", "/opt/test/rk", "idle", "agy"),
	} {
		t.Run(name, func(t *testing.T) {
			owned := func(cmd string) bool {
				_, ok := rkHandlerCommand(map[string]any{"type": "command", "command": cmd})
				return ok
			}
			if !owned(command) {
				t.Fatal("installer command was not recognized")
			}
			for _, modified := range []string{
				":; " + command,
				command + "; :",
				strings.Replace(command, "-c '", "-c ':; ", 1),
				strings.TrimSuffix(command, "'") + "; :'",
			} {
				if owned(modified) {
					t.Fatal("command with user-authored shell operations was claimed")
				}
			}
		})
	}
}

// Each case is the command text a release wrote into settings files, kept as a
// literal. Building these from today's generators would let a wrapper change
// drop an installed form out of recognition unnoticed: setup would then leave
// the old hook beside the new one and every event would write state twice.
func TestHookOwnershipCoversEveryReleasedWrapper(t *testing.T) {
	const (
		rk       = "/opt/homebrew/bin/rk"
		launcher = "/home/u/.local/share/rk/bin/run-kit"
	)
	lifecycle := []string{"active", "waiting", "idle"}
	withStamp := []string{"active", "waiting", "idle", "stamp"}
	forms := []struct {
		name     string
		gen      int
		template string
		states   []string
		agents   []string
	}{
		{
			name:     "v2.5.7 inline",
			gen:      hookGenInline,
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "STATE:$(date +%s)" 2>/dev/null || true'`,
			states:   lifecycle,
			agents:   []string{"claude"},
		},
		{
			name:     "v2.5.10 inline with parent pid",
			gen:      hookGenInline,
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "STATE:$(date +%s):$PPID" 2>/dev/null || true'`,
			states:   lifecycle,
			agents:   []string{"claude"},
		},
		{
			name:     "v2.5.11 inline with ancestor walk",
			gen:      hookGenInline,
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "AGENT" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "AGENT" ] || p=""; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "STATE:$(date +%s)${p:+:$p}" 2>/dev/null || true'`,
			states:   lifecycle,
			agents:   []string{"claude"},
		},
		{
			name:     "v2.5.12 agent-hook",
			gen:      hookGenAgentHook,
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + rk + `" agent-hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude"},
		},
		{
			name:     "v3.15.3 agent-hook under /bin/sh",
			gen:      hookGenAgentHook,
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + rk + `" agent-hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude"},
		},
		{
			name:     "v3.16.23 agent hook",
			gen:      hookGenFamily,
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude", "codex", "gemini"},
		},
		{
			name:     "v3.19.32 agent hook with JSON result",
			gen:      hookGenFamily,
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] && "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null; echo "{}"'`,
			states:   withStamp,
			agents:   []string{"agy"},
		},
		{
			name:     "v3.20.7 two-path agent hook",
			gen:      hookGenFamily,
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + launcher + `" agent hook --agent AGENT STATE 2>/dev/null || "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude", "codex", "gemini"},
		},
		{
			name:     "v3.20.7 two-path agent hook with JSON result",
			gen:      hookGenFamily,
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] && { "` + launcher + `" agent hook --agent AGENT STATE 2>/dev/null || "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null; }; echo "{}"'`,
			states:   withStamp,
			agents:   []string{"agy"},
		},
	}
	for _, form := range forms {
		for _, agent := range form.agents {
			for _, state := range form.states {
				command := strings.NewReplacer("AGENT", agent, "STATE", state).Replace(form.template)
				t.Run(form.name+"/"+agent+"/"+state, func(t *testing.T) {
					got, owned := rkHandlerCommand(map[string]any{"type": "command", "command": command})
					if !owned {
						t.Fatalf("released wrapper is not recognized as rk's: %s", command)
					}
					if got != command {
						t.Fatalf("rkHandlerCommand returned %q, want the command unchanged", got)
					}
					if gen := rkHookGeneration(command); gen != form.gen {
						t.Fatalf("rkHookGeneration = %d, want %d: %s", gen, form.gen, command)
					}
				})
			}
		}
	}
}

// The generation and the ownership verdict come from the wrapper's form alone.
// Text that only resembles another generation's marker, or a form no release
// wrote, must not change either.
func TestHookGenerationFollowsWrapperForm(t *testing.T) {
	const inline = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "idle:$(date +%s)" 2>/dev/null || true'`
	cases := []struct {
		name    string
		command string
		want    int
	}{
		{"current wrapper under a path naming the retired option",
			legacyAgentStateHookCommand("/opt/@rk_agent_state/bin/run-kit", "/opt/@rk_agent_state/bin/rk", "idle", "claude"), hookGenFamily},
		{"current wrapper under a path naming the old subcommand",
			legacyAgentStateHookCommand("", "/opt/rk agent-hook /bin/rk", "idle", "claude"), hookGenFamily},
		{"old wrapper for a path with a tab, which its release accepted",
			"sh -c '[ -n \"$TMUX_PANE\" ] || exit 0; \"/opt/tab\tdir/rk\" agent-hook --agent claude idle 2>/dev/null || true'", hookGenAgentHook},
		{"single-path wrapper for a path with a tab, which its releases accepted",
			legacyAgentStateHookCommand("", "/opt/tab\tdir/rk", "idle", "claude"), hookGenFamily},
		{"old wrapper for another registered provider",
			`/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "/opt/homebrew/bin/rk" agent-hook --agent codex stamp 2>/dev/null || true'`, hookGenAgentHook},
		{"two-path wrapper with a tab in the launcher, which its release refused",
			legacyAgentStateHookCommand("/opt/tab\tdir/run-kit", "/opt/homebrew/bin/rk", "idle", "claude"), 0},
		{"two-path wrapper with a tab in the fallback, which its release refused",
			legacyAgentStateHookCommand("/opt/homebrew/bin/run-kit", "/opt/tab\tdir/rk", "idle", "claude"), 0},
		{"two-path JSON wrapper with a tab, which its release refused",
			legacyAgentStateHookCommandJSON("/opt/tab\tdir/run-kit", "/opt/homebrew/bin/rk", "idle", "agy"), 0},
		{"old wrapper naming a process name (gemini's comm)",
			`sh -c '[ -n "$TMUX_PANE" ] || exit 0; "/opt/homebrew/bin/rk" agent-hook --agent node idle 2>/dev/null || true'`, 0},
		{"family wrapper naming a process name (kimi's comm)",
			`/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "/opt/homebrew/bin/rk" agent hook --agent kimi-code idle 2>/dev/null || true'`, 0},
		{"bare state write", "tmux set-option -p @rk_agent_state idle", 0},
		{"bare state write with a literal timestamp", `tmux set-option -pt "$TMUX_PANE" @rk_agent_state "idle:1" 2>/dev/null || true`, 0},
		{"inline wrapper with an added statement", strings.Replace(inline, "exit 0; ", "exit 0; p=$PPID; ", 1), 0},
		{"wrapper for a relative path", `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "rk" agent hook --agent claude idle 2>/dev/null || true'`, 0},
		{"wrapper for a provider no release emitted", `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "/opt/homebrew/bin/rk" agent hook --agent nobody idle 2>/dev/null || true'`, 0},
		{"unrelated command", "/usr/local/bin/guard.sh", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rkHookGeneration(tc.command); got != tc.want {
				t.Errorf("rkHookGeneration = %d, want %d: %s", got, tc.want, tc.command)
			}
			_, owned := rkHandlerCommand(map[string]any{"type": "command", "command": tc.command})
			if owned != (tc.want != 0) {
				t.Errorf("owned = %v, want %v: %s", owned, tc.want != 0, tc.command)
			}
		})
	}
}

// rkHandlerCommand reads one handler the way the recognizer tests probe it: a
// command handler whose command is a complete historical wrapper.
func rkHandlerCommand(value any) (string, bool) {
	handler := asMap(value)
	cmd, ok := handler["command"].(string)
	if !ok || (handler["type"] != nil && handler["type"] != "command") {
		return "", false
	}
	return cmd, rkHookGeneration(cmd) != 0
}
