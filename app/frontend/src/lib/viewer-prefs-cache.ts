import { notifyLocalStorageKey } from "./local-storage-subscription";
import {
  clampViewerNumber,
  parseViewerPrefs,
  QUAKE_OPACITY_BOUNDS,
  SESSIONS_SCOPES,
  type SessionsScope,
  type ViewerBooleanKey,
  type ViewerHeightKey,
  type ViewerPrefs,
} from "./viewer-prefs";

export const SIDEBAR_OPEN_STORAGE_KEY = "hexokit-sidebar-open";
export const SIDEBAR_WIDTH_STORAGE_KEY = "hexokit-sidebar-width";
export const TERMINAL_FONT_STORAGE_KEY = "hexokit-terminal-font-size";
export const SHELL_NOTIFICATIONS_KEY = "hexokit-shell-notifications";
export const QUAKE_OPACITY_KEY = "hexokit-quake-terminal-opacity";
export const LEGACY_QUAKE_OPACITY_KEY = "runkit-operator-console-opacity";
export const SIDEBAR_SECTION_BOARDS_KEY = "hexokit-sidebar-section-boards";
export const SIDEBAR_SECTION_SERVER_KEY = "hexokit-sidebar-section-server";
export const SIDEBAR_SECTION_PANE_KEY = "hexokit-sidebar-section-pane";
export const SIDEBAR_SECTION_HOST_KEY = "hexokit-sidebar-section-host";
export const PANEL_BOARDS_OPEN_KEY = "hexokit-panel-boards";
export const PANEL_SERVER_OPEN_KEY = "hexokit-panel-server";
export const PANEL_WINDOW_OPEN_KEY = "hexokit-panel-window";
export const PANEL_HOST_OPEN_KEY = "hexokit-panel-host";
export const PANEL_BOARDS_HEIGHT_KEY = "hexokit-panel-boards-height";
export const PANEL_SERVER_HEIGHT_KEY = "hexokit-panel-server-height";
export const PANEL_WINDOW_HEIGHT_KEY = "hexokit-panel-window-height";
export const PANEL_HOST_HEIGHT_KEY = "hexokit-panel-host-height";
export const SESSIONS_SCOPE_STORAGE_KEY = "hexokit-panel-sessions-scope";
const NOTIFICATIONS_ON = "on";

const BOOLEAN_STORAGE_TO_VIEWER: Readonly<Record<string, ViewerBooleanKey>> = {
  [SIDEBAR_SECTION_BOARDS_KEY]: "sidebarSectionBoards",
  [SIDEBAR_SECTION_SERVER_KEY]: "sidebarSectionServer",
  [SIDEBAR_SECTION_PANE_KEY]: "sidebarSectionPane",
  [SIDEBAR_SECTION_HOST_KEY]: "sidebarSectionHost",
  [PANEL_BOARDS_OPEN_KEY]: "panelBoardsOpen",
  [PANEL_SERVER_OPEN_KEY]: "panelServerOpen",
  [PANEL_WINDOW_OPEN_KEY]: "panelWindowOpen",
  [PANEL_HOST_OPEN_KEY]: "panelHostOpen",
};

const VIEWER_TO_BOOLEAN_STORAGE: Readonly<Record<ViewerBooleanKey, string>> = {
  sidebarSectionBoards: SIDEBAR_SECTION_BOARDS_KEY,
  sidebarSectionServer: SIDEBAR_SECTION_SERVER_KEY,
  sidebarSectionPane: SIDEBAR_SECTION_PANE_KEY,
  sidebarSectionHost: SIDEBAR_SECTION_HOST_KEY,
  panelBoardsOpen: PANEL_BOARDS_OPEN_KEY,
  panelServerOpen: PANEL_SERVER_OPEN_KEY,
  panelWindowOpen: PANEL_WINDOW_OPEN_KEY,
  panelHostOpen: PANEL_HOST_OPEN_KEY,
};

const HEIGHT_STORAGE_TO_VIEWER: Readonly<Record<string, ViewerHeightKey>> = {
  [PANEL_BOARDS_HEIGHT_KEY]: "panelBoardsHeight",
  [PANEL_SERVER_HEIGHT_KEY]: "panelServerHeight",
  [PANEL_WINDOW_HEIGHT_KEY]: "panelWindowHeight",
  [PANEL_HOST_HEIGHT_KEY]: "panelHostHeight",
};

const VIEWER_TO_HEIGHT_STORAGE: Readonly<Record<ViewerHeightKey, string>> = {
  panelBoardsHeight: PANEL_BOARDS_HEIGHT_KEY,
  panelServerHeight: PANEL_SERVER_HEIGHT_KEY,
  panelWindowHeight: PANEL_WINDOW_HEIGHT_KEY,
  panelHostHeight: PANEL_HOST_HEIGHT_KEY,
};

export function viewerBooleanKeyForStorage(storageKey: string): ViewerBooleanKey | undefined {
  return Object.hasOwn(BOOLEAN_STORAGE_TO_VIEWER, storageKey)
    ? BOOLEAN_STORAGE_TO_VIEWER[storageKey]
    : undefined;
}

export function viewerHeightKeyForStorage(storageKey: string): ViewerHeightKey | undefined {
  return Object.hasOwn(HEIGHT_STORAGE_TO_VIEWER, storageKey)
    ? HEIGHT_STORAGE_TO_VIEWER[storageKey]
    : undefined;
}

function readCached(key: string): string | null {
  try { return localStorage.getItem(key); } catch { return null; }
}

function readCachedBoolean(key: string): boolean | undefined {
  const raw = readCached(key);
  if (raw === "true") return true;
  if (raw === "false") return false;
}

