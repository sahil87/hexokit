# Plan: Serialize cron entry-file writes

**Change**: 261205-b0nz-serialize-cron-entry-writes
**Intake**: `intake.md`

## Requirements

### Cron: Lifted entry-file lock

#### R1: The lock is lifted unchanged from PR #1260 in one commit authored by Ashish
The six code files listed in `intake.md` § 1 MUST be byte-identical to commit
`3db1fe617cf1d1291c52db2e6a2b1e1b8f69f2a8` after the lift commit. The lift commit MUST be a single
commit authored `ashish kumar <ashish.kumar@noon.design>`, MUST be the first commit on the branch
after `04f6be4a`, MUST contain only the six code files and the two hand-applied hunks of
`docs/memory/run-kit/cron.md`, and MUST NOT be amended or rewritten afterwards. The coordinator
reminder paragraph of #1260's memory section MUST NOT be taken.

- **GIVEN** the branch at `04f6be4a`
- **WHEN** the lift commit is made
- **THEN** `git diff 3db1fe61 <lift-commit> -- <six code paths>` is empty
- **AND** `git log -1 --format='%an <%ae>' <lift-commit>` prints `ashish kumar <ashish.kumar@noon.design>`
- **AND** `docs/memory/run-kit/cron.md` gains `## Entry file transactions` with one paragraph, and its § In-Place Edit flock bullet no longer says add/rm/mute/pin are lock-free

- **GIVEN** two goroutines, one inside `Update`'s apply callback and one calling `Add`
- **WHEN** the first is still holding the entry transaction
- **THEN** the second does not write until the first has replaced the file, and no entry is lost (`TestConcurrentEntryUpdateAndAdd`)

### Cron: Entry-lock contention

#### R2: A timed-out entry lock returns the `ErrEntriesBusy` sentinel
`internal/cron` MUST export `ErrEntriesBusy` with the message `cron entries busy — retry`.
`openEntries` MUST return an error matching it under `errors.Is` when the lock wait ends with
`context.DeadlineExceeded`, and MUST leave the entry file untouched. Any other lock error MUST keep
the `cron entries lock: %w` wrap. The wait MUST be a named value, not a bare literal: 2 s for the
exported writers (`Add`, `Remove`, `Update`, `SetMuted`, `SetMuteLease`, `SetPinned`), shrinkable by
tests in the package.

- **GIVEN** another open file description holds the exclusive flock on the cron directory
- **WHEN** `Add`, `Remove`, `Update`, `SetMuted`, `SetMuteLease` or `SetPinned` is called and the wait elapses
- **THEN** the call returns an error for which `errors.Is(err, ErrEntriesBusy)` is true
- **AND** the entry file's bytes are unchanged

#### R3: The API answers 409 on entry-lock contention
`POST /api/cron/create`, `/api/cron/delete`, `/api/cron/mute`, `/api/cron/pin` and `/api/cron/edit` MUST
answer HTTP 409 with the sentinel's message when the store call fails with `ErrEntriesBusy`. The
mapping MUST live in one shared helper in `app/backend/api/cron.go`. Every other status MUST stay as
it is on main (create's 400 for other `Add` errors, 404 for an unknown id, 500 for other store
errors, `ErrEditContention` ⇒ 409).

- **GIVEN** a store call that returns an error wrapping `cron.ErrEntriesBusy`
- **WHEN** any of the five mutation handlers handles it
- **THEN** the response status is 409 and the body carries `cron entries busy — retry`

- **GIVEN** `cron.Add` fails validation
- **WHEN** `POST /api/cron/create` handles it
- **THEN** the response status is still 400

#### R4: The CLI exits 1 on entry-lock contention
`rk cron add`, `rm`, `mute` (including `--for` and `--off`), `pin` (including `--off`) and `edit` MUST exit 1 (not the usage exit 2)
and print `cron entries busy — retry` when the store call fails with `ErrEntriesBusy`.

- **GIVEN** the cron directory flock is held past the wait
- **WHEN** a cron mutation verb runs
- **THEN** the command returns a non-usage error whose text contains `cron entries busy — retry`

### Cron: Tick path

#### R5: The tick waits briefly for the entry lock and skips the step
The tick's three entry writers (`SeedOperatorLoop`, `SweepLegacyOperatorTicks`, and the orphan-GC
remove in `internal/cron/tick.go`) MUST wait at most a named 250 ms for the entry lock. On
`ErrEntriesBusy` the step MUST be skipped for that tick: no write, no `Diagnostic`, one `slog.Debug`,
and the rest of the tick MUST carry on. Any other error MUST keep its existing diagnostic
(`loop-seed-failed`, `legacy-sweep-failed`, `orphan-expire-failed`). The exported `Remove` MUST keep
its signature and the 2 s wait.

