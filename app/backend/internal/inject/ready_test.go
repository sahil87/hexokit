package inject

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hexokit/internal/tmux"
)

// noSleep makes the readiness poll loop run without real waiting.
func noSleep(time.Duration) {}

// stateScript returns a State func consuming (value, err) pairs in order,
// repeating the last once exhausted.
func stateScript(pairs ...[2]any) func(context.Context, string, string) (string, error) {
	idx := 0
	return func(context.Context, string, string) (string, error) {
		if len(pairs) == 0 {
			return "", nil
		}
		if idx >= len(pairs) {
			idx = len(pairs) - 1
		}
		p := pairs[idx]
		idx++
		state, _ := p[0].(string)
		err, _ := p[1].(error)
		return state, err
	}
}

func sp(state string, err error) [2]any { return [2]any{state, err} }

// readinessFrames gives the synthetic single-row prompt captures a cursor
// position. The readiness probe requires both the sentinel and its endpoint.
func readinessFrames(texts ...string) []tmux.PaneCapture {
	frames := make([]tmux.PaneCapture, 0, len(texts))
	for _, text := range texts {
		lines := strings.Split(text, "\n")
		row := len(lines) - 1
		frames = append(frames, tmux.PaneCapture{
			Text: text, CursorRow: row, CursorColumn: utf8.RuneCountInString(lines[row]), Width: 80,
		})
	}
	return frames
}

func TestAwaitReadyEchoClassifies(t *testing.T) {
	fastProbe(t)
	// The state reader errors on every poll (hook-less agent); the capture
	// settles on the third poll, triggering the sentinel probe: paste → novel
	// echo → one cleanup key → ReadyByEcho.
	ft := &fakeTmux{captureFrames: readinessFrames(
		"booting…", "❯", "❯", // settle on the third poll
		"❯",                 // guard recheck: frame unchanged, probe proceeds
		"❯ #rk-ready-probe", // probe: sentinel newly echoed
		"❯",                 // clear verify: baseline restored
	)}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State:      stateScript(sp("", errors.New("no hooks"))),
		BufferName: "rk-ready-test",
		Sleep:      noSleep,
	})
	if err != nil {
		t.Fatalf("AwaitReady() = %v", err)
	}
	if r != ReadyByEcho {
		t.Errorf("readiness = %v, want ReadyByEcho", r)
	}
	if ft.bufferName != "rk-ready-test" || ft.bufferText != "#rk-ready-probe" {
		t.Errorf("probe buffer = (%q, %q), want (rk-ready-test, #rk-ready-probe)", ft.bufferName, ft.bufferText)
	}
	if countCalls(ft.callStream(), "send-keys C-u") != 1 {
		t.Errorf("cleanup keys = %v, want one C-u", ft.keysSent)
	}
	if ft.enterCalled {
		t.Error("the probe must never submit (no Enter on any path)")
	}
}

func TestAwaitReadyStaleSentinelNeedsNovelty(t *testing.T) {
	fastProbe(t)
	// The settled screen ALREADY shows the sentinel text (stale occurrence from
	// an earlier probe): only a count INCREASE satisfies the echo check. Here
	// the paste adds a fresh occurrence on top of the stale one.
	settled := "last probe: #rk-ready-probe\n❯"
	ft := &fakeTmux{captureFrames: readinessFrames(
		settled, settled, // settle with the stale sentinel in-frame
		settled,                    // guard recheck
		settled+" #rk-ready-probe", // echo: count 2 > baseline 1
		settled,                    // clear verify
	)}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil || r != ReadyByEcho {
		t.Errorf("AwaitReady() = (%v, %v), want (ReadyByEcho, nil)", r, err)
	}
}

// deepFrame builds a pane capture with `scroll` content lines above the prompt
// line — sized between the engine's probe depth and the readiness settle depth
// so a capture-depth mismatch between settle and probe/clear is observable.
func deepFrame(scroll int) string {
	var b strings.Builder
	for i := 0; i < scroll; i++ {
		fmt.Fprintf(&b, "scrollback line %d\n", i)
	}
	return b.String() + "❯"
}

func TestAwaitReadyDeepScrollbackEchoClassifies(t *testing.T) {
	fastProbe(t)
	// The settled frame runs deeper than the engine's probe depth: settle,
	// probe, and clear MUST compare captures at one depth, or the baseline
	// equality never holds and a live input box dies as an operational error.
	settled := deepFrame(ProbeCaptureLines + 5)
	ft := &fakeTmux{captureFrames: readinessFrames(
		settled, settled, // settle
		settled,                    // guard recheck
		settled+" #rk-ready-probe", // probe echo
		settled,                    // clear verify
	)}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil || r != ReadyByEcho {
		t.Errorf("AwaitReady() = (%v, %v), want (ReadyByEcho, nil)", r, err)
	}
}

