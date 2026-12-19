import { useEffect, useRef } from "react";
import { useHealthCanonicalUrl, useOptionalInstanceName } from "@/contexts/instance-name-context";
import { useTailscale } from "@/contexts/session-context";
import { shortHostLabel } from "@/lib/host-label";
import { setShellCanonicalUrl, setShellHostIdentity } from "@/lib/shell";

/**
 * Desktop-shell host-identity & canonical-URL reporter: mirrors this host's
 * live canonical URL (`event: tailscale` when available, else `/api/health`)
 * over `canonicalUrl.set` AND its resolved display name (`instanceName ||
 * shortHostLabel(hostname)`) over `hostIdentity.set` so `hosts.json` and
 * `hosts.yaml` stay current for self/duplicate dedupe, remote renames,
 * cross-host copy, and `+ Share from this computer`.
 * Renders nothing; callers gate the mount on `isShell()`.
 */
export function ShellCanonicalUrlReporter() {
  const tailscaleSignal = useTailscale();
  const healthCanonicalUrl = useHealthCanonicalUrl();
  const instanceNameCtx = useOptionalInstanceName();
  const lastReportedRef = useRef<string | null>(null);
  const lastReportedIdentityRef = useRef<string | null>(null);

  const resolved = tailscaleSignal !== null || healthCanonicalUrl !== null;
  const canonicalUrl =
    tailscaleSignal !== null ? tailscaleSignal.canonicalUrl : (healthCanonicalUrl ?? "");

  useEffect(() => {
    if (!resolved) return;
    if (lastReportedRef.current === canonicalUrl) return;
    lastReportedRef.current = canonicalUrl;
    void setShellCanonicalUrl(canonicalUrl);
  }, [resolved, canonicalUrl]);

  const resolvedDisplayName = (
    instanceNameCtx?.displayName ||
    instanceNameCtx?.instanceName ||
    shortHostLabel(instanceNameCtx?.hostname ?? "")
  ).trim();
  const hasInstanceName = Boolean(
    instanceNameCtx?.instanceName && instanceNameCtx.instanceName.trim() !== "",
  );
  const identityKey =
    resolvedDisplayName !== "" ? `${hasInstanceName ? "1" : "0"}:${resolvedDisplayName}` : null;

  useEffect(() => {
    if (identityKey === null || resolvedDisplayName === "") return;
    if (lastReportedIdentityRef.current === identityKey) return;
    lastReportedIdentityRef.current = identityKey;
    void setShellHostIdentity({ displayName: resolvedDisplayName, hasInstanceName });
  }, [identityKey, resolvedDisplayName, hasInstanceName]);

  return null;
}
