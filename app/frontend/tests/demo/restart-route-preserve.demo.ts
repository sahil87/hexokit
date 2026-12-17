/**
 * Demo: an open `/$server/$window` terminal tab stays put across a simulated
 * daemon restart (`/ws/state` disconnect + transient empty `/api/servers` +
 * reconnect) instead of bouncing back to Host Overview (`/`).
 *
 * Runs under `just demo restart-route-preserve [--before]` on both desktop
 * (1280×800) and mobile (375×812).
 *
 * Shared setup: stubs `/api/servers`, `/api/recovery`, `/api/boards`,
 * `/ws/state`, and `/ws/terminals` so the recording deterministically drives a
 * daemon disconnect/reconnect cycle without restarting the rig's backend.
 */
import { test, expect, beat } from "./_demo";
import type { WebSocketRoute } from "@playwright/test";

const BEFORE = process.env.DEMO_VARIANT === "before";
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

/**
 * Proves: during a daemon restart where `/ws/state` drops and `/api/servers`
 * transiently answers `[]` before recovering, the After build holds `/work/1`
 * while the Before build bounces back to `/` with a "Workspace closed" toast.
 *
 * Steps:
 * 1. Stub `/api/servers` with `work` and `/ws/state` with `dev/@1` (`editor`).
 * 2. Open `/work/1` and wait for the terminal canvas to render.
 * 3. Flip `/api/servers` to `[]` and close `/ws/state` to simulate a daemon restart.
 * 4. Wait for `/ws/state` to reconnect and observe the route (Before: bounces to `/`;
 *    After: stays on `/work/1`).
 * 5. Restore `work` in `/api/servers` and pause to show the settled terminal tab.
 */
test("open terminal tab survives daemon restart without bouncing to Host Overview", async ({
  page,
}) => {
  test.setTimeout(60_000);
  let serversResponse = [{ name: SERVER, sessionCount: 1, windowCount: 1, defaultWindowId: "@1" }];
  const state: { ws: WebSocketRoute | null; connections: number } = { ws: null, connections: 0 };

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
    state.connections++;
    state.ws = ws;
    ws.onClose(() => {
      if (state.ws === ws) state.ws = null;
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

  await page.goto(`/${SERVER}/1`);
  await expect(page.locator(".xterm").first()).toBeVisible({ timeout: 15_000 });
  await beat(page, 900);

  // Trigger simulated daemon restart: transient empty server list + WS drop.
  serversResponse = [];
  state.ws?.close();

  await expect.poll(() => state.connections, { timeout: 10_000 }).toBeGreaterThanOrEqual(2);
  await beat(page, 3_600);

  if (BEFORE) {
    // Merge base bounces back to Host Overview (`/`).
    await expect(page).toHaveURL(/\/$/, { timeout: 5_000 });
  } else {
    // PR build holds `/work/1` across the reconnect grace window.
    await expect(page).toHaveURL(new RegExp(`/${SERVER}/1$`));
    serversResponse = [{ name: SERVER, sessionCount: 1, windowCount: 1, defaultWindowId: "@1" }];
    await beat(page, 2_000);
    await expect(page).toHaveURL(new RegExp(`/${SERVER}/1$`));
    await expect(page.locator(".xterm").first()).toBeVisible();
  }
  await beat(page, 800);
});
