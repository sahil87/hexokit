# Plan: TTY Context Bar & Header Telemetry Symmetry

**Change**: 261217-o4yw-tty-context-bar-header-symmetry
**Intake**: `intake.md`

## Requirements

### HexoKit UI: TTY Header Context Usage & Telemetry Symmetry

#### R1: Shared `<TtyUsagePopover>` Inline Context Bar, Token Ratio, and Speed
`<TtyUsagePopover>` (`app/frontend/src/components/minimal-terminal.tsx`) SHALL render the full inline context occupancy readout `[bar] <pct> · <tokens> · <tps>` (e.g. `[===-----] 25% · 253k/1M · 29t/s`) on both Unified Row 2 (`TerminalHeading`) and Split TTY tile headers (`SurfaceLayout`), while preserving the click-to-open `Agent details` popover (`AgentDetailsContent`).

- The progress bar (`data-testid="tty-hdr-ctx-bar"`) SHALL be a `28×5px` pill (`rounded-[3px] border border-border bg-bg-inset`) whose inner fill bar width is clamped to `[0, 100]%` and colored by the existing `CONTEXT_WARN_PERCENT` (70) / `CONTEXT_HIGH_PERCENT` (85) tier thresholds (`bg-text-secondary` < 70%, `bg-signal-yellow` ≥ 70%, `bg-signal-red` ≥ 85%).
- The percentage text SHALL use `text-signal-red` at ≥ 85%, `text-signal-yellow` at ≥ 70%, and neutral `text-text-secondary` below 70%.
- The token ratio (`data-testid="tty-hdr-ctx-tokens"`) SHALL display `usage.tokensText` (`253k/1M` when capacity is known; `45k tok` when capacity is absent).
- The generation speed (`data-testid="tty-hdr-ctx-tps"`) SHALL display compact `usage.tpsText` (`29t/s`, without an internal space).
- The trigger element SHALL carry `data-testid="tty-hdr-ctx"` on both solo Row 2 and split TTY tile headers so both mounts expose consistent test semantics, and clicking it SHALL continue to open the `Agent details` dialog.

- **GIVEN** an agent window with `usedTokens: 253_000`, `capacityTokens: 1_000_000`, `percent: 25`, `tps: 29`
- **WHEN** `<TtyUsagePopover>` renders at an unconstrained width (solo Row 2 or wide split tile)
- **THEN** it displays the 25%-filled neutral pill bar (`tty-hdr-ctx-bar`), `25%`, `253k/1M` (`tty-hdr-ctx-tokens`), and `29t/s` (`tty-hdr-ctx-tps`) separated by `·`
- **AND** clicking the trigger opens the `Agent details` dialog with exact token counts, model, effort, and speed

- **GIVEN** an agent window with `usedTokens: 180_000`, `capacityTokens: 200_000` (90%, no `tps`)
- **WHEN** `<TtyUsagePopover>` renders
- **THEN** both the progress bar fill and `90%` use red severity classes (`bg-signal-red`, `text-signal-red`)
- **AND** `180k/200k` renders without a dangling separator or `t/s` segment

- **GIVEN** an agent window with `usedTokens: 45_000` and no `capacityTokens` (`percent` undefined)
- **WHEN** `<TtyUsagePopover>` renders at any width (including narrow split widths)
- **THEN** the progress bar is omitted and `45k tok` renders as the primary readout so the trigger never renders blank

#### R2: Unified Width-Based Progressive Fold Ladder Across Both Bars
`TTY_TELEMETRY_FOLD_WIDTHS` (`app/frontend/src/components/tty-header-telemetry.tsx`) SHALL declare `ctxBar: 640` and `tokens: 720` alongside `model: 360`, `effort: 480`, `tps: 540`, and `note: 840`. `<TtyUsagePopover>` SHALL apply these fold thresholds uniformly whenever a positive `tileWidth` is supplied (independent of `compact`):

- `width >= 720` (or `tileWidth` omitted / `<= 0`): `[bar] <pct> · <tokens> · <tps>`
- `640 <= width < 720`: `[bar] <pct> · <tps>` (unless `percentText` is absent, in which case `<tokens>` stays visible)
- `540 <= width < 640`: `<pct> · <tps>`
- `width < 540`: `<pct>` (or `<tokens>` if `percentText` is absent)

`TerminalHeading` SHALL measure its own container width via `ResizeObserver` (defaulting to unconstrained when `0`/jsdom) and pass the equivalent full-bar width (`headingWidth + (hasRightActions ? 148 : 0)`) as `tileWidth` to `<TtyUsagePopover>` so solo Row 2 and split TTY tile headers fold on the exact same width scale without horizontal overflow at narrow desktop viewports (`640px`–`1024px`).

