import { describe, it, expect } from "vitest";
import type { FabAgentPreset } from "@/api/client";
import {
  LAUNCHER_PRESET_MRU_KEY,
  LAUNCHER_PRESET_MRU_MAX,
  promotePresetMru,
  readPresetMru,
  resolvePresetMru,
  writePresetMru,
} from "./launcher-preset-mru";

const PRESETS: FabAgentPreset[] = [
  { name: "opus-codex-kimi", source: "user", session: { cli: "claude", model: "opus", effort: "high" } },
  { name: "fable-codex-kimi", source: "user", session: { cli: "claude", model: "sonnet", effort: "high" } },
  { name: "codex", source: "shipped", session: { cli: "codex", model: "gpt-6.3-astra", effort: "high" } },
  { name: "pi-gemini", source: "shipped", session: { cli: "pi", model: "gemini-4-neon", effort: "high" } },
  { name: "antigravity", source: "shipped", session: { cli: "agy", model: "gemini-4-neon", effort: "high" } },
  { name: "codex-copy", source: "user", session: { cli: "codex", model: "gpt-6.2-astra", effort: "high" } },
];

function memoryStorage(initial: Record<string, string> = {}): Storage {
  const map = new Map(Object.entries(initial));
  return {
    get length() {
      return map.size;
    },
    clear: () => map.clear(),
    getItem: (k) => map.get(k) ?? null,
    key: (i) => Array.from(map.keys())[i] ?? null,
    removeItem: (k) => {
      map.delete(k);
    },
    setItem: (k, v) => {
      map.set(k, v);
    },
  };
}

describe("launcher-preset-mru", () => {
  it("exports expected key and max constants", () => {
    expect(LAUNCHER_PRESET_MRU_KEY).toBe("hexokit-launcher-preset-mru");
    expect(LAUNCHER_PRESET_MRU_MAX).toBe(3);
  });

  it("reads and writes capped deduplicated JSON arrays safely", () => {
    const store = memoryStorage();
    expect(readPresetMru(store)).toEqual([]);

    writePresetMru(["codex", "pi-gemini", "codex", "antigravity", "opus-codex-kimi"], store);
    expect(JSON.parse(store.getItem(LAUNCHER_PRESET_MRU_KEY)!)).toEqual(["codex", "pi-gemini", "antigravity"]);
    expect(readPresetMru(store)).toEqual(["codex", "pi-gemini", "antigravity"]);
  });

  it("degrades safely on corrupt JSON, non-array payloads, or throwing storage", () => {
    expect(readPresetMru(memoryStorage({ [LAUNCHER_PRESET_MRU_KEY]: "{bad" }))).toEqual([]);
    expect(readPresetMru(memoryStorage({ [LAUNCHER_PRESET_MRU_KEY]: '{"a":1}' }))).toEqual([]);
    expect(readPresetMru(memoryStorage({ [LAUNCHER_PRESET_MRU_KEY]: '[1, "codex", null, "codex"]' }))).toEqual(["codex"]);

    const broken: Storage = {
      length: 0,
      clear: () => {},
      getItem: () => {
        throw new Error("denied");
      },
      key: () => null,
      removeItem: () => {},
      setItem: () => {
        throw new Error("quota");
      },
    };
    expect(readPresetMru(broken)).toEqual([]);
    expect(() => writePresetMru(["codex"], broken)).not.toThrow();
  });

  it("filters stale preset names while preserving valid ones", () => {
    expect(resolvePresetMru(["deleted", "antigravity", "also-gone", "codex"], PRESETS, "opus-codex-kimi")).toEqual([
      "antigravity",
      "codex",
    ]);
  });

  it("seeds up to 3 distinct non-inherited CLIs on first run or when all stored presets are deleted", () => {
    // Inherited is claude (`opus-codex-kimi`), so seed skips both claude presets and picks codex, pi, agy.
    expect(resolvePresetMru([], PRESETS, "opus-codex-kimi")).toEqual(["codex", "pi-gemini", "antigravity"]);
    expect(resolvePresetMru(["deleted-1", "deleted-2"], PRESETS, "opus-codex-kimi")).toEqual([
      "codex",
      "pi-gemini",
      "antigravity",
    ]);
  });

  it("fills remaining slots in order when fewer than 3 distinct non-inherited CLIs exist", () => {
    const small: FabAgentPreset[] = [
      { name: "claude-a", source: "user", session: { cli: "claude", model: "opus", effort: "high" } },
      { name: "claude-b", source: "user", session: { cli: "claude", model: "sonnet", effort: "high" } },
      { name: "codex-a", source: "shipped", session: { cli: "codex", model: "gpt-6.3", effort: "high" } },
    ];
    expect(resolvePresetMru([], small, "claude-a")).toEqual(["codex-a", "claude-b", "claude-a"]);
    expect(resolvePresetMru([], [])).toEqual([]);
  });

  it("promotes a selected preset to index 0 and caps at 3", () => {
    expect(promotePresetMru(["codex", "pi-gemini", "antigravity"], "pi-gemini")).toEqual([
      "pi-gemini",
      "codex",
      "antigravity",
    ]);
    expect(promotePresetMru(["codex", "pi-gemini", "antigravity"], "opencode-muse")).toEqual([
      "opencode-muse",
      "codex",
      "pi-gemini",
    ]);
    expect(promotePresetMru(["codex", "pi-gemini"], "")).toEqual(["codex", "pi-gemini"]);
  });
});
