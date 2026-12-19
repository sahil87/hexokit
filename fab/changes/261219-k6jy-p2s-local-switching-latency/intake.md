# Intake: P2S Local — Profile & Reduce Local Cross-Session Switching Latency

**Change**: 261219-k6jy-p2s-local-switching-latency
**Created**: 2026-12-19

## Origin

> Execute only section 3 (p2s-local) of /home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md. Profile and reduce local cross-session click-to-glyph latency without weakening target checks or echo behavior. Read the common operator contract first. Work in the fresh HexoKit worktree based on hexokit-perf, run just setup, and target hexokit-perf only. Use the pinned experimental tmux build in the plan. For tests, demos and benchmarks only, unset TMUX and TMUX_PANE and set a fresh private TMUX_TMPDIR in a subshell. Save evidence under /home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/. Preserve defaults. Do not queue other work, tag, release or promote. G2 stays human-owned.

One-shot invocation of `/fab-new` executing strictly **Section 3 (`p2s-local — local switching latency`)** of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` (committed verbatim at `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`) on the `hexokit-perf` experimental stabilization branch, stacked on merged `p2s-wan` (`8db54cf0f`, PR #1491) and `p2s-measure` (`17eb96afe`, PR #1490). Sections 4–5 (`p2s-render`, `p2s-review`) are out of scope for this change.

## Why

The G2 exit criterion for local cross-session switching (`fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md` § Target Outcomes, reiterated in `plan.md` § 5) requires:

- **Local cross-session**: `p50 < 15 ms` and **strictly faster** than uncompressed legacy (`--relay legacy --enc none`) at `p50`, `p95`, and `p99`.
- **Local idle echo**: `p50 ≤ 21 ms` and `p99 ≤ 40 ms` (must not regress).

Current localhost measurements on `hexokit-perf` are far above the 15 ms target:
- In H2 reference runs, local cross-session `p50` was **63.7 ms** (legacy) vs **64.3 ms** (mux+zstd).
- In `p2s-measure` localhost runs (`results/p2s-measure/local-legacy-none.json` vs `local-mux-zstd.json`), `switch_cross_session_ms` measured **73.0 / 90.6 / 93.2 ms** (`legacy/none`) vs **66.8 / 77.2 / 79.8 ms** (`mux/zstd`).
- Sample correlated switch trace (`results/p2s-measure/trace-sample.json`, `sample_cross_session`, `mux/zstd`, total `63.8 ms`) shows why:
  - `+0.0 ms → +20.6 ms` (**~20.6 ms**): UI click → `select_post_start` → router/React commit → `stream_switch_send`
  - `+21.3 ms → +23.5 ms` (**~2.2 ms**): Go backend + tmux `OP_SWITCH` → `backend_stream_first_data` (1084 B)
  - `+23.5 ms → +40.7 ms` (**~17.2 ms**): backend send → browser `first_matching_data` (transit / proxy / main-thread scheduling gap)
  - `+40.7 ms → +48.0 ms` (**~7.3 ms**): `TerminalClient` `handleInbound` deferring the 1084 B initial switch paint onto `requestAnimationFrame(flushToTerminal)` (`flushMode: "coalesced"`) because `1084 > IMMEDIATE_WRITE_MAX_BYTES`
  - `+48.0 ms → +50.6 ms` (**~2.6 ms**): xterm parsing (`xterm_write_start` → `xterm_write_complete`)
  - `+50.6 ms → +65.3 ms` (**~14.7 ms**): waiting for the next animation frame (`first_raf_observed` / harness rAF buffer poll)

Without profiling all five buckets systematically on the current `p2s-wan`-merged HEAD (`8db54cf0f`) and prioritizing the measured dominant cost(s), we cannot know how much of the ~65 ms latency is avoidable software overhead (UI scheduling, write coalescing, proxy/WS flush, backend/tmux work, terminal parsing) vs. the irreducible 60 Hz animation-frame quantization floor of the harness's `requestAnimationFrame` observation loop.

## What Changes

### 1. Environment Setup & Baseline Profiling (Before Any Production Changes)

Follow the Operator Contract in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`:
- Run `just setup` in this fresh `hexokit-perf` worktree before testing.
- Build the pinned experimental `tmux` binary from commit `b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf` using a clean temporary checkout or `git archive` of `/home/ubuntu/code/shllai/tmux` (never modify `/home/ubuntu/code/shllai/tmux`), run `sh autogen.sh && ./configure && make -j4`, verify `stream-mux-paced` on a throwaway private server (`#{hexokit_features}`), and pass the absolute binary path via `--tmux-bin`.
- Execute every test, demo, and benchmark command inside an isolated subshell with `unset TMUX TMUX_PANE` and `export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"` via the repository's `just` recipes. Never target live sessions or a live daemon. Run one timing workload at a time (no concurrent builds or tests).

