# Intake: Bench Terminal — Unmask Switch Latency, Outlier Traces & Board WS Metrics (P2-B1)

**Change**: 261219-mcpl-bench-terminal-unmask-switch-and-traces
**Created**: 2026-12-19

## Origin

Initiated via `/fab-new` (one-shot brief) executing **only P2-B1** from `/home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md` (grounded in the Phase 1 audit in `/home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1-stream-mux-findings.md`), targeting `hexokit-perf` only.

> Execute only P2-B1 from /home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md including the verification in its brief. Use /home/ubuntu/code/shllai for both repositories in place of /home/sahil/code/shllai. Target hexokit-perf only. Do not tag, release or promote anything. hk8 already exists. Leave promotion and any changes to the default relay for human review at G2. Run just setup in the fresh worktree before testing. For test, demo and benchmark subprocesses only, isolate tmux sockets from the host. In a subshell unset TMUX and TMUX_PANE and export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)" before running the brief’s commands. Keep normal operator and agent sessions outside that subshell. Preflight on b790ce2fa with locally built hk7 timed out at terminal-bench.spec.ts:650 waiting for BENCH_SW_A in @1 on same-session warm-up B to A. Seen in localhost legacy, WAN legacy and WAN mux. Resolve this as part of the switch timing work so the workload can collect a real baseline. Preserve the target glyph assertion. See /home/ubuntu/.cache/hexokit/perf-handoff.sNeOcQTz/local.log, legacy.log, mux.log and wan2.log. The two window-switch demos and WAN mux Board workload passed.

## Why

Phase 1 (`stream-mux`) proved the substrate works (zero attach processes, zero PTY FDs, −66% daemon CPU on floods, −72% idle echo p99), but three concrete harness gaps currently block Phase 1B/2 regression fixes (`P2-TM1`, `P2-H1`, `P2-H2`) on `hexokit-perf`:

1. **A ~350 ms View-Transition & Playwright floor masks real tab-switch latency.**
   `app/frontend/playwright.bench.config.ts` runs with `contextOptions: { reducedMotion: "no-preference" }`, and `runSidebarSwitchTrial` starts its timer in Node before Playwright's `row.click()` actionability/stability checks. Every switch trial therefore pays ~180 ms of `document.startViewTransition()` slide animation + DOM snapshot capture + Playwright IPC overhead, making `same-session`, `cross-session`, `legacy`, and `mux` all read ~372–377 ms on localhost and hiding the true data-plane latency difference.
2. **The `switch` workload currently fails in preflight on `b790ce2fa` before collecting any baseline.**
   Across localhost legacy (`local.log`), WAN legacy (`legacy.log`), and WAN mux (`mux.log`, `wan2.log`) under `/home/ubuntu/.cache/hexokit/perf-handoff.sNeOcQTz/`, `workload: switch` timed out at `app/frontend/tests/bench/terminal-bench.spec.ts:650` (`runSidebarSwitchTrial(page, swA, swA, "BENCH_SW_A")`, the same-session warm-up `B → A`), waiting for marker `BENCH_SW_A` in `@1` (while `window-switch` demos and WAN mux `board` passed). Backend access logs show `POST /api/windows/@1/select` and `POST /api/windows/@2/select`, followed by no second `POST /api/windows/@1/select` before the 10 s `waitForMarkerInTerminal` timeout. Without resolving this failure while preserving the target glyph assertion, no real `switch` baseline can be collected.
3. **Tail stalls (R1) and multi-pane board WS churn (R2) lack per-trial observability.**
   - WAN `Switch isolated` p95/p99 spiked to ~3148 ms on `stream-mux` (+451%), yet `terminal-bench.spec.ts` records only aggregate percentiles with no WebSocket frame timeline for slow trials.
   - `board_scale` currently settles for only `1_000 ms` and samples CPU for `2_000 ms` without recording per-board `/ws/terminals` `msg/s` or `KB/s`, leaving startup-burst jitter and micro-frame churn invisible in `board_scale` reports.

## What Changes

### 1. Unmask Switch Latency (`app/frontend/tests/bench/terminal-bench.spec.ts`, `app/frontend/playwright.bench.config.ts`)

