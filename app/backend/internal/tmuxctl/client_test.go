package tmuxctl

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/testutil"
	"hexokit/internal/tmux"
)

// recordingSink captures sink callbacks for assertions.
type recordingSink struct {
	mu                sync.Mutex
	lost              int
	established       int
	swcEvents         []SessionWindowChangedEvent
	winAdd            []WindowAddEvent
	winClose          []WindowCloseEvent
	winRenamed        []WindowRenamedEvent
	sessionsChanged   int
	layout            []LayoutChangeEvent
	optionChanged     []OptionChangedEvent
}

func (r *recordingSink) OnSessionWindowChanged(sid, wid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.swcEvents = append(r.swcEvents, SessionWindowChangedEvent{SessionID: sid, WindowID: wid})
}
func (r *recordingSink) OnWindowAdd(wid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.winAdd = append(r.winAdd, WindowAddEvent{WindowID: wid})
}
func (r *recordingSink) OnWindowClose(wid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.winClose = append(r.winClose, WindowCloseEvent{WindowID: wid})
}
func (r *recordingSink) OnWindowRenamed(wid, n string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.winRenamed = append(r.winRenamed, WindowRenamedEvent{WindowID: wid, Name: n})
}
func (r *recordingSink) OnSessionsChanged() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessionsChanged++
}
func (r *recordingSink) OnLayoutChange(wid string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.layout = append(r.layout, LayoutChangeEvent{WindowID: wid})
}
func (r *recordingSink) OnOptionChanged(scope, target, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.optionChanged = append(r.optionChanged, OptionChangedEvent{Scope: scope, Target: target, Name: name})
}
func (r *recordingSink) OnConnectionLost() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lost++
}
func (r *recordingSink) OnConnectionEstablished() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.established++
}

// pipeReader implements io.ReadWriteCloser. The reader half is fed by test
// code; the writer half is a no-op. Closing causes the read to return io.EOF.
type pipeReader struct {
	r io.ReadCloser
	closedOnce sync.Once
}

func (p *pipeReader) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeReader) Write(b []byte) (int, error) { return len(b), nil }
func (p *pipeReader) Close() error {
	p.closedOnce.Do(func() { _ = p.r.Close() })
	return nil
}

func newPipeReaderFromBytes(b []byte) *pipeReader {
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(b)
		// Don't close — the read remains blocked until the test signals
		// EOF by closing the pipeReader (which closes pr).
	}()
	return &pipeReader{r: pr}
}

func newPipeReaderEOF(b []byte) *pipeReader {
	// Write the bytes and immediately close — read will deliver bytes then
	// EOF.
	buf := bytes.NewReader(b)
	rc := io.NopCloser(buf)
	return &pipeReader{r: rc}
}

// fakeSleep returns a sleepFn whose channel only fires when the test calls
// trigger. Allows tests to advance the reconnect FSM deterministically.
type fakeSleep struct {
	mu        sync.Mutex
	pending   []chan struct{}
	durations []time.Duration
}

func (f *fakeSleep) sleep(ctx context.Context, d time.Duration) <-chan struct{} {
	ch := make(chan struct{})
	f.mu.Lock()
	f.pending = append(f.pending, ch)
	f.durations = append(f.durations, d)
	f.mu.Unlock()
	go func() {
		<-ctx.Done()
		// On cancel, close the channel to unblock the sleep too.
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, p := range f.pending {
			select {
			case <-p:
			default:
				close(p)
			}
		}
		f.pending = nil
	}()
	return ch
}

