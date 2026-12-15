# Intake: Two-Row Desktop Chrome (Stacked on PR #1380)

**Change**: 261215-h889-two-row-desktop-chrome
**Created**: 2026-12-15

## Origin

> Conversational `/fab-discuss` design session reviewing PR #1380 (`feat/minimal-ui`, Ashish Yadav's compact desktop terminal layout) against `main` on real macOS (7+ hosts) and Linux/Windows Chrome vertical-tabs geometry, iterating across three live interactive HTML workbench passes saved to `docs/wiki/two-row-desktop-chrome-studies.html`.
>
> User directive: "save the blueprint. Then proceed with the changes, stacked on feat/minimal-ui"

Key decisions settled interactively in the session:
- **Stacking**: Build stacked directly on top of `feat/minimal-ui` (PR #1380 head `45457c513`), keeping PR #1380's backend `bottomStatus`, viewer-local `ViewerFitAddon` + `clip-path` tmux status hiding, `DetailsPopover`, `HostDetails`, `PaneSegment`, `PopOutButton`, `BrowserHostStrip`, and More Controls grouping (`VIEW` / `TAB` / `APP`) with Operator inside the menu.
- **Row heights**: `32 px` Row 1 + `36 px` Row 2 = `68 px` total (matching PR #1380's `28 + 40 = 68 px` budget while giving macOS traffic lights, the 2-line host nameplate, and controls clean vertical breathing room; `STRIP_HEIGHT_PX` in `app/desktop/src/strip.ts`, `welcome.html`, and `SHELL_STRIP_HEIGHT_PX` in `app/frontend/src/lib/shell-strip.ts` all update in lockstep from `28` → `32`).
- **OS window-control symmetry (Chrome pattern)**: OS system controls are purely outer corner insets (`paddingLeft` for macOS traffic lights, `paddingRight` for Linux/Windows `titleBarOverlay`, zero in browser). Every HexoKit control sits in the exact same left-to-right order across macOS, Linux, Windows, and Browser.
- **Persistent Row 1 across ALL desktop routes** (Terminal, Split, Workspace, Board, Host `/`):
  - Left (after macOS inset): `[SidebarToggle]` (on sidebar-bearing routes) · `[‹ ›]` (History Back/Forward, restored from `main`) · active host nameplate (`[■] <name> ●` over `OS · Link · N agents` with lit honeycomb/accent band; click → `HostDetails` popover).
  - Center: clean Electron drag region.
  - Right (before Linux/Win inset): `[+ Tab ▾]` (or `[+ Workspace]` on Host `/`; isolated here ahead of the future `⌘T`/`⌘N` unified launcher overhaul) · `[>_ {} ://]` (terminal routes) · `[Open ▾]` (terminal routes) · `[⋮]` (three-dots menu button replacing the `⌄` chevron).
- **Host squares move from Row 1 to Sidebar Top (Row 2 left)**:
  - Sidebar Head renders `[⬡ HexoKit]` anchored left + **width-adaptive folded host squares** on the right (in Electron desktop shell; Browser mode renders `[⬡ HexoKit]` alone). The active host square is always pinned visible; remaining width fits as many squares as cleanly fit (measured via `ResizeObserver` on the resizable sidebar), folding overflow into a `●+N` trigger that opens the existing `HostMenu` plus the `+` add-host button. Hovering any square continues to preview (`peek`) that host in the Row 1 nameplate; clicking switches hosts; clicking the active square opens `HostActionsPopover`; keyboard / drag-reorder contracts from `HostSquares` remain intact.
  - When the sidebar is closed (`!sidebarOpen`) or on Host Overview (`/` — no sidebar), Row 1 stays untouched, Row 2 left shows `[⬡]` (Host home `/`), and clicking the Row 1 host nameplate (`HostDetails` popover) includes a compact **quick host-switcher strip** at the top of the popover (in Electron shell) so users can still hop hosts without reopening the sidebar.
- **Agent Bar (Row 2 main on single desktop TTY) — Tab-name-first with split click targets and zero-shift inline rename**:
  - Replaces PR #1380's CLI-first identity (`Codex · fable-5-2`) with **Tab-name-first**: pinned `<StatusDot>` + tab name (`win.name`, e.g. `review-ashish-ui-pr`) + separate `[CLI · model]` chip (e.g., `Pi · opus`, hidden at narrow container width ≤640px).
  - **Split click targets**:
    - Clicking the **tab name** activates inline rename (`WindowHeading`'s rename state: Enter/blur commits, Escape cancels). **Critical polish rule**: the `<StatusDot>` CLI icon MUST stay rendered in place outside the `<input>` during inline rename so the tab name text never shifts horizontally when entering/exiting edit mode.
    - Clicking either the **`[CLI · model]` chip** OR the right-side **live usage pill (`11% · 68 t/s`)** opens the **Agent Details** `DetailsPopover` (Model, Reasoning effort, Context used, Tokens, Speed). (When neither `model` nor `usage` exists, no details popover trigger is needed — plain static display.)
  - Copyable Git branch (`⑂`), copyable short folder (`📁`, copies full path, flags missing cwd in red), and single-terminal `PaneSegment` + `PopOutButton` stay as in PR #1380.
- **Expandable Bottom StatusBar (Clean / Snug default)**:
  - Default on desktop terminal routes is **collapsed / snug** (`statusBarExpanded = false`, persisted in viewer preference / localStorage): the full-width `StatusBar` is hidden (0 px under the terminal), and the sidebar footer hosts `SectionRail` (`[⚙ Settings]  [⊞][◫][∿][›]`) where the rightmost **`›`** button expands the full-width bottom `StatusBar`.
  - Clicking **`›`** expands the full-width `StatusBar` across the bottom (just like `main`, showing live registers, CPU/mem, `◷` cron chip, `⌘K`, connection dot) and swaps the rail's trailing button to **`‹`** (collapse back to snug sidebar footer).
  - **Sidebar-collapsed + StatusBar-expanded edge case**: if the user collapses the sidebar while the full-width `StatusBar` is expanded, the **`‹`** collapse toggle renders **left-aligned on the StatusBar** (alongside `⚙ Settings`) so the user can collapse the StatusBar without reopening the sidebar.
  - **Palette & Menu parity (Constitution V)**: register a `View: Expand/Collapse status bar` action in the command palette and a matching row in the `⋮` View section so users can re-expand even when both the sidebar and StatusBar are collapsed.
  - Keep PR #1380's viewer-local tmux bottom status hiding (`hideTmuxStatus`) active while the sidebar is open and the full-width StatusBar is collapsed (or whenever `showAgentTab && sidebarOpen && currentSession?.bottomStatus === true`; wait — when the user expands StatusBar, does tmux bottom status still stay hidden while sidebar is open? Yes, tmux status hiding is gated on `sidebarOpen` because the sidebar supplies tmux window navigation, independent of the app StatusBar).

## Why

1. **Real-world multi-host macOS crowding**: PR #1380 was tested on Linux with 2 host squares. On macOS with 7–12 hosts (plus 78 px traffic lights), placing host squares, nameplate, surface toggles, `Open ▾`, and overflow all on a single 28 px Row 1 crowds the bar and leaves almost no Electron drag region. Moving host squares to Sidebar Top (`⬡ HexoKit` + width-adaptive folded squares) solves Row 1 crowding across all widths and platforms while aligning `Hosts → Workspaces → Groups → Tabs` top-to-bottom in the sidebar.
2. **OS chrome symmetry & global stability**: Putting `[SidebarToggle]` top-left and `[⋮]` top-right on Row 1 across *every* desktop route (with OS window controls strictly as outer corner insets, matching Chrome vertical tabs) eliminates button jumping when toggling the sidebar or navigating between Terminal, Split, Workspace, Board, and Host routes.
3. **Restored navigation & tab identity**: PR #1380 dropped Back/Forward history buttons (`‹ ›`), hid the tmux tab name behind the CLI name (making 5 tabs running `Pi` in the same repo look identical), removed inline click-to-rename, and permanently removed the bottom `StatusBar` (hiding the `◷` cron chip and status-bar registers for users who want them). This change restores Back/Forward on Row 1, puts the editable Tab name first with zero-shift inline rename and split Agent Details triggers, and turns the bottom `StatusBar` into an on-demand expandable strip (`›` / `‹`) while keeping the clean zero-height terminal default.

## What Changes

### 1. Row Heights & Electron Shell Titlebar Alignment (`32 px` + `36 px`)
- Update `SHELL_STRIP_HEIGHT_PX` from `28` to `32` in `app/frontend/src/lib/shell-strip.ts`.
- Update `STRIP_HEIGHT_PX` from `28` to `32` in `app/desktop/src/strip.ts` (so Electron's `titleBarOverlay.height` on Linux/Windows and fallback CSS match `32 px`) and update `app/desktop/src/welcome/welcome.html` (`28px` → `32px` strip/padding).
- Update `BrowserHostStrip` (`app/frontend/src/components/desktop-shell/titlebar-strip.tsx`) from `h-7` (`28px`) to `h-8` (`32px`).
- Update desktop `TopBar` Row 2 height (`app/frontend/src/components/top-bar.tsx`) from `h-[39px]` + 1px border (`40px`) to `h-[35px]` + 1px border (`36px`) across all desktop modes so Row 1 (`32 px`) + Row 2 (`36 px`) = `68 px`.
- Adjust `.rk-terminal-tools` button heights in `app/frontend/src/globals.css` comfortably for the `32 px` strip (e.g., `24 px` outer chips / `22 px` inner segments).

### 2. Persistent Row 1 Across All Desktop Routes (Chrome OS Symmetry)
- **Mount Row 1 on EVERY desktop route** (Terminal, Split, Workspace, Board, Host `/`) — not only when `showAgentTab` is true:
  - In Electron (`isShell()`): `ShellTitlebarStrip` renders Row 1 on all non-popout routes (`!popoutChromeless`), receiving a `leftSlot` ref (for SidebarToggle + Back/Forward) and `toolRef` (for `+ Tab ▾` + Surface toggles + `Open ▾` + `⋮`) plus `connected` and `showQuickHostSwitcher={!sidebarOpen || !hasSidebar}`.
  - In Browser (`!isShell()`): `BrowserHostStrip` renders Row 1 on all non-mobile, non-zen, non-popout desktop routes (`!isMobile && !hideTopBar`), with the same `leftSlot` and `toolRef` portals so DOM structure, keyboard navigation, and overflow measurement are identical between Electron and Browser.
  - Popouts (`popoutChromeless`), Zen mode (`hideTopBar`), and Mobile (`isMobile`) keep their existing layouts unchanged.
- **Row 1 Left (inside macOS traffic-light inset on macOS; flush left on Linux/Windows/Browser)**:
  1. **Sidebar Toggle** (`aria-label="Toggle navigation"`, `HamburgerIcon`): rendered once at Row 1 far-left whenever `hasSidebar` (`mode !== "host"`). Removed from `SidebarHead` and from Row 2's left cluster on desktop (mobile keeps its existing Row 2 hamburger).
  2. **History Back / Forward (`HistoryNav`)**: rendered immediately right of the Sidebar Toggle (or first on Host `/`) on all desktop routes (`‹ ›` bordered segment pair, visible on desktop instead of hidden in PR #1380; still obeys narrow-width graceful degradation).
  3. **Active Host Nameplate (`Nameplate` + `HostDetails`)**: shows active host color swatch (in Electron shell) + bold name + live green/gray connection dot above `OS · Link · N agents` with the lit accent/honeycomb band. Clicking opens `HostDetails` popover; when `!sidebarOpen || !hasSidebar` (and in Electron shell with multiple hosts), `HostDetails` renders a compact **Switch Host** square strip at the top of the popover so hosts remain 1-click reachable without opening the sidebar.
- **Row 1 Center**:
  - Flexible Electron drag region (`flex-1 min-w-[12px]`, `rk-shell-drag`).
- **Row 1 Right (flush right on macOS/Browser; immediately left of Linux/Windows native `titleBarOverlay` controls)**:
  1. **`NewSplitButton` (`+ Tab ▾` on sidebar routes, `+ Workspace` on Host `/`)**: portaled into Row 1 right (leading the right control cluster, right before Surface toggles) so it never moves when the sidebar collapses and stays cleanly isolated for the future `⌘T`/`⌘N` launcher overhaul. Removed from `SidebarHead` on desktop.
  2. **Right-cluster fit candidates**: Surface toggles (`>_ {} ://` on terminal routes), `Open ▾` (terminal routes), Board autofit/split (board route), UpdateChip (when qualifying), etc. — continuing to use `TopBar`'s priority+ overflow fit machinery inside `ToolSlot`.
  3. **Three-dots menu button (`⋮`)**: replaces the `⌄` (`ChevronDown`) overflow trigger glyph on desktop with a vertical three-dots (`⋮`) glyph (`aria-label="More controls"`, `MoreVertical` style SVG), pinned rightmost in Row 1 on every desktop route. Contains the `VIEW` / `TAB` / `APP` sections from PR #1380 (Operator, Find, Export disclosure, Layout, Fixed width, Terminal font, App zoom, Copy pane ID, Copy tab link, Refresh, What's new, Settings, Help, plus the new Expand/Collapse status bar row).

### 3. Sidebar Top — `⬡ HexoKit` + Width-Adaptive Folded Host Squares
- Lift the shared Electron shell host state (`servers`, `selectHost`, `reorderHost`, `hoverId`/`peek`, `menu`, `actions` popovers — currently local inside `ShellTitlebarStrip`) into a lightweight context or shared hook (`ShellHostsContext` under `app/frontend/src/components/desktop-shell/`) so BOTH Row 1 (`Nameplate` peek + `HostDetails` quick host-switcher) and Row 2 (`SidebarHead` host squares) read and drive the exact same host list, hover-peek, active-square actions popover, and overflow `HostMenu`.
- **Desktop `SidebarHead` (`Row 2 left`, matching `sidebarWidth`)**:
  - Anchors `[⬡ HexoKit]` (`LogoSpinner` + wordmark, `<a href="/">` Host home) on the left.
  - In Electron desktop shell (`isShell() && interactive`), renders a **width-adaptive folded `HostSquares`** group on the right (`ml-auto`):
    - Measures available width in `SidebarHead` via `ResizeObserver` (reacting live as the user drags the sidebar resize handle).
    - Computes `maxVisible` squares from available width (keeping the active host square ALWAYS visible/pinned, never folded).
    - When `servers.length > maxVisible`, displays the visible subset + a `●+N` overflow trigger button (opening the existing `HostMenu` listing all hosts) + the `+` add-host button.
    - Hovering any square in `SidebarHead` drives the Row 1 `Nameplate`'s `→ <host>` peek preview identically to `main`.
    - Clicking an inactive square switches host; clicking the active square opens `HostActionsPopover`; drag-to-reorder and keyboard roving tabindex continue to work on visible squares.
  - In Browser mode (`!isShell()`), `SidebarHead` renders `[⬡ HexoKit]` cleanly without host squares.
- **When Sidebar is closed (`!sidebarOpen`) or on Host `/`**:
  - Row 2 left renders the compact `[⬡]` brand anchor (Host home `/`, or `[⬡ HexoKit]` on Host `/`) so home navigation stays 1-click accessible.

### 4. Agent Bar (Row 2 Main) — Tab-Name-First, Zero-Shift Inline Rename & Split Details
- Update `TerminalHeading` (`app/frontend/src/components/minimal-terminal.tsx`) and `WindowHeading` (`app/frontend/src/components/top-bar.tsx`):
  - **Primary title**: `<StatusDot win={win} server={server} isSelected />` followed by the **tab name** (`win.name`, e.g. `review-ashish-ui-pr`).
  - **Zero-shift inline rename**: clicking the tab name enters inline rename (`WindowHeading` edit state). The `<StatusDot>` sits as a fixed sibling *outside* the rename `<button>` / `<input>` swap so the icon stays rendered at the exact same position and the tab text never jumps horizontally when entering or committing rename (Enter/blur commits, Escape cancels; `⌘K` `Window: Rename` and `⋮ → Rename tab` also enter this same inline edit state).
  - **Separate `[CLI · model]` chip**: when a CLI or model is resolved (e.g. `Pi · opus` or `Codex · fable-5-2`), render a compact secondary chip immediately after the tab name (hides under narrow `@container (max-width: 640px)`). Clicking it opens the **Agent Details** `DetailsPopover` (Model, Reasoning effort, Context used, Tokens, Speed) whenever `model || usage` is present.
  - **Clickable live usage pill**: on the right side before `PaneSegment`, the `11% · 68 t/s` readout ALSO opens the **Agent Details** `DetailsPopover` on click (so Agent Details remains 1-click accessible even at narrow widths where the inline `[CLI · model]` chip folds away!).
  - Keep PR #1380's independent copyable Git branch (`⑂`), copyable short folder (`📁`, copies full path, red `deleted` state when `cwdMissing`), and single-terminal `PaneSegment` + `PopOutButton`.
  - Non-single-TTY desktop routes (Split layout, Workspace overview, Board, Host `/`) render their clean Row 2 headings/actions (`Workspace: <name>`, `Board: <name> ▾`, `Host`, or compact tab heading above split tiles) without duplicating Row 1's `[SidebarToggle]`, `[‹ ›]`, `[+ Tab ▾]`, or `[⋮]`.

### 5. Expandable Bottom StatusBar (Snug Default + `›` / `‹` Toggle)
- Add a persisted viewer preference `statusBarExpanded` (default `false` — snug/clean mode; localStorage key e.g. `hexokit-status-bar-expanded`, integrated into `ChromeContext` or a dedicated hook `useStatusBarExpanded`, following `useSidebarSectionVisible` conventions).
- **When `statusBarExpanded === false` (default on desktop terminal & sidebar routes)**:
  - Full-width `StatusBar` is NOT rendered (`statusBarChildren = null` on desktop terminal — Zen mode still forces StatusBar visible for its exit affordance; Host `/` has no sidebar so keeps its StatusBar).
  - Sidebar footer renders `<SectionRail showSettings statusBarToggle="expand" onToggleStatusBar={...} />`, placing a **`›`** icon button (`aria-label="Expand status bar"`, `Tip label="Expand status bar"`) as the rightmost button in the section-rail toggle group right after `[⊞][◫][∿]`.
- **When `statusBarExpanded === true`**:
  - Full-width `StatusBar` renders across the bottom of the shell as on `main` (registers, CPU/mem, `◷` cron chip, server/host/version, `⌘K`, connection dot).
  - When the **sidebar is open**, `StatusBar`'s left `sidebarRailWidth` slot renders `<SectionRail showSettings statusBarToggle="collapse" onToggleStatusBar={...} />`, with **`‹`** (`aria-label="Collapse status bar"`) as the rightmost rail button.
  - When the **sidebar is collapsed** while `statusBarExpanded === true`, `StatusBar` renders the **`‹`** collapse button **left-aligned** at the far left of the StatusBar (beside a compact `⚙ Settings` button) so the user can collapse the StatusBar directly without reopening the sidebar.
- **Command palette & `⋮` menu parity (Constitution V)**:
  - Add `View: Expand status bar` / `View: Collapse status bar` in `lib/palette/view.ts` and a toggle row in the `⋮` menu's `VIEW` section so the StatusBar can always be re-expanded even when both sidebar and StatusBar are collapsed.

### 6. Saved Design Blueprint & Tests / PR Evidence
- Include `docs/wiki/two-row-desktop-chrome-studies.html` and its index row in `docs/specs/index.md` (already staged in this branch).
- Add/update unit tests (`minimal-terminal.test.tsx`, `host-squares.test.tsx` / sidebar host-folding helper tests, `section-rail.test.tsx`, `status-bar.test.tsx`, `top-bar.test.tsx`) and Playwright E2E tests (`minimal-ui.spec.ts` + affected top-bar/status-bar/electron specs).
- Produce both **web** (`app/frontend/tests/demo/`) and **Electron shell** (`app/desktop/tests/demo/`) Before/After recordings via `just demo --before origin/feat/minimal-ui` per Constitution § PR Evidence (required because `app/desktop/src/strip.ts` and shell host-strip paths are modified).

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Document the two-row `32 + 36` desktop chrome, persistent Row 1 across all routes with Chrome OS insets, Row 1 `[SidebarToggle]` + `[‹ ›]` + `[+ Tab ▾]` + `[⋮]`, Sidebar Top `⬡ HexoKit` + width-adaptive folded host squares, `HostDetails` quick host-switcher when sidebar closed, and Tab-name-first Agent Bar with zero-shift inline rename and split Agent Details triggers.
- `hexokit/ui/routes-and-shell`: (modify) Document the snug-by-default expandable bottom `StatusBar` (`›` / `‹` toggle, sidebar-collapsed left-aligned `‹`, palette/menu parity) and `32 px` shell strip height.
- `hexokit/desktop-shell`: (modify) Update `STRIP_HEIGHT_PX` (`28` → `32`) and titlebar/sidebar host-squares shared state contract.

## Impact

- **Desktop Shell (`app/desktop/src/`)**: `strip.ts` (`STRIP_HEIGHT_PX = 32`), `welcome/welcome.html` (`32px` strip), plus desktop E2E tests (`app/desktop/tests/e2e/`).
- **Frontend (`app/frontend/src/`)**:
  - `lib/shell-strip.ts` (`SHELL_STRIP_HEIGHT_PX = 32`, pure host-square fold calculator)
  - `components/desktop-shell/`: new shared `ShellHostsContext`, `titlebar-strip.tsx` (`ShellTitlebarStrip` + `BrowserHostStrip` with `leftSlot` + `toolRef`), `host-squares.tsx` (width-adaptive folded mode + `●+N` overflow trigger), `nameplate.tsx` (optional color swatch)
  - `components/host-details.tsx` (optional quick host-switcher strip when sidebar closed / Host `/`)
  - `components/top-bar.tsx` & `components/top-bar-icons.tsx` & `components/top-bar-overflow-menu.tsx` (Row 1 left/right portals on all desktop routes, `⋮` vertical three-dots trigger, `SidebarHead` hosting `⬡ HexoKit` + folded host squares, `NewSplitButton` in Row 1 right, `HistoryNav` in Row 1 left)
  - `components/minimal-terminal.tsx` (Tab-name-first `TerminalHeading`, zero-shift inline rename keeping `<StatusDot>` pinned, separate `[CLI · model]` chip + clickable usage pill opening `DetailsPopover`)
  - `components/sidebar/section-rail.tsx`, `components/sidebar/index.tsx`, `components/status-bar.tsx`, `lib/palette/view.ts`, `app.tsx` (expandable `StatusBar` preference + `›`/`‹` rail button + left-aligned `‹` when sidebar closed)
  - `globals.css` (32px strip + 36px Row 2 layout rules)
- **Docs**: `docs/wiki/two-row-desktop-chrome-studies.html`, `docs/specs/index.md`.
- **Tests**: Frontend Vitest unit tests, Playwright browser E2E, Electron E2E, and web + shell PR evidence demos.

## Open Questions

None — all design questions (Q1–Q6, host placement, `+ Tab ▾` placement, split click targets with zero-shift inline rename, and stacking strategy) were resolved interactively in the preceding `/fab-discuss` session.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Stack branch directly on `feat/minimal-ui` (PR #1380) with `base_branch: feat/minimal-ui` | User explicitly requested stacking on `feat/minimal-ui` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Two top rows sized `32 px` (Row 1) + `36 px` (Row 2) = `68 px`, updating `STRIP_HEIGHT_PX` and `SHELL_STRIP_HEIGHT_PX` in lockstep | User approved `32+36`; Electron `titleBarOverlay.height` must match SPA strip height | S:95 R:85 A:95 D:95 |
| 3 | Certain | Chrome OS symmetry on Row 1 across every desktop route: `[SidebarToggle]` top-left, `[‹ ›]` next, active host nameplate, drag spacer, `[+ Tab ▾]`, `[>_ {} ://]`, `[Open ▾]`, `[⋮]` top-right; OS window controls are outer corner insets only | Explicitly agreed by user across Q1, Q2, Q5, and final micro-decisions | S:95 R:85 A:90 D:95 |
| 4 | Certain | Host switcher moves to Sidebar Top (`⬡ HexoKit` + width-adaptive folded host squares, active square pinned, overflow `●+N` + `+`); when sidebar is closed or on `/`, Row 1 `HostDetails` popover includes a quick host-switcher strip | User chose Option 2 (`⬡ HexoKit` + folded squares) and Q4 (`[⬡]` at Row 2 left when collapsed) | S:95 R:85 A:90 D:90 |
| 5 | Certain | Agent Bar is Tab-name-first with split click targets: clicking tab name enters inline rename while keeping `<StatusDot>` pinned in place (no horizontal text shift); clicking `[CLI · model]` or `[% · t/s]` opens Agent Details popover | User explicitly specified Tab-name-first, split targets, and non-moving icon during inline rename | S:95 R:90 A:95 D:95 |
| 6 | Certain | Bottom StatusBar defaults to snug sidebar footer (`[⚙ Settings] [⊞][◫][∿][›]`); clicking `›` expands full-width StatusBar with `‹` collapse; if sidebar is closed while StatusBar is expanded, `‹` sits left-aligned on StatusBar | User explicitly specified Q6 expandable/collapsible StatusBar behavior and sidebar-closed edge case | S:95 R:90 A:95 D:95 |
| 7 | Confident | Persist `statusBarExpanded` in viewer preference (`localStorage`, default `false`) and register `View: Expand/Collapse status bar` in `⌘K` palette and `⋮` menu | Follows Constitution IV (per-viewer state in localStorage) and V (every action in command palette) | S:75 R:90 A:90 D:85 |
| 8 | Confident | Keep viewer-local tmux bottom status hiding (`hideTmuxStatus`) gated on `sidebarOpen && bottomStatus` independent of `statusBarExpanded` | PR #1380 hides tmux status because the open sidebar supplies window navigation; expanding app StatusBar does not replace sidebar navigation | S:70 R:90 A:85 D:80 |
| 9 | Confident | On Host Overview (`/`), Row 1 omits `[SidebarToggle]` (no sidebar exists) and shows `[+ Workspace]` in the `+ Tab ▾` slot, while Row 2 shows `[⬡ HexoKit]` + `Host Overview` | Matches existing `hasSidebar = mode !== "host"` and `+ Workspace` Host-mode conventions in `top-bar.tsx` | S:75 R:90 A:90 D:85 |

9 assumptions (6 certain, 3 confident, 0 tentative, 0 unresolved).
