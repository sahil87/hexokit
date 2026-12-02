# Plan: Operator Conflict Sweep (every queue item's PR projected, UNKNOWN is not an observation, actionable PR transitions, Conflicts rule)

**Change**: 261202-dt2l-operator-conflict-sweep
**Intake**: `intake.md`

> Step S2 of `fab/plans/sahil/26-12-02-operator-quiet-runs.md` (main checkout:
> `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-operator-quiet-runs.md`). Its Decisions
> table and Rules bind. **Review bar (quote in every review dispatch):** must-fix = merges, pushes,
> deletes or spawns the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan
> requirement. Should-fix = everything else.
>
> All Go paths are under `app/backend/`. Run tests only through `just` recipes (`just lint`,
> `just test-backend`).

## Requirements

### Autopilot: PR projection for every merge mode

#### R1: Q1 projects the PR of a done queue item in every mode
Rule Q1 (`record-done`) SHALL match a done queue item whose `scope.pr_tracked` is empty whatever its
merge mode, and its executor SHALL track that item's PR the way it does for `merge-auto` today: nothing
while the branch has no PR, the marker alone (`merged` / `closed`) for a PR that already ended, and one
`github-pr` ledger item for an open PR.

- **GIVEN** a done `cherry-pick-ladder` queue item `a` whose branch has open PR #41
- **WHEN** an autopilot pass runs
- **THEN** the ledger gains `pr-41` (kind `github-pr`, `scope.item: a`), `a`'s `pr_tracked` is `pr-41`,
  and the pass reports `ActPRTracked`
- **AND** the same holds for a `stacked-prs` item and for a `merge-auto` item

#### R2: The projected item's `then` follows the source item's mode
The `then` of a newly projected `pr-<n>` item SHALL be
`merge-auto: ready and merge this PR when its required checks are green` when the source queue item's
mode is `merge-auto`, and
`watch: route conflicts and red checks to the authoring agent; merge only on the user's word` for
`cherry-pick-ladder` and `stacked-prs`. A `github-pr` item that already tracks the same repo and PR is
reused and its `then` is left as it is. The engine SHALL NOT rewrite `then` when a queue item's mode
changes later.

- **GIVEN** a done `stacked-prs` item with open PR #42
- **WHEN** the pass projects it
- **THEN** `pr-42` has the `watch: …` `then`, `check_every: 5m`, the five probe fields
  (`state`, `mergedAt`, `mergeable`, `isDraft`, `mergeStateStatus`) and the `github-pr` `done_when`

#### R3: The surrounding projection rules hold in every mode
The id collision rule (`pr-<n>`, else `pr-<repo base>-<n>`, else `-2`, `-3`, …; never a queue item's
id), the `pr_tracked` marker, the no-PR retry, the once-only escalations for a missing repo or branch
and a failed lookup, and the refusal when the source item left the engine file SHALL be unchanged and
SHALL apply in every mode. The engine SHALL NOT ready, arm, merge, close or edit a PR. A PR-tracking
escalation (no repo, no branch, a failed PR or repo lookup, no PR number) SHALL reach the pass result's
escalations only the first time its key is recorded on the item; the lookup itself stays retried on
every pass. (A pass escalation is always judgment, so a repeated one would start a model run per pass.)
The PR a queue item is marked with SHALL be the PR of that item's branch: the lookup SHALL confirm the
returned PR's head branch equals the item's branch (`gh pr view <ref>` reads an all-digit ref as a PR
number), and on a mismatch SHALL write no ledger item and no marker and escalate once.

- **GIVEN** a done `cherry-pick-ladder` item whose PR was projected on an earlier pass
- **WHEN** another pass runs
- **THEN** no second ledger item is written and no `gh pr view` is issued for that item
- **GIVEN** a done `cherry-pick-ladder` item whose branch has no PR
- **WHEN** a pass runs
- **THEN** nothing is written and the marker stays empty, so the next pass looks again
- **GIVEN** a done item on branch `41` whose own PR is #92, while PR #41 is open on another branch
- **WHEN** a pass runs
- **THEN** no `pr-41` item is written, the marker stays empty, and one escalation names the mismatch
- **GIVEN** a done `cherry-pick-ladder` item with no recorded branch
- **WHEN** two passes run
- **THEN** the first pass's result carries the escalation and the second pass's result carries none,
  while the marker stays empty

### Operator check: `UNKNOWN` is not an observation

