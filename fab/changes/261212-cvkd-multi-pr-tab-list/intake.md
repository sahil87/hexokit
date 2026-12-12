# Intake: Multi-PR Tab List

**Change**: 261212-cvkd-multi-pr-tab-list
**Created**: 2026-12-12

## Origin

> Execute step P1 (Multi-PR list per tab) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-08-multi-pr-tabs.md. Read the whole plan first (Decisions and Rules bind you), then implement only the P1 Brief.

One-shot invocation executing step P1 of the two-step Multi-PR tabs plan (`fab/plans/sahil/26-12-08-multi-pr-tabs.md`, UI study `docs/wiki/multi-pr-tab-studies.html`). Step P0 (`261212-jgnd-pr-refresh-budget`) has already landed on `main`, establishing the refresh budget (skipping terminal `MERGED` branch PRs when local `HEAD` matches `headRefOid`, and 10-minute `branchPRNegativeTTL` throttling on outside-index `CLOSED`/`OPEN` entries). All decisions and simplification cuts from the 2026-12-12 plan review are locked.

## Why

1. **Problem**: A tab currently surfaces at most one pull request. Real tabs routinely produce or work across multiple PRs: panes on different branches/worktrees inside one tab, stacked/superseded PRs recorded in `.status.yaml` `prs:`, or cross-repo companion PRs (e.g., a `fab-kit` PR alongside a `hexokit` PR). Today `fabstatus.parseFabStatus` keeps only the last `prs:` entry, `sessions.enrichWindowPR` takes that single URL *or* one pane's branch and drops the rest, `tmux.WindowInfo` has only scalar `Pr*` fields, and every frontend surface renders a single PR.
2. **Consequence**: In a cross-repo change, a tab can show the companion repo's PR (the last entry in `prs:`) instead of the active branch's PR. In a multi-pane tab where a secondary pane's PR has failing CI checks, that failure is completely invisible behind the primary PR's green glyph. Users also cannot open non-primary PRs from the flyout card, PANE panel, or command palette (`⌘K`).
3. **Why this approach**:
   - **Pure live derivation (Constitution II & X)**: Deriving a tab's PR list at request time from all URLs in `.status.yaml` `prs:` plus every pane's `(gitRoot, branch)` (deduplicated by canonical URL) covers stacked, superseded, cross-repo, and multi-pane tabs without introducing new durable state stores, background tmux option writes (`@rk_win_prs` was cut because background writes bake in false positives on shared worktrees), or manual `Hide` / `Make primary` CRUD routes.
   - **One primary PR + `Prs []PRRef`**: Keeping the existing scalar `Pr*` fields populated with the winning primary PR while adding `Prs []PRRef` beside them preserves backward compatibility for the sidebar row glyph, window sorting, PR nudges, operator checks, and merge Easter egg while empowering multi-PR surfaces.
   - **Automatic primary order (active pane's branch PR → worst open PR → newest)**: Fixes the "last `prs:` entry wins" bug, follows pane focus automatically, and promotes failing open PRs when the active pane has no branch PR of its own.
   - **Inline `+N` open-PR badge**: Showing the primary PR glyph/segment plus an inline `+N` count of the tab's *other open* PRs (colored `text-signal-red` when any other open PR is failing) ensures a failing PR never hides behind a green primary glyph while completed (`merged`/`closed`) stacks stay quiet.

## What Changes

### 1. Backend: Parse Full `prs:` List in `internal/fabstatus`

In `app/backend/internal/fabstatus/fabstatus.go` (and `fabstatus_test.go`):

- Add `PRURLs []string` to `fabstatus.State`:
  ```go
  type State struct {
      Change       string
      Stage        string
      DisplayState string
      PRURL        string
      PRURLs       []string
  }
  ```
- In `parseFabStatus(data []byte) (states []stageState, prURLs []string)`:
  - Collect every non-empty trimmed scalar item from the `prs:` YAML sequence into `prURLs []string`, preserving YAML order and deduplicating exact duplicates.
  - If any item in `prs:` is not a `yaml.ScalarNode`, clear `prURLs = nil` and break (matching existing malformed-sequence handling).
  - In `parseFabStatusLink`, populate `PRURLs: prURLs` and set `PRURL` to the last entry (`prURLs[len(prURLs)-1]` when non-empty) for backward compatibility.

### 2. Backend: Add `PRRef` and `WindowInfo.Prs` in `internal/tmux`

In `app/backend/internal/tmux/tmux.go`:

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
- Add `Prs []PRRef `json:"prs,omitempty"`` on `tmux.WindowInfo` alongside the existing scalar `PrURL`, `PrNumber`, `PrState`, `PrChecks`, `PrReview`, `PrIsDraft`, `PrFetchedAt`, `PrMergeable`, and `PrHeadOid` fields.

### 3. Backend: Multi-PR Derivation, Cross-Repo Naming, and Primary Selection in `internal/sessions`

In `app/backend/internal/sessions/sessions.go` (and `sessions_test.go`):

- Replace `enrichWindowPR(w *tmux.WindowInfo, fabPRURL string)` with `enrichWindowPR(w *tmux.WindowInfo, fabPRURLs []string)` (and update the call site in `FetchLiveSessions` to pass `fab.PRURLs`):
  - **Candidate collection**:
    1. Walk `w.Panes`: for each pane with non-empty `Cwd` and `GitBranch`, resolve `repoDir := p.Cwd` and if `root := config.FindGitRoot(repoDir); root != ""` use `repoDir = root`. Track which `(repoDir, branch)` belongs to the active pane (`p.IsActive`). Register each unique `(repoDir, branch)` with `registerBranchPRFn(repoDir, branch)` and query `snapshotBranchPRFn(repoDir, branch)`. Order pane candidates with the active pane's branch PR first (if resolved), followed by other panes' branch PRs in pane order.
    2. Walk `fabPRURLs`: for each URL where `prstatus.PRNumberFromURL(rawURL)` succeeds, call `registerURLPRFn(rawURL)` and query `snapshotURLPRFn(rawURL)`. When `snapshotURLPRFn` resolves a `BranchPR`, use its mapped state (`prstatus.MapBranchState(pr.State)`), `pr.IsDraft`, and canonical `pr.URL` (when non-empty); when unresolved, keep the raw URL and parsed number with empty state.
    3. Merge all candidates into `w.Prs`, deduplicating by canonical PR URL (preserving discovery order: active pane's branch PR, other panes' branch PRs in pane order, then `fabPRURLs`). If an earlier pane entry and a later entry share the same canonical URL, keep a single `PRRef` (retaining active-pane provenance if either was the active pane's branch PR).
  - **Cross-repo `PRRef.Repo` population**:
    - Parse the PR's `owner/repo` (and short `repo` name) from its URL (`https://<host>/<owner>/<repo>/pull/<n>`).
    - Determine the window's primary repo short name: `filepath.Base(w.GitRoot)` when `w.GitRoot != ""` (stripping any worktree suffix if applicable or matching against the active pane's resolved PR repo / `w.GitRoot` basename; specifically, if `w.GitRoot` is a worktree or repo directory, compare case-insensitively against `filepath.Base(w.GitRoot)` and, when the active pane's branch PR is resolved, that PR's `repo`, or when `w.GitRoot == ""` the first PR's `repo`).
    - Populate `PRRef.Repo` with the short `repo` name **only** when it differs case-insensitively from the window's primary repo name. Same-repo PRs leave `Repo: ""` so the frontend renders `#N`, while cross-repo PRs have `Repo: "fab-kit"` so the frontend renders `fab-kit#512`.
  - **Primary PR selection & `w.Prs` ordering** (shared helper exported or callable from both `enrichWindowPR` and `sse.attachPRStatus`):
    1. **Active pane's branch PR**, if resolved.
    2. **Worst open PR**: among entries with `State == "open"` (or `State == ""` unconfirmed open from `fabPRURLs`), rank failing first (`Checks == "fail" || Review == "changes_requested"`), then pending (`Checks == "pending"`), then any other `State == "open"`.
    3. **Newest PR**: highest `Number` / last in `fabPRURLs`.
    - Sort `w.Prs` so `w.Prs[0]` is always the selected primary PR, followed by other open PRs (failing first: `Checks == "fail" || Review == "changes_requested"`, then `Checks == "pending"`, then passing/other open, preserving discovery order within ties), followed by done (`State == "merged" || State == "closed"`) PRs preserving discovery order.
    - Copy `w.Prs[0]` into the scalar `w.PrURL`, `w.PrNumber`, `w.PrState`, `w.PrIsDraft`, `w.PrChecks`, `w.PrReview`, `w.PrFetchedAt` fields (or clear them when `len(w.Prs) == 0`).

### 4. Backend: Collector Join Across `w.Prs` in `api/sse.go`

In `app/backend/api/sse.go` (`attachPRStatus`, `:1895`) and `app/backend/api/pr_status_test.go`:

- In `attachPRStatus`, for each window:
  - Reset scalar collector-only fields (`w.PrChecks`, `w.PrReview`, `w.PrFetchedAt = "", "", nil`, `w.PrMergeable, w.PrHeadOid = "", ""`).
  - If `len(w.Prs) > 0`:
    - For each `i := range w.Prs`: reset collector-only fields (`w.Prs[i].Checks = ""`, `w.Prs[i].Review = ""`, `w.Prs[i].FetchedAt = nil`). If `st, ok := snap[w.Prs[i].URL]; ok`, set `w.Prs[i].State = st.State`, `w.Prs[i].IsDraft = st.IsDraft`, `w.Prs[i].Checks = st.Checks`, `w.Prs[i].Review = st.ReviewDecision`, and `fetchedAt := st.FetchedAt; w.Prs[i].FetchedAt = &fetchedAt`.
    - Re-run the primary-selection + `w.Prs` ordering helper so that if the active pane has no branch PR of its own and a secondary open PR's checks flip to `"fail"` in the collector, that failing PR becomes primary (`w.Prs[0]`), and failing non-primary open PRs always sort to the top of the non-primary open list.
    - Sync `w.Prs[0]` back to `w.PrURL`, `w.PrNumber`, `w.PrState`, `w.PrIsDraft`, `w.PrChecks`, `w.PrReview`, `w.PrFetchedAt`, and if `st, ok := snap[*w.PrURL]; ok`, set `w.PrMergeable = string(st.Mergeable)` and `w.PrHeadOid = st.HeadOid`.
  - Keep fallback handling when `len(w.Prs) == 0 && w.PrURL != nil && *w.PrURL != ""` so hand-constructed `WindowInfo` structs in existing tests that only set `w.PrURL` continue to work identically.

### 5. Backend: PR Nudge Tie-Breaking in `api/pr_nudge.go`

In `app/backend/api/pr_nudge.go` (`prNudgeOwners`, `:219`) and `app/backend/api/pr_nudge_test.go`:

- When two eligible windows share a PR URL:
  - A window with `w.FabChange != ""` still beats one with `cur.FabChange == ""`.
  - When **both** have `w.FabChange != ""` (`w.FabChange != "" && cur.FabChange != ""`), prefer the **newer** window ID (`!prNudgeOlder(w.WindowID, cur.WindowID)`), so a forked child tab actively working on the branch receives the nudge rather than an older parent tab sharing the worktree.
  - When **neither** has `FabChange` (`w.FabChange == "" && cur.FabChange == ""`), keep `prNudgeOlder(w.WindowID, cur.WindowID)` (oldest window wins).

### 6. Frontend: Types, Model Helpers, and Register Formatting

1. **`app/frontend/src/types.ts`**:
   - Add `PrRef` interface and `prs?: PrRef[]` on `WindowInfo`:
     ```ts
     export interface PrRef {
       url: string;
       number: number;
       repo?: string;
       state?: "open" | "merged" | "closed";
       isDraft?: boolean;
       checks?: "pass" | "fail" | "pending" | "none";
       review?: "approved" | "changes_requested" | "review_required" | "none";
       fetchedAt?: string;
     }
     ```
2. **`app/frontend/src/components/pr-status-model.ts` & `pr-status-model.test.ts`**:
   - Add `otherOpenPrSummary(win: WindowInfo): { count: number; failing: boolean }`:
     - Inspects non-primary entries in `win.prs` (`(win.prs ?? []).slice(1)`, or entries whose `url !== win.prUrl` when `win.prUrl` is set) whose `state === "open"`.
     - `count` is the number of such other open PRs.
     - `failing` is `true` when any of them has `checks === "fail" || review === "changes_requested"`.
3. **`app/frontend/src/components/sidebar/registers.ts` & `registers.test.ts`**:
   - Format a PR's identifier as `${pr.repo ? pr.repo : ""}#${pr.number}` (`#1340` for same-repo, `fab-kit#512` for cross-repo).
   - Update `getPrParts(win)` so the primary PR uses `win.prs?.[0]?.repo` when present (`${repo ? repo : ""}#${win.prNumber}`), and add per-`PrRef` helpers (`formatPrIdent(pr: Pick<PrRef, "number" | "repo">): string`, `getPrRefParts(pr: PrRef): PrParts`, `getPrRefSegments(pr: PrRef): PrSegment[]`, `getPrListEntries(win: WindowInfo): PrRef[]`) so the flyout card, PANE status panel, and status bar share one formatting authority.

### 7. Frontend: Sidebar Row, Flyout Card, PANE Panel, Status Bar, and Command Palette

1. **`app/frontend/src/components/sidebar/window-row.tsx` & `window-row.test.tsx`**:
   - Beside the primary PR glyph in both the desktop right cluster (`data-testid="row-pr-glyph"`) and the coarse-pointer status rail (`data-testid="status-rail"`), when `otherOpenPrSummary(win).count > 0`, render the inline `+N` count badge (`data-testid="row-pr-more"`, `text-[10px] font-mono leading-none`, `text-signal-red` when `failing` is true, `text-text-secondary` otherwise).
   - On desktop, the `+N` badge sits alongside the rest-state PR glyph and hides on row hover / focus-within just like `row-pr-glyph`. On coarse pointers, adjust the rail's PR slot width if needed so the glyph + `+N` fit cleanly inside the status rail without shifting the chevron.
2. **`app/frontend/src/components/sidebar/row-flyout-card.tsx` & `app/frontend/src/components/sidebar/status-panel.tsx`**:
   - Render `win.prs` (falling back to a single-element list from scalar `win.prNumber`/`win.prUrl`/`win.prState`/`win.prIsDraft`/`win.prChecks`/`win.prReview` when `win.prs` is absent or empty):
     - First row (`pr\u00a0\u00a0` prefix): primary PR link row (`repo#N` when cross-repo, `#N` when same-repo), keeping existing `data-testid="row-flyout-pr-link"` / `data-testid="row-flyout-pr"` (and `PrLinkRow` in `status-panel.tsx`) so single-PR tests and semantics remain intact.
     - Subsequent open PRs (`state === "open"` or `!state`): rendered immediately below as indented (`pl-[4ch]` / 4-space prefix) clickable PR link rows.
     - Subsequent done PRs (`state === "merged" || state === "closed"`): dimmed (`opacity-60` on the segment value span). Shown directly when `done.length <= 2`; when `done.length > 2`, collapsed behind an interactive `+N done ▸` toggle button (`pl-[4ch] text-text-secondary hover:text-text-primary`) that expands the done rows and shows a `show less ▴` toggle at the end (`onClick` stops propagation so toggling never selects the row or closes the flyout).
3. **`app/frontend/src/components/status-bar.tsx` & `status-bar.test.tsx`**:
   - Inside the `pr` segment (in both the live render and the hidden measurement probe so `computeStatusBarFold` measures the exact width), when `otherOpenPrSummary(win).count > 0`, append the `+N` badge (`data-testid="status-bar-pr-more"`, `text-signal-red` when `failing`, `text-text-secondary` otherwise) after the `↗` glyph (or segment body).
4. **`app/frontend/src/lib/palette/open.ts` (`buildOpenPrAction`) & `app/frontend/src/app.tsx`**:
   - Extend `buildOpenPrAction` to accept `prs?: PrRef[]` (alongside `prUrl` and `prNumber` for fallback).
   - When `prs` is non-empty, emit one `OpenPaletteAction` per entry in `prs` (in `prs` order: primary first, then others):
     - Primary / first entry keeps `id: "open-pr"` (or unique IDs `open-pr` for index 0 and `open-pr-${pr.number}` / `open-pr-${i}` for subsequent entries).
     - Label formats as `Open: PR ${ident}` for open PRs (where `ident` is `${pr.repo ?? ""}#${pr.number}`), and appends ` (${pr.state})` for terminal (`merged` / `closed`) entries, e.g. `Open: PR #1331 (merged)` or `Open: PR fab-kit#512`.
   - When `prs` is empty/absent, fall back to the existing scalar `prUrl`/`prNumber` behavior.
   - Update `app.tsx` (`:4782`) to pass `currentWindow?.prs` to `buildOpenPrAction` and include `currentWindow?.prs` in the `useMemo` dependency array.

### 8. Specs & Memory Updates

- **Specs**:
  - `docs/specs/api.md`: Document `prs` (`PRRef[]`) on `WindowInfo` alongside the primary scalar `pr*` fields.
  - `docs/specs/status-pyramid.md`: Document the primary PR selection rule (active pane's branch PR → worst open PR → newest) and the inline `+N` other-open-PR count badge (red when any other open PR is failing).
- **Memory**:
  - `docs/memory/run-kit/tmux-sessions.md`
  - `docs/memory/run-kit/ui/status-signals.md`
  - `docs/memory/run-kit/ui/sidebar.md`
  - `docs/memory/run-kit/ui/keyboard-and-palette.md`
  - `docs/memory/run-kit/pr-nudge.md`

## Affected Memory

- `run-kit/tmux-sessions`: (modify) Document multi-PR derivation in `enrichWindowPR` (`.status.yaml` `prs:` list + all pane `(gitRoot, branch)` pairs, cross-repo `repo` field, primary PR selection, and `WindowInfo.Prs` ordering)
- `run-kit/ui/status-signals`: (modify) Document `otherOpenPrSummary`, `repo#N` cross-repo identifier formatting, multi-PR list rendering + `+N done ▸` collapse in the row flyout card and PANE panel, and the inline `+N` badge on the status bar `pr` segment
- `run-kit/ui/sidebar`: (modify) Document the inline `+N` other-open-PR badge beside the primary PR glyph on desktop window rows and the coarse-pointer status rail
- `run-kit/ui/keyboard-and-palette`: (modify) Document per-PR `Open: PR <ident>` command palette actions and terminal-state suffixes (`(merged)`, `(closed)`)
- `run-kit/pr-nudge`: (modify) Document the `prNudgeOwners` tie-breaker preferring the newer window ID when both candidate windows carry `FabChange`

## Impact

- **Backend packages**: `internal/fabstatus`, `internal/tmux`, `internal/sessions`, `api` (`sse.go`, `pr_nudge.go`)
- **Frontend components & libs**: `src/types.ts`, `src/components/pr-status-model.ts`, `src/components/sidebar/registers.ts`, `src/components/sidebar/window-row.tsx`, `src/components/sidebar/row-flyout-card.tsx`, `src/components/sidebar/status-panel.tsx`, `src/components/status-bar.tsx`, `src/lib/palette/open.ts`, `src/app.tsx`
- **Specs & memory**: `docs/specs/api.md`, `docs/specs/status-pyramid.md`, and 5 memory files under `docs/memory/run-kit/`
- **PR Evidence**: Web UI change — requires Before/After web demos (`just demo <name> --before`) covering desktop and mobile viewports plus Playwright e2e verification per Constitution § PR Evidence.

## Open Questions

None — all design decisions, scope boundaries, and UI treatments are locked in `fab/plans/sahil/26-12-08-multi-pr-tabs.md` and `docs/wiki/multi-pr-tab-studies.html`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Derive a tab's PRs purely live from all URLs in `.status.yaml` `prs:` plus every pane's `(gitRoot, branch)` in the tab, deduplicated by canonical URL | Locked in plan `26-12-08-multi-pr-tabs.md` Decisions table and Constitution Principle II/X | S:98 R:90 A:95 D:95 |
| 2 | Certain | Keep scalar `Pr*` fields on `WindowInfo` holding the primary PR and add `Prs []PRRef` (`json:"prs,omitempty"`) beside them | Locked in plan Decisions table so existing glyph, sorting, nudges, operator, and Easter egg consumers continue working unchanged | S:98 R:92 A:95 D:95 |
| 3 | Certain | Select primary PR by order: (1) active pane's branch PR, (2) worst open PR (failing checks/changes_requested → pending → open), (3) newest PR; re-evaluate in `attachPRStatus` after joining collector status | Locked in plan P1 Backend Scope items 3 & 4 | S:96 R:90 A:94 D:95 |
| 4 | Certain | Populate `PRRef.Repo` only when the PR's repository name differs case-insensitively from the window's primary repo name; format as `repo#N` when set and `#N` when empty | Locked in plan Decisions table and P1 Backend Scope item 3 / Frontend Scope item 3 | S:96 R:92 A:94 D:95 |
| 5 | Certain | Render inline `+N` count of the tab's other open PRs (red `text-signal-red` when any is failing, `text-text-secondary` otherwise) on the sidebar row (desktop cluster and coarse status rail) and status bar `pr` segment | Locked in plan Decisions table and P1 Frontend Scope items 2, 4, 6 | S:96 R:92 A:95 D:95 |
| 6 | Certain | In the row flyout card and PANE status panel, render the primary PR on the `pr` line, indent subsequent PRs by `4ch`, and collapse done (`merged`/`closed`) non-primary PRs behind `+N done ▸` / `show less ▴` when there are more than 2 done PRs | Locked in plan P1 Frontend Scope item 5 and UI study `docs/wiki/multi-pr-tab-studies.html` | S:95 R:90 A:92 D:94 |
| 7 | Certain | In `prNudgeOwners`, prefer the newer window ID (`!prNudgeOlder`) when two windows share a PR URL and both have `FabChange != ""`, while keeping `prNudgeOlder` when neither has `FabChange` | Locked in plan P1 Backend Scope item 5 | S:97 R:92 A:95 D:96 |
| 8 | Certain | Emit one `Open: PR <ident>` command palette action per PR in `win.prs` (with ` (<state>)` suffix for merged/closed PRs), keeping `id: "open-pr"` on the primary entry for backward compatibility | Locked in plan P1 Frontend Scope item 7 and Constitution Principle V | S:95 R:92 A:94 D:92 |

8 assumptions (8 certain, 0 confident, 0 tentative, 0 unresolved).
