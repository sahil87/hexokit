# Plan: TTY Tile Header — Right-Aligned Short-Form CWD with Folder Icon

**Change**: 261213-2y29-tty-header-right-cwd
**Intake**: `intake.md`

## Requirements

### UI: Right-Aligned TTY Header CWD

#### R1: Basename-First CWD Formatting & Folder Icon
`app/frontend/src/components/tty-header-telemetry.tsx` SHALL export `TtyHeaderCwd({ win, tileWidth }: TtyHeaderTelemetryProps)` and add `cwd: 680` to `TTY_TELEMETRY_FOLD_WIDTHS`. `TtyHeaderCwd` MUST resolve `rawCwd = (activePane?.cwd || win.worktreePath || "").trim()` (where `activePane = win.panes?.find((p) => p.isActive) ?? win.panes?.[0]`), abbreviate home prefixes via `abbreviateHomePath` from `@/lib/format`, and split at the last `/` into a dim head-truncating parent (`dir="rtl"` + `<bdi dir="ltr">`, `data-testid="tty-hdr-cwd-parent"`) and a non-truncating basename (`shrink-0`, `data-testid="tty-hdr-cwd-base"`). It SHALL render a subtle 12px inline folder SVG (`aria-hidden="true"`) ahead of the path, expose the full unabbreviated path in a native `title` attribute, and return `null` when both `rawCwd` is empty and `cwdMissing` is false.

- **GIVEN** a window whose active pane has `cwd: "/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth"`
- **WHEN** `TtyHeaderCwd` renders at width `>= 680` (or unconstrained `tileWidth <= 0`)
- **THEN** it renders `[data-testid="tty-hdr-cwd"]` with a 12px folder SVG, parent `~/code/sahil87/hexokit.worktrees/` (`dir="rtl"`), basename `jade-mammoth`, and `title="/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth"`

- **GIVEN** a window with a single-segment or root path (`"~"` or `"/"`)
- **WHEN** `TtyHeaderCwd` renders
- **THEN** it omits `tty-hdr-cwd-parent` and renders the whole value as `tty-hdr-cwd-base`

- **GIVEN** a window with empty `cwd` and empty `worktreePath` (and `cwdMissing` false)
- **WHEN** `TtyHeaderCwd` renders
- **THEN** it renders nothing (`null`)

#### R2: Unified Deleted-Worktree State
`TtyHeaderTelemetry` SHALL remove the standalone left-side `cwd deleted` pill. When `activePane?.cwdMissing === true`, `TtyHeaderCwd` MUST render the folder icon, parent, and basename in `text-signal-red`, append an inline `deleted` badge (`data-testid="tty-hdr-cwd-deleted"`, `bg-signal-red/15 text-signal-red`), and set `title` to `${rawCwd} (no longer exists)` (or `"Working directory no longer exists"` if `rawCwd` is empty).

- **GIVEN** a window whose active pane has `cwd: "/tmp/gone"` and `cwdMissing: true`
- **WHEN** `TtyHeaderTelemetry` and `TtyHeaderCwd` render
- **THEN** `TtyHeaderTelemetry` renders no `tty-hdr-cwd-deleted` pill
- **AND** `TtyHeaderCwd` renders `tty-hdr-cwd` in `text-signal-red` with `[data-testid="tty-hdr-cwd-deleted"]` reading `deleted` and `title="/tmp/gone (no longer exists)"`

#### R3: Right-Aligned Placement, Drag Safety, and Overflow Containment
In `app/frontend/src/components/surface-layout.tsx`, `<TtyHeaderCwd win={tileStatusWindow} tileWidth={tileWidth} />` MUST mount inside the desktop `35px` `tty` tile header immediately after `<span className="flex-1 min-w-[12px]" />` and before the right-side verb cluster, followed by a `shrink-0` hairline divider (`mx-0.5 h-3.5 w-px shrink-0 bg-border`). `TtyHeaderCwd` MUST be strictly passive (zero `<button>`, zero `data-no-tile-drag`, no click handler) and MUST wrap its content in `inline-flex min-w-0 max-w-[240px] shrink items-center gap-1 overflow-hidden` so right-side `shrink-0` verb buttons can never be crushed or pushed past the tile edge.