func TestAwaitReadyProbeCaptureFailureLeavesInputAlone(t *testing.T) {
	fastProbe(t)
	captureErr := errors.New("temporary capture failure")
	f := &fakeTmux{
		captureErrs:    []error{nil, nil, nil, captureErr},
		captureResults: []string{"❯ ", "❯ ", "❯ ", "❯ " + readySentinel, "❯ "},
	}
	_, err := AwaitReady(t.Context(), f, "srv", "%1", ReadyOpts{Sleep: noSleep, WaitThroughWalls: true})
	if !errors.Is(err, ErrReadyProbeUnverified) || !errors.Is(err, captureErr) ||
		countCalls(f.callStream(), "paste-buffer") != 1 || countCalls(f.callStream(), "capture-pane") != 4 || len(f.keysSent) != 0 {
		t.Fatalf("err=%v calls=%v, want one paste and no cleanup or re-probe after the failed capture", err, f.callStream())
	}
}

func TestAwaitReadyStateShortCircuitsProbe(t *testing.T) {
	fastProbe(t)
	// State is checked first every poll: a pane whose hooks stamped state is
	// ready without the sentinel ever being typed.
	ft := &fakeTmux{captureResult: "❯"}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State: stateScript(sp("idle:1751790000:4242", nil)),
		Sleep: noSleep,
	})
	if err != nil || r != ReadyByState {
		t.Fatalf("AwaitReady() = (%v, %v), want (ReadyByState, nil)", r, err)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 0 {
		t.Errorf("set-buffer calls = %d, want 0 (no sentinel typed into a state-present pane)", got)
	}
}

func TestAwaitReadyStateWins(t *testing.T) {
	// The captures never settle (an animating boot screen), but the state
	// reader returns a state on the second poll → ReadyByState. State is
	// checked first, so it also wins over a same-poll settle.
	ft := &fakeTmux{captureResults: []string{"frame1", "frame2", "frame3", "frame4"}}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State: stateScript(sp("", nil), sp("idle:1751790000:4242", nil)),
		Sleep: noSleep,
	})
	if err != nil {
		t.Fatalf("AwaitReady() = %v", err)
	}
	if r != ReadyByState {
		t.Errorf("readiness = %v, want ReadyByState", r)
	}
}

func TestAwaitReadyBlankCapturesNeverProbe(t *testing.T) {
	fastProbe(t)
	// A blank pane is not "settled" even when byte-identical; readiness waits
	// for real content to appear and THEN repeat before spending a probe.
	ft := &fakeTmux{captureFrames: readinessFrames(
		"", "", "  \n", "❯", "❯", // blank repeats never settle
		"❯",                 // guard recheck
		"❯ #rk-ready-probe", // probe echo
		"❯",                 // clear verify
	)}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil {
		t.Fatalf("AwaitReady() = %v", err)
	}
	if r != ReadyByEcho {
		t.Errorf("readiness = %v, want ReadyByEcho", r)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 1 {
		t.Errorf("set-buffer calls = %d, want 1 (exactly one probe, after real content settled)", got)
	}
	if ft.bufferName != defaultReadyBuffer {
		t.Errorf("buffer = %q, want the default %q when ReadyOpts.BufferName is unset", ft.bufferName, defaultReadyBuffer)
	}
}

func TestAwaitReadyLostComposerEndsProbe(t *testing.T) {
	fastProbe(t)
	f := &fakeTmux{captureResults: []string{"❯ ", "❯ ", "❯ ", "still booting", "❯ "}}
	_, err := AwaitReady(t.Context(), f, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if !errors.Is(err, ErrReadyProbeUnverified) || countCalls(f.callStream(), "paste-buffer") != 1 || len(f.keysSent) != 0 {
		t.Fatalf("err=%v calls=%v, want one paste and no erasing keys after losing the composer", err, f.callStream())
	}
}

func TestAwaitReadyNoEchoLeavesInputAlone(t *testing.T) {
	fastProbe(t)
	f := &fakeTmux{captureResult: "❯ "}
	_, err := AwaitReady(t.Context(), f, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if !errors.Is(err, ErrReadyProbeUnverified) || countCalls(f.callStream(), "paste-buffer") != 1 ||
		len(f.keysSent) != 0 {
		t.Fatalf("err=%v calls=%v, want one paste and no erasing keys without an echo", err, f.callStream())
	}
}

func TestAwaitReadyDeadlineErrNotReady(t *testing.T) {
	// Neither signal fires before the deadline: the error wraps ErrNotReady
	// and carries the last capture's trailing snippet. Captures fail once the
	// script is exhausted so the pane never settles; without an IsGone
	// predicate the failures are tolerated as "not yet"; the last good frame
	// is retained for the snippet.
	ft := &fakeTmux{
		captureErrs:    []error{nil, nil, nil},
		captureResults: []string{"tick 1", "tick 2", "tick 3 — still booting"},
		captureErr:     errors.New("pane gone"),
	}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State:    stateScript(sp("", nil)),
		Deadline: 20 * time.Millisecond,
		Sleep:    noSleep,
	})
	if !errors.Is(err, ErrNotReady) {
		t.Fatalf("AwaitReady() error = %v, want ErrNotReady", err)
	}
	if !strings.Contains(err.Error(), "still booting") {
		t.Errorf("error = %q, want the last capture's snippet", err.Error())
	}
}

func TestAwaitReadyCaptureErrorsTolerated(t *testing.T) {
	fastProbe(t)
	// A transient capture failure is a "not yet", not a verdict: the loop
	// recovers, settles, and probes once captures succeed.
	ft := &fakeTmux{
		captureErrs:   []error{fmt.Errorf("tmux wedged")},
		captureFrames: readinessFrames("❯", "❯", "❯", "❯ #rk-ready-probe", "❯"),
	}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil || r != ReadyByEcho {
		t.Errorf("AwaitReady() = (%v, %v), want (ReadyByEcho, nil)", r, err)
	}
}

func TestAwaitReadyGonePredicateFires(t *testing.T) {
	// A capture error matching the injected gone predicate ends the wait
	// promptly with ErrGone instead of spinning to the deadline.
	isGone := func(err error) bool { return strings.Contains(err.Error(), "can't find pane") }
	ft := &fakeTmux{captureErr: errors.New("can't find pane: %1")}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		IsGone: isGone,
		Sleep:  noSleep,
	})
	if !errors.Is(err, ErrGone) {
		t.Fatalf("AwaitReady() error = %v, want ErrGone", err)
	}
	if got := countCalls(ft.callStream(), "capture-pane"); got != 1 {
		t.Errorf("captures = %d, want 1 (gone returns promptly)", got)
	}
}

