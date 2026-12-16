# Plan: Workspace Tab Landing & Host Overview Sidebar

**Change**: 261216-8ks4-workspace-tab-landing-host-sidebar
**Intake**: `intake.md`

## Requirements

### Backend: Server API & Tmux Runner

#### R1: Initial Window ID on Workspace Creation
`POST /api/servers` (`handleServerCreate`) MUST return the newly birthed workspace's initial tmux window ID (`@N`) in the 201 JSON response as an additive `"windowId"` field, captured from `tmux new-session -d -P -F "#{window_id}"` without adding an extra subprocess. `tmux.CreateSession` SHALL retain its existing `error`-returning signature for existing callers, delegating to a sibling `tmux.CreateSessionWithID(name, cwd, server string) (string, error)` helper.

- **GIVEN** a client POSTs `/api/servers` with `{"name": "api", "cwd": "~/code/api"}`
- **WHEN** `tmux new-session` creates the server and its initial session/window
- **THEN** the response is `201 Created` containing `{"ok": true, "group": "api", "color": "...", "windowId": "@0"}` (or the actual `@N` returned by tmux)
- **AND** existing callers of `tmux.CreateSession` continue to compile and behave identically

#### R2: Default Window ID and Path on Server List
`GET /api/servers` (`handleServersList`) MUST include additive `defaultWindowId` and `path` fields on each `serverInfo` entry, sourced from the `tmux.ListSessions` call it already runs (zero extra subprocesses). `tmux.SessionInfo` SHALL gain `ActiveWindowID string` (`json:"activeWindowId,omitempty"`), populated by inserting `#{window_id}` before `#{session_path}` in `sessionListFormat()` while keeping `#{session_path}` last and preserving backward-compatible parsing for 10- and 11-field rows in `parseSessions` and `buildSessionFacts`.

- **GIVEN** a live tmux workspace `"work"` with at least one visible session whose active window is `@2` and session path is `/home/u/code/work`
- **WHEN** a client requests `GET /api/servers`
- **THEN** the `"work"` entry includes `"defaultWindowId": "@2"` and `"path": "/home/u/code/work"` alongside `name`, `sessionCount`, `windowCount`, `rank`, `ephemeral`, `protected`, `managed`, and `agent_preset`
- **AND** when `ListSessions` returns an error or zero sessions for a server, `defaultWindowId` and `path` are omitted with no 5xx error

### Frontend: Direct Tab Landing & Navigation Fallbacks

#### R3: Unified Workspace Creation Lands Directly in Tab View
All workspace-creation entry points (`NewSheetHost`, `WorkspaceLauncherOverlay` / `⌘N`, `HostOverviewPage` dialog + `Repos (hop)`, and palette `Hop: Open Repo…`) SHALL route through a single `useCreateWorkspace` hook supporting `(name, cwd, bootMode?)`.
- In `"shell"` mode (default), the hook MUST await `createWorkspace(name, cwd)` and, on success, call `markServerPending(name)`, `refreshServers()`, and navigate directly to `/$server/$window` using the returned `windowId` (falling back to bare `/$server` only when `windowId` is absent). On failure, it MUST roll back the optimistic ghost and toast the error without navigating away from the current route.
- In `"agent"` or `"operator"` mode, the hook MUST call `markServerPending(name)` and navigate to `/$server` (showing `ServerWaiting`), create the workspace, spawn the agent (`spawnRiff`) or operator (`startOperator`), call `refreshServers()`, and navigate with `replace: true` straight to `/$server/$spawnedWindowId`. If agent/operator spawn fails, it MUST toast the error and fall back (`replace: true`) to `/$server/$initialWindowId` when available.

- **GIVEN** a user creates a new workspace `"billing"` in default shell mode from `⌘N`, `NewSheet`, Host Overview, or `Hop: Open Repo…`
- **WHEN** `POST /api/servers` succeeds with `windowId: "@0"`
- **THEN** the router navigates directly to `/billing/0` without pushing an intermediate `/billing` Workspace Overview history entry
- **AND** if `POST /api/servers` fails with 409 Conflict, the user stays on their current page and receives an error toast (never stranded on `ServerNotFound`)

