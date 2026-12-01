import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, render, screen, cleanup, waitFor, fireEvent } from "@testing-library/react";
import { ThemeProvider } from "@/contexts/theme-context";
import { ToastProvider } from "@/components/toast";
import { InstanceAccentProvider, useInstanceAccent } from "./instance-accent-context";
import { readInstanceColorEcho, writeInstanceColorEcho, deriveAccentHexes } from "@/instance-accent";
import { DEFAULT_DARK_THEME } from "@/themes";

// Mock the API client module so no real HTTP calls happen in tests.
vi.mock("@/api/client", () => ({
  getThemePreference: vi.fn().mockRejectedValue(new Error("no API in test")),
  setThemePreference: vi.fn().mockResolvedValue(undefined),
  getInstanceColor: vi.fn(),
  initInstanceColor: vi.fn(),
  setInstanceColor: vi.fn().mockResolvedValue(undefined),
}));
import { getInstanceColor, initInstanceColor, setInstanceColor } from "@/api/client";

function mockMatchMedia() {
  vi.stubGlobal(
    "matchMedia",
    vi.fn().mockReturnValue({
      matches: true,
      media: "(prefers-color-scheme: dark)",
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      onchange: null,
      dispatchEvent: vi.fn(),
    }),
  );
}

function Probe({ prefix = "" }: { prefix?: string }) {
  const a = useInstanceAccent();
  return (
    <div>
      <span data-testid={`${prefix}color`}>{String(a.color)}</span>
      <span data-testid={`${prefix}explicit`}>{String(a.isExplicit)}</span>
      <span data-testid={`${prefix}stripe`}>{String(a.stripeHex)}</span>
      <span data-testid={`${prefix}wash`}>{String(a.washHex)}</span>
      <button onClick={() => a.setColor("5")}>pick5</button>
      <button onClick={() => a.setColor(null)}>clear</button>
    </div>
  );
}

function renderProvider() {
  return render(
    <ThemeProvider>
      <ToastProvider>
        <InstanceAccentProvider>
          <Probe />
        </InstanceAccentProvider>
      </ToastProvider>
    </ThemeProvider>,
  );
}

beforeEach(() => {
  localStorage.clear();
  mockMatchMedia();
  document.head.innerHTML = '<meta name="theme-color" content="#0f1117" />';
  vi.mocked(getInstanceColor).mockReset();
  vi.mocked(initInstanceColor).mockReset();
  vi.mocked(initInstanceColor).mockImplementation(async (color) => color);
  vi.mocked(setInstanceColor).mockClear();
  vi.mocked(setInstanceColor).mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  localStorage.clear();
  document.head.innerHTML = "";
});

describe("InstanceAccentProvider resolution chain", () => {
  it("explicit setting wins over the localStorage echo", async () => {
    writeInstanceColorEcho({ value: "2", hex: "#00ff00" });
    vi.mocked(getInstanceColor).mockResolvedValue("5");

    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("5"));
    expect(screen.getByTestId("explicit").textContent).toBe("true");
    expect(screen.getByTestId("stripe").textContent).toMatch(/^#[0-9a-f]{6}$/i);
    // Echo rewritten with the authoritative value.
    await waitFor(() => expect(readInstanceColorEcho()?.value).toBe("5"));
    // Meta carries the subtle titlebar blend (mock parity) — NOT the full-hue
    // stripe hex — and the echo's hex matches it for the pre-paint script.
    const meta = document.querySelector('meta[name="theme-color"]');
    const titlebarHex = deriveAccentHexes("5", DEFAULT_DARK_THEME)?.titlebarHex;
    expect(meta?.getAttribute("content")).toBe(titlebarHex);
    expect(meta?.getAttribute("content")).not.toBe(screen.getByTestId("stripe").textContent);
    expect(readInstanceColorEcho()?.hex).toBe(meta?.getAttribute("content"));
  });

  it("keeps a colorless browser host unset when no explicit color is set", async () => {
    vi.mocked(getInstanceColor).mockResolvedValue(null);

    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("null"));
    expect(screen.getByTestId("explicit").textContent).toBe("false");
    expect(screen.getByTestId("stripe").textContent).toBe("null");
    expect(screen.getByTestId("wash").textContent).toBe("null");
  });

  it("seeds the first paint from the echo while the fetch is pending", async () => {
    writeInstanceColorEcho({ value: "3", hex: "#aabb00" });
    vi.mocked(getInstanceColor).mockReturnValue(new Promise(() => {}));

    renderProvider();
    expect(screen.getByTestId("color").textContent).toBe("3");
    expect(screen.getByTestId("explicit").textContent).toBe("false");
  });

  it("clears a stale echo once the fetch resolves to no explicit color", async () => {
    writeInstanceColorEcho({ value: "3", hex: "#aabb00" });
    vi.mocked(getInstanceColor).mockResolvedValue(null);

    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("null"));
    expect(screen.getByTestId("stripe").textContent).toBe("null");
    await waitFor(() => expect(readInstanceColorEcho()).toBeNull());
  });
});

