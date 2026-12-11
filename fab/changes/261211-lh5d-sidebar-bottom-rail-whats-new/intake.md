# Intake: Bottom-Left Sidebar Rail, Top Rule Symmetry, What's New Top-Bar Icon, and Full-Bleed Sidebar Rows

**Change**: 261211-lh5d-sidebar-bottom-rail-whats-new
**Created**: 2026-12-11

## Origin

> Initiated from an exploratory `/fab-discuss` session with screenshots of the top-left sidebar (`SectionRail` + `FleetStrip`), the bottom-left status bar area under `HOST`, and the right edge of the sidebar next to the green resize sash.
>
> Key user prompts and decisions:
> 1. "1) Should we move the settings icon from the top right to over here? So `[ Settings | Other 4 panel toggle buttons ]` 2) Should we right align the panel buttons? 3) Should we add a 'What's new icon' where the current 'Settings' icon is (top right)"
> 2. "I had wanted to keep these two lines at exactly the same vertical height for some visual symmetry. But a bigger issue is the high traffic top left. Too many clickable buttons. Can you evaluate if perhaps bottom left is the correct place for these 5 buttons? Extending the whole left panel till the bottom (i.e. left panel would reduce the width of the bottom bar). And that same line would now contain these 5 buttons. Same horizontal layout."
> 3. "Nitpicks: In the current app, the thickness of these lines is the same (`3px`). Keep it so. Something feels off about this intersection. Maybe get rid of this line?" → User selected **Option 1**: Continuous bottom bar (`1px border-t border-border` across the full width, no vertical divider line between the left 5-button sidebar rail and the right status-bar clusters, mirroring `TopBar` + `SidebarHead`).
> 4. "What is the horizontal gap on the right end of the left panel? We can see it clearly when workspace names have background colors. Does this gap extend for the whole of the left panel? Is it necessary? ... is it necessary even when the tree is overflowing vertically?" → User confirmed hiding the scrollbar gutter on the sidebar (`scrollbar-width: none` / `::-webkit-scrollbar { display: none }`, no `scrollbar-gutter: stable`) alongside Option 1 so colored workspace headers and selected rows go 100% edge-to-edge right up to the resize sash.

## Why

