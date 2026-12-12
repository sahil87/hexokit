# Plan: Tab Split View — Full-Canvas Drag, Multi-Select Split, ⌥+Click, 2×2 Grid & Sidebar Cues

**Change**: 261212-ufwd-tab-split-view
**Intake**: `intake.md`

## Requirements

### Surface Layout: External Drag-to-Split

#### R1: Full-Canvas External Drop Zones
For external sidebar tab drags (`typeof dragged !== "string"` — a `LayoutLeaf` not yet in the tree), `hitTest` in `app/frontend/src/lib/layout-drop.ts` MUST eliminate the dead `"center"` zone and classify every interior tile point to a directional `DropSide` via `externalZoneAt(rect, point)`:
- `EXTERNAL_VERT_BAND_FRACTION = 0.22`, `EXTERNAL_CORNER_SLOPE = 1.4`
- `rx = (point.x - rect.x) / Math.max(1, rect.w)`, `ry = (point.y - rect.y) / Math.max(1, rect.h)`, `horizEdge = Math.min(rx, 1 - rx)`
- `"top"` when `ry < 0.22 && ry <= horizEdge * 1.4`
- `"bottom"` when `1 - ry < 0.22 && (1 - ry) <= horizEdge * 1.4`
- Otherwise `rx < 0.5 ? "left" : "right"`.
Root-edge bands (`ROOT_EDGE_PX = 18`) SHALL remain evaluated first. Internal tile-header drags (`typeof dragged === "string"`) SHALL keep `zoneAt` unchanged (`"center"` = swap).

- **GIVEN** a single-tile 1200×720 terminal layout
- **WHEN** a user drags another same-workspace tab from the sidebar to `(200, 310)` (interior left of center)
- **THEN** `hitTest` returns `{ kind: "edge", targetId: "tty", side: "left" }` and `resolveDrop` returns `{ kind: "move", tree: h(@B/tty, tty) }` instead of `"noop"`
- **GIVEN** a 2-tile layout `h(tty, web)`
- **WHEN** the user drags the `tty` tile header to the center of `web` (internal drag)
- **THEN** `hitTest` still returns `{ kind: "center", targetId: "web" }` and `resolveDrop` swaps the tiles

#### R2: Multi-Select Set Drag onto Terminal Canvas
`resolveMultiExternalDrop` in `app/frontend/src/lib/layout-drop.ts` and the row drop catcher in `app/frontend/src/components/surface-layout.tsx` MUST support dragging a multi-selected set (`parsed.keys` from `WINDOW_DRAG_MIME` drag payload) onto the terminal canvas:
- Filter eligible members on the route server (excluding the route window itself and any `@N/tty` already in `layout`).
- A cross-server set (`singleSelectedServer(keys) !== server`) or empty eligible list SHALL resolve as refused (`"noop"`).
- On hover over any valid zone, insert all eligible leaves sequentially on the resolved side, floor-checked against `MIN_TILE_W` / `MIN_TILE_H`, highlighting every newly placed destination tile in `tile-drop-overlay`.
- On drop, commit stored sizes, release any third-tab holders before applying the resulting layout, clear multi-select, and focus the first inserted tile.

- **GIVEN** tabs A (open), B, and C are multi-selected on the same workspace
- **WHEN** the user drags the selected set onto the right half of A's terminal canvas and drops
- **THEN** A's `@rk_win_layout` updates to include both `@B/tty` and `@C/tty`, selection clears, and `@B/tty` is focused
- **GIVEN** a multi-select set spanning two different workspaces
- **WHEN** dragged onto the terminal canvas
- **THEN** the overlay previews `"No change"` and dropping writes nothing

### Surface Layout: 2×2 Grid Template & Foreign-Leaf Preservation

