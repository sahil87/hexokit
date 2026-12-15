# Plan: Chrome Polish — StatusBar Lock, Row 1 Refresh & Nameplate, Unified TTY Menu

**Change**: 261215-xyz9-chrome-polish-tty-menu-nameplate
**Intake**: `intake.md`

## Requirements

### UI / Shell & StatusBar: Left-Panel Bottom Lock (1A)

#### R1: Zero Vertical & Horizontal Shift on StatusBar Expand/Collapse
On desktop routes (`!isMobile`), `Shell` SHALL omit bottom padding from the outer `stage` container (`padding: "${STAGE_TOP_PADDING_PX}px ${STAGE_PADDING_PX}px 0 ${STAGE_PADDING_PX}px"`) so the flush `sidebar` column runs to `0px` from the bottom of `stage`, while preserving the `STAGE_PADDING_PX` (`6px`) bottom inset strictly on the floating content/bottombar column. `StatusBar` SHALL align its `status-bar-sidebar-rail` container to the exact left inset (`STAGE_PADDING_PX` = `6px` + `pl-1` = `10px`) and width (`sidebarWidth`) of `Sidebar`'s rail wrapper so `SectionRail` does not move vertically or horizontally when toggling `statusBarExpanded`.

- **GIVEN** a desktop route with the sidebar open and `StatusBar` collapsed (`statusBarExpanded === false`)
- **WHEN** the user clicks `›` (`Expand status bar`) in `SectionRail`
- **THEN** `SectionRail`'s top border remains at `28px` from the viewport bottom (`ΔY = 0px`) and its controls remain horizontally aligned (`ΔX = 0px`)
- **AND** `BottomPanels` / the sidebar tree bottom remains flush against the `28px` rail border with no 6 px gap opening or closing
- **AND** the floating content card retains a `6px` bottom inset above the viewport edge (collapsed) and above `StatusBar`'s `border-t` (expanded).

### UI / Top Bar: Row 1 Refresh Button (2B)

#### R2: In-Bar Refresh Immediately Left of `⋮` in All States
`TopBar` SHALL render `RefreshButton` in-bar on desktop terminal routes as well as non-terminal routes (removing `menuOnly: showAgentTab` from the `refresh` registry entry), ordered in `rightItems` immediately before the trailing overflow menu trigger (`⋮` / `More controls`) after `whats-new` and `settings`. Inside `.rk-terminal-tools`, `RefreshButton` SHALL render at `24×24px` (`height: 24px; width: 24px`) matching `More controls`.

- **GIVEN** a desktop terminal tab with the sidebar open (`headShown === true`)
- **WHEN** Row 1 renders
- **THEN** `Refresh page` renders in-bar at `24px` height immediately left of `More controls` (`⋮`)
- **AND** plain click reloads the page and Shift+click force-reloads.

- **GIVEN** a desktop route with the sidebar collapsed or on Host `/` (`headShown === false`)
- **WHEN** `SettingsGearButton` promotes into Row 1
- **THEN** the trailing L3 order is `Settings gear → Refresh page → More controls` (`[⚙] [⟳] [⋮]`), keeping `Refresh` immediately left of `⋮`.

### UI / Top Bar: Row 1 Host Nameplate Readability (3A)

#### R3: Single-Line Frosted Chrome Pill for Row 1 Host Nameplate
When `Nameplate` renders in Row 1 (`connected !== undefined`), it SHALL render a single-line `24px`-tall frosted chrome pill (`[■ swatch] <host name> [● connected dot]`, with `→ <peekName>` on hover peek) matching `.rk-strip-left-tools button`'s chrome backing plate (`color-mix(in srgb, var(--rk-strip-bg, var(--color-bg-chrome)) 82%, transparent)` and matching subtle border) and SHALL NOT render a second metadata line (`Linux` / `OS · Link · N agents`) or floating `KindGlyph` in Row 1.