- **GIVEN** a user creates a new workspace `"billing"` with `bootMode: "agent"`
- **WHEN** workspace creation succeeds with `windowId: "@0"` and `spawnRiff` fails
- **THEN** the UI shows an error toast and navigates (`replace: true`) to `/billing/0` instead of stranding on the overview

#### R4: Cold-Switch Resolution Uses `defaultWindowId`
`resolveServerLandingWindow` in `lib/last-window-per-server.ts` MUST accept an optional `defaultWindowId?: string | null` parameter and fall back to it when neither `remembered` nor `sessions` yields a window ID. All server-switch call sites (`Sidebar`, `HostOverviewPage`, `AppShell`, `WorkspaceLauncherOverlay` jump, `ServerDialogs` kill-fallback) SHALL pass the target server's `defaultWindowId`.

- **GIVEN** a user is on `/` (where user workspaces are not SSE-attached) and clicks workspace `"alpha"` which has never been visited (`readLastWindow("alpha") === null`) and has `defaultWindowId: "@0"`
- **WHEN** `handleSwitchServer("alpha")` runs
- **THEN** the router navigates directly to `/alpha/0` instead of bare `/alpha`

#### R5: Workspace Deletion & External Exit Switch to Surviving Workspace Tab
The client SHALL record recently visited workspaces in `localStorage` (`hexokit-recent-servers`, capped at 20, try/catch-noop) alongside `hexokit-last-window:<server>`. A pure helper `resolveFallbackWorkspace({ killedServer, servers, recentServers })` MUST select the next workspace from surviving non-infra servers (`s.name !== killedServer && !isInfraServer(s.name)`) by preferring: (1) the most-recently-visited surviving candidate in `recentServers`, else (2) the adjacent candidate in `servers` order (next sibling after `killedServer`, or previous sibling if last), else (3) `null`.
- When `ServerDialogs` kills `currentServer` (normal or protected force-kill), it MUST resolve the fallback workspace, navigate (`replace: true`) directly to its landing tab (via `resolveServerLandingWindow` with `defaultWindowId`) or `/` when none remain, and display a toast naming the switch (`Killed "<target>" — switched to "<next>"`).
- When an actively viewed workspace disappears externally (`wasLiveServerRef` was `true` for that `server` and `serverView === "not-found"`), `AppShell` MUST auto-navigate (`replace: true`) to the fallback workspace's landing tab (or `/` when none remain) and display a toast (`Workspace "<server>" closed — switched to "<next>"`, or `Workspace "<server>" closed`).

- **GIVEN** workspaces `["alpha", "beta", "rk-daemon"]` where the user previously visited `"alpha"` and is now viewing `"beta"`
- **WHEN** the user kills `"beta"` via `ServerDialogs`
- **THEN** the app navigates (`replace: true`) directly to `"alpha"`'s landing tab and toasts `Killed "beta" — switched to "alpha"`

- **GIVEN** `"alpha"` is the only non-infra workspace alongside `"rk-daemon"`
- **WHEN** the user kills `"alpha"`
- **THEN** `resolveFallbackWorkspace` excludes `"rk-daemon"` and returns `null`, navigating to `/`

- **GIVEN** the user is viewing live workspace `"beta"` (`wasLiveServerRef === true`) and `"beta"` exits externally (`server-gone`)
- **WHEN** the refreshed server list omits `"beta"`
- **THEN** `AppShell` navigates (`replace: true`) to `"alpha"`'s landing tab and toasts `Workspace "beta" closed — switched to "alpha"`

#### R6: Tab and Group Kill Redirect Checks Sibling Groups
`computeKillRedirect` (`lib/navigation.ts`) MUST accept surviving sessions/order across the current workspace and fall back from surviving tabs in the killed tab's group to the active/first surviving tab in the next surviving group in `sessionOrder` before returning `{ to: "dashboard" }`. Dialog-initiated tab and group kills (`use-dialog-state.ts`) MUST NOT bypass `computeKillRedirect` with an unconditional `navigate("/$server")`.