#### R4: `UNKNOWN` keeps the stored value
When a successful probe's new value for the top-level field `mergeable` or `mergeStateStatus` is the
string `UNKNOWN` and the item's stored `last` already holds a value for that field, the check SHALL
keep the stored value for that field before comparing. If nothing else moved, the probe is not a
delta: `unchanged` is incremented, no `CheckDelta` is emitted and `updated_at` is not touched
(`checked_at` and the failure reset apply as for any successful probe). If another field moved, the
delta SHALL list only the fields that moved. The rule keys on the field name and value, not the item
kind. It SHALL apply to both paths that store a successful observation: the check's probe
(`applyProbeOutcome`) and `operator.Observe` (`rk operator track observe`), through one shared helper.

- **GIVEN** a `github-pr` item whose `last.mergeable` is `MERGEABLE`
- **WHEN** one probe reads `UNKNOWN` and the next reads `MERGEABLE`
- **THEN** neither check emits a delta for the item and `unchanged` goes up by two
- **GIVEN** `last` is `{state: OPEN, mergeStateStatus: BLOCKED}`
- **WHEN** a probe reads `{state: MERGED, mergeStateStatus: UNKNOWN}`
- **THEN** the delta's fields are exactly `state`, and `last.mergeStateStatus` stays `BLOCKED`
- **GIVEN** `last.mergeStateStatus` is `CLEAN`
- **WHEN** `rk operator track observe` records `mergeStateStatus: UNKNOWN`
- **THEN** `last.mergeStateStatus` stays `CLEAN`, so a later probe reading `BLOCKED` is `CLEAN`→`BLOCKED`

#### R5: A first probe stores `UNKNOWN`; other fields are untouched
When the stored `last` has no value for the field, `UNKNOWN` SHALL be stored as read. A later real
value is then an ordinary change from `UNKNOWN`. A field other than the two SHALL never be retained.

- **GIVEN** an item with an empty `last`
- **WHEN** its first probe reads `mergeable: UNKNOWN`
- **THEN** `last.mergeable` is `UNKNOWN` and the first-probe delta is emitted as today
- **GIVEN** a field `state` whose new value is the string `UNKNOWN`
- **WHEN** the probe is applied
- **THEN** the value is stored and reported as a change

### Operator loop: actionable PR transitions

#### R6: The run record carries the `changed` delta's field changes
A run record's change entry (`ChangeRecord`) SHALL carry the from/to values of its item's `changed`
delta as an optional `fields` object (`omitempty`, the `operator.FieldChange` shape), written when the
fire persists the run record. Reason strings (`changed <field names>`) SHALL be unchanged. A record
without `fields` SHALL read without error.

- **GIVEN** a fire whose check reports `changed` on `pr-41` with `mergeable` `MERGEABLE`→`CONFLICTING`
- **WHEN** the run record is persisted
- **THEN** its `changes[]` entry for `pr-41` has reason `changed mergeable` and
  `fields.mergeable = {from: "MERGEABLE", to: "CONFLICTING"}`

#### R7: A `changed` reason on a `github-pr` item is judgment only for an actionable transition
`judgmentSet` SHALL add a `changed` reason on a `github-pr` item only when at least one of its field
changes is actionable per this table. A non-actionable `changed` reason stays in the run record's
`changes` and the check record, and is absent from `judgment`.

| Field | To | Condition |
|---|---|---|
| the delta is marked `first` (the item's `last` was empty when the probe was applied) | any | — |
| `state` | any | — |
| `isDraft` | any | — |
| `mergeable` | `CONFLICTING` | — |
| `mergeStateStatus` | `DIRTY` | — |
| `mergeStateStatus` | `CLEAN`, `UNSTABLE`, `HAS_HOOKS` | — |
| `mergeStateStatus` | `BLOCKED` | `from` is `CLEAN`, `UNSTABLE` or `HAS_HOOKS` |
| `mergeStateStatus` | `BEHIND` | the source queue item's mode is `merge-auto` (R8) |

`mergedAt` alone, `mergeable` to anything but `CONFLICTING`, and any other `mergeStateStatus` move are
not actionable. The table SHALL be implemented as data plus one predicate, with GitHub's values as
named constants. The first row is exact, not inferred: the check SHALL mark a `changed` probe delta
`first` when the item's stored `last` was empty as the outcome was applied (`CheckDelta.First`, emitted
as `"first": true` in the `changed` delta's JSON only when set, so existing output is byte-identical
otherwise), and the run record's change entry SHALL carry it (`first`, `omitempty`). A null `from` on an
item whose `last` was not empty is not a first probe: it goes through the table rows like any other
move (so `mergeStateStatus` null→`BEHIND` under a ladder source is not judgment). The field names
`state`, `isDraft` and `mergedAt` SHALL each exist once as a named constant shared by the table and
`internal/autopilot`'s probe-field list.

