# Plan: Two-Row Desktop Chrome (Stacked on PR #1380)

**Change**: 261215-h889-two-row-desktop-chrome
**Intake**: `intake.md`

## Requirements

### Desktop Shell & Chrome Geometry

#### R1: 32 px + 36 px Two-Row Top Chrome Lockstep
Row 1 (window title bar / host strip) MUST be `32 px` tall in both the Electron desktop shell and the web browser, and Row 2 (sidebar head + agent/page bar) MUST be `36 px` tall (`35 px` inner + `1 px` bottom border), totaling `68 px`. Electron's native `titleBarOverlay.height` (`STRIP_HEIGHT_PX` in `app/desktop/src/strip.ts`), `app/desktop/src/welcome/welcome.html`, and the SPA's `SHELL_STRIP_HEIGHT_PX` (`app/frontend/src/lib/shell-strip.ts`) and `BrowserHostStrip` (`h-8`) MUST stay in exact lockstep at `32 px`.

- **GIVEN** the app is open on desktop (Electron macOS, Electron Linux/Windows, or web browser)
- **WHEN** the two-row chrome renders
- **THEN** Row 1 measures `32 px` tall, Row 2 measures `36 px` tall, and Electron's `titleBarOverlay` height matches `32 px` on Linux/Windows.

#### R2: Persistent Row 1 Across All Desktop Routes with Chrome OS Symmetry
Row 1 SHALL mount on EVERY non-popout, non-zen desktop route (Single Terminal, Split Terminal, Workspace Overview, Board, and Host `/`) in both Electron (`ShellTitlebarStrip`) and Browser (`BrowserHostStrip`). OS system window controls SHALL act strictly as outer corner insets (`paddingLeft` on macOS, `paddingRight` on Linux/Windows, `0` in Browser), keeping internal control order identical across all platforms:
- **Left**: `[SidebarToggle]` (`aria-label="Toggle navigation"`, omitted only on Host `/` where `hasSidebar === false`) → `[‹ ›]` (`HistoryNav` Back/Forward, visible on desktop) → active host `Nameplate` + `HostDetails` trigger (`[■] <name> ●` over `OS · Link · N agents` with lit accent band).
- **Center**: flexible Electron drag region (`rk-shell-drag`).
- **Right**: `[+ Tab ▾]` (`NewSplitButton`, or `[+ Workspace]` on Host `/`) → route-specific fit candidates (`SurfaceToggleGroup`, `OpenButton`, Board autofit/split, `UpdateChip`) → pinned vertical three-dots **`⋮`** overflow menu button (`aria-label="More controls"`, replacing the `⌄` chevron on desktop) whose menu groups `VIEW` / `TAB` / `APP` actions including Operator, Find, Export disclosure, Layout, Zoom, Copy pane ID, Copy tab link, Expand/Collapse status bar, Refresh, What's new, Settings, and Help.

- **GIVEN** a desktop user switches between Terminal, Split, Workspace Overview, Board, and Host `/` routes or collapses the sidebar
- **WHEN** Row 1 renders
- **THEN** `[SidebarToggle]` (on sidebar routes), `[‹ ›]`, active host nameplate, `[+ Tab ▾]` (or `[+ Workspace]` on `/`), and `[⋮]` remain anchored in Row 1 with identical left-to-right order across macOS, Linux, Windows, and Browser.

### Host Switcher Placement & Folding

#### R3: Width-Adaptive Folded Host Squares in Sidebar Top + Quick Switcher Fallback
In the Electron desktop shell, host switching state (`servers`, active/hover peek, reorder, `HostMenu`, `HostActionsPopover`) SHALL be shared via a `ShellHostsContext` between Row 1 and Row 2.
- When the sidebar is open on desktop (`!isMobile && hasSidebar && sidebarOpen`), `SidebarHead` (Row 2 left, matching `sidebarWidth`) SHALL render `[⬡ HexoKit]` anchored left and a **width-adaptive folded `HostSquares`** group on the right (`ml-auto`):
  - A `ResizeObserver` on `SidebarHead` measures available width and computes how many squares fit via a pure helper in `app/frontend/src/lib/shell-strip.ts`.
  - The active host square MUST always stay pinned visible (never folded).
  - When `servers.length > maxVisible`, overflowing hosts fold into a `●+N` button that opens the existing `HostMenu` alongside the `+` add-host button.
  - Hovering any square in `SidebarHead` MUST preview (`peek`) that host in the Row 1 `Nameplate`; clicking an inactive square switches host; clicking the active square opens `HostActionsPopover`; drag-reorder and keyboard navigation continue to work on visible squares.
