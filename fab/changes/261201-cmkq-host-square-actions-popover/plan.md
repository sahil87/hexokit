# Plan: Host Square Actions Popover

**Change**: 261201-cmkq-host-square-actions-popover
**Intake**: `intake.md`

## Requirements

### Strip: Square gestures

#### R1: Selected-square click opens this host's actions
A left click (or Enter/Space via the roving native button click) on the SELECTED host square (`isSelfHost`, `aria-current="true"`) MUST open the host-actions popover anchored under that square and MUST NOT call `switchShellServer`. A second click while it is open MUST close it. A click on a NON-selected square MUST keep switching hosts exactly as today. A drag past the 4px threshold MUST keep reordering and its trailing click MUST stay suppressed, so a drag of the selected square never opens the popover.

- **GIVEN** the shell strip with hosts A (selected) and B
- **WHEN** the user clicks A's square
- **THEN** the host-actions popover opens under A and no switch is invoked
- **AND** clicking B still invokes exactly one `switchShellServer("B")`

#### R2: Right-click and the context-menu key no longer open the host list on squares
A `contextmenu` event on any host square MUST open nothing (it SHALL still `preventDefault()` so no native menu appears). Shift+F10 / the ContextMenu key on the SELECTED square MUST open the host-actions popover; on any other square it MUST be a no-op. The full host-list menu (`HostMenu`) MUST remain reachable from the `+` square and the `Host: Switcher` palette entry, unchanged.

- **GIVEN** the strip with hosts A (selected) and B
- **WHEN** the user right-clicks A or B
- **THEN** neither the host menu nor the actions popover opens
- **AND** Shift+F10 with focus on A opens the actions popover, while on B nothing opens

#### R3: The selected square advertises the action
The selected square's accessible name MUST state that it opens color and host options (e.g. `"<name>, current host — color and host options"`), and it SHOULD show a `Color & host options` tooltip on hover. Non-selected squares keep their current names.

- **GIVEN** the strip renders
- **WHEN** assistive technology reads the selected square
- **THEN** its name mentions color and host options

### Popover: This host only

#### R4: Color grid with the shared host-picker semantics
The popover MUST contain the compact 52-cell `HostColorGrid` with the same semantics as the HOST-panel `HostSwatchPopover`: selection from `resolveHostColor(color)`, picks writing canonical `{hue}-{step}` through `useInstanceAccent().setColor`, None clearing (`setColor(null)`), other hosts' strip numbers on used cells (`usedShellHostCells`), and the non-blocking same-cell clash advisory. Picking MUST NOT close the popover. The grid and header MUST be reused from `HostSwatchPopover` (e.g. via an optional footer slot), not re-implemented. It MUST only ever change the current host's color.

- **GIVEN** the popover is open and another host uses `blue-2`
- **WHEN** the user picks blue mid-light
- **THEN** `setColor("blue-2")` is called, the clash advisory names that host, and the popover stays open

#### R5: Edit and Remove for this host via the shared flows
Below the grid, the popover MUST offer **Edit host…** (shown only when `canRenameShellHost()`) opening the existing `HostFormDialog` in edit mode for the current host with the host menu's save semantics, and **Remove host…** (shown only when `canRemoveShellHost() || canConfirmedRemoveShellHost()`) running the existing remove flow (themed confirm when `canConfirmedRemoveShellHost()`, else native `removeShellHost`). The edit/remove state machine (targets, `saveEdit`, `finishRemove`, toasts, refetch) MUST be extracted from `host-menu.tsx` into a shared hook/component used by both `HostMenu` and the popover — no copy.

- **GIVEN** a shell with rename + confirmed-remove capabilities
- **WHEN** the user chooses Edit host… and saves a new name
- **THEN** one `renameShellHost(currentId, name)` is invoked with the same optimistic update as the host menu
- **AND** choosing Remove host… shows the themed confirm and, on confirm, invokes `confirmedRemoveShellHost(currentId)`

#### R6: Popover lifecycle
The popover and `HostMenu` MUST be mutually exclusive (opening one closes the other); a host switch MUST close both. Escape, an outside click (`usePopoverDismiss`), and the ✕ MUST close the popover and return focus to the selected square. While open it MUST register `useOccludes("transient", true)`. It MUST NOT open where the strip is non-interactive (popout, older shell without a host list).

- **GIVEN** the actions popover is open
- **WHEN** the user clicks `+`
- **THEN** the popover closes and the host menu opens
- **AND** pressing Escape in the popover returns focus to the selected square

### Palette: Keyboard parity

