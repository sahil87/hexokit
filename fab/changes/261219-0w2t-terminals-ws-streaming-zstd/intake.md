# Intake: Streaming zstd Compression on `/ws/terminals` + Full Phase 2 Benchmark (P2-H2)

**Change**: 261219-0w2t-terminals-ws-streaming-zstd
**Created**: 2026-12-19

## Origin

Initiated as one-shot execution of step **P2-H2** from `/home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md` (with Wave 1 prerequisites **P2-B1** `#1487` at `84f88532c` and **P2-TM1** `shllai/tmux#6` on `origin/hexokit-perf`, and Wave 2 prerequisite **P2-H1** `#1488` at `8b14f3cbb` on `hexokit` `hexokit-perf` already merged).

> Execute only P2-H2 from /home/ubuntu/code/shllai/hexokit/fab/plans/sahil/perf/26-12-19-phase1b-fixes-and-phase2-plan.md including the verification in its brief. Use /home/ubuntu/code/shllai for both repositories in place of /home/sahil/code/shllai. Target hexokit-perf only. Do not tag, release or promote anything. hk8 already exists. Leave promotion and any changes to the default relay for human review at G2. Run just setup in the fresh worktree before testing. Build tmux from a fresh origin/hexokit-perf checkout in a temporary directory and use --tmux-bin for the benchmarks. Summarize the localhost and WAN results against all G2 criteria for human review. Flag any incomplete coverage. For test, demo and benchmark subprocesses only, isolate tmux sockets from the host. In a subshell unset TMUX and TMUX_PANE and export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)" before running the brief’s commands. Keep normal operator and agent sessions outside that subshell.
>
> After /skill:fab-new creates the change, run `fab status set-base-branch <new-change> hexokit-perf`.

## Why

Phase 1 (`stream-mux`), Phase 1B (`P2-B1` + `P2-TM1` + `P2-H1`), and Phase 2A (60 Hz adaptive frame pacing in `shllai/tmux` `stream-mux.c`) eliminated per-stream `tmux attach-session` processes and PTY FDs, fixed WAN isolated-switch stalls, and reduced daemon CPU and multi-pane board churn. However, server → client terminal payloads over `/ws/terminals` still ship completely uncompressed:

1. **TUI redraws and bulk output saturate WAN / Tailscale links**: A 5 s 60 fps TUI redraw ships ~632 KB uncompressed and a 20 MB `cat` flood ships ~17.6–19.4 MB uncompressed across `/ws/terminals`. Over Tailscale or cellular links (100 ms RTT, 20 Mbps), wire bandwidth directly limits flood wall time and frame delivery responsiveness.
2. **Gate G2 exit criteria require ≥ 5× wire compression**: Both flood targets in the plan's Target Outcomes table require **≥ 5× fewer WS KB** (5 s 60 fps TUI and 20 MB `cat`) alongside lower renderer CPU, daemon CPU ≤ 20%, and zero regression on interactive idle echo (`p50 ≤ 21 ms`, `p99 ≤ 40 ms`).
3. **Why negotiated zstd on `/ws/terminals` binary frames (rather than RFC 7692 permessage-deflate)**:
   - Zstd at `SpeedFastest` achieves substantially better compression ratios at a fraction of deflate's CPU cost (preserving the ≤ 20% daemon CPU budget under 20 MB floods).
   - Application-level binary framing lets us **bypass compression on tiny interactive echo frames (`payload <= 64 B`)** with a 1-byte flag, keeping keystroke echo latency untouched.
   - Explicit query-param + `hello` control-frame negotiation (`?enc=zstd` → `{"op":"hello","enc":"zstd"}`) guarantees 100% transparent fallback to uncompressed binary frames against older servers, plain WebSocket clients, or `?enc=none` opt-outs.

## What Changes

### 1. Wire Protocol & Capability Negotiation (`/ws/terminals`)

