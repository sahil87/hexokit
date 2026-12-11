/**
 * Desktop-app preferences store: `<userData>/prefs.json` (schema version 1) —
 * settings that belong to the desktop APP rather than to any one host: they
 * cannot live in localStorage (every host is a separate origin inside the
 * shell, so a choice made on one host would vanish on switching) nor in a
 * host's config.yaml (the app is not a property of any host).
 *
 * The SPA mirrors the titlebar strip's effect, motion and glint sets in
 * lib/shell-strip.ts. The View menu and the page's `view.change` own `view.zoomLevel`.
 *
 * Deliberately electron-free — the data directory is a parameter (main.ts
 * passes `app.getPath('userData')`), the `windows.ts` discipline: tmp-file-
 * then-rename writes (atomic on POSIX), and a missing, corrupt, or
 * wrong-shape file recovers as the defaults; an unknown value for one key
 * falls back to that key's default without discarding the others.
 */

import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export const STRIP_EFFECTS = ["glow", "livery", "halftone", "hex", "scan", "edge", "harlequin", "rays", "flat"] as const;
export type StripEffect = (typeof STRIP_EFFECTS)[number];

export const STRIP_MOTIONS = ["cut", "fade", "slide", "flash", "wipe"] as const;
export type StripMotion = (typeof STRIP_MOTIONS)[number];

/** A motion this store may hold: the five above plus the retired `sweep`,
 *  which older host SPAs still write; it stays stored and broadcast raw so
 *  those SPAs keep rendering it, and normalizes to slide + glint on the next
 *  `strip.motion`/`strip.glint` write (setPref). */
export type StoredStripMotion = StripMotion | "sweep";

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

/** An absent key is seedable. An explicit null font is a saved reset. */
type ViewerPrefs = Partial<ViewerValues>;
type ViewerKey = keyof ViewerValues;

export interface ShellPrefs {
  strip: { effect: StripEffect; motion: StoredStripMotion; glint: boolean };
  view: { zoomLevel: number };
  viewer: ViewerPrefs;
}

const FILE_NAME = "prefs.json";

export const DEFAULT_STRIP_EFFECT: StripEffect = "glow";
export const DEFAULT_STRIP_MOTION: StripMotion = "slide";
export const DEFAULT_STRIP_GLINT = true;
export const DEFAULT_ZOOM_LEVEL = 0;
export const ZOOM_LEVEL_STEP = 0.5;
// The menu's half-level steps nearest Chromium's 0.25× and 5× limits.
export const ZOOM_LEVEL_MIN = -7.5;
export const ZOOM_LEVEL_MAX = 8.5;

export type ZoomStep = "in" | "out" | "reset";

const ZOOM_STEPS: readonly ZoomStep[] = ["in", "out", "reset"];

export function parseZoomStep(value: unknown): ZoomStep | null {
  return ZOOM_STEPS.find((step) => step === value) ?? null;
}

/** The `changeAppZoom` argument for a page-requested step: a level delta, or `"reset"`. */
export function zoomChangeFor(step: ZoomStep): number | "reset" {
  switch (step) {
    case "in":
      return ZOOM_LEVEL_STEP;
    case "out":
      return -ZOOM_LEVEL_STEP;
    case "reset":
      return "reset";
  }
}

export function clampZoomLevel(level: number): number {
  if (!Number.isFinite(level)) return DEFAULT_ZOOM_LEVEL;
  return Math.min(ZOOM_LEVEL_MAX, Math.max(ZOOM_LEVEL_MIN, level));
}

export function defaultPrefs(): ShellPrefs {
  return {
    strip: { effect: DEFAULT_STRIP_EFFECT, motion: DEFAULT_STRIP_MOTION, glint: DEFAULT_STRIP_GLINT },
    view: { zoomLevel: DEFAULT_ZOOM_LEVEL },
    viewer: {},
  };
}

export function isStripEffect(value: unknown): value is StripEffect {
  return typeof value === "string" && STRIP_EFFECTS.some((e) => e === value);
}

export function isStripMotion(value: unknown): value is StripMotion {
  return typeof value === "string" && STRIP_MOTIONS.some((m) => m === value);
}

export function isStoredStripMotion(value: unknown): value is StoredStripMotion {
  return isStripMotion(value) || value === "sweep";
}

