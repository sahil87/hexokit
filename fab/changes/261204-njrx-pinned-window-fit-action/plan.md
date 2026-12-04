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

#### R3: Show Fit on incompatible terminal tiles

A Terminal-route tty tile MUST show the one-line notice for its own pinned window when dimensions and local xterm geometry are known and differ after accounting for one tmux status line. Both larger and smaller pinned windows qualify. The row MUST reserve space above the terminal, keep Fit clear of the mobile quake tongue, and truncate the view dimensions first. Board and quake terminals are outside this scope.

- **GIVEN** a pinned tab and a viewer with a differently sized grid
- **WHEN** the terminal measures the viewport
- **THEN** the notice shows both sizes and a keyboard-accessible Fit button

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

- [x] T001 Add size fields and compatibility-aware parsing in `app/backend/internal/tmux/tmux.go`, with cases in `app/backend/internal/tmux/tmux_test.go`. <!-- R1 -->
- [x] T002 Add the release wrapper and real resize test in `app/backend/internal/tmux/tmux.go` and `app/backend/internal/tmux/pane_status_wedge_test.go`. Register and test the mutation in `app/backend/api/router.go`, `app/backend/api/windows.go`, `app/backend/api/sessions_test.go`, and `app/backend/api/windows_test.go`. <!-- R2 -->
- [x] T003 Add frontend window geometry to `app/frontend/src/types.ts`. Report live xterm geometry from `app/frontend/src/components/terminal-client.tsx`, wire the tty tile in `app/frontend/src/components/surface-layout.tsx`, and add the notice and its visibility tests in `app/frontend/src/components/pinned-window-fit.tsx` and `app/frontend/src/components/pinned-window-fit.test.tsx`. <!-- R3 -->
- [x] T004 Add and test the Fit API call in `app/frontend/src/api/client.ts` and `app/frontend/src/api/client.test.ts`. Share the request and failure feedback in `app/frontend/src/components/pinned-window-fit.tsx` and `app/frontend/src/app.tsx`, and test the pending button and palette eligibility alongside their code. <!-- R4 -->

### Phase 3: Integration and Evidence

- [x] T005 Add the real-tmux workflow in `app/frontend/tests/e2e/pinned-window-fit.spec.ts`, its shared fixture in `app/frontend/tests/e2e/_pinned-window-fit.ts` and `app/frontend/tests/e2e/_tmux.ts`, and before/after footage in `app/frontend/tests/demo/pinned-window-fit.demo.ts`. Run the verification gates and record the evidence in `.fab-dispatch/njrx/apply-result.yaml`. <!-- R5 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Sessions snapshots report tmux dimensions and effective manual policy from the existing window inventory.
- [ ] A-002 R2: The bodyless POST clears the local option and wakes the sessions stream after tmux accepts the write.
- [ ] A-003 R3: Terminal-route tty tiles show a one-line notice for larger and smaller pinned windows with a usable measured grid.
- [ ] A-004 R4: The tile button and pinned-tab palette action use the same Fit request and error feedback.
- [ ] A-005 R5: Real-tmux mobile coverage and desktop/mobile before-and-after evidence demonstrate the header and resize behavior.

### Behavioral Correctness

- [ ] A-006 R2: Repeating Fit on an inherited-policy window succeeds and keeps the inherited policy.
- [ ] A-007 R3: Each notice targets the window linked to its own tty tile, including a foreign leaf.
- [ ] A-008 R3: The strip reserves terminal space and its button clears the mobile quake tongue.
- [ ] A-009 R4: The button disables during the request and the pinned UI clears on the authoritative sessions snapshot.

### Scenario Coverage

- [ ] A-010 R2: A sized attach client causes the pinned window to resize when the local option is unset.
- [ ] A-011 R3: A matching pinned window, including one measured with the managed status line, has no notice.
- [ ] A-012 R5: The mobile browser test observes the pane header after Fit and its absence before Fit.

### Edge Cases and Error Handling

- [ ] A-013 R1: Absent or malformed dimensions and policy values degrade gracefully and the legacy tabbed note still parses.
- [ ] A-014 R2: Invalid IDs return 400, and tmux errors return 500 with the error text.
- [ ] A-015 R3: Unknown grid or window geometry suppresses the notice.
- [ ] A-016 R4: A failed request produces an error toast while the pinned UI stays available.

### Code Quality

- [ ] A-017: New code follows the naming and structure of surrounding code.
- [ ] A-018: Existing tmux, HTTP, terminal sizing, Control, and toast utilities are reused.
- [ ] A-019: Tmux operations stay in the tmux package and use context-bounded argument-slice execution.
- [ ] A-020: React code narrows optional values and keeps viewer geometry scoped to the tty tile.
- [ ] A-021: The sessions stream remains the source of truth for window size and pin state.
- [ ] A-022: Backend, frontend, and browser regressions have tests, and the change carries PR recordings.
- [ ] A-023: New functions and components have focused responsibilities.

### Security

- [ ] A-024 R2: Window ID validation runs before tmux execution, and the option to unset is fixed in the tmux package.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Read geometry with an optional callback from the existing terminal fit path | The terminal tile has no reactive grid and the fit path already drives relay sizing | S:70 R:90 A:90 D:85 |
| 2 | Confident | Compare against the grid that would fit without the notice and show the live grid in the notice | Reserving height changes the live grid, so a visibility test based on the reduced grid can alternate between showing and hiding | S:65 R:80 A:85 D:65 |
| 3 | Confident | Use the managed tmux configuration's single status line | The intake fixes the default and accepts an extra notice on servers with a different status-line count | S:70 R:85 A:75 D:65 |
| 4 | Certain | Prefix the size fields to the existing window record | This preserves legacy field offsets and distinguishes old rows by their leading window ID, even when the trailing note contains tabs | S:75 R:85 A:95 D:80 |
| 5 | Confident | Use a deterministic, cursor-at-bottom shell fixture and a unique header marker in the browser tests | This exercises the real tmux clipping and reflow with the same fixture on both build variants | S:65 R:90 A:80 D:70 |

5 assumptions (2 certain, 3 confident, 0 tentative).
