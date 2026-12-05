package settings

import (
	"errors"
	"fmt"
	"os"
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
