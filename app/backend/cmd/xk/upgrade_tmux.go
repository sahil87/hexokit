package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"hexokit/internal/apphome"
	"hexokit/internal/daemon"
	"hexokit/internal/selfpath"
	"hexokit/internal/snapshot"
	"hexokit/internal/tmux"
	"hexokit/internal/validate"

	"github.com/spf13/cobra"
)

const (
	upgradeTmuxDefaultDelayMS     = 500
	upgradeTmuxSocketWaitTimeout  = 5 * time.Second
	upgradeTmuxSocketPollInterval = 100 * time.Millisecond
	upgradeTmuxRestoreTimeout     = 60 * time.Second
	upgradeTmuxLogFileName        = "upgrade-tmux.log"
)

// Package seams so unit tests drive every upgrade-tmux branch deterministically
// without touching live tmux sockets, the real daemon, or real snapshots.
var (
	upgradeTmuxCurrentVersionFn = tmux.CurrentVersion
	upgradeTmuxListServersFn    = tmux.ListServers
	upgradeTmuxServerVersionFn  = tmux.ServerVersion
	upgradeTmuxCaptureServerFn  = snapshot.CaptureServer
	upgradeTmuxKillServerFn     = tmux.KillServer
	upgradeTmuxServerAliveFn    = tmux.ServerAlive
	upgradeTmuxSocketDirFn      = tmux.SocketDir
	upgradeTmuxRestoreFn        = snapshot.RestoreWithOptions
	upgradeTmuxDaemonIsRunningFn = daemon.IsRunning
	upgradeTmuxDaemonStopFn     = daemon.Stop
	upgradeTmuxDaemonStartFn    = daemon.Start
	upgradeTmuxLogsDirFn        = apphome.LogsDir
	upgradeTmuxStableExeFn      = selfpath.Stable
	upgradeTmuxStdinTTYFn       = isTerminal
	upgradeTmuxSpawnDetachedFn  = spawnDetachedUpgradeTmux
	upgradeTmuxSocketWaitFn     = waitUpgradeTmuxSocketsDead
)

type upgradeTmuxCandidate struct {
	Name     string
	Current  tmux.Version
	IsDaemon bool
}

type upgradeTmuxReceipt struct {
	Detached      bool     `json:"detached"`
	TargetVersion string   `json:"target_version"`
	Servers       []string `json:"servers"`
	Resume        bool     `json:"resume"`
	LogPath       string   `json:"log_path,omitempty"`
}

