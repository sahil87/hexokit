# Intake: Wire `gig chat stats` and Hook Step-TPS into `@rk_pane_context_usage` and Project to Sessions, Status, and Mux Panes

**Change**: 261212-q983-pane-context-stats-backend
**Created**: 2026-12-12

## Origin

> Initiated from a `/fab-discuss` session with the user and Conductor on exposing agent context stats (`used_tokens`, `capacity_tokens`, context `%`, and `tps`) across all `gig`-supported agents so HexoKit can render a `ctx` register row in the sidebar `PANE` section and expose unified CLI telemetry.
>
> Chosen split:
> - **Change 1 (`gig`)**: `261212-1o3y-chat-stats-model-context-window` — adds `gig chat stats <cli>:<id> [--json]`, Copilot chat location, and model `context_window` discovery/defaults.
> - **Change 2a (`hexokit`, this change)**: `261212-q983-pane-context-stats-backend` — backend, hook, tmux option, `/api/sessions` + `/ws/state`, and CLI (`rk mux panes --json`, `rk status --json`) plumbing. Runs in parallel with Change 1 with **zero build-time dependency** (gracefully no-ops when `gig` is older).
> - **Change 2b (`hexokit`, follow-on after 2a)**: `261212-fsu4-pane-panel-ctx-register-row` — renders the single-line `ctx` register row in the frontend `PANE` panel and shared register surfaces.

## Why

1. **Delegate per-CLI transcript parsing to `gig` (Constitution Principle III)**: Rather than maintaining per-CLI transcript parsers inside HexoKit (`internal/codexstate`, `internal/transcript`), HexoKit should consume `gig chat stats <cli>:<id> --json` via `internal/gigfacts`. Any CLI `gig` supports (`agy`, `claude`, `codex`, `copilot`, `gemini`, `kimi`, `opencode`, `pi`) then works automatically without per-CLI code in HexoKit.
2. **Zero hot-path file I/O in the daemon (Constitution Principle II & III)**: The daemon's SSE derive loop runs frequently across all panes and must never shell out to `gig` or tail transcript files on the hot path. Instead, `rk agent hook` (which already runs out-of-band at turn transitions for every CLI installed by `gig events install`) queries `gig chat stats` on `idle` / `tool_start` / `waiting`, computes step-level TPS from hook timestamps when the transcript lacks native TPS, and stamps a scoped tmux pane option (`@rk_pane_context_usage`). The daemon then reads `@rk_pane_context_usage` in the existing batch `tmux list-panes` call at zero additional subprocess or disk cost.
3. **Step-level TPS for CLIs whose transcripts only record completion timestamps**: While `copilot`, `opencode`, and `kimi` record turn/stream duration natively in their session files, `claude`, `codex`, `pi`, `agy`, and `gemini` only record message completion timestamps. Because `rk agent hook` fires at `turn_start` / `tool_end` (when an LLM generation step begins) and at `tool_start` / `idle` (when that generation step finishes), `rk agent hook` can record `@rk_pane_step_start` (`<epoch_ms>:<pid>`) and compute step TPS (`output_tokens / step_elapsed_seconds`) whenever `gig chat stats` returns `tps: null` and `output_tokens > 0`.

## What Changes

### 1. Cross-Repo Interface Contract with `gig` (`app/backend/internal/gigfacts/chat.go`)

Add `ChatStatsResult` and `ChatStats(ctx context.Context, ref string) (ChatStatsResult, error)` in `app/backend/internal/gigfacts/chat.go`:

```go
// ChatStatsResult is the schema-1 `result` of `gig chat stats <ref> --json`.
type ChatStatsResult struct {
	Chat           string   `json:"chat"`
	CLI            string   `json:"cli"`
	ID             string   `json:"id"`
	Model          *string  `json:"model,omitempty"`
	UsedTokens     int      `json:"used_tokens"`
	CapacityTokens *int     `json:"capacity_tokens,omitempty"`
	OutputTokens   *int     `json:"output_tokens,omitempty"`
	TPS            *float64 `json:"tps,omitempty"`
	ObservedAt     string   `json:"observed_at"`
}
```

