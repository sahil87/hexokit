# Intake: Switch mask lifts only on the target tab's bytes; a silent switch probes the terminals socket

**Change**: 261204-xnz4-switch-mask-byte-lift-socket-probe
**Created**: 2026-12-04

## Origin

Conversational — a `/fab-discuss` session, then a promptless `/fab-proceed` dispatch (this intake was written without asking questions; every point the conversation left open is an Assumptions row whose Rationale starts `Deferred — promptless dispatch`).

The user sent a screen recording from the desktop shell on a bad network and said:

> This happens whenever there is bad network (that the primary use case of hexokit - development on the move)

What the recording shows: the user clicks tab `fab-kit` (group `fab_kit`), then `operator` (group `_rk-operator`). The heading, the sidebar highlight, the PANE panel and the tty tile header all switch to the clicked tab and the spinner mask shows. After about 5 s the mask lifts onto the PREVIOUS tab's content (`riff-so-p2`, group `skill-optimization`), frozen — a Codex `Working (49s` counter is identical in frames 6 s apart.

The user's statement of the problem: when a tab doesn't load, HexoKit shows the wrong tab in its place, and the text shown doesn't match the highlight in the left panel; the terminal and the tab go out of sync in other cases too.

The agent traced the mechanism in the code (§ Why) and proposed options. The user approved exactly two decisions — *"go ahead - 1 and 2"*:

1. **The mask lifts only on the target tab's bytes — no deadline lift.** At the 5 s point the mask stays up and changes what it says, to something like "fab-kit — waiting on network" with elapsed time (wording illustrative). Typing stays blocked while it is up; Esc goes back to the previous tab; global chords and the command palette keep working as they do under the mask today.
2. **Use the silence to probe the socket, not the stream.** When a switch has gone silent (the same 5 s point), run the existing 3 s liveness probe on the terminals socket, so a dead socket is found in about 3 s instead of 60 s and the existing reconnect path re-opens the streams.

The daemon's log from the incident is gone (the daemon restarted about an hour later), so the cause is taken from the user's statement (bad network), not from logs.

## Why

**The pain.** On a slow or stalled link, a tab switch ends with the terminal showing the previous tab's screen under the new tab's heading, with input enabled. The user reads the wrong tab as the one they asked for. Keystrokes typed there go to the NEW tab's stream (`adapter.send` → `currentStream.send`, `app/frontend/src/components/terminal-client.tsx:1506`) — a tab the user cannot see. Bad network is the product's primary use case (development on the move), so this is the routine outcome there, not a rare fault.

**Mechanism (verified against the current tree).**

- One xterm instance is shared by every tab on a workspace (the tile grid is keyed by server). A cross-group switch bumps `connectionEpoch` (session-identity watcher, `terminal-client.tsx:1154`), closes the old stream and opens a new one; the old buffer is wiped only by the deferred reset on the new stream's first data chunk (`pendingReset`, armed in `stream.onOpened`, `terminal-client.tsx:1420–1422`). A same-group switch rides the live stream and clears only on the first chunk after the ride (`pendingClearRef`, `terminal-client.tsx:1044`, `1065`). Until the target's first bytes arrive, the buffer is the previous tab's screen.
- The switch overlay (`app/frontend/src/lib/switch-overlay.ts`, wired in `app/frontend/src/app.tsx`) ends on SSE confirmation and never waits on a terminal byte. `settleSwitchPaint` (`app.tsx:2684`) then calls the byte-gated `confirmSwitchArrived()`; with no byte counted it arms a paint-rescue `setTimeout` for the remainder of `CONFIRMATION_WINDOW_MS` (5000 ms, `switch-overlay.ts:23`) that calls `forceSwitchArrived()` (`app.tsx:2692–2695`). The `deadline` end with the target active also calls `forceSwitchArrived()` (`app.tsx:2698–2699`).
- `forceSwitchArrived()` (`app/frontend/src/lib/window-transition.ts:502`) settles the gate and tears the mask down unconditionally. Its stated rationale: "a stuck input-blocking mask is the worst outcome the design forbids".
- A tab switch uses three independent connections — the `selectWindow` POST, the state socket (`/ws/state`) and the terminals socket (`/ws/terminals`). On a lossy link they stall independently. The small state-socket confirmation arriving while the multi-KB redraw on the terminals socket has not is the routine bad-network outcome. At 5 s the mask is then lifted onto the previous tab's stale buffer.
- `RelayMux` (`app/frontend/src/lib/relay-mux.ts`) detects a black-holed OPEN socket only by the heartbeat ladder (`HEARTBEAT_INTERVAL_MS` 30 s, `LIVENESS_TIMEOUT_MS` 60 s, `relay-mux.ts:99–100`). The fast probe — `handleWake()` (`relay-mux.ts:493`): send a ping with a `WAKE_PROBE_TIMEOUT_MS` = 3 s deadline, any inbound frame cancels it, silence calls `forceClose()` into the reconnect path (which re-issues `open` for every live stream with its current opts); a pending reconnect timer fires at once with backoff reset — runs only on `visibilitychange→visible`, `online` and `pageshow`. A switch that goes silent does not trigger it.