func newMuxUpgradeTmuxCmd() *cobra.Command {
	var all, noResume, yes, asJSON bool
	var detachedRun, includeDaemon bool
	var delayMS int

	cmd := &cobra.Command{
		Use:   "upgrade-tmux [<server> | --all]",
		Short: "Safely upgrade running tmux servers to the installed tmux binary",
		Long: "Upgrade one or all running tmux servers whose version is older than the " +
			"installed tmux binary. Snapshots each target server first, then spawns a " +
			"detached worker (Setsid) so the upgrade safely survives being run from " +
			"inside the target server or HexoKit's web terminal.\n\n" +
			"The detached worker stops the HexoKit daemon, kills each older tmux server, " +
			"waits for sockets to unlink, restores every workspace layout (with agent " +
			"resume by default; pass --no-resume for fresh shells), and restarts the daemon.\n\n" +
			"Examples:\n" +
			"  xk mux upgrade-tmux --all\n" +
			"  xk mux upgrade-tmux work --yes\n" +
			"  xk mux upgrade-tmux --all --no-resume --yes --json",
		Args: usageArgs(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			if detachedRun {
				return runUpgradeTmuxDetached(cmdContext(cmd), cmd.ErrOrStderr(), args, includeDaemon, noResume, delayMS)
			}
			if err := muxRejectInheritedServerFlag(cmd); err != nil {
				return err
			}
			return runUpgradeTmuxForeground(cmd, args, all, noResume, yes, asJSON, delayMS)
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "Upgrade all running tmux servers older than the installed binary")
	cmd.Flags().BoolVar(&noResume, "no-resume", false, "Restore layouts with fresh shells instead of resuming captured agent sessions")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip interactive confirmation (required when stdin is not a TTY)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the upgrade receipt as JSON to stdout")

	cmd.Flags().BoolVar(&detachedRun, "_detached-run", false, "internal detached worker entrypoint")
	cmd.Flags().BoolVar(&includeDaemon, "_include-daemon", false, "internal: also cycle rk-daemon")
	cmd.Flags().IntVar(&delayMS, "_delay-ms", upgradeTmuxDefaultDelayMS, "internal: startup delay in ms")
	_ = cmd.Flags().MarkHidden("_detached-run")
	_ = cmd.Flags().MarkHidden("_include-daemon")
	_ = cmd.Flags().MarkHidden("_delay-ms")

	return cmd
}

func parseUpgradeTmuxArgs(args []string, all bool) (string, error) {
	if len(args) > 1 {
		return "", usageError(fmt.Errorf("expected at most one <server> argument, got %d", len(args)))
	}
	if all && len(args) == 1 {
		return "", usageError(errors.New("pass either <server> or --all, not both"))
	}
	if !all && len(args) == 0 {
		return "", usageError(errors.New("pass a <server> name or --all"))
	}
	if len(args) == 1 {
		if msg := validate.ValidateServerName(args[0]); msg != "" {
			return "", usageError(fmt.Errorf("invalid server name: %s", msg))
		}
		return args[0], nil
	}
	return "", nil
}

func runUpgradeTmuxForeground(cmd *cobra.Command, args []string, all, noResume, yes, asJSON bool, delayMS int) error {
	targetServer, err := parseUpgradeTmuxArgs(args, all)
	if err != nil {
		return err
	}

	ctx := cmdContext(cmd)
	sink := newSink(cmd)

	verCtx, verCancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
	binary, ok := upgradeTmuxCurrentVersionFn(verCtx)
	verCancel()
	if !ok {
		return errors.New("cannot determine installed tmux version — verify tmux is on PATH")
	}

	candidates, err := collectUpgradeTmuxCandidates(ctx, targetServer, all, binary)
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		if asJSON {
			return sink.Envelope(upgradeTmuxReceipt{
				Detached:      false,
				TargetVersion: binary.Raw,
				Servers:       []string{},
				Resume:        !noResume,
			}, nil)
		}
		sink.Dataf("All tmux servers are already on %s.\n", binary.Raw)
		return nil
	}

	if !yes {
		if err := confirmUpgradeTmux(cmd, ctx, candidates, binary, !noResume); err != nil {
			return err
		}
	}

	nonDaemon, includeDaemon, allNames := splitUpgradeTmuxCandidates(candidates)

	if len(nonDaemon) > 0 {
		if err := snapshotUpgradeTmuxTargets(ctx, nonDaemon); err != nil {
			return err
		}
	}

	logsDir, err := upgradeTmuxLogsDirFn()
	if err != nil {
		return fmt.Errorf("resolve logs directory: %w", err)
	}
	logPath := filepath.Join(logsDir, upgradeTmuxLogFileName)

	binPath, err := upgradeTmuxStableExeFn()
	if err != nil {
		return fmt.Errorf("resolve hexokit executable: %w", err)
	}

	if err := upgradeTmuxSpawnDetachedFn(binPath, logPath, nonDaemon, includeDaemon, noResume, delayMS); err != nil {
		return fmt.Errorf("spawn detached upgrade worker: %w", err)
	}

	if asJSON {
		return sink.Envelope(upgradeTmuxReceipt{
			Detached:      true,
			TargetVersion: binary.Raw,
			Servers:       allNames,
			Resume:        !noResume,
			LogPath:       logPath,
		}, nil)
	}
	sink.Dataf("Upgrading tmux servers (%s) in background (log: %s). Open terminals will briefly disconnect and restore automatically.\n",
		strings.Join(allNames, ", "), logPath)
	return nil
}

func collectUpgradeTmuxCandidates(ctx context.Context, targetServer string, all bool, binary tmux.Version) ([]upgradeTmuxCandidate, error) {
	listCtx, listCancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
	live, err := upgradeTmuxListServersFn(listCtx)
	listCancel()
	if err != nil {
		return nil, fmt.Errorf("list live tmux servers: %w", err)
	}

	var check []string
	if targetServer != "" {
		if !slices.Contains(live, targetServer) {
			return nil, fmt.Errorf("tmux server %q is not running", targetServer)
		}
		check = []string{targetServer}
	} else if all {
		for _, s := range live {
			if tmux.IsTestServerName(s) {
				continue
			}
			check = append(check, s)
		}
		sort.Strings(check)
	}

	var out []upgradeTmuxCandidate
	for _, s := range check {
		pCtx, pCancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
		sv, ok := upgradeTmuxServerVersionFn(pCtx, s)
		pCancel()
		if !ok || !sv.OlderThan(binary) {
			continue
		}
		out = append(out, upgradeTmuxCandidate{
			Name:     s,
			Current:  sv,
			IsDaemon: s == daemon.ServerSocket,
		})
	}
	return out, nil
}

