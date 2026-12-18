# Plan: Default Tab Launcher Worktrees to Current Checkout HEAD

**Change**: 261218-nlnu-wt-launcher-default-head
**Intake**: `intake.md`

## Requirements

### Tab Launcher: Default Worktree Base & Pill Presentation

#### R1: Uniform `HEAD` Default for Worktree Launches
`initialWtState` and `buildWtLaunchPayload` in `app/frontend/src/lib/tab-launcher.ts` SHALL default all Column-2 worktree launches (`term-wt` `4`, `agent-wt` `5`, `fork-wt` `6`) to current checkout `HEAD` with `fetch: false`. `origin/<default>` SHALL remain available as the second Quick start item in the `W` popover's `New off base` tab.

- **GIVEN** a git workspace whose `wt-targets` snapshot reports `defaultBase: "origin/main"` and `head.branch: "arctic-treefrog"`
- **WHEN** `TabLauncherOverlay` opens in Auto state (`explicit: false`)
- **THEN** `initialWtState(targets)` initializes `mode: "base"`, `baseRef: "HEAD"`, `fetch: false`
- **AND** `buildWtLaunchPayload(state)` returns `{ where: "worktree", opts: {} }` for `term-wt`, `agent-wt`, and `fork-wt` (omitting `worktreeBase` and `worktreeFetch`)
- **AND** opening the `W` popover still lists `HEAD (arctic-treefrog)` first and `origin/main` (badged `default`, `isRemote: true`) second under `Quick start`

#### R2: Uniform `HEAD (<branch>)` Pill, Tooltip, and Card Subtitles
`app/frontend/src/lib/tab-launcher.ts` SHALL export `formatHeadLabel(targets)` formatting `HEAD` as `HEAD (<branch>)` when `targets.inGitRepo` and `targets.head` has a non-empty `branch` (and is not detached), `HEAD (<sha>)` when detached or `branch` is empty and `sha` is non-empty, and `HEAD` otherwise. Both `wtPillLabel(state, targets)` and `wtSubtitlePrefix(state, targets)` SHALL use `formatHeadLabel(targets)` when `mode === "base"` and `(baseRef || "HEAD") === "HEAD"`, rendering uniformly across cards `4`, `5`, and `6`. The `W` pill button (`data-testid="launcher-wt-pill"`) SHALL set its `title` attribute to `${pillLabel} — Worktree target options (W)` so truncated branch names remain readable on hover.

- **GIVEN** `wtTargets` reports `inGitRepo: true` and `head: { branch: "feat/long-branch-name", sha: "a91c4e2", detached: false }`
- **WHEN** the launcher renders in Auto state (`baseRef: "HEAD"`, `fetch: false`)
- **THEN** `wtPillLabel(state, targets)` returns `"HEAD (feat/long-branch-name)"`
- **AND** `launcher-wt-pill` renders `"HEAD (feat/long-branch-name)"` with `title="HEAD (feat/long-branch-name) — Worktree target options (W)"`
- **AND** cards `4`, `5`, and `6` all prefix their subtitles with `"HEAD (feat/long-branch-name)"`
- **GIVEN** `wtTargets` reports `head: { branch: "", sha: "a91c4e2", detached: true }`
- **WHEN** `formatHeadLabel(targets)` is evaluated
- **THEN** it returns `"HEAD (a91c4e2)"`
- **GIVEN** `wtTargets` is `null` or `inGitRepo: false`
- **WHEN** `formatHeadLabel(targets)` is evaluated
- **THEN** it returns `"HEAD"`

#### R3: Guard `F` Fetch Shortcut While on `HEAD`
In `app/frontend/src/components/tab-launcher-overlay.tsx`, pressing `F` or `f` SHALL toggle `wtState.fetch` only when `wtState.mode === "base"` and `(wtState.baseRef || "HEAD") !== "HEAD"`. The launcher footer hint SHALL display `· F fetch` only when `wtState.mode === "base"` and `(wtState.baseRef || "HEAD") !== "HEAD"`. The `W` popover's `--fetch remote first` checkbox SHALL remain interactive for explicit user choices inside the popover.

