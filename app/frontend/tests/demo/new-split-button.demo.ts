/**
 * Demo: the `+ New ▾` Creation Triad button, direct `WorkspaceLauncherOverlay`
 * entry, and 320 ms modifier-hold completion keycap hints, recorded for PR
 * evidence across desktop (1280×800) and mobile (375×812).
 *
 *  - Before: `+ Tab | ▾` renders a 10-row legacy menu (`Workspace…` opens
 *    `NewSheet`), and holding the action modifier shows no chrome badges.
 *  - After: `+ New ▾` opens the Creation Triad menu (`New tab`, `New tab…
 *    (launcher)`, `Split new tab…`, `Workspaces & repos…` → bloomed
 *    `WorkspaceLauncherOverlay`), and holding the modifier tier lights up
 *    zero-layout-shift completion keycaps across Row 1 controls.
 *
 * Runs via `just demo new-split-button --before` on the throwaway e2e rig.
 */
import { test, expect, beat } from "./_demo";
import { READY_TIMEOUT, resolveWindow } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession } from "../e2e/_tmux";

const SEED_SESSION = `demo-newsplit-${process.pid}`;

test.describe("new-split-button demo", () => {
  test.beforeAll(() => {
    createSession(SEED_SESSION);
  });

  test.afterAll(() => {
    killSession(SEED_SESSION);
  });

  /**
   * Proves: desktop shows the `+ New ▾` Creation Triad menu, modifier-hold
   * keycap overlays across Row 1, and direct `WorkspaceLauncherOverlay` launch;
   * mobile shows the updated drawer menu.
   *
   * Steps:
   * 1. Open the seeded terminal window on desktop or mobile and wait for ready.
   * 2. Desktop: hold `Control+Shift` for ~900 ms to display modifier-hold
   *    keycap hints (no-op on Before), open `+ New ▾` (or `+ Tab`'s caret on
   *    Before) and dwell on the menu, then click `Workspaces & repos…` (or
   *    `Workspace…` on Before) to show the launched dialog.
   * 3. Mobile: open the sidebar drawer and open the `+ New ▾` / `+ Tab` caret menu.
   */
  test("the + New Triad menu, modifier-hold keycap hints, and Workspace launcher", async ({ page }, testInfo) => {
    const isMobile = testInfo.project.name === "mobile";
    const id = (await resolveWindow(page, TMUX_SERVER, SEED_SESSION, undefined)).windowId;
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(id)}`);
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 600);

    if (!isMobile) {
      // Hold action modifier tier (~900ms) so After lights up zero-layout-shift keycap badges.
      await page.keyboard.down("Control");
      await page.keyboard.down("Shift");
      await beat(page, 1_100);
      await page.keyboard.up("Shift");
      await page.keyboard.up("Control");
      await beat(page, 400);

      await page.getByTestId("new-split-caret").click();
      const menu = page.getByTestId("new-split-menu");
      await expect(menu).toBeVisible();
      await beat(page, 1_800);

      const wsLauncherRow = menu.getByRole("menuitem", { name: "Workspaces & repos…", exact: true });
      if (await wsLauncherRow.isVisible().catch(() => false)) {
        await wsLauncherRow.click();
        await expect(page.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "bloomed");
      } else {
        await menu.getByRole("menuitem", { name: "Workspace…", exact: true }).click();
      }
      await beat(page, 1_500);
      await page.keyboard.press("Escape");
      await beat(page, 400);
      return;
    }

    await page.getByRole("button", { name: "Toggle navigation" }).click();
    const sidebar = page.getByRole("navigation", { name: "Groups" });
    await expect(sidebar).toBeVisible();
    await beat(page, 500);
    await sidebar.getByTestId("new-split-caret").click();
    await expect(sidebar.getByTestId("new-split-menu")).toBeVisible();
    await beat(page, 1_800);
  });
});
