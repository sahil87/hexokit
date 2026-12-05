package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Some installed settings contain the bare tmux write with a literal state or timestamp.
var bareLegacyStateSet = regexp.MustCompile(
	`^tmux set-option (-p ` + regexp.QuoteMeta(rkHookMarker) + ` (active|waiting|idle)|-pt "\$TMUX_PANE" ` +
		regexp.QuoteMeta(rkHookMarker) + ` "(active|waiting|idle):[0-9]+"( 2>/dev/null \|\| true)?)$`)

// The final inline installer walked up to the Claude process before stamping
// its pid. Claude was the only registered harness in that release.
const legacyPIDWalk = `p=$PPID; i=0; while [ $i -lt 3 ] && [ -n "$p" ] && [ "$(ps -o comm= -p "$p" 2>/dev/null)" != "claude" ]; do p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d " "); i=$((i+1)); done; [ "$(ps -o comm= -p "$p" 2>/dev/null)" = "claude" ] || p=""; `

func legacyOwnedHook(cmd string) bool {
	const guard = `sh -c '[ -n "$TMUX_PANE" ] || exit 0; `
	body, wrapped := strings.CutPrefix(cmd, guard)
	if !wrapped {
		return bareLegacyStateSet.MatchString(cmd)
	}
	// Match each historical wrapper including its state payload and closing
	// quote. A command before or after the tmux write makes it user-authored.
	for _, state := range []string{agentStateActive, agentStateWaiting, agentStateIdle} {
		set := `tmux set-option -pt "$TMUX_PANE" ` + rkHookMarker + ` "` + state + `:$(date +%s)`
		end := `" 2>/dev/null || true'`
		switch body {
		case set + end, set + ":$PPID" + end, "p=$PPID; " + set + end,
			legacyPIDWalk + set + "${p:+:$p}" + end:
			return true
		}
	}
	return false
}

var hookInvocation = regexp.MustCompile(`"(/[^"\r\n]+)" (agent-hook|agent hook) --agent ([a-z][a-z0-9-]*) (active|idle|waiting|stamp) `)

// Extract candidate parameters, then regenerate the entire wrapper. A prefix,
// suffix or additional shell operation belongs to the user and survives setup.
func delegatedOwnedHook(cmd string) bool {
	calls := hookInvocation.FindAllStringSubmatch(cmd, 3)
	if len(calls) < 1 || len(calls) > 2 {
		return false
	}
	first := calls[0]
	stable := calls[len(calls)-1][1]
	if validateHookPath(first[1]) != nil || validateHookPath(stable) != nil {
		return false
	}
	provider, state := first[3], first[4]
	if _, known := agentRuntimeForName(provider); !known {
		return false
	}
	if first[2] == "agent-hook" {
		body := fmt.Sprintf(`sh -c '[ -n "$TMUX_PANE" ] || exit 0; "%s" agent-hook --agent %s %s 2>/dev/null || true'`, stable, provider, state)
		return len(calls) == 1 && (cmd == body || cmd == "/bin/"+body)
	}
	launcher := ""
	if len(calls) == 2 {
		launcher = first[1]
	}
	return cmd == agentStateHookCommand(launcher, stable, state, provider) ||
		cmd == agentStateHookCommandJSON(launcher, stable, state, provider)
}

func rkHandlerCommand(value any) (string, bool) {
	handler := asMap(value)
	cmd, ok := handler["command"].(string)
	if !ok || (handler["type"] != nil && handler["type"] != "command") {
		return "", false
	}
	return cmd, rkOwnedHookCommand(cmd)
}

// rkOwnedHookCommand reports whether cmd is, in full, a wrapper the installer
// wrote. It is the one definition of ownership setup and doctor share: doctor
// must not report as rk's a command setup would leave in place.
func rkOwnedHookCommand(cmd string) bool {
	return legacyOwnedHook(cmd) || delegatedOwnedHook(cmd)
}
