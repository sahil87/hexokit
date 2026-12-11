import { describe, it, expect, beforeEach } from "vitest";
import {
  isCurrentOnlyScope,
  LAST_SERVER_STORAGE_KEY,
  readStoredServer,
  resolveScopeServer,
} from "./use-sessions-scope";

const SERVERS = [{ name: "alpha" }, { name: "beta" }];

describe("isCurrentOnlyScope", () => {
  it("is true for `current` scope with a current server in the list", () => {
    expect(isCurrentOnlyScope("current", "alpha", SERVERS)).toBe(true);
  });

  it("is false in `all` scope", () => {
    expect(isCurrentOnlyScope("all", "alpha", SERVERS)).toBe(false);
  });

  it("falls back to every server when there is no resolved scope server", () => {
    expect(isCurrentOnlyScope("current", null, SERVERS)).toBe(false);
  });

  it("falls back to every server when the current server is not in the list (stale route param)", () => {
    expect(isCurrentOnlyScope("current", "gone", SERVERS)).toBe(false);
  });
});

describe("resolveScopeServer", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("returns currentServer on a workspace route when present in servers", () => {
    expect(resolveScopeServer("alpha", SERVERS, "beta", "beta")).toBe("alpha");
  });

  it("returns null on a workspace route when currentServer is absent from servers (stale route param)", () => {
    expect(resolveScopeServer("gone", SERVERS, "beta", "alpha")).toBeNull();
  });

  it("prefers storedServer on a board route (currentServer === null) when present in servers", () => {
    expect(resolveScopeServer(null, SERVERS, "beta", "alpha")).toBe("beta");
  });

  it("falls back to focusedServer on a board route when storedServer is unset or missing from servers", () => {
    expect(resolveScopeServer(null, SERVERS, null, "beta")).toBe("beta");
    expect(resolveScopeServer(null, SERVERS, "deleted", "beta")).toBe("beta");
  });

  it("falls back to the first server when neither storedServer nor focusedServer is in servers", () => {
    expect(resolveScopeServer(null, SERVERS, null, null)).toBe("alpha");
    expect(resolveScopeServer(null, SERVERS, "deleted", "also-deleted")).toBe("alpha");
  });

  it("returns null when servers is empty on a board route", () => {
    expect(resolveScopeServer(null, [], "alpha", "beta")).toBeNull();
  });

  it("readStoredServer reads hexokit-server and returns null when unset or empty", () => {
    expect(readStoredServer()).toBeNull();
    localStorage.setItem(LAST_SERVER_STORAGE_KEY, "beta");
    expect(readStoredServer()).toBe("beta");
  });
});
