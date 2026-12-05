# Plan: Cron one-shot timer (`once` schedule kind)

**Change**: 261205-nq9p-cron-one-shot-timer
**Intake**: `intake.md`

## Requirements

### Cron: schema and due math

#### R1: The `once` schedule kind
The cron schema SHALL accept a fourth schedule kind `once` carrying `at`, an absolute fire time in
unix seconds. Kind `once` MUST have `at > 0`; a non-zero `at` on any other kind MUST be rejected (a
stored `at: 0` there is the absent value and is dropped on the next write); a `run: operator-loop`
entry MUST NOT use kind `once`; a `once` entry MUST NOT carry `wake_on`. Validation MUST NOT compare
`at` with the clock.

- **GIVEN** an entry file with `schedule: { kind: once, at: 1796475600 }` whose time has passed
- **WHEN** the file is loaded
- **THEN** the entry loads without a diagnostic
- **AND** an entry with `kind: once` and no `at`, `kind: every` with a non-zero `at`, or
  `kind: once` with a `wake_on` block is skipped with an `entry-invalid` diagnostic

#### R2: Due once, spent after one receipt
A `once` entry SHALL be due when its time has passed and it is not spent. Every line the tick writes
for a one-shot is a receipt carrying `at`, the entry's fire time. The entry is spent when the log
holds a line with its id and its `at` that is not marked `pending`. A line with another `at` (a
removed entry that had the same id, or this entry under an earlier schedule) or with no `at` MUST NOT
spend it. A spent entry MUST NOT fire again. `cron.Add` MUST NOT assign an id that still has lines in
the log. When the log exists but cannot be read, a one-shot MUST be held back (not fired) and
`cron.Add` MUST refuse to assign an id, since both facts live only in the log.

- **GIVEN** a `once` entry with `at` 10 minutes ago and an empty log
- **WHEN** the evaluator runs
- **THEN** one fire is emitted with reason `schedule`
- **GIVEN** the same entry with a receipt whose outcome is `delivered`, `failed: x`, `skipped-busy`,
  `skipped-absent`, `notified-absent`, `respawn-failed: x`, `rate-capped` or a session resume's
  `respawned: …`
- **WHEN** the evaluator runs
- **THEN** no fire is emitted and a `once-spent` diagnostic is recorded
- **GIVEN** the same entry whose only receipt is a `respawned` line marked `pending`
- **WHEN** the evaluator runs
- **THEN** the entry is due again
- **GIVEN** an entry with an old `delivered` line under its id that carries a different `at`, or none
- **WHEN** the evaluator runs after its time
- **THEN** it fires
- **GIVEN** a due `once` entry and a log file that cannot be read
- **WHEN** a tick runs
- **THEN** the entry does not fire and a `once-history-unreadable` diagnostic is recorded

#### R3: Late fire, mute and no hold bound
A one-shot that fell due while no tick ran SHALL fire on the next tick. A muted one-shot SHALL stay
and fire once unmuted if its time has passed. A one-shot's fire MUST carry `DueAt = now`, so the
`when-idle` hold never expires.

- **GIVEN** a `once` entry whose time passed 3 hours ago, never fired
- **WHEN** the evaluator runs
- **THEN** it fires with `DueAt` equal to the evaluation time
- **GIVEN** a muted `once` entry whose time has passed
- **WHEN** the evaluator runs
- **THEN** it does not fire and is not spent; after unmute it fires

### Cron: tick

#### R4: Removal after the fire is logged
After the tick logs a spending receipt for a `once` entry it SHALL remove the entry under the
entry-file lock, guarded so an entry whose schedule or creator changed is left alone. A spent entry
found at the start of a later tick (crash between append and removal, or a busy entry lock) SHALL be
removed without a second fire; while the entry is in the file its receipts MUST be exempt from the
log trim, including when the tolerant load skips the entry or its stored kind or time is missing or
invalid (the exemption is keyed on the stored id alone), and when the file cannot be decoded nothing
is trimmed. Orphan expiry MUST be skipped while the log cannot be read. A held fire (`when-idle`, busy pane) logs nothing and keeps the entry. A respawn command
(argv) that succeeds delivers nothing, so its line MUST be marked `pending` and the entry kept. A
session resume without an argv types the payload itself, so its `respawned` line MUST settle the
timer.