- **GIVEN** a ladder-sourced `pr-41` whose `last` is `{state: OPEN}` and a probe that adds `mergeStateStatus: BEHIND`
- **WHEN** `judgmentSet` runs
- **THEN** the delta is not `first`, no table row matches, and `pr-41` is not in the judgment set
- **GIVEN** `pr-41` with `fields.mergeStateStatus = {from: "BLOCKED", to: "CLEAN"}`
- **WHEN** `judgmentSet` runs
- **THEN** `pr-41` is in the judgment set with its `changed` reason
- **GIVEN** `pr-41` with only `fields.mergeable = {from: "UNKNOWN", to: "MERGEABLE"}`
- **WHEN** `judgmentSet` runs
- **THEN** `pr-41` is not in the judgment set, and a fire with no other judgment ends
  `mechanical · <n> actions` without a model call

#### R8: `BEHIND` is actionable only under a `merge-auto` source item
`judgmentSet` SHALL receive the queue entries the wrapper already loads. A PR item's source is the
queue item named by its `scope.item`; the `BEHIND` row applies when that entry's merge mode is
`merge-auto`. A missing `scope.item`, a source absent from the queue entries, or no queue entries at
all SHALL read as not `merge-auto`. The scope key SHALL be one shared exported constant used by both
`internal/autopilot` and `internal/operatorloop`.

- **GIVEN** `pr-41` (`scope.item: a`), `a` queued in `merge-auto`, `mergeStateStatus` `CLEAN`→`BEHIND`
- **WHEN** `judgmentSet` runs
- **THEN** `pr-41` is in the judgment set
- **GIVEN** the same move with `a` queued in `cherry-pick-ladder`, or with `a` not in the queue
- **WHEN** `judgmentSet` runs
- **THEN** `pr-41` is not in the judgment set

#### R9: Missing field data and unlisted fields fail open
A `changed` reason on a `github-pr` item whose change entry has no `fields` SHALL be judgment. A change
to a field other than `state`, `mergedAt`, `isDraft`, `mergeable`, `mergeStateStatus` SHALL be
judgment.

- **GIVEN** a run record written without `fields` (an older binary) with reason `changed mergeable`
- **WHEN** `judgmentSet` runs
- **THEN** the item is in the judgment set
- **GIVEN** a hand-tracked `github-pr` item with `fields.reviewDecision = {from: "REVIEW_REQUIRED", to: "APPROVED"}`
- **WHEN** `judgmentSet` runs
- **THEN** the item is in the judgment set

#### R10: A `changed` reason that reaches judgment on a `github-pr` item is never quiet-suppressed
A `changed` reason on a `github-pr` item that passed R7/R9 SHALL NOT be dropped by the quiet streak,
whatever the item's `quiet.kinds[changed]` count.

- **GIVEN** `pr-41` with `quiet.kinds.changed = 3` and no new condition key or user note
- **WHEN** a `changed` reason with `mergeable` →`CONFLICTING` arrives
- **THEN** `pr-41` is in the judgment set and no `Suppression` is recorded for it

### Operator brief and chat skill

#### R11: A `watch:` projection carries no merge authority
`brief_rules.md` § Confirmation tiers SHALL state that a `pr-<n>` item carrying `then: watch: …` was
projected for a `cherry-pick-ladder` or `stacked-prs` queue item, carries no merge authority, and
needs a `by: user`/`by: chat` note to be merged or closed, as any non-queue `github-pr` item.
§ Merging SHALL name the `watch:` projection next to the `merge-auto` one.

- **GIVEN** the rendered brief
- **WHEN** a reader looks at § Confirmation tiers
- **THEN** it says a `watch:` item has no merge authority and names the note that grants it

