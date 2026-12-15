import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import {
  WorkspaceLauncherOverlay,
  type WorkspaceLauncherController,
} from "./workspace-launcher-overlay";
import * as client from "@/api/client";
import { count as overlayCount } from "@/lib/overlay-presence";
import {
  WORKSPACE_LAUNCHER_HOLD_MS,
  WORKSPACE_LAUNCHER_TAP_GRACE_MS,
} from "@/lib/workspace-launcher";
import type { ProjectSession } from "@/types";

vi.mock("@/api/client", async (importActual) => ({
  ...(await importActual<typeof import("@/api/client")>()),
  getHopRepos: vi.fn(),
  scanHopRepos: vi.fn(),
  cloneHopRepo: vi.fn(),
}));

const mockGetHopRepos = vi.mocked(client.getHopRepos);
const mockScanHopRepos = vi.mocked(client.scanHopRepos);
const mockCloneHopRepo = vi.mocked(client.cloneHopRepo);

const SAMPLE_REPOS: client.HopRepo[] = [
  { name: "hexokit", path: "/home/u/code/sahil87/hexokit", url: "", group: "sahil87", cloned: true },
  { name: "fab-kit", path: "/home/u/code/sahil87/fab-kit", url: "", group: "sahil87", cloned: true },
  { name: "planner", path: "/home/u/code/sahil87/planner", url: "", group: "sahil87", cloned: false },
  { name: "loom", path: "/home/u/code/wvrdz/loom", url: "", group: "wvrdz", cloned: true },
];

const SAMPLE_SESSIONS: Record<string, ProjectSession[]> = {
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
};

function renderLauncher(
  overrides: Partial<React.ComponentProps<typeof WorkspaceLauncherOverlay>> = {},
) {
  const controllerRef = createRef<WorkspaceLauncherController>();
  const onOpenNewSheet = vi.fn();
  const onNewGroup = vi.fn();
  const onNewAppWindow = vi.fn();
  const onCreateWorkspace = vi.fn();
  const onJumpWorkspace = vi.fn();

  const res = render(
    <WorkspaceLauncherOverlay
      controllerRef={controllerRef}
      activeServer="hexokit"
      currentPath="/home/u/code/sahil87/hexokit"
      sidebarOpen={true}
      hasActiveWorkspace={true}
      servers={["hexokit"]}
      sessionsByServer={SAMPLE_SESSIONS}
      canNewAppWindow={true}
      onOpenNewSheet={onOpenNewSheet}
      onNewGroup={onNewGroup}
      onNewAppWindow={onNewAppWindow}
      onCreateWorkspace={onCreateWorkspace}
      onJumpWorkspace={onJumpWorkspace}
      {...overrides}
    />,
  );

  return {
    ...res,
    controller: controllerRef.current!,
    onOpenNewSheet,
    onNewGroup,
    onNewAppWindow,
    onCreateWorkspace,
    onJumpWorkspace,
  };
}

