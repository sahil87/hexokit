import { describe, expect, it } from "vitest";
import { BUILTIN_BOARDS, boardLabel, builtinBoard, deriveRoleBoardEntries } from "./builtin-boards";
import type { ProjectSession, WindowInfo } from "@/types";

function window(windowId: string, index: number, role: WindowInfo["role"]): WindowInfo {
  return {
    windowId,
    index,
    role,
    name: `window-${index}`,
    worktreePath: "/tmp",
    activity: "idle",
    isActiveWindow: false,
    activityTimestamp: 0,
  };
}

describe("built-in boards", () => {
  it("defines two boards in display order and matches reserved names case-insensitively", () => {
    expect(BUILTIN_BOARDS.map(({ name }) => name)).toEqual(["conductors", "operators"]);
    expect(builtinBoard("OpErAtOrS")?.role).toBe("operator");
    expect(boardLabel("CONDUCTORS")).toBe("Conductors");
    expect(builtinBoard("operators2")).toBeUndefined();
    expect(boardLabel("main")).toBe("main");
  });

  it("includes hidden sessions and orders exact-role windows by server, session and index", () => {
    const panes = [{ paneId: "%1", paneIndex: 0, cwd: "/tmp", command: "bash", isActive: true }];
    const payload = new Map<string, ProjectSession[]>([
      ["alpha", [{ name: "second-server", windows: [window("@1", 0, "operator")] }]],
      ["beta", [
        { name: "_rk-operator", hidden: true, windows: [
          window("@4", 4, "operator"), window("@5", 5, "operator-run"),
          { ...window("@1", 1, "operator"), panes }, window("", 2, "operator"),
        ] },
        { name: "another", windows: [window("@3", 0, "operator"), window("@1", 1, "operator")] },
      ]],
    ]);
    const entries = deriveRoleBoardEntries([{ name: "beta" }, { name: "alpha" }], payload, "operator");
    expect(entries.map(({ server, session, windowId }) => [server, session, windowId])).toEqual([
      ["beta", "_rk-operator", "@1"],
      ["beta", "_rk-operator", "@4"],
      ["beta", "another", "@3"],
      ["alpha", "second-server", "@1"],
    ]);
    expect(entries[0].panes).toEqual(panes);
    const order = entries.map(({ orderKey }) => orderKey);
    expect([...order].sort()).toEqual(order);
  });
});
