# Plan: Conflict Sweep Review Follow-ups (land the rework, head-branch guard, S2 memory)

**Change**: 261202-4lv2-conflict-sweep-review-followups
**Intake**: `intake.md`

> Follow-up to step S2 of `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-operator-quiet-runs.md`;
> its Decisions and Rules bind. **Review bar (quote in every review dispatch):** must-fix = merges,
> pushes, deletes or spawns the wrong thing; loses or corrupts state; crashes the CLI; breaks a plan
> requirement. Should-fix = everything else.
>
> All Go paths are under `app/backend/`. Tests and lint run only through `just` recipes
> (`just lint`, `just test-backend`). The working tree already holds the re-applied rework described in
> the intake § What Changes 1 — it is part of this change's diff and is not to be redone or reverted.

## Requirements

> **Scope revised in rework cycle 2.** R1–R3 (the branch-exact PR resolver) are **withdrawn**: two
> reviews showed the resolver deciding PR ownership worse than `main` in cases that need design
> decisions (which PR a recorded `pr_tracked` binds, what proves a merged PR belongs to the current
> work, how `gh` is pinned to a repository). R6–R8 below replace them. The resolver's code stays
> retrievable from this branch's first commit for a dedicated change.

### Scope after rework cycle 2

#### R6: PR lookup behaves as on `main`, plus the head-branch guard
`plainAgentDone`, `depPRExists`, `depMerged`, the completion summary and `requiredChecks` SHALL find a
branch's PR exactly as `main` does (`viewPR` / `noPRFound`, positional ref). `trackPR` SHALL do the
same and additionally refuse a PR whose `headRefName` is not the item's branch: no ledger item, no
marker, one escalation through the once-only helper. No resolver, no `gh pr list --head` query, and no
multiple-open-PR error remain in the engine.

- **GIVEN** a done item on branch `41` whose `gh pr view 41` answer is PR #41 with head branch `other`
- **WHEN** two passes run
- **THEN** nothing is written, the marker stays empty, and only the first pass's result carries the escalation
- **GIVEN** `merge-auto` items `a`→`b` and `a`'s PR read exactly as `main` reads it
- **WHEN** a pass runs
- **THEN** `b` is held or spawned exactly as on `main`

#### R7: The Conflicts rule treats a failed or inconclusive confirmation as inconclusive, and names the repository
`brief_rules.md` § Conflicts SHALL tell the run to make the live confirmation with the explicit
repository (`gh pr view <n> --repo <owner/name> --json baseRefName,state,mergeable`, the repository
taken from the item's own probe command as `rk operator track show -L <server> <id> --json` prints
it); to stop without a notification when the PR reads `CLOSED` or `MERGED`; to continue only on `OPEN`
+ `CONFLICTING`; and to write a note **and send `rk notify`** when the confirmation fails or still
reads `UNKNOWN` after one re-read. The golden file, `brief_test.go`, `docs/site/skill/operator.md` and
its synced copy SHALL match.

- **GIVEN** a stored `CONFLICTING` and a live lookup that fails with a server error
- **WHEN** the run follows the rule
- **THEN** it writes a note and sends `rk notify`, and sends no fix request

#### R8: Everything else in this change is unchanged
The carried rework (R5), the first-probe `UNKNOWN` test (R4), the removed duplicate `noPRMutations`
call and the single probe-argv builder SHALL remain.

- **GIVEN** the working tree after this cycle
- **WHEN** `just lint` and `just test-backend` run
- **THEN** both pass

#### R9: A run record written before the `first` mark existed keeps the older first-probe inference
`ChangeRecord.first` SHALL distinguish absent from `false`. The fire SHALL write it explicitly for
every entry that carries a `changed` delta. In `judgmentSet`, an entry with `fields` and **no** `first`
key SHALL be treated as first exactly when every field change has a null `from`; an entry with `first`
present SHALL use it as written; an entry with no `fields` stays judgment.

- **GIVEN** a record entry `{"reasons":["changed mergeable"],"fields":{"mergeable":{"from":null,"to":"MERGEABLE"}}}` with no `first` key
- **WHEN** `judgmentSet` runs
- **THEN** the item is in the judgment set
- **GIVEN** a ladder-sourced entry with `"first": false` and `fields.mergeStateStatus = {from: null, to: "BEHIND"}`
- **WHEN** `judgmentSet` runs
- **THEN** the item is not in the judgment set

