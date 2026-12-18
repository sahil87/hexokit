# Plan: Binary tmux stream-mux Client Pool & Terminal Relay Integration

**Change**: 261218-x3ms-tmux-binary-stream-mux
**Intake**: `intake.md`

## Requirements

### Non-Goals

- Frontend `RelayMux` / `TerminalClient` cross-session `switch` fast path and `?relay=legacy` URL pass-through — deferred to Step H3 (`relay-mux-in-place-switch`).
- Updating `configs/tmux/pinned-version.env` to `3.8a-hk7` and enforcing `stream-mux` integration tests in CI — deferred to Step H4 (`pin-tmux-3-8a-hk7-stream-mux`).

### Design Decisions

#### Virtual-Client Attribution via Dual `byName`/`byPID` `attachRegistry`
**Decision**: Append `#{client_name}` as field 12 of `clientFormat` (`ClientInfo.Name`), update `sessions.AttachResolver` to `func(pid int, clientName string) (AttachMeta, bool)`, and index `api.attachRegistry` by both `byName` (checked first) and `byPID` (fallback).
**Why**: All virtual clients on one `stream-mux` process share the mux client's `PID` (`c->pid = mux->host->pid` in `shllai/tmux`), whereas each virtual client carries a unique `c->name` (`mux-<mux_pid>-<stream_id>`). Checking `byName` first attributes each browser tab's peer/device/lastInbound independently while keeping legacy PTY attach attribution by PID 100% intact.
**Rejected**: Attributing by `PID` alone — would collide every virtual client on the same server onto one `AttachMeta`, breaking multi-viewer chips and idle tracking.
*Introduced by*: 261218-x3ms-tmux-binary-stream-mux

#### Explicit `KillServer` Hook for Cycle-Free `tmuxmux` Eviction
**Decision**: Expose `tmux.RegisterKillServerHook(fn func(server string))` in `app/backend/internal/tmux/tmux.go`, invoked inside `KillServer` right after `EvictCommandPipe(server)` and before `kill-server`, and register `tmuxmux.Evict` on it.
**Why**: `internal/tmuxmux` imports `internal/tmux` (`Binary`, `ScrubClientEnv`, `Features`), so `internal/tmux` cannot import `internal/tmuxmux`. A small hook registry preserves acyclic package layering while ensuring every `KillServer` call tears down both `cmdpipe` and `stream-mux` cleanly before stopping the server.
**Rejected**: Putting `tmuxmux` inside `internal/tmux` — would bloat `internal/tmux` and violate the H2 Brief's dedicated `internal/tmuxmux` package boundary.
*Introduced by*: 261218-x3ms-tmux-binary-stream-mux

#### WebSocket-Drain-Driven `OP_CREDIT` Replenishment
**Decision**: Attach `creditBytes uint32` to `outFrame` in `api/terminals_ws.go`, call `st.muxHandle.AckBytes(f.creditBytes)` inside `terminalsConn.drainReady()` after each successful WebSocket write, and batch `OP_CREDIT` (`0x06`) in `internal/tmuxmux` whenever uncredited bytes reach `CreditBatchThreshold` (16 KiB). Size each `StreamHandle`'s inbound event channel generously (64 events) to cover the 64 KiB `DefaultInitialCredit` window without blocking the mux reader goroutine.
**Why**: Ties backpressure directly to browser drain speed so a flooding or slow browser tab drives `mux_credit == 0` → tmux `TTY_BLOCK` on that virtual client only, while the single mux reader goroutine never blocks and sibling streams on the same pipe remain interactive.
**Rejected**: Crediting immediately on read in `internal/tmuxmux` — would defeat per-stream backpressure and allow a flooding stream to fill Go memory or stall the WebSocket writer.
*Introduced by*: 261218-x3ms-tmux-binary-stream-mux

---

### tmux Feature Probe & Client Enumeration

