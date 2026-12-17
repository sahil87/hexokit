import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { renderHook, act, waitFor, cleanup } from "@testing-library/react";
import type { ReactNode } from "react";
import { ToastProvider } from "@/components/toast";
import { OptimisticProvider } from "@/contexts/optimistic-context";
import { StandaloneSessionContextProvider } from "@/contexts/session-context";
import { useCloneHopWorkspace, useCreateWorkspace } from "./use-create-workspace";

const mockNavigate = vi.fn();

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mockNavigate,
}));

vi.mock("@/api/client", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api/client")>();
  return {
    ...actual,
    createServer: vi.fn(),
    cloneHopWorkspace: vi.fn(),
    spawnRiff: vi.fn(),
    startOperator: vi.fn(),
  };
});

import * as client from "@/api/client";

const createServer = vi.mocked(client.createServer);
const cloneHopWorkspace = vi.mocked(client.cloneHopWorkspace);
const spawnRiff = vi.mocked(client.spawnRiff);
const startOperator = vi.mocked(client.startOperator);

describe("useCreateWorkspace", () => {
  const refreshServers = vi.fn();
  const markServerPending = vi.fn();

  function Wrapper({ children }: { children: ReactNode }) {
    return (
      <ToastProvider>
        <StandaloneSessionContextProvider value={{ refreshServers, markServerPending }}>
          <OptimisticProvider>{children}</OptimisticProvider>
        </StandaloneSessionContextProvider>
      </ToastProvider>
    );
  }

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it("shell mode: navigates directly to /$server/$window when windowId is returned", async () => {
    createServer.mockResolvedValue({ ok: true, group: "api", windowId: "@0" });
    const { result } = renderHook(() => useCreateWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current("api", "~/code/api");
    });

    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledWith({
        to: "/$server/$window",
        params: { server: "api", window: "@0" },
        search: {},
      }),
    );
    expect(markServerPending).toHaveBeenCalledWith("api");
    expect(refreshServers).toHaveBeenCalledTimes(1);
    expect(mockNavigate).toHaveBeenCalledTimes(1);
  });

  it("shell mode: stays on current route and toasts on failure without navigating", async () => {
    createServer.mockRejectedValue(new Error("Workspace already exists"));
    const { result } = renderHook(() => useCreateWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current("api", "~/code/api");
    });

    await waitFor(() => expect(createServer).toHaveBeenCalledWith("api", "~/code/api"));
    await Promise.resolve();
    expect(mockNavigate).not.toHaveBeenCalled();
    expect(markServerPending).not.toHaveBeenCalled();
  });

  it("agent mode: shows waiting state then replaces directly into spawned agent tab", async () => {
    createServer.mockResolvedValue({ ok: true, group: "api", windowId: "@0" });
    spawnRiff.mockResolvedValue({
      server: "api",
      session: "api",
      window: "agent",
      windowId: "@1",
    } as Awaited<ReturnType<typeof client.spawnRiff>>);
    const { result } = renderHook(() => useCreateWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current("api", "~/code/api", "agent");
    });

    expect(markServerPending).toHaveBeenCalledWith("api");
    expect(mockNavigate).toHaveBeenCalledWith({ to: "/$server", params: { server: "api" } });

    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledWith({
        to: "/$server/$window",
        params: { server: "api", window: "@1" },
        search: {},
        replace: true,
      }),
    );
    expect(refreshServers).toHaveBeenCalledTimes(1);
  });

  it("agent mode: falls back to initial workspace tab when spawnRiff fails", async () => {
    createServer.mockResolvedValue({ ok: true, group: "api", windowId: "@0" });
    spawnRiff.mockRejectedValue(new Error("agent launch failed"));
    const { result } = renderHook(() => useCreateWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current("api", "~/code/api", "agent");
    });

    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledWith({
        to: "/$server/$window",
        params: { server: "api", window: "@0" },
        search: {},
        replace: true,
      }),
    );
  });

  it("operator mode: replaces into operator window or falls back to initial tab on failure", async () => {
    createServer.mockResolvedValue({ ok: true, group: "api", windowId: "@0" });
    startOperator.mockResolvedValue({ windowId: "@2" } as Awaited<ReturnType<typeof client.startOperator>>);
    const { result } = renderHook(() => useCreateWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current("api", "~/code/api", "operator");
    });

    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledWith({
        to: "/$server/$window",
        params: { server: "api", window: "@2" },
        search: {},
        replace: true,
      }),
    );
  });
});

describe("useCloneHopWorkspace", () => {
  const refreshServers = vi.fn();
  const markServerPending = vi.fn();

  function Wrapper({ children }: { children: ReactNode }) {
    return (
      <ToastProvider>
        <StandaloneSessionContextProvider value={{ refreshServers, markServerPending }}>
          <OptimisticProvider>{children}</OptimisticProvider>
        </StandaloneSessionContextProvider>
      </ToastProvider>
    );
  }

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it("navigates directly to /$server/$window on C1 clone-workspace creation", async () => {
    cloneHopWorkspace.mockResolvedValue({ ok: true, group: "rocket", color: "3", windowId: "@0" });
    const { result } = renderHook(() => useCloneHopWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current({ server: "rocket", name: "rocket", bootMode: "agent" });
    });

    await waitFor(() =>
      expect(mockNavigate).toHaveBeenCalledWith({
        to: "/$server/$window",
        params: { server: "rocket", window: "@0" },
        search: {},
      }),
    );
    expect(markServerPending).toHaveBeenCalledWith("rocket");
    expect(refreshServers).toHaveBeenCalledTimes(1);
  });

  it("stays on current route on C1 clone-workspace failure", async () => {
    cloneHopWorkspace.mockRejectedValue(new Error("hop missing"));
    const { result } = renderHook(() => useCloneHopWorkspace(), { wrapper: Wrapper });

    act(() => {
      result.current({ server: "rocket", url: "git@github.com:acme/rocket.git" });
    });

    await waitFor(() => expect(cloneHopWorkspace).toHaveBeenCalled());
    await Promise.resolve();
    expect(mockNavigate).not.toHaveBeenCalled();
    expect(markServerPending).not.toHaveBeenCalled();
  });
});
