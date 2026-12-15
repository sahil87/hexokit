import { useCallback, useSyncExternalStore } from "react";
import {
  notifyLocalStorageKey,
  subscribeLocalStorageKey,
} from "./local-storage-subscription";

export const STATUS_BADGE_STYLE_KEY = "hexokit-status-badge-style";

export const STATUS_BADGE_STYLES = ["hex", "matrix4", "matrix3"] as const;
export type StatusBadgeStyle = (typeof STATUS_BADGE_STYLES)[number];

export const DEFAULT_STATUS_BADGE_STYLE: StatusBadgeStyle = "hex";

export function parseStatusBadgeStyle(raw: unknown): StatusBadgeStyle {
  if (typeof raw === "string") {
    const match = STATUS_BADGE_STYLES.find((s) => s === raw);
    if (match) return match;
  }
  return DEFAULT_STATUS_BADGE_STYLE;
}

export function readStatusBadgeStyle(): StatusBadgeStyle {
  try {
    return parseStatusBadgeStyle(localStorage.getItem(STATUS_BADGE_STYLE_KEY));
  } catch {
    return DEFAULT_STATUS_BADGE_STYLE;
  }
}

export function writeStatusBadgeStyle(style: StatusBadgeStyle): void {
  const normalized = parseStatusBadgeStyle(style);
  try {
    localStorage.setItem(STATUS_BADGE_STYLE_KEY, normalized);
  } catch {
    // Storage unavailable; still notify in-page subscribers.
  }
  notifyLocalStorageKey(STATUS_BADGE_STYLE_KEY, normalized);
}

function subscribe(onStoreChange: () => void): () => void {
  return subscribeLocalStorageKey(STATUS_BADGE_STYLE_KEY, onStoreChange);
}

/** Reactive viewer preference for StatusDot's execution badge style (`hex` = H1
 *  default, `matrix4` = V1 4×4 LED matrix, `matrix3` = V4 3×3 LED matrix). */
export function useStatusBadgeStyle(): [StatusBadgeStyle, (style: StatusBadgeStyle) => void] {
  const style = useSyncExternalStore(
    subscribe,
    readStatusBadgeStyle,
    () => DEFAULT_STATUS_BADGE_STYLE,
  );
  const setStyle = useCallback((next: StatusBadgeStyle) => {
    writeStatusBadgeStyle(next);
  }, []);
  return [style, setStyle];
}
