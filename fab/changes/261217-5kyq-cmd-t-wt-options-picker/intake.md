# Intake: Add Worktree (`wt`) Options Pill & 4-Mode Popover to Cmd+T / Cmd+D Launcher

**Change**: 261217-5kyq-cmd-t-wt-options-picker
**Created**: 2026-12-17

## Origin

Initiated via `/fab-discuss` design exploration and promoted with `/fab-proceed` after producing and locking the interactive design study at `docs/wiki/cmd-t-wt-options-studies.html`.

> In the Cmd+T popup that comes up (first open its older design study) - its essentially a nice frontend to wt and gig commands. Evaluate what more of wt we expose in the UI. Eg: Today there's no way to tell it to "Start a worktree using a specific branch as base".
>
> Locked decisions from the design study:
> - **W1**: Column-2 header pill + searchable `W` popover (0 px extra height at rest, visually scoped to Column 2)
> - **1b**: Smart Auto default — fresh worktrees (`4` `term-wt`, `5` `agent-wt`) default to `origin/<default>` with `--fetch` + `WorktreeNoUpstream` (falling back to `HEAD` when no remote default branch exists), while `fork-wt` (`6`) stays pinned to source `HEAD` SHA unless explicitly overridden in `W`
> - **2a**: Seamless reuse for already-checked-out branches in Checkout — branches that already have a worktree on disk are badged `in <wt-name>` and launch directly inside that existing worktree (`where: "checkout"` + `cwd`) instead of failing git's one-worktree-per-branch rule
> - **3a**: Full 4-tab v1 popover — `New off base` · `Checkout` · `PR #` · `Temp`

## Why

1. **Asymmetry between `gig` and `wt` in `TabLauncherOverlay`**: `Cmd+T` / `Cmd+D` already gives `gig` a first-class preset strip (`Auto` + MRU chips + searchable `All N ▾ [P]` popover + resolved subline), while `wt` has zero UI controls. Column 2 (`New worktree`) hardcodes bare `wt create` on `POST /api/riff` (`4`/`5`) and hardcoded `--base <source HEAD SHA>` on `POST /api/windows/{id}/fork` (`6`).
2. **Hidden stacking footgun today**: Because `POST /api/riff` passes no `--base` for `term-wt` (`4`) and `agent-wt` (`5`), pressing `Cmd+T → 5` while inside a feature worktree (e.g., `arctic-treefrog`) silently branches off that feature branch instead of fresh `origin/main` — and never fetches first.
3. **Engine already does most of the work**: `app/backend/internal/riff/riff.go` (`Options` + `buildWtCreateArgs`) already supports `WorktreeName`, `WorktreeBase`, `WorktreeFetch`, `WorktreeNoUpstream`, `WorktreeBranch`, and `CheckoutBranch` — they just are not exposed on `POST /api/riff`, `POST /api/windows/{id}/fork`, or `TabLauncherOverlay`.
4. **Why W1 over W2/W3**: Unlike the `gig` preset strip (which drives 4 of 6 cards across both columns), `wt` options affect only Column 2 (3 of 6 cards). W1 places the trigger pill (`⎇ origin/main ↻ [W]`) inline in Column 2's header, adding 0 px vertical height at rest, keeping row alignment intact across Columns 1 and 2, and visually scoping the control to Column 2 alone.

## What Changes

### 1. Backend Engine (`app/backend/internal/riff/riff.go`)

Extend `Options`, `EffectiveSpec`, and `buildWtCreateArgs` to support the remaining `wt create` flags alongside the already-present `WorktreeName`, `WorktreeBase`, `WorktreeFetch`, `WorktreeNoUpstream`, `WorktreeBranch`, and `CheckoutBranch`:

- `WorktreePR string` → `--pr <n>` (mutually exclusive with `WorktreeBase`, `WorktreeFetch`, `WorktreeBranch`, `CheckoutBranch`, `WorktreeTemp`)
- `WorktreeTemp string` → `--temp <ref>` (mutually exclusive with `WorktreeBase`, `WorktreeBranch`, `CheckoutBranch`, `WorktreePR`; compatible with `WorktreeFetch` and `WorktreeInit`)
- `WorktreeNoInit bool` → `--no-init` (for base / checkout / pr modes; not with `WorktreeTemp` or `WorktreeInit`)
- `WorktreeInit bool` → `--init` (for `WorktreeTemp` only, since `--temp` skips init by default)

Update `Spawn` / `SpawnObserved` to propagate all new fields cleanly in worktree mode and blank them in checkout mode. Keep `buildWtCreateArgs` pure and unit-tested across all flag combinations and mutual-exclusion rules.

### 2. Backend Validation (`app/backend/internal/validate/validate.go`)

Add strict pre-subprocess validators (Constitution §I — nothing user-supplied reaches `exec.CommandContext` unchecked):

- `ValidateGitRef(ref, label string) string` — rejects empty/oversized (>256), leading `-` (flag injection), whitespace, control characters, NUL, `..`, `@{`, `~`/`^` abuse? (Allow standard refs like `HEAD`, `HEAD~5`, `origin/main`, `v3.26.0`, `feat/foo-bar`, full/short SHAs while rejecting leading `-`, whitespace, control chars, `..`, `@{`, `\\`, `:`, `?`, `*`, `[`, trailing `.` or `/`, and `.lock` suffix.)
- `ValidatePRNumber(raw string) string` — accepts positive decimal digits only (`^[1-9][0-9]{0,7}$`, optional leading `#` stripped at parse boundary or rejected unless normalized cleanly; prefer pure digits `1..99999999` on wire).

### 3. Backend Git Target Read Endpoint (`GET /api/git/wt-targets`)

Add a fast, local-only read endpoint `GET /api/git/wt-targets` (`app/backend/api/wt_targets.go` + `app/backend/internal/gitinfo/refs.go` + route registration in `app/backend/api/router.go`):