- Emulate reduced motion for the `switch` workload (`await page.emulateMedia({ reducedMotion: "reduce" })` before switch warm-up and trials) so `document.startViewTransition()` skips the ~180 ms slide animation and snapshot capture while leaving `echo`, `flood`, and `board` contexts unchanged.
- Measure each switch trial **in-page** from click dispatch to buffer paint:
  - Locate the target sidebar row button (`nav[aria-label='Groups'] [data-window-id="${targetRowWindowId}"]`), assert visibility first, then stamp `t0 = performance.now()` inside the browser immediately before triggering the click (e.g. via `page.evaluate` dispatching `.click()` on the resolved row button after stamping `window.__rkSwitchStart = performance.now()`, or a capture-phase click listener recording `performance.now()` on the click event).
  - Stop the clock at the exact in-page `performance.now()` returned by `waitForMarkerInTerminal(page, targetTermWindowId, targetMarker, READY_TIMEOUT)` when `targetMarker` enters `window.__rkTerminals[targetTermWindowId].buffer.active`.
  - Compute trial duration as `tEnd - tStart` using the two in-page `performance.now()` timestamps, removing Playwright actionability checks and Node↔Browser IPC from the latency distribution.
- Preserve `mask_rate` tracking (observing `.rk-window-switch-mask` via `MutationObserver` during each trial and waiting for `.rk-window-switch-mask` count to return to `0` before the next trial).
- Preserve the target glyph assertions (`BENCH_SW_A`, `BENCH_SW_B`, `BENCH_CS_1`, `BENCH_CS_2`, `BENCH_ISO_A`, `BENCH_ISO_B` in `window.__rkTerminals[targetTermWindowId].buffer.active`) without weakening them.

### 2. Diagnose & Resolve the `terminal-bench.spec.ts:650` Switch Warm-Up Timeout

- Reproduce and root-cause the timeout on `b790ce2fa` at `terminal-bench.spec.ts:650` (`runSidebarSwitchTrial(page, swA, swA, "BENCH_SW_A")` during same-session warm-up `B → A`), referencing the preflight logs in `/home/ubuntu/.cache/hexokit/perf-handoff.sNeOcQTz/{local,legacy,mux,wan2}.log`.
- Investigate why the click on `@1` after switching `@1 → @2` failed to trigger `POST /api/windows/@1/select` / paint `BENCH_SW_A` in `@1` (e.g. hover flyout / pointer interception, stale/wrong button inside `[data-window-id]`, View-Transition / mask race, or xterm/RelayMux switch behavior).
- Apply the clean root-cause fix while obeying Constitution § Test Integrity (fix test harness/selector/timing bugs in the bench spec; only touch production code if an actual production bug is proven; never weaken or bypass the target glyph assertion).

### 3. Automatic Outlier (>500 ms) `/ws/terminals` Frame Trace Diagnostics (`app/frontend/tests/bench/terminal-bench.spec.ts`, `scripts/bench-terminal-report.mjs`, `scripts/bench-terminal-report.test.mjs`)

- Attach CDP `Network` frame listeners (`Network.webSocketCreated`, `Network.webSocketFrameSent`, `Network.webSocketFrameReceived`) during the `switch` workload, filtering to `/ws/terminals` sockets and maintaining a ring buffer of the last **30** frames per trial.
- Decode each captured frame into a concise timeline entry:
  - Text frames (opcode 1): parse JSON control message (`op`, optional `id`/`stream_id`, e.g. `open`, `switch`, `close`, `opened`, `closed`, `resize`).
  - Binary frames (opcode 2): decode base64 byte length and optional 4-byte big-endian `stream_id` prefix (`[u32 BE streamId][payload]`), formatting as `data(<bytes>B)`.
  - Compute `rel_ms` relative to the trial's start timestamp (`t0`).
