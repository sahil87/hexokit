# Plan: Cron one-shot timer (`once` schedule kind)

**Change**: 261205-nq9p-cron-one-shot-timer
**Intake**: `intake.md`

## Requirements

### Cron: schema and due math

#### R1: The `once` schedule kind
The cron schema SHALL accept a fourth schedule kind `once` carrying `at`, an absolute fire time in
unix seconds. Kind `once` MUST have `at > 0`; `at` on any other kind MUST be rejected; a
`run: operator-loop` entry MUST NOT use kind `once`. Validation MUST NOT compare `at` with the clock.

- **GIVEN** an entry file with `schedule: { kind: once, at: 1796475600 }` whose time has passed
- **WHEN** the file is loaded
- **THEN** the entry loads without a diagnostic
- **AND** an entry with `kind: once` and no `at`, or `kind: every` with an `at`, is skipped with an
  `entry-invalid` diagnostic

#### R2: Due once, spent after one logged outcome
A `once` entry SHALL be due when its time has passed and it is not spent. It is spent when its
schedule history (own log lines newer than its newest `rescheduled` line) holds a line whose outcome
does not start with `respawned`. A spent entry MUST NOT fire again, by schedule or by `wake_on`.

- **GIVEN** a `once` entry with `at` 10 minutes ago and an empty log
- **WHEN** the evaluator runs
- **THEN** one fire is emitted with reason `schedule`
- **GIVEN** the same entry with a `delivered`, `failed: x`, `skipped-busy`, `skipped-absent`,
  `notified-absent`, `respawn-failed: x` or `rate-capped` line
- **WHEN** the evaluator runs
- **THEN** no fire is emitted and a `once-spent` diagnostic is recorded
- **GIVEN** the same entry whose only line is `respawned`
- **WHEN** the evaluator runs
- **THEN** the entry is due again
- **GIVEN** an entry with old `delivered` lines followed by a `rescheduled` line
- **WHEN** the evaluator runs after its new time
- **THEN** it fires (lines before `rescheduled` do not count)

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
After the tick logs a spending outcome for a `once` entry it SHALL remove the entry under the
entry-file lock, guarded so an entry whose schedule or creator changed is left alone. A spent entry
found at the start of a later tick (crash between append and removal, or a busy entry lock) SHALL be
removed without a second fire. A held fire (`when-idle`, busy pane) logs nothing and keeps the entry.

- **GIVEN** a due `once` entry and an idle target
- **WHEN** a tick runs
- **THEN** one `delivered` line is appended and the entry is gone from the entry file
- **GIVEN** a `once` entry with a `delivered` line still in the entry file
- **WHEN** a tick runs
- **THEN** the deliverer is not called and the entry is removed
- **GIVEN** a due `once` entry with `if_absent: respawn` whose target is absent
- **WHEN** a tick runs and the respawn succeeds
- **THEN** a `respawned` line is logged and the entry stays; the next tick delivers and removes it

#### R5: The log line carries the name and the lateness
Every line the tick writes for a `once` entry SHALL carry the entry's `name` and, when the tick ran
after `at`, `late` (whole seconds past `at`).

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
accept RFC 3339 only and MUST be in the future. The two join the mutually exclusive schedule flags.
Bad values are usage errors (exit 2). `edit` replaces the schedule and keeps the stored `deliver`.

- **GIVEN** the clock at T
- **WHEN** `rk cron add "x" --in 20m --role r` runs
- **THEN** the stored schedule is `{kind: once, at: T+1200}` and the receipt reads
  `<id> x [once <RFC 3339 of T+1200> -> role:r]`
- **WHEN** `--in 0s`, `--at yesterday`, `--at <past RFC 3339>`, or `--in 5m --every 1h` is passed
- **THEN** the command exits with a usage error and writes nothing

#### R8: List, derive and API shapes
`rk cron list` SHALL render a one-shot as `once <RFC 3339>` and `--json` SHALL carry
`schedule.at`. `DeriveEntry` SHALL report `NextFire = at` unless the entry is spent.
`GET /api/cron` SHALL carry `schedule.at`, and each delivery SHALL carry `late` and a name that
falls back to the log line's own name. `POST /api/cron/create` and `/edit` SHALL accept kind `once`
with exactly one of `at` (unix seconds, future) or `in` (positive Go duration, resolved on the
server); anything else is 400.

