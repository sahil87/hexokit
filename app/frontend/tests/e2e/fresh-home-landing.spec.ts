/**
 * Fresh-install `home` workspace snappy first-open landing redirect (`/` →
 * `/home/0`).
 *
 * Shared setup: `/api/servers`, `/api/recovery`, `/api/boards`, `/api/windows/*\/select*`,
 * `/ws/terminals`, and `/ws/state` (via `mockStateSocket`) are stubbed per test
 * because the throwaway e2e rig scopes `RK_SERVER_ALLOWLIST` to
 * `rk-test-e2e-<token>-*` and must never touch a real `home` tmux socket on the
 * host. No host-global state is mutated.
 */
import { test, expect, type Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";

const HOME_SESSIONS = JSON.stringify([
  {
    name: "home",
    windows: [
      {
        windowId: "@0",
        index: 0,
        name: "home",
        worktreePath: "/Users/fresh",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        panes: [
          {
            paneId: "%0",
            paneIndex: 0,
            cwd: "/Users/fresh",
            command: "zsh",
            isActive: true,
          },
        ],
      },
    ],
  },
]);

async function stubFreshHomeHost(
  page: Page,
  opts: {
    servers?: { name: string; sessionCount: number }[];
    recovery?: unknown[];
  } = {},
) {
  const servers = opts.servers ?? [
    { name: "home", sessionCount: 1 },
    { name: "rk-daemon", sessionCount: 1 },
  ];
  const recovery = opts.recovery ?? [];

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/recovery", (route) => route.fulfill({ json: { offers: recovery } }));
  await page.route("**/api/servers", (route) => route.fulfill({ json: servers }));
  await mockStateSocket(page, {
    sessionsByServer: {
      home: HOME_SESSIONS,
      "rk-daemon": "[]",
    },
  });
}

test.describe("fresh-install home workspace landing", () => {
  /**
   * Proves: opening `/` on a fresh install whose sole non-infra workspace is
   * `home` automatically redirects straight into `/home/0` (with `replace: true`),
   * and explicitly navigating back to `/` stays on Host Overview without
   * redirecting a second time.
   *
   * Steps:
   * 1. Stub `/api/servers` with `home` + `rk-daemon`, empty `/api/recovery`,
   *    and `/ws/state` delivering `home:home` (`@0`).
   * 2. Navigate to `/`.
   * 3. Assert the browser lands on `/home/0` showing the `home` tab.
   * 4. Navigate back to `/` via the top-bar host nameplate link.
   * 5. Assert the URL stays on `/` and Host Overview remains visible.
   */
  test("redirects / to /home/0 on initial load and stays on / when revisited", async ({
    page,
  }) => {
    await stubFreshHomeHost(page);
    await page.goto("/");

    await expect(page).toHaveURL(/\/home\/0$/, { timeout: 10_000 });

    // Open Host Overview via the command palette so both desktop and mobile
    // layouts exercise explicit navigation back to `/` without a full reload.
    await page.keyboard.press("Meta+k");
    const paletteInput = page.getByPlaceholder(/Type a command/i);
    if (!(await paletteInput.isVisible({ timeout: 1_500 }).catch(() => false))) {
      await page.keyboard.press("Control+k");
    }
    await expect(paletteInput).toBeVisible({ timeout: 5_000 });
    await paletteInput.fill("Go: Host");
    await page.keyboard.press("Enter");

    await expect(page).toHaveURL(/\/$/, { timeout: 10_000 });
    await expect(page.getByText("Host Overview")).toBeVisible({ timeout: 5_000 });
    // Brief dwell confirms the consumed one-shot flag does not bounce back.
    await page.waitForTimeout(400);
    await expect(page).toHaveURL(/\/$/);
  });

  /**
   * Proves: opening `/?settings=hosts` on a machine whose sole non-infra
   * workspace is `home` does NOT yank the user out of the Settings overlay.
   *
   * Steps:
   * 1. Stub `/api/servers` with `home` + `rk-daemon` and empty `/api/recovery`.
   * 2. Navigate to `/?settings=hosts`.
   * 3. Assert the Settings dialog opens and the URL stays on `/?settings=hosts`.
   */
  test("stays on / when ?settings= search param is present", async ({ page }) => {
    await stubFreshHomeHost(page);
    await page.goto("/?settings=hosts");

    await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible({
      timeout: 10_000,
    });
    await page.waitForTimeout(400);
    await expect(page).toHaveURL(/\/\?settings=hosts/);
  });

  /**
   * Proves: opening `/` when pre-shutdown recovery offers exist does NOT hide
   * the RECOVERY zone behind an automatic redirect to `/home/0`.
   *
   * Steps:
   * 1. Stub `/api/servers` with `home` + `rk-daemon` and `/api/recovery` with
   *    one sealed pre-shutdown workspace offer (`prior-box`).
   * 2. Navigate to `/`.
   * 3. Assert the URL stays on `/` and the `prior-box` recovery offer is visible.
   */
  test("stays on / when recovery offers exist", async ({ page }) => {
    await stubFreshHomeHost(page, {
      recovery: [
        {
          server: "prior-box",
          takenAt: new Date().toISOString(),
          shutdownAt: new Date().toISOString(),
          sessionCount: 1,
          windowCount: 1,
          resumableCount: 0,
          sessions: [],
        },
      ],
    });
    await page.goto("/");

    await expect(page.getByText("Host Overview")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByText("prior-box", { exact: true })).toBeVisible({ timeout: 5_000 });
    await page.waitForTimeout(400);
    await expect(page).toHaveURL(/\/$/);
  });
});
