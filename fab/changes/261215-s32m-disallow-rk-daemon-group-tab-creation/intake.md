# Intake: Disallow Group and Tab Creation in rk-daemon

**Change**: 261215-s32m-disallow-rk-daemon-group-tab-creation
**Created**: 2026-12-15

## Origin

> Given that rk-daemon is a protected workspace - don't allow the user to create groups or tabs over there. There are a lot of instances that people do their complete work in rk-daemon, which is not really safe.

Conversational `/fab-discuss` session followed by explicit confirmation on all five design boundaries:
1. **Scope**: Applies **only to `rk-daemon`** (the system/daemon tmux server), NOT to user-marked `@rk_srv_protected` workspaces.
2. **Backend HTTP API**: Hard enforcement refusing group/tab creation on `rk-daemon`.
3. **Frontend UI**: Hide/disable creation affordances targeting `rk-daemon` and steer users toward regular workspaces / `+ Workspace`.
4. **CLI & MCP**: Refuse user-facing tab/agent/operator creation targeting `rk-daemon`.
5. **Pane splits & existing tabs**: Do NOT block splitting panes; existing tabs/groups already in `rk-daemon` remain viewable, attachable, and killable/closable.

## Why

`rk-daemon` is HexoKit's system tmux server: it hosts the live web server (`rk-daemon`), job runner (`rk-jobs`), managed `code-server` (`rk-code-server`), GUI desktop (`rk-gui`), ChatGPT tunnel (`rk-openai-mcp`), GitHub PR hooks (`rk-gh-hooks`), and the machine-wide Conductor (`_rk-conductor`).

Because `rk-daemon` is always visible in the dashboard (and is the only workspace present on a fresh host before a user creates a project workspace), users frequently create groups and tabs inside `rk-daemon` and do their entire day's work there. That is unsafe for several reasons:
- Running `xk daemon restart --full` kills the entire `rk-daemon` tmux server, wiping user work alongside daemon siblings.
- `rk-daemon` is excluded from normal workspace ordering/reaping and carries system environment variables (`RK_PORT`, `RK_CODE_SERVER_PORT`, etc.) synced by `internal/daemon/envsync.go`.
- Mixing user work with system infrastructure increases blast radius for accidental kills, daemon upgrades, and restarts.

All legitimate system sessions on `rk-daemon` are created directly through `internal/daemon/*` or `cmd/xk/conductor.go` via tmux primitives, never through user-facing group/tab creation HTTP APIs, UI controls, or user tab/riff/operator CLIs. Blocking user creation across API, UI, CLI, and MCP eliminates the footgun cleanly without affecting any daemon service or Conductor.

## What Changes

### 1. Scope Rule (`rk-daemon` Only)

- The creation lockout applies **strictly to `server == "rk-daemon"`** (`daemonServerName` / `daemon.ServerSocket` on backend, `DAEMON_SERVER` on frontend).
- User workspaces marked protected via `@rk_srv_protected 1` remain fully writable for creating groups, tabs, riffs, forks, and operators — `@rk_srv_protected` continues to mean kill/reap protection only.
- Existing tabs and groups already present in `rk-daemon` remain viewable, selectable, attachable, renameable/killable/closable so users can finish or move off any existing work.
- Splitting panes inside existing `rk-daemon` windows is NOT blocked.
- Internal/system creation paths (`internal/daemon/*`, `xk daemon run`, `xk conductor`, `xk code-server`, `xk gui`, `xk openai-mcp`) bypass these user gates and continue to work unchanged.

### 2. Backend HTTP API Enforcement

Add a shared guard helper in `app/backend/api/` (e.g., `rejectDaemonWorkspaceCreate(w, server) bool`) that returns `403 Forbidden` with a clear, actionable JSON error message when `server == daemonServerName` (`"rk-daemon"`), e.g.:
`"rk-daemon is the system workspace — create or switch to a regular workspace to add groups or tabs"`.

Enforce this guard before any tmux/subprocess/state mutation on every user creation endpoint:
- `POST /api/sessions` (`handleSessionCreate` in `app/backend/api/sessions.go`) — refuse creating a group on `rk-daemon`.
- `POST /api/sessions/{session}/windows` (`handleWindowCreate` in `app/backend/api/windows.go`) — refuse creating a terminal or web/iframe tab on `rk-daemon`.
- `POST /api/riff` (`handleRiffSpawn` in `app/backend/api/riff.go`) — refuse spawning an agent or shell tab on `rk-daemon`.
- `POST /api/windows/{windowId}/fork` (`handleWindowFork` in `app/backend/api/fork.go`) — refuse forking a tab on `rk-daemon`.
- `POST /api/windows/closed/{id}/reopen` and `POST /api/windows/closed/{id}/resume` (`handleClosedReopen` / `handleClosedResume` in `app/backend/api/closed.go`) — refuse reopening or resuming a closed tab into `rk-daemon`.
- `POST /api/servers` (`handleServerCreate` in `app/backend/api/servers.go`) — explicitly refuse `body.Name == daemonServerName` with `403 Forbidden` (even if `rk-daemon` is somehow not currently running) before checking `ListServers`.

