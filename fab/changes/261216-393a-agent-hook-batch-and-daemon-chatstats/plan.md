# Plan: Batch `xk agent hook` Tmux I/O & Move `ChatStats` Derivation to Daemon

**Change**: 261216-393a-agent-hook-batch-and-daemon-chatstats
**Intake**: `intake.md`

## Requirements

### Agent Hook (`cmd/xk/agent_hook.go`)

#### R1: Batched single tmux read per hook fire
`xk agent hook` SHALL perform at most **1** tmux read subprocess per hook fire by fetching all four pane options (`@rk_pane_agent_state`, `@rk_pane_agent_session`, `@rk_pane_context_usage`, `@rk_pane_step_start`) in a single `tmux [-S <socket>] display-message -p -t <pane> "#{@rk_pane_agent_state}\t#{@rk_pane_agent_session}\t#{@rk_pane_context_usage}\t#{@rk_pane_step_start}"` invocation (literal `\t` in Go argv, no shell — Constitution Principle I). Reads SHALL be lazy: paths that need neither `nestedPaneAgent` (`pid > 0`) nor session-rotation context-usage checks (`stamp`/`session_start` with valid session) SHALL execute 0 read subprocesses.

- **GIVEN** a pane with existing `@rk_pane_agent_state`, `@rk_pane_agent_session`, `@rk_pane_context_usage`, and `@rk_pane_step_start` options
- **WHEN** `runAgentHook` fires for any moment that requires reading pane options
- **THEN** at most 1 tmux read invocation executes (`display-message -p -t <pane>`)
- **AND** all required pane option values are populated from that single tab-delimited response.

#### R2: Batched single tmux write per hook fire with preserved mutation order
`xk agent hook` SHALL collect every pane-option mutation for a hook fire into an ordered batch and flush all mutations in at most **1** `tmux [-S <socket>]` invocation through `agentHookTmuxRun`, chaining `set-option` and `set-option -u` commands using discrete `";"` argv elements (no shell — Constitution Principle I). The batch MUST preserve mutation order:
1. `@rk_pane_agent_turn` set or unset (before `@rk_pane_agent_state` so cancellation evidence never races `idle`),
2. `@rk_pane_agent_state` and legacy `@rk_agent_state` dual-write (when `writeState || bootStamp`),
3. `@rk_pane_agent_session` and legacy `@rk_pane_chat` dual-write (when `validSession`),
4. `@rk_pane_agent_result` set (on `Stop` idle with non-empty `last_assistant_message`),
5. `@rk_pane_step_start` set (on `active`/`turn_start`/`tool_end` with `writeState && pid > 0`) OR `@rk_pane_context_usage` + `@rk_pane_step_start` unsets (on `stamp`/`session_start` with `source == "clear"`, mid-turn source, or session ref rotation).

The never-fail exit-0 contract MUST be preserved on every error path, and an empty batch MUST issue 0 write subprocesses.

- **GIVEN** a hook fire that updates multiple pane options (e.g., `turn_start` writing `@rk_pane_agent_turn`, `@rk_pane_agent_state`, `@rk_agent_state`, `@rk_pane_agent_session`, `@rk_pane_chat`, and `@rk_pane_step_start`, or `idle` with `Stop` writing turn/state/session/result)
- **WHEN** `runAgentHook` executes
- **THEN** at most 1 `agentHookTmuxRun` invocation executes with discrete `";"`-chained `set-option` commands in the required order
- **AND** total tmux subprocesses across the entire hook fire (reads + writes) are ≤ 2.

#### R3: Zero `gig` invocations on hook fires
`xk agent hook` MUST NOT invoke `gigfacts.ChatStats` or spawn `gig` on any hook moment (`active`, `turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `stamp`, `session_start`, `session_end`), honoring Constitution Principle III. `@rk_pane_step_start` MUST remain intact after `idle`/`waiting`/`tool_start`/`session_end` fires so the daemon async worker can compute step-level TPS and clear it.

- **GIVEN** any valid hook moment (`active`, `turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `stamp`, `session_start`, `session_end`)
- **WHEN** `runAgentHook` executes
- **THEN** 0 `gig` subprocesses or `gigfacts.ChatStats` calls occur
- **AND** `@rk_pane_step_start` is stamped on `active`/`turn_start`/`tool_end`, cleared on `clear`/compaction/session-rotation, and left set on `idle`/`waiting`/`tool_start`/`session_end`.

### Tmux Pane Read/Write Primitives (`internal/tmux/tmux.go`)

