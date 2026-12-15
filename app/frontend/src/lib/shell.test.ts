import { describe, it, expect, afterEach, vi } from "vitest";
import {
  addShellHost,
  addShellHostDirect,
  addShellHostEntry,
  canAddShellHost,
  canAddShellHostDirect,
  canChangeShellZoom,
  canCloseShellWindow,
  canConnectShellSsh,
  changeShellZoom,
  checkShellHosts,
  canConfirmedRemoveShellHost,
  canNewShellWindow,
  canOpenShellHostPath,
  canParkShellWebView,
  canRemoveShellHost,
  canRenameShellHost,
  canSetShellHostUrl,
  canReorderShellHosts,
  canShellPopout,
  canShellWeb,
  canSubscribeShellPower,
  canSubscribeShellServers,
  canUseShellHosts,
  canUseShellPrefs,
  closeShellWindow,
  connectShellSsh,
  createShellWebView,
  destroyShellWebView,
  findShellWebView,
  getShellStripPrefs,
  getShellViewerPrefs,
  goBackShellWebView,
  goForwardShellWebView,
  isShell,
  listShellHosts,
  listShellServers,
  loadShellWebView,
  onShellAttached,
  onShellHostsChanged,
  onShellNavigate,
  onShellPowerChanged,
  onShellPrefsChange,
  onShellSshProgress,
  onShellViewerPrefsChange,
  onShellServersChanged,
  onShellWebEvent,
  openShellHostPath,
  openShellWebViewDevTools,
  parkShellWebView,
  parseShellWebEvent,
  probeShellHost,
  confirmedRemoveShellHost,
  newShellWindow,
  reloadShellWebView,
  removeShellHost,
  removeShellHostEntry,
  renameShellHost,
  setShellCanonicalUrl,
  setShellHostUrl,
  setShellWebViewBounds,
  setShellWebViewChords,
  setShellWebViewVisible,
  setShellWebViewZoom,
  stopFindShellWebView,
  reorderShellHosts,
  setShellAccent,
  setShellBadge,
  setShellNameplate,
  setShellPref,
  setShellViewerPref,
  seedShellViewerPrefs,
  shellInfo,
  shellPopout,
  shellWebMode,
  switchShellHostEntry,
  switchShellServer,
} from "./shell";

// The desktop shell injects window.runkitShell at runtime via its preload
// contextBridge — nothing type-level guarantees the shape, so these tests
// prove the structural narrowing: well-formed bridges are read, everything
// else (absent, null, primitives, wrong field types) reads as "not a shell".

afterEach(() => {
  delete window.runkitShell;
});

describe("shellInfo / isShell", () => {
  it("returns null / false in a plain browser (bridge absent)", () => {
    expect(shellInfo()).toBeNull();
    expect(isShell()).toBe(false);
  });

  it("returns the shell metadata for a well-formed bridge", () => {
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(shellInfo()).toEqual({ version: "1.2.3", platform: "darwin" });
    expect(isShell()).toBe(true);
  });

  it("does not leak extra bridge members (e.g. the welcome IPC namespace)", () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      __welcome: { testServer: () => Promise.resolve() },
    };
    expect(shellInfo()).toEqual({ version: "1.2.3", platform: "darwin" });
  });

  it("rejects a malformed bridge with a non-string version", () => {
    window.runkitShell = { version: 123, platform: "darwin" };
    expect(shellInfo()).toBeNull();
    expect(isShell()).toBe(false);
  });

  it("rejects a bridge missing the platform field", () => {
    window.runkitShell = { version: "1.2.3" };
    expect(shellInfo()).toBeNull();
  });

  it("rejects null and primitive bridge values", () => {
    window.runkitShell = null;
    expect(isShell()).toBe(false);
    window.runkitShell = "1.2.3";
    expect(isShell()).toBe(false);
  });
});

// The servers group rides the same runtime-injected bridge: list/switch must
// read well-formed results and degrade to null/false for everything else —
// absent bridge (plain browser), a pre-servers shell, malformed entries,
// denied ({ ok: false }) results, and rejected invokes.

const serverA = { id: "a", name: "studio-mac", url: "http://a:3000", active: true };
const serverB = { id: "b", name: "lab", url: "http://b:3000", active: false };

function bridgeWith(servers: unknown): void {
  window.runkitShell = { version: "1.2.3", platform: "darwin", servers };
}

describe("listShellServers", () => {
  it("resolves the entries for a well-formed bridge and list result", async () => {
    bridgeWith({
      list: () => Promise.resolve({ ok: true, servers: [serverA, serverB] }),
      switch: () => Promise.resolve({ ok: true }),
    });
    expect(await listShellServers()).toEqual([serverA, serverB]);
  });

  it("resolves null in a plain browser (bridge absent)", async () => {
    expect(await listShellServers()).toBeNull();
  });

  it("resolves null on a shell without the servers group (older shell)", async () => {
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(await listShellServers()).toBeNull();
  });

  it("resolves null when the group members are not functions", async () => {
    bridgeWith({ list: "nope", switch: () => Promise.resolve({ ok: true }) });
    expect(await listShellServers()).toBeNull();
  });

  it("resolves null on a malformed entry (non-boolean active)", async () => {
    bridgeWith({
      list: () => Promise.resolve({ ok: true, servers: [{ ...serverA, active: "yes" }] }),
      switch: () => Promise.resolve({ ok: true }),
    });
    expect(await listShellServers()).toBeNull();
  });

  it("resolves null on a denied result ({ ok: false })", async () => {
    bridgeWith({
      list: () => Promise.resolve({ ok: false, error: "Not allowed" }),
      switch: () => Promise.resolve({ ok: true }),
    });
    expect(await listShellServers()).toBeNull();
  });

  it("resolves null when the invoke rejects", async () => {
    bridgeWith({
      list: () => Promise.reject(new Error("ipc gone")),
      switch: () => Promise.resolve({ ok: true }),
    });
    expect(await listShellServers()).toBeNull();
  });
});

type BridgeCase = {
  name: string;
  available?: () => boolean;
  invoke: () => Promise<unknown>;
  install: (member: unknown) => void;
  installOlder: () => void;
  args: unknown[];
  structured?: boolean;
};

const baseServersBridge = {
  list: () => Promise.resolve({ ok: true, servers: [] }),
  switch: () => Promise.resolve({ ok: true }),
};

