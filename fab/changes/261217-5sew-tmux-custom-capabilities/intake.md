# Intake: Custom `sahil87/tmux` Capability Integration (`%option-changed`, `no-target`, `no-pty`)

**Change**: 261217-5sew-tmux-custom-capabilities
**Created**: 2026-12-17

## Origin

> Execute step P5 (Feature-detect #{hexokit_features} in internal/tmux + internal/tmuxctl; handle %option-changed; no-PTY/anchor-free control dial with stock fallback) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md. Read the whole plan first (Decisions, Rules, and P5 Spec bind you), then implement only P5.

This is step **P5** (Wave 5 — final `hexokit` step) of `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md`, following P1 (`261216-nks6-stdioexec-ndjson-worker-pool`), P2 (`261216-4bjr-tmux-global-queries-and-cmd-pipe`), P3 (`261216-393a-agent-hook-batch-and-daemon-chatstats`), P4 (`261216-zmj6-mcp-in-process-dispatch`), and `TM1` (`sahil87/tmux` branch `hexokit`, `3.8a-hk1`). All design decisions are locked in the plan; the exact `TM1` C wire contract and test suite (`tests/hexokit-features.sh`) were inspected directly in `/home/sahil/code/sahil87/tmux`.

## Why

1. **External `@rk_*` option writes currently wait up to 12 seconds (`safetyPollInterval`).** Stock `tmux` control mode emits no notification when a user option (`@rk_pane_agent_state`, `@rk_pane_step_start`, `@rk_win_layout`, `@rk_ses_color`, `@rk_srv_origin`, etc.) is set or unset. External writers (`xk agent hook`, `fab`, `xk tab`, user CLI commands) therefore sit unseen by the SSE hub and the daemon's async `ChatStatsWorker` until the 12 s safety poll fires unless an HTTP handler explicitly calls `WakeSSE`.
2. **Stock `tmux` control mode forces PTY allocation and `_rk-ctl` anchor sessions.** `internal/tmuxctl` today allocates a PTY via `creack/pty` (`-CC`) and unconditionally creates a synthetic `_rk-ctl` anchor session on every managed server so the server and control client survive when user sessions drop to zero. It also must attach writable (`-f ignore-size`, never `-r`) because stock tmux's `cmd_find_best_client` resolves `send-keys` target clients by recency alone.
3. **`sahil87/tmux` (`3.8a-hk1`) provides two surgical control-mode capabilities that eliminate both limitations without breaking stock compatibility:**
   - `#{hexokit_features}` format variable expanding to `"option-notify,no-target,no-pty"`.
   - Opt-in `-f option-notify` emitting `%option-changed <scope> <target-id> <name>` across `server` (`-`), `session` (`$id`), `window` (`@id`), and `pane` (`%id`) on both `set-option` and `set-option -u`.
   - `-f no-target` (skips `cmd_find_best_client`, implies `ignore-size`, allows zero-session `attach-session` without `-t`, and survives last-session close under `exit-empty off`) and `no-pty` (non-TTY plain pipe control mode with zero PTY allocation).
4. **Backward compatibility with stock `tmux` (and pre-upgrade running servers) is mandatory.** HexoKit must feature-detect capabilities cleanly so hosts running stock `tmux >= 3.8` — or servers started before a binary upgrade to `sahil87/tmux` — keep the existing PTY + `_rk-ctl` + `safetyPollInterval` path 100% intact with zero errors.

## What Changes

### 1. Capability Probe & `3.8a-hk1` Version Support (`app/backend/internal/tmux/features.go`, `version.go`)

Add `app/backend/internal/tmux/features.go`:

```go
type Features struct {
    OptionNotify bool
    NoTarget     bool
    NoPTY        bool
}

func (f Features) Any() bool
func (f Features) Intersect(other Features) Features
func ParseFeatures(raw string) Features
func ProbeFeatures(ctx context.Context) Features
func ServerFeatures(ctx context.Context, server string) Features
```

- **`ParseFeatures(raw string) Features`**: Pure parser splitting comma-separated tokens after trimming whitespace (`"option-notify"` → `OptionNotify`, `"no-target"` → `NoTarget`, `"no-pty"` → `NoPTY`). Empty output (stock tmux) or unknown tokens yield `false` without error.
- **`ProbeFeatures(ctx context.Context) Features`**:
  - Resolves the real tmux binary via `ResolveBinary(nil)` (skipping the `tmux-guard` PATH shim), resolves symlinks (`filepath.EvalSymlinks`), and `os.Stat`s it into a binary `Identity{Path, Size, Mtime}` (same pattern as `internal/gigfacts/cache.go` and `internal/stdioexec`).
  - Caches the probed `Features` in memory keyed by `Identity` under a `sync.RWMutex` so each binary installation is probed once and replacing/upgrading the binary on disk invalidates automatically.
  - Runs the probe against a throwaway isolated socket in a temp directory (`-S <tmpdir>/probe.sock -f /dev/null start-server \; display-message -p "#{hexokit_features}" \; kill-server`, bounded by a short timeout, `os.RemoveAll(tmpdir)` on `defer`, scrubbed child env via `RunOutput`), so probing NEVER touches or starts the user's `default` or any managed tmux server and works even when zero servers are running. Any probe error returns zero `Features{}`.
- **`ServerFeatures(ctx context.Context, server string) Features`**:
  - Queries a live server via `RunOutput(ctx, append(serverArgs(server), "display-message", "-p", "#{hexokit_features}"), RunOpts{})` (side-effect-free: never starts a dead server, matching `ServerVersion` in `version.go`).
  - Any error (dead server, timeout, stock tmux returning empty string) returns zero `Features{}`.
  - Distinguishing server features from binary features prevents binary-vs-server drift failures: if `sahil87/tmux` is installed on disk while an existing server was started under stock `tmux 3.8a`, `ServerFeatures` returns `Features{}` so HexoKit never passes unrecognized `-f no-target`/`-f option-notify` flags to the stock server.
- **Version parsing (`app/backend/internal/tmux/version.go`)**:
  - Update `versionTokenPattern` from `^(\d+)\.(\d+)[a-z]*$` to `^(\d+)\.(\d+)[a-z]*(?:-hk\d+)?$` so `sahil87/tmux`'s `tmux 3.8a-hk1` (`-V` and `#{version}`) parses as `Version{Major: 3, Minor: 8, Raw: "3.8a-hk1"}` (`BelowFloor() == false`), while vendor strings (`3.2a-3ubuntu1`, `next-3.7`) continue to parse as unknown.

### 2. `%option-changed` Parsing & `EventSink` Dispatch (`app/backend/internal/tmuxctl/parser.go`, `event_sink.go`, `client.go`)

- **`parser.go`**:
  - Add `OptionChangedEvent`:
    ```go
    // OptionChangedEvent is emitted by sahil87/tmux (when attached with
    // -f option-notify) whenever a user option (@*) is set or unset:
    // `%option-changed <scope> <target> <name>` where scope is one of
    // server (-), session ($N), window (@N), or pane (%N).
    type OptionChangedEvent struct {
        Scope  string
        Target string
        Name   string
    }
    ```
  - In `ParseLine`: handle `case "option-changed":` using `splitThree(rest)`. Return `MalformedEvent{Raw: line}` if fewer than 3 non-empty tokens are present, otherwise `OptionChangedEvent{Scope: scope, Target: target, Name: name}`.
- **`event_sink.go`**:
  - Add `OnOptionChanged(scope, target, name string)` to `EventSink` and `NoOpSink` (plus update test sinks such as `recordingSink` in `client_test.go`).
- **`client.go`**:
  - In `Client.dispatch(ev)`:
    ```go
    case OptionChangedEvent:
        c.sink.OnOptionChanged(v.Scope, v.Target, v.Name)
        if !strings.HasPrefix(v.Name, "@rk_") {
            return
        }
    ```
  - Invoking the sink for all `%option-changed` events while gating `c.bumpGeneration()` on `@rk_*` guarantees sub-millisecond `Wait(after)` wakeups on every HexoKit option change without letting unrelated user options (e.g., `@tpm_plugins`) thrash SSE snapshots.

### 3. Instant SSE Wake & Instant `ChatStats` Trigger (`app/backend/api/tmuxctl_bridge.go`, `app/backend/cmd/xk/serve.go`)

- **`api/tmuxctl_bridge.go`**:
  - Add `HubSinkOptions`:
    ```go
    type HubSinkOptions struct {
        OnWakeSSE       func(server string)
        OnChatStatsPane func(server, paneID string)
    }
    ```
  - Add `NewHubSinkFactoryWithOptions(opts HubSinkOptions) tmuxctl.SinkFactory` and keep `NewHubSinkFactory()` delegating to `NewHubSinkFactoryWithOptions(HubSinkOptions{})` for backward compatibility.
  - Implement `func (h *hubSink) OnOptionChanged(scope, target, name string)` (strictly non-blocking per `EventSink` contract):
    1. If `!strings.HasPrefix(name, "@rk_")`, return immediately.
    2. If `h.onWakeSSE != nil`, call `h.onWakeSSE(h.server)` (wakes the SSE hub's per-server wake channel immediately; coalesces cleanly with `Client.bumpGeneration()` in `sseHub.waitForNext`).
    3. If `scope == "pane" && target != "" && (name == tmux.AgentStateOption || name == tmux.PaneStepStartOption)` and `h.onChatStatsPane != nil`, call `h.onChatStatsPane(h.server, target)` (`ChatStatsWorker.NotifyPane` is lock-bounded, non-blocking, and deduplicates per `(server, paneID)`).
- **`cmd/xk/serve.go`**:
  - Construct `apiServer` and `chatStatsWorker` before `tmuxctl.NewSupervisor(...)` so `serve.go` passes:
    ```go
    supervisor := tmuxctl.NewSupervisor(api.NewHubSinkFactoryWithOptions(api.HubSinkOptions{
        OnWakeSSE:       apiServer.WakeSSE,
        OnChatStatsPane: chatStatsWorker.NotifyPane,
    }))
    ```

### 4. `no-target` & `no-pty` Control-Mode Dial with Stock Fallback (`app/backend/internal/tmuxctl/client.go`, `app/backend/internal/tmux/cmdpipe.go`)

- **`internal/tmuxctl/client.go`**:
  - Add package-var test seams:
    - `probeServerFeaturesFn = tmux.ServerFeatures`
    - `probeBinaryFeaturesFn = tmux.ProbeFeatures`
  - Add pure helper `controlClientFlags(feats tmux.Features) string`:
    - Always includes `"ignore-size"`.
    - Appends `"no-target"` when `feats.NoTarget`.
    - Appends `"option-notify"` when `feats.OptionNotify`.
    - Result on `sahil87/tmux`: `"ignore-size,no-target,option-notify"`; on stock tmux: `"ignore-size"`.
  - Add `pipeReadWriteCloser` implementing `io.ReadWriteCloser` over plain `stdoutR` + `stdinW`:
    - `Read(p)` reads from `stdoutR`.
    - `Write(p)` returns `(0, errBridgeWriteForbidden)` (preserving the pure-listener invariant).
    - `Close()` idempotently closes both `stdinW` (signaling clean detach to tmux) and `stdoutR`.
  - Update `productionDial(ctx, socket)`:
    1. Keep `tmux.SetExitEmptyOff(ctx, socket)` (essential for anchor-free empty-server survival!) and `stampServerOrigin(ctx, socket)` on every dial/reconnect.
    2. Probe `serverFeats := probeServerFeaturesFn(ctx, socket)` and `binFeats := probeBinaryFeaturesFn(ctx)`.
    3. Compute `flags := controlClientFlags(serverFeats)`, `anchorFree := serverFeats.NoTarget`, and `useNoPTY := serverFeats.NoPTY && binFeats.NoPTY`.
    4. **Bootstrap target**:
       - If `anchorFree`: probe server liveness via `probeAndFirstSession(ctx, socket)`. If `!alive`, return `errServerDead` (never resurrect a dead server!). Skip `createAnchor` (`_rk-ctl`): target is `first` if non-empty, or `""` (zero-session attach without `-t`).
       - Otherwise (stock tmux): call `resolveBootstrap(ctx, socket)` unchanged (creates `_rk-ctl` anchor floor and returns real session or `_rk-ctl`).
    5. **Transport**:
       - If `useNoPTY`: run `tmux [-L <socket>] -C attach-session [-t =<target>] -f <flags>` over `cmd.StdinPipe()` and `cmd.StdoutPipe()` (`cmd.Stderr = io.Discard`, `TMUX`/`TMUX_PANE` scrubbed from `cmd.Env`, zero `creack/pty` allocation — works in PTY-less containers!), returning `(cmd, newPipeReadWriteCloser(stdoutR, stdinW), nil)`.
       - Otherwise (stock tmux): run `tmux [-L <socket>] -CC attach-session -t =<bootstrap> -f <flags>` via `pty.Start(cmd)` and return `(cmd, writeGuardedPTY{rwc: ptmx}, nil)` — 100% unchanged stock fallback.
- **`internal/tmux/cmdpipe.go`**:
  - Add injectable `serverFeaturesFn func(ctx context.Context, server string) Features` on `cmdPipePool` (defaulting to `ServerFeatures`).
  - Add pure helper `cmdPipeClientFlags(feats Features) string`: returns `"ignore-size,no-target,no-output"` when `feats.NoTarget`, else `"ignore-size,no-output"`.
  - Update `probePipeBootstrap` / `ensurePipe` / `spawnCmdPipe`:
    - When `feats.NoTarget` is true, pass `-f ignore-size,no-target,no-output` AND allow a live zero-session server (exit 0 with empty `list-sessions` output, e.g., an anchor-free server under `exit-empty off`) to attach without `-t` (`-C attach-session -f ignore-size,no-target,no-output`).
    - When `feats.NoTarget` is false (stock tmux), preserve exact existing behavior (`-t =<bootstrap> -f ignore-size,no-output`, decline on 0 sessions).

### 5. Verification & Tests

- **`app/backend/internal/tmux/features_test.go`**:
  - Unit tests for `ParseFeatures` (empty, partial, full, whitespace, unknown tokens) and `Features.Intersect`.
  - Unit tests for `ProbeFeatures` binary-identity caching (hit on unchanged binary, automatic re-probe when binary mtime/size changes, graceful zero `Features` on stock/missing binary) using a temp stub script on `PATH`.
  - Unit tests for `ServerFeatures` returning zero `Features` on missing/dead socket.
- **`app/backend/internal/tmux/version_test.go`**:
  - Add test cases for `tmux 3.8a-hk1` / `3.8a-hk1` parsing cleanly as `3.8` (`BelowFloor() == false`) while `3.2a-3ubuntu1` and `next-3.7` remain unknown.
- **`app/backend/internal/tmux/cmdpipe_test.go`**:
  - Unit tests for `cmdPipeClientFlags` and zero-session `no-target` attach behavior vs stock fallback.
- **`app/backend/internal/tmuxctl/parser_test.go` & `client_test.go`**:
  - Unit tests for `%option-changed` across `server`, `session`, `window`, `pane` scopes and malformed forms.
  - Unit tests for `Client.dispatch` invoking `OnOptionChanged`, bumping `Generation()` on `@rk_*`, and NOT bumping `Generation()` on non-`@rk_*` options.
  - Unit tests for `controlClientFlags`, `pipeReadWriteCloser` write-rejection and idempotent close, and `productionDial` routing between custom (`no-target` / `no-pty`) and stock paths.
- **`app/backend/api/tmuxctl_bridge_test.go`**:
  - Unit tests for `hubSink.OnOptionChanged`: instant `OnWakeSSE` on any `@rk_*` option (all scopes), instant `OnChatStatsPane(server, paneID)` on pane `@rk_pane_agent_state` and `@rk_pane_step_start`, and zero triggers for non-`@rk_*` options or non-pane scopes for `OnChatStatsPane`.
- **`app/backend/internal/tmuxctl/integration_test.go`**:
  - Add `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency`: probes `tmux.ProbeFeatures(ctx)`; auto-skips if `!feats.OptionNotify || !feats.NoTarget || !feats.NoPTY`; when `sahil87/tmux` is on `PATH`, creates an isolated `rk-test-*` server, opens a `tmuxctl.Client`, verifies zero `_rk-ctl` anchor was created, runs `tmux set-option -p -t <pane> @rk_pane_agent_state idle:1700000000:1234`, and asserts `%option-changed` delivery + `Wait(prev)` wakeup in **<50 ms**!
- **Suite validation**: `just lint` and `just test-backend-race`.
- **PR Evidence**: Internal IPC/daemon performance refactor — no observable UI or CLI output change (`No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change`), plus latency verification from the integration test when run against `sahil87/tmux`.

## Affected Memory

- `hexokit/architecture/tmux-runner`: (modify) Document `internal/tmux/features.go` (`Features`, `ParseFeatures`, `ProbeFeatures`, `ServerFeatures`), `-hkN` version parsing in `version.go`, and `cmdpipe.go` `no-target` flag + zero-session attach support.
- `hexokit/daemon-lifecycle`: (modify) Document `tmuxctl` `%option-changed` parsing/dispatch, `hubSink` instant SSE wake + `ChatStatsWorker.NotifyPane` wiring in `serve.go`, and `no-target`/`no-pty` anchor-free plain-pipe control dial with stock PTY + `_rk-ctl` fallback.

## Impact

- `app/backend/internal/tmux/` (`features.go`, `features_test.go`, `version.go`, `version_test.go`, `cmdpipe.go`, `cmdpipe_test.go`)
- `app/backend/internal/tmuxctl/` (`parser.go`, `parser_test.go`, `event_sink.go`, `client.go`, `client_test.go`, `integration_test.go`)
- `app/backend/api/` (`tmuxctl_bridge.go`, `tmuxctl_bridge_test.go`)
- `app/backend/cmd/xk/` (`serve.go`)
- `docs/memory/hexokit/architecture/tmux-runner.md`, `docs/memory/hexokit/daemon-lifecycle.md`
- No frontend, desktop shell, HTTP route, CLI surface, or `api/terminals_ws.go` PTY relay changes.

## Open Questions

None — all design decisions are locked in `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` and verified against `sahil87/tmux` (`TM1`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Probe both resolved binary (`ProbeFeatures`, cached per `(path, size, mtime)`) and target live server (`ServerFeatures` via `tmux -L <server> display-message -p "#{hexokit_features}"`), gating `-f` flags on server features and `no-pty` on both client and server | Plan locks `(path, size, mtime)` binary caching and stock fallback; inspecting `sahil87/tmux` confirmed `#{hexokit_features}` is server-evaluated while `no-pty` spans both `client.c` and `control.c`, so intersecting prevents passing unknown `-f` flags to a pre-upgrade stock server | S:90 R:90 A:95 D:90 |
| 2 | Certain | Probe `ProbeFeatures` on an isolated temporary `-S <tmpdir>/probe.sock -f /dev/null` socket (`start-server \; display-message -p "#{hexokit_features}" \; kill-server`) with `defer os.RemoveAll` | Verified empirically that bare `tmux display-message -p` fails exit 1 when no `default` server runs and must never touch or start a user's tmux server (Constitution VI & Rules #3) | S:85 R:95 A:95 D:95 |
| 3 | Certain | Wire `hubSink.OnOptionChanged` to call `OnWakeSSE(server)` on any `@rk_*` option change and `OnChatStatsPane(server, paneID)` on pane-scoped `@rk_pane_agent_state` or `@rk_pane_step_start`, while gating `Client.bumpGeneration()` on `@rk_*` | Plan P5 spec mandates `@rk_*` → instant SSE wake and `@rk_pane_agent_state`/`@rk_pane_step_start` → instant `ChatStatsWorker.NotifyPane`; `ChatStatsWorker.NotifyPane` already exists from P3 specifically for `%option-changed` | S:95 R:95 A:95 D:95 |
| 4 | Certain | Use plain `cmd.StdinPipe()` + `cmd.StdoutPipe()` with `-C attach-session` and write-guarded `pipeReadWriteCloser` (no `creack/pty`, no `_rk-ctl` anchor) when `no-target` & `no-pty` are available, keeping existing `-CC` PTY + `_rk-ctl` path intact on stock tmux | Plan P5 spec explicitly requires `cmd.StdinPipe()`/`cmd.StdoutPipe()` without PTY or `_rk-ctl` when `NoPTY`/`NoTarget` are present, and 100% intact stock fallback; verified against `sahil87/tmux` `tests/hexokit-features.sh` | S:95 R:90 A:95 D:95 |
| 5 | Certain | Accept optional `-hk\d+` suffix in `internal/tmux/version.go` (`versionTokenPattern`) so `tmux 3.8a-hk1` parses as `3.8` (`BelowFloor() == false`) while rejecting vendor formats like `3.2a-3ubuntu1` | Plan TM1 spec states `3.8a-hk1` must parse as `>= 3.8` in version parsers; current regex rejects `-hk1` as unknown, and narrowly permitting `-hk\d+` preserves all existing `version_test.go` assertions | S:80 R:95 A:90 D:85 |
| 6 | Certain | In `internal/tmux/cmdpipe.go`, pass `-f ignore-size,no-target,no-output` and allow zero-session attach without `-t` when `ServerFeatures(ctx, server).NoTarget` is true | Plan P5 spec includes `internal/tmux/cmdpipe.go` under `no-target` & `no-pty` control-mode dial; `cmdpipe.go` already uses plain pipes with `-C` and benefits directly from `no-target` and anchor-free zero-session servers | S:80 R:90 A:90 D:85 |

6 assumptions (6 certain, 0 confident, 0 tentative, 0 unresolved).