#### R1: `Features.StreamMux` Capability Detection
`app/backend/internal/tmux/features.go` MUST add `StreamMux bool` to `Features` and parse the `"stream-mux"` comma-separated token in `ParseFeatures`. Stock tmux output (empty or without `"stream-mux"`) MUST leave `StreamMux == false`.

- **GIVEN** `#{hexokit_features}` returns `"option-notify,no-target,no-pty,stream-mux"`
- **WHEN** `ParseFeatures` parses the string
- **THEN** `Features.StreamMux` is `true` alongside `OptionNotify`, `NoTarget`, and `NoPTY`
- **GIVEN** `#{hexokit_features}` returns `""` or `"option-notify,no-target,no-pty"`
- **WHEN** `ParseFeatures` parses the string
- **THEN** `Features.StreamMux` is `false`

#### R2: `ClientInfo.Name` Enumeration & `KillServer` Eviction Hook
`app/backend/internal/tmux/tmux.go` MUST add `Name string` to `ClientInfo`, append `"#{client_name}"` as the 12th field of `clientFormat`, populate `ClientInfo.Name` in `parseClients` when field 11 is present (retaining the 7-field compatibility floor), and provide `RegisterKillServerHook(fn func(server string))` invoked by `KillServer(server)` prior to executing `tmux kill-server`.

- **GIVEN** a 12-field `list-clients` line ending with `mux-1234-7`
- **WHEN** `parseClients` parses the line
- **THEN** `ClientInfo.Name` equals `"mux-1234-7"`
- **GIVEN** a legacy 7- to 11-field `list-clients` line without `#{client_name}`
- **WHEN** `parseClients` parses the line
- **THEN** the line still parses with `ClientInfo.Name == ""`
- **GIVEN** a registered kill-server hook
- **WHEN** `KillServer(server)` runs
- **THEN** the hook is invoked with `server` before `kill-server` executes

---

### Binary `stream-mux` Client Pool (`internal/tmuxmux`)

#### R3: Frozen Contract A Wire Framing & Handshake
`app/backend/internal/tmuxmux` MUST implement the 9-byte big-endian wire frame header `[u8 op][u32 BE stream_id][u32 BE payload_len]` for all client→server opcodes (`OP_OPEN 0x01`, `OP_SWITCH 0x02`, `OP_DATA 0x03`, `OP_RESIZE 0x04`, `OP_CLOSE 0x05`, `OP_CREDIT 0x06`, `OP_PING 0x07`) and server→client opcodes (`OP_HELLO 0x80`, `OP_OPENED 0x81`, `OP_DATA 0x82`, `OP_CLOSED 0x83`, `OP_PONG 0x84`), enforce `MaxFramePayload = 1 MiB` (rejecting larger frames and closing the mux connection), and require a `v == 1` `OP_HELLO` handshake within `HelloTimeout = 2s`.

- **GIVEN** a mux peer sending `OP_HELLO` with `{"v":1,...}` upon connect
- **WHEN** the mux connection initializes
- **THEN** handshake succeeds within 2 s and records server/mux PIDs and features
- **GIVEN** a mux peer that sends a frame with `payload_len > 1 MiB` or fails to send `OP_HELLO` within 2 s
- **WHEN** the connection reads the frame or times out
- **THEN** the connection is rejected, torn down, and any spawned child process is killed and reaped

#### R4: Per-Server Persistent Mux Pool, Stream Lifecycle & Recovery
`app/backend/internal/tmuxmux` MUST manage one persistent plain-pipe `tmux -L <server> stream-mux` process per tmux server (`exec.CommandContext`, explicit argv, `tmux.ScrubClientEnv()`, zero PTY, never resurrecting a dead server), gated behind daemon opt-in `Enable()` / `Disable()` / `CloseAll()` / `Evict(server)` (and testable via `NewPool` with an injectable dialer). It MUST expose `Open`, `(*StreamHandle).Switch`, `Write`, `Resize`, `Close`, `ClientName`, and `Events` with serialized outbound framing, monotonic `uint32` stream IDs (`>= 1`), strict `OP_OPENED`-before-`OP_DATA` delivery, typed `*ClosedError` on `OP_CLOSED` during `Open`, and dead-mux recovery that evicts the broken connection, kills/reaps the child (`cmd.Wait()`), and closes all active streams cleanly with `code: 1000`.

