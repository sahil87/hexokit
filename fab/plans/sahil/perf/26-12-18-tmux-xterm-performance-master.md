# Master Plan — Tightly Coupling `shllai/tmux` + HexoKit + `xterm.js` for Drastic Terminal Performance

> Master roadmap, written 2026-12-18 from a `/fab-discuss` session in `hexokit`.
> Spans **`hexokit`** (`/home/sahil/code/shllai/hexokit`) and **`shllai/tmux`**
> (`/home/sahil/code/shllai/tmux`, branch `hexokit`, currently at `v3.8a-hk6`).
>
> **Status (2026-12-18).**
> - **Phase 1 (Current Plan — execute first, overnight unattended):**
>   [`26-12-18-bench-terminal-and-stream-mux.md`](./26-12-18-bench-terminal-and-stream-mux.md) —
>   `just bench-terminal` benchmark suite + PR-body benchmark contract + binary `stream-mux`
>   (`no-attach-pty` + atomic synchronized snapshot).
> - **Phases 2–5 (Parked in this Master Plan):** Pick up sequentially after Phase 1 lands and
>   delivers its measured baseline → Phase 1 delta. Each phase gets its own operator-ready plan
>   doc before execution.

---

## Context & Bottleneck Anatomy

`shllai/tmux` (`3.8a-hk1` → `3.8a-hk6`) already modernized HexoKit's **control plane**
(`option-notify`, `no-target`, `no-pty`, built-in bare-`kill-server` guard).

The **terminal data plane** (`api/terminals_ws.go` → `/ws/terminals` → `xterm.js`) and
pane-level telemetry remain constrained by stock-tmux assumptions:

```
Agent TUI → pane PTY → tmux VT parser → tmux cell grid → tmux VT re-encoder
  → per-stream `tmux attach-session` child OS process + kernel PTY
  → Go `pumpPTY` + `daFilter` (DA1/DA2 spoof) → uncompressed WebSocket
  → JS buffer/rAF → xterm.js VT parser (2nd time!) → xterm cell grid → per-pane WebGL context
```

The five structural taxes we are retiring across Phases 1–5:

1. **Per-stream OS process + kernel PTY + session gymnastics** (`attach-session`, `daFilter`,
   `_rk-iso-*` / `_rk-pin-*` session creation & `link-window`, 50–300 ms cross-session tab switch).
2. **Double VT emulation, unbounded flood pass-through, and uncompressed WAN wire traffic**
   (agent TUIs & build floods re-encoded by tmux and re-parsed in JS on the browser main thread;
   raw ANSI over Tailscale/cellular).
3. **`window-size smallest` multi-viewer SIGWINCH storms** (workarounds for stock tmux's
   `screen_redraw_draw_pane_status` unsigned underflow, plus mobile/board viewers shrinking
   active desktop agent panes).
4. **Polling-bound pane telemetry & multi-step agent injection** (full-server `list-windows -a` /
   `list-panes -a` re-reads; OSC 9;4 progress invisible for unattached background tabs; `set-buffer`
   / `paste-buffer` / `capture-pane` races).
5. **Chromium's 16-WebGL-context ceiling on Boards** (mounting 16+ full `xterm.js` instances +
   PTYs triggers `WEBGL_FALLBACK_TOAST` DOM-renderer collapse).

---

## Standing Benchmark Contract (Applies to Every Phase)

Every PR in **`shllai/tmux`** or **`hexokit`** (or paired changes across both) that touches
the tmux ↔ daemon ↔ terminal stack **MUST** include a `### Terminal Benchmark (just bench-terminal)`
Before/After table in its PR body, produced by `just bench-terminal` (introduced in Phase 1 / `H1`).

Tracked workloads across all phases:

| Workload | Primary metrics |
|---|---|
| **1. Tab switch** (same-session, cross-session, isolated/borrowed) | Click → first target glyph in xterm buffer (`p50`/`p95`/`p99`), switch-mask trigger rate |
| **2. Interactive echo** (idle, co-pane flood, same-pane 60 fps TUI churn) | Keystroke → xterm buffer (`p50`/`p95`/`p99`), pure-tmux baseline ("HexoKit tax") |
| **3. Output flood** (`cat` 20 MB & 5 s 60 fps ANSI TUI repaint) | Settle wall time, `/ws/terminals` total KB, main-thread long tasks (>50 ms), rAF delta `p99`, daemon + tmux CPU, child `tmux` process & PTY FD counts |
| **4. Simulated Tailscale / WAN** (`scripts/gui-perf-link.sh`, 100 ms RTT / 20 Mbps) | Workloads #1–#3 under WAN shaping |
| **5. Board / multi-pane scaling** (1, 4, 9, 16, 20 panes) | Daemon RSS/CPU, tmux CPU, child process/PTY count, Chromium renderer/GPU CPU, WebGL vs DOM fallback count, time-to-all-panes-painted |
| **6. Control-plane & agent-loop Go benchmarks** (`go test -bench`) | Option/OSC push latency, 50-window server derive cost, `agent-send` paste+confirm RTT |

