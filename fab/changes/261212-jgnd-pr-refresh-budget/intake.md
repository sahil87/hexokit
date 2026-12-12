# Intake: PR Refresh Budget

**Change**: 261212-jgnd-pr-refresh-budget
**Created**: 2026-12-12

## Origin

> Execute step P0 (PR refresh budget) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-08-multi-pr-tabs.md. Read the whole plan first (Decisions and Rules bind you), then implement only the P0 Brief.

Initiated as step `P0` of the two-step multi-PR tabs plan (`fab/plans/sahil/26-12-08-multi-pr-tabs.md`, simplified 2026-12-12). All design decisions in the plan are locked:

- **PR budget first (`P0 → P1`)**: The refresh-budget fixes land in a dedicated backend-only PR before `P1` expands PR derivation to every `.status.yaml` `prs:` URL and every pane's `(gitRoot, branch)` in a tab.
- **No 50-alias GraphQL batcher**: `prstatus_detect.go` (`Detector`) already watches every resolved `OPEN` PR every 15 s via conditional REST (`If-None-Match` ETag — 0 rate-limit cost on `304`) and calls `RefreshURLs` on change. Skipping `MERGED` on the branch path (while local `HEAD` still equals `headRefOid`) plus a 10-minute TTL (`branchPRNegativeTTL`) on `CLOSED` and unflagged `OPEN` entries outside the viewer index achieves the budget drop in ~30 lines without a second GraphQL query path.

## Why

1. **Problem**: `Collector` fetches the authenticated user's 100 most recently updated PRs every 90 s and publishes them into `BranchRefresher`'s viewer head-index (`viewerIndex`) and URL map (`viewerURLs`). On live hosts (measured 2026-12-08 across `ws-01`, `ws-02`, `ws-03`: 83 tabs, 28 with a PR, 19 merged, 9 open), the 100-PR viewer index covers only ~3 days of activity. Once a PR drops out of the 100-PR index — or belongs to another author (`wvrdz/loom`) — `BranchRefresher` misses the index and falls back to spawning `gh pr list --head <branch>` (or `gh pr view <url>`) on every 30 s tick.
2. **Consequence**: While `refreshURL` (`prstatus_branch.go`) already treats `MERGED` as terminal, `refreshWhere` on the branch path only caches "no PR" negatives (`negativeAt`, 10 min) and re-runs `gh pr list --head <branch>` every 30 s forever once a merged, closed, or non-indexed open PR is outside `viewerIndex`. Across three hosts, 12 outside-index PRs burned ~1,440 `gh` calls/hour. Expanding `P1` to register every pane's branch and every `.status.yaml` `prs:` entry per tab would multiply this background `gh` spend unless `BranchRefresher` bounds outside-index lookups first.
3. **Approach**:
   - Treat `MERGED` branch entries as terminal on regular ticks while the repo's local `HEAD` still equals `e.pr.HeadRefOid` (using the per-pass `headMemo` and `r.headExec`), re-resolving via `r.exec` only if local `HEAD` moves (e.g., new commits on a reused branch).
   - Stamp an in-memory `checkedAt time.Time` on `branchEntry` and `urlEntry` when resolved via the `gh` fallback (`r.exec` / `r.viewExec`), and throttle repeat `gh` fallback calls for `CLOSED` and outside-index `OPEN` entries to `branchPRNegativeTTL` (10 min) on regular ticks (`onlyURLs == nil`) while local `HEAD` is unchanged, while allowing `Detector`-triggered `RefreshURLs` (`onlyURLs != nil`) to bypass `checkedAt` and re-resolve immediately.

## What Changes

### 1. In-Memory `checkedAt` Timestamps on `branchEntry` and `urlEntry` (`app/backend/internal/prstatus/prstatus_branch.go`)

Add `checkedAt time.Time` (in-memory only, not persisted to `prstatus.json` disk seed DTOs) to both `branchEntry` and `urlEntry`:

