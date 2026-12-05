import { describe, expect, it } from "vitest";
import {
  APP_ZOOM_LEVEL_MAX,
  APP_ZOOM_LEVEL_MIN,
  formatZoomPercent,
  zoomLevelToPercent,
} from "./app-zoom";

describe("zoomLevelToPercent", () => {
  it("is 100% at level 0", () => {
    expect(zoomLevelToPercent(0)).toBe(100);
  });

  it("follows Chromium's 1.2 ** level", () => {
    expect(zoomLevelToPercent(1)).toBe(120);
    expect(zoomLevelToPercent(-1)).toBe(83);
    expect(zoomLevelToPercent(0.5)).toBe(110);
  });

  it("covers the shell's clamp bounds", () => {
    expect(zoomLevelToPercent(APP_ZOOM_LEVEL_MIN)).toBeLessThan(30);
    expect(zoomLevelToPercent(APP_ZOOM_LEVEL_MAX)).toBeGreaterThan(450);
  });
});

describe("formatZoomPercent", () => {
  it("appends a percent sign", () => {
    expect(formatZoomPercent(0.5)).toBe("110%");
  });
});
