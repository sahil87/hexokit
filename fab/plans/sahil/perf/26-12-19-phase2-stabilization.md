# Phase 2 stabilization and G2 recheck

Written 2026-12-19 after [B1](https://github.com/shllai/hexokit/pull/1487), [TM1](https://github.com/shllai/tmux/pull/6), [H1](https://github.com/shllai/hexokit/pull/1488) and [H2](https://github.com/shllai/hexokit/pull/1489).

**Decision requested at the end:** review the same [six G2 targets](26-12-19-phase1b-fixes-and-phase2-plan.md#target-outcomes-exit-criteria-before-considering-promotion-to-main) with reproducible evidence. Hold promotion. Preserve the current relay and encoding defaults. Defer history/search, observer sizing, and renderer replacement.

## Starting evidence

The merged HexoKit starting point is `b18944e29e1070f8a87826c684bd2134825839b5`. Use the paired tmux build from `b2eb1b7504f97863175de261dd8ead21b8380305` on `shllai/tmux:hexokit-perf`. The installed hk8 and repository pin hk5 lack this experimental build's capabilities. H2 JSON records the pre-commit HEAD `8b14f3cbb` for both configurations. Treat those numbers as diagnostic evidence. Reproduce comparisons with known commits.

- WAN mux isolated trial 18 took 2742.8 ms. The client opened @7 at +116.5 ms, closed it at +233.7 ms, opened @8 at +260.1 ms and reopened @7 at +2617.9 ms. Data arrived at +2722.4 ms. Check where the wrong selection originates. A similar 2688.8 ms H1 outlier predates zstd. Legacy also saw a 2542.7 ms same-session outlier.
- Local cross-session p50 was 63.7 ms legacy and 64.3 ms optimized. The benchmark checks the target buffer on animation frames, which can obscure the exact write time.
- Local 9-pane renderer CPU rose from 1.7% to 3.2%. WAN 9-pane paint rose from 2231 to 2800 ms. The 20 MB flood used 79× fewer local and 38× fewer WAN bytes. Preserve that gain and zero per-viewer attach processes and PTYs.

## Operator contract

Run the following five HexoKit tasks **serially**, each from the previous merged tip. Use server `hexokit`, group `hexokit-perf-stabilize`, mode `merge-auto`, explicit base `hexokit-perf` for every item. Only green stabilization PRs into that experimental branch may merge automatically. Keep G2 human-owned. No production merges, releases, tags, version bumps, pins or default flips. If a fix requires tmux changes, document the reproducer and request a scoped paired follow-up at G2. Do not change the shared tmux checkout.

- Machine roots are `/home/ubuntu/code/shllai/{hexokit,tmux}`. Use the operator-created worktree for each task. Run `just setup` before testing. Use a clean temporary checkout or git archive of the pinned tmux commit, run `sh autogen.sh && ./configure && make -j4`, verify `stream-mux-paced` on the test server and pass the absolute binary via `--tmux-bin`. A version string alone is insufficient.
- For test, demo and benchmark commands only, use a subshell with `unset TMUX TMUX_PANE` and `export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"`. Use the repository's isolated just recipes. Keep operator sessions outside this subshell. The allowlist alone allowed control connections to unrelated sockets in preflight. Never target live sessions or a live daemon. If a test scrubs the socket directory, report the coverage gap and check CI.
- Run one timing workload at a time, free of concurrent builds or tests. Check the loopback qdisc before and after WAN runs. Use the rig's port-scoped 100 ms RTT / 20 Mbit/s shaping. Reject degraded runs as WAN evidence. Leave foreign shaping alone.
- The durable run directory is `/home/ubuntu/.local/share/hexokit/perf/g2-261219`. Prior JSON lives in `reference/`. Save each task's raw JSON, logs, commands and revision manifest under `results/<task-id>/` there. Keep prior runs, including failures, and exclude private terminal contents. Link summaries and evidence in PRs. Use the project's tests, CI, benchmark tables and desktop/mobile demo rules for changed behavior. Record blockers, failed targets and incomplete coverage honestly. A performance miss is a review finding. Never weaken a check, change a threshold, skip a slow trial or retry until green.

## 1. p2s-measure — trustworthy comparisons

Include this plan in the first PR. Extend the benchmark reporter and harness to record full HexoKit HEAD, dirty state, tmux revision or binary hash and features, requested and observed relay/encoding, actual shaping, sample counts and individual trial durations. Detect fallback explicitly, including missing zstd negotiation. Preserve old JSON readers and the existing click-to-target-glyph and mask metrics. Test report compatibility and invalid comparisons.

Add opt-in, low-overhead switch traces keyed to a navigation and target. Correlate click, route and selected-window updates, stream open/switch/close, first matching data, xterm write completion and the first animation-frame observation. Distinguish the host tab from the borrowed window. Use monotonic clocks with explicit alignment across processes. Report the time spent waiting for the next animation frame separately. Keep traces free of text payloads. Exercise all four relay/encoding combinations on localhost before handing off. Verify instrumentation overhead with tracing disabled.

## 2. p2s-wan — prevent selection reversals

Depends on p2s-measure. Reproduce the @7 → @8 → @7 trace with delayed or reordered selection confirmations. Inspect router writeback, switch overlay, state snapshots, reused terminal instances and isolated-tile ownership. Identify the first incorrect decision before changing code. Ensure that delayed evidence cannot roll back a newer user selection. Preserve legitimate external tmux changes, history navigation, close/reconnect behavior and same-session switching.

Add deterministic regression tests for stale and reordered events, rapid A → B → A, home plus borrowed tiles and genuine external changes. Keep the real marker assertion. Run repeated WAN switches with legacy/none, mux/none and mux/zstd. For the candidate collect at least 100 isolated switches across fresh runs, report every stall over 500 ms and investigate all over 1 s. Include the before and after timelines.

## 3. p2s-local — local switching latency

Depends on p2s-wan. Profile cross-session switching from click to confirmed target glyph. Compare time spent in UI scheduling, backend work, tmux, transit and terminal parsing. Prioritize the measured dominant cost. Preserve first-paint correctness, credit accounting, input ordering and stock tmux fallback. Verify same-session and borrowed-window behavior, keyboard navigation, idle echo and echo during floods. Report click-to-buffer and animation-frame measurements side by side and state which measure the original G2 verdict uses. If the frame interval constrains the target, quantify it and leave any change to the gate for the human reviewer.

## 4. p2s-render — Board and TUI regressions

Depends on p2s-local. Profile 4, 9 and 16 panes (1 as control) and 5 s TUI redraws. Measure time to all correct paints, renderer and main-thread CPU, long tasks, frame gaps, message rate, bytes and per-viewer processes/PTYs. Compare idle and active panes separately. Isolate decode, terminal writes, React renders and redundant paints. Optimize the demonstrated cause while preserving synchronized snapshots, input latency, selection and accessibility. Test small-frame bypass and fallback. Include comparative local and WAN results. If a suspected cause is disproved, document the finding and avoid speculative rewrites.

## 5. p2s-review — G2 evidence PR

Depends on p2s-render. Run from the clean merged candidate **before writing the report**. Record both full SHAs and the tmux binary digest. Use the same binary, host, viewport, renderer, rig and workload for each pair. Explicitly select both flags, since the relay and compression defaults are independent.

| Configuration | Flags | Purpose |
|---|---|---|
| A | `--relay legacy --enc none` | Uncompressed baseline |
| B | `--relay legacy --enc zstd` | Compression on legacy |
| C | `--relay mux --enc none` | Paced mux without compression |
| D | `--relay mux --enc zstd` | Full candidate |

Run `just bench-terminal --tmux-bin <absolute-binary> <flags> --label <unique-label> --save <unique-file>` locally and with `--wan`. Run all workloads once per cell, then alternate order for at least two additional paired browser runs of A and D per network. Reach at least 100 isolated WAN trials per A and D using extra switch-only runs as needed. Keep failed trials visible. Report pooled switch percentiles from raw samples, maximums, counts above 500 ms and 1 s, and per-run values and medians for CPU, bytes and wall time. Never average percentiles. Compare A→B and C→D for encoding, A→C and B→D for relay, A→D for G2. Report noise and uncertainty. A missing comparison is inconclusive.

Write `fab/plans/sahil/perf/26-12-19-phase2-stabilization-results.md` with commands, revisions, sample sizes, run paths, traces, PR links, CI results and an explicit verdict for each criterion. Show B and C as alternative configurations. Retain the original thresholds.

| G2 criterion | Required result for D against A |
|---|---|
| Local cross-session | p50 <15 ms and strictly faster at p50, p95 and p99 |
| WAN isolated | p95 and p99 ≤ A, zero trials above 1 s |
| Board | CPU and paint time ≤ A at each of 4, 9 and 16 panes locally and on WAN, zero attach children and PTY FDs |
| 5 s TUI | At least 5× fewer WS bytes and lower renderer CPU on both networks |
| 20 MB flood | At least 5× fewer WS bytes, faster completion and daemon CPU ≤20% on both networks |
| Local idle echo | p50 ≤21 ms and p99 ≤40 ms |

End with the strongest safe recommendation and remaining risks. Record the report link and any misses on the existing operator item `g2-review`. **Stop for human review even if all targets pass.**