- **GIVEN** a due `once` entry and an idle target
- **WHEN** a tick runs
- **THEN** one `delivered` line is appended and the entry is gone from the entry file
- **GIVEN** a `once` entry with a `delivered` line still in the entry file
- **WHEN** a tick runs
- **THEN** the deliverer is not called and the entry is removed
- **GIVEN** a due `once` entry with `if_absent: respawn`, a respawn argv, and an absent target
- **WHEN** a tick runs and the command succeeds
- **THEN** a `respawned` line marked `pending` is logged and the entry stays; the next tick delivers
  and removes it
- **GIVEN** a due `once` entry with `if_absent: respawn`, a closed session target and no argv
- **WHEN** a tick runs and the session is resumed
- **THEN** the `respawned` line is not pending, the entry is removed, and no second delivery follows
- **GIVEN** a spent `once` entry whose removal is held up, and a log that grows past its cap
- **WHEN** the log is trimmed and the next tick runs
- **THEN** the receipt is still in the log and the entry is removed without a second fire

#### R5: The log line carries the name, the lateness and the timer's time
Every line the tick writes for a `once` entry SHALL carry the entry's `name`, its `at`, and, when the
tick ran after `at`, `late` (whole seconds past `at`), all taken from the entry the tick evaluated
for that fire. A line that is not the disposition of a fire (a transcribed operator run, an expiry)
MUST NOT carry these fields.

- **GIVEN** a `once` entry named "re-check" whose time passed 600 s before the tick
- **WHEN** the tick logs its outcome
- **THEN** the line has `"name":"re-check"` and `"late":600`

### Cron: store, CLI, API, MCP

#### R6: Default delivery policy
`cron.Add` SHALL store `deliver: when-idle` for a `once` entry added with an empty deliver. An
explicit policy MUST be kept.

- **GIVEN** `rk cron add "x" --in 20m --role r`
- **WHEN** the entry is stored
- **THEN** it has `deliver: when-idle`
- **AND** with `--deliver immediate` it has `deliver: immediate`; a `--every` entry with no
  `--deliver` still stores `immediate`

#### R7: `--in` and `--at` on `rk cron add` and `rk cron edit`
`--in <duration>` SHALL resolve to `at = now + duration` when the command runs. `--at <time>` SHALL
accept RFC 3339 only (two-digit fields, a zone that is `Z` or an offset within a day) and MUST be in
the future. The two join the mutually exclusive schedule flags and do not combine with `--wake-on`.
Bad values are usage errors (exit 2). `edit` replaces the schedule and keeps the stored `deliver`.

- **GIVEN** the clock at T
- **WHEN** `rk cron add "x" --in 20m --role r` runs
- **THEN** the stored schedule is `{kind: once, at: T+1200}` and the receipt reads
  `<id> x [once <RFC 3339 of T+1200> -> role:r]`
- **WHEN** `--in 0s`, `--at yesterday`, `--at <past RFC 3339>`, `--at 2030-01-01T9:25:00Z`,
  `--at 2030-01-01T09:25:00+24:60`, `--in 5m --every 1h`, or `--in 5m --wake-on agent-state-change`
  is passed
- **THEN** the command exits with a usage error and writes nothing

#### R8: List, derive and API shapes
`rk cron list` SHALL render a one-shot as `once <RFC 3339>` and `--json` SHALL carry
`schedule.at`. `DeriveEntry` SHALL report `NextFire = at` unless the entry is spent.
`GET /api/cron` SHALL carry `schedule.at`, and each delivery SHALL carry `late` and a name that
falls back to the log line's own name. `POST /api/cron/create` and `/edit` SHALL accept kind `once`
with exactly one of the keys `at` (unix seconds, future) or `in` (positive Go duration, resolved on
the server), judged by key presence and not by value (an explicit `null` counts as present);
anything else is 400, as is either key on another kind.

- **GIVEN** a body `{"schedule":{"kind":"once","in":"20m"}, ...}`
- **WHEN** posted to `/api/cron/create` at time T
- **THEN** the response is 201 with `schedule.at == T+1200` and `deliver == "when-idle"`
- **AND** a body with both keys (even `at: 0` or `in: ""`), neither, or a past `at` is 400

#### R9: MCP `cron_add` inputs
The `cron_add` policy row SHALL expose `in` (`--in`) and `at` (`--at`), and its description SHALL
name them among the schedule inputs. The drift guards MUST pass.

- **GIVEN** an MCP client
- **WHEN** it calls `cron_add` with `{server, prompt, in: "20m", role}`
- **THEN** the receipt's `schedule` starts with `once `

### UI and docs

