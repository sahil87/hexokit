# Phase 2 Stabilization — G2 Evidence Report (`p2s-review`)

**Date**: 2026-12-19
**Plan**: [`26-12-19-phase2-stabilization.md`](./26-12-19-phase2-stabilization.md) § 5 (`p2s-review`) · Original exit criteria: [`26-12-19-phase1b-fixes-and-phase2-plan.md`](./26-12-19-phase1b-fixes-and-phase2-plan.md#target-outcomes-exit-criteria-before-considering-promotion-to-main)
**Gate Status**: **HOLD FOR HUMAN G2 REVIEW** — **2 PASS · 4 FAIL** on full candidate **D (`mux/zstd`)** vs uncompressed baseline **A (`legacy/none`)**. No code changes, no default flips, no promotion, no release, and no tags performed.

---

## Executive Summary & G2 Verdict Scorecard

All 20 benchmark runs (8 localhost, 12 WAN) executed serially on the **clean merged `hexokit-perf` candidate `2d1ef94e3f751b19fd5affed55faa24f3ce706b1`** (`git_dirty: false`) paired with a single locally compiled binary of **`shllai/tmux:hexokit-perf` commit `b2eb1b7504f97863175de261dd8ead21b8380305`** (`tmux 3.8a-hk7`, SHA-256 `5f4b3f91e9c7343f0ae13ef4fe061381e3ad032d7fccbcd8142bcee6c542e489`, features `option-notify,no-target,no-pty,stream-mux,stream-mux-paced`). Zero trials failed, zero runs degraded, and zero silent relay or encoding fallbacks occurred across the entire matrix.

Retaining the original unmodified G2 thresholds for **D (`--relay mux --enc zstd`)** against **A (`--relay legacy --enc none`)**:

| # | G2 Criterion | Required Result for D vs A | Measured Result (D vs A) | Verdict |
|---|---|---|---|---|
| **1** | **Local cross-session** | `p50 < 15 ms` and strictly faster at `p50`, `p95`, and `p99` | Pooled (`n=60` each): `p50 37.90 vs 64.20 ms` (**-41.0%**, misses `<15 ms`), `p95 64.54 vs 82.25 ms` (**-21.5%**), `p99 89.81 vs 87.17 ms` (**+2.64 ms / +3.0%**, misses `< A` due to one 96.6 ms outlier in `r1`). *Note: traced click-to-buffer `p50` in `p2s-local` was `6.2–7.5 ms`; rAF-polled `switch_cross_session_ms` is the original G2 measure.* | **FAIL** (2 misses: `p50 ≥ 15 ms`, `p99 > A`) |
| **2** | **WAN isolated** | `p95` and `p99 ≤ A`, zero trials `> 1 s` | Pooled (`n=100` each): `p95 272.18 ≤ 312.19 ms` (**-12.8%**), `p99 317.65 ≤ 335.99 ms` (**-5.5%**), `max 361.90 ms`, **`0 / 100` trials `> 1 s`** and **`0 / 100` trials `> 500 ms`** | **PASS** |
| **3** | **Board** | CPU and paint time `≤ A` at each of 4, 9, and 16 panes locally and on WAN; `0` attach children & `0` PTY FDs | Attach procs `0` & PTY FDs `0` across all runs (PASS). **4p local & WAN PASS** (`1343.7 ≤ 1494.6 ms` / `1.2 ≤ 1.5%`; `1822.5 ≤ 1973.5 ms` / `2.0 ≤ 2.2%`). **16p CPU PASS** (`2.7 ≤ 5.5%` local; `3.5 ≤ 6.0%` WAN) & **16p WAN paint PASS** (`2566.1 ≤ 2582.0 ms`). **4 sub-check misses**: Local 9p CPU (`1.7% > 1.5%`, +0.2 pp), Local 16p paint (`2300.8 > 2291.3 ms`, +9.5 ms / +0.4%), WAN 9p paint (`2544.4 > 2199.2 ms`, +345.2 ms / +15.7%), WAN 9p CPU (`2.7% > 2.0%`, +0.7 pp) | **FAIL** (4 of 12 cell-metric sub-checks missed) |
| **4** | **5 s TUI** | `≥ 5×` fewer WS bytes and lower renderer CPU on both networks | **Local**: `625.4 → 52.4 KB` (**11.9× fewer**, PASS), renderer CPU median `19.8% < 20.0%` (-0.2 pp, PASS; overlapping ranges `[19.1–20.5%]` vs `[19.7–20.1%]`). **WAN**: `625.5 → 52.7 KB` (**11.9× fewer**, PASS), renderer CPU median `20.3% < 21.0%` (-0.7 pp, PASS; overlapping ranges `[19.5–21.6%]` vs `[18.8–21.1%]`) | **PASS** *(tight CPU margin; overlapping inter-run noise)* |
| **5** | **20 MB flood** | `≥ 5×` fewer WS bytes, faster completion, and daemon CPU `≤ 20%` on both networks | **Local**: `62.7×` fewer bytes (`15341.7 → 244.5 KB`), `-28.9%` faster (`16396.4 → 11653.8 ms`), daemon CPU `6.8% ≤ 20%` (all PASS). **WAN**: `35.2×` fewer bytes (`8602.6 → 244.2 KB`), daemon CPU `6.5% ≤ 20%` (PASS), **wall time `12325.4 > 10255.4 ms` (+20.2% SLOWER — MISS)** | **FAIL** (1 miss: WAN wall time slower) |
| **6** | **Local idle echo** | `p50 ≤ 21 ms` and `p99 ≤ 40 ms` | Pooled (`n=90` each): D **`p50 = 25.45 ms`** (`> 21 ms` MISS, per-run `[20.15, 23.35, 27.00]`) and **`p99 = 63.45 ms`** (`> 40 ms` MISS, `max = 67.10 ms`) vs A `p50 = 13.35 ms`, `p99 = 53.65 ms` | **FAIL** (both `p50` and `p99` missed) |

**Headline diagnosis from the 2×2 factorial matrix**:
1. **The multi-second WAN isolated stall (R1) is completely gone**: 0 of 100 WAN isolated trials exceeded 500 ms (max 361.9 ms vs Phase 1's 3165 ms), and D beats A cleanly at p50 (-19.8%), p95 (-12.8%), and p99 (-5.5%).
2. **Streaming zstd delivers massive bandwidth wins (11.9× on TUI, 35.2–62.7× on 20 MB flood)** and `stream-mux` eliminates 100% of per-viewer `tmux attach-session` processes and PTY FDs while cutting daemon flood CPU in half (`15.3% → 6.8%` local, `13.7% → 6.5%` WAN) and cutting 16-pane board renderer CPU by 42–51%.
3. **Two concrete regressions remain isolated by the 2×2 factorial design**:
   - **Relay factor (`A→C`, `B→D`) drives the Local Idle Echo miss (+12–14 ms)**: `A (legacy/none) = 13.35 ms` and `B (legacy/zstd) = 13.70 ms` (p99 `35.44 ms` — **B passes Criterion 6!**), whereas `C (mux/none) = 27.50 ms` and `D (mux/zstd) = 25.45 ms`. `stream-mux-paced` adds ~12–14 ms on localhost interactive echoes, consistent with the 16 ms frame-pacing timer engaging on the echo test cadence.
   - **Encoding factor (`A→B`, `C→D`) drives the WAN 20 MB Flood wall-time miss (+54.5% on legacy, +148.3% on mux)** and WAN `echo_under_flood_ms` p99 spike (`737.81 ms` on D vs `268.67 ms` on C): Under WAN, uncompressed `A` (`8602.6 KB`) and `C` (`8249.1 KB`, **4963.4 ms** — 2.07× faster than A!) shed roughly half of the 20 MB flood to tmux backpressure coalescing, whereas `zstd` compresses the entire stream to `244–448 KB` so it traverses the 20 Mbit/s link losslessly without tmux backpressure, forcing the browser main thread (`fzstd` + xterm.js) to parse every byte of the 20 MB payload.
   - **9-pane Board WAN paint (+345.2 ms) and CPU (+0.7 pp)** appear on both `C` (`2510.6 ms / 3.0%`) and `D` (`2544.4 ms / 2.7%`) relative to `A` (`2199.2 ms / 2.0%`), isolating a `stream-mux`-specific 9-pane scaling kink rather than `zstd`.

---

## 1. Revisions, Environment, Defaults & Commands

### Exact Revisions & Binary Digest

| Component | Exact Reference | Verification |
|---|---|---|
| **HexoKit candidate** | `2d1ef94e3f751b19fd5affed55faa24f3ce706b1` (`hexokit-perf`, post `p2s-render` #1496) | `git_dirty: false` on all 20 saved JSONs (measured from a clean temporary detached worktree before writing this report) |
| **Paired experimental tmux** | `b2eb1b7504f97863175de261dd8ead21b8380305` (`shllai/tmux:hexokit-perf`, PR `shllai/tmux#6`) | Built via clean `git archive` (`/home/ubuntu/code/shllai/tmux` untouched); `tmux 3.8a-hk7` |
| **tmux binary SHA-256** | `5f4b3f91e9c7343f0ae13ef4fe061381e3ad032d7fccbcd8142bcee6c542e489` | Single binary `/tmp/hk-tmux-p2s-review-b2eb1b75/tmux` used for all 20 runs |
| **`#{hexokit_features}`** | `option-notify,no-target,no-pty,stream-mux,stream-mux-paced` | Verified on throwaway isolated server before runs and recorded in every JSON |
| **Host & Browser** | `linux/x64` (8 CPUs), Chromium headless via Playwright (`1280×800`, `reducedMotion: "reduce"`, WebGL enabled) | Same host, viewport, renderer, rig, and workload across every pair |
| **WAN Shaping** | Port-scoped `tc` `prio` + `netem`: `100 ms` RTT (`delay 50ms`), `20 Mbit/s` (`scripts/gui-perf-link.sh` via `--wan`) | `wan.observed.verified: true` on all 12 WAN JSONs; all 24 before/after `tc qdisc show dev lo` checks returned `qdisc noqueue 0: root refcnt 2` |
| **Preserved Defaults** | `RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`, switch tracing `off` | Zero code/config edits (`git diff hexokit-perf -- app/ scripts/ configs/` empty) |

### Commands Executed

Full verbatim transcript saved at `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/commands.txt`:

```bash
# 1. Build pinned experimental tmux from clean git archive (shared checkout untouched)
mkdir -p /tmp/hk-tmux-p2s-review-b2eb1b75
git -C /home/ubuntu/code/shllai/tmux archive b2eb1b7504f97863175de261dd8ead21b8380305 \
  | tar -x -C /tmp/hk-tmux-p2s-review-b2eb1b75
(cd /tmp/hk-tmux-p2s-review-b2eb1b75 && sh autogen.sh && ./configure --quiet && make -j4)
sha256sum /tmp/hk-tmux-p2s-review-b2eb1b75/tmux

# 2. Verify stream-mux-paced inside an isolated subshell
(
  unset TMUX TMUX_PANE
  export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"
  trap 'rm -rf "$TMUX_TMPDIR"' EXIT
  /tmp/hk-tmux-p2s-review-b2eb1b75/tmux -L verify-p2s-review new-session -d -s s
  /tmp/hk-tmux-p2s-review-b2eb1b75/tmux -L verify-p2s-review display-message -p '#{hexokit_features}'
  /tmp/hk-tmux-p2s-review-b2eb1b75/tmux -L verify-p2s-review kill-server
)

# 3. Clean detached measurement worktree at exact merged candidate SHA
git worktree add --detach /tmp/hk-p2s-review-clean-2d1ef94e3 2d1ef94e3f751b19fd5affed55faa24f3ce706b1
(cd /tmp/hk-p2s-review-clean-2d1ef94e3 && just setup)

# 4. Serial benchmark execution (each run wrapped in:
#    unset TMUX TMUX_PANE; export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)")
#    Explicit --relay and --enc passed on every invocation; `tc qdisc show dev lo`
#    checked before and after every --wan run.
just bench-terminal \
  --tmux-bin /tmp/hk-tmux-p2s-review-b2eb1b75/tmux \
  --tmux-rev b2eb1b7504f97863175de261dd8ead21b8380305 \
  --relay <legacy|mux> --enc <none|zstd> [--wan] [--only <subset>] \
  --label <unique-label> \
  --save /home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/<unique-label>.json
```

---

## 2. Sample Sizes, Run Order & Durable Artifact Index

All durable raw artifacts live under **`/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-review/`**:

- **Metadata & aggregation**: `manifest.json`, `commands.txt`, `wan-qdisc.log`, `aggregate.json`
- **Localhost runs (8 JSON + 8 `.log` files)** — exact serial order:
  1. Pass 1 (all workloads `switch,echo,flood,board,go`): `local-r1-A-legacy-none.json`, `local-r1-B-legacy-zstd.json`, `local-r1-C-mux-none.json`, `local-r1-D-mux-zstd.json`
  2. Pass 2 (reversed pair `D → A`, `--only switch,echo,flood,board`): `local-r2-D-mux-zstd.json`, `local-r2-A-legacy-none.json`
  3. Pass 3 (forward pair `A → D`, `--only switch,echo,flood,board`): `local-r3-A-legacy-none.json`, `local-r3-D-mux-zstd.json`
- **WAN runs (12 JSON + 12 `.log` files)** — exact serial order:
  1. Pass 1 (all workloads `switch,echo,flood,board,go`): `wan-r1-A-legacy-none.json`, `wan-r1-B-legacy-zstd.json`, `wan-r1-C-mux-none.json`, `wan-r1-D-mux-zstd.json`
  2. Pass 2 (reversed pair `D → A`, `--only switch,echo,flood,board`): `wan-r2-D-mux-zstd.json`, `wan-r2-A-legacy-none.json`
  3. Pass 3 (forward pair `A → D`, `--only switch,echo,flood,board`): `wan-r3-A-legacy-none.json`, `wan-r3-D-mux-zstd.json`
  4. Pass 4 (reversed switch-only pair `D → A`, `--only switch`): `wan-sw4-D-mux-zstd.json`, `wan-sw4-A-legacy-none.json`
  5. Pass 5 (forward switch-only pair `A → D`, `--only switch`): `wan-sw5-A-legacy-none.json`, `wan-sw5-D-mux-zstd.json`

| Network | Config | Full Browser Runs | Switch-Only Runs | Pooled Switch Trials (per category) | Pooled Idle Echo Trials | Pooled Flood Echo Trials | Failed Trials | Silent Fallbacks |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| **Localhost** | **A** (`legacy/none`) | 3 | 0 | **60** | 90 | 75 | 0 | 0 |
| **Localhost** | **B** (`legacy/zstd`) | 1 | 0 | 20 | 30 | 25 | 0 | 0 |
| **Localhost** | **C** (`mux/none`) | 1 | 0 | 20 | 30 | 25 | 0 | 0 |
| **Localhost** | **D** (`mux/zstd`) | 3 | 0 | **60** | 90 | 75 | 0 | 0 |
| **WAN** | **A** (`legacy/none`) | 3 | 2 | **100** | 90 | 75 | 0 | 0 |
| **WAN** | **B** (`legacy/zstd`) | 1 | 0 | 20 | 30 | 25 | 0 | 0 |
| **WAN** | **C** (`mux/none`) | 1 | 0 | 20 | 30 | 25 | 0 | 0 |
| **WAN** | **D** (`mux/zstd`) | 3 | 2 | **100** | 90 | 75 | 0 | 0 |

---

## 3. Stabilization PR Links, CI Results & Diagnostic Traces

### Phase 2 & Phase 2 Stabilization Stack

| Step | PR | Merge Commit | CI Result | Key Scope |
|---|---|---|---|---|
| **P2-B1** | [shllai/hexokit#1487](https://github.com/shllai/hexokit/pull/1487) | `84f88532c` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Unmask switch latency (`reducedMotion: "reduce"`), outlier WS traces, board WS metrics |
| **P2-TM1** | [shllai/tmux#6](https://github.com/shllai/tmux/pull/6) | `b2eb1b750` | Merged on `hexokit-perf` (local C/shell checks) | `stream-mux-paced` adaptive 60 Hz pacing, R1/R2 redraw & isolate fixes |
| **P2-H1** | [shllai/hexokit#1488](https://github.com/shllai/hexokit/pull/1488) | `8b14f3cbb` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Stream-mux WAN isolated switch & board pacing integration |
| **P2-H2** | [shllai/hexokit#1489](https://github.com/shllai/hexokit/pull/1489) | `b18944e29` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Streaming zstd compression on `/ws/terminals` with clean uncompressed fallback |
| **p2s-measure** | [shllai/hexokit#1490](https://github.com/shllai/hexokit/pull/1490) | `17eb96afe` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Trustworthy metadata (full SHAs, dirty flag, tmux digest/features, shaping/fallback verification) + opt-in `--trace-switch` |
| **p2s-wan** | [shllai/hexokit#1491](https://github.com/shllai/hexokit/pull/1491) | `8db54cf0f` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Prevent stale tab selection & stream reversals (`@7 → @8 → @7` WAN stall eliminated) |
| **p2s-local** | [shllai/hexokit#1493](https://github.com/shllai/hexokit/pull/1493) | `d03d77c2c` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Data-first cross-session switch ordering & React context/router re-render elimination |
| **p2s-render** | [shllai/hexokit#1496](https://github.com/shllai/hexokit/pull/1496) | `2d1ef94e3` | **17/17 SUCCESS** (`CI gate: SUCCESS`) | Board paint, renderer CPU, and TUI redraw optimizations |

### Trace & Diagnostic Evidence Across the Series

- **WAN isolated switch (`p2s-review` & `p2s-wan`)**: Across all **240 WAN isolated switch trials** in `p2s-review` (`A=100, B=20, C=20, D=100`), **zero trials exceeded 500 ms** and **zero trials exceeded 1 s** (worst D trial: `361.9 ms`, worst A trial: `364.4 ms`). Compare against the pre-fix `@7 → @8 → @7` 2742.8 ms reversal trace documented in `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-wan/` (`before-wan-mux-zstd-traced*.json` vs `after-wan-mux-zstd-traced.json`).
- **Local cross-session click-to-buffer vs. animation-frame (`p2s-local`)**: In `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-local/before-after-summary.md` (`after-clean-local-mux-zstd-traced.json`, `n=20`), traced click-to-buffer (`click → xterm_write_complete`) p50 dropped from **`54.2 ms` → `6.2–6.3 ms`** (`p95 = 10.9 ms`, `p99 = 16.9 ms`), well under 15 ms. However, the original G2 metric (`switch_cross_session_ms`) polls xterm's buffer on `requestAnimationFrame`: `6.3 ms` click-to-buffer + `~15.7 ms` React/TanStack Router commit (`22.0 ms`) crosses the first 60 Hz vsync boundary (`16.67 ms`) and lands on frame 2 (`32.6–37.9 ms` untraced; `34.9–36.6 ms` traced with `29.4–30.6 ms` rAF wait).
- **Board & TUI CDP/Chrome traces (`p2s-render`)**: Saved under `/home/ubuntu/.local/share/hexokit/perf/g2-261219/results/p2s-render/` (`{before,after}-cdp-local-*.json`, `before-chrome-trace-*.json`, `before-after-summary.md`).

---

## 4. Localhost Benchmark Matrix (A, B, C, D)

### 4.1 Localhost Switch & Echo Latencies (Pooled from Raw Samples — Never Averaged Percentiles)

| Workload | Config | `n` (runs) | Pooled `p50` (ms) | Pooled `p95` (ms) | Pooled `p99` (ms) | Max (ms) | `>500 ms` | `>1 s` | Failed | Per-Run `p50` / `p95` / `p99` (ms) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| **Same-session switch** | **A** (`legacy/none`) | 60 (3) | 49.55 | 66.17 | 68.44 | 69.5 | 0 | 0 | 0 | `r1: 47.7/67.5/67.7`, `r2: 48.1/65.2/68.6`, `r3: 53.7/65.9/66.1` |
| | **B** (`legacy/zstd`) | 20 (1) | 55.55 | 62.69 | 64.06 | 64.4 | 0 | 0 | 0 | `r1: 55.6/62.7/64.1` |
| | **C** (`mux/none`) | 20 (1) | 51.85 | 60.16 | 64.11 | 65.1 | 0 | 0 | 0 | `r1: 51.9/60.2/64.1` |
| | **D** (`mux/zstd`) | 60 (3) | 55.10 | 69.25 | 96.37 | 119.2 | 0 | 0 | 0 | `r1: 58.3/82.4/111.9`, `r2: 48.1/59.4/60.3`, `r3: 59.0/69.3/70.0` |
| **Cross-session switch** *(G2 #1)* | **A** (`legacy/none`) | 60 (3) | 64.20 | 82.25 | 87.17 | 87.7 | 0 | 0 | 0 | `r1: 66.1/77.1/78.8`, `r2: 66.8/76.9/84.8`, `r3: 59.7/83.4/86.8` |
| | **B** (`legacy/zstd`) | 20 (1) | 68.30 | 76.71 | 85.98 | 88.3 | 0 | 0 | 0 | `r1: 68.3/76.7/86.0` |
| | **C** (`mux/none`) | 20 (1) | **36.65** | **53.54** | 90.55 | 99.8 | 0 | 0 | 0 | `r1: 36.7/53.5/90.6` |
| | **D** (`mux/zstd`) | 60 (3) | **37.90** | **64.54** | 89.81 | 96.6 | 0 | 0 | 0 | `r1: 45.5/85.7/94.4`, `r2: 36.1/52.4/57.6`, `r3: 36.8/64.6/69.8` |
| **Isolated switch** | **A** (`legacy/none`) | 60 (3) | 197.30 | 270.34 | 288.04 | 309.1 | 0 | 0 | 0 | `r1: 190.0/216.3/259.5`, `r2: 205.0/243.7/296.0`, `r3: 193.6/271.2/273.0` |
| | **B** (`legacy/zstd`) | 20 (1) | 199.05 | 238.28 | 242.45 | 243.5 | 0 | 0 | 0 | `r1: 199.1/238.3/242.5` |
| | **C** (`mux/none`) | 20 (1) | **145.60** | **183.46** | **217.73** | 226.3 | 0 | 0 | 0 | `r1: 145.6/183.5/217.7` |
| | **D** (`mux/zstd`) | 60 (3) | **156.05** | **206.54** | **234.75** | 237.7 | 0 | 0 | 0 | `r1: 156.0/184.7/186.6`, `r2: 148.4/210.5/228.3`, `r3: 160.4/208.0/231.8` |
| **Idle echo** *(G2 #6)* | **A** (`legacy/none`) | 90 (3) | **13.35** | 40.93 | 53.65 | 58.9 | 0 | 0 | 0 | `r1: 12.6/-/41.0`, `r2: 13.1/-/57.2`, `r3: 14.9/-/43.6` (baseline med `19.98`, tax `-5.19`) |
| | **B** (`legacy/zstd`) | 30 (1) | **13.70** | **34.71** | **35.44** | 35.5 | 0 | 0 | 0 | `r1: 13.7/-/35.4` (baseline `18.43`, tax `-4.73`) — **passes `≤21 / ≤40`** |
| | **C** (`mux/none`) | 30 (1) | 27.50 | 60.78 | 85.22 | 92.7 | 0 | 0 | 0 | `r1: 27.5/-/85.2` (baseline `20.17`, tax `+7.33`) |
| | **D** (`mux/zstd`) | 90 (3) | 25.45 | 49.31 | 63.45 | 67.1 | 0 | 0 | 0 | `r1: 20.2/-/48.9`, `r2: 23.4/-/46.7`, `r3: 27.0/-/65.9` (baseline med `20.55`, tax `+2.80`) |
| **Echo under flood** | **A** (`legacy/none`) | 75 (3) | 28.10 | 102.10 | 141.64 | 187.3 | 0 | 0 | 0 | — |
| | **B** (`legacy/zstd`) | 25 (1) | 31.20 | 107.78 | 162.60 | 179.3 | 0 | 0 | 0 | — |
| | **C** (`mux/none`) | 25 (1) | 30.40 | 166.98 | 202.70 | 209.3 | 0 | 0 | 0 | — |
| | **D** (`mux/zstd`) | 75 (3) | 32.80 | 168.21 | 204.79 | 243.2 | 0 | 0 | 0 | — |

### 4.2 Localhost 5 s TUI & 20 MB Flood (Medians and Per-Run Values)

| Workload | Config | WS KB (median `[per-run]`) | WS msg/s (med) | Wall ms (median `[per-run]`) | Renderer CPU % (median `[per-run]`) | Main Thread % (med) | Daemon CPU % (median `[per-run]`) | Tmux CPU % (med) | Long Tasks (med) | rAF p99 ms (med) |
|---|---|---|---:|---|---|---:|---|---:|---:|---:|
| **5 s 60 fps TUI** *(G2 #4)* | **A** | 625.4 `[631.2, 625.4, 622.7]` | 62.3 | — | 20.0 `[20.0, 19.7, 20.1]` | 95.8 | — | — | 60 | 137.81 |
| | **B** | **55.1** `[55.1]` | 61.5 | — | **18.8** `[18.8]` | 99.3 | — | — | 71 | 105.05 |
| | **C** | 625.4 `[625.4]` | 58.4 | — | 19.9 `[19.9]` | 96.8 | — | — | 65 | 120.13 |
| | **D** | **52.4** `[53.2, 52.4, 51.6]` (**11.9×**) | 58.4 | — | **19.8** `[19.8, 20.5, 19.1]` | 99.5 | — | — | 69 | 105.48 |
| **20 MB `cat` flood** *(G2 #5)* | **A** | 15341.7 `[15341.7, 13886.2, 17309.0]` | — | 16396.4 `[18132.0, 15620.0, 16396.4]` | — | — | 15.3 `[15.3, 14.4, 15.6]` | 21.1 | 111 | 169.51 |
| | **B** | **473.4** `[473.4]` (**32.4×**) | — | 18441.9 `[18441.9]` | — | — | 16.3 `[16.3]` | 20.1 | 127 | 190.59 |
| | **C** | 19314.1 `[19314.1]` | — | **12510.2** `[12510.2]` | — | — | **7.0** `[7.0]` | 27.5 | 69 | 166.64 |
| | **D** | **244.5** `[244.6, 242.2, 244.5]` (**62.7×**) | — | **11653.8** `[11653.8, 10794.4, 11912.5]` | — | — | **6.8** `[6.6, 7.0, 6.8]` | 28.4 | 61 | 150.00 |

### 4.3 Localhost Board Scaling (1p Control, 4p, 9p, 16p — Medians and Per-Run Values)

| Panes | Config | Paint-All ms (median `[per-run]`) | Renderer CPU % (median `[per-run]`) | Attach Procs | PTY FDs | WebGL / DOM | Daemon RSS (MB, med) |
|---:|---|---|---|---:|---:|---|---:|
| **1p** *(control)* | **A** | 1116.0 `[1095.4, 1116.0, 1131.5]` | 4.0 `[3.2, 4.0, 4.2]` | 1 | 1 | 1 / 0 | 46.48 |
| | **B** | 1184.1 `[1184.1]` | 3.7 `[3.7]` | 1 | 1 | 1 / 0 | 46.87 |
| | **C** | 1080.7 `[1080.7]` | 4.5 `[4.5]` | **0** | **0** | 1 / 0 | 46.53 |
| | **D** | **1073.5** `[1117.0, 1073.5, 1060.9]` | **3.7** `[3.7, 3.7, 4.0]` | **0** | **0** | 1 / 0 | 47.26 |
| **4p** *(G2 #3)* | **A** | 1494.6 `[1442.2, 1494.6, 1514.6]` | 1.5 `[1.2, 1.5, 1.5]` | 4 | 4 | 4 / 0 | 46.68 |
| | **B** | 1461.9 `[1461.9]` | 1.5 `[1.5]` | 4 | 4 | 4 / 0 | 46.73 |
| | **C** | **1303.8** `[1303.8]` | 2.0 `[2.0]` | **0** | **0** | 4 / 0 | 46.68 |
| | **D** | **1343.7** `[1280.9, 1374.9, 1343.7]` (PASS) | **1.2** `[1.2, 2.0, 1.2]` (PASS) | **0** | **0** | 4 / 0 | 47.21 |
| **9p** *(G2 #3)* | **A** | 1921.6 `[1921.6, 2014.8, 1858.6]` | 1.5 `[1.5, 1.7, 1.5]` | 9 | 9 | 9 / 0 | 46.98 |
| | **B** | 1888.8 `[1888.8]` | 1.5 `[1.5]` | 9 | 9 | 9 / 0 | 47.16 |
| | **C** | **1670.1** `[1670.1]` | **1.2** `[1.2]` | **0** | **0** | 9 / 0 | 46.62 |
| | **D** | **1866.0** `[1788.7, 1866.0, 2393.1]` (PASS) | 1.7 `[1.7, 1.2, 2.0]` (**MISS +0.2 pp**) | **0** | **0** | 9 / 0 | 47.57 |
| **16p** *(G2 #3)* | **A** | 2291.3 `[2534.4, 2291.3, 2246.1]` | 5.5 `[5.5, 3.2, 6.7]` | 16 | 16 | 16 / 0 | 47.52 |
| | **B** | 2314.6 `[2314.6]` | 4.7 `[4.7]` | 16 | 16 | 16 / 0 | 48.52 |
| | **C** | 2360.6 `[2360.6]` | 3.0 `[3.0]` | **0** | **0** | 16 / 0 | 47.23 |
| | **D** | 2300.8 `[2300.8, 2366.2, 2140.2]` (**MISS +9.5 ms**) | **2.7** `[2.7, 3.5, 2.5]` (PASS -50.9%) | **0** | **0** | 16 / 0 | 47.85 |

---

## 5. WAN Benchmark Matrix (`--wan`: 100 ms RTT / 20 Mbit/s)

### 5.1 WAN Switch & Echo Latencies (Pooled from Raw Samples — Never Averaged Percentiles)

| Workload | Config | `n` (runs) | Pooled `p50` (ms) | Pooled `p95` (ms) | Pooled `p99` (ms) | Max (ms) | `>500 ms` | `>1 s` | Failed | Per-Run `p50` / `p95` / `p99` (ms) |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---|
| **Same-session switch** | **A** (`legacy/none`) | 100 (5) | 216.85 | 227.44 | 232.93 | 235.4 | 0 | 0 | 0 | — |
| | **B** (`legacy/zstd`) | 20 (1) | 215.05 | 220.25 | 222.53 | 223.1 | 0 | 0 | 0 | — |
| | **C** (`mux/none`) | 20 (1) | 218.25 | 225.61 | 230.32 | 231.5 | 0 | 0 | 0 | — |
| | **D** (`mux/zstd`) | 100 (5) | 215.65 | 224.91 | 235.12 | 236.7 | 0 | 0 | 0 | — |
| **Cross-session switch** | **A** (`legacy/none`) | 100 (5) | 160.85 | 173.32 | 180.19 | 189.3 | 0 | 0 | 0 | `r1: 163.4`, `r2: 160.7`, `r3: 160.2`, `sw4: 159.4`, `sw5: 161.0` |
| | **B** (`legacy/zstd`) | 20 (1) | 157.20 | 165.82 | 167.64 | 168.1 | 0 | 0 | 0 | `r1: 157.2/165.8/167.6` |
| | **C** (`mux/none`) | 20 (1) | **112.00** | **121.11** | **121.26** | 121.3 | 0 | 0 | 0 | `r1: 112.0/121.1/121.3` |
| | **D** (`mux/zstd`) | 100 (5) | **114.90** | **123.40** | **125.62** | 127.6 | 0 | 0 | 0 | `r1: 116.1`, `r2: 115.5`, `r3: 113.9`, `sw4: 117.6`, `sw5: 114.5` |
| **Isolated switch** *(G2 #2)* | **A** (`legacy/none`) | 100 (5) | 274.15 | 312.19 | 335.99 | 364.4 | 0 | 0 | 0 | `r1: 265.3/316.9/354.9`, `r2: 270.5/289.7/298.3`, `r3: 276.8/300.4/305.7`, `sw4: 289.6/315.1/331.6`, `sw5: 273.5/313.2/329.6` |
| | **B** (`legacy/zstd`) | 20 (1) | 271.40 | 289.27 | 314.65 | 321.0 | 0 | 0 | 0 | `r1: 271.4/289.3/314.7` |
| | **C** (`mux/none`) | 20 (1) | **211.15** | **231.21** | **238.96** | 240.9 | 0 | 0 | 0 | `r1: 211.2/231.2/239.0` |
| | **D** (`mux/zstd`) | 100 (5) | **219.80** | **272.18** | **317.65** | 361.9 | **0** | **0** | 0 | `r1: 223.0/266.7/342.9`, `r2: 218.0/258.6/259.1`, `r3: 222.5/266.1/272.9`, `sw4: 214.3/238.6/265.3`, `sw5: 242.3/286.1/311.0` |
| **Idle echo** | **A** (`legacy/none`) | 90 (3) | 114.75 | 143.82 | 149.66 | 150.1 | 0 | 0 | 0 | `r1: 118.8`, `r2: 113.8`, `r3: 117.2` (tax med `+98.27`) |
| | **B** (`legacy/zstd`) | 30 (1) | 119.60 | 137.22 | 144.19 | 145.5 | 0 | 0 | 0 | `r1: 119.6` (tax `+99.33`) |
| | **C** (`mux/none`) | 30 (1) | **110.40** | **119.74** | **125.19** | 126.7 | 0 | 0 | 0 | `r1: 110.4` (tax `+93.39`) |
| | **D** (`mux/zstd`) | 90 (3) | **112.35** | **138.40** | **149.51** | 160.9 | 0 | 0 | 0 | `r1: 111.8`, `r2: 115.2`, `r3: 112.5` (tax med `+93.40`) |
| **Echo under flood** | **A** (`legacy/none`) | 75 (3) | 196.30 | 282.98 | 349.22 | 365.8 | 0 | 0 | 0 | — |
| | **B** (`legacy/zstd`) | 25 (1) | 287.30 | 318.22 | 321.44 | 322.3 | 0 | 0 | 0 | — |
| | **C** (`mux/none`) | 25 (1) | **201.70** | **265.02** | **268.67** | 269.1 | 0 | 0 | 0 | — |
| | **D** (`mux/zstd`) | 75 (3) | 276.10 | 512.48 | **737.81** | 758.9 | **6** | 0 | 0 | `r1: 265.8/306.9/332.1`, `r2: 269.8/450.5/481.5`, `r3: 301.1/691.5/752.1` (all 6 `>500 ms` trials in `r3`: `512.3, 535.9, 730.4, 512.9, 758.9, 504.5 ms`; regression vs A `349.2 ms` & C `268.7 ms`) |

### 5.2 WAN 5 s TUI & 20 MB Flood (Medians and Per-Run Values)

| Workload | Config | WS KB (median `[per-run]`) | WS msg/s (med) | Wall ms (median `[per-run]`) | Renderer CPU % (median `[per-run]`) | Main Thread % (med) | Daemon CPU % (median `[per-run]`) | Tmux CPU % (med) | Long Tasks (med) | rAF p99 ms (med) |
|---|---|---|---:|---|---|---:|---|---:|---:|---:|
| **5 s 60 fps TUI** *(G2 #4)* | **A** | 625.5 `[625.5, 627.5, 622.7]` | 60.9 | — | 21.0 `[21.1, 21.0, 18.8]` | 96.1 | — | — | 61 | 122.69 |
| | **B** | **55.3** `[55.3]` | 59.8 | — | 19.9 `[19.9]` | 99.3 | — | — | 68 | 138.88 |
| | **C** | 625.3 `[625.3]` | 54.6 | — | **19.3** `[19.3]` | 96.8 | — | — | 70 | 100.00 |
| | **D** | **52.7** `[52.7, 50.4, 52.9]` (**11.9×**) | 55.9 | — | **20.3** `[19.5, 20.3, 21.6]` | 99.4 | — | — | 62 | 133.30 |
| **20 MB `cat` flood** *(G2 #5)* | **A** | 8602.6 `[8602.6, 8434.6, 10106.1]` | — | 10255.4 `[10255.4, 9017.3, 13005.2]` | — | — | 13.7 `[12.5, 14.8, 13.7]` | 29.3 | 67 | 203.65 |
| | **B** | **448.1** `[448.1]` (**19.2×**) | — | 15841.6 `[15841.6]` | — | — | 17.4 `[17.4]` | 22.7 | 101 | 183.38 |
| | **C** | 8249.1 `[8249.1]` | — | **4963.4** `[4963.4]` (**-51.6%**) | — | — | **5.2** `[5.2]` | 52.4 | 25 | 124.50 |
| | **D** | **244.2** `[244.2, 244.6, 244.1]` (**35.2×**) | — | 12325.4 `[13314.1, 12325.4, 10408.8]` (**MISS +20.2%**) | — | — | **6.5** `[5.6, 6.6, 6.5]` | 27.4 | 65 | 161.16 |

### 5.3 WAN Board Scaling (1p Control, 4p, 9p, 16p — Medians and Per-Run Values)

| Panes | Config | Paint-All ms (median `[per-run]`) | Renderer CPU % (median `[per-run]`) | Attach Procs | PTY FDs | WebGL / DOM | Daemon RSS (MB, med) |
|---:|---|---|---|---:|---:|---|---:|
| **1p** *(control)* | **A** | 1383.6 `[1815.0, 1376.2, 1383.6]` | 2.2 `[1.5, 2.2, 2.2]` | 1 | 1 | 1 / 0 | 46.27 |
| | **B** | 1391.4 `[1391.4]` | 2.7 `[2.7]` | 1 | 1 | 1 / 0 | 46.24 |
| | **C** | **1336.2** `[1336.2]` | 3.2 `[3.2]` | **0** | **0** | 1 / 0 | 47.16 |
| | **D** | **1369.7** `[1369.7, 1313.8, 1405.0]` | 3.2 `[3.0, 3.5, 3.2]` | **0** | **0** | 1 / 0 | 47.92 |
| **4p** *(G2 #3)* | **A** | 1973.5 `[1973.5, 2228.9, 1954.9]` | 2.2 `[2.2, 1.7, 2.2]` | 4 | 4 | 4 / 0 | 46.35 |
| | **B** | 2394.6 `[2394.6]` | 2.7 `[2.7]` | 4 | 4 | 4 / 0 | 46.96 |
| | **C** | **1610.8** `[1610.8]` | **2.0** `[2.0]` | **0** | **0** | 4 / 0 | 47.34 |
| | **D** | **1822.5** `[1867.7, 1595.8, 1822.5]` (PASS) | **2.0** `[2.0, 1.7, 2.0]` (PASS) | **0** | **0** | 4 / 0 | 47.39 |
| **9p** *(G2 #3)* | **A** | 2199.2 `[2171.2, 2307.9, 2199.2]` | 2.0 `[2.2, 2.0, 1.5]` | 9 | 9 | 9 / 0 | 46.39 |
| | **B** | 2424.6 `[2424.6]` | 2.0 `[2.0]` | 9 | 9 | 9 / 0 | 47.30 |
| | **C** | 2510.6 `[2510.6]` | 3.0 `[3.0]` | **0** | **0** | 9 / 0 | 47.55 |
| | **D** | 2544.4 `[2623.7, 2544.4, 2152.7]` (**MISS +15.7%**) | 2.7 `[3.5, 2.7, 2.2]` (**MISS +0.7 pp**) | **0** | **0** | 9 / 0 | 47.74 |
| **16p** *(G2 #3)* | **A** | 2582.0 `[3442.7, 2582.0, 2520.1]` | 6.0 `[6.0, 6.2, 5.0]` | 16 | 16 | 16 / 0 | 47.49 |
| | **B** | **2512.5** `[2512.5]` | 3.7 `[3.7]` | 16 | 16 | 16 / 0 | 47.88 |
| | **C** | 2568.5 `[2568.5]` | 3.7 `[3.7]` | **0** | **0** | 16 / 0 | 46.95 |
| | **D** | **2566.1** `[2740.1, 2566.1, 2504.6]` (PASS) | **3.5** `[4.0, 3.5, 3.5]` (PASS -41.7%) | **0** | **0** | 16 / 0 | 48.05 |

### 5.4 Backend Go Microbenchmarks (Pass 1, Clean Candidate `2d1ef94e3`)

| Package / Benchmark | `A` (`ns/op`) | `B` (`ns/op`) | `C` (`ns/op`) | `D` (`ns/op`) | `B/op` | `allocs/op` |
|---|---:|---:|---:|---:|---:|---:|
| `internal/tmux/FetchSessions/Before_PerSessionSubprocess` | 315,653,534 *(cold)* | 80,861,765 | 83,152,426 | 80,269,891 | ~1,089,000 | ~2,124 |
| `internal/tmux/FetchSessions/After_GlobalSubprocess` | 26,524,202 | 21,580,282 | 23,513,980 | 22,955,034 | ~303,900 | 596–597 |
| `internal/tmux/FetchSessions/After_GlobalCmdPipe` | 7,160,222 | 7,075,835 | 6,934,860 | 6,875,777 | ~110,925 | 458 |
| `internal/tmuxmux/BenchmarkFrameEncodeDecode` | 4,636 | 5,030 | 4,534 | 5,134 | 8,976 | 3 |
| `internal/tmuxmux/BenchmarkMuxDataThroughput` | 29,034 | 25,083 | 24,509 | 29,964 | 22,096 | 8 |

---

## 6. Factorial Comparisons (`A→B`, `C→D`, `A→C`, `B→D`, `A→D`)

| Metric | Network | **Encoding: A→B** (`legacy`: `none→zstd`) | **Encoding: C→D** (`mux`: `none→zstd`) | **Relay: A→C** (`none`: `legacy→mux`) | **Relay: B→D** (`zstd`: `legacy→mux`) | **G2: A→D** (`legacy/none→mux/zstd`) |
|---|---|---:|---:|---:|---:|---:|
| Cross-session switch `p50` | Local | +6.4% | +3.4% | **-42.9%** | **-44.5%** | **-41.0%** |
| Cross-session switch `p95` | Local | -6.7% | +20.5% | **-34.9%** | -15.9% | **-21.5%** |
| Cross-session switch `p99` | Local | -1.4% | -0.8% | +3.9% | +4.5% | +3.0% |
| Cross-session switch `p50` | WAN | -2.3% | +2.6% | **-30.4%** | **-26.9%** | **-28.6%** |
| Isolated switch `p95` | WAN | -7.3% | +17.7% | **-25.9%** | -5.9% | **-12.8%** |
| Isolated switch `p99` | WAN | -6.4% | +32.9% | **-28.9%** | +1.0% | **-5.5%** |
| Idle echo `p50` | Local | +2.6% | -7.5% | **+106.0%** | **+85.8%** | **+90.6%** |
| Idle echo `p99` | Local | **-33.9%** | -25.5% | **+58.8%** | **+79.0%** | **+18.3%** |
| 5 s TUI WS bytes reduction | Local / WAN | **11.4×** / **11.3×** | **11.9×** / **11.9×** | 1.0× / 1.0× | 1.05× / 1.05× | **11.9×** / **11.9×** |
| 5 s TUI renderer CPU Δ | Local / WAN | -1.2 / -1.1 pp | -0.1 / +1.0 pp | -0.1 / -1.7 pp | +1.0 / +0.4 pp | -0.2 / -0.7 pp |
| 20 MB flood WS bytes reduction | Local / WAN | **32.4×** / **19.2×** | **79.0×** / **33.8×** | 0.79× / 1.04× | 1.94× / 1.83× | **62.7×** / **35.2×** |
| 20 MB flood wall time Δ | Local / WAN | +12.5% / **+54.5%** | -6.8% / **+148.3%** | **-23.7%** / **-51.6%** | **-36.8%** / **-22.2%** | **-28.9%** / **+20.2%** |
| 20 MB flood daemon CPU Δ | Local / WAN | +1.0 / +3.7 pp | -0.2 / +1.3 pp | **-8.3** / **-8.5 pp** | **-9.5** / **-10.9 pp** | **-8.5** / **-7.2 pp** |
| Board 4p paint Δ / CPU Δ | Local | -2.2% / 0.0 pp | +3.1% / -0.8 pp | -12.8% / +0.5 pp | -8.1% / -0.3 pp | **-10.1% / -0.3 pp** |
| Board 9p paint Δ / CPU Δ | Local | -1.7% / 0.0 pp | +11.7% / +0.5 pp | -13.1% / -0.3 pp | -1.2% / +0.2 pp | -2.9% / **+0.2 pp** |
| Board 16p paint Δ / CPU Δ | Local | +1.0% / -0.8 pp | -2.5% / -0.3 pp | +3.0% / -2.5 pp | -0.6% / -2.0 pp | +0.4% / **-2.8 pp** |
| Board 4p paint Δ / CPU Δ | WAN | +21.3% / +0.5 pp | +13.1% / 0.0 pp | -18.4% / -0.2 pp | -23.9% / -0.7 pp | **-7.7% / -0.2 pp** |
| Board 9p paint Δ / CPU Δ | WAN | +10.2% / 0.0 pp | +1.3% / -0.3 pp | **+14.2% / +1.0 pp** | +4.9% / +0.7 pp | **+15.7% / +0.7 pp** |
| Board 16p paint Δ / CPU Δ | WAN | -2.7% / -2.3 pp | -0.1% / -0.2 pp | -0.5% / -2.3 pp | +2.1% / -0.2 pp | **-0.6% / -2.5 pp** |

---

## 7. Noise, Order Effects & Uncertainty

1. **Alternating-order balance (`r1: A→D`, `r2: D→A`, `r3: A→D`, `sw4: D→A`, `sw5: A→D`)**:
   - No systematic thermal drift or run-order bias favored either A or D. For example, on localhost cross-session switch, D was slower in `r1` (`45.45 ms`, where D ran fourth after A/B/C) and faster in both `r2` (`36.10 ms`, D first) and `r3` (`36.75 ms`, D second); A was `66.10 / 66.75 / 59.65 ms`.
   - On WAN isolated switch, D's per-run p95s spanned `238.56–286.14 ms` across all 5 runs (`n=100`) and beat A's `289.67–316.90 ms` (`n=100`) in **every single pair** (`r1`, `r2`, `r3`, `sw4`, `sw5`), giving high confidence in the WAN isolated PASS.
2. **High-variance metrics where medians alone obscure overlap**:
   - **5 s TUI renderer CPU**: Local medians (`19.8%` vs `20.0%`, Δ `-0.2 pp`) and WAN medians (`20.3%` vs `21.0%`, Δ `-0.7 pp`) technically pass `< A`, but per-run distributions overlap (`[19.1, 19.8, 20.5]` vs `[19.7, 20.0, 20.1]` local; `[19.5, 20.3, 21.6]` vs `[18.8, 21.0, 21.1]` WAN). Treat the TUI CPU advantage as statistically near-parity rather than a decisive reduction; the decisive win is the 11.9× wire-byte drop.
   - **Local 16p Board paint**: Median difference (`2300.8 vs 2291.3 ms`, +9.5 ms / +0.4%) is well inside inter-run jitter (`2140.2–2366.2 ms` vs `2246.1–2534.4 ms`). By contrast, **WAN 9p Board paint** (`2544.4 vs 2199.2 ms`, +345.2 ms) and **Local Idle Echo** (`25.45 vs 13.35 ms`, +12.1 ms) are consistent across all 3 pairs and clearly above noise.
   - **WAN 20 MB flood wall time**: Both A (`9017–13005 ms`) and D (`10409–13314 ms`) show ±15–20% run-to-run spread under WAN shaping, yet D was slower than A in `r1` (`13314 vs 10255 ms`) and `r2` (`12325 vs 9017 ms`) and faster only in `r3` (`10409 vs 13005 ms`), consistent with the strong `zstd` slowdown seen on both `A→B` (+54.5%) and `C→D` (+148.3%).
3. **Single-run (`n=1`) uncertainty for cells B and C**: Per Section 5, `B` (`legacy/zstd`) and `C` (`mux/none`) ran once per network (20 switch trials, 30 idle-echo trials, 1 board/flood run). Point estimates for B and C are directional and carry higher uncertainty than the 3-run / 100-trial A and D pools.

---

## 8. Alternative Configurations (`B` and `C`)

| Config | Strengths vs Baseline A | Misses / Tradeoffs | G2 Criteria Passed (Directional, `n=1`) |
|---|---|---|---|
| **B: `legacy/zstd`** (`--relay legacy --enc zstd`) | **Lowest risk bandwidth win**: 11.3× fewer TUI bytes, 19.2–32.4× fewer 20 MB flood bytes, **passes Local Idle Echo** (`p50 13.70 ms`, `p99 35.44 ms` — only config under both `21/40 ms`!), lower TUI renderer CPU (`18.8%` local / `19.9%` WAN), zero tmux binary dependency (works on stock tmux & `hk5`) | Keeps `N` attach processes & PTY FDs; does **not** accelerate cross-session or isolated switching; slows 20 MB flood wall time (+12.5% local, +54.5% WAN) and increases WAN 4p/9p board paint (+10–21%) | Passes TUI (#4) & Idle Echo (#6); fails Local switch (#1), Board attach/PTY & WAN 4p/9p (#3), Flood wall (#5) |
| **C: `mux/none`** (`--relay mux --enc none`) | **Fastest interactive & flood wall-time config**: fastest local cross-session p50 (`36.65 ms`), fastest WAN isolated p95/p99 (`231.2 / 239.0 ms`, 0 stalls), **fastest WAN 20 MB flood (`4963.4 ms`, -51.6% vs A, 2.5× faster than D)**, lowest daemon flood CPU (`5.2–7.0%`), lowest WAN flood-echo p99 (`268.7 ms` vs D's `737.8 ms`), 0 attach procs / 0 PTY FDs | **Zero wire-byte reduction** (misses ≥5× WS byte requirement on TUI and 20 MB flood); **still misses Local Idle Echo** (`p50 27.50 ms`, `p99 85.22 ms`) and **WAN 9p Board** (`2510.6 ms / 3.0%`) | Passes WAN isolated (#2); fails Local switch (#1), Board 4p/9p/16p sub-checks (#3), TUI & Flood ≥5× bytes (#4, #5), Idle Echo (#6) |

---

## 9. Strongest Safe Recommendation & Remaining Risks

### Recommendation: **HOLD Promotion — Keep `hexokit-perf` Experimental and Preserve Defaults (`RK_TERMINAL_MUX=legacy`, `RK_TERMINAL_ENC=zstd`)**

Do **not** promote `hexokit-perf` to `main`, do **not** flip `RK_TERMINAL_MUX` from `legacy` to `auto`/`mux`, and do **not** cut or promote `v3.8a-hk8` yet. With **4 of 6 G2 criteria failing** on the clean merged candidate (`2d1ef94e3` + `tmux b2eb1b750`), promoting `D` now would ship measurable regressions in local keystroke echo latency (+12 ms p50), WAN 20 MB flood completion (+20%), WAN echo-under-flood tail latency (738 ms p99), and WAN 9-pane board paint/CPU.

### Concrete Next Decisions for the Human G2 Reviewer

1. **Fix the two actionable regressions on `hexokit-perf` before re-evaluating G2** (scoped follow-ups):
   - **Local idle echo (+12–14 ms on `mux`, paired `shllai/tmux` follow-up)**: Inspect `stream-mux.c`'s adaptive flush / 16 ms pacing window (`stream-mux-paced`) — both `C` (`27.50 ms`) and `D` (`25.45 ms`) incur ~12–14 ms over `A` (`13.35 ms`) and `B` (`13.70 ms`), proving the latency originates in the mux relay / tmux pacing path rather than zstd. An idle interactive keystroke echo must bypass the 16 ms frame timer unconditionally.
   - **WAN 20 MB flood wall time (+20% on D, +55% on B) & WAN echo-under-flood p99 (`738 ms` on D)**: Investigate streaming zstd chunking/backpressure interaction under WAN RTT (why lossless 244 KB zstd causes `fzstd` + xterm.js main-thread saturation + HOL blocking of interactive echo on the shared WS while uncompressed `C` finishes in 4.96 s). Options include bounded server-side flood coalescing before zstd compression, adaptive zstd bypass or level tuning under flood, or priority framing for interactive input/echo.
   - **WAN 9-pane board paint (+345 ms) & CPU (+0.7 pp)**: Investigate why 4p and 16p boards pass on WAN while 9p regresses on both `C` and `D` (likely grid-layout / multi-stream open scheduling or pacing synchronization at 9 streams).
2. **Human gate decision on Local cross-session `p50 < 15 ms`**:
   - As quantified in `p2s-local`, data-plane click-to-buffer is already **`6.2–6.3 ms`** (`< 15 ms`), while the rAF-polled `switch_cross_session_ms` metric is structurally floor-bounded on frame 2 (`32–38 ms`) by 60 Hz vsync (`16.67 ms`) + React/TanStack Router commit (`~15.7 ms`). Only a human reviewer may decide whether to (a) keep the `< 15 ms` gate on rAF (requiring bypassing React/router on switch), or (b) split the gate into click-to-buffer `< 15 ms` + rAF strictly faster than A at p50/p95/p99 (and eliminate the occasional 96 ms r1 outlier).
3. **If an interim low-risk bandwidth improvement is desired on `main` while `stream-mux` stabilizes**:
   - Note that **`B` (`legacy/zstd`)** preserves `legacy` PTY semantics, requires zero tmux release, passes Local Idle Echo (`13.7 / 35.4 ms`), and cuts TUI/flood bytes 11–32× — though it would still need the WAN 20 MB flood wall-time (+54.5%) and WAN 4p/9p board paint (+10–21%) behavior reviewed before enabling by default.

### Remaining Risks

- **Deferred scope still unaddressed**: History/scrollback (`OP_HISTORY` / `OP_SEARCH`), observer non-sizing viewers (Phase 3), and renderer replacement remain deferred as planned.
- **No `shllai/tmux` CI matrix**: `shllai/tmux#6` merged on `hexokit-perf` without automated GitHub Actions checks; any future `stream-mux.c` fix for idle echo should carry targeted C/shell latency assertions.
- **Main-thread decode pressure under zstd**: `flood_tui_5s` `main_thread_pct` sits at `99.4–99.5%` on D (vs `95.8–96.1%` on A), leaving minimal headroom on lower-powered client devices or under concurrent TUI + interactive typing (evidenced by WAN `echo_under_flood_ms` p99 reaching `737.81 ms` on D vs `268.67 ms` on C).
- **Single-host synthetic WAN**: Results reflect 8-core Linux x64 with synthetic `tc` 100 ms RTT / 20 Mbit/s loopback shaping; real Tailscale / cellular jitter, packet loss, and macOS/mobile Chromium WebGL limits were not measured here.

---

*Promotion held. Defaults preserved. Stopping here for human G2 review.*
