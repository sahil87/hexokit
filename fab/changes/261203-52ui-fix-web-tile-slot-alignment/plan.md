# Plan: Fix Web Tile Slot Alignment

**Change**: 261203-52ui-fix-web-tile-slot-alignment
**Intake**: `intake.md`

## Requirements

Theme: the web tile's page stays aligned with the slot its chrome draws for it. The intake's D1–D9 are decided and are not re-opened here; line references are from the intake-time read and may have drifted by a few lines.

### Web tile chrome: load progress line

#### R1: The progress line has no layout footprint
The web tile's load progress line (`.rk-web-progress`, `data-testid="web-load-progress"`) MUST NOT change the position or size of the frame area (`data-testid="web-zoom-frame-wrapper"`) when it mounts or unmounts, on either engine.

- **GIVEN** a web tile whose active frame is loaded
- **WHEN** the active frame starts loading and the progress line mounts
- **THEN** the frame wrapper's bounding box is identical to the box before the line mounted
- **AND** it is identical again after the line unmounts

#### R2: The line is painted above the frame area, never over it
The line MUST be painted on the 2px immediately above the frame area — the bottom edge of the chrome row directly above the content (the URL row, or the find bar when it is open) — and MUST NOT overlap the frame area, extend outside the tile, or intercept pointer events. One placement serves both engines.

- **GIVEN** the desktop shell, where the native guest is composited above the DOM across the frame-wrapper rect
- **WHEN** a page loads
- **THEN** the progress line's painted rect lies entirely above the frame wrapper's top edge and within the tile
- **AND** with the find bar open, the line sits on the find bar's bottom edge instead of the URL row's

#### R3: Presence, look and reduced-motion form are unchanged
The element's presence MUST remain the loading state (rendered only while the ACTIVE frame loads, never during onboarding); the 2px accent-green indeterminate sweep (`rk-web-progress-sweep`, 38% bar, 1.15 s) and the reduced-motion static form (no animation, full width, opacity 0.35) MUST be kept. The `rk-web-progress-sweep` keyframes name MUST stay (the tty progress line reuses it).

- **GIVEN** `prefers-reduced-motion: reduce`
- **WHEN** the active frame is loading
- **THEN** a static dim full-width 2px line is shown in the same position

### Desktop shell: guest loading relay

#### R4: Same-document navigations are not relayed as loads
For a fragment or History-API (same-document) navigation of a guest, the shell MUST relay neither `loading: true` nor `loading: false` on `web:event`. The `url` relay on `did-navigate-in-page` MUST stay unchanged.

- **GIVEN** a guest showing a page with a find query entered in the tile's find bar
- **WHEN** the page sets `location.hash` and calls `history.pushState`
- **THEN** no `loading` event reaches the SPA, no `web-load-progress` element appears, no tab spinner appears, the guest view's bounds do not change, and the find query is still present
- **AND** the address bar tracks the new URL

#### R5: The loading relay stays paired
From the SPA's point of view `loading` MUST stay paired: a suppressed start suppresses its matching stop; a real cross-document load always yields `true` then `false`, including when it begins while a suppressed same-document loading period is still open; and the adoption replay MUST report the state the relay would have left, never a raw `isLoading()` that is true only because of a same-document navigation.

- **GIVEN** a guest that has just performed a same-document navigation
- **WHEN** a real cross-document navigation follows (before or after the suppressed period ends)
- **THEN** the SPA receives `loading: true` and later `loading: false`, and the progress line shows and then clears

#### R6: The detection mechanism is demonstrated, not assumed
The way main tells a same-document load from a cross-document one MUST be chosen from observed Electron behaviour in the shell e2e lane (candidates: `did-start-navigation` details `isSameDocument`/`isMainFrame`; `isLoadingMainFrame()` sampled at `did-start-loading`). The decision logic MUST live in an electron-free pure function with `node:test` coverage. Subframe cross-document loads SHOULD keep today's behaviour; if the chosen mechanism cannot preserve it, the plan's Notes MUST say so.