**Compatibility invariant (Constitution II & VI):** Every new `shllai/tmux` capability is advertised
as a comma-separated token in `#{hexokit_features}` and probed per running server via
`tmux.ServerFeatures(ctx, server)`. Stock `tmux` and older running servers ALWAYS degrade cleanly
to the prior code path — never breaking live user sessions during upgrades.

---

## Phased Roadmap

### Phase 1 — Measurement Harness + Binary Stream Multiplexer (`stream-mux`) — **[ACTIVE]**

> **Executable plan:** [`26-12-18-bench-terminal-and-stream-mux.md`](./26-12-18-bench-terminal-and-stream-mux.md)

- Build `just bench-terminal` (`scripts/bench-terminal.sh` + Playwright/Go runners + `--before <ref>`
  A/B comparison + `--wan` via `scripts/gui-perf-link.sh` + Markdown PR-body table formatter) and
  capture `main` baselines.
- Implement `stream-mux` in `shllai/tmux`: one persistent plain-pipe binary-framed channel per
  tmux server hosting lightweight virtual `struct client`s (`OP_OPEN`, `OP_SWITCH`, `OP_DATA`,
  `OP_RESIZE`, `OP_CLOSE`, `OP_CREDIT`), pre-declared `xterm-256color` capabilities (eliminating
  DA1/DA2 queries and `daFilter`), native window-pinned `isolate` (eliminating `_rk-iso-*`
  sessions), and atomic synchronized initial paint (`\x1b[?2026h ... \x1b[?2026l`).
- Wire `internal/tmuxmux` into `api/terminals_ws.go` + cross-session `switch` op in `RelayMux`,
  keeping full fallback to legacy PTY attach on stock tmux.
- Target gains: cross-session tab switch **50–300 ms → <10 ms**, **0** attach child processes and
  **0** kernel PTYs regardless of pane/board count.

---

### Phase 2 — End Double-Emulation, Flood Immunity & Tailscale Wire Compression *(Next)*

> Builds directly on Phase 1's `stream-mux` binary channel (additive opcodes + capability tokens).

1. **Frame-paced viewport coalescing & synchronized output (`stream-mux-paced`):**
   - Inside `shllai/tmux`'s `stream-mux.c`, honor `\x1b[?2026h`/`\x1b[?2026l` (synchronized output)
     from panes and cap dirty-screen flushes per virtual client at 60 Hz (or client-ACKed pacing).
   - Under a 50 MB/s `cat` or 60 fps TUI flood, collapse intermediate redraws inside tmux C memory
     before bytes ever leave the Unix socket — eliminating browser main-thread lockups and Tailscale
     queue bloat.
2. **Optional binary raw-pane passthrough for single-pane windows (`stream-mux-raw`):**
   - For single-pane windows (when no tmux status bar / copy-mode overlay is active), evaluate
     streaming raw pane PTY bytes directly over `OP_DATA` (with automatic fallback to snapshot
     resync on flood lag) to unlock native 60 fps `xterm.js` scrollback, native wrapped-line text
     selection, and lossless Kitty keyboard / graphics / OSC 133 passthrough.
3. **Lazy scrollback pagination & C-side full-history search (`OP_HISTORY`, `OP_SEARCH`):**
   - Keep initial attach/switch payloads strictly to the visible viewport (~2–8 KB).
   - Add `OP_HISTORY(%pane, offset, count)` for on-demand scrollback hydration and
     `OP_SEARCH(%pane, pattern, flags)` running directly over tmux's 100k-line `struct grid` ring
     in C so `Cmd+F` searches the entire real session history in <10 ms without loading 100k lines
     into browser RAM.
4. **Streaming zstd compression on `/ws/terminals`:**
   - Negotiate per-connection streaming zstd (e.g., `/ws/terminals?enc=zstd` or WS subprotocol)
     between Go (`klauspost/compress/zstd`) and browser (WASM zstd stream or `DecompressionStream`
     fallback). Target **5–15×** wire reduction on TUI redraws and floods under `--wan`.

---

