# Plan: Bottom-Left Sidebar Rail, Top Rule Symmetry, What's New Top-Bar Icon, and Full-Bleed Sidebar Rows

**Change**: 261211-lh5d-sidebar-bottom-rail-whats-new
**Intake**: `intake.md`

## Requirements

### UI: Sidebar & Status Bar Chrome (`SectionRail`, `FleetStrip`, `StatusBar`)

#### R1: `SectionRail` Layout (`[ ⚙ Settings ··· ⊞ | ⊟ | ⬒ | 〽 ]`)
`SectionRail` (`app/frontend/src/components/sidebar/section-rail.tsx`) SHALL render a full-width `justify-between` row containing:
1. A left-aligned Settings toggle button (`aria-label="Open settings"`, `aria-pressed={isOpen}`, wrapped in `<Tip label="Settings" kbd={chord} placement="top">`) showing `GearIcon` and a `Settings` label that toggles `useSettingsDialog()` (`isOpen ? closeSettings() : openSettings()`).
2. A right-aligned (`ml-auto`) flush segmented group (`inline-flex items-stretch rounded border border-border shrink-0`) holding the four section-visibility toggle buttons (`Boards`, `Workspaces`, `Pane`, `Host`) in fixed order, separated by `border-l border-border` hairlines with `rounded-l-[3px]` / `rounded-r-[3px]` outer corners and `controlClass({ variant: "segment", flush: true, pressed: visible })`.

- **GIVEN** `SectionRail` is rendered
- **WHEN** the user inspects its controls
- **THEN** the first button is `Open settings` (`GearIcon` + `Settings` text) and the trailing bordered group contains `Toggle Boards section`, `Toggle Workspaces section`, `Toggle Pane section`, and `Toggle Host section` as flush segments
- **AND** clicking `Open settings` toggles the Settings overlay and updates `aria-pressed`

#### R2: Bottom-Left Continuous Status Bar Placement on Desktop & Drawer-Bottom Placement on Mobile
On desktop (`!isMobile`), when the sidebar is visible (`sidebarOpen && !zenActive` on sidebar-bearing routes), `StatusBar` (`app/frontend/src/components/status-bar.tsx`) SHALL render `SectionRail` in a left slot of width `sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` under the single continuous `1px border-t border-border` top seam with **no vertical divider line** between the left rail slot and the right status-bar clusters, and SHALL subtract that left slot width from the available width passed to `computeStatusBarFold`. `--rk-status-bar-height` SHALL be `28px`. On mobile (`isMobile`), `Sidebar` (`app/frontend/src/components/sidebar/index.tsx`) SHALL render `SectionRail` at the bottom of the drawer immediately above `SidebarFooter`. `SectionRail` SHALL NOT render at the top of `Sidebar`.

- **GIVEN** the desktop terminal or board route with the sidebar open
- **WHEN** `StatusBar` renders
- **THEN** `SectionRail` (`data-testid="section-rail"`) renders in the left `sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` slot of `StatusBar` with no vertical `border-r` divider, and `StatusBar`'s window/host clusters render in the remaining right track
- **AND** on mobile (`375×812`, coarse pointer) with the navigation drawer open, `SectionRail` renders at the bottom of the drawer above `SidebarFooter`

#### R3: Top-Left `FleetStrip` Placement & `3px` Horizontal Rule Symmetry
With `SectionRail` moved to the bottom, `FleetStrip` (`app/frontend/src/components/sidebar/boards-section.tsx`) SHALL be the first child of `Sidebar` (`nav[aria-label="Groups"]`) on desktop (and immediately below `SidebarBrand` on mobile), without a top border (`border-t` removed), and SHALL have a `33px` desktop height (`h-[33px]`) so that the `border-t-[3px] border-border` of the section immediately below `FleetStrip` (`BoardsSection`, `ServerPanel`, or `Groups & Tabs`) aligns at the same vertical offset (`33px` below stage top) and `3px` thickness as the `>_ Terminal` tile header's `h-[35px] border-b-[3px] border-border`.

