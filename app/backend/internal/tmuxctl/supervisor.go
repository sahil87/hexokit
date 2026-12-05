package tmuxctl

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"

	"rk/internal/tmux"
)

// isTmuxSocketCandidate returns false for entries that are known to live in
// the tmux socket folder but are not server sockets. tmux writes a `<socket>.lock`
// advisory-lock file next to each server socket during startup; opening a
// control-mode client against the `.lock` name would cause tmux to create a
// fresh server with that name (which in turn births `<socket>.lock.lock`),
// triggering unbounded recursion under fsnotify.
//
// Test scaffolding sockets (the unified rk-test-* umbrella, which now
// includes Playwright e2e servers named rk-test-e2e-*) are also skipped:
// tmuxctl's resolveBootstrap calls `tmux new-session -d -s _rk-ctl` when no
// session exists, which would RESURRECT every orphan test socket on each rk
// startup and keep the tmux server alive via the control-mode attach. This is
// a correctness guard (no resurrection), not UI noise reduction, so it stays
// regardless of the /api/servers change.
func isTmuxSocketCandidate(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.HasSuffix(name, ".lock") {
		return false
	}
	if tmux.IsTestServerName(name) {
		return false
	}
	return true
}

// openFn is the function used by Supervisor to instantiate a Client for a
// newly-observed socket. Production: Open. Tests inject a stub.
type openFn func(ctx context.Context, socket string, sink EventSink) (*Client, error)

// SinkFactory builds the per-socket EventSink the Supervisor wires into each
// Client. It receives the socket (server) name and the per-socket
// ActiveWindowTracker the Supervisor allocated for it, so the returned sink can
// record active-window state into that Client's own tracker. The factory is
// the seam that binds one tracker per Client (the read-loop goroutine owns the
// writes). Tests may pass a factory that ignores the tracker.
type SinkFactory func(server string, tracker *ActiveWindowTracker) EventSink

// Supervisor owns a per-tmux-socket map of Clients, automatically opening a
// Client when a new socket appears in the watch directory and closing one
// when its socket is removed.
//
// The watch directory is the tmux socket folder, `<TMUX_TMPDIR or
// /tmp>/tmux-<uid>/`, resolved by tmux.SocketDir. Only unix-socket entries open
// a Client. If the directory does not exist, it is created with mode 0o700
// (matching tmux's own convention) and fsnotify watches the now-existing
// directory for subsequent socket creates.
type Supervisor struct {
	sinkFactory SinkFactory
	watchDir    string

	mu       sync.Mutex
	clients  map[string]*Client
	trackers map[string]*ActiveWindowTracker

	socketMu      sync.Mutex
	sockets       map[string]observedSocket
	nextSocketID  uint64
	socketChanged chan struct{}

	watcher *fsnotify.Watcher
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}

	// open is the constructor used for each Client. Tests override this
	// via newTestSupervisor.
	open openFn

	// watchDirOverride, when non-empty, replaces the resolved watch dir.
	// Tests use this to point Start at a temp directory.
	watchDirOverride string

	// OnSocketRemoved, when non-nil, is invoked (outside the supervisor mutex,
	// on the event-loop goroutine) after a socket's Client has been closed —
	// i.e. after the owning tmux server exited. Set it BEFORE Start. The
	// layout snapshotter uses this seam to tombstone the dead server's last
	// snapshot. Nil-safe: unwired supervisors behave exactly as before.
	OnSocketRemoved func(name string)
}

type observedSocket struct {
	info os.FileInfo
	id   uint64
}

// NewSupervisor constructs a Supervisor that builds one EventSink per socket via
// the supplied factory, each bound to that socket's own ActiveWindowTracker. A
// nil factory degrades every Client to a NoOpSink (control-mode observed only
// via the generation counter, no active-window tracking). The watch directory
// is resolved at Start time, not here.
func NewSupervisor(factory SinkFactory) *Supervisor {
	if factory == nil {
		factory = func(string, *ActiveWindowTracker) EventSink { return NoOpSink{} }
	}
	return &Supervisor{
		sinkFactory:   factory,
		clients:       map[string]*Client{},
		trackers:      map[string]*ActiveWindowTracker{},
		sockets:       map[string]observedSocket{},
		socketChanged: make(chan struct{}),
		done:          make(chan struct{}),
		open:          Open,
	}
}