- **GIVEN** the unfixed tree
- **WHEN** the probe spec drives fragment and `pushState` updates in a guest
- **THEN** the observed event sequence (which loading/navigation events fire, in what order) is recorded in this plan's Notes before the relay is changed

### Desktop shell: guest bounds under app zoom

#### R7: The app-zoom offset is reproduced before it is fixed
The Part 2 defect MUST be reproduced in the shell e2e lane on the unfixed tree before any bounds code changes. If it does not reproduce, R8–R10 are NOT implemented, their tasks are marked N/A with the observation, and the result is reported.

- **GIVEN** the unfixed tree and a host view at zoom level 0.5 (and at −0.5)
- **WHEN** a web tab's guest is placed
- **THEN** the measured difference between the guest's bounds and the placeholder rect scaled by the host zoom factor is recorded in this plan's Notes

#### R8: Guest bounds match the placeholder at any host zoom factor
The SPA MUST keep sending the placeholder rect in CSS px of the sender host view. Main MUST convert to DIP with the owning host webContents' zoom factor (`dip = css × factor`) at every site that applies bounds (the `web:bounds` handler, the host attach plan, adoption, `web:visible {true}`), rounding once after scaling.

- **GIVEN** a host view at zoom level 0.5, −0.5, or 0
- **WHEN** a guest is placed, hidden and re-shown, or its host is detached and re-attached
- **THEN** the guest's bounds equal the placeholder rect times the host zoom factor within 1 px on every edge

#### R9: A host zoom change re-places guests
When a host view's zoom changes, every mounted, visible guest of an attached host whose factor may have changed MUST end correctly placed without waiting for an unrelated resize, and without depending on the SPA re-sending bounds.

- **GIVEN** a visible guest at host zoom level 0
- **WHEN** the host zoom is changed to 0.5 and then back to Actual Size
- **THEN** after each change the guest's bounds match the placeholder rect times the current factor within 1 px

#### R10: Existing bounds rules and the unit contract stay coherent
Bounds MUST still park while a guest is hidden or its host is detached, painting MUST still be gated on `isGuestHostAttached`, and the host-view-fills-content identity (no offset) is unchanged. Guest content zoom (`web:zoom`) MUST NOT change. Comments that describe the rect as "DIP … applied verbatim" MUST state the new unit contract.

- **GIVEN** a hidden guest
- **WHEN** `web:bounds` arrives
- **THEN** the rect is recorded and the guest stays hidden (`getVisible() === false`)

### Verification and evidence

#### R11: Tests cover both parts through the project's lanes
New and changed behaviour MUST be covered by: a Vitest chrome test (R1/R3 structure), a web-lane Playwright e2e (R1 geometry), shell-lane e2e specs (R4/R5 and R7–R9), and `node:test` unit tests for the extracted pure functions. Every Playwright `test()` carries the **Proves:** / **Steps:** JSDoc block and each spec file its shared-setup header (Constitution § Test Intent Comments). Tests run through `just` recipes; the desktop unit tests run as CI runs them (`cd app/desktop && pnpm run compile && pnpm test`).

- **GIVEN** the finished change
- **WHEN** `just test-frontend`, the targeted web e2e, `just test-desktop-e2e`, and the desktop unit tests run
- **THEN** they pass

#### R12: PR evidence is recordable
Demo specs MUST exist so `just demo <name> --before` produces before/after recordings for the web lane (desktop and mobile) and the shell lane, covering the Part 1 jump and — when R7 reproduced — the Part 2 offset. Recordings are never committed.

- **GIVEN** the demo specs
- **WHEN** `just demo <name> --before` runs
- **THEN** before/after files land under `.demo/` and their paths are recorded in this plan's Notes for the ship stage

### Non-Goals

- Older installed shells that still over-report loads — the spinner flash and find reset remain there until the shell updates; no SPA-side heuristic.
- The iframe engine's `navigate()` setting `loading` before a possibly same-document history traversal — follow-up only.
- Any redesign of the progress line's look, the tab spinner, or the tty tile's progress line.
- Guest content following host app zoom — follow-up question only.
- An offset observed at 100% app zoom — a different defect, not addressed and not claimed fixed.
- A `just` recipe for the desktop unit tests.

