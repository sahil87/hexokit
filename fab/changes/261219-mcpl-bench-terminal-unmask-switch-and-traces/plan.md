# Plan: Bench Terminal — Unmask Switch Latency, Outlier Traces & Board WS Metrics (P2-B1)

**Change**: 261219-mcpl-bench-terminal-unmask-switch-and-traces
**Intake**: `intake.md`

## Requirements

### Benchmark Harness: Switch Latency Unmasking & Reliability

#### R1: Reduced-motion in-page switch latency measurement
The `switch` workload in `app/frontend/tests/bench/terminal-bench.spec.ts` SHALL emulate `reducedMotion: "reduce"` before switch warm-up and trials (leaving `echo`, `flood`, and `board` contexts at their existing motion settings), stamp `t0` in-page (`performance.now()`) immediately on sidebar row click dispatch, and compute trial latency against the in-page `performance.now()` returned when the target marker appears in `window.__rkTerminals[targetTermWindowId].buffer.active`. It SHALL preserve `.rk-window-switch-mask` `mask_rate` tracking and all target glyph assertions (`BENCH_SW_A`, `BENCH_SW_B`, `BENCH_CS_1`, `BENCH_CS_2`, `BENCH_ISO_A`, `BENCH_ISO_B`).

- **GIVEN** the `switch` workload runs against the isolated `just bench-terminal` rig on localhost (`--relay legacy`)
- **WHEN** `runSidebarSwitchTrial` clicks a sidebar window row and waits for the target marker in `window.__rkTerminals[targetTermWindowId].buffer.active`
- **THEN** `document.startViewTransition()` does not pay the ~180 ms slide animation and Playwright IPC/actionability overhead is excluded from the measured duration
- **AND** `switch_same_session_ms.p50` drops out of the ~375 ms floor into sub-50 ms data-plane numbers while `mask_rate` and target glyph assertions remain intact

#### R2: Reliable same-session switch warm-up (line-650 timeout fix)
The `switch` workload MUST NOT time out during same-session warm-up `B → A` (`runSidebarSwitchTrial(page, swA, swA, "BENCH_SW_A")`) waiting for `BENCH_SW_A` in `@1` under localhost legacy, WAN legacy, or WAN mux, while preserving the target glyph assertion without weakening it.

- **GIVEN** the `switch` workload navigates to `swA`, verifies `BENCH_SW_A`, switches to `swB`, and verifies `BENCH_SW_B`
- **WHEN** it switches back to `swA` via the sidebar row and waits for `BENCH_SW_A` in `@1`'s xterm buffer
- **THEN** the switch completes cleanly within `READY_TIMEOUT` and the full 20-trial `same-session`, `cross-session`, and `isolated` workloads complete and emit valid percentiles

### Benchmark Harness: Outlier Diagnostics & Board Scaling Metrics

#### R3: Automatic outlier (>500 ms) `/ws/terminals` CDP frame traces
During the `switch` workload, `app/frontend/tests/bench/terminal-bench.spec.ts` SHALL capture a rolling window of the last 30 sent and received `/ws/terminals` CDP frames (`Network.webSocketCreated`, `Network.webSocketFrameSent`, `Network.webSocketFrameReceived`) with timestamps relative to trial start (`t0`). Whenever any timed switch trial exceeds `500 ms`, it SHALL print a concise single-line frame timeline to stdout and record a structured outlier entry under `outliers[]` in the browser metrics JSON; `scripts/bench-terminal-report.mjs` SHALL preserve `outliers` under `metrics.outliers` in Schema v1 JSON when present.

- **GIVEN** a switch trial (`same_session`, `cross_session`, or `isolated`) takes longer than `500 ms`
- **WHEN** the trial completes
- **THEN** a concise timeline (`+<ms>ms send/recv <op|data(NB)>`) is printed to stdout and appended to `metrics.outliers[]` in the saved Schema v1 JSON
- **AND** when no switch trial exceeds `500 ms`, `metrics.outliers` is omitted from Schema v1 JSON

#### R4: Board scaling settle/sample window and WS traffic metrics
The `board` workload in `app/frontend/tests/bench/terminal-bench.spec.ts` SHALL use `BOARD_SETTLE_MS = 2_000` and `BOARD_CPU_SAMPLE_MS = 4_000` and record `ws_msg_per_sec` and `ws_kb_per_sec` (derived from CDP `/ws/terminals` frame count and byte deltas over the sample window) on every `board_scale` entry. `scripts/bench-terminal-report.mjs` SHALL emit `Board <N>p WS (msg/s)` and `Board <N>p WS (KB/s)` rows in `renderMarkdownReport` (rendering `—` gracefully when absent on older snapshots), covered by unit tests in `scripts/bench-terminal-report.test.mjs`.