- **GIVEN** two concurrent `Open` calls targeting the same tmux server
- **WHEN** both execute against an enabled `Pool`
- **THEN** only one `tmux -L <server> stream-mux` process is spawned and both streams multiplex over it with distinct stream IDs
- **GIVEN** an active mux connection whose peer exits or hits EOF
- **WHEN** the reader observes EOF
- **THEN** the connection is evicted from the pool, the child is reaped, every active stream receives a clean `Closed{Code: 1000}`, and a subsequent `Open` dials a fresh mux connection

#### R5: Per-Stream Credit Backpressure & Anti-HOL Isolation
`app/backend/internal/tmuxmux` MUST send `DefaultInitialCredit` (65536) in `OP_OPEN` and expose `(*StreamHandle).AckBytes(n uint32)` which batches `OP_CREDIT` (`0x06`, 4-byte `[u32 BE add_bytes]`) whenever accumulated drained bytes reach `CreditBatchThreshold` (16384). Inbound dispatch on the single mux reader goroutine MUST NOT block on a stalled/flooding stream while sibling streams continue receiving frames.

- **GIVEN** stream 1 and stream 2 open on the same mux connection, where stream 1's consumer stops draining and sends no `AckBytes`
- **WHEN** stream 1 fills its initial 64 KiB credit window and stream 2 receives interactive `OP_DATA`
- **THEN** stream 2 receives its frames without stalling behind stream 1, and calling `AckBytes` on stream 1 emits `OP_CREDIT` once `>= 16 KiB` is acknowledged

---

### Terminal WebSocket Relay & Viewer Attribution

#### R6: Mode Selection (`RK_TERMINAL_MUX` & `?relay=legacy`) & Stock Fallback
`app/backend/api/terminals_ws.go` MUST define closed-set type `TerminalMuxMode` (`TerminalMuxAuto = "auto"`, `TerminalMuxMux = "mux"`, `TerminalMuxLegacy = "legacy"`) with `ParseTerminalMuxMode`, read `RK_TERMINAL_MUX` (default `auto`), and honor `?relay=legacy` on `/ws/terminals`. In `auto` mode, a stream MUST use `tmuxmux` iff the mux pool is enabled AND `ProbeFeatures(ctx).StreamMux && ServerFeatures(ctx, server).StreamMux`, falling back seamlessly to legacy `pty.StartWithSize` otherwise. In `mux` mode, a server lacking `stream-mux` MUST fail the stream with `closeAttachFailed` (`4001`) rather than silently falling back.

- **GIVEN** `RK_TERMINAL_MUX=auto` and a stock or `3.8a-hk5` tmux server (`StreamMux == false`)
- **WHEN** a client sends `{"op":"open",...}` on `/ws/terminals`
- **THEN** the stream attaches via the legacy `pty.StartWithSize` path and emits `{"op":"opened","id":<id>}` (no `"mux":true`)
- **GIVEN** `RK_TERMINAL_MUX=auto` on a `stream-mux` server with `/ws/terminals?relay=legacy`
- **WHEN** a client sends `{"op":"open",...}`
- **THEN** the stream uses the legacy `pty.StartWithSize` path
- **GIVEN** `RK_TERMINAL_MUX=mux` and a server without `stream-mux`
- **WHEN** a client sends `{"op":"open",...}`
- **THEN** the stream emits `{"op":"closed","id":<id>,"code":4001,...}` and does not silently fall back to PTY

