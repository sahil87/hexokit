import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { BoardPane } from "./board-pane";
import { FocusedTerminalProvider } from "@/contexts/focused-terminal-context";

vi.mock("@/components/terminal-client", () => ({ TerminalClient: () => null }));

it("uses workspace color only for idle panes and keeps their border at full strength", () => {
  const entry = { server: "alpha", session: "home", windowId: "@1", windowIndex: 0, windowName: "one", orderKey: "m" };
  const renderPane = (isFocused: boolean, waiting: boolean, workspaceBorder?: string) => (
    <FocusedTerminalProvider>
      <BoardPane entry={entry} isFocused={isFocused} waiting={waiting} workspaceBorder={workspaceBorder}
        onClick={() => {}} showResizeHandle={false} />
    </FocusedTerminalProvider>
  );
  const { rerender } = render(renderPane(false, false, "#123456"));
  const pane = screen.getByRole("group");
  expect(pane.style.borderColor).toBe("rgb(18, 52, 86)");
  expect(pane).not.toHaveClass("opacity-90");

  rerender(renderPane(true, false, "#123456"));
  expect(pane).toHaveClass("border-accent-green");
  expect(pane.style.borderColor).toBe("");

  rerender(renderPane(true, true, "#123456"));
  expect(pane).toHaveClass("rk-waiting-seam");
  expect(pane).not.toHaveClass("border-accent-green");
  expect(pane.style.borderColor).toBe("");

  rerender(renderPane(false, false));
  expect(pane).toHaveClass("rk-card-border", "opacity-90");
});
