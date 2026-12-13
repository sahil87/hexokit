# Plan: Sidebar Density & Unified WORK Filter Bar

**Change**: 261213-h1iw-sidebar-density-work-filter
**Intake**: `intake.md`

## Requirements

### Sidebar Density: Compact PANE & HOST Registers

#### R1: Compact Register Typography in Sidebar PANE & HOST Panels
`WindowPanel` (`app/frontend/src/components/sidebar/status-panel.tsx`) and `HostPanel` (`app/frontend/src/components/sidebar/host-panel.tsx`) SHALL render their register rows at `text-[10.5px] leading-[14px]` with proportional `12px` icons (`ICON_CLASS_COMPACT`) and `contentClassName="pl-3 pr-1.5 sm:pr-2 pb-1"` (replacing `text-xs` / `14px` icons / `pl-5`). `WindowPanel`'s `PaneRefreshButton` SHALL tighten fine-pointer sizing to `min-w-[20px] min-h-[20px]` with a `12px` SVG icon while preserving `coarse:min-w-[30px] coarse:min-h-[30px]`. `HostMetrics` (`app/frontend/src/components/host-metrics.tsx`) SHALL accept an optional `compact?: boolean` prop (default `false`) so `HostPanel` opts into `text-[10.5px] leading-[14px]` + `ICON_CLASS_COMPACT` while `HostOverviewPage` (`/` HOST HEALTH) and the status-bar flyout retain `text-xs` + `ICON_CLASS`.

- **GIVEN** the desktop sidebar with the `PANE` and `HOST` panels visible
- **WHEN** a tab and host metrics are rendered
- **THEN** both register bodies use `text-[10.5px] leading-[14px]`, `12px` register icons, and `pl-3` left padding
- **AND** `HostOverviewPage` (`HostMetrics` without `compact`) continues rendering at `text-xs` with `14px` icons
- **AND** `MemoryLine`'s block gauge dynamically re-measures character count against the `10.5px` computed font size.

### Sidebar Navigation: Unified WORK Section & Collapsible Multi-Select Filter Bar

#### R2: Unified `WORK` Heading, Header Chrome & Retired `WORKSPACES` Panel
`Sidebar` (`app/frontend/src/components/sidebar/index.tsx`) SHALL retire the standalone top-level `<ServerPanel>` `CollapsiblePanel` mount and rename the tree section heading from `"Groups & Tabs"` to `"Work"` (`<TypedLabel text="Work" className="font-bold uppercase tracking-wide" />`). The `WORK` header SHALL remove the legacy `{currentSession}` readout and `ALL`/`CUR` chip and instead render on the right:
1. A workspace filter toggle button (`data-testid="work-filter-toggle"`, `aria-label="Toggle workspace filter"`, `aria-expanded={filterOpen}`) displaying a funnel icon, latched green when open, subtly tinted with an indicator dot when closed with an active filter, and neutral at rest when closed and showing `All`.
2. When the filter pane is closed and 1+ workspaces are filtered: a compact dismissible pill (`data-testid="work-filter-pill"`) showing `<name>` (for 1 workspace) or `<N> workspaces` (for 2+, with `title` listing the selected workspace names) and a clear button (`×`, `aria-label="Clear workspace filter"`) that resets to `All`.
3. When the filter pane is open and 2+ workspaces are selected: a muted `<N> selected` count indicator.

- **GIVEN** the desktop or mobile sidebar
- **WHEN** `Sidebar` renders
- **THEN** no standalone `WORKSPACES` `CollapsiblePanel` mounts above the tree, and the tree header reads `WORK`
- **AND** clicking `Toggle workspace filter` toggles the collapsible filter pane directly underneath the `WORK` header and persists the open/closed boolean under `hexokit-panel-server` (`panelServerOpen`, default `true`)
- **AND** collapsing the filter pane while filtered to `hexokit-2` surfaces `[hexokit-2 ×]` in the `WORK` header; clicking `×` clears the filter to `All`.