#### R4: `UnsetPaneOption` and `paneFormat` exposure of `@rk_pane_step_start` / raw `@rk_pane_context_usage`
`internal/tmux` SHALL provide `UnsetPaneOption(ctx, paneID, server, option string) error` routed through `tmuxExecRawServer` (automatically riding P2's persistent `tmux -C` command pipe when enabled in the daemon). `paneFormat` SHALL append `"#{" + PaneStepStartOption + "}"` as field 17 (backward-compatible via `if len(parts) > 17` in `parsePanes`), and `PaneInfo` SHALL carry unserialized (`json:"-"`) `StepStartRaw` and `ContextUsageRaw` fields populated when `!stale` and zeroed when `stale`.

- **GIVEN** `list-panes` output with 18 fields including `@rk_pane_context_usage` (field 12) and `@rk_pane_step_start` (field 17)
- **WHEN** `parsePanes` parses the output
- **THEN** `PaneInfo.StepStartRaw` and `PaneInfo.ContextUsageRaw` hold the raw trimmed option strings when `!stale` and are empty when `stale`, without changing the JSON serialization of `PaneInfo`
- **AND** legacy 12–17 field lines continue to parse cleanly.

- **GIVEN** a pane ID, server name, and option name
- **WHEN** `tmux.UnsetPaneOption(ctx, paneID, server, option)` is called
- **THEN** `set-option -p -u -t <paneID> <option>` is executed via `tmuxExecRawServer`.

### Daemon Async `ChatStats` Worker (`internal/daemon/chatstats.go`)

#### R5: Async `ChatStatsWorker` trigger, deduplication, coalescing, and bounded concurrency
`internal/daemon` SHALL provide `ChatStatsWorker` with `ObserveWindows(server string, windows []tmux.WindowInfo)`, `NotifyPane(server, paneID string)`, `Retain(livePanes map[string]bool, polledServers map[string]bool)`, and `Close()`.
- Concurrency across all servers/panes SHALL be bounded by a configurable semaphore (`MaxConcurrency`, default `4`).
- At most **1** `ChatStats` query SHALL be in flight per `(server, paneID)` at a time; newer observations arriving while in flight MUST be coalesced as pending and executed once the active call finishes.
- Steady-state SSE observations with unchanged `(sessionRef, agentPID, agentState, agentStateEpoch, stepStartMS)` (and initial daemon-start observations where `ContextUsage != nil` already matches `(agentPID, sessionRef)` and `stepStartMS == 0`) MUST NOT re-query `gig`.
- Queries SHALL trigger when a pane with valid live `AgentPID > 0` and valid chat ref (`gigfacts.ValidChatRef`) transitions to or has an unqueried `idle`/`waiting` observation, advances `AgentStateEpoch` while `active` with `stepStartMS > 0` (capturing `tool_start`), transitions from a tracked state to `AgentStateUnknown` while still carrying a valid `(agentPID, ref)`, or is notified directly via `NotifyPane(server, paneID)`.
- `Retain` SHALL prune closed panes/servers from tracking state, and `Close()` SHALL cancel the worker context and wait for all in-flight goroutines to exit.

- **GIVEN** a pane transitioning from `active` (with `@rk_pane_step_start`) to `idle`, followed by 5 identical steady-state SSE ticks
- **WHEN** `ObserveWindows` is called on each tick
- **THEN** `gigfacts.ChatStats` is called once for the transition and 0 times on the 5 unchanged ticks.

- **GIVEN** concurrent `ObserveWindows` bursts across 10 panes with `MaxConcurrency: 4`
- **WHEN** workers execute under `go test -race`
- **THEN** concurrent `ChatStatsFn` calls never exceed 4, per-pane calls never overlap, and `Close()` terminates cleanly with zero races or leaked goroutines.

#### R6: Exact `@rk_pane_context_usage` formatting, TPS calculation/preservation, and error handling
When `ChatStatsFn(ctx, ref)` succeeds with a valid `ObservedAt` (`time.RFC3339Nano` fallback `time.RFC3339`, `observedUnix > 0`), `ChatStatsWorker` SHALL:
1. Compute `tps`: native `*stats.TPS` if `> 0`; else step-level TPS from `stats.OutputTokens` and `@rk_pane_step_start` when `stepPID == pid` and `elapsedMS` is in `[200, 600_000]` ms (preferring `observedTime.UnixMilli() - stepStartMS` when in range and `observedTime.UnixMilli() <= now.UnixMilli()`, else `now.UnixMilli() - stepStartMS`), rounded to 1 decimal place; else `preservedSameObservationTPS(existingContextUsageRaw, observedUnix, pid, ref)` across 7-, 8-, and 9-segment values.
2. Stamp `@rk_pane_context_usage` via `SetPaneOption` using `tmux.FormatPaneContextUsage(stats.UsedTokens, capTokens, outTokens, tps, observedUnix, pid, ref, model, effort)`.
3. Unset `@rk_pane_step_start` via `UnsetPaneOption` when `@rk_pane_step_start` was present for the observed step.
4. Invoke `OnStamped(server)` when configured.

On `errors.Is(err, gigfacts.ErrChatStatsUnavailable)`, `ChatStatsWorker` SHALL unset `@rk_pane_context_usage` via `UnsetPaneOption` and invoke `OnStamped(server)`. On `ErrInvalidChat` (older `gig`) or any other error, existing `@rk_pane_context_usage` MUST remain untouched.

- **GIVEN** `ChatStats` returns `UsedTokens: 86000, CapacityTokens: 200000, OutputTokens: 400, TPS: nil, ObservedAt: "2026-12-12T05:07:44Z", Model: "claude-opus-4-6", Effort: "high"` with `@rk_pane_step_start` 4000 ms earlier for the same PID
- **WHEN** `ChatStatsWorker` processes the pane
- **THEN** `@rk_pane_context_usage` is stamped as `86000|200000|100|<obs>|<pid>|<ref>|claude-opus-4-6|400|high`, `@rk_pane_step_start` is unset, and `OnStamped(server)` fires.

- **GIVEN** `ChatStats` returns `gigfacts.ErrChatStatsUnavailable`
- **WHEN** `ChatStatsWorker` processes the pane
- **THEN** `@rk_pane_context_usage` is unset via `UnsetPaneOption` and `OnStamped(server)` fires.

- **GIVEN** `ChatStats` returns `gigfacts.ErrInvalidChat`
- **WHEN** `ChatStatsWorker` processes the pane
- **THEN** `@rk_pane_context_usage` is left untouched.

### Daemon & SSE Integration (`api/router.go`, `api/sse.go`, `cmd/xk/serve.go`)

#### R7: Wire `ChatStatsWorker` into SSE observation and daemon lifecycle
`api.Server` SHALL expose `WakeSSE(server string)` and `SetChatStatsObserver(obs ChatStatsObserver)`. `sseHub.pollServerUnit` SHALL call `obs.ObserveWindows(server, windows)` non-blockingly per polled server and the post-fold sweep (plus dead-server retire) SHALL call `obs.Retain(livePanes, polledServers)`. `cmd/xk/serve.go` SHALL construct `daemon.NewChatStatsWorker(ctx, daemon.ChatStatsConfig{OnStamped: apiServer.WakeSSE})`, wire it onto `apiServer`, and call `chatStatsWorker.Close()` on graceful shutdown **before** `tmux.CloseCommandPipes()` and `stdioexec.CloseDefaultPool()`.

- **GIVEN** a running `xk serve` daemon with `ChatStatsWorker` wired
- **WHEN** `sseHub.pollServerUnit` observes a server's windows
- **THEN** `ObserveWindows` runs without blocking the SSE broadcast, `OnStamped(server)` wakes the server's SSE hub immediately after stamping, and daemon shutdown closes `ChatStatsWorker` before closing tmux command pipes and stdioexec workers.

### Deprecated Requirements

#### Hook-time `gigfacts.ChatStats` invocation in `cmd/xk/agent_hook.go`
**Reason**: Violates Constitution Principle III (no `gig` runs on hot paths) and causes cold subprocess overhead on every agent hook fire.
**Migration**: Replaced by `daemon.ChatStatsWorker` (`app/backend/internal/daemon/chatstats.go`), which rides P1's warm `gig serve --stdio` pipe and P2's persistent `tmux -C` command pipe asynchronously.

### Non-Goals

- Refactoring `cmd/xk/` Cobra globals or in-process MCP dispatch (deferred to Step P4).
- Detecting `#{hexokit_features}` or handling `%option-changed` in `internal/tmuxctl` (deferred to Step P5; `NotifyPane` prepares the seam cleanly without touching `tmuxctl`).
- Modifying `@rk_pane_context_usage` wire format or frontend JSON schema.

### Design Decisions

#### Daemon async `ChatStatsWorker` riding P1/P2 warm pipes instead of hook-time `gig chat stats`
**Decision**: Move `gigfacts.ChatStats` out of `cmd/xk/agent_hook.go` into `internal/daemon/chatstats.go`, triggered asynchronously from `sseHub.pollServerUnit` (and ready for `P5`'s `%option-changed` via `NotifyPane`), keeping `@rk_pane_step_start` stamped by the hook inside its single batched write.
**Why**: Eliminates `gig` from the hook hot path (Constitution Principle III), lets `ChatStats` reuse P1's warm `gig --stdio` pool and P2's persistent `tmux -C` command pipe (~0.2–0.5 ms vs cold forks), preserves exact step-start timestamps (Constitution Principle X), and wakes SSE immediately via `OnStamped`.
**Rejected**: Keeping `gig chat stats` in `xk agent hook` (cold-forks `gig` on every turn/tool boundary and violates Constitution III); running `gig` synchronously inside `sessions.FetchSessions` (blocks SSE derive ticks).
*Introduced by*: 261216-393a-agent-hook-batch-and-daemon-chatstats

## Tasks

### Phase 1: Tmux Primitives

- [x] T001 Add `UnsetPaneOption`, append `#{@rk_pane_step_start}` to `paneFormat`, add unserialized `StepStartRaw` and `ContextUsageRaw` fields on `PaneInfo` in `app/backend/internal/tmux/tmux.go`, and add unit tests in `app/backend/internal/tmux/tmux_test.go` <!-- R4 -->

### Phase 2: Core Implementation

- [x] T002 [P] Batch tmux reads (≤ 1 `display-message`) and writes (≤ 1 `;`-chained `agentHookTmuxRun`) and remove all `gigfacts.ChatStats` calls in `app/backend/cmd/xk/agent_hook.go`; update seams and add zero-`gig` and ≤ 2 tmux-call assertions in `app/backend/cmd/xk/agent_hook_test.go`, `agent_hook_codex_test.go`, `agent_hook_moments_test.go`, and `main_test.go` <!-- R1, R2, R3 -->
- [x] T003 [P] Implement async `ChatStatsWorker` (`ObserveWindows`, `NotifyPane`, `Retain`, `Close`, bounded concurrency, per-pane coalescing, TPS computation/preservation, `ErrChatStatsUnavailable` cleanup) in `app/backend/internal/daemon/chatstats.go` with `-race` unit tests in `app/backend/internal/daemon/chatstats_test.go` <!-- R5, R6 -->

### Phase 3: Integration & Verification

- [x] T004 Wire `WakeSSE` and `SetChatStatsObserver` in `app/backend/api/router.go`, hook `ObserveWindows` and `Retain` into `app/backend/api/sse.go`, wire `daemon.ChatStatsWorker` startup/shutdown in `app/backend/cmd/xk/serve.go`, and add integration tests in `app/backend/api/sse_test.go` <!-- R7 -->
- [x] T005 Run `just lint` and `just test-backend-race`, resolving any lint or race/test issues across all modified and affected packages <!-- R1, R2, R3, R4, R5, R6, R7 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `cmd/xk/agent_hook.go` reads pane options via at most 1 batched `tmux display-message -p -t <pane>` invocation per fire (0 reads when neither `pid > 0` nor `stamp`/`session_start` session-rotation check applies)
- [x] A-002 R2: `cmd/xk/agent_hook.go` flushes all pane-option mutations in at most 1 `;`-chained `agentHookTmuxRun` invocation per fire preserving exact mutation ordering (`@rk_pane_agent_turn` before `@rk_pane_agent_state`, dual-writes, result, step-start/compaction clears)
- [x] A-003 R3: `cmd/xk/agent_hook.go` makes 0 `gig` / `gigfacts.ChatStats` calls on every hook moment while keeping `@rk_pane_step_start` stamped on `active`/`turn_start`/`tool_end` and intact on `idle`/`waiting`/`tool_start`/`session_end`
- [x] A-004 R4: `internal/tmux` exposes `UnsetPaneOption` via `tmuxExecRawServer`, appends `#{@rk_pane_step_start}` as field 17 of `paneFormat`, and populates unserialized `StepStartRaw` and `ContextUsageRaw` on `PaneInfo` (zeroed when stale)
- [x] A-005 R5: `internal/daemon/chatstats.go` implements `ChatStatsWorker` with `ObserveWindows`, `NotifyPane`, `Retain`, `Close`, bounded concurrency (default 4), per-`(server, paneID)` in-flight coalescing, and steady-state deduplication
- [x] A-006 R6: `ChatStatsWorker` preserves exact `@rk_pane_context_usage` formatting, native/step/preserved TPS calculation, `@rk_pane_step_start` unset, `ErrChatStatsUnavailable` unset, and `ErrInvalidChat` preservation
- [x] A-007 R7: `api/router.go`, `api/sse.go`, and `cmd/xk/serve.go` wire `ChatStatsWorker` with `OnStamped: apiServer.WakeSSE`, non-blocking `ObserveWindows` + `Retain`, and shutdown ordering before `tmux.CloseCommandPipes()` and `stdioexec.CloseDefaultPool()`

### Behavioral Correctness

- [x] A-008 R2: Every `xk agent hook` invocation preserves the never-fail exit-0 contract and executes ≤ 2 total tmux subprocesses (≤ 1 read + ≤ 1 batched write)
- [x] A-009 R5: Steady-state SSE ticks for unchanged panes execute 0 `gigfacts.ChatStats` queries, and initial daemon boot skips redundant re-queries when matching `ContextUsage` is already present with no pending `@rk_pane_step_start`

### Removal Verification

- [x] A-010 R3: `hookChatStatsFn` and all `gigfacts.ChatStats` calls are removed from `app/backend/cmd/xk/agent_hook.go` with no dead helper code left behind

### Scenario Coverage

- [x] A-011 R1: Unit tests in `app/backend/cmd/xk/agent_hook_test.go` verify ≤ 1 read, ≤ 1 batched write, ≤ 2 total tmux invocations, and 0 `gig` invocations across all hook moments including compaction, `/clear`, session rotation, and `Stop` result stamping
- [x] A-012 R5: Unit tests in `app/backend/internal/daemon/chatstats_test.go` pass under `go test -race` covering transition triggers, `tool_start` epoch advance, `NotifyPane`, steady-state dedup, in-flight coalescing, concurrency cap, `Retain`, and `Close()`
- [x] A-013 R6: Unit tests in `app/backend/internal/daemon/chatstats_test.go` verify native TPS, step-level TPS with `[200ms, 600_000ms]` bounds and PID guard, `preservedSameObservationTPS` across 7/8/9 segments, `ErrChatStatsUnavailable` unset, and `ErrInvalidChat` preservation

### Edge Cases & Error Handling

- [x] A-014 R4: `parsePanes` handles legacy 12–17 field inputs without panicking and zeroes `StepStartRaw` and `ContextUsageRaw` when `stale` is true
- [x] A-015 R6: `ChatStatsWorker` ignores malformed `ObservedAt`, non-positive `observedUnix`, invalid chat refs, or mismatched step PIDs without fabricating TPS or clobbering valid `@rk_pane_context_usage`

### Code Quality

- [x] A-016 Pattern consistency: New code follows existing HexoKit naming, seam-var testing, `sseHub` tracker (`waitingPush`/`autoName`), and `internal/daemon` conventions
- [x] A-017 No unnecessary duplication: Reuses `tmux.FormatPaneContextUsage`, `tmux.SetPaneOption`, `tmux.UnsetPaneOption`, `tmuxExecRawServer`, and `gigfacts.ChatStats`
- [x] A-018 Lint and race-free verification: `just lint` and `just test-backend-race` pass cleanly with zero warnings, errors, or data races
- [x] A-019 Exhaustive switches & clean comments: Any new switch over a closed enum satisfies `exhaustive` / `exhaustiveguard`, and comments explain invariants/why without narrating code or citing change IDs

### Security

- [x] A-020 R1: All new tmux and `gig` subprocess paths use `exec.CommandContext` with explicit argv slices and timeouts (no shell strings — Constitution Principle I), with discrete `";"` argv elements for tmux command chaining

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `api.ChatStatsObserver` interface on `api.Server` / `sseHub` instead of importing `internal/daemon` from `api` directly | Keeps `api` decoupled from `internal/daemon` worker internals and leaves `NewTestRouter` nil-safe without spawning background goroutines (mirrors `waitingPush` / `autoName` patterns) | S:85 R:95 A:95 D:90 |
| 2 | Certain | Pass `StepStartRaw` and `ContextUsageRaw` as `json:"-"` fields on `tmux.PaneInfo` from `paneFormat` fields 17 and 12 | Avoids per-pane tmux reads inside `ObserveWindows`, preserves `/ws/state` JSON wire payload, and stays backward-compatible with existing 12–17 field `parsePanes` test fixtures | S:85 R:90 A:95 D:90 |
| 3 | Certain | Close `ChatStatsWorker` before `tmux.CloseCommandPipes()` and `stdioexec.CloseDefaultPool()` in `cmd/xk/serve.go` shutdown | Guarantees in-flight `gigfacts.ChatStats` and `tmux.SetPaneOption`/`UnsetPaneOption` calls finish or cancel before their backing pipes tear down | S:90 R:95 A:95 D:95 |

3 assumptions (3 certain, 0 confident, 0 tentative).
