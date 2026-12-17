package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"hexokit/internal/mcp"
	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk mux — the tmux-substrate command family (docs/specs/cli-layering.md):
// operations that talk to tmux directly from the caller's context, with no
// daemon dependency. Fourteen members in two tiers, presented in three help
// groups (messaging / pane mechanics / server ops — the discoverability
// grouping docs/specs/agent-messaging.md settles). The pane-scoped tier takes the
// family's strict target grammar: `send` (deliver a message into an agent
// pane, gated on its @rk_agent_state) and `await` (block until a pane's agent
// state or a file signal fires) are the messaging pair; `capture` (scrollback
// capture with substrate-only enrichment), `kill` (agent-state-gated pane
// removal), and `process` (the pane's process tree with agent cross-check) are
// the substrate twins; `panes` and `sessions` are the server-wide enumeration
// queries — one row per pane / per session (with the name-derived role), no
// target. `inventory` combines session/pane facts across live servers. The operator tier: `new` creates a detached tmux
// server on a named socket, optionally marked @rk_ephemeral for the reap
// sweep; `adopt` converts an external server to rk-managed (stamp @rk_srv_managed,
// source the managed conf); `reap` is the operator-invoked janitor for leaked
// test servers; `snapshot` inspects and restores layout
// snapshots; `init-conf` scaffolds the tmux config; `guard` fronts the real
// tmux binary, refusing bare `kill-server` — the verb the installed PATH shim
// execs (tmux_guard.go). The old root-level forms (reaper, snapshot,
// init-conf) survive as hidden deprecation aliases at the root (reaper.go /
// snapshot.go / initconf.go); tmux-guard survives as a PERMANENT hidden alias
// (installed shims exec the literal name — see tmuxGuardAliasCmd).
//
// The family parent carries the shared persistent -L/--server flag (the
// `fab pane` pattern): every subcommand inherits it, but only the pane-scoped
// verbs and the `panes`/`sessions` enumerations consume it — the operator members reject
// an explicitly-set -L via
// muxRejectInheritedServerFlag rather than silently ignore it. `guard` is the
// exception: DisableFlagParsing means nothing is parsed and -L/-S flow
// verbatim into the tmux argv, where they are genuinely tmux's socket flags —
// so it does not call muxRejectInheritedServerFlag. Server resolution order:
// -L wins, else the caller's own server derived from the original $TMUX
// (socket basename — the same name ListServers and the -L primitives use),
// else the default server. `inventory` instead discovers all live servers
// when -L is omitted.

// The three rk mux help groups (docs/specs/agent-messaging.md § Surface and
// naming): messaging (send, await), pane mechanics (capture, kill, process,
// panes, sessions, inventory), server ops (new, adopt, reap, snapshot,
// upgrade-tmux, init-conf, guard).
const (
	muxGroupMessaging = "messaging"
	muxGroupMechanics = "mechanics"
	muxGroupServerOps = "serverops"
)

