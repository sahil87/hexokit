import { isInfraServer, type ServerInfo } from "@/api/client";

export const DEFAULT_HOME_SERVER = "home";

function isNonRootInitialLoad(pathname?: string): boolean {
  const path = pathname ?? (typeof window !== "undefined" ? window.location.pathname : "/");
  return path !== "/";
}

// Consumed immediately when the app loads on any route other than `/` (e.g.
// reload on `/home/0` or a deep link), so a subsequent explicit navigation to
// `/` stays on Host Overview instead of bouncing back to `/home/<window>`.
let initialHomeRedirectConsumed = isNonRootInitialLoad();

export function isInitialHomeRedirectConsumed(): boolean {
  return initialHomeRedirectConsumed;
}

export function consumeInitialHomeRedirect(): void {
  initialHomeRedirectConsumed = true;
}

export function resetInitialLandingForTest(initialPathname = "/"): void {
  initialHomeRedirectConsumed = isNonRootInitialLoad(initialPathname);
}

/** Reports whether the non-infra workspaces consist solely of `home`. */
export function isSoleHomeWorkspace(servers: readonly ServerInfo[]): boolean {
  const userServers = servers.filter((s) => !isInfraServer(s.name));
  return userServers.length === 1 && userServers[0].name === DEFAULT_HOME_SERVER;
}
