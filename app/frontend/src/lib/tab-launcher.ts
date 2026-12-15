import {
  addSurface,
  isLeaf,
  leafIds,
  layoutRects,
  type Layout,
  type LayoutSizes,
  type Rect,
} from "./surface-layout";
import type { LayoutLeaf, SplitDir } from "./layout-tree";

/** Silent tap grace period (ms). Releasing before this fires default terminal immediately with zero overlay flash. */
export const TAB_LAUNCHER_TAP_GRACE_MS = 180;

/** Total hold duration (ms) from initial keydown to blooming the 2×3 matrix. */
export const TAB_LAUNCHER_HOLD_MS = 700;

export type TabLauncherDestination = "tab" | "split";

export type TabLauncherActionId =
  | "term-here"
  | "agent-here"
  | "fork-here"
  | "term-wt"
  | "agent-wt"
  | "fork-wt";

export type TabLauncherPhase = "idle" | "arming" | "holding" | "bloomed";

export type TabLauncherContext = {
  inGitRepo: boolean;
  canFork: boolean;
  splitAvailable: boolean;
  /** Reconciled agent CLI name on the target window (e.g. "claude", "codex", "agy", "pi"). */
  agentProvider?: string;
  /** True when a live agent pane is detected even without a verified session identity. */
  agentPaneAvailable?: boolean;
};

export type TabLauncherOption = {
  id: TabLauncherActionId;
  col: 0 | 1;
  row: 0 | 1 | 2;
  key: "1" | "2" | "3" | "4" | "5" | "6";
  glyph: string;
  title: string;
  subtitle: string;
  requiresGit: boolean;
  requiresFork: boolean;
};

export const TAB_LAUNCHER_COLUMNS: readonly [string, string] = [
  "This directory",
  "New worktree",
];

export const TAB_LAUNCHER_OPTIONS: readonly TabLauncherOption[] = [
  {
    id: "term-here",
    col: 0,
    row: 0,
    key: "1",
    glyph: ">_",
    title: "Start new terminal",
    subtitle: "Blank shell in this folder",
    requiresGit: false,
    requiresFork: false,
  },
  {
    id: "agent-here",
    col: 0,
    row: 1,
    key: "2",
    glyph: "✦",
    title: "Start new agent",
    subtitle: "Default agent in this folder",
    requiresGit: false,
    requiresFork: false,
  },
  {
    id: "fork-here",
    col: 0,
    row: 2,
    key: "3",
    glyph: "⑂",
    title: "Fork new agent",
    subtitle: "Branch current conversation here",
    requiresGit: false,
    requiresFork: true,
  },
  {
    id: "term-wt",
    col: 1,
    row: 0,
    key: "4",
    glyph: ">_",
    title: "Start new terminal",
    subtitle: "Fresh worktree + shell",
    requiresGit: true,
    requiresFork: false,
  },
  {
    id: "agent-wt",
    col: 1,
    row: 1,
    key: "5",
    glyph: "✦",
    title: "Start new agent",
    subtitle: "Fresh worktree + default agent",
    requiresGit: true,
    requiresFork: false,
  },
  {
    id: "fork-wt",
    col: 1,
    row: 2,
    key: "6",
    glyph: "⑂",
    title: "Fork new agent",
    subtitle: "Fresh worktree + branched chat",
    requiresGit: true,
    requiresFork: true,
  },
];

export function optionAt(col: number, row: number): TabLauncherOption | undefined {
  return TAB_LAUNCHER_OPTIONS.find((o) => o.col === col && o.row === row);
}

export function optionByKey(key: string): TabLauncherOption | undefined {
  return TAB_LAUNCHER_OPTIONS.find((o) => o.key === key);
}

export function disabledReasonForOption(
  option: TabLauncherOption,
  ctx: TabLauncherContext,
): string | null {
  if (option.requiresGit && !ctx.inGitRepo) return "not a git repo";
  if (option.requiresFork && !ctx.canFork) {
    if (ctx.agentProvider) return `${ctx.agentProvider} cannot fork`;
    if (ctx.agentPaneAvailable) return "session not tracked";
    return "no active agent";
  }
  return null;
}

export function subtitleForOption(
  option: TabLauncherOption,
  ctx: TabLauncherContext,
): string {
  if (option.requiresFork && ctx.canFork && ctx.agentProvider) {
    return option.id === "fork-wt"
      ? `Fresh worktree + ${ctx.agentProvider} fork`
      : `Branch ${ctx.agentProvider} chat here`;
  }
  return option.subtitle;
}

