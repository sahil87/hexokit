package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// The generation of an installer wrapper, as `rk doctor` reports it. Zero means
// the command is not an installer wrapper.
const (
	hookGenInline    = 1 // writes the retired option itself
	hookGenAgentHook = 2 // delegates through the `agent-hook` root alias
	hookGenFamily    = 3 // delegates through `agent hook`
)

// The final inline installer walked up to the Claude process before stamping
// its pid. Claude was the only registered harness in that release.
const legacyPIDWalk = `p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "claude" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "claude" ] || p=""; `

func legacyOwnedHook(cmd string) bool {
	const guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
	body, wrapped := strings.CutPrefix(cmd, guard)
	if !wrapped {
		return false
	}
	// Match each historical wrapper including its state payload and closing
	// quote. A command before or after the tmux write makes it user-authored.
	for _, state := range []string{agentStateActive, agentStateWaiting, agentStateIdle} {
		set := `tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)`
		end := `" 2>/dev/null || true'`
		switch body {
		case set + end, set + ":$PPID" + end, legacyPIDWalk + set + "${p:+:$p}" + end:
			return true
		}
	}
	return false
}

var hookInvocation = regexp.MustCompile(`"(/[^"]+)" (agent-hook|agent hook) --agent ([a-z][a-z0-9-]*) (active|idle|waiting|stamp) `)

// singlePathHookPath reports whether a release that wrote single-path wrappers
// would have embedded path. It is validateHookPath without the
// control-character rule, which arrived with the two-path wrapper: a wrapper
// an earlier release wrote must still be recognised, or setup would install a
// second hook beside it.
func singlePathHookPath(path string) bool {
	return filepath.IsAbs(path) && !strings.ContainsAny(path, hookUnsafePathChars)
}

// registeredProvider reports whether name is a provider token of the runtime
// registry. Wrappers carry the provider token, never a process name, so the
// comm aliases agentRuntimeForName also resolves do not count here.
func registeredProvider(name string) bool {
	for _, rt := range agentRuntimes() {
		if rt.provider == name {
			return true
		}
	}
	return false
}

// installerHookPaths returns the binary paths an installer wrapper execs, in
// order: the launcher first when there are two.
func installerHookPaths(cmd string) []string {
	var paths []string
	for _, call := range hookInvocation.FindAllStringSubmatch(cmd, 3) {
		paths = append(paths, call[1])
	}
	return paths
}

// Extract candidate parameters, then regenerate the entire wrapper. A prefix,
// suffix or additional shell operation belongs to the user and survives setup.
// Returns the wrapper's generation, or zero.
func delegatedHookGeneration(cmd string) int {
	calls := hookInvocation.FindAllStringSubmatch(cmd, 3)
	if len(calls) < 1 || len(calls) > 2 {
		return 0
	}
	first := calls[0]
	stable := calls[len(calls)-1][1]
	if len(calls) == 2 {
		// Two-path wrappers have only ever been written under today's rules.
		if validateHookPath(first[1]) != nil || validateHookPath(stable) != nil {
			return 0
		}
	} else if !singlePathHookPath(stable) {
		return 0
	}
	provider, state := first[3], first[4]
	if !registeredProvider(provider) {
		return 0
	}
	if first[2] == "agent-hook" {
		body := fmt.Sprintf(`sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent-hook --agent %s %s 2>/dev/null || true'`, stable, provider, state)
		if len(calls) == 1 && (cmd == body || cmd == "/bin/"+body) {
			return hookGenAgentHook
		}
		return 0
	}
	launcher := ""
	if len(calls) == 2 {
		launcher = first[1]
	}
	if cmd == agentStateHookCommand(launcher, stable, state, provider) ||
		cmd == agentStateHookCommandJSON(launcher, stable, state, provider) {
		return hookGenFamily
	}
	return 0
}

// rkHookGeneration reports which installer generation wrote cmd, or zero when
// cmd is not, in full, a wrapper a release wrote. It is the one definition of
// ownership setup and doctor share: doctor must not report as rk's a command
// setup would leave in place, and the generation follows from the wrapper
// form, so nothing inside a quoted path can change it.
func rkHookGeneration(cmd string) int {
	if legacyOwnedHook(cmd) {
		return hookGenInline
	}
	return delegatedHookGeneration(cmd)
}

func rkHandlerCommand(value any) (string, bool) {
	handler := asMap(value)
	cmd, ok := handler["command"].(string)
	if !ok || (handler["type"] != nil && handler["type"] != "command") {
		return "", false
	}
	return cmd, rkHookGeneration(cmd) != 0
}
