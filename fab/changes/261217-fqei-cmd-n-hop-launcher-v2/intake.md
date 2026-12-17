# Intake: ⌘N + hop Workspace Launcher v2

**Change**: 261217-fqei-cmd-n-hop-launcher-v2
**Created**: 2026-12-17

## Origin

Initiated via `/fab-discuss` evaluating a screenshot of the current `⌘N` (`WorkspaceLauncherOverlay`) popup, followed by an interactive HTML design study (`docs/wiki/cmd-n-hop-v2-studies.html`) comparing options across all dimensions, and explicit user sign-off on every decision before invoking `/fab-proceed`.

> Evaluate improvments in teh current Cmd+N popup.
> These are some off the top of my mind:
> 1) Left panel overlay wrongly sized
> 2) No option to add soething not already in hop
> 3) No option to scan via hop again
> 4) Basically - if you just evaluate hop - and bring out most of its feature, it might solve the problem
> 5) Better first time clone experience
>
> Also another change - the Cmd+T experience of a 700ms cicle - is 5 star - its akin to haptic feedback (almost). I think Cmd+N also deserves a delay
>
> For "07 Decisions & Open Questions" in the artifact:
> 1. H2
> 5 Recommended Choice
> 7 Use pure numbers (alternative)
> Rest choose the clear winners.
> Also - from the open modes "Shell / Agent / Operator" , remove "Operator".

## Why

