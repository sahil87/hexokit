# Phase 1B (Fix Regressions + Benchmark Floor) & Phase 2A/2B (Frame Pacing + WS zstd) on `hexokit-perf`

> Executable follow-on plan, written 2026-12-19 from the Phase 1 benchmark audit in
> [`26-12-19-phase1-stream-mux-findings.md`](./26-12-19-phase1-stream-mux-findings.md) and
> Phase 2 of [`26-12-18-tmux-xterm-performance-master.md`](./26-12-18-tmux-xterm-performance-master.md).
>
> **All work targets the paired `hexokit-perf` branches — NEVER `main` or `shllai/tmux`'s `hexokit`:**
> - **`hexokit`**: `/home/sahil/code/shllai/hexokit` — base branch **`hexokit-perf`** (currently `ef313be29`)
> - **`shllai/tmux`**: `/home/sahil/code/shllai/tmux` — base branch **`hexokit-perf`** (currently `49609c52` / `v3.8a-hk7`)
>
> Production users stay on `hexokit/main` + `shllai/tmux v3.8a-hk5` (`Latest`) for the duration of
> this iteration. Any experimental tmux releases cut from `hexokit-perf` MUST remain `-hk<N>`
> **Pre-releases** (`v3.8a-hk8`, etc. — never `-hp*`, which breaks `internal/tmux/version.go` and
> `shll-cli`).
>
> **Status (2026-12-19).** Ready for operator execution on `hexokit-perf`.

---

## Problem

Phase 1 (`stream-mux`) eliminated 100% of per-stream `tmux attach-session` child processes and
kernel PTYs, cut daemon flood CPU by **66%** (`50% → 17%`), and cut idle echo p99 by **72%**
(`136 ms → 38 ms`). However, the PR #1486 benchmark also surfaced four concrete gaps that must be
closed before `stream-mux` replaces legacy PTY attach in production:

1. **Benchmark switch measurement is masked by a ~350 ms UI/harness floor.**
   `playwright.bench.config.ts` enables View Transitions (`reducedMotion: "no-preference"`), so
   every switch trial pays the ~180 ms slide animation + snapshot capture + Playwright click
   overhead — making `same-session`, `cross-session`, `legacy`, and `mux` all read ~375 ms on
   localhost.
2. **Regression R1 — WAN `Switch isolated` p95/p99 regressed from `571 ms → 3148 ms` (+451%).**
   Switching between tabs carrying foreign `isolate: true` tiles stalled for ~2.5 s on ≥1 of 20
   trials under 100 ms RTT.
3. **Regression R2 — Board 4p/9p renderer CPU bumped from `7–8% → 13–13.5%` (and 16p paint-all `+102 ms`).**
   `stream-mux.c` flushes uncoalesced micro-chunks on every libevent tick and runs per-virtual-client
   status timers, increasing WebSocket frame wakeups on multi-pane boards.
4. **TUI floods and WAN bandwidth are not yet accelerated.**
   5 s 60 fps TUI redraws still ship ~632 KB uncompressed (`67.5 msg/s`, 23.5% renderer CPU) and
   20 MB `cat` still ships 17.6 MB uncompressed. Adding **60 Hz frame coalescing** in `stream-mux.c`
   and **streaming zstd** on `/ws/terminals` delivers the drastic user-visible & Tailscale speedup.

---

## Target Outcomes (Exit Criteria Before Considering Promotion to `main`)