const bridgeCases: BridgeCase[] = [
  {
    name: "switch",
    invoke: () => switchShellServer("b"),
    install: (member) => bridgeWith({ ...baseServersBridge, switch: member }),
    installOlder: () => { window.runkitShell = { version: "1.2.3", platform: "darwin" }; },
    args: ["b"],
  },
  {
    name: "add",
    available: canAddShellHost,
    invoke: () => addShellHost(),
    install: (member) => bridgeWith({ ...baseServersBridge, add: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: [],
  },
  {
    name: "addDirect",
    available: canAddShellHostDirect,
    invoke: () => addShellHostDirect("lab", "http://b:3000"),
    install: (member) => bridgeWith({ ...baseServersBridge, addDirect: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: ["lab", "http://b:3000"],
    structured: true,
  },
  {
    name: "badge",
    invoke: () => setShellBadge(3),
    install: (member) => {
      window.runkitShell = { version: "1.2.3", platform: "darwin", badge: { set: member } };
    },
    installOlder: () => { window.runkitShell = { version: "1.2.3", platform: "darwin" }; },
    args: [3],
  },
  {
    name: "accent",
    invoke: () => setShellAccent("#8b7ff0"),
    install: (member) => {
      window.runkitShell = { version: "1.2.3", platform: "darwin", accent: { set: member } };
    },
    installOlder: () => { window.runkitShell = { version: "1.2.3", platform: "darwin" }; },
    args: ["#8b7ff0"],
  },
  {
    name: "newWindow",
    available: canNewShellWindow,
    invoke: () => newShellWindow(),
    install: (member) => {
      window.runkitShell = { version: "1.2.3", platform: "darwin", windows: { newWindow: member } };
    },
    installOlder: () => { window.runkitShell = { version: "1.2.3", platform: "darwin" }; },
    args: [],
  },
  {
    name: "closeWindow",
    available: canCloseShellWindow,
    invoke: () => closeShellWindow(),
    install: (member) => {
      window.runkitShell = {
        version: "1.2.3",
        platform: "darwin",
        windows: { newWindow: () => Promise.resolve({ ok: true }), close: member },
      };
    },
    installOlder: () => {
      window.runkitShell = {
        version: "1.2.3",
        platform: "darwin",
        windows: { newWindow: () => Promise.resolve({ ok: true }) },
      };
    },
    args: [],
  },
  {
    name: "reorder",
    available: canReorderShellHosts,
    invoke: () => reorderShellHosts("b", 0),
    install: (member) => bridgeWith({ ...baseServersBridge, reorder: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: ["b", 0],
  },
  {
    name: "remove",
    available: canRemoveShellHost,
    invoke: () => removeShellHost("b"),
    install: (member) => bridgeWith({ ...baseServersBridge, remove: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: ["b"],
  },
  {
    name: "removeConfirmed",
    available: canConfirmedRemoveShellHost,
    invoke: () => confirmedRemoveShellHost("b"),
    install: (member) => bridgeWith({ ...baseServersBridge, removeConfirmed: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: ["b"],
  },
  {
    name: "setHostUrl",
    available: canSetShellHostUrl,
    invoke: () => setShellHostUrl("b", "http://x:4100"),
    install: (member) => bridgeWith({ ...baseServersBridge, setUrl: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: ["b", "http://x:4100"],
  },
  {
    name: "rename",
    available: canRenameShellHost,
    invoke: () => renameShellHost("b", "lab-2"),
    install: (member) => bridgeWith({ ...baseServersBridge, rename: member }),
    installOlder: () => bridgeWith(baseServersBridge),
    args: ["b", "lab-2"],
  },
];

function expectBridgeResult(result: unknown, structured = false, success = false): void {
  if (structured) {
    expect(result).toMatchObject({ ok: success });
  } else {
    expect(result).toBe(success);
  }
}

describe("optional shell bridge invokers", () => {
  it.each(bridgeCases)("$name accepts a valid acknowledgement and forwards arguments", async (bridge) => {
    let seen: unknown[] | null = null;
    bridge.install((...args: unknown[]) => {
      seen = args;
      return Promise.resolve({ ok: true });
    });
    expect(bridge.available?.() ?? true).toBe(true);
    expectBridgeResult(await bridge.invoke(), bridge.structured, true);
    expect(seen).toEqual(bridge.args);
  });

  it.each(bridgeCases)("$name is unavailable in a browser and an older shell", async (bridge) => {
    expect(bridge.available?.() ?? false).toBe(false);
    expectBridgeResult(await bridge.invoke(), bridge.structured);
    bridge.installOlder();
    expect(bridge.available?.() ?? false).toBe(false);
    expectBridgeResult(await bridge.invoke(), bridge.structured);
  });

  it.each(bridgeCases)("$name rejects a non-function bridge member", async (bridge) => {
    bridge.install("not-a-function");
    expect(bridge.available?.() ?? false).toBe(false);
    expectBridgeResult(await bridge.invoke(), bridge.structured);
  });

  it.each(bridgeCases)("$name resolves failure for denied and rejected invocations", async (bridge) => {
    bridge.install(() => Promise.resolve({ ok: false, error: "Not allowed" }));
    expectBridgeResult(await bridge.invoke(), bridge.structured);
    bridge.install(() => Promise.reject(new Error("ipc gone")));
    expectBridgeResult(await bridge.invoke(), bridge.structured);
  });

  it("removeConfirmed remains independent from remove", async () => {
    bridgeWith({ ...baseServersBridge, remove: () => Promise.resolve({ ok: true }) });
    expect(canConfirmedRemoveShellHost()).toBe(false);
    expect(await confirmedRemoveShellHost("a")).toBe(false);
  });

  it("addDirect carries a main-side error and supplies a generic fallback", async () => {
    bridgeWith({
      ...baseServersBridge,
      addDirect: () => Promise.resolve({ ok: false, error: "No response from host" }),
    });
    expect(await addShellHostDirect("", "http://b:3000")).toEqual({
      ok: false,
      error: "No response from host",
    });

    bridgeWith({ ...baseServersBridge, addDirect: () => Promise.resolve({ ok: false }) });
    const result = await addShellHostDirect("", "http://b:3000");
    expect(result.ok).toBe(false);
    if (!result.ok) expect(result.error).not.toBe("");
  });

  it("addDirect rejects malformed acknowledgements without throwing", async () => {
    bridgeWith({ ...baseServersBridge, addDirect: () => Promise.resolve("added") });
    expect((await addShellHostDirect("", "http://b:3000")).ok).toBe(false);
  });
});

// The windows.popout invoker rides the same additive pattern as close: a
// shell predating the channel narrows false and the wrapper resolves null,
// so an older shell's popout gate falls back to hiding the Pop out verb.
// The result is structural: only `{ ok: true, windowId: <finite number> }`
// resolves the id — everything else is null, and the wrapper never throws.

function windowsBridgeWith(windows: unknown): void {
  window.runkitShell = { version: "1.2.3", platform: "darwin", windows };
}

const baseWindowsBridge = {
  newWindow: () => Promise.resolve({ ok: true }),
};

describe("canShellPopout", () => {
  it("is false in a plain browser and on a shell without the windows group", () => {
    expect(canShellPopout()).toBe(false);
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(canShellPopout()).toBe(false);
  });

  it("is false on a windows group without popout (older shell)", () => {
    windowsBridgeWith(baseWindowsBridge);
    expect(canShellPopout()).toBe(false);
  });

  it("is false when the popout member is not a function", () => {
    windowsBridgeWith({ ...baseWindowsBridge, popout: "nope" });
    expect(canShellPopout()).toBe(false);
  });

  it("is true when the windows group carries a popout invoker", () => {
    windowsBridgeWith({ ...baseWindowsBridge, popout: () => Promise.resolve({ ok: true, windowId: 2 }) });
    expect(canShellPopout()).toBe(true);
  });
});

describe("shellPopout", () => {
  const ROUTE = "/rk-dev/@12?pop=web";

  it("resolves null in a plain browser (bridge absent)", async () => {
    expect(await shellPopout(ROUTE)).toBeNull();
  });

  it("resolves null on a windows group without popout (older shell)", async () => {
    windowsBridgeWith(baseWindowsBridge);
    expect(await shellPopout(ROUTE)).toBeNull();
  });

  it("resolves null when the popout member is not a function", async () => {
    windowsBridgeWith({ ...baseWindowsBridge, popout: 42 });
    expect(await shellPopout(ROUTE)).toBeNull();
  });

  it("resolves null when the invoke rejects", async () => {
    windowsBridgeWith({ ...baseWindowsBridge, popout: () => Promise.reject(new Error("ipc gone")) });
    expect(await shellPopout(ROUTE)).toBeNull();
  });

  it("resolves null on a denied result ({ ok: false })", async () => {
    windowsBridgeWith({
      ...baseWindowsBridge,
      popout: () => Promise.resolve({ ok: false, error: "Not allowed" }),
    });
    expect(await shellPopout(ROUTE)).toBeNull();
  });

  it("resolves null on malformed results (missing or wrong-typed windowId)", async () => {
    for (const malformed of [
      { ok: true },
      { ok: true, windowId: "2" },
      { ok: true, windowId: Number.POSITIVE_INFINITY },
      { windowId: 2 },
      "opened",
    ]) {
      windowsBridgeWith({ ...baseWindowsBridge, popout: () => Promise.resolve(malformed) });
      expect(await shellPopout(ROUTE)).toBeNull();
    }
  });

  it("resolves the window id on a well-formed result", async () => {
    windowsBridgeWith({
      ...baseWindowsBridge,
      popout: () => Promise.resolve({ ok: true, windowId: 7 }),
    });
    expect(await shellPopout(ROUTE)).toEqual({ windowId: 7 });
  });

  it("maps a positive rect to rounded width/height payload keys", async () => {
    let seen: unknown = null;
    windowsBridgeWith({
      ...baseWindowsBridge,
      popout: (payload: unknown) => {
        seen = payload;
        return Promise.resolve({ ok: true, windowId: 7 });
      },
    });
    expect(await shellPopout(ROUTE, { w: 640.4, h: 480.6 })).toEqual({ windowId: 7 });
    expect(seen).toEqual({ route: ROUTE, width: 640, height: 481 });
  });

  it("omits width/height when the rect is absent or non-positive", async () => {
    const seen: unknown[] = [];
    windowsBridgeWith({
      ...baseWindowsBridge,
      popout: (payload: unknown) => {
        seen.push(payload);
        return Promise.resolve({ ok: true, windowId: 7 });
      },
    });
    await shellPopout(ROUTE);
    await shellPopout(ROUTE, { w: 0, h: 480 });
    expect(seen).toEqual([{ route: ROUTE }, { route: ROUTE }]);
  });
});

describe("listShellServers optional fields", () => {
  it("parses newer optional fields and older entries", async () => {
    bridgeWith({
      ...baseServersBridge,
      list: () =>
        Promise.resolve({
          ok: true,
          servers: [
            { ...serverA, accentColor: "#8b7ff0", waiting: 3 },
            { ...serverB, machine: "sahil@ws-01", os: "linux", agents: 4, current: true },
          ],
        }),
    });
    expect(await listShellServers()).toEqual([
      { ...serverA, accentColor: "#8b7ff0", waiting: 3 },
      { ...serverB, machine: "sahil@ws-01", os: "linux", agents: 4, current: true },
    ]);
  });

  it("rejects wrong-typed optional fields", async () => {
    for (const entry of [
      { ...serverA, accentColor: 42 },
      { ...serverA, waiting: "3" },
      { ...serverA, machine: 7 },
      { ...serverA, os: false },
      { ...serverA, agents: "3" },
      { ...serverA, current: "yes" },
    ]) {
      bridgeWith({
        ...baseServersBridge,
        list: () => Promise.resolve({ ok: true, servers: [entry] }),
      });
      expect(await listShellServers()).toBeNull();
    }
  });
});

// The web group backs the web tile's native engine: the fourteen core
// members shipped together in one shell release, so their presence is
// all-or-nothing (the `mode` and `park` invokers are additive, narrowed
// separately); the invokers degrade to false and the subscription to a
// no-op disposer everywhere else.

function fullWebBridge(overrides: Record<string, unknown> = {}) {
  return {
    create: vi.fn(() => Promise.resolve({ ok: true })),
    destroy: vi.fn(() => Promise.resolve({ ok: true })),
    bounds: vi.fn(() => Promise.resolve({ ok: true })),
    visible: vi.fn(() => Promise.resolve({ ok: true })),
    load: vi.fn(() => Promise.resolve({ ok: true })),
    reload: vi.fn(() => Promise.resolve({ ok: true })),
    back: vi.fn(() => Promise.resolve({ ok: true })),
    forward: vi.fn(() => Promise.resolve({ ok: true })),
    find: vi.fn(() => Promise.resolve({ ok: true })),
    stopFind: vi.fn(() => Promise.resolve({ ok: true })),
    zoom: vi.fn(() => Promise.resolve({ ok: true })),
    chords: vi.fn(() => Promise.resolve({ ok: true })),
    devtools: vi.fn(() => Promise.resolve({ ok: true })),
    onEvent: vi.fn((_handler: (payload: unknown) => void) => vi.fn()),
    ...overrides,
  };
}

/** The pre-parity seven-member group (create/destroy/bounds/visible/load/
 *  reload/onEvent) — a shell that predates the parity channels. */
function legacyWebBridge() {
  const bridge = fullWebBridge() as Record<string, unknown>;
  for (const member of ["back", "forward", "find", "stopFind", "zoom", "chords", "devtools"]) {
    delete bridge[member];
  }
  return bridge;
}

function webBridgeWith(web: unknown): void {
  window.runkitShell = { version: "1.2.3", platform: "darwin", web };
}

describe("canShellWeb", () => {
  it("is false in a plain browser and on a shell without the web group", () => {
    expect(canShellWeb()).toBe(false);
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(canShellWeb()).toBe(false);
  });

  it("is false on a partial group (a missing member fails the whole group)", () => {
    const partial = fullWebBridge();
    delete (partial as Record<string, unknown>).onEvent;
    webBridgeWith(partial);
    expect(canShellWeb()).toBe(false);
  });

  it("is false when a member is not a function", () => {
    webBridgeWith(fullWebBridge({ create: "nope" }));
    expect(canShellWeb()).toBe(false);
  });

  it("is false on a pre-parity group (the seven-member 3d set narrows to null)", () => {
    webBridgeWith(legacyWebBridge());
    expect(canShellWeb()).toBe(false);
  });

  it("is true on the full fourteen-member group", () => {
    webBridgeWith(fullWebBridge());
    expect(canShellWeb()).toBe(true);
  });
});

describe("web bridge invokers", () => {
  it("forward arguments and resolve true on { ok: true }", async () => {
    const web = fullWebBridge();
    webBridgeWith(web);
    expect(await createShellWebView("web-1", "https://github.com")).toBe(true);
    expect(web.create).toHaveBeenCalledWith("web-1", "https://github.com", undefined);
    expect(await destroyShellWebView("web-1")).toBe(true);
    expect(web.destroy).toHaveBeenCalledWith("web-1");
    expect(await setShellWebViewBounds("web-1", { x: 10, y: 20, width: 300, height: 200 })).toBe(true);
    expect(web.bounds).toHaveBeenCalledWith("web-1", 10, 20, 300, 200);
    expect(await setShellWebViewVisible("web-1", false)).toBe(true);
    expect(web.visible).toHaveBeenCalledWith("web-1", false);
    expect(await loadShellWebView("web-1", "https://example.com")).toBe(true);
    expect(web.load).toHaveBeenCalledWith("web-1", "https://example.com");
    expect(await reloadShellWebView("web-1")).toBe(true);
    expect(web.reload).toHaveBeenCalledWith("web-1");
  });

  it("parity invokers forward arguments and resolve true on { ok: true }", async () => {
    const web = fullWebBridge();
    webBridgeWith(web);
    expect(await goBackShellWebView("web-1")).toBe(true);
    expect(web.back).toHaveBeenCalledWith("web-1");
    expect(await goForwardShellWebView("web-1")).toBe(true);
    expect(web.forward).toHaveBeenCalledWith("web-1");
    expect(await findShellWebView("web-1", "foo", { forward: true, findNext: false })).toBe(true);
    expect(web.find).toHaveBeenCalledWith("web-1", "foo", true, false);
    expect(await stopFindShellWebView("web-1")).toBe(true);
    expect(web.stopFind).toHaveBeenCalledWith("web-1");
    expect(await setShellWebViewZoom("web-1", 1.25)).toBe(true);
    expect(web.zoom).toHaveBeenCalledWith("web-1", 1.25);
    const chords = [{ code: "KeyK", ctrl: true, meta: false, shift: false, alt: false }];
    expect(await setShellWebViewChords("web-1", chords)).toBe(true);
    expect(web.chords).toHaveBeenCalledWith("web-1", chords);
    expect(await openShellWebViewDevTools("web-1")).toBe(true);
    expect(web.devtools).toHaveBeenCalledWith("web-1");
  });

  it("parity invokers resolve false outside the shell and on a pre-parity shell", async () => {
    expect(await goBackShellWebView("web-1")).toBe(false);
    expect(await findShellWebView("web-1", "x", { forward: true, findNext: false })).toBe(false);
    expect(await openShellWebViewDevTools("web-1")).toBe(false);
    webBridgeWith(legacyWebBridge());
    expect(await goBackShellWebView("web-1")).toBe(false);
    expect(await goForwardShellWebView("web-1")).toBe(false);
    expect(await findShellWebView("web-1", "x", { forward: false, findNext: true })).toBe(false);
    expect(await stopFindShellWebView("web-1")).toBe(false);
    expect(await setShellWebViewZoom("web-1", 1)).toBe(false);
    expect(await setShellWebViewChords("web-1", [])).toBe(false);
    expect(await openShellWebViewDevTools("web-1")).toBe(false);
  });

  it("parity invokers resolve false on a rejected invoke, never throwing", async () => {
    webBridgeWith(fullWebBridge({ zoom: () => Promise.reject(new Error("ipc gone")) }));
    expect(await setShellWebViewZoom("web-9", 1.5)).toBe(false);
    webBridgeWith(fullWebBridge({ devtools: () => Promise.resolve({ ok: false, error: "Unknown tab" }) }));
    expect(await openShellWebViewDevTools("web-9")).toBe(false);
  });

  it("resolve false outside the shell and on an older shell without the group", async () => {
    expect(await createShellWebView("web-1", "https://github.com")).toBe(false);
    expect(await destroyShellWebView("web-1")).toBe(false);
    expect(await setShellWebViewBounds("web-1", { x: 0, y: 0, width: 1, height: 1 })).toBe(false);
    expect(await setShellWebViewVisible("web-1", true)).toBe(false);
    expect(await loadShellWebView("web-1", "https://example.com")).toBe(false);
    expect(await reloadShellWebView("web-1")).toBe(false);
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(await createShellWebView("web-1", "https://github.com")).toBe(false);
    expect(await reloadShellWebView("web-1")).toBe(false);
  });

  it("resolve false on a non-{ok:true} result and on a rejected invoke, never throwing", async () => {
    webBridgeWith(fullWebBridge({ reload: () => Promise.resolve({ ok: false, error: "Unknown tab" }) }));
    expect(await reloadShellWebView("web-9")).toBe(false);
    webBridgeWith(fullWebBridge({ reload: () => Promise.reject(new Error("ipc gone")) }));
    expect(await reloadShellWebView("web-9")).toBe(false);
    webBridgeWith(fullWebBridge({ visible: () => Promise.resolve("shown") }));
    expect(await setShellWebViewVisible("web-1", true)).toBe(false);
  });
});

describe("parkShellWebView", () => {
  it("is unavailable outside the shell and on a shell whose web group lacks the additive park invoker", async () => {
    expect(canParkShellWebView()).toBe(false);
    expect(await parkShellWebView("web-1")).toBe(false);
    webBridgeWith(fullWebBridge());
    expect(canParkShellWebView()).toBe(false);
    expect(await parkShellWebView("web-1")).toBe(false);
  });

  it("narrows a non-function park member out (the group stays usable, park reads absent)", async () => {
    webBridgeWith(fullWebBridge({ park: "nope" }));
    expect(canShellWeb()).toBe(true);
    expect(canParkShellWebView()).toBe(false);
    expect(await parkShellWebView("web-1")).toBe(false);
  });

  it("forwards the tabKey and resolves true on { ok: true } when park is present", async () => {
    const park = vi.fn(() => Promise.resolve({ ok: true }));
    webBridgeWith(fullWebBridge({ park }));
    expect(canParkShellWebView()).toBe(true);
    expect(await parkShellWebView("web-1")).toBe(true);
    expect(park).toHaveBeenCalledWith("web-1");
  });

  it("resolves false on a rejected invoke and a non-{ok:true} result, never throwing", async () => {
    webBridgeWith(fullWebBridge({ park: () => Promise.reject(new Error("ipc gone")) }));
    expect(await parkShellWebView("web-1")).toBe(false);
    webBridgeWith(fullWebBridge({ park: () => Promise.resolve({ ok: false, error: "Unknown tab" }) }));
    expect(await parkShellWebView("web-1")).toBe(false);
  });
});

// The memo is module-level state, so each case imports a fresh module copy
// wired to a stubbed health read.
describe("shellDaemonOrigin", () => {
  async function load(getHealth: () => Promise<unknown>) {
    vi.resetModules();
    vi.doMock("@/api/client", () => ({ getHealth }));
    return (await import("./shell")).shellDaemonOrigin;
  }

  afterEach(() => {
    vi.doUnmock("@/api/client");
    vi.resetModules();
  });

  it("derives the loopback origin from health.tunnel and memoizes the read", async () => {
    const getHealth = vi.fn(() => Promise.resolve({ status: "ok", hostname: "h", tunnel: 3000 }));
    const shellDaemonOrigin = await load(getHealth);
    expect(await shellDaemonOrigin()).toBe("http://127.0.0.1:3000");
    expect(await shellDaemonOrigin()).toBe("http://127.0.0.1:3000");
    expect(getHealth).toHaveBeenCalledTimes(1);
  });

  it("shares one in-flight read across concurrent callers", async () => {
    const getHealth = vi.fn(() => Promise.resolve({ tunnel: 3000 }));
    const shellDaemonOrigin = await load(getHealth);
    const origins = await Promise.all([shellDaemonOrigin(), shellDaemonOrigin()]);
    expect(origins).toEqual(["http://127.0.0.1:3000", "http://127.0.0.1:3000"]);
    expect(getHealth).toHaveBeenCalledTimes(1);
  });

  it("resolves null on a failed read, never throwing, and retries on the next call", async () => {
    const getHealth = vi
      .fn<() => Promise<unknown>>()
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({ tunnel: 3000 });
    const shellDaemonOrigin = await load(getHealth);
    expect(await shellDaemonOrigin()).toBeNull();
    expect(await shellDaemonOrigin()).toBe("http://127.0.0.1:3000");
    expect(getHealth).toHaveBeenCalledTimes(2);
  });

  it("resolves null when health carries no usable tunnel port", async () => {
    for (const health of [{ status: "ok" }, { tunnel: 0 }, { tunnel: "3000" }, { tunnel: 65536 }]) {
      const shellDaemonOrigin = await load(() => Promise.resolve(health));
      expect(await shellDaemonOrigin()).toBeNull();
    }
  });
});

describe("shellWebMode", () => {
  it("resolves the reported mode on an { ok: true } result", async () => {
    for (const mode of ["direct", "proxy", "legacy"] as const) {
      const modeFn = vi.fn(() => Promise.resolve({ ok: true, mode }));
      webBridgeWith(fullWebBridge({ mode: modeFn }));
      expect(await shellWebMode()).toBe(mode);
      expect(modeFn).toHaveBeenCalledTimes(1);
    }
  });

  it("resolves legacy outside the shell and on an older shell without the mode invoker", async () => {
    expect(await shellWebMode()).toBe("legacy");
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(await shellWebMode()).toBe("legacy");
    webBridgeWith(fullWebBridge());
    expect(await shellWebMode()).toBe("legacy");
  });

  it("resolves legacy on a rejected invoke and on malformed/denied results, never throwing", async () => {
    webBridgeWith(fullWebBridge({ mode: () => Promise.reject(new Error("ipc gone")) }));
    expect(await shellWebMode()).toBe("legacy");
    webBridgeWith(fullWebBridge({ mode: () => Promise.resolve({ ok: false, error: "denied" }) }));
    expect(await shellWebMode()).toBe("legacy");
    webBridgeWith(fullWebBridge({ mode: () => Promise.resolve({ ok: true, mode: "turbo" }) }));
    expect(await shellWebMode()).toBe("legacy");
    webBridgeWith(fullWebBridge({ mode: () => Promise.resolve({ ok: true }) }));
    expect(await shellWebMode()).toBe("legacy");
    webBridgeWith(fullWebBridge({ mode: () => Promise.resolve("direct") }));
    expect(await shellWebMode()).toBe("legacy");
  });

  it("a non-function mode member does not poison the group (mode reads as legacy)", async () => {
    webBridgeWith(fullWebBridge({ mode: "nope" }));
    expect(canShellWeb()).toBe(true);
    expect(await shellWebMode()).toBe("legacy");
  });
});

describe("parseShellWebEvent", () => {
  it("parses each relay kind with its fields", () => {
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "title", title: "GitHub" })).toEqual({
      tabKey: "web-1",
      kind: "title",
      title: "GitHub",
    });
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "favicon", favicons: ["https://x/f.ico"] }),
    ).toEqual({ tabKey: "web-1", kind: "favicon", favicons: ["https://x/f.ico"] });
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "loading", loading: true })).toEqual({
      tabKey: "web-1",
      kind: "loading",
      loading: true,
    });
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "failed", code: -105, description: "NAME_NOT_RESOLVED", url: "https://x" }),
    ).toEqual({ tabKey: "web-1", kind: "failed", code: -105, description: "NAME_NOT_RESOLVED", url: "https://x" });
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "url", url: "https://x/y", canGoBack: true, canGoForward: false }),
    ).toEqual({ tabKey: "web-1", kind: "url", url: "https://x/y", canGoBack: true, canGoForward: false });
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "focus" })).toEqual({
      tabKey: "web-1",
      kind: "focus",
    });
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "zoom", direction: "in" })).toEqual({
      tabKey: "web-1",
      kind: "zoom",
      direction: "in",
    });
  });

  it("parses the find relay with its ordinal fields", () => {
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "find", active: 2, total: 5, final: true }),
    ).toEqual({ tabKey: "web-1", kind: "find", active: 2, total: 5, final: true });
  });

  it("parses the chord relay with its key and modifier fields", () => {
    expect(
      parseShellWebEvent({
        tabKey: "web-1",
        kind: "chord",
        key: "k",
        code: "KeyK",
        ctrlKey: true,
        metaKey: false,
        shiftKey: false,
        altKey: false,
      }),
    ).toEqual({
      tabKey: "web-1",
      kind: "chord",
      key: "k",
      code: "KeyK",
      ctrlKey: true,
      metaKey: false,
      shiftKey: false,
      altKey: false,
    });
  });

  it("url carries an optional numeric httpStatus and omits it otherwise", () => {
    expect(
      parseShellWebEvent({
        tabKey: "web-1",
        kind: "url",
        url: "https://x/y",
        canGoBack: false,
        canGoForward: false,
        httpStatus: 502,
      }),
    ).toEqual({
      tabKey: "web-1",
      kind: "url",
      url: "https://x/y",
      canGoBack: false,
      canGoForward: false,
      httpStatus: 502,
    });
    expect(
      parseShellWebEvent({
        tabKey: "web-1",
        kind: "url",
        url: "https://x/y",
        canGoBack: false,
        canGoForward: false,
      }),
    ).toEqual({ tabKey: "web-1", kind: "url", url: "https://x/y", canGoBack: false, canGoForward: false });
  });

  it("drops a wrong-typed httpStatus and malformed find/chord payloads", () => {
    expect(
      parseShellWebEvent({
        tabKey: "web-1",
        kind: "url",
        url: "https://x/y",
        canGoBack: false,
        canGoForward: false,
        httpStatus: "502",
      }),
    ).toBeNull();
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "find", active: 1, total: "x", final: true }),
    ).toBeNull();
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "find", active: 1, total: 2 }),
    ).toBeNull();
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "chord", key: "k", code: "KeyK", ctrlKey: "yes", metaKey: false, shiftKey: false, altKey: false }),
    ).toBeNull();
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "chord", key: "k" }),
    ).toBeNull();
  });

  it("returns null for non-objects, a missing/non-string tabKey, and unknown kinds", () => {
    expect(parseShellWebEvent("garbage")).toBeNull();
    expect(parseShellWebEvent(null)).toBeNull();
    expect(parseShellWebEvent(42)).toBeNull();
    expect(parseShellWebEvent({ kind: "title", title: "x" })).toBeNull();
    expect(parseShellWebEvent({ tabKey: 7, kind: "title", title: "x" })).toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "bogus" })).toBeNull();
  });

  it("returns null on wrong-typed required fields", () => {
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "title" })).toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "title", title: 3 })).toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "loading", loading: "yes" })).toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "failed", code: "x", description: "d", url: "u" })).toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "url", url: "https://x", canGoBack: true })).toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "favicon", favicons: "no" })).toBeNull();
  });

  it("keeps only string favicon entries and accepts only in/out zoom directions", () => {
    expect(
      parseShellWebEvent({ tabKey: "web-1", kind: "favicon", favicons: ["https://x/f.ico", 42, null] }),
    ).toEqual({ tabKey: "web-1", kind: "favicon", favicons: ["https://x/f.ico"] });
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "zoom", direction: "in" })).not.toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "zoom", direction: "out" })).not.toBeNull();
    expect(parseShellWebEvent({ tabKey: "web-1", kind: "zoom", direction: "reset" })).toBeNull();
  });
});

