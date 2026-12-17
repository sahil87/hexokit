# Plan: ⌘N + hop Workspace Launcher v2

**Change**: 261217-fqei-cmd-n-hop-launcher-v2
**Intake**: `intake.md`

## Requirements

### Backend: `hop` Registry Wrapper & HTTP API

#### R1: Extended `hop` Registry List with Lazy Worktrees
`internal/hop.Client` SHALL support listing worktrees via `hop ls --json --trees` (15 s timeout) through `ListWithOptions(ctx, ListOptions{Trees: bool})` while keeping `List(ctx)` fast and unchanged (`hop ls --json`, 5 s timeout). `hop.Repo` SHALL carry an additive `Worktrees []Worktree` (`json:"worktrees,omitempty"`) where `Worktree` matches `hop ls --json --trees` (`Name string`, `Path string`, `Dirty bool`, `Unpushed int`). `GET /api/hop/repos` SHALL accept `?trees=1` (or `?trees=true`) to request worktrees.

- **GIVEN** `hop` is installed and `hop.yaml` has repositories with git worktrees
- **WHEN** a client requests `GET /api/hop/repos` without `trees`
- **THEN** the server invokes `hop ls --json` and returns `repos` without invoking `wt`
- **WHEN** a client requests `GET /api/hop/repos?trees=1`
- **THEN** the server invokes `hop ls --json --trees` and populates `worktrees` on each returned repo

#### R2: Re-scan with Optional Group & Dry-Run Preview
`internal/hop.Client.Scan` and `POST /api/hop/scan` SHALL accept optional `group` (validated against `^[a-z][a-z0-9_-]*$`) and `dryRun` (`bool`) alongside existing `dir` (default `"~/code"`) and `depth` (`1..5`, default `3`). When `group` is non-empty, `hop add -r` SHALL receive `-g <group>`. When `dryRun` is true, `hop add -r` SHALL receive `-p`, returning `ScanResult{ListResult, Output, DryRun: true}` without modifying `hop.yaml`.

- **GIVEN** `hop` is installed (whether `unconfigured` or already `ready`)
- **WHEN** a client posts `{"dir": "~/code", "depth": 3, "group": "work", "dryRun": true}` to `POST /api/hop/scan`
- **THEN** the backend runs `hop add -r --depth 3 -g work -p <absDir>` via explicit argv and returns `200` with `dryRun: true` and the preview text in `output`
- **WHEN** `group` contains invalid characters (e.g. `"../bad"` or `"-flag"`)
- **THEN** the backend rejects the request with `400` without spawning `hop`

#### R3: Ad-Hoc Git URL Clone & Registry Removal
`internal/hop.Client.Clone` / `POST /api/hop/clone` SHALL remain backwards-compatible with `{"name": "<registered-name>"}` and SHALL additionally accept `{"url": "<git-url>", "group"?: "<group>", "overrideName"?: "<name>"}` (mutually exclusive with `name`). Ad-hoc URLs MUST be strictly validated (`https://`, `http://`, `ssh://`, or SCP-style `git@host:owner/repo[.git]`; no leading `-`, whitespace, control chars, `file://`, or `ext::`) and invoked via `hop clone <url> [--group <g>] [--name <n>] --no-cd` (5 m timeout), returning the newly registered `Repo`. `internal/hop.Client.Remove` and `POST /api/hop/rm` (`{"name": "<repo-name>"}`) SHALL confirm `name` matches an exact entry in `hop ls --json` before invoking `hop rm <name> --yes` (10 s timeout) and returning the refreshed `ListResult`.

- **GIVEN** a valid ad-hoc git URL such as `git@github.com:sahil87/nova-cli.git` and optional `group: "sahil87"`
- **WHEN** a client posts `{"url": "git@github.com:sahil87/nova-cli.git", "group": "sahil87"}` to `POST /api/hop/clone`
- **THEN** the backend validates the URL and group, runs `hop clone <url> --group sahil87 --no-cd` with explicit argv, and returns `200 {"ok": true, "repo": {...}}`
- **GIVEN** an unsafe URL (e.g. `--upload-pack=sh`, `file:///etc/passwd`, `ext::sh -c id`)
- **WHEN** posted to `POST /api/hop/clone`
- **THEN** the backend rejects it with `400` before invoking `hop`
- **GIVEN** a registered repo name `"outbox"`
- **WHEN** a client posts `{"name": "outbox"}` to `POST /api/hop/rm`
- **THEN** the backend runs `hop rm outbox --yes` and returns the refreshed `ListResult` without `"outbox"`

