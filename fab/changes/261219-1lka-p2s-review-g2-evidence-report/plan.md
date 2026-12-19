# Plan: P2S Review — G2 Four-Configuration Benchmark Matrix & Evidence Report

**Change**: 261219-1lka-p2s-review-g2-evidence-report
**Intake**: `intake.md`

## Requirements

### Non-Goals

- Implementing any code, benchmark harness, configuration, or default changes in `app/`, `scripts/`, `configs/`, or `/home/ubuntu/code/shllai/tmux` — this is strictly a measurement and documentation-only PR.
- Merging to `main`, cutting releases or tags, updating pinned versions, flipping `RK_TERMINAL_MUX` / `RK_TERMINAL_ENC` defaults, queueing other work, or starting Phase 2C/3 — Gate G2 remains human-owned even if all six targets pass.
- Weakening benchmark assertions, adjusting G2 thresholds, dropping slow/failed trials, or retrying until green.

### Benchmarks: Clean Candidate & Pinned Tmux Environment

#### R1: Clean Merged Candidate & Verified Experimental Tmux
All benchmark measurements MUST execute from a clean checkout of the exact merged `hexokit-perf` candidate (`2d1ef94e3f751b19fd5affed55faa24f3ce706b1`, `git_dirty: false`) using a single locally compiled binary of `shllai/tmux:hexokit-perf` commit `b2eb1b7504f97863175de261dd8ead21b8380305` built from a clean `git archive` without modifying `/home/ubuntu/code/shllai/tmux`, and verified to advertise `stream-mux-paced` in `#{hexokit_features}` on an isolated server.

- **GIVEN** the fresh `p2s-review` worktree based on `hexokit-perf` (`2d1ef94e3f751b19fd5affed55faa24f3ce706b1`) and the shared tmux repo at `/home/ubuntu/code/shllai/tmux`
- **WHEN** the environment is prepared via `just setup`, a clean temporary `git archive` build of `b2eb1b7504f97863175de261dd8ead21b8380305`, and a clean detached worktree at `2d1ef94e3f751b19fd5affed55faa24f3ce706b1`
- **THEN** the built `tmux` binary reports `stream-mux-paced` in `#{hexokit_features}`, its SHA-256 digest is recorded, `/home/ubuntu/code/shllai/tmux` remains untouched, and every saved benchmark JSON records `"git_sha": "2d1ef94e3f751b19fd5affed55faa24f3ce706b1"` and `"git_dirty": false`.

#### R2: Subshell Isolation, Serial Execution & WAN Shaping Integrity
Every test or benchmark command MUST run serially (one timing workload at a time, free of concurrent builds or tests) inside an isolated subshell with `unset TMUX TMUX_PANE` and a fresh private `TMUX_TMPDIR`, never targeting live sessions or a live daemon. Every `--wan` run MUST verify loopback `tc qdisc show dev lo` before and after, verify observed 100 ms RTT / 20 Mbit/s shaping (`wan.observed.verified == true`), reject degraded runs as WAN evidence while keeping failed/degraded files visible, and leave any foreign shaping untouched.

- **GIVEN** an operator-managed host with live tmux sessions and a live daemon
- **WHEN** localhost and `--wan` benchmark runs are invoked via `just bench-terminal` inside isolated subshells
- **THEN** no live session or live daemon is contacted, no two timing runs overlap, every valid WAN JSON confirms observed 100 ms RTT / 20 Mbit/s shaping with clean before/after qdisc logs, and any degraded/failed run is retained on disk and disclosed rather than hidden.

### Benchmarks: Four-Configuration Matrix & Sample Floors