```go
type branchEntry struct {
	pr         *BranchPR
	observedAt time.Time
	negativeAt time.Time
	checkedAt  time.Time
	seeded     bool
}

type urlEntry struct {
	pr         *BranchPR
	observedAt time.Time
	failedAt   time.Time
	checkedAt  time.Time
}
```

### 2. Branch-Path `MERGED` Skip and `CLOSED`/`OPEN` Outside-Index TTL in `refreshWhere` (`app/backend/internal/prstatus/prstatus_branch.go`)

In `refreshWhere`:

1. Capture the standing `pr *BranchPR` and `checkedAt time.Time` (or `freshCheck bool` when `onlyURLs == nil && e.pr != nil && !e.checkedAt.IsZero() && now.Sub(e.checkedAt) < branchPRNegativeTTL`) on each `pending` item under `r.mu.Lock()`.
2. Extract or share a per-pass `repoHead(ctx, repoDir, headMemo)` helper used by both `refreshWhere` and `ownedCandidates` so `r.headExec(ctx, repoDir)` runs at most once per repo per pass.
3. **Terminal `MERGED` on the branch path**: After the default-branch exclusion and `viewerIndexPR` check, when `onlyURLs == nil` and the standing `p.pr != nil` has `strings.EqualFold(p.pr.State, "MERGED")` and `p.pr.HeadRefOid != ""`:
   - Resolve local `HEAD` via `headMemo` (`r.repoHead(ctx, p.repoDir, headMemo)`).
   - When `head.ok && head.sha == p.pr.HeadRefOid`, skip `r.exec` (`gh pr list`) — the branch still points at the merged commit.
   - When `!head.ok` or `head.sha != p.pr.HeadRefOid` (new commits on a reused branch), fall through to the `gh` fallback (`r.exec`).
4. **10 min TTL (`branchPRNegativeTTL`) on `CLOSED` and unflagged `OPEN` outside-index entries**: When `onlyURLs == nil` (a regular 30 s tick or `RefreshNow`, not a `Detector`-triggered `RefreshURLs` pass) and the standing `p.pr != nil` (`CLOSED` or `OPEN`) and `!p.checkedAt.IsZero() && now.Sub(p.checkedAt) < branchPRNegativeTTL`:
   - When `p.pr.HeadRefOid != ""`, check `headMemo`; when `head.ok && head.sha == p.pr.HeadRefOid`, skip `r.exec` until `branchPRNegativeTTL` elapses.
   - Note: check these skip conditions BEFORE calling `ghAvailableNow()` so a pass where every outside-index pair is skipped by `MERGED` or `checkedAt` does not spawn a `gh auth status` availability probe.
5. **Stamp `checkedAt`**:
   - When `r.exec` succeeds (and `parseBranchPRs` and `ownedCandidates` succeed) and `pr != nil`, stamp `e.checkedAt = now` (and `e.negativeAt = time.Time{}`).
   - When `pr == nil` (true negative), stamp `e.negativeAt = now` and clear `e.checkedAt = time.Time{}`.
   - When resolved via default-branch exclusion or `viewerIndexPR`, clear `e.checkedAt = time.Time{}`.

### 3. URL-Path `CLOSED`/`OPEN` Outside-Index TTL in `refreshURL` (`app/backend/internal/prstatus/prstatus_branch.go`)

Update `refreshURL` signature to accept `targeted bool` (passed as `onlyURLs != nil` from `refreshWhere`):

```go
func (r *BranchRefresher) refreshURL(ctx context.Context, rawURL string, targeted bool, ghAvailableNow func() bool)
```

In `refreshURL`:
- Keep the existing early return when `!present || (entry.pr != nil && strings.EqualFold(entry.pr.State, "MERGED"))`.
- When `!covered` (missed `viewerURLs`):
  - Before calling `ghAvailableNow()` or `r.viewExec`, if `!targeted && entry.pr != nil && !entry.checkedAt.IsZero() && now.Sub(entry.checkedAt) < branchPRNegativeTTL`, return early without spawning `r.viewExec`.
  - When `r.viewExec` succeeds and updates `current.pr = &pr`, stamp `current.checkedAt = now` (and clear `current.failedAt = time.Time{}`). When resolved from `viewerURLs` (`covered == true`), clear `current.checkedAt = time.Time{}`.

