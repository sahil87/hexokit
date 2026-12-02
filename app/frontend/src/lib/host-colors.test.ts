import { describe, expect, it } from "vitest";
import {
  classifyHostCellHex,
  normalizeHostHex,
  HOST_COLOR_CELLS,
  HOST_COLOR_HUES,
  HOST_COLOR_STEPS,
  hostCellClashMessage,
  hostCellValue,
  hostColorCell,
  hostColorInk,
  hostColorOutline,
  randomHostColorValue,
  resolveHostColor,
  usedHostCells,
} from "./host-colors";
import { hexToOklab } from "@/themes";

function deltaE(left: string, right: string): number {
  const a = hexToOklab(left);
  const b = hexToOklab(right);
  return Math.hypot(a.L - b.L, a.a - b.a, a.b - b.b) * 100;
}

describe("fixed host palette", () => {
  it("contains 52 pinned cells in hue and lightness order", () => {
    expect(HOST_COLOR_CELLS).toHaveLength(52);
    expect(new Set(HOST_COLOR_CELLS.map((cell) => cell.value)).size).toBe(52);
    expect(new Set(HOST_COLOR_CELLS.map((cell) => cell.hex)).size).toBe(52);
    expect(HOST_COLOR_CELLS.every((cell) => /^#[0-9a-f]{6}$/.test(cell.hex))).toBe(true);
    expect(HOST_COLOR_HUES).toHaveLength(13);
    expect(HOST_COLOR_STEPS.map((step) => step.step)).toEqual([1, 2, 3, 4]);
    expect(hostColorCell("blue-2")).toMatchObject({ hue: "blue", step: 2, hex: "#61b0fe" });
    expect(hostColorCell("red-1")?.hex).toBe("#fdc2a5");
    expect(hostColorCell("slate-4")?.hex).toBe("#5b646f");
    expect(hostColorCell("blue-5")).toBeNull();
  });

  it("keeps adjacent light hues separated and reports every step's minimum neighbor ΔE", () => {
    for (const step of HOST_COLOR_STEPS) {
      const cells = HOST_COLOR_HUES.filter((hue) => hue !== "slate").map(
        (hue) => hostColorCell(`${hue}-${step.step}`)!,
      );
      const distances = cells.map((cell, index) => deltaE(cell.hex, cells[(index + 1) % cells.length].hex));
      const minimum = Math.min(...distances);
      console.info(`Host palette ${step.name}: minimum neighbor ΔE×100 = ${minimum.toFixed(2)}`);
      if (step.step === 1) expect(minimum).toBeGreaterThanOrEqual(4);
    }
  });
});

describe("host descriptor resolution", () => {
  it.each([
    ["blue-light", "blue-2"],
    ["blue", "blue-3"],
    ["blue-dark", "blue-4"],
    ["4", "blue-3"],
    [" 04 ", "blue-3"],
    ["1+3", "orange-3"],
    ["1+2", "lime-3"],
    ["olive-light", "lime-2"],
    ["cyan", "cyan-3"],
    ["rose", "rose-3"],
    ["blue-1", "blue-1"],
  ])("resolves %s to %s", (input, expected) => {
    expect(resolveHostColor(input)?.value).toBe(expected);
  });

  it("leaves unknown and unowned values colorless", () => {
    expect(resolveHostColor(null)).toBeNull();
    expect(resolveHostColor("7")).toBeNull();
    expect(resolveHostColor("2+5")).toBeNull();
    expect(resolveHostColor("blue-9")).toBeNull();
  });

  it("writes new picks in canonical cell form", () => {
    expect(hostCellValue(resolveHostColor("4")!)).toBe("blue-3");
  });

  it("selects a uniform random index across all 52 cells", () => {
    expect(randomHostColorValue(() => 0)).toBe("red-1");
    expect(randomHostColorValue(() => 0.5)).toBe("cyan-3");
    expect(randomHostColorValue(() => 0.999999)).toBe("slate-4");
  });
});

describe("host square treatments", () => {
  it("adds only the prescribed inset outline below 2:1 chrome contrast", () => {
    const light = hostColorCell("slate-1")!.hex;
    expect(hostColorOutline(light, "#ffffff")).toBe("inset 0 0 0 1px rgba(0,0,0,.35)");
    expect(hostColorOutline(light, "#1a1b20")).toBeNull();
    expect(hostColorOutline("#111111", "#ffffff")).toBeNull();
    expect(hostColorOutline("#222222", "#000000")).toBe("inset 0 0 0 1px rgba(255,255,255,.45)");
  });

  it("chooses black or white ink solely from the fixed fill", () => {
    expect(hostColorInk("#ffffff")).toBe("#000000");
    expect(hostColorInk("#000000")).toBe("#ffffff");
    expect(hostColorInk(hostColorCell("blue-2")!.hex)).toBe("#000000");
    expect(hostColorInk(hostColorCell("blue-4")!.hex)).toBe("#ffffff");
  });
});

describe("lightness-aware host usage", () => {
  it("round-trips every fixed hex to its exact cell", () => {
    for (const cell of HOST_COLOR_CELLS) {
      expect(classifyHostCellHex(cell.hex)).toEqual(cell);
    }
  });

  it("uses full OKLab distance for stale projected hexes", () => {
    const expected = hostColorCell("blue-2")!;
    expect(classifyHostCellHex("#619ffe")?.value).toBe(expected.value);
  });

  it("expands #RGB and drops alpha before classifying, and skips malformed values", () => {
    expect(normalizeHostHex("#ABC")).toBe("#aabbcc");
    expect(normalizeHostHex("#11223344")).toBe("#112233");
    expect(normalizeHostHex("blue")).toBeNull();
    expect(normalizeHostHex("#12345")).toBeNull();
    const white = classifyHostCellHex("#fff");
    expect(white).toEqual(classifyHostCellHex("#ffffff"));
    expect(white?.value).not.toBe("red-1");
    expect(classifyHostCellHex("not-a-color")).toBeNull();
    const used = usedHostCells([
      { name: "bad", accentColor: "#zzz", digit: "1" },
      { name: "short", accentColor: "#fff", digit: "2" },
    ]);
    expect(used.has("red-1")).toBe(false);
    expect([...used.values()].flatMap((entry) => entry.names)).toEqual(["short"]);
  });

  it("gives short-hex squares the same outline and ink as their long form", () => {
    expect(hostColorOutline("#fff", "#fff")).toBe(hostColorOutline("#ffffff", "#ffffff"));
    expect(hostColorInk("#fff")).toBe("#000000");
    expect(hostColorOutline("garbage", "#ffffff")).toBeNull();
  });

  it("groups only exact cells and assigns strip digits", () => {
    const used = usedHostCells([
      { name: "one", accentColor: hostColorCell("blue-2")!.hex, digit: "1" },
      { name: "two", accentColor: hostColorCell("blue-2")!.hex, digit: "2" },
      { name: "three", accentColor: hostColorCell("blue-3")!.hex, digit: "3" },
    ]);
    expect(used.get("blue-2")).toMatchObject({ names: ["one", "two"], digits: ["1", "2"] });
    expect(hostCellClashMessage(hostColorCell("blue-2"), used)).toBe(
      "Same color as one, two. Pick another so the squares stay distinct.",
    );
    expect(hostCellClashMessage(hostColorCell("blue-3"), used)).toBe(
      "Same color as three. Pick another so the squares stay distinct.",
    );
    expect(hostCellClashMessage(hostColorCell("blue-1"), used)).toBeNull();
    expect(hostCellClashMessage(null, used)).toBeNull();
  });
});
