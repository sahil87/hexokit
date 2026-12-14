package inject

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"hexokit/internal/tmux"
)

// fastProbe shrinks the probe settle/gap so the retry loop runs quickly under
// test, restoring the production values after.
func fastProbe(t *testing.T) {
	t.Helper()
	ps, pg := ProbeSettle, ProbeGap
	ProbeSettle = time.Millisecond
	ProbeGap = time.Millisecond
	t.Cleanup(func() { ProbeSettle, ProbeGap = ps, pg })
}

func fastSubmit(t *testing.T) {
	t.Helper()
	backoff := append([]time.Duration(nil), SubmitBackoff...)
	SubmitBackoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { SubmitBackoff = backoff })
}

// fakeTmux is a scriptable inject.Tmux: captures are consumed from
// captureResults in order (falling back to captureResult), and every call is
// recorded in calls for order assertions.
type fakeTmux struct {
	mu              sync.Mutex
	calls           []string
	captureResult   string
	captureResults  []string
	captureFrames   []tmux.PaneCapture
	captureFallback *tmux.PaneCapture
	captureErr      error
	states          []tmux.AgentState
	captureErrs     []error
	clearModeErr    error
	setBufferErr    error
	pasteErr        error
	pasteRawErr     error
	enterErr        error
	enterErrs       []error
	keyErr          error
	sizeW           int
	sizeH           int
	sizeErr         error
	sizeErrs        []error
	bufferName      string
	bufferText      string
	pastedPane      string
	pastedRawPane   string
	enteredPane     string
	enterCalled     bool
	enterHook       func()
	pasteHook       func()
	keysSent        [][]string
}

func (f *fakeTmux) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeTmux) callStream() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeTmux) ClearPaneMode(_ context.Context, _ string, _ string) error {
	f.record("clear-pane-mode")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clearModeErr
}

func (f *fakeTmux) CapturePane(_ context.Context, _ string, lines int, _ string) (tmux.PaneCapture, error) {
	f.record("capture-pane")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.captureErrs) > 0 {
		err := f.captureErrs[0]
		f.captureErrs = f.captureErrs[1:]
		if err != nil {
			return tmux.PaneCapture{}, err
		}
	} else if f.captureErr != nil {
		return tmux.PaneCapture{}, f.captureErr
	}
	if len(f.captureFrames) > 0 {
		frame := f.captureFrames[0]
		f.captureFrames = f.captureFrames[1:]
		return frame, nil
	}
	if f.captureFallback != nil {
		return *f.captureFallback, nil
	}
	if len(f.captureResults) > 0 {
		r := f.captureResults[0]
		f.captureResults = f.captureResults[1:]
		return tmux.PaneCapture{Text: tailLines(r, lines), CursorRow: -1}, nil
	}
	return tmux.PaneCapture{Text: tailLines(f.captureResult, lines), CursorRow: -1}, nil
}

// tailLines simulates capture-pane's tail-depth window: the last `lines`
// newline-separated rows of the pane content. The depth is observable so tests
// can pin the single-capture-depth invariant the settle/probe/clear
// comparisons depend on.
func tailLines(s string, lines int) string {
	if lines <= 0 {
		return s
	}
	rows := strings.Split(s, "\n")
	if len(rows) <= lines {
		return s
	}
	return strings.Join(rows[len(rows)-lines:], "\n")
}

func (f *fakeTmux) PaneAgentState(context.Context, string, string) (tmux.AgentState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.states) == 0 {
		return tmux.AgentStateUnknown, nil
	}
	state := f.states[0]
	f.states = f.states[1:]
	return state, nil
}

func (f *fakeTmux) SetBuffer(_ context.Context, name, text, _ string) error {
	f.record("set-buffer")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bufferName = name
	f.bufferText = text
	return f.setBufferErr
}

func (f *fakeTmux) PasteBuffer(_ context.Context, _, paneID, _ string) error {
	f.record("paste-buffer")
	f.mu.Lock()
	f.pastedPane = paneID
	hook := f.pasteHook
	err := f.pasteErr
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

func (f *fakeTmux) PasteBufferRaw(_ context.Context, _, paneID, _ string) error {
	f.record("paste-buffer-raw")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pastedRawPane = paneID
	return f.pasteRawErr
}

func (f *fakeTmux) SendEnter(_ context.Context, paneID, _ string) error {
	f.record("send-keys")
	f.mu.Lock()
	f.enterCalled = true
	f.enteredPane = paneID
	hook := f.enterHook
	err := f.enterErr
	if len(f.enterErrs) > 0 {
		err = f.enterErrs[0]
		f.enterErrs = f.enterErrs[1:]
	}
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return err
}

func countCalls(calls []string, want string) int {
	count := 0
	for _, call := range calls {
		if call == want {
			count++
		}
	}
	return count
}

func (f *fakeTmux) SendKeys(_ context.Context, paneID, _ string, keys ...string) error {
	f.record("send-keys " + strings.Join(keys, " "))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keysSent = append(f.keysSent, append([]string{paneID}, keys...))
	return f.keyErr
}

// PaneSize scripts the readiness geometry read. Errors are consumed from
// sizeErrs in order (falling back to sizeErr); a nil consumed error falls
// through to the size. Zero size fields read as exactly AT the readiness
// floor, so a test that never sets a size keeps the probe path.
func (f *fakeTmux) PaneSize(_ context.Context, _ string, _ string) (int, int, error) {
	f.record("pane-size")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sizeErrs) > 0 {
		err := f.sizeErrs[0]
		f.sizeErrs = f.sizeErrs[1:]
		if err != nil {
			return 0, 0, err
		}
	} else if f.sizeErr != nil {
		return 0, 0, f.sizeErr
	}
	if f.sizeW == 0 && f.sizeH == 0 {
		return ReadyMinCols, ReadyMinRows, nil
	}
	return f.sizeW, f.sizeH, nil
}

func TestSendRawOrder(t *testing.T) {
	ft := &fakeTmux{}
	err := NewEngine("rk-send-raw").SendRaw(context.Background(), ft, "default", "%5", "a\tb\nc", RawOpts{})
	if err != nil {
		t.Fatalf("SendRaw: %v", err)
	}
	if got, want := strings.Join(ft.callStream(), ","), "clear-pane-mode,set-buffer,paste-buffer-raw"; got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
	if ft.bufferText != "a\tb\nc" || ft.pastedRawPane != "%5" {
		t.Fatalf("delivery = text %q pane %q", ft.bufferText, ft.pastedRawPane)
	}
	if ft.enterCalled {
		t.Fatal("Enter sent during raw delivery")
	}
}

func TestPressEnterOrder(t *testing.T) {
	ft := &fakeTmux{}
	if err := NewEngine("rk-send-enter").PressEnter(context.Background(), ft, "default", "%5"); err != nil {
		t.Fatalf("PressEnter: %v", err)
	}
	if got, want := strings.Join(ft.callStream(), ","), "clear-pane-mode,send-keys"; got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
	if ft.enteredPane != "%5" {
		t.Fatalf("pane = %q, want %%5", ft.enteredPane)
	}
}

// TestSendGuardRunsBeforeBaseline: the pane-mode guard is the first
// pane-touching step of all three engine paths — a mode cancel repaints the
// frame, so a baseline captured first would poison the probe floor.
func TestSendGuardRunsBeforeBaseline(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{captureResults: []string{"❯ ", "❯ hi", "hi\nworking\n❯ "}}
	if err := NewEngine("rk-guard-order").Send(context.Background(), ft, "default", "%5", "hi", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	calls := ft.callStream()
	if len(calls) < 2 || calls[0] != "clear-pane-mode" || calls[1] != "capture-pane" {
		t.Fatalf("calls = %v, want clear-pane-mode before the baseline capture-pane", calls)
	}
}

// TestGuardFailureAbortsPrePaste: a guard failure aborts every delivery path
// before any buffer/paste/Enter — nothing was delivered, so the wrapped error
// keeps the plain pre-paste failure class (CLI exit 1 / daemon 500).
func TestGuardFailureAbortsPrePaste(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	guardErr := errors.New("pane gone")

	t.Run("Send", func(t *testing.T) {
		ft := &fakeTmux{clearModeErr: guardErr}
		err := NewEngine("rk-guard-fail").Send(context.Background(), ft, "default", "%5", "hi", SendOpts{Submit: true})
		if !errors.Is(err, guardErr) {
			t.Fatalf("err = %v, want the wrapped guard error", err)
		}
		if got := ft.callStream(); strings.Join(got, ",") != "clear-pane-mode" {
			t.Fatalf("calls = %v, want the guard only — no capture/paste/Enter", got)
		}
	})
	t.Run("SendRaw", func(t *testing.T) {
		ft := &fakeTmux{clearModeErr: guardErr}
		err := NewEngine("rk-guard-fail").SendRaw(context.Background(), ft, "default", "%5", "hi", RawOpts{})
		if !errors.Is(err, guardErr) {
			t.Fatalf("err = %v, want the wrapped guard error", err)
		}
		if got := ft.callStream(); strings.Join(got, ",") != "clear-pane-mode" {
			t.Fatalf("calls = %v, want the guard only — no set/paste", got)
		}
	})
	t.Run("PressEnter", func(t *testing.T) {
		ft := &fakeTmux{clearModeErr: guardErr}
		err := NewEngine("rk-guard-fail").PressEnter(context.Background(), ft, "default", "%5")
		if !errors.Is(err, guardErr) {
			t.Fatalf("err = %v, want the wrapped guard error", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent despite the guard failure")
		}
	})
}

func TestSendRawSamePaneSerializesWithSend(t *testing.T) {
	fastProbe(t)
	ft := &fakeTmux{captureResult: "unrelated pane output"}
	engine := NewEngine("rk-send-shared")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = engine.Send(context.Background(), ft, "default", "%5", "message", SendOpts{Submit: true})
	}()
	go func() {
		defer wg.Done()
		_ = engine.SendRaw(context.Background(), ft, "default", "%5", "raw", RawOpts{})
	}()
	wg.Wait()

	sendBlock := []string{"clear-pane-mode", "capture-pane", "set-buffer", "paste-buffer"}
	for range ProbeAttempts {
		sendBlock = append(sendBlock, "capture-pane")
	}
	rawBlock := []string{"clear-pane-mode", "set-buffer", "paste-buffer-raw"}
	first := append(append([]string(nil), sendBlock...), rawBlock...)
	second := append(append([]string(nil), rawBlock...), sendBlock...)
	got := strings.Join(ft.callStream(), ",")
	if got != strings.Join(first, ",") && got != strings.Join(second, ",") {
		t.Fatalf("same-pane operations interleaved: %v", ft.callStream())
	}
}

func TestSendShortNeedleOccurrenceCounts(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)

	t.Run("flat count fails closed", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"old ok\n❯ ", "❯ ok"}, captureResult: "❯ ok"}
		err := NewEngine("rk-short-flat").Send(context.Background(), ft, "default", "%5", "ok", SendOpts{Submit: true})
		var probeErr ProbeFailure
		if !errors.As(err, &probeErr) {
			t.Fatalf("err = %v, want ProbeFailure", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent after a flat occurrence count")
		}
	})

	t.Run("fresh occurrence passes", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"old ok\n❯ ", "old ok\n❯ ok", "working\n❯ "}}
		if err := NewEngine("rk-short-fresh").Send(context.Background(), ft, "default", "%5", "ok", SendOpts{Submit: true}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after a fresh occurrence")
		}
	})
}

