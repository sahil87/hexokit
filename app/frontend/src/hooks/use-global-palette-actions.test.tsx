import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import type { ReactNode } from "react";
import { render, screen, fireEvent, cleanup, act, waitFor } from "@testing-library/react";
import { useGlobalPaletteActions } from "./use-global-palette-actions";
import { CommandPalette, type PaletteAction } from "@/components/command-palette";
import { OpenButton } from "@/components/open-button";
import { ChromeProvider } from "@/contexts/chrome-context";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { TestSettingsDialogProvider } from "@/test-utils/settings-dialog";
import { NewSheetProvider, useNewSheet } from "@/contexts/new-sheet-context";
import { stubMatchMedia } from "@/test-utils/match-media";
import { ToastProvider } from "@/components/toast";
import { registerServerSectionToggler, registerSidebarRowFocuser, setSidebarHostAvailable } from "@/lib/sidebar-events";
import { HOST_MENU_OPEN_EVENT, HOST_STRIP_FOCUS_EVENT } from "@/lib/shell-strip";
import { HELP_TOPICS, openHelpTopic } from "@/lib/help-topics";

/**
 * Tests for the layout-level global palette groups (260811-239r) — the hook
 * behind the single AppLayout-mounted CommandPalette. Verifies the group
 * composition/ordering (R9/R11: nav → font → refresh → help → shortcuts →
 * settings), the route-walk-driven nav mode (`Go: Workspace` on terminal
 * routes only), and the settings-dialog deep-link wiring (260818-bncw: the
 * `shortcuts-overlay` entry toggles the dialog's Shortcuts tab; `Settings:
 * Open` is a tab-less pure opener; `Settings: Appearance` deep-links).
 */

let mockMatches: Array<{ params: Record<string, string> }> = [{ params: {} }];
const mockNavigate = vi.fn();
const mockBack = vi.fn();
const mockForward = vi.fn();
let mockSearch: Record<string, unknown> = {};

vi.mock("@tanstack/react-router", () => ({
  useMatches: (opts?: { select?: (m: typeof mockMatches) => unknown }) =>
    opts?.select ? opts.select(mockMatches) : mockMatches,
  useNavigate: () => mockNavigate,
  useRouter: () => ({
    history: { back: () => mockBack(), forward: () => mockForward() },
    state: {
      get matches() {
        return mockMatches;
      },
    },
  }),
}));

// The cron entry actions fetch the current server's entries (wuiu R14) —
// mocked per-test; the default is an empty list (both actions disabled).
vi.mock("@/api/client", () => ({
  getCron: vi.fn().mockResolvedValue({ entries: [], deliveries: [] }),
  muteCron: vi.fn().mockResolvedValue({ ok: true }),
  deleteCron: vi.fn().mockResolvedValue({ ok: true }),
  startOperator: vi.fn(),
  postSettings: vi.fn().mockResolvedValue(undefined),
  restartOpenAIMCP: vi.fn().mockResolvedValue({ ok: true }),
  getGigPresets: vi.fn().mockResolvedValue({ installed: false }),
  getHopRepos: vi.fn().mockResolvedValue({ status: "missing", repos: [] }),
  scanHopRepos: vi.fn().mockResolvedValue({ status: "ready", repos: [] }),
  cloneHopRepo: vi.fn(),
  cloneHopWorkspace: vi.fn().mockResolvedValue({ ok: true, group: "planner", windowId: "@0" }),
  createServer: vi.fn().mockResolvedValue({ ok: true, windowId: "@0" }),
  spawnRiff: vi.fn(),
  getAllServerColors: vi.fn().mockResolvedValue({}),
  setServerColor: vi.fn(),
}));
import { getCron, muteCron, deleteCron, startOperator, postSettings, restartOpenAIMCP, getGigPresets, getHopRepos, scanHopRepos, cloneHopWorkspace, createServer } from "@/api/client";
import { subscribeWorkspaceLauncher } from "@/lib/workspace-launcher";
import { StandaloneSessionContextProvider } from "@/contexts/session-context";
import { InstanceNameValueProvider } from "@/contexts/instance-name-context";
import { narrowTailscaleSignal } from "@/lib/tailscale-signal";
import * as screenBreakStore from "@/lib/screen-break-store";
import { registerQuakeDrawerTarget, setQuakeMachineState } from "@/lib/quake-terminal";
import type { ProjectSession, WindowInfo } from "@/types";

// The help-topic twins' only seam is `openHelpTopic`; the registry stays real
// so the ids/labels under test are the shipped ones.
// The MCP endpoint copy entry — assert the write, never the OS clipboard.
vi.mock("@/lib/clipboard", () => ({
  copyToClipboard: vi.fn().mockResolvedValue(true),
}));
import { copyToClipboard } from "@/lib/clipboard";

import { resetPresetsIntent, takePresetsIntent } from "@/lib/agent-presets-intent";
import { SETTINGS_PLACES, serializeSettingsAddress } from "@/lib/settings-address";
import { resetAgentPresetCache } from "@/lib/agent-presets";

// The Settings preset entries exist only while gig lists presets; the list is
// the machine preset read the palette shares with the sidebar cards.
const GIG_INSTALLED = {
  installed: true as const,
  presets: [{ name: "claude", source: "shipped", description: "All on Claude", default: true }],
  machine_default: "claude",
  roles: [],
  clis: [],
};
const SETTINGS_PRESET_IDS = [
  "settings-agent-preset",
  "settings-agent-presets",
  "settings-new-agent-preset",
  "settings-edit-agent-preset",
  "settings-duplicate-agent-preset",
  "settings-rename-agent-preset",
  "settings-delete-agent-preset",
  "settings-refresh-agent-models",
];

vi.mock("@/lib/help-topics", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/help-topics")>();
  return { ...actual, openHelpTopic: vi.fn() };
});
const mockOpenHelpTopic = vi.mocked(openHelpTopic);
const mockGetCron = vi.mocked(getCron);
const mockMuteCron = vi.mocked(muteCron);
const mockDeleteCron = vi.mocked(deleteCron);

let captured: PaletteAction[] = [];
// Dialog-state probe so entry bodies can be asserted against the context.
let dialogState: { isOpen: boolean; activeTab: string } = { isOpen: false, activeTab: "general" };

let sheetRequest: ReturnType<typeof useNewSheet>["newSheetRequest"] = null;

function Probe() {
  const actions = useGlobalPaletteActions();
  captured = actions;
  sheetRequest = useNewSheet().newSheetRequest;
  const { isOpen, activeTab } = useSettingsDialog();
  dialogState = { isOpen, activeTab };
  return <CommandPalette actions={actions} />;
}

function renderHook(control?: ReactNode, servers: { name: string; sessionCount: number }[] = []) {
  render(
    <ToastProvider>
      <ChromeProvider>
        <TestSettingsDialogProvider onSearchChange={(search) => { mockSearch = search; }}>
          <NewSheetProvider>
            <StandaloneSessionContextProvider value={{ servers }}>
              <Probe />
              {control}
            </StandaloneSessionContextProvider>
          </NewSheetProvider>
        </TestSettingsDialogProvider>
      </ChromeProvider>
    </ToastProvider>,
  );
}

