package main

import (
	"context"
	"fmt"

	"hexokit/internal/tmux"

	"github.com/spf13/cobra"
)

// rk mux kill <target> — kill a pane, gated on its reconciled @rk_agent_state
// (rk's twin is safer than fab's ungated `fab pane kill`): `active` and
// `waiting` panes REFUSE — never kill a working agent, and never silently drop
// a pane holding a pending human question; `idle` and unknown kill. A pane
// residing on a PROTECTED server (rk-daemon by derivation, or @rk_protected)
// is likewise refused. --force skips both gates (the target's existence is
// still validated). Refusals name the reason on stderr, exit 1, and perform
// no tmux mutation. On success stdout carries exactly one report line:
// `killed %N`. Exit codes follow the toolkit convention: 0 success,
// 1 operational (refusal, missing pane, tmux failure), 2 usage. No daemon
// dependency (the rk present pattern).

type muxKillOpts struct {
	force  bool
	asJSON bool
}

// muxKillReceipt is the --json success document: the report word and the
// resolved pane id the human line prints.
type muxKillReceipt struct {
	Report string `json:"report"`
	Target string `json:"target"`
}

func newMuxKillCmd() *cobra.Command {
	var opts muxKillOpts
	cmd := &cobra.Command{
		Use:   "kill <target> [--force]",
		Short: "Kill a pane, gated on its agent state and server protection",
		Long: "Kill the target pane, gated on its reconciled " + tmux.AgentStateOption + ": a pane " +
			"whose agent is active or waiting (a pending human question) is refused " +
			"— the refusal names the state on stderr, exits 1, and touches nothing. " +
			"Idle and uninstrumented panes are killed. A pane on a protected server " +
			"(rk-daemon, or one marked " + tmux.ProtectedOption + ") is refused the same way. " +
			"--force skips both gates; the target's existence is still validated.\n\n" +
			"Targets: %N (pane), @N (window — resolves to its agent pane), " +
			"=session:window (exact). Bare session:window names are rejected.",
		Example: `  xk mux kill %12
  xk mux kill %12 --force
  xk mux kill @3`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMuxKill(cmd, args[0], opts)
		},
	}
	cmd.Flags().BoolVar(&opts.force, "force", false,
		"Skip the agent-state and protected-server gates (the target must still exist)")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false,
		"Emit the machine-readable envelope (exactly one JSON document on stdout)")
	return cmd
}

// muxKill*Fn are package-level seams so runMuxKill can be tested without a
// live tmux server (the mux_send.go pattern); the defaults delegate to
// internal/tmux.
var (
	muxKillAgentStateFn = func(ctx context.Context, paneID, server string) (tmux.AgentState, error) {
		return tmux.PaneAgentState(ctx, paneID, server)
	}
	muxKillPaneExistsFn = func(ctx context.Context, paneID, server string) (bool, error) {
		return tmux.PaneExists(ctx, paneID, server)
	}
	muxKillPaneFn = func(ctx context.Context, paneID, server string) error {
		return tmux.KillPaneCtx(ctx, paneID, server)
	}
	muxKillGuardedServerFn = func(ctx context.Context, server string) (bool, error) {
		return tmux.IsGuardedServer(ctx, server)
	}
)

// runMuxKill is the testable core: parse → resolve → gate → kill → report.
func runMuxKill(cmd *cobra.Command, target string, opts muxKillOpts) error {
	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	res, err := resolveMuxTarget(parent, target, muxServerFlagValue(cmd), cmd.Flags().Changed("server"), nil)
	if err != nil {
		return err
	}
	if !res.IsSelf {
		return dispatchRemoteTarget(cmd, []string{target}, 0, false, res)
	}
	pt, err := tmux.ParsePaneTarget(res.localMuxTarget())
	if err != nil {
		return usageError(err)
	}

	ctx, cancel := context.WithTimeout(parent, muxCmdTimeout)
	defer cancel()

	server := res.Server
	if server == "" {
		server = muxServer(cmd)
	}
	sink := newSink(cmd)

	paneID, err := resolvePaneTarget(ctx, pt, server)
	if err != nil {
		return err
	}

	// The agent-state and protected-server gates. --force skips both but the
	// target's existence is still validated (the mux_send.go --force pattern).
	if opts.force {
		ok, err := muxKillPaneExistsFn(ctx, paneID, server)
		if err != nil {
			return fmt.Errorf("check target pane: %w", err)
		}
		if !ok {
			return fmt.Errorf("pane %s does not exist", paneID)
		}
	} else {
		guarded, err := muxKillGuardedServerFn(ctx, server)
		if err != nil {
			return fmt.Errorf("read server protection: %w", err)
		}
		if guarded {
			return fmt.Errorf("refusing to kill pane %s: server %s is protected (use --force to kill anyway)", paneID, server)
		}
		state, err := muxKillAgentStateFn(ctx, paneID, server)
		if err != nil {
			return fmt.Errorf("read agent state: %w", err)
		}
		//exhaustive:enforce
		switch state {
		case tmux.AgentStateActive, tmux.AgentStateWaiting:
			return fmt.Errorf("refusing to kill pane %s: agent is %s (use --force to kill anyway)", paneID, state)
		case tmux.AgentStateIdle, tmux.AgentStateUnknown:
			// An idle or unreadable agent state does not block the kill.
		}
	}

	if err := muxKillPaneFn(ctx, paneID, server); err != nil {
		return fmt.Errorf("kill-pane: %w", err)
	}
	if opts.asJSON {
		sink.JSONResult(muxKillReceipt{Report: "killed", Target: paneID})
		return nil
	}
	sink.Dataf("killed %s\n", paneID)
	return nil
}
