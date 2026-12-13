import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup, act, within } from "@testing-library/react";
import { WorkFilterBar, type WorkFilterBarProps } from "./work-filter-bar";
import { ToastProvider } from "@/components/toast";
import { ThemeProvider } from "@/contexts/theme-context";
import { DAEMON_SERVER, type ServerInfo } from "@/api/client";
import { resetFlyoutWarmState } from "./row-flyout-card";
import { stubMatchMedia } from "@/test-utils/match-media";

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    setServerOrder: vi.fn().mockResolvedValue(undefined),
    getGigPresets: vi.fn().mockResolvedValue({ installed: false }),
  };
});

stubMatchMedia();

const SERVERS: ServerInfo[] = [
  { name: "hexokit", sessionCount: 1, windowCount: 2 },
  { name: "hexokit-2", sessionCount: 2, windowCount: 15, agent_preset: "pi-gemini" },
  { name: "default", sessionCount: 0, windowCount: 0, managed: false },
  { name: DAEMON_SERVER, sessionCount: 1, windowCount: 5, protected: true },
];

function renderBar(overrides: Partial<WorkFilterBarProps> = {}) {
  const props: WorkFilterBarProps = {
    servers: SERVERS,
    selectedWorkspaces: [],
    isAll: true,
    serverColors: {},
    onSelectAll: vi.fn(),
    onToggleWorkspace: vi.fn(),
    ...overrides,
  };
  return {
    props,
    ...render(
      <ThemeProvider>
        <ToastProvider>
          <WorkFilterBar {...props} />
        </ToastProvider>
      </ThemeProvider>,
    ),
  };
}

beforeEach(() => {
  localStorage.clear();
  resetFlyoutWarmState();
});

afterEach(() => {
  cleanup();
  resetFlyoutWarmState();
});

describe("WorkFilterBar", () => {
  it("renders All chip with total window count and single-line workspace chips", () => {
    renderBar({ waitingCounts: new Map([["hexokit-2", 2]]) });

    const allChip = screen.getByTestId("work-filter-all");
    expect(allChip).toHaveAttribute("aria-pressed", "true");
    expect(allChip).toHaveTextContent("All");
    expect(allChip).toHaveTextContent("22");

    const ws2 = screen.getByTestId("work-filter-chip-hexokit-2");
    expect(ws2).toHaveAttribute("aria-pressed", "false");
    expect(ws2).toHaveTextContent("hexokit-2");
    expect(ws2).toHaveTextContent("15");
    expect(within(ws2).getByTestId("agent-preset-dot")).toHaveAttribute(
      "title",
      "agent preset: pi-gemini",
    );
    expect(within(ws2).getByTestId("waiting-badge")).toHaveTextContent("2⚠");

    expect(within(screen.getByTestId("work-filter-chip-default")).getByTestId("external-default")).toBeInTheDocument();
    expect(within(screen.getByTestId(`work-filter-chip-${DAEMON_SERVER}`)).getByTestId(`shield-${DAEMON_SERVER}`)).toBeInTheDocument();
  });

  it("reflects multi-select pressed states and fires onSelectAll / onToggleWorkspace", () => {
    const onSelectAll = vi.fn();
    const onToggleWorkspace = vi.fn();
    renderBar({
      isAll: false,
      selectedWorkspaces: ["hexokit", "hexokit-2"],
      onSelectAll,
      onToggleWorkspace,
    });

    expect(screen.getByTestId("work-filter-all")).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("work-filter-chip-hexokit")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("work-filter-chip-hexokit-2")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByTestId("work-filter-chip-default")).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(screen.getByTestId("work-filter-chip-hexokit-2"));
    expect(onToggleWorkspace).toHaveBeenCalledExactlyOnceWith("hexokit-2");

    fireEvent.click(screen.getByTestId("work-filter-all"));
    expect(onSelectAll).toHaveBeenCalledOnce();
  });

  it("opens the shared ServerCardContent flyout on fine-pointer focus", () => {
    const onServerColorChange = vi.fn();
    const onKillServer = vi.fn();
    renderBar({ onServerColorChange, onKillServer });

    const chipWrapper = screen.getByTestId("work-filter-chip-hexokit").parentElement!;
    act(() => {
      fireEvent.focus(chipWrapper);
    });

    expect(screen.getByTestId("row-flyout-card")).toBeInTheDocument();
    expect(screen.getByTestId("popup-title-bar")).toHaveTextContent("Workspace hexokit");
    expect(screen.getByTestId("row-flyout-color-action")).toBeInTheDocument();
    expect(screen.getByTestId("row-flyout-kill-action")).toBeInTheDocument();
  });

  it("renders nothing when servers list is empty", () => {
    renderBar({ servers: [] });
    expect(screen.queryByTestId("work-filter-bar")).not.toBeInTheDocument();
  });

  it("uses horizontal scrollable single-row layout on mobile viewports", () => {
    stubMatchMedia(
      (q) =>
        q.includes("prefers-color-scheme: dark") ||
        q.includes("max-width") ||
        q.includes("pointer: coarse"),
    );
    try {
      renderBar();
      const group = screen.getByRole("group", { name: "Workspace filter" });
      expect(group.className).toContain("flex-nowrap");
      expect(group.className).toContain("overflow-x-auto");
    } finally {
      stubMatchMedia();
    }
  });
});
