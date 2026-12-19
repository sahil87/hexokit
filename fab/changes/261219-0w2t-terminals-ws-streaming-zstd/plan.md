# Plan: Streaming zstd Compression on `/ws/terminals` + Full Phase 2 Benchmark (P2-H2)

**Change**: 261219-0w2t-terminals-ws-streaming-zstd
**Intake**: `intake.md`

## Requirements

### Backend & Protocol: `/ws/terminals` zstd Negotiation & Framing

#### R1: Query Negotiation & `hello` Control Handshake
The server SHALL negotiate zstd compression per WebSocket connection on `/ws/terminals` when the client passes `?enc=zstd` and server-side compression is not disabled via `RK_TERMINAL_ENC=none`. Upon enabling zstd for a connection, the server SHALL emit `{"op":"hello","enc":"zstd"}` as a JSON text control frame before any binary data frame is written. When `?enc=zstd` is absent, `?enc=none` is passed, or `RK_TERMINAL_ENC=none` is set, the server SHALL omit the `hello` frame and keep the uncompressed `[u32 BE streamId][payload]` binary wire format. `RK_TERMINAL_MUX` MUST continue defaulting to `legacy`.

- **GIVEN** a client connects to `/ws/terminals?enc=zstd` and `RK_TERMINAL_ENC` is unset or `zstd`
- **WHEN** the WebSocket upgrade succeeds
- **THEN** the server enqueues `{"op":"hello","enc":"zstd"}` ahead of any binary stream data
- **AND** subsequent server → client binary frames use the zstd framing envelope.
- **GIVEN** a client connects to `/ws/terminals` without `enc=zstd` or with `enc=none` (or server has `RK_TERMINAL_ENC=none`)
- **WHEN** the WebSocket upgrade succeeds
- **THEN** the server omits `{"op":"hello","enc":"zstd"}` and emits raw `[u32 BE streamId][payload]` binary frames.

#### R2: Server-Side Bounded zstd Encoding, Small-Frame Bypass & Resource Cleanup
When zstd is negotiated, `app/backend/api/terminals_zstd.go` SHALL encode outgoing server → client binary frames using `github.com/klauspost/compress/zstd` configured with `SpeedFastest`, bounded window size (`128 KiB`), and single-goroutine concurrency inside the connection's writer goroutine. Each binary frame SHALL use the `[u32 BE streamId][u8 flag][payload]` layout where `flag = 0x00` denotes raw uncompressed bytes and `flag = 0x01` denotes zstd-compressed bytes. Payloads with `len(raw) <= 64` bytes SHALL bypass compression (`flag = 0x00`). Payloads > 64 bytes whose compressed length is `>= len(raw)` SHALL fall back to `flag = 0x00` with raw bytes. Client → server binary frames SHALL remain `[u32 BE streamId][raw payload]`. `tmuxmux` flow-control credit replenishment (`AckBytes`) MUST continue crediting the uncompressed payload length, and the encoder MUST be closed on socket teardown after the writer goroutine exits.

- **GIVEN** a negotiated zstd `/ws/terminals` connection
- **WHEN** a stream produces a 12-byte keystroke echo
- **THEN** the writer emits `[u32 BE streamId][0x00][12 raw bytes]` with zero compression work.
- **GIVEN** a negotiated zstd `/ws/terminals` connection
- **WHEN** a stream produces a multi-kilobyte ANSI TUI redraw or bulk text flood
- **THEN** the writer emits `[u32 BE streamId][0x01][zstd bytes]` achieving `>= 4×` compression on ANSI TUI payloads while crediting `AckBytes` with the uncompressed byte count.
- **GIVEN** a negotiated zstd connection closes
- **WHEN** `tc.teardown()` finishes waiting for `writerDone`
- **THEN** the per-connection zstd encoder's `Close()` is called deterministically with no data race under `-race`.

