import { describe, expect, it, vi } from "vitest";
import { buildTelemetryActions } from "./telemetry";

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
});
