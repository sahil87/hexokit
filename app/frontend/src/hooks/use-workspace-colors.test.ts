import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("@/api/client", () => ({
  createServer: vi.fn(),
  getAllServerColors: vi.fn(),
  setServerColor: vi.fn(),
}));

import { createServer } from "@/api/client";
import { subscribeWorkspaceColor } from "@/lib/sidebar-events";
import { createWorkspace } from "./use-workspace-colors";

const createServerMock = vi.mocked(createServer);

describe("createWorkspace", () => {
  const unsubscribes: Array<() => void> = [];
  afterEach(() => {
    while (unsubscribes.length) unsubscribes.pop()?.();
    createServerMock.mockReset();
  });

  it("publishes the color the backend assigned to the new workspace", async () => {
    createServerMock.mockResolvedValue({ ok: true, group: "x", color: "1+4" });
    const seen: Array<[string, string | null]> = [];
    unsubscribes.push(subscribeWorkspaceColor((server, color) => seen.push([server, color])));

    const result = await createWorkspace("ws", "~/code/x");

    expect(createServerMock).toHaveBeenCalledWith("ws", "~/code/x");
    expect(result).toEqual({ ok: true, group: "x", color: "1+4" });
    expect(seen).toEqual([["ws", "1+4"]]);
  });

  it("publishes nothing when the response has no color", async () => {
    createServerMock.mockResolvedValue({ ok: true, group: "0" });
    const seen: string[] = [];
    unsubscribes.push(subscribeWorkspaceColor((server) => seen.push(server)));

    await createWorkspace("ws");

    expect(seen).toEqual([]);
  });
});
