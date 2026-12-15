import { describe, it, expect } from "vitest";
import {
  TAB_LAUNCHER_HOLD_MS,
  TAB_LAUNCHER_OPTIONS,
  TAB_LAUNCHER_TAP_GRACE_MS,
  computeSplitPreview,
  disabledReasonForOption,
  findParentSplitDir,
  initialMatrixSelection,
  moveMatrixSelection,
  optionAt,
  optionByKey,
  radialPiePath,
  subtitleForOption,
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
});
