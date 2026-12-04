# Plan: Coordinator launcher, grants and deputy shifts

**Change**: 261204-j9h0-coordinator-runtime
**Intake**: [intake.md](intake.md)

## Requirements

### Coordinator runtime

#### R1: Singleton launcher
The CLI MUST serialize lookup and creation on the addressed tmux server, preserve an existing seat and prime a fresh fab project before kickoff. Given concurrent invocations, when both launch, then one role-marked coordinator exists alongside the operator.

#### R2: Host authority
The executor MUST establish host and caller identities, reject shared principals and protect its private stores. Given an unsafe path or unbound caller, when an action is submitted, then it fails before any write.

#### R3: Exact grants
Only the owner MAY issue and permanently revoke bounded grants. Given a mismatched field, elapsed UTC deadline, uncertain clock or exhausted limit, when an assignment is requested or retried, then the executor refuses it.

#### R4: Deputy shift and assignment
A transfer MUST fence the former dispatcher, bind an exact generation, journal one private assignment per operation and accept an exact acknowledgment from its intended worker. Given a restart or concurrent retry, when the dispatcher reads or retries the operation, then the same private evidence is recovered. Handback, cancellation, expiry and revocation fence further assignments.

#### R5: Reminder and gates
The runtime SHALL consult the existing project machine and deputy feature declaration and reconcile a daemon-local coordinator reminder. Given a failed cron write or cleanup, when the owner reconciles, then persisted shift evidence and independent expiry preserve one dispatcher. Ask and all six default-off switches retain their defaults.

#### R6: Operating instructions
The shipped reference MUST describe trust provisioning, requests, recovery, permitted effects and remaining capability gates. Given the installed topics, when a user follows the local workflow, then they can issue, transfer, assign, acknowledge and hand back without any worker pane supplying authority.

#### R7: Scoped smart and auto decisions
A separate owner opt-in MUST bind reversible priority decisions to one assignment and approved configuration. Timed defaults require an eligible fallback, deadline, monotonic timeout, live authority and explicit night policy. Owner reversal and temporary mode expiry MUST preserve the decision history.

## Tasks

### Core and integration

- [x] T001 Specify runtime guarantees and scope in docs/specs/coordinator.md. <!-- R1 -->
- [x] T002 Implement and test server-scoped launch in app/backend/cmd/rk/coordinator.go and app/backend/cmd/rk/coordinator_test.go. <!-- R1 --> <!-- rework: preserve exact socket identity -->
- [x] T003 Bind OS identity, deployment and storage in app/backend/internal/coordinator/host.go and app/backend/internal/coordinator/store.go. <!-- R2 -->
- [x] T004 Implement exact issuance and revocation in app/backend/internal/coordinator/runtime.go. <!-- R3 -->
- [x] T005 Implement fenced transfer, assignment, acknowledgment and recovery in app/backend/internal/coordinator/runtime.go and app/backend/internal/coordinator/runtime_test.go. <!-- R4 -->
- [x] T006 Reconcile project feature gates and cron in app/backend/internal/coordinator/reminder.go and expose the bounded executor in app/backend/cmd/rk/coordinator.go. <!-- R5 --> <!-- rework: serialize reminder and ordinary cron mutations -->
- [x] T007 Document deployment, operating steps and effective gates in docs/site/skill/coordinator-config.md and docs/site/skill/coordinator.md and their embedded copies. <!-- R6 -->

- [x] T008 Implement and test private scheduling decisions, capability discovery, elapsed timing and the installed decision reference. <!-- R7 --> <!-- rework: report only currently executable timed defaults -->

## Acceptance

### Functional completeness

- [x] A-001 R1: Concurrent launch yields one marked seat, context precedes role startup, and repeated launch sends no kickoff. <!-- Review: Concurrent named-seat launches and deduplication passed. The launcher refuses a custom same-name socket before lookup or creation when it identifies another inode. -->
- [x] A-002 R2: The executor rejects untrusted deployments, unsafe stores and principals sharing authority or worker identities. <!-- Review: Checked distinct non-root UIDs, sudo-bound entry, protected ancestry, and single-link private streams. Real Linux deployment evidence covers refusal with an unsynchronized clock. -->
- [x] A-003 R3: An owner-issued grant has immutable scope, terminal revocation and live clock and usage checks at the effect. <!-- Review: Exact grant scope, terminal revocation and live checks passed. Reducing events retain trusted UTC on unsynchronized clocks, allowing fresh valid grants after recovery. -->
- [x] A-004 R4: Exact retries and acknowledgments survive restart and each shift has one generation-fenced dispatcher. <!-- Review: The process-shared directory lock, journal replay, generation changes and exact worker acceptance passed scoped race tests. -->
- [x] A-005 R5: The owner can reconcile a missed reminder, expired or cancelled shift with private status; project machine declarations and the deputy switch narrow the deployment. <!-- Review: Cron reminder creation, cleanup and ordinary cron updates share an entry transaction. A same-shift reminder with an edited deadline survives refusal. -->
- [x] A-006 R6: Installed and site topics support the full bounded workflow and preserve archive, seat and disclosure rules. <!-- Review: Embedded and site instructions cover provisioning and the complete request sequence, archive access, seat protections and pane disclosure. -->

### Security and edge cases

- [x] A-007 R3: A worker cannot mint authority, execute arbitrary commands, publish results or broaden scope. <!-- Review: Caller gating, fixed verb parsing and worker-bound acknowledgment expose only the documented private effects. -->
- [x] A-008 R4: Stale, mismatched and concurrent operations fail closed, including retries after authority expires. <!-- Review: Changed bounds, stale generations, repeated assignments and acknowledgments after expiration are refused by the scoped race tests. -->

### Code quality

- [x] A-009: Small readable Go functions compose existing CLI, tmux, cron and filesystem primitives. <!-- Review: Launcher and executor compose the existing tmux, cron, configuration and file primitives. The time-validation defects are tracked against R3 and R7. -->
- [x] A-010: Subprocesses use bounded contexts and argument slices through the existing tmux abstraction. <!-- Review: Subprocesses use bounded contexts and argv. Interactive kickoff requires the named address to identify the socket used for setup. -->
- [x] A-011: New closed sets have validated names and no new database, routes or client polling. <!-- Review: New decision modes and priority choices have named Go types and closed-set validation. The change adds no routes, database or polling. -->
- [x] A-012: Synthetic tests cover changed behavior and durable-before-ack restart semantics. <!-- Review: Synthetic concurrent transfers, assignment retries, restart replay, worker acknowledgments and failed reminder reconciliation passed. -->

- [x] A-013 R7: Private priority and reversal change the live queue ordering under the authenticated grant. Owner-only modes restore the configured default at expiry. An auto fallback requires both clocks, the same boot and unchanged approved policy. <!-- Review: Verified private ordering and undo, expiry and night policy. Unopened decisions report smart even with sufficient time to wait. Only an existing question that can default immediately under both clocks, the original boot and a live grant advertises auto. -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Bind distinct local OS principals through an administrator-installed fixed sudo command. | The request requires authenticated action-time identity without a new service. | S:85 R:62 A:80 D:65 |
| 2 | Certain | The permitted work effect is a private revision-bound assignment to one seat plus its worker acknowledgment. | This supplies a concrete dispatch operation without admitting an arbitrary command or publication. | S:90 R:85 A:90 D:80 |
| 3 | Confident | Gate unattended execution on Linux kernel clock synchronization. | An unresolved clock must park effects; other hosts retain the attended launcher. | S:78 R:78 A:80 D:65 |

## Deletion Candidates

- None. The new coordinator and the existing operator have distinct responsibilities.