export function initialMatrixSelection(): { col: 0 | 1; row: 0 | 1 | 2 } {
  return { col: 0, row: 0 };
}

export function moveMatrixSelection(
  col: 0 | 1,
  row: 0 | 1 | 2,
  dCol: -1 | 0 | 1,
  dRow: -1 | 0 | 1,
  ctx: TabLauncherContext,
): { col: 0 | 1; row: 0 | 1 | 2 } {
  if (dCol !== 0) {
    const nextCol = Math.max(0, Math.min(1, col + dCol)) as 0 | 1;
    if (nextCol !== col) {
      const sameRow = optionAt(nextCol, row);
      if (sameRow && disabledReasonForOption(sameRow, ctx) === null) {
        return { col: nextCol, row };
      }
      for (const candidateRow of [0, 1, 2] as const) {
        const opt = optionAt(nextCol, candidateRow);
        if (opt && disabledReasonForOption(opt, ctx) === null) {
          return { col: nextCol, row: candidateRow };
        }
      }
    }
    return { col, row };
  }

  if (dRow !== 0) {
    for (let step = 1; step <= 3; step++) {
      const nextRow = (((row + dRow * step) % 3) + 3) % 3 as 0 | 1 | 2;
      const opt = optionAt(col, nextRow);
      if (opt && disabledReasonForOption(opt, ctx) === null) {
        return { col, row: nextRow };
      }
    }
  }

  return { col, row };
}

export type SplitPreviewResult =
  | { fits: false }
  | { fits: true; dir: SplitDir; targetRect: Rect; resultTree: Layout };

export function findParentSplitDir(node: Layout, targetHome: string): SplitDir | null {
  if (isLeaf(node)) return null;
  for (const child of node.children) {
    if (isLeaf(child) && child.home === targetHome && child.leaf === "tty") {
      return node.dir;
    }
    const nested = findParentSplitDir(child, targetHome);
    if (nested !== null) return nested;
  }
  return null;
}

/**
 * Compute the exact split destination rect and direction for a new tab split
 * using the live `addSurface` + `layoutRects` geometry and 150×100 size floor.
 */
export function computeSplitPreview(
  tree: Layout,
  focusedLeafId: string | undefined,
  box: Rect,
  sizes?: LayoutSizes,
): SplitPreviewResult {
  if (box.w <= 0 || box.h <= 0) return { fits: false };

  const existingIds = new Set(leafIds(tree));
  let n = 999999;
  while (existingIds.has(`@${n}/tty`)) n++;
  const previewHome = `@${n}`;
  const previewAddr = `${previewHome}/tty`;
  const previewLeaf: LayoutLeaf = { leaf: "tty", home: previewHome };

  const currentRects = layoutRects(tree, box, sizes);
  const resultTree = addSurface(tree, previewLeaf, currentRects, focusedLeafId, sizes);
  if (resultTree === null) return { fits: false };

  const dir = findParentSplitDir(resultTree, previewHome) ?? "h";
  const nextRects = layoutRects(resultTree, box);
  const targetRect = nextRects.get(previewAddr);
  if (!targetRect) return { fits: false };

  return { fits: true, dir, targetRect, resultTree };
}

/**
 * Generate an SVG pie-sector path clockwise from 12 o'clock for `fraction` in [0, 1].
 */
export function radialPiePath(
  fraction: number,
  cx: number,
  cy: number,
  r: number,
): string {
  const f = Math.max(0, Math.min(1, fraction));
  if (f <= 0 || r <= 0) return "";
  if (f >= 1) {
    return `M ${cx} ${cy - r} A ${r} ${r} 0 1 1 ${cx} ${cy + r} A ${r} ${r} 0 1 1 ${cx} ${cy - r} Z`;
  }
  const angle = -Math.PI / 2 + f * 2 * Math.PI;
  const x1 = cx + r * Math.cos(angle);
  const y1 = cy + r * Math.sin(angle);
  const largeArc = f > 0.5 ? 1 : 0;
  return `M ${cx} ${cy} L ${cx} ${cy - r} A ${r} ${r} 0 ${largeArc} 1 ${x1.toFixed(3)} ${y1.toFixed(3)} Z`;
}
