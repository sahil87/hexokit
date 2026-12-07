package filelock

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func openLockPair(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	holder, err := os.CreateTemp(t.TempDir(), "lock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Close() })
	waiter, err := os.Open(holder.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = waiter.Close() })
	return holder, waiter
}

func TestExclusiveDeadline(t *testing.T) {
	holder, waiter := openLockPair(t)
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	deadline, _ := ctx.Deadline()
	if err := Exclusive(ctx, waiter); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Exclusive = %v, want context.DeadlineExceeded", err)
	}
	if time.Now().Before(deadline) {
		t.Fatal("Exclusive returned before the deadline")
	}
}

func TestExclusiveCanceled(t *testing.T) {
	holder, waiter := openLockPair(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Exclusive(ctx, holder); !errors.Is(err, context.Canceled) {
		t.Fatalf("Exclusive = %v, want context.Canceled", err)
	}
	if err := syscall.Flock(int(waiter.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("canceled Exclusive took the lock: %v", err)
	}
}

func TestExclusiveAcquiresAfterClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		holder, waiter := openLockPair(t)
		if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		result := make(chan error, 1)
		go func() { result <- Exclusive(ctx, waiter) }()
		synctest.Wait()
		select {
		case err := <-result:
			t.Fatalf("Exclusive returned while the lock was held: %v", err)
		default:
		}
		if err := holder.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-result; err != nil {
			t.Fatalf("Exclusive after holder closed: %v", err)
		}
	})
}

func TestTryExclusive(t *testing.T) {
	holder, waiter := openLockPair(t)
	if err := TryExclusive(holder); err != nil {
		t.Fatalf("TryExclusive on a free lock = %v, want nil", err)
	}
	if err := TryExclusive(waiter); !errors.Is(err, ErrBusy) {
		t.Fatalf("TryExclusive on a held lock = %v, want ErrBusy", err)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := TryExclusive(waiter); err != nil {
		t.Fatalf("TryExclusive after the holder closed = %v, want nil", err)
	}
}
