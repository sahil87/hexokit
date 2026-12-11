# Plan: Sync Left-Panel State & Pane Sizes Across Desktop Hosts

**Change**: 261211-8apx-sync-sidebar-panes-across-hosts
**Intake**: `intake.md`

## Requirements

### Desktop Shell & Viewer Prefs Store: Left-Panel Layout Keys

#### R1: Desktop Store Schema, Validation, and Broadcast Routing for Left-Panel Keys
`app/desktop/src/prefs.ts` and `app/frontend/src/lib/viewer-prefs.ts` MUST support 13 additional optional keys in `viewer`:
- `sidebarSectionBoards`, `sidebarSectionServer`, `sidebarSectionPane`, `sidebarSectionHost`: booleans (`typeof value === "boolean"`)
- `panelBoardsOpen`, `panelServerOpen`, `panelWindowOpen`, `panelHostOpen`: booleans (`typeof value === "boolean"`)
- `panelBoardsHeight`, `panelWindowHeight`, `panelHostHeight`: finite numbers clamped to `{ min: 48, max: 1200 }` and rounded via `Math.round`
- `panelServerHeight`: finite number clamped to `{ min: 50, max: 1200 }` and rounded via `Math.round`
- `sessionsScope`: `"all" | "current"`

`prefChangeChannels` in `app/desktop/src/prefs.ts` MUST route all 13 new `viewer.*` keys to `"prefs:viewer-changed"` so older `v3.25.7` pages never mistake a left-panel layout update for a `sidebarOpen` broadcast.

- **GIVEN** a desktop `prefs.json` store
- **WHEN** `setPref` or `seedViewerPrefs` is called with any of the 13 left-panel keys
- **THEN** valid booleans, clamped/rounded heights, and `"all" | "current"` scope values persist in `prefs.viewer` and emit `"prefs:viewer-changed"`, while invalid values are rejected without modifying existing keys.

#### R2: Viewer Prefs Store Seeding, Caching, and Older-Shell Fallback
`app/frontend/src/lib/viewer-prefs-cache.ts` and `app/frontend/src/lib/viewer-prefs-store.ts` MUST map the 13 left-panel `localStorage` keys to their `ViewerPrefKey` counterparts:
- `"hexokit-sidebar-section-boards"` ↔ `"sidebarSectionBoards"`
- `"hexokit-sidebar-section-server"` ↔ `"sidebarSectionServer"`
- `"hexokit-sidebar-section-pane"` ↔ `"sidebarSectionPane"`
- `"hexokit-sidebar-section-host"` ↔ `"sidebarSectionHost"`
- `"hexokit-panel-boards"` ↔ `"panelBoardsOpen"`
- `"hexokit-panel-server"` ↔ `"panelServerOpen"`
- `"hexokit-panel-window"` ↔ `"panelWindowOpen"`
- `"hexokit-panel-host"` ↔ `"panelHostOpen"`
- `"hexokit-panel-boards-height"` ↔ `"panelBoardsHeight"`
- `"hexokit-panel-server-height"` ↔ `"panelServerHeight"`
- `"hexokit-panel-window-height"` ↔ `"panelWindowHeight"`
- `"hexokit-panel-host-height"` ↔ `"panelHostHeight"`
- `"hexokit-panel-sessions-scope"` ↔ `"sessionsScope"`

When `sharesNotificationsAndOpacity` is true (`onViewerChange` subscription active), `readViewerSeed` SHALL include any present valid local values for these 13 keys, and `cacheViewerPrefs` SHALL write confirmed values to `localStorage` and notify in-tab `localStorage` subscribers. If an older desktop shell (`v3.26.0`–`v3.35.0`) rejects a `seed` or `set` containing any of the 13 new keys, `viewer-prefs-store.ts` MUST set `sharesSidebarLayout = false`, retry `seedShellViewerPrefs` with only the 5 original viewer keys (`terminalFontSize`, `sidebarOpen`, `sidebarWidth`, `shellNotifications`, `quakeOpacity`), and invoke the local `localStorage` fallback on rejected writes. `useLocalStorageBoolean` and `useLocalStorageEnum` MUST read and write mapped keys through `useViewerPrefs()` and `writeViewerPref()` when `confirmed !== null && sharesSidebarLayout`.

