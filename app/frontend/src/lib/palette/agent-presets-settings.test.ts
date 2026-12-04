import { agentPresetAddress, SETTINGS_PLACES } from "@/lib/settings-address";
import { describe, it, expect, vi } from "vitest";
import type { FabAgentPreset } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";
import { buildPresetSettingsActions } from "./agent-presets-settings";

async function subRows(action: PaletteAction): Promise<PaletteAction[]> {
  const rows = action.subList!.rows;
  return typeof rows === "function" ? rows() : rows;
}

const PRESETS: FabAgentPreset[] = [
  { name: "claude", description: "All on Claude", source: "shipped" },
  { name: "night-shift", description: "Overnight", source: "user" },
];

function build() {
  const open = vi.fn();
  const actions = buildPresetSettingsActions({ open, load: async () => PRESETS, available: true });
  return { open, actions, byId: (id: string) => actions.find((a) => a.id === id)! };
}

describe("buildPresetSettingsActions", () => {
  it("registers the entries with the documented labels", () => {
    expect(build().actions.map((a) => a.label)).toEqual([
      "Settings: Agent presets",
      "Settings: New agent preset…",
      "Settings: Edit agent preset…",
      "Settings: Duplicate agent preset…",
      "Settings: Rename agent preset…",
      "Settings: Delete agent preset…",
      "Settings: Refresh agent models",
    ]);
  });

  it("opens the list or New form by address and records no one-shot intent", () => {
    const { open, byId } = build();
    byId("settings-agent-presets").onSelect();
    byId("settings-new-agent-preset").onSelect();
    expect(open.mock.calls).toEqual([
      [SETTINGS_PLACES.agentPresets],
      [SETTINGS_PLACES.newAgentPreset],
    ]);
  });

  it("opens Agents with a one-shot model refresh intent", () => {
    const { open, byId } = build();
    byId("settings-refresh-agent-models").onSelect();
    expect(open).toHaveBeenCalledWith(SETTINGS_PLACES.agents, { action: "refresh-models" });
  });

  it("Edit agent preset offers a named-address route for keyboard users", async () => {
    const { open, byId } = build();
    const rows = await subRows(byId("settings-edit-agent-preset"));
    expect(rows.map((row) => row.label)).toEqual(["claude", "night-shift"]);
    rows[1].onSelect();
    expect(open).toHaveBeenCalledWith(agentPresetAddress("night-shift"));
  });

  it("Duplicate lists every preset; Rename and Delete only the ones you can change", async () => {
    const { byId } = build();
    const names = async (id: string) => (await subRows(byId(id))).map((r) => r.label);
    expect(await names("settings-duplicate-agent-preset")).toEqual(["claude", "night-shift"]);
    expect(await names("settings-rename-agent-preset")).toEqual(["night-shift"]);
    expect(await names("settings-delete-agent-preset")).toEqual(["night-shift"]);
  });

  it("a sub-step pick opens that preset's form or confirm — it never writes", async () => {
    const { open, byId } = build();
    for (const action of ["duplicate", "rename", "delete"] as const) {
      const rows = await subRows(byId(`settings-${action}-agent-preset`));
      rows.find((r) => r.label === "night-shift")!.onSelect();
      expect(open).toHaveBeenLastCalledWith(
        agentPresetAddress("night-shift"),
        { action, name: "night-shift" },
      );
    }
  });

  it("a repo-source preset is read-only: Rename and Delete never list it", async () => {
    const actions = buildPresetSettingsActions({
      open: vi.fn(),
      available: true,
      load: async () => [...PRESETS, { name: "from-repo", source: "repo" }],
    });
    const names = async (id: string) => (await subRows(actions.find((a) => a.id === id)!)).map((r) => r.label);
    expect(await names("settings-duplicate-agent-preset")).toEqual(["claude", "night-shift", "from-repo"]);
    expect(await names("settings-rename-agent-preset")).toEqual(["night-shift"]);
  });

  it("offers an empty sub-step when gig lists no presets", async () => {
    const actions = buildPresetSettingsActions({ open: vi.fn(), load: async () => undefined, available: true });
    expect(await subRows(actions[2])).toEqual([]);
  });

  it("registers nothing when gig is not installed", () => {
    expect(buildPresetSettingsActions({ open: vi.fn(), load: async () => undefined, available: false })).toEqual([]);
  });
});
