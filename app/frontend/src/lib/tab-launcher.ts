import type {
  FabAgentPreset,
  GigCli,
  WorktreeLaunchOpts,
  WtTargetsResponse,
  WtWorktreeRef,
} from "@/api/client";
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

export type LauncherCliCap = {
  canExport: boolean;
  canImport: boolean;
  canFork: boolean;
};

export type TransferMode = "native" | "canonical" | "prompt";

export type WtMode = "base" | "checkout" | "pr" | "temp";

export type TabLauncherWtState = {
  explicit: boolean;
  mode: WtMode;
  baseRef: string;
  fetch: boolean;
  newBranch: string;
  noInit: boolean;
  checkoutBranch: string;
  checkoutExisting: WtWorktreeRef | null;
  prNumber: string;
  tempRef: string;
  tempInit: boolean;
};

export type TabLauncherWtPayload =
  | { where: "worktree"; opts: WorktreeLaunchOpts }
  | { where: "checkout"; cwd: string };

export function initialWtState(targets?: WtTargetsResponse | null): TabLauncherWtState {
  const inGit = targets?.inGitRepo === true;
  const defaultBase = inGit ? targets.defaultBase : "";
  const firstTag = inGit ? targets.tags[0]?.name : undefined;
  return {
    explicit: false,
    mode: "base",
    baseRef: defaultBase || "HEAD",
    fetch: Boolean(defaultBase),
    newBranch: "",
    noInit: false,
    checkoutBranch: "",
    checkoutExisting: null,
    prNumber: "",
    tempRef: firstTag || "HEAD~1",
    tempInit: false,
  };
}

export function sanitizeNewBranchName(raw: string): string {
  return raw
    .trim()
    .replace(/\s+/g, "-")
    .replace(/[^A-Za-z0-9._/-]/g, "")
    .replace(/\.{2,}/g, ".")
    .replace(/\/{2,}/g, "/")
    .replace(/^[./-]+/, "")
    .replace(/[./]+$/, "");
}

export function isPrQueryPrefix(raw: string): boolean {
  return /^#\d/.test(raw.trim());
}

export function parsePrQuery(raw: string): string | null {
  const m = /^#([1-9][0-9]{0,7})$/.exec(raw.trim());
  return m ? m[1] : null;
}

export function wtPillLabel(state: TabLauncherWtState): string {
  switch (state.mode) {
    case "base": {
      const ref = state.baseRef || "HEAD";
      const label = ref === "HEAD" ? "off HEAD" : ref;
      return `${label}${state.fetch ? " ↻" : ""}`;
    }
    case "checkout":
      return state.checkoutExisting
        ? `in ${state.checkoutExisting.name}`
        : `co ${state.checkoutBranch}`;
    case "pr":
      return `PR #${state.prNumber}`;
    case "temp":
      return `temp ${state.tempRef}`;
  }
}

export function wtColumn2Header(state?: TabLauncherWtState): string {
  if (state?.explicit && state.mode === "checkout" && state.checkoutExisting) {
    return `Existing WT · ${state.checkoutExisting.name}`;
  }
  return TAB_LAUNCHER_COLUMNS[1];
}

export function wtSubtitlePrefix(
  state: TabLauncherWtState,
  targets: WtTargetsResponse | null | undefined,
  actionId: "term-wt" | "agent-wt" | "fork-wt",
): string {
  if (!state.explicit && actionId === "fork-wt") {
    if (targets?.inGitRepo && targets.head) {
      const headLabel = targets.head.detached
        ? targets.head.sha || "detached"
        : targets.head.branch || targets.head.sha || "HEAD";
      return `Off HEAD (${headLabel})`;
    }
    return "Off HEAD";
  }

  switch (state.mode) {
    case "base": {
      const ref = state.baseRef || "HEAD";
      const base = ref === "HEAD" ? "off HEAD" : ref;
      const fetchMark = state.fetch ? " ↻" : "";
      const br = sanitizeNewBranchName(state.newBranch);
      return br ? `${base}${fetchMark} → ${br}` : `${base}${fetchMark}`;
    }
    case "checkout":
      return state.checkoutExisting
        ? `in ${state.checkoutExisting.name}`
        : `checkout ${state.checkoutBranch}`;
    case "pr":
      return `PR #${state.prNumber}`;
    case "temp":
      return `temp ${state.tempRef}`;
  }
}

