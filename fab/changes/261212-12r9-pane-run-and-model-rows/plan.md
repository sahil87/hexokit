# Plan: PANE `run` & `mdl` Rows — Agent CLI, Shortened Model, and Effort

**Change**: 261212-12r9-pane-run-and-model-rows
**Intake**: `intake.md`

## Requirements

### Backend: Context Usage Effort Plumbing

#### R1: Thread `effort` from `gig chat stats` through `@rk_pane_context_usage` and `PaneContextUsage`
`gigfacts.ChatStatsResult` SHALL decode `Effort *string` (`json:"effort,omitempty"`). `tmux.FormatPaneContextUsage` SHALL accept optional `effort` (`effort ...string`), sanitize it via `tmux.SanitizeContextModel`, and when non-empty encode the 9-segment value `<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>|<output>|<effort>`. `tmux.parsePaneContextUsage` SHALL accept 7-, 8-, or 9-segment values, validate a non-empty 9th segment via `SanitizeContextModel(parts[8]) == parts[8]`, and populate `PaneContextUsage.Effort` (`json:"effort,omitempty"`) and `CLIContextUsage.Effort` (`json:"effort,omitempty"` via `ToCLI()`). `cmd/rk/agent_hook.go` SHALL pass `stats.Effort` into `tmux.FormatPaneContextUsage` and preserve same-observation TPS across 7-, 8-, and 9-segment existing `@rk_pane_context_usage` values.

- **GIVEN** `gig chat stats <ref> --json` returns `"model": "google-vertex/gemini-4-argon", "effort": "high"`
- **WHEN** `rk agent hook` runs `updateHookContextUsage` at a turn-end moment (`idle`, `tool_start`, `waiting`, `session_end`)
- **THEN** `@rk_pane_context_usage` is stamped with 9 pipe-separated segments ending in `|<output>|high`
- **AND** `parsePaneContextUsage` populates `PaneContextUsage.Effort = "high"` and `ToCLI().Effort = "high"`
- **GIVEN** a running pane holds a 7- or 8-segment `@rk_pane_context_usage` value written before this change
- **WHEN** `parsePaneContextUsage` or `preservedSameObservationTPS` parses that value
- **THEN** it succeeds without data loss and `Effort` is `""`

### Frontend: Shared Register Resolvers (`run`, `mdl`, `ctx`)

#### R2: Resolve `run` line, shortened `mdl` parts, and model-free `ctx` summary in `registers.ts`
`app/frontend/src/types.ts` SHALL include `effort?: string` on `PaneContextUsage`. `app/frontend/src/components/sidebar/registers.ts` SHALL export:
- `getRunLine(win: WindowInfo, nowSeconds: number): string` — when `win.agentState` is non-empty, returns `${cli} · ${stateText}` (or bare `stateText` when `cli` is empty), where `cli` is `activePane?.agentProvider || win.agentProvider || activePane?.command || win.paneCommand || ""` and `stateText` is `getAgentLine(win)`; when `win.agentState` is absent/empty, delegates to `getOutputLine(win, nowSeconds)`.
- `shortenModelName(model: string): string` — trims whitespace, strips any `<provider>/` prefix through the last `/`, strips a trailing `-YYYYMMDD` 8-digit date suffix, strips a trailing `-preview` or `-latest` suffix, and strips a leading `claude-` prefix.
- `getModelParts(win: WindowInfo): ModelParts | null` and `getModelLine(win: WindowInfo): string | null` — resolves `usage` from the active pane's `contextUsage` first, falling back to `win.contextUsage`; returns `null` when `!usage?.model`; formats `displayText` as `<short-model>[ · <effort>]` and `copyValue` / `titleText` as full un-shortened `<model>[ · <effort>]`.
- `getContextParts(win: WindowInfo)` SHALL omit `usage.model` from `copyValue` / `titleText` since `mdl` owns the model and effort row.
- `getAgentLine` and `getOutputLine` SHALL remain exported for `status-bar.tsx`.

- **GIVEN** an agent window with `agentState: "waiting"`, `agentIdleDuration: "3m"`, and active pane `agentProvider: "claude"`
- **WHEN** `getRunLine(win, nowSeconds)` is called
- **THEN** it returns `"claude · waiting 3m"`
- **GIVEN** a plain shell window with no `agentState`, `paneCommand: "zsh"`, `activity: "idle"`, and `activityTimestamp: nowSeconds - 300`
- **WHEN** `getRunLine(win, nowSeconds)` is called
- **THEN** it returns `"zsh · idle 5m"`
- **GIVEN** a window whose active pane has `contextUsage: { usedTokens: 388000, capacityTokens: 1000000, model: "google-vertex/gemini-4-argon", effort: "high" }`
- **WHEN** `getModelParts(win)` is called
- **THEN** it returns `{ modelText: "gemini-4-argon", effortText: "high", displayText: "gemini-4-argon · high", copyValue: "google-vertex/gemini-4-argon · high", titleText: "google-vertex/gemini-4-argon · high" }`

