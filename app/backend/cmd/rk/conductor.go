package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rk/internal/apphome"
	"rk/internal/daemon"
	"rk/internal/filelock"
	"rk/internal/inject"
	"rk/internal/riff"
	"rk/internal/tmux"

	"github.com/spf13/cobra"
)

const (
	conductorDirLeaf = "conductor"
	conductorKickoff = "Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop."
)

type conductorReceipt struct {
	Server  string `json:"server"`
	Window  string `json:"window"`
	Pane    string `json:"pane"`
	Created bool   `json:"created"`
	URL     string `json:"url"`
}

var conductorCmd = &cobra.Command{
	Use:   "conductor [--json]",
	Short: "Start or locate the machine's Conductor agent",
	Long: `The Conductor places and manages work across workspaces on this machine.
Operators execute the individual plans. The Conductor runs in the
_rk-conductor session on the rk-daemon tmux server.

The command is idempotent. Repeating it reports the existing window and pane
without switching your tmux client. The daemon must be running. Start it
with 'rk daemon start'.

--json prints one standard receipt with server, window, pane, and created.
The default output includes a dashboard link to the window.

Exit codes
  0  success, including an undelivered kickoff
  1  daemon unavailable or local setup failure
  2  usage error
  3  tmux subprocess failure`,
	Args: cobra.NoArgs,
	RunE: runConductorWithExitCode,
}

func init() {
	conductorCmd.Flags().Bool("json", false, "Print one machine-readable receipt on stdout")
}

var (
	conductorHomeServer      = daemon.ServerSocket
	conductorDaemonSessionFn = daemon.ProbeRunningSession
	conductorFindFn          = tmux.FindConductorWindow
	conductorLaunchFn        = tmux.LaunchConductorWindow
	conductorResolvePresetFn = riff.ResolveAgentPreset
	conductorResolveAgentFn  = resolveOperatorAgent
	conductorDeliverFn       = operatorDeliverFn
)

func runConductorWithExitCode(cmd *cobra.Command, _ []string) error {
	jsonOutput, _ := cmd.Flags().GetBool("json")
	return reportRiffExitCode(cmd, runConductor(cmd), jsonOutput)
}

func runConductor(cmd *cobra.Command) error {
	parent := cmd.Context()
	if parent == nil {
		parent = context.Background()
	}
	// The kickoff's unattended send identifies the agent's input from gig's
	// screen facts; without them every composer reads as unrecognized.
	if err := loadGigFacts(parent, "rk conductor"); err != nil {
		return err
	}
	setupCtx, cancelSetup := context.WithTimeout(parent, operatorSetupTimeout)
	defer cancelSetup()
	daemonSession, err := conductorDaemonSessionFn(setupCtx, conductorHomeServer)
	if err != nil {
		return &riff.ExitCodeError{Code: riff.ExitSubprocess, Msg: fmt.Sprintf("rk conductor: probe daemon: %v", err)}
	}
	if daemonSession == "" {
		return &riff.ExitCodeError{Code: riff.ExitPrecondition, Msg: "rk conductor: daemon is not running. Start it with 'rk daemon start'."}
	}
	stateDir, err := apphome.StateDir()
	if err != nil {
		return fmt.Errorf("rk conductor: resolve state home: %w", err)
	}
	dir := filepath.Join(stateDir, conductorDirLeaf)
	receipt, err := ensureConductor(setupCtx, conductorHomeServer, daemonSession, dir)
	if err != nil {
		return err
	}
	printConductorReceipt(setupCtx, cmd, receipt)
	cancelSetup()
	if receipt.Created {
		deliverConductorKickoff(parent, cmd, receipt, dir)
	}
	return nil
}

func ensureConductor(ctx context.Context, server, daemonSession, dir string) (conductorReceipt, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return conductorReceipt{}, fmt.Errorf("rk conductor: create working directory: %w", err)
	}
	lock, err := os.Open(tmux.SocketDir())
	if err != nil {
		return conductorReceipt{}, fmt.Errorf("rk conductor: open tmux socket directory: %w", err)
	}
	defer lock.Close()
	if err := filelock.Exclusive(ctx, lock); err != nil {
		return conductorReceipt{}, fmt.Errorf("rk conductor: lock tmux socket directory: %w", err)
	}
	window, pane, err := conductorFindFn(ctx, server)
	if err != nil {
		return conductorReceipt{}, &riff.ExitCodeError{Code: riff.ExitSubprocess, Msg: fmt.Sprintf("rk conductor: find window: %v", err)}
	}
	if window != "" {
		return conductorReceipt{Server: server, Window: window, Pane: pane}, nil
	}

	deadline, _ := ctx.Deadline()
	lookupCtx, cancelLookup := context.WithDeadline(ctx, deadline.Add(-operatorCreateReserve))
	preset := conductorResolvePresetFn(lookupCtx, "", server, tmux.ConductorSessionName, "")
	agent, err := conductorResolveAgentFn(lookupCtx, "", preset)
	cancelLookup()
	if err != nil {
		return conductorReceipt{}, &riff.ExitCodeError{Code: riff.ExitSubprocess, Msg: fmt.Sprintf("rk conductor: %v", err)}
	}

	birth, err := conductorLaunchFn(ctx, server, dir, riff.SkillPaneCommand(agent.Launcher, riff.StartPromptNone, ""), daemonSession)
	if err != nil {
		return conductorReceipt{}, &riff.ExitCodeError{Code: riff.ExitSubprocess, Msg: fmt.Sprintf("rk conductor: %v", err)}
	}
	return conductorReceipt{Server: server, Window: birth.WindowID, Pane: birth.PaneID, Created: true}, nil
}

func printConductorReceipt(ctx context.Context, cmd *cobra.Command, receipt conductorReceipt) {
	receipt.URL = formatLocalTabURL(resolveCanonicalOrigin(ctx), receipt.Server, receipt.Window)
	sink := newSink(cmd)
	if jsonOutput, _ := cmd.Flags().GetBool("json"); jsonOutput {
		sink.JSONResult(receipt)
		return
	}
	message := "Conductor already running"
	if receipt.Created {
		message = "Started the Conductor"
	}
	sink.Dataf("%s: window %s, pane %s on %s.\n", message, receipt.Window, receipt.Pane, receipt.Server)
	openURL := receipt.URL
	if openURL == "" {
		openURL = fmt.Sprintf("%s/%s/%s", resolveOrigin(ctx), receipt.Server, strings.TrimPrefix(receipt.Window, "@"))
	}
	sink.Dataf("Open it: %s\n", openURL)
}

func deliverConductorKickoff(ctx context.Context, cmd *cobra.Command, receipt conductorReceipt, dir string) {
	opts := inject.ReadyOpts{Deadline: operatorServerDeliverDeadline, WaitThroughWalls: true, IsGone: isPaneGoneErr}
	if err := deliverAgentKickoff(ctx, conductorDeliverFn, receipt.Server, receipt.Pane, conductorKickoff, opts, operatorCmdTimeout); err != nil {
		stderr := cmd.ErrOrStderr()
		fmt.Fprintf(stderr, "rk conductor: could not deliver the kickoff (%v). Paste this into the Conductor agent:\n  %s\n", err, conductorKickoff)
		fmt.Fprintf(stderr, "kickoff: undelivered reason=%s prompt=%q dir=%q\n", kickoffReason(err), conductorKickoff, dir)
	}
}