| Metric | Phase 1 `legacy` (`hk5`) | Phase 1 `mux` (`hk7`) | Target after this plan (`hexokit-perf`) |
|---|---:|---:|---|
| Localhost cross-session switch p50 (data-plane, `reducedMotion: reduce`) | ~60–150 ms *(unmasked)* | *(unmasked)* | **< 15 ms** (and strictly faster than `legacy` at p50/p95/p99) |
| **WAN `Switch isolated` p95 / p99** (100 ms RTT) | 571 / 603 ms | 3148 / 3165 ms *(bug)* | **≤ legacy** (zero multi-second stalls, 0 outliers > 1 s) |
| **Board 4p / 9p / 16p renderer CPU & paint-all** | 7–10% · 1.8–1.9 s | 11–13.5% · 1.8–2.0 s | **≤ legacy** at every pane count (`0` attach procs, `0` PTY FDs) |
| **Flood 5s 60 fps TUI — WS KB & renderer CPU** | 632 KB · 22.6% | 632 KB · 23.5% | **≥ 5× fewer WS KB** (zstd + pacing) & **lower renderer CPU** |
| **Flood 20 MB `cat` — WS KB, wall time, daemon CPU** | 19.4 MB · 1618 ms · 50% | 17.6 MB · 1472 ms · 17% | **≥ 5× fewer WS KB**, faster wall time, daemon CPU ≤ 20% |
| **Idle echo p50 / p99 (localhost)** | 21.6 / 135.9 ms | 21.6 / 37.6 ms | **p50 ≤ 21 ms, p99 ≤ 40 ms** (frame coalescing MUST NOT delay small interactive echoes!) |

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Base branches for ALL steps | **`hexokit-perf`** in both `/home/sahil/code/shllai/hexokit` and `/home/sahil/code/shllai/tmux` | Keeps `hexokit/main` and `tmux/hexokit` (`v3.8a-hk5`) 100% untouched for normal releases while we iterate over the next week |
| Version naming for experimental tmux builds | **Keep `-hk<N>`** (`v3.8a-hk8`, etc., Pre-release only) — **NEVER `-hp*`** | `internal/tmux/version.go` (`parseVersionToken`), `HasBuiltinKillServerGuard()`, `scripts/release.sh`, and `shll-cli` strictly require `-hk<N>` |
| Switch benchmark un-masking | Measure primary switch workload under `reducedMotion: "reduce"` + in-page click-to-buffer timestamps, and dump WS frame traces for any trial > 500 ms | Removes the ~180 ms View Transition slide + Playwright IPC floor that hid true data-plane switch speed, and makes future tail stalls immediately diagnosable |
| Interactive echo vs flood pacing rule in `stream-mux.c` | **Adaptive flush (mirrors `terminal-client.tsx`):** small idle chunks (≤ 256 B, not inside `\x1b[?2026h…l` sync update, first flush in current 16 ms window) flush **immediately**; larger chunks, synchronized updates, and repeated bursts coalesce on a per-client **16 ms (~60 Hz) frame timer** (capped at 32 ms max hold for unclosed `\x1b[?2026h`) | Keeps keystroke echo latency zero-overhead while collapsing 60 fps TUI redraws and build floods inside C before frames hit the Unix socket or WebSocket |
| WebSocket compression on `/ws/terminals` | **Per-connection streaming zstd** negotiated via query/subprotocol (e.g. `/ws/terminals?enc=zstd` or header/control ack), using `github.com/klauspost/compress/zstd` (speedest/default level) in Go and a lightweight streaming zstd decoder (or `fzstd`/WASM stream) in the browser — with transparent uncompressed fallback | Cuts ANSI/TUI wire traffic 5–15× over Tailscale/cellular with sub-millisecond latency; zero breakage for older clients or plain WS tools |
| `RK_TERMINAL_MUX` default on `hexokit-perf` | Keep `RK_TERMINAL_MUX` defaulting to `legacy` (opt-in via `auto`/`mux`) until Gate `G2` passes and we deliberately flip it before merging to `main` | Preserves safe A/B benchmarking (`--relay legacy` vs `--relay mux`) throughout the experiment |

---

## Rules for the Operator Executing This Plan

1. **Plan group:** Pass `--group hexokit-perf-phase2` on every `xk operator autopilot queue` call for this plan.
2. **EVERY entry MUST set `"base": "hexokit-perf"`:**
   - Never base any step on `main` (in `hexokit`) or `hexokit` (in `shllai/tmux`). Every PR targets `hexokit-perf` in its respective repository!
3. **Absolute repo paths & plain flag:**
   - `P2-B1`, `P2-H1`, `P2-H2`: repo `/home/sahil/code/shllai/hexokit`, `"base": "hexokit-perf"` (normal fab pipeline).
   - `P2-TM1`: repo `/home/sahil/code/shllai/tmux`, `"base": "hexokit-perf"`, `"plain": true` (no `fab/`).
4. **Explicit `depends_on` arrays:**
   - `P2-B1`: `depends_on: []` (Wave 1, parallel with `P2-TM1`)
   - `P2-TM1`: `depends_on: []` (Wave 1, parallel with `P2-B1`)
   - `P2-H1`: `depends_on: ["p2-b1", "p2-tm1"]` (Wave 2 — serialized in `hexokit`)
   - `P2-H2`: `depends_on: ["p2-h1"]` (Wave 3 — serialized in `hexokit`)
   - `G2`: **user gate** (do not merge `hexokit-perf` → `main` or promote any tmux release automatically!).
