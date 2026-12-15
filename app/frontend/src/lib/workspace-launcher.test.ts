import { describe, it, expect } from "vitest";
import type { HopRepo } from "@/api/client";
import type { ProjectSession } from "@/types";
import {
  WORKSPACE_CONTAINERS,
  cycleBootMode,
  deriveHopGroups,
  disabledReasonForContainer,
  filterWorkspaceLauncherItems,
  getOpenWorkspacesForRepo,
  initialRailKey,
  nextWorkspaceNameForRepo,
  openWorkspacesByPath,
} from "./workspace-launcher";

const REPOS: HopRepo[] = [
  { name: "hexokit", path: "/home/u/code/sahil87/hexokit", url: "", group: "sahil87", cloned: true },
  { name: "fab-kit", path: "/home/u/code/sahil87/fab-kit", url: "", group: "sahil87", cloned: true },
  { name: "loom", path: "/home/u/code/wvrdz/loom", url: "", group: "wvrdz", cloned: true },
  { name: "planner", path: "/home/u/code/sahil87/planner", url: "", group: "sahil87", cloned: false },
  { name: "dotfiles", path: "/home/u/code/bootstrap/dotfiles", url: "", group: "bootstrap", cloned: true },
];

describe("cycleBootMode", () => {
  it("cycles Shell -> Agent -> Operator -> Shell and supports reverse", () => {
    expect(cycleBootMode("shell")).toBe("agent");
    expect(cycleBootMode("agent")).toBe("operator");
    expect(cycleBootMode("operator")).toBe("shell");
    expect(cycleBootMode("shell", -1)).toBe("operator");
  });
});

describe("deriveHopGroups", () => {
  it("preserves YAML order of first appearance with counts", () => {
    expect(deriveHopGroups(REPOS)).toEqual([
      { key: "sahil87", label: "sahil87", count: 3 },
      { key: "wvrdz", label: "wvrdz", count: 1 },
      { key: "bootstrap", label: "bootstrap", count: 1 },
    ]);
  });
});

describe("initialRailKey", () => {
  it("selects __setup when unconfigured and __containers when missing", () => {
    expect(initialRailKey("unconfigured", [])).toBe("__setup");
    expect(initialRailKey("missing", [])).toBe("__containers");
  });

  it("matches current repo path (including worktree siblings) to its hop group", () => {
    expect(initialRailKey("ready", REPOS, "/home/u/code/wvrdz/loom")).toBe("wvrdz");
    expect(
      initialRailKey("ready", REPOS, "/home/u/code/sahil87/hexokit.worktrees/sunny-merlin"),
    ).toBe("sahil87");
  });

  it("falls back to first YAML group when currentPath does not match", () => {
    expect(initialRailKey("ready", REPOS, "/home/u/other")).toBe("sahil87");
    expect(initialRailKey("ready", [])).toBe("__containers");
  });
});

describe("openWorkspacesByPath & nextWorkspaceNameForRepo", () => {
  it("maps repo paths and .worktrees siblings to live workspace names", () => {
    const sessionsByServer: Record<string, ProjectSession[]> = {
      hexokit: [
        {
          name: "dev",
          windows: [
            {
              windowId: "@1",
              index: 0,
              name: "sunny-merlin",
              worktreePath: "/home/u/code/sahil87/hexokit.worktrees/sunny-merlin",
              activity: "active",
              isActiveWindow: true,
              activityTimestamp: 0,
            },
          ],
        },
      ],
      loom: [
        {
          name: "main",
          windows: [
            {
              windowId: "@2",
              index: 0,
              name: "api",
              worktreePath: "/home/u/code/wvrdz/loom",
              activity: "idle",
              isActiveWindow: true,
              activityTimestamp: 0,
            },
          ],
        },
      ],
    };

    const map = openWorkspacesByPath(sessionsByServer, ["hexokit", "loom"]);
    expect(getOpenWorkspacesForRepo(REPOS[0], map)).toEqual(["hexokit"]);
    expect(getOpenWorkspacesForRepo(REPOS[2], map)).toEqual(["loom"]);
    expect(getOpenWorkspacesForRepo(REPOS[1], map)).toEqual([]);
  });

  it("auto-uniques workspace names even when repo already has open workspaces", () => {
    expect(nextWorkspaceNameForRepo(REPOS[0], ["hexokit", "loom"])).toBe("hexokit-2");
    expect(nextWorkspaceNameForRepo(REPOS[0], ["hexokit", "hexokit-2"])).toBe("hexokit-3");
    expect(nextWorkspaceNameForRepo({ name: "shll.ai" }, [])).toBe("shll_ai");
  });
});

describe("disabledReasonForContainer & filterWorkspaceLauncherItems", () => {
  it("gates new-group on active workspace and new-app-win on desktop shell", () => {
    const newGroup = WORKSPACE_CONTAINERS.find((c) => c.id === "new-group")!;
    const newWin = WORKSPACE_CONTAINERS.find((c) => c.id === "new-app-win")!;
    expect(disabledReasonForContainer(newGroup, { hasActiveWorkspace: false, canNewAppWindow: true })).toBe(
      "no active workspace",
    );
    expect(disabledReasonForContainer(newWin, { hasActiveWorkspace: true, canNewAppWindow: false })).toBe(
      "desktop app only",
    );
    expect(disabledReasonForContainer(newGroup, { hasActiveWorkspace: true, canNewAppWindow: true })).toBeNull();
  });

  it("filters across containers and all hop groups when search query is non-empty", () => {
    const items = filterWorkspaceLauncherItems("__containers", "loom", REPOS, WORKSPACE_CONTAINERS, "ready");
    expect(items).toEqual([{ kind: "repo", repo: REPOS[2] }]);

    const groupMatch = filterWorkspaceLauncherItems("__containers", "wvrdz", REPOS, WORKSPACE_CONTAINERS, "ready");
    expect(groupMatch).toEqual([{ kind: "repo", repo: REPOS[2] }]);

    const containerMatch = filterWorkspaceLauncherItems("sahil87", "operator", REPOS, WORKSPACE_CONTAINERS, "ready");
    expect(containerMatch.map((i) => (i.kind === "container" ? i.container.id : ""))).toEqual(["ws-operator"]);
  });

  it("returns active rail items when filter is empty", () => {
    const containers = filterWorkspaceLauncherItems("__containers", "", REPOS, WORKSPACE_CONTAINERS, "missing");
    expect(containers).toHaveLength(WORKSPACE_CONTAINERS.length);
    expect(filterWorkspaceLauncherItems("__setup", "", REPOS, WORKSPACE_CONTAINERS, "unconfigured")).toEqual([]);
    const wvrdz = filterWorkspaceLauncherItems("wvrdz", "", REPOS, WORKSPACE_CONTAINERS, "ready");
    expect(wvrdz).toEqual([{ kind: "repo", repo: REPOS[2] }]);
  });
});
