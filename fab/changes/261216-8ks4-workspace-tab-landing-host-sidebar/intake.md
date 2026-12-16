# Intake: Workspace Tab Landing & Host Overview Sidebar

**Change**: 261216-8ks4-workspace-tab-landing-host-sidebar
**Created**: 2026-12-16

## Origin

Initiated via `/fab-discuss` exploration of workspace creation and deletion UX:

> Think of the UX when the user creates and delets a workspace. It keeps switching to the "host" or "workspace" view (as opposed to the tab view). This page isn't very user friendly - users get lost trying to understand which workspace to go to. First understand why this happens. Then figure out DX / UX improvements.

Follow-up user confirmation:
- Confirmed keeping the sidebar visible on `/` (`HostOverviewPage`), matching `BoardPage`.
- Confirmed auto-switching to a surviving workspace (with a toast) on external workspace exit (`server-gone`) while keeping an upgraded `ServerNotFound` card (with sidebar + clickable surviving workspaces) for dead/typo'd URLs.
- Confirmed zone reordering on `/` (`RECOVERY` → `WORKSPACES` → `BOARDS` → `REPOS (HOP)` → `HOST HEALTH` → `SERVICES`) and auto-expanding groups on `/$server` (`SessionTiles`).
- Requested doing it in one cohesive change.

## Why

1. **Workspace creation dumps users onto a collapsed overview page instead of their new shell tab.**
   `POST /api/servers` discards the initial tmux window ID created by `new-session`, and all four frontend workspace-create entry points (`useCreateWorkspace`, `HostOverviewPage`, `useGlobalPaletteActions` hop action, `app.tsx` launcher) hardcode `navigate({ to: "/$server" })`. Once on `/$server` (`SessionTiles`), every group accordion defaults to collapsed (`useState({})`), forcing two extra clicks just to reach the newly birthed tab.
2. **Workspace deletion ejects users to a sidebar-less Host Overview (`/`).**
   `ServerDialogs` hardcodes `navigate({ to: "/" })` when killing `currentServer`, and external `server-gone` events strand users on a sidebar-less `ServerNotFound` error page. Meanwhile, dialog-driven tab/group kills (`use-dialog-state.ts`) unconditionally jump to `/$server` even when sibling tabs exist, and `computeKillRedirect` only checks survivors within the same group.
3. **Cold-switching to an unattached workspace also bounces to `/$server`.**
   `resolveServerLandingWindow` returns `null` when `localStorage` has no `hexokit-last-window:<server>` entry and SSE has not attached that server yet (always true on `/` and for unexpanded sidebar workspaces).
4. **Landing on `/` or `/$server` is disorienting.**
   `/` removes the sidebar completely, puts `HOST HEALTH` and `BOARDS` above `WORKSPACES`, and shows minimal workspace cards (`name` + stale `{sessionCount} sess`, no color accent, no `windowCount`, no folder path). `/$server` hides all tabs behind collapsed accordions and still uses stale `window` copy.

## What Changes

### 1. Backend: Zero-Extra-Subprocess Landing Window IDs & Workspace Paths

