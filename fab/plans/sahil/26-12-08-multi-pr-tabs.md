# Multi-PR tabs — every PR a tab produced, without burning `gh` calls

> Plan doc, written 2026-12-08 and simplified 2026-12-12. It records the agreed design, the live
> measurements behind the budget, what was cut during review, and the two-step execution order
> (`P0 → P1`). UI study: [`docs/wiki/multi-pr-tab-studies.html`](../../../docs/wiki/multi-pr-tab-studies.html)
> (live mock of the sidebar row, flyout card, status bar, command palette, and phone across three
> scenarios).

**Problem.** A tab shows one PR. Real tabs produce several: panes on different branches, or a
stacked / cross-repo change in `.status.yaml` `prs:`. Today `fabstatus.parseFabStatus` keeps only
the last `prs:` entry, and `enrichWindowPR` takes that single URL *or* the active pane's branch and
drops the rest. In a cross-repo change that means the tab can show the `fab-kit` companion PR
instead of the branch you are on.

**Where the limit is.** HexoKit, at every layer: `fabstatus.parseFabStatus` keeps only the last
`prs:` URL, `enrichWindowPR` takes the fab URL *or* one pane's branch, `WindowInfo` has scalar
`Pr*` fields only, and every frontend surface renders one PR. fab-kit already stores `prs:` as a
list (`fab status add-pr` appends without duplicates). **No fab-kit change is required.**

---

## Decisions (locked — do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| Pure live derivation | A tab's PRs are derived from all URLs in `.status.yaml` `prs:` + every pane's `(gitRoot, branch)` in the tab, deduplicated by canonical URL | Covers stacked/superseded/cross-repo fab PRs and multi-pane/multi-worktree tabs with zero new state stores |
| One primary PR | The scalar `Pr*` fields stay and hold the primary PR; `Prs []PRRef` is added beside them | Row glyph, sorting, nudges, operator, and merge Easter egg keep working unchanged |
| Primary order | Active pane's branch PR → worst open PR → newest | Fixes today's "last `prs:` entry" bug and follows pane focus automatically without manual pinning |
| Row & status-bar `+N` | Glyph/segment of the primary PR + inline `+N` = the tab's other **open** PRs, red when any is failing | Merged/closed need no action; a failing PR cannot hide behind a green primary glyph; status bar stays a passive mirror |
| Cross-repo PRs | `repo#N` when the repo differs from the tab's `GitRoot`; `#N` otherwise | Short; the common single-repo case stays `#N` |
| PR budget first | The refresh-budget fixes (P0) land before P1 adds per-pane/per-change PRs | Measured below: merged branch PRs outside the 100-PR index currently poll every 30 s forever |

---

## What was cut in the 2026-12-12 simplification review

| Cut item | Why it was dropped |
|---|---|
| **P0 50-alias GraphQL batcher** | `prstatus_detect.go` (`Detector`) already watches every resolved `OPEN` PR every 15 s via conditional REST (`If-None-Match` ETag — 0 rate-limit cost on `304`) and calls `RefreshURLs` on change. Skipping `MERGED` on the branch path (until local `HEAD` moves) + 10 min TTL on `CLOSED` and unflagged `OPEN` misses achieves the same budget drop in ~30 lines |
| **P2 auto-written `@rk_win_prs` JSON ledger + `Hide` + `Make primary` + HTTP routes** | Having the background refresher write observed branch PRs into tmux options bakes in false positives on shared worktrees, which was the only reason `hidden` tombstones, `Hide from this tab…`, and CRUD routes were needed. Automatic primary order removes the need for `Make primary` |
| **P3 `.git/logs/HEAD` reflog parser** | Redundant with `.status.yaml` `prs:` for fab stacks; deferred unless non-fab single-pane branch switching proves common after P1 ships |
| **P4 child tabs (`@rk_win_parent`)** | A child tab already has its own row, status dot, PR glyph, and flyout card in the sidebar |
| **Provenance `source` tags & status-bar popover menu** | `pane 1`/`fab` tags caused 360 px flyout truncation; the status bar stays a passive mirror with an inline `+N` count while the flyout, PANE panel, and `⌘K` hold the clickable list |

---

## Measured state (2026-12-08)

Read from `GET /api/servers` and `GET /api/sessions?server=…` on each host (`mini` and `agent1`
were not reachable from ws-03).

| Host | Tabs | Tabs with a PR | Open | Merged | Closed | PR outside the 100-PR "your PRs" index |
|---|---|---|---|---|---|---|
| ws-01 | 35 | 12 | 7 (4 draft) | 5 | 0 | 9 (6 open `wvrdz/loom`, 3 merged) |
| ws-02 | 28 | 11 | 2 | 9 | 0 | 1 merged |
| ws-03 | 20 | 5 | 0 | 5 | 0 | 2 merged |
| **Total** | **83** | **28** | **9** | **19** | **0** | **12** |

