import { clampViewerNumber, parseViewerPrefs, QUAKE_OPACITY_BOUNDS, type ViewerPrefs } from "./viewer-prefs";

export const SIDEBAR_OPEN_STORAGE_KEY = "hexokit-sidebar-open";
export const SIDEBAR_WIDTH_STORAGE_KEY = "hexokit-sidebar-width";
export const TERMINAL_FONT_STORAGE_KEY = "hexokit-terminal-font-size";
export const SHELL_NOTIFICATIONS_KEY = "hexokit-shell-notifications";
export const QUAKE_OPACITY_KEY = "hexokit-quake-terminal-opacity";
export const LEGACY_QUAKE_OPACITY_KEY = "runkit-operator-console-opacity";
const NOTIFICATIONS_ON = "on";

function readCached(key: string): string | null {
  try { return localStorage.getItem(key); } catch { return null; }
}

export function readCachedSidebarOpen(): boolean | undefined {
  const raw = readCached(SIDEBAR_OPEN_STORAGE_KEY);
  if (raw === "true") return true;
  if (raw === "false") return false;
}

export function readCachedViewerNumber(key: string): number | undefined {
  const raw = readCached(key);
  if (raw === null || (key === SIDEBAR_WIDTH_STORAGE_KEY && raw === "")) return;
  const value = Number(raw);
  if (!Number.isNaN(value)) return value;
}

export function writeCachedViewerValue(key: string, value: number | boolean | null): void {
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
    },
  }) ?? {};
}

export function cacheViewerPrefs(prefs: ViewerPrefs): void {
  if (prefs.terminalFontSize !== undefined) writeCachedViewerValue(TERMINAL_FONT_STORAGE_KEY, prefs.terminalFontSize);
  if (prefs.sidebarOpen !== undefined) writeCachedViewerValue(SIDEBAR_OPEN_STORAGE_KEY, prefs.sidebarOpen);
  if (prefs.sidebarWidth !== undefined) writeCachedViewerValue(SIDEBAR_WIDTH_STORAGE_KEY, prefs.sidebarWidth);
  if (prefs.shellNotifications !== undefined) writeCachedShellNotifications(prefs.shellNotifications);
  if (prefs.quakeOpacity !== undefined) writeCachedQuakeOpacity(prefs.quakeOpacity);
}
