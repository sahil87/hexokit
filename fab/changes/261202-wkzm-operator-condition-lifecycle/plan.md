# Plan: Operator Condition Lifecycle (answered instructions, reminder ladder, quiet-run streak, in-run notify dedupe)

**Change**: 261202-wkzm-operator-condition-lifecycle
**Intake**: `intake.md`

> Binding source: `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-operator-quiet-runs.md`
> § Decisions, § Rules, § Briefs → S1. Review bar (plan Rule 4): **must-fix** = merges, pushes, deletes
> or spawns the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan requirement.
> **Should-fix** = everything else.

All Go paths are under `app/backend/`.

## Requirements

### Operator state: answered instructions

#### R1: Wrapper-written `answered_note_at` field
`operator.TrackedItem` SHALL gain `AnsweredNoteAt string` (`yaml:"answered_note_at,omitempty"`,
`json:"answered_note_at,omitempty"`) declared immediately after `Reported`. Only the run wrapper SHALL
write it, through a new exported `internal/operator` op that uses `Mutate` (the same locked atomic write
path `AddNote` uses). `operator.Check`, the autopilot engine and every `rk operator track`/`adopt` verb
MUST preserve the field unchanged across their writes.

- **GIVEN** an item with `answered_note_at: 2026-12-02T10:00:00Z`
- **WHEN** `operator.Check` runs and rewrites the ledger, or `rk operator track note` appends a note
- **THEN** the item still carries `answered_note_at: 2026-12-02T10:00:00Z`

#### R2: A clean run answers what it was shown
After a run whose launcher actually ran and that ended with exit 0 **and** a non-empty `outcome:` line,
`operatorloop.Exec` SHALL re-read the ledger and, for every item in the judgment set rendered into the
run's brief whose `operator.PendingInstruction(notes)` holds with an instruction `at` ≤ the run record's
`started_at`, set `answered_note_at` to that `at`, never moving it backwards. Failed runs (non-zero exit,
missing outcome, launch failure), lost runs and mechanical-only ends (empty judgment set) SHALL write
nothing.

- **GIVEN** item `a` in the judgment set with a `by: user` note at T0 < started_at
- **WHEN** the launcher exits 0 printing `outcome: nothing to do`
- **THEN** `a.answered_note_at == T0`
- **AND** an item not in the judgment set is untouched

- **GIVEN** the same setup but the launcher exits 1
- **THEN** `answered_note_at` is not written and the note stays a judgment reason on the next run

- **GIVEN** a `by: chat` note on `a` written at T2 > started_at (during the run)
- **WHEN** the run exits cleanly
- **THEN** `answered_note_at` is not advanced to T2 (it holds the newest instruction ≤ started_at, if any) and T2 remains pending

#### R3: judgmentSet only re-adds unanswered-newer instructions
`judgmentSet` SHALL add `pendingNoteReason` for an item only when its pending instruction's `at` is
strictly newer than `answered_note_at` (empty or unparseable `answered_note_at` ⇒ newer). The check's
`note@<at>` condition, `PendingInstruction`'s definition, and the brief's always-shown user/chat notes
SHALL be unchanged.

- **GIVEN** an item whose pending instruction `at` equals `answered_note_at`
- **WHEN** a run is computed for an unrelated change on another item
- **THEN** the item is absent from the judgment set
- **AND** when the item is in the set for another reason, its brief still shows the instruction note

- **GIVEN** a new `by: user` note newer than `answered_note_at`
- **THEN** the item is present with `new user or chat note` (or the check's `note` delta)

#### R4: M1 replay — standing instructions reach at most one run each
A test fixture shaped like M1's `gig` ledger (five items each carrying a standing `by: user` plan note
and no later `by: run` note) replayed through a sequence of fires (`judgmentSet` → simulated clean run →
answered update), each fire carrying an unrelated change on a sixth item, SHALL show each of the five plan
notes in **at most one** run's judgment set.

- **GIVEN** the fixture and ≥ 5 successive fires
- **WHEN** each fire's judgment set is computed and the clean-run answered update applied
- **THEN** each of the five items appears with a note reason in ≤ 1 judgment set

