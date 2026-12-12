import { useSyncExternalStore } from "react";
import type { WindowInfo } from "@/types";

export const UNREAD_STORAGE_KEY = "hexokit-unread-tabs";

const listeners = new Set<() => void>();
const prevAgentState = new Map<string, string>();
let unreadSet: Set<string> | null = null;

function ensureLoaded(): Set<string> {
  if (unreadSet !== null) return unreadSet;
  unreadSet = new Set<string>();
  try {
    const raw = typeof localStorage !== "undefined" ? localStorage.getItem(UNREAD_STORAGE_KEY) : null;
    if (raw) {
      const parsed: unknown = JSON.parse(raw);
      if (Array.isArray(parsed)) {
        for (const item of parsed) {
          if (typeof item === "string" && item) unreadSet.add(item);
        }
      }
    }
  } catch {
    // Ignore storage errors (private mode / quota).
  }
  return unreadSet;
}

function persistStorage(): void {
  const set = ensureLoaded();
  try {
    if (typeof localStorage !== "undefined") {
      if (set.size === 0) {
        localStorage.removeItem(UNREAD_STORAGE_KEY);
      } else {
        localStorage.setItem(UNREAD_STORAGE_KEY, JSON.stringify([...set]));
      }
    }
  } catch {
    // Ignore storage errors.
  }
}

function notifyListeners(): void {
  for (const listener of listeners) {
    listener();
  }
}

export function windowUnreadKey(server: string | undefined, windowId: string): string {
  return server ? `${server}:${windowId}` : windowId;
}

export function isWindowUnread(server: string | undefined, windowId: string): boolean {
  if (!windowId) return false;
  const set = ensureLoaded();
  return set.has(windowUnreadKey(server, windowId)) || (!!server && set.has(windowId));
}

export function markWindowRead(server: string | undefined, windowId: string): void {
  if (!windowId) return;
  const set = ensureLoaded();
  const key = windowUnreadKey(server, windowId);
  const removedKey = set.delete(key);
  const removedBare = server ? set.delete(windowId) : false;
  if (removedKey || removedBare) {
    persistStorage();
    notifyListeners();
  }
}

/**
 * Resolve and update a window's unread state from its current `agentState` and
 * selection posture:
 * - If `explicitUnread` is provided, return it directly.
 * - When `isSelected` is undefined (mounts such as `StatusBar`, `StatusPanel`,
 *   or `SurfaceLayout` that display the active window without tracking tab
 *   selection), read `isWindowUnread` without mutating `prevAgentState` or
 *   `unreadSet`.
 * - While `isSelected` is true, clear any unread mark and record `agentState`.
 * - When `isSelected` is false:
 *   - If `agentState` is `"active"` or `"waiting"`, clear any prior unread mark
 *     so completion of the new turn will mark unread fresh.
 *   - If `agentState` is `"idle"` and the previous observed state for this
 *     window was `"active"` or `"waiting"`, mark the window unread (`true`).
 */
export function resolveUnreadState(
  server: string | undefined,
  win: WindowInfo,
  isSelected?: boolean,
  explicitUnread?: boolean,
): boolean {
  if (explicitUnread !== undefined) return explicitUnread;
  if (!win.windowId) return false;
  if (isSelected === undefined) {
    return isWindowUnread(server, win.windowId);
  }

  const set = ensureLoaded();
  const key = windowUnreadKey(server, win.windowId);
  const current = win.agentState ?? "";
  const prev = prevAgentState.get(key);
  prevAgentState.set(key, current);

  if (isSelected) {
    const removedKey = set.delete(key);
    const removedBare = server ? set.delete(win.windowId) : false;
    if (removedKey || removedBare) persistStorage();
    return false;
  }

  if (current === "active" || current === "waiting") {
    const removedKey = set.delete(key);
    const removedBare = server ? set.delete(win.windowId) : false;
    if (removedKey || removedBare) persistStorage();
    return false;
  }

  if (current === "idle" && (prev === "active" || prev === "waiting")) {
    if (!set.has(key)) {
      set.add(key);
      persistStorage();
    }
    return true;
  }

  return set.has(key) || (!!server && set.has(win.windowId));
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function useWindowUnread(server: string | undefined, windowId: string): boolean {
  return useSyncExternalStore(
    subscribe,
    () => isWindowUnread(server, windowId),
    () => false,
  );
}

/** Reset in-memory and persisted state between unit tests. */
export function resetUnreadStoreForTests(): void {
  prevAgentState.clear();
  unreadSet = new Set<string>();
  try {
    if (typeof localStorage !== "undefined") {
      localStorage.removeItem(UNREAD_STORAGE_KEY);
    }
  } catch {
    // Ignore storage errors.
  }
  notifyListeners();
}
