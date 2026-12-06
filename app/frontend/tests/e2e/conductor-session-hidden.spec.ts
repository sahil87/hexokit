/**
 * beforeAll seeds a normal work session and a single role-stamped Conductor
 * window on the same isolated tmux server. afterAll removes both sessions.
 * Desktop and mobile read the real dashboard feed without request stubs.
 */
import { expect, test } from "@playwright/test";
import { gotoServerReady } from "./_ready";
import {
  createSession,
  killSession,
  listWindows,
  setWindowOption,
  TMUX_SERVER,
} from "./_tmux";

const WORK_SESSION = `e2e-conductor-work-${Date.now()}`;
const CONDUCTOR_SESSION = "_rk-conductor";

test.beforeAll(() => {
  createSession(WORK_SESSION);
  createSession(CONDUCTOR_SESSION, { windows: ["conductor"] });
  const windows = listWindows(CONDUCTOR_SESSION);
  expect(windows).toHaveLength(1);
  setWindowOption(windows[0].windowId, "@rk_win_role", "conductor");
});

test.afterAll(() => {
  killSession(CONDUCTOR_SESSION);
  killSession(WORK_SESSION);
});

/**
 * Proves: the desktop sidebar omits the dedicated Conductor session while
 * it shows an ordinary session on the same server.
 *
 * Steps:
 * 1. Open the server page and wait for the ordinary session row.
 * 2. Verify the sidebar has no Conductor session row.
 */
test("desktop sidebar hides the Conductor session", async ({ page }) => {
  const sidebar = await gotoServerReady(page, TMUX_SERVER, WORK_SESSION);
  await expect(sidebar.locator(`[data-session-group="${CONDUCTOR_SESSION}"]`)).toHaveCount(0);
});

/**
 * Proves: the mobile Groups drawer also omits the dedicated Conductor session
 * while it shows an ordinary session on the same server.
 *
 * Steps:
 * 1. Set a phone viewport, open the server page, and open the Groups drawer.
 * 2. Verify the ordinary session row is visible and the Conductor row is absent.
 */
test("mobile drawer hides the Conductor session", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`/${TMUX_SERVER}`);
  await page.getByRole("button", { name: "Toggle navigation" }).click();
  const sidebar = page.getByRole("navigation", { name: "Groups" });
  await expect(sidebar.locator(`[data-session-group="${WORK_SESSION}"]`)).toBeVisible();
  await expect(sidebar.locator(`[data-session-group="${CONDUCTOR_SESSION}"]`)).toHaveCount(0);
});