#### R7: `stream-mux` Relay Path, Credit Hook & In-Place `switch` Op
On the `stream-mux` path in `app/backend/api/terminals_ws.go`, `attachStream` MUST validate `windowId` via `validate.ValidateWindowID`, skip `ResolveWindowSession`, `SelectWindowInSession`, `EnsureIsoSession`, `pty.StartWithSize`, and `daFilter`, open via `tmuxmux`, emit `{"op":"opened","id":<id>,"mux":true}` onto `st.queue` ahead of any `OP_DATA` (preserving M2), invoke `st.muxHandle.AckBytes` in `drainReady()` after writing binary frames, and route `handleDataFrame` / `resizeStream` / `teardown` to the `StreamHandle`. `/ws/terminals` MUST support `{"op":"switch","id":...,"server":...,"windowId":...,"cols":...,"rows":...,"isolate":...,"noSelect":...}`: same-server `stream-mux` streams MUST invoke in-place `OP_SWITCH` (delivering `{"op":"opened","id":...,"mux":true}` ahead of post-switch `OP_DATA`), while legacy streams or cross-server switches MUST transparently tear down the old attach and re-open cleanly under the same stream ID.

- **GIVEN** an open `stream-mux` stream on `/ws/terminals`
- **WHEN** the client sends `{"op":"open",...}` then `{"op":"switch","id":7,"server":"s","windowId":"@43",...}` on the same server
- **THEN** `opened` with `"mux":true` arrives strictly before the first data frame of `@42`, and `switch` retargets in place emitting `{"op":"opened","id":7,"mux":true}` strictly before `@43`'s first data frame without tearing down the stream
- **GIVEN** an open legacy PTY stream on `/ws/terminals`
- **WHEN** the client sends `{"op":"switch","id":7,"server":"s","windowId":"@43",...}`
- **THEN** the server transparently tears down the old PTY and attaches `@43` under stream ID `7`, emitting `{"op":"opened","id":7}` ahead of `@43`'s data

#### R8: Virtual-Client `attachRegistry` & `sessions.AttachResolver`
`api.attachRegistry` MUST maintain `byName map[string]sessions.AttachMeta` alongside `byPID`, registering `stream-mux` streams by `ClientName()` on publish and unregistering before closing the handle in `teardown()`. `sessions.AttachResolver` MUST take `(pid int, clientName string) (AttachMeta, bool)`, and `foldViewers` MUST pass `c.Name` (falling back to `c.TTY`) and `c.PID` so virtual clients sharing one `mux_pid` resolve independently as `Kind: "rk"` with their own `Peer`, `Device`, and live `LastInbound`.

- **GIVEN** two browser tabs (phone and desktop) open on the same `stream-mux` server (sharing one `mux_pid` with distinct `client_name`s `mux-500-1` and `mux-500-2`)
- **WHEN** `foldViewers` runs over `list-clients` output
- **THEN** both viewers resolve as `Kind: "rk"` with their respective `Device` (`"phone"` and `"desktop"`), `Peer`, and `LastActiveAt`

#### R9: Daemon Lifecycle Wiring (`xk serve` & `tmuxctl`)
`app/backend/cmd/xk/serve.go` MUST enable `tmuxmux.Enable()` alongside `tmux.EnableCommandPipe()`, close `tmuxmux.CloseAll()` on shutdown/defer, wire `tmuxmux.Evict` into `supervisor.OnSocketRemoved` (both snapshot-enabled and snapshot-disabled branches), and ensure `KillServer` triggers `tmuxmux.Evict`.

- **GIVEN** `xk serve` starts and later receives a shutdown signal or a tmux socket disappears
- **WHEN** shutdown or `supervisor.OnSocketRemoved(name)` fires
- **THEN** `tmuxmux.CloseAll()` / `tmuxmux.Evict(name)` closes the affected `stream-mux` child process cleanly without hanging

---

### Verification & Benchmarks

