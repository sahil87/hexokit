# Intake: Sidebar Density & Unified WORK Filter Bar

**Change**: 261213-h1iw-sidebar-density-work-filter
**Created**: 2026-12-13

## Origin

Initiated from a `/fab-discuss` UI density review with user screenshots and an iterative interactive HTML design study (`/tmp/sidebar-density-studies.html`, presented live via `xk present`), culminating in a final approved configuration screenshot (`.uploads/261213062244-image.png`) and handoff via `/fab-proceed` after rebasing onto latest `origin/main` (`40d85f9c7`).

> User prompts (key turns):
> 1. "2 UI exercises. 1) Make the fonts here smaller (in a bid to save space): [screenshot of PANE + HOST sidebar panels] 2) Make the tiles here smaller: [screenshot of WORKSPACES tile grid]"
> 2. "yes show me a quick interactive HTML study"
> 3. "[screenshot of `10.5px / 14px lh + B2 Single-line (flex-wrap)`] This option works. Now on top of this another exercise also. We need to iterate how workspaces show up in the Groups and Tabs tree also. This view: [screenshot of ALL-mode GROUPS & TABS with stacked full-bleed colored workspace slabs]. What are the alternate views? Also - if we make this view better, the heading 'GROUP & TABS' is no longer accurate. Its will become more like 'WORK' or 'SESSIONS' right? As it contains WORKSPACES, GROUPS & TABS."
> 4. "Headerless chips is good!. Maybe we treat that section like 'Filters'. So CUR | ALL also goes to that section. Maybe include it within 'WORK' itself. And filter icon clicking on which shows the filter pane within the WORK section. (Later we can also support selection > 1 chips at the same time)."
> 5. "[screenshot of §5 Prototype with: `10.5px / 14px lh`, B2 flex-wrap chips, Unified `WORK` + Collapsible Filter Bar, Tree style = `1 · Quiet Swatch`, Single-ws header = `Hide when 1 filtered`, Click mode = `Multi-select click`, 3-button bottom rail] All these look good - proceed"

## Why

1. **Vertical space starvation in the sidebar**: On a typical desktop viewport, the `WORKSPACES` 2-row tile grid (~130px with header) plus `PANE` (~140–198px) and `HOST` (~98px) consume ~340–420px of height, squeezing the core `GROUPS & TABS` navigation tree to ~5–6 visible rows.
2. **Oversized telemetry typography**: `PANE` and `HOST` register rows render at `12px / 16px` line-height with a `20px` (`pl-5`) left gutter — larger than the desktop `StatusBar` (`10.5px`) and the same size as their own panel headers, causing `cwd` paths and hostnames to collide with the right edge.
3. **Bloated 2-row workspace tiles**: Each `ServerTile` is ~42px tall (`minmax(72px, 1fr)`) with a full second row that sits mostly empty on workspaces without a preset/waiting badge, while narrow 3-column tiles already clip names (`lifetrac…`, `defau…`, `rk-da…`).
4. **Split-brain between `WORKSPACES` and `GROUPS & TABS` + loud `ALL`-mode slabs**: Workspaces appeared twice — as a separate resizable `WORKSPACES` panel above and again as stacked full-bleed neon-bordered slabs inside `GROUPS & TABS` with a half-coupled `ALL | CUR` button. Folding headerless flex-wrap workspace chips into `WORK` as a collapsible multi-select **Filter Bar**, switching tree headers to **Quiet Swatch** rows (and hiding the redundant header when filtered to 1 workspace), and retiring the duplicate `WORKSPACES` panel reclaims ~42–100+ px of tree height and simplifies the sidebar mental model.

## What Changes

### 1. Compact PANE & HOST Register Typography (`status-panel.tsx`, `host-panel.tsx`, `host-metrics.tsx`, `icons.tsx`)

