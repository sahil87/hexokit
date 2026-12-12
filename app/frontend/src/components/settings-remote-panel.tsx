import { useCallback, useEffect, useMemo, useState } from "react";
import {
  addHost,
  checkHosts,
  getHosts,
  getTailscaleStatus,
  normalizeRemoteOrigin,
  removeHost,
  type HostCheckResult,
  type HostListEntry,
} from "@/api/client";
import { useSettingsScope } from "@/components/settings-scope-mark";
import {
  deriveShellTransport,
  SettingsRemoteOtherHosts,
  type OtherHostItem,
} from "@/components/settings-remote-other-hosts";
import {
  SettingsRemoteThisHost,
  type RemoteRegistrySlice,
} from "@/components/settings-remote-this-host";
import { useTailscale } from "@/contexts/session-context";
import {
  listShellServers,
  onShellServersChanged,
  type ShellServer,
} from "@/lib/shell";
import { hostReach, isSelfHost } from "@/lib/shell-strip";
import { narrowTailscaleSignal, type TailscaleSignal } from "@/lib/tailscale-signal";

function tryNormalizeOrigin(url: string): string | null {
  try {
    return normalizeRemoteOrigin(url);
  } catch {
    return null;
  }
}

function defaultOffStatus(hostName: string, registry: RemoteRegistrySlice): TailscaleSignal {
  const regEnabled = registry.settingValue("tailscale.enabled");
  const regHostname = registry.settingValue("tailscale.hostname");
  const regAllow = registry.settingValue("tailscale.allow_tailnet_members");
  const desired =
    typeof regHostname === "string" && regHostname !== ""
      ? regHostname
      : hostName
        ? `hk-${hostName}`
        : "";
  return narrowTailscaleSignal({
    state: "off",
    enabled: regEnabled === true,
    desiredHostname: desired,
    allowTailnetMembers: regAllow === true,
  });
}

