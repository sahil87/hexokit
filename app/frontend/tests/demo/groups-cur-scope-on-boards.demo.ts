/**
 * Demo: on a board route (`/board/conductors`), the GROUPS scope chip (`CUR` ⇄ `ALL`)
 * filters the tree to the remembered workspace under `CUR` and shows all
 * workspaces under `ALL`.
 *
 * Runs under `just demo groups-cur-scope-on-boards [--before]` against the
 * throwaway e2e rig on both desktop and mobile viewports.
 */
import { test, expect, beat } from "./_demo";
import { gotoServerReady, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "../e2e/_tmux";

const SECOND_SERVER = `${TMUX_FAMILY}boardscope-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = "demo-board-scope-a";
const SESSION_B = "demo-board-scope-b";

test.describe("groups-cur-scope-on-boards demo", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: TMUX_SERVER });
    createSession(SESSION_B, { server: SECOND_SERVER });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: TMUX_SERVER });
    killServer(SECOND_SERVER);
  });

  test("CUR vs ALL scope toggle works on a board route", async ({ page }, info) => {
    const isMobile = info.project.name === "mobile";
    if (isMobile) {
      await page.goto(`/${TMUX_SERVER}`);
      const nav = page.getByRole("button", { name: "Toggle navigation" });
      await expect(nav).toBeVisible({ timeout: READY_TIMEOUT });
      await nav.click();
    } else {
      await gotoServerReady(page, TMUX_SERVER);
    }

    const conductorsBtn = page.getByRole("button", { name: /^Conductors/ });
    await expect(conductorsBtn).toBeVisible({ timeout: READY_TIMEOUT });
    await conductorsBtn.click();
    await expect(page).toHaveURL(/\/board\/conductors$/);

    const chip = page.getByRole("button", { name: "Toggle groups scope" });
    await expect(chip).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 2_000);

    // Toggle CUR → ALL → CUR on the board route.
    await chip.click();
    await beat(page, 2_000);
    await chip.click();
    await beat(page, 2_000);
  });
});