### Withdrawn in rework cycle 2 (kept for the record)

### Autopilot: branch-exact PR lookup

#### R1: One resolver finds the PR whose head is the item's branch in the item's repository
The engine SHALL resolve "the PR of this branch" through one function that queries by head branch
(never a positional `gh pr view <ref>` / `gh pr checks <ref>` with a branch name), keeps only PRs whose
`headRefName` equals the branch exactly and that are not cross-repository, and, when more than one
remains, returns the `OPEN` one, else the most recently created. When more than one **`OPEN`** PR
remains (one head branch opened against two bases), ownership is ambiguous: the resolver SHALL return
an error naming the PR numbers, so every caller holds and escalates instead of acting on a guess. With none remaining it SHALL report
"no PR" in a way callers can tell from a failed lookup. It SHALL run through the engine's existing
`gh` runner.

- **GIVEN** an item on branch `941` with open PR #92 and no PR #941
- **WHEN** the resolver runs
- **THEN** it returns PR #92
- **GIVEN** an item on branch `41` whose own PR is #92, and PR #41 open from a fork's branch `41`
- **WHEN** the resolver runs
- **THEN** it returns PR #92 and never PR #41
- **GIVEN** a branch with open PR #92 into `release` and open PR #93 into `main`
- **WHEN** the resolver runs
- **THEN** it returns an error naming #92 and #93; `trackPR` writes nothing and escalates once
- **GIVEN** a branch with a closed PR #10 and an open PR #12
- **WHEN** the resolver runs
- **THEN** it returns PR #12

#### R2: Every engine lookup of a branch's PR uses the resolver
`trackPR`, `plainAgentDone`, `depPRExists`, `depMerged` and the completion summary SHALL use the
resolver. `requiredChecks` SHALL be called with the resolved PR number. "No PR" SHALL keep today's
meaning at each site: retried and not escalated in `trackPR`, held in the dependency checks, not done
in `plainAgentDone`, `(no PR found)` in the summary; read-only status paths stay as quiet as today. A
failed lookup SHALL escalate as today (once per key in `trackPR`).

- **GIVEN** `merge-auto` items `a`→`b`, `a` on branch `41` with its PR #92 open, and an unrelated PR #41 merged
- **WHEN** a pass runs
- **THEN** `b` is not spawned
- **GIVEN** a done `cherry-pick-ladder` item on branch `41` with its PR #92 open and a fork PR #41 open
- **WHEN** a pass runs
- **THEN** `pr-92` is projected with the `watch:` `then`, `pr_tracked` is `pr-92`, and no `pr-41` exists

#### R3: The interim head-branch check is removed
The `headRefName` comparison and its mismatch escalation in `trackPR` SHALL be removed: the resolver
makes a mismatch impossible, and the check left a numeric-branch item's PR untracked forever.

- **GIVEN** the code after this change
- **WHEN** `trackPR` is read
- **THEN** it has no head-branch mismatch escalation

### Operator check: first-probe coverage

#### R4: A first probe that reads `UNKNOWN` is covered by a test
A test SHALL start from an item whose `last` is empty, apply a probe reading `UNKNOWN` for `mergeable`
and `mergeStateStatus`, and assert both are stored as `UNKNOWN` and the emitted `changed` delta is
`first`.

- **GIVEN** an item with an empty `last`
- **WHEN** its first probe reads `mergeable: UNKNOWN`
- **THEN** `last.mergeable` is `UNKNOWN` and the delta's `First` is true

### Carried rework

#### R5: The re-applied rework holds on this base
The rework already in the working tree (intake § What Changes 1) SHALL build, lint clean and pass the
backend suite on this base, unchanged in behavior: once-only PR-tracking escalations, `UNKNOWN`
retention in `operator.Observe`, the exact `first` mark and its use in `prChangeNeedsJudgment`, shared
PR field-name constants, `NewGitHubPRItem` building its `--json` list from `githubPRProbeFields`, and
the Conflicts rule's repo-scoped, live `OPEN` + `CONFLICTING` confirmation.

- **GIVEN** the working tree at apply entry
- **WHEN** `just lint` and `just test-backend` run
- **THEN** both pass

