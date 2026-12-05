import { parseOverrides, writeStoredOverrides, KEYBINDINGS_STORAGE_KEY } from "./keybindings";
import { parseMacros, writeStoredMacros, MACROS_STORAGE_KEY } from "./macros";
import { parseViewerPrefs, type ViewerPrefs } from "./viewer-prefs";

export const SIDEBAR_OPEN_STORAGE_KEY = "hexokit-sidebar-open";
export const SIDEBAR_WIDTH_STORAGE_KEY = "hexokit-sidebar-width";
export const TERMINAL_FONT_STORAGE_KEY = "hexokit-terminal-font-size";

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

export function readViewerSeed(): ViewerPrefs {
  const overrides = parseOverrides(readCached(KEYBINDINGS_STORAGE_KEY));
  const macros = parseMacros(readCached(MACROS_STORAGE_KEY));
  const shortcuts = Object.keys(overrides).length > 0 || macros.length > 0 ? { overrides, macros } : undefined;
  return parseViewerPrefs({
    viewer: {
      terminalFontSize: readCachedViewerNumber(TERMINAL_FONT_STORAGE_KEY),
      sidebarOpen: readCachedSidebarOpen(),
      sidebarWidth: readCachedViewerNumber(SIDEBAR_WIDTH_STORAGE_KEY),
      shortcuts,
    },
  }) ?? {};
}

export function cacheViewerPrefs(prefs: ViewerPrefs, shortcutsChanged: boolean): void {
  if (prefs.terminalFontSize !== undefined) writeCachedViewerValue(TERMINAL_FONT_STORAGE_KEY, prefs.terminalFontSize);
  if (prefs.sidebarOpen !== undefined) writeCachedViewerValue(SIDEBAR_OPEN_STORAGE_KEY, prefs.sidebarOpen);
  if (prefs.sidebarWidth !== undefined) writeCachedViewerValue(SIDEBAR_WIDTH_STORAGE_KEY, prefs.sidebarWidth);
  if (shortcutsChanged && prefs.shortcuts !== undefined) {
    writeStoredOverrides(prefs.shortcuts.overrides);
    writeStoredMacros(prefs.shortcuts.macros);
  }
}