describe("onShellWebEvent", () => {
  it("returns a callable no-op disposer outside the shell and never fires", () => {
    const handler = vi.fn();
    const off = onShellWebEvent(handler);
    expect(typeof off).toBe("function");
    off();
    expect(handler).not.toHaveBeenCalled();
  });

  it("forwards parsed events and drops malformed payloads", () => {
    let relay: ((payload: unknown) => void) | null = null;
    const disposer = vi.fn();
    webBridgeWith(
      fullWebBridge({
        onEvent: (h: (payload: unknown) => void) => {
          relay = h;
          return disposer;
        },
      }),
    );
    const handler = vi.fn();
    const off = onShellWebEvent(handler);
    expect(relay).not.toBeNull();
    relay!({ tabKey: "web-1", kind: "title", title: "GitHub" });
    relay!({ tabKey: "web-1", kind: "bogus" });
    relay!("garbage");
    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler).toHaveBeenCalledWith({ tabKey: "web-1", kind: "title", title: "GitHub" });
    off();
    expect(disposer).toHaveBeenCalledTimes(1);
  });
});

function shellWith(extra: object): void {
  window.runkitShell = { version: "1.0.0", platform: "linux", ...extra };
}

// The strip's subscriptions, nameplate report and app prefs are additive
// optional members: each degrades to false / null / a callable no-op disposer
// when absent, rejecting, or malformed, and none ever throws.
describe("strip subscriptions", () => {
  it("returns callable no-op disposers outside the shell and on bare bridges", () => {
    expect(onShellServersChanged(() => {})).toBeTypeOf("function");
    expect(onShellServersChanged(() => {})()).toBeUndefined();
    shellWith({ servers: baseServersBridge });
    expect(canSubscribeShellServers()).toBe(false);
    expect(() => onShellServersChanged(() => {})()).not.toThrow();
    expect(() => onShellAttached(() => {})()).not.toThrow();
    expect(() => onShellPrefsChange(() => {})()).not.toThrow();
  });

  it("forwards servers:changed pings and tears the listener down", () => {
    const off = vi.fn();
    let pushed: (() => void) | undefined;
    shellWith({
      servers: {
        ...baseServersBridge,
        onChanged: (cb: () => void) => {
          pushed = cb;
          return off;
        },
      },
    });
    expect(canSubscribeShellServers()).toBe(true);
    const handler = vi.fn();
    const dispose = onShellServersChanged(handler);
    pushed?.();
    expect(handler).toHaveBeenCalledTimes(1);
    dispose();
    expect(off).toHaveBeenCalledTimes(1);
  });

  it("delivers a well-formed attach payload and drops malformed ones", () => {
    let push: ((payload: unknown) => void) | undefined;
    shellWith({
      servers: {
        ...baseServersBridge,
        onAttached: (cb: (payload: unknown) => void) => {
          push = cb;
          return () => {};
        },
      },
    });
    const handler = vi.fn();
    onShellAttached(handler);
    push?.({ previousId: "host-a" });
    push?.({ previousId: 7 });
    push?.(null);
    push?.({});
    expect(handler).toHaveBeenCalledTimes(1);
    expect(handler).toHaveBeenCalledWith("host-a");
  });

  it("survives a subscribe or teardown that throws", () => {
    shellWith({
      servers: {
        ...baseServersBridge,
        onChanged: () => {
          throw new Error("boom");
        },
        onAttached: () => () => {
          throw new Error("boom");
        },
      },
    });
    expect(() => onShellServersChanged(() => {})()).not.toThrow();
    expect(() => onShellAttached(() => {})()).not.toThrow();
  });
});