- Whenever any timed switch trial (`same_session`, `cross_session`, or `isolated`) exceeds **`500 ms`**:
  1. Print a concise timeline to stdout, e.g.:
     `[bench outlier] switch_isolated trial=4 target=@8 duration=2612.4ms: +0ms send open, +102ms recv opened, +2510ms recv data(1420B)`
  2. Append a structured record to `collectedMetrics.outliers`:
     ```ts
     interface SwitchOutlierFrame {
       rel_ms: number;
       dir: "send" | "recv";
       kind: string;
       bytes?: number;
       stream_id?: number;
       summary: string;
     }

     interface SwitchOutlier {
       workload: "switch_same_session" | "switch_cross_session" | "switch_isolated";
       trial: number;
       target_window_id: string;
       duration_ms: number;
       frames: SwitchOutlierFrame[];
     }
     ```
- Update `scripts/bench-terminal-report.mjs` (`buildSchemaV1`) so `outliers` is preserved under `metrics.outliers` in Schema v1 JSON when present (omitted when absent/empty so existing outlier-free snapshots stay clean).

### 4. Improve Board Scaling Instrumentation (`app/frontend/tests/bench/terminal-bench.spec.ts`, `scripts/bench-terminal-report.mjs`, `scripts/bench-terminal-report.test.mjs`)

- Increase board timing constants in `app/frontend/tests/bench/terminal-bench.spec.ts`:
  - `BOARD_SETTLE_MS`: `1_000` → `2_000`
  - `BOARD_CPU_SAMPLE_MS`: `2_000` → `4_000`
- Extend `BoardScaleEntry` with per-board WebSocket traffic rates computed from `attachBenchCdp`'s `cpuStart` → `cpuEnd` `wsFrames` and `wsBytes` deltas over `cpuWallSec`:
  - `ws_msg_per_sec`: `roundTo((cpuEnd.wsFrames - cpuStart.wsFrames) / cpuWallSec, 1)`
  - `ws_kb_per_sec`: `roundTo((cpuEnd.wsBytes - cpuStart.wsBytes) / 1024 / cpuWallSec, 1)`
- Update `scripts/bench-terminal-report.mjs` (`collectMetricRows` under `board_scale`) to add:
  - `Board <N>p WS (msg/s)` (1 decimal)
  - `Board <N>p WS (KB/s)` (1 decimal)
  rendering `—` gracefully when comparing against older Schema v1 JSON files that do not have `ws_msg_per_sec` / `ws_kb_per_sec`.
- Update `scripts/bench-terminal-report.test.mjs` to cover the new `board_scale` WS metrics (single-run, `--compare` with deltas, and missing-field fallback) and `outliers[]` preservation in `buildSchemaV1`.

### 5. Verification & Operational Constraints

- **Repo & branch discipline:**
  - Target `hexokit-perf` only in `/home/ubuntu/code/shllai/hexokit` (never `main`, never `/home/ubuntu/code/shllai/tmux`).
  - Do NOT tag, release, or promote anything (`hk8` already exists).
  - Do NOT change `RK_TERMINAL_MUX`'s default (`legacy`); promotion and default changes wait for human review at Gate G2.
- **Worktree bootstrap & tmux socket isolation:**
  - Run `just setup` in the fresh worktree before running tests or benchmarks.
  - For all test, demo, and benchmark subprocesses only, isolate tmux sockets from the host inside a subshell:
    ```bash
    (
      unset TMUX TMUX_PANE
      export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"
      trap 'rm -rf "$TMUX_TMPDIR"' EXIT
      # run verification command here
    )
    ```
    Keep normal operator and agent sessions outside that subshell.
- **Required verification commands:**
  1. `node --test scripts/bench-terminal-report.test.mjs`
  2. `just lint`
  3. `just test-backend` (in isolated `TMUX_TMPDIR` subshell)
  4. `just bench-terminal --only switch,board --relay legacy` (in isolated `TMUX_TMPDIR` subshell) — confirm:
     - `workload: switch` completes cleanly with zero timeout at line 650,
     - localhost `switch_same_session_ms` drops out of the ~375 ms View-Transition floor into real sub-50 ms data-plane numbers,
     - `board_scale` reports `ws_msg_per_sec` and `ws_kb_per_sec` with 2 s settle / 4 s sample windows.
  5. Save and record the clean unmasked baseline (and embed the `### Terminal Benchmark` Markdown table in the PR body targeting `hexokit-perf`).

