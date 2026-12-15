import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { TabLauncherOverlay, type TabLauncherController } from "./tab-launcher-overlay";
import { count as overlayCount } from "@/lib/overlay-presence";
import { TAB_LAUNCHER_HOLD_MS, TAB_LAUNCHER_TAP_GRACE_MS } from "@/lib/tab-launcher";
import type { Layout, Rect } from "@/lib/surface-layout";

function renderOverlay(overrides: Partial<React.ComponentProps<typeof TabLauncherOverlay>> = {}) {
  const controllerRef = createRef<TabLauncherController>();
  const onLaunch = vi.fn();
  const onSplitRefused = vi.fn();
  const onPhaseChange = vi.fn();

  const defaultSnapshot = () => ({
    tree: { leaf: "tty" } as Layout,
    focusedLeafId: "tty",
    box: { x: 0, y: 0, w: 1000, h: 600 } as Rect,
    measured: true,
    sizes: undefined,
    zoomed: false,
  });

  const result = render(
    <TabLauncherOverlay
      controllerRef={controllerRef}
      sessionName="alpha"
      inGitRepo={true}
      canFork={true}
      getLayoutSnapshot={defaultSnapshot}
      onLaunch={onLaunch}
      onSplitRefused={onSplitRefused}
      onPhaseChange={onPhaseChange}
      {...overrides}
    />,
  );

  return {
    ...result,
    controller: controllerRef.current!,
    onLaunch,
    onSplitRefused,
    onPhaseChange,
  };
}