- **GIVEN** a desktop route over any host strip effect (`hex`, `halftone`, `scan`, `harlequin`, `rays`, `glow`, `flat`) in dark or light mode
- **WHEN** Row 1 renders the active host nameplate
- **THEN** the nameplate is a single-line `24px` bordered chrome pill containing the swatch, host name, and connection dot with no second line below the name
- **AND** hovering an inactive host square still peeks `→ <hostName>` cleanly in the single-line pill.

#### R4: Host OS, Link, and Agent Summary in `HostDetails` Popover
`HostDetails` SHALL accept optional `os`, `kind`, `link`, and `agents` facts from `Nameplate` and display them on a summary line inside the `HostDetails` click popover (with `KindGlyph` when `kind` is present, capitalized `os` and `link`, and `{N} agent(s)` when `agents` is defined) below `user@machine` and above `<HostMetrics />`.

- **GIVEN** the user clicks the Row 1 host nameplate pill
- **WHEN** the `HostDetails` popover opens
- **THEN** the popover displays `<name> · Connected/Disconnected`, `user@machine`, the `OS · Link · N agents` summary line (for every available field), and live host metrics.

### UI / Menus & Surface Layout: Global `⋮` Diet & Shared TTY `▾` Menu (4A)

#### R5: Slim Desktop-Terminal Row 1 `⋮` Menu Without Duplicates or Status-Bar Toggle
`TopBar` SHALL remove the `status-bar-toggle` (`Expand/Collapse status bar`) entry from `rightItems` completely. When `showAgentTab` is true (desktop terminal mode), `TopBar` SHALL suppress `terminal-tools` (`Find`, `Export`), `copy-pane-id`, `split`, `rename-tab`, `copy-link`, `close-pane`, and `layout` from `rightItems` so Row 1 `⋮` renders only `VIEW` (`Fixed width`, `Terminal` font stepper, `App zoom` stepper) and `APP` (`Operator`, `What's new`, `Settings`, `Help`, `Shortcuts`, `Theme`, `Restart HexoKit`, version) — with no `TAB` section. Mobile terminal (`isMobile`) and Board (`mode === "board"`) routes SHALL preserve their existing `split`, `close-pane`/`Kill`, `copy-link`, and `layout` rows in `⋮`.

- **GIVEN** a desktop terminal tab (`showAgentTab === true`)
- **WHEN** the user opens Row 1 `More controls` (`⋮`)
- **THEN** the menu contains no `Expand/Collapse status bar` row, no `TAB` section, no `Find in terminal`, `Export terminal output`, `Copy pane ID`, `Split`, `Rename tab`, `Copy tab link`, `Close pane`, or `Layout` rows
- **AND** `Fixed width`, `Terminal` font stepper, `App zoom` stepper, and all `APP` rows remain accessible.

- **GIVEN** a mobile terminal viewport (`isMobile === true`) or Board route (`mode === "board"`)
- **WHEN** the user opens `More controls`
- **THEN** `Split`, `Close pane`/`Kill`, `Copy tab link`, and `Layout` (terminal mobile) remain available in the menu.

