/**
 * Shared setup: each test mounts a controlled `/api/servers`, `/ws/state`, and
 * `/ws/terminals` stub so tests can deterministically simulate (a) a daemon
 * restart where `/ws/state` drops and `/api/servers` transiently returns `[]`
 * before recovering, and (b) a live connected `server-gone` frame without
 * mutating host tmux servers. Uses default desktop viewport; no host-global
 * state is modified.
 */
import { test, expect, type Page, type WebSocketRoute } from "@playwright/test";

const SERVER = "work";
const SESSIONS = [
  {
    name: "dev",
    windows: [
      {
        index: 0,
        windowId: "@1",
        name: "editor",
        isActiveWindow: true,
        panes: [{ id: "%1", index: 0, isActive: true, command: "zsh", cwd: "/tmp" }],
      },
    ],
  },
];

async function setupControlledDaemon(page: Page) {
  let serversResponse: Array<{ name: string; sessionCount: number; windowCount: number; defaultWindowId: string }> = [
    { name: SERVER, sessionCount: 1, windowCount: 1, defaultWindowId: "@1" },
  ];
  let activeStateWs: WebSocketRoute | null = null;
  let stateConnections = 0;

  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(serversResponse),
    }),
  );
  await page.route("**/api/recovery", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.routeWebSocket(/\/ws\/state/, (ws) => {
    stateConnections++;
    activeStateWs = ws;
    ws.onClose(() => {
      if (activeStateWs === ws) activeStateWs = null;
    });
    ws.onMessage((raw) => {
      let msg: { op?: string; kind?: string; key?: string; req?: number };
      try {
        msg = JSON.parse(typeof raw === "string" ? raw : raw.toString());
      } catch {
        return;
      }
      if (msg.op === "subscribe" && msg.kind === "server" && msg.key === SERVER) {
        ws.send(JSON.stringify({ op: "ack", req: msg.req, snapshot: SESSIONS }));
        ws.send(
          JSON.stringify({
            op: "event",
            kind: "server",
            key: SERVER,
            type: "sessions",
            data: SESSIONS,
          }),
        );
      } else if (msg.op === "subscribe" && msg.kind === "metrics") {
        ws.send(JSON.stringify({ op: "ack", req: msg.req, snapshot: null }));
      }
    });
  });

  return {
    setServers(next: typeof serversResponse) {
      serversResponse = next;
    },
    dropStateSocket() {
      activeStateWs?.close();
    },
    emitGone() {
      activeStateWs?.send(
        JSON.stringify({ op: "gone", kind: "server", key: SERVER, reason: "server-exited" }),
      );
    },
    getStateConnections: () => stateConnections,
  };
}

/**
 * Proves: an open `/$server/$window` terminal tab stays on its route across a
 * daemon restart (`/ws/state` disconnect + transient empty `/api/servers` +
 * reconnect) instead of bouncing back to Host Overview (`/`).
 *
 * Steps:
 * 1. Open `/work/1` and wait for the terminal view and active tab heading to render.
 * 2. Flip `/api/servers` to `[]` and close `/ws/state` to simulate a daemon bounce.
 * 3. Wait past the 3 s disconnect fallback and verify the URL stays `/work/1` with
 *    no "Workspace closed" toast while `/ws/state` reconnects.
 * 4. Restore `work` in `/api/servers` and verify the tab remains on `/work/1` and
 *    renders its workspace/tab chrome cleanly.
 */
test("preserves /$server/$window route across daemon restart and transient empty server list", async ({
  page,
}) => {
  const ctrl = await setupControlledDaemon(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.locator(".xterm").first()).toBeVisible({ timeout: 15_000 });
  await expect(page).toHaveURL(new RegExp(`/${SERVER}/1$`));

  // Simulate daemon restart: /api/servers transiently empties and /ws/state drops.
  ctrl.setServers([]);
  ctrl.dropStateSocket();

  // Wait for StateSocket to reconnect and the 3 s fallback window to pass.
  await expect.poll(() => ctrl.getStateConnections(), { timeout: 10_000 }).toBeGreaterThanOrEqual(2);
  await page.waitForTimeout(3_500);

  // Route MUST stay on /work/1 (never bounced to `/`).
  await expect(page).toHaveURL(new RegExp(`/${SERVER}/1$`));
  await expect(page.getByText(`Workspace "${SERVER}" closed`)).toHaveCount(0);

  // Restore server list; the tab settles cleanly on /work/1.
  ctrl.setServers([{ name: SERVER, sessionCount: 1, windowCount: 1, defaultWindowId: "@1" }]);
  await page.waitForTimeout(2_000);
  await expect(page).toHaveURL(new RegExp(`/${SERVER}/1$`));
  await expect(page.locator(".xterm").first()).toBeVisible();
});

/**
 * Proves: a genuine live `server-gone` event while `/ws/state` remains connected
 * still falls back immediately to `/` with the closed-workspace toast.
 *
 * Steps:
 * 1. Open `/work/1` and wait for the terminal view to render.
 * 2. Empty `/api/servers` and emit an in-band `gone` frame on the live `/ws/state` socket.
 * 3. Assert the router navigates immediately to `/` and shows `Workspace "work" closed`.
 */
test("live connected server-gone still redirects to / immediately", async ({ page }) => {
  const ctrl = await setupControlledDaemon(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.locator(".xterm").first()).toBeVisible({ timeout: 15_000 });

  ctrl.setServers([]);
  ctrl.emitGone();

  await expect(page).toHaveURL(/\/$/, { timeout: 10_000 });
  await expect(page.getByText(`Workspace "${SERVER}" closed`)).toBeVisible({ timeout: 5_000 });
});