- **GIVEN** two hosts connected in a capable desktop shell
- **WHEN** a user toggles a sidebar section, collapses a panel, or flips the `ALL`/`CUR` scope chip on host A
- **THEN** `prefs.json` updates and host B immediately reflects the new section visibility, panel open state, and sessions scope.
- **GIVEN** a newer SPA running inside an older `v3.26.0`–`v3.35.0` desktop shell whose `prefs.ts` rejects the 13 new keys
- **WHEN** the store connects and the user toggles a section or panel
- **THEN** the 5 original viewer keys still seed into `prefs.json` and the 13 new keys gracefully fall back to per-origin `localStorage`.

### Frontend Sidebar: Resizable Panes and Synchronized Heights

#### R3: Vertically Resizable Sidebar Panes with Synchronized Heights
`CollapsiblePanel` (`app/frontend/src/components/sidebar/collapsible-panel.tsx`) MUST synchronize its height with `viewer.effective[heightViewerKey]` (when `heightStorageKey` maps to `panelBoardsHeight`, `panelServerHeight`, `panelWindowHeight`, or `panelHostHeight` and `confirmed !== null && sharesSidebarLayout`) and update reactively when `viewer.effective` or `localStorage[heightStorageKey]` changes. `CollapsiblePanel` MUST support an `autoHeightWhenUnset?: boolean` prop: when `autoHeightWhenUnset` is true and no persisted height exists (or when `isMobile` is true), the panel SHALL render with `maxHeight: isOpen ? "${defaultHeight}px" : "0px"` so it hugs its content height until the user drags its resize handle; once a height is persisted (on desktop), it SHALL render with `height: isOpen ? "${clampedHeight}px" : "0px"` and internal vertical scroll (`overflow-y-auto` + `rk-scroll-fade-bottom`). `BoardsSection`, `WindowPanel` ("Pane"), and `HostPanel` ("Host") MUST pass `resizable`, `minHeight={48}`, and `autoHeightWhenUnset` to `CollapsiblePanel` (while `ServerPanel` keeps `resizable`, `defaultHeight={50}`, `minHeight={50}`, `mobileHeight={50}`). `CollapsiblePanel`'s drag handle and corner handle MUST call `e.currentTarget.setPointerCapture?.(e.pointerId)` on pointerdown.

- **GIVEN** the desktop sidebar with Boards, Workspaces, Pane, or Host open
- **WHEN** the user drags a panel's horizontal resize handle (or Workspaces' 2-axis corner handle)
- **THEN** the panel resizes live, persists its clamped height to `viewer.panel*Height` (and `localStorage`), and any other connected host in the desktop app updates that panel's height to match.

#### R4: Hardened Sidebar Width Drag Across Iframes/Web Tiles and Board Routes
A shared `useSidebarResize` hook (`app/frontend/src/hooks/use-sidebar-resize.tsx`) MUST own the desktop sidebar width drag state (`isDragging`), pointer-capture (`e.currentTarget.setPointerCapture?.(e.pointerId)` on pointerdown, released on pointerup/pointercancel), transient overlay occlusion (`useOccludes("transient", isDragging)` so native Electron `WebContentsView` web tiles hide during the drag), unmount listener/cursor cleanup, and the `<SidebarResizeHandle>` element. Both `AppShell` (`app/frontend/src/app.tsx`) and `BoardPage` (`app/frontend/src/components/board/board-page.tsx`) MUST wire `useSidebarResize` into `<Shell>` (`sidebarResizing`, `sidebarResizeHandle`), pass `onSidebarResizeStart` to `<Sidebar>`, and apply `pointer-events-none select-none` on `<main>` while `isDragging` is true so `code` and `web` iframes cannot steal pointer events mid-drag.

- **GIVEN** a terminal route with an open `code` iframe or native `WebContentsView` web tile, or a `/board/$name` route
- **WHEN** the user drags the `Resize sidebar` separator to the right into the content area and releases
- **THEN** pointer events are not swallowed by the iframe or native web tile, `persistSidebarWidth` commits the new width to `viewer.sidebarWidth`, and switching hosts in the desktop app preserves the new width.

### Design Decisions

