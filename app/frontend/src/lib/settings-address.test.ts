import { describe, expect, it } from "vitest";
import {
  agentPresetAddress,
  agentPresetName,
  parseSettingsAddress,
  registrySettingKey,
  serializeSettingsAddress,
  settingsAnchorPath,
  SETTINGS_PLACES,
  validateAppLayoutSearch,
} from "./settings-address";

describe("settings address grammar", () => {
  it.each([
    ["general", SETTINGS_PLACES.general],
    ["appearance/theme", SETTINGS_PLACES.theme],
    ["appearance/zoom", SETTINGS_PLACES.zoom],
    ["appearance/terminal-font", SETTINGS_PLACES.terminalFont],
    ["agents/preset/night-shift", agentPresetAddress("night-shift")],
    ["agents/presets/new", SETTINGS_PLACES.newAgentPreset],
    ["hosts", SETTINGS_PLACES.hosts],
    ["hosts/list", SETTINGS_PLACES.hostsList],
    ["hosts/list/add", SETTINGS_PLACES.addHost],
    ["hosts/this-host", SETTINGS_PLACES.hostsThisHost],
    ["hosts/ssh-host", SETTINGS_PLACES.sshHost],
    ["hosts/mcp", SETTINGS_PLACES.mcp],
    ["hosts/openai-mcp", SETTINGS_PLACES.openaiMcp],
    ["shortcuts/quake-terminal", { tab: "shortcuts", section: "quake-terminal" }],
    ["all/gui.enabled", SETTINGS_PLACES.gui],
  ] as const)("round-trips %s", (value, expected) => {
    expect(parseSettingsAddress(value)).toEqual(expected);
    expect(serializeSettingsAddress(expected)).toBe(value);
  });

  it.each([
    ["remote", SETTINGS_PLACES.hosts],
    ["remote/other-hosts", SETTINGS_PLACES.hostsList],
    ["remote/this-host", SETTINGS_PLACES.hostsThisHost],
    ["remote/mcp", SETTINGS_PLACES.mcp],
    ["remote/openai-mcp", SETTINGS_PLACES.openaiMcp],
    ["general/ssh-host", SETTINGS_PLACES.sshHost],
    ["general/instance-name", SETTINGS_PLACES.hostsList],
  ] as const)("maps legacy %s to new Hosts address", (legacy, expected) => {
    expect(parseSettingsAddress(legacy)).toEqual(expected);
  });

  it.each([undefined, 42, false, "", "not-a-tab/section/item"])("normalizes %s to General", (value) => {
    expect(parseSettingsAddress(value)).toEqual(SETTINGS_PLACES.general);
  });

  it("round-trips a preset literally named new", () => {
    const named = agentPresetAddress("new");
    expect(serializeSettingsAddress(named)).toBe("agents/preset/new");
    expect(agentPresetName(parseSettingsAddress(serializeSettingsAddress(named)))).toBe("new");
    expect(agentPresetName(SETTINGS_PLACES.newAgentPreset)).toBeUndefined();
  });

  it("addresses the reserved opt-out and an empty name as the Presets list", () => {
    expect(agentPresetAddress("none")).toEqual(SETTINGS_PLACES.agentPresets);
    expect(agentPresetAddress("")).toEqual(SETTINGS_PLACES.agentPresets);
    expect(agentPresetAddress(undefined)).toEqual(SETTINGS_PLACES.agentPresets);
  });

  it("round-trips encoded item strings without aliasing other anchors", () => {
    const address = agentPresetAddress("night shift/blue");
    expect(serializeSettingsAddress(address)).toBe("agents/preset/night%20shift%2Fblue");
    expect(parseSettingsAddress(serializeSettingsAddress(address))).toEqual(address);
    expect(settingsAnchorPath(parseSettingsAddress("agents/presets%2Fnew"))).not.toBe(
      settingsAnchorPath(SETTINGS_PLACES.newAgentPreset),
    );
  });

  it("keeps malformed URI input safe instead of throwing", () => {
    expect(parseSettingsAddress("agents/preset/%E0%A4%A")).toEqual(agentPresetAddress("%E0%A4%A"));
  });

  it("keeps unknown segments but never resolves a partial place", () => {
    expect(parseSettingsAddress("agents/unknown/item")).toEqual({ tab: "agents", section: "unknown", item: "item" });
    expect(parseSettingsAddress("agents/preset/one/extra")).toEqual(SETTINGS_PLACES.agents);
    expect(parseSettingsAddress("agents//one")).toEqual(SETTINGS_PLACES.agents);
    expect(registrySettingKey(parseSettingsAddress("all/gui.enabled/extra"))).toBeUndefined();
    expect(registrySettingKey(SETTINGS_PLACES.gui)).toBe("gui.enabled");
  });
});

describe("app-layout settings search validation", () => {
  it("preserves string settings and normalizes present non-strings", () => {
    expect(validateAppLayoutSearch({ settings: "agents/preset/one" })).toEqual({
      settings: "agents/preset/one",
    });
    expect(validateAppLayoutSearch({ settings: "" })).toEqual({ settings: "" });
    expect(validateAppLayoutSearch({ settings: 4 })).toEqual({ settings: "general" });
    expect(validateAppLayoutSearch({ settings: false })).toEqual({ settings: "general" });
    expect(validateAppLayoutSearch({})).toEqual({});
  });
});
