import { describe, expect, it, vi } from "vitest";
import { buildTelemetryActions, buildTelemetryDetailsAction, TELEMETRY_DETAILS_URL } from "./telemetry";

describe("buildTelemetryActions", () => {
  it.each([
    [true, "Telemetry: Disable for HexoKit"],
    [false, "Telemetry: Enable for HexoKit"],
  ])("offers the action opposite the current setting %s", (enabled, label) => {
    const commit = vi.fn();
    const actions = buildTelemetryActions(enabled, commit);
    expect(actions.map((action) => action.label)).toEqual([label]);
    actions[0].onSelect();
    expect(commit).toHaveBeenCalledExactlyOnceWith(!enabled);
  });

  it("waits for a boolean registry value", () => {
    expect(buildTelemetryActions(undefined, vi.fn())).toEqual([]);
    expect(buildTelemetryActions("false", vi.fn())).toEqual([]);
  });

  it("always offers the public details page", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    const action = buildTelemetryDetailsAction();
    expect(action.label).toBe("Telemetry: Open details page");
    action.onSelect();
    expect(open).toHaveBeenCalledExactlyOnceWith(TELEMETRY_DETAILS_URL, "_blank", "noopener,noreferrer");
    open.mockRestore();
  });
});
