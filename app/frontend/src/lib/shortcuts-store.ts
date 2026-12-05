import { useEffect, useState } from "react";
import { KEYBINDINGS_STORAGE_KEY, readStoredOverrides, writeStoredOverrides } from "./keybindings";
import { MACROS_STORAGE_KEY, migrateLegacyMacros, readStoredMacros, writeStoredMacros } from "./macros";
import { getViewerPrefsSnapshot, useViewerPrefs, writeViewerPref } from "./viewer-prefs-store";
import type { ViewerShortcuts } from "./viewer-prefs";

const localListeners = new Set<(shortcuts: ViewerShortcuts) => void>();

function readLocalShortcuts(): ViewerShortcuts {
  return { overrides: readStoredOverrides(), macros: readStoredMacros() };
}

export function readShortcuts(): ViewerShortcuts {
  const { confirmed, effective } = getViewerPrefsSnapshot();
  return effective.shortcuts ?? (confirmed === null ? readLocalShortcuts() : EMPTY_SHORTCUTS);
}

export function writeShortcuts(next: ViewerShortcuts, changed: readonly (keyof ViewerShortcuts)[]): void {
  writeViewerPref("shortcuts", next, () => {
    if (changed.includes("overrides")) writeStoredOverrides(next.overrides);
    if (changed.includes("macros")) writeStoredMacros(next.macros);
    for (const notify of localListeners) notify(next);
  });
}

export function useShortcuts(): ViewerShortcuts {
  const { confirmed, effective } = useViewerPrefs();
  const [local, setLocal] = useState(readLocalShortcuts);

  useEffect(() => {
    migrateLegacyMacros();
    localListeners.add(setLocal);
    function onStorage(event: StorageEvent) {
      if (getViewerPrefsSnapshot().confirmed !== null) return;
      if (event.key === KEYBINDINGS_STORAGE_KEY || event.key === MACROS_STORAGE_KEY) {
        setLocal(readLocalShortcuts());
      }
    }
    window.addEventListener("storage", onStorage);
    setLocal(readLocalShortcuts());
    return () => {
      localListeners.delete(setLocal);
      window.removeEventListener("storage", onStorage);
    };
  }, []);

  // The per-origin snapshot also supplies the first paint before capability
  // detection. In shell mode the cache's storage events cannot replace it.
  return effective.shortcuts ?? (confirmed === null ? local : EMPTY_SHORTCUTS);
}

const EMPTY_SHORTCUTS: ViewerShortcuts = { overrides: {}, macros: [] };
