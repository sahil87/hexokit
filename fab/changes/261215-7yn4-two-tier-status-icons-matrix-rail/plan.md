# Plan: Two-Tier Status Icons — Circular LED Dot-Matrix Execution & Aligned Unread Rail

**Change**: 261215-7yn4-two-tier-status-icons-matrix-rail
**Intake**: `intake.md`

## Requirements

### Status Model & Accessible Labels

#### R1: Independent Execution and Attention State Model
`statusDotState(win, opts)` in `app/frontend/src/components/pr-status-model.ts` SHALL return a two-tier `StatusDotState` separating `execution` (`"working" | "waiting" | "failed" | "idle" | "unknown"`) from `unread` (`boolean`), alongside `cli` (`CliIconId`) and convenience flag `waiting` (`execution === "waiting"`). Execution precedence SHALL be `waiting > failed > working > unknown > idle`, where an agent window with no `agentState` resolves to `"unknown"` and a plain terminal window without `commandRunning` resolves to `"idle"`. `unread` SHALL never be suppressed by `working`, `waiting`, or `failed`. `EXECUTION_COLOR` SHALL map `working`, `waiting`, and `failed` to theme signal color tokens (`text-signal-blue`, `text-signal-yellow`, `text-signal-red`).

- **GIVEN** a Codex window with `agentFailed: true` and `opts: { unread: true }`
- **WHEN** `statusDotState(win, { unread: true })` is called
- **THEN** it returns `{ cli: "codex", execution: "failed", unread: true, waiting: false }`
- **AND** calling with `{ unread: false }` returns `{ cli: "codex", execution: "failed", unread: false, waiting: false }`

- **GIVEN** a Claude window with `agentState: undefined` and `agentFailed: false`
- **WHEN** `statusDotState(win)` is called
- **THEN** it returns `{ cli: "claude", execution: "unknown", unread: false, waiting: false }`

#### R2: Two-Axis Accessible Labels
`dotLabel(win, state)` in `app/frontend/src/components/status-dot-label.ts` SHALL format `<cli> — <execution>[<duration>][, unread]`, appending `agentIdleDuration` only when `execution === "waiting"` and `win.agentState` is `"waiting"` or `"idle"`, and appending `, unread` whenever `state.unread` is `true` regardless of execution state.

- **GIVEN** a window with `cli: "codex"`, `execution: "failed"`, and `unread: true`
- **WHEN** `dotLabel(win, state)` is called
- **THEN** it returns `"codex — failed, unread"`

- **GIVEN** a window with `cli: "pi"`, `execution: "waiting"`, `agentState: "waiting"`, `agentIdleDuration: "3m"`, and `unread: true`
- **WHEN** `dotLabel(win, state)` is called
- **THEN** it returns `"pi — waiting 3m, unread"`

### Execution Visuals (`StatusDot`)

#### R3: Unified 4×4 Circular LED Dot-Matrix Execution Badges
`StatusDot` in `app/frontend/src/components/status-dot.tsx` and CSS animations in `app/frontend/src/globals.css` SHALL visually encode Execution only (never rendering a green unread pip on the CLI icon):
- `working`: a `10.5px` SVG (`viewBox="0 0 24 24"`, `data-testid="status-matrix"`, `data-execution="working"`) inside a `12.5px` circular cutout backing at bottom-right containing the 12 circular-clipped 4×4 dots (`r = 1.75`, `text-signal-blue`) animated with a clockwise CSS opacity sweep (`.rk-dm-work`, `1000ms linear infinite`).
- `waiting`: the same 12-dot 4×4 lattice (`data-execution="waiting"`, `text-signal-yellow`) where the 6 `!`-stem dots (`(1,0),(2,0),(1,1),(2,1),(1,3),(2,3)`) pulse (`.rk-dm-wait-hi`, `1100ms ease-in-out infinite`) over the 6 dim dots (`opacity: 0.15`), with NO `.rk-waiting-halo` on `StatusDot` (preserving `.rk-waiting-halo` in `globals.css` for `FleetStrip`).
- `failed`: a static `10.5px` SVG (`data-execution="failed"`, `text-signal-red`) showing a centered 5-dot LED `×` cross (`r = 2.0` at `(6.5,6.5),(17.5,6.5),(12,12),(6.5,17.5),(17.5,17.5)`) framed by 4 dim cardinal rim dots (`r = 1.55`, `opacity: 0.14`).
- `idle`: no badge; full-contrast CLI icon (`opacity-60` for plain `terminal`).
- `unknown`: no badge; dimmed agent CLI icon (`opacity-45`).
- Under `@media (prefers-reduced-motion: reduce)`, `.rk-dm-work` and `.rk-dm-wait-hi` SHALL stop animating (`animation: none; opacity: 0.9;`).

