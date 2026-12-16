# Intake: Batch `xk agent hook` Tmux I/O & Move `ChatStats` Derivation to Daemon

**Change**: 261216-393a-agent-hook-batch-and-daemon-chatstats
**Created**: 2026-12-16

## Origin

> Execute step P3 (Batch cmd/xk/agent_hook.go tmux reads/writes + move gigfacts.ChatStats derivation out of hook into daemon async worker) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md. Read the whole plan first (Decisions, Rules, and P3 Spec bind you), then implement only P3.

This change executes **Step P3** of the multi-repo plan `fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md` (Wave 3 in `hexokit`, immediately following merged Step P1 `261216-nks6-stdioexec-ndjson-worker-pool` at commit `eebfef9d9` and merged Step P2 `261216-4bjr-tmux-global-queries-and-cmd-pipe` at commit `6cff78792`). All architectural decisions, compatibility invariants, and execution rules are locked in that plan. Scope is strictly **P3 only** — `P4` (in-process MCP dispatch) and `P5` (custom `sahil87/tmux` capability detection & `%option-changed` push) remain separate sequential changes.

## Why

1. **Hidden subprocess storm on every agent hook fire (`cmd/xk/agent_hook.go`).**
   `xk agent hook` is a short-lived CLI spawned by Claude, Codex, Pi, Copilot, Gemini, and other agent harnesses on every lifecycle moment (`turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `session_start`, `session_end`). Today a single hook fire spawns up to **8–10 sequential subprocesses**:
   - Synchronous `gig chat stats <ref> --json` via `gigfacts.ChatStats` on every `idle`, `tool_start`, `waiting`, and `session_end` fire — directly violating **Constitution Principle III** (*"Facts needed on a hot path (a hook fire, the derive tick) are read from the seed cache gig's install wrote, never by running gig there"*), and adding 15–50 ms+ (or seconds on OpenCode export) of latency to the agent's hook path.
   - Up to **4 separate `tmux show-options`** reads (`nestedPaneAgent` reading `@rk_pane_agent_state`, plus `updateHookContextUsage` reading `@rk_pane_context_usage`, `@rk_pane_agent_session`, and `@rk_pane_step_start`).
   - Up to **5 separate `tmux set-option` / `set-option -u`** writes (`@rk_pane_agent_turn`, dual-written `@rk_pane_agent_state`/`@rk_agent_state`, dual-written `@rk_pane_agent_session`/`@rk_pane_chat`, `@rk_pane_agent_result`, and `@rk_pane_step_start` / `@rk_pane_context_usage`).
2. **The daemon now has warm pipes that a short-lived hook process cannot share.**
   Steps P1 (`internal/stdioexec` persistent `gig serve --stdio` worker pool) and P2 (`internal/tmux/cmdpipe.go` persistent per-server `tmux -C` command pipe) are now live in `xk serve`. A short-lived `xk agent hook` process cannot reuse those persistent pipes and must always cold-fork, whereas an async daemon worker rides both `P1`'s warm `gig --stdio` pipe (~0.2–0.5 ms) and `P2`'s persistent `tmux -C` command pipe (~0.2–0.5 ms).
3. **Why keep `@rk_pane_step_start` in the hook while moving `ChatStats` to the daemon.**
   `@rk_pane_step_start` records the exact millisecond an LLM generation step begins (`turn_start`, `tool_end`, `active`) — an ephemeral in-flight timestamp that exists nowhere on disk (Constitution Principle X). Stamping and clearing `@rk_pane_step_start` inside the hook's single batched tmux write adds zero extra subprocesses and preserves exact step-start timestamps for step-level TPS derivation, while removing all `gig` execution from the hook hot path.

## What Changes

### 1. Batch tmux reads & writes in `app/backend/cmd/xk/agent_hook.go`

#### Single batched read (≤ 1 tmux subprocess per fire)
- Replace the multiple `hookPaneOptionGetFn` (`tmux show-options -p -qv -t <pane> <opt>`) calls across `nestedPaneAgent` and `updateHookContextUsage` with **at most 1** batched pane-option read per hook fire:
  ```go
  type hookPaneSnapshot struct {
      agentState   string
      agentSession string
      contextUsage string
      stepStart    string
  }
  ```
- Executed via **1** `tmux [-S <socket>] display-message -p -t <pane> "#{@rk_pane_agent_state}\t#{@rk_pane_agent_session}\t#{@rk_pane_context_usage}\t#{@rk_pane_step_start}"` invocation (literal `\t` field delimiter in Go argv, no shell — Constitution I; none of these 4 option schemas allow tab bytes).
- Split the trimmed stdout line on `\t` (`strings.SplitN(strings.TrimRight(string(out), "\r\n"), "\t", 4)`) to populate all 4 fields at once.
- Read lazily (at most once per `runAgentHook` fire, only when `pid > 0` for `nestedPaneAgent` or when `momentStamp`/`momentSessionStart` with `validSession` checks `@rk_pane_context_usage` for session rotation). On paths that need neither, **0** read subprocesses run.
- Expose a clean package-level test seam (`hookPaneSnapshotFn` / `agentHookTmuxOutput`) and guard it in `main_test.go` so unmocked unit tests never accidentally touch a live tmux server.

#### Single batched write (≤ 1 tmux subprocess per fire)
- Collect all pane-option mutations for a single `runAgentHook` fire into an ordered batch (`hookOptionBatch`) and flush them in **1** `tmux [-S <socket>]` invocation via `agentHookTmuxRun`, chaining discrete `set-option` / `set-option -u` commands with literal `";"` argv elements (tmux command chaining, no shell — Constitution I; matching the existing `dualWritePaneOption` idiom, NOT shell-escaped `\;`):
  ```
  tmux [-S <socket>] set-option -p -t %3 @rk_pane_agent_turn <val> ; set-option -p -t %3 @rk_pane_agent_state <val> ; set-option -p -t %3 @rk_agent_state <val> ; set-option -p -t %3 @rk_pane_agent_session <val> ; set-option -p -t %3 @rk_pane_chat <val> ; set-option -p -t %3 @rk_pane_step_start <val>
  ```
- **Preserve exact mutation ordering** inside the single batched command:
  1. `@rk_pane_agent_turn` set or unset (published before `@rk_pane_agent_state` so cancellation evidence never races an `idle` read — now atomic within one tmux command pass).
  2. `@rk_pane_agent_state` and legacy `@rk_agent_state` dual-write (when `writeState || bootStamp`).
  3. `@rk_pane_agent_session` and legacy `@rk_pane_chat` dual-write (when `validSession`).
  4. `@rk_pane_agent_result` set (when `validSession && writeState && token == agentStateIdle && in.Event == "Stop" && strings.TrimSpace(in.stringField("last_assistant_message")) != ""`).
  5. Step-start & compaction/session-rotation bookkeeping:
     - `momentStamp`, `momentSessionStart`:
       - When `payloadOK && (source == "clear" || isMidTurnSource(source, facts))`: append unset `@rk_pane_context_usage` + unset `@rk_pane_step_start`.
       - Else when `validSession` and the batched snapshot's `@rk_pane_context_usage` has `len(parts) >= 6 && parts[5] != agent+":"+sessionID`: append unset `@rk_pane_context_usage` + unset `@rk_pane_step_start`.
     - `momentActive`, `momentTurnStart`, `momentToolEnd`:
       - When `writeState && pid > 0`: append set `@rk_pane_step_start` to `fmt.Sprintf("%d:%d", hookNowFn().UnixMilli(), pid)`.
     - `momentIdle`, `momentToolStart`, `momentWaiting`, `momentSessionEnd`:
       - Keep `@rk_pane_step_start` intact for the daemon's async `ChatStats` worker to consume and clear after computing step TPS.
- Flush only when the batch is non-empty, via `agentHookTmuxRun(cctx, args)` with `agentHookCmdTimeout` (5 s), swallowing errors to preserve the never-fail exit-0 contract.
- Retain `agentHookTmuxRun` as the single write test seam (and keep `writeAgentStateFn` / `writeAgentSessionFn` behavior/tests cleanly aligned or migrated so existing unit test assertions continue verifying exact state/session values while production fires execute ≤ 1 batched write).

### 2. Remove synchronous `gigfacts.ChatStats` from `app/backend/cmd/xk/agent_hook.go`

- Delete `hookChatStatsFn` and all `gigfacts.ChatStats` / TPS-calculation / `preservedSameObservationTPS` / `parseStepStartValue` calls from `cmd/xk/agent_hook.go` (relocating the pure step-start & TPS helpers to `internal/daemon/chatstats.go`).
- Guarantee **0 `gig` invocations** on every hook moment (`active`, `turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `stamp`, `session_start`, `session_end`), bringing `xk agent hook` into 100% conformance with Constitution Principle III.

