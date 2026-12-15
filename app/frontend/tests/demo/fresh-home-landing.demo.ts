/**
 * Demo: Fresh-install `home` workspace snappy first-open landing (`/` → `/home/0`),
 * recorded for PR evidence on desktop and mobile.
 *
 * Before: opening `/` on a freshly installed host with sole workspace `home`
 * leaves the user sitting on Host Overview.
 * After: opening `/` lands directly inside the live `home` terminal tab
 * (`/home/0`), while explicit navigation back to `/` stays on Host Overview.
 *
 * Runs only under `just demo fresh-home-landing` (optionally `--before`),
 * against the throwaway e2e rig, once per project (desktop and mobile).
 *
 * Shared setup: `/api/servers`, `/api/recovery`, `/api/boards`,
 * `/api/windows/*\/select*`, `/ws/terminals`, and `/ws/state` are stubbed so
 * the rig never collides with a host-global `home` tmux socket.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const BEFORE = process.env.DEMO_VARIANT === "before";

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

test.describe("fresh-home-landing demo", () => {
  /**
   * Proves: opening `/` on a freshly seeded host with sole workspace `home`
   * lands directly in `/home/0` (after), whereas before it stayed on Host
   * Overview (`/`).
   *
   * Steps:
   * 1. Stub `/api/servers` with `home` + `rk-daemon`, empty `/api/recovery`,
   *    and `/ws/state` delivering `home` / `home` (`@0`).
   * 2. Navigate to `/` and dwell on the landed view.
   * 3. On the after build, confirm `/home/0` is active, then navigate to Host
   *    Overview via the palette and dwell to show `/` stays put on revisit.
   */
  test("landing on / jumps straight into /home/0 on initial open", async ({ page }) => {
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
    );
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/recovery", (route) => route.fulfill({ json: { offers: [] } }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({
        json: [
          { name: "home", sessionCount: 1 },
          { name: "rk-daemon", sessionCount: 1 },
        ],
      }),
    );
    await mockStateSocket(page, {
      sessionsByServer: {
        home: HOME_SESSIONS,
        "rk-daemon": "[]",
      },
    });

    await page.goto("/");

    if (BEFORE) {
      await expect(page.getByText("Host Overview")).toBeVisible({ timeout: 10_000 });
      await beat(page, 2_000);
      return;
    }

    await expect(page).toHaveURL(/\/home\/0$/, { timeout: 10_000 });
    await beat(page, 1_800);

    // Explicit visit to Host Overview stays put instead of re-redirecting.
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
    const paletteInput = page.getByPlaceholder(/Type a command/i);
    for (const chord of ["Meta+k", "Shift+Control+k", "Control+k"]) {
      await page.keyboard.press(chord);
      if (await paletteInput.isVisible({ timeout: 800 }).catch(() => false)) break;
    }
    await expect(paletteInput).toBeVisible({ timeout: 5_000 });
    await paletteInput.fill("Go: Host");
    await beat(page, 600);
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\/$/, { timeout: 10_000 });
    await expect(page.getByText("Host Overview")).toBeVisible({ timeout: 5_000 });
    await beat(page, 1_500);
  });
});
