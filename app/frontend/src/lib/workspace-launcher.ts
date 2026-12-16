import type { HopRepo, HopStatus } from "@/api/client";
import { MAX_SERVER_NAME_LENGTH, toSafeServerName, uniqueName } from "@/lib/names";
import { normalizeFolder } from "@/lib/new-sheet";
import {
  TAB_LAUNCHER_HOLD_MS,
  TAB_LAUNCHER_TAP_GRACE_MS,
  radialPiePath,
} from "@/lib/tab-launcher";
import type { ProjectSession } from "@/types";

export {
  TAB_LAUNCHER_HOLD_MS as WORKSPACE_LAUNCHER_HOLD_MS,
  TAB_LAUNCHER_TAP_GRACE_MS as WORKSPACE_LAUNCHER_TAP_GRACE_MS,
  radialPiePath,
};

export type WorkspaceBootMode = "shell" | "agent" | "operator";

export const WORKSPACE_BOOT_MODES: readonly WorkspaceBootMode[] = [
  "shell",
  "agent",
  "operator",
];

export const BOOT_MODE_LABEL: Record<WorkspaceBootMode, string> = {
  shell: "Shell",
  agent: "Agent",
  operator: "Operator",
};

export function cycleBootMode(
  mode: WorkspaceBootMode,
  delta: 1 | -1 = 1,
): WorkspaceBootMode {
  const idx = WORKSPACE_BOOT_MODES.indexOf(mode);
  const next = (idx + delta + WORKSPACE_BOOT_MODES.length) % WORKSPACE_BOOT_MODES.length;
  return WORKSPACE_BOOT_MODES[next] ?? "shell";
}

export type WorkspaceContainerId =
  | "new-group"
  | "ws-here"
  | "ws-operator"
  | "new-app-win"
  | "open-sheet";

export type WorkspaceContainer = {
  id: WorkspaceContainerId;
  glyph: string;
  name: string;
  subtitle: string;
  key: "1" | "2" | "3" | "4" | "5";
  spatial: "group" | "new-ws" | "app-window" | "sidebar";
};

export const WORKSPACE_CONTAINERS: readonly WorkspaceContainer[] = [
  {
    id: "new-group",
    glyph: "▤",
    name: "New Group",
    subtitle: "Instant group in current workspace",
    key: "1",
    spatial: "group",
  },
  {
    id: "ws-here",
    glyph: "◫",
    name: "Blank Workspace here",
    subtitle: "New workspace in current folder",
    key: "2",
    spatial: "new-ws",
  },
  {
    id: "ws-operator",
    glyph: "◎",
    name: "Workspace + Operator",
    subtitle: "Dedicated workspace with Operator pane booted",
    key: "3",
    spatial: "new-ws",
  },
  {
    id: "new-app-win",
    glyph: "❐",
    name: "New App Window",
    subtitle: "Duplicate this desktop window",
    key: "4",
    spatial: "app-window",
  },
  {
    id: "open-sheet",
    glyph: "▱",
    name: "New Workspace at folder…",
    subtitle: "Open folder-first NewSheet",
    key: "5",
    spatial: "sidebar",
  },
];

export type WorkspaceContainerContext = {
  hasActiveWorkspace: boolean;
  canNewAppWindow: boolean;
};

export function disabledReasonForContainer(
  container: WorkspaceContainer,
  ctx: WorkspaceContainerContext,
): string | null {
  if (container.id === "new-group" && !ctx.hasActiveWorkspace) {
    return "no active workspace";
  }
  if (container.id === "new-app-win" && !ctx.canNewAppWindow) {
    return "desktop app only";
  }
  return null;
}

export type HopGroupEntry = {
  key: string;
  label: string;
  count: number;
};

export type WorkspaceLauncherRailKey = "__containers" | "__setup" | (string & {});

/**
 * Derive hop groups in YAML order (the order returned by `hop ls --json`).
 */
export function deriveHopGroups(repos: readonly HopRepo[]): HopGroupEntry[] {
  const counts = new Map<string, number>();
  for (const repo of repos) {
    const g = repo.group || "default";
    counts.set(g, (counts.get(g) ?? 0) + 1);
  }
  return Array.from(counts.entries()).map(([key, count]) => ({
    key,
    label: key,
    count,
  }));
}

/**
 * Collapse linked-worktree paths (`<repo>.worktrees/<branch>`) back to the
 * canonical main-repo path, normalized via `normalizeFolder` (`~`-prefixed,
 * no trailing slash).
 */
export function canonicalRepoFolder(rawPath: string): string {
  const norm = normalizeFolder(rawPath);
  const wtMarker = ".worktrees/";
  const idx = norm.indexOf(wtMarker);
  if (idx > 0) {
    const base = norm.slice(0, idx).replace(/\/+$/, "");
    if (base) return base;
  }
  return norm;
}

