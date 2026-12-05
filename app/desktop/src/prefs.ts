/**
 * Desktop-app preferences store: `<userData>/prefs.json` (schema version 1) —
 * settings that belong to the desktop APP rather than to any one host: they
 * cannot live in localStorage (every host is a separate origin inside the
 * shell, so a choice made on one host would vanish on switching) nor in a
 * host's config.yaml (the app is not a property of any host).
 *
 * The SPA mirrors the titlebar strip's effect and motion sets in
 * lib/shell-strip.ts. The View menu owns `view.zoomLevel`.
 *
 * Deliberately electron-free — the data directory is a parameter (main.ts
 * passes `app.getPath('userData')`), the `windows.ts` discipline: tmp-file-
 * then-rename writes (atomic on POSIX), and a missing, corrupt, or
 * wrong-shape file recovers as the defaults; an unknown value for one key
 * falls back to that key's default without discarding the others.
 */

import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export const STRIP_EFFECTS = ["glow", "livery", "halftone", "hex", "scan", "edge", "flat"] as const;
export type StripEffect = (typeof STRIP_EFFECTS)[number];

export const STRIP_MOTIONS = ["slide", "sweep", "cut"] as const;
export type StripMotion = (typeof STRIP_MOTIONS)[number];

const BINDING_TIERS = ["shifted", "cmd", "ctrl", "optcmd"] as const;
type BindingTier = (typeof BINDING_TIERS)[number];
type BindingOverride = { code: string; tier: BindingTier } | null;
type MacroTarget = { type: "riff"; riff_preset: string } | { type: "palette"; paletteActionId: string };
type Macro = { actionId: string; kind: "macro"; label: string; target: MacroTarget };

export interface ViewerShortcuts {
  overrides: Record<string, BindingOverride>;
  macros: Macro[];
}

interface ViewerValues {
  terminalFontSize: number | null;
  sidebarOpen: boolean;
  sidebarWidth: number;
  shortcuts: ViewerShortcuts;
}

/** An absent key is seedable. An explicit null font is a saved reset. */
export type ViewerPrefs = Partial<ViewerValues>;
type ViewerKey = keyof ViewerValues;

export interface ShellPrefs {
  strip: { effect: StripEffect; motion: StripMotion };
  view: { zoomLevel: number };
  viewer: ViewerPrefs;
}

/** The preference keys `prefs:set` accepts. */
export type PrefKey = "strip.effect" | "strip.motion" | `viewer.${ViewerKey}`;

const FILE_NAME = "prefs.json";

export const DEFAULT_STRIP_EFFECT: StripEffect = "glow";
export const DEFAULT_STRIP_MOTION: StripMotion = "slide";
export const DEFAULT_ZOOM_LEVEL = 0;
export const ZOOM_LEVEL_STEP = 0.5;
// The menu's half-level steps nearest Chromium's 0.25× and 5× limits.
export const ZOOM_LEVEL_MIN = -7.5;
export const ZOOM_LEVEL_MAX = 8.5;

export function clampZoomLevel(level: number): number {
  if (!Number.isFinite(level)) return DEFAULT_ZOOM_LEVEL;
  return Math.min(ZOOM_LEVEL_MAX, Math.max(ZOOM_LEVEL_MIN, level));
}

