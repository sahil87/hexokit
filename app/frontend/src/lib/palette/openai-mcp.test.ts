import { describe, it, expect, vi } from "vitest";
import { buildOpenAIMCPActions } from "./openai-mcp";
import type { OpenAIMCPSignal } from "@/contexts/session-context";

function signal(over: Partial<OpenAIMCPSignal>): OpenAIMCPSignal {
  return { enabled: true, tunnelIdSet: true, keySet: true, state: "ready", detail: "", ...over };
}

function ids(s: OpenAIMCPSignal | null) {
  return buildOpenAIMCPActions({ signal: s, onTurnOn: vi.fn(), onTurnOff: vi.fn(), onRestart: vi.fn() }).map((a) => a.id);
}

describe("buildOpenAIMCPActions", () => {
  it("offers Settings before the first status event", () => {
    expect(ids(null)).toEqual(["openai-mcp-settings"]);
  });

  it("offers Turn on and Settings while off", () => {
    expect(ids(signal({ enabled: false, state: "off" }))).toEqual(["openai-mcp-turn-on", "openai-mcp-settings"]);
  });

  it("offers Turn off and Restart while on and configured", () => {
    for (const state of ["ready", "degraded", "stopped", "starting"] as const) {
      expect(ids(signal({ state }))).toEqual(["openai-mcp-turn-off", "openai-mcp-settings", "openai-mcp-restart"]);
    }
  });

  it("offers no Restart while unconfigured or installing", () => {
    expect(ids(signal({ state: "unconfigured", keySet: false }))).toEqual(["openai-mcp-turn-off", "openai-mcp-settings"]);
    expect(ids(signal({ state: "installing" }))).toEqual(["openai-mcp-turn-off", "openai-mcp-settings"]);
  });

  it("labels the family and routes each row to its callback", () => {
    const onTurnOn = vi.fn();
    const onTurnOff = vi.fn();
    const onRestart = vi.fn();
    const off = buildOpenAIMCPActions({ signal: signal({ enabled: false, state: "off" }), onTurnOn, onTurnOff, onRestart });
    expect(off[0].label).toBe("ChatGPT connector: Turn on");
    off[0].onSelect();
    expect(onTurnOn).toHaveBeenCalledTimes(1);

    const on = buildOpenAIMCPActions({ signal: signal({}), onTurnOn, onTurnOff, onRestart });
    expect(on.map((a) => a.label)).toEqual(["ChatGPT connector: Turn off", "OpenAI MCP: Settings", "ChatGPT connector: Restart"]);
    on[0].onSelect();
    on[2].onSelect();
    expect(onTurnOff).toHaveBeenCalledTimes(1);
    expect(onRestart).toHaveBeenCalledTimes(1);
  });

  it("routes OpenAI MCP: Settings to its deep link", () => {
    const onSettings = vi.fn();
    const row = buildOpenAIMCPActions({ signal: null, onTurnOn: vi.fn(), onTurnOff: vi.fn(), onRestart: vi.fn(), onSettings })[0];
    expect(row.label).toBe("OpenAI MCP: Settings");
    row.onSelect();
    expect(onSettings).toHaveBeenCalledTimes(1);
  });
});
