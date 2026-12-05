# Plan: Plan-complete reporting (`plan-done` event subscription)

**Change**: 261205-uidl-plan-done-event-subscription  
**Intake**: [intake.md](intake.md)

## Requirements

### Cron: Event storage and schema

#### R1: Durable server event file
Cron MUST append typed JSON events per server, deduplicate by ID, and retain the newest 200 lines. Reads MUST distinguish absence from I/O failure and skip broken lines.

- **GIVEN** two reports with the same ID and a torn line
- **WHEN** the events file is read
- **THEN** one event is returned for that ID and the torn line is ignored.

#### R2: Untimed one-shot subscription
Cron MUST accept `once` without a time only for `plan-done` with a valid autopilot group and empty scope and debounce. Timed one-shots MUST reject wake triggers.

- **GIVEN** an untimed one-shot with a valid group
- **WHEN** it is added or loaded
- **THEN** it is valid and has no scheduled next fire.

### Operator autopilot: Durable completion

#### R3: Report completed plans
Each writing pass MUST report each fully done nonempty group from freshly read stored timestamps. It MUST publish a stable ID before persisting the latest reported completion, include verified PR URLs in queue order, and emit a `plan-done` action. A failed report MUST return an error and retry with the same ID.

- **GIVEN** a pass writes a group's last `done_at`
- **WHEN** the pass completes
- **THEN** the event is published in that pass, and an unchanged group does not report again.
- **GIVEN** a group contains paused, skipped, held, or pending work
- **WHEN** a pass runs
- **THEN** that group publishes nothing.

### Cron: Evaluation and delivery

#### R4: Pending event and receipt
A subscription MUST pick its oldest matching event at or after creation. It MUST wait through mute, unreadable history, idle holds and successful command respawns. Its first final event-stamped outcome MUST spend it and permit removal under the existing sweep.

- **GIVEN** a matching event and a busy target
- **WHEN** a `when-idle` tick holds delivery
- **THEN** the same event is still due when the target becomes idle.
- **GIVEN** a subscription with a final receipt
- **WHEN** the next tick runs
- **THEN** the entry is removed without another delivery.

#### R5: Event delivery text
The normal and session-resume delivery paths MUST append a blank line and the fixed event line, including the server, group, item count and capped PR list.

- **GIVEN** a completion with more than 20 PR URLs
- **WHEN** the fire renders its text
- **THEN** it lists the first 20 in order and reports the omitted count.

### Run-kit: CLI, MCP and dashboard

#### R6: CLI and MCP subscription commands
The CLI MUST support `cron add --once --wake-on plan-done --group <name>` with actionable usage errors. List and add output MUST describe the subscription. Edit MUST support delivery and name changes and explicit conversion to a timed one-shot. MCP MUST expose the same creation flags, with `plan-done` as its only wake event.

- **GIVEN** a caller provides the subscription flags and an explicit target
- **WHEN** it invokes the CLI or MCP tool
- **THEN** it receives the standard one-shot subscription receipt.

#### R7: Dashboard reads and editing
HTTP reads MUST expose the group and delivery event ID. The frontend MUST display the subscription's group and preserve its schedule on unrelated edits.

- **GIVEN** a subscription appears in Cron List
- **WHEN** the user opens it and saves a name change
- **THEN** the row describes the event and the edit sends no schedule.

### Documentation and evidence

#### R8: Subscription contract and verification
The docs MUST describe readiness, event format, retention, and delivery semantics. The throwaway rig MUST exercise the Cron List, terminal delivery, removal and Cron Log at both viewports.

- **GIVEN** an isolated demo rig with a registered subscription
- **WHEN** the spec writes a matching event
- **THEN** the terminal shows the payload and event line, Cron List removes the row, and Cron Log shows the outcome.

## Tasks

### Phase 2: Core Implementation

- [x] T001 Implement durable JSON event storage in `app/backend/internal/cron/events.go` and `app/backend/internal/cron/dir.go` with tests in `app/backend/internal/cron/events_test.go`. <!-- R1 -->
- [x] T002 Validate untimed one-shots in `app/backend/internal/cron/schema.go`, `app/backend/internal/cron/derive.go`, `app/backend/internal/tmux/session_facts.go` and `app/backend/internal/autopilot/queue.go`, with cron schema and derivation tests. <!-- R2 -->
- [x] T003 Add the completion report stage in `app/backend/internal/autopilot/plan_done.go`, `app/backend/internal/autopilot/step.go`, `app/backend/internal/autopilot/enginefile.go` and `app/backend/internal/autopilot/autopilot.go`, wire it in `app/backend/cmd/rk/operator_autopilot.go`, and cover the pass and CLI seam. <!-- R3 -->
- [x] T004 Extend receipt and event evaluation in `app/backend/internal/cron/once.go`, `app/backend/internal/cron/evaluate.go`, `app/backend/internal/cron/tick.go` and `app/backend/internal/cron/log.go` with evaluation and tick tests. <!-- R4 -->
- [x] T005 Render event text in `app/backend/internal/cron/deliver.go` and `app/backend/cmd/rk/cron_respawn_session.go` with delivery tests. <!-- R5 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Expose subscription flags in `app/backend/cmd/rk/cron.go`, `app/backend/cmd/rk/cron_add.go`, `app/backend/cmd/rk/cron_edit.go`, `app/backend/cmd/rk/cron_list.go`, and `app/backend/internal/mcp/policy.go` with CLI and MCP coverage. <!-- R6 -->
- [x] T007 Expose event metadata in `app/backend/api/cron.go` and `app/frontend/src/api/client.ts`, render the sentence in `app/frontend/src/lib/cron-schedule.ts`, keep the subscription schedule fixed in `app/frontend/src/components/cron-create-dialog.tsx`, and test HTTP reads and the dialog edit. <!-- R7 -->

