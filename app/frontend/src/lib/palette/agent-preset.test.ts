import { describe, it, expect, vi } from "vitest";
import { buildAgentPresetActions } from "./agent-preset";

const PRESETS = [
  { name: "claude", description: "All roles on Claude", source: "shipped" },
  { name: "codex-review", source: "shipped" },
];

function scope(overrides: { current?: string; present?: boolean; load?: () => Promise<typeof PRESETS | undefined> } = {}) {
  return {
    current: undefined as string | undefined,
    present: true,
    load: () => Promise.resolve<typeof PRESETS | undefined>(PRESETS),
    onSet: vi.fn<(name: string) => void>(),
    onClear: vi.fn<() => void>(),
    ...overrides,
  };
}

describe("buildAgentPresetActions", () => {
  it("offers every Set action and no Clear while nothing is set", () => {
    const actions = buildAgentPresetActions({ presetsAvailable: true, group: scope(), workspace: scope(), tab: scope() });
    expect(actions.map((a) => a.label)).toEqual([
      "Group: Set Agent Preset…",
      "Workspace: Set Agent Preset…",
      "Tab: Set Agent Preset…",
    ]);
    expect(actions.map((a) => a.id)).toEqual(["group-set-agent-preset", "workspace-set-agent-preset", "tab-set-agent-preset"]);
  });

  it("adds Clear only for the entity that has a preset", () => {
    const actions = buildAgentPresetActions({
      presetsAvailable: true,
      group: scope({ current: "claude" }),
      workspace: scope(),
      tab: scope(),
    });
    expect(actions.map((a) => a.label)).toEqual([
      "Group: Set Agent Preset…",
      "Group: Clear Agent Preset",
      "Workspace: Set Agent Preset…",
      "Tab: Set Agent Preset…",
    ]);
  });

  it("offers Tab: Clear Agent Preset only while the current tab has its own preset", () => {
    const withOwn = buildAgentPresetActions({
      presetsAvailable: true,
      group: scope({ present: false }),
      workspace: scope({ present: false }),
      tab: scope({ current: "claude-codex" }),
    });
    expect(withOwn.map((a) => a.label)).toEqual(["Tab: Set Agent Preset…", "Tab: Clear Agent Preset"]);
    expect(withOwn.map((a) => a.id)).toEqual(["tab-set-agent-preset", "tab-clear-agent-preset"]);
    const without = buildAgentPresetActions({
      presetsAvailable: true,
      group: scope({ present: false }),
      workspace: scope({ present: false }),
      tab: scope(),
    });
    expect(without.map((a) => a.id)).not.toContain("tab-clear-agent-preset");
  });

  it("the tab chooser lists the presets plus none; each row sets that name on the tab and Clear fires onClear", async () => {
    const tab = scope({ current: "claude" });
    const actions = buildAgentPresetActions({ presetsAvailable: true, group: scope({ present: false }), workspace: scope({ present: false }), tab });
    const set = actions.find((a) => a.id === "tab-set-agent-preset")!;
    const rows = await (set.subList!.rows as () => Promise<Array<{ id: string; label: string; onSelect: () => void }>>)();
    expect(rows.map((r) => r.label)).toEqual(["claude", "codex-review", "none"]);
    expect(rows.map((r) => r.id)).toEqual(["tab-agent-preset-claude", "tab-agent-preset-codex-review", "tab-agent-preset-none"]);
    rows[1].onSelect();
    rows[2].onSelect();
    expect(tab.onSet.mock.calls).toEqual([["codex-review"], ["none"]]);
    actions.find((a) => a.id === "tab-clear-agent-preset")!.onSelect();
    expect(tab.onClear).toHaveBeenCalledTimes(1);
  });

  it("hides every Set action (Clear needs no gig) when gig lists no presets", () => {
    const actions = buildAgentPresetActions({
      presetsAvailable: false,
      group: scope({ current: "stale" }),
      workspace: scope({ current: "old" }),
      tab: scope({ current: "older" }),
    });
    expect(actions.map((a) => a.label)).toEqual(["Group: Clear Agent Preset", "Workspace: Clear Agent Preset", "Tab: Clear Agent Preset"]);
  });

  it("drops the tab's actions when there is no current tab", () => {
    const actions = buildAgentPresetActions({
      presetsAvailable: true,
      group: scope({ present: false }),
      workspace: scope({ present: false }),
      tab: scope({ present: false, current: "claude" }),
    });
    expect(actions).toEqual([]);
  });

  it("drops an entity's actions when it is absent (no current group)", () => {
    const actions = buildAgentPresetActions({
      presetsAvailable: true,
      group: scope({ present: false, current: "claude" }),
      workspace: scope(),
      tab: scope({ present: false }),
    });
    expect(actions.map((a) => a.label)).toEqual(["Workspace: Set Agent Preset…"]);
  });

  it("the chooser lists every preset plus none and each row sets that name", async () => {
    const group = scope();
    const [set] = buildAgentPresetActions({ presetsAvailable: true, group, workspace: scope({ present: false }), tab: scope({ present: false }) });
    const rows = await (set.subList!.rows as () => Promise<Array<{ label: string; description?: string; onSelect: () => void }>>)();
    expect(rows.map((r) => r.label)).toEqual(["claude", "codex-review", "none"]);
    expect(rows[2].description).toBe("no preset, even the machine default");
    rows[1].onSelect();
    rows[2].onSelect();
    expect(group.onSet.mock.calls).toEqual([["codex-review"], ["none"]]);
  });

  it("an unreadable list still offers none", async () => {
    const group = scope({ load: () => Promise.resolve(undefined) });
    const [set] = buildAgentPresetActions({ presetsAvailable: true, group, workspace: scope({ present: false }), tab: scope({ present: false }) });
    const rows = await (set.subList!.rows as () => Promise<Array<{ label: string }>>)();
    expect(rows.map((r) => r.label)).toEqual(["none"]);
  });

  it("Clear fires the entity's clear callback", () => {
    const workspace = scope({ current: "claude" });
    const actions = buildAgentPresetActions({ presetsAvailable: true, group: scope({ present: false }), workspace, tab: scope({ present: false }) });
    actions.find((a) => a.id === "workspace-clear-agent-preset")!.onSelect();
    expect(workspace.onClear).toHaveBeenCalledTimes(1);
  });
});
