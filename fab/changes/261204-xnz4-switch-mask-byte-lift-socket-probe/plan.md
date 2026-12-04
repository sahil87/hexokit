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

Same-server browser history moves between tabs with an existing outgoing tty, and same-server jumps to waiting tabs, MUST use the 300 ms grace mask for tty-led destinations. Cold deep links, tmux-driven follows and destinations classified as ungated MUST remain mask-free.

- **GIVEN** a live tty with browser history for another tab on this server
- **WHEN** the user traverses that history while terminal frames are delayed
- **THEN** the alignment select enters the same waiting lifecycle as a click.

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

- [x] T003 Wire overlay confirmation, waiting entry and probe repetition in `app/frontend/src/app.tsx`; update the deadline comment in `app/frontend/src/lib/switch-overlay.ts` and cover lifecycle in `app/frontend/src/app.test.tsx`. <!-- R3 -->
- [x] T004 Render waiting copy, elapsed time and return controls in `app/frontend/src/app.tsx` and `app/frontend/src/globals.css`; test the Back, Esc and palette actions in `app/frontend/src/app.test.tsx`. <!-- R4 -->
- [x] T005 Apply the grace mask to qualifying history and agent jumps in `app/frontend/src/app.tsx`; cover both paths and cold mounts in `app/frontend/src/app.test.tsx`. <!-- R5 -->
- [x] T006 Add the isolated socket proxy and Playwright coverage in `app/frontend/tests/e2e/_switch-network.ts` and `app/frontend/tests/e2e/window-switch-waiting.spec.ts`; run the tests and record `app/frontend/tests/demo/window-switch-waiting.demo.ts` with `just demo window-switch-waiting --before`. <!-- R6 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: A current-epoch terminal receipt clears the gate or mask after POST success or matching state confirmation.
- [ ] A-002 R2: Wake events and switch waits share the fast relay probe and reconnect machinery.
- [ ] A-003 R3: At 5 s a confirmed, unpainted tty switch enters waiting and probes only while waiting.
- [ ] A-004 R4: The visible waiting message and its Back, terminal Esc and palette exits work on supported viewports.
- [ ] A-005 R5: Live history alignment and same-server jumps get the tty grace mask; cold links and tmux follows stay mask-free.
- [ ] A-006 R6: The isolated Playwright checks and all four before/after web recordings exercise the affected workflows.

### Behavioral Correctness

- [ ] A-007 R3: A silent or mismatched select still yields URL ownership according to the original overlay end rules.
- [ ] A-008 R4: Terminal-bound input is blocked throughout waiting, with the existing global and compose paths available.

### Removal Verification

- [ ] A-009 R1: The unconditional deadline teardown has no implementation, call site or test expectation.

### Scenario Coverage

- [ ] A-010 R6: Delayed frames, reconnect repaint, return navigation and browser history are visible under socket impairment.

### Edge Cases & Error Handling

- [ ] A-011 R1: A matching snapshot supports lift even if the POST hangs, including a receipt recorded before confirmation.
- [ ] A-012 R2: Inbound frames cancel the probe and a newly reconnected socket has a full repeat interval before another switch probe.
- [ ] A-013 R3: Route changes, supersession and unmount clear switch waiting timers.
- [ ] A-014 R4: A workspace-origin switch returns to the workspace, and open editors or dialogs retain Esc.

### Code Quality

- [ ] A-015: The implementation follows existing naming, structure, controls and palette patterns.
- [ ] A-016: The gate, receipt filter, socket reconnect and tab navigation use shared code paths.
- [ ] A-017: State and events use typed values and explicit narrowing.
- [ ] A-018: Focused functions and comments express the lifecycle constraints.
- [ ] A-019: Socket timing uses named constants and introduces no state snapshot polling.
- [ ] A-020: Colocated tests, Playwright intent comments and before/after web recordings cover the user-visible behavior.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Elapsed time uses whole seconds with an `s` suffix. | This fits the mobile mask and matches the intake's sample. | S:70 R:95 A:75 D:65 |
| 2 | Confident | A scheduled repeat skips an OPEN socket younger than 5 s and tries again on the next wait tick. | The wait cadence stays fixed and the new socket gets its redraw window. | S:80 R:90 A:75 D:60 |
| 3 | Confident | Cross-group history requests the tab even when it is already active within its group. | Each group has an independent active id and the live terminal must attach to the destination group. Router history events distinguish this path from tmux-driven URL writeback. | S:80 R:85 A:85 D:65 |

3 assumptions (0 certain, 3 confident, 0 tentative).