#### R10: Unit, `-race`, Live `stream-mux` Integration & Benchmark Verification
The change MUST include unit tests (fake binary-frame pipe peer), `-race` concurrency & anti-HOL tests, Go microbenchmarks in `internal/tmuxmux`, and feature-gated live `stream-mux` integration tests (`internal/tmuxmux` + `api/terminals_ws_test.go`, skipped cleanly when `!ProbeFeatures(ctx).StreamMux`). Before completion, live `stream-mux` tests MUST pass under `-race` against a locally built `shllai/tmux` binary from TM1, `just bench-terminal` legacy-vs-mux comparison MUST be executed and recorded, and `just lint`, `just test-backend-race`, `just test-frontend`, and `just test-e2e` MUST pass on the repo's pinned `3.8a-hk5` tmux.

- **GIVEN** a locally built TM1 `tmux` binary on `PATH`
- **WHEN** `go test -race ./internal/tmux/... ./internal/tmuxmux/... ./internal/sessions/... ./api/...` runs
- **THEN** all live `stream-mux` integration tests execute (not skipped) and pass with zero race warnings
- **GIVEN** the repo's pinned `3.8a-hk5` tmux binary
- **WHEN** `just lint`, `just test-backend-race`, `just test-frontend`, and `just test-e2e` run
- **THEN** all suites pass with zero regressions and `stream-mux`-only live tests skip cleanly

---

## Tasks

### Phase 1: tmux Primitives & Attribution Foundations

- [x] T001 Add `StreamMux bool` to `Features` and `"stream-mux"` parsing in `app/backend/internal/tmux/features.go` with unit tests in `app/backend/internal/tmux/features_test.go` <!-- R1 -->
- [x] T002 [P] Add `ClientInfo.Name` (`#{client_name}` 12th field on `clientFormat`, keeping 7-field floor) and `RegisterKillServerHook` in `app/backend/internal/tmux/tmux.go`, with tests in `app/backend/internal/tmux/tmux_test.go` <!-- R2 -->

### Phase 2: `internal/tmuxmux` Binary Mux Client Pool

- [x] T003 Implement binary framing (`protocol.go`: 9-byte big-endian encode/decode, opcodes `0x01..0x07` / `0x80..0x84`, 1 MiB payload bound, JSON structs, typed `*ClosedError`) in `app/backend/internal/tmuxmux/protocol.go` <!-- R3 -->
- [x] T004 Implement persistent per-server mux connection, stream handle, credit batching, and pool lifecycle (`conn.go`, `stream.go`, `pool.go`: `OP_HELLO` 2 s handshake, single reader + serialized writer, `Open`/`Switch`/`Write`/`Resize`/`AckBytes`/`Close`/`Ping`, dead-mux teardown + child reaping, `Enable`/`Disable`/`CloseAll`/`Evict`, `NewPool` dialer seam, `tmux.RegisterKillServerHook` wiring) in `app/backend/internal/tmuxmux/` <!-- R4 --> <!-- R5 -->
- [x] T005 Add comprehensive fake-pipe unit tests, `-race` concurrency & anti-HOL tests, and Go microbenchmarks in `app/backend/internal/tmuxmux/tmuxmux_test.go` <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R10 -->

### Phase 3: Relay, Viewer Attribution & Daemon Wiring

- [x] T006 Update `sessions.AttachResolver` to `func(pid int, clientName string) (AttachMeta, bool)` and `foldViewers` client-name-first lookup in `app/backend/internal/sessions/sessions.go`, updating unit tests in `app/backend/internal/sessions/sessions_test.go` <!-- R8 -->
- [x] T007 Wire `TerminalMuxMode` (`RK_TERMINAL_MUX` + `?relay=legacy`), `stream-mux` open/pump/credit/write/resize/teardown, `"mux":true` on `opened`, `{"op":"switch"}` (in-place fast path + legacy/cross-server fallback), and dual `byName`/`byPID` `attachRegistry` in `app/backend/api/terminals_ws.go` and `app/backend/api/router.go` <!-- R6 --> <!-- R7 --> <!-- R8 -->
- [x] T008 Wire `tmuxmux.Enable()`, `tmuxmux.CloseAll()`, and `tmuxmux.Evict` on `supervisor.OnSocketRemoved` in `app/backend/cmd/xk/serve.go` <!-- R9 -->

