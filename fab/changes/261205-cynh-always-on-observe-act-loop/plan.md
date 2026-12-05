# Plan: Always-On Observe + Act Loop

**Change**: 261205-cynh-always-on-observe-act-loop
**Intake**: `intake.md`

## Requirements

### Run-kit: Server discovery and lifecycle

#### R1: Discover live managed sockets
The supervisor SHALL surface live socket identities independently of control-mode attachment. Discovery MUST exclude test sockets and respect the deployment's server allowlist. Managed classification MUST use tmux's existing managed-server predicate and detect adoption after a socket already exists.

- **GIVEN** a live managed server at daemon start or a new socket
- **WHEN** its socket is discovered
- **THEN** it becomes eligible for background observation even if control-mode attachment is unavailable.
- **AND GIVEN** a previously unmanaged socket, **WHEN** it is marked managed, **THEN** discovery adds it without requiring a subscriber.

#### R2: Maintain the poll set and reap retired sockets
The poll set SHALL contain live managed sockets and client-subscribed servers. A managed socket SHALL remain after its last subscriber disconnects. Dead-server detection and socket removal MUST use the folded reap path. A dead incarnation MUST stay suppressed until the socket returns, and a replacement MUST start with clean state.

- **GIVEN** a managed server with no clients
- **WHEN** a unit reports `tmux.IsServerGone` or its socket disappears
- **THEN** the hub drops its cached and tracker state and stops polling that incarnation.
- **AND WHEN** a new socket with the same name is discovered, **THEN** observation resumes against the replacement.
- **GIVEN** an unmanaged or test server, **WHEN** its last subscriber disconnects, **THEN** it leaves the poll set.

### Run-kit: Observe, act, and publish

#### R3: Run observations and trackers independently of viewers
The hub SHALL start polling on daemon startup and stop with the daemon context. It SHALL park without a safety timer when the poll set is empty. Policy for safety timers, event debounce, explicit wakes, and dispatch MUST depend on the poll set and observation signals. Units MUST remain bounded and single-flight per server, run fetches outside the hub lock, and fold results before scoped tracker retention.

- **GIVEN** a managed server and equivalent tmux notification and timer inputs
- **WHEN** a viewer connects or disconnects without changing poll-set membership
- **THEN** the server retains the same observe and act cadence.
- **AND** session fetch registers PRs and the waiting-push, auto-name, and operator-queue trackers advance with zero prior viewers.

#### R4: Publish to connected viewers
Sessions and host-global frames SHALL use the existing subscriber routing. Session replay MUST reflect the latest observation, including state observed while headless. Preview capture MUST remain bounded to expanded sessions, and session-order bootstrap SHALL run only for a server with a subscriber.

- **GIVEN** a managed server whose sessions change while no viewer is connected
- **WHEN** a viewer subscribes
- **THEN** it receives the latest observed sessions in replay and the ack preserves the snapshot-ordering invariant.
- **AND** headless observations perform no pane preview capture or session-order bootstrap.

### Run-kit: Development isolation

#### R5: Gate development background membership
`rk serve` SHALL leave managed-socket membership unwired for a dev build by default. Setting `RK_DEV_ALWAYS_ON=1` SHALL opt in at startup. Release builds SHALL enable background membership.

- **GIVEN** a dev build sharing a socket directory with the installed daemon
- **WHEN** it starts without the opt-in
- **THEN** only subscribed servers enter its poll set.

### Non-Goals

- PR nudge tracker and PR query `mergeable` field.
- Durable tracker state and changes to the tracker decision rules.

## Tasks

### Phase 1: Setup