#### Invocation & Validation Rules
- Validate `ref` with `ValidChatRef(ref)` before building the argv (`Constitution Principle I`); return `ErrInvalidChat` on failure.
- Invoke `gigsettings.ReadJSON(ctx, gigsettings.RefreshTimeout, &res, "chat", "stats", ref, "--json")`.
- Verify `res != nil`, `res.Chat == ref`, `res.CLI == cli`, `res.ID == id`, `res.UsedTokens > 0`, and `res.ObservedAt != ""`.
- **Behavior when `gig` is older (zero build-time / runtime coupling)**:
  - An older `gig` binary that lacks the `chat stats` subcommand exits `2` (`gigsettings.UsageError`).
  - A missing chat or a chat with no turn usage yet (e.g., fresh session or post-compaction before a new turn) exits `1` (`gigsettings.RefusedError`).
  - Map `RefusedError` to `ErrChatStatsUnavailable` and `UsageError` to `ErrInvalidChat` (or `ErrChatStatsUnsupported` when the usage message indicates an unknown subcommand).
  - Callers in `rk agent hook` treat any error from `ChatStats` as non-fatal and exit `0` per the hook never-fail contract.

---

### 2. Scoped Tmux Pane Options & Hook Stamping (`app/backend/cmd/rk/agent_hook.go`, `app/backend/internal/tmux/tmux.go`)

#### New Pane Option Constants (`app/backend/internal/tmux/tmux.go` & `docs/memory/run-kit/tmux-sessions.md`)
Follow the `@rk_<scope>_<name>` convention:
- `PaneContextUsageOption = "@rk_pane_context_usage"`
- `PaneStepStartOption = "@rk_pane_step_start"`

#### Value Schema for `@rk_pane_context_usage`
A single-line, tab-safe string (e.g. URL/colon-encoded or pipe-delimited fields with no tabs or newlines so `tmux list-panes` tab-delimited parsing is never broken):
```
<used_tokens>|<capacity_tokens_or_0>|<tps_or_0>|<observed_unix_sec>|<agent_pid>|<agent_session_ref>|<model>
```
Example:
```
87379|1000000|52.4|1797052066|48213|pi:01a268a0-bbfd-77ea-ad8a-ce211267067f|gemini-4-argon
```
- `used_tokens`: positive integer (`> 0`).
- `capacity_tokens`: positive integer (`> 0`), or `0` when unknown.
- `tps`: positive float formatted to 1 decimal place (`52.4`), or `0` when unknown.
- `observed_unix_sec`: integer UTC epoch seconds parsed from `ObservedAt` (must not be in the future by >60s).
- `agent_pid`: validated live agent ancestor PID (resolved by `rk agent hook`'s existing comm-validated ancestor walk).
- `agent_session_ref`: `<cli>:<id>` matching `@rk_pane_agent_session`.
- `model`: sanitized single-token model ID (whitespace/pipes/tabs stripped, max 128 chars), or empty.

#### Hook Moment Behavior (`app/backend/cmd/rk/agent_hook.go`)
1. **Lifecycle state always writes first**: `@rk_pane_agent_state` and `@rk_pane_agent_session` are written before any context stats work so a slow/failing stats read never delays or prevents the lifecycle transition.
2. **Step-start bracketing (`momentTurnStart`, `momentToolEnd`, `momentActive`)**:
   - Stamp `@rk_pane_step_start` with `<now_unix_ms>:<pid>` (when `pid > 0`) on the target pane so the start of the current LLM generation step is recorded.
3. **Mid-turn compaction / session change (`momentSessionStart`, `momentStamp`)**:
   - When `session_start` fires with a mid-turn source (`compact`) or when the incoming `<cli>:<session_id>` differs from the pane's existing `@rk_pane_agent_session`, unset `@rk_pane_context_usage` (`tmux set-option -p -u -t <pane> @rk_pane_context_usage`) so pre-compaction or previous-session usage is immediately cleared.
4. **Usage capture (`momentIdle`, `momentToolStart`, `momentWaiting`, `momentSessionEnd`)**:
   - Resolve the pane's `<cli>:<id>` session reference (from the hook payload's `chatField` if present, else by reading `@rk_pane_agent_session` on `$TMUX_PANE`).
   - If `ValidChatRef(ref)` and `pid > 0`:
     - Call `gigfacts.ChatStats(ctx, ref)` under `agentHookCmdTimeout` (5s).
     - **TPS resolution**:
       - If `stats.TPS != nil && *stats.TPS > 0`, use `*stats.TPS`.
       - Else if `stats.OutputTokens != nil && *stats.OutputTokens > 0`, read `@rk_pane_step_start`: if its PID equals `pid` and `now_ms > step_start_ms` with elapsed duration in `[200ms, 600_000ms]`, compute `tps = math.Round((float64(*stats.OutputTokens) / (float64(now_ms - step_start_ms) / 1000.0)) * 10) / 10`.
       - If neither yields a new TPS and an existing `@rk_pane_context_usage` on the pane has the **same** `agent_session_ref`, `agent_pid`, and `observed_unix_sec` (e.g., an `idle` fire immediately following a `tool_start` or `waiting` fire for the same assistant turn), preserve the existing TPS for that observation timestamp.
     - Stamp `@rk_pane_context_usage` and unset `@rk_pane_step_start`.
     - If `ChatStats` returns `ErrChatStatsUnavailable` (`RefusedError` — e.g., compacted context with no new turn yet), unset `@rk_pane_context_usage`. If `ChatStats` fails because `gig` is older (`UsageError`) or not installed, leave `@rk_pane_context_usage` untouched and exit `0`.

