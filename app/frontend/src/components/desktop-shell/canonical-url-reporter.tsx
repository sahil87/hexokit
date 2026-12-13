import { useEffect, useRef } from "react";
import { useHealthCanonicalUrl } from "@/contexts/instance-name-context";
import { useTailscale } from "@/contexts/session-context";
import { setShellCanonicalUrl } from "@/lib/shell";

/**
 * Desktop-shell canonical-URL reporter: mirrors this host's live canonical
 * URL (`event: tailscale` when available, else `/api/health`) to the shell
 * over `canonicalUrl.set` so `hosts.json` and `hosts.yaml` stay current for
 * self/duplicate dedupe, cross-host copy, and `+ Share from this computer`.
 * Renders nothing; callers gate the mount on `isShell()`.
 */
export function ShellCanonicalUrlReporter() {
  const tailscaleSignal = useTailscale();
  const healthCanonicalUrl = useHealthCanonicalUrl();
  const lastReportedRef = useRef<string | null>(null);

  const resolved = tailscaleSignal !== null || healthCanonicalUrl !== null;
  const canonicalUrl =
    tailscaleSignal !== null ? tailscaleSignal.canonicalUrl : (healthCanonicalUrl ?? "");

  useEffect(() => {
    if (!resolved) return;
    if (lastReportedRef.current === canonicalUrl) return;
    lastReportedRef.current = canonicalUrl;
    void setShellCanonicalUrl(canonicalUrl);
  }, [resolved, canonicalUrl]);

  return null;
}