#### R7: Palette entries for the current host
The command palette MUST register, shell-only and gated on a non-empty shell host list like `Host: Switcher`: `Host: Change Color…` (opens the popover at the selected square via a `HOST_ACTIONS_OPEN_EVENT` CustomEvent defined beside `HOST_MENU_OPEN_EVENT` in `lib/shell-strip.ts`), `Host: Edit…` (gated on `canRenameShellHost()`, opens the edit dialog for the current host), and `Host: Remove…` (gated on the remove capabilities, starts the remove flow for the current host).

- **GIVEN** the desktop shell with a non-empty host list
- **WHEN** the user runs `Host: Change Color…` from the palette
- **THEN** the actions popover opens under the selected square with focus in the grid

### Non-Goals

- Changing another host's color (it lives on that host's backend; the SPA can write only its own origin).
- Any backend, API, or desktop main-process (`app/desktop/src/`) change.
- A browser/mobile variant — the strip renders only in the desktop shell.

### Design Decisions

- **Decision**: The selected square's click opens a this-host-only actions popover; right-click on squares opens nothing; other hosts are managed only from the `+` host menu.
  **Why**: The selected square's click was a no-op, so it gains a job without losing one; left-click-to-switch stays one click; a host's color can only be written by its own SPA, so per-host options belong to the current host.
  **Rejected**: A per-host right-click context menu (user chose to remove right-click); cross-host color writes through the shell (no bridge, auth unclear, not needed).
  *Introduced by*: 261201-cmkq-host-square-actions-popover

## Tasks

### Phase 1: Setup

- [x] T001 Extract the edit/remove state machine from `app/frontend/src/components/desktop-shell/host-menu.tsx` (confirm target, `finishRemove`, `requestRemove`, edit target, `saveEdit`, the `HostFormDialog` edit render and the themed remove confirm `Dialog`) into a shared hook + dialogs component (e.g. `app/frontend/src/components/desktop-shell/use-host-edit-remove.tsx`) parameterized by `servers`, `setServers`, `fetchServers`, and a `refocus(id)` callback; refactor `HostMenu` onto it with no behavior change (existing `titlebar-strip.test.tsx` host-menu assertions stay green). <!-- R5 -->
- [x] T002 [P] Give `app/frontend/src/components/host-swatch-popover.tsx` an optional footer slot (children) rendered below the grid/advisory, and an optional accessible label override, without changing the HOST-panel mount's behavior; extend `host-swatch-popover` / `swatch-popover` tests for the slot. <!-- R4 --> <!-- rework: cycle 1 — the [data-host-actions-anchor] outside-click exemption applies to every HostSwatchPopover mount; scope it to the titlebar actions instance (prop from HostActionsPopover) and add a regression test that the HOST-panel picker still dismisses on a mousedown on the selected square -->

### Phase 2: Core Implementation

- [x] T003 Create `app/frontend/src/components/desktop-shell/host-actions-popover.tsx`: anchored like `HostMenu` (`anchorLeft` from the strip root), rendering `HostSwatchPopover` with `useInstanceAccent()` color/setColor, the shell servers for used-cell numbers, and a footer with **Edit host…** / **Remove host…** rows gated on capabilities and driving the T001 shared flows for the current host; close on ✕/Escape/outside click with focus returned to the opener; `useOccludes("transient", true)`. Add `host-actions-popover.test.tsx` covering canonical picks, None, used numbers + advisory, capability gating, Edit save → rename, Remove → themed confirm → confirmedRemove, and dismissal. <!-- R4 --> <!-- R5 -->
- [x] T004 Update `app/frontend/src/components/desktop-shell/host-squares.tsx`: the selected square's click/Enter/Space calls a new `onOpenActions(anchor)` prop instead of `onSwitch`; `onContextMenu` only `preventDefault()`s; the Shift+F10/ContextMenu keydown branch opens actions on the selected square and is a no-op elsewhere; drag suppression (`suppressClickRef`) unchanged; the selected square gets the color-and-host-options accessible name and a `Color & host options` tooltip (existing `Tip`). Update the header comment. <!-- R1 --> <!-- R2 --> <!-- R3 -->
- [x] T005 Wire `app/frontend/src/components/desktop-shell/titlebar-strip.tsx`: popover state (anchorLeft + opener ref) mutually exclusive with the `HostMenu` state, closed on host switch, gated on the strip being interactive; pass `onOpenActions` to `HostSquares`; listen for `HOST_ACTIONS_OPEN_EVENT` to open it at the selected square; drop the now-unused `{ kind: "host" }` `HostMenuFocus` variant if no opener remains. <!-- R1 --> <!-- R6 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Add `HOST_ACTIONS_OPEN_EVENT` (and edit/remove event constants if the palette needs them) to `app/frontend/src/lib/shell-strip.ts`; register `Host: Change Color…`, `Host: Edit…`, `Host: Remove…` in `app/frontend/src/hooks/use-global-palette-actions.ts`, shell-only and capability-gated like `Host: Switcher`; handle the edit/remove events in the strip via the T001 shared flows; add palette tests. <!-- R7 --> <!-- rework: cycle 1 — HOST_ACTIONS_OPEN_EVENT reuses the square's toggle, so Host: Change Color… closes an open popover; make the palette event open-only like HOST_MENU_OPEN_EVENT (keep the square's second-click toggle) with a test -->
- [x] T007 Update `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx`: active-square click opens the popover with no switch; other squares still switch; right-click opens nothing on any square; Shift+F10/ContextMenu opens on the selected square and no-ops elsewhere; a drag of the selected square reorders without opening; `+` closes the popover and opens the menu; a switch closes it; Escape returns focus; the palette events open it; replace the old "right-click opens the host menu" assertions. Check `app/desktop/tests/e2e/` for any right-click-on-square assertion and update it. <!-- R1 --> <!-- R2 --> <!-- R6 --> <!-- R7 -->