1. **Top-left button congestion and broken horizontal line symmetry**: After `#1340` introduced the always-on 2-column `FleetStrip` (`Conductors` and `Operators` pills) directly below `SectionRail`, the top-left corner stacked four rows of interactive controls (`ShellTitlebarStrip` host squares → `SidebarHead` `+ Tab ▾` / `◧` → `SectionRail` 4 toggles → `FleetStrip` 2 pills → `BOARDS`). In addition, `SectionRail` left ~60% of its row empty on the right, its unpressed 4th icon (`Host`) floated without a border box next to pressed wells, and the extra row pushed `BOARDS`'s `3px` top border down so it no longer aligned with the `>_ Terminal` tile header's `3px` bottom border (`h-[35px] border-b-[3px] border-border`).
2. **Unused bottom-left status-bar space**: When the sidebar's `PANE` panel is open, `StatusBar` yields its left-hand window registers (`git`, `pr`, `fab`, `agt`, `tmx`, `cwd`), leaving the bottom-left `sidebarWidth` under the sidebar completely blank. Moving the 5 chrome/panel controls (`[ ⚙ Settings ··· ⊞ | ⊟ | ⬒ | 〽 ]`) into that bottom-left slot of the continuous bottom bar (mirroring how `SidebarHead` occupies the left `sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` of `TopBar` with no vertical divider line) declutters the top-left, puts the bottom-left strip to work, and restores exact horizontal `3px` line symmetry between the `FleetStrip` bottom / `BOARDS` top seam and the `>_ Terminal` tile header bottom seam.
3. **Top-right toolbar clarity and What's new reachability**: Moving `Settings` into the bottom-left sidebar rail frees the top-right L3 slot for a `What's new` icon button (`WhatsNewButton`, with an unread dot badge when `unreadCount > 0`), while `SettingsGearButton` automatically falls back to the top-right bar whenever the desktop sidebar is collapsed (`⌘\`), on the sidebar-less Host route (`/`), or on mobile.
4. **6px right-edge gap on colored sidebar rows**: Global `.overflow-y-auto { scrollbar-gutter: stable; }` (`app/frontend/src/globals.css:751`) reserves a 6px scrollbar track inside `role="tree"` and scrollable `CollapsiblePanel` bodies even when no scrollbar is visible or when the list does not overflow. Because non-scrolling headers and `3px` section borders span the full `sidebarWidth` right up to the green resize sash, colored workspace headers and selected tab rows inside `role="tree"` visibly stop 6px short on the right. Hiding the scrollbar track on sidebar scroll containers (`rk-scroll-fade-bottom` already signals overflow) makes every row 100% full-bleed edge-to-edge.

## What Changes

### 1. Redesigned `SectionRail` (`[ ⚙ Settings ··· ⊞ | ⊟ | ⬒ | 〽 ]`)
- Update `SectionRail` (`app/frontend/src/components/sidebar/section-rail.tsx`):
  - **Left control**: Render a compact Settings toggle button (`<button type="button" aria-label="Open settings" aria-pressed={isOpen}>`) with `GearIcon` and a `Settings` text label (`<span className="truncate">Settings</span>`), wrapped in `<Tip label="Settings" kbd={chord} placement="top">`. Clicking calls `isOpen ? closeSettings() : openSettings()` via `useSettingsDialog()`. Uses a compact bordered button style (`h-[22px] coarse:h-[30px] px-1.5 gap-1 rounded border border-border text-[11px] font-mono`) with the Control pressed latch when `isOpen` is true.
  - **Right control group (`ml-auto`)**: Render the four section-visibility toggles (`Boards` · `Workspaces` · `Pane` · `Host`) inside a **flush segmented group** (`inline-flex items-stretch h-[22px] coarse:h-[30px] rounded border border-border shrink-0`), matching the top-bar `SurfaceToggleGroup` geometry:
    - Each button uses `controlClass({ variant: "segment", flush: true, pressed: visible, base: "w-[25px] h-[20px] coarse:w-[30px] coarse:h-[28px] flex items-center justify-center p-0 border-0 transition-colors" })`.
    - Every segment after the first carries `border-l border-border`, and the first/last segments carry `rounded-l-[3px]` / `rounded-r-[3px]`.
    - Keeps the exact existing `aria-label="Toggle {Label} section"`, `aria-pressed={visible}`, and state-flipping `Tip` (`Show/Hide {Label} section`, `placement="top"`).

### 2. Bottom-Left Placement (Option 1 — Continuous Bottom Bar on Desktop, Drawer Bottom on Mobile)
- **Desktop (`StatusBar` in `app/frontend/src/components/status-bar.tsx` + callers `app/frontend/src/app.tsx` & `app/frontend/src/components/board/board-page.tsx`)**:
  - Increase `--rk-status-bar-height` in `app/frontend/src/globals.css` from `24px` to `28px` so the 22px controls inside `SectionRail` sit comfortably inside the strip.
  - Add an optional `showSidebarRail?: boolean` prop to `StatusBarProps` (passed as `sidebarOpen && !zenActive` from `AppShell` and `BoardPage`; omitted/false on `HostOverviewPage`, which has no sidebar).
  - When `showSidebarRail` is true on desktop, `StatusBar` renders a left slot of width `sidebarRailWidth = sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` (`shrink-0 flex items-center pl-2 pr-1.5 h-full`, **no vertical `border-r`**) containing `<SectionRail />`, followed by a `flex-1 min-w-0 flex items-center pl-2` container holding the existing `status-bar-window` and `status-bar-host` clusters.
  - One continuous `border-t border-border` on `StatusBar` runs uninterrupted from the left window edge to the right window edge (Option 1 — exact mirror of `TopBar` + `SidebarHead`).
  - `StatusBar`'s `ResizeObserver` fit measurement subtracts `sidebarRailWidth` from `root.clientWidth` (or measures the right status-content container's `clientWidth`) so `computeStatusBarFold` folds segments accurately against the reduced right-column width.
- **Mobile drawer (`Sidebar` in `app/frontend/src/components/sidebar/index.tsx`)**:
  - Remove `<SectionRail />` from the top of `<nav aria-label="Groups">`.
  - On mobile (`isMobile`), render `<SectionRail />` at the bottom of `<nav aria-label="Groups">` (with `border-t border-border py-1`), immediately above `<SidebarFooter isConnected={isConnected} />`.

### 3. Top-Left `FleetStrip` & `3px` Line Symmetry (`app/frontend/src/components/sidebar/boards-section.tsx`)
- With `SectionRail` moved to the bottom, `FleetStrip` (`Conductors` and `Operators` 2-up strip) is the first child of `<nav aria-label="Groups">` on desktop (and second child after `SidebarBrand` on mobile).
- Update `FleetStrip` in `app/frontend/src/components/sidebar/boards-section.tsx`:
  - Remove `border-t border-border` (on mobile `SidebarBrand` already carries `border-b border-border`; on desktop `FleetStrip` is the top row under the top bar).
  - Give `FleetStrip` `h-[33px] items-center px-1.5 shrink-0` on desktop (`py-1` on coarse/mobile) so that the `border-t-[3px] border-border` of the section immediately below `FleetStrip` (`BoardsSection`, `ServerPanel`, or `Groups & Tabs`) sits at `33px` below the stage top — matching the exact vertical position and `3px` thickness of the `>_ Terminal` tile header's `h-[35px] border-b-[3px] border-border` (`1px` card border + `32px` header + `3px` rule).

### 4. Top-Right `WhatsNewButton` & Conditional `SettingsGearButton` (`app/frontend/src/components/top-bar.tsx`)
- **What's new icon button (`WhatsNewButton`)**:
  - Add `SparklesIcon` (or `WhatsNewIcon`) and `WhatsNewButton` in `top-bar.tsx` (and use the same glyph in `WhatsNewMenuRow` in `top-bar-overflow-menu.tsx` for leading-glyph parity).
  - `WhatsNewButton` reads `{ unreadCount, openHelp } = useAnnouncements()` and renders a `28×28` (`40×40` coarse) `controlClass({ variant: "icon" })` button with `aria-label="What's new"`, `<Tip label={unreadCount > 0 ? \`What's new (\${unreadCount} unread)\` : "What's new"}>`, calling `openHelp()` on click. When `unreadCount > 0`, it renders a 6×6 accent-green corner dot (`data-testid="whats-new-unread-dot"`, `aria-hidden="true"`).
  - In `rightItems` (`top-bar.tsx`), move `whats-new` into the L3 tier (`menuOnly` removed, `barRender: () => <WhatsNewButton />`, `menuRender: () => <WhatsNewMenuRow />`) right after `refresh`.
- **Settings gear fallback (`id: "settings"`)**:
  - In `rightItems` (`top-bar.tsx`), set `menuOnly: headShown` on the `settings` entry:
    - When `headShown` is true (desktop, sidebar open on a sidebar-bearing route, bar wide enough for the head), `Settings` is already visible on screen in the bottom-left `SectionRail`, so the top-bar `SettingsGearButton` is `menuOnly` (its `Settings` row remains in the `▾` overflow menu).
    - When `headShown` is false (sidebar collapsed via `⌘\`, Host route `/`, mobile `< sm`, or narrow window where the head yields), `SettingsGearButton` renders in-bar in L3 as before.

### 5. Full-Bleed Sidebar Rows — Remove Sidebar `scrollbar-gutter` Gap (`app/frontend/src/globals.css`, `app/frontend/src/components/sidebar/`)
- Scope out `scrollbar-gutter: stable` and hide the 6px native scrollbar track on sidebar scroll containers (`nav[aria-label="Groups"] .overflow-y-auto`):
  - In `app/frontend/src/globals.css`, add rules for `nav[aria-label="Groups"] .overflow-y-auto`:
    - `scrollbar-gutter: auto;`
    - `scrollbar-width: none;`
    - `nav[aria-label="Groups"] .overflow-y-auto::-webkit-scrollbar { display: none; }`
    - Keep `overflow-y: auto` active on `nav[aria-label="Groups"] .overflow-y-auto` without toggling to `overflow-y: hidden` at rest (since the scrollbar thumb is hidden via `display: none` / `scrollbar-width: none`, wheel/trackpad/keyboard scrolling works at all times with zero 6px gutter reservation and zero hover shift, while `rk-scroll-fade-bottom` provides the visual overflow cue).

## Affected Memory

- `run-kit/ui/sidebar`: (modify) Document `SectionRail` redesign (`[ ⚙ Settings ··· ⊞ | ⊟ | ⬒ | 〽 ]` flush segmented group), its relocation to the bottom-left of `StatusBar` on desktop and bottom of the drawer on mobile, `FleetStrip` as the top desktop sidebar row with `33px` height matching the `3px` tile-header rule, and full-bleed sidebar scroll containers without a `scrollbar-gutter` gap.
- `run-kit/ui/top-bar`: (modify) Document `WhatsNewButton` (`SparklesIcon` + unread dot) in L3 of the top-right cluster, leading-glyph parity on `WhatsNewMenuRow`, and `settings` `menuOnly: headShown` top-bar fallback when the desktop sidebar is collapsed or absent.
- `run-kit/ui/status-signals`: (modify) Document `StatusBar`'s `28px` height (`--rk-status-bar-height`) and its left `sidebarRailWidth` slot hosting `SectionRail` on desktop when the sidebar is open (continuous `1px border-t` across full width, no vertical divider line, fold measurement scoped to the right status-bar track).

## Impact

- `app/frontend/src/globals.css` (`--rk-status-bar-height: 28px`, sidebar scrollbar-gutter removal)
- `app/frontend/src/components/sidebar/section-rail.tsx` & `section-rail.test.tsx`
- `app/frontend/src/components/sidebar/boards-section.tsx` & `boards-section.test.tsx`
- `app/frontend/src/components/sidebar/index.tsx` & `index.test.tsx`
- `app/frontend/src/components/status-bar.tsx` & `status-bar.test.tsx`
- `app/frontend/src/components/top-bar.tsx`, `top-bar-overflow-menu.tsx`, `top-bar-icons.tsx`, `top-bar.test.tsx`
- `app/frontend/src/app.tsx` & `app/frontend/src/components/board/board-page.tsx` (`showSidebarRail` prop to `StatusBar`)
- E2E tests: `app/frontend/tests/e2e/sidebar-section-rail.spec.ts`, `app/frontend/tests/e2e/top-bar-overflow.spec.ts`, `app/frontend/tests/e2e/settings-dialog.spec.ts`

## Open Questions

None — all design questions and nitpicks were resolved and verified via interactive HTML mockups during `/fab-discuss`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Move `SectionRail` (`[ ⚙ Settings ··· ⊞ / ⊟ / ⬒ / 〽 ]`) to the bottom-left slot of the continuous bottom bar on desktop (and bottom of the drawer on mobile) with no vertical divider line | Discussed — user proposed bottom-left placement and explicitly selected Option 1 (continuous bottom bar, no vertical line) | S:98 R:90 A:95 D:95 |
| 2 | Certain | Style the 4 section toggles (`Boards`, `Workspaces`, `Pane`, `Host`) as a right-aligned flush segmented group (`ml-auto`) paired with `[ ⚙ Settings ]` on the left | Discussed — user approved Option 1's `[ ⚙ Settings ··· ⊞ / ⊟ / ⬒ / 〽 ]` layout | S:95 R:90 A:95 D:95 |
| 3 | Certain | Keep top-bar `FleetStrip` bottom / `BOARDS` top border and `>_ Terminal` tile header bottom border at the same `3px` thickness and vertical height (`33px` below stage top) | Discussed — user explicitly requested keeping both rules at the same thickness and vertical height | S:98 R:95 A:95 D:98 |
| 4 | Certain | Add `WhatsNewButton` (`SparklesIcon` + unread dot when `unreadCount > 0`) in the top-right L3 slot and make top-bar `SettingsGearButton` `menuOnly` while `headShown` is true (reappearing in-bar when the sidebar is collapsed, on Host `/`, or on mobile) | Discussed — user requested What's new icon in the top-right where Settings was, with Settings in the bottom-left rail when sidebar is open | S:95 R:90 A:92 D:92 |
| 5 | Certain | Hide the scrollbar track and remove `scrollbar-gutter: stable` on sidebar vertical scroll containers (`nav[aria-label="Groups"] .overflow-y-auto`) so colored workspace headers and selected rows span 100% edge-to-edge | Discussed — user explicitly confirmed removing the 6px gutter gap even when the tree overflows vertically | S:98 R:95 A:95 D:98 |

5 assumptions (5 certain, 0 confident, 0 tentative, 0 unresolved).