#### R3: Collapsible Headerless Flex-Wrap Workspace Filter Bar
When `filterOpen` is true, `WorkFilterBar` (`app/frontend/src/components/sidebar/work-filter-bar.tsx`) SHALL render a headerless inset strip directly below the `WORK` header containing single-line chips:
- **Desktop**: `flex flex-wrap gap-1` auto-width chips (`min-h-[22px]`, `max-h-[140px] overflow-y-auto` cap).
- **Mobile (`isMobile`)**: single-row horizontal scrollable flex strip (`flex-nowrap overflow-x-auto`, `scrollSnapType: "x mandatory"`, `coarse:min-h-[32px]`).
- **Leading `All` chip** (`data-testid="work-filter-all"`): displays `All` + total window count across all workspaces; active (2px green left stripe + soft green wash) when no workspace subset is filtered.
- **Workspace chips**: each chip renders a `2px` left color stripe (family `rowBorders` color when selected/active; hatched gradient when uncolored external + active; transparent otherwise), family tint fill (`selected` when selected, `base` otherwise), optional `ShieldGlyph` and `ExternalGlyph`, non-truncated workspace name (`text-[10.5px] leading-[14px] font-medium`, `text-text-secondary` for infra/external), a `4px` accent indicator dot when `agent_preset` is set (`title="agent preset: <name>"`), optional compact `WaitingBadge`, and right-aligned tabular `windowCount` (`text-[9.5px]`).
- Each workspace chip SHALL preserve `useServerReorder` drag-reorder, `FlairOverlay`, fine-pointer hover/focus `useRowFlyout` (`ServerCardContent` with `edgeAnchor: true`), `AnchoredSwatchPopover`, and `AnchoredAgentPresetChooser`.

- **GIVEN** multiple workspaces (`hexokit`, `hexokit-2` with preset `pi-gemini` and 2 waiting tabs, `rk-daemon` protected, `default` external)
- **WHEN** the `WORK` filter pane is open
- **THEN** `[All <total>]` and each workspace render as compact single-line chips with full workspace names, left color stripes, glyphs, preset dot, compact waiting badge, and window count
- **AND** hovering a workspace chip on fine pointer opens the shared `ServerCardContent` flyout card and its Change color… / Agent preset… / New group / Protect / Kill workspace actions.

#### R4: Multi-Select Workspace Filter State & Follow-Current Continuity
`useWorkspaceFilter` (`app/frontend/src/hooks/use-workspace-filter.ts`) SHALL manage the active workspace filter set on top of `useSessionsScope()` (`hexokit-panel-sessions-scope`) and a multi-select selection store (`hexokit-work-filter-workspaces`) with reactive pub/sub across subscribers:
- **All state**: empty selection + `sessionsScope === "all"` → all workspaces visible in the tree.
- **Follow-current single-workspace state** (default when unset or `sessionsScope === "current"` with no multi-select pin): narrows the tree to the resolved scope workspace (`resolveScopeServer(currentServer, servers, storedServer, focusedServer)`), automatically following navigation via palette/board/URL; falls back to all workspaces if no scope workspace resolves.
- **Multi-select state**: explicit set of 2+ workspace names (`selectedWorkspaces.length >= 2`), lazily pruned against live `servers`; stays pinned across navigation; if pruning leaves 0 live workspaces, falls back to `All`; if pruning leaves 1 live workspace, transitions to that single workspace.
- **Multi-select click semantics on workspace chips**:
  - Clicking `All` clears multi-select and sets `sessionsScope = "all"`.
  - Clicking an unselected workspace chip adds it to the active filter set:
    - If the resulting set has length 1 (`[name]`): sets `sessionsScope = "current"`, clears multi-select pin, and calls `onSwitchServer(name)` when `name !== currentServer`.
    - If the resulting set has length >= 2: stores the pinned multi-select set without forcing navigation.
  - Clicking an already-selected workspace chip removes it from the active filter set:
    - If the resulting set becomes empty: clears multi-select and sets `sessionsScope = "all"`.
    - If the resulting set drops to 1 (`[remaining]`): sets `sessionsScope = "current"`, clears multi-select pin, and calls `onSwitchServer(remaining)` when `remaining !== currentServer`.
    - If the resulting set still has >= 2: updates the pinned multi-select set.