#### Auto-Height Until First Resize on Boards, Pane, and Host Panels
**Decision**: Add `autoHeightWhenUnset?: boolean` to `CollapsiblePanel` and enable it on `BoardsSection`, `WindowPanel` ("Pane"), and `HostPanel` ("Host"), while keeping `ServerPanel` ("Workspaces") at its fixed `defaultHeight={50}` / `mobileHeight={50}`.
**Why**: `BoardsSection`, `WindowPanel`, and `HostPanel` have variable or compact content heights (e.g. 2 rows in Boards = ~48px, 4 metric rows in Host = ~76px). Forcing a fixed 200px height box before the user has ever dragged the handle would insert empty dead space in the sidebar and break existing layout expectations. With `autoHeightWhenUnset`, those panels hug their natural content up to `maxHeight: 200px` until a user-dragged or host-synced height is present, at which point they switch to the exact pixel `height` with internal scroll.
**Rejected**: Setting a fixed pixel height on Boards/Pane/Host by default (wastes vertical space in the Groups tree when Boards has only 2 rows) or keeping Boards/Pane/Host non-resizable (violates user requirement to make all sidebar panes resizable and synced).
*Introduced by*: 261211-8apx-sync-sidebar-panes-across-hosts

## Tasks

### Phase 1: Setup

- [x] T001 Extend `app/desktop/src/prefs.ts` and `app/desktop/src/prefs.test.ts` with the 13 left-panel `viewer.*` keys (`sidebarSectionBoards`, `sidebarSectionServer`, `sidebarSectionPane`, `sidebarSectionHost`, `panelBoardsOpen`, `panelServerOpen`, `panelWindowOpen`, `panelHostOpen`, `panelBoardsHeight`, `panelServerHeight`, `panelWindowHeight`, `panelHostHeight`, `sessionsScope`), validation/clamping bounds, and `"prefs:viewer-changed"` broadcast routing <!-- R1 -->
- [x] T002 Extend `app/frontend/src/lib/viewer-prefs.ts`, `app/frontend/src/lib/viewer-prefs-cache.ts`, `app/frontend/src/lib/viewer-prefs-store.ts`, and `app/frontend/src/lib/viewer-prefs-store.test.tsx` with the 13 left-panel keys, storage-key mappings, cache notification, and older-shell seed/write fallback (`sharesSidebarLayout`) <!-- R1, R2 -->

### Phase 2: Core Implementation

