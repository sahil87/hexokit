# Intake: TTY Tile Header — Right-Aligned Short-Form CWD with Folder Icon

**Change**: 261213-2y29-tty-header-right-cwd
**Created**: 2026-12-13

## Origin

Initiated from a follow-up `/fab-discuss` design session immediately after PR #1360 (`261212-c4vg-tty-header-pane-telemetry`) merged, explored via an interactive HTML preview (`/tmp/tty-header-cwd-study.html` presented with `xk present`), and handed off via `/fab-proceed`.

> User prompts:
> 1. "Done. Merged. Can you reset to the latest origin/main? I'm thinking instead of just the pane telemetry and run details as left-aligned , why not also show the cwd as right-aligned? The short form, like we show in the pane. Any thoughts?"
> 2. "yes" (requested visual preview)
> 3. "it looks good. Even the folder icon."
> 4. "priceedproceed"

### Decisions Locked in Discussion

1. **Right-aligned `cwd` slot**: Render the active pane's working directory right-aligned in the desktop `35px` `tty` tile header — immediately after the `flex-1 min-w-[12px]` drag-to-snap spacer and separated from the right-side verb cluster by a `shrink-0` hairline divider (`mx-0.5 h-3.5 w-px shrink-0 bg-border`).
2. **PANE basename-first short form + 12px folder SVG**: Format `activePane.cwd || win.worktreePath` via `abbreviateHomePath` and split at the last `/` into a dim head-truncating parent (`dir="rtl"` + `<bdi dir="ltr">`) and a non-truncating basename (`shrink-0`), capped at `max-w-[240px]`, preceded by a subtle 12px inline folder SVG (`aria-hidden="true"`). Expose the full unabbreviated path (plus `(no longer exists)` when deleted) via a native `title` tooltip.
3. **Unify deleted-worktree alert into the CWD slot**: Remove the separate left-side `cwd deleted` pill from `TtyHeaderTelemetry`. When `activePane.cwdMissing === true`, recolor the right-aligned `cwd` slot (icon, parent, basename) in `text-signal-red` and append an inline `deleted` tag (`data-testid="tty-hdr-cwd-deleted"`, `bg-signal-red/15 text-signal-red`).
4. **Width-based fold with deleted-state exemption**: Fold normal `cwd` away below `680px` (`TTY_TELEMETRY_FOLD_WIDTHS.cwd = 680`) so 50/50 desktop split tiles (~515px on 1280px) keep room for `state | mdl | ctx` and all 8 right-side verbs. Exempt `cwdMissing === true` from the `< 680px` fold so a deleted-worktree alert remains visible at narrower widths.
5. **Passive, drag-safe, overflow-safe**: Render strictly as passive `<span>` elements (zero `<button>`, zero `data-no-tile-drag`, no click-to-copy) inside a `min-w-0 max-w-[240px] shrink overflow-hidden` container so header drag-to-snap works seamlessly and right-side `shrink-0` verb buttons can never be crushed or clipped.

## Why

1. **Working directory visibility inside fullscreen agent TUIs and popouts**: Inside Claude, Pi, or Codex TUIs, the shell prompt is scrolled off-screen; in popout windows, Zen mode, or borrowed foreign `@N/tty` tiles, the sidebar PANE panel is absent or shows a different tab. Surfacing the tile's own `cwd` right in its header lets users tell which worktree or repository a pane is in at a glance.
2. **Coherent layout and symmetry with `code` tiles**: On wide desktop tiles (~900–1200px), ~300–400px of blank header rail remains between the left-aligned telemetry strip and the right-side verb buttons. Anchoring a quiet, basename-first `cwd` on the right balances the bar while keeping the middle `flex-1` spring open for drag-to-snap, and mirrors the `code` tile's folder chip when `tty` and `code` sit side by side.
3. **Unifying the deleted-worktree signal**: PR #1360 placed a standalone red `cwd deleted` pill on the left telemetry strip because `cwd` was not shown in the header. Moving `cwd` to the right slot lets the path itself carry the red `(deleted)` treatment — matching the PANE panel's `cwd` row and removing redundant left-side chrome.

## What Changes

### 1. Export `TtyHeaderCwd` and `TTY_TELEMETRY_FOLD_WIDTHS.cwd` (`app/frontend/src/components/tty-header-telemetry.tsx`)

- Add `cwd: 680` to `TTY_TELEMETRY_FOLD_WIDTHS`.
- Remove the left-side `cwdDeleted` pill (`tty-hdr-cwd-deleted`) from `TtyHeaderTelemetry` so deleted-worktree status lives exclusively in `TtyHeaderCwd`.
- Export `TtyHeaderCwd({ win, tileWidth }: TtyHeaderTelemetryProps)`:
  - Resolves `activePane = win.panes?.find((p) => p.isActive) ?? win.panes?.[0]`, `rawCwd = (activePane?.cwd || win.worktreePath || "").trim()`, and `cwdMissing = activePane?.cwdMissing === true`.
  - Returns `null` when `!rawCwd && !cwdMissing`, or when `!cwdMissing && width < TTY_TELEMETRY_FOLD_WIDTHS.cwd` (where `width = tileWidth !== undefined && tileWidth > 0 ? tileWidth : Number.POSITIVE_INFINITY`).
  - Splits `abbreviateHomePath(rawCwd)` at `lastIndexOf("/")`: when `splitAt > 0`, `cwdParent = abbrev.slice(0, splitAt + 1)` and `cwdBase = abbrev.slice(splitAt + 1)`; otherwise `cwdParent = ""` and `cwdBase = abbrev`.
  - Renders:
    - `<span data-testid="tty-hdr-cwd" title={...} className="inline-flex min-w-0 max-w-[240px] shrink items-center gap-1 overflow-hidden text-[10.5px]">`:
      - Subtle 12px inline folder SVG (`aria-hidden="true"`, `h-3 w-3 shrink-0`, `text-signal-red` when `cwdMissing`, else `text-text-secondary/60`).
      - When `cwdParent`: `<span data-testid="tty-hdr-cwd-parent" dir="rtl" className="min-w-0 truncate ..."><bdi dir="ltr">{cwdParent}</bdi></span>` (`text-signal-red` when `cwdMissing`, else `text-text-secondary/70`).
      - When `cwdBase`: `<span data-testid="tty-hdr-cwd-base" className="shrink-0 ...">{cwdBase}</span>` (`text-signal-red` when `cwdMissing`, else `text-text-secondary`).
      - When `cwdMissing`: `<span data-testid="tty-hdr-cwd-deleted" className="shrink-0 rounded bg-signal-red/15 px-1 text-[10px] text-signal-red">deleted</span>`.
    - Trailing `shrink-0` hairline divider `<span aria-hidden="true" className="mx-0.5 h-3.5 w-px shrink-0 bg-border" />` separating `cwd` from the right-side verb cluster.