#### R12: A `### Conflicts` subsection routes a conflict to the authoring agent first
`brief_rules.md` SHALL gain `### Conflicts` after the Merging text and before
`### Pre-send validation`, with: the trigger (`mergeable` `CONFLICTING` or `mergeStateStatus` `DIRTY`,
any mode, and only while the PR is `OPEN` and still conflicting — the rule SHALL tell the run to confirm
both live first, because a closed PR can keep `CONFLICTING` in `last` and an author may already have
resolved the conflict: continue only when the lookup reads `state` `OPEN` and `mergeable` `CONFLICTING`,
read once more when `mergeable` is `UNKNOWN`, and otherwise note what was found and stop on the item);
how to find `<base>` — `gh pr view <n> --json baseRefName,state,mergeable`
run **in the item's `scope.repo`** (or with its explicit `--repo <owner/name>`), never in the run's own
working directory, where the same number can be another repo's PR; the authoring pane (the queue item
`scope.item` names, and for an item without `scope.item` — a hand-tracked PR the engine reused — either
a lookup that exists today for "the queue item whose `pr_tracked` is this item", or an explicit
statement that such an item goes to step 2; `scope.item` SHALL NOT be added to a reused item, since it
would hand it the source item's merge authority); step 1 — pane alive and idle → a fix request through Pre-send
validation with the text `PR #<n> conflicts with `origin/<base>`. Fetch, rebase onto `origin/<base>`,
resolve the conflicts, run the tests, and push with `--force-with-lease`.`; step 2 — otherwise the
temporary-worktree resolution, one round; step 3 — then a note and `rk notify`; and the exception that
a `stacked-prs` successor whose predecessor just merged is the re-seat. The existing temporary-worktree
paragraph, the red-check paragraph and the Bounded-retries table SHALL be unchanged. The rules SHALL
stay within `rulesBudget`.

- **GIVEN** the rendered brief
- **WHEN** a reader looks between § Merging and § Pre-send validation
- **THEN** `### Conflicts` is there with the three numbered steps and the re-seat exception

#### R13: The chat skill topic and CLI help say the same
`docs/site/skill/operator.md` SHALL say that the engine tracks every shipped queue item's PR (the
`merge-auto` and `watch:` shapes), that a `watch:` item carries no authority, and that a conflict goes
to the authoring agent first; `app/backend/cmd/rk/skill/operator.md` SHALL be regenerated with
`scripts/sync-skill.sh`. Help text in `cmd/rk/operator_autopilot.go` that states `merge-auto`-only
tracking SHALL be corrected, and any `rk help-dump` fixture that embeds it regenerated. The brief
golden file SHALL match the new rules.

- **GIVEN** the repo after the change
- **WHEN** `scripts/sync-skill.sh` is run again
- **THEN** it produces no diff

### Non-Goals

- S3 (escalation diagnosis, `gh run view --log-failed`, the Needs-you band), R1/R2, M2.
- Any change to merge authority, new probe fields, new triggers, routes, settings or frontend code.
- Changing the quiet streak beyond R10.
- Memory files (`docs/memory/`) — hydrate writes them.

### Design Decisions

#### Field changes ride the run record, not the check record
**Decision**: The `changed` delta's from/to values reach `judgmentSet` through an optional `fields` on
the run record's change entries.
**Why**: `judgmentSet` runs in the wrapper and has only reason strings; the run record is written
before the run window exists, so it is always there when the wrapper starts.
**Rejected**: Reading `<id>.check.json` in the wrapper — `Run` writes it after launching the window (a
race), and a failed check-record write is only a warning. Putting from/to into the reason string —
it would move the brief, Activity and golden files and make the reason a parse target.
*Introduced by*: 261202-dt2l-operator-conflict-sweep

#### An actionable PR transition is a new fact
**Decision**: A `changed` reason that reaches judgment on a `github-pr` item is exempt from the quiet
streak.
**Why**: `changed` is an event with no condition key in `reported`, so `operator.QuietReset` never
fires for it; three quiet runs would otherwise hide a later conflict or a `merge-auto` merge point.
The transition table already removes the repeats the streak exists for.
**Rejected**: Exempting only the conflict rows — a suppressed merge point stalls a `merge-auto` queue,
which costs more than an extra run on a real state move.
*Introduced by*: 261202-dt2l-operator-conflict-sweep

#### Tracking is not authority
**Decision**: Every mode's PR is projected; the `then` text differs by mode and is never authority.
**Why**: A conflict under a ladder or a stack hurts as much as under `merge-auto`; authority stays
with the source queue item's mode and the user's notes.
**Rejected**: Projecting with one `then` for all modes — a run reading `merge-auto: …` on a ladder PR
could take it for permission.
*Introduced by*: 261202-dt2l-operator-conflict-sweep

## Tasks

### Phase 1: Setup

- [x] T001 Export one scope-key constant for the projected PR's source queue item (`"item"`) from `internal/operator` (beside the other scope helpers in `internal/operator/scope.go`), and make `internal/autopilot/prtrack.go` use it in place of its unexported `scopeSourceItem` <!-- R8 -->