#### R6: Shared `<TtyOverflowMenu>` (`▾`) and Identical Right-Side Cluster Across Unified Row 2 and Split TTY Tile Header
A shared `<TtyOverflowMenu>` (`▾` chevron button, `aria-label="More terminal actions"`, `useOccludes("transient", open)`) SHALL render at the very right end of BOTH the Unified Row 2 solo TTY bar and every Split TTY tile header, holding strictly the extra TTY pane actions (`Find in terminal` and `Export terminal output ▸` on the primary bare tty leaf, plus `Copy pane ID` with `%N` for that tile's active pane) and zero repeats of visible bar icons. Both TTY bars SHALL share the same right-side anatomy: context usage (`pct · t/s`, clickable for `Agent details` popover) `|` `[Split H | Split V | Close Pane]` · `[🔗 Copy tab link]` · `[↗ Pop out]` (followed on Split TTY tile headers by `|` `[↩ Send home]` for foreign tiles, `[⤢ Expand]`, `|` `[✕ Close tile]`, and `[▾]` at the very end). Split TTY tile headers SHALL NOT render `TtyHeaderCwd` (folder path) and SHALL NOT duplicate context usage on the left side of the header.

- **GIVEN** a desktop terminal tab in solo mode (Unified Row 2, `singleTerminal === true`)
- **WHEN** the user inspects Row 2 and clicks `▾` (`More terminal actions`)
- **THEN** the right side displays `usage | [Split H | Split V | Close Pane] [🔗] [↗] [▾]`
- **AND** the `▾` menu contains `Find in terminal`, `Export terminal output ▸` (with the 4 export actions), and `Copy pane ID (%N)`.

- **GIVEN** a desktop terminal tab in split mode (e.g. TTY beside Web/Code/GUI tile)
- **WHEN** the user inspects the TTY tile header and clicks `▾` (`More terminal actions`)
- **THEN** no folder path (`tty-hdr-cwd`) renders in the TTY tile header
- **AND** context usage renders on the right beside the split buttons (`usage | [Split H | Split V | Close Pane] [🔗] [↗] | [⤢] | [✕] [▾]`) with `▾` at the very right end
- **AND** clicking `▾` opens the same `<TtyOverflowMenu>` containing `Find in terminal`, `Export terminal output ▸` (on the primary tty leaf), and `Copy pane ID (%N)`.

### Design Decisions

#### Flush Sidebar Column in Stage Grid (1A)
**Decision**: Remove bottom padding from `Shell`'s `stage` container and apply `STAGE_PADDING_PX` (`6px`) bottom padding only to the floating content/bottombar column; align `StatusBar`'s `status-bar-sidebar-rail` left inset (`6px`) and width (`sidebarWidth`) with `Sidebar`'s rail.
**Why**: Keeps `SectionRail` and `BottomPanels` pixel-locked (`ΔY = 0px`, `ΔX = 0px`) across StatusBar expand/collapse while keeping the floating content tile inset 6 px from the bottom chrome.
**Rejected**: Padding `StatusBar` or moving `StatusBar` inside `stage` (would inset the full-width frame strip or leave a stray 6 px gap below the sidebar).
*Introduced by*: 261215-xyz9-chrome-polish-tty-menu-nameplate

#### Pin Refresh Immediately Left of `⋮` (2B)
**Decision**: Promote `RefreshButton` out of `⋮` into Row 1 (`24×24px`) and order `refresh` after `settings`/`whats-new` in `rightItems` so it sits immediately left of `⋮` whether the sidebar is open or collapsed.
**Why**: Reloading is a high-frequency action and keeping its slot fixed relative to `⋮` prevents muscle-memory drift when collapsing the sidebar.
**Rejected**: Option 2A (`Refresh → Gear → ⋮` when collapsed), which shifts Refresh one slot left whenever the sidebar closes.
*Introduced by*: 261215-xyz9-chrome-polish-tty-menu-nameplate

#### Single-Line Frosted Chrome Pill for Row 1 Host Nameplate (3A)
**Decision**: Render Row 1's host nameplate as a single-line `24px` chrome-backed pill `[■] <name> ●` matching `<` `>`, and move `OS · Link · N agents` (with kind glyph) into the `HostDetails` click popover.
**Why**: 32 px titlebars have no vertical room for two lines, and `text-shadow` cannot mask high-contrast hex/halftone SVG strokes; a frosted chrome pill makes the nameplate crisp on every strip effect and signals clickability.
**Rejected**: 3B (inline rack glyph adds clutter), 3C (horizontal metadata eats drag-handle width), 3D (borderless scrim has weaker affordance beside bordered `<` `>`).
*Introduced by*: 261215-xyz9-chrome-polish-tty-menu-nameplate

#### Shared TTY `▾` Menu & Desktop-Terminal Row 1 `⋮` Diet (4A)
**Decision**: Remove `status-bar-toggle`, per-pane TTY tools, and bar-visible duplicates from desktop-terminal Row 1 `⋮`; move `Find`, `Export ▸`, and `Copy pane ID` into a shared `<TtyOverflowMenu>` (`▾`) mounted at the very right end of both Unified Row 2 and Split TTY tile headers, with identical right-side cluster anatomy (`usage | splits · copy-link · popout`) and no folder path on split TTY headers.
**Why**: Eliminates cross-surface menu clutter and duplication while giving solo and split TTY surfaces one symmetric mental model; `Fixed width` and `Terminal` font stay in Row 1 `⋮` VIEW because terminal font also governs boards.
**Rejected**: 4B (moving `Terminal` font and `Fixed width` into TTY `▾`, which would hide board-applicable font sizing behind a terminal tile menu).
*Introduced by*: 261215-xyz9-chrome-polish-tty-menu-nameplate

### Deprecated Requirements

#### `StatusBarToggleMenuRow` in Row 1 Overflow Menu
**Reason**: StatusBar expand/collapse is directly reachable via `SectionRail`'s `›`/`‹`, the collapsed-sidebar `StatusBar` `‹`, and the command palette; duplicating it in `⋮` added clutter.
**Migration**: Use `SectionRail` `›`/`‹`, collapsed-sidebar `StatusBar` `‹`, or the command palette `View: Toggle Status Bar` action.

#### Two-Line `.rk-terminal-host` Metadata Row in Row 1
**Reason**: Two stacked lines inside a 32 px titlebar cramped text and failed legibility over textured strip effects.
**Migration**: `OS · Link · N agents` renders inside the `HostDetails` popover when clicking the single-line Row 1 host pill.

#### `TtyHeaderCwd` in Split TTY Tile Headers
**Reason**: Row 2 already displays the active tab's folder path; repeating it inside split TTY tile headers consumed scarce horizontal width.
**Migration**: Active tab's folder path remains visible in Row 2 and the `PANE` sidebar panel.

## Tasks

### Phase 1: Core Chrome Fixes

- [x] T001 [P] Lock desktop left-panel bottom geometry on StatusBar toggle (1A): remove `STAGE_PADDING_PX` bottom padding from `stageStyle` in `app/frontend/src/components/shell/shell.tsx` and keep the `6px` bottom inset on the floating content/bottombar column; align `StatusBar` left padding and `status-bar-sidebar-rail` width in `app/frontend/src/components/status-bar.tsx`; update `app/frontend/src/components/shell/shell.test.tsx` and `app/frontend/src/components/status-bar.test.tsx`. <!-- R1 -->
- [x] T002 [P] Promote `RefreshButton` into Row 1 immediately left of `⋮` (2B): remove `menuOnly: showAgentTab` on `refresh` and place `refresh` after `whats-new`/`settings` in `rightItems` in `app/frontend/src/components/top-bar.tsx`; add `24px` sizing for Row 1 `Refresh page` (and `Open settings` when collapsed) in `.rk-terminal-tools` in `app/frontend/src/globals.css`; update `app/frontend/src/components/top-bar.test.tsx`. <!-- R2 -->
- [x] T003 [P] Convert Row 1 host nameplate to single-line `24px` frosted chrome pill (3A) and surface `OS · Link · Agents` in `HostDetails`: update `app/frontend/src/components/desktop-shell/nameplate.tsx`, `app/frontend/src/components/host-details.tsx`, and `.rk-terminal-host` styles in `app/frontend/src/globals.css`; update `app/frontend/src/components/desktop-shell/nameplate.test.tsx` and `app/frontend/src/components/desktop-shell/titlebar-strip.test.tsx`. <!-- R3, R4 -->

### Phase 2: Menu Diet & Unified TTY Surface Header

- [x] T004 Slim desktop-terminal Row 1 `⋮` menu (4A) and unify Unified Row 2 + Split TTY tile header right cluster with shared `<TtyOverflowMenu>` (`▾`): remove `status-bar-toggle` and suppress `terminal-tools`, `copy-pane-id`, `split`, `rename-tab`, `copy-link`, `close-pane`, `layout` when `showAgentTab` in `app/frontend/src/components/top-bar.tsx`; build `<TtyOverflowMenu>` and shared usage/details rendering in `app/frontend/src/components/minimal-terminal.tsx`; wire `<TtyOverflowMenu>` into Unified Row 2 `paneActions` in `app/frontend/src/app.tsx`; move context usage to the right beside `PaneSegment` · `CopyLink` · `PopOut`, remove `TtyHeaderCwd`, and mount `<TtyOverflowMenu>` at the very right end of Split TTY tile headers in `app/frontend/src/components/surface-layout.tsx` and `app/frontend/src/components/tty-header-telemetry.tsx`; update unit tests (`top-bar.test.tsx`, `minimal-terminal.test.tsx`, `tty-header-telemetry.test.tsx`, `surface-layout*.test.tsx`). <!-- R5, R6 -->

### Phase 3: Verification, E2E & Study Registration

- [x] T005 Register `docs/wiki/chrome-polish-nitpicks-studies.html` in `docs/specs/index.md`, run full verification gates (`just test-frontend`, `tsc --noEmit`, affected Playwright e2e specs via `just test-e2e`), update any e2e specs whose assertions changed per Test Integrity, and author a `just demo` spec for Before/After PR evidence. <!-- R1, R2, R3, R4, R5, R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Toggling `StatusBar` expand/collapse on desktop produces zero vertical or horizontal shift (`ΔY = 0px`, `ΔX = 0px`) on `SectionRail` and zero gap change beneath `BottomPanels`/sidebar tree, while the floating content column retains a 6 px bottom inset.
- [x] A-002 R2: `Refresh page` renders in-bar in Row 1 at `24px` height immediately left of `More controls` (`⋮`) on desktop terminal mode, and stays immediately left of `⋮` (`[⚙] [⟳] [⋮]`) when the sidebar is collapsed or on `/`.
- [x] A-003 R3: Row 1 host nameplate renders as a single-line `24px` frosted chrome pill (`[■] <name> ●`) with no second metadata line or unbacked rack icon, readable over `hex` and all other strip effects in dark and light themes.
- [x] A-004 R4: Clicking the Row 1 host pill opens `HostDetails` displaying `OS · Link · N agents` (with kind glyph) below `user@machine` and above live host metrics.
- [x] A-005 R5: Desktop-terminal Row 1 `⋮` menu omits `Expand/Collapse status bar`, `TAB` section duplicates (`Split H/V`, `Rename tab`, `Copy tab link`, `Close pane`, `Layout`), and TTY tools (`Find`, `Export`, `Copy pane ID`), while keeping `Fixed width`, `Terminal` font, `App zoom`, and `APP` rows.
- [x] A-006 R6: Unified Row 2 (solo) and Split TTY tile header render the identical right-side TTY cluster (`usage | [Split H | Split V | Close Pane] [🔗] [↗]`), mount `<TtyOverflowMenu>` (`▾`) at the very right end containing `Find in terminal`, `Export terminal output ▸`, and `Copy pane ID (%N)`, and omit `TtyHeaderCwd` from Split TTY tile headers.

### Behavioral Correctness

- [x] A-007 R5: Mobile terminal (`isMobile`) and Board (`mode === "board"`) overflow menus still retain their fallback `Split`, `Close pane`/`Kill`, `Copy tab link`, and `Layout` rows.
- [x] A-008 R6: Clicking `▾` (`More terminal actions`) registers transient occlusion (`useOccludes("transient", open)`), closes on Escape and outside click, expands `Export terminal output ▸` inline with alt-screen disable handling on pane history, and copies the owning tile's active pane ID with a toast.

### Removal Verification

- [x] A-009 R5: `StatusBarToggleMenuRow` and the `status-bar-toggle` registry entry are removed with no dead symbols left behind.
- [x] A-010 R3: Two-line `.rk-terminal-host` stacking rules (`flex-direction: column`, `padding-left: 24px`, absolute `KindGlyph` offset) are retired from `globals.css`.
- [x] A-011 R6: `TtyHeaderCwd` is no longer rendered in `SurfaceLayout` split TTY tile headers (and unused code cleaned up if no call sites remain).

### Scenario Coverage

- [x] A-012 R1: Unit tests in `shell.test.tsx` and `status-bar.test.tsx` verify zero bottom padding on `stage`, 6 px bottom inset on content, and aligned `status-bar-sidebar-rail` geometry.
- [x] A-013 R2: Unit tests in `top-bar.test.tsx` verify `Refresh page` is in-bar in desktop terminal mode and ordered `Gear → Refresh → chevron` when collapsed.
- [x] A-014 R3: Unit tests in `nameplate.test.tsx` and `titlebar-strip.test.tsx` verify single-line pill rendering and `HostDetails` popover metadata.
- [x] A-015 R5: Unit tests in `top-bar.test.tsx`, `minimal-terminal.test.tsx`, `tty-header-telemetry.test.tsx`, and `surface-layout*.test.tsx` verify slimmed `⋮`, `<TtyOverflowMenu>` rows, right-side usage placement, and absence of `TtyHeaderCwd` in split headers.

### Code Quality

- [x] A-016 Pattern consistency: Changes follow HexoKit's `controlClass`, `DetailsPopover`/`@floating-ui/react`, `Tip`, `useOccludes`, and TypeScript type-narrowing conventions without adding redundant helpers or narrated comments.
- [x] A-017 Verification gates: `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, and affected `just test-e2e` specs pass cleanly; `just build` succeeds.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Fix StatusBar shift via `1A`: 0 px bottom padding on sidebar column, 6 px bottom padding on floating content/bottombar column only, and pixel-locked StatusBar rail inset/width | Locked by user from design study | S:95 R:90 A:95 D:95 |
| 2 | Certain | Promote `RefreshButton` to Row 1 at `24×24px` immediately left of `⋮` in all states (`2B`: `[⟳] [⋮]` open, `[⚙] [⟳] [⋮]` collapsed) | Locked by user from design study | S:95 R:95 A:95 D:95 |
| 3 | Certain | Replace two-line Row 1 host nameplate with single-line `24px` frosted chrome pill `[■] ws-03 ●` (`3A`) and render `OS · Link · N agents` inside `HostDetails` popover | Locked by user from design study | S:95 R:90 A:95 D:95 |
| 4 | Certain | Adopt `4A` menu split: remove `Expand status bar`, TTY tools, and bar duplicates from desktop-terminal Row 1 `⋮`; keep `Fixed width`, `Terminal` font, `App zoom`, and `APP` rows in `⋮` | Locked by user from design study | S:95 R:90 A:95 D:95 |
| 5 | Certain | Mount shared `<TtyOverflowMenu>` (`▾`) at the very right end of both Unified Row 2 and Split TTY tile header with identical right-side cluster (`usage \| splits · copy-link · popout`) and no folder path on split TTY header | Locked by user from design study | S:95 R:90 A:95 D:95 |
| 6 | Confident | Preserve fallback `split`, `close-pane`/`Kill`, `copy-link`, and `layout` rows inside `⋮` on mobile terminal and Board routes | Mobile has no desktop TTY header and Board acts on focused tile | S:80 R:90 A:90 D:85 |
| 7 | Confident | In split TTY headers, show `Find` and `Export` in `<TtyOverflowMenu>` on the primary bare tty leaf (`firstBareTtyLeafId`), and `Copy pane ID` on every visible tty tile for that tile's active pane | Matches existing primary-only find/export wiring in `SurfaceLayout` | S:75 R:85 A:85 D:80 |

7 assumptions (5 certain, 2 confident, 0 tentative).

## Deletion Candidates

- `app/frontend/src/components/desktop-shell/nameplate.tsx` (`connected === undefined` multi-field fold branch) — `Nameplate` is only mounted in production with `connected` defined (single-line pill); the legacy non-terminal multi-field fold branch is exercised only by `nameplate.test.tsx` and could be retired in a dedicated cleanup if no standalone consumer returns.

