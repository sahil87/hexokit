// Package filelock serializes operations on an existing, stable inode.
package filelock

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

// ErrBusy reports that another holder has the lock.
var ErrBusy = errors.New("lock is held elsewhere")

// TryExclusive makes one non-blocking attempt to lock f until it is closed.
// It consults no deadline, so the attempt always happens.
func TryExclusive(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return ErrBusy
	}
	return err
}

// Exclusive locks f until it is closed. Waiting respects the caller's deadline.
func Exclusive(ctx context.Context, f *os.File) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := TryExclusive(f); !errors.Is(err, ErrBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