### Non-Goals

- S3, R1/R2, M2; merge authority; new probe fields; the transition table's rows; frontend code.
- `docs/memory/` — hydrate writes it, for all of S2.

### Design Decisions

> **For hydrate:** the engine finds a branch's PR exactly as before this change (a positional
> `gh pr view <branch>`). The only lookup behavior this change adds is the guard below. Do **not**
> document a head-branch resolver, a `gh pr list --head` query or a multiple-open-PR error: that design
> was built, reviewed and withdrawn here (R1–R3), and belongs to a later change.

#### `trackPR` refuses a PR whose head is not the item's branch
**Decision**: After the positional lookup, `trackPR` compares the PR's `headRefName` with the item's
branch and, on a mismatch, writes nothing and escalates once.
**Why**: `gh` reads an all-digit branch name as a PR number, so the lookup can return another branch's
PR; recording it would give that PR the item's `then` and, under `merge-auto`, its merge authority.
**Rejected**: Replacing the lookup with a resolver by head branch in this change — it decided PR
ownership worse than the positional lookup in three reviewed cases (a recorded PR re-resolved, a merged
PR from a recreated branch name, `GH_REPO`), each needing a design decision of its own.
*Introduced by*: 261202-4lv2-conflict-sweep-review-followups

#### A run record without a `first` mark is a legacy record
**Decision**: The run record's `first` is written explicitly (`true` or `false`) for every `changed`
entry; a record with no `first` key was written before the mark existed and is judged by the older
inference (every field change has a null `from`).
**Why**: During a rollout the daemon of the previous binary writes the record and the wrapper of the
new binary reads it; reading a missing mark as "not first" would drop a PR's first observation, and
the check has already stored the value, so nothing would bring it back.
**Rejected**: A plain boolean with `omitempty` — absent and `false` are indistinguishable.
*Introduced by*: 261202-4lv2-conflict-sweep-review-followups

## Tasks

### Phase 1: Setup

- [x] T001 Run `just lint` and `just test-backend` on the working tree as it is (the re-applied rework on latest `main`); fix only what the newer base broke, without changing the rework's behavior <!-- R5 -->

### Phase 2: Core Implementation

- [x] T002 `internal/autopilot/gate.go`: add the branch-PR resolver (query by head branch through `e.gh`, filter exact `headRefName` and not cross-repository, prefer `OPEN` else newest, a distinguishable "no PR" result); extend `prView` as needed; teach the test harness's `gh` fake (`internal/autopilot/harness_test.go`) the new query, including fork PRs and several PRs per branch <!-- R1 -->
- [x] T003 `internal/autopilot/prtrack.go`: `trackPR` uses the resolver; remove the `headRefName` mismatch check and its escalation <!-- R2 R3 -->
- [x] T004 `internal/autopilot/gate.go`, `observe.go`, `step.go`: `plainAgentDone` (and its `requiredChecks` call, by PR number), `depPRExists`, `depMerged` and the completion summary use the resolver; remove `viewPR`/`noPRFound` if nothing else uses them; keep read-only quietness and existing escalation texts <!-- R2 -->
- [x] T005 Tests in `internal/autopilot` (`prtrack_test.go`, `gate_test.go`, `spawning_test.go` or siblings): numeric branch `941` projected on the first pass; branch `41` with own PR #92 and a fork PR #41 → `pr-92`; the `merge-auto` barrier with an unrelated merged PR #41 → dependent not spawned; closed + open PRs on one branch → the open one; plain-item completion and the summary row in the same setups; update existing tests whose fake `gh` calls changed <!-- R1 R2 -->
- [x] T006 `internal/operator/check_probe_test.go`: the empty-`last` first probe reading `UNKNOWN` (stored, `First` true); `internal/autopilot/prtrack_test.go`: drop the `noPRMutations` call that duplicates the allowlist check below it <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Run `just lint` and `just test-backend`; fix every failure <!-- R1 R2 R5 -->

### Phase 4: Rework (review cycle 1)

