# Plan: Wire `gig chat stats` and Hook Step-TPS into `@rk_pane_context_usage` and Project to Sessions, Status, and Mux Panes

**Change**: 261212-q983-pane-context-stats-backend
**Intake**: `intake.md`

## Requirements

### Agent CLI Facts (`internal/gigfacts`)

#### R1: `gigfacts.ChatStats` Client
`internal/gigfacts` MUST expose `ChatStats(ctx context.Context, ref string) (ChatStatsResult, error)` that validates `ref` via `ValidChatRef`, executes `gig chat stats <ref> --json` via `gigsettings.ReadJSON`, and validates the returned identity (`Chat == ref`, `CLI == cli`, `ID == id`), positive `UsedTokens`, and non-empty `ObservedAt`.

- **GIVEN** a valid `<cli>:<id>` chat reference and a `gig` binary returning a schema-1 `gig chat stats` result
- **WHEN** `gigfacts.ChatStats(ctx, ref)` is called
- **THEN** it returns the decoded `ChatStatsResult` (`Chat`, `CLI`, `ID`, `Model`, `UsedTokens`, `CapacityTokens`, `OutputTokens`, `TPS`, `ObservedAt`)
- **AND** when `gig` exits `1` (`RefusedError`, e.g. chat not found or no turn measurement yet) it returns an error wrapping `ErrChatStatsUnavailable`, when `gig` exits `2` (`UsageError`, e.g. an older `gig` without `chat stats` or invalid id) it returns an error wrapping `ErrInvalidChat`, and when `gig` is missing it returns `gigsettings.ErrNotInstalled`.

### Tmux Pane Options & Sessions Rollup (`internal/tmux`, `internal/sessions`)

#### R2: `@rk_pane_context_usage` Read, Reconciler, and Window Rollup
`internal/tmux` MUST define `PaneContextUsageOption = "@rk_pane_context_usage"` and `PaneStepStartOption = "@rk_pane_step_start"`, read `#{@rk_pane_context_usage}` in `ListWindows`/`parsePanes` (field 12), parse and reconcile it into `PaneInfo.ContextUsage *PaneContextUsage`, and `internal/sessions` MUST roll it up onto `WindowInfo.ContextUsage *tmux.PaneContextUsage` (active-pane-first among panes carrying `ContextUsage`).

- **GIVEN** a pane carrying `@rk_pane_context_usage` with `<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>`
- **WHEN** `parsePanes` processes the `list-panes` line
- **THEN** `PaneInfo.ContextUsage` is populated with `UsedTokens`, optional `CapacityTokens` and rounded `Percent` (`0..100+` when capacity > 0), optional `TPS`, optional `Model`, `ObservedAt` (UTC RFC3339), and `AgentSession` ONLY when the pane's agent liveness reconciler trusts the agent (`pid > 0` and alive, matching the pane's live agent PID when `@rk_pane_agent_state` carries one) AND the pane's reconciled `AgentProvider:AgentSessionRef` (when non-empty) equals `AgentSession`
- **AND** if the agent process is dead or the pane's reconciled session identity differs from `AgentSession`, `PaneInfo.ContextUsage` is `nil`.

### Hook Writer (`cmd/rk/agent_hook.go`)

#### R3: `rk agent hook` Step-TPS Bracketing and `@rk_pane_context_usage` Stamping
`rk agent hook` MUST write lifecycle state (`@rk_pane_agent_state`, `@rk_pane_agent_session`) first, stamp `@rk_pane_step_start` (`<epoch_ms>:<pid>`) on `turn_start`/`tool_end`/`active`, unset `@rk_pane_context_usage` on mid-turn compaction (`session_start` with a mid-turn source) or session rotation, and on `idle`/`tool_start`/`waiting`/`session_end` query `gigfacts.ChatStats` to stamp `@rk_pane_context_usage` (computing step TPS from `@rk_pane_step_start` and `OutputTokens` when `stats.TPS == nil`).