describe("TabLauncherOverlay", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    document.body.innerHTML = "";
  });

  it("renders nothing on quick tap (< 180ms) and launches term-here on release", () => {
    const { controller, onLaunch } = renderOverlay();

    act(() => {
      controller.startHold("tab");
      vi.advanceTimersByTime(100);
    });
    expect(screen.queryByTestId("tab-launcher-overlay")).toBeNull();
    expect(overlayCount("modal")).toBe(0);

    act(() => {
      controller.releaseHold();
    });
    expect(onLaunch).toHaveBeenCalledTimes(1);
    expect(onLaunch).toHaveBeenCalledWith("term-here", "tab");
  });

  it("renders Phase 1 target highlight + radial clock during 180-700ms hold, and early release launches term-here", () => {
    const { controller, onLaunch } = renderOverlay();

    act(() => {
      controller.startHold("split");
      vi.advanceTimersByTime(TAB_LAUNCHER_TAP_GRACE_MS + 120);
    });

    const overlay = screen.getByTestId("tab-launcher-overlay");
    expect(overlay).toHaveAttribute("data-phase", "holding");
    expect(screen.getByTestId("tab-launcher-target-zone")).toHaveTextContent("Split · Right half");
    expect(overlayCount("modal")).toBe(1);

    act(() => {
      controller.releaseHold();
    });
    expect(onLaunch).toHaveBeenCalledWith("term-here", "split");
    expect(screen.queryByTestId("tab-launcher-overlay")).toBeNull();
    expect(overlayCount("modal")).toBe(0);
  });

  it("fast-forwards Phase 1 to bloomed on ArrowDown and cancels on Escape", () => {
    const { controller, onLaunch } = renderOverlay();

    act(() => {
      controller.startHold("split");
      vi.advanceTimersByTime(TAB_LAUNCHER_TAP_GRACE_MS + 80);
    });
    expect(screen.getByTestId("tab-launcher-overlay")).toHaveAttribute("data-phase", "holding");

    act(() => {
      fireEvent.keyDown(window, { key: "ArrowDown" });
    });
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(onLaunch).not.toHaveBeenCalled();
  });

  it("cancels Phase 1 hold on Escape with nothing launched", () => {
    const { controller, onLaunch } = renderOverlay();

    act(() => {
      controller.startHold("tab");
      vi.advanceTimersByTime(TAB_LAUNCHER_TAP_GRACE_MS + 80);
    });
    expect(screen.getByTestId("tab-launcher-overlay")).toHaveAttribute("data-phase", "holding");

    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.queryByTestId("tab-launcher-overlay")).toBeNull();
    expect(onLaunch).not.toHaveBeenCalled();
  });

  it("latches open 2x3 matrix at 700ms and navigates with arrow keys + Enter + Tab destination toggle", () => {
    const focusAnchor = document.createElement("button");
    document.body.appendChild(focusAnchor);
    focusAnchor.focus();

    const { controller, onLaunch } = renderOverlay();

    act(() => {
      controller.startHold("split");
      vi.advanceTimersByTime(TAB_LAUNCHER_HOLD_MS + 40);
    });

    expect(screen.getByRole("dialog", { name: "Split View — New Tab" })).toBeInTheDocument();

    // Releasing trigger key after bloom leaves dialog open.
    act(() => {
      controller.releaseHold();
    });
    expect(screen.getByRole("dialog")).toBeInTheDocument();

    // ArrowRight -> col 1 (term-wt), ArrowDown -> agent-wt, Tab -> switch to New Tab.
    act(() => {
      fireEvent.keyDown(window, { key: "ArrowRight" });
      fireEvent.keyDown(window, { key: "ArrowDown" });
      fireEvent.keyDown(window, { key: "Tab" });
    });
    expect(screen.getByTestId("launcher-option-agent-wt")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("dialog", { name: "New Tab" })).toBeInTheDocument();

    act(() => {
      fireEvent.keyDown(window, { key: "Enter" });
    });
    expect(onLaunch).toHaveBeenCalledWith("agent-wt", "tab");
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("supports quick-launch digits 1-6, disables gated options, and restores focus on scrim dismiss", () => {
    const focusAnchor = document.createElement("button");
    document.body.appendChild(focusAnchor);
    focusAnchor.focus();

    const { controller, onLaunch } = renderOverlay({
      inGitRepo: false,
      canFork: false,
    });

    act(() => {
      controller.openBloomed("tab");
    });

    expect(screen.getByTestId("launcher-option-fork-here")).toBeDisabled();
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveTextContent("no active agent");
    expect(screen.getByTestId("launcher-option-term-wt")).toBeDisabled();
    expect(screen.getByTestId("launcher-option-term-wt")).toHaveTextContent("not a git repo");

    // Disabled key "4" does nothing.
    act(() => {
      fireEvent.keyDown(window, { key: "4" });
    });
    expect(onLaunch).not.toHaveBeenCalled();

    // Scrim click dismisses and restores focus.
    act(() => {
      fireEvent.click(screen.getByTestId("tab-launcher-scrim"));
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(focusAnchor);

    // Enabled key "2" launches agent-here immediately.
    act(() => {
      controller.openBloomed("tab");
    });
    act(() => {
      fireEvent.keyDown(window, { key: "2" });
    });
    expect(onLaunch).toHaveBeenCalledWith("agent-here", "tab");
  });

  it("refuses split trigger cleanly when layout hits the 150x100 size floor", () => {
    const { controller, onLaunch, onSplitRefused } = renderOverlay({
      getLayoutSnapshot: () => ({
        tree: { leaf: "tty" },
        focusedLeafId: "tty",
        box: { x: 0, y: 0, w: 260, h: 180 },
        measured: true,
        sizes: undefined,
        zoomed: false,
      }),
    });

    act(() => {
      controller.startHold("split");
    });

    expect(onSplitRefused).toHaveBeenCalledTimes(1);
    expect(onLaunch).not.toHaveBeenCalled();
    expect(screen.queryByTestId("tab-launcher-overlay")).toBeNull();
  });

  it("ignores startHold while bloomed or holding and handles same-tick ArrowRight + Enter", () => {
    const { controller, onLaunch } = renderOverlay();

    act(() => {
      controller.openBloomed("split");
    });
    expect(screen.getByRole("dialog", { name: "Split View — New Tab" })).toBeInTheDocument();

    // Re-pressing the trigger chord while bloomed must not reset to arming or launch on release.
    act(() => {
      controller.startHold("tab");
      controller.releaseHold();
    });
    expect(screen.getByRole("dialog", { name: "Split View — New Tab" })).toBeInTheDocument();
    expect(onLaunch).not.toHaveBeenCalled();

    // Same-tick ArrowRight + Enter reads updated selectionRef without waiting for a re-render.
    act(() => {
      fireEvent.keyDown(window, { key: "ArrowRight" });
      fireEvent.keyDown(window, { key: "Enter" });
    });
    expect(onLaunch).toHaveBeenCalledTimes(1);
    expect(onLaunch).toHaveBeenCalledWith("term-wt", "split");
  });

  it("renders agent-aware fork subtitles and disabled reasons for non-forkable and untracked agents", () => {
    const forkable = renderOverlay({
      inGitRepo: true,
      canFork: true,
      agentProvider: "codex",
    });
    act(() => {
      forkable.controller.openBloomed("tab");
    });
    expect(screen.getByTestId("launcher-option-fork-here")).toBeEnabled();
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveTextContent("Branch codex chat here");
    expect(screen.getByTestId("launcher-option-fork-wt")).toHaveTextContent("Fresh worktree + codex fork");
    forkable.unmount();

    const nonForkable = renderOverlay({
      inGitRepo: true,
      canFork: false,
      agentProvider: "agy",
    });
    act(() => {
      nonForkable.controller.openBloomed("tab");
    });
    expect(screen.getByTestId("launcher-option-fork-here")).toBeDisabled();
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveTextContent("agy cannot fork");
    expect(screen.getByTestId("launcher-option-fork-wt")).toHaveTextContent("agy cannot fork");
    nonForkable.unmount();

    const untracked = renderOverlay({
      inGitRepo: true,
      canFork: false,
      agentPaneAvailable: true,
    });
    act(() => {
      untracked.controller.openBloomed("tab");
    });
    expect(screen.getByTestId("launcher-option-fork-here")).toBeDisabled();
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveTextContent("session not tracked");
    untracked.unmount();
  });
});
