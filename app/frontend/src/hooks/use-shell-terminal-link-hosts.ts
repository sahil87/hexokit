import { useEffect, useState } from "react";
import { isShell, listShellHosts, listShellServers } from "@/lib/shell";
import type { TerminalLinkHost } from "@/lib/terminal-links";

const EMPTY_HOSTS: TerminalLinkHost[] = [];

/**
 * Shared reader for registered Desktop Shell hosts used to classify remote
 * canonical HexoKit tab URLs in `TerminalClient`, `AppShell`, and
 * `AppLayoutContent`. Deduplicates concurrent IPC reads while mounted across
 * board panes or split tiles; resolves to an empty array in browser viewers.
 */
let inflightRead: Promise<TerminalLinkHost[]> | null = null;

function readShellHostsOnce(): Promise<TerminalLinkHost[]> {
  if (!inflightRead) {
    inflightRead = listShellHosts()
      .then((hosts) => hosts ?? listShellServers())
      .then((hosts) =>
        hosts
          ? hosts.map((h) => ({
              id: h.id,
              name: h.name,
              url: h.url,
              canonicalUrl: h.canonicalUrl,
            }))
          : EMPTY_HOSTS,
      )
      .catch(() => EMPTY_HOSTS)
      .finally(() => {
        inflightRead = null;
      });
  }
  return inflightRead;
}

export function useShellTerminalLinkHosts(): TerminalLinkHost[] {
  const [hosts, setHosts] = useState<TerminalLinkHost[]>(EMPTY_HOSTS);

  useEffect(() => {
    if (!isShell()) {
      setHosts(EMPTY_HOSTS);
      return;
    }
    let cancelled = false;
    void readShellHostsOnce().then((next) => {
      if (!cancelled) setHosts(next);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  return hosts;
}