#### R3: Complete 2×2 Matrix, Alternating Paired A/D Runs & ≥100 WAN Isolated Trials
The benchmark suite MUST explicitly pass both `--relay` and `--enc` for all four configurations (`A: legacy/none`, `B: legacy/zstd`, `C: mux/none`, `D: mux/zstd`) using the same tmux binary, host, viewport, renderer, rig, and workload:
- Run all workloads (`switch,echo,flood,board,go`) once per cell (`A, B, C, D`) on localhost and once per cell on `--wan`.
- Run at least two additional alternating paired browser runs of `A` and `D` per network (`D→A`, `A→D`).
- Reach at least 100 valid `switch_isolated_ms` trials each for `A` and `D` on `--wan` using additional alternating paired `--wan --only switch` runs as needed.
- Verify zero silent fallback (`relay.requested == relay.observed && !relay.fallback` and `encoding.requested == encoding.observed && !encoding.fallback`) across all valid runs.

- **GIVEN** the clean measurement worktree and verified experimental `tmux` binary
- **WHEN** the localhost and WAN schedules complete and all saved JSON files under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` are inspected
- **THEN** localhost and WAN each contain 1 full-workload run for B and C and ≥3 alternating paired browser runs for A and D, WAN isolated switch samples total ≥100 trials each for A and D, and zero silent relay or encoding fallbacks occurred.

### Analysis & Reporting: Pooled Statistics, Durable Evidence & G2 Scorecard

#### R4: Mechanically Reproducible Pooled Aggregation & Durable Evidence Bundle
All switch and echo percentiles MUST be computed by pooling raw trial samples (`trials_ms`) across runs — NEVER by averaging percentiles — along with maximums, sample counts, counts above 500 ms and 1 s, and failed-trial visibility. Scalar metrics (CPU %, WS bytes/KB, WS msg/s, wall time, board `paint_all_ms`, long tasks, rAF p99, attach procs, PTY FDs) MUST report both per-run values and medians. Comparisons MUST isolate encoding (`A→B`, `C→D`), relay (`A→C`, `B→D`), and the G2 candidate (`A→D`), including noise and uncertainty. All raw JSONs, logs (excluding private terminal contents), qdisc checks, commands, manifest, and pooled aggregation MUST be saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/`.

- **GIVEN** the complete set of raw Schema v1 JSON runs in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/`
- **WHEN** the pooling and aggregation step computes statistics from raw JSON fields
- **THEN** `aggregate.json`, `manifest.json`, `commands.txt`, `wan-qdisc.log`, and all raw JSON/log files exist in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/`, with zero averaged percentiles and complete `A→B`, `C→D`, `A→C`, `B→D`, and `A→D` deltas.

#### R5: G2 Results Report, Operator Item Update & Strict Non-Code Diff
The report at `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` MUST record commands, both full SHAs, tmux binary SHA-256 and features, sample sizes, run paths, traces, stabilization PR links and CI results, 2×2 tables, alternative configurations `B` and `C`, noise/uncertainty, an explicit verdict (`PASS` / `FAIL` / `INCONCLUSIVE`) for every one of the six unmodified G2 criteria, and the strongest safe recommendation with remaining risks — explicitly stopping for human G2 review. The repository diff against `hexokit-perf` MUST contain zero changes under `app/`, `scripts/`, or `configs/`, preserving all defaults. The report link and all misses/verdicts MUST be recorded on the existing operator item `g2-review` on server `hexokit`.

- **GIVEN** the durable evidence bundle and pooled aggregation from R4
- **WHEN** `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` is authored and `xk operator track -L hexokit note g2-review` is updated
- **THEN** every number in the report matches `aggregate.json` / raw JSONs, all six original G2 thresholds are evaluated honestly without modification, `git diff hexokit-perf -- app/ scripts/ configs/` is empty, and `xk operator track -L hexokit show g2-review` displays the report path and complete pass/miss summary.

## Tasks

### Phase 1: Setup

