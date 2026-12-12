# Plan: Multi-PR Tab List

**Change**: 261212-cvkd-multi-pr-tab-list
**Intake**: `intake.md`

## Requirements

### Backend: Fab Status & Window Data Model

#### R1: Full `prs:` List Parsing in `internal/fabstatus`
`fabstatus.State` SHALL carry `PRURLs []string` alongside `PRURL string`. `parseFabStatus` MUST collect every non-empty trimmed scalar item from the `.status.yaml` `prs:` sequence into `PRURLs` in YAML order, deduplicating exact duplicates, and MUST set `PRURL` to the last entry in `PRURLs` for backward compatibility. Any non-scalar entry in `prs:` MUST clear `PRURLs` and `PRURL` without affecting derived `progress` stage states.

- **GIVEN** a `.status.yaml` whose `prs:` sequence lists `https://github.com/sahil87/hexokit/pull/1331`, `https://github.com/sahil87/fab-kit/pull/512`, and a duplicate `https://github.com/sahil87/hexokit/pull/1331`
- **WHEN** `parseFabStatusLink` derives the `fabstatus.State`
- **THEN** `State.PRURLs` equals `["https://github.com/sahil87/hexokit/pull/1331", "https://github.com/sahil87/fab-kit/pull/512"]`
- **AND** `State.PRURL` equals `"https://github.com/sahil87/fab-kit/pull/512"`

#### R2: `PRRef` Schema and `WindowInfo.Prs`
`tmux.WindowInfo` and frontend `WindowInfo` SHALL expose `Prs []PRRef` (`json:"prs,omitempty"` / `prs?: PrRef[]`) alongside the existing scalar `Pr*` fields. Each `PRRef` MUST carry `URL` (`url`), `Number` (`number`), and optional `Repo` (`repo`), `State` (`state`), `IsDraft` (`isDraft`), `Checks` (`checks`), `Review` (`review`), and `FetchedAt` (`fetchedAt`).

- **GIVEN** a window enriched with two pull requests
- **WHEN** the window is serialized to JSON over `GET /api/sessions` or SSE `event: sessions`
- **THEN** `prs` serializes as a JSON array of `PRRef` objects and is omitted when the window has no PRs

### Backend: Multi-PR Derivation, Primary Selection, Collector Join & Nudges

#### R3: Multi-PR Candidate Derivation and Cross-Repo `Repo` Naming in `internal/sessions`
`enrichWindowPR(w *tmux.WindowInfo, fabPRURLs []string)` SHALL collect PR candidates from every pane's `(repoRoot, branch)` in `w.Panes` (resolving `repoRoot` via `config.FindGitRoot(p.Cwd)` per pane, registering via `registerBranchPRFn`, and joining via `snapshotBranchPRFn`) followed by every valid PR URL in `fabPRURLs` (registering via `registerURLPRFn` and joining via `snapshotURLPRFn`). Candidates MUST be deduplicated by canonical PR URL preserving discovery order (active pane's branch PR, other panes' branch PRs in pane order, then `fabPRURLs`). `PRRef.Repo` SHALL be populated with the short repository name parsed from the PR URL (`repo` from `owner/repo`) ONLY when it differs case-insensitively from the window's primary repository name (derived from `w.GitRoot` or the active pane's repo, falling back to the first candidate's repo when `w.GitRoot` is empty); same-repo PRs MUST leave `Repo: ""`.

- **GIVEN** a window with `w.GitRoot = "/code/hexokit"`, an active pane on branch `feat-a` resolving to `https://github.com/sahil87/hexokit/pull/1340`, a second pane on branch `feat-b` resolving to `https://github.com/sahil87/hexokit/pull/1338`, and `fabPRURLs` containing `https://github.com/sahil87/fab-kit/pull/512` and `https://github.com/sahil87/hexokit/pull/1340`
- **WHEN** `enrichWindowPR` runs
- **THEN** `w.Prs` contains three deduplicated entries (`#1340` with `Repo: ""`, `#1338` with `Repo: ""`, and `#512` with `Repo: "fab-kit"`)