## Affected Memory

- `hexokit/architecture/testing`: (modify) Update `§ Terminal Benchmark Harness — just bench-terminal` with `reducedMotion: "reduce"` + in-page switch timing, `>500 ms` outlier `/ws/terminals` CDP frame tracing (`outliers[]`), `BOARD_SETTLE_MS` (2 s) / `BOARD_CPU_SAMPLE_MS` (4 s), and `board_scale` `ws_msg_per_sec` / `ws_kb_per_sec` fields and report rows.

## Impact

- `app/frontend/playwright.bench.config.ts` (bench Playwright configuration if adjusted)
- `app/frontend/tests/bench/terminal-bench.spec.ts` (`switch` workload timing, line-650 timeout fix, CDP WS frame ring buffer + >500 ms outlier tracing, `board_scale` settle/sample windows + WS `msg/s` & `KB/s`)
- `app/frontend/tests/e2e/_perf.ts` (only if shared timing helper extensions are needed for in-page switch timing)
- `scripts/bench-terminal-report.mjs` (`outliers` passthrough in `buildSchemaV1`; `ws_msg_per_sec` and `ws_kb_per_sec` rows in `renderMarkdownReport`)
- `scripts/bench-terminal-report.test.mjs` (unit tests for new report rows, backward compatibility, and `outliers[]` Schema v1 passthrough)
- Any production file ONLY if root-causing the `terminal-bench.spec.ts:650` timeout uncovers a genuine product bug (none expected a priori since `window-switch` demos passed)
- Excluded from `just test` and CI (bench suite is on-demand via `just bench-terminal`); report unit tests run via `node --test scripts/bench-terminal-report.test.mjs`.

## Open Questions

None — all scope, target branch, metrics, thresholds, verification commands, and operational constraints are explicitly specified in P2-B1 and the user prompt.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Target `hexokit-perf` only; do not touch `main`, `shllai/tmux`, release tags (`hk8`), or `RK_TERMINAL_MUX` default (`legacy`) | Explicitly mandated by user prompt and plan § Decisions Already Taken | S:95 R:95 A:95 D:95 |
| 2 | Certain | Run `just setup` first and wrap all test, demo, and benchmark subprocesses in a subshell with `unset TMUX TMUX_PANE` and a fresh `TMUX_TMPDIR` | Explicitly specified in user prompt to isolate host tmux sessions | S:95 R:95 A:95 D:95 |
| 3 | Certain | Preserve target glyph assertions (`BENCH_SW_A` etc. in `window.__rkTerminals[id].buffer.active`) when resolving the `terminal-bench.spec.ts:650` warm-up timeout | Explicitly required by user prompt and Constitution § Test Integrity | S:95 R:95 A:90 D:90 |
| 4 | Certain | Apply `reducedMotion: "reduce"` to the `switch` workload via `page.emulateMedia({ reducedMotion: "reduce" })` before switch trials so `echo`, `flood`, and `board` contexts stay unchanged | Brief explicitly offers `page.emulateMedia({ reducedMotion: "reduce" })` before switch trials; keeps non-switch baselines directly comparable | S:85 R:90 A:90 D:80 |
| 5 | Certain | Store outlier timelines under `metrics.outliers` in Schema v1 JSON (only when non-empty) and emit `Board <N>p WS (msg/s)` / `Board <N>p WS (KB/s)` rows with `—` fallback for older JSON snapshots | Matches `buildSchemaV1`'s `knownKeys` structure and `collectMetricRows`'s backward-compatible rendering pattern in `scripts/bench-terminal-report.mjs` | S:80 R:90 A:85 D:75 |
| 6 | Confident | Capture the last 30 `/ws/terminals` CDP frames per switch trial (decoding JSON text `op`/`id` and binary `[u32 BE streamId][payload]` lengths) purely inside the Playwright bench harness without modifying wire protocol | Matches `relay-mux.ts` wire format and keeps outlier diagnostics zero-overhead outside the bench suite | S:75 R:85 A:80 D:70 |

6 assumptions (5 certain, 1 confident, 0 tentative, 0 unresolved).
