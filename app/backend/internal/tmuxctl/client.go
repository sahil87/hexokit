package tmuxctl

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creack/pty"

	"hexokit/internal/tmux"
)

// Backoff bounds for the reconnect FSM. The sequence is 250ms → 500ms → 1s →
// 2s → 5s → 5s … with reset on the first non-%begin event observed after a
// successful reconnect.
const (
	initialBackoff = 250 * time.Millisecond
	maxBackoff     = 5 * time.Second
)

// serverProbeTimeout bounds the side-effect-free `list-sessions` liveness probe
// in probeAndFirstSession. Mirrors the 2s used by internal/tmux.probeServerAlive
// (tmux.go:1359) — long enough for a momentarily busy server, short enough that
// a hung tmux cannot block a dial/reconnect (Constitution: Process Execution).
const serverProbeTimeout = 2 * time.Second

// teardownWaitTimeout bounds cmd.Wait() after killing the control-mode child so
// a wedged subprocess cannot block readLoop or Client.Close(). Variable (not
// const) so unit tests can exercise the timeout branch without sleeping 2s.
var teardownWaitTimeout = 2 * time.Second

// waitProcessFn is the process-reap seam behind reapProcessBounded so unit
// tests can simulate a stalled Wait() cleanly without leaking processes.
var waitProcessFn = func(cmd *exec.Cmd) error { return cmd.Wait() }

// reapProcessBounded kills cmd.Process (if started) and waits up to timeout for
// cmd.Wait() to return. Always returns once timeout elapses so a stuck child
// never wedges readLoop disconnect teardown or Client.Close().
func reapProcessBounded(cmd *exec.Cmd, socket string, timeout time.Duration, waitFn func(*exec.Cmd) error) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	waitCh := make(chan struct{})
	go func() {
		_ = waitFn(cmd)
		close(waitCh)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-waitCh:
	case <-timer.C:
		slog.Warn("tmuxctl: timed out waiting for control client exit", "socket", socket, "pid", cmd.Process.Pid, "timeout", timeout)
	}
}

// dialFn opens a fresh control-mode subprocess + PTY for the given socket.
// Returns (cmd, pty, error). Both cmd and pty must be released by the caller
// (cmd.Wait + pty.Close) when the connection ends.
//
// Tests inject a stub dialFn to drive the reconnect FSM without touching tmux.
type dialFn func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error)

// sleepFn returns a channel that delivers when the duration elapses (or never
// in tests). Replaced in tests with a fake clock.
type sleepFn func(ctx context.Context, d time.Duration) <-chan struct{}

// stampOrigin is the deployment origin (e.g. "http://127.0.0.1:3001") the serve
// process injects once at startup (cmd/xk/serve.go) so every dial can stamp it
// onto the covered tmux server's @rk_srv_origin option. Empty (the zero value,
// e.g. when tmuxctl is used outside `rk serve`) means "no stamping".
//
// Written once before Supervisor.Start and read from dial goroutines — no
// mutation after startup, so no lock is needed.
var stampOrigin string

// SetStampOrigin injects the origin stampServerOrigin stamps on every dial.
// Call once from serve startup, before Supervisor.Start.
func SetStampOrigin(origin string) {
	stampOrigin = origin
}

// setServerOriginFn is the seam behind the origin stamp so the gate logic is
// unit-testable without a live tmux server. Production delegates to
// tmux.SetServerOrigin.
var setServerOriginFn = tmux.SetServerOrigin

