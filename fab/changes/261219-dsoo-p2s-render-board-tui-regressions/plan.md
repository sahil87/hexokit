# Plan: P2S Render — Profile & Reduce Board Paint, Renderer CPU, and TUI Redraw Regressions

**Change**: 261219-dsoo-p2s-render-board-tui-regressions
**Intake**: `intake.md`

## Requirements

### Profiling & Measurement: Board Scaling and TUI Redraws

#### R1: Reproducible Multi-Factor Baseline Profiling (Board 1/4/9/16 Idle vs Active & 5 s TUI)
The investigation SHALL profile Board scaling across 4, 9, and 16 panes (with 1 pane as control) — separating idle panes from active panes — and 5 s 60 fps TUI redraws on current `hexokit-perf` HEAD (`d03d77c2c`) both locally and under port-scoped WAN shaping (`100 ms` RTT / `20 Mbit/s`) using the pinned experimental `tmux` build (`b2eb1b7504f97863175de261dd8ead21b8380305`, verified `stream-mux-paced`). Profiling SHALL measure time to all correct paints, renderer and main-thread CPU, long tasks, frame gaps (`raf_p99_ms`), WebSocket message rate and bytes, and per-viewer attach processes/PTYs, and SHALL isolate decode, terminal writes, React renders, and redundant paints across `legacy/none`, `mux/none`, and `mux/zstd` (plus `legacy/zstd` where needed).

- **GIVEN** the fresh `hexokit-perf` worktree prepared with `just setup` and the pinned experimental `tmux` binary passed via `--tmux-bin` inside an isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshell
- **WHEN** baseline Board (1/4/9/16 panes, idle and active separately) and 5 s TUI workloads run serially on localhost and WAN (with `tc qdisc show dev lo` verified before and after WAN runs)
- **THEN** raw JSON, CDP/profiling breakdowns, and factor comparisons isolating decode, terminal writes, React renders, and redundant paints are recorded under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` prior to production code edits

### Performance Optimization: Evidence-Driven Board & TUI Improvements

#### R2: Reduce Demonstrated Board Paint-All and Renderer CPU Regressions
Production changes SHALL target only empirically demonstrated causes of Board paint-all latency (4, 9, and 16 panes locally and on WAN) and Board idle/active renderer CPU regressions, without speculative rewrites. Any suspected cause disproved by profiling SHALL be documented explicitly and left unmodified. If a root cause requires `shllai/tmux` changes, `/home/ubuntu/code/shllai/tmux` SHALL NOT be modified; instead, a reproducer and scoped follow-up request SHALL be documented for G2.

- **GIVEN** profiling evidence identifying the dominant Board paint-all and/or renderer CPU bottleneck(s) under `mux/zstd` relative to `legacy/none`
- **WHEN** the targeted optimization(s) are applied and re-benchmarked at 1 (control), 4, 9, and 16 panes on localhost and WAN
- **THEN** Board paint-all latency and renderer CPU improve toward or meet `≤ legacy/none` at 4, 9, and 16 panes with `attach_procs == 0` and `pty_fds == 0` under `mux`, while preserving synchronized snapshots, focus, autofit, suspension, selection, and accessibility

#### R3: Reduce Demonstrated 5 s TUI Redraw Costs Without Regressing Compression or Echo
Production changes SHALL target only empirically demonstrated causes of 5 s TUI redraw renderer CPU, main-thread saturation, long tasks, and frame gaps (e.g., zstd decode/frame granularity, server coalescing, `TerminalClient` write batching/copying, or React/DOM side effects), without speculative rewrites. Any disproved hypothesis SHALL be documented explicitly.

- **GIVEN** profiling evidence isolating decode, terminal writes, React renders, and redundant paints during 5 s 60 fps TUI redraws
- **WHEN** the targeted optimization(s) are applied and re-benchmarked on localhost and WAN
- **THEN** `mux/zstd` reduces 5 s TUI renderer CPU / main-thread / frame-gap overhead while retaining at least `5×` fewer WS bytes than `legacy/none` on both 5 s TUI and 20 MB flood, preserving synchronized snapshots, selection, accessibility, and local idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`)

### Protocol Safety & Invariants: Small-Frame Bypass, Fallback, and Preserved Defaults

