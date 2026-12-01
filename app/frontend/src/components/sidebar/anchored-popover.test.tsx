import { describe, expect, it } from "vitest";
import { placeAnchoredPopover } from "./anchored-popover";

const VIEWPORT = { width: 1280, height: 800 };
const SWATCH = { width: 190, height: 220 };

function rect(left: number, top: number, width: number, height: number) {
  return { left, top, right: left + width, bottom: top + height };
}

describe("placeAnchoredPopover", () => {
  it("right-aligns below the anchor when it fits", () => {
    expect(placeAnchoredPopover(rect(8, 100, 212, 24), SWATCH, VIEWPORT)).toEqual({ top: 128, left: 30 });
  });

  it("left-aligns below the anchor for align start", () => {
    expect(placeAnchoredPopover(rect(8, 100, 212, 24), SWATCH, VIEWPORT, "start")).toEqual({ top: 128, left: 8 });
  });

  it("pulls a right-aligned popover wider than a tile at the left edge back on screen", () => {
    // The first workspace tile: right-aligned, the left edge would land at -80.
    expect(placeAnchoredPopover(rect(8, 120, 102, 40), SWATCH, VIEWPORT).left).toBe(4);
  });

  it("pulls a left-aligned popover back from the right edge", () => {
    expect(placeAnchoredPopover(rect(1200, 100, 60, 24), SWATCH, VIEWPORT, "start").left).toBe(1280 - 190 - 4);
  });

  it("flips above the anchor when the popover does not fit below", () => {
    expect(placeAnchoredPopover(rect(8, 700, 212, 24), SWATCH, VIEWPORT).top).toBe(700 - 220 - 4);
  });

  it("stays inside a viewport narrower than the popover", () => {
    const { left } = placeAnchoredPopover(rect(0, 100, 40, 24), { width: 320, height: 200 }, { width: 300, height: 800 });
    expect(left).toBe(4);
  });
});