function readCachedSessionsScope(): SessionsScope | undefined {
  const raw = readCached(SESSIONS_SCOPE_STORAGE_KEY);
  if (raw !== null) return SESSIONS_SCOPES.find((s) => s === raw);
}

export function readCachedSidebarOpen(): boolean | undefined {
  return readCachedBoolean(SIDEBAR_OPEN_STORAGE_KEY);
}

export function readCachedViewerNumber(key: string): number | undefined {
  const raw = readCached(key);
  if (raw === null || raw.trim() === "") return;
  const value = Number(raw);
  if (!Number.isNaN(value)) return value;
}

export function writeCachedViewerValue(key: string, value: number | boolean | string | null): void {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, String(value));
  } catch { /* best-effort cache */ }
}

export function readCachedShellNotifications(): boolean {
  return readCached(SHELL_NOTIFICATIONS_KEY) === NOTIFICATIONS_ON;
}

export function writeCachedShellNotifications(on: boolean): void {
  try {
    if (on) localStorage.setItem(SHELL_NOTIFICATIONS_KEY, NOTIFICATIONS_ON);
    else localStorage.removeItem(SHELL_NOTIFICATIONS_KEY);
  } catch { /* best-effort cache */ }
}

export function readCachedQuakeOpacity(): number | undefined {
  try {
    const raw = localStorage.getItem(QUAKE_OPACITY_KEY) ?? localStorage.getItem(LEGACY_QUAKE_OPACITY_KEY);
    if (raw !== null) {
      const value = Number.parseFloat(raw);
      if (Number.isFinite(value)) return clampViewerNumber(value, QUAKE_OPACITY_BOUNDS);
    }
  } catch { /* best-effort cache */ }
}

export function writeCachedQuakeOpacity(value: number): void {
  try {
    localStorage.setItem(QUAKE_OPACITY_KEY, String(value));
    localStorage.removeItem(LEGACY_QUAKE_OPACITY_KEY);
  } catch { /* best-effort cache */ }
}

export function readViewerSeed(sharesNotificationsAndOpacity: boolean): ViewerPrefs {
  return parseViewerPrefs({
    viewer: {
      terminalFontSize: readCachedViewerNumber(TERMINAL_FONT_STORAGE_KEY),
      sidebarOpen: readCachedSidebarOpen(),
      sidebarWidth: readCachedViewerNumber(SIDEBAR_WIDTH_STORAGE_KEY),
      shellNotifications: sharesNotificationsAndOpacity && readCachedShellNotifications() ? true : undefined,
      quakeOpacity: sharesNotificationsAndOpacity ? readCachedQuakeOpacity() : undefined,
      ...(sharesNotificationsAndOpacity
        ? {
            sidebarSectionBoards: readCachedBoolean(SIDEBAR_SECTION_BOARDS_KEY),
            sidebarSectionServer: readCachedBoolean(SIDEBAR_SECTION_SERVER_KEY),
            sidebarSectionPane: readCachedBoolean(SIDEBAR_SECTION_PANE_KEY),
            sidebarSectionHost: readCachedBoolean(SIDEBAR_SECTION_HOST_KEY),
            panelBoardsOpen: readCachedBoolean(PANEL_BOARDS_OPEN_KEY),
            panelServerOpen: readCachedBoolean(PANEL_SERVER_OPEN_KEY),
            panelWindowOpen: readCachedBoolean(PANEL_WINDOW_OPEN_KEY),
            panelHostOpen: readCachedBoolean(PANEL_HOST_OPEN_KEY),
            panelBoardsHeight: readCachedViewerNumber(PANEL_BOARDS_HEIGHT_KEY),
            panelServerHeight: readCachedViewerNumber(PANEL_SERVER_HEIGHT_KEY),
            panelWindowHeight: readCachedViewerNumber(PANEL_WINDOW_HEIGHT_KEY),
            panelHostHeight: readCachedViewerNumber(PANEL_HOST_HEIGHT_KEY),
            sessionsScope: readCachedSessionsScope(),
          }
        : {}),
    },
  }) ?? {};
}

export function cacheViewerPrefs(prefs: ViewerPrefs): void {
  if (prefs.terminalFontSize !== undefined) writeCachedViewerValue(TERMINAL_FONT_STORAGE_KEY, prefs.terminalFontSize);
  if (prefs.sidebarOpen !== undefined) writeCachedViewerValue(SIDEBAR_OPEN_STORAGE_KEY, prefs.sidebarOpen);
  if (prefs.sidebarWidth !== undefined) writeCachedViewerValue(SIDEBAR_WIDTH_STORAGE_KEY, prefs.sidebarWidth);
  if (prefs.shellNotifications !== undefined) writeCachedShellNotifications(prefs.shellNotifications);
  if (prefs.quakeOpacity !== undefined) writeCachedQuakeOpacity(prefs.quakeOpacity);
  for (const [viewerKey, storageKey] of Object.entries(VIEWER_TO_BOOLEAN_STORAGE) as [ViewerBooleanKey, string][]) {
    const val = prefs[viewerKey];
    if (val !== undefined) {
      writeCachedViewerValue(storageKey, val);
      notifyLocalStorageKey(storageKey, String(val));
    }
  }
  for (const [viewerKey, storageKey] of Object.entries(VIEWER_TO_HEIGHT_STORAGE) as [ViewerHeightKey, string][]) {
    const val = prefs[viewerKey];
    if (val !== undefined) {
      writeCachedViewerValue(storageKey, val);
      notifyLocalStorageKey(storageKey, String(val));
    }
  }
  if (prefs.sessionsScope !== undefined) {
    writeCachedViewerValue(SESSIONS_SCOPE_STORAGE_KEY, prefs.sessionsScope);
    notifyLocalStorageKey(SESSIONS_SCOPE_STORAGE_KEY, prefs.sessionsScope);
  }
}
