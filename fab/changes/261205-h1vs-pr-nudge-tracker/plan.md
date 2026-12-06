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

The tracker delivers through the daemon's **existing agent send path, unchanged**: it resolves the window's agent pane and calls the same injection the window-send route and `rk mux send` use (`injectIntoPane` with submit on). The detached delivery MUST re-fetch the window and require a resolvable agent pane in the `idle` state before calling it, and MUST treat that path's result as authoritative: on success it persists the stamp; on an error it writes no delivery stamp, retries no earlier than 60 seconds later, and stops after three attempts for that kind and head with one best-effort notification. On the third delivered round the tracker MUST stop further nudges of that kind and record a single cap notification. Notifications MUST use the waiting-push paths and the window deep link.

This change SHALL NOT modify the delivery mechanism. `internal/inject`, `internal/promptscan`, `cmd/rk/mux_send.go` and the existing `injectIntoPane` are unchanged relative to the base branch.

**Message text.** One short line, plain string composition, sanitized like any other send:

- CI: ``HexoKit PR watch: CI is failing on PR #<number> at <sha7> (`gh pr checks <number>`).``
- Conflict: `HexoKit PR watch: PR #<number> has merge conflicts with its base branch at <sha7>.`

**Reconcile first.** Every delivery attempt first reconciles the durable stamp with the fresh observation (recoveries of either kind, and any delivery that succeeded but is not yet stamped) with one conditional write, and only then decides whether to send. There is one function that computes and writes the stamp.

- **GIVEN** an idle window selected on a tick that becomes busy before submission
- **WHEN** the detached delivery re-fetches it
- **THEN** nothing is sent and the next tick decides again.
- **GIVEN** the existing send path returns an error
- **WHEN** the attempt ends
- **THEN** no delivery stamp is written and the retry policy applies.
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

- Any change to the delivery mechanism. How the existing send path behaves when the agent's input holds an unsent draft, how it verifies a submission, which agents it supports, how it treats popups, and how it serializes pastes are properties of that mechanism and belong to a separate change. Findings about them are recorded as scope items and not fixed here.
- Review requests, comments, and branches that are merely behind.
- Frontend, settings-dialog or CLI changes, new durable files, or operator ledger and judgment changes.
- Exactly-once behavior across the verified submission and stamp write, or a guarantee about GitHub's ETag update time on a base-branch move.

### Design Decisions

#### Use the existing delivery mechanism as-is
**Decision**: The tracker decides *when* to nudge and *what* to say, and hands the text to the daemon's existing agent send path. It adds no guard, scanner, verifier or retry of its own inside that path.
**Why**: User decision. The job of this change is to nudge the agent with whatever delivery mechanism is available; if that mechanism is not robust enough, making it robust is a separate change that every sender benefits from. Three review cycles spent hardening delivery inside this change (a strict composer scanner, a guarded send, staged-text handling, hold timers) produced almost all of the review findings and none of the feature.
**Rejected**: Hardening delivery inside this change (mixes two concerns; the work is preserved on the local branch `wip/h1vs-guarded-delivery` for the separate change).
*Introduced by*: 261205-h1vs-pr-nudge-tracker (user decision after the rework budget was exhausted)

## Tasks

### Phase 1: Setup

- [x] T001 Project live PR inputs and test batch, seed, and client-payload behavior in `app/backend/internal/prstatus/prstatus.go`, `app/backend/internal/prstatus/prstatus_test.go`, `app/backend/internal/prstatus/prstatus_disk_test.go`, `app/backend/internal/tmux/tmux.go`, `app/backend/api/sse.go`, and `app/backend/api/pr_status_test.go`. <!-- R1 -->
- [x] T002 Add tmux options, window parsing, and snapshot round-trip in `app/backend/internal/tmux/tmux.go`, `app/backend/internal/tmux/inventory_test.go`, `app/backend/internal/tmux/layout.go`, `app/backend/internal/snapshot/snapshot.go`, `app/backend/internal/snapshot/restore.go`, and `app/backend/internal/snapshot/window_agent_preset_test.go`. <!-- R2 -->

### Phase 2: Core Implementation