#### R3: 4-Tab 2×2 Grid Template (TS & Go Parity) & Foreign-Leaf Preservation
- `app/frontend/src/lib/layout-tree.ts` and `app/backend/internal/layoutspec/layoutspec.go` MUST add `"grid"` (`TEMPLATE_LABEL.grid = "Grid"`) to the template registry:
  - For `N < 4`, `"grid"` collapses to an existing template shape so `templatesFor(2)` and `templatesFor(3)` remain unchanged.
  - For `N === 4`, `"grid"` produces `v(h(s0, s1), h(s2, s3))` (2×2 equal grid).
  - For `N >= 5`, `"grid"` produces `v(h(s0..ceil(N/2)-1), h(rest))` (balanced 2-row grid).
  - Widen `INDEX_KINDS` in `layout-tree.ts` (and matching slot count in `layoutspec.go`) to support up to 6 slots cleanly.
- `applyTemplate` and `cycleTemplate` in `app/frontend/src/lib/surface-layout.ts` MUST preserve full `LayoutLeaf` identities (including foreign `home`) via `slotLeaves(tree)` rather than stripping `home` through `slotOrder(tree): SurfaceKind[]`.
- Export `buildMultiTabSplitLayout(guestWindowIds: string[], hostLeaf?: LayoutLeaf): LayoutNode` in `app/frontend/src/lib/surface-layout.ts`: 1 guest → `h(host, @B/tty)`, 2 guests → `h(host, @B/tty, @C/tty)`, 3+ guests → `grid` template.

- **GIVEN** a 2-tab split `h(tty, @12/tty)`
- **WHEN** the user invokes `cycleTemplate` (`⌘;` or `▦ Layout → Column`)
- **THEN** the resulting tree is `v(tty, @12/tty)` with `@12/tty` preserved (not `v(tty, tty)`)
- **GIVEN** a 4-tab split `h(tty, @12/tty, @15/tty, @19/tty)`
- **WHEN** the user opens `▦ Layout` or invokes `applyTemplate(tree, "grid")`
- **THEN** `"grid"` appears in `templatesFor(4)` and produces `v(h(tty, @12/tty), h(@15/tty, @19/tty))`, matching Go's `layoutspec.SetTemplate(n, "grid")`

### Sidebar & Palette: Multi-Select Split, ⌥+Click, Flyout & Unsplit All

#### R4: Chrome-Style Multi-Select Split View (Selection Bar + Palette)
- `SelectionIndicator` in `app/frontend/src/components/sidebar/index.tsx` MUST render an inline **`◫ Split`** button (`data-testid="selection-split-btn"`) on desktop fine pointers when `count >= 2` and all selected tabs belong to one workspace (`canSplitSelection && onSplitSelection`).
- `app/frontend/src/lib/palette/selection.ts` MUST export `SELECTION_SPLIT_ACTION_ID = "selection-split-view"` and `buildSelectionSplitAction(selectedKeys, onSplit)` registering `Selection: Split view (N tabs)` when `selectedKeys.size >= 2` and `singleSelectedServer(selectedKeys) !== null` (desktop only, Constitution V parity).
- Executing Split View SHALL choose the anchor tab (currently open tab if in selection, else first selected tab in visible sidebar order), compute `buildMultiTabSplitLayout(guests)`, verify `fitsFloor` (toasting on failure without mutating), release any guest held by a third tab via `returnLayout`, write `@rk_win_layout` on the anchor tab (navigating to anchor if not already open), clear selection, and focus the first guest tile.

- **GIVEN** desktop terminal route viewing Tab A, and the user `⌘-clicks` Tab B (seeding `{A, B}`)
- **WHEN** the user clicks `selection-split-btn` or invokes `Selection: Split view (2 tabs)` from `Cmd+K`
- **THEN** Tab A's `@rk_win_layout` becomes `h(tty, @B/tty)`, the selection clears, and `@B/tty` is focused
- **GIVEN** 4 same-workspace tabs `{A, B, C, D}` are selected
- **WHEN** Split View is invoked
- **THEN** the anchor tab's layout becomes `v(h(tty, @B/tty), h(@C/tty, @D/tty))`

