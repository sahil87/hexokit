import { describe, it, expect, vi } from "vitest";
import type { FabAgentPreset, GigCli } from "@/api/client";
import { makeWindow } from "@/test-utils/fixtures";
import { buildForkWindowActions, buildSwitchAgentActions } from "./fork";

// buildForkWindowActions backs the palette fork pair wired in app.tsx — and,
// through the action ids, the `+ Tab` caret menu's Fork rows (which drop out
// whenever these ids are not registered).

const PRESETS: FabAgentPreset[] = [
  {
    name: "claude",
    description: "All roles on Claude",
    source: "shipped",
    session: { cli: "claude", model: "opus", effort: "high" },
  },
  {
    name: "codex",
    description: "All roles on Codex",
    source: "shipped",
    session: { cli: "codex", model: "gpt-6.3-astra", effort: "high" },
  },
  {
    name: "bare-custom",
    description: "Custom preset without session metadata",
    source: "user",
  },
];

const CLIS: GigCli[] = [
  { name: "claude", source: "shipped", can: { run: true, resume: true, fork: true, export: true, import: true, native: true } },
  { name: "codex", source: "shipped", can: { run: true, resume: false, fork: true, export: true, import: true, native: false } },
];

describe("buildForkWindowActions", () => {
  it("lists the pair, same-directory first, for a forkable or exportable agent window", () => {
    const forkable = buildForkWindowActions(makeWindow({ agentCanFork: true }), vi.fn());
    expect(forkable.map((a) => [a.id, a.label])).toEqual([
      ["fork-window", "Tab: Fork"],
      ["fork-window-worktree", "Tab: Fork in New Worktree"],
    ]);

    const exportOnly = buildForkWindowActions(
      makeWindow({ agentCanFork: false, agentCanExport: true, agentProvider: "agy" }),
      vi.fn(),
    );
    expect(exportOnly.map((a) => a.id)).toEqual(["fork-window", "fork-window-worktree"]);
  });

  it("routes each entry to its fork location", () => {
    const onFork = vi.fn();
    const [same, worktree] = buildForkWindowActions(makeWindow({ agentCanFork: true }), onFork);
    same.onSelect();
    worktree.onSelect();
    expect(onFork.mock.calls).toEqual([["checkout"], ["worktree"]]);
  });

  it("omits both on a window with no forkable or exportable agent (the flyout's canForkWindow gate)", () => {
    expect(buildForkWindowActions(makeWindow({}), vi.fn())).toEqual([]);
    expect(buildForkWindowActions(makeWindow({ agentCanFork: false }), vi.fn())).toEqual([]);
    // Parity with the flyout: a provider name without the server-derived
    // capability lists neither.
    expect(buildForkWindowActions(makeWindow({ agentProvider: "codex" }), vi.fn())).toEqual([]);
  });
});

describe("buildSwitchAgentActions", () => {
  it("omits actions when agentCanExport is falsy or presets are absent/empty", () => {
    const win = makeWindow({ agentCanFork: true, agentCanExport: false, agentProvider: "claude" });
    expect(buildSwitchAgentActions(win, { presets: PRESETS, clis: CLIS, onSwitch: vi.fn() })).toEqual([]);
    expect(
      buildSwitchAgentActions(makeWindow({ agentCanExport: true }), { presets: undefined, clis: CLIS, onSwitch: vi.fn() }),
    ).toEqual([]);
    expect(
      buildSwitchAgentActions(makeWindow({ agentCanExport: true }), { presets: [], clis: CLIS, onSwitch: vi.fn() }),
    ).toEqual([]);
  });

  it("registers Tab: Switch Agent… and worktree variant with session + transfer mode rows", () => {
    const onSwitch = vi.fn();
    const win = makeWindow({ agentCanExport: true, agentProvider: "claude" });
    const actions = buildSwitchAgentActions(win, { presets: PRESETS, clis: CLIS, onSwitch });

    expect(actions.map((a) => [a.id, a.label])).toEqual([
      ["switch-agent-window", "Tab: Switch Agent…"],
      ["switch-agent-window-worktree", "Tab: Switch Agent in New Worktree…"],
    ]);

    const sameRows = actions[0].subList?.rows;
    expect(Array.isArray(sameRows)).toBe(true);
    if (!Array.isArray(sameRows)) return;

    expect(sameRows.map((r) => [r.label, r.description])).toEqual([
      ["claude", "claude · opus · high · native"],
      ["codex", "codex · gpt-6.3-astra · high · canonical"],
      ["bare-custom", "Custom preset without session metadata"],
    ]);

    sameRows[1].onSelect();
    expect(onSwitch).toHaveBeenCalledWith("checkout", "codex");

    const wtRows = actions[1].subList?.rows;
    if (!Array.isArray(wtRows)) return;
    wtRows[0].onSelect();
    expect(onSwitch).toHaveBeenCalledWith("worktree", "claude");
  });
});
