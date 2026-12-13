import { describe, it, expect, beforeEach, vi } from "vitest";
import { renderHook, act } from "@testing-library/react";
import {
  WORK_FILTER_OPEN_KEY,
  WORK_FILTER_WORKSPACES_KEY,
  resolveWorkspaceFilter,
  useWorkFilterOpen,
  useWorkspaceFilter,
} from "./use-workspace-filter";
import { SESSIONS_SCOPE_KEY } from "./use-sessions-scope";

const SERVERS = [
  { name: "hexokit" },
  { name: "hexokit-2" },
  { name: "lifetracker" },
  { name: "gig" },
];

beforeEach(() => {
  localStorage.clear();
});

describe("resolveWorkspaceFilter", () => {
  it("defaults to single current workspace when sessionsScope is current and no pins exist", () => {
    const res = resolveWorkspaceFilter({
      sessionsScope: "current",
      pinnedWorkspaces: [],
      currentServer: "hexokit-2",
      servers: SERVERS,
    });
    expect(res.mode).toBe("single");
    expect(res.selectedNames).toEqual(["hexokit-2"]);
    expect(res.visibleServers.map((s) => s.name)).toEqual(["hexokit-2"]);
    expect(res.isAll).toBe(false);
    expect(res.showWorkspaceHeaders).toBe(false);
  });

  it("shows all workspaces with headers when sessionsScope is all and no pins exist", () => {
    const res = resolveWorkspaceFilter({
      sessionsScope: "all",
      pinnedWorkspaces: [],
      currentServer: "hexokit-2",
      servers: SERVERS,
    });
    expect(res.mode).toBe("all");
    expect(res.selectedNames).toEqual([]);
    expect(res.visibleServers).toHaveLength(4);
    expect(res.isAll).toBe(true);
    expect(res.showWorkspaceHeaders).toBe(true);
  });

  it("hides workspace headers even in all mode when only 1 server exists", () => {
    const res = resolveWorkspaceFilter({
      sessionsScope: "all",
      pinnedWorkspaces: [],
      currentServer: "hexokit",
      servers: [{ name: "hexokit" }],
    });
    expect(res.isAll).toBe(true);
    expect(res.showWorkspaceHeaders).toBe(false);
  });

  it("supports multi-select (2+ pinned workspaces) and shows workspace headers", () => {
    const res = resolveWorkspaceFilter({
      sessionsScope: "current",
      pinnedWorkspaces: ["hexokit-2", "lifetracker"],
      currentServer: "hexokit-2",
      servers: SERVERS,
    });
    expect(res.mode).toBe("multi");
    expect(res.selectedNames).toEqual(["hexokit-2", "lifetracker"]);
    expect(res.visibleServers.map((s) => s.name)).toEqual(["hexokit-2", "lifetracker"]);
    expect(res.isAll).toBe(false);
    expect(res.showWorkspaceHeaders).toBe(true);
  });

  it("lazily prunes deleted/stale pinned workspaces and falls back when empty", () => {
    const partial = resolveWorkspaceFilter({
      sessionsScope: "all",
      pinnedWorkspaces: ["hexokit-2", "deleted-ws"],
      currentServer: "hexokit",
      servers: SERVERS,
    });
    expect(partial.mode).toBe("single");
    expect(partial.selectedNames).toEqual(["hexokit-2"]);
    expect(partial.showWorkspaceHeaders).toBe(false);

    const allGone = resolveWorkspaceFilter({
      sessionsScope: "all",
      pinnedWorkspaces: ["gone-1", "gone-2"],
      currentServer: "hexokit",
      servers: SERVERS,
    });
    expect(allGone.mode).toBe("all");
    expect(allGone.visibleServers).toHaveLength(4);
  });
});

describe("useWorkspaceFilter", () => {
  it("supports multi-select toggling: 1 -> 2 -> 1 (switches) -> All", () => {
    const onSwitch = vi.fn();
    const { result } = renderHook(
      ({ currentServer }) => useWorkspaceFilter({ servers: SERVERS, currentServer }),
      { initialProps: { currentServer: "hexokit-2" as string | null } },
    );

    // Default: current single workspace
    expect(result.current.selectedNames).toEqual(["hexokit-2"]);
    expect(result.current.showWorkspaceHeaders).toBe(false);

    // Click a 2nd workspace -> multi-select, no forced navigation
    act(() => result.current.toggleWorkspace("lifetracker", onSwitch));
    expect(result.current.mode).toBe("multi");
    expect(result.current.selectedNames).toEqual(["hexokit-2", "lifetracker"]);
    expect(result.current.showWorkspaceHeaders).toBe(true);
    expect(onSwitch).not.toHaveBeenCalled();

    // Deselect first workspace -> sole remaining workspace triggers switch
    act(() => result.current.toggleWorkspace("hexokit-2", onSwitch));
    expect(result.current.mode).toBe("single");
    expect(result.current.selectedNames).toEqual(["lifetracker"]);
    expect(result.current.showWorkspaceHeaders).toBe(false);
    expect(onSwitch).toHaveBeenCalledWith("lifetracker");

    // Deselect sole workspace -> All
    act(() => result.current.toggleWorkspace("lifetracker", onSwitch));
    expect(result.current.mode).toBe("all");
    expect(result.current.isAll).toBe(true);
    expect(result.current.selectedNames).toEqual([]);
    expect(localStorage.getItem(SESSIONS_SCOPE_KEY)).toBe("all");
    expect(localStorage.getItem(WORK_FILTER_WORKSPACES_KEY)).toBeNull();
  });

  it("clicking a workspace from All selects it and switches to it", () => {
    localStorage.setItem(SESSIONS_SCOPE_KEY, "all");
    const onSwitch = vi.fn();
    const { result, rerender } = renderHook(
      ({ currentServer }) => useWorkspaceFilter({ servers: SERVERS, currentServer }),
      { initialProps: { currentServer: "hexokit" as string | null } },
    );

    expect(result.current.isAll).toBe(true);

    act(() => result.current.toggleWorkspace("gig", onSwitch));
    expect(onSwitch).toHaveBeenCalledWith("gig");
    expect(result.current.selectedNames).toEqual(["gig"]);

    // Once navigation lands on gig, clears temporary pin to follow-current mode
    rerender({ currentServer: "gig" });
    expect(localStorage.getItem(WORK_FILTER_WORKSPACES_KEY)).toBeNull();
    expect(result.current.selectedNames).toEqual(["gig"]);

    // Subsequent external navigation follows naturally
    rerender({ currentServer: "lifetracker" });
    expect(result.current.selectedNames).toEqual(["lifetracker"]);
  });

  it("selectAll clears multi-select pin and sets sessionsScope to all", () => {
    const { result } = renderHook(() =>
      useWorkspaceFilter({ servers: SERVERS, currentServer: "hexokit-2" }),
    );
    act(() => result.current.toggleWorkspace("lifetracker"));
    expect(result.current.mode).toBe("multi");

    act(() => result.current.selectAll());
    expect(result.current.isAll).toBe(true);
    expect(localStorage.getItem(SESSIONS_SCOPE_KEY)).toBe("all");
    expect(localStorage.getItem(WORK_FILTER_WORKSPACES_KEY)).toBeNull();
  });

  it("syncs filter open state via hexokit-panel-server", () => {
    const a = renderHook(() => useWorkFilterOpen());
    const b = renderHook(() => useWorkFilterOpen());
    expect(a.result.current[0]).toBe(true);
    act(() => a.result.current[1](false));
    expect(b.result.current[0]).toBe(false);
    expect(localStorage.getItem(WORK_FILTER_OPEN_KEY)).toBe("false");
  });
});