### 3. CLI & MCP Enforcement

Refuse targeting `rk-daemon` (exit non-zero with a clear actionable stderr error before any tmux/worktree mutation) in user-facing creation commands:
- `xk tab new` (`app/backend/cmd/xk/tab_new.go`): after `resolveTabNewSession` resolves `(session, server, rung)`, refuse when `server == daemon.ServerSocket` (`"rk-daemon"`). This covers both explicit `-L rk-daemon` and implicit `$TMUX` inherited from an `rk-daemon` pane.
- `xk present --window` (`app/backend/cmd/xk/present.go` `presentViaNewWindow`): shares `resolveTabNewSession` — refuse when `server == daemon.ServerSocket`. (Attaching a web tab to an existing window via `presentAttach` without `--window` is not creating a new tab.)
- `xk riff` (`app/backend/cmd/xk/riff.go` and/or `app/backend/internal/riff/`): refuse when target `Server == daemon.ServerSocket` (before any worktree or tmux creation). Because MCP's `riff` tool executes `xk riff`, this also enforces the refusal over MCP automatically.
- `xk operator` (`app/backend/cmd/xk/operator.go`): refuse when `serverLabel == daemon.ServerSocket` (both `-L rk-daemon` and implicit `$TMUX` inside `rk-daemon`), directing users to `xk conductor` for `rk-daemon` or a regular workspace for `xk operator`. Because MCP's `operator` tool executes `xk operator`, this enforces the refusal over MCP too.
- `xk mux new rk-daemon` (`app/backend/cmd/xk/mux_new.go`): refuse `name == daemon.ServerSocket` explicitly (before probing/creating), which also guards MCP's `new_server` tool.

### 4. Frontend UI Enforcement

When the target/current workspace is `DAEMON_SERVER` (`"rk-daemon"`), hide or disable group/tab creation controls so users are guided to regular workspaces instead of hitting 403 errors:
- **Sidebar (`app/frontend/src/components/sidebar/`)**:
  - `ServerCard` (`server-card.tsx`) & `WorkFilterBar` (`work-filter-bar.tsx`): omit `New group` when `server === DAEMON_SERVER` (do not pass `onCreateSession` or gate inside `ServerCard` on `server !== DAEMON_SERVER`).
  - `SessionRow` (`session-row.tsx`) & `sidebar/index.tsx`: hide the inline `+` New tab button, the session card's `New tab` row, and `Spawn agent…` row when `server === DAEMON_SERVER`.
  - `RowFlyoutCard` (`row-flyout-card.tsx`): hide `Fork` and `Fork in worktree` actions when `server === DAEMON_SERVER`.
  - Empty-state in `sidebar/index.tsx`: when `server === DAEMON_SERVER` has no groups, do not show the clickable `(no groups — … + new)` create-group CTA (show a neutral system-workspace note instead).
- **Workspace / Server Overview (`app/frontend/src/components/session-tiles/session-tiles.tsx` & caller in `app.tsx`)**:
  - Hide the `+ New group` button when viewing `rk-daemon` and display a brief non-interactive note that `rk-daemon` is the system workspace (create a regular workspace for your own groups and tabs).
- **Top bar `+ New` split button (`app/frontend/src/lib/new-split.ts`, `app/frontend/src/components/new-split-button.tsx`)**:
  - When the active target server is `DAEMON_SERVER` (on `/rk-daemon`, `/rk-daemon/$window`, or a board focused on an `rk-daemon` pane), render the plain `+ Workspace` button (`caret: false`, `actionId: "create-server"`) and omit `IN rk-daemon` / `IN rk-daemon › <group>` sections from `newSplitSections`.
- **`NewSheetHost` (`app/frontend/src/components/new-sheet-host.tsx`)**:
  - When `server === DAEMON_SERVER`, restrict `availableLevels` to `["workspace"]` only (exclude `"tab"` and `"group"`).
