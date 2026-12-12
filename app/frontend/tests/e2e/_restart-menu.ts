import type { Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";

/** Count of `POST /api/restart` requests the stub has answered. */
export type RestartStub = { posts: number };

/**
 * Fully-mocked Host page for the Restart HexoKit… flow: the state socket
 * reports a released (non-dev) daemon version so the menu row is offered, and
 * `POST /api/restart` is answered by a stub — the rig must never restart a
 * real daemon. `daemonVersion` "dev" exercises the hidden-row case.
 */
export async function mockRestartBackend(page: Page, daemonVersion = "9.9.9"): Promise<RestartStub> {
  const stub: RestartStub = { posts: 0 };
  await page.routeWebSocket(/\/ws\/terminals/, () => {
    /* accept, send nothing */
  });
  await page.route("**/api/servers", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/restart", (route) => {
    stub.posts += 1;
    return route.fulfill({
      status: 202,
      contentType: "application/json",
      body: JSON.stringify({
        status: "restarting",
        watch: { server: "rk-daemon", session: "rk-jobs", window: "restart", window_id: "@7" },
      }),
    });
  });
  await mockStateSocket(page, {
    sessions: "[]",
    version: { version: daemonVersion, boot: "boot-1", brew: false },
  });
  return stub;
}
