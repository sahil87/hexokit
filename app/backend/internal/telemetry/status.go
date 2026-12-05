package telemetry

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"rk/internal/apphome"
	"rk/internal/clientkind"
	"rk/internal/fsatomic"
	"rk/internal/settings"
	"rk/internal/updatecheck"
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

func (cfg Config) retiredBy(retiredVersion string) bool {
	version := cfg.releaseVersion()
	return retiredVersion != "" && versionPattern.MatchString(version) && !updatecheck.AnyIncrease(retiredVersion, version)
}

func (cfg Config) offReason(enabled bool, now time.Time, retiredVersion string) string {
	if cfg.retiredBy(retiredVersion) {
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
	stored, present, stateErr := readStateFile(path)
	if stateErr == nil {
		stateErr = checkStateUpdate(path)
	}
	enabled, preferenceErr := settings.LoadTelemetryPreference()
	var reason string
	switch {
	case stateErr != nil:
		var pathErr *os.PathError
		if errors.As(stateErr, &pathErr) {
			reason = fmt.Sprintf("telemetry state cannot be updated (%s %s: %v)", pathErr.Op, filepath.Base(pathErr.Path), pathErr.Err)
		} else {
			reason = fmt.Sprintf("telemetry state cannot be updated (%v)", stateErr)
		}
	case preferenceErr != nil:
		reason = "settings could not be read"
	default:
		reason = cfg.offReason(enabled, now, stored.RetiredVersion)
		// A directory listing can reveal temp files, but sending needs only search and write access.
		temps, _ := fsatomic.TempFiles(path)
		switch {
		case !enabled && (len(temps) > 0 || (present && !stored.retirementOnly())):
			reason = "disabled in settings and local telemetry state is still on disk"
		case len(temps) > 0:
			reason = "local telemetry temporary files are still on disk"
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

func checkStateUpdate(path string) error {
	// The sender creates a missing state directory when it first reserves a ping.
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		err := unix.Faccessat(unix.AT_FDCWD, dir, unix.W_OK|unix.X_OK, unix.AT_EACCESS)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) || dir == filepath.Dir(dir) {
			return &os.PathError{Op: "access", Path: dir, Err: err}
		}
	}
	lock, err := os.OpenFile(stateLockPath(path), os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil // A future writer can create the sidecar in the state directory.
	}
	if err != nil {
		return err
	}
	return lock.Close()
}
