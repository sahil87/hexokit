import { useCallback, useEffect, useState } from "react";
import { notifyLocalStorageKey, subscribeLocalStorageKey } from "@/lib/local-storage-subscription";
import { viewerBooleanKeyForStorage } from "@/lib/viewer-prefs-cache";
import { getViewerPrefsSnapshot, useViewerPrefs, writeViewerPref } from "@/lib/viewer-prefs-store";

function readPersisted(storageKey: string, defaultValue: boolean): boolean {
  try {
    const stored = localStorage.getItem(storageKey);
    if (stored === "true") return true;
    if (stored === "false") return false;
  } catch {
    // localStorage unavailable (SSR, privacy mode, sandboxed iframe)
  }
  return defaultValue;
}

/**
 * Persisted boolean backed by `localStorage[storageKey]`, and synced across
 * desktop hosts via `viewer.*` when `storageKey` is a mapped left-panel key.
 * Multiple components subscribing to the same key stay in sync within a single
 * tab via `local-storage-subscription`; cross-tab sync rides the native
 * `storage` event.
 */
export function useLocalStorageBoolean(
  storageKey: string,
  defaultValue: boolean,
): [boolean, (next: boolean) => void] {
  const viewerKey = viewerBooleanKeyForStorage(storageKey);
  const viewer = useViewerPrefs();
  const [value, setValue] = useState(() => readPersisted(storageKey, defaultValue));

  useEffect(() => {
    const unsubscribe = subscribeLocalStorageKey(storageKey, (raw) => {
      if (viewerKey !== undefined && getViewerPrefsSnapshot().sharesSidebarLayout && getViewerPrefsSnapshot().confirmed !== null) {
        return;
      }
      if (raw === "true") {
        setValue(true);
        return;
      }
      if (raw === "false") {
        setValue(false);
        return;
      }
      setValue(readPersisted(storageKey, defaultValue));
    });
    // Resync in case another subscriber wrote between mount and effect.
    setValue(readPersisted(storageKey, defaultValue));
    return unsubscribe;
  }, [storageKey, defaultValue, viewerKey]);

  const setter = useCallback(
    (next: boolean) => {
      const saveLocal = () => {
        try {
          localStorage.setItem(storageKey, String(next));
        } catch {
          // localStorage unavailable
        }
        setValue(next);
        notifyLocalStorageKey(storageKey, String(next));
      };
      if (viewerKey !== undefined) {
        writeViewerPref(viewerKey, next, saveLocal);
        return;
      }
      saveLocal();
    },
    [storageKey, viewerKey],
  );

  const appWide = viewerKey !== undefined && viewer.confirmed !== null && viewer.sharesSidebarLayout;
  const effectiveValue =
    viewerKey !== undefined
      ? (viewer.effective[viewerKey] ?? (appWide ? defaultValue : value))
      : value;

  return [effectiveValue, setter];
}
