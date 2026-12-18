import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, act, cleanup } from "@testing-library/react";
import { TerminalLinkCard } from "./terminal-link-card";
import {
  TERMINAL_LINK_CARD_GAP_PX,
  type HoveredTerminalLink,
  type TerminalLinkClassification,
} from "@/lib/terminal-links";

const copyToClipboardMock = vi.fn().mockResolvedValue(true);
vi.mock("@/lib/clipboard", () => ({
  copyToClipboard: (...args: unknown[]) => copyToClipboardMock(...args),
}));

function makeLink(overrides: Partial<HoveredTerminalLink> = {}): HoveredTerminalLink {
  return {
    uri: "https://github.com/sahil87/hexokit/pull/1394",
    text: "https://github.com/sahil87/hexokit/pull/1394",
    kind: "bare",
    wrapped: false,
    range: { start: { x: 1, y: 2 }, end: { x: 44, y: 2 } },
    anchor: { left: 40, top: 100, width: 200, height: 18 },
    ...overrides,
  };
}

describe("TerminalLinkCard (Option A Adaptive)", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    copyToClipboardMock.mockClear();
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
  });

  it("renders a 1-line action bar with no URI header for single-line bare URLs", () => {
    const containerRef = { current: document.createElement("div") };
    const ext: TerminalLinkClassification = { kind: "external", chip: "external" };

    render(
      <TerminalLinkCard
        link={makeLink()}
        classification={ext}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={vi.fn()}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    expect(screen.queryByTestId("terminal-link-card-uri")).toBeNull();
    expect(screen.getByTestId("terminal-link-open-internal").textContent).toBe("Web tile");
    expect(screen.getByTestId("terminal-link-open-external").textContent).toContain("⌘");
    expect(screen.getByTestId("terminal-link-copy").textContent).toBe("Copy");
  });

  it("renders the URI header for OSC 8 masked links, wrapped URLs, and canonical tab URLs", () => {
    const containerRef = { current: document.createElement("div") };
    const ext: TerminalLinkClassification = { kind: "external", chip: "external" };
    const { rerender } = render(
      <TerminalLinkCard
        link={makeLink({ kind: "osc8", text: "View PR" })}
        classification={ext}
        platform="other"
        containerRef={containerRef}
        onOpenInternal={vi.fn()}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    expect(screen.getByTestId("terminal-link-card-uri").textContent).toContain(
      "https://github.com/sahil87/hexokit/pull/1394",
    );
    expect(screen.getByTestId("terminal-link-open-external").textContent).toContain("Ctrl");

    const tab: TerminalLinkClassification = {
      kind: "tab",
      scope: "self",
      server: "work",
      windowId: "@5",
      chip: "work / @5",
    };
    rerender(
      <TerminalLinkCard
        link={makeLink({ uri: "https://loom2.tail.ts.net/work/@5" })}
        classification={tab}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={vi.fn()}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    expect(screen.getByTestId("terminal-link-card-uri").textContent).toContain("work / @5");
    expect(screen.getByTestId("terminal-link-open-internal").textContent).toBe("Jump to tab");
  });

  it("invokes internal, external, and copy actions while preventing mousedown focus steal", () => {
    const containerRef = { current: document.createElement("div") };
    const onOpenInternal = vi.fn();
    const onOpenExternal = vi.fn();
    const ext: TerminalLinkClassification = { kind: "external", chip: "external" };

    render(
      <TerminalLinkCard
        link={makeLink()}
        classification={ext}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={onOpenInternal}
        onOpenExternal={onOpenExternal}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    const internalBtn = screen.getByTestId("terminal-link-open-internal");
    expect(fireEvent.mouseDown(internalBtn)).toBe(false);
    fireEvent.click(internalBtn);
    expect(onOpenInternal).toHaveBeenCalledWith("https://github.com/sahil87/hexokit/pull/1394");

    fireEvent.click(screen.getByTestId("terminal-link-open-external"));
    expect(onOpenExternal).toHaveBeenCalledWith("https://github.com/sahil87/hexokit/pull/1394");

    const copyBtn = screen.getByTestId("terminal-link-copy");
    fireEvent.click(copyBtn);
    expect(copyToClipboardMock).toHaveBeenCalledWith("https://github.com/sahil87/hexokit/pull/1394");
    expect(copyBtn.textContent).toBe("Copied ✓");

    act(() => {
      vi.advanceTimersByTime(950);
    });
    expect(copyBtn.textContent).toBe("Copy");
  });

  it("bridges the visual gap with padding toward the anchor row for both above and below placements", () => {
    const containerEl = document.createElement("div");
    Object.defineProperty(containerEl, "clientWidth", { value: 640 });
    Object.defineProperty(containerEl, "clientHeight", { value: 400 });
    const containerRef = { current: containerEl };
    const ext: TerminalLinkClassification = { kind: "external", chip: "external" };

    const { rerender } = render(
      <TerminalLinkCard
        link={makeLink({ anchor: { left: 40, top: 120, width: 200, height: 18 } })}
        classification={ext}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={vi.fn()}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    const wrapper = screen.getByTestId("terminal-link-card");
    expect(wrapper.getAttribute("data-placement")).toBe("above");
    expect(wrapper.style.paddingBottom).toBe(`${TERMINAL_LINK_CARD_GAP_PX}px`);
    expect(wrapper.style.paddingTop).toBe("");

    rerender(
      <TerminalLinkCard
        link={makeLink({ anchor: { left: 40, top: 10, width: 200, height: 18 } })}
        classification={ext}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={vi.fn()}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    expect(wrapper.getAttribute("data-placement")).toBe("below");
    expect(wrapper.style.paddingTop).toBe(`${TERMINAL_LINK_CARD_GAP_PX}px`);
    expect(wrapper.style.paddingBottom).toBe("");
    // Top of the wrapper sits flush with the bottom of the anchor row (top + height = 28px).
    expect(wrapper.style.top).toBe("28px");
  });

  it("renders Open in Code and Copy (omitting Open external) for file links and shows header only when wrapped", () => {
    const containerRef = { current: document.createElement("div") };
    const onOpenInternal = vi.fn();
    const fileClass: TerminalLinkClassification = {
      kind: "file",
      path: "src/app.tsx",
      line: 42,
      col: 10,
      chip: "file :42:10",
    };

    const { rerender } = render(
      <TerminalLinkCard
        link={makeLink({
          uri: "src/app.tsx:42:10",
          text: "src/app.tsx:42:10",
          kind: "file",
          wrapped: false,
          fileRef: { path: "src/app.tsx", line: 42, col: 10 },
        })}
        classification={fileClass}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={onOpenInternal}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    expect(screen.queryByTestId("terminal-link-card-uri")).toBeNull();
    expect(screen.getByTestId("terminal-link-open-internal").textContent).toBe("Open in Code");
    expect(screen.queryByTestId("terminal-link-open-external")).toBeNull();
    expect(screen.getByTestId("terminal-link-copy").textContent).toBe("Copy");

    fireEvent.click(screen.getByTestId("terminal-link-open-internal"));
    expect(onOpenInternal).toHaveBeenCalledWith("src/app.tsx:42:10");

    fireEvent.click(screen.getByTestId("terminal-link-copy"));
    expect(copyToClipboardMock).toHaveBeenCalledWith("src/app.tsx:42:10");

    rerender(
      <TerminalLinkCard
        link={makeLink({
          uri: "src/app.tsx:42:10",
          text: "src/app.tsx:42:10",
          kind: "file",
          wrapped: true,
          fileRef: { path: "src/app.tsx", line: 42, col: 10 },
        })}
        classification={fileClass}
        platform="mac"
        containerRef={containerRef}
        onOpenInternal={onOpenInternal}
        onOpenExternal={vi.fn()}
        onMouseEnter={vi.fn()}
        onMouseLeave={vi.fn()}
      />,
    );

    expect(screen.getByTestId("terminal-link-card-uri").textContent).toContain("file :42:10");
    expect(screen.getByTestId("terminal-link-card-uri").textContent).toContain("src/app.tsx:42:10");
  });
});
