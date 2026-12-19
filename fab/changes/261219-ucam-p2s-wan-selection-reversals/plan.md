# Plan: P2S WAN — Prevent Stale Tab Selection & Stream Reversals

**Change**: 261219-ucam-p2s-wan-selection-reversals
**Intake**: `intake.md`

## Requirements

### Selection & Stream Ownership: Prevent Stale Reversals

#### R1: Empirical Reproduction & First-Incorrect-Decision Identification Before Fix
Before changing production code, the investigation SHALL reproduce the multi-second WAN selection/stream reversal (`@7 → @8 → @7` on isolated/borrowed tiles and/or same-session reversals under delayed/reordered selection confirmations) using `p2s-measure`'s `--trace-switch` instrumentation with the pinned experimental tmux binary (`b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf`, verified `stream-mux-paced` on a throwaway server) inside isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells, identify the exact first incorrect decision across router writeback (`app/frontend/src/app.tsx`), switch overlay (`app/frontend/src/lib/switch-overlay.ts`), SSE state snapshots, reused `TerminalClient` instances, and isolated-tile ownership (`app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`, `app/backend/api/terminals_ws.go`), and save Before timeline evidence under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`.

- **GIVEN** the fresh `hexokit-perf` worktree after `just setup` and the pinned experimental tmux binary built from `b2eb1b7504f97863175de261dd8ead21b8380305` in a clean temporary directory
- **WHEN** WAN switch traces (`--wan --trace-switch`) and/or controlled delayed/reordered confirmation reproductions are executed
- **THEN** the first incorrect decision causing stale selection rollback or `@7 → @8 → @7` stream churn is documented with concrete stage timestamps before editing production code
- **AND** the Before raw JSON, logs, and timeline are saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/` without modifying `/home/ubuntu/code/shllai/tmux`.

#### R2: Delayed or Reordered Confirmations Cannot Roll Back Newer User Selections
The frontend selection, overlay, URL writeback, and terminal/isolated-tile stream lifecycle SHALL prevent delayed or reordered `selectWindow` POST responses and SSE state snapshots from rolling back a newer user selection or closing/reversing the target terminal stream — covering both borrowed/isolated (`@N/tty`) tiles and same-session navigation.

- **GIVEN** a user switches tabs (same-session, cross-session, or tabs containing borrowed `@N/tty` isolated tiles), including rapid `A → B → A` or `A → B → C` sequences under high RTT (100 ms WAN)
- **WHEN** a delayed SSE snapshot or out-of-order `selectWindow` confirmation carrying an older active window arrives before, during, or after the newer switch's POST settles
- **THEN** the URL route, active selection overlay, and primary/borrowed `TerminalClient` streams SHALL NOT bounce back to the superseded tab or close and reopen the target stream
- **AND** the target tab's real terminal marker paints cleanly without a multi-second reversal stall.

#### R3: Preserve Legitimate External Tmux Changes, History, Reconnect, and Defaults
Preventing stale rollbacks MUST preserve all existing legitimate navigation and transport contracts:
1. Genuine external tmux window changes (e.g., `tmux select-window`, `xk riff`, another viewer) without a superseding local switch still update the URL, heading, sidebar selection, and Compose target via SSE writeback.
2. Browser Back/Forward history traversal aligns tmux to the traversed route with its existing grace-mask behavior.
3. WebSocket/SSE close and reconnect recovery, closed/killed tab redirects, and same-session stream rides (reusing mounted xterm + stream without unnecessary teardown) continue to function without stuck overlays, stuck masks, or orphaned streams/panes.
4. Default relay and encoding settings (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`) remain unchanged.

- **GIVEN** a viewer settled on a tab with no superseding in-flight user switch
- **WHEN** tmux externally selects another window, OR the user navigates Back/Forward in browser history, OR the `/ws/state` or `/ws/terminals` socket closes and reconnects
- **THEN** the UI follows the external tmux selection, aligns cleanly on history traversal, and recovers cleanly on close/reconnect without stuck overlays or leaked streams.

