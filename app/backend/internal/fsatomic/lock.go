package fsatomic

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// ErrLockTimeout means another process held the lock past the wait limit.
var ErrLockTimeout = errors.New("file lock is busy")

// AcquireLock takes an exclusive flock on a persistent sidecar. The caller
// must release it after the operation and leave the sidecar in place so all
// writers continue to lock the same inode.
func AcquireLock(path string, wait, poll time.Duration) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open lock %s: %w", path, err)
	}
	deadline := time.Now().Add(wait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			_ = f.Close()
			return nil, fmt.Errorf("%w: %s: %w", ErrLockTimeout, path, err)
		}
		time.Sleep(min(remaining, poll))
	}
}
