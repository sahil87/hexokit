# Intake: P2S Review — G2 Four-Configuration Benchmark Matrix & Evidence Report

**Change**: 261219-1lka-p2s-review-g2-evidence-report
**Created**: 2026-12-19

## Origin

> Execute only section 5 (p2s-review) of /home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md. Run the four-configuration benchmark matrix and submit the G2 results report as a documentation PR. Use a clean merged candidate for measurements and report all misses. Do not implement further changes or promote. Read the common operator contract first. Work in the fresh HexoKit worktree based on hexokit-perf, run just setup, and target hexokit-perf only. Use the pinned experimental tmux build in the plan. For tests, demos and benchmarks only, unset TMUX and TMUX_PANE and set a fresh private TMUX_TMPDIR in a subshell. Save evidence under /home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/. Preserve defaults. Do not queue other work, tag, release or promote. G2 stays human-owned.

One-shot invocation of `/fab-new` executing strictly **Section 5 (`p2s-review — G2 evidence PR`)** of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` (committed at `fab/plans/sahil/perf/26-12-19-phase2-stabilization.md`) on the `hexokit-perf` experimental stabilization branch, stacked on the clean merged candidate **`2d1ef94e3f751b19fd5affed55faa24f3ce706b1`** which integrates all four stabilization PRs:

- `p2s-measure`: PR [#1490](https://github.com/shllai/hexokit/pull/1490) (`17eb96afec789a6fd09b4187721abd3eb93f3438`)
- `p2s-wan`: PR [#1491](https://github.com/shllai/hexokit/pull/1491) (`8db54cf0fe1b6abcb39d851789baa84d58a2cd18`)
- `p2s-local`: PR [#1493](https://github.com/shllai/hexokit/pull/1493) (`d03d77c2c8e770c79ed4eccd0e61c315d63b2d2d`)
- `p2s-render`: PR [#1496](https://github.com/shllai/hexokit/pull/1496) (`2d1ef94e3f751b19fd5affed55faa24f3ce706b1`)

Paired experimental tmux commit: `b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf` (PR [shllai/tmux#6](https://github.com/shllai/tmux/pull/6)).

## Why

Gate **G2** is the human-owned decision checkpoint before considering any promotion of `stream-mux` + frame pacing + streaming zstd (`hexokit-perf` and paired `shllai/tmux` `stream-mux-paced`) toward `main` or flipping defaults. Prior measurements collected during Phase 2 (`#1487`, `#1488`, `#1489`) and during individual stabilization tasks (`p2s-measure`, `p2s-wan`, `p2s-local`, `p2s-render`) were gathered on intermediate commits, partial workload subsets, or dirty working trees (`git_dirty: true`), and therefore cannot serve as the final G2 evidence package.

Without running the complete, reproducible 2×2 configuration matrix (`A`, `B`, `C`, `D`) on the single clean merged candidate (`2d1ef94e3f751b19fd5affed55faa24f3ce706b1`) with alternating paired A/D repetitions, ≥100 isolated WAN trials each for A and D, pooled raw percentiles (never averaged percentiles), per-run medians and spread, and an honest verdict against the original unmodified six G2 thresholds:

1. Human reviewers lack apples-to-apples, order-balanced, clean-tree evidence separating **encoding effects** (`A→B`, `C→D`), **relay effects** (`A→C`, `B→D`), and the **combined candidate** (`A→D`).
2. Alternative safe shipping configurations (**B: `legacy/zstd`** and **C: `mux/none`**) cannot be fairly weighed against **D: `mux/zstd`** if any criterion misses or exhibits elevated noise.
3. Any remaining regressions, misses, or measurement caveats (such as click-to-buffer vs. animation-frame timing, WAN variance, or WebGL context limits at 16 panes) could go unreported into the G2 decision.

## What Changes

This is a **measurement and documentation-only change**. **Zero production code, benchmark harness, config, default, or tmux changes** are permitted. All measurements run **before** writing the report, on the exact clean merged candidate `2d1ef94e3f751b19fd5affed55faa24f3ce706b1`.

### 1. Environment Preparation, Pinned Experimental Tmux Build & Clean Measurement Tree