- [x] T003 Implement and test eligibility, owner selection, stamp handling, and the delivery retry and notification decisions in `app/backend/api/pr_nudge.go` and `app/backend/api/pr_nudge_test.go`. <!-- R3 --> <!-- rework: review cycle 1 — stamp remembers only the last head per kind, so A→B→A re-nudges A (pr_nudge.go:254); a recovery of one kind is not persisted when the other kind's delivery fails (send.go:248); malformed-stamp replacement loop feeds finish as obsolete (pr_nudge.go:330) --> <!-- rework: review cycle 2 (revise requirements) — bounded hold with one notification for non-busy holds; a transient stamp-write error after verified delivery must keep the pending conditional write (send.go:266, pr_nudge.go:381) --> <!-- rework: review cycle 3 (revise requirements) — reconcile the stamp before any early return (send.go:241, :256); hold timers restart when no nudge is due and terminal decisions persist until the head changes (pr_nudge.go:522) --> <!-- rework: cycle 4 (user decision) — remove hold timers, unsupported-provider notices and staged/terminal decisions; keep per-commit dedupe, rounds, cap, failed-send retry; one reconcile function -->
- [x] T004 Implement and test fresh agent resolution, verified submission, and persistence in `app/backend/api/pr_nudge.go`, `app/backend/api/pr_nudge_test.go`, `app/backend/api/send.go`, `app/backend/api/router.go`, and `app/backend/api/sessions_test.go`, including submission to a real isolated tmux pane. <!-- R4 --> <!-- rework: review cycle 1 — idle guard checks the window rollup, not the resolved pane, and runs before the engine's pane lock (send.go:271); unfinished composer text can be submitted (send.go:282); stamp compare uses two value representations (send.go:296); nudge text is not sanitized (send.go:282); no SubmitUnverified test (pr_nudge_test.go:136); read-then-write of the stamp can overwrite an external edit (send.go:288) --> <!-- rework: review cycle 2 (revise requirements) — composer rule: positive identification of the whole input area before paste and before Enter (promptscan/composer.go:110, :133); re-validate target and eligibility after the shared paste lock (inject.go:348, :471; send.go:351); own staged text handled across attempts (inject.go:398, :410; send.go:369) --> <!-- rework: review cycle 2 addendum — one-line message text; immediate notification for a provider with no recognizer --> <!-- rework: review cycle 3 (revise requirements) — staged text is terminal, no resume (inject.go:398, :625; send.go:289); whitespace is not user text (promptscan/composer.go:159; send.go:410); popup judged from the visible screen only (inject.go:439, :580); scope paste serialization per tmux server (send.go:387; inject.go:500) --> <!-- rework: cycle 4 (user decision) — deliver through the existing agent send path unchanged; revert every change this branch made to internal/inject, internal/promptscan and the paste serialization -->

### Phase 3: Integration & Edge Cases

- [x] T005 Wire poll, retirement, notifications, setting and dev gate in `app/backend/api/sse.go`, `app/backend/api/router.go`, `app/backend/api/settings.go`, `app/backend/api/pr_nudge_test.go`, `app/backend/api/router_test.go`, `app/backend/api/settings_test.go`, `app/backend/api/sse_membership_test.go`, `app/backend/internal/settings/settings.go`, `app/backend/internal/settings/settings_test.go`, `app/backend/internal/settings/registry_test.go`, `app/backend/cmd/rk/serve.go`, and `app/backend/cmd/rk/serve_test.go`. <!-- R5 --> <!-- rework: review cycle 1 — a third per-window key copy under h.mu (sse.go:2179, pr_nudge.go:348); exported NewRouter enables background actuation unconditionally (router.go:869) -->
- [x] T006 Update and test the operator brief in `app/backend/internal/operator/brief_rules.md`, `app/backend/internal/operator/brief_test.go`, and `app/backend/internal/operator/testdata/brief_golden.md`. <!-- R6 --> <!-- rework: review cycle 1 — the brief requires `rk tab show` but its Allowed tools list omits it (brief_rules.md:90, :332-346) -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Live viewer PR status carries head and mergeability to the hub while seed and session JSON behavior are preserved. <!-- Review: The live batch, seed round-trip and byte-for-byte sessions JSON checks passed. -->
- [x] A-002 R2: The window options parse and round-trip through the layout snapshot path. <!-- Review: The real tmux inventory and snapshot capture/restore option tests passed. -->
- [x] A-003 R3: The tracker selects one eligible owner per server and evaluates both conditions at the current head. <!-- Review: The decision matrix and owner-ordering tests cover both kinds, fab preference, numeric IDs, draft PRs and owner departure. -->
- [x] A-004 R4: The tracker submits the facts-only message through the existing agent send path to the resolved idle agent, then stamps the result. <!-- Review: The detached call fetches the window once, resolves its idle agent pane, sanitizes the short message and calls injectIntoPane with submit enabled. The isolated pane received the exact message and tmux held the successful head stamp. -->
- [x] A-005 R5: The live setting and dev gate control the tracker at the hub poll and retirement paths. <!-- Review: Both production router constructors take the actuation gate. The live-setting, dev opt-in, hub poll and retirement tests passed. -->
- [x] A-006 R6: The operator brief defers current below-cap nudges and preserves its fallback behavior. <!-- Review: The instructions cover the current head and its retained history. The authoring-window lookup is explicitly allowed (brief_rules.md:90, 337). The brief tests and golden comparison passed. -->