- **GIVEN** a desktop `tty` tile with a non-null `tileStatusWindow`
- **WHEN** `SurfaceLayout` renders the header
- **THEN** `tty-hdr-cwd` sits after the `flex-1 min-w-[12px]` drag spacer and before the right-side verb buttons, contains zero `<button>` or `data-no-tile-drag` nodes, and keeps every right-side verb button `>= 24px` wide inside the tile bounding box

#### R4: Width-Based Folding with Deleted-State Exemption
`TtyHeaderCwd` SHALL hide normal `cwd` (`return null`) when `tileWidth > 0 && tileWidth < TTY_TELEMETRY_FOLD_WIDTHS.cwd` (`680px`), while treating `tileWidth <= 0` / omitted as unconstrained (`Infinity`). When `cwdMissing === true`, `TtyHeaderCwd` MUST remain visible regardless of `tileWidth` so deleted-worktree alerts stay visible in 50/50 splits and narrowed tiles.

- **GIVEN** a window with a normal `cwd` (`cwdMissing` false)
- **WHEN** `TtyHeaderCwd` renders at `tileWidth = 680` and `tileWidth = 679`
- **THEN** it renders at `680` and returns `null` at `679`

- **GIVEN** a window with `cwdMissing: true`
- **WHEN** `TtyHeaderCwd` renders at `tileWidth = 515` (50/50 desktop split) or `tileWidth = 360`
- **THEN** `tty-hdr-cwd` and `tty-hdr-cwd-deleted` remain rendered without crushing or clipping right-side verbs

### Non-Goals
- Displaying `git` branch next to `cwd` in the tty tile header (deliberately excluded to keep the right side quiet and avoid duplicating top bar / sidebar).
- Click-to-copy on `TtyHeaderCwd` (deliberately passive to keep the title bar drag-safe).

### Design Decisions

#### Right-Aligned Passive CWD Slot with Unified Deleted State
**Decision**: Mount `TtyHeaderCwd` after the `flex-1 min-w-[12px]` spacer and before right-side verbs (with a `shrink-0` hairline divider), reusing PANE's basename-first `abbreviateHomePath` split + 12px inline folder SVG, folding normal paths below `680px`, and unifying `cwdMissing` into the `cwd` slot while removing the left-side `cwd deleted` pill.
**Why**: Surfaces the pane's working directory inside fullscreen agent TUIs, popouts, and multi-tty splits while keeping the center spring open for drag-to-snap, balancing wide tiles, and avoiding duplicate deleted-cwd indicators.
**Rejected**: Bare basename only (loses parent repo/worktree disambiguation on wide tiles), Nerd Font `\uF413` icon (tile header uses inline SVGs with no Nerd Font dependency), and keeping a separate left-side `cwd deleted` pill (redundant once `cwd` lives on the header).
*Introduced by*: 261213-2y29-tty-header-right-cwd

## Tasks

### Phase 1: Core Component & Integration

- [x] T001 Export `TtyHeaderCwd` and `TTY_TELEMETRY_FOLD_WIDTHS.cwd` (680) in `app/frontend/src/components/tty-header-telemetry.tsx`, remove the left-side `cwdDeleted` pill from `TtyHeaderTelemetry`, and mount `TtyHeaderCwd` after the `flex-1 min-w-[12px]` spacer in `app/frontend/src/components/surface-layout.tsx` <!-- R1, R2, R3, R4 -->

### Phase 2: Unit Tests

- [x] T002 [P] Update `app/frontend/src/components/tty-header-telemetry.test.tsx` to cover `TtyHeaderCwd` (basename-first split, `abbreviateHomePath`, folder SVG, single-segment/empty paths, passive drag-safe contract, `680px` fold boundary + unconstrained fallback, and unified `cwdMissing` red styling + fold exemption) and assert `TtyHeaderTelemetry` no longer renders `tty-hdr-cwd-deleted` <!-- R1, R2, R3, R4 -->
- [x] T003 [P] Update `app/frontend/src/components/surface-layout.test.tsx` to verify `tty-hdr-cwd` renders right-aligned after the `flex-1` spacer on tty tiles with `statusWindow` and omits when `statusWindow` is null <!-- R1, R3 -->