Follow the Operator Contract in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md`:

- Run `just setup` in this fresh `hexokit-perf` worktree (`p2s-review`).
- Build the pinned experimental `tmux` binary from commit `b2eb1b7504f97863175de261dd8ead21b8380305` of `/home/ubuntu/code/shllai/tmux` using a clean temporary directory via `git archive` (never modify `/home/ubuntu/code/shllai/tmux`):
  ```bash
  mkdir -p /tmp/hk-tmux-p2s-review-b2eb1b75
  git -C /home/ubuntu/code/shllai/tmux archive b2eb1b7504f97863175de261dd8ead21b8380305 | tar -x -C /tmp/hk-tmux-p2s-review-b2eb1b75
  (cd /tmp/hk-tmux-p2s-review-b2eb1b75 && sh autogen.sh && ./configure && make -j4)
  sha256sum /tmp/hk-tmux-p2s-review-b2eb1b75/tmux
  ```
- Verify `stream-mux-paced` on a throwaway private server inside an isolated subshell (`unset TMUX TMUX_PANE` + fresh `TMUX_TMPDIR`):
  ```bash
  (
    unset TMUX TMUX_PANE
    export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"
    trap 'rm -rf "$TMUX_TMPDIR"' EXIT
    /tmp/hk-tmux-p2s-review-b2eb1b75/tmux -L verify-feats new-session -d -s s
    /tmp/hk-tmux-p2s-review-b2eb1b75/tmux -L verify-feats display-message -p '#{hexokit_features}'
    /tmp/hk-tmux-p2s-review-b2eb1b75/tmux -L verify-feats kill-server
  )
  ```
  Confirm output includes `stream-mux-paced` (expected: `option-notify,no-target,no-pty,stream-mux,stream-mux-paced`). Pass this single binary via `--tmux-bin /tmp/hk-tmux-p2s-review-b2eb1b75/tmux` and `--tmux-rev b2eb1b7504f97863175de261dd8ead21b8380305` on every benchmark run.
- **Clean merged candidate execution (`git_dirty: false`, exact SHA `2d1ef94e3f751b19fd5affed55faa24f3ce706b1`)**:
  - `scripts/bench-terminal.sh` populates `git_sha` from `git rev-parse HEAD` and `git_dirty` from `git status --porcelain`; `scripts/bench-terminal-report.mjs` flags `git_dirty: true` as a `dirty_tree` comparison defect.
  - Because `fab/changes/261219-1lka-p2s-review-g2-evidence-report/` exists in this worktree, create a clean temporary detached worktree at the exact merged candidate SHA `2d1ef94e3f751b19fd5affed55faa24f3ce706b1` (e.g., `/tmp/hk-p2s-review-clean-2d1ef94e3`), run `just setup` there, verify `git status --porcelain` is empty and `git rev-parse HEAD` is `2d1ef94e3f751b19fd5affed55faa24f3ce706b1`, execute the entire benchmark matrix serially from that clean worktree, and remove the temporary worktree via `git worktree remove` after measurements finish.
  - Every saved JSON artifact MUST record `"git_sha": "2d1ef94e3f751b19fd5affed55faa24f3ce706b1"` and `"git_dirty": false`, using the identical tmux binary, host, viewport, renderer, rig, and workload.

### 2. Four-Configuration Benchmark Matrix & Alternating Paired Runs

Run strictly **one timing workload at a time**, free of concurrent builds or tests. Wrap every benchmark invocation in an isolated subshell with `unset TMUX TMUX_PANE` and a fresh `TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"` (cleaned up on subshell exit). Never target live `xk serve` or user tmux servers.

Always pass **both** `--relay` and `--enc` explicitly (defaults are independent and preserved):

| Configuration | Flags | Purpose |
|---|---|---|
| **A** | `--relay legacy --enc none` | Uncompressed baseline |
| **B** | `--relay legacy --enc zstd` | Compression on legacy |
| **C** | `--relay mux --enc none` | Paced mux without compression |
| **D** | `--relay mux --enc zstd` | Full candidate |

