import { isInfraServer, type ServerInfo } from "@/api/client";

export const DEFAULT_HOME_SERVER = "home";

let initialHomeRedirectConsumed = false;

export function isInitialHomeRedirectConsumed(): boolean {
  return initialHomeRedirectConsumed;
}

export function consumeInitialHomeRedirect(): void {
  initialHomeRedirectConsumed = true;
}

export function resetInitialLandingForTest(): void {
  initialHomeRedirectConsumed = false;
}

/** Reports whether the non-infra workspaces consist solely of `home`. */
export function isSoleHomeWorkspace(servers: readonly ServerInfo[]): boolean {
  const userServers = servers.filter((s) => !isInfraServer(s.name));
  return userServers.length === 1 && userServers[0].name === DEFAULT_HOME_SERVER;
}
