# Plan: Keep the tab switch masked until terminal bytes arrive

**Change**: 261204-xnz4-switch-mask-byte-lift-socket-probe
**Intake**: `intake.md`

## Requirements

### Terminal paint and socket recovery

#### R1: Receipt-driven switch feedback

The tty switch gate and grace mask MUST accept receipts once the matching select POST succeeds or the state snapshot confirms the target. Both signals SHALL use the current switch's receipt opener, including any receipt already recorded for that epoch. The existing 300 ms gate and grace timers SHALL retain their timing and settle behavior. An armed mask with no counted receipt SHALL be able to enter a waiting state. A counted receipt, abandonment or a fresh switch MUST clear that state.

- **GIVEN** a tty switch whose POST has not returned
- **WHEN** the target is confirmed by the state snapshot and a terminal receipt has arrived or arrives later
- **THEN** the gate or mask clears through the existing receipt path.

#### R2: Terminals socket liveness probe

The relay mux MUST expose the existing fast socket probe for both wake events and a waiting switch. It SHALL preserve the idle, disconnected and already-probing guards, fast-track a pending reconnect, and close a silent OPEN socket after 3 s. A repeat initiated by a switch MUST give a newly opened socket a full 5 s before probing it.

- **GIVEN** an open relay carrying a live stream
- **WHEN** the probe receives no inbound frame for 3 s
- **THEN** the regular reconnect path reopens the live streams.

### Switch navigation and controls

#### R3: Confirmed switch waiting lifecycle

The URL overlay MUST keep its existing end conditions. With the target confirmed at 5 s and no counted receipt, an armed mask MUST enter waiting, trigger the relay mux probe immediately and repeat at 5 s intervals while waiting. A target outside the overlay, a rejected or mismatched select, an unconfirmed deadline, and route teardown SHALL abandon their paint feedback. The repeat MUST stop when its switch leaves waiting.

- **GIVEN** a confirmed switch with the mask still armed at 5 s
- **WHEN** terminal frames are delayed
- **THEN** the mask continues to cover the terminal until a counted receipt or an exit, with a probe at entry and every 5 s while waiting.

#### R4: Waiting message and return action

The full mask SHALL keep the spinner, show the target name when available and show elapsed seconds since the switch started. It MUST announce the waiting phrase politely once and keep elapsed updates out of the live region. The waiting state SHALL expose a touch-sized Back button, an equivalent terminal-surface Esc action, and a waiting-only palette entry. Returning to the outgoing URL tab MUST use ordinary tab navigation. A switch from the workspace overview SHALL return to that overview. Existing terminal input blocking, exempt global chords and compose/bottom-bar sends MUST retain their behavior. Editors and dialogs SHALL retain Esc.

- **GIVEN** a waiting switch from a tab or the workspace overview
- **WHEN** Back is clicked, Esc is pressed in the terminal, or the waiting palette entry is selected
- **THEN** the app navigates to the recorded origin.

#### R5: Tab history and waiting-agent navigation

Same-server browser history moves between tabs with an existing outgoing tty, and same-server jumps to waiting tabs, MUST use the 300 ms grace mask for destinations the rendered layout marks eligible (R7). Cold deep links, tmux-driven follows and ineligible destinations MUST remain mask-free.

- **GIVEN** a live tty with browser history for another tab on this server
- **WHEN** the user traverses that history while terminal frames are delayed
- **THEN** the alignment select enters the same waiting lifecycle as a click.

#### R7: The rendered destination decides the mask

The rendered destination is the single authority on whether bytes can lift a switch's mask. `SurfaceLayout` — which alone designates the route's receipt-source terminal (`primaryTty` → `TerminalClient` `switchReceiptSource`) — SHALL publish, for the route's `{server, windowId}`, whether the layout it currently renders leads with that local receipt-source tty. `app.tsx` MUST NOT compute this for the mask from layout inputs of its own: the layout, pending-edit and popout re-derivation in `canWaitForBytes` is removed from the mask decision. A click-time estimate MAY still choose whether the view-transition gate awaits a first write, with its existing inputs and timing (R1).

