package inject

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"rk/internal/tmux"
)

// Boot-readiness defaults — the field-proven settle heuristic values: a
// freshly spawned agent TUI is typed into only once its screen has stopped
// animating (or its hooks have stamped state), bounded well under a minute.
const (
	defaultReadyDeadline     = 25 * time.Second
	defaultReadyPollInterval = 600 * time.Millisecond
	// readyCaptureLines is the tail depth captured for the settle comparison —
	// enough to cover a full-height terminal's visible screen.
	readyCaptureLines = 50
	// readySnippetMaxRunes caps the last-capture fragment carried by ErrNotReady
	// and ParkedError.
	readySnippetMaxRunes = 120
	// readySentinel is pasted only into an identified, empty input.
	readySentinel = "#rk-ready-probe"
	// defaultReadyBuffer is the fallback named buffer for the sentinel paste
	// when ReadyOpts.BufferName is unset. Callers pass a per-invocation name so
	// a probe can never clobber a concurrent send buffer.
	defaultReadyBuffer = "rk-ready"
	// loginWallSignature is Claude Code's unauthenticated-boot notice, drawn
	// right-aligned on the line above its composer. The composer still echoes
	// and hooks may still fire behind it, so neither ready signal sees the wall.
	// It is drawn asynchronously — observed 2-20 s after boot, after the hooks
	// stamp state — so a verdict reached before it paints cannot see it.
	loginWallSignature = "Not logged in · Run /login"
)

// The readiness floor: the conventional minimum geometry agent TUIs assume.
// Below either dimension, a bordered composer reflows or is not drawn at all,
// so the sentinel echo probe cannot be trusted — the pane is classified narrow
// instead of probed. Fixed constants, never a setting: the value has no
// per-instance reason to vary.
const (
	ReadyMinCols = 80
	ReadyMinRows = 20
)

// belowReadyFloor is the pure floor decision: either dimension below its floor
// makes the pane narrow.
func belowReadyFloor(width, height int) bool {
	return width < ReadyMinCols || height < ReadyMinRows
}

// ErrNotReady is the sentinel AwaitReady returns when neither readiness signal
// fires before the deadline. The wrapped message carries the last capture's
// trailing snippet so the caller can show what the pane looked like.
var ErrNotReady = errors.New("pane not boot-ready")

// ErrParked is the sentinel ParkedError wraps for a known login wall.
var ErrParked = errors.New("pane parked behind a wall")

// ErrReadyProbeUnverified means a probe may have left its sentinel in the pane.
var ErrReadyProbeUnverified = errors.New("readiness probe not verified — check the pane for staged input")

// ErrGone is the sentinel AwaitReady returns when a capture error satisfies
// the injected ReadyOpts.IsGone predicate — the target pane died mid-wait.
var ErrGone = errors.New("pane gone")

// ErrNarrow is the sentinel NarrowError wraps: the pane is below the readiness
// floor (ReadyMinCols x ReadyMinRows), so the sentinel probe cannot be trusted
// and delivery must not proceed. An error (not a Readiness) so every consumer
// fails closed — no delivery into a pane whose composer may not exist.
var ErrNarrow = errors.New("pane below readiness floor")

// ParkedError carries the settled screen's trailing snippet (bounded by
// readySnippetMaxRunes) so the caller can judge what the wall wants. rk
// classifies mechanically; judgment stays caller-side.
type ParkedError struct {
	Snippet string
}

func (e *ParkedError) Error() string {
	return fmt.Sprintf("%s: screen: %q", ErrParked, e.Snippet)
}

func (e *ParkedError) Unwrap() error { return ErrParked }

// NarrowError carries the observed geometry so the caller can report and act
// (resize or relocate the pane); rk classifies mechanically, never resizes.
type NarrowError struct {
	Width  int
	Height int
}

func (e *NarrowError) Error() string {
	return fmt.Sprintf("%s: %dx%d (floor %dx%d)", ErrNarrow, e.Width, e.Height, ReadyMinCols, ReadyMinRows)
}

