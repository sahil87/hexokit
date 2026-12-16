import type { HopRepo } from "@/api/client";
import { abbreviateHomePath } from "@/lib/format";
import { MAX_NAME_LENGTH, MAX_SERVER_NAME_LENGTH, deriveNameFromPath, toSafeServerName, uniqueName } from "@/lib/names";
import type { ProjectSession, WindowInfo } from "@/types";

/** What the New sheet creates. Order is the level switch's visual order. */
export type NewLevel = "tab" | "group" | "workspace";

export const NEW_LEVELS: readonly NewLevel[] = ["tab", "group", "workspace"];

export const LEVEL_LABEL: Record<NewLevel, string> = {
  tab: "Tab",
  group: "Group",
  workspace: "Workspace",
};

/** The opener seam's request — `server`/`group` pin the target when the caller
 *  (a per-group `+`, a split-button row) knows it; otherwise the host derives
 *  them from the current route. */
export type NewSheetRequest = {
  level: NewLevel;
  server?: string;
  group?: string;
};

/** Step `current` through `available` (wrapping). Returns `current` unchanged
 *  when it is the only choice. */
export function cycleLevel(current: NewLevel, delta: 1 | -1, available: readonly NewLevel[]): NewLevel {
  const levels = NEW_LEVELS.filter((l) => available.includes(l));
  const at = levels.indexOf(current);
  if (at < 0 || levels.length === 0) return levels[0] ?? current;
  return levels[(at + delta + levels.length) % levels.length];
}

/** Display/compare form of a folder: `~`-abbreviated, trimmed, no trailing slash. */
export function normalizeFolder(p: string): string {
  const abbreviated = abbreviateHomePath(p.trim());
  return abbreviated.length > 1 ? abbreviated.replace(/\/+$/, "") : abbreviated;
}

export function windowBranch(w: WindowInfo): string | undefined {
  const panes = w.panes ?? [];
  return (panes.find((p) => p.isActive) ?? panes[0])?.gitBranch || undefined;
}

/** How the context window was found; decides the Current row's meta. */
export type ContextSource = "group" | "viewed" | "last" | "first";

export type ContextTarget = {
  /** The group a new tab lands in (undefined when the workspace has none). */
  group?: string;
  /** The window whose folder prefills the field. */
  window?: WindowInfo;
  source?: ContextSource;
};

/** The Current row's meta: `active tab` only when the folder really is an
 *  active tab's (the viewed tab, or the pinned group's active tab). */
export function contextMeta(source: ContextSource | undefined): string {
  switch (source) {
    case "last":
      return "last tab";
    case "first":
      return "first group";
    default:
      return "active tab";
  }
}

/**
 * Resolve the group + context window for a workspace's sessions. Precedence:
 * the opener's explicit `group` (its active tab), then the tab being viewed,
 * then the tab last viewed in this workspace, then the first group's active tab.
 */
export function resolveContextTarget(
  sessions: ProjectSession[],
  hint: { group?: string; windowId?: string; lastWindowId?: string | null },
): ContextTarget {
  const activeOf = (s: ProjectSession) => s.windows.find((w) => w.isActiveWindow) ?? s.windows[0];
  const byWindow = (id: string | null | undefined, source: ContextSource): ContextTarget | undefined => {
    if (!id) return undefined;
    for (const s of sessions) {
      const w = s.windows.find((x) => x.windowId === id);
      if (w) return { group: s.name, window: w, source };
    }
    return undefined;
  };

  if (hint.group) {
    const s = sessions.find((x) => x.name === hint.group);
    if (s) return { group: s.name, window: activeOf(s), source: "group" };
  }
  const found = byWindow(hint.windowId, "viewed") ?? byWindow(hint.lastWindowId, "last");
  if (found) return found;
  const first = sessions[0];
  return first ? { group: first.name, window: activeOf(first), source: "first" } : {};
}