// triggerNext fires the next-pending sleep, returning its duration.
// Deliberately bespoke (not testutil.WaitUntil): it returns a value from
// inside the loop and keeps a tight 2ms poll for a fixture invoked repeatedly.
func (f *fakeSleep) triggerNext(t *testing.T, timeout time.Duration) time.Duration {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		f.mu.Lock()
		if len(f.pending) > 0 {
			ch := f.pending[0]
			d := f.durations[0]
			f.pending = f.pending[1:]
			f.durations = f.durations[1:]
			f.mu.Unlock()
			close(ch)
			return d
		}
		f.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no pending sleep within %v", timeout)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestClient_DispatchAndGenerationBump verifies that a notification is parsed,
// dispatched, generation is bumped, and Wait() unblocks.
func TestClient_DispatchAndGenerationBump(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}

	// Stream: %begin then a session-window-changed notification.
	stream := []byte("%begin 1 1 0\n%session-window-changed $1 @42\n")
	rwc := newPipeReaderFromBytes(stream)
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		// Return a benign cmd that never actually runs (Process=nil).
		return &exec.Cmd{}, rwc, nil
	}
	c, err := openWith(context.Background(), "test", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}

	// Wait for generation > 0.
	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return c.Generation() != 0 },
		"generation never advanced")
	if c.Generation() != 1 {
		t.Fatalf("expected generation=1, got %d", c.Generation())
	}

	sink.mu.Lock()
	if len(sink.swcEvents) != 1 || sink.swcEvents[0].SessionID != "$1" || sink.swcEvents[0].WindowID != "@42" {
		sink.mu.Unlock()
		t.Fatalf("unexpected sink events: %+v", sink.swcEvents)
	}
	if sink.established != 1 {
		sink.mu.Unlock()
		t.Fatalf("expected 1 established, got %d", sink.established)
	}
	sink.mu.Unlock()

	// Wait(0) — already advanced, returns closed channel immediately.
	select {
	case <-c.Wait(0):
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Wait(0) did not return after advance")
	}

	_ = c.Close()
}

func TestClient_SessionRenameBumpsGenerationAndRefreshesGroups(t *testing.T) {
	sink := &recordingSink{}
	rwc := newPipeReaderFromBytes([]byte("%begin 1 1 0\n%session-renamed $1 beta\n"))
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		return &exec.Cmd{}, rwc, nil
	}
	c, err := openWith(context.Background(), "test", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return c.Generation() != 0 },
		"generation never advanced on %%session-renamed")
	if got := c.Generation(); got != 1 {
		t.Errorf("generation = %d, want 1", got)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if sink.sessionsChanged != 1 {
		t.Errorf("sessionsChanged = %d, want 1", sink.sessionsChanged)
	}
}

// TestClient_UnlinkedWindowBumpsGeneration verifies the SSE-sync fix: a
// %unlinked-window-* notification (a window change in a session this client is
// not attached to) advances the generation counter so the SSE hub rebuilds its
// snapshot — without invoking any session-scoped sink callback. Before this,
// unlinked events were dropped, so an external window change in a non-attached
// session only surfaced on the 12s safety poll.
func TestClient_UnlinkedWindowBumpsGeneration(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}

	// %begin handshake, then an unlinked-window-add for a non-attached session.
	stream := []byte("%begin 1 1 0\n%unlinked-window-add @77\n")
	rwc := newPipeReaderFromBytes(stream)
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		return &exec.Cmd{}, rwc, nil
	}
	c, err := openWith(context.Background(), "test", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	// Generation must reach 1 (the unlinked event bumped it).
	testutil.MustWaitUntil(t, 2*time.Second, func() bool { return c.Generation() != 0 },
		"generation never advanced on %%unlinked-window-add")
	if c.Generation() != 1 {
		t.Fatalf("expected generation=1 after one unlinked event, got %d", c.Generation())
	}

	// No session-scoped sink callback should fire for an unlinked (cross-session)
	// event — active-window state is tracked only from the linked variants.
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.swcEvents) != 0 {
		t.Errorf("expected no session-window-changed sink events, got %+v", sink.swcEvents)
	}
}

