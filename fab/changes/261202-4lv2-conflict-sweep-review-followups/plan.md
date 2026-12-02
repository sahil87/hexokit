# Plan: Conflict Sweep Review Follow-ups (land the rework, branch-exact PR lookup, S2 memory)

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

### Autopilot: branch-exact PR lookup

#### R1: One resolver finds the PR whose head is the item's branch in the item's repository
The engine SHALL resolve "the PR of this branch" through one function that queries by head branch
(never a positional `gh pr view <ref>` / `gh pr checks <ref>` with a branch name), keeps only PRs whose
`headRefName` equals the branch exactly and that are not cross-repository, and, when more than one
remains, returns the `OPEN` one, else the most recently created. With none remaining it SHALL report
"no PR" in a way callers can tell from a failed lookup. It SHALL run through the engine's existing
`gh` runner.

- **GIVEN** an item on branch `941` with open PR #92 and no PR #941
- **WHEN** the resolver runs
- **THEN** it returns PR #92
- **GIVEN** an item on branch `41` whose own PR is #92, and PR #41 open from a fork's branch `41`
- **WHEN** the resolver runs
- **THEN** it returns PR #92 and never PR #41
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

#### A branch's PR is found by head, not by positional ref
**Decision**: One resolver lists PRs by head branch and filters to same-repository, exact-head matches.
**Why**: `gh pr view <ref>` and `gh pr checks <ref>` read an all-digit ref as a PR number and accept a
fork's same-named head; under `merge-auto` the wrong PR would receive a merge instruction or satisfy a
dependency barrier.
**Rejected**: Checking `headRefName` after a positional lookup — it rejects the wrong PR but can never
find the right one for a numeric branch, and does not tell a fork's branch from the repository's own.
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

## Execution Order

- T001 first (a green baseline before touching the lookup). T002 before T003 and T004. T005 after T003 and T004. T007 last.

## Acceptance

### Functional Completeness

- [ ] A-001 R1: One resolver finds a branch's PR by head branch, exact `headRefName`, same repository; `OPEN` preferred, else newest; "no PR" is distinguishable from a failed lookup
- [ ] A-002 R2: `trackPR`, `plainAgentDone`, `depPRExists`, `depMerged` and the completion summary all use the resolver; `requiredChecks` receives a PR number
- [ ] A-003 R3: `trackPR` has no head-branch mismatch check or escalation
- [ ] A-004 R4: A test covers an empty-`last` first probe reading `UNKNOWN`
- [ ] A-005 R5: The rework listed in the intake § What Changes 1 is present and behaves as described

### Behavioral Correctness

- [ ] A-006 R2: No engine code path passes a branch name as a positional ref to `gh pr view` or `gh pr checks`
- [ ] A-007 R2: "No PR" keeps its meaning at every call site (retried, held, not done, `(no PR found)`), and read-only status paths escalate nothing new

### Scenario Coverage

- [ ] A-008 R1: A test shows branch `941` with PR #92 is projected on the first pass
- [ ] A-009 R2: A test shows branch `41` with own PR #92 and a fork PR #41 yields `pr-92` only
- [ ] A-010 R2: A test shows the `merge-auto` dependent is not spawned off an unrelated merged PR #41
- [ ] A-011 R1: A test shows the open PR wins over a closed one on the same branch

### Edge Cases & Error Handling

- [ ] A-012 R1: A failed `gh` call in the resolver is an error, not "no PR", and escalates as before
- [ ] A-013 R5: A PR-tracking escalation with an already-recorded key is absent from the next pass's result

### Code Quality

- [ ] A-014 Pattern consistency: New code follows the naming, comment and test patterns of `internal/autopilot` and `internal/operator`
- [ ] A-015 No unnecessary duplication: The lookup exists once; `viewPR`/`noPRFound` are gone if unused; no field name or `gh` argument list is repeated as a literal outside tests
- [ ] A-016 Readability: No function this change adds or edits is a god function (>50 lines without clear reason)
- [ ] A-017 Subprocesses: Every `gh` call goes through the engine's `exec.CommandContext` runner with its timeout; no shell strings
- [ ] A-018 Comments: New comments state constraints or non-obvious reasons; none narrate the next line or cite change ids / PR numbers
- [ ] A-019 Tests: Every behavior this change adds or alters has a test; `just lint` and `just test-backend` pass

### Security

- [ ] A-020 R1: The branch name reaches `gh` only as an argument-slice element (a flag value), never through a shell

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The resolver's query is `gh pr list --head <branch> --state all` with `isCrossRepository` and `headRefName` filters; apply may pick an equivalent `gh` shape if this one cannot express the filter | It is the documented way to select by head branch; the requirement is the behavior, not the flags | S:55 R:85 A:75 D:65 |
| 2 | Confident | With several same-repo PRs on one branch, `OPEN` wins, else the newest by creation time | It matches what a person means by "this branch's PR" and what `gh pr view <branch>` preferred | S:55 R:85 A:75 D:70 |
| 3 | Certain | Memory files are left to hydrate | Pipeline contract | S:85 R:90 A:90 D:85 |
| 4 | Confident | Let the head-filtered query paginate up to the largest portable CLI limit under the existing runner timeout | GitHub CLI defaults to 30 results. A branch with many newer fork PRs or a long PR history can hide the eligible result past that page | S:70 R:85 A:80 D:80 |
| 5 | Confident | Choose the newest among multiple open PRs, and choose the higher PR number when timestamps tie | The plan prioritizes open PRs and creation time. The number gives a stable result for equal timestamps | S:65 R:85 A:80 D:75 |
| 6 | Confident | Treat a successful lookup with no eligible PR as a normal wait in every caller | The resolver distinguishes an empty result from a failed lookup, so an unfinished item waits quietly and a finished item can show the summary placeholder | S:80 R:85 A:90 D:85 |

6 assumptions (1 certain, 5 confident, 0 tentative).
