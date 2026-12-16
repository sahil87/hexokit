import { isInfraServer, type ServerInfo } from "@/api/client";
import type { ProjectSession } from "@/types";

/**
 * Client-side per-server "last window the user viewed" memory and recent
 * workspace MRU list, backing server-switch landing resolution and post-kill
 * workspace fallback.
 *
 * Per-client only (Constitution II — no backend persistence); the `hexokit-*`
 * key family mirrors the other navigation/preference keys
 * (`hexokit-last-pinned-board`, `hexokit-open-last-used`). The stored value is
 * the canonical `@N` window id — the URL-segment `N` form is a router-codec
 * concern (`lib/router-url.ts`), never stored here. Reads/writes are
 * best-effort with the try/catch-noop pattern from `lib/window-view.ts` so
 * private mode / quota / SSR never throw.
 */
export const LAST_WINDOW_KEY_PREFIX = "hexokit-last-window:";
export const RECENT_SERVERS_KEY = "hexokit-recent-servers";
const MAX_RECENT_SERVERS = 20;

/** Per-server storage key: `hexokit-last-window:{server}`. */
export function lastWindowStorageKey(server: string): string {
  return `${LAST_WINDOW_KEY_PREFIX}${server}`;
}

/**
 * Read the window last viewed on `server`. Returns `null` when absent or when
 * localStorage is unavailable. The value is NOT validated here — validation
 * against the live snapshot is `resolveServerLandingWindow`'s job.
 */
export function readLastWindow(server: string): string | null {
  try {
    return localStorage.getItem(lastWindowStorageKey(server));
  } catch {
    return null;
  }
}

/**
 * Persist the window last viewed on `server`. Best-effort — a localStorage
 * failure (private mode / quota / SSR) is swallowed.
 */
export function writeLastWindow(server: string, windowId: string): void {
  try {
    localStorage.setItem(lastWindowStorageKey(server), windowId);
  } catch {
    /* noop — best-effort persistence */
  }
}

/**
 * Read the client-side MRU list of recently visited workspaces (most recent
 * first). Returns an empty array when absent, malformed, or unavailable.
 */
export function readRecentServers(): string[] {
  try {
    const raw = localStorage.getItem(RECENT_SERVERS_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((item): item is string => typeof item === "string" && item.length > 0);
  } catch {
    return [];
  }
}

/**
 * Record `server` as the most recently visited workspace (deduplicated, capped
 * at 20 entries). Best-effort — storage failures are swallowed.
 */
export function recordRecentServer(server: string): void {
  if (!server) return;
  try {
    const prev = readRecentServers().filter((name) => name !== server);
    const next = [server, ...prev].slice(0, MAX_RECENT_SERVERS);
    localStorage.setItem(RECENT_SERVERS_KEY, JSON.stringify(next));
  } catch {
    /* noop — best-effort persistence */
  }
}

/**
 * Select the fallback workspace to navigate to when `killedServer` is killed or
 * exits externally. Excludes infrastructure servers (`rk-daemon`, `rk-test-*`)
 * so killing the last user workspace lands on Host Overview instead of the
 * daemon workspace.
 *
 * Resolution order:
 * 1. Most recently visited surviving non-infra workspace in `recentServers`.
 * 2. Adjacent surviving non-infra workspace in `servers` display order (next
 *    sibling after `killedServer`, else previous sibling).
 * 3. `null` when zero non-infra workspaces remain.
 */
export function resolveFallbackWorkspace({
  killedServer,
  servers,
  recentServers,
}: {
  killedServer: string;
  servers: ServerInfo[];
  recentServers: string[];
}): ServerInfo | null {
  const nonInfra = servers.filter((s) => !isInfraServer(s.name));
  const candidates = nonInfra.filter((s) => s.name !== killedServer);
  if (candidates.length === 0) return null;

  const byName = new Map(candidates.map((s) => [s.name, s]));
  for (const recent of recentServers) {
    const hit = byName.get(recent);
    if (hit) return hit;
  }

  const killedIndex = nonInfra.findIndex((s) => s.name === killedServer);
  if (killedIndex >= 0) {
    return nonInfra[killedIndex + 1] ?? nonInfra[killedIndex - 1] ?? candidates[0];
  }
  return candidates[0];
}

/**
 * Resolve which window a server switch should land on. Pure — no storage, no
 * navigation; `remembered`, `defaultWindowId`, and the already-derived
 * `sessionOrder` come from the call site.
 *
 * Resolution order:
 * 1. The remembered window, when it is present in a non-empty live snapshot.
 * 2. The remembered window optimistically when the snapshot is EMPTY — only
 *    attached servers stream windows, so empty means "not yet known", not
 *    "no windows". A stale id self-heals: `SurfaceLayout`'s
 *    `onSessionNotFound` bounces to `/$server`.
 * 3. The first session in `sessionOrder` present in the snapshot, then its
 *    active window, falling back to its first window.
 * 4. `defaultWindowId` from `GET /api/servers` when present (covers unattached,
 *    never-before-visited workspaces so cold switches still land in a tab).
 * 5. `null` — show the session-tiles overview at bare `/$server`.
 */
export function resolveServerLandingWindow({
  sessions,
  sessionOrder,
  remembered,
  defaultWindowId,
}: {
  sessions: ProjectSession[];
  sessionOrder: string[];
  remembered: string | null;
  defaultWindowId?: string | null;
}): string | null {
  if (remembered) {
    if (sessions.length === 0) return remembered;
    const stillLive = sessions.some((s) =>
      s.windows.some((w) => w.windowId === remembered),
    );
    if (stillLive) return remembered;
  }
  for (const name of sessionOrder) {
    const session = sessions.find((s) => s.name === name);
    if (!session) continue;
    const active = session.windows.find((w) => w.isActiveWindow);
    const chosen = (active ?? session.windows[0])?.windowId;
    if (chosen) return chosen;
  }
  if (defaultWindowId) return defaultWindowId;
  return null;
}