- **GIVEN** a body `{"schedule":{"kind":"once","in":"20m"}, ...}`
- **WHEN** posted to `/api/cron/create` at time T
- **THEN** the response is 201 with `schedule.at == T+1200` and `deliver == "when-idle"`
- **AND** a body with both `in` and `at`, neither, or a past `at` is 400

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
- An MCP client and `--host` — G3, G4
- Keeping a fired one-shot as a finished row — settled at intake (removed; the log keeps the record)

### Design Decisions

#### One logged outcome spends a one-shot
**Decision**: Any logged outcome other than `respawned…` spends a `once` entry, and the tick removes it.
**Why**: The plan defines due as "the delivery log shows no fire"; a retry could paste the text twice; the Cron Log line keeps the failure visible.
**Rejected**: Retrying `failed` on the next tick — unbounded on a permanent failure and can double-paste.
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

## Execution Order

- T001 → T002 → T003 → T004 → T005 → T006/T007/T008
- T009, T010 and T012 depend only on the wire contract in the intake (§ 6, § 8) and can run beside Phase 1–2

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `once` with `at` validates; the three rejection rules hold; a passed time still loads
- [ ] A-002 R2: `onceDue`/`onceSpent` implement the due and spent rules, scoped by `ScheduleHistory`
- [ ] A-003 R3: a one-shot fire carries `DueAt = now`; a muted one-shot is neither fired nor spent
- [ ] A-004 R4: the tick removes a spent one-shot under the entry lock with the schedule/creator guard
- [ ] A-005 R5: one-shot log lines carry `name` and `late`
- [ ] A-006 R6: `cron.Add` stores `when-idle` for a one-shot with an empty deliver
- [ ] A-007 R7: `--in`/`--at` exist on `add` and `edit`, exclusive with the other schedule flags
- [ ] A-008 R8: list summary and JSON, `DeriveEntry`, and the API read/write shapes carry the one-shot
- [ ] A-009 R9: the `cron_add` row exposes `in` and `at`; drift guards pass
- [ ] A-010 R10: Cron List sentence, dialog Once kind, Cron Log late suffix, unbounded `when-idle` wording
- [ ] A-011 R11: skill topic (both copies), cron spec, MCP spec and the explainer document the one-shot

### Behavioral Correctness

- [ ] A-012 R6: repeating kinds still store `immediate` when `--deliver` is not given
- [ ] A-013 R7: the schedule-flag exclusion message names all six flags

### Scenario Coverage

- [ ] A-014 R2: tests cover each spending outcome, the `respawned` exception and the `rescheduled` cut
- [ ] A-015 R4: tick tests cover deliver-and-remove, skip-if-busy removal, held keeps, absent dispositions, respawn-then-deliver, crash recovery, busy entry lock
- [ ] A-016 R3: evaluator tests cover the late fire, mute then unmute, and `once` with `wake_on`
- [ ] A-017 R10: an e2e test creates a one-shot through the dialog and sees its row

### Edge Cases & Error Handling

- [ ] A-018 R7: non-positive `--in`, unparsable or past `--at` are usage errors that write nothing
- [ ] A-019 R8: API `in`+`at` together, neither, bad `in`, past `at` are 400
- [ ] A-020 R4: a spent one-shot whose removal failed is never fired again

### Code Quality

- [ ] A-021 Pattern consistency: new code follows the naming and structure of the surrounding cron code
- [ ] A-022 No unnecessary duplication: `ScheduleHistory`, `remove`, `DurationShort` and the shared flag parser are reused
- [ ] A-023 No magic values: new outcome prefixes, thresholds and diagnostics are named constants
- [ ] A-024 Comments state constraints, not narration; no change IDs or PR numbers in code comments
- [ ] A-025 New and changed behaviour has tests; tests were run through `just` recipes

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | `once-spent` is the diagnostic reason for a skipped spent entry | Matches the existing kebab-case reasons (`run-in-flight`, `anchor-unavailable`) | S:60 R:90 A:80 D:75 |
| 2 | Confident | The spent check runs before the muted check | Removal of a spent entry must not depend on its mute state | S:60 R:85 A:75 D:70 |
| 3 | Confident | The removal sweep runs before the orphan GC pass | The GC's `remove` then finds nothing and skips; no ordering hazard | S:60 R:90 A:80 D:75 |

3 assumptions (0 certain, 3 confident, 0 tentative).