function pathMatchesRepo(candidatePath: string, repoPath: string): boolean {
  const normCandidate = canonicalRepoFolder(candidatePath);
  const normRepo = normalizeFolder(repoPath);
  if (!normCandidate || !normRepo) return false;
  return normCandidate === normRepo || normCandidate.startsWith(`${normRepo}/`);
}

export function initialRailKey(
  hopStatus: HopStatus,
  repos: readonly HopRepo[],
  currentPath?: string,
): WorkspaceLauncherRailKey {
  if (hopStatus === "unconfigured") return "__setup";
  if (hopStatus === "missing") return "__containers";
  if (currentPath) {
    const match = repos.find((r) => pathMatchesRepo(currentPath, r.path));
    if (match) return match.group || "default";
  }
  const groups = deriveHopGroups(repos);
  return groups[0]?.key ?? "__containers";
}

/**
 * Map each normalized repo folder to the ordered list of live workspace names
 * running in that folder (including `.worktrees/*` sibling tabs).
 */
export function openWorkspacesByPath(
  sessionsByServer: Record<string, ProjectSession[] | undefined>,
  servers?: readonly string[],
): Map<string, string[]> {
  const map = new Map<string, string[]>();
  const add = (rawPath: string | undefined, server: string) => {
    if (!rawPath) return;
    const key = canonicalRepoFolder(rawPath);
    if (!key) return;
    const list = map.get(key) ?? [];
    if (!list.includes(server)) {
      list.push(server);
      map.set(key, list);
    }
  };

  const serverOrder = servers ?? Object.keys(sessionsByServer);
  for (const server of serverOrder) {
    const sessList = sessionsByServer[server];
    if (!sessList) continue;
    for (const sess of sessList) {
      if (sess.sessionPath) add(sess.sessionPath, server);
      for (const win of sess.windows) {
        if (win.gitRoot) add(win.gitRoot, server);
        if (win.worktreePath) add(win.worktreePath, server);
        for (const pane of win.panes ?? []) {
          if (pane.cwd) add(pane.cwd, server);
        }
      }
    }
  }
  return map;
}

export function getOpenWorkspacesForRepo(
  repo: Pick<HopRepo, "path">,
  openMap: ReadonlyMap<string, string[]>,
): string[] {
  return openMap.get(normalizeFolder(repo.path)) ?? [];
}

/**
 * Compute the next unique workspace name for a hop repo (`hexokit` → `hexokit-2`).
 */
export function nextWorkspaceNameForRepo(
  repo: Pick<HopRepo, "name">,
  existingServerNames: Iterable<string>,
): string {
  const base = toSafeServerName(repo.name) || "workspace";
  return uniqueName(base, existingServerNames, MAX_SERVER_NAME_LENGTH);
}

export type WorkspaceLauncherItem =
  | {
      kind: "container";
      container: WorkspaceContainer;
      disabledReason: string | null;
    }
  | {
      kind: "repo";
      repo: HopRepo;
    };

export function filterWorkspaceLauncherItems(
  railKey: WorkspaceLauncherRailKey,
  filter: string,
  repos: readonly HopRepo[],
  containers: readonly WorkspaceContainer[] = WORKSPACE_CONTAINERS,
  hopStatus: HopStatus = "ready",
  ctx: WorkspaceContainerContext = {
    hasActiveWorkspace: true,
    canNewAppWindow: true,
  },
): WorkspaceLauncherItem[] {
  const q = filter.trim().toLowerCase();
  if (q) {
    const out: WorkspaceLauncherItem[] = [];
    for (const c of containers) {
      if (
        c.name.toLowerCase().includes(q) ||
        c.subtitle.toLowerCase().includes(q)
      ) {
        out.push({
          kind: "container",
          container: c,
          disabledReason: disabledReasonForContainer(c, ctx),
        });
      }
    }
    if (hopStatus === "ready") {
      for (const r of repos) {
        if (
          r.name.toLowerCase().includes(q) ||
          r.group.toLowerCase().includes(q) ||
          r.path.toLowerCase().includes(q)
        ) {
          out.push({ kind: "repo", repo: r });
        }
      }
    }
    return out;
  }

  if (railKey === "__containers") {
    return containers.map((c) => ({
      kind: "container",
      container: c,
      disabledReason: disabledReasonForContainer(c, ctx),
    }));
  }
  if (railKey === "__setup") {
    return [];
  }
  return repos
    .filter((r) => (r.group || "default") === railKey)
    .map((repo) => ({ kind: "repo", repo }));
}

type WorkspaceLauncherListener = (initialRail?: WorkspaceLauncherRailKey) => void;
const launcherListeners = new Set<WorkspaceLauncherListener>();

/** Request opening the bloomed global workspace launcher from anywhere (e.g. Command Palette). */
export function requestWorkspaceLauncher(initialRail?: WorkspaceLauncherRailKey): void {
  for (const listener of launcherListeners) {
    listener(initialRail);
  }
}

export function subscribeWorkspaceLauncher(listener: WorkspaceLauncherListener): () => void {
  launcherListeners.add(listener);
  return () => {
    launcherListeners.delete(listener);
  };
}