func TestAwaitReadyGoneMidProbe(t *testing.T) {
	fastProbe(t)
	// The pane dies under the probe: the gone predicate on a probe capture
	// error surfaces ErrGone rather than a false parked/not-yet.
	isGone := func(err error) bool { return strings.Contains(err.Error(), "can't find pane") }
	ft := &fakeTmux{
		captureResults: []string{"❯", "❯", "❯"},
		captureErrs:    []error{nil, nil, nil},
		captureErr:     errors.New("can't find pane: %1"),
	}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		IsGone: isGone,
		Sleep:  noSleep,
	})
	if !errors.Is(err, ErrGone) {
		t.Fatalf("AwaitReady() error = %v, want ErrGone", err)
	}
	if errors.Is(err, ErrParked) {
		t.Error("pane death under the probe must not classify as parked")
	}
}

func TestAwaitReadyUnverifiedClearFailsClosed(t *testing.T) {
	fastProbe(t)
	for _, tc := range []struct {
		name, frame string
		captureErr  error
	}{
		{"stale redraw", "❯ " + readySentinel, nil},
		{"foreign draft", "❯ a new draft", nil},
		{"capture failure", "", errors.New("read failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTmux{
				captureFrames: readinessFrames("❯ ", "❯ ", "❯ ", "❯ "+readySentinel, tc.frame, "❯ "),
				captureErrs:   []error{nil, nil, nil, nil, tc.captureErr},
			}
			_, err := AwaitReady(t.Context(), f, "srv", "%1", ReadyOpts{Sleep: noSleep})
			if !errors.Is(err, ErrReadyProbeUnverified) || countCalls(f.callStream(), "send-keys C-u") != 1 ||
				countCalls(f.callStream(), "paste-buffer") != 1 {
				t.Fatalf("err=%v calls=%v, want one cleanup key and uncertainty", err, f.callStream())
			}
		})
	}
}

func TestAwaitReadyPaneModeGuardBeforePaste(t *testing.T) {
	fastProbe(t)
	// The sentinel probe is a delivery path: the pane-mode guard runs before
	// the paste (a scrolled copy-mode pane shows a static frame that settles,
	// then eats the paste — reading as parked without the guard). The guard
	// cannot report whether it cancelled a mode, so a post-guard repaint means
	// the settled baseline is stale: no paste that pass, re-enter polling, and
	// the re-settled real screen classifies normally.
	ft := &fakeTmux{captureFrames: readinessFrames(
		"old transcript\n❯", "old transcript\n❯", // settle on the copy-mode frame
		"❯",                 // guard recheck: repaint (a mode was cancelled) → no paste
		"❯",                 // next poll
		"❯",                 // settle on the real screen
		"❯",                 // guard recheck: unchanged, probe proceeds
		"❯ #rk-ready-probe", // probe echo
		"❯",                 // clear verify
	)}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil || r != ReadyByEcho {
		t.Fatalf("AwaitReady() = (%v, %v), want (ReadyByEcho, nil)", r, err)
	}
	calls := ft.callStream()
	if got := countCalls(calls, "paste-buffer"); got != 1 {
		t.Errorf("paste-buffer calls = %d, want 1 (no paste on the repainted pass)", got)
	}
	if got := countCalls(calls, "clear-pane-mode"); got != 2 {
		t.Errorf("clear-pane-mode calls = %d, want 2 (one per probe entry)", got)
	}
	guard, paste := -1, -1
	for i, c := range calls {
		if c == "clear-pane-mode" && guard == -1 {
			guard = i
		}
		if c == "paste-buffer" && paste == -1 {
			paste = i
		}
	}
	if guard == -1 || (paste != -1 && guard > paste) {
		t.Errorf("call order = %v, want the pane-mode guard before any paste", calls)
	}
}

func TestAwaitReadyContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ft := &fakeTmux{captureResult: "never settles"}
	_, err := AwaitReady(ctx, ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("AwaitReady() error = %v, want context.Canceled", err)
	}
	if errors.Is(err, ErrNotReady) {
		t.Error("cancellation must not surface as ErrNotReady")
	}
}

func TestReadySnippetBounds(t *testing.T) {
	long := strings.Repeat("x", readySnippetMaxRunes+50) + "tail"
	got := readySnippet(long)
	if len([]rune(got)) != readySnippetMaxRunes || !strings.HasSuffix(got, "tail") {
		t.Errorf("readySnippet = %q (len %d), want the trailing %d runes", got, len([]rune(got)), readySnippetMaxRunes)
	}
	if got := readySnippet("  padded  "); got != "padded" {
		t.Errorf("readySnippet trims whitespace, got %q", got)
	}
}

func TestBelowReadyFloor(t *testing.T) {
	for _, tt := range []struct {
		name          string
		width, height int
		want          bool
	}{
		{"at floor", 80, 20, false},
		{"one column under", 79, 20, true},
		{"one row under", 80, 19, true},
		{"phone-viewing size", 54, 14, true},
		{"comfortable", 190, 44, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := belowReadyFloor(tt.width, tt.height); got != tt.want {
				t.Errorf("belowReadyFloor(%d, %d) = %v, want %v", tt.width, tt.height, got, tt.want)
			}
		})
	}
}

func TestAwaitReadyNarrowSkipsProbe(t *testing.T) {
	fastProbe(t)
	// A settled below-floor pane classifies narrow IMMEDIATELY (wake-worthy,
	// like parked — not a spin to the deadline) without any probe-side pane
	// calls: the sentinel cannot be trusted where a bordered composer reflows.
	ft := &fakeTmux{
		captureResults: []string{"❯", "❯"},
		sizeW:          54,
		sizeH:          14,
	}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		Deadline: 20 * time.Millisecond,
		Sleep:    noSleep,
	})
	if !errors.Is(err, ErrNarrow) {
		t.Fatalf("AwaitReady() error = %v, want ErrNarrow", err)
	}
	var narrow *NarrowError
	if !errors.As(err, &narrow) || narrow.Width != 54 || narrow.Height != 14 {
		t.Errorf("NarrowError = %+v, want 54x14", narrow)
	}
	calls := ft.callStream()
	for _, c := range []string{"clear-pane-mode", "set-buffer", "paste-buffer", "send-keys C-u"} {
		if got := countCalls(calls, c); got != 0 {
			t.Errorf("%s calls = %d, want 0 (no probe on a narrow settle)", c, got)
		}
	}
	if got := countCalls(calls, "pane-size"); got != 1 {
		t.Errorf("pane-size calls = %d, want 1 (one geometry read at the settle)", got)
	}
}

func TestAwaitReadyStateBeatsNarrow(t *testing.T) {
	// State is checked first every poll: hooks firing prove the TUI is up
	// regardless of geometry, so a state-present pane is ready at any size and
	// the geometry read never runs.
	ft := &fakeTmux{captureResult: "❯", sizeW: 54, sizeH: 14}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State: stateScript(sp("idle:1751790000:4242", nil)),
		Sleep: noSleep,
	})
	if err != nil || r != ReadyByState {
		t.Fatalf("AwaitReady() = (%v, %v), want (ReadyByState, nil)", r, err)
	}
	if got := countCalls(ft.callStream(), "pane-size"); got != 0 {
		t.Errorf("pane-size calls = %d, want 0 (state wins before geometry)", got)
	}
}

func TestAwaitReadySizeErrorRePolls(t *testing.T) {
	fastProbe(t)
	// A geometry read failure at a settle is "not yet": no probe that settle
	// (its trustworthiness is unknown), and the next settle re-reads and probes
	// normally once the size reads at/above the floor.
	settled := "❯"
	ft := &fakeTmux{
		captureFrames: readinessFrames(
			settled, settled, // settle — size read fails, no probe
			settled,                    // next poll: settled again, size reads fine
			settled,                    // guard recheck
			settled+" #rk-ready-probe", // probe echo
			settled,                    // clear verify
		),
		sizeErrs: []error{errors.New("display-message wedged")},
	}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil || r != ReadyByEcho {
		t.Fatalf("AwaitReady() = (%v, %v), want (ReadyByEcho, nil)", r, err)
	}
	calls := ft.callStream()
	if got := countCalls(calls, "pane-size"); got != 2 {
		t.Errorf("pane-size calls = %d, want 2 (one per settle)", got)
	}
	if got := countCalls(calls, "set-buffer"); got != 1 {
		t.Errorf("set-buffer calls = %d, want 1 (no probe on the failed-geometry settle)", got)
	}
}

func TestAwaitReadySizeErrorGone(t *testing.T) {
	// A geometry read failure matching the gone predicate ends the wait
	// promptly with ErrGone, like a gone capture.
	isGone := func(err error) bool { return strings.Contains(err.Error(), "can't find pane") }
	ft := &fakeTmux{
		captureResults: []string{"❯", "❯"},
		sizeErr:        errors.New("can't find pane: %1"),
	}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		IsGone: isGone,
		Sleep:  noSleep,
	})
	if !errors.Is(err, ErrGone) {
		t.Fatalf("AwaitReady() error = %v, want ErrGone", err)
	}
}

