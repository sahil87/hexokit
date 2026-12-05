// Keep the bounds aligned with app/desktop/src/prefs.ts.
export const TERMINAL_FONT_BOUNDS = { min: 8, max: 24, step: 1 };
export const SIDEBAR_WIDTH_BOUNDS = { default: 220, min: 160, max: 400 };

interface ViewerValues {
  terminalFontSize: number | null;
  sidebarOpen: boolean;
  sidebarWidth: number;
}

export type ViewerPrefs = Partial<ViewerValues>;
export type ViewerPrefKey = keyof ViewerValues;
export type ViewerPrefValue<K extends ViewerPrefKey> = ViewerValues[K];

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
  return prefs;
}

export type AppViewerSnapshot = {
  viewer: ViewerPrefs | null;
  zoomLevel: number | undefined;
};

const CHROMIUM_ZOOM_BASE = 1.2;

export function zoomPercentage(level: number): number {
  return Math.round(100 * CHROMIUM_ZOOM_BASE ** level);
}

export function parseAppViewerSnapshot(payload: unknown): AppViewerSnapshot | null {
  if (!isRecord(payload)) return null;
  const viewer = parseViewerPrefs(payload);
  const level = isRecord(payload.view) ? payload.view.zoomLevel : undefined;
  const zoomLevel = typeof level === "number" && Number.isFinite(level) ? level : undefined;
  return viewer === null && zoomLevel === undefined ? null : { viewer, zoomLevel };
}
