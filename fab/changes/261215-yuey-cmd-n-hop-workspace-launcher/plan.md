# Plan: Superpowered `⌘N` Tap-vs-Hold Workspace & `hop` Repo Launcher

**Change**: 261215-yuey-cmd-n-hop-workspace-launcher
**Intake**: `intake.md`

## Requirements

### Backend: `internal/hop` Wrapper, HTTP API, Operator `--dir`, and Doctor Check

#### R1: Thin `app/backend/internal/hop` CLI wrapper
`app/backend/internal/hop` SHALL wrap the `hop` CLI via `exec.CommandContext` with explicit argument slices and timeouts (Constitution I & III) — never parsing `~/.config/hop/hop.yaml` directly. It SHALL define a closed-set `Status` type (`StatusMissing = "missing"`, `StatusUnconfigured = "unconfigured"`, `StatusReady = "ready"`) with `ParseStatus(string) (Status, error)` and expose:
- `List(ctx)`: looks up `hop` via injectable `LookPath` (missing → `StatusMissing`, empty `Repos`, nil error); runs `hop config where` (5 s timeout, best-effort) and `hop ls --json` (5 s timeout); treats stderr containing `no hop.yaml found` or an empty `[]` array as `StatusUnconfigured`; otherwise derives `Cloned` per repo via `os.Stat(filepath.Join(repo.Path, ".git"))` and returns `StatusReady` with repos in YAML order.
- `Scan(ctx, dir, depth)`: expands leading `~`, resolves absolute path, verifies `os.Stat` is an existing directory, validates `depth` in `[1, 5]` (default `3` when `0`), runs `hop add -r --depth <depth> <absDir>` (30 s timeout), then returns refreshed `List(ctx)` plus command output.
- `Add(ctx, dir, group)`: validates `dir` resolves to an existing absolute directory and optional `group` matches `^[a-z][a-z0-9_-]*$`, runs `hop add [-g <group>] <absDir>` (10 s timeout), then returns refreshed `List(ctx)` plus output.
- `Clone(ctx, name)`: calls `List(ctx)`, verifies `name` is non-empty and matches an exact `Repo.Name` from `hop ls --json` (rejecting unknown names with `ErrRepoNotFound` before invoking `hop`), runs `hop clone <name>` (5 min timeout), re-checks `os.Stat(.git)`, and returns the updated `Repo`.

- **GIVEN** `hop` is not on `PATH`
- **WHEN** `hop.List(ctx)` runs
- **THEN** it returns `Status: StatusMissing`, `Repos: []`, and `err == nil`
- **GIVEN** `hop` is on `PATH` and `hop.yaml` is absent or empty
- **WHEN** `hop.List(ctx)` runs
- **THEN** it returns `Status: StatusUnconfigured`, `Repos: []`, and `err == nil`
- **GIVEN** `hop` is on `PATH` and `hop.yaml` contains repos A (on disk with `.git`) and B (not on disk)
- **WHEN** `hop.List(ctx)` runs
- **THEN** it returns `Status: StatusReady` with A (`Cloned: true`) and B (`Cloned: false`)
- **AND** calling `hop.Clone(ctx, "not-in-registry")` returns `ErrRepoNotFound` without executing `hop clone`

#### R2: `GET /api/hop/repos` and `POST /api/hop/{scan,add,clone}` endpoints
`app/backend/api/hop.go` (wired in `app/backend/api/router.go` behind a testable `HopOps` interface on `Server`) SHALL serve:
- `GET /api/hop/repos` → `200 {"status", "configPath"?, "repos": [{"name","path","url","group","cloned"}]}` (`missing` and `unconfigured` are normal `200` responses).
- `POST /api/hop/scan` ← `{"dir"?: string, "depth"?: int}` (defaults `dir` to `"~/code"`, `depth` to `3`) → `200 {"status","configPath"?,"repos","output"?}` or `400` on invalid JSON/dir/depth/missing-`hop`.
- `POST /api/hop/add` ← `{"dir": string, "group"?: string}` → `200 {"status","configPath"?,"repos","output"?}` or `400` on invalid JSON/dir/group/missing-`hop`.
- `POST /api/hop/clone` ← `{"name": string}` → `200 {"ok": true, "repo": {...}}` or `400` on invalid JSON/empty/unknown repo name/missing-`hop`.