#### R4: Deterministic Regression Test Suite
Deterministic unit and/or integration tests (preserving real terminal marker assertions) SHALL be added to cover:
1. Stale and reordered SSE snapshots and `selectWindow` POST responses.
2. Rapid `A → B → A` switching.
3. Home plus borrowed (`@N/tty` isolated) tiles.
4. Same-session switching under delayed/reordered snapshots.
5. Genuine external tmux window changes, history navigation, and close/reconnect behavior.

- **GIVEN** the repository test suite executed via `just` recipes inside an isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshell
- **WHEN** `just lint`, `just test-backend`, `just test-frontend`, affected `just test-e2e`, and `just build` run
- **THEN** all new deterministic regression tests and existing test suites pass without weakening assertions or skipping slow trials.

#### R5: WAN Verification & Durable Evidence Under `results/p2s-wan/`
Repeated WAN switch benchmarks (`--wan`, 100 ms RTT / 20 Mbit/s port-scoped loopback shaping, qdisc checked before and after each run, degraded runs rejected as WAN evidence, one timing workload at a time) SHALL be executed with the pinned experimental tmux binary (`--tmux-bin <abs-path>`) across `--relay legacy --enc none`, `--relay mux --enc none`, and `--relay mux --enc zstd`, collecting **at least 100 isolated switches across fresh runs** for `--relay mux --enc zstd`. Every stall over 500 ms SHALL be reported and every stall over 1 s SHALL be investigated. Raw JSON, logs, commands, revision manifest, and Before/After timelines SHALL be saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`.

- **GIVEN** the verified fix on `hexokit-perf` and the pinned experimental tmux binary
- **WHEN** serial WAN benchmark runs execute for `legacy/none`, `mux/none`, and `mux/zstd` (≥100 isolated switches across fresh runs for `mux/zstd`)
- **THEN** loopback shaping is verified before/during/after each run, every stall >500 ms is reported, any stall >1 s is investigated, and all raw JSON, logs, commands, revision manifest, and Before/After timelines are saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`.

### Non-Goals

- Implementing `p2s-local`, `p2s-render`, or `p2s-review` (Sections 3–5 of the stabilization plan) — strictly out of scope.
- Flipping `RK_TERMINAL_MUX` or `RK_TERMINAL_ENC` defaults, tagging, releasing, bumping versions, or promoting to `main` — G2 stays human-owned.
- Modifying `/home/ubuntu/code/shllai/tmux` — if a tmux change were ever required, document a minimal reproducer for a paired follow-up at G2.

## Tasks

### Phase 1: Setup & Empirical Reproduction

- [x] T001 Run `just setup`, build pinned experimental tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305` in a clean temporary directory, verify `stream-mux-paced` on a throwaway server, reproduce the `@7 → @8 → @7` borrowed-tile and same-session WAN reversals via `--trace-switch` inside an isolated subshell, save Before evidence under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`, and pinpoint the first incorrect decision across `app/frontend/src/lib/switch-overlay.ts`, `app/frontend/src/app.tsx`, `app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`, and `app/backend/api/terminals_ws.go` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Implement the root-cause fix in the identified frontend/backend selection, overlay, writeback, and/or stream-ownership modules (`app/frontend/src/lib/switch-overlay.ts`, `app/frontend/src/app.tsx`, `app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`, and/or `app/backend/api/*` as dictated by T001) so delayed or reordered confirmations cannot roll back a newer user selection for borrowed tiles or same-session navigation while preserving external tmux changes, history navigation, close/reconnect, and defaults <!-- R2, R3 -->

### Phase 3: Regression Tests & Verification Gates

- [x] T003 Add deterministic regression tests (unit tests in `app/frontend/src/lib/switch-overlay.test.ts`, `app/frontend/src/app.test.tsx`, `app/frontend/src/components/terminal-client.test.tsx`, `app/frontend/src/lib/relay-mux.test.ts`, and/or Playwright e2e tests in `app/frontend/tests/e2e/` preserving real marker assertions) covering stale/reordered events, rapid `A → B → A`, home + borrowed tiles, same-session switching, and genuine external tmux changes <!-- R4 -->
- [x] T004 Run verification gates (`just lint`, `just test-backend`, `just test-frontend`, affected `just test-e2e`, `just build`) inside isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells and fix any regressions <!-- R3, R4 -->

