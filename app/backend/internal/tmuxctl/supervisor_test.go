package tmuxctl

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// Discovery tracks socket paths through attachment failure, removal, and rebirth.
func TestSupervisorSocketInventoryWithoutControlMode(t *testing.T) {
	dir := newSocketDir(t)
	makeSocket(t, dir, "managed")
	makeSocket(t, dir, "rk-test-excluded")
	sup := NewSupervisor(nil)
	sup.watchDirOverride = dir
	sup.open = func(context.Context, string, EventSink) (*Client, error) {
		return nil, errors.New("PTY unavailable")
	}
	if err := sup.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = sup.Stop(ctx)
	})

	sockets, _, changed := sup.SocketInventory()
	if (len(sockets) != 1 || !sockets["managed"]) || len(sup.Sockets()) != 0 {
		t.Fatalf("inventory = %v, covered = %v", sockets, sup.Sockets())
	}
	if err := os.Remove(filepath.Join(dir, "managed")); err != nil {
		t.Fatal(err)
	}
	sockets, _, _ = sup.SocketInventory()
	if len(sockets) != 0 {
		t.Fatalf("removed socket still listed: %v", sockets)
	}
	select {
	case <-changed:
	default:
		t.Fatal("removal did not signal the old snapshot")
	}
	makeSocket(t, dir, "managed")
	testutil.MustWaitUntil(t, 2*time.Second, func() bool {
		sockets, _, _ := sup.SocketInventory()
		return len(sockets) == 1 && sockets["managed"]
	}, "socket name was not surfaced again")
}

// The safety-net reader discovers and removes sockets without fsnotify events.
func TestSupervisorSocketInventoryWithoutWatch(t *testing.T) {
	dir := newSocketDir(t)
	sup := NewSupervisor(nil)
	sup.watchDir = dir
	initial, _, changed := sup.SocketInventory()
	if len(initial) != 0 || changed != nil {
		t.Fatalf("empty inventory = %v, changed = %v", initial, changed)
	}
	makeSocket(t, dir, "managed")
	makeSocket(t, dir, "rk-test-excluded")
	sockets, _, changed := sup.SocketInventory()
	if (len(sockets) != 1 || !sockets["managed"]) || changed != nil {
		t.Fatalf("inventory without a watcher = %v, changed = %v", sockets, changed)
	}
	if err := os.Remove(filepath.Join(dir, "managed")); err != nil {
		t.Fatal(err)
	}
	sockets, _, _ = sup.SocketInventory()
	if len(sockets) != 0 {
		t.Fatalf("removed socket still listed without a watcher: %v", sockets)
	}
}

// An overflow must wake an idle inventory reader and recover additions and
// removals whose filesystem events were dropped.
func TestSupervisorSocketInventoryRecoversOverflow(t *testing.T) {
	dir := newSocketDir(t)
	sup := NewSupervisor(nil)
	sup.watchDir = dir
	sup.open = newTestOpenRegistry().openFn()
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	// Start without a watch so overflow is the only way to find this create.
	sup.watcher = watcher
	sup.ctx, sup.cancel = context.WithCancel(t.Context())
	go sup.run()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := sup.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	overflow := func(changed <-chan struct{}) {
		t.Helper()
		select {
		case watcher.Errors <- fsnotify.ErrEventOverflow:
		case <-time.After(time.Second):
			t.Fatal("supervisor did not receive the overflow")
		}
		select {
		case <-changed:
		case <-time.After(time.Second):
			t.Fatal("overflow did not wake the inventory reader")
		}
	}
	initial, _, changed := sup.SocketInventory()
	if len(initial) != 0 || changed == nil {
		t.Fatalf("expected an empty watched inventory, got %v", initial)
	}
	makeSocket(t, dir, "managed")
	overflow(changed)
	names, added, changed := sup.SocketInventory()
	if !names["managed"] || !added["managed"] {
		t.Fatalf("missed create was not recovered: names %v, changed %v", names, added)
	}
	// Overflow re-arms the watch. Drop it again to simulate a lost Remove.
	if err := watcher.Remove(dir); err != nil && !errors.Is(err, fsnotify.ErrNonExistentWatch) {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "managed")); err != nil {
		t.Fatal(err)
	}
	overflow(changed)
	names, _, _ = sup.SocketInventory()
	if names["managed"] {
		t.Fatalf("missed removal still in inventory: %v", names)
	}
}

