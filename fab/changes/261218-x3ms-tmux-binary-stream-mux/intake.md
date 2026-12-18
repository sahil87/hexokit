# Intake: Binary tmux stream-mux Client Pool & Terminal Relay Integration

**Change**: 261218-x3ms-tmux-binary-stream-mux
**Created**: 2026-12-18

## Origin

> Execute step H2 (Add internal/tmuxmux binary mux client pool + Features.StreamMux probe + wire api/terminals_ws.go (RK_TERMINAL_MUX=auto|mux|legacy, credit backpressure, in-place switch, virtual-client attachRegistry, stock fallback) + race & live-stream-mux integration tests) of the plan at /home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H2 Brief.

This change implements **Step H2** (Wave 2) of Phase 1 plan `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md` ("`just bench-terminal` Harness & Binary `stream-mux` (`no-attach-pty` + Atomic Snapshot)").

- **Upstream prerequisites already completed**:
  - **H1** (`261218-tc4i-bench-terminal-harness`): `just bench-terminal` harness (`scripts/bench-terminal.sh`, Playwright + Go benchmark runners, `--relay <auto|mux|legacy>`, `--tmux-bin <path>`, `--compare`, Markdown PR-body table).
  - **TM1** (`/home/sahil/code/shllai/tmux`, branch `bt-tm1` / worktree `/home/sahil/code/shllai/tmux.worktrees/bt-tm1`): `shllai/tmux` `stream-mux` binary stream multiplexer (`stream-mux.c`, virtual `struct client`s, `#{hexokit_features}` advertising `stream-mux`, atomic synchronized initial paint, per-stream credit backpressure, native `isolate` window pin, in-place `OP_SWITCH`).
- **Scope boundary**: Implement **only the H2 Brief** (backend `internal/tmux` feature/client-name support, new `internal/tmuxmux` package, `api/terminals_ws.go` + `attachRegistry` + `sessions.AttachResolver` wiring, `cmd/xk/serve.go` + eviction hooks, unit/race/live-`stream-mux` integration tests, and benchmark comparison). Frontend `RelayMux`/`TerminalClient` cross-session `switch` fast path is **H3** (out of scope here); bumping `configs/tmux/pinned-version.env` to `3.8a-hk7` and CI enforcement is **H4** (out of scope here).
- **Binding decisions**: All architectural decisions in the plan's § Decisions Already Taken, § Frozen Contracts (Contract A), and § Rules are locked and reproduced below.

## Why

