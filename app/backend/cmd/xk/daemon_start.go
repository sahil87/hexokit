package main

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"

	"hexokit/internal/config"
	"hexokit/internal/daemon"
	"hexokit/internal/daemon/autostart"
	"hexokit/internal/ports"

	"github.com/spf13/cobra"
)

// Cmd-level seam vars over the port-owner machinery (internal/ports) and the
// daemon self-recognition predicate (internal/daemon), so tests stub at this
// layer without spawning lsof/ss or touching tmux — the package's established
// injection idiom.
var (
	findPortOwnerFn  = ports.FindPortOwner
	terminateOwnerFn = ports.TerminateOwner
	ownerIsDaemonFn  = daemon.OwnerIsDaemon
	daemonStartFn    = daemon.Start
	// daemonIsRunningFn backs the in-process already-running check that
	// precedes a launchd-spawned start.
	daemonIsRunningFn = daemon.IsRunning
	// startViaLaunchdFn runs the start through the one-off launchd job.
	startViaLaunchdFn = autostart.StartViaLaunchd
)

// viaLaunchdGOOS is the runtime.GOOS seam for --via-launchd's macOS gate.
var viaLaunchdGOOS = runtime.GOOS

const viaLaunchdFlag = "via-launchd"

// requireViaLaunchd fails fast, before any launchd or daemon work, when
// --via-launchd was asked for off macOS.
func requireViaLaunchd(cmd *cobra.Command) (bool, error) {
	if on, _ := cmd.Flags().GetBool(viaLaunchdFlag); !on {
		return false, nil
	}
	if viaLaunchdGOOS != "darwin" {
		return false, errors.New("--via-launchd is only available on macOS")
	}
	return true, nil
}

// startThroughLaunchd runs the launchd start job and relays that run's log
// output to w.
func startThroughLaunchd(cmd *cobra.Command, w io.Writer) error {
	out, err := startViaLaunchdFn(cmd.Context())
	if err != nil {
		return err
	}
	if out != "" {
		fmt.Fprintln(w, out)
	}
	return nil
}

// portInUseSubstring is the marker substring present in the daemon-package
// port-probe refusal error. The --force path uses it to decide whether the
// underlying Start() failure is the port-in-use mode (eligible for owner kill)
// or some other failure (return as-is).
const portInUseSubstring = "already serving on"

func newDaemonStartCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Start the HexoKit daemon",
		Long: `Start the HexoKit daemon — an xk serve instance running in a dedicated
rk-daemon tmux session.

Without --force, behaves like the historical 'xk serve -d': calls daemon.Start()
and surfaces the port-probe refusal if another process holds the port.

With --force, on a port-in-use refusal: locates the port owner via lsof/ss and
SIGTERMs it (with graceful-then-forceful escalation), then retries the start.
Refuses to --force-kill the HexoKit daemon itself.

The daemon resolves its port from config.yaml ('port:') plus RK_PORT at start
time, so editing either and running 'xk daemon restart' moves it.

Every start reads a fresh environment from your login shell (<shell> -lc) and
applies it to the rk-daemon tmux server; see 'xk daemon restart --help'.

With --via-launchd (macOS only), the daemon is started by a one-off launchd job
in your gui domain instead of as a child of this process, so the daemon, its
tmux server and every agent get their own resource coalition and Activity
Monitor's Energy tab does not charge them to the app that ran this command.
Waits up to 25 seconds for the job and reports its exit code and log. Cannot be
combined with --force.

With --if-not-running, an already-running daemon is success (exit 0) rather
than an error; every other failure still exits non-zero. This is the form an
OS autostart job runs ('xk daemon autostart').`,
		RunE: func(cmd *cobra.Command, args []string) error {
			force, _ := cmd.Flags().GetBool("force")
			ifNotRunning, _ := cmd.Flags().GetBool("if-not-running")

			viaLaunchd, err := requireViaLaunchd(cmd)
			if err != nil {
				return err
			}
			if viaLaunchd {
				if daemonIsRunningFn() {
					if ifNotRunning {
						fmt.Fprintln(cmd.OutOrStdout(), "HexoKit daemon already running")
						return nil
					}
					return daemon.ErrAlreadyRunning
				}
				return startThroughLaunchd(cmd, cmd.OutOrStdout())
			}

			err = daemonStartFn()
			if ifNotRunning && errors.Is(err, daemon.ErrAlreadyRunning) {
				fmt.Fprintln(cmd.OutOrStdout(), "HexoKit daemon already running")
				return nil
			}
			if err == nil {
				fmt.Fprintf(cmd.OutOrStdout(), "HexoKit daemon started (%s/%s/%s)\n",
					daemon.ServerSocket, daemon.SessionName, daemon.WindowName)
				return nil
			}
			if !force || !isPortInUseErr(err) {
				return err
			}

			cfg := config.Load()
			owner, lookupErr := findPortOwnerFn(cmd.Context(), cfg.Host, cfg.Port)
			if lookupErr != nil {
				return fmt.Errorf("port held but owner lookup failed: %w (original: %v)", lookupErr, err)
			}
			if owner == nil {
				// Port appears free now — original Start() error is the source of truth.
				return err
			}
			if ownerIsDaemonFn(owner) {
				return errors.New("daemon already running on port; refusing to --force-kill self")
			}
			if killErr := terminateOwnerFn(cmd.Context(), owner); killErr != nil {
				return fmt.Errorf("--force kill of PID %d (%s) failed: %w", owner.PID, owner.Command, killErr)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Killed port owner: PID %d (%s)\n", owner.PID, owner.Command)

			if err := daemonStartFn(); err != nil {
				return fmt.Errorf("starting daemon after --force port reclaim: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "HexoKit daemon started (%s/%s/%s)\n",
				daemon.ServerSocket, daemon.SessionName, daemon.WindowName)
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "SIGTERM a non-daemon port owner before starting")
	cmd.Flags().Bool("if-not-running", false, "Exit 0 when the daemon is already running instead of failing")
	cmd.Flags().Bool(viaLaunchdFlag, false, "Start through a one-off launchd job so the daemon gets its own resource coalition (macOS only)")
	cmd.MarkFlagsMutuallyExclusive("force", viaLaunchdFlag)
	return cmd
}

// isPortInUseErr reports whether the daemon-package Start() error is the
// port-probe refusal mode (vs daemon-already-running, executable-resolve
// failure, etc).
func isPortInUseErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), portInUseSubstring)
}