func confirmUpgradeTmux(cmd *cobra.Command, ctx context.Context, candidates []upgradeTmuxCandidate, binary tmux.Version, resume bool) error {
	if !upgradeTmuxStdinTTYFn(cmd.InOrStdin()) {
		return errors.New("refusing to upgrade tmux servers without a TTY — re-run with --yes")
	}

	// Prompt on stderr (ungated, matching xk gui off) so interactive confirmation
	// never corrupts stdout --json receipts and stays visible under --quiet.
	promptOut := cmd.ErrOrStderr()
	fmt.Fprintf(promptOut, "Upgrading %d tmux server(s) to %s (sessions will briefly disconnect and restore):\n", len(candidates), binary.Raw)
	for _, c := range candidates {
		if c.IsDaemon {
			fmt.Fprintf(promptOut, "  %s (%s -> %s, daemon server)\n", c.Name, c.Current.Raw, binary.Raw)
			continue
		}
		sessions, windows := countCandidateLayout(ctx, c.Name)
		if sessions > 0 || windows > 0 {
			fmt.Fprintf(promptOut, "  %s (%s -> %s, %d session(s), %d tab(s))\n", c.Name, c.Current.Raw, binary.Raw, sessions, windows)
		} else {
			fmt.Fprintf(promptOut, "  %s (%s -> %s)\n", c.Name, c.Current.Raw, binary.Raw)
		}
	}
	if resume {
		fmt.Fprintf(promptOut, "Mode: restore layouts and resume captured agent sessions (pass --no-resume for fresh shells).\n")
	} else {
		fmt.Fprintf(promptOut, "Mode: restore layouts with fresh shells (--no-resume).\n")
	}
	fmt.Fprintf(promptOut, "Continue? [y/N]\n")
	if !confirm(bufio.NewReader(cmd.InOrStdin())) {
		return errors.New("aborted")
	}
	return nil
}

func countCandidateLayout(ctx context.Context, server string) (sessions, windows int) {
	capCtx, cancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
	defer cancel()
	snap, err := upgradeTmuxCaptureServerFn(capCtx, server)
	if err != nil || snap == nil {
		return 0, 0
	}
	sessions = len(snap.Sessions)
	for _, s := range snap.Sessions {
		windows += len(s.Windows)
	}
	return sessions, windows
}

func splitUpgradeTmuxCandidates(candidates []upgradeTmuxCandidate) (nonDaemon []string, includeDaemon bool, allNames []string) {
	for _, c := range candidates {
		allNames = append(allNames, c.Name)
		if c.IsDaemon {
			includeDaemon = true
		} else {
			nonDaemon = append(nonDaemon, c.Name)
		}
	}
	return nonDaemon, includeDaemon, allNames
}

func snapshotUpgradeTmuxTargets(ctx context.Context, nonDaemon []string) error {
	store, err := newSnapshotStore()
	if err != nil {
		return fmt.Errorf("open snapshot store: %w", err)
	}
	for _, server := range nonDaemon {
		capCtx, cancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
		snap, err := upgradeTmuxCaptureServerFn(capCtx, server)
		cancel()
		if err != nil {
			return fmt.Errorf("snapshot server %q before upgrade: %w", server, err)
		}
		if _, err := store.Write(snap); err != nil {
			return fmt.Errorf("persist snapshot for %q before upgrade: %w", server, err)
		}
	}
	return nil
}

func spawnDetachedUpgradeTmux(binPath, logPath string, nonDaemon []string, includeDaemon, noResume bool, delayMS int) error {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return fmt.Errorf("create logs directory: %w", err)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open upgrade log %q: %w", logPath, err)
	}
	defer logFile.Close()

	argv := []string{"mux", "upgrade-tmux", "--_detached-run", "--_delay-ms", strconv.Itoa(delayMS)}
	if noResume {
		argv = append(argv, "--no-resume")
	}
	if includeDaemon {
		argv = append(argv, "--_include-daemon")
	}
	argv = append(argv, "--")
	argv = append(argv, nonDaemon...)

	// Context is Background intentionally: the detached child must outlive this
	// CLI process and survive SIGHUP/kill-server on the caller's own tmux server.
	child := exec.CommandContext(context.Background(), binPath, argv...)
	child.Stdin = nil
	child.Stdout = logFile
	child.Stderr = logFile
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := child.Start(); err != nil {
		return err
	}
	_ = child.Process.Release()
	return nil
}

