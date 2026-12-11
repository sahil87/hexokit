# Plan: Keep GROUPS CUR vs ALL Scope Working on Board Routes

**Change**: 261211-hmbu-groups-cur-scope-on-boards
**Intake**: `intake.md`

## Requirements

### UI: Sidebar Groups Scope on Board Routes

#### R1: Scope Workspace Resolution on Board Routes
When `currentServer` is `null` (such as on `/board/$name`), the sidebar's `GROUPS` section MUST resolve a scope workspace (`scopeServer`) using the fallback chain: `localStorage["hexokit-server"]` → `focusedPane?.server` → `servers[0]?.name`, picking the first candidate present in `servers`. When `currentServer` is non-null (a workspace route), `scopeServer` MUST be `currentServer` if present in `servers`, or `null` if absent (preserving the stale-route-param fallback to all workspaces).

- **GIVEN** the user is on a board route (`currentServer === null`) with `servers = [alpha, beta]` and `localStorage["hexokit-server"] = "beta"`
- **WHEN** the sidebar renders with `sessionsScope === "current"` (`CUR`)
- **THEN** `scopeServer` resolves to `"beta"`, only `beta`'s `ServerGroup` renders in `GROUPS` (force-opened without a collapse chevron), and `alpha` is omitted from the tree
- **AND** when `localStorage["hexokit-server"]` is unset or not in `servers`, `scopeServer` falls back to `focusedPane.server` (if in `servers`) and then `servers[0].name`

#### R2: Default Group Expansion and SSE Attachment on Board Routes
When `currentServer` is `null`, `Sidebar` MUST subscribe via `attachServer` to the force-opened `scopeServer` while in `CUR` scope, and `readServerOpen(server)` MUST fall back to `server === (currentServer ?? storedServer)` when no per-server `localStorage["hexokit-panel-sessions-{server}"]` entry exists. Route-active visual state (`ServerPanel` active tile `server`, `ServerGroup.isCurrent`, `currentSessionName`, and `currentWindowId`) MUST remain keyed to the route's `currentServer` (`null` on boards).

- **GIVEN** the user is on a board route (`currentServer === null`) with `sessionsScope === "current"` and `scopeServer === "beta"` whose `hexokit-panel-sessions-beta` key is unset or `"false"`
- **WHEN** `Sidebar` mounts
- **THEN** `attachServer("beta")` is called so `beta`'s sessions stream populates, while `ServerPanel` and `ServerGroup` do not mark `"beta"` as the active route (`isCurrent === false`)

#### R3: Global Command-Palette Scope Toggle and Fold Gating
The `sessions-scope-toggle` command-palette action (`Groups: Show current workspace only` when `all`, `Groups: Show all workspaces` when `current`) MUST be registered in `useGlobalPaletteActions` so it is reachable via `⌘K` on board routes as well as workspace routes, and `Workspace: Fold/Unfold {name} groups` MUST use the resolved `scopeServer` so fold actions are hidden when `CUR` force-opens the single workspace on a board route.

- **GIVEN** the user is on a board route (`/board/$name`) with the sidebar host available
- **WHEN** the user opens the command palette (`⌘K`)
- **THEN** `Groups: Show all workspaces` (when scope is `current`) or `Groups: Show current workspace only` (when scope is `all`) is present and toggles `hexokit-panel-sessions-scope`
- **AND** `Workspace: Fold/Unfold {name} groups` is omitted while `CUR` force-opens a resolved `scopeServer`

### Design Decisions

#### Resolve board-route `CUR` scope from last-active workspace rather than focused board pane
**Decision**: On board routes (`currentServer === null`), resolve the `GROUPS` scope workspace from `localStorage["hexokit-server"]` first, falling back to `focusedPane?.server` and `servers[0]?.name` only when no valid stored workspace exists.
**Why**: Keeps the `GROUPS` tree anchored to the workspace the user came from without unexpected tree swaps when clicking or cycling panes across a multi-workspace board such as `Operators`.
**Rejected**: Primary resolution from `focusedPane.server` — every pane focus change on a cross-workspace board would swap the entire `GROUPS` tree in the left sidebar.
*Introduced by*: 261211-hmbu-groups-cur-scope-on-boards

## Tasks

### Phase 1: Core Implementation

- [x] T001 Add `LAST_SERVER_STORAGE_KEY`, `readStoredServer`, and `resolveScopeServer` to `app/frontend/src/hooks/use-sessions-scope.ts` and unit tests in `app/frontend/src/hooks/use-sessions-scope.test.ts` <!-- R1 -->
- [x] T002 Wire `scopeServer` into `Sidebar` (`app/frontend/src/components/sidebar/index.tsx`) for `currentOnly`, `visibleServers`, `readServerOpen`, and `attachServer` while preserving `currentServer` for route-active highlights <!-- R1, R2 -->
- [x] T003 Move `sessions-scope-toggle` palette action from `app/frontend/src/app.tsx` to `app/frontend/src/hooks/use-global-palette-actions.ts` and align `foldable` with `resolveScopeServer` <!-- R3 -->

### Phase 2: Verification & Tests

- [x] T004 Update and add unit tests in `app/frontend/src/components/sidebar/index.test.tsx` covering board-route `CUR` vs `ALL` scope, fallback chain, `attachServer`, and `readServerOpen` <!-- R1, R2, R3 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `resolveScopeServer` resolves `currentServer` on workspace routes (returning `null` for a stale/unlisted route param) and resolves `storedServer` → `focusedServer` → `servers[0].name` on board routes (`currentServer === null`)
- [x] A-002 R2: `Sidebar` filters `GROUPS` to `scopeServer` in `CUR` mode on board routes, calls `attachServer(scopeServer)`, defaults `readServerOpen` to `currentServer ?? storedServer`, and keeps `ServerPanel` / `ServerGroup.isCurrent` keyed to `currentServer`
- [x] A-003 R3: `useGlobalPaletteActions` registers `sessions-scope-toggle` across Shell routes (including boards) and gates `Workspace: Fold/Unfold {name} groups` using `resolveScopeServer`

### Behavioral Correctness

- [x] A-004 R1: Toggling the `GROUPS` scope chip between `CUR` and `ALL` on a board route narrows the tree to one workspace under `CUR` and shows all workspaces under `ALL`

### Scenario Coverage

- [x] A-005 R1: Unit tests in `use-sessions-scope.test.ts` and `sidebar/index.test.tsx` verify `storedServer`, `focusedPane.server`, and `servers[0].name` fallbacks as well as stale route params

### Edge Cases & Error Handling

- [x] A-006 R1: When `servers` is empty on a board route, `resolveScopeServer` returns `null` and `Sidebar` renders the `"No workspaces"` empty state

### Code Quality

- [x] A-007 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-008 No unnecessary duplication: Existing utilities reused where applicable
- [x] A-009 Type narrowing: Frontend code uses type guards and avoids unsafe `as` casts
- [x] A-010 Comment discipline: Comments state invariants and constraints without narrating history or citing change IDs

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/contexts/session-context.tsx:22` (`SERVER_STORAGE_KEY`) — file-private `"hexokit-server"` constant now duplicated by the exported `LAST_SERVER_STORAGE_KEY` in `app/frontend/src/hooks/use-sessions-scope.ts`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | In `ALL` scope on a board route (`currentServer === null`), `readServerOpen` defaults to `server === (currentServer ?? storedServer)` when no per-server key is stored | Preserves the user's previous workspace expansion when switching to a board while keeping unseeded multi-server unit tests collapsed by default | S:90 R:95 A:95 D:95 |

1 assumptions (1 certain, 0 confident, 0 tentative).
