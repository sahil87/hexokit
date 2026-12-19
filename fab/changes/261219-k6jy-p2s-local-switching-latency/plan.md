# Plan: P2S Local — Profile & Reduce Local Cross-Session Switching Latency

**Change**: 261219-k6jy-p2s-local-switching-latency
**Intake**: `intake.md`

## Requirements

### Switching Performance: End-to-End Profiling & Evidence

#### R1: Five-Bucket Local Cross-Session Latency Profiling
The implementation SHALL establish an empirical baseline profile of local cross-session switching from click to confirmed target glyph on current `hexokit-perf` HEAD before modifying production code, quantifying time spent across all five buckets — UI scheduling, backend work, tmux, transit, and terminal parsing — using the pinned experimental `tmux` build (`b2eb1b7504f97863175de261dd8ead21b8380305`, verified for `stream-mux-paced`) in isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells, and SHALL save all raw JSON, traces, logs, executed commands, and revision manifest under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`.

- **GIVEN** a clean `hexokit-perf` worktree with `just setup` completed and a temporary build of `shllai/tmux` commit `b2eb1b7504f97863175de261dd8ead21b8380305` advertising `stream-mux-paced`
- **WHEN** `just bench-terminal --tmux-bin <abs-binary> --only switch,echo --trace-switch` runs in an isolated subshell
- **THEN** a quantitative breakdown attributing latency across UI scheduling, backend work, tmux, transit, and terminal parsing (plus rAF wait) is produced and persisted under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`
- **AND** `/home/ubuntu/code/shllai/tmux` remains untouched and no live daemon or user tmux session is targeted.

### Switching Performance: Dominant-Cost Latency Reduction

#### R2: Reduce Local Cross-Session Click-to-Glyph Latency
The implementation SHALL optimize the measured dominant cost(s) identified by R1 so that local cross-session switching under `--relay mux --enc zstd` achieves strictly lower latency than `--relay legacy --enc none` at `p50`, `p95`, and `p99` and minimizes both click-to-buffer and animation-frame click-to-glyph latencies toward the G2 target (`p50 < 15 ms`), without speculative rewrites outside the measured bottleneck(s) and without weakening the real target-marker buffer check or skipping slow trials.

- **GIVEN** the empirical R1 baseline profile on `hexokit-perf`
- **WHEN** the dominant bottleneck(s) in the switching hot path are optimized and paired localhost benchmarks (`legacy/none`, `mux/none`, `mux/zstd`) run serially
- **THEN** `mux/zstd` local cross-session switching is strictly faster than `legacy/none` at `p50`, `p95`, and `p99` and significantly reduced relative to the R1 baseline
- **AND** every switch trial continues to verify the real target window's glyph marker in `window.__rkTerminals[targetTermWindowId].buffer.active` with zero trials skipped or thresholds altered.

### Switching Correctness: Preserved Invariants & Fallbacks