- **GIVEN** workspace `"work"` has group `"api"` (2 tabs: `@0`, `@1`) and group `"web"` (1 tab: `@2`)
- **WHEN** the user kills `@0` via the kill confirmation dialog
- **THEN** the app redirects to `/work/1` (sibling tab in `"api"`) instead of `/work`

- **GIVEN** workspace `"work"` has group `"api"` (1 tab: `@0`) and group `"web"` (1 tab: `@2`)
- **WHEN** the user kills `@0` (or kills group `"api"`)
- **THEN** `computeKillRedirect` returns `{ to: "window", session: "web", windowId: "@2" }` and the app redirects to `/work/2` instead of `/work`

### Frontend: Host Overview, Workspace Overview & Not Found Surfaces

#### R7: Persistent Sidebar & Reordered, Enriched Host Overview (`/`)
`HostOverviewPage` (`/`) MUST render inside `<Shell>` with `<Sidebar currentServer={null} ... />` and `<StatusBar window={null} server={null} isConnected={hostConnected} showSidebarRail={sidebarOpen} ... />`, registering its sidebar toggle via `useRegisterTopBarSlot` (mirroring `BoardPage`). `RootTopBar` (`top-bar.tsx`) SHALL keep `hasSidebar = true` in `host` mode so the sidebar toggle and `SidebarHead` remain continuous across every route.
- Host Overview zones MUST render in user-intent order:
  1. `Recovery` (conditional — only when pre-shutdown offers exist)
  2. `Workspaces`
  3. `Boards`
  4. `Repos (hop)` (conditional)
  5. `Host Health`
  6. `Services`
- Each workspace tile in `Workspaces` MUST show its workspace color indicator (from `useWorkspaceColors`), group and tab counts (`{sessionCount} group(s) · {windowCount} tab(s)` instead of `{sessionCount} sess`), and abbreviated `path` when present.

- **GIVEN** a user navigates to `/` on desktop or mobile
- **WHEN** `HostOverviewPage` renders
- **THEN** the persistent sidebar (desktop grid / mobile drawer) and top-bar sidebar toggle are mounted and functional
- **AND** the `Workspaces` section (preceded only by conditional `Recovery`) appears above `Boards`, `Repos (hop)`, `Host Health`, and `Services`
- **AND** each workspace tile displays its color indicator, `{N} group(s) · {M} tab(s)` count, and abbreviated path when present

#### R8: Upgraded `ServerNotFound` Inside Shell
When a user opens a dead or typo'd `/$server` URL (`wasLiveServerRef.current === false` and `serverView === "not-found"`), `AppShell` MUST render `ServerNotFound` inside `<Shell>` (preserving the sidebar and status bar) and include clickable quick-jump buttons for surviving non-infra workspaces alongside the `"Go to Host Overview"` link.

- **GIVEN** workspaces `["alpha", "beta"]` are running and the user navigates directly to `/nonexistent`
- **WHEN** `serversLoaded` becomes `true`
- **THEN** `ServerNotFound` renders inside `<Shell>` with the sidebar visible and quick-jump buttons for `"alpha"` and `"beta"` that navigate straight to their landing tabs

#### R9: Auto-Expanded Groups & Updated Copy on Workspace Overview (`/$server`)
`SessionTiles` (`/$server`) MUST default-expand groups when entering a workspace: expand all groups when `sessions.length <= 3`, or expand the first group when `sessions.length > 3`, while preserving manual user collapse/expand overrides across SSE updates (resetting only when `server` changes). Group subtitle copy SHALL read `{N} tab(s)` instead of `{N} window(s)`.

- **GIVEN** a user opens `/$server` on a workspace with 2 groups
- **WHEN** `SessionTiles` renders
- **THEN** both groups start expanded (`aria-expanded="true"`) with their tab tiles immediately clickable
- **AND** if the user manually collapses one group, subsequent SSE snapshot updates do not re-expand it
- **AND** each group header displays `1 tab` / `2 tabs` (not `window(s)`)