// stampServerOrigin writes the injected deployment origin to the dialed
// server's @rk_srv_origin user option. Runs on every dial AND every reconnect
// (from productionDial), which is what heals the value across daemon restarts
// and stamps servers born after startup. Skipped when no origin was injected
// (non-serve consumers) or the socket is not admitted by this deployment's
// RK_SERVER_ALLOWLIST (tmux.ServerAllowed) — an allowlisted deployment (e.g.
// the e2e backend) must never overwrite a host server's origin. Non-fatal on
// error: a momentarily unreachable server must not abort the dial (same
// contract as the SetExitEmptyOff backstop it rides beside). Unconditional
// write — dials are rare, so a read-compare would only double the tmux calls.
func stampServerOrigin(ctx context.Context, socket string) {
	if stampOrigin == "" || !tmux.ServerAllowed(socket) {
		return
	}
	if err := setServerOriginFn(ctx, socket, stampOrigin); err != nil {
		slog.Debug("tmuxctl: stamp @rk_srv_origin failed (non-fatal)", "socket", socket, "origin", stampOrigin, "err", err)
	}
}

// realSleep is the production sleepFn. The returned channel fires once after
// d, OR closes early if ctx is cancelled.
func realSleep(ctx context.Context, d time.Duration) <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
		}
		close(ch)
	}()
	return ch
}

// Client manages a single long-lived `tmux -CC` control-mode subscription for
// one tmux server (identified by socket name). Notifications are pushed into
// the configured EventSink from a single goroutine.
type Client struct {
	socket string
	sink   EventSink

	ctx    context.Context
	cancel context.CancelFunc

	// Generation is incremented on every notification dispatched from the
	// read loop. Readers (the SSE hub) Compare a prior value against the
	// current to detect change; Wait(after) returns a channel that closes
	// when generation > after.
	generation atomic.Int64

	mu      sync.Mutex
	waiters []waiter

	dial  dialFn
	sleep sleepFn

	closeOnce sync.Once
	done      chan struct{}
}

type waiter struct {
	after int64
	ch    chan struct{}
}

// Open begins a tmux control-mode subscription on the given socket name. The
// returned Client owns its read goroutine and reconnect FSM. The call is
// non-blocking — disconnects after the initial open are handled by reconnect
// and are not surfaced as errors from Open.
//
// The initial dial is synchronous so the caller (the Supervisor) sees the
// PTY-unavailable case via a returned error.
func Open(ctx context.Context, socket string, sink EventSink) (*Client, error) {
	return openWith(ctx, socket, sink, productionDial, realSleep)
}

// openWith is the test-injectable variant of Open. Production callers use
// Open.
func openWith(ctx context.Context, socket string, sink EventSink, dial dialFn, sleep sleepFn) (*Client, error) {
	if sink == nil {
		sink = NoOpSink{}
	}
	cctx, cancel := context.WithCancel(ctx)
	c := &Client{
		socket: socket,
		sink:   sink,
		ctx:    cctx,
		cancel: cancel,
		dial:   dial,
		sleep:  sleep,
		done:   make(chan struct{}),
	}

	// Initial dial — synchronous so PTY-unavailable errors propagate to
	// the caller. Subsequent reconnects after disconnect happen in the
	// read loop.
	cmd, ptmx, err := dial(cctx, socket)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("tmuxctl: initial dial: %w", err)
	}
	go c.readLoop(cmd, ptmx)
	return c, nil
}

// Close terminates the subscription. Idempotent — safe to call multiple times.
// Blocks until the read goroutine returns (or returns immediately on second
// call).
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.cancel()
		<-c.done
	})
	return nil
}

// Generation returns the current generation counter. Each handled notification
// increments it; the safety-net SSE poll uses it to detect "did anything
// change since the last snapshot."
func (c *Client) Generation() int64 {
	return c.generation.Load()
}

