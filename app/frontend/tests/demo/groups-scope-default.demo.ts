/**
 * Demo: the GROUPS list's scope chip defaults to `CUR` (current workspace
 * only) on a fresh install, recorded for PR evidence.
 *
 * Runs only under `just demo groups-scope-default` against the throwaway e2e
 * rig. Both projects: on mobile the sidebar is opened through the navigation
 * toggle first.
 *
 * Shared setup: beforeAll seeds one session on the rig's primary tmux server
 * and a second tmux server (inside the worktree's socket family, so the rig's
 * sweep reaps it) with its own session, so `ALL` and `CUR` list visibly
 * different trees; afterAll kills both. Each recording starts from a fresh
 * browser context (no stored scope), lingers on the default view, then clicks
 * the chip to the other scope and back. The flow asserts nothing about which
 * scope is the default, so the same spec records the `--before` base (`ALL`).
 */
import { test, expect, beat } from "./_demo";
import { gotoServerReady, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "../e2e/_tmux";

const SECOND_SERVER = `${TMUX_FAMILY}scopedemo-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = "demo-scope-current";
const SESSION_B = "demo-scope-other";

test.describe("groups-scope-default demo", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: TMUX_SERVER });
    createSession(SESSION_B, { server: SECOND_SERVER });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: TMUX_SERVER });
    killServer(SECOND_SERVER);
  });

  test("fresh install shows the current workspace's groups (CUR)", async ({ page }, info) => {
    if (info.project.name === "mobile") {
      // gotoServerReady gates on the desktop-only status bar; on mobile, wait
      // for the navigation toggle and open the sidebar drawer.
      await page.goto(`/${TMUX_SERVER}`);
      const nav = page.getByRole("button", { name: "Toggle navigation" });
      await expect(nav).toBeVisible({ timeout: READY_TIMEOUT });
      await nav.click();
    } else {
      await gotoServerReady(page, TMUX_SERVER);
    }
    const chip = page.getByRole("button", { name: "Toggle groups scope" });
    await expect(chip).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.locator(`[data-server='${TMUX_SERVER}']`).first()).toBeVisible();
    await beat(page, 2_500);

    // One click flips to the other scope — the toggle still works both ways.
    await chip.click();
    await beat(page, 2_000);
    await chip.click();
    await beat(page, 1_500);
  });
});
