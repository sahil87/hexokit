import { describe, expect, it, vi } from "vitest";
import {
  buildCanonicalTabLinksForKeys,
  buildTabLinkActions,
  resolvePasteJumpAction,
  type PasteJumpHost,
} from "./tab-link";
import { makeWindowWithPanes } from "@/test-utils/fixtures";
import type { ProjectSession } from "@/types";

describe("buildTabLinkActions", () => {
  it("builds canonical link and short address actions without shortcuts", () => {
    const onCopy = vi.fn();
    const actions = buildTabLinkActions({
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
      windowOrigin: "http://127.0.0.1:6123",
      shortHostName: "loom2",
      server: "hexokit",
      windowId: "@12",
      onCopy,
    });

    expect(actions.map((a) => ({ id: a.id, label: a.label, description: a.description }))).toEqual([
      {
        id: "tab-copy-canonical-link",
        label: "Tab: Copy Tab Link",
        description: "https://hk-loom2.tail1234.ts.net/hexokit/12",
      },
      {
        id: "tab-copy-short-address",
        label: "Tab: Copy Short Address",
        description: "loom2/hexokit/@12",
      },
    ]);
    expect(actions.every((a) => a.shortcut === undefined)).toBe(true);

    actions[0].onSelect();
    actions[1].onSelect();
    expect(onCopy).toHaveBeenNthCalledWith(
      1,
      "https://hk-loom2.tail1234.ts.net/hexokit/12",
      "canonical",
    );
    expect(onCopy).toHaveBeenNthCalledWith(2, "loom2/hexokit/@12", "short");
  });

  it("falls back to windowOrigin and omits empty host prefix", () => {
    const actions = buildTabLinkActions({
      canonicalUrl: null,
      windowOrigin: "http://127.0.0.1:6123",
      shortHostName: "",
      server: "hexokit",
      windowId: "@12",
      onCopy: vi.fn(),
    });
    expect(actions[0].description).toBe("http://127.0.0.1:6123/hexokit/12");
    expect(actions[1].description).toBe("hexokit/@12");
  });
});

describe("buildCanonicalTabLinksForKeys", () => {
  it("resolves composite server:@N keys into unique canonical URLs in order", () => {
    const urls = buildCanonicalTabLinksForKeys(
      ["hexokit:@12", "fab-kit:@4", "hexokit:@12", "badkey", "hexokit:notawin"],
      {
        canonicalUrl: "https://hk-loom2.tail1234.ts.net",
        windowOrigin: "http://127.0.0.1:6123",
      },
    );
    expect(urls).toEqual([
      "https://hk-loom2.tail1234.ts.net/hexokit/12",
      "https://hk-loom2.tail1234.ts.net/fab-kit/4",
    ]);
  });
});

