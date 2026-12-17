# Plan: Custom `sahil87/tmux` Capability Integration (`%option-changed`, `no-target`, `no-pty`)

**Change**: 261217-5sew-tmux-custom-capabilities
**Intake**: `intake.md`

## Requirements

### Tmux Capability Detection (`internal/tmux`)

#### R1: Binary and Server Feature Probe & `-hkN` Version Parsing
`internal/tmux/features.go` MUST provide `Features{OptionNotify, NoTarget, NoPTY bool}`, pure `ParseFeatures(raw string) Features`, binary-identity-cached `ProbeFeatures(ctx context.Context) Features`, and side-effect-free `ServerFeatures(ctx context.Context, server string) Features`. `internal/tmux/version.go` MUST parse `sahil87/tmux` `-hk<N>` release suffixes (e.g. `3.8a-hk1`) as their base major.minor version while keeping vendor suffixes (`3.2a-3ubuntu1`, `next-3.7`) unknown.

- **GIVEN** a stock `tmux 3.8a` binary whose `#{hexokit_features}` expands to an empty string
- **WHEN** `ProbeFeatures(ctx)` or `ServerFeatures(ctx, server)` is called
- **THEN** all fields of `Features` are `false` with no error and no side effect on any live or default tmux server

- **GIVEN** a `sahil87/tmux` (`3.8a-hk1`) binary on `PATH` whose `#{hexokit_features}` expands to `"option-notify,no-target,no-pty"`
- **WHEN** `ProbeFeatures(ctx)` is called repeatedly for the unchanged binary
- **THEN** `Features{OptionNotify: true, NoTarget: true, NoPTY: true}` is returned from the in-memory `(path, size, mtime)` cache after the first isolated temp-socket probe
- **AND** replacing or touching the binary on disk invalidates the cache and triggers a fresh probe

- **GIVEN** `sahil87/tmux` (`3.8a-hk1`) is installed on disk while a running server was started earlier under stock `tmux 3.8a`
- **WHEN** `ServerFeatures(ctx, server)` probes that live server via `display-message -p "#{hexokit_features}"`
- **THEN** `ServerFeatures` returns zero `Features{}` so HexoKit does not pass unrecognized `-f` flags to the stock server

- **GIVEN** `tmux -V` outputs `"tmux 3.8a-hk1"` or `#{version}` outputs `"3.8a-hk1"`
- **WHEN** `ParseVersion` or `parseVersionToken` parses the string
- **THEN** it returns `Version{Major: 3, Minor: 8, Raw: "3.8a-hk1"}, true` with `BelowFloor() == false`

### Control-Mode Option Notifications (`internal/tmuxctl`)

#### R2: `%option-changed` Parsing, `EventSink` Dispatch, and `@rk_*`-Gated Generation Bumps
`internal/tmuxctl/parser.go` MUST parse `%option-changed <scope> <target> <name>` into `OptionChangedEvent{Scope, Target, Name string}` (returning `MalformedEvent` when fewer than 3 non-empty fields are present). `EventSink` MUST declare `OnOptionChanged(scope, target, name string)` with a `NoOpSink` implementation. `Client.dispatch` MUST invoke `sink.OnOptionChanged` for every `OptionChangedEvent` and MUST bump `Client.Generation()` (waking `Wait(after)`) if and only if `strings.HasPrefix(name, "@rk_")`.

- **GIVEN** a control-mode line `"%option-changed pane %3 @rk_pane_agent_state"` (or `window @2 @rk_win_layout`, `session $1 @rk_ses_color`, `server - @rk_srv_origin`)
- **WHEN** `ParseLine` parses it and `Client.dispatch` handles the resulting event
- **THEN** `ParseLine` returns `OptionChangedEvent{Scope: "pane", Target: "%3", Name: "@rk_pane_agent_state"}`
- **AND** `sink.OnOptionChanged` is invoked with those exact arguments
- **AND** `Client.Generation()` increments immediately, closing any `Wait(after)` channel

- **GIVEN** a control-mode line `"%option-changed server - @tpm_plugins"` (non-`@rk_` user option)
- **WHEN** `Client.dispatch` handles it
- **THEN** `sink.OnOptionChanged` is invoked
- **AND** `Client.Generation()` does NOT increment

- **GIVEN** a malformed line `"%option-changed pane %3"` (missing option name)
- **WHEN** `ParseLine` parses it
- **THEN** it returns `MalformedEvent` without panicking or bumping generation