export function defaultPrefs(): ShellPrefs {
  return {
    strip: { effect: DEFAULT_STRIP_EFFECT, motion: DEFAULT_STRIP_MOTION },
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

// Keep these viewer bounds and the shortcut validation contract aligned with
// app/frontend/src/lib/viewer-prefs.ts and its keybindings tier registry.
const FONT_BOUNDS = { min: 8, max: 24 };
const WIDTH_BOUNDS = { min: 160, max: 400 };
const MAX_OVERRIDES = 256;
const MAX_MACROS = 100;
const MAX_TEXT_LENGTH = 128;
const BINDING_CODE = /^[A-Za-z0-9]{1,32}$/;
const MACRO_PREFIX = "macro:";

function isRecord(value: unknown): value is Record<string, unknown> {
  if (typeof value !== "object" || value === null) return false;
  const prototype: unknown = Object.getPrototypeOf(value);
  return prototype === Object.prototype || prototype === null;
}

function boundedText(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= MAX_TEXT_LENGTH;
}

function parseOverride(value: unknown): BindingOverride | undefined {
  if (value === null) return null;
  if (!isRecord(value) || typeof value.code !== "string" || !BINDING_CODE.test(value.code)) return;
  const tier = BINDING_TIERS.find((entry) => entry === value.tier);
  if (tier !== undefined) return { code: value.code, tier };
}

function parseMacro(value: unknown): Macro | undefined {
  if (!isRecord(value) || value.kind !== "macro" || !boundedText(value.actionId) ||
      !value.actionId.startsWith(MACRO_PREFIX) || !boundedText(value.label) || !isRecord(value.target)) return;
  const { actionId, label, target } = value;
  if (target.type === "riff" && boundedText(target.riff_preset)) {
    return { actionId, kind: "macro", label, target: { type: "riff", riff_preset: target.riff_preset } };
  }
  if (target.type === "palette" && boundedText(target.paletteActionId) &&
      !target.paletteActionId.startsWith(MACRO_PREFIX)) {
    return { actionId, kind: "macro", label, target: { type: "palette", paletteActionId: target.paletteActionId } };
  }
}

function parseShortcuts(value: unknown): ViewerShortcuts | undefined {
  if (!isRecord(value) || !isRecord(value.overrides) || !Array.isArray(value.macros)) return;
  const entries = Object.entries(value.overrides);
  if (entries.length > MAX_OVERRIDES || value.macros.length > MAX_MACROS) return;
  const overrides: [string, BindingOverride][] = [];
  for (const [id, raw] of entries) {
    const override = parseOverride(raw);
    if (!boundedText(id) || override === undefined) return;
    overrides.push([id, override]);
  }
  const macros: Macro[] = [];
  const ids = new Set<string>();
  for (const raw of value.macros) {
    const macro = parseMacro(raw);
    if (macro === undefined || ids.has(macro.actionId)) return;
    macros.push(macro);
    ids.add(macro.actionId);
  }
  return { overrides: Object.fromEntries(overrides), macros };
}

function parseBoundedNumber(value: unknown, bounds: { min: number; max: number }): number | undefined {
  if (typeof value === "number" && Number.isFinite(value)) {
    return Math.min(bounds.max, Math.max(bounds.min, value));
  }
}

const VIEWER_VALIDATORS: { [K in keyof ViewerValues]: (value: unknown) => ViewerValues[K] | undefined } = {
  terminalFontSize: (value) => value === null ? null : parseBoundedNumber(value, FONT_BOUNDS),
  sidebarOpen: (value) => typeof value === "boolean" ? value : undefined,
  sidebarWidth: (value) => parseBoundedNumber(value, WIDTH_BOUNDS),
  shortcuts: parseShortcuts,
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
    if ("motion" in strip && isStripMotion(strip.motion)) prefs.strip.motion = strip.motion;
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

/**
 * Apply one validated update and persist it. Returns the new prefs, or null
 * when the key or value is invalid (nothing written).
 */
export function setPref(dir: string, key: unknown, value: unknown): ShellPrefs | null {
  if (typeof key !== "string") return null;
  const prefs = loadPrefs(dir);
  if (key === "strip.effect" && isStripEffect(value)) prefs.strip.effect = value;
  else if (key === "strip.motion" && isStripMotion(value)) prefs.strip.motion = value;
  else if (key.startsWith("viewer.")) {
    const viewerKey = key.slice("viewer.".length);
    if (!isViewerKey(viewerKey) || !applyViewerValue(prefs.viewer, viewerKey, value)) return null;
  } else return null;
  savePrefs(dir, prefs);
  return prefs;
}

/** Validate the batch before changing anything and fill absent keys in one write. */
export function seedViewerPrefs(dir: string, entries: unknown): { prefs: ShellPrefs; changed: boolean } | null {
  if (!isRecord(entries)) return null;
  const seed: ViewerPrefs = {};
  for (const [key, raw] of Object.entries(entries)) {
    if (!isViewerKey(key) || !applyViewerValue(seed, key, raw)) return null;
  }
  const prefs = loadPrefs(dir);
  const missing = Object.entries(seed).filter(([key]) => !Object.hasOwn(prefs.viewer, key));
  if (missing.length === 0) return { prefs, changed: false };
  Object.assign(prefs.viewer, Object.fromEntries(missing));
  savePrefs(dir, prefs);
  return { prefs, changed: true };
}

export function setZoomLevelPref(dir: string, level: number): ShellPrefs {
  const prefs = loadPrefs(dir);
  prefs.view.zoomLevel = clampZoomLevel(level);
  savePrefs(dir, prefs);
  return prefs;
}
