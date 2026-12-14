package apphome

import (
	"context"
	"fmt"
	"os"
	"time"

	"hexokit/internal/filelock"
)

const stateHomeLockTimeout = 5 * time.Second

// LockStateHome serializes context publication with migration. Both homes
// share the parent inode, even when migration publishes a new active home.
// Closing the returned file releases the lock.
func LockStateHome(ctx context.Context) (*os.File, error) {
	root, err := stateRoot()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, stateHomeLockTimeout)
	defer cancel()
	if err := filelock.Exclusive(ctx, lock); err != nil {
		lock.Close()
		return nil, fmt.Errorf("state home lock: %w", err)
	}
	return lock, nil
}
