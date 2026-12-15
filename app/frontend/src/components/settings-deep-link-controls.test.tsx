import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import type { FabAgentPreset } from "@/api/client";
import type { PaletteAction } from "@/components/command-palette";
import { TestSettingsDialogProvider } from "@/test-utils/settings-dialog";
import { serializeSettingsAddress, SETTINGS_PLACES, type SettingsAddressInput } from "@/lib/settings-address";
import { buildPresetSettingsActions } from "@/lib/palette/agent-presets-settings";

// Visible in-context controls must emit the same Settings place as their
// palette twins. Each test clicks the real control under the test Settings
// provider and compares the emitted `settings` value with the palette's.

const PRESETS: FabAgentPreset[] = [
  { name: "claude", source: "shipped" },
  { name: "night-shift", source: "user" },
];

vi.mock("@/hooks/use-agent-preset-list", () => ({
  useAgentPresetList: () => PRESETS,
}));
vi.mock("@/hooks/use-machine-agent-preset-info", () => ({
  useMachineAgentPresetInfo: () => ({ machineDefault: "claude" }),
}));
vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => vi.fn(),
}));
vi.mock("@/api/client", async (importActual) => ({
  ...(await importActual<typeof import("@/api/client")>()),
  getThemePreference: vi.fn().mockRejectedValue(new Error("no API in test")),
  setThemePreference: vi.fn().mockResolvedValue(undefined),
  getDaemonAutostart: vi.fn().mockResolvedValue({ supported: true, summary: "on (boot)", platform: "linux" }),
}));

import { AgentPresetLine } from "@/components/sidebar/agent-preset-card";
import { HostSwatchPopover } from "@/components/host-swatch-popover";
import { SystemCard } from "@/components/system-card";
import { ThemeSelector } from "@/components/theme-selector";
import { ThemeProvider } from "@/contexts/theme-context";
import { StandaloneSessionContextProvider } from "@/contexts/session-context";
import { ToastProvider } from "@/components/toast";

let emitted: string | undefined;

function renderWithSettings(node: ReactNode) {
  emitted = undefined;
  return render(
    <ToastProvider>
      <TestSettingsDialogProvider onSearchChange={(search) => { emitted = search.settings; }}>
        {node}
      </TestSettingsDialogProvider>
    </ToastProvider>,
  );
}

/** The place a palette preset entry opens, through the shipped builder. */
async function palettePresetPlace(id: string, presetName?: string): Promise<string> {
  let opened: string | undefined;
  const actions = buildPresetSettingsActions({
    open: (input: SettingsAddressInput) => { opened = serializeSettingsAddress(input); },
    load: async () => PRESETS,
    available: true,
  });
  const action = actions.find((entry: PaletteAction) => entry.id === id);
  if (presetName === undefined) {
    action?.onSelect();
  } else {
    const source = action?.subList?.rows;
    const rows: PaletteAction[] = typeof source === "function" ? await source() : source ?? [];
    rows.find((row) => row.label === presetName)?.onSelect();
  }
  if (opened === undefined) throw new Error(`palette entry ${id} opened nothing`);
  return opened;
}

beforeEach(() => {
  vi.stubGlobal("matchMedia", vi.fn().mockReturnValue({
    matches: true,
    media: "(prefers-color-scheme: dark)",
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(),
    onchange: null,
  }));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("in-context Settings links match their palette twins", () => {
  it("the card's preset name opens the same place as Settings: Edit agent preset…", async () => {
    renderWithSettings(<AgentPresetLine own="night-shift" />);
    fireEvent.click(screen.getByRole("button", { name: /Edit agent preset night-shift/ }));
    expect(emitted).toBe(await palettePresetPlace("settings-edit-agent-preset", "night-shift"));
  });

  it("the card's opt-out (none) opens the Presets list, the same place as Settings: Agent presets", async () => {
    renderWithSettings(<AgentPresetLine own="none" />);
    fireEvent.click(screen.getByRole("button", { name: /Edit agent preset none/ }));
    expect(emitted).toBe(await palettePresetPlace("settings-agent-presets"));
    expect(emitted).toBe(serializeSettingsAddress(SETTINGS_PLACES.agentPresets));
  });

  it("the theme selector's Theme settings footer opens the theme row and closes the selector", () => {
    renderWithSettings(
      <ThemeProvider>
        <ThemeSelector />
      </ThemeProvider>,
    );
    act(() => {
      document.dispatchEvent(new CustomEvent("theme-selector:open"));
    });
    fireEvent.click(screen.getByRole("button", { name: "Theme settings" }));
    expect(screen.queryByTestId("theme-selector-overlay")).not.toBeInTheDocument();
    expect(emitted).toBe(serializeSettingsAddress(SETTINGS_PLACES.theme));
  });

  it("the System card's autostart Settings link opens the autostart row", async () => {
    renderWithSettings(
      <StandaloneSessionContextProvider
        value={{ daemonVersion: "3.9.1", daemonStarted: null, daemonPort: null, sessionsByServer: new Map() }}
      >
        <SystemCard />
      </StandaloneSessionContextProvider>,
    );
    await waitFor(() => expect(screen.getByTestId("system-card-autostart")).toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    expect(emitted).toBe(serializeSettingsAddress(SETTINGS_PLACES.autostart));
  });

  it("HostSwatchPopover's More in Settings link opens the hostColor row", () => {
    const onClose = vi.fn();
    renderWithSettings(
      <ThemeProvider>
        <HostSwatchPopover onSelect={vi.fn()} onClose={onClose} />
      </ThemeProvider>,
    );
    fireEvent.click(screen.getByRole("button", { name: "More in Settings" }));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(emitted).toBe(serializeSettingsAddress(SETTINGS_PLACES.hostColor));
  });
});