- **GIVEN** the launcher is open on a git repo with `mode: "base"` and `baseRef: "HEAD"`
- **WHEN** the user presses `F`
- **THEN** `wtState.fetch` remains `false`, `wtState.explicit` remains unchanged, and the footer hint omits `F fetch`
- **GIVEN** the user selects `origin/main` in `W` (`baseRef: "origin/main"`, `fetch: true`)
- **WHEN** the user presses `F`
- **THEN** `wtState.fetch` toggles to `false` (and back to `true` on a second `F`), and the footer hint displays `F fetch`

### Backend Riff & Worktree API: Server-Side `HEAD` Resolution & `windowId` Targeting

#### R4: Resolve `HEAD` to Commit SHA in `POST /api/riff`
`app/backend/api/wt_options.go` SHALL provide a shared `resolveHeadCommit(parent context.Context, dir string) (string, error)` helper (extracted from `forkHeadCommit` in `app/backend/api/fork.go`) that runs `exec.CommandContext` with a 5-second timeout (`git -C <dir> rev-parse HEAD`) and validates the returned 40- or 64-char hex commit SHA. Both `handleForkWindow` (`app/backend/api/fork.go`) and `handleRiffSpawn` (`app/backend/api/riff.go`) SHALL call `resolveHeadCommit` whenever `where == "worktree"` and `!wtParams.hasExplicitStartPoint()` (i.e., `WorktreeBase` is `""` or `"HEAD"` and no `checkoutBranch`/`worktreePr`/`worktreeTemp` is set), setting `opts.WorktreeBase = sha` before calling `s.riff.Spawn`. A resolution failure SHALL return `500` without invoking `s.riff.Spawn`. Explicit start points (`origin/main`, feature branch, `checkoutBranch`, `worktreePr`, `worktreeTemp`) and `where == "checkout"` SHALL skip `resolveHeadCommit`.

