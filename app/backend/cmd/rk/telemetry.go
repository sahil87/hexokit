package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"rk/internal/settings"
	"rk/internal/telemetry"

	"github.com/spf13/cobra"
)

func newTelemetryCmd() *cobra.Command {
	group := &cobra.Command{
		Use:   "telemetry",
		Short: "Control anonymous usage telemetry",
		Long:  "Show or change this installation's anonymous usage reporting preference. The commands work without a running daemon.",
		Example: `  rk telemetry status --json
  rk telemetry disable
  rk telemetry enable`,
	}
	status := &cobra.Command{
		Use:     "status",
		Short:   "Show effective telemetry status and local send history",
		Example: "  rk telemetry status --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTelemetryStatus(cmd, daemonTelemetryConfig(), time.Now())
		},
	}
	status.Flags().Bool("json", false, "Emit machine-readable status in the JSON result envelope")
	group.AddCommand(status, &cobra.Command{
		Use:   "enable",
		Short: "Allow this installation to send anonymous usage pings",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setTelemetryEnabled(cmd.OutOrStdout(), true)
		},
	}, &cobra.Command{
		Use:   "disable",
		Short: "Stop anonymous usage reporting and forget this installation's ID",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setTelemetryEnabled(cmd.OutOrStdout(), false)
		},
	})
	return group
}

func setTelemetryEnabled(out io.Writer, enabled bool) error {
	value := json.RawMessage(strconv.FormatBool(enabled))
	if err := settings.Update(func(current *settings.Settings) (bool, error) {
		return true, settings.ApplyValue(current, settings.TelemetryEnabledKey, value)
	}); err != nil {
		return fmt.Errorf("save telemetry setting: %w", err)
	}
	if enabled {
		fmt.Fprintln(out, "Telemetry enabled in settings.")
		return nil
	}
	if err := telemetry.Forget(); err != nil {
		return fmt.Errorf("telemetry is disabled in settings, but could not remove the local ID: %w", err)
	}
	fmt.Fprintln(out, "Telemetry disabled. Local install ID forgotten.")
	return nil
}

func runTelemetryStatus(cmd *cobra.Command, cfg telemetry.Config, now time.Time) error {
	status, err := telemetry.ReadStatus(cfg, now)
	asJSON, _ := cmd.Flags().GetBool("json")
	if asJSON {
		return newSink(cmd).Envelope(status, err)
	}
	if err != nil {
		return fmt.Errorf("read telemetry status: %w", err)
	}
	writeTelemetryStatus(cmd.OutOrStdout(), status)
	return nil
}

func writeTelemetryStatus(out io.Writer, status telemetry.Status) {
	if status.Enabled {
		fmt.Fprintln(out, "on")
	} else {
		fmt.Fprintln(out, "off — "+status.Reason)
	}
	id := status.InstallID
	if id == "" {
		id = "not created yet"
	}
	day := status.SentDay
	if day == "" {
		day = "never"
	}
	fmt.Fprintln(out, "Install ID:", id)
	fmt.Fprintln(out, "Last day sent:", day)
	if len(status.SentClients) == 0 {
		fmt.Fprintln(out, "Client kinds sent: none")
		return
	}
	fmt.Fprintln(out, "Client kinds sent:")
	for _, kind := range status.SentClients {
		fmt.Fprintf(out, "  %s / %s / %s / %s\n", kind.Surface, kind.OS, kind.Browser, kind.Form)
	}
}
