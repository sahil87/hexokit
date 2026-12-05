import { afterEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { appZoomChords, useAppZoom } from "./use-app-zoom";

afterEach(() => {
  delete window.runkitShell;
});

function installShell(options: { change?: boolean; level?: number } = {}) {
  const { change = true, level = 0.5 } = options;
  let broadcast: (level: unknown) => void = () => {};
  const changeFn = vi.fn().mockResolvedValue({ ok: true });
  window.runkitShell = {
    version: "1.0.0",
    platform: "darwin",
    prefs: {
      get: () => Promise.resolve({ ok: true, prefs: { view: { zoomLevel: level } } }),
      set: () => Promise.resolve({ ok: true }),
    },
    view: {
      onZoomChanged: (handler: (level: unknown) => void) => {
        broadcast = handler;
        return () => {};
      },
      ...(change ? { change: changeFn } : {}),
    },
  };
  return { changeFn, emit: (next: number) => broadcast(next) };
}

describe("useAppZoom", () => {
  it("reads as browser outside the shell", () => {
    const { result } = renderHook(() => useAppZoom());
    expect(result.current.mode).toBe("browser");
    expect(result.current.percent).toBeUndefined();
  });

  it("reads as old-app on a shell without view.change", () => {
    installShell({ change: false });
    const { result } = renderHook(() => useAppZoom());
    expect(result.current.mode).toBe("old-app");
  });

  it("is live with the bridge, shows the percent and repaints on the broadcast", async () => {
    const shell = installShell({ level: 0.5 });
    const { result } = renderHook(() => useAppZoom());
    expect(result.current.mode).toBe("live");
    await waitFor(() => expect(result.current.percent).toBe("110%"));
    act(() => result.current.step("in"));
    expect(shell.changeFn).toHaveBeenCalledWith("in");
    act(() => shell.emit(1));
    expect(result.current.percent).toBe("120%");
  });

  it("flags the bounds so a stepper button can disable", async () => {
    const shell = installShell({ level: 0 });
    const { result } = renderHook(() => useAppZoom());
    await waitFor(() => expect(result.current.percent).toBe("100%"));
    act(() => shell.emit(8.5));
    expect(result.current.atMax).toBe(true);
    act(() => shell.emit(-7.5));
    expect(result.current.atMin).toBe(true);
  });
});

describe("appZoomChords", () => {
  it("spells the native chords per platform", () => {
    expect(appZoomChords("mac")).toEqual({ in: "⌘=", out: "⌘−", reset: "⌘0" });
    expect(appZoomChords("other").in).toBe("Ctrl+=");
  });
});