### Design Decisions

#### Web progress line is a zero-footprint line above the frame
**Decision**: `.rk-web-progress` becomes a zero-height in-flow anchor at its current DOM position with an absolutely positioned 2px track growing upward from it, `pointer-events: none`.
**Why**: Any layout height shifts the frame area on every loading edge, and in the shell that shift physically moves the native guest view; the line cannot overlay the frame because the native guest is composited above the DOM.
**Rejected**: The in-flow 2px strip (the cause of the jump); an overlay on the frame's top edge, the tty tile's form (hidden behind the native guest); a permanently reserved 2px row (burns 2px on every idle tile).
*Introduced by*: 261203-52ui-fix-web-tile-slot-alignment

#### Guest bounds are converted from CSS px to DIP in main
**Decision**: The SPA sends CSS px; main stores CSS px on the registry entry and scales by the owning host webContents' zoom factor at every apply site, and re-applies on a host zoom change.
**Why**: Main is the only place the host zoom factor is known authoritatively; storing CSS px makes show, attach and adopt correct without an SPA round-trip, and the SPA's dedupe means main cannot rely on a re-send.
**Rejected**: SPA-side scaling from `devicePixelRatio` (conflates display scale with zoom); storing DIP and re-requesting from the SPA on zoom change (an extra round-trip and a window of wrong placement).
*Introduced by*: 261203-52ui-fix-web-tile-slot-alignment

## Tasks

### Phase 1: Setup

- [x] T001 Prepare the worktree for all lanes: run `just setup` if `app/frontend/node_modules` is absent, and make sure `app/desktop` dependencies are installed and compile (`cd app/desktop && pnpm run compile`). Read `scripts/test-desktop-e2e.sh`, `app/desktop/tests/e2e/_shell.ts`, `app/desktop/tests/e2e/web-native.spec.ts`, and `app/frontend/tests/e2e/_web-tile.ts` to learn the harness before writing specs <!-- R11 -->

### Phase 2: Core Implementation