- **GIVEN** another writer holds the cron directory flock
- **WHEN** `seedLoop` runs for a server that needs seeding
- **THEN** it returns no diagnostics and no swept ids, writes nothing, and returns well before the 2 s CLI wait
- **AND** once the lock is released the next `seedLoop` call seeds the loop entry

- **GIVEN** another writer holds the cron directory flock and an entry is past its orphan TTL
- **WHEN** the tick's orphan GC reaches it
- **THEN** the entry is left in place, no `orphan-expire-failed` diagnostic is emitted, and a later tick expires it

### Filelock: Test coverage

#### R6: `internal/filelock` has a test for the context-deadline path
`app/backend/internal/filelock/filelock_test.go` MUST exist and MUST cover `Exclusive` returning
`context.DeadlineExceeded` when the lock is held past the caller's deadline. It SHOULD also cover an
already-cancelled context and a waiter that gets the lock once the holder closes its file.

- **GIVEN** one open file description holds the exclusive flock on a file
- **WHEN** `Exclusive` is called on a second open file description with a short deadline
- **THEN** it returns `context.DeadlineExceeded` no earlier than the deadline

### Verification

#### R7: The L2 gates pass
`just lint`, `just test-backend` and `just test-backend-race` MUST all pass on the final tree. Tests
MUST be run through `just`, never `go test` directly. A lint or test problem in lifted code MUST be
fixed in a later commit, never by changing the lift commit.

- **GIVEN** the finished implementation
- **WHEN** the three recipes run
- **THEN** each exits 0

#### R8: Orphan expiry decides under the entry lock
The tick's orphan GC MUST re-check the stored entry inside the entry transaction before removing it.
The entry MUST be removed only if the stored entry with that id is still unpinned and is still the
entry the tick evaluated (same `Target` and `CreatedBy`). Otherwise the entry MUST be left in place,
no `expired-orphan` line MUST be logged and no diagnostic emitted. The exported `Remove` MUST stay
unconditional.

- **GIVEN** an entry past its orphan TTL that the tick has loaded as unpinned
- **WHEN** a writer pins it after the tick's load and before the GC's remove
- **THEN** the entry stays in the file with `pinned: true`, and no `expired-orphan` line is logged

- **GIVEN** an entry past its orphan TTL that nobody touches during the tick
- **WHEN** the GC reaches it
- **THEN** it is removed and one `expired-orphan` line is logged, as before

### Non-Goals