func TestDeliverWhenReadyNarrowSkipsSend(t *testing.T) {
	fastProbe(t)
	// A narrow classification is an AwaitReady error, so delivery is never
	// attempted into a pane whose composer may not exist — fail closed with no
	// special-casing.
	ft := &fakeTmux{
		captureResults: []string{"❯", "❯"},
		sizeW:          54,
		sizeH:          14,
	}
	engine := NewEngine("rk-test")
	r, err := DeliverWhenReady(context.Background(), ft, "srv", "%7", "hi", SendOpts{Submit: true}, engine, ReadyOpts{Sleep: noSleep})
	if !errors.Is(err, ErrNarrow) {
		t.Fatalf("DeliverWhenReady() error = %v, want ErrNarrow", err)
	}
	if r != 0 {
		t.Errorf("readiness = %v, want the zero value on a readiness error", r)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 0 {
		t.Errorf("set-buffer calls = %d, want 0 (not even the sentinel probe)", got)
	}
	if ft.enterCalled {
		t.Error("no Enter on a narrow pane")
	}
}

func TestDeliverWhenReadyComposite(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	// Capture script: two identical frames settle readiness; the sentinel echo
	// probe and its clear; then the engine's baseline, the echo probe (needle
	// newly present), and a cleared post-Enter composer. The script is consumed
	// in order across BOTH phases.
	const kickoff = "do the thing"
	ft := &fakeTmux{captureFrames: readinessFrames(
		"❯", "❯", // readiness settle
		"❯",                                // guard recheck
		"❯ #rk-ready-probe",                // readiness probe: sentinel echoed
		"❯",                                // sentinel clear verify
		"❯",                                // engine baseline (needle count 0)
		"boot\n❯ do the thing",             // echo probe: needle newly present
		"boot\ndo the thing\nworking…\n❯ ", // post-Enter: composer cleared
	)}
	engine := NewEngine("rk-test")
	r, err := DeliverWhenReady(context.Background(), ft, "srv", "%7", kickoff, SendOpts{Submit: true}, engine, ReadyOpts{Sleep: noSleep})
	if err != nil {
		t.Fatalf("DeliverWhenReady() = %v", err)
	}
	if r != ReadyByEcho {
		t.Errorf("readiness = %v, want ReadyByEcho", r)
	}
	if ft.bufferText != kickoff || ft.pastedPane != "%7" {
		t.Errorf("delivery = (buffer %q, pane %q), want (%q, %%7)", ft.bufferText, ft.pastedPane, kickoff)
	}
	if !ft.enterCalled {
		t.Error("submit=true must send Enter after the echo probe")
	}
}

func TestDeliverWhenReadyParkedSkipsSend(t *testing.T) {
	fastProbe(t)
	// A parked classification is an AwaitReady error, so delivery is never
	// attempted into the wall — fail closed with no special-casing.
	wall := loginWallScreen
	ft := &fakeTmux{
		captureResults: []string{wall, wall},
		captureResult:  wall,
	}
	engine := NewEngine("rk-test")
	_, err := DeliverWhenReady(context.Background(), ft, "srv", "%7", "hi", SendOpts{Submit: true}, engine, ReadyOpts{Sleep: noSleep})
	if !errors.Is(err, ErrParked) {
		t.Fatalf("DeliverWhenReady() error = %v, want ErrParked", err)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 0 {
		t.Errorf("set-buffer calls = %d, want 0", got)
	}
	if ft.bufferText != "" {
		t.Errorf("buffer text = %q, want an untouched buffer", ft.bufferText)
	}
	if ft.enterCalled {
		t.Error("no Enter on a parked pane")
	}
}

func TestDeliverWhenReadyAwaitFailureSkipsSend(t *testing.T) {
	ft := &fakeTmux{captureResults: []string{"a", "b", "c"}}
	engine := NewEngine("rk-test")
	_, err := DeliverWhenReady(context.Background(), ft, "srv", "%7", "hi", SendOpts{Submit: true}, engine, ReadyOpts{
		Deadline: 20 * time.Millisecond,
		Sleep:    noSleep,
	})
	if !errors.Is(err, ErrNotReady) {
		t.Fatalf("DeliverWhenReady() error = %v, want ErrNotReady", err)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 0 {
		t.Errorf("set-buffer calls = %d, want 0 (no send without readiness)", got)
	}
}

func TestDeliverWhenReadySendFailureReturnsReadiness(t *testing.T) {
	// Readiness via the state signal (a set-buffer failure would otherwise also
	// break the sentinel probe's own paste).
	ft := &fakeTmux{
		captureResult: "up",
		setBufferErr:  fmt.Errorf("buffer boom"),
	}
	engine := NewEngine("rk-test")
	r, err := DeliverWhenReady(context.Background(), ft, "srv", "%7", "hi", SendOpts{Submit: true}, engine, ReadyOpts{
		State: stateScript(sp("idle:1751790000:4242", nil)),
		Sleep: noSleep,
	})
	if err == nil || !strings.Contains(err.Error(), "buffer boom") {
		t.Fatalf("DeliverWhenReady() error = %v, want the wrapped send failure", err)
	}
	if r != ReadyByState {
		t.Errorf("readiness = %v, want ReadyByState even on send failure", r)
	}
}

func TestAwaitReadyWaitThroughWallsDeadlineReturnsUnrecognized(t *testing.T) {
	f := &fakeTmux{captureResult: "╭ Do you trust the files in this folder? ╮"}
	_, err := awaitReady(t.Context(), f, "srv", "%1", ReadyOpts{
		Deadline: 20 * time.Millisecond, Sleep: noSleep, WaitThroughWalls: true,
	}, SendOpts{Unattended: true})
	var unknown ComposerUnrecognized
	if !errors.As(err, &unknown) || countCalls(f.callStream(), "set-buffer") != 0 {
		t.Fatalf("err=%v calls=%v, want a hold without probing at expiry", err, f.callStream())
	}
}

func TestDeliverWhenReadyUnknownComposerHoldsWithoutProbe(t *testing.T) {
	f := &fakeTmux{captureResult: "╭ Do you trust the files in this folder? ╮"}
	_, err := DeliverWhenReady(t.Context(), f, "srv", "%1", "hello", SendOpts{Unattended: true}, NewEngine("test"), ReadyOpts{Sleep: noSleep})
	var unknown ComposerUnrecognized
	if !errors.As(err, &unknown) || countCalls(f.callStream(), "set-buffer") != 0 || len(f.keysSent) != 0 {
		t.Fatalf("err=%v calls=%v, want an unattended hold without typing", err, f.callStream())
	}
}

func TestAwaitReadyWaitThroughWallsGoneMidWall(t *testing.T) {
	fastProbe(t)
	// Parked on a wall, then the pane dies: a capture error matching IsGone
	// ends the wait promptly with ErrGone — WaitThroughWalls never waits out
	// the deadline for a dead pane.
	nils := make([]error, 2) // two stable captures
	isGone := func(err error) bool { return strings.Contains(err.Error(), "can't find pane") }
	wall := "╭ Do you trust the files in this folder? ╮"
	ft := &fakeTmux{
		captureErrs:   append(nils, errors.New("can't find pane: %1")),
		captureResult: wall,
	}
	_, err := awaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		Deadline:         time.Hour,
		IsGone:           isGone,
		Sleep:            noSleep,
		WaitThroughWalls: true,
	}, SendOpts{Unattended: true})
	if !errors.Is(err, ErrGone) {
		t.Fatalf("AwaitReady() error = %v, want ErrGone", err)
	}
	if errors.Is(err, ErrParked) {
		t.Error("pane death behind the wall must not classify as parked")
	}
	if got := countCalls(ft.callStream(), "capture-pane"); got != 3 {
		t.Errorf("captures = %d, want %d (ErrGone on the first dead-pane poll, not at the deadline)", got, 3)
	}
}

// loginWallScreen is Claude Code's unauthenticated boot as captured: the full
// TUI with a live composer, plus the right-aligned login notice.
const loginWallScreen = " ▐▛███▜▌   Claude Code v2.1.311\n" +
	"▝▜█████▛▘  Opus 5.5 · API Usage Billing\n" +
	"                                                          Not logged in · Run /login\n" +
	"────────────────────────────────────────\n" +
	"❯ Try \"edit app.tsx to...\"\n" +
	"────────────────────────────────────────\n" +
	"  ⏵⏵ bypass permissions on (shift+tab to cycle)"

func TestHasLoginWall(t *testing.T) {
	cases := []struct {
		name    string
		capture string
		want    bool
	}{
		{"right-aligned notice", loginWallScreen, true},
		{"notice alone on its line", "Not logged in · Run /login\n❯ ", true},
		{"notice with SGR escapes (capture-pane -e)", "\x1b[39m                    \x1b[31mNot logged in · Run /login\x1b[39m\n❯ ", true},
		{"notice beside another right-side notice", "tmux focus-events off   Not logged in · Run /login  ", true},
		{"transcript quotes the phrase inline", "● Both agents report \"Not logged in · Run /login\".\n❯ ", false},
		{"transcript line ending in the phrase after one space", "● The banner read: Not logged in · Run /login\n❯ ", false},
		{"logged-in screen", "▝▜█████▛▘  Opus 5.5 · Claude Max\n❯ Try \"refactor tmux.go\"", false},
		{"blank", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := hasLoginWall(tc.capture); ok != tc.want {
				t.Errorf("hasLoginWall() = %v, %v, want %v", got, ok, tc.want)
			}
		})
	}
}