### Phase 2: Core Implementation

- [x] T002 [P] `internal/autopilot/rules.go`: drop the mode test from `needsPRTrack` (any item with an empty `pr_tracked`); update its comment, the `ruleTable` doc comment and `recordDone`'s comment in `internal/autopilot/execute.go` <!-- R1 -->
- [x] T003 `internal/autopilot/prtrack.go`: add the `watch:` `then` constant and choose `then` in `newPRTrackItem` from the source item's mode (the mode `modeOf` reads); update the file's comments that say `merge-auto` only <!-- R2 -->
- [x] T004 `internal/autopilot/prtrack_test.go`: replace `TestRecordDoneProjectsNothingOutsideMergeAuto` with per-mode projection tests — `then` text per mode, scope, marker, `ActPRTracked`; idempotent second pass; collision rule and merged/closed marker and no-PR retry under a non-`merge-auto` mode; reuse leaves an existing item's `then` alone <!-- R1 R2 R3 -->
- [x] T005 [P] `internal/operator/check_probe.go`: in `applyProbeOutcome`, retain the stored value for `mergeable` / `mergeStateStatus` when the new value is `UNKNOWN` and a stored value exists, before the comparison; named constants for the two field names and the value; keep the function focused (extract a helper) <!-- R4 R5 -->
- [x] T006 `internal/operator/check_probe_test.go`: `MERGEABLE`→`UNKNOWN`→`MERGEABLE` is zero deltas with `unchanged` counting; first probe stores `UNKNOWN`; `UNKNOWN` retained while `state` moves reports only `state`; the same for `mergeStateStatus`; another field reading `UNKNOWN` is not retained; `updated_at` untouched on a retained-only probe <!-- R4 R5 -->
- [x] T007 `internal/operatorloop/record.go` + `runner.go`: add optional `fields` to `ChangeRecord` and fill it from the item's `changed` delta when the fire persists the run record (reason strings unchanged); test in `internal/operatorloop/record_test.go` or `runner_test.go` that the record round-trips with and without `fields` <!-- R6 -->
- [x] T008 `internal/operatorloop/judgment.go` + `exec.go`: add the transition table (data + one predicate, GitHub values as named constants), make the `changed` branch for `github-pr` items use it with the change entry's `fields`, pass the queue entries into `judgmentSet` for the `BEHIND` row (source = `scope.item`), keep missing `fields` and unlisted fields as judgment <!-- R7 R8 R9 -->
- [x] T009 `internal/operatorloop/judgment.go`: add a `changed` reason on a `github-pr` item to `neverSuppressed` and update its comment <!-- R10 -->
- [x] T010 `internal/operatorloop/judgment_test.go`: table test over every row of R7 in both directions, `BEHIND` with a `merge-auto` source / a ladder source / no source, a `changed` reason without `fields`, an unlisted field, a first probe, and an actionable transition on an item whose `changed` quiet count is 3; fix existing tests for the new `judgmentSet` signature <!-- R7 R8 R9 R10 -->

### Phase 3: Integration & Edge Cases

- [x] T011 Loop integration test in `internal/operatorloop` (and `internal/autopilot` where the projection half needs its harness): a `cherry-pick-ladder` item done → `pr-<n>` with the `watch:` `then` → the probe flips to `CONFLICTING` → a run is launched and its judgment set carries the `changed` reason; an `UNKNOWN` flip → the fire is `no change` and no run is launched <!-- R1 R4 R7 -->
- [x] T012 `internal/operator/brief_rules.md`: the `watch:` authority sentence in § Confirmation tiers, the `watch:` sentence in § Merging's `merge-auto` bullet, the `### Conflicts` subsection; extend `internal/operator/brief_test.go` (`TestBriefRules_ProjectedPRItemAuthority` or a sibling) and regenerate `internal/operator/testdata/brief_golden.md` with `UPDATE_GOLDEN` <!-- R11 R12 -->
- [x] T013 `docs/site/skill/operator.md` Merging paragraphs (every mode tracked, `watch:` has no authority, conflicts go to the authoring agent first), then `scripts/sync-skill.sh`; correct any `merge-auto`-only tracking sentence in `app/backend/cmd/rk/operator_autopilot.go` help and regenerate any `rk help-dump` fixture that embeds changed help <!-- R13 -->

### Phase 4: Polish

- [x] T014 Run `just lint` and `just test-backend` from the repo root; fix every failure this change causes <!-- R1 R4 R7 R12 -->

