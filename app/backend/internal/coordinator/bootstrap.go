package coordinator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"rk/internal/config"
	"rk/internal/shellq"
)

// BootstrapStore provisions the empty streams used by the executor. The caller
// supplies the owner's state home, never a path from the project configuration.
// The operation only creates missing files and never issues an event.
func BootstrapStore(stateHome string, apply bool) error {
	dir := filepath.Join(stateHome, "coordinator")
	if err := BootstrapDirectory(dir, apply); err != nil {
		return err
	}
	for _, name := range []string{grantsFile, journalFile} {
		if err := BootstrapFile(filepath.Join(dir, name), nil, apply); err != nil {
			return err
		}
	}
	return nil
}

// BootstrapDirectory checks the path from the filesystem root before creating
// any missing component. An owner-private subtree below a root-owned sticky
// temp directory is safe for attended use. Execute applies its own stricter
// host policy when the deployment is configured for unattended work.
func BootstrapDirectory(path string, apply bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path {
		return errors.New("private directory requires a canonical absolute path")
	}
	if config.FindGitRoot(path) != "" {
		return fmt.Errorf("private directory inside a worktree: %s", path)
	}
	return bootstrapDirectory(path, true, apply)
}

func bootstrapDirectory(path string, private, apply bool) error {
	parent := filepath.Dir(path)
	if parent != path {
		if err := bootstrapDirectory(parent, false, apply); err != nil {
			return err
		}
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if !apply {
			return nil
		}
		if err = os.Mkdir(path, 0o700); err != nil && !os.IsExist(err) {
			return err
		}
		st, err = os.Lstat(path)
	}
	if err != nil {
		return err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || !st.IsDir() {
		return fmt.Errorf("expected a directory, without links: %s", path)
	}
	owned := int(sys.Uid) == os.Geteuid()
	sticky := sys.Uid == 0 && st.Mode()&os.ModeSticky != 0
	if private && owned && st.Mode().Perm() != 0o700 {
		return fmt.Errorf("directory %s must be owner-only: for a dedicated private directory run chmod 700 %s and retry", path, shellq.Quote(path))
	}
	if owned && !sticky && st.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("group- or world-writable path %s: if this directory is for your account alone, run chmod go-w %s and retry, or choose another private state home", path, shellq.Quote(path))
	}
	if (!owned && sys.Uid != 0) || (st.Mode().Perm()&0o022 != 0 && !sticky) ||
		(private && !owned) {
		return fmt.Errorf("unsafe ownership or permissions on private directory path %s", path)
	}
	return nil
}

// BootstrapFile preserves an existing private file, and populates a missing
// one with create-if-absent semantics. Its parent must have been checked with
// BootstrapDirectory. Private streams and filled-in seat cards are never read.
func BootstrapFile(path string, contents []byte, apply bool) error {
	check := func() error {
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		return checkPrivateFile(st, os.Geteuid())
	}
	if err := check(); !os.IsNotExist(err) {
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	}
	if !apply {
		return nil
	}
	if err := CreateInitialFile(path, contents); err != nil && !os.IsExist(err) {
		return err
	}
	return check()
}

// CreateInitialFile atomically publishes complete contents without replacing a
// file created concurrently. Callers decide whether a collision can be reused.
func CreateInitialFile(path string, contents []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".coordinator-setup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(contents); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return publishNewFile(f.Name(), path)
}