- [x] T003 Update `app/frontend/src/hooks/use-local-storage-boolean.ts` and `app/frontend/src/hooks/use-local-storage-enum.ts` (and their unit tests in `app/frontend/src/hooks/use-sidebar-sections.test.ts` and `app/frontend/src/hooks/use-local-storage-enum.test.ts`) to read and write mapped left-panel keys through `useViewerPrefs` and `writeViewerPref` <!-- R2 -->
- [x] T004 Update `app/frontend/src/components/sidebar/collapsible-panel.tsx` and `app/frontend/src/components/sidebar/collapsible-panel.test.tsx` with reactive viewer-prefs height sync, `autoHeightWhenUnset`, and handle pointer capture, and enable `resizable` on `app/frontend/src/components/sidebar/boards-section.tsx`, `app/frontend/src/components/sidebar/status-panel.tsx`, and `app/frontend/src/components/sidebar/host-panel.tsx` <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T005 Extract `app/frontend/src/hooks/use-sidebar-resize.tsx` with pointer capture, `useOccludes("transient", isDragging)`, and `<main>` `pointer-events-none` during drag, wire it into `app/frontend/src/app.tsx` and `app/frontend/src/components/board/board-page.tsx`, and add cross-host left-panel sync coverage in `app/desktop/tests/e2e/viewer-prefs.spec.ts` <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/desktop/src/prefs.ts` validates, clamps, and persists all 13 left-panel `viewer.*` keys and routes them to `"prefs:viewer-changed"`
- [x] A-002 R2: `viewer-prefs.ts`, `viewer-prefs-cache.ts`, and `viewer-prefs-store.ts` parse, seed, cache, and sync the 13 left-panel keys, falling back cleanly on older shells (`v3.26.0`–`v3.35.0`)
- [x] A-003 R2: `useLocalStorageBoolean` and `useLocalStorageEnum` sync mapped left-panel section visibility, panel open/closed state, and `ALL`/`CUR` sessions scope across hosts via `useViewerPrefs`
- [x] A-004 R3: `CollapsiblePanel` reactively syncs panel heights via `useViewerPrefs`, supports `autoHeightWhenUnset`, captures pointers on drag, and `BoardsSection`, `WindowPanel`, and `HostPanel` are vertically resizable
- [x] A-005 R4: `useSidebarResize` captures pointers, registers transient occlusion during drag, disables `<main>` pointer events while dragging, and mounts the sidebar resize handle on both `AppShell` and `BoardPage`

### Behavioral Correctness

- [x] A-006 R3: `BoardsSection`, `WindowPanel`, and `HostPanel` hug their natural content height (`maxHeight: 200px`) before being resized and switch to explicit pixel `height` with scroll once resized or synced
- [x] A-007 R4: Dragging the sidebar resize handle across an adjacent content area commits the final width on release and syncs across hosts

### Scenario Coverage

- [x] A-008 R1: `app/desktop/src/prefs.test.ts` covers round-tripping, clamping, invalid-value rejection, and `"prefs:viewer-changed"` routing for the 13 left-panel keys
- [x] A-009 R2: `app/frontend/src/lib/viewer-prefs-store.test.tsx` covers seeding, live updates, and older-shell fallback for the new left-panel keys
- [x] A-010 R3: `app/frontend/src/components/sidebar/collapsible-panel.test.tsx` covers `autoHeightWhenUnset` and reactive viewer-prefs height updates
- [x] A-011 R4: `app/desktop/tests/e2e/viewer-prefs.spec.ts` verifies that left-panel section toggles, panel collapse states, panel heights, and sessions scope sync across warm hosts in the desktop app

### Edge Cases & Error Handling

- [x] A-012 R2: An older desktop shell rejecting unknown `viewer.*` keys on `prefs:seed` still receives the 5 legacy viewer keys and falls back to `localStorage` for the new keys without throwing or reverting UI edits

### Code Quality

- [x] A-013 Pattern consistency: New code follows naming and structural patterns of surrounding code
- [x] A-014 No unnecessary duplication: Shared sidebar resize logic lives in `use-sidebar-resize.tsx` and shared viewer-pref key mappings live in `viewer-prefs.ts` / `viewer-prefs-cache.ts`
- [x] A-015 Type safety: Frontend code uses type narrowing over type assertions (`as` casts avoided)
- [x] A-016 Test intent comments: Modified Playwright e2e tests in `app/desktop/tests/e2e/viewer-prefs.spec.ts` carry updated Proves/Steps JSDoc comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/hooks/use-sessions-scope.ts:7-14` (`SESSIONS_SCOPE_KEY`, `SESSIONS_SCOPES`, `SessionsScope`) — Now defined in `app/frontend/src/lib/viewer-prefs.ts` and `app/frontend/src/lib/viewer-prefs-cache.ts`; `use-sessions-scope.ts` can re-export or import them directly.
- `app/frontend/src/components/sidebar/status-panel.tsx:24` (`PANE_PANEL_OPEN_STORAGE_KEY`) and `app/frontend/src/hooks/use-sidebar-sections.ts:17-20` (inline `hexokit-sidebar-section-*` strings) — Can reference the canonical storage key constants exported from `app/frontend/src/lib/viewer-prefs-cache.ts`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Make all four optional sidebar panels (`Boards`, `Workspaces`, `Pane`, `Host`) vertically resizable and sync their heights across hosts in `<userData>/prefs.json` | User explicitly confirmed in `/fab-discuss` | S:95 R:90 A:95 D:95 |
| 2 | Certain | Sync the Groups `ALL` / `CUR` scope chip (`sessionsScope`) across hosts in `<userData>/prefs.json` alongside section-rail toggles and panel expansion chevrons | User explicitly confirmed in `/fab-discuss` | S:95 R:90 A:95 D:95 |
| 3 | Certain | Fix sidebar width drag pointer-stealing over iframes/native web tiles via `setPointerCapture`, `useOccludes("transient", isDragging)`, and `<main>` `pointer-events-none`, and mount the handle on `BoardPage` as well | User explicitly approved in `/fab-discuss` | S:90 R:90 A:95 D:95 |
| 4 | Confident | Use `autoHeightWhenUnset` on `Boards`, `Pane`, and `Host` so they hug their natural content height (up to `defaultHeight = 200px` `maxHeight`) until the user drags their resize handle, while `Workspaces` keeps its fixed `50px` default | Prevents empty whitespace in Boards/Pane/Host before the user resizes them and preserves existing unit/e2e layout expectations | S:80 R:90 A:90 D:85 |
| 5 | Confident | Route the 13 new left-panel `viewer.*` keys over `"prefs:viewer-changed"` and fall back to local storage if an older desktop shell (`v3.26.0`–`v3.35.0`) rejects unknown keys on `seed` or `set` | Matches `#1267`'s `onViewerChange` channel rule and guarantees older desktop shells keep seeding/saving the 5 original viewer keys | S:85 R:90 A:95 D:90 |

5 assumptions (3 certain, 2 confident, 0 tentative).