- **GIVEN** the user is viewing `hexokit-2` in single-workspace filter mode (`sessionsScope === "current"`)
- **WHEN** the user clicks the `lifetracker` chip
- **THEN** both `hexokit-2` and `lifetracker` become selected in the filter bar and both appear in the `WORK` tree
- **WHEN** the user then clicks the `hexokit-2` chip to deselect it
- **THEN** `lifetracker` becomes the sole selected workspace, navigation switches to `lifetracker`, and `sessionsScope` stays `"current"`
- **WHEN** the user clicks `lifetracker` again (or clicks `All`)
- **THEN** the filter clears to `All` (`sessionsScope === "all"`) and every workspace renders in the `WORK` tree.

### Sidebar Tree: Quiet Swatch Workspace Headers & Single-Workspace Hiding

#### R5: Quiet Swatch Row Workspace Headers & Group Indentation
When 2 or more workspaces are visible in the `WORK` tree (`visibleServers.length > 1`), `ServerGroup` (`app/frontend/src/components/sidebar/index.tsx`) SHALL render each workspace header as a **Quiet Swatch Row** (`min-h-[24px] coarse:min-h-[28px]`):
- Clean chrome background at rest (`hover:bg-bg-chrome-raised`), with a subtle family wash ONLY when `isCurrent` is true (no bright neon `borderTop`, no heavy full-opacity slab).
- Soft hairline divider (`border-b border-border/50 last:border-b-0`) between workspace sections.
- Leading chevron button (`▼` / `-90deg`, folds/unfolds groups), followed by a `3px × 12px` rounded vertical color swatch pill (`rounded-[2px]`), followed by the overview button (`text-[11px] font-semibold` normal case, `text-text-primary` when current, `text-text-secondary` for external/infra), inline `AgentPresetMarker`, `ShieldGlyph`, `ExternalGlyph`, optional compact `WaitingBadge`, and right-aligned tabular `windowCount` (`text-[10px] text-text-secondary tabular-nums`).
- Preserves `FlairOverlay`, `useRowFlyout` (`ServerCardContent`), `AnchoredSwatchPopover` (with flair band), `AnchoredAgentPresetChooser`, coarse right-edge status rail (`data-rail-row`, `STATUS_RAIL_WIDTH_PX`), and `role="presentation"` on `<section>`.
- When workspace headers are visible, child `SessionRow` groups SHALL indent by `+8px` (`pl-4` instead of `pl-2`) and the pinned operator row SHALL align accordingly.

- **GIVEN** 2+ workspaces visible in the `WORK` tree (`All` or multi-select)
- **WHEN** the tree renders
- **THEN** each workspace displays a Quiet Swatch header with chevron, `3×12px` color pill, normal-case name, glyphs/preset/waiting badge, and right-aligned tab count, with groups indented beneath it
- **AND** clicking the chevron folds/unfolds that workspace while clicking the name opens `/$server` overview.

#### R6: Hide Redundant Workspace Header When Filtered to a Single Workspace
When the active filter resolves to exactly 1 workspace (`visibleServers.length === 1`), `ServerGroup` SHALL hide its workspace header row, force-open its groups (`isOpen = true`), and render child `SessionRow` groups at un-indented base padding (`pl-2`).

- **GIVEN** the `WORK` tree is filtered to a single workspace (`hexokit-2`)
- **WHEN** the tree renders
- **THEN** no workspace header row renders for `hexokit-2`, its groups render directly under the `WORK` header / filter bar at base `pl-2` indent, and all groups are expanded
- **AND** when a 2nd workspace is added or `All` is selected, Quiet Swatch headers reappear with indented groups.

### Section Rail & Command Palette Parity

