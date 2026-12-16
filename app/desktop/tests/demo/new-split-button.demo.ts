/**
 * Demo: the `+ New ▾` Creation Triad button, modifier-hold keycap hints, and
 * direct `WorkspaceLauncherOverlay` entry in the real Electron desktop shell.
 *
 * Runs via `just demo new-split-button --before` against the throwaway e2e rig.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import { TMUX_SERVER, createSession, killSession, listWindows } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins } from "../e2e/_shell";

const DEMO_SESSION = "demo-new-split-shell";

test.describe("new-split-button shell demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION);
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  /**
   * Proves: in the real Electron shell, holding the modifier tier reveals
   * completion keycap badges on chrome controls (After) and clicking `+ New ▾`
   * opens the Creation Triad menu and launches `WorkspaceLauncherOverlay`.
   *
   * Steps:
   * 1. Open the seeded window in the Electron host page and wait for `surface-tile-tty`.
   * 2. Hold `Control+Shift` briefly so After displays completion keycap overlays on Row 1.
   * 3. Click `new-split-caret` (`+ New ▾` on After, `+ Tab`'s caret on Before) and dwell.
   * 4. Click `Workspaces & repos…` (After) or `Workspace…` (Before) and dwell on the dialog.
   */
  test("the + New Triad menu, modifier-hold keycap hints, and Workspace launcher in the shell", async ({ hostPage }) => {
    const first = listWindows(DEMO_SESSION)[0];
    if (!first) throw new Error(`no window in ${DEMO_SESSION}`);
    await hostPage.goto(`${hostOrigins().a}/${TMUX_SERVER}/${encodeURIComponent(first.windowId)}`);
    await expect(hostPage.getByTestId("surface-tile-tty")).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(hostPage, 600);

    await hostPage.keyboard.down("Control");
    await hostPage.keyboard.down("Shift");
    await beat(hostPage, 1_100);
    await hostPage.keyboard.up("Shift");
    await hostPage.keyboard.up("Control");
    await beat(hostPage, 400);

    await hostPage.getByTestId("new-split-caret").click();
    const menu = hostPage.getByTestId("new-split-menu");
    await expect(menu).toBeVisible();
    await pace(hostPage);
    await beat(hostPage, 1_800);

    const wsLauncherRow = menu.getByRole("menuitem", { name: "Workspaces & repos…", exact: true });
    if (await wsLauncherRow.isVisible().catch(() => false)) {
      await wsLauncherRow.click();
      await expect(hostPage.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "bloomed");
    } else {
      await menu.getByRole("menuitem", { name: "Workspace…", exact: true }).click();
    }
    await beat(hostPage, 1_500);
    await hostPage.keyboard.press("Escape");
    await beat(hostPage, 400);
  });
});
