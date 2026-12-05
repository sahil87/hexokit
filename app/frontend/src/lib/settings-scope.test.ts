import { describe, expect, it } from "vitest";
import { parseSettingScope, scopeInfo, SETTING_SCOPES, type SettingsSurface } from "./settings-scope";

describe("settings scopes", () => {
  it("accepts only named settings scopes", () => {
    for (const scope of SETTING_SCOPES) expect(parseSettingScope(scope)).toBe(scope);
    for (const unknown of ["device", "HOST", null, ["host"]]) expect(parseSettingScope(unknown)).toBeUndefined();
  });

  it.each<SettingsSurface>(["browser", "shell"])("names the host and app consistently on %s", (surface) => {
    const context = { surface, hostName: "ws-02" };
    expect(scopeInfo("host", context)).toEqual({
      name: "ws-02",
      role: "this host",
      hint: "saved on ws-02 · same on every device that opens it",
      accessibleName: "Stored on ws-02 (this host)",
    });
    expect(scopeInfo("app", context)).toEqual({
      name: "HexoKit Desktop",
      role: "this app",
      hint: "saved on this computer · same on every host",
      accessibleName: "Stored in HexoKit Desktop (this app)",
    });
  });

  it("describes local storage in terms of the host and surface", () => {
    expect(scopeInfo("local", { surface: "browser", hostName: "ws-02" })).toEqual({
      name: "This browser",
      hint: "saved in this browser for ws-02 · not shared",
      accessibleName: "Stored in this browser, for ws-02",
    });
    expect(scopeInfo("local", { surface: "shell", hostName: "ws-02" })).toEqual({
      name: "Only here",
      hint: "saved for ws-02 inside this app · not shared",
      accessibleName: "Stored only here, for ws-02 in this app",
    });
  });
});
