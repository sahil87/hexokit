# Intake: Chrome Polish — StatusBar Lock, Row 1 Refresh & Nameplate, Unified TTY Menu

**Change**: 261215-xyz9-chrome-polish-tty-menu-nameplate
**Created**: 2026-12-15

## Origin

> User surfaced four desktop chrome nitpicks during a `/fab-discuss` session with screenshots (`.uploads/261215151736-image.png`, `.uploads/261215153957-image.png`), reviewed an interactive design study (`docs/wiki/chrome-polish-nitpicks-studies.html`), and locked explicit choices for every area:
> - **1A**: Eliminate the StatusBar expand/collapse height and horizontal shift in the bottom of the left panel.
> - **2B**: Promote `Refresh page` out of the Row 1 `⋮` overflow menu into Row 1, always immediately left of `⋮`.
> - **3A**: Replace the cramped two-line `ws-03 / Linux` Row 1 host nameplate with a single-line `24px` frosted chrome pill (`[■] ws-03 ●`) and move `OS · Link · N agents` into the `HostDetails` click popover.
> - **4A + unified TTY right cluster**: Remove `Expand status bar` from Row 1 `⋮`; remove TTY-surface tools (`Find in terminal`, `Export terminal output`, `Copy pane ID`) and bar duplicates (`Split H/V`, `Rename tab`, `Copy tab link`, `Close pane`, `Layout`) from Row 1 `⋮` on desktop terminal mode; add a shared `▾` chevron menu (`<TtyOverflowMenu>`) at the very end of BOTH TTY headers (Unified Row 2 solo and Split TTY tile header); keep the right-side anatomy identical across Unified Row 2 and Split TTY tile header (context usage `pct · t/s |` beside split buttons, copy link, pop-out) and drop the folder path (`TtyHeaderCwd`) from the split TTY tile header.

## Why

The two-row desktop chrome (`261215-h889` / `261215-frbi`) left four visible friction points in daily use:

1. **Left-panel bottom jump on StatusBar toggle**: `Shell` applies `paddingBottom: 6px` (`STAGE_PADDING_PX`) to the entire stage, including the flush chrome sidebar. When the StatusBar is collapsed, `SectionRail` (28 px) sits above that 6 px padding (`34px` from viewport bottom); when expanded, `SectionRail` relocates into `StatusBar` below the stage (`28px` from viewport bottom), causing a visible 6 px vertical drop, opening a 6 px empty gap between `BottomPanels`/sidebar tree and `StatusBar`, and nudging the rail horizontally (`+2px` left, `+6px` width).
2. **Refresh buried inside `⋮`**: On desktop terminal mode (`showAgentTab`), `refresh` was marked `menuOnly: showAgentTab`, adding an extra click to reload a page when Row 1 has ample room right beside `⋮`.
3. **Unreadable two-line host nameplate over textured strips**: `.rk-terminal-host` stacks two lines (`11px` host name over `10px` `Linux`) inside a 32 px titlebar with an unbacked floating 16 px server SVG and relies on `text-shadow` over high-contrast effects like `hex` — hex strokes cut straight through the icon and dim `Linux` text, and there is no vertical space for two lines.
4. **Bloated, duplicated Row 1 `⋮` menu and asymmetric TTY headers**: On desktop terminal mode, Row 1 `⋮` mixes app/shell chrome with per-pane TTY tools (`Find`, `Export`, `Copy pane ID`), redundant status-bar toggling, and five actions already visible as buttons on the TTY bar (`Split H/V`, `Close pane`, `Copy tab link`, inline `Rename tab`). Meanwhile, neither the Unified Row 2 bar (solo TTY) nor the Split TTY tile header (TTY beside web/code/gui) has a `▾` overflow menu for extra TTY tools, and their right-side layouts diverge (context usage sits on the left in split mode vs. right beside the split buttons in solo mode, and split mode duplicates the folder path).

## What Changes

Design authority: `docs/wiki/chrome-polish-nitpicks-studies.html` (register in `docs/specs/index.md` Wiki table).

### 1. Lock Left-Panel Bottom Geometry on StatusBar Toggle (1A)