### 2. Mount `TtyHeaderCwd` in `SurfaceLayout` (`app/frontend/src/components/surface-layout.tsx`)

- Import `TtyHeaderCwd` alongside `TtyHeaderTelemetry`.
- Immediately after the `<span className="flex-1 min-w-[12px]" />` header spring (and before the right-side tty verbs `Find`, `Export`, `pane-segment`, `Pop out`, `Expand`, `Close`), mount:
  ```tsx
  {kind === "tty" && tileStatusWindow && (
    <TtyHeaderCwd win={tileStatusWindow} tileWidth={tileWidth} />
  )}
  ```

### 3. Tests & PR Evidence

- Update `app/frontend/src/components/tty-header-telemetry.test.tsx`:
  - Remove the old `cwd-deleted` expectation on `TtyHeaderTelemetry` and add comprehensive tests for `TtyHeaderCwd`: PANE basename-first split + `abbreviateHomePath`, 12px folder SVG, root/single-segment path handling, empty-path suppression, passive non-interactive readout (no buttons, no `data-no-tile-drag`), fold at `< 680px` vs visible at `>= 680px` and `tileWidth <= 0`, and deleted-worktree red styling + fold exemption (including narrow width `< 680px` and empty-path fallback).
- Update `app/frontend/src/components/surface-layout.test.tsx` to verify `tty-hdr-cwd` renders right-aligned after the `flex-1` spacer on tty headers with `statusWindow` (and is absent when `statusWindow` is null).
- Update `app/frontend/tests/e2e/tty-header-telemetry.spec.ts` and `app/frontend/tests/demo/tty-header-telemetry.demo.ts` (or add dedicated `tty-header-right-cwd.demo.ts`) to verify right-aligned `cwd` on wide desktop tiles, clean folding below `680px`, unified red deleted `cwd` staying visible without clipping split verbs in `h(tty,web)`, and mobile non-regression.

## Affected Memory

- `run-kit/ui/lenses-and-layout`: (modify) Document the right-aligned `<TtyHeaderCwd>` slot (PANE basename-first `abbreviateHomePath` + 12px folder SVG, `< 680px` fold, unified `cwdMissing` deleted styling + fold exemption, hairline separator before right-side verbs).
- `run-kit/ui/status-signals`: (modify) Update the tty tile header paragraph to reflect `<TtyHeaderCwd>` and unified deleted-CWD presentation.

## Impact

- `app/frontend/src/components/tty-header-telemetry.tsx`
- `app/frontend/src/components/tty-header-telemetry.test.tsx`
- `app/frontend/src/components/surface-layout.tsx`
- `app/frontend/src/components/surface-layout.test.tsx`
- `app/frontend/tests/e2e/tty-header-telemetry.spec.ts`
- `app/frontend/tests/demo/tty-header-right-cwd.demo.ts`

## Open Questions

None — format, folder icon, deleted-state unification, and fold behavior were all confirmed in discussion and the interactive preview.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Place `cwd` right-aligned after the `flex-1 min-w-[12px]` spacer and before right-side verbs, separated by a `shrink-0` hairline divider | Discussed — user asked for right-aligned short-form `cwd` and approved the interactive preview | S:95 R:95 A:95 D:95 |
| 2 | Certain | Use PANE's basename-first `abbreviateHomePath` two-span truncation (`dir="rtl"` dim parent + `shrink-0` basename, `max-w-[240px]`) with the 12px folder SVG | Discussed — user explicitly approved basename-first short form and folder icon from the preview | S:95 R:95 A:95 D:95 |
| 3 | Certain | Unify the deleted-worktree alert into `TtyHeaderCwd` (removing the left-side `cwd deleted` pill) and exempt `cwdMissing === true` from the `< 680px` fold | Discussed — user approved the unified red deleted CWD treatment in the preview | S:90 R:95 A:95 D:95 |
| 4 | Confident | Fold normal `cwd` below `680px` (`TTY_TELEMETRY_FOLD_WIDTHS.cwd = 680`) so 50/50 splits on 1280px viewports stay uncluttered | Matches the preview threshold and preserves space for left telemetry + 8 split verbs on ~515px half-tiles | S:80 R:95 A:90 D:85 |
| 5 | Confident | Keep `TtyHeaderCwd` passive (plain `<span>` with native `title`, zero buttons / `data-no-tile-drag`) | Consistent with PR #1360's passive title-bar policy and keeps header drag-to-snap unobstructed | S:85 R:95 A:95 D:95 |

5 assumptions (3 certain, 2 confident, 0 tentative, 0 unresolved).