function openPalette() {
  fireEvent.keyDown(document, { key: "k", code: "KeyK", metaKey: true });
}

function ids(): string[] {
  return captured.map((a) => a.id);
}

describe("useGlobalPaletteActions — create-server", () => {
  it("registers Workspace: Create globally (Host and Board have no AppShell) and opens WorkspaceLauncherOverlay on desktop", () => {
    mockMatches = [{ params: {} }];
    sheetRequest = null;
    const launcherSpy = vi.fn();
    const unsub = subscribeWorkspaceLauncher(launcherSpy);
    try {
      renderHook();
      const entry = captured.find((a) => a.id === "create-server");
      expect(entry).toBeDefined();
      expect(entry!.label).toBe("Workspace: Create");
      act(() => entry!.onSelect());
      expect(launcherSpy).toHaveBeenCalledTimes(1);
      expect(sheetRequest).toBeNull();
    } finally {
      unsub();
    }
  });
});

describe("useGlobalPaletteActions", () => {
  beforeEach(() => {
    mockMatches = [{ params: {} }];
    mockNavigate.mockReset();
    mockBack.mockReset();
    mockForward.mockReset();
    mockSearch = {};
    captured = [];
    localStorage.clear();
    resetAgentPresetCache();
    vi.mocked(getGigPresets).mockReset().mockResolvedValue(GIG_INSTALLED);
    vi.mocked(getHopRepos).mockReset().mockResolvedValue({ status: "missing", repos: [] });
    vi.mocked(scanHopRepos).mockReset().mockResolvedValue({ status: "ready", repos: [] });
    vi.mocked(cloneHopWorkspace).mockReset().mockResolvedValue({ ok: true, group: "planner", windowId: "@0" });
    vi.mocked(createServer).mockReset().mockResolvedValue({ ok: true, windowId: "@0" });
  });
  afterEach(() => {
    cleanup();
    localStorage.clear();
    vi.unstubAllGlobals();
  });

  it("builds the global groups in the canonical relative order (nav → font → refresh → help → shortcuts → settings)", async () => {
    renderHook();
    await waitFor(() => expect(ids()).toContain("settings-agent-presets"));
    const order = ids();
    const expectInOrder = [
      "go-back",
      "go-forward",
      "go-host",
      "terminal-font-increase",
      "terminal-font-decrease",
      "terminal-font-reset",
      "refresh-page",
      "help-documentation",
      "shortcuts-overlay",
      "help-topic-status-dot",
      "help-topic-cron-schedule-kinds",
      "help-topic-boards",
      "help-topic-notifications",
      "help-topic-gui",
      "help-topic-merge-topologies",
      "help-topic-fkf",
      "help-topic-shll-standards",
      "whats-new",
      "settings-open",
      "settings-appearance",
      "settings-agents",
      "settings-agent-preset",
      "settings-agent-presets",
      "settings-new-agent-preset",
      "settings-edit-agent-preset",
      "settings-duplicate-agent-preset",
      "settings-rename-agent-preset",
      "settings-delete-agent-preset",
      "settings-refresh-agent-models",
      "settings-all",
    ];
    expect(order.slice(0, expectInOrder.length)).toEqual(expectInOrder);
  });

  it("offers Go: Workspace only on a terminal route (window param present)", () => {
    mockMatches = [{ params: { server: "alpha" } }, { params: { server: "alpha", window: "@1" } }];
    renderHook();
    expect(ids()).toContain("go-tmux-server");

    cleanup();
    mockMatches = [{ params: { name: "main" } }];
    renderHook();
    expect(ids()).not.toContain("go-tmux-server");
    expect(ids()).toContain("go-host");
  });

  it("nav entries drive router history / navigation", () => {
    renderHook();
    const byId = new Map(captured.map((a) => [a.id, a]));
    byId.get("go-back")?.onSelect();
    expect(mockBack).toHaveBeenCalledOnce();
    byId.get("go-forward")?.onSelect();
    expect(mockForward).toHaveBeenCalledOnce();
    byId.get("go-host")?.onSelect();
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/" });
  });

  it("the shortcuts-overlay entry toggles the dialog's Shortcuts tab (260818-bncw three-state rule)", () => {
    renderHook();
    const fire = () => captured.find((a) => a.id === "shortcuts-overlay")?.onSelect();
    // Closed → open on Shortcuts.
    act(() => fire());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "shortcuts" });
    // Open on Shortcuts → close.
    act(() => fire());
    expect(dialogState.isOpen).toBe(false);
    // Open on ANOTHER tab → switch to Shortcuts, no close.
    act(() => captured.find((a) => a.id === "settings-appearance")?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "appearance" });
    act(() => fire());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "shortcuts" });
  });

  it("Settings: Open is a pure opener — re-fire while open never closes and never yanks the tab", () => {
    renderHook();
    const open = () => captured.find((a) => a.id === "settings-open")?.onSelect();
    act(() => open());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "general" });
    // Re-fire while open on Shortcuts: no close, no tab reset.
    act(() => captured.find((a) => a.id === "shortcuts-overlay")?.onSelect());
    expect(dialogState.activeTab).toBe("shortcuts");
    act(() => open());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "shortcuts" });
  });

  it("Settings: Appearance deep-links the Appearance tab (id settings-appearance)", () => {
    renderHook();
    const entry = captured.find((a) => a.id === "settings-appearance");
    expect(entry?.label).toBe("Settings: Appearance");
    act(() => entry?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "appearance" });
  });

  it("Settings: Agents deep-links the Agents tab (id settings-agents)", () => {
    renderHook();
    const entry = captured.find((a) => a.id === "settings-agents");
    expect(entry?.label).toBe("Settings: Agents");
    act(() => entry?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "agents" });
  });

  it.each([
    ["gig is not installed", { installed: false as const }],
    ["the gig read fails", new Error("offline")],
  ])("hides every Settings preset entry (but keeps Settings: Agents) when %s", async (_name, outcome) => {
    if (outcome instanceof Error) vi.mocked(getGigPresets).mockReset().mockRejectedValue(outcome);
    else vi.mocked(getGigPresets).mockReset().mockResolvedValue(outcome);
    renderHook();
    await waitFor(() => expect(getGigPresets).toHaveBeenCalled());
    await act(async () => {});
    expect(ids()).toContain("settings-agents");
    for (const id of SETTINGS_PRESET_IDS) expect(ids()).not.toContain(id);
  });

  it("Settings: Agent preset… opens the machine-default address", async () => {
    renderHook();
    await waitFor(() => expect(ids()).toContain("settings-agent-preset"));
    const entry = captured.find((a) => a.id === "settings-agent-preset");
    expect(entry?.label).toBe("Settings: Agent preset…");
    act(() => entry?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "agents" });
    expect(mockSearch).toEqual({ settings: "agents/default" });
  });

  it("the Presets entries open the Agents tab and record what the section should open", async () => {
    resetPresetsIntent();
    renderHook();
    await waitFor(() => expect(ids()).toContain("settings-agent-presets"));
    const entry = (id: string) => captured.find((a) => a.id === id);
    expect(entry("settings-agent-presets")?.label).toBe("Settings: Agent presets");
    act(() => entry("settings-agent-presets")?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "agents" });
    expect(takePresetsIntent()).toBeNull();
    expect(mockSearch).toEqual({ settings: "agents/presets" });

    expect(entry("settings-new-agent-preset")?.label).toBe("Settings: New agent preset…");
    act(() => entry("settings-new-agent-preset")?.onSelect());
    expect(takePresetsIntent()).toBeNull();
    expect(mockSearch).toEqual({ settings: "agents/presets/new" });
  });

  it("Settings: All deep-links the All settings tab (id settings-all)", () => {
    renderHook();
    const entry = captured.find((a) => a.id === "settings-all");
    expect(entry?.label).toBe("Settings: All");
    act(() => entry?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "all" });
  });

  it.each([
    ["settings-open", SETTINGS_PLACES.general],
    ["settings-appearance", SETTINGS_PLACES.appearance],
    ["settings-agents", SETTINGS_PLACES.agents],
    ["shortcuts-overlay", SETTINGS_PLACES.shortcuts],
    ["settings-all", SETTINGS_PLACES.all],
    ["settings-agent-preset", SETTINGS_PLACES.agentDefault],
    ["settings-agent-presets", SETTINGS_PLACES.agentPresets],
    ["settings-new-agent-preset", SETTINGS_PLACES.newAgentPreset],
    ["settings-theme", SETTINGS_PLACES.theme],
    ["settings-host-color", SETTINGS_PLACES.hostColor],
    ["settings-zoom", SETTINGS_PLACES.zoom],
    ["settings-terminal-font", SETTINGS_PLACES.terminalFont],
    ["settings-autostart", SETTINGS_PLACES.autostart],
    ["settings-ssh-host", SETTINGS_PLACES.sshHost],
    ["openai-mcp-settings", SETTINGS_PLACES.openaiMcp],
  ])("%s emits the search value for its Settings destination", async (id, address) => {
    renderHook();
    await waitFor(() => expect(ids()).toContain(id));
    act(() => captured.find((entry) => entry.id === id)?.onSelect());
    expect(mockSearch).toEqual({ settings: serializeSettingsAddress(address) });
  });

  it("Set SSH host closes the Open menu and matches its palette destination", () => {
    renderHook(
      <OpenButton
        targets={[{ kind: "deeplink", id: "deeplink:vscode", label: "VS Code", url: "vscode://vscode-remote/ssh-remote+devbox/project" }]}
        server="runkit"
        path="/project"
        sshHost=""
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Open in app" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Set SSH host" }));
    expect(screen.queryByRole("menu", { name: "Open in app" })).not.toBeInTheDocument();
    const visibleDestination = mockSearch;
    expect(visibleDestination).toEqual({ settings: serializeSettingsAddress(SETTINGS_PLACES.sshHost) });

    mockSearch = {};
    openPalette();
    fireEvent.change(screen.getByRole("combobox"), { target: { value: "Settings: SSH host" } });
    fireEvent.click(screen.getByRole("option", { name: "Settings: SSH host" }));
    expect(mockSearch).toEqual(visibleDestination);
  });

  it.each([
    ["a browser", undefined],
    ["a shell without prefs", { version: "1", platform: "linux" }],
  ])("omits Strip appearance in %s", (_label, bridge) => {
    vi.stubGlobal("runkitShell", bridge);
    renderHook();
    expect(ids()).not.toContain("settings-strip");
  });

  it("registers one Help: <topic> action per registry entry, each opening through openHelpTopic", () => {
    renderHook();
    const byId = new Map(captured.map((a) => [a.id, a]));
    const topicActions = HELP_TOPICS.map((t) => byId.get(`help-topic-${t.id}`));
    expect(topicActions.map((a) => a?.label)).toEqual(HELP_TOPICS.map((t) => `Help: ${t.label}`));
    // No chord is bound to any topic — the palette is their keyboard path.
    for (const a of topicActions) expect(a?.shortcut).toBeUndefined();
    byId.get("help-topic-fkf")?.onSelect();
    const fkf = HELP_TOPICS.find((t) => t.id === "fkf");
    expect(mockOpenHelpTopic).toHaveBeenCalledExactlyOnceWith(fkf);
  });

  it("renders the global entries through the palette (id/label identity)", () => {
    renderHook();
    openPalette();
    expect(screen.getByText("Go: Back")).toBeInTheDocument();
    expect(screen.getByText("Increase terminal font")).toBeInTheDocument();
    expect(screen.getByText("View: Refresh Page")).toBeInTheDocument();
    expect(screen.getByText("Help: Documentation")).toBeInTheDocument();
    expect(screen.getByText("Help: Keyboard Shortcuts")).toBeInTheDocument();
    expect(screen.getByText("Settings: Open")).toBeInTheDocument();
    expect(screen.getByText("Settings: Appearance")).toBeInTheDocument();
  });

  it("registers both Easter-egg entries on every route; selecting fires the store with force", () => {
    const fire = vi.spyOn(screenBreakStore, "fire");
    renderHook();
    const byId = new Map(captured.map((a) => [a.id, a]));
    expect(byId.get("easter-egg-smash")?.label).toBe("Easter egg: Smash");
    expect(byId.get("easter-egg-peek")?.label).toBe("Easter egg: Peek");
    // No chord — the palette is the chord.
    expect(byId.get("easter-egg-smash")?.shortcut).toBeUndefined();
    expect(byId.get("easter-egg-peek")?.shortcut).toBeUndefined();
    act(() => byId.get("easter-egg-smash")?.onSelect());
    expect(fire).toHaveBeenCalledExactlyOnceWith("smash", { force: true });
    act(() => byId.get("easter-egg-peek")?.onSelect());
    expect(fire).toHaveBeenLastCalledWith("peek", { force: true });
    fire.mockRestore();
    screenBreakStore._resetForTests();
  });

  it("wires the ChatGPT connector rows to the settings POST and the restart route", async () => {
    const off = { enabled: false, tunnelIdSet: true, keySet: true, state: "off" as const, detail: "" };
    const { unmount } = render(
      <ToastProvider>
        <ChromeProvider>
          <TestSettingsDialogProvider>
            <NewSheetProvider>
              <StandaloneSessionContextProvider value={{}} openAIMCP={off}>
                <Probe />
              </StandaloneSessionContextProvider>
            </NewSheetProvider>
          </TestSettingsDialogProvider>
        </ChromeProvider>
      </ToastProvider>,
    );
    const turnOn = captured.find((a) => a.id === "openai-mcp-turn-on");
    expect(turnOn?.label).toBe("ChatGPT connector: Turn on");
    act(() => turnOn?.onSelect());
    await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ "openai_mcp.enabled": true }));
    unmount();

    const ready = { ...off, enabled: true, state: "ready" as const };
    render(
      <ToastProvider>
        <ChromeProvider>
          <TestSettingsDialogProvider>
            <NewSheetProvider>
              <StandaloneSessionContextProvider value={{}} openAIMCP={ready}>
                <Probe />
              </StandaloneSessionContextProvider>
            </NewSheetProvider>
          </TestSettingsDialogProvider>
        </ChromeProvider>
      </ToastProvider>,
    );
    const restart = captured.find((a) => a.id === "openai-mcp-restart");
    act(() => restart?.onSelect());
    await waitFor(() => expect(restartOpenAIMCP).toHaveBeenCalledTimes(1));
    const turnOff = captured.find((a) => a.id === "openai-mcp-turn-off");
    act(() => turnOff?.onSelect());
    await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ "openai_mcp.enabled": false }));
  });

  it("lists only OpenAI MCP: Settings before the first status event", () => {
    renderHook();
    expect(ids().filter((id) => id.startsWith("openai-mcp-"))).toEqual(["openai-mcp-settings"]);
  });

  it("registers Copy: MCP Endpoint on every route, copying the page origin + /mcp", async () => {
    renderHook();
    const entry = captured.find((a) => a.id === "copy-mcp-endpoint");
    expect(entry?.label).toBe("Copy: MCP Endpoint");
    act(() => entry?.onSelect());
    await waitFor(() =>
      expect(copyToClipboard).toHaveBeenCalledExactlyOnceWith(`${window.location.origin}/mcp`),
    );
  });

  it("registers the three Panel: Toggle actions plus Work: Toggle workspace filter", () => {
    renderHook();
    const byId = new Map(captured.map((a) => [a.id, a]));
    expect(byId.get("panel-toggle-boards")?.label).toBe("Panel: Toggle Boards");
    expect(byId.get("work-toggle-filter")?.label).toBe("Work: Toggle workspace filter");
    expect(byId.get("panel-toggle-server")).toBeUndefined();
    expect(byId.get("panel-toggle-pane")?.label).toBe("Panel: Toggle Pane");
    expect(byId.get("panel-toggle-host")?.label).toBe("Panel: Toggle Host");
    expect(byId.get("panel-toggle-clock")).toBeUndefined();

    // Defaults: boards/filter on, pane/host off.
    act(() => byId.get("panel-toggle-pane")?.onSelect());
    expect(localStorage.getItem("hexokit-sidebar-section-pane")).toBe("true");
    expect(localStorage.getItem("hexokit-sidebar-section-host")).toBeNull();

    act(() => byId.get("panel-toggle-boards")?.onSelect());
    expect(localStorage.getItem("hexokit-sidebar-section-boards")).toBe("false");

    act(() => byId.get("work-toggle-filter")?.onSelect());
    expect(localStorage.getItem("hexokit-panel-server")).toBe("false");
  });

  it("Sidebar: Toggle flips the persisted visibility; Sidebar: Focus is the show+focus arm", () => {
    // jsdom ships no rAF without pretendToBeVisual — run the deferred focus
    // synchronously (the logo-spinner/terminal-client stub precedent).
    vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
      cb(0);
      return 0;
    });
    renderHook();
    const fire = (id: string) => captured.find((a) => a.id === id)?.onSelect();
    const byId = new Map(captured.map((a) => [a.id, a]));
    expect(byId.get("sidebar-toggle")?.label).toBe("Sidebar: Toggle");
    expect(byId.get("sidebar-focus")?.label).toBe("Sidebar: Focus");
    // The id = actionId join decorates Toggle with the effective sidebar
    // chord; Focus (id ≠ actionId) carries no hint.
    expect(byId.get("sidebar-toggle")?.shortcut).toBeTruthy();
    expect(byId.get("sidebar-focus")?.shortcut).toBeUndefined();

    // Toggle flips the persisted boolean both ways (jsdom default: open).
    act(() => fire("sidebar-toggle"));
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("false");
    act(() => fire("sidebar-toggle"));
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("true");

    // Focus on a visible sidebar routes through the registered row focuser
    // without touching visibility.
    const focus = vi.fn(() => true);
    const unregister = registerSidebarRowFocuser(focus);
    act(() => fire("sidebar-focus"));
    expect(focus).toHaveBeenCalledOnce();
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("true");

    // Focus on a hidden sidebar opens it first, then focuses on the deferred
    // frame (the focuser registers on the sidebar's mount).
    focus.mockClear();
    act(() => fire("sidebar-toggle")); // hide
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("false");
    act(() => fire("sidebar-focus"));
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("true");
    expect(focus).toHaveBeenCalledOnce();
    unregister();
  });
});

