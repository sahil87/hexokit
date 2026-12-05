import { useEffect, useRef } from "react";
import {
  agentPresetName,
  parseSettingsAddress,
  serializeSettingsAddress,
  settingsAnchorPath,
  SETTINGS_PLACES,
  type SettingsAddressInput,
  type SettingsTab,
} from "@/lib/settings-address";
import { prefersReducedMotion } from "@/lib/motion";
import { count as overlayCount } from "@/lib/overlay-presence";
import { hasNestedModal, isTabStop, tabStops } from "@/hooks/use-focus-trap";

const FLASH_MS = 600;

/**
 * Resolves a Settings address to its `data-settings-anchor` target inside the
 * active tab panel: waits for the target to exist, scrolls it into view,
 * focuses its first live control and flashes it. `arrival` re-runs the whole
 * resolution for an explicit request of the place already showing.
 *
 * After focusing, the arrival keeps focus on the place until the user moves
 * it: if the focused control is replaced (a fallback swapped for the real
 * control, a filtered row remounting, a button that a late lookup removes)
 * and focus falls to the body, the anchor is found again and its first live
 * control takes focus. Any focus or pointer interaction elsewhere ends that.
 */
export function useSettingsAnchor(
  input: SettingsAddressInput,
  containerRef: React.RefObject<HTMLElement | null>,
  arrival = 0,
  quietAddress?: { readonly current: string | undefined },
  cancelArrivalRef?: React.RefObject<(() => void) | null>,
): void {
  const serialized = serializeSettingsAddress(input);
  const previousTab = useRef<SettingsTab>(undefined);

  useEffect(() => {
    const address = parseSettingsAddress(serialized);
    const tabChanged = previousTab.current !== address.tab;
    previousTab.current = address.tab;
    if (quietAddress?.current === serialized) return;
    const anchor = settingsAnchorPath(address);
    const fallback = agentPresetName(address) ? settingsAnchorPath(SETTINGS_PLACES.agentPresets) : undefined;
    const container = containerRef.current;
    const panel = container?.querySelector<HTMLElement>('[role="tabpanel"]:not([hidden])');
    if (!container || !panel) return;
    if (!anchor) {
      panel.scrollTop = 0;
      return;
    }

    let flashTimer: ReturnType<typeof setTimeout> | undefined;
    let flashed: HTMLElement | undefined;
    let focused: HTMLElement | undefined;
    let keeper: MutationObserver | undefined;
    let scrolling = false;
    const endScroll = () => { scrolling = false; };

    const findAnchor = (path: string): HTMLElement | undefined =>
      Array.from(panel.querySelectorAll<HTMLElement>("[data-settings-anchor]"))
        .find((element) => element.dataset.settingsAnchor === path);
    const findTarget = () => findAnchor(anchor) ?? (fallback ? findAnchor(fallback) : undefined);
    if (tabChanged || !findAnchor(anchor)) panel.scrollTop = 0;
    const firstLive = (target: HTMLElement) => (isTabStop(target) ? target : tabStops(target)[0]);
    const mayTakeFocus = () => overlayCount("modal") <= 1 && !hasNestedModal(container);

    const stopKeeping = () => {
      keeper?.disconnect();
      keeper = undefined;
      document.removeEventListener("focusin", onFocusIn, true);
      document.removeEventListener("pointerdown", stopKeeping, true);
    };
    function onFocusIn(event: FocusEvent) {
      if (event.target !== focused) stopKeeping();
    }
    const keepFocus = () => {
      keeper = new MutationObserver(() => {
        if (focused?.isConnected) return;
        const active = document.activeElement;
        if ((active && active !== document.body) || !mayTakeFocus()) return;
        const target = findTarget();
        const next = target && firstLive(target);
        if (!next) return;
        focused = next;
        next.focus({ preventScroll: true });
      });
      keeper.observe(panel, { childList: true, subtree: true, attributes: true });
      document.addEventListener("focusin", onFocusIn, true);
      document.addEventListener("pointerdown", stopKeeping, true);
    };

    const resolve = (): boolean => {
      const target = findTarget();
      if (!target) return false;

      const reduced = prefersReducedMotion();
      if (!reduced) {
        scrolling = true;
        panel.addEventListener("scrollend", endScroll, { once: true });
      }
      target.scrollIntoView?.({ block: "center", behavior: reduced ? "auto" : "smooth" });
      if (mayTakeFocus()) {
        const focusTarget = firstLive(target);
        if (focusTarget) {
          focused = focusTarget;
          focusTarget.focus({ preventScroll: true });
          keepFocus();
        }
      }
      if (!reduced) {
        flashed = target;
        target.classList.add("rk-settings-anchor-flash");
        flashTimer = setTimeout(() => target.classList.remove("rk-settings-anchor-flash"), FLASH_MS);
      }
      return true;
    };

    const observer = new MutationObserver(() => {
      if (resolve()) observer.disconnect();
    });
    const cancel = () => {
      if (cancelArrivalRef?.current === cancel) cancelArrivalRef.current = null;
      observer.disconnect();
      stopKeeping();
      if (flashTimer !== undefined) clearTimeout(flashTimer);
      flashed?.classList.remove("rk-settings-anchor-flash");
      panel.removeEventListener("scrollend", endScroll);
      // Stopping a native smooth scroll takes an instant scroll to the position
      // the user sees now, even when neither coordinate needs to change.
      if (scrolling) {
        scrolling = false;
        panel.scrollTo?.({ top: panel.scrollTop, left: panel.scrollLeft, behavior: "instant" });
      }
    };
    if (cancelArrivalRef) cancelArrivalRef.current = cancel;
    if (!resolve()) {
      observer.observe(panel, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ["data-settings-anchor"],
      });
    }
    return cancel;
  }, [serialized, containerRef, arrival, quietAddress, cancelArrivalRef]);
}
