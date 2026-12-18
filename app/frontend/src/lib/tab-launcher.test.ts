import { describe, it, expect } from "vitest";
import type { FabAgentPreset, GigCli, WtTargetsResponse } from "@/api/client";
import {
  TAB_LAUNCHER_HOLD_MS,
  TAB_LAUNCHER_OPTIONS,
  TAB_LAUNCHER_TAP_GRACE_MS,
  badgeForOption,
  buildCliCapsMap,
  buildWtLaunchPayload,
  computeSplitPreview,
  disabledReasonForOption,
  findParentSplitDir,
  formatHeadLabel,
  formatPresetSession,
  initialMatrixSelection,
  initialWtState,
  isPrQueryPrefix,
  moveMatrixSelection,
  optionAt,
  optionByKey,
  parsePrQuery,
  radialPiePath,
  resolveTransferMode,
  sanitizeNewBranchName,
  shortModelName,
  subtitleForOption,
  titleForOption,
  wtColumn2Header,
  wtPillLabel,
  wtSubtitlePrefix,
  type TabLauncherContext,
} from "./tab-launcher";
import type { Layout } from "./surface-layout";

const FULL_CTX: TabLauncherContext = {
  inGitRepo: true,
  canFork: true,
  splitAvailable: true,
};

describe("tab-launcher model", () => {
  it("exports expected timing constants and 2×3 matrix options", () => {
    expect(TAB_LAUNCHER_TAP_GRACE_MS).toBe(180);
    expect(TAB_LAUNCHER_HOLD_MS).toBe(700);
    expect(TAB_LAUNCHER_OPTIONS).toHaveLength(6);
    expect(optionAt(0, 0)?.id).toBe("term-here");
    expect(optionAt(0, 1)?.id).toBe("agent-here");
    expect(optionAt(0, 2)?.id).toBe("fork-here");
    expect(optionAt(1, 0)?.id).toBe("term-wt");
    expect(optionAt(1, 1)?.id).toBe("agent-wt");
    expect(optionAt(1, 2)?.id).toBe("fork-wt");
    expect(optionByKey("4")?.id).toBe("term-wt");
  });

  it("enforces context gating with git precedence over fork on fork-wt", () => {
    const forkHere = optionAt(0, 2)!;
    const termWt = optionAt(1, 0)!;
    const forkWt = optionAt(1, 2)!;

    expect(disabledReasonForOption(forkHere, FULL_CTX)).toBeNull();
    expect(disabledReasonForOption(forkHere, { ...FULL_CTX, canFork: false })).toBe("no active agent");
    expect(disabledReasonForOption(termWt, { ...FULL_CTX, inGitRepo: false })).toBe("not a git repo");
    expect(
      disabledReasonForOption(forkWt, { inGitRepo: false, canFork: false, splitAvailable: true }),
    ).toBe("not a git repo");
    expect(
      disabledReasonForOption(forkWt, { inGitRepo: true, canFork: false, splitAvailable: true }),
    ).toBe("no active agent");
    // Non-forkable tracked agents name the provider instead of claiming "no active agent".
    for (const provider of ["agy", "copilot", "gemini", "kimi", "opencode"]) {
      expect(
        disabledReasonForOption(forkHere, {
          inGitRepo: true,
          canFork: false,
          splitAvailable: true,
          agentProvider: provider,
        }),
      ).toBe(`${provider} cannot fork`);
      expect(
        disabledReasonForOption(forkWt, {
          inGitRepo: false,
          canFork: false,
          splitAvailable: true,
          agentProvider: provider,
        }),
      ).toBe("not a git repo");
    }
    // Live agent process without a verified session ref reports untracked session.
    expect(
      disabledReasonForOption(forkHere, {
        inGitRepo: true,
        canFork: false,
        splitAvailable: true,
        agentPaneAvailable: true,
      }),
    ).toBe("session not tracked");
    // Forkable agents show agent-aware subtitles when enabled.
    for (const provider of ["claude", "codex", "pi"]) {
      const ctx: TabLauncherContext = {
        inGitRepo: true,
        canFork: true,
        splitAvailable: true,
        agentProvider: provider,
      };
      expect(disabledReasonForOption(forkHere, ctx)).toBeNull();
      expect(disabledReasonForOption(forkWt, ctx)).toBeNull();
      expect(subtitleForOption(forkHere, ctx)).toBe(`Branch ${provider} chat here`);
      expect(subtitleForOption(forkWt, ctx)).toBe(`Fresh worktree + ${provider} fork`);
    }
  });

  it("navigates vertically with wrap and skips disabled cells", () => {
    const noForkCtx: TabLauncherContext = { inGitRepo: true, canFork: false, splitAvailable: true };
    expect(initialMatrixSelection()).toEqual({ col: 0, row: 0 });
    expect(moveMatrixSelection(0, 0, 0, 1, noForkCtx)).toEqual({ col: 0, row: 1 });
    // Row 2 (fork-here) is disabled, so moving down from row 1 wraps to row 0.
    expect(moveMatrixSelection(0, 1, 0, 1, noForkCtx)).toEqual({ col: 0, row: 0 });
    // Moving up from row 0 wraps over disabled row 2 to row 1.
    expect(moveMatrixSelection(0, 0, 0, -1, noForkCtx)).toEqual({ col: 0, row: 1 });
  });

  it("navigates horizontally and stays put when target column is entirely disabled", () => {
    const noGitCtx: TabLauncherContext = { inGitRepo: false, canFork: true, splitAvailable: true };
    expect(moveMatrixSelection(0, 1, 1, 0, FULL_CTX)).toEqual({ col: 1, row: 1 });
    expect(moveMatrixSelection(1, 1, -1, 0, FULL_CTX)).toEqual({ col: 0, row: 1 });
    // Target column disabled when !inGitRepo.
    expect(moveMatrixSelection(0, 1, 1, 0, noGitCtx)).toEqual({ col: 0, row: 1 });
  });

  it("computeSplitPreview picks horizontal split for wide tiles, vertical for tall tiles, and refuses below 150×100", () => {
    const single: Layout = { leaf: "tty" };

    const wide = computeSplitPreview(single, "tty", { x: 0, y: 0, w: 1000, h: 600 });
    expect(wide.fits).toBe(true);
    if (wide.fits) {
      expect(wide.dir).toBe("h");
      expect(wide.targetRect.x).toBeGreaterThan(490);
      expect(wide.targetRect.w).toBeCloseTo(497, 1);
      expect(wide.targetRect.h).toBe(600);
    }

    const tall = computeSplitPreview(single, "tty", { x: 0, y: 0, w: 340, h: 600 });
    expect(tall.fits).toBe(true);
    if (tall.fits) {
      expect(tall.dir).toBe("v");
      expect(tall.targetRect.y).toBeGreaterThan(290);
      expect(tall.targetRect.w).toBe(340);
      expect(tall.targetRect.h).toBeCloseTo(297, 1);
    }

    const tiny = computeSplitPreview(single, "tty", { x: 0, y: 0, w: 260, h: 180 });
    expect(tiny).toEqual({ fits: false });
  });

  it("findParentSplitDir locates the split direction enclosing a foreign tty leaf", () => {
    const nested: Layout = {
      dir: "h",
      children: [
        { leaf: "tty" },
        { dir: "v", children: [{ leaf: "code" }, { leaf: "tty", home: "@9" }] },
      ],
    };
    expect(findParentSplitDir(nested, "@9")).toBe("v");
    expect(findParentSplitDir(nested, "@99")).toBeNull();
  });

  it("radialPiePath generates empty, arc, and full circle paths cleanly", () => {
    expect(radialPiePath(0, 38, 38, 30)).toBe("");
    const half = radialPiePath(0.5, 38, 38, 30);
    expect(half).toContain("M 38 38 L 38 8 A 30 30 0 0 1");
    const threeQuarters = radialPiePath(0.75, 38, 38, 30);
    expect(threeQuarters).toContain("A 30 30 0 1 1");
    const full = radialPiePath(1, 38, 38, 30);
    expect(full).toContain("A 30 30 0 1 1 38 68 A 30 30 0 1 1 38 8 Z");
  });

  it("resolves CLI capabilities and transfer fidelity modes", () => {
    const clis: GigCli[] = [
      {
        name: "claude",
        source: "shipped",
        can: { run: true, resume: true, fork: true, export: true, import: true, native: true },
      },
      {
        name: "codex",
        source: "shipped",
        can: { run: true, resume: false, fork: true, export: true, import: true, native: false },
      },
      {
        name: "agy",
        source: "shipped",
        can: { run: true, resume: false, fork: false, export: true, import: false, native: false },
      },
      {
        name: "gemini",
        source: "shipped",
        can: { run: true, resume: false, fork: false, export: false, import: false, native: false },
      },
    ];
    const caps = buildCliCapsMap(clis);

    expect(resolveTransferMode("claude", "claude", caps)).toBe("native");
    expect(resolveTransferMode("claude", "codex", caps)).toBe("canonical");
    expect(resolveTransferMode("claude", "agy", caps)).toBe("prompt");
    expect(resolveTransferMode("agy", "codex", caps)).toBe("canonical");
    expect(resolveTransferMode("agy", "agy", caps)).toBe("prompt");
    expect(resolveTransferMode("gemini", "codex", caps)).toBeNull();
    expect(resolveTransferMode("claude", "unknown-cli", caps)).toBeNull();
    expect(resolveTransferMode(undefined, "codex", caps)).toBeNull();
  });

  it("widens Row 2 gate for canExport and separates Auto vs explicit preset failure copy", () => {
    const forkHere = optionAt(0, 2)!;
    const forkWt = optionAt(1, 2)!;
    const codexPreset: FabAgentPreset = {
      name: "codex",
      source: "shipped",
      session: { cli: "codex", model: "gpt-6.3-astra", effort: "high" },
    };

    expect(
      disabledReasonForOption(forkHere, {
        inGitRepo: true,
        canFork: false,
        canExport: true,
        splitAvailable: true,
        agentProvider: "agy",
      }),
    ).toBeNull();
    expect(
      disabledReasonForOption(forkWt, {
        inGitRepo: true,
        canFork: false,
        canExport: true,
        splitAvailable: true,
        agentProvider: "agy",
        selectedPreset: codexPreset,
      }),
    ).toBeNull();

    expect(
      disabledReasonForOption(forkHere, {
        inGitRepo: true,
        canFork: false,
        canExport: false,
        splitAvailable: true,
        agentProvider: "gemini",
      }),
    ).toBe("gemini cannot fork");
    expect(
      disabledReasonForOption(forkHere, {
        inGitRepo: true,
        canFork: false,
        canExport: false,
        splitAvailable: true,
        agentProvider: "gemini",
        selectedPreset: codexPreset,
      }),
    ).toBe("gemini cannot export");

    expect(
      disabledReasonForOption(forkHere, {
        inGitRepo: true,
        canFork: true,
        canExport: false,
        splitAvailable: true,
        agentProvider: "claude",
      }),
    ).toBeNull();
    expect(
      disabledReasonForOption(forkHere, {
        inGitRepo: true,
        canFork: true,
        canExport: false,
        splitAvailable: true,
        agentProvider: "claude",
        selectedPreset: codexPreset,
      }),
    ).toBe("claude cannot export");
  });

  it("computes shortModelName, formatPresetSession, dynamic Row 1/2 titles, subtitles, and badges", () => {
    expect(shortModelName("google-vertex/gemini-4-neon")).toBe("gemini-4-neon");
    expect(shortModelName("opus")).toBe("opus");
    expect(shortModelName("")).toBe("");

    const inherited: FabAgentPreset = {
      name: "opus-codex-kimi",
      source: "user",
      session: { cli: "claude", model: "opus", effort: "high" },
    };
    const sameCliPreset: FabAgentPreset = {
      name: "fable-codex-kimi",
      source: "user",
      session: { cli: "claude", model: "claude-fable-5-2", effort: "high" },
    };
    const crossCliPreset: FabAgentPreset = {
      name: "pi-gemini",
      source: "shipped",
      session: { cli: "pi", model: "google-vertex/gemini-4-neon", effort: "high" },
    };
    const agyPreset: FabAgentPreset = {
      name: "antigravity",
      source: "shipped",
      session: { cli: "agy", model: "gemini-4-neon", effort: "high" },
    };
    expect(formatPresetSession(crossCliPreset)).toBe("gemini-4-neon · high");
    expect(formatPresetSession({ name: "bare", source: "user" })).toBe("");

    const caps = buildCliCapsMap([
      { name: "claude", source: "shipped", can: { run: true, resume: true, fork: true, export: true, import: true, native: true } },
      { name: "pi", source: "shipped", can: { run: true, resume: true, fork: true, export: true, import: true, native: false } },
      { name: "agy", source: "shipped", can: { run: true, resume: false, fork: false, export: true, import: false, native: false } },
    ]);

    const termHere = optionAt(0, 0)!;
    const agentHere = optionAt(0, 1)!;
    const agentWt = optionAt(1, 1)!;
    const forkHere = optionAt(0, 2)!;
    const forkWt = optionAt(1, 2)!;

    const autoCtx: TabLauncherContext = {
      inGitRepo: true,
      canFork: true,
      canExport: true,
      splitAvailable: true,
      agentProvider: "claude",
      selectedPreset: null,
      inheritedPreset: inherited,
      cliCaps: caps,
    };
    expect(titleForOption(termHere, autoCtx)).toBe("Start new terminal");
    expect(titleForOption(agentHere, autoCtx)).toBe("Start new agent");
    expect(subtitleForOption(agentHere, autoCtx)).toBe("claude · opus · high");
    expect(subtitleForOption(agentWt, autoCtx)).toBe("Worktree · claude · opus");
    expect(titleForOption(forkHere, autoCtx)).toBe("Fork claude chat");
    expect(badgeForOption(forkHere, autoCtx)).toBe("native");
    expect(badgeForOption(agentHere, autoCtx)).toBeNull();

    const agyAutoCtx: TabLauncherContext = {
      inGitRepo: true,
      canFork: false,
      canExport: true,
      splitAvailable: true,
      agentProvider: "agy",
      selectedPreset: null,
      inheritedPreset: inherited,
      cliCaps: caps,
    };
    expect(subtitleForOption(forkHere, agyAutoCtx)).toBe("Copy agy chat here");
    expect(subtitleForOption(forkWt, agyAutoCtx)).toBe("Fresh worktree + agy chat");
    expect(badgeForOption(forkHere, agyAutoCtx)).toBe("prompt");

    const sameCtx: TabLauncherContext = { ...autoCtx, selectedPreset: sameCliPreset };
    expect(titleForOption(agentHere, sameCtx)).toBe("Start fable-codex-kimi");
    expect(subtitleForOption(agentHere, sameCtx)).toBe("claude · claude-fable-5-2 · high");
    expect(titleForOption(forkHere, sameCtx)).toBe("Fork → fable-codex-kimi");
    expect(subtitleForOption(forkHere, sameCtx)).toBe("claude · claude-fable-5-2 · high");
    expect(subtitleForOption(forkWt, sameCtx)).toBe("Worktree · claude-fable-5-2");
    expect(badgeForOption(forkHere, sameCtx)).toBe("native");

    const crossCtx: TabLauncherContext = { ...autoCtx, selectedPreset: crossCliPreset };
    expect(titleForOption(agentWt, crossCtx)).toBe("Start pi-gemini");
    expect(subtitleForOption(agentWt, crossCtx)).toBe("Worktree · pi · gemini-4-neon");
    expect(titleForOption(forkHere, crossCtx)).toBe("Switch → pi-gemini");
    expect(subtitleForOption(forkHere, crossCtx)).toBe("claude → pi");
    expect(subtitleForOption(forkWt, crossCtx)).toBe("Worktree · claude → pi");
    expect(badgeForOption(forkHere, crossCtx)).toBe("canonical");

    const promptCtx: TabLauncherContext = { ...autoCtx, selectedPreset: agyPreset };
    expect(badgeForOption(forkWt, promptCtx)).toBe("prompt");
  });

  it("models uniform HEAD default, HEAD (<branch>) formatting, existing-WT reuse (2a), PR detector, and explicit modes", () => {
    const targets: WtTargetsResponse = {
      inGitRepo: true,
      repoRoot: "/home/u/repo.worktrees/arctic-treefrog",
      head: { branch: "arctic-treefrog", sha: "a91c4e2", detached: false, ahead: 3, behind: 1 },
      defaultBase: "origin/main",
      branches: [],
      tags: [{ name: "v3.26.0", sha: "1c77f04" }],
      prs: [],
    };
    const autoState = initialWtState(targets);
    expect(autoState.explicit).toBe(false);
    expect(autoState.mode).toBe("base");
    expect(autoState.baseRef).toBe("HEAD");
    expect(autoState.fetch).toBe(false);
    expect(formatHeadLabel(targets)).toBe("HEAD (arctic-treefrog)");
    expect(wtPillLabel(autoState, targets)).toBe("HEAD (arctic-treefrog)");
    expect(wtColumn2Header(autoState)).toBe("New worktree");

    // Uniform HEAD default: cards 4, 5, and 6 all send empty worktree opts under Auto.
    expect(buildWtLaunchPayload(autoState)).toEqual({
      where: "worktree",
      opts: {},
    });
    expect(wtSubtitlePrefix(autoState, targets)).toBe("HEAD (arctic-treefrog)");

    // Detached HEAD shows short SHA; unloaded / non-git targets fall back to bare "HEAD".
    const detachedTargets: WtTargetsResponse = {
      ...targets,
      head: { branch: "", sha: "a91c4e2", detached: true, ahead: 0, behind: 0 },
    };
    expect(formatHeadLabel(detachedTargets)).toBe("HEAD (a91c4e2)");
    expect(wtPillLabel(autoState, detachedTargets)).toBe("HEAD (a91c4e2)");
    expect(formatHeadLabel(null)).toBe("HEAD");
    expect(wtPillLabel(autoState, null)).toBe("HEAD");
    expect(formatHeadLabel({ ...targets, inGitRepo: false })).toBe("HEAD");

    // Explicit remote base shows ref + fetch mark.
    const remoteBaseState = {
      ...autoState,
      explicit: true,
      baseRef: "origin/main",
      fetch: true,
    };
    expect(wtPillLabel(remoteBaseState, targets)).toBe("origin/main ↻");
    expect(wtSubtitlePrefix(remoteBaseState, targets)).toBe("origin/main ↻");
    expect(buildWtLaunchPayload(remoteBaseState)).toEqual({
      where: "worktree",
      opts: { worktreeBase: "origin/main", worktreeFetch: true },
    });

    // 2a: existing worktree checkout reuse.
    const reuseState = {
      ...autoState,
      explicit: true,
      mode: "checkout" as const,
      checkoutBranch: "feat/a",
      checkoutExisting: { name: "calm-badger", path: "/home/u/repo.worktrees/calm-badger" },
    };
    expect(wtPillLabel(reuseState, targets)).toBe("in calm-badger");
    expect(wtColumn2Header(reuseState)).toBe("Existing WT · calm-badger");
    expect(buildWtLaunchPayload(reuseState)).toEqual({
      where: "checkout",
      cwd: "/home/u/repo.worktrees/calm-badger",
    });

    // Explicit PR, Temp, and Base with branch + noInit.
    expect(
      buildWtLaunchPayload({ ...autoState, explicit: true, mode: "pr", prNumber: "1421", noInit: true }),
    ).toEqual({
      where: "worktree",
      opts: { worktreePr: "1421", worktreeNoInit: true },
    });
    expect(
      buildWtLaunchPayload({
        ...autoState,
        explicit: true,
        mode: "temp",
        tempRef: "v3.26.0",
        fetch: true,
        tempInit: true,
      }),
    ).toEqual({
      where: "worktree",
      opts: { worktreeTemp: "v3.26.0", worktreeFetch: true, worktreeInit: true },
    });
    expect(
      buildWtLaunchPayload({
        ...autoState,
        explicit: true,
        mode: "base",
        baseRef: "HEAD",
        fetch: false,
        newBranch: "feat my branch..",
        noInit: true,
      }),
    ).toEqual({
      where: "worktree",
      opts: { worktreeBase: "HEAD", worktreeBranch: "feat-my-branch", worktreeNoInit: true },
    });

    // PR query & branch sanitizer helpers.
    expect(isPrQueryPrefix("#1")).toBe(true);
    expect(isPrQueryPrefix("feat")).toBe(false);
    expect(parsePrQuery("#1421")).toBe("1421");
    expect(parsePrQuery("#0")).toBeNull();
    expect(sanitizeNewBranchName("..feat/foo bar..")).toBe("feat/foo-bar");
  });
});
