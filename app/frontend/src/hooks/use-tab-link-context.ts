import { useMemo } from "react";
import { useOptionalInstanceName } from "@/contexts/instance-name-context";
import { useTailscale } from "@/contexts/session-context";
import { shortHostLabel } from "@/lib/host-label";
import { normalizeTabOrigin } from "@/lib/tab-ref";

export interface TabLinkContextValue {
  /** Live Tailscale or `/api/health` canonical origin, or `null` when unavailable. */
  canonicalUrl: string | null;
  /** Current viewer origin fallback when `canonicalUrl` is absent/cleared. */
  windowOrigin: string;
  /** Short host alias (`instanceName || hostname`) for `[host/]{server}/@N`. */
  shortHostName: string;
}

/**
 * Single shared source for live tab-link identity across Top Bar, Sidebar
 * Flyout, and Command Palette. `event: tailscale` takes precedence over
 * `/api/health` (an empty `canonicalUrl` on `tailscaleSignal` clears a stale
 * health value immediately). Tolerant when mounted outside providers.
 */
export function useTabLinkContext(): TabLinkContextValue {
  const tailscaleSignal = useTailscale();
  const instance = useOptionalInstanceName();

  const healthCanonicalUrl = instance?.canonicalUrl ?? null;
  const rawCanonical =
    tailscaleSignal !== null ? (tailscaleSignal.canonicalUrl || null) : healthCanonicalUrl;
  const canonicalUrl = rawCanonical ? normalizeTabOrigin(rawCanonical) : null;

  const windowOrigin = typeof window !== "undefined" ? window.location.origin : "";
  const shortHostName = (instance?.instanceName || shortHostLabel(instance?.hostname ?? "")).trim();

  return useMemo(
    () => ({ canonicalUrl, windowOrigin, shortHostName }),
    [canonicalUrl, windowOrigin, shortHostName],
  );
}