- **Query parameters**: `?server=<srv>&session=<ses>` (and optional `&windowId=@N` so focused split tiles resolve the exact focused window's repo root, falling back to session's active window via `deriveRepoRoot`).
- **Behavior when outside a git repo**: returns `200 {"inGitRepo":false}` (normal state, not an error — mirrors `GET /api/worktrees`).
- **Behavior inside a git repo** (local-only, bounded timeouts ≤ 5 s, zero network `gh` calls):
  - `inGitRepo: true`
  - `repoRoot: string`
  - `head: { branch: string, sha: string, detached: boolean, ahead: number, behind: number }` (derived from `git status --porcelain=v2 --branch` / `git rev-parse --short HEAD` in the focused window's checkout)
  - `defaultBase: string` — resolved remote default branch via `git symbolic-ref --quiet --short refs/remotes/origin/HEAD` (e.g. `"origin/main"` or `"origin/master"`), falling back to `""` when no remote default branch exists (in which case UI auto-falls back to `HEAD`)
  - `branches: Array<{ name: string, kind: "local" | "remote", sha: string, subject?: string, worktree?: { name: string, path: string } }>` — enumerated via `git for-each-ref` (`refs/heads`, `refs/remotes`, excluding `*/HEAD` symrefs), sorted by committerdate desc (with `defaultBase` and current HEAD easily identifiable), joined against `gitinfo.ListWorktrees` so any branch already checked out in a worktree carries `worktree: { name, path }` (filtered through `resolveWorkingDir` so un-openable paths are omitted).
  - `tags: Array<{ name: string, sha: string, subject?: string }>` — recent tags (e.g., top 30 by creatordate desc via `git for-each-ref --sort=-creatordate --count=30 refs/tags`) for `--base` and `--temp`.
  - `prs: Array<{ number: number, title?: string, branch: string, state: string, ci?: string, isFork?: boolean }>` — populated strictly from in-memory `prstatus` cache (matching the repo's `origin` owner/repo NWO, `OPEN` PRs only, zero network latency; empty array when `prstatus` is nil or has no matching PRs).

### 4. Backend Spawn & Fork Extensions (`POST /api/riff` & `POST /api/windows/{id}/fork`)

#### `POST /api/riff` (`app/backend/api/riff.go`)
Add optional, additive JSON body fields:
- `worktreeBase?: string`
- `worktreeFetch?: boolean`
- `worktreeBranch?: string`
- `checkoutBranch?: string`
- `worktreePr?: string`
- `worktreeTemp?: string`
- `worktreeNoInit?: boolean`
- `worktreeInit?: boolean`
- `cwd?: string` (for `where: "checkout"` when seamlessly opening inside an existing worktree path — validated via `resolveWorkingDir` AND verified to match a live worktree path of the session's repo from `gitinfo.ListWorktrees`, so arbitrary directory escapes are rejected with `400`!)

Validation & semantics (all checked before any subprocess — Constitution §I):
- Mutually exclusive mode check: at most one of (`worktreeBase` / `worktreeBranch`), `checkoutBranch`, `worktreePr`, `worktreeTemp`.
- Worktree-only fields rejected with `400` when `where == "checkout"`.
- `cwd` only accepted when `where == "checkout"` and must match one of the repo's own worktrees.
- `worktreeInit` only accepted with `worktreeTemp`; `worktreeNoInit` rejected with `worktreeTemp` or `worktreeInit`.
- `worktreeFetch` rejected with `checkoutBranch` or `worktreePr`.
- When `worktreeBase` is a remote-tracking ref (e.g. starts with `<remote>/` such as `origin/` or matches a remote ref), set `opts.WorktreeNoUpstream = true` so the new branch does not track `origin/main` as its upstream.
- Note on `kind: "shell"`: all worktree fields ARE valid with `kind: "shell"` (Column 2 row 0 `term-wt` uses `kind: "shell"` + `where: "worktree"`!). Only `task`, `riff_preset`, `role`, `agent_preset` remain disallowed for `kind: "shell"`.

#### `POST /api/windows/{windowId}/fork` (`app/backend/api/fork.go`)
Accept optional query parameters (matching `fork.go`'s existing query-param contract, no body required) when `where=worktree` (and `cwd` when `where=checkout` for existing-worktree reuse):
- `worktreeBase`, `worktreeFetch`, `worktreeBranch`, `checkoutBranch`, `worktreePr`, `worktreeTemp`, `worktreeNoInit`, `worktreeInit`, `cwd`
- **Default behavior preserved (1b)**: when `where=worktree` and NO explicit worktree-target param is provided, `fork.go` continues resolving `forkHeadCommit(gitRoot)` and setting `WorktreeBase = sha` (exact existing behavior).
- When the user explicitly passes one of the worktree-target params (`worktreeBase`, `checkoutBranch`, `worktreePr`, `worktreeTemp`, etc.), validate with the exact same shared validation helper as `POST /api/riff` and forward into `riff.Options` (omitting `forkHeadCommit` override; setting `WorktreeNoUpstream = true` for remote `worktreeBase`).
- When `where=checkout` and `cwd` is provided, validate via `resolveWorkingDir` + confirm `cwd` matches a worktree of the source window's repo, then root the fork at `cwd` (reusing that existing worktree seamlessly — Decision 2a).

### 5. Frontend API Client & Pure Model (`app/frontend/src/api/client.ts`, `app/frontend/src/lib/tab-launcher.ts`)

- Add `getWtTargets(server, session, windowId?)` calling `GET /api/git/wt-targets` and typed response `WtTargetsResponse`, `WtBranchEntry`, `WtTagEntry`, `WtPrEntry`.
- Extend `SpawnRiffOptions` and `spawnRiff` to forward optional worktree fields (`worktreeBase`, `worktreeFetch`, `worktreeBranch`, `checkoutBranch`, `worktreePr`, `worktreeTemp`, `worktreeNoInit`, `worktreeInit`, `cwd`).
- Extend `forkWindow` (and `useForkWindow`) with an optional `wtOpts?: TabLauncherWtSelection` parameter so `fork-wt` and `fork` into existing worktree forward the selected params cleanly.
- Extend `app/frontend/src/lib/tab-launcher.ts` with pure, unit-tested helpers for the worktree selection model:
  - `TabLauncherWtState` (`explicit: boolean`, `mode: "base" | "checkout" | "pr" | "temp"`, `baseRef`, `fetch`, `newBranch`, `noInit`, `checkoutBranch`, `checkoutExisting?: { name, path } | null`, `prNumber`, `tempRef`, `tempInit`)
  - `initialWtState(targets?: WtTargetsResponse | null)`: Auto default (`explicit: false`, `mode: "base"`, `baseRef: targets?.defaultBase || "HEAD"`, `fetch: Boolean(targets?.defaultBase)`)
  - `wtPillLabel(state, targets)` & `wtSubtitlePrefix(state, targets, row)`:
    - Under Auto (`!state.explicit`): Column-2 header pill shows `origin/main ↻` (or `off HEAD` when no `defaultBase`); cards `4`/`5` subtitle shows `origin/main ↻ · shell` / `origin/main ↻ · <cli>`; card `6` (`fork-wt`) subtitle shows `Off HEAD (<branch>) · fork` (Decision 1b).
    - Under explicit override (`state.explicit`): pill highlights with mode accent (`base`/`checkout` blue, existing WT cyan, `pr` purple, `temp` amber) and cards `4`/`5`/`6` all reflect the explicit target (`checkout <br>`, `in <wt>`, `PR #<n>`, `temp <ref>`, `off <base>`).
  - `buildWtLaunchPayload(state, targets, isFork)`: pure mapper producing exact `SpawnRiffOptions` / `ForkWtOptions` (including `where: "checkout"` + `cwd` when `mode === "checkout" && checkoutExisting` per Decision 2a, and omitting override params for `isFork && !state.explicit` per Decision 1b).
  - `sanitizeNewBranchName(raw)` and `#123` PR-query detector (`/^#\d/`).

### 6. Frontend UI (`app/frontend/src/components/tab-launcher-overlay.tsx`, `app/frontend/src/app.tsx`)

Implement **W1** inside `TabLauncherOverlay` matching `docs/wiki/cmd-t-wt-options-studies.html`:

- **Fetch on bloom**: when `TabLauncherOverlay` blooms in a git repo, fetch `getWtTargets(server, sessionName, launcherWindowId)` asynchronously (non-blocking — launcher opens immediately with graceful fallback to `HEAD`, then updates smoothly to `origin/<default> ↻` when targets arrive; guarded by request generation counter, silent fallback on error).
- **Column-2 header pill (W1, 0 px extra height)**:
  - Column 2 header renders `New worktree` (or `Existing WT · <name>` when an already-checked-out branch is selected) on the left and a clickable button pill on the right: `⎇ <short-label> [W]`, `data-testid="launcher-wt-pill"`.
  - Only rendered when `inGitRepo`.
- **Searchable 4-tab Worktree Popover (`data-testid="launcher-wt-popover"`)**:
  - Opened via clicking the pill or pressing `W` (closes preset popover if open; `P` closes wt popover if open).
  - **4 tabs**: `New off base` · `Checkout` · `PR #` · `Temp`.
  - **Search input**: auto-focused on popover open, filters current tab live; typing `#<digits>` auto-switches to the `PR #` tab and offers `Use PR #<n>` even if not in cache; pressing `Enter` on an arbitrary typed ref in `New off base` or `Temp` applies that custom ref.
  - **`New off base` tab**: Quick starts (`HEAD (<branch>)` with ahead/behind badge, `defaultBase` badged `default`) + Remote branches + Local branches + Tags & refs. Footer extras: optional new branch name input (`blank = random adjective-noun`), `--fetch remote first` checkbox (auto-toggled on when picking a remote ref), `--no-init` checkbox.
  - **`Checkout` tab**: Local + remote branches; branches already checked out in a worktree show `in <wt-name>` cyan badge with subtitle `Already checked out at <path> — opens in existing WT` (Decision 2a).
  - **`PR #` tab**: Cached open PRs for this repo (with CI badge; fork PRs disabled with `fork (use checkout)` badge) + free-form `#<n>` entry + `--no-init` checkbox.
  - **`Temp` tab**: Tags, `HEAD~1`, `HEAD~5`, and branches (badged `detached`) + `--init` checkbox (off by default per `wt --temp`).
  - **Footer**: shows resolved mode summary + `Reset Auto` button (when `explicit === true`) + `Apply ↵` button.
- **Keyboard ergonomics**:
  - Bare `1`–`6`, `↑↓←→`, `Tab`, `Enter`, `P`, `W`, `F` (quick-toggle `--fetch` when in `base` mode and no popover/input focused), and two-step `Esc` (closes open popover and restores focus to `dialogRef` before dismissing the launcher).
  - Capture-phase / input focus gating ensures typing inside search or branch-name inputs never triggers `1`–`6`, `P`, `W`, `F`, or `Tab`.
- **Reset on dismiss**: worktree popover closes and `wtState` resets cleanly on dismiss (mirroring `resetPresetPicker`).

### 7. Design Study Index & PR Evidence

- Register `docs/wiki/cmd-t-wt-options-studies.html` in `docs/specs/index.md` under `## Wiki`.
- Add unit tests (Go: `validate_test.go`, `riff_test.go`, `wtcreate_test.go`, `wt_targets_test.go`, `riff_test.go` in `api/`, `fork_test.go`; Frontend: `tab-launcher.test.ts`, `tab-launcher-overlay.test.tsx`, `client.test.ts`).
- Add Playwright e2e coverage in `app/frontend/tests/e2e/` (with Proves/Steps JSDoc comments per Constitution § Test Intent Comments) and a demo spec `app/frontend/tests/demo/cmd-t-wt-options.demo.ts` for `just demo cmd-t-wt-options` (desktop + mobile where applicable — note `TabLauncherOverlay` is desktop-only `!isMobile`, so verify desktop recording + document mobile scope per Constitution § PR Evidence).

## Affected Memory

- `hexokit/xk-riff`: (modify) Document new `wt create` options (`WorktreePR`, `WorktreeTemp`, `WorktreeNoInit`, `WorktreeInit`) on `riff.Options` / `EffectiveSpec` / `buildWtCreateArgs`.
- `hexokit/api-and-sockets`: (modify) Document `GET /api/git/wt-targets`, extended `POST /api/riff` worktree/cwd fields, and extended `POST /api/windows/{windowId}/fork` worktree/cwd params.
- `hexokit/ui/lenses-and-layout`: (modify) Document `TabLauncherOverlay` W1 Column-2 worktree pill, 4-tab `W` popover, smart Auto default (`1b`), and existing-worktree checkout reuse (`2a`).
- `hexokit/ui/keyboard-and-palette`: (modify) Document `W` (worktree popover) and `F` (toggle `--fetch`) shortcuts inside `TabLauncherOverlay`.

## Impact

- **Backend**:
  - `app/backend/internal/riff/riff.go`, `app/backend/internal/riff/riff_test.go`, `app/backend/internal/riff/wtcreate_test.go`
  - `app/backend/internal/validate/validate.go`, `app/backend/internal/validate/validate_test.go`
  - `app/backend/internal/gitinfo/refs.go`, `app/backend/internal/gitinfo/refs_test.go` (new)
  - `app/backend/internal/prstatus/` (small read helper if needed to expose open PRs by repo NWO from existing cache)
  - `app/backend/api/wt_targets.go`, `app/backend/api/wt_targets_test.go` (new)
  - `app/backend/api/riff.go`, `app/backend/api/riff_test.go`
  - `app/backend/api/fork.go`, `app/backend/api/fork_test.go`
  - `app/backend/api/router.go`
- **Frontend**:
  - `app/frontend/src/api/client.ts`, `app/frontend/src/api/client.test.ts`
  - `app/frontend/src/lib/tab-launcher.ts`, `app/frontend/src/lib/tab-launcher.test.ts`
  - `app/frontend/src/components/tab-launcher-overlay.tsx`, `app/frontend/src/components/tab-launcher-overlay.test.tsx`
  - `app/frontend/src/hooks/use-fork-window.ts`, `app/frontend/src/hooks/use-fork-window.test.tsx`
  - `app/frontend/src/app.tsx`, `app/frontend/src/app.test.tsx`
  - `app/frontend/tests/e2e/` & `app/frontend/tests/demo/cmd-t-wt-options.demo.ts`
- **Docs**:
  - `docs/wiki/cmd-t-wt-options-studies.html`
  - `docs/specs/index.md`

## Open Questions

None — all key product, UX, and architectural questions were resolved and locked in the design study (`W1`, `1b`, `2a`, `3a`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Placement is W1 (Column-2 header pill + `W` popover, 0 px extra height) | Discussed — user explicitly chose `W1` over W2/W3 after reviewing `docs/wiki/cmd-t-wt-options-studies.html`. | S:95 R:85 A:95 D:95 |
| 2 | Certain | Smart Auto default (1b): fresh worktrees (`4`/`5`) default to `origin/<default>` + `--fetch` + `WorktreeNoUpstream` (falling back to `HEAD` when no remote default exists), while `fork-wt` (`6`) stays pinned to source `HEAD` SHA unless explicitly overridden in `W` | Discussed — user explicitly selected `1b`. | S:95 R:85 A:90 D:90 |
| 3 | Certain | Already-checked-out branches in Checkout tab reuse the existing worktree (2a) via `where: "checkout"` + repo-validated `cwd` | Discussed — user explicitly selected `2a`. | S:95 R:85 A:90 D:90 |
| 4 | Certain | v1 popover includes all 4 tabs (3a): `New off base`, `Checkout`, `PR #`, `Temp`, plus optional branch name, `--fetch`, `--no-init`, and `--init` | Discussed — user explicitly selected `3a`. | S:95 R:85 A:90 D:90 |
| 5 | Confident | `GET /api/git/wt-targets` reads open PRs strictly from in-memory `prstatus` cache (zero blocking `gh` subprocesses on launcher open) while allowing arbitrary `#<n>` typing | Keeps launcher bloom latency fast (<20 ms) and respects Constitution §II & Process Execution timeout posture; arbitrary PR numbers still work at launch via `wt create --pr <n>`. | S:80 R:90 A:85 D:85 |
| 6 | Confident | `cwd` override on `POST /api/riff` and `POST /api/windows/{id}/fork` is restricted to paths matching a live worktree returned by `gitinfo.ListWorktrees` for the target repo | Enforces Constitution §I (security first — prevents arbitrary directory traversal via client-supplied `cwd`) while cleanly enabling Decision 2a. | S:80 R:90 A:95 D:90 |
| 7 | Confident | Worktree state in `TabLauncherOverlay` resets to Auto on dismiss (no persistent localStorage override across launches) | Mirrors `resetPresetPicker` on dismiss (`selectedPresetName` resets to Auto) so users never accidentally launch a later tab onto an old PR/temp ref. | S:75 R:90 A:80 D:80 |
| 8 | Confident | `TabLauncherOverlay` is desktop-only (`!isMobile`), so PR evidence records the desktop web lane (`just demo cmd-t-wt-options --desktop-only`) and documents desktop-only scope | Matches `app.tsx` mount condition `!isDaemonServer && !isMobile && !popoutPosture` and Constitution § PR Evidence ("unless the changed surface does not render on mobile"). | S:85 R:95 A:95 D:90 |

8 assumptions (4 certain, 4 confident, 0 tentative, 0 unresolved).