5. **Merge mode:** `merge-auto` onto `hexokit-perf` (safe because `hexokit-perf` is an isolated experimental branch in both repos!) so `P2-B1` + `P2-TM1` → `P2-H1` → `P2-H2` can execute completely unattended, stopping at `G2` with full Before/After benchmark tables for human review.
6. **Never touch live `xk serve`, user tmux servers, or `main` / `v3.8a-hk5`:** All tests and `just bench-terminal` runs execute on the isolated worktree rig using a locally built `tmux` from `/home/sahil/code/shllai/tmux` (`hexokit-perf`).

---

## Steps

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **P2-B1** | `/home/sahil/code/shllai/hexokit` (`base: hexokit-perf`) | Fix `just bench-terminal` switch floor (`reducedMotion: "reduce"` + in-page click→paint timing), add outlier (>500 ms) WS frame trace logging, add per-board WS `msg/s` & `kB/s` metrics + longer board settle/sample window, and record clean unmasked baseline | — | M | — |
| **P2-TM1** | `/home/sahil/code/shllai/tmux` (`base: hexokit-perf`, `plain: true`) | Root-cause & fix R1 (WAN `Switch isolated` 2.5 s stall) and R2 (Board 4p/9p micro-frame churn / per-client `status_timer_start`) in `stream-mux.c`; implement Phase 2A adaptive 60 Hz frame pacing & `\x1b[?2026h/l` synchronized-output batching (`stream-mux-paced` in `#{hexokit_features}`); add C/shell regression tests | — | XL | — |
| **P2-H1** | `/home/sahil/code/shllai/hexokit` (`base: hexokit-perf`) | Fix any Go/frontend side of R1 (`isolate: true` foreign tile switch/open race under WAN RTT in `terminals_ws.go` / `terminal-client.tsx` / `internal/tmuxmux`), parse `Features.StreamMuxPaced`, verify zero WAN isolated stalls & Board CPU ≤ legacy with `just bench-terminal` (localhost + `--wan`) | `P2-B1`, `P2-TM1` | L | — |
| **P2-H2** | `/home/sahil/code/shllai/hexokit` (`base: hexokit-perf`) | Implement Phase 2B streaming zstd compression on `/ws/terminals` (Go `klauspost/compress/zstd` + browser streaming decoder, negotiated with clean uncompressed fallback), verify unit/race/e2e tests + full `just bench-terminal` (localhost + `--wan`) `legacy` vs `mux+paced+zstd` table in PR body | `P2-H1` | L | — |
| **G2** | `hexokit` + `shllai/tmux` | **Review benchmark results on `hexokit-perf`:** verify every exit criterion in Target Outcomes is met; decide whether to (a) cut/promote `v3.8a-hk8` & merge `hexokit-perf` → `main` (flipping default to `auto`), or (b) continue on `hexokit-perf` into Phase 2C (`OP_HISTORY` / `OP_SEARCH`) + Phase 3 (`observer` non-sizing viewers) | `P2-H2` merged | S | **user gate** |

### Dependency Graph

```
Wave 1 (parallel on hexokit-perf)          Wave 2 (hexokit-perf)             Wave 3 (hexokit-perf)          Review Gate
─────────────────────────────────          ─────────────────────             ─────────────────────          ───────────
[P2-B1: fix bench switch floor & traces] ─┐
                                          ├─▶ [P2-H1: R1/R2 hexokit fixes ─▶ [P2-H2: /ws/terminals zstd  ─▶ [G2: human review
[P2-TM1: tmux R1/R2 fix + 60Hz pacing]   ─┘    + WAN & Board verification]    + full Before/After bench]     & promote decision]
```

---

## Briefs

### P2-B1 Brief — `hexokit` (`base: hexokit-perf`): Unmask Switch Latency & Add Stall Diagnostics in `just bench-terminal`

**Target repo:** `/home/sahil/code/shllai/hexokit` (`base: hexokit-perf`)
**Proposed change slug:** `bench-terminal-unmask-switch-and-traces`