// TestClient_WaitBlocksUntilEvent ensures Wait(after) returns a not-yet-closed
// channel when generation == after, and closes when an event arrives.
func TestClient_WaitBlocksUntilEvent(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}

	pr, pw := io.Pipe()
	rwc := &pipeReader{r: pr}

	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		return &exec.Cmd{}, rwc, nil
	}
	c, err := openWith(context.Background(), "test", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	// Begin-handshake first.
	_, _ = pw.Write([]byte("%begin 1 1 0\n"))

	// Snapshot the current (post-handshake) generation, then wait for >.
	prev := c.Generation()
	waitCh := c.Wait(prev)

	// Channel should not be closed yet.
	select {
	case <-waitCh:
		t.Fatal("Wait returned before any event")
	case <-time.After(50 * time.Millisecond):
	}

	// Send a session-window-changed → should close waitCh.
	_, _ = pw.Write([]byte("%session-window-changed $1 @1\n"))
	select {
	case <-waitCh:
	case <-time.After(2 * time.Second):
		t.Fatal("Wait did not close after event")
	}
}

// TestClient_BackoffSequence drives the FSM through dial failures, asserting
// the 250ms / 500ms / 1s / 2s / 5s / 5s sequence.
func TestClient_BackoffSequence(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}
	fs := &fakeSleep{}

	dialAttempts := atomic.Int32{}
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		dialAttempts.Add(1)
		// First call (initial Open) must succeed; subsequent calls fail.
		if dialAttempts.Load() == 1 {
			// Return a reader that immediately EOFs to trigger the
			// reconnect path.
			return &exec.Cmd{}, newPipeReaderEOF(nil), nil
		}
		return nil, nil, errors.New("dial failed")
	}

	c, err := openWith(context.Background(), "test", sink, dial, fs.sleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	// After the initial read EOFs, the readLoop calls sleep before dialing.
	// Expected sequence (cap at 5s): 250ms, 500ms, 1s, 2s, 5s, 5s ...
	want := []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 5 * time.Second, 5 * time.Second}
	for i, w := range want {
		got := fs.triggerNext(t, 2*time.Second)
		if got != w {
			t.Errorf("backoff step %d: want %v, got %v", i, w, got)
		}
	}
}

// TestClient_CloseCancelsReconnect ensures Close() interrupts an in-flight
// backoff sleep and terminates the read loop.
func TestClient_CloseCancelsReconnect(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}
	fs := &fakeSleep{}

	dialN := atomic.Int32{}
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		dialN.Add(1)
		if dialN.Load() == 1 {
			return &exec.Cmd{}, newPipeReaderEOF(nil), nil
		}
		// Block forever — Close should cancel before this is called again.
		return nil, nil, errors.New("should not be called after Close")
	}

	c, err := openWith(context.Background(), "test", sink, dial, fs.sleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}

	// Give the readLoop time to hit the first sleep.
	time.Sleep(20 * time.Millisecond)

	closeDone := make(chan struct{})
	go func() {
		_ = c.Close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return")
	}
}

// TestClient_OpenErrorPropagates verifies that an initial dial failure is
// returned synchronously from Open.
func TestClient_OpenErrorPropagates(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		return nil, nil, errors.New("PTY allocation failed")
	}
	_, err := openWith(context.Background(), "test", sink, dial, realSleep)
	if err == nil {
		t.Fatal("expected error from Open on initial dial failure")
	}
}

// TestClient_BackoffResetsOnFirstNonBeginEvent verifies that the reset-on-read
// invariant: after backoff has grown to 5s, a successful reconnect that yields
// a notification SHALL reset backoff to 250ms.
func TestClient_BackoffResetsOnFirstNonBeginEvent(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}
	fs := &fakeSleep{}

	dialN := atomic.Int32{}
	// We'll deliver two streams: first a successful read that immediately
	// EOFs (no notifications, so backoff grows on next reconnect), then
	// a stream with a real notification followed by EOF, then a successful
	// reconnect — should reset backoff.
	streams := [][]byte{
		// initial: %begin then EOF
		[]byte("%begin 1 1 0\n"),
		// stream #2: %begin + notification then EOF — backoff resets
		[]byte("%begin 1 1 0\n%sessions-changed\n"),
		// stream #3: %begin then EOF — next backoff after this should
		// be the initial value since the previous reconnect saw a
		// notification.
		[]byte("%begin 1 1 0\n"),
	}
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		idx := int(dialN.Add(1)) - 1
		if idx >= len(streams) {
			return nil, nil, errors.New("dial exhausted")
		}
		return &exec.Cmd{}, newPipeReaderEOF(streams[idx]), nil
	}

	c, err := openWith(context.Background(), "test", sink, dial, fs.sleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	// After EOF on stream 0 → sleep 250ms (initial backoff).
	if got := fs.triggerNext(t, 2*time.Second); got != 250*time.Millisecond {
		t.Fatalf("after stream 0, want 250ms, got %v", got)
	}
	// Stream 1 delivers a notification — backoff resets. EOF → sleep 250ms.
	if got := fs.triggerNext(t, 2*time.Second); got != 250*time.Millisecond {
		t.Fatalf("after stream 1 (reset), want 250ms, got %v", got)
	}
}