func TestAwaitReadyLoginWallBeatsState(t *testing.T) {
	// Hooks can fire on an unauthenticated boot: a state-present pane showing
	// the login notice is parked, never ready.
	ft := &fakeTmux{captureResult: loginWallScreen}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State: stateScript(sp("idle:1751790000:4242", nil)),
		Sleep: noSleep,
	})
	var parked *ParkedError
	if r != 0 || !errors.As(err, &parked) {
		t.Fatalf("AwaitReady() = (%v, %v), want ParkedError", r, err)
	}
	if parked.Snippet != testLoginWallText {
		t.Errorf("snippet = %q, want %q", parked.Snippet, testLoginWallText)
	}
}

func TestAwaitReadyLoginWallBeforeProbe(t *testing.T) {
	fastProbe(t)
	// The walled composer would echo the sentinel, so the wall is classified
	// before any probe: parked, and nothing is pasted into the pane.
	ft := &fakeTmux{captureResult: loginWallScreen}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State: stateScript(sp("", errors.New("no hooks"))),
		Sleep: noSleep,
	})
	if !errors.Is(err, ErrParked) {
		t.Fatalf("AwaitReady() error = %v, want ErrParked", err)
	}
	if got := countCalls(ft.callStream(), "set-buffer"); got != 0 {
		t.Errorf("set-buffer calls = %d, want 0 (no sentinel typed behind a login wall)", got)
	}
}