- **Client request**: `RelayMux` appends `enc=zstd` to the `/ws/terminals` WebSocket URL query string (combining cleanly with `relay=legacy` when present, e.g. `/ws/terminals?enc=zstd` or `/ws/terminals?relay=legacy&enc=zstd`), unless the page URL carries `?enc=none` (which is latched on the `RelayMux` instance just like `?relay=legacy` so SPA navigation clearing `window.location.search` never flips an A/B tab).
- **Server negotiation**:
  - `handleTerminalsWS` checks `r.URL.Query().Get("enc") == "zstd"` (and allows server-side opt-out via `RK_TERMINAL_ENC=none` — default enabled when unset — so A/B benchmarks can cleanly compare uncompressed legacy PTY vs compressed stream-mux on the same binary if needed).
  - When zstd is enabled for the connection, the server allocates a per-connection bounded-window zstd encoder and immediately enqueues a JSON control frame on the control pseudo-stream BEFORE any stream's binary data frames can be written:
    ```json
    {"op":"hello","enc":"zstd"}
    ```
  - Older servers (or connections with `?enc=none` / `RK_TERMINAL_ENC=none`) never emit `{"op":"hello","enc":"zstd"}`, and all server → client binary frames retain the existing `[u32 BE streamId][raw payload]` layout.
- **Server → client binary frame envelope when `enc=zstd` is negotiated**:
  - Prefix the stream payload with a 1-byte encoding flag inside the binary frame:
    ```
    [u32 BE streamId][u8 encFlag][payload...]
      encFlag == 0x00 : raw uncompressed payload (bypass for small frames <= 64 B or incompressible chunks where compressed >= raw)
      encFlag == 0x01 : zstd-compressed payload
    ```
  - **Small-frame bypass threshold**: Raw payloads with `len(payload) <= 64` bytes (e.g., single-keystroke echoes) ALWAYS emit `encFlag = 0x00` with zero compression work so interactive echo latency is completely unaffected.
  - **Incompressible guard**: If compressing a chunk > 64 B does not save bytes (`len(compressed) >= len(raw)`), fall back to `encFlag = 0x00` with raw bytes.
  - **Client → server binary frames**: Unchanged (`[u32 BE streamId][raw payload]`); client keystrokes/input remain uncompressed.
  - **Reconnect reset**: On every WebSocket reconnect, `RelayMux` resets its negotiated encoding flag to uncompressed until the new socket delivers `{"op":"hello","enc":"zstd"}`.

### 2. Backend Implementation (`app/backend/api/terminals_zstd.go` & `terminals_ws.go`)

- Promote `github.com/klauspost/compress` (already present in `app/backend/go.mod` as an indirect dependency at `v1.20.5`) to a direct dependency for `github.com/klauspost/compress/zstd`.
- Add `app/backend/api/terminals_zstd.go` encapsulating the per-connection encoder & wire framing helper:
  - Configure `zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithWindowSize(128<<10), zstd.WithEncoderConcurrency(1))` (128 KiB bounded window, single goroutine because `terminalsConn.runWriter` is the sole writer — zero lock contention and minimal per-connection RAM).
  - Reuse a scratch output buffer across frames inside the single writer goroutine to avoid per-frame allocations on flood paths.
  - Provide clean `EncodeFrame(streamID uint32, raw []byte) []byte` (or wrap existing `[u32 BE streamId][payload]` binary frames inside `writeFrame` / `terminals_zstd.go`) applying the `<= 64 B` bypass and incompressible fallback, and `Close()` called deterministically on socket teardown (after `<-writerDone`) to release encoder memory.
  - Verify whether per-frame stateless zstd (`EncodeAll`, decoded synchronously by `fzstd`) meets the **≥ 5× WS KB** G2 criterion on both the 5 s 60 fps TUI and 20 MB `cat` flood workloads; if cross-frame TUI repetition needs a shared dictionary or streaming window to exceed 5× cleanly, use a streaming zstd writer flushed per WS message paired with a matching browser streaming decoder while preserving immediate per-message decompression (zero buffering delay) and small-frame bypass.