// TestClient_DispatchOrderPreserved ensures multi-line streams dispatch in
// arrival order.
func TestClient_DispatchOrderPreserved(t *testing.T) {
	resetLoggedUnknowns()
	sink := &recordingSink{}
	stream := []byte("%begin 1 1 0\n%window-add @1\n%window-add @2\n%window-add @3\n")
	rwc := newPipeReaderFromBytes(stream)
	dial := func(ctx context.Context, socket string) (*exec.Cmd, io.ReadWriteCloser, error) {
		return &exec.Cmd{}, rwc, nil
	}
	c, err := openWith(context.Background(), "test", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	if !testutil.WaitUntil(t, 2*time.Second, func() bool { return c.Generation() >= 3 }) {
		t.Fatalf("only saw generation=%d", c.Generation())
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.winAdd) != 3 {
		t.Fatalf("expected 3 winAdd, got %d", len(sink.winAdd))
	}
	if sink.winAdd[0].WindowID != "@1" || sink.winAdd[1].WindowID != "@2" || sink.winAdd[2].WindowID != "@3" {
		t.Fatalf("order not preserved: %+v", sink.winAdd)
	}
}

// TestAnchorCommand pins the server-birth hygiene of createAnchor's
// new-session (change 260720-ji0k): the built exec must carry cmd.Dir =
// tmux.ServerBirthDir() and a tmux.CleanEnvForServer()-sanitized environment
// (no RK_*/DIRENV_* vars), while preserving the load-bearing stderr capture
// (isDuplicateSessionError reads the folded stderr text — 260602-a1wo) and the
// exact argv shape.
func TestAnchorCommand(t *testing.T) {
	// Sentinels that MUST be stripped by the sanitized environment.
	t.Setenv("RK_TEST_SENTINEL", "leak")
	t.Setenv("DIRENV_TEST_SENTINEL", "leak")

	cmd, stderr := anchorCommand(context.Background(), "sock1")

	if want := tmux.ServerBirthDir(); cmd.Dir != want {
		t.Errorf("cmd.Dir = %q, want %q (server-birth CWD pin)", cmd.Dir, want)
	}
	if cmd.Env == nil {
		t.Fatal("cmd.Env = nil, want sanitized environment (tmux.CleanEnvForServer)")
	}
	for _, e := range cmd.Env {
		if strings.HasPrefix(e, "RK_") || strings.HasPrefix(e, "DIRENV_") {
			t.Errorf("sanitized env leaked %q", e)
		}
	}
	if cmd.Stderr != stderr {
		t.Error("returned stderr buffer is not wired as cmd.Stderr (isDuplicateSessionError depends on it)")
	}
	wantArgs := []string{tmux.ResolveBinary(cmd.Env), "-L", "sock1", "new-session", "-d", "-s", tmux.ControlAnchorSessionName}
	if !slices.Equal(cmd.Args, wantArgs) {
		t.Errorf("cmd.Args = %v, want %v", cmd.Args, wantArgs)
	}

	// The default socket omits -L (same branch createAnchor always had).
	cmdDefault, _ := anchorCommand(context.Background(), "default")
	wantDefault := []string{tmux.ResolveBinary(cmdDefault.Env), "new-session", "-d", "-s", tmux.ControlAnchorSessionName}
	if !slices.Equal(cmdDefault.Args, wantDefault) {
		t.Errorf("default-socket cmd.Args = %v, want %v", cmdDefault.Args, wantDefault)
	}
}

// TestStampServerOrigin_gate covers the productionDial origin-stamp gate
// pty-free: no write when no origin was injected, no write on a non-admitted
// socket (RK_SERVER_ALLOWLIST), write with the injected origin on an admitted
// socket, and non-fatal behavior when the write fails.
func TestStampServerOrigin_gate(t *testing.T) {
	type write struct {
		socket, origin string
	}
	var writes []write
	origFn := setServerOriginFn
	var failWith error
	setServerOriginFn = func(_ context.Context, socket, origin string) error {
		writes = append(writes, write{socket, origin})
		return failWith
	}
	t.Cleanup(func() { setServerOriginFn = origFn; stampOrigin = "" })

	ctx := context.Background()

	// (a) No origin injected (tmuxctl used outside `rk serve`): zero writes.
	stampOrigin = ""
	stampServerOrigin(ctx, "default")
	if len(writes) != 0 {
		t.Fatalf("no injected origin: writes = %v, want none", writes)
	}

	// (b) Non-admitted socket: the e2e deployment must never stamp a host
	// server it happens to dial.
	stampOrigin = "http://127.0.0.1:3020"
	t.Setenv(tmux.ServerAllowlistEnv, "rk-test-e2e")
	stampServerOrigin(ctx, "default")
	if len(writes) != 0 {
		t.Fatalf("non-admitted socket: writes = %v, want none", writes)
	}

	// Admitted socket on the same deployment: stamped with the origin.
	stampServerOrigin(ctx, "rk-test-e2e")
	if len(writes) != 1 || writes[0] != (write{"rk-test-e2e", "http://127.0.0.1:3020"}) {
		t.Fatalf("admitted socket: writes = %v, want one {rk-test-e2e, http://127.0.0.1:3020}", writes)
	}

	// (c) Admitted-everything deployment (allowlist unset).
	os.Unsetenv(tmux.ServerAllowlistEnv)
	writes = nil
	stampOrigin = "http://127.0.0.1:3001"
	stampServerOrigin(ctx, "default")
	if len(writes) != 1 || writes[0] != (write{"default", "http://127.0.0.1:3001"}) {
		t.Fatalf("unset allowlist: writes = %v, want one {default, http://127.0.0.1:3001}", writes)
	}

	// A failing write is swallowed (the dial proceeds) — the helper returns
	// nothing and must not panic.
	failWith = errors.New("server momentarily unreachable")
	writes = nil
	stampServerOrigin(ctx, "default")
	if len(writes) != 1 {
		t.Fatalf("failing write: writes = %v, want the attempt recorded", writes)
	}
}

// guardRecordingRWC records which methods the write guard delegates to.
type guardRecordingRWC struct {
	readCalled  bool
	writeCalled bool
	closeCalled bool
}

func (r *guardRecordingRWC) Read(p []byte) (int, error)  { r.readCalled = true; return 0, io.EOF }
func (r *guardRecordingRWC) Write(p []byte) (int, error) { r.writeCalled = true; return len(p), nil }
func (r *guardRecordingRWC) Close() error                { r.closeCalled = true; return nil }

func TestWriteGuardedPTY_RevokesWriteDelegatesReadClose(t *testing.T) {
	under := &guardRecordingRWC{}
	g := writeGuardedPTY{rwc: under}

	n, err := g.Write([]byte("kill-server"))
	if n != 0 || !errors.Is(err, errBridgeWriteForbidden) {
		t.Fatalf("Write = (%d, %v); want (0, errBridgeWriteForbidden)", n, err)
	}
	if under.writeCalled {
		t.Fatal("guarded Write reached the underlying handle")
	}

	if _, err := g.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("Read = %v; want the underlying handle's io.EOF", err)
	}
	if !under.readCalled {
		t.Fatal("Read did not delegate to the underlying handle")
	}

	if err := g.Close(); err != nil {
		t.Fatalf("Close = %v; want nil from the underlying handle", err)
	}
	if !under.closeCalled {
		t.Fatal("Close did not delegate to the underlying handle")
	}
}

