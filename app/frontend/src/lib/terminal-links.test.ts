import { describe, it, expect, vi, afterEach } from "vitest";
import {
  TERMINAL_LINK_CARD_CURSOR_INSET_PX,
  TERMINAL_LINK_CARD_GAP_PX,
  TERMINAL_LINK_EVENT,
  classifyTerminalLink,
  shouldShowLinkCardUriHeader,
  isExternalLinkClick,
  isSameTerminalLink,
  externalLinkModifierLabel,
  clampLinkCardPosition,
  isTerminalLinkOpenDetail,
  dispatchTerminalLink,
  terminalLinkHostLabel,
} from "./terminal-links";

describe("classifyTerminalLink", () => {
  const selfOrigins = ["https://hk-loom2.tail1234.ts.net", "http://127.0.0.1:6123"];
  const remoteHosts = [
    {
      id: "host-mac",
      name: "macbook",
      url: "http://127.0.0.1:6123",
      canonicalUrl: "https://hk-mac.tail1234.ts.net",
    },
  ];

  it("classifies same-host canonical tab URLs as self tab", () => {
    expect(
      classifyTerminalLink("https://hk-loom2.tail1234.ts.net/work/@5", selfOrigins, remoteHosts),
    ).toEqual({
      kind: "tab",
      scope: "self",
      server: "work",
      windowId: "@5",
      paneId: undefined,
      chip: "work / @5",
    });
  });

  it("classifies same-host canonical tab URLs with pane and surface fragments", () => {
    expect(
      classifyTerminalLink("https://hk-loom2.tail1234.ts.net/work/5#%12", selfOrigins, remoteHosts),
    ).toEqual({
      kind: "tab",
      scope: "self",
      server: "work",
      windowId: "@5",
      paneId: "%12",
      surface: undefined,
      index: undefined,
      chip: "work / @5",
    });

    expect(
      classifyTerminalLink("https://hk-loom2.tail1234.ts.net/work/5#web/2", selfOrigins, remoteHosts),
    ).toEqual({
      kind: "tab",
      scope: "self",
      server: "work",
      windowId: "@5",
      paneId: undefined,
      surface: "web",
      index: 2,
      chip: "work / @5",
    });

    expect(
      classifyTerminalLink("https://hk-mac.tail1234.ts.net/dev/@9#code", selfOrigins, remoteHosts),
    ).toEqual({
      kind: "tab",
      scope: "remote",
      server: "dev",
      windowId: "@9",
      paneId: undefined,
      surface: "code",
      index: undefined,
      hostId: "host-mac",
      chip: "macbook › dev / @9",
    });
  });

  it("classifies registered remote-host canonical tab URLs as remote tab", () => {
    expect(
      classifyTerminalLink("https://hk-mac.tail1234.ts.net/dev/@9", selfOrigins, remoteHosts),
    ).toEqual({
      kind: "tab",
      scope: "remote",
      server: "dev",
      windowId: "@9",
      paneId: undefined,
      hostId: "host-mac",
      chip: "macbook › dev / @9",
    });
  });

  it("classifies unregistered tab-shaped URLs as external", () => {
    expect(
      classifyTerminalLink("https://unknown.tail1234.ts.net/work/@5", selfOrigins, remoteHosts),
    ).toEqual({
      kind: "external",
      chip: "external",
    });
  });

  it("classifies loopback URLs as proxy with port chip", () => {
    expect(classifyTerminalLink("http://localhost:5173/dashboard", selfOrigins)).toEqual({
      kind: "proxy",
      port: "5173",
      chip: ":5173 proxy",
    });
    expect(classifyTerminalLink("http://127.0.0.1:3000/", selfOrigins)).toEqual({
      kind: "proxy",
      port: "3000",
      chip: ":3000 proxy",
    });
    expect(classifyTerminalLink("http://[::1]:8080/api", selfOrigins)).toEqual({
      kind: "proxy",
      port: "8080",
      chip: ":8080 proxy",
    });
  });

  it("classifies public URLs as external", () => {
    expect(
      classifyTerminalLink("https://github.com/sahil87/hexokit/pull/1394", selfOrigins),
    ).toEqual({
      kind: "external",
      chip: "external",
    });
  });

  it("classifies file links before URL parsing with formatted location chips", () => {
    expect(
      classifyTerminalLink("app/frontend/src/app.tsx:42:10", selfOrigins, remoteHosts, {
        kind: "file",
        fileRef: { path: "app/frontend/src/app.tsx", line: 42, col: 10 },
      }),
    ).toEqual({
      kind: "file",
      path: "app/frontend/src/app.tsx",
      line: 42,
      col: 10,
      chip: "file :42:10",
    });

    expect(
      classifyTerminalLink("src/app.tsx:42", selfOrigins, remoteHosts, {
        kind: "file",
        fileRef: { path: "src/app.tsx", line: 42 },
      }),
    ).toEqual({
      kind: "file",
      path: "src/app.tsx",
      line: 42,
      col: undefined,
      chip: "file :42",
    });

    expect(
      classifyTerminalLink("./src/globals.css", selfOrigins, remoteHosts, {
        kind: "file",
        fileRef: { path: "./src/globals.css" },
      }),
    ).toEqual({
      kind: "file",
      path: "./src/globals.css",
      line: undefined,
      col: undefined,
      chip: "file",
    });
  });
});

