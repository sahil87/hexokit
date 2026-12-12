# Intake: Monitored Left-Well Chevrons & Retire StatusDot Watched Underbar

**Change**: 261212-0hnw-monitored-well-chevrons-retire-underbar
**Created**: 2026-12-12

## Origin

Follow-up micro-feature from `/fab-discuss` immediately after #1358 merged, initiated with user screenshot showing the `1px` watched underbar beneath the new 15px Lobe CLI icons alongside the left marker well's `›` chevrons.

> User prompts:
> 1. "You see the underlines under claude and codex? That indicates that operator is monitoring those. But that info is also converyed using the the > marker on the left. So maybe we can get rid of the underlines under the logos. Thoughts?"
> 2. "1" (Retire the underline + auto-show `›` in the left well when `win.monitored` is true as a fallback whenever no manual `@rk_win_marker` is set on the tab — `intake/plan` → `›`, `apply/review/hydrate` → `››`, `ship/review-pr/done` → `›››`, default → `›`)
> 3. "send PR when done"

## Why

1. **The problem**:
   - The `1px` watched underbar (`data-testid="status-dot-watched-bar"`, `.rk-watched-underbar`) was designed for the retired `7px` circle `StatusDot`. Under a `15px` `@lobehub/icons` CLI glyph, a `15px`-wide horizontal line looks like a stray text underline and visually collides with the bottom-right `6px` status pip (`working` / `waiting` / `unread`).
   - Meanwhile, the left-edge Marker Well's `auto` mode (`›` / `››` / `›››` chevrons) was designed to represent automated/operator progression, but in the live app it only rendered when `@rk_win_marker` was manually set, not automatically when the operator was monitoring a tab (`win.monitored === true`).
2. **Consequence if unfixed**: Visual clutter under CLI icons on operator-monitored rows, collision between the underbar and the bottom-right status pip, and no automatic chevron indication in the left marker well when a tab is monitored by the operator.
3. **Why this approach**: Removing the watched underbar from `StatusDot` leaves the CLI icon + bottom-right presence pip completely clean, while deriving a fallback `{ mode: "auto", stage }` marker in the left marker well when `win.monitored === true` (and no explicit `@rk_win_marker` is set) conveys operator monitoring and stage progress (`›` / `››` / `›››`) in the dedicated left-edge track without overwriting human-set markers.

## What Changes

### 1. Retire Watched Underbar from `StatusDot` & `status-dot-label.ts`

- Remove `watched?: WatchedFlag`, `WatchedFlag`, and the `data-testid="status-dot-watched-bar"` wrapper/span from `app/frontend/src/components/status-dot.tsx` and `app/frontend/src/components/status-dot-label.ts`.
- Remove `.rk-watched-underbar` and `.rk-watched-underbar-stale` from `app/frontend/src/globals.css`.
- Remove the `watched` prop pass-through in `app/frontend/src/components/sidebar/window-row.tsx` and `app/frontend/src/components/watched-table.tsx`.

### 2. Auto-Derive Left-Well `auto` Chevrons for Monitored Tabs (`app/frontend/src/marker.tsx` & `app/frontend/src/components/sidebar/window-row.tsx`)

- Add `derivedMonitoredMarker(win: { monitored?: boolean; monitoredStage?: string; fabStage?: string }): Marker | null` in `app/frontend/src/marker.tsx`:
  - Returns `null` unless `win.monitored === true`.
  - Resolves `rawStage = (win.monitoredStage || win.fabStage || "").trim().toLowerCase()`:
    - `"intake"` | `"plan"` → `{ mode: "auto", stage: 1 }` (`›`)
    - `"apply"` | `"review"` | `"hydrate"` → `{ mode: "auto", stage: 2 }` (`››`)
    - `"ship"` | `"review-pr"` | `"done"` → `{ mode: "auto", stage: 3 }` (`›››`)
    - Any other or empty stage → `{ mode: "auto", stage: 1 }` (`›`)
- In `app/frontend/src/components/sidebar/window-row.tsx`:
  - Keep `parsedMarker = parseMarker(marker)` for explicit `@rk_win_marker` values (used by `MarkerPad` `value` and wheel-stepping).
  - Compute `fallbackMarker = !ghost && !parsedMarker ? derivedMonitoredMarker(win) : null`.
  - Compute `effectiveMarker = parsedMarker ?? fallbackMarker` and `displayMarker = markerPreview !== undefined ? markerPreview : effectiveMarker`.
  - When `displayMarker?.mode === "auto"` is rendered from `fallbackMarker` (`!parsedMarker && markerPreview === undefined`) and `operatorStale` is true, add `opacity-50` and `data-stale="true"` on the `marker-fill` chevron span so stale operator loops remain visually distinguishable.

### 3. Update Design Study, Docs, and Tests

- Update `docs/wiki/tab-cli-and-status-studies.html`, `docs/specs/status-pyramid.md`, `docs/site/status-dot.md`, and `docs/memory/run-kit/ui/status-signals.md` to remove the underbar from `StatusDot` and document the left-well `auto` chevron derivation for monitored tabs.
- Update unit tests in `app/frontend/src/components/status-dot.test.tsx`, `app/frontend/src/components/sidebar/window-row.test.tsx`, and `app/frontend/src/marker.test.tsx`.

## Affected Memory

- `run-kit/ui/status-signals`: (modify) Remove the watched underbar from StatusDot and document fallback `auto` chevrons in the left marker well for operator-monitored windows.

## Impact

- `app/frontend/src/marker.tsx`, `app/frontend/src/marker.test.tsx`
- `app/frontend/src/components/status-dot.tsx`, `app/frontend/src/components/status-dot-label.ts`, `app/frontend/src/components/status-dot.test.tsx`
- `app/frontend/src/components/sidebar/window-row.tsx`, `app/frontend/src/components/sidebar/window-row.test.tsx`
- `app/frontend/src/components/watched-table.tsx`
- `app/frontend/src/globals.css`
- `docs/wiki/tab-cli-and-status-studies.html`, `docs/specs/status-pyramid.md`, `docs/site/status-dot.md`, `docs/memory/run-kit/ui/status-signals.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Remove the watched underbar (`status-dot-watched-bar`) from `StatusDot` and auto-render `auto` chevrons (`›` / `››` / `›››`) in the left marker well when `win.monitored` is true and no explicit `@rk_win_marker` is set | Explicitly chosen by the user ("1") | S:98 R:95 A:95 D:98 |
| 2 | Certain | Map `monitoredStage` / `fabStage` to chevron count: `intake`/`plan`/default → 1 (`›`), `apply`/`review`/`hydrate` → 2 (`››`), `ship`/`review-pr`/`done` → 3 (`›››`), with explicit `@rk_win_marker` taking precedence | Matches the stage mapping confirmed with the user | S:95 R:95 A:95 D:95 |
| 3 | Confident | Dim derived monitored chevrons (`opacity-50` + `data-stale="true"`) when `operatorStale` is true | Preserves the operator-stale visual cue on the row without the retired underbar | S:85 R:92 A:92 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative, 0 unresolved).