func TestClient_OptionChangedDispatchAndGenerationGate(t *testing.T) {
	sink := &recordingSink{}
	c := &Client{sink: sink}

	// Non-@rk_ option invokes sink but does NOT bump generation.
	c.dispatch(OptionChangedEvent{Scope: "server", Target: "-", Name: "@tpm_plugins"})
	if c.Generation() != 0 {
		t.Fatalf("Generation after non-@rk_ option = %d, want 0", c.Generation())
	}

	// @rk_ option invokes sink AND bumps generation, waking Waiters.
	waitCh := c.Wait(0)
	c.dispatch(OptionChangedEvent{Scope: "pane", Target: "%5", Name: "@rk_pane_agent_state"})
	select {
	case <-waitCh:
	default:
		t.Fatal("Wait(0) did not close immediately on @rk_ option change")
	}
	if c.Generation() != 1 {
		t.Fatalf("Generation after @rk_ option = %d, want 1", c.Generation())
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.optionChanged) != 2 {
		t.Fatalf("recorded optionChanged = %+v, want 2 events", sink.optionChanged)
	}
	if sink.optionChanged[1] != (OptionChangedEvent{Scope: "pane", Target: "%5", Name: "@rk_pane_agent_state"}) {
		t.Errorf("second event = %+v, unexpected", sink.optionChanged[1])
	}
}

