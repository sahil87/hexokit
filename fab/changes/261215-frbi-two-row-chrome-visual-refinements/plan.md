# Plan: Two-Row Desktop Chrome Visual Refinements (1A + 2A + 3A)

**Change**: 261215-frbi-two-row-chrome-visual-refinements
**Intake**: `intake.md`

## Requirements

### UI / Top Bar: Active Host Square Selector (1A)

#### R1: Scoped Active Ring and Waiting-Dot Variables on `.rk-host-squares`
The `.rk-host-squares` container MUST define `--rk-strip-bg` (inline `chrome` hex, defaulting to `var(--color-bg-chrome)`) and `--rk-strip-ring` (`var(--color-text-primary)`) so `.rk-strip-sq-on`, `.rk-strip-sq-lifted`, and `.rk-strip-sq-dot` render identically inside Row 2 `SidebarHead` as well as Row 1 `.rk-strip`.

- **GIVEN** `HostSquares` is mounted inside Row 2 `SidebarHead` (outside `.rk-strip`)
- **WHEN** any host square has `row.active === true` or a background host has `row.waiting > 0`
- **THEN** the active square paints its moat + outer ring `box-shadow` without CSS IACVT invalidation
- **AND** the waiting dot paints its `1.5px` `--rk-strip-bg` halo cutout cleanly.

#### R2: Compact 16 px Squares, 6 px Gap, Tighter 3 px Ring Spread, and Bleed-Safe Folding
In `SidebarHead` compact mode (`compactGap`), `HostSquares` SHALL render `16×16` squares (`rk-strip-sq-compact`, `border-radius: 3.5px`) with a `6px` gap (`gap-[6px]`, drag pitch `22px`) and a `1.5px` moat + `1.5px` stroke (`3px` spread) active ring. `computeVisibleHostSquares` MUST reserve `4px` horizontal bleed per side (`bleedPx = 4`, `8px` total) when computing fit so the active ring never clips, and `SidebarHead` MUST NOT clip ring bleed with `overflow-hidden`.

- **GIVEN** 6 hosts are rendered in `SidebarHead` at default desktop sidebar widths (`220–240px`)
- **WHEN** the first or last visible square is active or dragged
- **THEN** the active ring keeps balanced `3px` air against adjacent squares, never clips at `SidebarHead` boundaries, and drag reorder tracks the `22px` compact pitch accurately.

### UI / Top Bar & Surface Layout: Multi-Surface Ownership Split (2A)

#### R3: Promote-on-Solo, Delegate-on-Split Row 2 Tab Bar
On desktop non-zen, non-popout terminal routes with a visible local `tty` (`showAgentTab`), Row 2 renders `TerminalHeading`. `TerminalHeading` MUST promote agent telemetry (`[CLI · model]` chip and live `usage` readout) and right-side `paneActions` (`PaneSegment` + `PopOutButton`) **only** when `singleTerminal` is true (solo local `tty`, `arity === 1`), and its `border-r` divider on the usage cluster MUST render **only** when right-side actions are present (never orphaned). At `arity >= 2` (splits such as `tty + code`, `tty + web`, `tty + @N/tty`), Row 2 SHALL render pure tab identity (`[StatusDot] tabName`, branch, folder) on the left and surface `LayoutChip` (`▦`) on the right (while `Layout` stays in `More controls` at `arity === 1`). Non-`tty` solo layouts (`useWebOnlyLayout`) retain the standard breadcrumb bar contract.

- **GIVEN** a desktop terminal tab transitions from 1 surface (`tty`) to 2 surfaces (`tty + code`, `tty + web`, or `tty + @N/tty`)
- **WHEN** the split renders
- **THEN** Row 2 omits the `[CLI · model]` chip, live usage pill, and right divider (`border-r`), keeping `[StatusDot] tabName`, branch, and folder on the left and `LayoutChip` on the right
- **AND** toggling back to solo `tty` restores Row 2's promoted telemetry, `border-r` separator, and `paneActions`.

#### R4: Readable Split `tty` Tile Telemetry Fold Priority
`TTY_TELEMETRY_FOLD_WIDTHS` in `tty-header-telemetry.tsx` SHALL fold secondary context segments (`ctxBar: 660`, `tokens: 720`, `cwd: 780`, `note: 840`) ahead of primary model/speed telemetry (`model: 360`, `effort: 480`, `tps: 540`) so model names remain readable in 50/50 desktop splits (~550–640 px) while preserving full token tooltips and the no-capacity `tokensText` fallback.

- **GIVEN** a `tty` tile is rendered at `600px` width in a 2-surface split
- **WHEN** `TtyHeaderTelemetry` renders an agent window with model, effort, context %, tokens, and t/s
- **THEN** `model`, `effort`, `percent`, and `tps` stay visible while `ctxBar` and `tokens` fold until `660px` and `720px` respectively, preventing the model name from collapsing to `✦ g..`.

### UI / Shell & Top Bar: Seamless Chrome Corner Junction (3A)