describe("setShellNameplate", () => {
  it("is false in a browser and on a shell without the nameplate group", async () => {
    expect(await setShellNameplate({ agents: 1 })).toBe(false);
    shellWith({});
    expect(await setShellNameplate({ agents: 1 })).toBe(false);
  });

  it("reports ok and degrades on rejection or a refusal", async () => {
    const set = vi.fn().mockResolvedValue({ ok: true });
    shellWith({ nameplate: { set } });
    expect(await setShellNameplate({ machine: "a@b", os: "linux", agents: 2 })).toBe(true);
    expect(set).toHaveBeenCalledWith({ machine: "a@b", os: "linux", agents: 2 });
    shellWith({ nameplate: { set: () => Promise.reject(new Error("x")) } });
    expect(await setShellNameplate({ agents: 1 })).toBe(false);
    shellWith({ nameplate: { set: () => Promise.resolve({ ok: false }) } });
    expect(await setShellNameplate({ agents: 1 })).toBe(false);
  });
});

describe("shell app prefs", () => {
  const good = { ok: true, prefs: { strip: { effect: "hex", motion: "cut", glint: false } } };

  it("is absent in a browser and on a shell without the prefs group", async () => {
    expect(canUseShellPrefs()).toBe(false);
    expect(await getShellStripPrefs()).toBeNull();
    expect(await setShellPref("strip.effect", "hex")).toBe(false);
    expect(await setShellPref("strip.glint", false)).toBe(false);
    shellWith({ prefs: { get: () => Promise.resolve(good) } });
    expect(canUseShellPrefs()).toBe(false); // set is missing
  });

  it("reads parsed prefs and writes one key", async () => {
    const set = vi.fn().mockResolvedValue({ ok: true });
    shellWith({ prefs: { get: () => Promise.resolve(good), set } });
    expect(canUseShellPrefs()).toBe(true);
    expect(await getShellStripPrefs()).toEqual({ effect: "hex", motion: "cut", glint: false });
    expect(await setShellPref("strip.motion", "fade")).toBe(true);
    expect(set).toHaveBeenCalledWith("strip.motion", "fade");
    expect(await setShellPref("strip.glint", true)).toBe(true);
    expect(set).toHaveBeenCalledWith("strip.glint", true);
    // A stored `sweep` still forwards raw (an older host SPA's Settings writes it).
    expect(await setShellPref("strip.motion", "sweep")).toBe(true);
    expect(set).toHaveBeenLastCalledWith("strip.motion", "sweep");
  });

  it("degrades to null/false on rejection, refusal and malformed payloads", async () => {
    for (const result of [
      { ok: false, error: "Not allowed" },
      { ok: true },
      { ok: true, prefs: { strip: { effect: "plaid", motion: "cut" } } },
      { ok: true, prefs: { strip: { effect: "hex", motion: "cut", glint: "yes" } } },
      "nope",
      null,
    ]) {
      bridgeWith({
        version: "1.0.0",
        platform: "linux",
        prefs: { get: () => Promise.resolve(result), set: () => Promise.resolve(result) },
      });
      expect(await getShellStripPrefs()).toBeNull();
      expect(await setShellPref("strip.effect", "hex")).toBe(false);
    }
    shellWith({
      prefs: { get: () => Promise.reject(new Error("x")), set: () => Promise.reject(new Error("x")) },
    });
    expect(await getShellStripPrefs()).toBeNull();
    expect(await setShellPref("strip.effect", "hex")).toBe(false);
  });

  it("forwards well-formed change broadcasts only", () => {
    let push: ((payload: unknown) => void) | undefined;
    shellWith({
      prefs: {
        get: () => Promise.resolve(good),
        set: () => Promise.resolve({ ok: true }),
        onChange: (cb: (payload: unknown) => void) => {
          push = cb;
          return () => {};
        },
      },
    });
    const handler = vi.fn();
    onShellPrefsChange(handler);
    push?.({ strip: { effect: "scan", motion: "slide", glint: true } });
    push?.({ strip: { effect: "scan", motion: "slide" } }); // pre-glint shell: glint infers false
    push?.({ strip: { effect: "scan", motion: "sweep" } }); // legacy: resolves slide + glint on
    push?.({ strip: { effect: "scan" } });
    push?.({ strip: { effect: "scan", motion: "slide", glint: 1 } });
    push?.(undefined);
    expect(handler).toHaveBeenCalledTimes(3);
    expect(handler).toHaveBeenNthCalledWith(1, { effect: "scan", motion: "slide", glint: true });
    expect(handler).toHaveBeenNthCalledWith(2, { effect: "scan", motion: "slide", glint: false });
    expect(handler).toHaveBeenNthCalledWith(3, { effect: "scan", motion: "slide", glint: true });
  });
});

