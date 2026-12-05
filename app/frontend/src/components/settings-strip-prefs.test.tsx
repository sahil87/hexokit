import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SettingsAppPrefs } from "./settings-strip-prefs";
import { InstanceAccentValueProvider, type InstanceAccent } from "@/contexts/instance-accent-context";
import { hostColorCell } from "@/lib/host-colors";

const prefs = {
  effect: "glow",
  motion: "slide",
  appliedMotion: "slide",
  canSet: true,
  setEffect: vi.fn(),
  setMotion: vi.fn(),
} satisfies import("@/hooks/use-strip-prefs").StripPrefsState;

vi.mock("@/contexts/theme-context", () => ({
  useTheme: () => ({ theme: { palette: {}, category: "light" } }),
}));

// A white chrome makes the light cells low-contrast, independent of the theme catalog.
vi.mock("@/themes", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/themes")>()),
  deriveUIColors: () => ({ bgChrome: "#ffffff" }),
}));

function accent(stripeHex: string): InstanceAccent {
  return { color: null, isExplicit: true, stripeHex, washHex: null, titlebarHex: null, setColor: vi.fn() };
}

function activePreviewSquares(stripeHex: string): HTMLElement[] {
  render(
    <InstanceAccentValueProvider value={accent(stripeHex)}>
      <SettingsAppPrefs prefs={prefs} />
    </InstanceAccentValueProvider>,
  );
  const group = screen.getByRole("group", { name: "Host strip effect" });
  return Array.from(group.querySelectorAll<HTMLElement>(".rk-strip-sq-on"));
}

afterEach(cleanup);

describe("SettingsAppPrefs", () => {
  it("marks both Titlebar settings with the app scope and shows their keys", () => {
    activePreviewSquares(hostColorCell("blue-4")!.hex);
    for (const key of ["strip.effect", "strip.motion"]) {
      expect(screen.getByText(key).closest("[data-setting-scope]")).toHaveAttribute("data-setting-scope", "app");
    }
  });

  it("outlines a low-contrast active square against the chrome", () => {
    const squares = activePreviewSquares(hostColorCell("slate-1")!.hex);
    expect(squares.length).toBeGreaterThan(0);
    for (const square of squares) {
      expect(square.style.getPropertyValue("--rk-sq-outline")).toBe("inset 0 0 0 1px rgba(0,0,0,.35)");
    }
  });

  it("leaves a high-contrast active square without an outline", () => {
    for (const square of activePreviewSquares(hostColorCell("blue-4")!.hex)) {
      expect(square.style.getPropertyValue("--rk-sq-outline")).toBe("");
    }
  });
});