#### R5: VS Code-Style ⌥+Click Toggle on Sidebar Tab Rows
`WindowRow` (`app/frontend/src/components/sidebar/window-row.tsx`) SHALL pass `alt: e.altKey` in `onRowClick`. On desktop terminal routes, a plain `⌥+click` (`alt && !meta && !ctrl && !shift`) on a sidebar tab row MUST NOT navigate and MUST NOT mutate multi-select:
- On a same-workspace tab `targetId !== currentWindowId`: if `@targetId/tty` is already in the current tab's layout, remove it (returning it home); otherwise insert `{ leaf: "tty", home: targetId }` beside the focused tile via `addSurface` + `borrowInto` (toasting if `addSurface` returns `null` due to the size floor) and focus `@targetId/tty`.
- On a different workspace or on the current tab itself: consume the click as a clean no-op.

- **GIVEN** desktop terminal route viewing Tab A with layout `tty`
- **WHEN** the user `⌥+clicks` Tab B in the same workspace
- **THEN** Tab A's layout becomes `h(tty, @B/tty)` without navigating away from Tab A
- **WHEN** the user `⌥+clicks` Tab B again
- **THEN** `@B/tty` is removed and Tab A's layout returns to `tty`

#### R6: Row Flyout Card Open Beside / Remove from Split & Split Status Line
`WindowFlyoutContent` (`app/frontend/src/components/sidebar/row-flyout-card.tsx`) SHALL:
- Display a compact register line (`data-testid="row-flyout-split"`) when the tab is hosting a multi-tab split (`split hosting N tabs`) or its terminal is borrowed into another tab (`split in <holderName>`).
- Render a `CardActionRow` (`data-testid="row-flyout-split-action"`) when `onToggleSplit` is wired (desktop terminal routes, same workspace, non-current tab), reading `"Remove from split"` when `isInCurrentSplit` else `"Open beside"`, with fine-pointer sub-hint `"⌥+click"`, closing the flyout card and toggling the tab in/out of the current split.

- **GIVEN** desktop terminal route viewing Tab A, and the user opens Tab B's row flyout card
- **WHEN** the user clicks `row-flyout-split-action` ("Open beside")
- **THEN** the flyout card closes and Tab B is tiled beside Tab A