- [x] T001 Run `just setup` in the `p2s-review` worktree; build pinned `shllai/tmux` commit `b2eb1b7504f97863175de261dd8ead21b8380305` via `git archive` into `/tmp/hk-tmux-p2s-review-b2eb1b75`, verify `stream-mux-paced` in `#{hexokit_features}` inside an isolated `TMUX_TMPDIR` subshell, record `sha256sum`; create a clean temporary detached worktree at `2d1ef94e3f751b19fd5affed55faa24f3ce706b1` (`/tmp/hk-p2s-review-clean-2d1ef94e3`), run `just setup` there, verify `git status --porcelain` is empty, and create `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Run the full localhost benchmark schedule serially from the clean detached worktree inside isolated subshells (`unset TMUX TMUX_PANE` + fresh `TMUX_TMPDIR`): Pass 1 full workloads (`A, B, C, D` with explicit `--relay` and `--enc`), Pass 2 paired browser run (`D→A`, `--only switch,echo,flood,board`), and Pass 3 paired browser run (`A→D`, `--only switch,echo,flood,board`), saving every raw JSON and log under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` and verifying `git_sha`, `git_dirty == false`, and zero relay/encoding fallback <!-- R2, R3 -->
- [x] T003 Run the full WAN (`--wan`) benchmark schedule serially from the clean detached worktree inside isolated subshells with before/after `tc qdisc show dev lo` logged to `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/wan-qdisc.log`: Pass 1 full workloads (`A, B, C, D`), Pass 2 paired browser run (`D→A`, `--only switch,echo,flood,board`), Pass 3 paired browser run (`A→D`, `--only switch,echo,flood,board`), and Pairs 4–5 alternating `--wan --only switch` (`D→A`, `A→D`) to reach ≥100 valid isolated WAN trials each for `A` and `D`; verify WAN shaping and zero fallback on every JSON, then remove the temporary detached worktree <!-- R2, R3 -->
- [x] T004 Compute pooled raw switch/echo percentiles (never averaging percentiles), maximums, `>500 ms` and `>1 s` counts, failed-trial counts, per-run values and medians for CPU/bytes/wall/board paint, 2×2 factorial comparisons (`A→B`, `C→D`, `A→C`, `B→D`, `A→D`), noise/uncertainty metrics, and explicit 6-criterion G2 evaluations directly from raw JSONs; save `aggregate.json`, `commands.txt`, and `manifest.json` under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Write `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` covering all Section 5 report requirements (commands, full SHAs, tmux binary digest/features, sample sizes, run paths, traces, stabilization PR links & CI results, 4-config local/WAN tables, factorial deltas, B & C alternatives, noise/uncertainty, explicit verdicts for all 6 unmodified G2 criteria, strongest safe recommendation & remaining risks, holding promotion for human G2 decision); verify `git diff hexokit-perf -- app/ scripts/ configs/` is empty and `/home/ubuntu/code/shllai/tmux` is clean; append the report path, evidence summary, and every miss/verdict to operator item `g2-review` on server `hexokit` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Every valid benchmark JSON under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` records `"git_sha": "2d1ef94e3f751b19fd5affed55faa24f3ce706b1"`, `"git_dirty": false`, the single built tmux binary SHA-256 for commit `b2eb1b7504f97863175de261dd8ead21b8380305`, and `"stream-mux-paced"` in `tmux_features`; `/home/ubuntu/code/shllai/tmux` is unmodified — *Verified across all 20 raw JSONs (`tmux_sha256: 5f4b3f91...e489`, clean shared tmux repo).*
- [x] A-002 R2: All benchmark runs executed serially inside isolated subshells (`unset TMUX TMUX_PANE` + fresh `TMUX_TMPDIR`); `wan-qdisc.log` confirms clean loopback qdisc before/after WAN runs and every valid WAN JSON records `wan.observed.verified == true` (`100 ms RTT / 20 Mbit/s`) — *Verified non-overlapping timestamps, 24/24 clean `noqueue` qdisc checks, and `wan.observed.verified == true` across all 12 WAN JSONs.*
- [x] A-003 R3: Localhost and WAN each have 1 full-workload run for B and C and ≥3 alternating paired browser runs for A and D; WAN isolated switch samples total ≥100 valid trials each for A and D; every valid JSON records zero silent relay or encoding fallback — *Verified 8 local + 12 WAN runs, `n=100` WAN isolated trials each for A/D, 0 fallbacks.*
- [x] A-004 R4: `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` contains all raw JSONs, logs, `wan-qdisc.log`, `commands.txt`, `manifest.json`, and `aggregate.json` with mechanically pooled raw percentiles (no averaged percentiles), per-run values + medians, and complete `A→B`, `C→D`, `A→C`, `B→D`, and `A→D` comparisons — *Independently recomputed all pooled percentiles, medians, and factorial deltas from raw JSONs against `aggregate.json`.*
- [x] A-005 R5: `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` contains all required Section 5 elements with exact numbers matching `aggregate.json`, explicit unmodified 6-criterion G2 verdicts, B & C alternative evaluations, strongest safe recommendation + remaining risks, and holds promotion for human review — *Verified on re-review: all 3 discrepancies corrected (§ 4.1 L146/L149, § 5.1 L228); automated audit confirmed 0 mismatches against `aggregate.json`.*

### Behavioral Correctness

- [x] A-006 R5: Zero production code, test, script, or default changes exist (`git diff hexokit-perf -- app/ scripts/ configs/` is empty; `RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off remain preserved) — *Verified empty diff under `app/`, `scripts/`, `configs/`.*
- [x] A-007 R5: Existing operator item `g2-review` on server `hexokit` has a recorded note naming `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md`, the durable evidence path, and every pass/miss verdict — *Verified via `xk operator track -L hexokit show g2-review` (`2026-12-19T18:20:38Z`).*