- In Browser mode (`!isShell()`), `SidebarHead` SHALL render `[⬡ HexoKit]` without host squares.
- When the sidebar is closed (`!sidebarOpen`) or on Host `/` (`!hasSidebar`), Row 2 left SHALL show the compact `[⬡]` brand anchor (Host home `/`, `[⬡ HexoKit]` on `/`), and clicking the Row 1 host nameplate (`HostDetails` popover) SHALL render a compact **Switch Host** square strip at the top of the popover when in Electron with multiple hosts.

- **GIVEN** an Electron window connected to 7+ hosts with the sidebar open
- **WHEN** the user resizes the sidebar narrower or wider
- **THEN** the active host square remains visible, visible squares adapt dynamically, overflow hosts fold into `●+N` opening `HostMenu`, and hovering a square peeks its name/facts in Row 1's nameplate.
- **GIVEN** the user closes the sidebar or navigates to Host `/`
- **WHEN** the user clicks the Row 1 host nameplate
- **THEN** the `HostDetails` popover opens with a quick host-switcher strip at the top allowing 1-click host switching.

### Agent Bar & Inline Rename

#### R4: Tab-Name-First Agent Bar with Zero-Shift Inline Rename and Split Details Targets
On single-terminal desktop tabs (`showAgentTab`), `TerminalHeading` (Row 2 main) SHALL lead with the **Tab name** (`win.name`) rather than the CLI name, with split click targets:
- **Pinned icon + inline rename**: `<StatusDot win={win} server={server} isSelected />` SHALL render as a fixed sibling *outside* the rename `<button>` / `<input>` swap. Clicking the tab name (or invoking `Window: Rename` via `⌘K` / `⋮`) enters inline rename without hiding or shifting `<StatusDot>` or causing the tab text to jump horizontally (Enter/blur commits, Escape cancels).
- **Split Agent Details triggers**:
  - A compact `[CLI · model]` chip (e.g. `Pi · opus`, hidden at narrow container width `≤ 640 px`) renders beside the tab name; when `model || usage` is present, clicking it opens the **Agent Details** `DetailsPopover` (Model, Reasoning effort, Context used, Tokens, Speed).
  - The right-aligned live usage readout (`11% · 68 t/s`) SHALL ALSO open the **Agent Details** `DetailsPopover` on click so details remain 1-click reachable at narrow widths.
- Independent copyable Git branch (`⑂`), copyable short folder (`📁`, copies full path, red `deleted` indicator on `cwdMissing`), and single-terminal `PaneSegment` + `PopOutButton` MUST remain preserved from PR #1380.

- **GIVEN** a desktop terminal tab named `review-ashish-ui-pr` running `Pi` (`opus`, `11%`, `68 t/s`)
- **WHEN** the user clicks `review-ashish-ui-pr`
- **THEN** inline rename activates while the `<StatusDot>` icon stays visible at the exact same x-coordinate and the text does not shift.
- **WHEN** the user clicks either the `Pi · opus` chip or the `11% · 68 t/s` readout
- **THEN** the Agent Details popover opens showing Model, Reasoning effort, Context used, Tokens, and Speed.

### Expandable Bottom StatusBar

