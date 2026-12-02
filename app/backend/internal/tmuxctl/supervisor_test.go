package tmuxctl

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rk/internal/testutil"
)

// testOpenFn returns a fakeable openFn that records every socket name it
// receives and returns a Client backed by a stub dial that immediately serves
// EOF.
type testOpenRegistry struct {
	mu      sync.Mutex
	opens   []string
	clients map[string]*Client
}

func newTestOpenRegistry() *testOpenRegistry {
	return &testOpenRegistry{clients: map[string]*Client{}}
}

func (r *testOpenRegistry) openFn() openFn {
	return func(ctx context.Context, socket string, sink EventSink) (*Client, error) {
		// Use a stub dial that delivers an empty stream and immediately
		// EOFs — Client construction succeeds, then the read loop
		// enters reconnect (which sleeps forever via realSleep but never
		// fires because we Close before then).
		dial := func(dctx context.Context, sock string) (*exec.Cmd, io.ReadWriteCloser, error) {
			return &exec.Cmd{}, newPipeReaderEOF(nil), nil
		}
		// Block the sleep forever so the reconnect doesn't hammer in
		// tests.
		blockingSleep := func(sctx context.Context, d time.Duration) <-chan struct{} {
			ch := make(chan struct{})
			go func() {
				<-sctx.Done()
				close(ch)
			}()
			return ch
		}
		c, err := openWith(ctx, socket, sink, dial, blockingSleep)
		if err != nil {
			return nil, err
		}
		r.mu.Lock()
		r.opens = append(r.opens, socket)
		r.clients[socket] = c
		r.mu.Unlock()
		return c, nil
	}
}

func (r *testOpenRegistry) opened() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.opens))
	copy(out, r.opens)
	return out
}

