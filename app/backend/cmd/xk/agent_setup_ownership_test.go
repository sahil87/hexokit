package main

import (
	"strings"
	"testing"

	"hexokit/internal/gigfacts"
)

// Each case is the command text a release wrote into settings files, kept as a
// literal. Teardown must recognize every one of them, or an old hook survives
// beside gig's and every event writes state twice.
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
					if !legacyHookCommand(command) {
						t.Fatalf("released wrapper is not recognized as an old entry: %s", command)
					}
				})
			}
		}
	}
}

// gig's own installed line calls the same `agent hook --agent` invocation, but
// it carries gig's mark and is never an old entry; unrelated commands are not
// either.
func TestLegacyHookCommandSparesGigAndOthers(t *testing.T) {
	argv := strings.Join(gigfacts.HookArgv("/opt/homebrew/bin/xk"), " ")
	gigLine := "/bin/sh -c '( " + argv + " ) >/dev/null 2>&1; exit 0' gig-events:hexokit"
	for _, cmd := range []string{
		gigLine,
		"/usr/local/bin/guard.sh",
		"/usr/bin/telemetry --note agent-hook-fired",
		"echo rk run-kit work fork",
		"tmux show-options -pqv @rk_agent_state",
		"tmux set-option -p @rk_agent_state_history active",
		"grep -F 'set-option -p @rk_agent_state' settings.history >> hook-audit.log",
		`tmux set-option -pt "$TMUX_PANE" @my_status "#{@rk_agent_state}"`,
	} {
		if legacyHookCommand(cmd) {
			t.Errorf("claimed as an old entry: %s", cmd)
		}
	}
}

// The inline form is recognized by what the old installers wrote — their
// $TMUX_PANE guard and their write together — so a person's own command that
// mentions set-option or the option is never claimed, quoted or not.
func TestLegacyInlineWriteNeedsTheInstallerForm(t *testing.T) {
	for _, cmd := range []string{
		"tmux set-option -p @rk_agent_state active",
		"grep -F 'tmux set-option -p @rk_agent_state' settings.history >> hook-audit.log",
		`grep -F 'tmux set-option -pt "$TMUX_PANE" @rk_agent_state ' notes`,
		`sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux show-options -pqv @rk_agent_state'`,
		`[ -n "$TMUX_PANE" ] || exit 0; grep -F 'tmux set-option -pt "$TMUX_PANE" @rk_agent_state ' settings.history >> hook-audit.log`,
		`sh -c '[ -n "$TMUX_PANE" ] || exit 0; tmux set-option -pt "$TMUX_PANE" @rk_agent_state "idle:$(date +%s)" 2>/dev/null || true'; echo done`,
	} {
		if legacyHookCommand(cmd) {
			t.Errorf("claimed as an old entry: %s", cmd)
		}
	}
}
