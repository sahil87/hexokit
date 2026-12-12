import { describe, it, expect, afterEach } from "vitest";
import {
  computeRoleBoardToggleTarget,
  getRoleBoardReturnTarget,
  recordNonRoleBoardRoute,
  resetRoleBoardReturnTarget,
} from "./role-board-toggle";

afterEach(() => {
  resetRoleBoardReturnTarget();
});

describe("role-board-toggle", () => {
  it("enters the target role board when not currently viewing it", () => {
    expect(computeRoleBoardToggleTarget("conductors", null)).toEqual({
      to: "/board/$name",
      params: { name: "conductors" },
    });
    expect(computeRoleBoardToggleTarget("operators", "conductors")).toEqual({
      to: "/board/$name",
      params: { name: "operators" },
    });
  });

  it("exits back to the last recorded non-role-board route even after hopping between Conductors and Operators", () => {
    recordNonRoleBoardRoute({
      to: "/$server/$window",
      params: { server: "work", window: "@3" },
    });
    // Visiting Conductors or Operators does not overwrite the return route.
    recordNonRoleBoardRoute({
      to: "/board/$name",
      params: { name: "conductors" },
    });
    recordNonRoleBoardRoute({
      to: "/board/$name",
      params: { name: "Operators" },
    });
    expect(getRoleBoardReturnTarget()).toEqual({
      to: "/$server/$window",
      params: { server: "work", window: "@3" },
    });
    expect(computeRoleBoardToggleTarget("operators", "operators")).toEqual({
      to: "/$server/$window",
      params: { server: "work", window: "@3" },
    });
  });

  it("allows a pinned board to be recorded as the return route", () => {
    recordNonRoleBoardRoute({
      to: "/board/$name",
      params: { name: "review" },
    });
    expect(computeRoleBoardToggleTarget("conductors", "Conductors")).toEqual({
      to: "/board/$name",
      params: { name: "review" },
    });
  });

  it("falls back to the supplied landing window or Host when landed cold on a role board", () => {
    expect(
      computeRoleBoardToggleTarget("conductors", "conductors", {
        server: "default",
        windowId: "@1",
      }),
    ).toEqual({
      to: "/$server/$window",
      params: { server: "default", window: "@1" },
    });
    expect(computeRoleBoardToggleTarget("conductors", "conductors", null)).toEqual({
      to: "/",
    });
  });
});
