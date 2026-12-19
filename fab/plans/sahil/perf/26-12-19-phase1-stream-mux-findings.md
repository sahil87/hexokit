# Phase 1 (`stream-mux`) Benchmark Findings & Regression Analysis

> Recorded 2026-12-19 after overnight execution of Phase 1 (`H1` `#1482`, `TM1` `shllai/tmux#5` /
> `v3.8a-hk7`, `H2` `#1485`, `H3` `#1486`).
>
> **Current repo isolation state (as of 2026-12-19):**
> - **Stable production baseline:** `shllai/hexokit` `main` (`ecfb8e220`, `H2`/`H3` reverted, `H1`
>   benchmark harness retained) + `shllai/tmux` `hexokit` (`45ca0c98`, `v3.8a-hk5` as GitHub
>   `Latest` and `https://shll.ai/versions.json` `"latest": "3.8a-hk5"`).
> - **Active perf experiment branches:** `shllai/hexokit` `hexokit-perf` (`ef313be29`) +
>   `shllai/tmux` `hexokit-perf` (`49609c52`, `v3.8a-hk7` demoted to GitHub Pre-release).

---

## Raw Benchmark Results (PR #1486 — `legacy` PTY vs `stream-mux` on `3.8a-hk7`)

Environment: `linux/x64 (8 CPUs)`, same `hexokit` commit (`55b4a6277` + `H3`), flipping
`RK_TERMINAL_MUX=legacy` vs `RK_TERMINAL_MUX=mux`.

### Localhost Pass

| Metric | Legacy PTY | `stream-mux` | Delta | Verdict |
|---|---:|---:|---:|---|
| Switch same-session p50 / p95 / p99 (ms) | 376.5 / 412.9 / 431.3 | 377.4 / 411.7 / 414.5 | +0.9 / −1.3 / −16.8 | **Masked by harness floor** |
| Switch cross-session p50 / p95 / p99 (ms) | 372.9 / 377.5 / 386.7 | 371.4 / 395.8 / 409.3 | −1.5 / +18.3 / +22.6 | **Masked by harness floor** |
| Switch isolated p50 / p95 / p99 (ms) | 361.9 / 446.5 / 454.1 | 368.7 / 465.4 / 504.4 | +6.8 / +18.9 / +50.3 | Slight tail creep (see R1) |
| **Echo idle p50 / p95 / p99 (ms)** | 21.6 / 43.9 / 135.9 | **21.6 / 27.1 / 37.6** | −0.1 / **−38.2%** / **−72.3%** | **Big win (tail latency)** |
| Echo under flood p50 / p95 / p99 (ms) | 19.8 / 21.1 / 25.3 | 20.2 / 21.5 / 27.3 | +0.4 / +0.4 / +2.0 | Flat (noise) |
| **Flood 20 MB `cat` wall (ms)** | 1618 | **1472** | **−146 (−9.0%)** | **Win** |
| **Flood 20 MB `cat` WS (KB)** | 19375.0 | **17643.8** | **−1731.2 (−8.9%)** | **Win** |
| **Flood 20 MB `cat` daemon CPU (%)** | 50.0 | **17.0** | **−33.0 (−66.0%)** | **Huge win (3× lower)** |
| Flood 20 MB `cat` tmux CPU (%) | 49.4 | 48.2 | −1.2 (−2.4%) | Flat (still VT re-encoding) |
| Flood 5s 60fps TUI WS (KB · msg/s) | 631.8 · 65.2 | 631.9 · 67.5 | +0.1 · +2.3 | Flat (needs Phase 2) |
| Flood 5s 60fps TUI renderer / main (%) | 22.6 / 12.1 | 23.5 / 12.8 | +0.9 / +0.7 | Flat (needs Phase 2) |
| **Board 1 / 4 / 9 / 16p attach procs** | 1 / 4 / 9 / 16 | **0 / 0 / 0 / 0** | **−100%** | **Huge win** |
| **Board 1 / 4 / 9 / 16p PTY FDs** | 1 / 4 / 9 / 16 | **0 / 0 / 0 / 0** | **−100%** | **Huge win** |
| Board 1 / 4 / 9 / 16p paint-all (ms) | 1670 / 1828 / 1865 / 1903 | 1716 / 1815 / 1883 / 2005 | +46 / −13 / +18 / **+102** | Slight 16p creep (R2) |
| Board 1 / 4 / 9 / 16p renderer CPU (%) | 7.5 / 7.0 / 8.0 / 10.0 | 8.0 / **13.0** / **13.5** / 11.0 | +0.5 / **+6.0** / **+5.5** / +1.0 | **Regression at 4p/9p (R2)** |
| Board WebGL / DOM count | 0 / 1, 4, 9, 16 | 0 / 1, 4, 9, 16 | — | Headless DOM fallback |