### Phase 4: WAN Verification & Durable Evidence

- [x] T005 Run serial WAN switch benchmarks (`--wan --tmux-bin <abs-path>`) for `legacy/none`, `mux/none`, and `mux/zstd` (collecting ≥100 isolated switches across fresh runs for `mux/zstd`), verify loopback qdisc before/after each run, report every stall >500 ms and investigate any >1 s, and save raw JSON, logs, commands, revision manifest, and Before/After timelines under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Before reproduction trace and timeline are captured under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/` with the first incorrect decision explicitly identified prior to code changes
- [x] A-002 R2: Delayed or reordered selection confirmations / SSE snapshots cannot roll back a newer user selection or trigger `@7 → @8 → @7` stream churn on borrowed/isolated tiles or same-session switches
- [x] A-003 R3: Legitimate external tmux changes, browser Back/Forward history navigation, close/reconnect recovery, same-session stream rides, and default `legacy`/`zstd` settings remain preserved
- [x] A-004 R4: Deterministic regression tests cover stale/reordered events, rapid `A → B → A`, home + borrowed tiles, same-session navigation, and genuine external tmux changes while preserving real terminal marker assertions
- [x] A-005 R5: WAN verification runs complete cleanly (verified non-degraded 100 ms / 20 Mbit/s qdisc before/after) for `legacy/none`, `mux/none`, and `mux/zstd` with ≥100 isolated switches across fresh runs for `mux/zstd`, reporting all >500 ms stalls, investigating all >1 s stalls, and saving raw JSON, logs, commands, revision manifest, and Before/After timelines under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/`

### Behavioral Correctness

- [x] A-006 R2: Rapid `A → B → A` and borrowed-tile switches settle directly on the user's latest target without closing and reopening the target stream due to stale intermediate snapshots
- [x] A-007 R3: When no superseding local switch is in flight, an external tmux `select-window` still updates the URL, heading, sidebar selection, and Compose target via SSE writeback

### Scenario Coverage

- [x] A-008 R4: `just lint`, `just test-backend`, `just test-frontend`, affected `just test-e2e`, and `just build` pass inside isolated subshells

### Edge Cases & Error Handling

- [x] A-009 R3: Close/reconnect (WebSocket drop, SSE reconnect, closed/killed window) leaves no stuck switch overlays, stuck waiting masks, or orphaned tmux attach panes/streams
- [x] A-010 R5: No assertions, thresholds, or slow-trial checks were weakened or skipped; `/home/ubuntu/code/shllai/tmux` was not modified

### Code Quality

- [x] A-011 Pattern consistency: New and modified code follows surrounding TypeScript/React/Go conventions (type narrowing over `as` casts, focused helpers, no comment narration)
- [x] A-012 No unnecessary duplication: Existing switch-overlay, relay-mux, and test helpers are extended/reused rather than duplicated
- [x] A-013 Verification gates: Backend Go tests, frontend TypeScript `tsc --noEmit`, unit tests, and production build all succeed cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/app.tsx:3797` (`crossGroupHistory`) — subsumed by `(!!historyOrigin && historyOrigin.windowId !== windowParam)` in the mount-time alignment effect at `app/frontend/src/app.tsx:3824-3828`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Five-task plan (≤ 5 tasks → light lane) executing T001 reproduction before T002 fix, T003 regression tests, T004 verification gates, and T005 WAN evidence collection. | Matches Section 2's strict diagnose-before-code sequence and keeps the change focused. | S:95 R:95 A:95 D:95 |
| 2 | Confident | Target files in T002/T003 will be narrowed to the exact modules implicated by T001's empirical trace (expected in `switch-overlay.ts`, `app.tsx`, `surface-layout.tsx`, `terminal-client.tsx`, `relay-mux.ts`, and/or `app/backend/api/*`). | Plan explicitly instructs identifying the first incorrect decision before editing code. | S:80 R:85 A:80 D:75 |

2 assumptions (1 certain, 1 confident, 0 tentative).
