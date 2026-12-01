/**
 * Picker-popover dismissal: Escape (capture phase, so the popover's own close
 * runs before any page-level handler) and a mousedown outside `containerRef`.
 * The outside listener attaches on the next tick so the click that opened the
 * popover does not immediately close it.
 */
import { useEffect, type RefObject } from "react";

export function usePopoverDismiss(containerRef: RefObject<HTMLElement | null>, onClose: () => void): void {
  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
    function handleMouseDown(event: MouseEvent) {
      if (containerRef.current && !containerRef.current.contains(event.target as Node)) onClose();
    }
    document.addEventListener("keydown", handleKeyDown, true);
    const timer = setTimeout(() => document.addEventListener("mousedown", handleMouseDown), 0);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("keydown", handleKeyDown, true);
      document.removeEventListener("mousedown", handleMouseDown);
    };
  }, [containerRef, onClose]);
}
