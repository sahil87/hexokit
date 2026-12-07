package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func lockSettingsForTest(t *testing.T) (string, *os.File) {
	t.Helper()
	t.Setenv(ConfigDirEnv, t.TempDir())
	path, err := configPath()
	if err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(configLockPath(path), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	return path, holder
}

func TestUpdateSerializesWithIndependentLockHolder(t *testing.T) {
	path, holder := lockSettingsForTest(t)
	read := make(chan bool, 1)
	done := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		done <- Update(func(s *Settings) (bool, error) {
			read <- s.TelemetryEnabled
			s.InstanceName = "shared-host"
			return true, nil
		})
	}()
	<-started
	select {
	case <-read:
		t.Fatal("registry writer read before the independent lock holder released")
	case <-time.After(5 * writeLockPoll):
	}

	// The other holder commits its opt-out before releasing its descriptor.
	previous := Default()
	previous.TelemetryEnabled = false
	if err := saveAt(path, previous); err != nil {
		t.Fatal(err)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * writeLockWait):
		t.Fatal("registry writer failed to acquire the released lock")
	}
	select {
	case enabled := <-read:
		if enabled {
			t.Fatal("registry writer read stale telemetry consent")
		}
	default:
		t.Fatal("registry writer never read the settings")
	}
	saved := Load()
	if saved.TelemetryEnabled || saved.InstanceName != "shared-host" {
		t.Fatalf("concurrent write lost a setting: %+v", saved)
	}
}

func TestUpdateLockWaitIsBounded(t *testing.T) {
	_, _ = lockSettingsForTest(t)
	done := make(chan error, 1)
	go func() { done <- SetInstanceName(nil) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("registry write succeeded while the lock was held")
		}
	case <-time.After(3 * writeLockWait):
		t.Fatal("registry write hung on lock contention")
	}
}

func TestUpdatePreservesConfigSymlink(t *testing.T) {
	t.Setenv(ConfigDirEnv, t.TempDir())
	path, err := configPath()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "managed.yaml")
	if err := os.WriteFile(target, []byte("telemetry.enabled: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	name := "shared-host"
	if err := SetInstanceName(&name); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(path); err != nil || got != target {
		t.Fatalf("settings symlink = %q, %v", got, err)
	}
	info, err := os.Stat(target)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("target mode changed: %v, %v", info, err)
	}
	if got := Load(); got.TelemetryEnabled || got.InstanceName != name {
		t.Fatalf("linked settings = %+v", got)
	}
}

func TestUpdateRejectsReadOnlyConfig(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only file")
	}
	for _, kind := range []string{"regular file", "symlink target"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv(ConfigDirEnv, t.TempDir())
			path, err := configPath()
			if err != nil {
				t.Fatal(err)
			}
			target := path
			if kind == "symlink target" {
				target = filepath.Join(t.TempDir(), "managed.yaml")
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			const before = "telemetry.enabled: false\n"
			if err := os.WriteFile(target, []byte(before), 0444); err != nil {
				t.Fatal(err)
			}
			if err := Update(func(s *Settings) (bool, error) {
				s.TelemetryEnabled = true
				return true, nil
			}); !errors.Is(err, os.ErrPermission) {
				t.Errorf("update returned %v, want a permission error", err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != before {
				t.Fatalf("read-only config changed to %q: %v", data, err)
			}
		})
	}
}

func TestLoadTelemetryPreferenceDistinguishesUnreadableConfig(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(string) error
	}{
		{"directory", func(path string) error { return os.Mkdir(path, 0700) }},
		{"dangling symlink", func(path string) error { return os.Symlink(path+".missing", path) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(ConfigDirEnv, t.TempDir())
			path, err := configPath()
			if err != nil {
				t.Fatal(err)
			}
			if preference, err := LoadTelemetryPreference(); err != nil || !preference {
				t.Fatalf("absent config preference = %+v, %v", preference, err)
			}
			if err := tc.make(path); err != nil {
				t.Fatal(err)
			}
			if preference, err := LoadTelemetryPreference(); err == nil || preference {
				t.Fatalf("unreadable config preference = %+v, %v", preference, err)
			}
			if got := Load(); !got.TelemetryEnabled || got.Theme != Default().Theme {
				t.Fatalf("legacy Load fallback changed: %+v", got)
			}
		})
	}
}

func TestTelemetryPreferenceReadsTheCommittedFileWhileWriterHoldsLock(t *testing.T) {
	path, _ := lockSettingsForTest(t)
	s := Default()
	if err := saveAt(path, s); err != nil {
		t.Fatal(err)
	}
	first, err := LoadTelemetryPreference()
	if err != nil || !first {
		t.Fatalf("preference with the writer lock held = %+v, %v", first, err)
	}

	s.TelemetryEnabled = false
	if err := saveAt(path, s); err != nil {
		t.Fatal(err)
	}
	second, err := LoadTelemetryPreference()
	if err != nil || second {
		t.Fatalf("preference after the atomic save = %+v, %v", second, err)
	}
}

func TestTelemetrySwitchLockFollowsTheSettingsFileItself(t *testing.T) {
	// Two config homes whose config.yaml links point at one dotfiles file
	// read one switch, so they share one lock.
	dotfiles := t.TempDir()
	if err := os.WriteFile(filepath.Join(dotfiles, "config.yaml"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	homes := [2]string{t.TempDir(), t.TempDir()}
	for _, home := range homes {
		if err := os.Symlink(filepath.Join(dotfiles, "config.yaml"), filepath.Join(home, "config.yaml")); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(ConfigDirEnv, homes[0])
	release, err := LockTelemetrySwitch(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(ConfigDirEnv, homes[1])
	if _, err := LockTelemetrySwitch(0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a second home took the lock for the same settings file: %v", err)
	}
	release()
	again, err := LockTelemetrySwitch(50 * time.Millisecond)
	if err != nil {
		t.Fatalf("the released lock could not be taken: %v", err)
	}
	again()
	entries, err := os.ReadDir(dotfiles)
	if err != nil || len(entries) != 1 {
		t.Fatalf("locking left files beside the settings file: %v, %v", entries, err)
	}
}

func TestTelemetrySwitchLockWaitsOutAPositiveWait(t *testing.T) {
	t.Setenv(ConfigDirEnv, t.TempDir())
	release, err := LockTelemetrySwitch(0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	const wait = 60 * time.Millisecond
	start := time.Now()
	if _, err := LockTelemetrySwitch(wait); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a busy lock with a positive wait = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed < wait {
		t.Fatalf("a busy lock gave up after %v, before its %v wait", elapsed, wait)
	}
}