// Wait returns a channel that closes when the generation counter advances past
// `after`. If generation > after at call time, the returned channel is
// already-closed. Single-use; callers SHALL re-call Wait after each event
// consumed.
func (c *Client) Wait(after int64) <-chan struct{} {
	if c.generation.Load() > after {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Re-check after taking the lock — a notification may have raced with
	// the caller and incremented generation since the load above.
	if c.generation.Load() > after {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	w := waiter{after: after, ch: make(chan struct{})}
	c.waiters = append(c.waiters, w)
	return w.ch
}

// bumpGeneration increments the counter and closes any waiters whose `after`
// is now exceeded. Called from the read loop after each handled notification.
func (c *Client) bumpGeneration() {
	gen := c.generation.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.waiters) == 0 {
		return
	}
	remaining := c.waiters[:0]
	for _, w := range c.waiters {
		if gen > w.after {
			close(w.ch)
			continue
		}
		remaining = append(remaining, w)
	}
	c.waiters = remaining
}

// readLoop owns the lifecycle of one open `tmux -CC` subprocess + PTY, plus
// the reconnect FSM. It exits when c.ctx is cancelled.
func (c *Client) readLoop(initialCmd *exec.Cmd, initialPty io.ReadWriteCloser) {
	defer close(c.done)

	cmd := initialCmd
	ptmx := initialPty
	backoff := initialBackoff

	for {
		if cmd == nil {
			// Reconnect path. Wait `backoff`, then dial.
			select {
			case <-c.ctx.Done():
				return
			case <-c.sleep(c.ctx, backoff):
			}
			if c.ctx.Err() != nil {
				return
			}
			var err error
			cmd, ptmx, err = c.dial(c.ctx, c.socket)
			if err != nil {
				slog.Debug("tmuxctl: reconnect dial failed", "socket", c.socket, "err", err, "backoff", backoff)
				backoff = doubleBackoff(backoff)
				continue
			}
		}

		// Drive the read loop until disconnect.
		// A watcher goroutine closes the PTY/pipe when the parent context is
		// cancelled, so a blocked bufio.Scanner.Read returns EOF instead
		// of hanging forever during Close().
		stopWatcher := make(chan struct{})
		watcherDone := make(chan struct{})
		go func(p io.Closer) {
			defer close(watcherDone)
			select {
			case <-c.ctx.Done():
				_ = p.Close()
			case <-stopWatcher:
			}
		}(ptmx)

		established := false
		seenNonBegin := false
		scanner := bufio.NewScanner(ptmx)
		// Tmux's `pane_output` lines and notifications can be long; bump
		// the scanner buffer so we don't truncate large status replies.
		scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)

	scanLoop:
		for scanner.Scan() {
			if c.ctx.Err() != nil {
				break
			}
			line := scanner.Text()
			ev := ParseLine(line)

			switch v := ev.(type) {
			case BeginEvent:
				if !established {
					established = true
					c.sink.OnConnectionEstablished()
				}
				continue
			case ExitEvent:
				// Tmux control mode is exiting — tear down immediately instead
				// of waiting for PTY/pipe EOF, which can hang across versions
				// and pin the dying tmux server open on its socket.
				slog.Debug("tmuxctl: control mode exit", "socket", c.socket, "reason", v.Reason)
				break scanLoop
			case EndEvent, ErrorEvent, IgnoredEvent:
				continue
			}

			// First non-%begin event after a successful (re)connect
			// resets backoff. Treat any typed notification as the
			// "successful read" signal — we've passed beyond the
			// handshake.
			if !seenNonBegin {
				seenNonBegin = true
				backoff = initialBackoff
			}

			c.dispatch(ev)
		}

		// Read loop ended — either ctx cancelled (Close called), %exit
		// received, or EOF / scanner error. Wait for the watcher goroutine
		// before closing and reaping so pipe fds are never closed concurrently
		// with cmd.Wait().
		close(stopWatcher)
		<-watcherDone
		_ = ptmx.Close()
		reapProcessBounded(cmd, c.socket, teardownWaitTimeout, waitProcessFn)

		if c.ctx.Err() != nil {
			return
		}

		// Disconnect path — emit OnConnectionLost once. The next
		// reconnect waits the current backoff value (initial 250ms on
		// first disconnect, or whatever the last successful reset left
		// it). Only dial *failures* double the backoff (handled at the
		// top of the loop).
		c.sink.OnConnectionLost()
		cmd = nil
		ptmx = nil
	}
}

