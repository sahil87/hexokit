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
import { test, expect, type Locator, type Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";

async function openCommandPalette(page: Page): Promise<Locator> {
  const input = page.getByPlaceholder(/Type a command/i);
  const chords = ["Meta+k", "Shift+Control+k", "Control+k"];
  for (let round = 0; round < 2; round++) {
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
    for (const chord of chords) {
      await page.keyboard.press(chord);
      if (await input.isVisible({ timeout: 800 }).catch(() => false)) {
        return input;
      }
    }
  }
  await expect(input).toBeVisible({ timeout: 5_000 });
  return input;
}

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
   * 3. Assert the browser lands on `/home/0`.
   * 4. Open the command palette (`Cmd/Ctrl+K`) and run `Go: Host` to navigate
   *    back to `/`.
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
    const paletteInput = await openCommandPalette(page);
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

  /**
   * Proves: reloading or deep-linking directly to `/home/0` on a sole-`home`
   * host initializes the landing flag as consumed, so navigating to `/` via
   * `Go: Host` stays on Host Overview instead of bouncing back to `/home/0`.
   *
   * Steps:
   * 1. Stub `/api/servers` with `home` + `rk-daemon`, empty `/api/recovery`,
   *    and `/ws/state` delivering `home:home` (`@0`).
   * 2. Load `/home/0` directly (simulating a reload or deep link).
   * 3. Open the command palette (`Cmd/Ctrl+K`) and run `Go: Host`.
   * 4. Assert the URL lands on `/` and Host Overview stays visible without
   *    bouncing back to `/home/0`.
   */
  test("stays on / after navigating from an initial /home/0 page load", async ({
    page,
  }) => {
    await stubFreshHomeHost(page);
    await page.goto("/home/0");
    await expect(page).toHaveURL(/\/home\/0$/, { timeout: 10_000 });
    await expect(page.getByRole("button", { name: "Rename tab home" })).toBeVisible({
      timeout: 10_000,
    });

    const paletteInput = await openCommandPalette(page);
    await paletteInput.fill("Go: Host");
    await page.keyboard.press("Enter");

    await expect(page).toHaveURL(/\/$/, { timeout: 10_000 });
    await expect(page.getByText("Host Overview")).toBeVisible({ timeout: 5_000 });
    await page.waitForTimeout(400);
    await expect(page).toHaveURL(/\/$/);
  });
});
