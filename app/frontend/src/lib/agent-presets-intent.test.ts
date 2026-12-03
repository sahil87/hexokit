import { describe, it, expect, vi, beforeEach } from "vitest";
import { discardPresetsIntentOutside, onPresetsIntent, requestPresetsIntent, resetPresetsIntent, takePresetsIntent } from "./agent-presets-intent";

beforeEach(() => {
  resetPresetsIntent();
});

describe("presets intent", () => {
  it("is taken once", () => {
    requestPresetsIntent({ action: "duplicate", name: "x" });
    expect(takePresetsIntent()).toEqual({ action: "duplicate", name: "x" });
    expect(takePresetsIntent()).toBeNull();
  });

  it("notifies a live subscriber and stops after unsubscribe", () => {
    const listener = vi.fn();
    const off = onPresetsIntent(listener);
    requestPresetsIntent({ action: "rename", name: "x" });
    expect(listener).toHaveBeenCalledTimes(1);
    off();
    requestPresetsIntent({ action: "rename", name: "x" });
    expect(listener).toHaveBeenCalledTimes(1);
  });

  it("keeps the intent for its own preset until Settings leaves that place", () => {
    requestPresetsIntent({ action: "delete", name: "x" });
    expect(takePresetsIntent("y")).toBeNull();
    discardPresetsIntentOutside("x");
    expect(takePresetsIntent("x")).toEqual({ action: "delete", name: "x" });

    requestPresetsIntent({ action: "delete", name: "x" });
    discardPresetsIntentOutside(undefined);
    expect(takePresetsIntent("x")).toBeNull();
  });
});