- **Font scale**: Reduce `WindowPanel` (`PANE`) register body and `HostPanel` (`HOST`) metric rows from `text-xs` (`12px` / `16px` line-height) to **`text-[10.5px] leading-[14px]`** (matching `status-bar.tsx`).
- **Icon scale**: Add a compact icon class (`ICON_CLASS_COMPACT = "text-accent-bright font-bold text-[12px] leading-none"`) used by `WindowPanel` and compact `HostMetrics` so icons stay proportional (+1.5px over 10.5px text) without expanding the 14px line box. Scale the `PrLinkRow` / secondary-PR inline `↗` glyph to `text-[10.5px]`.
- **Body padding**: Pass `contentClassName="pl-3 pr-1.5 sm:pr-2 pb-1"` on `WindowPanel` and `HostPanel` (replacing `CollapsiblePanel`'s default `pl-5 pb-1.5`), reclaiming 8px horizontally and 2px vertically.
- **PANE refresh button**: Tighten fine-pointer dimensions from `min-w-[24px] min-h-[24px]` to `min-w-[20px] min-h-[20px]` with `12px` SVG icon (preserving `coarse:min-w-[30px] coarse:min-h-[30px]` touch target).
- **Opt-in `compact` prop on `HostMetrics`**: `HostMetrics({ metrics, compact = false })` renders `text-[10.5px] leading-[14px]` + `ICON_CLASS_COMPACT` when `compact` is true (`HostPanel`), while keeping `text-xs` + `ICON_CLASS` on `HostOverviewPage` (`/` HOST HEALTH) and the status-bar hover flyout where space is abundant. `MemoryLine`'s existing `ResizeObserver` measures `getComputedStyle(el).fontSize`, so the block gauge automatically expands with more blocks at `10.5px`.

### 2. Unified `WORK` Section & Collapsible Multi-Select Workspace Filter Bar (`sidebar/index.tsx`, `sidebar/work-filter-bar.tsx`, `hooks/use-workspace-filter.ts`)

- **Retire standalone `WORKSPACES` panel**: Remove the top-level `<ServerPanel>` `CollapsiblePanel` mount from `Sidebar` (`sidebar/index.tsx`). Workspace chips move inside the main tree section as its collapsible **Filter Bar**.
- **Heading**: Rename `"Groups & Tabs"` to **`"Work"`** (`<TypedLabel text="Work" className="font-bold uppercase tracking-wide" />`).
- **Header chrome** (replaces the old `{currentSession}` readout and `ALL`/`CUR` button):
  - Left: `WORK` title.
  - Right:
    - When filter pane is **closed** and filter is **active** (1+ workspaces selected): compact dismissible pill — `[<name> ×]` for 1 selected workspace or `[<N> workspaces ×]` for 2+ selected (`title` lists selected workspace names). Clicking `×` clears the filter back to `All`.
    - When filter pane is **open** and 2+ workspaces are selected: muted `<N> selected` indicator.
    - Filter toggle button (`▽` funnel SVG, `data-testid="work-filter-toggle"`, `aria-expanded={filterOpen}`, `aria-label="Toggle workspace filter"`): latched green (`controlClass` toggle/pressed aesthetic) while open; subtle green border + indicator dot when closed with an active filter; neutral at rest when closed and showing `All`.
- **Collapsible Filter Pane** (rendered directly under the `WORK` header when `filterOpen` is true; persisted in localStorage under `hexokit-work-filter-open`, default `true`):
  - Headerless inset strip (`px-1.5 py-1.5 border-b border-border bg-bg-inset/50`).
  - **Desktop**: `flex flex-wrap gap-1` single-line auto-width chips (**B2** layout — no fixed 2-row grid or vertical resize handle; natural height with `max-h-[140px] overflow-y-auto` cap for huge workspace counts).
  - **Mobile (`isMobile`)**: single-row horizontal scrollable flex strip (`flex-nowrap overflow-x-auto`) with `scrollSnapType: "x mandatory"` and `coarse:min-h-[32px]` chips.
  - **`All` chip** (first chip): `[2px left stripe] All <totalWindowCount>`. Active (green left stripe + soft green wash) when the workspace filter set is empty. Clicking `All` clears the workspace filter set.
  - **Workspace chips**: single-line chip (`rounded-[3px] border border-border`, `min-h-[22px]` fine / `coarse:min-h-[32px]`) with:
    - `2px` left color stripe (family `rowBorders` color when selected/active; hatched gradient when uncolored external + active; transparent otherwise).
    - Family tint background (`tint.selected` / `uncoloredSelectedTint.selected` when selected, `tint.base` otherwise).
    - Optional `ShieldGlyph` (protected/daemon) and `ExternalGlyph` (external), full workspace name (`text-[10.5px] leading-[14px] font-medium`, grey for infra/external), `4px` accent dot when `agent_preset` is set (`title="agent preset: <name>"`), optional compact `WaitingBadge`, and right-aligned tabular `windowCount` (`text-[9.5px] text-text-secondary`).
    - Preserves all existing tile interactions: HTML5 drag-reorder (`useServerReorder`), fine-pointer hover/focus flyout card (`ServerCardContent` via `useRowFlyout` with `edgeAnchor: true`, `AnchoredSwatchPopover`, `AnchoredAgentPresetChooser`), and `FlairOverlay`.
- **Multi-select workspace filter state (`useWorkspaceFilter`)**:
  - Persisted workspace filter model replacing the binary `ALL | CUR` scope:
    - Empty selection (`[]`) = **`All`** (shows every workspace in the tree).
    - Non-empty selection (`string[]`) = show only those selected workspaces in the tree (pruned lazily against live `servers`; if all selected workspaces vanish, falls back to `All`).
    - **Multi-select click semantics** (as approved in the §5 screenshot): clicking a workspace chip toggles it in/out of the selected set.
      - When a chip is toggled ON and becomes the sole selected workspace (`selected.length === 1`) and differs from `currentServer`, also call `onSwitchServer(name)` (preserving 1-click workspace switching); when adding a 2nd+ workspace or toggling off, filter the tree without forcing navigation.
      - **Follow-current convenience**: when the filter is in single-workspace follow mode (default initial state when migrating from legacy `"current"` or unset `hexokit-panel-sessions-scope`, or whenever the user selects a single workspace matching `currentServer`), navigating to another workspace via palette/board/URL updates the single-workspace filter to follow the newly active workspace; `All` stays `All` and multi-select (2+ chips) stays pinned.
    - **Migration**: on first read when the new filter storage key is unset, seed from legacy `hexokit-panel-sessions-scope`: `"all"` → `All` (empty set), `"current"` or unset → follow-current (single active workspace).
    - Keep `useSessionsScope` compatibility or update callers (`use-global-palette-actions.ts`, `sidebar/index.tsx`, `viewer-prefs-cache.ts`) cleanly so palette actions and tests stay coherent.

### 3. Quiet Swatch Workspace Tree Headers & Single-Workspace Header Hiding (`sidebar/index.tsx`)

- **Quiet Swatch Row (`ServerGroup` header)** — replaces the loud full-bleed colored slab (`borderTop: 1px solid headerAccent` + full-opacity tint + all-caps):
  - Clean chrome background at rest (`bg-transparent hover:bg-bg-chrome-raised`), with a subtle family wash (`color-mix(in srgb, <accent> 12%, transparent)` or light `tint.base`) ONLY when `isCurrent` is true.
  - Soft hairline separator between workspace sections (`border-b border-border/50 last:border-b-0`).
  - Layout (`min-h-[24px] coarse:min-h-[28px]`):
    - Chevron button (`▼` / rotated `-90deg`, folds/unfolds workspace groups).
    - `3px × 12px` rounded vertical color swatch pill (`rounded-[2px]`, painted with `headerAccent` for colored workspaces or muted border token for uncolored).
    - Name button (opens workspace `/$server` overview): `text-[11px] font-semibold` in normal case (not ALL-CAPS), `text-text-primary` when current, `text-text-secondary` for external/infra or inactive-muted-to-primary on hover.
    - Inline `AgentPresetMarker`, `ShieldGlyph`, `ExternalGlyph`, optional compact `WaitingBadge`, and **right-aligned tabular `windowCount`** (`text-[10px] text-text-secondary tabular-nums`, visible whether collapsed or expanded).
  - Preserves `ServerGroup` contracts: `FlairOverlay`, `useRowFlyout` (`ServerCardContent`), `AnchoredSwatchPopover` (with flair band), `AnchoredAgentPresetChooser`, coarse right-edge status rail (`data-rail-row`, `STATUS_RAIL_WIDTH_PX`), and `role="presentation"` on `<section>`.
- **Group indentation**: When workspace headers are visible, indent `SessionRow` groups by `+8px` (`pl-4` instead of `pl-2`) and offset the pinned operator row accordingly so the 3-level hierarchy (`Workspace > Group > Tab`) reads clearly.
- **Hide single-workspace header**: When the active filter narrows `visibleServers` to **exactly 1 workspace** (`visibleServers.length === 1`), hide the redundant `ServerGroup` header row, force-open its groups, and render groups at the un-indented base `pl-2` padding. (When `visibleServers.length >= 2`, render Quiet Swatch headers with collapsible chevrons and indented groups.)

### 4. Section Rail & Command Palette Alignment (`use-sidebar-sections.ts`, `section-rail.tsx`, `use-global-palette-actions.ts`)

- **Section Rail drops from 4 buttons to 3**: Remove `"server"` (`Workspaces`) from `SIDEBAR_SECTIONS` → `["boards", "pane", "host"]` (`Boards | Pane | Host`).
- **Palette parity (Constitution V)**:
  - Replace `"Panel: Toggle Workspaces"` (`panel-toggle-server`) with **`"Work: Toggle workspace filter"`** (toggling the collapsible filter pane inside `WORK`).
  - Update `"Groups: Show all workspaces"` / `"Groups: Show current workspace only"` (`sessions-scope-toggle`) to **`"Work: Show all workspaces"`** / **`"Work: Show current workspace only"`** wired to the unified workspace filter hook (clearing multi-select back to `All` or narrowing to current workspace).
  - Update `workspaceHeaderActions` (`Workspace: Fold/Unfold <name> groups`) gating so fold actions appear whenever `visibleServers.length > 1` (i.e. when workspace headers are rendered).

## Affected Memory

- `run-kit/ui/sidebar`: (modify) Document the unified `WORK` section with its collapsible multi-select flex-wrap workspace filter bar, Quiet Swatch workspace tree headers, single-workspace header hiding, 3-button `SectionRail`, and compact `10.5px / 14px` `PANE` / `HOST` register typography + `HostMetrics` `compact` prop.
- `run-kit/ui/keyboard-and-palette`: (modify) Update palette action labels/behavior for `Work: Toggle workspace filter`, `Work: Show all workspaces` / `Work: Show current workspace only`, and `Workspace: Fold/Unfold` gating.
- `run-kit/ui/status-signals`: (modify) Note `WindowPanel` / `HostPanel` compact register typography (`10.5px / 14px`, `12px` icons, `pl-3` indent) matching `StatusBar`'s `10.5px` scale.
- `run-kit/ui/routes-and-shell`: (modify) Update any references to the retired 4th `server` section-rail toggle or `ServerPanel` resize corner if present.

## Impact

- **Frontend components**:
  - `app/frontend/src/components/sidebar/status-panel.tsx` (and `.test.tsx`)
  - `app/frontend/src/components/sidebar/host-panel.tsx` (and `.test.tsx`)
  - `app/frontend/src/components/host-metrics.tsx` (and `.test.tsx`)
  - `app/frontend/src/components/sidebar/icons.tsx`
  - `app/frontend/src/components/sidebar/index.tsx` (and `index.test.tsx`, `index.core.test.tsx`)
  - `app/frontend/src/components/sidebar/server-panel.tsx` (and `.test.tsx`) — refactor into / replace with `WorkFilterBar` (or repurpose cleanly)
  - `app/frontend/src/components/sidebar/session-row.tsx` (support optional `indented` prop when under visible workspace headers)
  - `app/frontend/src/components/sidebar/section-rail.tsx` (and `.test.tsx`)
  - `app/frontend/src/components/waiting-badge.tsx` (optional `compact` size variant for chips/headers)
- **Hooks & state**:
  - `app/frontend/src/hooks/use-sidebar-sections.ts` (and `.test.ts`)
  - `app/frontend/src/hooks/use-workspace-filter.ts` (new, + unit tests) and `app/frontend/src/hooks/use-sessions-scope.ts`
  - `app/frontend/src/hooks/use-global-palette-actions.ts` (and `.test.tsx`)
  - `app/frontend/src/lib/viewer-prefs-cache.ts` / `viewer-prefs.ts` (clean handling of retired `panelServerOpen`/`panelServerHeight` or compat preservation without errors)
- **E2E tests & PR evidence**:
  - Existing Playwright e2e specs touching `WORKSPACES` panel, `GROUPS & TABS`, `ALL`/`CUR` scope chip, or the 4-button section rail.
  - New `just demo` web recording (desktop + mobile) with `--before` comparison per Constitution § PR Evidence.
- **No backend changes** — purely frontend UI & viewer-local state.

## Open Questions

- None blocking; all primary visual, layout, and interaction decisions were validated interactively in `/tmp/sidebar-density-studies.html` and approved in `.uploads/261213062244-image.png`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | PANE & HOST body text drops to `10.5px / 14px` lh with `12px` icons, `pl-3` left indent, and compact `20px` fine-pointer PANE refresh button; `HostMetrics` keeps `text-xs` on Host Overview via opt-in `compact` prop | Discussed — user approved exact `10.5px / 14px` preview in `.uploads/261213030734-image.png` and `.uploads/261213062244-image.png`; matches `status-bar.tsx` scale | S:95 R:95 A:95 D:95 |
| 2 | Certain | Retire standalone `WORKSPACES` `CollapsiblePanel`, rename tree heading from `GROUPS & TABS` to `WORK`, and fold headerless B2 flex-wrap chips (`All` + workspaces) into a collapsible Filter Pane toggled by `▽` in the `WORK` header | Discussed — explicitly proposed by user and approved in §5 prototype screenshot `.uploads/261213062244-image.png` | S:95 R:85 A:95 D:95 |
| 3 | Certain | Use Quiet Swatch Row (`3×12px` color pill, clean chrome ground, soft wash only on current, right-aligned count, indented child groups) for visible workspace headers, and hide the workspace header when filtered to a single workspace | Discussed — user selected `1 · Quiet Swatch` and `Hide when 1 filtered` in `.uploads/261213062244-image.png` | S:95 R:90 A:95 D:95 |
| 4 | Certain | Filter chips use multi-select click (clicking toggles workspace in/out of filter set; `All` clears; clicking sole newly-selected workspace also switches to it) and Section Rail drops from 4 to 3 buttons (`Boards · Pane · Host`) | Discussed — user selected `Multi-select click` and approved `1 PANEL · 3-BTN RAIL` in `.uploads/261213062244-image.png` | S:95 R:85 A:90 D:90 |
| 5 | Confident | Follow-current behavior when 1 workspace is filtered: navigating to another workspace via palette/board/URL follows that workspace when in single-workspace follow mode, while `All` stays `All` and multi-select (2+) stays pinned; seed initial filter from legacy `hexokit-panel-sessions-scope` | Strong continuity with existing `CUR` UX and zero disruption for existing users; reversible in hook logic | S:75 R:85 A:85 D:80 |
| 6 | Confident | Command palette replaces `Panel: Toggle Workspaces` with `Work: Toggle workspace filter` and updates `Groups: Show all/current workspace` to `Work: Show all/current workspace` | Required by Constitution V (every UI control registered in palette); preserves keyboard parity | S:80 R:90 A:95 D:90 |
| 7 | Confident | Preserve drag-reorder (`useServerReorder`), hover flyout card (`ServerCardContent`), color/preset popovers, and `FlairOverlay` on the new flex-wrap workspace chips, and use horizontal single-row scroll on mobile (`isMobile`) | Preserves all existing `ServerPanel` functionality without regressions on desktop or mobile | S:75 R:85 A:90 D:85 |
| 8 | Confident | Default `filterOpen` to `true` so workspaces remain immediately visible/clickable on first load while allowing 1-click collapse via `▽` | Matches the approved §5 screenshot (`pane open`) and avoids hiding workspace switching from existing users | S:80 R:95 A:85 D:80 |

8 assumptions (4 certain, 4 confident, 0 tentative, 0 unresolved).
