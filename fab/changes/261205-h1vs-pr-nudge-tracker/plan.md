# Plan: PR Nudge Tracker

**Change**: 261205-h1vs-pr-nudge-tracker  
**Intake**: [intake.md](intake.md)

## Requirements

### PR status: Authoritative tracker inputs

#### R1: Viewer batch projection

The existing viewer batch MUST request mergeability and carry it and the head OID to the hub's PR join. The join MUST reset both on a miss and exclude them from sessions JSON. Seeded status MUST remain displayable without being sufficient to nudge.

- **GIVEN** a seeded red PR and a subsequent live batch for it
- **WHEN** the hub joins each snapshot to its window
- **THEN** only the live batch supplies the head OID and mergeability needed for nudges.

### Tmux: Window options

#### R2: Opt-out and durable storage

The tmux window options MUST expose a per-window opt-out (exact value `off`) and a single-line state stamp for the PR and each kind. Both MUST follow the layout capture and restore path for window options. Malformed or different-PR stamps MUST be treated as absent, and the tracker MUST clear the stamp when the PR is no longer open.

- **GIVEN** an opt-out and a stamp on a window with a layout snapshot
- **WHEN** the layout is restored
- **THEN** both options can be recovered from tmux.

### PR nudges: Decision and delivery

#### R3: Eligibility, ownership and rounds

The tracker MUST use open viewer PRs with a head OID, a live agent pane, and nudging enabled, including drafts and excluding operator windows. Per server, the eligible fab-bound window wins, then the lowest numeric window ID breaks ties. On an exactly idle owner, the tracker MUST consider failing CI and conflicting mergeability at the current head. A durable stamp suppresses repeat nudges of the same kind and head. A pass or mergeable result resets that kind's consecutive round count, and a different PR starts new counts.

- **GIVEN** an eligible owner that is waiting while a PR has failing checks
- **WHEN** it becomes idle after a push
- **THEN** any nudge reflects the condition and head observed on the idle tick.
- **GIVEN** a red PR that has already been nudged at its current head
- **WHEN** a fresh daemon reads the window's stamp
- **THEN** it suppresses the repeat.

#### R4: Submission, retry and escalation

The detached delivery MUST re-fetch the window, require a resolvable idle agent, submit the intake's facts-only text using the shared engine, and persist the stamp after verified submission. On the third delivered round the tracker MUST stop further nudges of that kind and record a single cap notification. A failed delivery MUST leave no delivery stamp, retry no earlier than 60 seconds later, and stop after three attempts for that kind and head with one best-effort notification. Notifications MUST use the waiting-push paths and the window deep link.

- **GIVEN** an idle window selected on a tick that becomes busy before submission
- **WHEN** the detached delivery re-fetches it
- **THEN** no text is typed and the failure enters the retry policy.
- **GIVEN** a newly delivered third consecutive nudge
- **WHEN** its cap marker is persisted
- **THEN** the user gets the cap notification and a restart can recover the marker.

### Daemon: Live wiring

#### R5: Hub lifecycle and setting

The tracker MUST advance and retain outside the hub lock on successful observations and server retirement. The default-on `pr_nudge` setting MUST be live through the existing settings API. Dev startup and live setting writes MUST honor `RK_DEV_ALWAYS_ON=1` as the actuation gate.

- **GIVEN** a dev build without the opt-in
- **WHEN** the setting is on at startup or set on through the API
- **THEN** the daemon has no wired PR-nudge tracker.

### Operator: First responder

#### R6: Brief defers to the current stamp

The brief MUST tell the operator to inspect the authoring window's `rk tab show -L <server> @N --json` options before a CI or conflict fix send. It MUST defer and note the daemon's nudge when the stamp matches the PR, kind and head and the cap is below three. The existing fix, recovery and escalation rules apply for a missing or nonmatching stamp, reached cap, or dead pane.

- **GIVEN** a live authoring pane and a current, below-cap CI stamp
- **WHEN** the operator considers a red-check fix request
- **THEN** the brief directs it to note the daemon's nudge and leave the item.

### Non-Goals

- Review requests, comments, and branches that are merely behind.
- Frontend, settings-dialog or CLI changes, new durable files, or operator ledger and judgment changes.
- Exactly-once behavior across the verified submission and stamp write, or a guarantee about GitHub's ETag update time on a base-branch move.

## Tasks

### Phase 1: Setup

- [x] T001 Project live PR inputs and test batch, seed, and client-payload behavior in `app/backend/internal/prstatus/prstatus.go`, `app/backend/internal/prstatus/prstatus_test.go`, `app/backend/internal/prstatus/prstatus_disk_test.go`, `app/backend/internal/tmux/tmux.go`, `app/backend/api/sse.go`, and `app/backend/api/pr_status_test.go`. <!-- R1 -->
- [x] T002 Add tmux options, window parsing, and snapshot round-trip in `app/backend/internal/tmux/tmux.go`, `app/backend/internal/tmux/inventory_test.go`, `app/backend/internal/tmux/layout.go`, `app/backend/internal/snapshot/snapshot.go`, `app/backend/internal/snapshot/restore.go`, and `app/backend/internal/snapshot/window_agent_preset_test.go`. <!-- R2 -->

### Phase 2: Core Implementation

