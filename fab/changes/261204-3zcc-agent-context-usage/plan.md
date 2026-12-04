# Plan: Current context usage in agent state

**Change**: 261204-3zcc-agent-context-usage
**Intake**: [intake.md](intake.md)

## Requirements

### Agent state

**R1**. Readers MUST return a per-pane hint containing used tokens, effective capacity, source, observation time and agent-session identity only when the last measurement belongs to the current live process and session and still describes that context, including after an idle interval of any duration. GIVEN a resumed session with an observation from the previous process, WHEN the current process has yet to produce a measurement, THEN its reading is unknown.

**R2**. The Codex reader MUST derive a per-request observation from a bounded read of the owning root rollout. GIVEN a new turn, model switch, rollback or compaction, WHEN only the previous request's usage is replayed, THEN the reading is unknown until a fresh usage event.

**R3**. Claude Code MUST support an owner-enabled status-line integration for the effective model and capacity. The callback MUST be silent, support an existing renderer and leave lifecycle and identity ownership with the normal hooks. GIVEN a new model or compacted context, WHEN fresh matching request data is absent, THEN the reading is unknown.

**R4**. Both JSON query paths MUST preserve their existing envelopes and expose the same optional measurement. GIVEN a mix of instrumented and unsupported panes, WHEN queried, THEN counts and human summaries stay compatible and only measured panes receive telemetry.

**R5**. The agent-state contract and coordinator skill MUST explain the supported sources, unknown cases and manual handover. GIVEN an unknown reading, WHEN the owner requests handover, THEN the coordinator can still perform it.

**R6**. Every handover or session switch MUST archive the complete verified outgoing transcript privately beside the handover, link it by relative path, and use the existing restore matching. Archives MUST stay outside publishing, synchronization and automatic model input.

**R7**. A named seat MUST survive session changes with one private card, chronological handover and archive links, stable references in records and the prescribed replacement brief order.

**R8**. Mode expiry MUST restore the configured default within its gates. Session care and transport MAY transiently read the minimum pane lines needed. Raw pane text MUST stay out of records and other models.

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

- [x] T007 Update session care, safety foundation, records example, handover template and embedded skill tests for private transcript archiving. <!-- R6 -->

- [x] T008 Add seat declarations and templates, history, replacement startup order and regression coverage. <!-- R7 -->

- [x] T009 Align mode expiry, pane inspection, installed topics and the PR description with the owner decisions. <!-- R8 -->

## Acceptance

### Functional completeness

- [x] A-001 R1: Each measurement has positive bounded counts, basis, observation time and session identity and belongs to the reconciled live process.
- [x] A-002 R2: Codex reads its latest request from the root session's artifact and excludes cumulative counts, repeated counters and older contexts.
- [x] A-003 R3: The opt-in status-line callback supplies Claude's effective capacity and unchanged renderer output, with session, process, model and freshness checks.
- [x] A-004 R4: Both JSON commands expose the same measurement while existing shapes and human output remain compatible.
- [x] A-005 R5: The skill consumes structured readings when present and supports an explicit handover with unknown usage.

### Edge cases and security

- [x] A-006 R1: Missing, stale, future, malformed, unsupported, mismatched or reset samples are absent.
- [x] A-007 R2: Reads are bounded and silent, and persist no transcript content.
- [x] A-008 R3: Existing settings and lifecycle state survive the callback and unavailable telemetry.

### Code quality

- [x] A-009: Code composes existing resolution, reconciliation and subprocess helpers, uses bounded argv calls, and stays readable.
- [x] A-010: Focused tests cover the changed behavior and runtime integration paths.
- [x] A-011: Context telemetry requires no daemon, database, additional durable storage or HTTP route.

- [x] A-012 R6: Installed session care references restore matching, every handover links the full owner-only local archive, and the disclosure contract excludes results branches, sync and automatic model input.

- [x] A-013 R7: Arbitrary seat names and areas validate, records identify the seat and session number, and the outgoing session updates its private card before same-seat continuation in the prescribed order.

- [x] A-014 R8: The installed skill describes temporary ask returning to an authorized smart default, and both session care and transport limit read-only pane inspection and exclude raw retention and model transfer.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Keep verified idle readings with the original observation time. | Age alone does not change the context. Invalidate on changes to the session, process or window. | S:70 R:90 A:80 D:80 |
| 2 | Certain | Include readings by pane ID in optional status session metadata. | The existing per-session window count and result array must remain compatible. | S:95 R:95 A:95 D:95 |
| 3 | Confident | Combine Claude's callback model and capacity with a timestamped matching assistant request. | Repainting a status line alone cannot date a model request. | S:80 R:90 A:80 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.