### Phase 4: API Tests, Live `stream-mux` Integration & Verification

- [x] T009 Add unit tests for `TerminalMuxMode`, `?relay=legacy`, `attachRegistry` dual lookup, and `/ws/terminals` `switch` (mux + legacy fallback), plus feature-gated live `stream-mux` integration tests in `app/backend/internal/tmuxmux/integration_test.go` and `app/backend/api/terminals_ws_test.go` <!-- R6 --> <!-- R7 --> <!-- R8 --> <!-- R10 -->
- [x] T010 Build TM1 `tmux` from `/home/sahil/code/shllai/tmux` (`origin/hexokit` or `bt-tm1` worktree) into a temp dir, run `go test -race` across live `stream-mux` tests, run `just bench-terminal` `--relay legacy` vs `--relay mux` comparison (saving table output for PR body), and verify `just lint`, `just test-backend-race`, `just test-frontend`, and `just test-e2e` pass on pinned `3.8a-hk5` <!-- R10 -->

## Execution Order

- T001 and T002 are parallelizable and must precede T004 and T006/T007.
- T003 blocks T004; T004 blocks T005, T007, and T008.
- T006 and T007 update the `AttachResolver` signature together so `app/backend` compiles cleanly.
- T009 depends on T004–T008; T010 runs final verification across both locally built TM1 `tmux` and pinned `3.8a-hk5`.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Features.StreamMux` exists and `ParseFeatures` returns `true` for `"stream-mux"` and `false` for empty/stock output
- [x] A-002 R2: `ClientInfo.Name` parses field 12 (`#{client_name}`) with 7-field floor preserved, and `KillServer` invokes registered kill hooks before `kill-server`
- [x] A-003 R3: `internal/tmuxmux` encodes/decodes 9-byte big-endian frames for all Contract A opcodes, enforces 1 MiB max payload, and performs bounded 2 s `OP_HELLO` v1 handshake
- [x] A-004 R4: `internal/tmuxmux` maintains one persistent `tmux -L <server> stream-mux` per server with concurrent stream multiplexing, clean `Open`/`Switch`/`Write`/`Resize`/`Close`/`Events`, and clean dead-mux eviction + child reaping
- [x] A-005 R5: `internal/tmuxmux` sends `DefaultInitialCredit` (64 KiB) and batches `OP_CREDIT` (`>= 16 KiB`) via `AckBytes`, preventing a stalled/flooding stream from blocking sibling streams on the mux reader
- [x] A-006 R6: `TerminalMuxMode` (`auto` | `mux` | `legacy`) via `RK_TERMINAL_MUX` and `?relay=legacy` selects `stream-mux` when supported in `auto`, falls back seamlessly on stock/`3.8a-hk5`, and fails closed (`4001`) in explicit `mux` mode when unsupported
- [x] A-007 R7: `stream-mux` path skips `ResolveWindowSession`/`SelectWindowInSession`/`EnsureIsoSession`/`pty.StartWithSize`/`daFilter`, emits `{"op":"opened","id":...,"mux":true}` ahead of first data frame, replenishes credit from `drainReady()`, and handles `{"op":"switch"}` in-place (mux) and via teardown+re-attach (legacy/cross-server)
- [x] A-008 R8: `attachRegistry` indexes virtual clients by `client_name` (`byName`) alongside `byPID`, unregisters before close/kill, and `sessions.foldViewers` attributes concurrent virtual clients sharing one `mux_pid` independently as `Kind: "rk"`
- [x] A-009 R9: `cmd/xk/serve.go` enables `tmuxmux` on startup, closes all muxes on shutdown, and evicts per server on `supervisor.OnSocketRemoved`