- [x] T003 Implement and test eligibility, owner selection, stamp handling, and the delivery retry and notification decisions in `app/backend/api/pr_nudge.go` and `app/backend/api/pr_nudge_test.go`. <!-- R3 -->
- [x] T004 Implement and test fresh agent resolution, verified submission, and persistence in `app/backend/api/pr_nudge.go`, `app/backend/api/pr_nudge_test.go`, `app/backend/api/send.go`, `app/backend/api/router.go`, and `app/backend/api/sessions_test.go`, including submission to a real isolated tmux pane. <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Wire poll, retirement, notifications, setting and dev gate in `app/backend/api/sse.go`, `app/backend/api/router.go`, `app/backend/api/settings.go`, `app/backend/api/pr_nudge_test.go`, `app/backend/api/router_test.go`, `app/backend/api/settings_test.go`, `app/backend/api/sse_membership_test.go`, `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/settings_test.go`, `app/backend/internal/settings/registry_test.go`, `app/backend/cmd/rk/serve.go`, and `app/backend/cmd/rk/serve_test.go`. <!-- R5 -->
- [x] T006 Update and test the operator brief in `app/backend/internal/operator/brief_rules.md`, `app/backend/internal/operator/brief_test.go`, and `app/backend/internal/operator/testdata/brief_golden.md`. <!-- R6 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Live viewer PR status carries head and mergeability to the hub while seed and session JSON behavior are preserved.
- [ ] A-002 R2: The window options parse and round-trip through the layout snapshot path.
- [ ] A-003 R3: The tracker selects one eligible owner per server and evaluates both conditions at the current head.
- [ ] A-004 R4: The shared engine submits facts-only messages to the resolved idle agent, then stamps the result.
- [ ] A-005 R5: The live setting and dev gate control the tracker at the hub poll and retirement paths.
- [ ] A-006 R6: The operator brief defers current below-cap nudges and preserves its fallback behavior.

### Behavioral Correctness

- [ ] A-007 R3: Recovery resets the consecutive count per kind while a stamped head remains covered.
- [ ] A-008 R4: Round-cap notification is durable and delivery failure notification is bounded by the retry limit.

### Scenario Coverage

- [ ] A-009 R3: Tests cover first red sight, held-to-idle changes, stale heads, owner departures and restart from a stamp.
- [ ] A-010 R4: A real pane on an isolated tmux test server receives a submitted message followed by the durable stamp.
- [ ] A-011 R5: Tests cover live off/on and the dev opt-in.

### Edge Cases & Error Handling

- [ ] A-012 R1: Unknown mergeability and absent or seeded collector data do not initiate nudges for those conditions.
- [ ] A-013 R2: Malformed and different-PR stamps are ignored and a known terminal PR is cleared.
- [ ] A-014 R4: Busy rechecks, unverified submissions and cooldown boundaries are exercised.

### Code Quality

- [ ] A-015: Tracker structure follows neighboring trackers and keeps decision work outside the hub lock.
- [ ] A-016: Delivery, notifications, and window options reuse existing helpers.
- [ ] A-017: State is durable in tmux and reconciles with each fresh observation.
- [ ] A-018: Retry and cap constants are named, and the new closed sets have typed values and parsing.
- [ ] A-019: Bounded tmux calls use the existing subprocess wrappers with argument slices.
- [ ] A-020: Focused tests and the dispatch verification commands cover the backend behavior.

### Security

- [ ] A-021 R4: The current pane and exact idle state are validated before typing, and the message passes through the existing sanitization and submission engine.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Leave the new tracker fields out of the disk seed | The DTO already selects its fields explicitly and the viewer index still retains its own head OID. | S:75 R:90 A:92 D:86 |
| 2 | Confident | Store a compact JSON stamp with `pr` and a `kinds` object keyed by `ci` and `conflict` | It is single-line, easy to inspect from `rk tab show`, and keeps both kinds in one tmux option. | S:60 R:85 A:85 D:75 |
| 3 | Confident | Preserve the last delivered head when resetting the rounds on recovery | This preserves same-head dedupe when an existing check is rerun and turns red again. | S:70 R:85 A:85 D:70 |
| 4 | Confident | Leave a stamp alone on an observation with no PR URL or an inconclusive PR state | An unknown association is not a confirmed closure. A different known PR or a terminal state can invalidate the stamp. | S:65 R:85 A:85 D:70 |
| 5 | Confident | Serialize actions per window and allow the next idle observation to consider the second kind | A second injection should get its own idle check and use the current stamp. | S:65 R:85 A:85 D:75 |
| 6 | Confident | Keep `pr_nudge` out of UI metadata with the registry's `ui: false` convention | Existing config/API-only keys use that flag. | S:70 R:85 A:85 D:75 |
| 7 | Confident | Break fab-to-fab ties by numeric ID | The same tie-breaker makes ownership deterministic when more than one candidate is fab-bound. | S:68 R:85 A:85 D:75 |
| 8 | Confident | Record the cap notification marker before dispatching the notification | A durable marker avoids repeat notifications on restart. Push fan-out already uses best-effort delivery. | S:65 R:85 A:85 D:75 |
| 9 | Confident | A new owner uses its own window stamp | The intake keeps stamps on windows and recomputes the owner from the current server snapshot. | S:70 R:85 A:85 D:70 |

9 assumptions (1 certain, 8 confident, 0 tentative).
