# Intake: TTY Context Bar & Header Telemetry Symmetry

**Change**: 261217-o4yw-tty-context-bar-header-symmetry
**Created**: 2026-12-17

## Origin

Initiated from a `/fab-discuss` conversation where the user shared a screenshot of the pre-#1416 context readout (`5 · medium | [===-----] 25% · 253k/1M · 29t/s`) and asked whether context size and token info are shown on both the tab title (single TTY surface — Unified Row 2) and the TTY surface title (multiple surfaces — split TTY tile header).

> Note: This way of showing context size is definitely better [screenshot: `5 · medium | [bar] 25% · 253k/1M · 29t/s`]
> Today do we show context size, token info etc on both the tab title (when we have a single title row representing the tab - when only one tty surface runs) and the tty surface title (when we have two title rows, occurs when we have multiple surfaces)
> Awesome - lets also bring back symmetry.
> yes, proceed

## Why

1. **Lost at-a-glance context capacity and progress**: When #1416 (`a060ff5d3`) unified solo Row 2 (`TerminalHeading`) and split TTY tile headers (`SurfaceLayout`) onto `<TtyUsagePopover>`, it replaced the pre-#1416 inline readout (`[bar] 25% · 253k/1M · 29t/s`) with a stripped-down `25% · 29 t/s` pill, dropping the `28×5px` progress bar and hiding the `253k/1M` token ratio inside the click-to-open `Agent details` popover. Seeing the visual fill bar and absolute token ratio (`253k/1M`) inline is immediately more informative than a bare percentage — especially when models span 200k vs. 1M context windows.
2. **Asymmetry between solo Row 2 and split TTY tile headers**:
   - Solo Row 2's `[CLI · model]` chip in `TerminalHeading` omits reasoning `effort` (`medium`, `high`, etc.), whereas split TTY tile headers (`TtyHeaderTelemetry`) display `✦ model · effort`.
   - Solo Row 2 passes no measured width to `<TtyUsagePopover>`, whereas split TTY tile headers pass `tileWidth` and fold segments responsively.
3. **Single shared component makes full symmetry clean**: Because both Unified Row 2 (`TerminalHeading`) and split TTY tile headers (`SurfaceLayout`) already mount `<TtyUsagePopover>`, upgrading `<TtyUsagePopover>` with the `[bar] pct · tokens · t/s` readout and width-aware folding upgrades both surfaces identically, while adding `effort` to `TerminalHeading`'s model chip restores left-side model/effort parity without duplicating telemetry across the two rows when split.

## What Changes

### 1. Shared `<TtyUsagePopover>` (`app/frontend/src/components/minimal-terminal.tsx` & `app/frontend/src/components/tty-header-telemetry.tsx`)

Restore the pre-#1416 inline context occupancy readout inside `<TtyUsagePopover>` so BOTH Unified Row 2 (solo TTY) and Split TTY tile headers render the identical visual anatomy:

```
[===-----] 25% · 253k/1M · 29t/s
```