1. **Remove the ~350 ms View-Transition / Playwright floor from the `switch` workload (`app/frontend/playwright.bench.config.ts` & `app/frontend/tests/bench/terminal-bench.spec.ts`):**
   - Run the `switch` workload with `reducedMotion: "reduce"` (or a dedicated Playwright project / `page.emulateMedia({ reducedMotion: "reduce" })` before the switch trials) so `document.startViewTransition` does not add 180 ms of cosmetic slide animation to every measurement.
   - Stamp `t0` **in-page** (`performance.now()` inside the sidebar row's click dispatch / `page.evaluate(() => { window.__rkSwitchStart = performance.now(); btn.click(); })` or a capture-phase click listener) and stop the clock at the exact in-page `performance.now()` when `targetMarker` appears in `window.__rkTerminals[targetTermWindowId].buffer.active` — removing Playwright IPC & actionability latency from the latency distribution.
   - Keep `mask_rate` tracking intact.
2. **Add automatic outlier diagnostics (>500 ms):**
   - Capture the last 30 `/ws/terminals` control ops + binary frame sizes/timestamps via CDP (`Network.webSocketFrameSent` / `Network.webSocketFrameReceived`) during each switch trial.
   - Whenever any trial exceeds `500 ms`, print a concise timeline (`+0ms send switch/open`, `+102ms recv opened`, `+2510ms recv data(1420B)`, etc.) to stdout AND save it under `outliers[]` in the benchmark JSON — making R1 (and any future WAN stall) immediately self-diagnosing!
3. **Improve Board scaling instrumentation (`board_scale`):**
   - Increase `BOARD_SETTLE_MS` from `1_000` → `2_000` ms and `BOARD_CPU_SAMPLE_MS` from `2_000` → `4_000` ms to eliminate startup-burst noise.
   - Record `ws_msg_per_sec` and `ws_kb_per_sec` alongside `renderer_cpu_pct`, `attach_procs`, `pty_fds`, `paint_all_ms`, and `webgl_count / dom_fallback_count` in each `board_scale` entry and in `scripts/bench-terminal-report.mjs` (updating `scripts/bench-terminal-report.test.mjs`).
4. **Verification:**
   - Run `node --test scripts/bench-terminal-report.test.mjs`, `just lint`, `just test-backend`.
   - Run `just bench-terminal --only switch,board --relay legacy` and confirm localhost `switch_same_session_ms` drops out of the ~375 ms View-Transition floor into real sub-50 ms data-plane numbers! Open PR against **`hexokit-perf`**.

---

### P2-TM1 Brief — `shllai/tmux` (`base: hexokit-perf`, `plain: true`): Fix R1/R2 & Add Adaptive 60 Hz Frame Pacing

**Target repo:** `/home/sahil/code/shllai/tmux` (`base: hexokit-perf`, default branch for this plan)

1. **Diagnose & fix R1 (`isolate: true` / multi-stream switch stall under latency):**
   - Audit `stream-mux.c` (`stream_mux_handle_open`, `stream_mux_handle_switch`, `stream_mux_flush_client`, `stream_mux_write_cb`, `stream_mux_window_killed`) and `screen-redraw.c` / `server-client.c` hooks for `CLIENT_STREAM_MUX` + `mux_pinned_window`:
     - Verify why an isolated virtual client (`args.isolate == 1`) opening or switching concurrently with a home virtual client can miss or delay its initial screen flush (check: `recalculate_sizes_now(1)` clearing/deferring redraw flags, `mux->write_event` `EV_WRITE` re-arming when `STREAM_MUX_OUT_HIGH` is hit, `c->redraw_scene` stale state on `OP_SWITCH`, `evbuffer_drain(c->tty.out)` interaction with `server_client_redraw_now`, and `OP_OPEN` replacing an existing `stream_id` vs rapid `OP_CLOSE` + `OP_OPEN`).
     - Ensure `OP_OPEN` and `OP_SWITCH` with `isolate: true` ALWAYS guarantee a complete, atomic initial paint on the very next flush with zero dependence on `status_timer_start` or future pane output.
2. **Fix R2 & implement Phase 2A — Adaptive 60 Hz Frame Pacing + `\x1b[?2026h/l` Batching:**
   - Replace immediate uncoalesced micro-flushes in `stream_mux_flush_all()` with **per-virtual-client adaptive coalescing**:
     - Track `c->mux_last_flush_ms` and a per-client `struct event mux_flush_timer` (16 ms / ~60 Hz).
     - **Immediate interactive path (zero added echo latency):** If a client's `tty.out` has `≤ 256` bytes, is NOT inside a synchronized output sequence (`!(c->tty.flags & TTY_SYNCING)`), and has NOT flushed within the last 16 ms, flush immediately!
     - **Coalesced burst/TUI path:** Otherwise (chunk > 256 B, inside `TTY_SYNCING`, or second flush within the same 16 ms frame), accumulate in `tty.out` (up to `STREAM_MUX_CHUNK_SIZE` / credit bound) and flush once when either `TTY_SYNCING` ends (`\x1b[?2026l`) or the 16 ms frame timer fires (hard cap 32 ms if an app leaves `\x1b[?2026h` open).
   - **Avoid redundant status-bar timer storms on multi-pane boards:** Audit `status_timer_start(c)` for `CLIENT_STREAM_MUX` virtual clients — only redraw status lines when `status` option is actually on AND content actually changed (don't emit identical status-line bytes onto idle virtual clients every second!).
   - Advertise `stream-mux-paced` in `format.c` (`format_cb_hexokit_features` → `"option-notify,no-target,no-pty,stream-mux,stream-mux-paced"`).
3. **Tests & ASan:**
   - Extend `tests/stream-mux.sh` to cover:
     1. Rapid alternating `OP_OPEN` + `OP_CLOSE` + `OP_SWITCH` with `isolate: true` alongside a concurrent home stream (50 iterations, asserting every single open/switch produces its target sentinel within < 100 ms, zero stalls!).
     2. Adaptive pacing: single-byte echo flushes immediately (< 5 ms), while a rapid 100-write burst / `\x1b[?2026h…\x1b[?2026l` TUI frame coalesces into dramatically fewer `OP_DATA` frames than raw writes!
     3. `#{hexokit_features}` includes `stream-mux-paced`.
   - Build with `--enable-asan` (where supported) and pass both `tests/hexokit-features.sh` and `tests/stream-mux.sh` cleanly.
   - Do **NOT** bump release tags or push to `hexokit` branch — open PR targeting **`hexokit-perf`**.

---

### P2-H1 Brief — `hexokit` (`base: hexokit-perf`): End-to-End R1/R2 Fix & WAN / Board Verification

**Target repo:** `/home/sahil/code/shllai/hexokit` (`base: hexokit-perf`, after `P2-B1` + `P2-TM1`)
**Proposed change slug:** `stream-mux-fix-wan-isolated-and-pacing`

1. **Feature probe (`app/backend/internal/tmux/features.go`):**
   - Add `StreamMuxPaced bool` parsed from `"stream-mux-paced"` in `ParseFeatures` (+ unit tests).
2. **Audit & fix any Go/frontend side of R1 (`Switch isolated` under WAN) and R2 (Board WS frame churn):**
   - Build `/home/sahil/code/shllai/tmux` (`origin/hexokit-perf`) locally into a temp dir.
   - Run `just bench-terminal --tmux-bin <built-tmux> --relay mux --wan --only switch,board` using `P2-B1`'s new outlier WS frame tracer!
   - Inspect any remaining outlier > 500 ms on `Switch isolated` (check: `TerminalClient`'s `isolate: true` foreign-tile lifecycle on `hostA → hostB`, `api/terminals_ws.go`'s `attachMuxStream` / `switchStream` `HasSession` pin check adding an unnecessary synchronous tmux round-trip or blocking read loop, `internal/tmuxmux`'s credit replenishment / `Open` lock contention when 2 streams open simultaneously).
   - Fix every Go/frontend cause found (e.g., avoid redundant `HasSession` round-trips when `op.Isolate` is already `true` or cache pin check off hot path; ensure `TerminalClient` foreign-tile switches don't race `close` + `open` against `switchWindow`; verify `pumpMux` doesn't fragment 16 KiB `OP_DATA` frames back down into tiny WS frames).
3. **Tests & Benchmark Gate:**
   - Add Go unit/race tests covering concurrent `OP_OPEN` (home + `isolate: true`) and rapid `OP_SWITCH` under artificial latency in `internal/tmuxmux/` and `api/terminals_ws_test.go`.
   - Run `just lint`, `just test-backend-race`, `just test-frontend`, and targeted Playwright e2e (`window-switch-*`, `board-*`, `connection-budget`).
   - Run `just bench-terminal --tmux-bin <built-tmux> --wan --only switch,echo,board` for `--relay legacy` vs `--relay mux`, confirm:
     - **Zero** multi-second stalls on WAN `Switch isolated` (p95/p99 ≤ legacy!),
     - Localhost cross-session switch p50 strictly beats legacy (target < 15 ms),
     - Board 4p/9p/16p renderer CPU ≤ legacy with `0` attach procs & `0` PTY FDs.
   - Paste the full `### Terminal Benchmark` table into the PR body and open PR against **`hexokit-perf`**.

---

### P2-H2 Brief — `hexokit` (`base: hexokit-perf`): Phase 2B Streaming zstd on `/ws/terminals` + Full Benchmark

**Target repo:** `/home/sahil/code/shllai/hexokit` (`base: hexokit-perf`, after `P2-H1`)
**Proposed change slug:** `terminals-ws-streaming-zstd`

1. **Design & negotiate streaming zstd on `/ws/terminals`:**
   - Client requests compression via query param `/ws/terminals?enc=zstd` (negotiated cleanly: server echoes `{"op":"hello","enc":"zstd"}` — or omits it on older servers so clients degrade transparently to uncompressed binary frames!).
   - **Backend (`app/backend/api/terminals_ws.go` + small helper `app/backend/api/terminals_zstd.go`):**
     - Use `github.com/klauspost/compress/zstd` (`WithEncoderLevel(zstd.SpeedFastest)` / bounded window size e.g. 128 KiB per socket so per-connection RAM stays tiny!).
     - Compress server → client binary data frames cleanly (either per-frame zstd with a shared small dictionary / sliding-window streaming encoder flushed per WS message so every WS binary message decompresses immediately on receipt with zero buffering delay!).
     - **Benchmark-guided threshold:** Skip compression on tiny single-keystroke echo frames (e.g. `payload <= 64 B`, using a 1-byte header flag or frame marker) so interactive echo adds **zero** compression overhead, while full-screen TUI redraws and floods compress **5–15×**!
   - **Frontend (`app/frontend/src/lib/relay-mux.ts`):**
     - Decode compressed inbound binary frames with a minimal zero-bloat zstd decoder (e.g., `fzstd` for framed blocks or a tiny streaming WASM zstd decoder bundled statically in the terminal chunk) and gracefully fall back to uncompressed if `?enc=none` or unsupported.
     - Preserve exact `RelayMux` stream framing, adaptive flush, deferred reset, and `echo-latency` timestamps (`__rkRecvAt`).
2. **Tests:**
   - Backend unit + `-race` tests (`terminals_zstd_test.go`): round-trip decompression, small-frame bypass (≤ 64 B), multi-stream flood compression ratio (assert ≥ 4× on ANSI TUI payload), malformed frame rejection, clean close/memory release.
   - Frontend unit tests (`relay-mux.test.ts`): compressed + uncompressed binary frame dispatch, fallback when server omits `hello`/`enc:zstd`.
   - Full `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`.
3. **Full End-to-End Benchmark & PR Body:**
   - Build `/home/sahil/code/shllai/tmux` (`origin/hexokit-perf`) locally.
   - Run complete `just bench-terminal --tmux-bin <built-tmux>` (ALL workloads: `switch,echo,flood,board,go`, BOTH localhost and `--wan`) comparing:
     - **Before:** `--relay legacy` (baseline PTY, uncompressed)
     - **After:** `--relay mux` (`stream-mux` + 60 Hz adaptive pacing + streaming zstd)
   - Embed both localhost and WAN `### Terminal Benchmark` tables + `just demo window-switch` evidence in the PR body targeting **`hexokit-perf`**.

---

### G2 Brief — Human Review & Promotion Gate *(User Gate)*

After `P2-H2` merges into `hexokit-perf`, review the combined Phase 1 + Phase 2A/2B benchmark
report against the **Target Outcomes** table above and decide:
- **Path A (Ship now):** Cut `v3.8a-hk8` from `shllai/tmux` `hexokit-perf`, test as Pre-release,
  then merge `hexokit-perf` → `hexokit` + `just promote`, merge `hexokit/hexokit-perf` → `main`
  (flipping `RK_TERMINAL_MUX` default to `auto` and pinning `3.8a-hk8` in `pinned-version.env`).
- **Path B (Keep iterating on `hexokit-perf`):** Proceed directly into Phase 2C (`OP_HISTORY` lazy
  scrollback + `OP_SEARCH` C-side regex search) and Phase 3 (`observer` non-shrinking viewers) on
  the paired `hexokit-perf` branches before promoting.