func TestControlClientFlagsAndAttachArgs(t *testing.T) {
	flagCases := []struct {
		name  string
		feats tmux.Features
		want  string
	}{
		{"stock", tmux.Features{}, "ignore-size"},
		{"option-notify only", tmux.Features{OptionNotify: true}, "ignore-size,option-notify"},
		{"no-target only", tmux.Features{NoTarget: true}, "ignore-size,no-target"},
		{"all custom", tmux.Features{OptionNotify: true, NoTarget: true, NoPTY: true}, "ignore-size,no-target,option-notify"},
	}
	for _, tc := range flagCases {
		if got := controlClientFlags(tc.feats); got != tc.want {
			t.Errorf("%s: controlClientFlags(%+v) = %q, want %q", tc.name, tc.feats, got, tc.want)
		}
	}

	// Stock PTY attach with explicit target.
	gotStock := buildControlAttachArgs("runkit", "main", "ignore-size", false)
	wantStock := []string{"-L", "runkit", "-CC", "attach-session", "-t", "=main", "-f", "ignore-size"}
	if !slices.Equal(gotStock, wantStock) {
		t.Errorf("stock args = %v, want %v", gotStock, wantStock)
	}

	// Custom no-pty attach with existing session.
	gotCustom := buildControlAttachArgs("runkit", "main", "ignore-size,no-target,option-notify", true)
	wantCustom := []string{"-L", "runkit", "-C", "attach-session", "-t", "=main", "-f", "ignore-size,no-target,option-notify"}
	if !slices.Equal(gotCustom, wantCustom) {
		t.Errorf("custom args = %v, want %v", gotCustom, wantCustom)
	}

	// Custom no-pty anchor-free zero-session attach (no -t).
	gotZero := buildControlAttachArgs("default", "", "ignore-size,no-target,option-notify", true)
	wantZero := []string{"-C", "attach-session", "-f", "ignore-size,no-target,option-notify"}
	if !slices.Equal(gotZero, wantZero) {
		t.Errorf("zero-session args = %v, want %v", gotZero, wantZero)
	}
}