describe("useGlobalPaletteActions — Host strip actions", () => {
  afterEach(() => {
    delete window.runkitShell;
  });

  it("registers no host-menu-open or host-strip-focus entry in a plain browser (bridge absent → empty list)", () => {
    renderHook();
    expect(ids()).not.toContain("host-menu-open");
    expect(ids()).not.toContain("host-strip-focus");
    expect(ids()).toContain("host-change-color");
    expect(ids()).toContain("host-edit");
    expect(ids()).toContain("host-remove");
  });

  it("registers Host: Switcher when the bridge lists hosts, dispatching the open-event seam", async () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: vi.fn(() =>
          Promise.resolve({
            ok: true,
            servers: [{ id: "a", name: "studio", url: "http://a:3000", active: true }],
          }),
        ),
        switch: vi.fn(() => Promise.resolve({ ok: true })),
      },
    };
    renderHook();
    await waitFor(() => {
      expect(ids()).toContain("host-menu-open");
    });
    const entry = captured.find((a) => a.id === "host-menu-open");
    expect(entry?.label).toBe("Host: Switcher");
    const seen = vi.fn();
    document.addEventListener(HOST_MENU_OPEN_EVENT, seen);
    act(() => entry?.onSelect());
    expect(seen).toHaveBeenCalledOnce();
    document.removeEventListener(HOST_MENU_OPEN_EVENT, seen);
  });

  it("registers Host: Focus Squares beside it, dispatching the focus-event seam", async () => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: {
        list: vi.fn(() =>
          Promise.resolve({
            ok: true,
            servers: [{ id: "a", name: "studio", url: "http://a:3000", active: true }],
          }),
        ),
        switch: vi.fn(() => Promise.resolve({ ok: true })),
      },
    };
    renderHook();
    await waitFor(() => {
      expect(ids()).toContain("host-strip-focus");
    });
    const entry = captured.find((a) => a.id === "host-strip-focus");
    expect(entry?.label).toBe("Host: Focus Squares");
    const seen = vi.fn();
    document.addEventListener(HOST_STRIP_FOCUS_EVENT, seen);
    act(() => entry?.onSelect());
    expect(seen).toHaveBeenCalledOnce();
    document.removeEventListener(HOST_STRIP_FOCUS_EVENT, seen);
  });

  it("routes Host: Change Color… to Appearance → Host color and Host: Edit… / Remove… to Settings → Hosts", () => {
    renderHook();
    const colorEntry = captured.find((action) => action.id === "host-change-color");
    expect(colorEntry?.label).toBe("Host: Change Color…");
    act(() => colorEntry?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "appearance" });

    for (const [id, label] of [
      ["host-edit", "Host: Edit…"],
      ["host-remove", "Host: Remove…"],
    ] as const) {
      const entry = captured.find((action) => action.id === id);
      expect(entry?.label).toBe(label);
      act(() => entry?.onSelect());
      expect(dialogState).toEqual({ isOpen: true, activeTab: "hosts" });
    }
  });

  const shellWith = (
    servers: { id: string; name: string; current?: boolean }[],
    list = vi.fn(() =>
      Promise.resolve({
        ok: true,
        servers: servers.map((s) => ({ ...s, url: `http://${s.id}:3000`, active: !!s.current })),
      }),
    ),
    sw = vi.fn(() => Promise.resolve({ ok: true })),
  ) => {
    window.runkitShell = {
      version: "1.2.3",
      platform: "darwin",
      servers: { list, switch: sw },
    };
    return { list, sw };
  };

  it("registers no Host: Previous/Next with a single shell host", async () => {
    shellWith([{ id: "a", name: "studio", current: true }]);
    renderHook();
    await waitFor(() => expect(ids()).toContain("host-strip-focus"));
    expect(ids()).not.toContain("shell-host-prev");
    expect(ids()).not.toContain("shell-host-next");
  });

  it("Host: Next re-lists at select time and switches to the fresh neighbour", async () => {
    const mount = [
      { id: "a", name: "studio", current: true },
      { id: "b", name: "lab" },
      { id: "c", name: "box" },
    ];
    const { list, sw } = shellWith(mount);
    renderHook();
    await waitFor(() => expect(ids()).toContain("shell-host-next"));
    expect(captured.find((a) => a.id === "shell-host-next")?.shortcut).toBe("Alt+PgDn");
    // The squares were reordered after mount: c now precedes b.
    list.mockImplementation(() =>
      Promise.resolve({
        ok: true,
        servers: [mount[0], mount[2], mount[1]].map((s) => ({
          ...s,
          url: `http://${s.id}:3000`,
          active: !!s.current,
        })),
      }),
    );
    act(() => captured.find((a) => a.id === "shell-host-next")?.onSelect());
    await waitFor(() => expect(sw).toHaveBeenCalledWith("c"));
  });

  it("Host: Previous wraps from the first host to the last", async () => {
    const { sw } = shellWith([
      { id: "a", name: "studio", current: true },
      { id: "b", name: "lab" },
    ]);
    renderHook();
    await waitFor(() => expect(ids()).toContain("shell-host-prev"));
    act(() => captured.find((a) => a.id === "shell-host-prev")?.onSelect());
    await waitFor(() => expect(sw).toHaveBeenCalledWith("b"));
  });

  it("toasts 'Host switch failed' when the cycle switch is refused", async () => {
    shellWith(
      [
        { id: "a", name: "studio", current: true },
        { id: "b", name: "lab" },
      ],
      undefined,
      vi.fn(() => Promise.resolve({ ok: false })),
    );
    renderHook();
    await waitFor(() => expect(ids()).toContain("shell-host-next"));
    act(() => captured.find((a) => a.id === "shell-host-next")?.onSelect());
    expect(await screen.findByText("Host switch failed")).toBeInTheDocument();
  });
});

