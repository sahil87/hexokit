# Intake: P2S Render — Profile & Reduce Board Paint, Renderer CPU, and TUI Redraw Regressions

**Change**: 261219-dsoo-p2s-render-board-tui-regressions
**Created**: 2026-12-19

## Origin

> Execute only section 4 (p2s-render) of /home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md. Investigate and reduce Board paint time and renderer CPU regressions and TUI redraw costs. Read the common operator contract first. Work in the fresh HexoKit worktree based on hexokit-perf, run just setup, and target hexokit-perf only. Use the pinned experimental tmux build in the plan. For tests, demos and benchmarks only, unset TMUX and TMUX_PANE and set a fresh private TMUX_TMPDIR in a subshell. Save evidence under /home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/. Preserve defaults. Do not queue other work, tag, release or promote. G2 stays human-owned.

One-shot invocation of `/fab-new` executing strictly **Section 4 (`p2s-render — Board and TUI regressions`)** of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` (committed at `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`) on the `hexokit-perf` experimental stabilization branch, stacked on merged `p2s-local` (`d03d77c2c`, PR #1493), `p2s-wan` (`8db54cf0f`, PR #1491), and `p2s-measure` (`17eb96afe`, PR #1490). Section 5 (`p2s-review`) is out of scope for this change.

## Why

The G2 exit criteria (`fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md` § Target Outcomes, reiterated in `plan.md` § 5) require the full candidate (`D: --relay mux --enc zstd`) against the uncompressed baseline (`A: --relay legacy --enc none`) to achieve:

- **Board**: **CPU and paint time ≤ A at each of 4, 9, and 16 panes** locally and on WAN, with **zero attach children (`attach_procs == 0`) and zero PTY FDs (`pty_fds == 0`)**.
- **5 s TUI**: **At least 5× fewer WS bytes** and **lower renderer CPU** on both networks.
- **20 MB flood** (must not regress): **At least 5× fewer WS bytes**, faster completion, and daemon CPU ≤ 20% on both networks.
- **Local idle echo** (must not regress): `p50 ≤ 21 ms` and `p99 ≤ 40 ms`.

Prior H2 diagnostic runs (`reference/p2h2-{local,wan}-{legacy,mux}.json` on pre-commit `8b14f3cbb`, before `p2s-measure`/`p2s-wan`/`p2s-local`) showed clear Board and TUI regressions on `mux/zstd` relative to `legacy/none` even while bandwidth dropped sharply:

- **Local Board scaling (`p2h2-local-legacy.json` vs `p2h2-local-mux.json`)**:
  - 1 pane (control): `paint_all_ms` `1000.9` vs `1018.3` ms; `renderer_cpu_pct` `3.5%` vs `4.0%`
  - 4 panes: `paint_all_ms` `1400.3` vs `1470.1` ms; `renderer_cpu_pct` `1.7%` vs `1.5%`
  - 9 panes: `paint_all_ms` `2155.2` vs `2217.3` ms; **`renderer_cpu_pct` rose from `1.7%` to `3.2%`**
  - 16 panes: `paint_all_ms` `3046.1` vs `2529.5` ms; **`renderer_cpu_pct` rose from `2.0%` to `2.7%`**
- **WAN Board scaling (`p2h2-wan-legacy.json` vs `p2h2-wan-mux.json`, 100 ms RTT / 20 Mbit/s)**:
  - 1 pane (control): `paint_all_ms` `1536.7` vs `1560.6` ms; `renderer_cpu_pct` `1.2%` vs `1.5%`
  - 4 panes: `paint_all_ms` `2017.3` vs `1840.8` ms; `renderer_cpu_pct` `2.2%` vs `1.7%`
  - 9 panes: **`paint_all_ms` rose from `2230.9` to `2799.5` ms (+568.6 ms)**; **`renderer_cpu_pct` rose from `1.7%` to `3.0%`**
  - 16 panes: **`paint_all_ms` rose from `2613.3` to `2932.5` ms (+319.2 ms)**; `renderer_cpu_pct` `8.2%` vs `3.5%`
- **5 s 60 fps TUI redraw (`flood_tui_5s`)**:
  - Local: WS bytes dropped **12.0×** (`618.5 KB` → `51.5 KB`), yet **`renderer_cpu_pct` rose from `19.0%` to `19.3%`**, `main_thread_pct` rose from `94.8%` to `99.5%`, `long_tasks` rose from `68` to `74`, and `raf_p99_ms` rose from `83.40` to `87.88 ms`.
  - WAN: WS bytes dropped **11.5×** (`625.5 KB` → `54.3 KB`), yet **`renderer_cpu_pct` rose from `19.7%` to `20.2%`**, `main_thread_pct` rose from `98.0%` to `99.4%`, and `raf_p99_ms` rose from `86.82` to `121.85 ms`.

Without isolating which specific subsystem(s) drive these regressions on current `hexokit-perf` HEAD (`d03d77c2c`) — zstd decode (`fzstd` per-frame allocations / main-thread CPU), backend frame pacing / compression / `OP_OPEN` serialization across N board streams, `TerminalClient` xterm writes and WebGL/canvas rendering, React re-renders during board mount/settle/activity, or redundant initial/resizing paints — we risk either missing the G2 Board and TUI criteria or introducing speculative rewrites that fail to address the true bottleneck.

## What Changes

### 1. Environment Setup & Reproducible Baseline Profiling (Before Any Production Changes)

Follow the Operator Contract in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`:
- Run `just setup` in this fresh `hexokit-perf` worktree before running any test or benchmark.
- Build the pinned experimental `tmux` binary from commit `b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf` from a clean temporary checkout or `git archive` of `/home/ubuntu/code/shllai/tmux` (never modify `/home/ubuntu/code/shllai/tmux`), run `sh autogen.sh && ./configure && make -j4`, verify `stream-mux-paced` on a throwaway private server (`#{hexokit_features}`), and pass the absolute binary path via `--tmux-bin`. Record the binary SHA-256 and features in the revision manifest.
- Execute every test, demo, and benchmark command inside an isolated subshell with `unset TMUX TMUX_PANE` and `export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"` via the repository's `just` recipes. Never target live sessions or a live daemon. Run one timing workload at a time, free of concurrent builds or tests.
- Check loopback qdisc (`tc qdisc show dev lo`) before and after every WAN run; use the rig's port-scoped 100 ms RTT / 20 Mbit/s shaping (`--wan`), reject degraded runs as WAN evidence, and leave foreign shaping alone.