While a switch's paint is unsettled — no counted receipt, not abandoned, not superseded — the latest published value for the switch target decides the mask. Eligible: the mask is up once the 300 ms threshold has passed. Ineligible: no mask, and an armed or waiting mask is torn down without navigating. Until the destination has published, the click-time estimate stands in. A switch whose overlay has ended while the published value is ineligible is settled: a later layout change MUST NOT arm a mask for it. A mask or waiting state MUST NOT exist for a target whose rendered layout has no receipt-source terminal.

A renderer that unmounts withdraws its report. While no renderer has published since, the mask MUST be hidden and the click-time estimate MUST NOT stand in; the switch stays pending, so a renderer that publishes again (a remount, including React's first-mount effect replay in development) restores it. Withdrawal alone never settles a switch. When the route guard stops showing the workspace at the same URL (its waiting or not-found view), the switch MUST be abandoned, so it cannot return with the workspace.

- **GIVEN** a destination whose layout shows only another tab's tty
- **WHEN** the user switches to it with terminal frames delayed
- **THEN** no mask covers it.

- **GIVEN** a tab that popped out its own tty beside a foreign tty, and history for an ordinary local-tty tab
- **WHEN** the user goes Back with redraws held
- **THEN** the destination is masked and enters waiting at 5 s.

- **GIVEN** a web tab with a pending, not-yet-acknowledged edit to Terminal, left for another tty tab
- **WHEN** the user goes Back with redraws held
- **THEN** the destination is masked; with the pending edit reversed (tty to Web) the healthy web pane is not covered.

### Verification

#### R6: Regression coverage and recordings

Playwright MUST cover a delayed cross-group switch, history navigation and the touch Back action using the isolated rig. The before/after demo SHALL exercise delayed terminal frames, a dead socket and reconnect, Back/Esc, and history navigation in desktop and mobile recordings. The recordings MUST use the real rig sockets with selective terminals-frame interception.

- **GIVEN** a healthy state socket and a terminals socket held or dropped by the test proxy
- **WHEN** the user switches tabs
- **THEN** the recordings show the base and implementation under comparable conditions.

### Deprecated Requirements

#### Deadline-driven mask lift

The 5 s overlay deadline bounds URL ownership. The paint mask stays up while a confirmed target has no counted receipt. The unconditional `forceSwitchArrived` path is removed.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add waiting and share epoch-filtered receipt acceptance in `app/frontend/src/lib/window-transition.ts`; update `app/frontend/src/lib/window-transition.test.ts`. <!-- R1 -->
- [x] T002 Expose the mux probe and socket-age guard in `app/frontend/src/lib/relay-mux.ts`; verify socket behavior in `app/frontend/src/lib/relay-mux.test.ts`. <!-- R2 -->

### Phase 3: Integration & Edge Cases

- [x] T003 Wire overlay confirmation, waiting entry and probe repetition in `app/frontend/src/app.tsx`; update the deadline comment in `app/frontend/src/lib/switch-overlay.ts` and cover lifecycle in `app/frontend/src/app.test.tsx`. <!-- R3 --> <!-- rework: (1) a stale earlier switch's callback (app.tsx:2788) calls abandonSwitchFeedback() and tears down a NEWER switch's gate/mask — scope teardown to the switch that owns the gate; (2) app.tsx:2725 arms the mask for a tty-led layout whose only tty is another tab's (no switchReceiptSource), so nothing can ever lift it — arm only when the rendered destination has an eligible receipt source -->
- [x] T004 Render waiting copy, elapsed time and return controls in `app/frontend/src/app.tsx` and `app/frontend/src/globals.css`; test the Back, Esc and palette actions in `app/frontend/src/app.test.tsx`. <!-- R4 -->
- [x] T005 Apply the grace mask to qualifying history and agent jumps in `app/frontend/src/app.tsx`; cover both paths and cold mounts in `app/frontend/src/app.test.tsx`. <!-- R5 --> <!-- rework: navigateToWaitingTarget (app.tsx:5082) arms a grace mask when the waiting agent is in the already-active tab; origin == target, so Back/Esc/palette all no-op at app.tsx:2942 and the mask is stuck — apply the redundant-switch guard before arming feedback --> <!-- rework: cycle 2 — (1) history alignment (app.tsx:2884) decides mask eligibility from reducedLayout.tree while usePoppedSet still holds the OUTGOING window's popped tiles, so Back to an ordinary local-tty tab can be left unmasked; compute eligibility from the destination's popout state before committing alignment, as the click path does; (2) app.tsx:5058 — clicking the only waiting badge from the active operator window's Tasks segment must still clear ?tab= and return to the Terminal segment while the redundant select and mask stay suppressed --> <!-- rework: cycle 3 (revise requirements) — history alignment and the waiting-agent jump take mask eligibility from the rendered destination per R7, not from `canWaitForBytes` -->
- [x] T006 Add the isolated socket proxy and Playwright coverage in `app/frontend/tests/e2e/_switch-network.ts` and `app/frontend/tests/e2e/window-switch-waiting.spec.ts`; run the tests and record `app/frontend/tests/demo/window-switch-waiting.demo.ts` with `just demo window-switch-waiting --before`. <!-- R6 --> <!-- rework: add e2e/unit coverage for the three defects above; slow-link e2e must hold the redraw past the 3 s probe timer and assert mask still up + connection count unchanged before releasing; expectTabPainted must check the visible viewport rows, not the whole buffer -->
- [x] T007 Publish rendered mask eligibility from `app/frontend/src/components/surface-layout.tsx` (the layout it renders leads with the local receipt-source tty) for the route's `{server, windowId}`; consume it in the pure mask state machine in `app/frontend/src/lib/window-transition.ts` (latest value decides while the switch's paint is unsettled; ineligible tears an armed or waiting mask down; no arming after the switch settled) and wire it in `app/frontend/src/app.tsx`, removing the layout/popout re-derivation from the mask decision; cover the state machine in `window-transition.test.ts` and the four R7 scenarios in `app.test.tsx` / `surface-layout` tests. <!-- R7 --> <!-- rework: cycle 4 — the eligibility publisher (surface-layout.tsx:3878) never withdraws its report on unmount; when the route guard removes SurfaceLayout without a server/window change (server-gone → "Workspace not found") the waiting state, its probe repeat and the mask outlive the terminal and return when the workspace does. Retire the departing renderer's report and its paint feedback on unmount, scoped to that renderer so a superseded cleanup cannot clear a newer switch --> <!-- rework: cycle 5 (done inline by the sequencer) — withdrawal on unmount settled the switch, so React Strict Mode's first-mount effect replay cancelled a workspace-origin switch's mask (A-014). Withdrawal now only hides the mask and keeps the switch pending; the route guard abandons the switch when the workspace is no longer shown -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: A current-epoch terminal receipt clears the gate or mask after POST success or matching state confirmation. — The frontend tests covered receipts on both sides of confirmation. Once a receipt counts, `tearDownMask` retires that switch’s feedback, so a delayed waiting callback cannot put the mask back.
- [x] A-002 R2: Wake events and switch waits share the fast relay probe and reconnect machinery. — Wake listeners and the waiting effect call `RelayMux.probeLiveness`. The mux tests verify ping, inbound cancellation, forced close and stream reopen.
- [x] A-003 R3: At 5 s a confirmed, unpainted tty switch enters waiting and probes only while waiting. — The Strict Mode route test showed the mask at 300 ms and the waiting message at 5 s with redraws held. Chromium confirmed that opening the first tty from the workspace overview reaches waiting. The same-URL loss test observed one initial probe and zero repeats after the workspace disappeared.
- [x] A-004 R4: The visible waiting message and its Back, terminal Esc and palette exits work on supported viewports. — The sole waiting badge on the active operator’s desktop Tasks segment switched to Terminal without adding a history entry, issuing a tmux select or arming a mask. The Chromium reproduction and the colocated route test passed. Desktop Esc, touch Back and the palette exit retain their prior verification.
- [x] A-005 R5: Live history alignment and same-server jumps get the tty grace mask; cold links and tmux follows stay mask-free. — Chromium passed both directions of the pending Web/Terminal edit and both popout-history cases. The maintained browser tests passed for ordinary Back/Forward and tmux-driven follows. The app tests passed for same-server waiting jumps and cold deep links.
- [x] A-006 R6: The isolated Playwright checks and all four before/after web recordings exercise the affected workflows. — All eight maintained Chromium checks passed together on the isolated rerun with retries disabled. The current `just demo window-switch-waiting` passed on desktop and mobile using a temporary output directory. The four existing before/after recordings were retained; the base recordings were verified in the earlier review against `6a86aa7c`.
- [x] A-021 R7: Mask eligibility is published by the rendered destination and is the only input to arming or holding the mask; `app.tsx` no longer re-derives layout, pending-edit or popout state for it. — The current renderer’s report controls the mask. The state-machine tests showed that withdrawal hides the mask through the time threshold and that republishing restores the correct masked or waiting state. Chromium verified that the overview switch survives first-mount effect replay and that genuine workspace loss abandons it.