### 4. Unit Tests (`app/backend/internal/prstatus/prstatus_branch_test.go`)

Add unit tests covering the new refresh budget rules:
1. `TestBranchRefresher_MergedBranchSkippedUntilHeadMoves`: a branch entry resolved to `MERGED` (outside `viewerIndex`) issues 0 `gh pr list` calls on subsequent ticks while `headExec` returns `HeadRefOid`, and re-runs `gh pr list` on the first tick where `headExec` returns a new SHA.
2. `TestBranchRefresher_ClosedAndOutsideIndexOpenThrottled`: `CLOSED` and `OPEN` entries outside the viewer index (both branch path via `r.exec` and URL path via `r.viewExec`) skip `gh pr list` / `gh pr view` within `branchPRNegativeTTL` on regular ticks (`RefreshNow`), re-resolve once `branchPRNegativeTTL` elapses or local `HEAD` moves, and re-resolve immediately when `RefreshURLs` (the `Detector` path) is called regardless of `checkedAt`.
3. Update any existing unit tests in `prstatus_branch_test.go` that invoke consecutive `refresh` passes at the same mock timestamp and identical `fixture-head` expecting unthrottled repeat `r.exec` calls on an already-resolved `OPEN` branch entry (e.g., `TestBranchRefresher_WakeBurstDrivesExactlyOneExtraPass`, `TestBranchRefresher_OriginLookupFailsOpenAndIsCached`) so their setups align with the new `checkedAt` / `HeadRefOid` contract.

## Affected Memory

- `run-kit/architecture/pr-status`: (modify) Document terminal `MERGED` branch skipping while local `HEAD` matches `headRefOid` and the `branchPRNegativeTTL` (`checkedAt`) throttle on outside-index `CLOSED`/`OPEN` branch and URL entries (with `RefreshURLs` bypass).

## Impact

- **`app/backend/internal/prstatus/prstatus_branch.go`**: `branchEntry`, `urlEntry`, `refreshWhere`, `refreshURL`.
- **`app/backend/internal/prstatus/prstatus_branch_test.go`**: New unit tests and existing test alignment.
- **`docs/memory/run-kit/architecture/pr-status.md`**: Memory hydration for the updated refresh budget behavior.
- **No frontend, CLI, or API schema changes**: Pure backend refresh-cadence optimization inside `internal/prstatus`.

## Open Questions

None — scope, file locations, data structures, and test cases are fully specified in the locked plan (`fab/plans/sahil/26-12-08-multi-pr-tabs.md` § P0).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope strictly to P0 (backend refresh budget in `internal/prstatus`), leaving P1 multi-PR derivation and UI for the subsequent change | Explicitly instructed by user prompt and locked plan execution order `P0 → P1` | S:100 R:95 A:100 D:100 |
| 2 | Certain | Keep `checkedAt` in-memory only on `branchEntry` and `urlEntry` without changing `prstatus.json` disk seed DTOs | Locked in P0 plan scope; startup seed remains never-authoritative and re-validates on first refresh | S:95 R:95 A:95 D:95 |
| 3 | Certain | Check `MERGED` head-match skip and `checkedAt` TTL skip before calling `ghAvailableNow()` in `refreshWhere` and `refreshURL` | Preserves the package's lazy availability probe invariant so throttled passes spawn zero `gh` subprocesses | S:90 R:95 A:95 D:95 |
| 4 | Certain | Update existing unit tests that re-run `refresh` at the same timestamp and `fixture-head` when asserting repeat `gh pr list` calls | Constitution § Test Integrity requires tests to match the updated specification when outside-index `OPEN` entries become throttled by `checkedAt` | S:85 R:90 A:90 D:85 |

4 assumptions (4 certain, 0 confident, 0 tentative, 0 unresolved).
