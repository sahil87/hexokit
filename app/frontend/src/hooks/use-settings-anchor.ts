import { useEffect } from "react";
import {
  parseSettingsAddress,
  serializeSettingsAddress,
  settingsAnchorPath,
  type SettingsAddressInput,
} from "@/lib/settings-address";
import { prefersReducedMotion } from "@/lib/motion";

const FOCUSABLE = 'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])';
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
    if (!anchor) return;

    let cancelled = false;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    let flashTimer: ReturnType<typeof setTimeout> | undefined;
    let flashed: HTMLElement | null = null;
    const startedAt = Date.now();

    const resolve = () => {
      if (cancelled) return;
      const panel = containerRef.current?.querySelector<HTMLElement>(
        '[role="tabpanel"]:not([hidden])',
      );
      if (panel) panel.scrollTop = 0;
      const target = Array.from(
        panel?.querySelectorAll<HTMLElement>("[data-settings-anchor]") ?? [],
      ).find((element) => element.dataset.settingsAnchor === anchor);

      if (target) {
        const reduced = prefersReducedMotion();
        if (typeof target.scrollIntoView === "function") {
          target.scrollIntoView({ block: "center", behavior: reduced ? "auto" : "smooth" });
        }
        const focusTarget = target.matches(FOCUSABLE)
          ? target
          : target.querySelector<HTMLElement>("[data-settings-focus]") ??
            target.querySelector<HTMLElement>(FOCUSABLE);
        focusTarget?.focus({ preventScroll: true });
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
      cancelled = true;
      if (retryTimer !== undefined) clearTimeout(retryTimer);
      if (flashTimer !== undefined) clearTimeout(flashTimer);
      flashed?.classList.remove("rk-settings-anchor-flash");
    };
  }, [serialized, containerRef]);
}