**If we don't fix it.** Every switch on a stalled link ends with wrong content under a correct heading and typing into an unseen tab. A dead terminals socket stays undetected for up to 60 s while the user stares at a frozen screen.

**Why this approach.** The existing rule is "the mask must come down at 5 s". It is replaced by "the spinner must not run forever without saying why and without an exit". The mask is the only thing that keeps the stale buffer hidden and typing blocked, so it stays until the target's bytes arrive; at 5 s it says what it is waiting on and offers a way back. The silence is also the best available signal that the terminals socket may be dead, so it triggers the cheap probe the code already has.

Alternatives rejected in the conversation:

- **Re-open the stream once at the deadline ("retry once").** On a slow link it discards the redraw already in flight and starts a fresh attach, making the wait longer.
- **A Retry / Back prompt at 5 s.** On the move it would appear on most switches.
- **Wipe the buffer at lift and print `[tab not responding]`.** Honest about content, but leaves typing going into a tab the user can't see.

This change supersedes the Design Decision "SSE confirmation is byte-gated for paint; the deadline rescue is not" (`docs/memory/run-kit/ui/terminal.md`): the byte gate stays, the unconditional deadline rescue goes.

## What Changes

Frontend only (`app/frontend/`). No backend, API or wire-protocol change — the daemon already answers the id-less `{op:"ping"}` on `/ws/terminals`.

### 1. The 5 s point no longer lifts the mask

The switch overlay itself is unchanged: it still ends on SSE confirm, the first post-settle snapshot, a mismatched 200, rejection, or the `CONFIRMATION_WINDOW_MS` deadline, and the URL writeback still follows tmux. Only the paint action taken at the 5 s point changes.

| State at 5 s from switch start (tty target) | Today | After |
|---|---|---|
| Overlay ended `confirm` earlier; no target byte counted; mask up | paint-rescue timer → `forceSwitchArrived()` → mask lifts onto the stale buffer | mask stays up and enters the **waiting** state (§2); the socket probe starts (§4) |
| Overlay ends `deadline` with the target SSE-active; no byte counted | `forceSwitchArrived()` | same as the row above |
| Overlay ends `deadline` with the target NOT active (no confirmation) | `abandonSwitchFeedback()`; URL follows the held snapshot; silent | unchanged |
| Overlay ended `rejected` / `post-mismatch` / `post-settle-snapshot` (another window won) | `abandonSwitchFeedback()` | unchanged |
| A target byte was counted before 5 s | mask already lifted | unchanged |

`forceSwitchArrived()` loses both production callers and is removed (with its unit tests rewritten for the new behaviour). The comment on `CONFIRMATION_WINDOW_MS` ("Hard cap on how long a switch overlay (and its paint mask) may live") is corrected: it caps the overlay only.

Illustrative shape of the `settleSwitchPaint` change (the plan decides names):

```ts
if (ended === "confirm") {
  confirmSwitchArrived();                 // byte-gated, as today
  if (hasCountedIncomingBytes()) return;
  // was: setTimeout(remaining) → forceSwitchArrived()
  paintRescueTimerRef.current = setTimeout(() => {
    paintRescueTimerRef.current = null;
    enterSwitchWaiting();                 // mask stays; copy changes; probe fires
  }, remaining);
  return;
}
if (ended === "deadline" && activeWindowRef.current?.windowId === windowId) {
  enterSwitchWaiting();                   // was: forceSwitchArrived()
} else {
  abandonSwitchFeedback();                // unchanged
}
```

