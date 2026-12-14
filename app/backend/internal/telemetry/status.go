package telemetry

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	shared "github.com/sahil87/shll/src/telemetry"

	"hexokit/internal/settings"
)

// Gate names the condition that keeps the daemon from sending.
type Gate string

const (
	GateOpen         Gate = ""
	GateDevBuild     Gate = "development_build"
	GateSwitch       Gate = "hexokit_switch"
	GateDoNotTrack   Gate = "do_not_track"
	GateCI           Gate = "ci"
	GateSharedState  Gate = "shared_state"
	GateSharedOptOut Gate = "shared_opt_out"
	GateRetired      Gate = "retired"
	GateNotice       Gate = "notice"
)

func ParseGate(value string) (Gate, error) {
	gates := []Gate{GateOpen, GateDevBuild, GateSwitch, GateDoNotTrack, GateCI, GateSharedState, GateSharedOptOut, GateRetired, GateNotice}
	if gate := Gate(value); slices.Contains(gates, gate) {
		return gate, nil
	}
	return "", fmt.Errorf("unknown telemetry gate %q", value)
}

// OwnPingOnly reports whether the gate holds back HexoKit's own ping and
// nothing else: the daemon still uploads the uses other tools recorded, when
// the machine's own rules allow them. Every other closed gate stops both.
func (g Gate) OwnPingOnly() bool {
	return g == GateNotice || g == GateRetired
}

// Status is the daemon's effective sending state for HexoKit's own ping. The shared fields come
// from the machine's shll telemetry files, read without changing them.
type Status struct {
	Enabled bool   `json:"enabled"`
	Gate    Gate   `json:"gate,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Switch is HexoKit's own telemetry.enabled setting.
	Switch    bool   `json:"hexokit_switch"`
	InstallID string `json:"install_id"`
	// SentDay is empty for a development build, which does not read the history.
	SentDay string `json:"sent_day"`
	// Body is the request a ping would carry before the day's client kinds
	// are added, or null when this build never sends.
	Body json.RawMessage `json:"body"`
}

// ReadStatus reports for the calling process: DO_NOT_TRACK and CI are read
// from its environment, which can differ from a running daemon's.
func ReadStatus(cfg Config, now time.Time) Status {
	report := shared.Inspect(tool, cfg.sendingVersion(), "", nil)
	machine := shared.ReadMachine()
	enabled, err := settings.LoadTelemetryPreference()
	status := Status{
		Switch: err == nil && enabled, InstallID: machine.InstallID,
		SentDay: report.LastDay, Body: report.Body,
	}
	status.Gate, status.Reason = cfg.closedGate(report.Off, machine.Problem, status.Switch, err, now)
	status.Enabled = status.Gate == GateOpen
	return status
}

func (cfg Config) closedGate(off shared.Reason, problem string, enabled bool, preferenceErr error, now time.Time) (Gate, string) {
	switch {
	case off == shared.ReasonDevBuild || off == shared.ReasonUnknownTool:
		return GateDevBuild, "this is a development build; only release builds send"
	case preferenceErr != nil:
		return GateSwitch, "HexoKit's settings could not be read"
	case !enabled:
		return GateSwitch, "turned off for HexoKit (telemetry.enabled)"
	case off == shared.ReasonDoNotTrack:
		return GateDoNotTrack, "DO_NOT_TRACK is set in this environment"
	case off == shared.ReasonCI:
		return GateCI, "CI is set in this environment"
	case off == shared.ReasonNoHome || off == shared.ReasonConfig:
		if problem == "" {
			problem = string(off)
		}
		return GateSharedState, "the shared telemetry file cannot be used (" + problem + ")"
	case off == shared.ReasonDisabled:
		return GateSharedOptOut, "turned off for every shll tool on this machine (shll telemetry disable)"
	case off == shared.ReasonRetired:
		return GateRetired, "the collector asked this version to stop"
	}
	shown, ok := cfg.noticeShown()
	if !ok {
		return GateNotice, "waiting for the in-app notice to be shown"
	}
	if start := shown.Add(GracePeriod); now.Before(start) {
		return GateNotice, "notice shown " + shown.UTC().Format(time.RFC3339) + "; sending starts " + start.UTC().Format(time.RFC3339)
	}
	// The daemon copies the in-app mark into the shared state, so a shared
	// gate still closed here means that copy is missing.
	if off == shared.ReasonNoNotice || off == shared.ReasonGrace {
		return GateNotice, "the in-app notice was shown, but the daemon has not recorded it in the shared state yet"
	}
	return GateOpen, ""
}
