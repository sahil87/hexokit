import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useQuakeOpacity } from "./quake-terminal";
import { isShellNotificationsEnabled } from "./shell-notifications";
import {
  LEGACY_QUAKE_OPACITY_KEY,
  PANEL_BOARDS_HEIGHT_KEY,
  PANEL_BOARDS_OPEN_KEY,
  PANEL_SERVER_HEIGHT_KEY,
  PANEL_SERVER_OPEN_KEY,
  QUAKE_OPACITY_KEY,
  SESSIONS_SCOPE_STORAGE_KEY,
  SHELL_NOTIFICATIONS_KEY,
  SIDEBAR_OPEN_STORAGE_KEY,
  SIDEBAR_SECTION_BOARDS_KEY,
  SIDEBAR_SECTION_PANE_KEY,
  SIDEBAR_WIDTH_STORAGE_KEY,
  TERMINAL_FONT_STORAGE_KEY,
} from "./viewer-prefs-cache";
import { useViewerPrefs, writeViewerPref } from "./viewer-prefs-store";

type Registration = "working" | "missing" | "throwing" | "no disposer";

function shell(initial: object, registration: Registration = "working") {
  let push: (payload: unknown) => void = () => {};
  const dispose = vi.fn();
  const set = vi.fn().mockResolvedValue({ ok: true });
  const seed = vi.fn().mockResolvedValue({ ok: true });
  const onViewerChange = (receive: typeof push) => {
    push = receive;
    if (registration !== "working") {
      push({ viewer: { quakeOpacity: 1, shellNotifications: true } });
      if (registration === "throwing") throw new Error("registration failed");
      return;
    }
    return dispose;
  };
  window.runkitShell = {
    version: "test",
    platform: "linux",
    prefs: {
      get: async () => ({ ok: true, prefs: { viewer: initial } }),
      set,
      seed,
      ...(registration === "missing" ? {} : { onViewerChange }),
    },
  };
  return { set, seed, dispose, push: (viewer: object) => push({ viewer }) };
}

