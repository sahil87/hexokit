// Keep the bounds aligned with app/desktop/src/prefs.ts.
export const TERMINAL_FONT_BOUNDS = { min: 8, max: 24, step: 1 };
export const SIDEBAR_WIDTH_BOUNDS = { default: 220, min: 160, max: 400 };
export const QUAKE_OPACITY_BOUNDS = { min: 0.5, max: 1 };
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
  sidebarSectionBoards: boolean;
  sidebarSectionServer: boolean;
  sidebarSectionPane: boolean;
  sidebarSectionHost: boolean;
  panelBoardsOpen: boolean;
  panelServerOpen: boolean;
  panelWindowOpen: boolean;
  panelHostOpen: boolean;
  panelBoardsHeight: number;
  panelServerHeight: number;
  panelWindowHeight: number;
  panelHostHeight: number;
  sessionsScope: SessionsScope;
}

export type ViewerPrefs = Partial<ViewerValues>;
export type ViewerPrefKey = keyof ViewerValues;
export type ViewerPrefValue<K extends ViewerPrefKey> = ViewerValues[K];

export type ViewerBooleanKey =
  | "sidebarSectionBoards"
  | "sidebarSectionServer"
  | "sidebarSectionPane"
  | "sidebarSectionHost"
  | "panelBoardsOpen"
  | "panelServerOpen"
  | "panelWindowOpen"
  | "panelHostOpen";

export type ViewerHeightKey =
  | "panelBoardsHeight"
  | "panelServerHeight"
  | "panelWindowHeight"
  | "panelHostHeight";

export type SidebarLayoutViewerKey = ViewerBooleanKey | ViewerHeightKey | "sessionsScope";

export const SIDEBAR_LAYOUT_VIEWER_KEYS: readonly SidebarLayoutViewerKey[] = [
  "sidebarSectionBoards",
  "sidebarSectionServer",
  "sidebarSectionPane",
  "sidebarSectionHost",
  "panelBoardsOpen",
  "panelServerOpen",
  "panelWindowOpen",
  "panelHostOpen",
  "panelBoardsHeight",
  "panelServerHeight",
  "panelWindowHeight",
  "panelHostHeight",
  "sessionsScope",
];

export function isSidebarLayoutViewerKey(key: string): key is SidebarLayoutViewerKey {
  return (SIDEBAR_LAYOUT_VIEWER_KEYS as readonly string[]).includes(key);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null) return false;
  const prototype: unknown = Object.getPrototypeOf(value);
  return prototype === Object.prototype || prototype === null;
}

export function clampViewerNumber(value: number, bounds: { min: number; max: number }): number {
  return Math.min(bounds.max, Math.max(bounds.min, value));
}

function parseNumber(value: unknown, bounds: { min: number; max: number }): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) return clampViewerNumber(value, bounds);
}

function parseRoundedNumber(value: unknown, bounds: { min: number; max: number }): number | undefined {
  const clamped = parseNumber(value, bounds);
  if (clamped !== undefined) return Math.round(clamped);
}

function parseSessionsScope(value: unknown): SessionsScope | undefined {
  if (typeof value === "string") return SESSIONS_SCOPES.find((s) => s === value);
}

/** A well-formed viewer block signals support, even when every key is absent. */
export function parseViewerPrefs(payload: unknown): ViewerPrefs | null {
  if (!isRecord(payload) || !isRecord(payload.viewer)) return null;
  const viewer = payload.viewer;
  const prefs: ViewerPrefs = {};
  const font = viewer.terminalFontSize === null ? null : parseNumber(viewer.terminalFontSize, TERMINAL_FONT_BOUNDS);
  const width = parseNumber(viewer.sidebarWidth, SIDEBAR_WIDTH_BOUNDS);
  if (font !== undefined) prefs.terminalFontSize = font;
  if (typeof viewer.sidebarOpen === "boolean") prefs.sidebarOpen = viewer.sidebarOpen;
  if (width !== undefined) prefs.sidebarWidth = width;
  if (typeof viewer.shellNotifications === "boolean") prefs.shellNotifications = viewer.shellNotifications;
  const opacity = parseNumber(viewer.quakeOpacity, QUAKE_OPACITY_BOUNDS);
  if (opacity !== undefined) prefs.quakeOpacity = opacity;
  if (typeof viewer.sidebarSectionBoards === "boolean") prefs.sidebarSectionBoards = viewer.sidebarSectionBoards;
  if (typeof viewer.sidebarSectionServer === "boolean") prefs.sidebarSectionServer = viewer.sidebarSectionServer;
  if (typeof viewer.sidebarSectionPane === "boolean") prefs.sidebarSectionPane = viewer.sidebarSectionPane;
  if (typeof viewer.sidebarSectionHost === "boolean") prefs.sidebarSectionHost = viewer.sidebarSectionHost;
  if (typeof viewer.panelBoardsOpen === "boolean") prefs.panelBoardsOpen = viewer.panelBoardsOpen;
  if (typeof viewer.panelServerOpen === "boolean") prefs.panelServerOpen = viewer.panelServerOpen;
  if (typeof viewer.panelWindowOpen === "boolean") prefs.panelWindowOpen = viewer.panelWindowOpen;
  if (typeof viewer.panelHostOpen === "boolean") prefs.panelHostOpen = viewer.panelHostOpen;
  const boardsHeight = parseRoundedNumber(viewer.panelBoardsHeight, PANEL_HEIGHT_BOUNDS);
  if (boardsHeight !== undefined) prefs.panelBoardsHeight = boardsHeight;
  const serverHeight = parseRoundedNumber(viewer.panelServerHeight, SERVER_PANEL_HEIGHT_BOUNDS);
  if (serverHeight !== undefined) prefs.panelServerHeight = serverHeight;
  const windowHeight = parseRoundedNumber(viewer.panelWindowHeight, PANEL_HEIGHT_BOUNDS);
  if (windowHeight !== undefined) prefs.panelWindowHeight = windowHeight;
  const hostHeight = parseRoundedNumber(viewer.panelHostHeight, PANEL_HEIGHT_BOUNDS);
  if (hostHeight !== undefined) prefs.panelHostHeight = hostHeight;
  const scope = parseSessionsScope(viewer.sessionsScope);
  if (scope !== undefined) prefs.sessionsScope = scope;
  return prefs;
}