- [x] T001 Track socket identities and signal lifecycle changes in `app/backend/internal/tmuxctl/supervisor.go` and cover attachment failure and socket replacement in `app/backend/internal/tmuxctl/supervisor_test.go`. <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Reconcile managed membership and retired sockets with the folded reap path in `app/backend/api/sse.go` and `app/backend/api/sse_membership.go`. Test classification, removal, dead-incarnation suppression, and replacement in `app/backend/api/sse_membership_test.go`. <!-- R2 -->
- [x] T003 Start the hub independently of subscriptions, preserve scoped observe/act cadence, and park empty waits in `app/backend/api/sse.go` and `app/backend/api/router.go`. Update lifecycle assertions in `app/backend/api/sse_test.go` and test the headless trackers and cadence in `app/backend/api/sse_membership_test.go`. <!-- R3 -->
- [x] T004 Keep headless sessions replay current and gate preview and session-order work in `app/backend/api/sse.go`. Test in `app/backend/api/sse_membership_test.go` and preserve subscribe-ack coverage in `app/backend/api/state_ws_test.go`. <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Wire membership and the dev opt-in in `app/backend/api/router.go`, `app/backend/api/servers.go`, `app/backend/api/tmuxctl_bridge.go`, and `app/backend/cmd/rk/serve.go`. Test the startup gate in `app/backend/cmd/rk/serve_test.go` and run the apply verification. <!-- R5 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: Managed classification follows live socket discovery, including servers without a control-mode client and servers adopted after startup.
- [ ] A-002 R2: Managed servers remain in the poll set after disconnect, and client-only servers leave when unsubscribed.
- [ ] A-003 R3: The hub starts with serve and advances all three trackers headlessly.
- [ ] A-004 R4: Sessions replay is current and preview and order work require a subscribed viewer.
- [ ] A-005 R5: Release builds enable background membership and dev builds require explicit opt-in.

### Behavioral Correctness

- [ ] A-006 R3: An empty poll set parks and viewer churn over the same managed server leaves dispatch cadence unchanged.
- [ ] A-007 R4: The subscribe ack and any intervening sessions frames retain their ordering invariant.

### Scenario Coverage

- [ ] A-008 R3: A zero-client test covers a sustained-waiting push, a busy-to-idle auto-name candidate, and queue drain on an idle operator.
- [ ] A-009 R1: Discovery tests cover startup, runtime socket changes, and promotion of an already live server.

### Edge Cases & Error Handling

- [ ] A-010 R2: Fetch-gone and socket removal reap one incarnation, and a same-name replacement can be observed with clean state.
- [ ] A-011 R3: Failed and in-flight units preserve tracker episodes until a successful observation or confirmed reap.

### Security

- [ ] A-012 R1: Socket candidates meet the server-name and allowlist checks before a managed-option probe reaches tmux.

### Code Quality

- [ ] A-013: Hub changes follow neighboring Go and lock-order conventions and reuse the supervisor and existing tmux APIs.
- [ ] A-014: New work uses explicit contexts, bounded existing tmux calls, and focused Go tests alongside the implementation.
- [ ] A-015: Membership and replay state rebuild from live tmux. No storage or public route is introduced.
- [ ] A-016: Code comments describe lifecycle and concurrency invariants.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Use supervisor socket identities and a separate managed-membership watcher | Socket identity survives unrelated control-mode reconnects and bounds dead-socket suppression to one incarnation. | S:70 R:75 A:80 D:70 |
| 2 | Confident | Recheck managed marks on the long safety interval while socket candidates exist | An external option write can be silent in control mode. API adoption can request an immediate recheck. | S:65 R:80 A:85 D:70 |
| 3 | Confident | Update sessions replay during headless observation | Reuses the existing snapshot and ack ordering. Viewer-specific rendering and tmux captures can remain gated. | S:65 R:90 A:85 D:65 |
| 4 | Confident | Use `RK_DEV_ALWAYS_ON=1` as a serve-time escape | Keeps development rigs isolated by default with an explicit local opt-in. | S:70 R:85 A:85 D:65 |
| 5 | Certain | Keep tracker state in process memory and retain current host-global slots | The intake preserves tracker restart semantics and allows the existing global tick behavior to continue. | S:90 R:85 A:90 D:90 |

5 assumptions (1 certain, 4 confident, 0 tentative).