// TestSendOrderAndEnter: a paste whose text newly echoes runs the exact order
// pane-mode guard → baseline capture → set-buffer → paste-buffer → probe
// capture → Enter, all targeting the pane, through the engine's named buffer.
func TestSendOrderAndEnter(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{captureResults: []string{"❯ ", "❯ hello world", "hello world\nworking\n❯ "}}
	e := NewEngine("rk-send-123")

	if err := e.Send(context.Background(), ft, "default", "%5", "hello world", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := []string{"clear-pane-mode", "capture-pane", "set-buffer", "paste-buffer", "capture-pane", "send-keys", "capture-pane"}
	if got := strings.Join(ft.callStream(), ","); got != strings.Join(want, ",") {
		t.Errorf("call order = %v, want %v", got, want)
	}
	if ft.bufferName != "rk-send-123" {
		t.Errorf("buffer = %q, want the engine's named buffer", ft.bufferName)
	}
	if ft.bufferText != "hello world" || ft.pastedPane != "%5" || ft.enteredPane != "%5" {
		t.Errorf("delivery = text %q paste %q enter %q, want the message into %%5", ft.bufferText, ft.pastedPane, ft.enteredPane)
	}
}

// TestSendProbeFailsClosed: the pasted text never echoes across all retries →
// ProbeFailure and NO Enter (never a blind Enter).
func TestSendProbeFailsClosed(t *testing.T) {
	fastProbe(t)
	ft := &fakeTmux{captureResult: "unrelated pane output"}
	e := NewEngine("rk-agent-send")

	err := e.Send(context.Background(), ft, "default", "%5", "hello world", SendOpts{Submit: true})
	var pf ProbeFailure
	if !errors.As(err, &pf) {
		t.Fatalf("err = %v, want ProbeFailure", err)
	}
	if ft.enterCalled {
		t.Error("Enter sent despite a failed probe")
	}
	captures := 0
	for _, c := range ft.callStream() {
		if c == "capture-pane" {
			captures++
		}
	}
	if want := 1 + ProbeAttempts; captures != want {
		t.Errorf("captures = %d, want %d (baseline + full bounded retry)", captures, want)
	}
}

// TestSendInsertSkipsEnter: submit=false runs the full sequence up to a passing
// probe, then skips ONLY the Enter (text stays staged).
func TestSendInsertSkipsEnter(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{captureResults: []string{"❯ ", "❯ stage me"}}
	e := NewEngine("rk-send-9")

	if err := e.Send(context.Background(), ft, "default", "%5", "stage me", SendOpts{}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := []string{"clear-pane-mode", "capture-pane", "set-buffer", "paste-buffer", "capture-pane"}
	if got := strings.Join(ft.callStream(), ","); got != strings.Join(want, ",") {
		t.Errorf("call order = %v, want %v (no send-keys)", got, want)
	}
	if ft.enterCalled {
		t.Error("Enter sent despite submit=false")
	}
	if len(ft.keysSent) != 0 {
		t.Errorf("keys sent despite submit=false: %v", ft.keysSent)
	}
}

// TestSendTmuxFailureVerbatim: a substrate failure (paste here) propagates as a
// wrapped tmux error — NOT a ProbeFailure — and no Enter is sent.
func TestSendTmuxFailureVerbatim(t *testing.T) {
	fastProbe(t)
	ft := &fakeTmux{captureResult: "❯ ", pasteErr: errors.New("tmux exploded")}
	e := NewEngine("rk-agent-send")

	err := e.Send(context.Background(), ft, "default", "%5", "hi", SendOpts{Submit: true})
	var pf ProbeFailure
	if errors.As(err, &pf) {
		t.Fatalf("err = %v, must not be a ProbeFailure (tmux fault is distinct)", err)
	}
	var staged StagedSendFailure
	if errors.As(err, &staged) {
		t.Fatalf("err = %v, must not be a StagedSendFailure before paste succeeds", err)
	}
	var unverified SubmitUnverified
	if errors.As(err, &unverified) {
		t.Fatalf("err = %v, must not be SubmitUnverified before Enter", err)
	}
	if err == nil || !strings.Contains(err.Error(), "tmux exploded") {
		t.Fatalf("err = %v, want the wrapped tmux failure", err)
	}
	if ft.enterCalled {
		t.Error("Enter sent despite a paste failure")
	}
}

func TestSendPostPasteFailuresAreStaged(t *testing.T) {
	fastProbe(t)
	wantErr := errors.New("tmux failed")
	tests := []struct {
		name string
		ops  *fakeTmux
		ctx  func() context.Context
	}{
		{
			name: "probe capture",
			ops: &fakeTmux{
				captureResults: []string{"pane\n❯ "},
				captureErrs:    []error{nil, wantErr},
			},
			ctx: context.Background,
		},
		{
			name: "probe context",
			ops:  &fakeTmux{captureResults: []string{"pane\n❯ "}},
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
		},
		{
			name: "send Enter",
			ops: &fakeTmux{
				captureResults: []string{"pane\n❯ ", "pane\n❯ hello"},
				enterErr:       wantErr,
			},
			ctx: context.Background,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := NewEngine("rk-send-staged").Send(tt.ctx(), tt.ops, "default", "%5", "hello", SendOpts{Submit: true})
			var staged StagedSendFailure
			if !errors.As(err, &staged) {
				t.Fatalf("err = %v, want StagedSendFailure", err)
			}
			var unverified SubmitUnverified
			if errors.As(err, &unverified) {
				t.Fatalf("err = %v, must not be SubmitUnverified", err)
			}
			if tt.name != "probe context" && !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapped cause %v", err, wantErr)
			}
			if tt.name == "probe context" && !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want wrapped context cancellation", err)
			}
		})
	}
}

func TestSendPrePasteFailuresRemainPlain(t *testing.T) {
	wantErr := errors.New("tmux failed")
	for _, tt := range []struct {
		name string
		ops  *fakeTmux
	}{
		{"set buffer", &fakeTmux{captureResult: "pane\n❯ ", setBufferErr: wantErr}},
		{"paste buffer", &fakeTmux{captureResult: "pane\n❯ ", pasteErr: wantErr}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := NewEngine("rk-send-plain").Send(context.Background(), tt.ops, "default", "%5", "hello", SendOpts{Submit: true})
			if !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want wrapped cause %v", err, wantErr)
			}
			var staged StagedSendFailure
			var unverified SubmitUnverified
			var probe ProbeFailure
			if errors.As(err, &staged) || errors.As(err, &unverified) || errors.As(err, &probe) {
				t.Fatalf("err = %v, want plain wrapped error", err)
			}
		})
	}
}

// TestSendWhitespaceOnlyNeedleFailsClosed: a text that yields no needle fails
// closed BEFORE touching the buffer (defensive — callers reject empty text
// upstream).
func TestSendWhitespaceOnlyNeedleFailsClosed(t *testing.T) {
	ft := &fakeTmux{}
	e := NewEngine("rk-agent-send")

	err := e.Send(context.Background(), ft, "default", "%5", "  \n\t ", SendOpts{Submit: true})
	var pf ProbeFailure
	if !errors.As(err, &pf) {
		t.Fatalf("err = %v, want ProbeFailure", err)
	}
	if len(ft.callStream()) != 0 {
		t.Errorf("tmux was touched (%v) for a needle-less text", ft.callStream())
	}
}

// TestSendSamePaneSerializes: two concurrent sends to the SAME pane produce two
// contiguous, non-overlapping per-send blocks in the call stream (the per-pane
// lock holds the whole sequence).
func TestSendSamePaneSerializes(t *testing.T) {
	fastProbe(t)
	// Every capture is stale → both sends deterministically fail the probe, so
	// each block is a fixed shape regardless of goroutine order.
	ft := &fakeTmux{captureResult: "stale line\n❯ "}
	e := NewEngine("rk-agent-send")

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.Send(context.Background(), ft, "default", "%5", "msg", SendOpts{Submit: true})
		}()
	}
	wg.Wait()

	var oneBlock []string
	oneBlock = append(oneBlock, "clear-pane-mode", "capture-pane", "set-buffer", "paste-buffer")
	for range ProbeAttempts {
		oneBlock = append(oneBlock, "capture-pane")
	}
	want := append(append([]string(nil), oneBlock...), oneBlock...)
	if got := ft.callStream(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("same-pane sends interleaved — stream = %v, want two contiguous blocks %v", got, want)
	}
}