- **GIVEN** a window with `agentProvider: "claude"` and `agentState: "active"`
- **WHEN** `<StatusDot win={win} />` renders
- **THEN** `[data-testid="status-matrix"]` renders with `data-execution="working"`, class `text-signal-blue`, and 12 `.rk-dm-work` circles

- **GIVEN** a window with `agentProvider: "pi"` and `agentState: "waiting"`
- **WHEN** `<StatusDot win={win} />` renders
- **THEN** `[data-testid="status-matrix"]` renders with `data-execution="waiting"`, class `text-signal-yellow`, 6 pulsing `.rk-dm-wait-hi` circles and 6 dim circles, and the root does NOT carry `rk-waiting-halo`

- **GIVEN** a window with `agentProvider: "codex"` and `agentFailed: true` and `unread: true`
- **WHEN** `<StatusDot win={win} unread={true} />` renders
- **THEN** `[data-testid="status-matrix"]` renders with `data-execution="failed"` and 9 circles (5 bright `×` + 4 dim rim), with no green pip on the icon, and `aria-label` reads `"codex — failed, unread"`

### Attention Visuals (R1 Aligned Unread Rail)

#### R4: R1 Rightmost Aligned Unread Rail & Bold Title on Sidebar Rows (Desktop & Mobile)
`WindowRow` in `app/frontend/src/components/sidebar/window-row.tsx` SHALL resolve `isUnread` once per non-ghost row via `useWindowUnread` + `resolveUnreadState(srv, win, isSelected)` and pass `unread={isUnread}` into `StatusDot`:
- When `!ghost && isUnread`, the row tab title SHALL render bold primary ink (`font-bold text-text-primary`).
- On **fine pointers (desktop)**, the rest-state trailing cluster (hidden on row hover/focus) SHALL reserve a fixed rightmost `12px` (`w-3`, `right-0`) slot holding a `6px` green unread dot (`data-testid="row-unread-dot"`, `bg-accent-green`) when `isUnread` is true (empty when read). `row-pr-glyph` and `row-pr-more` SHALL sit immediately left of this `12px` column (`right-3`), and rest-state split badges (`row-split-host-badge` / `row-split-away-badge`) SHALL shift left by `12px` so zero overlap occurs across `0 PR`, `1 PR`, `+N` multi-PR, and split rows.
- On **coarse pointers (mobile)**, `status-rail` SHALL include a fixed `10px` (`w-2.5`) unread slot between the PR-glyph slot and the rightmost `12px` `›` chevron holding `data-testid="row-unread-dot"` when `isUnread` is true (empty when read), so all mobile unread dots align vertically regardless of PR count.

- **GIVEN** two unselected desktop sidebar rows where Row 1 has `prNumber: 42` + 2 extra open PRs (`+2`) and `unread: true`, and Row 2 has no PR and `unread: true`
- **WHEN** both rows render
- **THEN** both render `[data-testid="row-unread-dot"]` inside the fixed rightmost `right-0 w-3` slot, Row 1's `[data-testid="row-pr-glyph"]` and `[data-testid="row-pr-more"]` sit at `right-3`, and both titles carry bold primary text

- **GIVEN** a coarse-pointer mobile sidebar row with `unread: true`
- **WHEN** the row renders
- **THEN** `[data-testid="status-rail"]` contains `[data-testid="row-unread-dot"]` inside its fixed slot before the `›` chevron, and selecting the row clears `row-unread-dot` without changing the icon's execution badge

#### R5: Aligned Unread Indicator on Workspace Session Tiles & Downstream Callers
`SessionTiles` in `app/frontend/src/components/session-tiles/session-tiles.tsx` SHALL migrate its execution summary counting from `status` to `execution`, resolve unread per non-ghost window tile, pass `unread={isUnread}` into `StatusDot`, bold unread tile titles, and render an aligned fixed `12px` rightmost unread slot (`data-testid="tile-unread-dot"`) to the right of `fabStage` and `tile-pr-glyph`. `deriveRoleBoardStats` in `app/frontend/src/lib/builtin-boards.ts` and `app/frontend/tests/e2e/_codex-hook-replay.ts` SHALL migrate cleanly to the two-tier `execution` contract.