func TestPipeReadWriteCloser_GuardAndIdempotentClose(t *testing.T) {
	stdoutR, stdoutW := io.Pipe()
	stdinR, stdinW := io.Pipe()
	defer stdinR.Close()

	go func() {
		_, _ = stdoutW.Write([]byte("%begin 1 1 0\n"))
		_ = stdoutW.Close()
	}()

	p := newPipeReadWriteCloser(stdoutR, stdinW)

	if n, err := p.Write([]byte("kill-server\n")); n != 0 || !errors.Is(err, errBridgeWriteForbidden) {
		t.Fatalf("Write = (%d, %v), want (0, errBridgeWriteForbidden)", n, err)
	}

	buf, err := io.ReadAll(p)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if string(buf) != "%begin 1 1 0\n" {
		t.Fatalf("read = %q, want %%begin line", string(buf))
	}

	// Close must be idempotent and close stdinW (delivering EOF to stdinR).
	if err := p.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if b, err := io.ReadAll(stdinR); err != nil || len(b) != 0 {
		t.Fatalf("stdinR after Close = (%q, %v), want empty EOF", string(b), err)
	}
}

func TestProductionDial_DeadServerDeclinedUnderNoTarget(t *testing.T) {
	origServerFeats := probeServerFeaturesFn
	origBinFeats := probeBinaryFeaturesFn
	t.Cleanup(func() {
		probeServerFeaturesFn = origServerFeats
		probeBinaryFeaturesFn = origBinFeats
	})
	probeServerFeaturesFn = func(context.Context, string) tmux.Features {
		return tmux.Features{OptionNotify: true, NoTarget: true, NoPTY: true}
	}
	probeBinaryFeaturesFn = func(context.Context) tmux.Features {
		return tmux.Features{OptionNotify: true, NoTarget: true, NoPTY: true}
	}

	deadSock := "rk-test-dead-notarget-nonexistent-0"
	_, _, err := productionDial(context.Background(), deadSock)
	if !errors.Is(err, errServerDead) {
		t.Fatalf("productionDial on dead socket under no-target = %v, want errServerDead", err)
	}
}

func TestClient_PlainPipeSubprocessTeardownUnderRace(t *testing.T) {
	// Exercise openWith + Client.Close() over a real subprocess wired via
	// cmd.StdinPipe() / cmd.StdoutPipe() + newPipeReadWriteCloser so the
	// stopWatcher / watcherDone / Close / cmd.Wait teardown sequence is
	// verified under -race even on stock-tmux hosts.
	dial := func(ctx context.Context, _ string) (*exec.Cmd, io.ReadWriteCloser, error) {
		cmd := exec.CommandContext(ctx, "sh", "-c", "printf '%s\\n' '%begin 1 1 0' '%option-changed pane %7 @rk_pane_agent_state'; exec cat")
		stdinW, err := cmd.StdinPipe()
		if err != nil {
			return nil, nil, err
		}
		stdoutR, err := cmd.StdoutPipe()
		if err != nil {
			_ = stdinW.Close()
			return nil, nil, err
		}
		if err := cmd.Start(); err != nil {
			_ = stdinW.Close()
			_ = stdoutR.Close()
			return nil, nil, err
		}
		return cmd, newPipeReadWriteCloser(stdoutR, stdinW), nil
	}

	sink := &recordingSink{}
	c, err := openWith(context.Background(), "plain-pipe-test", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}

	testutil.MustWaitUntil(t, 2*time.Second, func() bool {
		return c.Generation() >= 1
	}, "client did not receive %%option-changed over plain pipes within 2s")

	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// Second Close is idempotent.
	if err := c.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if sink.established != 1 {
		t.Errorf("established = %d, want 1", sink.established)
	}
	wantEv := OptionChangedEvent{Scope: "pane", Target: "%7", Name: "@rk_pane_agent_state"}
	if len(sink.optionChanged) != 1 || sink.optionChanged[0] != wantEv {
		t.Errorf("optionChanged = %+v, want [%+v]", sink.optionChanged, wantEv)
	}
}

// trackingCloser wraps an io.ReadWriteCloser and records Close() via a channel
// so tests can assert immediate teardown without waiting for stream EOF.
type trackingCloser struct {
	io.ReadWriteCloser
	closedOnce sync.Once
	closedCh   chan struct{}
}

func newTrackingCloser(rwc io.ReadWriteCloser) *trackingCloser {
	return &trackingCloser{ReadWriteCloser: rwc, closedCh: make(chan struct{})}
}