### WAN Pass (100 ms RTT / 20 Mbps via `--wan`)

| Metric | Legacy PTY | `stream-mux` | Delta | Verdict |
|---|---:|---:|---:|---|
| Switch same-session p50 / p95 / p99 (ms) | 493.0 / 497.1 / 520.8 | 493.5 / 510.6 / 522.8 | +0.5 / +13.5 / +2.1 | Flat (masked by floor) |
| **Switch cross-session p50 / p95 / p99 (ms)** | 459.7 / 477.7 / 488.4 | **443.4 / 458.9 / 459.6** | **−16.3 / −18.8 / −28.9** | **Win (−3.5% to −5.9%)** |
| **Switch isolated p50 / p95 / p99 (ms)** | 472.1 / 571.0 / 602.7 | 505.0 / **3147.8** / **3165.2** | +32.8 / **+2576.7 (+451%)** / **+2562.5 (+425%)** | **CRITICAL REGRESSION (R1)** |
| Echo idle p50 / p95 / p99 (ms) | 104.8 / 123.6 / 187.9 | 104.9 / 124.8 / 172.5 | +0.1 / +1.2 / −15.4 | Slight p99 win |
| Echo under flood p50 / p95 / p99 (ms) | 102.7 / 112.8 / 116.2 | 103.2 / 109.2 / 113.0 | +0.5 / −3.6 / −3.1 | Flat / slight tail win |

---

## Root-Cause Diagnosis

### 1. Why Tab Switch Looked Flat (~372–377 ms on Both Legacy & Mux)
Notice that `Switch same-session` (`376.5 ms`) and `Switch cross-session` (`372.9 ms`) are
virtually identical — even though same-session never spawns a PTY in legacy mode.

- `app/frontend/playwright.bench.config.ts` sets `contextOptions: { reducedMotion: "no-preference" }`.
- Every click in `runSidebarSwitchTrial` therefore runs `document.startViewTransition()`
  (DOM snapshot capture + 180 ms CSS slide animation) PLUS Playwright's `row.click()`
  actionability/stability checks (~30–60 ms) PLUS cross-process `performance.now()` + `rAF`
  polling.
- That **~350 ms UI/harness floor** completely hides the true data-plane difference between
  a legacy `ResolveWindowSession` + `SelectWindowInSession` + `fork/exec tmux attach-session` +
  PTY + DA1/DA2 handshake vs an in-place `OP_SWITCH`.
- **Action:** Measure data-plane switch latency with `reducedMotion: "reduce"` (skipping the
  180 ms cosmetic slide) and stamp `t0` inside the browser right when the click dispatches,
  stopping the clock the instant the target sentinel glyph enters `xterm`'s active buffer.

### 2. Regression R1 — WAN `Switch isolated` p95/p99 Spiked to 3.15 s (+451%)
At least 1–2 of the 20 foreign/borrowed-tile switches under 100 ms RTT stalled for **~2.5 s** on
`stream-mux` (and localhost `Switch isolated` p99 also crept `+50 ms`).