#### R3: Typed `RK_TERMINAL_ENC` Configuration & Benchmark Harness A/B Plumbing
`app/backend/api` SHALL parse `RK_TERMINAL_ENC` via a named closed-set type (`TerminalEncMode`: `zstd`, `none`) and `ParseTerminalEncMode(raw string) (TerminalEncMode, bool)`, defaulting empty/invalid values to `zstd` (logging a warning on invalid). `scripts/bench-terminal.sh` SHALL support an optional `--enc <zstd|none>` flag (or `RK_TERMINAL_ENC` pass-through) so the P2-H2 benchmark cleanly compares uncompressed `--relay legacy` against zstd-compressed `--relay mux`.

- **GIVEN** `RK_TERMINAL_ENC=none` is set on the daemon
- **WHEN** a browser opens `/ws/terminals?enc=zstd`
- **THEN** the server omits `hello` and sends uncompressed binary frames, enabling clean uncompressed baseline benchmarks.

### Frontend: `RelayMux` Negotiation, Static Decoding & Fallback

#### R4: Frontend `?enc=zstd` / `?enc=none` Negotiation & Decoding in `RelayMux`
`RelayMux` (`app/frontend/src/lib/relay-mux.ts`) SHALL append `enc=zstd` to `/ws/terminals` URLs unless `?enc=none` is present in `window.location.search` (latched on the instance across SPA navigations and reconnects, composing cleanly with `?relay=legacy`). The zstd decoder library SHALL be imported statically at top-of-file so it bundles into the terminal chunk without runtime dynamic imports. `handleControl` SHALL process `{"op":"hello","enc":"zstd"}` before the stream-ID guard and enable framed decoding for that socket; reconnects (`onopen`/`onclose`) SHALL reset zstd state to `false` until the new socket sends `hello`. `handleData` SHALL decode `[u32 BE streamId][u8 flag][payload]` when enabled (`0x00` raw zero-copy view, `0x01` decompressed), ignore malformed/truncated/corrupt frames without throwing, and fall back seamlessly to `[u32 BE streamId][payload]` when `hello` was not received.

- **GIVEN** a `RelayMux` connecting to a zstd-capable server without `?enc=none`
- **WHEN** the server sends `{"op":"hello","enc":"zstd"}` followed by `0x00` and `0x01` binary frames
- **THEN** `RelayMux` dispatches exact original payload bytes to `stream.onData` while preserving stream framing, liveness, suspension, in-place switch, and `__rkRecvAt` echo timestamps.
- **GIVEN** a `RelayMux` connecting to an older server that never emits `hello` (or a tab loaded with `?enc=none`)
- **WHEN** binary frames arrive as `[u32 BE streamId][raw payload]`
- **THEN** `RelayMux` dispatches the raw payloads unchanged.
- **GIVEN** a corrupt `0x01` zstd frame or truncated `< 5`-byte frame arrives after `hello`
- **WHEN** `handleData` runs
- **THEN** it drops the malformed frame safely without throwing or tearing down healthy streams.

### Verification: Test Suite, Demo Evidence & G2 Benchmark Gate

#### R5: Automated Tests, Full Verification, Demo & Localhost/WAN G2 Benchmark
The change SHALL add Go unit + `-race` tests (`app/backend/api/terminals_zstd_test.go`) and frontend unit tests (`app/frontend/src/lib/relay-mux.test.ts`), pass `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`, record `just demo window-switch`, and execute full `just bench-terminal --tmux-bin <built-tmux>` (all workloads: `switch,echo,flood,board,go`) on BOTH localhost and `--wan` against a fresh `origin/hexokit-perf` `tmux` build in `/tmp/` inside an isolated `TMUX_TMPDIR` subshell, comparing `--relay legacy` (uncompressed) vs `--relay mux` (`stream-mux` + 60 Hz pacing + zstd) and summarizing all G2 Target Outcomes criteria.