- Update `app/backend/api/terminals_ws.go`:
  - Parse `enc` query param (`?enc=zstd`) and optional `RK_TERMINAL_ENC` env override (`ParseTerminalEncMode` closed-set typed helper per `fab/project/code-quality.md`).
  - Send `{"op":"hello","enc":"zstd"}` via `tc.enqueueControl(...)` before starting the read loop (or synchronously before any stream can open/write) when zstd is negotiated.
  - Compress outgoing binary frames inside the single writer path (`tc.writeFrame`) without changing per-stream queue depth (`streamQueueDepth`), short-frame priority scheduling (`shortFrameMax`), or `tmuxmux` `AckBytes(f.creditBytes)` (which MUST continue crediting the uncompressed tmux payload byte count, NOT the compressed WS byte count!).
  - Release the zstd encoder on teardown after `<-writerDone` exits.
- **Do NOT change `RK_TERMINAL_MUX` default** — it MUST remain `legacy` until Gate G2 human review.

### 3. Frontend Implementation (`app/frontend/src/lib/relay-mux.ts` & `package.json`)

- Add a minimal, statically bundled zstd decoder dependency to `app/frontend/package.json` (e.g. `fzstd` for synchronous per-frame decoding, or a minimal statically bundled streaming WASM decoder if streaming mode is required by benchmark results).
  - **Static import invariant** (`docs/memory/hexokit/ui/terminal.md` § Static import bundling): Import the decoder statically at top-of-file so it bundles into the terminal chunk and NEVER triggers a runtime dynamic `import()` / `fetch()` against the browser's 6-connection HTTP/1.1 pool at terminal-init time.
- Update `app/frontend/src/lib/relay-mux.ts`:
  - Update `terminalsSocketURL()` to append `enc=zstd` unless `?enc=none` is set (combining with `relay=legacy` via `URLSearchParams` and latching `encNone` on the instance just like `relayLegacy`).
  - Handle `{"op":"hello","enc":"zstd"}` in `handleControl` **before** the `typeof msg.id !== "number"` stream-ID guard (mirroring `pong`), flipping `this.zstdEnabled = true` for the active WebSocket connection (resetting `this.zstdEnabled = false` on `ws.onopen` / `ws.onclose`).
  - Update `handleData(buf: ArrayBuffer)`:
    - When `!this.zstdEnabled`: unchanged `[u32 BE streamId][payload]` dispatch.
    - When `this.zstdEnabled`: require `buf.byteLength >= 5`, read `id = view.getUint32(0, false)` and `flag = view.getUint8(4)`:
      - `flag === 0x00`: dispatch `new Uint8Array(buf, 5)` directly (zero copy, zero decode overhead).
      - `flag === 0x01`: decompress `new Uint8Array(buf, 5)` and dispatch the decoded `Uint8Array` to `s.onData(...)`.
      - Unknown flag or decompression error: catch cleanly without crashing the socket loop (log/drop malformed frame safely).
  - Preserve all existing `RelayMux` behaviors: stream framing, hidden-page & OS power suspension, liveness heartbeat/wake probes, `in-place switch`, deferred reset, adaptive flush, and `echo-latency` timestamps (`__rkRecvAt` / `terminal-client.tsx`).

### 4. Tests, Verification & Full G2 Benchmark Suite

- **Backend unit + `-race` tests (`app/backend/api/terminals_zstd_test.go`)**:
  - Round-trip compression & decompression across varied payload sizes (1 B, 64 B, 65 B, 4 KiB, 16 KiB, 64 KiB).
  - Small-frame bypass verification (`<= 64 B` always produces `encFlag == 0x00` with literal payload).
  - Multi-stream ANSI TUI flood compression ratio assertion (`>= 4×` compression ratio on representative ANSI TUI payload).
  - Negotiation & fallback over real `httptest` WebSocket `/ws/terminals`:
    - `?enc=zstd` emits `{"op":"hello","enc":"zstd"}` before stream data and frames binary output with `[streamId][flag][payload]`.
    - Omitting `enc` or passing `?enc=none` (or `RK_TERMINAL_ENC=none`) omits `hello` and sends raw `[streamId][payload]`.
  - Malformed frame / invalid zstd payload handling and clean encoder close / resource release under `-race`.
  - Credit accounting test verifying `tmuxmux` `AckBytes` credits uncompressed byte count rather than compressed wire size.
