import { useCallback, useEffect, useMemo, useState } from "react";
import { notifyLocalStorageKey, subscribeLocalStorageKey } from "@/lib/local-storage-subscription";
import { PANEL_SERVER_OPEN_KEY } from "@/lib/viewer-prefs-cache";
import { useLocalStorageBoolean } from "./use-local-storage-boolean";
import {
  readStoredServer,
  resolveScopeServer,
  useSessionsScope,
  type SessionsScope,
} from "./use-sessions-scope";

/** Reuses the existing viewer-prefs-synced server panel open key so the
 *  collapsible WORK filter bar syncs across desktop hosts automatically. */
export const WORK_FILTER_OPEN_KEY = PANEL_SERVER_OPEN_KEY;

/** localStorage key holding an explicit workspace filter selection (JSON string
 *  array) when 2+ workspaces are pinned or during a single-workspace switch. */
export const WORK_FILTER_WORKSPACES_KEY = "hexokit-work-filter-workspaces";

function readPinnedWorkspaces(): string[] {
  try {
    const raw = localStorage.getItem(WORK_FILTER_WORKSPACES_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const item of parsed) {
      if (typeof item === "string" && item.length > 0 && !seen.has(item)) {
        seen.add(item);
        out.push(item);
      }
    }
    return out;
  } catch {
    return [];
  }
}

function writePinnedWorkspaces(next: string[]): void {
  try {
    if (next.length === 0) {
      localStorage.removeItem(WORK_FILTER_WORKSPACES_KEY);
      notifyLocalStorageKey(WORK_FILTER_WORKSPACES_KEY, "");
    } else {
      const serialized = JSON.stringify(next);
      localStorage.setItem(WORK_FILTER_WORKSPACES_KEY, serialized);
      notifyLocalStorageKey(WORK_FILTER_WORKSPACES_KEY, serialized);
    }
  } catch {
    // localStorage unavailable
  }
}

/** Reactive subscription to the WORK filter bar's open/closed boolean. */
export function useWorkFilterOpen(): [boolean, (next: boolean) => void] {
  return useLocalStorageBoolean(WORK_FILTER_OPEN_KEY, true);
}

/** Reactive subscription to explicit pinned workspace selections. */
export function usePinnedWorkspaces(): [string[], (next: string[]) => void] {
  const [pinned, setPinned] = useState<string[]>(readPinnedWorkspaces);

  useEffect(() => {
    const unsubscribe = subscribeLocalStorageKey(WORK_FILTER_WORKSPACES_KEY, () => {
      setPinned(readPinnedWorkspaces());
    });
    setPinned(readPinnedWorkspaces());
    return unsubscribe;
  }, []);

  const update = useCallback((next: string[]) => {
    const deduped = Array.from(new Set(next.filter((s) => s.length > 0)));
    setPinned(deduped);
    writePinnedWorkspaces(deduped);
  }, []);

  return [pinned, update];
}

export type WorkspaceFilterMode = "all" | "single" | "multi";

export type ResolvedWorkspaceFilter<T extends { name: string }> = {
  mode: WorkspaceFilterMode;
  /** Empty when mode === "all"; 1 name for "single"; 2+ names for "multi". */
  selectedNames: string[];
  /** Filtered list of servers to display in the WORK tree. */
  visibleServers: T[];
  /** True when showing all workspaces (no active workspace subset filter). */
  isAll: boolean;
  /** True when workspace headers should render in the tree (2+ visible workspaces). */
  showWorkspaceHeaders: boolean;
};

/** Pure resolution of effective workspace filter state from persisted scope,
 *  pinned multi-select list, and current route/server context. */