Profile on current `hexokit-perf` HEAD (`d03d77c2c`) across:
- **Board scaling**: **4, 9, and 16 panes (with 1 pane as control)** on both localhost and WAN (`--wan`), comparing **`legacy/none`** (A), **`mux/none`** (C — isolates relay/mux effects from zstd), and **`mux/zstd`** (D — full candidate), plus **`legacy/zstd`** (B) where helpful to isolate encoding effects cleanly.
- **Idle vs active panes separately**:
  - **Idle board panes** (matching the existing `board_scale` steady-state sample after paint-all + settle).
  - **Active board panes** (e.g., panes producing periodic/TUI redraw output while mounted on a board) so steady-state idle overhead (timers, WebGL/DOM paint loops, React/SSE churn, keepalives) is separated from active decode + terminal-write + paint overhead.
- **5 s 60 fps TUI redraws (`flood_tui_5s`)** on both localhost and WAN across `legacy/none`, `mux/none`, and `mux/zstd` (and `legacy/zstd` if needed to separate encoding cost from mux pacing).

Measure and record all required signals:
- **Time to all correct paints** (`paint_all_ms` — preserving the real per-pane marker assertions `BENCH_BOARD_XX` and `BENCH_TUI_5S_DONE`, never weakening them)
- **Renderer CPU and main-thread CPU** (`renderer_cpu_pct`, `main_thread_pct` / CDP `TaskDuration`)
- **Long tasks** (`long_tasks`) and **frame gaps** (`raf_p99_ms` / rAF delta distribution)
- **Message rate and bytes** (`ws_msg_per_sec`, `ws_kb` / `ws_kb_per_sec`)
- **Per-viewer processes and PTYs** (`attach_procs == 0`, `pty_fds == 0` under mux)
- **WebGL vs DOM/canvas fallback counts** (`webgl_count`, `dom_fallback_count` — noting Chromium's ~16 WebGL context ceiling at 16 panes)

Isolate the four required cost buckets using CDP CPU/Performance traces and targeted instrumentation (without leaving always-on overhead):
1. **Decode** — `RelayMux` binary frame dispatch + `fzstd` `decompress()` CPU time, temporary buffer allocations, frame counts/sizes, and small-frame bypass effectiveness (`terminalZstdMinBytes = 64` in `app/backend/api/terminals_zstd.go`).
2. **Terminal writes** — `TerminalClient` `handleInbound` / `flushToTerminal` batching, `Uint8Array` concatenation/allocation, xterm.js `terminal.write()` parsing, and WebGL/canvas render pass frequency during 60 fps TUI redraws and N-pane board paint-all.
3. **React renders** — `BoardPage` / `DesktopRow` / `BoardPane` / `BoardHeader` / `Sidebar` / `SessionContext` re-render counts during board load (1/4/9/16 panes), SSE snapshot updates, focus/width/autofit propagation, and 5 s TUI activity.
4. **Redundant paints & stream/resize churn** — redundant `fitAddon.fit()` + `stream.resize()` round-trips on board mount/open (`onOpened` vs `ResizeObserver`, WAN RTT multiplication across 9–16 panes), `terminals_ws.go` / `tmuxmux` stream open/pacing/credit/snapshot scheduling, redundant initial redraws, or unnecessary canvas repaints on idle panes.

### 2. Evidence-Driven Optimization (Only Demonstrated Causes)

Optimize strictly the empirically demonstrated root cause(s) from Step 1. **If a suspected cause is disproved by profiling, explicitly document the finding and do NOT write speculative rewrites.**

Candidate areas to evaluate strictly against profiling evidence:
- **Board paint-all latency (especially WAN 9 & 16 panes)**:
  - Investigate whether `BoardPage` / `TerminalClient` mount → `open` → `opened` → redundant `resize` → second tmux redraw adds extra WAN RTTs or serializes stream opens across 9/16 panes.
  - Investigate whether `terminals_ws.go` (`handleTerminalsWS` `open` dispatch / `ResolveWindowSession` / `SelectWindowInSession` / pin-session resolution) or `internal/tmuxmux` (`Open` / `Resize` / pacing / initial credit grant / writer scheduler) serializes or paces initial snapshots slower than `legacy` when N panes open simultaneously.
  - Note per Operator Contract: if a fix requires `shllai/tmux` changes, do **NOT** modify `/home/ubuntu/code/shllai/tmux`; document the reproducer and request a scoped paired follow-up at G2.
- **Board renderer CPU (idle & active, 4/9/16 panes)**:
  - Investigate why `mux/zstd` showed higher idle `renderer_cpu_pct` at 9 and 16 panes than `legacy/none` (e.g., WebGL context churn/limits, extra repaint/cursor/animation work, React re-renders from SSE/board state, or unexpected WS/mux traffic during idle).
  - Verify whether idle panes receive spurious frames or trigger unnecessary style/layout/paint cycles.
- **5 s TUI redraw CPU, main-thread saturation, long tasks & frame gaps**:
  - Isolate `legacy/none` vs `mux/none` vs `legacy/zstd` vs `mux/zstd` to determine how much of the TUI `renderer_cpu_pct` / `main_thread_pct` / `raf_p99_ms` delta comes from:
    - `fzstd` decompression overhead / frame granularity (`ws_msg_per_sec` / small-frame zstd threshold / coalescing on the server writer before zstd encode vs client decode),
    - `TerminalClient` write batching (`flushToTerminal` chunk merging, `Uint8Array` copy overhead, synchronized output / DEC mode 2026 handling if applicable, or `terminal.write` cadence relative to rAF),
    - React/DOM side effects triggered during rapid terminal output.
- **Small-frame bypass and fallback (`app/backend/api/terminals_zstd.go`, `app/frontend/src/lib/relay-mux.ts`)**:
  - Verify and test small-frame bypass (`<= terminalZstdMinBytes` → `ENC_FLAG_RAW` `0x00`), incompressible-frame fallback (`len(compressed) >= len(payload)` → `0x00`), `?enc=none` / `RK_TERMINAL_ENC=none` opt-out, older-server/no-`hello` raw fallback, and corrupt/truncated frame handling. Tune any threshold or batching only if profiling proves net gain without hurting compression ratios (must stay ≥ 5× WS byte reduction on 5 s TUI and 20 MB flood) or idle echo latency.

### 3. Strict Invariants to Preserve

Every optimization MUST preserve:
1. **Synchronized snapshots & first-paint correctness**: every board pane and single terminal still paints complete, synchronized, accurate terminal content with no stale-pane bleed, torn frames, or blank flashes; real marker assertions (`BENCH_BOARD_XX`, `BENCH_TUI_5S_DONE`, `BENCH_CAT_20MB_DONE`) are NEVER weakened.
2. **Input latency & echo**: local idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`), echo under flood, and local/WAN switch improvements from `p2s-wan` and `p2s-local` MUST NOT regress.
3. **Selection & accessibility**: xterm text selection, copy/paste, keyboard focus/cycling (`Cmd+]`/`Cmd+[`), ARIA roles/labels (`role="application"`, screen-reader/accessibility tree), link hover/click, and reduced-motion behavior remain intact.
4. **Bandwidth & resource wins**: preserve the ≥ 5× WS byte reduction on 5 s TUI and 20 MB flood (H2 achieved 11–12× on TUI and 38–79× on 20 MB flood) and **zero** per-viewer `attach_procs` and `pty_fds` under `mux`.
5. **Fallback & defaults**: `--relay legacy`, `--enc none`, stock tmux (no `stream-mux`/`stream-mux-paced`), and canvas/DOM renderer fallback continue to work cleanly. Keep `RK_TERMINAL_MUX=legacy` and `RK_TERMINAL_ENC=zstd` production defaults unchanged.
6. **Governance**: target `hexokit-perf` only; do not queue other work, tag, release, bump versions, update pins, or promote; G2 remains human-owned. Never weaken checks, change thresholds, skip slow trials, or retry until green.

### 4. Verification, Tests, Demos & Durable Evidence

- **Unit & regression tests**:
  - Go tests (`app/backend/api/terminals_zstd_test.go`, `terminals_ws_test.go`, `internal/tmuxmux/*_test.go`): verify small-frame bypass, incompressible fallback, encoding negotiation/fallback, concurrent multi-pane open/pacing/credit invariants, and any backend changes under `-race`.
  - Frontend Vitest tests (`relay-mux.test.ts`, `terminal-client.test.tsx`, `board-pane.test.tsx`, `board-header.test.tsx`, etc.): verify `ENC_FLAG_RAW` small-frame bypass, `ENC_FLAG_ZSTD` decode, no-`hello` raw fallback, corrupt-frame safety, write batching/coalescing, and any React memoization/render-reduction invariants.
  - Playwright e2e tests: run board, terminal, selection, accessibility, and switching e2e specs via `just` inside the isolated `TMUX_TMPDIR` subshell (`just lint`, `just test-backend-race`, `just test-frontend`, targeted/full `just test-e2e`, `just build`).
- **Comparative local and WAN benchmarks** (before and after, run serially with zero concurrent load, checking `tc qdisc show dev lo` before/after WAN):
  - Local: `--only board,flood,echo` (and `--only switch` spot-check to confirm zero regression on `p2s-local`) for `legacy/none`, `mux/none`, and `mux/zstd` (plus `legacy/zstd` as needed).
  - WAN (`--wan`): `--only board,flood` (plus spot-check on `echo` / `switch` as appropriate) for `legacy/none`, `mux/none`, and `mux/zstd`.
  - Active-pane vs idle-pane board profiling comparison documented alongside standard `board_scale` results.
- **UI demo evidence**: if user-visible Board or Terminal UI behavior changes, produce desktop/mobile Before/After evidence with `just demo` per Constitution § PR Evidence; if changes are purely internal performance/transport/batching with identical rendered behavior, document honestly in the PR body.
- **Durable evidence directory**: save all raw JSON, CDP/profiling summaries, disproved-hypothesis notes, logs, executed commands, qdisc checks, and revision manifest (full HexoKit HEAD SHA, dirty state, pinned tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305`, binary SHA-256, `#{hexokit_features}`) under:
  `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/`
  (keeping prior runs including failures; excluding private terminal contents).

## Affected Memory

- `hexokit/ui/terminal`: (modify) Document any changes to `RelayMux` binary frame decoding/small-frame bypass or `TerminalClient` adaptive write batching / render-loop / resize-paint behavior and preserved selection/accessibility/echo invariants.
- `hexokit/ui/boards`: (modify) *(if board mount/render/pane-lifecycle code changes)* Document any Board rendering or pane-mount optimization while preserving autofit, focus, reorder, suspension, and isolated-attach contracts.
- `hexokit/tmux-sessions`: (modify) *(if backend relay/mux/zstd hot path changes)* Document any `terminals_ws.go` / `terminals_zstd.go` / `internal/tmuxmux` multi-stream open, pacing, or small-frame bypass/batching changes.
- `hexokit/architecture/testing`: (modify) *(if benchmark profiling metrics are extended additively)* Document any additive profiling fields or active-vs-idle board measurement support in `bench-terminal` (preserving Schema v1 compatibility).

## Impact

- **Frontend terminal & relay**: `app/frontend/src/lib/relay-mux.ts`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/terminal-visibility.ts`, and colocated `*.test.ts(x)`.
- **Frontend board**: `app/frontend/src/components/board/board-page.tsx`, `app/frontend/src/components/board/board-pane.tsx`, `app/frontend/src/components/board/board-header.tsx`, `app/frontend/src/components/board/select-live-panes.ts`, `app/frontend/src/contexts/session-context.tsx`, and colocated `*.test.ts(x)`.
- **Backend relay, zstd & mux**: `app/backend/api/terminals_ws.go`, `app/backend/api/terminals_zstd.go`, `app/backend/internal/tmuxmux/`, and colocated `*_test.go`.
- **Benchmarks & reporting (additive profiling/verification only, never weakening checks)**: `app/frontend/tests/bench/terminal-bench.spec.ts`, `scripts/bench-terminal-report.mjs`.
- **Durable evidence (outside git)**: `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/`.
- **Explicit non-impacts**: Production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`) unchanged; `/home/ubuntu/code/shllai/tmux` untouched; no tags, releases, version bumps, pins, promotions, or queueing of `p2s-review`; G2 stays human-owned.

## Open Questions

- None blocking intake — the exact dominant causes behind the Board paint-all / idle-vs-active renderer CPU regressions and 5 s TUI redraw CPU / main-thread / frame-gap costs will be measured empirically on current `hexokit-perf` HEAD (`d03d77c2c`) at the start of `apply` before selecting code changes, and any disproved hypotheses will be documented without speculative rewrites.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Execute strictly Section 4 (`p2s-render`) of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`, targeting `hexokit-perf` only, preserving defaults (`legacy` relay / `zstd` enc) and leaving G2 human-owned. | Explicitly mandated by the user prompt and common operator contract. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Build pinned experimental tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305` from a clean temporary checkout/archive without modifying `/home/ubuntu/code/shllai/tmux`, verify `stream-mux-paced` on a throwaway server, run `just setup`, and pass `--tmux-bin` inside isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells for tests, demos, and benchmarks only. | Explicitly mandated by the operator contract and user prompt. | S:95 R:95 A:95 D:95 |
| 3 | Certain | Profile 4, 9, and 16 board panes (1 as control) — separating idle and active panes — plus 5 s TUI redraws across time-to-all-paints, renderer/main-thread CPU, long tasks, frame gaps, message rate, bytes, and per-viewer attach procs/PTYs, isolating decode, terminal writes, React renders, and redundant paints before changing production code. | Directly specified in Section 4 of `plan.md`. | S:95 R:95 A:90 D:95 |
| 4 | Certain | Optimize only empirically demonstrated root causes, document any disproved hypotheses without speculative rewrites, and if a tmux-side fix is required, document the reproducer for G2 without modifying `/home/ubuntu/code/shllai/tmux`. | Directly specified in Section 4 and the operator contract. | S:95 R:95 A:95 D:95 |
| 5 | Certain | Preserve synchronized snapshots, input/echo latency (`p50 ≤ 21 ms`, `p99 ≤ 40 ms` locally), text selection, accessibility, ≥ 5× WS byte savings on TUI/flood, zero attach children/PTY FDs under mux, and test small-frame bypass (`<= 64 B`) and incompressible/no-`hello`/`?enc=none` fallback. | Directly specified in Section 4 and Section 5 G2 criteria. | S:95 R:95 A:95 D:95 |
| 6 | Certain | Compare `legacy/none`, `mux/none`, and `mux/zstd` (and `legacy/zstd` where needed) both locally and under port-scoped WAN shaping (`100 ms` RTT / `20 Mbit/s`, verifying `tc qdisc show dev lo` before and after) to cleanly separate relay/mux costs from zstd encoding/decoding costs. | Standard A/B/C/D factor isolation matching Section 5 of `plan.md` and prior `p2s-*` evidence methodology. | S:85 R:90 A:85 D:85 |
| 7 | Certain | Save all raw JSON, profiling breakdowns, disproved-cause notes, logs, executed commands, qdisc checks, and revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/`, retaining prior runs (including failures) and excluding private terminal contents. | Explicitly mandated by the operator contract and user prompt. | S:95 R:95 A:95 D:95 |

7 assumptions (7 certain, 0 confident, 0 tentative, 0 unresolved).