### Phase 5: Rework (review cycle 1)

- [x] T015 `internal/autopilot/prtrack.go` (+ `prtrack_test.go`): a PR-tracking escalation whose key is already recorded on the item is not appended to the pass result again (the lookup still runs every pass); cover no-branch and failed-lookup under a non-`merge-auto` mode across two passes; do not change `escalateAs` for other callers <!-- R3 -->
- [x] T016 `internal/operator/track.go` (+ `track_test.go`): apply the shared `UNKNOWN` retention helper in `Observe` before the comparison; test `CLEAN` → observed `UNKNOWN` keeps `CLEAN` <!-- R4 -->
- [x] T017 Share `state`, `isDraft`, `mergedAt` as named constants between `internal/operatorloop/judgment.go`'s table and `internal/autopilot/prtrack.go`'s `prTrackFields` (beside `PRFieldMergeable` in `internal/operator`); update the `QueueDone` wait reason in `internal/autopilot/rules.go` so it no longer says `merge-auto` only (fix any test that pins the text) <!-- R7 -->
- [x] T018 `internal/operator/brief_rules.md` § Conflicts: confirm the PR is `OPEN` before either path; the base lookup runs in the item's `scope.repo` and asks for `baseRefName,state`; say what happens for an item without `scope.item` (see R12 — verify which command, if any, shows a queue item's `pr_tracked` before naming it; otherwise say it goes to step 2). Update `brief_test.go` assertions, regenerate the golden file, mirror the wording in `docs/site/skill/operator.md` and re-run `scripts/sync-skill.sh` <!-- R12 -->
- [x] T019 Run `just lint` and `just test-backend`; fix every failure <!-- R3 R4 R12 -->

### Phase 6: Rework (review cycle 2)

- [x] T020 `internal/operator/check.go` + `check_probe.go` (+ `check_probe_test.go`): `CheckDelta.First`, set when the item's `last` was empty as the probe outcome was applied, emitted as `"first": true` in the `changed` delta's JSON only when set (pinned key order kept; it must read back through `ReadCheckRecord`); fix any fixture or golden that pins a first-probe `changed` delta <!-- R7 -->
- [x] T021 `internal/operatorloop/record.go` + `runner.go` + `judgment.go` (+ tests): `ChangeRecord.first` (`omitempty`) filled from the delta; the predicate uses it for the first-probe row and drops the all-null-`from` inference; a record with no `fields` still fails open; add the ladder null→`BEHIND` case and a `first` case to the table test <!-- R7 -->
- [x] T022 `internal/autopilot/prtrack.go` + `gate.go` (+ `prtrack_test.go`): `trackPR` asks for the PR's head branch and refuses a PR whose head branch is not the item's branch (no item, no marker, one escalation through the once-only helper); test a numeric branch name <!-- R3 -->
- [x] T023 `internal/operator/brief_rules.md` § Conflicts: the lookup asks for `baseRefName,state,mergeable` and the run continues only on `OPEN` + `CONFLICTING` (one re-read on `UNKNOWN`), otherwise notes what it found and stops on the item; update `brief_test.go`, the golden file, `docs/site/skill/operator.md`, and re-run `scripts/sync-skill.sh` <!-- R12 -->
- [x] T024 `internal/operator/export.go`: build `NewGitHubPRItem`'s `--json` argument from `githubPRProbeFields` instead of a second hard-coded list; in `internal/autopilot/prtrack_test.go` drop the assertions the three-mode test now duplicates from the earlier `merge-auto` test, keeping that test's distinct ones <!-- R2 -->
- [x] T025 Run `just lint` and `just test-backend`; fix every failure <!-- R3 R7 R12 -->

## Execution Order

- T001 before T003 and T008 (both use the shared constant).
- T007 before T008 (the predicate reads `ChangeRecord.fields`); T008 before T009 and T010.
- T002 and T003 before T004; T005 before T006.
- T011 after T003, T005 and T008. T014 last.

## Acceptance

### Functional Completeness