// TestSupervisor_StartEnumerates verifies that pre-existing files in the
// watch directory are opened synchronously during Start.
func TestSupervisor_StartEnumerates(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()

	// Pre-create three "sockets" (regular files — fsnotify and our enum
	// don't care about file type).
	for _, name := range []string{"kits", "t2", "t3"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	got := reg.opened()
	if len(got) != 3 {
		t.Fatalf("expected 3 opens, got %d: %v", len(got), got)
	}
}

// TestSupervisor_SkipsLockFiles verifies that tmux's `<socket>.lock` companion
// files are not opened — neither during initial enumeration nor on subsequent
// fsnotify Create events. Opening a `.lock` would cause tmux to create a fresh
// server named `<socket>.lock`, recursively spawning `<socket>.lock.lock`, etc.
func TestSupervisor_SkipsLockFiles(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()

	// Pre-create a socket and its lock companion. Only the socket should
	// be opened.
	if err := os.WriteFile(filepath.Join(dir, "kits"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "kits.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	if got := reg.opened(); len(got) != 1 || got[0] != "kits" {
		t.Fatalf("initial enum: expected [kits], got %v", got)
	}

	// Runtime Create of a `.lock` file must also be ignored.
	if err := os.WriteFile(filepath.Join(dir, "kits2.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// Real socket alongside it should still trigger an open.
	if err := os.WriteFile(filepath.Join(dir, "kits2"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if !testutil.WaitUntil(t, 2*time.Second, func() bool { return len(reg.opened()) == 2 }) {
		t.Fatalf("expected 2 opens (kits, kits2), got %v", reg.opened())
	}

	for _, name := range reg.opened() {
		if strings.HasSuffix(name, ".lock") {
			t.Fatalf("supervisor opened a .lock entry: %q", name)
		}
	}
}

// Regression: test-scaffolding tmux sockets (the unified rk-test-* umbrella,
// which now includes Playwright e2e servers named rk-test-e2e-*) accumulate in
// $TMUX_TMPDIR after test runs. Without this filter, every rk startup would
// call resolveBootstrap → createAnchor → `tmux new-session -d -s _rk-ctl`
// against each orphan socket, resurrecting the tmux server and pinning it open
// via the control-mode attach. The filter is a correctness guard (no
// resurrection), so under unification ALL rk-test-* sockets — e2e included —
// are skipped.
func TestSupervisor_SkipsGoTestSockets(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()

	cases := map[string]bool{
		// Skipped (unified rk-test-* umbrella, all roles including e2e)
		"rk-test-unit-12345-67890":          false,
		"rk-test-relay-12345-67890":         false,
		"rk-test-tmuxctl-12345-67890":       false,
		"rk-test-daemon-12345-67890":        false,
		"rk-test-e2e":                       false,
		"rk-test-e2e-coupling-12345-67890":  false,
		"rk-test-e2e-multi-12345-67890":     false,
		// Opened (non-test servers)
		"default":   true,
		"Some":      true,
		"rk-daemon": true,
	}
	for name := range cases {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	opened := make(map[string]bool)
	for _, name := range reg.opened() {
		opened[name] = true
	}
	for name, shouldOpen := range cases {
		if got := opened[name]; got != shouldOpen {
			t.Errorf("opened[%q] = %v, want %v", name, got, shouldOpen)
		}
	}
}

// TestSupervisor_CreateEvent verifies fsnotify-driven Open at runtime.
func TestSupervisor_CreateEvent(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	if got := reg.opened(); len(got) != 0 {
		t.Fatalf("pre-create: expected 0 opens, got %v", got)
	}

	// Create a "socket" file — fsnotify Create event fires Supervisor open.
	if err := os.WriteFile(filepath.Join(dir, "my-new"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if !testutil.WaitUntil(t, 2*time.Second, func() bool {
		got := reg.opened()
		return len(got) == 1 && got[0] == "my-new"
	}) {
		t.Fatalf("did not observe Create-driven Open within 2s, got %v", reg.opened())
	}
}

// TestSupervisor_RemoveEvent verifies that fsnotify Remove triggers Close + map
// eviction.
func TestSupervisor_RemoveEvent(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kits"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	// Confirm initial open.
	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return s.Get("kits") != nil },
		"initial open not registered")

	if err := os.Remove(filepath.Join(dir, "kits")); err != nil {
		t.Fatal(err)
	}
	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return s.Get("kits") == nil },
		"did not observe Remove-driven Close within 2s")
}

// TestSupervisor_SocketsAndGeneration verifies the covered-set and generation
// accessors the layout snapshotter consumes.
func TestSupervisor_SocketsAndGeneration(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	got := s.Sockets()
	covered := map[string]bool{}
	for _, name := range got {
		covered[name] = true
	}
	if len(got) != 2 || !covered["a"] || !covered["b"] {
		t.Fatalf("Sockets() = %v, want [a b]", got)
	}

	// A covered socket reports its Client's counter; an uncovered name is 0.
	if gen := s.Generation("a"); gen != s.Get("a").Generation() {
		t.Errorf("Generation(a) = %d, want the client counter", gen)
	}
	if gen := s.Generation("missing"); gen != 0 {
		t.Errorf("Generation(missing) = %d, want 0", gen)
	}
}

// TestSupervisor_OnSocketRemovedCallback verifies the socket-removed seam the
// snapshotter's tombstoning hangs off: the callback fires with the socket name
// after the Client is closed, and an unwired (nil) callback stays a no-op.
func TestSupervisor_OnSocketRemovedCallback(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kits"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	var mu sync.Mutex
	var removed []string
	s.OnSocketRemoved = func(name string) {
		mu.Lock()
		removed = append(removed, name)
		mu.Unlock()
	}

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return s.Get("kits") != nil },
		"initial open not registered")

	if err := os.Remove(filepath.Join(dir, "kits")); err != nil {
		t.Fatal(err)
	}
	testutil.MustWaitUntil(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(removed) == 1 && removed[0] == "kits"
	}, "OnSocketRemoved did not fire with the socket name")

	// The client must already be evicted when the callback has fired.
	if s.Get("kits") != nil {
		t.Error("client still registered after removal callback")
	}
}

// TestSupervisor_WatchDirMissing verifies that Start creates the watch dir
// when it doesn't exist.
func TestSupervisor_WatchDirMissing(t *testing.T) {
	resetLoggedUnknowns()
	base := t.TempDir()
	// Target a subdir that doesn't exist yet.
	target := filepath.Join(base, "tmux-1001")

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = target
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("watch dir not created: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("watch dir is not a directory")
	}
	// Verify 0o700 perms.
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Fatalf("expected mode 0o700, got %o", mode)
	}
}

// TestSupervisor_StopClosesAllClients verifies Stop cancels and closes every
// open Client.
func TestSupervisor_StopClosesAllClients(t *testing.T) {
	resetLoggedUnknowns()
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Confirm all opened.
	testutil.MustWaitUntil(t, 2*time.Second, func() bool {
		return s.Get("a") != nil && s.Get("b") != nil && s.Get("c") != nil
	}, "not all opens registered")

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.Stop(stopCtx); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	if s.Get("a") != nil || s.Get("b") != nil || s.Get("c") != nil {
		t.Fatal("map not cleared after Stop")
	}
}
