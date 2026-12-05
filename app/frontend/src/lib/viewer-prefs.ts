import { isBindingTier, type BindingOverride, type BindingOverrides } from "./keybindings";
import { isMacroActionId, sameMacroAction, type MacroAction } from "./macros";

// Keep the bounds and shortcut limits aligned with app/desktop/src/prefs.ts.
export const TERMINAL_FONT_BOUNDS = { min: 8, max: 24, step: 1 };
export const SIDEBAR_WIDTH_BOUNDS = { default: 220, min: 160, max: 400 };
const MAX_OVERRIDES = 256;
const MAX_MACROS = 100;
const MAX_TEXT_LENGTH = 128;
const BINDING_CODE = /^[A-Za-z0-9]{1,32}$/;

export interface ViewerShortcuts {
  overrides: BindingOverrides;
  macros: MacroAction[];
}

interface ViewerValues {
  terminalFontSize: number | null;
  sidebarOpen: boolean;
  sidebarWidth: number;
  shortcuts: ViewerShortcuts;
}

export type ViewerPrefs = Partial<ViewerValues>;
export type ViewerPrefKey = keyof ViewerValues;
export type ViewerPrefValue<K extends ViewerPrefKey> = ViewerValues[K];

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
  if (!isRecord(value) || typeof value.code !== "string" || !BINDING_CODE.test(value.code) ||
      !isBindingTier(value.tier)) return;
  return { code: value.code, tier: value.tier };
}

function parseMacro(value: unknown): MacroAction | undefined {
  if (!isRecord(value) || value.kind !== "macro" || !boundedText(value.actionId) ||
      !isMacroActionId(value.actionId) || !boundedText(value.label) || !isRecord(value.target)) return;
  const { actionId, label, target } = value;
  if (target.type === "riff" && boundedText(target.riff_preset)) {
    return { actionId, kind: "macro", label, target: { type: "riff", riff_preset: target.riff_preset } };
  }
  if (target.type === "palette" && boundedText(target.paletteActionId) && !isMacroActionId(target.paletteActionId)) {
    return { actionId, kind: "macro", label, target: { type: "palette", paletteActionId: target.paletteActionId } };
  }
}

export function parseViewerShortcuts(value: unknown): ViewerShortcuts | undefined {
  if (!isRecord(value) || !isRecord(value.overrides) || !Array.isArray(value.macros)) return;
  const entries = Object.entries(value.overrides);
  if (entries.length > MAX_OVERRIDES || value.macros.length > MAX_MACROS) return;
  const overrides: [string, BindingOverride][] = [];
  for (const [id, raw] of entries) {
    const override = parseOverride(raw);
    if (!boundedText(id) || override === undefined) return;
    overrides.push([id, override]);
  }
  const macros: MacroAction[] = [];
  const ids = new Set<string>();
  for (const raw of value.macros) {
    const macro = parseMacro(raw);
    if (macro === undefined || ids.has(macro.actionId)) return;
    macros.push(macro);
    ids.add(macro.actionId);
  }
  return { overrides: Object.fromEntries(overrides), macros };
}

/** IPC gives each snapshot new objects even when the shortcut values match. */
export function sameViewerShortcuts(a: ViewerShortcuts | undefined, b: ViewerShortcuts | undefined): boolean {
  if (a === b) return true;
  if (!a || !b || a.macros.length !== b.macros.length) return false;
  const entries = Object.entries(a.overrides);
  if (entries.length !== Object.keys(b.overrides).length) return false;
  for (const [id, combo] of entries) {
    if (!Object.hasOwn(b.overrides, id)) return false;
    const other = b.overrides[id];
    if (combo !== other && (!combo || !other || combo.code !== other.code || combo.tier !== other.tier)) {
      return false;
    }
  }
  return a.macros.every((macro, index) => sameMacroAction(macro, b.macros[index]));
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
  const shortcuts = parseViewerShortcuts(viewer.shortcuts);
  if (font !== undefined) prefs.terminalFontSize = font;
  if (typeof viewer.sidebarOpen === "boolean") prefs.sidebarOpen = viewer.sidebarOpen;
  if (width !== undefined) prefs.sidebarWidth = width;
  if (shortcuts !== undefined) prefs.shortcuts = shortcuts;
  return prefs;
}