- [ ] A-001 R1: A done queue item in each of the three modes gets its open PR projected and its `pr_tracked` set; `needsPRTrack` has no mode test — A done ladder item on branch `941` with open PR #92 and no PR #941 remains untracked after two passes.
- [x] A-002 R2: A projected item's `then` is the `merge-auto:` text under `merge-auto` and the exact `watch:` text under the other two modes; a reused item's `then` is untouched
- [ ] A-003 R3: Collision rule, marker values, no-PR retry, once-only escalations and the source-gone refusal behave the same in every mode — PR #41 from a fork branch named `41` passes the head-name check for the source repository’s branch `41` and receives its marker.
- [x] A-004 R4: `UNKNOWN` for `mergeable` / `mergeStateStatus` keeps the stored value; a retained-only probe emits no delta and increments `unchanged`
- [x] A-005 R5: A first probe stores `UNKNOWN`; no other field is ever retained
- [x] A-006 R6: `ChangeRecord` carries optional `fields` filled from the `changed` delta; reason strings are byte-identical to before
- [x] A-007 R7: The transition table is one data table plus one predicate with named constants, and decides judgment for `changed` on `github-pr` items
- [x] A-008 R8: The `BEHIND` row reads the mode from the queue entry `scope.item` names through one shared exported scope-key constant
- [x] A-009 R9: A `changed` reason with no `fields`, and a change to an unlisted field, are judgment
- [x] A-010 R10: A judgment `changed` reason on a `github-pr` item is in `neverSuppressed`
- [x] A-011 R11: § Confirmation tiers states that a `watch:` item carries no merge authority; § Merging names the `watch:` projection
- [x] A-012 R12: `### Conflicts` sits between § Merging and § Pre-send validation with the trigger, the two lookups, the three steps, the exact fix-request text and the re-seat exception
- [x] A-013 R13: `docs/site/skill/operator.md` and the synced `cmd/rk/skill/operator.md` are identical and updated; CLI help no longer says tracking is `merge-auto`-only

### Behavioral Correctness

- [x] A-014 R1: `TestRecordDoneProjectsNothingOutsideMergeAuto` is gone and its replacement asserts projection for the two other modes
- [x] A-015 R7: A non-actionable `changed` reason on a `github-pr` item is absent from `judgment` but present in the run record's `changes`
- [x] A-016 R12: The existing temporary-worktree paragraph, the red-check paragraph and the Bounded-retries table are unchanged

### Scenario Coverage

- [x] A-017 R4: A test shows `MERGEABLE`→`UNKNOWN`→`MERGEABLE` is zero deltas
- [x] A-018 R4: A test shows `state` `OPEN`→`MERGED` with `mergeStateStatus` →`UNKNOWN` reports only `state`
- [x] A-019 R7: A table test covers every row of the transition table in both directions
- [x] A-020 R1: An integration test shows ladder item done → `pr-<n>` (`watch:`) → `CONFLICTING` → run launched with that reason, and an `UNKNOWN` flip → no run
- [x] A-021 R10: A test shows an actionable transition is judgment on an item whose `changed` quiet count is 3

### Edge Cases & Error Handling

- [x] A-022 R8: A PR item with no `scope.item`, a source not in the queue, and nil queue entries all read as not `merge-auto` without a panic
- [x] A-023 R9: A run record written without `fields` loads and its `changed` reason is judgment
- [ ] A-024 R3: A done non-`merge-auto` item with no PR writes nothing and is retried on the next pass — If only a fork has an open PR #41 from a branch named `41`, the local item on branch `41` acquires that PR’s marker and subsequent passes skip lookup.
- [x] A-025 R5: A retained-only probe leaves `updated_at` untouched and still resets `failures`

- [x] A-033 R3: A PR-tracking escalation with an already-recorded key is absent from the next pass's result, and the lookup is still retried
- [x] A-034 R4: `operator.Observe` retains `UNKNOWN` through the same helper as the check's probe
- [x] A-035 R12: The Conflicts rule checks the PR is `OPEN`, looks the base up in the item's `scope.repo`, and says what to do for an item without `scope.item`

- [x] A-036 R7: The first-probe row is decided by the delta's `first` mark, not by null `from` values; a non-first null→`BEHIND` under a ladder source is not judgment
- [ ] A-037 R3: A PR whose head branch is not the item's branch is never recorded as that item's `pr_tracked` — Different branch names are rejected. PR #41 from `other/name:41` is still accepted for `owner/name:41`.
- [x] A-038 R12: The Conflicts rule proceeds only when a live lookup reads `OPEN` and `CONFLICTING`

### Code Quality