#### R7: 3-Button Section Rail & Updated Command Palette Actions
`SIDEBAR_SECTIONS` (`app/frontend/src/hooks/use-sidebar-sections.ts`) SHALL drop `"server"` (`Workspaces`), reducing `SectionRail` (`app/frontend/src/components/sidebar/section-rail.tsx`) to 3 buttons (`Boards · Pane · Host`).
`useGlobalPaletteActions` (`app/frontend/src/hooks/use-global-palette-actions.ts`) SHALL:
- Replace `Panel: Toggle Workspaces` (`panel-toggle-server`) with **`Work: Toggle workspace filter`** (toggling the `WORK` filter pane via `hexokit-panel-server`).
- Update `sessions-scope-toggle` labels to **`Work: Show all workspaces`** / **`Work: Show current workspace only`** (clearing any multi-select pin when toggling).
- Gate `Workspace: Fold/Unfold <name> groups` on workspace headers actually being visible (`visibleServerCount > 1` rather than `ALL` alone, so multi-selected 2+ workspaces are also foldable via palette and 1-workspace filtered views omit fold entries).

- **GIVEN** the user opens the command palette or inspects the bottom-left section rail
- **WHEN** `SectionRail` renders
- **THEN** exactly 3 section buttons (`Boards`, `Pane`, `Host`) render
- **AND** the palette registers `Work: Toggle workspace filter` and `Work: Show all workspaces` / `Work: Show current workspace only` with no broken `Panel: Toggle Workspaces` entry.

### Compact WaitingBadge Variant

#### R8: Compact `WaitingBadge` Size Variant
`WaitingBadge` (`app/frontend/src/components/waiting-badge.tsx`) SHALL support an optional `compact?: boolean` prop rendering `text-[9.5px] leading-none px-1 py-px` so waiting rollups fit cleanly inside `22px` single-line workspace chips and `24px` Quiet Swatch headers without inflating row height. Default (`compact = false`) remains unchanged for session rows, board headers, and Host Overview tiles.

- **GIVEN** a workspace with waiting agents
- **WHEN** `WaitingBadge` renders with `compact` inside a filter chip or Quiet Swatch header
- **THEN** the chip/header keeps its compact single-line height and displays the yellow `N⚠` rollup badge cleanly.

### Design Decisions

#### Unified `WORK` filter bar over separate `WORKSPACES` panel
**Decision**: Fold workspace chips directly into the `WORK` tree section as a headerless collapsible filter bar (`WorkFilterBar`), rename `"Groups & Tabs"` → `"Work"`, and remove `"server"` from the 4-button `SectionRail` (now 3 buttons: `Boards · Pane · Host`).
**Why**: Having both a `WORKSPACES` panel above and a `GROUPS & TABS` tree with a separate `ALL | CUR` toggle created duplicate chrome (~31px header + divider overhead) and a split mental model. One `WORK` section with a header filter toggle (`▽`) reclaims vertical space, gives a natural home for multi-select workspace filtering, and surfaces an inline `[<name> ×]` / `[N workspaces ×]` pill whenever collapsed while filtered.
**Rejected**: Keeping two stacked panels (`WORKSPACES` + `GROUPS & TABS`) with smaller 2-row tiles (still wastes header + divider space and leaves `CUR | ALL` disconnected from the tiles).
*Introduced by*: 261213-h1iw-sidebar-density-work-filter

#### Multi-select click filter layered over `hexokit-panel-sessions-scope` and `hexokit-panel-server`
**Decision**: Reuse `hexokit-panel-server` (`panelServerOpen`) for the filter pane's open/closed boolean and compose `useWorkspaceFilter` on top of `hexokit-panel-sessions-scope` (`"all" | "current"`) plus a local multi-select array (`hexokit-work-filter-workspaces`).
**Why**: Both `panelServerOpen` and `sessionsScope` are already synced across Electron desktop hosts via `viewer-prefs`. Layering multi-select on top preserves cross-host sync, zero-migration compatibility for existing users/tests, and follow-current navigation continuity when filtered to a single workspace, while enabling multi-workspace chip toggling with single click.
**Rejected**: Replacing storage keys outright (breaks Electron cross-host `viewer-prefs` sync and requires desktop-shell schema changes).
*Introduced by*: 261213-h1iw-sidebar-density-work-filter

