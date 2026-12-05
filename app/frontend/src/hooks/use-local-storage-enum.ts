import { useCallback, useEffect, useState } from "react";
import { notifyLocalStorageKey, subscribeLocalStorageKey } from "@/lib/local-storage-subscription";

function readPersisted<T extends string>(
  storageKey: string,
  defaultValue: T,
  allowedValues: readonly T[],
): T {
  try {
    const stored = localStorage.getItem(storageKey);
    if (stored != null && (allowedValues as readonly string[]).includes(stored)) {
      return stored as T;
    }
  } catch {
    // localStorage unavailable (SSR, privacy mode, sandboxed iframe)
  }
  return defaultValue;
}

/**
 * Persisted string-enum backed by `localStorage[storageKey]`. Values outside
 * `allowedValues` (including unset) resolve to `defaultValue`. Multiple
 * components subscribing to the same key stay in sync within a single tab via
 * an in-module pub/sub; cross-tab sync rides the native `storage` event for
 * free. Mirrors `useLocalStorageBoolean`.
 */
export function useLocalStorageEnum<T extends string>(
  storageKey: string,
  defaultValue: T,
  allowedValues: readonly T[],
): [T, (next: T) => void] {
  const [value, setValue] = useState<T>(() =>
    readPersisted(storageKey, defaultValue, allowedValues),
  );

  useEffect(() => {
    const unsubscribe = subscribeLocalStorageKey(storageKey, (raw) => {
      if (raw === undefined) {
        setValue(readPersisted(storageKey, defaultValue, allowedValues));
        return;
      }
      setValue(
        (allowedValues as readonly string[]).includes(raw) ? (raw as T) : defaultValue,
      );
    });
    // Resync in case another subscriber wrote between mount and effect.
    setValue(readPersisted(storageKey, defaultValue, allowedValues));
    return unsubscribe;
    // `allowedValues` is expected to be a module-level constant; spreading it
    // into the dep list would churn on inline arrays, so consumers must pass a
    // stable reference (all current consumers do).
  }, [storageKey, defaultValue, allowedValues]);

  const setter = useCallback(
    (next: T) => {
      try {
        localStorage.setItem(storageKey, next);
      } catch {
        // localStorage unavailable
      }
      notifyLocalStorageKey(storageKey, next);
    },
    [storageKey],
  );

  return [value, setter];
}
