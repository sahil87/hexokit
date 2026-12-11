import { describe, expect, it } from "vitest";
import {
  BUILTIN_BOARDS,
  boardLabel,
  builtinBoard,
  defaultBoardAutofit,
  deriveRoleBoardEntries,
  deriveRoleBoardStats,
} from "./builtin-boards";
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
    expect(defaultBoardAutofit("conductors")).toBe(true);
    expect(defaultBoardAutofit("CONDUCTORS")).toBe(true);
    expect(defaultBoardAutofit("operators")).toBe(false);
    expect(defaultBoardAutofit("main")).toBe(false);
  });

  it("derives memberCount, activeCount, and waitingCount across deduplicated role windows", () => {
    const payload = new Map<string, ProjectSession[]>([
      ["alpha", [{
        name: "main",
        windows: [
          { ...window("@1", 0, "operator"), agentState: "waiting" },
          { ...window("@2", 1, "operator"), agentState: "active" },
          { ...window("@1", 2, "operator"), agentState: "waiting" }, // duplicate windowId on same server
        ],
      }]],
      ["beta", [{
        name: "_rk-operator",
        hidden: true,
        windows: [
          { ...window("@3", 0, "operator"), activity: "idle" },
          { ...window("@4", 1, "conductor"), activity: "active" },
        ],
      }]],
    ]);
    expect(deriveRoleBoardStats([{ name: "alpha" }, { name: "beta" }], payload, "operator")).toEqual({
      memberCount: 3,
      activeCount: 1,
      waitingCount: 1,
    });
    expect(deriveRoleBoardStats([{ name: "alpha" }, { name: "beta" }], payload, "conductor")).toEqual({
      memberCount: 1,
      activeCount: 1,
      waitingCount: 0,
    });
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