#### R10: Cron List, dialog and Cron Log
The Cron List SHALL describe a one-shot as `once at <local date and time>`. The create/edit dialog
SHALL offer a Once kind with an `in` duration input, and a one-shot MUST stay editable (an empty
`in` in edit mode keeps the stored time). The Cron Log SHALL append `· <duration> late` when
`late >= 60`. `when-idle` on a one-shot SHALL read without the 2h bound.

- **GIVEN** the Cron List with a one-shot due in 12 minutes
- **WHEN** it renders
- **THEN** the schedule cell reads `once at …` and the next cell reads `in 12m`
- **GIVEN** the dialog in create mode
- **WHEN** the user picks Once, types `20m` and a prompt, and submits
- **THEN** `POST /api/cron/create` is called with `schedule: {kind: "once", in: "20m"}`

#### R11: Skill topic, spec and explainer
`rk skill cron` (and its site mirror), `docs/specs/cron.md`, `docs/specs/mcp.md` and
`docs/site/cron-schedule-kinds.md` SHALL document the one-shot: flags, the one-fire rule, the
`when-idle` default, late fire, and removal. The explainer goes from four mechanisms to five.

- **GIVEN** `rk skill cron`
- **WHEN** an agent reads it
- **THEN** it finds `--in` and `--at`, and that the entry is removed after its first logged outcome

### Non-Goals

- A bare `--once` flag, the `plan-done` wake event and the events file — G2
- `wake_on` on a one-shot — a held or respawn-answered wake fire uses up its edge without delivering;
  an event that stays pending is G2's design
- An MCP client and `--host` — G3, G4
- Keeping a fired one-shot as a finished row — settled at intake (removed; the log keeps the record)

### Design Decisions

#### One receipt spends a one-shot
**Decision**: Any line the tick logs for a `once` entry spends it unless the line is marked `pending`, which only a successful respawn command's line is. The tick then removes the entry.
**Why**: The plan defines due as "the delivery log shows no fire"; a retry could paste the text twice; the Cron Log line keeps the failure visible. A respawn command delivers nothing, so the payload is still owed; a session resume types the payload itself and so settles the timer.
**Rejected**: Retrying `failed` on the next tick — unbounded on a permanent failure and can double-paste. Keying the exception on the `respawned` outcome text — the session resume uses the same text after delivering.
*Introduced by*: 261205-nq9p-cron-one-shot-timer

#### A receipt is bound to its timer by `at`
**Decision**: Each one-shot line carries the entry's `at`; only a line with the entry's id and that `at` is its receipt. New entries are not given an id that still has log lines, and receipts of entries still in the file are exempt from the log trim.
**Why**: Entry ids are four characters and reused; an edit can turn an entry with a delivery history into a one-shot, and its `rescheduled` line can fail to append. Binding by `at` makes all three harmless without depending on log order.
**Rejected**: Cutting the history at the newest `rescheduled` line — it breaks when that append fails and does nothing for a reused id.
*Introduced by*: 261205-nq9p-cron-one-shot-timer

#### A one-shot's hold never expires
**Decision**: A `once` fire carries `DueAt = now`, opting out of the 2h `when-idle` hold bound.
**Why**: With `DueAt = at`, a one-shot that came due during a long outage and found its target busy would be logged `held-expired` and dropped.
**Rejected**: Keeping the bound for on-time fires only — two behaviours for one kind.
*Introduced by*: 261205-nq9p-cron-one-shot-timer

#### Removal is a sweep keyed on the log
**Decision**: The tick removes spent one-shots in a sweep over the loaded entries after the dispositions, reading the in-tick log mirror.
**Why**: One code path covers removal after this tick's fire and recovery after a crash or a busy entry lock.
**Rejected**: Removing inline at each append site — several sites, and no recovery path.
*Introduced by*: 261205-nq9p-cron-one-shot-timer

## Tasks

### Phase 1: Core (internal/cron)

- [x] T001 Add `ScheduleOnce`, `Schedule.At`, and the validation rules to `app/backend/internal/cron/schema.go`; tests in `schema_test.go` <!-- R1 -->
- [x] T002 Add `onceSpent`/`onceDue`/`ValidateOnceTime` in a new `app/backend/internal/cron/once.go` with `once_test.go` <!-- R2 -->
- [x] T003 Wire `once` into `Evaluate` (`evaluate.go`): spent skip before mute, due case with `dueAt = now`; tests in `evaluate_test.go` <!-- R2 R3 -->
- [x] T004 Add `Name`/`Late` to `LogLine` (`log.go`); stamp them and add the removal sweep in `tick.go`; tests in `tick_test.go` <!-- R4 R5 -->
- [x] T005 Default `when-idle` in `store.go` `tx.add`; `DeriveEntry` case in `derive.go`; tests <!-- R6 R8 -->

