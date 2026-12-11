# Intake: Sync Left-Panel State & Pane Sizes Across Desktop Hosts

**Change**: 261211-8apx-sync-sidebar-panes-across-hosts
**Created**: 2026-12-11

## Origin

> User reported in `/fab-discuss`:
> "1. I thought recently we added a change that syncs the state of the left panel (how much its extended) across all hexokit servers that were connected to any hexokit desktop session. We did this by marking certain setting as 'desktop' and certain settings as 'host' (i.e. different per host).
> 1) the above is no longer working
> 2) I want even more things from the left panel to behave in a sync manner (synced across all hexokit hosts connected to a desktop). Things like a) The expansion state of the various panes b) The size of various panes. So there's minimal switch when moving acros servers."
>
> User confirmed both design questions ("Quick quesitions 1 - yes. 2 - yes. Proposed plan - yes proceed"):
> 1. Make all four optional sidebar panes (**Boards**, **Workspaces**, **Pane**, **Host**) vertically resizable (`resizable={true}`) and sync their heights across desktop hosts.
> 2. Sync the **Groups** `ALL` / `CUR` scope chip (`hexokit-panel-sessions-scope`) across desktop hosts alongside the section-visibility rail toggles and pane chevron expansion states.

## Why

1. **Sidebar width drag fails next to `code`/`web` tiles and is absent on Boards**:
   - In `app/frontend/src/app.tsx`, `handleDragHandlePointerDown` on the sidebar resize handle (`role="separator"`, `aria-label="Resize sidebar"`) does not call `setPointerCapture`, does not disable `pointer-events` on content iframes during the drag, and does not register transient overlay occlusion (`useOccludes("transient", isDragging)`) to hide native Electron `WebContentsView` web tiles during the drag. Whenever a user drags the sidebar wider (to the right) into an adjacent `code` iframe or native `WebContentsView` web tile, the child frame/view steals pointer events — `pointermove` stops and `pointerup` (`handleEnd` → `persistSidebarWidth`) never fires, so the new width is never persisted to `<userData>/prefs.json` or broadcast to other hosts.
   - On `/board/$name` (`BoardPage`), the sidebar renders at `sidebarWidth` from `ChromeContext`, but `BoardPage` mounts no `sidebarResizeHandle` and passes no `onSidebarResizeStart` to `<Sidebar>`, so the user cannot resize the sidebar while viewing a board.
2. **Left-panel panes jump and rearrange when switching hosts in the desktop app**:
   - Today only `viewer.sidebarOpen` and `viewer.sidebarWidth` live in `<userData>/prefs.json` (`viewer.*`). Every other host-independent left-panel layout setting is trapped in per-origin `localStorage`:
     - **Section-visibility rail toggles**: `hexokit-sidebar-section-{boards,server,pane,host}`
     - **Pane collapse chevrons (`▼`/`▶`)**: `hexokit-panel-{boards,server,window,host}`
     - **Pane vertical heights**: `hexokit-panel-server-height` (and `CollapsiblePanel` only reads `${storageKey}-height` once at mount in its `useState` initializer, never reacting to live updates; furthermore **Boards**, **Pane**, and **Host** lack `resizable={true}`).
     - **Groups scope (`ALL` / `CUR`)**: `hexokit-panel-sessions-scope`
   - Because each host in the Electron desktop shell runs on its own HTTP origin, switching hosts causes the left panel's visible sections, expanded/collapsed panes, pane heights, and `ALL`/`CUR` scope to change abruptly between hosts.

## What Changes

### 1. Harden Sidebar Width Drag & Enable Resize on Board Routes (`use-sidebar-resize.ts`, `app.tsx`, `board-page.tsx`, `collapsible-panel.tsx`)

