# Intake: Default Tab Launcher Worktrees to Current Checkout HEAD

**Change**: 261218-nlnu-wt-launcher-default-head
**Created**: 2026-12-18

## Origin

> Change summary: Default new worktrees in the Cmd+T / Cmd+D Tab Launcher Overlay (`TabLauncherOverlay`) to current checkout `HEAD` (showing `HEAD (<branch>)` in the `W` pill), and resolve `HEAD` to the active worktree's commit SHA in `POST /api/riff` so linked worktrees branch off their own `HEAD` rather than the main repo's `HEAD`.

Initiated conversationally via `/fab-proceed` (`promptless-defer` intake dispatch). Prior discussion settled the product and technical direction:

- **Decisions made**:
  1. Retire the "Smart Auto 1b" split (which defaulted fresh worktrees `4`/`5` to `origin/<default> ↻` while pinning `fork-wt` `6` to `HEAD`); default all Column-2 worktree launches (`4`, `5`, `6`) to current checkout `HEAD` with `fetch: false`. Keep `origin/<default>` as the second Quick start item inside the `W` popover (`New off base` tab).
  2. Display `HEAD (<branch>)` (or `HEAD (<sha>)` when detached, falling back to `HEAD` when targets are unloaded or lack branch/sha) uniformly in both the `W` pill (`wtPillLabel`) and Column-2 card subtitles (`wtSubtitlePrefix` for `4`, `5`, `6`), and expose the full untruncated label in the pill's `title` tooltip.
  3. Guard the `F` (fetch toggle) shortcut in `TabLauncherOverlay` when `wtState.mode === "base"` and `baseRef` is `"HEAD"` (fetching a remote does not move local `HEAD`).
  4. Extract/share `forkHeadCommit` from `app/backend/api/fork.go` into `app/backend/api/wt_options.go` and call it in `handleRiffSpawn` (`app/backend/api/riff.go`) whenever `where == "worktree"` and `!wtParams.hasExplicitStartPoint()`, setting `opts.WorktreeBase = sha`. Also align `POST /api/riff` with `GET /api/git/wt-targets` via an optional `windowId` so the resolved `repoRoot` matches the focused tab in split views.
- **Alternatives rejected**:
  - Keeping `origin/<default> ↻` as default for `4`/`5` (user wants default worktree creation to start from wherever the current tab is checked out).
  - Displaying `off HEAD` in the pill (user explicitly chose `HEAD (<branch>)`).
  - Passing literal `--base HEAD` or omitting `--base` in `handleRiffSpawn` (`wt create` can resolve literal/omitted `HEAD` against the main repo rather than a linked worktree).

## Why