- [x] T002 [P] Rework the progress line into the zero-footprint, above-the-frame form: `.rk-web-progress` rules and the reduced-motion rule in `app/frontend/src/globals.css`; markup and the comment above it in `app/frontend/src/components/iframe-window.tsx` (keep `data-testid="web-load-progress"` and the render condition) <!-- R1 --> <!-- R2 --> <!-- R3 -->
- [x] T003 Update the `load progress line (R11)` tests in `app/frontend/src/components/iframe-window.test.tsx`: present while loading, absent after, and structurally out of flow (assert the anchor form, not geometry) <!-- R1 --> <!-- R3 -->
- [x] T004 Add a web-lane Playwright e2e under `app/frontend/tests/e2e/` (new spec or an extension of `web-tile-chrome.spec.ts`) asserting the frame wrapper's bounding box is identical with and without `web-load-progress` mounted, and that the line's rect lies above the wrapper's top edge inside the tile, with the find bar closed and open <!-- R1 --> <!-- R2 -->
- [x] T005 Probe on the UNFIXED shell: add a guest page that performs fragment and `pushState` updates (spec-owned stub or an extension of `startGuestStub` in `app/desktop/tests/e2e/_shell.ts`), drive it in a new `app/desktop/tests/e2e/web-same-document.spec.ts`, and record in this plan's `## Notes` which of `did-start-loading`, `did-stop-loading`, `did-start-navigation` (`isSameDocument`, `isMainFrame`), `did-navigate-in-page` fire and in what order, plus `isLoadingMainFrame()` at `did-start-loading`. Choose the mechanism from that observation <!-- R6 -->
- [x] T006 Add the loading-relay decision as an electron-free pure function (in `app/desktop/src/views.ts` or a sibling module) with `node:test` coverage: suppressed start suppresses its stop; a real load always yields true then false; a real main-frame navigation during a suppressed period upgrades to a relayed true; the replay value for adoption <!-- R5 --> <!-- R6 -->
- [x] T007 Wire the pure function into `wireGuestRelay` and the adoption replay in `app/desktop/src/main.ts` (per-guest relay state keyed like the existing guest chrome state, cleaned up with the guest); leave the `did-navigate-in-page` → `url` relay untouched <!-- R4 --> <!-- R5 -->
- [x] T008 Finish `app/desktop/tests/e2e/web-same-document.spec.ts`: fragment and `pushState` updates produce no `loading` relay, no `web-load-progress`, no tab spinner, unchanged guest bounds, a surviving find query, and a tracked address; a real navigation shows and then clears the progress line, including right after a same-document navigation <!-- R4 --> <!-- R5 -->
- [x] T009 Reproduce Part 2 on the UNFIXED shell: new `app/desktop/tests/e2e/web-host-zoom.spec.ts` that sets the host view's zoom level to 0.5 and −0.5 and measures guest bounds against the placeholder rect times the zoom factor; record the measured offsets in `## Notes`. If the defect does not reproduce, STOP Part 2 here: mark T010–T012 N/A with the observation and report it <!-- R7 -->
- [x] T010 Convert bounds in main: an electron-free pure CSS-px→DIP helper with `node:test` coverage; store CSS px on the registry entry in `app/desktop/src/web-views.ts`; scale by the owning host webContents' zoom factor, rounding once after scaling, at all four apply sites in `app/desktop/src/main.ts` (the `web:bounds` handler, the host attach plan, adoption, `web:visible {true}`); keep parking and the `isGuestHostAttached` gate intact <!-- R8 --> <!-- R10 -->
- [x] T011 Re-place guests on a host zoom change: trigger a re-apply for every mounted, visible guest of an attached host whose factor may have changed from wherever the shell changes or observes host zoom (the zoom handlers in `app/desktop/src/menu.ts`; verify whether any webContents event also covers it) <!-- R9 -->
- [x] T012 Bring the unit-contract comments in line: `web:bounds` in `app/desktop/src/main.ts`, the `bounds` field in `app/desktop/src/web-views.ts`, and the engine header / `measure()` in `app/frontend/src/components/web-frame-native.tsx` (adjust SPA-side rounding only if T009/T010 show it is needed for the 1 px tolerance) <!-- R10 -->
- [x] T013 Turn `app/desktop/tests/e2e/web-host-zoom.spec.ts` into the regression spec: guest bounds match the placeholder times the factor within 1 px zoomed in, zoomed out, after returning to Actual Size, after a hide/show, and a hidden-time `web:bounds` leaves the guest hidden <!-- R8 --> <!-- R9 --> <!-- R10 -->

### Phase 3: Integration & Edge Cases

- [x] T014 Add demo specs for the PR recordings: a web-lane spec at `app/frontend/tests/demo/` and a shell-lane spec at `app/desktop/tests/demo/` (same name so one invocation records both) showing a page that updates its hash on a timer with the frame staying put, plus a shell demo for the app-zoom placement if R7 reproduced <!-- R12 -->
- [x] T015 Run the gates and fix what they find: `just lint` (repo gate), frontend type check, `just test-frontend`, the targeted web e2e via `just test-e2e "<name>"`, `just test-desktop-e2e`, the desktop unit tests (`cd app/desktop && pnpm run compile && pnpm test`), `just build`. If `control-gallery` baselines are affected by the CSS change, follow `fab/project/code-quality.md` § Verification <!-- R11 -->
- [x] T016 Record the evidence: run `just demo <name> --before` for the demo specs and write the produced `.demo/` file paths (and the printed PR-body block) into this plan's `## Notes` for the ship stage. Do not commit recordings. If a lane cannot record in this environment, write exactly what failed <!-- R12 -->

## Execution Order

- T005 (probe on the unfixed shell) precedes T006–T008; T009 (reproduction on the unfixed shell) precedes T010–T013 and gates them
- T002–T004 are independent of the shell tasks
- T014–T016 run after the fixes land

## Acceptance