Save all raw JSON snapshots and full stdout/stderr logs under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` (excluding private terminal contents). Keep any failed or degraded runs visible on disk and note them honestly; never delete, hide, weaken assertions, skip slow trials, or retry until green.

#### Required run schedule

1. **Localhost full 4-cell matrix (Pass 1 — all workloads: default `switch,echo,flood,board,go`)**:
   - Run `A`, `B`, `C`, `D` once each:
     - `local-r1-A-legacy-none.json`
     - `local-r1-B-legacy-zstd.json`
     - `local-r1-C-mux-none.json`
     - `local-r1-D-mux-zstd.json`
2. **Localhost alternating paired browser runs of A and D (Passes 2 and 3 — `--only switch,echo,flood,board`)**:
   - Pair 2 (reversed order `D → A`): `local-r2-D-mux-zstd.json`, `local-r2-A-legacy-none.json`
   - Pair 3 (forward order `A → D`): `local-r3-A-legacy-none.json`, `local-r3-D-mux-zstd.json`
   - Yields 3 full browser runs each for A and D (60 trials each per switch category, 90 idle-echo trials each, 3 per-run observations for CPU/bytes/wall/board paint).
3. **WAN (`--wan`) full 4-cell matrix (Pass 1 — all workloads)**:
   - Verify `tc qdisc show dev lo` before and after EVERY WAN run (save to `wan-qdisc.log`). Leave any foreign shaping alone. Verify every WAN JSON records `wan.observed.enabled == true`, `wan.observed.verified == true`, `wan.observed.rtt_ms == 100`, `wan.observed.mbit == 20`. Reject any degraded run as WAN evidence (retain the file and document why it was excluded from WAN pools).
   - Run `A`, `B`, `C`, `D` once each:
     - `wan-r1-A-legacy-none.json`
     - `wan-r1-B-legacy-zstd.json`
     - `wan-r1-C-mux-none.json`
     - `wan-r1-D-mux-zstd.json`
4. **WAN (`--wan`) alternating paired browser runs of A and D (Passes 2 and 3 — `--only switch,echo,flood,board`)**:
   - Pair 2 (`D → A`): `wan-r2-D-mux-zstd.json`, `wan-r2-A-legacy-none.json`
   - Pair 3 (`A → D`): `wan-r3-A-legacy-none.json`, `wan-r3-D-mux-zstd.json`
   - Yields 3 full WAN browser runs each for A and D (60 isolated WAN switch trials each).
5. **Extra WAN isolated switch-only paired runs (`--wan --only switch`) to reach ≥100 isolated WAN trials each for A and D**:
   - Each `switch` run executes 20 `switch_isolated_ms` trials; 2 additional alternating pairs reach **100 trials each** (3 additional pairs reach 120 if extra headroom is desired; minimum required is ≥100 valid trials each):
     - Pair 4 (`D → A`): `wan-sw4-D-mux-zstd.json`, `wan-sw4-A-legacy-none.json`
     - Pair 5 (`A → D`): `wan-sw5-A-legacy-none.json`, `wan-sw5-D-mux-zstd.json`
   - If any trial fails or any run degrades, keep it visible and record exact counts (valid vs. failed).
6. **Metadata & fallback verification across every JSON**:
   - Confirm `relay.requested == relay.observed && relay.fallback == false` on every run.
   - Confirm `encoding.requested == encoding.observed && encoding.fallback == false` on every run.
   - Confirm `git_sha == "2d1ef94e3f751b19fd5affed55faa24f3ce706b1"`, `git_dirty == false`, matching `tmux_sha256`, and `stream-mux-paced` in `tmux_features`.
   - If any WAN isolated trial exceeds 500 ms or 1 s, record its exact trial index, duration, and any captured WS/outlier trace diagnostics.

### 3. Reproducible Statistical Aggregation

Write a reproducible analysis output (saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/aggregate.json` along with the exact command/script used) directly from the raw saved JSON files:

- **Never average percentiles.**
- **Switch latencies** (`switch_same_session_ms`, `switch_cross_session_ms`, `switch_isolated_ms` — including both click-to-buffer and animation-frame metrics where recorded by the harness): pool raw `trials_ms` arrays across all untraced runs per `(network, config)` and compute pooled `p50`, `p95`, `p99`, `max`, `n`, `count > 500 ms`, `count > 1000 ms`, and failed-trial counts, alongside per-run values.
- **Echo latencies** (`echo_idle_ms`, `echo_under_flood_ms`, `echo_tax_ms`): pool raw `trials_ms` arrays for pooled `p50`, `p95`, `p99`, `max`, `n`, alongside per-run values.
- **Scalar & board metrics** (CPU %, WS bytes / KB, WS msg/s, wall time ms, board `paint_all_ms`, `long_tasks`, `raf_p99_ms`, `attach_procs`, `pty_fds`, `webgl_count`, `dom_fallback_count`): report **all per-run values AND the median** (plus min–max spread / range for noise and uncertainty).
- **2×2 Factorial & G2 comparisons** (for both localhost and WAN):
  - Encoding effect: **`A → B`** (`legacy/none → legacy/zstd`) and **`C → D`** (`mux/none → mux/zstd`)
  - Relay effect: **`A → C`** (`legacy/none → mux/none`) and **`B → D`** (`legacy/zstd → mux/zstd`)
  - G2 candidate vs. baseline: **`A → D`** (`legacy/none → mux/zstd`)
