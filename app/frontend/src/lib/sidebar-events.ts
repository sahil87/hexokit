import { useSyncExternalStore } from "react";

/**
 * Cross-component signaling for sidebar focus (260819-qwr7 R5).
 *
 * The stateful `sidebar-toggle` chord (⌘B / ⇧Ctrl+B) lives in `shell.tsx`,
 * but focusing the current window's row requires the Sidebar's internals
 * (the `navRef`-scoped `[data-window-id] [aria-current="page"]` query and the
 * roving-cursor sync), and returning focus on hide/Escape requires the
 * terminal route's restore router (`app.tsx`'s `restoreFocus`). Both cross a
 * component boundary that must not be bridged with DOM reach-arounds, so
 * they ride module registries — the same module-slot shape as
 * `compose-strip-events.ts`.
 *
 * The sidebar records NOTHING in focus memory — it is chrome, not a
 * per-window `FocusKind` — so no seam here writes `recordFocus`.
 */

/**
 * Module-level registry for "focus the sidebar's current row". The Sidebar
 * component registers its row focuser on mount (and clears it on unmount iff
 * it is still the registered one — the compose-strip focuser precedent), so
 * a hidden (unmounted) sidebar simply has no focuser.
 */
let rowFocuser: (() => boolean) | null = null;

/**
 * Register the sidebar's row focuser. `focus` returns `true` when a row
 * actually took focus, `false` when no focusable row exists (empty tree).
 * Returns an unregister function that clears the slot ONLY if it still
 * points at this focuser, so a remount that registered a newer focuser is
 * not clobbered by an older instance's cleanup.
 */
export function registerSidebarRowFocuser(focus: () => boolean): () => void {
  rowFocuser = focus;
  return () => {
    if (rowFocuser === focus) rowFocuser = null;
  };
}

/**
 * Focus the sidebar's current row via the registered focuser: the
 * `[aria-current="page"]` window row when one exists, else the tree's
 * roving tab-stop / first focusable row (board/host routes). The focuser
 * syncs the roving cursor alongside the DOM focus — tab-stop and DOM focus
 * must never desync (the Wave-2 #262 invariant). Returns `false` when no
 * sidebar is mounted or no row took focus.
 */
export function focusSidebarCurrentRow(): boolean {
  return rowFocuser?.() ?? false;
}

/**
 * Module-level registry for "return focus to the route's remembered
 * surface". The terminal route (AppShell) registers its `restoreFocus` path;
 * routes without one (board, host, server) register nothing, and callers
 * fall back to a blur. No origin storage — the restore router's
 * `recallFocus(key) ?? firstVisitKind()` IS the return target (compose while the
 * strip is on, else tty).
 */
let windowFocusRestorer: (() => void) | null = null;

/**
 * Register the route's focus restorer. Returns an unregister function that
 * clears the slot ONLY if it still points at this restorer.
 */
export function registerWindowFocusRestorer(restore: () => void): () => void {
  windowFocusRestorer = restore;
  return () => {
    if (windowFocusRestorer === restore) windowFocusRestorer = null;
  };
}

/**
 * Return focus via the registered route restorer. Returns `true` when a
 * restorer ran, `false` when none is registered — the caller then blurs.
 */
export function restoreWindowFocus(): boolean {
  if (!windowFocusRestorer) return false;
  windowFocusRestorer();
  return true;
}

/**
 * Module-level registry for "fold or unfold a server's group list" — the
 * palette path for the GROUPS-header chevron. The fold state lives in the
 * Sidebar (React state + its `hexokit-panel-sessions-{server}` keys), so the
 * Sidebar registers its toggle on mount; a hidden (unmounted) sidebar has no
 * toggler. Same slot shape as the row focuser above.
 */
let serverSectionToggler: ((server: string) => void) | null = null;

/** Register the sidebar's server-section toggle. Returns an unregister
 *  function that clears the slot only if it still points at this toggle. */
export function registerServerSectionToggler(toggle: (server: string) => void): () => void {
  serverSectionToggler = toggle;
  return () => {
    if (serverSectionToggler === toggle) serverSectionToggler = null;
  };
}

/** Fold or unfold `server`'s group list via the registered toggle. Returns
 *  `false` when no sidebar is mounted. */
export function toggleSidebarServerSection(server: string): boolean {
  if (!serverSectionToggler) return false;
  serverSectionToggler(server);
  return true;
}

/**
 * Whether the rendered page can host the sidebar — published by the mounted
 * Shell (sidebar content present, zen not hiding the column) and `false`
 * whenever no Shell is mounted (Host page, not-found pages, a popout). Route
 * params cannot answer this: a not-found workspace or board URL still carries
 * them. Subscribable so palette entries that drive the sidebar appear and
 * disappear with it.
 */
let sidebarHostAvailable = false;
const sidebarHostListeners = new Set<() => void>();

/** Publish the mounted Shell's sidebar-host availability. */
export function setSidebarHostAvailable(available: boolean): void {
  if (sidebarHostAvailable === available) return;
  sidebarHostAvailable = available;
  for (const listener of sidebarHostListeners) listener();
}

function subscribeSidebarHost(listener: () => void): () => void {
  sidebarHostListeners.add(listener);
  return () => {
    sidebarHostListeners.delete(listener);
  };
}

function getSidebarHostAvailable(): boolean {
  return sidebarHostAvailable;
}

/** Whether the rendered page can host the sidebar (see above). */
export function useSidebarHostAvailable(): boolean {
  return useSyncExternalStore(subscribeSidebarHost, getSidebarHostAvailable, getSidebarHostAvailable);
}

type WorkspaceColorListener = (server: string, color: string | null) => void;
const workspaceColorListeners = new Set<WorkspaceColorListener>();

export function publishWorkspaceColor(server: string, color: string | null): void {
  for (const listener of workspaceColorListeners) listener(server, color);
}

export function subscribeWorkspaceColor(listener: WorkspaceColorListener): () => void {
  workspaceColorListeners.add(listener);
  return () => { workspaceColorListeners.delete(listener); };
}
