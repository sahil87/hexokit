# Plan: Render Single-Line `ctx` Register Row in the Sidebar `PANE` Section and Shared Registers

**Change**: 261212-fsu4-pane-panel-ctx-register-row
**Intake**: `intake.md`

## Requirements

### Frontend Types & Register Resolvers (`types.ts`, `sidebar/registers.ts`)

#### R1: `PaneContextUsage` Type Contract
`app/frontend/src/types.ts` MUST define `PaneContextUsage` (`usedTokens`, optional `capacityTokens`, optional `percent`, optional `outputTokens`, optional `tps`, optional `model`, `observedAt`, `agentSession`) and attach optional `contextUsage?: PaneContextUsage` to `PaneInfo` and `WindowInfo`.

- **GIVEN** a `/api/sessions` or `/ws/state` payload carrying `contextUsage` on `WindowInfo` and `PaneInfo`
- **WHEN** decoded in the frontend
- **THEN** `win.contextUsage` and `pane.contextUsage` are typed without assertions.

#### R2: `formatCompactTokens`, `getContextParts`, and `getContextLine`
`app/frontend/src/components/sidebar/registers.ts` MUST export `formatCompactTokens(tokens: number): string`, `getContextParts(win: WindowInfo): ContextParts | null`, and `getContextLine(win: WindowInfo): string | null` resolving from the active pane's `contextUsage` first, falling back to `win.contextUsage`.

- **GIVEN** a window whose `contextUsage` has `usedTokens: 86136`, `capacityTokens: 200000`, `percent: 43`, `tps: 68.4`, and `model: "claude-opus-4-6"`
- **WHEN** `getContextParts(win)` and `getContextLine(win)` are called
- **THEN** `getContextParts(win)` returns `percentText: "43%"`, `percentColor: "text-text-primary"`, `tokensText: "86k/200k"`, `tpsText: "68t/s"`, a human-readable `copyValue`, and `titleText`; `getContextLine(win)` returns `"43% · 86k/200k · 68t/s"`
- **AND** percentages in `70..84` use `text-signal-yellow`, percentages `>= 85` use `text-signal-red`, missing `capacityTokens` formats `tokensText` as `"<used> tok"`, missing `tps` omits `tpsText`, and missing/non-positive `usedTokens` returns `null`.

### Sidebar `PANE` Section & Flyout Rendering (`sidebar/status-panel.tsx`, `sidebar/row-flyout-card.tsx`)

#### R3: Single-Line `ctx` Register Row in `WindowContent` and `WindowFlyoutContent`
`app/frontend/src/components/sidebar/status-panel.tsx` MUST render a single-line `<CopyableRow prefix="ctx" tipLabel="Context usage">` directly below the `agt` register row when `getContextParts(win)` is non-null, and `app/frontend/src/components/sidebar/row-flyout-card.tsx` MUST render a matching `ctx` `RegisterLine` when `getContextParts(win)` is non-null.

- **GIVEN** a selected window in the `PANE` panel with `contextUsage` present
- **WHEN** `WindowPanel` renders
- **THEN** a single-line `ctx` row (`data-testid="register-context"`) renders below `agt` with prefix `"ctx"`, tier-1 `<Tip label="Context usage">`, the colored percentage token (when present), compact tokens (`86k/200k`), optional TPS (`68t/s`), hover `title`, and click-to-copy copying `contextParts.copyValue`
- **AND** when `contextUsage` is absent, no `ctx` row renders.

### Verification & Demo Evidence

#### R4: Unit, E2E, and Demo Coverage
Unit tests in `registers.test.ts` and `status-panel.test.tsx`, e2e coverage in `pane-register-panel.spec.ts`, and a web demo spec `app/frontend/tests/demo/pane-context-row.demo.ts` MUST verify the `ctx` register row across normal and high-occupancy states.

- **GIVEN** the updated unit and e2e tests
- **WHEN** `tsc --noEmit`, `just test-frontend`, and `just pw test pane-register-panel` run
- **THEN** all checks pass.

## Tasks

### Phase 1: Setup

- [x] T001 Add `PaneContextUsage` and optional `contextUsage?: PaneContextUsage` on `PaneInfo` and `WindowInfo` in `app/frontend/src/types.ts` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Add `formatCompactTokens`, `ContextParts`, `getContextParts`, and `getContextLine` in `app/frontend/src/components/sidebar/registers.ts` with unit tests in `app/frontend/src/components/sidebar/registers.test.ts` <!-- R2 -->
- [x] T003 Render the single-line `ctx` register row in `app/frontend/src/components/sidebar/status-panel.tsx` and `app/frontend/src/components/sidebar/row-flyout-card.tsx` with unit tests in `app/frontend/src/components/sidebar/status-panel.test.tsx` <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Add e2e coverage in `app/frontend/tests/e2e/pane-register-panel.spec.ts` and web demo spec `app/frontend/tests/demo/pane-context-row.demo.ts` <!-- R4 --> <!-- rework: fix mobile drawer toggle and session active-window in pane-context-row.demo.ts -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `PaneContextUsage` is defined in `app/frontend/src/types.ts` and wired onto `PaneInfo` and `WindowInfo`.
- [x] A-002 R2: `formatCompactTokens`, `getContextParts`, and `getContextLine` format `<1000`, `k`, and `M` token counts, apply `<70%` / `70–84%` / `>=85%` color tokens, and degrade cleanly when capacity or TPS is absent.
- [x] A-003 R3: `status-panel.tsx` renders the single-line `ctx` `CopyableRow` below `agt` with `<Tip label="Context usage">`, threshold coloring, and click-to-copy, and `row-flyout-card.tsx` renders the matching `ctx` `RegisterLine`.
- [x] A-004 R4: Unit tests (`registers.test.ts`, `status-panel.test.tsx`), Playwright e2e test (`pane-register-panel.spec.ts` with Proves/Steps JSDoc), and demo spec (`pane-context-row.demo.ts`) pass.

### Scenario Coverage

- [x] A-005 R2: Threshold boundaries (`69%` primary, `70%` yellow, `84%` yellow, `85%` red) and missing-capacity / missing-TPS cases are covered by unit tests.
- [x] A-006 R3: Clicking the `ctx` row in `status-panel.tsx` copies `contextParts.copyValue` and shows inline `copied ✓` feedback.

### Edge Cases & Error Handling

- [x] A-007 R2: `getContextParts` returns `null` when `contextUsage` is undefined or `usedTokens <= 0`.

### Code Quality

- [x] A-008 Pattern consistency: Uses existing `CopyableRow`, `ICON_CLASS`, `Tip`, and `RegisterLine` components and follows `registers.ts` pure-resolver conventions.
- [x] A-009 Type safety: `cd app/frontend && npx tsc --noEmit` passes with zero errors and no `as` type casts.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `None — this change adds new functionality without making existing code redundant` — adds the `ctx` context-usage register row alongside existing registers.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Render `ctx` as a single-line `CopyableRow` in `status-panel.tsx` and a single-line `RegisterLine` in `row-flyout-card.tsx`. | Matches the shared register-resolver pattern across the PANE panel and flyout card. | S:95 R:95 A:95 D:95 |

1 assumption (1 certain, 0 confident, 0 tentative).