- Report **noise and uncertainty** (inter-run variation, order-effect check across `A→D` vs. `D→A` pairs, single-run uncertainty on B and C cells, and any host/measurement limitations). Mark any missing comparison as **INCONCLUSIVE**.

### 4. Durable Evidence Bundle (`/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/`)

Save and retain:
- All raw Schema v1 JSON files (`local-*.json`, `wan-*.json`, including any failed/degraded runs)
- All raw run logs (`*.log`, excluding private terminal contents)
- `wan-qdisc.log` (loopback qdisc output before/after each WAN run)
- `commands.txt` (exact commands executed)
- `manifest.json` (both full SHAs, tmux binary path/SHA-256/features, host metadata, defaults preserved, complete run inventory, sample counts, qdisc verification, and any failures/caveats)
- `aggregate.json` (mechanically pooled percentiles, medians, factorial deltas, and criterion evaluations)

### 5. G2 Results Report (`fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md`)

Write `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` covering every required item from Section 5 of `plan.md`:

- **Revisions & Environment**: full HexoKit SHA (`2d1ef94e3f751b19fd5affed55faa24f3ce706b1`, clean tree), full `shllai/tmux` SHA (`b2eb1b7504f97863175de261dd8ead21b8380305`), tmux binary SHA-256 digest & `#{hexokit_features}`, host specs, viewport/renderer, WAN shaping (`100 ms RTT / 20 Mbit/s` + qdisc proof), and verified preserved defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, tracing off).
- **Commands, Sample Sizes & Artifact Index**: exact commands used, sample counts (`n` runs and `n` pooled trials per cell), durable file paths under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/`, and trace references (from `p2s-review` outliers if any, plus prior stabilization traces in `p2s-measure`, `p2s-wan`, `p2s-local`, `p2s-render`).
- **Stabilization PR Links & CI Results**: link and summarize CI status for the stabilization and Phase 2 PRs (`#1487`, `shllai/tmux#6`, `#1488`, `#1489`, `#1490`, `#1491`, `#1493`, `#1496`) plus the documentation PR's own checks.
- **Full 4-Configuration Matrix Tables (Localhost & WAN)**: all four cells (`A`, `B`, `C`, `D`), per-run values and medians for CPU/bytes/wall/board paint, pooled percentiles + maximums + `>500 ms` + `>1 s` counts + failed trials for switch and echo workloads, and Go microbenchmark summary.
- **Factor Comparisons & Noise/Uncertainty**: `A→B`, `C→D`, `A→C`, `B→D`, and `A→D`, inter-run spread across alternating pairs, and single-run caveat for B and C cells.
- **Explicit Six-Criterion G2 Verdict Table** (retaining original unmodified thresholds):

| G2 criterion | Required result for D against A |
|---|---|
| Local cross-session | p50 <15 ms and strictly faster at p50, p95 and p99 |
| WAN isolated | p95 and p99 ≤ A, zero trials above 1 s |
| Board | CPU and paint time ≤ A at each of 4, 9 and 16 panes locally and on WAN, zero attach children and PTY FDs |
| 5 s TUI | At least 5× fewer WS bytes and lower renderer CPU on both networks |
| 20 MB flood | At least 5× fewer WS bytes, faster completion and daemon CPU ≤20% on both networks |
| Local idle echo | p50 ≤21 ms and p99 ≤40 ms |

  (For Local cross-session, report both click-to-buffer and animation-frame measures side by side, explicitly stating which measure the original G2 criterion evaluates and any frame-interval constraint.)
- **Alternative Configurations (`B` and `C`)**: evaluate `B` (`legacy/zstd`) and `C` (`mux/none`) as standalone alternatives with pros/cons and exact measured numbers.
- **Strongest Safe Recommendation & Remaining Risks**: honest synthesis of every pass and every miss, remaining risks (including deferred Phase 2C/3 items, any tmux follow-up if needed, noise/edge cases), and an explicit **HOLD for human G2 decision** (even if all 6 targets pass — no promotion, default flip, release, or tag).

### 6. Operator Item Update (`g2-review`) & Documentation PR

- Record the report path (`fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md`), durable evidence path, PR link, and an explicit list of all verdicts / misses on the existing operator item `g2-review` on server `hexokit`:
  ```bash
  xk operator track -L hexokit note g2-review "<concise G2 scorecard, report path, PR URL, and every miss>"
  ```
- Submit the documentation PR targeting `hexokit-perf` only (verifying `git diff hexokit-perf -- app/ scripts/ configs/` is completely empty — zero code or default changes). Stop for human review.

## Affected Memory