- **Mini progress bar** (`data-testid="tty-hdr-ctx-bar"`): `28×5px` pill (`inline-flex h-[5px] w-[28px] shrink-0 overflow-hidden rounded-[3px] border border-border bg-bg-inset`) with inner fill bar (`h-full rounded-[2px]`) sized to `Math.max(0, Math.min(100, usage.percent))%`. Fill color uses the existing `CONTEXT_WARN_PERCENT` (70) / `CONTEXT_HIGH_PERCENT` (85) tier ladder: `bg-text-secondary` (< 70%), `bg-signal-yellow` (≥ 70%), `bg-signal-red` (≥ 85%).
- **Percent text**: `usage.percentText` (`25%`) using the tier color (`text-signal-red` at ≥ 85%, `text-signal-yellow` at ≥ 70%, neutral `text-text-secondary` below 70% — or existing `usage.percentColor` on warn/high; keeping neutral below 70% matches the screenshot and pre-#1416 `TtyHeaderTelemetry`).
- **Token ratio** (`data-testid="tty-hdr-ctx-tokens"`): `usage.tokensText` (`253k/1M`, or `86k tok` when capacity is unknown) rendered inline beside percent with a `·` separator.
- **Speed** (`data-testid="tty-hdr-ctx-tps"`): `usage.tpsText` (`29t/s` — compact form without extra space, matching the screenshot and `ctx` register).
- **Click-to-open `Agent details` popover**: Clicking the usage trigger continues to open `AgentDetailsContent` (Model, Reasoning effort, Context used, Tokens, Speed) on both Unified Row 2 and Split TTY tile headers.
- **Responsive fold ladder** (`TTY_TELEMETRY_FOLD_WIDTHS` in `app/frontend/src/components/tty-header-telemetry.tsx`):
  Restore `ctxBar` and `tokens` thresholds alongside existing `model`, `effort`, `tps`, `note`:
  ```ts
  export const TTY_TELEMETRY_FOLD_WIDTHS = {
    model: 360,
    effort: 480,
    tps: 540,
    ctxBar: 640,
    tokens: 720,
    note: 840,
  } as const;
  ```
  - When `width >= tokens` (720 px, or unconstrained): `[bar] 25% · 253k/1M · 29t/s`
  - When `ctxBar <= width < tokens` (640–719 px): `[bar] 25% · 29t/s` *(exception: when capacity/`percentText` is unknown, keep `tokensText` at every width so the trigger never renders blank)*
  - When `tps <= width < ctxBar` (540–639 px): `25% · 29t/s`
  - When `width < tps` (< 540 px): `25%` (or `tokensText` fallback if `percentText` absent)
  - Remove the `compact`-only guard on folding so BOTH solo Row 2 (when given measured container width) and split TTY tiles use the exact same fold ladder (`tileWidth` prop). Keep `compact` purely for split-tile visual chrome (`data-no-tile-drag`, `text-[11px]`, compact padding/divider).

### 2. Solo Row 2 (`TerminalHeading` in `app/frontend/src/components/minimal-terminal.tsx`)

- **Model + effort symmetry**: Include `model.effortText` in the Row 2 model chip (`model ? `${name} · ${model.displayText}` : name`, e.g., `Pi · gemini-4-neon · medium` instead of `Pi · gemini-4-neon`). Widen the chip's max-width cap from `max-w-[26ch]` to `max-w-[34ch]` so typical `CLI · model · effort` strings render untruncated while still bounding unusually long model names.
- **Responsive width measurement on Row 2**: Measure `TerminalHeading`'s root container width with a `ResizeObserver` (defaulting to unconstrained when `0` / jsdom) and pass it as `tileWidth` into `<TtyUsagePopover>` so solo Row 2 folds `[bar]`, `tokens`, and `t/s` with the exact same thresholds as split TTY tile headers when the desktop viewport narrows.
- **Promote-on-solo / delegate-on-split preserved**: When `showTelemetry={false}` (split layouts with `arity >= 2`), Row 2 continues to omit both the model chip and `<TtyUsagePopover>`, delegating all agent telemetry to each TTY tile header so nothing is duplicated across the two title rows.

### 3. Split TTY Tile Header (`SurfaceLayout` & `TtyHeaderTelemetry`)

- `SurfaceLayout` (`app/frontend/src/components/surface-layout.tsx`) already mounts `<TtyHeaderTelemetry win={tileStatusWindow} tileWidth={tileWidth} />` on the left (`state`, `✦ model · effort`, `panes`, `note`) and `<TtyUsagePopover win={tileStatusWindow} tileWidth={tileWidth} compact hasRightActions={...} />` on the right.
- No duplication: `TtyHeaderTelemetry` remains passive and drag-safe on the left (no context usage there); `<TtyUsagePopover>` owns `[bar] 25% · 253k/1M · 29t/s` on the right.

### 4. Tests & PR Evidence

- Update unit tests in `app/frontend/src/components/minimal-terminal.test.tsx`, `app/frontend/src/components/surface-layout.test.tsx`, and `app/frontend/src/components/tty-header-telemetry.test.tsx` to cover:
  - `[bar]`, `%`, `tokens`, and `t/s` rendering in both solo Row 2 and split TTY tile headers
  - Progressive fold ladder across widths (`800` → `680` → `580` → `480` px) and capacity-unknown fallback
  - Progress bar fill percentage clamping (`0–100%`) and warn/high color tiers (`≥ 70%` yellow, `≥ 85%` red)
  - Row 2 `[CLI · model · effort]` chip symmetry
- Add/update Playwright e2e & demo coverage (`just demo`) showing Before/After desktop screenshots/video of solo Row 2 and split TTY tile header symmetry per Constitution § PR Evidence.

## Affected Memory

- `hexokit/ui/top-bar`: (modify) Update `TerminalHeading` and `TtyUsagePopover` descriptions — Row 2 model chip includes reasoning effort (`[CLI · model · effort]`), and `<TtyUsagePopover>` renders `[bar] pct · tokens · t/s` with width-based folding on both solo Row 2 and split TTY headers.
- `hexokit/ui/lenses-and-layout`: (modify) Update split TTY tile header description of `<TtyUsagePopover>` and `TTY_TELEMETRY_FOLD_WIDTHS` (`ctxBar: 640`, `tokens: 720`, `tps: 540`) plus the Design Decision entry for TTY header telemetry symmetry.
- `hexokit/ui/status-signals`: (modify) Refresh the `Tty tile header` paragraph (remove stale `TtyHeaderCwd` mention if outdated and document `<TtyUsagePopover>` as the shared consumer of `getContextParts` / `CONTEXT_WARN_PERCENT` / `CONTEXT_HIGH_PERCENT`).

## Impact

- `app/frontend/src/components/minimal-terminal.tsx` (`TtyUsagePopover`, `TerminalHeading`)
- `app/frontend/src/components/tty-header-telemetry.tsx` (`TTY_TELEMETRY_FOLD_WIDTHS`)
- `app/frontend/src/components/minimal-terminal.test.tsx`
- `app/frontend/src/components/surface-layout.test.tsx`
- `app/frontend/src/components/tty-header-telemetry.test.tsx`
- `app/frontend/tests/e2e/` and `app/frontend/tests/demo/` (Playwright verification & PR evidence)
- No backend, CLI, API, or desktop-shell (`app/desktop/src/`) changes.

## Open Questions

None — all design choices were confirmed in `/fab-discuss` and align with existing pre-#1416 conventions.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Upgrade shared `<TtyUsagePopover>` to render `[bar] pct · tokens · t/s` for both solo Row 2 and split TTY tile headers | User explicitly pointed to the pre-#1416 screenshot (`[bar] 25% · 253k/1M · 29t/s`) and asked to bring back symmetry across both title bars; both surfaces already share `<TtyUsagePopover>` | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep promote-on-solo / delegate-on-split (never duplicate context usage across both rows in split view) | Established architecture (`261215-frbi` / `#1409`) and confirmed in discussion — solo shows telemetry in Row 2, split delegates telemetry to each TTY tile header | S:90 R:95 A:95 D:95 |
| 3 | Confident | Include reasoning `effort` in solo Row 2's `[CLI · model · effort]` chip (keeping the CLI name) | Matches `getModelParts().displayText` and mirrors split TTY `TtyHeaderTelemetry`'s `model · effort`; user approved proposed symmetry ("yes, proceed") | S:80 R:95 A:90 D:80 |
| 4 | Confident | Measure solo Row 2 width with `ResizeObserver` and apply the same `TTY_TELEMETRY_FOLD_WIDTHS` fold ladder (`tokens: 720`, `ctxBar: 640`, `tps: 540`) on both solo Row 2 and split TTY headers | Prevents narrow desktop windows from colliding Row 2 usage with branch/cwd while keeping wide solo Row 2 displaying all four segments identically to wide split tiles | S:80 R:95 A:90 D:85 |
| 5 | Confident | Keep sidebar `PANE` panel and row hover flyout `ctx` registers text-only (out of scope) | Discussion scoped this strictly to the two TTY header bars (`TerminalHeading` and `SurfaceLayout` tile header) | S:85 R:95 A:90 D:90 |
| 6 | Confident | Use compact `29t/s` (no space) and neutral `text-text-secondary` for `< 70%` percent text inside `<TtyUsagePopover>` | Directly matches the user's reference screenshot (`25% · 253k/1M · 29t/s`), pre-#1416 `TtyHeaderTelemetry`, and `getContextParts().tpsText` | S:85 R:95 A:90 D:85 |

6 assumptions (2 certain, 4 confident, 0 tentative, 0 unresolved).
