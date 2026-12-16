package main

import (
	"context"
	"fmt"

	"hexokit/internal/daemon"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

// rk mux new <name> [--ephemeral] — create a detached tmux server on socket
// <name> through the same server-birth path the create-server API flow uses
// (tmux.CreateSession: env sanitization, CWD anchored to ServerBirthDir),
// with one session named <name>. An operator-tier member: the socket name is
// its positional argument, so an explicitly-set inherited -L is rejected (the
// reap/snapshot/init-conf pattern). A live server already answering on the
// socket refuses (exit 1, nothing touched); only the dead-socket sentinel
// (tmux.IsServerGone) proceeds — any other probe failure refuses too.
// --ephemeral marks the fresh server @rk_ephemeral 1 (tmux.EphemeralOption)
// before the command returns — and a failed mark best-effort kills the
// just-created server, so a --ephemeral invocation never leaves an unmarked
// scratch server behind. On success stdout carries exactly one report line:
// `created <name>`. Exit codes follow the toolkit convention: 0 success,
// 1 operational (collision, tmux failure, mark failure), 2 usage. No daemon
// dependency (the rk present pattern).

type muxNewOpts struct {
	ephemeral bool
	asJSON    bool
}

// muxNewReceipt is the --json success document: the report word the human
// line prints plus the flag echo, so the receipt says what was created.
type muxNewReceipt struct {
	Report    string `json:"report"`
	Server    string `json:"server"`
	Ephemeral bool   `json:"ephemeral"`
}

func newMuxNewCmd() *cobra.Command {
	var opts muxNewOpts
	cmd := &cobra.Command{
		Use:   "new <name> [--ephemeral]",
		Short: "Create a detached tmux server on socket <name>",
		Long: "Create a detached tmux server listening on socket <name>, with one " +
			"session named <name>, through run-kit's server-birth path (sanitized " +
			"environment, home-anchored CWD) — the sanctioned way for agents and " +
			"scripts to create scratch servers instead of improvising raw " +
			"new-session calls.\n\n" +
			"Pass --ephemeral to mark the new server " + tmux.EphemeralOption + " 1 before the " +
			"command returns, opting it into the `xk mux reap --ephemeral` bulk " +
			"cleanup sweep and out of layout-snapshot coverage. If the mark fails, " +
			"the just-created server is killed — a --ephemeral invocation never " +
			"leaves an unmarked server behind.\n\n" +
			"A live server already answering on <name> is a refusal (exit 1, " +
			"nothing touched); a dead or stale socket proceeds. stdout carries " +
			"exactly one report line: `created <name>`.",
		Example: `  xk mux new scratch1
  xk mux new scratch2 --ephemeral`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMuxNew(cmd, args[0], opts)
		},
	}
	cmd.Flags().BoolVar(&opts.ephemeral, "ephemeral", false,
		"Mark the new server "+tmux.EphemeralOption+" 1 (creator opt-out: reaped by xk mux reap --ephemeral, skipped by layout snapshots)")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false,
		"Emit the machine-readable envelope (exactly one JSON document on stdout)")
	return cmd
}

// muxNew*Fn are package-level seams so runMuxNew can be tested without a
// live tmux server (the mux_kill.go pattern); the defaults delegate to
// internal/tmux.
var (
	muxNewServerAliveFn = func(ctx context.Context, server string) error {
		return tmux.ServerAlive(ctx, server)
	}
	muxNewCreateSessionFn = func(name, cwd, server string) error {
		return tmux.CreateSession(name, cwd, server)
	}
	muxNewMarkEphemeralFn = func(ctx context.Context, server string) error {
		return tmux.MarkServerEphemeral(ctx, server)
	}
	muxNewKillServerFn = func(server string) error {
		return tmux.KillServer(server)
	}
)

// runMuxNew is the testable core: reject -L → validate → probe → create →
// (optionally) mark → report.
func runMuxNew(cmd *cobra.Command, name string, opts muxNewOpts) error {
	if err := muxRejectInheritedServerFlag(cmd); err != nil {
		return err
	}
	if msg := validate.ValidateServerName(name); msg != "" {
		return usageError(fmt.Errorf("invalid server name: %s", msg))
	}
	if name == daemon.ServerSocket {
		return fmt.Errorf("%s is the system workspace — choose a regular workspace name", daemon.ServerSocket)
	}

	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, muxCmdTimeout)
	defer cancel()

	// A live server on the socket refuses — creating over it would attach to
	// (or fight) someone else's server. Only the dead-socket sentinel
	// (tmux.IsServerGone: killed, never started, unreachable socket) proceeds
	// — new-session starts a fresh server over it. Any other probe failure
	// (timeout, tmux error) refuses too: an unclassifiable socket must not be
	// mutated on a guess.
	probeErr := muxNewServerAliveFn(ctx, name)
	if probeErr == nil {
		return fmt.Errorf("server %s is already running", name)
	}
	if !tmux.IsServerGone(probeErr) {
		return fmt.Errorf("probe server %s: %w", name, probeErr)
	}

	if err := muxNewCreateSessionFn(name, "", name); err != nil {
		return fmt.Errorf("create server %s: %w", name, err)
	}

	if opts.ephemeral {
		// Fresh bound derived from the parent (not the probe-consumed ctx): a
		// slow probe must not hand the mark an exhausted deadline — that would
		// kill a healthy just-created server for no tmux-side reason.
		markCtx, markCancel := context.WithTimeout(parent, muxCmdTimeout)
		defer markCancel()
		if err := muxNewMarkEphemeralFn(markCtx, name); err != nil {
			// A failed mark must not leave an unmarked scratch server behind
			// (that is the exact leak this verb exists to prevent) — the
			// server is milliseconds old and owned by this invocation.
			_ = muxNewKillServerFn(name)
			return fmt.Errorf("mark server %s ephemeral: %w", name, err)
		}
	}

	sink := newSink(cmd)
	if opts.asJSON {
		sink.JSONResult(muxNewReceipt{Report: "created", Server: name, Ephemeral: opts.ephemeral})
		return nil
	}
	sink.Dataf("created %s\n", name)
	return nil
}
