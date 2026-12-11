# Intake: Keep GROUPS CUR vs ALL Scope Working on Board Routes

**Change**: 261211-hmbu-groups-cur-scope-on-boards
**Created**: 2026-12-11

## Origin

> Left panel issue. When on any board, the "CUR" vs "ALL" setting of GROUPS tab stops working. We end up seeing all workspaces in the tree view on the left no matter what the view setting.

Initiated from a `/fab-discuss` session with a screenshot on the `Conductors` board showing `GROUPS` set to `CUR` yet displaying all workspaces (`HEXOKIT`, `HEXOKIT-2`, `LIFETRACKER`, `ARNOLD`, `FAB_KIT` expanded, `GIG`, etc.).

In discussion, we evaluated three options for what `CUR` should resolve to on a board route (`/board/$name`, where the route has no `$server` URL param so `currentServer` is `null`):
1. Follow the board's focused pane (`focusedPane.server`).
2. Filter to all workspaces participating in the active board.
3. Keep the last-active workspace (`localStorage["hexokit-server"]`) with a fallback chain (`currentServer` → `localStorage["hexokit-server"]` → `focusedPane?.server` → `servers[0]?.name`).

The user selected **Option 3** because it is the simplest, has the least amount of magic, and avoids the UX hazard of Option 1 where clicking or cycling panes on a multi-workspace board (such as `Operators`) would constantly swap the entire `GROUPS` tree out from under the user.

## Why

1. **Broken `CUR` / `ALL` toggle on boards**: On `/board/$name`, `BoardPage` mounts `<Sidebar currentServer={null} currentSession={null} currentWindowId={null} … />`. Because `isCurrentOnlyScope(sessionsScope, currentServer, servers)` checks `currentServer !== null`, `currentOnly` is always `false` on any board route. Clicking the `CUR` / `ALL` chip flips `localStorage["hexokit-panel-sessions-scope"]` and the button text, but the `GROUPS` tree always renders all workspaces.
2. **Unexpected collapse of the workspace the user came from**: In `Sidebar`, `readServerOpen(server)` falls back to `server === currentServer` when no explicit `hexokit-panel-sessions-{server}` key exists in `localStorage`. When navigating from a workspace (e.g. `hexokit`) to a board, `currentServer` becomes `null`, causing `hexokit` to collapse while any workspace with an older `"true"` entry in `localStorage` (e.g. `fab_kit`) remains expanded.
3. **Missing command-palette toggle on board routes**: `Groups: Show current workspace only` / `Groups: Show all workspaces` (`id: "sessions-scope-toggle"`) is currently registered inside `AppShell` (`app/frontend/src/app.tsx`) rather than `useGlobalPaletteActions` (`app/frontend/src/hooks/use-global-palette-actions.ts`), so `⌘K` on a board route lacks the action despite the `GROUPS` scope chip being mounted in the board's sidebar (Constitution V).

## What Changes

### 1. Resolve `scopeServer` for `GROUPS` when `currentServer` is `null`

Export `SERVER_STORAGE_KEY = "hexokit-server"` (or a helper `readStoredServer(): string | null` / `resolveSessionsScopeServer(...)` in `app/frontend/src/hooks/use-sessions-scope.ts`) and resolve the effective workspace for `GROUPS` scope and default expansion (`scopeServer`):

```ts
export const LAST_SERVER_STORAGE_KEY = "hexokit-server";

export function resolveScopeServer(
  currentServer: string | null,
  servers: ReadonlyArray<{ name: string }>,
  storedServer?: string | null,
  focusedServer?: string | null,
): string | null
```

Resolution order (each candidate must exist in `servers` to win):
1. `currentServer` (when non-null and present in `servers` — i.e. `/$server` and `/$server/$window` routes behave identically to today; if `currentServer` is non-null on a server route but not in `servers`, return `null` so a stale/deleted route param still falls back to showing all workspaces).
2. When `currentServer === null` (board routes):
   - `storedServer` (read from `localStorage.getItem("hexokit-server")` inside a `try/catch`) if present in `servers`.
   - `focusedServer` (`useFocusedPane()?.server`) if present in `servers`.
   - `servers[0]?.name ?? null` if `servers` is non-empty.

### 2. Wire `scopeServer` in `Sidebar` (`app/frontend/src/components/sidebar/index.tsx`)