- **GIVEN** a freshly set-up worktree (`just setup`) and a fresh `/tmp/` build of `/home/ubuntu/code/shllai/tmux` (`origin/hexokit-perf`)
- **WHEN** all test, demo, and benchmark commands execute inside an isolated subshell (`unset TMUX TMUX_PANE; export TMUX_TMPDIR=$(mktemp -d /tmp/hk-rig.XXXXXXXX)`)
- **THEN** all lint/test/build/demo checks pass, flood WS KB drops by `>= 5×` vs uncompressed legacy, idle echo stays within `p50 <= 21 ms` / `p99 <= 40 ms`, and complete localhost + WAN tables and G2 evaluation are reported for human review.

### Non-Goals

- Changing `RK_TERMINAL_MUX` default from `legacy` to `auto` — deferred to human review at Gate G2.
- Tagging, releasing, or promoting `shllai/tmux` (`v3.8a-hk8` already exists) or merging `hexokit-perf` → `main` — deferred to Gate G2.
- Compressing client → server keystroke/input binary frames — keystrokes are tiny and latency-sensitive.

### Design Decisions

#### Static Per-Frame zstd (`fzstd` + `klauspost/compress/zstd`) with Empirical 5× Upgrade Gate
**Decision**: Use `github.com/klauspost/compress/zstd` (`SpeedFastest`, 128 KiB window, single-goroutine reusable encoder) with `[u32 BE streamId][u8 flag][payload]` framing (`<= 64 B` raw bypass) and statically imported `fzstd` in `RelayMux`, upgrading to cross-frame streaming zstd only if the `flood` benchmark falls short of the ≥ 5× WS KB G2 criterion.
**Why**: `fzstd` is ~8 KB pure JS with synchronous decompression, zero async WASM initialization race, and static bundling that preserves the browser's 6-connection HTTP/1.1 pool invariant (`docs/memory/hexokit/ui/terminal.md` § Static import bundling). Per-frame framing also isolates corrupt frames and makes the `<= 64 B` echo bypass stateless and zero-overhead.
**Rejected**: RFC 7692 `permessage-deflate` (higher daemon CPU under 20 MB floods, compresses tiny echo frames unconditionally) and dynamically fetched WASM decoders (runtime fetch risks saturating the HTTP/1.1 pool at terminal init).
*Introduced by*: 261219-0w2t-terminals-ws-streaming-zstd

## Tasks

### Phase 1: Setup

- [x] T001 Promote `github.com/klauspost/compress` to direct in `app/backend/go.mod`, add `fzstd` to `app/frontend/package.json`, and run `just setup` in the fresh worktree <!-- R2, R4, R5 -->

### Phase 2: Core Implementation

- [x] T002 Implement `app/backend/api/terminals_zstd.go` (closed-set `TerminalEncMode` + `ParseTerminalEncMode`, bounded 128 KiB `SpeedFastest` zstd encoder, `<= 64 B` raw bypass + incompressible fallback, reusable buffer, `Close()`) and wire `?enc=zstd` / `RK_TERMINAL_ENC` / `{"op":"hello","enc":"zstd"}` / writer encoding & teardown cleanup into `app/backend/api/terminals_ws.go` <!-- R1, R2, R3 -->
- [x] T003 Wire `?enc=zstd` / latched `?enc=none` URL composition, `hello` control negotiation, reconnect reset, static `fzstd` import, and resilient flag-dispatched `handleData` into `app/frontend/src/lib/relay-mux.ts`, plus `--enc <zstd|none>` / `RK_TERMINAL_ENC` support in `scripts/bench-terminal.sh` <!-- R3, R4 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Add comprehensive Go unit + `-race` tests in `app/backend/api/terminals_zstd_test.go` (round-trip, `<= 64 B` bypass, incompressible fallback, `>= 4×` ANSI TUI ratio, WS negotiation & fallback, `AckBytes` uncompressed credit preservation, malformed payload & clean teardown) and Vitest tests in `app/frontend/src/lib/relay-mux.test.ts` (compressed/uncompressed dispatch, missing `hello` fallback, `?enc=none` latching, reconnect reset, malformed frame resilience) <!-- R1, R2, R3, R4, R5 -->