### Phase 2: Surfaces (backend)

- [x] T006 `--in`/`--at` in `app/backend/cmd/rk/cron_add.go` and `cron_edit.go` (shared `cronScheduleFromFlags`), deliver default handling, summary in `cron.go`, `at` in `cron_list.go`; help text; tests <!-- R7 R8 -->
- [x] T007 `at`/`in` on the schedule body, `at` on the read shape, `late` and name fallback on deliveries in `app/backend/api/cron.go`; tests in `api/cron_test.go` <!-- R8 -->
- [x] T008 `in`/`at` args and description on the `cron_add` row in `app/backend/internal/mcp/policy.go`; e2e call in `cmd/rk/mcp_e2e_test.go` <!-- R9 -->

### Phase 3: Frontend

- [x] T009 [P] `app/frontend/src/api/client.ts` types; `src/lib/cron-schedule.ts` (`describeSchedule`, `describeDeliver`); Once kind in `src/components/cron-create-dialog.tsx`; late suffix in `cron-log.tsx`; kind passed in `cron-entry-detail-sheet.tsx`; Vitest tests <!-- R10 -->
- [x] T010 [P] Playwright e2e for creating a one-shot in an existing cron spec, and the demo spec `app/frontend/tests/demo/cron-once.demo.ts` <!-- R10 -->

### Phase 4: Docs

- [x] T011 [P] `app/backend/cmd/rk/skill/cron.md` + `docs/site/skill/cron.md`; `docs/specs/cron.md`; `docs/specs/mcp.md` <!-- R11 -->
- [x] T012 [P] Fifth panel and retitle in `docs/site/cron-schedule-kinds.md`; the `docs/specs/index.md` row <!-- R11 -->
- [x] T013 Run the gates: `just lint`, `just test-backend`, frontend type check, `just test-frontend`, the touched e2e spec <!-- R1 R2 R3 R4 R5 R6 R7 R8 R9 R10 R11 -->

### Phase 5: Rework (review cycle 1)

- [x] T014 Bind receipts to the timer: `LogLine.At`/`Pending`, `onceSpent` on id + `at`, pending only on the argv respawn branch in `tick.go`; tests for the session resume, the respawn command, a reused id and an earlier schedule <!-- R2 R4 R5 --> <!-- rework: a session resume already types the payload; a reused id or a failed `rescheduled` append spent a new timer -->
- [x] T015 Exempt receipts of loaded one-shots from the log trim (`appendLogKeeping`, `trimLog`), no trim on an edit's append, and `takenIDs` from the log in `store.go`; tests <!-- R2 R4 --> <!-- rework: log rotation dropped a receipt while removal was held up -->
- [x] T016 Reject `wake_on` on a `once` entry in `schema.go` and as a usage error on `add`/`edit`; remove the wake tests <!-- R1 R7 --> <!-- rework: a held or respawn-answered wake fire used up its edge -->
- [x] T017 Key-presence `at`/`in` on the API schedule body; strict `ParseOnceTime` and `OnceTimePattern` shared with the MCP row; `DiagOnceRemoveFailed` <!-- R7 R8 R9 --> <!-- rework: zero-valued keys slipped past the both/neither rule; time.Parse took a one-digit hour and a +24:60 offset -->
- [x] T018 Hide Once for the operator-loop entry in `cron-create-dialog.tsx`; require Once outside the `before` pass in `tests/demo/cron-once.demo.ts`; update the skill topic, cron spec and explainer heading <!-- R10 R11 -->
- [x] T019 Hold one-shots back and refuse id allocation while the log is unreadable (`readLogStrict`, `EvalInput.LogUnreadable`, `store.go`); raw-message key presence for `at`/`in` in `api/cron.go` so an explicit null is rejected; tests <!-- R2 R8 --> <!-- rework: an unreadable log read as empty history; a null key decoded like an omitted one -->
- [x] T020 Shared `onceReceiptKeeper` so an edit's append trims with the same exemption; rotation test driven through `Tick`; no Once kind in the dialog for an entry with a wake trigger; qualify the CLI help and the spec's respawn paragraph <!-- R4 R10 R11 -->

