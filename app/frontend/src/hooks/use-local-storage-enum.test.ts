import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { renderHook, act, cleanup, waitFor } from "@testing-library/react";
import { useLocalStorageEnum } from "./use-local-storage-enum";
import { useSessionsScope, SESSIONS_SCOPE_KEY } from "./use-sessions-scope";

const KEY = "test-enum-key";
const VALUES = ["all", "current"] as const;
type Value = (typeof VALUES)[number];

function renderEnum(defaultValue: Value = "all") {
  return renderHook(() => useLocalStorageEnum<Value>(KEY, defaultValue, VALUES));
}

beforeEach(() => {
  localStorage.clear();
  delete window.runkitShell;
});

afterEach(() => {
  cleanup();
  localStorage.clear();
  delete window.runkitShell;
});

describe("useLocalStorageEnum", () => {
  it("returns the default when no value is stored and does not write on read", () => {
    const { result } = renderEnum();
    expect(result.current[0]).toBe("all");
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it("reads a persisted allowed value", () => {
    localStorage.setItem(KEY, "current");
    const { result } = renderEnum();
    expect(result.current[0]).toBe("current");
  });

  it("treats an unrecognized stored value as the default", () => {
    localStorage.setItem(KEY, "bogus");
    const { result } = renderEnum();
    expect(result.current[0]).toBe("all");
  });

  it("setter persists the value and updates the hook", () => {
    const { result } = renderEnum();
    act(() => result.current[1]("current"));
    expect(result.current[0]).toBe("current");
    expect(localStorage.getItem(KEY)).toBe("current");
  });

  it("notifies sibling subscribers of the same key in the same tab", () => {
    // Two independent hook instances on the same key — the in-module pub/sub
    // must fan a write from one out to the other (no `storage` event fires
    // within a single tab).
    const a = renderEnum();
    const b = renderEnum();

    act(() => a.result.current[1]("current"));

    expect(a.result.current[0]).toBe("current");
    expect(b.result.current[0]).toBe("current");
  });

  it("round-trips: a fresh hook instance reads the persisted value", () => {
    const first = renderEnum();
    act(() => first.result.current[1]("current"));
    first.unmount();

    const second = renderEnum();
    expect(second.result.current[0]).toBe("current");
  });
});

describe("useSessionsScope", () => {
  it("defaults to 'current' and persists under hexokit-panel-sessions-scope", () => {
    const { result } = renderHook(() => useSessionsScope());
    expect(result.current[0]).toBe("current");

    act(() => result.current[1]("all"));
    expect(localStorage.getItem(SESSIONS_SCOPE_KEY)).toBe("all");
  });

  it("treats an unrecognized stored scope as 'current'", () => {
    localStorage.setItem(SESSIONS_SCOPE_KEY, "everything");
    const { result } = renderHook(() => useSessionsScope());
    expect(result.current[0]).toBe("current");
  });

  it("syncs sessionsScope through desktop viewer prefs when runkitShell.prefs.onViewerChange is present", async () => {
    let push: (payload: unknown) => void = () => {};
    const set = vi.fn(async (_key: string, val: string) => {
      push({ viewer: { sessionsScope: val } });
      return { ok: true };
    });
    window.runkitShell = {
      version: "test",
      platform: "linux",
      prefs: {
        get: async () => ({ ok: true, prefs: { viewer: { sessionsScope: "all" } } }),
        set,
        seed: vi.fn(async () => ({ ok: true })),
        onChange: () => () => {},
        onViewerChange: (receive: typeof push) => {
          push = receive;
          return () => {};
        },
      },
    };
    const { result } = renderHook(() => useSessionsScope());
    await waitFor(() => expect(result.current[0]).toBe("all"));

    await act(async () => result.current[1]("current"));
    expect(set).toHaveBeenCalledWith("viewer.sessionsScope", "current");
    expect(result.current[0]).toBe("current");
    expect(localStorage.getItem(SESSIONS_SCOPE_KEY)).toBe("current");
  });
});