### Behavioral Correctness

- [x] A-007 R3: A silent or mismatched select still yields URL ownership according to the original overlay end rules. — `onSnapshot`, `onPostSettled` and `onDeadline` keep their URL end conditions. The app tests cover mismatch, rejection, snapshot replacement and unconfirmed deadline.
- [x] A-008 R4: Terminal-bound input is blocked throughout waiting, with the existing global and compose paths available. — With a waiting mask mounted, capture blocks terminal keys and preserves the registry exemptions. The compose strip and bottom-bar controls sit outside that capture handler.

### Removal Verification

- [x] A-009 R1: The unconditional deadline teardown has no implementation, call site or test expectation. — `forceSwitchArrived` and its unconditional deadline-release expectations were removed from frontend source and tests.

### Scenario Coverage

- [x] A-010 R6: Delayed frames, reconnect repaint, return navigation and browser history are visible under socket impairment. — The four recordings show the before/after behavior. The demo holds redraws across browser Back, exercises desktop Esc or touch Back, and checks a new socket and the target marker after dropping inbound frames.

### Edge Cases & Error Handling

- [x] A-011 R1: A matching snapshot supports lift even if the POST hangs, including a receipt recorded before confirmation. — The hung-POST app tests exercise a receipt before the confirming snapshot and a receipt after waiting begins.
- [x] A-012 R2: Inbound frames cancel the probe and a newly reconnected socket has a full repeat interval before another switch probe. — The relay tests verify `noteInbound` clears the active probe and a repeat is suppressed until the reopened socket reaches the full interval.
- [x] A-013 R3: Route changes, supersession and unmount clear switch waiting timers. — In isolated Chromium, the workspace disappeared during a confirmed wait at the same URL. The mask became idle, the next 5.2 s produced no repeat probe, and restoring the workspace with redraws held left the mask idle. The route test also advanced 5 s after restoration and observed no further probe.
- [x] A-014 R4: A workspace-origin switch returns to the workspace, and open editors or dialogs retain Esc. — In Chromium, clicking the first tty from the workspace overview with redraws held showed its waiting message. Clicking “Back to workspace overview” restored the original URL and removed the terminal surface. The dialog Esc test also passed.
- [x] A-022 R7: A foreign-tty-only destination is never masked; Back from a tab with its own tty popped out masks an ordinary local-tty destination; a pending edit to Terminal masks and a pending edit to Web does not; a waiting mask drops when the rendered target stops having a receipt source. — Chromium kept the foreign-only tty uncovered and cleared a waiting mask on same-URL workspace loss. Restoring the workspace with redraws held left the mask down. Route tests passed for popout history, pending edits in both directions and removal of the local tty while waiting.

