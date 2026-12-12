# Intake: Tab Split View — Full-Canvas Drag, Multi-Select Split, ⌥+Click, 2×2 Grid & Sidebar Cues

**Change**: 261212-ufwd-tab-split-view
**Created**: 2026-12-12

## Origin

Initiated from a `/fab-discuss` exploration of Chrome-style multi-tab split view in HexoKit, a live screen recording revealing why sidebar drag-to-split fails in practice, and the interactive design study at `docs/wiki/tab-split-view-studies.html`, followed by `/fab-proceed`.

> User prompts:
> 1. "The real question there is what's the easiest way in hexokit to show tabs side by side. Or have maybe even more tabs in teh same window. Equivalent of selecting two tabs in Chrome and saying 'Split View'."
> 2. "1 Model A - same workspace is ok. 2 Smart click not needed 3. Both Chrome exact, and VSCOde style. Also I might try to drag a tile and place it on my current window. Like the recording. ... 4. Sidebar grouping - what do you suggest?"
> 3. "Built an interactive HTML study" → `docs/wiki/tab-split-view-studies.html`
> 4. "Proceed with implementing the full Tab Split View package from your study (docs/wiki/tab-split-view-studies.html — full-canvas external drag-to-split removing the dead center zone, multi-select set drag → split, Chrome-style ⌘/⇧+click Split view chip + palette, VS Code ⌥+click toggle, flyout Open beside / Remove from split, 4-tab 2x2 grid template, Option 4A sidebar split cues, and Layout: Unsplit all) via /fab-proceed. Note: the sibling worktree staunch-cobra is implementing Scope 1 separately (superpowered Cmd+T / Cmd+D tap-vs-hold launcher + moving board shortcuts to Cmd+O/Shift+Cmd+O + unbinding open-last-used), so keep your scope focused on the existing-tab split-view entry points and sidebar cues."

### Decisions Locked in Discussion

1. **Model A — Same-Workspace Split over `@rk_win_layout`**: Reuse the shipped `@rk_win_layout` canonical split tree and foreign `@N/tty` leaves (`h(tty,@12/tty)`, `h(tty,@12/tty,@15/tty)`, `v(h(tty,@12/tty),h(@15/tty,@19/tty))`). No new routes, no new backend endpoints, no parallel viewer-local layout engine.
2. **No smart-click on borrowed tabs**: Plain clicking a borrowed tab in the sidebar keeps today's honest navigation to `/$server/@N`, rendering the away placeholder ("Terminal is in tab <holder> — [Bring back] [Go to <holder>]").
3. **Full-canvas external drag-to-split**: Remove the 82% dead center zone for external sidebar drags while keeping center = swap for internal tile-header drags.
4. **All four entry points**: Fixed single-tab & multi-select set drag onto canvas, Chrome-exact multi-select (`⌘/⇧+click` → `◫ Split` chip + `Selection: Split view` palette), VS Code `⌥+click` (`Alt+click`) toggle, and row flyout `Open beside` / `Remove from split`.
5. **Sidebar grouping — Option 4A**: Keep every tab in its honest tmux group and index order; highlight active split partners on screen with a soft green wash + dashed left rail, and show compact `◫N` (host) / `◫` (borrowed) badges at rest.
6. **Scope boundary (parallel worktree coordination)**: Do NOT touch `DEFAULT_BINDINGS` chords owned by the sibling `staunch-cobra` worktree (`create-window`, `board-switch-*`, `open-last-used`, or any tap-vs-hold creation launcher). This change is strictly about splitting/unsplitting existing tabs and signaling split state.

## Why