1. **Per-stream child processes and kernel PTYs dominate terminal latency and resource consumption**: Today, every open browser terminal stream in `app/backend/api/terminals_ws.go` runs `ResolveWindowSession` + `SelectWindowInSession` (or `EnsureIsoSession`, spawning a hidden `_rk-iso-*` session + `link-window` + placeholder kill + `destroy-unattached`), forks `tmux attach-session` on a fresh `creack/pty` kernel PTY, scans output bytes through `daFilter` (`terminals_da.go`) to intercept and spoof tmux's DA1/DA2 probes, and tears down + re-forks on every cross-session tab switch (~50–300 ms). A 16-pane board spawns 16 child `tmux attach-session` processes, 16 kernel PTYs, and up to 16 hidden link sessions.
2. **Consequence of not adopting `stream-mux` in the Go daemon**: Even with `shllai/tmux`'s `stream-mux` implemented in TM1, HexoKit remains stuck on per-stream PTY forks, cannot eliminate DA1/DA2 round-trips or `_rk-iso-*` session churn, cannot offer sub-10 ms in-place cross-session `switch` for H3, and lacks the binary stream transport needed for Master Plan Phases 2–5.
3. **Why a persistent per-server binary mux pool with feature-gated fallback**: Opening one persistent plain-pipe `tmux -L <server> stream-mux` process per tmux server (mirroring `internal/tmux/cmdpipe.go`) eliminates all per-stream attach processes, kernel PTYs, `daFilter` scanning, and `_rk-iso-*` sessions while preserving 100% of tmux features (multi-pane windows, copy-mode, mouse, sizing, `list-clients` viewer attribution). Gating activation on `ServerFeatures(ctx, server).StreamMux && ProbeFeatures(ctx).StreamMux` (plus `RK_TERMINAL_MUX=auto|mux|legacy` and `?relay=legacy`) preserves 100% backward compatibility with stock tmux and pre-`hk7` running servers (including CI's currently pinned `3.8a-hk5`) and enables apples-to-apples A/B benchmarking on the same daemon binary.

## What Changes

### 1. Feature Detection & `list-clients` Client Name (`app/backend/internal/tmux/`)

1. **`app/backend/internal/tmux/features.go`**:
   - Add `featureStreamMux = "stream-mux"` constant.
   - Add `StreamMux bool` field to `Features`.
   - Update `ParseFeatures(raw string) Features` to set `f.StreamMux = true` on token `"stream-mux"`.
   - Update `app/backend/internal/tmux/features_test.go` to cover `"stream-mux"` parsing (both combined `"option-notify,no-target,no-pty,stream-mux"` and standalone).
2. **`app/backend/internal/tmux/tmux.go` (`ClientInfo`, `clientFormat`, `parseClients`)**:
   - Add `Name string` to `ClientInfo` (`#{client_name}`).
   - Append `"#{client_name}"` as the 12th (append-only, index 11) field of `clientFormat`, preserving the existing 7-field floor in `parseClients` so older tmuxes and existing 7–11 field test fixtures continue parsing cleanly. When field 11 is present, set `ci.Name = strings.TrimSpace(parts[11])`.
   - Note: in `shllai/tmux` TM1 (`server_client_create_virtual`), virtual clients set both `c->name` and `c->ttyname` to `mux-<mux_pid>-<stream_id>`, and share `c->pid = mux_pid`. Carrying `ClientInfo.Name` (and falling back to `ClientInfo.TTY` if `Name == ""`) gives `sessions.foldViewers` a unique per-stream viewer identity even though all virtual clients on one mux share the same `PID`.
3. **Kill-server eviction hook (`app/backend/internal/tmux/tmux.go`)**:
   - `KillServer(server)` currently calls `EvictCommandPipe(server)`. Because `internal/tmuxmux` imports `internal/tmux` (not vice versa), expose a lightweight callback registration or hook in `internal/tmux` (e.g., `RegisterKillServerHook(fn func(server string))` or an evictor hook invoked inside `KillServer` before `kill-server`) so `internal/tmuxmux` (or `cmd/xk/serve.go`) evicts the server's `stream-mux` connection cleanly on `KillServer` without introducing an import cycle.

### 2. New Package `app/backend/internal/tmuxmux/`

Create `app/backend/internal/tmuxmux/` managing **one persistent `tmux -L <server> stream-mux` plain-pipe connection per tmux server**, mirroring `internal/tmux/cmdpipe.go`'s daemon-opt-in lifecycle and Constitution §I (`exec.CommandContext`, explicit argv slice, scrubbed `TMUX`/`TMUX_PANE` env via `tmux.ScrubClientEnv()`, no PTY, no shell strings).

#### Frozen Wire Protocol (Contract A — v1)

- **Process invocation**: `exec.CommandContext(connCtx, tmux.Binary(), "-L", server, "stream-mux")` with plain stdin/stdout pipes (`cmd.StdinPipe()`, `cmd.StdoutPipe()`), `cmd.Env = tmux.ScrubClientEnv()`, zero PTY. `stream-mux` never resurrects a dead server (exits non-zero immediately if no server runs on the socket).
- **9-byte big-endian framing (both directions)**:
  ```
  [u8 op][u32 BE stream_id][u32 BE payload_len][payload (payload_len bytes)]
  ```
  - `stream_id == 0` reserved for mux-level control (`OP_HELLO`, `OP_PING`, `OP_PONG`).
  - Maximum single frame `payload_len`: **1 MiB** (`1 << 20`). Reject and close the mux connection immediately on violation.
- **Client (Go) → Server opcodes**:
  - `0x01` `OP_OPEN` (`stream_id > 0`): JSON `{"window_id":"@42","cols":120,"rows":32,"isolate":false,"no_select":false,"term":"xterm-256color","initial_credit":65536}`
  - `0x02` `OP_SWITCH` (`stream_id > 0`): JSON `{"window_id":"@43","cols":120,"rows":32,"isolate":false,"no_select":false}`
  - `0x03` `OP_DATA` (`stream_id > 0`): raw input bytes (keystrokes, mouse, bracketed paste)
  - `0x04` `OP_RESIZE` (`stream_id > 0`): 4 bytes `[u16 BE cols][u16 BE rows]`
  - `0x05` `OP_CLOSE` (`stream_id > 0`): 0 bytes
  - `0x06` `OP_CREDIT` (`stream_id > 0`): 4 bytes `[u32 BE add_bytes]`
  - `0x07` `OP_PING` (`stream_id == 0`): opaque bytes (`<= 64` bytes)
- **Server → Client (Go) opcodes**:
  - `0x80` `OP_HELLO` (`stream_id == 0`): JSON `{"v":1,"pid":<server_pid>,"mux_pid":<client_pid>,"features":["stream-mux","isolate","switch","credit","sync-init"]}`
  - `0x81` `OP_OPENED` (`stream_id > 0`): JSON `{"session":"work","window_id":"@42","client_name":"mux-1234-7"}`
  - `0x82` `OP_DATA` (`stream_id > 0`): raw terminal output bytes (chunked `<= 16 KiB` per frame)
  - `0x83` `OP_CLOSED` (`stream_id > 0`): JSON `{"code":4004|4001|1000,"reason":"..."}`
  - `0x84` `OP_PONG` (`stream_id == 0`): echoed ping payload

#### Pool, Connection & Stream Architecture

- **Pool (`Pool` + process-wide `DefaultPool` / package-level `Enable`, `Disable`, `CloseAll`, `Evict`)**:
  - Disabled by default so short-lived CLI commands never keep persistent mux children; enabled by `cmd/xk/serve.go` (`tmuxmux.Enable()`), closed on shutdown (`tmuxmux.CloseAll()`), and evicted per server on `KillServer` and `tmuxctl` `supervisor.OnSocketRemoved` (`tmuxmux.Evict(server)`).
  - Supports constructing isolated `*Pool` instances for tests (`NewPool(...)` with injectable spawn/pipe dialer seam so unit tests drive an in-process fake binary-frame peer over `io.Pipe()` without spawning tmux).
  - One `*muxConn` per server name, lazily dialed on first `Open` and protected against concurrent dial storms (serialized per-server dial).
  - **Handshake**: Upon spawning `stream-mux`, wait up to **2 s** (or caller `ctx`) for `OP_HELLO` (`v == 1`); on timeout, non-v1, or EOF, kill and reap the child process cleanly and return an error.
  - **Single reader goroutine + serialized writer**:
    - One reader goroutine reads 9-byte headers + validated payloads (`<= 1 MiB`) from stdout and dispatches inbound frames to the stream registered under `stream_id` (or `OP_PONG` waiter on `stream_id == 0`).
    - All outbound writes to stdin are serialized under a write mutex (`writeFrame(op, streamID, payload)`), keeping framing atomic under concurrent `Open`/`Switch`/`Write`/`Resize`/`Credit`/`Close` calls.
  - **Dead-mux recovery & reaping**:
    - On reader EOF/error, oversized frame, write error, or eviction, mark the `*muxConn` dead, remove it from the pool's server map, close stdin, kill + reap the subprocess (`cmd.Wait()` — zero zombie PIDs), and deliver a clean synthetic close (`code: 1000`, `"mux disconnected"`) to every active stream on that connection so `terminals_ws.go` emits `{"op":"closed","id":...,"code":1000}` and `RelayMux` re-opens cleanly on a fresh mux connection.
  - **Stream ID allocation**: Monotonic `uint32` allocator per `*muxConn` starting at `1` (never `0`, skipping any still-active ID on wrap).

#### Public API (`internal/tmuxmux`)

```go
const (
    DefaultInitialCredit = 65536     // 64 KiB (matches Contract A INITIAL_CREDIT)
    CreditBatchThreshold = 16384     // 16 KiB replenishment batch threshold
    MaxFramePayload      = 1 << 20   // 1 MiB wire bound
    HelloTimeout         = 2 * time.Second
)

type OpenReq struct {
    WindowID      string
    Cols          uint16
    Rows          uint16
    Isolate       bool
    NoSelect      bool
    Term          string // defaults to "xterm-256color"
    InitialCredit uint32 // defaults to DefaultInitialCredit
}

type SwitchReq struct {
    WindowID string
    Cols     uint16
    Rows     uint16
    Isolate  bool
    NoSelect bool
}

type OpenedInfo struct {
    Session    string `json:"session"`
    WindowID   string `json:"window_id"`
    ClientName string `json:"client_name"`
}

type ClosedInfo struct {
    Code   int    `json:"code"`
    Reason string `json:"reason"`
}

type StreamEvent struct {
    Opened *OpenedInfo
    Data   []byte
    Closed *ClosedInfo
}
```

- `(*Pool).Open(ctx context.Context, server string, req OpenReq) (*StreamHandle, error)`:
  - Allocates a mux `stream_id`, registers the stream handle before writing `OP_OPEN` so no inbound frame can race registration, sends `OP_OPEN`, and waits (bounded by `ctx`) for the initial `OP_OPENED` or `OP_CLOSED`.
  - On `OP_CLOSED` during `Open`, returns a typed `*ClosedError{Code, Reason}` (so `terminals_ws.go` maps `4004`/`4001` cleanly to per-stream `closed` frames without losing the exact close code/reason).
  - On `OP_OPENED`, records `ClientName`, `Session`, `WindowID` on the handle and returns `*StreamHandle`. Any `OP_DATA` frames arriving after `OP_OPENED` are buffered in order in the handle's event channel (strict `OP_OPENED` → `OP_DATA` ordering preserved).
- `(*StreamHandle).Switch(ctx context.Context, req SwitchReq) (OpenedInfo, error)`:
  - Sends `OP_SWITCH` for the handle's `stream_id`.
  - Inbound `OP_OPENED` and subsequent `OP_DATA` (or `OP_CLOSED` if the target window doesn't exist) flow in strict wire order through the stream's event stream (and/or `Switch` returns once `OP_SWITCH` is sent or `OP_OPENED` is observed — crucially, `terminals_ws.go` must enqueue `{"op":"opened","id":<wsID>,"mux":true}` onto `st.queue` **strictly ahead of** the first post-switch `OP_DATA` frame, preserving M2).
  - Note: in TM1 (`stream-mux.c`), `OP_SWITCH` to a missing window emits `OP_CLOSED(4004)` and destroys the virtual client; the handle must clean up its registry entry and emit `Closed` cleanly in that case.
- `(*StreamHandle).Write(data []byte) error`: Sends `OP_DATA` (`0x03`), chunking if `len(data) > MaxFramePayload`.
- `(*StreamHandle).Resize(cols, rows uint16) error`: Sends `OP_RESIZE` (`0x04`, 4-byte `[u16 BE cols][u16 BE rows]`).
- `(*StreamHandle).AckBytes(n uint32)`: Tracks bytes drained to the WebSocket for this stream; once accumulated uncredited bytes reach `CreditBatchThreshold` (16 KiB), sends `OP_CREDIT` (`0x06`, 4-byte `[u32 BE add_bytes]`) to replenish the server's per-stream credit window.
- `(*StreamHandle).Close() error`: Idempotent (`sync.Once`); unregisters the stream and sends `OP_CLOSE` (`0x05`).
- `(*StreamHandle).ClientName() string`: Returns `mux-<mux_pid>-<stream_id>` from `OP_OPENED`.
- `(*StreamHandle).Events() <-chan StreamEvent`: Ordered inbound event stream (`Opened` for subsequent switches, `Data`, `Closed`); closed when the stream terminates.
- **Anti-HOL invariant on the mux reader goroutine**: Because each `StreamHandle` has a credit budget bounded by `DefaultInitialCredit` (64 KiB) and tmux stops sending `OP_DATA` (`TTY_BLOCK`) once `credit == 0` (chunks `<= 16 KiB`), a stream can have at most `~4–6` unacknowledged data frames in flight at once. Sizing the handle's inbound buffer generously enough to hold the entire credit window (e.g., 64 events) guarantees the single mux reader goroutine **never blocks** on a flooding stream's consumer — backpressure happens purely through tmux's `mux_credit == 0` / `TTY_BLOCK`, completely isolating interactive sibling streams on the same Unix pipe.

### 3. Wire into `app/backend/api/terminals_ws.go`, `attachRegistry` & `internal/sessions`

#### Mode Selector (`RK_TERMINAL_MUX` & `?relay=legacy`)

- Define a closed-set Go type per `fab/project/code-quality.md`:
  ```go
  type TerminalMuxMode string
  const (
      TerminalMuxAuto   TerminalMuxMode = "auto"
      TerminalMuxMux    TerminalMuxMode = "mux"
      TerminalMuxLegacy TerminalMuxMode = "legacy"
  )
  func ParseTerminalMuxMode(raw string) (TerminalMuxMode, bool)
  ```
- Resolution rules:
  - Read `RK_TERMINAL_MUX` env var (empty → `auto`; invalid value logs a warning and defaults to `auto`).
  - Optional query parameter `?relay=legacy` on `/ws/terminals` forces legacy PTY mode for that WebSocket connection (dev/benchmark A/B escape hatch; any other query value is ignored).
  - Effective per-stream selection when opening a stream on `server`:
    - `legacy` (or `?relay=legacy`): always use existing `pty.StartWithSize` path.
    - `auto` (default): use `tmuxmux` when `tmuxmux` pool is enabled AND `tmux.ProbeFeatures(ctx).StreamMux && tmux.ServerFeatures(ctx, server).StreamMux`; otherwise seamlessly fall back to legacy `pty.StartWithSize`.
    - `mux`: prefer `tmuxmux` when `tmux.ProbeFeatures(ctx).StreamMux && tmux.ServerFeatures(ctx, server).StreamMux` (and enable/use pool even if the test harness didn't run `xk serve`, or when server advertises `stream-mux`); if the server genuinely does not support `stream-mux`, fail or fall back cleanly as appropriate (documenting clearly: in `mux` mode on a server without `stream-mux`, return `closeAttachFailed` rather than silently falling back so `--relay mux` benchmarks cannot accidentally measure legacy mode!).
  - Inject the mux pool and feature probe through `Server` fields / test seams (defaulting to `tmuxmux.DefaultPool` and `tmux.ProbeFeatures`/`tmux.ServerFeatures`) so unit tests and `api` integration tests can exercise both modes cleanly without global races.

#### `stream-mux` Attach, Data, Credit, Resize, Switch & Close Paths

- **On `open` (when `stream-mux` is selected)**:
  - Validate `op.WindowID` via `validate.ValidateWindowID` (unchanged — Constitution §I).
  - Trigger `tc.s.reloadConfigForAttach(server)` (async, managed-only, unchanged).
  - **Skip** `ResolveWindowSession`, `SelectWindowInSession`, `EnsureIsoSession`, `pty.StartWithSize`, and `daFilter` completely.
  - Note on pinned windows: check whether `op.Isolate` should be passed as-is or also set `true` if the window has a `_rk-pin-*` session? Wait — check behavior: on legacy, viewing a pinned window attached to `_rk-pin-*` so it wouldn't yank home's active window; on `stream-mux`, `stream_mux_resolve_session` picks the non-pin home session when `isolate: false`. For board panes, the frontend already passes `isolate: true` (or for direct viewing of a pinned window, passing `op.Isolate` directly matches the H2 Brief: "Skip `ResolveWindowSession`, `SelectWindowInSession`, `EnsureIsoSession`, `pty.StartWithSize`, and `daFilter` completely — send a single `OP_OPEN` to `tmuxmux`!"). Zero extra subprocesses on the hot path!
  - Call `muxPool.Open(resolveCtx, server, tmuxmux.OpenReq{WindowID: op.WindowID, Cols: cols, Rows: rows, Isolate: op.Isolate, NoSelect: op.NoSelect})`.
    - On `*tmuxmux.ClosedError`: map `Code`/`Reason` directly to `failClosed(ce.Code, ce.Reason)`.
    - On other dial/open error: `failClosed(closeAttachFailed, ...)`.
  - Publish `st.muxHandle = handle` and `st.server = server` under `tc.mu` (if stream was closed while opening, call `handle.Close()` and return).
  - Register in `tc.s.attachRegistry` by `handle.ClientName()` (`mux-<mux_pid>-<stream_id>`) with `AttachMeta{Peer, Device, ConnectedAt, LastInbound: tc.lastInbound.Load}` and wire `st.unregister` to unregister by client name before `handle.Close()` in `st.teardown()`.
  - Enqueue `{"op":"opened","id":op.ID,"mux":true}` onto `st.queue` ahead of any data frame (M2 invariant). On legacy PTY attaches, emit `{"op":"opened","id":op.ID}` (or `"mux":false` omitted via `omitempty`, keeping legacy wire JSON byte-identical).
  - Start `pumpMux(st)` reading `handle.Events()`:
    - On `Data`: prefix with `[u32 BE st.id]` (zero `daFilter`!), enqueue `outFrame{data: frame, creditBytes: uint32(len(ev.Data))}` onto `st.queue` (blocking if `st.queue` is full; because the mux reader doesn't block, only this stream stalls until drained).
    - On `Opened` (from an in-place `OP_SWITCH`): enqueue `outFrame{control: mustMarshalOpened(st.id, true)}` onto `st.queue` **strictly ahead of** any subsequent `Data` frames (preserving M2 on switch too!).
    - On `Closed`: call `tc.closeStream(st.id, ev.Closed.Code, ev.Closed.Reason)` and exit.
  - **Credit replenishment in `drainReady()`**:
    - When `drainReady()` successfully writes an `outFrame` with `creditBytes > 0` to the WebSocket, call `st.muxHandle.AckBytes(f.creditBytes)`.
    - This ties tmux's per-stream credit window directly to actual WebSocket write completion: a slow/flooding browser tab stops draining `st.queue` → `AckBytes` pauses → `mux_credit` reaches 0 → tmux sets `TTY_BLOCK` on that virtual client only → sibling streams on the same mux pipe stay completely unblocked.
- **Input (`handleDataFrame`)**:
  - When `st.muxHandle != nil`, call `st.muxHandle.Write(msg[4:])`; else write to `st.ptmx` as before.
- **Resize (`resizeStream`)**:
  - When `st.muxHandle != nil`, call `st.muxHandle.Resize(cols, rows)`; else `pty.Setsize(ptmx, ...)` as before.
- **New `/ws/terminals` `switch` control op**:
  - Inbound JSON: `{"op":"switch","id":7,"server":"...","windowId":"@43","cols":120,"rows":32,"isolate":false,"noSelect":false}`.
  - Validate `ctl.WindowID` via `validate.ValidateWindowID`; on invalid ID, close stream with `closeWindowNotFound` (`4004`).
  - Lookup live stream `st` under `tc.mu`:
    - **Fast path (same server AND `st.muxHandle != nil`)**: invoke `st.muxHandle.Switch(ctx, tmuxmux.SwitchReq{...})` off the read loop (or synchronously via the non-blocking serialized writer, since `OP_SWITCH` only writes one tiny JSON frame and `pumpMux` delivers the `OP_OPENED` reply onto `st.queue` ahead of the new window's first `OP_DATA` frame!). Wait — executing `Switch` as a non-blocking frame send means `OP_OPENED` arrives in exact wire order on `handle.Events()` and `pumpMux` enqueues `{"op":"opened","id":st.id,"mux":true}` strictly ahead of the first post-switch `OP_DATA` frame, with zero race between `Switch()` and `pumpMux`!
    - **Fallback path (legacy PTY stream OR switching across different tmux servers)**: transparently close the existing stream (without emitting an unexpected mid-switch `closed` if re-opening on the same `id` — tear down old underlying attach/handle, replace `tc.streams[id]` with a fresh placeholder stream, and run `attachStream` with the new `openOp`) so the client still receives `{"op":"opened","id":7,...}` followed by the new window's data regardless of server version or server change.
- **Teardown (`st.teardown`)**:
  - Unregister from `attachRegistry` BEFORE closing `st.muxHandle` (or `killAndReapAttach` on legacy) so stale entries never linger.

#### Virtual-Client Viewer Attribution (`attachRegistry` & `internal/sessions`)

- **`api.attachRegistry`** (`app/backend/api/terminals_ws.go`):
  - Extend `attachRegistry` with `byName map[string]sessions.AttachMeta` alongside `byPID map[int]sessions.AttachMeta`.
  - Add `registerName(name string, m sessions.AttachMeta)` and `unregisterName(name string)` (both nil-receiver safe, initializing `byName` lazily if nil).
  - Update `Lookup(pid int, clientName string) (sessions.AttachMeta, bool)`: check `byName[clientName]` first when `clientName != ""`, then fall back to `byPID[pid]` when `pid > 0`.
- **`internal/sessions/sessions.go`**:
  - Update `type AttachResolver func(pid int, clientName string) (AttachMeta, bool)`.
  - Update `foldViewers(clients []tmux.ClientInfo, resolve AttachResolver)`: pass `clientName := c.Name; if clientName == "" { clientName = c.TTY }` along with `c.PID` to `resolve(c.PID, clientName)`. Allow resolution whenever `resolve != nil && (c.PID > 0 || clientName != "")`.
  - Update all test callers of `AttachResolver` / `attachRegistry.Lookup` across `app/backend/`.

### 4. Daemon Lifecycle Wiring (`app/backend/cmd/xk/serve.go`)

- Enable `tmuxmux.Enable()` right next to `tmux.EnableCommandPipe()` in `cmd/xk/serve.go`, with `defer tmuxmux.CloseAll()` and explicit `tmuxmux.CloseAll()` during graceful shutdown (before `tmux.CloseCommandPipes()`).
- Wire `tmuxmux.Evict(name)` inside `supervisor.OnSocketRemoved` alongside `tmux.EvictCommandPipe(name)` (both the snapshot-enabled and snapshot-disabled branches).
- Register `tmuxmux.Evict` on `tmux`'s `KillServer` hook so `tmux.KillServer(server)` always evicts both `cmdpipe` and `tmuxmux` before sending `kill-server`.

### 5. Testing, Microbenchmarks & Live `stream-mux` Verification

1. **Unit tests (`app/backend/internal/tmuxmux/*_test.go`)**:
   - Fake in-process binary-frame peer over `io.Pipe()` testing:
     - 9-byte wire framing encode/decode, `OP_HELLO` handshake + timeout + version check, 1 MiB max frame bound rejection.
     - Full stream lifecycle: `OP_OPEN` → `OP_OPENED` → `OP_DATA` (both directions) → `OP_RESIZE` → `OP_SWITCH` → `OP_CLOSE` → `OP_CLOSED`.
     - `OP_PING` / `OP_PONG` round-trip.
     - Per-stream `OP_CREDIT` batching (`AckBytes` crossing 16 KiB threshold) and HOL isolation (flooding stream 1 with no acks never stalls stream 2 on the same mux pipe).
     - Concurrent streams (`Open`/`Write`/`Resize`/`Switch`/`Close`) under `-race`.
     - Dead-mux recovery (peer EOF tears down all active streams cleanly and re-dials on next `Open`).
   - Go microbenchmarks (`BenchmarkFrameEncodeDecode`, `BenchmarkMuxDataThroughput`) in `internal/tmuxmux` so `just bench-terminal`'s `go_bench` automatically captures `./internal/tmuxmux/...`.
2. **Unit & API tests (`app/backend/api/terminals_ws_test.go`, `app/backend/internal/tmux/features_test.go`, `app/backend/internal/sessions/sessions_test.go`)**:
   - `ParseTerminalMuxMode` + `RK_TERMINAL_MUX` + `?relay=legacy` selection tests.
   - `attachRegistry` dual lookup (by client name for virtual clients sharing one PID, by PID for legacy attaches, unregister ordering).
   - `foldViewers` resolving multiple virtual clients sharing one PID via distinct `ClientInfo.Name`.
   - `/ws/terminals` `switch` op tests (both `stream-mux` in-place fast path with `opened`-before-data ordering and legacy fallback path).
3. **Live-tmux integration tests (`internal/tmuxmux/integration_test.go` and `api/terminals_ws_test.go`)**:
   - Gated on `tmux.ProbeFeatures(ctx).StreamMux` (skips cleanly with `t.Skip` on `3.8a-hk5` / stock tmux until H4 bumps the pin).
   - Exercises real `tmux -L <rk-test-mux-...> stream-mux` (following `docs/memory/hexokit/test-sockets.md` `rk-test-*` socket naming and `t.Cleanup` `KillServer`): `OP_OPEN`, `OP_DATA` echo, `OP_RESIZE`, `isolate: true` without creating `_rk-iso-*` sessions or mutating active window, cross-session `OP_SWITCH`, `OP_CREDIT` anti-HOL under `yes` flood, `list-clients` viewer attribution (`Kind == "rk"`), `Evict` / `KillServer` clean exit with zero hangs, and `/ws/terminals` end-to-end with `mux: true` on `opened`.
4. **H2 Verification Gates**:
   - Build `/home/sahil/code/shllai/tmux` (from `origin/hexokit` if TM1 merged, or `/home/sahil/code/shllai/tmux.worktrees/bt-tm1` / `bt-tm1` branch) into a temp directory.
   - Run `PATH="<built-tmux-dir>:$PATH" go test -race ./internal/tmux/... ./internal/tmuxmux/... ./internal/sessions/... ./api/...` confirming **all** live `stream-mux` tests run and pass under `-race`.
   - Run `just bench-terminal --tmux-bin <built-tmux> --relay legacy --save /tmp/h2-legacy.json` followed by `just bench-terminal --tmux-bin <built-tmux> --relay mux --compare /tmp/h2-legacy.json` and embed the resulting `### Terminal Benchmark (just bench-terminal)` table in the PR body.
   - Run `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e` against the repo's pinned `3.8a-hk5` proving zero regressions on the stock/fallback path.

## Affected Memory

- `hexokit/architecture/tmux-runner`: (modify) Document `Features.StreamMux`, `ClientInfo.Name` (`#{client_name}` 12th field on `clientFormat`), and `KillServer` eviction hook registration.
- `hexokit/architecture/backend-packages`: (modify) Add `internal/tmuxmux` package row documenting the persistent per-server binary `stream-mux` pool, 9-byte framing, credit backpressure, and lifecycle/eviction.
- `hexokit/api-and-sockets`: (modify) Document `/ws/terminals` `RK_TERMINAL_MUX` (`auto|mux|legacy`), `?relay=legacy` query param, `{"op":"switch"}` control op, additive `"mux":true` on `{"op":"opened"}`, and the `stream-mux` fast path.
- `hexokit/tmux-sessions`: (modify) Document `stream-mux` virtual-client attach path (bypassing `_rk-iso-*`, `daFilter`, and PTY fork), `attachRegistry` dual `byName`/`byPID` lookup, and `AttachResolver(pid, clientName)`.
- `hexokit/daemon-lifecycle`: (modify) Document `tmuxmux.Enable()`/`CloseAll()` in `xk serve` and `tmuxmux.Evict` on `supervisor.OnSocketRemoved`.

## Impact

- **New package**: `app/backend/internal/tmuxmux/` (`protocol.go`, `conn.go`, `pool.go`, `stream.go`, unit & integration tests, microbenchmarks).
- **Modified Go packages**:
  - `app/backend/internal/tmux/` (`features.go`, `features_test.go`, `tmux.go`, `tmux_test.go`)
  - `app/backend/internal/sessions/` (`sessions.go`, `sessions_test.go`)
  - `app/backend/api/` (`terminals_ws.go`, `terminals_ws_test.go`, `router.go`, `terminals_relay_test.go`)
  - `app/backend/cmd/xk/` (`serve.go`)
- **Backward compatibility**: 100% preserved for stock tmux and `shllai/tmux <= 3.8a-hk6` (`auto` falls back seamlessly to PTY relay; legacy `"opened"` frame keeps identical JSON without `"mux":true`; `clientFormat` appends `#{client_name}` as optional field 12).
- **Downstream unblocked**: H3 (`relay-mux-in-place-switch` frontend fast path) and H4 (`pin-tmux-3-8a-hk7-stream-mux`).

## Open Questions

None — all protocol, API, fallback, and verification contracts are specified by Phase 1 plan `fab/plans/sahil/26-12-18-bench-terminal-and-stream-mux.md` and verified against TM1's `stream-mux.c`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Implement Frozen Contract A wire framing (`[u8 op][u32 BE stream_id][u32 BE payload_len]`, 1 MiB max, opcodes `0x01..0x07` / `0x80..0x84`, `INITIAL_CREDIT = 65536`) | Locked in plan § Frozen Contracts Contract A and verified directly against TM1's `stream-mux.c` | S:100 R:85 A:100 D:100 |
| 2 | Certain | Gate `stream-mux` in `auto` mode on `ProbeFeatures(ctx).StreamMux && ServerFeatures(ctx, server).StreamMux` with `RK_TERMINAL_MUX` (`auto`, `mux`, or `legacy`) and `?relay=legacy` override | Locked in plan § Decisions Already Taken and § H2 Brief | S:100 R:90 A:100 D:100 |
| 3 | Certain | Use a closed-set Go type `TerminalMuxMode` with `ParseTerminalMuxMode` for `RK_TERMINAL_MUX` | Required by `fab/project/code-quality.md` ("A new closed set is a named type with constants and a Parse function") and `just lint` `exhaustive` | S:95 R:95 A:100 D:100 |
| 4 | Confident | In explicit `RK_TERMINAL_MUX=mux` mode, fail the stream with `closeAttachFailed` if the target server does not advertise `stream-mux` instead of silently falling back to legacy | Ensures `--relay mux` A/B benchmarks and debugging cannot silently measure legacy PTY mode while `auto` preserves seamless fallback | S:70 R:80 A:80 D:75 |
| 5 | Certain | Update `sessions.AttachResolver` to `func(pid int, clientName string) (AttachMeta, bool)` and index `attachRegistry` by both `byName` (`mux-<pid>-<id>`) and `byPID`, appending `#{client_name}` as field 12 of `clientFormat` | Virtual clients on a single mux share `mux_pid` (`server_client_create_virtual` in TM1 sets `c->name` and `c->ttyname` to `mux-<pid>-<id>`), so unique viewer attribution requires client-name lookup | S:95 R:85 A:95 D:95 |
| 6 | Confident | Register a `KillServer` eviction hook in `internal/tmux` invoked before `kill-server` so `internal/tmuxmux` evicts without creating a `tmux` → `tmuxmux` import cycle | `internal/tmuxmux` depends on `internal/tmux` (`Binary`, `ScrubClientEnv`, `Features`), so a callback hook mirrors clean Go package layering | S:75 R:85 A:80 D:70 |
| 7 | Confident | Replenish `OP_CREDIT` in `>= 16 KiB` batches from `terminalsConn.drainReady()` as `outFrame`s finish writing to the WebSocket, sizing per-stream inbound event buffers to cover the 64 KiB credit window | Ties backpressure directly to browser WebSocket drain while preventing the single mux reader goroutine from ever blocking on a flooding stream | S:75 R:80 A:80 D:75 |
| 8 | Certain | Handle `{"op":"switch"}` on `stream-mux` same-server streams via in-place `OP_SWITCH` (delivering `{"op":"opened","id":...,"mux":true}` ahead of new `OP_DATA`), and fall back transparently to teardown + re-attach for legacy streams or cross-server switches | Explicitly specified in H2 Brief ("transparently close + open cleanly so the wire protocol is backward-compatible for every server version") | S:95 R:90 A:95 D:90 |
| 9 | Certain | Build TM1's `tmux` from `/home/sahil/code/shllai/tmux` (`origin/hexokit` or `bt-tm1` worktree) into a temp directory during H2 verification while leaving `configs/tmux/pinned-version.env` untouched | Locked in plan § Decisions Already Taken ("Overnight cross-repo testing") and H4 Brief | S:100 R:95 A:100 D:100 |

9 assumptions (6 certain, 3 confident, 0 tentative, 0 unresolved).
