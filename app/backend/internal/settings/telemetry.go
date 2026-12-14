package settings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"hexokit/internal/filelock"
)

// LoadTelemetryPreference reads the atomically saved preference without
// taking the registry writer's lock. Missing configuration defaults on.
func LoadTelemetryPreference() (bool, error) {
	path, err := configPath()
	if err != nil {
		return false, err
	}
	current, err := loadConfigAt(path)
	return current.TelemetryEnabled, err
}

// LockTelemetrySwitch takes the lock that serialises a write of the telemetry
// switch with the daemon's usage ping. The lock is on the directory that
// holds the settings file itself, after following a config.yaml link: every
// process that reads one switch takes one lock, whatever its state home and
// whichever link it reached the file through, and no lock file is left in a
// dotfiles checkout. A zero wait tries once. A busy lock returns
// context.DeadlineExceeded.
func LockTelemetrySwitch(wait time.Duration) (func(), error) {
	path, err := configPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if err := lockSwitchDir(dir, wait); err != nil {
		_ = dir.Close()
		return nil, err
	}
	return func() { _ = dir.Close() }, nil
}

// lockSwitchDir makes its first attempt before any deadline exists: a clock
// started earlier can run out while the caller is descheduled, and a zero
// wait would then skip a free lock without trying it.
func lockSwitchDir(dir *os.File, wait time.Duration) error {
	err := filelock.TryExclusive(dir)
	if !errors.Is(err, filelock.ErrBusy) {
		return err
	}
	if wait <= 0 {
		return context.DeadlineExceeded
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	return filelock.Exclusive(ctx, dir)
}

// loadConfigAt falls back only when the primary file is missing. A registry
// writer must not overwrite an unreadable settings file with defaults.
func loadConfigAt(path string) (Settings, error) {
	data, err := readRegularFile(path)
	if errors.Is(err, os.ErrNotExist) && !ConfigRootOverridden() {
		legacy, pathErr := legacySettingsPath()
		if pathErr != nil {
			return Settings{}, pathErr
		}
		data, err = readRegularFile(legacy)
	}
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	return ParseBytes(data), nil
}

func readRegularFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		// A dangling config symlink is an existing unreadable file.
		if errors.Is(err, os.ErrNotExist) {
			if _, linkErr := os.Lstat(path); linkErr == nil {
				return nil, fmt.Errorf("%s exists but cannot be read", path)
			}
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return os.ReadFile(path)
}