describe("useGlobalPaletteActions — Cron entry actions (wuiu R14)", () => {
  const CRON_ENTRIES = [
    {
      id: "a1b2",
      name: "watch-main",
      schedule: { kind: "every", interval: "5m" },
      target: { kind: "role", role: "operator" },
      payload: "tick",
      lastFired: 0,
    },
    {
      id: "c3d4",
      schedule: { kind: "cron", expr: "0 0 * * *" },
      target: { kind: "session", session: "main" },
      payload: "nightly",
      lastFired: 0,
    },
  ];

  beforeEach(() => {
    mockMatches = [{ params: { server: "alpha" } }];
    mockGetCron.mockReset().mockResolvedValue({ entries: CRON_ENTRIES, deliveries: [] });
    mockMuteCron.mockClear();
    mockDeleteCron.mockClear();
  });

  // The actions register disabled before the fetch resolves and re-register
  // enabled once the entries land, so waiting for the fetch CALL alone races
  // the re-render — wait for the populated option list instead.
  const entriesLoaded = () =>
    waitFor(() =>
      expect(captured.find((a) => a.id === "cron-mute-entry")?.optionPicker?.options).toHaveLength(
        CRON_ENTRIES.length,
      ),
    );

  it("registers Cron: mute…/Cron: delete… with the server's entries as single-select options", async () => {
    renderHook();
    await waitFor(() => expect(mockGetCron).toHaveBeenCalledWith("alpha"));
    await entriesLoaded();
    const byId = new Map(captured.map((a) => [a.id, a]));
    const mute = byId.get("cron-mute-entry");
    const del = byId.get("cron-delete-entry");
    expect(mute?.label).toBe("Cron: mute…");
    expect(del?.label).toBe("Cron: delete…");
    expect(mute?.disabled).toBe(false);
    expect(mute?.optionPicker?.options).toEqual([
      { key: "a1b2", label: "watch-main" },
      { key: "c3d4", label: "c3d4" }, // nameless entry falls back to its id
    ]);
  });

  it("Cron: mute… applies the mute POST for the first selected key", async () => {
    renderHook();
    await entriesLoaded();
    const mute = captured.find((a) => a.id === "cron-mute-entry");
    await act(async () => mute?.optionPicker?.onApply(["a1b2"]));
    expect(mockMuteCron).toHaveBeenCalledWith("alpha", "a1b2", true);
  });

  it("Cron: delete… applies the delete POST and drops the entry from the option list", async () => {
    renderHook();
    await entriesLoaded();
    const del = captured.find((a) => a.id === "cron-delete-entry");
    await act(async () => del?.optionPicker?.onApply(["c3d4"]));
    expect(mockDeleteCron).toHaveBeenCalledWith("alpha", "c3d4");
    const after = captured.find((a) => a.id === "cron-delete-entry");
    expect(after?.optionPicker?.options).toEqual([{ key: "a1b2", label: "watch-main" }]);
  });

  it("both actions render disabled (never hidden) when the server has zero entries", async () => {
    mockGetCron.mockResolvedValue({ entries: [], deliveries: [] });
    renderHook();
    await waitFor(() => expect(mockGetCron).toHaveBeenCalled());
    const byId = new Map(captured.map((a) => [a.id, a]));
    expect(byId.get("cron-mute-entry")?.disabled).toBe(true);
    expect(byId.get("cron-delete-entry")?.disabled).toBe(true);
  });

  it("no fetch and disabled actions on a route without a server param (host/board)", async () => {
    mockMatches = [{ params: {} }];
    renderHook();
    await act(async () => {});
    expect(mockGetCron).not.toHaveBeenCalled();
    const byId = new Map(captured.map((a) => [a.id, a]));
    expect(byId.get("cron-mute-entry")?.disabled).toBe(true);
  });
});