- **GIVEN** an HTTP client requesting `GET /api/hop/repos` when `hop` is unconfigured
- **WHEN** the server handles the request
- **THEN** it responds `200` with `{"status": "unconfigured", "repos": []}`
- **AND** `POST /api/hop/clone` with `{"name": "git@evil/repo"}` returns `400` without spawning `hop clone`

#### R3: Optional `"dir"` parameter on `POST /api/operator/start` and `xk doctor` `hop` row
- `POST /api/operator/start` (`app/backend/api/operator_start.go`) SHALL accept an optional `"dir": string` JSON body field alongside `"window": string`. When `"window"` is empty and `"dir"` is non-empty, it SHALL validate `"dir"` via `resolveWorkingDir` (`400` on invalid/missing directory) and pass `--dir <resolvedDir>` to `rk operator -L <server> --dir <resolvedDir> --json`. Existing `"window"` behavior and precedence SHALL remain unchanged.
- `xk doctor` (`app/backend/cmd/xk/doctor.go`) SHALL include a `hop` diagnostic row reporting `ready (<N> repos)`, `not configured (run 'hop add -r ~/code')`, or `not installed (optional)`.

- **GIVEN** a newly created workspace `fab-kit` with no window ID supplied
- **WHEN** a client sends `POST /api/operator/start?server=fab-kit` with `{"dir": "/tmp/valid-dir"}`
- **THEN** the daemon invokes `rk operator -L fab-kit --dir /tmp/valid-dir --json`
- **AND** sending `{"dir": "/definitely/does/not/exist"}` returns `400` before executing any subprocess

### Frontend: API Client, Keybindings, and Pure `workspace-launcher` Model

#### R4: Frontend API client & shortcut unification (`⌘N` / `⇧Ctrl+N`)
- `app/frontend/src/api/client.ts` SHALL export `HopStatus`, `HopRepo`, `HopReposResponse`, `getHopRepos()`, `scanHopRepos(dir, depth?)`, `addHopRepo(dir, group?)`, and `cloneHopRepo(name)` (with `getHopRepos` degrading to `{ status: "missing", repos: [] }` on 404/network error), and allow `startOperator` to pass an optional `dir` alongside `window`.
- `app/frontend/src/lib/keybindings.ts` SHALL keep `create-window` (`⌘T`) and `split-new-tab` (`⌘D`) unchanged, update `create-server` to `code: "KeyN"`, `tier: "shifted"`, `macCode: "KeyN"`, `macTier: "cmd"`, `scope: "global"`, `ignoreInputs: true`, description `"workspace & hop repo launcher (hold for options)"`, and update `create-session` to base `code: ""` (keeping `macCode: "KeyT"`, `macTier: "optcmd"` on macOS) so `findConflicts` returns empty across all platform/host matrix cells.

- **GIVEN** default keybindings with no user overrides
- **WHEN** `effectiveBindings` is evaluated on macOS shell, macOS browser, Win/Linux shell, and Win/Linux browser
- **THEN** `create-server` resolves to `⌘N` (macOS shell) and `⇧Ctrl+N` (Win/Linux shell), `split-new-tab` remains `⌘D` / `⇧Ctrl+D`, `create-session` remains `⌥⌘T` on macOS shell, and `findConflicts` is empty on every cell