func TestAwaitReadyLoginWallWaitThroughWalls(t *testing.T) {
	// A wall-tolerant wait keeps polling past the login wall and, with the
	// pane still walled at the deadline, reports the wall as its verdict.
	ft := &fakeTmux{captureResult: loginWallScreen}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		WaitThroughWalls: true,
		Deadline:         30 * time.Millisecond,
		Sleep:            noSleep,
	})
	var parked *ParkedError
	if !errors.As(err, &parked) || parked.Snippet != testLoginWallText {
		t.Fatalf("AwaitReady() error = %v, want the login-wall ParkedError", err)
	}
	if got := countCalls(ft.callStream(), "capture-pane"); got < 2 {
		t.Errorf("captures = %d, want >= 2 (the wall did not end the wait)", got)
	}
}

func TestAwaitReadyStateSurvivesCaptureError(t *testing.T) {
	// The capture precedes the state verdict; a transient capture failure
	// must not regress a state-proven pane.
	ft := &fakeTmux{captureErr: errors.New("transient")}
	r, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State: stateScript(sp("idle:1751790000:4242", nil)),
		Sleep: noSleep,
	})
	if err != nil || r != ReadyByState {
		t.Fatalf("AwaitReady() = (%v, %v), want (ReadyByState, nil)", r, err)
	}
}

func TestAwaitReadyGoneBeatsState(t *testing.T) {
	// A pane that dies between the state read and the capture is gone, not
	// ready: the gone predicate outranks the state fallback.
	isGone := func(err error) bool { return strings.Contains(err.Error(), "can't find pane") }
	ft := &fakeTmux{captureErr: errors.New("can't find pane: %1")}
	_, err := AwaitReady(context.Background(), ft, "srv", "%1", ReadyOpts{
		State:  stateScript(sp("idle:1751790000:4242", nil)),
		IsGone: isGone,
		Sleep:  noSleep,
	})
	if !errors.Is(err, ErrGone) {
		t.Fatalf("AwaitReady() error = %v, want ErrGone", err)
	}
}

func TestReworkReadyPreservesHooklessDraft(t *testing.T) {
	fastProbe(t)
	draft := "❯ my pending question"
	ft := &fakeTmux{
		captureResults: []string{draft, draft, draft, draft + readySentinel, "❯ ", "❯ hello", "❯ "},
		captureResult:  "❯ ",
	}
	_, err := DeliverWhenReady(t.Context(), ft, "srv", "%7", "hello",
		SendOpts{Submit: true, Unattended: true}, NewEngine("rk-test"), ReadyOpts{Sleep: noSleep})
	var held DraftPresent
	if !errors.As(err, &held) || countCalls(ft.callStream(), "set-buffer") != 0 || len(ft.keysSent) != 0 {
		t.Fatalf("readiness changed the draft: err=%v calls=%v", err, ft.callStream())
	}
}

func TestReworkCycleTwoReadinessSeesNewComposer(t *testing.T) {
	fastProbe(t)
	empty := "❯ "
	f := &fakeTmux{captureResults: []string{empty, empty, empty}, captureResult: "❯ my new draft"}
	_, err := AwaitReady(t.Context(), f, "test", "%1", ReadyOpts{Sleep: noSleep, Deadline: time.Second})
	if !errors.Is(err, ErrReadyProbeUnverified) || len(f.keysSent) > 0 {
		t.Fatalf("readiness sent %v after observing the new draft, error=%v", f.keysSent, err)
	}
}

func TestReworkCycleThreeReadinessObservesOpaquePaneWithoutTyping(t *testing.T) {
	const shell = "$ keep this unsent draft"
	f := &fakeTmux{captureResult: shell}
	readiness, err := AwaitReady(t.Context(), f, "test", "%1", ReadyOpts{Sleep: noSleep})
	if err != nil || readiness != ReadyBySettle || len(f.keysSent) != 0 ||
		countCalls(f.callStream(), "paste-buffer") != 0 || countCalls(f.callStream(), "set-buffer") != 0 {
		t.Fatalf("readiness=%v err=%v calls=%v, want an opaque settled pane with no input changes", readiness, err, f.callStream())
	}
}