The initial `⌘N` + `hop` launcher (`261215-yuey`, #1428) and subsequent triad shortcut pass (`261216-71bu`, #1434) left six concrete UX and functional gaps visible in daily use:

1. **Broken spatial overlay geometry**: `WorkspaceLauncherOverlay` hardcodes `left-2 top-[70px] bottom-7 w-[220px]`. Because the desktop sidebar is user-resizable (`ChromeContext.sidebarWidth`, often 270–300px+) and top/bottom chrome varies with notice strips and the expandable status bar, the green dashed box slices straight through sidebar rows and HOST stats while its spatial badge covers `Conductors / Operators`.
2. **Missing 700ms tactile hold dial**: `#1428` implemented the 180ms-tap / 700ms-hold radial pie+ring dial inside `WorkspaceLauncherOverlay`, but `#1434` bypassed `startHold()` in `app.tsx` to call `openBloomed()` directly — losing the haptic-like hold feedback that makes `⌘T` / `⌘D` feel tactile and consistent.
3. **Dead-end for non-`hop` paths and URLs**: `POST /api/hop/add` already exists on the backend and `client.ts` but has zero UI callers; `POST /api/hop/clone` rejects ad-hoc URLs (`ErrRepoNotFound`); typing a local path (`~/…`) or git URL (`git@…`, `https://…`) in the `⌘N` filter bar hits `"No matches"`.
4. **One-shot scan disappears forever**: `Scan with hop` (`hop add -r`) is gated strictly on `hopData.status === "unconfigured"` across `WorkspaceLauncherOverlay`, `NewSheet`, and `HostOverviewPage`. Once a single repo is registered, there is no UI way to re-scan `~/code` or scan another root, nor to preview (`-p`) or target a group (`-g`).
5. **Under-exposed `hop` capabilities & blind first-time clone**: `hop v0.2.12` already owns `clone <url>`, `clone --all`, `add -r -p -g`, `rm <name> --yes`, and `ls --json --trees`, yet HexoKit only exposes basic `ls`, unconfigured `add -r`, and rigid `clone <name>`. Worse, cloning an uncloned repo dismisses the modal into a transient toast and runs headless `stdioexec` with a 5-minute timeout — hiding `git clone` progress, deadlocking on first-time SSH host-key / passphrase / YubiKey prompts, offering no cancel, and losing the workspace-creation callback on browser reload.
6. **Dead `1–9` quick-launch badges & visual noise**: The filter `<input>` auto-focuses on open while the `1–9` handler bails on `inTextInput`, so rendered `[1]…[9]` badges never fire on open. Meanwhile, open repo rows stack four pills (`[2 open] [→ shll-2] [Jump ↗] [6]`), and `Operator` in the repo boot-mode toggle (`Shell / Agent / Operator`) is redundant with the dedicated `Workspace + Operator` container.

## What Changes

All 8 locked design decisions from `docs/wiki/cmd-n-hop-v2-studies.html` ship together as one cohesive `⌘N + hop v2` upgrade:

### 1. Restore 700ms Tactile Hold Dial (`H2`) on `⌘N`
- Re-wire `"create-server"` in `app/frontend/src/app.tsx` (`useKeybindingDispatch` `holdHandlers`, matching `"create-window"` and `"split-pane"`) to `workspaceLauncherRef.current?.startHold()` and `releaseHold()` on desktop (mobile continues to open `NewSheet` directly).
- **H2 timing & behavior**:
  - `0–180ms` (`arming`): silent tap grace; releasing opens the folder-first `NewSheet` (`level: "workspace"`).
  - `180–700ms` (`holding`): displays the radial SVG pie + progress ring inside the live measured sidebar highlight with `"Release → NewSheet"` and `"Hold · ↓ launcher · Esc cancel · N%"`; pressing `ArrowDown` or `ArrowRight` mid-hold fast-blooms immediately; `Escape` cancels cleanly.
  - `≥ 700ms` (`bloomed`): blooms the full two-pane `⌘N + hop` launcher.
- Keep `⌘K` palette entries (`Hop: Open Repo…`, `New Workspace…`) and `+ New` split button opening bloomed or `NewSheet` as appropriate.

### 2. Live Measured Sidebar Spatial Overlay
- Replace hardcoded `left-2 top-[70px] bottom-7 w-[220px]` in `WorkspaceLauncherOverlay` with live DOM measurement via `getBoundingClientRect()` (mirroring `TabLauncherOverlay`'s measured rect pattern):
  - For workspace/repo items (and `holding` phase when `sidebarOpen`): measure `document.querySelector('aside[aria-label="Sidebar"]')` (falling back to `inset-4` if sidebar is closed or absent).
  - For `New Group`: highlight the active workspace section inside the sidebar when resolvable (falling back to the `<aside>` rect).
  - For `New App Window`: full viewport frame (`inset-2`).
  - Re-measure on `window` `resize` while `holding` or `bloomed`.
- Anchor the spatial badge pill cleanly on the top border (`-top-2.5 left-1/2 -translate-x-1/2` floating cap pill with subtle shadow, clamped inside viewport) so it never obscures `Conductors / Operators` or sidebar row text.

### 3. Simplify Repo Boot Modes to `Shell / Agent`
- Remove `"operator"` from the `⌘N` repo boot-mode toggle (`Tab` cycles strictly `Shell` ↔ `Agent`).
- Update `WORKSPACE_BOOT_MODES` / `WorkspaceLauncherOverlay` header pill to display `[Tab Shell / Agent]`.
- Keep `"Workspace + Operator"` in `★ Containers` (and keep `useCreateWorkspace`'s `"operator"` boot mode for that container action).

### 4. Pure `1–9` Quick-Launch (`/` to Focus Filter) & Row Diet
- When `WorkspaceLauncherOverlay` enters `bloomed` phase, focus the dialog container (`dialogRef.current?.focus()`), **NOT** the filter `<input>`.
  - Bare keys `1`–`9` immediately execute items `0`–`8` in the active list (`Shift+1..9` jumps if open).
  - Pressing `/` focuses the filter `<input>` (matching the `/` glyph already in the filter bar); printable character typing while not in an input MAY also stay ignored or focus — specifically `/` focuses the filter input cleanly, and `Escape` inside the filter input clears the query (if non-empty) and blurs back to the dialog (if empty, or dismisses on second `Escape`).
  - Arrow keys (`↑`/`↓` pick, `←`/`→` switch rail groups), `Tab` (cycle `Shell / Agent`), `Enter` (create/clone), `Shift+Enter` (jump if open) work both from dialog focus and filter focus (with `←`/`→` switching groups when filter is empty).
- **Row diet**:
  - Remove the redundant `→ {nextName}` pill from open repo rows (the target workspace name is already shown in the spatial highlight cap pill).
  - For uncloned rows, show `{repo.url} → {displayPath}` in the subtitle so the user sees the remote URL before cloning, with a clear `clone in pane ↵` badge.
  - Add right-pane status filter chips (`All (N)` · `Open (N)` · `Not cloned (N)`) when browsing a hop group with no filter text.

### 5. Backend `internal/hop` & `/api/hop/*` — Full `hop` Management Surface
Wrap `hop` strictly via `exec.CommandContext` / `stdioexec.DefaultPool.Run` with explicit argument slices and bounded timeouts (Constitution I & III — never parse `hop.yaml` directly, all mutations `POST` per Constitution IX):

- **`GET /api/hop/repos[?trees=1]`** (`Client.ListWithOptions(ctx, ListOptions{Trees bool})`, preserving `List(ctx)` for existing callers):
  - Default (`trees=0` / omitted): runs `hop ls --json` (fast path, unchanged).
  - With `?trees=1`: runs `hop ls --json --trees` (15 s timeout) and populates `Repo.Worktrees []Worktree` (`{name, path, branch, main}` matching `hop ls --json --trees` JSON schema; verify exact field names against installed `hop ls --json --trees` before writing the struct!).
- **`POST /api/hop/scan`** (extend existing `Scan`):
  - Body: `{"dir"?: "~/code", "depth"?: 3, "group"?: "<group>", "dryRun"?: false}`.
  - Validate optional `group` against `groupNamePattern` (`^[a-z][a-z0-9_-]*$`).
  - Pass `-g <group>` when non-empty and `-p` when `dryRun: true` (`hop add -r [--depth N] [-g <group>] [-p] <absDir>`).
  - Return `ScanResult{ListResult, Output, DryRun}` (when `dryRun` is true, `Output` carries `hop add -r -p`'s preview text without modifying `hop.yaml`).
- **`POST /api/hop/add`** (existing endpoint, now wired into UI):
  - Body: `{"dir": "<path>", "group"?: "<group>"}`.
- **`POST /api/hop/clone`** (extend existing `Clone` to support both registered names AND ad-hoc git URLs):
  - Body: `{"name"?: "<repo-name>", "url"?: "<git-url>", "group"?: "<group>", "overrideName"?: "<name>"}` (mutually exclusive `name` vs `url`; existing `{"name": "..."}` contract stays 100% backwards-compatible).
  - For `url`: validate scheme/format strictly (`https://…`, `http://…`, `ssh://…`, or SCP-style `git@host:owner/repo[.git]`; reject leading `-`, control chars, whitespace, `file://`, `ext::` — Constitution I); validate optional `group` (`groupNamePattern`) and optional `overrideName` (`^[A-Za-z0-9][A-Za-z0-9._-]*$`); invoke `hop clone <url> [--group <g>] [--name <n>] --no-cd` (5 m timeout), then refresh `List(ctx)` to return the newly registered `Repo`!
- **`POST /api/hop/rm`** (new endpoint — `Client.Remove(ctx, name)`):
  - Body: `{"name": "<repo-name>"}`.
  - Confirm `name` matches an exact entry in `hop ls --json` (`ErrRepoNotFound` otherwise), then invoke `hop rm <name> --yes` (10 s timeout) and return refreshed `ListResult`.
- **Terminal-first clone workspace creation** (`POST /api/hop/clone-workspace` or additive `hopClone` option on workspace creation):
  - To support **C1 Terminal-First Clone** cleanly and securely (Constitution I — zero shell-string injection):
    - Add `POST /api/hop/clone-workspace` accepting `{"server": "<workspace-name>", "name"?: "<repo-name>", "url"?: "<git-url>", "group"?: "<group>", "bootMode"?: "shell"|"agent"}`.
    - Validates `server` (`ValidateServerName`, rejects `rk-daemon`, checks conflict against `ListServers`), validates either exact registered `name` (resolving its `repo.Path`) OR validated `url` + optional `group` (computing/deriving expected destination or resolving via `hop <name> where` after clone).
    - Creates the new tmux workspace (`CreateSessionWithID` starting in `$HOME` or existing parent dir) and runs `hop clone` visibly in the initial pane using a safe argv-constructed command (`sh -c '<fixed-script>' _ <hop-bin> <target> <dest-or-empty> <group-or-empty> <boot-mode>` — where all dynamic inputs are passed strictly as positional argv `$1..$5`, NEVER interpolated into a shell string!).
    - On exit 0 of `hop clone`: `cd`s into the cloned repo directory (resolved via `hop <name> where` if ad-hoc URL, or the known `repo.Path` for registered repos), refreshes the pane's working dir, and if `bootMode == "agent"` runs `xk riff` / agent launch or execs the interactive `$SHELL` in that directory! On non-zero exit (or `Ctrl+C`), leaves an interactive shell open so the user sees the error and can retry/inspect.
    - Returns `{"ok": true, "group": group, "windowId": windowID}` matching `POST /api/servers`, so `useCreateWorkspace` navigates directly to `/$server/$window` immediately and the user watches live `git clone --progress` and can answer SSH host-key / passphrase prompts natively!

### 6. Frontend `⌘N` Smart Filter, Header Tools, Lazy Worktrees & Clone Flows (`Option A + C1 + C2`)
- **Smart Filter Bar**:
  - Plain text → filters containers and hop repos (showing group badge on cross-group results).
  - Git URL detected (`https://`, `http://`, `ssh://`, `git@host:…`) → shows a highlighted top action card: **`⇣ Clone & register <derived-name> via hop`** (with target group badge defaulting to active group or `default`) launching C1 Terminal-First Clone!
  - Local path detected (`~/`, `/`, `./`) → fetches directory suggestions via existing `useDirectorySuggestions` (`/api/fs/dirs`) and renders two top action rows: **`+ Add to hop & open workspace`** (`POST /api/hop/add` + create workspace) and **`◫ Open workspace at <path> (don't register)`**.
- **Always-On Header Tools** (visible whenever `hopData.status === "ready"` or `"unconfigured"`):
  - **`↻ Scan`** button beside `hop · N repos`: toggles an inline scan drawer inside the modal with directory input (`~/code`), optional group selector/input (`-g`), depth (`1–5`, default `3`), **`Preview (-p)`** button showing `hop add -r -p` output + `"Apply now"`, and **`Scan & Register`** button.
  - **`+ Add / URL`** button: toggles an inline drawer with two tabs (`Clone Git URL` | `Register Local Dir`) and a group selector so mouse users can add URLs or local folders without knowing Smart Filter syntax.
- **Lazy Worktrees (`⑂ N`)**:
  - Fetch `getHopRepos({ trees: true })` lazily in the background after initial `⌘N` bloom (never blocking initial modal render!) or on clicking a repo's worktree affordance.
  - Cloned repos with >1 worktree display a compact `⑂ {count}` toggle chip; expanding shows each `<repo>/<wt>` worktree row, clicking/selecting one opens a workspace directly at that worktree's path in the active `Shell / Agent` boot mode.
- **Remove from `hop` (`×`)**:
  - Subtle row action (`×` button, stopped propagation) with safe inline two-step confirmation (`Confirm rm`) calling `POST /api/hop/rm` (`hop rm <name> --yes`) and refreshing the list without closing `⌘N` or touching files on disk.
- **First-Time Clone Experience**:
  - **Single registered uncloned repo** or **ad-hoc git URL**: **C1 Terminal-First Clone** — calls `POST /api/hop/clone-workspace`, immediately navigates to `/$server/$window` showing live `hop clone` output in tmux (interactive SSH/YubiKey prompts, `Ctrl+C` cancel, survives browser refresh & daemon restart per Constitution II & VI).
  - **Batch `⇣ Clone all missing (N)`**: shown in the right-pane subheader whenever uncloned repos exist. Runs a **C2 sequential tracked progress flow** calling `POST /api/hop/clone` per uncloned repo with a visible non-dismissing progress bar/card (`1/3 Cloning outbox…`, `✓ outbox`, `✗ planner` with `Cancel` and a `Retry in terminal` button per failed repo in case interactive SSH auth is needed!).
- **Always-Available Scan on Host Overview & Command Palette**:
  - Add a compact `↻ Scan` button to the `REPOS (HOP)` header on `HostOverviewPage` when `hopData.status === "ready"` (toggling the inline scan bar).
  - Register `Hop: Scan directory for repos` in global Command Palette (`use-global-palette-actions.ts`), opening the `⌘N` launcher directly with the scan drawer open (or running on Host Overview).

### 7. Documentation & Wiki Index
- Register `docs/wiki/cmd-n-hop-v2-studies.html` in `docs/specs/index.md` under `## Wiki`.
- Keep `docs/wiki/cmd-n-hop-v2-studies.html` committed as the design record for this change.

## Affected Memory

- `hexokit/api-and-sockets`: (modify) Document extended `/api/hop/repos?trees=1`, `/api/hop/scan` (`group`, `dryRun`), `/api/hop/clone` (ad-hoc `url`), new `/api/hop/rm`, and `/api/hop/clone-workspace` routes.
- `hexokit/architecture/backend-packages`: (modify) Document `internal/hop` additions (`ListWithOptions`/`Worktree`, `Scan` `group`/`dryRun`, `CloneURL`, `Remove`).
- `hexokit/ui/dialogs-and-state`: (modify) Document `⌘N` `H2` 700ms hold dial restoration, live `<aside>` measured spatial highlight, `Shell / Agent` boot modes, pure `1–9` + `/` filter focus, Smart Filter (URL/path), header `↻ Scan` & `+ Add / URL` drawers, lazy worktrees, inline `rm`, C1 terminal-first clone, and C2 batch `Clone all missing`.
- `hexokit/ui/routes-and-shell`: (modify) Document always-available `↻ Scan` on Host Overview `REPOS (HOP)` and `useCreateWorkspace` terminal-first clone path.
- `hexokit/ui/keyboard-and-palette`: (modify) Document restored `⌘N` tap-vs-hold (`H2`) binding, pure `1–9` + `/` launcher navigation, and `Hop: Scan directory for repos` palette action.

## Impact

- **Backend (`app/backend/`)**:
  - `internal/hop/hop.go`, `internal/hop/hop_test.go`
  - `api/hop.go`, `api/hop_test.go`, `api/router.go`
- **Frontend (`app/frontend/src/`)**:
  - `api/client.ts`, `api/client.test.ts`
  - `lib/workspace-launcher.ts`, `lib/workspace-launcher.test.ts`
  - `components/workspace-launcher-overlay.tsx`, `components/workspace-launcher-overlay.test.tsx`
  - `components/host-overview-page.tsx`, `components/host-overview-page.test.tsx`
  - `hooks/use-create-workspace.ts`
  - `hooks/use-global-palette-actions.ts`, `hooks/use-global-palette-actions.test.tsx`
  - `app.tsx`, `app.test.tsx`
- **E2E & Demo (`app/frontend/tests/`)**:
  - Update existing `workspace-launcher` / `create-server-waiting` / `shortcut-registry` Playwright specs for H2 tap-vs-hold (`⌘N` tap → `NewSheet`, hold/bloom → `WorkspaceLauncherOverlay`), pure `1–9`, measured overlay, scan/add/rm, and C1 terminal-first clone.
  - Add/update `app/frontend/tests/demo/cmd-n-hop-v2.demo.ts` for PR evidence (`just demo cmd-n-hop-v2 --before`, desktop + mobile where applicable).
- **Docs**: `docs/wiki/cmd-n-hop-v2-studies.html`, `docs/specs/index.md`.

## Open Questions

- Verify the exact JSON field names returned by `hop ls --json --trees` (`hop v0.2.12`) during apply before finalizing `hop.Worktree` struct tags.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Restore 700ms hold dial on `⌘N` using H2 (Tap <180ms → `NewSheet`, Hold 700ms or `↓` → bloom `⌘N + hop` launcher) | Discussed — user explicitly locked H2 and praised `⌘T`'s 700ms circle feel | S:95 R:90 A:95 D:95 |
| 2 | Certain | Measure live `<aside aria-label="Sidebar">` via `getBoundingClientRect()` with a floating top-edge cap pill for the spatial highlight | Discussed — user locked clear winner from §3 of design study | S:95 R:95 A:95 D:95 |
| 3 | Certain | Use Option A (Smart Filter bar for git URLs and local `~/…` paths + always-on header `↻ Scan` with `-p`/`-g` and `+ Add / URL` drawers) | Discussed — user locked clear winner over dedicated Manage rail tab | S:95 R:85 A:95 D:90 |
| 4 | Certain | Expose extended `hop` verbs (`clone <url>`, `clone --all`, `rm --yes`, lazy `--trees`) and keep batch `pull`/`push`/`sync` out of `⌘N` | Discussed — user explicitly locked #5 Recommended Choice | S:95 R:85 A:95 D:90 |
| 5 | Certain | Use C1 Terminal-First Live Clone for single registered repos and ad-hoc URLs via safe argv-based tmux pane command | Discussed — user locked clear winner; adheres to Constitution I, II & VI | S:95 R:80 A:90 D:90 |
| 6 | Certain | Focus dialog on bloom so bare `1–9` works immediately (`/` focuses filter) and drop redundant `→ name-2` row pill | Discussed — user explicitly locked #7 pure numbers alternative | S:95 R:95 A:95 D:95 |
| 7 | Certain | Simplify repo boot-mode toggle (`Tab`) to `Shell / Agent`, removing `Operator` | Discussed — user explicitly requested removing `Operator` from open modes | S:95 R:95 A:95 D:95 |
| 8 | Confident | Keep `Workspace + Operator` in `★ Containers` while removing `Operator` from the `Shell / Agent` repo boot-mode toggle | User specifically named the `"Shell / Agent / Operator"` open-mode toggle; container action remains the explicit path for dedicated operator workspaces | S:80 R:90 A:85 D:80 |
| 9 | Confident | Implement C2 batch `Clone all missing (N)` via sequential client-driven `POST /api/hop/clone` calls with inline progress, Cancel, and per-repo `Retry in terminal` fallback | Delivers locked C2 tracked progress for `--all` without introducing a new backend SSE/job subsystem; easily upgraded later | S:70 R:85 A:85 D:70 |
| 10 | Confident | Fetch `hop ls --json --trees` lazily after initial bloom (non-blocking) so initial `⌘N` open stays fast | Prevents `wt list --json` per repo from adding latency to the 700ms bloom | S:80 R:90 A:90 D:85 |

10 assumptions (7 certain, 3 confident, 0 tentative, 0 unresolved).
