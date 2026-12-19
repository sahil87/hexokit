import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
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
  addHopRepo: vi.fn(),
  cloneHopRepo: vi.fn(),
  removeHopRepo: vi.fn(),
  cloneHopWorkspace: vi.fn(),
  getDirectories: vi.fn(),
}));

const mockGetHopRepos = vi.mocked(client.getHopRepos);
const mockScanHopRepos = vi.mocked(client.scanHopRepos);
const mockAddHopRepo = vi.mocked(client.addHopRepo);
const mockCloneHopRepo = vi.mocked(client.cloneHopRepo);
const mockRemoveHopRepo = vi.mocked(client.removeHopRepo);
const mockGetDirectories = vi.mocked(client.getDirectories);

const SAMPLE_REPOS: client.HopRepo[] = [
  {
    name: "hexokit",
    path: "/home/u/code/sahil87/hexokit",
    url: "git@github.com:sahil87/hexokit.git",
    group: "sahil87",
    cloned: true,
    worktrees: [
      { name: "main", path: "/home/u/code/sahil87/hexokit", dirty: false, unpushed: 0 },
      { name: "bright-lagoon", path: "/home/u/code/sahil87/hexokit.worktrees/bright-lagoon", dirty: true, unpushed: 2 },
    ],
  },
  {
    name: "fab-kit",
    path: "/home/u/code/sahil87/fab-kit",
    url: "git@github.com:sahil87/fab-kit.git",
    group: "sahil87",
    cloned: true,
  },
  {
    name: "planner",
    path: "/home/u/code/sahil87/planner",
    url: "git@github.com:sahil87/planner.git",
    group: "sahil87",
    cloned: false,
  },
  {
    name: "loom",
    path: "/home/u/code/wvrdz/loom",
    url: "git@github.com:wvrdz/loom.git",
    group: "wvrdz",
    cloned: true,
  },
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
  const onCloneWorkspace = vi.fn();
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
      onCloneWorkspace={onCloneWorkspace}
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
    onCloneWorkspace,
    onJumpWorkspace,
  };
}