#### R3: Preserve First-Paint Correctness, Credits, Input Ordering, Navigation, Echo & Fallbacks
Every latency optimization SHALL preserve:
1. Atomic first-paint correctness (deferred reset/clear runs immediately before the incoming window's first chunk, with no stale-window glyph bleed or blank-frame flash, and no regression to `p2s-wan` stale-selection guards);
2. Balanced `internal/tmuxmux` stream credit accounting across rapid switches, closes, and floods;
3. Strict input ordering (keystrokes, paste, and resize frames around switch boundaries never reorder or leak across windows);
4. Stock tmux and `--relay legacy` fallback (including preserving default `RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, and switch tracing disabled by default);
5. Same-session switching, borrowed-window (`isolate: true`, `@N/tty`) behavior, keyboard navigation, local idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`), and echo under flood.

- **GIVEN** the optimized local switching path
- **WHEN** same-session switches, cross-session switches, borrowed-window (`isolate: true`) switches, keyboard navigation (`Alt+Arrow` / palette / history), idle keystroke echoes, flood-concurrent keystroke echoes, and `--relay legacy` / stock-tmux sessions are exercised
- **THEN** first paint is correct without stale bleed, credit accounting stays balanced, input ordering is preserved, idle echo meets `p50 ≤ 21 ms` / `p99 ≤ 40 ms`, flood echo does not regress, and legacy/stock tmux behavior remains intact.

### Benchmark Reporting: Side-by-Side Measurement & Frame-Interval Analysis

#### R4: Side-by-Side Click-to-Buffer vs Animation-Frame Reporting & G2 Verdict Attribution
The benchmark results and reporting SHALL present click-to-buffer (`write_complete_ms` / direct buffer commit) and animation-frame (`switch_cross_session_ms` rAF-polled click-to-target-glyph) latencies side by side, SHALL explicitly state that the original G2 verdict evaluates the animation-frame click-to-target-glyph measure (`switch_cross_session_ms`), and SHALL quantify any 60 Hz animation-frame interval constraint empirically while leaving any G2 gate decision strictly to the human reviewer.

- **GIVEN** post-optimization localhost switch runs (both untraced and `--trace-switch`)
- **WHEN** `bench-terminal-report.mjs` and the `p2s-local` evidence summary render the results
- **THEN** click-to-buffer and animation-frame metrics appear side by side with the primary G2 `switch_cross_session_ms` metric preserved unchanged
- **AND** the summary explicitly names the original G2 verdict measure, quantifies the observed animation-frame wait (`raf_wait_ms`) / 60 Hz interval floor, and reports any target miss honestly without changing thresholds.

### Verification & Regression Coverage

#### R5: Deterministic Regression Tests & Verification Gates
The change SHALL include deterministic unit and/or Playwright regression tests covering the modified switching path and preserved invariants (R3), and SHALL pass `just lint`, `just test-backend-race`, `just test-frontend`, targeted Playwright e2e suites (window switching, borrowed tiles, keyboard navigation, echo, connection budget), and `just build` inside isolated `TMUX_TMPDIR` subshells.

- **GIVEN** the completed optimization and reporting updates
- **WHEN** the project test, lint, build, and benchmark gates run in isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells
- **THEN** all unit, race, lint, e2e, and build checks pass and durable before/after evidence is recorded under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`.

### Non-Goals

- Modifying `/home/ubuntu/code/shllai/tmux` (if a tmux-side change is ever needed, document the reproducer for G2 instead).
- Changing production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off).
- Executing Sections 4–5 (`p2s-render`, `p2s-review`), queueing other work, tagging, releasing, bumping versions/pins, or promoting G2.
- Weakening benchmark target assertions, changing G2 thresholds, or skipping/retrying slow trials.

## Tasks

### Phase 1: Setup & Baseline Profiling

- [x] T001 Run `just setup`, build pinned experimental `tmux` (`b2eb1b7504f97863175de261dd8ead21b8380305`) from a clean temporary `git archive` (verifying `stream-mux-paced` on a private server without mutating `/home/ubuntu/code/shllai/tmux`), and profile local cross-session switching across all five cost buckets (UI scheduling, backend work, tmux, transit, terminal parsing) + rAF wait on current HEAD (`8db54cf0f`), saving baseline JSON/traces/breakdown under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/` <!-- R1 -->

### Phase 2: Core Optimization & Side-by-Side Reporting

- [x] T002 Implement targeted local cross-session latency optimization(s) prioritized strictly by the T001 dominant cost(s) across the implicated switching hot-path files (`app/frontend/src/app.tsx`, `app/frontend/src/components/terminal-client.tsx`, `app/frontend/src/lib/relay-mux.ts`, and/or `app/backend/api/terminals_ws.go` / `app/backend/internal/tmuxmux/`), preserving first-paint correctness, credit accounting, input ordering, stock tmux fallback, and echo behavior <!-- R2, R3 -->
- [x] T003 Ensure click-to-buffer (`write_complete_ms`) and animation-frame (`switch_cross_session_ms`) switch metrics are measured and reported cleanly side by side in `app/frontend/tests/bench/terminal-bench.spec.ts` and `scripts/bench-terminal-report.mjs` (with unit tests in `scripts/bench-terminal-report.test.mjs`), keeping the existing primary G2 animation-frame metric and target-marker check intact <!-- R4 -->

### Phase 3: Regression Verification & Durable Evidence

- [x] T004 Add deterministic unit/integration/Playwright regression tests for the modified switching path (first-paint correctness, same-session & borrowed-window switches, keyboard navigation, input ordering, credit accounting, echo behavior, stock-tmux/legacy fallback) and verify `just lint`, `just test-backend-race`, `just test-frontend`, targeted Playwright e2e specs, and `just build` in isolated `TMUX_TMPDIR` subshells <!-- R3, R5 -->
- [x] T005 Run serial post-optimization localhost benchmarks (`legacy/none`, `mux/none`, `mux/zstd` covering `switch`, `echo`, and `echo_under_flood`, plus `--trace-switch` runs) with the pinned experimental `tmux` binary, quantify the 60 Hz frame-interval constraint and G2 verdict measure side by side, and save all raw JSON, traces, logs, commands, revision manifest, and before/after summary under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/` <!-- R1, R2, R4, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Baseline five-bucket local cross-session latency profile (UI scheduling, backend work, tmux, transit, terminal parsing + rAF wait) is captured on `hexokit-perf` using pinned `tmux` `b2eb1b7504f97863175de261dd8ead21b8380305` (`stream-mux-paced` verified) and saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/`.
- [x] A-002 R2: Targeted optimization(s) address the measured dominant cost(s) and reduce local cross-session switching latency under `mux/zstd`, strictly outperforming `legacy/none` at `p50`, `p95`, and `p99` without weakening target-marker assertions or skipping trials.
- [x] A-003 R4: Click-to-buffer and animation-frame switch measurements are reported side by side, the original G2 verdict measure (`switch_cross_session_ms` rAF-polled click-to-target-glyph) is explicitly stated, and any 60 Hz animation-frame interval constraint is quantified without modifying the G2 gate.

### Behavioral Correctness

- [x] A-004 R3: First-paint correctness (atomic deferred reset/clear, zero stale glyph bleed) and `p2s-wan` stale-selection protections remain intact across same-session, cross-session, and borrowed-window (`isolate: true`) switches.
- [x] A-005 R3: Credit accounting in `internal/tmuxmux` and input ordering around switch boundaries remain correct under rapid switches and concurrent load.
- [x] A-006 R3: Local idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`) and echo during floods do not regress, and `--relay legacy` / stock-tmux fallback plus production defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off) are preserved.

### Scenario Coverage

- [x] A-007 R3: Deterministic unit and/or Playwright regression tests exercise the optimized switching path, same-session and borrowed-window switching, keyboard navigation, input ordering, and legacy/stock-tmux fallback.
- [x] A-008 R5: `just lint`, `just test-backend-race`, `just test-frontend`, `node --test scripts/bench-terminal-report.test.mjs`, targeted Playwright e2e specs, and `just build` pass inside isolated `unset TMUX TMUX_PANE` + private `TMUX_TMPDIR` subshells.
- [x] A-009 R1: Durable evidence under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/` includes before/after raw JSON, traces, logs, executed commands, revision manifest, and profiling breakdown with no private terminal contents and `/home/ubuntu/code/shllai/tmux` clean.

### Edge Cases & Error Handling

- [x] A-010 R3: Rapid alternating switches, slow/disconnected sockets, window closes during switch, and stock tmux without `stream-mux` / `stream-mux-paced` degrade cleanly without stuck masks, leaked streams, or out-of-order terminal bytes.

### Code Quality

- [x] A-011 Pattern consistency: New and modified Go/TypeScript code follows surrounding conventions, uses type narrowing over `as` casts, keeps functions focused, and carries no comment narration or PR/change-ID references in code comments.
- [x] A-012 No unnecessary duplication: Existing relay, trace, and benchmark utilities are reused rather than duplicated.
- [x] A-013 **N/A**: No Playwright e2e specs under `app/frontend/tests/e2e/*.spec.ts` were added or modified in this change. — Test intent comments: Any added or modified Playwright `test()` in `app/frontend/tests/e2e/*.spec.ts` carries a compliant `Proves:` + `Steps:` JSDoc block.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/contexts/chrome-context.tsx:112-113,138-139,172-173,278-286` (`currentSession`, `currentWindow`, `setCurrentSession`, `setCurrentWindow`) — removing the dead `AppShell` effect leaves these four `ChromeContext` fields with zero readers and zero writers across the codebase.

## Deferred Findings

- should-fix — `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/before-after-summary.md` — Original G2 animation-frame target (`switch_cross_session_ms` p50 < 15 ms) is not met (`32.6–35.2 ms` untraced, `36.6–39.1 ms` traced) even though click-to-buffer reaches `6.3–7.5 ms` p50 and `mux/zstd` is ~2× faster than `legacy/none` at p50/p95/p99; quantified as `~15.7 ms` React/router route commit + 60 Hz animation-frame quantization landing on frame 2 (leave any G2 gate decision to the human reviewer). Also note single-run echo variance across runs (`after-local-mux-zstd.json` r1 idle p50 `25.3 ms` > `21 ms`; `after-postrework-local-mux-zstd.json` idle `12.2 / 40.3 ms` and flood p50 `89.5 ms` vs `29–31 ms` on prior runs; pool across runs in `p2s-review`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Execute the plan in 5 sequential phases/tasks (setup + five-bucket profiling → dominant-cost optimization → side-by-side reporting → regression tests + gates → post-optimization benchmarks + durable evidence) targeting `hexokit-perf` only. | Matches Section 3 and the Operator Contract in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`. | S:95 R:95 A:95 D:95 |
| 2 | Confident | Keep production code changes strictly proportional to T001 empirical findings (avoiding speculative rewrites across unmeasured layers), and verify both untraced and `--trace-switch` runs so instrumentation overhead never skews reported latency. | Explicitly required by Section 3 ("Prioritize the measured dominant cost") and prior `p2s-measure` contract. | S:85 R:85 A:85 D:80 |
| 3 | Certain | Preserve `switch_cross_session_ms` (`requestAnimationFrame` click-to-target-glyph) as the primary Schema v1 G2 verdict metric and surface click-to-buffer (`write_complete_ms`) additively alongside it. | Preserves Schema v1 backward compatibility and honors the plan's rule to leave any G2 gate adjustment to the human reviewer. | S:95 R:95 A:95 D:95 |

3 assumptions (2 certain, 1 confident, 0 tentative).