// dispatch routes a typed event to the sink and bumps generation.
func (c *Client) dispatch(ev Event) {
	switch v := ev.(type) {
	case SessionWindowChangedEvent:
		c.sink.OnSessionWindowChanged(v.SessionID, v.WindowID)
	case WindowAddEvent:
		c.sink.OnWindowAdd(v.WindowID)
	case WindowCloseEvent:
		c.sink.OnWindowClose(v.WindowID)
	case WindowRenamedEvent:
		c.sink.OnWindowRenamed(v.WindowID, v.Name)
	case SessionsChangedEvent, SessionRenamedEvent:
		c.sink.OnSessionsChanged()
	case UnlinkedWindowEvent:
		// A window changed in a session this client is not attached to. No
		// sink callback — active-window state is session-scoped and tracked
		// from the linked %session-window-changed for the attached session.
		// We only need to bump the generation so the SSE hub rebuilds its
		// snapshot, surfacing the external change without waiting for the 12s
		// safety poll. The bumpGeneration below (shared with all handled
		// events) does exactly that.
	case LayoutChangeEvent:
		c.sink.OnLayoutChange(v.WindowID)
	case OptionChangedEvent:
		c.sink.OnOptionChanged(v.Scope, v.Target, v.Name)
		if !strings.HasPrefix(v.Name, "@rk_") {
			return
		}
	case UnknownEvent, MalformedEvent:
		// No sink callback for unknowns — already logged by parser.
		return
	default:
		return
	}
	c.bumpGeneration()
}

// doubleBackoff advances the reconnect backoff per the spec sequence:
// 250ms → 500ms → 1s → 2s → 5s → 5s … (note the 2s → 5s step is not pure
// doubling; the cap absorbs anything that would land above 5s).
func doubleBackoff(d time.Duration) time.Duration {
	next := d * 2
	if next >= maxBackoff || next >= 4*time.Second {
		return maxBackoff
	}
	if next < initialBackoff {
		return initialBackoff
	}
	return next
}

// errBridgeWriteForbidden is returned by the write-guarded bridge PTY. The
// bridge is a pure listener: every command rk issues against a tmux server
// goes through one-shot subprocesses (the internal/tmux runners), never this
// handle. The guard exists because the client attaches WRITABLE at the tmux
// layer — tmux ≥3.7 rejects send-keys whenever target-client resolution lands
// on a read-only client, and resolution is recency-only across the whole
// server, so a read-only bridge would break typed delivery for every
// same-user caller. Writability is therefore required at the tmux layer and
// revoked here instead.
var errBridgeWriteForbidden = errors.New("tmuxctl: bridge PTY is a pure listener — commands go through one-shot tmux subprocesses, never this handle")

// writeGuardedPTY revokes Write on the bridge PTY (see errBridgeWriteForbidden
// for the invariant); Read and Close delegate untouched so the read loop and
// the reconnect FSM's teardown are unaffected.
type writeGuardedPTY struct {
	rwc io.ReadWriteCloser
}

func (g writeGuardedPTY) Read(p []byte) (int, error)  { return g.rwc.Read(p) }
func (g writeGuardedPTY) Close() error                { return g.rwc.Close() }
func (g writeGuardedPTY) Write(p []byte) (int, error) { return 0, errBridgeWriteForbidden }

// pipeReadWriteCloser adapts a plain-pipe control-mode child's stdout (read)
// and stdin (closed on teardown, write-guarded) to io.ReadWriteCloser without
// allocating a PTY.
type pipeReadWriteCloser struct {
	stdoutR   io.ReadCloser
	stdinW    io.WriteCloser
	closeOnce sync.Once
}

func newPipeReadWriteCloser(stdoutR io.ReadCloser, stdinW io.WriteCloser) *pipeReadWriteCloser {
	return &pipeReadWriteCloser{stdoutR: stdoutR, stdinW: stdinW}
}