---

### 3. Tmux Reader, Reconciler, and Projections (`internal/tmux`, `internal/sessions`, `cmd/rk`)

#### `PaneContextUsage` Struct (`app/backend/internal/tmux/tmux.go`)
```go
type PaneContextUsage struct {
	UsedTokens     int      `json:"usedTokens"`
	CapacityTokens *int     `json:"capacityTokens,omitempty"`
	Percent        *int     `json:"percent,omitempty"`
	OutputTokens   *int     `json:"outputTokens,omitempty"`
	TPS            *float64 `json:"tps,omitempty"`
	Model          string   `json:"model,omitempty"`
	ObservedAt     string   `json:"observedAt"`
	AgentSession   string   `json:"agentSession"`
}
```
*(Note: For CLI `--json` commands `rk mux panes --json` and `rk status --json` that use `snake_case`, project a snake_case view or struct `CLIContextUsage` with `used_tokens`, `capacity_tokens`, `percent`, `tps`, `model`, `observed_at`, `agent_session` so CLI JSON stays snake_case while `/api/sessions` and `/ws/state` use `camelCase` matching `PaneInfo`/`WindowInfo` conventions!)*

#### Batch Read & Liveness Reconciliation (`app/backend/internal/tmux/tmux.go`)
- Append `#{@rk_pane_context_usage}` to `listPanesFormat` in `internal/tmux/tmux.go` (field 12; keep `len(parts) < 12` backward-compatible by reading `parts[12]` when `len(parts) > 12`).
- Parse `@rk_pane_context_usage` via `parsePaneContextUsage`:
  - Require positive `UsedTokens`, valid `ObservedAt`, positive `agentPID`, and valid `AgentSession`.
  - Compute `Percent = int(math.Round(float64(UsedTokens) * 100.0 / float64(*CapacityTokens)))` when `CapacityTokens != nil && *CapacityTokens > 0`.
  - **Reconcile**: Zero `PaneInfo.ContextUsage` whenever:
    1. The pane's agent state/session liveness check fails (the `agentPID` is dead or does not match the live agent PID), OR
    2. The pane has a reconciled `AgentProvider` + `AgentSessionRef` that does not match `ContextUsage.AgentSession`.
  - When the agent is alive in the same session and idle, the verified `ContextUsage` and its original `ObservedAt` are retained across idle periods of any duration.

#### Window-Level Rollup (`app/backend/internal/sessions/sessions.go`)
- Add `ContextUsage *tmux.PaneContextUsage `json:"contextUsage,omitempty"`` to `tmux.WindowInfo` and `tmux.PaneInfo`.
- In `sessions.ListSessions`, set `sd.windows[j].ContextUsage = rollupContextUsage(sd.windows[j].Panes)` using the same active-pane-first priority over panes carrying `ContextUsage` (matching `rollupAgentSession`).

#### CLI JSON Projections (`app/backend/cmd/rk/mux_panes.go` & `app/backend/cmd/rk/status.go`)
- **`rk mux panes --json`**: Add optional `ContextUsage *CLIContextUsage `json:"context_usage,omitempty"`` to `muxPaneRow` (`used_tokens`, `capacity_tokens`, `percent`, `tps`, `model`, `observed_at`, `agent_session`). Leave human table output unchanged.
- **`rk status --json`**: Add optional `ContextUsage map[string]*CLIContextUsage `json:"context_usage,omitempty"`` (keyed by `pane_id`) to each session entry in `status --json` when at least one pane in the session has a reconciled `ContextUsage`. Leave human output unchanged.

---

### 4. Verification & PR Evidence