export function buildWtLaunchPayload(
  state: TabLauncherWtState,
  targets: WtTargetsResponse | null | undefined,
  isFork: boolean,
): TabLauncherWtPayload {
  if (!state.explicit) {
    if (isFork) {
      return { where: "worktree", opts: {} };
    }
    const defaultBase = targets?.inGitRepo ? targets.defaultBase : "";
    if (defaultBase) {
      return {
        where: "worktree",
        opts: { worktreeBase: defaultBase, worktreeFetch: true },
      };
    }
    return { where: "worktree", opts: {} };
  }

  switch (state.mode) {
    case "checkout": {
      if (state.checkoutExisting) {
        return { where: "checkout", cwd: state.checkoutExisting.path };
      }
      return {
        where: "worktree",
        opts: {
          checkoutBranch: state.checkoutBranch,
          ...(state.noInit ? { worktreeNoInit: true } : {}),
        },
      };
    }
    case "pr":
      return {
        where: "worktree",
        opts: {
          worktreePr: state.prNumber,
          ...(state.noInit ? { worktreeNoInit: true } : {}),
        },
      };
    case "temp":
      return {
        where: "worktree",
        opts: {
          worktreeTemp: state.tempRef,
          ...(state.fetch ? { worktreeFetch: true } : {}),
          ...(state.tempInit ? { worktreeInit: true } : {}),
        },
      };
    case "base": {
      const br = sanitizeNewBranchName(state.newBranch);
      return {
        where: "worktree",
        opts: {
          ...(state.baseRef ? { worktreeBase: state.baseRef } : {}),
          ...(state.fetch ? { worktreeFetch: true } : {}),
          ...(br ? { worktreeBranch: br } : {}),
          ...(state.noInit ? { worktreeNoInit: true } : {}),
        },
      };
    }
  }
}

