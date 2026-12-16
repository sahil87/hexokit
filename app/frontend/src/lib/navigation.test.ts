import { describe, expect, it } from "vitest";
import { computeKillRedirect } from "./navigation";

describe("computeKillRedirect", () => {
  const closedWindow = {
    sessionName: "group",
    currentSessionWindows: [{ windowId: "@2" }, { windowId: "@3" }],
    rawWindowExists: false,
    optimisticallyKilled: false,
    isConnected: true,
  };

  it("keeps the route while disconnected", () => {
    expect(computeKillRedirect({ ...closedWindow, isConnected: false })).toBeNull();
  });

  it.each([
    { currentSessionWindows: null },
    { currentSessionWindows: [] },
    { currentSessionWindows: closedWindow.currentSessionWindows },
  ])(
    "keeps a raw-live tab regardless of the merged survivors ($currentSessionWindows)",
    ({ currentSessionWindows }) => {
      expect(computeKillRedirect({
        ...closedWindow,
        currentSessionWindows,
        rawWindowExists: true,
      })).toBeNull();
    },
  );

  it("selects the first surviving window by ID after an external close", () => {
    expect(computeKillRedirect(closedWindow)).toEqual({
      to: "window",
      session: "group",
      windowId: "@2",
    });
  });

  it.each([{ currentSessionWindows: null }, { currentSessionWindows: [] }])(
    "opens the overview when there are no surviving tabs ($currentSessionWindows)",
    ({ currentSessionWindows }) => {
      expect(computeKillRedirect({ ...closedWindow, currentSessionWindows })).toEqual({ to: "dashboard" });
    },
  );

  it("selects a sibling immediately for an optimistic window kill", () => {
    expect(computeKillRedirect({
      ...closedWindow,
      rawWindowExists: true,
      optimisticallyKilled: true,
    })).toEqual({ to: "window", session: "group", windowId: "@2" });
  });

  it("opens the overview immediately for an optimistic group kill when no sibling groups exist", () => {
    expect(computeKillRedirect({
      ...closedWindow,
      currentSessionWindows: null,
      rawWindowExists: true,
      optimisticallyKilled: true,
    })).toEqual({ to: "dashboard" });
  });

  it("falls back to the active tab of the first surviving sibling group before dashboard", () => {
    expect(computeKillRedirect({
      ...closedWindow,
      currentSessionWindows: [],
      siblingSessions: [
        { name: "group", windows: [] },
        { name: "empty", windows: [] },
        {
          name: "web",
          windows: [
            { windowId: "@7" },
            { windowId: "@8", isActiveWindow: true },
          ],
        },
      ],
    })).toEqual({ to: "window", session: "web", windowId: "@8" });
  });

  it("falls back to the first tab of a sibling group when none is marked active", () => {
    expect(computeKillRedirect({
      ...closedWindow,
      currentSessionWindows: null,
      rawWindowExists: true,
      optimisticallyKilled: true,
      siblingSessions: [
        { name: "api", windows: [{ windowId: "@4" }, { windowId: "@5" }] },
      ],
    })).toEqual({ to: "window", session: "api", windowId: "@4" });
  });
});