#### R4: Terminal-First Clone Workspace Creation (`C1`)
The backend SHALL expose `POST /api/hop/clone-workspace` accepting `{"server": "<workspace-name>", "name"?: "<repo-name>", "url"?: "<git-url>", "group"?: "<group>", "bootMode"?: "shell"|"agent"}`. It SHALL validate `server` (rejecting invalid names, `rk-daemon`, and existing live servers with `409`), validate either an exact registered `name` or a valid ad-hoc `url` (+ optional `group`), create the tmux workspace server immediately via `internal/tmux.CreateSessionWithCommandID` using explicit argv tokens (NEVER interpolating dynamic user input into a shell string — Constitution I), run `hop clone` visibly in the initial pane so `git clone --progress` and interactive SSH host-key / passphrase prompts work natively, `cd` into the cloned repo directory on exit 0 (launching the agent when `bootMode == "agent"` or exec'ing the user's interactive shell), and keep an interactive shell open on failure or `Ctrl+C`. It SHALL return `{"ok": true, "group": "<group>", "windowId": "@N"}` matching `POST /api/servers`.

- **GIVEN** an uncloned registered repo `"outbox"` or a valid ad-hoc URL
- **WHEN** the user launches it from `⌘N` (or `POST /api/hop/clone-workspace`)
- **THEN** a new tmux workspace is created immediately and returns `windowId` without waiting for `git clone` to finish
- **AND** the initial tmux pane executes `hop clone` visibly via positional argv parameters, supports interactive SSH prompts and `Ctrl+C`, and lands in the cloned repo directory on exit 0 (or stays open in an interactive shell on error)

### Frontend: `⌘N` Tactile Hold Dial, Measured Overlay & Controls

#### R5: Restore 700ms Tactile Hold Dial (`H2`) on `⌘N`
`app/frontend/src/app.tsx` SHALL bind `"create-server"` in `useKeybindingDispatch`'s `holdHandlers` map on desktop (mobile continues opening `NewSheet` directly):
- Releasing during `arming` (`0–180 ms`) or `holding` (`180–700 ms`) opens `NewSheet` at Workspace level (`level: "workspace"`).
- Holding past `180 ms` renders the radial SVG pie + ring inside the measured sidebar highlight; pressing `ArrowDown` or `ArrowRight` mid-hold fast-blooms immediately; `Escape` cancels cleanly.
- Holding to `700 ms` latches into `bloomed` mode (the two-pane `⌘N + hop` launcher).
- Palette (`Workspace: New Launcher`), Host `+ Workspace`, and `+ New ▾ → Workspaces & repos…` continue opening bloomed directly.

- **GIVEN** a desktop user on any non-modal route
- **WHEN** the user taps `⌘N` (or `⇧Ctrl+N`) and releases within 180 ms
- **THEN** `NewSheet` opens at Workspace level with zero dial flash
- **WHEN** the user holds `⌘N` past 180 ms and releases at 400 ms
- **THEN** the radial hold dial displays inside the sidebar highlight and releasing opens `NewSheet`
- **WHEN** the user holds `⌘N` for 700 ms (or presses `↓`/`→` mid-hold)
- **THEN** `WorkspaceLauncherOverlay` latches in `bloomed` state

#### R6: Live Measured Sidebar Spatial Overlay
`WorkspaceLauncherOverlay` SHALL replace hardcoded `left-2 top-[70px] bottom-7 w-[220px]` with live DOM measurement via `getBoundingClientRect()` (re-measured on `window` resize while `holding` or `bloomed`):
- Workspace / repo / hold highlight: matches `document.querySelector('aside[aria-label="Sidebar"]')` when `sidebarOpen` and present, falling back to `inset-4`.
- `New Group` container item: highlights the active workspace section inside the sidebar when resolvable (`[data-workspace-section]` or active server header container), falling back to the `<aside>` rect.
- `New App Window` container item: highlights the full viewport (`inset-2`).
- The spatial badge pill SHALL anchor as a floating top-edge cap (`-top-2.5 left-1/2 -translate-x-1/2`, clamped inside viewport) so it never covers `Conductors / Operators` or sidebar row text.

- **GIVEN** a user whose desktop sidebar is resized to 290 px (with or without a notice strip or expanded status bar)
- **WHEN** `WorkspaceLauncherOverlay` enters `holding` or `bloomed` phase
- **THEN** `[data-testid="workspace-launcher-target-zone"]` matches the `<aside aria-label="Sidebar">` bounding box's `left`, `top`, `width`, and `height`
- **AND** `[data-testid="workspace-launcher-spatial-badge"]` sits cleanly on the top edge without overlapping `Conductors / Operators`

