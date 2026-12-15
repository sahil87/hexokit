import { useSyncExternalStore } from "react";
import type { WindowInfo } from "@/types";

export const UNREAD_STORAGE_KEY = "hexokit-unread-tabs";

const listeners = new Set<() => void>();
const prevAgentState = new Map<string, string>();
const resultKey = "hexokit-observed-results";
const observed = new Map<string, string>();
let restored = false;

// Keep a bounded cursor per pane and conversation. A cancelled or missed turn
// cannot create a new cursor. Persist across reloads without storing messages.
function observeResults(key: string, win: WindowInfo): boolean {
  if (!restored) {
    restored = true;
    try {
      const saved: unknown = JSON.parse(localStorage.getItem(resultKey) ?? "[]");
      if (Array.isArray(saved)) {
        for (const item of saved.slice(-256)) {
          if (Array.isArray(item) && typeof item[0] === "string" && typeof item[1] === "string")
            observed.set(item[0], item[1]);
        }
      }
    } catch { /* storage unavailable */ }
  }
  let changed = false;
  let delivered = false;
  for (const pane of win.panes ?? []) {
    if (!pane.agentSessionRef || !pane.agentProvider) continue;
    const id = JSON.stringify([key, pane.paneId, pane.agentProvider, pane.agentSessionRef]);
    const previous = observed.get(id);
    const result = pane.agentResultId;
    // On first observation establish a baseline without replaying old history.
    if (previous !== undefined && (!result || result === previous)) continue;
    if (previous !== undefined && result) delivered = true;
    observed.delete(id);
    observed.set(id, result ?? "");
    if (observed.size > 256) observed.delete(observed.keys().next().value!);
    changed = true;
  }
  if (changed) {
    try { localStorage.setItem(resultKey, JSON.stringify([...observed])); }
    catch { /* retain the in-memory cursor */ }
  }
  return delivered;
}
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
 * - When `isSelected` is undefined (mounts such as `StatusBar` or
 *   `StatusPanel` that display the active window without tracking tab
 *   selection), read `isWindowUnread` without mutating `prevAgentState` or
 *   `unreadSet`.
 * - While `isSelected` is true, clear any unread mark and record `agentState`.
 * - A new result from an identified session marks unread. Starting work
 *   leaves it intact. Older servers without pane identities use the legacy
 *   observed-transition fallback.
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
  const delivered = observeResults(key, win);

  if (isSelected) {
    const removedKey = set.delete(key);
    const removedBare = server ? set.delete(win.windowId) : false;
    if (removedKey || removedBare) persistStorage();
    return false;
  }

  // Only the pane driving the idle transition can suppress the fallback.
  // An interrupted sibling must not hide another pane's answer.
  const interrupted = win.panes?.some(
    (pane) => pane.agentInterrupted && (!win.statusPaneId || win.statusPaneId === pane.paneId),
  );
  const legacy = !win.panes?.some(
    (pane) =>
      pane.agentSessionRef &&
      (pane.agentResultId || pane.agentProvider === "codex" || pane.agentProvider === "claude"),
  );
  const settled = current === "idle" && (prev === "active" || prev === "waiting");
  if (delivered || (legacy && settled && !interrupted)) {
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
  observed.clear();
  restored = false;
  unreadSet = new Set<string>();
  try {
    if (typeof localStorage !== "undefined") {
      localStorage.removeItem(UNREAD_STORAGE_KEY);
      localStorage.removeItem(resultKey);
    }
  } catch {
    // Ignore storage errors.
  }
  notifyListeners();
}