### Functional Completeness

- [x] A-001 R1: Mounting and unmounting the progress line leaves the frame wrapper's bounding box unchanged (web-lane e2e passes)
- [x] A-002 R2: The line's painted rect is above the frame wrapper's top edge and inside the tile, with the find bar closed and open, and does not intercept pointer events
- [x] A-003 R3: The line renders only while the active frame loads, keeps `data-testid="web-load-progress"`, the sweep, the `rk-web-progress-sweep` keyframes name, and the reduced-motion static form
- [x] A-004 R4: A fragment or `pushState` navigation in a guest produces no `loading` relay; the `url` relay still fires
- [x] A-005 R5: Loading stays paired, including a real navigation that follows a same-document one, and the adoption replay follows the same rule
- [x] A-006 R6: The chosen detection mechanism and the observed event order are recorded in `## Notes`; the decision logic is a pure function with unit tests
- [x] A-007 R7: The Part 2 reproduction result on the unfixed tree is recorded in `## Notes`
- [x] A-008 R8: Guest bounds equal the placeholder rect times the host zoom factor within 1 px at every apply site
- [x] A-009 R9: A host zoom change re-places visible guests without an unrelated resize
- [x] A-010 R10: Parking, the attached-host gate and guest content zoom are unchanged; unit-contract comments are accurate
- [x] A-011 R11: The Vitest, web e2e, shell e2e and desktop unit tests exist and pass; Playwright tests carry intent comments
- [x] A-012 R12: Web- and shell-lane demo specs exist and the recording outcome is recorded in `## Notes`

### Behavioral Correctness

- [x] A-013 R4: A hash update no longer clears the find query, flashes the tab spinner, or moves the guest view
- [x] A-014 R8: An older SPA and a newer shell (and the reverse) still interoperate — the `web:bounds` payload shape and the `web:event` `loading` shape are unchanged

### Scenario Coverage

- [x] A-015 R5: A shell e2e exercises a real navigation immediately after a same-document navigation and sees the progress line show and clear
- [x] A-016 R9: A shell e2e exercises zoom in, zoom out and return to Actual Size

### Edge Cases & Error Handling

- [x] A-017 R5: A real load's `loading: false` is never suppressed (no progress line that stays forever)
- [x] A-018 R10: A `web:bounds` on a hidden guest leaves it hidden

### Code Quality

- [x] A-019 Pattern consistency: New code follows naming and structural patterns of surrounding code (pure electron-free helpers with `node:test`, registry updates through `web-views.ts`)
- [x] A-020 No unnecessary duplication: Existing utilities reused where applicable (`_shell.ts` and `_web-tile.ts` helpers, the existing same-document check used for host views)
- [x] A-021 Readability: No god functions; no magic numbers without named constants
- [x] A-022 Comments state constraints the code cannot show; no narration, no change IDs or PR numbers
- [x] A-023 New behaviour ships with tests; no polling from the client is introduced
- [x] A-024 Test integrity: no implementation code changed solely to accommodate a test fixture

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- The source recording for Part 1 is under `.uploads/` (gitignored) — never commit it.
- T005 observations (unfixed Electron 43.8.1, Linux): both the fragment assignment and `history.pushState` produced `did-start-loading` (`isLoadingMainFrame() === false`) → `did-start-navigation` (`isSameDocument: true, isMainFrame: true`) → `did-navigate-in-page` → `did-stop-loading`. The loading start precedes navigation details. Use the main-frame loading flag for an immediate true and wait for cross-document navigation details when the flag is false, so subframe loads and later main-frame starts can still open a loading pair. The subframe control emitted `did-start-loading` (main loading false) → `did-start-navigation` (cross-document subframe) → `did-stop-loading`; the main-frame control emitted the same sequence with the main loading flag and main-frame detail both true.
- T009 observations (unfixed Electron 43.8.1, Linux): the guest was placed at the unscaled CSS rect, rounded. Neither programmatic `setZoomLevel` call emitted `zoom-changed` on the host, so the View menu triggers re-placement and main reads the current factor in every attached host sharing the session. Offsets in DIP below are actual guest edge minus the placeholder edge scaled by the host factor.

  | Host zoom level | Factor | Left | Top | Right | Bottom |
  | --- | --- | --- | --- | --- | --- |
  | +0.5 | 1.095445 | −22.11 | −16.73 | −110.44 | −63.69 |
  | −0.5 | 0.912871 | +20.23 | +15.42 | +121.47 | +71.08 |