func (e *NarrowError) Unwrap() error { return ErrNarrow }

// Readiness reports how a pane's boot screen was classified.
type Readiness int

const (
	// ReadyByState — the injected state reader returned a state (the pane's
	// hooks fired, so the TUI is up).
	ReadyByState Readiness = iota + 1
	// ReadyByEcho — the sentinel echo probe pasted readySentinel into the
	// settled pane and saw it newly echo into the live input box (the
	// classification path for hook-less agents).
	ReadyByEcho
	// ReadyBySettle marks a stable opaque pane observed without typing.
	ReadyBySettle
)

// ReadyOpts parameterize AwaitReady. The zero value is usable: Deadline
// defaults to 25s and PollInterval to 600ms.
type ReadyOpts struct {
	// State, when non-nil, is the caller's reconciled agent-state reader
	// (e.g. tmux.PaneAgentState). It MUST return "" for an absent or unknown
	// state; any non-empty, error-free value counts as present. Errors and
	// empty values mean "not yet" — never fatal — so a hook-less pane falls
	// through to the settled-screen classification.
	State func(ctx context.Context, paneID, server string) (string, error)
	// IsGone, when non-nil, classifies a capture error as pane death (e.g.
	// tmux's "can't find pane"); a matching error ends the wait promptly with
	// ErrGone instead of being tolerated until the deadline. Injected so inject
	// stays tmux-error-string-agnostic, matching the State reader pattern.
	IsGone func(err error) bool
	// BufferName is the named tmux buffer the sentinel probe pastes through.
	// Empty = defaultReadyBuffer. Callers pass a per-invocation name so a probe
	// never clobbers a concurrent send's buffer.
	BufferName string
	// Deadline bounds the whole wait. Zero = defaultReadyDeadline.
	Deadline time.Duration
	// PollInterval paces the signal checks. Zero = defaultReadyPollInterval.
	PollInterval time.Duration
	// Sleep is the test seam for the inter-poll wait. Nil = time.Sleep.
	Sleep func(time.Duration)
	// WaitThroughWalls keeps polling on parked screens and when unattended
	// delivery cannot identify a composer. If the same screen is still
	// visible at the deadline, the wait returns its last classification.
	WaitThroughWalls bool
}

// AwaitReady checks hook state, watches for the login notice and waits for
// a stable screen. A settled pane without a recognized composer is observed
// without typing. Only a recognized empty composer can receive the sentinel.
func AwaitReady(ctx context.Context, t Tmux, server, paneID string, opts ReadyOpts) (Readiness, error) {
	return awaitReady(ctx, t, server, paneID, opts, SendOpts{})
}

