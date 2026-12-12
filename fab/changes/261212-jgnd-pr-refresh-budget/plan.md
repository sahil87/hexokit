# Plan: PR Refresh Budget

**Change**: 261212-jgnd-pr-refresh-budget
**Intake**: `intake.md`

## Requirements

### Backend: PR Refresh Budget (`internal/prstatus`)

#### R1: Terminal MERGED Branch Skip While Local HEAD Matches HeadRefOid
On a regular refresh tick (`onlyURLs == nil`), after the default-branch exclusion and `viewerIndexPR` check, `BranchRefresher.refreshWhere` MUST skip `r.exec` (`gh pr list`) when the standing `branchEntry.pr` is non-nil, has `strings.EqualFold(pr.State, "MERGED")`, has a non-empty `pr.HeadRefOid`, and the repository's memoized local `HEAD` (`r.headExec(ctx, repoDir)`) succeeds with `head.sha == pr.HeadRefOid`. When local `HEAD` cannot be resolved or `head.sha != pr.HeadRefOid` (e.g., new commits on a reused branch), `refreshWhere` MUST fall through to the `gh` fallback.

- **GIVEN** a registered `(repoDir, branch)` entry whose standing `pr` is `MERGED` with `HeadRefOid == "abc123"` and which is absent from `viewerIndex`
- **WHEN** `refresh` (`onlyURLs == nil`) runs while `headExec` returns `"abc123\n"`
- **THEN** `r.exec` (`gh pr list`) is not invoked and the `MERGED` entry remains served from `Snapshot`
- **AND** when `headExec` subsequently returns `"def456\n"`, `refresh` invokes `r.exec` to re-resolve the branch

#### R2: Outside-Index CLOSED and OPEN Branch Entry TTL Throttle
`branchEntry` MUST record an in-memory `checkedAt time.Time` whenever `r.exec` succeeds and resolves a non-nil `BranchPR` (clearing `checkedAt` on default-branch exclusion, `viewerIndexPR` hit, or a nil `pr` negative). On a regular refresh tick (`onlyURLs == nil`), after the default-branch exclusion and `viewerIndexPR` check, `BranchRefresher.refreshWhere` MUST skip `r.exec` when the standing `branchEntry.pr` is non-nil (`CLOSED` or `OPEN`), `!checkedAt.IsZero() && now.Sub(checkedAt) < branchPRNegativeTTL`, `pr.HeadRefOid != ""`, and the memoized local `HEAD` (`r.headExec(ctx, repoDir)`) succeeds with `head.sha == pr.HeadRefOid`. A targeted `RefreshURLs` pass (`onlyURLs != nil`) MUST bypass `checkedAt` and re-resolve matching entries immediately.

- **GIVEN** a registered `(repoDir, branch)` entry resolved via `r.exec` to an `OPEN` or `CLOSED` PR with `HeadRefOid == "abc123"` outside `viewerIndex`
- **WHEN** a regular `refresh` / `RefreshNow` runs before `branchPRNegativeTTL` (10 min) elapses and `headExec` still returns `"abc123\n"`
- **THEN** `r.exec` is not invoked
- **AND** when `RefreshURLs` is called with the PR's URL inside `branchPRNegativeTTL`, or when `branchPRNegativeTTL` elapses, `r.exec` runs and updates the entry

#### R3: Outside-Index CLOSED and OPEN URL Entry TTL Throttle
`urlEntry` MUST record an in-memory `checkedAt time.Time` whenever `r.viewExec` (`gh pr view`) succeeds and resolves a URL entry (clearing `checkedAt` when resolved from `viewerURLs`). When `refreshURL` misses `viewerURLs` (`!covered`), it MUST return early without invoking `r.viewExec` if `!targeted` (`onlyURLs == nil`), `entry.pr != nil` (`CLOSED` or `OPEN`), and `!entry.checkedAt.IsZero() && now.Sub(entry.checkedAt) < branchPRNegativeTTL`. A targeted `RefreshURLs` pass (`targeted == true`) MUST bypass `checkedAt` and invoke `r.viewExec` immediately.

- **GIVEN** a registered URL entry resolved via `r.viewExec` to an `OPEN` or `CLOSED` PR outside `viewerURLs`
- **WHEN** a regular `refresh` / `RefreshNow` runs before `branchPRNegativeTTL` (10 min) elapses
- **THEN** `r.viewExec` is not invoked
- **AND** when `RefreshURLs` is called with that URL inside `branchPRNegativeTTL`, or when `branchPRNegativeTTL` elapses, `r.viewExec` runs immediately

### Non-Goals

- Persisting `checkedAt` to `prstatus.json` — `checkedAt` is an in-memory throttle stamp only; startup seeds remain re-validated on the first refresh pass.
- Multi-PR derivation and UI (`P1`) — handled in the follow-up change after `P0` lands.

### Design Decisions