Profile local cross-session switching end-to-end from click to confirmed target glyph on current HEAD (`8db54cf0f`) using `just bench-terminal --tmux-bin <abs-binary> --only switch,echo --trace-switch` across `legacy/none` and `mux/zstd` (plus `mux/none` as needed to isolate zstd cost), and deeper browser/backend profiling where trace gaps appear (e.g., Chromium Performance/CDP trace or fine-grained stage timestamps for the `click → stream_switch_send` and `backend_stream_first_data → first_matching_data` gaps).

Produce an explicit quantitative breakdown across all five required cost buckets:
1. **UI scheduling** (`click` → router update → React commit / effect scheduling → `stream_switch_send` / `stream_open_send`, plus any main-thread long tasks during route transition blocking WebSocket `onmessage` delivery).
2. **Backend work** (`terminals_ws.go` `switchStream` / `attachMuxStream` / `pumpMux`, `selectWindow` POST contention, zstd encode/flush, WS write coalescing/buffering).
3. **tmux** (`internal/tmuxmux` `Switch`/`Open` round-trip, `stream-mux.c` flush/pacing on switch initial paint — note: if a tmux change is ever required, do NOT touch `/home/ubuntu/code/shllai/tmux`; document the reproducer and flag a scoped paired follow-up at G2).
4. **Transit** (loopback socket + Vite dev proxy vs direct backend WS hops + browser IO-to-main-thread dispatch).
5. **Terminal parsing & write scheduling** (`first_matching_data` → `xterm_write_start` immediate vs rAF-coalesced flush → `xterm_write_complete` → `first_raf_observed`).

Save all baseline JSON, trace logs, and profile breakdown under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`.

### 2. Targeted Latency Reduction (Prioritized by Measured Dominant Cost)

Optimize strictly the measured dominant cost(s) identified in profiling — no speculative rewrites. Candidate surfaces to evaluate based on empirical measurements (apply only what profiling confirms moves the needle safely):

- **UI / Switch Dispatch Scheduling (`app/frontend/src/app.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`)**:
  - Eliminate unnecessary React render/effect/router deferral between user click and sending the `switch` control frame on `/ws/terminals` (e.g., dispatching or pre-staging the in-place `switchWindow` / stream transition as early as the verified user click / route intent allows, without racing or reintroducing stale-selection reversals fixed in `p2s-wan`).
  - Reduce main-thread blocking work during tab switch commits (sidebar/chrome re-renders or layout thrashing that stalls the browser from processing the returning WS `opened` + `data` frames).
- **Terminal First-Paint Write Scheduling (`app/frontend/src/components/terminal-client.tsx`)**:
  - Evaluate why initial switch paint frames (typically 600–2000 B) hit `binaryBuffers.push(chunk); scheduleFlush()` (`requestAnimationFrame(flushToTerminal)`) instead of writing immediately upon receipt on the first frame after an open/switch/deferred-reset, while strictly preserving adaptive coalescing during ongoing floods/TUI redraws and zero-delay small interactive echoes.
- **Backend / Relay / Proxy Hot Path (`app/backend/api/terminals_ws.go`, `app/backend/internal/tmuxmux/`, `app/backend/api/windows.go`)**:
  - Eliminate any redundant synchronous tmux round-trips, lock contention, or unnecessary write-flush delays on the `switchStream` → first-data hot path if profiling shows meaningful backend/transit cost.
  - Ensure `selectWindow` POST and `/ws/terminals` `switch` do not serialize unnecessarily on the same tmux control pipe or stall first paint.

### 3. Strict Invariants to Preserve

Every optimization MUST preserve:
1. **First-paint correctness**: deferred reset/clear semantics remain atomic (no stale previous-window glyph bleed, no blank flash, no missed screen redraw); the real target-marker assertion in `terminal-bench.spec.ts` is NEVER weakened.
2. **Credit accounting**: `internal/tmuxmux` stream credits (`OP_CREDIT`) remain balanced across rapid switches, closes, and floods with zero stalls or leaks.
3. **Input ordering**: keystrokes, paste data, and resize frames sent around a switch boundary stay strictly ordered and routed to the intended target stream (never leaking input across windows).
4. **Stock tmux fallback**: `--relay legacy` and stock tmux (without `stream-mux` / `stream-mux-paced`) continue to work cleanly with zero regressions.
5. **All switching & echo behaviors**:
   - Same-session switching (including reused `TerminalClient` ride and `p2s-wan` stale-snapshot protection)
   - Borrowed-window (`isolate: true`, `@N/tty`) switching and ownership
   - Keyboard navigation (`Alt+Arrow` / `Cmd+1..9` / `Cmd+K` / palette / history Back & Forward)
   - Idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms` locally)
   - Echo during floods (`echo_under_flood_ms`) — interactive echo priority MUST NOT regress.
