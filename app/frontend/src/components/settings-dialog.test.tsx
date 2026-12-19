import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, waitFor, fireEvent, within, act } from "@testing-library/react";
import { useEffect, useState, createContext, useRef } from "react";
import { ThemeProvider } from "@/contexts/theme-context";
import { ToastProvider } from "@/components/toast";
import { ChromeProvider } from "@/contexts/chrome-context";
import { InstanceAccentValueProvider, type InstanceAccent } from "@/contexts/instance-accent-context";
import { InstanceNameValueProvider, type InstanceName } from "@/contexts/instance-name-context";
import { useSettingsDialog } from "@/contexts/settings-dialog-context";
import { TestSettingsDialogProvider } from "@/test-utils/settings-dialog";
import { registrySettingAddress, type SettingsAddressInput } from "@/lib/settings-address";
import { commitTelemetryPreference } from "@/lib/palette/telemetry";
import { hostColorCell } from "@/lib/host-colors";
import { _resetForTests as resetOverlayPresence } from "@/lib/overlay-presence";
import { SettingsDialog } from "./settings-dialog";

// Mock the API client module so no real HTTP calls happen in tests. Includes
// the theme-context imports since the whole module is replaced.
vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    getThemePreference: vi.fn().mockRejectedValue(new Error("no API in test")),
    setThemePreference: vi.fn().mockResolvedValue(undefined),
    getSettingsEntries: vi.fn().mockResolvedValue([]),
    postSettings: vi.fn().mockResolvedValue(undefined),
    getRiffPresets: vi.fn().mockRejectedValue(new Error("no API in test")),
    getKeybindings: vi.fn().mockResolvedValue([]),
    getGigPresets: vi.fn().mockResolvedValue({ installed: false }),
    getFabConfig: vi.fn().mockResolvedValue({ installed: false }),
    postFabConfig: vi.fn().mockResolvedValue({ installed: false }),
    saveOpenAIMCPKey: vi.fn().mockResolvedValue({ keySet: false }),
    restartOpenAIMCP: vi.fn().mockResolvedValue({ ok: true }),
    getTailscaleStatus: vi.fn().mockResolvedValue({
      state: "off",
      enabled: false,
      desiredHostname: "hk-test-host",
      assignedHostname: "",
      hostnameSuffixed: false,
      fqdn: "",
      url: "",
      authUrl: "",
      lockCommand: "",
      account: "",
      tailnet: "",
      allowTailnetMembers: false,
      tagged: false,
      hostTailscaleServeUrl: "",
      canonicalUrl: "",
      error: "",
      hint: "",
      docsUrl: "",
    }),
    getHosts: vi.fn().mockResolvedValue({ self: { hostname: "test-host", os: "linux" }, hosts: [] }),
    checkHosts: vi.fn().mockResolvedValue({ results: [] }),
    getDaemonAutostart: vi.fn().mockResolvedValue({
      supported: true,
      summary: "off",
      status: { platform: "linux", registered: false, enabled: false, starts_at: "", stale: false },
    }),
    setDaemonAutostart: vi.fn().mockResolvedValue({
      supported: true,
      summary: "on (boot)",
      status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
    }),
  };
});
import { getFabConfig, getGigPresets, getSettingsEntries, postSettings, setDaemonAutostart, setThemePreference, getThemePreference, type SettingsEntry } from "@/api/client";

// The escape-hatch footer's copy button — assert the write, never the OS.
vi.mock("@/lib/clipboard", () => ({
  copyToClipboard: vi.fn().mockResolvedValue(true),
}));
import { copyToClipboard } from "@/lib/clipboard";

// The Shortcuts tab's plumbing reads the session context, the route params,
// and the merged palette list — mock all three seams light (no current
// server/route → no add flow, the tmux section's empty state). The quake terminal
// opacity row's store (lib/quake-terminal.ts) imports the raw SessionContext
// object + the route-server hook from the same module, so the mock must carry
// them (a real context object, absent provider = the tolerant-degrade path).
vi.mock("@/contexts/session-context", () => ({
  useSessionContext: () => ({ currentServer: null, sessionsByServer: new Map() }),
  SessionContext: createContext(null),
  useCurrentServerFromRoute: () => null,
  useOpenAIMCP: () => null,
  useTailscale: () => null,
  useHostsGen: () => 0,
}));
vi.mock("@tanstack/react-router", () => ({
  useMatches: (opts?: { select?: (m: unknown[]) => unknown }) =>
    opts?.select ? opts.select([]) : [],
}));
vi.mock("@/contexts/palette-actions-context", () => ({
  usePaletteActions: () => [],
}));

// Mock the open-context store so the commit→invalidate seam is observable
// without dragging the real store (and its fetches) into dialog tests.
vi.mock("@/hooks/use-open-targets", () => ({
  invalidateOpenContext: vi.fn(),
}));
import { invalidateOpenContext } from "@/hooks/use-open-targets";

// Drive the Notifications row deterministically (260724-6j1v): mock the push
// lib so each test picks the reported state without touching real
// serviceWorker / Notification (the retired top-bar bell test pattern).
const getPushState = vi.fn();
const enablePushSubscription = vi.fn();
const sendTestNotification = vi.fn();
vi.mock("@/lib/push", () => ({
  getPushState: (...a: unknown[]) => getPushState(...a),
  enablePushSubscription: (...a: unknown[]) => enablePushSubscription(...a),
  sendTestNotification: (...a: unknown[]) => sendTestNotification(...a),
}));

function mockMatchMedia() {
  vi.stubGlobal(
    "matchMedia",
    vi.fn().mockReturnValue({
      matches: false,
      media: "",
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      onchange: null,
      dispatchEvent: vi.fn(),
    }),
  );
}

const NULL_ACCENT: InstanceAccent = {
  color: null,
  isExplicit: false,
  stripeHex: null,
  washHex: null,
  titlebarHex: null,
  setColor: vi.fn(),
};

function makeInstanceName(overrides: Partial<InstanceName> = {}): InstanceName {
  return {
    hostname: "mac-mini",
    instanceName: null,
    displayName: "mac-mini",
    setInstanceName: vi.fn(),
    ...overrides,
  };
}

/** One GET /api/settings row for the entries-seam mock. */
function registryEntry(key: string, kind: string, value: unknown) {
  return { key, kind, default: "", description: "", category: "", ui: true, live: true, value };
}

/** A registry row with per-field overrides — the All-settings fixture builder. */
function allEntry(partial: Partial<SettingsEntry> & { key: string }): SettingsEntry {
  return {
    kind: "string",
    default: "",
    description: "",
    category: "advanced",
    ui: true,
    live: true,
    value: null,
    ...partial,
  };
}

/** The mocked registry payload the All-settings tests render — registry order. */
function allSettingsFixture(): SettingsEntry[] {
  return [
    allEntry({
      key: "theme",
      kind: "enum",
      default: "system",
      description: "Theme mode",
      category: "appearance",
      options: ["system", "dark", "light"],
      value: "system",
    }),
    allEntry({
      key: "instance_color",
      kind: "color",
      description: "Accent color",
      category: "appearance",
    }),
    allEntry({
      key: "server_colors",
      kind: "map",
      default: "{}",
      description: "Per-server colors",
      category: "appearance",
      value: {},
    }),
    allEntry({
      key: "ssh_host",
      kind: "string",
      description: "SSH host for deeplinks",
      category: "connectivity",
    }),
    allEntry({
      key: "instance_name",
      kind: "string",
      description: "Display name",
      category: "identity",
    }),
    allEntry({
      key: "auto_name",
      kind: "bool",
      default: "false",
      description: "Name windows from the running command",
      category: "behavior",
      value: false,
    }),
    allEntry({
      key: "tmux_conf",
      kind: "path",
      description: "Extra tmux config",
      category: "advanced",
      live: false,
    }),
    allEntry({
      key: "log_level",
      kind: "enum",
      default: "info",
      description: "Log verbosity",
      category: "advanced",
      live: false,
      options: ["info", "debug"],
      value: "info",
    }),
    allEntry({
      key: "board_order",
      kind: "list",
      default: "[]",
      description: "Pinned board order",
      category: "layout",
      value: [],
    }),
    allEntry({
      key: "internal_only",
      description: "A non-UI key",
      category: "advanced",
      ui: false,
    }),
  ];
}

/** Opens the dialog on mount (the palette/gear stand-in). `tab` deep-links. */
function OpenOnMount({ tab }: { tab?: SettingsAddressInput }) {
  const { openSettings } = useSettingsDialog();
  const openedRef = useRef(false);
  useEffect(() => {
    if (openedRef.current) return;
    openedRef.current = true;
    openSettings(tab);
  }, [openSettings, tab]);
  return null;
}

function renderDialog(
  instanceNameValue: InstanceName = makeInstanceName(),
  tab?: SettingsAddressInput,
  children?: React.ReactNode,
) {
  return render(
    <ThemeProvider>
      <ToastProvider>
        <ChromeProvider>
          <InstanceAccentValueProvider value={NULL_ACCENT}>
            <InstanceNameValueProvider value={instanceNameValue}>
              <TestSettingsDialogProvider>
                <OpenOnMount tab={tab} />
                <SettingsDialog />
                {children}
              </TestSettingsDialogProvider>
            </InstanceNameValueProvider>
          </InstanceAccentValueProvider>
        </ChromeProvider>
      </ToastProvider>
    </ThemeProvider>,
  );
}