// Start enumerates the watch directory, opens a Client for each existing
// socket, and begins the fsnotify-driven runtime loop. The initial enumeration
// is synchronous so callers (e.g., `rk serve`) observe a fully-populated map
// before HTTP serving begins; the runtime loop runs in a goroutine.
//
// Per-socket Open failures (e.g., PTY unavailable) are logged via slog.Warn
// but do not abort Start.
func (s *Supervisor) Start(ctx context.Context) error {
	if s.watchDirOverride != "" {
		s.watchDir = s.watchDirOverride
	} else {
		s.watchDir = tmux.SocketDir()
	}

	if err := ensureWatchDir(s.watchDir); err != nil {
		return fmt.Errorf("ensure watch dir: %w", err)
	}

	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("fsnotify.NewWatcher: %w", err)
	}
	if err := w.Add(s.watchDir); err != nil {
		_ = w.Close()
		return fmt.Errorf("watcher.Add(%s): %w", s.watchDir, err)
	}
	s.watcher = w

	// Snapshot existing sockets synchronously.
	entries, err := os.ReadDir(s.watchDir)
	if err != nil {
		slog.Warn("tmuxctl: read watch dir at start", "path", s.watchDir, "err", err)
	} else {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if !isTmuxSocketCandidate(e.Name()) {
				continue
			}
			info, err := e.Info()
			if err != nil || !tmux.IsSocketMode(info.Mode()) {
				continue
			}
			s.socketMu.Lock()
			s.noteSocketLocked(e.Name(), info)
			s.socketMu.Unlock()
			s.openSocket(ctx, e.Name())
		}
	}

	s.ctx, s.cancel = context.WithCancel(ctx)
	go s.run()
	return nil
}

// Stop closes every Client and tears down the watcher. Idempotent. The
// supplied ctx provides a teardown deadline; if it expires before all Clients
// finish closing, Stop returns its error but still completes the close-all
// best-effort.
func (s *Supervisor) Stop(ctx context.Context) error {
	if s.cancel != nil {
		s.cancel()
	}
	if s.watcher != nil {
		_ = s.watcher.Close()
	}

	// Close all Clients in parallel.
	s.mu.Lock()
	clients := make([]*Client, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.clients = map[string]*Client{}
	s.trackers = map[string]*ActiveWindowTracker{}
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func(cl *Client) {
			defer wg.Done()
			_ = cl.Close()
		}(c)
	}

	doneCh := make(chan struct{})
	go func() {
		wg.Wait()
		close(doneCh)
	}()

	select {
	case <-doneCh:
		<-s.done
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// run is the fsnotify event loop. Exits when the watcher is closed.
func (s *Supervisor) run() {
	defer close(s.done)
	for {
		select {
		case <-s.ctx.Done():
			return
		case ev, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			name := filepath.Base(ev.Name)
			if !isTmuxSocketCandidate(name) {
				continue
			}
			if ev.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
				s.forgetSocket(name)
				s.closeSocket(name)
			}
			if ev.Op&fsnotify.Create != 0 {
				if info, ok := socketFileInfo(ev.Name); ok {
					s.socketMu.Lock()
					s.noteSocketLocked(name, info)
					s.socketMu.Unlock()
					s.openSocket(s.ctx, name)
				}
			}
		case err, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			slog.Warn("tmuxctl: watcher error", "err", err)
		}
	}
}

func socketFileInfo(path string) (os.FileInfo, bool) {
	info, err := os.Lstat(path)
	return info, err == nil && tmux.IsSocketMode(info.Mode())
}

func (s *Supervisor) noteSocketLocked(name string, info os.FileInfo) {
	if old, exists := s.sockets[name]; exists && os.SameFile(old.info, info) {
		return
	}
	s.nextSocketID++
	s.sockets[name] = observedSocket{info: info, id: s.nextSocketID}
	close(s.socketChanged)
	s.socketChanged = make(chan struct{})
}

func (s *Supervisor) forgetSocket(name string) {
	s.socketMu.Lock()
	defer s.socketMu.Unlock()
	s.forgetSocketLocked(name)
}

func (s *Supervisor) forgetSocketLocked(name string) {
	if _, exists := s.sockets[name]; !exists {
		return
	}
	delete(s.sockets, name)
	close(s.socketChanged)
	s.socketChanged = make(chan struct{})
}

// SocketInventory returns the observed sockets, including those without
// control-mode coverage. An ID lasts until the path disappears. The returned
// channel closes when the snapshot changes. A nil channel means startup
// could not establish a watch, so the caller should resample the inventory.
func (s *Supervisor) SocketInventory() (map[string]uint64, <-chan struct{}) {
	s.socketMu.Lock()
	defer s.socketMu.Unlock()
	if s.watcher == nil && s.watchDir != "" {
		entries, _ := os.ReadDir(s.watchDir)
		for _, entry := range entries {
			if isTmuxSocketCandidate(entry.Name()) {
				if info, ok := socketFileInfo(filepath.Join(s.watchDir, entry.Name())); ok {
					s.noteSocketLocked(entry.Name(), info)
				}
			}
		}
	}
	out := make(map[string]uint64, len(s.sockets))
	for name := range s.sockets {
		// kqueue cannot reliably report removals of Unix socket files.
		info, err := os.Lstat(filepath.Join(s.watchDir, name))
		switch {
		case os.IsNotExist(err), err == nil && !tmux.IsSocketMode(info.Mode()):
			s.forgetSocketLocked(name)
			continue
		case err == nil:
			s.noteSocketLocked(name, info)
		}
		out[name] = s.sockets[name].id
	}
	if s.watcher == nil {
		return out, nil
	}
	return out, s.socketChanged
}

// openSocket opens (or replaces) the Client for a socket. Safe to call from
// multiple goroutines; the mutex serialises map mutations.
func (s *Supervisor) openSocket(ctx context.Context, name string) {
	s.mu.Lock()
	// Defensive: close any prior Client of the same name (close-then-reopen
	// during the same Supervisor lifetime).
	prev := s.clients[name]
	s.mu.Unlock()
	if prev != nil {
		_ = prev.Close()
	}

	// Allocate a fresh per-socket tracker and bind the sink to it. A
	// close-then-reopen of the same socket gets a new tracker so stale state
	// from the prior Client never leaks across the gap; the new Client's
	// OnConnectionEstablished re-seeds it from live tmux state.
	tracker := NewActiveWindowTracker()
	sink := s.sinkFactory(name, tracker)

	c, err := s.open(ctx, name, sink)
	if err != nil {
		slog.Warn("tmuxctl: PTY unavailable, control-mode disabled", "socket", name, "err", err)
		return
	}

	s.mu.Lock()
	s.clients[name] = c
	s.trackers[name] = tracker
	s.mu.Unlock()
	// Socket lifecycle is logged at INFO so the daemon log reconstructs the
	// timeline of when a tmux server's socket appeared/disappeared — essential
	// context when correlating an unexpected server teardown with the
	// `audit=kill` lines emitted by internal/tmux.
	slog.Info("tmuxctl: socket opened", "socket", name)
}

// closeSocket closes the Client for a socket (if any) and removes it from the
// map.
func (s *Supervisor) closeSocket(name string) {
	s.mu.Lock()
	c, ok := s.clients[name]
	if ok {
		delete(s.clients, name)
	}
	delete(s.trackers, name)
	s.mu.Unlock()
	if ok {
		// A socket removal means the tmux server exited (socket files are
		// removed by tmux on server shutdown). Logged at WARN so a server
		// vanishing is visible at the default level and timestamps line up
		// with the `audit=kill` teardown lines that caused it.
		slog.Warn("tmuxctl: socket removed (tmux server exited)", "socket", name)
		_ = c.Close()
		if s.OnSocketRemoved != nil {
			s.OnSocketRemoved(name)
		}
	}
}

// Sockets returns the names of the currently covered sockets (those with a
// live Client). This is the daemon's covered-server set — the layout
// snapshotter enumerates it so its scope filter is exactly the supervisor's
// (rk-test-*/.lock candidates never open a Client).
func (s *Supervisor) Sockets() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.clients))
	for name := range s.clients {
		out = append(out, name)
	}
	return out
}