- [x] T008 `internal/autopilot/gate.go` (+ tests): more than one `OPEN` same-repository PR for the head branch is an error naming the PR numbers; cover `trackPR` (nothing written, one escalation across two passes) and `depMerged` (dependent held) <!-- R1 -->
- [x] T009 `internal/operator/brief_rules.md` § Conflicts: when the live lookup still reads `UNKNOWN` after the one re-read, the run writes a note **and sends `rk notify`** (nothing else would bring the item back: an unchanged `CONFLICTING` is no new delta); update `brief_test.go`, the golden file, `docs/site/skill/operator.md`, re-run `scripts/sync-skill.sh` <!-- R5 -->
- [x] T010 If it stays contained to `internal/operator/export.go` and `internal/autopilot/prtrack.go`: one builder for the `gh pr view <n> --repo <nwo> --json <fields>` probe argv used by both `NewGitHubPRItem` and `newPRTrackItem`; skip, with a row in `## Assumptions`, if it would change other callers <!-- R5 -->
- [x] T011 Run `just lint` and `just test-backend`; fix every failure. If a package this change does not touch fails once and passes on rerun, capture the failing test's name and output in the apply result summary <!-- R1 R5 -->

### Phase 5: Rework (review cycle 2 — narrow the scope)

- [x] T012 Withdraw the resolver: restore the PR-lookup code in `internal/autopilot/gate.go`, `observe.go` and `step.go` (`viewPR`, `noPRFound`, `plainAgentDone`, `depPRExists`, `depMerged`, `requiredChecks` by branch, the summary row) to what commit `e9bd754b` has for them (`git show e9bd754b:<path>` — that commit is `main` plus the earlier review rework), and `trackPR` in `internal/autopilot/prtrack.go` to its `e9bd754b` form (positional lookup + the `headRefName` guard escalating through `escalatePRTracking`). Keep everything else this change added to those files that is not lookup code (the probe-argv builder, shared constants) <!-- R6 -->
- [x] T013 Tests: remove the resolver-only tests and fake-`gh` list support added in T002/T005/T008 (`gate_test.go`, `harness_test.go`, `prtrack_test.go`, `escalation_test.go`, and any `operatorloop` test touched only for the fake); restore the head-branch-guard test from `e9bd754b`'s `prtrack_test.go`; keep the removed duplicate `noPRMutations` call removed and the first-probe `UNKNOWN` test <!-- R6 R8 -->
- [x] T014 `internal/operator/brief_rules.md` § Conflicts per R7 (explicit `--repo <owner/name>` from the item's probe command; `CLOSED`/`MERGED` stop quietly; a failed or still-`UNKNOWN` confirmation → note and `rk notify`); update `brief_test.go`, the golden file, `docs/site/skill/operator.md`, re-run `scripts/sync-skill.sh` <!-- R7 -->
- [x] T015 Run `just lint` and `just test-backend`; fix every failure. Confirm `git grep -n '"pr", "list"' app/backend/internal/autopilot` finds nothing outside tests <!-- R6 R8 -->

### Phase 6: Extra round (user-approved after the third review)

- [x] T016 `internal/operatorloop/record.go`, `runner.go`, `judgment.go` (+ `judgment_test.go`, `runner_test.go` or `record_test.go`): make `ChangeRecord.first` absent-vs-`false` distinguishable, write it explicitly for every `changed` entry, and apply the legacy inference only when the key is absent; tests for a legacy record (no `first`, null `from` → judgment), an explicit `false` (ladder null→`BEHIND` → not judgment), an explicit `true`, and a JSON round-trip that keeps `false` <!-- R9 -->
- [x] T017 Run `just lint` and `just test-backend`; fix every failure <!-- R9 -->

## Execution Order

- T001 first (a green baseline before touching the lookup). T002 before T003 and T004. T005 after T003 and T004. T007 last.

## Acceptance

### Functional Completeness

- [x] A-001 **N/A**: withdrawn in rework cycle 2. R1: One resolver finds a branch's PR by head branch, exact `headRefName`, same repository; `OPEN` preferred, else newest; "no PR" is distinguishable from a failed lookup
- [x] A-002 **N/A**: withdrawn in rework cycle 2. R2: `trackPR`, `plainAgentDone`, `depPRExists`, `depMerged` and the completion summary all use the resolver; `requiredChecks` receives a PR number
- [x] A-003 **N/A**: withdrawn in rework cycle 2. R3: `trackPR` has no head-branch mismatch check or escalation
- [x] A-004 R4: A test covers an empty-`last` first probe reading `UNKNOWN`
- [x] A-005 R5: The rework listed in the intake § What Changes 1 is present and behaves as described

### Behavioral Correctness

- [x] A-006 **N/A**: withdrawn in rework cycle 2. R2: No engine code path passes a branch name as a positional ref to `gh pr view` or `gh pr checks`
- [x] A-007 **N/A**: withdrawn in rework cycle 2. R2: "No PR" keeps its meaning at every call site (retried, held, not done, `(no PR found)`), and read-only status paths escalate nothing new

### Scenario Coverage

- [x] A-008 **N/A**: withdrawn in rework cycle 2. R1: A test shows branch `941` with PR #92 is projected on the first pass
- [x] A-009 **N/A**: withdrawn in rework cycle 2. R2: A test shows branch `41` with own PR #92 and a fork PR #41 yields `pr-92` only
- [x] A-010 **N/A**: withdrawn in rework cycle 2. R2: A test shows the `merge-auto` dependent is not spawned off an unrelated merged PR #41
- [x] A-011 **N/A**: withdrawn in rework cycle 2. R1: A test shows the open PR wins over a closed one on the same branch

### Edge Cases & Error Handling

- [x] A-012 **N/A**: withdrawn in rework cycle 2. R1: A failed `gh` call in the resolver is an error, not "no PR", and escalates as before
- [x] A-013 R5: A PR-tracking escalation with an already-recorded key is absent from the next pass's result

- [x] A-021 **N/A**: withdrawn in rework cycle 2. R1: Two `OPEN` same-repository PRs on one head branch make the resolver fail; no caller acts on either

- [x] A-022 R6: The engine's PR lookup code equals `main`'s except for `trackPR`'s head-branch guard and its once-only escalation; no `gh pr list` query remains
- [x] A-023 R7: The Conflicts rule names the explicit repository, stops quietly on a terminal PR, and notifies on a failed or inconclusive confirmation
- [x] A-024 R8: The carried rework, the first-probe `UNKNOWN` test and the probe-argv builder are still present

> A-001–A-003, A-006–A-012, A-020 and A-021 accept the withdrawn R1–R3: mark them `[x] **N/A**: withdrawn in rework cycle 2`.

- [x] A-025 R9: A record entry with `fields` and no `first` key is judged by the all-null-`from` inference; an explicit `first` is used as written and survives a JSON round-trip when `false`

### Code Quality

- [x] A-014 Pattern consistency: New code follows the naming, comment and test patterns of `internal/autopilot` and `internal/operator`
- [x] A-015 No unnecessary duplication: The lookup exists once; `viewPR`/`noPRFound` are gone if unused; no field name or `gh` argument list is repeated as a literal outside tests
- [x] A-016 Readability: No function this change adds or edits is a god function (>50 lines without clear reason)
- [x] A-017 Subprocesses: Every `gh` call goes through the engine's `exec.CommandContext` runner with its timeout; no shell strings
- [x] A-018 Comments: New comments state constraints or non-obvious reasons; none narrate the next line or cite change ids / PR numbers
- [x] A-019 Tests: Every behavior this change adds or alters has a test; `just lint` and `just test-backend` pass

### Security

- [x] A-020 **N/A**: withdrawn in rework cycle 2. R1: The branch name reaches `gh` only as an argument-slice element (a flag value), never through a shell

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

### Review cycle 1 — triage

Six must-fix and two should-fix findings. Taken (T008–T010): two open PRs on one head branch, the
inconclusive `UNKNOWN` confirmation in the Conflicts rule, and the duplicated probe argv. The intake's
M1 bound is corrected. Declined, with reasons:

- **`GH_REPO` in the daemon's environment redirects `gh`** — true of every `gh` call the engine makes
  on `main`; this diff neither adds nor worsens it, and the fix (pinning every call) is its own change.
- **A merged PR from a deleted, recreated branch name counts for the new work** — `main`'s positional
  lookup returned the same PR. A safe rule needs a design decision (a `change` entry may legitimately
  resume a branch whose PR predates the queue item). Follow-up.
- **A wrong `pr_tracked` written before this fix is not revalidated** — a data repair for a state no
  ledger is known to hold. Follow-up if one is found.
- **The M1 per-transition count** — the user was asked and pointed at the M1 result on `main`; it has
  no per-transition data, so the count stays bounded, not measured.
- **One `rk/api` failure that passed on three reruns** — a package this change does not touch; not
  reproduced in the orchestrator's own full run.

### Review cycle 2 — triage

Three must-fix findings, all showing the resolver deciding PR ownership worse than `main`: the
`merge-auto` barrier re-resolving a branch whose PR is already recorded, a merged PR from a recreated
branch name consumed as completion, and `GH_REPO` redirecting the list query. Each has a fix, and each
fix is a design decision with its own failure modes (a stalled queue when ownership cannot be proved).
Rather than add a third layer inside a follow-up, the resolver is withdrawn (T012–T013) and PR
ownership becomes its own change. Taken as well: the Conflicts rule's failed-confirmation and explicit
repository points (T014). Not taken: the once-only dependency escalation (it only arose from the
resolver's ambiguity error) and the variadic constructor (optional).

Known and left for the dedicated change, all present on `main` today: an all-digit branch name is read
by `gh` as a PR number (now refused by the guard instead of tracked, but its real PR is not found); a
fork's PR with the same head branch name; the dependency barrier and plain-item completion trusting a
positional lookup; `GH_REPO` in the daemon's environment.

### Review cycle 3 — triage (extra round approved by the user)

One must-fix: a run record written by the previous binary has no `first` mark, and the new wrapper read
that as "not first", dropping a PR's first observation during a rollout. Taken (R9, T016). The stale
description of the withdrawn resolver in this plan and in the intake is marked superseded so hydrate
does not document it. The remaining findings are reported as present on `main` and stay with the
separate PR-ownership change, as the user decided: an all-digit branch read as a PR number, a fork's
same-named head, the dependency barrier and plain-item completion trusting a positional lookup,
`GH_REPO`, an old `pr_tracked` not revalidated, and a dependency lookup failure escalating every pass.
The M1 per-transition count stays bounded, not measured.

## Deletion Candidates

- `app/backend/internal/operator/export.go:77` — Making the extra probe fields optional on `NewGitHubPRItem` would preserve its four-argument calls and let the projection pass both extra fields directly, removing the forwarding wrapper.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The resolver's query is `gh pr list --head <branch> --state all` with `isCrossRepository` and `headRefName` filters; apply may pick an equivalent `gh` shape if this one cannot express the filter | It is the documented way to select by head branch; the requirement is the behavior, not the flags | S:55 R:85 A:75 D:65 |
| 2 | Confident | A single same-repo `OPEN` PR wins. With no open matches, the newest PR wins | This preserves the priority set by R1 | S:55 R:85 A:75 D:70 |
| 3 | Certain | Memory files are left to hydrate | Pipeline contract | S:85 R:90 A:90 D:85 |
| 4 | Confident | Let the head-filtered query paginate up to the largest portable CLI limit under the existing runner timeout | GitHub CLI defaults to 30 results. A branch with many newer fork PRs or a long PR history can hide the eligible result past that page | S:70 R:85 A:80 D:80 |
| 5 | Confident | For terminal PRs with the same creation timestamp, choose the higher PR number | The number gives a stable result for equal timestamps | S:65 R:85 A:80 D:75 |
| 6 | Confident | Treat a successful lookup with no eligible PR as a normal wait in every caller | The resolver distinguishes an empty result from a failed lookup, so an unfinished item waits quietly and a finished item can show the summary placeholder | S:80 R:85 A:90 D:85 |
| 7 | Confident | Report the open PR numbers in ascending order | PR tracking deduplicates by error text, so response order must not affect the escalation key | S:85 R:90 A:90 D:90 |
| 8 | Confident | Use an additional-fields constructor for projected PRs and keep the standard constructor's signature | Projections append two fields to the standard list. Both paths derive probe arguments and declared fields from one list | S:80 R:90 A:90 D:85 |
| 9 | Confident | Treat a probe with no explicit repository as a failed confirmation | The run cannot establish the repository required for a scoped lookup | S:85 R:90 A:90 D:90 |
| 10 | Certain | Represent the run record's `first` marker as an optional Go `*bool` | The JSON encoder retains either Boolean value and omits the key for entries without a `changed` delta | S:90 R:90 A:95 D:90 |

10 assumptions (2 certain, 8 confident, 0 tentative).