export function resolveWorkspaceFilter<T extends { name: string }>({
  sessionsScope,
  pinnedWorkspaces,
  currentServer,
  servers,
  storedServer,
  focusedServer,
}: {
  sessionsScope: SessionsScope;
  pinnedWorkspaces: readonly string[];
  currentServer: string | null;
  servers: readonly T[];
  storedServer?: string | null;
  focusedServer?: string | null;
}): ResolvedWorkspaceFilter<T> {
  const liveNames = new Set(servers.map((s) => s.name));
  const livePinned = pinnedWorkspaces.filter((name) => liveNames.has(name));

  if (livePinned.length >= 2) {
    const pinSet = new Set(livePinned);
    const visibleServers = servers.filter((s) => pinSet.has(s.name));
    return {
      mode: "multi",
      selectedNames: livePinned,
      visibleServers,
      isAll: false,
      showWorkspaceHeaders: visibleServers.length > 1,
    };
  }

  if (livePinned.length === 1) {
    const only = livePinned[0];
    const visibleServers = servers.filter((s) => s.name === only);
    return {
      mode: "single",
      selectedNames: [only],
      visibleServers,
      isAll: false,
      showWorkspaceHeaders: false,
    };
  }

  if (sessionsScope === "all") {
    const visibleServers = [...servers];
    return {
      mode: "all",
      selectedNames: [],
      visibleServers,
      isAll: true,
      showWorkspaceHeaders: visibleServers.length > 1,
    };
  }

  const scopeServer = resolveScopeServer(
    currentServer,
    servers,
    currentServer === null ? storedServer : null,
    focusedServer,
  );
  if (scopeServer !== null) {
    const visibleServers = servers.filter((s) => s.name === scopeServer);
    return {
      mode: "single",
      selectedNames: [scopeServer],
      visibleServers,
      isAll: false,
      showWorkspaceHeaders: false,
    };
  }

  const visibleServers = [...servers];
  return {
    mode: "all",
    selectedNames: [],
    visibleServers,
    isAll: true,
    showWorkspaceHeaders: visibleServers.length > 1,
  };
}

/** Unified workspace filter hook shared by Sidebar (`WORK` header,
 *  `WorkFilterBar`, `WORK` tree) and `useGlobalPaletteActions`. */
export function useWorkspaceFilter<T extends { name: string }>({
  servers,
  currentServer,
  focusedServer,
}: {
  servers: readonly T[];
  currentServer: string | null;
  focusedServer?: string | null;
}) {
  const [sessionsScope, setSessionsScope] = useSessionsScope();
  const [pinnedWorkspaces, setPinnedWorkspaces] = usePinnedWorkspaces();
  const storedServer = currentServer === null ? readStoredServer() : null;

  // Once navigation lands on a sole pinned workspace, hand back to follow-current
  // mode so subsequent palette/board/URL navigation follows naturally.
  useEffect(() => {
    if (
      pinnedWorkspaces.length === 1 &&
      currentServer !== null &&
      pinnedWorkspaces[0] === currentServer &&
      sessionsScope === "current"
    ) {
      setPinnedWorkspaces([]);
    }
  }, [pinnedWorkspaces, currentServer, sessionsScope, setPinnedWorkspaces]);

  const resolved = useMemo(
    () =>
      resolveWorkspaceFilter({
        sessionsScope,
        pinnedWorkspaces,
        currentServer,
        servers,
        storedServer,
        focusedServer,
      }),
    [sessionsScope, pinnedWorkspaces, currentServer, servers, storedServer, focusedServer],
  );

  const selectAll = useCallback(() => {
    setPinnedWorkspaces([]);
    setSessionsScope("all");
  }, [setPinnedWorkspaces, setSessionsScope]);

  const selectCurrentOnly = useCallback(() => {
    setPinnedWorkspaces([]);
    setSessionsScope("current");
  }, [setPinnedWorkspaces, setSessionsScope]);

  /** Multi-select toggle: clicking a workspace chip adds/removes it from the
   *  active filter set. Narrowing to a sole workspace also switches to it;
   *  clearing the last selected chip returns to `All`. */
  const toggleWorkspace = useCallback(
    (name: string, onSwitchServer?: (server: string) => void) => {
      const current = resolved.selectedNames;
      const exists = current.includes(name);
      const next = exists ? current.filter((n) => n !== name) : [...current, name];

      if (next.length === 0) {
        setPinnedWorkspaces([]);
        setSessionsScope("all");
        return;
      }

      if (next.length === 1) {
        const sole = next[0];
        setSessionsScope("current");
        if (sole === currentServer) {
          setPinnedWorkspaces([]);
        } else {
          setPinnedWorkspaces([sole]);
          onSwitchServer?.(sole);
        }
        return;
      }

      setPinnedWorkspaces(next);
    },
    [resolved.selectedNames, currentServer, setPinnedWorkspaces, setSessionsScope],
  );

  return {
    ...resolved,
    sessionsScope,
    selectAll,
    selectCurrentOnly,
    toggleWorkspace,
  };
}