None — this change produces a G2 performance evaluation report under `fab/plans/sahil/perf/` and durable benchmark artifacts outside Git; it introduces no system behavior, CLI, API, or architectural changes to document in `docs/memory/`.

## Impact

- **Committed repository files**:
  - `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` (new G2 evidence report)
  - `fab/changes/261219-1lka-p2s-review-g2-evidence-report/*` (fab change artifacts)
- **Durable external evidence (outside Git)**:
  - `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/` (raw JSON, logs, qdisc checks, commands, manifest, pooled aggregation)
- **Operator ledger**:
  - Note appended to existing item `g2-review` on tmux server `hexokit`
- **Explicitly untouched**:
  - All production code (`app/backend/`, `app/frontend/`, `app/desktop/`, `scripts/`, `configs/`)
  - Relay and encoding defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing off)
  - Shared tmux checkout (`/home/ubuntu/code/shllai/tmux`)
  - `main` branch, tags, releases, pins, and autopilot queues

## Open Questions

None — Section 5 and the Operator Contract of `/home/ubuntu/.local/share/hexokit/perf/g2-261219/plan.md` specify the exact matrix, flags, sample floors, aggregation rules, report path, G2 thresholds, durable output directory, operator item (`g2-review`), and non-goals unambiguously.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Target branch is `hexokit-perf` only; no merges to `main`, tags, releases, pins, or default flips | Explicit in user prompt, Operator Contract, and Section 5 of `plan.md`; `fab status set-base-branch` pins base to `hexokit-perf` | S:100 R:95 A:100 D:100 |
| 2 | Certain | Documentation-only PR with zero changes to `app/`, `scripts/`, `configs/`, or `/home/ubuntu/code/shllai/tmux` | Prompt explicitly directs "Do not implement further changes or promote" and "submit the G2 results report as a documentation PR" | S:100 R:95 A:100 D:100 |
| 3 | Certain | Build experimental tmux from `b2eb1b7504f97863175de261dd8ead21b8380305` via `git archive` of `/home/ubuntu/code/shllai/tmux` and verify `stream-mux-paced` before running benchmarks | Specified verbatim in `plan.md` § Starting evidence & Operator contract; avoids touching shared tmux checkout | S:100 R:95 A:95 D:100 |
| 4 | Certain | Execute all benchmark runs from a clean temporary detached worktree checked out at exact merged candidate `2d1ef94e3f751b19fd5affed55faa24f3ce706b1` before writing the report | Ensures every saved JSON records `"git_sha": "2d1ef94e3f751b19fd5affed55faa24f3ce706b1"` and `"git_dirty": false`, avoiding `dirty_tree` invalid-comparison warnings caused by untracked `fab/changes/` files | S:95 R:95 A:95 D:95 |
| 5 | Certain | Use 3 full paired browser runs (Pass 1 full 4-cell matrix `A,B,C,D` + Pass 2 `D→A` + Pass 3 `A→D`) per network plus 2 alternating WAN switch-only pairs (`D→A`, `A→D`) to achieve ≥100 isolated WAN trials each for A and D | Matches Section 5's exact requirements: "Run all workloads once per cell, then alternate order for at least two additional paired browser runs of A and D per network. Reach at least 100 isolated WAN trials per A and D using extra switch-only runs as needed" (20 trials/run × 5 runs = 100 trials) | S:95 R:90 A:95 D:95 |
| 6 | Certain | Append the final report link, PR URL, and every criterion miss/verdict to operator item `g2-review` on server `hexokit` via `xk operator track -L hexokit note g2-review` | Verified `g2-review` exists on tmux server `hexokit` via `xk operator track -L hexokit show g2-review` and matches Section 5 ("Record the report link and any misses on the existing operator item `g2-review`") | S:100 R:95 A:100 D:100 |
| 7 | Certain | Run `--only switch,echo,flood,board` for the two additional paired browser runs (Passes 2–3) while running the full default workload set (including `go`) on Pass 1 for all four cells A, B, C, D | Section 5 states "Run all workloads once per cell, then alternate order for at least two additional paired browser runs of A and D per network"; Go microbenchmarks are browser-independent and already covered in Pass 1 | S:85 R:90 A:90 D:85 |
| 8 | Certain | No `just demo` UI recordings required for this documentation-only PR | Constitution § PR Evidence requires Playwright/demo recordings for changes to observable web UI, desktop shell, or CLI behavior; this PR modifies no code and adds only `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` (with `No evidence: documentation-only benchmark report PR` if needed by PR template) | S:85 R:95 A:95 D:90 |

8 assumptions (8 certain, 0 confident, 0 tentative, 0 unresolved).