describe("useGlobalPaletteActions — operator page entries", () => {
  // The two gates under test: `Operator: Start operator` is listed iff the
  // resolved server has NO operator window (both form factors); `Operator:
  // Open Operators board` is listed iff the desktop machine is open AND a target
  // resolves (the pin entry's gating precedent).
  const mockStartOperator = vi.mocked(startOperator);
  let releaseDrawerTarget: (() => void) | undefined;

  function win(overrides: Partial<WindowInfo>): WindowInfo {
    return {
      windowId: "@1",
      index: 0,
      name: "win",
      worktreePath: "/tmp",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      ...overrides,
    };
  }

  const NO_OPERATOR: ProjectSession[] = [{ name: "main", windows: [win({ windowId: "@1" })] }];
  const WITH_OPERATOR: ProjectSession[] = [
    { name: "main", windows: [win({ windowId: "@1" })] },
    { name: "_rk-operator", hidden: true, windows: [win({ windowId: "@9", name: "operator", role: "operator" })] },
  ];

  function renderWithSessions(
    sessionsByServer: Map<string, ProjectSession[]>,
    matches?: Array<{ params: Record<string, string> }>,
  ) {
    mockMatches = matches ?? [{ params: { server: "srv1" } }];
    render(
      <ToastProvider>
        <ChromeProvider>
          <TestSettingsDialogProvider>
            <NewSheetProvider>
            <StandaloneSessionContextProvider
              value={{
                servers: [{ name: "srv1", sessionCount: 1 }],
                serversLoaded: true,
                sessionsByServer,
              }}
            >
              <Probe />
            </StandaloneSessionContextProvider>
            </NewSheetProvider>
          </TestSettingsDialogProvider>
        </ChromeProvider>
      </ToastProvider>,
    );
  }

  beforeEach(() => {
    mockMatches = [{ params: {} }];
    mockNavigate.mockReset();
    mockStartOperator.mockReset();
    captured = [];
    localStorage.clear();
    setQuakeMachineState("rest");
  });
  afterEach(() => {
    cleanup();
    localStorage.clear();
    vi.unstubAllGlobals();
    releaseDrawerTarget?.();
    releaseDrawerTarget = undefined;
    setQuakeMachineState("rest");
  });

  it("lists Operator: Start operator iff the resolved server has no operator window", () => {
    renderWithSessions(new Map([["srv1", NO_OPERATOR]]));
    expect(ids()).toContain("operator-start");

    cleanup();
    renderWithSessions(new Map([["srv1", WITH_OPERATOR]]));
    expect(ids()).not.toContain("operator-start");
  });

  it("Start operator onSelect posts and navigates to the new operator window's route", async () => {
    mockStartOperator.mockResolvedValue({ windowId: "@7", server: "srv1" });
    renderWithSessions(new Map([["srv1", NO_OPERATOR]]));

    act(() => captured.find((a) => a.id === "operator-start")?.onSelect());

    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledWith({
        to: "/$server/$window",
        params: { server: "srv1", window: "@7" },
      }),
    );
    expect(mockStartOperator).toHaveBeenCalledWith("srv1", undefined);
  });

  it("Start operator on a same-server terminal route posts the viewed window", async () => {
    mockStartOperator.mockResolvedValue({ windowId: "@7", server: "srv1" });
    renderWithSessions(new Map([["srv1", NO_OPERATOR]]), [{ params: { server: "srv1", window: "@1" } }]);

    act(() => captured.find((a) => a.id === "operator-start")?.onSelect());

    await waitFor(() => expect(mockStartOperator).toHaveBeenCalledWith("srv1", "@1"));
  });

  it("lists Operator: Open Operators board only while the machine is open with a resolved target, after the pin entry", () => {
    renderWithSessions(new Map([["srv1", WITH_OPERATOR]]));
    // Machine at rest → neither pin nor open-as-tab is listed.
    expect(ids()).not.toContain("quake-terminal-open-as-tab");
    expect(ids()).not.toContain("quake-terminal-pin");

    cleanup();
    setQuakeMachineState("open");
    releaseDrawerTarget = registerQuakeDrawerTarget({ server: "srv1", windowId: "@9" });
    renderWithSessions(new Map([["srv1", WITH_OPERATOR]]));
    const order = ids();
    expect(order).toContain("quake-terminal-open-as-tab");
    expect(order.indexOf("quake-terminal-open-as-tab")).toBeGreaterThan(
      order.indexOf("quake-terminal-pin"),
    );

    // Open machine but no operator → no target → absent.
    cleanup();
    releaseDrawerTarget();
    renderWithSessions(new Map([["srv1", WITH_OPERATOR]]));
    expect(ids()).not.toContain("quake-terminal-open-as-tab");
  });

  it("offers the drawer's board handoff when its operator belongs to a different workspace", () => {
    setQuakeMachineState("open");
    releaseDrawerTarget = registerQuakeDrawerTarget({ server: "other", windowId: "@7" });
    renderWithSessions(new Map([["srv1", NO_OPERATOR]]));

    const action = captured.find((a) => a.id === "quake-terminal-open-as-tab");
    expect(action?.label).toBe("Operator: Open Operators board");
    act(() => action?.onSelect());

    expect(mockNavigate).toHaveBeenCalledWith({ to: "/board/$name", params: { name: "operators" } });
  });

});