#### R4: Small-Frame Bypass, Encoding Fallback, and Stock/Legacy Fallback Verification
The `/ws/terminals` binary framing (`app/backend/api/terminals_zstd.go`, `app/frontend/src/lib/relay-mux.ts`) and terminal relay SHALL preserve and verify: small-frame zstd bypass (`<= terminalZstdMinBytes` sent as raw `0x00`), incompressible-frame raw fallback (`len(compressed) >= len(payload)` → `0x00`), explicit `?enc=none` / `RK_TERMINAL_ENC=none` opt-out, no-`hello` raw framing fallback, safe handling of truncated/corrupt frames, and `--relay legacy` / stock tmux fallback.

- **GIVEN** `/ws/terminals` connections under `zstd`, `none`, missing `hello`, incompressible payloads, small payloads (`<= 64 B`), and `--relay legacy` / stock tmux
- **WHEN** automated Go unit tests and frontend Vitest/Playwright tests exercise each path
- **THEN** every bypass and fallback path behaves deterministically without throwing, corrupting terminal output, leaking tmux attach processes, or regressing echo latency

#### R5: Preserve Production Defaults, Surface Contracts, and Governance Boundaries
Production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off) SHALL remain unchanged. Existing synchronized snapshot rendering, text selection, ARIA/accessibility contracts, keyboard navigation/cycling, and `p2s-wan`/`p2s-local` switching improvements SHALL remain intact. No tags, releases, version bumps, pins, promotions, or queueing of `p2s-review` SHALL occur; G2 remains human-owned.

- **GIVEN** the completed `p2s-render` change targeting `hexokit-perf`
- **WHEN** verification gates (`just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`) and non-regression benchmarks run
- **THEN** all checks pass with production defaults unchanged and zero weakened assertions or skipped trials

### Verification & Durable Evidence

#### R6: Comparative Local & WAN Evidence and Honest Reporting
Comparative before/after local and WAN benchmark JSON, idle-vs-active board profiles, disproved-hypothesis notes, executed commands, loopback qdisc checks before/after WAN, and a revision manifest (full HexoKit HEAD SHA, dirty state, pinned tmux commit `b2eb1b7504f97863175de261dd8ead21b8380305`, binary SHA-256, `#{hexokit_features}`) SHALL be saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` (preserving prior runs including failures and excluding private terminal contents). Any unmet G2 target or incomplete coverage SHALL be reported honestly as a finding.

- **GIVEN** completed optimizations and verification runs on a clean working tree
- **WHEN** paired local and WAN benchmark runs finish serially with verified port-scoped qdisc cleanup
- **THEN** `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` contains complete reproducible evidence and a before/after summary mapping every G2 Board and TUI criterion honestly

### Non-Goals

- Executing Section 5 (`p2s-review`) or promoting `hexokit-perf` to `main` — G2 stays human-owned.
- Flipping `RK_TERMINAL_MUX` or `RK_TERMINAL_ENC` production defaults, updating `configs/tmux/pinned-version.env`, tagging, or releasing.
- Replacing xterm.js, rewriting the renderer, or modifying `/home/ubuntu/code/shllai/tmux`.
- Weakening benchmark marker assertions (`BENCH_BOARD_XX`, `BENCH_TUI_5S_DONE`, `BENCH_CAT_20MB_DONE`), raising thresholds, or retrying until green.

## Tasks

### Phase 1: Setup & Baseline Profiling

- [x] T001 Prepare worktree (`just setup`), build pinned experimental `tmux` (`b2eb1b7504f97863175de261dd8ead21b8380305`) from a clean temporary archive of `/home/ubuntu/code/shllai/tmux`, verify `stream-mux-paced`, and run baseline local + WAN profiling of Board (1/4/9/16 panes, idle and active separately) and 5 s TUI redraws across `legacy/none`, `mux/none`, and `mux/zstd` (plus `legacy/zstd` if needed), isolating decode, terminal writes, React renders, and redundant paints via CDP traces; save raw artifacts and breakdown under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` <!-- R1 -->

### Phase 2: Evidence-Driven Optimization

