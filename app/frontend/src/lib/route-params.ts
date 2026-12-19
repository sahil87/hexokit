/**
 * Shared route-parameter extractors for TanStack Router `useMatches({ select })`
 * selectors. Returning primitive strings lets React / TanStack Store bail out
 * on same-server tab switches (`@3` → `@4`) when a consumer only cares about
 * the workspace name or route mode.
 */

export type RouteMatchLike = { params?: unknown };

export type DecodedRouteMode = {
  serverParam: string | undefined;
  hasWindow: boolean;
  boardParam: string | undefined;
};

export function extractServerFromMatches(
  matches: ReadonlyArray<RouteMatchLike>,
): string | null {
  for (let i = matches.length - 1; i >= 0; i--) {
    const params = (matches[i]?.params ?? {}) as Record<string, string | undefined>;
    if (typeof params.server === "string" && params.server.length > 0) {
      return params.server;
    }
  }
  return null;
}

export function extractWindowFromMatches(
  matches: ReadonlyArray<RouteMatchLike> | undefined,
): string | undefined {
  if (!matches) return undefined;
  for (let i = matches.length - 1; i >= 0; i--) {
    const params = (matches[i]?.params ?? {}) as { window?: string };
    if (typeof params.window === "string") return params.window;
  }
  return undefined;
}

export function extractRouteModeKey(
  matches: ReadonlyArray<RouteMatchLike>,
): string {
  let serverParam = "";
  let hasWindow = false;
  let boardParam = "";
  let hasBoard = false;
  for (let i = matches.length - 1; i >= 0; i--) {
    const p = (matches[i]?.params ?? {}) as {
      server?: string;
      window?: string;
      name?: string;
    };
    if (!serverParam && typeof p.server === "string") serverParam = p.server;
    if (!hasWindow && typeof p.window === "string") hasWindow = true;
    if (!hasBoard && typeof p.name === "string") {
      boardParam = p.name;
      hasBoard = true;
    }
  }
  return `${hasBoard ? "1" : "0"}\0${hasWindow ? "1" : "0"}\0${serverParam}\0${boardParam}`;
}

export function decodeRouteModeKey(key: string): DecodedRouteMode {
  const [hasBoardStr, hasWindowStr, serverStr, boardStr] = key.split("\0");
  return {
    serverParam: serverStr || undefined,
    hasWindow: hasWindowStr === "1",
    boardParam: hasBoardStr === "1" ? boardStr : undefined,
  };
}