describe("useGlobalPaletteActions — workspace header entries", () => {
  const SERVERS = [
    { name: "alpha", sessionCount: 1 },
    { name: "beta", sessionCount: 1 },
  ];

  // The mounted Shell publishes whether the page can host a sidebar; these
  // tests stand in for it.
  beforeEach(() => {
    mockNavigate.mockClear();
    localStorage.setItem("hexokit-panel-sessions-scope", "all");
    setSidebarHostAvailable(true);
  });

  afterEach(() => {
    cleanup();
    localStorage.clear();
    setSidebarHostAvailable(false);
  });

  it("lists Workspace: Overview for every workspace and navigates to its overview", () => {
    mockMatches = [{ params: { server: "alpha" } }, { params: { server: "alpha", window: "@1" } }];
    renderHook(undefined, SERVERS);

    const beta = captured.find((a) => a.id === "overview-server-beta");
    expect(beta?.label).toBe("Workspace: Overview beta");
    act(() => beta?.onSelect());
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/$server", params: { server: "beta" } });
  });

  it("is a no-op when already on that workspace's overview", () => {
    mockMatches = [{ params: { server: "alpha" } }];
    renderHook(undefined, SERVERS);

    act(() => captured.find((a) => a.id === "overview-server-alpha")?.onSelect());
    expect(mockNavigate).not.toHaveBeenCalled();
  });

  it("is offered on the board route too", () => {
    mockMatches = [{ params: { name: "main" } }];
    renderHook(undefined, SERVERS);

    expect(ids()).toEqual(expect.arrayContaining(["overview-server-alpha", "overview-server-beta"]));
  });

  it("closes the mobile drawer when opening an overview", () => {
    stubMatchMedia((q) => q.includes("max-width") || q.includes("pointer: coarse"));
    localStorage.setItem("hexokit-sidebar-open", "true");
    mockMatches = [{ params: { server: "alpha" } }, { params: { server: "alpha", window: "@1" } }];
    renderHook(undefined, SERVERS);

    act(() => captured.find((a) => a.id === "overview-server-beta")?.onSelect());
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/$server", params: { server: "beta" } });
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("false");
    stubMatchMedia(() => false);
  });

  it("lists Fold/Unfold for every workspace in ALL scope and toggles through the sidebar registry", () => {
    mockMatches = [{ params: { server: "alpha" } }, { params: { server: "alpha", window: "@1" } }];
    const toggle = vi.fn();
    const unregister = registerServerSectionToggler(toggle);
    renderHook(undefined, SERVERS);

    const fold = captured.find((a) => a.id === "fold-server-beta");
    expect(fold?.label).toBe("Workspace: Fold/Unfold beta groups");
    act(() => fold?.onSelect());
    expect(toggle).toHaveBeenCalledWith("beta");
    unregister();
  });

  it("lists no Fold/Unfold on CUR scope, where the single group is force-open (workspace and board routes alike)", () => {
    localStorage.setItem("hexokit-panel-sessions-scope", "current");
    mockMatches = [{ params: { server: "alpha" } }, { params: { server: "alpha", window: "@1" } }];
    renderHook(undefined, SERVERS);

    expect(ids().filter((id) => id.startsWith("fold-server-"))).toEqual([]);
    expect(ids()).toContain("overview-server-alpha");

    cleanup();
    mockMatches = [{ params: { name: "main" } }];
    renderHook(undefined, SERVERS);

    expect(ids().filter((id) => id.startsWith("fold-server-"))).toEqual([]);
    expect(ids()).toContain("overview-server-alpha");
  });

  it("registers the Work: Show current/all workspaces toggle globally (including board routes)", () => {
    mockMatches = [{ params: { name: "main" } }];
    renderHook(undefined, SERVERS);

    const toggle = captured.find((a) => a.id === "sessions-scope-toggle");
    expect(toggle?.label).toBe("Work: Show current workspace only");
    act(() => toggle?.onSelect());
    expect(localStorage.getItem("hexokit-panel-sessions-scope")).toBe("current");
    expect(captured.find((a) => a.id === "sessions-scope-toggle")?.label).toBe(
      "Work: Show all workspaces",
    );
  });

  it("lists no Fold/Unfold when the page cannot host a sidebar (Host, not-found, zen), even with a route param", () => {
    setSidebarHostAvailable(false);
    mockMatches = [{ params: { server: "alpha" } }];
    renderHook(undefined, SERVERS);

    expect(ids().filter((id) => id.startsWith("fold-server-"))).toEqual([]);
    expect(ids()).toContain("overview-server-alpha");
  });

  it("adds and removes Fold/Unfold as the Shell's sidebar availability changes", () => {
    setSidebarHostAvailable(false);
    mockMatches = [{ params: { server: "alpha" } }];
    renderHook(undefined, SERVERS);
    expect(ids()).not.toContain("fold-server-beta");

    act(() => setSidebarHostAvailable(true));
    expect(ids()).toContain("fold-server-beta");

    act(() => setSidebarHostAvailable(false));
    expect(ids()).not.toContain("fold-server-beta");
  });

  it("opens a hidden sidebar on the board route, then toggles once it has mounted", () => {
    mockMatches = [{ params: { name: "main" } }];
    localStorage.setItem("hexokit-sidebar-open", "false");
    const rafs: FrameRequestCallback[] = [];
    const raf = vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
      rafs.push(cb);
      return rafs.length;
    });
    renderHook(undefined, SERVERS);

    act(() => captured.find((a) => a.id === "fold-server-beta")?.onSelect());
    expect(localStorage.getItem("hexokit-sidebar-open")).toBe("true");

    const toggle = vi.fn();
    const unregister = registerServerSectionToggler(toggle);
    rafs.forEach((cb) => cb(0));
    expect(toggle).toHaveBeenCalledWith("beta");
    unregister();
    raf.mockRestore();
  });
});