- **GIVEN** a Workspace session tile with an unread failed Codex tab
- **WHEN** `SessionTiles` renders the expanded group
- **THEN** the group summary counts `1 failed`, the tile shows the red LED `×` on `StatusDot`, bold tab title, and `[data-testid="tile-unread-dot"]` in the rightmost aligned slot

### Specs, Study & Verification

#### R6: Spec Alignment, Finalized Wiki Study & Test Coverage
`docs/specs/status-pyramid.md` SHALL document the two-tier Execution (4×4 LED dot-matrix) and Attention (R1 rightmost aligned green unread rail + bold title) channel model. The finalized interactive design study SHALL be saved at `docs/wiki/status-two-tier-studies.html` and indexed in `docs/specs/index.md`. Unit and e2e helper tests across all affected modules SHALL verify the new contract with zero failures.

- **GIVEN** the updated implementation and specs
- **WHEN** `just test-frontend` and `cd app/frontend && npx tsc --noEmit` run
- **THEN** all unit tests and type checks pass cleanly

### Design Decisions

#### Two-Tier Visual Separation (Execution on Icon, Attention on Row)
**Decision**: Keep `StatusDot` dedicated to Execution (`working`, `waiting`, `failed`, `idle`, `unknown`) via a unified 4×4 circular LED dot-matrix badge, and place Attention (`unread`) on list rows via a fixed rightmost green dot column (R1) plus bold title.
**Why**: Eliminates occlusion of `unread` by `failed`/`working`/`waiting`, keeps the 14px CLI icon uncluttered, gives color-blind users both shape/motion (Execution) and typography (Attention), and locks every green dot onto one vertical rail irrespective of 0/1/`+N` PRs.
**Rejected**: Dual-corner pips inside `StatusDot` (cramped on dense 14px glyphs like Copilot/Codex); left-of-PR reserved 34px gutter (wastes horizontal width on non-PR rows); colored ring around icon (inflates 15px slot to 19px).
*Introduced by*: 261215-7yn4-two-tier-status-icons-matrix-rail

#### Unified 4×4 (12-px) Circular LED Dot-Matrix Vocabulary
**Decision**: Render `working` (Blue W3 clockwise sweep), `waiting` (Yellow Y4 pulsing `!` over dim matrix, matrix only with no `.rk-waiting-halo`), and `failed` (Red F1 static 5-dot `×` cross inside 4-dot dim rim) in one shared `10.5px` SVG badge family, and dim the CLI icon (`opacity-45`) for `unknown`.
**Why**: Pure CSS opacity keyframes give zero-JS-timer live motion for active work, a distinct radial/glyph pulse for waiting without oversized outer halos, a static unmistakable `×` for halted failures, and crisp 2.5px pitch legibility at 1× scale.
**Rejected**: Static blue dot (indistinguishable from static states); 5×5 21-px lattice (finer dot pitch loses contrast on 1× displays); keeping `.rk-waiting-halo` on `StatusDot` (redundant visual noise once the matrix itself pulses `!`).
*Introduced by*: 261215-7yn4-two-tier-status-icons-matrix-rail

## Tasks

### Phase 1: Core Model & Styles

- [x] T001 Refactor `app/frontend/src/components/pr-status-model.ts` (`ExecutionStatus`, two-tier `StatusDotState`, `EXECUTION_COLOR`) and `app/frontend/src/components/status-dot-label.ts` (`dotLabel` composing execution + unread) <!-- R1, R2 -->
- [x] T002 Implement the unified 4×4 circular LED dot-matrix Execution badges (`working` W3 blue sweep, `waiting` Y4 yellow pulsing `!` matrix-only, `failed` F1 red static `×`, `unknown` dimmed icon) in `app/frontend/src/components/status-dot.tsx` and keyframes/reduced-motion rules in `app/frontend/src/globals.css` <!-- R3 -->

### Phase 2: List-Row Unread Rail & Callers