#### R4: Primary PR Selection, `w.Prs` Ordering, and Collector Join in `api/sse.go`
Both `enrichWindowPR` and `sseHub.attachPRStatus` SHALL select the window's primary PR by precedence:
1. Active pane's branch PR, if resolved.
2. Worst open PR (`State == "open"` with `Checks == "fail" || Review == "changes_requested"`, then `Checks == "pending"`, then any other `State == "open"`).
3. Newest PR (highest PR number / last in `fabPRURLs`).
`w.Prs` MUST be ordered with `w.Prs[0]` as the primary PR, followed by other open PRs (failing first, then pending, then passing/other open, preserving discovery order within ties), followed by merged/closed PRs. The winning primary `PRRef`'s fields MUST be copied into `w.PrURL`, `w.PrNumber`, `w.PrState`, `w.PrIsDraft`, `w.PrChecks`, `w.PrReview`, and `w.PrFetchedAt` (plus `w.PrMergeable` and `w.PrHeadOid` from the collector snapshot in `attachPRStatus`). In `attachPRStatus`, each entry in `w.Prs` MUST have its collector-only fields (`Checks`, `Review`, `FetchedAt`) reset and re-populated on a `snap[ref.URL]` hit before re-running primary selection and ordering.

- **GIVEN** a window whose active pane has no branch PR and whose `fabPRURLs` has two open PRs `#1331` (checks `pass`) and `#1338` (checks `fail` in the collector snapshot)
- **WHEN** `attachPRStatus` joins the collector snapshot onto `w.Prs`
- **THEN** `#1338` is promoted to `w.Prs[0]` and copied into `w.PrNumber`, `w.PrURL`, `w.PrChecks = "fail"`, while `#1331` follows at `w.Prs[1]`

#### R5: PR Nudge Ownership Tie-Breaker for Forked Fab Windows
In `prNudgeOwners`, when two eligible windows share a PR URL and both have `w.FabChange != ""`, the window with the **newer** window ID (`!prNudgeOlder(w.WindowID, cur.WindowID)`) SHALL win ownership. When neither window has `FabChange != ""`, `prNudgeOlder` MUST continue to break ties.

- **GIVEN** two eligible windows `@10` and `@25` sharing PR `#1340` where both have `FabChange: "261212-cvkd-multi-pr-tab-list"`
- **WHEN** `prNudgeOwners` resolves ownership for PR `#1340`
- **THEN** window `@25` (the newer window ID) is selected as the owner

### Frontend: PR Model, Register Formatting & Surfaces

#### R6: `otherOpenPrSummary` Helper in `pr-status-model.ts`
`otherOpenPrSummary(win: WindowInfo): { count: number; failing: boolean }` SHALL inspect the window's non-primary PR entries (`(win.prs ?? []).slice(1)`) whose `state === "open"`. `count` MUST equal the number of such open PRs (including open drafts; excluding `merged`, `closed`, or unknown states), and `failing` MUST be `true` when any of those open PRs has `checks === "fail" || review === "changes_requested"`.

- **GIVEN** a window with `prs` containing primary `#1340` (`open`, `pass`), secondary `#1338` (`open`, `checks: "fail"`), and `#1331` (`merged`)
- **WHEN** `otherOpenPrSummary(win)` is called
- **THEN** it returns `{ count: 1, failing: true }`

#### R7: Cross-Repo Identifier Formatting in `sidebar/registers.ts`
`registers.ts` SHALL format a PR's identifier as `${pr.repo ? pr.repo : ""}#${pr.number}` (`#1340` when `repo` is empty/absent, `fab-kit#512` when `repo` is `"fab-kit"`). `getPrParts(win)` SHALL include `win.prs?.[0]?.repo` on the primary PR identity segment when present, and per-`PrRef` helpers (`formatPrIdent`, `getPrRefParts`, `getPrRefSegments`, `getPrListEntries`) SHALL provide consistent segment construction across the flyout card, PANE panel, and status bar.

- **GIVEN** a `PrRef` with `number: 512`, `repo: "fab-kit"`, `state: "open"`, `checks: "pass"`
- **WHEN** `getPrRefSegments(pr)` formats the entry
- **THEN** the leading identity segment text is `"fab-kit#512"`

#### R8: Inline `+N` Other-Open-PR Count Badge on Sidebar Row and Status Bar
When `otherOpenPrSummary(win).count > 0`, both the sidebar `WindowRow` (in the fine-pointer right cluster beside `row-pr-glyph` and in the coarse-pointer `status-rail`) and the `StatusBar` `pr` segment (in both the live render and the hidden measurement probe) SHALL render an inline `+N` count badge (`+{count}`), colored `text-signal-red` when `failing` is `true` and `text-text-secondary` otherwise.

- **GIVEN** a window with 2 open PRs where the second open PR has `checks: "fail"`
- **WHEN** `WindowRow` and `StatusBar` render for that window
- **THEN** both render `+1` with class `text-signal-red`