#### R5: Seamless Row 2 Chrome, Flush Sidebar Alignment, and 2 px Top Stage Inset
In `twoRowDesktop` mode, `SidebarHead` MUST omit `border-r border-border` and align its right padding to `pr-[6px]` (placing the `+` square's right edge at `sidebarWidth + 6px`, flush with the sidebar column's right edge). Row 2's `<header>` MUST omit `border-b border-border` and maintain an exact `36px` height (`h-[36px]` inner flex/grid) with Row 2 content left-aligned cleanly at `sidebarHeadWidth + 6px` (while Row 1 keeps its `1px` `border-b border-border`). On desktop, `Shell`'s stage top padding SHALL be `STAGE_TOP_PADDING_PX = 2` (`padding: "2px 6px 6px 6px"`), preserving `6px` left, right, bottom, and column-gap seams.

- **GIVEN** desktop two-row chrome with the sidebar open
- **WHEN** the terminal route renders
- **THEN** Row 1 height is `32px` (with bottom border), Row 2 `<header>` height is `36px` (with no `border-b` and no `SidebarHead` `border-r`), the `+` host button aligns horizontally with the sidebar right edge (`sidebarWidth + 6px`), and the desktop Shell stage renders with `2px` top padding and `6px` side/bottom padding.

### Design Decisions

#### Scoped CSS Custom Properties on `.rk-host-squares`
**Decision**: Define `--rk-strip-bg` and `--rk-strip-ring` directly on `.rk-host-squares` (with live inline `chrome` hex) rather than promoting them to `:root`.
**Why**: Keeps the host-square styling self-contained regardless of whether `HostSquares` mounts in Row 1 `.rk-strip`, Row 2 `SidebarHead`, or Settings preview cards.
**Rejected**: Leaving variables on `.rk-strip` (caused IACVT when squares moved to Row 2) or using hardcoded hex colors (would break theme switching).
*Introduced by*: 261215-frbi-two-row-chrome-visual-refinements

#### Tab-Scoped Row 2 / Tile-Scoped Headers on Splits (2A)
**Decision**: Promote agent telemetry + pane actions into Row 2 only when `singleTerminal` is true; on splits (`arity >= 2`) or non-`tty` solo views, keep Row 2 strictly tab-scoped (`[StatusDot] name · branch · folder` + `LayoutChip` on splits) and let each tile header own its surface telemetry.
**Why**: Eliminates all 5 duplicated fields, removes the orphaned `border-r` divider, stops terminal usage from hovering over the Code tile, supports foreign `@N/tty` borrowed tiles without showing the wrong agent in Row 2, and prevents mode-whiplash on `code`-only tabs.
**Rejected**: Keeping telemetry in Row 2 and stripping the local `tty` tile header (Option 2B — still misattributes `4% · 95 t/s` visually over the right-hand Code or foreign tile).
*Introduced by*: 261215-frbi-two-row-chrome-visual-refinements

#### Seamless Chrome Ground on Row 2 (3A)
**Decision**: Drop both `SidebarHead`'s `border-r` and Row 2's `border-b`, align `+` flush with the sidebar right edge (`pr-[6px]`), and reduce desktop stage top padding from `6px` to `2px`.
**Why**: Eliminates the broken `┴` crosshair and the 6 px vertical edge step above the rounded floating cards, fulfilling the Sidebar Material Study's continuous `bg-bg-chrome` surround.
**Rejected**: Keeping Row 2's `border-b` (3B) or adding a short vertical divider (3C) — both retain an extra horizontal rule 6 px above the card top border.
*Introduced by*: 261215-frbi-two-row-chrome-visual-refinements

## Tasks

### Phase 1: Core Implementation

- [x] T001 [P] Implement 1A active host square ring vars, compact 16 px / 6 px geometry, drag pitch, and bleed-safe folding in `app/frontend/src/globals.css`, `app/frontend/src/components/desktop-shell/host-squares.tsx`, `app/frontend/src/lib/shell-strip.ts`, and `app/frontend/src/components/top-bar.tsx` <!-- R1, R2 -->
- [x] T002 [P] Implement 2A promote-on-solo / delegate-on-split Row 2 tab bar, conditional `border-r` guard, split `LayoutChip`, and updated `TTY_TELEMETRY_FOLD_WIDTHS` in `app/frontend/src/components/minimal-terminal.tsx`, `app/frontend/src/components/tty-header-telemetry.tsx`, `app/frontend/src/components/top-bar.tsx`, and `app/frontend/src/app.tsx` <!-- R3, R4 -->
- [x] T003 [P] Implement 3A seamless Row 2 chrome (remove `SidebarHead` `border-r` and `overflow-hidden`, remove Row 2 `border-b`, keep `h-[36px]`, align `pr-[6px]` / `sidebarHeadWidth + 6`) and `STAGE_TOP_PADDING_PX = 2` in `app/frontend/src/lib/stage-geometry.ts`, `app/frontend/src/components/shell/shell.tsx`, and `app/frontend/src/components/top-bar.tsx` <!-- R5 -->

