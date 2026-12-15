import { afterEach, expect, it, vi } from "vitest";
import { createRef } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { copyToClipboard } from "@/lib/clipboard";
import { makeWindowWithPanes } from "@/test-utils/fixtures";
import { TerminalHeading, TtyOverflowMenu, TtyUsagePopover } from "./minimal-terminal";

vi.mock("@/lib/clipboard", () => ({ copyToClipboard: vi.fn().mockResolvedValue(true) }));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

it("keeps the active branch and folder distinct even when their names match", () => {
  const win = makeWindowWithPanes({
    agentProvider: "codex",
    agentState: "idle",
    agentIdleDuration: "17s",
    panes: [
      { paneId: "%1", paneIndex: 0, cwd: "/tmp", command: "zsh", isActive: false },
      { paneId: "%2", paneIndex: 1, cwd: "/work/feature", command: "codex", isActive: true, gitBranch: "feature" },
    ],
  });
  render(<TerminalHeading win={win} server="local" />);
  expect(screen.getByText("Codex")).toBeVisible();
  expect(screen.getByText("⑂")).toBeVisible();
  expect(screen.queryByText(/idle|17s/)).toBeNull();
  expect(screen.getAllByText("feature")).toHaveLength(2);
  fireEvent.click(screen.getByRole("button", { name: "Copy git branch" }));
  expect(copyToClipboard).toHaveBeenCalledWith("feature");
  fireEvent.click(screen.getByRole("button", { name: "Copy working directory path" }));
  expect(copyToClipboard).toHaveBeenLastCalledWith("/work/feature");
});

it("preserves the deleted-directory warning and omits missing Git data", () => {
  const win = makeWindowWithPanes({
    panes: [{ paneId: "%1", paneIndex: 0, cwd: "/work/old", cwdMissing: true, command: "zsh", isActive: true }],
  });
  render(<TerminalHeading win={win} server="local" />);
  expect(screen.getByText("deleted")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Copy git branch" })).toBeNull();
});

it("uses active pane usage, keeps warnings, and omits unavailable speed", async () => {
  const contextUsage = {
    usedTokens: 180_000, capacityTokens: 200_000, model: "claude-opus-4-6",
    effort: "high", observedAt: "2026-12-12T12:00:00Z", agentSession: "claude:test",
  };
  const win = makeWindowWithPanes({
    contextUsage: { ...contextUsage, tps: 68, percent: 43 },
    panes: [{ paneId: "%1", paneIndex: 0, cwd: "/work", command: "claude", isActive: true, contextUsage }],
  });
  render(<TerminalHeading win={win} server="local" />);
  expect(screen.getByText("90%")).toHaveClass("text-signal-red");
  expect(screen.queryByText(/t\/s/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: /Agent details/ }));
  const details = await screen.findByRole("dialog", { name: "Agent details" });
  expect(details).toHaveTextContent("high");
  expect(details).toHaveTextContent("180k / 200k");
  expect(details).not.toHaveTextContent("Speed");
});

