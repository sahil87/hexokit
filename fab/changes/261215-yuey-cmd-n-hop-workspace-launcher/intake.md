# Intake: Superpowered `⌘N` Tap-vs-Hold Workspace & `hop` Repo Launcher

**Change**: 261215-yuey-cmd-n-hop-workspace-launcher
**Created**: 2026-12-15

## Origin

Initiated from a `/fab-discuss` session reviewing the shipped superpowered `⌘T` / `⌘D` tap-vs-hold tab & split launcher (`261212-2cx0`, PR #1361), evaluating how to bring the same progressive tap-vs-hold experience to `⌘N` (Workspace & Container creation), and deeply inspecting `hop` (`~/code/sahil87/hop`) as HexoKit's personal repo registry. Validated interactively via the design study `docs/wiki/cmd-n-hop-launcher-studies.html` presented live in the user's web tile, followed by user confirmation to proceed.

> User prompts (key turns):
> 1. "Check what we did recently for the gamified Cmd+T and Cmd+D experience and show me the design study we had created there. Then evaluate what can be done for Cmd+N"
> 2. "Have a deep look at the `hop` command. See if we can do some integration there? For example, if hop.yaml isn't setup, ask user to do the hop scan. If it is setup, try doing something with that info"
> 3. "1. first option 2. Design 2 3. Offer a direct 1-click scan. Yes, spin up the design study"
>    - (1) Tap `⌘N` (< 180 ms) = `hop`-powered `NewSheet` (Workspace level); Hold `⌘N` (180–700 ms → 700 ms) = gamified launcher.
>    - (2) Design 2 = two-pane group-by-group `hop` repo picker + Containers right inside the `⌘N` bloom, with `/` filter and `Tab` boot-mode toggle (`Shell` / `Agent` / `Operator`).
>    - (3) Direct 1-click scan button (`hop add -r <dir>`, editable folder defaulting to `~/code`, no mandatory preview gate) when `hop.yaml` is missing or empty.
> 4. "Many times, we want to create a workspace at a location, even though another workspace already exists at the same location"
>    - `Enter` on any `hop` repo ALWAYS creates a new workspace at that location (auto-uniqued via `uniqueName`, e.g. `hexokit` → `hexokit-2`), never hijacking creation into navigation; existing workspaces at that path show an informational `N open` badge + optional `Jump ↗` / `⇧Enter` shortcut.
> 5. "ok, let Cmd D be then. Let proceed."
>    - Keep `⌘D` (`split-new-tab`) untouched.

## Why

1. **Workspace creation lacked project awareness**: Unlike `⌘T` / `⌘D` (which inherit the current tab's folder and launch zero-form), creating a new Workspace (`-L <server>`) requires knowing which project/repo folder to open. `NewSheet` only knows `Current`, `Worktrees` (of the current repo), and `Open elsewhere` (already-running tmux tabs) — opening any other repo on disk requires typing its path manually.
2. **Wrapping `hop` (Constitution III) solves project discovery without inventing a registry**: `hop` already owns the user's personal repo registry (`~/.config/hop/hop.yaml`, dotfiles-synced across machines). `hop ls --json` returns `{name, path, url, group}` in ~3 ms, `hop add -r <dir>` scans a directory tree to build `hop.yaml`, and `hop clone <name>` clones a registered-but-uncloned repo into its canonical path on fresh/remote hosts.
3. **Completing the gamified creation triad (`⌘T` · `⌘D` · `⌘N`) + Win/Linux parity**:
   - Quick-tapping `⌘N` (< 180 ms) opens `NewSheet` at Workspace level (now enriched with fuzzy-searchable `hop` repos and a 1-click scan prompt if unconfigured) — non-destructive, zero stray tmux servers on accidental tap.
   - Holding `⌘N` (180–700 ms) displays a dashed spatial highlight on the sidebar workspace rail with the `rAF` circular radial clock sweep (`◫`), latching open the two-pane **Design 2** launcher at 700 ms (`★ Containers` + `hop` groups on the left, repos/actions on the right, `/` search, `Tab` cycling `Shell / Agent / Operator` boot mode, dynamic sidebar spatial highlight, and `1–9` quick launch).
   - Unifying Windows/Linux `⇧Ctrl+N` onto this same global `⌘N` launcher gives Win/Linux users a workspace creation chord (previously `create-server` was unbound on Win/Linux while `⇧Ctrl+N` opened `SessionNamePrompt`, and `New Group` stays inside the launcher + palette + `+ Group`).

## What Changes

### 1. Backend: Thin `internal/hop` Wrapper & HTTP Endpoints

Follow Constitution I (`exec.CommandContext` with explicit argv slices and timeouts, zero shell strings), Constitution II (stateless live reads from `hop` / disk, no database or authoritative cache), Constitution III (never parse `hop.yaml` directly — always wrap `hop` CLI), and Constitution IX (`GET` for reads, `POST` for mutations).

#### 1a. `app/backend/internal/hop` (new package)
Define a closed-set `Status` type per `fab/project/code-quality.md` (`StatusMissing = "missing"`, `StatusUnconfigured = "unconfigured"`, `StatusReady = "ready"`, plus `ParseStatus` if needed) and `Repo` / `ListResult` / `ScanResult` / `CloneResult` structs:
- **`Status` & `List(ctx)`**:
  1. Look up `hop` on `PATH` via `exec.LookPath("hop")` (injectable seam for tests). If absent → return `ListResult{Status: StatusMissing, Repos: []Repo{}}` (never an error).
  2. Run `hop config where` (5 s timeout) to capture `configPath` (best-effort; empty on failure).
  3. Run `hop ls --json` (5 s timeout).
     - If `hop ls --json` exits non-zero and stderr indicates missing `hop.yaml` (e.g. contains `no hop.yaml found`) → return `ListResult{Status: StatusUnconfigured, ConfigPath: configPath, Repos: []Repo{}}`.
     - If it succeeds and parses an empty JSON array `[]` → return `ListResult{Status: StatusUnconfigured, ConfigPath: configPath, Repos: []Repo{}}`.
     - Otherwise, for each repo `{Name, Path, URL, Group}`, check `cloned` in Go via `os.Stat(filepath.Join(repo.Path, ".git"))` (<1 ms total, avoiding per-repo `wt list` overhead) and return `ListResult{Status: StatusReady, ConfigPath: configPath, Repos: repos}`.
- **`Scan(ctx, dir, depth)`**:
  - Validate `dir` (expand leading `~`, resolve clean path, verify `os.Stat` says it is an existing directory; reject empty or non-directory with a validation error before running `hop`).
  - Default `depth = 3`; reject `depth < 1 || depth > 5` as validation error.
  - Run `hop add -r --depth <depth> <resolvedDir>` (30 s timeout) using explicit argv slice `[]string{"add", "-r", "--depth", strconv.Itoa(depth), resolvedDir}` (no `--` needed since `resolvedDir` is validated absolute; or validate non-leading-`-` / use `filepath.Abs` so it always starts with `/`).
  - Re-run `List(ctx)` and return `ScanResult{ListResult, Message}` (with stdout/stderr summary).
- **`Add(ctx, dir, group)`**:
  - Validate `dir` resolves to an existing directory (absolute path). Validate optional `group` against `^[a-z][a-z0-9_-]*$` when non-empty.
  - Run `hop add [-g <group>] <resolvedDir>` (10 s timeout), then return refreshed `List(ctx)`.
- **`Clone(ctx, name)`**:
  - First call `List(ctx)` and verify `name` matches an **exact** `Repo.Name` in `hop.yaml` (reject unknown names or empty strings with `ErrRepoNotFound` / `400` before invoking `hop clone`, preventing arbitrary URL/flag injection — Constitution I).
  - Run `hop clone <name>` (5 min timeout, context-bound) with explicit argv `[]string{"clone", name}`.
  - Return the matched repo with refreshed `Cloned: true` (re-checked via `os.Stat`).

#### 1b. HTTP API Endpoints (`app/backend/api/hop.go`, wired in `app/backend/api/router.go`)
Add `HopOps` interface on `Server` (same testable seam as `TmuxOps`) and register four routes:
- **`GET /api/hop/repos`**: returns `200 {"status": "missing"|"unconfigured"|"ready", "configPath"?: string, "repos": [{"name","path","url","group","cloned"}]}`. Always returns `200` for `missing` / `unconfigured` (normal states, like `/api/worktrees`); `500` only on unexpected execution failure.
- **`POST /api/hop/scan`**: body `{"dir": "~/code", "depth"?: 3}`. Validates `dir` (default `"~/code"` if omitted/empty? Require non-empty or default `"~/code"` — default `"~/code"` when omitted is ergonomic, validate directory exists → `400` if missing/invalid, `400` if `hop` missing). Returns `200 {"status","configPath","repos","output"}`.
- **`POST /api/hop/add`**: body `{"dir": "<path>", "group"?: "<group>"}`. Validates `dir` exists and optional `group` matches schema → `400` on invalid input. Returns `200 {"status","configPath","repos","output"}`.
- **`POST /api/hop/clone`**: body `{"name": "<repo-name>"}`. Validates `name` exists in `hop ls --json` → `400` if empty/unknown/not found. Returns `200 {"ok": true, "repo": {...}}`.

#### 1c. Additive `"dir"` Option on `POST /api/operator/start` (`app/backend/api/operator_start.go`)
- Extend `parseOperatorStartBody` to accept an optional `"dir": string` field alongside `"window": string`.
- When `body.Window == ""` and `body.Dir != ""`, validate `body.Dir` through `resolveWorkingDir` (`400` on invalid/non-existent path) and pass `--dir <resolvedDir>` to `rk operator -L <server> --dir <dir> --json`.
- Preserves existing `"window"` precedence and behavior identically; enables creating a brand-new Workspace + Operator (`BootMode = "operator"`) without racing `FetchSessions` for the initial window ID.

#### 1d. `xk doctor` Diagnostic Row (`app/backend/cmd/xk/doctor.go`)
- Add a verdict-neutral / optional-tool check row for `hop` (same style as optional toolkit tools):
  - `hop` missing → `ok` / info: `hop: not installed (optional — repo launcher)`
  - `hop` unconfigured → `warn` (or info): `hop: not configured — run 'hop add -r ~/code' to register repos`
  - `hop` ready → `ok`: `hop: ready (<N> repos in <configPath>)`

### 2. Frontend: API Client, Pure `workspace-launcher` Model & Keybinding Update

#### 2a. API Client (`app/frontend/src/api/client.ts`)
Add typed functions & types:
- `HopStatus = "missing" | "unconfigured" | "ready"`
- `HopRepo = { name: string; path: string; url: string; group: string; cloned: boolean }`
- `HopReposResponse = { status: HopStatus; configPath?: string; repos: HopRepo[] }`
- `getHopRepos(): Promise<HopReposResponse>` (with safe fallback `{ status: "missing", repos: [] }` on 404/older backends)
- `scanHopRepos(dir: string, depth?: number): Promise<HopReposResponse & { output?: string }>`
- `addHopRepo(dir: string, group?: string): Promise<HopReposResponse & { output?: string }>`
- `cloneHopRepo(name: string): Promise<{ ok: boolean; repo: HopRepo }>`
- Extend `startOperator(server, opts?: { window?: string; dir?: string })` (keeping backwards compatibility if an existing caller passes a string `windowId` or options object — inspect current signature in `client.ts` and preserve callers).

#### 2b. Keyboard Shortcut Unification (`app/frontend/src/lib/keybindings.ts`)
- Keep **`⌘D` (`split-new-tab`)** and **`⌘T` (`create-window`)** completely untouched.
- Update `create-server` ("New workspace"):
  - Change base `code` from `""` → `"KeyN"`, `tier: "shifted"`, `macCode: "KeyN"`, `macTier: "cmd"`, `scope: "global"`, `ignoreInputs: true`, description: `"workspace & hop repo launcher (hold for options)"`.
  - On macOS shell: stays **`⌘N`** (browser-reserved on macOS browser, unchanged).
  - On Win/Linux shell: becomes **`⇧Ctrl+N`** (browser-reserved on Win/Linux browser, matching existing `KeyN` shifted claim).
- Update `create-session` ("New group"):
  - On macOS shell: stays **`⌥⌘T`** (`macCode: "KeyT"`, `macTier: "optcmd"`).
  - On Win/Linux: move base `code` from `"KeyN"` → `""` (palette-only + inside the `⌘N` / `⇧Ctrl+N` Containers launcher as key `1` + `+ Group` button) so zero conflicts exist (`findConflicts` stays empty on all platform/host combinations!).
- Update `keybindings.test.ts` and any tests referencing `create-session` / `create-server` Win/Linux default codes.

#### 2c. Pure Model (`app/frontend/src/lib/workspace-launcher.ts` + `workspace-launcher.test.ts`)
Pure, DOM-free module mirroring `lib/tab-launcher.ts`:
- Reuses `TAB_LAUNCHER_TAP_GRACE_MS = 180` and `TAB_LAUNCHER_HOLD_MS = 700` (and `radialPiePath`) so `⌘T`, `⌘D`, and `⌘N` feel identical.
- `WorkspaceBootMode = "shell" | "agent" | "operator"` + `cycleBootMode(mode, delta?)`.
- Container definitions (`CONTAINERS`):
  1. `new-group` (`▤`, "New Group", instant in current workspace; disabled/hidden when no active workspace)
  2. `ws-here` (`◫`, "Blank Workspace here", creates workspace at current folder; falls back to `~` on Host route)
  3. `ws-operator` (`◎`, "Workspace + Operator", creates workspace at current folder and starts Operator)
  4. `new-app-win` (`❐`, "New App Window", duplicates Electron desktop window; only enabled when `canNewShellWindow()`)
  5. `open-sheet` (`▱`, "New Workspace at folder…", opens `NewSheet` at workspace level)
- `hop` group derivation (`deriveHopGroups(repos)`): preserves YAML order of groups as returned by `hop ls --json`, with per-group counts; `initialRailKey(hopStatus, repos, currentPath)` pre-selects the `hop` group containing `currentPath` (matching repo path or worktree prefix) when `hopStatus === "ready"`, else first group, else `"__setup"` when `unconfigured`, else `"__containers"` when `missing`.
- Open-workspace matching (`openWorkspacesByPath(sessionsByServer, servers)`): normalizes paths (`normalizeFolder` / tilde-expanded comparison) to map each repo path → list of live workspace names currently running in that repo (or its `.worktrees/*` siblings).
- Auto-unique naming: reuses `deriveSheetName("workspace", repo.path, existingServerNames)` / `uniqueName(toSafeServerName(repo.name), existingServerNames)` so creating a workspace at an already-open repo path produces `hexokit-2`, `hexokit-3`, etc.
- Filter & keyboard navigation helpers (`filterLauncherItems(railKey, filter, repos, containers, hopStatus)`).

### 3. Frontend: `WorkspaceLauncherOverlay` (Hold `⌘N`) & `hop`-Powered `NewSheet` (Tap `⌘N`)

#### 3a. `WorkspaceLauncherOverlay` (`app/frontend/src/components/workspace-launcher-overlay.tsx`, mounted globally in `AppLayout` in `app.tsx`)
Because `create-server` (`⌘N` / `⇧Ctrl+N`) is global (works on Host, Workspace, Terminal, and Board routes), mount `WorkspaceLauncherOverlay` at `AppLayout` alongside `NewSheetHost`, driven by `useKeybindingDispatch`'s `holdHandlers` for `"create-server"` (skipping when any modal/palette/sheet is open):
- **Phase 0 (`arming`, `0–180 ms`)**: Renders nothing. Releasing opens `NewSheet` at `workspace` level immediately (zero dial flash).
- **Phase 1 (`holding`, `180–700 ms`)**:
  - Subtle backdrop scrim (`pointer-events: none` during hold) + dashed accent-green **spatial target highlight** anchored over the **sidebar workspace rail** (when sidebar is visible) or centered frame inset (when sidebar is closed / Host route) with `◫` radial clock pie & ring (`0% → 100%` over 520 ms), caption `"Release → New Workspace sheet"` / `"Hold · ↓ launcher · Esc cancel · N%"`.
  - Releasing early opens `NewSheet`; pressing `↓`/`→` fast-forwards to `bloomed`; `Esc` cancels cleanly.
- **Phase 2 (`bloomed`, latched at `700 ms`) — Design 2**:
  - Registers `useOccludes("modal")` while `holding` or `bloomed` so native Electron web guests hide cleanly beneath it.
  - **Header**: `New Workspace & Containers` + `hop · N repos` badge (when ready) + clickable **`Tab` Boot Mode pill** (`Shell / Agent / Operator`).
  - **Filter bar** (when `hopStatus !== "missing"`): `/` search input filtering across all `hop` repos (matching name, group, or path) and containers live.
  - **Two-pane body** (collapses cleanly to single-pane Containers when `hopStatus === "missing"`):
    - **Left rail**: `★ Containers` + separator + either each `hop` group (`◫ sahil87 (14)`, `◫ wvrdz (4)`, …) when `ready`, or `⚡ Setup hop (scan)` when `unconfigured`.
    - **Right pane**:
      - For `★ Containers`: the container rows (quick keys `1–5`).
      - For `⚡ Setup hop` (`unconfigured`): the **direct 1-click Scan card** with editable folder input defaulting to `~/code` + `[Scan with hop]` button calling `POST /api/hop/scan` and transitioning live into `ready` on completion!
      - For a `hop` group (or active search results): repo rows showing name, `~`-abbreviated path, group badge (when filtering across groups), and status:
        - **Already-open repo** (`N open`): shows informational `N open` badge + `→ <uniqueName>` target + secondary `Jump ↗` button (`⇧Enter` jumps to the existing workspace via `resolveServerLandingWindow`).
        - **Cloned repo**: shows `+ <bootMode>`.
        - **Uncloned repo (`cloned: false`)**: shows amber `not cloned · clone` pill.
  - **Always-create semantics on `Enter` / row click**:
    - Clicking a repo row or pressing `Enter` **always creates a new Workspace** at `repo.path` named `uniqueName(toSafeServerName(repo.name), liveServerNames)` (cloning first via `POST /api/hop/clone` with a progress toast if `!repo.cloned`), then boots according to the selected `bootMode`:
      - `shell`: `createWorkspace(name, path)` → navigates to `/$server` (standard `useCreateWorkspace` flow).
      - `agent`: `createWorkspace(name, path)` → waits for `{group}` → `spawnRiff(name, { session: group, where: "checkout", kind: "agent" })` → navigates to spawned window (falls back to `/$server` with toast if riff fails).
      - `operator`: `createWorkspace(name, path)` → `startOperator(name, { dir: path })` → navigates to `/$server` (or operator window).
    - `⇧Enter` (or clicking the secondary `Jump ↗` button) on an already-open repo jumps to its existing workspace.
  - **Dynamic spatial highlight**: While `bloomed`, updates the background dashed highlight badge (`+ Workspace: hexokit-2 (Shell)`, `New Group in hexokit`, `Duplicate App Window`, etc.) as selection changes.
  - **Keyboard map**: `↑`/`↓` walk right-pane items, `←`/`→` cycle left-rail categories (when filter input is empty/unfocused, or `Ctrl+P`/`Ctrl+N` etc.), `Tab` cycles `Shell / Agent / Operator`, `Enter` executes, `⇧Enter` jumps if open, `1–9` quick-launch when filter input is not focused, `Esc` clears active filter first then dismisses and restores focus.
  - **Reduced motion**: zeroes scale/entrance animations under `prefers-reduced-motion: reduce`.

#### 3b. `hop`-Powered `NewSheet` (`app/frontend/src/components/new-sheet.tsx` & `new-sheet-host.tsx` & `lib/new-sheet.ts`)
- Fetch `getHopRepos()` when `NewSheet` opens (non-blocking, ~4 ms on local daemon).
- When `hopStatus === "ready"`:
  - Add a **`Repos (hop)`** section to `buildFolderSections` (deduped against `Current`/`Worktrees`/`Open elsewhere` or showing `hop` metadata — keep `Current` & `Worktrees` first, then `Open elsewhere`, then `Repos (hop)` with group pill, `N open` badge, and `not cloned` pill).
  - As the user types in the folder input, match `hop` repos by name/group/path alongside filesystem directory suggestions so typing `fab` immediately surfaces `fab-kit` (`~/code/sahil87/fab-kit`)!
  - Picking an uncloned `hop` repo runs `cloneHopRepo(repo.name)` before creating the workspace/group/tab.
  - Picking a cloned `hop` repo that already has an open workspace still derives `uniqueName` (e.g. `hexokit-2`) cleanly — never blocks creation at an existing repo path.
- When `hopStatus === "unconfigured"`:
  - Render a compact, dismissible inline **1-click Scan banner** inside `NewSheet` (`No hop.yaml — scan ~/code to list all repos`, editable path input defaulting to `~/code` + `[Scan with hop]` button) that runs `scanHopRepos(dir)` and populates the `Repos (hop)` section live without closing the sheet.
- When `hopStatus === "missing"`: render zero `hop` UI (byte-identical to today).

#### 3c. Spillover Surfaces: Host Overview (`/`) & Command Palette (`Cmd+K`)
- **Host Overview (`app/frontend/src/components/host-overview-page.tsx`)**:
  - Fetch `getHopRepos()` on mount.
  - When `hopStatus === "ready"`: render a collapsible/compact **`REPOS (HOP)`** section below Workspaces (grouped or filterable, showing `N open` badge, `+ New` button to create a workspace at that repo — auto-uniqued — or `Clone & new` for uncloned repos).
  - When `hopStatus === "unconfigured"`: render a compact 1-click **"Scan repos with `hop`"** onboarding card (`~/code` input + `[Scan with hop]` button) so fresh/remote hosts can populate `hop.yaml` in one click.
  - When `hopStatus === "missing"`: omit the section completely.
- **Command Palette (`app/frontend/src/hooks/use-global-palette-actions.ts` & `app/frontend/src/app.tsx`)** — Constitution V parity:
  - `Workspace: New Launcher` (`id: "workspace-launcher-open"`) — opens the bloomed Design 2 `⌘N` launcher directly (browser/keyboard fallback since macOS browsers reserve `⌘N`).
  - `Hop: Open Repo…` (`id: "hop-open-repo"`) — lazy `subList` over `getHopRepos()` (when `hop` is ready) letting the user pick any repo to create a workspace (or clone+create).
  - `Hop: Scan Repos…` (`id: "hop-scan-repos"`) — triggers 1-click scan on `~/code` (or opens launcher on Setup tab) when `hop` is installed (`ready` or `unconfigured`).
  - `Hop: Add Current Repo` (`id: "hop-add-current-repo"`) — registered on terminal route when `hop` is installed (`ready` or `unconfigured`) and the current tab's `gitRoot` is not yet registered in `hop.yaml`; calls `POST /api/hop/add`.

### 4. Documentation & Design Study

- `docs/wiki/cmd-n-hop-launcher-studies.html` (already created in this session) serves as the interactive design authority — index it in `docs/specs/index.md` under `## Wiki`.

## Affected Memory

- `hexokit/api-and-sockets`: (modify) Document `GET /api/hop/repos`, `POST /api/hop/scan`, `POST /api/hop/add`, `POST /api/hop/clone`, and optional `dir` on `POST /api/operator/start`.
- `hexokit/architecture/backend-packages`: (modify) Document `app/backend/internal/hop` package (`List`, `Scan`, `Add`, `Clone`, closed-set `Status`).
- `hexokit/ui/keyboard-and-palette`: (modify) Document `create-server` (`⌘N` / `⇧Ctrl+N`) hold-capable global dispatch, Win/Linux `create-session` move to palette/launcher, `Workspace: New Launcher`, and `Hop:` palette actions.
- `hexokit/ui/dialogs-and-state`: (modify) Document `WorkspaceLauncherOverlay` (tap-vs-hold Design 2 launcher with `hop` groups, boot mode toggle, always-create `uniqueName` semantics, and 1-click scan) and `hop`-enriched `NewSheet`.
- `hexokit/ui/routes-and-shell`: (modify) Document Host Overview `REPOS (HOP)` / 1-click scan onboarding section.

## Impact

- **Backend (`app/backend/`)**: `internal/hop/` (new package + tests), `api/hop.go` (new + tests), `api/operator_start.go` (+ tests), `api/router.go`, `cmd/xk/doctor.go` (+ tests).
- **Frontend (`app/frontend/src/`)**: `api/client.ts` (+ tests), `lib/keybindings.ts` (+ tests), `lib/workspace-launcher.ts` (new + tests), `lib/new-sheet.ts` (+ tests), `components/workspace-launcher-overlay.tsx` (new + tests), `components/new-sheet.tsx` & `new-sheet-host.tsx` (+ tests), `components/host-overview-page.tsx` (+ tests), `hooks/use-global-palette-actions.ts` (+ tests), `app.tsx` (+ tests), Playwright E2E spec (`tests/e2e/workspace-launcher.spec.ts`), and PR-evidence demo spec (`tests/demo/workspace-launcher.demo.ts`).
- **Docs**: `docs/wiki/cmd-n-hop-launcher-studies.html`, `docs/specs/index.md`.

## Open Questions

None — all interaction, onboarding, always-create, shortcut, and backend wrapping decisions were resolved in discussion and validated against the interactive design study.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Tap `⌘N` (< 180 ms) opens `hop`-powered `NewSheet` (Workspace); Hold `⌘N` (180–700 ms → 700 ms) opens the Design 2 launcher | Explicitly chosen by user ("1. first option 2. Design 2") and validated live in `docs/wiki/cmd-n-hop-launcher-studies.html` | S:100 R:95 A:95 D:100 |
| 2 | Certain | When `hop.yaml` is missing or empty, offer a direct 1-click scan (`hop add -r <dir>`, editable path defaulting to `~/code`, no mandatory preview gate) | Explicitly chosen by user ("3. Offer a direct 1-click scan") | S:100 R:95 A:95 D:100 |
| 3 | Certain | Selecting any `hop` repo with `Enter` / click ALWAYS creates a new workspace at that location (auto-uniqued via `uniqueName`, e.g. `hexokit-2`); existing workspaces show an informational `N open` badge + optional `Jump ↗` / `⇧Enter` | Explicitly requested by user ("Many times, we want to create a workspace at a location, even though another workspace already exists at the same location") and confirmed on the refreshed study | S:100 R:95 A:95 D:100 |
| 4 | Certain | Keep `⌘D` (`split-new-tab`) unchanged | Explicitly confirmed by user ("ok, let Cmd D be then. Let proceed.") | S:100 R:100 A:100 D:100 |
| 5 | Certain | Wrap `hop` CLI via `exec.CommandContext` argv slices (`hop ls --json`, `hop add -r`, `hop add`, `hop clone`, `hop config where`); never parse `hop.yaml` in Go; derive `cloned` via `os.Stat(.git)` | Constitution I & III; verified `hop ls --json` takes ~3 ms vs `149 ms` for `--trees` and `hop` hardcodes `$HOME/.config/hop/hop.yaml` | S:95 R:90 A:100 D:95 |
| 6 | Confident | Unify Win/Linux `⇧Ctrl+N` onto `create-server` (moving Win/Linux `create-session` to palette + launcher key `1` + `+ Group` button) | Eliminates the Win/Linux gap where `create-server` had no chord at all, keeps `findConflicts` empty on all platforms, and makes `New Group` 1 keystroke away inside the launcher | S:80 R:90 A:90 D:85 |
| 7 | Confident | Add optional `"dir"` body field to `POST /api/operator/start` (validated via `resolveWorkingDir`) to support `Workspace + Operator` boot mode cleanly | Avoids racing `FetchSessions` for a newly created server's initial window ID while preserving `"window"` precedence and Constitution I validation | S:85 R:95 A:95 D:90 |
| 8 | Confident | When `hop` is not installed on `PATH`, degrade silently (`NewSheet` and Host Overview show zero `hop` UI; Hold `⌘N` renders a compact single-pane Containers launcher) | Constitution IV (minimal surface area) and toolkit optional-tool contract (`gig`/`wt`/`fab`) | S:85 R:95 A:95 D:95 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
