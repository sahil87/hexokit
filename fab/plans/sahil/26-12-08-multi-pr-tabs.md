# Multi-PR tabs — every PR a tab produced, without burning `gh` calls

> Plan doc, written 2026-12-08 from a `/fab-discuss` session (branch `smart-sparrow`). It records
> the shape agreed in that discussion, the live measurements behind the budget, and a step order.
> Each step below is meant to become one fab change. Everything under a step's **Proposed design**
> is a proposal: confirm or change it at that step's intake. UI study:
> [`docs/wiki/multi-pr-tab-studies.html`](../../../docs/wiki/multi-pr-tab-studies.html) (a live mock
> of the row, flyout card, status bar, palette and phone across four scenarios).

**Problem.** A tab shows one PR. Real tabs produce several: panes on different branches, a stacked
or cross-repo change, a follow-on change the agent starts in a new tab. Today the tab shows the last
`prs:` entry of its fab change, or else the active pane's branch PR, and drops the rest. In a stacked
change that means the tab can show the fab-kit companion PR instead of the branch you are on.

**Where the limit is.** HexoKit, at every layer: `fabstatus.parseFabStatus` keeps only the last
`prs:` URL, `enrichWindowPR` takes the fab URL *or* the active pane's branch, `WindowInfo` has scalar
`Pr*` fields, and every frontend surface renders one PR. fab-kit already stores `prs:` as a list
(`fab status add-pr` appends without duplicates). Only `fab pane map` reports the last entry, and
HexoKit does not use it. **No fab-kit change is required for this plan.**

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| Generic, not fab-only | A tab's PRs come from what HexoKit can work out (pane branches, worktree history, fab `prs:`, child tabs) plus a stored ledger. fab is one input | PRs made outside the fab pipeline must show too |
| Live lookup + remembered ledger | `@rk_win_prs` remembers every PR found for the tab, so PRs survive branch switches, worktree deletion and closed child tabs | Once a pane leaves a branch, nothing durable links the tab to that PR any more |
| One primary PR | The scalar `Pr*` fields stay and hold the primary PR; the list is added beside them | The row glyph, sorting, nudges, operator and merge Easter egg keep working unchanged |
| Primary order | User pin → active pane's PR → worst open PR → newest | Fixes today's "last `prs:` entry" bug and keeps the user in control |
| Row | Glyph of the primary PR + `+N` = the tab's own other **open** PRs, red when any is failing | Merged/closed need no action; a red PR cannot hide behind a green glyph |
| Child tabs | Shown in the flyout card and the status-bar menu, never on the parent's row | A child's failing checks belong on the child's row |
| Cross-repo PRs | `repo#N` when the repo differs from the tab's; `#N` otherwise | Short; the common case is unchanged |
| PR budget first | The refresh-budget fixes (P0) land before any step that adds PRs | Measured below: the current per-PR polling already costs about 1,400 calls/hour |

---

## Measured state (2026-12-08)

Read from `GET /api/servers` and `GET /api/sessions?server=…` on each host. `mini` and `agent1` were
**not reachable** from ws-03, by name or by tailnet IP, so they are not counted.

| Host | Tabs | Tabs with a PR | Open | Merged | Closed | PR outside the 100-PR "your PRs" index |
|---|---|---|---|---|---|---|
| ws-01 | 35 | 12 | 7 (4 draft) | 5 | 0 | 9 (6 open `wvrdz/loom`, 3 merged) |
| ws-02 | 28 | 11 | 2 | 9 | 0 | 1 merged |
| ws-03 | 20 | 5 | 0 | 5 | 0 | 2 merged |
| **Total** | **83** | **28** | **9** | **19** | **0** | **12** |

Findings:

- **The done PRs that pile up are merged, not closed.** 19 of 28 PR tabs show a merged PR.
- **The index covers only about three days.** The collector's single GraphQL call fetches your 100
  most recently updated PRs; on 2026-12-08 the oldest was updated 2026-12-05 13:42. A merged PR
  drops out of the index within days while its tab stays open.
- **Outside the index, every PR is re-checked every 30 s, forever.** The branch path
  (`refreshWhere`, `prstatus_branch.go`) remembers only "no PR" answers (10 min). A branch with a
  known PR, even a merged one, runs `gh pr list` on every 30 s pass once it misses the index. The URL
  path (`refreshURL`) stops at merged but re-runs `gh pr view` every pass for open and closed PRs
  outside the index.
- **Today's cost:** 12 PRs outside the index → about 12 `gh` calls per 30 s ≈ **1,440 calls/hour**
  across three hosts. If they share one GitHub account, that is about 29% of the 5,000/hour GraphQL
  budget, spent re-checking PRs that mostly cannot change.
