import { useCallback, useEffect, useState } from "react";
import { builtinBoard, defaultBoardAutofit } from "@/lib/builtin-boards";

/** Per-board autofit-preference localStorage key prefix. */
export const BOARD_AUTOFIT_LOCALSTORAGE_PREFIX = "hexokit:board-autofit:";

/**
 * Stored sentinels for explicit autofit overrides. When the key is absent
 * (`null`), `readAutofit` falls back to `defaultBoardAutofit(board)` (`true`
 * for `conductors`, `false` for `operators` and pinned boards). Any other
 * malformed value reads as `false`.
 */
const AUTOFIT_ON = "on";
const AUTOFIT_OFF = "off";

function storageKey(board: string): string {
  const canonical = builtinBoard(board)?.name ?? board;
  return `${BOARD_AUTOFIT_LOCALSTORAGE_PREFIX}${canonical}`;
}

function readAutofit(board: string): boolean {
  const fallback = defaultBoardAutofit(board);
  if (typeof window === "undefined") return fallback;
  try {
    const raw = window.localStorage.getItem(storageKey(board));
    if (raw === null) return fallback;
    if (raw === AUTOFIT_ON) return true;
    if (raw === AUTOFIT_OFF) return false;
    return false;
  } catch {
    // localStorage unavailable — fall back to board default.
    return fallback;
  }
}

function writeAutofit(board: string, on: boolean) {
  if (typeof window === "undefined") return;
  try {
    if (on === defaultBoardAutofit(board)) {
      window.localStorage.removeItem(storageKey(board));
    } else {
      window.localStorage.setItem(storageKey(board), on ? AUTOFIT_ON : AUTOFIT_OFF);
    }
  } catch {
    // localStorage unavailable / quota exceeded — non-fatal.
  }
}

/**
 * Per-board autofit preference with localStorage persistence. Returns the
 * current `autofit` flag and a `toggleAutofit` setter that persists the flip.
 * State reloads when `board` changes (mirrors the `useEffect`-on-`board` reload
 * in `usePaneWidths`). Default when no key is stored: off (current behavior).
 */
export function useBoardAutofit(board: string): {
  autofit: boolean;
  toggleAutofit: () => void;
} {
  const [autofit, setAutofit] = useState<boolean>(() => readAutofit(board));

  // Reload when the board changes.
  useEffect(() => {
    setAutofit(readAutofit(board));
  }, [board]);

  const toggleAutofit = useCallback(() => {
    setAutofit((prev) => {
      const next = !prev;
      writeAutofit(board, next);
      return next;
    });
  }, [board]);

  return { autofit, toggleAutofit };
}