// TestSendCrossPaneSetPasteAtomic: concurrent sends to DIFFERENT panes keep the
// set → paste subsequence well-nested (a set-buffer is always immediately
// followed by its paste-buffer — never set,set,…,paste,paste).
func TestSendCrossPaneSetPasteAtomic(t *testing.T) {
	fastProbe(t)
	ft := &fakeTmux{captureResult: "stale line\n❯ "}
	e := NewEngine("rk-agent-send")

	var wg sync.WaitGroup
	for _, pane := range []string{"%1", "%2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.Send(context.Background(), ft, "default", pane, "msg", SendOpts{Submit: true})
		}()
	}
	wg.Wait()

	inCritical := false
	for _, c := range ft.callStream() {
		switch c {
		case "set-buffer":
			if inCritical {
				t.Fatalf("two set-buffers with no intervening paste: %v", ft.callStream())
			}
			inCritical = true
		case "paste-buffer":
			if !inCritical {
				t.Fatalf("paste-buffer with no preceding set-buffer: %v", ft.callStream())
			}
			inCritical = false
		}
	}
	if inCritical {
		t.Fatalf("a set-buffer never reached its paste-buffer: %v", ft.callStream())
	}
}

// TestSendDistinctEnginesShareNothing: two engines (two buffer owners, e.g. the
// daemon and a CLI invocation) hold no shared locks — a blocked send on one
// engine does not stall the other.
func TestSendDistinctEnginesShareNothing(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	slow := &fakeTmux{captureResults: []string{"❯ ", "❯ hi", "hi\nworking\n❯ "}}
	fast := &fakeTmux{captureResults: []string{"❯ ", "❯ hi", "hi\nworking\n❯ "}}
	e1 := NewEngine("rk-agent-send")
	e2 := NewEngine("rk-send-42")

	done := make(chan error, 1)
	go func() { done <- e2.Send(context.Background(), fast, "default", "%5", "hi", SendOpts{Submit: true}) }()
	if err := e1.Send(context.Background(), slow, "default", "%5", "hi", SendOpts{Submit: true}); err != nil {
		t.Fatalf("e1.Send: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("e2.Send: %v", err)
	}
}

func TestSendComposerClearedWithoutRecovery(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{captureResults: []string{"❯ ", "pane\n❯ hello", "hello\nworking\n❯ "}}

	if err := NewEngine("rk-send-fast").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if captures := countCalls(ft.callStream(), "capture-pane"); captures != 3 {
		t.Fatalf("captures = %d, want baseline + echo + one observation", captures)
	}
	if len(ft.keysSent) != 0 {
		t.Fatalf("recovery keys sent after a changed frame: %v", ft.keysSent)
	}
}

func TestSendStatusChurnIsUnverifiedWithoutRecovery(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	post := "pane\n❯ hello\nstatus: working"
	ft := &fakeTmux{captureResults: []string{"pane\n❯ ", "pane\n❯ hello\nstatus: ready"}, captureResult: post}

	err := NewEngine("rk-send-busy").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) || !ft.enterCalled {
		t.Fatalf("Send = %v, Enter sent = %v", err, ft.enterCalled)
	}
	if captures := countCalls(ft.callStream(), "capture-pane"); captures != 2+len(SubmitBackoff) {
		t.Fatalf("captures = %d, want baseline + echo + all observations", captures)
	}
	if len(ft.keysSent) != 0 {
		t.Fatalf("recovery keys sent after status churn: %v", ft.keysSent)
	}
}

func TestSendObservationWaitsForFourthChangedFrame(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	pre := "pane\n❯ hello"
	ft := &fakeTmux{captureResults: []string{"pane\n❯ ", pre, pre, pre, pre, "pane\nhello\nworking\n❯ "}}

	if err := NewEngine("rk-send-patient").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if captures := countCalls(ft.callStream(), "capture-pane"); captures != 6 {
		t.Fatalf("captures = %d, want baseline + echo + four observations", captures)
	}
}

func TestSendRetriesEnterOverStableInput(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	pre := "pane\n❯ hello"
	ft := &fakeTmux{captureResults: []string{
		"pane\n❯ ", pre,
		pre, pre, pre, pre, pre,
		"pane\nhello\nworking\n❯ ",
	}}

	if err := NewEngine("rk-send-retry").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	calls := ft.callStream()
	if countCalls(calls, "paste-buffer") != 1 || countCalls(calls, "send-keys") != 2 || len(ft.keysSent) != 0 {
		t.Fatalf("calls = %v, want one paste and two Enters", calls)
	}
}

func TestSendRetryExhaustionIsUnverified(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	pre := "pane\n❯ hello"
	ft := &fakeTmux{
		captureResult: pre,
		captureResults: []string{
			"pane\n❯ ", pre,
			pre, pre, pre, pre, pre,
			pre, pre, pre,
		},
	}

	err := NewEngine("rk-send-retry").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) {
		t.Fatalf("err = %v, want SubmitUnverified", err)
	}
	var probeFailure ProbeFailure
	if errors.As(err, &probeFailure) {
		t.Fatalf("err = %v, must remain distinct from ProbeFailure", err)
	}
	if calls := ft.callStream(); countCalls(calls, "send-keys") != 2 || countCalls(calls, "paste-buffer") != 1 || len(ft.keysSent) != 0 {
		t.Fatalf("recovery exceeded its key or paste budget: %v", calls)
	}
}

func TestSendInconclusiveDoesNotRetry(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	SubmitBackoff = nil
	ft := &fakeTmux{captureResults: []string{"pane\n❯ ", "pane\n❯ hello"}}

	err := NewEngine("rk-send-inconclusive").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) {
		t.Fatalf("err = %v, want SubmitUnverified", err)
	}
	calls := ft.callStream()
	if countCalls(calls, "paste-buffer") != 1 || countCalls(calls, "send-keys C-u") != 0 {
		t.Fatalf("calls = %v, inconclusive submit must not clear or re-paste", calls)
	}
}

func TestSendSubmittedTranscriptNeverRepastes(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	baseline := "pane\n❯ "
	pre := "pane\n❯ hello"
	transcript := "pane\nhello\n❯ "
	ft := &fakeTmux{captureResults: []string{
		baseline, pre,
		pre, pre, transcript,
	}}

	err := NewEngine("rk-send-transcript").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true})
	if err != nil {
		t.Fatalf("cleared composer and transcript should confirm submission: %v", err)
	}
	calls := ft.callStream()
	if countCalls(calls, "paste-buffer") != 1 || countCalls(calls, "set-buffer") != 1 ||
		countCalls(calls, "send-keys") != 1 {
		t.Fatalf("calls = %v, submitted transcript triggered a second paste", calls)
	}
}

func TestSendCancellationDuringVerification(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ctx, cancel := context.WithCancel(context.Background())
	ft := &fakeTmux{
		captureResults: []string{"pane\n❯ ", "pane\n❯ hello"},
		enterHook:      cancel,
	}

	err := NewEngine("rk-send-cancel").Send(ctx, ft, "default", "%5", "hello", SendOpts{Submit: true})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want wrapped context cancellation", err)
	}
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) {
		t.Fatalf("err = %v, want SubmitUnverified", err)
	}
}

func TestSendVerificationCaptureErrorPropagates(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	wantErr := errors.New("capture failed")
	ft := &fakeTmux{
		captureResults: []string{"pane\n❯ ", "pane\n❯ hello"},
		captureErrs:    []error{nil, nil, wantErr},
	}

	err := NewEngine("rk-send-error").Send(context.Background(), ft, "default", "%5", "hello", SendOpts{Submit: true})
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want observation capture error", err)
	}
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) {
		t.Fatalf("err = %v, want SubmitUnverified", err)
	}
}

func TestSendRetryFailureClassification(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	wantErr := errors.New("retry failed")
	const staged = "❯ hello"
	for _, tc := range []struct {
		name     string
		keyError bool
	}{
		{"retry Enter failed", true},
		{"capture failed after retry Enter", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := []string{"❯ ", staged}
			for range SubmitBackoff {
				frames = append(frames, staged)
			}
			f := &fakeTmux{captureResults: frames}
			if tc.keyError {
				f.enterErrs = []error{nil, wantErr}
			} else {
				f.captureErrs = append(make([]error, len(frames)), wantErr)
			}
			err := NewEngine("rk-send-retry").Send(t.Context(), f, "default", "%5", "hello", SendOpts{Submit: true})
			var unverified SubmitUnverified
			if !errors.As(err, &unverified) || !errors.Is(err, wantErr) {
				t.Fatalf("err = %v, want SubmitUnverified wrapping %v", err, wantErr)
			}
		})
	}
}