### Behavioral Correctness

- [x] A-007 R3: Recovery resets the consecutive count per kind while a stamped head remains covered. <!-- Review: TestPRNudgePersistsRecoveryBeforeFailedOtherKind recorded a CI reset when conflict delivery failed and when the resolved pane was busy. TestPRNudgeRoundsAndRestart preserved delivered heads through recovery for both kinds. The tracker has one fresh observation per attempt. -->
- [x] A-008 R4: Round-cap notification is durable and delivery failure notification is bounded by the retry limit. <!-- Review: Each kind persisted its cap marker on its third delivery, emitted one notice and stayed capped after restart. Three send errors emitted one failure notice. Busy panes incurred no attempt or hold timer. -->

### Scenario Coverage

- [x] A-009 R3: Tests cover first red sight, held-to-idle changes, stale heads, owner departures and restart from a stamp. <!-- Review: TestPRNudgeHoldReevaluatesLatestHead, TestPRNudgeOwnerOrderings and TestPRNudgeRoundsAndRestart passed. -->
- [x] A-010 R4: A real pane on an isolated tmux test server receives a submitted message followed by the durable stamp. <!-- Review: TestPRNudgeDeliverSubmitsToIsolatedTmux passed under the race detector. The pane reader recorded the exact line submitted with Enter, and the test read the matching head from the real tmux window option. -->
- [x] A-011 R5: Tests cover live off/on and the dev opt-in. <!-- Review: TestPRNudgeLiveSetting, TestManagedPollingEnabled and TestNewRouterRequiresPRNudgeGate passed. -->

### Edge Cases & Error Handling

- [x] A-012 R1: Unknown mergeability and absent or seeded collector data do not initiate nudges for those conditions. <!-- Review: The decision matrix, owner eligibility tests, collector-miss join and disk seed tests passed. -->
- [x] A-013 R2: Malformed and different-PR stamps are ignored and a known terminal PR is cleared. <!-- Review: Inventory and ComparePRNudgeState now use the same option format (internal/tmux/tmux.go:220, 229). The private-tmux compare, replace and clear tests cover malformed values ending in newlines and preserve an intervening edit. The different-PR and terminal-state checks passed. -->
- [x] A-014 R4: The busy recheck, a failed send (no stamp, 60-second cooldown, three-attempt limit, one notification) and the cooldown boundaries are exercised. <!-- Review: The detached recheck withheld input when the window or its resolved pane became busy. TestPRNudgeFailureCooldownAndRetention verified no delivery stamp on error, no retry one nanosecond before expiry, a retry at 60 seconds, and a single notice on the third failure. -->

### Code Quality

- [x] A-015: Tracker structure follows neighboring trackers and keeps decision work outside the hub lock. <!-- Review: The poll collects window keys once and retains the same set for all three trackers outside h.mu (sse.go:2028, 2190, 2360). TestPRNudgePollRunsOutsideHubLock and TestPRNudgePollFoldSharesObservedKeys passed. -->
- [x] A-016: Delivery, notifications, and window options reuse existing helpers. <!-- Review: The tracker calls injectIntoPane, sends notifications through notifyWindow with the waiting-push window link, and uses tmux.ComparePRNudgeState for stamp writes and clears. -->
- [x] A-017: State is durable in tmux and reconciles with each fresh observation. <!-- Review: After a successful send and a failed stamp write, the tracker kept only the delivered PR, kind and head. Tests covered a failed write, a write that landed before reporting an error, and a concurrent edit. The next fresh observation reconciled the stamp without a second paste. -->
- [x] A-018: Retry and cap constants are named, and the new closed sets have typed values and parsing. <!-- Review: prNudgeKind and Mergeability have parsers. The cap, attempt limit and cooldown are named constants. -->
- [x] A-019: Bounded tmux calls use the existing subprocess wrappers with argument slices. <!-- Review: The added production path uses the bounded tmux wrappers and the shared injection engine. Build, vet and lint passed. -->
- [x] A-020: Focused tests and the dispatch verification commands cover the backend behavior. <!-- Review: Build, vet, lint, the affected race suites and CLI tests passed. Four additional checks withheld a pending send after PR closure, CI recovery, a PR switch or an owner change. The 12 removed delivery tests were absent on base. The relay test passed the full race run and three isolated runs. -->

