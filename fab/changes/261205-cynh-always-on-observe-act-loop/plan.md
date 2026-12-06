# Plan: Always-On Observe + Act Loop

**Change**: 261205-cynh-always-on-observe-act-loop
**Intake**: `intake.md`

## Requirements

### Run-kit: Server discovery and lifecycle

#### R1: Discover live managed sockets
The supervisor SHALL surface the names of live tmux sockets independently of control-mode attachment and signal when that set changes, including after the watched directory is moved or recreated. Discovery MUST exclude test sockets and respect the deployment's server allowlist. Managed classification MUST use tmux's existing managed-server predicate, probed against the live server, and detect adoption after a socket already exists.

- **GIVEN** a live managed server at daemon start or a new socket
- **WHEN** its socket is discovered
- **THEN** it becomes eligible for background observation even if control-mode attachment is unavailable.
- **AND GIVEN** a previously unmanaged socket, **WHEN** it is marked managed, **THEN** discovery adds it without requiring a subscriber.

#### R2: Maintain the poll set by server name
The poll set SHALL contain live managed servers and client-subscribed servers, keyed by server name as on `main`. A managed server SHALL remain after its last subscriber disconnects.

Always-on membership SHALL be owned by the membership watcher alone. The watcher admits a name when its socket exists and the managed probe against the live server succeeds. It removes a name when the socket is gone, or when the probe fails because the server is gone (a dead server cannot answer the probe). Any other probe error keeps the previous classification. A poll result MUST NOT add or remove always-on membership.

A unit reporting `tmux.IsServerGone` SHALL go through the existing folded dead-server reap: per-server hub state is cleared and subscribed clients receive the gone frame, exactly as on `main`. When the name is in the always-on set, the fold SHALL also request an immediate membership re-probe, so a dead managed server leaves the set promptly. A dead socket MUST NOT be polled at poll cadence beyond that re-probe; a stale socket file is re-probed only at the membership interval. A server that is alive at the re-probe stays in the set and is observed again from the cleared state.

When the watcher removes a name from the always-on set and no client is subscribed to it, the hub SHALL clear that name's per-server state through the same reap, so cached observations do not accumulate for servers that are gone.

The hub SHALL NOT track socket identities. Poll results, cached observations, operator requests, session-order writes and subscriptions are addressed by server name, as on `main`, and replacement isolation is unchanged from `main`.

- **GIVEN** a managed server with no clients
- **WHEN** a unit reports `tmux.IsServerGone`
- **THEN** the hub clears its per-server state, requests a membership re-probe, the name leaves the always-on set, and it is not polled again until the watcher re-admits it.
- **AND WHEN** a server later starts under the same name, **THEN** the watcher admits it on a socket-change signal or its next interval and observation resumes.
- **GIVEN** an unmanaged or test server, **WHEN** its last subscriber disconnects, **THEN** it leaves the poll set.
- **GIVEN** a poll that observed no server under a name
- **WHEN** a managed server starts under that name and is admitted before that poll's result is folded
- **THEN** the fold does not remove it from the always-on set, and it is observed on the next pass.
- **GIVEN** a live managed server
- **WHEN** the managed probe fails with an error that is not server-gone
- **THEN** it stays in the always-on set.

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
- Replacement isolation stronger than `main`. State is keyed by server name; a server replaced under the same name between observations may inherit the predecessor's cached state, queued operator requests and subscriptions, and a by-name subscription made before a server exists may receive its sessions when it starts. A detached delivery already in flight addresses its server by name. All of this is unchanged from `main`.

### Design Decisions

#### Track servers by name; the watcher owns membership
**Decision**: The hub keys all per-server state by server name, as on `main`, and holds no socket identity. The membership watcher alone decides the always-on set, using the managed probe against the live server as the liveness check. A gone poll result clears state through the existing reap and asks the watcher to re-probe; it never edits membership.
**Why**: Five review cycles on a socket-identity design each fixed the reported interleavings and surfaced new ones in the identity bookkeeping (state tagged before the identity was known, results validated against a stale owner, an inode reused by the filesystem). None of that bookkeeping is required by the intake, which asks for observation and trackers to run without viewers and for a dead server to be reaped and to return when its socket reappears. The watcher already probes every socket for its managed mark, and a dead server fails that probe, so membership needs no identity; and because poll results cannot edit membership, a stale result cannot drop a live managed server.
**Rejected**: Socket identities bound to poll results, caches and handlers (cycles 1–5: an unbounded set of stale-identity interleavings, for a guarantee `main` does not make). A gone-suppression set keyed by name (cannot tell a stale socket file from a restarted server; the probe can).
*Introduced by*: 261205-cynh-always-on-observe-act-loop (cycle 6, user decision to rebuild on names)

## Tasks

### Phase 1: Setup