### 3. Expose `@rk_pane_step_start` & `UnsetPaneOption` in `app/backend/internal/tmux/tmux.go`

- Add `UnsetPaneOption(ctx context.Context, paneID, server, option string) error` alongside `SetPaneOption` / `GetPaneOption`:
  ```go
  func UnsetPaneOption(ctx context.Context, paneID, server, option string) error {
      _, err := tmuxExecRawServer(ctx, server, "set-option", "-p", "-u", "-t", paneID, option)
      return err
  }
  ```
  Because it calls `tmuxExecRawServer`, it automatically rides P2's persistent `tmux -C` command pipe when enabled in the daemon and falls back transparently to `exec.CommandContext` otherwise.
- Append `"#{" + PaneStepStartOption + "}"` as field 17 of `paneFormat` (additive, backward-compatible via `if len(parts) > 17` in `parsePanes` so existing 12–17 field test fixtures keep working unchanged).
- Add two unserialized (`json:"-"`) fields on `PaneInfo` (so the `/ws/state` JSON wire payload does NOT grow):
  - `StepStartRaw string` — raw `#{@rk_pane_step_start}` (populated when `!stale`, zeroed when `stale`).
  - `ContextUsageRaw string` — raw `#{@rk_pane_context_usage}` (populated when `!stale`, zeroed when `stale`), enabling `preservedSameObservationTPS` in the daemon worker without any extra tmux read.