Findings:

- **The done PRs that pile up are merged, not closed.** 19 of 28 PR tabs show a merged PR.
- **The index covers only about three days.** The collector's single GraphQL call fetches your 100
  most recently updated PRs; a merged PR drops out of the index within days while its tab stays open.
- **Outside the index, every branch PR is re-checked every 30 s, forever.** `refreshURL`
  (`prstatus_branch.go:1380`) already stops at `MERGED`, but `refreshWhere` on the branch path only
  caches "no PR" negatives (10 min) and re-runs `gh pr list --head <branch>` every 30 s once a
  merged PR falls out of the viewer index.
- **Today's cost:** 12 PRs outside the index → ~12 `gh` calls per 30 s ≈ **1,440 calls/hour** across
  three hosts.

---

## Budget after P0

| Loop | Cadence | Calls/hour |
|---|---|---|
| "Your PRs" collector (unchanged) | 90 s | 40 |
| Conditional-REST ETag detector for open PRs (unchanged; `304` is free) | 15 s | 0 on `304`; 1 targeted refresh on flip |
| Merged PRs (branch and URL paths) | never again (unless local branch `HEAD` moves from `headRefOid`) | 0 |
| Closed PRs & unflagged open PRs outside the viewer index | 10 min (`branchPRNegativeTTL`) | ≤ 6 per outside-index PR |
| New branches with no PR yet | once per branch per 10 min (unchanged) | small |

---

## P0 — PR refresh budget (prerequisite; backend-only)

### Scope & Files

- `app/backend/internal/prstatus/prstatus_branch.go`
  - `branchEntry` & `urlEntry` structs: add `checkedAt time.Time` (in-memory only, not persisted to seed) recording when the entry was last resolved via the `gh` fallback (`r.exec` / `r.viewExec`).
  - `refreshWhere` (`:1100–1370`):
    1. **Terminal `MERGED` on the branch path:** After the default-branch exclusion and `viewerIndexPR` check, if `onlyURLs == nil` and the standing `e.pr != nil` has `strings.EqualFold(e.pr.State, "MERGED")` and `e.pr.HeadRefOid != ""`:
       - Resolve local `HEAD` via the existing per-pass `headMemo` (`r.headExec(ctx, p.repoDir)`).
       - When `head.ok && head.sha == e.pr.HeadRefOid`, skip `r.exec` (`gh pr list`) — the branch still points at the merged commit. When `head.sha != e.pr.HeadRefOid` (new commits on a reused branch), fall through and re-resolve via `r.exec`.
    2. **10 min TTL (`branchPRNegativeTTL`) on `CLOSED` and unflagged `OPEN` outside-index entries:** When `onlyURLs == nil` (a regular 30 s tick, not a `Detector`-triggered `RefreshURLs` pass) and `e.pr != nil` (`CLOSED` or `OPEN`) and `!e.checkedAt.IsZero() && now.Sub(e.checkedAt) < branchPRNegativeTTL`:
       - If `e.pr.HeadRefOid != ""`, check `headMemo`; when `head.ok && head.sha == e.pr.HeadRefOid`, skip `r.exec` until `branchPRNegativeTTL` elapses.
       - Stamp `e.checkedAt = now` whenever `r.exec` succeeds.
  - `refreshURL` (`:1375–1420`):
    - Already returns early when `strings.EqualFold(entry.pr.State, "MERGED")`.
    - Add a `checkedAt` timestamp on `urlEntry`: when `!covered` (missed `viewerURLs`) and `onlyURLs == nil` and `entry.pr != nil` (`CLOSED` or `OPEN`) and `!entry.checkedAt.IsZero() && now.Sub(entry.checkedAt) < branchPRNegativeTTL`, return early without spawning `r.viewExec`. (`refreshURL` receives `targeted bool` or `onlyURLs != nil` so `RefreshURLs` from `Detector` always bypasses `checkedAt` and re-fetches immediately.)
- `app/backend/internal/prstatus/prstatus_branch_test.go`
  - Add unit tests:
    1. `TestBranchRefresher_MergedBranchSkippedUntilHeadMoves`: a branch entry resolved to `MERGED` (outside `viewerIndex`) issues 0 `gh pr list` calls on subsequent ticks while `headExec` returns `HeadRefOid`, and re-runs `gh pr list` on the first tick where `headExec` returns a new SHA.
    2. `TestBranchRefresher_ClosedAndOutsideIndexOpenThrottled`: `CLOSED` and `OPEN` entries outside the viewer index skip `gh pr list` / `gh pr view` within `branchPRNegativeTTL` on regular ticks (`RefreshNow`), while `RefreshURLs` (the `Detector` path) re-resolves immediately regardless of `checkedAt`.
