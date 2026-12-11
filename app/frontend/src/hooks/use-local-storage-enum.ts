import { useCallback, useEffect, useState } from "react";
import { notifyLocalStorageKey, subscribeLocalStorageKey } from "@/lib/local-storage-subscription";
import { SESSIONS_SCOPES } from "@/lib/viewer-prefs";
import { SESSIONS_SCOPE_STORAGE_KEY } from "@/lib/viewer-prefs-cache";
import { getViewerPrefsSnapshot, useViewerPrefs, writeViewerPref } from "@/lib/viewer-prefs-store";

function findAllowedValue<T extends string>(
  raw: string | null | undefined,
  allowedValues: readonly T[],
): T | undefined {
  if (raw == null) return undefined;
  return allowedValues.find((v) => v === raw);
}

function readPersisted<T extends string>(
  storageKey: string,
  defaultValue: T,
  allowedValues: readonly T[],
): T {
  try {
    const stored = localStorage.getItem(storageKey);
    const matched = findAllowedValue(stored, allowedValues);
    if (matched !== undefined) return matched;
  } catch {
    // localStorage unavailable (SSR, privacy mode, sandboxed iframe)
  }
  return defaultValue;
}

/**
 * Persisted string-enum backed by `localStorage[storageKey]`, and synced
 * across desktop hosts via `viewer.sessionsScope` when `storageKey` is
 * `hexokit-panel-sessions-scope`. Values outside `allowedValues` (including
 * unset) resolve to `defaultValue`. Multiple components subscribing to the same
 * key stay in sync within a single tab via an in-module pub/sub; cross-tab sync
 * rides the native `storage` event for free. Mirrors `useLocalStorageBoolean`.
 */
export function useLocalStorageEnum<T extends string>(
  storageKey: string,
  defaultValue: T,
  allowedValues: readonly T[],
): [T, (next: T) => void] {
  const isSessionsScope = storageKey === SESSIONS_SCOPE_STORAGE_KEY;
  const viewer = useViewerPrefs();
  const [value, setValue] = useState<T>(() =>
    readPersisted(storageKey, defaultValue, allowedValues),
  );

  useEffect(() => {
    const unsubscribe = subscribeLocalStorageKey(storageKey, (raw) => {
      if (isSessionsScope && getViewerPrefsSnapshot().sharesSidebarLayout && getViewerPrefsSnapshot().confirmed !== null) {
        return;
      }
      if (raw === undefined) {
        setValue(readPersisted(storageKey, defaultValue, allowedValues));
        return;
      }
      setValue(findAllowedValue(raw, allowedValues) ?? defaultValue);
    });
    // Resync in case another subscriber wrote between mount and effect.
    setValue(readPersisted(storageKey, defaultValue, allowedValues));
    return unsubscribe;
    // `allowedValues` is expected to be a module-level constant; spreading it
    // into the dep list would churn on inline arrays, so consumers must pass a
    // stable reference (all current consumers do).
  }, [storageKey, defaultValue, allowedValues, isSessionsScope]);

  const setter = useCallback(
    (next: T) => {
      const saveLocal = () => {
        try {
          localStorage.setItem(storageKey, next);
        } catch {
          // localStorage unavailable
        }
        setValue(next);
        notifyLocalStorageKey(storageKey, next);
      };
      if (isSessionsScope) {
        const validScope = SESSIONS_SCOPES.find((s) => s === next);
        if (validScope !== undefined) {
          writeViewerPref("sessionsScope", validScope, saveLocal);
          return;
        }
      }
      saveLocal();
    },
    [storageKey, isSessionsScope],
  );

  const appWide = isSessionsScope && viewer.confirmed !== null && viewer.sharesSidebarLayout;
  const viewerMatched = isSessionsScope
    ? findAllowedValue(viewer.effective.sessionsScope, allowedValues)
    : undefined;
  const effectiveValue =
    viewerMatched ?? (appWide ? defaultValue : value);

  return [effectiveValue, setter];
}