- **GIVEN** an agent pane that fires `turn_start` (or `tool_end`) at `t0` and then `idle` (or `tool_start`) at `t1` (`200ms <= t1 - t0 <= 600_000ms`) with a valid session ID and live agent PID
- **WHEN** `gigfacts.ChatStats` returns `UsedTokens > 0`, `OutputTokens > 0`, and `TPS == nil`
- **THEN** `rk agent hook` computes step TPS as `round1(output_tokens / ((t1 - t0) / 1000.0))` and stamps `@rk_pane_context_usage` on the pane
- **AND** if `gigfacts.ChatStats` fails because `gig` is older (`UsageError`) or not installed, `rk agent hook` leaves `@rk_pane_context_usage` untouched and exits `0`; if `ChatStats` fails with `ErrChatStatsUnavailable` (e.g., compacted/empty context), `rk agent hook` unsets `@rk_pane_context_usage` and exits `0`.

### CLI JSON Projections (`cmd/rk`)

#### R4: `context_usage` in `rk mux panes --json` and `rk status --json`
`rk mux panes --json` MUST include an optional `context_usage` object on each pane row that has a reconciled `PaneInfo.ContextUsage`, and `rk status --json` MUST include an optional `context_usage` map (keyed by pane ID) on each session object that has at least one pane with a reconciled `PaneInfo.ContextUsage`.

- **GIVEN** a tmux server with both an instrumented agent pane carrying valid `@rk_pane_context_usage` and an uninstrumented shell pane
- **WHEN** `rk mux panes --json` and `rk status --json` are executed
- **THEN** the agent pane's JSON carries `context_usage` (`used_tokens`, optional `capacity_tokens`, optional `percent`, optional `tps`, optional `model`, `observed_at`, `agent_session`), the shell pane omits `context_usage`, and human-readable outputs of `rk mux panes` and `rk status` remain unchanged.

### Documentation & Demo Evidence

#### R5: Spec, Skill Docs, and CLI Demo
`docs/specs/agent-state.md` and `app/backend/cmd/rk/skill/mux.md` (`docs/site/skill/mux.md`) MUST document the `@rk_pane_context_usage` convention and `context_usage` JSON projection, and `app/backend/tests/demo/pane-context-stats.demo` MUST exercise the CLI JSON outputs.

- **GIVEN** the updated documentation and `app/backend/tests/demo/pane-context-stats.demo`
- **WHEN** `just lint`, `just test-backend`, and `just test-demo` run
- **THEN** all checks pass.

### Non-Goals

- Frontend `PANE` section rendering (`ctx` register row) — deferred to Change 2b (`261212-fsu4-pane-panel-ctx-register-row`).
- Per-CLI transcript parsing inside HexoKit — owned by `gig chat stats` (Change 1, `261212-1o3y-chat-stats-model-context-window`).

### Design Decisions

#### Hook-time `@rk_pane_context_usage` stamp instead of daemon derive-tick polling
**Decision**: Query `gig chat stats` inside `rk agent hook` at turn transitions and store the compact result in the `@rk_pane_context_usage` tmux pane option, read by the daemon in the existing `list-panes` batch call.
**Why**: Constitution Principle III forbids running `gig` on the daemon derive tick, and reading a tmux pane option adds zero subprocesses or file I/O to the SSE loop.
**Rejected**: Polling `gig chat stats` or transcript files inside `sessions.FetchSessions` — violates Constitution Principle III and adds per-pane I/O latency to every SSE tick.
*Introduced by*: 261212-q983-pane-context-stats-backend

## Tasks

### Phase 1: Setup

- [x] T001 Add `ChatStatsResult`, `ErrChatStatsUnavailable`, and `ChatStats(ctx, ref)` to `app/backend/internal/gigfacts/chat.go` with unit tests in `app/backend/internal/gigfacts/chat_test.go` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Add `PaneContextUsageOption`, `PaneStepStartOption`, `PaneContextUsage`, `CLIContextUsage`, `FormatPaneContextUsage`, `parsePaneContextUsage`, field-12 `list-panes` read and liveness reconciliation in `app/backend/internal/tmux/tmux.go`, and window-level `rollupContextUsage` in `app/backend/internal/sessions/sessions.go`, with tests in `app/backend/internal/tmux/tmux_test.go` and `app/backend/internal/sessions/sessions_test.go` <!-- R2 -->
- [x] T003 Update `app/backend/cmd/rk/agent_hook.go` to stamp `@rk_pane_step_start` on `turn_start`/`tool_end`/`active`, clear `@rk_pane_context_usage` on mid-turn compaction or session change, and query `gigfacts.ChatStats` + compute step TPS on `idle`/`tool_start`/`waiting`/`session_end` to stamp `@rk_pane_context_usage`, with tests in `app/backend/cmd/rk/agent_hook_test.go` <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Project `context_usage` onto `rk mux panes --json` in `app/backend/cmd/rk/mux_panes.go` and `rk status --json` in `app/backend/cmd/rk/status.go`, with tests in `app/backend/cmd/rk/mux_panes_test.go` and `app/backend/cmd/rk/status_test.go` <!-- R4 -->

