# Plan: Current context usage in agent state

**Change**: 261204-3zcc-agent-context-usage
**Intake**: [intake.md](intake.md)

## Requirements

### Agent state

**R1**. Readers MUST return a per-pane hint containing used tokens, effective capacity, source, observation time and agent-session identity only when the last measurement belongs to the current live process and session and is at most five minutes old. GIVEN a resumed session with an observation from the previous process, WHEN the current process has yet to produce a measurement, THEN its reading is unknown.

**R2**. The Codex reader MUST derive a per-request observation from a bounded read of the owning root rollout. GIVEN a new turn, model switch, rollback or compaction, WHEN only the previous request's usage is replayed, THEN the reading is unknown until a fresh usage event.

**R3**. Claude Code MUST support an owner-enabled status-line integration for the effective model and capacity. The callback MUST be silent, support an existing renderer and leave lifecycle and identity ownership with the normal hooks. GIVEN a new model or compacted context, WHEN fresh matching request data is absent, THEN the reading is unknown.

**R4**. Both JSON query paths MUST preserve their existing envelopes and expose the same optional measurement. GIVEN a mix of instrumented and unsupported panes, WHEN queried, THEN counts and human summaries stay compatible and only measured panes receive telemetry.

**R5**. The agent-state contract and coordinator skill MUST explain the supported sources, unknown cases and manual handover. GIVEN an unknown reading, WHEN the owner requests handover, THEN the coordinator can still perform it.

## Tasks

### Phase 1: Specification

- [x] T001 Specify the wire and lifecycle contract in `docs/specs/agent-state.md` and update `docs/specs/coordinator.md`. <!-- R1 -->

### Phase 2: Implementation

- [x] T002 Implement bounded Codex observations in `app/backend/internal/codexstate/context_usage.go` using the owning rollout reader in `app/backend/internal/codexstate/state.go`. <!-- R2 -->
- [x] T003 Integrate the Claude status-line input in `app/backend/cmd/rk/agent_hook.go`, pane metadata in `app/backend/internal/tmux/tmux.go` and current Claude request reads in `app/backend/internal/transcript/claude_usage.go`. <!-- R3 -->
- [x] T004 Project validated telemetry from `app/backend/cmd/rk/pane_context.go` into `app/backend/cmd/rk/mux_panes.go` and `app/backend/cmd/rk/status.go`. <!-- R4 -->

### Phase 3: Verification and documentation

- [x] T005 Cover source, validation, reset and presentation paths in `app/backend/internal/codexstate/context_usage_test.go`, `app/backend/internal/transcript/claude_usage_test.go` and `app/backend/cmd/rk/pane_context_test.go`. <!-- R1 -->
- [x] T006 Document operation in `app/backend/cmd/rk/skill/coordinator.md` and `docs/site/skill/coordinator.md` and run repository checks. <!-- R5 -->

## Acceptance

### Functional completeness

- [ ] A-001 R1: Each measurement has positive bounded counts, basis, observation time and session identity and belongs to the reconciled live process.
- [ ] A-002 R2: Codex reads its latest request from the root session's artifact and excludes cumulative counts, repeated counters and older contexts.
- [ ] A-003 R3: The opt-in status-line callback supplies Claude's effective capacity and unchanged renderer output, with session, process, model and freshness checks.
- [ ] A-004 R4: Both JSON commands expose the same measurement while existing shapes and human output remain compatible.
- [ ] A-005 R5: The skill consumes structured readings when present and supports an explicit handover with unknown usage.

### Edge cases and security

- [ ] A-006 R1: Missing, stale, future, malformed, unsupported, mismatched or reset samples are absent.
- [ ] A-007 R2: Reads are bounded and silent, and persist no transcript content.
- [ ] A-008 R3: Existing settings and lifecycle state survive the callback and unavailable telemetry.

### Code quality

- [ ] A-009: Code composes existing resolution, reconciliation and subprocess helpers, uses bounded argv calls, and stays readable.
- [ ] A-010: Focused tests cover the changed behavior and runtime integration paths.
- [ ] A-011: The feature requires no daemon, database, additional durable storage or HTTP route.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use five minutes as the maximum sample age. | This permits short pauses between requests while expiring unattended readings. | S:70 R:90 A:80 D:80 |
| 2 | Certain | Include readings by pane ID in optional status session metadata. | The existing per-session window count and result array must remain compatible. | S:95 R:95 A:95 D:95 |
| 3 | Confident | Combine Claude's callback model and capacity with a timestamped matching assistant request. | Repainting a status line alone cannot date a model request. | S:80 R:90 A:80 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).