### Instant Daemon Dispatch (`api` & `cmd/xk`)

#### R3: Instant SSE Wake and Instant `ChatStats` Trigger on `@rk_*` Option Changes
`api/tmuxctl_bridge.go` MUST extend `hubSink` via `HubSinkOptions{OnWakeSSE func(server string), OnChatStatsPane func(server, paneID string)}` and `NewHubSinkFactoryWithOptions(opts HubSinkOptions)` (retaining `NewHubSinkFactory()` for backward compatibility). `hubSink.OnOptionChanged` MUST be non-blocking: on any `@rk_*` option change it invokes `OnWakeSSE(server)` when wired; on pane-scoped `@rk_pane_agent_state` or `@rk_pane_step_start` changes with non-empty target it also invokes `OnChatStatsPane(server, target)` when wired. `cmd/xk/serve.go` MUST wire both callbacks (`apiServer.WakeSSE` and `chatStatsWorker.NotifyPane`) into the `tmuxctl.Supervisor`.

- **GIVEN** a `hubSink` wired with `OnWakeSSE` and `OnChatStatsPane`
- **WHEN** `OnOptionChanged("pane", "%5", "@rk_pane_agent_state")` or `OnOptionChanged("pane", "%5", "@rk_pane_step_start")` is called
- **THEN** `OnWakeSSE(server)` is invoked once AND `OnChatStatsPane(server, "%5")` is invoked once without blocking

- **GIVEN** a `hubSink` wired with `OnWakeSSE` and `OnChatStatsPane`
- **WHEN** `OnOptionChanged("window", "@2", "@rk_win_layout")` is called
- **THEN** `OnWakeSSE(server)` is invoked once AND `OnChatStatsPane` is NOT invoked

- **GIVEN** a `hubSink` wired with `OnWakeSSE` and `OnChatStatsPane`
- **WHEN** `OnOptionChanged("pane", "%5", "@user_other")` is called
- **THEN** neither `OnWakeSSE` nor `OnChatStatsPane` is invoked

### No-Target & No-PTY Control Dial (`internal/tmuxctl` & `internal/tmux`)

#### R4: `tmuxctl` `no-target` & `no-pty` Anchor-Free Plain-Pipe Dial with Stock Fallback
`internal/tmuxctl/client.go` MUST probe server and binary features during `productionDial` (behind injectable test seams) after `SetExitEmptyOff` and `stampServerOrigin`. It MUST pass `-f ignore-size[,no-target][,option-notify]` matching the server's advertised capabilities. When `serverFeats.NoTarget` is true, it MUST probe server liveness via `probeAndFirstSession` (still returning `errServerDead` on dead servers, never resurrecting them) and skip `_rk-ctl` anchor creation (omitting `-t` when zero sessions exist). When both `serverFeats.NoPTY` and `binFeats.NoPTY` are true, it MUST dial `-C attach-session` over plain `cmd.StdinPipe()` / `cmd.StdoutPipe()` (zero `creack/pty` allocation, scrubbed `TMUX`/`TMUX_PANE` env) wrapped in a write-guarded `pipeReadWriteCloser` (`Write` returns `errBridgeWriteForbidden`, `Close` idempotently closes both pipes). On stock tmux (features absent), it MUST preserve the existing `resolveBootstrap` (`_rk-ctl`) + `-CC` + `pty.Start` + `writeGuardedPTY` path unchanged.

- **GIVEN** a live server and binary advertising `option-notify,no-target,no-pty`
- **WHEN** `productionDial` connects to the server (with 0 sessions or N sessions)
- **THEN** it dials `tmux [-L <socket>] -C attach-session [-t =<first>] -f ignore-size,no-target,option-notify` over plain stdin/stdout pipes without allocating a PTY and without creating `_rk-ctl`
- **AND** calling `Write` on the returned handle returns `errBridgeWriteForbidden`

- **GIVEN** a dead socket even when `no-target` is configured
- **WHEN** `productionDial` runs
- **THEN** `probeAndFirstSession` returns `alive=false` and `productionDial` returns `errServerDead` without starting a server

- **GIVEN** a stock `tmux 3.8a` server (all custom features `false`)
- **WHEN** `productionDial` connects
- **THEN** it runs the existing `resolveBootstrap` (`_rk-ctl` anchor) + `-CC attach-session -t =<bootstrap> -f ignore-size` + `creack/pty` path unchanged