- **Frontend unit tests (`app/frontend/src/lib/relay-mux.test.ts`)**:
  - Compressed (`flag=0x01`) and uncompressed (`flag=0x00`) binary frame dispatch after `{"op":"hello","enc":"zstd"}`.
  - Transparent uncompressed fallback when server omits `hello` or sends no `enc:"zstd"`.
  - `?enc=none` query param suppression and instance latching across reconnects, plus `?relay=legacy&enc=zstd` URL composition.
  - Reconnect resets `zstdEnabled` to `false` until the new socket re-sends `hello`.
  - Malformed/truncated frame and corrupt zstd payload resilience (no uncaught throw).
- **Full verification suite** (run after `just setup` in the fresh worktree, with all test/demo/benchmark subprocesses wrapped in the isolated `TMUX_TMPDIR` subshell):
  1. `just lint`
  2. `just test-backend-race`
  3. `just test-frontend`
  4. `just test-e2e`
  5. `just build`
  6. `just demo window-switch` (for PR evidence)
- **Full End-to-End Benchmark & G2 Review Summary**:
  - Build `tmux` from a fresh `origin/hexokit-perf` checkout of `/home/ubuntu/code/shllai/tmux` in a temporary directory (`/tmp/...`) and pass `--tmux-bin <built-tmux>`.
  - Run complete `just bench-terminal --tmux-bin <built-tmux>` covering **ALL workloads** (`switch,echo,flood,board,go`), on **BOTH localhost and `--wan`**, comparing:
    - **Before**: `--relay legacy` (baseline PTY, uncompressed — e.g. with `RK_TERMINAL_ENC=none` or `--before hexokit-perf` baseline)
    - **After**: `--relay mux` (`stream-mux` + 60 Hz adaptive pacing + streaming zstd)
  - Embed both localhost and WAN `### Terminal Benchmark` tables + `just demo window-switch` evidence in the PR body targeting **`hexokit-perf`**.
  - Present a structured **G2 Gate Summary** evaluating every localhost and WAN metric against all six Target Outcomes criteria from the plan, explicitly flagging any incomplete or degraded coverage (e.g. if `--wan` `sudo tc` shaping is unavailable or any single criterion misses target).

### 5. Mandatory Operational & Isolation Constraints

- **Repo paths**: Use `/home/ubuntu/code/shllai/hexokit` and `/home/ubuntu/code/shllai/tmux` (in place of `/home/sahil/code/shllai/...`).
- **Branch & release guardrails**:
  - Target **`hexokit-perf`** only (`fab status set-base-branch 261219-0w2t-terminals-ws-streaming-zstd hexokit-perf`).
  - Do **NOT** tag, release, or promote anything (`v3.8a-hk8` already exists).
  - Do **NOT** change the `RK_TERMINAL_MUX` default (`legacy`) — leave promotion and default-relay changes for human review at Gate **G2**.
- **Fresh worktree setup**: Run `just setup` in the fresh worktree before testing.
- **Fresh tmux build**: Build `tmux` from a fresh `origin/hexokit-perf` checkout of `/home/ubuntu/code/shllai/tmux` in a temporary directory and pass `--tmux-bin <built-tmux>` to `just bench-terminal`.
- **Subprocess tmux socket isolation**: For test, demo, and benchmark subprocesses **only**, run inside a subshell that isolates tmux sockets from the host while keeping normal operator and agent sessions outside that subshell:

```bash
(
  unset TMUX TMUX_PANE
  export TMUX_TMPDIR="$(mktemp -d /tmp/hk-rig.XXXXXXXX)"
  trap 'rm -rf "$TMUX_TMPDIR"' EXIT
  # run test / demo / benchmark command here
)
```

## Affected Memory

- `hexokit/api-and-sockets`: (modify) document `/ws/terminals?enc=zstd` negotiation, `{"op":"hello","enc":"zstd"}` control frame, `[u32 BE streamId][u8 flag][payload]` compressed binary framing, `<= 64 B` interactive echo bypass, `RK_TERMINAL_ENC` override, and transparent uncompressed fallback
- `hexokit/ui/terminal`: (modify) document `RelayMux` `?enc=zstd` / `?enc=none` negotiation and instance latching, `hello` control handling, static-bundled zstd decoding in `handleData`, and reconnect reset behavior

## Impact