// Keep these viewer bounds aligned with app/frontend/src/lib/viewer-prefs.ts.
const FONT_BOUNDS = { min: 8, max: 24 };
const WIDTH_BOUNDS = { min: 160, max: 400 };
const QUAKE_OPACITY_BOUNDS = { min: 0.5, max: 1 };
const PANEL_HEIGHT_BOUNDS = { min: 48, max: 1200 };
const SERVER_PANEL_HEIGHT_BOUNDS = { min: 50, max: 1200 };

function isRecord(value: unknown): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null) return false;
  const prototype: unknown = Object.getPrototypeOf(value);
  return prototype === Object.prototype || prototype === null;
}

function parseBoundedNumber(value: unknown, bounds: { min: number; max: number }): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) {
    return Math.min(bounds.max, Math.max(bounds.min, value));
  }
}

function parseRoundedBoundedNumber(value: unknown, bounds: { min: number; max: number }): number | undefined {
  const clamped = parseBoundedNumber(value, bounds);
  if (clamped !== undefined) return Math.round(clamped);
}

function parseBoolean(value: unknown): boolean | undefined {
  if (typeof value === "boolean") return value;
}

function parseSessionsScope(value: unknown): SessionsScope | undefined {
  if (typeof value === "string") return SESSIONS_SCOPES.find((s) => s === value);
}

const VIEWER_VALIDATORS: { [K in keyof ViewerValues]: (value: unknown) => ViewerValues[K] | undefined } = {
  terminalFontSize: (value) => value === null ? null : parseBoundedNumber(value, FONT_BOUNDS),
  sidebarOpen: parseBoolean,
  sidebarWidth: (value) => parseBoundedNumber(value, WIDTH_BOUNDS),
  shellNotifications: parseBoolean,
  quakeOpacity: (value) => parseBoundedNumber(value, QUAKE_OPACITY_BOUNDS),
  sidebarSectionBoards: parseBoolean,
  sidebarSectionServer: parseBoolean,
  sidebarSectionPane: parseBoolean,
  sidebarSectionHost: parseBoolean,
  panelBoardsOpen: parseBoolean,
  panelServerOpen: parseBoolean,
  panelWindowOpen: parseBoolean,
  panelHostOpen: parseBoolean,
  panelBoardsHeight: (value) => parseRoundedBoundedNumber(value, PANEL_HEIGHT_BOUNDS),
  panelServerHeight: (value) => parseRoundedBoundedNumber(value, SERVER_PANEL_HEIGHT_BOUNDS),
  panelWindowHeight: (value) => parseRoundedBoundedNumber(value, PANEL_HEIGHT_BOUNDS),
  panelHostHeight: (value) => parseRoundedBoundedNumber(value, PANEL_HEIGHT_BOUNDS),
  sessionsScope: parseSessionsScope,
};

function isViewerKey(key: string): key is ViewerKey {
  return Object.hasOwn(VIEWER_VALIDATORS, key);
}

function applyViewerValue<K extends ViewerKey>(viewer: ViewerPrefs, key: K, raw: unknown): boolean {
  const value = VIEWER_VALIDATORS[key](raw);
  if (value === undefined) return false;
  viewer[key] = value;
  return true;
}

function parsePrefs(value: unknown): ShellPrefs {
  const prefs = defaultPrefs();
  if (typeof value !== "object" || value === null) return prefs;
  if ("strip" in value && typeof value.strip === "object" && value.strip !== null) {
    const strip = value.strip;
    if ("effect" in strip && isStripEffect(strip.effect)) prefs.strip.effect = strip.effect;
    if ("motion" in strip && isStoredStripMotion(strip.motion)) prefs.strip.motion = strip.motion;
    // An ABSENT glint key (a pre-glint file) resolves as `motion === "sweep"`
    // — the only stored motion that carried the highlight — so a stored plain
    // slide or cut keeps its no-highlight behaviour. A PRESENT but non-boolean
    // key falls back to the default per key (never discarding the other strip
    // keys, never inheriting the legacy inference).
    if (!("glint" in strip)) prefs.strip.glint = prefs.strip.motion === "sweep";
    else if (typeof strip.glint === "boolean") prefs.strip.glint = strip.glint;
  }
  if ("view" in value && typeof value.view === "object" && value.view !== null) {
    const view = value.view;
    if ("zoomLevel" in view && typeof view.zoomLevel === "number") {
      prefs.view.zoomLevel = clampZoomLevel(view.zoomLevel);
    }
  }
  if ("viewer" in value && isRecord(value.viewer)) {
    for (const [key, raw] of Object.entries(value.viewer)) {
      if (isViewerKey(key)) applyViewerValue(prefs.viewer, key, raw);
    }
  }
  return prefs;
}