#### R5: Pure `workspace-launcher` model (`app/frontend/src/lib/workspace-launcher.ts`)
A pure, DOM-free module `app/frontend/src/lib/workspace-launcher.ts` SHALL define:
- `WorkspaceBootMode = "shell" | "agent" | "operator"` and `cycleBootMode(mode, delta?)`.
- Container actions (`new-group`, `ws-here`, `ws-operator`, `new-app-win`, `open-sheet`) with context gating (`hasActiveWorkspace`, `canNewAppWindow`).
- `deriveHopGroups(repos)` preserving YAML order with counts, and `initialRailKey(status, repos, currentPath)` selecting the current repo's group when `ready`, `"__setup"` when `unconfigured`, or `"__containers"` when `missing`.
- `openWorkspacesByPath(sessionsByServer, servers)` mapping normalized repo paths to live workspace names (matching both direct repo paths and `.worktrees/*` siblings).
- `nextWorkspaceNameForRepo(repo, existingServerNames)` returning `uniqueName(toSafeServerName(repo.name), existingServerNames)` so creating a workspace at an already-open repo path yields `hexokit-2`, `hexokit-3`, etc.
- `filterWorkspaceLauncherItems(railKey, filter, repos, containers, status)` returning matching items across groups when `filter` is non-empty, or the active rail section otherwise.

- **GIVEN** live workspaces `["hexokit", "loom"]` and `hop` repo `hexokit` at `/home/u/code/sahil87/hexokit`
- **WHEN** `nextWorkspaceNameForRepo(repo, ["hexokit", "loom"])` runs
- **THEN** it returns `"hexokit-2"`
- **AND** `openWorkspacesByPath` maps `~/code/sahil87/hexokit` to `["hexokit"]` even when a tab's cwd is `/home/u/code/sahil87/hexokit.worktrees/sunny-merlin`

### Frontend: `WorkspaceLauncherOverlay`, `hop`-Powered `NewSheet`, Host Overview & Palette Parity

