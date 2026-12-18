# Phase 1 — `just bench-terminal` Harness & Binary `stream-mux` (`no-attach-pty` + Atomic Snapshot)

> Executable plan (Phase 1 of [`26-12-18-tmux-xterm-performance-master.md`](./26-12-18-tmux-xterm-performance-master.md)),
> written 2026-12-18 from a `/fab-discuss` session in `hexokit`.
> Spans **`hexokit`** (`/home/sahil/code/shllai/hexokit`, default branch `main`) and **`shllai/tmux`**
> (`/home/sahil/code/shllai/tmux`, default branch `hexokit`, currently at `v3.8a-hk6`).
>
> **Status (2026-12-18).** Ready for **unattended overnight operator execution**.
> Wave 1 launches **`H1`** (`hexokit`) and **`TM1`** (`shllai/tmux`) in parallel with zero
> dependencies. Wave 2 (**`H2`**) and Wave 3 (**`H3`**) then run sequentially in `hexokit`
> overnight, producing real Before/After `just bench-terminal` measurements in the PR body.
> Morning checkpoint: human executes **`TR`** (`shllai/tmux v3.8a-hk7` release), then queues
> **`H4`** to bump `configs/tmux/pinned-version.env` and lock `stream-mux` into CI.

---

## Problem

1. **No unified terminal-stack benchmark or PR-body measurement contract.**
   HexoKit has piecemeal perf scripts (`echo-latency.spec.ts`, `sync-latency.spec.ts`,
   `just perf-idle-cpu`, `scripts/gui-perf-link.sh`), but no single command that benchmarks
   tab-switch time-to-first-paint, interactive echo, output floods, WAN behavior, and multi-pane
   board scaling together and prints a deterministic `Before | After | Delta` Markdown table for
   every tmux or tmux+hexokit PR body.
2. **Per-stream `tmux attach-session` + kernel PTYs dominate terminal latency and resource usage.**
   In `app/backend/api/terminals_ws.go`, every open browser terminal stream still runs:
   - `ResolveWindowSession` + `SelectWindowInSession` (or `EnsureIsoSession`, spawning a hidden
     `_rk-iso-*` tmux session + `link-window` + placeholder kill + `destroy-unattached`)
   - `fork/exec tmux attach-session` + `creack/pty` kernel PTY allocation
   - `daFilter` (`terminals_da.go`) scanning PTY bytes to intercept & spoof tmux's DA1/DA2 probes
   - Full teardown + re-fork on every cross-session tab switch (~50–300 ms, which is why the
     frontend needs the 300 ms confirmation-gated switch mask).
   A 16-pane board spawns 16 child `tmux attach-session` processes + 16 kernel PTYs + up to 16
   `_rk-iso-*` / `_rk-pin-*` sessions.

---

## Goal