- **Caveat.** The index check used ws-03's `gh` account. If ws-01 is signed in as a different
  account, its `wvrdz/loom` PRs may be in ws-01's own index and cost nothing; ws-01's number is an
  upper bound.

---

## Budget after this plan

Per host, independent of how many tabs or PRs it has:

| Loop | Cadence | Calls/hour |
|---|---|---|
| "Your PRs" collector (unchanged) | 90 s | 40 |
| One batched GraphQL lookup for every open PR and unresolved branch outside the index | 30 s | ≤ 120 |
| Closed PRs, batched | 10 min | ≤ 6 |
| Merged PRs | never again (until the branch gets new commits) | 0 |
| New branches with no PR yet | once per branch per 10 min (unchanged) | small |

About 160 calls/hour per host at most, versus today's cost that grows with every tab. Measured
hosts: about 480/hour for three hosts, down from about 1,440, and it no longer grows with the number
of PRs. The sessions rebuild path stays free of subprocesses throughout.

---

## P0 — PR refresh budget (prerequisite; useful on its own)

**Proposed design.**

- **Merged is final on the branch path too.** Once a branch resolves to a MERGED PR, skip its `gh`
  fallback. Re-resolve only when the local branch head differs from the PR's `headRefOid` (new
  commits on a reused branch). The head is already read for ownership (`headMemo`).
- **Closed is nearly final.** Re-check CLOSED PRs (branch and URL path) at most every 10 min.
  Reopening is rare.
- **Batch the rest.** Replace per-item `gh pr list --head` / `gh pr view` with one `gh api graphql`
  call per pass: aliased `resource(url:)` lookups for URLs, and `repository(owner,name)
  { pullRequests(headRefName:) }` for branches. Chunk at about 50 aliases. Keep the
  `exec.CommandContext` + timeout + argv rules (Constitution I); URLs and branch names travel as
  GraphQL variables, never spliced into the query text.
- **Count calls.** A per-pass debug log line with the number of `gh` calls and items resolved, and a
  fake-exec unit test that asserts call counts for a mixed set (in index, merged, closed, open,
  unresolved).

**Settle at intake.** Chunk size; whether open PRs by other authors should run at 60 s instead of
30 s.

**Evidence.** Backend only, not visible in the UI. `No evidence: refresh-budget change has no UI
or CLI output change`, plus the call-count test results. Re-measure with the census in § Measured
state after deploying.

---

## P1 — a list of PRs per tab (pane branches + every `prs:` entry)

**Proposed design.**

- `fabstatus.parseFabStatus` returns every `prs:` URL, not just the last.
- Register every pane's `(git root, branch)`, not only the active pane's (`windowBranchRepo`).
- `WindowInfo.Prs []PRRef`: url, number, repo, state, draft, checks, review, fetchedAt, `source`
  (`pane:<id>` | `fab` | later `history` | `added` | `child:<@N>`). Deduplicated by canonical URL.
- The primary rule picks one; the scalar `Pr*` fields carry it, so the glyph, sorting, nudges,
  operator and Easter egg are untouched.
- The SSE status join (`attachPRStatus`) fills checks/review for every entry, not just the primary.
- UI, per `docs/wiki/multi-pr-tab-studies.html`:
  - **Row:** primary glyph + `+N` (own open others; red if any failing). Phone rail the same.
  - **Flyout card:** the `pr` line lists the primary, then other open PRs (failing first), then
    merged/closed collapsed to `+N done` beyond two; `repo#N` for other repos; each line opens the PR.
  - **Status bar:** the `pr` segment is unchanged, plus a `+N ▾` chip opening a menu of the others.
    The chip outlives the health text when the bar narrows.
  - **Palette:** one `Open: PR …` entry per PR (Constitution V).
- Specs: `api.md` (the `prs` field), `status-pyramid.md` (primary rule; the glyph still shows one PR).

**Settle at intake.** Whether the source tag shows always or only on hover (the mock truncates at
about 360 px with it on); the `+N done` threshold.