- **GIVEN** `<TtyUsagePopover>` with full usage data (`43%`, `86k/200k`, `68t/s`)
- **WHEN** rendered at `tileWidth` = `800`, `680`, `580`, and `480`
- **THEN** `800` shows `[bar]`, `43%`, `86k/200k`, `68t/s`; `680` hides `86k/200k` and keeps `[bar]`, `43%`, `68t/s`; `580` hides `[bar]` and keeps `43%`, `68t/s`; `480` hides `68t/s` and keeps `43%`

- **GIVEN** a desktop solo TTY route narrowed from `1440px` down to `640px`
- **WHEN** Row 2 resizes
- **THEN** `TerminalHeading` folds usage segments progressively, keeping header height `36px` and `scrollWidth - clientWidth <= 1`

#### R3: Solo Row 2 Model & Reasoning Effort Symmetry Without Split Duplication
`TerminalHeading` (`app/frontend/src/components/minimal-terminal.tsx`) SHALL display reasoning effort in the Row 2 model chip (`${name} · ${model.displayText}`, e.g., `Pi · gemini-2.5-pro · medium`) with a `max-w-[34ch]` cap when `showTelemetry` is true, matching the `model · effort` pair shown by `TtyHeaderTelemetry` on split TTY tile headers.

Promote-on-solo / delegate-on-split SHALL remain intact: when `showTelemetry` is `false` (multi-surface splits), `TerminalHeading` omits both the model chip and `<TtyUsagePopover>`, while each split TTY tile header renders `TtyHeaderTelemetry` (passive left side: state, `✦ model · effort`, panes, note) and `<TtyUsagePopover compact>` (right side: `[bar] pct · tokens · t/s`) with zero duplication across rows.

- **GIVEN** an active Pi agent window running `google-vertex/gemini-2.5-pro` at `effort: "medium"` in a solo TTY layout
- **WHEN** Row 2 renders `TerminalHeading`
- **THEN** the model chip displays `Pi · gemini-2.5-pro · medium` and opens `Agent details` on click

- **GIVEN** the same agent window in a 2-surface split layout (`h(tty,web)`)
- **WHEN** Row 2 and the split TTY tile header render
- **THEN** Row 2 hides the model chip and `<TtyUsagePopover>` (`showTelemetry={false}`), and the split TTY tile header renders `✦ gemini-2.5-pro · medium` on the left and `<TtyUsagePopover compact>` on the right

### Non-Goals
- Sidebar `PANE` panel and row-hover flyout `ctx` registers remain text-only (no progress bar added there).
- Left-side `TtyHeaderTelemetry` on split TTY headers remains passive and drag-safe (no interactive buttons added on the left; `<TtyUsagePopover>` on the right already opens `Agent details`).

### Design Decisions

#### Shared `<TtyUsagePopover>` with Unified Width-Fold Scale
**Decision**: Render `[bar] <pct> · <tokens> · <tps>` inside the shared `<TtyUsagePopover>` component using one `TTY_TELEMETRY_FOLD_WIDTHS` ladder (`tokens: 720`, `ctxBar: 640`, `tps: 540`) across both solo Row 2 (via `ResizeObserver` on `TerminalHeading` + right-actions offset) and split TTY tile headers (via `tileWidth` from `SurfaceLayout`), and include `model.displayText` (model + effort) in Row 2's `[CLI · model · effort]` chip.
**Why**: Both surfaces already mount `<TtyUsagePopover>`; restoring the pill bar and token ratio inside the shared component keeps solo Row 2 and split TTY headers visually identical, prevents narrow-viewport overflow on both bars, and keeps the `Agent details` click popover intact. Adding the right-actions width offset (`148px`) in `TerminalHeading` aligns solo Row 2's container width with a split tile's total width so thresholds behave identically across both layouts.
**Rejected**: Moving context usage back into passive `TtyHeaderTelemetry` (would re-break solo/split right-side symmetry and lose click-to-open details on split tiles), or keeping Row 2 unconstrained (would risk overflowing narrow desktop viewports once the bar and token ratio are inline).
*Introduced by*: 261217-o4yw-tty-context-bar-header-symmetry

## Tasks

### Phase 1: Core Implementation

- [x] T001 Restore `ctxBar: 640` and `tokens: 720` thresholds in `TTY_TELEMETRY_FOLD_WIDTHS` in `app/frontend/src/components/tty-header-telemetry.tsx`. <!-- R2 -->
- [x] T002 Upgrade `<TtyUsagePopover>` and `<TerminalHeading>` in `app/frontend/src/components/minimal-terminal.tsx` to render `[bar] <pct> · <tokens> · <tps>` with clamped fill bar, tier colors, unified width-based fold ladder, `ResizeObserver` width measurement in `TerminalHeading`, and `[CLI · model · effort]` chip symmetry (`max-w-[34ch]`). <!-- R1, R2, R3 -->