- **GIVEN** the desktop terminal route with the sidebar open
- **WHEN** `FleetStrip` and the `>_ Terminal` tile header render
- **THEN** `FleetStrip` has no top border and is `33px` tall on desktop so the `3px` top border of the section below `FleetStrip` aligns vertically with the `3px` bottom border of the `>_ Terminal` tile header

#### R4: Top-Right `WhatsNewButton` in L3 & Conditional `SettingsGearButton` Fallback
In `TopBar` (`app/frontend/src/components/top-bar.tsx`):
1. The `whats-new` registry entry SHALL render `WhatsNewButton` in-bar on desktop (`menuOnly: isMobile`) in L3 after `refresh`, using a shared `SparklesIcon` (`top-bar-icons.tsx`, also used by `WhatsNewMenuRow`), `aria-label="What's new"`, a `Tip` (`What's new` or `What's new ({N} unread)`), calling `openHelp()` from `useAnnouncements()`, and rendering an accent-green corner dot (`data-testid="whats-new-unread-dot"`) when `unreadCount > 0`.
2. The `settings` registry entry SHALL set `menuOnly: headShown` so `SettingsGearButton` yields its in-bar top-right slot while the desktop sidebar is open (`headShown === true`, when `[ ⚙ Settings ]` is visible in the bottom-left `SectionRail`), and renders in-bar when the sidebar is collapsed (`⌘\`), on the Host route (`/`), on mobile, or when the bar is too narrow for `SidebarHead`.

- **GIVEN** the desktop terminal route with the sidebar open (`headShown === true`)
- **WHEN** the user inspects the top-right cluster
- **THEN** `WhatsNewButton` (`aria-label="What's new"`) renders in-bar in L3 after `Refresh page`, while `Settings` is in the `More controls` menu and `[ ⚙ Settings ]` is in the bottom-left `SectionRail`
- **AND** when the user collapses the sidebar (`Toggle navigation`), `SettingsGearButton` (`aria-label="Open settings"`) renders in-bar in the top-right cluster

#### R5: Full-Bleed Sidebar Rows (No `scrollbar-gutter` Gap on Sidebar Scroll Containers)
Sidebar vertical scroll containers (`nav[aria-label="Groups"] .overflow-y-auto` in `app/frontend/src/globals.css`) SHALL set `scrollbar-gutter: auto` and hide the native 6px scrollbar (`scrollbar-width: none` and `::-webkit-scrollbar { display: none }`) without flipping to `overflow-y: hidden` at rest, so colored workspace headers, group rows, and selected window rows extend 100% edge-to-edge across the full `sidebarWidth` up to the resize sash whether the tree overflows vertically or not.

- **GIVEN** a workspace header or selected window row inside `nav[aria-label="Groups"] [role="tree"]`
- **WHEN** rendered on desktop (whether the tree overflows vertically or not)
- **THEN** no 6px `scrollbar-gutter` track is reserved on the right edge of `role="tree"`, and the row's bounding box width equals the `role="tree"` container's full client/offset width (`sidebarWidth`)

### Design Decisions

#### Bottom-left `SectionRail` rides `StatusBar`'s left track on desktop and `Sidebar`'s bottom on mobile
**Decision**: Render `SectionRail` inside `StatusBar`'s left `sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` slot on desktop when `showSidebarRail` is true (`sidebarOpen && !zenActive`), and at the bottom of `Sidebar` (`nav[aria-label="Groups"]`, above `SidebarFooter`) on mobile (`isMobile`), mirroring the `SidebarHead` / `SidebarBrand` and `StatusBar` / `SidebarFooter` split.
**Why**: Keeping `aside[aria-label="Sidebar"]` in `Shell`'s `stage` preserves the `sidebarBottom == tileBottom` (`6px` above `StatusBar`) stage geometry invariant (`surface-layout.spec.ts`), while placing `SectionRail` in `StatusBar`'s left slot under one continuous `1px border-t border-border` eliminates any vertical divider crosshair and puts the otherwise empty bottom-left status-bar span (when `PANE` is open) to work.
**Rejected**: Adding a vertical `border-r` divider through the bottom bar (creates an awkward `┼` intersection next to the floating Terminal card's rounded corner); keeping `SectionRail` at the top-left of `Sidebar` (stacks 4 rows of buttons in the top-left corner and leaves the bottom-left under `HOST` empty).
*Introduced by*: 261211-lh5d-sidebar-bottom-rail-whats-new

## Tasks

### Phase 1: Core Sidebar Rail, FleetStrip & CSS Scrollbar Gutter

- [x] T001 Update `app/frontend/src/globals.css` (`--rk-status-bar-height: 28px` and `nav[aria-label="Groups"] .overflow-y-auto` rules removing `scrollbar-gutter: stable` and hiding the 6px scrollbar track) and `app/frontend/src/components/sidebar/boards-section.tsx` (`FleetStrip` top-border removal and `h-[33px]` desktop height for `3px` rule symmetry with the terminal tile header) <!-- R2, R3, R5 -->
- [x] T002 Update `app/frontend/src/components/sidebar/section-rail.tsx` to render the left `[ ⚙ Settings ]` toggle button (`useSettingsDialog()`, `useKeybindings()`, `GearIcon`, `Tip`) and the right-aligned (`ml-auto`) flush segmented 4-button panel toggle group (`Boards`, `Workspaces`, `Pane`, `Host`), and relocate `<SectionRail />` in `app/frontend/src/components/sidebar/index.tsx` from the top of `<nav>` to the bottom on mobile (`{isMobile && <SectionRail />}` above `<SidebarFooter />`) <!-- R1, R2 -->

### Phase 2: StatusBar Bottom-Left Integration & TopBar What's New / Settings Fallback

- [x] T003 Update `app/frontend/src/components/status-bar.tsx`, `app/frontend/src/app.tsx`, and `app/frontend/src/components/board/board-page.tsx` to accept `showSidebarRail?: boolean`, render `<SectionRail />` in the left `sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` slot of `StatusBar` when `showSidebarRail` is true (with no vertical divider line), and subtract that slot width from `StatusBar`'s fold measurement budget <!-- R2 -->
- [x] T004 Add `SparklesGlyph` to `app/frontend/src/components/top-bar-icons.tsx`, update `WhatsNewMenuRow` in `app/frontend/src/components/top-bar-overflow-menu.tsx` to use `SparklesGlyph`, and update `app/frontend/src/components/top-bar.tsx` to add `WhatsNewButton` (`id: "whats-new"`, `menuOnly: isMobile`) in L3 and set `menuOnly: headShown` on `settings` so `SettingsGearButton` falls back to the top bar when the desktop sidebar head is not shown <!-- R4 -->

### Phase 3: Unit & E2E Test Updates and Verification

- [x] T005 Update unit and e2e tests in `app/frontend/src/components/sidebar/section-rail.test.tsx`, `app/frontend/src/components/sidebar/boards-section.test.tsx`, `app/frontend/src/components/sidebar/index.test.tsx`, `app/frontend/src/components/status-bar.test.tsx`, `app/frontend/src/components/top-bar.test.tsx`, `app/frontend/tests/e2e/sidebar-section-rail.spec.ts`, and `app/frontend/tests/e2e/top-bar-overflow.spec.ts`, and run verification gates <!-- R1, R2, R3, R4, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `SectionRail` renders `[ ⚙ Settings ]` (`aria-label="Open settings"`, `aria-pressed`) on the left and the 4 section toggles (`Boards`, `Workspaces`, `Pane`, `Host`) as a right-aligned flush segmented group on the right
- [x] A-002 R2: On desktop with the sidebar open, `StatusBar` renders `SectionRail` in its left `sidebarWidth + STAGE_PADDING_PX + STAGE_COLUMN_GAP_PX` slot under a single continuous `1px border-t` with no vertical divider line, and on mobile `Sidebar` renders `SectionRail` at the bottom of the drawer above `SidebarFooter`
- [x] A-003 R3: `FleetStrip` is the first desktop child of `Sidebar` with `h-[33px]` and no top border so the `3px` top border of the section below it aligns vertically with the `3px` bottom border of the `>_ Terminal` tile header
- [x] A-004 R4: `TopBar` renders `WhatsNewButton` (`aria-label="What's new"`, `SparklesGlyph`, unread dot when `unreadCount > 0`) in L3 on desktop, and `SettingsGearButton` is `menuOnly` while `headShown` is true and in-bar when `headShown` is false
- [x] A-005 R5: `nav[aria-label="Groups"] .overflow-y-auto` reserves no 6px `scrollbar-gutter` track (`scrollbar-gutter: auto`, `scrollbar-width: none`, `::-webkit-scrollbar { display: none }`), so sidebar rows span 100% of `sidebarWidth`

### Behavioral Correctness

- [x] A-006 R1: Clicking `Open settings` in `SectionRail` opens and closes the Settings overlay and updates `aria-pressed`
- [x] A-007 R2: `StatusBar` subtracts the left `sidebarRailWidth` slot from its fold measurement when `showSidebarRail` is true, and uses full `root.clientWidth` when `showSidebarRail` is false/omitted
- [x] A-008 R4: Clicking `What's new` in `TopBar` opens the What's new reader via `openHelp()`, and collapsing the desktop sidebar (`Toggle navigation`) restores `SettingsGearButton` (`Open settings`) to the top-right bar

### Scenario Coverage

- [x] A-009 R1: Unit tests in `section-rail.test.tsx` verify the Settings toggle button and the 4 flush segmented section toggles
- [x] A-010 R2: Unit tests in `status-bar.test.tsx` and e2e tests in `sidebar-section-rail.spec.ts` verify `SectionRail` in `StatusBar` on desktop and in the drawer on mobile
- [x] A-011 R4: Unit tests in `top-bar.test.tsx` and e2e tests in `top-bar-overflow.spec.ts` verify `WhatsNewButton` and `SettingsGearButton`'s `headShown`-gated `menuOnly` behavior

### Edge Cases & Error Handling

- [x] A-012 R2: On the Host route (`/`) and when zen mode is active (`zenActive === true`), `showSidebarRail` is false/omitted so `StatusBar` renders no `SectionRail` and `TopBar` (when not in zen) renders `SettingsGearButton` in-bar

### Code Quality

- [x] A-013 Pattern consistency: New code follows naming and structural patterns of surrounding code (`controlClass`, `ControlGlyph`, `Tip`, `useKeybindings`)
- [x] A-014 No unnecessary duplication: Shared `SparklesGlyph` in `top-bar-icons.tsx` is reused by both `WhatsNewButton` and `WhatsNewMenuRow`
- [x] A-015 Type safety: TypeScript compiles cleanly (`tsc --noEmit`) with no `as` type assertions where narrowing suffices

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Render `SectionRail` inside `StatusBar` on desktop (`showSidebarRail`) and at the bottom of `Sidebar` on mobile (`isMobile`) | Mirrors the established `SidebarHead` / `SidebarBrand` and `StatusBar` / `SidebarFooter` architecture while preserving `Shell`'s `stage` bounding-box invariants | S:95 R:92 A:95 D:95 |
| 2 | Certain | Make `whats-new` `menuOnly: isMobile` and `settings` `menuOnly: headShown` in `TopBar` | Puts `WhatsNewButton` in the top-right bar on desktop, keeps the 375px mobile top bar untouched, and restores `SettingsGearButton` to the top bar whenever the desktop sidebar head is not shown | S:95 R:90 A:94 D:92 |

2 assumptions (2 certain, 0 confident, 0 tentative).
