import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { copyToClipboard } from "@/lib/clipboard";
import { makeWindowWithPanes } from "@/test-utils/fixtures";
import { TerminalHeading } from "./minimal-terminal";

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