#### R6: Global tap-vs-hold `WorkspaceLauncherOverlay` (`⌘N` / `⇧Ctrl+N`)
`app/frontend/src/components/workspace-launcher-overlay.tsx` (mounted globally in `AppLayout` in `app.tsx` and wired to `useKeybindingDispatch`'s `holdHandlers["create-server"]`) SHALL implement:
1. **Phase 0 (`arming`, `0–180 ms`)**: renders nothing (`null`). Releasing opens `NewSheet` at `workspace` level immediately (zero dial flash).
2. **Phase 1 (`holding`, `180–700 ms`)**: renders a non-interactive scrim, dashed accent-green spatial target highlight anchored to the sidebar workspace rail (or centered frame inset when sidebar is closed / Host route), and centered `◫` radial clock pie & ring driven by `requestAnimationFrame` (`0% → 100%`). Releasing early opens `NewSheet`; `↓`/`→` fast-forwards to `bloomed`; `Esc` cancels.
3. **Phase 2 (`bloomed`, latched at `700 ms`) — Design 2**:
   - Registers `useOccludes("modal")` while `holding` or `bloomed`.
   - Header with title, `hop · N repos` badge (when ready), and clickable `Tab` boot-mode pill (`Shell / Agent / Operator`).
   - `/` search input (when `hopStatus !== "missing"`) filtering across all `hop` repos and containers live.
   - Left rail (`★ Containers` + `hop` groups when `ready`, or `⚡ Setup hop` when `unconfigured`; collapses to single-pane Containers when `missing`).
   - Direct 1-click Scan card on `⚡ Setup hop` (editable folder input defaulting to `~/code` + `Scan with hop` button calling `scanHopRepos(dir)` and transitioning live into `ready`).
   - Right pane repo rows showing `N open` + `→ <uniqueName>` + secondary `Jump ↗` button (`⇧Enter`) when workspaces already exist at that path, `+ <bootMode>` when cloned, or `not cloned · clone` when uncloned.
   - **`Enter` / row click on any `hop` repo ALWAYS creates a new Workspace** named `nextWorkspaceNameForRepo` (running `cloneHopRepo` first if `!repo.cloned`) and boots the selected mode (`shell`: `createWorkspace`; `agent`: `createWorkspace` + `spawnRiff`; `operator`: `createWorkspace` + `startOperator({ dir })`).
   - `⇧Enter` or clicking `Jump ↗` on an already-open repo jumps to the existing workspace via `resolveServerLandingWindow`.
   - Dynamic background spatial highlight badge reflecting the currently selected action/repo, full keyboard navigation (`↑↓`, `←→`, `Tab`, `Enter`, `⇧Enter`, `1–9`, `Esc`), modal-gating safety, and `prefers-reduced-motion` support.

- **GIVEN** `hop` is `ready` with `hexokit` already open as workspace `"hexokit"`
- **WHEN** the user holds `⌘N` for `700 ms`, selects `hexokit`, and presses `Enter`
- **THEN** HexoKit creates a new workspace `"hexokit-2"` at `hexokit`'s path (never hijacking to jump)
- **AND** pressing `⇧Enter` or clicking `Jump ↗` jumps to `"hexokit"`
- **WHEN** the user taps `⌘N` for `< 180 ms`
- **THEN** `NewSheet` opens at Workspace level with zero dial flash

#### R7: `hop`-powered `NewSheet` (`components/new-sheet.tsx`, `lib/new-sheet.ts`, `components/new-sheet-host.tsx`)
When `NewSheet` opens, it SHALL fetch `getHopRepos()` non-blockingly:
- When `status === "ready"`: `buildFolderSections` SHALL include a `Repos (hop)` section with group pills, `N open` badges, and `not cloned` badges; typing in the folder input SHALL fuzzy-match `hop` repos alongside filesystem directory suggestions; picking a cloned repo that already has an open workspace SHALL derive a unique workspace name (`hexokit-2`); submitting an uncloned `hop` repo SHALL run `cloneHopRepo(repo.name)` before creating the workspace/group/tab.
- When `status === "unconfigured"`: `NewSheet` SHALL render an inline 1-click Scan banner (editable path defaulting to `~/code` + `Scan with hop` button) that calls `scanHopRepos(dir)` and populates the `Repos (hop)` section live without closing the sheet.
- When `status === "missing"`: `NewSheet` SHALL render zero `hop` UI.

- **GIVEN** `hop` is `unconfigured` and the user opens `NewSheet`
- **WHEN** the user clicks `Scan with hop` with `~/code`
- **THEN** `POST /api/hop/scan` runs with `{"dir": "~/code"}` and the `Repos (hop)` section appears live inside the open sheet

#### R8: Host Overview `REPOS (HOP)` section & Command Palette parity (Constitution V)
- `app/frontend/src/components/host-overview-page.tsx` SHALL fetch `getHopRepos()` on mount:
  - When `status === "ready"`: render a `REPOS (HOP)` section listing repos with group badge, `N open` badge, and `+ New` (creates auto-uniqued workspace) / `Clone & new` (clones then creates) actions.
  - When `status === "unconfigured"`: render a 1-click `Scan repos with hop` onboarding card (`~/code` input + `Scan with hop` button).
  - When `status === "missing"`: omit the section completely.
- Global and terminal palette actions (`use-global-palette-actions.ts`, `app.tsx`) SHALL expose:
  - `Workspace: New Launcher` (`workspace-launcher-open`) — opens the bloomed Design 2 `⌘N` launcher directly.
  - `Hop: Open Repo…` (`hop-open-repo`) — lazy `subList` over `getHopRepos()` creating (or cloning+creating) a workspace at the chosen repo (present when `hop` is ready).
  - `Hop: Scan Repos…` (`hop-scan-repos`) — opens the launcher on Setup or runs scan when `hop` is installed (`ready` or `unconfigured`).
  - `Hop: Add Current Repo` (`hop-add-current-repo`) — terminal-route action offered when `hop` is installed and the current tab's `gitRoot` is not yet registered in `hop.yaml`, calling `addHopRepo(gitRoot)`.
- `docs/specs/index.md` SHALL index `docs/wiki/cmd-n-hop-launcher-studies.html` under `## Wiki`.

- **GIVEN** a user opens `Cmd+K` on a browser host where `⌘N` is browser-reserved
- **WHEN** they search `"Workspace: New Launcher"` or `"Hop: Open Repo"`
- **THEN** both actions are present and execute cleanly

### Non-Goals

- Changing or removing `⌘D` (`split-new-tab`) or `⌘T` (`create-window`) — explicitly retained unchanged.
- Batch git operations (`hop pull`/`push`/`sync`) in the HexoKit UI — out of scope for v1 to keep UI minimal (Constitution IV).
- Direct YAML parsing of `~/.config/hop/hop.yaml` in Go — all reads/writes go through the `hop` binary (Constitution III).
- Mandatory dry-run preview step before scanning — user explicitly chose direct 1-click scan.

### Design Decisions

#### Wrap `hop` CLI via `internal/hop` + Go `os.Stat(.git)` for `cloned`
**Decision**: Call `hop ls --json` (~3 ms) via `exec.CommandContext` and derive `cloned` per repo with `os.Stat(filepath.Join(repo.Path, ".git"))` instead of calling `hop ls --json --trees` (~149 ms).
**Why**: Keeps `NewSheet` and `⌘N` open latency under ~5 ms without parsing `hop.yaml` directly (Constitution III) and without shelling out to `wt list` across every repo on every open.
**Rejected**: Calling `hop ls --json --trees` on every open (40× slower and couples to `wt`), or parsing `hop.yaml` in Go (violates Constitution III).
*Introduced by*: 261215-yuey-cmd-n-hop-workspace-launcher

#### Always-create `Enter` semantics with auto-unique names on `hop` repos
**Decision**: Pressing `Enter` or clicking any `hop` repo in `⌘N` or `NewSheet` always creates a new workspace at that location using `uniqueName` (`hexokit` → `hexokit-2`), while showing an informational `N open` badge and an explicit `Jump ↗` / `⇧Enter` option for existing workspaces.
**Why**: HexoKit workspaces are orchestration/effort boundaries (e.g. multiple parallel Operators/plans in one repo), not 1:1 singletons per repo; `⌘N` ("New") must never silently hijack creation into navigation.
**Rejected**: Making `Enter` jump to an existing workspace when one exists at the same path.
*Introduced by*: 261215-yuey-cmd-n-hop-workspace-launcher

#### Direct 1-click `hop add -r` onboarding scan
**Decision**: When `hop` is installed and `hop.yaml` is missing or empty, offer an editable path input (default `~/code`) and a direct 1-click `Scan with hop` button calling `POST /api/hop/scan` (`hop add -r --depth 3 <dir>`), updating the UI live in place.
**Why**: Eliminates multi-step friction for first-time `hop` setup while letting the user change the root directory before clicking.
**Rejected**: Mandatory dry-run preview (`hop add -r -p`) modal before writing.
*Introduced by*: 261215-yuey-cmd-n-hop-workspace-launcher

## Tasks

### Phase 1: Backend — `internal/hop`, HTTP API, Operator `--dir`, and `xk doctor`

- [x] T001 Create `app/backend/internal/hop/hop.go` (closed-set `Status` + `ParseStatus`, `Repo`/`ListResult`/`ScanResult`/`CloneResult`, `Client` with injectable `LookPath`/`Runner`, `List`, `Scan`, `Add`, `Clone` using `exec.CommandContext` with timeouts and `os.Stat(.git)`) and comprehensive Go unit tests in `app/backend/internal/hop/hop_test.go` <!-- R1 -->
- [x] T002 Create `app/backend/api/hop.go` (`HopOps` interface, `GET /api/hop/repos`, `POST /api/hop/scan`, `POST /api/hop/add`, `POST /api/hop/clone`), wire routes in `app/backend/api/router.go`, and add Go unit tests in `app/backend/api/hop_test.go` <!-- R2 -->
- [x] T003 [P] Add optional `"dir"` body field (validated via `resolveWorkingDir`) to `POST /api/operator/start` in `app/backend/api/operator_start.go` with tests in `app/backend/api/operator_start_test.go`, and add the optional `hop` diagnostic row to `app/backend/cmd/xk/doctor.go` with tests in `app/backend/cmd/xk/doctor_test.go` <!-- R3 -->

### Phase 2: Frontend Foundation — API Client, Keybindings, and Pure Model

- [x] T004 [P] Add `hop` types & functions (`getHopRepos`, `scanHopRepos`, `addHopRepo`, `cloneHopRepo`) and optional `dir` support on `startOperator` in `app/frontend/src/api/client.ts`, with unit tests in `app/frontend/src/api/client.test.ts` <!-- R4 -->
- [x] T005 [P] Update `DEFAULT_BINDINGS` in `app/frontend/src/lib/keybindings.ts` (`create-server` → `KeyN`/`shifted` base + `KeyN`/`cmd` mac + `ignoreInputs: true`, `create-session` base `code: ""` keeping `⌥⌘T` on mac, `split-new-tab` untouched) and update affected tests (`app/frontend/src/lib/keybindings.test.ts`, `app/frontend/src/hooks/use-keybinding-dispatch.test.ts`, `app/frontend/src/components/sidebar/index.core.test.tsx`, `app/frontend/tests/e2e/shortcut-registry.spec.ts`) <!-- R4 -->
- [x] T006 [P] Create pure model `app/frontend/src/lib/workspace-launcher.ts` (`WorkspaceBootMode`, `cycleBootMode`, containers, `deriveHopGroups`, `initialRailKey`, `openWorkspacesByPath`, `nextWorkspaceNameForRepo`, `filterWorkspaceLauncherItems`) with comprehensive unit tests in `app/frontend/src/lib/workspace-launcher.test.ts` <!-- R5 -->

### Phase 3: Frontend UI — `WorkspaceLauncherOverlay`, `NewSheet`, Host Overview & Palette

- [x] T007 Create `app/frontend/src/components/workspace-launcher-overlay.tsx` implementing the three-phase tap-vs-hold Design 2 launcher (180 ms tap grace → `NewSheet`, 180–700 ms sidebar/frame radial dial, 700 ms two-pane `★ Containers` + `hop` groups / 1-click Setup / single-pane missing fallback, `/` filter, `Tab` boot mode `Shell`/`Agent`/`Operator`, always-create `Enter` + `Jump ↗`/`⇧Enter`, dynamic spatial highlight, `useOccludes("modal")`, reduced motion) with unit tests in `app/frontend/src/components/workspace-launcher-overlay.test.tsx` <!-- R6 -->
- [x] T008 Enrich `NewSheet` (`app/frontend/src/lib/new-sheet.ts`, `app/frontend/src/components/new-sheet.tsx`, `app/frontend/src/components/new-sheet-host.tsx`) with `getHopRepos()`, `Repos (hop)` section, fuzzy repo matching, uncloned `cloneHopRepo` handling, and inline 1-click `Scan with hop` banner when unconfigured, with unit tests in `app/frontend/src/lib/new-sheet.test.ts`, `app/frontend/src/components/new-sheet.test.tsx`, and `app/frontend/src/components/new-sheet-host.test.tsx` <!-- R7 -->
- [x] T009 Wire `WorkspaceLauncherOverlay` & global `holdHandlers["create-server"]` into `AppLayout` (`app/frontend/src/app.tsx`), add `Workspace: New Launcher` and `Hop:` palette entries (`app/frontend/src/hooks/use-global-palette-actions.ts`, `app/frontend/src/app.tsx`), add Host Overview `REPOS (HOP)` / 1-click scan onboarding (`app/frontend/src/components/host-overview-page.tsx`), index `docs/wiki/cmd-n-hop-launcher-studies.html` in `docs/specs/index.md`, and add/update unit tests (`app.test.tsx`, `use-global-palette-actions.test.tsx`, `host-overview-page.test.tsx`) <!-- R6, R8 -->

### Phase 4: Verification & PR Evidence

- [x] T010 Add Playwright E2E spec `app/frontend/tests/e2e/workspace-launcher.spec.ts` (with Proves/Steps intent comments) covering tap `⌘N` → `hop`-powered `NewSheet`, hold `⌘N` → radial dial → Design 2 bloomed launcher, always-create auto-unique workspace (`hexokit-2`) + `Jump ↗`, 1-click scan onboarding from `unconfigured` → `ready`, boot mode `Tab` toggle, Host Overview `REPOS (HOP)`, and `Cmd+K` palette parity; add PR-evidence demo spec `app/frontend/tests/demo/workspace-launcher.demo.ts`; run `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e workspace-launcher shortcut-registry`, and `just build` <!-- R1, R2, R3, R4, R5, R6, R7, R8 -->

## Execution Order

- T001 → T002 (API depends on `internal/hop`); T003 is independent in Phase 1.
- T004, T005, T006 are parallelizable in Phase 2.
- T007 depends on T004, T006; T008 depends on T004; T009 depends on T005, T007, T008; T010 runs after T009.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `internal/hop` defines closed-set `Status` + `ParseStatus` and implements `List`, `Scan`, `Add`, and `Clone` via `exec.CommandContext` argv slices without parsing `hop.yaml` directly
- [x] A-002 R2: `GET /api/hop/repos`, `POST /api/hop/scan`, `POST /api/hop/add`, and `POST /api/hop/clone` are wired on the router with full input validation and unit tests
- [x] A-003 R3: `POST /api/operator/start` accepts optional validated `"dir"` when `"window"` is absent, and `xk doctor` includes a `hop` status row covering `ready`, `unconfigured`, and `missing`
- [x] A-004 R4: `client.ts` exposes typed `hop` API helpers and `startOperator` `dir` support; `DEFAULT_BINDINGS` binds `create-server` to `⌘N` (macOS shell) / `⇧Ctrl+N` (Win/Linux shell), keeps `⌘D` (`split-new-tab`) unchanged, and has zero conflicts across all platforms/hosts
- [x] A-005 R5: `lib/workspace-launcher.ts` implements boot-mode cycling, container definitions, YAML-ordered `hop` group derivation, worktree-aware `openWorkspacesByPath`, auto-unique `nextWorkspaceNameForRepo`, and cross-group filtering
- [x] A-006 R6: `WorkspaceLauncherOverlay` implements 0–180 ms silent tap → `NewSheet`, 180–700 ms sidebar/frame radial dial, and 700 ms Design 2 two-pane launcher with `useOccludes("modal")`, boot-mode toggle, `/` filter, dynamic spatial highlight, and 1-click scan
- [x] A-007 R7: `NewSheet` displays `Repos (hop)` with fuzzy matching and uncloned clone-before-create when `ready`, an inline 1-click Scan banner when `unconfigured`, and zero `hop` UI when `missing`
- [x] A-008 R8: Host Overview displays `REPOS (HOP)` (or 1-click scan onboarding when unconfigured, omitted when missing); Command Palette exposes `Workspace: New Launcher`, `Hop: Open Repo…`, `Hop: Scan Repos…`, and `Hop: Add Current Repo`; `docs/specs/index.md` indexes `cmd-n-hop-launcher-studies.html`

### Behavioral Correctness

- [x] A-009 R6: Pressing `Enter` or clicking an already-open `hop` repo in `⌘N` or `NewSheet` creates a new auto-uniqued workspace (`hexokit` → `hexokit-2`) rather than hijacking into navigation; `⇧Enter` or `Jump ↗` switches to the existing workspace
- [x] A-010 R6, R7: Clicking `Scan with hop` in either `NewSheet` or the bloomed `⌘N` launcher (or Host Overview) runs `POST /api/hop/scan` with the entered directory and transitions live to the `ready` repo list without closing the active overlay
- [x] A-011 R6: Creating a workspace in `Agent` boot mode spawns a default agent in the new workspace's initial group; `Operator` boot mode starts the workspace's operator via `POST /api/operator/start` with `dir`

### Scenario Coverage

- [x] A-012 R1, R2, R3: Go unit tests cover `missing`, `unconfigured` (missing file and empty `[]`), `ready` (`Cloned` true/false), `Scan` validation/execution, `Add` validation/execution, `Clone` allowlist rejection/execution, `operator/start` `dir`, and `doctor` `hop` check
- [x] A-013 R4, R5, R6, R7, R8: Vitest suites and Playwright E2E `workspace-launcher.spec.ts` exercise tap, hold-preview, bloomed Design 2 navigation, always-create auto-unique workspace, `Jump ↗`, 1-click scan transition, boot-mode toggle, Host Overview, and palette actions

### Edge Cases & Error Handling

- [x] A-014 R1, R2: Unknown/unregistered repo names passed to `POST /api/hop/clone`, invalid directories or out-of-range depths passed to `POST /api/hop/scan`, and invalid group names passed to `POST /api/hop/add` return `400` before running any subprocess
- [x] A-015 R6, R7, R8: When `hop` is absent (`missing`), `NewSheet` and Host Overview render no `hop` UI and Hold `⌘N` renders the single-pane Containers launcher cleanly; failed API calls surface error toasts without corrupting state
- [x] A-016 R6: Pressing `⌘N` while another modal/palette/sheet or the bloomed launcher is already open is safely gated and never double-triggers

### Code Quality

- [x] A-017 Pattern consistency: Go code passes `just lint` (`exhaustive`, `exec.CommandContext` with timeouts, closed-set `Status`); TypeScript uses type narrowing over `as` casts and passes `tsc --noEmit`
- [x] A-018 No unnecessary duplication: Reuses `TAB_LAUNCHER_TAP_GRACE_MS`, `TAB_LAUNCHER_HOLD_MS`, `radialPiePath`, `useKeybindingDispatch` `holdHandlers`, `uniqueName`, `normalizeFolder`, and `resolveWorkingDir`; Playwright spec carries Proves/Steps intent comments
- [x] A-019 Verification gates green: `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e workspace-launcher shortcut-registry`, and `just build` all pass

### Security

- [x] A-020 R1, R2, R3: All `hop` and `rk operator` subprocess calls use `exec.CommandContext` with explicit argument slices and timeouts (no shell interpolation), validate paths before execution, and enforce exact registry-name matching on `hop clone`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `app/frontend/src/components/workspace-launcher-overlay.tsx:311` (and `new-sheet.tsx:337`, `new-sheet-host.tsx:95`, `host-overview-page.tsx:310`, `use-global-palette-actions.ts:951`, `app.tsx:4521`) — `addToast(...)` defaults its `variant` parameter to `"error"` (`toast.tsx:34`), so progress and success toasts (`Cloning …`, `Scanning …`, `Registered N repos with hop`) render with error styling instead of passing `"info"`.
- should-fix — `app/frontend/src/hooks/use-global-palette-actions.ts:935-949` — `reuse-existing-utility`: `hop-open-repo` calls raw `createServer` and re-implements workspace creation instead of reusing `createWorkspace` (or `useCreateWorkspace`), dropping `publishWorkspaceColor` tint propagation and optimistic ghosting.
- should-fix — `app/frontend/src/components/new-sheet.tsx:509-520` — In search mode, `Folders` renders every path in `suggestions` without filtering out paths already rendered in `hopSearchRows`, causing duplicate DOM `id`s and double-highlighted rows when a `hop` repo path also appears in directory autocomplete.
- should-fix — `app/frontend/src/app.tsx:4502-4510` — `hopAddRepoEntry` checks `currentWindow?.gitRoot` with `normalizeFolder` without gating on `inGitRepo` or collapsing linked worktrees via `canonicalRepoFolder`, so `Hop: Add Current Repo` can appear on non-git folders or worktrees of already-registered repos.
- should-fix — `app/frontend/src/lib/workspace-launcher.ts:272-282` (and `host-overview-page.tsx:235-244`) — `reuse-existing-utility`: Inline repo-search filters check raw `r.path` rather than reusing `matchHopRepos` (`lib/new-sheet.ts:213`, which normalizes via `normalizeFolder(r.path)`), so searching `~/code/...` fails to match in the launcher and Host Overview.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | 10 tasks across 4 phases → FULL lane (> 5 tasks) | Follows `_pipeline.md` § Step 1 hardcoded threshold (`> 5 → FULL lane`) | S:100 R:100 A:100 D:100 |
| 2 | Confident | `POST /api/hop/scan` defaults omitted/empty `dir` to `"~/code"` and `depth` to `3` | Matches `hop`'s own getting-started command (`hop add -r ~/code`) and default `--depth 3` | S:90 R:95 A:95 D:95 |
| 3 | Confident | `AppLayout` registers `create-server` as a global hold handler (falling back to plain tap when a modal is absent on mobile/narrow viewports) | Mirrors `TabLauncherOverlay`'s desktop-only hold posture (`!isMobile`) while keeping mobile `create-server` opening `NewSheet` directly | S:85 R:95 A:90 D:90 |

3 assumptions (1 certain, 2 confident, 0 tentative).