- Extending `docs/memory/run-kit/cron.md` beyond the two lifted hunks — hydrate does that (intake § 4: the two waits, `ErrEntriesBusy`, the one-lock-for-all-servers note, `internal/filelock`, the `(b0nz)` citation)
- L4 of the plan document (asking Ashish to rebase #1260) — a user action after merge
- A per-server lock — one directory lock is acceptable at current volumes (plan fix 3)
- Any frontend change — a 409 reaches the cron console through its existing error path

### Design Decisions

#### A new sentinel for entry-lock contention
**Decision**: `ErrEntriesBusy` ("cron entries busy — retry"), separate from `ErrEditContention`.
**Why**: `ErrEditContention` reads "cron tick in progress — retry", which is false when the holder is another CLI or API writer.
**Rejected**: Reusing `ErrEditContention` — one fewer symbol, but a misleading message on four of the five routes.
*Introduced by*: 261205-b0nz-serialize-cron-entry-writes

#### The tick gives up on the entry lock after 250 ms
**Decision**: The tick's seed, sweep and orphan-expiry writers wait 250 ms and skip quietly; CLI and API writers wait 2 s.
**Why**: The tick budget is 60 s and must fit a ~25 s respawn. A stalled writer would cost 4 s per server at the 2 s wait. The skipped steps are idempotent and run again 30 s later.
**Rejected**: Keeping 2 s on the tick path — it does not fit the budget in the worst case. Emitting a diagnostic on skip — contention is not a failure, and the tick already treats a held tick lock as a quiet no-op.
*Introduced by*: 261205-b0nz-serialize-cron-entry-writes

## Tasks

### Phase 1: Setup

- [x] T001 Lift from #1260 and commit as Ashish, exactly per `intake.md` § 1: `git checkout 3db1fe617cf1d1291c52db2e6a2b1e1b8f69f2a8 -- app/backend/internal/filelock/filelock.go app/backend/internal/cron/store.go app/backend/internal/cron/seed.go app/backend/internal/cron/edit.go app/backend/internal/cron/store_test.go app/backend/internal/operator/store.go`; hand-apply the two memory hunks to `docs/memory/run-kit/cron.md` (first paragraph of the new section only); `git add` those seven paths only (nothing under `fab/`); `git commit --author="ashish kumar <ashish.kumar@noon.design>"` with subject `fix: serialize cron entry-file writes` and a body naming #1260 / `3db1fe61` and the files; confirm `git diff 3db1fe61 HEAD -- <six code paths>` is empty. Do this before any other edit <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 In `app/backend/internal/cron/store.go`: add `ErrEntriesBusy`; add the named waits (`entryLockWait` 2 s as a test-shrinkable var, `tickEntryLockWait` 250 ms); make `openEntries` take the wait and return `ErrEntriesBusy` on `context.DeadlineExceeded`; pass `entryLockWait` from `Add`, `Remove`, `Update`, `setFlag` <!-- R2 -->
- [x] T003 Tick path: in `app/backend/internal/cron/seed.go` make `SeedOperatorLoop` and `SweepLegacyOperatorTicks` use `tickEntryLockWait` and make `seedLoop` skip quietly (`slog.Debug`, no diagnostic) on `ErrEntriesBusy`; in `app/backend/internal/cron/store.go` add an unexported remove that takes the wait (exported `Remove` wraps it); in `app/backend/internal/cron/tick.go` use it for the orphan GC and skip quietly on `ErrEntriesBusy` <!-- R5 -->
- [x] T004 In `app/backend/api/cron.go`: add one shared helper that answers 409 for `cron.ErrEntriesBusy`, and use it in `handleCronCreate`, `handleCronDelete`, `handleCronMute`, `handleCronPin` and `handleCronEdit`, leaving every other status as it is <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T005 [P] New `app/backend/internal/filelock/filelock_test.go`: deadline path (required), already-cancelled context, waiter acquires after the holder closes <!-- R6 -->
- [x] T006 [P] In `app/backend/internal/cron/store_test.go` (or a new `entries_lock_test.go` beside it): with the directory flock held from a second `os.Open(dir)` and the wait shrunk, each of `Add`, `Remove`, `Update`, `SetMuted`, `SetMuteLease`, `SetPinned` returns `ErrEntriesBusy` and leaves the file bytes unchanged <!-- R2 -->
- [x] T007 [P] In `app/backend/internal/cron` tests: `seedLoop` under a held lock returns no diagnostics, writes nothing, returns in well under 2 s, and seeds after release; the orphan GC under a held lock leaves the entry and emits no `orphan-expire-failed` diagnostic <!-- R5 -->
- [x] T008 [P] In `app/backend/api/cron_test.go`: the helper maps `ErrEntriesBusy` (also wrapped) to 409 with the message; at most one handler test under a real held lock; a create validation failure still answers 400 <!-- R3 -->
- [x] T009 [P] In `app/backend/cmd/rk` tests: confirm every cron mutation verb returns store errors as plain (exit 1) errors, and add a test that one verb under a held lock fails with `cron entries busy — retry` and is not a usage error <!-- R4 -->

### Phase 4: Polish

- [x] T011 Orphan expiry under the lock: in `app/backend/internal/cron/store.go` let the unexported remove take an optional predicate evaluated on the stored entry inside the transaction (exported `Remove` passes none); in `app/backend/internal/cron/tick.go` pass a predicate that keeps the removal only when the stored entry is still unpinned and has the same `Target` and `CreatedBy` as the entry the tick evaluated; a declined removal is the existing `!removed` path (no log line, no diagnostic). Add a test in `app/backend/internal/cron/gc_test.go` that pins the entry between the tick's load and the GC's remove and shows the entry survives pinned with no `expired-orphan` line, without a sleep-based race (use a seam the tick already has, for example the deliverer or tmux fake, to pin mid-tick) <!-- R8 -->
- [x] T010 Run `just lint`, `just test-backend` and `just test-backend-race` from the repo root; fix what they report in the working tree (never by amending the lift commit); record the three results in the completion summary <!-- R7 --> <!-- rework: re-run the three gates after T011 -->

## Execution Order

- T001 blocks everything: the lift commit must exist before any fix edit touches the lifted files
- T002 blocks T003, T004, T006, T007, T008, T009 (they use `ErrEntriesBusy` and the wait parameter)
- T005 depends only on T001
- T011 precedes T010 (the gates run on the final tree)

## Acceptance

### Functional Completeness

- [x] A-001 R1: The first commit after `04f6be4a` is authored `ashish kumar <ashish.kumar@noon.design>`, touches only the six code files and `docs/memory/run-kit/cron.md`, and `git diff 3db1fe61 <that commit> -- <six code paths>` is empty <!-- Verified the parent, author, seven paths and two memory hunks of a7b82e3a. The six-path diff against the pinned source is empty. -->
- [x] A-002 R2: `cron.ErrEntriesBusy` exists with the message `cron entries busy — retry`, and `openEntries` returns it on a timed-out wait while other lock errors keep the `cron entries lock:` wrap <!-- openEntries closes the descriptor and distinguishes a deadline from other flock errors before loading the file. -->
- [x] A-003 R3: All five cron mutation handlers answer 409 for `ErrEntriesBusy` through one shared helper <!-- All five store-error branches call writeCronMutationError. It matches wrapped sentinels and writes the canonical message. -->
- [x] A-004 R4: Every cron mutation verb surfaces `ErrEntriesBusy` as an exit-1 error with the sentinel's message <!-- The implemented unmute and unpin operations are mute --off and pin --off. Both propagate the store error through the same exit-1 path as their corresponding set operations. -->
- [x] A-005 R5: Seed, sweep and orphan-GC writers use the named 250 ms tick wait and skip quietly on `ErrEntriesBusy`; the exported `Remove` keeps its signature and the 2 s wait <!-- seedLoop returns after a debug log on contention. Orphan GC breaks its loop and continues to the cursor write. Each uses tickEntryLockWait. -->
- [x] A-006 R6: `app/backend/internal/filelock/filelock_test.go` exists and covers the context-deadline path <!-- TestExclusiveDeadline holds the flock on a separate file description and checks the error and the earliest return time. -->
- [x] A-007 R7: `just lint`, `just test-backend` and `just test-backend-race` pass on the final tree <!-- The apply result records that all three full gates passed after T011. Re-review independently reran the affected tests with the race detector. -->

### Behavioral Correctness

- [x] A-008 R1: `add`/`rm`/`mute`/`pin`/`edit`, seed and sweep all take the cron-directory flock before loading and hold it through the atomic replace; the tick lock may enclose an entry transaction and no entry transaction takes the tick lock <!-- Each listed writer takes the directory lock before loading and holds it through replacement. The GC also checks the stored pin, target and creator under that lock. -->
- [x] A-009 R3: Statuses other than the new 409 are unchanged on the five routes (create validation 400, unknown id 404, `ErrEditContention` 409, other store errors as on main) <!-- Compared the five branches with 04f6be4a. Each retains its original fallback and its validation or missing-ID handling. -->
- [x] A-010 R1: `internal/operator`'s state-file lock behaves as before (25 ms poll, `ErrBusy` after `lockTimeout`) and its existing tests pass <!-- Verified the 25 ms poll and deadline-to-ErrBusy mapping. Operator mutation tests passed in the focused race run. -->

### Scenario Coverage

- [x] A-011 R1: `TestConcurrentEntryUpdateAndAdd` is present and passes under `-race` <!-- TestConcurrentEntryUpdateAndAdd passed in the focused just test-backend-race run. -->
- [x] A-012 R2: A test holds the directory flock and shows each exported writer returns `ErrEntriesBusy` with the file bytes unchanged <!-- TestEntryWritersReturnBusy checks the sentinel and file bytes for all six exported writers. -->
- [x] A-013 R5: A test shows `seedLoop` under a held lock returns no diagnostics in well under 2 s and seeds after release <!-- TestSeedLoopRetriesBusyEntries covers both the seed and sweep paths under contention and after release. -->
- [x] A-014 R5: A test shows the orphan GC under a held lock leaves the entry and emits no `orphan-expire-failed` diagnostic <!-- TestTickOrphanGCRetriesBusyEntries also verifies expiry and the audit log on the following tick. -->
- [x] A-015 R3: A test shows the 409 mapping, including for a wrapped sentinel <!-- TestWriteCronMutationErrorEntriesBusy checks direct and wrapped errors. TestCronCreateEntriesBusy exercises a real handler under the held flock. -->
- [x] A-016 R4: A test shows a cron mutation verb failing with the sentinel's message as a non-usage error <!-- TestCronEditEntriesBusy checks errors.Is, exitCode and stderr on the nested edit path. -->

### Edge Cases & Error Handling

- [x] A-017 R5: A non-contention error from seed, sweep or orphan expiry still produces its existing diagnostic <!-- Traced the ordinary error branches for loop-seed-failed, legacy-sweep-failed and orphan-expire-failed. -->
- [x] A-018 R2: The lock file descriptor is closed on every `openEntries` error path and after every transaction <!-- Both error paths after os.Open close the descriptor. All successful callers defer its close before accessing the entries. -->
- [x] A-019 R1: The lift commit was not amended: the fixes are in later commits or the working tree, and the coordinator reminder paragraph is absent from `docs/memory/run-kit/cron.md` <!-- fd5cc747 follows the pinned lift a7b82e3a. The inserted memory section contains only the requested paragraph. -->
- [x] A-026 R8: The orphan GC removes an entry only after re-checking, inside the entry transaction, that the stored entry is still unpinned and is the entry the tick evaluated; the exported `Remove` stays unconditional <!-- The focused race run preserved both same-ID replacements, one with a changed target and one with a changed creator. Explicit Remove deleted a pinned entry. A declined expiry bypasses both the write and its audit record. -->
- [x] A-027 R8: A test pins an entry between the tick's load and the GC's remove and shows it survives pinned with no `expired-orphan` line; the untouched-orphan expiry tests still pass <!-- TestTickOrphanGCPreservesEntryPinnedDuringTick failed against the previous source and passed against the rework. The original pinning check and TestTickOrphanGCExpiryShape also passed under the race detector. -->

### Code Quality

- [x] A-020 Pattern consistency: New code follows the naming and structure of the surrounding `internal/cron`, `api` and `cmd/rk` code <!-- Checked the new errors.Is branches, helper names and tests against neighboring code. -->
- [x] A-021 No unnecessary duplication: The 409 mapping is one helper; the lock wait loop lives only in `internal/filelock` <!-- The five handlers share writeCronMutationError. Both entry-file and operator state locking use filelock.Exclusive. -->
- [x] A-022 No magic numbers: The 2 s and 250 ms waits are named constants or vars <!-- entryLockWait is a test-adjustable 2 s variable and tickEntryLockWait is a 250 ms constant. -->
- [x] A-023 Comments state constraints only: no narration, no change IDs or PR numbers in code comments (the lifted files are exempt from rewording) <!-- Reviewed changed comments against the project comment rules and the stated lift exemption. -->
- [x] A-024 Tests accompany the fix: each of fixes 1, 2 and 4 has tests covering the changed behavior <!-- The patch includes held-lock store, API, CLI, tick and filelock tests. -->
- [x] A-025 No god functions: no new or grown function exceeds 50 lines without clear reason <!-- The new long test is a six-case writer table with shared setup and assertions. The existing tickServer gains only the busy branch. -->

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- The lifted files are taken verbatim; review findings about their style are deferred unless they are defects, since rewording them widens the diff against #1260 that Ashish must later rebase away

## Deletion Candidates

- `app/backend/internal/cron/store.go:156` — Moving the seeder to `tx.add` left `errEntryCap` with one call site. Its error can be constructed there.
- `app/backend/internal/cron/store.go:122` — `EntriesPath` already validates the slug. Resolving the path once before opening the directory would let the locked loader reuse it and remove the second validation.

## Deferred Findings

- should-fix — `app/backend/internal/cron/store_test.go:589` — If Update returns before invoking its callback, the goroutine sends its result on `done` while the test waits only on `locked`. Check both channels during setup so the test reports the error promptly.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Memory extension (fix 3 and the fix 1/2 wording) is hydrate's, not an apply task; only the two lifted hunks land at apply | Fab writes memory at hydrate; the intake § 4 lists exactly what hydrate adds | S:70 R:85 A:80 D:70 |
| 2 | Confident | The tick-path writers take the wait through an unexported remove and by `SeedOperatorLoop`/`SweepLegacyOperatorTicks` using the tick wait directly | Those two are called only from `seedLoop` and tests; `Remove` is public API for CLI and HTTP | S:65 R:85 A:80 D:65 |
| 3 | Confident | API contention is tested mainly through the mapping helper, with at most one real held-lock handler test | `api` cannot shrink the unexported 2 s wait; five real waits would add 10 s to the suite | S:60 R:90 A:75 D:65 |
| 4 | Confident | Lint or test problems in lifted code are fixed in later commits | User asked to keep Ashish as author of the lifted code; amending would mix authorship | S:75 R:80 A:80 D:80 |

4 assumptions (0 certain, 4 confident, 0 tentative).
