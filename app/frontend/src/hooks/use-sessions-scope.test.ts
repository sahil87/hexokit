import { describe, it, expect } from "vitest";
import { isCurrentOnlyScope } from "./use-sessions-scope";

const SERVERS = [{ name: "alpha" }, { name: "beta" }];

describe("isCurrentOnlyScope", () => {
  it("is true for `current` scope with a current server in the list", () => {
    expect(isCurrentOnlyScope("current", "alpha", SERVERS)).toBe(true);
  });

  it("is false in `all` scope", () => {
    expect(isCurrentOnlyScope("all", "alpha", SERVERS)).toBe(false);
  });

  it("falls back to every server when there is no current server (board route)", () => {
    expect(isCurrentOnlyScope("current", null, SERVERS)).toBe(false);
  });

  it("falls back to every server when the current server is not in the list (stale route param)", () => {
    expect(isCurrentOnlyScope("current", "gone", SERVERS)).toBe(false);
  });
});
