import { describe, expect, it } from "vitest";
import {
  parseSettingsAddress,
  serializeSettingsAddress,
  settingsAnchorPath,
  validateAppLayoutSearch,
} from "./settings-address";

describe("settings address grammar", () => {
  it.each([
    ["general", { tab: "general" }],
    ["appearance/theme", { tab: "appearance", section: "theme" }],
    ["agents/presets/night-shift", { tab: "agents", section: "presets", item: "night-shift" }],
    ["shortcuts/quake-terminal", { tab: "shortcuts", section: "quake-terminal" }],
    ["all/gui.enabled", { tab: "all", section: "gui.enabled" }],
  ] as const)("parses %s", (value, expected) => {
    expect(parseSettingsAddress(value)).toEqual(expected);
  });

  it("normalizes an unknown tab to General", () => {
    expect(parseSettingsAddress("not-a-tab/section/item")).toEqual({
      tab: "general",
      section: "section",
      item: "item",
    });
  });

  it("tolerates empty and non-string values", () => {
    expect(parseSettingsAddress(undefined)).toEqual({ tab: "general" });
    expect(parseSettingsAddress(42)).toEqual({ tab: "general" });
    expect(parseSettingsAddress("")).toEqual({ tab: "general" });
  });

  it("round-trips section and item strings through URI encoding", () => {
    const address = { tab: "agents" as const, section: "presets", item: "night shift/blue" };
    expect(serializeSettingsAddress(address)).toBe("agents/presets/night%20shift%2Fblue");
    expect(parseSettingsAddress(serializeSettingsAddress(address))).toEqual(address);
  });

  it("keeps malformed URI input safe instead of throwing", () => {
    expect(parseSettingsAddress("agents/presets/%E0%A4%A")).toEqual({
      tab: "agents",
      section: "presets",
      item: "%E0%A4%A",
    });
  });

  it("ignores path segments beyond section and item", () => {
    expect(parseSettingsAddress("agents/presets/one/ignored")).toEqual({
      tab: "agents",
      section: "presets",
      item: "one",
    });
  });

  it("derives the row anchor only when a section exists", () => {
    expect(settingsAnchorPath({ tab: "general" })).toBeUndefined();
    expect(settingsAnchorPath({ tab: "appearance", section: "theme" })).toBe("theme");
    expect(settingsAnchorPath({ tab: "agents", section: "presets", item: "one" })).toBe("presets/one");
  });
});

describe("app-layout settings search validation", () => {
  it("preserves a string settings value, including an empty deep link", () => {
    expect(validateAppLayoutSearch({ settings: "agents/presets/one" })).toEqual({
      settings: "agents/presets/one",
    });
    expect(validateAppLayoutSearch({ settings: "" })).toEqual({ settings: "" });
  });

  it("drops non-string values", () => {
    expect(validateAppLayoutSearch({ settings: 4 })).toEqual({});
    expect(validateAppLayoutSearch({})).toEqual({});
  });
});