- [x] T002 Optimize the empirically demonstrated root cause(s) of Board paint-all latency (4/9/16 panes locally and on WAN) and idle/active renderer CPU regressions in the implicated frontend/backend paths (`app/frontend/src/components/board/`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`, `app/backend/api/terminals_ws.go`, `app/backend/internal/tmuxmux/`), documenting disproved hypotheses without speculative rewrites and preserving synchronized snapshots, focus, autofit, suspension, selection, accessibility, and zero attach procs/PTY FDs <!-- R2 -->
- [x] T003 Optimize the empirically demonstrated root cause(s) of 5 s TUI redraw renderer CPU, main-thread saturation, long tasks, and frame gaps in the implicated relay/zstd/write-batching/render paths (`app/backend/api/terminals_zstd.go`, `app/backend/api/terminals_ws.go`, `app/frontend/src/lib/relay-mux.ts`, `app/frontend/src/components/terminal-client.tsx`), documenting disproved hypotheses without speculative rewrites and preserving ≥ 5× WS byte reduction, synchronized snapshots, selection, accessibility, and local idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`) <!-- R3 -->

### Phase 3: Integration & Regression Tests

- [x] T004 Add/update Go unit tests (`app/backend/api/terminals_zstd_test.go`, `app/backend/api/terminals_ws_test.go`, `app/backend/internal/tmuxmux/*_test.go`) and frontend Vitest/Playwright tests (`app/frontend/src/lib/relay-mux.test.ts`, `app/frontend/src/components/terminal-client.test.tsx`, `app/frontend/src/components/board/*.test.tsx`, relevant e2e specs) covering small-frame bypass, incompressible/no-`hello`/`?enc=none`/stock-tmux fallback, synchronized snapshots, selection/accessibility, and all T002–T003 optimizations <!-- R4 -->

### Phase 4: Verification, Comparative Benchmarks & Durable Evidence

- [x] T005 Run all project verification gates (`just lint`, `just test-backend-race`, `just test-frontend`, targeted/full `just test-e2e`, `just build`) and paired local + WAN comparative benchmarks (`legacy/none`, `mux/none`, `mux/zstd`, plus idle-vs-active board check and echo/flood/switch non-regression checks) inside isolated `TMUX_TMPDIR` subshells with `tc qdisc show dev lo` verified before/after WAN; save raw JSON, logs, commands, before/after + disproved-cause summary, and revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` (and record `just demo` evidence only if user-visible UI behavior changed) <!-- R5, R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Baseline profiling on HEAD `d03d77c2c` covers Board 1 (control), 4, 9, and 16 panes (idle and active separately) and 5 s TUI redraws locally and on WAN across `legacy/none`, `mux/none`, and `mux/zstd`, isolating decode, terminal writes, React renders, and redundant paints in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/`
- [x] A-002 R2: Demonstrated Board paint-all and/or renderer CPU bottleneck(s) are optimized (with disproved hypotheses documented and no speculative rewrites), zero attach children and zero PTY FDs are maintained under `mux`, and `/home/ubuntu/code/shllai/tmux` is untouched
- [x] A-003 R3: Demonstrated 5 s TUI redraw bottleneck(s) are optimized (with disproved hypotheses documented and no speculative rewrites) while maintaining ≥ 5× fewer WS bytes than `legacy/none` on both 5 s TUI and 20 MB flood
- [x] A-004 R4: Automated tests cover small-frame zstd bypass (`<= 64 B`), incompressible raw fallback, `?enc=none` / `RK_TERMINAL_ENC=none` opt-out, no-`hello` raw fallback, truncated/corrupt frame safety, and `--relay legacy` / stock tmux fallback
- [x] A-005 R5: Production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off) remain unchanged and `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, and `just build` pass inside isolated `TMUX_TMPDIR` subshells
- [x] A-006 R6: Comparative local and WAN before/after JSON, logs, commands, loopback qdisc verification, disproved-cause findings, and full revision manifest (HexoKit SHA, dirty state, pinned tmux commit, binary SHA-256, `#{hexokit_features}`) are saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` with honest reporting of any misses

### Behavioral Correctness

