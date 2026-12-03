import { useEffect } from "react";
import {
  agentPresetName,
  parseSettingsAddress,
  serializeSettingsAddress,
  settingsAnchorPath,
  SETTINGS_PLACES,
  type SettingsAddressInput,
} from "@/lib/settings-address";
import { prefersReducedMotion } from "@/lib/motion";
import { count as overlayCount } from "@/lib/overlay-presence";
import { hasNestedModal, isTabStop, tabStops } from "@/hooks/use-focus-trap";

const FLASH_MS = 600;

export function useSettingsAnchor(
  input: SettingsAddressInput,
  containerRef: React.RefObject<HTMLElement | null>,
): void {
  const serialized = serializeSettingsAddress(input);

  useEffect(() => {
    const address = parseSettingsAddress(serialized);
    const anchor = settingsAnchorPath(address);
    const fallback = agentPresetName(address) ? settingsAnchorPath(SETTINGS_PLACES.agentPresets) : undefined;
    const container = containerRef.current;
    const panel = container?.querySelector<HTMLElement>('[role="tabpanel"]:not([hidden])');
    if (!container || !panel) return;
    panel.scrollTop = 0;
    if (!anchor) return;

    let flashTimer: ReturnType<typeof setTimeout> | undefined;
    let flashed: HTMLElement | undefined;

    const resolve = (): boolean => {
      const targets = Array.from(panel.querySelectorAll<HTMLElement>("[data-settings-anchor]"));
      const target = targets.find((element) => element.dataset.settingsAnchor === anchor) ??
        (fallback && targets.find((element) => element.dataset.settingsAnchor === fallback));
      if (!target) return false;

      const reduced = prefersReducedMotion();
      target.scrollIntoView?.({ block: "center", behavior: reduced ? "auto" : "smooth" });
      if (overlayCount("modal") <= 1 && !hasNestedModal(container)) {
        const focusTarget = isTabStop(target) ? target : tabStops(target)[0];
        focusTarget?.focus({ preventScroll: true });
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
    if (!resolve()) {
      observer.observe(panel, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ["data-settings-anchor"],
      });
    }
    return () => {
      observer.disconnect();
      if (flashTimer !== undefined) clearTimeout(flashTimer);
      flashed?.classList.remove("rk-settings-anchor-flash");
    };
  }, [serialized, containerRef]);
}