#### Terminal MERGED branch skip + 10-minute TTL on outside-index entries over a 50-alias GraphQL batcher
**Decision**: Skip `gh pr list` on regular ticks for `MERGED` branch entries whose local `HEAD` still matches `headRefOid`, and throttle `gh pr list` / `gh pr view` on regular ticks to `branchPRNegativeTTL` (10 min) via an in-memory `checkedAt` stamp for outside-index `CLOSED` and `OPEN` entries while `RefreshURLs` bypasses `checkedAt`.
**Why**: Live measurements across `ws-01`, `ws-02`, and `ws-03` showed that PRs outside the 100-PR viewer index are predominantly merged PRs (plus cross-author open PRs) re-running `gh pr list` every 30 s (~1,440 calls/hour). Meanwhile, `Detector` (`prstatus_detect.go`) already polls every resolved `OPEN` PR every 15 s via free conditional REST (`304 Not Modified`) and triggers `RefreshURLs` on change. Skipping `MERGED` until local `HEAD` moves and throttling outside-index `CLOSED`/`OPEN` fallbacks to 10 min on regular ticks achieves the same `gh` call reduction in ~30 lines without maintaining a second GraphQL query path.
**Rejected**: A 50-alias GraphQL batcher in `prstatus_branch.go` — redundant with `Detector`'s 15 s conditional-REST watch on open PRs and adds unnecessary query assembly and parsing complexity.
*Introduced by*: 261212-jgnd-pr-refresh-budget

## Tasks

### Phase 1: Core Implementation

- [x] T001 Add in-memory `checkedAt time.Time` to `branchEntry` and `urlEntry`, extract shared per-pass `repoHead` helper, and skip `r.exec` in `refreshWhere` for terminal `MERGED` branch entries when `onlyURLs == nil` and local `HEAD` equals `HeadRefOid` in `app/backend/internal/prstatus/prstatus_branch.go` <!-- R1 -->
- [x] T002 Throttle outside-index `CLOSED` and `OPEN` entries by `branchPRNegativeTTL` (`checkedAt`) on regular ticks (`onlyURLs == nil`) and bypass `checkedAt` on `RefreshURLs` (`onlyURLs != nil`) in `refreshWhere` and `refreshURL` in `app/backend/internal/prstatus/prstatus_branch.go` <!-- R2 -->

### Phase 2: Tests & Verification

- [x] T003 Add `TestBranchRefresher_MergedBranchSkippedUntilHeadMoves` and `TestBranchRefresher_ClosedAndOutsideIndexOpenThrottled` and update existing repeat-refresh tests for `checkedAt` throttling in `app/backend/internal/prstatus/prstatus_branch_test.go` <!-- R3 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `refreshWhere` skips `r.exec` on regular ticks when a branch entry's standing `pr` is `MERGED` with `HeadRefOid != ""` and the repo's local `HEAD` matches `HeadRefOid`, and re-runs `r.exec` when local `HEAD` moves
- [x] A-002 R2: `refreshWhere` stamps `branchEntry.checkedAt` on positive `r.exec` resolutions and skips `r.exec` on regular ticks within `branchPRNegativeTTL` when local `HEAD` matches `HeadRefOid`, while `RefreshURLs` bypasses `checkedAt`
- [x] A-003 R3: `refreshURL` stamps `urlEntry.checkedAt` on `r.viewExec` resolutions and skips `r.viewExec` on regular ticks within `branchPRNegativeTTL` when `!covered`, while `RefreshURLs` bypasses `checkedAt`

### Behavioral Correctness

- [x] A-004 R1: Both the `MERGED` head-match skip and the `checkedAt` TTL skip run before `ghAvailableNow()` so a fully-throttled pass issues zero `gh` availability probes
- [x] A-005 R2: `checkedAt` is in-memory only and does not alter `prstatus.json` persistence DTOs or schema

### Scenario Coverage

- [x] A-006 R1: `TestBranchRefresher_MergedBranchSkippedUntilHeadMoves` verifies 0 `gh pr list` calls while `headExec` returns `HeadRefOid` and re-resolution when `headExec` returns a new SHA
- [x] A-007 R3: `TestBranchRefresher_ClosedAndOutsideIndexOpenThrottled` verifies `CLOSED` and `OPEN` branch and URL entries skip `gh` within `branchPRNegativeTTL` on regular ticks and re-resolve immediately via `RefreshURLs`

### Edge Cases & Error Handling

- [x] A-008 R1: When `headExec` fails (`!head.ok`) or `HeadRefOid` is empty, `refreshWhere` falls through to `r.exec` rather than falsely skipping

### Code Quality

- [x] A-009 Pattern consistency: New code follows naming and structural patterns of `internal/prstatus`
- [x] A-010 No unnecessary duplication: `repoHead` memoization is shared between `refreshWhere` and `ownedCandidates`
- [x] A-011 Subprocess safety: All `git` and `gh` calls continue using `exec.CommandContext` with explicit argument slices and timeouts
- [x] A-012 Comment discipline: Comments state invariants and constraints without narrating the next line or citing change IDs

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Share per-pass `repoHead(ctx, repoDir, headMemo)` between `refreshWhere` and `ownedCandidates` | Ensures `git rev-parse HEAD` still runs at most once per repo per pass (`TestBranchRefresherHeadResolvedOncePerRepoPerPass`) | S:95 R:95 A:95 D:95 |
| 2 | Certain | Clear `checkedAt` when an entry resolves via `viewerIndexPR`, `viewerURLs`, default-branch exclusion, or a nil `pr` negative | Ensures `checkedAt` only reflects the last `gh` fallback resolution (`r.exec` / `r.viewExec`) | S:90 R:95 A:95 D:90 |

2 assumptions (2 certain, 0 confident, 0 tentative).