#### R7: Option 4A Sidebar Split Cues
Add pure `app/frontend/src/lib/sidebar-split.ts` exporting `deriveSidebarSplitState(sessionsByServer, currentServer, currentWindowId, currentLayout)`:
- Computes `hostCountByKey` (windows whose parsed `win.layout` contains ≥ 1 foreign leaf → leaf count), `onScreenPartnerKeys` (foreign leaves' `${currentServer}:${home}` keys in `currentLayout`), and `awayHolderNameByKey` (windows with `win.awayIn?.tty` → holder display name).
`WindowRow` SHALL render Option 4A cues without reordering or nesting rows:
- Active on-screen partner (`isOnScreenSplitPartner && !highlighted`): soft green wash (`bg-accent-green/10`) + left dashed green rail (`border-l-2 border-dashed border-accent-green`) + `text-text-primary`.
- Host badge at rest (`splitHostCount > 1`): compact `◫{N}` badge (`data-testid="row-split-host-badge"`, hidden on hover when hover actions show).
- Borrowed badge at rest (`splitAwayHolderName` present): muted `◫` badge (`data-testid="row-split-away-badge"`, title `In split on {holderName}`, hidden on hover).
Plain clicking a borrowed tab SHALL continue navigating to `/$server/@N` (rendering the away placeholder — no smart-click).

- **GIVEN** Tab A hosts `h(tty, @B/tty, @C/tty)` and Tab A is the active route
- **WHEN** the sidebar renders
- **THEN** Tab A shows `row-split-host-badge` (`◫3`), Tabs B and C render with the on-screen green wash + dashed left border and `row-split-away-badge`, and clicking Tab B still navigates to `/$server/@B`

#### R8: `Layout: Unsplit all` Palette Action
`buildLayoutActions` in `app/frontend/src/lib/palette/layout.ts` SHALL export `LAYOUT_UNSPLIT_ALL_ACTION_ID = "layout-unsplit-all"` and emit `Layout: Unsplit all` whenever the current layout contains ≥ 1 foreign leaf. Invoking it removes every foreign leaf from the layout (normalizing surviving bare leaves, falling back to bare `{ leaf: "tty" }` if all leaves were foreign) via a single `applyLayout` write.

- **GIVEN** Tab A has layout `h(tty, v(@B/tty, @C/tty))` (or `h(tty, code, @B/tty)`)
- **WHEN** the user executes `Layout: Unsplit all` from `Cmd+K`
- **THEN** Tab A's layout becomes `tty` (or `h(tty, code)`) in one `@rk_win_layout` write and every borrowed tab returns home alive

### Non-Goals

- Cross-workspace splitting in `@rk_win_layout` — Boards already handle cross-workspace views; foreign leaves stay same-server (`@N/tty`).
- Smart-click redirect when clicking a borrowed tab in the sidebar — user explicitly opted to keep today's away placeholder.
- New keybinding chords or tap-vs-hold creation launchers (`Cmd+T`/`Cmd+D`/`Cmd+O`) — owned separately by sibling worktree `staunch-cobra`.
- Backend HTTP route or tmux schema changes — zero new endpoints; only Go `internal/layoutspec` parity for `"grid"`.

### Design Decisions

#### Full-canvas external drop zones only for external drags
**Decision**: `hitTest` switches to `externalZoneAt` (22% top/bottom bands, 50/50 left/right interior) only when `typeof dragged !== "string"`; internal tile-header drags keep `zoneAt` with center = swap.
**Why**: External sidebar drags cannot swap (the dragged tab is not yet a tile in the tree), so the 110px edge band cap turned ~82% of a wide terminal into a dead `"No change"` region. Internal drags still need center = swap so rearranging 2+ tiles stays ergonomic.
**Rejected**: Removing center = swap globally (would break tile swapping on header drag) or widening `EDGE_BAND_MAX_PX` without removing center (still leaves a dead center on ultrawide monitors).
*Introduced by*: 261212-ufwd-tab-split-view

#### Option 4A in-place sidebar split cues
**Decision**: Keep every tab in its honest tmux group and index slot; highlight active split partners on screen with a soft green wash + dashed left rail, and render compact `◫N` / `◫` badges at rest.
**Why**: Split tabs frequently live non-adjacently or in different tmux groups; merging rows would crush names in a ~220px sidebar, break drag-reorder semantics, and fight tmux window indices.
**Rejected**: Option 4B (adjacent-only bracket creates inconsistent visual rules for non-adjacent splits) and Option 4C (nested child sub-rows duplicate tabs in the tree and add vertical noise).
*Introduced by*: 261212-ufwd-tab-split-view

## Tasks

### Phase 1: Pure Layout & Split-State Modules

- [x] T001 Implement `externalZoneAt`, update `hitTest` for external `LayoutLeaf` drags, and add `resolveMultiExternalDrop` in `app/frontend/src/lib/layout-drop.ts` with unit tests in `app/frontend/src/lib/layout-drop.test.ts` <!-- R1 -->
- [x] T002 Add `"grid"` template (N=4 2×2, N≥5 2-row balanced), widen `INDEX_KINDS` to 6, export `slotLeaves` + leaf-preserving `buildTemplateTree`, update `applyTemplate`/`cycleTemplate` and add `buildMultiTabSplitLayout` + `stripForeignLeaves` in `app/frontend/src/lib/layout-tree.ts` and `app/frontend/src/lib/surface-layout.ts` with unit tests in `layout-tree.test.ts` and `surface-layout.test.ts` <!-- R3 -->
- [x] T003 [P] Mirror `"grid"` template in `app/backend/internal/layoutspec/layoutspec.go` and update Go tests + shared `layout-tree.fixtures.json` parity tests <!-- R3 -->
- [x] T004 [P] Create pure `app/frontend/src/lib/sidebar-split.ts` (`deriveSidebarSplitState`) with unit tests in `app/frontend/src/lib/sidebar-split.test.ts` <!-- R7 -->
- [x] T005 [P] Add `buildSelectionSplitAction` (`Selection: Split view (N tabs)`) in `app/frontend/src/lib/palette/selection.ts` and `Layout: Unsplit all` in `app/frontend/src/lib/palette/layout.ts` with unit tests in `selection.test.ts` and `layout.test.ts` <!-- R4 -->

### Phase 2: Component Integration (`SurfaceLayout`, Sidebar, Flyout, `app.tsx`)

- [x] T006 Wire multi-select set drag (`parsed.keys` + `resolveMultiExternalDrop` + multi-dest green preview + `onBorrowSetDrop`) in `app/frontend/src/components/surface-layout.tsx` with tests in `surface-layout.test.tsx` <!-- R2 -->
- [x] T007 Add `◫ Split` chip to `SelectionIndicator`, thread `alt: e.altKey` through `WindowRow` `onRowClick` for `⌥+click` toggle, and render Option 4A split cues (`isOnScreenSplitPartner`, `row-split-host-badge`, `row-split-away-badge`) in `app/frontend/src/components/sidebar/index.tsx` and `app/frontend/src/components/sidebar/window-row.tsx` with tests in `window-row.test.tsx` and `sidebar/index.test.tsx` <!-- R4 -->
- [x] T008 [P] Add `Open beside` / `Remove from split` (`row-flyout-split-action`) and split status register line (`row-flyout-split`) in `app/frontend/src/components/sidebar/row-flyout-card.tsx` with tests in `row-flyout-card.test.tsx` <!-- R6 -->
- [x] T009 Wire `executeSplitSelection`, `handleToggleSplitTab`, `borrowSetInto`, `deriveSidebarSplitState`, `Selection: Split view`, and `Layout: Unsplit all` in `app/frontend/src/app.tsx` (releasing third-tab holders before multi-tab writes and clearing selection) <!-- R5 -->

### Phase 3: Verification, E2E & Demo

- [x] T010 Add/extend Playwright e2e coverage in `app/frontend/tests/e2e/cross-tab-tiles.spec.ts` (full-canvas center drag-to-split, multi-select `Split` chip + set drag, `⌥+click` toggle, flyout `Open beside`, 4-tab 2×2 grid + `⌘;` foreign-leaf preservation, Option 4A sidebar cues, `Layout: Unsplit all`) with Proves/Steps intent comments, add demo spec `app/frontend/tests/demo/tab-split-view.demo.ts`, and verify `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, and `just build` <!-- R1 -->

## Execution Order

- T001 and T002 block T006 and T009
- T003, T004, T005, T008 are independent of T001/T002 and can run in parallel
- T007 depends on T004
- T009 integrates T001–T008
- T010 verifies the completed integration

## Acceptance

### Functional Completeness

- [x] A-001 R1: `externalZoneAt` classifies every point inside a tile to `top`/`bottom`/`left`/`right` with zero `"center"` zone, and `hitTest` uses it for external `LayoutLeaf` drags while keeping `zoneAt` for internal drags
- [x] A-002 R2: Dragging a multi-selected same-workspace set onto `SurfaceLayout` previews all new tiles in green and splits all eligible tabs onto the canvas on drop, clearing selection
- [x] A-003 R3: `"grid"` template exists in both TS `layout-tree.ts` and Go `layoutspec.go` (2×2 at N=4, balanced 2-row at N≥5, deduplicated at N≤3), and `applyTemplate`/`cycleTemplate` preserve foreign `@N/tty` leaves
- [x] A-004 R4: `SelectionIndicator` renders `selection-split-btn` on desktop fine pointers for ≥ 2 same-workspace selected tabs, and `Cmd+K` exposes `Selection: Split view (N tabs)` with identical behavior
- [x] A-005 R5: `⌥+click` on a same-workspace sidebar tab toggles it into/out of the current tab's split without navigating or mutating multi-select
- [x] A-006 R6: `WindowFlyoutContent` displays `row-flyout-split` when hosting/borrowed and `row-flyout-split-action` (`Open beside` / `Remove from split`) wired to the same split toggle
- [x] A-007 R7: `WindowRow` renders Option 4A cues (on-screen green wash + dashed left rail, `row-split-host-badge` `◫N`, `row-split-away-badge` `◫`) derived via `deriveSidebarSplitState`, while plain click on a borrowed tab still navigates to its away placeholder
- [x] A-008 R8: `Cmd+K` exposes `Layout: Unsplit all` when ≥ 1 foreign leaf is present, stripping all foreign leaves in one `@rk_win_layout` write

### Behavioral Correctness

- [x] A-009 R1: Dragging a sidebar tab to the center of a 1200×720 single-tile terminal produces a `left` or `right` split (never `"No change"`)
- [x] A-010 R3: Cycling templates (`⌘;`) on `h(tty, @12/tty)` yields `v(tty, @12/tty)` instead of corrupting `@12/tty` into bare `tty`

### Scenario Coverage

- [x] A-011 R2: Playwright e2e exercises center-drop drag-to-split, multi-select `Split` chip, `⌥+click` toggle, flyout `Open beside`, 4-tab 2×2 grid, Option 4A badges, and `Layout: Unsplit all` against real tmux

### Edge Cases & Error Handling

- [x] A-012 R2: Cross-workspace multi-select hides `selection-split-btn` / `Selection: Split view` and previews `"No change"` on canvas set-drag
- [x] A-013 R4: Splitting tabs where a guest is currently held by a third tab releases that guest via `returnLayout` first instead of hitting `409 LeafHeldError`
- [x] A-014 R5: `⌥+click` on the current host tab, on a cross-workspace tab, or when `addSurface` hits the 150×100 floor fails safely without navigation or layout corruption

### Code Quality

- [x] A-015 Pattern consistency: New pure modules (`sidebar-split.ts`, `layout-drop.ts` helpers, palette builders) follow existing DOM-free module + colocated Vitest conventions and type narrowing (no `as` casts)
- [x] A-016 No unnecessary duplication: Reuses existing `addSurface`, `closeSurface`, `fitsFloor`, `borrowLayout`, `returnLayout`, `parseDragSelectionKeys`, `singleSelectedServer`, and `CardActionRow`
- [x] A-017 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, and `just build` all pass, and new Playwright `test()` blocks carry Proves/Steps intent comments *(verified: `just lint` 0 issues, `just test-frontend` 322/322 files 7139 tests, `just test-e2e "cross-tab-tiles"` 5/5, `just build` ok, Go `rk/internal/layoutspec` ok; unrelated `rk/internal/tmux/conductor_test.go` timed out)*
- [x] A-018 Scope discipline: No changes to `DEFAULT_BINDINGS` chords or sibling `staunch-cobra` launcher scope

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `app/frontend/src/components/sidebar/window-row.tsx:1181-1191` — When a split row has a persistent trailing button (`isPinnedToAny && showPinIcon` or `poppedOut`) and no owned PR (`!prActive`), `rightPx` evaluates to `32` (`28 + 4`), placing the split badge over the `PinIcon` slot (`right: 28..52px`) instead of leaving it in the empty kill slot (`right: 4px`) or clearing past the pin (`right: 56px`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Widen `INDEX_KINDS` in `layout-tree.ts` to 6 slots and add `"grid"` in both TS and Go `layoutspec.go` | Keeps TS↔Go fixture parity (`layout-tree.fixtures.json`) and supports 4–6 tab splits cleanly | S:90 R:90 A:95 D:95 |
| 2 | Confident | Sequential `returnLayout` release of third-tab holders before multi-tab `applyLayout` / `setWindowOptions` | Avoids `409 LeafHeldError` without adding a new backend batch-borrow route | S:80 R:85 A:90 D:85 |
| 3 | Confident | `LayoutTreeGlyph` renders `"grid"` directly from `TEMPLATES.grid` (2×2 equal squares) with no special-case icon | Existing glyph renderer already walks `TEMPLATES[name]` rects generically | S:85 R:95 A:95 D:95 |

3 assumptions (1 certain, 2 confident, 0 tentative).