func (tc *trackingCloser) Close() error {
	err := tc.ReadWriteCloser.Close()
	tc.closedOnce.Do(func() { close(tc.closedCh) })
	return err
}

func TestClient_ExitEventTearsDownImmediatelyWithoutEOF(t *testing.T) {
	// Stream delivers %begin and %exit server exited, then keeps the pipe OPEN
	// (no EOF) — reproducing the cross-version PTY hang where tmux sends %exit
	// but the control client never closes stdout on its own.
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close() })
	go func() {
		_, _ = pw.Write([]byte("%begin 1 1 0\n%exit server exited\n"))
		// Deliberately keep pw open — readLoop must break on %exit without EOF.
	}()

	rwc := newTrackingCloser(&pipeReader{r: pr})
	var childCmd *exec.Cmd
	fs := &fakeSleep{}
	var dials atomic.Int32
	dial := func(ctx context.Context, _ string) (*exec.Cmd, io.ReadWriteCloser, error) {
		if dials.Add(1) > 1 {
			return nil, nil, errServerDead
		}
		cmd := exec.CommandContext(ctx, "sleep", "60")
		if err := cmd.Start(); err != nil {
			return nil, nil, err
		}
		childCmd = cmd
		return cmd, rwc, nil
	}

	sink := &recordingSink{}
	c, err := openWith(context.Background(), "exit-no-eof", sink, dial, fs.sleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}
	defer c.Close()

	// Teardown must close the PTY/pipe, kill/reap the subprocess, and fire
	// OnConnectionLost promptly — never waiting for EOF.
	select {
	case <-rwc.closedCh:
	case <-time.After(1 * time.Second):
		t.Fatalf("ptmx was not closed within 1s after %%exit on a non-EOF stream")
	}

	testutil.MustWaitUntil(t, 1*time.Second, func() bool {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return sink.lost == 1
	}, "OnConnectionLost did not fire within 1s after %%exit")

	if childCmd == nil || childCmd.ProcessState == nil {
		t.Fatalf("control-client subprocess was not killed and reaped after %%exit")
	}
}

func TestClient_BoundedTeardownDoesNotHangOnStalledWait(t *testing.T) {
	origTimeout := teardownWaitTimeout
	origWait := waitProcessFn
	teardownWaitTimeout = 50 * time.Millisecond
	releaseWait := make(chan struct{})
	waitEntered := make(chan struct{}, 1)
	waitFinished := make(chan struct{})
	waitProcessFn = func(cmd *exec.Cmd) error {
		select {
		case waitEntered <- struct{}{}:
		default:
		}
		<-releaseWait
		err := cmd.Wait()
		close(waitFinished)
		return err
	}
	t.Cleanup(func() {
		close(releaseWait)
		select {
		case <-waitFinished:
		case <-time.After(2 * time.Second):
		}
		teardownWaitTimeout = origTimeout
		waitProcessFn = origWait
	})

	rwc := newPipeReaderFromBytes([]byte("%begin 1 1 0\n"))
	dial := func(ctx context.Context, _ string) (*exec.Cmd, io.ReadWriteCloser, error) {
		cmd := exec.CommandContext(ctx, "sleep", "60")
		if err := cmd.Start(); err != nil {
			return nil, nil, err
		}
		return cmd, rwc, nil
	}

	sink := &recordingSink{}
	c, err := openWith(context.Background(), "stalled-wait", sink, dial, realSleep)
	if err != nil {
		t.Fatalf("openWith: %v", err)
	}

	testutil.MustWaitUntil(t, 2*time.Second, func() bool {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return sink.established == 1
	}, "client never established")

	start := time.Now()
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	elapsed := time.Since(start)
	if elapsed > 1*time.Second {
		t.Fatalf("Close() took %v despite 50ms teardownWaitTimeout", elapsed)
	}

	select {
	case <-waitEntered:
	default:
		t.Fatal("reapProcessBounded never invoked waitProcessFn")
	}
}
