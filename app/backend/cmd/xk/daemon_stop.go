package main

import (
	"errors"
	"fmt"

	"hexokit/internal/config"
	"hexokit/internal/daemon"

	"github.com/spf13/cobra"
)

func newDaemonStopCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the HexoKit daemon",
		Long: `Stop the HexoKit daemon.

Without --force, behaves like the historical 'xk serve --stop': calls
daemon.Stop() when running, prints "HexoKit daemon not running" when no daemon
session exists. The port is not probed.

With --force, after stopping the daemon (if running) the port is probed and
any non-daemon holder is SIGTERMed (with graceful-then-forceful escalation).
Useful for reclaiming a port held by a foreground 'xk serve' or stale process.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			force, _ := cmd.Flags().GetBool("force")

			wasRunning := daemon.IsRunning()
			if wasRunning {
				if err := daemon.Stop(); err != nil {
					return fmt.Errorf("stopping daemon: %w", err)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "HexoKit daemon stopped")
			}
			if !force {
				if !wasRunning {
					fmt.Fprintln(cmd.OutOrStdout(), "HexoKit daemon not running")
				}
				return nil
			}

			cfg := config.Load()
			// --force's contract is "ensure the port is free at exit", so a lookup
			// failure must be surfaced rather than treated as "no holder" — silently
			// declaring success when we couldn't actually check would defeat the
			// purpose of the flag.
			owner, lookupErr := findPortOwnerFn(cmd.Context(), cfg.Host, cfg.Port)
			if lookupErr != nil {
				return fmt.Errorf("port-owner lookup failed during --force: %w", lookupErr)
			}
			if owner == nil {
				return nil
			}
			if ownerIsDaemonFn(owner) {
				return errors.New("port still held by what appears to be our daemon; manual investigation needed")
			}
			if err := terminateOwnerFn(cmd.Context(), owner); err != nil {
				return fmt.Errorf("--force kill of PID %d (%s) failed: %w", owner.PID, owner.Command, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Killed port owner: PID %d (%s)\n", owner.PID, owner.Command)
			return nil
		},
	}
	cmd.Flags().BoolP("force", "f", false, "SIGTERM any non-daemon port holder after stopping")
	return cmd
}