### Design Decisions

#### Zero-extra-subprocess landing IDs on `/api/servers`
**Decision**: Extend `sessionListFormat()` with `#{window_id}` before `#{session_path}` and capture `#{window_id}` from `new-session -d -P -F "#{window_id}"` in `CreateSessionWithID`.
**Why**: `handleServersList` already invokes `ListSessions` per server and `handleServerCreate` already invokes `new-session`; adding format tokens eliminates cold-switch and post-create bounces to `/$server` with zero added subprocess latency.
**Rejected**: Fetching `GET /api/sessions?server=...` client-side on every switch or polling after create — adds an extra HTTP round-trip and flashes intermediate overview states.
*Introduced by*: 261216-8ks4-workspace-tab-landing-host-sidebar

#### Client-side workspace MRU with infra exclusion
**Decision**: Store a 20-entry `hexokit-recent-servers` MRU list in `localStorage` and filter `!isInfraServer(name)` in `resolveFallbackWorkspace`.
**Why**: Matches Constitution II (disposable daemon; viewer navigation history is client-owned like `hexokit-last-window:*`) and ensures deleting the last user workspace lands on `/` rather than stranding the user inside `rk-daemon`.
**Rejected**: Storing last-visited workspace in a tmux server option — mixes per-viewer navigation state into shared multi-viewer tmux state.
*Introduced by*: 261216-8ks4-workspace-tab-landing-host-sidebar

## Tasks

### Phase 1: Backend API & Tmux Runner

- [x] T001 Add `ActiveWindowID` to `SessionInfo` (`#{window_id}` before `#{session_path}` in `sessionListFormat()` with backward-compatible 10/11/12-field parsing in `parseSessions` and `buildSessionFacts`) and add `CreateSessionWithID` in `app/backend/internal/tmux/tmux.go` and `app/backend/internal/tmux/session_facts.go`, with Go unit tests in `app/backend/internal/tmux/tmux_test.go` <!-- R1 --> <!-- R2 -->
- [x] T002 Wire `CreateSessionWithID` into `tmuxOps` (`app/backend/api/router.go`), return `windowId` from `handleServerCreate` and `defaultWindowId` + `path` from `handleServersList` in `app/backend/api/servers.go`, and add/update Go tests in `app/backend/api/servers_test.go` and `app/backend/api/sessions_test.go` <!-- R1 --> <!-- R2 -->

### Phase 2: Frontend Navigation Core & Client Types

- [x] T003 [P] Extend `ServerInfo` (`defaultWindowId?`, `path?`) and `createServer` return type (`windowId?`) in `app/frontend/src/api/client.ts` (and `createWorkspace` in `app/frontend/src/hooks/use-workspace-colors.ts`) <!-- R1 --> <!-- R2 -->
- [x] T004 [P] Extend `resolveServerLandingWindow` with `defaultWindowId`, add `readRecentServers` / `recordRecentServer` / `resolveFallbackWorkspace` in `app/frontend/src/lib/last-window-per-server.ts`, and add unit tests in `app/frontend/src/lib/last-window-per-server.test.ts` <!-- R4 --> <!-- R5 -->
- [x] T005 [P] Extend `computeKillRedirect` in `app/frontend/src/lib/navigation.ts` to fall back across sibling groups in `sessionOrder` before returning `dashboard`, update `app/frontend/src/lib/navigation.test.ts`, and remove the unconditional `onKillComplete` bypass on window/session kills in `app/frontend/src/hooks/use-dialog-state.ts` (and `app/frontend/src/app.tsx`) <!-- R6 -->

### Phase 3: Unified Workspace Creation, Deletion & External Exit

