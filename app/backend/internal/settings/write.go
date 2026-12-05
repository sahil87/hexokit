package settings

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"rk/internal/fsatomic"
)

const (
	writeLockWait = time.Second
	writeLockPoll = 10 * time.Millisecond
)

func configLockPath(path string) string { return path + ".lock" }

// Update re-reads and saves the registry under the same lock in the daemon
// and CLI. Keep the lock on a sidecar because each save replaces config.yaml.
func Update(mutate func(*Settings) (bool, error)) error {
	return withWriteLock(func(path string) error {
		current, err := loadConfigAt(path)
		if err != nil {
			return err
		}
		write, err := mutate(&current)
		if err != nil || !write {
			return err
		}
		return saveAt(path, current)
	})
}

// Save replaces the entire document. Registry mutations use Update to merge
// their changes with the latest values inside the lock.
func Save(s Settings) error {
	return withWriteLock(func(path string) error { return saveAt(path, s) })
}

func withWriteLock(write func(path string) error) error {
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(configLockPath(path), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("open settings lock: %w", err)
	}
	defer f.Close()
	deadline := time.Now().Add(writeLockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return write(path)
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("lock settings: %w", err)
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("settings lock is busy: %w", err)
		}
		time.Sleep(writeLockPoll)
	}
}

func saveAt(path string, s Settings) error {
	// Dotfiles managers may link config.yaml into another directory. Replace
	// the linked file atomically while leaving the link in place.
	mode := os.FileMode(0644)
	info, err := os.Lstat(path)
	switch {
	case err == nil && info.Mode()&os.ModeSymlink != 0:
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		info, err = os.Stat(path)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	case err == nil:
		mode = info.Mode().Perm()
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if info != nil && !info.Mode().IsRegular() {
		return fmt.Errorf("settings path %s is not a regular file", path)
	}
	if err := fsatomic.WriteFile(path, []byte(serialize(s)), mode); err != nil {
		return err
	}
	if !ConfigRootOverridden() {
		if legacy, err := legacySettingsPath(); err == nil {
			_ = os.Rename(legacy, legacy+".migrated")
		}
	}
	return nil
}