#### Quiet Swatch workspace headers + hiding single-workspace header
**Decision**: Style multi-workspace tree headers as Quiet Swatch rows (`3×12px` color pill, clean chrome background, soft wash only on current, right-aligned count, indented child groups) and omit the workspace header entirely when the filter narrows to 1 workspace.
**Why**: Full-bleed neon-topped colored slabs overpowered groups/tabs when stacked in `ALL` mode, while repeating a workspace header when filtered to 1 workspace duplicated the active filter chip / collapsed filter pill and wasted 26px.
**Rejected**: Keeping full-bleed slabs (too loud); unified bordered chip headers inside the tree (creates chips-on-chips clutter directly below the filter chips); always rendering a single-workspace header (redundant when 1 workspace is filtered).
*Introduced by*: 261213-h1iw-sidebar-density-work-filter

### Deprecated Requirements

#### Standalone `WORKSPACES` `CollapsiblePanel` (`ServerPanel`) and `server` `SectionRail` toggle
**Reason**: Superseded by `WorkFilterBar` inside the unified `WORK` section, toggled via the `WORK` header's `▽` filter button and `Work: Toggle workspace filter` palette action.
**Migration**: `hexokit-panel-server` now persists the `WORK` filter pane's open/closed state; `hexokit-sidebar-section-server` is ignored harmlessly.

#### `GROUPS & TABS` header `{currentSession}` readout and `ALL`/`CUR` scope chip
**Reason**: Superseded by the `WORK` header's filter toggle button (`▽`), collapsed active-filter pill (`[<name> ×]` / `[<N> workspaces ×]`), and `All` + workspace chips inside `WorkFilterBar`.
**Migration**: `hexokit-panel-sessions-scope` continues to back the `"all"` vs follow-`"current"` states.

## Tasks

### Phase 1: Shared Primitives & Filter State

- [x] T001 [P] Add `ICON_CLASS_COMPACT` and `FilterIcon` to `app/frontend/src/components/sidebar/icons.tsx`, and add opt-in `compact?: boolean` to `app/frontend/src/components/waiting-badge.tsx` <!-- R1, R2, R8 -->
- [x] T002 [P] Implement compact `10.5px / 14px` register typography, `pl-3` padding, and `20px` fine refresh button in `app/frontend/src/components/sidebar/status-panel.tsx`, `app/frontend/src/components/sidebar/host-panel.tsx`, and opt-in `compact` prop in `app/frontend/src/components/host-metrics.tsx` <!-- R1 -->
- [x] T003 [P] Create `app/frontend/src/hooks/use-workspace-filter.ts` composing multi-select workspace filtering over `useSessionsScope` + `hexokit-work-filter-workspaces`, plus `useWorkFilterOpen` over `hexokit-panel-server`, with full unit tests in `app/frontend/src/hooks/use-workspace-filter.test.ts` <!-- R2, R4 -->

### Phase 2: Core UI Implementation

- [x] T004 Create `app/frontend/src/components/sidebar/work-filter-bar.tsx` implementing the headerless flex-wrap (desktop) / horizontal-scroll (mobile) single-line workspace chips (`All` + workspace chips with 2px left stripe, tint, glyphs, preset dot, compact waiting badge, count, drag-reorder, hover flyout card, swatch/preset popovers, flair overlay) and replace/retire `app/frontend/src/components/sidebar/server-panel.tsx` <!-- R3 -->
- [x] T005 Update `app/frontend/src/components/sidebar/session-row.tsx` to accept an optional `indented?: boolean` prop (`pl-4` vs `pl-2` when rendered under visible workspace headers) <!-- R5, R6 -->
- [x] T006 Refactor `app/frontend/src/components/sidebar/index.tsx` to remove `<ServerPanel>`, rename the tree section to `"Work"`, add the `WORK` header filter toggle (`▽`) + collapsed active-filter pill (`[<name> ×]` / `[N workspaces ×]`) + open `N selected` readout + `<WorkFilterBar>`, restyle `ServerGroup` headers as Quiet Swatch rows with right-aligned window counts and compact waiting badges, hide the workspace header (and un-indent groups) when `visibleServers.length === 1`, and indent groups/pinned operator when `visibleServers.length > 1` <!-- R2, R3, R4, R5, R6 -->
- [x] T007 Update `app/frontend/src/hooks/use-sidebar-sections.ts`, `app/frontend/src/components/sidebar/section-rail.tsx`, and `app/frontend/src/hooks/use-global-palette-actions.ts` to drop `"server"` from `SIDEBAR_SECTIONS` (3-button rail), replace `Panel: Toggle Workspaces` with `Work: Toggle workspace filter`, update `sessions-scope-toggle` labels to `Work: Show all/current workspace`, and gate `Workspace: Fold/Unfold` on visible workspace headers <!-- R7 -->

