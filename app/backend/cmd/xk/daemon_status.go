package main

import (
	"fmt"

	"hexokit/internal/config"
	"hexokit/internal/daemon"
	"hexokit/internal/ports"

	"github.com/spf13/cobra"
)

// innerServePIDFn is the cmd-level seam over daemon.InnerServePID, so status
// tests drive the held-by-daemon classification without a live daemon pane.
var innerServePIDFn = daemon.InnerServePID

// Port-state enum values for the JSON output of `rk daemon status --json`.
const (
	portStateFree         = "free"
	portStateHeldByDaemon = "held-by-daemon"
	portStateHeldByOther  = "held-by-other"
	// portStateUnknown signals that the port-owner lookup itself failed
	// (e.g., neither lsof nor ss are available, or both errored). Surfaced
	// rather than collapsed into "free" so scripts consuming --json never
	// see an occupied port reported as available.
	portStateUnknown = "unknown"
)

// statusReport is the structured form emitted by `rk daemon status --json`.
type statusReport struct {
	Daemon statusDaemon `json:"daemon"`
	Port   statusPort   `json:"port"`
}

type statusDaemon struct {
	Running bool   `json:"running"`
	Socket  string `json:"socket,omitempty"`
	Session string `json:"session,omitempty"`
	Window  string `json:"window,omitempty"`
	Target  string `json:"target,omitempty"`
	PID     int    `json:"pid,omitempty"`
}

type statusPort struct {
	Host          string `json:"host"`
	Port          int    `json:"port"`
	State         string `json:"state"`
	HolderPID     int    `json:"holder_pid,omitempty"`
	HolderCommand string `json:"holder_command,omitempty"`
	LookupError   string `json:"lookup_error,omitempty"`
}

func newDaemonStatusCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show HexoKit daemon state and current port owner",
		Long: `Show HexoKit daemon state and current port owner. Read-only — no
SIGTERM, SIGKILL, or tmux mutation is issued.

Reports:
  - daemon state (running / not running) with socket, session, window, target
  - current port owner (free / held by the HexoKit daemon / held by another process)

Not to be confused with 'xk status' (top-level tmux session summary).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, _ := cmd.Flags().GetBool("json")

			running := daemon.IsRunning()
			var innerPID int
			if running {
				if pid, err := innerServePIDFn(); err == nil {
					innerPID = pid
				}
			}

			cfg := config.Load()
			owner, lookupErr := findPortOwnerFn(cmd.Context(), cfg.Host, cfg.Port)

			// Distinguish "no holder" from "we couldn't tell" — the latter must
			// not be reported as "free" because scripts (especially --json
			// consumers) would treat an occupied-but-opaque port as available.
			state := portStateFree
			if lookupErr != nil {
				state = portStateUnknown
			} else if owner != nil {
				if innerPID > 0 && owner.PID == innerPID {
					state = portStateHeldByDaemon
				} else {
					state = portStateHeldByOther
				}
			}

			if jsonOut {
				return writeStatusJSON(cmd, running, innerPID, cfg.Host, cfg.Port, state, owner, lookupErr)
			}
			writeStatusText(cmd, running, innerPID, cfg.Host, cfg.Port, state, owner, lookupErr)
			return nil
		},
	}
	cmd.Flags().Bool("json", false, "Emit a machine-readable JSON object inside the {\"ok\",\"result\"} envelope")
	return cmd
}

func writeStatusJSON(cmd *cobra.Command, running bool, innerPID int, host string, port int, state string, owner *ports.PortOwner, lookupErr error) error {
	report := statusReport{
		Daemon: statusDaemon{Running: running},
		Port:   statusPort{Host: host, Port: port, State: state},
	}
	if running {
		report.Daemon.Socket = daemon.ServerSocket
		report.Daemon.Session = daemon.SessionName
		report.Daemon.Window = daemon.WindowName
		report.Daemon.Target = "=" + daemon.SessionName + ":=" + daemon.WindowName
		if innerPID > 0 {
			report.Daemon.PID = innerPID
		}
	}
	if owner != nil {
		report.Port.HolderPID = owner.PID
		report.Port.HolderCommand = owner.Command
	}
	if lookupErr != nil {
		report.Port.LookupError = lookupErr.Error()
	}

	return newSink(cmd).Envelope(report, nil)
}

func writeStatusText(cmd *cobra.Command, running bool, innerPID int, host string, port int, state string, owner *ports.PortOwner, lookupErr error) {
	out := cmd.OutOrStdout()
	if running {
		fmt.Fprintln(out, "Daemon:    running")
		fmt.Fprintf(out, "  Socket:  %s\n", daemon.ServerSocket)
		fmt.Fprintf(out, "  Session: %s (window: %s)\n", daemon.SessionName, daemon.WindowName)
		fmt.Fprintf(out, "  Target:  =%s:=%s\n", daemon.SessionName, daemon.WindowName)
	} else {
		fmt.Fprintln(out, "Daemon:    not running")
		fmt.Fprintf(out, "  Socket:  %s (no live session)\n", daemon.ServerSocket)
	}
	fmt.Fprintln(out)

	switch state {
	case portStateFree:
		fmt.Fprintf(out, "Port:      %s:%d — free\n", host, port)
	case portStateHeldByDaemon:
		fmt.Fprintf(out, "Port:      %s:%d — held by the HexoKit daemon (PID %d)\n", host, port, owner.PID)
	case portStateHeldByOther:
		cmdName := owner.Command
		if cmdName == "" {
			cmdName = "unknown"
		}
		fmt.Fprintf(out, "Port:      %s:%d — held by PID %d (%s, foreground)\n", host, port, owner.PID, cmdName)
		fmt.Fprintf(out, "           To reclaim: `xk daemon stop --force` or `kill %d`\n", owner.PID)
	case portStateUnknown:
		fmt.Fprintf(out, "Port:      %s:%d — unknown (lookup failed)\n", host, port)
		if lookupErr != nil {
			fmt.Fprintf(out, "           %s\n", lookupErr.Error())
		}
	}
}