/** Switch to a tab by its rail/strip button. */
function selectTab(label: "General" | "Appearance" | "Agents" | "Hosts" | "All settings" | "Shortcuts") {
  fireEvent.click(screen.getByRole("tab", { name: label }));
}

/** A live InstanceName provider for drift-guard tests — the setter actually
 *  updates state, like the real InstanceNameProvider (the fixed-value test
 *  seam can't show a context write propagating between presentations). */
function LiveNameProvider({ children }: { children: React.ReactNode }) {
  const [name, setName] = useState<string | null>(null);
  return (
    <InstanceNameValueProvider
      value={makeInstanceName({
        instanceName: name,
        displayName: name ?? "mac-mini",
        setInstanceName: setName,
      })}
    >
      {children}
    </InstanceNameValueProvider>
  );
}

function renderDialogLiveName(tab?: "general" | "appearance" | "agents" | "hosts" | "all" | "shortcuts") {
  return render(
    <ThemeProvider>
      <ToastProvider>
        <ChromeProvider>
          <InstanceAccentValueProvider value={NULL_ACCENT}>
            <LiveNameProvider>
              <TestSettingsDialogProvider>
                <OpenOnMount tab={tab} />
                <SettingsDialog />
              </TestSettingsDialogProvider>
            </LiveNameProvider>
          </InstanceAccentValueProvider>
        </ChromeProvider>
      </ToastProvider>
    </ThemeProvider>,
  );
}

beforeEach(() => {
  delete window.runkitShell;
  resetOverlayPresence();
  localStorage.clear();
  // Belt-and-braces: the theme context's storage keys must never leak between
  // tests (a stored named-theme preference changes what the real provider
  // resolves before the API preference lands).
  localStorage.removeItem("hexokit-theme");
  localStorage.removeItem("hexokit-theme-dark");
  localStorage.removeItem("hexokit-theme-light");
  mockMatchMedia();
  vi.mocked(getSettingsEntries).mockReset();
  vi.mocked(getSettingsEntries).mockResolvedValue([]);
  vi.mocked(postSettings).mockClear();
  vi.mocked(postSettings).mockResolvedValue(undefined);
  vi.mocked(invalidateOpenContext).mockClear();
  vi.mocked(copyToClipboard).mockClear();
  vi.mocked(copyToClipboard).mockResolvedValue(true);
  // The theme commit-path test asserts postSettings calls, so the mocked
  // wrapper delegates to it (the real one translates to the snake_case patch).
  vi.mocked(setThemePreference).mockImplementation(async (prefs) => {
    const patch: Record<string, unknown> = {};
    if (prefs.theme !== undefined) patch.theme = prefs.theme;
    if (prefs.themeDark !== undefined) patch.theme_dark = prefs.themeDark;
    if (prefs.themeLight !== undefined) patch.theme_light = prefs.themeLight;
    if (Object.keys(patch).length === 0) return;
    await postSettings(patch);
  });
  getPushState.mockReset().mockResolvedValue("default");
  enablePushSubscription.mockReset().mockResolvedValue("subscribed");
  sendTestNotification.mockReset().mockResolvedValue(true);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  delete window.runkitShell;
});