- [x] T001 Surface live socket names and signal lifecycle changes in `app/backend/internal/tmuxctl/supervisor.go`, with no socket identities, keeping watch-directory recovery. Cover attachment failure, removal and directory replacement in `app/backend/internal/tmuxctl/supervisor_test.go`. <!-- R1 --> <!-- rework: cycle 6 — rebuild on names: drop identity records and `SocketIdentity` --> <!-- rework: names review 1 — on fsnotify overflow the inventory is not reconciled from disk and waiters are not signalled (supervisor.go:269, :327) --> <!-- rework: names review 2 — overflow recovery does not restore the watch when the directory was replaced and the rename notification was lost (supervisor.go:305); a repeated Create for a known socket is treated as a change and triggers a probe (supervisor.go:204); redundant live[name] condition (supervisor.go:191) -->

### Phase 2: Core Implementation

- [x] T002 Keep name-keyed always-on membership owned by the watcher in `app/backend/api/sse_membership.go`, with the managed probe as the liveness check (server-gone removes, other errors keep) and a re-probe request from the gone fold in `app/backend/api/sse.go`. Remove all socket-identity bookkeeping from the hub. Test admission, removal on gone, re-admission, the stale-gone-result case and the transient-probe-error case in `app/backend/api/sse_membership_test.go`. <!-- R2 --> <!-- rework: cycle 6 — rebuild on names --> <!-- rework: names review 1 — any inventory change discards a completed classification (sse_membership.go:38); every change signal re-probes every name including dead sockets (sse_membership.go:34); cached state is kept for names the watcher removed (sse_membership.go:94) --> <!-- rework: names review 2 — a viewer arriving after the watcher removed a name discards the pending reap, so the state survives once the viewer leaves (sse.go:2073) -->
- [x] T003 Start the hub independently of subscriptions, preserve scoped observe/act cadence, and park empty waits in `app/backend/api/sse.go` and `app/backend/api/router.go`. Update lifecycle assertions in `app/backend/api/sse_test.go` and test the headless trackers and cadence in `app/backend/api/sse_membership_test.go`. <!-- R3 --> <!-- rework: review cycle 1 — safety-tick work dropped when no slot is free (sse.go:2055, should-fix) --> <!-- rework: names review 1 — operatorQueue.advance runs under h.mu (sse.go:2213); on origin/main the trackers run outside the hub lock -->
- [x] T004 Keep headless sessions replay current and gate preview and session-order work in `app/backend/api/sse.go`. Test in `app/backend/api/sse_membership_test.go` and preserve subscribe-ack coverage in `app/backend/api/state_ws_test.go`. <!-- R4 --> <!-- rework: review cycle 1 — subscribe ack can follow a gone frame and acknowledge a removed subscription as live (sse.go:647) --> <!-- rework: cycle 6 — rebuild on names: subscribe, replay and ack no longer consult retiring or suppressed sockets; keep the ack-ordering invariant --> <!-- rework: names review 1 — the first viewer of a headlessly observed server waits up to the safety interval for its saved session order (sse.go:656) --> <!-- rework: names review 2 — first-viewer order reads are unbounded across servers (sse.go:1213) -->

### Phase 3: Integration & Edge Cases

- [x] T005 Wire membership and the dev opt-in in `app/backend/api/router.go`, `app/backend/api/servers.go`, `app/backend/api/tmuxctl_bridge.go`, and `app/backend/cmd/rk/serve.go`. Test the startup gate in `app/backend/cmd/rk/serve_test.go` and run the apply verification. <!-- R5 --> <!-- rework: cycle 6 — rebuild on names: remove identity lookups from the operator-request and session-order handlers and from the wiring -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Managed classification follows live socket discovery, including servers without a control-mode client and servers adopted after startup. <!-- review: TestSupervisorOverflowRearmsCurrentSocketDirectory recovered the socket already in the replacement directory and received a later native Create, including when the rename event was dropped. Discovery without a control-mode client and adoption after startup also passed. -->
- [x] A-002 R2: Managed servers remain in the poll set after disconnect, and client-only servers leave when unsubscribed. <!-- review: TestSSEManagedCadenceUnaffectedByViewers and TestSSEHubClientOnlyServerLeavesPollSet passed. -->
- [x] A-003 R3: The hub starts with serve and advances all three trackers headlessly. <!-- review: NewRouterAndServer starts poll(ctx) before the detector. TestSSEHeadlessManagedTrackersAdvance passed for all three trackers. FetchLiveSessions calls enrichWindowPR for headless observations. -->
- [x] A-004 R4: Sessions replay is current and preview and order work require a subscribed viewer. <!-- review: Headless replay, preview gating and first-viewer order delivery passed. With twelve first subscriptions, six order reads ran concurrently. An unrelated headless session refresh completed while all six reads were blocked. -->
- [x] A-005 R5: Release builds enable background membership and dev builds require explicit opt-in. <!-- review: TestManagedPollingEnabled passed for release, ordinary dev, and explicitly enabled dev builds. The gate controls the serve-time WatchManagedSockets call. -->

### Behavioral Correctness

- [x] A-006 R3: An empty poll set parks and viewer churn over the same managed server leaves dispatch cadence unchanged. <!-- review: TestSSEEmptyPollSetParks and TestSSEManagedCadenceUnaffectedByViewers passed. -->
- [x] A-007 R4: The subscribe ack and any intervening sessions frames retain their ordering invariant. <!-- review: TestStateWS_SubscribeAckNotStaleUnderPollInterleave and TestStateWS_SubscribeAckOrderedWithReap passed under the race detector. -->

