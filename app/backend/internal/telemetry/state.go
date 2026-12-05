package telemetry

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"rk/internal/apphome"
	"rk/internal/clientkind"
	"rk/internal/fsatomic"
)

type state struct {
	Schema         int               `json:"schema"`
	InstallID      string            `json:"install_id"`
	SentDay        string            `json:"sent_day"`
	SentClients    []clientkind.Kind `json:"sent_clients"`
	SentCount      int               `json:"sent_count"`
	RetiredVersion string            `json:"retired_version"`
}

func readState(path string) (state, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state{}, nil
	}
	if err != nil {
		return state{}, err
	}
	var stored state
	if err := json.Unmarshal(data, &stored); err != nil || !stored.valid() {
		return state{}, nil
	}
	return stored, nil
}

func (s state) valid() bool {
	if s.Schema != schemaVersion || !installIDPattern.MatchString(s.InstallID) ||
		s.SentCount < 0 || s.SentCount > maxDailyPings ||
		len(s.SentClients) > maxClients || len(mergeKinds(nil, s.SentClients)) != len(s.SentClients) {
		return false
	}
	if s.SentDay != "" {
		if _, err := time.Parse(time.DateOnly, s.SentDay); err != nil {
			return false
		}
	}
	return s.RetiredVersion == "" || versionPattern.MatchString(s.RetiredVersion)
}

func writeState(path string, s state) error {
	// Keep sent_clients an array even when an attempt has no acknowledgement.
	if s.SentClients == nil {
		s.SentClients = []clientkind.Kind{}
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return fsatomic.WriteFile(path, append(data, '\n'), 0600)
}

// withStateLock serializes state edits with a concurrent CLI opt-out. Lock
// the containing directory so forgetting the ID leaves no telemetry sidecar.
// The lock spans only filesystem work, never the collector request.
func withStateLock(path string, edit func() error) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return edit()
}

// Forget removes the local installation identity and acknowledged history.
// The caller must first persist the opt-out.
func Forget() error {
	path, err := apphome.TelemetryPath()
	if err != nil {
		return err
	}
	err = withStateLock(path, func() error { return removeState(path) })
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func removeState(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