### Phase 3: Playwright E2E, Demo & Verification

- [x] T004 Update `app/frontend/tests/e2e/tty-header-telemetry.spec.ts` (and its Constitution § Test Intent Comments) to cover right-aligned `cwd`, `< 680px` folding, and unified deleted `cwd` without clipping split verbs; add `app/frontend/tests/demo/tty-header-right-cwd.demo.ts`; run `tsc --noEmit`, `just test-frontend`, `just test-e2e "tty-header-telemetry"`, and `just build` <!-- R1, R2, R3, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `TtyHeaderCwd` formats `activePane.cwd || win.worktreePath` via `abbreviateHomePath` into basename-first `dir="rtl"` parent + `shrink-0` basename with a 12px inline folder SVG, full-path `title`, single-segment handling, and `null` on empty path
- [x] A-002 R2: `TtyHeaderTelemetry` no longer renders `tty-hdr-cwd-deleted`, and `TtyHeaderCwd` renders `cwdMissing` in `text-signal-red` with `[data-testid="tty-hdr-cwd-deleted"]` (`deleted`) and `(no longer exists)` tooltip
- [x] A-003 R3: `SurfaceLayout` mounts `TtyHeaderCwd` after the `flex-1 min-w-[12px]` spacer with a trailing `shrink-0` hairline divider before right-side verbs; `TtyHeaderCwd` renders zero `<button>` or `data-no-tile-drag` nodes and uses `min-w-0 max-w-[240px] shrink overflow-hidden`
- [x] A-004 R4: Normal `cwd` renders at `>= 680px` and `tileWidth <= 0`, hides at `< 680px`, and `cwdMissing` remains visible below `680px` without clipping right-side verbs

### Behavioral Correctness

- [x] A-005 R2: Deleted worktree state appears in exactly one location (the right-aligned `cwd` slot) and never duplicates as a left-side pill
- [x] A-006 R1: `abbreviateHomePath` from `@/lib/format` is reused without duplicating home-prefix abbreviation logic

### Scenario Coverage

- [x] A-007 R1, R2, R4: Unit tests in `tty-header-telemetry.test.tsx` and `surface-layout.test.tsx` exercise all `TtyHeaderCwd` paths, fold boundaries (`679`/`680`/`0`), deleted fold exemption, and DOM ordering after `flex-1`
- [x] A-008 R1, R2, R3, R4: Playwright e2e tests in `tty-header-telemetry.spec.ts` verify wide desktop right-aligned `cwd`, narrow-width fold, deleted `cwd` in `h(tty,web)` split with all 8 verb buttons `>= 24px` inside tile bounds, and mobile non-regression

### Edge Cases & Error Handling

- [x] A-009 R1, R2: `cwdMissing: true` with an empty path still renders the red folder icon + `deleted` badge with `"Working directory no longer exists"` tooltip without throwing
- [x] A-010 R3: Long directory names truncate cleanly via `max-w-[240px]` and `min-w-0 overflow-hidden` without pushing right-side verbs off the tile

### Code Quality

- [x] A-011 Pattern consistency: New code follows surrounding TypeScript/React/Tailwind conventions, avoids `as` casts, and uses non-narrating comments
- [x] A-012 Verification gates pass: `tsc --noEmit`, `just test-frontend`, `just test-e2e "tty-header-telemetry"`, and `just build` succeed cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Place the trailing `shrink-0` hairline divider inside `TtyHeaderCwd`'s returned fragment so it disappears automatically whenever `TtyHeaderCwd` returns `null` (folded or empty) | Prevents an orphaned vertical divider beside right-side verbs when `cwd` is absent or folded below `680px` | S:85 R:95 A:95 D:95 |
| 2 | Confident | Cap `TtyHeaderCwd` at `max-w-[240px]` (`min-w-0 shrink overflow-hidden`) so long nested paths head-truncate their parent without starving the middle drag spring | Matches the approved preview and keeps the middle drag-to-snap air generous on wide tiles | S:80 R:95 A:90 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