func awaitReady(ctx context.Context, t Tmux, server, paneID string, opts ReadyOpts, send SendOpts) (Readiness, error) {
	deadline := opts.Deadline
	if deadline <= 0 {
		deadline = defaultReadyDeadline
	}
	poll := opts.PollInterval
	if poll <= 0 {
		poll = defaultReadyPollInterval
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	buffer := opts.BufferName
	if buffer == "" {
		buffer = defaultReadyBuffer
	}
	stop := time.Now().Add(deadline)

	prev := ""
	havePrev := false
	var lastFrame tmux.PaneCapture
	var wallErr error
	var wallFrame tmux.PaneCapture
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		stateReady := false
		if opts.State != nil {
			if state, err := opts.State(ctx, paneID, server); err == nil && state != "" {
				stateReady = true
			}
		}
		frame, capErr := t.CapturePane(ctx, paneID, readyCaptureLines, server)
		cur := frame.Text
		if capErr == nil {
			lastFrame = frame
		}
		switch {
		case capErr == nil && hasLoginWall(cur):
			parked := &ParkedError{Snippet: loginWallSignature}
			if !opts.WaitThroughWalls {
				return 0, parked
			}
			// Recording the walled frame as the parked frame lets the
			// deadline arm report the wall while the pane still shows it.
			wallErr = parked
			wallFrame = frame
			prev = cur
			havePrev = true
		case capErr == nil && stateReady:
			return ReadyByState, nil
		case capErr == nil:
			// A settle on the unchanged parked frame is the static wall: skip
			// the probe. The probe re-arms only once the frame has changed and
			// re-settled — the wall clearing changes the frame.
			if havePrev && cur == prev && strings.TrimSpace(cur) != "" && (wallErr == nil || frame != wallFrame) {
				// The probe is only trustworthy at/above the readiness floor:
				// read the geometry once per settle, before any pane-touching
				// probe step. A read failure is "not yet" (re-enter polling;
				// an IsGone match ends the wait); below the floor the pane
				// classifies narrow instead of probing.
				w, h, sizeErr := t.PaneSize(ctx, paneID, server)
				switch {
				case sizeErr != nil && opts.IsGone != nil && opts.IsGone(sizeErr):
					return 0, fmt.Errorf("%w: %w", ErrGone, sizeErr)
				case sizeErr != nil:
					// Unknown geometry — skip this settle's probe.
				case belowReadyFloor(w, h):
					return 0, &NarrowError{Width: w, Height: h}
				default:
					err := guardComposer(frame, SendOpts{Unattended: true})
					var unknown ComposerUnrecognized
					if errors.As(err, &unknown) {
						switch {
						case !send.Unattended:
							return ReadyBySettle, nil
						case opts.WaitThroughWalls:
							wallErr = err
							wallFrame = frame
						default:
							return 0, err
						}
						break
					}
					if err != nil {
						return 0, err
					}
					probe, err := probeReadiness(ctx, t, server, paneID, buffer, frame, opts.IsGone)
					if err != nil {
						return 0, err
					}
					if probe == probeEchoed {
						return ReadyByEcho, nil
					}
				}
			}
			prev = cur
			havePrev = true
		case opts.IsGone != nil && opts.IsGone(capErr):
			return 0, fmt.Errorf("%w: %w", ErrGone, capErr)
		case stateReady:
			return ReadyByState, nil
		default:
			havePrev = false
		}
		if !time.Now().Before(stop) {
			if wallErr != nil && lastFrame == wallFrame {
				return 0, wallErr
			}
			return 0, fmt.Errorf("%w after %s: last capture: %q", ErrNotReady, deadline, readySnippet(lastFrame.Text))
		}
		sleep(poll)
	}
}

// DeliverWhenReady is the spawn-then-deliver composite: wait for boot
// readiness, then run the engine's verified send. It returns the Readiness on
// success and the first error otherwise (a readiness error — including the
// parked and narrow classifications, so delivery is never attempted into a
// wall or a too-small pane — returns the zero Readiness; a send error returns
// the readiness that fired).
func DeliverWhenReady(ctx context.Context, t Tmux, server, paneID, text string, send SendOpts, e *Engine, opts ReadyOpts) (Readiness, error) {
	readiness, err := awaitReady(ctx, t, server, paneID, opts, send)
	if err != nil {
		return 0, err
	}
	if err := e.Send(ctx, t, server, paneID, text, send); err != nil {
		return readiness, err
	}
	return readiness, nil
}

// probeVerdict is the sentinel echo probe's outcome.
type probeVerdict int

const (
	// probeNotYet — the probe could not classify (infrastructure failure, or
	// the frame changed under the probe without echoing): re-enter polling.
	probeNotYet probeVerdict = iota
	// probeEchoed — the sentinel newly echoed into the pane's live input box.
	probeEchoed
)

