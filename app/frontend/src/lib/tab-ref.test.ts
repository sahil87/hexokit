import { describe, expect, it } from "vitest";
import {
  buildCanonicalTabUrl,
  buildShortTabAddr,
  normalizeTabOrigin,
  parseTabRef,
  tabRoutePath,
} from "./tab-ref";

describe("normalizeTabOrigin", () => {
  it("normalizes scheme/host casing, default ports, paths, and IPv6", () => {
    expect(normalizeTabOrigin("  HTTPS://HK-Loom2.tail1234.ts.net:443/hexokit/12  ")).toBe(
      "https://hk-loom2.tail1234.ts.net",
    );
    expect(normalizeTabOrigin("http://[::1]:80/default/5")).toBe("http://[::1]");
    expect(normalizeTabOrigin("http://127.0.0.1:6124/")).toBe("http://127.0.0.1:6124");
  });

  it("rejects empty, whitespace, userinfo, bad schemes, missing hosts, and invalid ports", () => {
    const bad = [
      "",
      "   ",
      "https://box.ts.net/a b",
      "https://box.ts.net/a\nb",
      "https://user:pass@box.ts.net",
      "https://user@box.ts.net",
      "ftp://box.ts.net",
      "rk://box/hexokit/12",
      "https://box.ts.net:0",
      "https://box.ts.net:99999",
      "http://",
      "not-a-url",
    ];
    for (const input of bad) {
      expect(normalizeTabOrigin(input)).toBeNull();
    }
  });
});

