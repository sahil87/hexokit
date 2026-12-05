// Package filelock serializes operations on an existing, stable inode.
package filelock

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

// Exclusive locks f until it is closed. Waiting respects the caller's deadline.
func Exclusive(ctx context.Context, f *os.File) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