func runUpgradeTmuxDetached(ctx context.Context, logOut io.Writer, nonDaemon []string, includeDaemon, noResume bool, delayMS int) error {
	for _, s := range nonDaemon {
		if msg := validate.ValidateServerName(s); msg != "" {
			return usageError(fmt.Errorf("invalid server name: %s", msg))
		}
	}
	if delayMS > 0 {
		time.Sleep(time.Duration(delayMS) * time.Millisecond)
	}

	logf := func(format string, a ...any) {
		fmt.Fprintf(logOut, "[%s] "+format+"\n", append([]any{time.Now().Format(time.RFC3339)}, a...)...)
	}

	logf("upgrade-tmux worker starting (servers=%v include_daemon=%v resume=%v)", nonDaemon, includeDaemon, !noResume)
	installSnapshotResumableFromCache(ctx)

	wasRunning := upgradeTmuxDaemonIsRunningFn()
	if err := upgradeTmuxDaemonStopFn(); err != nil {
		logf("daemon stop warning: %v", err)
	}

	var killed []string
	for _, s := range nonDaemon {
		logf("killing tmux server %q", s)
		if err := upgradeTmuxKillServerFn(s); err != nil {
			logf("kill-server %q warning: %v", s, err)
		}
		killed = append(killed, s)
	}
	if includeDaemon {
		logf("killing tmux server %q", daemon.ServerSocket)
		if err := upgradeTmuxKillServerFn(daemon.ServerSocket); err != nil {
			logf("kill-server %q warning: %v", daemon.ServerSocket, err)
		}
		killed = append(killed, daemon.ServerSocket)
	}

	upgradeTmuxSocketWaitFn(ctx, killed, logf)

	var restoreErrs []string
	if len(nonDaemon) > 0 {
		store, err := newSnapshotStore()
		if err != nil {
			logf("open snapshot store failed: %v", err)
			restoreErrs = append(restoreErrs, err.Error())
		} else {
			for _, s := range nonDaemon {
				if err := restoreUpgradedServer(ctx, store, s, !noResume, logf); err != nil {
					restoreErrs = append(restoreErrs, fmt.Sprintf("%s: %v", s, err))
				}
			}
		}
	}

	if wasRunning || includeDaemon {
		logf("starting hexokit daemon")
		if err := upgradeTmuxDaemonStartFn(); err != nil {
			logf("daemon start failed: %v", err)
			restoreErrs = append(restoreErrs, fmt.Sprintf("daemon start: %v", err))
		}
	}

	if len(restoreErrs) > 0 {
		logf("upgrade-tmux worker finished with errors: %s", strings.Join(restoreErrs, "; "))
		return fmt.Errorf("upgrade-tmux completed with errors: %s", strings.Join(restoreErrs, "; "))
	}
	logf("upgrade-tmux worker completed cleanly")
	return nil
}

func restoreUpgradedServer(ctx context.Context, store *snapshot.Store, server string, resume bool, logf func(string, ...any)) error {
	snap, err := store.LoadLatest(server)
	if err != nil {
		logf("load snapshot %q failed: %v", server, err)
		return err
	}
	if snap == nil {
		err := fmt.Errorf("no snapshot found for server %q", server)
		logf("%v", err)
		return err
	}
	restoreCtx, cancel := context.WithTimeout(ctx, upgradeTmuxRestoreTimeout)
	defer cancel()
	logf("restoring server %q (resume=%v)", server, resume)
	if _, err := upgradeTmuxRestoreFn(restoreCtx, server, snap, snapshot.RestoreOptions{ResumeAgents: resume}); err != nil {
		logf("restore %q failed: %v", server, err)
		return err
	}
	logf("restored server %q", server)
	return nil
}

func waitUpgradeTmuxSocketsDead(ctx context.Context, servers []string, logf func(string, ...any)) {
	if len(servers) == 0 {
		return
	}
	sockDir := upgradeTmuxSocketDirFn()
	deadline := time.Now().Add(upgradeTmuxSocketWaitTimeout)
	pending := make(map[string]bool, len(servers))
	for _, s := range servers {
		pending[s] = true
	}

	for len(pending) > 0 {
		for s := range pending {
			pCtx, cancel := context.WithTimeout(ctx, tmux.TmuxTimeout)
			err := upgradeTmuxServerAliveFn(pCtx, s)
			cancel()
			if err != nil {
				delete(pending, s)
				// tmux does not always unlink a killed server's socket file;
				// clean up the inert dead socket so the fresh server binds cleanly.
				if sockDir != "" {
					_ = os.Remove(filepath.Join(sockDir, s))
				}
			}
		}
		if len(pending) == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(upgradeTmuxSocketPollInterval)
	}
	for s := range pending {
		logf("warning: server %q still answering after %v", s, upgradeTmuxSocketWaitTimeout)
	}
}