### 2. The waiting state of the mask

The pure mask state machine in `window-transition.ts` gains a waiting state. Illustrative:

```ts
export type MaskState = "idle" | "masked" | "waiting";
/** The 5 s point passed with the mask up and no counted target byte:
 *  keep the mask, change what it says. No-op unless the mask is up. */
export function markSwitchWaiting(): void;
```

- **Entry**: only from `"masked"`, at the 5 s point, when no target byte has been counted. A no-op when the mask is not up (a web/code target never masks; an unmasked switch path has no mask).
- **Exit**: every existing teardown clears it exactly as it clears `"masked"` — the filtered first-write lift (`notifyFirstWrite` → `tearDownMask`), `abandonSwitchFeedback()` (rejection, another window won, route leave, `$server` change, unmount), and a fresh switch (`beginSwitch`'s bare `tearDownMask()`, `beginWindowSwitchGate`, `armGraceMask`).
- **What it shows** (`app.tsx`, the `.rk-window-switch-mask` element at `app.tsx:6031`, CSS in `app/frontend/src/globals.css:998`): the mask stays a FULL cover. The spinner stays. A text line names the target tab and says why it is waiting, with elapsed time, for example:

  ```
  fab-kit — waiting on network · 12s
  [ Back to riff-so-p2 ]      esc
  ```

  The wording is illustrative (user's words: "something like 'fab-kit — waiting on network' with elapsed time"). The elapsed time counts from the click (`switchStartedAtRef`) and ticks once a second while the waiting state is up. The tab name comes from the sessions snapshot for the overlay's window id; with no name resolved the line drops the name. The copy must fit a 375 px viewport.
- **Before 5 s** nothing changes: spinner only, `aria-label="Switching tab"`.
- **Accessibility**: the mask keeps `role="status"` / `aria-live="polite"`. The waiting phrase is announced once; the ticking counter must not re-announce every second. Under `prefers-reduced-motion` the mask and its text still show.
- **Input while waiting**: unchanged from the mask today, apart from the Back button (§3). Pointer input on the terminal surface is swallowed by the mask; the capture-phase `onKeyDownCapture` on the terminal surface (`app.tsx:6014`) drops terminal-bound keys; the keys `isMaskExemptKey` exempts (`window-transition.ts:651` — meta chords except Cmd+V, Ctrl+K, Shift+Ctrl+B, every registry chord the terminal refuses) pass through, so the command palette, tab-cycle chords and the sidebar keep working. Sends from the compose strip and the bottom bar are not blocked by the mask today and stay that way (they are addressed to the heading's tab).

### 3. The exit: a Back button and Esc go back to the previous tab

- While the mask is in the waiting state it shows a visible **Back button** (`Back to {previous tab}`), usable by pointer and touch and focusable by keyboard. `Escape` pressed with focus in the terminal surface does the same thing instead of passing through. It must not take `Escape` from an open palette, dialog or inline editor. <!-- clarified: the waiting mask carries a visible Back button; Esc is its keyboard equivalent -->
- "Previous tab" is the tab the URL showed when the switch began (the outgoing window). Going back is an ordinary UI switch to it through `navigateToWindow` — a fresh overlay, a fresh `selectWindow` POST, a fresh mask subject to the same rule. On a dead link the go-back will itself reach the waiting state; it does not show the previous tab's old screen unmasked.
- When the switch began from a route with no tab in view (a click from the `/$server` workspace overview), the Back button and Esc return to that overview, and the button's label says so.
- Before the 5 s point there is no Back button and `Escape` behaves as it does today (exempt from the swallow).
- **Command palette (Constitution V)**: the same action is registered in the palette, present only while the waiting state is up — for example `Tab: Stop waiting — back to {previous tab}`. No registry chord is added; `Escape` is a contextual key, and the palette entry is the registered path.
- The Back button is the one control on the mask and shows on every pointer type; it meets the coarse-pointer touch-target size used elsewhere (`coarse:` variant) and fits a 375 px viewport. The `esc` hint beside it is keyboard copy and is hidden on coarse pointers. This is an exit from a wait that has already passed 5 s, not the Retry / Back prompt rejected in the discussion: it offers no retry and the wait continues untouched if it is ignored.

### 4. A silent switch probes the terminals socket

- `RelayMux` exposes the wake-probe behaviour to a non-wake caller: a public method (illustrative name `probeLiveness()`) with exactly `handleWake()`'s logic — no-op with zero live streams or when permanently closed; a pending reconnect timer fires at once with backoff reset to `RECONNECT_BASE_MS`; an OPEN socket with no probe pending gets a ping and a `WAKE_PROBE_TIMEOUT_MS` (3 s) deadline that any inbound frame cancels and silence turns into `forceClose()`. `handleWake()` keeps its three event triggers and shares the implementation.
- `app.tsx` calls it when the mask enters the waiting state and again every 5 s for as long as the mask stays in the waiting state; the repeat stops with the waiting state (lift, abandon, fresh switch, unmount). <!-- clarified: the probe repeats every 5 s while waiting, not once -->
- A repeat round changes nothing while a probe is already pending or the socket is not OPEN (the guards `handleWake()` already has). The plan must keep a repeat from cutting short a socket that has just reconnected — a fresh socket gets a full interval before it is probed — because a probe that closes a slow-but-alive socket discards the redraw in flight.
- Outcomes: a live socket answers within 3 s and nothing else happens — the wait continues and the next round probes again. A dead socket is closed at about 8 s from the click; the existing reconnect path re-issues `open` for every live stream; the fresh attach's first data frame resets the buffer and lifts the mask through the normal first-write path.
- The switch code never closes or re-opens a stream (the rejected "retry once").
- `/ws/state` is not probed by this change.

### 5. The lift must work when the `selectWindow` POST never settles

The byte-driven lift is filtered by `liftAccepting` (`window-transition.ts:382`), opened only when the switch's POST resolves (`openForNotify` / `openForLift`). `selectWindow` has no client fetch timeout (`app/frontend/src/api/client.ts:1112`). With the deadline lift removed, a hung POST plus an SSE-confirmed target would leave the mask with no lift path. The requirement from the conversation is only: **the mask must lift when the target's bytes arrive.**

Default taken: an SSE confirmation of the overlay's target also opens lift acceptance for the current switch epoch, and counts a receipt recorded while acceptance was closed (`inFlightNotifyEpoch`), exactly as a POST resolution does — SSE reporting the target active proves the same fact the filter waits for (tmux ran the select). A still-pending first-write gate is opened the same way. No fetch timeout is added to `selectWindow`.

"The target tab's bytes" keeps its existing meaning: a data frame received by the route's `switchReceiptSource` terminal and counted for the current switch epoch once tmux is known to have run the select.

### 6. Unchanged

- `FIRST_WRITE_TIMEOUT_MS = 300`, the first-write gate, the grace mask and the slide (earned-signal) machinery.
- The switch overlay's end conditions, `CONFIRMATION_WINDOW_MS = 5000`, the URL writeback, the rejection toast.
- The heartbeat ladder (30 s / 60 s / 90 s) and the three wake-probe triggers.
- A cold page load (a fresh document mounting a fresh connecting pane) arms no mask: there is no previous tab's text to hide.
- Tmux-driven follows (an external `select-window` / `new-window`, where the PTY has already redrawn before the URL follows) arm no mask.

### 6a. Back/forward and jump-to-waiting-tab arm the same mask

<!-- clarified: browser back/forward between tabs and navigateToWaitingTarget's same-server branch are in scope; a cold page load stays unmasked -->

Two UI-initiated switch paths call `beginSwitch` with no grace mask today, so on a slow or stalled link they show the outgoing tab's buffer under the new heading with no spinner at all and input enabled:

| Path | Where | After |
|---|---|---|
| Browser back/forward (and the top-bar history arrows) between two tabs of the app | the mount-alignment effect (`app.tsx:2822`) | arms the grace mask when a terminal for this server is already mounted showing another tab, i.e. the navigation is a tab-to-tab move inside a live page |
| Jump to a waiting tab on the same server | `navigateToWaitingTarget`'s same-server branch (`app.tsx:5028`) | arms the grace mask |

Both then follow the rules above exactly as a sidebar click does: the mask arms at the 300 ms threshold unless bytes arrive first, lifts only on the target tab's bytes, enters the waiting state at 5 s with the Back button and Esc, and starts the probe. A target whose resolved layout is not tty-led still arms no mask (the existing `ungatedIds` classification).

The mount-alignment effect serves cold deep links too; the plan must tell the two apart (a cold load has no mounted terminal holding another tab's text) so a cold load stays unmasked. The existing guard that skips the alignment switch when a click already started an overlay for the same target (`overlayTargets`) stays, so a click is never double-masked.

### 7. Out of scope (discussed, deferred to later changes)

- A link-state indicator on the terminal surface at all times (the tty tile freezes silently when the terminals socket stalls or reconnects; the gui tile already shows "disconnected — reconnecting…").
- Input holding/ordering on a stale surface outside a switch: keystrokes are dropped silently when the socket is not OPEN (`sendData`, `relay-mux.ts:583`), and keystrokes queued on a stalled socket can be overtaken by the tab-switch POST on a different connection. Read from code, not reproduced.
- Keeping each tab's last screen client-side to show "as of N min ago" instead of a spinner.

### 8. Tests and PR evidence

- **Vitest** (colocated): `window-transition.test.ts` — the waiting state (entry only from masked with no counted byte; cleared by first write, abandon and a fresh switch; no deadline lift), the confirm-opened lift with a hung POST, removal of the `forceSwitchArrived` cases. `relay-mux.test.ts` — the public probe (ping + 3 s force-close, inbound cancels, pending reconnect fires at once, zero-stream no-op). `app.test.tsx` — the wiring: confirm with no byte keeps the mask past 5 s with the waiting copy and calls the probe; a late byte lifts it; the Back button, Esc and the palette action switch back; the probe repeats every 5 s while waiting and stops on lift; a hung POST plus confirm plus bytes lifts; a back/forward tab move and a jump-to-waiting-tab arm the mask while a cold mount does not.
- **Playwright e2e** (`app/frontend/tests/e2e/`, via `just test-e2e` / `just pw`, each `test()` with a Proves/Steps JSDoc): a switch whose `/ws/terminals` inbound frames are held shows the waiting mask past 5 s and lifts when frames are released; the same holds for a browser back/forward move between two tabs; the Back button returns to the previous tab on a touch viewport. `window-switch-transition.spec.ts`'s "mask is not left stuck" assertions stay valid (bytes arrive there).
- **PR evidence (Constitution § PR Evidence)**: before/after recordings with `just demo <name> --before`, desktop and mobile viewports, on the throwaway rig. The reproduction needs `/ws/terminals` inbound frames stalled while `/ws/state` keeps flowing — a `page.routeWebSocket(/\/ws\/terminals/, …)` handler that proxies to the real rig socket (`connectToServer()`) and holds or drops server→page frames on demand, leaving `/ws/state` and the `select` POST untouched. Scenarios: (a) slow link — frames held past 5 s then released; (b) dead socket — frames dropped, the probe closes the socket, the reconnect repaints; (c) the Back button (mobile viewport) and Esc (desktop viewport); (d) a browser back/forward move between two tabs with frames held. Cover a cross-group switch (stream re-open, the recorded case). A shell-lane recording is required only if the diff ends up touching `app/desktop/src/` or a shell-only SPA path; the planned diff does not.

## Affected Memory

- `run-kit/ui/terminal`: (modify) § Window-Switch Slide Transition → Confirmation-gated motion — the signal table gains the waiting state; the `settleSwitchPaint` / `forceSwitchArrived` text, the "for up to the 5s overlay deadline" input-block wording, the Esc exit and the Tests paragraph. § Terminal Relay (frontend) — the probe's public entry point. § Design Decisions — "SSE confirmation is byte-gated for paint; the deadline rescue is not" is rewritten (no deadline rescue; the mask lifts only on bytes; confirm also opens the lift); "Window-switch feedback stays optimistic" gains the waiting signal.
- `run-kit/api-and-sockets`: (modify) § Client heartbeat + wake probes (both sockets) — the mux probe gains a second caller (a silent tab switch) beside the three wake events; the Design Decision on heartbeat + wake probes notes it.
- `run-kit/ui/keyboard-and-palette`: (modify) the waiting-state go-back palette action, the contextual `Escape` and the mask's Back button.
- `run-kit/ui/routes-and-shell`: (modify) § URL as Resumable Bookmark — the sentence pointing at paint feedback, and the mount-alignment / jump-to-waiting-tab text that says those paths arm no grace mask; the overlay end conditions themselves do not change.
- `run-kit/ui/dialogs-and-state`: (modify) § Design Decisions → "Window-switch feedback stays optimistic" — the duplicate summary of the pending mask, if it needs the waiting state mentioned.

## Impact

- `app/frontend/src/lib/window-transition.ts` (+ `.test.ts`) — mask state machine: waiting state, confirm-opened lift, `forceSwitchArrived` removed.
- `app/frontend/src/lib/relay-mux.ts` (+ `.test.ts`) — public probe method sharing `handleWake`'s logic.
- `app/frontend/src/app.tsx` (+ `app.test.tsx`) — `settleSwitchPaint`, the paint-rescue timer, the mask render and copy, the elapsed tick, the Back button, the Esc handler in the terminal-surface key capture, the previous-tab capture at switch start, the palette action, the repeating probe call, and the grace mask on the mount-alignment (tab-to-tab only) and jump-to-waiting-tab paths.
- `app/frontend/src/lib/switch-overlay.ts` — comment only.
- `app/frontend/src/globals.css` — `.rk-window-switch-mask` layout for the text lines (base rule stays before the reduced-motion block).
- Palette action module under `app/frontend/src/lib/palette/` (or inline in `app.tsx`, matching how neighbouring `Tab:` actions are built).
- `app/frontend/tests/e2e/` — new spec; `app/frontend/tests/demo/` — new demo spec.
- No Go, API, desktop-shell (`app/desktop/src/`) or tmux change. No new dependency.
- Behaviour risk: a mask that can now stay up indefinitely on a dead link. Its exits are bytes, the Back button / Esc / the palette action, any other navigation, and the probe-driven reconnect. Second risk: a mask on back/forward that fires on a cold load would add a spinner where none is needed.

## Open Questions

- **"Previous tab" after a chain.** A → B (waiting) → C (waiting) → Back: to B (the outgoing URL tab, which never painted) or to A (the last tab that did)? Default taken: the outgoing URL tab (assumption 15).
- **Elapsed format.** `12s` vs `0:12`; set at implementation.
- **Late confirmation after an unconfirmed deadline.** An SSE confirmation that lands after the switch was abandoned at 5 s moves the URL to the target with no mask (a tmux-driven follow). Left to the deferred link-state / input-ordering work.

## Clarifications

### Session 2026-12-04

| # | Action | Detail |
|---|--------|--------|
| 10 | Confirmed | — |
| 11 | Confirmed | — |
| 12 | Confirmed | — |
| 13 | Changed | "Repeat every 5 s while the mask is still waiting" |
| 14 | Confirmed | — |
| 16 | Confirmed | — |
| 17 | Confirmed | — |
| 18 | Changed | "Add a Back button on the waiting mask; Esc does the same on a keyboard" |
| 19 | Changed | "Include browser back/forward and jump-to-waiting-tab; a cold page load stays unmasked" |
| 20 | Confirmed | — |

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The mask lifts only on the target tab's bytes. The 5 s paint rescue and the deadline-with-target-active lift are removed; `forceSwitchArrived()` is deleted | Discussed — user approved decision 1 ("go ahead - 1 and 2"); mechanism verified at `app.tsx:2684–2703`, `window-transition.ts:502` | S:95 R:75 A:90 D:90 |
| 2 | Certain | At the 5 s point the mask stays up and enters a waiting state that names the target tab, says it is waiting on network and shows elapsed time; typing and pointer input stay blocked; global chords and the palette keep working through `isMaskExemptKey` | Discussed — user approved decision 1 with these properties | S:90 R:80 A:85 D:85 |
| 3 | Certain | Esc in the waiting state goes back to the previous tab, and the same action is registered in the command palette | Discussed — user approved; Constitution V requires the palette registration | S:85 R:80 A:85 D:75 |
| 4 | Certain | At the same point the existing 3 s liveness probe runs on `/ws/terminals` through a public `RelayMux` method sharing `handleWake()`'s logic; the switch code never closes or re-opens a stream | Discussed — user approved decision 2; `relay-mux.ts:493` | S:90 R:85 A:90 D:85 |
| 5 | Certain | Rejected: re-opening the stream once at the deadline, a Retry / Back prompt at 5 s, wiping the buffer and printing `[tab not responding]` | Discussed — rejected with reasons (discards the in-flight redraw; appears on most switches on the move; typing still goes to an unseen tab) | S:95 R:85 A:90 D:95 |
| 6 | Certain | Out of scope: an always-on link-state indicator on the terminal surface, input holding/ordering on a stale surface outside a switch, a client-side last-screen cache | Discussed — deferred to later changes | S:95 R:85 A:90 D:95 |
| 7 | Certain | `FIRST_WRITE_TIMEOUT_MS = 300`, the gate/slide machinery, the switch overlay's end conditions, `CONFIRMATION_WINDOW_MS = 5000` and the URL writeback are unchanged; frontend only, no backend or wire change | Constraint surfaced in discussion; the daemon already answers `{op:"ping"}` on the terminals socket | S:85 R:80 A:90 D:85 |
| 8 | Certain | Vitest + Playwright e2e coverage; before/after `just demo --before` recordings on desktop and mobile viewports with `/ws/terminals` inbound frames stalled while `/ws/state` flows; a shell-lane recording only if a shell-only path is touched | Constitution § PR Evidence and § Test Intent Comments; code-quality.md; the planned diff touches no `app/desktop/src/` or shell-only SPA path | S:85 R:90 A:95 D:85 |
| 9 | Confident | Change type is `fix` | The user reported broken behaviour (wrong tab's content shown under the new heading); the waiting state is the corrected behaviour, not a new capability | S:65 R:95 A:75 D:65 |
| 10 | Certain | Every existing abandonment end keeps tearing the mask down, waiting state included: rejection, another window won, route leave, `$server` change, unmount, a fresh switch | Clarified — user confirmed | S:95 R:80 A:85 D:80 |
| 11 | Confident | The unconfirmed deadline (overlay ends `deadline` with the target not SSE-active) stays an abandonment: mask down, URL follows the held snapshot. The mask is held past 5 s only for a confirmed target | Clarified — user confirmed | S:95 R:80 A:60 D:50 |
| 12 | Confident | Hung POST: an SSE confirmation of the target also opens lift acceptance (epoch-guarded) and counts an in-flight receipt, as a POST resolution does; no fetch timeout is added to `selectWindow`. "Target bytes" keeps the existing post-select filter | Clarified — user confirmed | S:95 R:85 A:75 D:55 |
| 13 | Confident | The probe fires when the mask enters the waiting state and repeats every 5 s for as long as the mask stays in the waiting state | Clarified — user changed to repeat every 5 s while waiting | S:95 R:90 A:60 D:50 |
| 14 | Confident | Copy follows the illustrative form `{tab} — waiting on network` plus elapsed time; the elapsed time is a live counter ticking each second, measured from the click; final wording is set at implementation | Clarified — user confirmed | S:95 R:95 A:65 D:60 |
| 15 | Confident | Go-back is an ordinary `navigateToWindow` switch to the outgoing URL tab captured at switch start — a fresh overlay and mask under the same rule — not `history.back()` | One explicit switch seam keeps go-back identical to a click (same gate, overlay and mask) and does not rewrite browser history; tmux is already on the target, so going back needs its own `selectWindow` | S:60 R:80 A:70 D:60 |
| 16 | Confident | Esc goes back only in the waiting state (from the 5 s point); before that `Escape` keeps today's exempt pass-through | Clarified — user confirmed | S:95 R:90 A:55 D:50 |
| 17 | Confident | With no previous tab (the switch began on the `/$server` workspace overview), Esc returns to that overview | Clarified — user confirmed | S:95 R:90 A:65 D:60 |
| 18 | Confident | The waiting mask shows a visible Back button usable by pointer and touch; Esc does the same on a keyboard, and the `esc` hint is hidden on coarse pointers | Clarified — user changed to add a Back button | S:95 R:90 A:45 D:40 |
| 19 | Confident | Browser back/forward between tabs (the mount-alignment effect, tab-to-tab moves only) and `navigateToWaitingTarget`'s same-server branch arm the same mask and waiting state as a click; a cold page load and tmux-driven follows stay unmasked | Clarified — user changed to include back/forward and jump-to-waiting-tab | S:95 R:60 A:30 D:45 |
| 20 | Confident | Sends from the compose strip and the bottom bar stay unblocked while the mask is up, as today | Clarified — user confirmed | S:95 R:85 A:65 D:55 |

20 assumptions (9 certain, 11 confident, 0 tentative, 0 unresolved).
