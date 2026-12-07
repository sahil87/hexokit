# Plan: Operator Loop Outcome Parsing, Idle Rechecks, and Backoff

**Change**: 261206-g5vb-operator-loop-outcome-idle-recheck
**Intake**: [intake.md](intake.md)

## Requirements

### Run Kit: Operator run outcomes

#### R1: Capture decorated and split outcome lines

The wrapper MUST capture the last non-empty stdout outcome, including leading whitespace, list and quote marks, Markdown wrapping, and a bullet attached to preceding prose. It MUST recover an `out` / `come:` pair separated by blank lines and handle arbitrary writes, CRLF, and an unterminated final line with bounded capture memory. The clean-run condition remains exit zero with a non-empty outcome.

- **GIVEN** an exit-zero launcher that prints `• outcome: acted` or splits that label across lines
- **WHEN** the wrapper records the run
- **THEN** it records the recovered outcome and follows the clean-run path

#### R2: Reset backoff for exit-zero runs missing an outcome

A no-outcome failure MUST reset the loop ladder to rung zero and anchor the minimum gap on that log line. It MUST still count for failure notifications, retry notes, and rate limits. Quiet checks, non-zero launcher exits, lost runs, and probe failures MUST continue climbing.

- **GIVEN** a capped ladder followed by an exit-zero no-outcome failure
- **WHEN** the ladder and activity rungs are derived from the log
- **THEN** the failure ends the climbing streak while remaining a failure for push dedupe and rate accounting

### Run Kit: Idle-floor scheduling

#### R3: Derive the earliest pending idle crossing

The operator MUST consider pane-probed, unfinished, unpaused items whose current pane is idle with a positive epoch and whose window has no active sibling. The earliest crossing strictly after the durable `last_check_at` MUST be returned, including an overdue crossing. An empty or invalid check timestamp MUST leave qualifying crossings pending.

- **GIVEN** a tracked pane whose idle floor passes after the last check
- **WHEN** pending crossings are derived from the ledger and pane snapshot
- **THEN** the crossing is returned until a check reaches it or the pane becomes ineligible

#### R4: Share the recheck deadline between evaluation and projection

A pending crossing MUST cap the loop backoff's next fire in both pure evaluation and next-fire derivation. The fire MUST use the existing schedule reason and rung. Muting and an in-flight run MUST suppress delivery, and a zero deadline MUST preserve the existing ladder-only timing.

- **GIVEN** an idle crossing earlier than the capped ladder deadline
- **WHEN** time reaches the crossing
- **THEN** the unmuted loop becomes due at its current rung and projection reports the same deadline

#### R5: Supply durable inputs for daemon ticks and live cron lists

Each live server with a loop entry MUST derive the pending crossing from the operator state file and that server's gathered tmux pane data. The daemon MUST pass it through the optional tick seam and the cron API MUST include it in loop next-fire projection. A nil seam or unavailable inputs MUST leave ladder-only behavior available.

- **GIVEN** a live server with a loop entry whose last check preceded the idle crossing
- **WHEN** the daemon ticks at the crossing or the live cron API reads the entry
- **THEN** evaluation and the API use the crossing even at the maximum ladder gap

## Tasks

### Phase 2: Core Implementation

- [x] T001 [P] Implement bounded tolerant stdout capture and wrapper regression tests in `app/backend/internal/operatorloop/exec.go` and `app/backend/internal/operatorloop/exec_test.go`. <!-- R1 -->
- [x] T002 Implement no-outcome ladder reset and cover the ladder, activity rungs, classification, rate, and derived next fire in `app/backend/internal/cron/loop.go` and `app/backend/internal/cron/loop_test.go`. <!-- R2 -->
- [x] T003 [P] Implement durable pending-crossing math and shared sibling checks in `app/backend/internal/operator/check_pane.go` and test them in `app/backend/internal/operator/check_pane_test.go`. <!-- R3 -->
- [x] T004 Share the deadline cap across `app/backend/internal/cron/loop.go`, `app/backend/internal/cron/evaluate.go`, and `app/backend/internal/cron/derive.go` with scheduling and projection tests in `app/backend/internal/cron/loop_test.go`. <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Carry pane snapshots and recheck deadlines through `app/backend/internal/cron/facts.go`, `app/backend/internal/cron/tick.go`, `app/backend/internal/operatorloop/idle_recheck.go`, `app/backend/cmd/rk/cron_operator_loop.go`, and `app/backend/api/cron.go`. Verify the tick at maximum backoff, durable ledger reads, and seam wiring in `app/backend/internal/cron/loop_test.go`, `app/backend/internal/operatorloop/idle_recheck_test.go`, and `app/backend/cmd/rk/cron_operator_loop_test.go`. <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: Plain, indented, bulleted, quoted, bold, backticked, and split outcome lines produce the expected outcome. <!-- verified: TestOutcomeCaptureDecoration covers every form byte-by-byte; TestOutcomeCaptureAcrossWrites flips the indented case -->
- [x] A-002 R2: An exit-zero no-outcome log line resets the ladder and activity rung streak and sets the next scheduled fire to its timestamp plus the minimum gap. <!-- verified: TestLoopLadderMissingOutcomeResets (LoopLadder, LoopRungs, DeriveEntry) -->
- [x] A-003 R3: Recheck math returns the earliest idle crossing later than the ledger check timestamp for an eligible pane. <!-- verified: operator.PendingIdleRecheck; TestPendingIdleRecheckReturnsEarliestUnsettledCrossing -->
- [x] A-004 R4: Evaluation and projection share the earlier of the loop ladder deadline and pending crossing. <!-- verified: cron.loopNextFire called from Evaluate and DeriveEntry; TestLoopIdleRecheckCapsSchedule -->
- [x] A-005 R5: Live tick and HTTP next-fire projection use a crossing derived from ledger and tmux facts scoped to the server. <!-- verified: tickServer → loop.idleRecheck(slug, facts.LoopWindows); handleCronList → operatorloop.IdleRecheck(server, gathered.LoopWindows). HTTP path by inspection only (see Deferred Findings) -->

