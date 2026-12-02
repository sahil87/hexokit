# Intake: Conflict Sweep Review Follow-ups (land the rework, head-branch guard, S2 memory)

**Change**: 261202-4lv2-conflict-sweep-review-followups
**Created**: 2026-12-02

## Origin

> M1 is in the main brach - got merged in the last few commits
> PR lookup - I merged the current PR by mistake. So from this point onwards whatever you do do after
> a fresh reset to the latest main branch

Conversational, at the end of the `/fab-fff` run for change `261202-dt2l-operator-conflict-sweep`
(step S2 of `fab/plans/sahil/26-12-02-operator-quiet-runs.md`). That run stopped at its third failed
review with two decisions open: the M1 measurement and where to fix the PR lookup. The user answered
both in the message above, and said PR #1236 had been merged by mistake.

What actually happened to #1236: it was merged (squash `0cf63872`) holding **only the first apply
commit**. Its review had failed three times, its two rework rounds were uncommitted in the worktree,
and hydrate never ran. So `main` now has:

- S2's first-apply code, with the first two reviews' findings unfixed;
- no S2 memory (`docs/memory/` says nothing about the conflict sweep);
- the `dt2l` change folder frozen at its first-commit state.

This change starts from latest `main` (`0cf63872`), as the user asked. The uncommitted rework was saved
first (local branch `backup/dt2l-rework-wip`, commit `e9bd754b`) and re-applied on top of `main`; it
applied without conflict and is in the working tree of this change's branch, uncommitted.

`dt2l` cannot continue: its branch's PR is merged, and `/git-pr` refuses a merged branch. Hence a new
change.

The plan file's Decisions and Rules still bind, including the **review bar** (quote it in every review
dispatch): must-fix = merges, pushes, deletes or spawns the wrong thing; loses or corrupts state;
crashes the CLI; breaks a plan requirement. Should-fix = everything else. A change at its third failed
review stops and reports findings grouped by class.

**PR evidence:** `No recording: internal operator loop behavior`, plus the validation run.

## Why

`main` carries behavior three independent reviews called must-fix, and the fixes for most of it exist
only in a working tree. Left alone:

- A done queue item with no recorded branch, or a failing PR lookup, puts an escalation in every
  autopilot pass's result, and every pass escalation starts a model run — the opposite of the plan's
  goal. On `main` this now applies to every merge mode.
- `rk operator track observe` stores `UNKNOWN` over a known `mergeable` / `mergeStateStatus`, so the
  next real move is misread.
- The brief's Conflicts rule looks the PR's base up by number in the run's own directory (another
  repo's PR in a multi-repo ledger), acts on a closed PR, and acts on a conflict already resolved.
- The first-probe row of the transition table is inferred from null `from` values, which lets a
  non-first move through the `BEHIND` mode gate.
- The engine finds an item's PR with `gh pr view <branch>`. That positional ref is ambiguous: an
  all-digit branch is read as a PR number, and a fork's PR with the same head branch name can be taken
  for the item's own — under `merge-auto` that PR would receive the item's merge instruction.
- S3 (the next queue step) builds on this code and on `brief_rules.md`.

### The M1 measurement

The user's answer: M1 is on `main`. What `main` has is the M1 **result** (`#1228`, § M1 — Result in
`fab/plans/sahil/26-11-20-operator-triggers.md`): 278 model runs, 215 no-ops, of which 158 carried
only `new user or chat note` reasons and 9 only `agent_state` reasons. It has no breakdown by PR
transition, and the raw cron logs and check records are not in the repository. So the count S2's brief
asks for can only be bounded: **at most 111 of the 278 runs** could have had only a `changed` reason
on a `pr-*` item — at most 48 of the 215 no-op runs (215 − 158 − 9) plus, at the extreme, all 63 acting
runs — and the transitions behind them are unknown. The transition table
therefore stays the plan's. M2 reports conflict events, which is where a missing row would show.

## What Changes

All Go paths are under `app/backend/`.

### 1. Land the review rework that is already written (re-applied, uncommitted)

These edits are in the working tree now. Apply does not redo them; it confirms they build and pass on
this base, and review covers them as part of this change's diff.

- **PR-tracking escalations reach the pass result once** (`internal/autopilot/prtrack.go`,
  `escalatePRTracking`): no repo, no branch, a failed PR or repo lookup, no PR number. The lookup is
  still retried every pass; the escalation is appended only when its key is new on the item.
