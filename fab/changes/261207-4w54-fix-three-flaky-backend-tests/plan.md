# Plan: Fix Three Flaky Backend Tests

**Change**: 261207-4w54-fix-three-flaky-backend-tests
**Intake**: `intake.md`

## Requirements

### SSE: Poll loop access to retired PR-nudge servers

#### R1: The poll loop never reads the live retired-server map outside the hub lock
`sseHub.poll` SHALL read `h.retiredPRNudgeServers` only while holding `h.mu`. It MUST take the map for the PR-nudge sweep only when it swaps a fresh map in, so the map it uses after unlocking is either nil or unreachable from any other goroutine. `reapServerLocked` and every other writer keep holding `h.mu`.

- **GIVEN** a PR-nudge tracker is installed and no server has been reaped since the last pass (the map is empty)
- **WHEN** the managed-socket watcher reaps a departed server (writing the map under `h.mu`) while the poll loop runs its sweeps
- **THEN** the race detector reports no conflicting access
- **AND** a reaped server is still drained to `tracker.retain(nil, retired)` on the next pass

### Telemetry: Switch lock single attempt

#### R2: A zero-wait telemetry switch lock always makes one attempt
`settings.LockTelemetrySwitch(0)` SHALL make exactly one non-blocking lock attempt that no deadline can preempt. A free lock MUST be acquired however long the caller was descheduled. A busy lock MUST still return `context.DeadlineExceeded`. A positive wait keeps polling until the wait elapses.

- **GIVEN** the switch directory lock is free
- **WHEN** the sender calls `LockTelemetrySwitch(0)` on a loaded machine
- **THEN** the lock is acquired and the ping proceeds

- **GIVEN** another holder has the lock
- **WHEN** `LockTelemetrySwitch(0)` is called
- **THEN** it returns `context.DeadlineExceeded` without waiting

#### R3: filelock offers a one-shot attempt without changing Exclusive
`internal/filelock` SHALL provide `TryExclusive(f)` that makes one non-blocking `flock(LOCK_EX|LOCK_NB)` and returns `ErrBusy` when another holder has the lock. `Exclusive` MUST keep its existing semantics (check the context, then attempt, then poll) for its other callers.

- **GIVEN** a file whose lock another open file description holds
- **WHEN** `TryExclusive` is called on a second descriptor
- **THEN** it returns `ErrBusy`; after the holder closes, it returns nil

### MCP restore e2e: Hermetic prompt

#### R4: The restore e2e tests run the restored shell with a fixed prompt
`TestMCPRestoreProcedureE2E` SHALL give the restored login bash a short fixed prompt written to the hermetic HOME, so the typed command never soft-wraps and the composer read does not depend on the runner's user, hostname, or temp-path length. The assertion that an uninstrumented shell yields `submit_unverified` MUST stay unchanged.

- **GIVEN** any `TMPDIR` length (any wrap offset under the old host-derived prompt)
- **WHEN** the test sends `printf ok > resumed`
- **THEN** `send` reports `submit_unverified` and the command runs at the recorded cwd

### Non-Goals

- Changing `promptscan`'s bare-`>` composer rule or teaching it about soft-wrapped rows — a product decision about shared delivery for every agent; it fails closed (Enter withheld) for an uninstrumented shell.
- `internal/tmux` `TestLaunchConductorWindow*` — fail locally only with the `rk` tmux shim first on PATH.
- The shared shll telemetry module's own 25 ms reserve lock — external dependency, not changed here.

### Design Decisions

#### One-shot lock attempt beside Exclusive
**Decision**: Add `filelock.TryExclusive` and have `LockTelemetrySwitch` try it first, falling back to `Exclusive` under a deadline only for a positive wait.
**Why**: The documented "a zero wait tries once" contract needs an attempt that runs before any clock is consulted; a 1 ms context lets scheduling delay skip the attempt.
**Rejected**: Reordering `Exclusive` to attempt before checking the context — it would let callers with an already-canceled context take locks in five unrelated stores.
*Introduced by*: 261207-4w54-fix-three-flaky-backend-tests

#### Pin the prompt instead of changing the test message
**Decision**: Write `$HOME/.bash_profile` with a fixed short `PS1` in the hermetic home.
**Why**: The failure comes from an unpinned, host-derived prompt; pinning it makes the frame fully deterministic. Rewording the command to dodge `> ` would still leave the wrap position host-dependent.
**Rejected**: Changing the sent message — fragile against the installed composer glyph set and leaves the frame host-dependent.
*Introduced by*: 261207-4w54-fix-three-flaky-backend-tests