func TestReworkCycleTwoUnattendedKickoffWaitsForTrustWall(t *testing.T) {
	fastProbe(t)
	fastSubmit(t)
	const wall = "╭────────────────────╮\n│ Trust this project?│\n╰────────────────────╯"
	f := &fakeTmux{captureResult: wall}
	polls := 0
	opts := ReadyOpts{
		WaitThroughWalls: true, Deadline: time.Second,
		Sleep: func(time.Duration) {
			polls++
			if polls == 2 {
				for _, call := range []string{"clear-pane-mode", "set-buffer", "paste-buffer", "send-keys"} {
					if countCalls(f.callStream(), call) != 0 {
						t.Fatalf("kickoff wrote to the pane while the trust wall was visible: %v", f.callStream())
					}
				}
				f.captureFrames = readinessFrames(
					"❯ ", "❯ ", "❯ ", "❯ "+readySentinel, "❯ ", // hookless readiness
					"❯ ", "❯ hello", "❯ ", // send
				)
			}
		},
	}
	readiness, err := DeliverWhenReady(t.Context(), f, "test", "%1", "hello", SendOpts{Submit: true, Unattended: true}, NewEngine("review"), opts)
	if err != nil || readiness != ReadyByEcho || !f.enterCalled {
		t.Fatalf("kickoff ended after %d polls with err=%v and Enter=%v, before user could dismiss trust wall", polls, err, f.enterCalled)
	}
}

func TestReadinessClearRequiresCursorAtSentinelEnd(t *testing.T) {
	fastProbe(t)
	const divider = "────────────────────────────────────────────────────────────────────────────────"
	frame := func(input string, row, column int) tmux.PaneCapture {
		return tmux.PaneCapture{Text: divider + "\n❯ " + input + "\n" + divider + "\n",
			CursorRow: row, CursorColumn: column, Width: 80}
	}
	empty := frame("", 1, 2)
	end := 2 + len(readySentinel)
	for _, tc := range []struct {
		name, echo string
		row, col   int
		owned      bool
	}{
		{"exact echo", readySentinel, 1, end, true},
		{"captured trailing space", readySentinel + " ", 1, end + 1, false},
		{"space right of caret", readySentinel + " ", 1, end, false},
		{"tmux trimmed space", readySentinel, 1, end + 1, false},
		{"cursor before end", readySentinel, 1, end - 1, false},
		{"missing geometry", readySentinel, -1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTmux{captureFrames: []tmux.PaneCapture{empty, empty, empty, frame(tc.echo, tc.row, tc.col), empty}}
			ready, err := AwaitReady(t.Context(), f, "test", "%1", ReadyOpts{Sleep: noSleep})
			if tc.owned {
				if err != nil || ready != ReadyByEcho || countCalls(f.callStream(), "send-keys C-u") != 1 {
					t.Fatalf("readiness=%v err=%v calls=%v, want a single owned cleanup", ready, err, f.callStream())
				}
				return
			}
			if !errors.Is(err, ErrReadyProbeUnverified) || len(f.keysSent) != 0 {
				t.Fatalf("readiness=%v err=%v keys=%v, want uncertainty without erasing input", ready, err, f.keysSent)
			}
		})
	}
}

func TestReadinessRequiresEmptyCursorAfterCleanup(t *testing.T) {
	fastProbe(t)
	const divider = "────────────────────────────────────────────────────────────────────────────────"
	frame := func(input string, column int) tmux.PaneCapture {
		return tmux.PaneCapture{Text: divider + "\n❯ " + input + "\n" + divider + "\n",
			CursorRow: 1, CursorColumn: column, Width: 80}
	}
	end := 2 + len(readySentinel)
	for _, tc := range []struct {
		name           string
		empty, cleared tmux.PaneCapture
		echo           tmux.PaneCapture
		ready          bool
	}{
		{"restored", frame("", 2), frame("", 2), frame(readySentinel, end), true},
		{"space typed after cleanup", frame("", 2), frame("", 3), frame(readySentinel, end), false},
		{"kept blank after cleanup", frame("", 2), frame(" ", 2), frame(readySentinel, end), false},
		{"padded renderer", frame("    ", 2), frame("    ", 2), frame(readySentinel+"    ", end), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTmux{captureFrames: []tmux.PaneCapture{tc.empty, tc.empty, tc.empty, tc.echo, tc.cleared}}
			ready, err := AwaitReady(t.Context(), f, "test", "%1", ReadyOpts{Sleep: noSleep})
			if got := countCalls(f.callStream(), "send-keys C-u"); got != 1 {
				t.Fatalf("cleanup keys = %d, want exactly one", got)
			}
			if tc.ready {
				if err != nil || ready != ReadyByEcho {
					t.Fatalf("readiness=%v err=%v, want ReadyByEcho", ready, err)
				}
				return
			}
			if !errors.Is(err, ErrReadyProbeUnverified) {
				t.Fatalf("readiness=%v err=%v, want uncertainty when the input is not back to empty", ready, err)
			}
		})
	}
}