func newMuxCmd() *cobra.Command {
	var serverFlag string
	cmd := &cobra.Command{
		Use:   "mux",
		Short: "Tmux substrate operations (server create, messaging, pane capture/kill/process, pane/session enumeration, janitor, recovery, config scaffold, tmux guard)",
		Long: "Tmux substrate operations that talk to tmux directly from the caller's " +
			"context — no daemon dependency. `new` creates a detached tmux server on a " +
			"named socket, optionally marked ephemeral for the reap sweep; `send` " +
			"delivers a message into an agent's " +
			"pane gated on its " + tmux.AgentStateOption + ", paste-probing before Enter and " +
			"detecting post-Enter non-submission; `await` " +
			"blocks until a pane's agent state (or a file signal) fires; `capture` " +
			"prints a pane's scrollback with substrate context (cwd, reconciled agent " +
			"state); `kill` removes a pane, refusing a pane whose agent is active or " +
			"waiting unless --force; `process` shows the process tree running in a " +
			"pane; `panes` enumerates every pane on the server, one row per pane, " +
			"with substrate facts (window, command, cwd, reconciled agent state); " +
			"`sessions` enumerates the server's sessions with their name-derived " +
			"roles (user, or HexoKit infrastructure: pin/iso/control/operator/reserved). " +
			"`inventory` reads sessions and panes across all live servers in one bounded query. " +
			"`adopt` converts an external tmux server to rk-managed (stamp " +
			"@rk_srv_managed, source the managed config, roll back the stamp when the " +
			"reload fails). " +
			"`reap` reaps leaked test tmux servers and stale sockets by prefix; " +
			"`snapshot` inspects and restores layout snapshots; " +
			"`upgrade-tmux` safely snapshots, restarts, and restores older tmux servers via a detached worker; " +
			"`init-conf` scaffolds " +
			"the default tmux.conf and tmux.d/ drop-in directory; `guard` fronts the " +
			"real tmux binary, refusing a bare `kill-server` (no explicit -L/-S) — " +
			"the verb the installed PATH shim execs.",
	}

	cmd.PersistentFlags().StringVarP(&serverFlag, "server", "L", "",
		"tmux server name (pane-scoped verbs: send/await/capture/kill/process, and panes/sessions/inventory; inventory defaults to all live servers, other queries default: the caller's own server from $TMUX, else the default server)")
	cmd.AddGroup(
		&cobra.Group{ID: muxGroupMessaging, Title: "Messaging:"},
		&cobra.Group{ID: muxGroupMechanics, Title: "Pane mechanics:"},
		&cobra.Group{ID: muxGroupServerOps, Title: "Server ops:"},
	)

	sendCmd := newMuxSendCmd()
	awaitCmd := newMuxAwaitCmd()
	captureCmd := newMuxCaptureCmd()
	killCmd := newMuxKillCmd()
	processCmd := newMuxProcessCmd()
	panesCmd := newMuxPanesCmd()
	sessionsCmd := newMuxSessionsCmd()
	inventoryCmd := newMuxInventoryCmd()
	newCmd := newMuxNewCmd()
	adoptCmd := newMuxAdoptCmd()
	reapCmd := newReapCmd("reap", false)
	snapshotCmd := newSnapshotCmd(false)
	upgradeTmuxCmd := newMuxUpgradeTmuxCmd()
	initConfCmd := newInitConfCmd("init-conf", false)
	guardCmd := newTmuxGuardCmd("guard [tmux args...]")

	// GroupID is stamped here on the FAMILY instances only — never inside the
	// two-instance constructors (newReapCmd and kin): the hidden root aliases
	// those constructors also build are parented to root, which registers none
	// of these groups, and cobra panics at Execute on an undefined GroupID.
	for _, c := range []*cobra.Command{sendCmd, awaitCmd} {
		c.GroupID = muxGroupMessaging
	}
	for _, c := range []*cobra.Command{captureCmd, killCmd, processCmd, panesCmd, sessionsCmd, inventoryCmd} {
		c.GroupID = muxGroupMechanics
	}
	for _, c := range []*cobra.Command{newCmd, adoptCmd, reapCmd, snapshotCmd, upgradeTmuxCmd, initConfCmd, guardCmd} {
		c.GroupID = muxGroupServerOps
	}
	cmd.AddCommand(
		sendCmd, awaitCmd,
		captureCmd, killCmd, processCmd, panesCmd, sessionsCmd, inventoryCmd,
		newCmd, adoptCmd, reapCmd, snapshotCmd, upgradeTmuxCmd, initConfCmd, guardCmd,
	)
	return cmd
}

func muxServerFlagValue(cmd *cobra.Command) string {
	if cmd == nil {
		return ""
	}
	v, _ := cmd.Flags().GetString("server")
	return v
}

// muxRejectInheritedServerFlag refuses an explicitly-set inherited -L/--server
// on a mux member that does not consume it: only the pane-scoped verbs
// (send/await/capture/kill/process) and the `panes` enumeration scope by
// server, so silently ignoring the
// flag on reap/snapshot/init-conf would read as a server-scoped run while
// operating globally. The check keys on the flag's Changed state (not its
// value) so an unset flag never fires. On the root aliases there is no
// inherited --server at all, so the lookup misses and the call is a no-op.
func muxRejectInheritedServerFlag(cmd *cobra.Command) error {
	f := cmd.InheritedFlags().Lookup("server")
	if f == nil || !f.Changed {
		return nil
	}
	return usageError(fmt.Errorf("--server (-L) does not apply to %q — it scopes only the pane-scoped verbs (send/await/capture/kill/process) and the panes enumeration", cmd.CommandPath()))
}

// muxOriginalTMUXFn is the $TMUX seam (the present.go pattern): internal/tmux's
// init() strips $TMUX from the process, so the captured OriginalTMUX is fixed
// at package-init time and cannot be varied with t.Setenv.
var muxOriginalTMUXFn = func() string { return tmux.OriginalTMUX }

// muxServer resolves the tmux server the mux verbs target: -L wins; else the
// caller's own server derived from the original $TMUX socket basename; else the
// default server. The $TMUX derivation (not -S socket prefixing) keeps every
// downstream call on the internal/tmux -L primitives, so CLI and daemon address
// servers by the same names.
func muxServer(cmd *cobra.Command) string {
	if s := muxServerFlagValue(cmd); s != "" {
		return s
	}
	if mcp.IsToolChild(cmdContext(cmd)) {
		return "default"
	}
	tmuxEnv := muxOriginalTMUXFn()
	if tmuxEnv == "" {
		return "default"
	}
	socket := tmuxEnv
	if i := strings.IndexByte(socket, ','); i >= 0 {
		socket = socket[:i]
	}
	if socket == "" {
		return "default"
	}
	return filepath.Base(socket)
}