### Code Quality

- [x] A-015: The implementation follows existing naming, structure, controls and palette patterns. — The Back button uses `controlClass`, the status uses the existing spinner, and the waiting action is registered with the route palette.
- [x] A-016: The gate, receipt filter, socket reconnect and tab navigation use shared code paths. — Clicks, history alignment and same-server waiting jumps use the same feedback handle and the renderer’s eligibility report. The click estimate supplies the initial value until the destination publishes. `finishOverlay` and `markWaiting` ignore handles superseded by a newer switch.
- [x] A-017: State and events use typed values and explicit narrowing. — The mask state is a string union, the current paint has a typed owner, and the key handler narrows the event target before checking editor ancestry. `just check` passed.
- [x] A-018: Focused functions and comments express the lifecycle constraints. — The paint-settlement, elapsed-display and mux-probe helpers describe their ownership and timing. `just lint` passed.
- [x] A-019: Socket timing uses named constants and introduces no state snapshot polling. — Named constants set the waiting deadline, elapsed tick, repeat interval and fast probe timeout. Repeats send a relay ping.
- [x] A-020: Colocated tests, Playwright intent comments and before/after web recordings cover the user-visible behavior. — All 6,758 frontend tests and ten isolated Chromium checks passed. The browser run covered the eight maintained checks plus the overview-origin and same-URL workspace-loss regressions, with retries disabled. The four before/after recordings were verified in earlier passes.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Elapsed time uses whole seconds with an `s` suffix. | This fits the mobile mask and matches the intake's sample. | S:70 R:95 A:75 D:65 |
| 2 | Confident | A scheduled repeat skips an OPEN socket younger than 5 s and tries again on the next wait tick. | The wait cadence stays fixed and the new socket gets its redraw window. | S:80 R:90 A:75 D:60 |
| 3 | Confident | Cross-group history requests the tab even when it is already active within its group. | Each group has an independent active id and the live terminal must attach to the destination group. Router history events distinguish this path from tmux-driven URL writeback. | S:80 R:85 A:85 D:65 |
| 4 | Confident | Mask eligibility is observed from the rendered destination (`SurfaceLayout` publishes it) and not predicted in `app.tsx`; the latest published value wins while the switch's paint is unsettled. | Three review passes each found another layout input the `app.tsx` prediction missed (receipt source, popout set, pending edit). The renderer already computes the truth, and with the 5 s forced lift gone a wrong prediction means a stuck or missing mask. | S:70 R:70 A:80 D:65 |