func (p *pipeReadWriteCloser) Read(b []byte) (int, error) { return p.stdoutR.Read(b) }
func (p *pipeReadWriteCloser) Write([]byte) (int, error)  { return 0, errBridgeWriteForbidden }
func (p *pipeReadWriteCloser) Close() error {
	var firstErr error
	p.closeOnce.Do(func() {
		if p.stdinW != nil {
			if err := p.stdinW.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if p.stdoutR != nil {
			if err := p.stdoutR.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	})
	return firstErr
}

// Feature-probe seams behind productionDial so tests can exercise custom vs
// stock dial paths deterministically without requiring sahil87/tmux on PATH.
var (
	probeServerFeaturesFn = tmux.ServerFeatures
	probeBinaryFeaturesFn = tmux.ProbeFeatures
)

// controlClientFlags builds the `-f` client flag list matching the running
// server's advertised hexokit capabilities.
func controlClientFlags(feats tmux.Features) string {
	flags := []string{"ignore-size"}
	if feats.NoTarget {
		flags = append(flags, "no-target")
	}
	if feats.OptionNotify {
		flags = append(flags, "option-notify")
	}
	return strings.Join(flags, ",")
}

// buildControlAttachArgs constructs the tmux control-mode attach argv.
// When noPTY is true, uses `-C` (plain stdin/stdout pipes); otherwise `-CC`
// (PTY). When target is empty (anchor-free zero-session no-target attach),
// omits `-t`.
func buildControlAttachArgs(socket, target, flags string, noPTY bool) []string {
	args := []string{}
	if socket != "default" && socket != "" {
		args = append(args, "-L", socket)
	}
	modeFlag := "-CC"
	if noPTY {
		modeFlag = "-C"
	}
	args = append(args, modeFlag, "attach-session")
	if target != "" {
		args = append(args, "-t", "="+target)
	}
	args = append(args, "-f", flags)
	return args
}

// productionDial is the dialFn used by Open in production.
//
// When the target server and client binary advertise sahil87/tmux custom
// capabilities (`option-notify`, `no-target`, `no-pty`), it attaches with
// `-f ignore-size[,no-target][,option-notify]`, skips creating `_rk-ctl`
// anchor sessions (attaching without `-t` on zero-session servers while still
// refusing dead sockets via errServerDead), and dials `-C` over plain
// stdin/stdout pipes without PTY allocation.
//
// On stock tmux (all custom features false), it preserves the existing
// `_rk-ctl` bootstrap anchor + `-CC attach-session -t =<bootstrap> -f ignore-size`
// via creack/pty path unchanged.
func productionDial(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
	// Backstop FIRST, on every dial AND every reconnect (this dialFn is the
	// reconnect FSM's dial too). Setting `exit-empty off` BEFORE attach closes
	// the reapable zero-session sliver on stock tmux and keeps anchor-free
	// empty servers alive on sahil87/tmux. Non-fatal on error.
	if err := tmux.SetExitEmptyOff(ctx, socket); err != nil {
		slog.Debug("tmuxctl: set exit-empty off failed (non-fatal)", "socket", socket, "err", err)
	}

	// Origin stamp, on the same every-dial/every-reconnect contract as the
	// backstop above: stamps @rk_srv_origin with the injected deployment origin so
	// pane-side `rk url`/`rk notify` resolve the covering deployment. Skipped
	// when no origin was injected or the socket fails the deployment's
	// allowlist; non-fatal on write error.
	stampServerOrigin(ctx, socket)

	serverFeats := probeServerFeaturesFn(ctx, socket)
	binFeats := probeBinaryFeaturesFn(ctx)
	flags := controlClientFlags(serverFeats)
	anchorFree := serverFeats.NoTarget
	useNoPTY := serverFeats.NoPTY && binFeats.NoPTY

	var target string
	if anchorFree {
		alive, first, err := probeAndFirstSession(ctx, socket)
		if err != nil {
			return nil, nil, fmt.Errorf("probe server: %w", err)
		}
		if !alive {
			return nil, nil, errServerDead
		}
		target = first
	} else {
		bootstrap, err := resolveBootstrap(ctx, socket)
		if err != nil {
			return nil, nil, fmt.Errorf("resolve bootstrap: %w", err)
		}
		target = bootstrap
	}

	args := buildControlAttachArgs(socket, target, flags, useNoPTY)
	cmd := exec.CommandContext(ctx, tmux.Binary(), args...)
	if useNoPTY {
		cmd.Env = tmux.ScrubClientEnv()
		cmd.Stderr = io.Discard
		stdinW, err := cmd.StdinPipe()
		if err != nil {
			return nil, nil, fmt.Errorf("stdin pipe: %w", err)
		}
		stdoutR, err := cmd.StdoutPipe()
		if err != nil {
			_ = stdinW.Close()
			return nil, nil, fmt.Errorf("stdout pipe: %w", err)
		}
		if err := cmd.Start(); err != nil {
			_ = stdinW.Close()
			_ = stdoutR.Close()
			return nil, nil, fmt.Errorf("start no-pty control client: %w", err)
		}
		return cmd, newPipeReadWriteCloser(stdoutR, stdinW), nil
	}

	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, nil, fmt.Errorf("pty.Start: %w", err)
	}
	return cmd, writeGuardedPTY{rwc: ptmx}, nil
}

// errServerDead is the sentinel resolveBootstrap returns when the liveness
// probe finds no tmux server listening on the socket. productionDial wraps and
// propagates it so the reconnect FSM backs off harmlessly instead of letting
// createAnchor's `new-session` resurrect a killed server.
// Change: 260602-poka-guard-anchor-no-resurrect.
var errServerDead = errors.New("tmuxctl: tmux server is not running on socket (declining to start it)")

// resolveBootstrap ensures the `_rk-ctl` anchor floor exists on an ALREADY-RUNNING
// server and returns the session to attach control mode to. It NEVER starts a
// server: a genuinely dead socket is declined (errServerDead) so a killed server
// stays dead.
//
// Probe-first ordering (change 260602-poka-guard-anchor-no-resurrect): a single
// side-effect-free `tmux -L <socket> list-sessions` runs FIRST and serves double
// duty — it both distinguishes a dead server (exit 1, "no server running" /
// "failed to connect" / "No such file or directory") from a live one (exit 0,
// including the alive-but-zero-real-session floor case), AND yields the first
// real session for the attach target.
// Folding the probe into the existing listing keeps net tmux round-trips flat at
// 3 (SetExitEmptyOff, this list-sessions probe+first-session, createAnchor).
// createAnchor — whose `new-session` would otherwise
// implicitly start a dead server — is reached ONLY after the probe confirms the
// server is already up, so it can never resurrect.
//
// Two concerns remain deliberately decoupled (change
// 260602-a1wo-prevent-exit-empty-server-death):
//
//   - Session FLOOR (ALWAYS, when alive): the `_rk-ctl` anchor is created
//     unconditionally on a live server, regardless of how many real sessions
//     already exist. This is the run-kit-owned session that holds the server's
//     session count above zero so it never collapses to zero and gets reaped by
//     tmux. The prior implementation created the anchor ONLY when the server was
//     empty at first connect, so a server that had real sessions at attach time
//     got NO floor — when its last real session later closed, only relay
//     ephemerals remained, the next relay disconnect drained it to zero, and
//     tmux's default `exit-empty on` reaped the whole server (Constitution VI
//     violation, recurred ≥3x).
//   - Attach TARGET (conditional): we still prefer to attach the control client
//     to the first existing real session when one is present, else the anchor.
//     `%session-window-changed` is global on tmux 3.6a, so attaching to the
//     anchor would NOT regress active-window derivation — preferring the real
//     session is purely a minimal-diff choice with zero event-scope risk.
//
// Anchor creation is idempotent: a concurrent `rk serve` may have created it
// first, which surfaces as a "duplicate session" error that
// isDuplicateSessionError treats as benign (multi-process race; no cross-process
// state per Constitution II).
func resolveBootstrap(ctx context.Context, socket string) (string, error) {
	// Probe FIRST. A dead server is declined before createAnchor runs, so the
	// anchor's `new-session` can never resurrect a killed server. A live server
	// (including the alive-but-zero-real-session floor case) passes the probe and
	// yields the first real session in the same listing.
	alive, first, err := probeAndFirstSession(ctx, socket)
	if err != nil {
		return "", err
	}
	if !alive {
		return "", errServerDead
	}

	// Server is alive — ensure the anchor floor exists. Errors are tolerated only
	// if they look like "session already exists" (concurrent rk created it first).
	if err := createAnchor(ctx, socket); err != nil && !isDuplicateSessionError(err) {
		return "", fmt.Errorf("create anchor: %w", err)
	}

	// Attach target: prefer an existing real session; else the anchor.
	if first != "" {
		return first, nil
	}
	return tmux.ControlAnchorSessionName, nil
}

// probeAndFirstSession runs a single side-effect-free `tmux -L <socket>
// list-sessions` that serves as BOTH the server-liveness probe and the
// first-real-session selector. It mirrors the `internal/tmux.probeServerAlive`
// pattern (tmux.go:1359) locally rather than calling cross-package: tmuxctl is
// the sanctioned self-contained bypass of the internal/tmux/ boundary (see
// doc.go) and the listing already lived here, so folding the dead-vs-empty
// distinction in keeps the package self-contained and the round-trip count flat.
// Change: 260602-poka-guard-anchor-no-resurrect.
//
// Returns:
//   - alive=false when the server is genuinely dead (exit 1 with "no server
//     running" / "failed to connect"); in that case resolveBootstrap declines.
//   - alive=true on exit 0 — INCLUDING empty output (a live server with zero
//     real sessions, the Constitution VI exit-empty floor case): the anchor is
//     still created and `_rk-ctl` is returned as the attach target.
//   - first = the first real (user-facing) session name, or "" when none.
//
// The `_rk-ctl` anchor is skipped when picking `first`: it may already be present
// in the listing and — because `_rk-ctl` sorts ahead of a lowercase real session
// name like `runkit` — would otherwise be picked, regressing the "prefer a real
// session" contract (R2). (The relay ephemerals `rk-relay-*` are NOT skipped:
// they are valid attach targets — they share their real session's window
// membership.) Any non-dead error (timeout, unexpected failure) is returned so
// the caller surfaces it rather than silently treating the server as dead.
func probeAndFirstSession(ctx context.Context, socket string) (alive bool, first string, err error) {
	args := []string{}
	if socket != "default" && socket != "" {
		args = append(args, "-L", socket)
	}
	args = append(args, "list-sessions", "-F", "#{session_name}")
	cctx, cancel := context.WithTimeout(ctx, serverProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, tmux.Binary(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()
	if runErr != nil {
		// A dead server is a clean, expected outcome — not an error to surface.
		if isServerDeadError(runErr, stderr.String()) {
			return false, "", nil
		}
		// Anything else (timeout, PTY/exec failure) propagates so the caller can
		// decide; we do NOT misclassify it as a dead server.
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return false, "", fmt.Errorf("%w: %s", runErr, msg)
		}
		return false, "", runErr
	}
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" || line == tmux.ControlAnchorSessionName {
			continue
		}
		return true, line, nil
	}
	// Exit 0 with no real sessions: alive (anchor-only / zero-session floor).
	return true, "", nil
}