### Operator check: waiting reminder ladder

#### R5: `agent:waiting:aged:<n>` keys carry a ladder index
`trackAgent` SHALL key the waiting-aged condition by a ladder index over thresholds 30 m, 1 h, 2 h, 4 h,
then every +4 h (8 h, 12 h, …): index 0 for held ∈ [30 m, 1 h), 1 for [1 h, 2 h), 2 for [2 h, 4 h), 3 for
[4 h, 8 h), 4 for [8 h, 12 h), 5 for [12 h, 16 h), …. A pure helper with named constants SHALL own the
mapping. `agent:idle:aged` SHALL be unchanged. Legacy 30-minute-bucket keys in `reported` are tolerated
(no migration).

- **GIVEN** a waiting pane held 29 m / 30 m / 59 m / 1 h / 2 h / 4 h / 8 h / 12 h
- **THEN** the aged key is none / `:0` / `:0` / `:1` / `:2` / `:3` / `:4` / `:5`

#### R6: Brief describes lengthening reminders
`internal/operator/brief_rules.md` § Notifications and escalation SHALL state that the check reports
`agent_aged waiting <duration>` again at 30 m, 1 h, 2 h, 4 h and then every 4 h while a prompt stays
unanswered — the reminders lengthen — and that each reminder is re-checked and re-notified with the age;
"never go quiet while a prompt waits on the user" stays. The brief golden file SHALL be regenerated.

- **GIVEN** `rk operator brief` output
- **THEN** it no longer says "every 30 minutes" for waiting reminders and names the ladder

### Operator loop: quiet-run streak

#### R7: Quiet streak stored on the item
`TrackedItem` SHALL gain `Quiet *QuietStreak` (`yaml:"quiet,omitempty"`), declared after
`AnsweredNoteAt`, wrapper-written only and preserved by every other writer, with
`QuietStreak{Kinds map[string]int; Keys []string; At string}` (`kinds`, `keys,omitempty`, `at`): per
reason kind the count of consecutive quiet runs, the item's `Reported` keys at the last quiet run, and that
run's `started_at`.

- **GIVEN** a ledger with a `quiet` map
- **WHEN** Check / track writes the ledger
- **THEN** the map survives unchanged