### Behavioral Correctness

- [x] A-010 R6: Legacy PTY relay behavior and JSON framing (`{"op":"opened","id":...}` without `"mux":true`) remain unchanged on stock tmux, `3.8a-hk5`, `RK_TERMINAL_MUX=legacy`, and `?relay=legacy`
- [x] A-011 R7: Both `OP_OPEN` and `OP_SWITCH` preserve the M2 invariant (`opened` control frame written strictly ahead of the window's first binary data frame)

### Scenario Coverage

- [x] A-012 R10: Fake-pipe unit tests and `-race` tests cover framing, handshake, concurrent streams, credit batching, anti-HOL isolation, and dead-mux recovery
- [x] A-013 R10: Feature-gated live `stream-mux` integration tests pass under `-race` against locally built TM1 `tmux` and skip cleanly on pinned `3.8a-hk5`
- [x] A-014 R10: `just lint`, `just test-backend-race`, `just test-frontend`, and `just test-e2e` pass on pinned `3.8a-hk5`, and `just bench-terminal` legacy-vs-mux comparison completes cleanly against locally built TM1 `tmux`

### Edge Cases & Error Handling

- [x] A-015 R3: Oversized frames (`> 1 MiB`), malformed `OP_HELLO`, and handshake timeouts tear down the mux cleanly without leaking goroutines or zombie processes
- [x] A-016 R4: `OP_OPEN` or `OP_SWITCH` targeting a missing window propagates `4004` (`closeWindowNotFound`) per-stream without closing the `/ws/terminals` socket or sibling streams
- [x] A-017 R7: `stream-mux` EOF/crash mid-session closes affected streams with `1000` (`closeNormal`), evicts the dead mux, and allows subsequent opens to re-dial cleanly

### Code Quality

- [x] A-018 Pattern consistency: New code follows existing `internal/tmux/cmdpipe.go` and `api/terminals_ws.go` conventions, naming, and error handling
- [x] A-019 Closed-set enum discipline: `TerminalMuxMode` uses a named type, `ParseTerminalMuxMode`, and exhaustive switches passing `just lint`
- [x] A-020 No unnecessary duplication: Existing `tmux.Binary()`, `tmux.ScrubClientEnv()`, `validate.ValidateWindowID`, and `terminalsConn` queue/scheduler primitives are reused
- [x] A-021 Process execution safety: All subprocess calls use `exec.CommandContext` with explicit argv slices, no shell strings, bounded timeouts, and explicit child reaping (`cmd.Wait()`)

### Security

- [x] A-022 R7: Both `open` and `switch` ops validate `windowId` via `validate.ValidateWindowID` and `server` via `serverFromRequestValue` before any tmux or `tmuxmux` interaction

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Size `StreamHandle` inbound event channel to 64 events so the 64 KiB `DefaultInitialCredit` window (max ~4–6 16 KiB chunks plus control frames) never stalls the single mux reader goroutine | Prevents HOL blocking across sibling streams while keeping memory strictly bounded by the per-stream credit window | S:80 R:90 A:90 D:85 |
| 2 | Confident | Perform `OP_SWITCH` on `StreamHandle` by sending the frame on the serialized writer and letting `pumpMux` forward the resulting `OP_OPENED` event in exact wire order onto `st.queue` | Guarantees zero race between `OP_OPENED` and post-switch `OP_DATA` frames and keeps the WebSocket read loop non-blocking | S:80 R:85 A:90 D:85 |
| 3 | Certain | Use `tmux -L <server> stream-mux` (always explicit `-L`, including `"default"`) with `tmux.ScrubClientEnv()` | Matches `internal/tmux` explicit-`-L` convention and avoids `TMUX`/`TMUX_PANE` leakage | S:95 R:95 A:100 D:100 |

3 assumptions (1 certain, 2 confident, 0 tentative).