#### R5: `cmdpipe` `no-target` Flag and Zero-Session Attach Support
`internal/tmux/cmdpipe.go` MUST check `ServerFeatures` (via an injectable pool seam) when opening a persistent `-C` command pipe: when `feats.NoTarget` is true, it MUST pass `-f ignore-size,no-target,no-output` and allow attaching without `-t` when the live server has 0 sessions; when `feats.NoTarget` is false, it MUST preserve the existing `-t =<bootstrap> -f ignore-size,no-output` behavior and decline on 0 sessions.

- **GIVEN** a live `sahil87/tmux` server with `NoTarget == true` and 0 sessions (`exit-empty off`)
- **WHEN** `cmdPipePool` spawns a command pipe
- **THEN** it attaches with `-C attach-session -f ignore-size,no-target,no-output` (no `-t`) and executes commands over the pipe

- **GIVEN** a stock `tmux` server with `NoTarget == false`
- **WHEN** `cmdPipePool` spawns a command pipe
- **THEN** it uses `-t =<bootstrap> -f ignore-size,no-output` and returns `errPipeUnavailable` when 0 sessions exist

### Integration Verification

#### R6: Live `%option-changed` End-to-End Integration Test (Auto-Skipped on Stock Tmux)
`internal/tmuxctl/integration_test.go` MUST include an integration test that probes `tmux.ProbeFeatures(ctx)` and skips cleanly when the resolved `tmux` lacks `option-notify,no-target,no-pty`. When `sahil87/tmux` is on `PATH`, the test MUST spin up an isolated `rk-test-*` server, open a `tmuxctl.Client`, verify `_rk-ctl` was not created, run `tmux set-option -p -t <pane> @rk_pane_agent_state ...`, and assert `%option-changed` delivery and `Wait(prev)` wakeup complete within 50 ms.

- **GIVEN** stock `tmux 3.8a` on `PATH`
- **WHEN** `just test-backend-race` runs
- **THEN** the custom-capability integration test skips cleanly with zero failures and the entire existing suite passes

- **GIVEN** `sahil87/tmux` (`3.8a-hk1`) on `PATH`
- **WHEN** `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` runs
- **THEN** no `_rk-ctl` session is created and `%option-changed` wakes the client in <50 ms

### Non-Goals

- Modifying `api/terminals_ws.go` interactive PTY terminal attach — explicitly excluded by plan Decisions.
- Changing `shll` managed `tmux` installation or `shll doctor` — tracked separately in `SH1`.
- Changing UI routes, HTTP endpoints, CLI flags, or help output.

### Design Decisions

#### Separate binary probe (`ProbeFeatures`) and live-server probe (`ServerFeatures`)
**Decision**: Expose both `ProbeFeatures(ctx)` (cached by resolved binary `(path, size, mtime)` using an isolated temp socket) and `ServerFeatures(ctx, server)` (side-effect-free `display-message -p "#{hexokit_features}"` against the target socket). Gate `-f` flags on `ServerFeatures` and `no-pty` on `serverFeats.NoPTY && binFeats.NoPTY`.
**Why**: `#{hexokit_features}` is evaluated by the running tmux server process, while `no-pty` requires both client (`client.c`) and server (`control.c`/`cmd-attach-session.c`) support. A host that upgrades the on-disk `tmux` binary while older stock servers remain running would fail attach with `invalid flag` if binary capabilities alone controlled `-f` flags. Probing `ProbeFeatures` on an isolated `-S <tmpdir>/probe.sock` avoids failing when no `default` server exists and guarantees zero interference with live user servers.
**Rejected**: Probing bare `tmux display-message -p "#{hexokit_features}"` (fails exit 1 when no `default` server is running and depends on an arbitrary existing server); trusting binary probe alone for `-f` flags (breaks pre-upgrade running stock servers).
*Introduced by*: 261217-5sew-tmux-custom-capabilities

#### Gate `Client.Generation()` bumps on `@rk_*` while forwarding all `%option-changed` to `EventSink`
**Decision**: `Client.dispatch` always calls `c.sink.OnOptionChanged(scope, target, name)` for every `OptionChangedEvent`, but only calls `c.bumpGeneration()` when `strings.HasPrefix(name, "@rk_")`.
**Why**: `sahil87/tmux` emits `%option-changed` for every `@*` user option (including third-party tmux plugins such as `@tpm_*`). Filtering generation bumps and SSE/ChatStats callbacks to `@rk_*` delivers sub-millisecond HexoKit updates without letting unrelated user options thrash SSE snapshots, while keeping `EventSink` faithful to the wire protocol.
**Rejected**: Bumping generation on every `@*` option (unrelated plugin option chatter would force full `FetchSessions` polls); filtering in `ParseLine` (hides valid protocol events from the parser and future sinks).
*Introduced by*: 261217-5sew-tmux-custom-capabilities