func TestVerifySubmitRequiresEvidence(t *testing.T) {
	const staged = "log\n❯ hello"
	chip := "❯ [Pasted text #2 +4 lines]"
	for _, tc := range []struct {
		name, pre, post string
		state           tmux.AgentState
		observeActive   bool
		want            observationVerdict
	}{
		{"composer cleared with transcript echo", staged, "log\nhello\n❯ ", "", false, observationVerified},
		{"ghost restored", staged, "log\n❯ \x1b[2mplaceholder\x1b[0m", "", false, observationVerified},
		{"collapsed paste left composer", chip, chip + "\ntranscript\n❯ ", "", false, observationVerified},
		{"collapsed paste still staged", chip, "working\n" + chip, "", false, observationInconclusive},
		{"active transition", staged, "working", tmux.AgentStateActive, true, observationVerified},
		{"already active", staged, "working", tmux.AgentStateActive, false, observationInconclusive},
		{"composer unrecognized", staged, "log\nhello\nworking", "", false, observationInconclusive},
		{"spinner changed beside staged input", staged, "spinner\n❯ hello", "", false, observationInconclusive},
		{"pre-submit paste seen only in transcript", "hello\n❯", "spinner\nhello\n❯", "", false, observationInconclusive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ft := &fakeTmux{captureResults: []string{tc.post}, states: []tmux.AgentState{tc.state}}
			observed := "hello"
			if tc.pre == chip {
				observed = "[Pasted text #2 +4 lines]"
			}
			got, err := verifySubmit(context.Background(), ft, "default", "%5", tmux.PaneCapture{Text: tc.pre, CursorRow: -1}, observed, tc.observeActive, []time.Duration{time.Millisecond})
			if err != nil || got != tc.want {
				t.Fatalf("verifySubmit = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestVerifySubmitRequiresExactEvidence(t *testing.T) {
	text := "please review the implementation"
	tests := []struct {
		name  string
		frame string
		want  observationVerdict
	}{
		{"collapsed paste chip", "pane\n❯ [Pasted text #3 +4 lines]", observationNonSubmission},
		{"raw echo without chip", "pane\n❯ please review the implementation", observationNonSubmission},
		{"no chip or raw echo", "pane\n❯ ", observationInconclusive},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ft := &fakeTmux{captureResults: []string{tt.frame}}
			observed := text
			if tt.name == "collapsed paste chip" {
				observed = "[Pasted text #3 +4 lines]"
			}
			verdict, err := verifySubmit(context.Background(), ft, "default", "%5", tmux.PaneCapture{Text: tt.frame, CursorRow: -1}, observed, false, []time.Duration{time.Millisecond})
			if err != nil {
				t.Fatalf("verifySubmit: %v", err)
			}
			if verdict != tt.want {
				t.Fatalf("verdict = %v, want %v", verdict, tt.want)
			}
		})
	}
}

func TestSanitize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain text unchanged", "hello world", "hello world"},
		{"newline preserved", "line one\nline two", "line one\nline two"},
		{"tab preserved", "col1\tcol2", "col1\tcol2"},
		{"CRLF normalized to LF", "line one\r\nline two", "line one\nline two"},
		{"lone CR normalized to LF", "line one\rline two", "line one\nline two"},
		{"ESC stripped leaving inert 201~", "before\x1b[201~after", "before[201~after"},
		{"NUL stripped", "a\x00b", "ab"},
		{"BEL stripped", "a\x07b", "ab"},
		{"DEL stripped", "a\x7fb", "ab"},
		{"C1 CSI stripped", "a\u009bb", "ab"},
		{"other C1 stripped", "a\u0085b", "ab"},
		{"emoji preserved", "ship it 🚀", "ship it 🚀"},
		{"all-control collapses to empty", "\x1b\x00\x07\x7f\u009b", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sanitize(tt.in); got != tt.want {
				t.Errorf("Sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestNeedle(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{"single line", "hello world", "helloworld"},
		{"last non-empty line wins", "first\nsecond line\n\n", "secondline"},
		{"length-capped from the end", strings.Repeat("a", 100), strings.Repeat("a", NeedleMaxLen)},
		{"whitespace stripped", "  spaced   out  ", "spacedout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Needle(tt.text); got != tt.want {
				t.Errorf("Needle(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

// TestCountOccurrences pins the counting rules the baseline-comparison probe
// rests on: raw needle, collapsible-gated placeholder (BOTH chip forms),
// imageish-gated image chip, ANSI/whitespace normalization.
func TestCountOccurrences(t *testing.T) {
	needle := Needle("please run the tests")
	tests := []struct {
		name        string
		capture     string
		collapsible bool
		imageish    bool
		want        int
	}{
		{"echo present once", "❯ please run the tests", false, false, 1},
		{"echo absent", "unrelated scrollback\n❯ ", false, false, 0},
		{"echo present twice", "❯ please run the tests\n❯ please run the tests", false, false, 2},
		{"wrapped across rows", "❯ please run the\n  tests", false, false, 1},
		{"ansi-styled echo", "\x1b[1m❯\x1b[0m please run \x1b[32mthe tests\x1b[0m", false, false, 1},
		{"multiline chip counted when collapsible", "❯ [Pasted text #1 +12 lines]", true, false, 1},
		{"multiline chip ignored when not collapsible", "❯ [Pasted text #1 +12 lines]", false, false, 0},
		{"suffix-less chip counted when collapsible", "❯ [Pasted text #7]", true, false, 1},
		{"suffix-less chip ignored when not collapsible", "❯ [Pasted text #7]", false, false, 0},
		{"placeholder singular line", "❯ [Pasted text #3 +1 line]", true, false, 1},
		{"ansi-styled placeholder", "\x1b[2m[Pasted text #2 +40 lines]\x1b[0m", true, false, 1},
		{"two chips both forms", "[Pasted text #1 +2 lines]\n[Pasted text #2]", true, false, 2},
		{"non-placeholder bracketed text", "❯ [some other note]", true, false, 0},
		{"codex chip counted when collapsible", "› [Pasted Content 1433 chars]", true, false, 1},
		{"codex chip ignored when not collapsible", "› [Pasted Content 1433 chars]", false, false, 0},
		{"codex numbered repeats counted independently", "› [Pasted Content 1433 chars][Pasted Content 1433 chars] #2[Pasted Content 1433 chars] #3", true, false, 3},
		{"codex chip singular char", "› [Pasted Content 1 char]", true, false, 1},
		{"ansi-styled codex chip", "\x1b[2m[Pasted Content 1433 chars]\x1b[0m", true, false, 1},
		{"codex chip wrapped mid-marker", "› [Pasted Content 1433\n  chars] #2", true, false, 1},
		{"codex chip inside border", "│ › [Pasted Content 1433 chars] │\n╰────────╯", true, false, 1},
		{"agy chip with char count", "> [Pasted text #1 1426 chars]", true, false, 1},
		{"agy numbered repeat chips", "> [Pasted text #1 1426 chars][Pasted text #2 1426 chars]", true, false, 2},
		{"agy chip ignored when not collapsible", "> [Pasted text #1 1426 chars]", false, false, 0},
		{"kimi chip counted when collapsible", "│ > [paste #1 1426 chars] │", true, false, 1},
		{"kimi chip ignored when not collapsible", "│ > [paste #1 1426 chars] │", false, false, 0},
		{"kimi numbered repeat chip", "│ > [paste #2 1426 chars] │", true, false, 1},
		{"opencode chip counted when collapsible", "┃ [Pasted ~1 lines]", true, false, 1},
		{"opencode chip ignored when not collapsible", "┃ [Pasted ~1 lines]", false, false, 0},
		{"opencode multiline chip", "┃ [Pasted ~12 lines]", true, false, 1},
		{"gemini character-count chip", "> [Pasted Text: 1433 chars]", true, false, 1},
		{"gemini multiline chip", "> [Pasted Text: 20 lines]", true, false, 1},
		{"gemini repeated character-count chips", "[Pasted Text: 1433 chars][Pasted Text: 1433 chars #2]", true, false, 2},
		{"gemini repeated multiline chips", "[Pasted Text: 20 lines][Pasted Text: 20 lines #2]", true, false, 2},
		{"gemini chip ignored when not collapsible", "> [Pasted Text: 1433 chars]", false, false, 0},
		{"gemini chip not counted by imageish alone", "> [Pasted Text: 1433 chars]", false, true, 0},
		{"gemini styled wrapped chip", "\x1b[2m[Pasted Text: 1433\n chars #2]\x1b[0m", true, false, 1},
		{"claude chip not inflated by codex suffix", "❯ [Pasted text #7] #2", true, false, 1},
		{"image chip counted when imageish", "❯ [Image #1]", false, true, 1},
		{"image chip ignored when not imageish", "❯ [Image #1]", false, false, 0},
		{"image chip ignored under collapsible alone", "❯ [Image #1]", true, false, 0},
		{"paste chip not counted by imageish alone", "❯ [Pasted text #7]", false, true, 0},
		{"ansi-styled image chip", "\x1b[2m[Image #4]\x1b[0m", false, true, 1},
		{"two image chips", "[Image #1]\n❯ [Image #2]", false, true, 2},
		{"needle and image chip add", "❯ please run the tests\n❯ [Image #3]", false, true, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CountOccurrences(tt.capture, needle, tt.collapsible, tt.imageish); got != tt.want {
				t.Errorf("CountOccurrences(%q, %q, collapsible=%v, imageish=%v) = %d, want %d", tt.capture, needle, tt.collapsible, tt.imageish, got, tt.want)
			}
		})
	}
}

// TestStripForProbeDropsFrameGlyphs pins the frame-glyph tolerance: every rune
// in the adjacent Box Drawing (U+2500–U+257F) and Block Elements
// (U+2580–U+259F) blocks is removed alongside whitespace, while everything
// outside the ranges — prompt glyphs, CJK, emoji, and the bordering
// U+249F/U+25A0 — is retained.
func TestStripForProbeDropsFrameGlyphs(t *testing.T) {
	if got := stripForProbe("│ > #rk-ready-probe │\n└────┘ ░▒▓ keep > # 日本語 🚀"); got != ">#rk-ready-probekeep>#日本語🚀" {
		t.Errorf("stripForProbe = %q, want frame glyphs and whitespace gone, content kept", got)
	}
	if got := stripForProbe("a├─b▀▄c"); got != "abc" {
		t.Errorf("stripForProbe = %q, want mid-string frame glyphs dropped", got)
	}
	if got := stripForProbe("x\u249Fy\u25A0z"); got != "x\u249Fy\u25A0z" {
		t.Errorf("stripForProbe = %q, want runes bordering the ranges (U+249F/U+25A0) retained", got)
	}
}

// TestCountOccurrencesWrappedInBorder pins the wrapped-in-border fixtures: a
// TUI composer narrow enough to reflow its border around the wrapped sentinel
// interleaves frame glyphs mid-needle, and novelty counting still sees the
// echo (and a stale occurrence above it).
func TestCountOccurrencesWrappedInBorder(t *testing.T) {
	fixture := "│ > #rk-ready-   │\n│ probe          │"
	if got := CountOccurrences(fixture, "#rk-ready-probe", false, false); got != 1 {
		t.Errorf("CountOccurrences(wrapped fixture) = %d, want 1", got)
	}
	stale := "last probe: #rk-ready-probe\n" + fixture
	if got := CountOccurrences(stale, "#rk-ready-probe", false, false); got != 2 {
		t.Errorf("CountOccurrences(stale + wrapped) = %d, want 2 (novelty counting intact)", got)
	}
}

// TestCountOccurrencesChipInsideBorder: the collapse/image chip patterns carry
// no frame-glyph runes, so a chip rendered inside a bordered composer still
// matches under the shared normalization.
func TestCountOccurrencesChipInsideBorder(t *testing.T) {
	paste := "╭────────────────────────╮\n│ ❯ [Pasted text #2 +5 lines] │\n╰────────────────────────╯"
	if got := CountOccurrences(paste, "anything", true, false); got != 1 {
		t.Errorf("CountOccurrences(paste chip in border) = %d, want 1", got)
	}
	image := "│ ❯ [Image #3] │\n└──────────────┘"
	if got := CountOccurrences(image, "anything", false, true); got != 1 {
		t.Errorf("CountOccurrences(image chip in border) = %d, want 1", got)
	}
}

func TestNeedleFrameOnlyLineSkipped(t *testing.T) {
	// A last line that strips to empty (a pure frame row) is skipped in favor
	// of the previous non-empty line — the empty-line rule, now reachable via
	// frame glyphs.
	if got := Needle("hello\n└────┘"); got != "hello" {
		t.Errorf("Needle = %q, want it derived from the previous non-empty line", got)
	}
}

func TestSendFrameOnlyMessageFailsClosed(t *testing.T) {
	// A message consisting only of frame glyphs yields an empty needle, and the
	// empty-needle guard fails closed before the buffer is touched.
	ft := &fakeTmux{}
	err := NewEngine("rk-test").Send(context.Background(), ft, "default", "%5", "└────┘", SendOpts{Submit: true})
	var probeErr ProbeFailure
	if !errors.As(err, &probeErr) {
		t.Fatalf("Send() error = %v, want ProbeFailure", err)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 0 {
		t.Errorf("set-buffer calls = %d, want 0 (fail closed before touching the buffer)", got)
	}
}

// TestIsBareImagePath pins the image-chip gate: only a whitespace-trimmed
// single line ending in a recognized image extension qualifies — the one paste
// shape the TUI may render as an "[Image #N]" chip.
func TestIsBareImagePath(t *testing.T) {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{"bare png path", "/wt/.uploads/260904-shot.png", true},
		{"bare jpg path", "/wt/.uploads/a.jpg", true},
		{"bare jpeg path", "/wt/.uploads/a.jpeg", true},
		{"bare gif path", "/wt/.uploads/a.gif", true},
		{"bare webp path", "/wt/.uploads/a.webp", true},
		{"uppercase extension", "/wt/.uploads/SHOT.PNG", true},
		{"trailing newline trimmed", "/wt/.uploads/a.png\n", true},
		{"surrounding whitespace trimmed", "  /wt/.uploads/a.png\t", true},
		{"path with spaces", "/wt/.uploads/screen shot 1.png", true},
		{"relative path", "shot.png", true},
		{"svg excluded", "/wt/.uploads/a.svg", false},
		{"bmp excluded", "/wt/.uploads/a.bmp", false},
		{"mixed text and path", "look at /wt/.uploads/a.png please", false},
		{"two newline-separated paths", "/a/b.png\n/c/d.jpg", false},
		{"extension not at end", "/wt/.uploads/a.png.txt", false},
		{"empty", "", false},
		{"whitespace only", " \n\t", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isBareImagePath(tt.text); got != tt.want {
				t.Errorf("isBareImagePath(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

// TestSendImageChipEcho covers the imageish echo arm end to end: a bare
// image-path paste the TUI renders as an "[Image #N]" chip (never the raw
// path) passes the probe via the chip, a stale chip stays a baseline floor,
// a fresh chip beats a stale one, and a raw-text echo (the file does not
// exist, so no chip renders) still passes via the needle arm.
func TestSendImageChipEcho(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	const path = "/wt/.uploads/260904-121530-shot.png"

	t.Run("fresh chip passes without raw echo", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"❯ ", "❯ [Image #1]", "working\n❯ "}}
		if err := NewEngine("rk-img-fresh").Send(context.Background(), ft, "default", "%5", path, SendOpts{Submit: true}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after a fresh image chip")
		}
	})

	t.Run("stale chip is a floor to beat", func(t *testing.T) {
		ft := &fakeTmux{captureResult: "sent [Image #1]\n❯ "}
		err := NewEngine("rk-img-stale").Send(context.Background(), ft, "default", "%5", path, SendOpts{Submit: true})
		var pf ProbeFailure
		if !errors.As(err, &pf) {
			t.Fatalf("err = %v, want ProbeFailure", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent on a stale image chip")
		}
	})

	t.Run("fresh chip beats a stale one", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"sent [Image #1]\n❯ ", "sent [Image #1]\n❯ [Image #2]", "working\n❯ "}}
		if err := NewEngine("rk-img-incr").Send(context.Background(), ft, "default", "%5", path, SendOpts{Submit: true}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after the count rose past the stale chip")
		}
	})

	t.Run("raw echo still passes for an imageish paste", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"❯ ", "❯ " + path, "working\n❯ "}}
		if err := NewEngine("rk-img-raw").Send(context.Background(), ft, "default", "%5", path, SendOpts{Submit: true}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after a raw-needle echo of an image path")
		}
	})

	t.Run("chip does not pass a non-imageish paste", func(t *testing.T) {
		ft := &fakeTmux{captureResult: "sent [Image #1]\n❯ "}
		err := NewEngine("rk-img-plain").Send(context.Background(), ft, "default", "%5", "hello world", SendOpts{Submit: true})
		var pf ProbeFailure
		if !errors.As(err, &pf) {
			t.Fatalf("err = %v, want ProbeFailure", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent for plain text on the strength of an image chip")
		}
	})
}

// TestSendCodexChipEcho covers the Codex paste-collapse arm end to end: a
// fresh "[Pasted Content N chars]" chip (the TUI replaces a long paste with
// the chip, never echoing the raw text) passes the novelty probe and
// authorizes Enter for submit=true; a stale chip already in the baseline stays
// a floor to beat; numbered repeats of an identical payload are counted
// independently; submit=false leaves the verified paste staged with no Enter;
// and a second send right after a successful submission passes on the fresh
// repeat chip.
func TestSendCodexChipEcho(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	payload := strings.Repeat("p", 1433)
	chip := "[Pasted Content 1433 chars]"

	t.Run("fresh chip passes without raw echo", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"› ", "› " + chip, "working\n› "}}
		if err := NewEngine("rk-cdx-fresh").Send(context.Background(), ft, "default", "%5", payload, SendOpts{Submit: true}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after a fresh Codex chip")
		}
	})

	t.Run("stale chip is a floor to beat", func(t *testing.T) {
		ft := &fakeTmux{captureResult: "sent " + chip + "\n› "}
		err := NewEngine("rk-cdx-stale").Send(context.Background(), ft, "default", "%5", payload, SendOpts{Submit: true})
		var pf ProbeFailure
		if !errors.As(err, &pf) {
			t.Fatalf("err = %v, want ProbeFailure", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent on a stale Codex chip")
		}
	})

	t.Run("numbered repeat beats the stale chip", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{
			"sent " + chip + "\n› ",
			"sent " + chip + "\n› " + chip + " #2",
			"working\n› ",
		}}
		if err := NewEngine("rk-cdx-repeat").Send(context.Background(), ft, "default", "%5", payload, SendOpts{Submit: true}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after the numbered repeat chip")
		}
	})

	t.Run("insert-only leaves a fresh chip staged", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"› ", "› " + chip}}
		if err := NewEngine("rk-cdx-insert").Send(context.Background(), ft, "default", "%5", payload, SendOpts{}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent despite submit=false")
		}
	})

	t.Run("successive submits each pass on a fresh chip", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{
			"› ", "› " + chip, "turn one reply\n› ",
			"turn one reply\n› ", "› " + chip + " #2", "turn two reply\n› ",
		}}
		e := NewEngine("rk-cdx-twice")
		if err := e.Send(context.Background(), ft, "default", "%5", payload, SendOpts{Submit: true}); err != nil {
			t.Fatalf("first Send: %v", err)
		}
		if err := e.Send(context.Background(), ft, "default", "%5", payload, SendOpts{Submit: true}); err != nil {
			t.Fatalf("second Send: %v", err)
		}
		if got := countCalls(ft.callStream(), "send-keys"); got != 2 {
			t.Fatalf("Enter count = %d, want 2 (one per successive submission)", got)
		}
	})

	t.Run("non-submission evidence accepts the codex chip", func(t *testing.T) {
		frame := "› " + chip
		fv := &fakeTmux{captureResults: []string{frame}}
		verdict, err := verifySubmit(context.Background(), fv, "default", "%5", tmux.PaneCapture{Text: frame, CursorRow: -1}, chip, false, []time.Duration{time.Millisecond})
		if err != nil {
			t.Fatalf("verifySubmit: %v", err)
		}
		if verdict != observationNonSubmission {
			t.Fatalf("verdict = %v, want non-submission (chip still present on an unchanged frame)", verdict)
		}
	})
}