- [x] T003 Wire R1 rightmost aligned green unread rail + bold title on desktop and mobile coarse `status-rail` (with shifted PR / `+N` / split offsets and single-pass `unread` resolution) in `app/frontend/src/components/sidebar/window-row.tsx` <!-- R4 -->
- [x] T004 Update `app/frontend/src/components/session-tiles/session-tiles.tsx` (R1 tile unread slot + bold title + `execution` counts), `app/frontend/src/lib/builtin-boards.ts` (`execution`), and `app/frontend/tests/e2e/_codex-hook-replay.ts` (`status-matrix`) <!-- R5 -->

### Phase 3: Tests, Specs & Design Study

- [x] T005 Update unit tests (`pr-status-model.test.ts`, `status-dot.test.tsx`, `signal-color-tokens.test.ts`, `window-row.test.tsx`, `session-tiles.test.tsx` if present), update `docs/specs/status-pyramid.md` & `docs/specs/index.md`, archive finalized study at `docs/wiki/status-two-tier-studies.html`, and verify `tsc` + `just test-frontend` <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `statusDotState` returns independent `execution` (`working`/`waiting`/`failed`/`idle`/`unknown`) and `unread` (`boolean`), and `EXECUTION_COLOR` maps active execution states to `text-signal-*` tokens
- [x] A-002 R2: `dotLabel` composes `<cli> — <execution>[<duration>][, unread]` without losing execution when unread is true
- [x] A-003 R3: `StatusDot` renders the 4×4 circular LED dot-matrix badge (`status-matrix`) for `working` (blue W3 sweep), `waiting` (yellow Y4 pulsing `!`, no `rk-waiting-halo`), and `failed` (red F1 static `×`), dims the CLI icon for `unknown`, renders no badge for `idle`/`unknown`, and stops animations under `prefers-reduced-motion`
- [x] A-004 R4: Desktop `WindowRow` renders R1 fixed rightmost `12px` unread slot (`row-unread-dot`) + bold title with PR/`+N`/split shifted cleanly left; coarse mobile `status-rail` renders the aligned unread slot before `›`
- [x] A-005 R5: `SessionTiles`, `builtin-boards.ts`, and `_codex-hook-replay.ts` consume the two-tier `execution` contract and `SessionTiles` renders aligned `tile-unread-dot` + bold title

### Behavioral Correctness

- [x] A-006 R1: `failed + unread`, `working + unread`, and `waiting + unread` render both the icon Execution matrix AND the row green unread dot simultaneously; clicking/selecting clears only `unread` while leaving Execution intact
- [x] A-007 R3: `.rk-waiting-halo` remains functional in `globals.css` for `boards-section.tsx` (`FleetStrip`) while absent from `StatusDot`

### Scenario Coverage

- [x] A-008 R6: `pr-status-model.test.ts`, `status-dot.test.tsx`, `signal-color-tokens.test.ts`, `window-row.test.tsx`, and the full frontend suite (`just test-frontend`) + `tsc --noEmit` pass with zero failures

### Edge Cases & Error Handling

- [x] A-009 R4: Ghost windows never render `row-unread-dot` or `tile-unread-dot`; 0-PR, 1-PR, `+N` multi-PR, and `◫N` split rows keep `row-unread-dot` aligned at the identical right edge without overlapping hover actions

### Code Quality

- [x] A-010 Pattern consistency: New SVG badge helpers, CSS custom properties, and test IDs follow existing component and Tailwind conventions with zero raw hex values outside `globals.css` token definitions
- [x] A-011 No unnecessary duplication: Unread state is resolved once per row in `WindowRow` and passed explicitly to `StatusDot`, reusing `tab-unread.ts` and `pr-status-model.ts`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change replaces the flat StatusDot pip in place and preserves `.rk-waiting-halo` for `boards-section.tsx` (`FleetStrip`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | 5 tasks total → LIGHT lane (≤ 5 tasks) | Plan covers 5 cohesive tasks across model/styles, list-row surfaces, callers, and tests/docs | S:95 R:95 A:95 D:95 |
| 2 | Confident | Define `EXECUTION_COLOR` using Tailwind `text-signal-*` classes with `fill="currentColor"` on SVG dots | Automatically inherits dark/light `--color-signal-*` tokens and passes `signal-color-tokens.test.ts` with zero hardcoded hex | S:88 R:95 A:96 D:92 |

2 assumptions (1 certain, 1 confident, 0 tentative).