describe("useGlobalPaletteActions — App zoom actions", () => {
  afterEach(() => {
    delete window.runkitShell;
  });

  it("registers no app-zoom entry in a plain browser or on a shell without view.change", () => {
    renderHook();
    expect(ids()).not.toContain("app-zoom-in");
    window.runkitShell = { version: "1.2.3", platform: "darwin", view: { onZoomChanged: () => () => {} } };
    renderHook();
    expect(ids()).not.toContain("app-zoom-out");
  });

  it("registers App zoom in / out and Reset app zoom when the bridge steps the zoom", () => {
    const change = vi.fn((_step: string) => Promise.resolve({ ok: true }));
    window.runkitShell = { version: "1.2.3", platform: "darwin", view: { change } };
    renderHook();
    const labels = ["app-zoom-in", "app-zoom-out", "app-zoom-reset"].map(
      (id) => captured.find((a) => a.id === id)?.label,
    );
    expect(labels).toEqual(["App zoom in", "App zoom out", "Reset app zoom"]);
    act(() => captured.find((a) => a.id === "app-zoom-in")?.onSelect());
    act(() => captured.find((a) => a.id === "app-zoom-out")?.onSelect());
    act(() => captured.find((a) => a.id === "app-zoom-reset")?.onSelect());
    expect(change.mock.calls.map(([step]) => step)).toEqual(["in", "out", "reset"]);
  });
});