export function SettingsRemotePanel({ registry }: { registry: RemoteRegistrySlice }) {
  const { surface, hostName } = useSettingsScope();
  const socketStatus = useTailscale();
  const [seededStatus, setSeededStatus] = useState<TailscaleSignal | null>(null);
  const [optimisticStatus, setOptimisticStatus] = useState<TailscaleSignal | null>(null);

  useEffect(() => {
    setOptimisticStatus(null);
  }, [socketStatus]);

  useEffect(() => {
    if (socketStatus !== null) return;
    let cancelled = false;
    void getTailscaleStatus()
      .then((next) => {
        if (!cancelled) setSeededStatus(next);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [socketStatus]);

  const status = optimisticStatus ?? socketStatus ?? seededStatus ?? defaultOffStatus(hostName, registry);

  const [shellServers, setShellServers] = useState<ShellServer[]>([]);
  const refreshShellServers = useCallback(async () => {
    const list = await listShellServers();
    if (list) setShellServers(list);
  }, []);

  useEffect(() => {
    if (surface !== "shell") return;
    let cancelled = false;
    void listShellServers().then((list) => {
      if (!cancelled && list) setShellServers(list);
    });
    const unsubscribe = onShellServersChanged(() => {
      void listShellServers().then((list) => {
        if (!cancelled && list) setShellServers(list);
      });
    });
    return () => {
      cancelled = true;
      unsubscribe();
    };
  }, [surface]);

  const currentShellServer = useMemo(
    () => (surface === "shell" ? shellServers.find(isSelfHost) ?? null : null),
    [surface, shellServers],
  );
  const isRemoteShellHost =
    surface === "shell" &&
    currentShellServer !== null &&
    hostReach(currentShellServer.url).kind !== "local";

  const [hostEntries, setHostEntries] = useState<HostListEntry[]>([]);
  const [hostsLoading, setHostsLoading] = useState(false);
  const [hostsError, setHostsError] = useState("");
  const [checksByName, setChecksByName] = useState<Record<string, HostCheckResult>>({});
  const [checking, setChecking] = useState(false);

  const runReachabilityCheck = useCallback(async () => {
    setChecking(true);
    try {
      const { results } = await checkHosts();
      const map: Record<string, HostCheckResult> = {};
      for (const r of results) map[r.name] = r;
      setChecksByName(map);
    } catch {
      // Check failures leave the existing reachability indicators untouched.
    } finally {
      setChecking(false);
    }
  }, []);

  const loadHostEntries = useCallback(async () => {
    setHostsLoading(true);
    setHostsError("");
    try {
      const res = await getHosts();
      setHostEntries(res.hosts);
    } catch (err: unknown) {
      setHostsError(err instanceof Error && err.message ? err.message : "Failed to load hosts");
    } finally {
      setHostsLoading(false);
    }
  }, []);

  const needsDaemonHosts = surface === "browser" || isRemoteShellHost;
  useEffect(() => {
    if (!needsDaemonHosts) return;
    void loadHostEntries();
    if (surface === "browser") {
      void runReachabilityCheck();
    }
  }, [needsDaemonHosts, surface, loadHostEntries, runReachabilityCheck]);

  const shareCandidates = useMemo(() => {
    if (!isRemoteShellHost || !currentShellServer) return [];
    const existingOrigins = new Set<string>();
    const selfOrigin = tryNormalizeOrigin(currentShellServer.url);
    if (selfOrigin) existingOrigins.add(selfOrigin);
    for (const entry of hostEntries) {
      const origin = tryNormalizeOrigin(entry.url);
      if (origin) existingOrigins.add(origin);
      if (entry.canonicalUrl) {
        const canonical = tryNormalizeOrigin(entry.canonicalUrl);
        if (canonical) existingOrigins.add(canonical);
      }
    }
    return shellServers.filter((s) => {
      if (isSelfHost(s)) return false;
      if (hostReach(s.url).kind === "local") return false;
      const origin = tryNormalizeOrigin(s.url);
      return origin !== null && !existingOrigins.has(origin);
    });
  }, [isRemoteShellHost, currentShellServer, hostEntries, shellServers]);

  const otherHosts = useMemo<OtherHostItem[]>(() => {
    if (surface === "shell") {
      return shellServers
        .filter((s) => !isSelfHost(s))
        .map((s) => ({
          id: s.id,
          name: s.name,
          url: s.url,
          transport: deriveShellTransport(s.url),
          readOnly: false,
          accentColor: s.accentColor,
        }));
    }
    return hostEntries.map((entry) => ({
      id: entry.name,
      name: entry.name,
      url: entry.url,
      transport: entry.transport,
      readOnly: entry.readOnly,
      check: checksByName[entry.name],
    }));
  }, [surface, shellServers, hostEntries, checksByName]);

  return (
    <div data-testid="settings-remote-panel" className="space-y-4">
      <SettingsRemoteThisHost
        hostName={hostName}
        status={status}
        registry={registry}
        onStatusUpdate={setOptimisticStatus}
        showPeers={isRemoteShellHost}
        remotePeers={hostEntries}
        peersLoading={hostsLoading}
        peersError={hostsError}
        shareCandidates={shareCandidates}
        onRemovePeer={async (name) => {
          await removeHost(name);
          await loadHostEntries();
        }}
        onSharePeer={async (server) => {
          const origin = normalizeRemoteOrigin(server.url);
          await addHost({ url: origin, name: server.name });
          await loadHostEntries();
        }}
      />
      <SettingsRemoteOtherHosts
        scope={surface === "shell" ? "app" : "host"}
        surface={surface}
        hosts={otherHosts}
        loading={surface === "browser" ? hostsLoading : false}
        listError={surface === "browser" ? hostsError : ""}
        checking={checking}
        onCheckAll={() => void runReachabilityCheck()}
        onAddedBrowserHost={async () => {
          await loadHostEntries();
          await runReachabilityCheck();
        }}
        onRemovedBrowserHost={loadHostEntries}
        onShellHostsRefresh={refreshShellServers}
      />
    </div>
  );
}
