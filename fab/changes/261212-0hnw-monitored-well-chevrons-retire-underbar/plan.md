# Plan: Monitored Left-Well Chevrons & Retire StatusDot Watched Underbar

**Change**: 261212-0hnw-monitored-well-chevrons-retire-underbar
**Intake**: `intake.md`

## Requirements

### UI: Retire StatusDot Watched Underbar

#### R1: Remove Watched Underbar from `StatusDot` and `dotLabel`
`StatusDot` and `dotLabel` MUST NOT render `[data-testid="status-dot-watched-bar"]`, `.rk-watched-underbar`, or the `" — watched"` label suffix.

- **GIVEN** any window rendered through `<StatusDot win={win} />` (monitored or unmonitored)
- **WHEN** `StatusDot` renders
- **THEN** no `[data-testid="status-dot-watched-bar"]` element or `.rk-watched-underbar` class is emitted, and `dotLabel` returns `<cli> — <status>` with no `" — watched"` suffix

### UI: Auto-Derived Left-Well Chevrons for Monitored Tabs

#### R2: Fallback `auto` Chevrons in the Left Marker Well When `win.monitored` is True
When a non-ghost sidebar window row has `win.monitored === true` and no explicit `@rk_win_marker` (`marker` prop) is set, the left marker well MUST render `MarkerChevrons` (`mode: "auto"`) with stage derived from `win.monitoredStage || win.fabStage` (`intake`/`plan`/default → `1` `›`, `apply`/`review`/`hydrate` → `2` `››`, `ship`/`review-pr`/`done` → `3` `›››`), dimming with `opacity-50` and `data-stale="true"` when `operatorStale` is true; an explicit `@rk_win_marker` MUST take precedence over the derived fallback.

- **GIVEN** a non-ghost window row with `win.monitored === true`, `win.monitoredStage === "apply"`, and no explicit `marker` prop
- **WHEN** `WindowRow` renders
- **THEN** `derivedMonitoredMarker(win)` returns `{ mode: "auto", stage: 2 }` and the left marker well renders `2` chevrons (`››`) inside `[data-testid="marker-fill"]`
- **AND** when `operatorStale === true`, the derived `[data-testid="marker-fill"]` carries `opacity-50` and `data-stale="true"`
- **GIVEN** a window row with `win.monitored === true` AND an explicit `marker="manual:3"` (or `marker="blocked:1"`)
- **WHEN** `WindowRow` renders
- **THEN** the explicit `marker` wins and `MarkerPad` / wheel-stepping continue to operate only on the explicit `parsedMarker`

### Design Decisions

#### Monitored Fallback Chevrons in Left Well & Underbar Retirement
**Decision**: Retire the `1px` watched underbar (`status-dot-watched-bar`) from `StatusDot` and derive a fallback `{ mode: "auto", stage }` marker in `WindowRow`'s left marker well whenever `!ghost && !parsedMarker && win.monitored === true`.
**Why**: Under the 15px Lobe CLI icons, the horizontal underbar looked like a text underline and collided with the 6px bottom-right status pip, while the left marker well's `auto` chevrons (`›` / `››` / `›››`) already exist to convey automated progression.
**Rejected**: Keeping both the left-well chevrons and the underbar under the CLI icon (visual duplication and bottom-edge crowding).
*Introduced by*: 261212-0hnw-monitored-well-chevrons-retire-underbar

### Deprecated Requirements

#### StatusDot Watched Underbar (`status-dot-watched-bar`)
**Reason**: Visually redundant with the left marker well's `auto` chevrons and crowded the bottom edge of the 15px CLI icon + 6px status pip.
**Migration**: Replaced by `derivedMonitoredMarker(win)` rendering `MarkerChevrons` in `WindowRow`'s left marker well.

## Tasks

### Phase 1: Core Implementation

- [x] T001 Add `derivedMonitoredMarker(win)` to `app/frontend/src/marker.tsx` and wire fallback `auto` chevrons (with `operatorStale` dimming) into `app/frontend/src/components/sidebar/window-row.tsx`, while removing `watched`/`WatchedFlag`/`status-dot-watched-bar`/`.rk-watched-underbar` from `app/frontend/src/components/status-dot.tsx`, `app/frontend/src/components/status-dot-label.ts`, `app/frontend/src/components/watched-table.tsx`, and `app/frontend/src/globals.css` <!-- R1, R2 -->

### Phase 2: Tests & Verification

- [x] T002 Update unit tests in `app/frontend/src/marker.test.ts`, `app/frontend/src/components/status-dot.test.tsx`, `app/frontend/src/components/sidebar/window-row.test.tsx`, and `app/frontend/src/components/sidebar/row-flyout-card.test.tsx` to cover `derivedMonitoredMarker`, left-well fallback chevrons, explicit marker precedence, stale dimming, and underbar removal <!-- R1, R2 -->

### Phase 3: Documentation & Design Study

- [x] T003 Update `docs/wiki/tab-cli-and-status-studies.html`, `docs/specs/status-pyramid.md`, and `docs/site/status-dot.md` to reflect the retired underbar and left-well monitored chevrons <!-- R1, R2 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `StatusDot` and `dotLabel` accept no `watched` prop, render no `[data-testid="status-dot-watched-bar"]`, and `.rk-watched-underbar` is removed from `globals.css`
- [ ] A-002 R2: `derivedMonitoredMarker(win)` maps `win.monitored === true` + `monitoredStage`/`fabStage` to `{ mode: "auto", stage: 1 | 2 | 3 }` and `WindowRow` renders `MarkerChevrons` in the left well when no explicit `marker` is set

### Behavioral Correctness

- [ ] A-003 R2: An explicit `marker` prop on `WindowRow` overrides `derivedMonitoredMarker(win)`, and `MarkerPad` / wheel-stepping still read the explicit `parsedMarker`
- [ ] A-004 R2: When a row's marker is derived from `win.monitored` (`!parsedMarker`) and `operatorStale` is true, `[data-testid="marker-fill"]` carries `opacity-50` and `data-stale="true"`

### Removal Verification

- [ ] A-005 R1: `WatchedFlag`, `status-dot-watched-bar`, `rk-watched-underbar`, and `rk-watched-underbar-stale` have zero remaining references in `app/frontend/src/`

### Scenario Coverage

- [ ] A-006 R2: Unit tests in `marker.test.ts` and `window-row.test.tsx` verify stage 1/2/3 chevron counts, explicit marker precedence, ghost suppression, and `operatorStale` dimming

### Code Quality

- [ ] A-007 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [ ] A-008 No unnecessary duplication: Reuses `MarkerChevrons` and `Marker` types in `marker.tsx`
- [ ] A-009 Type safety: Frontend type check (`tsc --noEmit`) passes cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Retire watched underbar from `StatusDot` and render `auto` chevrons in the left well when `win.monitored === true` and no explicit marker is set | Chosen by the user ("1") | S:98 R:95 A:95 D:98 |
| 2 | Certain | Map `intake`/`plan`/default → 1, `apply`/`review`/`hydrate` → 2, `ship`/`review-pr`/`done` → 3 | Matches confirmed stage mapping | S:95 R:95 A:95 D:95 |
| 3 | Confident | Dim fallback monitored chevrons with `opacity-50` + `data-stale="true"` when `operatorStale` is true | Preserves stale operator loop indication on the row | S:85 R:92 A:92 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative).