### Behavioral Correctness

- [x] A-006 R1: The last valid line wins across decorated and plain forms, and an exit-zero decorated outcome follows clean bookkeeping without failure notes or push. <!-- verified: plain/decorated/split-wins cases; TestExecSuccessRecordsOutcomeAndNoNote with a `• outcome:` final line -->
- [x] A-007 R2: Exit failures, lost runs, probe failures, and quiet checks still climb. No-outcome runs still participate in failure streaks and rate counting. <!-- verified: TestLoopLadderFailureStreakClimbs, TestLoopLadderMissingOutcomeResets (IsLoopFailureOutcome + countsTowardRate) -->
- [x] A-008 R4: The capped fire retains the existing schedule reason and rung. Muting and in-flight runs still suppress evaluation until eligibility returns. <!-- verified: TestLoopIdleRecheckCapsSchedule muted / run-in-flight / at-crossing cases -->
- [x] A-009 R5: The CLI listing remains disk-derived with its existing columns and wire shape. Session liveness retains its ladder-only estimate. <!-- verified: no CLI, cronEntryToJSON, or sessions/operatorstate.go change -->

### Scenario Coverage

- [x] A-010 R1: Tests exercise both incident tails, arbitrary chunking, CRLF, an unterminated line, and the wrapper's clean-run path. <!-- verified: "incident bullet"/"incident split", single-byte writes, "split wrapped" CRLF, unterminated final lines, Exec clean-run test -->
- [x] A-011 R3: Tests exercise a future crossing, a missed crossing after a daemon gap, settlement, a missing epoch, an active sibling, and done, paused, and untracked panes. <!-- verified: TestPendingIdleRecheck table; overdue firing in TestLoopIdleRecheckCapsSchedule and the tick test -->
- [x] A-012 R5: A tick-level test fires the loop with the ladder at maximum backoff and confirms a subsequent ledger observation settles the crossing. <!-- verified: TestTickLoopIdleRecheckAtMaximumBackoff; real-ledger settlement in TestIdleRecheckReadsCurrentLedger -->

### Edge Cases & Error Handling

- [x] A-013 R1: Embedded prose labels, word-prefixed labels, empty payloads, and non-bullet mid-line list markers are rejected. Oversized lines cannot grow capture storage without bound. <!-- verified: midline prose/markers, prefix word, empty cases; TestOutcomeCaptureSkipsOversizedLine -->
- [x] A-014 R3: Empty or malformed check timestamps leave the crossing pending. A check at the crossing settles it. <!-- verified: "missing last check", "malformed last check", "check at crossing" cases -->
- [x] A-015 R4: An absent or later recheck deadline leaves the existing ladder deadline in effect. <!-- verified: "zero crossing", "later crossing" cases -->
- [x] A-016 R5: A nil recheck seam or unavailable state or pane data falls back to the loop ladder. <!-- verified: nil-seam tick pass, missing-ledger IdleRecheck, len(windows)==0 early return -->

### Code Quality

