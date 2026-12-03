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

const RETRY_MS = 50;
const RESOLVE_DEADLINE_MS = 8_000;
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

    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    let flashTimer: ReturnType<typeof setTimeout> | undefined;
    let flashed: HTMLElement | undefined;
    let resetScroll = false;
    const startedAt = Date.now();

    const resolve = () => {
      const container = containerRef.current;
      const panel = container?.querySelector<HTMLElement>('[role="tabpanel"]:not([hidden])');
      if (panel && !resetScroll) {
        panel.scrollTop = 0;
        resetScroll = true;
      }
      if (!anchor && panel) return;

      const targets = Array.from(panel?.querySelectorAll<HTMLElement>("[data-settings-anchor]") ?? []);
      const target = targets.find((element) => element.dataset.settingsAnchor === anchor) ??
        (fallback && targets.find((element) => element.dataset.settingsAnchor === fallback));

      if (target && container) {
        const reduced = prefersReducedMotion();
        target.scrollIntoView?.({ block: "center", behavior: reduced ? "auto" : "smooth" });
        if (overlayCount("modal") <= 1 && !hasNestedModal(container)) {
          const controls = tabStops(target);
          const focusTarget = controls.find((control) => control.hasAttribute("data-settings-focus")) ??
            (isTabStop(target) ? target : controls[0]);
          focusTarget?.focus({ preventScroll: true });
        }
        if (!reduced) {
          flashed = target;
          target.classList.add("rk-settings-anchor-flash");
          flashTimer = setTimeout(() => target.classList.remove("rk-settings-anchor-flash"), FLASH_MS);
        }
        return;
      }

      if (Date.now() - startedAt < RESOLVE_DEADLINE_MS) {
        retryTimer = setTimeout(resolve, RETRY_MS);
      }
    };

    resolve();
    return () => {
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      if (flashTimer !== undefined) clearTimeout(flashTimer);
      flashed?.classList.remove("rk-settings-anchor-flash");
    };
  }, [serialized, containerRef]);
}