### Frontend: PANE Panel & Flyout Card UI

#### R3: Render `run` and `mdl` rows in `status-panel.tsx` and `row-flyout-card.tsx`
`app/frontend/src/components/sidebar/status-panel.tsx` SHALL replace the separate `out` (`data-testid="register-output"`) and `agt` (`data-testid="register-agent"`) rows with a single `run` row (`data-testid="register-run"`, `Tip label="Run state"`, `BrailleSnake` icon, `{runLine}`), and render a copyable `mdl` row (`prefix="mdl"`, `tipLabel="Model & effort"`, `StarTwinkle` icon, `<span data-testid="register-model">{modelParts.displayText}</span>`, copying `modelParts.copyValue` with `title={modelParts.titleText}`) directly below `run` and above `ctx` when `modelParts` is non-null. `app/frontend/src/components/sidebar/row-flyout-card.tsx` SHALL include `modelParts` in `hasBody` and render `<RegisterLine prefix="mdl " testid="row-flyout-mdl"><span className="text-text-secondary">{modelParts.displayText}</span></RegisterLine>` directly above `row-flyout-ctx` when `modelParts` is non-null.

- **GIVEN** the PANE panel is open on an agent window with `contextUsage.model = "claude-opus-4-6-20250929"` and `contextUsage.effort = "high"`
- **WHEN** `WindowPanel` renders
- **THEN** `data-testid="register-run"` renders `run ⠿ <cli> · <state>`, `data-testid="register-model"` renders `opus-4-6 · high` inside a `CopyableRow` with prefix `mdl` and `StarTwinkle`, and neither `register-output` nor `register-agent` is rendered
- **AND** clicking the `mdl` row copies `"claude-opus-4-6-20250929 · high"`
- **GIVEN** a sidebar window row's flyout card opens for a window with `modelParts` present
- **WHEN** `WindowFlyoutContent` renders
- **THEN** `data-testid="row-flyout-mdl"` renders `mdl <displayText>` above `data-testid="row-flyout-ctx"`

### Design Decisions

#### Unified `run` row replaces separate `out` + `agt` rows in the PANE panel
**Decision**: Merge `out` (L0) and `agt` (L1) in `status-panel.tsx` into a single `run` row (`BrailleSnake` `⠿`, `data-testid="register-run"`) that shows `<cli> · <agentState [duration]>` when `win.agentState` is set and falls back to `getOutputLine` (`<cmd> · <flowing | idle duration>`) on non-agent panes, while freeing `StarTwinkle` (`✦`) for the new `mdl` row.
**Why**: Having both `out ⠿ pi · flowing` and `agt ✦ active` restated what was running and its liveness, and gave conflicting signals when an agent was `waiting` while terminal bytes were quiet or flowing. Unifying them into `run` and handing `✦` to `mdl` keeps the total PANE row count unchanged while surfacing the agent CLI, shortened model name, and reasoning effort within the 22-character sidebar value budget.
**Rejected**: Keeping `out` and `agt` separate and adding `mdl` as an extra row (increases vertical height of PANE and preserves the redundant/conflicting liveness readout); appending model and effort inline to `ctx` (exceeds the 22-character width budget at 220px and truncates TPS/effort).
*Introduced by*: 261212-12r9-pane-run-and-model-rows

### Deprecated Requirements

#### Separate `out` (`register-output`) and `agt` (`register-agent`) rows in `status-panel.tsx`
**Reason**: Replaced by the unified `run` (`register-run`) row so agent panes show `<cli> · <agentState [duration]>` and plain shell panes show `<cmd> · <flowing | idle duration>` on one row.
**Migration**: `getRunLine(win, nowSeconds)` in `registers.ts` and `data-testid="register-run"` in `status-panel.tsx`. (`getOutputLine` and `getAgentLine` remain exported in `registers.ts` for `status-bar.tsx` and `getRunLine` delegation.)

## Tasks

### Phase 1: Backend Effort Plumbing

- [x] T001 Thread `Effort` through `app/backend/internal/gigfacts/chat.go`, `app/backend/internal/tmux/tmux.go`, `app/backend/cmd/rk/agent_hook.go`, and `app/backend/internal/testutil/gig.go`, with unit tests in `app/backend/internal/gigfacts/chat_test.go`, `app/backend/internal/tmux/tmux_test.go`, and `app/backend/cmd/rk/agent_hook_test.go` <!-- R1 -->

### Phase 2: Frontend Resolvers & UI Components