### Phase 3 — Multi-Viewer Sizing Without SIGWINCH Storms *(Parked)*

1. **Fix/verify `screen_redraw_draw_pane_status` underflow in `shllai/tmux`:**
   - Audit `screen-redraw.c` (`width = size - x` unsigned underflow referenced in
     `configs/tmux/default.conf`) and add a C regression test so narrower viewers can never spin
     the server.
2. **Observer / non-shrinking viewer class (`OP_OPEN` `FLAG_OBSERVER`):**
   - Allow mobile phones, small board cards, and borrowed/preview tiles to attach and render
     cleanly (with client-side pan/fit or viewport cropping) **without participating in tmux's
     window-size calculation** and without sending `SIGWINCH` to active desktop agent TUIs.
   - Re-evaluate `window-size smallest` vs `window-size latest` + explicit observer flag, and
     measure reduction in agent TUI reflow glitches and client suspension churn.

---

### Phase 4 — Push-Based Terminal Telemetry & First-Class Agent Primitives *(Parked)*

1. **OSC parsing inside `shllai/tmux`'s `input.c`:**
   - Parse **OSC 9;4** (progress → `#{pane_progress}` + `%pane-progress`), **OSC 7** (CWD →
     `%pane-cwd`), and **OSC 133** (prompt / command-start / command-done + exit code →
     `#{pane_osc133}` + `%pane-cmd-done`) directly in C.
   - Unlocks live sidebar progress bars and instant shell/agent completion detection for
     **background tabs with zero browser streams attached**, and cuts daemon `ListAllWindowsAndPanes`
     re-polling frequency.
2. **O(1) pane activity counters & mode deltas:**
   - Maintain monotonic `#{pane_output_seq}` and `#{pane_last_output_ms}` in
     `window_pane_read_callback` plus `%pane-mode-changed` (alt-screen / copy-mode / bracketed
     paste) events.
   - Makes `xk mux await`, operator idle detection, and Compose Box mode awareness instantaneous
     and race-free.
3. **Atomic agent injection primitives:**
   - Add `paste-pane -t %pane [--bracketed] [--enter]` writing directly to the pane PTY fd
     (bypassing global tmux paste buffers and read-only-client interference).
   - Add one-shot `capture-pane --meta` (JSON: cursor `(x, y)`, dimensions, alt-screen,
     bracketed-paste, `pane_output_seq`, visible lines) to collapse multi-round-trip `internal/inject`
     preflights into one call.

---

### Phase 5 — Board Density Scaling & Frontend Renderer Evaluation *(Parked)*

1. **Low-rate structured cell-grid snapshots for Boards (`OP_CELL_SNAP`):**
   - Stream compact 2–5 fps structured cell-row snapshots (`[codepoint, fg, bg, attr]`) over
     `stream-mux` for unfocused Board tiles.
   - Render unfocused Board tiles onto a **single shared Canvas/WebGL compositor** (zero per-tile
     `xterm.js` instances, zero WebGL context pressure — breaks Chromium's 16-WebGL-context cliff
     for 20+ live agent boards at <1% CPU), promoting a tile to full interactive `xterm.js` in
     <5 ms on click/focus.
2. **Re-evaluate `xterm.js` VT-parser bypass (data-driven gate):**
   - Only after Phases 1–4 and `OP_CELL_SNAP` are benchmarked with `just bench-terminal`, measure
     whether `xterm.js`'s JS VT parser is still a meaningful bottleneck on the primary interactive
     terminal.
   - If yes, evaluate either (a) extending `OP_CELL_SNAP` to a 60 fps binary cell-delta protocol
     with a custom WebGL grid renderer, or (b) `libghostty-vt` WASM. If `xterm.js` is already
     sub-5 ms and <5% CPU, keep `xterm.js` and retain its battle-tested IME, CJK, mobile touch,
     selection, and accessibility support.

---

## Sequencing Summary

```
Phase 1 (NOW — overnight plan)       Phase 2                    Phase 3                Phase 4                  Phase 5
──────────────────────────────       ───────                    ───────                ───────                  ───────
just bench-terminal + baselines ──▶  60Hz frame pacing +    ──▶ Observer (non-sizing)▶ input.c OSC 9;4/7/133  ▶ OP_CELL_SNAP
shllai/tmux stream-mux (no PTY)      raw-pane hybrid +          viewers + underflow    + pane_output_seq        shared Board
hexokit internal/tmuxmux + switch    lazy history/search +      fix (no SIGWINCH)      + atomic paste-pane      renderer + xterm
                                     WS zstd compression                                                        re-evaluation
```