describe("useGlobalPaletteActions — Hosts settings & canonical URL copy", () => {
  afterEach(cleanup);

  it("always registers Settings: Hosts and omits Remote: Copy canonical URL when canonicalUrl is empty", () => {
    mockMatches = [{ params: {} }];
    renderHook();
    const hostsSettings = captured.find((a) => a.id === "settings-hosts");
    expect(hostsSettings?.label).toBe("Settings: Hosts");
    expect(captured.find((a) => a.id === "remote-copy-canonical-url")).toBeUndefined();

    act(() => hostsSettings?.onSelect());
    expect(dialogState).toEqual({ isOpen: true, activeTab: "hosts" });
  });

  it("registers Remote: Copy canonical URL when useTailscale() provides canonicalUrl and copies it", async () => {
    vi.mocked(copyToClipboard).mockClear();
    const ready = narrowTailscaleSignal({
      state: "ready",
      enabled: true,
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
    });
    render(
      <ToastProvider>
        <ChromeProvider>
          <TestSettingsDialogProvider>
            <NewSheetProvider>
              <StandaloneSessionContextProvider value={{}} tailscale={ready}>
                <Probe />
              </StandaloneSessionContextProvider>
            </NewSheetProvider>
          </TestSettingsDialogProvider>
        </ChromeProvider>
      </ToastProvider>,
    );

    const copyEntry = captured.find((a) => a.id === "remote-copy-canonical-url");
    expect(copyEntry?.label).toBe("Remote: Copy canonical URL");
    act(() => copyEntry?.onSelect());
    await waitFor(() =>
      expect(copyToClipboard).toHaveBeenCalledExactlyOnceWith("https://hk-loom2.tail1234.ts.net"),
    );
  });

  it("falls back to InstanceNameProvider's health canonicalUrl before event: tailscale arrives", async () => {
    vi.mocked(copyToClipboard).mockClear();
    render(
      <ToastProvider>
        <ChromeProvider>
          <InstanceNameValueProvider
            value={{
              hostname: "loom2",
              instanceName: null,
              displayName: "loom2",
              canonicalUrl: "https://loom2.tail1234.ts.net",
              setInstanceName: vi.fn(),
            }}
          >
            <TestSettingsDialogProvider>
              <NewSheetProvider>
                <StandaloneSessionContextProvider value={{}} tailscale={null}>
                  <Probe />
                </StandaloneSessionContextProvider>
              </NewSheetProvider>
            </TestSettingsDialogProvider>
          </InstanceNameValueProvider>
        </ChromeProvider>
      </ToastProvider>,
    );

    const copyEntry = captured.find((a) => a.id === "remote-copy-canonical-url");
    expect(copyEntry).toBeDefined();
    act(() => copyEntry?.onSelect());
    await waitFor(() =>
      expect(copyToClipboard).toHaveBeenCalledExactlyOnceWith("https://loom2.tail1234.ts.net"),
    );
  });

  it("drops Remote: Copy canonical URL when live event: tailscale clears canonicalUrl despite stale health canonicalUrl", () => {
    const cleared = narrowTailscaleSignal({
      state: "off",
      enabled: false,
      canonicalUrl: "",
    });
    const { rerender } = render(
      <ToastProvider>
        <ChromeProvider>
          <InstanceNameValueProvider
            value={{
              hostname: "loom2",
              instanceName: null,
              displayName: "loom2",
              canonicalUrl: "https://loom2.tail1234.ts.net",
              setInstanceName: vi.fn(),
            }}
          >
            <TestSettingsDialogProvider>
              <NewSheetProvider>
                <StandaloneSessionContextProvider value={{}} tailscale={null}>
                  <Probe />
                </StandaloneSessionContextProvider>
              </NewSheetProvider>
            </TestSettingsDialogProvider>
          </InstanceNameValueProvider>
        </ChromeProvider>
      </ToastProvider>,
    );

    expect(captured.find((a) => a.id === "remote-copy-canonical-url")).toBeDefined();

    rerender(
      <ToastProvider>
        <ChromeProvider>
          <InstanceNameValueProvider
            value={{
              hostname: "loom2",
              instanceName: null,
              displayName: "loom2",
              canonicalUrl: "https://loom2.tail1234.ts.net",
              setInstanceName: vi.fn(),
            }}
          >
            <TestSettingsDialogProvider>
              <NewSheetProvider>
                <StandaloneSessionContextProvider value={{}} tailscale={cleared}>
                  <Probe />
                </StandaloneSessionContextProvider>
              </NewSheetProvider>
            </TestSettingsDialogProvider>
          </InstanceNameValueProvider>
        </ChromeProvider>
      </ToastProvider>,
    );

    expect(captured.find((a) => a.id === "remote-copy-canonical-url")).toBeUndefined();
  });
});

describe("useGlobalPaletteActions — Workspace launcher & hop actions", () => {
  it("always registers Workspace: New Launcher and omits hop actions when hop is missing", async () => {
    vi.mocked(getHopRepos).mockResolvedValue({ status: "missing", repos: [] });
    const opened: unknown[] = [];
    const unsub = subscribeWorkspaceLauncher((opts) => opened.push(opts));
    try {
      renderHook();
      await waitFor(() => expect(ids()).toContain("workspace-launcher-open"));
      const launcherEntry = captured.find((a) => a.id === "workspace-launcher-open")!;
      expect(launcherEntry.label).toBe("Workspace: New Launcher");
      act(() => launcherEntry.onSelect());
      expect(opened).toEqual([undefined]);
      expect(ids()).not.toContain("hop-open-repo");
      expect(ids()).not.toContain("hop-scan-repos");
    } finally {
      unsub();
    }
  });

  it("registers Hop: Open Repo… and Hop: Scan Repos… when hop is ready, and launches C1 clone-workspace for uncloned repos", async () => {
    const readyPayload = {
      status: "ready" as const,
      repos: [
        { name: "hexokit", path: "/home/u/code/hexokit", url: "", group: "sahil87", cloned: true },
        { name: "planner", path: "/home/u/code/planner", url: "", group: "sahil87", cloned: false },
      ],
    };
    vi.mocked(getHopRepos).mockResolvedValue(readyPayload);
    vi.mocked(cloneHopWorkspace).mockResolvedValue({
      ok: true,
      group: "planner",
      windowId: "@0",
    });

    const opened: unknown[] = [];
    const unsub = subscribeWorkspaceLauncher((opts) => opened.push(opts));
    try {
      renderHook(undefined, [{ name: "hexokit", sessionCount: 1 }]);
      await waitFor(() => expect(ids()).toContain("hop-open-repo"));
      expect(ids()).toContain("hop-scan-repos");

      const openRepo = captured.find((a) => a.id === "hop-open-repo")!;
      const rows = await (openRepo.subList!.rows as () => Promise<PaletteAction[]>)();
      expect(rows.map((r) => r.label)).toEqual(["hexokit", "planner"]);

      act(() => rows[0].onSelect());
      await waitFor(() =>
        expect(createServer).toHaveBeenCalledWith("hexokit-2", "/home/u/code/hexokit"),
      );

      act(() => rows[1].onSelect());
      await waitFor(() =>
        expect(cloneHopWorkspace).toHaveBeenCalledWith({ server: "planner", name: "planner" }),
      );

      act(() => captured.find((a) => a.id === "hop-scan-repos")!.onSelect());
      expect(opened).toEqual([{ openDrawer: "scan" }]);
    } finally {
      unsub();
    }
  });

  it("Hop: Scan Repos… opens launcher on __setup with scan drawer when hop is unconfigured", async () => {
    vi.mocked(getHopRepos).mockResolvedValue({ status: "unconfigured", repos: [] });
    const opened: unknown[] = [];
    const unsub = subscribeWorkspaceLauncher((opts) => opened.push(opts));
    try {
      renderHook();
      await waitFor(() => expect(ids()).toContain("hop-scan-repos"));
      expect(ids()).not.toContain("hop-open-repo");
      act(() => captured.find((a) => a.id === "hop-scan-repos")!.onSelect());
      expect(opened).toEqual([{ initialRail: "__setup", openDrawer: "scan" }]);
    } finally {
      unsub();
    }
  });
});
