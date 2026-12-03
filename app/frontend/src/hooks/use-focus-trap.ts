import { useEffect, useRef } from "react";

const FOCUSABLE = "button, [href], input, select, textarea, [tabindex]";
/** Any modal layer: the Settings overlay, the palette, a nested confirm. */
export const MODAL_LAYER_SELECTOR = ':is([role="dialog"], [role="alertdialog"])[aria-modal="true"]';
const MODAL = MODAL_LAYER_SELECTOR;

/** Marks an in-progress inline task (e.g. a preset name form): whenever the
 *  layer (re)activates, focus already inside it stays, else its first stop
 *  takes focus. */
export const FOCUS_OWNER_ATTR = "data-focus-owner";

export function hasNestedModal(container: HTMLElement): boolean {
  return container.querySelector(MODAL) !== null;
}

export function isTabStop(element: HTMLElement): boolean {
  if (!element.matches(FOCUSABLE) || element.tabIndex < 0 ||
      element.matches(':disabled, [aria-disabled="true"], input[type="hidden"]') ||
      element.closest('[hidden], [inert], [aria-hidden="true"]')) return false;

  if (typeof element.checkVisibility === "function") {
    return element.checkVisibility({ visibilityProperty: true });
  }
  if (getComputedStyle(element).visibility !== "visible") return false;
  for (let ancestor: HTMLElement | null = element; ancestor; ancestor = ancestor.parentElement) {
    if (getComputedStyle(ancestor).display === "none") return false;
  }
  return true;
}

export function tabStops(container: HTMLElement): HTMLElement[] {
  return Array.from(container.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(isTabStop);
}

/**
 * Traps Tab focus within a modal and calls onEscape on Escape. A nested modal
 * or a focused external modal owns the keys while it is above this layer.
 */
export function useFocusTrap(
  containerRef: React.RefObject<HTMLElement | null>,
  active: boolean,
  onEscape: () => void,
  initialFocusRef?: React.RefObject<HTMLElement | null>,
) {
  const onEscapeRef = useRef(onEscape);
  onEscapeRef.current = onEscape;

  useEffect(() => {
    if (!active) return;
    const container = containerRef.current;
    if (!container) return;

    if (!hasNestedModal(container)) {
      // (Re)activation — first mount, or resuming after a higher modal such as
      // the command palette closes. An in-progress inline task (a marked focus
      // owner) wins; then focus already inside the layer stays put; only then
      // does the initial target or the first stop take it.
      const owner = container.querySelector<HTMLElement>(`[${FOCUS_OWNER_ATTR}]`);
      const current = document.activeElement;
      const keepsCurrent = (scope: HTMLElement) =>
        current instanceof HTMLElement && current !== scope && scope.contains(current) && isTabStop(current);
      const ownerTarget = owner && (isTabStop(owner) ? owner : tabStops(owner)[0]);
      if (owner && ownerTarget) {
        if (!keepsCurrent(owner)) ownerTarget.focus();
      } else if (!keepsCurrent(container)) {
        const initial = initialFocusRef?.current;
        (initial && isTabStop(initial) ? initial : tabStops(container)[0])?.focus();
      }
    }

    function handleKeyDown(e: KeyboardEvent) {
      if (e.defaultPrevented || (e.key !== "Escape" && e.key !== "Tab")) return;
      const node = containerRef.current;
      if (!node || hasNestedModal(node)) return;
      const focus = document.activeElement;
      const focusedModal = focus?.closest(MODAL);
      if (focusedModal && !node.contains(focusedModal) && !focusedModal.contains(node)) return;

      if (e.key === "Escape") {
        e.preventDefault();
        onEscapeRef.current();
        return;
      }

      const focusable = tabStops(node);
      if (focusable.length === 0) {
        e.preventDefault();
        return;
      }
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (!(focus instanceof HTMLElement) || !focusable.includes(focus)) {
        e.preventDefault();
        (e.shiftKey ? last : first)?.focus();
      } else if (e.shiftKey && focus === first) {
        e.preventDefault();
        last?.focus();
      } else if (!e.shiftKey && focus === last) {
        e.preventDefault();
        first?.focus();
      }
    }
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [active, containerRef, initialFocusRef]);
}