- **Affected Memory:** `docs/memory/run-kit/architecture/pr-status.md`

### Verification & Evidence

- Run `just lint` and `just test-backend`.
- **PR Evidence:** Backend-only (`No evidence: refresh-budget change has no UI or CLI output change`), accompanied by the unit test results in the PR body.

---

## P1 — Multi-PR list per tab (live derivation + UI)

### Backend Scope & Files

1. **`app/backend/internal/fabstatus/fabstatus.go` (`:28`, `:115`) & `fabstatus_test.go`**
   - Add `PRURLs []string` to `fabstatus.State`.
   - In `parseFabStatus`, collect every non-empty trimmed scalar from the `prs:` sequence into `prURLs []string` (preserving YAML order, deduplicated). Set `PRURL` to the last entry for backward compatibility.
2. **`app/backend/internal/tmux/tmux.go` (`:1100`)**
   - Define `PRRef`:
     ```go
     type PRRef struct {
         URL       string     `json:"url"`
         Number    int        `json:"number"`
         Repo      string     `json:"repo,omitempty"`
         State     string     `json:"state,omitempty"`
         IsDraft   bool       `json:"isDraft,omitempty"`
         Checks    string     `json:"checks,omitempty"`
         Review    string     `json:"review,omitempty"`
         FetchedAt *time.Time `json:"fetchedAt,omitempty"`
     }
     ```
   - Add `Prs []PRRef `json:"prs,omitempty"`` on `tmux.WindowInfo` beside the existing scalar `Pr*` fields.
3. **`app/backend/internal/sessions/sessions.go` (`:737–830`, `:1025`) & `sessions_test.go`**
   - Replace the single-choice `enrichWindowPR(w *tmux.WindowInfo, fabPRURL string)` with `enrichWindowPR(w *tmux.WindowInfo, fabPRURLs []string)`:
     - Collect every pane's `(repoRoot, branch)` from `w.Panes` (using `config.FindGitRoot(p.Cwd)` per pane, tracking which `repoRoot+branch` belongs to the active pane). Register each with `registerBranchPRFn` and snapshot via `snapshotBranchPRFn`.
     - Register every valid URL in `fabPRURLs` with `registerURLPRFn` and snapshot via `snapshotURLPRFn`.
     - Merge candidates into `w.Prs`, deduplicating by canonical PR URL (preserving discovery order: active pane's branch PR, other panes' branch PRs in pane order, then `fabPRURLs`).
     - Populate `PRRef.Repo` with the short repository name (`repo` from `owner/repo` parsed out of the PR URL) **only** when it differs case-insensitively from the window's primary repo name (derived from `w.GitRoot` basename / origin, or the first PR's `owner/repo` when `w.GitRoot` is empty). Same-repo PRs leave `Repo: ""` so the frontend renders `#N`.
   - **Primary PR selection** (applied in `enrichWindowPR` and re-evaluated in `attachPRStatus` once collector `Checks`/`Review` are joined):
     1. Active pane's branch PR, if resolved.
     2. Worst open PR (`State == "open"` with `Checks == "fail" || Review == "changes_requested"`, then `Checks == "pending"`, then any `State == "open"`).
     3. Newest PR (highest PR number / last in `fabPRURLs`).
     - Copy the winning `PRRef`'s fields into `w.PrURL`, `w.PrNumber`, `w.PrState`, `w.PrIsDraft`, `w.PrChecks`, `w.PrReview`, `w.PrFetchedAt` so all existing scalar consumers (glyph, sorting, nudges, operator, Easter egg) work without change.
     - Sort `w.Prs` so `w.Prs[0]` is always the primary PR, followed by other open PRs (failing first, then pending/pass), followed by merged/closed PRs.
4. **`app/backend/api/sse.go` (`:1895` `attachPRStatus`) & `pr_status_test.go`**
   - In `attachPRStatus`, iterate over `w.Prs`: for each `PRRef`, reset collector-only fields (`Checks`, `Review`, `FetchedAt`) and join `snap[ref.URL]` when present (updating `State`, `IsDraft`, `Checks`, `Review`, `FetchedAt`).
   - Re-run the primary-selection + `w.Prs` ordering helper so a secondary open PR whose checks flip to `"fail"` in the collector can become primary (when the active pane has no branch PR of its own) and always sorts to the top of the non-primary open list. Sync the primary `PRRef` back to `w.Pr*` (including `PrMergeable` and `PrHeadOid` from `snap[*w.PrURL]`).