### Phase 4: Polish

- [x] T005 Update `docs/specs/agent-state.md`, `app/backend/cmd/rk/skill/mux.md`, `docs/site/skill/mux.md`, and add `app/backend/tests/demo/pane-context-stats.demo` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `gigfacts.ChatStats` validates `ref`, invokes `gig chat stats <ref> --json`, verifies returned identity and positive `UsedTokens`, and maps exit codes 1 and 2 to typed errors.
- [x] A-002 R2: `internal/tmux` parses `@rk_pane_context_usage` from `list-panes`, computes `Percent` when capacity is present, reconciles against PID liveness and session identity, and `internal/sessions` rolls `ContextUsage` up to `WindowInfo`.
- [x] A-003 R3: `rk agent hook` stamps `@rk_pane_step_start` at step start, computes step TPS when `gig chat stats` omits `tps`, preserves same-observation TPS across `tool_start`/`waiting` → `idle`, clears `@rk_pane_context_usage` on compaction/empty stats, and exits 0 when `gig` is older or missing.
- [x] A-004 R4: `rk mux panes --json` and `rk status --json` include `context_usage` (`snake_case`) for panes with reconciled context usage while leaving human-readable output unchanged.
- [x] A-005 R5: `docs/specs/agent-state.md`, `app/backend/cmd/rk/skill/mux.md`, `docs/site/skill/mux.md`, and `app/backend/tests/demo/pane-context-stats.demo` are updated and consistent.

### Scenario Coverage

- [x] A-006 R2: Dead agent PIDs, plain-shell panes with no live PID, and panes whose `@rk_pane_agent_session` differs from the context usage's `AgentSession` yield `PaneInfo.ContextUsage == nil`.
- [x] A-007 R3: When `gig chat stats` fails with exit 2 (older `gig` binary) or `ErrNotInstalled`, `rk agent hook` still writes `@rk_pane_agent_state` and `@rk_pane_agent_session` and exits 0 without error.

### Edge Cases & Error Handling

- [x] A-008 R2: Malformed `@rk_pane_context_usage` values (wrong field count, non-positive `used_tokens`, future `observed_unix` >60s, missing `agent_session`) degrade cleanly to `nil`.
- [x] A-009 R3: Step durations outside `[200ms, 600_000ms]` or mismatched step-start PIDs do not fabricate a step TPS.

### Code Quality

- [x] A-010 Pattern consistency: New code follows surrounding patterns in `internal/gigfacts`, `internal/tmux`, `internal/sessions`, and `cmd/rk`.
- [x] A-011 No unnecessary duplication: Existing `ValidChatRef`, `gigsettings.ReadJSON`, `tmuxSocketArgs`, and liveness reconciliation helpers are reused.
- [x] A-012 Subprocess safety: All subprocess calls use `exec.CommandContext` with explicit argv slices and timeouts; `just lint` passes with zero issues.

### Security

- [x] A-013 R1: Chat references pass `ValidChatRef` before reaching any `gig` argv, and model strings are sanitized before being written into `@rk_pane_context_usage`.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `None — this change adds new functionality without making existing code redundant` — New `gig chat stats` client, hook step-TPS/usage stamping, and tmux/session/CLI projections are purely additive.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use pipe-delimited `<used>\|<capacity>\|<tps>\|<observed_unix>\|<pid>\|<session_ref>\|<model>` for `@rk_pane_context_usage`. | Pipe is safe inside tmux tab-delimited `list-panes` formats and avoids colliding with `<cli>:<id>` colons in `session_ref`. | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `PaneInfo.ContextUsage` / `WindowInfo.ContextUsage` in `camelCase` and project `CLIContextUsage` in `snake_case` for `rk mux panes --json` and `rk status --json`. | Preserves REST/SSE camelCase and CLI snake_case conventions. | S:95 R:95 A:95 D:95 |

2 assumptions (2 certain, 0 confident, 0 tentative).