4 assumptions (0 certain, 4 confident, 0 tentative).

## Deletion Candidates

- `app/frontend/src/lib/window-transition.ts:457` — The last external production caller of the exported `tearDownMask` was removed. Keep the internal primitive and consider retiring the test-only export when its remaining direct tests exercise the public lifecycle instead.
- `app/frontend/src/app.tsx:2711` — With the withdrawal callback’s timer cancellation removed, `clearSwitchWaitingTimer` has one caller. Its timer cleanup could live directly in `clearSwitchTimers`.
- `app/frontend/src/lib/window-transition.ts:343` — `finishOverlay()` now checks whether paint is pending. Only tests read `hasCountedIncomingBytes()`; the exported getter and its `bytesCounted` flag can be retired once those tests assert the observable gate and mask behavior.
- `app/frontend/tests/e2e/window-switch-transition.spec.ts:87` — The private marker scan overlaps the new shared paint assertion. One visible-row reader can serve both specs.

## Deferred Findings

- scope — `scripts/test-e2e.sh:417` — The shared e2e and demo harness sets `RK_SERVER_ALLOWLIST`, but the daemon’s tmux control supervisor still watches the caller’s socket directory (`app/backend/internal/tmuxctl/supervisor.go:123`). A previous demo opened control clients on live servers. The Chromium re-review used a private mount over the default socket directory. Isolation within the shared harness remains deferred.