#### R7: Simplify Repo Boot Modes to `Shell / Agent`
`WorkspaceLauncherOverlay`'s `Tab` boot-mode toggle and `WORKSPACE_BOOT_MODES` (or `LAUNCHER_BOOT_MODES`) SHALL cycle strictly between `"shell"` and `"agent"`, removing `"operator"` from the header toggle (`[Tab Shell / Agent]`). `Workspace + Operator` in `★ Containers` and `useCreateWorkspace`'s `"operator"` mode SHALL remain intact for dedicated operator workspace creation.

- **GIVEN** `WorkspaceLauncherOverlay` is bloomed
- **WHEN** the user presses `Tab` (or clicks the boot-mode toggle)
- **THEN** `data-boot-mode` alternates strictly between `"shell"` and `"agent"` and never shows `"Operator"` in the header pill

#### R8: Pure `1–9` Quick-Launch (`/` to Focus Filter) & Row Diet
When `WorkspaceLauncherOverlay` blooms, focus SHALL land on the dialog container (`dialogRef`) rather than auto-focusing the filter `<input>`:
- Bare keys `1`–`9` (when focus is not inside a text input/select) immediately execute items `0`–`8` (`Shift+1..9` jumps if open).
- Pressing `/` (outside an input) focuses the filter `<input>`; `Escape` inside the filter clears a non-empty query, or blurs back to the dialog if empty (a second `Escape` dismisses the modal).
- `↑`/`↓` pick items, `←`/`→` switch rail groups (when not editing a non-empty input), `Tab` toggles `Shell / Agent`, `Enter` launches, and `Shift+Enter` jumps if open.
- **Row diet**:
  - Open repo rows omit the redundant `→ {nextName}` pill (retaining `{N} open` + `Jump ↗` + keycap; target name remains in the spatial highlight cap pill).
  - Uncloned repo rows display `{repo.url} → {displayPath}` (when `repo.url` is present) and a `clone in pane ↵` badge.
  - When browsing a `hop` group with an empty filter, render status filter chips (`All (N)` · `Open (N)` · `Not cloned (N)`).

- **GIVEN** `WorkspaceLauncherOverlay` just bloomed on a group with 5 repos
- **WHEN** the user presses `2` without focusing the filter input
- **THEN** the second repo launches immediately
- **WHEN** the user presses `/` and types `shll`
- **THEN** the filter input receives focus and filters across containers and all `hop` repos

### Frontend: Full `hop` Management & Clone UX (`Option A + C1 + C2`)

#### R9: Smart Filter Bar (Git URLs & Local Paths) + `+ Add / URL` Header Drawer
The `⌘N` filter bar SHALL classify typed input (`detectLauncherQueryKind` in `lib/workspace-launcher.ts`):
- **Git URL** (`https://…`, `http://…`, `ssh://…`, or `git@host:owner/repo[.git]`): renders a highlighted top action row **`⇣ Clone & register <name> via hop`** (defaulting group to the active hop group or `"default"`) launching C1 Terminal-First Clone (`POST /api/hop/clone-workspace`).
- **Local path** (`~/…`, `/…`, `./…`): fetches directory suggestions via `useDirectorySuggestions` (`/api/fs/dirs`) and renders two top action rows — **`+ Add to hop & open workspace`** (`addHopRepo(path, group)` + `onCreateWorkspace`) and **`◫ Open workspace at <path> (don't register)`** — followed by matching directory suggestion rows.
- A discoverable **`+ Add / URL`** button in the `⌘N` header (visible whenever `hop` is `ready` or `unconfigured`) SHALL toggle a compact inline drawer with `Clone Git URL` | `Register Local Dir` tabs and a group selector.

- **GIVEN** `WorkspaceLauncherOverlay` is bloomed with `hop` ready
- **WHEN** the user pastes `git@github.com:acme/rocket.git` into the filter bar and presses `Enter`
- **THEN** it launches C1 Terminal-First Clone for `rocket` via `POST /api/hop/clone-workspace` with `url` and active group
- **WHEN** the user types `~/scratch/demo` into the filter bar
- **THEN** both `Add to hop & open workspace` and `Open workspace at ~/scratch/demo (don't register)` appear above directory suggestions

#### R10: Always-Available `↻ Scan` with Dry-Run Preview (`-p`) & Group (`-g`)
Whenever `hop` is installed (`status === "ready"` or `"unconfigured"`):
- `WorkspaceLauncherOverlay` header SHALL render a **`↻ Scan`** toggle button opening an inline scan drawer with directory input (default `~/code`), optional group selector/input (`-g`), depth selector (`1–5`, default `3`), **`Preview (-p)`** button (calling `scanHopRepos(dir, { depth, group, dryRun: true })` and displaying output with an inline `"Apply now"` button), and **`Scan & Register`** button.
- `HostOverviewPage`'s `REPOS (HOP)` header SHALL also render a compact **`↻ Scan`** button when `hopData.status === "ready"` toggling an inline scan bar.
- Command Palette's `Hop: Scan Repos…` action SHALL open `WorkspaceLauncherOverlay` directly with the scan drawer expanded (`requestWorkspaceLauncher` supporting an optional `{ openDrawer: "scan" }` option) whether `hop` is `ready` or `unconfigured`.

