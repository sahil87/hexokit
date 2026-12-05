package telemetry

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"rk/internal/apphome"
	"rk/internal/clientkind"
	"rk/internal/fsatomic"
	"rk/internal/settings"
)

// NoticeGate reports when the telemetry notice was first shown to any client.
type NoticeGate interface {
	ShownAt() (time.Time, bool)
}

// GracePeriod is how long after the notice is first shown before the first ping may be sent.
const GracePeriod = 24 * time.Hour

type Config struct {
	URL     string
	Version string
	Brew    bool
	Gate    NoticeGate
}

func (cfg Config) releaseVersion() string {
	return strings.TrimPrefix(cfg.Version, "v")
}

func (cfg Config) offReason(enabled bool, now time.Time, retiredVersion string) string {
	if retiredVersion != "" && retiredVersion == cfg.releaseVersion() {
		return "the collector asked this version to stop"
	}
	if !enabled {
		return "disabled in settings"
	}
	if cfg.URL == "" || !versionPattern.MatchString(cfg.releaseVersion()) {
		return "this build has no collector (built from source or a dev build)"
	}
	if cfg.Gate == nil {
		return "waiting for the in-app notice to be shown"
	}
	shown, ok := cfg.Gate.ShownAt()
	if !ok {
		return "waiting for the in-app notice to be shown"
	}
	start := shown.Add(GracePeriod)
	if now.Before(start) {
		return "notice shown " + shown.UTC().Format(time.RFC3339) + "; sending starts " + start.UTC().Format(time.RFC3339)
	}
	return ""
}

// Status describes effective sending eligibility and the local send history.
type Status struct {
	Enabled     bool              `json:"enabled"`
	Reason      string            `json:"reason,omitempty"`
	InstallID   string            `json:"install_id"`
	SentDay     string            `json:"sent_day"`
	SentClients []clientkind.Kind `json:"sent_clients"`
}

// ReadStatus reads the atomically written state without taking the writer lock.
func ReadStatus(cfg Config, now time.Time) (Status, error) {
	path, err := apphome.TelemetryPath()
	if err != nil {
		return Status{}, err
	}
	stored, err := readState(path)
	if err != nil {
		return Status{}, err
	}
	enabled, preferenceErr := settings.LoadTelemetryPreference()
	reason := "settings could not be read"
	if preferenceErr == nil {
		reason = cfg.offReason(enabled, now, stored.RetiredVersion)
		_, statErr := os.Lstat(path)
		cleanupNeeded := !enabled && statErr == nil && !stored.retirementOnly()
		if !enabled && !cleanupNeeded {
			temps, err := fsatomic.TempFiles(path)
			if err != nil {
				return Status{}, err
			}
			cleanupNeeded = len(temps) > 0
		}
		if cleanupNeeded || (statErr == nil && reason == "") {
			unwritable := unix.Access(filepath.Dir(path), unix.W_OK|unix.X_OK) != nil
			switch {
			case cleanupNeeded && unwritable:
				reason = "disabled in settings and local telemetry state could not be removed"
			case cleanupNeeded:
				reason = "disabled in settings and local telemetry state is still on disk"
			case reason == "" && unwritable:
				reason = "local telemetry state is not writable"
			}
		}
	}
	clients := stored.SentClients
	if clients == nil {
		clients = []clientkind.Kind{}
	}
	return Status{
		Enabled: reason == "", Reason: reason, InstallID: stored.InstallID,
		SentDay: stored.SentDay, SentClients: clients,
	}, nil
}