### Phase 2: Verification & Docs

- [x] T004 Update and add Vitest unit tests (`shell-strip.test.ts`, `titlebar-strip.test.tsx`, `minimal-terminal.test.tsx`, `tty-header-telemetry.test.tsx`, `top-bar.test.tsx`, `shell.test.tsx`) and Playwright e2e coverage (`app/frontend/tests/e2e/minimal-ui.spec.ts`, `app/frontend/tests/e2e/full-height-sidebar.spec.ts`) covering 1A, 2A, and 3A <!-- R1, R2, R3, R4, R5 -->
- [x] T005 Index `docs/wiki/two-row-chrome-refinements-studies.html` in `docs/specs/index.md` and run `just test-frontend`, `just test-e2e`, `just build`, and `just demo` visual verification <!-- R1, R2, R3, R4, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `.rk-host-squares` sets `--rk-strip-bg` and `--rk-strip-ring` so active host squares and waiting dots render their box-shadow rings cleanly inside `SidebarHead` without IACVT invalidation.
- [x] A-002 R2: Compact `HostSquares` in `SidebarHead` uses `16×16` squares, `6px` gap, `3px` active ring spread (`1.5px` moat + `1.5px` ring), `22px` drag pitch, and `4px` per-side bleed margin in `computeVisibleHostSquares` with no `overflow-hidden` clipping.
- [x] A-003 R3: Row 2 renders `TerminalHeading` on desktop terminal routes with a visible local `tty`; telemetry (`[CLI · model]`, usage) and `paneActions` render only on solo local `tty` (`singleTerminal`); `border-r` never renders orphaned; `LayoutChip` appears on splits while `Layout` remains in `More controls` at `arity === 1`.
- [x] A-004 R4: `TTY_TELEMETRY_FOLD_WIDTHS` prioritizes readable model + effort + % + t/s at 50%-split widths (~550–640 px) before showing `ctxBar` (660 px) and `tokens` (720 px), while preserving no-capacity `tokensText` fallback and tooltips.
- [x] A-005 R5: In `twoRowDesktop`, `SidebarHead` has no `border-r` and uses `pr-[6px]` (flush with sidebar right edge at `sidebarWidth + 6px`), Row 2 `<header>` has no `border-b` with `36px` total height, and desktop `Shell` stage uses `STAGE_TOP_PADDING_PX = 2` (`2px 6px 6px 6px`).

### Scenario Coverage

- [x] A-006 R1, R2: Unit tests verify `HostSquares` inline `--rk-strip-bg` / compact classes / drag pitch and `computeVisibleHostSquares` bleed reserve + active-square pinning.
- [x] A-007 R3, R4: Unit and Playwright e2e tests verify single-surface vs two-surface Row 2 delegation (no duplicate telemetry, no orphaned divider, `LayoutChip` on split) and `TTY_TELEMETRY_FOLD_WIDTHS` fold ladder.
- [x] A-008 R5: Unit and Playwright e2e tests verify `36px` `<header>` height with no bottom border, no `SidebarHead` right border, `pr-[6px]` alignment, and `2px 6px 6px 6px` desktop stage padding.

### Code Quality

- [x] A-009 Pattern consistency: All changes follow existing Tailwind/CSS custom property conventions, React type narrowing without unnecessary `as` casts, and comments explain only non-obvious invariants.
- [x] A-010 Verification gates: `tsc --noEmit`, `just test-frontend` (337/337, 7325 tests), targeted Playwright e2e specs (49/49 across 8 files), and `just build` pass cleanly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | 1A active host square ring (`1.5px` moat + `1.5px` ring, `16px` compact squares, `6px` gap, `4px` bleed budget, vars on `.rk-host-squares`) | Approved by user from design study. | S:95 R:95 A:95 D:95 |
| 2 | Certain | 2A multi-surface ownership (solo local `tty` promotes telemetry + `paneActions` into Row 2; splits & non-`tty` solo delegate telemetry to tiles and surface `LayoutChip` on splits) | Approved by user from design study. | S:95 R:90 A:95 D:95 |
| 3 | Certain | 3A seamless chrome corner (drop `SidebarHead` `border-r` and Row 2 `border-b`, `h-[36px]`, `pr-[6px]` alignment, `STAGE_TOP_PADDING_PX = 2`) | Approved by user from design study. | S:95 R:95 A:95 D:95 |
| 4 | Confident | `TTY_TELEMETRY_FOLD_WIDTHS` set to `{ model: 360, effort: 480, tps: 540, ctxBar: 660, tokens: 720, cwd: 780, note: 840 }` | Prevents `✦ g..` truncation in ~600 px 50/50 splits while retaining full telemetry on wide tiles and tooltips. | S:80 R:95 A:85 D:80 |

4 assumptions (3 certain, 1 confident, 0 tentative).

## Deletion Candidates

None — this change refines existing chrome and layout styles without making existing code redundant.
