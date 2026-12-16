import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import type { FabAgentPreset, GigCli } from "@/api/client";
import { LAUNCHER_PRESET_MRU_KEY } from "@/lib/launcher-preset-mru";
import { TabLauncherOverlay, type TabLauncherController } from "./tab-launcher-overlay";
import { count as overlayCount } from "@/lib/overlay-presence";
import { TAB_LAUNCHER_HOLD_MS, TAB_LAUNCHER_TAP_GRACE_MS } from "@/lib/tab-launcher";
import type { Layout, Rect } from "@/lib/surface-layout";

const SAMPLE_CLIS: GigCli[] = [
  { name: "claude", source: "shipped", can: { run: true, resume: true, fork: true, export: true, import: true, native: true } },
  { name: "codex", source: "shipped", can: { run: true, resume: false, fork: true, export: true, import: true, native: false } },
  { name: "pi", source: "shipped", can: { run: true, resume: true, fork: true, export: true, import: true, native: false } },
  { name: "agy", source: "shipped", can: { run: true, resume: false, fork: false, export: true, import: false, native: false } },
  { name: "gemini", source: "shipped", can: { run: true, resume: false, fork: false, export: false, import: false, native: false } },
];

const SAMPLE_PRESETS: FabAgentPreset[] = [
  { name: "opus-codex-kimi", source: "user", session: { cli: "claude", model: "opus", effort: "high" } },
  { name: "repo-team", source: "repo", session: { cli: "claude", model: "sonnet", effort: "medium" } },
  { name: "codex", source: "shipped", session: { cli: "codex", model: "gpt-6.3-astra", effort: "high" } },
  { name: "pi-gemini", source: "shipped", session: { cli: "pi", model: "google-vertex/gemini-4-neon", effort: "high" } },
  { name: "antigravity", source: "shipped", session: { cli: "agy", model: "gemini-4-neon", effort: "high" } },
];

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
    localStorage.clear();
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

  it("omits Variant A2 preset strip cleanly when presets are absent or empty", () => {
    const { controller } = renderOverlay({ presets: [] });
    act(() => {
      controller.openBloomed("tab");
    });
    expect(screen.queryByTestId("launcher-preset-chips")).toBeNull();
    expect(screen.queryByTestId("launcher-preset-all-btn")).toBeNull();
    expect(screen.getByText("Tab tab/split · Esc dismiss")).toBeInTheDocument();
  });

  it("renders Variant A2 chip strip, subline, MRU promotion, and forwards selected preset on launch", () => {
    const { controller, onLaunch } = renderOverlay({
      canFork: true,
      canExport: true,
      agentProvider: "claude",
      presets: SAMPLE_PRESETS,
      clis: SAMPLE_CLIS,
      inheritedPresetName: "opus-codex-kimi",
    });

    act(() => {
      controller.openBloomed("tab");
    });

    // Auto is active by default and 3 diverse non-inherited MRU chips are seeded.
    expect(screen.getByTestId("launcher-preset-chip-auto")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("launcher-preset-chip-codex")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-preset-chip-pi-gemini")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-preset-chip-antigravity")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-preset-all-btn")).toHaveTextContent("All 5 ▾");
    expect(screen.getByTestId("launcher-preset-subline")).toHaveTextContent("inherited: opus-codex-kimi (claude · opus · high)");
    expect(screen.getByTestId("launcher-preset-subline")).toHaveTextContent("claude · native");

    // Click codex chip -> updates subline, matrix titles, fidelity badge, and promotes MRU.
    act(() => {
      fireEvent.click(screen.getByTestId("launcher-preset-chip-codex"));
    });
    expect(screen.getByTestId("launcher-preset-chip-codex")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("launcher-preset-subline")).toHaveTextContent("session: codex · gpt-6.3-astra · high");
    expect(screen.getByTestId("launcher-preset-subline")).toHaveTextContent("claude → codex · canonical");
    expect(screen.getByTestId("launcher-option-agent-here")).toHaveTextContent("Start codex");
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveTextContent("Switch → codex");

    // Launch Row 2 with key "3" -> forwards "codex".
    act(() => {
      fireEvent.keyDown(window, { key: "3" });
    });
    expect(onLaunch).toHaveBeenCalledWith("fork-here", "tab", "codex");
    expect(JSON.parse(localStorage.getItem(LAUNCHER_PRESET_MRU_KEY)!)[0]).toBe("codex");

    // Re-open resets selection back to Auto.
    act(() => {
      controller.openBloomed("tab");
    });
    expect(screen.getByTestId("launcher-preset-chip-auto")).toHaveAttribute("aria-pressed", "true");
  });

  it("supports [ / ] cycling without mutating localStorage and clamps disabled Row 2 selection", () => {
    const { controller } = renderOverlay({
      canFork: true,
      canExport: false,
      agentProvider: "claude",
      presets: SAMPLE_PRESETS,
      clis: SAMPLE_CLIS,
      inheritedPresetName: "opus-codex-kimi",
    });

    act(() => {
      controller.openBloomed("tab");
    });

    // Move selection to Row 2 (fork-here, enabled under Auto because canFork=true).
    act(() => {
      fireEvent.keyDown(window, { key: "ArrowDown" });
      fireEvent.keyDown(window, { key: "ArrowDown" });
    });
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveAttribute("aria-selected", "true");

    // Cycle forward with ] to opus-codex-kimi -> canExport=false disables Row 2 and clamps selection!
    act(() => {
      fireEvent.keyDown(window, { key: "]" });
    });
    expect(screen.getByTestId("launcher-preset-chip-opus-codex-kimi")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("launcher-option-fork-here")).toBeDisabled();
    expect(screen.getByTestId("launcher-option-fork-here")).toHaveTextContent("claude cannot export");
    expect(screen.getByTestId("launcher-option-agent-here")).toHaveAttribute("aria-selected", "true");
    // Cycling via [ / ] must not write localStorage.
    expect(localStorage.getItem(LAUNCHER_PRESET_MRU_KEY)).toBeNull();

    // Cycle back with [ returns to Auto and re-enables Row 2.
    act(() => {
      fireEvent.keyDown(window, { key: "[" });
    });
    expect(screen.getByTestId("launcher-preset-chip-auto")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("launcher-option-fork-here")).toBeEnabled();
  });

  it("opens searchable popover with P, groups presets, suppresses matrix hotkeys, and handles two-layer Esc", () => {
    const { controller, onLaunch } = renderOverlay({
      canFork: true,
      canExport: true,
      agentProvider: "claude",
      presets: SAMPLE_PRESETS,
      clis: SAMPLE_CLIS,
      inheritedPresetName: "opus-codex-kimi",
    });

    act(() => {
      controller.openBloomed("tab");
    });

    // Press P -> opens popover and focuses search input.
    act(() => {
      fireEvent.keyDown(window, { key: "p" });
    });
    const popover = screen.getByTestId("launcher-preset-popover");
    expect(popover).toBeInTheDocument();
    expect(popover).toHaveTextContent("Custom");
    expect(popover).toHaveTextContent("Repo");
    expect(popover).toHaveTextContent("Built-in");
    const search = screen.getByTestId("launcher-preset-search");
    expect(document.activeElement).toBe(search);

    // Matrix hotkeys (1-6, Tab, [, ]) are suppressed while popover is open.
    act(() => {
      fireEvent.keyDown(window, { key: "1" });
      fireEvent.keyDown(window, { key: "Tab" });
    });
    expect(onLaunch).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog", { name: "New Tab" })).toBeInTheDocument();

    // Esc closes popover only, keeping dialog open and returning focus to dialog.
    act(() => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.queryByTestId("launcher-preset-popover")).toBeNull();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(document.activeElement).toBe(screen.getByRole("dialog"));

    // Re-open with P, filter for "neon", navigate down, Enter picks pi-gemini and promotes MRU.
    act(() => {
      fireEvent.keyDown(window, { key: "P" });
    });
    act(() => {
      fireEvent.change(screen.getByTestId("launcher-preset-search"), { target: { value: "neon" } });
    });
    expect(screen.queryByTestId("launcher-popover-item-codex")).toBeNull();
    expect(screen.getByTestId("launcher-popover-item-pi-gemini")).toBeInTheDocument();
    expect(screen.getByTestId("launcher-popover-item-antigravity")).toBeInTheDocument();

    act(() => {
      fireEvent.keyDown(window, { key: "ArrowDown" });
      fireEvent.keyDown(window, { key: "Enter" });
    });
    expect(screen.queryByTestId("launcher-preset-popover")).toBeNull();
    expect(screen.getByTestId("launcher-preset-chip-antigravity")).toHaveAttribute("aria-pressed", "true");
    expect(JSON.parse(localStorage.getItem(LAUNCHER_PRESET_MRU_KEY)!)[0]).toBe("antigravity");
  });
});
