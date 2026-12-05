package tmux

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// One lock per tmux server serializes every web-strip and layout mutation on
// that server: single-window edits, cross-window borrow/return transfers, the
// CLI and the daemon alike. Holders keep it only across the tmux
// read-modify-write and release it before caller output or viewer wakes, so a
// critical section lasts milliseconds and serializing per server is cheap.
// One lock means no lock order, so no inversion and no reader/writer
// starvation between edit kinds.
//
// Two layers make up the lock. In-process waiters queue on a per-server
// one-slot channel, which hands the slot to blocked goroutines in arrival
// order. Across processes, the slot holder then takes an exclusive flock;
// only the current slot holder of each process competes for it.

type serverMutationLockKey struct{ server string }

const serverMutationLockPoll = 10 * time.Millisecond

// serverMutationSlot is one server's in-process queue. refs counts the holder
// and every waiter; the registry drops the entry when the last one leaves, so
// disposable servers leave nothing behind, while a live queue keeps its
// channel (and so its arrival order) for as long as anyone uses it.
type serverMutationSlot struct {
	ch   chan struct{}
	refs int
}

var (
	serverMutationSlotsMu sync.Mutex
	serverMutationSlots   = map[string]*serverMutationSlot{}
)

func joinServerMutationSlot(server string) *serverMutationSlot {
	serverMutationSlotsMu.Lock()
	defer serverMutationSlotsMu.Unlock()
	slot, ok := serverMutationSlots[server]
	if !ok {
		slot = &serverMutationSlot{ch: make(chan struct{}, 1)}
		serverMutationSlots[server] = slot
	}
	slot.refs++
	return slot
}

func leaveServerMutationSlot(server string, slot *serverMutationSlot) {
	serverMutationSlotsMu.Lock()
	defer serverMutationSlotsMu.Unlock()
	slot.refs--
	if slot.refs == 0 && serverMutationSlots[server] == slot {
		delete(serverMutationSlots, server)
	}
}

// LockServerMutations takes the server's mutation lock. The returned context
// marks the lock as held, so nested mutations of the same server that receive
// it re-enter without waiting. Release exactly once, before any caller output.
func LockServerMutations(ctx context.Context, server string) (context.Context, func(), error) {
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	key := serverMutationLockKey{server: server}
	if ctx.Value(key) != nil {
		return ctx, func() {}, nil
	}
	slot := joinServerMutationSlot(server)
	select {
	case slot.ch <- struct{}{}:
	case <-ctx.Done():
		leaveServerMutationSlot(server, slot)
		return ctx, nil, fmt.Errorf("lock mutations on %s: %w", server, ctx.Err())
	}
	releaseSlot := func() {
		<-slot.ch
		leaveServerMutationSlot(server, slot)
	}
	releaseFile, err := lockServerMutationFile(ctx, server)
	if err == nil {
		// select picks among ready cases at random, and the file lock may be
		// free on the first try: a context that ended while waiting must
		// still fail rather than return a lock the caller has abandoned.
		if err = ctx.Err(); err != nil {
			releaseFile()
		}
	}
	if err != nil {
		releaseSlot()
		return ctx, nil, fmt.Errorf("lock mutations on %s: %w", server, err)
	}
	return context.WithValue(ctx, key, true), sync.OnceFunc(func() {
		releaseFile()
		releaseSlot()
	}), nil
}

// LockWebTabs takes the server mutation lock for an edit of one window's web
// strip or layout. The window ID is validated so a malformed target fails
// before waiting.
func LockWebTabs(ctx context.Context, windowID, server string) (context.Context, func(), error) {
	if _, err := CanonicalWindowID(windowID); err != nil {
		return ctx, nil, err
	}
	return LockServerMutations(ctx, server)
}

// LockLayoutTransfer takes the server mutation lock for a cross-window layout
// transaction (borrow or return), which reads, validates and writes the
// server's layout snapshot as one step.
func LockLayoutTransfer(ctx context.Context, server string) (context.Context, func(), error) {
	return LockServerMutations(ctx, server)
}

// CanonicalWindowID normalizes a window ID spelling to tmux's own form
// ("@00" → "@0"), so equivalent spellings compare equal.
func CanonicalWindowID(id string) (string, error) {
	if !ValidWindowID(id) {
		return "", fmt.Errorf("invalid window ID %q", id)
	}
	n, err := strconv.ParseUint(id[1:], 10, 32)
	if err != nil {
		return "", fmt.Errorf("invalid window ID %q: %w", id, err)
	}
	return "@" + strconv.FormatUint(n, 10), nil
}

// lockServerMutationFile takes the cross-process half of the lock. Servers
// hash onto at most 256 lock files per socket directory, so disposable servers
// never accumulate files; two servers sharing a file only serialize with each
// other. The files stay in place because waiters must share one inode.
func lockServerMutationFile(ctx context.Context, server string) (func(), error) {
	dir := filepath.Join(SocketDir(), ".rk-web-tabs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	stripe := sha256.Sum256([]byte(server))[0]
	f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("server-%02x", stripe)), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := waitServerMutationFile(ctx, f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

func waitServerMutationFile(ctx context.Context, file *os.File) error {
	tick := time.NewTicker(serverMutationLockPoll)
	defer tick.Stop()
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