export type TabLauncherContext = {
  inGitRepo: boolean;
  canFork: boolean;
  canExport?: boolean;
  splitAvailable: boolean;
  /** Reconciled agent CLI name on the target window (e.g. "claude", "codex", "agy", "pi"). */
  agentProvider?: string;
  /** True when a live agent pane is detected even without a verified session identity. */
  agentPaneAvailable?: boolean;
  /** Explicit preset selection (`null` or `undefined` = Auto). */
  selectedPreset?: FabAgentPreset | null;
  /** Resolved workspace/group/machine default preset for Row 1 preview when Auto. */
  inheritedPreset?: FabAgentPreset | null;
  /** CLI capability map built from `GET /api/gig/presets` `clis`. */
  cliCaps?: ReadonlyMap<string, LauncherCliCap>;
  /** Active Column-2 worktree options state (when in a git repo). */
  wtState?: TabLauncherWtState;
  /** Loaded git targets snapshot for the focused directory. */
  wtTargets?: WtTargetsResponse | null;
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

export function buildCliCapsMap(clis?: readonly GigCli[]): ReadonlyMap<string, LauncherCliCap> {
  const map = new Map<string, LauncherCliCap>();
  if (!clis) return map;
  for (const cli of clis) {
    map.set(cli.name, {
      canExport: cli.can.export === true,
      canImport: cli.can.import === true,
      canFork: cli.can.fork === true,
    });
  }
  return map;
}

export function resolveTransferMode(
  srcCli: string | undefined,
  targetCli: string | undefined,
  cliCaps?: ReadonlyMap<string, LauncherCliCap>,
): TransferMode | null {
  if (!srcCli || !targetCli) return null;
  const srcInfo = cliCaps?.get(srcCli);
  const tgtInfo = cliCaps?.get(targetCli);
  if ((srcInfo && !srcInfo.canExport) || !tgtInfo) return null;
  if (srcCli === targetCli && tgtInfo.canImport) return "native";
  if (tgtInfo.canImport) return "canonical";
  return "prompt";
}

export function shortModelName(model: string): string {
  if (!model) return "";
  const idx = model.lastIndexOf("/");
  return idx >= 0 ? model.slice(idx + 1) : model;
}

export function formatPresetSession(preset: FabAgentPreset): string {
  if (!preset.session) return "";
  return [shortModelName(preset.session.model), preset.session.effort].filter(Boolean).join(" · ");
}

export function disabledReasonForOption(
  option: TabLauncherOption,
  ctx: TabLauncherContext,
): string | null {
  if (option.requiresGit && !ctx.inGitRepo) return "not a git repo";
  if (option.requiresFork) {
    if (ctx.selectedPreset) {
      if (ctx.canExport) return null;
      if (ctx.agentProvider) return `${ctx.agentProvider} cannot export`;
      if (ctx.agentPaneAvailable) return "session not tracked";
      return "no active agent";
    }
    if (ctx.canFork || ctx.canExport) return null;
    if (ctx.agentProvider) return `${ctx.agentProvider} cannot fork`;
    if (ctx.agentPaneAvailable) return "session not tracked";
    return "no active agent";
  }
  return null;
}

export function titleForOption(
  option: TabLauncherOption,
  ctx: TabLauncherContext,
): string {
  const existingWt =
    ctx.inGitRepo && ctx.wtState?.explicit && ctx.wtState.mode === "checkout"
      ? ctx.wtState.checkoutExisting
      : null;

  if (option.id === "term-wt" && existingWt) {
    return "Open new terminal";
  }
  if (option.id === "agent-here" || option.id === "agent-wt") {
    return ctx.selectedPreset ? `Start ${ctx.selectedPreset.name}` : option.title;
  }
  if (option.requiresFork) {
    if (disabledReasonForOption(option, ctx) !== null || !ctx.agentProvider) {
      return option.title;
    }
    if (!ctx.selectedPreset) {
      return `Fork ${ctx.agentProvider} chat`;
    }
    const targetCli = ctx.selectedPreset.session?.cli;
    return targetCli === ctx.agentProvider
      ? `Fork → ${ctx.selectedPreset.name}`
      : `Switch → ${ctx.selectedPreset.name}`;
  }
  return option.title;
}

export function subtitleForOption(
  option: TabLauncherOption,
  ctx: TabLauncherContext,
): string {
  const wtPrefix =
    ctx.inGitRepo &&
    ctx.wtState &&
    (option.id === "term-wt" || option.id === "agent-wt" || option.id === "fork-wt")
      ? wtSubtitlePrefix(ctx.wtState, ctx.wtTargets, option.id)
      : null;

  if (option.id === "term-wt" && wtPrefix) {
    return `${wtPrefix} · shell`;
  }

  if (option.id === "agent-here" || option.id === "agent-wt") {
    const eff = ctx.selectedPreset ?? ctx.inheritedPreset;
    if (eff?.session?.cli) {
      const sessionBits = formatPresetSession(eff);
      const shortModel = shortModelName(eff.session.model);
      if (option.id === "agent-here") {
        return sessionBits ? `${eff.session.cli} · ${sessionBits}` : eff.session.cli;
      }
      const prefix = wtPrefix ?? "Worktree";
      return shortModel ? `${prefix} · ${eff.session.cli} · ${shortModel}` : `${prefix} · ${eff.session.cli}`;
    }
    if (wtPrefix) {
      return `${wtPrefix} · default agent`;
    }
    return option.subtitle;
  }

  if (option.requiresFork && disabledReasonForOption(option, ctx) === null && ctx.agentProvider) {
    const src = ctx.agentProvider;
    const chosen = ctx.selectedPreset;
    const targetCli = chosen?.session?.cli;
    if (chosen && targetCli && targetCli !== src) {
      return option.id === "fork-wt" ? `${wtPrefix ?? "Worktree"} · ${src} → ${targetCli}` : `${src} → ${targetCli}`;
    }
    if (chosen && targetCli === src) {
      const sessionBits = formatPresetSession(chosen);
      const shortModel = shortModelName(chosen.session?.model ?? "");
      if (option.id === "fork-wt") {
        return `${wtPrefix ?? "Worktree"} · ${shortModel || src}`;
      }
      return sessionBits ? `${src} · ${sessionBits}` : src;
    }
    if (option.id === "fork-wt") {
      return wtPrefix
        ? `${wtPrefix} · ${ctx.canFork ? "fork" : "chat"}`
        : `Fresh worktree + ${src} ${ctx.canFork ? "fork" : "chat"}`;
    }
    return ctx.canFork ? `Branch ${src} chat here` : `Copy ${src} chat here`;
  }

  return option.subtitle;
}

export function badgeForOption(
  option: TabLauncherOption,
  ctx: TabLauncherContext,
): TransferMode | null {
  if (!option.requiresFork || disabledReasonForOption(option, ctx) !== null || !ctx.agentProvider) {
    return null;
  }
  const targetCli = ctx.selectedPreset ? ctx.selectedPreset.session?.cli : ctx.agentProvider;
  return resolveTransferMode(ctx.agentProvider, targetCli, ctx.cliCaps);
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
