import type { FabAgentPreset } from "@/api/client";

export const LAUNCHER_PRESET_MRU_KEY = "hexokit-launcher-preset-mru";
export const LAUNCHER_PRESET_MRU_MAX = 3;

function defaultStorage(): Storage | undefined {
  if (typeof window === "undefined") return undefined;
  try {
    return window.localStorage;
  } catch {
    return undefined;
  }
}

function dedupeCapped(names: readonly string[]): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  for (const name of names) {
    if (!name || seen.has(name)) continue;
    seen.add(name);
    out.push(name);
    if (out.length >= LAUNCHER_PRESET_MRU_MAX) break;
  }
  return out;
}

/** Read up to `LAUNCHER_PRESET_MRU_MAX` preset names from storage, returning `[]` on missing/corrupt/unavailable storage. */
export function readPresetMru(storage: Storage | undefined = defaultStorage()): string[] {
  if (!storage) return [];
  try {
    const raw = storage.getItem(LAUNCHER_PRESET_MRU_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return dedupeCapped(parsed.filter((item): item is string => typeof item === "string"));
  } catch {
    return [];
  }
}

/** Persist a deduplicated list of up to `LAUNCHER_PRESET_MRU_MAX` preset names, swallowing storage errors. */
export function writePresetMru(
  names: readonly string[],
  storage: Storage | undefined = defaultStorage(),
): void {
  if (!storage) return;
  try {
    storage.setItem(LAUNCHER_PRESET_MRU_KEY, JSON.stringify(dedupeCapped(names)));
  } catch {
    // Ignore quota / private-mode storage errors.
  }
}

/**
 * Filter stored MRU names against the live preset list; when none remain
 * (first run or all stored presets removed), seed up to 3 presets preferring
 * distinct CLIs different from `inheritedName`'s CLI.
 */
export function resolvePresetMru(
  stored: readonly string[],
  presets: readonly FabAgentPreset[],
  inheritedName?: string,
): string[] {
  const knownNames = new Set(presets.map((p) => p.name));
  const filtered = dedupeCapped(stored.filter((name) => knownNames.has(name)));
  if (filtered.length > 0) return filtered;
  if (presets.length === 0) return [];

  const inheritedPreset = inheritedName ? presets.find((p) => p.name === inheritedName) : undefined;
  const inheritedCli = inheritedPreset?.session?.cli;

  const picked: string[] = [];
  const pickedSet = new Set<string>();
  const usedClis = new Set<string>();

  const pick = (preset: FabAgentPreset) => {
    if (pickedSet.has(preset.name) || picked.length >= LAUNCHER_PRESET_MRU_MAX) return;
    pickedSet.add(preset.name);
    picked.push(preset.name);
    if (preset.session?.cli) usedClis.add(preset.session.cli);
  };

  // Pass 1: distinct CLIs different from the inherited preset's CLI (excluding inheritedName).
  for (const preset of presets) {
    if (picked.length >= LAUNCHER_PRESET_MRU_MAX) break;
    if (preset.name === inheritedName) continue;
    const cli = preset.session?.cli;
    if (!cli || cli === inheritedCli || usedClis.has(cli)) continue;
    pick(preset);
  }

  // Pass 2: fill remaining slots preferring distinct CLIs, excluding inheritedName first.
  for (const preset of presets) {
    if (picked.length >= LAUNCHER_PRESET_MRU_MAX) break;
    if (preset.name === inheritedName || pickedSet.has(preset.name)) continue;
    const cli = preset.session?.cli;
    if (cli && !usedClis.has(cli)) pick(preset);
  }

  // Pass 3: fill any remaining slots in preset order (excluding inheritedName first, then inheritedName last).
  for (const preset of presets) {
    if (picked.length >= LAUNCHER_PRESET_MRU_MAX) break;
    if (preset.name === inheritedName || pickedSet.has(preset.name)) continue;
    pick(preset);
  }

  if (picked.length < LAUNCHER_PRESET_MRU_MAX && inheritedPreset) {
    pick(inheritedPreset);
  }

  return picked;
}

/** Move `presetName` to index 0, remove duplicates, and cap at `LAUNCHER_PRESET_MRU_MAX`. */
export function promotePresetMru(current: readonly string[], presetName: string): string[] {
  if (!presetName) return dedupeCapped(current);
  return dedupeCapped([presetName, ...current]);
}