| Metric / Property | Before (`3.8a-hk5` PTY relay) | After (`3.8a-hk7` `stream-mux`) |
|---|---|---|
| Child `tmux attach-session` processes per N open streams | `N` processes + `N` kernel PTYs | **0 attach processes, 0 kernel PTYs** (1 persistent plain-pipe mux per server) |
| Isolated / borrowed / board stream setup | Hidden `_rk-iso-*` session + `link-window` | **Native `window_id` pin on virtual client** (zero hidden sessions) |
| DA1/DA2 query round-trip & `daFilter` scanning | Active on every stream | **Eliminated** (pre-declared `xterm-256color` capabilities on virtual client) |
| Cross-session tab switch time-to-first-paint (local) | ~50–300 ms (fork + PTY + redraw) | **< 10 ms** (in-place `OP_SWITCH` + synchronized atomic snapshot) |
| Stock `tmux` / pre-`hk7` server compatibility | Baseline | **100% preserved** via `#{hexokit_features}` `stream-mux` feature probe |
| Every tmux / tmux+hexokit PR body | Ad-hoc notes | **Standardized `just bench-terminal` Before/After Markdown table** |

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Multiplexer architecture inside `shllai/tmux` | **Virtual `struct client`s over one persistent plain-pipe binary mux (`tmux [-L <sock>] stream-mux`, or `-C` binary flag) per server** — NOT octal `%output` parsing and NOT bypassing tmux's screen compositor yet | Preserves 100% of tmux features out of the box (multi-pane windows, pane borders, copy-mode, mouse, `Ctrl+S` prefix, OSC 8/52/9;4, `list-clients`, sizing) while eliminating 100% of per-stream child processes, kernel PTYs, `daFilter`, and `_rk-iso-*` sessions. Also provides the clean binary transport for Master Plan Phases 2–5 |
| Capability detection | Advertise `stream-mux` in `#{hexokit_features}` (`"option-notify,no-target,no-pty,stream-mux"`) and probe per running server via `tmux.ServerFeatures(ctx, server)` | Allows an upgraded HexoKit daemon to talk `stream-mux` to `>= 3.8a-hk7` servers and seamlessly fall back to legacy PTY attach on stock or pre-`hk7` running servers — and enables side-by-side A/B feel testing with two tmux servers under one daemon |
| Initial paint atomicity | Every `OP_OPEN` and `OP_SWITCH` emits `OP_OPENED` strictly before the first `OP_DATA`, and wraps the initial full-screen redraw in synchronized output (`\x1b[?2026h ... \x1b[?2026l`) | Guarantees zero data-before-`opened` race and single-frame atomic paint in `xterm.js` with zero blank-frame flicker |
| Per-stream backpressure (anti-HOL) | **Per-stream byte-credit window** (`INITIAL_CREDIT = 65536`, replenished by Go via `OP_CREDIT`) integrated with tmux's `TTY_BLOCK` mechanism | Prevents one flooding stream (`yes` / `cat`) from filling the shared Unix pipe and stalling interactive sibling streams, and gets tmux's native C-level redraw coalescing under load for free |
| Viewer attribution (`list-clients`) | Virtual clients carry a unique `c->name` (`mux-<muxPid>-<streamId>`) exposed in `list-clients`; `attachRegistry` indexes by both PID (legacy) and client name (`stream-mux`) | Keeps sidebar viewer chips, device class, idle time, and `Fit to viewers` working identically with zero regressions |
| Runtime A/B / rollback escape hatch | Backend env `RK_TERMINAL_MUX=auto\|mux\|legacy` (default `auto`) + optional client query param `?relay=legacy` (dev/benchmark A/B only) | Enables deterministic apples-to-apples `just bench-terminal` comparison (legacy PTY vs `stream-mux`) on the same binary, plus instant side-by-side feel testing |
| Benchmark recipe & PR-body contract | Single `just bench-terminal` recipe (`scripts/bench-terminal.sh`), JSON output in `.bench/`, `--before [<ref>]` detached-worktree A/B mode (reusing `scripts/demo.sh`'s `RK_E2E_APP_ROOT` pattern), `--wan` via `scripts/gui-perf-link.sh`, printing a paste-ready Markdown PR-body table | Gives every Phase 1–5 PR objective, repeatable Before/After numbers without inventing new rig infrastructure |
| Overnight cross-repo testing (`TM1` → `H2`/`H3`) | `H2` and `H3` test live `stream-mux` locally by building `/home/sahil/code/shllai/tmux` into a temp dir (or reading `RK_BENCH_TMUX_BIN`), while CI stays green on `3.8a-hk5` (feature-gated) until `TR` releases `v3.8a-hk7` and `H4` bumps the pin | Eliminates any human release bottleneck overnight while keeping `main` CI 100% green at every commit |

---

## Frozen Contracts

### Contract A — `shllai/tmux` Binary `stream-mux` Protocol v1

#### 1. Invocation & Startup Handshake
- Command: `tmux [-L <server> | -S <socket>] stream-mux` (new subcommand / client mode registered in `tmux.c` / `client.c`, communicating over plain `stdin` / `stdout` pipes — zero PTY, `TMUX`/`TMUX_PANE` scrubbed, never resurrects a dead server: if no server is running on the target socket, exits non-zero immediately without starting one).
- On connect, tmux server sends `OP_HELLO (0x80)` immediately:
  - Payload: UTF-8 JSON `{"v":1,"pid":<server_pid>,"mux_pid":<client_pid>,"features":["stream-mux","isolate","switch","credit","sync-init"]}`.
- Clean shutdown: EOF on stdin tears down all virtual clients belonging to this mux connection immediately (releasing all sizing contributions) and exits `0`. Server `kill-server` sends `OP_CLOSED` (best-effort) and closes stdout promptly so the mux client exits `< 500 ms` (never hanging `kill-server` — respects `[6n6g]`).

#### 2. Binary Wire Framing (Both Directions)
Every message on stdin (Go → tmux) and stdout (tmux → Go) uses an identical **9-byte big-endian header**:
```
┌────────┬───────────────────┬─────────────────────┬──────────────────────┐
│ u8 op  │ u32 BE stream_id  │ u32 BE payload_len  │ payload (payload_len)│
└────────┴───────────────────┴─────────────────────┴──────────────────────┘
```
- `stream_id == 0` is reserved for mux-level control (`OP_HELLO`, `OP_PING`, `OP_PONG`).
- Maximum single frame `payload_len`: **1 MiB** (reject/close on violation).

#### 3. Client (Go Daemon) → Server Opcodes

| Op | Hex | `stream_id` | Payload | Semantics |
|---|---|---|---|---|
| `OP_OPEN` | `0x01` | `> 0` | JSON: `{"window_id":"@42","cols":120,"rows":32,"isolate":false,"no_select":false,"term":"xterm-256color","initial_credit":65536}` | Creates a virtual `struct client` named `mux-<mux_pid>-<stream_id>` with pre-declared `xterm-256color` capabilities (`RGB`/`Tc`, `sync`, `hyperlinks`, `extkeys`, `osc52`, `TTY_HAVEDA\|TTY_HAVEDA2\|TTY_HAVEXDA` — emits **zero** DA1/DA2 queries). Resolves target window `@N`: if missing → `OP_CLOSED(4004)`. If `isolate: true`, binds virtual client directly to `@N` (`c->mux_pinned_window`) without creating any `_rk-iso-*` session or mutating any session's active window. If `isolate: false`, attaches to the window's home session (skipping `_rk-pin-*`/`_rk-iso-*` unless sole link) and selects `@N` unless `no_select: true`. Sets size `cols×rows`, emits `OP_OPENED`, then flushes initial full redraw wrapped in `\x1b[?2026h ... \x1b[?2026l` via `OP_DATA`. |
| `OP_SWITCH` | `0x02` | `> 0` | JSON: `{"window_id":"@43","cols":120,"rows":32,"isolate":false,"no_select":false}` | Retargets existing virtual client `stream_id` in place (same-session **or** cross-session!) to `@43` at `cols×rows`. If `@43` does not exist → `OP_CLOSED(4004)` and closes virtual client. Otherwise switches session/window (honoring `isolate` and `no_select`), resets pending output queue for that stream, emits `OP_OPENED`, and flushes one synchronized full redraw (`\x1b[?2026h ... \x1b[?2026l`) via `OP_DATA`. |
| `OP_DATA` | `0x03` | `> 0` | Raw input bytes (keystrokes, mouse, bracketed paste) | Appends directly to virtual client's `tty->in` and drives `tty_keys_next(tty)`. |
| `OP_RESIZE` | `0x04` | `> 0` | 4 bytes: `[u16 BE cols][u16 BE rows]` | Calls `tty_set_size` + `recalculate_sizes` for that virtual client only. |
| `OP_CLOSE` | `0x05` | `> 0` | empty (`0` bytes) | Tears down virtual client cleanly, recalculates window sizes immediately, emits `OP_CLOSED(1000, "closed")`. Idempotent if already closed. |
| `OP_CREDIT` | `0x06` | `> 0` | 4 bytes: `[u32 BE add_bytes]` | Adds `add_bytes` to virtual client's send credit (saturating at `2 MiB`). If stream was credit-blocked (`TTY_BLOCK`), unblocks and triggers redraw/flush immediately. |
| `OP_PING` | `0x07` | `0` | optional opaque bytes (≤ 64 B) | Server echoes `OP_PONG` with identical payload. |

#### 4. Server → Client (Go Daemon) Opcodes

| Op | Hex | `stream_id` | Payload | Semantics |
|---|---|---|---|---|
| `OP_HELLO` | `0x80` | `0` | JSON handshake | Sent once immediately after connect. |
| `OP_OPENED` | `0x81` | `> 0` | JSON: `{"session":"work","window_id":"@42","client_name":"mux-1234-7"}` | Always enqueued strictly ahead of the stream's first `OP_DATA` for an `OP_OPEN` or `OP_SWITCH`. |
| `OP_DATA` | `0x82` | `> 0` | Raw terminal output bytes (chunked ≤ 16 KiB per frame) | Drained from virtual client's `tty->out` while `credit > 0`, decrementing `credit` by `payload_len`. |
| `OP_CLOSED` | `0x83` | `> 0` | JSON: `{"code":4004\|4001\|1000,"reason":"..."}` | Terminal stream lifecycle end (window killed, session killed, bad target, or client-requested `OP_CLOSE`). |
| `OP_PONG` | `0x84` | `0` | echoed bytes | Reply to `OP_PING`. |

#### 5. Capability Advertisement
- `format.c` (`format_cb_hexokit_features`): append `stream-mux` → `"option-notify,no-target,no-pty,stream-mux"`.

---

### Contract B — `just bench-terminal` Interface, JSON Schema & PR-Body Table

#### 1. CLI Invocation
```bash
just bench-terminal [flags]
# delegates to scripts/bench-terminal.sh:
#   --before [<ref>]        Run baseline on <ref> (default: merge-base with main) in detached worktree,
#                           then on working tree, and print Before | After | Delta Markdown table
#   --compare <base.json>   Compare current run against a previously saved JSON file
#   --save <out.json>       Write full JSON snapshot (default: .bench/terminal-<ts>.json; .bench/ gitignored)
#   --wan                   Also run WAN pass via scripts/gui-perf-link.sh (100ms RTT, 20 Mbps; degrades
#                           gracefully with a clear note if passwordless sudo/tc is unavailable)
#   --only <list>           Subset of workloads: switch,echo,flood,board,go (default: all)
#   --relay <auto|mux|legacy>  Pass RK_TERMINAL_MUX to backend for same-build A/B comparison
#   --tmux-bin <path>       Prepend directory of <path> to PATH for testing an unreleased local tmux binary
#   --label <name>          Human label recorded in JSON metadata
```

#### 2. Workloads & Output Fields (JSON Schema v1)
Saved JSON contains:
- `schema: 1`, `timestamp`, `label`, `git_sha`, `tmux_version`, `tmux_features`, `relay_mode`, `host` (`os`, `arch`, `cpus`), `wan` (`enabled`, `rtt_ms`, `mbit`)
- `metrics`:
  - `switch_same_session_ms`: `{p50, p95, p99, mask_rate}` (20 switches across windows in one session; clock = click → target sentinel glyph in xterm buffer)
  - `switch_cross_session_ms`: `{p50, p95, p99, mask_rate}` (20 switches alternating across 2 sessions)
  - `switch_isolated_ms`: `{p50, p95, p99}` (opening/switching borrowed/isolated tile)
  - `echo_idle_ms`: `{p50, p95, p99}` + `echo_baseline_ms` + `echo_tax_ms` (reusing `echo-latency` methodology)
  - `echo_under_flood_ms`: `{p50, p95, p99}` (interactive echo while a sibling pane floods)
  - `flood_cat_20mb`: `{wall_ms, ws_kb, long_tasks, raf_p99_ms, daemon_cpu_pct, tmux_cpu_pct}`
  - `flood_tui_5s`: `{ws_kb, ws_msg_per_sec, renderer_cpu_pct, main_thread_pct, long_tasks, raf_p99_ms}` (deterministic 60 fps ANSI full-screen TUI redraw script)
  - `board_scale`: array for pane counts `[1, 4, 9, 16]` with `{panes, paint_all_ms, daemon_rss_mb, attach_procs, pty_fds, renderer_cpu_pct, webgl_count, dom_fallback_count}`
  - `go_bench`: parsed ns/op & allocs/op from backend Go microbenchmarks (`internal/tmux` + `internal/tmuxmux`)

#### 3. PR-Body Markdown Table (Stdout Tail)
`just bench-terminal` prints a ready-to-paste Markdown block under `### Terminal Benchmark (just bench-terminal)` showing:
- Environment header (`tmux`, `features`, `relay`, `wan`)
- Comparison table (`Metric | Before | After | Delta`) when `--before` or `--compare` is used, or single-column baseline table otherwise.

---

## Pre-Flight Prerequisites (Check Before Unattended Overnight Launch)

1. **`shllai/tmux` C build tools on this host:** Verify `autoconf`, `automake`, `bison`, and `pkg-config` are installed on `PATH` (note: `libevent` and `ncurses` are already present in `/home/linuxbrew/.linuxbrew/Cellar/`). If missing, install once before starting the overnight run:
   ```bash
   brew install autoconf automake bison pkg-config
   ```
   *(Or on Ubuntu: `sudo apt-get install -y autoconf automake bison pkg-config libevent-dev libncurses-dev`.)*
2. **Git remotes clean & up to date:** Both `/home/sahil/code/shllai/hexokit` (`main`) and `/home/sahil/code/shllai/tmux` (`hexokit`) fetch cleanly from `origin`.

---

## Rules for the Operator Executing This Plan

1. **Single plan group:** Pass `--group bench-terminal-and-stream-mux` on every `xk operator autopilot queue` call for this plan.
2. **Absolute repo paths:** Use `/home/sahil/code/shllai/hexokit` for `H1`, `H2`, `H3`, `H4` and `/home/sahil/code/shllai/tmux` for `TM1`.
3. **Explicit `depends_on` on every entry:**
   - `H1`: `depends_on: []` (Wave 1, parallel with `TM1`)
   - `TM1`: `depends_on: []`, `"plain": true`, `"base": "hexokit"` (Wave 1 — `shllai/tmux` has no `fab/` and its default branch is **`hexokit`**, NOT `main`!)
   - `H2`: `depends_on: ["bt-h1", "bt-tm1"]` (Wave 2 — serialized in `hexokit`, runs once `H1` and `TM1` finish)
   - `H3`: `depends_on: ["bt-h2"]` (Wave 3 — serialized in `hexokit` after `H2`)
4. **Merge mode for overnight unattended execution:** Recommend **`merge-auto`** when confirming with the user so `H1` + `TM1` merge automatically when green, immediately unblocking `H2 → H3` overnight with zero human intervention. (If a held merge mode is used instead, `H2` must branch after `H1` and locate `TM1`'s branch in `/home/sahil/code/shllai/tmux` to build the test binary locally.)
5. **Hold `TR` and `H4` out of the overnight queue:**
   - **`TR`** is a **user action** (cutting and promoting the 4-platform `v3.8a-hk7` GitHub Release). Record a `note` item naming `TR` and notify the user once `TM1` (and `H3`) complete.
   - **`H4`** depends on `TR` being **released** (tarballs + `checksums.txt` live on GitHub Releases). Hold `H4` out of the initial queue, record a `note` item naming `H4` and `TR`, and queue `H4` in a follow-up `queue --group bench-terminal-and-stream-mux` call once the user confirms `v3.8a-hk7` is live.
6. **Never touch live `xk serve` or user's tmux servers:** Every worker runs tests and `just bench-terminal` strictly through the worktree's isolated rig (`scripts/test-e2e.sh` / `scripts/bench-terminal.sh` derived ports & socket family).
7. **PR Evidence & Benchmark discipline:**
   - `H1`, `H2`, `H3`, `H4` in `hexokit` run through `/fab-fff`.
   - `H1` includes a baseline `just bench-terminal` table in its PR body (no UI behavior change → `No evidence: benchmark harness and baseline tooling only — no observable UI or CLI output change`).
   - `H2` includes `just bench-terminal --relay legacy` vs `--relay mux` (using the locally built `shllai/tmux` binary) in its PR body, plus `just lint` + `just test-backend-race` + `just test-e2e`.
   - `H3` touches the web UI (`RelayMux` / `TerminalClient` cross-session switch) → MUST include both Playwright e2e verification, `just demo window-switch --before main` (desktop + mobile), AND the full `just bench-terminal` Before (legacy PTY) vs After (`stream-mux`) Markdown table (localhost + `--wan` if `sudo tc` is available) in its PR body!
8. **Failure isolation:** If `--wan` fails due to missing passwordless `sudo tc`, `just bench-terminal` degrades cleanly to localhost-only with an explicit note and does NOT fail the build or stall the queue.

---

## Steps

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **H1** | `/home/sahil/code/shllai/hexokit` | Add `just bench-terminal` harness (`scripts/bench-terminal.sh`, Playwright + Go benchmark runners, `--before <ref>` A/B diff, `--wan`, Markdown PR-body table), document benchmark PR contract in `fab/project/{context,code-quality}.md`, and capture baseline JSON | — | L | — |
| **TM1** | `/home/sahil/code/shllai/tmux` | Implement `stream-mux` binary stream multiplexer (`stream-mux.c`, virtual clients, atomic synchronized initial paint, `OP_OPEN`/`OP_SWITCH`/`OP_DATA`/`OP_RESIZE`/`OP_CLOSE`/`OP_CREDIT`, native `isolate` window pin, pre-declared xterm-256color caps, `#{hexokit_features}` `stream-mux`, tests & PR CI) on `hexokit` branch | — | XL | — |
| **H2** | `/home/sahil/code/shllai/hexokit` | Add `internal/tmuxmux` binary mux client pool + `Features.StreamMux` probe + wire `api/terminals_ws.go` (`RK_TERMINAL_MUX=auto\|mux\|legacy`, credit backpressure, in-place `switch`, virtual-client `attachRegistry`, stock fallback) + race & live-`stream-mux` integration tests | `H1`, `TM1` | XL | — |
| **H3** | `/home/sahil/code/shllai/hexokit` | Wire frontend cross-session `switch` op in `RelayMux` + `TerminalClient` (avoiding stream teardown when `stream-mux` active), add `?relay=legacy` dev/A-B toggle, run full `just bench-terminal` Before vs After (legacy PTY vs `stream-mux`) + `just demo` PR evidence | `H2` | M | — |
| **TR** | `/home/sahil/code/shllai/tmux` *(release)* | Cut `shllai/tmux` `v3.8a-hk7` (`just release`, fix `promote.sh` org refs `sahil87` → `shllai`, wait for 4-platform Release CI, `just promote`) | `TM1` merged | S | **user action** |
| **H4** | `/home/sahil/code/shllai/hexokit` | Bump `configs/tmux/pinned-version.env` to `3.8a-hk7` (4 platform SHA256s), enforce `stream-mux` integration tests in CI (skip only when `RK_TEST_STOCK_TMUX=1`), run `just bench-terminal --before main` against pinned binary and embed results in PR body | `H3` merged, `TR` released | S | — *(held until `TR` released)* |

### Dependency Graph

```
Wave 1 (parallel — overnight)           Wave 2 (overnight)              Wave 3 (overnight)            Morning Gate → Finalize
─────────────────────────────           ──────────────────              ──────────────────            ───────────────────────
[H1: hexokit just bench-terminal] ────┐
                                      ├─▶ [H2: hexokit internal/tmuxmux ─▶ [H3: frontend switch op +
[TM1: shllai/tmux stream-mux] ────────┤    + terminals_ws.go + tests]       Before/After benchmarks] ─┐
                                      │                                                               ├─▶ [H4: pin 3.8a-hk7
                                      └─────────────────────────────▶ [TR: user cuts v3.8a-hk7] ──────┘    + CI enforce + bench]
```

---

## Briefs

### H1 Brief — `hexokit`: `just bench-terminal` Harness, PR-Body Benchmark Contract & Baseline

**Target repo:** `/home/sahil/code/shllai/hexokit` (Wave 1, parallel with `TM1`)
**Proposed change slug:** `bench-terminal-harness`

1. **Add `just bench-terminal *args` recipe** in `justfile` (one-liner delegating to `scripts/bench-terminal.sh {{args}}`, respecting Constitution VIII Thin Justfile). Add `.bench/` to `.gitignore`.
2. **Implement `scripts/bench-terminal.sh`** conforming to Frozen Contract B:
   - Reuses `scripts/test-e2e.sh`'s isolated worktree rig (`RK_E2E_LANE=bench` or a dedicated Playwright config `app/frontend/playwright.bench.config.ts`) so it NEVER touches live `xk serve` or the user's tmux server.
   - Supports `--before [<ref>]` (detached temporary worktree + `RK_E2E_APP_ROOT`, mirroring `scripts/demo.sh`), `--compare <json>`, `--save <json>`, `--wan` (invokes `scripts/gui-perf-link.sh on <backend-port> 100 20` with EXIT-trap `off`; if `sudo -n true` fails, prints a clear warning and continues localhost-only), `--only <list>`, `--relay <auto|mux|legacy>` (passes `RK_TERMINAL_MUX`), `--tmux-bin <path>` (prepends its parent dir to `PATH`, overriding `ensure-pinned-tmux.sh`), and `--label <name>`.
   - Collects backend Go benchmarks (`go test -bench=. -benchmem -count=3 ./internal/tmux/...` and `./internal/tmuxmux/...` when present) and merges them into the JSON output.
3. **Implement Playwright benchmark suite (`app/frontend/tests/bench/terminal-bench.spec.ts` + `app/frontend/playwright.bench.config.ts`):**
   - Excluded from `just test-e2e` and CI (separate `tests/bench/` directory + config).
   - Launches full Chromium (`channel: "chromium"`, mirroring `scripts/perf-idle-cpu.mjs`) with CDP `SystemInfo.getProcessInfo` + `Performance.getMetrics` + `/ws/terminals` byte/frame counter (`page.on("websocket")` or CDP `Network.webSocketFrameReceived`) + backend `/proc` / `ps` sampling (daemon RSS/CPU, child `tmux` process count, open PTY FD count).
   - Runs all 5 browser workloads from Contract B:
     - **Switch**: `switch_same_session_ms`, `switch_cross_session_ms`, `switch_isolated_ms` (20 trials each, measuring click → target sentinel glyph painted in xterm buffer + whether `.rk-window-switch-mask` appeared).
     - **Echo**: `echo_idle_ms` + `echo_baseline_ms` + `echo_tax_ms` + `echo_under_flood_ms` (sharing pure helper logic with `echo-latency.spec.ts` — avoid duplicating utilities).
     - **Flood**: `flood_cat_20mb` (deterministic 20 MB ANSI payload generated by a small shell/node one-liner) and `flood_tui_5s` (deterministic 60 fps full-screen ANSI TUI redraw simulator for 5 s, capturing WS KB, renderer CPU %, main-thread %, long tasks >50 ms, rAF delta p99).
     - **Board scaling**: mounts a board with `1`, `4`, `9`, and `16` pinned live panes and records `paint_all_ms`, `daemon_rss_mb`, `attach_procs`, `pty_fds`, `renderer_cpu_pct`, `webgl_count`, `dom_fallback_count` (from `window.__rkRenderer`).
   - Writes structured Schema v1 JSON to `${BENCH_OUT_JSON}` and formats the Markdown PR-body table via a small helper script (`scripts/bench-terminal-report.mjs`, unit-tested with `node --test`!).
4. **Document the PR-body benchmark convention:**
   - Update `fab/project/context.md` (§ Testing) and `fab/project/code-quality.md` (§ Verification) to document `just bench-terminal` and state the standing rule: *any change touching `shllai/tmux` integration, `api/terminals_ws.go`, `internal/tmux*`, or `terminal-client.tsx` / `relay-mux.ts` SHOULD run `just bench-terminal --before main` and paste the resulting `### Terminal Benchmark` table into the PR body.*
5. **Verification:**
   - Add unit tests for `scripts/bench-terminal-report.mjs` (JSON parsing, delta formatting, percentage calculation, missing-field tolerance, `--compare` diff rendering).
   - Run `just bench-terminal --label baseline-main` end-to-end on the isolated rig and verify every workload succeeds, emits valid Schema v1 JSON, and prints a clean Markdown table.
   - Run `just lint`, `just test-backend`, `just test-frontend`, and include the baseline `### Terminal Benchmark` table in the PR body.

---

### TM1 Brief — `shllai/tmux`: Binary `stream-mux` (`no-attach-pty` + Atomic Synchronized Snapshot)

**Target repo:** `/home/sahil/code/shllai/tmux` (Wave 1, parallel with `H1`; base branch: **`hexokit`**)

1. **Build pre-flight:**
   - Confirm `sh autogen.sh && ./configure && make -j"$(nproc)"` succeeds cleanly on this machine before modifying code (using Homebrew's `libevent` / `ncurses` via `PKG_CONFIG_PATH` if needed on Linux, e.g. `PKG_CONFIG_PATH="/home/linuxbrew/.linuxbrew/lib/pkgconfig:${PKG_CONFIG_PATH:-}"`).
   - Confirm existing `./tests/hexokit-features.sh ./tmux` passes on baseline.
2. **Implement `stream-mux` per Frozen Contract A:**
   - Add new source file `stream-mux.c` (added to `Makefile.am`) plus minimal hooks in `tmux.h`, `tmux.c`, `client.c`, `server-client.c`, `tty.c`, `screen-redraw.c`, `format.c`, and `cmd.c`.
   - **Client side (`tmux [-L <sock> | -S <path>] stream-mux`):**
     - Connects to an *already-running* server socket (never starts a dead server; exits non-zero if absent), skips PTY/termios setup completely (`!isatty` clean plain pipes on stdin/stdout), negotiates `MSG_STREAM_MUX` (or dedicated client flag) with the server, and proxies the binary frame stream between stdin/stdout and the server socket (passing `stdin`/`stdout` fds directly via `SCM_RIGHTS` just like `MSG_IDENTIFY_STDIN`/`MSG_IDENTIFY_STDOUT`, so the server reads/writes the pipes directly with **zero extra proxy hop**!).
   - **Server side (`stream-mux.c`):**
     - Manages a mux connection holding an RB-tree of virtual `struct client`s keyed by `u_int32_t stream_id`.
     - Each virtual client is a real `struct client` registered in `clients` with `CLIENT_STREAM_MUX` flag, `c->name` set to `mux-<mux_pid>-<stream_id>`, `c->tty` initialized with `TERM=xterm-256color` and pre-populated feature flags (`TERM_RGBCOLOURS`, `TERM_SYNC`, `TERM_HYPERLINKS`, `TERM_EXTKEYS`, `TERM_CLIPBOARD`, `TTY_HAVEDA|TTY_HAVEDA2|TTY_HAVEXDA`) so **`tty_send_requests` emits zero DA1/DA2/XTVERSION queries** and `tcsetattr` is never called.
     - **Output drain + per-stream credit backpressure:** Hook `tty_write_callback` / `tty_out` flush for `CLIENT_STREAM_MUX` clients so instead of `evbuffer_write(tty->out, c->fd)`, bytes are wrapped in `OP_DATA` frames (≤ 16 KiB each) onto the mux connection's output `bufferevent`, bounded by each virtual client's remaining `mux_credit`. When `mux_credit == 0`, set `TTY_BLOCK` on that virtual client only (leaving all sibling streams unblocked!); on `OP_CREDIT`, replenish credit, clear `TTY_BLOCK`, and schedule redraw/flush.
     - **Native window-pinned `isolate`:** Add `struct window *mux_pinned_window` (or `u_int mux_pinned_winid`) on `struct client`. When `isolate: true`, resolve the window by `@N` directly, pin the virtual client to it without creating any `_rk-iso-*` session or mutating any session's active window, and ensure `screen_redraw` + `server_client_key` + resize operate cleanly on that pinned window. When the pinned window closes, emit `OP_CLOSED(1000, "window closed")` and tear down the virtual client.
     - **`OP_OPEN` & `OP_SWITCH` atomic initial paint:** Emit `OP_OPENED` strictly ahead of any `OP_DATA`, then wrap the initial full `screen_redraw_screen` flush in `\x1b[?2026h` … `\x1b[?2026l` (synchronized output) so the first paint arrives atomically. For `OP_SWITCH`, discard any stale queued `tty->out` bytes from the old window before emitting `OP_OPENED` + new synchronized redraw.
     - **Input & Resize:** `OP_DATA` feeds bytes straight into `c->tty.in` and invokes `tty_keys_next(&c->tty)`; `OP_RESIZE` calls `tty_set_size(&c->tty, cols, rows, 0, 0)` + `recalculate_sizes()`.
     - **Clean teardown:** `OP_CLOSE` removes and frees the virtual client, triggers `recalculate_sizes()`, and emits `OP_CLOSED(1000)`. Mux pipe EOF tears down all virtual clients of that mux immediately. Server `kill-server` tears down mux connections cleanly without hanging.
   - **Capability advertisement (`format.c`):**
     - Add `stream-mux` to `format_cb_hexokit_features` → `"option-notify,no-target,no-pty,stream-mux"`.
3. **Tests & CI:**
   - Add `tests/stream-mux.sh` (plus a tiny C or Python binary-protocol test driver under `tests/`) thoroughly exercising:
     1. `#{hexokit_features}` contains `stream-mux`
     2. `stream-mux` against a dead socket exits non-zero and does NOT start a server
     3. `OP_OPEN` → `OP_HELLO` + `OP_OPENED` before first `OP_DATA`, synchronized `\x1b[?2026h…\x1b[?2026l` initial screen, **zero** DA1/DA2 query sequences (`\x1b[c`, `\x1b[>c`) emitted
     4. `OP_DATA` keystrokes echo back via `OP_DATA`, `OP_RESIZE` updates `#{window_width}×#{window_height}`
     5. `OP_OPEN` with `isolate: true` renders target window without changing the session's active window and without creating any extra sessions
     6. `OP_SWITCH` across two different sessions retargets in place, emits `OP_OPENED` before new screen bytes, and switches < 20 ms
     7. Per-stream `OP_CREDIT` backpressure: flooding stream 1 (`yes`) with 0 credit does NOT stall interactive keystroke echo on stream 2 on the same mux pipe; replenishing credit resumes stream 1 cleanly
     8. `OP_CLOSE`, window kill (`OP_CLOSED`), mux EOF teardown, and `kill-server` while mux attached (exits < 1 s, socket unlinked, no hang)
     9. `list-clients` lists active virtual clients with `mux-<pid>-<id>` names and removes them immediately on `OP_CLOSE`
     10. Build with `--enable-asan` (if supported on host) and run both `tests/hexokit-features.sh` and `tests/stream-mux.sh` with zero leaks / ASan errors!
   - Add a lightweight `.github/workflows/hexokit-ci.yml` triggered on `pull_request` / `push` to `hexokit` that builds `tmux` on `ubuntu-latest` (with `--enable-asan`) and `macos-latest` and runs `tests/hexokit-features.sh` + `tests/stream-mux.sh`.
   - Do **NOT** stamp a release version or push tags in `TM1` (that belongs to user action `TR` after review/merge). Open PR against `hexokit` branch.

---

### H2 Brief — `hexokit`: `internal/tmuxmux` Client Pool & `api/terminals_ws.go` Integration

**Target repo:** `/home/sahil/code/shllai/hexokit` (Wave 2, after `H1` + `TM1`)
**Proposed change slug:** `tmux-binary-stream-mux`

1. **Feature detection (`app/backend/internal/tmux/features.go`):**
   - Add `StreamMux bool` to `Features` parsed from token `"stream-mux"` in `ParseFeatures`.
   - Update `features_test.go`.
2. **New package `app/backend/internal/tmuxmux/`:**
   - Manages **one persistent `tmux [-L <server>] stream-mux` plain-pipe connection per server** (`Pool`, daemon-enabled in `cmd/xk/serve.go`, closed cleanly on shutdown, evicted on `KillServer` and `tmuxctl`'s `OnSocketRemoved` — mirroring `internal/tmux/cmdpipe.go`).
   - Implements Frozen Contract A's 9-byte binary framing, concurrent stream registry (`map[uint32]*StreamHandle`), single mux reader goroutine dispatching inbound frames to per-stream handlers, serialized mux writer, initial `OP_HELLO` handshake (bounded 2 s), and automatic reconnect/eviction if the mux pipe dies (cleanly closing active streams with `closeNormal` so `RelayMux` re-opens cleanly).
   - **Per-stream credit replenishment:** tracks bytes consumed as frames drain from `terminals_ws.go`'s per-stream send queue and sends `OP_CREDIT` batches (e.g., whenever ≥ 16 KiB has been drained to the WebSocket), ensuring a stalled/flooding browser stream pushes backpressure straight into tmux's `TTY_BLOCK` without blocking sibling streams on the mux pipe.
   - Exposes clean API:
     - `Open(ctx, server, OpenReq) (*StreamHandle, error)`
     - `(*StreamHandle).Switch(ctx, SwitchReq) error`
     - `(*StreamHandle).Write(data []byte) error`
     - `(*StreamHandle).Resize(cols, rows uint16) error`
     - `(*StreamHandle).Close() error`
     - `(*StreamHandle).ClientName() string`
3. **Wire into `app/backend/api/terminals_ws.go` & `attachRegistry`:**
   - Add mode selector `RK_TERMINAL_MUX` (`auto` default | `mux` | `legacy`) and optional query param `?relay=legacy` on `/ws/terminals` (safe A/B switch; `auto` uses `tmuxmux` whenever `ServerFeatures(ctx, server).StreamMux && ProbeFeatures(ctx).StreamMux` is true, else falls back seamlessly to the existing `pty.StartWithSize` path).
   - On the `stream-mux` path:
     - **Skip** `ResolveWindowSession`, `SelectWindowInSession`, `EnsureIsoSession`, `pty.StartWithSize`, and `daFilter` completely — send a single `OP_OPEN` to `tmuxmux`!
     - Forward `OP_OPENED` onto `st.queue` ahead of `OP_DATA` (preserving the exact `opened`-before-data ordering invariant M2) and pass `OP_DATA` frames directly onto `st.queue` (no `daFilter`, no extra PTY read goroutine!).
     - Support a new `/ws/terminals` JSON control op `{"op":"switch","id":7,"server":..,"windowId":"@43","cols":120,"rows":32,"isolate":false,"noSelect":false}`: when the stream is on `stream-mux` and on the same server, invoke `StreamHandle.Switch(...)` in place (emitting `{"op":"opened","id":7}` before the new window's first data frame); when on legacy PTY or changing servers, transparently close + open cleanly so the wire protocol is backward-compatible for every server version.
     - Register virtual clients in `attachRegistry` by `ClientName` (`mux-<pid>-<id>`) alongside PID, and update `internal/sessions`'s `AttachResolver` lookup (`list-clients` already reports `#{client_name}` / `#{client_pid}`) so viewer chips and `Fit to viewers` report virtual-client viewers accurately.
   - Expose `streamMux: bool` on `/ws/terminals` `opened` frame (`{"op":"opened","id":7,"mux":true}`) so `RelayMux` knows whether in-place cross-session `switch` is supported on that stream.
4. **Tests & local `stream-mux` verification:**
   - Unit tests in `internal/tmuxmux/` using a fake in-process binary-frame pipe peer (testing framing, `OP_OPEN`/`OP_SWITCH`/`OP_DATA`/`OP_RESIZE`/`OP_CLOSE`/`OP_CREDIT`, concurrent streams under `-race`, HOL isolation, dead-mux recovery, 1 MiB frame bound).
   - Live-tmux integration tests in `internal/tmuxmux/` and `api/terminals_ws_test.go`:
     - Gated on `ProbeFeatures(ctx).StreamMux` (skips cleanly on `3.8a-hk5` / stock tmux until `H4` bumps the pin).
     - **During `H2` verification**, build `/home/sahil/code/shllai/tmux` (from merged `origin/hexokit`, or `TM1`'s branch if held) into a temp dir, run `PATH="<built-tmux-dir>:$PATH" go test -race ./internal/tmux/... ./internal/tmuxmux/... ./api/...` to prove **all** live `stream-mux` tests pass under `-race`, AND run `just bench-terminal --tmux-bin <built-tmux> --relay legacy --save /tmp/h2-legacy.json` vs `just bench-terminal --tmux-bin <built-tmux> --relay mux --compare /tmp/h2-legacy.json`!
   - Run full `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e` against the repo's pinned `3.8a-hk5` (proving zero regressions on the fallback path).
   - Embed the legacy-vs-mux `### Terminal Benchmark` table in the PR body.

---

### H3 Brief — `hexokit`: Frontend Cross-Session `switch` Fast Path + Full Before/After Benchmarks & Demo

**Target repo:** `/home/sahil/code/shllai/hexokit` (Wave 3, after `H2`)
**Proposed change slug:** `relay-mux-in-place-switch`

1. **`RelayMux` (`app/frontend/src/lib/relay-mux.ts`) & `TerminalClient` (`app/frontend/src/components/terminal-client.tsx`):**
   - Support `?relay=legacy` pass-through onto `terminalsSocketURL()` when present in `window.location.search` (dev/benchmark A/B helper).
   - Record `mux: boolean` from inbound `{"op":"opened","id":...,"mux":true}` frames on each stream.
   - Add `stream.switchWindow({ windowId, cols, rows, isolate, noSelect })` emitting `{"op":"switch", ...}` on the existing `/ws/terminals` socket.
   - In `TerminalClient`: when switching sessions on the **same server** (`resolved → resolved` in the session-identity watcher) and the active stream has `mux === true`, call `stream.switchWindow(...)` in place instead of bumping `connectionEpoch` (tearing down and re-opening the stream)!
     - Preserve the exact deferred-reset invariant: `onOpened` (fired by the `switch` reply ahead of the first new-window data frame) cancels stale rAF buffers and arms `pendingReset`, consuming `terminal.reset()` immediately before the first new-window chunk so there is zero flicker and zero stale scrollback bleed.
     - Keep same-session rides and legacy-server fallback behavior 100% unchanged.
2. **Unit & E2E tests:**
   - Update `relay-mux.test.ts` and `terminal-client.test.tsx` covering: `mux: true` cross-session in-place `switch` (zero `close`/`open` churn, `opened` arms deferred reset, stale buffer cleared), `mux: false` / legacy fallback still bumping `connectionEpoch`, and cross-server switch still re-opening cleanly.
   - Verify `window-switch-transition.spec.ts`, `window-switch-waiting.spec.ts`, `connection-budget.spec.ts`, and `board-*` e2e specs pass cleanly.
3. **Full Benchmarks & PR Evidence (Constitution § PR Evidence):**
   - Build `/home/sahil/code/shllai/tmux` locally into a temp dir.
   - Run full `just bench-terminal` A/B comparison (localhost + `--wan` if available):
     - Before: `--tmux-bin <built-tmux> --relay legacy`
     - After: `--tmux-bin <built-tmux> --relay mux`
   - Run `just demo window-switch --before main` (desktop + mobile) per Constitution § PR Evidence.
   - Paste both the `### Terminal Benchmark (just bench-terminal)` Before/After table and the Playwright e2e + `just demo` evidence into the PR body.
   - Run `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`.

---

### TR Brief — `shllai/tmux`: Release `v3.8a-hk7` *(User Action — Morning Checkpoint)*

**Target repo:** `/home/sahil/code/shllai/tmux` (after `TM1` is merged into `hexokit`)

1. Quick housekeeping check: verify `scripts/promote.sh` points at `REPO="shllai/tmux"` and `SHLL_REPO="shllai/shll-cli"` (fix if still `sahil87/*`).
2. From clean `hexokit` branch: run `just release` (stamps `3.8a-hk7`, tags `v3.8a-hk7`, pushes branch + tag, triggers 4-platform static Release CI).
3. Once Release CI finishes, run `just promote v3.8a-hk7` to promote off pre-release to Latest and refresh `shll.ai/versions.json`.
4. Confirm `https://github.com/shllai/tmux/releases/download/v3.8a-hk7/checksums.txt` is live, then tell the operator to queue **`H4`**.

---

### H4 Brief — `hexokit`: Pin `3.8a-hk7`, Enforce `stream-mux` in CI & Final Pinned Benchmark

**Target repo:** `/home/sahil/code/shllai/hexokit` (held until `TR` is live on GitHub Releases)
**Proposed change slug:** `pin-tmux-3-8a-hk7-stream-mux`

1. Update `configs/tmux/pinned-version.env` to `TMUX_VERSION=3.8a-hk7` with all four SHA256 digests from `v3.8a-hk7/checksums.txt`.
2. In `app/backend/internal/tmuxmux/` and `app/backend/api/terminals_ws_test.go`, enforce `stream-mux` integration tests when `CI=true && RK_TEST_STOCK_TMUX != "1"` (mirroring `internal/tmuxctl/integration_test.go`'s `requireCustomCapabilities` — so CI fails loudly if `stream-mux` ever regresses, while `backend-stock-tmux` still verifies stock fallback).
3. Run `just setup`, `just test`, `just test-backend-race`, `just lint`, and `just bench-terminal --before main` (against the real pinned `3.8a-hk7` binary vs `main`'s pinned `3.8a-hk5` binary!).
4. Include the final `### Terminal Benchmark (just bench-terminal)` Before (`3.8a-hk5`) vs After (`3.8a-hk7`) table in the PR body (`No evidence: version pin and CI enforcement — benchmark comparison attached`).