### 4. Add daemon-side async `ChatStats` worker (`app/backend/internal/daemon/chatstats.go`)

- Create `ChatStatsWorker` in `app/backend/internal/daemon/chatstats.go` with injectable seams for unit testing (`ChatStatsFn`, `SetPaneOptionFn`, `UnsetPaneOptionFn`, `GetPaneSnapshotFn`, `NowFn`, `OnStamped`, `MaxConcurrency`):
  - **Defaults**:
    - `ChatStatsFn`: `gigfacts.ChatStats` (rides `P1`'s warm `gig serve --stdio` worker pool automatically).
    - `SetPaneOptionFn`: `tmux.SetPaneOption` (rides `P2`'s persistent `tmux -C` command pipe automatically).
    - `UnsetPaneOptionFn`: `tmux.UnsetPaneOption` (rides `P2`'s persistent `tmux -C` command pipe automatically).
    - `MaxConcurrency`: `4` (bounded semaphore across all panes/servers).
    - Per-query timeout: bounded context (e.g., `gigsettings.RefreshTimeout` / 15 s, derived from the worker's lifecycle context so daemon shutdown cancels in-flight work immediately).
  - **Observation API (`ObserveWindows(server string, windows []tmux.WindowInfo)`)**:
    - Non-blocking; called from `sseHub.pollServerUnit` on each server snapshot (zero blocking of SSE broadcast).
    - For each pane with a reconciled live `AgentPID > 0` and valid chat ref (`ref := pane.AgentProvider + ":" + pane.AgentSessionRef`, validated via `gigfacts.ValidChatRef(ref)`):
      - Build observation key `(sessionRef, agentPID, agentState, agentStateEpoch, stepStartMS)`.
      - Trigger a query when ANY of the following hold and the observation key differs from the last-handled key for `(server, paneID)`:
        1. `pane.AgentState` is `idle` or `waiting` (including transitions into `idle`/`waiting` and first observation when `ContextUsage == nil` or state epoch / step start advanced).
        2. `pane.AgentState == active` with `stepStartMS > 0` AND `pane.AgentStateEpoch` advanced beyond the previously observed `active` epoch while `stepStartMS` stayed unchanged (captures mid-turn `tool_start` step boundaries where `turn_start`/`tool_end` set `@rk_pane_step_start` and `tool_start` later bumped `@rk_pane_agent_state`'s epoch).
        3. Transition from a previously tracked live agent state (`active`/`waiting`/`idle`) to `AgentStateUnknown` when a valid `ref` and `pid` are still present (e.g., `session_end` / partial state).
      - **Steady-state dedup**: when a pane's `(sessionRef, agentPID, agentState, agentStateEpoch, stepStartMS)` has already been processed (stamped, or `ErrChatStatsUnavailable` unset, or `ErrInvalidChat` skipped) — or on initial daemon boot when `pane.ContextUsage != nil` already matches `(agentPID, sessionRef)` and `stepStartMS == 0` — do NOT re-query `gig` on subsequent SSE ticks.
    - **In-flight per-pane deduplication & coalescing**: at most 1 active goroutine per `(server, paneID)`. If a new trigger arrives while `(server, paneID)` is in-flight, coalesce by recording the latest observation as `pending` and dispatching it once the in-flight run finishes (never dropping the newest transition, never spawning duplicate concurrent queries for the same pane).
  - **Direct pane notification API (`NotifyPane(server, paneID string)`)**:
    - Exposed on `ChatStatsWorker` so `P5` (`%option-changed` on `@rk_pane_agent_state` or `@rk_pane_step_start`) can trigger an immediate pane read + `ChatStats` refresh without waiting for an SSE poll cycle. Reads the pane's current options via a single `display-message` (riding `P2`'s `-C` pipe) and feeds the same dedup/execution pipeline.
  - **Retention / GC (`Retain(livePanes map[string]bool, polledServers map[string]bool)`)**:
    - Mirrors `waitingPushTracker.retain` / `autoNameTracker.retain` so closed panes and removed servers are pruned from the in-memory tracking map.
  - **Exact `@rk_pane_context_usage` formatting & TPS preservation**:
    - Preserve exact wire format via `tmux.FormatPaneContextUsage(stats.UsedTokens, capTokens, outTokens, tps, observedUnix, pid, ref, model, effort)`.
    - Parse `stats.ObservedAt` via `time.RFC3339Nano` falling back to `time.RFC3339` (skip if `observedUnix <= 0`).
    - TPS precedence (identical to prior `agent_hook.go`):
      1. Native `stats.TPS` when `stats.TPS != nil && *stats.TPS > 0`.
      2. Step-level TPS when `stats.OutputTokens != nil && *stats.OutputTokens > 0` and `@rk_pane_step_start` parses to `(stepStartMS, stepPID, ok)` with `stepPID == pid`: compute `elapsedMS` using the observation end time (preferring `observedTime.UnixMilli() - stepStartMS` when it falls within `[stepTPSMinElapsedMS, stepTPSMaxElapsedMS]` and `observedTime.UnixMilli() <= now.UnixMilli()`, else `now.UnixMilli() - stepStartMS`, bounded to `[200, 600_000]` ms) → `math.Round((float64(*stats.OutputTokens)/(float64(elapsedMS)/1000.0))*10) / 10`.
      3. Preserved TPS via `preservedSameObservationTPS(existingContextUsageRaw, observedUnix, pid, ref)` across 7-, 8-, and 9-segment values so repeat fires for the same observation never clobber a previously computed TPS.
    - On success: call `SetPaneOption(ctx, paneID, server, tmux.PaneContextUsageOption, val)`, and if `@rk_pane_step_start` was present for this step, call `UnsetPaneOption(ctx, paneID, server, tmux.PaneStepStartOption)`. Then invoke `OnStamped(server)` so the SSE hub wakes immediately.
    - On `errors.Is(err, gigfacts.ErrChatStatsUnavailable)`: call `UnsetPaneOption(ctx, paneID, server, tmux.PaneContextUsageOption)` and invoke `OnStamped(server)`.
    - On `ErrInvalidChat` (older `gig` without `chat stats`) or other errors: leave existing `@rk_pane_context_usage` untouched.
  - **Clean shutdown (`Close()`)**: cancels worker context and waits for all in-flight goroutines to exit cleanly (zero goroutine leaks under `-race`).

### 5. Wire `ChatStatsWorker` into `api/sse.go`, `api/router.go`, and `cmd/xk/serve.go`

- **`app/backend/api/router.go`**:
  - Add `WakeSSE(server string)` (delegating to `s.sseHub.wake(server)` if `s.sseHub != nil`).
  - Add `SetChatStatsObserver(obs ChatStatsObserver)` (small interface with `ObserveWindows(server string, windows []tmux.WindowInfo)` and `Retain(livePanes map[string]bool, polledServers map[string]bool)` so `api` stays decoupled and test hubs stay nil-safe without spawning background workers).
- **`app/backend/api/sse.go`**:
  - In `pollServerUnit`, call `obs.ObserveWindows(server, windows)` alongside `waitingPush.notifyWaiting` / `autoName.advance` / `prNudge.advance` (and collect `livePanes` per server in `pollUnitResult` alongside `liveWindows`).
  - In the post-fold sweep (and dead-server retire path), call `obs.Retain(livePanes, polledServers)` alongside `waitingPush.retain` / `autoName.retain`.
- **`app/backend/cmd/xk/serve.go`**:
  - Instantiate `chatStatsWorker := daemon.NewChatStatsWorker(ctx, daemon.ChatStatsConfig{OnStamped: apiServer.WakeSSE})` and wire `apiServer.SetChatStatsObserver(chatStatsWorker)`.
  - On graceful shutdown, call `chatStatsWorker.Close()` BEFORE `tmux.CloseCommandPipes()` and `stdioexec.CloseDefaultPool()` so in-flight workers finish cleanly before closing the pipes they depend on.

### 6. Tests & Documentation

- **`app/backend/cmd/xk/agent_hook_test.go`** (and `agent_hook_codex_test.go` / `agent_hook_moments_test.go` / `main_test.go`):
  - Assert **0 `gig` invocations** on every hook moment (`active`, `turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `stamp`, `session_start`, `session_end`).
  - Assert **≤ 2 tmux subprocess invocations** per hook fire (≤ 1 batched `display-message` read + ≤ 1 batched `;`-chained `set-option` write), including complex moments that write `@rk_pane_agent_turn`, `@rk_pane_agent_state`/`@rk_agent_state`, `@rk_pane_agent_session`/`@rk_pane_chat`, `@rk_pane_agent_result`, and `@rk_pane_step_start`.
  - Verify compaction (`source: "compact"`), `/clear` (`source: "clear"`), and session-ID rotation still unset `@rk_pane_context_usage` and `@rk_pane_step_start` inside the single batched write.
  - Verify `@rk_pane_step_start` is stamped on `turn_start`/`tool_end`/`active` and left intact on `idle`/`waiting`/`tool_start`/`session_end` for the daemon worker.
- **`app/backend/internal/daemon/chatstats_test.go`** (new):
  - Transition triggers (`active` → `idle`, `active` → `waiting`, `tool_start` epoch advance with `@rk_pane_step_start`, initial unpopulated pane, `NotifyPane`).
  - Steady-state deduplication (repeated identical polls trigger 0 additional `gig` calls) and in-flight per-pane coalescing (concurrent observations under `go test -race`).
  - Bounded concurrency (verifying max concurrent `gigfacts.ChatStats` calls never exceeds `MaxConcurrency`).
  - Exact `@rk_pane_context_usage` wire format, native TPS precedence, step-level TPS computation & `[200ms, 600_000ms]` bounds, mismatched step PID guard, and `preservedSameObservationTPS` across 7/8/9-segment values.
  - `ErrChatStatsUnavailable` unsets `@rk_pane_context_usage`; `ErrInvalidChat` (older `gig`) and transient errors leave existing `@rk_pane_context_usage` untouched.
  - `Retain` prunes gone panes/servers and `Close()` exits cleanly with zero leaked goroutines under `-race`.
- **`app/backend/internal/tmux/tmux_test.go`**:
  - Verify `parsePanes` populates `StepStartRaw` and `ContextUsageRaw` from fields 17 and 12 (and zeroes both when stale) without breaking 12–17 field fixtures, and verify `UnsetPaneOption` executes `set-option -p -u -t <pane> <option>`.
- **Verification**: run `just lint` and `just test-backend-race`.
- **PR Evidence**: internal IPC/daemon performance refactor with no observable UI or CLI output change — include `No evidence: internal IPC/daemon performance refactor — no observable UI or CLI output change` in the PR body plus hook subprocess-count / latency before-vs-after numbers.

## Affected Memory

- `hexokit/agent-state`: (modify) Update `xk agent hook` tmux batching (≤ 1 read + ≤ 1 `;`-chained write, 0 `gig` calls on every moment) and move `@rk_pane_context_usage` derivation from hook-time `gig chat stats` into the daemon's async `ChatStatsWorker` (updating the superseded "Hook-time `@rk_pane_context_usage` stamp" design decision).
- `hexokit/daemon-lifecycle`: (modify) Document `daemon.ChatStatsWorker` startup wiring on `sseHub`, SSE wake-on-stamp, and graceful shutdown ordering ahead of `tmux.CloseCommandPipes()` and `stdioexec.CloseDefaultPool()`.

## Impact

- **`app/backend/cmd/xk/agent_hook.go`**: Batched single tmux read (`display-message`) + batched single tmux write (`;`-chained `set-option`), removal of `hookChatStatsFn` and `gigfacts.ChatStats` calls.
- **`app/backend/cmd/xk/agent_hook_test.go`, `agent_hook_codex_test.go`, `agent_hook_moments_test.go`, `main_test.go`**: Updated seams and new subprocess-count / zero-`gig` assertions.
- **`app/backend/internal/tmux/tmux.go` & `tmux_test.go`**: Add `UnsetPaneOption`, append `#{@rk_pane_step_start}` to `paneFormat`, add unserialized `StepStartRaw` / `ContextUsageRaw` to `PaneInfo`.
- **`app/backend/internal/daemon/chatstats.go` & `chatstats_test.go`** (new): Async `ChatStatsWorker` with per-pane dedup/coalescing, bounded concurrency, TPS calculation/preservation, and `NotifyPane` hook for P5.
- **`app/backend/api/router.go`, `api/sse.go`**: `WakeSSE`, `SetChatStatsObserver`, per-tick `ObserveWindows`, and post-fold `Retain`.
- **`app/backend/cmd/xk/serve.go`**: Construct, wire, and gracefully shut down `daemon.ChatStatsWorker`.
- **No frontend or CLI output contract changes**: `@rk_pane_context_usage` wire format, `PaneInfo` JSON schema, and `xk agent hook` CLI/never-fail exit-0 contract remain byte-identical.

## Open Questions

None — all design decisions, wire formats, concurrency bounds, and compatibility invariants are locked by the plan (`fab/plans/sahil/26-12-16-zero-overhead-ipc-and-custom-tmux.md`) and HexoKit Constitution Principles I, II, III, and X.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Batch hook tmux writes into 1 `tmux [-S <socket>]` invocation using discrete `";"` argv elements (no shell) | Plan P3 spec locks 1 batched write; Constitution Principle I forbids shell strings; `dualWritePaneOption` in `cmd/xk/agent_hook.go` already uses discrete `";"` argv chaining | S:95 R:90 A:95 D:95 |
| 2 | Certain | Batch hook tmux reads into at most 1 `tmux display-message -p -t <pane>` returning tab-delimited `@rk_pane_agent_state`, `@rk_pane_agent_session`, `@rk_pane_context_usage`, `@rk_pane_step_start` | Plan P3 spec gives exact `display-message` format string; none of the 4 option schemas allow tab bytes | S:95 R:90 A:95 D:95 |
| 3 | Certain | Remove all `gigfacts.ChatStats` calls from `cmd/xk/agent_hook.go` so hook fires make 0 `gig` invocations | Plan P3 spec and Constitution Principle III explicitly forbid running `gig` on the hook hot path | S:95 R:90 A:95 D:95 |
| 4 | Certain | Keep `@rk_pane_step_start` stamped and compaction/session-change clears inside the hook's single batched write, and consume/unset `@rk_pane_step_start` in `daemon.ChatStatsWorker` | Plan P3 spec explicitly preserves exact step-start timestamps in the hook and unsets `@rk_pane_step_start` when the daemon stamps `@rk_pane_context_usage` | S:95 R:85 A:95 D:90 |
| 5 | Certain | Append `#{@rk_pane_step_start}` to `internal/tmux`'s `paneFormat` (field 17) and carry unserialized `StepStartRaw` + `ContextUsageRaw` (`json:"-"`) on `PaneInfo` | Avoids per-pane tmux reads inside `ObserveWindows`, preserves `/ws/state` JSON payload size, and matches existing `if len(parts) > N` backward-compatible parsing in `parsePanes` | S:85 R:90 A:90 D:85 |
| 6 | Certain | Add `UnsetPaneOption` in `internal/tmux` routing through `tmuxExecRawServer` and wire `daemon.ChatStatsWorker` with `OnStamped: apiServer.WakeSSE` | `tmuxExecRawServer` automatically rides P2's persistent `tmux -C` pipe; waking the SSE hub on stamp delivers updated `contextUsage` immediately without waiting for the 12 s safety poll | S:85 R:90 A:90 D:90 |
| 7 | Certain | Default `ChatStatsWorker` concurrency cap to 4 with per-`(server, paneID)` in-flight coalescing, plus expose `NotifyPane(server, paneID)` for P5 | Plan P3 spec suggests max 4 concurrent workers with per-`(server, paneID)` dedup, and Plan P5 spec calls into the P3 worker with `(server, paneID)` on `%option-changed` | S:90 R:90 A:90 D:85 |
| 8 | Certain | For step-level TPS in async daemon execution, prefer `observedTime.UnixMilli() - stepStartMS` when within `[200, 600_000]` ms and `<= now`, falling back to `now.UnixMilli() - stepStartMS` | Avoids inflating step elapsed time when stock tmux observes the turn end after a poll delay, while matching prior `now - stepStartMS` behavior when `ObservedAt` has coarse rounding | S:75 R:90 A:85 D:80 |

8 assumptions (8 certain, 0 confident, 0 tentative, 0 unresolved).