- **GIVEN** a tmux window whose cwd is inside a linked git worktree checked out at commit `SHA_WT` (different from the main repository's `HEAD` `SHA_MAIN`)
- **WHEN** `POST /api/riff` is called with `where: "worktree"` and either omitted `worktreeBase` or `worktreeBase: "HEAD"`
- **THEN** `handleRiffSpawn` resolves `HEAD` inside the linked worktree's `repoRoot` to `SHA_WT` and passes `opts.WorktreeBase = SHA_WT` to `s.riff.Spawn`
- **GIVEN** `POST /api/riff` is called with `where: "worktree"` and `worktreeBase: "origin/main"` (or `checkoutBranch`, `worktreePr`, `worktreeTemp`)
- **WHEN** `handleRiffSpawn` runs
- **THEN** `resolveHeadCommit` is not called and the explicit target is forwarded unchanged
- **GIVEN** `resolveHeadCommit` returns an error
- **WHEN** `POST /api/riff` runs in `where: "worktree"` without an explicit start point
- **THEN** `handleRiffSpawn` responds `500` and does not invoke `s.riff.Spawn`

#### R5: Optional `windowId` Targeting on `POST /api/riff`
`POST /api/riff` SHALL accept an optional `windowId` JSON string field. When non-empty, `handleRiffSpawn` SHALL validate it via `validate.ValidateWindowID(body.WindowID, "Window ID")` before any subprocess, returning `400` on invalid input. `deriveRepoRoot` SHALL select the window matching `windowId` in `ListWindows(ctx, session, server)` when provided and found, falling back to `IsActiveWindow` / `windows[0]` otherwise. `spawnRiff` in `app/frontend/src/api/client.ts` SHALL accept optional `windowId?: string` (omitted from JSON when unset), and `executeTabLauncherAction` in `app/frontend/src/app.tsx` SHALL forward `curWin?.windowId` on `term-wt` and `agent-wt` launches in both `tab` and `split` destinations.

- **GIVEN** a session with window `@1` (active, in repo A) and window `@2` (focused split tile, in repo B)
- **WHEN** `POST /api/riff` is called with `{ "session": "dev", "windowId": "@2" }`
- **THEN** `deriveRepoRoot` resolves `repoRoot` from `@2`'s cwd (repo B) rather than `@1`'s cwd
- **GIVEN** `POST /api/riff` is called with `{ "session": "dev", "windowId": "bad-id" }`
- **WHEN** `handleRiffSpawn` validates the request
- **THEN** it responds `400` before calling tmux, git, or `s.riff.Spawn`
- **GIVEN** `spawnRiff(server, session, { where: "worktree", windowId: "@2" })` is called
- **WHEN** the HTTP request is sent
- **THEN** the JSON body includes `"windowId": "@2"` (and omits `"windowId"` when unset)

### Deprecated Requirements

#### Smart Auto 1b Default Split (`origin/<default> ↻` for `4`/`5` vs `Off HEAD` for `6`)
**Reason**: Users working in a feature branch or linked worktree expect a new worktree launched from `⌘T` / `⌘D` to start from where the current tab is checked out rather than jumping back to `origin/main`, and expect cards `4`, `5`, and `6` to share one consistent default.
**Migration**: All Column-2 worktree cards (`4`, `5`, `6`) default uniformly to current checkout `HEAD` (`fetch: false`), displaying `HEAD (<branch>)` in the `W` pill and card subtitles; `origin/<default>` remains one click away as the second Quick start item in the `W` popover.

### Design Decisions

#### Uniform Current-Checkout `HEAD` Default with Server-Side SHA Pinning
**Decision**: Default `TabLauncherOverlay` Column-2 worktrees (`4`, `5`, `6`) uniformly to current checkout `HEAD` (`fetch: false`), display `HEAD (<branch>)` in the `W` pill (with untruncated tooltip) and card subtitles, guard `F` while on `HEAD`, and resolve `HEAD` to its commit SHA server-side in `POST /api/riff` (with optional `windowId`) via a shared `resolveHeadCommit` helper.
**Why**: Keeps all three Column-2 actions consistent, fast, and offline-safe ("branch from where I am"), makes the current branch visible at rest, avoids linked-worktree `wt create` ambiguity where literal/omitted `HEAD` can resolve against the main repo, and keeps `POST /api/riff` aligned with `GET /api/git/wt-targets` in split views.
**Rejected**: Keeping Smart Auto 1b (`origin/main ↻` for `4`/`5` vs `Off HEAD` for `6`), rendering bare `off HEAD` in the pill, or forwarding literal `--base HEAD` to `wt create` from `POST /api/riff`.
*Introduced by*: 261218-nlnu-wt-launcher-default-head

## Tasks

### Phase 1: Core Implementation

- [x] T001 [P] Update `app/frontend/src/lib/tab-launcher.ts`: set `initialWtState` default to `baseRef: "HEAD"` and `fetch: false`, export `formatHeadLabel(targets)`, update `wtPillLabel(state, targets)` and `wtSubtitlePrefix(state, targets)` uniformly across `term-wt`/`agent-wt`/`fork-wt`, and return `{ where: "worktree", opts: {} }` for all three actions when `!state.explicit` in `buildWtLaunchPayload` <!-- R1, R2 -->
- [x] T002 [P] Extract `resolveHeadCommit` into `app/backend/api/wt_options.go` (reusing it from `app/backend/api/fork.go`), invoke it in `handleRiffSpawn` (`app/backend/api/riff.go`) whenever `where == "worktree"` and `!wtParams.hasExplicitStartPoint()`, and add optional validated `windowId` targeting to `handleRiffSpawn` and `deriveRepoRoot` <!-- R4, R5 -->

### Phase 2: Frontend Wiring & UI Polish

- [x] T003 Update `app/frontend/src/components/tab-launcher-overlay.tsx`, `app/frontend/src/api/client.ts`, and `app/frontend/src/app.tsx`: pass `wtTargets` to `wtPillLabel` (pill + popover footer), expose full untruncated label in `launcher-wt-pill` `title`, guard `F` shortcut and footer `· F fetch` hint when on `HEAD`, add optional `windowId?: string` to `SpawnRiffOptions`/`spawnRiff`, and forward `curWin?.windowId` on `term-wt`/`agent-wt` launches (tab + split) <!-- R1, R2, R3, R5 -->

### Phase 3: Tests, E2E & Demo

- [x] T004 [P] Update backend unit tests in `app/backend/api/riff_test.go` and `app/backend/api/fork_test.go`: migrate stubs to `resolveHeadCommit` (stubbing commitless `gitRepoDir` worktree fixtures), add real-git linked-worktree `HEAD` SHA test, `resolveHeadCommit` 500 error test, explicit start-point skip tests, and `windowId` valid/invalid/fallback tests <!-- R4, R5 -->
- [x] T005 [P] Update frontend unit tests (`app/frontend/src/lib/tab-launcher.test.ts`, `app/frontend/src/components/tab-launcher-overlay.test.tsx`, `app/frontend/src/api/client.test.ts`, `app/frontend/src/app.test.tsx`) and Playwright e2e + demo specs (`app/frontend/tests/e2e/tab-launcher-wt.spec.ts`, `app/frontend/tests/demo/cmd-t-wt-options.demo.ts`) with updated intent comments <!-- R1, R2, R3, R5 -->

## Execution Order

- T001 and T002 are independent and can execute in parallel.
- T003 depends on T001 (`wtPillLabel` signature) and aligns with T002 (`windowId` body field).
- T004 depends on T002; T005 depends on T001 and T003.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `initialWtState` defaults to `baseRef: "HEAD"` and `fetch: false`, `buildWtLaunchPayload` returns `{ where: "worktree", opts: {} }` uniformly for `4`/`5`/`6` under Auto, and `origin/<default>` stays the second Quick start item in `W`
- [x] A-002 R2: `formatHeadLabel`, `wtPillLabel(state, targets)`, and `wtSubtitlePrefix(state, targets)` format `HEAD` as `HEAD (<branch>)` / `HEAD (<sha>)` / `HEAD` uniformly across pill and cards `4`/`5`/`6`, and `launcher-wt-pill` `title` carries the full untruncated label
- [x] A-003 R3: `F` shortcut is a no-op and `· F fetch` is omitted from the footer hint when `mode === "base"` and `baseRef` is `"HEAD"` (or empty), while `F` and the hint still work on non-`HEAD` base refs
- [x] A-004 R4: `POST /api/riff` resolves `HEAD` via shared `resolveHeadCommit` in `app/backend/api/wt_options.go` whenever `where == "worktree"` and `!wtParams.hasExplicitStartPoint()`, matching `app/backend/api/fork.go`
- [x] A-005 R5: `POST /api/riff` accepts optional validated `windowId`, selects the matching window in `deriveRepoRoot` with fallback to `IsActiveWindow`, and `app.tsx` / `client.ts` forward `curWin?.windowId` for `term-wt`/`agent-wt` launches

### Behavioral Correctness

- [x] A-006 R4: Launching `POST /api/riff` from a linked git worktree resolves `opts.WorktreeBase` to the linked worktree's own `HEAD` commit SHA rather than the main repo's `HEAD`, and skips `resolveHeadCommit` when an explicit start point (`origin/main`, `checkoutBranch`, `worktreePr`, `worktreeTemp`) or `where == "checkout"` is given

### Removal Verification

- [x] A-007 R1: Smart Auto 1b (`origin/<default> ↻` default for `4`/`5` and `fork-wt`-only `Off HEAD` split) and duplicate `forkHeadCommit` definition in `fork.go` are removed with no dead code left behind

### Scenario Coverage

- [x] A-008 R1: Frontend unit tests (`tab-launcher.test.ts`, `tab-launcher-overlay.test.tsx`, `app.test.tsx`) and Playwright e2e (`tab-launcher-wt.spec.ts`) verify `HEAD (<branch>)` default, `origin/main` override via `W`, `Reset Auto`, and uniform Auto payloads
- [x] A-009 R4: Backend unit tests (`riff_test.go`, `fork_test.go`) verify real linked-worktree `HEAD` SHA resolution, error 500 path, explicit-base skip, and `windowId` targeting/fallback/400 rejection

### Edge Cases & Error Handling

- [x] A-010 R2: Detached `HEAD` renders `HEAD (<sha>)`, and unloaded/`inGitRepo: false`/failed `wt-targets` renders `HEAD` gracefully without crashing
- [x] A-011 R5: Invalid `windowId` on `POST /api/riff` returns `400` before any tmux, git, or riff subprocess executes

### Code Quality

- [x] A-012 Pattern consistency: New code follows naming, typing, and structural patterns of surrounding Go and TypeScript modules (`just lint`, `just test-backend`, `tsc --noEmit`, `just test-frontend` all pass)
- [x] A-013 No unnecessary duplication: `resolveHeadCommit` is shared between `fork.go` and `riff.go` in `wt_options.go`, and `formatHeadLabel` is shared between `wtPillLabel` and `wtSubtitlePrefix`
- [x] A-014 Process execution safety: `resolveHeadCommit` uses `exec.CommandContext` with explicit argument slice and timeout (`<= 5s`) — no shell strings (Constitution §I, §Process Execution)
- [x] A-015 Test intent comments: Updated Playwright specs (`tab-launcher-wt.spec.ts`, `cmd-t-wt-options.demo.ts`) have accurate JSDoc `Proves:` and `Steps:` intent comments matching their updated assertions (Constitution §Test Intent Comments)

### Security

- [x] A-016 R5: Optional `windowId` on `POST /api/riff` is validated with `validate.ValidateWindowID` before any subprocess call, and `resolveHeadCommit` validates the hex commit SHA before setting `opts.WorktreeBase`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — planned removals (Smart Auto 1b split and `fork.go`'s `forkHeadCommit`) are already removed; no newly redundant existing code was found.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Default `TabLauncherOverlay` Column-2 worktrees (`4`, `5`, `6`) to `HEAD` with `fetch: false`, keeping `origin/<default>` as the second Quick start item in `W` | Explicitly requested by user and recorded in intake | S:95 R:90 A:95 D:95 |
| 2 | Certain | Format `HEAD` as `HEAD (<branch>)` / `HEAD (<sha>)` / `HEAD` uniformly across `wtPillLabel` and `wtSubtitlePrefix` (`4`/`5`/`6`), with full untruncated label in pill `title` | Explicitly requested by user (`HEAD (<branch>)`) and recorded in intake | S:95 R:95 A:95 D:95 |
| 3 | Certain | Guard `F` shortcut and omit `· F fetch` footer hint while on `HEAD`; keep popover `--fetch` checkbox interactive | Recorded in intake; prevents no-op toggle on local `HEAD` | S:85 R:95 A:90 D:85 |
| 4 | Certain | Share `resolveHeadCommit` in `app/backend/api/wt_options.go` across `fork.go` and `riff.go` for `where == "worktree"` without explicit start point | Recorded in intake; mirrors `fork.go` linked-worktree safeguard | S:95 R:85 A:95 D:90 |
| 5 | Confident | Add optional `windowId` to `POST /api/riff` and forward `curWin?.windowId` on `term-wt`/`agent-wt` launches so split-view focused tabs match `GET /api/git/wt-targets` | Mirrors existing `GET /api/git/wt-targets` contract with full backwards compatibility | S:70 R:85 A:80 D:75 |

5 assumptions (4 certain, 1 confident, 0 tentative).
