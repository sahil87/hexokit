package main

import (
	"fmt"

	"rk/internal/daemon"

	"github.com/spf13/cobra"
)

// daemonRestartFn is the seam for daemon.Restart so CLI tests can assert
// flags → options mapping without a live tmux server.
var daemonRestartFn = daemon.Restart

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
beside the daemon (code-server, the gui desktop) keep their environment until
they restart; --full restarts them too.

With --full, resets the tmux server itself: the ENTIRE rk-daemon tmux server is
killed between stop and start — including the sibling sessions (rk-jobs,
rk-code-server) and the control anchor — so the start births a genuinely fresh
tmux server (also the way to pick up a new tmux binary or recover a wedged
server). Refuses to run from a pane inside the rk-daemon server, where the
kill would take down the invoking pane mid-restart.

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

		if err := daemonRestartFn(opts); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "run-kit daemon started (%s/%s/%s)\n",
			daemon.ServerSocket, daemon.SessionName, daemon.WindowName)
		return nil
	},
}

func init() {
	daemonRestartCmd.Flags().BoolP("force", "f", false, "SIGTERM a non-daemon port holder between stop and start")
	daemonRestartCmd.Flags().Bool(viaLaunchdFlag, false, "Start the new daemon through a one-off launchd job so it gets its own resource coalition (macOS only)")
	daemonRestartCmd.Flags().Bool("full", false, "Reset the tmux server itself: kill the whole rk-daemon server (siblings included)")
}