describe("InstanceAccentProvider setColor", () => {
  it("persists a pick through the API and flips to explicit", async () => {
    vi.mocked(getInstanceColor).mockResolvedValue(null);

    renderProvider();
    await waitFor(() => expect(screen.getByTestId("explicit").textContent).toBe("false"));

    fireEvent.click(screen.getByText("pick5"));
    expect(screen.getByTestId("color").textContent).toBe("5");
    expect(screen.getByTestId("explicit").textContent).toBe("true");
    await waitFor(() => expect(setInstanceColor).toHaveBeenCalledWith("5"));
  });

  it("keeps a pick made before a slow initial read resolves to a stale value", async () => {
    let resolveRead: (color: string | null) => void = () => {};
    vi.mocked(getInstanceColor).mockReturnValue(new Promise((resolve) => { resolveRead = resolve; }));

    renderProvider();
    fireEvent.click(screen.getByText("pick5"));
    expect(screen.getByTestId("color").textContent).toBe("5");
    await act(async () => resolveRead("4"));

    expect(screen.getByTestId("color").textContent).toBe("5");
    expect(screen.getByTestId("explicit").textContent).toBe("true");
    await waitFor(() => expect(readInstanceColorEcho()?.value).toBe("5"));
    expect(setInstanceColor).toHaveBeenCalledWith("5");
  });

  it("keeps a pick made before the initial read fails", async () => {
    let rejectRead: (error: Error) => void = () => {};
    vi.mocked(getInstanceColor).mockReturnValue(new Promise((_, reject) => { rejectRead = reject; }));

    renderProvider();
    fireEvent.click(screen.getByText("pick5"));
    await act(async () => rejectRead(new Error("offline")));

    expect(screen.getByTestId("color").textContent).toBe("5");
    expect(screen.getByTestId("explicit").textContent).toBe("true");
  });

  it("clearing removes the accent entirely without reload", async () => {
    vi.mocked(getInstanceColor).mockResolvedValue("5");

    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("5"));

    fireEvent.click(screen.getByText("clear"));
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("null"));
    expect(screen.getByTestId("explicit").textContent).toBe("false");
    expect(screen.getByTestId("stripe").textContent).toBe("null");
    expect(setInstanceColor).toHaveBeenCalledWith(null);
    await waitFor(() => expect(readInstanceColorEcho()).toBeNull());
  });
});