#### R5: Snug Sidebar Footer Default with `›` / `‹` Expand-Collapse StatusBar
On desktop sidebar-bearing routes, the bottom `StatusBar` SHALL default to **collapsed / snug** (`statusBarExpanded = false`, persisted per viewer in `localStorage` under `hexokit-status-bar-expanded`):
- **Collapsed (default)**: Full-width `StatusBar` is omitted on desktop terminal/workspace/board routes (Zen mode still forces StatusBar visible for its exit control; Host `/` has no sidebar so keeps its StatusBar). The sidebar footer mounts `<SectionRail showSettings statusBarToggle="expand" onToggleStatusBar={...} />`, rendering a rightmost **`›`** button (`aria-label="Expand status bar"`) immediately after `[⊞][◫][∿]`.
- **Expanded (`statusBarExpanded === true`)**: Full-width `StatusBar` renders across the bottom of the shell. When the sidebar is open, its left `SectionRail` renders **`‹`** (`aria-label="Collapse status bar"`) as the rightmost rail button.
- **Sidebar collapsed + StatusBar expanded**: When `!sidebarOpen && statusBarExpanded`, `StatusBar` SHALL render the **`‹`** collapse button **left-aligned** at the far left of the StatusBar (beside a compact `⚙ Settings` trigger) so the user can collapse the StatusBar without reopening the sidebar.
- **Keyboard & Menu parity (Constitution V)**: Command palette (`lib/palette/view.ts`) SHALL register `View: Expand status bar` / `View: Collapse status bar`, and the `⋮` menu's `VIEW` section SHALL include a matching toggle row.
- PR #1380's viewer-local tmux bottom status hiding (`hideTmuxStatus`) SHALL remain gated on `showAgentTab && sidebarOpen && currentSession?.bottomStatus === true`.

- **GIVEN** a fresh desktop terminal session (default `statusBarExpanded = false`) with sidebar open
- **WHEN** the user clicks **`›`** at the right end of the sidebar footer rail
- **THEN** the full-width `StatusBar` expands across the bottom with **`‹`** in the rail.
- **WHEN** the user then collapses the sidebar while the StatusBar is expanded
- **THEN** **`‹`** appears left-aligned on the StatusBar and clicking it collapses the StatusBar cleanly.

### Posture Preservation & Verification

#### R6: Preserve Non-Target Postures & Pass All Quality Gates
Mobile (`< sm` / coarse pointer), Zen mode, Chrome-less pop-outs (`?pop=`), and Split multi-tile per-tile headers MUST keep working without regressions. All Go lint/tests, frontend typecheck/unit tests, browser E2E, Electron E2E, and Control Gallery screenshot tests MUST pass, and `docs/wiki/two-row-desktop-chrome-studies.html` + `docs/specs/index.md` MUST be preserved in the change.

- **GIVEN** the stacked change on top of `feat/minimal-ui`
- **WHEN** the test suites run (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, Electron E2E, `just build`)
- **THEN** all checks pass with zero regressions and new tests cover R1–R5.

### Design Decisions