### Phase 2: Tests & Verification

- [x] T003 Update unit tests in `app/frontend/src/components/minimal-terminal.test.tsx` and `app/frontend/src/components/surface-layout.test.tsx` to verify the pill progress bar, token ratio, compact `t/s`, warn/high tier colors, progressive fold ladder across widths, capacity-unknown fallback, and Row 2 `effort` chip symmetry. <!-- R1, R2, R3 -->
- [x] T004 Update Playwright e2e spec `app/frontend/tests/e2e/tty-header-telemetry.spec.ts` (including updated Proves/Steps intent comments) for the restored inline bar/tokens/effort and narrow-width folding, and add `app/frontend/tests/demo/tty-context-bar-header-symmetry.demo.ts` for Before/After `just demo` PR evidence. <!-- R1, R2, R3 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `<TtyUsagePopover>` renders the `28×5px` pill progress bar (`tty-hdr-ctx-bar`), percent, token ratio (`tty-hdr-ctx-tokens`), and compact speed (`tty-hdr-ctx-tps`) on both Unified Row 2 and Split TTY tile headers, and opens `Agent details` on click.
- [x] A-002 R2: `TTY_TELEMETRY_FOLD_WIDTHS` defines `ctxBar: 640` and `tokens: 720`, and `<TtyUsagePopover>` folds `tokens` (< 720px), `ctxBar` (< 640px), and `tps` (< 540px) symmetrically on both solo Row 2 (via `ResizeObserver` + right-actions offset) and split TTY tile headers (via `tileWidth`).
- [x] A-003 R3: `TerminalHeading` renders `[CLI · model · effort]` via `model.displayText` (`max-w-[34ch]`) when `showTelemetry` is true, and suppresses both model chip and usage pill when `showTelemetry` is false in split view.

### Behavioral Correctness

- [x] A-004 R1: Progress bar fill clamps to `0–100%` and applies `bg-text-secondary`/`text-text-secondary` (< 70%), `bg-signal-yellow`/`text-signal-yellow` (≥ 70%), and `bg-signal-red`/`text-signal-red` (≥ 85%).
- [x] A-005 R1: When `capacityTokens` / `percent` is absent, `<TtyUsagePopover>` omits the progress bar and keeps `tokensText` visible at every width so the trigger never renders blank.

### Scenario Coverage

- [x] A-006 R1, R2, R3: Unit tests in `minimal-terminal.test.tsx` and `surface-layout.test.tsx` and Playwright e2e tests in `tty-header-telemetry.spec.ts` pass via `just test-frontend` and `just pw test tty-header-telemetry`.

### Edge Cases & Error Handling

- [x] A-007 R2: Narrow desktop viewports (`1024px`, `800px`, `680px`, `640px`) on solo Row 2 fold gracefully with header height `36px` and `scrollWidth - clientWidth <= 1`, and split TTY tile header verbs remain uncrushed (`>= 24px`) within tile bounds.

### Code Quality

- [x] A-008 Pattern consistency: Changes reuse `getContextParts`, `getModelParts`, `CONTEXT_WARN_PERCENT`, `CONTEXT_HIGH_PERCENT`, and `TTY_TELEMETRY_FOLD_WIDTHS` without duplicating calculation logic.
- [x] A-009 Type safety & tests: `tsc --noEmit`, `just test-frontend`, and targeted Playwright e2e tests pass cleanly; updated e2e tests carry accurate Proves/Steps intent comments.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `148px` right-actions width offset when `TerminalHeading` passes its `ResizeObserver` width into `<TtyUsagePopover>` | `TerminalHeading` excludes sibling `paneActions` (`PaneSegment` + `CopyLink` + `PopOut` + `▾` ≈ 148px), whereas split `tileWidth` includes tile verbs; adding the offset keeps `TTY_TELEMETRY_FOLD_WIDTHS` thresholds identical across solo Row 2 and split TTY tiles | S:85 R:95 A:95 D:85 |
| 2 | Certain | Emit `data-testid="tty-hdr-ctx"` (plus `tty-hdr-ctx-bar`, `tty-hdr-ctx-tokens`, `tty-hdr-ctx-tps`) on both solo Row 2 and split TTY `<TtyUsagePopover>` mounts | Only one `<TtyUsagePopover>` renders on solo Row 2 (`TerminalHeading`) and none renders in Row 2 when split (`showTelemetry={false}`), so test IDs never collide and both bars share identical test contracts | S:90 R:95 A:95 D:90 |

2 assumptions (2 certain, 0 confident, 0 tentative).
