import { beforeEach, describe, expect, it, vi } from "vitest";
import { getGigPresets, type FabAgentPreset, type GigCli, type GigPresetsDocument } from "@/api/client";
import {
  buildAgentPresetChoices,
  displayAgentPresetName,
  loadMachineAgentPresetInfo,
  invalidateMachineAgentPresets,
  loadMachineAgentPresets,
  presetKindWord,
  resolveAgentPreset,
  resetAgentPresetCache,
} from "./agent-presets";

vi.mock("@/api/client", () => ({ getGigPresets: vi.fn() }));

const PRESETS: FabAgentPreset[] = [
  {
    name: "claude",
    description: "All roles on Claude",
    source: "shipped",
    session: { cli: "claude", model: "opus", effort: "high" },
  },
  {
    name: "codex-review",
    description: "Only review on Codex",
    source: "user",
    session: { cli: "codex", model: "gpt-6.3-astra", effort: "high" },
  },
  { name: "codex-workers", source: "user" },
];

const CLIS: GigCli[] = [
  {
    name: "claude",
    source: "shipped",
    can: { run: true, effort: ["low", "high"], resume: true, fork: true, export: true, import: true, native: true },
  },
  {
    name: "agy",
    source: "shipped",
    can: { run: true, resume: false, fork: false, export: true, import: false, native: false },
  },
];

function gigDocument(machineDefault: string, warnings?: string[], clis: GigCli[] = CLIS): GigPresetsDocument {
  return {
    installed: true,
    presets: PRESETS.map((p) => ({ ...p, default: p.name === machineDefault })),
    machine_default: machineDefault,
    roles: [],
    clis,
    warnings,
  };
}

beforeEach(() => {
  resetAgentPresetCache();
  vi.mocked(getGigPresets).mockReset();
});

describe("loadMachineAgentPresetInfo", () => {
  it("returns gig's list, session metadata, clis, and default from one cached read", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDocument("claude"));

    await expect(loadMachineAgentPresetInfo()).resolves.toEqual({
      presets: PRESETS,
      clis: CLIS,
      machineDefault: "claude",
    });
    await expect(loadMachineAgentPresets()).resolves.toEqual(PRESETS);
    expect(getGigPresets).toHaveBeenCalledTimes(1);
  });

  it("never reads fab's config for the machine default", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDocument("codex-review"));
    const info = await loadMachineAgentPresetInfo();
    expect(info.machineDefault).toBe("codex-review");
  });

  it("treats an empty machine_default as unset", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDocument(""));
    await expect(loadMachineAgentPresetInfo()).resolves.toEqual({
      presets: PRESETS,
      clis: CLIS,
      machineDefault: undefined,
    });
  });

  it("degrades to empty info when gig is absent or the read fails", async () => {
    vi.mocked(getGigPresets).mockResolvedValueOnce({ installed: false });
    await expect(loadMachineAgentPresetInfo()).resolves.toEqual({});
    await expect(loadMachineAgentPresets()).resolves.toBeUndefined();

    resetAgentPresetCache();
    vi.mocked(getGigPresets).mockRejectedValueOnce(new Error("offline"));
    await expect(loadMachineAgentPresetInfo()).resolves.toEqual({});
  });

  it("invalidate forces the next read to hit gig again", async () => {
    vi.mocked(getGigPresets).mockResolvedValue(gigDocument("claude"));
    await loadMachineAgentPresetInfo();
    invalidateMachineAgentPresets();
    await loadMachineAgentPresetInfo();
    expect(getGigPresets).toHaveBeenCalledTimes(2);
  });
});

describe("resolveAgentPreset", () => {
  it.each([
    [{ own: "codex-review", group: "codex-workers", workspace: "claude", machineDefault: "claude" }, { name: "codex-review", source: "set here" }],
    [{ group: "codex-workers", workspace: "claude", machineDefault: "claude" }, { name: "codex-workers", source: "from group" }],
    [{ workspace: "codex-workers", machineDefault: "claude" }, { name: "codex-workers", source: "from workspace" }],
    [{ machineDefault: "claude" }, { name: "claude", source: "machine default" }],
    [{}, { name: undefined, source: "gig's defaults" }],
    [{ own: "", group: "", workspace: "", machineDefault: "" }, { name: undefined, source: "gig's defaults" }],
    [{ own: "none", group: "claude", workspace: "claude" }, { name: "none", source: "set here" }],
    [{ group: "none", workspace: "claude", machineDefault: "claude" }, { name: "none", source: "from group" }],
    [{ workspace: "none", machineDefault: "claude" }, { name: "none", source: "from workspace" }],
    [{ machineDefault: "none" }, { name: "none", source: "machine default" }],
  ])("resolves %j", (args, expected) => {
    expect(resolveAgentPreset(args)).toEqual(expected);
  });

  it("a group without a preset leaves the old workspace → machine default ladder unchanged", () => {
    expect(resolveAgentPreset({ workspace: "claude", machineDefault: "codex-review" })).toEqual({ name: "claude", source: "from workspace" });
  });
});