/** Load the prefs; missing/unreadable/corrupt → defaults. */
export function loadPrefs(dir: string): ShellPrefs {
  let raw: string;
  try {
    raw = readFileSync(join(dir, FILE_NAME), "utf8");
  } catch {
    return defaultPrefs();
  }
  try {
    return parsePrefs(JSON.parse(raw));
  } catch {
    return defaultPrefs();
  }
}

/** Persist atomically: write a tmp file in the same directory, then rename over the target. */
export function savePrefs(dir: string, prefs: ShellPrefs): void {
  mkdirSync(dir, { recursive: true });
  const target = join(dir, FILE_NAME);
  const tmp = join(dir, `${FILE_NAME}.tmp-${process.pid}`);
  writeFileSync(tmp, JSON.stringify({ version: 1, ...prefs }, null, 2) + "\n", "utf8");
  renameSync(tmp, target);
}

/** A new-style strip write first rewrites a stored legacy `sweep` to slide +
 *  glint on, then the incoming key lands on top — so a stored `sweep` never
 *  silently swallows a Glint toggle or a motion change. */
function normalizeStoredSweep(prefs: ShellPrefs): void {
  if (prefs.strip.motion !== "sweep") return;
  prefs.strip.motion = "slide";
  prefs.strip.glint = true;
}

/**
 * Apply one validated update and persist it. Returns the new prefs, or null
 * when the key or value is invalid (nothing written).
 */
export function setPref(dir: string, key: unknown, value: unknown): ShellPrefs | null {
  if (typeof key !== "string") return null;
  const prefs = loadPrefs(dir);
  if (key === "strip.effect" && isStripEffect(value)) prefs.strip.effect = value;
  else if (key === "strip.motion" && isStoredStripMotion(value)) {
    normalizeStoredSweep(prefs);
    prefs.strip.motion = value;
  } else if (key === "strip.glint" && typeof value === "boolean") {
    normalizeStoredSweep(prefs);
    prefs.strip.glint = value;
  } else if (key.startsWith("viewer.")) {
    const viewerKey = key.slice("viewer.".length);
    if (!isViewerKey(viewerKey) || !applyViewerValue(prefs.viewer, viewerKey, value)) return null;
  } else return null;
  savePrefs(dir, prefs);
  return prefs;
}

/** Validate the batch before changing anything and fill absent keys in one write. */
export function seedViewerPrefs(dir: string, entries: unknown): { prefs: ShellPrefs; changedKeys: string[] } | null {
  if (!isRecord(entries)) return null;
  const seed: ViewerPrefs = {};
  for (const [key, raw] of Object.entries(entries)) {
    if (!isViewerKey(key) || !applyViewerValue(seed, key, raw)) return null;
  }
  const prefs = loadPrefs(dir);
  const missing = Object.entries(seed).filter(([key]) => !Object.hasOwn(prefs.viewer, key));
  if (missing.length > 0) {
    Object.assign(prefs.viewer, Object.fromEntries(missing));
    savePrefs(dir, prefs);
  }
  return { prefs, changedKeys: missing.map(([key]) => `viewer.${key}`) };
}

const LEGACY_PREFS_CHANGED_KEYS = new Set<string>([
  "viewer.terminalFontSize",
  "viewer.sidebarOpen",
  "viewer.sidebarWidth",
]);

export function prefChangeChannels(keys: readonly string[]): Set<"prefs:changed" | "prefs:viewer-changed"> {
  // Older host pages treat every prefs:changed event as a reason to reopen
  // their sidebar. Only strip keys and the original three viewer keys ride
  // prefs:changed; newer viewer keys ride prefs:viewer-changed.
  const channels = keys.map((key) =>
    key.startsWith("viewer.") && !LEGACY_PREFS_CHANGED_KEYS.has(key)
      ? "prefs:viewer-changed"
      : "prefs:changed",
  );
  return new Set(channels);
}

export function setZoomLevelPref(dir: string, level: number): ShellPrefs {
  const prefs = loadPrefs(dir);
  prefs.view.zoomLevel = clampZoomLevel(level);
  savePrefs(dir, prefs);
  return prefs;
}
