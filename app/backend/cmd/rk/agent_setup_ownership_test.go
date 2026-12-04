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