- T015 passed lint, frontend type checking, 6,626 frontend unit tests, the targeted browser e2e, all 35 desktop e2e cases, all 373 desktop unit tests, and the production build. The desktop rerun used `libXtst.so.6` from a temporary extraction of Ubuntu's `libxtst6` package. The recovery fixture now restores the original `RK_HOST` and `RK_PORT` after each case, so later cases retain the rig port. The initial harness run discovered existing local tmux sockets. Both unfixed observations were repeated, and subsequent Playwright runs used a private tmux socket directory.
- T016 recorded all six videos with `just demo web-tile-slot-alignment --before HEAD`. The base commit was `2301afa1` (also `origin/main`). Browser recordings show timed hash changes and a delayed refresh at desktop and mobile sizes. Shell recordings add the app zoom controls at +0.5, −0.5 and Actual Size. The original permanent-offset reports have no confirmed host zoom setting.

- `.demo/web-tile-slot-alignment-before-desktop.webm`
- `.demo/web-tile-slot-alignment-before-mobile.webm`
- `.demo/web-tile-slot-alignment-before-shell.webm`
- `.demo/web-tile-slot-alignment-after-desktop.webm`
- `.demo/web-tile-slot-alignment-after-mobile.webm`
- `.demo/web-tile-slot-alignment-after-shell.webm`

### Before

**Desktop**

![](.demo/web-tile-slot-alignment-before-desktop.webm)

**Mobile**

![](.demo/web-tile-slot-alignment-before-mobile.webm)

**Desktop shell**

![](.demo/web-tile-slot-alignment-before-shell.webm)

### After

**Desktop**

![](.demo/web-tile-slot-alignment-after-desktop.webm)

**Mobile**

![](.demo/web-tile-slot-alignment-after-mobile.webm)

**Desktop shell**

![](.demo/web-tile-slot-alignment-after-shell.webm)

## Deletion Candidates

- `app/desktop/tests/e2e/web-native.spec.ts:142` — The private `seedWindow` repeats the tile setup now shared by the other shell specs. Once `showGuestTile` accepts a window name, the seven callers can use it directly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The same-document probe and the fix land in one new spec, `web-same-document.spec.ts`, and the zoom work in `web-host-zoom.spec.ts`, rather than extending `web-native.spec.ts` | The existing spec is described in memory as a fixed set of seven guest-contract assertions; separate files keep each defect's setup header focused. Trivially changed | S:55 R:95 A:75 D:65 |
| 2 | Confident | Per-guest loading-relay state lives main-side next to the existing per-guest chrome state, with the decision itself in a pure function | Follows the repo pattern named in the intake (`nextLoadFailed`, `watchesHostLoad`); the exact home (map vs registry field) is the apply worker's call | S:60 R:85 A:75 D:60 |
| 3 | Confident | CSS px are stored on the registry entry and scaled at each apply site | Carried from intake assumption 15; covers show, attach and adopt uniformly with no SPA round-trip | S:65 R:75 A:65 D:55 |
| 4 | Tentative | The host zoom change is caught from the shell's own zoom menu handlers | The intake notes no known webContents event for a programmatic `setZoomLevel`; T011 verifies whether another signal exists and whether per-origin propagation reaches other host views | S:45 R:80 A:40 D:45 |
| 5 | Confident | Recordings are produced at apply (T016) and attached at ship | Constitution § PR Evidence requires them in the PR body; producing them while the rig is warm avoids a second setup, and `.demo/` is gitignored | S:60 R:90 A:70 D:65 |

5 assumptions (0 certain, 4 confident, 1 tentative).