#### Lift Electron Host State into `ShellHostsContext`
**Decision**: Extract host list, hover-peek, active-host actions, and overflow menu state out of `ShellTitlebarStrip` into a shared `ShellHostsContext` wrapping `AppLayoutContent` when `isShell()`.
**Why**: Row 1 (`Nameplate` peek + `HostDetails` fallback switcher) and Row 2 (`SidebarHead` width-adaptive folded `HostSquares`) both need synchronized access to the same host list, hover-peek state, and popovers without duplicate IPC listeners or prop drilling through `TopBarSlotContext`.
**Rejected**: Duplicating `listShellServers` listeners in `SidebarHead` (causes double IPC subscriptions and breaks hover-peek into Row 1's nameplate).
*Introduced by*: 261215-h889-two-row-desktop-chrome

#### Split Inline-Rename and Agent-Details Targets on the Agent Bar
**Decision**: Keep `<StatusDot>` outside the inline-rename `<button>`/`<input>` swap on the tab name, and bind Agent Details `DetailsPopover` to both the `[CLI · model]` chip and the right-aligned `[% · t/s]` usage pill.
**Why**: Preserves `main`'s 1-click inline tab rename muscle memory with zero horizontal text jump while keeping Agent Details 1-click reachable at every width (including narrow widths where the inline model chip hides).
**Rejected**: Making the whole heading open Agent Details and burying rename in `⌘K` (breaks multi-tab rename workflow where 5 tabs share the same CLI).
*Introduced by*: 261215-h889-two-row-desktop-chrome

## Tasks

### Phase 1: Setup & Geometry Constants

- [x] T001 Update `SHELL_STRIP_HEIGHT_PX` to `32` in `app/frontend/src/lib/shell-strip.ts`, add pure width-adaptive host-square folding helper (`computeVisibleHostSquares`), and add unit tests in `app/frontend/src/lib/shell-strip.test.ts` <!-- R1 --> <!-- R3 -->
- [x] T002 [P] Update Electron `STRIP_HEIGHT_PX` to `32` in `app/desktop/src/strip.ts` and `app/desktop/src/welcome/welcome.html` (plus any unit tests asserting `28` in `app/desktop/src/`) <!-- R1 -->
- [x] T003 [P] Add persisted viewer preference hook `useStatusBarExpanded` (`hexokit-status-bar-expanded`, default `false`) in `app/frontend/src/hooks/use-status-bar-expanded.ts` (with unit tests in `app/frontend/src/hooks/use-status-bar-expanded.test.ts`) and register `View: Expand/Collapse status bar` in `app/frontend/src/lib/palette/view.ts` <!-- R5 -->

### Phase 2: Core Implementation

- [x] T004 Create `app/frontend/src/components/desktop-shell/shell-hosts-context.tsx` lifting host list, `selectHost`, `reorderHost`, `hoverId`/`peek`, `HostMenu`, and `HostActionsPopover` state out of `titlebar-strip.tsx`, and support width-adaptive folded rendering (`maxVisible` + `●+N` overflow trigger) in `app/frontend/src/components/desktop-shell/host-squares.tsx` <!-- R3 -->
- [x] T005 Refactor `ShellTitlebarStrip` and `BrowserHostStrip` in `app/frontend/src/components/desktop-shell/titlebar-strip.tsx`, `Nameplate` in `app/frontend/src/components/desktop-shell/nameplate.tsx`, and `HostDetails` in `app/frontend/src/components/host-details.tsx` for `32 px` height, `leftSlot` + `toolRef` portals, optional color swatch on `Nameplate`, and quick host-switcher strip in `HostDetails` when `!sidebarOpen || !hasSidebar` <!-- R1 --> <!-- R2 --> <!-- R3 -->
- [x] T006 Refactor `app/frontend/src/components/top-bar.tsx`, `app/frontend/src/components/top-bar-icons.tsx`, `app/frontend/src/components/top-bar-overflow-menu.tsx`, and `app/frontend/src/globals.css`: persistent Row 1 portals across all desktop routes (`[SidebarToggle]` + `[‹ ›]` in `leftSlot`; `[+ Tab ▾]` / `[+ Workspace]` + fit candidates + vertical three-dots `⋮` trigger in `toolSlot`), `36 px` Row 2 height, `SidebarHead` hosting `[⬡ HexoKit]` + `ResizeObserver`-driven folded `HostSquares` (and `[⬡]` fallback when sidebar closed), and status-bar toggle row in the `⋮` `VIEW` section <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R5 -->
- [x] T007 Update `TerminalHeading` in `app/frontend/src/components/minimal-terminal.tsx` and `WindowHeading` in `app/frontend/src/components/top-bar.tsx` to render Tab-name-first with `<StatusDot>` pinned outside the inline-rename swap (zero horizontal text shift), a clickable `[CLI · model]` chip, and a clickable live usage pill (`% · t/s`) both opening the Agent Details `DetailsPopover` <!-- R4 -->
- [x] T008 Update `SectionRail` (`app/frontend/src/components/sidebar/section-rail.tsx`), `Sidebar` (`app/frontend/src/components/sidebar/index.tsx`), `StatusBar` (`app/frontend/src/components/status-bar.tsx`), and `app/frontend/src/app.tsx` / `app/frontend/src/components/board-page.tsx` to wire the snug-default expandable bottom `StatusBar` with `›` / `‹` rail button and left-aligned `‹` when sidebar is closed while StatusBar is expanded <!-- R5 -->

### Phase 3: Integration, Tests & Edge Cases

- [x] T009 Update and add Vitest unit tests covering Row 1/Row 2 portals, folded host squares, zero-shift inline rename + split Agent Details clicks, and expandable `StatusBar` (`app/frontend/src/components/minimal-terminal.test.tsx`, `app/frontend/src/components/top-bar.test.tsx`, `app/frontend/src/components/status-bar.test.tsx`, `app/frontend/src/components/sidebar/section-rail.test.tsx`, `app/frontend/src/components/desktop-shell/nameplate.test.tsx`) <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- R5 -->
- [x] T010 Update existing Playwright browser & Electron E2E specs and expand `app/frontend/tests/e2e/minimal-ui.spec.ts` + `app/desktop/tests/e2e/viewer-prefs.spec.ts` (including JSDoc **Proves:**/**Steps:** intent comments per Constitution) to verify all two-row desktop chrome behaviors, host-square folding/peek, zero-shift inline rename, split Agent Details, and `›`/`‹` expandable StatusBar (including sidebar-closed left-aligned `‹`) <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R6 -->
- [x] T011 Run full verification gates (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, Electron desktop tests, `just build`) and fix any failures or control-gallery baseline drift <!-- R6 -->

## Execution Order

- T001–T003 can execute first (T002 and T003 parallel with T001).
- T004 blocks T005 and T006 (shared `ShellHostsContext` and folded `HostSquares`).
- T005 and T006 wire Row 1/Row 2 layout before T007 (Agent Bar rename/details) and T008 (StatusBar expand/collapse) integrate cleanly into `app.tsx`.
- T009–T011 verify the integrated stack end-to-end.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `SHELL_STRIP_HEIGHT_PX` (`32`), `STRIP_HEIGHT_PX` (`32`), `welcome.html` (`32px`), `BrowserHostStrip` (`h-8`), and desktop Row 2 (`36 px` total) match the `32 + 36 = 68 px` two-row budget
- [x] A-002 R2: Row 1 mounts consistently on every non-popout, non-zen desktop route (Terminal, Split, Workspace, Board, Host `/`) with `[SidebarToggle]` (on sidebar routes) + `[‹ ›]` + active host nameplate on the left, drag region in the center, and `[+ Tab ▾]` (or `[+ Workspace]` on `/`) + route tools + vertical three-dots `[⋮]` on the right, using identical order across macOS, Linux/Windows, and Browser
- [x] A-003 R3: In Electron with sidebar open, `SidebarHead` displays `[⬡ HexoKit]` + width-adaptive folded host squares with the active square pinned visible, `●+N` opening `HostMenu`, `+` add-host button, and hover-peek updating Row 1's nameplate; Browser mode shows `[⬡ HexoKit]` only
- [x] A-004 R3: When sidebar is closed or on Host `/`, Row 2 left renders `[⬡]` (`[⬡ HexoKit]` on `/`) and clicking Row 1's host nameplate opens `HostDetails` with a quick host-switcher strip at the top (Electron multi-host)
- [x] A-005 R4: Desktop single-terminal `TerminalHeading` displays Tab name first with `<StatusDot>` pinned outside the inline-rename `<button>`/`<input>` swap (no horizontal icon/text shift during rename) and opens Agent Details `DetailsPopover` from both the `[CLI · model]` chip and the right-side `[% · t/s]` usage pill
- [x] A-006 R5: Desktop bottom `StatusBar` defaults to collapsed (`statusBarExpanded = false`) with `SectionRail` in the sidebar footer ending in a `›` expand button; clicking `›` expands the full-width `StatusBar` with `‹` collapse; collapsing the sidebar while StatusBar is expanded renders `‹` left-aligned on the StatusBar; palette (`⌘K`) and `⋮` menu both expose Expand/Collapse status bar

### Behavioral Correctness

- [x] A-007 R2: Operator stays inside the `⋮` menu (not in-bar) and Back/Forward (`‹ ›`) buttons remain visible and functional on desktop Row 1 across routes
- [x] A-008 R4: Copyable Git branch (`⑂`), copyable short folder (`📁`, full path copied, deleted cwd flagged), and single-terminal `PaneSegment` + `PopOutButton` continue working as in PR #1380
- [x] A-009 R5: Viewer-local tmux bottom status hiding (`hideTmuxStatus`) remains active while `showAgentTab && sidebarOpen && currentSession?.bottomStatus === true` and restores when sidebar closes or tmux prompt activates

### Scenario Coverage

- [x] A-010 R3: Unit and E2E tests verify host-square folding as sidebar width changes, active-square pinning, `●+N` overflow menu, hover-peek, and closed-sidebar quick switcher
- [x] A-011 R4: Unit and E2E tests verify inline rename via click keeps `<StatusDot>` visible at the same x-position and clicking both `[CLI · model]` and `[% · t/s]` opens Agent Details
- [x] A-012 R5: Unit and E2E tests verify `›` expands StatusBar, `‹` collapses StatusBar, sidebar-closed + expanded StatusBar renders left-aligned `‹`, and preference persists across reload

### Edge Cases & Error Handling

- [x] A-013 R6: Mobile (`< sm` / coarse), Zen mode (keeps StatusBar exit button), Pop-outs (`?pop=`), and Split multi-tile layouts (per-tile headers) remain intact with no regressions
- [x] A-014 R6: Narrow desktop viewports (`640–1024 px`) degrade gracefully without overlapping Row 1 or Row 2 controls, keeping `[⋮]` and `[SidebarToggle]` clickable and `[% · t/s]` opening Agent Details when `[CLI · model]` hides

### Code Quality

- [x] A-015 Pattern consistency: New components, hooks, and CSS follow existing HexoKit conventions (`controlClass`, `DetailsPopover` with `useOccludes("transient")`, no polling, no raw casts, comments explain constraints/invariants only)
- [x] A-016 No unnecessary duplication: Reuses existing `HostSquares`, `HostMenu`, `HostActionsPopover`, `DetailsPopover`, `SectionRail`, `StatusBar`, and `TopBar` overflow machinery
- [x] A-017 Test intent comments: Every new or modified Playwright `test()` carries a JSDoc `Proves:` + `Steps:` block per Constitution § Test Intent Comments
- [x] A-018 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, Electron E2E, and `just build` all pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- Blueprint study `docs/wiki/two-row-desktop-chrome-studies.html` and its index row in `docs/specs/index.md` are part of this change.

## Deletion Candidates

- `app/frontend/src/components/desktop-shell/key-hint-pill.tsx` (`KeyHintPill`) — removed from `ShellTitlebarStrip`; zero runtime call sites remain.
- `app/frontend/src/lib/shell-strip.ts:308-315` (`keyHintLabel`, `keyHintTip`) — only imported by the now-unused `KeyHintPill`.
- `app/frontend/src/globals.css:664-688` (`.rk-strip-pill` rules) — styling for the removed `KeyHintPill`.
- `app/frontend/src/components/top-bar.tsx:2410,2420,2627` (`WindowHeading` `display` prop) — superseded by `renderDisplay`; zero call sites remain.
- `app/frontend/src/components/top-bar.tsx:488-581` (`SidebarHead` non-`twoRowDesktop` branch) — production desktop routes always pass `leftSlot`/`toolSlot` (`twoRowDesktop=true`) and mobile never mounts `SidebarHead`; only legacy standalone unit tests still exercise it.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Extract shared `ShellHostsContext` for Row 1 (`Nameplate`/`HostDetails`) and Row 2 (`SidebarHead` folded `HostSquares`) | Avoids duplicate Electron IPC listeners and preserves live hover-peek across Row 1 and Row 2 | S:90 R:85 A:95 D:90 |
| 2 | Confident | Keep `HostDetails` quick host-switcher strip shown in Electron whenever `(!sidebarOpen || !hasSidebar) && servers.length > 1` | Gives 1-click host access when sidebar is hidden or absent without cluttering single-host/browser installs | S:80 R:90 A:90 D:85 |
| 3 | Confident | Keep `NewSplitButton` (`+ Tab ▾` / `+ Workspace`) leading the Row 1 right cluster directly inside `ToolSlot` before `SurfaceToggleGroup` | Keeps overflow fitting accurate in one measurement container and isolates `+ Tab` for the upcoming `⌘T`/`⌘N` overhaul | S:85 R:90 A:90 D:90 |
| 4 | Confident | Render the vertical three-dots (`⋮`) glyph via a dedicated `MoreVerticalGlyph` in `top-bar-icons.tsx` on desktop while preserving `aria-label="More controls"` | Preserves accessible name and test selectors while visually upgrading the overflow trigger to Chrome-style `⋮` | S:85 R:95 A:95 D:95 |

4 assumptions (1 certain, 3 confident, 0 tentative).