## Tasks

### Phase 1: Capability Probe & Protocol Parsing

- [x] T001 Implement `app/backend/internal/tmux/features.go` (`Features`, `ParseFeatures`, binary-cached `ProbeFeatures`, side-effect-free `ServerFeatures`) and update `versionTokenPattern` in `app/backend/internal/tmux/version.go` to accept optional `-hk\d+` suffixes, with unit tests in `app/backend/internal/tmux/features_test.go` and `app/backend/internal/tmux/version_test.go` <!-- R1 -->
- [x] T002 [P] Implement `OptionChangedEvent` parsing in `app/backend/internal/tmuxctl/parser.go`, `OnOptionChanged(scope, target, name string)` on `EventSink`/`NoOpSink` in `app/backend/internal/tmuxctl/event_sink.go`, and `@rk_*`-gated dispatch in `app/backend/internal/tmuxctl/client.go`, with unit tests in `app/backend/internal/tmuxctl/parser_test.go` and `app/backend/internal/tmuxctl/client_test.go` <!-- R2 -->

### Phase 2: Bridge Wiring & Control-Mode Dial

- [x] T003 Wire `HubSinkOptions` / `NewHubSinkFactoryWithOptions` and non-blocking `hubSink.OnOptionChanged` (instant `WakeSSE` on `@rk_*` + instant `ChatStatsWorker.NotifyPane` on pane `@rk_pane_agent_state`/`@rk_pane_step_start`) in `app/backend/api/tmuxctl_bridge.go` and `app/backend/cmd/xk/serve.go`, with unit tests in `app/backend/api/tmuxctl_bridge_test.go` <!-- R3 -->
- [x] T004 Implement `no-target` & `no-pty` anchor-free plain-pipe control dial (`controlClientFlags`, `pipeReadWriteCloser`, feature-gated `productionDial` with stock PTY + `_rk-ctl` fallback) in `app/backend/internal/tmuxctl/client.go` and `no-target` / zero-session attach support (`cmdPipeClientFlags`, feature-gated `probePipeBootstrap`/`spawnCmdPipe`) in `app/backend/internal/tmux/cmdpipe.go`, with unit tests in `app/backend/internal/tmuxctl/client_test.go` and `app/backend/internal/tmux/cmdpipe_test.go` <!-- R4 --> <!-- R5 -->

### Phase 3: Integration Verification

- [x] T005 Add `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` (auto-skipped on stock tmux; verifies anchor-free attach and `<50 ms` `%option-changed` delivery when `sahil87/tmux` is on `PATH`) in `app/backend/internal/tmuxctl/integration_test.go`, then run `just lint` and `just test-backend-race` <!-- R6 -->

## Execution Order