describe("notifications and opacity viewer preferences", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    delete window.runkitShell;
    localStorage.clear();
  });

  it.each<Registration>(["missing", "throwing", "no disposer"])(
    "uses the original seed shape and local values when registration is %s",
    async (registration) => {
      localStorage.setItem(TERMINAL_FONT_STORAGE_KEY, "16");
      localStorage.setItem(SIDEBAR_OPEN_STORAGE_KEY, "true");
      localStorage.setItem(SIDEBAR_WIDTH_STORAGE_KEY, "240");
      localStorage.setItem(QUAKE_OPACITY_KEY, "0.7");
      const app = shell({ quakeOpacity: 1, shellNotifications: true }, registration);
      const { result } = renderHook(() => ({ viewer: useViewerPrefs(), opacity: useQuakeOpacity() }));
      await waitFor(() => expect(app.seed).toHaveBeenCalledExactlyOnceWith({
        terminalFontSize: 16, sidebarOpen: true, sidebarWidth: 240,
      }));
      act(() => app.push({ quakeOpacity: 1, shellNotifications: true }));
      expect(result.current.viewer.sharesNotificationsAndOpacity).toBe(false);
      expect(result.current.opacity[0]).toBe(0.7);
      expect(isShellNotificationsEnabled()).toBe(false);
      act(() => result.current.opacity[1](0.8));
      expect(localStorage.getItem(QUAKE_OPACITY_KEY)).toBe("0.8");
      expect(app.set).not.toHaveBeenCalled();
    },
  );

  it("seeds the retired opacity and enabled notifications, then echoes the confirmed values", async () => {
    localStorage.setItem(LEGACY_QUAKE_OPACITY_KEY, "0.75");
    localStorage.setItem(SHELL_NOTIFICATIONS_KEY, "on");
    const app = shell({});
    const { result, unmount } = renderHook(() => ({ viewer: useViewerPrefs(), opacity: useQuakeOpacity() }));
    expect(result.current.opacity[0]).toBe(0.75);
    await waitFor(() => expect(app.seed).toHaveBeenCalledExactlyOnceWith({
      quakeOpacity: 0.75, shellNotifications: true,
    }));
    act(() => app.push({ quakeOpacity: 0.85, shellNotifications: false }));
    expect(result.current.viewer.sharesNotificationsAndOpacity).toBe(true);
    expect(result.current.opacity[0]).toBe(0.85);
    expect(localStorage.getItem(QUAKE_OPACITY_KEY)).toBe("0.85");
    expect(localStorage.getItem(LEGACY_QUAKE_OPACITY_KEY)).toBeNull();
    expect(localStorage.getItem(SHELL_NOTIFICATIONS_KEY)).toBeNull();
    unmount();
    expect(app.dispose).toHaveBeenCalledOnce();
  });

  it("keeps app defaults when the cache has no seed, even if a legacy page writes later", async () => {
    localStorage.setItem(QUAKE_OPACITY_KEY, "invalid");
    const app = shell({});
    const { result } = renderHook(() => ({ viewer: useViewerPrefs(), opacity: useQuakeOpacity() }));
    await waitFor(() => expect(result.current.viewer.confirmed).toEqual({}));
    expect(app.seed).not.toHaveBeenCalled();
    localStorage.setItem(SHELL_NOTIFICATIONS_KEY, "on");
    localStorage.setItem(QUAKE_OPACITY_KEY, "0.75");
    act(() => window.dispatchEvent(new StorageEvent("storage", { key: QUAKE_OPACITY_KEY, newValue: "0.75" })));
    expect(result.current.opacity[0]).toBe(0.95);
    expect(isShellNotificationsEnabled()).toBe(false);
  });

  it("shows confirmed app values even when localStorage is blocked", async () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => { throw new Error("blocked"); });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("blocked"); });
    const app = shell({ quakeOpacity: 0.75, shellNotifications: true });
    const { result } = renderHook(useQuakeOpacity);
    await waitFor(() => expect(result.current[0]).toBe(0.75));
    expect(isShellNotificationsEnabled()).toBe(true);
    expect(app.seed).not.toHaveBeenCalled();
  });

  it("keeps the latest slider edit visible through older confirmations and cache events", async () => {
    const app = shell({ quakeOpacity: 0.95 });
    const finish: (() => void)[] = [];
    app.set.mockImplementation(() => new Promise((resolve) => {
      finish.push(() => resolve({ ok: true }));
    }));
    const { result } = renderHook(useQuakeOpacity);
    await waitFor(() => expect(localStorage.getItem(QUAKE_OPACITY_KEY)).toBe("0.95"));
    act(() => {
      result.current[1](0.7);
      result.current[1](0.65);
    });
    expect(app.set.mock.calls).toEqual([["viewer.quakeOpacity", 0.7], ["viewer.quakeOpacity", 0.65]]);
    expect(result.current[0]).toBe(0.65);
    await act(async () => {
      app.push({ quakeOpacity: 0.7 });
      window.dispatchEvent(new StorageEvent("storage", { key: QUAKE_OPACITY_KEY, newValue: "0.7" }));
      finish[0]();
    });
    expect(result.current[0]).toBe(0.65);
    await act(async () => {
      app.push({ quakeOpacity: 0.65 });
      finish[1]();
    });
    expect(result.current[0]).toBe(0.65);
  });

  it("seeds and echoes left-panel section visibility, panel open, panel height, and sessions scope", async () => {
    localStorage.setItem(SIDEBAR_SECTION_PANE_KEY, "true");
    localStorage.setItem(PANEL_SERVER_OPEN_KEY, "false");
    localStorage.setItem(PANEL_SERVER_HEIGHT_KEY, "140");
    localStorage.setItem(SESSIONS_SCOPE_STORAGE_KEY, "all");
    const app = shell({});
    const { result } = renderHook(() => useViewerPrefs());
    await waitFor(() =>
      expect(app.seed).toHaveBeenCalledExactlyOnceWith({
        sidebarSectionPane: true,
        panelServerOpen: false,
        panelServerHeight: 140,
        sessionsScope: "all",
      }),
    );
    expect(result.current.sharesSidebarLayout).toBe(true);
    act(() =>
      app.push({
        sidebarSectionBoards: false,
        panelBoardsOpen: false,
        panelBoardsHeight: 96,
        sessionsScope: "current",
      }),
    );
    expect(result.current.effective.sidebarSectionBoards).toBe(false);
    expect(result.current.effective.panelBoardsOpen).toBe(false);
    expect(result.current.effective.panelBoardsHeight).toBe(96);
    expect(result.current.effective.sessionsScope).toBe("current");
    expect(localStorage.getItem(SIDEBAR_SECTION_BOARDS_KEY)).toBe("false");
    expect(localStorage.getItem(PANEL_BOARDS_OPEN_KEY)).toBe("false");
    expect(localStorage.getItem(PANEL_BOARDS_HEIGHT_KEY)).toBe("96");
    expect(localStorage.getItem(SESSIONS_SCOPE_STORAGE_KEY)).toBe("current");
  });

  it("retries seed with legacy keys and falls back to local writes when an older shell rejects sidebar layout keys", async () => {
    localStorage.setItem(SIDEBAR_WIDTH_STORAGE_KEY, "260");
    localStorage.setItem(SIDEBAR_SECTION_PANE_KEY, "true");
    const app = shell({});
    app.seed.mockImplementation(async (entries: Record<string, unknown>) => ({
      ok: !("sidebarSectionPane" in entries),
    }));
    app.set.mockImplementation(async (key: string) => ({
      ok: key !== "viewer.panelServerHeight",
    }));
    const { result } = renderHook(() => useViewerPrefs());
    await waitFor(() => expect(app.seed).toHaveBeenCalledTimes(2));
    expect(app.seed).toHaveBeenNthCalledWith(1, {
      sidebarWidth: 260,
      sidebarSectionPane: true,
    });
    expect(app.seed).toHaveBeenNthCalledWith(2, {
      sidebarWidth: 260,
    });
    expect(result.current.sharesSidebarLayout).toBe(false);

    const useLocal = vi.fn();
    act(() => writeViewerPref("panelServerHeight", 180, useLocal));
    expect(useLocal).toHaveBeenCalledOnce();
    expect(app.set).not.toHaveBeenCalled();
  });
});