- [x] T006 Refactor `app/frontend/src/hooks/use-create-workspace.ts` into the single unified workspace-create hook supporting `bootMode` (`"shell" | "agent" | "operator"`) with direct `/$server/$window` landing, migrate all 4 call sites (`app/frontend/src/components/new-sheet-host.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/components/host-overview-page.tsx`, `app/frontend/src/hooks/use-global-palette-actions.ts`), and add/update tests (`use-create-workspace.test.tsx`, `new-sheet-host.test.tsx`, `use-global-palette-actions.test.tsx`) <!-- R3 -->
- [x] T007 Update `app/frontend/src/components/server-dialogs.tsx` to redirect killed `currentServer` to `resolveFallbackWorkspace` + `resolveServerLandingWindow` (with toast) and update `app/frontend/src/components/server-dialogs.test.tsx` <!-- R5 -->
- [x] T008 Wire `recordRecentServer`, `defaultWindowId` passing across all switch sites (`app/frontend/src/components/sidebar/index.tsx`, `app/frontend/src/app.tsx`, `app/frontend/src/components/host-overview-page.tsx`), external `server-gone` auto-switch via `wasLiveServerRef`, and `<Shell>`-wrapped `ServerNotFound` with surviving workspace quick-jump buttons in `app/frontend/src/app.tsx` <!-- R4 --> <!-- R5 --> <!-- R8 -->

### Phase 4: Host Overview, Workspace Overview & Verification

- [x] T009 Enable `hasSidebar` for `host` mode in `app/frontend/src/components/top-bar.tsx` and wrap `app/frontend/src/components/host-overview-page.tsx` in `<Shell>` + `<Sidebar currentServer={null} />` + `<StatusBar showSidebarRail={sidebarOpen} />`, reorder zones (`Recovery` → `Workspaces` → `Boards` → `Repos (hop)` → `Host Health` → `Services`), enrich workspace cards (workspace color indicator, `{N} group(s) · {M} tab(s)`, abbreviated path, `defaultWindowId` click landing), and update `app/frontend/src/components/host-overview-page.test.tsx` and `app/frontend/src/components/top-bar.test.tsx` <!-- R4 --> <!-- R7 -->
- [x] T010 Update `app/frontend/src/components/session-tiles/session-tiles.tsx` to auto-expand groups (`<= 3` all expanded, `> 3` first expanded) while preserving manual collapse/expand overrides across SSE ticks and replace `window(s)` with `tab(s)`, updating `app/frontend/src/components/session-tiles/session-tiles.test.tsx` <!-- R9 -->
- [x] T011 Run `just setup` (if needed), `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e` (adding/updating Playwright e2e coverage for workspace create → tab landing, workspace kill → sibling fallback, and `/` sidebar + zone order), and `just build` <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R6 --> <!-- R7 --> <!-- R8 --> <!-- R9 -->

## Execution Order

- T001 blocks T002
- T003, T004, T005 are independent and run in parallel
- T003 + T004 block T006, T007, T008, T009
- T005 blocks T008
- T001–T010 block T011

## Acceptance

### Functional Completeness

- [x] A-001 R1: `POST /api/servers` returns `windowId` (`@N`) captured directly from `tmux new-session -P -F "#{window_id}"` without an extra tmux subprocess
- [x] A-002 R2: `GET /api/servers` returns additive `defaultWindowId` and `path` derived from `ListSessions` without extra tmux subprocesses, and 10/11-field `parseSessions`/`buildSessionFacts` inputs remain backward-compatible
- [x] A-003 R3: Creating a workspace in shell mode from any of the 4 entry points (`NewSheet`, `⌘N` launcher, Host Overview / Hop, palette `Hop: Open Repo…`) navigates directly to `/$server/$window` without landing on `/$server`
- [x] A-004 R3: Creating a workspace in `agent` or `operator` mode lands directly in the spawned tab (`replace: true`), falling back to the initial workspace tab with an error toast if agent/operator spawn fails
- [x] A-005 R4: Clicking an unattached, never-before-visited workspace from `/`, the sidebar, or `⌘N` lands directly on `/$server/$defaultWindowId`
- [x] A-006 R5: Killing `currentServer` via `ServerDialogs` (normal or protected force-kill) navigates (`replace: true`) to the MRU or adjacent surviving non-infra workspace's landing tab with a descriptive toast, falling back to `/` only when zero non-infra workspaces remain
- [x] A-007 R5: When an actively viewed workspace dies externally (`server-gone`), `AppShell` auto-switches (`replace: true`) to the fallback workspace's landing tab (or `/`) with a toast
- [x] A-008 R6: Killing a tab or group (via dialog or external tmux action) redirects to a surviving tab in the same group, else a surviving tab in a sibling group of the same workspace, before falling back to `/$server`
- [x] A-009 R7: `/` (`HostOverviewPage`) renders inside `<Shell>` with a working `<Sidebar>`, continuous top-bar sidebar toggle, zones ordered `Recovery` → `Workspaces` → `Boards` → `Repos (hop)` → `Host Health` → `Services`, and workspace tiles displaying color indicator, `groups · tabs`, and abbreviated path
- [x] A-010 R8: Opening a dead/typo'd `/$server` URL renders `ServerNotFound` inside `<Shell>` with the sidebar visible and clickable quick-jump buttons for surviving non-infra workspaces
- [x] A-011 R9: `/$server` (`SessionTiles`) auto-expands all groups when `sessions.length <= 3` (or the first group when `> 3`), preserves manual collapse/expand toggles across SSE updates, and displays `tab(s)` copy