- **`app/backend/internal/tmux/tmux.go`**:
  - Add `ActiveWindowID string` (`json:"activeWindowId,omitempty"`) to `SessionInfo`, populated by appending `#{window_id}` to `sessionListFormat()` and parsing it in `parseSessions` (no extra tmux subprocess; tmux `list-sessions` resolves `#{window_id}` to the session's active window).
  - Add `CreateSessionWithID(name, cwd, server string) (string, error)` (or update `CreateSession` / delegate `CreateSession` to it) using `new-session -d -P -F "#{window_id}" -s <name> [-c <cwd>]` so callers receive the initial `@N` window ID. Keep `CreateSession(name, cwd, server) error` intact for existing callers.
- **`app/backend/api/servers.go`**:
  - `serverInfo` (returned by `GET /api/servers`) gains two additive optional fields derived from the `ListSessions` call it already performs (zero extra subprocesses):
    - `DefaultWindowID string` (`json:"defaultWindowId,omitempty"`) — first session's `ActiveWindowID` (trimmed `@N` when non-empty).
    - `Path string` (`json:"path,omitempty"`) — first session's `Path` (`#{session_path}` when non-empty).
  - `handleServerCreate` (`POST /api/servers`) calls `s.tmux.CreateSessionWithID(group, resolvedCwd, body.Name)` (or the runner method) and includes `"windowId": windowId` in the 201 JSON response when non-empty (`{"ok": true, "group": "...", "color": "...", "windowId": "@0"}`).
- **`app/frontend/src/api/client.ts` & `app/frontend/src/types/index.ts`**:
  - Extend `ServerInfo` with `defaultWindowId?: string` and `path?: string`.
  - Extend `createServer` / `createWorkspace` return type with `windowId?: string`.

### 2. Unified Workspace Creation → Direct Tab Landing

- **`app/frontend/src/hooks/use-create-workspace.ts`**:
  - Extend `useCreateWorkspace` to accept `(name: string, cwd: string | undefined, bootMode?: WorkspaceBootMode)` (default `"shell"`).
  - **`shell` mode**: call `createWorkspace(name, cwd)` with optimistic ghost server; on 201 success, call `markServerPending(name)`, `refreshServers()`, and navigate straight to `/$server/$window` using `res.windowId` (falling back to `/$server` only if `res.windowId` is absent). On error, rollback ghost and toast without navigating away from the user's current route (never stranding on `ServerNotFound`).
  - **`agent` / `operator` mode**: `markServerPending(name)` and navigate to `/$server` (so `ServerWaiting` displays during the slower spawn), create the workspace, then run `spawnRiff` (agent) or `startOperator` (operator). On spawn success, `refreshServers()` and navigate with `replace: true` straight to `/$server/$spawnedWindowId`. On spawn failure, toast and fall back (`replace: true`) to `/$server/$initialWindowId` (if returned). On workspace-create failure, clear `pendingServer`, toast, and stay/recover cleanly.
- **Consolidate all 4 call sites** onto `useCreateWorkspace`:
  - `app/frontend/src/components/new-sheet-host.tsx`
  - `app/frontend/src/app.tsx` (`handleLauncherCreateWorkspace`)
  - `app/frontend/src/components/host-overview-page.tsx` (`handleCreate` + `handleHopLaunch`)
  - `app/frontend/src/hooks/use-global-palette-actions.ts` (`Hop: Open Repo…`)

### 3. Cold-Switch Resolution via `defaultWindowId`

- **`app/frontend/src/lib/last-window-per-server.ts`**:
  - Extend `resolveServerLandingWindow` with an optional `defaultWindowId?: string | null` parameter.
  - Resolution order:
    1. `remembered` (validated against `sessions` when non-empty; accepted optimistically when `sessions` is empty).
    2. First session in `sessionOrder` present in `sessions` → its active window or `windows[0]`.
    3. `defaultWindowId` (when non-empty — covers unattached, never-visited workspaces!).
    4. `null` (bare `/$server` fallback only when the workspace truly has no known window).
  - Add lightweight client-side workspace MRU persistence in the same module (`RECENT_SERVERS_KEY = "hexokit-recent-servers"`, `readRecentServers()`, `recordRecentServer(server)` — try/catch-noop, capped at 20 entries, recorded in `app.tsx` alongside `writeLastWindow`).
  - Add pure `resolveFallbackWorkspace({ killedServer, servers, recentServers })`:
    - Candidate pool: `servers.filter(s => s.name !== killedServer && !isInfraServer(s.name))`.
    - Preference: (1) most-recently-visited candidate in `recentServers`; (2) adjacent candidate in `servers` order (next sibling after `killedServer`'s index, else previous sibling); (3) `null` when no non-infra workspace survives.

### 4. Workspace Deletion, External Death & Tab/Group Kill Fallbacks

- **`app/frontend/src/components/server-dialogs.tsx`**:
  - When killing `target === currentServer` (both normal kill and `ProtectedKillDialog` force-kill): resolve `next = resolveFallbackWorkspace(...)`.
  - If `next` exists: resolve its landing tab via `resolveServerLandingWindow` (passing `defaultWindowId: next.defaultWindowId`), navigate with `replace: true` to `/$next/$window` (or `/$next` if no window), and show toast `Killed "${target}" — switched to "${next.name}"`.
  - Only navigate to `/` when `next` is `null` (no surviving non-infra workspaces).
- **`app/frontend/src/app.tsx` (external `server-gone` vs stale bookmark `ServerNotFound`)**:
  - Track `wasLiveServerRef` (per `server` param: becomes `true` once `servers.some(s => s.name === server)` is observed while mounted on that route).
  - When `serverView === "not-found"` and `wasLiveServerRef.current` is true (a live workspace the user was viewing just exited externally): compute `resolveFallbackWorkspace(...)`, navigate with `replace: true` to that workspace's landing tab (or `/` if none), and toast `Workspace "${server}" closed — switched to "${next.name}"` (or `Workspace "${server}" closed` when falling back to `/`).
  - When `wasLiveServerRef.current` is false (typed/bookmarked dead URL): render `ServerNotFound` **inside `<Shell>` with `<Sidebar>` mounted**, and display clickable quick-jump buttons for surviving non-infra workspaces alongside the `"Go to Host Overview"` link.
- **`app/frontend/src/lib/navigation.ts`, `app/frontend/src/hooks/use-dialog-state.ts`, `app/frontend/src/app.tsx`**:
  - Extend `computeKillRedirect` to accept `siblingSessionWindows` (or `allSessions` + `sessionOrder`) so killing the last tab of a group falls back to the active/first surviving tab of the next surviving group in the same workspace before ever returning `{ to: "dashboard" }`.
  - Remove the unconditional `onKillComplete → navigate("/$server")` shortcut on `handleKillWindow` and `handleKillSession` in `use-dialog-state.ts` (let `computeKillRedirect` in `app.tsx` drive the redirect cleanly from optimistic `killed` marks, which already runs synchronously in the same render cycle).

### 5. Host Overview (`/`) — Persistent Sidebar, Reordered Zones & Richer Workspace Cards

- **`app/frontend/src/components/top-bar.tsx`**:
  - Remove the `mode !== "host"` sidebar exclusion (`hasSidebar = true` on `host` mode too), so Row 1, SidebarHead, and the hamburger toggle stay continuous on `/`.
- **`app/frontend/src/components/host-overview-page.tsx`**:
  - Wrap `HostOverviewPage` in `<Shell>` + `<Sidebar currentServer={null} ... />` + `<StatusBar window={null} server={null} isConnected={hostConnected} showSidebarRail={sidebarOpen} ... />` and register the sidebar toggle in `useRegisterTopBarSlot`, mirroring `BoardPage`'s exact pattern.
  - Reorder zones to put navigation first and diagnostics last:
    1. **`RECOVERY`** (conditional — only when pre-shutdown offers exist)
    2. **`WORKSPACES`** (primary destination at the top)
    3. **`BOARDS`**
    4. **`REPOS (HOP)`** (conditional)
    5. **`HOST HEALTH`**
    6. **`SERVICES`**
  - Upgrade workspace tiles in the `WORKSPACES` grid:
    - Show the workspace color indicator (matching sidebar workspace color from `useWorkspaceColors`).
    - Show `{sessionCount} group(s) · {windowCount} tab(s)` instead of `{sessionCount} sess`.
    - Show abbreviated `info.path` when present.
    - Clicking any tile uses `resolveServerLandingWindow` with `defaultWindowId: info.defaultWindowId` so it opens straight into a live tab.

### 6. Workspace Overview (`/$server`) — Auto-Expand Groups & Copy Fix

- **`app/frontend/src/components/session-tiles/session-tiles.tsx`**:
  - Auto-expand groups by default on mount / server change: when `sessions.length <= 3`, expand all groups; when `sessions.length > 3`, expand the first group (while still letting users collapse/expand any group manually without clobbering their toggles on SSE ticks).
  - Replace stale `{session.windows.length} window(s)` text with `{session.windows.length} tab(s)`.

## Affected Memory

- `hexokit/ui/routes-and-shell`: (modify) Document persistent sidebar + reordered zones + enriched workspace tiles on `/`, auto-expanded groups on `/$server`, direct tab landing on workspace create, MRU/adjacent fallback on workspace kill & external `server-gone`, upgraded `ServerNotFound` inside `Shell`, and `defaultWindowId` cold-switch resolution.
- `hexokit/ui/top-bar`: (modify) Update `hasSidebar` behavior so Host mode (`/`) keeps the sidebar toggle and SidebarHead continuity.
- `hexokit/ui/dialogs-and-state`: (modify) Update `ServerDialogs` kill fallback and unified `useCreateWorkspace` lifecycle.
- `hexokit/api-and-sockets`: (modify) Document additive `windowId` on `POST /api/servers` and additive `defaultWindowId` / `path` on `GET /api/servers`.
- `hexokit/architecture/tmux-runner`: (modify) Document `CreateSessionWithID` and `SessionInfo.ActiveWindowID`.

## Impact

- **Backend**: `app/backend/internal/tmux/tmux.go` (+ tests), `app/backend/api/servers.go` (+ tests).
- **Frontend routing & state**: `app/frontend/src/lib/last-window-per-server.ts`, `app/frontend/src/lib/navigation.ts`, `app/frontend/src/hooks/use-create-workspace.ts`, `app/frontend/src/hooks/use-dialog-state.ts`, `app/frontend/src/api/client.ts`, `app/frontend/src/types/index.ts`.
- **Frontend UI**: `app/frontend/src/app.tsx`, `app/frontend/src/components/server-dialogs.tsx`, `app/frontend/src/components/host-overview-page.tsx`, `app/frontend/src/components/top-bar.tsx`, `app/frontend/src/components/session-tiles/session-tiles.tsx`, `app/frontend/src/hooks/use-global-palette-actions.ts`, `app/frontend/src/components/sidebar/index.tsx`.
- **Tests & PR evidence**: Go unit tests, Vitest unit tests (including updating existing tests asserting `navigate({ to: "/$server" })` on create or `navigate({ to: "/" })` on kill), Playwright e2e tests, and `just demo` web recordings (desktop + mobile).

## Open Questions

None — all design decisions were resolved during discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Mount `HostOverviewPage` (`/`) inside `<Shell>` with `<Sidebar>` and enable `hasSidebar` in `top-bar.tsx` for `host` mode | Discussed — user explicitly confirmed keeping the sidebar visible on `/` | S:95 R:85 A:95 D:95 |
| 2 | Certain | Auto-switch to a surviving workspace (with toast) when an actively viewed workspace dies externally (`server-gone`), and keep an upgraded `ServerNotFound` (inside `<Shell>` with clickable surviving workspaces) for dead/typo'd URLs | Discussed — user explicitly confirmed this split | S:95 R:90 A:95 D:95 |
| 3 | Certain | Reorder `/` zones to `RECOVERY` (conditional) → `WORKSPACES` → `BOARDS` → `REPOS (HOP)` (conditional) → `HOST HEALTH` → `SERVICES` | Discussed — user explicitly approved the proposed zone order | S:95 R:95 A:95 D:95 |
| 4 | Certain | Auto-expand groups on `/$server` (`SessionTiles`) when `sessions.length <= 3`, or expand the first group when `sessions.length > 3` | Discussed — user approved the proposed auto-expand threshold; preserves manual toggle state across SSE ticks | S:90 R:95 A:90 D:90 |
| 5 | Certain | Return additive `windowId` from `POST /api/servers` and additive `defaultWindowId` + `path` from `GET /api/servers` using existing `new-session` / `list-sessions` invocations | Codebase verified — zero extra tmux subprocesses, fully backward-compatible additive JSON fields | S:90 R:90 A:95 D:95 |
| 6 | Confident | Track workspace MRU client-side in `localStorage` (`hexokit-recent-servers`) with adjacent sidebar-order fallback, excluding infra servers (`!isInfraServer(name)`) | Matches `hexokit-last-window:<server>` pattern (Constitution II — no backend persistence) and prevents deleting the last real workspace from dumping users into `rk-daemon` | S:85 R:95 A:90 D:85 |
| 7 | Confident | In `shell` boot mode, await `POST /api/servers` (~30ms) before navigating directly to `/$server/$windowId` so Back history stays clean and failed creates never strand on `ServerNotFound` | Standard optimistic-toast + local tmux latency pattern; `agent`/`operator` modes still show `ServerWaiting` while spawning | S:80 R:90 A:90 D:85 |
| 8 | Confident | Unify all 4 workspace-create call sites onto `useCreateWorkspace` and route dialog tab/group kills through `computeKillRedirect` (extended to sibling groups) | Eliminates 4x duplicated create logic and fixes dialog-kill bypass of sibling-tab fallback | S:85 R:90 A:95 D:90 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