describe("preset display and choices", () => {
  it.each([
    [{ own: "codex-review" }, "codex-review"],
    [{ own: "old-preset" }, "old-preset (unknown)"],
    [{ own: "none" }, "none (no preset)"],
    [{ group: "codex-workers" }, "codex-workers"],
    [{ workspace: "codex-workers" }, "codex-workers"],
    [{ machineDefault: "claude" }, "claude"],
    [{}, "none"],
  ])("renders the effective display name for %j", (args, expected) => {
    expect(displayAgentPresetName(resolveAgentPreset(args).name, PRESETS)).toBe(expected);
  });

  it("builds inherit, grouped presets and none with side-card descriptions and the current choice", () => {
    const choices = buildAgentPresetChoices({
      presets: PRESETS,
      inherited: resolveAgentPreset({ workspace: "codex-workers" }),
    });

    expect(
      choices.map(({ value, label, group, description, hint, checked }) => ({ value, label, group, description, hint, checked })),
    ).toEqual([
      { value: null, label: "inherit", group: "inherit", description: undefined, hint: "→ codex-workers · workspace", checked: true },
      { value: "claude", label: "claude", group: "built-in", description: "All roles on Claude", hint: undefined, checked: false },
      { value: "codex-review", label: "codex-review", group: "custom", description: "Only review on Codex", hint: undefined, checked: false },
      { value: "codex-workers", label: "codex-workers", group: "custom", description: undefined, hint: undefined, checked: false },
      { value: "none", label: "none", group: "none", description: undefined, hint: "not even the default", checked: false },
    ]);
  });

  it("orders Built-in, Repo, Custom regardless of gig's list order and keeps gig's order inside a group", () => {
    const mixed: FabAgentPreset[] = [
      { name: "zeta", source: "user" },
      { name: "alpha", source: "repo" },
      { name: "omega", source: "shipped" },
      { name: "beta", source: "user" },
      { name: "delta", source: "shipped" },
      { name: "weird", source: "something-new" },
    ];
    const choices = buildAgentPresetChoices({ presets: mixed, inherited: resolveAgentPreset({}) });
    expect(choices.map((choice) => `${choice.group}:${choice.label}`)).toEqual([
      "inherit:inherit",
      "built-in:omega",
      "built-in:delta",
      "repo:alpha",
      "repo:weird",
      "custom:zeta",
      "custom:beta",
      "none:none",
    ]);
  });

  it("spells each kind for the Settings badges and labels", () => {
    expect(["shipped", "user", "repo", "project"].map(presetKindWord)).toEqual(["built-in", "custom", "repo", "repo"]);
  });

  it("has no Repo group when no repo-source preset is listed", () => {
    const choices = buildAgentPresetChoices({ presets: PRESETS, inherited: resolveAgentPreset({}) });
    expect(choices.some((choice) => choice.group === "repo")).toBe(false);
  });

  it("uses gig's defaults in the inherit hint", () => {
    const [inherit] = buildAgentPresetChoices({ presets: PRESETS, inherited: resolveAgentPreset({}) });
    expect(inherit.hint).toBe("→ none · gig's defaults");
  });

  it.each([
    [{ group: "codex-review", workspace: "claude", machineDefault: "claude" }, "→ codex-review · group"],
    [{ workspace: "codex-workers", machineDefault: "claude" }, "→ codex-workers · workspace"],
    [{ machineDefault: "claude" }, "→ claude · machine default"],
  ])("the tab chooser's inherit hint reads the ladder below the tab: %j", (args, expected) => {
    const [inherit] = buildAgentPresetChoices({ presets: PRESETS, inherited: resolveAgentPreset(args) });
    expect(inherit.hint).toBe(expected);
  });

  it.each(["codex-review", "none"])("marks the own value %s", (own) => {
    const choices = buildAgentPresetChoices({ presets: PRESETS, own, inherited: resolveAgentPreset({}) });
    expect(choices.filter((choice) => choice.checked).map((choice) => choice.value)).toEqual([own]);
  });

  it("marks nothing for an unknown own value", () => {
    const choices = buildAgentPresetChoices({ presets: PRESETS, own: "old-preset", inherited: resolveAgentPreset({}) });
    expect(choices.some((choice) => choice.checked)).toBe(false);
  });
});