1. **The problem**: Although HexoKit already has cross-tab foreign `@N/tty` leaves in `SurfaceLayout` (`@rk_win_layout`) and sidebar multi-select (`⌘-click` / `⇧-click`), showing 2–4 tabs side-by-side feels hidden and broken in practice:
   - **Drag-to-split fails on ~82% of the terminal**: `lib/layout-drop.ts` caps `EDGE_BAND_MAX_PX` at 110 px and treats the center zone as `"noop"` for external sidebar drags. Dropping a dragged sidebar tab anywhere in the middle of a ~1200 px terminal produces `"No change"` (verified directly in the user's screen recording).
   - **Multi-select has no split action**: Viewing Tab A and `⌘-clicking` Tab B already seeds `{A, B}`, yet only Move, Close, and Broadcast are offered — no `Split view` chip, no `Selection: Split view` palette entry, and set-drag onto the terminal canvas ignores `data.keys`.
   - **No one-step or flyout split door**: There is no `⌥+click` (VS Code style) quick toggle and no `Open beside` row on the tab hover card.
   - **Template cycling corrupts foreign tabs and lacks a 4-tab 2×2 grid**: `applyTemplate` / `cycleTemplate` in `app/frontend/src/lib/surface-layout.ts` passes `slotOrder(tree)` (`SurfaceKind[]`), stripping `home` from foreign leaves (`@12/tty` → duplicate bare `tty`), and `TEMPLATES` has no `grid` template for 4+ tabs.
   - **Zero sidebar split visibility**: When Tab A hosts `@B/tty`, neither row indicates the split in the sidebar.
2. **Consequence**: Users either never discover cross-tab splits, think drag-to-split is broken, or fall back to creating persistent named Boards for throwaway 2-tab comparisons.
3. **Why this approach**: Building directly on `@rk_win_layout` foreign `@N/tty` leaves requires zero new tmux primitives, zero new HTTP endpoints, zero new routes (Constitution IV), preserves daemon disposability and multi-viewer sync (Constitution II), and delivers full keyboard parity (Constitution V).

## What Changes

### 1. Full-Canvas External Drop Zones (`app/frontend/src/lib/layout-drop.ts`)

- Add `EXTERNAL_VERT_BAND_FRACTION = 0.22` and `EXTERNAL_CORNER_SLOPE = 1.4` and export pure `externalZoneAt(rect: Rect, point: DropPoint): DropSide`:
  - Compute normalized `rx = (point.x - rect.x) / Math.max(1, rect.w)` and `ry = (point.y - rect.y) / Math.max(1, rect.h)`.
  - Let `horizEdge = Math.min(rx, 1 - rx)`.
  - If `ry < EXTERNAL_VERT_BAND_FRACTION && ry <= horizEdge * EXTERNAL_CORNER_SLOPE`, return `"top"`.
  - If `1 - ry < EXTERNAL_VERT_BAND_FRACTION && (1 - ry) <= horizEdge * EXTERNAL_CORNER_SLOPE`, return `"bottom"`.
  - Otherwise return `rx < 0.5 ? "left" : "right"`.
- Update `hitTest(rects, box, point, dragged)`:
  - When `typeof dragged !== "string"` (external `LayoutLeaf`), use `externalZoneAt(rect, point)` and always return `{ kind: "edge", targetId: id, side }` (never `{ kind: "center" }`).
  - Root-edge bands (`ROOT_EDGE_PX = 18`) remain checked first as today.
  - When `typeof dragged === "string"` (internal tile-header drag), behavior is **unchanged** (`zoneAt` keeps `"center"` = swap).
- Export pure `resolveMultiExternalDrop(tree, sizes, leavesToInsert: LayoutLeaf[], hit, box): DropResult` (or widen `resolveExternalDrop` helper) to insert 1..N external leaves sequentially onto the resolved `hit` side (first leaf inserted at `hit`, each subsequent leaf inserted beside the previous leaf on the same axis, normalized and floor-checked against `MIN_TILE_W`/`MIN_TILE_H`), returning `{ kind: "move", tree, sizes, destId, destIds }` (or `"too-small"` / `"noop"` / `"cancel"`).

### 2. Multi-Select Set Drag onto Terminal Canvas (`app/frontend/src/components/surface-layout.tsx`)

- Extend `SurfaceLayout`'s `onDragStart` row-drag listener to parse `parsed.keys` using `parseDragSelectionKeys` from `@/lib/selection`:
  - When `keys` has ≥ 2 entries: check `singleSelectedServer(keys) === server` (cross-server set sets `refused = true`). Extract every member's `windowId`, filter out `windowId` (the route window) and any `@N/tty` already in `leafIds(tree)`. If the filtered list is empty, `refused = true`.
  - Single-row drags keep existing single-leaf behavior (a 1-element list).
- Update `onRowDragOver` / `dropOverlay` / `onRowDrop`:
  - Resolve via `resolveMultiExternalDrop` (for ≥ 2 leaves) or `resolveDrop` (for 1 leaf).
  - Highlight all newly placed leaf rects (`destIds`) in green in `tile-drop-overlay`.
  - Extend `onBorrowDrop` callback seam (or add `onBorrowSetDrop?: (addrs: string[], tree: Layout) => void`) so `app.tsx` releases any third-window holders before applying the resulting tree, writes stored sizes first, clears multi-select, and focuses the first inserted tile.

### 3. 4-Tab 2×2 `grid` Template & Foreign-Leaf Template Preservation (`app/frontend/src/lib/layout-tree.ts`, `app/frontend/src/lib/surface-layout.ts`, `app/backend/internal/layoutspec/layoutspec.go`)

- **Preserve foreign leaves across template operations**:
  - In `app/frontend/src/lib/layout-tree.ts`, export `slotLeaves(node: LayoutNode): LayoutLeaf[]` (matching `matchTemplateSlots(node, leafNodes(node))`) and widen `TEMPLATES` builders (or add `buildTemplateTree(name: TemplateName, slotLeaves: LayoutLeaf[]): LayoutNode`) so rebuilding any template (`row`, `col`, `main-left`, `main-right`, `main-top`, `main-bottom`, `grid`) preserves `{ leaf, home }` intact instead of stripping `home`.
  - Update `applyTemplate` and `cycleTemplate` in `app/frontend/src/lib/surface-layout.ts` to use `slotLeaves(tree)` so `⌘;` and the `▦` Layout chip work cleanly on multi-tab splits (`h(tty,@12/tty)` → `v(tty,@12/tty)`).
- **Add `"grid"` template (TS + Go parity)**:
  - Add `"grid"` to `TemplateName`, `TEMPLATE_NAMES` (after `"main-bottom"`), `TEMPLATE_LABEL` (`grid: "Grid"`), and `TEMPLATES`:
    - `N < 4`: falls back to `splitNode("h", ...)` (N=2) or `main-bottom` shape (N=3) so `templatesFor(2)` and `templatesFor(3)` deduplicate it out — **zero change to 2- and 3-tile template lists**.
    - `N === 4`: `splitNode("v", [splitNode("h", [s0, s1]), splitNode("h", [s2, s3])])` (2×2 equal grid).
    - `N >= 5`: `top = Math.ceil(N / 2)`; `splitNode("v", [splitNode("h", slots.slice(0, top)), splitNode("h", slots.slice(top))])` (balanced 2-row grid).
  - Widen `INDEX_KINDS` in `layout-tree.ts` from 5 to 6 placeholders (`"s0".."s5"`).
  - Mirror `"grid"` in `app/backend/internal/layoutspec/layoutspec.go` (`TemplateNames`, `buildTemplate`, `TemplatesFor`) and update shared fixtures/tests so TS↔Go parity holds.
- **Auto-layout helper for multi-tab Split View**:
  - Export `buildMultiTabSplitLayout(guestWindowIds: string[], hostLeaf?: LayoutLeaf): LayoutNode` in `app/frontend/src/lib/surface-layout.ts`:
    - 1 guest (2 tabs): `h(host, @B/tty)`
    - 2 guests (3 tabs): `h(host, @B/tty, @C/tty)`
    - 3+ guests (4+ tabs): `grid` template (`v(h(host, @B/tty), h(@C/tty, @D/tty))` at N=4; balanced 2-row grid at N≥5).

### 4. Chrome-Style Multi-Select Split View (`SelectionIndicator` + Command Palette)

- **`SelectionIndicator` (`app/frontend/src/components/sidebar/index.tsx`)**:
  - Accept optional `canSplitSelection?: boolean` and `onSplitSelection?: () => void`.
  - When `count >= 2 && canSplitSelection && onSplitSelection && !coarsePointer`, render an inline **`◫ Split`** button (`data-testid="selection-split-btn"`, styled with `border-accent-green text-accent-green bg-accent-green/10` matching `NewSplitButton`'s accent chip idiom) right beside `{count} selected`.
- **Command Palette (`app/frontend/src/lib/palette/selection.ts`)**:
  - Add `SELECTION_SPLIT_ACTION_ID = "selection-split-view"` and pure builder `buildSelectionSplitAction(selectedKeys, onSplit, enabled?)`:
    - Label: `Selection: Split view (${count} tabs)` (shown when `selectedKeys.size >= 2` and `singleSelectedServer(selectedKeys) !== null` and desktop `!isMobile`).
    - Carries `SELECTION_GESTURE_HINT` for discoverability (Constitution V parity).
- **Execution in `app.tsx` (`executeSplitSelection`)**:
  - Resolve anchor tab: `windowParam` if `${server}:${windowParam}` is in the selected set, else the first selected window in visible sidebar order.
  - Guests = all other selected windows on that server.
  - Compute `tree = buildMultiTabSplitLayout(guests)` and check `fitsFloor(tree, undefined, box)` (toast `"Not enough room to split N tabs"` if floor fails).
  - Release any guest currently held by a third tab (`holder !== hostId`) via `returnLayout`, write `@rk_win_layout` on `hostId` (`applyLayout` when `hostId === windowParam`, else `setWindowOptions(server, hostId, { "@rk_win_layout": serializeLayoutTree(tree) })` + `navigateToWindow(hostId)`), clear the selection store (`useSelectionStore.getState().clear()`), and focus the first guest tile.

### 5. VS Code-Style `⌥+click` (`Alt+click`) Toggle on Sidebar Tab Rows

- Extend `WindowRow`'s `onRowClick` modifier struct (`app/frontend/src/components/sidebar/window-row.tsx`) from `{ meta, ctrl, shift }` to `{ meta, ctrl, shift, alt }` passing `alt: e.altKey`.
- In `sidebar/index.tsx` `handleWindowRowClick`:
  - When `mods.alt && !mods.meta && !mods.ctrl && !mods.shift` and `onToggleSplitTab` is wired (desktop terminal routes only):
    - Always consume the click (prevent navigation).
    - If `srv === currentServer && winId !== currentWindowId`, call `onToggleSplitTab(srv, winId)`.
    - Otherwise no-op cleanly (does not alter multi-select).
- In `app.tsx` (`handleToggleSplitTab`):
  - If `@targetId/tty` is already in `renderedLayout`: remove it (`closeSurface` + `applyLayout`, or `sendHome(windowParam, addr)` so the return path is consistent).
  - Else: compute `next = addSurface(renderedLayout, { leaf: "tty", home: targetId }, layoutRects, focusedLeafId, storedSizes)`. If `null`, toast `"Not enough room to split another tab"`. Otherwise call `borrowInto(addr, next)` and focus `@targetId/tty`.

### 6. Flyout Card `Open beside` / `Remove from split` Action (`app/frontend/src/components/sidebar/row-flyout-card.tsx`)

- Thread optional `onToggleSplit?: () => void`, `isInCurrentSplit?: boolean`, `splitHostCount?: number`, and `splitAwayHolderName?: string` into `WindowFlyoutContent` (from `WindowRow`).
- Show a compact register line in the card body when relevant:
  - `split hosting N tabs` when `splitHostCount > 1`
  - `split in <holderName>` when `splitAwayHolderName` is set
- Render a `CardActionRow` (`data-testid="row-flyout-split-action"`) when `onToggleSplit` is wired (desktop terminal routes, same workspace, `win.windowId !== currentWindowId`):
  - Label: `"Remove from split"` when `isInCurrentSplit`, else `"Open beside"`
  - Sub-hint: `"⌥+click"` on fine pointers (omitted on coarse pointers)
  - Closes flyout card and invokes `onToggleSplit()`.

### 7. Option 4A Sidebar Split Cues (`app/frontend/src/lib/sidebar-split.ts`, `sidebar/index.tsx`, `window-row.tsx`)

- Add pure, DOM-free `app/frontend/src/lib/sidebar-split.ts` (with colocated unit tests):
  - `deriveSidebarSplitState(sessionsByServer, currentServer, currentWindowId, currentLayout)`:
    - `hostCountByKey: Map<string, number>` — for every window whose parsed `win.layout` contains ≥ 1 foreign leaf, stores the total leaf count (`≥ 2`).
    - `onScreenPartnerKeys: Set<string>` — for the current tab's `currentLayout` on `currentServer`, every foreign leaf's `${currentServer}:${leaf.home}` key.
    - `awayHolderNameByKey: Map<string, string>` — for every window with `win.awayIn?.tty`, maps `${server}:${win.windowId}` → the holder window's display name (falling back to holder windowId).
- Render cues on `WindowRow` (keeping every row in its honest tmux group and index order — no nesting, no height change):
  - **On-screen partner** (`isOnScreenSplitPartner && !highlighted`): soft green wash (`bg-accent-green/10`) + dashed green left border (`border-l-2 border-dashed border-accent-green`) + `text-text-primary`.
  - **Host badge at rest** (`splitHostCount > 1`): compact `◫{N}` badge (`data-testid="row-split-host-badge"`, title `Hosting {N}-tab split`, `text-accent-green`) in the trailing cluster (hidden while row hover-actions show on fine pointers so it never collides with hover icons).
  - **Borrowed badge at rest** (`splitAwayHolderName` present): muted `◫` badge (`data-testid="row-split-away-badge"`, title `In split on {holderName}`, `text-text-secondary`) in the trailing cluster (hidden on hover).

### 8. `Layout: Unsplit all` Palette Action (`app/frontend/src/lib/palette/layout.ts`)

- Export `LAYOUT_UNSPLIT_ALL_ACTION_ID = "layout-unsplit-all"`.
- In `buildLayoutActions`, when the full `layout` contains ≥ 1 foreign leaf (`isForeignLeaf`):
  - Add `Layout: Unsplit all` (`id: "layout-unsplit-all"`), computing the stripped tree (remove every foreign leaf; normalize; fall back to bare `{ leaf: "tty" }` if empty) and invoking `onApply` — returning every borrowed tab home in one layout write without killing any tab.

## Affected Memory

- `run-kit/ui/lenses-and-layout`: (modify) Document full-canvas external drop zones (`externalZoneAt`), multi-select set drag onto `SurfaceLayout`, the `grid` template (N ≥ 4) and foreign-leaf preservation in `applyTemplate`/`cycleTemplate`, `buildMultiTabSplitLayout`, and `Layout: Unsplit all`.
- `run-kit/ui/sidebar`: (modify) Document `SelectionIndicator`'s inline `Split` chip, `Selection: Split view` palette action, `⌥+click` (`Alt+click`) toggle on `WindowRow`, `WindowFlyoutContent`'s `Open beside` / `Remove from split` row and split status line, and Option 4A sidebar split cues (`sidebar-split.ts`, on-screen partner highlight, `◫N` / `◫` badges).
- `run-kit/ui/keyboard-and-palette`: (modify) Document `Selection: Split view (N tabs)` and `Layout: Unsplit all` palette entries.

## Impact

- **Frontend pure modules**: `lib/layout-drop.ts`, `lib/layout-tree.ts`, `lib/surface-layout.ts`, `lib/sidebar-split.ts` (new), `lib/palette/selection.ts`, `lib/palette/layout.ts` + colocated Vitest suites.
- **Frontend components**: `components/surface-layout.tsx`, `components/sidebar/index.tsx`, `components/sidebar/window-row.tsx`, `components/sidebar/row-flyout-card.tsx`, `app.tsx` + colocated component tests.
- **Backend parity**: `app/backend/internal/layoutspec/layoutspec.go` (+ tests / shared fixture table) for the `"grid"` template at N ≥ 4 so TS↔Go template parity holds. No HTTP API or tmux schema changes.
- **E2E & PR Evidence**: Extend `app/frontend/tests/e2e/cross-tab-tiles.spec.ts` (or add a focused spec) and add a `just demo` recording under `app/frontend/tests/demo/` covering full-canvas drag-to-split, `⌥+click`, multi-select `Split`, 2×2 grid, Option 4A sidebar cues, and `Layout: Unsplit all`.

## Open Questions

None — all design decisions were resolved during discussion and validated in `docs/wiki/tab-split-view-studies.html`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Reuse `@rk_win_layout` foreign `@N/tty` leaves (same workspace only) with no new routes or backend endpoints | User explicitly locked "1 Model A - same workspace is ok" in discussion; aligns with Constitution II & IV | S:95 R:90 A:95 D:95 |
| 2 | Certain | Plain clicking a borrowed tab in the sidebar keeps today's away-placeholder navigation (no smart-click) | User explicitly locked "2 Smart click not needed" in discussion | S:95 R:95 A:95 D:95 |
| 3 | Certain | Remove dead center zone for external sidebar drags only (22% top/bottom bands, 50/50 left/right split) while keeping center = swap for internal tile-header drags | Validated against user's screen recording and interactive study `docs/wiki/tab-split-view-studies.html`; preserves internal tile swap semantics | S:90 R:90 A:95 D:90 |
| 4 | Certain | Ship all four entry points: full-canvas single/set drag, Chrome-exact multi-select `Split` chip + palette, VS Code `⌥+click` toggle, and flyout `Open beside` / `Remove from split` | Explicitly requested by user in `/fab-proceed` prompt and verified in study | S:95 R:85 A:95 D:90 |
| 5 | Certain | Use Option 4A for sidebar split cues (keep rows in honest tmux order; soft green wash + dashed left bar on active split partners; compact `◫N` / `◫` badges at rest) | Explicitly requested by user ("Option 4A sidebar split cues") | S:95 R:90 A:95 D:95 |
| 6 | Certain | Add `"grid"` template (2×2 at N=4, balanced 2-row at N≥5) in both TS `layout-tree.ts` and Go `layoutspec.go`, and fix `applyTemplate`/`cycleTemplate` to preserve foreign leaves | User requested 4-tab 2×2 grid template; TS↔Go parity is enforced by `internal/layoutspec` fixture tests; preserving `home` fixes a real bug when cycling multi-tab splits | S:90 R:90 A:95 D:95 |
| 7 | Certain | Do not modify keybinding registry chords (`DEFAULT_BINDINGS`) | User explicitly scoped sibling worktree `staunch-cobra` as owner of `Cmd+T`/`Cmd+D`/`Cmd+O` chord changes; this change adds zero global chords | S:95 R:95 A:95 D:95 |
| 8 | Confident | Multi-select `Split view` releases any guest currently held by a third tab via sequential `returnLayout` calls before writing the anchor tab's layout | Prevents `409 LeafHeldError` from `tmux.CheckLiveInOnePlace` when splitting tabs that were previously borrowed elsewhere, without requiring a new batch-borrow endpoint | S:75 R:85 A:90 D:85 |
| 9 | Confident | `SelectionIndicator`'s inline `◫ Split` chip renders only on desktop fine pointers when ≥ 2 same-server tabs are selected, keeping coarse/mobile and single-select untouched | Matches existing `SelectionIndicator` fine-pointer affordance rule and desktop-only multi-tile surface layout | S:80 R:90 A:90 D:85 |

9 assumptions (7 certain, 2 confident, 0 tentative, 0 unresolved).