it("leads with the tab name, keeps StatusDot pinned during inline rename, and opens Agent details from both chip and usage pill", async () => {
  const contextUsage = {
    usedTokens: 110_000, capacityTokens: 1_000_000, model: "claude-opus-4-6",
    tps: 68, observedAt: "2026-12-12T12:00:00Z", agentSession: "pi:test",
  };
  const win = makeWindowWithPanes({
    name: "review-ashish-ui-pr",
    agentProvider: "pi",
    panes: [{ paneId: "%1", paneIndex: 0, cwd: "/work/repo", command: "pi", isActive: true, contextUsage }],
  });
  const inputRef = createRef<HTMLInputElement>();
  const startEdit = vi.fn();
  const { rerender } = render(
    <TerminalHeading
      win={win}
      server="local"
      rename={{
        editing: false,
        draft: win.name,
        inputRef,
        startEdit,
        onChange: vi.fn(),
        onBlur: vi.fn(),
        onKeyDown: vi.fn(),
      }}
    />,
  );

  const dotBefore = screen.getByTestId("minimal-terminal-status-dot");
  const renameBtn = screen.getByRole("button", { name: "Rename tab review-ashish-ui-pr" });
  expect(renameBtn).toHaveTextContent("review-ashish-ui-pr");
  fireEvent.click(renameBtn);
  expect(startEdit).toHaveBeenCalledTimes(1);

  rerender(
    <TerminalHeading
      win={win}
      server="local"
      rename={{
        editing: true,
        draft: "review-ashish-ui-pr",
        inputRef,
        startEdit,
        onChange: vi.fn(),
        onBlur: vi.fn(),
        onKeyDown: vi.fn(),
      }}
    />,
  );
  // StatusDot remains the exact same DOM node outside the button/input swap.
  expect(screen.getByTestId("minimal-terminal-status-dot")).toBe(dotBefore);
  expect(screen.getByRole("textbox", { name: "Tab name" })).toHaveValue("review-ashish-ui-pr");

  // Both [CLI · model] chip and live usage pill open Agent details.
  fireEvent.click(screen.getByRole("button", { name: "Agent details: Pi" }));
  expect(await screen.findByRole("dialog", { name: "Agent details" })).toHaveTextContent("68 tok/s");
  fireEvent.click(screen.getByRole("button", { name: "Agent details: Pi" }));

  fireEvent.click(screen.getByRole("button", { name: "Agent usage details: Pi" }));
  expect(await screen.findByRole("dialog", { name: "Agent details" })).toHaveTextContent("11%");
});

it("delegates agent telemetry to tiles when showTelemetry is false and never renders an orphaned border-r", () => {
  const contextUsage = {
    usedTokens: 40_000, capacityTokens: 1_000_000, model: "gemini-4-neon",
    tps: 95, observedAt: "2026-12-15T12:00:00Z", agentSession: "pi:test",
  };
  const win = makeWindowWithPanes({
    name: "riff-dusky-wolf",
    agentProvider: "pi",
    panes: [{ paneId: "%1", paneIndex: 0, cwd: "/work/dusky-wolf", command: "pi", isActive: true, gitBranch: "dusky-wolf", contextUsage }],
  });

  const { rerender } = render(
    <TerminalHeading win={win} server="local" showTelemetry={false} hasRightActions={false} />,
  );
  expect(screen.getByRole("button", { name: "Rename tab riff-dusky-wolf" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Copy git branch" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Copy working directory path" })).toBeVisible();
  expect(screen.queryByRole("button", { name: /Agent details/ })).toBeNull();
  expect(screen.queryByText(/95 t\/s/)).toBeNull();

  // With telemetry enabled and no right-side actions, no orphaned border-r renders.
  rerender(<TerminalHeading win={win} server="local" showTelemetry hasRightActions={false} />);
  const usageTrigger = screen.getByRole("button", { name: /Agent usage details/ });
  expect(usageTrigger.parentElement?.className).not.toContain("border-r");

  // With right-side actions present, the divider renders between usage and paneActions.
  rerender(<TerminalHeading win={win} server="local" showTelemetry hasRightActions />);
  expect(screen.getByRole("button", { name: /Agent usage details/ }).parentElement?.className).toContain("border-r");
});