- **Command Palette & Keybindings (`app/frontend/src/app.tsx`, `app/frontend/src/components/board/board-page.tsx`)**:
  - When the current server (or focused board pane's server) is `DAEMON_SERVER`, omit/do not register `create-session`, `create-session-instant`, `create-session-at-folder`, `create-window`, `create-window-at-folder`, `create-window-worktree`, `split-new-tab`, `create-iframe-window`, `agent-spawn`, `fork-window`, `fork-window-worktree`, and `reopen-window` (keep `create-server` / `+ Workspace` available).
  - Also guard keyboard shortcut handlers and riff macros targeting `DAEMON_SERVER`.
- **Host Overview (`app/frontend/src/components/host-overview-page.tsx`)**:
  - For listening services' "Open in tab" action (`handleOpenInWindow`), pick the first non-daemon workspace (`servers.find((s) => s.name !== DAEMON_SERVER)`) rather than `servers[0]`, and disable "Open in tab" when no non-daemon workspace exists.
- **Board Page (`app/frontend/src/components/board/board-page.tsx`)**:
  - Guard `handleCreateSession` / `handleCreateWindow` / sidebar callbacks against `DAEMON_SERVER` so board-hosted sidebar rows and focused-pane actions cannot create groups/tabs on `rk-daemon`.

## Affected Memory

- `hexokit/api-and-sockets`: (modify) Document 403 refusal of group/tab/riff/fork/reopen/resume/create-server mutations targeting `rk-daemon`
- `hexokit/tmux-sessions`: (modify) Document the `rk-daemon` system-workspace creation lockout (distinct from `@rk_srv_protected` kill guard)
- `hexokit/xk-riff`: (modify) Document refusal when targeting `rk-daemon`
- `hexokit/architecture/cli`: (modify) Document `rk-daemon` refusal in `xk tab new`, `xk present --window`, `xk riff`, `xk operator`, and `xk mux new`
- `hexokit/ui/sidebar`: (modify) Document hidden group/tab/spawn/fork creation controls for `rk-daemon`
- `hexokit/ui/top-bar`: (modify) Document `+ New` split button falling back to `+ Workspace` on `rk-daemon`
- `hexokit/ui/keyboard-and-palette`: (modify) Document omission of group/tab/fork/spawn palette actions when targeting `rk-daemon`
- `hexokit/ui/routes-and-shell`: (modify) Document Host Overview "Open in tab" excluding `rk-daemon` and `NewSheetHost` restricting `rk-daemon` to `workspace` level

## Impact

- **Backend API**: `app/backend/api/servers.go`, `sessions.go`, `windows.go`, `riff.go`, `fork.go`, `closed.go` + unit tests (`*_test.go`)
- **Backend CLI / Core**: `app/backend/cmd/xk/tab_new.go`, `present.go`, `riff.go`, `operator.go`, `mux_new.go` (and `app/backend/internal/riff/` if centralized) + unit tests
- **Frontend**: `app/frontend/src/lib/new-split.ts`, `components/new-split-button.tsx`, `components/new-sheet-host.tsx`, `components/sidebar/{index,server-card,session-row,row-flyout-card,work-filter-bar}.tsx`, `components/session-tiles/session-tiles.tsx`, `components/host-overview-page.tsx`, `components/board/board-page.tsx`, `app.tsx` + Vitest unit tests & Playwright e2e coverage + PR evidence demos (`just demo`)
- **MCP**: Automatically enforced via `xk riff`, `xk operator`, and `xk mux new` subprocess delegation; verify MCP error propagation tests if applicable.

## Open Questions

None — all five scope boundaries were explicitly confirmed in discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Restriction applies only to `rk-daemon`, never to user workspaces marked `@rk_srv_protected` | Discussed — user explicitly confirmed "1 only rk-daemon" | S:95 R:90 A:95 D:95 |
| 2 | Certain | Backend HTTP API refuses group/tab/riff/fork/reopen/resume creation on `rk-daemon` with `403 Forbidden` | Discussed — user confirmed backend enforcement; 403 Forbidden clearly distinguishes policy refusal from 400 validation or 409 conflict | S:90 R:90 A:90 D:85 |
| 3 | Certain | Frontend UI hides creation affordances on `rk-daemon` across sidebar, workspace overview, `+ New` split button, `NewSheet`, palette, board, and Host Overview port-open | Discussed — user confirmed full UI gating | S:95 R:90 A:95 D:90 |
| 4 | Certain | CLI and MCP refuse targeting `rk-daemon` in `xk tab new`, `xk present --window`, `xk riff`, `xk operator`, and `xk mux new` | Discussed — user explicitly confirmed "4 ok refuse"; internal daemon/conductor paths remain unaffected | S:95 R:85 A:90 D:90 |
| 5 | Certain | Do not block splitting panes inside existing `rk-daemon` windows; keep existing `rk-daemon` tabs viewable/attachable/closable | Discussed — user explicitly confirmed "5 no need to block splitting panes. Blocking groups/tabs should be enough." | S:95 R:90 A:95 D:95 |
| 6 | Confident | `POST /api/servers` and `xk mux new` also refuse creating a server named `rk-daemon` explicitly | Consistent with `rk-daemon` being reserved as the daemon socket; avoids edge case if daemon socket isn't live | S:80 R:95 A:90 D:85 |
| 7 | Confident | `xk present` without `--window` (attaching a web tab to an existing window) is not blocked | Only `--window` creates a new tab; attaching a web URL to an existing window is not tab/group creation | S:75 R:90 A:85 D:80 |

7 assumptions (5 certain, 2 confident, 0 tentative, 0 unresolved).