/** Number of tabs sitting in each folder, keyed by `normalizeFolder`. */
export function countTabsByFolder(sessions: ProjectSession[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const s of sessions) {
    for (const w of s.windows) {
      if (!w.worktreePath) continue;
      const key = normalizeFolder(w.worktreePath);
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
  }
  return counts;
}

export type FolderRow = {
  /** `~`-abbreviated; becomes the field value when picked. */
  path: string;
  branch?: string;
  /** Right-aligned secondary text (`active tab`, `2 tabs open`, `1 open`, `not cloned`). */
  meta?: string;
  /** hop group pill when sourced from `hop`. */
  group?: string;
  /** True when the hop repo has no `.git` directory on disk yet. */
  uncloned?: boolean;
};

export type FolderSection = {
  key: "current" | "worktrees" | "elsewhere" | "hop";
  title: string;
  rows: FolderRow[];
};

function tabsOpen(n: number | undefined): string | undefined {
  return n ? `${n} tab${n === 1 ? "" : "s"} open` : undefined;
}

export function buildFolderSections(input: {
  contextFolder: string;
  contextBranch?: string;
  /** The Current row's right-aligned meta (`contextMeta`). */
  contextMeta?: string;
  repo: string;
  worktrees: { path: string; branch: string }[];
  /** Every tab folder in the workspace (`tabFolders`). */
  openFolders: string[];
  tabCounts: Map<string, number>;
  /** Branch lookup for "Open elsewhere" rows. */
  branchByFolder?: Map<string, string>;
  /** Optional `hop` repos when `hop` is ready. */
  hopRepos?: readonly HopRepo[];
  /** Live workspace names keyed by normalized repo path. */
  openWorkspacesByRepoPath?: ReadonlyMap<string, string[]>;
}): FolderSection[] {
  const sections: FolderSection[] = [];
  const listed = new Set<string>();

  const context = input.contextFolder ? normalizeFolder(input.contextFolder) : "";
  if (context) {
    listed.add(context);
    sections.push({
      key: "current",
      title: "Current",
      rows: [{ path: context, branch: input.contextBranch, meta: input.contextMeta ?? "active tab" }],
    });
  }

  const worktreeRows: FolderRow[] = [];
  for (const wt of input.worktrees) {
    const path = normalizeFolder(wt.path);
    if (listed.has(path)) continue;
    listed.add(path);
    worktreeRows.push({ path, branch: wt.branch || "detached", meta: tabsOpen(input.tabCounts.get(path)) });
  }
  if (worktreeRows.length > 0) {
    sections.push({ key: "worktrees", title: input.repo ? `Worktrees · ${input.repo}` : "Worktrees", rows: worktreeRows });
  }

  const elsewhereRows: FolderRow[] = [];
  for (const folder of input.openFolders) {
    const path = normalizeFolder(folder);
    if (listed.has(path)) continue;
    listed.add(path);
    elsewhereRows.push({ path, branch: input.branchByFolder?.get(path), meta: tabsOpen(input.tabCounts.get(path)) });
  }
  if (elsewhereRows.length > 0) {
    sections.push({ key: "elsewhere", title: "Open elsewhere", rows: elsewhereRows });
  }

  if (input.hopRepos && input.hopRepos.length > 0) {
    const hopRows: FolderRow[] = [];
    for (const r of input.hopRepos) {
      const path = normalizeFolder(r.path);
      if (!path || listed.has(path)) continue;
      listed.add(path);
      const openList = input.openWorkspacesByRepoPath?.get(path) ?? [];
      const meta = !r.cloned
        ? "not cloned"
        : openList.length > 0
          ? `${openList.length} open`
          : undefined;
      hopRows.push({
        path,
        group: r.group,
        uncloned: !r.cloned,
        meta,
      });
    }
    if (hopRows.length > 0) {
      sections.push({ key: "hop", title: "Repos (hop)", rows: hopRows });
    }
  }
  return sections;
}

/** Fuzzy/substring match across hop repos by name, group, or normalized path. */
export function matchHopRepos(query: string, repos: readonly HopRepo[]): HopRepo[] {
  const q = query.trim().toLowerCase();
  if (!q) return [];
  return repos.filter(
    (r) =>
      r.name.toLowerCase().includes(q) ||
      r.group.toLowerCase().includes(q) ||
      normalizeFolder(r.path).toLowerCase().includes(q),
  );
}

/** True when `value` names exactly one of the rows (so the list stays a list
 *  instead of switching to directory autocomplete). */
export function isListMatch(value: string, sections: FolderSection[]): boolean {
  const v = normalizeFolder(value);
  return v === "" || sections.some((s) => s.rows.some((r) => r.path === v));
}

/** The derived name a group/workspace gets from `folder`, deduped against the
 *  live names of that level. Mirrors what the instant paths would pick. */
export function deriveSheetName(
  level: "group" | "workspace",
  folder: string,
  existing: Iterable<string>,
): string {
  const base = deriveNameFromPath(folder);
  if (level === "group") return uniqueName(base || "session", existing, MAX_NAME_LENGTH);
  return uniqueName(toSafeServerName(base) || "workspace", existing, MAX_SERVER_NAME_LENGTH);
}

export type PreviewNode = { label: string; isNew: boolean };

export type Preview = {
  text: string;
  /** Outermost first; the mini tree indents by index. */
  tree: PreviewNode[];
};

export function previewFor(input: {
  level: NewLevel;
  server: string;
  group: string;
  /** The (derived or overridden) name; unused for tabs. */
  name: string;
  folder: string;
}): Preview {
  const folder = input.folder.trim() ? normalizeFolder(input.folder) : "";
  const at = folder || "the default folder";
  const folderLeaf = folder ? deriveNameFromPath(folder) || "main" : "main";

  switch (input.level) {
    case "tab":
      return {
        text: `New tab in ${input.server} › ${input.group} at ${at}`,
        tree: [
          { label: input.server, isNew: false },
          { label: input.group, isNew: false },
          { label: "new tab", isNew: true },
        ],
      };
    case "group":
      return {
        text: `New group ${input.name} in ${input.server}, first tab at ${at}`,
        tree: [
          { label: input.server, isNew: false },
          { label: input.name, isNew: true },
          { label: "first tab", isNew: true },
        ],
      };
    case "workspace":
      return {
        text: `New workspace ${input.name} (tmux -L ${input.name}), first group and tab at ${at}`,
        tree: [
          { label: input.name, isNew: true },
          { label: folderLeaf, isNew: true },
          { label: "first tab", isNew: true },
        ],
      };
  }
}
