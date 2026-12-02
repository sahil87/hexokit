/**
 * Picker-popover dismissal: Escape (capture phase, so the popover's own close
 * runs before any page-level handler) and a mousedown outside `containerRef`.
 * The outside listener attaches on the next tick so the click that opened the
 * popover does not immediately close it. `ignoreSelector` exempts opener
 * elements whose own click handler toggles the popover. `disabled` yields all
 * dismissal keys and clicks to a nested dialog.
 */
import { useEffect, type RefObject } from "react";

export function usePopoverDismiss(
  containerRef: RefObject<HTMLElement | null>,
  onClose: () => void,
  ignoreSelector?: string,
  disabled = false,
): void {
  useEffect(() => {
    function handleKeyDown(event: KeyboardEvent) {
      if (disabled || event.key !== "Escape") return;
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
    function handleMouseDown(event: MouseEvent) {
      if (disabled) return;
      const target = event.target;
      if (ignoreSelector && target instanceof Element && target.closest(ignoreSelector)) return;
      if (containerRef.current && !containerRef.current.contains(target as Node)) onClose();
    }
    document.addEventListener("keydown", handleKeyDown, true);
    const timer = setTimeout(() => document.addEventListener("mousedown", handleMouseDown), 0);
    return () => {
      clearTimeout(timer);
      document.removeEventListener("keydown", handleKeyDown, true);
      document.removeEventListener("mousedown", handleMouseDown);
    };
  }, [containerRef, onClose, ignoreSelector, disabled]);
}
