import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup } from "@testing-library/react";
import { TerminalLinkBar } from "./terminal-link-bar";
import type { TerminalLinkClassification } from "@/lib/terminal-links";

const copyToClipboardMock = vi.fn().mockResolvedValue(true);
vi.mock("@/lib/clipboard", () => ({
  copyToClipboard: (...args: unknown[]) => copyToClipboardMock(...args),
}));

describe("TerminalLinkBar (Mobile M2)", () => {
  beforeEach(() => {
    copyToClipboardMock.mockClear();
  });

  afterEach(() => {
    cleanup();
  });

  it("renders the URI and executes Web tile, Open, Copy, and dismiss actions", () => {
    const onOpenInternal = vi.fn();
    const onOpenExternal = vi.fn();
    const onDismiss = vi.fn();
    const ext: TerminalLinkClassification = { kind: "external", chip: "external" };

    render(
      <TerminalLinkBar
        uri="https://github.com/sahil87/hexokit/pull/1394"
        classification={ext}
        onOpenInternal={onOpenInternal}
        onOpenExternal={onOpenExternal}
        onDismiss={onDismiss}
      />,
    );

    expect(screen.getByTestId("terminal-link-bar-uri").textContent).toBe(
      "https://github.com/sahil87/hexokit/pull/1394",
    );
    expect(screen.getByTestId("terminal-link-bar-internal").textContent).toBe("Web tile");

    fireEvent.click(screen.getByTestId("terminal-link-bar-internal"));
    expect(onOpenInternal).toHaveBeenCalledWith("https://github.com/sahil87/hexokit/pull/1394");
    expect(onDismiss).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId("terminal-link-bar-external"));
    expect(onOpenExternal).toHaveBeenCalledWith("https://github.com/sahil87/hexokit/pull/1394");
    expect(onDismiss).toHaveBeenCalledTimes(2);

    fireEvent.click(screen.getByTestId("terminal-link-bar-copy"));
    expect(copyToClipboardMock).toHaveBeenCalledWith("https://github.com/sahil87/hexokit/pull/1394");
    expect(onDismiss).toHaveBeenCalledTimes(3);

    fireEvent.click(screen.getByTestId("terminal-link-bar-dismiss"));
    expect(onDismiss).toHaveBeenCalledTimes(4);
  });

  it("uses Jump to tab label for canonical HexoKit tab URLs", () => {
    const tab: TerminalLinkClassification = {
      kind: "tab",
      scope: "self",
      server: "work",
      windowId: "@5",
      chip: "work / @5",
    };

    render(
      <TerminalLinkBar
        uri="https://loom2.tail.ts.net/work/@5"
        classification={tab}
        onOpenInternal={vi.fn()}
        onOpenExternal={vi.fn()}
        onDismiss={vi.fn()}
      />,
    );

    expect(screen.getByTestId("terminal-link-bar-internal").textContent).toBe("Jump to tab");
  });

  it("renders Open in Code and Copy (omitting Open external) for file links", () => {
    const onOpenInternal = vi.fn();
    const onDismiss = vi.fn();
    const fileClass: TerminalLinkClassification = {
      kind: "file",
      path: "src/app.tsx",
      line: 42,
      col: 10,
      chip: "file :42:10",
    };

    render(
      <TerminalLinkBar
        uri="src/app.tsx:42:10"
        classification={fileClass}
        onOpenInternal={onOpenInternal}
        onOpenExternal={vi.fn()}
        onDismiss={onDismiss}
      />,
    );

    expect(screen.getByTestId("terminal-link-bar-uri").textContent).toBe("src/app.tsx:42:10");
    expect(screen.getByTestId("terminal-link-bar-internal").textContent).toBe("Open in Code");
    expect(screen.queryByTestId("terminal-link-bar-external")).toBeNull();

    fireEvent.click(screen.getByTestId("terminal-link-bar-internal"));
    expect(onOpenInternal).toHaveBeenCalledWith("src/app.tsx:42:10");
    expect(onDismiss).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId("terminal-link-bar-copy"));
    expect(copyToClipboardMock).toHaveBeenCalledWith("src/app.tsx:42:10");
    expect(onDismiss).toHaveBeenCalledTimes(2);
  });
});