- Extract a shared `useSidebarResize()` hook (`app/frontend/src/hooks/use-sidebar-resize.ts`) used by both `AppShell` (`app/frontend/src/app.tsx`) and `BoardPage` (`app/frontend/src/components/board/board-page.tsx`):
  - Reads `sidebarWidth` from `useChromeState()` and `setSidebarWidth` / `persistSidebarWidth` from `useChromeDispatch()`.
  - Tracks `isDragging` boolean state and registers `useOccludes("transient", isDragging)` so native Electron `WebContentsView` web tiles hide while dragging the sidebar edge or the 2-axis corner handle.
  - On `handleDragHandlePointerDown(e)`: calls `e.preventDefault()`, `e.currentTarget.setPointerCapture?.(e.pointerId)` (releasing on `pointerup`/`pointercancel` when `hasPointerCapture?.(e.pointerId)` is true), and starts the drag at `e.clientX`.
  - Cleans up `document` `pointermove`/`pointerup`/`pointercancel` listeners and resets `document.body.style.cursor = ""` on unmount if a drag is in progress.
  - While `isDragging` is true, `AppShell` and `BoardPage` apply `pointer-events-none select-none` on `<main>` (matching `SurfaceLayout`'s tile-divider drag posture) so `code` and `web` iframes cannot steal pointer events mid-drag.
  - `BoardPage` passes `sidebarResizing={isDragging}`, `sidebarResizeHandle={...}`, and `onSidebarResizeStart={isMobile ? undefined : (e) => handleDragStart(e.clientX)}` just like `AppShell`.
- In `CollapsiblePanel` (`app/frontend/src/components/sidebar/collapsible-panel.tsx`), call `e.currentTarget.setPointerCapture?.(e.pointerId)` on the horizontal resize handle and corner handle `onPointerDown` so vertical and 2-axis panel height drags also retain pointer capture across iframes.

### 2. Extend Desktop Viewer Preferences Schema (`app/desktop/src/prefs.ts`, `app/frontend/src/lib/viewer-prefs.ts`, `viewer-prefs-cache.ts`, `viewer-prefs-store.ts`)

Add the 13 host-independent left-panel layout keys to `ViewerValues` in both `app/desktop/src/prefs.ts` and `app/frontend/src/lib/viewer-prefs.ts`:

```ts
export const PANEL_HEIGHT_BOUNDS = { min: 48, max: 1200 };
export const SERVER_PANEL_HEIGHT_BOUNDS = { min: 50, max: 1200 };
export const SESSIONS_SCOPES = ["all", "current"] as const;
export type SessionsScope = (typeof SESSIONS_SCOPES)[number];

interface ViewerValues {
  terminalFontSize: number | null;
  sidebarOpen: boolean;
  sidebarWidth: number;
  shellNotifications: boolean;
  quakeOpacity: number;
  // Section-visibility rail toggles:
  sidebarSectionBoards: boolean;
  sidebarSectionServer: boolean;
  sidebarSectionPane: boolean;
  sidebarSectionHost: boolean;
  // CollapsiblePanel open/closed states:
  panelBoardsOpen: boolean;
  panelServerOpen: boolean;
  panelWindowOpen: boolean;
  panelHostOpen: boolean;
  // CollapsiblePanel vertical heights (px):
  panelBoardsHeight: number;
  panelServerHeight: number;
  panelWindowHeight: number;
  panelHostHeight: number;
  // Groups pane scope chip:
  sessionsScope: SessionsScope;
}
```

- **Validation & clamping (`app/desktop/src/prefs.ts` & `app/frontend/src/lib/viewer-prefs.ts`)**:
  - `sidebarSectionBoards`, `sidebarSectionServer`, `sidebarSectionPane`, `sidebarSectionHost`, `panelBoardsOpen`, `panelServerOpen`, `panelWindowOpen`, `panelHostOpen`: boolean validators (`typeof value === "boolean" ? value : undefined`).
  - `panelBoardsHeight`, `panelWindowHeight`, `panelHostHeight`: finite number clamped to `{ min: 48, max: 1200 }` and rounded (`Math.round`).
  - `panelServerHeight`: finite number clamped to `{ min: 50, max: 1200 }` and rounded (`Math.round`).
  - `sessionsScope`: `"all"` or `"current"`.
- **Broadcast channel (`prefChangeChannels` in `app/desktop/src/prefs.ts`)**:
  - Keep `strip.*`, `viewer.terminalFontSize`, `viewer.sidebarOpen`, and `viewer.sidebarWidth` on `"prefs:changed"`.
  - Route `viewer.shellNotifications`, `viewer.quakeOpacity`, and all 13 new left-panel keys (`viewer.sidebarSection*`, `viewer.panel*`, `viewer.sessionsScope`) to `"prefs:viewer-changed"` so older `v3.25.7` pages never mistake a panel-layout update for a `sidebarOpen` broadcast.
- **Cache & Seed (`app/frontend/src/lib/viewer-prefs-cache.ts` & `viewer-prefs-store.ts`)**:
  - Map the 13 `localStorage` keys to their `ViewerPrefKey` counterparts:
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
  - `readViewerSeed(sharesNotificationsAndOpacity)` includes these keys when `sharesNotificationsAndOpacity` is true (since `onViewerChange` is the subscription that delivers `"prefs:viewer-changed"`).
  - `cacheViewerPrefs(prefs)` writes confirmed values for all 13 keys to their `localStorage` keys and notifies in-tab `localStorage` subscribers (`notifyLocalStorageKey`).
  - **Backward compatibility with `v3.26.0`–`v3.35.0` shells**:
    - An older desktop shell (`v3.26.0`–`v3.35.0`) has `onViewerChange`, but its `seedViewerPrefs` and `setPref` only recognize the 5 original keys (`terminalFontSize`, `sidebarOpen`, `sidebarWidth`, `shellNotifications`, `quakeOpacity`) and return `{ ok: false }` if an unknown key is passed.
    - In `viewer-prefs-store.ts`:
      - When seeding, if `seed` contains any of the 13 new sidebar-layout keys and `seedShellViewerPrefs(seed)` resolves `false`, retry `seedShellViewerPrefs(legacySeed)` with only the 5 original keys so the original 5 keys still seed on older shells, and set `sharesSidebarLayout = false`.
      - In `sendEdit`, if `await edit.send()` resolves `false` for a new sidebar-layout key, set `sharesSidebarLayout = false` and invoke `edit.useLocal?.()` so the change still persists in `localStorage` and takes effect locally on older shells.

### 3. Wire Reactive Viewer Prefs into `useLocalStorageBoolean`, `useLocalStorageEnum`, and `CollapsiblePanel`

- **`useLocalStorageBoolean` (`app/frontend/src/hooks/use-local-storage-boolean.ts`)**:
  - When `storageKey` maps to a boolean `ViewerPrefKey` (the 4 `hexokit-sidebar-section-*` keys and 4 `hexokit-panel-*` open keys):
    - Subscribe to `useViewerPrefs()`.
    - When `viewer.confirmed !== null && viewer.sharesSidebarLayout`: effective value is `viewer.effective[viewerKey] ?? defaultValue`.
    - Otherwise: effective value is the local `localStorage`-backed state (`value`).
    - Calling `setter(next)` calls `writeViewerPref(viewerKey, next, useLocal)` where `useLocal` writes `localStorage.setItem(storageKey, String(next))` and notifies same-tab subscribers.
- **`useLocalStorageEnum` (`app/frontend/src/hooks/use-local-storage-enum.ts`)**:
  - When `storageKey` maps to `"sessionsScope"` (`"hexokit-panel-sessions-scope"`):
    - Subscribe to `useViewerPrefs()`.
    - When `viewer.confirmed !== null && viewer.sharesSidebarLayout`: effective value is `(viewer.effective.sessionsScope as T | undefined) ?? defaultValue`.
    - Otherwise: effective value is the local `localStorage`-backed state (`value`).
    - Calling `setter(next)` calls `writeViewerPref("sessionsScope", next as SessionsScope, useLocal)`.
- **`CollapsiblePanel` (`app/frontend/src/components/sidebar/collapsible-panel.tsx`) & Sidebar Panes (`boards-section.tsx`, `status-panel.tsx`, `host-panel.tsx`, `server-panel.tsx`)**:
  - Enable `resizable` on `BoardsSection` (`minHeight={48}`, `defaultHeight={200}`, `autoHeightWhenUnset`), `WindowPanel` ("Pane", `minHeight={48}`, `defaultHeight={200}`, `autoHeightWhenUnset`), and `HostPanel` ("Host", `minHeight={48}`, `defaultHeight={200}`, `autoHeightWhenUnset`), alongside `ServerPanel` ("Workspaces", `resizable`, `defaultHeight={50}`, `minHeight={50}`, `mobileHeight={50}`).
  - Add `autoHeightWhenUnset?: boolean` to `CollapsiblePanelProps`:
    - When `autoHeightWhenUnset` is true and no user-set height is stored (neither in `viewer.effective[heightViewerKey]` nor, in local mode, in `localStorage[heightStorageKey]`), or when `isMobile` is true: render with `maxHeight: isOpen ? "${defaultHeight}px" : "0px"` so the panel hugs its natural content height without forcing empty whitespace before the user ever resizes it, while still rendering the desktop bottom drag handle (`Resize {title} panel`).
    - Once the user drags the handle (or a height arrives from `viewer.effective[heightViewerKey]` / `localStorage`), render with `height: isOpen ? "${clampedHeight}px" : "0px"` and internal vertical scroll (`overflow-y-auto` + `rk-scroll-fade-bottom`).
  - Make `CollapsiblePanel` height reactive to `useViewerPrefs()` and `subscribeLocalStorageKey(heightStorageKey)`:
    - When `heightStorageKey` maps to a `ViewerPrefKey` (`panelBoardsHeight`, `panelServerHeight`, `panelWindowHeight`, `panelHostHeight`) and `viewer.confirmed !== null && viewer.sharesSidebarLayout`: use `viewer.effective[heightViewerKey]` (clamped to `[minHeight, ceiling]`), and on drag-end call `writeViewerPref(heightViewerKey, final, useLocal)`.
    - Otherwise use the local persisted height from `localStorage[heightStorageKey]` and update on `subscribeLocalStorageKey`.

## Affected Memory

- `run-kit/desktop-shell`: (modify) Document the expanded `viewer.*` preference keys in `<userData>/prefs.json` (`sidebarSection*`, `panel*Open`, `panel*Height`, `sessionsScope`), their validation/clamping bounds, `"prefs:viewer-changed"` routing, and older-shell seed/write fallback.
- `run-kit/ui/sidebar`: (modify) Document that all four optional sidebar panels (`Boards`, `Workspaces`, `Pane`, `Host`) are vertically resizable (`autoHeightWhenUnset` on Boards/Pane/Host), and that section-rail visibility, panel open/closed state, panel heights, and `ALL`/`CUR` sessions scope sync across hosts via `viewer.*` in the desktop shell.
- `run-kit/ui/routes-and-shell`: (modify) Document the shared `useSidebarResize` hook (pointer capture, transient occlusion for native web tiles, `pointer-events-none` on `<main>` during drag, and resize handle mounted on both `AppShell` and `BoardPage`).

## Impact

- `app/desktop/src/prefs.ts` & `app/desktop/src/prefs.test.ts`
- `app/desktop/tests/e2e/viewer-prefs.spec.ts` & `app/desktop/tests/demo/viewer-prefs-across-hosts.demo.ts`
- `app/frontend/src/lib/viewer-prefs.ts`
- `app/frontend/src/lib/viewer-prefs-cache.ts`
- `app/frontend/src/lib/viewer-prefs-store.ts` & `app/frontend/src/lib/viewer-prefs-store.test.tsx`
- `app/frontend/src/hooks/use-local-storage-boolean.ts`
- `app/frontend/src/hooks/use-local-storage-enum.ts`
- `app/frontend/src/hooks/use-sidebar-resize.ts` (new)
- `app/frontend/src/app.tsx`
- `app/frontend/src/components/board/board-page.tsx`
- `app/frontend/src/components/sidebar/collapsible-panel.tsx` & `app/frontend/src/components/sidebar/collapsible-panel.test.tsx`
- `app/frontend/src/components/sidebar/boards-section.tsx`
- `app/frontend/src/components/sidebar/status-panel.tsx`
- `app/frontend/src/components/sidebar/host-panel.tsx`

## Open Questions

None — all design questions were resolved in `/fab-discuss`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Make all four optional sidebar panels (`Boards`, `Workspaces`, `Pane`, `Host`) vertically resizable and sync their heights across hosts in `<userData>/prefs.json` | Discussed — user explicitly answered "yes" to Question 1 | S:95 R:90 A:95 D:95 |
| 2 | Certain | Sync the Groups `ALL` / `CUR` scope chip (`sessionsScope`) across hosts in `<userData>/prefs.json` alongside section-rail toggles and panel expansion chevrons | Discussed — user explicitly answered "yes" to Question 2 | S:95 R:90 A:95 D:95 |
| 3 | Certain | Fix sidebar width drag pointer-stealing over iframes/native web tiles via `setPointerCapture`, `useOccludes("transient", isDragging)`, and `<main>` `pointer-events-none`, and mount the handle on `BoardPage` as well | Discussed — user approved Proposed Plan item 1 | S:90 R:90 A:95 D:95 |
| 4 | Confident | Use `autoHeightWhenUnset` on `Boards`, `Pane`, and `Host` so they hug their natural content height (up to `defaultHeight = 200px` `maxHeight`) until the user drags their resize handle, while `Workspaces` keeps its fixed `50px` default | Prevents empty whitespace in Boards/Pane/Host before the user resizes them and preserves all existing unit/e2e layout expectations | S:80 R:90 A:90 D:85 |
| 5 | Confident | Route the 13 new left-panel `viewer.*` keys over `"prefs:viewer-changed"` and fall back to local storage if an older desktop shell (`v3.26.0`–`v3.35.0`) rejects unknown keys on `seed` or `set` | Matches `#1267`'s `onViewerChange` channel rule and guarantees older desktop shells keep seeding/saving the 5 original viewer keys without failing the batch | S:85 R:90 A:95 D:90 |

5 assumptions (3 certain, 2 confident, 0 tentative, 0 unresolved).
