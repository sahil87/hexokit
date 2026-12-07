/**
 * beforeAll seeds a normal work session and a single role-stamped Conductor
 * window on the same isolated tmux server. afterAll removes both sessions.
 * Desktop and mobile read the real dashboard feed without request stubs.
 * The desktop test also checks the sessions API for the seeded window ID.
 */
import { expect, test } from "@playwright/test";
import type { ProjectSession } from "../../src/types";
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
let conductorWindowId: string;

test.beforeAll(() => {
  createSession(WORK_SESSION);
  createSession(CONDUCTOR_SESSION, { windows: ["conductor"] });
  const windows = listWindows(CONDUCTOR_SESSION);
  expect(windows).toHaveLength(1);
  conductorWindowId = windows[0].windowId;
  setWindowOption(conductorWindowId, "@rk_win_role", "conductor");
});

test.afterAll(() => {
  killSession(CONDUCTOR_SESSION);
  killSession(WORK_SESSION);
});

/**
 * Proves: the desktop sidebar omits the dedicated Conductor session while
 * it shows an ordinary session on the same server. The hidden session and
 * its window remain available in the sessions payload.
 *
 * Steps:
 * 1. Open the server page and wait for the ordinary session row.
 * 2. Verify the sidebar has no Conductor session row.
 * 3. Verify the sessions API includes the hidden session and its original window.
 */
test("desktop sidebar hides the Conductor session", async ({ page }) => {
  const sidebar = await gotoServerReady(page, TMUX_SERVER, WORK_SESSION);
  await expect(sidebar.locator(`[data-session-group="${CONDUCTOR_SESSION}"]`)).toHaveCount(0);
  await expect.poll(async () => {
    const response = await page.request.get(`/api/sessions?server=${encodeURIComponent(TMUX_SERVER)}`);
    if (!response.ok()) return undefined;
    const sessions = (await response.json()) as ProjectSession[];
    return sessions.find((session) => session.name === CONDUCTOR_SESSION);
  }).toMatchObject({
    hidden: true,
    windows: [{ windowId: conductorWindowId, role: "conductor" }],
  });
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