5. **`app/backend/api/pr_nudge.go` (`:219` `prNudgeOwners`) & `pr_nudge_test.go`**
   - When two windows share a PR URL and both have `w.FabChange != ""`, prefer the **newer** window ID (`!prNudgeOlder(w.WindowID, cur.WindowID)`) so a forked tab working on the active branch receives the nudge rather than an older parent tab sharing the worktree; keep `prNudgeOlder` when neither window carries `FabChange`.

### Frontend Scope & Files

1. **`app/frontend/src/types.ts` (`:222`)**
   - Add `PrRef` interface matching `tmux.PRRef` (`url`, `number`, `repo?`, `state?`, `isDraft?`, `checks?`, `review?`, `fetchedAt?`) and `prs?: PrRef[]` on `WindowInfo`.
2. **`app/frontend/src/components/pr-status-model.ts` & `pr-status-model.test.ts`**
   - Add a helper `otherOpenPrSummary(win: WindowInfo): { count: number; failing: boolean }` over `(win.prs ?? []).slice(1)` (or entries whose `url !== win.prUrl`) where `state === "open"`: `count` is the number of other open PRs, and `failing` is true when any has `checks === "fail" || review === "changes_requested"`.
3. **`app/frontend/src/components/sidebar/registers.ts` (`:174`) & `registers.test.ts`**
   - Extend `getPrParts` / `getPrSegments` (or add `getPrListParts(win: WindowInfo)`) so a `PrRef` formats its identifier as `${pr.repo ? pr.repo : ""}#${pr.number}` (`#1340` for same-repo, `fab-kit#512` for cross-repo).
4. **`app/frontend/src/components/sidebar/window-row.tsx` & `window-row.test.tsx`**
   - Beside the primary PR glyph (both desktop right cluster and coarse-pointer status rail), when `otherOpenPrSummary(win).count > 0`, render the `+N` count badge (`text-[10px] font-mono leading-none`, `text-signal-red` when `failing`, `text-text-secondary` otherwise).
5. **`app/frontend/src/components/sidebar/row-flyout-card.tsx` (`:986`) & ` status-panel.tsx` (`:599`)**
   - Render `win.prs` (falling back to the scalar `win.prNumber`/`win.prUrl` when `win.prs` is absent):
     - First row (`pr  ` prefix): primary PR link row (`repo#N` when cross-repo).
     - Subsequent open PRs: indented (`pl-[4ch]`) clickable PR link rows.
     - Subsequent done (`merged`/`closed`) PRs: shown directly when `<= 2`; collapsed behind an interactive `+N done ▸` / `show less ▴` toggle when `> 2` (dimmed `opacity-60` on done rows).
6. **`app/frontend/src/components/status-bar.tsx` (`:879`) & `status-bar.test.tsx`**
   - Inside the `pr` segment (both live and hidden measurement probe so `computeStatusBarFold` measures the exact width), append the `+N` badge when `otherOpenPrSummary(win).count > 0` (`text-signal-red` when `failing`, `text-text-secondary` otherwise).
7. **`app/frontend/src/lib/palette/open.ts` (`:99` `buildOpenPrAction`) & `app/frontend/src/app.tsx` (`:4782`)**
   - Accept `prs?: PrRef[]` alongside `prUrl`/`prNumber`. Emit one `Open: PR <ident>` action per entry in `prs` (falling back to the scalar `prUrl`/`prNumber` when `prs` is empty/absent), with terminal state noted for non-open entries (`Open: PR #1331 (merged)`).

### Specs & Memory to Update in P1

- **Specs:** `docs/specs/api.md` (`prs` array on `WindowInfo`), `docs/specs/status-pyramid.md` (primary PR rule + `+N` open-count badge).
- **Memory:** `docs/memory/run-kit/tmux-sessions.md`, `docs/memory/run-kit/ui/status-signals.md`, `docs/memory/run-kit/ui/sidebar.md`, `docs/memory/run-kit/ui/keyboard-and-palette.md`.

### Verification & Evidence

- Run `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e`, and `just build`.
- **PR Evidence:** Record Before/After web demos (`just demo <name> --before`) covering desktop and mobile viewports with a multi-PR tab (panes on two branches + cross-repo/stacked `prs:` entries in `.status.yaml`), plus Playwright e2e verification.

---

## Execution Order

```
P0 refresh budget ──► P1 multi-PR list & UI
```

Both changes target `main` in sequential PRs. `P0` is backend-only and lands first; `P1` builds on `P0`.
