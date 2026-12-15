/**
 * Demo: rk-daemon system-workspace creation lockout, recorded for PR evidence.
 * Shows `/rk-daemon` hiding group/tab creation controls (plain `+ Workspace`,
 * system-workspace note instead of `+ New group`, no inline `+` New tab, and no
 * creation palette entries) compared with a regular protected workspace (`work`)
 * that retains full creation affordances.
 *
 * Runs only under `just demo rk-daemon-no-create` against the throwaway rig
 * (desktop 1280×800 and mobile 375×812). Uses mocked `/api/servers` +
 * `/ws/state` + `/ws/terminals` so it never touches a real `rk-daemon` socket.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";
import { openPalette } from "../e2e/_ready";

const DAEMON_SESSIONS = JSON.stringify([
  {
    name: "rk-jobs",
    windows: [
      {
        windowId: "@7",
        index: 0,
        name: "update-check",
        worktreePath: "/tmp",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentCanFork: true,
      },
    ],
  },
]);

const WORK_SESSIONS = JSON.stringify([
  {
    name: "main",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "shell",
        worktreePath: "/tmp",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentCanFork: true,
      },
    ],
  },
]);

test.describe("rk-daemon-no-create demo", () => {
  /**
   * Proves: `rk-daemon` omits group/tab creation controls across workspace
   * overview, top-bar `+ New`, sidebar, and command palette while a regular
   * protected workspace (`work`) keeps them.
   *
   * Steps:
   * 1. Stub `rk-daemon` and protected `work` in `/api/servers` and `/ws/state`.
   * 2. Navigate to `/rk-daemon` and `beat()` on the system-workspace overview
   *    (plus sidebar drawer on mobile).
   * 3. Navigate to `/rk-daemon/%407` and open the palette (`Create`) to show
   *    group/tab creation entries omitted.
   * 4. Navigate to `/work/%401` and `beat()` to contrast with a protected
   *    regular workspace that keeps `+ Tab`, caret menu, and inline `+`.
   */
  test("rk-daemon creation lockout vs protected regular workspace", async ({ page }, testInfo) => {
    const isMobile = testInfo.project.name === "mobile";
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/servers", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([
          { name: "work", sessionCount: 1, protected: true },
          { name: "rk-daemon", sessionCount: 1, protected: true },
        ]),
      }),
    );
    await mockStateSocket(page, {
      sessionsByServer: {
        "rk-daemon": DAEMON_SESSIONS,
        work: WORK_SESSIONS,
      },
    });

    await page.goto("/rk-daemon");
    await expect(page.getByText("Workspace Overview")).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_500);

    if (isMobile) {
      await page.getByRole("button", { name: "Toggle navigation" }).click();
      await expect(page.getByRole("navigation", { name: "Groups" })).toBeVisible();
      await beat(page, 1_500);
      await page.getByRole("button", { name: "Toggle navigation" }).click();
    }

    await page.goto("/rk-daemon/%407");
    if (isMobile) {
      await expect(page.getByRole("button", { name: "Toggle navigation" })).toBeVisible({
        timeout: 10_000,
      });
      await beat(page, 1_200);
    } else {
      await expect(page.getByTestId("new-split-primary")).toBeVisible({ timeout: 10_000 });
      await beat(page, 1_200);
    }

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Create");
    await beat(page, 1_500);
    await page.keyboard.press("Escape");

    await page.goto("/work/%401");
    if (isMobile) {
      await page.getByRole("button", { name: "Toggle navigation" }).click();
      await expect(page.getByRole("navigation", { name: "Groups" }).getByTestId("new-split-primary")).toBeVisible({
        timeout: 10_000,
      });
    } else {
      await expect(page.getByTestId("new-split-primary")).toBeVisible({ timeout: 10_000 });
    }
    await beat(page, 1_500);
  });
});