async function flushPromises() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("WorkspaceLauncherOverlay", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    mockGetHopRepos.mockResolvedValue({ status: "ready", repos: SAMPLE_REPOS });
    mockScanHopRepos.mockResolvedValue({ status: "ready", repos: SAMPLE_REPOS, output: "registered 4" });
    mockCloneHopRepo.mockResolvedValue({
      ok: true,
      repo: { ...SAMPLE_REPOS[2], cloned: true },
    });
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.clearAllMocks();
    document.body.innerHTML = "";
  });

  it("renders nothing on quick tap (< 180ms) and opens NewSheet on release", () => {
    const { controller, onOpenNewSheet } = renderLauncher();

    act(() => {
      controller.startHold();
      vi.advanceTimersByTime(100);
    });
    expect(screen.queryByTestId("workspace-launcher-overlay")).toBeNull();
    expect(overlayCount("modal")).toBe(0);

    act(() => {
      controller.releaseHold();
    });
    expect(onOpenNewSheet).toHaveBeenCalledTimes(1);
  });

  it("renders Phase 1 radial dial during 180-700ms hold, supports ArrowDown fast-forward and Escape cancel", async () => {
    const { controller, onOpenNewSheet } = renderLauncher();

    act(() => {
      controller.startHold();
      vi.advanceTimersByTime(WORKSPACE_LAUNCHER_TAP_GRACE_MS + 120);
    });
    await flushPromises();

    expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "holding");
    expect(screen.getByTestId("workspace-launcher-target-zone")).toHaveTextContent("Workspace · hop");
    expect(overlayCount("modal")).toBe(1);

    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.queryByTestId("workspace-launcher-overlay")).toBeNull();
    expect(onOpenNewSheet).not.toHaveBeenCalled();

    act(() => {
      controller.startHold();
      vi.advanceTimersByTime(WORKSPACE_LAUNCHER_TAP_GRACE_MS + 120);
    });
    await flushPromises();
    act(() => {
      fireEvent.keyDown(window, { key: "ArrowDown" });
    });
    expect(screen.getByRole("dialog", { name: "New Workspace and Containers" })).toBeInTheDocument();
  });

  it("blooms at 700ms into Design 2, always-creates auto-unique workspace on Enter, and jumps on Jump ↗ / Shift+Enter", async () => {
    const { controller, onCreateWorkspace, onJumpWorkspace } = renderLauncher();

    act(() => {
      controller.startHold();
      vi.advanceTimersByTime(WORKSPACE_LAUNCHER_HOLD_MS + 20);
    });
    await flushPromises();

    expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "bloomed");
    expect(screen.getByTestId("rail-sahil87")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("launcher-repo-hexokit")).toHaveTextContent("1 open");
    expect(screen.getByTestId("launcher-repo-hexokit")).toHaveTextContent("→ hexokit-2");

    // Enter always creates an auto-uniqued workspace rather than jumping.
    act(() => {
      fireEvent.keyDown(window, { key: "Enter" });
    });
    expect(onCreateWorkspace).toHaveBeenCalledWith(
      "hexokit-2",
      "/home/u/code/sahil87/hexokit",
      "shell",
    );
    expect(onJumpWorkspace).not.toHaveBeenCalled();

    // Re-open bloomed and test Jump ↗ + Shift+Enter.
    act(() => {
      controller.openBloomed();
    });
    await flushPromises();
    act(() => {
      fireEvent.keyDown(window, { key: "Enter", shiftKey: true });
    });
    expect(onJumpWorkspace).toHaveBeenCalledWith("hexokit");
  });

  it("cycles boot mode on Tab and clones uncloned repos before creating", async () => {
    const { controller, onCreateWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    // Cycle Shell -> Agent -> Operator
    act(() => {
      fireEvent.keyDown(window, { key: "Tab" });
    });
    expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-boot-mode", "agent");
    act(() => {
      fireEvent.keyDown(window, { key: "Tab" });
    });
    expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-boot-mode", "operator");

    // Click uncloned `planner` repo -> clones via hop first then creates workspace.
    fireEvent.click(screen.getByTestId("launcher-repo-planner"));
    await flushPromises();

    expect(mockCloneHopRepo).toHaveBeenCalledWith("planner");
    expect(onCreateWorkspace).toHaveBeenCalledWith(
      "planner",
      "/home/u/code/sahil87/planner",
      "operator",
    );
  });

  it("filters across all hop groups with / input and clears filter on first Escape", async () => {
    const { controller } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    const filterInput = screen.getByLabelText("Filter workspaces and hop repos");
    fireEvent.change(filterInput, { target: { value: "loom" } });
    expect(screen.getByTestId("launcher-repo-loom")).toBeInTheDocument();
    expect(screen.queryByTestId("launcher-repo-hexokit")).toBeNull();

    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(filterInput).toHaveValue("");

    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("renders 1-click Scan card when hop is unconfigured and transitions live to ready", async () => {
    mockGetHopRepos.mockResolvedValue({ status: "unconfigured", repos: [] });
    const { controller } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    expect(screen.getByTestId("rail-__setup")).toHaveAttribute("aria-selected", "true");
    const scanInput = screen.getByLabelText("Directory to scan");
    expect(scanInput).toHaveValue("~/code");
    fireEvent.change(scanInput, { target: { value: "~/projects" } });
    fireEvent.click(screen.getByRole("button", { name: "Scan with hop" }));
    await flushPromises();

    expect(mockScanHopRepos).toHaveBeenCalledWith("~/projects");
    expect(screen.getByTestId("rail-sahil87")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-repo-hexokit")).toBeInTheDocument();
  });

  it("collapses cleanly to single-pane Containers when hop is missing", async () => {
    mockGetHopRepos.mockResolvedValue({ status: "missing", repos: [] });
    const { controller, onNewGroup } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    expect(screen.queryByRole("tablist")).toBeNull();
    expect(screen.queryByLabelText("Filter workspaces and hop repos")).toBeNull();
    fireEvent.click(screen.getByTestId("launcher-container-new-group"));
    expect(onNewGroup).toHaveBeenCalledTimes(1);
  });
});