### Phase 4: Documentation & Evidence

- [x] T008 Update `app/backend/cmd/rk/skill/cron.md`, `app/backend/cmd/rk/skill/operator.md`, `docs/site/skill/cron.md`, `docs/site/skill/operator.md`, `docs/specs/cron.md`, `docs/specs/mcp.md` and `docs/site/cron-schedule-kinds.md`. Extend `app/frontend/tests/demo/cron-once.demo.ts` and run the prescribed verification. <!-- R8 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Concurrent same-ID appends leave a single event and trimming retains the newest 200.
- [ ] A-002 R2: Only the approved schedule-and-wake combinations validate.
- [ ] A-003 R3: A writing pass publishes each completed group once per completion.
- [ ] A-004 R4: A matching event remains pending until a final receipt and is then swept.
- [ ] A-005 R5: Both delivery paths use the same fixed-format event text.
- [ ] A-006 R6: CLI and MCP create subscriptions and return usable receipts.
- [ ] A-007 R7: Read shapes and Cron List expose the group, and unrelated edits preserve the subscription.
- [ ] A-008 R8: Operator and cron documentation and recordings cover the event workflow.

### Behavioral Correctness

- [ ] A-009 R2: Existing timed one-shots and repeating agent-state wakes retain their validation and timing.
- [ ] A-010 R3: Dry run, status and ungrouped items publish no events.
- [ ] A-011 R4: A reschedule line does not spend an event subscription.
- [ ] A-012 R6: Clearing a subscription wake requires a replacement schedule.

### Scenario Coverage

- [ ] A-013 R3: Tests cover last-item completion, independent groups, group reuse, and PR head matching.
- [ ] A-014 R4: Tests cover old and unrelated events, mute, holds, pending respawn and absent delivery.
- [ ] A-015 R8: Desktop and mobile rig runs verify the visible delivery workflow and document the before behavior.

### Edge Cases & Error Handling

- [ ] A-016 R1: An unreadable file returns an error and a malformed line does not hide valid events.
- [ ] A-017 R3: A failed report preserves retry identity and leaves the completion record unwritten.
- [ ] A-018 R4: Unreadable event or delivery history suspends subscription delivery.
- [ ] A-019 R5: Empty and oversized PR lists follow the documented grammar.

### Code Quality

- [ ] A-020: Code follows the surrounding patterns and keeps functions focused.
- [ ] A-021: Validation, file transactions, and delivery reuse the existing helpers.
- [ ] A-022: The event kind uses a named type and parser.
- [ ] A-023: New state reaches disk before acknowledgment and survives a fresh process.
- [ ] A-024: Existing routes and SSE refresh cadence serve the updated read shapes.
- [ ] A-025: Added behavior has Go, frontend, and browser workflow coverage.

### Security

- [ ] A-026 R2: Subscriptions share the existing group-name validation and reserved prefix rule.
- [ ] A-027 R3: PR lookups use the existing argv-based execution and timeout path.

## Verification Notes

The desktop and mobile recordings are in `.demo/cron-once-before-*.webm`
and `.demo/cron-once-after-*.webm`. The before recordings use the branch's
G1 base, `4f6eaded`. The after scene writes an event into the throwaway rig
and verifies the Cron List row, shell submission, entry removal, and Cron
Log receipt. The Go harness exercises autopilot publication separately.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Lock the events path through a stable sibling lock file | A lock on the data inode would stop serializing writers after atomic trim replaces that inode. This follows the entry-file lock pattern. | S:75 R:85 A:95 D:95 |
| 2 | Confident | Select the lowest matching event timestamp and break ties in file order | The intake calls for the oldest event, and timestamps have second precision. | S:75 R:85 A:80 D:65 |
| 3 | Certain | Prune completed plan markers as part of the reporting pass | The pass already reads every queue group from disk and can remove obsolete keys in the same write. | S:90 R:90 A:90 D:90 |
| 4 | Confident | Show the stored subscription sentence in the dialog in place of schedule controls | The dialog cannot clear a wake trigger, so offering timed or repeating schedules would produce invalid requests. | S:70 R:80 A:85 D:65 |

4 assumptions (2 certain, 2 confident, 0 tentative).