- **`UNKNOWN` retention on both observation paths** (`internal/operator/check_probe.go`,
  `internal/operator/track.go`): `operator.Observe` uses the same `retainUnknownMergeability` helper
  as the check's probe.
- **Exact first-probe mark**: `CheckDelta.First`, emitted as `"first": true` on a `changed` delta only
  when the item's `last` was empty; `ChangeRecord.first` carries it; `prChangeNeedsJudgment` uses it
  instead of inferring from null `from` values. A record with no `fields` still fails open.
- **Shared field-name constants** (`operator.PRFieldState`, `PRFieldIsDraft`, `PRFieldMergedAt`,
  `PRFieldMergeable`, `PRFieldMergeStateStatus`); `NewGitHubPRItem` builds its `--json` argument from
  `githubPRProbeFields`; the `QueueDone` wait reason no longer says `merge-auto` only.
- **Brief § Conflicts** (`internal/operator/brief_rules.md`, golden file, `docs/site/skill/operator.md`
  and its synced copy): the live lookup runs in the item's `scope.repo` and asks for
  `baseRefName,state,mergeable`; the run continues only on `OPEN` and `CONFLICTING`; an item without
  `scope.item` goes to the temporary-worktree step.
- **A head-branch check in `trackPR`** (`headRefName` must equal the item's branch). § 2 replaces it.
- `fab/changes/261202-dt2l-operator-conflict-sweep/` — `plan.md`, `.status.yaml`, `.history.jsonl` as
  that change actually ended (tasks T015–T025, both triage notes, `review: failed`). Kept as the record.

### 2. Branch-exact PR lookup — WITHDRAWN during review

> **Superseded.** This section describes a design that was built, reviewed twice and then withdrawn
> from this change (plan.md R1–R3 withdrawn, R6 in force). The engine's PR lookup is `main`'s positional
> `gh pr view <branch>`; the only addition is the head-branch guard in `trackPR` named in § 1. PR
> ownership is a separate, later change, by the user's decision. The text below is kept as the record
> of what was tried — **hydrate must not document it as behavior.**


The engine resolves "the PR of this item's branch" in five places, all through `viewPR(ctx, repo,
<branch>, fields)` = `gh pr view <branch> --json …`, plus `requiredChecks` (`gh pr checks <branch>`):

| Caller | File | Used for |
|---|---|---|
| `trackPR` | `internal/autopilot/prtrack.go` | projecting the PR, the `pr_tracked` marker |
| `plainAgentDone` | `internal/autopilot/gate.go` | a plain item's completion (PR merged, or open with checks not pending) |
| `depPRExists` | `internal/autopilot/gate.go` | a dependency's PR exists |
| `depMerged` | `internal/autopilot/gate.go` | the `merge-auto` barrier: the dependency's PR reads `MERGED` |
| completion summary | `internal/autopilot/step.go` | the PR URL row |

Replace the positional lookup with one resolver that returns the PR **whose head is this branch in
this repository**:

- Query by head branch, never by positional ref — e.g. `gh pr list --head <branch> --state all --json
  number,url,state,headRefName,isCrossRepository,createdAt` in the item's repo. The branch is a flag
  value, so an all-digit name is a branch name.
- Keep only PRs with `headRefName == <branch>` and `isCrossRepository == false` (a fork's same-named
  branch is not the item's PR).
- More than one left (a closed PR and its replacement): prefer `OPEN`, else the most recently created.
- None left: "no PR" — the same normal, retried, non-escalating state `noPRFound` is today.
- All five callers use the resolver. `requiredChecks` is given the resolved PR **number**, not the
  branch name.
- The `trackPR` head-branch check from § 1 becomes redundant and is removed with its escalation.
- Read-only status paths keep their current quietness (`e.readOnly` handling is unchanged).
- Every call still goes through the engine's `e.gh` runner (`exec.CommandContext` with a timeout).

Review cases to cover with tests (they are the reviewer's reproductions):

- Item on branch `41`, its own PR is #92, PR #41 is open from a fork's branch `41` → `pr-92` is
  projected; nothing is written for #41.
- Item on branch `941`, open PR #92, no PR #941 → projected on the first pass.
- `merge-auto` predecessor `a` on branch `41` with its PR #92 open and an unrelated PR #41 merged →
  the dependent is **not** spawned.
- A plain item's completion and the summary row resolve the branch's own PR in the same setups.

### 3. First-probe `UNKNOWN` test (`internal/operator/check_probe_test.go`)

Add the case S2's brief names: an item with an **empty** `last` whose first probe reads `UNKNOWN` for
`mergeable` (and `mergeStateStatus`) stores `UNKNOWN`, and the delta is `first`. The existing test seeds
`last` with a null and so does not cover it.

### 4. Small cleanup

`internal/autopilot/prtrack_test.go`: one `noPRMutations` call duplicates the command allowlist check
directly below it; drop the duplicate.

### 5. Memory for all of S2

Hydrate never ran for `dt2l`, so this change's hydrate writes memory for the whole conflict sweep as
it stands after this change, not only for the follow-ups.

## Affected Memory

- `run-kit/operator-autopilot`: (modify) PR projection for every merge mode and the `watch:` `then`;
  Q1's guard; once-only PR-tracking escalations; the head-branch guard in `trackPR` (the lookup itself
  is unchanged — no resolver)
- `run-kit/operator-loop`: (modify) actionable PR transitions (table, `fields` and `first` on the run
  record, the legacy-record rule for a missing `first`, the no-field-data fallback, the `BEHIND` mode lookup), the quiet-streak exemption
- `run-kit/operator-state`: (modify) `UNKNOWN` retention on the probe and `Observe` paths, the
  merged-PR case, `first` on the `changed` delta
- `run-kit/operator-brief`: (modify) the Conflicts subsection, `watch:` authority

## Impact

- `app/backend/internal/autopilot/`: `gate.go`, `observe.go`, `prtrack.go`, `step.go`, `rules.go`,
  `queue.go` and tests. The dependency barrier, plain-item completion and the summary row look PRs up
  exactly as on `main`.
- `app/backend/internal/operator/` and `internal/operatorloop/`: the re-applied rework only, plus one
  test.
- `docs/site/skill/operator.md`, `app/backend/cmd/rk/skill/operator.md` (re-applied).
- `rk operator check --json` gains `"first": true` on a first-probe `changed` delta (additive).
- No frontend change. Nothing is installed or restarted (plan Rule 1).
- The operator queue saw #1236 merge, so it may start S3 from `main` before this lands; S3 and this
  change both edit `internal/operator/brief_rules.md`.

### Non-goals

- S3, R1/R2, M2; any change to merge authority; new probe fields; frontend work.
- Re-opening the transition table without data.
- Review bar, as above.

## Open Questions

- None blocking. The M1 per-transition count remains unknown (see § Why); the user's answer is taken
  as "the M1 result on `main` is the available evidence".

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Work starts from latest `main` (`0cf63872`) on a new branch and a new change; `dt2l` is not continued | User instruction; `/git-pr` refuses a branch whose PR is merged | S:90 R:85 A:95 D:90 |
| 2 | Confident | The saved rework is re-applied here rather than dropped | It fixes findings three reviews raised and `main` still has; the user asked to keep working, from a fresh base | S:65 R:85 A:80 D:75 |
| 3 | Confident | Superseded: the PR lookup is NOT changed in this change beyond the `trackPR` head-branch guard; PR ownership is a separate change | Two reviews showed the resolver deciding ownership worse than `main`; the user then decided to keep it separate | S:85 R:75 A:80 D:80 |
| 4 | Certain | Superseded: no resolver is shipped; its code remains in this branch's first commit for the later change | Withdrawn in rework cycle 2 | S:85 R:85 A:80 D:80 |
| 5 | Confident | The M1 result on `main` is treated as the available evidence; the transition table is unchanged | The user pointed at it; it bounds the count (≤ 111 of 278 runs; ≤ 48 of the 215 no-ops) but has no per-transition data | S:60 R:85 A:65 D:70 |
| 6 | Certain | This change's hydrate covers all of S2 | `dt2l` merged without hydrate, so no other change will write that memory | S:70 R:85 A:85 D:80 |
| 7 | Confident | `dt2l`'s change folder is updated to how that change actually ended and left unarchived | It is the honest record; archiving is the user's call | S:50 R:90 A:70 D:65 |

7 assumptions (3 certain, 4 confident, 0 tentative, 0 unresolved).