describe("shouldShowLinkCardUriHeader (Option A Adaptive)", () => {
  const ext = { kind: "external" as const, chip: "external" };
  const proxy = { kind: "proxy" as const, port: "5173", chip: ":5173 proxy" };
  const tab = { kind: "tab" as const, scope: "self" as const, server: "work", windowId: "@5", chip: "work / @5" };
  const file = { kind: "file" as const, path: "src/app.tsx", line: 42, chip: "file :42" };

  it("hides header on single-line bare non-tab URLs and single-line file links", () => {
    expect(shouldShowLinkCardUriHeader({ kind: "bare", wrapped: false }, ext)).toBe(false);
    expect(shouldShowLinkCardUriHeader({ kind: "bare", wrapped: false }, proxy)).toBe(false);
    expect(shouldShowLinkCardUriHeader({ kind: "file", wrapped: false }, file)).toBe(false);
  });

  it("shows header on OSC 8 links, wrapped URLs, wrapped file links, and canonical tab URLs", () => {
    expect(shouldShowLinkCardUriHeader({ kind: "osc8", wrapped: false }, ext)).toBe(true);
    expect(shouldShowLinkCardUriHeader({ kind: "bare", wrapped: true }, ext)).toBe(true);
    expect(shouldShowLinkCardUriHeader({ kind: "file", wrapped: true }, file)).toBe(true);
    expect(shouldShowLinkCardUriHeader({ kind: "bare", wrapped: false }, tab)).toBe(true);
  });
});

describe("isExternalLinkClick and externalLinkModifierLabel", () => {
  it("uses Cmd on macOS and Ctrl on other platforms, rejecting combined Cmd+Ctrl", () => {
    expect(isExternalLinkClick({ metaKey: true, ctrlKey: false }, "mac")).toBe(true);
    expect(isExternalLinkClick({ metaKey: false, ctrlKey: true }, "mac")).toBe(false);
    expect(isExternalLinkClick({ metaKey: true, ctrlKey: true }, "mac")).toBe(false);

    expect(isExternalLinkClick({ metaKey: false, ctrlKey: true }, "other")).toBe(true);
    expect(isExternalLinkClick({ metaKey: true, ctrlKey: false }, "other")).toBe(false);
    expect(isExternalLinkClick({ metaKey: true, ctrlKey: true }, "other")).toBe(false);

    expect(externalLinkModifierLabel("mac")).toBe("⌘");
    expect(externalLinkModifierLabel("other")).toBe("Ctrl");
  });
});

describe("isSameTerminalLink", () => {
  const base = { uri: "https://example.com", range: { start: { x: 1, y: 5 }, end: { x: 19, y: 5 } } };

  it("matches identical URI and buffer range and distinguishes adjacent rows with the same URI", () => {
    expect(isSameTerminalLink(base, { uri: "https://example.com", range: { start: { x: 1, y: 5 }, end: { x: 19, y: 5 } } })).toBe(
      true,
    );
    expect(isSameTerminalLink(base, { uri: "https://example.com", range: { start: { x: 1, y: 4 }, end: { x: 19, y: 4 } } })).toBe(
      false,
    );
    expect(isSameTerminalLink(base, null)).toBe(false);
  });
});

