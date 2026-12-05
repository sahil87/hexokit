import { useLocalStorageEnum } from "./use-local-storage-enum";

/** localStorage key for the sidebar sessions-pane scope. Deliberately NOT
 *  migrated from the old `hexokit-panel-server` coupling — that key encodes
 *  the SERVER panel's own collapse state, not scope intent. */
export const SESSIONS_SCOPE_KEY = "hexokit-panel-sessions-scope";

export const SESSIONS_SCOPES = ["all", "current"] as const;

/** Which servers' session groups the sidebar's SESSIONS pane lists:
 *  `all` — every server; `current` (default) — the resolved current server
 *  only, falling back to all when no current server resolves. */
export type SessionsScope = (typeof SESSIONS_SCOPES)[number];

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