// Fixed cells render identically in the shell; the theme-color meta stays
// neutral chrome under any strip effect but Flat.
describe("InstanceAccentProvider in the desktop shell", () => {
  afterEach(() => {
    delete window.runkitShell;
  });

  function shellWithPrefs(effect: string) {
    window.runkitShell = {
      version: "1.0.0",
      platform: "linux",
      prefs: {
        get: () => Promise.resolve({ ok: true, prefs: { strip: { effect, motion: "slide" } } }),
        set: () => Promise.resolve({ ok: true }),
      },
    };
  }

  const meta = () => document.querySelector('meta[name="theme-color"]')?.getAttribute("content");

  it("resolves an alias to its exact fixed cell without rewriting it", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    vi.mocked(getInstanceColor).mockResolvedValue("1+3");
    renderProvider();
    const orange = deriveAccentHexes("1+3", DEFAULT_DARK_THEME)?.stripeHex;
    await waitFor(() => expect(screen.getByTestId("stripe").textContent).toBe(orange));
    expect(orange).toBe("#ca6800");
    expect(screen.getByTestId("color").textContent).toBe("1+3");
    expect(setInstanceColor).not.toHaveBeenCalled();
  });

  it("outside the shell resolves the same fixed cell", async () => {
    vi.mocked(getInstanceColor).mockResolvedValue("1+3");
    renderProvider();
    const orange = deriveAccentHexes("1+3", DEFAULT_DARK_THEME)?.stripeHex;
    await waitFor(() => expect(screen.getByTestId("stripe").textContent).toBe(orange));
  });

  it("assigns one random fixed cell after an authoritative colorless read", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    vi.spyOn(Math, "random").mockReturnValue(0.5);
    vi.mocked(getInstanceColor).mockResolvedValue(null);
    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("cyan-3"));
    expect(initInstanceColor).toHaveBeenCalledTimes(1);
    expect(initInstanceColor).toHaveBeenCalledWith("cyan-3");
    expect(setInstanceColor).not.toHaveBeenCalled();
  });

  it("issues a user pick after an in-flight automatic write so the user value persists", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    vi.spyOn(Math, "random").mockReturnValue(0.5);
    vi.mocked(getInstanceColor).mockResolvedValue(null);
    let releaseAuto!: () => void;
    const autoGate = new Promise<void>((resolve) => { releaseAuto = resolve; });
    let persisted: string | null = null;
    vi.mocked(initInstanceColor).mockImplementation(async (color) => {
      await autoGate;
      persisted = color;
      return color;
    });
    vi.mocked(setInstanceColor).mockImplementation(async (color) => {
      persisted = color;
    });
    renderProvider();
    await waitFor(() => expect(initInstanceColor).toHaveBeenCalledWith("cyan-3"));

    fireEvent.click(screen.getByText("pick5"));
    expect(screen.getByTestId("color").textContent).toBe("5");
    expect(setInstanceColor).not.toHaveBeenCalled();
    releaseAuto();
    await waitFor(() => expect(persisted).toBe("5"));
    expect(vi.mocked(setInstanceColor).mock.calls.map(([color]) => color)).toEqual(["5"]);
  });

  it("adopts one existing value across two providers with different random candidates", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    vi.spyOn(Math, "random").mockReturnValueOnce(0).mockReturnValueOnce(0.999999);
    vi.mocked(getInstanceColor).mockResolvedValue(null);
    let stored: string | null = null;
    vi.mocked(initInstanceColor).mockImplementation(async (candidate) => {
      stored ??= candidate;
      return stored;
    });
    render(
      <ThemeProvider>
        <ToastProvider>
          <InstanceAccentProvider><Probe prefix="one-" /></InstanceAccentProvider>
          <InstanceAccentProvider><Probe prefix="two-" /></InstanceAccentProvider>
        </ToastProvider>
      </ThemeProvider>,
    );
    await waitFor(() => expect(screen.getByTestId("one-color").textContent).toBe("red-1"));
    await waitFor(() => expect(screen.getByTestId("two-color").textContent).toBe("red-1"));
    expect(vi.mocked(initInstanceColor).mock.calls.map(([color]) => color)).toEqual(["red-1", "slate-4"]);
    expect(setInstanceColor).not.toHaveBeenCalled();
  });

  it("adopts an external value written between the empty read and initialization", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    vi.spyOn(Math, "random").mockReturnValue(0.5);
    vi.mocked(getInstanceColor).mockResolvedValue(null);
    vi.mocked(initInstanceColor).mockResolvedValue("blue-4");
    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("blue-4"));
    expect(initInstanceColor).toHaveBeenCalledWith("cyan-3");
    expect(setInstanceColor).not.toHaveBeenCalled();
  });

  it("does not auto-assign after a failed settings read", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    vi.mocked(getInstanceColor).mockRejectedValue(new Error("offline"));
    renderProvider();
    await waitFor(() => expect(screen.getByTestId("explicit").textContent).toBe("false"));
    expect(screen.getByTestId("stripe").textContent).toBe("null");
    expect(initInstanceColor).not.toHaveBeenCalled();
    expect(setInstanceColor).not.toHaveBeenCalled();
  });

  it("never auto-assigns over a user's later clear", async () => {
    window.runkitShell = { version: "1.0.0", platform: "linux" };
    const random = vi.spyOn(Math, "random");
    vi.mocked(getInstanceColor).mockResolvedValue("4");
    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("4"));
    fireEvent.click(screen.getByText("clear"));
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("null"));
    expect(setInstanceColor).toHaveBeenCalledTimes(1);
    expect(setInstanceColor).toHaveBeenCalledWith(null);
    expect(random).not.toHaveBeenCalled();
  });

  it("keeps the theme-color meta neutral under a non-Flat effect", async () => {
    shellWithPrefs("glow");
    vi.mocked(getInstanceColor).mockResolvedValue("4");
    renderProvider();
    await waitFor(() => expect(screen.getByTestId("color").textContent).toBe("4"));
    expect(meta()).not.toBe(deriveAccentHexes("blue", DEFAULT_DARK_THEME)?.titlebarHex);
  });

  it("tints the theme-color meta with the titlebar blend under Flat", async () => {
    shellWithPrefs("flat");
    vi.mocked(getInstanceColor).mockResolvedValue("4");
    renderProvider();
    const blend = deriveAccentHexes("blue", DEFAULT_DARK_THEME)?.titlebarHex;
    await waitFor(() => expect(meta()).toBe(blend));
  });
});
