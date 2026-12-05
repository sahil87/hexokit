import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { ToastProvider } from "@/components/toast";
import { setShellNotificationsEnabled, SHELL_NOTIFICATIONS_KEY, showShellNotification } from "@/lib/shell-notifications";
import { usePushSubscription } from "./use-push-subscription";

const getPushState = vi.fn();
const enablePushSubscription = vi.fn();
const sendTestNotification = vi.fn();
vi.mock("@/lib/push", () => ({
  getPushState: (...args: unknown[]) => getPushState(...args),
  enablePushSubscription: (...args: unknown[]) => enablePushSubscription(...args),
  sendTestNotification: (...args: unknown[]) => sendTestNotification(...args),
}));

class NotificationStub {
  constructor(
    readonly title: string,
    readonly options?: NotificationOptions,
  ) {
    notifications.push(this);
  }
}

const notifications: NotificationStub[] = [];

function Wrapper({ children }: { children: ReactNode }) {
  return <ToastProvider>{children}</ToastProvider>;
}

function setShell(on: boolean) {
  if (on) {
    Object.defineProperty(window, "runkitShell", {
      value: { version: "test", platform: "linux" },
      configurable: true,
      writable: true,
    });
  } else {
    delete window.runkitShell;
  }
}

describe("usePushSubscription", () => {
  beforeEach(() => {
    localStorage.clear();
    notifications.length = 0;
    setShell(false);
    getPushState.mockReset().mockResolvedValue("default");
    enablePushSubscription.mockReset().mockResolvedValue("subscribed");
    sendTestNotification.mockReset().mockResolvedValue(true);
    vi.stubGlobal("Notification", NotificationStub);
  });

  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    localStorage.clear();
    setShell(false);
  });

  it("enables without PushManager and updates the palette in the same view", async () => {
    setShell(true);
    const { result } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });
    const { result: palette } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });

    expect(result.current.state).toBe("default");
    expect(palette.current.actions[0]?.label).toBe("Notifications: Enable notifications");
    await act(async () => {
      await result.current.enable();
    });

    expect(result.current.state).toBe("subscribed");
    expect(palette.current.actions.map(({ label }) => label)).toEqual([
      "Notifications: Enabled ✓",
      "Notifications: Send test notification",
    ]);
    expect(localStorage.getItem("hexokit-shell-notifications")).toBe("on");
    expect(enablePushSubscription).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("Notifications enabled");
  });

  it("updates an already-open shell consumer after a same-origin storage event", () => {
    setShell(true);
    const { result } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });
    expect(result.current.state).toBe("default");

    localStorage.setItem(SHELL_NOTIFICATIONS_KEY, "on");
    act(() => {
      window.dispatchEvent(new StorageEvent("storage", {
        key: SHELL_NOTIFICATIONS_KEY, newValue: "on", storageArea: localStorage,
      }));
    });
    expect(result.current.state).toBe("subscribed");
  });

  it("sends the shell test directly through Notification", async () => {
    setShell(true);
    setShellNotificationsEnabled(true);
    const { result } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });
    await waitFor(() => expect(result.current.state).toBe("subscribed"));

    await act(async () => {
      await result.current.sendTest();
    });

    expect(notifications).toHaveLength(1);
    expect(notifications[0].title).toBe("HexoKit");
    expect(notifications[0].options?.body).toContain("delivery works");
    expect(sendTestNotification).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "Test notification sent — check your desktop",
    );
  });

  it("awaits a saved app enable and follows live changes for the palette and delivery", async () => {
    let push: (payload: unknown) => void = () => {};
    const set = vi.fn()
      .mockResolvedValueOnce({ ok: false })
      .mockImplementationOnce(async () => {
        push({ viewer: { shellNotifications: true } });
        return { ok: true };
      });
    window.runkitShell = {
      version: "test",
      platform: "linux",
      prefs: {
        get: async () => ({ ok: true, prefs: { viewer: { shellNotifications: false } } }),
        onViewerChange: (receive: typeof push) => { push = receive; return () => {}; },
        set,
      },
    };
    const { result } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });
    await waitFor(() => expect(result.current.appWide).toBe(true));
    await act(async () => result.current.enable());
    expect(set).toHaveBeenCalledWith("viewer.shellNotifications", true);
    expect(result.current.state).toBe("default");
    expect(screen.getByRole("alert")).toHaveTextContent("Could not save the notification preference");
    expect(localStorage.getItem("hexokit-shell-notifications")).toBeNull();

    await act(async () => result.current.enable());
    expect(result.current.state).toBe("subscribed");
    expect(result.current.actions[0]?.label).toBe("Notifications: Enabled ✓");
    localStorage.removeItem("hexokit-shell-notifications");
    expect(showShellNotification({ title: "Delivered" }, vi.fn())).toBe(true);

    act(() => push({ viewer: { shellNotifications: false } }));
    expect(result.current.state).toBe("default");
    localStorage.setItem("hexokit-shell-notifications", "on");
    expect(showShellNotification({ title: "Suppressed" }, vi.fn())).toBe(false);
    expect(notifications.map(({ title }) => title)).toEqual(["Delivered"]);
  });

  it("requires shell opt-in before a test notification", async () => {
    setShell(true);
    const { result } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });
    await act(async () => {
      await result.current.sendTest();
    });
    expect(notifications).toHaveLength(0);
    expect(screen.getByRole("alert")).toHaveTextContent("Enable notifications first");
  });

  it("keeps the browser Web Push flow unchanged", async () => {
    getPushState.mockResolvedValue("subscribed");
    const { result } = renderHook(() => usePushSubscription(), { wrapper: Wrapper });
    await waitFor(() => expect(result.current.state).toBe("subscribed"));

    await act(async () => {
      await result.current.sendTest();
    });
    expect(getPushState).toHaveBeenCalledTimes(1);
    expect(sendTestNotification).toHaveBeenCalledTimes(1);
    expect(notifications).toHaveLength(0);
  });
});