describe("shell viewer prefs", () => {
  it("narrows the viewer payload independently of the strip", async () => {
    for (const [viewer, expected] of [
      [undefined, null],
      [[], null],
      [{}, {}],
      [{ terminalFontSize: null, sidebarOpen: "yes", sidebarWidth: 900 }, { terminalFontSize: null, sidebarWidth: 400 }],
      [{ terminalFontSize: Infinity, unknown: true }, {}],
    ]) {
      shellWith({ prefs: { get: async () => ({ ok: true, prefs: { viewer } }) } });
      expect(await getShellViewerPrefs()).toEqual(expected);
    }
  });

  it("writes viewer namespaces and handles absent, malformed, and rejecting invokers", async () => {
    expect(await setShellViewerPref("sidebarOpen", true)).toBe(false);
    expect(await seedShellViewerPrefs({})).toBe(false);
    const set = vi.fn().mockResolvedValue({ ok: true });
    const seed = vi.fn().mockResolvedValue({ ok: true });
    shellWith({ prefs: { set, seed } });
    expect(await setShellViewerPref("terminalFontSize", null)).toBe(true);
    expect(set).toHaveBeenCalledWith("viewer.terminalFontSize", null);
    expect(await seedShellViewerPrefs({ sidebarWidth: 260 })).toBe(true);
    expect(seed).toHaveBeenCalledWith({ sidebarWidth: 260 });
    set.mockResolvedValue({ ok: false });
    seed.mockRejectedValue(new Error("unavailable"));
    expect(await setShellViewerPref("sidebarWidth", 270)).toBe(false);
    expect(await seedShellViewerPrefs({})).toBe(false);
  });

  it("ignores malformed broadcasts and disposes the subscription", () => {
    let push: (raw: unknown) => void = () => {};
    const dispose = vi.fn();
    shellWith({ prefs: { onChange: (listen: typeof push) => { push = listen; return dispose; } } });
    const receive = vi.fn();
    const off = onShellViewerPrefsChange(receive);
    push({ viewer: null });
    push({ strip: { effect: "glow", motion: "slide" } });
    push({ viewer: { sidebarOpen: false } });
    expect(receive).toHaveBeenCalledExactlyOnceWith({ sidebarOpen: false });
    off();
    expect(dispose).toHaveBeenCalledOnce();
  });
});