### Phase 3: Tests & Verification

- [x] T008 Update and expand unit tests: `status-panel.test.tsx`, `host-panel.test.tsx`, `host-metrics.test.tsx`, `work-filter-bar.test.tsx` (replacing `server-panel.test.tsx`), `use-sidebar-sections.test.ts`, `section-rail.test.tsx`, `use-global-palette-actions.test.tsx`, `sidebar/index.test.tsx`, and `sidebar/index.core.test.tsx` <!-- R1, R2, R3, R4, R5, R6, R7, R8 -->
- [x] T009 Update affected Playwright e2e specs (`app/frontend/tests/e2e/sessions-scope-toggle.spec.ts`, `sidebar-section-rail.spec.ts`, `multi-server-sidebar.spec.ts`, `workspace-header-overview.spec.ts`, `window-heading.spec.ts`, and `app/desktop/tests/e2e/viewer-prefs.spec.ts`) and add e2e coverage for the `WORK` filter bar, multi-select filtering, collapsed filter pill, Quiet Swatch headers, and compact PANE/HOST registers; run `just lint`, `just test-frontend`, `just test-e2e`, and `just build` <!-- R1, R2, R3, R4, R5, R6, R7, R8 -->

## Execution Order

- T001, T002, T003 are independent and can execute first.
- T004 depends on T001 (compact `WaitingBadge`).
- T006 depends on T001, T003, T004, T005.
- T007 depends on T003 (`useWorkspaceFilter` / `useWorkFilterOpen`).
- T008–T009 run after core implementation (T001–T007).

## Acceptance

### Functional Completeness

- [x] A-001 R1: `WindowPanel` (`PANE`) and `HostPanel` (`HOST`) render register rows at `text-[10.5px] leading-[14px]` with `12px` icons and `pl-3` padding, `PaneRefreshButton` is `20px` fine / `30px` coarse, and `HostOverviewPage` `HostMetrics` stays `text-xs`
- [x] A-002 R2: `Sidebar` has no standalone `WORKSPACES` `CollapsiblePanel`, renders `"Work"` as the tree heading, and provides the `▽` filter toggle button, collapsed `[<name> ×]` / `[<N> workspaces ×]` pill, and open `<N> selected` indicator
- [x] A-003 R3: `WorkFilterBar` renders headerless flex-wrap single-line chips on desktop (horizontal scroll strip on mobile) with `[All <total>]` and workspace chips carrying 2px left stripe, family tint, glyphs, preset dot, compact waiting badge, count, drag-reorder, flair overlay, and hover flyout card
- [x] A-004 R4: Clicking chips toggles workspaces in/out of the filter set; sole newly-selected workspace switches to that workspace; clearing/clicking `All` shows all workspaces; single-workspace mode follows navigation; 2+ selection stays pinned
- [x] A-005 R5: When 2+ workspaces are visible, `ServerGroup` renders Quiet Swatch headers (`3×12px` color pill, clean chrome ground, soft wash on current only, normal-case `11px` name, preset/glyphs/waiting/right-aligned count) with child groups indented `+8px`
- [x] A-006 R6: When filtered to 1 workspace (`visibleServers.length === 1`), the redundant workspace header is hidden, groups are force-open, and groups render at base `pl-2` indent
- [x] A-007 R7: `SectionRail` renders exactly 3 section buttons (`Boards · Pane · Host`), and the command palette exposes `Work: Toggle workspace filter` and `Work: Show all/current workspace` with accurate `Workspace: Fold/Unfold` gating
- [x] A-008 R8: `WaitingBadge` with `compact` renders compact sizing inside filter chips and Quiet Swatch headers without inflating row height

