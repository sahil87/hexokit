import { useLocalStorageEnum } from "./use-local-storage-enum";

/** localStorage key for the sidebar sessions-pane scope. Deliberately NOT
 *  migrated from the old `hexokit-panel-server` coupling — that key encodes
 *  the SERVER panel's own collapse state, not scope intent. */
export const SESSIONS_SCOPE_KEY = "hexokit-panel-sessions-scope";

/** localStorage key holding the last-visited workspace name, written by
 *  SessionContext when visiting a workspace route. */
export const LAST_SERVER_STORAGE_KEY = "hexokit-server";

export const SESSIONS_SCOPES = ["all", "current"] as const;

/** Which servers' session groups the sidebar's SESSIONS pane lists:
 *  `all` — every server; `current` (default) — the resolved current server
 *  only, falling back to all when no current server resolves. */
export type SessionsScope = (typeof SESSIONS_SCOPES)[number];

/** Tolerant read of the persisted last-visited workspace name. */
export function readStoredServer(): string | null {
  try {
    const v = localStorage.getItem(LAST_SERVER_STORAGE_KEY);
    return v && v.length > 0 ? v : null;
  } catch {
    return null;
  }
}

/**
 * Resolve the effective workspace for the GROUPS tree's `current` scope.
 * On workspace routes (`currentServer !== null`), returns `currentServer` only
 * when present in `servers` (a stale/deleted route param returns `null` so the
 * tree falls back to all workspaces). On board routes (`currentServer === null`),
 * resolves through `storedServer` → `focusedServer` → `servers[0]?.name`.
 */
export function resolveScopeServer(
  currentServer: string | null,
  servers: ReadonlyArray<{ name: string }>,
  storedServer?: string | null,
  focusedServer?: string | null,
): string | null {
  const hasServer = (name: string | null | undefined): name is string =>
    typeof name === "string" && name.length > 0 && servers.some((s) => s.name === name);
  if (currentServer !== null) {
    return hasServer(currentServer) ? currentServer : null;
  }
  if (hasServer(storedServer)) return storedServer;
  if (hasServer(focusedServer)) return focusedServer;
  return servers[0]?.name ?? null;
}

/**
 * Persisted sessions-pane scope, shared reactively across the SESSIONS-header
 * chip, the session list, and the command-palette entry (sibling subscribers
 * via the enum hook's in-module pub/sub). Unset or unrecognized stored values
 * read as `current`.
 */
export function useSessionsScope(): [SessionsScope, (next: SessionsScope) => void] {
  return useLocalStorageEnum<SessionsScope>(SESSIONS_SCOPE_KEY, "current", SESSIONS_SCOPES);
}

/**
 * Whether the sessions pane narrows to the current server alone — `current`
 * scope AND a current server that is in the list. Otherwise (`all` scope, the
 * board route's `null`, a stale route param) every server's group shows. The
 * one rule behind the sidebar's filter + force-open + CUR-scope chevron
 * spacer and the palette's Fold/Unfold gating, so the two cannot disagree.
 */
export function isCurrentOnlyScope(
  scope: SessionsScope,
  currentServer: string | null,
  servers: ReadonlyArray<{ name: string }>,
): boolean {
  return scope === "current" && currentServer !== null && servers.some((s) => s.name === currentServer);
}