// isServerDeadError reports whether a failed `tmux list-sessions` means the
// server is genuinely dead (vs. some other failure). It matches the same
// "no server running" / "failed to connect" stderr that internal/tmux and
// internal/tmux/board.go (isAbsentOption) already key off, checking both the
// captured stderr and the error string so it works regardless of which carries
// the text. Change: 260602-poka-guard-anchor-no-resurrect.
func isServerDeadError(err error, stderr string) bool {
	if err == nil {
		return false
	}
	if matchesServerDeadText(stderr) || matchesServerDeadText(err.Error()) {
		return true
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return matchesServerDeadText(string(ee.Stderr))
	}
	return false
}

// matchesServerDeadText reports whether a tmux stderr/error fragment names one
// of the genuinely-dead-server states (server killed, never existed, or
// unreachable). It delegates to tmux.IsServerGone so the dead-server sentinel
// set is defined in exactly one place (Constitution III) — see
// internal/tmux/tmux.go. The caller holds a string here, so it is wrapped in an
// error for the shared helper.
func matchesServerDeadText(s string) bool {
	if s == "" {
		return false
	}
	return tmux.IsServerGone(errors.New(s))
}

func createAnchor(ctx context.Context, socket string) error {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd, stderr := anchorCommand(cctx, socket)
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

// anchorCommand builds the `new-session` exec that creates the `_rk-ctl`
// anchor. Although resolveBootstrap's probe-first ordering means createAnchor
// only ever JOINS an already-running server in practice (change 260602-poka),
// `new-session` remains birth-CAPABLE — so the command carries the same
// server-birth hygiene as tmux.CreateSession, closing both asymmetries with
// that path (change 260720-ji0k):
//
//   - cmd.Dir is pinned to tmux.ServerBirthDir() (home, fallback "/") so a
//     server this call ever births never inherits rk's own — possibly
//     later-deleted — CWD (a tmux server keeps its first client's CWD for
//     life; a dead server CWD silently breaks `-c` on tmux 3.7).
//   - cmd.Env is routed through tmux.CleanEnvForServer() so a born server
//     carries the operator's from-home environment (direnv reversed, RK_*/
//     DIRENV_* stripped) instead of rk's polluted one.
//
// The returned stderr buffer is wired as cmd.Stderr and MUST be folded into
// the returned error by the caller: cmd.Run() (unlike cmd.Output()) does NOT
// populate ExitError.Stderr, so without this the "duplicate session: _rk-ctl"
// text tmux prints on the concurrent-rk race would be invisible to
// isDuplicateSessionError, and the always-create path (resolveBootstrap) would
// treat the benign race as a hard failure. Change:
// 260602-a1wo-prevent-exit-empty-server-death.
func anchorCommand(ctx context.Context, socket string) (*exec.Cmd, *bytes.Buffer) {
	args := []string{}
	if socket != "default" && socket != "" {
		args = append(args, "-L", socket)
	}
	args = append(args, "new-session", "-d", "-s", tmux.ControlAnchorSessionName)
	env := tmux.CleanEnvForServer()
	cmd := exec.CommandContext(ctx, tmux.ResolveBinary(env), args...)
	cmd.Dir = tmux.ServerBirthDir()
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	return cmd, &stderr
}

// isDuplicateSessionError detects tmux's "duplicate session" error so the
// concurrent-rk-creates-anchor-first race is treated as benign.
//
// It matches the duplicate text from EITHER source, because the two callers
// surface the stderr differently: createAnchor uses cmd.Run() (which does NOT
// populate exec.ExitError.Stderr) but folds the captured stderr into the wrapped
// error's message string, while a raw *exec.ExitError from cmd.Output() carries
// the text in ee.Stderr instead. Checking the wrapped message first (and
// ee.Stderr as a fallback) covers both without depending on which path produced
// the error. Change: 260602-a1wo-prevent-exit-empty-server-death.
func isDuplicateSessionError(err error) bool {
	if err == nil {
		return false
	}
	if matchesDuplicateText(err.Error()) {
		return true
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return matchesDuplicateText(string(ee.Stderr))
	}
	return false
}

func matchesDuplicateText(s string) bool {
	// tmux 3.x emits "duplicate session: <name>" — match the prefix
	// without locking into exact phrasing.
	if s == "" {
		return false
	}
	return strings.Contains(s, "duplicate session") || strings.Contains(s, "already exists")
}