1. **Unexpected default branch point**: In `261217-5kyq-cmd-t-wt-options-picker`, "Smart Auto 1b" defaulted fresh worktrees (`4` `term-wt`, `5` `agent-wt`) to `origin/<default>` with `--fetch` while keeping `fork-wt` (`6`) on `HEAD`. When working inside an active feature branch or linked worktree, spawning a companion terminal or agent worktree via `⌘T` / `⌘D` unexpectedly jumps back to `origin/main` instead of branching from the current checkout, and creates an asymmetric mental model between `4`/`5` and `6`.
2. **Linked-worktree `HEAD` bug on `POST /api/riff`**: Simply omitting `worktreeBase` (or passing literal `"HEAD"`) to `POST /api/riff` is unsafe inside linked worktrees. As `app/backend/api/fork.go` already documents, `wt create` may resolve literal `--base HEAD` or an omitted `--base` against the main repository rather than the linked worktree's own checkout. Without resolving `git -C <repoRoot> rev-parse HEAD` server-side in `handleRiffSpawn`, defaulting `4`/`5` to `HEAD` would silently cut worktrees from the main repo's `HEAD`.
3. **Split-view focused-tab mismatch**: `GET /api/git/wt-targets` already accepts an optional `windowId` (passed by `app.tsx`'s `fetchLauncherWtTargets` as `launcherWindowRef.current?.windowId`) so the `W` pill displays the focused split tile's branch. However, `POST /api/riff` currently ignores `windowId` and derives `repoRoot` from tmux's `IsActiveWindow` via `deriveRepoRoot(ctx, s.tmux, server, body.Session)`. In a multi-pane split view where the focused tile is not tmux's active window, the pill can show `HEAD (feature-x)` while `POST /api/riff` resolves `HEAD` from a different tab's checkout.
4. **Why this approach**: Defaulting `TabLauncherOverlay` uniformly to `HEAD` (`fetch: false`) makes `4`, `5`, and `6` predictable and consistent ("branch from where I am"), preserves `origin/<default>` one click away in the `W` popover, and reuses `fork.go`'s proven `rev-parse HEAD` SHA-pinning safeguard in `POST /api/riff` (with optional `windowId` targeting) so the backend contract matches the UI 1:1.

## What Changes

### 1. Pure Launcher Model (`app/frontend/src/lib/tab-launcher.ts`)

Retire Smart Auto 1b and unify `HEAD` formatting across the pill and all three Column-2 cards:

- **`initialWtState(targets?: WtTargetsResponse | null): TabLauncherWtState`**:
  - Always initialize `baseRef: "HEAD"` and `fetch: false` (do not read `targets.defaultBase` for the default).
  - Keep `tempRef: firstTag || "HEAD~1"` and all other fields unchanged.
- **Shared `HEAD` label helper (`formatHeadLabel`)**:
  ```ts
  export function formatHeadLabel(targets?: WtTargetsResponse | null): string {
    if (targets?.inGitRepo && targets.head) {
      const detail = targets.head.detached
        ? targets.head.sha
        : targets.head.branch || targets.head.sha;
      if (detail) return `HEAD (${detail})`;
    }
    return "HEAD";
  }
  ```
  - Returns `HEAD (<branch>)` on a named branch, `HEAD (<sha>)` when detached (or when branch is empty and sha is present), and `HEAD` when targets are null/unloaded/`inGitRepo: false` or lack both branch and sha.
- **`wtPillLabel(state: TabLauncherWtState, targets?: WtTargetsResponse | null): string`**:
  - Accept optional `targets`.
  - In `case "base"`: when `(state.baseRef || "HEAD") === "HEAD"`, format the base label via `formatHeadLabel(targets)` (replacing the old `"off HEAD"` string); otherwise use `state.baseRef`. Append `${state.fetch ? " ↻" : ""}`.
  - Other modes (`checkout`, `pr`, `temp`) remain unchanged.
- **`wtSubtitlePrefix(state: TabLauncherWtState, targets?: WtTargetsResponse | null)`**:
  - Remove the `!state.explicit && actionId === "fork-wt"` special case (`Off HEAD (...)`).
  - In `case "base"`: use `formatHeadLabel(targets)` when `(state.baseRef || "HEAD") === "HEAD"`, else `state.baseRef`, followed by `${fetchMark}` and optional ` → ${br}` when `sanitizeNewBranchName(state.newBranch)` is non-empty.
  - All three Column-2 cards (`term-wt` `4`, `agent-wt` `5`, `fork-wt` `6`) now render the same prefix (`HEAD (<branch>)`, `HEAD (<sha>)`, or `HEAD`).
- **`buildWtLaunchPayload(state: TabLauncherWtState): TabLauncherWtPayload`** (or retain optional unused params if preferred; no external callers exist outside `tab-launcher-overlay.tsx` and `tab-launcher.test.ts`):
  - When `!state.explicit`, return `{ where: "worktree", opts: {} }` uniformly for `term-wt` (`4`), `agent-wt` (`5`), and `fork-wt` (`6`) — no `worktreeBase: defaultBase` and no `worktreeFetch: true`.
  - When `state.explicit` is `true`, preserve existing behavior for `base`, `checkout`, `pr`, and `temp` modes.

### 2. Launcher Overlay UI & Shortcuts (`app/frontend/src/components/tab-launcher-overlay.tsx`)

- **Pass `wtTargets` to `wtPillLabel`**:
  - Update both call sites: the Column-2 header pill (`data-testid="launcher-wt-pill"`) and the popover footer (`Auto: …` / `Override: …`) to call `wtPillLabel(wtState, wtTargets)`.
- **Full untruncated label in pill `title` tooltip**:
  - Since the pill button truncates at `max-w-[164px]`, compute `const pillLabel = wtPillLabel(wtState, wtTargets)` and set `title={`${pillLabel} — Worktree target options (W)`}` on `data-testid="launcher-wt-pill"`.
- **`W` popover `New off base` quick-start items**:
  - `HEAD (<branch>)` remains the first Quick start item (already active by default via `wtState.mode === "base" && wtState.baseRef === "HEAD"`), and `origin/<default>` (`defaultBase`, `isRemote: true`, badge `"default"`) remains the second Quick start item so one click/Enter switches to `origin/<default> ↻`.
- **`F` shortcut guard**:
  - Guard the `F` / `f` handler so it only toggles `fetch` when `wtStateRef.current.mode === "base" && (wtStateRef.current.baseRef || "HEAD") !== "HEAD"`:
    ```ts
    if (
      (e.key === "f" || e.key === "F") &&
      wtStateRef.current.mode === "base" &&
      (wtStateRef.current.baseRef || "HEAD") !== "HEAD"
    ) {
      e.preventDefault();
      e.stopPropagation();
      setWtState((prev) => ({
        ...prev,
        explicit: true,
        fetch: !prev.fetch,
      }));
      return;
    }
    ```
  - In the footer hint, show `"W wt · F fetch"` when `wtState.mode === "base" && (wtState.baseRef || "HEAD") !== "HEAD"` and `"W wt"` otherwise, so the footer does not advertise a no-op shortcut while on `HEAD`.
  - Leave the popover's `--fetch remote first` checkbox interactive for explicit user choices inside the popover (`applyWtPopItem` continues to set `fetch: Boolean(item.isRemote)` on ref pick).

### 3. Backend `HEAD` → Commit SHA Resolution & Optional `windowId`

- **Shared `resolveHeadCommit` in `app/backend/api/wt_options.go`**:
  - Move `forkHeadTimeout`, `forkHeadCommitRe`, and the `forkHeadCommit` package var (renamed to `resolveHeadCommit`, or keeping a single package var `resolveHeadCommit` used by both `fork.go` and `riff.go`) from `app/backend/api/fork.go` into `app/backend/api/wt_options.go`.
  - Keep `exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD")` with the 5 s timeout (`headCommitTimeout`) and full 40/64-hex SHA validation (`headCommitRe`) per Constitution §I and §Process Execution.
- **Resolve `HEAD` to SHA in `handleRiffSpawn` (`app/backend/api/riff.go`)**:
  - After `applyWtSpawnParams(engineCtx, repoRoot, &opts, wtParams)` when `where == "worktree"`:
    ```go
    if where == "worktree" {
        applyWtSpawnParams(engineCtx, repoRoot, &opts, wtParams)
        if !wtParams.hasExplicitStartPoint() {
            sha, err := resolveHeadCommit(engineCtx, repoRoot)
            if err != nil {
                writeError(w, http.StatusInternalServerError, err.Error())
                return
            }
            opts.WorktreeBase = sha
        }
    }
    ```
  - Because `wtParams.hasExplicitStartPoint()` returns `false` when `WorktreeBase` is `""` or `"HEAD"` and none of `CheckoutBranch`, `WorktreePR`, `WorktreeTemp` is set, both omitted `worktreeBase` and explicit `worktreeBase: "HEAD"` (e.g., paired with `worktreeBranch` or `worktreeNoInit`) pin `opts.WorktreeBase` to `repoRoot`'s exact commit SHA. Explicit remote/local branches (`origin/main`, `feat/x`), `checkoutBranch`, `worktreePr`, and `worktreeTemp` bypass `resolveHeadCommit`.
  - Note: Git worktrees cut from committed `HEAD` only; uncommitted working-tree changes are not carried over.
- **Optional `windowId` on `POST /api/riff` (`app/backend/api/riff.go`, `app/frontend/src/api/client.ts`, `app/frontend/src/app.tsx`)**:
  - Add `WindowID string` (`json:"windowId"`) to `handleRiffSpawn`'s request body struct.
  - Validate before any subprocess (Constitution §I): when `body.WindowID != ""`, call `validate.ValidateWindowID(body.WindowID, "Window ID")` and return `400` on error.
  - Extend `deriveRepoRoot(ctx, ops, server, session, windowID string)` so that when `windowID != ""`, it prefers the window in `ListWindows(ctx, session, server)` whose `WindowID == windowID`, falling back to `IsActiveWindow` / `windows[0]` when `windowID == ""` or not matched. `handleRiffPresets` passes `""` (unchanged).
  - Add optional `windowId?: string` to `SpawnRiffOptions` in `app/frontend/src/api/client.ts` (included in JSON body only when set, keeping defaults-only calls byte-identical).
  - In `app/frontend/src/app.tsx` (`executeTabLauncherAction`), pass `...(curWin?.windowId ? { windowId: curWin.windowId } : {})` on `term-wt` and `agent-wt` `spawnRiff` calls (both `tab` and `split` destinations) so the backend resolves `repoRoot` and `HEAD` from the same focused window that `getWtTargets` queried.

### 4. Tests, E2E, Demo & Documentation

- **Frontend unit tests**:
  - `app/frontend/src/lib/tab-launcher.test.ts`: Update tests for `initialWtState` (`baseRef: "HEAD"`, `fetch: false`), `wtPillLabel` (`HEAD (<branch>)`, `HEAD (<sha>)` detached, `HEAD` fallback when targets absent/empty, remote ref + `↻`), `wtSubtitlePrefix` (uniform across `term-wt`/`agent-wt`/`fork-wt`), and `buildWtLaunchPayload` (`{ where: "worktree", opts: {} }` for all three when `!explicit`).
  - `app/frontend/src/components/tab-launcher-overlay.test.tsx`: Update default pill/subtitle assertions to `HEAD (<branch>)` / `HEAD`, verify pill `title` tooltip carries the full untruncated label, verify `F` is a no-op on `HEAD` and still toggles `fetch` after selecting a non-`HEAD` base ref (`origin/main`), verify `Reset Auto` restores `HEAD (<branch>)`, and verify degraded fallback on `fetchWtTargets` rejection renders `HEAD`.
  - `app/frontend/src/api/client.test.ts` & `app/frontend/src/app.test.tsx`: Cover `windowId` forwarding in `spawnRiff` and update the W1 integration test (`key 5` under Auto sends `{ where: "worktree", windowId: "@0" }` without `worktreeBase`/`worktreeFetch`).
- **Backend unit tests**:
  - `app/backend/api/riff_test.go`: Stub `resolveHeadCommit` in existing `gitRepoDir(t)` (empty `.git` dir) tests that exercise `where: "worktree"` without an explicit start point (mirroring `stubForkHead` in `fork_test.go`); add dedicated tests verifying:
    - default `where: "worktree"` and explicit `worktreeBase: "HEAD"` resolve `repoRoot`'s `HEAD` SHA (including a real linked git worktree test proving `HEAD` resolves to the linked worktree's commit rather than main's),
    - `resolveHeadCommit` error returns `500` without calling `engine.Spawn`,
    - explicit start points (`origin/main`, `checkoutBranch`, `worktreePr`, `worktreeTemp`) skip `resolveHeadCommit`,
    - optional `windowId` selects the specified window's cwd over `IsActiveWindow`, and invalid `windowId` returns `400` before any subprocess.
  - `app/backend/api/fork_test.go`: Update `stubForkHead` / `forkHeadCommit` references to the shared `resolveHeadCommit` helper and keep all existing fork worktree tests passing.
- **Playwright e2e & demo specs**:
  - `app/frontend/tests/e2e/tab-launcher-wt.spec.ts`: Update test intent comments and assertions from Smart Auto (`origin/main ↻` vs `Off HEAD`) to uniform `HEAD (arctic-treefrog)` default across pill + `4`/`5`/`6`, verify `POST /api/riff` sends `windowId` and omits `worktreeBase`/`worktreeFetch` under Auto, verify selecting `origin/main` in `W` enables `origin/main ↻`, and verify `Reset Auto` restores `HEAD (arctic-treefrog)`.
  - `app/frontend/tests/demo/cmd-t-wt-options.demo.ts`: Update intent comment and assertions to reflect `HEAD (arctic-treefrog)` as default (and demonstrate overriding via `W`), and run `just demo cmd-t-wt-options` for PR evidence (Constitution § PR Evidence).

## Affected Memory

- `hexokit/ui/lenses-and-layout`: (modify) Update `§ Tab & Split Launcher` and replace `§ Smart Auto Default Split` design decision with the uniform `HEAD` default (`HEAD (<branch>)` pill + tooltip, `fetch: false` across `4`/`5`/`6`, `F` guard on `HEAD`).
- `hexokit/ui/keyboard-and-palette`: (modify) Update `split-new-tab` and `tab-launcher-open` palette action notes (`HEAD (<branch>)` default and `F` fetch toggle guarded to non-`HEAD` base refs).
- `hexokit/api-and-sockets`: (modify) Document optional `windowId` on `POST /api/riff` and server-side `HEAD` → SHA resolution for `where: "worktree"` without an explicit start point.
- `hexokit/xk-riff`: (modify) Document that `POST /api/riff` resolves the source checkout's `HEAD` to its commit SHA via shared `resolveHeadCommit` (matching `POST /api/windows/{windowId}/fork`) so linked worktrees branch off their own `HEAD`.

## Impact

- **Frontend**: `app/frontend/src/lib/tab-launcher.ts`, `app/frontend/src/components/tab-launcher-overlay.tsx`, `app/frontend/src/api/client.ts`, `app/frontend/src/app.tsx`, plus colocated unit tests (`tab-launcher.test.ts`, `tab-launcher-overlay.test.tsx`, `client.test.ts`, `app.test.tsx`) and Playwright specs (`tests/e2e/tab-launcher-wt.spec.ts`, `tests/demo/cmd-t-wt-options.demo.ts`).
- **Backend**: `app/backend/api/wt_options.go`, `app/backend/api/riff.go`, `app/backend/api/fork.go`, and tests (`riff_test.go`, `fork_test.go`).
- **Other `POST /api/riff` callers** (`SpawnAgentDialog`, `Tab: Create in New Worktree`, macro bindings): automatically benefit from linked-worktree `HEAD` → SHA resolution when `where == "worktree"` with no explicit base; `where == "checkout"` callers (`use-create-workspace`, `agent-here`, existing-WT reuse) are completely unaffected.
- **No schema/config/route changes**: preserves Constitution §IV (Minimal Surface Area) and §IX (Uniform HTTP Verb).

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Default `TabLauncherOverlay` Column-2 worktrees (`4`, `5`, `6`) to `HEAD` with `fetch: false`, retiring Smart Auto 1b while keeping `origin/<default>` as the second Quick start item in `W` | Discussed — user explicitly chose to start new worktrees from current checkout `HEAD` and rejected keeping `origin/<default> ↻` as default | S:95 R:90 A:95 D:95 |
| 2 | Certain | Format `HEAD` as `HEAD (<branch>)` / `HEAD (<sha>)` / `HEAD` uniformly across `wtPillLabel` and `wtSubtitlePrefix` (`4`/`5`/`6`), and show the full untruncated label in the pill `title` tooltip | Discussed — user explicitly chose `HEAD (<branch>)` over `off HEAD` and requested untruncated tooltip + aligned subtitles | S:95 R:95 A:95 D:95 |
| 3 | Certain | Guard `F` shortcut when `wtState.mode === "base"` and `baseRef` is `"HEAD"` (or empty), hide `· F fetch` from the footer hint while on `HEAD`, and keep the popover's `--fetch` checkbox interactive | Discussed — user explicitly specified the `F` shortcut guard; footer hint consistency and popover checkbox behavior follow existing overlay patterns | S:85 R:95 A:90 D:85 |
| 4 | Certain | Share `resolveHeadCommit` in `app/backend/api/wt_options.go` (extracted from `forkHeadCommit` in `fork.go`) and invoke it in `handleRiffSpawn` whenever `where == "worktree"` and `!wtParams.hasExplicitStartPoint()` | Discussed — user explicitly specified extracting `forkHeadCommit` into `wt_options.go` and resolving `HEAD` → SHA on `POST /api/riff` | S:95 R:85 A:95 D:90 |
| 5 | Confident | Add optional `windowId` field to `POST /api/riff` (validated via `validate.ValidateWindowID`, matched in `deriveRepoRoot` before falling back to `IsActiveWindow`) and forward `curWin?.windowId` from `TabLauncherOverlay` `term-wt`/`agent-wt` launches | Codebase check — `GET /api/git/wt-targets` already receives `launcherWindowRef.current?.windowId`; mirroring it in `POST /api/riff` prevents split-view/background-tab `HEAD` mismatches while remaining 100% backwards-compatible | S:70 R:85 A:80 D:75 |
| 6 | Certain | Stub `resolveHeadCommit` in existing `riff_test.go` non-commit `gitRepoDir(t)` tests and add real-git linked-worktree + `windowId` unit tests | Codebase pattern — `gitRepoDir(t)` creates an empty `.git` dir without commits, and `fork_test.go` already uses `stubForkHead` for this exact fixture | S:80 R:95 A:95 D:90 |
| 7 | Certain | Update `tab-launcher-wt.spec.ts` and `cmd-t-wt-options.demo.ts` (with updated intent comments) and collect `just demo cmd-t-wt-options` PR evidence | Constitution § Test Intent Comments and § PR Evidence require updated Playwright coverage and demo evidence for observable web-UI changes | S:80 R:90 A:95 D:90 |

7 assumptions (6 certain, 1 confident, 0 tentative, 0 unresolved).