### Security

- [x] A-021 R4: The pane and its idle state are checked before the send, and the message goes through the existing send path unchanged. This change's diff against the base branch does not touch `internal/inject`, `internal/promptscan` or `cmd/rk/mux_send.go`. <!-- Review: The test with an idle sibling verified that the resolved pane itself must be idle. The base comparison for internal/inject, internal/promptscan, cmd/rk/mux_send.go and api/send.go was empty. -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Leave the new tracker fields out of the disk seed | The DTO already selects its fields explicitly and the viewer index still retains its own head OID. | S:75 R:90 A:92 D:86 |
| 2 | Confident | Store a compact JSON stamp with `pr` and a `kinds` object keyed by `ci` and `conflict` | It is single-line, easy to inspect from `rk tab show`, and keeps both kinds in one tmux option. | S:60 R:85 A:85 D:75 |
| 3 | Confident | Preserve delivered heads when resetting the rounds on recovery | This preserves same-head dedupe when an existing check is rerun and turns red again. | S:70 R:85 A:85 D:70 |
| 4 | Confident | Leave a stamp alone on an observation with no PR URL or an inconclusive PR state | An unknown association is not a confirmed closure. A different known PR or a terminal state can invalidate the stamp. | S:65 R:85 A:85 D:70 |
| 5 | Confident | Serialize actions per window and allow the next idle observation to consider the second kind | A second injection should get its own idle check and use the current stamp. | S:65 R:85 A:85 D:75 |
| 6 | Confident | Keep `pr_nudge` out of UI metadata with the registry's `ui: false` convention | Existing config/API-only keys use that flag. | S:70 R:85 A:85 D:75 |
| 7 | Confident | Break fab-to-fab ties by numeric ID | The same tie-breaker makes ownership deterministic when more than one candidate is fab-bound. | S:68 R:85 A:85 D:75 |
| 8 | Confident | Record the cap notification marker before dispatching the notification | A durable marker avoids repeat notifications on restart. Push fan-out already uses best-effort delivery. | S:65 R:85 A:85 D:75 |
| 9 | Confident | A new owner uses its own window stamp | The intake keeps stamps on windows and recomputes the owner from the current server snapshot. | S:70 R:85 A:85 D:70 |

| 10 | Certain | Deliver through the existing agent send path as-is; an error from it is a failed attempt under the retry policy | User decision: delivery robustness is a separate change. | S:95 R:80 A:90 D:95 |
| 11 | Confident | Keep eight delivered heads and eight heads with delivery failures per PR and window | This covers a short force-push sequence while bounding the tmux stamp and process memory. The oldest entry is evicted when the bound is reached. | S:60 R:85 A:85 D:65 |
| 12 | Confident | Hold a verified delivery for its current head if the stamp write fails | The agent has already received the message. Repeating it on a stale observation can duplicate the nudge, while a restart still uses tmux as the authority. | S:65 R:85 A:85 D:75 |
| 13 | Certain | No per-agent input recognition in this change | Removed with the guarded delivery; the existing send path already serves every supported agent. | S:95 R:85 A:90 D:95 |

13 assumptions (3 certain, 10 confident, 0 tentative).

## Deletion Candidates

- None — the restored send path consumes the capture fixtures used by the delivery recheck test.

## Deferred Findings

- scope — `app/backend/internal/inject/inject.go` — The existing send path pastes after whatever is already in the agent's input and presses Enter, so an unattended send can submit text the user typed but had not sent. Applies to every unattended sender (auto-name, operator queue, this tracker). Belongs to a separate delivery change; exploratory work is on the local branch `wip/h1vs-guarded-delivery`.
- scope — `app/backend/internal/inject/inject.go` — Submission is verified by a change in the captured frame, which an unrelated screen update can satisfy. Separate delivery change.
- scope — `app/backend/internal/inject/inject.go` — Pastes are serialized daemon-wide although paste buffers are per tmux server. Separate delivery change.