func framedGreaterInput(text string) string {
	const divider = "────────────────────"
	return divider + "\n> " + text + "\n" + divider
}

// TestSendObservedAgentChipEchoes verifies that observed provider chips
// authorize Enter only as fresh evidence of a collapsible paste.
func TestSendObservedAgentChipEchoes(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	payload := strings.Repeat("p", 1433)
	for _, tt := range []struct {
		name, chip, text string
	}{
		{"kimi", "[paste #1 1433 chars]", payload},
		{"pi lines", "[paste #1 +13 lines]", strings.Repeat("row\n", 12) + "row"},
		{"agy", "[Pasted text #1 1433 chars]", payload},
		{"opencode", "[Pasted ~1 lines]", payload},
		{"gemini characters", "[Pasted Text: 1433 chars]", payload},
		{"gemini lines", "[Pasted Text: 20 lines]", strings.Repeat("row\n", 19) + "row"},
	} {
		t.Run(tt.name+" fresh chip passes", func(t *testing.T) {
			ft := &fakeTmux{captureResults: []string{framedGreaterInput(""), framedGreaterInput(tt.chip), "working\n" + framedGreaterInput("")}}
			if err := NewEngine("rk-chip-"+tt.name).Send(context.Background(), ft, "default", "%5", tt.text, SendOpts{Submit: true}); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if !ft.enterCalled {
				t.Fatal("Enter was not sent after a fresh chip")
			}
		})
		t.Run(tt.name+" stale chip fails closed", func(t *testing.T) {
			ft := &fakeTmux{captureResult: "sent " + tt.chip + "\n" + framedGreaterInput("")}
			err := NewEngine("rk-chip-stale-"+tt.name).Send(context.Background(), ft, "default", "%5", tt.text, SendOpts{Submit: true})
			var pf ProbeFailure
			if !errors.As(err, &pf) {
				t.Fatalf("err = %v, want ProbeFailure", err)
			}
			if ft.enterCalled {
				t.Fatal("Enter sent on a stale chip")
			}
		})
		t.Run(tt.name+" insert-only stays staged", func(t *testing.T) {
			ft := &fakeTmux{captureResults: []string{framedGreaterInput(""), framedGreaterInput(tt.chip)}}
			if err := NewEngine("rk-chip-insert").Send(context.Background(), ft, "default", "%5", tt.text, SendOpts{}); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if ft.enterCalled {
				t.Fatal("Enter sent despite submit=false")
			}
		})
	}
}

