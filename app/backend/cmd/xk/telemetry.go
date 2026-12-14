package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"hexokit/internal/settings"
	"hexokit/internal/telemetry"

	"github.com/spf13/cobra"
)

const telemetryLong = `Show or change HexoKit's anonymous usage reporting. The commands work without a running daemon.

enable and disable change HexoKit's own switch (telemetry.enabled) and nothing else. The install ID
is shared by every shll tool on this machine and lives in ~/.config/shll/telemetry.json. To turn
telemetry off for every tool, run "shll telemetry disable" or set DO_NOT_TRACK=1.`

func newTelemetryCmd() *cobra.Command {
	group := &cobra.Command{
		Use:   "telemetry",
		Short: "Control HexoKit's anonymous usage telemetry",
		Long:  telemetryLong,
		Example: `  xk telemetry status --json
  xk telemetry disable
  xk telemetry enable`,
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "Show whether HexoKit sends, which gate is closed if not, and what a ping carries",
		Long: `Print whether the daemon sends HexoKit's usage ping, the gate that is closed when it does not, the
machine's shared install ID, the last day sent, and the request body a ping carries. The notice
and retired gates hold HexoKit's own ping only: the daemon can still send the uses the other shll
tools record. Read-only: it sends nothing and creates nothing. DO_NOT_TRACK and CI are read from
this command's environment, which can differ from a running daemon's.`,
		Example: "  xk telemetry status --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTelemetryStatus(cmd, daemonTelemetryConfig(), time.Now())
		},
	}
	status.Flags().Bool("json", false, "Emit machine-readable status in the JSON result envelope")
	group.AddCommand(status, &cobra.Command{
		Use:   "enable",
		Short: "Turn HexoKit's own telemetry switch on",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setTelemetryEnabled(cmd.OutOrStdout(), true)
		},
	}, &cobra.Command{
		Use:   "disable",
		Short: "Stop HexoKit's usage pings; other shll tools and the shared install ID are unchanged",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return setTelemetryEnabled(cmd.OutOrStdout(), false)
		},
	})
	return group
}

func setTelemetryEnabled(out io.Writer, enabled bool) error {
	value := json.RawMessage(strconv.FormatBool(enabled))
	if err := telemetry.WhileNotSending(func() error {
		return settings.Update(func(current *settings.Settings) (bool, error) {
			return true, settings.ApplyValue(current, settings.TelemetryEnabledKey, value)
		})
	}); err != nil {
		return fmt.Errorf("save telemetry setting: %w", err)
	}
	if enabled {
		fmt.Fprintln(out, "HexoKit's telemetry switch is on. Run `xk telemetry status` to see whether anything else keeps it from sending.")
		return nil
	}
	fmt.Fprintln(out, "HexoKit's telemetry switch is off: this daemon sends no usage pings.")
	fmt.Fprintln(out, "The install ID is shared by every shll tool on this machine and was not changed.")
	fmt.Fprintln(out, "To turn telemetry off for every tool: shll telemetry disable   (or set DO_NOT_TRACK=1)")
	return nil
}

func runTelemetryStatus(cmd *cobra.Command, cfg telemetry.Config, now time.Time) error {
	status := telemetry.ReadStatus(cfg, now)
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return newSink(cmd).Envelope(status, nil)
	}
	writeTelemetryStatus(cmd.OutOrStdout(), status)
	return nil
}

func writeTelemetryStatus(out io.Writer, status telemetry.Status) {
	if status.Enabled {
		fmt.Fprintln(out, "on")
	} else {
		fmt.Fprintln(out, "off — "+status.Reason)
		fmt.Fprintln(out, "Closed gate:", status.Gate)
		if status.Gate.OwnPingOnly() {
			fmt.Fprintln(out, "This gate holds HexoKit's own ping only: the daemon can still send the uses the other shll tools record.")
		}
	}
	toggle := "off"
	if status.Switch {
		toggle = "on"
	}
	id := status.InstallID
	if id == "" {
		id = "not created yet"
	}
	day := status.SentDay
	switch {
	case status.Gate == telemetry.GateDevBuild:
		day = "not read by a development build"
	case day == "":
		day = "never"
	}
	fmt.Fprintln(out, "HexoKit switch (telemetry.enabled):", toggle)
	fmt.Fprintln(out, "Install ID (shared by the shll tools on this machine):", id)
	fmt.Fprintln(out, "Last day sent:", day)
	if len(status.Body) == 0 {
		fmt.Fprintln(out, "A ping would carry: nothing; this build never sends")
		return
	}
	var body bytes.Buffer
	if err := json.Indent(&body, status.Body, "  ", "  "); err != nil {
		body.Reset()
		body.Write(status.Body)
	}
	fmt.Fprintln(out, "A ping would carry:")
	fmt.Fprintln(out, "  "+body.String())
	fmt.Fprintln(out, `  plus "clients": the kinds of client connected that day`)
}
