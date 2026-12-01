import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { HostColorControl } from "./settings-host-color";
import { ThemeProvider } from "@/contexts/theme-context";
import { InstanceAccentValueProvider, type InstanceAccent } from "@/contexts/instance-accent-context";
import { hostColorCell } from "@/lib/host-colors";
import type { ShellServer } from "@/lib/shell";

vi.mock("@/api/client", () => ({
  getThemePreference: vi.fn().mockRejectedValue(new Error("no API in test")),
  setThemePreference: vi.fn().mockResolvedValue(undefined),
}));

let shellServers: ShellServer[] = [];
vi.mock("@/hooks/use-shell-servers", () => ({
  useShellServers: () => shellServers,
}));

function accent(overrides: Partial<InstanceAccent> = {}): InstanceAccent {
  return {
    color: null,
    isExplicit: false,
    stripeHex: null,
    washHex: null,
    titlebarHex: null,
    setColor: vi.fn(),
    ...overrides,
  };
}

function renderControl(value: InstanceAccent) {
  return render(
    <ThemeProvider>
      <InstanceAccentValueProvider value={value}>
        <HostColorControl />
      </InstanceAccentValueProvider>
    </ThemeProvider>,
  );
}

beforeEach(() => {
  shellServers = [];
  vi.stubGlobal("matchMedia", vi.fn().mockReturnValue({
    matches: true,
    media: "(prefers-color-scheme: dark)",
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    onchange: null,
    dispatchEvent: vi.fn(),
  }));
});

afterEach(() => {
  cleanup();
  delete window.runkitShell;
  vi.unstubAllGlobals();
});

describe("HostColorControl", () => {
  it("shows a one-host browser preview, resolves aliases, and writes canonical cells", () => {
    const setColor = vi.fn();
    renderControl(accent({ color: "blue-light", isExplicit: true, setColor }));
    expect(screen.getByRole("radio", { name: "blue, mid-light" })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("host-strip-preview").children).toHaveLength(1);
    fireEvent.click(screen.getByRole("radio", { name: "blue, mid-dark" }));
    expect(setColor).toHaveBeenCalledWith("blue-3");
    fireEvent.click(screen.getByRole("radio", { name: "None" }));
    expect(setColor).toHaveBeenCalledWith(null);
  });

  it("previews every shell host and advises only on the exact occupied cell", () => {
    window.runkitShell = { version: "1", platform: "linux" };
    const blue = hostColorCell("blue-2")!;
    shellServers = [
      { id: "self", name: "self", url: "", active: true, current: true },
      { id: "lab", name: "lab", url: "", active: false, accentColor: blue.hex },
    ];
    renderControl(accent({ color: "blue-2", isExplicit: true }));
    expect(screen.getByTestId("host-strip-preview").children).toHaveLength(2);
    expect(screen.getByRole("radio", { name: "blue, mid-light, used by lab" })).toHaveTextContent("2");
    expect(screen.getByRole("status")).toHaveTextContent("Same color as lab");
    expect(screen.getByRole("radio", { name: "blue, mid-dark" })).toHaveAttribute("aria-checked", "false");
  });
});
