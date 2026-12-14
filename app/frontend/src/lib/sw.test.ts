import fs from "node:fs";
import path from "node:path";
import { describe, expect, it, vi } from "vitest";

interface NormalizedTarget {
  url: string;
  sameOrigin: boolean;
}

interface MockClient {
  focus: ReturnType<typeof vi.fn>;
  navigate?: ReturnType<typeof vi.fn>;
}

function loadServiceWorker(origin: string, clientList: MockClient[] = []) {
  const swPath = path.resolve(__dirname, "../../public/sw.js");
  const swSource = fs.readFileSync(swPath, "utf8");
  const listeners = new Map<string, (event: unknown) => void>();
  const showNotification = vi.fn().mockResolvedValue(undefined);
  const matchAll = vi.fn().mockResolvedValue(clientList);
  const openWindow = vi.fn().mockResolvedValue(undefined);

  const mockSelf = {
    location: { origin },
    addEventListener: (type: string, handler: (event: unknown) => void) => {
      listeners.set(type, handler);
    },
    registration: { showNotification },
    clients: { matchAll, openWindow },
  };

  const factory = new Function(
    "self",
    `${swSource}\nreturn { normalizeNotificationTarget };`,
  ) as (selfObj: typeof mockSelf) => {
    normalizeNotificationTarget: (value: unknown) => NormalizedTarget;
  };
  const exports = factory(mockSelf);

  return {
    normalizeNotificationTarget: exports.normalizeNotificationTarget,
    showNotification,
    matchAll,
    openWindow,
    async dispatchPush(payload: unknown) {
      const handler = listeners.get("push");
      if (!handler) throw new Error("missing push listener");
      let waited: Promise<unknown> | undefined;
      handler({
        data: {
          json: () => payload,
          text: () => String(payload),
        },
        waitUntil: (promise: Promise<unknown>) => {
          waited = promise;
        },
      });
      await waited;
    },
    async dispatchClick(url: unknown) {
      const handler = listeners.get("notificationclick");
      if (!handler) throw new Error("missing notificationclick listener");
      const close = vi.fn();
      let waited: Promise<unknown> | undefined;
      handler({
        notification: {
          close,
          data: { url },
        },
        waitUntil: (promise: Promise<unknown>) => {
          waited = promise;
        },
      });
      await waited;
      return { close };
    },
  };
}

describe("public/sw.js", () => {
  it("normalizes relative, same-origin, cross-origin canonical tab, and hostile URLs", () => {
    const sw = loadServiceWorker("http://127.0.0.1:6123");
    const root = "http://127.0.0.1:6123/";

    expect(sw.normalizeNotificationTarget("/hexokit/12")).toEqual({
      url: "http://127.0.0.1:6123/hexokit/12",
      sameOrigin: true,
    });
    expect(sw.normalizeNotificationTarget("/hexokit/12?tab=cron")).toEqual({
      url: "http://127.0.0.1:6123/hexokit/12?tab=cron",
      sameOrigin: true,
    });
    expect(
      sw.normalizeNotificationTarget("http://127.0.0.1:6123/hexokit/12"),
    ).toEqual({
      url: "http://127.0.0.1:6123/hexokit/12",
      sameOrigin: true,
    });
    expect(
      sw.normalizeNotificationTarget(
        "https://hk-loom2.tail1234.ts.net/hexokit/12",
      ),
    ).toEqual({
      url: "https://hk-loom2.tail1234.ts.net/hexokit/12",
      sameOrigin: false,
    });

    for (const hostile of [
      "",
      null,
      42,
      "//evil.example/hexokit/12",
      "/\\evil.example/hexokit/12",
      "javascript:alert(1)",
      "data:text/html,<script>alert(1)</script>",
      "https://user:pass@hk-loom2.tail1234.ts.net/hexokit/12",
      "http://evil.example/hexokit/12",
      "https://evil.example/phish",
      "https://evil.example/hexokit/12/extra",
    ]) {
      expect(sw.normalizeNotificationTarget(hostile)).toEqual({
        url: root,
        sameOrigin: true,
      });
    }
  });

  it("opens cross-origin canonical HTTPS tab links via clients.openWindow without client.navigate", async () => {
    const existingClient: MockClient = {
      focus: vi.fn().mockResolvedValue(undefined),
      navigate: vi.fn().mockResolvedValue(undefined),
    };
    const sw = loadServiceWorker("http://127.0.0.1:6123", [existingClient]);

    await sw.dispatchPush({
      title: "Tab",
      body: "waiting",
      url: "https://hk-loom2.tail1234.ts.net/hexokit/12",
    });
    expect(sw.showNotification).toHaveBeenCalledWith(
      "Tab",
      expect.objectContaining({
        data: { url: "https://hk-loom2.tail1234.ts.net/hexokit/12" },
      }),
    );

    const { close } = await sw.dispatchClick(
      "https://hk-loom2.tail1234.ts.net/hexokit/12",
    );
    expect(close).toHaveBeenCalledOnce();
    expect(sw.matchAll).not.toHaveBeenCalled();
    expect(existingClient.navigate).not.toHaveBeenCalled();
    expect(sw.openWindow).toHaveBeenCalledWith(
      "https://hk-loom2.tail1234.ts.net/hexokit/12",
    );
  });

  it("focuses and navigates existing window client for same-origin relative and canonical URLs", async () => {
    const existingClient: MockClient = {
      focus: vi.fn().mockResolvedValue(undefined),
      navigate: vi.fn(),
    };
    existingClient.navigate!.mockResolvedValue(existingClient);

    const sw = loadServiceWorker("https://hk-loom2.tail1234.ts.net", [
      existingClient,
    ]);

    for (const url of [
      "/hexokit/12",
      "https://hk-loom2.tail1234.ts.net/hexokit/12",
    ]) {
      existingClient.focus.mockClear();
      existingClient.navigate!.mockClear();
      sw.openWindow.mockClear();

      await sw.dispatchClick(url);
      expect(existingClient.navigate).toHaveBeenCalledWith(
        "https://hk-loom2.tail1234.ts.net/hexokit/12",
      );
      expect(existingClient.focus).toHaveBeenCalledOnce();
      expect(sw.openWindow).not.toHaveBeenCalled();
    }
  });
});