#### R9: Multi-PR List and `+N done ▸` Collapse in Row Flyout Card and PANE Panel
`WindowFlyoutContent` (`row-flyout-card.tsx`) and `WindowContent` (`status-panel.tsx`) SHALL render all entries from `getPrListEntries(win)` (falling back to the scalar `win.prNumber`/`win.prUrl` when `win.prs` is absent):
1. The primary PR renders first with the `pr\u00a0\u00a0` prefix.
2. Subsequent open PRs render immediately below, indented by `4ch` (`"    "` prefix / `pl-[4ch]`).
3. Subsequent done (`merged` or `closed`) PRs render with `opacity-60` on the value span. When there are `<= 2` done non-primary PRs, they render directly; when there are `> 2` done non-primary PRs, they collapse behind an interactive `+N done ▸` toggle that expands them in-place along with a `show less ▴` toggle.

- **GIVEN** a window with 1 primary open PR, 1 secondary open PR (`fab-kit#512`), and 3 done PRs (`#1331` merged, `#1339` merged, `#1336` closed)
- **WHEN** the row flyout card opens
- **THEN** it shows the primary PR on the `pr  ` row, `fab-kit#512` on an indented row, and `+3 done ▸`, which when clicked reveals the 3 dimmed done PR rows and `show less ▴`

#### R10: Per-PR `Open: PR` Actions in Command Palette
`buildOpenPrAction` (`lib/palette/open.ts`, wired in `app.tsx`) SHALL accept `prs?: PrRef[]` alongside `prUrl` and `prNumber`. When `prs` is non-empty, it MUST emit one palette action per entry with URL in `prs` order: `Open: PR ${ident}` for open PRs and `Open: PR ${ident} (${state})` for `merged` or `closed` PRs. When `prs` is empty or absent, it MUST fall back to the scalar `prUrl`/`prNumber`.

- **GIVEN** a current window with `prs` containing `#1340` (`open`), `fab-kit#512` (`open`), and `#1331` (`merged`)
- **WHEN** `buildOpenPrAction` builds the palette actions
- **THEN** it returns three actions labeled `"Open: PR #1340"`, `"Open: PR fab-kit#512"`, and `"Open: PR #1331 (merged)"`

### Non-Goals

- **No `@rk_win_prs` tmux option ledger, `Hide`, or `Make primary` actions**: Auto-writing observed branch PRs into tmux options bakes in false positives on shared worktrees; automatic primary selection removes the need for manual pinning.
- **No `.git/logs/HEAD` reflog parser**: `.status.yaml` `prs:` already records stacked/superseded fab PRs.
- **No per-row provenance labels (`pane 1`, `fab`) or status-bar popover menu**: Provenance tags truncate at 360px flyout width, and the status bar remains a passive mirror.

### Design Decisions

#### Pure Live Multi-PR Derivation with Scalar Primary Preservation
**Decision**: Derive `WindowInfo.Prs` at request time from every pane's `(gitRoot, branch)` plus all URLs in `.status.yaml` `prs:`, select a single primary PR (`active pane's branch PR → worst open PR → newest`), keep `w.Prs[0]` synced to the scalar `w.Pr*` fields, and order remaining PRs with open (failing first) ahead of merged/closed.
**Why**: Preserves backward compatibility for all scalar PR consumers (row glyph, window sorting, PR nudges, operator checks, merge Easter egg) while giving multi-PR surfaces the complete deduplicated list with zero new durable state stores.
**Rejected**: Storing an auto-written `@rk_win_prs` JSON ledger in tmux window options with `hidden` tombstones and `Make primary` CRUD routes — background writes into tmux options bake in false positives when panes share a worktree.
*Introduced by*: 261212-cvkd-multi-pr-tab-list

## Tasks

### Phase 1: Setup & Data Model

- [x] T001 Parse full `prs:` URL slice in `app/backend/internal/fabstatus/fabstatus.go` (`app/backend/internal/fabstatus/fabstatus_test.go`) and add `PRRef` / `Prs` on `WindowInfo` in `app/backend/internal/tmux/tmux.go` and `app/frontend/src/types.ts` <!-- R1, R2 -->

### Phase 2: Core Backend & Frontend Model Implementation

- [x] T002 Implement multi-PR derivation, cross-repo `Repo` naming, and primary PR selection/sorting in `app/backend/internal/sessions/sessions.go` (`app/backend/internal/sessions/sessions_test.go`), collector join + re-selection across `w.Prs` in `app/backend/api/sse.go` (`app/backend/api/pr_status_test.go`), and newer-window `FabChange` tie-breaking in `app/backend/api/pr_nudge.go` (`app/backend/api/pr_nudge_test.go`) <!-- R3, R4, R5 -->
- [x] T003 [P] Add `otherOpenPrSummary` in `app/frontend/src/components/pr-status-model.ts` (`app/frontend/src/components/pr-status-model.test.ts`), cross-repo `repo#N` and per-`PrRef` helpers in `app/frontend/src/components/sidebar/registers.ts` (`app/frontend/src/components/sidebar/registers.test.ts`), and the inline `+N` count badge in `app/frontend/src/components/sidebar/window-row.tsx` (`app/frontend/src/components/sidebar/window-row.test.tsx`) and `app/frontend/src/components/status-bar.tsx` (`app/frontend/src/components/status-bar.test.tsx`) <!-- R6, R7, R8 -->