- **Unit & integration tests**:
  - `app/backend/internal/gigfacts/chat_test.go`: test `ChatStats` success, `RefusedError` (exit 1), `UsageError` when `gig` is older (exit 2), `ErrNotInstalled`, and invalid references.
  - `app/backend/internal/tmux/tmux_test.go`: test `parsePaneContextUsage`, percentage calculation, PID-liveness reconciliation, and session-mismatch clearing.
  - `app/backend/cmd/rk/agent_hook_test.go`: test `rk agent hook` stamping `@rk_pane_step_start` on `turn_start`/`tool_end`, computing step TPS on `idle`/`tool_start` when `gig chat stats` omits `tps`, using native `tps` when `gig chat stats` provides it, clearing `@rk_pane_context_usage` on mid-turn `compact`, and gracefully succeeding when `gig` is older.
  - `app/backend/cmd/rk/mux_panes_test.go` & `status_test.go`: test `context_usage` projection in `rk mux panes --json` and `rk status --json`.
- **CLI PR Evidence (`just demo`)**:
  - Add or update a CLI demo at `app/backend/tests/demo/pane-context-stats.demo` exercising `rk mux panes --json` and `rk status --json` with a stamped `@rk_pane_context_usage` pane and run `just demo pane-context-stats --before`.
  - No web/shell video recording required for 2a (UI rendering is Change 2b, `261212-fsu4-pane-panel-ctx-register-row`).

---

### 5. Follow-On Boundary: Change 2b (`261212-fsu4-pane-panel-ctx-register-row`)

Change 2b starts **only after Change 2a lands**. It consumes `WindowInfo.contextUsage` / `PaneInfo.contextUsage` (`{ usedTokens, capacityTokens, percent, tps, model, observedAt, agentSession }`) streamed over `/api/sessions` and `/ws/state` to render the single-line `ctx` register row (`43% · 86k/200k · 68t/s`) in `app/frontend/src/components/sidebar/status-panel.tsx` and `registers.ts`.

## Affected Memory

- `run-kit/agent-state`: (modify) Document `@rk_pane_context_usage` and `@rk_pane_step_start` options, `rk agent hook` integration with `gig chat stats`, step-TPS calculation, liveness reconciliation, and CLI/session projections.
- `run-kit/tmux-sessions`: (modify) Register `@rk_pane_context_usage` and `@rk_pane_step_start` in the scoped tmux user-options table.
- `run-kit/architecture/backend-packages`: (modify) Document `gigfacts.ChatStats` and `ChatStatsResult`.

## Impact

- `app/backend/internal/gigfacts/chat.go`, `app/backend/internal/gigfacts/chat_test.go`
- `app/backend/cmd/rk/agent_hook.go`, `app/backend/cmd/rk/agent_hook_test.go`
- `app/backend/internal/tmux/tmux.go`, `app/backend/internal/tmux/tmux_test.go`
- `app/backend/internal/sessions/sessions.go`, `app/backend/internal/sessions/sessions_test.go`
- `app/backend/cmd/rk/mux_panes.go`, `app/backend/cmd/rk/status.go`
- `app/backend/tests/demo/pane-context-stats.demo`
- `docs/specs/agent-state.md`, `docs/memory/run-kit/agent-state.md`, `docs/memory/run-kit/tmux-sessions.md`

## Open Questions

None. The contract with `gig` (`261212-1o3y-chat-stats-model-context-window`) and the frontend (`261212-fsu4-pane-panel-ctx-register-row`) is fully specified.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Call `gig chat stats <ref> --json` inside `rk agent hook` on `idle`/`tool_start`/`waiting` and store the result in `@rk_pane_context_usage` rather than polling transcripts on the daemon tick. | Preserves Constitution Principle II & III (no `gig` subprocesses or transcript I/O on the daemon derive hot path). | S:98 R:90 A:95 D:95 |
| 2 | Certain | Gracefully no-op in `rk agent hook` when `gig` is older (exit 2 on `chat stats`) or not installed. | Required so Change 1 (`gig`) and Change 2a (`hexokit`) have zero build-time or deploy-order dependency. | S:100 R:95 A:95 D:100 |
| 3 | Certain | Bracket LLM generation steps with `@rk_pane_step_start` (`<epoch_ms>:<pid>`) on `turn_start`/`tool_end` to compute step TPS (`output_tokens / elapsed_s`) when `gig chat stats` returns `tps: null`. | Provides TPS for CLIs (`claude`, `codex`, `pi`, `agy`, `gemini`) whose transcripts only log completion timestamps. | S:92 R:90 A:90 D:90 |
| 4 | Certain | Emit `camelCase` on `PaneInfo`/`WindowInfo` (`contextUsage`) for `/api/sessions` and `/ws/state`, and `snake_case` (`context_usage`) on `rk mux panes --json` and `rk status --json`. | Matches the established casing conventions of HexoKit's HTTP/WS API vs CLI JSON envelopes. | S:95 R:95 A:95 D:95 |

4 assumptions (4 certain, 0 confident, 0 tentative, 0 unresolved).