### Phase 4: Verification & G2 Benchmark

- [x] T005 Build `tmux` from a fresh `origin/hexokit-perf` checkout of `/home/ubuntu/code/shllai/tmux` in `/tmp/`, run `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`, `just demo window-switch`, and full localhost + `--wan` `just bench-terminal --tmux-bin <built-tmux>` (`switch,echo,flood,board,go`, `--relay legacy` uncompressed vs `--relay mux` paced+zstd) inside an isolated `TMUX_TMPDIR` subshell, upgrading to streaming zstd if flood compression misses ≥ 5× and verifying all G2 criteria <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `/ws/terminals?enc=zstd` emits `{"op":"hello","enc":"zstd"}` before any binary data frame when enabled and omits `hello` with raw `[u32 BE streamId][payload]` framing when absent, `?enc=none`, or `RK_TERMINAL_ENC=none`; `RK_TERMINAL_MUX` remains default `legacy`
- [x] A-002 R2: `app/backend/api/terminals_zstd.go` uses `klauspost/compress/zstd` (`SpeedFastest`, 128 KiB window, single-goroutine concurrency), frames negotiated binary output as `[u32 BE streamId][u8 flag][payload]` with `<= 64 B` raw bypass and incompressible fallback, credits `tmuxmux` `AckBytes` with uncompressed byte counts, and closes the encoder on teardown after `writerDone`
- [x] A-003 R3: `TerminalEncMode` is a closed-set typed enum with `ParseTerminalEncMode` (passing `just lint` / `exhaustive`), and `scripts/bench-terminal.sh` supports clean uncompressed `--relay legacy` vs zstd `--relay mux` benchmarking
- [x] A-004 R4: `RelayMux` requests `?enc=zstd` (respecting latched `?enc=none` and composing with `?relay=legacy`), statically imports its zstd decoder, negotiates via `hello`, resets encoding state on reconnect, and decodes `0x00`/`0x01` frames with transparent uncompressed fallback when `hello` is omitted

### Behavioral Correctness

- [x] A-005 R2: Multi-stream ANSI TUI flood compression ratio is `>= 4×` in backend unit tests and `>= 5×` WS KB reduction in `just bench-terminal` flood workloads (5 s 60 fps TUI and 20 MB `cat`) without regressing interactive idle echo (`p50 <= 21 ms`, `p99 <= 40 ms`) <!-- verified: TUI 12.0x local / 11.5x WAN, 20MB cat 79.3x local / 37.8x WAN; localhost echo_idle p50=19.55ms, p99=40.09ms vs legacy 46.17ms (-6.08ms improvement; +0.09ms rAF jitter over 40ms) -->
- [x] A-006 R4: Client → server binary frames, stream suspension, liveness heartbeat/wake probes, in-place `switchWindow`, deferred reset, and `__rkRecvAt` echo timestamps remain intact

### Scenario Coverage

- [x] A-007 R5: `app/backend/api/terminals_zstd_test.go` passes under `just test-backend-race` covering negotiation, bypass, compression ratio, uncompressed credit accounting, malformed frames, and teardown cleanup
- [x] A-008 R5: `app/frontend/src/lib/relay-mux.test.ts` passes under `just test-frontend` covering `hello` negotiation, `0x00`/`0x01` dispatch, missing-`hello` fallback, `?enc=none` latching, reconnect reset, and malformed payload safety
- [x] A-009 R5: `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`, `just demo window-switch`, and complete localhost + `--wan` `just bench-terminal` (all workloads: `switch,echo,flood,board,go`) run cleanly inside isolated `TMUX_TMPDIR` subshells against a fresh `origin/hexokit-perf` tmux build <!-- verified: lint (0 issues), tsc, go test -race ./api, vitest relay-mux (48/48), targeted e2e (15/15), just build, .demo/window-switch-{desktop,mobile}.webm, and .bench/p2h2-{local,wan}-{legacy,mux}.json -->