// probeReadiness may re-enter polling only before the paste. After it, a
// capture must establish ownership before the single cleanup key is sent.
func probeReadiness(ctx context.Context, t Tmux, server, paneID, buffer string, settled tmux.PaneCapture, isGone func(error) bool) (probeVerdict, error) {
	if err := t.ClearPaneMode(ctx, paneID, server); err != nil {
		if isGone != nil && isGone(err) {
			return probeNotYet, fmt.Errorf("%w: %w", ErrGone, err)
		}
		return probeNotYet, nil
	}
	afterGuard, err := t.CapturePane(ctx, paneID, readyCaptureLines, server)
	if err != nil {
		if isGone != nil && isGone(err) {
			return probeNotYet, fmt.Errorf("%w: %w", ErrGone, err)
		}
		return probeNotYet, nil
	}
	if afterGuard != settled {
		return probeNotYet, nil
	}
	empty := scanFrameComposer(afterGuard)
	pads := empty.PadsInput()
	if err := t.SetBuffer(ctx, buffer, readySentinel, server); err != nil {
		return probeNotYet, nil
	}
	if err := t.PasteBuffer(ctx, buffer, paneID, server); err != nil {
		return probeNotYet, fmt.Errorf("%w: %w", ErrReadyProbeUnverified, err)
	}

	for attempt := 0; attempt < ProbeAttempts; attempt++ {
		delay := ProbeGap
		if attempt == 0 {
			delay = ProbeSettle
		}
		frame, err := captureReadinessProbe(ctx, t, server, paneID, delay, isGone)
		if err != nil {
			return probeNotYet, err
		}
		c := scanFrameComposer(frame)
		if !empty.SameLayout(c) {
			return probeNotYet, ErrReadyProbeUnverified
		}
		if c.MatchesSingleLineAtCursor(readySentinel, frame.CursorRow, frame.CursorColumn, pads) {
			if err := t.SendKeys(ctx, paneID, server, "C-u"); err != nil {
				return probeNotYet, fmt.Errorf("%w: %w", ErrReadyProbeUnverified, err)
			}
			cleared, err := captureReadinessProbe(ctx, t, server, paneID, ProbeSettle, isGone)
			if err != nil {
				return probeNotYet, err
			}
			c = scanFrameComposer(cleared)
			if empty.SameLayout(c) && c.EmptyAtCursor(cleared.CursorRow, cleared.CursorColumn, pads) {
				return probeEchoed, nil
			}
			return probeNotYet, ErrReadyProbeUnverified
		}
		if c.Text != "" && !c.Ghost {
			return probeNotYet, ErrReadyProbeUnverified
		}
	}
	return probeNotYet, ErrReadyProbeUnverified
}

func captureReadinessProbe(ctx context.Context, t Tmux, server, paneID string, delay time.Duration, isGone func(error) bool) (tmux.PaneCapture, error) {
	if err := sleepCtx(ctx, delay); err != nil {
		return tmux.PaneCapture{}, fmt.Errorf("%w: %w", ErrReadyProbeUnverified, err)
	}
	frame, err := t.CapturePane(ctx, paneID, readyCaptureLines, server)
	if err != nil {
		if isGone != nil && isGone(err) {
			return tmux.PaneCapture{}, fmt.Errorf("%w: %w", ErrGone, err)
		}
		return tmux.PaneCapture{}, fmt.Errorf("%w: %w", ErrReadyProbeUnverified, err)
	}
	return frame, nil
}

// hasLoginWall reports Claude Code's login-wall notice: a capture line whose
// content ends with loginWallSignature and is preceded by nothing or by at
// least two spaces — the right-aligned notice slot. A transcript line that
// merely quotes the phrase inline does not match, so a healthy agent whose
// conversation mentions it is never refused delivery. ANSI escapes are
// stripped first: readiness captures carry them (capture-pane -e). Pure.
func hasLoginWall(capture string) bool {
	for _, line := range strings.Split(ansiEscapeRe.ReplaceAllString(capture, ""), "\n") {
		head, ok := strings.CutSuffix(strings.TrimRight(line, " \t\r"), loginWallSignature)
		if ok && (strings.TrimSpace(head) == "" || strings.HasSuffix(head, "  ")) {
			return true
		}
	}
	return false
}

// readySnippet extracts the trailing fragment of a capture for the ErrNotReady
// and ParkedError messages, rune-bounded. Pure.
func readySnippet(capture string) string {
	runes := []rune(strings.TrimSpace(capture))
	if len(runes) > readySnippetMaxRunes {
		runes = runes[len(runes)-readySnippetMaxRunes:]
	}
	return string(runes)
}
