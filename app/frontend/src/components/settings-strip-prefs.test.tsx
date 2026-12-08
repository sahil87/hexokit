import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SettingsAppPrefs } from "./settings-strip-prefs";
import { InstanceAccentValueProvider, type InstanceAccent } from "@/contexts/instance-accent-context";
import { hostColorCell } from "@/lib/host-colors";
import type { StripPrefsState } from "@/hooks/use-strip-prefs";

function prefsFixture(overrides: Partial<StripPrefsState> = {}): StripPrefsState {
  return {
    effect: "glow",
    motion: "slide",
    glint: true,
    appliedMotion: "slide",
    appliedGlint: true,
    canSet: true,
    setEffect: vi.fn(),
    setMotion: vi.fn(),
    setGlint: vi.fn(),
    ...overrides,
  };
}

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

const STREAK = hostColorCell("blue-4")!.hex;

function renderPrefs(prefs: StripPrefsState = prefsFixture(), stripeHex: string = STREAK): void {
  render(
    <InstanceAccentValueProvider value={accent(stripeHex)}>
      <SettingsAppPrefs prefs={prefs} />
    </InstanceAccentValueProvider>,
  );
}

function activePreviewSquares(stripeHex: string): HTMLElement[] {
  renderPrefs(prefsFixture(), stripeHex);
  const group = screen.getByRole("group", { name: "Host strip effect" });
  return Array.from(group.querySelectorAll<HTMLElement>(".rk-strip-sq-on"));
}

afterEach(cleanup);

describe("SettingsAppPrefs", () => {
  it("marks both Titlebar settings with the app scope and shows their keys", () => {
    activePreviewSquares(STREAK);
    for (const key of ["strip.effect", "strip.motion", "strip.glint"]) {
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
    for (const square of activePreviewSquares(STREAK)) {
      expect(square.style.getPropertyValue("--rk-sq-outline")).toBe("");
    }
  });
});

describe("SettingsAppPrefs effect grid", () => {
  const EFFECT_CARDS: readonly [string, string][] = [
    ["Glow", "Radial light on the active square"],
    ["Livery", "Colour panel with a slanted cut"],
    ["Halftone", "Dot grids thinning outwards"],
    ["Hex mesh", "Honeycomb fading from the square"],
    ["Scanlines", "Scanlines fading across"],
    ["Edge light", "Light rising from the bottom edge"],
    ["Harlequin", "Diamond lattice in two tones"],
    ["Rays", "Light rays fanning from the square"],
    ["Flat", "Even fill across the band"],
  ];

  it("renders nine cards in display order with their labels and notes", () => {
    renderPrefs();
    const group = screen.getByRole("group", { name: "Host strip effect" });
    const cards = group.querySelectorAll("button");
    expect(cards).toHaveLength(9);
    expect(Array.from(cards).map((c) => c.getAttribute("data-effect"))).toEqual([
      "glow", "livery", "halftone", "hex", "scan", "edge", "harlequin", "rays", "flat",
    ]);
    for (const [label, note] of EFFECT_CARDS) {
      expect(screen.getByRole("button", { name: label})).toBeInTheDocument();
      expect(screen.getByText(note)).toBeInTheDocument();
    }
  });

  it("roving arrow keys traverse all nine cards, ending on Flat", () => {
    renderPrefs();
    const glow = screen.getByRole("button", { name: "Glow"});
    glow.focus();
    for (let i = 0; i < 8; i++) fireEvent.keyDown(document.activeElement!, { key: "ArrowRight" });
    expect(screen.getByRole("button", { name: "Flat"})).toHaveFocus();
    fireEvent.keyDown(document.activeElement!, { key: "ArrowRight" });
    expect(screen.getByRole("button", { name: "Flat"})).toHaveFocus(); // clamped
    fireEvent.keyDown(document.activeElement!, { key: "ArrowLeft" });
    expect(screen.getByRole("button", { name: "Rays"})).toHaveFocus();
  });
});

describe("SettingsAppPrefs on-switch row", () => {
  it("renders five motion chips with Slide marked default, and no sweep chip", () => {
    renderPrefs();
    const group = screen.getByRole("group", { name: "On switch" });
    const chips = group.querySelectorAll("button");
    expect(Array.from(chips).map((c) => c.getAttribute("aria-label"))).toEqual([
      "Cut", "Fade", "Slide", "Flash", "Wipe",
    ]);
    const slide = screen.getByRole("button", { name: "Slide"});
    expect(slide).toHaveAttribute("aria-pressed", "true");
    expect(slide.textContent).toContain("default");
    expect(screen.queryByRole("button", { name: /sweep/i })).not.toBeInTheDocument();
  });

  it("a stored legacy sweep (resolved slide + glint on) shows Slide pressed and Glint checked", () => {
    renderPrefs(prefsFixture({ motion: "slide", glint: true }));
    expect(screen.getByRole("button", { name: "Slide"})).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByLabelText(/Glint highlight/)).toBeChecked();
  });

  it("picking a chip writes the motion through the shell", () => {
    const prefs = prefsFixture();
    renderPrefs(prefs);
    fireEvent.click(screen.getByRole("button", { name: "Wipe"}));
    expect(prefs.setMotion).toHaveBeenCalledWith("wipe");
  });

  it("the Glint highlight checkbox shows the help text and toggles through setGlint", () => {
    const off = prefsFixture({ glint: false });
    renderPrefs(off);
    const box = screen.getByLabelText(/Glint highlight/);
    expect(box).not.toBeChecked();
    expect(screen.getByText(/One highlight crosses the band on every switch/)).toBeInTheDocument();
    fireEvent.click(box);
    expect(off.setGlint).toHaveBeenCalledWith(true);
    cleanup();
    const on = prefsFixture({ glint: true });
    renderPrefs(on);
    fireEvent.click(screen.getByLabelText(/Glint highlight/));
    expect(on.setGlint).toHaveBeenCalledWith(false);
  });
});