## Tasks

### Phase 2: Core Implementation

- [x] T001 Take `retiredPRNudgeServers` in `app/backend/api/sse.go` `poll` only when swapped out; add a `-race` regression test in `app/backend/api/` that reaps departed managed servers concurrently with the poll loop with a PR-nudge tracker installed <!-- R1 -->
- [x] T002 [P] Add `ErrBusy` and `TryExclusive` to `app/backend/internal/filelock/filelock.go` (reused by `Exclusive`), with tests in `app/backend/internal/filelock/filelock_test.go` <!-- R3 -->
- [x] T003 Make `LockTelemetrySwitch` in `app/backend/internal/settings/telemetry.go` try once via `TryExclusive` and wait under a deadline only for a positive wait; drop `tryLockWait`; extend `app/backend/internal/settings/write_test.go` <!-- R2 -->
- [x] T004 [P] Pin a fixed prompt in the hermetic HOME in `app/backend/cmd/rk/mcp_restore_e2e_test.go` and update its header comment; check `skill_restore_e2e_test.go` for the same exposure <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Verify each fix with targeted `-race` loops (before/after numbers) and run `just test-backend-race` and `just lint` <!-- R1 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `poll` reads `h.retiredPRNudgeServers` only under `h.mu`, and the map used after unlocking is nil or freshly swapped out
- [x] A-002 R2: `LockTelemetrySwitch(0)` acquires a free lock without any deadline check before the attempt, and returns `context.DeadlineExceeded` when busy
- [x] A-003 R3: `filelock.TryExclusive` and `ErrBusy` exist; `Exclusive` semantics unchanged for its callers
- [x] A-004 R4: `TestMCPRestoreProcedureE2E` pins a fixed prompt through the hermetic HOME and still asserts `submit_unverified`

### Scenario Coverage

- [x] A-005 R1: A regression test exercises reaps concurrent with poll under `-race`; `TestSSEManagedStaleSocketWaitsForMembershipInterval` passes ≥ 100 runs under `-race` — Both SSE tests passed 100 runs each under `-race`. With the base version of sse.go, the new test detected the conflicting poll read and reap write.
- [x] A-006 R2: The telemetry test passes ≥ 400 runs under CPU oversubscription (the before repro failed 3/400) — 400/400 under `-race`, with 48 concurrent test processes on eight CPUs.
- [x] A-007 R4: The TMPDIR-length sweep (0..79) passes 80/80 (before: 2/80) — 80/80 under `-race`, one real MCP restore per TMPDIR length offset.
- [x] A-008 R3: Unit tests cover `TryExclusive` free and busy cases

### Edge Cases & Error Handling

- [x] A-009 R2: A positive wait still polls until it elapses and then returns `context.DeadlineExceeded`

### Code Quality

- [x] A-010 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-011 No unnecessary duplication: `Exclusive` reuses `TryExclusive`; no new lock helper duplicates an existing one
- [x] A-012 Comment discipline: Comments state constraints or non-obvious why; no narration, change IDs, or PR numbers
- [x] A-013 Tests run through `just` for final verification (`just test-backend-race`, `just lint` green apart from the known out-of-scope Conductor tests when the rk tmux shim is on PATH)
- [x] A-014 **N/A**: The diff adds no subprocess calls. Process execution: Any new subprocess call uses `exec.CommandContext` with a timeout

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/cmd/rk/mcp_restore_e2e_test.go:206–216` — The fixed prompt and short command fit on one row. The capture assertion can match the literal command and drop the whitespace normalization and its wrap comment.

## Deferred Findings

- should-fix — `app/backend/api/sse_membership_test.go:219` — Seed a PR-nudge tracker entry for a reaped server and assert that the sweep removes it. The current assertion sees the hub map empty as soon as the poll swaps it. With the call to `tracker.retain(nil, retiredPRNudgeServers)` omitted in a test overlay, the test still passed 20/20 under `-race`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep `Exclusive` unchanged and add `TryExclusive` beside it | Intake assumption 5; five other callers depend on the context-first check | S:85 R:85 A:85 D:85 |
| 2 | Confident | Use `PS1='$ '` unless `$` is an installed composer glyph | Shortest deterministic prompt; verified against the glyph set during apply | S:80 R:90 A:80 D:75 |
| 3 | Confident | Verification lives in one task (T005) rather than per-fix tasks | Each fix's loop is cheap and shares the same final `just` run | S:75 R:90 A:80 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).
