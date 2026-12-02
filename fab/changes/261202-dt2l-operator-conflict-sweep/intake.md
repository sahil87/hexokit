# Intake: Operator Conflict Sweep (every queue item's PR projected, UNKNOWN is not an observation, actionable PR transitions, Conflicts rule)

**Change**: 261202-dt2l-operator-conflict-sweep
**Created**: 2026-12-02

## Origin

> Execute step S2 (Conflict sweep: every queue item's PR projected, UNKNOWN is not an observation,
> actionable PR transitions only, Conflicts rule) of the plan at
> /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-operator-quiet-runs.md. Read the whole plan
> first (Decisions and Rules bind you), then implement only the S2 Brief.

One-shot `/fab-new`, queued by the operator as entry `oq-s2` (mode `merge-auto`, group
`operator-quiet-runs`), in worktree `oq-s2` off `main` at 920a7cc6 (S1, #1233, is merged). The plan file
(`fab/plans/sahil/26-12-02-operator-quiet-runs.md` in the main checkout) is the binding source: its
**§ Decisions already taken** table is not reopened here, its **§ Rules for the operator** bind, and
only the **§ Briefs → S2** scope is implemented. S1 (shipped), S3 (escalation diagnosis, the Needs-you
band), R1/R2/M2 are out of scope.

**Review bar (Rule 4 — every review dispatch quotes it):** must-fix = merges, pushes, deletes or spawns
the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan requirement. Should-fix =
everything else. A step at its third failed review stops and reports findings grouped by class.

**PR evidence (Rule 6):** the PR body states `No recording: internal operator loop behavior` and lists
the validation run.

## Why

M1 (12 days, seven servers: 4,299 loop fires, 278 model runs, 77 % of the runs did nothing) named three
causes. S1 fixed the first two. This step is the third — **PR field noise, and a blind spot**:

1. **Noise.** Every move of a tracked PR's `mergeable` / `mergeStateStatus` is a `changed` delta
   (`applyProbeOutcome` in `app/backend/internal/operator/check_probe.go`: any `reflect.DeepEqual`
   difference in the declared fields) and therefore a model run (`reasonNeedsJudgment` in
   `app/backend/internal/operatorloop/judgment.go`: `DeltaChanged` on a `github-pr` item is always
   judgment). That includes the `UNKNOWN` ↔ `MERGEABLE` flips GitHub produces while it recomputes
   mergeability lazily. Those are not facts; a run can do nothing with them.
2. **Blind spot.** Only `merge-auto` queue items get their PR tracked (`needsPRTrack` in
   `app/backend/internal/autopilot/rules.go` checks `modeOf(c.it) == operator.MergeModeMergeAuto`). A
   `cherry-pick-ladder` or `stacked-prs` item's PR can go `CONFLICTING` and nobody notices. GitHub sends
   no webhook when a base branch moves under a PR, so polling is the only way to see it.
3. **Conflict routing.** Today a conflict is the run's to resolve in a temporary worktree. The
   authoring agent has the context; it should get the first attempt.

If this is not done: PR items keep costing a run per lazy recomputation, and conflicts under the two
non-`merge-auto` modes stay invisible until the user finds them at merge time.

Why this approach: the plan's rule is "a condition reaches a model run once per *new* fact". Tracking
is not authority (a `watch:` projection may never be merged without the user's word), so widening the
projection is safe; and the judgment filter drops only moves the run cannot act on, while every move
stays visible in the check record.

### Measurement required by the brief — what could and could not be measured

The S2 brief says: before coding, measure from the M1 window's cron logs and check records how many
runs had only a `changed` reason on a `pr-*` item and which transitions they were.

**The M1-window data is not on this machine.** This workstation was provisioned on 2026-12-01
(`uptime -s` 2026-12-01 03:58; home directory created 03:39). Its state home
(`~/.local/state/hexokit/`) holds one loop server, `lifetracker`, whose first cron line is
2026-12-02 18:55Z. None of M1's seven servers (`hexokit`, `hexokit2`, `loom`, `loom2`, `fab_kit`,
`gig`, `wt`) has a cron log, a run record or a check record here, and no `claude -p` operator
transcripts from the window exist under `~/.claude/projects/`. The M1 counts for `changed`-only PR runs
were therefore **not measured**. No other machine was contacted.

What was measured instead — everything this machine has (server `lifetracker`, 2026-12-02
18:55Z → 19:49Z, 16 fires, 9 run records, 16 check records):

| Fire | Item | Field moves in the `changed` delta | Other reasons | In the table? |
|---|---|---|---|---|
| `20261202T194214-8ht4` | `pr-1233` | `state` null→`OPEN`, `isDraft` null→`true`, `mergeable` null→`MERGEABLE`, `mergeStateStatus` null→`BLOCKED` | none | yes — first probe |
| `20261202T194914-ltf9` | `pr-1233` | `state` `OPEN`→`MERGED`, `isDraft` `true`→`false`, `mergedAt` null→`2026-12-02T19:46:13Z`, `mergeable` `MERGEABLE`→`UNKNOWN`, `mergeStateStatus` `BLOCKED`→`UNKNOWN` | `done`, `failed 2026-12-02T19:42:57Z` | yes — `state`, `isDraft` |

- Runs whose only reason was `changed` on a `pr-*` item: **1 of 9** (the first probe).
- Transitions seen that the brief's table does not cover: **none**.
- One fact for the `UNKNOWN` rule: **a merged PR reads `UNKNOWN` for both `mergeable` and
  `mergeStateStatus`**. With retention, a merged PR's `last` keeps its pre-merge values for those two
  fields; `state` and `mergedAt` carry the truth.

Two fires are too few to confirm or extend the table. The table below is the plan's, unchanged. M2
reports conflict events and their outcomes, which is where a missing transition would show up.

## What Changes

All Go paths are under `app/backend/`.

### 1. Projection for every merge mode (`internal/autopilot`)

Today rule Q1 (`record-done`) projects a done queue item's open PR as a `pr-<n>` `github-pr` ledger item
only for `merge-auto` items. After this change it does so for **every** mode.

- `needsPRTrack` (`rules.go`) drops the mode test: it holds for any item whose `scope.pr_tracked` is
  empty. Q1's guard, comment and the `ruleTable` doc comment follow.
- `then` is per mode, chosen in `newPRTrackItem` (`prtrack.go`) from the **source queue item's** mode
  (`modeOf(src)`):

  | Source item's mode | `then` on the `pr-<n>` item |
  |---|---|
  | `merge-auto` | `merge-auto: ready and merge this PR when its required checks are green` (`prTrackThen`, unchanged) |
  | `cherry-pick-ladder`, `stacked-prs` | `watch: route conflicts and red checks to the authoring agent; merge only on the user's word` (new constant, e.g. `prWatchThen`) |

- **Unchanged**: the probe (`gh pr view <n> --repo <nwo> --json state,mergedAt,mergeable,isDraft,mergeStateStatus`,
  `prTrackFields`), `check_every: 5m`, `done_when`, the scope (`repo`, `pr`, `change`, `item` = the
  source queue item id), the id collision rule (`pr-<n>`, else `pr-<repo base>-<n>`, else `-2`, `-3`, …,
  never a queue item's id), reuse of a `github-pr` item already tracking the same repo and PR (its
  `then` is left as it is), the `pr_tracked` marker (the item id, or `merged` / `closed` for a PR that
  already ended), the no-PR retry (marker stays unset, the next pass looks again), the escalations for
  a missing repo or branch and a failed lookup, and `ActPRTracked`. The engine still never readies,
  arms or merges a PR.
- **A mode change after projection does not rewrite `then`.** Authority is always the source queue
  item's current mode (brief § Confirmation tiers), never the `then` text.
- **Backfill.** After the upgrade, the first pass on a server projects the open PRs of done
  `cherry-pick-ladder` / `stacked-prs` items that are still in the engine file and have no
  `pr_tracked`. That is intended ("every queue item with a PR").
- The existing test `TestRecordDoneProjectsNothingOutsideMergeAuto` asserts the old behavior; it is
  replaced by the per-mode projection test (the spec changed, so the test follows it).
- `cmd/rk/operator_autopilot.go` help text: update any sentence that says PR tracking is
  `merge-auto`-only; regenerate `rk help-dump` fixtures if the help text changes.

### 2. `UNKNOWN` is not an observation (`internal/operator/check_probe.go`)

In `applyProbeOutcome`, after the new `last` is extracted and normalized and **before** it is compared
with the stored `last`:

- for each of the two top-level fields `mergeable` and `mergeStateStatus` (named constants, one small
  set): when the new value is the string `UNKNOWN` **and** the stored `last` already has a value for
  that field, the new `last` keeps the stored value for that field.
- The comparison then runs as today. If nothing else moved, it is not a delta: `Unchanged++`, no
  `CheckDelta`, `updated_at` untouched (`checked_at` and the failure reset still apply — the probe ran
  and succeeded).
- If something else moved in the same probe (a merge: `state` `OPEN`→`MERGED`), the delta is reported
  for the fields that moved; the retained field is not in its `Fields`.
- The first probe of an item whose `last` has no value for the field stores `UNKNOWN` (nothing to
  keep). A later real value is then an ordinary change from `UNKNOWN`.
- The rule keys on the field name and the value, as the plan states it. It does not test the item kind.

Examples:

| Stored `last` | Probe reads | New `last` | Delta |
|---|---|---|---|
| `mergeable: MERGEABLE` | `mergeable: UNKNOWN` | `mergeable: MERGEABLE` | none (`Unchanged++`) |
| `mergeable: MERGEABLE` (after the row above) | `mergeable: MERGEABLE` | same | none — `MERGEABLE`→`UNKNOWN`→`MERGEABLE` is zero deltas |
| `{}` (first probe) | `mergeable: UNKNOWN`, `state: OPEN` | both stored | `changed` (first probe) |
| `mergeable: UNKNOWN` | `mergeable: CONFLICTING` | `CONFLICTING` | `changed mergeable` |
| `state: OPEN`, `mergeStateStatus: BLOCKED` | `state: MERGED`, `mergeStateStatus: UNKNOWN` | `state: MERGED`, `mergeStateStatus: BLOCKED` | `changed state` only |

### 3. Only actionable PR transitions are judgment (`internal/operatorloop`)

A `changed` delta on a `github-pr` item is judgment only when at least one of its field changes is an
**actionable transition**. A non-actionable `changed` delta is still a change for the check: the fire
launches the run window, the mechanical pass runs, the judgment set is empty for it, and the fire ends
`ran · mechanical · <n> actions` with no model call. It stays in the check record and the run record.

The transition table (the plan's, unchanged — see § Why for the measurement):

| Field | To | Why it is actionable |
|---|---|---|
| any field whose `from` is null (first probe — `last` was empty) | any | new item, the run decides |
| `state` | any | merged / closed / reopened |
| `isDraft` | any | ready-for-review or back to draft |
| `mergeable` | `CONFLICTING` | conflict appeared |
| `mergeStateStatus` | `DIRTY` | conflict appeared |
| `mergeStateStatus` | `CLEAN`, `UNSTABLE`, `HAS_HOOKS` | mergeable now — the merge-auto merge point |
| `mergeStateStatus` | `BLOCKED`, when `from` is `CLEAN` / `UNSTABLE` / `HAS_HOOKS` | a required check went red or a review is required |
| `mergeStateStatus` | `BEHIND` | only when the source queue item's mode is `merge-auto` (branch protection wants it up to date) |

Not actionable (recorded, no run): `mergeable` to `MERGEABLE` or `UNKNOWN`; `mergeStateStatus` to
`BLOCKED` from anything but the three mergeable states, to `DRAFT`, to `UNKNOWN`, to `BEHIND` outside
`merge-auto`; `mergedAt` on its own (it only ever moves with `state`).

Design points the plan leaves to this step:

- **Where the from/to values come from.** `judgmentSet` today sees only reason strings
  (`changed mergeStateStatus,mergeable` — field names, no values; `reasonFor` in `runner.go`). The run
  record's change entries (`ChangeRecord` in `record.go`) gain the `changed` delta's field changes
  (`fields`, `omitempty`, each `{from, to}` — the shape `operator.FieldChange` already has), written
  when the fire persists the run record, and `judgmentSet` reads them. The reason string is unchanged,
  so the brief's "What changed" row, the Activity rendering and the golden files that carry it do not
  move for this point.
  - Rejected: the wrapper reading the fire's check record (`<id>.check.json`). `Run` writes the check
    record **after** it launches the run window, so the wrapper would race it, and a failed check-record
    write is only a warning.
  - **A `changed` reason with no field data is judgment** (today's behavior). That covers a run record
    written by the previous binary and still in flight across the R2 daemon restart.
- **The mode for the `BEHIND` row.** `mechanicalPhase` already loads the queue entries
  (`map[string]operator.QueueEntry`, `MergeMode`). The PR item's `scope.item` names its source queue
  item; the row applies when that entry's mode is `merge-auto`. No source item, a source no longer in
  the queue, or a failed queue read means "not `merge-auto`": `BEHIND` is then not judgment. The scope
  key `item` is today the unexported `scopeSourceItem` in `internal/autopilot`; share one constant
  rather than repeating the string.
- **Fields the table does not name.** A hand-tracked `github-pr` item can declare other fields
  (`reviewDecision`, `title`, …). A change to a field outside `state`, `mergedAt`, `isDraft`,
  `mergeable`, `mergeStateStatus` **stays judgment**, as today: the user chose to watch it, and the
  plan's noise is only the two mergeability fields.
- **Actionable transitions are never quiet-suppressed.** S1's quiet streak counts by reason kind, and
  `changed` is an event with no condition key in `reported`, so `operator.QuietReset` never fires for
  it. As the code stands, three quiet runs on `changed` for one `pr-<n>` item (a `watch:` item going
  `CLEAN` → `BLOCKED` → `CLEAN`, where the run correctly does nothing) would suppress the fourth
  `changed` reason — which could be the `CONFLICTING` transition this step exists to catch, or a
  `merge-auto` item's merge point. This was found by reading `quietSuppressed` / `neverSuppressed` /
  `QuietReset`, not by running it. An actionable transition is by definition a new fact, so a `changed`
  reason on a `github-pr` item that passes the table joins `neverSuppressed`.
- Implement the table as data (one table plus one predicate), not as a chain of string comparisons
  spread through `reasonNeedsJudgment`; GitHub's enum values are named constants.

### 4. Brief rules (`internal/operator/brief_rules.md`)

- **§ Confirmation tiers** — after the sentence on the engine-projected item's authority, state
  explicitly: a `pr-<n>` item carrying `then: watch: …` was projected for a queue item in
  `cherry-pick-ladder` or `stacked-prs`; it carries **no merge authority**. Merging or closing it needs
  a `by: user`/`by: chat` note, as any non-queue `github-pr` item. Its `then` text is routing guidance,
  never authority.
- **§ Merging → a new `### Conflicts` subsection**, after the Merging text and before
  `### Pre-send validation`:

  ```markdown
  ### Conflicts

  A PR item whose `mergeable` is `CONFLICTING` or whose `mergeStateStatus` is `DIRTY` conflicts with its
  base, under any mode. `<base>` is the PR's base branch (`gh pr view <n> --json baseRefName`); the
  authoring agent is the pane of the queue item its `scope.item` names.

  1. Authoring pane alive and idle: send a fix request through Pre-send validation — "PR #<n> conflicts
     with `origin/<base>`. Fetch, rebase onto `origin/<base>`, resolve the conflicts, run the tests, and
     push with `--force-with-lease`."
  2. Otherwise: the temporary-worktree resolution (Merging), one round.
  3. Then write a note and send `rk notify`.

  A conflict on a `stacked-prs` successor whose predecessor just merged is the re-seat (Merging), not
  this rule.
  ```

  The existing paragraph "A rebase or cherry-pick conflict is yours to resolve, in a temporary worktree
  …, one round" stays: it is the resolution step 2 points at. The red-check fix-request paragraph and
  the Bounded-retries table are unchanged (the plan: "same Bounded-retries rows as today"); the
  conflict fix request and the worktree round are the one `Conflict resolution` attempt.
- The `merge-auto` bullet in § Merging gains one sentence naming the `watch:` projection of the other
  two modes, so a run reading a `pr-<n>` item knows both shapes.
- No new allowed tool: `gh pr view`, pane sends, `git`, `wt` and `rk notify` are already listed.
- Regenerate the brief golden file (`internal/operator/testdata/brief_golden.md`, `UPDATE_GOLDEN`);
  extend `TestBriefRules_ProjectedPRItemAuthority` (or a sibling) for the `watch:` sentence and the
  Conflicts steps. The rules are 17,028 bytes against a 40,960-byte budget
  (`TestBriefTexts_StayWithinBudget`).
- **Chat skill (Rule 5)**: `docs/site/skill/operator.md` — the Merging paragraphs (lines ~163–167) say
  the engine tracks PRs under `merge-auto` only and that a conflict is the chat's to resolve; update
  them (every mode's PR is tracked; `watch:` items carry no authority; conflicts go to the authoring
  agent first), then run `scripts/sync-skill.sh` so `app/backend/cmd/rk/skill/operator.md` matches.

### 5. Tests

- **Projection per mode** (`internal/autopilot/prtrack_test.go`): for each of the three modes — the
  `then` text, the scope, `pr_tracked` set, `ActPRTracked` reported; an idempotent second pass (no
  second item, no second `gh pr view`); the id collision rule under a non-`merge-auto` mode; a merged
  or closed PR gets only the marker; a PR-less done item writes nothing and is retried.
- **`UNKNOWN` retention** (`internal/operator/check_probe_test.go`): `MERGEABLE`→`UNKNOWN`→`MERGEABLE`
  is zero deltas and `unchanged` counts up; a first probe reading `UNKNOWN` stores it; `UNKNOWN`
  retained while `state` moves reports only `state`; the same for `mergeStateStatus`; a field other
  than the two is not retained.
- **Transition table** (`internal/operatorloop/judgment_test.go`): a table test over the rows above,
  both directions (actionable and not), `BEHIND` with and without a `merge-auto` source, a `changed`
  reason without field data, a field outside the five, and an actionable transition on an item whose
  `changed` quiet streak is already 3.
- **Loop integration** (`internal/operatorloop`): a `cherry-pick-ladder` item done → `pr-<n>` with the
  `watch:` `then` → the probe flips to `CONFLICTING` → a run is launched and its judgment set carries
  that reason; an `UNKNOWN` flip → `no change`, no run.
- **Brief**: golden file and rule assertions (§ 4).

Run through the `just` recipes only (`just lint`, `just test-backend`), per `fab/project/context.md`.

## Affected Memory

- `run-kit/operator-autopilot`: (modify) projection for every mode, the `watch:` `then`, Q1's guard
  without the mode test, the backfill on upgrade; the Design Decision that says tracking is
  `merge-auto`-only is rewritten
- `run-kit/operator-loop`: (modify) actionable PR transitions (the table, where the field data comes
  from, the no-field-data fallback, the `BEHIND` mode lookup), `UNKNOWN`, actionable transitions and
  the quiet streak
- `run-kit/operator-state`: (modify) probe `last` retention for `mergeable` / `mergeStateStatus`,
  including the merged-PR case
- `run-kit/operator-brief`: (modify) the Conflicts subsection, `watch:` authority

## Impact

- `app/backend/internal/autopilot/`: `rules.go` (`needsPRTrack`, Q1 comments), `prtrack.go` (per-mode
  `then`, comments), `execute.go` (`recordDone` comment), `prtrack_test.go`.
- `app/backend/internal/operator/`: `check_probe.go` (retention), `check_probe_test.go`,
  `brief_rules.md`, `brief_test.go`, `testdata/brief_golden.md`; possibly `scope.go` / `schema.go` for a
  shared scope-key constant.
- `app/backend/internal/operatorloop/`: `judgment.go` (table, predicate, never-suppressed),
  `record.go` (`ChangeRecord.fields`), `runner.go` (carrying the fields into the run record), `exec.go`
  (`judgmentSet` gets the queue entries), their tests.
- `app/backend/cmd/rk/`: `operator_autopilot.go` help text if it names `merge-auto`-only tracking;
  `skill/operator.md` (synced); `rk help-dump` fixtures if help text moves.
- `docs/site/skill/operator.md`; the four memory files above.
- No frontend change, no new route, no new setting, no API change. The run record gains one optional
  JSON field; older records read fine.
- Cost on live servers: one more `gh pr view` every 5 minutes per open PR of a done ladder/stacked
  item, and one `gh pr view` per pass for each done item that never opens a PR (the existing no-PR
  retry, now for every mode).
- Roll-out is R2 (after S3), by the operator chat; this change installs nothing and restarts nothing.

### Non-goals

- Anything in S3: escalation diagnosis, `gh run view --log-failed`, the Needs-you band.
- Merge authority: unchanged. A `watch:` projection is never merged without a `by: user`/`by: chat` note.
- New probe fields (for example `statusCheckRollup`), a new trigger, a decision model before runs, new
  drawer segments, routes or settings.
- Changing S1's quiet streak beyond exempting actionable PR transitions.
- Review bar, as above: must-fix = merges, pushes, deletes or spawns the wrong thing; loses or corrupts
  state; crashes the CLI; breaks a plan requirement. Should-fix = everything else.

## Open Questions

- The M1-window count of `changed`-only PR runs and their transitions was not measured (the data is not
  on this machine). If the user can point at the M1 logs, the table can be checked against them before
  R2; otherwise M2's conflict-event report is the check.
- A required check that goes red on a PR that was never `CLEAN` produces no field move
  (`mergeStateStatus` is `BLOCKED` while checks are pending and after they fail), so the `watch:`
  `then`'s "red checks" half only fires on a PR that had been mergeable. Seeing the other case needs a
  check-rollup probe field, which is outside this step. Recorded for M2.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the plan's S2 Brief only; the plan's Decisions table, Rules and review bar bind; S1, S3, R1/R2, M2 are out of scope | User instruction and plan Rules 2 and 4 | S:95 R:90 A:95 D:95 |
| 2 | Certain | Every done queue item with an open PR is projected whatever its mode; `merge-auto` keeps `prTrackThen`, the other two get `watch: route conflicts and red checks to the authoring agent; merge only on the user's word`; collision rule, `pr_tracked` marker and no-PR retry unchanged | Plan Decision "PR coverage" and the S2 brief give the exact text | S:95 R:85 A:95 D:95 |
| 3 | Certain | `UNKNOWN` for `mergeable` / `mergeStateStatus` keeps the stored `last` value and is not a delta when nothing else moved; a first probe stores it | Plan Decision "PR field transitions" and the S2 brief | S:95 R:85 A:90 D:90 |
| 4 | Confident | The transition table is the plan's, unchanged; the M1-window measurement could not be done because the data is not on this machine, and the local sample (2 fires on `pr-1233`) shows no transition outside the table | The brief's table is the stated default; a table and its tests are cheap to extend when M2 reports | S:60 R:85 A:60 D:70 |
| 5 | Confident | `UNKNOWN` retention keys on the field name and value, not the item kind, and applies to top-level keys | The brief states it on the field; the two names are GitHub's | S:75 R:90 A:75 D:70 |
| 6 | Confident | The `changed` delta's from/to values reach `judgmentSet` through a new optional `fields` on the run record's change entries; reason strings are unchanged | `judgmentSet` has only reason strings today; the check record is written after the window launches, so reading it would race | S:55 R:80 A:85 D:70 |
| 7 | Confident | A `changed` reason with no field data is judgment (today's behavior) | Run records written by the previous binary can be in flight across the R2 restart; failing open never drops a wake | S:55 R:90 A:80 D:80 |
| 8 | Confident | The `BEHIND` row reads the mode from the queue entry `scope.item` names; an unknown source is "not `merge-auto`" | Brief § Confirmation tiers already ties a projected item's authority to that queue item's mode; the queue entries are already loaded in `mechanicalPhase` | S:65 R:85 A:80 D:75 |
| 9 | Confident | A change to a field the table does not name (a hand-tracked item's own declared fields) stays judgment | The plan's noise is the two mergeability fields; dropping a watch the user declared would be a silent loss | S:50 R:85 A:70 D:65 |
| 10 | Confident | An actionable PR transition is never quiet-suppressed (it joins `neverSuppressed`) | `changed` has no condition key, so `QuietReset` never fires for it and three quiet runs would hide a later conflict or merge point; the plan's rule is "once per new fact", and a missed conflict costs more than an extra run | S:45 R:85 A:70 D:65 |
| 11 | Certain | The Conflicts rule adds no Bounded-retries row; the fix request or the worktree round is the one `Conflict resolution` attempt, followed by a note and a notify | Plan Decision "Conflict handling": "same Bounded-retries rows as today" | S:75 R:90 A:80 D:75 |
| 12 | Confident | The Conflicts text names how to find `<base>` (`gh pr view <n> --json baseRefName`) and the authoring pane (the queue item `scope.item` names) | A run has no memory; both reads are already in the allowed tools | S:60 R:90 A:80 D:75 |
| 13 | Confident | Missing repo or branch on a done item escalates once, as today, in every mode; a mode change after projection does not rewrite `then` | The brief says the surrounding rules are unchanged; authority comes from the source item's mode, not `then` | S:65 R:85 A:80 D:75 |
| 14 | Certain | The chat skill topic (`docs/site/skill/operator.md`, synced to `cmd/rk/skill/operator.md`) is updated in this change | Plan Rule 5: a brief change updates the `rk skill operator` topic in the same change | S:80 R:90 A:85 D:80 |

14 assumptions (5 certain, 9 confident, 0 tentative, 0 unresolved).
