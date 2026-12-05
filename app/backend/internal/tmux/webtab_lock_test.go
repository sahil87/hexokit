package tmux

import (
	"context"
	"errors"
	"testing"
	"time"
)

func lockTestEnv(t *testing.T) context.Context {
	t.Helper()
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestServerMutationLockReentersWithLockedContext(t *testing.T) {
	ctx := lockTestEnv(t)
	const server = "reentry"

	locked, release, err := LockWebTabs(ctx, "@0", server)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	// A nested edit of another window and a transfer on the same server
	// both re-enter instead of deadlocking on the held lock.
	bounded, stop := context.WithTimeout(locked, 50*time.Millisecond)
	defer stop()
	if _, nested, err := LockWebTabs(bounded, "@1", server); err != nil {
		t.Fatalf("nested window edit: %v", err)
	} else {
		nested()
	}
	if _, nested, err := LockLayoutTransfer(bounded, server); err != nil {
		t.Fatalf("nested transfer: %v", err)
	} else {
		nested()
	}

	// The un-marked context still waits: re-entry is by context only.
	probe, stopProbe := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stopProbe()
	if _, other, err := LockServerMutations(probe, server); !errors.Is(err, context.DeadlineExceeded) {
		if other != nil {
			other()
		}
		t.Fatalf("independent caller entered a held lock: %v", err)
	}
}

func TestServerMutationLockServesWaitersInArrivalOrder(t *testing.T) {
	ctx := lockTestEnv(t)
	const server = "fifo"

	_, releaseFirst, err := LockWebTabs(ctx, "@0", server)
	if err != nil {
		t.Fatal(err)
	}

	// An open queued first, then two transfers and another open: whatever the
	// kind, the slot goes to waiters in the order they arrived, so a waiting
	// open is never overtaken by a later transfer.
	kinds := []string{"open", "transfer", "transfer", "open"}
	order := make(chan int, len(kinds))
	errs := make(chan error, len(kinds))
	for i, kind := range kinds {
		go func() {
			var release func()
			var err error
			if kind == "transfer" {
				_, release, err = LockLayoutTransfer(ctx, server)
			} else {
				_, release, err = LockWebTabs(ctx, "@1", server)
			}
			if err != nil {
				errs <- err
				return
			}
			order <- i
			release()
			errs <- nil
		}()
		// Let each waiter block on the slot before the next one arrives.
		time.Sleep(20 * time.Millisecond)
	}

	releaseFirst()
	for range kinds {
		if err := <-errs; err != nil {
			t.Fatalf("waiter: %v", err)
		}
	}
	close(order)
	want := 0
	for got := range order {
		if got != want {
			t.Fatalf("waiter %d (%s) acquired before waiter %d (%s)", got, kinds[got], want, kinds[want])
		}
		want++
	}
}

func TestServerMutationLockExcludesOtherProcesses(t *testing.T) {
	ctx := lockTestEnv(t)
	const server = "cross-process"

	// A separate open file description stands in for another rk process:
	// flock conflicts between descriptions even inside one process.
	releaseOther, err := lockServerMutationFile(ctx, server)
	if err != nil {
		t.Fatal(err)
	}

	acquired := make(chan error, 1)
	go func() {
		_, release, err := LockServerMutations(ctx, server)
		if err == nil {
			release()
		}
		acquired <- err
	}()

	select {
	case err := <-acquired:
		t.Fatalf("acquired while another process held the file lock: %v", err)
	case <-time.After(5 * serverMutationLockPoll):
	}
	releaseOther()
	if err := <-acquired; err != nil {
		t.Fatalf("acquire after the other process released: %v", err)
	}
}

func TestServerMutationLockCancelledWaiterLeavesLockUsable(t *testing.T) {
	ctx := lockTestEnv(t)
	const server = "cancel"

	_, release, err := LockLayoutTransfer(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	waiterCtx, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	_, waiter, err := LockWebTabs(waiterCtx, "@0", server)
	stop()
	if waiter != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter = %v, err = %v; want a deadline error and no release", waiter != nil, err)
	}
	release()

	_, again, err := LockWebTabs(ctx, "@0", server)
	if err != nil {
		t.Fatalf("lock after a cancelled waiter: %v", err)
	}
	again()
	again() // release is idempotent
	if _, last, err := LockServerMutations(ctx, server); err != nil {
		t.Fatalf("lock after a double release: %v", err)
	} else {
		last()
	}
}

func TestLockWebTabsRejectsInvalidWindowBeforeWaiting(t *testing.T) {
	ctx := lockTestEnv(t)
	const server = "invalid"

	_, release, err := LockServerMutations(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, bad, err := LockWebTabs(ctx, "0", server); err == nil || errors.Is(err, context.DeadlineExceeded) {
		if bad != nil {
			bad()
		}
		t.Fatalf("invalid window ID err = %v, want an immediate validation error", err)
	}
}

func TestServerMutationLockRegistryDropsIdleServers(t *testing.T) {
	ctx := lockTestEnv(t)
	const server = "registry"

	_, release, err := LockServerMutations(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	waiterCtx, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	if _, _, err := LockServerMutations(waiterCtx, server); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiter err = %v", err)
	}
	stop()
	release()

	serverMutationSlotsMu.Lock()
	_, kept := serverMutationSlots[server]
	serverMutationSlotsMu.Unlock()
	if kept {
		t.Fatal("registry kept an idle server after its holder and waiter left")
	}
}

func TestServerMutationLockNeverGrantsCancelledContext(t *testing.T) {
	ctx := lockTestEnv(t)
	for i := range 64 {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, release, err := LockServerMutations(cancelled, "cancelled"); err == nil {
			release()
			t.Fatalf("iteration %d: a cancelled context acquired the lock", i)
		}
	}
	// Cancellation mid-wait: the slot frees at the same moment the context
	// ends. Whichever select case wins, a successful return must come with
	// a live context.
	for i := range 64 {
		_, holder, err := LockServerMutations(ctx, "cancelled")
		if err != nil {
			t.Fatal(err)
		}
		waiterCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() {
			_, release, err := LockServerMutations(waiterCtx, "cancelled")
			if err == nil {
				if waiterCtx.Err() != nil {
					err = errors.New("granted after cancellation")
				}
				release()
			}
			done <- err
		}()
		time.Sleep(time.Millisecond)
		cancel()
		holder()
		if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("iteration %d: %v", i, err)
		}
	}
}
