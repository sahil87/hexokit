import { useLocalStorageBoolean } from "./use-local-storage-boolean";

export const STATUS_BAR_EXPANDED_STORAGE_KEY = "hexokit-status-bar-expanded";

/**
 * Persisted viewer preference controlling whether the full-width bottom
 * StatusBar is expanded on desktop sidebar-bearing routes. Defaults to
 * `false` (snug sidebar footer with `›` expand toggle).
 */
export function useStatusBarExpanded(): [boolean, (next: boolean) => void] {
  return useLocalStorageBoolean(STATUS_BAR_EXPANDED_STORAGE_KEY, false);
}
