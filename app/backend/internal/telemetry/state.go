package telemetry

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"rk/internal/apphome"
	"rk/internal/clientkind"
	"rk/internal/fsatomic"
	"rk/internal/updatecheck"
)

const (
	stateLockWait = 2 * time.Second
	stateLockPoll = 10 * time.Millisecond
)

type state struct {
	Schema         int               `json:"schema"`
	AttemptDay     string            `json:"attempt_day,omitempty"`
	Attempted      []clientkind.Kind `json:"attempted,omitempty"`
	Acknowledged   []clientkind.Kind `json:"acknowledged,omitempty"`
	InstallID      string            `json:"install_id"`
	SentDay        string            `json:"sent_day"`
	SentClients    []clientkind.Kind `json:"sent_clients"`
	SentCount      int               `json:"sent_count"`
	RetiredVersion string            `json:"retired_version,omitempty"`
}

func readState(path string) (state, error) {
	stored, _, err := readStateFile(path)
	return stored, err
}

func readStateFile(path string) (state, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return state{}, false, nil
	}
	if err != nil {
		return state{}, false, err
	}
	var stored state
	if err := json.Unmarshal(data, &stored); err != nil || !stored.valid() {
		return state{}, true, nil
	}
	if stored.AttemptDay == "" && stored.SentDay != "" {
		// Older files used the same day for the attempt budget and history.
		stored.AttemptDay = stored.SentDay
		stored.Acknowledged = stored.SentClients
		if len(stored.SentClients) == 0 {
			stored.SentDay = ""
		}
	}
	return stored, true, nil
}

func (s state) retirementOnly() bool {
	return s.Schema == 0 && s.RetiredVersion != "" && s.InstallID == "" &&
		s.AttemptDay == "" && s.SentDay == "" && s.SentCount == 0 &&
		len(s.Attempted) == 0 && len(s.Acknowledged) == 0 && len(s.SentClients) == 0
}

func (s state) valid() bool {
	if s.retirementOnly() {
		return versionPattern.MatchString(s.RetiredVersion)
	}
	if s.Schema != schemaVersion || (s.InstallID == "" && s.RetiredVersion == "") ||
		(s.InstallID != "" && !installIDPattern.MatchString(s.InstallID)) ||
		s.SentCount < 0 || s.SentCount > maxDailyPings ||
		len(s.Attempted) > maxClients || len(mergeKinds(nil, s.Attempted)) != len(s.Attempted) ||
		len(s.SentClients) > maxClients || len(mergeKinds(nil, s.SentClients)) != len(s.SentClients) ||
		len(s.Acknowledged) > maxClients || len(mergeKinds(nil, s.Acknowledged)) != len(s.Acknowledged) {
		return false
	}
	for _, day := range []string{s.SentDay, s.AttemptDay} {
		if day != "" {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return false
			}
		}
	}
	return s.RetiredVersion == "" || versionPattern.MatchString(s.RetiredVersion)
}

func writeState(path string, s state) error {
	// Keep sent_clients an array even when an attempt has no acknowledgement.
	if s.SentClients == nil {
		s.SentClients = []clientkind.Kind{}
	}
	var value any = s
	if s.InstallID == "" && s.RetiredVersion != "" {
		value = struct {
			RetiredVersion string `json:"retired_version"`
		}{RetiredVersion: s.RetiredVersion}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return fsatomic.WriteFile(path, append(data, '\n'), 0600)
}

func stateLockPath(path string) string { return path + ".lock" }

func lockState(path string) (func(), error) {
	return fsatomic.AcquireLock(stateLockPath(path), stateLockWait, stateLockPoll)
}

// Forget clears identity and history after the CLI saves an opt-out.
func Forget() error {
	path, err := apphome.TelemetryPath()
	if err != nil {
		return err
	}
	return forgetState(path, "")
}

func forgetState(path, retiredVersion string) error {
	release, err := lockState(path)
	if errors.Is(err, os.ErrNotExist) && retiredVersion == "" {
		return nil
	}
	if err != nil {
		return err
	}
	defer release()

	// A directory with write and search permissions can support canonical cleanup
	// even when it cannot be listed for the temp-file sweep.
	temps, _ := fsatomic.TempFiles(path)
	for _, temp := range temps {
		if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	stored, err := readState(path)
	if err != nil {
		return err
	}
	retiredVersion = newestRetirement(stored.RetiredVersion, retiredVersion)
	if retiredVersion != "" {
		if stored.retirementOnly() && stored.RetiredVersion == retiredVersion {
			return nil
		}
		return writeState(path, state{RetiredVersion: retiredVersion})
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func newestRetirement(stored, observed string) string {
	if observed != "" && (stored == "" || updatecheck.AnyIncrease(stored, observed)) {
		return observed
	}
	return stored
}