// A repeated Gemini chip puts its counter inside the brackets. The old chip
// remains the baseline; only the additional occurrence authorizes submission.
func TestSendGeminiRepeatedChipEcho(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	chip := "[Pasted Text: 1433 chars]"
	ft := &fakeTmux{captureResults: []string{
		"sent " + chip + "\n" + framedGreaterInput(""),
		"sent " + chip + "\n" + framedGreaterInput("[Pasted Text: 1433 chars #2]"),
		"working\n" + framedGreaterInput(""),
	}}
	if err := NewEngine("rk-gemini-repeat").Send(context.Background(), ft, "default", "%5", strings.Repeat("p", 1433), SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := countCalls(ft.callStream(), "send-keys"); got != 1 {
		t.Fatalf("Enter count = %d, want 1", got)
	}
}

func TestSendPiUnattendedKickoffAndMultiLineChip(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	divider := strings.Repeat("─", 80)
	footer := "\n~/code/sahil87/hexokit (main)\n0.0%/1.0M (auto)  gemini-4-argon • medium"
	piFrame := func(top, input string) tmux.PaneCapture {
		return tmux.PaneCapture{
			Text:      top + "\n" + input + "\x1b[7m\x1b[39m \x1b[0m\n" + divider + footer,
			CursorRow: 1, Width: 80,
		}
	}
	workingTop := "── ⠸ Working " + strings.Repeat("─", 67)

	t.Run("unattended kickoff /skill:operator", func(t *testing.T) {
		ft := &fakeTmux{captureFrames: []tmux.PaneCapture{
			piFrame(divider, ""),
			piFrame(divider, "/skill:operator"),
			piFrame(workingTop, ""),
		}}
		if err := NewEngine("rk-pi-kickoff").Send(context.Background(), ft, "default", "%5", "/skill:operator", SendOpts{Submit: true, Unattended: true}); err != nil {
			t.Fatalf("Send(/skill:operator): %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent for /skill:operator")
		}
	})

	t.Run("unattended 13-line fix-tab-name collapses to +13 lines chip", func(t *testing.T) {
		fixTabPrompt := strings.Repeat("line\n", 12) + "Do not reply to this message or take any other action."
		ft := &fakeTmux{captureFrames: []tmux.PaneCapture{
			piFrame(divider, ""),
			piFrame(divider, "[paste #1 +13 lines]"),
			piFrame(workingTop, ""),
		}}
		if err := NewEngine("rk-pi-fix-tab").Send(context.Background(), ft, "default", "%5", fixTabPrompt, SendOpts{Submit: true, Unattended: true}); err != nil {
			t.Fatalf("Send(fix-tab-name): %v", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent for [paste #1 +13 lines]")
		}
	})
}

func TestPopupNewlyOpen(t *testing.T) {
	popup := "› $operator\nPress enter to insert or esc to close"
	for _, tc := range []struct {
		name         string
		frame, floor string
		want         bool
	}{
		{"popup newly visible", popup, "❯ ", true},
		{"no marker anywhere", "› $operator", "❯ ", false},
		{"stale marker in floor", popup, "Press enter to insert or esc to close\n❯ ", false},
		{"incomplete marker", "› $operator\nPress enter\nto insert", "❯ ", false},
		{"quoted in composer continuation", "› A quote from the UI:\n  Press enter to insert or esc to close", "❯ ", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := tmux.PaneCapture{Text: tc.frame, CursorRow: -1}
			floor := tmux.PaneCapture{Text: tc.floor, CursorRow: -1}
			if got := popupNewlyOpen(frame, floor); got != tc.want {
				t.Errorf("popupNewlyOpen = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestSendPopupGuardConsumesPopup: a paste that opens a composer popup (codex
// bare-skill-token autocomplete) gets exactly one extra Enter before the submit
// Enter, and verifySubmit baselines on the fresh post-popup capture — never on
// the popup frame, whose disappearance would read as submission evidence.
func TestSendPopupGuardConsumesPopup(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{captureResults: []string{
		"❯ ",
		"❯ $operator\nPress enter to insert or esc to close",
		"❯ $operator",
		"❯ $operator", "❯ $operator", "❯ $operator", "❯ $operator", "❯ $operator",
		"submitted $operator\n• Working\n❯ ",
	}}
	e := NewEngine("rk-popup-1")

	if err := e.Send(context.Background(), ft, "default", "%5", "$operator", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := []string{
		"clear-pane-mode", "capture-pane", "set-buffer", "paste-buffer",
		"capture-pane",                                                                 // echo probe (popup visible)
		"send-keys",                                                                    // popup-consuming Enter
		"capture-pane",                                                                 // fresh preFrame after the popup closed
		"capture-pane", "capture-pane", "capture-pane", "capture-pane", "capture-pane", // stable echo
		"send-keys",    // submit Enter
		"capture-pane", // observation confirms a cleared composer
	}
	if got := strings.Join(ft.callStream(), ","); got != strings.Join(want, ",") {
		t.Errorf("call order = %v, want %v", got, want)
	}
}

// TestSendPopupStaleMarkerDoesNotFire: a marker already present in the pre-paste
// baseline (stale popup copy in scrollback) is a floor to beat — the guard adds
// nothing and the call sequence stays byte-identical to the guardless engine
// (TestSendOrderAndEnter pins the same shape for marker-free frames).
func TestSendPopupStaleMarkerDoesNotFire(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	stale := "Press enter to insert or esc to close\n❯ "
	ft := &fakeTmux{captureResults: []string{
		stale,
		"Press enter to insert or esc to close\n❯ $operator",
		"submitted $operator\n• Working\n❯ ",
	}}
	e := NewEngine("rk-popup-2")

	if err := e.Send(context.Background(), ft, "default", "%5", "$operator", SendOpts{Submit: true}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	want := []string{"clear-pane-mode", "capture-pane", "set-buffer", "paste-buffer", "capture-pane", "send-keys", "capture-pane"}
	if got := strings.Join(ft.callStream(), ","); got != strings.Join(want, ",") {
		t.Errorf("call order = %v, want %v (guard must not fire)", got, want)
	}
}

// TestSendInsertLeavesPopupUntouched: submit=false never runs the guard — the
// text stays staged and the popup stays open for the human to resolve.
func TestSendInsertLeavesPopupUntouched(t *testing.T) {
	fastProbe(t)
	ft := &fakeTmux{captureResults: []string{
		"❯ ",
		"❯ $operator\nPress enter to insert or esc to close",
	}}
	e := NewEngine("rk-popup-3")

	if err := e.Send(context.Background(), ft, "default", "%5", "$operator", SendOpts{}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if ft.enterCalled {
		t.Error("Enter sent despite submit=false with a popup open")
	}
}

// TestSendPopupGuardEnterFailureIsStaged: a refused popup-consuming Enter is a
// post-paste, pre-submit infrastructure failure — StagedSendFailure, keeping the
// ProbeFailure / StagedSendFailure / SubmitUnverified taxonomy distinct.
func TestSendPopupGuardEnterFailureIsStaged(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{
		captureResults: []string{
			"❯ ",
			"❯ $operator\nPress enter to insert or esc to close",
		},
		enterErrs: []error{errors.New("tmux exploded")},
	}
	e := NewEngine("rk-popup-4")

	err := e.Send(context.Background(), ft, "default", "%5", "$operator", SendOpts{Submit: true})
	var staged StagedSendFailure
	if !errors.As(err, &staged) {
		t.Fatalf("err = %v, want StagedSendFailure", err)
	}
	if got := countCalls(ft.callStream(), "send-keys"); got != 1 {
		t.Errorf("send-keys calls = %d, want 1 (no submit Enter after a failed popup Enter)", got)
	}
}

func TestSendDraftPolicy(t *testing.T) {
	fastProbe(t)
	for _, tc := range []struct {
		name, baseline string
		unattended     bool
		want           error
	}{
		{"interactive draft", "❯ existing draft", false, DraftPresent{}},
		{"unattended draft", "❯ existing draft", true, DraftPresent{}},
		{"unattended unknown", "some output", true, ComposerUnrecognized{}},
		{"interactive unknown", "some output", false, nil},
		{"unattended ghost", "❯ \x1b[2msuggestion\x1b[0m", true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ft := &fakeTmux{captureResults: []string{tc.baseline, "❯ new text"}}
			err := NewEngine("draft-policy").Send(t.Context(), ft, "default", "%5", "new text", SendOpts{Unattended: tc.unattended})
			if !errors.Is(err, tc.want) {
				t.Fatalf("Send = %v, want %v", err, tc.want)
			}
			wantPastes := 1
			if tc.want != nil {
				wantPastes = 0
			}
			for _, call := range []string{"set-buffer", "paste-buffer"} {
				if got := countCalls(ft.callStream(), call); got != wantPastes {
					t.Errorf("%s calls = %d, want %d", call, got, wantPastes)
				}
			}
			if ft.enterCalled {
				t.Fatal("insert path unexpectedly sent Enter")
			}
		})
	}
}

func TestPasteLockAllowsAnotherServerToProceed(t *testing.T) {
	fastProbe(t)
	e := NewEngine("server-buffers")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	insidePaste := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan struct{})
	defer func() {
		close(release)
		<-firstDone
	}()
	slow := &fakeTmux{captureResults: []string{"❯ ", "❯ one"}, pasteHook: func() {
		close(insidePaste)
		select {
		case <-release:
		case <-ctx.Done():
		}
	}}
	go func() {
		defer close(firstDone)
		_ = e.Send(ctx, slow, "one", "%1", "one", SendOpts{})
	}()
	select {
	case <-insidePaste:
	case <-ctx.Done():
		t.Fatal("first send never reached paste")
	}

	other := &fakeTmux{}
	result := make(chan error, 1)
	go func() {
		result <- e.SendRaw(ctx, other, "two", "%1", "two", RawOpts{Bracketed: true})
	}()
	select {
	case err := <-result:
		if err != nil || other.pastedPane != "%1" || other.enterCalled {
			t.Fatalf("other server did not independently paste without Enter: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("another server's paste was blocked")
	}
}

func TestSendDoesNotSubmitADraftThatAppearedDuringPaste(t *testing.T) {
	fastProbe(t)
	ft := &fakeTmux{captureResults: []string{"❯ ", "❯ late draft and new text"}}
	err := NewEngine("late-draft").Send(t.Context(), ft, "default", "%5", "new text", SendOpts{Submit: true})
	var changed ComposerChanged
	if !errors.As(err, &changed) || ft.enterCalled || ft.pastedPane != "%5" || IsComposerHold(err) {
		t.Fatalf("Send = %v, Enter called = %v, pasted pane = %q", err, ft.enterCalled, ft.pastedPane)
	}
}

func TestSendObservesActiveTransition(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	for _, before := range []tmux.AgentState{tmux.AgentStateIdle, tmux.AgentStateActive} {
		t.Run(before.String(), func(t *testing.T) {
			ft := &fakeTmux{
				captureResults: []string{"❯ ", "❯ new text"},
				captureResult:  "spinner only",
				states:         []tmux.AgentState{before, tmux.AgentStateActive},
			}
			err := NewEngine("state-verification").Send(t.Context(), ft, "default", "%5", "new text", SendOpts{Submit: true})
			var unverified SubmitUnverified
			if before == tmux.AgentStateIdle && err != nil {
				t.Fatalf("active transition did not confirm the send: %v", err)
			}
			if before == tmux.AgentStateActive && !errors.As(err, &unverified) {
				t.Fatalf("preexisting active state wrongly confirmed the send: %v", err)
			}
		})
	}
}

func TestReworkChecksComposerBeforeEveryEnter(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	const popup = "❯ $operator\nPress enter to insert or esc to close"
	for _, tc := range []struct {
		name, text string
		frames     []string
		unattended bool
		enters     int
	}{
		{"unattended lost composer", "hello", []string{"❯ ", "Trust this project?\noutput: hello", "❯ "}, true, 0},
		{"changed after popup", "$operator", []string{"❯ ", popup, "❯ $operator extra text", "❯ "}, false, 1},
		{"line drawing is input", "hello", []string{"❯ ", "❯ ├── hello", "❯ "}, false, 0},
		{"interior spacing is input", "hello world", []string{"❯ ", "❯ hello  world", "❯ "}, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ft := &fakeTmux{captureResults: tc.frames, captureResult: "❯ "}
			err := NewEngine("rk-test").Send(t.Context(), ft, "srv", "%7", tc.text, SendOpts{Submit: true, Unattended: tc.unattended})
			var changed ComposerChanged
			var unverified SubmitUnverified
			if tc.enters == 0 && !errors.As(err, &changed) ||
				tc.enters != 0 && !errors.As(err, &unverified) ||
				countCalls(ft.callStream(), "send-keys") != tc.enters {
				t.Fatalf("send = %v, calls = %v, want refusal with %d Enters", err, ft.callStream(), tc.enters)
			}
		})
	}
}

func TestReworkRecoveryStopsOnNewDraft(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	const pre = "❯ hello"
	ft := &fakeTmux{captureResults: []string{
		"❯ ", pre, pre, pre, pre, pre,
		"❯ somebody's new draft", "❯ ", pre, "❯ ",
	}}
	err := NewEngine("rk-test").Send(t.Context(), ft, "srv", "%7", "hello", SendOpts{Submit: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) || len(ft.keysSent) != 0 || countCalls(ft.callStream(), "paste-buffer") != 1 || countCalls(ft.callStream(), "send-keys") != 1 {
		t.Fatalf("recovery changed newer input: err=%v calls=%v", err, ft.callStream())
	}
}

func TestReworkRecoveryRequiresEchoAtCursor(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	const frame = "❯ hello\n\n"
	ft := &fakeTmux{captureFrames: []tmux.PaneCapture{{Text: "❯ \n\n", CursorRow: 0}, {Text: frame, CursorRow: 0}},
		captureFallback: &tmux.PaneCapture{Text: frame, CursorRow: 1}}
	err := NewEngine("rk-test").Send(t.Context(), ft, "srv", "%7", "hello", SendOpts{Submit: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) || len(ft.keysSent) != 0 {
		t.Fatalf("stale echo qualified for recovery: err=%v calls=%v", err, ft.callStream())
	}
}

func TestReworkUnknownStateCannotConfirmStagedInput(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	ft := &fakeTmux{captureResults: []string{"❯ ", "❯ hello"}, captureResult: "status: working\n❯ hello",
		states: []tmux.AgentState{tmux.AgentStateUnknown, tmux.AgentStateActive}}
	err := NewEngine("rk-test").Send(t.Context(), ft, "srv", "%7", "hello", SendOpts{Submit: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) || len(ft.keysSent) != 0 {
		t.Fatalf("unknown baseline confirmed staged input: err=%v calls=%v", err, ft.callStream())
	}
}

func TestReworkCycleTwoDialogTitleInKimiDraft(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	box := func(first string) tmux.PaneCapture {
		return tmux.PaneCapture{Text: "╭────────────────────────╮\n│ > " + first + " │\n│   Trust this project?  │\n╰────────────────────────╯", CursorRow: 1, Width: 26}
	}
	f := &fakeTmux{captureFrames: []tmux.PaneCapture{box("existing            "), box("existinghello       ")}, captureResult: "❯ "}
	err := NewEngine("review").Send(t.Context(), f, "test", "%1", "hello", SendOpts{Submit: true})
	var draft DraftPresent
	if !errors.As(err, &draft) || f.bufferName != "" || f.enterCalled {
		t.Fatalf("draft was included in paste or submission: buffer=%q enters=%d error=%v", f.bufferText, countCalls(f.callStream(), "send-keys"), err)
	}
}

func TestReworkCycleTwoPopupWordsInPrompt(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	const msg = "Press enter to insert"
	history := "earlier: " + msg + "\n"
	f := &fakeTmux{captureFrames: []tmux.PaneCapture{
		{Text: history + "❯ ", CursorRow: 1, Width: 80},
		{Text: history + "❯ " + msg, CursorRow: 1, Width: 80},
		{Text: history + msg + "\n❯ ", CursorRow: 2, Width: 80},
	}}
	err := NewEngine("review").Send(t.Context(), f, "test", "%1", msg, SendOpts{Submit: true})
	if err != nil || countCalls(f.callStream(), "send-keys") != 1 {
		t.Fatalf("after the composer cleared and prompt appeared in transcript: %d Enter(s), error=%v", countCalls(f.callStream(), "send-keys"), err)
	}
}

func TestReworkCycleTwoPopupFirstEnterCanSubmit(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	for _, tc := range []struct {
		name   string
		frames []string
	}{
		{"immediate", []string{"submitted $operator\n› "}},
		{"delayed", []string{"› $operator", "submitted $operator\n› "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTmux{captureResults: append([]string{"› ", "› $operator\n" + testPopupFooter}, tc.frames...)}
			err := NewEngine("review").Send(t.Context(), f, "test", "%1", "$operator", SendOpts{Submit: true})
			if err != nil || countCalls(f.callStream(), "send-keys") != 1 {
				t.Fatalf("submission observed after the first Enter: calls=%v, error=%v", f.callStream(), err)
			}
		})
	}
}

func TestReworkCycleTwoRecognizesExactRenderedInput(t *testing.T) {
	for _, tc := range []struct {
		name, input, echo string
		bordered          bool
	}{
		{"CJK", strings.Repeat("界", 39) + "好", "› " + strings.Repeat("界", 39) + "\n  好", false},
		{"BorderedCJK", strings.Repeat("界", 39) + "好", "› " + strings.Repeat("界", 38) + "\n  界好", true},
		{"MarkdownLineBreak", "Markdown  \nnext", "› Markdown\n  next", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fastProbe(t)
			fastSubmit(t)
			frame := func(text string, y int) tmux.PaneCapture {
				if tc.bordered {
					divider := strings.Repeat("─", 80)
					text = divider + "\n" + text + "\n" + divider
					y++
				}
				return tmux.PaneCapture{Text: text, CursorRow: y, Width: 80}
			}
			f := &fakeTmux{captureFrames: []tmux.PaneCapture{frame("› ", 0), frame(tc.echo, 1), frame("› ", 0)}}
			err := NewEngine("review").Send(t.Context(), f, "test", "%1", tc.input, SendOpts{Submit: true, Unattended: true})
			if err != nil || !f.enterCalled {
				t.Fatalf("echo matched the sent text; enter=%v, error=%v", f.enterCalled, err)
			}
		})
	}
}

func TestReworkCycleTwoRecoverySeesNewChip(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	msg := strings.Repeat("z", 950)
	pre := "❯ [Pasted text #1]"
	f := &fakeTmux{captureResults: []string{"❯ ", pre, pre, pre, pre, pre, pre, "❯ [Pasted text #2]", "❯ ", pre, "❯ "}}
	err := NewEngine("review").Send(t.Context(), f, "test", "%1", msg, SendOpts{Submit: true, Unattended: true})
	var uncertain SubmitUnverified
	if !errors.As(err, &uncertain) || len(f.keysSent) != 0 ||
		countCalls(f.callStream(), "paste-buffer") != 1 || countCalls(f.callStream(), "send-keys") != 2 {
		t.Fatalf("after seeing a new paste chip: control keys=%v error=%v", f.keysSent, err)
	}
}

func TestReworkCycleThreePopupPostEnterUncertainty(t *testing.T) {
	for _, tc := range []struct {
		name    string
		post    string
		readErr error
	}{
		{"capture failed", "", errors.New("pane capture unavailable")},
		{"new unrelated draft", "› somebody else is typing", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fastProbe(t)
			fastSubmit(t)
			f := &fakeTmux{captureResults: []string{"› ", "› $operator\n" + testPopupFooter, tc.post}, captureErrs: []error{nil, nil, tc.readErr}}
			err := NewEngine("c2").Send(t.Context(), f, "test", "%1", "$operator", SendOpts{Submit: true, Unattended: true})
			var uncertain SubmitUnverified
			if countCalls(f.callStream(), "send-keys") != 1 {
				t.Fatalf("expected one Enter: %v", f.callStream())
			}
			if !errors.As(err, &uncertain) {
				t.Fatalf("one Enter acknowledged, no evidence it only dismissed the menu: %T %v", err, err)
			}
		})
	}
}

func TestReworkCycleThreeRecoveryHoldsNewSingleLinePrefix(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	frame := func(s string) tmux.PaneCapture {
		return tmux.PaneCapture{Text: "❯ " + s, CursorRow: 0, CursorColumn: 2 + len(s), Width: 80}
	}
	empty, staged := frame(""), frame("fix tests")
	f := &fakeTmux{captureFrames: []tmux.PaneCapture{
		empty, staged, staged, staged, staged, staged, staged,
		// A new prefix appears after the second Enter. It must stay in the pane.
		frame("f"), empty, staged, empty,
	}}
	err := NewEngine("c2").Send(t.Context(), f, "test", "%1", "fix tests", SendOpts{Submit: true, Unattended: true})
	var unverified SubmitUnverified
	if !errors.As(err, &unverified) || len(f.keysSent) != 0 || countCalls(f.callStream(), "paste-buffer") != 1 || countCalls(f.callStream(), "send-keys") != 2 {
		t.Fatalf("after a new single-letter draft the engine issued %d Ctrl-U batches, %d pastes and %d Enters, err=%v", len(f.keysSent), countCalls(f.callStream(), "paste-buffer"), countCalls(f.callStream(), "send-keys"), err)
	}
}

func TestSendTypedShellContinuationIsDraft(t *testing.T) {
	fastProbe(t)
	typed := readinessFrames("$ printf draft > receipt &&\n> true")[0]
	empty := readinessFrames("$ printf draft > receipt &&\n> ")[0]
	for _, tc := range []struct {
		name       string
		baseline   tmux.PaneCapture
		unattended bool
		want       error
	}{
		{"interactive typed", typed, false, DraftPresent{}},
		{"unattended typed", typed, true, DraftPresent{}},
		{"unattended empty", empty, true, ComposerUnrecognized{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ft := &fakeTmux{captureFrames: []tmux.PaneCapture{tc.baseline}, captureFallback: &tc.baseline}
			err := NewEngine("continuation").Send(t.Context(), ft, "default", "%5", "hello", SendOpts{Submit: true, Unattended: tc.unattended})
			if !errors.Is(err, tc.want) {
				t.Fatalf("Send = %v, want %v", err, tc.want)
			}
			for _, call := range []string{"set-buffer", "paste-buffer"} {
				if got := countCalls(ft.callStream(), call); got != 0 {
					t.Errorf("%s calls = %d, want none", call, got)
				}
			}
			if ft.enterCalled {
				t.Fatal("Enter sent over a shell continuation")
			}
		})
	}
}

func TestSendRefusesCodexDraftEndingInNewline(t *testing.T) {
	fastProbe(t)
	frame := tmux.PaneCapture{
		Text:      "\x1b[48;2;30;30;30m\n\x1b[1m›\x1b[0m\x1b[48;2;30;30;30m draft\n\n\n\x1b[49m  gpt-6.2 default · ~/code/repo\n",
		CursorRow: 2, CursorColumn: 2, Width: 80,
	}
	for _, submit := range []bool{false, true} {
		ft := &fakeTmux{captureFrames: []tmux.PaneCapture{frame}, captureFallback: &frame}
		err := NewEngine("codex-newline").Send(t.Context(), ft, "default", "%5", "addition", SendOpts{Submit: submit})
		if !errors.Is(err, DraftPresent{}) || countCalls(ft.callStream(), "paste-buffer") != 0 || ft.enterCalled {
			t.Fatalf("submit=%v: Send = %v calls=%v, want draft_present with nothing pasted", submit, err, ft.callStream())
		}
	}
}

func TestSendAllowDraftPolicy(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)

	t.Run("append and submit over existing draft", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{
			"❯ fix ",
			"❯ fix tests",
			"fix tests\nworking\n❯ ",
		}}
		err := NewEngine("allow-draft-submit").Send(t.Context(), ft, "default", "%5", "tests", SendOpts{Submit: true, AllowDraft: true})
		if err != nil {
			t.Fatalf("Send = %v, want nil", err)
		}
		if !ft.enterCalled {
			t.Fatal("Enter was not sent after appending onto existing draft")
		}
		if ft.bufferText != "tests" {
			t.Fatalf("bufferText = %q, want %q (literal append)", ft.bufferText, "tests")
		}
	})

	t.Run("append and submit verifies combined buffer across Enter retry", func(t *testing.T) {
		staged := "❯ fix tests"
		ft := &fakeTmux{captureResults: []string{
			"❯ fix ",
			staged,
			staged, staged, staged, staged, staged,
			"fix tests\nworking\n❯ ",
		}}
		err := NewEngine("allow-draft-retry").Send(t.Context(), ft, "default", "%5", "tests", SendOpts{Submit: true, AllowDraft: true})
		if err != nil {
			t.Fatalf("Send = %v, want nil", err)
		}
		if got := countCalls(ft.callStream(), "send-keys"); got != 2 {
			t.Fatalf("send-keys count = %d, want 2 (retry Enter over combined staged buffer)", got)
		}
	})

	t.Run("append without submit withholds Enter", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{
			"❯ fix ",
			"❯ fix tests",
		}}
		err := NewEngine("allow-draft-insert").Send(t.Context(), ft, "default", "%5", "tests", SendOpts{Submit: false, AllowDraft: true})
		if err != nil {
			t.Fatalf("Send = %v, want nil", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent despite Submit: false")
		}
		if got := countCalls(ft.callStream(), "paste-buffer"); got != 1 {
			t.Fatalf("paste-buffer count = %d, want 1", got)
		}
	})

	t.Run("default AllowDraft false still returns DraftPresent", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"❯ fix ", "❯ fix tests"}}
		err := NewEngine("default-draft-hold").Send(t.Context(), ft, "default", "%5", "tests", SendOpts{Submit: true})
		if !errors.Is(err, DraftPresent{}) {
			t.Fatalf("Send = %v, want DraftPresent", err)
		}
		if countCalls(ft.callStream(), "paste-buffer") != 0 || ft.enterCalled {
			t.Fatalf("expected pre-paste hold, got calls=%v", ft.callStream())
		}
	})

	t.Run("AllowDraft still returns ProbeFailure when fragment fails to echo", func(t *testing.T) {
		ft := &fakeTmux{captureResult: "❯ fix "}
		err := NewEngine("allow-draft-probe-fail").Send(t.Context(), ft, "default", "%5", "tests", SendOpts{Submit: true, AllowDraft: true})
		var pf ProbeFailure
		if !errors.As(err, &pf) {
			t.Fatalf("Send = %v, want ProbeFailure", err)
		}
		if ft.enterCalled {
			t.Fatal("Enter sent despite ProbeFailure")
		}
	})

	t.Run("AllowDraft with empty baseline still rejects late unexpected draft", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"❯ ", "❯ late draft and tests"}}
		err := NewEngine("allow-draft-late").Send(t.Context(), ft, "default", "%5", "tests", SendOpts{Submit: true, AllowDraft: true})
		var changed ComposerChanged
		if !errors.As(err, &changed) || ft.enterCalled {
			t.Fatalf("Send = %v, enterCalled = %v, want ComposerChanged without Enter", err, ft.enterCalled)
		}
	})

	t.Run("AllowDraft on plain non-composer pane succeeds after acknowledged Enter", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"$ ", "$ echo hi"}}
		err := NewEngine("allow-draft-shell").Send(t.Context(), ft, "default", "%5", "echo hi", SendOpts{Submit: true, AllowDraft: true})
		if err != nil {
			t.Fatalf("Send = %v, want nil", err)
		}
		if got := countCalls(ft.callStream(), "send-keys"); got != 1 {
			t.Fatalf("send-keys count = %d, want 1", got)
		}
		if got := countCalls(ft.callStream(), "capture-pane"); got != 2 {
			t.Fatalf("capture-pane count = %d, want 2 (baseline + echo only)", got)
		}
	})

	t.Run("AllowDraft on recognized composer still returns SubmitUnverified when stuck", func(t *testing.T) {
		pre := "❯ hello"
		ft := &fakeTmux{
			captureResult:  pre,
			captureResults: []string{"❯ ", pre, pre, pre, pre, pre, pre, pre, pre, pre},
		}
		err := NewEngine("allow-draft-stuck-composer").Send(t.Context(), ft, "default", "%5", "hello", SendOpts{Submit: true, AllowDraft: true})
		var unverified SubmitUnverified
		if !errors.As(err, &unverified) {
			t.Fatalf("Send = %v, want SubmitUnverified", err)
		}
	})

	t.Run("default AllowDraft false on plain non-composer pane still returns SubmitUnverified", func(t *testing.T) {
		ft := &fakeTmux{captureResults: []string{"$ ", "$ echo hi"}, captureResult: "$ echo hi"}
		err := NewEngine("default-plain-unverified").Send(t.Context(), ft, "default", "%5", "echo hi", SendOpts{Submit: true})
		var unverified SubmitUnverified
		if !errors.As(err, &unverified) {
			t.Fatalf("Send = %v, want SubmitUnverified", err)
		}
	})
}