- T001 and T002 can proceed independently in Phase 1.
- T003 depends on T002 (`EventSink.OnOptionChanged`).
- T004 depends on T001 (`tmux.Features`, `ProbeFeatures`, `ServerFeatures`).
- T005 depends on T001–T004.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/tmux/features.go` exposes `Features{OptionNotify, NoTarget, NoPTY bool}`, `ParseFeatures`, binary-identity-cached `ProbeFeatures(ctx)` (isolated temp socket), and side-effect-free `ServerFeatures(ctx, server)`; `version.go` parses `3.8a-hk1` as `3.8` (`BelowFloor() == false`) while rejecting vendor formats.
- [x] A-002 R2: `internal/tmuxctl` parses `%option-changed <scope> <target> <name>` into `OptionChangedEvent`, dispatches `EventSink.OnOptionChanged`, and bumps `Client.Generation()` only when `name` starts with `@rk_`.
- [x] A-003 R3: `api/tmuxctl_bridge.go` and `cmd/xk/serve.go` route `@rk_*` option changes to `apiServer.WakeSSE(server)` and pane-scoped `@rk_pane_agent_state` / `@rk_pane_step_start` changes to `chatStatsWorker.NotifyPane(server, paneID)` without blocking the read loop.
- [x] A-004 R4: `internal/tmuxctl/client.go` dials with `-f ignore-size,no-target,option-notify`, plain `StdinPipe`/`StdoutPipe` (no `creack/pty`, write-guarded), and no `_rk-ctl` anchor when features are present, and keeps the existing PTY + `_rk-ctl` path intact on stock tmux.
- [x] A-005 R5: `internal/tmux/cmdpipe.go` passes `-f ignore-size,no-target,no-output` and supports zero-session attach without `-t` when `ServerFeatures.NoTarget` is true, preserving exact stock behavior when false.
- [x] A-006 R6: `internal/tmuxctl/integration_test.go` exercises live `%option-changed` delivery (<50 ms) and anchor-free attach when `sahil87/tmux` is on `PATH` and auto-skips cleanly on stock tmux.

### Scenario Coverage

- [x] A-007 R1: Unit tests verify `ParseFeatures` edge cases, `ProbeFeatures` cache hit and mtime/size invalidation, `ServerFeatures` stock/dead fallback, and `3.8a-hk1` version parsing.
- [x] A-008 R2: Unit tests verify `%option-changed` parsing for all 4 scopes (`server`, `session`, `window`, `pane`), malformed inputs, and `@rk_*` vs non-`@rk_*` generation bumping.
- [x] A-009 R3: Unit tests verify `hubSink.OnOptionChanged` calls `OnWakeSSE` for `@rk_*`, calls `OnChatStatsPane` only for pane-scoped `@rk_pane_agent_state`/`@rk_pane_step_start`, and ignores non-`@rk_*` options.
- [x] A-010 R4: Unit tests verify `controlClientFlags`, `pipeReadWriteCloser` write rejection and idempotent close, dead-server non-resurrection under `no-target`, and stock fallback; `cmdpipe_test.go` verifies `cmdPipeClientFlags` and zero-session `no-target` attach.

### Edge Cases & Error Handling

- [x] A-011 R1: `ProbeFeatures` and `ServerFeatures` never start or interfere with live/default user tmux servers, always clean up temp probe dirs, and degrade silently to zero `Features{}` on error or timeout.
- [x] A-012 R4: Context cancellation / `Client.Close()` on a plain-pipe `no-pty` client cleanly closes both pipes, terminates and reaps the child `tmux` process, and leaves no goroutine or fd leaks under `-race`.

### Code Quality

- [x] A-013 Pattern consistency: New code follows surrounding `internal/tmux`, `internal/tmuxctl`, and `api` idioms (explicit `exec.CommandContext` argv slices with bounded timeouts, scrubbed `TMUX`/`TMUX_PANE` env, package-var test seams, concise invariant-only comments).
- [x] A-014 No unnecessary duplication: Reuses `ResolveBinary`, `RunOutput`, `serverArgs`, `AgentStateOption`/`PaneStepStartOption`, and `ChatStatsWorker.NotifyPane`.
- [x] A-015 Lint and race suite pass: `just lint` and `just test-backend-race` exit 0 with zero errors or races.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change preserves the stock tmux PTY, `_rk-ctl` anchor, and safety-poll paths as required fallbacks without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Construct `apiServer` and `chatStatsWorker` before `tmuxctl.NewSupervisor` in `cmd/xk/serve.go` so `apiServer.WakeSSE` and `chatStatsWorker.NotifyPane` pass directly into `NewHubSinkFactoryWithOptions` | `serve.go` previously constructed `supervisor` before `apiServer`/`chatStatsWorker` without needing `supervisor` in either constructor; reordering eliminates mutable setter races before `supervisor.Start` | S:95 R:95 A:95 D:95 |
| 2 | Certain | Scrub `TMUX` and `TMUX_PANE` from `cmd.Env` on the `no-pty` `tmuxctl` dial path via `tmux.ScrubClientEnv` (or `newRunCmd`-equivalent helper) | Matches `internal/tmux/run.go` and `cmdpipe.go` child-env hygiene so a daemon running inside tmux never leaks client context to control-mode attaches | S:90 R:95 A:95 D:95 |
| 3 | Certain | Use `cmd.StdinPipe()` and `cmd.StdoutPipe()` for the `no-pty` `tmuxctl` dial wrapped in `pipeReadWriteCloser`, and return `errBridgeWriteForbidden` on `Write` | Matches P5 spec verbatim, avoids PTY allocation in containers, preserves pure-listener invariant, and closes `stdinW` on `Close()` for clean tmux detach | S:95 R:90 A:95 D:95 |

3 assumptions (3 certain, 0 confident, 0 tentative).