### Behavioral Correctness

- [x] A-012 R3: A failed `POST /api/servers` in shell mode rolls back the ghost and toasts an error while leaving the user on their current route (never stranding on `ServerNotFound`)
- [x] A-013 R5: `resolveFallbackWorkspace` never selects `rk-daemon` or `rk-test-*` infra servers as a kill/exit fallback destination

### Scenario Coverage

- [x] A-014 R1: Go unit tests cover `CreateSessionWithID`, `parseSessions` 10/11/12-field compatibility, `buildSessionFacts`, and `GET/POST /api/servers` additive fields
- [x] A-015 R5: Vitest unit tests cover `resolveServerLandingWindow` with `defaultWindowId`, `resolveFallbackWorkspace`, `computeKillRedirect` sibling-group fallback, `useCreateWorkspace`, `ServerDialogs`, `HostOverviewPage`, and `SessionTiles`
- [x] A-016 R7: Playwright e2e tests verify workspace create → tab landing, workspace kill → surviving workspace tab fallback, and `/` persistent sidebar + zone ordering

### Edge Cases & Error Handling

- [x] A-017 R7: On `/` with zero surviving workspaces or unattached workspaces, `HostOverviewPage` renders cleanly without render loops or missing-field crashes when `windowCount`, `defaultWindowId`, or `path` is absent

### Code Quality

- [x] A-018 Pattern consistency: Go backend uses `exec.CommandContext` with timeouts and passes `just lint` + `just test-backend`; frontend passes `tsc --noEmit`, `just test-frontend`, `just test-e2e`, and `just build` with no duplicated workspace-create flows

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/top-bar.tsx:966` (`hasSidebar = true`) — now unconditionally true across all modes; dead `!hasSidebar` branches in `TopBar` can be simplified in a follow-up cleanup.
- `app/frontend/src/components/create-workspace-dialog.tsx` — only consumed by `HostOverviewPage`'s `+ New workspace` button; could be retired if that trigger moves to `WorkspaceLauncherOverlay` / `NewSheet`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Insert `#{window_id}` at field index 10 (before `#{session_path}` at index 11) in `sessionListFormat()` | Preserves `session_path` last (paths may contain delimiter) and keeps existing 10/11-field test fixtures passing without modification | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `tmux.CreateSession` signature unchanged and add `CreateSessionWithID` | Avoids churning unrelated CLI/test callers outside `/api/servers` | S:95 R:95 A:95 D:95 |
| 3 | Confident | Track manual collapse/expand overrides in `SessionTiles` as `Record<string, boolean>` where `undefined` uses the auto-expand default (`sessions.length <= 3 \|\| index === 0`) and resets on `server` change | Cleanly respects user clicks across SSE ticks without needing `useEffect` sync loops | S:90 R:95 A:95 D:90 |

3 assumptions (2 certain, 1 confident, 0 tentative).