**Prime suspects to trace first (in `origin/hexokit-perf`):**
1. **Isolated foreign tile lifecycle (`terminal-bench.spec.ts` `hostA`/`hostB` with `h(tty, isoA/tty)` → `h(tty, isoB/tty)`):**
   - `isoA` and `isoB` live in the *same* foreign session `bench-iso-for-<ts>`, while the host
     tab switches from `hostA` to `hostB`. Inspect whether the foreign `TerminalClient` with
     `isolate: true` is unmounting/remounting (`close` + `open`), riding, or firing `switchWindow`,
     and whether `RelayMux` / `terminals_ws.go` races `close` + `open` or `SwitchAsync` + `HasSession`
     under 100 ms RTT.
2. **Initial paint suppression / redraw race in `stream-mux.c` (`stream_mux_handle_open` / `stream_mux_handle_switch`):**
   - Both handlers call `recalculate_sizes_now(1)`, drain `c->tty.out`, send `OP_OPENED`, then
     call `server_client_redraw_now(c)` + `stream_mux_flush_client(c)`.
   - Under concurrent `OP_OPEN` (home tty + foreign `isolate: true` tty arriving together) or rapid
     `OP_CLOSE` + `OP_OPEN`, check whether `mux_pinned_window` redraws are skipped/deferred until
     a later timer tick, whether `evbuffer_drain` drops bytes queued by `recalculate_sizes_now`,
     or whether `STREAM_MUX_OUT_HIGH` / `mux_credit` stalls flush without re-arming `EV_WRITE`.
3. **Observability gap:** `terminal-bench.spec.ts` currently logs only aggregate percentiles, not
   per-trial outlier traces. Recording WS frame timestamps for any switch > 500 ms will pinpoint
   the exact millisecond where the 2.5 s stall happens (client → Go vs Go → tmux vs tmux → Go).

### 3. Regression R2 — Board 4p/9p Renderer CPU (`7–8% → 13–13.5%`) & 16p Paint-All (`+102 ms`)
**Prime suspects:**
1. **Uncoalesced micro-frames from `stream_mux_flush_all()`:**
   - Every libevent tick drains whatever tiny bytes landed in `c->tty.out` into separate
     `OP_DATA` frames → separate WebSocket binary frames → extra `xterm.js` wakeups on a
     multi-pane board (notice `Flood 5s 60fps TUI WS msg/s` also rose slightly from 65.2 → 67.5).
2. **Per-virtual-client `status_timer_start(c)` + `recalculate_sizes_now(1)` broadcast:**
   - Every virtual client on a 4p/9p/16p board starts its own tmux status-bar timer and calls
     `recalculate_sizes_now(1)` on open, triggering redundant redraws across sibling clients
     inside the 2 s `BOARD_CPU_SAMPLE_MS` window.
3. **Sampling window bias:** `BOARD_CPU_SAMPLE_MS` is only 2 s right after `BOARD_SETTLE_MS` (1 s);
   extending settle + sample windows (or sampling WS `msg/s` and `kB/s` per board size) will
   separate real framing overhead from burst-timing jitter.

### 4. Why Phase 2 Is Needed for the "Drastic" Perceived Speedup
Phase 1 (`stream-mux`) proved the **substrate works** (0 attach procs, 0 PTYs, −66% daemon CPU,
−72% idle echo p99), but the user-visible wall-clock wins on TUI floods and Tailscale WAN were
intentionally still ahead in Phase 2:
- Tmux still emits every intermediate TUI redraw frame without 60 Hz pacing.
- `/ws/terminals` still ships uncompressed ANSI (~632 KB for 5 s TUI, ~17.6 MB for 20 MB `cat`).
- Fixing **R1 + R2**, fixing the **benchmark switch floor**, and shipping **Phase 2A (frame
  pacing + coalescing in `stream-mux.c`) + Phase 2B (streaming zstd on `/ws/terminals`)** on
  `hexokit-perf` is what turns a good daemon cleanup into an unmistakable, drastic UX & WAN win.