// Generation returns the control-mode generation counter for the named
// socket's Client, or 0 when no Client exists. Convenience over Get for
// callers (the layout snapshotter) that only need the counter.
func (s *Supervisor) Generation(name string) int64 {
	c := s.Get(name)
	if c == nil {
		return 0
	}
	return c.Generation()
}

// Get returns the Client for the named socket if one exists. Used by the SSE
// hub to obtain the per-server generation counter.
func (s *Supervisor) Get(socket string) *Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clients[socket]
}

// ActiveWindow returns the tracked active `@wid` for the given session group on
// the named server, and whether a tracked entry exists. The read path
// (sessions.FetchSessions) consumes this as the Tier-1 active-window signal. A
// server with no Client (control-mode unavailable) or a group with no tracked
// entry returns ("", false), so the caller falls back to the base-pointer
// (Tier 2) derivation. This is the server-keyed read accessor the
// ActiveWindowProvider seam adapts.
func (s *Supervisor) ActiveWindow(server, group string) (string, bool) {
	s.mu.Lock()
	tracker := s.trackers[server]
	s.mu.Unlock()
	if tracker == nil {
		return "", false
	}
	return tracker.Get(group)
}

func ensureWatchDir(path string) error {
	info, err := os.Stat(path)
	if err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s exists but is not a directory", path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	slog.Warn("tmuxctl: socket directory missing", "path", path)
	return os.MkdirAll(path, 0o700)
}