describe("resolvePasteJumpAction", () => {
  const remoteHosts: PasteJumpHost[] = [
    {
      id: "h1",
      name: "loom1",
      url: "http://127.0.0.1:6123",
      canonicalUrl: "https://hk-loom1.tail1234.ts.net",
      machine: "loom1-mac",
      current: true,
    },
    {
      id: "h2",
      name: "loom2",
      url: "https://hk-loom2.tail1234.ts.net",
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
      machine: "loom2-linux",
    },
  ];

  const sessionsByServer = new Map<string, ProjectSession[]>([
    [
      "hexokit",
      [
        {
          name: "alpha",
          windows: [
            makeWindowWithPanes({
              windowId: "@12",
              name: "main",
              panes: [
                { paneId: "%7", paneIndex: 0, cwd: "/repo", command: "zsh", isActive: true },
              ],
            }),
          ],
        },
      ],
    ],
  ]);

  function makeInput(overrides: Partial<Parameters<typeof resolvePasteJumpAction>[0]> = {}) {
    return {
      query: "",
      selfOrigins: ["https://hk-loom1.tail1234.ts.net", "http://127.0.0.1:6123"],
      selfNames: ["loom1"],
      sessionsByServer,
      inShell: false,
      remoteHosts,
      onNavigateLocal: vi.fn(),
      onNavigateShellHost: vi.fn(),
      onOpenExternal: vi.fn(),
      ...overrides,
    };
  }

  it("ignores empty, ordinary search queries, and bare @N/%N refs", () => {
    expect(resolvePasteJumpAction(makeInput({ query: "" }))).toBeNull();
    expect(resolvePasteJumpAction(makeInput({ query: "Board: Switch" }))).toBeNull();
    expect(resolvePasteJumpAction(makeInput({ query: "@12" }))).toBeNull();
    expect(resolvePasteJumpAction(makeInput({ query: "%7" }))).toBeNull();
  });

  it("routes workspace-short, same-host canonical URL, and same-host host-short locally", () => {
    const onNavigateLocal = vi.fn();
    const ws = resolvePasteJumpAction(makeInput({ query: "hexokit/@12", onNavigateLocal }));
    expect(ws?.label).toBe("Jump to hexokit › @12");
    expect(ws?.disabled).toBeFalsy();
    ws?.onSelect();
    expect(onNavigateLocal).toHaveBeenCalledWith("hexokit", "@12");

    const sameUrl = resolvePasteJumpAction(
      makeInput({ query: "https://hk-loom1.tail1234.ts.net/hexokit/12#%7", onNavigateLocal }),
    );
    expect(sameUrl?.label).toBe("Jump to loom1 › hexokit › @12");
    expect(sameUrl?.description).toBe("/hexokit/12#%7");
    sameUrl?.onSelect();
    expect(onNavigateLocal).toHaveBeenCalledWith("hexokit", "@12", "%7");

    const sameSurfaceUrl = resolvePasteJumpAction(
      makeInput({ query: "https://hk-loom1.tail1234.ts.net/hexokit/12#web/2", onNavigateLocal }),
    );
    expect(sameSurfaceUrl?.label).toBe("Jump to loom1 › hexokit › @12#web/2");
    expect(sameSurfaceUrl?.description).toBe("/hexokit/12#web/2");
    sameSurfaceUrl?.onSelect();
    expect(onNavigateLocal).toHaveBeenCalledWith("hexokit", "@12", "web/2");

    const sameHostShort = resolvePasteJumpAction(
      makeInput({ query: "LOOM1/hexokit/@12", onNavigateLocal }),
    );
    expect(sameHostShort?.label).toBe("Jump to loom1 › hexokit › @12");
    sameHostShort?.onSelect();
    expect(onNavigateLocal).toHaveBeenCalledTimes(4);
  });

  it("resolves same-host %N pane-only shorthand to its owning window and disables unknown pane", () => {
    const onNavigateLocal = vi.fn();
    const found = resolvePasteJumpAction(makeInput({ query: "hexokit/%7", onNavigateLocal }));
    expect(found?.disabled).toBeFalsy();
    found?.onSelect();
    expect(onNavigateLocal).toHaveBeenCalledWith("hexokit", "@12", "%7");

    const missing = resolvePasteJumpAction(makeInput({ query: "hexokit/%999", onNavigateLocal }));
    expect(missing?.disabled).toBe(true);
    expect(missing?.description).toContain("%999");
  });

  it("routes remote registered hosts in Desktop Shell via onNavigateShellHost", () => {
    const onNavigateShellHost = vi.fn();
    const byUrl = resolvePasteJumpAction(
      makeInput({
        query: "https://hk-loom2.tail1234.ts.net/hexokit/15#web/2",
        inShell: true,
        onNavigateShellHost,
      }),
    );
    expect(byUrl?.label).toBe("Jump to loom2 › hexokit › @15#web/2");
    expect(byUrl?.disabled).toBeFalsy();
    byUrl?.onSelect();
    expect(onNavigateShellHost).toHaveBeenCalledWith("h2", "/hexokit/15#web/2");

    const byAlias = resolvePasteJumpAction(
      makeInput({
        query: "loom2-linux/hexokit/@15/code",
        inShell: true,
        onNavigateShellHost,
      }),
    );
    expect(byAlias?.label).toBe("Jump to loom2 › hexokit › @15#code");
    byAlias?.onSelect();
    expect(onNavigateShellHost).toHaveBeenLastCalledWith("h2", "/hexokit/15#code");
  });

  it("routes remote hosts and unregistered URLs externally in browser", () => {
    const onOpenExternal = vi.fn();
    const regBrowser = resolvePasteJumpAction(
      makeInput({
        query: "loom2/hexokit/@15/web/2",
        inShell: false,
        onOpenExternal,
      }),
    );
    expect(regBrowser?.label).toBe("Jump to loom2 › hexokit › @15#web/2");
    regBrowser?.onSelect();
    expect(onOpenExternal).toHaveBeenCalledWith("https://hk-loom2.tail1234.ts.net/hexokit/15#web/2");

    const extUrl = resolvePasteJumpAction(
      makeInput({
        query: "https://unregistered.tail1234.ts.net/work/4#code",
        inShell: true,
        onOpenExternal,
      }),
    );
    expect(extUrl?.label).toBe("Jump to unregistered.tail1234.ts.net › work › @4#code");
    expect(extUrl?.description).toBe("External host — opens in browser");
    extUrl?.onSelect();
    expect(onOpenExternal).toHaveBeenCalledWith("https://unregistered.tail1234.ts.net/work/4#code");
  });

  it("renders disabled guidance for unknown host-short aliases and remote pane-only refs", () => {
    const unknown = resolvePasteJumpAction(makeInput({ query: "ghost/hexokit/@12" }));
    expect(unknown?.disabled).toBe(true);
    expect(unknown?.description).toBe('Unknown host "ghost" — add in Settings → Hosts');

    const remotePane = resolvePasteJumpAction(
      makeInput({ query: "loom2/hexokit/%7", inShell: true }),
    );
    expect(remotePane?.disabled).toBe(true);
    expect(remotePane?.description).toContain("@N");
  });
});
