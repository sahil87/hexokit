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
		"family":               agentStateHookCommand("", "/opt/test/rk", "idle", "codex"),
		"family fallback":      agentStateHookCommand("/opt/test/launcher", "/opt/test/rk", "stamp", "claude"),
		"JSON":                 agentStateHookCommandJSON("", "/opt/test/rk", "active", "agy"),
		"JSON fallback":        agentStateHookCommandJSON("/opt/test/launcher", "/opt/test/rk", "idle", "agy"),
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
		template string
		states   []string
		agents   []string
	}{
		{
			name:     "v2.5.7 inline",
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "STATE:$(date +%s)" 2>/dev/null || true'`,
			states:   lifecycle,
			agents:   []string{"claude"},
		},
		{
			name:     "v2.5.10 inline with parent pid",
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "STATE:$(date +%s):$PPID" 2>/dev/null || true'`,
			states:   lifecycle,
			agents:   []string{"claude"},
		},
		{
			name:     "v2.5.11 inline with ancestor walk",
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "AGENT" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "AGENT" ] || p=""; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "STATE:$(date +%s)${p:+:$p}" 2>/dev/null || true'`,
			states:   lifecycle,
			agents:   []string{"claude"},
		},
		{
			name:     "v2.5.12 agent-hook",
			template: `sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + rk + `" agent-hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude"},
		},
		{
			name:     "v3.15.3 agent-hook under /bin/sh",
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + rk + `" agent-hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude"},
		},
		{
			name:     "v3.16.23 agent hook",
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude", "codex", "gemini"},
		},
		{
			name:     "v3.19.32 agent hook with JSON result",
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] && "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null; echo "{}"'`,
			states:   withStamp,
			agents:   []string{"agy"},
		},
		{
			name:     "v3.20.7 two-path agent hook",
			template: `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "` + launcher + `" agent hook --agent AGENT STATE 2>/dev/null || "` + rk + `" agent hook --agent AGENT STATE 2>/dev/null || true'`,
			states:   withStamp,
			agents:   []string{"claude", "codex", "gemini"},
		},
		{
			name:     "v3.20.7 two-path agent hook with JSON result",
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
				})
			}
		}
	}
}