### Phase 3: Integration & Multi-PR UI Surfaces

- [x] T004 Render multi-PR lists with `4ch` indentation and `+N done ▸` / `show less ▴` collapse in `app/frontend/src/components/sidebar/row-flyout-card.tsx` (`app/frontend/src/components/sidebar/row-flyout-card.test.tsx`) and `app/frontend/src/components/sidebar/status-panel.tsx` (`app/frontend/src/components/sidebar/status-panel.test.tsx`), and emit per-PR `Open: PR` actions in `app/frontend/src/lib/palette/open.ts` (`app/frontend/src/lib/palette/open.test.ts`) and `app/frontend/src/app.tsx` <!-- R9, R10 -->

### Phase 4: Polish, Specs & Verification

- [x] T005 Update `docs/specs/api.md` and `docs/specs/status-pyramid.md`, add/update Playwright e2e coverage in `app/frontend/tests/e2e/`, and run full verification (`just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, `just build`) <!-- R2, R8, R9, R10 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `fabstatus.State.PRURLs` collects all non-empty trimmed scalar `prs:` entries in YAML order (deduplicated) while `State.PRURL` retains the last entry.
- [x] A-002 R2: `tmux.PRRef` and `WindowInfo.Prs` (`json:"prs,omitempty"`) and frontend `PrRef` / `WindowInfo.prs` are defined with matching JSON field names.
- [x] A-003 R3: `enrichWindowPR` registers and snapshots every pane's `(gitRoot, branch)` and every valid URL in `fabPRURLs`, deduplicating by canonical URL and populating `PRRef.Repo` only for cross-repo PRs.
- [x] A-004 R4: Primary PR selection (`active pane's branch PR → worst open PR → newest`) and `w.Prs` ordering run in `enrichWindowPR` and re-run in `attachPRStatus` after joining collector status onto `w.Prs`, syncing `w.Prs[0]` to scalar `w.Pr*` fields.
- [x] A-005 R5: `prNudgeOwners` prefers the newer window ID (`!prNudgeOlder`) when both candidate windows have `FabChange != ""` and keeps `prNudgeOlder` when neither has `FabChange`.
- [x] A-006 R6: `otherOpenPrSummary(win)` returns the count of non-primary open PRs and whether any is failing (`checks === "fail" || review === "changes_requested"`).
- [x] A-007 R7: `registers.ts` formats PR identifiers as `repo#N` when `repo` is non-empty and `#N` otherwise across `getPrParts` and per-`PrRef` helpers.
- [x] A-008 R8: `WindowRow` (both desktop cluster and coarse status rail) and `StatusBar` (both live and measurement probe) render the inline `+N` badge when `otherOpenPrSummary(win).count > 0`, colored `text-signal-red` when `failing` and `text-text-secondary` otherwise.
- [x] A-009 R9: `row-flyout-card.tsx` and `status-panel.tsx` render the primary PR on the `pr` line, indent subsequent open PRs by `4ch`, dim done (`merged`/`closed`) PRs with `opacity-60`, and collapse `> 2` done non-primary PRs behind `+N done ▸` / `show less ▴`.
- [x] A-010 R10: `buildOpenPrAction` and `app.tsx` emit one `Open: PR <ident>` palette action per PR in `win.prs` (with ` (<state>)` for merged/closed PRs) and fall back to scalar `prUrl`/`prNumber` when `prs` is empty/absent.

### Behavioral Correctness

- [x] A-011 R3: In a cross-repo change where `.status.yaml` `prs:` ends with a companion repo PR (`fab-kit#512`) while the active pane is on a branch with `hexokit#1340`, `w.Prs[0]` and `w.PrNumber` reflect `#1340` rather than `#512`.
- [x] A-012 R4: When a window has no active-pane branch PR and a secondary open PR in `w.Prs` flips to `checks: "fail"` in the collector snapshot, `attachPRStatus` promotes that failing PR to primary (`w.Prs[0]` and scalar `w.Pr*`).

### Scenario Coverage

- [x] A-013 R1: Unit tests in `fabstatus_test.go` verify multi-entry `prs:` parsing, deduplication, and malformed sequence handling.
- [x] A-014 R3: Unit tests in `sessions_test.go` verify multi-pane + `fabPRURLs` candidate merging, canonical URL deduplication, cross-repo `Repo` naming, and primary selection.
- [x] A-015 R4: Unit tests in `pr_status_test.go` verify `attachPRStatus` joins collector fields across `w.Prs` and re-orders/re-selects primary when a secondary PR fails.
- [x] A-016 R5: Unit tests in `pr_nudge_test.go` verify `prNudgeOwners` prefers the newer window when both carry `FabChange` and the older window when neither carries `FabChange`.
- [x] A-017 R6: Unit tests in `pr-status-model.test.ts`, `registers.test.ts`, `window-row.test.tsx`, `status-bar.test.tsx`, `row-flyout-card.test.tsx`, `status-panel.test.tsx`, and `open.test.ts` cover all multi-PR frontend behaviors.

### Edge Cases & Error Handling

- [x] A-018 R9: Single-PR windows and legacy payloads with `prs` absent render identically to before across the row, flyout card, PANE panel, status bar, and command palette (no `+0` badge, no collapse toggle).
- [x] A-019 R3: Unresolved `fabPRURLs` entries (not yet in `snapshotURLPRFn`) still appear in `w.Prs` with their parsed PR number, URL, and cross-repo name without panicking or dropping resolved entries.

### Code Quality

- [x] A-020 Pattern consistency: New code follows naming and structural patterns of surrounding Go and TypeScript modules.
- [x] A-021 No unnecessary duplication: Shared PR formatting and ordering helpers are reused across backend (`sessions`/`api`) and frontend (`pr-status-model.ts`/`registers.ts`).
- [x] A-022 Subprocess safety: All Go subprocess calls (if any) use `exec.CommandContext` with timeouts — zero subprocesses added to the SSE hot path.
- [x] A-023 Closed-set types: No new bare string closed sets introduced in Go without a named type and `Parse` function.
- [x] A-024 Type narrowing: Frontend TypeScript uses type guards and narrowing rather than `as` type assertions.
- [x] A-025 Disposable daemon: All multi-PR state is derived live in memory from `.status.yaml`, git, and `gh` snapshots with no write-behind state or database imports.
- [x] A-026 Function size and clarity: Helper functions remain focused (<50 lines where practical) with no god functions, magic strings, or narration comments.
- [x] A-027 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, and `just build` pass with zero errors.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/backend/internal/sessions/sessions.go:756` (`windowBranchRepo`) — single-pane branch selector superseded by `panePRTargets` (`enrichWindowPR` now collects all panes' `(repoRoot, branch)` pairs directly; only called by its legacy unit tests in `sessions_test.go`).
- `app/backend/internal/sessions/sessions.go:781` (`windowPRKey`) — single-pane `(repoDir, branch)` wrapper around `panePRTargets` no longer called by `enrichWindowPR` (retained only for existing unit tests in `sessions_test.go`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Export `SelectPrimaryAndSortPRs` (or `OrderWindowPRs`) from `internal/sessions` so both `enrichWindowPR` and `api.sseHub.attachPRStatus` run identical primary-selection and sorting logic | Prevents duplication between `internal/sessions` and `api` while keeping active-pane provenance intact via `PRRef` or helper state | S:95 R:95 A:95 D:95 |
| 2 | Certain | In `status-panel.tsx`, render additional open PRs and expanded done PRs using the same open-first anchor / copy-button pattern (indented `4ch` for secondary rows) and `+N done ▸` / `show less ▴` toggle as `row-flyout-card.tsx` | Matches plan P1 Frontend Scope item 5 and UI study `docs/wiki/multi-pr-tab-studies.html` | S:94 R:92 A:93 D:92 |

2 assumptions (2 certain, 0 confident, 0 tentative).