6. **Defaults & governance**: keep `RK_TERMINAL_MUX=legacy` and `RK_TERMINAL_ENC=zstd` defaults unchanged; keep switch tracing opt-in (`false` by default); do not change thresholds, skip slow trials, or retry until green; G2 stays human-owned.

### 4. Side-by-Side Click-to-Buffer vs Animation-Frame Reporting & Frame-Interval Analysis

Per Section 3 of `plan.md`:
- Report **click-to-buffer** (`write_complete_ms` — exact time from click to `xterm_write_complete` / target marker committed in `buffer.active`) and **animation-frame** (`switch_cross_session_ms` — click to first `requestAnimationFrame` observing the target glyph in `buffer.active`) measurements **side by side** in the results summary and PR body (and ensure `bench-terminal-report.mjs` / `terminal-bench.spec.ts` cleanly surface both without altering or replacing the existing primary G2 metric).
- Explicitly state which measure the original G2 verdict uses:
  - The original G2 verdict (`26-12-19-phase1b-fixes-and-phase2-plan.md` § Target Outcomes and `plan.md` § 5) evaluates **`switch_cross_session_ms`** — the `requestAnimationFrame`-polled click-to-target-glyph metric (`p50 < 15 ms` and strictly faster than `legacy/none` at `p50`, `p95`, `p99`).
- Quantify the animation-frame interval constraint empirically (e.g., at 60 Hz, a single rAF wait adds `0–16.67 ms`, median `~8.3 ms` uniformly distributed relative to vsync, plus any `raf_wait_ms` distribution observed in traces). If the rAF quantization interval constrains reaching `< 15 ms` on the animation-frame metric even when click-to-buffer is well below 15 ms, document the exact measured numbers honestly and **leave any decision to adjust the G2 gate strictly to the human reviewer**.

### 5. Verification, Regression Tests & Durable Evidence

- Add/update deterministic unit and/or Playwright regression tests covering the optimized switching path, first-paint correctness, credit accounting, input ordering, same-session/borrowed-window/keyboard navigation, and stock-tmux fallback.
- Run project verification gates inside the isolated `TMUX_TMPDIR` subshell: `just lint`, `just test-backend-race`, `just test-frontend`, targeted/full e2e (`window-switch-*`, keyboard navigation, borrowed tiles, connection budget, echo), and `just build`.
- Run paired localhost benchmarks (`--tmux-bin <pinned-binary> --only switch,echo`, plus `--trace-switch` runs for side-by-side click-to-buffer vs rAF breakdown) for:
  - `--relay legacy --enc none` (baseline)
  - `--relay mux --enc none`
  - `--relay mux --enc zstd` (candidate)
  and also verify `echo_under_flood` (run `--only switch,echo,flood` or `echo` + `flood` as appropriate) and stock-tmux / legacy fallback.
- Record desktop/mobile demo evidence with `just demo` if user-visible UI switching behavior changes (per Constitution § PR Evidence), or document honestly if unchanged.
- Save all raw JSON, trace artifacts, profiling breakdowns, logs, executed commands, and a revision manifest (full HexoKit HEAD SHA, dirty state, pinned tmux commit, binary SHA-256, features) under:
  `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`
  (retaining prior runs including failures; excluding private terminal contents).
- Report any missed targets or constraints honestly as review findings.

## Affected Memory

- `hexokit/ui/terminal`: (modify) Document any changes to `TerminalClient` first-paint write scheduling / `RelayMux` switch dispatch latency path and preserved first-paint / input-ordering / echo invariants.
- `hexokit/ui/routes-and-shell`: (modify) *(if touched by UI scheduling optimization)* Document any updated click-to-switch dispatch timing or route-transition scheduling while preserving `p2s-wan` stale-selection guards and keyboard navigation.
- `hexokit/tmux-sessions`: (modify) *(if backend/mux hot path is modified)* Document any `terminals_ws.go` / `internal/tmuxmux` switch fast-path or credit/ordering invariants.
- `hexokit/architecture/testing`: (modify) *(if benchmark reporting is extended for side-by-side click-to-buffer vs rAF output)* Document any additive side-by-side switch latency reporting in `bench-terminal`.