### Scenario Coverage

- [x] A-008 R3: A zero-client test covers a sustained-waiting push, a busy-to-idle auto-name candidate, and queue drain on an idle operator. <!-- review: TestSSEHeadlessManagedTrackersAdvance checked the push, auto-name target, and queue delivery with zero prior subscribers. -->
- [x] A-009 R1: Discovery tests cover startup, runtime socket changes, and promotion of an already live server. <!-- review: Discovery tests cover startup, adoption, unrelated socket churn and directory replacement. The overflow test checks a later socket creation with the replacement directory already present or still missing at the time of overflow. -->

### Edge Cases & Error Handling

- [x] A-010 R2: A gone fetch clears per-server hub state through the folded reap and requests a membership re-probe. A dead managed server leaves the always-on set and is not polled at poll cadence beyond that re-probe; a server that later starts under the same name is admitted by the watcher. A stale gone result never removes always-on membership, and a non-gone probe error keeps the previous classification. <!-- review: A repeated Create for a known socket leaves the inventory notification and probe flag untouched. A Create after an observed removal signals a fresh probe. The kqueue event sequence was replayed on Linux. Tests for stale-file probe cadence, gone folding, readmission and transient probe errors passed. -->
- [x] A-011 R3: Failed and in-flight units preserve tracker episodes until a successful observation or confirmed reap. <!-- review: TestSSEHubRetainScopingUnderFanOut and TestSSEPollClaimHeldThroughFold passed under the race detector. -->
- [x] A-017 R2: When the watcher removes a name with no subscribed client, that name's cached observations and replay payloads are cleared. <!-- review: TestSSEManagedDepartureReapSurvivesViewerChurn verified the fetch cache, sessions replay and saved order across eight sequences. Cleanup runs after the last viewer leaves and the pending poll folds, in either order. Readmission cancels pending cleanup. -->

### Security

- [x] A-012 R1: Socket candidates meet the server-name and allowlist checks before a managed-option probe reaches tmux. <!-- review: probeManagedServer checks the test prefix, ValidateServerName, and ServerAllowed before calling the managed-option probe. TestSSEManagedSocketDiscovery passed under the race detector. -->

### Code Quality

- [x] A-013: Hub changes follow neighboring Go and lock-order conventions and reuse the supervisor and existing tmux APIs. <!-- review: pollServerUnit releases h.mu after attaching PR status and before advancing the three trackers. TestSSEQueueExpiryLogDoesNotHoldHubLock passed ten times under the race detector. -->
- [x] A-014: New work uses explicit contexts, bounded existing tmux calls, and focused Go tests alongside the implementation. <!-- review: The watcher and poll loop receive the daemon context. First-viewer order reads have a two-second deadline and six dedicated slots. All four new regression tests passed ten times under the race detector. The only test name removed from the merge base covered the superseded stop-on-disconnect rule. All 58 other test names missing relative to origin/main are in files changed upstream and untouched by this branch. -->
- [x] A-015: Membership and replay state rebuild from live tmux. No storage or public route is introduced. <!-- review: SocketInventory, the live managed-option probe, and FetchLiveSessions repopulate process-memory state. -->
- [x] A-016: Code comments describe lifecycle and concurrency invariants. <!-- review: The comments describe watcher ownership, claim lifetime through folding, empty waits, and replay ordering. The existing memory pages on SSE poll-set lifecycle and PR tracking still describe client-driven membership. The intake lists them for hydration. -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Track servers by name; the membership watcher's managed probe is the liveness check and the only writer of always-on membership | Matches `main`'s state model; five review cycles showed socket-identity bookkeeping to be the source of every late finding. User decision. | S:90 R:70 A:80 D:80 |
| 2 | Confident | Recheck managed marks on the long safety interval while socket candidates exist | An external option write can be silent in control mode. API adoption can request an immediate recheck. | S:65 R:80 A:85 D:70 |
| 3 | Confident | Update sessions replay during headless observation | Reuses the existing snapshot and ack ordering. Viewer-specific rendering and tmux captures can remain gated. | S:65 R:90 A:85 D:65 |
| 4 | Confident | Use `RK_DEV_ALWAYS_ON=1` as a serve-time escape | Keeps development rigs isolated by default with an explicit local opt-in. | S:70 R:85 A:85 D:65 |
| 5 | Certain | Keep tracker state in process memory and retain current host-global slots | The intake preserves tracker restart semantics and allows the existing global tick behavior to continue. | S:90 R:85 A:90 D:90 |

5 assumptions (1 certain, 4 confident, 0 tentative).

## Deletion Candidates

- `app/backend/api/router.go:278` — Production now initializes the hub before starting the detector or serving requests. The separate atomic `sseHubRef` can be removed if `wakeAllSSE` uses the existing `sync.Once` initializer for test routers that still create their hub lazily.