describe("app zoom stepper bridge", () => {
  function viewBridgeWith(view: unknown) {
    window.runkitShell = { version: "1.2.3", platform: "darwin", view };
  }

  it("is unavailable in a browser and on a shell whose view group lacks change", async () => {
    expect(canChangeShellZoom()).toBe(false);
    expect(await changeShellZoom("in")).toBe(false);
    viewBridgeWith({ onZoomChanged: () => () => {} });
    expect(canChangeShellZoom()).toBe(false);
    expect(await changeShellZoom("out")).toBe(false);
  });

  it("forwards the step and resolves true on { ok: true }", async () => {
    const change = vi.fn().mockResolvedValue({ ok: true });
    viewBridgeWith({ onZoomChanged: () => () => {}, change });
    expect(canChangeShellZoom()).toBe(true);
    expect(await changeShellZoom("in")).toBe(true);
    expect(change).toHaveBeenCalledWith("in");
    expect(await changeShellZoom("reset")).toBe(true);
    expect(change).toHaveBeenLastCalledWith("reset");
  });

  it("resolves false on a refusal or a rejection, never throwing", async () => {
    viewBridgeWith({ change: () => Promise.resolve({ ok: false, error: "Not allowed" }) });
    expect(await changeShellZoom("in")).toBe(false);
    viewBridgeWith({ change: () => Promise.reject(new Error("ipc gone")) });
    expect(await changeShellZoom("out")).toBe(false);
  });
});