describe("parseTabRef", () => {
  it("parses canonical tab URLs, encoded @N, literal @N, IPv6, and #%N pane fragments", () => {
    expect(parseTabRef("  https://hk-loom2.tail1234.ts.net/hexokit/12\n")).toEqual({
      kind: "url",
      origin: "https://hk-loom2.tail1234.ts.net",
      host: "hk-loom2.tail1234.ts.net",
      server: "hexokit",
      windowId: "@12",
      paneId: "",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("HTTPS://HK-Loom2.tail1234.ts.net:443/hexokit/%4012#%7")).toEqual({
      kind: "url",
      origin: "https://hk-loom2.tail1234.ts.net",
      host: "hk-loom2.tail1234.ts.net",
      server: "hexokit",
      windowId: "@12",
      paneId: "%7",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("http://127.0.0.1:6124/work/@3#%12")).toEqual({
      kind: "url",
      origin: "http://127.0.0.1:6124",
      host: "127.0.0.1",
      server: "work",
      windowId: "@3",
      paneId: "%12",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("http://[::1]:80/default/5")).toEqual({
      kind: "url",
      origin: "http://[::1]",
      host: "::1",
      server: "default",
      windowId: "@5",
      paneId: "",
      surface: "",
      index: 0,
    });
  });

  it("parses host-short, workspace-short, and bare shorthand forms", () => {
    expect(parseTabRef("loom2/hexokit/@12")).toEqual({
      kind: "host-short",
      origin: "",
      host: "loom2",
      server: "hexokit",
      windowId: "@12",
      paneId: "",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("loom2/hexokit/%7")).toEqual({
      kind: "host-short",
      origin: "",
      host: "loom2",
      server: "hexokit",
      windowId: "",
      paneId: "%7",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("loom2/hexokit/@12/web/3")).toEqual({
      kind: "host-short",
      origin: "",
      host: "loom2",
      server: "hexokit",
      windowId: "@12",
      paneId: "",
      surface: "web",
      index: 3,
    });

    expect(parseTabRef("hexokit/@12")).toEqual({
      kind: "workspace-short",
      origin: "",
      host: "",
      server: "hexokit",
      windowId: "@12",
      paneId: "",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("hexokit/%7")).toEqual({
      kind: "workspace-short",
      origin: "",
      host: "",
      server: "hexokit",
      windowId: "",
      paneId: "%7",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("hexokit/@12/web/3")).toEqual({
      kind: "workspace-short",
      origin: "",
      host: "",
      server: "hexokit",
      windowId: "@12",
      paneId: "",
      surface: "web",
      index: 3,
    });

    expect(parseTabRef("@12")).toEqual({
      kind: "bare",
      origin: "",
      host: "",
      server: "",
      windowId: "@12",
      paneId: "",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("%7")).toEqual({
      kind: "bare",
      origin: "",
      host: "",
      server: "",
      windowId: "",
      paneId: "%7",
      surface: "",
      index: 0,
    });

    expect(parseTabRef("@12/web/3")).toEqual({
      kind: "bare",
      origin: "",
      host: "",
      server: "",
      windowId: "@12",
      paneId: "",
      surface: "web",
      index: 3,
    });

    expect(parseTabRef("web/3")).toEqual({
      kind: "bare",
      origin: "",
      host: "",
      server: "",
      windowId: "",
      paneId: "",
      surface: "web",
      index: 3,
    });

    expect(parseTabRef("3")).toEqual({
      kind: "bare",
      origin: "",
      host: "",
      server: "",
      windowId: "",
      paneId: "",
      surface: "web",
      index: 3,
    });
  });

  it("rejects hostile URLs, invalid paths, control chars, and invalid shorthand", () => {
    const bad = [
      "",
      "   ",
      "https://user:pass@box.ts.net/hexokit/12",
      "https://user@box.ts.net/hexokit/12",
      "ftp://box.ts.net/hexokit/12",
      "rk://box/hexokit/12",
      "https://box.ts.net",
      "https://box.ts.net/",
      "https://box.ts.net/hexokit",
      "https://box.ts.net/hexokit/",
      "https://box.ts.net/hexokit/12/",
      "https://box.ts.net/hexokit/12/extra",
      "https://box.ts.net//hexokit/12",
      "https://box.ts.net/hexokit/12?x=1",
      "https://box.ts.net/hexokit/12?",
      "https://box.ts.net/hexokit%2Fevil/12",
      "https://box.ts.net/../12",
      "https://box.ts.net/bad.server/12",
      "https://box.ts.net/hexokit/abc",
      "https://box.ts.net/hexokit/@",
      "https://box.ts.net/hexokit/%254012",
      "https://box.ts.net/hexokit/12#",
      "https://box.ts.net/hexokit/12#foo",
      "https://box.ts.net/hexokit/12#@12",
      "https://box.ts.net/hexokit/12#%foo",
      "https://box.ts.net/hexokit\n/12",
      "https://box.ts.net/hexokit/12\x00",
      "https://box.ts.net/hexokit/12 extra",
      "https://box.ts.net:99999/hexokit/12",
      "a/b/c/@12",
      "bad.host/hexokit/@12",
      "-badhost/hexokit/@12",
      "loom2/bad.server/@12",
      "hexokit/%7/web",
      "hexokit/@12/tty/2",
      "hexokit/@12/3",
      "hexokit/@12/web/17",
      "hexokit/@12/@3",
      "hexokit/%7/%8",
      "/hexokit/@12",
      "hexokit/@12/",
      "hexokit//@12",
      "%7/web",
      "=sess:win",
      "sess:win",
    ];
    for (const input of bad) {
      expect(parseTabRef(input), `expected null for ${JSON.stringify(input)}`).toBeNull();
    }
  });
});

describe("buildCanonicalTabUrl / buildShortTabAddr / tabRoutePath", () => {
  it("prefers canonicalUrl, normalizes origin, and falls back to windowOrigin", () => {
    expect(
      buildCanonicalTabUrl({
        canonicalUrl: "HTTPS://HK-Loom2.tail1234.ts.net:443/",
        windowOrigin: "http://127.0.0.1:6123",
        server: "hexokit",
        windowId: "@12",
        paneId: "%7",
      }),
    ).toBe("https://hk-loom2.tail1234.ts.net/hexokit/12#%7");

    expect(
      buildCanonicalTabUrl({
        canonicalUrl: "",
        windowOrigin: "http://127.0.0.1:6123",
        server: "hexokit",
        windowId: "@12",
      }),
    ).toBe("http://127.0.0.1:6123/hexokit/12");

    expect(
      buildCanonicalTabUrl({
        canonicalUrl: null,
        windowOrigin: "http://127.0.0.1:6123",
        server: "bad.server",
        windowId: "@12",
      }),
    ).toBeNull();
  });

  it("formats short addresses and route paths", () => {
    expect(buildShortTabAddr({ hostName: "loom2", server: "hexokit", windowId: "@12" })).toBe(
      "loom2/hexokit/@12",
    );
    expect(
      buildShortTabAddr({ hostName: "loom2", server: "hexokit", windowId: "@12", paneId: "%7" }),
    ).toBe("loom2/hexokit/%7");
    expect(buildShortTabAddr({ hostName: "", server: "hexokit", windowId: "@12" })).toBe(
      "hexokit/@12",
    );
    expect(tabRoutePath("hexokit", "@12")).toBe("/hexokit/12");
  });
});