- **GIVEN** `just bench-terminal --only board` runs across `[1, 4, 9, 16]` panes
- **WHEN** each pane-count board finishes painting
- **THEN** it settles for `2_000 ms`, samples CPU and `/ws/terminals` frames for `4_000 ms`, records `ws_msg_per_sec` and `ws_kb_per_sec` in `board_scale[]`, and `renderMarkdownReport` renders both rows in single-run and Before/After delta tables without breaking older JSON snapshots

### Verification & Branch Isolation

#### R5: Isolated verification on `hexokit-perf`
Verification SHALL run `just setup` in the worktree first, isolate all test/demo/benchmark subprocesses with an ephemeral `TMUX_TMPDIR` (`unset TMUX TMUX_PANE; export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"`), pass `node --test scripts/bench-terminal-report.test.mjs`, `just lint`, `just test-backend`, and `just bench-terminal --only switch,board --relay legacy`, and leave `main`, `shllai/tmux`, release tags, and `RK_TERMINAL_MUX` default untouched.

- **GIVEN** a fresh worktree targeting `hexokit-perf`
- **WHEN** the verification commands run inside an isolated `TMUX_TMPDIR` subshell
- **THEN** all unit, lint, backend, and `switch,board` benchmark runs pass cleanly and produce an unmasked localhost baseline (`switch_same_session_ms.p50 < 50 ms`)

### Non-Goals

- Implementing `P2-TM1` (`shllai/tmux` R1/R2 fixes and 60 Hz pacing), `P2-H1` (Go/frontend R1/R2 fixes), or `P2-H2` (streaming zstd) — deferred to subsequent waves.
- Changing `RK_TERMINAL_MUX` default (`legacy`), tagging/promoting releases (`hk8` already exists), or merging into `main` — held for Gate G2.

### Design Decisions

#### Scope `reducedMotion: "reduce"` to the `switch` workload rather than globally in `playwright.bench.config.ts`
**Decision**: Call `await page.emulateMedia({ reducedMotion: "reduce" })` inside the `switch` workload (while keeping `playwright.bench.config.ts` `reducedMotion: "no-preference"` for `echo`, `flood`, and `board`).
**Why**: Removes the ~180 ms View Transition slide floor from switch measurements while keeping `echo`, `flood`, and `board` workloads byte-comparable to Phase 1 baselines.
**Rejected**: Setting `reducedMotion: "reduce"` globally in `playwright.bench.config.ts` (would alter animation/rendering conditions on `board` and `flood` compared to prior baselines).
*Introduced by*: 261219-mcpl-bench-terminal-unmask-switch-and-traces