- **GIVEN** `hop` is already configured (`status === "ready"`) with 23 repos
- **WHEN** the user opens `⌘N` and clicks `↻ Scan`, enters `~/work`, and clicks `Preview (-p)`
- **THEN** `POST /api/hop/scan` runs with `dryRun: true` and shows the preview output inside the drawer without modifying `hop.yaml`
- **WHEN** the user clicks `Apply now` (or `Scan & Register`)
- **THEN** `POST /api/hop/scan` runs with `dryRun: false`, refreshes `hopData.repos` live, and updates the rail counts

#### R11: Lazy Worktrees (`⑂ N`), Inline Registry Remove (`×`), and Batch `Clone all missing` (`C2`)
- **Lazy worktrees**: After `WorkspaceLauncherOverlay` blooms with `hop` `ready`, fetch `getHopRepos({ trees: true })` asynchronously in the background (never blocking initial render, guarded by generation counter). Cloned repos with >1 worktree render a `⑂ {count}` chip; clicking it expands `<repo>/<wt>` sub-rows that create a workspace directly at that worktree's path in the active `Shell / Agent` boot mode.
- **Inline remove**: Repo rows expose a subtle `×` button (stopping click propagation) that enters a two-step inline confirmation (`Confirm rm`); confirming calls `removeHopRepo(repo.name)` (`POST /api/hop/rm`) and updates `hopData.repos` in place without closing the modal or deleting files on disk.
- **Batch `Clone all missing (N)` (`C2`)**: When ≥1 uncloned repo exists in `hopData.repos`, render a `⇣ Clone all missing (N)` chip in the right-pane subheader. Clicking it runs sequential `POST /api/hop/clone` calls across each uncloned repo with a visible inline progress panel inside the launcher (`1/N Cloning <name>…`, per-repo `✓`/`✗` status, `Cancel` button to abort remaining repos, and a `Retry in terminal` button on any failed repo that invokes C1 Terminal-First Clone).

- **GIVEN** a cloned repo `hexokit` with 3 worktrees from lazy `GET /api/hop/repos?trees=1`
- **WHEN** the user clicks `⑂ 3` on `hexokit` and selects `hexokit/bright-lagoon`
- **THEN** a workspace is created at `~/code/sahil87/hexokit.worktrees/bright-lagoon` using the active boot mode
- **GIVEN** a repo `outbox` in the list
- **WHEN** the user clicks `×` then `Confirm rm`
- **THEN** `POST /api/hop/rm` removes `outbox` from `hop.yaml` and the row disappears from the launcher
- **GIVEN** 2 uncloned repos (`outbox`, `planner`)
- **WHEN** the user clicks `⇣ Clone all missing (2)`
- **THEN** each repo clones sequentially with live status, cancel support, and a `Retry in terminal` fallback on any clone error

### Docs & Verification

#### R12: Wiki Index Registration & PR Evidence
Register `docs/wiki/cmd-n-hop-v2-studies.html` in `docs/specs/index.md` under `## Wiki`. Cover new backend and frontend behaviors with Go tests, Vitest tests, Playwright e2e updates (including `Proves:`/`Steps:` JSDoc comments per Constitution § Test Intent Comments), and a `just demo` web recording spec under `app/frontend/tests/demo/` (Constitution § PR Evidence).

- **GIVEN** the completed `⌘N + hop v2` implementation
- **WHEN** `just lint`, `just test-backend`, `just test-frontend`, and affected `just test-e2e` / `just demo` checks run
- **THEN** all checks pass cleanly and `docs/specs/index.md` links `docs/wiki/cmd-n-hop-v2-studies.html`

### Non-Goals
- Batch git mutations (`hop <sel> pull|push|sync`) inside `⌘N` — `sync` auto-commits + rebases + pushes, which is unsafe inside a workspace launcher.
- A new backend SSE/job-streaming subsystem for `clone --all` — sequential client-driven `POST /api/hop/clone` with Cancel and `Retry in terminal` delivers C2 progress without extra daemon complexity.
- Electron desktop-shell native changes (`app/desktop/src/`) — this change is pure Go backend + React SPA.

### Design Decisions