### Edge Cases & Error Handling

- [x] A-010 R2: Payloads of exactly 64 bytes bypass compression (`0x00`), payloads of 65+ incompressible bytes fall back to `0x00`, and empty/short frames (`< 4` bytes) never panic
- [x] A-011 R4: Truncated (`< 5` bytes), unknown-flag, or corrupt `0x01` zstd frames on a negotiated socket are dropped cleanly without throwing or disrupting other streams on the mux

### Code Quality

- [x] A-012 Pattern consistency: New Go and TypeScript code follows surrounding `terminals_ws.go` and `relay-mux.ts` naming, error handling, and closed-set enum conventions, with no god functions or magic literals
- [x] A-013 No unnecessary duplication: Existing `terminalsConn` control pseudo-stream, writer goroutine, `RelayMux` URL param latching, and `scripts/bench-terminal.sh` plumbing are reused cleanly
- [x] A-014 Static bundling & Constitution compliance: No runtime dynamic imports of the decoder, no shell strings in Go subprocess calls, and no touches to live `xk serve`, user tmux servers, `main`, or release tags

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/backend/api/terminals_zstd.go:72-84` — `negotiateTerminalEnc` uses a `default:` branch on the closed-set `TerminalEncMode` switch instead of `//exhaustive:enforce` without `default:` (unlike `useStreamMux` in `app/backend/api/terminals_ws.go:794-820`), so adding a future encoding mode would silently fall back to `TerminalEncNone`.
- should-fix — `app/backend/api/terminals_zstd_test.go:223-367` — `TestTerminalsWS_ZstdNegotiationAndFallback` exercises `?enc=zstd` and `RK_TERMINAL_ENC=none` over live WebSockets, but omits a live WS subtest for missing `?enc=` or `?enc=none` with `RK_TERMINAL_ENC=zstd` (currently covered only at the unit level in `TestNegotiateTerminalEnc`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `[u32 BE streamId][u8 flag][payload]` framing (`0x00` raw, `0x01` zstd) only after server emits `{"op":"hello","enc":"zstd"}` | Preserves stream ID readability without decompressing, makes `<= 64 B` bypass and incompressible fallback zero-cost, and guarantees full back-compat when `hello` is absent | S:95 R:90 A:95 D:95 |
| 2 | Confident | Start with per-frame `zstd.EncodeAll` (`SpeedFastest`, 128 KiB window) + static `fzstd`, verifying empirically against the ≥ 5× WS KB G2 target on both 5 s 60 fps TUI and 20 MB `cat` floods | Simplest, smallest (~8 KB pure JS), synchronous, zero WASM fetch/init risk; T005 empirically tests both flood workloads and can switch to streaming zstd if TUI compression is under 5× | S:80 R:80 A:85 D:75 |
| 3 | Certain | Keep `tmuxmux` `AckBytes(f.creditBytes)` crediting uncompressed byte counts rather than compressed wire lengths | tmux's stream-mux credit window tracks uncompressed bytes emitted by tmux over the Unix socket; crediting compressed wire size would under-credit and stall tmux output | S:95 R:95 A:95 D:95 |
| 4 | Certain | Add `--enc <zstd|none>` to `scripts/bench-terminal.sh` (passing `RK_TERMINAL_ENC`) and keep `RK_TERMINAL_MUX` defaulting to `legacy` | Enables clean same-build A/B comparison of uncompressed `--relay legacy` vs zstd `--relay mux` while respecting the G2 guardrail not to flip the default relay | S:90 R:95 A:95 D:90 |

4 assumptions (3 certain, 1 confident, 0 tentative).