func startInventoryTestLoop(t *testing.T, dir string, watcher *fsnotify.Watcher) *Supervisor {
	t.Helper()
	sup := NewSupervisor(nil)
	sup.watchDir = dir
	sup.watcher = watcher
	sup.open = newTestOpenRegistry().openFn()
	sup.ctx, sup.cancel = context.WithCancel(t.Context())
	go sup.run()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := sup.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return sup
}

func sendInventoryTestEvent(t *testing.T, watcher *fsnotify.Watcher, event fsnotify.Event) {
	t.Helper()
	select {
	case watcher.Events <- event:
	case <-time.After(time.Second):
		t.Fatalf("supervisor did not receive %s", event)
	}
}

// Overflow must restore native notifications beyond the reconciliation scan,
// whether the directory is unchanged, already replaced, or still missing.
// Exercise directory replacement with the rename delivered and dropped.
func TestSupervisorOverflowRearmsCurrentSocketDirectory(t *testing.T) {
	for _, tc := range []struct {
		name             string
		moved            bool
		replacementReady bool
		deliverRename    bool
	}{
		{name: "unchanged"},
		{name: "replaced, rename dropped", moved: true, replacementReady: true},
		{name: "replaced, rename delivered", moved: true, replacementReady: true, deliverRename: true},
		{name: "missing, rename dropped", moved: true},
		{name: "missing, rename delivered", moved: true, deliverRename: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := newSocketDir(t)
			dir := filepath.Join(root, "current")
			makeDirectory := func() {
				t.Helper()
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			makeDirectory()
			if !tc.moved {
				makeSocket(t, dir, "first") // Present before the watch is attached.
			}
			watcher, err := fsnotify.NewWatcher()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = watcher.Close() })
			if err := watcher.Add(dir); err != nil {
				t.Fatal(err)
			}
			var rename fsnotify.Event
			if tc.moved {
				if err := os.Rename(dir, filepath.Join(root, "old")); err != nil {
					t.Fatal(err)
				}
				// Intercept the directory event before the supervisor can see it.
				deadline := time.After(2 * time.Second)
				for rename.Name == "" {
					select {
					case event := <-watcher.Events:
						if event.Name == dir && event.Op&(fsnotify.Rename|fsnotify.Remove) != 0 {
							rename = event
						}
					case <-deadline:
						t.Fatal("watcher did not report the directory move")
					}
				}
				if tc.replacementReady {
					makeDirectory()
					makeSocket(t, dir, "first")
				}
			}
			sup := startInventoryTestLoop(t, dir, watcher)
			_, _, changed := sup.SocketInventory()
			if tc.deliverRename {
				sendInventoryTestEvent(t, watcher, rename)
			}
			select {
			case watcher.Errors <- fsnotify.ErrEventOverflow:
			case <-time.After(time.Second):
				t.Fatal("supervisor did not receive the overflow")
			}
			if tc.moved && !tc.replacementReady {
				select {
				case <-changed:
				case <-time.After(time.Second):
					t.Fatal("missing directory did not signal watch loss")
				}
				makeDirectory()
				makeSocket(t, dir, "first")
			}
			testutil.MustWaitUntil(t, 2*time.Second, func() bool {
				names, _, _ := sup.SocketInventory()
				return names["first"] && sup.Get("first") != nil
			}, "first socket was not reconciled")
			makeSocket(t, dir, "later")
			testutil.MustWaitUntil(t, 2*time.Second, func() bool {
				names, _, _ := sup.SocketInventory()
				return names["later"]
			}, "a socket created after reconciliation did not reach the restored watch")
		})
	}
}