- [x] A-026 Pattern consistency: New code follows the naming, comment and test patterns of `internal/autopilot`, `internal/operator` and `internal/operatorloop`
- [x] A-027 No unnecessary duplication: The scope key, the `then` texts, field names and GitHub values each exist once as a named constant; no string literal repeats them outside tests
- [x] A-028 Readability: No function this change adds or edits is a god function (>50 lines without clear reason)
- [x] A-029 **N/A**: This change adds no closed-set Go type or typed-enum switch.
- [x] A-030 Comments: New comments state constraints or non-obvious reasons; none narrate the next line or cite change ids / PR numbers
- [ ] A-031 Tests: Every behavior this change adds or alters has a test; `just lint` and `just test-backend` pass — Both recipes passed. The test suite omits a first `UNKNOWN` probe with an empty `last`. The review harness also exposed a missed numeric-branch PR, a same-named fork PR receiving merge guidance, and a dependent spawning on an unrelated merge.
- [x] A-032 Subprocesses: No new subprocess call is added outside the engine's existing `exec.CommandContext` runners

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

### Review cycle 1 — triage

Seven must-fix findings. Five are taken (T015–T018): the repeated PR-tracking escalation, `UNKNOWN`
retention missing from `operator.Observe`, the base lookup running in the wrong repo, the Conflicts rule
firing on a closed PR, and the authoring-pane lookup for a reused item. Two are declined, with reasons:

- **"First probe" is approximated by an all-null `from`** — accepted as specified in R7. The only case
  that differs from "`last` was empty" is a field first observed on an older item; it costs one run and
  cannot arise from the engine's own projections, which probe all five fields from the first probe.
- **The M1-window count was not measured** — cannot be produced by rework: the M1 logs are not on this
  machine (intake § Measurement). It is disclosed in the intake and the PR body and is the user's to
  supply; M2 reports conflict events.

### Review cycle 2 — triage

Four must-fix findings. Three are taken (T020–T023): the all-null-`from` first-probe inference (declined
in cycle 1, raised again by an independent reviewer, now made exact with a `first` mark from the
check), a numeric branch name read by `gh pr view` as a PR number, and the Conflicts rule acting on a
conflict that was already resolved. One is declined again:

- **The M1-window count was not measured** — unchanged: the M1 logs are not on this machine and no
  rework can produce them. The gap is stated in the intake, in the intake stage's report and in the PR
  body. Nobody has waived it; whether the step may ship without the measurement is the user's call.

## Deletion Candidates

- `app/backend/internal/autopilot/prtrack_test.go:454` — The three-mode projection test checks for PR mutations. The command allowlist immediately below this call also catches every forbidden PR verb across all three passes of this test.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The first-probe marker comes from the length of the re-read `last` when the check applies the probe | A stored null is a key in `last` and alone cannot establish whether this is the item's first observation | S:95 R:95 A:95 D:95 |
| 2 | Confident | The shared scope-key constant lives in `internal/operator` | Both `internal/autopilot` and `internal/operatorloop` already import it; the ledger schema lives there | S:60 R:95 A:85 D:80 |
| 3 | Confident | `judgmentSet` takes the queue entries as a new parameter rather than a closure | `mechanicalPhase` already holds the map; a nil map reads as "no source" | S:55 R:95 A:85 D:75 |
| 4 | Confident | Any `changed` reason that reaches judgment on a `github-pr` item is exempt from the quiet streak, including an unlisted field's change | One rule keyed on kind is simpler than re-running the table inside `neverSuppressed`, and `changed` has no reset path either way | S:50 R:85 A:75 D:65 |
| 5 | Certain | Memory files are left to hydrate; apply writes none | Pipeline contract: hydrate owns `docs/memory/` | S:85 R:90 A:90 D:85 |
| 6 | Confident | A stored JSON null counts as an absent value for `UNKNOWN` retention | Probe extraction stores null for a missing field, so it carries no earlier observation to keep | S:65 R:95 A:85 D:85 |
| 7 | Certain | PR tracking checks the existing escalation key from its freshly read queue item under the pass lock | The lock serializes engine writes, so the retry can keep using the shared note and notification path for a new key | S:90 R:95 A:95 D:90 |
| 8 | Confident | A manual observation that only retains prior values keeps `updated_at` | The field values and seen IDs are the content affected by a successful observation. The check time and failure reset still record the successful observation | S:75 R:90 A:85 D:85 |
| 9 | Confident | An open conflicting PR without `scope.item` uses the temporary-worktree path | The queue status and ledger CLI views do not expose the engine's reverse `pr_tracked` link. Reuse leaves the PR's existing authority in place | S:80 R:95 A:90 D:90 |
| 10 | Confident | A lookup with a missing head branch is treated as a mismatch for all PR states | Without a matching head the engine cannot safely project the PR or record a terminal marker | S:85 R:95 A:95 D:90 |

10 assumptions (3 certain, 7 confident, 0 tentative).