describe("SettingsDialog", () => {
  it("renders the six tabs in rail order and opens on General by default", () => {
    renderDialog();
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
    const tablist = screen.getByRole("tablist", { name: "Settings sections" });
    expect(within(tablist).getAllByRole("tab").map((t) => t.textContent)).toEqual([
      "General",
      "Appearance",
      "Agents",
      "Hosts",
      "Shortcuts",
      "All settings",
    ]);
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
    const strip = screen.getByRole("group", { name: "Where settings are stored" });
    expect(within(strip).getAllByRole("button")).toHaveLength(2);
    expect(within(strip).getByRole("button", { name: "mac-mini · this host" }))
      .toHaveAccessibleDescription("saved on mac-mini · same on every device that opens it");
    expect(within(strip).getByRole("button", { name: "This browser" }))
      .toHaveAccessibleDescription("saved in this browser for mac-mini · not shared");
    const dialog = screen.getByRole("dialog", { name: "Settings" });
    expect(dialog.style.getPropertyValue("--settings-host-color")).toBe("");
    const behaviour = screen.getByRole("region", { name: "Behaviour" });
    const autoName = within(behaviour).getByRole("switch", { name: "Auto-name tabs" }).closest("[data-setting-scope]")!;
    expect(autoName).toHaveAttribute("data-setting-scope", "host");
    expect(within(behaviour).getAllByRole("img", { name: "Stored on mac-mini (this host)" }).length).toBeGreaterThanOrEqual(3);
    expect(within(behaviour).getByText("auto_name")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Notifications" })).getByText("Web Push to this browser for mac-mini")).toBeInTheDocument();
  });

  it("keeps the spotlight across tabs, dims unmarked rows and resets on close", () => {
    function Reopen() {
      const { openSettings } = useSettingsDialog();
      return <button onClick={() => openSettings()}>Reopen</button>;
    }
    renderDialog(undefined, "general", <Reopen />);
    const local = screen.getByRole("button", { name: "This browser" });
    fireEvent.click(local);
    expect(local).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("switch", { name: "Auto-name tabs" })).toBeEnabled();
    selectTab("Hosts");
    const endpoint = screen.getByTestId("settings-mcp-endpoint");
    expect(endpoint.closest("[data-scope-dimmed]")).not.toBeNull();
    expect(endpoint.closest("[data-setting-scope]")).toBeNull();
    selectTab("Appearance");
    expect(screen.getByRole("radiogroup", { name: "Host color" }).closest("[data-scope-dimmed]")).not.toBeNull();
    expect(screen.getByRole("slider", { name: "Quake terminal opacity" }).closest("[data-scope-dimmed]")).toBeNull();
    fireEvent.click(local);
    expect(local).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(local);
    fireEvent.click(screen.getByRole("button", { name: "Close settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Reopen" }));
    expect(screen.getByRole("button", { name: "This browser" })).toHaveAttribute("aria-pressed", "false");
  });

  it("groups Appearance rows by topic and identifies the browser font store", () => {
    renderDialog();
    selectTab("Appearance");
    expect(screen.getByRole("tab", { name: "Appearance" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("region", { name: "Theme and colour" })).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Theme mode" })).toBeInTheDocument();
    // The theme picker is the shared searchable core rendered inline — the
    // per-mode <select>s are gone. At rest a trigger shows the ACTIVE theme;
    // the search field + list live in a popover opened from it (collapsible).
    expect(screen.getByTestId("theme-picker-trigger")).toBeInTheDocument();
    expect(screen.queryByRole("combobox", { name: "Search themes" })).not.toBeInTheDocument();
    expect(screen.queryByRole("listbox", { name: "Themes" })).not.toBeInTheDocument();
    expect(document.querySelector("select")).toBeNull();
    expect(screen.getByRole("radiogroup", { name: "Host color" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Increase terminal font" })).toBeInTheDocument();
    const zoom = screen.getByRole("region", { name: "Zoom" });
    expect(within(zoom).getByText("hexokit-terminal-font-size")).toBeInTheDocument();
    expect(within(zoom).getByText("Terminal text")).toBeInTheDocument();
    expect(within(zoom).getByText("Your browser controls this")).toBeInTheDocument();
    expect(within(zoom).queryByRole("button", { name: "Zoom in" })).not.toBeInTheDocument();
    const terminal = screen.getByRole("region", { name: "Terminal" });
    expect(within(zoom).getAllByRole("img", { name: "Stored in this browser, for mac-mini" })).toHaveLength(1);
    expect(within(terminal).getAllByRole("img", { name: "Stored in this browser, for mac-mini" })).toHaveLength(1);
    expect(screen.queryByRole("button", { name: /HexoKit Desktop/ })).not.toBeInTheDocument();

    const badgeGroup = screen.getByRole("group", { name: "Status badge style" });
    expect(within(badgeGroup).getByRole("button", { name: "Hexagon" })).toHaveAttribute("aria-pressed", "true");
    expect(within(badgeGroup).getByRole("button", { name: "4×4 matrix" })).toHaveAttribute("aria-pressed", "false");
    expect(within(badgeGroup).getByRole("button", { name: "3×3 matrix" })).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(within(badgeGroup).getByRole("button", { name: "4×4 matrix" }));
    expect(within(badgeGroup).getByRole("button", { name: "4×4 matrix" })).toHaveAttribute("aria-pressed", "true");
    expect(localStorage.getItem("hexokit-status-badge-style")).toBe("matrix4");
    fireEvent.click(within(badgeGroup).getByRole("button", { name: "3×3 matrix" }));
    expect(within(badgeGroup).getByRole("button", { name: "3×3 matrix" })).toHaveAttribute("aria-pressed", "true");
    expect(localStorage.getItem("hexokit-status-badge-style")).toBe("matrix3");
    localStorage.removeItem("hexokit-status-badge-style");
  });

  it("marks the terminal font as app storage after the shell reports viewer support", async () => {
    Object.assign(window, {
      runkitShell: {
        version: "test", platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer: {}, strip: { effect: "glow", motion: "slide" } } }),
          set: vi.fn(),
        },
      },
    });
    renderDialog();
    selectTab("Appearance");
    const zoom = within(screen.getByRole("region", { name: "Zoom" }));
    const terminal = within(screen.getByRole("region", { name: "Terminal" }));
    const key = await zoom.findByText("viewer.terminalFontSize");
    expect(key.closest("[data-setting-scope]")).toHaveAttribute("data-setting-scope", "app");
    expect(terminal.getByText("hexokit-quake-terminal-opacity").closest("[data-setting-scope]"))
      .toHaveAttribute("data-setting-scope", "local");
  });

  it("stores quake terminal opacity in localStorage", () => {
    renderDialog();
    selectTab("Appearance");

    const slider = screen.getByRole("slider", { name: "Quake terminal opacity" });
    // Default 0.95, clamped 0.5–1.0.
    expect(slider).toHaveValue("0.95");
    expect(slider).toHaveAttribute("min", "0.5");
    expect(slider).toHaveAttribute("max", "1");

    fireEvent.change(slider, { target: { value: "0.8" } });
    expect(localStorage.getItem("hexokit-quake-terminal-opacity")).toBe("0.8");
    // Per-viewer resident: nothing rides the registry seam.
    expect(postSettings).not.toHaveBeenCalled();
  });

  it("marks both preferences as app-wide after the dedicated subscription registers", async () => {
    let receive: (payload: unknown) => void = () => {};
    window.runkitShell = {
      version: "test",
      platform: "linux",
      prefs: {
        get: async () => ({ ok: true, prefs: { viewer: { quakeOpacity: 0.8 } } }),
        set: vi.fn(),
        onViewerChange: (handler: typeof receive) => { receive = handler; return () => {}; },
      },
    };
    renderDialog();
    const notifications = within(screen.getByRole("region", { name: "Notifications" }));
    expect(notifications.getByText("OS notifications from this app")).toBeInTheDocument();
    expect(notifications.getByText("viewer.shellNotifications").closest("[data-setting-scope]"))
      .toHaveAttribute("data-setting-scope", "app");
    expect(notifications.getByText("Not enabled")).toBeInTheDocument();
    await act(async () => receive({ viewer: { quakeOpacity: 0.8, shellNotifications: true } }));
    expect(notifications.getByText("Enabled on this device")).toBeInTheDocument();
    selectTab("Appearance");
    const terminal = within(screen.getByRole("region", { name: "Terminal" }));
    expect(terminal.getByText("viewer.quakeOpacity").closest("[data-setting-scope]"))
      .toHaveAttribute("data-setting-scope", "app");
    expect(terminal.getByRole("slider", { name: "Quake terminal opacity" })).toHaveValue("0.8");
  });

  describe("Appearance inline theme picker (260819-qkow)", () => {
    /** Renders on the Appearance tab, opens the picker popover from its
     *  trigger, and returns the search input. */
    function openAppearance() {
      renderDialog(makeInstanceName(), "appearance");
      fireEvent.click(screen.getByTestId("theme-picker-trigger"));
      return screen.getByRole("combobox", { name: "Search themes" });
    }

    it("the trigger shows the ACTIVE theme at rest; clicking it opens the popover", () => {
      renderDialog(makeInstanceName(), "appearance");
      const trigger = screen.getByTestId("theme-picker-trigger");
      // matchMedia mocks matches:false → system resolves light → Default Light.
      expect(trigger).toHaveTextContent("Default Light");
      expect(trigger).toHaveAttribute("aria-expanded", "false");
      expect(screen.queryByRole("listbox", { name: "Themes" })).not.toBeInTheDocument();
      fireEvent.click(trigger);
      // The trigger swaps to the focused search field with the list open.
      expect(screen.queryByTestId("theme-picker-trigger")).not.toBeInTheDocument();
      const input = screen.getByRole("combobox", { name: "Search themes" });
      expect(input).toHaveAttribute("aria-expanded", "true");
      expect(input).toHaveFocus();
      expect(screen.getByRole("listbox", { name: "Themes" })).toBeInTheDocument();
    });

    it("filters themes by search query in the open popover", () => {
      const input = openAppearance();
      fireEvent.change(input, { target: { value: "gru" } });
      const list = screen.getByRole("listbox", { name: "Themes" });
      expect(within(list).getByText("Gruvbox Dark")).toBeInTheDocument();
      expect(within(list).getByText("Gruvbox Light")).toBeInTheDocument();
      expect(within(list).queryByText("Dracula")).not.toBeInTheDocument();
    });

    it("shows checkmarks on BOTH preferred slots (dark and light)", () => {
      openAppearance();
      const list = screen.getByRole("listbox", { name: "Themes" });
      const checked = within(list)
        .getAllByLabelText("Current theme")
        .map((el) => el.closest('[role="option"]')!);
      expect(checked).toHaveLength(2);
      const names = checked.map((row) => row.textContent);
      expect(names).toEqual(
        expect.arrayContaining([
          expect.stringContaining("Default Dark"),
          expect.stringContaining("Default Light"),
        ]),
      );
    });

    it("clicking a theme commits it through setTheme, closes the popover, and updates the trigger", () => {
      openAppearance();
      const list = screen.getByRole("listbox", { name: "Themes" });
      fireEvent.click(within(list).getByText("Dracula"));
      expect(localStorage.getItem("hexokit-theme")).toBe("dracula");
      expect(localStorage.getItem("hexokit-theme-dark")).toBe("dracula");
      // The dialog stays open; the commit closes the popover and the trigger
      // now names the committed theme.
      expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
      expect(screen.queryByRole("listbox", { name: "Themes" })).not.toBeInTheDocument();
      const trigger = screen.getByTestId("theme-picker-trigger");
      expect(trigger).toHaveTextContent("Dracula");
      // Reopening shows the DARK slot check moved to Dracula.
      fireEvent.click(trigger);
      const reopened = screen.getByRole("listbox", { name: "Themes" });
      const checkedNames = within(reopened)
        .getAllByLabelText("Current theme")
        .map((el) => el.closest('[role="option"]')!.textContent);
      expect(checkedNames).toEqual(
        expect.arrayContaining([
          expect.stringContaining("Dracula"),
          expect.stringContaining("Default Light"),
        ]),
      );
    });

    it("Escape closes the POPOVER (not the dialog) and refocuses the trigger; an idle Escape closes the dialog", () => {
      const input = openAppearance();
      // ArrowDown starts a live preview in the open popover.
      fireEvent.keyDown(input, { key: "ArrowDown" });
      fireEvent.keyDown(input, { key: "Escape" });
      expect(screen.queryByRole("listbox", { name: "Themes" })).not.toBeInTheDocument();
      expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
      const trigger = screen.getByTestId("theme-picker-trigger");
      expect(trigger).toHaveFocus();
      // Nothing open or previewing now — Escape bubbles to the focus trap.
      fireEvent.keyDown(trigger, { key: "Escape" });
      expect(screen.queryByRole("dialog", { name: "Settings" })).not.toBeInTheDocument();
    });

    it("searching narrows the selection and Enter commits the first match", () => {
      const input = openAppearance();
      fireEvent.change(input, { target: { value: "drac" } });
      fireEvent.keyDown(input, { key: "Enter" });
      expect(localStorage.getItem("hexokit-theme")).toBe("dracula");
    });
  });

  it("the Shortcuts tab mounts the ported shortcuts panel", () => {
    renderDialog();
    selectTab("Shortcuts");
    expect(screen.getByTestId("settings-shortcuts-panel")).toBeInTheDocument();
    expect(screen.getByText("GLOBAL")).toBeInTheDocument();
  });

  it("arrow keys rove the tablist and activate on focus", () => {
    renderDialog();
    const general = screen.getByRole("tab", { name: "General" });
    general.focus();
    fireEvent.keyDown(general.closest('[role="tablist"]')!, { key: "ArrowDown" });
    const appearance = screen.getByRole("tab", { name: "Appearance" });
    expect(appearance).toHaveFocus();
    expect(appearance).toHaveAttribute("aria-selected", "true");
    // Roving tabindex: the active tab is the list's one Tab stop.
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute("tabindex", "-1");
    expect(appearance).toHaveAttribute("tabindex", "0");
    // The other axis works too, and wraps.
    fireEvent.keyDown(general.closest('[role="tablist"]')!, { key: "ArrowLeft" });
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(general.closest('[role="tablist"]')!, { key: "ArrowUp" });
    expect(screen.getByRole("tab", { name: "All settings" })).toHaveAttribute("aria-selected", "true");
  });

  it("the Agents tab is deep-linkable and re-fetches gig's presets and fab's config on every visit", async () => {
    vi.mocked(getFabConfig).mockClear();
    vi.mocked(getGigPresets).mockClear();
    renderDialog(makeInstanceName(), "agents");
    expect(screen.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(screen.getByTestId("gig-not-installed")).toBeInTheDocument());
    await waitFor(() => expect(screen.getByTestId("fab-not-installed")).toBeInTheDocument());
    expect(getGigPresets).toHaveBeenCalledTimes(1);
    expect(getFabConfig).toHaveBeenCalledTimes(1);
    selectTab("General");
    selectTab("Agents");
    await waitFor(() => expect(getGigPresets).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(getFabConfig).toHaveBeenCalledTimes(2));
  });

  it("preserves the panel scroll on a quiet address change, then resets on an arrival at the missing target", async () => {
    const missing = { tab: "agents", section: "not-present" } as const;
    function Links() {
      const { openSettings } = useSettingsDialog();
      return (
        <>
          <button onClick={() => openSettings(missing, { quiet: true })}>Select quietly</button>
          <button onClick={() => openSettings(missing)}>Open target</button>
        </>
      );
    }
    renderDialog(makeInstanceName(), "agents", <Links />);
    await screen.findByTestId("gig-not-installed");
    const panel = screen.getByRole("tabpanel");
    panel.scrollTop = 50;
    fireEvent.click(screen.getByRole("button", { name: "Select quietly" }));
    expect(panel.scrollTop).toBe(50);
    fireEvent.click(screen.getByRole("button", { name: "Open target" }));
    expect(panel.scrollTop).toBe(0);
  });

  it("a deep-linked open lands on the requested tab", () => {
    renderDialog(makeInstanceName(), "shortcuts");
    expect(screen.getByRole("tab", { name: "Shortcuts" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("settings-shortcuts-panel")).toBeInTheDocument();
  });

  it("General omits Identity (Instance name and SSH host) while retaining Daemon, Behaviour, and Notifications", async () => {
    renderDialog();
    expect(screen.queryByRole("region", { name: "Identity" })).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Instance name")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("SSH host")).not.toBeInTheDocument();
    expect(await screen.findByRole("region", { name: "Daemon" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Behaviour" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Notifications" })).toBeInTheDocument();
  });

  it("shows the stored SSH host SETTING in Hosts -> This host and commits on blur", async () => {
    vi.mocked(getSettingsEntries).mockResolvedValue([registryEntry("ssh_host", "string", "devbox")]);
    renderDialog(undefined, "hosts");
    const input = screen.getByLabelText("SSH host") as HTMLInputElement;
    await waitFor(() => expect(input.value).toBe("devbox"));

    fireEvent.change(input, { target: { value: "user@host" } });
    fireEvent.blur(input);
    await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ ssh_host: "user@host" }));
  });

  it("clearing the SSH host commits null", async () => {
    vi.mocked(getSettingsEntries).mockResolvedValue([registryEntry("ssh_host", "string", "devbox")]);
    renderDialog(undefined, "hosts");
    const input = screen.getByLabelText("SSH host") as HTMLInputElement;
    await waitFor(() => expect(input.value).toBe("devbox"));

    fireEvent.change(input, { target: { value: "  " } });
    fireEvent.blur(input);
    await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ ssh_host: null }));
  });

  it("a successful SSH host commit invalidates the open context (260723-l317)", async () => {
    vi.mocked(getSettingsEntries).mockResolvedValue([registryEntry("ssh_host", "string", "devbox")]);
    renderDialog(undefined, "hosts");
    const input = screen.getByLabelText("SSH host") as HTMLInputElement;
    await waitFor(() => expect(input.value).toBe("devbox"));

    fireEvent.change(input, { target: { value: "sahil@mini" } });
    fireEvent.blur(input);
    await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ ssh_host: "sahil@mini" }));
    await waitFor(() => expect(invalidateOpenContext).toHaveBeenCalledTimes(1));
  });

  it("a rejected SSH host commit does NOT invalidate the open context", async () => {
    vi.mocked(postSettings).mockRejectedValue(new Error("bad host"));
    renderDialog(undefined, "hosts");
    const input = screen.getByLabelText("SSH host") as HTMLInputElement;

    fireEvent.change(input, { target: { value: "dev box" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() => expect(screen.getByText("bad host")).toBeInTheDocument());
    expect(invalidateOpenContext).not.toHaveBeenCalled();
  });

  it("a rejected SSH host commit surfaces an inline error and keeps the typed value", async () => {
    vi.mocked(postSettings).mockRejectedValue(
      new Error("SSH host cannot contain whitespace or control characters"),
    );
    renderDialog(undefined, "hosts");
    const input = screen.getByLabelText("SSH host") as HTMLInputElement;

    fireEvent.change(input, { target: { value: "dev box" } });
    fireEvent.keyDown(input, { key: "Enter" });
    await waitFor(() =>
      expect(
        screen.getByText("SSH host cannot contain whitespace or control characters"),
      ).toBeInTheDocument(),
    );
    expect(input.value).toBe("dev box");
  });

  it("Hosts → Connections shows the MCP endpoint from the page origin and copies it", async () => {
    renderDialog(undefined, "hosts");
    const expected = `${window.location.origin}/mcp`;
    const hostSection = screen.getByRole("region", { name: "Connections" });
    expect(within(hostSection).getByTestId("settings-mcp-endpoint")).toHaveTextContent(expected);

    const button = within(hostSection).getByRole("button", { name: "Copy MCP endpoint" });
    fireEvent.click(button);
    await waitFor(() => expect(copyToClipboard).toHaveBeenCalledWith(expected));
    await waitFor(() => expect(button).toHaveTextContent("Copied"));
  });

  it("deep-linking to hosts/openai-mcp opens Hosts and auto-expands the ChatGPT connector", () => {
    renderDialog(undefined, { tab: "hosts", section: "openai-mcp" });
    expect(screen.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByTestId("settings-openai-mcp-disclosure")).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("switch", { name: "ChatGPT connector" })).toBeInTheDocument();
  });

  it("General → Daemon shows the daemon autostart toggle and updates state on click", async () => {
    renderDialog();
    const hostSection = await screen.findByRole("region", { name: "Daemon" });
    expect(await within(hostSection).findByTestId("settings-daemon-autostart-state")).toHaveTextContent("off");
    const toggle = within(hostSection).getByRole("switch", { name: "Daemon autostart" });
    expect(toggle).toHaveAttribute("aria-checked", "false");
    fireEvent.click(toggle);
    await waitFor(() => expect(setDaemonAutostart).toHaveBeenCalledWith(true));
    await waitFor(() =>
      expect(within(hostSection).getByTestId("settings-daemon-autostart-state")).toHaveTextContent("on (boot)"),
    );
    expect(toggle).toHaveAttribute("aria-checked", "true");
  });

  it("commits the instance name through the self row Edit modal (empty clears)", async () => {
    const value = makeInstanceName({ instanceName: "old-name", displayName: "old-name" });
    renderDialog(value, "hosts");
    const selfRow = screen.getByTestId("self-host-row");
    fireEvent.click(within(selfRow).getByRole("button", { name: "Edit" }));
    const editDialog = screen.getByRole("dialog", { name: "Edit host" });
    const input = within(editDialog).getByRole("textbox", { name: "Name" }) as HTMLInputElement;
    expect(input.value).toBe("old-name");

    fireEvent.change(input, { target: { value: "my-box" } });
    fireEvent.click(within(editDialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(value.setInstanceName).toHaveBeenCalledWith("my-box"));

    fireEvent.click(within(selfRow).getByRole("button", { name: "Edit" }));
    const editDialog2 = screen.getByRole("dialog", { name: "Edit host" });
    const input2 = within(editDialog2).getByRole("textbox", { name: "Name" }) as HTMLInputElement;
    fireEvent.change(input2, { target: { value: "" } });
    fireEvent.click(within(editDialog2).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(value.setInstanceName).toHaveBeenCalledWith(null));
  });

  describe("Easter eggs row (General → Behaviour)", () => {
    const EGG_DESC = "Shows the screen-break Easter eggs: the fist and the eye.";

    it("renders checked with the registry description; clicking it commits easter_eggs: false", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue([
        { ...registryEntry("easter_eggs", "bool", true), description: EGG_DESC },
      ]);
      renderDialog();
      const toggle = screen.getByRole("switch", { name: "Easter eggs" });
      // The toggle reads ON before the fetch resolves (default-on), so only the
      // registry-sourced description proves the entries have landed.
      expect(await screen.findByText(EGG_DESC)).toBeInTheDocument();
      expect(toggle).toHaveAttribute("aria-checked", "true");

      fireEvent.click(toggle);
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ easter_eggs: false }));
    });

    it("renders checked (default-on) when the entry is absent", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue([]);
      renderDialog();
      await waitFor(() => expect(getSettingsEntries).toHaveBeenCalled());
      expect(screen.getByRole("switch", { name: "Easter eggs" })).toHaveAttribute(
        "aria-checked",
        "true",
      );
    });
  });

  describe("PR watch row (General → Behaviour)", () => {
    const PR_WATCH_DESC = "Sends automatic CI failure and merge conflict nudges to idle agents.";

    it("renders checked with the registry description; clicking it commits pr_nudge: false", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue([
        { ...registryEntry("pr_nudge", "bool", true), description: PR_WATCH_DESC },
      ]);
      renderDialog();
      expect(await screen.findByText(PR_WATCH_DESC)).toBeInTheDocument();
      const toggle = screen.getByRole("switch", { name: "PR watch" });
      expect(toggle).toHaveAttribute("aria-checked", "true");

      fireEvent.click(toggle);
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ pr_nudge: false }));
    });

    it("renders unchecked when the setting is off", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue([
        { ...registryEntry("pr_nudge", "bool", false), description: PR_WATCH_DESC },
      ]);
      renderDialog();
      expect(await screen.findByText(PR_WATCH_DESC)).toBeInTheDocument();
      expect(screen.getByRole("switch", { name: "PR watch" })).toHaveAttribute("aria-checked", "false");
    });
  });

  it("shows the registry telemetry preference and persists the toggle", async () => {
    const description = "Off turns telemetry off for HexoKit only: it sends nothing, and the other tools stay on. To turn telemetry off for every shll tool, run shll telemetry disable or set DO_NOT_TRACK=1.";
    vi.mocked(getSettingsEntries).mockResolvedValue([
      { ...registryEntry("telemetry.enabled", "bool", true), description },
    ]);
    renderDialog();
    const toggle = await screen.findByRole("switch", { name: "Anonymous usage telemetry" });
    expect(screen.getByText(description)).toBeInTheDocument();
    expect(toggle).toHaveAttribute("aria-checked", "true");
    fireEvent.click(toggle);
    await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ "telemetry.enabled": false }));
    expect(toggle).toHaveAttribute("aria-checked", "false");
  });

  it("reflects a concurrent palette write in the mounted telemetry switch", async () => {
    vi.mocked(getSettingsEntries).mockResolvedValue([
      registryEntry("telemetry.enabled", "bool", true),
    ]);
    renderDialog();
    const toggle = await screen.findByRole("switch", { name: "Anonymous usage telemetry" });
    expect(toggle).toHaveAttribute("aria-checked", "true");

    vi.mocked(postSettings).mockRejectedValueOnce(new Error("write failed"));
    await act(async () => {
      await expect(commitTelemetryPreference(false)).rejects.toThrow("write failed");
    });
    expect(toggle).toHaveAttribute("aria-checked", "true");

    await act(async () => { await commitTelemetryPreference(false); });
    expect(postSettings).toHaveBeenLastCalledWith({ "telemetry.enabled": false });
    expect(toggle).toHaveAttribute("aria-checked", "false");
  });

  it("the self Edit modal Name placeholder is the real hostname (the unset fallback)", () => {
    renderDialog(undefined, "hosts");
    const selfRow = screen.getByTestId("self-host-row");
    fireEvent.click(within(selfRow).getByRole("button", { name: "Edit" }));
    const editDialog = screen.getByRole("dialog", { name: "Edit host" });
    const input = within(editDialog).getByRole("textbox", { name: "Name" }) as HTMLInputElement;
    expect(input.placeholder).toBe("mac-mini");
  });

  it("font stepper steps the shared ChromeContext preference", async () => {
    renderDialog();
    selectTab("Appearance");
    // Desktop default (matchMedia mocked to false) is 13px.
    expect(screen.getByText("13px")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Increase terminal font" }));
    expect(screen.getByText("14px")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Reset terminal font" }));
    expect(screen.getByText("13px")).toBeInTheDocument();
  });

  describe("Appearance › Zoom group", () => {
    const zoomPrefs = (level: number) => ({
      get: async () => ({ ok: true, prefs: { viewer: {}, view: { zoomLevel: level } } }),
      set: vi.fn(),
    });

    it("lists Terminal text and a read-only App zoom row with the browser chords outside the shell", () => {
      renderDialog();
      selectTab("Appearance");
      const zoom = within(screen.getByRole("region", { name: "Zoom" }));
      expect(zoom.getByText("Terminals only")).toBeInTheDocument();
      expect(zoom.getByText("Your browser controls this")).toBeInTheDocument();
      for (const chord of ["Ctrl+=", "Ctrl+−", "Ctrl+0"]) expect(zoom.getByText(chord)).toBeInTheDocument();
    });

    it("steps the app zoom from the row when the shell carries view.change", async () => {
      const change = vi.fn(async (_step: string) => ({ ok: true }));
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: zoomPrefs(0.5),
        view: { onZoomChanged: () => () => {}, change },
      };
      renderDialog();
      selectTab("Appearance");
      const zoom = within(screen.getByRole("region", { name: "Zoom" }));
      expect(await zoom.findByText("110%")).toBeInTheDocument();
      expect(zoom.getByText("view.zoomLevel").closest("[data-setting-scope]")).toHaveAttribute("data-setting-scope", "app");
      fireEvent.click(zoom.getByRole("button", { name: "Zoom in" }));
      fireEvent.click(zoom.getByRole("button", { name: "Zoom out" }));
      fireEvent.click(zoom.getByRole("button", { name: "Reset app zoom" }));
      expect(change.mock.calls.map(([step]) => step)).toEqual(["in", "out", "reset"]);
    });

    it("points an older shell at the View menu with no buttons", async () => {
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: zoomPrefs(0),
        view: { onZoomChanged: () => () => {} },
      };
      renderDialog();
      selectTab("Appearance");
      const zoom = within(screen.getByRole("region", { name: "Zoom" }));
      expect(zoom.getByText("Use the View menu")).toBeInTheDocument();
      expect(zoom.queryByRole("button", { name: "Zoom in" })).not.toBeInTheDocument();
    });

    it("lands the old terminal-font place on the Terminal text row and the zoom place on the group", () => {
      renderDialog(makeInstanceName(), "appearance");
      const anchors = Array.from(document.querySelectorAll("[data-settings-anchor]")).map(
        (el) => el.getAttribute("data-settings-anchor"),
      );
      expect(anchors).toEqual(expect.arrayContaining(["zoom", "terminal-font"]));
      expect(
        document.querySelector('[data-settings-anchor="terminal-font"]')?.closest('[data-settings-anchor="zoom"]'),
      ).not.toBeNull();
    });
  });

  describe("Host color row (Appearance → Theme and colour)", () => {
    function renderWithAccent(accent: Partial<InstanceAccent>) {
      return render(
        <ThemeProvider>
          <ToastProvider>
            <ChromeProvider>
              <InstanceAccentValueProvider value={{ ...NULL_ACCENT, ...accent }}>
                <InstanceNameValueProvider value={makeInstanceName()}>
                  <TestSettingsDialogProvider>
                    <OpenOnMount tab="appearance" />
                    <SettingsDialog />
                  </TestSettingsDialogProvider>
                </InstanceNameValueProvider>
              </InstanceAccentValueProvider>
            </ChromeProvider>
          </ToastProvider>
        </ThemeProvider>,
      );
    }

    it("offers the fixed 52-cell grid plus None", () => {
      renderDialog(undefined, "appearance");
      const group = screen.getByRole("radiogroup", { name: "Host color" });
      const names = within(group)
        .getAllByRole("radio")
        .map((el) => el.getAttribute("data-color-value"));
      expect(names).toHaveLength(53);
      expect(names.slice(0, 13)).toEqual([
        "red-1", "orange-1", "amber-1", "lime-1", "green-1", "teal-1", "cyan-1",
        "blue-1", "violet-1", "purple-1", "magenta-1", "rose-1", "slate-1",
      ]);
      expect(names.at(-1)).toBe("");
    });

    it("a pick writes the canonical cell through setColor; None clears", () => {
      const setColor = vi.fn();
      renderWithAccent({ setColor });
      fireEvent.click(screen.getByRole("radio", { name: "violet, mid-dark" }));
      expect(setColor).toHaveBeenLastCalledWith("violet-3");
      fireEvent.click(screen.getByRole("radio", { name: "blue, mid-light" }));
      expect(setColor).toHaveBeenLastCalledWith("blue-2");
      fireEvent.click(screen.getByRole("radio", { name: "None" }));
      expect(setColor).toHaveBeenLastCalledWith(null);
    });

    it("a legacy stored value (orange, 1+3) selects its exact cell without being rewritten", () => {
      const setColor = vi.fn();
      renderWithAccent({ color: "1+3", isExplicit: true, setColor });
      expect(screen.getByRole("radio", { name: "orange, mid-dark" })).toHaveAttribute("aria-checked", "true");
      expect(setColor).not.toHaveBeenCalled();
    });

    it("in the shell, an exact cell another host uses carries its strip number and a non-blocking advisory", async () => {
      const blueHex = hostColorCell("blue-3")!.hex;
      window.runkitShell = {
        version: "1.0.0",
        platform: "linux",
        servers: {
          list: () =>
            Promise.resolve({
              ok: true,
              servers: [
                { id: "me", name: "this-host", url: "http://127.0.0.1:3000", active: true, current: true },
                { id: "ws", name: "ws-01", url: "http://ws:3000", active: false, current: false, accentColor: blueHex },
              ],
            }),
          switch: () => Promise.resolve({ ok: true }),
        },
      };
      const setColor = vi.fn();
      renderWithAccent({ color: "4", isExplicit: true, setColor });
      const blue = await screen.findByRole("radio", { name: "blue, mid-dark, used by ws-01" });
      expect(blue).toHaveTextContent("2");
      expect(screen.getByRole("status")).toHaveTextContent(
        "Same color as ws-01. Pick another so the squares stay distinct.",
      );
      fireEvent.click(blue);
      expect(setColor).toHaveBeenLastCalledWith("blue-3");
    });
  });

  describe("Titlebar topic (desktop shell only)", () => {
    function shellWithPrefs(prefs = { strip: { effect: "glow", motion: "slide" } }) {
      const set = vi.fn().mockResolvedValue({ ok: true });
      window.runkitShell = {
        version: "1.0.0",
        platform: "linux",
        prefs: { get: () => Promise.resolve({ ok: true, prefs }), set },
      };
      return set;
    }

    it("shows the Titlebar topic and orders the three shell scopes", async () => {
      shellWithPrefs();
      renderDialog(undefined, "appearance");
      const group = await screen.findByRole("group", { name: "Host strip effect" });
      expect(within(group).getAllByRole("button")).toHaveLength(9);
      expect(screen.getByRole("group", { name: "On switch" })).toBeInTheDocument();
      expect(within(screen.getByRole("group", { name: "Where settings are stored" })).getAllByRole("button"))
        .toEqual([
          screen.getByRole("button", { name: "HexoKit Desktop · this app" }),
          screen.getByRole("button", { name: "mac-mini · this host" }),
          screen.getByRole("button", { name: "Only here" }),
        ]);
      expect(screen.getByRole("region", { name: "Titlebar" })).toContainElement(group);
      await waitFor(() =>
        expect(within(group).getByRole("button", { name: "Glow" })).toHaveAttribute("aria-pressed", "true"),
      );
    });

    it("picking an effect card or a motion chip writes the pref through the shell", async () => {
      const set = shellWithPrefs();
      renderDialog(undefined, "appearance");
      fireEvent.click(await screen.findByRole("button", { name: "Hex mesh" }));
      expect(set).toHaveBeenCalledWith("strip.effect", "hex");
      fireEvent.click(screen.getByRole("button", { name: "Cut" }));
      expect(set).toHaveBeenCalledWith("strip.motion", "cut");
    });

    it("arrow keys move focus across the effect cards", async () => {
      shellWithPrefs();
      renderDialog(undefined, "appearance");
      const glow = await screen.findByRole("button", { name: "Glow" });
      glow.focus();
      fireEvent.keyDown(glow, { key: "ArrowRight" });
      expect(screen.getByRole("button", { name: "Livery" })).toHaveFocus();
    });

    it("is hidden on a shell without the prefs invokers (defaults apply)", () => {
      window.runkitShell = { version: "1.0.0", platform: "linux" };
      renderDialog(undefined, "appearance");
      expect(screen.queryByRole("button", { name: /HexoKit Desktop/ })).not.toBeInTheDocument();
    });
  });

  it("uses a stage-filling absolute overlay with the 190px/1fr preference-row grid", () => {
    renderDialog();
    const panel = screen.getByRole("dialog", { name: "Settings" });
    expect(panel.className).toContain("absolute inset-0 z-30");
    expect(panel.className).not.toContain("max-w-sm");
    // Each setting is a preference row — a two-column grid at ≥480px that
    // collapses to one column below (single markup path).
    const toggle = screen.getByRole("switch", { name: "Auto-name tabs" });
    const row = toggle.closest(".grid")!;
    expect(row.className).toContain("min-[480px]:grid-cols-[190px_1fr]");
    expect(row.className).toContain("grid-cols-1");
  });

  describe("Notifications row (260724-6j1v — moved from the top-bar bell)", () => {
    /** Render and flush the mount-time getPushState() promise. */
    async function renderWithPushState(state: string) {
      getPushState.mockResolvedValue(state);
      renderDialog();
      // The row label renders regardless of state; flush the async state fetch.
      await waitFor(() => expect(getPushState).toHaveBeenCalled());
    }

    it("shows the not-subscribed status with Enable and a disabled test button", async () => {
      await renderWithPushState("default");
      expect(screen.getByRole("region", { name: "Notifications" })).toBeInTheDocument();
      expect(await screen.findByText("Not subscribed")).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Enable notifications" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Send test notification" })).toBeDisabled();
    });

    it("shows the subscribed status and enables the test send", async () => {
      await renderWithPushState("subscribed");
      expect(await screen.findByText("Subscribed on this device")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Enable notifications" })).not.toBeInTheDocument();
      const testBtn = screen.getByRole("button", { name: "Send test notification" });
      expect(testBtn).not.toBeDisabled();
      fireEvent.click(testBtn);
      await waitFor(() => expect(sendTestNotification).toHaveBeenCalledTimes(1));
    });

    it("calls enablePushSubscription when Enable is clicked", async () => {
      await renderWithPushState("default");
      await screen.findByText("Not subscribed");
      fireEvent.click(screen.getByRole("button", { name: "Enable notifications" }));
      await waitFor(() => expect(enablePushSubscription).toHaveBeenCalledTimes(1));
    });

    it("shows the blocked status plus the re-allow note when denied", async () => {
      await renderWithPushState("denied");
      expect(await screen.findByText("Blocked in browser settings")).toBeInTheDocument();
      expect(
        screen.getByText(/Re-allow notifications for this site/),
      ).toBeInTheDocument();
    });

    it("explains absence with a note (no buttons) when push is unsupported", async () => {
      await renderWithPushState("unsupported");
      expect(await screen.findByText("Not supported in this browser")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Enable notifications" })).not.toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Send test notification" })).not.toBeInTheDocument();
    });

    it("links the setup & troubleshooting guide in a safe new tab", async () => {
      await renderWithPushState("default");
      await screen.findByText("Not subscribed");
      const guide = screen.getByRole("link", { name: /Setup & troubleshooting guide/ });
      expect(guide).toHaveAttribute("href", expect.stringContaining("docs/site/notifications.md"));
      expect(guide).toHaveAttribute("target", "_blank");
      expect(guide).toHaveAttribute("rel", "noopener noreferrer");
    });

    it("renders shell-specific copy and suppresses browser guidance", async () => {
      Object.defineProperty(window, "runkitShell", {
        value: { version: "test", platform: "linux" },
        configurable: true,
        writable: true,
      });
      renderDialog();

      expect(await screen.findByText("Not enabled")).toBeInTheDocument();
      expect(screen.getByText("OS notifications for mac-mini")).toBeInTheDocument();
      expect(screen.getByText("hexokit-shell-notifications").closest("[data-setting-scope]"))
        .toHaveAttribute("data-setting-scope", "local");
      expect(screen.queryByText(/Re-allow notifications for this site/)).not.toBeInTheDocument();
      expect(
        screen.queryByRole("link", { name: /Setup & troubleshooting guide/ }),
      ).not.toBeInTheDocument();
      expect(getPushState).not.toHaveBeenCalled();
    });

    it("reports an enabled shell preference on this device", async () => {
      Object.defineProperty(window, "runkitShell", {
        value: { version: "test", platform: "linux" },
        configurable: true,
        writable: true,
      });
      localStorage.setItem("hexokit-shell-notifications", "on");
      renderDialog();
      expect(await screen.findByText("Enabled on this device")).toBeInTheDocument();
    });
  });

  it("Escape closes the dialog (focus-trap contract)", async () => {
    renderDialog();
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Settings" })).not.toBeInTheDocument(),
    );
  });

  it("returns focus to the opener on close, not to the overlay's close button", () => {
    const opener = document.createElement("button");
    opener.textContent = "Open settings";
    document.body.appendChild(opener);
    opener.focus();
    const { unmount } = renderDialog();
    expect(screen.getByRole("button", { name: "Close settings" })).toHaveFocus();
    unmount();
    expect(opener).toHaveFocus();
    opener.remove();
  });

  it("an armed rebind capture's Escape cancels the capture WITHOUT closing the dialog", async () => {
    renderDialog(makeInstanceName(), "shortcuts");
    fireEvent.click(screen.getByLabelText("Change binding for Next tab"));
    expect(screen.getByText("press keys…")).toBeInTheDocument();
    // The capture-phase listener stopPropagations — the focus trap never sees
    // this Escape, so only the capture cancels.
    fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
    expect(screen.queryByText("press keys…")).toBeNull();
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument();
    // A second Escape (no capture armed) closes the dialog.
    fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "Settings" })).not.toBeInTheDocument(),
    );
  });

  describe("All settings tab (260823-5r41 — the registry-driven table)", () => {
    it("renders rows from the registry payload grouped by category in registry order (ui:true only)", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-auto_name");

      const dialog = screen.getByRole("dialog", { name: "Settings" });
      // ui:false entries never render a row.
      expect(within(dialog).queryByTestId("setting-row-internal_only")).not.toBeInTheDocument();
      // Rows appear once, in registry order within their category groups, and
      // groups follow the registry's category order (title-cased headers).
      const order = Array.from(
        dialog.querySelectorAll<HTMLElement>(
          '[data-testid^="setting-row-"], [class*="tracking-wider"]',
        ),
      ).map((el) => el.dataset.testid ?? el.textContent);
      expect(order).toEqual([
        "Appearance",
        "setting-row-theme",
        "setting-row-instance_color",
        "setting-row-server_colors",
        "Connectivity",
        "setting-row-ssh_host",
        "Identity",
        "setting-row-instance_name",
        "Behavior",
        "setting-row-auto_name",
        "Advanced",
        "setting-row-tmux_conf",
        "setting-row-log_level",
        "Layout",
        "setting-row-board_order",
        "Kept elsewhere",
      ]);
      // The escape-hatch footer carries the constant config path + copy button.
      expect(screen.getByTestId("settings-config-path-footer")).toHaveTextContent(
        "~/.config/hexokit/config.yaml",
      );
    });

    it("shows read-only browser sidebar values and filters them with registry rows", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      const registry = await screen.findByTestId("setting-row-auto_name");
      expect(registry).toHaveAttribute("data-setting-scope", "host");
      const elsewhere = screen.getByRole("region", { name: "Kept elsewhere" });
      expect(within(elsewhere).getByText("Sidebar open")).toBeInTheDocument();
      expect(within(elsewhere).getByText("Sidebar width")).toBeInTheDocument();
      expect(within(elsewhere).getAllByText("This browser")).toHaveLength(2);
      expect(within(elsewhere).queryByText("Overall zoom")).toBeNull();
      fireEvent.change(screen.getByRole("searchbox", { name: "Search settings" }), { target: { value: "drag" } });
      expect(screen.queryByTestId("setting-row-auto_name")).toBeNull();
      expect(within(elsewhere).queryByText("Sidebar open")).toBeNull();
      expect(within(elsewhere).getByText("Drag the sidebar edge")).toBeInTheDocument();
      expect(screen.queryByText(/No settings match/)).toBeNull();
    });

    it("shows where to change zoom on an older shell that returns a snapshot without live updates", async () => {
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer: {}, view: { zoomLevel: 0.5 } } }),
          set: vi.fn(),
        },
      };
      renderDialog(makeInstanceName(), "all");
      const elsewhere = within(screen.getByRole("region", { name: "Kept elsewhere" }));
      await elsewhere.findByText("viewer.sidebarOpen");
      expect(elsewhere.getByText("Overall zoom")).toBeInTheDocument();
      expect(elsewhere.getByText("View menu")).toBeInTheDocument();
      expect(elsewhere.queryByText(/%/)).not.toBeInTheDocument();
    });

    it("drops Overall zoom from Kept elsewhere once the shell can step its zoom", async () => {
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer: {}, view: { zoomLevel: 0.5 } } }),
          set: vi.fn(),
        },
        view: { onZoomChanged: () => () => {}, change: vi.fn(async () => ({ ok: true })) },
      };
      renderDialog(makeInstanceName(), "all");
      const elsewhere = within(screen.getByRole("region", { name: "Kept elsewhere" }));
      await elsewhere.findByText("viewer.sidebarOpen");
      expect(elsewhere.queryByText("Overall zoom")).not.toBeInTheDocument();
    });

    it.each([
      {
        outcome: "throws",
        register: () => { throw new Error("Zoom listener registration failed"); },
      },
      {
        outcome: "returns without a disposer",
        register: (listener: (level: number) => void) => { listener(0.5); },
      },
    ])("shows the View menu without a percentage when zoom registration $outcome", async ({ register }) => {
      const onZoomChanged = vi.fn(register);
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer: {}, view: { zoomLevel: 0 } } }),
          set: vi.fn(),
        },
        view: { onZoomChanged },
      };
      renderDialog(makeInstanceName(), "all");
      const elsewhere = within(screen.getByRole("region", { name: "Kept elsewhere" }));
      await elsewhere.findByText("viewer.sidebarOpen");
      expect(onZoomChanged).toHaveBeenCalledOnce();
      expect(elsewhere.getByText("Overall zoom")).toBeInTheDocument();
      expect(elsewhere.getByText("View menu")).toBeInTheDocument();
      expect(elsewhere.queryByText(/%/)).not.toBeInTheDocument();
    });

    it("reads the starting shell zoom and follows the dedicated event", async () => {
      let zoomChanged: (level: unknown) => void = () => {};
      let prefsChanged: (prefs: unknown) => void = () => {};
      const set = vi.fn();
      const unsubscribe = vi.fn();
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: {
          get: async () => ({ ok: true, prefs: { viewer: {}, view: { zoomLevel: 0 } } }),
          onChange: (listener: typeof prefsChanged) => { prefsChanged = listener; return () => {}; },
          set,
        },
        view: {
          onZoomChanged: (listener: typeof zoomChanged) => { zoomChanged = listener; return unsubscribe; },
        },
      };
      const { unmount } = renderDialog(makeInstanceName(), "all");
      const elsewhere = within(screen.getByRole("region", { name: "Kept elsewhere" }));
      expect(await elsewhere.findByText("100%")).toBeInTheDocument();
      expect(elsewhere.getByText("Overall zoom").closest("[data-setting-scope]"))
        .toHaveAttribute("data-setting-scope", "app");
      expect(elsewhere.getAllByText("Stored in")).toHaveLength(3);
      act(() => prefsChanged({ viewer: {}, view: { zoomLevel: 1 } }));
      act(() => zoomChanged("0.5"));
      expect(elsewhere.getByText("100%")).toBeInTheDocument();
      act(() => zoomChanged(0.5));
      expect(elsewhere.getByText("110%")).toBeInTheDocument();
      expect(elsewhere.getByText("View menu")).toBeInTheDocument();
      expect(set).not.toHaveBeenCalled();
      unmount();
      expect(unsubscribe).toHaveBeenCalledOnce();
    });

    it("keeps a live zoom update that arrives during the initial snapshot read", async () => {
      let zoomChanged: (level: number) => void = () => {};
      let reply: (snapshot: unknown) => void = () => {};
      const pending = new Promise((resolve) => { reply = resolve; });
      window.runkitShell = {
        version: "test",
        platform: "linux",
        prefs: { get: () => pending, set: vi.fn() },
        view: {
          onZoomChanged: (listener: typeof zoomChanged) => { zoomChanged = listener; return () => {}; },
        },
      };
      renderDialog(makeInstanceName(), "all");
      const elsewhere = within(screen.getByRole("region", { name: "Kept elsewhere" }));
      expect(elsewhere.queryByText(/%/)).not.toBeInTheDocument();
      act(() => zoomChanged(0.5));
      await act(async () => reply({ ok: true, prefs: { viewer: {}, view: { zoomLevel: 0 } } }));
      expect(elsewhere.getByText("110%")).toBeInTheDocument();
    });

    it("search filters rows over key/description/category and hides emptied headers", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-auto_name");

      const search = screen.getByRole("searchbox", { name: "Search settings" });
      fireEvent.change(search, { target: { value: "log" } });
      expect(screen.getByTestId("setting-row-log_level")).toBeInTheDocument();
      expect(screen.queryByTestId("setting-row-auto_name")).not.toBeInTheDocument();
      expect(screen.queryByText("Behavior")).not.toBeInTheDocument();
      expect(screen.getByText("Advanced")).toBeInTheDocument();

      fireEvent.change(search, { target: { value: "zzz-no-match" } });
      expect(screen.queryByTestId("setting-row-log_level")).not.toBeInTheDocument();
      expect(screen.getByText("No settings match “zzz-no-match”")).toBeInTheDocument();
    });

    it("an unknown registry key leaves the tab unfiltered, including after a valid deep link", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      const missing = registrySettingAddress("not-a-real-key");
      function Links() {
        const { openSettings } = useSettingsDialog();
        return (
          <>
            <button onClick={() => openSettings(registrySettingAddress("auto_name"))}>Known setting</button>
            <button onClick={() => openSettings(missing)}>Missing setting</button>
          </>
        );
      }
      renderDialog(makeInstanceName(), missing, <Links />);
      await screen.findByTestId("setting-row-auto_name");
      expect(screen.getByRole("searchbox", { name: "Search settings" })).toHaveValue("");
      expect(screen.queryByText(/No settings match/)).not.toBeInTheDocument();

      fireEvent.click(screen.getByRole("button", { name: "Known setting" }));
      await waitFor(() => expect(screen.getByRole("searchbox", { name: "Search settings" })).toHaveValue("auto_name"));

      fireEvent.click(screen.getByRole("button", { name: "Missing setting" }));
      await waitFor(() => expect(screen.getByRole("searchbox", { name: "Search settings" })).toHaveValue(""));
      await screen.findByTestId("setting-row-auto_name");
      expect(screen.queryByText(/No settings match/)).not.toBeInTheDocument();
    });

    it("the bool control commits postSettings({auto_name: true}) through the seam", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-auto_name");

      const toggle = within(screen.getByTestId("setting-row-auto_name")).getByRole("switch", {
        name: "auto_name",
      });
      expect(toggle).toHaveAttribute("aria-checked", "false");
      fireEvent.click(toggle);
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ auto_name: true }));
      // The row updates optimistically from the seam state.
      await waitFor(() => expect(toggle).toHaveAttribute("aria-checked", "true"));
    });

    it("the instance_color control is the fixed host grid: shows the stored cell and commits canonical cells", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(
        allSettingsFixture().map((e) => (e.key === "instance_color" ? { ...e, value: "blue-2" } : e)),
      );
      vi.mocked(NULL_ACCENT.setColor).mockClear();
      renderDialog(makeInstanceName(), "all");
      const row = await screen.findByTestId("setting-row-instance_color");

      fireEvent.click(within(row).getByRole("button", { name: "Set instance_color" }));
      const grid = await screen.findByRole("radiogroup");
      expect(within(grid).getAllByRole("radio")).toHaveLength(53);
      expect(within(grid).getByRole("radio", { name: "blue, mid-light" })).toHaveAttribute("aria-checked", "true");

      fireEvent.click(within(grid).getByRole("radio", { name: "teal, dark" }));
      await waitFor(() => expect(NULL_ACCENT.setColor).toHaveBeenCalledWith("teal-4"));
    });

    it("the enum control offers the entry's options and commits the pick", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-log_level");

      const select = within(screen.getByTestId("setting-row-log_level")).getByRole("combobox", {
        name: "log_level",
      }) as HTMLSelectElement;
      expect(Array.from(select.options).map((o) => o.value)).toEqual(["info", "debug"]);
      expect(select.value).toBe("info");
      fireEvent.change(select, { target: { value: "debug" } });
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ log_level: "debug" }));
    });

    it("the theme mode select commits the per-mode slot id, never the mode word (real ThemeProvider)", async () => {
      // Regression cover for the mode→slot-id mapping: setTheme("dark"/"light")
      // would hit the context's unknown-id branch and persist theme:"system".
      // renderDialog mounts the REAL ThemeProvider, so postSettings sees the
      // actual setThemePreference payloads.
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      const themeSelect = (await screen.findByTestId("setting-row-theme")).querySelector(
        "select",
      ) as HTMLSelectElement;

      // Local-storage defaults: themeDark=default-dark, themeLight=default-light.
      fireEvent.change(themeSelect, { target: { value: "dark" } });
      await waitFor(() =>
        expect(postSettings).toHaveBeenCalledWith({ theme: "default-dark", theme_dark: "default-dark" }),
      );
      expect(postSettings).not.toHaveBeenCalledWith({ theme: "dark" });

      fireEvent.change(themeSelect, { target: { value: "light" } });
      await waitFor(() =>
        expect(postSettings).toHaveBeenCalledWith({ theme: "default-light", theme_light: "default-light" }),
      );
      expect(postSettings).not.toHaveBeenCalledWith({ theme: "light" });

      fireEvent.change(themeSelect, { target: { value: "system" } });
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ theme: "system" }));
    });

    it("the theme select falls back to the registry default (no commit) for an out-of-list named preference", async () => {
      // A stored named-theme preference is legal for the key but not an enum
      // option — the select must render the default, never a blank value.
      vi.mocked(getThemePreference).mockResolvedValue({
        theme: "default-dark",
        themeDark: "default-dark",
        themeLight: "default-light",
      });
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      const themeSelect = (await screen.findByTestId("setting-row-theme")).querySelector(
        "select",
      ) as HTMLSelectElement;
      await waitFor(() => expect(themeSelect.value).toBe("system"));
      // …without rewriting the stored preference.
      expect(postSettings).not.toHaveBeenCalledWith(expect.objectContaining({ theme: "system" }));
    });

    it("the modified dot tracks a context-backed key through the seam across toggle and reset (A-009)", async () => {
      // Structural R9 cover: the dot derives from settingValue, the same read
      // path as the control — a context write (no updateEntryValue involved)
      // flips it, and the reset flips it back. The previous test's provider can
      // leave a named-theme preference in localStorage; settle THIS provider on
      // system first (the fixture stores system) so the dot starts unmodified.
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-theme");
      const themeSelect = () =>
        screen.getByTestId("setting-row-theme").querySelector("select") as HTMLSelectElement;
      const dot = () => screen.getByTestId("modified-theme").className;

      // Drive to the fixture's stored value before asserting — a leaked
      // named-theme preference from the previous test resolves away on the
      // first user pick.
      fireEvent.change(themeSelect(), { target: { value: "dark" } });
      await waitFor(() => expect(dot()).toContain("bg-accent"));
      await waitFor(() =>
        expect(postSettings).toHaveBeenCalledWith({ theme: "default-dark", theme_dark: "default-dark" }),
      );

      fireEvent.change(themeSelect(), { target: { value: "system" } });
      await waitFor(() => expect(dot()).toContain("bg-transparent"));
    });

    it("the string control commits a trimmed patch on Enter and null when cleared", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      const input = (await screen.findByTestId("setting-row-ssh_host")).querySelector(
        "input",
      ) as HTMLInputElement;

      fireEvent.change(input, { target: { value: "user@host " } });
      fireEvent.keyDown(input, { key: "Enter" });
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ ssh_host: "user@host" }));

      fireEvent.change(input, { target: { value: "  " } });
      fireEvent.blur(input);
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ ssh_host: null }));
    });

    it("the modified dot tracks value-vs-default (a null unset scalar ≈ its empty default)", async () => {
      // The stored theme id rides the real ThemeProvider via the API preference.
      vi.mocked(getThemePreference).mockResolvedValue({
        theme: "default-dark",
        themeDark: "default-dark",
        themeLight: "default-light",
      });
      vi.mocked(getSettingsEntries).mockResolvedValue([
        allEntry({ key: "theme", kind: "enum", default: "system", options: ["system"], value: "default-dark" }),
        allEntry({ key: "ssh_host", kind: "string" }),
        allEntry({ key: "log_level", kind: "enum", default: "info", options: ["info"], value: "info" }),
        allEntry({ key: "auto_name", kind: "bool", default: "false", value: true }),
      ]);
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-theme");

      const cls = (key: string) => screen.getByTestId(`modified-${key}`).className;
      expect(cls("theme")).toContain("bg-accent");
      expect(cls("auto_name")).toContain("bg-accent");
      // Unset scalar (null value, "" default) and stored-equals-default are unmodified.
      expect(cls("ssh_host")).toContain("bg-transparent");
      expect(cls("log_level")).toContain("bg-transparent");
    });

    it("live:false rows carry the restart badge; live rows (auto_name) carry none", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-auto_name");

      expect(screen.getByTestId("restart-badge-log_level")).toHaveTextContent("requires restart");
      expect(screen.getByTestId("restart-badge-tmux_conf")).toBeInTheDocument();
      expect(screen.queryByTestId("restart-badge-auto_name")).not.toBeInTheDocument();
      expect(screen.queryByTestId("restart-badge-ssh_host")).not.toBeInTheDocument();
    });

    it("map/list rows render read-only summaries (no editable control)", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue([
        allEntry({
          key: "server_colors",
          kind: "map",
          default: "{}",
          description: "Per-server colors",
          category: "appearance",
          value: { alpha: "#123456", beta: "#654321" },
        }),
        allEntry({
          key: "board_order",
          kind: "list",
          default: "[]",
          description: "Pinned board order",
          category: "layout",
          value: ["work", "play"],
        }),
      ]);
      renderDialog(makeInstanceName(), "all");
      const colorsRow = await screen.findByTestId("setting-row-server_colors");
      expect(colorsRow).toHaveTextContent("2 entries");
      expect(colorsRow).toHaveTextContent("color picker in the sidebar");
      expect(colorsRow.querySelector("input,select,button")).toBeNull();

      const orderRow = screen.getByTestId("setting-row-board_order");
      expect(orderRow).toHaveTextContent("work → play");
      expect(orderRow).toHaveTextContent("board sidebar");
      expect(orderRow.querySelector("input,select,button")).toBeNull();
      // Non-default values still earn the modified dot on read-only rows.
      expect(screen.getByTestId("modified-server_colors").className).toContain("bg-accent");
      expect(screen.getByTestId("modified-board_order").className).toContain("bg-accent");
    });

    it("the escape-hatch copy button writes the constant path to the clipboard and confirms", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("settings-config-path-footer");

      const button = screen.getByRole("button", { name: "Copy config path" });
      fireEvent.click(button);
      await waitFor(() =>
        expect(copyToClipboard).toHaveBeenCalledWith("~/.config/hexokit/config.yaml"),
      );
      await waitFor(() => expect(button).toHaveTextContent("Copied"));
    });

    it("the General curated auto_name row commits the same patch as its table row (one seam)", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "general");
      await waitFor(() => expect(getSettingsEntries).toHaveBeenCalled());

      const curated = screen.getByRole("switch", { name: "Auto-name tabs" });
      expect(curated).toHaveAttribute("aria-checked", "false");
      fireEvent.click(curated);
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ auto_name: true }));

      // The one-seam drift guard: the table row reflects the curated write
      // with no refetch.
      selectTab("All settings");
      const tableToggle = within(screen.getByTestId("setting-row-auto_name")).getByRole("switch", {
        name: "auto_name",
      });
      expect(tableToggle).toHaveAttribute("aria-checked", "true");

      fireEvent.click(tableToggle);
      await waitFor(() => expect(postSettings).toHaveBeenCalledWith({ auto_name: false }));
      // … and the curated row reads the same seam state on the way back.
      selectTab("General");
      await waitFor(() =>
        expect(screen.getByRole("switch", { name: "Auto-name tabs" })).toHaveAttribute(
          "aria-checked",
          "false",
        ),
      );
    });

    it("a curated instance-name edit in Hosts is visible to the table row (the R12 drift guard)", async () => {
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialogLiveName("hosts");
      await waitFor(() => expect(getSettingsEntries).toHaveBeenCalled());

      // Edit from the self row Edit modal — the seam's context-routed write.
      const selfRow = screen.getByTestId("self-host-row");
      fireEvent.click(within(selfRow).getByRole("button", { name: "Edit" }));
      const editDialog = screen.getByRole("dialog", { name: "Edit host" });
      const input = within(editDialog).getByRole("textbox", { name: "Name" });
      fireEvent.change(input, { target: { value: "my-box" } });
      fireEvent.click(within(editDialog).getByRole("button", { name: "Save" }));

      // The table row shows the edit without a refetch, and the modified dot
      // tracks the same seam state (value ≠ "" default).
      selectTab("All settings");
      const row = await screen.findByTestId("setting-row-instance_name");
      await waitFor(() =>
        expect((row.querySelector("input") as HTMLInputElement).value).toBe("my-box"),
      );
      expect(screen.getByTestId("modified-instance_name").className).toContain("bg-accent");

      // Clearing from the table row routes back through the context setter and
      // the dot returns to unmodified.
      const tableInput = row.querySelector("input") as HTMLInputElement;
      fireEvent.change(tableInput, { target: { value: "" } });
      fireEvent.blur(tableInput);
      await waitFor(() =>
        expect(screen.getByTestId("modified-instance_name").className).toContain("bg-transparent"),
      );
    });

    it("a rejected write surfaces inline on the row without clobbering the stored value", async () => {
      vi.mocked(postSettings).mockRejectedValue(new Error("auto_name must be a boolean"));
      vi.mocked(getSettingsEntries).mockResolvedValue(allSettingsFixture());
      renderDialog(makeInstanceName(), "all");
      await screen.findByTestId("setting-row-auto_name");

      const toggle = within(screen.getByTestId("setting-row-auto_name")).getByRole("switch", {
        name: "auto_name",
      });
      fireEvent.click(toggle);
      await waitFor(() =>
        expect(
          within(screen.getByTestId("setting-row-auto_name")).getByRole("alert"),
        ).toHaveTextContent("auto_name must be a boolean"),
      );
      // No optimistic update survived the rejection.
      expect(toggle).toHaveAttribute("aria-checked", "false");
      await waitFor(() => expect(toggle).not.toBeDisabled());
    });
  });
});
