# Plan: Fit Action for Size-Pinned Windows

**Change**: 261204-njrx-pinned-window-fit-action
**Intake**: `intake.md`

## Requirements

### Tmux: Window snapshots

#### R1: Derive window dimensions and size policy

The existing `list-windows` call MUST carry `window_width`, `window_height`, and effective `window-size`. Window snapshots MUST expose positive dimensions and `sizePinned` for effective `manual`. Missing or malformed dimensions MUST degrade to zero, and unknown policy values MUST degrade to false.

- **GIVEN** pinned and inherited-policy windows
- **WHEN** the backend derives the sessions snapshot
- **THEN** the fields reflect the corresponding tmux window and preserve existing positional fields and the legacy note tail

### API: Explicit Fit mutation

#### R2: Release a window size pin

`POST /api/windows/{windowId}/fit` MUST validate the window ID, target the requested server, and unset the window-local size option using the tmux package. The bodyless action MUST be idempotent and return `200 {"ok":true}`, `400` for an invalid ID, or `500` for a tmux failure. Successful writes MUST reach tmux before acknowledgement and trigger the existing sessions stream to refresh.

- **GIVEN** a 200×50 pinned window attached to a smaller client
- **WHEN** the user explicitly requests Fit
- **THEN** tmux inherits the sizing guard, resizes the window, and exposes the resulting state in the sessions stream

### Terminal: Notice and palette

#### R3: Show Fit on pinned terminal tiles

A Terminal-route tty tile MUST show the one-line notice whenever its own window reports `sizePinned` with known (positive) `width` and `height`. Visibility MUST depend on those snapshot fields ONLY: it MUST NOT depend on the terminal's grid, cell metrics, renderer, display scale, or on whether the notice itself is shown. A pinned window whose size happens to equal the view still shows the notice — it is still pinned and will not follow its viewers. The row MUST reserve space above the terminal and keep Fit clear of the mobile quake tongue. The view clause (`this view {cols}×{rows}`) is informational: it shows the terminal's current grid as last sent to the relay, is omitted while that grid is unknown, and is the first thing truncated on a narrow tile. Board and quake terminals are outside this scope.

The frontend MUST NOT compute or cache a separate "full tile" grid for this feature, and this change MUST NOT alter when the terminal refits or what it sends to the relay.

- **GIVEN** a pinned tab
- **WHEN** its tty tile renders with the window's dimensions known
- **THEN** the notice shows the pinned size and a keyboard-accessible Fit button, and it stays shown — without flicker — through viewport resizes, display-scale changes, and renderer changes until the sessions stream reports the window unpinned

#### R4: Invoke Fit from the tile or palette

The Fit button and the current pinned tab's `Tab: Fit to Viewers` palette action MUST use the same bodyless client call and error-toast handling. The button MUST be disabled during the request. Pin state on success MUST come from the sessions stream.

- **GIVEN** a pinned current tab
- **WHEN** the user selects Fit from the notice or palette
- **THEN** the requested window is targeted and the next unpinned snapshot removes the action and notice

### Verification: Browser flow and evidence

#### R5: Verify and record the pinned-window workflow

Playwright MUST prove that Fit restores a clipped pane header on a mobile viewer against an isolated tmux server. Before and after demos MUST use the same pinned fixture on desktop and mobile, with evidence paths and the attachment command handed to the sequencer. Run the project verification gates.

