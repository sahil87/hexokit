import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { BoardPane } from "./board-pane";
import { FocusedTerminalProvider } from "@/contexts/focused-terminal-context";

afterEach(() => {
  cleanup();
});

const terminalPropsSpy = vi.fn();
vi.mock("@/components/terminal-client", () => ({
  TerminalClient: (props: Record<string, unknown>) => {
    terminalPropsSpy(props);
    return null;
  },
}));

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

it("routes stable index/entry callbacks and forwards isolate to TerminalClient", () => {
  terminalPropsSpy.mockClear();
  const entry = { server: "alpha", session: "home", windowId: "@4", windowIndex: 0, windowName: "four", orderKey: "m" };
  const onSelectPane = vi.fn();
  const onUnpinEntry = vi.fn();
  const onResizePaneStart = vi.fn();
  const onRootElement = vi.fn();

  render(
    <FocusedTerminalProvider>
      <BoardPane
        entry={entry}
        paneIndex={2}
        isolate
        isFocused={false}
        showResizeHandle
        onSelectPane={onSelectPane}
        onUnpinEntry={onUnpinEntry}
        onResizePaneStart={onResizePaneStart}
        onRootElement={onRootElement}
      />
    </FocusedTerminalProvider>,
  );

  expect(onRootElement).toHaveBeenCalledWith(2, expect.any(HTMLDivElement));
  expect(terminalPropsSpy).toHaveBeenCalledWith(expect.objectContaining({ isolate: true, windowId: "@4" }));

  fireEvent.click(screen.getByRole("group"));
  expect(onSelectPane).toHaveBeenCalledWith(2);

  fireEvent.click(screen.getByRole("button", { name: /unpin/i }));
  expect(onUnpinEntry).toHaveBeenCalledWith(entry);

  fireEvent.pointerDown(screen.getByLabelText("resize pane"), { clientX: 320 });
  expect(onResizePaneStart).toHaveBeenCalledWith("@4", 320);
});