### Behavioral Correctness

- [x] A-009 R4: Legacy `hexokit-panel-sessions-scope` (`"all"` / `"current"`) and `hexokit-panel-server` (`"true"` / `"false"`) values continue working cleanly and syncing through `viewer-prefs`
- [x] A-010 R5: Quiet Swatch workspace headers preserve two click targets (chevron folds, name opens `/$server` overview), hover flyout card, coarse right-edge status rail, and WAI-ARIA `role="presentation"`

### Removal Verification

- [x] A-011 R2: Standalone `ServerPanel` (`WORKSPACES` `CollapsiblePanel`), `"server"` entry in `SIDEBAR_SECTIONS`, `Panel: Toggle Workspaces` palette action, and `GROUPS & TABS` `{currentSession}` + `ALL`/`CUR` header chip are removed with no dead code

### Scenario Coverage

- [x] A-012 R1: Unit tests verify `10.5px / 14px` compact PANE/HOST rendering and default `text-xs` rendering for non-compact `HostMetrics`
- [x] A-013 R4: Unit and Playwright e2e tests exercise single-select, multi-select (2+ chips), deselect-to-1 switch, deselect-to-All, collapsed pill clear (`×`), and filter pane open/close persistence
- [x] A-014 R6: Unit and Playwright e2e tests verify single-workspace header hiding vs Quiet Swatch header display in multi-workspace / All views

### Edge Cases & Error Handling

- [x] A-015 R4: Stale/deleted workspace names in a stored multi-select filter are lazily pruned against live `servers` (falling back to `All` when empty)
- [x] A-016 R3: Mobile viewport renders `WorkFilterBar` as a single-row horizontal scrollable strip without horizontal page overflow

### Code Quality

- [x] A-017 Pattern consistency: New hook (`useWorkspaceFilter`) and component (`WorkFilterBar`) follow existing sidebar pub/sub, memoization, `Tip`, `useRowFlyout`, and Proves/Steps e2e comment conventions
- [x] A-018 Verification gates: `just lint`, `just test-frontend`, `just test-e2e`, and `just build` pass cleanly with zero regressions

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/hooks/use-sessions-scope.ts:isCurrentOnlyScope` — no production callers remain after `Sidebar` and `useGlobalPaletteActions` moved to `useWorkspaceFilter`; only referenced by `use-sessions-scope.test.ts`.
- `app/frontend/src/lib/viewer-prefs-cache.ts:SIDEBAR_SECTION_SERVER_KEY,PANEL_SERVER_HEIGHT_KEY` and `app/frontend/src/lib/viewer-prefs.ts:SERVER_PANEL_HEIGHT_BOUNDS` — no longer written after retiring `ServerPanel` and the `server` section-rail toggle; kept for wire-compatibility with `app/desktop/src/prefs.ts` until desktop prefs drop them.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Reuse `hexokit-panel-server` for `WorkFilterBar` open/closed persistence and compose `useWorkspaceFilter` on top of `hexokit-panel-sessions-scope` (`"all" \| "current"`) + `hexokit-work-filter-workspaces` | Preserves Electron cross-host `viewer-prefs` sync (`panelServerOpen`, `sessionsScope`) and backward compatibility with existing tests/users without touching `app/desktop/src/` | S:90 R:90 A:95 D:90 |
| 2 | Certain | Keep `HostMetrics` `compact` opt-in (`default = false`) so `HostOverviewPage` and the status-bar hover flyout retain `text-xs` | Only sidebar `HostPanel` is height-constrained; Host Overview has ample room | S:85 R:95 A:95 D:90 |
| 3 | Confident | Retire `app/frontend/src/components/sidebar/server-panel.tsx` by replacing it with `work-filter-bar.tsx` (removing dead `ServerPanel` code) | Avoids maintaining unused duplicate tile component; `WorkFilterBar` carries all preserved chip interactions (reorder, flyout, popovers, flair) | S:80 R:85 A:90 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative).
