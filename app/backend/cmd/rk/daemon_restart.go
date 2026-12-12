package main

import (
	"context"
	"fmt"

	"rk/internal/daemon"
	"rk/internal/remote"

	"github.com/spf13/cobra"
)

// Seam vars for the calls the restart wrapper makes, so tests can drive
// outcomes without a tmux server or ssh — the package's established injection
// idiom (remotesPathFn). All sequencing lives in daemon.Restart; the CLI owns
// only flags, tunnel capture, outcome prints, and the post-restart reconnect
// (reconnect stays CLI-side: internal/remote imports internal/daemon, so the
// daemon package cannot own it without an import cycle).
var (
	daemonRestartFn = daemon.Restart
	listTunnelsFn   = remote.ListTunnels
	remoteConnectFn = remote.Connect
)

var daemonRestartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Restart the run-kit daemon",
	Long: `Restart the run-kit daemon — stop the running daemon (if any) then start
a new one.

Without --force, behaves like the historical 'run-kit serve --restart'. If the port
is held by a non-daemon process at the start step, the underlying port-probe
refusal surfaces.

With --force, after stopping the daemon the port is probed and any non-daemon
holder is SIGTERMed BEFORE the new daemon is started. Refuses to --force-kill
the run-kit daemon itself (defensive — should not happen after a successful Stop).

Every start reads a fresh environment from your login shell (<shell> -lc, the
same way autostart starts the daemon) and applies it to the rk-daemon tmux
server, so changes to ~/.zprofile (or ~/.bash_profile, config.fish) reach the
daemon and everything it starts afterwards. Sessions that are already running
beside the daemon (code-server, remote tunnels, the gui desktop) keep their
environment until they restart; --full restarts them too.

With --full, resets the tmux server itself: the ENTIRE rk-daemon tmux server is
killed between stop and start — including the sibling sessions (rk-jobs,
rk-code-server, rk-remotes) and the control anchor — so the start births a
genuinely fresh tmux server (also the way to pick up a new tmux binary or
recover a wedged server). Remote tunnels whose windows were up are reconnected
after the start (failures are reported but do not fail the restart). Refuses to
run from a pane inside the rk-daemon server, where the kill would take down the
invoking pane mid-restart.

The daemon resolves its port from config.yaml ('port:') plus RK_PORT at start
time, so editing either and running 'run-kit daemon restart' moves it.

With --via-launchd (macOS only), the stop, --full and --force steps run in this
process as usual, and only the start goes through a one-off launchd job, so the
new daemon, its tmux server and every agent get their own resource coalition
rather than this process's. See 'run-kit daemon start --help'.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		force, _ := cmd.Flags().GetBool("force")
		full, _ := cmd.Flags().GetBool("full")

		viaLaunchd, err := requireViaLaunchd(cmd)
		if err != nil {
			return err
		}
		opts := daemon.RestartOptions{Force: force, Full: full}
		if viaLaunchd {
			opts.Start = func() error { return startThroughLaunchd(cmd, cmd.ErrOrStderr()) }
		}

		// Capture the up-tunnel set BEFORE anything dies: tunnel state is
		// derived from the rk-remotes windows, which --full is about to kill.
		var reconnect []string
		if full {
			reconnect = upRemoteNames(cmd.Context(), cmd)
		}

		if err := daemonRestartFn(opts); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "run-kit daemon started (%s/%s/%s)\n",
			daemon.ServerSocket, daemon.SessionName, daemon.WindowName)

		reconnectRemotes(cmd, reconnect)
		return nil
	},
}

// upRemoteNames derives the registered remotes whose tunnel windows are
// currently up — the set --full reconnects after the fresh start. Store or
// derivation problems degrade to a warning and an empty set: the restart's
// own contract must not fail on remote bookkeeping.
func upRemoteNames(ctx context.Context, cmd *cobra.Command) []string {
	path, err := remotesPathFn()
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping remote-tunnel reconnect (store path: %v)\n", err)
		return nil
	}
	f, err := remote.Load(path)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: skipping remote-tunnel reconnect (loading remotes: %v)\n", err)
		return nil
	}
	if len(f.Remotes) == 0 {
		return nil
	}
	tunnels := listTunnelsFn(ctx)
	var up []string
	for _, r := range f.Remotes {
		if tunnels[r.Name] {
			up = append(up, r.Name)
		}
	}
	return up
}

// reconnectRemotes re-runs the idempotent connect flow for each previously-up
// remote. Per-remote failures warn and continue — the restart succeeded; a
// dead remote box has its own recovery (`rk remote connect <name>`). Output
// splits per Principle 9, mirroring `rk remote connect`'s sink routing:
// progress, installed/updated notices, and warnings are stderr chatter; the
// per-remote reconnected-origin outcome line is stdout data.
func reconnectRemotes(cmd *cobra.Command, names []string) {
	if len(names) == 0 {
		return
	}
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
	path, pathErr := remotesPathFn()
	for _, name := range names {
		fmt.Fprintf(errOut, "Reconnecting remote %s...\n", name)
		err := pathErr
		if err == nil {
			var res remote.ConnectResult
			res, err = remoteConnectFn(cmd.Context(), path, name, displayVersion(), func(format string, a ...any) {
				fmt.Fprintf(errOut, "  "+format+"\n", a...)
			})
			if err == nil {
				if res.Installed {
					fmt.Fprintf(errOut, "installed rk v%s on %s\n", res.RemoteVersion, name)
				}
				if res.Updated {
					fmt.Fprintf(errOut, "updated rk on %s to v%s\n", name, res.RemoteVersion)
				}
				fmt.Fprintf(out, "Reconnected remote %s (%s)\n", name, res.Origin)
				continue
			}
		}
		fmt.Fprintf(errOut, "warning: reconnecting remote %s failed: %v — run `rk remote connect %s`\n", name, err, name)
	}
}

func init() {
	daemonRestartCmd.Flags().BoolP("force", "f", false, "SIGTERM a non-daemon port holder between stop and start")
	daemonRestartCmd.Flags().Bool(viaLaunchdFlag, false, "Start the new daemon through a one-off launchd job so it gets its own resource coalition (macOS only)")
	daemonRestartCmd.Flags().Bool("full", false, "Reset the tmux server itself: kill the whole rk-daemon server (siblings included) and reconnect previously-up remote tunnels")
}