#### Serve production Vite bundle (`vite preview`) in `RK_E2E_LANE=bench` with opt-in `VITE_RK_TEST_TERMINALS=1`
**Decision**: For `RK_E2E_LANE=bench` only, `scripts/test-e2e.sh` builds a production frontend bundle into `$E2E_STATE_HOME/dist` with `VITE_RK_TEST_TERMINALS=1` and serves it via `vite preview` (sharing `vite.config.ts`'s `devProxy`), while `terminal-client.tsx` exposes `window.__rkTerminals` when `import.meta.env.DEV || import.meta.env.VITE_RK_TEST_TERMINALS === "1"`. Normal production `just build` leaves `VITE_RK_TEST_TERMINALS` unset so `__rkTerminals` is still dead-code-eliminated.
**Why**: CDP CPU profiling revealed that React 19 dev mode (`pnpm dev` + `react_jsx-dev-runtime` `jsxDEV` + `<StrictMode>`) imposed a 240–350 ms synchronous main-thread long task on every sidebar route navigation, keeping `switch_same_session_ms` pinned at ~235–281 ms even after disabling View Transitions. Serving the production bundle unmasked true data-plane switch latency (`~50 ms` same-session, `~66 ms` cross-session, `~168 ms` isolated on localhost legacy).
**Rejected**: Keeping `pnpm dev` for the bench lane (masks data-plane latency behind a ~250 ms dev-only React floor); exposing `window.__rkTerminals` unconditionally in production builds (leaks live terminal handles into shipped binaries).
*Introduced by*: 261219-mcpl-bench-terminal-unmask-switch-and-traces

#### Prevent premature stale-snapshot confirmation in `switch-overlay.ts` on rapid `A → B → A` switches
**Decision**: Pass `initialSnapshotToken` and `previousUrlWindowId` into `startOverlay()` so `onSnapshot()` refuses to confirm against the same pre-click snapshot token held at click time and keeps a verified overlay when an in-flight SSE snapshot from the prior switch reports `previousUrlWindowId`.
**Why**: Rapid alternating switches (`A → B → A`, starting at `terminal-bench.spec.ts:649-650`) clicked back to `A` before `B`'s SSE snapshot arrived; `onSnapshot()` saw stale `activeWindow === A` and immediately destroyed the overlay, allowing `B`'s delayed SSE snapshot to bounce the URL back to `B` and drop `window.__rkTerminals["@1"]` (causing the line-650 timeout and ~2.6 s isolated stalls).
**Rejected**: Adding arbitrary sleeps between trials in `terminal-bench.spec.ts` (hides a real rapid-click URL-bounce bug and slows the benchmark without fixing the root cause).
*Introduced by*: 261219-mcpl-bench-terminal-unmask-switch-and-traces

## Tasks

### Phase 1: Setup & Diagnosis

- [x] T001 Run `just setup` in the worktree (if needed), reproduce and root-cause the `terminal-bench.spec.ts:650` switch warm-up timeout (`BENCH_SW_A` in `@1` on `B → A`), and fix it in `app/frontend/tests/bench/terminal-bench.spec.ts` (or confirmed root-cause file) while preserving all target glyph assertions <!-- R2 -->

### Phase 2: Core Implementation

- [x] T002 Update `app/frontend/tests/bench/terminal-bench.spec.ts` (and `app/frontend/tests/e2e/_perf.ts` if needed) to emulate `reducedMotion: "reduce"` for the `switch` workload and measure switch trials strictly in-page (`performance.now()` on click dispatch → `waitForMarkerInTerminal`) while keeping `mask_rate` tracking and target glyph assertions intact <!-- R1 -->
- [x] T003 Add CDP `/ws/terminals` WebSocket frame capture (ring buffer of last 30 sent/received frames, JSON control op & binary byte-length decoding, relative timestamps) and automatic `>500 ms` outlier stdout logging + `outliers[]` JSON recording to `app/frontend/tests/bench/terminal-bench.spec.ts` <!-- R3 -->
- [x] T004 Update `board` scaling instrumentation in `app/frontend/tests/bench/terminal-bench.spec.ts` (`BOARD_SETTLE_MS = 2_000`, `BOARD_CPU_SAMPLE_MS = 4_000`, `ws_msg_per_sec` and `ws_kb_per_sec` per `board_scale` entry), update `scripts/bench-terminal-report.mjs` (`outliers` passthrough in `buildSchemaV1` and `Board <N>p WS (msg/s)` / `Board <N>p WS (KB/s)` rows in `renderMarkdownReport`), and add unit test coverage in `scripts/bench-terminal-report.test.mjs` <!-- R3, R4 -->

### Phase 3: Verification

- [x] T005 Run P2-B1 verification (`node --test scripts/bench-terminal-report.test.mjs`, `just lint`, `just test-backend`, and `just bench-terminal --only switch,board --relay legacy` in an isolated `TMUX_TMPDIR` subshell) and confirm clean unmasked localhost `switch_same_session_ms` (< 50 ms) and populated `board_scale` WS metrics <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `switch` workload emulates `reducedMotion: "reduce"` and computes trial latency using in-page `performance.now()` timestamps from sidebar row click dispatch to `targetMarker` appearing in `window.__rkTerminals[targetTermWindowId].buffer.active`, preserving `mask_rate` and target glyph assertions
- [x] A-002 R2: `switch` workload same-session warm-up `B → A` (`BENCH_SW_A` in `@1`) succeeds reliably without timing out and without weakening the target glyph assertion
- [x] A-003 R3: Switch trials capture the last 30 `/ws/terminals` sent/received CDP frames; any trial `> 500 ms` prints a concise timeline to stdout and records an entry in `metrics.outliers[]` preserved by `scripts/bench-terminal-report.mjs`
- [x] A-004 R4: `board_scale` uses `BOARD_SETTLE_MS = 2_000` and `BOARD_CPU_SAMPLE_MS = 4_000`, records `ws_msg_per_sec` and `ws_kb_per_sec` per board size, and `scripts/bench-terminal-report.mjs` renders both rows in single-run and comparison Markdown tables

### Behavioral Correctness

- [x] A-005 R1: Localhost `just bench-terminal --only switch,board --relay legacy` reports unmasked `switch_same_session_ms.p50` well below the ~375 ms View-Transition floor (< 50 ms)
- [x] A-006 R4: `scripts/bench-terminal-report.mjs` renders `—` gracefully for `Board <N>p WS (msg/s)` and `Board <N>p WS (KB/s)` when comparing against older Schema v1 JSON snapshots lacking those fields

### Scenario Coverage

- [x] A-007 R3, R4: `node --test scripts/bench-terminal-report.test.mjs` passes with tests covering `outliers[]` Schema v1 passthrough and `board_scale` `ws_msg_per_sec` / `ws_kb_per_sec` rendering and deltas
- [x] A-008 R5: `just lint`, `just test-backend`, and `just bench-terminal --only switch,board --relay legacy` (in an isolated `TMUX_TMPDIR` subshell) all exit 0

### Edge Cases & Error Handling

- [x] A-009 R3: CDP frame decoding handles both JSON text frames (including malformed/non-JSON text safely) and base64 binary frames (including short <4 B payloads) without throwing during switch trials, and omits `metrics.outliers` when no trial exceeds `500 ms`

### Code Quality

- [x] A-010 Pattern consistency: New code follows surrounding TypeScript and Node ESM naming, typing, and rounding conventions (type narrowing over unnecessary `as` casts, named constants for thresholds/limits, no comment narration)
- [x] A-011 No unnecessary duplication: Reuses existing `attachBenchCdp` / CDP WebSocket counting and `roundTo` / `formatNum` / `formatDelta` helpers rather than duplicating them
- [x] A-012 Branch & release isolation: Diff touches only `hexokit` files for P2-B1 (no changes to `RK_TERMINAL_MUX` default, no release/tag scripts, base branch `hexokit-perf`)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new benchmark diagnostics and fixes a switch-overlay race without making existing code redundant

## Deferred Findings

- should-fix — `app/frontend/tests/bench/terminal-bench.spec.ts:571` — `decodeWsFrame` checks `rec.window` instead of `rec.windowId`, which mismatches the `/ws/terminals` control wire schema (`app/frontend/src/lib/relay-mux.ts:655,678`, `app/backend/api/terminals_ws.go:144,170`) and omits the window ID from `open`/`switch` outlier frame summaries (e.g., `open(iso)#35` instead of `open(@8,iso)#35`).
- should-fix — `app/frontend/src/lib/switch-overlay.ts:110-118` — `onSnapshot` suppresses confirmation whenever `snapshot.token === overlay.initialSnapshotToken`, even when `overlay.previousActiveWindowId !== overlay.windowId` (such as cross-session switches into an already-active window or navigating from `/$server` to the active window), leaving the overlay armed until the 5 s deadline or next unrelated snapshot; gating the check on `overlay.previousActiveWindowId === overlay.windowId` preserves the rapid `A -> B -> A` fix without holding a 5 s overlay on normal cross-session/overview switches.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope `reducedMotion: "reduce"` to the `switch` workload via `page.emulateMedia({ reducedMotion: "reduce" })` rather than globally in `playwright.bench.config.ts` | Removes View Transition overhead from switch while preserving exact comparability of `echo`, `flood`, and `board` baselines | S:85 R:90 A:90 D:80 |
| 2 | Certain | Store outlier timelines under `metrics.outliers` (omitted when empty) and keep `Board <N>p WS (msg/s)` / `Board <N>p WS (KB/s)` backward-compatible with older Schema v1 JSON snapshots | Matches `buildSchemaV1` `knownKeys` and `collectMetricRows` null-safe formatting in `scripts/bench-terminal-report.mjs` | S:80 R:90 A:85 D:75 |
| 3 | Confident | Only record timed trials (not warm-up trials) in `metrics.outliers[]` and stdout outlier traces, while keeping the CDP ring buffer active across all switch trials | Prevents warm-up initialization noise from polluting `outliers[]`, while still tracing every measured switch trial > 500 ms | S:75 R:85 A:80 D:75 |

3 assumptions (2 certain, 1 confident, 0 tentative).