- **`app/frontend/src/components/shell/shell.tsx`**:
  - Remove `STAGE_PADDING_PX` bottom padding from the `stage` container (`padding: `${STAGE_TOP_PADDING_PX}px ${STAGE_PADDING_PX}px 0 ${STAGE_PADDING_PX}px``) so the flush desktop `sidebar` column extends all the way to `0px` from the bottom edge of `stage` in both collapsed and expanded StatusBar states.
  - Keep the `6px` (`STAGE_PADDING_PX`) bottom inset on the floating content column (`<main>` / `bottombar` area — specifically `paddingBottom: STAGE_PADDING_PX` on the content/bottombar column wrapper or `bottombar` / `main` when `bottomBarChildren` is empty/non-empty so the floating tile card still has a 6 px bottom margin above the viewport edge when collapsed and above `StatusBar`'s `border-t` when expanded). Ensure `Shell` unit tests (`shell.test.tsx`) are updated to match the new spec.
- **`app/frontend/src/components/status-bar.tsx`**:
  - Match `StatusBar`'s left padding and `status-bar-sidebar-rail` slot geometry to `Sidebar`'s rail wrapper:
    - When `showSidebarRail` is true, use `pl-[6px] pr-2` (`STAGE_PADDING_PX` on the left) on `StatusBar` (or adjust `status-bar-sidebar-rail` so `SectionRail` starts at `6px + 4px = 10px` from the viewport left edge and has width `sidebarWidth` with `pl-1 pr-1.5`), with `mr-[12px]` (or `STAGE_COLUMN_GAP_PX` alignment) separating it from the window cluster.
    - Result: toggling `statusBarExpanded` produces `ΔY = 0px` and `ΔX = 0px` on `SectionRail`, and `BottomPanels`/sidebar tree end at `28px` from the viewport bottom in both states with zero gap opening/closing.

### 2. Promote Refresh Page Button to Row 1 Immediately Left of `⋮` (2B)

- **`app/frontend/src/components/top-bar.tsx`**:
  - Remove `menuOnly: showAgentTab` from the `refresh` registry entry so `RefreshButton` renders in-bar on desktop terminal routes (`twoRowDesktop` / `showAgentTab`) as well as non-terminal routes.
  - Reorder `rightItems` L3 tail so `refresh` appears **after** `whats-new` and `settings` (immediately before the trailing `⋮` `TopBarOverflowMenu`), keeping `Refresh` immediately left of `⋮` in ALL states:
    - Sidebar open (`headShown === true`): `… [⟳] [⋮]`
    - Sidebar collapsed or Host route `/` (`headShown === false`): `… [⚙] [⟳] [⋮]`
  - Update `top-bar.test.tsx` L3 order assertions to conform to the locked `2B` order (`Gear → Refresh → chevron`).
- **`app/frontend/src/globals.css`**:
  - Add `.rk-terminal-tools button[aria-label="Refresh page"] { height: 24px; width: 24px; }` (and ensure `button[aria-label="More controls"]` / `Settings` in `.rk-terminal-tools` also align at `24px` height so Row 1 right icons sit flush on the same 24 px baseline).

### 3. Single-Line Frosted Chrome Pill for Row 1 Host Nameplate (3A)

- **`app/frontend/src/components/desktop-shell/nameplate.tsx` & `app/frontend/src/globals.css`**:
  - When `connected !== undefined` (Row 1 titlebar host nameplate in `ShellTitlebarStrip` / `BrowserHostStrip`):
    - Render single-line only — omit the post-name metadata row (`Linux · Tailscale · N agents`) and floating `KindGlyph` from Row 1.
    - Style the `HostDetails` trigger inside `.rk-terminal-host` as a `24px`-tall frosted chrome pill matching `.rk-strip-left-tools button` (`<` `>`):
      - `height: 24px; padding: 0 8px; border-radius: 4px;`
      - `background: color-mix(in srgb, var(--rk-strip-bg, var(--color-bg-chrome)) 82%, transparent);`
      - `border: 1px solid color-mix(in srgb, var(--color-text-secondary) 40%, var(--color-border));`
      - Hover: `background: color-mix(in srgb, var(--rk-strip-bg, var(--color-bg-chrome)) 93%, var(--color-text-primary) 7%); border-color: var(--color-text-secondary);`
      - Content: `[■ swatch] <host name> [● connected dot]` (and `→ <peekName>` on hover peek), single-line bold `11.5px` monospace with truncation on very long names.
    - Retire the `.rk-terminal-host` 2-line `flex-direction: column` and `padding-left: 24px` SVG offset rules in `globals.css`. (Keep non-terminal `connected === undefined` `Nameplate` behavior intact if still used anywhere/tested.)
- **`app/frontend/src/components/host-details.tsx`**:
  - Accept optional `os`, `kind`, `link`, `agents` props (passed from `Nameplate` when `connected !== undefined`) and render a clean single summary line (`[KindGlyph] Linux · Tailscale · 3 agents`, capitalizing `os` and `link` as before, omitting absent fields) inside the `HostDetails` popover directly below `user@machine` and above `<HostMetrics />`.
  - Update `nameplate.test.tsx` / `titlebar-strip.test.tsx` to match the single-line `3A` nameplate + popover metadata contract.

### 4. Global Row 1 `⋮` Menu Diet & Unified TTY `▾` Surface Menu (4A + Identical Right Cluster)

#### 4a. Global Row 1 `⋮` Menu (`app/frontend/src/components/top-bar.tsx`)
- **Remove `status-bar-toggle` (`Expand/Collapse status bar`) from `rightItems`** entirely (toggling lives on `SectionRail` `›`/`‹`, collapsed-sidebar StatusBar `‹`, and the command palette).
- **On desktop terminal mode (`showAgentTab === true`)**, suppress from `rightItems` (via `hidden`):
  - `terminal-tools` (`Find in terminal`, `Export terminal output`) — moved to `<TtyOverflowMenu>`.
  - `copy-pane-id` (`Copy pane ID`) — moved to `<TtyOverflowMenu>`.
  - `split` (`Split horizontal`, `Split vertical`) — already on the TTY bar's `PaneSegment`.
  - `rename-tab` (`Rename tab`) — clicking the tab name in Row 2 already renames inline.
  - `copy-link` (`Copy tab link`) — already a direct button on both TTY bars.
  - `close-pane` (`Close pane`) — already in the TTY bar's `PaneSegment`.
  - `layout` (`Layout: Single` / template rows) — single-tile `Layout: Single` is redundant, and split mode already surfaces `LayoutChip` in Row 2.
- **Preservation on non-desktop-terminal routes**:
  - Mobile terminal (`isMobile === true`, where `showAgentTab === false` and desktop tile headers do not mount) and Board mode (`mode === "board"`) KEEP their existing `split`, `close-pane` (`Kill`), `copy-link`, `layout` rows in `⋮`.
- **Remaining Row 1 `⋮` sections on desktop terminal mode (4A)**:
  - `VIEW`: `Fixed width`, `Terminal` font stepper (`Aa`), `App zoom` stepper.
  - `APP`: `Operator (⌘J)`, `What's new`, `Settings (⌘,)` (when sidebar open), `Help ▸`, `Shortcuts (?)`, `Theme…`, `Restart HexoKit…`, version row.
  - No `TAB` section at all on desktop terminal mode.

#### 4b. Shared `<TtyOverflowMenu>` (`▾` chevron) (`app/frontend/src/components/minimal-terminal.tsx` or dedicated component)
- Create a shared `<TtyOverflowMenu>` rendered at the **very right end** of BOTH TTY headers:
  - Trigger: compact `22×22px` (or matching verb button size) chevron button (`aria-label="More terminal actions"`, `aria-haspopup="menu"`, `aria-expanded`) with `Tip` label `"More terminal actions"`.
  - Floating portal dropdown (`@floating-ui/react`, matching `DetailsPopover` / `TopBarOverflowMenu` dismissal, Escape/outside-click, `useOccludes("transient", open)` so Electron native web guests occlude cleanly).
  - Menu rows (**4A** — strictly extra TTY pane actions, zero duplicates of visible bar icons):
    1. `Find in terminal` (with `terminal-find` shortcut badge; triggers find on that tile/primary tty)
    2. `Export terminal output ▸` (`MenuDisclosure` expanding inline: `Download snapshot (.html)`, `Download transcript (.txt)`, `Copy visible screen`, `Download pane history` — disabled with alt-screen note when `altScreen === true`)
    3. `Copy pane ID` (shows `%N`, copies active pane ID of that window/tile to clipboard with toast)
  - Note: in split mode, when a TTY tile is a foreign leaf (`tileWinId !== windowId`) or primary leaf, `Copy pane ID` copies THAT tile's active pane ID; `Find` and `Export` target the primary tty via existing events/handlers (or hide/disable cleanly on duplicate non-primary tty leaves if find/export only bind to `firstBareTtyLeafId`, matching existing primary-only find/export semantics).

#### 4c. Identical Right-Side Anatomy Across Unified Row 2 (Solo) and Split TTY Tile Header
- **Unified Row 2 (solo TTY)** (`app/frontend/src/app.tsx`, `app/frontend/src/components/minimal-terminal.tsx`, `app/frontend/src/components/top-bar.tsx`):
  - Left: `[StatusDot] <tab name>` (click to rename) · `[CLI · model]` chip (`Agent details` popover) · `⑂ branch` · `📁 folder`
  - Right: `24% · 61 t/s` (`Agent details` popover) `|` `[Split H | Split V | Close Pane]` · `[🔗 Copy tab link]` · `[↗ Pop out]` · **`[▾]`** (`<TtyOverflowMenu>`)
- **Split TTY Tile Header** (`app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/tty-header-telemetry.tsx`):
  - Left: `[StatusDot] <tab name>` · `[CLI · model]` / state telemetry (without context usage on the left!) · `[homeChip]` (if foreign).
  - **Remove `TtyHeaderCwd` (folder path)** from the split TTY tile header (Row 2 already shows the active tab's folder path).
  - Right — **exact same TTY right cluster as Unified Row 2**, followed by split tile verbs and `[▾]` at the **very end**:
    - `24% · 61 t/s` (context usage moved from left `TtyHeaderTelemetry` to the right, right beside the split buttons with a hairline divider — clickable for `Agent details` popover, folding `tps` on narrow tiles) `|` `[Split H | Split V | Close Pane]` · `[🔗 Copy tab link]` · `[↗ Pop out]` `|` `[↩ Send home]` *(foreign only)* · `[⤢ Expand]` `|` `[✕ Close tile]` · **`[▾]`** (`<TtyOverflowMenu>`)
  - Note on `Copy tab link` order in split TTY header: move `[🔗]` right between `PaneSegment` and `[↗ Pop out]` (matching Unified Row 2's `[Split H|V|✕] [🔗] [↗]` order!), so the entire `usage | [Split H|V|✕] [🔗] [↗]` block is visually identical across both modes.

## Affected Memory

- `hexokit/ui/routes-and-shell`: (modify) Update desktop `Shell` stage padding (0 px bottom on sidebar column, 6 px bottom on floating content/bottombar column) and pixel-locked `StatusBar` sidebar rail geometry.
- `hexokit/ui/top-bar`: (modify) Document `RefreshButton` promoted to Row 1 immediately left of `⋮` (`2B` L3 order), single-line `24px` frosted chrome pill `Nameplate` (`3A`) with `OS · Link · Agents` inside `HostDetails`, and slimmed desktop-terminal `⋮` menu (no `Expand status bar`, no TTY tools, no TAB duplicates).
- `hexokit/ui/lenses-and-layout`: (modify) Document unified right-side TTY cluster (`usage | splits · copy-link · popout`) shared by Unified Row 2 and Split TTY tile header, `<TtyOverflowMenu>` (`▾`) at the very end of both, and removal of `TtyHeaderCwd` from split TTY tile headers.
- `hexokit/ui/status-signals`: (modify) Note `StatusBar` left rail horizontal alignment matching `Sidebar`'s `SectionRail` and `TtyHeaderTelemetry` context-usage right placement.

## Impact

- **Frontend components**:
  - `app/frontend/src/components/shell/shell.tsx` (+ `shell.test.tsx`)
  - `app/frontend/src/components/status-bar.tsx` (+ `status-bar.test.tsx`)
  - `app/frontend/src/components/top-bar.tsx` (+ `top-bar.test.tsx`)
  - `app/frontend/src/components/desktop-shell/nameplate.tsx` (+ `nameplate.test.tsx`, `titlebar-strip.test.tsx`)
  - `app/frontend/src/components/host-details.tsx`
  - `app/frontend/src/components/minimal-terminal.tsx` (+ `minimal-terminal.test.tsx`)
  - `app/frontend/src/components/surface-layout.tsx` (+ `surface-layout*.test.tsx`)
  - `app/frontend/src/components/tty-header-telemetry.tsx` (+ `tty-header-telemetry.test.tsx`)
  - `app/frontend/src/app.tsx`
  - `app/frontend/src/globals.css`
- **Docs**:
  - `docs/wiki/chrome-polish-nitpicks-studies.html` (already authored; register row in `docs/specs/index.md`)
- **E2E & PR Evidence**:
  - Check existing e2e specs touching top bar, status bar, nameplate, and tty header (`app/frontend/tests/e2e/`).
  - Produce `just demo` Before/After web recording covering all four changes (StatusBar expand/collapse zero-shift, Row 1 Refresh button, Row 1 host pill + `HostDetails` popover, Row 1 `⋮` slim menu, and Unified Row 2 + Split TTY `▾` menu + right-cluster parity).

## Open Questions

None — all four design areas were explored in `docs/wiki/chrome-polish-nitpicks-studies.html` and locked explicitly by the user (`1A`, `2B`, `3A`, `4A` + split `▾` at very end + no `Expand status bar` in `⋮` + unified TTY right cluster without split folder path).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Fix StatusBar shift via `1A`: 0 px bottom padding on sidebar column, 6 px bottom padding on floating content/bottombar column only, and pixel-locked StatusBar rail inset/width | Discussed — user explicitly locked `1A` from design study | S:95 R:90 A:95 D:95 |
| 2 | Certain | Promote `RefreshButton` to Row 1 at `24×24px` immediately left of `⋮` in all states (`2B`: `[⟳] [⋮]` open, `[⚙] [⟳] [⋮]` collapsed) | Discussed — user explicitly locked `2B` over `2A` | S:95 R:95 A:95 D:95 |
| 3 | Certain | Replace two-line Row 1 host nameplate with single-line `24px` frosted chrome pill `[■] ws-03 ●` (`3A`) and render `OS · Link · N agents` inside `HostDetails` popover | Discussed — user explicitly locked `3A` over `3B`/`3C`/`3D` | S:95 R:90 A:95 D:95 |
| 4 | Certain | Adopt `4A` menu split: remove `Expand status bar`, TTY tools (`Find`, `Export`, `Copy pane ID`), and bar duplicates from desktop-terminal Row 1 `⋮`; keep `Fixed width`, `Terminal` font, `App zoom`, and `APP` rows in `⋮` | Discussed — user explicitly locked `4A` and explicitly asked to remove `Expand status bar` from Row 1 `⋮` | S:95 R:90 A:95 D:95 |
| 5 | Certain | Mount shared `<TtyOverflowMenu>` (`▾`) at the very right end of both Unified Row 2 (solo) and Split TTY tile header, keep identical right-side cluster (`usage \| [Split H\|V\|✕] [🔗] [↗]`), and remove folder path (`TtyHeaderCwd`) from Split TTY tile header | Discussed — user explicitly specified split `▾` at very end, identical right side with context usage beside split buttons in both modes, and removing folder path from split view | S:95 R:90 A:95 D:95 |
| 6 | Confident | Preserve fallback `split`, `close-pane`/`Kill`, `copy-link`, and `layout` rows inside `⋮` on mobile terminal (`isMobile`) and Board (`mode === "board"`) routes | Mobile has no desktop TTY header (`showAgentTab === false`) and Board acts on focused tile; suppressing only when `showAgentTab` is true keeps mobile & board parity intact | S:80 R:90 A:90 D:85 |
| 7 | Confident | In split TTY headers, render `<TtyOverflowMenu>` on every visible TTY tile (with `Copy pane ID` bound to that tile's active pane, and `Find`/`Export` shown on the primary bare tty leaf matching existing primary-only find/export wiring) | Codebase contract (`surface-layout.tsx` lines 3590–3609): find and export bind to `firstBareTtyLeafId`; scoping them the same way avoids broken no-op rows on foreign/duplicate tty tiles | S:75 R:85 A:85 D:80 |

7 assumptions (5 certain, 2 confident, 0 tentative, 0 unresolved).
