import { describe, it, expect } from "vitest";
import { abbreviateHomePath, formatLocalDateTime } from "./format";

describe("formatLocalDateTime", () => {
  // Instants are built from LOCAL calendar fields, so the expected text holds
  // in whatever zone the suite runs.
  const unix = (y: number, mo: number, d: number, h: number, mi: number, s = 0) =>
    Math.floor(new Date(y, mo - 1, d, h, mi, s).getTime() / 1000);

  it("renders YYYY-MM-DD HH:MM in the local zone, zero-padded, 24-hour", () => {
    expect(formatLocalDateTime(unix(2026, 12, 6, 9, 5))).toBe("2026-12-06 09:05");
    expect(formatLocalDateTime(unix(2027, 1, 2, 18, 30))).toBe("2027-01-02 18:30");
    expect(formatLocalDateTime(unix(2026, 12, 6, 0, 0))).toBe("2026-12-06 00:00");
  });

  it("drops the seconds rather than rounding up", () => {
    expect(formatLocalDateTime(unix(2026, 12, 6, 9, 5, 59))).toBe("2026-12-06 09:05");
  });
});

describe("abbreviateHomePath", () => {
  const cases: Array<[input: string, expected: string]> = [
    ["/home/sahil/code/sahil87/run-kit", "~/code/sahil87/run-kit"],
    ["/Users/sahil/code/run-kit", "~/code/run-kit"],
    ["/home/u", "~"],
    ["/root/x", "~/x"],
    ["/root", "~"],
    ["/rootfs/x", "/rootfs/x"],
    ["/srv/data", "/srv/data"],
    ["/home", "/home"],
    ["/homeless/dir", "/homeless/dir"],
    ["relative/path", "relative/path"],
    ["", ""],
  ];
  for (const [input, expected] of cases) {
    it(`${JSON.stringify(input)} → ${JSON.stringify(expected)}`, () => {
      expect(abbreviateHomePath(input)).toBe(expected);
    });
  }
});