- [x] A-017: Naming, errors, and structure follow surrounding Go code and keep parsing and deadline logic readable. <!-- verified: `just lint` 0 issues; regex is dense but table-tested -->
- [x] A-018: Capture, eligibility, sibling detection, and deadline selection use focused functions and existing utilities where applicable. <!-- verified: finishLine/take, livePaneItem/itemDone/paneMismatch reuse, shared hasActiveSibling, loopNextFire -->
- [x] A-019: The seams compose the existing tick, operator, and HTTP paths. <!-- verified: Deps.LoopIdleRecheck → loopSeams; wireOperatorLoop; ServerFacts.LoopWindows reused by the API -->
- [x] A-020: Tmux interaction uses `internal/tmux` and subprocess execution uses timed `exec.CommandContext` with explicit arguments. <!-- verified: no new subprocess; pane data from cron's tmux.ListWindows enumeration, socket via tmux.SocketPath -->
- [x] A-021: Existing typed discriminants and outcome constructors are reused for the existing closed sets. <!-- verified: tmux.AgentState constants; outcomeRunFailedPrefix + outcomeNoOutcomeLine + outcomeSeparator; FireSchedule -->
- [x] A-022: The recheck derives from durable inputs and evaluator time without introducing stored timers, background writes, or a database. <!-- verified: ledger last_check_at + tmux epochs, read per tick; no new state -->
- [x] A-023: Verification covers the changed backend behavior and supplies the evidence available within apply for the sequencer's PR. <!-- verified: `just lint` clean; `just test-backend` passes (api, cmd/rk, cron, operator, operatorloop) -->
- [x] A-024: Colocated Go tests exercise the changed contracts through the repository recipes. <!-- verified: colocated tests per package; the API projection join is untested (see Deferred Findings) -->
- [x] A-025: Timing bounds and stored outcome tokens reuse named constants. <!-- verified: maxOutcomeLineBytes, cronIdleRecheckTimeout, idleFloor, outcome prefix constants -->
- [x] A-026: API wiring reuses the existing cron list route and wire schema. <!-- verified: handleCronList only; cronEntryToJSON unchanged -->
- [x] A-027: Comments document invariants and cross-file contracts without narrating implementation or citing change IDs. <!-- verified: no change IDs; the stale "(T010's gatherer…)" reference was removed -->

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Derive next-fire changes in the live cron API. Keep the CLI disk-derived and keep its columns. | The CLI currently reports last fire and has no next-fire projection. The API already owns live next-fire facts. | S:80 R:90 A:95 D:90 |
| 2 | Confident | Keep up to 64 KiB for a physical stdout line and ignore oversized lines. The last valid outcome still wins. | The brief asks for a one-line summary, and this cap bounds memory even for a long stream without line breaks. | S:65 R:85 A:85 D:70 |
| 3 | Certain | Reuse cron's live pane enumeration for the ledger join and share the operator check's active-sibling rule. | The tick and API already list windows with typed pane states and epochs. Reuse avoids extra tmux enumeration. | S:80 R:85 A:95 D:90 |
| 4 | Certain | Represent a missing recheck as zero time. Compare the crossing directly with the ledger timestamp. | The evaluator already owns current time, and the intake calls for overdue crossings to remain pending. | S:95 R:85 A:90 D:90 |
| 5 | Confident | Keep the command help's existing plain outcome example. | The help contains no regex and the brief asks launchers for the plain form. | S:70 R:90 A:80 D:70 |

5 assumptions (3 certain, 2 confident, 0 tentative).

## Deletion Candidates

- `app/backend/internal/cron/loop.go:119-122` `LoopRung.Due` — Evaluate's loop branch now computes due-ness from `loopNextFire`; the method's only remaining caller is `loop_test.go:120`.

## Deferred Findings

- should-fix — `app/backend/internal/operatorloop/exec.go:66,466` — the trailing-decoration strip runs even when no opener was captured, so a payload's own closing markup is cut: an outcome ending in a backticked id (``outcome: nudged `sx-ka` ``) loses its closing backtick, `outcome: merged **PR 41**` records `merged **PR 41`, and `outcome: fixed __init__` records `fixed __init`. Strip the closer only when it balances the captured opener.
- should-fix — `app/backend/internal/cron/loop.go:111-117` / `app/backend/internal/operator/check_pane.go:446` — only a successful check's `last_check_at` settles a crossing, so a fire that cannot complete a check keeps the loop due on every 30 s tick. Persistent `check-failed` (snapshot or ledger-write failure while the ledger still loads) re-fires the check every tick, skipping the 3→24 m probe-failure backoff, until the 30/h rate cap. After that, and on any server already at the cap with an idle crossing pending, a `rate-capped` line plus `slog.Warn` is written every tick instead of once per min gap. The intake expects an overdue crossing to fire "once".
- should-fix — `app/backend/api/cron.go:271-273` — `handleCronList` calls `operatorloop.IdleRecheck` directly instead of through a `Server` seam like `cronFactsFn`, so no api test exercises the loop next-fire cap; the HTTP projection is verified only by inspection.
- scope — `docs/specs/cron.md:339-341` — the Operator Loop schedule paragraph still says every non-`no change` line (including `run-failed`, `run-lost`, `check-failed`) resets the ladder and does not mention the idle-floor cap; the intake (Impact, Assumption 17) asked to bring it in line, but no plan task covers it and hydrate writes only `docs/memory/`.
