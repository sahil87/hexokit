package cron

import (
	"context"
	"fmt"
	"strings"
	"time"

	"hexokit/internal/inject"
	"hexokit/internal/tmux"
)

// deliver.go — the injection-engine Deliverer. Delivery goes through the
// shared inject.Engine (never raw send-keys), inheriting the pane-mode guard,
// sanitized buffer paste, novelty echo probe, and submit verification.

const maxEventLinePRs = 20

// Text renders the payload shared by both cron delivery paths.
func (f Fire) Text() string {
	if f.Event == nil {
		return f.Entry.Payload
	}
	ev := f.Event
	prs := "none"
	if len(ev.PRs) > 0 {
		prs = strings.Join(ev.PRs[:min(len(ev.PRs), maxEventLinePRs)], ",")
	}
	line := fmt.Sprintf("[rk event] %s server=%s group=%s items=%d prs=%s", ev.Kind, f.Server, ev.Group, ev.Items, prs)
	if omitted := len(ev.PRs) - maxEventLinePRs; omitted > 0 {
		line += fmt.Sprintf(" prs_omitted=%d", omitted)
	}
	return f.Entry.Payload + "\n\n" + line
}

// cronSendBuffer is this client's named paste buffer — per-client buffer names
// keep concurrent deliveries on separate engines from interleaving (the
// agent-send precedent is rk-agent-send).
const cronSendBuffer = "rk-cron-send"

// cronInjectTmux is the engine's inject.Tmux substrate: the name-parameterized
// buffer primitives of internal/tmux, addressed by the fire's stamped server.
// It mirrors the riff delivery adapter; cmd packages cannot be imported from
// here.
type cronInjectTmux struct{}

func (cronInjectTmux) ClearPaneMode(ctx context.Context, paneID, server string) error {
	return tmux.ClearPaneModeCtx(ctx, paneID, server)
}
func (cronInjectTmux) CapturePane(ctx context.Context, paneID string, lines int, server string) (tmux.PaneCapture, error) {
	return tmux.CapturePaneInputCtx(ctx, paneID, lines, server)
}
func (cronInjectTmux) PaneAgentState(ctx context.Context, paneID, server string) (tmux.AgentState, error) {
	return tmux.PaneAgentState(ctx, paneID, server)
}
func (cronInjectTmux) SetBuffer(ctx context.Context, name, text, server string) error {
	return tmux.SetBufferCtx(ctx, name, text, server)
}
func (cronInjectTmux) PasteBuffer(ctx context.Context, name, paneID, server string) error {
	return tmux.PasteBufferCtx(ctx, name, paneID, server)
}
func (cronInjectTmux) PasteBufferRaw(ctx context.Context, name, paneID, server string) error {
	return tmux.PasteBufferRawCtx(ctx, name, paneID, server)
}
func (cronInjectTmux) SendEnter(ctx context.Context, paneID, server string) error {
	return tmux.SendEnterToPaneCtx(ctx, paneID, server)
}
func (cronInjectTmux) SendKeys(ctx context.Context, paneID, server string, keys ...string) error {
	return tmux.SendKeysToPane(ctx, paneID, server, keys...)
}
func (cronInjectTmux) PaneSize(ctx context.Context, paneID, server string) (int, int, error) {
	return tmux.PaneSizeCtx(ctx, paneID, server)
}

// EngineDeliverer is the production Deliverer: it types the fire's payload
// into the resolved pane through the injection engine. The readState, now, and
// send seams exist so tests run without a live tmux.
type EngineDeliverer struct {
	engine *inject.Engine
	// readState reads the target pane's agent state at delivery time (fresher
	// than the eval-time facts) for the when-idle and skip-if-busy gates.
	readState func(ctx context.Context, paneID, server string) (tmux.AgentState, error)
	// now is the hold-bound clock.
	now  func() time.Time
	send func(ctx context.Context, t inject.Tmux, server, paneID, text string, opts inject.SendOpts) error
}

// NewEngineDeliverer returns the deliverer on its own engine (buffer
// rk-cron-send) over the real tmux primitives.
func NewEngineDeliverer() *EngineDeliverer {
	engine := inject.NewEngine(cronSendBuffer)
	return &EngineDeliverer{
		engine:    engine,
		readState: tmux.PaneAgentState,
		now:       time.Now,
		send:      engine.Send,
	}
}

// Deliver sends one due fire under the entry's delivery policy:
//
//   - immediate (or "") sends now.
//   - when-idle gates on the pane's agent-state read at delivery time: active
//     or waiting (the operator request-lane busy predicate) holds the fire —
//     outcome held-busy with Held set, which the tick never logs, so the hold
//     is realized as cross-tick retry. The hold is bounded: past
//     DefaultHoldWindow from the fire's DueAt the outcome is held-expired
//     with Held UNSET — a logged disposition that advances the anchor and
//     drops the fire (the next due period fires normally). The bound never
//     force-delivers into a busy pane; catch-up late fires carry DueAt = now
//     and so never expire.
//   - skip-if-busy reads the same state once at due time and drops a
//     busy-pane fire — outcome skipped-busy with Held UNSET, logged so the
//     anchor advances and the next attempt is the next due period. No hold
//     bound applies: DefaultHoldWindow is never consulted for this policy.
//
// Idle and unknown states reach the engine. A composer hold follows the
// bounded hold policy (or skips for skip-if-busy). A state-read error is `failed: agent-state read: …`; a
// send error is `failed: <detail>` — logged failures advance the anchor, so
// the retry lands next due period, not next tick.
func (d *EngineDeliverer) Deliver(ctx context.Context, fire Fire) Outcome {
	server := fire.TargetServer()
	if fire.Entry.Deliver == DeliverWhenIdle || fire.Entry.Deliver == DeliverSkipIfBusy {
		state, err := d.readState(ctx, fire.PaneID, server)
		if err != nil {
			return Outcome{Status: "failed", Detail: "agent-state read: " + err.Error()}
		}
		if state == tmux.AgentStateActive || state == tmux.AgentStateWaiting {
			return BlockedDelivery(fire, d.now(), state.String())
		}
	}
	if err := d.send(ctx, cronInjectTmux{}, server, fire.PaneID, inject.Sanitize(fire.Text()), inject.SendOpts{Submit: true, Unattended: true}); err != nil {
		if inject.IsComposerHold(err) {
			return BlockedDelivery(fire, d.now(), err.Error())
		}
		return Outcome{Status: "failed", Detail: err.Error()}
	}
	return Outcome{Status: "delivered"}
}

// BlockedDelivery applies the fire's skip or bounded hold policy when nothing
// was pasted. The next tick retries a held fire without advancing its anchor.
func BlockedDelivery(fire Fire, now time.Time, detail string) Outcome {
	switch {
	case fire.Entry.Deliver == DeliverSkipIfBusy:
		return Outcome{Status: "skipped-busy", Detail: detail}
	case now.Sub(fire.DueAt) > DefaultHoldWindow:
		return Outcome{Status: "held-expired", Detail: detail}
	default:
		return Outcome{Status: "held-busy", Detail: detail, Held: true}
	}
}