- **GIVEN** a real 200×50 tmux window and a narrower browser viewport
- **WHEN** the workflow runs on base and changed builds
- **THEN** the recordings show the clipped state on base and explicit Fit followed by the visible header on the changed build

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add size fields and compatibility-aware parsing in `app/backend/internal/tmux/tmux.go`, with cases in `app/backend/internal/tmux/tmux_test.go`. <!-- R1 --> <!-- rework: parseWindows picks the record layout from a width starting with '@' — a malformed width shifts every field; identify the record by the window-ID position so only the bad dimension degrades, add the case to TestParseWindowsSize, and move the windowLineFull helper comment back above the helper -->
- [x] T002 Add the release wrapper and real resize test in `app/backend/internal/tmux/tmux.go` and `app/backend/internal/tmux/pane_status_wedge_test.go`. Register and test the mutation in `app/backend/api/router.go`, `app/backend/api/windows.go`, `app/backend/api/sessions_test.go`, and `app/backend/api/windows_test.go`. <!-- R2 --> <!-- rework: docs/specs/api.md omits POST /api/windows/{windowId}/fit and the width/height/sizePinned window fields — document the bodyless POST, its responses, and the optional snapshot fields -->
- [x] T003 Add frontend window geometry to `app/frontend/src/types.ts`. Report live xterm geometry from `app/frontend/src/components/terminal-client.tsx`, wire the tty tile in `app/frontend/src/components/surface-layout.tsx`, and add the notice and its visibility tests in `app/frontend/src/components/pinned-window-fit.tsx` and `app/frontend/src/components/pinned-window-fit.test.tsx`. <!-- R3 --> <!-- rework: pinned-window-fit.tsx derives cell height by dividing rounded screen height by the current row count, which is wrong at fractional display scales — the notice persists on a matching pin and oscillates; use xterm fit's own cell metrics and rounding for the full tile, and cover both boundaries in a browser resize test --> <!-- rework: terminal-client.tsx refreshes the full grid the notice uses only when a fit runs; the WebGL context-loss handler switches renderers without refitting, so the notice and relay keep the old grid — refit and sync the relay and the notice when the fallback renderer takes over --> <!-- rework: requirement R3 revised — notice visibility now depends only on the window's sizePinned/width/height snapshot fields. Remove the full-tile grid computation and its cache (app/frontend/src/lib/terminal-tile-fit.ts and every caller), remove the refit-on-WebGL-context-loss path added for it so terminal-client.tsx refits exactly when it does on main, keep only the report of the live cols/rows already sent to the relay for the informational view clause, and rewrite the visibility unit tests to the new rule --> <!-- rework: pinned-window-fit.tsx — the Fit button's aria-label omits the visible word; start the accessible name with "Fit" and keep the explanation in the tooltip --> <!-- rework: pinned-window-fit.tsx:71-79 — the non-shrinking pinned-size label, gaps and separator push Fit outside a narrow tile (the tile clips overflow); reserve space for Fit and let the text and separator yield as the tile narrows -->
- [x] T004 Add and test the Fit API call in `app/frontend/src/api/client.ts` and `app/frontend/src/api/client.test.ts`. Share the request and failure feedback in `app/frontend/src/components/pinned-window-fit.tsx` and `app/frontend/src/app.tsx`, and test the pending button and palette eligibility alongside their code. <!-- R4 -->

### Phase 3: Integration and Evidence

- [x] T005 Add the real-tmux workflow in `app/frontend/tests/e2e/pinned-window-fit.spec.ts`, its shared fixture in `app/frontend/tests/e2e/_pinned-window-fit.ts` and `app/frontend/tests/e2e/_tmux.ts`, and before/after footage in `app/frontend/tests/demo/pinned-window-fit.demo.ts`. Run the verification gates and record the evidence in `.fab-dispatch/njrx/apply-result.yaml`. <!-- R5 --> <!-- rework: pinned-window-fit.spec.ts hard-codes a 66x30 grid for the fractional-scale test; with WebGL disabled the grid is 65x30 and the test times out — read the settled unpinned grid and derive both pin sizes and labels from it --> <!-- rework: requirement R3 revised — drop the fractional-scale boundary cases from pinned-window-fit.spec.ts (the notice no longer compares grids); keep the mobile clipped-header → Fit → visible-header case, and add a case proving the notice stays shown, without toggling, across a viewport resize while the window stays pinned --> <!-- rework: tests/e2e/_pinned-window-fit.ts — createPinnedFitWindow builds a shell command with a template literal interpolating CURSOR_MARKER; code-review.md classes template-string shell commands as must-fix — use a fixed fixture command and pass the marker as data --> <!-- rework: add a browser assertion that the Fit button stays fully inside its tile in a narrow split (a pinned window in a multi-column layout at a narrow viewport) -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Sessions snapshots report tmux dimensions and effective manual policy from the existing window inventory.
- [x] A-002 R2: The bodyless POST clears the local option and wakes the sessions stream after tmux accepts the write.
- [x] A-003 R3: Terminal-route tty tiles show the one-line notice for every pinned window with known dimensions — larger than, smaller than, or equal to the view.
- [x] A-004 R4: The tile button and pinned-tab palette action use the same Fit request and error feedback.
- [x] A-005 R5: Real-tmux mobile coverage and desktop/mobile before-and-after evidence demonstrate the header and resize behavior.