#### R8: Post-run quiet update
After every clean launched run (R2's condition), for each item in its judgment set the wrapper SHALL:
- mark it **active** when the run added a `by: run` note to it (`at ≥ started_at`, failure notes
  excluded), or the run log contains a self-logged `rk notify` invocation whose `--title` equals the id, or
  a self-logged `rk operator autopilot …` invocation whose argv contains the id → clear `Quiet`;
- otherwise mark it **quiet**: if the reset rule (R9) holds, start from an empty map; then increment
  `Kinds[reasonKind(r)]` once per distinct reason kind the item carried in the judgment set and set
  `Keys = item.Reported`, `At = started_at`.
The answered (R2) and quiet updates SHALL be one locked `Mutate`. Failed/lost runs and mechanical-only ends
SHALL neither increment nor reset.

- **GIVEN** item `a` in the judgment set with reason `agent_aged waiting 1h`
- **WHEN** a clean run leaves no note, notify or autopilot action on `a`
- **THEN** `a.quiet.kinds.agent_aged == previous + 1`
- **AND** when instead the run log shows `rk notify "…" --title a`, `a.quiet` is cleared

#### R9: Suppression at 3 with reset rule and exempt kinds
`judgmentSet` SHALL drop a reason whose kind has `Quiet.Kinds[kind] ≥ quietSuppressAfter` (3), unless the
reset rule holds for the item: `Reported` contains a key not in `Quiet.Keys`, or a `by: user`/`by: chat`
note is newer than `Quiet.At`. These reasons SHALL never be dropped: kind `failed`; `agent_state …→waiting`;
`done` on a `github-pr` item; `pane_death` / `agent_exited` on items not engine-owned; and `mechanical pass escalation` (the engine escalates a row once, so each is already a new fact — supersedes intake Assumption 10 after review). An item whose every
reason is dropped is absent from the set; if the set ends empty the run ends mechanically (no launcher).
Dropped reasons SHALL be returned and recorded on the run record as `suppressed`
(`[{id, kind, reason, quiet}]`).

- **GIVEN** item `a` with `quiet.kinds.agent_aged = 3`, keys ⊇ its Reported, no newer user note
- **WHEN** the next change carries `agent_aged waiting 2h` for `a`
- **THEN** the reason is dropped, recorded as suppressed, and no launcher runs if nothing else remains
- **AND** a new key (e.g. `agent:waiting:aged:3`) or a newer user note brings it back
- **AND** `failed`, `agent_state idle→waiting`, `done` on a github-pr item, and `pane_death` on a non-owned item are never dropped

#### R10: Run record carries judgment and suppressed; Activity shows it
`operatorloop.Record` SHALL gain `Judgment []ChangeRecord` (`json:"judgment,omitempty"`) and
`Suppressed []Suppression` (`json:"suppressed,omitempty"`), written by `mechanicalPhase`. The Activity API
(`api/operator_activity.go` `activityRun`) SHALL pass `suppressed` through, and
`app/frontend/src/components/operator-activity.tsx` SHALL render `suppressed: <kind> after 3 quiet runs`
on that fire's row, once per distinct kind. A fully suppressed fire keeps the `mechanical · N actions`
outcome (cron loop line unchanged).

- **GIVEN** an Activity row whose run record has `suppressed: [{kind: agent_aged, …}]`
- **THEN** the row shows `suppressed: agent_aged after 3 quiet runs`

### rk notify: in-run dedupe

#### R11: Wrapper exports run identity
`launcherEnv` SHALL add `RK_OPERATOR_RUN=<run-id>` and `RK_OPERATOR_SERVER=<server>` (exported constants
beside `RunLogEnv`).

- **GIVEN** a run `r1` on server `s`
- **THEN** the launcher's env contains `RK_OPERATOR_RUN=r1` and `RK_OPERATOR_SERVER=s`

#### R12: Env-gated dedupe in `rk notify`
When `RK_OPERATOR_RUN` and `RK_OPERATOR_SERVER` are both non-empty and `--title` is non-empty, `rk notify`
SHALL dedupe on (server, title, normalised message) — normalise = lowercase, then `\d+[smhd]\b` durations
→ `#`, then remaining digit runs → `#`. State `<state home>/operator/<slug>.notify.json` (same dir/slug as
the server's ledger `<slug>.yaml`; 0600, written via `internal/fsatomic`) maps key →
`{first, last, n}` (n = delivered sends, last = last delivered). A send is allowed when the key is unseen,
`now − last ≥ 24 h` (reset, n restarts), or `now − last ≥ ladder[min(n−1, 3)]` with ladder
30 m · 1 h · 2 h · 4 h. Corrupt/missing/unreadable file ⇒ allow. State is updated only on a delivered
send. Without the env vars or without `--title`, behaviour (and files) SHALL be unchanged.

- **GIVEN** in-run env and two sends `"waiting 45m on #1229"` / `"Waiting 2h on #1230"` with `--title a` 10 minutes apart
- **THEN** the second is suppressed
- **AND** a third 30 m after the first delivered send is allowed; subsequent gaps are 1 h, 2 h, 4 h, 4 h

#### R13: Suppressed send is silent and logged
A suppressed send SHALL NOT POST, SHALL print nothing (under `--json` it prints
`{"delivered":false,"suppressed":true}`), SHALL exit 0, and SHALL append
`notify suppressed: <title> (<n>×)` to the run log at `RK_OPERATOR_RUN_LOG` when set. The `rk notify` help
text SHALL describe the in-run dedupe; the help-dump fixture SHALL be regenerated.

- **GIVEN** a suppressed send
- **THEN** exit 0, empty stdout, the run log gains the line, and no HTTP request is made

### Docs

#### R14: Memory and skill docs updated in the same change
`docs/memory/run-kit/operator-state.md`, `operator-loop.md`, `operator-brief.md` SHALL describe the new
fields and ownership, the ladder, the judgment-set filters, quiet streak, record fields, notify env/dedupe,
and a Design Decision "a clean run answers what it was shown". `docs/site/skill/operator.md` (synced to
`cmd/rk/skill/operator.md`) SHALL be updated only if it states the 30-minute reminder or notify behaviour.
(Hydrate owns memory; apply owns code-adjacent docs: brief rules, help text, skill topic.)

- **GIVEN** the merged change
- **THEN** memory states present truth for each requirement above

### Non-Goals

- S2 (PR projection for every mode, `UNKNOWN` retention, actionable PR transitions, Conflicts rule) and S3 (escalation diagnosis, Needs-you band) — later steps.
- A decision model before runs; changes to the clock backoff ladder or the trigger door.
- New drawer segments, routes, settings, or a `rk operator notify` command.
- Migrating legacy `agent:waiting:aged:<bucket>` keys.

### Design Decisions

#### A clean run answers what it was shown
**Decision**: The run wrapper (Go), not the model, records `answered_note_at` on each judgment-set item after a clean exit (exit 0 + outcome line), for instructions dated at or before the run's start.
**Why**: The model cannot be trusted to write "I saw it" notes (the no-op note the parent plan removed); the wrapper already writes failure notes and knows the run's judgment set.
**Rejected**: Model-written acknowledgement notes (re-introduces no-op notes); clearing `PendingInstruction` itself (would break the drawer's pending marker meaning "no run note since").
*Introduced by*: 261202-wkzm-operator-condition-lifecycle

#### Quiet streak on the ledger item
**Decision**: Per-item, per-reason-kind consecutive quiet-run counts live on the ledger item (`quiet`), wrapper-written under the ledger lock; suppression at 3 until a new condition key or a newer user/chat note.
**Why**: Ledger writes are already lock-serialized with Check; the item is where the judgment set reads from; "no run note, no notify, no autopilot action" is a mechanical no-op definition given the exit contract.
**Rejected**: A sidecar file beside run records (second source to reconcile, no contention benefit).
*Introduced by*: 261202-wkzm-operator-condition-lifecycle

#### Notify dedupe env-gated in `rk notify`
**Decision**: `rk notify` dedupes only inside an operator run (env-gated), keyed on server + title + normalised message, on a 30 m · 1 h · 2 h · 4 h ladder.
**Why**: The brief and chat skill keep their command; outside a run nothing changes.
**Rejected**: A separate `rk operator notify` (changes the brief and skill command surface).
*Introduced by*: 261202-wkzm-operator-condition-lifecycle

## Tasks

### Phase 1: Setup

- [x] T001 Add `AnsweredNoteAt` and `Quiet *QuietStreak` (with the `QuietStreak` type) to `TrackedItem` in `internal/operator/schema.go`, after `Reported`, with doc comments stating wrapper-only ownership; confirm `normalizeItem`/`stateFromMap`/`marshal` in `internal/operator/store.go` round-trip them and that Check's and track verbs' writes preserve them (add a store/track test that a ledger with both fields survives `Check`-style rewrite and `AddNote`). <!-- R1 --> <!-- R7 -->
- [x] T002 [P] Add `RunEnv = "RK_OPERATOR_RUN"` and `ServerEnv = "RK_OPERATOR_SERVER"` constants beside `RunLogEnv` in `internal/operatorloop/runlog.go` and export them from `launcherEnv` in `internal/operatorloop/exec.go` (signature grows to take run id + server); extend `exec_test.go` to assert both. <!-- R11 -->

### Phase 2: Core Implementation

- [x] T003 Replace the 30-minute bucket in `trackAgent` (`internal/operator/check_pane.go`) with a pure `waitingLadderIndex(held time.Duration) int` helper and named ladder constants in `internal/operator/check_conditions.go`; update the comments on `condAgentWaitingAged`, `agentAgedAfter`, `trackAgent`; table-test the helper and the emitted keys in `check_pane_test.go` (29m→none, 30m→0, 59m→0, 1h→1, 2h→2, 4h→3, 8h→4, 12h→5; idle aged unchanged). <!-- R5 -->
- [x] T004 Update `internal/operator/brief_rules.md` § Notifications and escalation for the reminder ladder and regenerate `internal/operator/testdata/brief_golden.md` (via the golden test's update path). <!-- R6 -->
- [x] T005 Add `Judgment []ChangeRecord` and `Suppressed []Suppression` (`Suppression{ID, Kind, Reason string; Quiet int}`) to `Record` in `internal/operatorloop/record.go`. <!-- R10 -->
- [x] T006 Rework `judgmentSet` in `internal/operatorloop/judgment.go`: answered filter on the pending-note add (strictly newer than `AnsweredNoteAt`); quiet-streak drop at `quietSuppressAfter = 3` with the reset rule and the never-suppressed table; return `(set, suppressed)`. Update callers and `judgment_test.go` table cases (answered ⇒ absent; newer ⇒ present; failed run ⇒ present; standing instruction still in brief when present for another reason; 3 quiet ⇒ dropped; new key ⇒ back; newer user note ⇒ back; each exempt kind kept). <!-- R3 --> <!-- R9 -->
- [x] T007 In `mechanicalPhase` (`internal/operatorloop/exec.go`) record `Judgment` and `Suppressed` on the run record alongside `Pass`. <!-- R10 --> <!-- R9 -->
- [x] T008 Add the locked ledger op in `internal/operator` (e.g. `RecordRunEnd(statePath string, startedAt string, items []RunItemResult) error` or equivalent, via `Mutate`) that applies answered (never backwards; only instructions ≤ startedAt) and quiet updates (reset-rule, increment per distinct kind, set Keys/At; or clear on active) to listed ids, skipping removed items; unit-test it in `internal/operator`. <!-- R2 --> <!-- R8 -->
- [x] T009 Add a run-log scanner in `internal/operatorloop` (e.g. `runlog_scan.go`) that parses the self-logged `argv:` lines (`shellq`-quoted, written by `formatInvocation`) and reports, per item id, whether an `rk notify … --title <id>` (also `--title=<id>`) or an `rk operator autopilot …` invocation naming the id occurred; test against `formatInvocation` output. <!-- R8 -->
- [x] T010 Wire the post-run update in `Exec` (`internal/operatorloop/exec.go`): when the launcher ran and `!res.Failed`, re-read the record (judgment, started_at), compute per-item active/quiet from the ledger notes (`by: run`, non-failure, `at ≥ started_at`) and the run-log scan, and call the T008 op (best-effort: log on error, never fail the run). Add the `notes.go` loop-side helper beside `NoteFailure`. <!-- R2 --> <!-- R8 -->
- [x] T011 Implement the notify dedupe: a testable helper (e.g. `internal/operatorloop/notifydedupe.go` with injectable clock + path) for normalisation, ladder decision, 24 h reset, tolerant load, `fsatomic` 0600 save; resolve the path from the server's ledger path (`operator.StatePathForServer` → replace `.yaml` with `.notify.json`). Wire into `cmd/rk/notify.go`: gate on both env vars + `--title`; suppressed ⇒ no POST, no output (`--json` ⇒ `{"delivered":false,"suppressed":true}`), append `notify suppressed: <title> (<n>×)` to `RK_OPERATOR_RUN_LOG`; record only delivered sends. Add `Suppressed bool \`json:"suppressed,omitempty"\`` to `notifyReceipt`. Update the command's Long help. <!-- R12 --> <!-- R13 -->

### Phase 3: Integration & Edge Cases

- [x] T012 Wrapper integration tests in `internal/operatorloop/exec_test.go`: clean run sets `answered_note_at` for judgment-set items only; failed run (exit 1 / no outcome) writes nothing; note added mid-run (after started_at) stays pending; never moves backwards; mechanical-only end writes nothing; quiet increments on a quiet run and clears when the fake launcher appends a `--title <id>` notify invocation to the run log. <!-- R2 --> <!-- R8 -->
- [x] T013 M1 replay test: synthetic `gig`-shaped fixture under `internal/operatorloop/testdata/` (five items with standing `by: user` plan notes + a sixth item with a fresh change each fire), replay ≥ 5 fires through `judgmentSet` + the answered/quiet update; assert each plan note is in ≤ 1 judgment set. <!-- R4 -->
- [x] T014 Notify dedupe tests (helper + `cmd/rk` level): ladder spacing 30m/1h/2h/4h/4h, normalisation cases, 24 h reset, corrupt file ⇒ allow, no env ⇒ no file and POST happens, no title ⇒ untouched, failed POST ⇒ no state update, suppressed ⇒ exit 0, no stdout, run-log line, `--json` receipt. <!-- R12 --> <!-- R13 -->
- [x] T015 Activity: add `Suppressed` to `activityRun` in `api/operator_activity.go` (+ test in `operator_activity_test.go`); add the field to the run type in `app/frontend/src/api/client.ts`; render `suppressed: <kind> after 3 quiet runs` (deduped per kind) on the row in `app/frontend/src/components/operator-activity.tsx`; unit test in `operator-activity.test.tsx`. <!-- R10 -->
- [x] T016 Regenerate the `rk help-dump` fixture for the notify help change (`cmd/rk/help_dump_test.go` update path) and update `docs/site/skill/operator.md` → `cmd/rk/skill/operator.md` only if they state the 30-minute reminder / notify behaviour (use the repo's sync recipe). <!-- R13 --> <!-- R14 -->

### Phase 4: Polish

- [x] T017 Run gates: `just lint`, `just test-backend`, `just test-frontend` (and `cd app/frontend && npx tsc --noEmit`); fix failures. <!-- R14 -->

## Execution Order

- T001 blocks T006, T008; T005 blocks T007; T006 blocks T007, T013; T008 + T009 block T010; T010 blocks T012, T013; T002 blocks T011's env-gate tests.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `TrackedItem.AnsweredNoteAt` exists after `Reported`, omitempty, documented as wrapper-only, and survives Check and track writes (test).
- [x] A-002 R2: A clean launched run sets `answered_note_at` for judgment-set items with an instruction ≤ started_at, via a locked `Mutate`; never backwards.
- [x] A-003 R3: `judgmentSet` adds `pendingNoteReason` only for instructions strictly newer than `answered_note_at`; `PendingInstruction` and the `note@` condition are unchanged.
- [x] A-004 R4: The `gig`-shaped replay test asserts each of five plan notes reaches ≤ 1 run.
- [x] A-005 R5: Waiting-aged keys follow the 0-based ladder index over 30m·1h·2h·4h then +4h; idle aged unchanged.
- [x] A-006 R6: `brief_rules.md` describes the lengthening reminders; brief golden regenerated and passing.
- [x] A-007 R7: `TrackedItem.Quiet` (`kinds`, `keys`, `at`) exists after `AnsweredNoteAt`, omitempty, wrapper-only, preserved by other writers.
- [x] A-008 R8: Post-run quiet update increments per distinct kind on quiet items and clears on run note / notify `--title <id>` / autopilot action; failed and mechanical-only ends leave it untouched.
- [x] A-009 R9: Reasons with quiet ≥ 3 are dropped unless reset (new key / newer user|chat note); exempt kinds never dropped; an all-dropped set ends mechanically.
- [x] A-010 R10: Run record carries `judgment` and `suppressed`; Activity API and UI render `suppressed: <kind> after 3 quiet runs`.
- [x] A-011 R11: Launcher env contains `RK_OPERATOR_RUN` and `RK_OPERATOR_SERVER`.
- [x] A-012 R12: `rk notify` dedupes only with both env vars + `--title`, with the specified normalisation, ladder, 24 h reset, tolerant load, 0600 fsatomic state beside the ledger, updated only on delivery.
- [x] A-013 R13: Suppressed sends exit 0 silently (or the `--json` suppressed receipt), make no POST, and log `notify suppressed: <title> (<n>×)`; help text + help-dump fixture updated. (help-dump has no committed golden — `help_dump_test.go` dumps the live tree — so only the Long text changes.)
- [x] A-014 **N/A**: memory files are the hydrate stage's (plan R14: "Hydrate owns memory"); verify at hydrate. R14: Memory files (operator-state, operator-loop, operator-brief) describe the new behaviour including the Design Decision "a clean run answers what it was shown".

### Behavioral Correctness

- [x] A-015 R3: A standing instruction no longer starts a run every fire, yet is still shown in briefs that include the item for another reason.
- [x] A-016 R5: An unanswered prompt re-enters a run at 30 m, 1 h, 2 h, 4 h, 8 h, … (not every 30 m).

### Scenario Coverage

- [x] A-017 R2: Tests cover clean, failed (exit≠0 and no outcome), mid-run note, never-backwards, mechanical-only.
- [x] A-018 R9: Tests cover 3-quiet suppression, new-key reset, newer-user-note reset, and each exempt kind.
- [x] A-019 R12: Tests cover ladder spacing, normalisation, corrupt file, no env, no title, failed POST.

### Edge Cases & Error Handling

- [x] A-020 R2: Ledger write failures in the post-run update are logged and never change the run's recorded outcome or exit; an item removed mid-run is skipped.
- [x] A-021 R12: A corrupt, missing or unreadable dedupe file never blocks a send and never makes `rk notify` exit non-zero.
- [x] A-022 R5: Legacy bucket keys in `reported` cause no error.

### Code Quality

- [x] A-023 Pattern consistency: New code follows the surrounding operator/operatorloop patterns (seams via package vars, `Mutate` for ledger writes, `fsatomic` for state files).
- [x] A-024 No unnecessary duplication: Existing utilities reused (`PendingInstruction`, `reasonKind`, `Mutate`, `shellq`, `fsatomic`, `StatePathForServer`).
- [x] A-025 No magic numbers: ladder thresholds, `quietSuppressAfter`, 24 h reset are named constants.
- [x] A-026 Comments state constraints/why only; no change IDs or narration.
- [x] A-027 New `switch` statements over typed enums pass `exhaustive` (`just lint` clean).
- [x] A-028 Every subprocess call (if any added) uses `exec.CommandContext` with a timeout.

### Security

- [x] A-029 R12: The dedupe file is created 0600 under the state home; the path derives from the server's ledger path, never from unvalidated input.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- PR body: `No recording: internal operator loop behavior` plus the validation (plan Rule 6).

## Deletion Candidates

- `app/backend/internal/operatorloop/notifydedupe.go:AppendRunLogLine` — repeats `AppendInvocation`'s absolute-path check + O_APPEND open/write in `runlog.go`; one shared append helper would serve both.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Mechanical-only ends (no launcher) write neither answered nor quiet state | No brief was rendered, so nothing was "shown"; intake § 1 | S:75 R:85 A:80 D:75 |
| 2 | Confident | Answered + quiet updates share one locked `Mutate`, best-effort (logged on error) | Same write path as failure notes; a ledger hiccup must not turn a clean run into a failure | S:70 R:85 A:80 D:70 |
| 3 | Confident | Dedupe file path = ledger path with `.yaml` → `.notify.json` via `operator.StatePathForServer` | Plan: `<state home>/operator/<slug>.notify.json`; the ledger's slug derivation is the one owner | S:70 R:85 A:75 D:70 |
| 4 | Tentative | Run-log notify detection accepts `--title <id>` and `--title=<id>`; autopilot detection = argv starts `rk operator autopilot` and contains the id as an arg | Plan names signals but not parse; self-log is the mechanical source | S:55 R:85 A:60 D:55 |
| 5 | Confident | `rk operator track`'s own writes need no code change beyond typed-field preservation (verified by test) | Track loads typed items and writes them back under `Mutate` | S:65 R:80 A:70 D:70 |

5 assumptions (0 certain, 4 confident, 1 tentative).