## Impact

- **Frontend switching & terminal**: `app/frontend/src/app.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/components/surface-layout.tsx`, `app/frontend/src/components/sidebar.tsx`, `app/frontend/src/lib/relay-mux.ts`, `app/frontend/src/lib/switch-overlay.ts`, and colocated `*.test.ts(x)`.
- **Backend relay & mux (if implicated by profile)**: `app/backend/api/terminals_ws.go`, `app/backend/api/windows.go`, `app/backend/internal/tmuxmux/`, and colocated `*_test.go`.
- **Benchmarks & reporting (additive side-by-side reporting only, never weakening checks)**: `app/frontend/tests/bench/terminal-bench.spec.ts`, `scripts/bench-terminal-report.mjs`, `scripts/bench-terminal-report.test.mjs`.
- **Durable evidence (outside git)**: `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`.
- **Explicit non-impacts**: Production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off) unchanged; `/home/ubuntu/code/shllai/tmux` untouched; no tags, releases, version bumps, pins, promotions, or queueing of other work (`p2s-render`, `p2s-review`); G2 remains human-owned.

## Open Questions

- None blocking intake — the exact dominant local cross-session latency cost(s) and whether 60 Hz animation-frame quantization constrains the `< 15 ms` G2 rAF target will be measured empirically on HEAD (`8db54cf0f`) at the start of `apply` before choosing code changes.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Execute strictly Section 3 (`p2s-local`) of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`, targeting `hexokit-perf` only, preserving defaults (`legacy` relay / `zstd` enc) and leaving G2 human-owned. | Explicitly specified in the user prompt and operator contract. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Profile cross-session switching across all five required buckets (UI scheduling, backend work, tmux, transit, terminal parsing) on current `hexokit-perf` HEAD before changing production code, and prioritize the measured dominant cost. | Explicitly mandated by Section 3 of the plan. | S:95 R:95 A:90 D:95 |
| 3 | Certain | Build pinned experimental tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305` from a clean temporary checkout/archive without modifying `/home/ubuntu/code/shllai/tmux`, verify `stream-mux-paced` on a throwaway server, and pass it via `--tmux-bin` inside isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells for tests/demos/benchmarks only. | Explicitly mandated by the operator contract and user prompt. | S:95 R:95 A:95 D:95 |
| 4 | Certain | Report click-to-buffer (`write_complete_ms`) and animation-frame (`switch_cross_session_ms`) latencies side by side, explicitly state that the original G2 verdict uses the animation-frame-polled click-to-target-glyph metric (`p50 < 15 ms`, strictly faster than legacy at p50/p95/p99), and quantify any frame-interval constraint without altering the G2 gate. | Directly verified in `terminal-bench.spec.ts` and mandated by Section 3 of the plan. | S:95 R:95 A:95 D:95 |
| 5 | Certain | Preserve first-paint correctness, credit accounting, input ordering, stock tmux fallback, same-session/borrowed-window/keyboard navigation, idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`), and echo-under-flood behavior, and never weaken target marker checks or skip slow trials. | Explicitly mandated by Section 3 and the operator contract. | S:95 R:95 A:95 D:95 |
| 6 | Confident | Scope optimizations strictly to the confirmed dominant bottleneck(s) (expected among UI click-to-switch dispatch/render scheduling, `TerminalClient` initial-switch-frame coalescing vs immediate write, transit/proxy main-thread delay, or backend `switchStream` hot path) based on empirical traces during apply. | Prior `p2s-measure` sample trace (`trace-sample.json`) already shows ~20 ms UI dispatch, ~17 ms transit/main-thread gap, ~7 ms rAF write coalescing, and ~15 ms rAF wait vs ~2 ms backend+tmux; exact edits await fresh post-`p2s-wan` profiling. | S:75 R:80 A:75 D:70 |
| 7 | Certain | Save all raw JSON, trace artifacts, profiling breakdowns, logs, executed commands, and revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/` (retaining prior runs, excluding private terminal contents); if a tmux-side fix is required, do not edit `/home/ubuntu/code/shllai/tmux` and instead document the reproducer for G2. | Explicitly mandated by the operator contract and user prompt. | S:95 R:95 A:95 D:95 |

7 assumptions (6 certain, 1 confident, 0 tentative, 0 unresolved).