- **Backend**:
  - `app/backend/go.mod` (promote `github.com/klauspost/compress` from indirect to direct)
  - `app/backend/api/terminals_zstd.go` (new)
  - `app/backend/api/terminals_zstd_test.go` (new)
  - `app/backend/api/terminals_ws.go`
- **Frontend**:
  - `app/frontend/package.json` & `pnpm-lock.yaml` (add minimal static-bundled zstd decoder dependency)
  - `app/frontend/src/lib/relay-mux.ts`
  - `app/frontend/src/lib/relay-mux.test.ts`
- **Benchmark harness (if needed for clean uncompressed legacy A/B)**:
  - `scripts/bench-terminal.sh` (optional `--enc` / `RK_TERMINAL_ENC` plumbing if required to keep `--relay legacy` uncompressed on the same build)
- **External build dependency (read-only temp build)**:
  - `/home/ubuntu/code/shllai/tmux` `origin/hexokit-perf` built in `/tmp/` and passed via `--tmux-bin`
- **No changes** to `main`, `shllai/tmux` commits, release tags, or `RK_TERMINAL_MUX` default (`legacy`).

## Open Questions

None — all requirements, wire negotiation, fallback behavior, test/benchmark verification, G2 summary criteria, and operational guardrails are specified by the P2-H2 brief and user prompt.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Target `hexokit-perf` only; do not tag, release, promote (`v3.8a-hk8` already exists), or change `RK_TERMINAL_MUX` default (`legacy`) | Explicitly mandated by user prompt and plan Decisions Already Taken; human Gate G2 owns promotion and default flip | S:95 R:95 A:95 D:95 |
| 2 | Certain | Negotiate compression via `/ws/terminals?enc=zstd` with server `{"op":"hello","enc":"zstd"}` control frame and transparent fallback to uncompressed binary frames when omitted or `?enc=none` | Specified verbatim in P2-H2 brief; guarantees zero breakage for older clients/servers and plain WS tools | S:95 R:90 A:95 D:95 |
| 3 | Certain | Use `github.com/klauspost/compress/zstd` (`SpeedFastest`, bounded 128 KiB window) in Go with `<= 64 B` raw bypass flag (`[u32 BE streamId][u8 flag][payload]`) so small interactive echoes incur zero compression overhead | Specified in P2-H2 brief; `klauspost/compress` is already in `app/backend/go.mod`, and `<= 64 B` bypass preserves idle echo latency budget (`p50 <= 21 ms`, `p99 <= 40 ms`) | S:90 R:90 A:90 D:90 |
| 4 | Certain | Start with per-frame `zstd` (`EncodeAll`) + statically imported `fzstd` in `RelayMux`, upgrading to cross-frame streaming zstd only if the `flood` benchmark falls short of the ≥ 5× WS KB G2 target | Brief explicitly permits either per-frame (`fzstd`) or streaming WASM decoder; static `fzstd` is ~8 KB pure JS with zero async WASM init or HTTP/1.1 connection-budget risk, and is easy to verify empirically against the 5× target | S:80 R:80 A:85 D:75 |
| 5 | Certain | Support server-side `RK_TERMINAL_ENC=none` (defaulting to enabled) and client-side `?enc=none` so `just bench-terminal` can cleanly compare uncompressed `--relay legacy` against zstd-compressed `--relay mux` | Required by P2-H2 brief's Before (`--relay legacy`, baseline PTY uncompressed) vs After (`--relay mux`, stream-mux + pacing + zstd) benchmark contract while keeping zstd enabled by default on `/ws/terminals` | S:80 R:90 A:90 D:80 |
| 6 | Certain | Run `just setup` first, build `tmux` from a fresh `origin/hexokit-perf` checkout in `/tmp` for `--tmux-bin`, wrap test/demo/benchmark subprocesses only in an isolated `TMUX_TMPDIR` subshell with `TMUX`/`TMUX_PANE` unset, and summarize localhost + WAN results against all G2 criteria flagging incomplete coverage | Explicitly mandated in user prompt to protect host tmux servers and deliver a complete G2 decision summary | S:95 R:95 A:95 D:95 |

6 assumptions (6 certain, 0 confident, 0 tentative, 0 unresolved).