**Shared worktrees (seen live, 2026-12-08).** Three tabs (`riff-smart-sparrow`, its `-fork`, and
`fab-0tlp-apply`) shared one worktree. The fork's change renamed the branch and opened #1329, so
the branch lookup gave #1329 to all three tabs, and the CI-failure nudge reached the tab that had
not made it. Settle how a `pane:` source is attributed when several tabs sit in one worktree.
Proposal: credit a branch PR to the tab whose agent made the commits or ran the rename (from the
fab change's pane or `history`), show it in the others as `shared worktree` without counting it,
and send nudges only to the crediting tab.

**Evidence.** UI-visible: `just demo` web, desktop and mobile, before and after, with a rig tab whose
panes are on two branches and a fab change with three `prs:` entries.

---

## P2 — the tab ledger and manual add/hide

**Proposed design.**

- `@rk_win_prs` (JSON: `[{url, src, at}]`, plus `hidden` and `primary` keys), registered in the tmux
  option registry. Read along with the other window options; no extra tmux call.
- The background refresher appends newly found PRs. Writes only when the set changes. It reads
  before writing and keeps others' edits (Constitution II, "external writes win"). Cap about 30
  entries, oldest merged first.
- `rk tab pr add|rm|ls|primary [@N] <url>`, `POST /api/windows/{id}/prs/…` (Constitution IX), and
  palette `PR: Add to this tab…`, `PR: Hide from this tab…`, `PR: Make primary`.
  `Hide` lands in `hidden` so a live lookup does not re-add it.
- Ledger URLs are tracked by URL, so they reach P0's batched lookup and merged ones cost nothing.

**Settle at intake.** Whether `tab_pr` joins the MCP allowlist; the cap; whether merged entries
expire before the tab closes.

**Record in the spec.** Deleting `@rk_win_prs` loses the history of PRs whose branches are gone, as
deleting `@rk_win_note` loses the note. Live PRs come back on the next pass.

**Evidence.** CLI transcript (`rk tab pr …`) and `just demo` for the palette entries and the
flyout's hide action.

---

## P3 — branches a worktree has been on

**Proposed design.**

- On the refresher's 30 s tick, stat each live worktree's `logs/HEAD`
  (`.git/worktrees/<n>/logs/HEAD` or `.git/logs/HEAD`). When its size changes, read only the appended
  lines. No `git` subprocess.
- Collect `checkout: moving from A to B` targets newer than the tab's `#{window_created}`, at most
  about 10 branches per worktree, excluding the default branch.
- A historical branch that resolves to a PR goes into the ledger and stops being tracked as a
  branch. One with no PR is dropped about an hour after the worktree left it.

**Catches** stacks built in one worktree, follow-on branches after a merge, and branches checked out
too briefly for a pass to see.

**Evidence.** Unit tests over fixture `logs/HEAD` files; `just demo` with a rig worktree that
checks out three branches with PRs.

---

## P4 — child tabs

**Proposed design.**

- `@rk_win_parent=<window id>`, written when `rk tab new`, `rk riff`, gig launches or a riff fork run
  from inside a pane (`$TMUX_PANE` → its window). Registry row; written once, at creation.
- A tab's view adds its children's PRs, joined in memory over the windows already fetched (like
  `DeriveAwayIn`). They are copied into the parent's ledger with `src: child:<@N>`, so they survive
  the child closing.
- Flyout card: a **from child tabs** group headed by `↳ <child name>` (a link to that tab). Status
  bar menu: the same group. The parent row is unaffected.

**Settle at intake.** Whether grandchildren roll up; whether the child's flyout card shows a
`parent` line.

**Evidence.** `just demo`: an agent in tab A runs `rk tab new`; the child's PR appears in A's flyout
card.

---

## P5 — later, only if needed

- A hook on `gh pr create` output that calls `rk tab pr add`, for cross-repo PRs a subshell made
  outside fab (allowed by Constitution X: once the command returns, nothing durable links that PR to
  the tab).
- PR nudges kept per PR URL instead of per window.
- fab-kit: `fab pane map` returns all `prs:` entries; per-PR roles in `prs:` if fab itself should
  create stacks.

---

## Order

```
P0 budget ──► P1 list ──► P2 ledger ──► P3 history
                              └──────► P4 child tabs
```

P0 first: it pays off immediately at today's volume and caps the cost before P1–P4 add PRs. P3 and
P4 both need the ledger and are independent of each other.

## Out of scope

- Changing how fab creates PRs (stacked PRs as a pipeline concept).
- Grouping child tabs under their parent in the sidebar.
- A second settings surface or a new route (Constitution IV): everything lives in existing surfaces.

## Checked on main (869c05ca7, 2026-12-08)

- `fabstatus.go:143` keeps the last non-empty `prs:` scalar only.
- `sessions.go:737` `windowBranchRepo`: the active pane, else the first pane with a branch.
- `sessions.go:800` `enrichWindowPR`: fab URL first, else branch; never both.
- `prstatus_branch.go:80` refresh every 30 s; `:132` negative TTL 10 min; `refreshWhere` has no
  merged or closed skip for branch entries; `refreshURL` (`:1380`) skips merged only.
- `prstatus.go:46` `prFetchLimit = 100`; `sse.go:109` collector every 90 s.
- fab-kit `status.go:483` `AddPR` appends without duplicates; `pane_map.go:618` reports the last entry.

## Not yet verified

- Which GitHub account each host's `gh` uses (affects ws-01's number).
- `mini` and `agent1` state: not reachable from ws-03.
- GraphQL point cost of a 50-alias `resource(url:)` query (expected about 1 point; check
  `rateLimit { cost }` during P0).