#### Terminal-First Live Clone via Safe Argv Wrapper (`POST /api/hop/clone-workspace`)
**Decision**: Single-repo and ad-hoc URL clones from `⌘N` create the tmux workspace immediately via `POST /api/hop/clone-workspace` using `tmux.CreateSessionWithCommandID` with a constant `sh -c` script and all dynamic values passed strictly as positional argv (`$1..$N`), running `hop clone` visibly in the initial pane before `cd`ing into the cloned directory (and starting an agent when `bootMode == "agent"`).
**Why**: First-time clones on fresh machines routinely require interactive SSH host-key confirmation, key passphrases, or YubiKey touches — all of which deadlock headless `stdioexec`. Running live in tmux also streams `git clone --progress`, supports `Ctrl+C`, and survives browser refreshes and daemon restarts (Constitution I, II, VI).
**Rejected**: Headless `POST /api/hop/clone` with a toast (blind black box, deadlocks on SSH auth, loses navigation on reload) and building a new PTY/SSE proxy outside tmux (duplicates tmux's own PTY).
*Introduced by*: 261217-fqei-cmd-n-hop-launcher-v2

#### Pure `1–9` Quick-Launch with `/` Filter Focus
**Decision**: Focus the `WorkspaceLauncherOverlay` dialog container on bloom instead of auto-focusing the filter `<input>`, making bare `1–9` launch items immediately and binding `/` to focus the filter bar (`Escape` clears/blurs back to dialog before dismissing).
**Why**: Previously the filter input auto-focused while `1–9` skipped `inTextInput`, rendering the `[1]…[9]` badges broken on open. Matching vim/palette `/`-to-search keeps single-keystroke quick launch working cleanly with zero modifier gymnastics.
**Rejected**: `⌘1–9` quick-launch (collides with `⌘1–4` stateful surface tile chords in `keybindings.ts` and requires a modifier).
*Introduced by*: 261217-fqei-cmd-n-hop-launcher-v2

#### Live `<aside>` Measurement for Spatial Highlight
**Decision**: Measure `document.querySelector('aside[aria-label="Sidebar"]')?.getBoundingClientRect()` on phase entry and window resize rather than hardcoding `w-[220px] top-[70px] bottom-7`, anchoring the badge as a floating top-edge cap pill.
**Why**: The sidebar width is user-resizable (`ChromeContext.sidebarWidth`) and vertical chrome shifts with notice strips and the expandable status bar; measuring the real DOM node guarantees pixel-accurate alignment mirroring `TabLauncherOverlay`'s measured pane bounds.
**Rejected**: Hardcoded Tailwind offsets or `sidebarWidth`-only math (misses vertical chrome shifts and clips resized sidebars).
*Introduced by*: 261217-fqei-cmd-n-hop-launcher-v2

## Tasks

### Phase 1: Backend `hop` & tmux Primitives

- [x] T001 Extend `app/backend/internal/hop/hop.go` with `Worktree` struct, `ListOptions`/`ListWithOptions(ctx, opts)` (`hop ls --json --trees`), `ScanOptions` (`group`, `dryRun` `-p`), ad-hoc URL validation + `CloneURL(ctx, url, group, overrideName)` (`hop clone <url> [--group] [--name] --no-cd`), `Remove(ctx, name)` (`hop rm <name> --yes`), and exported URL/group validators; add unit tests in `app/backend/internal/hop/hop_test.go` <!-- R1, R2, R3 -->
- [x] T002 Add `CreateSessionWithCommandID(name, cwd, server string, cmdArgv []string) (string, error)` to `app/backend/internal/tmux/tmux.go` (appending `--` + explicit argv tokens to `tmux new-session`, no shell-string interpolation) and expose it on `TmuxOps` in `app/backend/api/router.go` + mock in `app/backend/api/sessions_test.go`; add unit test in `app/backend/internal/tmux/tmux_test.go` <!-- R4 -->
- [x] T003 Update `app/backend/api/hop.go` and `app/backend/api/router.go` for `GET /api/hop/repos?trees=1`, extended `POST /api/hop/scan` (`group`, `dryRun`), extended `POST /api/hop/clone` (`url`, `group`, `overrideName`), new `POST /api/hop/rm`, and new `POST /api/hop/clone-workspace` (C1 terminal-first clone via `CreateSessionWithCommandID` with positional argv script, `rk-daemon`/conflict/name validation, default workspace color assignment); add comprehensive tests in `app/backend/api/hop_test.go` <!-- R1, R2, R3, R4 --> <!-- rework: trap SIGINT in cloneWorkspaceShellScript so Ctrl+C keeps interactive shell open (A-004); use closed-set BootMode type with ParseBootMode -->

### Phase 2: Frontend Client, Pure Launcher Model & Workspace Hook

- [x] T004 [P] Extend `app/frontend/src/api/client.ts` (and `app/frontend/src/api/client.test.ts`) with `HopWorktree` type, `getHopRepos({ trees })`, extended `scanHopRepos(dir, opts)`, extended `cloneHopRepo(target)`, `removeHopRepo(name)`, and `cloneHopWorkspace(req)` <!-- R1, R2, R3, R4 -->
- [x] T005 [P] Update `app/frontend/src/lib/workspace-launcher.ts` (and `app/frontend/src/lib/workspace-launcher.test.ts`) to simplify launcher boot modes to `"shell" | "agent"` (keeping `"operator"` supported for `useCreateWorkspace` / `Workspace + Operator`), add `detectLauncherQueryKind(q)` (`empty | url | path | text`), `deriveRepoNameFromUrl(url)`, status filtering (`all | open | uncloned`), and `requestWorkspaceLauncher(opts)` supporting `{ initialRail?, openDrawer?: "scan" | "add" }` <!-- R7, R8, R9, R10 -->
- [x] T006 Update `app/frontend/src/hooks/use-create-workspace.ts` to expose/support terminal-first clone workspace launch (`cloneHopWorkspace` → optimistic ghost → `markServerPending` → `refreshServers` → direct navigate to `/$server/$window`) alongside existing `createWorkspace` <!-- R4 -->

### Phase 3: Frontend `⌘N` Overlay, Hold Restoration & Host/Palette Integration

- [x] T007 Re-wire `"create-server"` in `app/frontend/src/app.tsx` to `useKeybindingDispatch`'s `holdHandlers` (`startHold` / `releaseHold` for H2 on desktop, `NewSheet` on mobile), wire `cloneHopWorkspace` callback into `WorkspaceLauncherOverlay`, and update `app/frontend/src/hooks/use-global-palette-actions.ts` (`Hop: Scan Repos…` opening `WorkspaceLauncherOverlay` with the scan drawer expanded) and `app/frontend/src/app.test.tsx` / `use-global-palette-actions.test.tsx` <!-- R5, R10 -->
- [x] T008 Upgrade `app/frontend/src/components/workspace-launcher-overlay.tsx`: live `<aside aria-label="Sidebar">` (and active group section / `inset-2`) `getBoundingClientRect()` spatial highlight with floating top-edge cap pill and resize listener, `Shell / Agent` toggle, dialog-focused bloom with pure `1–9` + `/` filter focus + two-step `Esc`, row diet (drop `→ nextName`, show URL on uncloned rows, `All`/`Open`/`Not cloned` chips), Smart Filter Bar (git URL → C1 clone, local path → `useDirectorySuggestions` + Add-to-hop / Open-only), always-on `↻ Scan` (with `-p` preview + `-g` group + depth) and `+ Add / URL` drawers, lazy `getHopRepos({ trees: true })` worktree expand (`⑂ N`), inline two-step `×` remove (`POST /api/hop/rm`), and C2 sequential `⇣ Clone all missing (N)` progress panel with `Cancel` and `Retry in terminal` <!-- R5, R6, R7, R8, R9, R10, R11 --> <!-- rework: fix capture-phase Enter/Arrow interception in drawers/buttons/<select> (A-009/A-010), match Digit1..9 e.code for Shift+1..9 (A-008), reuse deriveNameFromPath, bump fetchGenRef on hopData mutations -->
- [x] T009 [P] Update `app/frontend/src/components/host-overview-page.tsx` (and `host-overview-page.test.tsx`) to expose an always-available `↻ Scan` button in the `REPOS (HOP)` section header when `hopData.status === "ready"` (toggling the inline scan bar with directory input + preview/scan) and route single-repo uncloned launches through C1 terminal-first clone <!-- R10, R4 -->
- [x] T010 Expand unit tests in `app/frontend/src/components/workspace-launcher-overlay.test.tsx` covering H2 hold/tap, live measured `<aside>` rect, `Shell / Agent` cycle, pure `1–9` + `/` focus, Smart Filter URL & path modes, always-on `↻ Scan` with `-p` preview, `+ Add / URL` drawer, lazy `⑂` worktrees, inline `×` remove, C1 terminal-first clone, and C2 sequential `Clone all missing` with Cancel & Retry-in-terminal <!-- R5, R6, R7, R8, R9, R10, R11 --> <!-- rework: add tests for Shift+1..9 with real shifted e.code/e.key and Enter/Arrow keys inside Scan/+Add drawers, buttons, and <select> -->

### Phase 4: E2E, Demo Evidence & Docs

- [x] T011 Update affected Playwright e2e specs in `app/frontend/tests/e2e/` (e.g. `workspace-launcher*.spec.ts`, `create-server-waiting.spec.ts`, `shortcut-registry.spec.ts`) with `Proves:`/`Steps:` JSDoc comments verifying H2 tap-vs-hold, measured sidebar overlay, pure `1–9` + `/`, always-on scan, add/rm, and C1 terminal-first clone; add `app/frontend/tests/demo/cmd-n-hop-v2.demo.ts` for PR evidence <!-- R5, R6, R7, R8, R9, R10, R11, R12 -->
- [x] T012 [P] Register `docs/wiki/cmd-n-hop-v2-studies.html` in `docs/specs/index.md` under `## Wiki`, then run verification gates (`just lint`, `just test-backend`, `cd app/frontend && npx tsc --noEmit`, `just test-frontend`, and affected `just test-e2e`) <!-- R12 -->

## Execution Order

- T001 and T002 block T003.
- T003, T004, T005, T006 block T007 and T008.
- T007, T008, T009 block T010 and T011.
- T012 runs final verification gates after all code and test tasks complete.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `GET /api/hop/repos` returns fast list without `--trees`, and `GET /api/hop/repos?trees=1` runs `hop ls --json --trees` and populates `worktrees` on each repo
- [x] A-002 R2: `POST /api/hop/scan` supports optional `group` (`-g`) and `dryRun` (`-p`), returning preview output without modifying `hop.yaml` when `dryRun: true`
- [x] A-003 R3: `POST /api/hop/clone` supports validated ad-hoc git `url` (`--group`, `--name`, `--no-cd`) alongside registered `name`, and `POST /api/hop/rm` removes exact registered repos via `hop rm <name> --yes`
- [x] A-004 R4: `POST /api/hop/clone-workspace` immediately creates a tmux workspace running `hop clone` visibly in the initial pane via explicit argv parameters, then `cd`s into the cloned repo (and starts agent in `agent` mode) on exit 0
- [x] A-005 R5: Desktop `⌘N` / `⇧Ctrl+N` uses H2 hold-handlers (tap `<180ms` or early release → `NewSheet`; hold `180–700ms` shows radial SVG dial; `≥700ms` or `↓`/`→` latches `bloomed`)
- [x] A-006 R6: Spatial highlight `[data-testid="workspace-launcher-target-zone"]` measures live `<aside aria-label="Sidebar">` (or active workspace section for `New Group`, `inset-2` for `New App Window`) and updates on resize, with a floating top-edge cap pill
- [x] A-007 R7: `WorkspaceLauncherOverlay` `Tab` boot-mode toggle cycles strictly between `Shell` and `Agent` (no `Operator` in header toggle; `Workspace + Operator` remains in `★ Containers`)
- [x] A-008 R8: Bloomed `WorkspaceLauncherOverlay` focuses the dialog so bare `1–9` executes items immediately, `/` focuses the filter input, open rows omit `→ {nextName}`, uncloned rows show remote URL, and `All`/`Open`/`Not cloned` chips filter group repos
- [x] A-009 R9: Smart Filter Bar detects git URLs (offering C1 clone & register) and local `~/…` / `/…` paths (offering directory suggestions + `Add to hop & open` / `Open only`), paired with a discoverable `+ Add / URL` header drawer
- [x] A-010 R10: `↻ Scan` (with directory, group, depth, and `-p` preview) is always available in `⌘N` header, Host Overview `REPOS (HOP)` when `ready`, and `⌘K` `Hop: Scan Repos…`
- [x] A-011 R11: Lazy `⑂ N` worktree expansion launches workspaces at worktree paths, inline two-step `×` → `Confirm rm` removes entries from `hop.yaml`, and `⇣ Clone all missing (N)` runs sequential C2 progress with `Cancel` and `Retry in terminal`
- [x] A-012 R12: `docs/wiki/cmd-n-hop-v2-studies.html` is indexed in `docs/specs/index.md` and `app/frontend/tests/demo/cmd-n-hop-v2.demo.ts` exists

### Behavioral Correctness

- [x] A-013 R5: Tapping `⌘N` no longer skips `NewSheet` to bloom directly, while palette `Workspace: New Launcher` and `+ New ▾ → Workspaces & repos…` still open bloomed directly
- [x] A-014 R8: Pressing `1`–`9` immediately after blooming `⌘N` launches the numbered item rather than typing a digit into the filter input
- [x] A-015 R4: Clicking an uncloned repo in `⌘N` navigates directly to the new workspace pane showing live `hop clone` output instead of dismissing into a blind toast

### Removal Verification

- [x] A-016 R6: Hardcoded `left-2 top-[70px] bottom-7 w-[220px]` spatial zone classes are removed from `workspace-launcher-overlay.tsx`
- [x] A-017 R7: `"Operator"` is removed from the `WorkspaceLauncherOverlay` header `Tab` boot-mode pill and `cycleBootMode` launcher cycle

### Scenario Coverage

- [x] A-018 R1, R2, R3, R4: Go unit tests in `internal/hop/hop_test.go`, `internal/tmux/tmux_test.go`, and `api/hop_test.go` exercise `--trees`, `scan -p -g`, `clone <url>`, `rm`, `clone-workspace`, and invalid-input rejections
- [x] A-019 R5, R6, R7, R8, R9, R10, R11: Vitest tests in `workspace-launcher.test.ts`, `workspace-launcher-overlay.test.tsx`, `host-overview-page.test.tsx`, and `app.test.tsx` cover all v2 launcher interactions
- [x] A-020 R5, R6, R8, R10: Updated Playwright e2e specs pass with `Proves:`/`Steps:` JSDoc comments

### Edge Cases & Error Handling

- [x] A-021 R3: Ad-hoc URL validation rejects flag-like values (`-...`), `file://`, `ext::`, whitespace, and control characters with `400`
- [x] A-022 R4: `POST /api/hop/clone-workspace` rejects `rk-daemon` (`400`), invalid server names (`400`), duplicate live servers (`409`), and unknown registered repo names (`400`)
- [x] A-023 R11: Background `getHopRepos({ trees: true })` failures degrade silently (keeping initial fast repo list intact without error toasts) and stale generations are discarded on dismiss/re-open

### Code Quality

- [x] A-024 Pattern consistency: New Go and TypeScript code follows existing repo patterns (`internal/hop`, `internal/tmux`, `api/hop.go`, `lib/workspace-launcher.ts`, `useDirectorySuggestions`)
- [x] A-025 No unnecessary duplication: Reuses `useDirectorySuggestions`, `useCreateWorkspace`, `normalizeFolder`, `toSafeServerName`, `validate.ValidateServerName`, and `stdioexec.DefaultPool`
- [x] A-026 Verification gates: `just lint`, `just test-backend`, `cd app/frontend && npx tsc --noEmit`, and `just test-frontend` pass with zero errors
- [x] A-027 Comment hygiene: Comments state invariants/constraints only — no line narration or change-ID/PR provenance citations

### Security

- [x] A-028 R1, R2, R3, R4: All Go subprocess executions use `exec.CommandContext` (or `stdioexec.DefaultPool.Run`) with bounded timeouts and explicit argument slices — zero shell-string interpolation of user-supplied paths, URLs, repo names, or group names (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/lib/workspace-launcher.ts:25` (`WORKSPACE_BOOT_MODES`) — alias to `LAUNCHER_BOOT_MODES` with zero remaining call sites across the repository.
- `app/backend/internal/hop/hop.go:382-384` (`Client.Scan`) — 3-line wrapper superseded by `Client.ScanWithOptions` (only `hop_test.go` calls it; `HopOps` and `api/hop.go` migrated to `ScanWithOptions`).
- `app/frontend/src/components/host-overview-page.test.tsx:45` and `app/frontend/src/hooks/use-global-palette-actions.test.tsx:51` (`cloneHopRepo: vi.fn()`) — unused mock stubs left behind after single-repo uncloned launches moved to `cloneHopWorkspace`.

## Deferred Findings

- should-fix — `app/frontend/src/components/workspace-launcher-overlay.tsx:140-2045` — `WorkspaceLauncherOverlay` is ~1,900 lines in a single component function; extract the Scan drawer, Add/URL drawer, Batch Clone panel, and Repo Row into focused local subcomponents (`code-quality.md` § Anti-Patterns).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `hop ls --json --trees` worktree schema is `{name, path, dirty, unpushed}` | Verified directly against installed `hop v0.2.12` on this host | S:100 R:95 A:100 D:100 |
| 2 | Certain | Pass all dynamic inputs to `CreateSessionWithCommandID` strictly as positional argv (`sh -c '<const>' _ <args...>`) | Required by Constitution I (Security First — zero shell-string interpolation) | S:95 R:90 A:100 D:100 |
| 3 | Confident | Keep `Workspace + Operator` in `★ Containers` while narrowing the `Tab` boot-mode pill to `Shell / Agent` | User asked to remove `Operator` from the `"Shell / Agent / Operator"` open modes; container entry preserves explicit operator workspace launch | S:80 R:90 A:85 D:80 |
| 4 | Confident | Implement C2 `Clone all missing (N)` via sequential client-side `POST /api/hop/clone` calls with inline progress, `Cancel`, and `Retry in terminal` | Delivers tracked batch progress without adding a new backend SSE/job subsystem | S:70 R:85 A:85 D:70 |
| 5 | Confident | Trigger lazy `getHopRepos({ trees: true })` automatically after initial bloom without blocking first paint, silently degrading on failure | Keeps `⌘N` bloom instant while making `⑂ N` worktree chips appear automatically | S:80 R:90 A:90 D:85 |

5 assumptions (2 certain, 3 confident, 0 tentative).
