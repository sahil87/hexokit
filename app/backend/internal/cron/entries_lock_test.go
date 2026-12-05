package cron

import (
	"bytes"
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
)

func holdEntryLock(t *testing.T, dir string) *os.File {
	t.Helper()
	lock, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	return lock
}

func readEntryFile(t *testing.T, dir, slug string) []byte {
	t.Helper()
	path, err := EntriesPath(dir, slug)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEntryWritersReturnBusy(t *testing.T) {
	dir := t.TempDir()
	const slug = "dev"
	entry := Entry{
		Schedule: Schedule{Kind: ScheduleEvery, Interval: Duration{time.Hour}},
		Target:   Target{Kind: TargetRole, Role: RoleOperator},
		Payload:  "check open PRs",
	}
	stored, err := Add(dir, slug, entry)
	if err != nil {
		t.Fatal(err)
	}
	before := readEntryFile(t, dir, slug)
	holdEntryLock(t, dir)
	wait := entryLockWait
	entryLockWait = 10 * time.Millisecond
	t.Cleanup(func() { entryLockWait = wait })

	for _, tc := range []struct {
		name   string
		mutate func() error
	}{
		{"Add", func() error {
			_, err := Add(dir, slug, entry)
			return err
		}},
		{"Remove", func() error {
			_, err := Remove(dir, slug, stored.ID)
			return err
		}},
		{"Update", func() error {
			_, _, err := Update(dir, slug, stored.ID, func(e *Entry) { e.Name = "edited" })
			return err
		}},
		{"SetMuted", func() error {
			_, err := SetMuted(dir, slug, stored.ID, true)
			return err
		}},
		{"SetMuteLease", func() error {
			_, err := SetMuteLease(dir, slug, stored.ID, backoffBase.Unix())
			return err
		}},
		{"SetPinned", func() error {
			_, err := SetPinned(dir, slug, stored.ID, true)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.mutate(); !errors.Is(err, ErrEntriesBusy) {
				t.Errorf("mutation error = %v, want ErrEntriesBusy", err)
			}
			if !bytes.Equal(before, readEntryFile(t, dir, slug)) {
				t.Error("mutation changed the entry file while the lock was held")
			}
		})
	}
}