// Simulate kqueue re-announcing a known socket. Only actual name additions
// and removals notify inventory consumers, including a Create after removal.
func TestSupervisorInventoryIgnoresRepeatedSocketCreates(t *testing.T) {
	parent := t
	dir := newSocketDir(t)
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		t.Fatal(err)
	}
	// Deliver every event explicitly. No native notifications can mask a
	// redundant signal or accidentally supply one for a missed transition.
	sup := startInventoryTestLoop(t, dir, watcher)
	const name = "managed"
	path := filepath.Join(dir, name)
	for _, step := range []struct {
		name                    string
		op                      fsnotify.Op
		create, remove, present bool
		wantProbe, wantSignal   bool
	}{
		{name: "remove unknown", op: fsnotify.Remove},
		{name: "create unknown", op: fsnotify.Create, create: true, present: true, wantProbe: true, wantSignal: true},
		{name: "repeat create", op: fsnotify.Create, present: true},
		{name: "repeat again", op: fsnotify.Create, present: true},
		{name: "remove after replacement already appeared", op: fsnotify.Remove, create: true, remove: true, present: true},
		{name: "create ambiguous replacement", op: fsnotify.Create, present: true},
		{name: "remove known", op: fsnotify.Remove, remove: true, wantSignal: true},
		{name: "create after remove", op: fsnotify.Create, create: true, present: true, wantProbe: true, wantSignal: true},
	} {
		t.Run(step.name, func(t *testing.T) {
			_, _, changed := sup.SocketInventory()
			if step.remove {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if step.create {
				// Keep the socket for later steps that re-announce it.
				makeSocket(parent, dir, name)
			}
			sendInventoryTestEvent(t, watcher, fsnotify.Event{Name: path, Op: step.op})
			// The no-op event waits for the previous event to finish before
			// SocketInventory can detect a missing file by itself.
			sendInventoryTestEvent(t, watcher, fsnotify.Event{Name: path, Op: fsnotify.Write})
			signaled := false
			select {
			case <-changed:
				signaled = true
			default:
			}
			names, flagged, _ := sup.SocketInventory()
			if names[name] != step.present || flagged[name] != step.wantProbe || signaled != step.wantSignal {
				t.Fatalf("inventory = %v, probe flags = %v, signaled = %t", names, flagged, signaled)
			}
		})
	}
}

// An idle consumer waiting on an empty directory is signaled on watch loss,
// and the replacement directory is discovered even if its first socket
// already exists by the time the watch is rearmed.
func TestSupervisorSocketInventoryRecoversReplacedDirectory(t *testing.T) {
	root := newSocketDir(t)
	dir := filepath.Join(root, "sockets")
	sup := NewSupervisor(nil)
	sup.watchDirOverride = dir
	sup.open = newTestOpenRegistry().openFn()
	if err := sup.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = sup.Stop(ctx)
	})

	initial, _, changed := sup.SocketInventory()
	if len(initial) != 0 || changed == nil {
		t.Fatalf("expected an empty, watched directory, got %v", initial)
	}
	if err := os.Rename(dir, filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("moving the watched directory did not wake idle inventory consumers")
	}
	_, _, recovering := sup.SocketInventory()
	if recovering == nil {
		t.Fatal("a recovering watch did not offer a resumption signal")
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	makeSocket(t, dir, "replacement")
	select {
	case <-recovering:
	case <-time.After(2 * time.Second):
		t.Fatal("recovering the watch did not wake idle inventory consumers")
	}
	testutil.MustWaitUntil(t, 3*time.Second, func() bool {
		sockets, _, wake := sup.SocketInventory()
		return sockets["replacement"] && wake != nil && sup.Get("replacement") != nil
	}, "replacement socket was not discovered and covered")

	makeSocket(t, dir, "later")
	testutil.MustWaitUntil(t, 2*time.Second, func() bool {
		sockets, _, _ := sup.SocketInventory()
		return sockets["later"]
	}, "replacement directory did not receive later socket events")
}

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

// newSocketDir returns a short-pathed folder for real unix sockets. The path
// stays under the sun_path limit (~104 bytes on macOS), which t.TempDir() can
// overrun because it embeds the test name.
func newSocketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "rk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// makeSocket binds a real unix socket named name in dir, the way a tmux server
// does, and closes it when the test ends.
func makeSocket(t *testing.T, dir, name string) {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
}

// skipIfNoSocketRemoveEvents skips tests that need fsnotify to deliver Remove
// for a unix socket. The kqueue backend (macOS) cannot watch socket files, so it
// never reports their removal; inotify (Linux) does.
func skipIfNoSocketRemoveEvents(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "darwin" {
		t.Skip("fsnotify's kqueue backend does not deliver Remove for unix sockets")
	}
}

// distinct returns the sorted unique names. The kqueue backend re-announces
// existing sockets as Create on every directory change, so event-driven
// assertions compare name sets rather than open counts.
func distinct(names []string) []string {
	out := slices.Clone(names)
	slices.Sort(out)
	return slices.Compact(out)
}