### Phase 6: Rework (review cycle 3)

- [x] T021 Build the one-shot set from the raw entry file (`loadOnceTimers`, `onceTimers.isReceipt`, `appendLogSparing`) and use the one set for stamping and for the trim exemption in `tick.go` and `edit.go`; skip orphan expiry while the log is unreadable; `DiagLogUnreadable`; narrow the spec's respawn sentence to a respawn command; tests <!-- R2 R4 R11 --> <!-- rework: an entry the tolerant load skipped lost its receipt on an edit's trim; orphan expiry used the created_by.at fallback on an unreadable log; two loops built the same id-to-entry map -->

### Phase 7: Rework (cycle 4, continued at the user's request)

- [x] T022 Stamp receipts from the tick's evaluated entries (`stampOnce`); key the trim exemption on stored ids alone (`loadStoredEntryIDs`, `storedEntryIDs.keepsReceipt`) in `tick.go` and `edit.go`; narrow the spec's unreadable-log summary; tests <!-- R4 R5 --> <!-- rework: a sibling the file could not decode left a fired timer's line unstamped; a one-shot missing its time lost its receipt on a trim -->

- [x] T023 Stamp only the dispositions of a fire, from the fire's own entry (`stampOnce(line, fire.Entry, now)` behind `appendFireLine` in `tick.go`); a transcribed operator-run line carries no one-shot fields; test <!-- R5 --> <!-- rework: a transcribed run line under a reused id was stamped as a new timer's receipt -->

## Execution Order

- T001 → T002 → T003 → T004 → T005 → T006/T007/T008
- T009, T010 and T012 depend only on the wire contract in the intake (§ 6, § 8) and can run beside Phase 1–2

## Acceptance

### Functional Completeness

- [x] A-001 R1: `once` with `at` validates; a non-zero `at` on another kind, a loop entry with `once`, and `once` with `wake_on` are rejected; a passed time still loads — Stored schedules validated the revised `at` rules, operator-loop exclusion, past-time load and `wake_on` exclusion.
- [x] A-002 R2: `onceSpent` counts only a non-pending line with the entry's id and its `at`; `cron.Add` skips ids that still have log lines — Receipt matching and ID allocation tests passed. With a write-only log, Add refused allocation and orphan cleanup retained the re-armed timer. One delivery followed after log access and the pane recovered.
- [x] A-003 R3: a one-shot fire carries `DueAt = now`; a muted one-shot is neither fired nor spent — The late-fire and mute/unmute evaluator tests passed.
- [x] A-004 R4: the tick removes a spent one-shot under the entry lock with the schedule/creator guard — When the file was re-armed during target resolution, the original delivery was logged with its original time. The replacement stayed until its own deadline and fired once.
- [x] A-005 R5: one-shot log lines carry `name`, `at` and `late` — The delayed operator-run record and the orphan-expiry record both had empty one-shot fields. A timer that reused the retired run’s entry ID stayed scheduled and fired once at its deadline. The receipt contained the firing timer’s own fields.
- [x] A-006 R6: `cron.Add` stores `when-idle` for a one-shot with an empty deliver — The store and create-route tests verified default and explicit policies.
- [x] A-007 R7: `--in`/`--at` exist on `add` and `edit`, exclusive with the other schedule flags — The shared add/edit parser counts all six flags. Timestamp validation is covered under A-018.
- [x] A-008 R8: list summary and JSON, `DeriveEntry`, and the API read/write shapes carry the one-shot — The valid create and edit cases still return 201 and 200. The regression cases for explicit null keys return 400 on both routes.
- [x] A-009 R9: the `cron_add` row exposes `in` and `at`; drift guards pass — The MCP schema, Cobra drift guard and real `cron_add` call passed. The end-to-end test initially timed out before the cron call and passed unmodified with `GOMAXPROCS=2`.
- [x] A-010 R10: Cron List sentence, dialog Once kind, Cron Log late suffix, unbounded `when-idle` wording — All 24 dialog tests passed, including the case that hides Once for entries with a wake trigger. The one-shot browser test passed. The quiet-server refresh issue remains deferred.
- [x] A-011 R11: skill topic (both copies), cron spec, MCP spec and the explainer document the one-shot, including which respawn settles the timer — The spec distinguishes command respawn from session resume and now names all three operations held when history is unreadable.

### Behavioral Correctness