- [x] T002 Add `effort` to `app/frontend/src/types.ts` and implement `getRunLine`, `shortenModelName`, `getModelParts`, `getModelLine`, and model-free `getContextParts` in `app/frontend/src/components/sidebar/registers.ts` with unit tests in `app/frontend/src/components/sidebar/registers.test.ts` <!-- R2 -->
- [x] T003 Update `app/frontend/src/components/sidebar/status-panel.tsx` (`register-run` + `register-model`) and `app/frontend/src/components/sidebar/row-flyout-card.tsx` (`row-flyout-mdl`), and update unit tests in `app/frontend/src/components/sidebar/status-panel.test.tsx`, `app/frontend/src/components/sidebar/row-flyout-card.test.tsx`, and `app/frontend/src/components/sidebar/index.test.tsx` <!-- R3 -->

### Phase 3: Playwright E2E & Demo Verification

- [x] T004 Update E2E tests and JSDoc intent comments in `app/frontend/tests/e2e/pane-register-panel.spec.ts` and demo spec in `app/frontend/tests/demo/pane-context-row.demo.ts` for `register-run` and `register-model` <!-- R3 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ChatStatsResult`, `PaneContextUsage`, `CLIContextUsage`, `FormatPaneContextUsage`, `parsePaneContextUsage`, and `updateHookContextUsage` carry `effort` end-to-end across 9-segment `@rk_pane_context_usage` values
- [x] A-002 R2: `registers.ts` exports `getRunLine`, `shortenModelName`, `getModelParts`, and `getModelLine`, and omits `usage.model` from `getContextParts` `copyValue` / `titleText`
- [x] A-003 R3: `status-panel.tsx` renders `register-run` (`run ⠿`) and `register-model` (`mdl ✦`), and `row-flyout-card.tsx` renders `row-flyout-mdl` (`mdl `) above `row-flyout-ctx`

### Behavioral Correctness

- [x] A-004 R2: `shortenModelName` strips `<provider>/` through the last `/`, trailing `-YYYYMMDD`, trailing `-preview`/`-latest`, and leading `claude-`, while `getModelParts` keeps the full `<model>[ · <effort>]` in `copyValue` and `titleText`
- [x] A-005 R2: `getRunLine` formats `<cli> · <agentState [duration]>` when `win.agentState` is set (preferring `activePane.agentProvider || win.agentProvider || activePane.command || win.paneCommand`) and delegates to `getOutputLine` when `win.agentState` is absent

### Removal Verification

- [x] A-006 R3: `status-panel.tsx` no longer renders `data-testid="register-output"` or `data-testid="register-agent"`, and all unit/e2e tests are updated to assert `register-run` and `register-model`

### Scenario Coverage

- [x] A-007 R1: Go unit tests in `gigfacts`, `tmux`, and `cmd/rk` verify 9-segment `effort` formatting/parsing, 7/8-segment backward compatibility, and same-observation TPS preservation on 9-segment values
- [x] A-008 R3: Vitest unit tests (`registers.test.ts`, `status-panel.test.tsx`, `row-flyout-card.test.tsx`, `index.test.tsx`) and Playwright E2E tests (`pane-register-panel.spec.ts`) pass with `run` and `mdl` coverage

### Edge Cases & Error Handling

- [x] A-009 R1: `parsePaneContextUsage` rejects a 9th segment that fails `SanitizeContextModel` validation (e.g. control chars) and accepts 9-segment values when `outputTokens` is `0` (`parts[7] == "0"`)
- [x] A-010 R3: `mdl` row is omitted in both `status-panel.tsx` and `row-flyout-card.tsx` when `contextUsage?.model` is empty or absent, even if `usedTokens > 0`

### Code Quality

- [x] A-011 Pattern consistency: New code follows naming and structural patterns of surrounding code in `internal/tmux`, `cmd/rk`, and `src/components/sidebar/`
- [x] A-012 No unnecessary duplication: `SanitizeContextModel`, `getAgentLine`, and `getOutputLine` are reused rather than duplicated
- [x] A-013 Go lint and tests: `just lint` and `just test-backend` pass with zero errors
- [x] A-014 Frontend type check and tests: `cd app/frontend && npx tsc --noEmit` and `just test-frontend` pass with zero errors
- [x] A-015 Test Intent Comments: Updated `test()` blocks in `app/frontend/tests/e2e/pane-register-panel.spec.ts` carry accurate `Proves:` and `Steps:` JSDoc comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Accept 7, 8, or 9 segments in `preservedSameObservationTPS` (`cmd/rk/agent_hook.go`) alongside `parsePaneContextUsage` | Ensures same-observation TPS preservation still works when `@rk_pane_context_usage` carries the 9th `effort` field | S:95 R:95 A:95 D:100 |
| 2 | Certain | Use variadic `effort ...string` on `FormatPaneContextUsage` | Keeps existing 8-argument call sites in tests compiling without churn while letting `agent_hook.go` and new tests pass `effort` | S:95 R:95 A:95 D:95 |

2 assumptions (2 certain, 0 confident, 0 tentative).