describe("clampLinkCardPosition", () => {
  const container = { width: 500, height: 300 };
  const card = { width: 240, height: 48 };

  it("places the card TERMINAL_LINK_CARD_GAP_PX above the anchor when space permits", () => {
    const pos = clampLinkCardPosition({ left: 100, top: 120, width: 180, height: 18 }, card, container);
    expect(pos).toEqual({ left: 100, top: 120 - 48 - TERMINAL_LINK_CARD_GAP_PX, placement: "above" });
  });

  it("flips below the anchor near the top edge", () => {
    const pos = clampLinkCardPosition({ left: 40, top: 20, width: 180, height: 18 }, card, container);
    expect(pos).toEqual({ left: 40, top: 20 + 18 + TERMINAL_LINK_CARD_GAP_PX, placement: "below" });
  });

  it("shifts horizontally to cover pointerX on wide or wrapped links while keeping anchor.left otherwise", () => {
    const wideAnchor = { left: 60, top: 120, width: 380, height: 18 };
    // Pointer inside default card span [60, 300 - inset]: stays aligned to anchor.left.
    expect(clampLinkCardPosition(wideAnchor, card, container, undefined, undefined, 140).left).toBe(60);
    // Pointer near the right end of a wide URL: shifts right so pointer sits inside the card.
    expect(clampLinkCardPosition(wideAnchor, card, container, undefined, undefined, 410).left).toBe(
      410 - card.width + TERMINAL_LINK_CARD_CURSOR_INSET_PX,
    );
    // Wrapped continuation row left of anchor.left: shifts left to cover pointerX.
    const wrappedAnchor = { left: 260, top: 120, width: 200, height: 18 };
    expect(clampLinkCardPosition(wrappedAnchor, card, container, undefined, undefined, 50).left).toBe(
      50 - TERMINAL_LINK_CARD_CURSOR_INSET_PX,
    );
  });

  it("clamps horizontally and vertically strictly inside the container", () => {
    const rightPos = clampLinkCardPosition({ left: 420, top: 120, width: 80, height: 18 }, card, container);
    expect(rightPos.left).toBe(500 - 240 - 8);

    const leftPos = clampLinkCardPosition({ left: -20, top: 120, width: 80, height: 18 }, card, container);
    expect(leftPos.left).toBe(8);

    const tinyContainer = { width: 200, height: 70 };
    const clamped = clampLinkCardPosition({ left: 10, top: 20, width: 80, height: 18 }, card, tinyContainer);
    expect(clamped.top).toBe(70 - 48 - 8);
    expect(clamped.placement).toBe("below");
  });
});

describe("dispatchTerminalLink and isTerminalLinkOpenDetail", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("validates event detail strictly for both URL and file variants", () => {
    expect(
      isTerminalLinkOpenDetail({ uri: "https://example.com", mode: "internal", server: "work", windowId: "@1" }),
    ).toBe(true);
    expect(
      isTerminalLinkOpenDetail({ kind: "url", uri: "https://example.com", mode: "external", server: "work", windowId: "@1" }),
    ).toBe(true);
    expect(
      isTerminalLinkOpenDetail({
        kind: "file",
        uri: "src/app.tsx:42:10",
        path: "src/app.tsx",
        line: 42,
        col: 10,
        server: "work",
        windowId: "@1",
      }),
    ).toBe(true);
    expect(isTerminalLinkOpenDetail({ kind: "file", uri: "x", path: "", server: "work", windowId: "@1" })).toBe(false);
    expect(
      isTerminalLinkOpenDetail({ kind: "file", uri: "x", path: "a.ts", line: 0, server: "work", windowId: "@1" }),
    ).toBe(false);
    expect(isTerminalLinkOpenDetail({ uri: "https://example.com", mode: "bogus", server: "work", windowId: "@1" })).toBe(
      false,
    );
    expect(isTerminalLinkOpenDetail(null)).toBe(false);
  });

  it("falls back to window.open for unhandled URL links but no-ops safely for unhandled file links", () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    dispatchTerminalLink({ uri: "https://example.com", mode: "internal", server: "work", windowId: "@1" });
    expect(openSpy).toHaveBeenCalledWith("https://example.com", "_blank", "noopener,noreferrer");

    openSpy.mockClear();
    dispatchTerminalLink({
      kind: "file",
      uri: "src/app.tsx:42",
      path: "src/app.tsx",
      line: 42,
      server: "work",
      windowId: "@1",
    });
    expect(openSpy).not.toHaveBeenCalled();
  });

  it("suppresses fallback when a listener cancels the event", () => {
    const openSpy = vi.spyOn(window, "open").mockReturnValue(null);
    const seen: unknown[] = [];
    const listener = (e: Event) => {
      if (e instanceof CustomEvent && isTerminalLinkOpenDetail(e.detail)) {
        seen.push(e.detail);
        e.preventDefault();
      }
    };
    window.addEventListener(TERMINAL_LINK_EVENT, listener);
    try {
      dispatchTerminalLink({ uri: "https://example.com", mode: "internal", server: "work", windowId: "@1" });
    } finally {
      window.removeEventListener(TERMINAL_LINK_EVENT, listener);
    }
    expect(seen).toEqual([{ uri: "https://example.com", mode: "internal", server: "work", windowId: "@1" }]);
    expect(openSpy).not.toHaveBeenCalled();
  });

  it("extracts host label safely", () => {
    expect(terminalLinkHostLabel("https://github.com/sahil87/hexokit")).toBe("github.com");
    expect(terminalLinkHostLabel("http://localhost:5173/app")).toBe("localhost:5173");
    expect(terminalLinkHostLabel("not-a-url")).toBe("not-a-url");
  });
});