- [x] A-012 R6: repeating kinds still store `immediate` when `--deliver` is not given — The CLI add tests verified the repeating default.
- [x] A-013 R7: the schedule-flag exclusion message names all six flags — The exclusion diagnostic lists all six flags.

### Scenario Coverage

- [x] A-014 R2: tests cover each spending outcome, the pending respawn line, a reused id and an entry's earlier schedule — The outcome matrix and receipt-binding tests passed for final outcomes, pending respawn, reused IDs and an earlier schedule.
- [x] A-015 R4: tick tests cover deliver-and-remove, skip-if-busy removal, held keeps, absent dispositions, respawn command then deliver, session resume settling the timer, crash recovery, busy entry lock, and a receipt surviving the log trim — The tick disposition, recovery and rotation tests passed. The unreadable-log regression also verified that orphan cleanup defers expiry.
- [x] A-016 R3: evaluator tests cover the late fire and mute then unmute — The late-fire evaluator test and the mute-then-unmute test passed.
- [x] A-017 R10: an e2e test creates a one-shot through the dialog and sees its row — The browser test created the entry and displayed its row after the fixture emitted a sessions event. All 15 tests in the touched spec passed with a 60-second per-test timeout.

### Edge Cases & Error Handling

- [x] A-018 R7: non-positive `--in`, unparsable, malformed or past `--at`, and `--wake-on` with a one-shot are usage errors that write nothing — The CLI matrix rejected invalid durations, past times, a one-digit hour, an out-of-range offset and the conflicting wake flag. The CLI and MCP share the timestamp pattern.
- [x] A-019 R8: API `in`+`at` keys together (whatever their values), neither, bad `in`, past `at`, and either key on another kind are 400 — The create and edit handlers returned 400 for `at: null` beside a valid `in` and for `in: null` on a repeating schedule. The create matrix also rejected a lone null, wrong types, zero, empty, past and missing inputs.
- [x] A-020 R4: a spent one-shot whose removal failed is never fired again, including after the log is trimmed — Receipts survived rotation with the stored `at` or kind temporarily missing. Restoring the entry led to cleanup without a second delivery. A corrupt entry file also deferred trimming.

### Code Quality

- [x] A-021 Pattern consistency: new code follows the naming and structure of the surrounding cron code — The implementation extends the existing cron evaluator, transaction, CLI and API structures. Go lint and the frontend type check passed.
- [x] A-022 No unnecessary duplication: `remove`, `DurationShort`, the shared flag parser and one RFC 3339 pattern are reused — Tick and edit share the stored-ID loader and trim predicate. The rate-cap, delivery and absent-target paths share one helper that stamps the firing entry’s receipt.
- [x] A-023 No magic values: new thresholds, patterns and diagnostics are named constants — The server diagnostic and its test assertions now use `DiagLogUnreadable`. The per-entry hold uses `DiagOnceHistoryUnreadable`.
- [x] A-024 Comments state constraints, not narration; no change IDs or PR numbers in code comments — The receipt-field and respawn-branch comments describe when a successful resume settles the timer and when the tick retains it.
- [x] A-025 New and changed behaviour has tests; tests were run through `just` recipes — The cron package tests and scoped Go lint passed through `just`. The new transcription regression and independent checks for retired entry ID reuse and pre-deadline orphan expiry all passed.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/cron/log.go:57` — Only tests call the exported `AppendLog` wrapper. Production tick and edit writers call `appendLogSparing`. The wrapper can move to a test helper.

## Deferred Findings

- should-fix — `app/frontend/tests/e2e/mobile-cron-tabs.spec.ts:739` — The browser test emits a sessions event after creation. On a quiet server the cron list can still show stale rows until navigation because unchanged session snapshots are suppressed. Refresh the mounted list on cron changes and exercise that path in the browser test.
- should-fix — `app/backend/internal/mcp/policy.go:616` — The shared duration pattern for `in` rejects fractional values such as `1.5h` that the CLI and HTTP API accept. Align the pattern with Go duration syntax or document the narrower MCP input.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | `once-spent` is the diagnostic reason for a skipped spent entry | Matches the existing kebab-case reasons (`run-in-flight`, `anchor-unavailable`) | S:60 R:90 A:80 D:75 |
| 2 | Confident | The spent check runs before the muted check | Removal of a spent entry must not depend on its mute state | S:60 R:85 A:75 D:70 |
| 3 | Confident | The removal sweep runs before the orphan GC pass | The GC's `remove` then finds nothing and skips; no ordering hazard | S:60 R:90 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