async function flushPromises() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("WorkspaceLauncherOverlay v2", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    mockGetHopRepos.mockResolvedValue({ status: "ready", repos: SAMPLE_REPOS });
    mockScanHopRepos.mockResolvedValue({ status: "ready", repos: SAMPLE_REPOS, output: "registered 4" });
    mockAddHopRepo.mockResolvedValue({ status: "ready", repos: SAMPLE_REPOS, output: "added" });
    mockCloneHopRepo.mockResolvedValue({
      ok: true,
      repo: { ...SAMPLE_REPOS[2], cloned: true },
    });
    mockRemoveHopRepo.mockResolvedValue({
      status: "ready",
      repos: SAMPLE_REPOS.filter((r) => r.name !== "planner"),
    });
    mockGetDirectories.mockResolvedValue(["/home/u/scratch/demo-a", "/home/u/scratch/demo-b"]);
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

  it("measures live <aside aria-label='Sidebar'> rect and updates on resize, plus New Group & App Window zones", async () => {
    const aside = document.createElement("aside");
    aside.setAttribute("aria-label", "Sidebar");
    let width = 292;
    aside.getBoundingClientRect = () =>
      ({
        left: 8,
        top: 68,
        width,
        height: 700,
        right: 8 + width,
        bottom: 768,
        x: 8,
        y: 68,
        toJSON: () => {},
      }) as DOMRect;
    const section = document.createElement("div");
    section.setAttribute("data-server", "hexokit");
    section.getBoundingClientRect = () =>
      ({
        left: 12,
        top: 140,
        width: 280,
        height: 110,
        right: 292,
        bottom: 250,
        x: 12,
        y: 140,
        toJSON: () => {},
      }) as DOMRect;
    aside.appendChild(section);
    document.body.appendChild(aside);

    const { controller } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    const zone = screen.getByTestId("workspace-launcher-target-zone");
    expect(zone.style.left).toBe("8px");
    expect(zone.style.top).toBe("68px");
    expect(zone.style.width).toBe("292px");
    expect(zone.style.height).toBe("700px");
    expect(screen.getByTestId("workspace-launcher-spatial-badge").className).toContain("-top-2.5");

    width = 340;
    act(() => {
      fireEvent(window, new Event("resize"));
    });
    expect(zone.style.width).toBe("340px");

    // Switch to Containers -> item 0 is New Group (measures [data-server="hexokit"])
    fireEvent.click(screen.getByTestId("rail-__containers"));
    expect(zone.style.top).toBe("140px");
    expect(zone.style.height).toBe("110px");

    // Select New App Window -> falls back to inset-2 full viewport
    fireEvent.mouseEnter(screen.getByTestId("launcher-container-new-app-win"));
    expect(zone.style.width).toBe("");
    expect(zone.className).toContain("inset-2");
  });

  it("cycles boot mode strictly Shell <-> Agent without Operator in header toggle", async () => {
    const { controller } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    const toggle = screen.getByTestId("workspace-boot-mode-toggle");
    expect(toggle).toHaveTextContent("Shell");
    expect(toggle).toHaveTextContent("Agent");
    expect(toggle).not.toHaveTextContent("Operator");

    act(() => {
      fireEvent.keyDown(window, { key: "Tab" });
    });
    expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-boot-mode", "agent");

    act(() => {
      fireEvent.keyDown(window, { key: "Tab" });
    });
    expect(screen.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-boot-mode", "shell");
  });

  it("auto-focuses filter input on bloom, retires bare 1-9, uses single Esc to dismiss empty filter, and drops redundant -> nextName pill", async () => {
    const { controller, onCreateWorkspace, onJumpWorkspace } = renderLauncher();

    act(() => {
      controller.startHold();
      vi.advanceTimersByTime(WORKSPACE_LAUNCHER_HOLD_MS + 20);
    });
    await flushPromises();

    const filterInput = screen.getByLabelText("Filter workspaces and hop repos");
    expect(document.activeElement).toBe(filterInput);

    // Row diet: open repo shows "1 open" + "Jump ↗" without "→ hexokit-2" and no [1]/[2] keycaps
    const hexokitRow = screen.getByTestId("launcher-repo-hexokit");
    expect(hexokitRow).toHaveTextContent("1 open");
    expect(hexokitRow).toHaveTextContent("Jump ↗");
    expect(hexokitRow).not.toHaveTextContent("→ hexokit-2");
    expect(within(hexokitRow).queryByText("1")).toBeNull();

    // Uncloned repo shows URL -> path + clone in pane badge
    const plannerRow = screen.getByTestId("launcher-repo-planner");
    expect(plannerRow).toHaveTextContent("git@github.com:sahil87/planner.git");
    expect(plannerRow).toHaveTextContent("clone in pane");

    // Bare key "2" does NOT launch item 2 (1-9 quick-launch retired)
    act(() => {
      fireEvent.keyDown(filterInput, { key: "2", code: "Digit2" });
    });
    expect(onCreateWorkspace).not.toHaveBeenCalled();

    // Typing directly filters the list without pressing / first
    fireEvent.change(filterInput, { target: { value: "loom" } });
    expect(screen.getByTestId("launcher-repo-loom")).toBeInTheDocument();
    expect(screen.queryByTestId("launcher-repo-hexokit")).toBeNull();

    // Clicking Clear clears the filter and keeps focus in filterInput
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(filterInput).toHaveValue("");
    expect(document.activeElement).toBe(filterInput);

    // First Esc on non-empty filter clears it and keeps focus in filterInput
    fireEvent.change(filterInput, { target: { value: "loom" } });
    act(() => {
      fireEvent.keyDown(filterInput, { key: "Escape" });
    });
    expect(filterInput).toHaveValue("");
    expect(document.activeElement).toBe(filterInput);
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    // Esc on empty filter dismisses immediately (no intermediate blur step)
    act(() => {
      fireEvent.keyDown(filterInput, { key: "Escape" });
    });
    expect(screen.queryByRole("dialog")).toBeNull();

    // Re-open: Shift+Enter jumps to selected open repo (hexokit)
    act(() => {
      controller.openBloomed();
    });
    await flushPromises();
    const reopenedFilter = screen.getByLabelText("Filter workspaces and hop repos");
    expect(document.activeElement).toBe(reopenedFilter);
    act(() => {
      fireEvent.keyDown(reopenedFilter, { key: "Enter", shiftKey: true });
    });
    expect(onJumpWorkspace).toHaveBeenCalledWith("hexokit");
  });

  it("supports status filter chips (All / Open / Not cloned)", async () => {
    const { controller } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    expect(screen.getByTestId("launcher-status-chip-all")).toHaveTextContent("All (3)");
    expect(screen.getByTestId("launcher-status-chip-open")).toHaveTextContent("Open (1)");
    expect(screen.getByTestId("launcher-status-chip-uncloned")).toHaveTextContent("Not cloned (1)");

    fireEvent.click(screen.getByTestId("launcher-status-chip-open"));
    expect(screen.getByTestId("launcher-repo-hexokit")).toBeInTheDocument();
    expect(screen.queryByTestId("launcher-repo-planner")).toBeNull();

    fireEvent.click(screen.getByTestId("launcher-status-chip-uncloned"));
    expect(screen.getByTestId("launcher-repo-planner")).toBeInTheDocument();
    expect(screen.queryByTestId("launcher-repo-hexokit")).toBeNull();
  });

  it("Smart Filter detects git URLs for C1 clone and local paths for Add-to-hop / Open-only", async () => {
    const { controller, onCloneWorkspace, onCreateWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    const filterInput = screen.getByLabelText("Filter workspaces and hop repos");
    fireEvent.change(filterInput, { target: { value: "git@github.com:acme/rocket.git" } });
    const urlCard = screen.getByTestId("launcher-smart-url-action");
    expect(urlCard).toHaveTextContent("Clone & register rocket via hop");
    fireEvent.click(urlCard);
    expect(onCloneWorkspace).toHaveBeenCalledWith({
      server: "rocket",
      url: "git@github.com:acme/rocket.git",
      group: "sahil87",
      bootMode: "shell",
    });

    // Re-open and test local path mode with directory suggestions
    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    const filterInput2 = screen.getByLabelText("Filter workspaces and hop repos");
    fireEvent.change(filterInput2, { target: { value: "~/scratch/demo" } });
    expect(screen.getByTestId("launcher-smart-path-add")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-smart-path-open")).toBeInTheDocument();

    act(() => {
      vi.advanceTimersByTime(320);
    });
    await flushPromises();
    expect(mockGetDirectories).toHaveBeenCalledWith("~/scratch/demo");
    expect(screen.getAllByTestId("launcher-dir-suggestion")).toHaveLength(2);

    fireEvent.click(screen.getByTestId("launcher-smart-path-add"));
    await flushPromises();
    expect(mockAddHopRepo).toHaveBeenCalledWith("~/scratch/demo", "sahil87");
    expect(onCreateWorkspace).toHaveBeenCalledWith("demo", "~/scratch/demo", "shell");
  });

  it("opens always-on Scan drawer with -p preview, -g group, and + Add / URL drawer", async () => {
    const { controller, onCloneWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed({ openDrawer: "scan" });
    });
    await flushPromises();

    const scanDrawer = screen.getByTestId("launcher-scan-drawer");
    fireEvent.change(within(scanDrawer).getByLabelText("Scan directory"), {
      target: { value: "~/work" },
    });
    fireEvent.change(within(scanDrawer).getByLabelText("Scan group"), {
      target: { value: "work" },
    });
    fireEvent.change(within(scanDrawer).getByLabelText("Scan depth"), {
      target: { value: "2" },
    });

    mockScanHopRepos.mockResolvedValueOnce({
      status: "ready",
      repos: SAMPLE_REPOS,
      output: "+ would add work/alpha",
      dryRun: true,
    });
    fireEvent.click(within(scanDrawer).getByRole("button", { name: "Preview (-p)" }));
    await flushPromises();

    expect(mockScanHopRepos).toHaveBeenCalledWith("~/work", {
      depth: 2,
      group: "work",
      dryRun: true,
    });
    expect(screen.getByTestId("launcher-scan-preview")).toHaveTextContent("+ would add work/alpha");

    fireEvent.click(within(scanDrawer).getByRole("button", { name: "Apply now" }));
    await flushPromises();
    expect(mockScanHopRepos).toHaveBeenCalledWith("~/work", {
      depth: 2,
      group: "work",
      dryRun: false,
    });

    // Toggle + Add / URL drawer
    fireEvent.click(screen.getByTestId("launcher-add-toggle"));
    const addDrawer = screen.getByTestId("launcher-add-drawer");
    fireEvent.change(within(addDrawer).getByLabelText("Git URL to clone"), {
      target: { value: "https://github.com/acme/nova.git" },
    });
    fireEvent.click(within(addDrawer).getByRole("button", { name: "Clone in pane" }));
    expect(onCloneWorkspace).toHaveBeenCalledWith({
      server: "nova",
      url: "https://github.com/acme/nova.git",
      group: "sahil87",
      bootMode: "shell",
    });
  });

  it("expands lazy worktrees (⑂ N) cleanly and degrades silently when ?trees=1 fails", async () => {
    const { controller, onCreateWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    expect(mockGetHopRepos).toHaveBeenCalledWith({ trees: true });
    const wtToggle = screen.getByTestId("launcher-wt-toggle-hexokit");
    expect(wtToggle).toHaveTextContent("⑂ 2");
    fireEvent.click(wtToggle);

    const wtRow = screen.getByTestId("launcher-wt-row-hexokit-bright-lagoon");
    fireEvent.click(wtRow);
    expect(onCreateWorkspace).toHaveBeenCalledWith(
      "hexokit-bright-lagoon",
      "/home/u/code/sahil87/hexokit.worktrees/bright-lagoon",
      "shell",
    );

    // Failure of --trees keeps fast repo list intact without error.
    mockGetHopRepos
      .mockResolvedValueOnce({ status: "ready", repos: SAMPLE_REPOS })
      .mockRejectedValueOnce(new Error("wt timeout"));
    act(() => {
      controller.openBloomed();
    });
    await flushPromises();
    expect(screen.getByTestId("launcher-repo-hexokit")).toBeInTheDocument();
  });

  it("supports inline two-step × -> Confirm rm without closing the launcher", async () => {
    const { controller } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    fireEvent.click(screen.getByTestId("launcher-rm-planner"));
    const confirmBtn = screen.getByTestId("launcher-rm-confirm-planner");
    fireEvent.click(confirmBtn);
    await flushPromises();

    expect(mockRemoveHopRepo).toHaveBeenCalledWith("planner");
    expect(screen.queryByTestId("launcher-repo-planner")).toBeNull();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("launches uncloned repo via C1 clone-workspace and runs C2 batch Clone all missing with Cancel & Retry in terminal", async () => {
    const { controller, onCloneWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    // Single uncloned repo -> C1 terminal-first clone
    fireEvent.click(screen.getByTestId("launcher-repo-planner"));
    expect(onCloneWorkspace).toHaveBeenCalledWith({
      server: "planner",
      name: "planner",
      bootMode: "shell",
    });

    // Re-open with 2 uncloned repos and test C2 batch clone failure + Retry in terminal
    mockGetHopRepos.mockResolvedValue({
      status: "ready",
      repos: [
        ...SAMPLE_REPOS,
        {
          name: "outbox",
          path: "/home/u/code/sahil87/outbox",
          url: "git@github.com:sahil87/outbox.git",
          group: "sahil87",
          cloned: false,
        },
      ],
    });
    mockCloneHopRepo
      .mockRejectedValueOnce(new Error("ssh permission denied"))
      .mockResolvedValueOnce({
        ok: true,
        repo: {
          name: "outbox",
          path: "/home/u/code/sahil87/outbox",
          url: "git@github.com:sahil87/outbox.git",
          group: "sahil87",
          cloned: true,
        },
      });

    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    const batchBtn = screen.getByTestId("launcher-clone-all-missing");
    expect(batchBtn).toHaveTextContent("Clone all missing (2)");
    fireEvent.click(batchBtn);
    await flushPromises();

    const panel = screen.getByTestId("launcher-batch-clone-panel");
    expect(panel).toHaveTextContent("✗ planner: ssh permission denied");
    expect(panel).toHaveTextContent("✓ outbox");

    fireEvent.click(within(panel).getByRole("button", { name: "Retry in terminal" }));
    expect(onCloneWorkspace).toHaveBeenCalledWith({
      server: "planner",
      name: "planner",
      bootMode: "shell",
    });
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

    expect(mockScanHopRepos).toHaveBeenCalledWith("~/projects", {
      depth: 3,
      dryRun: false,
    });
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

  it("returns focus to filter input when closing an inline drawer via Esc and does not launch on bare/shifted Digit keys", async () => {
    const { controller, onJumpWorkspace, onCreateWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed({ openDrawer: "scan" });
    });
    await flushPromises();

    const filterInput = screen.getByLabelText("Filter workspaces and hop repos");
    expect(document.activeElement).not.toBe(filterInput);

    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.queryByTestId("launcher-scan-drawer")).toBeNull();
    expect(document.activeElement).toBe(filterInput);

    act(() => {
      fireEvent.keyDown(window, { code: "Digit1", key: "!", shiftKey: true });
      fireEvent.keyDown(window, { code: "Digit2", key: "2" });
    });
    expect(onJumpWorkspace).not.toHaveBeenCalled();
    expect(onCreateWorkspace).not.toHaveBeenCalled();
  });

  it("does not intercept Enter/Arrow keys inside Scan/+Add drawers, row buttons, or <select>", async () => {
    const { controller, onCreateWorkspace, onCloneWorkspace } = renderLauncher();

    act(() => {
      controller.openBloomed({ openDrawer: "scan" });
    });
    await flushPromises();

    // 1. ArrowDown inside Scan depth <select> must NOT be prevented or move list selection
    const depthSelect = screen.getByLabelText("Scan depth");
    depthSelect.focus();
    const arrowNotCancelled = fireEvent.keyDown(depthSelect, { key: "ArrowDown" });
    expect(arrowNotCancelled).toBe(true);

    // 2. Enter on Preview (-p) button must NOT trigger background workspace launch
    const previewBtn = screen.getByRole("button", { name: "Preview (-p)" });
    previewBtn.focus();
    fireEvent.keyDown(previewBtn, { key: "Enter" });
    expect(onCreateWorkspace).not.toHaveBeenCalled();

    // 3. Enter inside Scan directory <input> runs handleScan(false), NOT onCreateWorkspace
    const scanInput = screen.getByLabelText("Scan directory");
    fireEvent.change(scanInput, { target: { value: "~/work" } });
    fireEvent.keyDown(scanInput, { key: "Enter" });
    await flushPromises();
    expect(mockScanHopRepos).toHaveBeenCalledWith("~/work", { depth: 3, dryRun: false });
    expect(onCreateWorkspace).not.toHaveBeenCalled();

    // 4. Open + Add / URL drawer -> Enter in Git URL input submits URL clone, NOT background repo
    fireEvent.click(screen.getByTestId("launcher-add-toggle"));
    const urlInput = screen.getByLabelText("Git URL to clone");
    fireEvent.change(urlInput, { target: { value: "git@github.com:acme/rocket.git" } });
    fireEvent.keyDown(urlInput, { key: "Enter" });
    expect(onCloneWorkspace).toHaveBeenCalledWith({
      server: "rocket",
      url: "git@github.com:acme/rocket.git",
      group: "sahil87",
      bootMode: "shell",
    });
    expect(onCreateWorkspace).not.toHaveBeenCalled();

    // 5. Re-open with no drawer; Enter on row action button (×) must NOT launch workspace
    act(() => {
      controller.openBloomed();
    });
    await flushPromises();
    const rmBtn = screen.getByTestId("launcher-rm-planner");
    rmBtn.focus();
    fireEvent.keyDown(rmBtn, { key: "Enter" });
    expect(onCreateWorkspace).not.toHaveBeenCalled();
  });

  it("discards stale in-flight ?trees=1 response after hopData mutation (fetchGenRef)", async () => {
    let resolveTrees!: (val: client.HopReposResponse) => void;
    mockGetHopRepos
      .mockResolvedValueOnce({ status: "ready", repos: SAMPLE_REPOS })
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveTrees = resolve;
          }),
      );

    const { controller } = renderLauncher();
    act(() => {
      controller.openBloomed();
    });
    await flushPromises();

    // Remove planner while ?trees=1 is still in flight
    fireEvent.click(screen.getByTestId("launcher-rm-planner"));
    fireEvent.click(screen.getByTestId("launcher-rm-confirm-planner"));
    await flushPromises();
    expect(screen.queryByTestId("launcher-repo-planner")).toBeNull();

    // Now the stale ?trees=1 resolves with planner still present -> must be discarded
    await act(async () => {
      resolveTrees({ status: "ready", repos: SAMPLE_REPOS });
      await Promise.resolve();
    });
    expect(screen.queryByTestId("launcher-repo-planner")).toBeNull();
  });
});