### Scenario Coverage

- [x] A-008 R3: Alternating run order (`A→D` and `D→A` pairs) is demonstrated across both localhost and WAN paired runs, with order-effect and inter-run noise documented in the report — *Verified chronological `A→D`/`D→A` alternation across local (r1–r3) and WAN (r1–r3, sw4–sw5) and § 7 noise analysis.*
- [x] A-009 R4: Both click-to-buffer and animation-frame local cross-session switch metrics (where emitted by the harness) are pooled from raw trials and presented side by side alongside the unmodified G2 verdict — *Verified untraced JSONs emit rAF `switch_cross_session_ms` only (pooled `n=60`), shown alongside `p2s-local` click-to-buffer (`6.2–6.3 ms` / `6.2–7.5 ms`) and unmodified rAF G2 verdict.*

### Edge Cases & Error Handling

- [x] A-010 R2: Any failed trial, stall >500 ms or >1 s, or degraded run encountered during execution is kept visible on disk and explicitly reported rather than skipped, deleted, or retried silently — *Verified on re-review: 0 failed trials, 0 degraded runs, 0 WAN isolated `>500 ms` / `>1 s`, and all 6 WAN D `echo_under_flood_ms` `>500 ms` trials in `wan-r3-D-mux-zstd.json` are accurately reported in § 5.1 L228.*

### Code Quality

- [x] A-011 Pattern consistency: `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` follows the formatting, revision-citation, and Markdown table conventions of `fab/plans/sahil/perf/` plans — *Verified against sibling `fab/plans/sahil/perf/` docs.*
- [x] A-012 No unnecessary duplication: Statistical tables and numbers in the report are derived directly from `aggregate.json` / raw Schema v1 JSONs with no contradictory manual re-estimates — *Verified on re-review: 0 mismatches across all tables against `aggregate.json` / raw JSONs.*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use a clean temporary detached worktree at `2d1ef94e3f751b19fd5affed55faa24f3ce706b1` for benchmark execution, then remove it after T003 | Guarantees `git_sha == 2d1ef94e3f751b19fd5affed55faa24f3ce706b1` and `git_dirty == false` on every JSON without disturbing active `fab/changes/` files in the `p2s-review` worktree | S:95 R:95 A:95 D:95 |
| 2 | Certain | Record the operator note on `g2-review` during T005 with the report path and complete pass/miss summary, and update/amend with the final PR URL once Ship creates the PR (or include the draft PR URL after apply-exit open) | Section 5 requires recording the report link and any misses on `g2-review`; posting the note with the report path & misses at T005 and adding the PR URL once opened guarantees `g2-review` is complete even before human review | S:90 R:95 A:95 D:90 |

2 assumptions (2 certain, 0 confident, 0 tentative).