it("TtyOverflowMenu opens Find, Export disclosure (with alt-screen guard), and Copy pane ID", async () => {
  const onFind = vi.fn();
  const onExport = vi.fn();
  render(<TtyOverflowMenu altScreen paneId="%8" onFind={onFind} onExport={onExport} />);

  fireEvent.click(screen.getByRole("button", { name: "More terminal actions" }));
  const menu = await screen.findByRole("menu", { name: "More terminal actions" });
  expect(menu).toBeVisible();

  // Copy pane ID copies the active pane id
  fireEvent.click(screen.getByRole("menuitem", { name: /Copy pane ID/ }));
  expect(copyToClipboard).toHaveBeenCalledWith("%8");

  // Reopen and trigger Find
  fireEvent.click(screen.getByRole("button", { name: "More terminal actions" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: /Find in terminal/ }));
  expect(onFind).toHaveBeenCalledTimes(1);

  // Reopen, expand Export disclosure, verify alt-screen disables history, click snapshot
  fireEvent.click(screen.getByRole("button", { name: "More terminal actions" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: /Export terminal output/ }));
  expect(screen.getByRole("menuitem", { name: /Download pane history/ })).toBeDisabled();
  fireEvent.click(screen.getByRole("menuitem", { name: /Download snapshot/ }));
  expect(onExport).toHaveBeenCalledWith("snapshot");
});

it("TtyUsagePopover compact mode folds t/s below 540px and falls back to tokensText when capacity is absent", () => {
  const win = makeWindowWithPanes({
    agentProvider: "pi",
    contextUsage: {
      usedTokens: 86_000,
      capacityTokens: 200_000,
      percent: 43,
      tps: 68,
      model: "google/gemini-2.5-pro",
      observedAt: "2026-12-12T12:00:00Z",
      agentSession: "pi:abc",
    },
  });
  const { rerender } = render(<TtyUsagePopover win={win} tileWidth={600} compact hasRightActions />);
  expect(screen.getByTestId("tty-hdr-ctx")).toHaveTextContent("43%");
  expect(screen.getByTestId("tty-hdr-ctx-tps")).toHaveTextContent("68 t/s");

  rerender(<TtyUsagePopover win={win} tileWidth={500} compact hasRightActions />);
  expect(screen.getByTestId("tty-hdr-ctx")).toHaveTextContent("43%");
  expect(screen.queryByTestId("tty-hdr-ctx-tps")).toBeNull();

  const noCap = makeWindowWithPanes({
    agentProvider: "pi",
    contextUsage: {
      usedTokens: 45_000,
      observedAt: "2026-12-12T12:00:00Z",
      agentSession: "pi:nocap",
    },
  });
  rerender(<TtyUsagePopover win={noCap} tileWidth={340} compact />);
  expect(screen.getByTestId("tty-hdr-ctx")).toHaveTextContent("45k tok");
});

it("TtyOverflowMenu prepends agent chat export rows only when canExportChat is true", async () => {
  const onExport = vi.fn();
  const { rerender } = render(<TtyOverflowMenu altScreen={false} canExportChat={false} paneId="%8" onExport={onExport} />);

  fireEvent.click(screen.getByRole("button", { name: "More terminal actions" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: /Export terminal output/ }));
  expect(screen.queryByRole("menuitem", { name: /Download chat transcript/ })).toBeNull();
  expect(screen.queryByRole("menuitem", { name: /Export chat bundle/ })).toBeNull();
  expect(screen.getByRole("menuitem", { name: /Download snapshot/ })).toBeVisible();

  rerender(<TtyOverflowMenu altScreen={true} canExportChat={true} paneId="%8" onExport={onExport} />);
  const chatMd = screen.getByRole("menuitem", { name: "Download chat transcript (.md)" });
  const chatBundle = screen.getByRole("menuitem", { name: "Export chat bundle (.tar.gz)" });
  expect(chatMd).toBeVisible();
  expect(chatBundle).toBeVisible();
  fireEvent.click(chatMd);
  expect(onExport).toHaveBeenCalledWith("chat-md");

  fireEvent.click(screen.getByRole("button", { name: "More terminal actions" }));
  fireEvent.click(await screen.findByRole("menuitem", { name: /Export terminal output/ }));
  fireEvent.click(screen.getByRole("menuitem", { name: "Export chat bundle (.tar.gz)" }));
  expect(onExport).toHaveBeenCalledWith("chat-bundle");
});