### Phase 4: Polish

- [x] T008 Add the shell-lane demo `app/desktop/tests/demo/host-square-actions.demo.ts` (JSDoc intent comment per the constitution): base ref — clicking the selected square does nothing and right-click opens the full host list; after — click the selected square, pick two cells (square + strip light change), open Edit host… and cancel, show Remove host… in the popover, and right-click opening nothing. Reuse the seeded-hosts-with-`accentColor` fixture from the base change. <!-- R1 --> <!-- R2 --> <!-- R4 -->

## Execution Order

- T001 and T002 before T003; T003 and T004 before T005; T005 before T006–T008.

## Acceptance

### Functional Completeness

- [x] A-001 R1: Clicking (or Enter/Space on) the selected square opens the actions popover without switching; other squares still switch with one invoke.
- [x] A-002 R2: Right-click opens nothing on any square; Shift+F10/ContextMenu opens the popover only on the selected square; `+` and `Host: Switcher` still open the full host menu.
- [x] A-003 R3: The selected square's accessible name and tooltip advertise color and host options.
- [x] A-004 R4: The popover's grid writes canonical cells, None clears, used cells show other hosts' numbers, the same-cell advisory shows, and picking keeps it open.
- [x] A-005 R5: Edit host… and Remove host… appear per capability and drive the same rename/setUrl/remove flows as the host menu for the current host only.
- [x] A-006 R6: Popover and host menu are mutually exclusive, a switch closes both, dismissal returns focus to the selected square, and the popover registers transient occlusion.
- [x] A-007 R7: `Host: Change Color…`, `Host: Edit…`, `Host: Remove…` are registered shell-only with capability gating and open the right surfaces.

### Scenario Coverage

- [x] A-008 R1: A drag of the selected square past the threshold reorders and does not open the popover.
- [x] A-009 R6: The popover never opens where the strip is non-interactive (popout / older shell).

### Edge Cases & Error Handling

- [x] A-010 R5: Rename/remove failures toast and refetch exactly as from the host menu; removing the current host follows the shell's existing active-host fallback.

### Code Quality

- [x] A-011 Pattern consistency: New code follows the strip's existing component, hook, event-constant, and test conventions.
- [x] A-012 No unnecessary duplication: The edit/remove flow and the color grid/header are shared with `HostMenu` / `HostSwatchPopover`, not copied.
- [x] A-013 Test coverage: Changed gestures, the popover, and palette entries have vitest coverage; the shell demo spec carries a compliant intent comment.

## Notes

- Apply owns task checkboxes only; review owns Acceptance checkboxes.
- Run tests only through the project `just` recipes (`just check`, `just test-frontend`; Electron e2e via `just test-desktop-e2e <name>` if touched). The e2e/demo rig needs `~/go/bin` on PATH for `air`.

## Deletion Candidates

None — the obsolete `{ kind: "host"; id }` `HostMenuFocus` variant and its right-click / Shift+F10 openers were removed; no additional redundant code was found.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The popover header stays `Host color` (no host-name line) | Intake open question; the nameplate beside the squares already names the current host | S:60 R:90 A:75 D:65 |
| 2 | Confident | Reuse `HostSwatchPopover` via an optional footer slot rather than a new grid wrapper | Smallest change that keeps one picker body across HOST panel and strip | S:65 R:85 A:80 D:70 |
| 3 | Confident | Palette Edit/Remove dispatch strip-handled CustomEvents (like `HOST_MENU_OPEN_EVENT`) so the shared flows render in the strip | Keeps dialogs owned by one mount; mirrors the existing palette→strip seam | S:60 R:85 A:75 D:65 |

3 assumptions (0 certain, 3 confident, 0 tentative).