// writeRegularFile creates an empty regular file named name in dir.
func writeRegularFile(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestSupervisor_StartEnumerates verifies that pre-existing sockets in the
// watch directory are opened synchronously during Start.
func TestSupervisor_StartEnumerates(t *testing.T) {
	resetLoggedUnknowns()
	dir := newSocketDir(t)

	for _, name := range []string{"kits", "t2", "t3"} {
		makeSocket(t, dir, name)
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
	dir := newSocketDir(t)

	// Pre-create a socket and its lock companion. Only the socket should
	// be opened.
	makeSocket(t, dir, "kits")
	writeRegularFile(t, dir, "kits.lock")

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
	writeRegularFile(t, dir, "kits2.lock")
	// Real socket alongside it should still trigger an open.
	makeSocket(t, dir, "kits2")

	if !testutil.WaitUntil(t, 2*time.Second, func() bool { return len(distinct(reg.opened())) == 2 }) {
		t.Fatalf("expected opens of kits and kits2, got %v", reg.opened())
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
	dir := newSocketDir(t)

	cases := map[string]bool{
		// Skipped (unified rk-test-* umbrella, all roles including e2e)
		"rk-test-unit-12345-67890":         false,
		"rk-test-relay-12345-67890":        false,
		"rk-test-tmuxctl-12345-67890":      false,
		"rk-test-daemon-12345-67890":       false,
		"rk-test-e2e":                      false,
		"rk-test-e2e-coupling-12345-67890": false,
		"rk-test-e2e-multi-12345-67890":    false,
		// Opened (non-test servers)
		"default":   true,
		"Some":      true,
		"rk-daemon": true,
	}
	for name := range cases {
		makeSocket(t, dir, name)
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
	dir := newSocketDir(t)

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

	// Bind a socket — fsnotify Create event fires Supervisor open.
	makeSocket(t, dir, "my-new")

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
	skipIfNoSocketRemoveEvents(t)
	resetLoggedUnknowns()
	dir := newSocketDir(t)
	makeSocket(t, dir, "kits")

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
	dir := newSocketDir(t)
	for _, name := range []string{"a", "b"} {
		makeSocket(t, dir, name)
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
	skipIfNoSocketRemoveEvents(t)
	resetLoggedUnknowns()
	dir := newSocketDir(t)
	makeSocket(t, dir, "kits")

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
	dir := newSocketDir(t)
	for _, name := range []string{"a", "b", "c"} {
		makeSocket(t, dir, name)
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

// TestSupervisor_IgnoresNonSocketEntries verifies that only unix sockets reach
// openSocket: a regular file and a `.lock` companion beside a real socket are
// ignored at start-up and on fsnotify Create.
func TestSupervisor_IgnoresNonSocketEntries(t *testing.T) {
	resetLoggedUnknowns()
	dir := newSocketDir(t)
	makeSocket(t, dir, "kits")
	writeRegularFile(t, dir, "notes.txt")
	writeRegularFile(t, dir, "kits.lock")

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
		t.Fatalf("start-up scan: expected [kits], got %v", got)
	}

	// The event loop handles events in order, so once the later socket has
	// opened the regular files created before it have been seen and skipped.
	writeRegularFile(t, dir, "later.txt")
	writeRegularFile(t, dir, "later.lock")
	makeSocket(t, dir, "later")

	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return s.Get("later") != nil },
		"socket Create did not open a Client")
	if got := distinct(reg.opened()); !slices.Equal(got, []string{"kits", "later"}) {
		t.Fatalf("after Create events: expected [kits later], got %v", got)
	}
}

// TestSupervisor_WatchDirHonorsTmuxTmpdir verifies that with no override the
// supervisor watches <TMUX_TMPDIR>/tmux-<uid>, not TMUX_TMPDIR itself, so a
// stray regular file in TMUX_TMPDIR is never offered to openSocket.
func TestSupervisor_WatchDirHonorsTmuxTmpdir(t *testing.T) {
	resetLoggedUnknowns()
	base := newSocketDir(t)
	t.Setenv("TMUX_TMPDIR", base)
	sockDir := tmux.SocketDir()
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	makeSocket(t, sockDir, "kits")
	writeRegularFile(t, base, "stray")

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.open = reg.openFn()

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	if s.watchDir != sockDir {
		t.Fatalf("watchDir = %q, want %q", s.watchDir, sockDir)
	}
	if got := reg.opened(); len(got) != 1 || got[0] != "kits" {
		t.Fatalf("expected [kits], got %v", got)
	}
}

// TestSupervisor_CloseSocket verifies the name-only Remove path: closing a
// covered socket evicts its Client and fires OnSocketRemoved, and closing a name
// that never opened (a filtered regular file) is a harmless no-op.
func TestSupervisor_CloseSocket(t *testing.T) {
	resetLoggedUnknowns()
	dir := newSocketDir(t)
	makeSocket(t, dir, "kits")

	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDirOverride = dir
	s.open = reg.openFn()
	var removed []string
	s.OnSocketRemoved = func(name string) { removed = append(removed, name) }

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.Stop(stopCtx)
	})

	s.closeSocket("never-opened.txt")
	if len(removed) != 0 || s.Get("kits") == nil {
		t.Fatalf("closing an unknown name disturbed state: removed=%v", removed)
	}

	s.closeSocket("kits")
	if s.Get("kits") != nil || !slices.Equal(removed, []string{"kits"}) {
		t.Fatalf("closeSocket(kits): client=%v removed=%v", s.Get("kits"), removed)
	}
}

// The socket gate accepts UNIX sockets and excludes files, directories and
// paths that no longer exist.
func TestIsUnixSocket(t *testing.T) {
	dir := newSocketDir(t)
	makeSocket(t, dir, "sock")
	writeRegularFile(t, dir, "file")
	if err := os.Mkdir(filepath.Join(dir, "directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	sup := NewSupervisor(nil)
	sup.watchDir = dir
	for name, want := range map[string]bool{"sock": true, "file": false, "directory": false, "missing": false} {
		if got := sup.refreshSocketLocked(name); got != want {
			t.Errorf("socket presence for %q = %t, want %t", name, got, want)
		}
	}
}

func TestSupervisor_ObserveSocket(t *testing.T) {
	dir := newSocketDir(t)
	reg := newTestOpenRegistry()
	s := NewSupervisor(nil)
	s.watchDir = dir
	s.open = reg.openFn()

	// Unstarted supervisor (nil ctx) is a safe no-op.
	makeSocket(t, dir, "home")
	s.ObserveSocket("home")
	if got := reg.opened(); len(got) != 0 {
		t.Fatalf("ObserveSocket before Start opened %v, want none", got)
	}

	// Started supervisor synchronously registers and opens the socket.
	s.ctx = context.Background()
	s.ObserveSocket("home")
	if s.Get("home") == nil {
		t.Fatal("ObserveSocket did not synchronously register home client")
	}
	if got := s.Sockets(); !slices.Equal(got, []string{"home"}) {
		t.Errorf("Sockets() = %v, want [home]", got)
	}

	// Non-candidate names are ignored, and an already-open client is not bounced.
	makeSocket(t, dir, "rk-test-ignored")
	s.ObserveSocket("rk-test-ignored")
	s.ObserveSocket("home")
	if got := reg.opened(); len(got) != 1 || got[0] != "home" {
		t.Errorf("opened() = %v, want single [home] open", got)
	}
	_ = s.Get("home").Close()
}

// TestSupervisor_ObserveSocketConcurrentOpenClosesDisplaced proves that when
// ObserveSocket and fsnotify.Create race into openSocket for the same socket,
// the displaced Client is closed cleanly instead of leaking its PTY/read loop.
func TestSupervisor_ObserveSocketConcurrentOpenClosesDisplaced(t *testing.T) {
	dir := newSocketDir(t)
	makeSocket(t, dir, "home")

	baseOpen := newTestOpenRegistry().openFn()
	var (
		mu       sync.Mutex
		created  []*Client
		bothIn   = make(chan struct{})
		release  = make(chan struct{})
		entered  int
	)
	s := NewSupervisor(nil)
	s.watchDir = dir
	s.ctx = context.Background()
	s.open = func(ctx context.Context, socket string, sink EventSink) (*Client, error) {
		c, err := baseOpen(ctx, socket, sink)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		created = append(created, c)
		entered++
		if entered == 2 {
			close(bothIn)
		}
		mu.Unlock()
		<-release
		return c, nil
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s.ObserveSocket("home")
	}()
	go func() {
		defer wg.Done()
		s.observeSocket("home")
	}()

	<-bothIn
	close(release)
	wg.Wait()

	survivor := s.Get("home")
	if survivor == nil {
		t.Fatal("expected a surviving Client registered for home")
	}
	if len(created) != 2 {
		t.Fatalf("created %d clients, want 2", len(created))
	}
	var displaced *Client
	for _, c := range created {
		if c != survivor {
			displaced = c
		}
	}
	if displaced == nil {
		t.Fatal("could not identify displaced Client")
	}
	select {
	case <-displaced.done:
	case <-time.After(2 * time.Second):
		t.Fatal("displaced Client was not closed (leaked goroutine/PTY)")
	}
	_ = survivor.Close()
}