- Compute `scopeServer = resolveScopeServer(currentServer, servers, readStoredServer(), focusedPane?.server)` inside `Sidebar`.
- Use `scopeServer` in:
  - `currentOnly = isCurrentOnlyScope(sessionsScope, scopeServer, servers)`
  - `visibleServers = currentOnly ? servers.filter((s) => s.name === scopeServer) : servers`
  - `readServerOpen(server)` default fallback: `return server === scopeServer;` (so in `ALL` mode on a board, the workspace you came from stays open by default if no explicit `hexokit-panel-sessions-{server}` key is stored).
  - Lazy SSE attachment effect:
    ```ts
    useEffect(() => {
      for (const s of servers) {
        if ((currentOnly && s.name === scopeServer) || readServerOpen(s.name)) {
          attachServer(s.name);
        }
      }
    }, [servers, attachServer, readServerOpen, currentOnly, scopeServer]);
    ```
    This ensures that on a board route, the workspace shown by `CUR` (or default-opened by `scopeServer`) is attached via `attachServer` so its session/window stream populates even if that workspace has no panes on the active board.
- **Keep route-active highlights strictly on `currentServer`**:
  - `ServerPanel` continues to receive `server={currentServer ?? ""}` so no workspace tile in `WORKSPACES` is highlighted as the active route while on a board.
  - `ServerGroup`'s `isCurrent={srvInfo.name === currentServer}`, `currentSessionName`, and `currentWindowId` remain keyed on `currentServer` so the board route does not falsely mark a workspace header or window row as the active page.

### 3. Move `sessions-scope-toggle` Palette Action to `useGlobalPaletteActions`

- In `app/frontend/src/hooks/use-global-palette-actions.ts`:
  - Register `sessions-scope-toggle` (`Groups: Show current workspace only` when `sessionsScope === "all"`, `Groups: Show all workspaces` when `sessionsScope === "current"`) when `sidebarCanMount` is true (or globally alongside `workspaceHeaderActions`), and update `workspaceHeaderActions`'s `foldable` check to use the resolved `scopeServer` (via `useFocusedPane()` + `readStoredServer()`) so `Workspace: Fold/Unfold {name} groups` agrees with the sidebar's chevron visibility on board routes.
- Remove the duplicate `sessionsScopeActions` declaration from `app/frontend/src/app.tsx`.

## Affected Memory

- `run-kit/ui/sidebar`: (modify) Update `Default collapse + persistence`, `Sessions-pane scope`, and `Palette entry` sections to document `scopeServer` resolution on board routes (`currentServer === null` resolves through `localStorage["hexokit-server"]` → `focusedPane.server` → `servers[0].name`) and global palette registration.

## Impact

- `app/frontend/src/hooks/use-sessions-scope.ts` & `app/frontend/src/hooks/use-sessions-scope.test.ts`
- `app/frontend/src/components/sidebar/index.tsx` & `app/frontend/src/components/sidebar/index.test.tsx`
- `app/frontend/src/hooks/use-global-palette-actions.ts`
- `app/frontend/src/app.tsx`
- `docs/memory/run-kit/ui/sidebar.md`

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | On board routes (`currentServer === null`), resolve `scopeServer` via `localStorage["hexokit-server"]` → `focusedPane?.server` → `servers[0]?.name` | Discussed — user explicitly chose Option 3 with this fallback chain for simplicity and zero magic | S:95 R:95 A:95 D:95 |
| 2 | Certain | Keep `ServerPanel` active tile (`server={currentServer ?? ""}`) and `ServerGroup.isCurrent` keyed to route `currentServer` (`null` on boards) | Discussed — user confirmed keeping `WORKSPACES` tile and route highlight honest to the board route while `GROUPS` uses `scopeServer` | S:95 R:95 A:95 D:95 |
| 3 | Certain | When `currentServer !== null` (a workspace route) and that name is absent from `servers` (stale/deleted route param), keep the fallback-to-all behavior (`resolveScopeServer` returns `null`) | Preserves the existing stale-route-param safety contract tested in `sidebar/index.test.tsx` and `use-sessions-scope.test.ts` | S:90 R:95 A:95 D:95 |
| 4 | Certain | Move `sessions-scope-toggle` palette action from `AppShell` (`app.tsx`) to `useGlobalPaletteActions` (`use-global-palette-actions.ts`) | Discussed and required by Constitution V so `⌘K` can toggle `CUR`/`ALL` on board routes as well as workspace routes | S:90 R:95 A:95 D:95 |

4 assumptions (4 certain, 0 confident, 0 tentative, 0 unresolved).