describe("canonicalUrl and hosts bridges", () => {
  it("setShellCanonicalUrl degrades to false outside capable shells and forwards valid calls", async () => {
    expect(await setShellCanonicalUrl("https://hk-mac.tail1234.ts.net")).toBe(false);

    const set = vi.fn().mockResolvedValueOnce({ ok: true }).mockResolvedValueOnce({ ok: false, error: "bad" });
    window.runkitShell = { version: "1.2.3", platform: "darwin", canonicalUrl: { set } };
    expect(await setShellCanonicalUrl("https://hk-mac.tail1234.ts.net")).toBe(true);
    expect(set).toHaveBeenCalledWith("https://hk-mac.tail1234.ts.net");
    expect(await setShellCanonicalUrl("")).toBe(false);

    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      canonicalUrl: { set: () => Promise.reject(new Error("boom")) },
    };
    expect(await setShellCanonicalUrl("https://hk-mac.tail1234.ts.net")).toBe(false);
  });

  it("narrows ShellServer optional canonicalUrl and remote strictly when present", async () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: async () => ({
          ok: true,
          servers: [
            {
              id: "1",
              name: "mac",
              url: "http://127.0.0.1:6123",
              active: true,
              canonicalUrl: "https://hk-mac.tail1234.ts.net",
              remote: "mac-ssh",
            },
          ],
        }),
        switch: async () => ({ ok: true }),
      },
    };
    const servers = await listShellServers();
    expect(servers).toEqual([
      {
        id: "1",
        name: "mac",
        url: "http://127.0.0.1:6123",
        active: true,
        canonicalUrl: "https://hk-mac.tail1234.ts.net",
        remote: "mac-ssh",
      },
    ]);

    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: async () => ({
          ok: true,
          servers: [
            { id: "1", name: "bad", url: "http://127.0.0.1:6123", active: true, canonicalUrl: 42 },
          ],
        }),
        switch: async () => ({ ok: true }),
      },
    };
    expect(await listShellServers()).toBeNull();
  });

  it("falls back cleanly on older shells lacking runkitShell.hosts", async () => {
    window.runkitShell = { version: "1.2.3", platform: "darwin" };
    expect(canUseShellHosts()).toBe(false);
    expect(await listShellHosts()).toBeNull();
    expect(await addShellHostEntry({ url: "https://hk-box.tail1234.ts.net" })).toEqual({
      ok: false,
      error: "This desktop app does not support hosts.add",
    });
    expect(await removeShellHostEntry("1")).toBe(false);
    expect(await switchShellHostEntry("1")).toBe(false);
    expect(await probeShellHost("https://hk-box.tail1234.ts.net")).toBeNull();
    expect(await checkShellHosts()).toBeNull();
    const unsub = onShellHostsChanged(() => {});
    expect(() => unsub()).not.toThrow();
  });

  it("wraps all runkitShell.hosts operations with structural narrowing and never throws", async () => {
    let changedCb: (() => void) | undefined;
    const dispose = vi.fn();
    window.runkitShell = {
      version: "1.2.3",
      platform: "linux",
      hosts: {
        list: async () => ({
          ok: true,
          hosts: [
            {
              id: "h1",
              name: "loom2",
              url: "https://hk-loom2.tail1234.ts.net",
              active: false,
              canonicalUrl: "https://hk-loom2.tail1234.ts.net",
            },
          ],
        }),
        add: async () => ({
          ok: true,
          host: { id: "h2", name: "box3", url: "https://hk-box3.tail1234.ts.net", active: false },
          warning: "Added offline — timeout",
        }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({
          ok: true,
          origin: "https://hk-box3.tail1234.ts.net",
          hostname: "box3",
          instanceName: "Box Three",
          canonicalUrl: "https://hk-box3.tail1234.ts.net",
          instanceColor: "#22c55e",
          version: "3.27.0",
          os: "linux",
          latencyMs: 14,
        }),
        check: async () => ({
          ok: true,
          results: [
            {
              id: "h1",
              name: "loom2",
              url: "https://hk-loom2.tail1234.ts.net",
              reachable: true,
              latencyMs: 9,
              version: "3.27.0",
              canonicalUrl: "https://hk-loom2-new.tail1234.ts.net",
              drift: true,
            },
          ],
        }),
        onChanged: (cb: () => void) => {
          changedCb = cb;
          return dispose;
        },
      },
    };

    expect(canUseShellHosts()).toBe(true);
    expect(await listShellHosts()).toHaveLength(1);
    expect(await addShellHostEntry({ url: "https://hk-box3.tail1234.ts.net", name: "box3" })).toEqual({
      ok: true,
      host: { id: "h2", name: "box3", url: "https://hk-box3.tail1234.ts.net", active: false },
      warning: "Added offline — timeout",
    });
    expect(await removeShellHostEntry("h2")).toBe(true);
    expect(await switchShellHostEntry("h1")).toBe(true);
    expect(await probeShellHost("https://hk-box3.tail1234.ts.net")).toEqual({
      status: "ok",
      hostname: "box3",
      instanceName: "Box Three",
      canonicalUrl: "https://hk-box3.tail1234.ts.net",
      instanceColor: "#22c55e",
      version: "3.27.0",
      os: "linux",
    });
    expect(await checkShellHosts()).toEqual([
      {
        id: "h1",
        name: "loom2",
        url: "https://hk-loom2.tail1234.ts.net",
        reachable: true,
        latencyMs: 9,
        version: "3.27.0",
        canonicalUrl: "https://hk-loom2-new.tail1234.ts.net",
        drift: true,
      },
    ]);

    const handler = vi.fn();
    const off = onShellHostsChanged(handler);
    changedCb?.();
    expect(handler).toHaveBeenCalledOnce();
    off();
    expect(dispose).toHaveBeenCalledOnce();
    expect(canConnectShellSsh()).toBe(false);
    expect(await connectShellSsh({ target: "user@box" })).toEqual({
      ok: false,
      error: "This desktop app does not support SSH host bootstrap",
    });
    expect(() => onShellSshProgress(() => {})()).not.toThrow();
  });

  it("narrows additive runkitShell.hosts.{connectSsh,onSshProgress}", async () => {
    let progressCb: ((line: unknown) => void) | undefined;
    const dispose = vi.fn();
    const connectSsh = vi.fn().mockResolvedValue({
      ok: true,
      host: {
        id: "h9",
        name: "freshbox",
        url: "https://hk-freshbox.tail1234.ts.net",
        active: false,
        canonicalUrl: "https://hk-freshbox.tail1234.ts.net",
      },
      origin: "https://hk-freshbox.tail1234.ts.net",
      transport: "tailnet",
      warning: "check route",
    });
    window.runkitShell = {
      version: "1.2.3",
      platform: "linux",
      hosts: {
        list: async () => ({ ok: true, hosts: [] }),
        add: async () => ({ ok: false, error: "unused" }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({ ok: false, error: "unused" }),
        check: async () => ({ ok: true, results: [] }),
        connectSsh,
        onSshProgress: (cb: (line: unknown) => void) => {
          progressCb = cb;
          return dispose;
        },
      },
    };

    expect(canUseShellHosts()).toBe(true);
    expect(canConnectShellSsh()).toBe(true);

    const lines: string[] = [];
    const off = onShellSshProgress((line) => lines.push(line));
    progressCb?.("connecting to freshbox…");
    progressCb?.(123);
    expect(lines).toEqual(["connecting to freshbox…"]);

    const res = await connectShellSsh({ target: "user@freshbox", switchToHost: false });
    expect(connectSsh).toHaveBeenCalledWith({
      target: "user@freshbox",
      switchToHost: false,
    });
    expect(res).toEqual({
      ok: true,
      host: {
        id: "h9",
        name: "freshbox",
        url: "https://hk-freshbox.tail1234.ts.net",
        active: false,
        canonicalUrl: "https://hk-freshbox.tail1234.ts.net",
      },
      origin: "https://hk-freshbox.tail1234.ts.net",
      transport: "tailnet",
      warning: "check route",
    });

    off();
    expect(dispose).toHaveBeenCalledOnce();

    // Error & rejection degradation.
    connectSsh.mockResolvedValueOnce({ ok: false, error: "ssh failed" });
    expect(await connectShellSsh({ target: "user@bad" })).toEqual({ ok: false, error: "ssh failed" });
    connectSsh.mockRejectedValueOnce(new Error("ipc error"));
    expect(await connectShellSsh({ target: "user@bad" })).toEqual({
      ok: false,
      error: "The desktop app did not answer",
    });
  });

  it("narrows additive runkitShell.hosts.{openPath,onNavigate} and validates paths", async () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "linux",
      hosts: {
        list: async () => ({ ok: true, hosts: [] }),
        add: async () => ({ ok: false, error: "unused" }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({ ok: false, error: "unused" }),
        check: async () => ({ ok: true, results: [] }),
      },
    };
    expect(canOpenShellHostPath()).toBe(false);
    expect(await openShellHostPath("h1", "/hexokit/12")).toBe(false);

    let navCb: ((payload: unknown) => void) | undefined;
    const dispose = vi.fn();
    const openPath = vi.fn().mockResolvedValue({ ok: true });
    window.runkitShell = {
      version: "1.2.3",
      platform: "linux",
      hosts: {
        list: async () => ({ ok: true, hosts: [] }),
        add: async () => ({ ok: false, error: "unused" }),
        remove: async () => ({ ok: true }),
        switch: async () => ({ ok: true }),
        probe: async () => ({ ok: false, error: "unused" }),
        check: async () => ({ ok: true, results: [] }),
        openPath,
        onNavigate: (cb: (payload: unknown) => void) => {
          navCb = cb;
          return dispose;
        },
      },
    };

    expect(canOpenShellHostPath()).toBe(true);
    expect(await openShellHostPath("h2", "/hexokit/12")).toBe(true);
    expect(openPath).toHaveBeenCalledWith("h2", "/hexokit/12");

    openPath.mockResolvedValueOnce({ ok: false, error: "unknown host" });
    expect(await openShellHostPath("h-missing", "/hexokit/12")).toBe(false);
    openPath.mockRejectedValueOnce(new Error("ipc error"));
    expect(await openShellHostPath("h2", "/hexokit/12")).toBe(false);

    const navigated: string[] = [];
    const off = onShellNavigate((path) => navigated.push(path));
    navCb?.({ path: "/hexokit/12" });
    navCb?.({ path: "//evil.com/hexokit/12" });
    navCb?.({ path: "hexokit/12" });
    navCb?.({ path: "/hexokit/12\n" });
    navCb?.(null);
    navCb?.({ path: 123 });
    expect(navigated).toEqual(["/hexokit/12"]);

    off();
    expect(dispose).toHaveBeenCalledOnce();
  });

  it("canSubscribeShellPower / onShellPowerChanged narrow power:changed and degrade safely", () => {
    expect(canSubscribeShellPower()).toBe(false);
    const noop = onShellPowerChanged(() => {});
    expect(() => noop()).not.toThrow();

    let powerCb: ((payload: unknown) => void) | undefined;
    const dispose = vi.fn();
    window.runkitShell = {
      version: "1.0.0",
      platform: "darwin",
      power: {
        onChange: (cb: (payload: unknown) => void) => {
          powerCb = cb;
          return dispose;
        },
      },
    };

    expect(canSubscribeShellPower()).toBe(true);
    const events: boolean[] = [];
    const off = onShellPowerChanged(({ suspended }) => events.push(suspended));
    powerCb?.({ suspended: true });
    powerCb?.({ suspended: "yes" });
    powerCb?.(null);
    powerCb?.({});
    powerCb?.({ suspended: false });
    expect(events).toEqual([true, false]);

    off();
    expect(dispose).toHaveBeenCalledOnce();
  });
});