### Behavioral Correctness

- [x] A-006 R2: Repeating Fit on an inherited-policy window succeeds and keeps the inherited policy.
- [x] A-007 R3: Each notice targets the window linked to its own tty tile, including a foreign leaf.
- [x] A-008 R3: The strip reserves terminal space and its button clears the mobile quake tongue.
- [x] A-009 R4: The button disables during the request and the pinned UI clears on the authoritative sessions snapshot. With the palette's Fit request held open, the tile button stayed enabled and clicking it sent a second POST for the same window. <!-- waived: the user chose to ship with this open (2026-12-04) — a tile click disables the button, a palette-initiated request does not; the duplicate POST is harmless because the endpoint is idempotent. Listed under Known issues in the PR. -->

### Scenario Coverage

- [x] A-010 R2: A sized attach client causes the pinned window to resize when the local option is unset.
- [x] A-011 R3: Notice visibility depends only on the snapshot fields: it does not toggle across viewport resizes, display-scale changes, or renderer changes while the window stays pinned, and no separate full-tile grid is computed or cached.
- [x] A-012 R5: The mobile browser test observes the pane header after Fit and its absence before Fit.

### Edge Cases and Error Handling

- [x] A-013 R1: Absent or malformed dimensions and policy values degrade gracefully and the legacy tabbed note still parses.
- [x] A-014 R2: Invalid IDs return 400, and tmux errors return 500 with the error text.
- [x] A-015 R3: Unknown window geometry suppresses the notice; an unknown terminal grid only omits the view clause.
- [x] A-016 R4: A failed request produces an error toast while the pinned UI stays available.

### Code Quality

- [x] A-017: New code follows the naming and structure of surrounding code.
- [x] A-018: Existing tmux, HTTP, terminal sizing, Control, and toast utilities are reused.
- [x] A-019: Tmux operations stay in the tmux package and use context-bounded argument-slice execution.
- [x] A-020: React code narrows optional values and keeps viewer geometry scoped to the tty tile.
- [x] A-021: The sessions stream remains the source of truth for window size and pin state.
- [x] A-022: Backend, frontend, and browser regressions have tests, and the change carries PR recordings.
- [x] A-023: New functions and components have focused responsibilities.

### Security

- [x] A-024 R2: Window ID validation runs before tmux execution, and the option to unset is fixed in the tmux package.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Read geometry with an optional callback from the existing terminal fit path | The terminal tile has no reactive grid and the fit path already drives relay sizing | S:70 R:90 A:90 D:85 |
| 2 | Confident | Show the notice on every pinned window regardless of the view's grid; the view clause is informational only | Three review cycles each found a new way for a separately computed full-tile grid to go stale (fractional scale, renderer loss, display-scale change); a rule that reads only the snapshot cannot oscillate or go stale, and a pinned window that happens to match the view is still pinned | S:70 R:85 A:80 D:70 |
| 3 | Certain | No status-line adjustment is needed | The notice no longer compares the window size with the view | S:80 R:90 A:90 D:90 |
| 4 | Certain | Prefix the size fields to the existing window record | This preserves legacy field offsets and distinguishes old rows by their leading window ID, even when the trailing note contains tabs | S:75 R:85 A:95 D:80 |
| 5 | Confident | Use a deterministic, cursor-at-bottom shell fixture and a unique header marker in the browser tests | This exercises the real tmux clipping and reflow with the same fixture on both build variants | S:65 R:90 A:80 D:70 |

5 assumptions (3 certain, 2 confident, 0 tentative).

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.
