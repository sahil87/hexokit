import { describe, it, expect, afterEach, vi } from "vitest";
import { renderHook, act, waitFor } from "@testing-library/react";
import { useStripPrefs } from "./use-strip-prefs";

function stubReducedMotion(reduced: boolean) {
  vi.stubGlobal(
    "matchMedia",
    vi.fn((query: string) => ({
      matches: query.includes("prefers-reduced-motion") ? reduced : false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })),
  );
}

function shellWithPrefs(prefs = { strip: { effect: "hex", motion: "sweep" } }) {
  const set = vi.fn().mockResolvedValue({ ok: true });
  let push: ((payload: unknown) => void) | undefined;
  const off = vi.fn();
  window.runkitShell = {
    version: "1.0.0",
    platform: "linux",
    prefs: {
      get: () => Promise.resolve({ ok: true, prefs }),
      set,
      onChange: (cb: (payload: unknown) => void) => {
        push = cb;
        return off;
      },
    },
  };
  return { set, off, emit: (p: unknown) => push?.(p) };
}

afterEach(() => {
  delete window.runkitShell;
  vi.unstubAllGlobals();
});

describe("useStripPrefs", () => {
  it("holds the Glow + Slide with glint defaults, and cannot set, without the shell's prefs invokers", () => {
    stubReducedMotion(false);
    const { result } = renderHook(() => useStripPrefs());
    expect(result.current).toMatchObject({
      effect: "glow",
      motion: "slide",
      glint: true,
      appliedMotion: "slide",
      appliedGlint: true,
      canSet: false,
    });
    expect(() => result.current.setEffect("hex")).not.toThrow();
  });

  it("seeds from prefs.get, resolving a stored sweep to slide + glint, and follows the broadcast", async () => {
    stubReducedMotion(false);
    const bridge = shellWithPrefs();
    const { result, unmount } = renderHook(() => useStripPrefs());
    expect(result.current.canSet).toBe(true);
    await waitFor(() =>
      expect(result.current).toMatchObject({ effect: "hex", motion: "slide", glint: true }),
    );
    act(() => bridge.emit({ strip: { effect: "scan", motion: "cut" } }));
    expect(result.current).toMatchObject({ effect: "scan", motion: "cut", glint: false });
    act(() => bridge.emit({ strip: { effect: "scan", motion: "fade", glint: true } }));
    expect(result.current).toMatchObject({ effect: "scan", motion: "fade", glint: true });
    act(() => bridge.emit({ strip: { effect: "nope", motion: "cut" } })); // malformed: dropped
    expect(result.current.effect).toBe("scan");
    unmount();
    expect(bridge.off).toHaveBeenCalled();
  });

  it("setEffect / setMotion / setGlint write one key each through the shell", async () => {
    stubReducedMotion(false);
    const bridge = shellWithPrefs();
    const { result } = renderHook(() => useStripPrefs());
    act(() => result.current.setEffect("edge"));
    act(() => result.current.setMotion("cut"));
    act(() => result.current.setGlint(false));
    expect(bridge.set).toHaveBeenCalledWith("strip.effect", "edge");
    expect(bridge.set).toHaveBeenCalledWith("strip.motion", "cut");
    expect(bridge.set).toHaveBeenCalledWith("strip.glint", false);
  });

  it("reduced motion applies Cut and suppresses the glint while the stored choices stay what Settings shows", async () => {
    stubReducedMotion(true);
    shellWithPrefs();
    const { result } = renderHook(() => useStripPrefs());
    await waitFor(() => expect(result.current.motion).toBe("slide"));
    expect(result.current.glint).toBe(true);
    expect(result.current.appliedMotion).toBe("cut");
    expect(result.current.appliedGlint).toBe(false);
  });
});