- [x] A-007 R2: Synchronized snapshots, real per-pane board marker assertions (`BENCH_BOARD_XX`), focus cycling, autofit, suspension, text selection, and accessibility remain intact across 1/4/9/16 board panes
- [x] A-008 R3: Local idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`), echo-under-flood, and `p2s-wan`/`p2s-local` window switching do not regress

### Scenario Coverage

- [x] A-009 R1: Idle vs active board pane measurements are reported separately alongside standard `board_scale` and `flood_tui_5s` metrics on both localhost and WAN
- [x] A-010 R4: Both Go backend tests (`terminals_zstd_test.go`, `terminals_ws_test.go`, `tmuxmux`) and frontend tests (`relay-mux.test.ts`, `terminal-client.test.tsx`, `board-*.test.tsx`) pass without flakes

### Edge Cases & Error Handling

- [x] A-011 R4: Truncated `< 5` B frames, unknown encoding flags, corrupt zstd payloads, WebGL context exhaustion / canvas fallback, and mid-load pane close/unmount are handled safely without uncaught errors or stuck streams

### Code Quality

- [x] A-012 Pattern consistency: New or modified Go and TypeScript code follows surrounding naming, typed-enum/type-narrowing, timeout (`exec.CommandContext`), and concise non-narrating comment conventions (`fab/project/code-quality.md`)
- [x] A-013 No unnecessary duplication: Existing utilities in `internal/tmux/`, `internal/tmuxmux/`, `relay-mux.ts`, and `terminal-client.tsx` are reused; no dead code or speculative abstractions introduced
- [x] A-014 Test integrity: No benchmark assertions, marker checks, or thresholds were weakened; any Playwright e2e test added or modified carries required JSDoc `Proves:` / `Steps:` intent comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/board/board-pane.tsx:49-88` (`BoardPaneProps` legacy callback props `onClick`, `onUnpin`, `onResizeStart`, `rootRef` and their fallback branches in `handleClick`, `handleUnpin`, `handleResizePointerDown`, `setRootNode`) — All production callers (`DesktopRow` and `MobileCarousel` in `board-page.tsx`) migrated to stable index/entry callbacks (`onSelectPane`, `onUnpinEntry`, `onResizePaneStart`, `onRootElement`); `onUnpin`/`onResizeStart`/`rootRef` now have zero call sites and `onClick` is used only by one legacy unit test (`board-pane.test.tsx:23`).

## Deferred Findings

- should-fix — `app/frontend/tests/e2e/echo-latency.spec.ts:326` — `TerminalClient` now defers `WebglAddon` attachment to `requestAnimationFrame` (`scheduleWebglAttach` in `app/frontend/src/components/terminal-client.tsx:1127`), leaving a 1-frame window where `window.__rkRenderer[wid]` is `"canvas"` after `window.__rkTerminals[wid]` registers; lines 326–335 and 538–546 assert `window.__rkRenderer?.[wid] === "webgl"` via a single non-polling `page.evaluate`, which should use `expect.poll` to avoid racing the first rAF.
- should-fix — `app/frontend/src/components/board/board-page.tsx:1497` — `getHandleProps(entry.server, entry.windowId)` in `useBoardPaneReorder` allocates fresh `{ handle, drop }` objects on each `DesktopRow` render, preventing `React.memo(BoardPane)` from bailing out on pinned desktop boards (inner `React.memo(TerminalClient)` still bails out); memoizing per-pane drag props or passing stable handlers lets `BoardPane` skip re-renders on pinned boards too.
- should-fix — `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/manifest.json` — Add explicit `head_sha` (committed `5e908afcc4f5c0305adb1edee6fdfe5a24354bfe`) and `dirty_state` fields directly in `manifest.json` so the revision manifest is self-contained without needing to inspect per-run benchmark JSONs.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Execute strictly Section 4 (`p2s-render`) on `hexokit-perf`, preserving production defaults (`legacy`/`zstd`) and leaving G2 human-owned. | Directly mandated by the intake and operator contract. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Run baseline profiling on HEAD `d03d77c2c` before changing production code, isolating decode, terminal writes, React renders, and redundant paints across idle and active board panes (1/4/9/16) and 5 s TUI redraws on localhost and WAN. | Directly mandated by Section 4 of `plan.md` and intake § 1. | S:95 R:95 A:95 D:95 |
| 3 | Certain | Optimize only empirically demonstrated root causes and explicitly document any disproved hypotheses without speculative rewrites or edits to `/home/ubuntu/code/shllai/tmux`. | Directly mandated by Section 4 of `plan.md` and intake § 2. | S:95 R:95 A:95 D:95 |
| 4 | Certain | Keep all benchmark, test, and demo runs isolated inside `unset TMUX TMUX_PANE` + fresh private `TMUX_TMPDIR` subshells via `just` recipes, checking `tc qdisc show dev lo` before and after WAN runs and running one timing workload at a time. | Directly mandated by the operator contract and project context. | S:95 R:95 A:95 D:95 |

4 assumptions (4 certain, 0 confident, 0 tentative).
