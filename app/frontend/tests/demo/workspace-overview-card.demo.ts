/**
 * Demo: the workspace overview, recorded for PR evidence. Clicking the tile of
 * the workspace you are already in opens its overview (the before pass resumes
 * the tab you are on instead), and on desktop the overview floats as a card
 * beside the sidebar. The overview is then shown in three dark and three light
 * palettes so the card edge can be judged in both theme categories.
 *
 * Runs only under `just demo workspace-overview-card` (playwright.demo.config.ts
 * — testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812). Besides the video, each palette stop
 * saves a screenshot to
 * `${DEMO_OUT_DIR}/workspace-overview-card[-<variant>]-<project>-<theme>.png`.
 *
 * Shared setup: beforeAll seeds one session with one window on the rig's
 * isolated tmux server; afterAll kills it. Palettes are switched through the
 * rig's own settings API (`theme`, the registry key the theme picker writes —
 * the page re-reads it on load, so a `localStorage` write alone is
 * overwritten) and a reload; the rig's settings file is throwaway.
 */
import { join } from "node:path";
import { test, expect, beat } from "./_demo";
import { gotoWindow, resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession } from "../e2e/_tmux";
import type { Page, TestInfo } from "@playwright/test";

const DEMO_SESSION = "demo-overview";
const THEMES = [
  "default-dark",
  "ayu-dark",
  "tokyo-night",
  "default-light",
  "solarized-light",
  "github-light",
];

async function shoot(page: Page, info: TestInfo, theme: string): Promise<void> {
  const outDir = process.env.DEMO_OUT_DIR;
  const name = process.env.DEMO_NAME;
  if (!outDir || !name) return;
  const variant = process.env.DEMO_VARIANT;
  const file = `${name}${variant ? `-${variant}` : ""}-${info.project.name}-${theme}.png`;
  await page.screenshot({ path: join(outDir, file) });
}

test.describe("workspace-overview-card demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION, { windows: [{ name: "shell" }] });
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  /**
   * Proves: a reviewer can see the current workspace's tile open its
   * overview, and judge the overview's edge against the sidebar in dark and
   * light palettes.
   *
   * Steps:
   * 1. Open the demo session's window; `beat()`.
   * 2. On mobile open the drawer; click the current workspace's tile;
   *    `beat()`.
   * 3. Go to `/${TMUX_SERVER}` (the before pass is still on the tab); on
   *    mobile close the drawer if it is still open (the before pass leaves
   *    it open).
   * 4. For each palette: POST `theme` to `/api/settings`, reload, wait for the
   *    `Workspace Overview` heading, `beat()`, save a screenshot.
   */
  test("current tile opens the overview; overview in dark and light palettes", async ({ page }, info) => {
    const isMobile = info.project.name === "mobile";
    await page.goto(`/${TMUX_SERVER}`);
    const win = await resolveWindow(page, TMUX_SERVER, DEMO_SESSION);
    if (isMobile) {
      await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(win.windowId)}`);
    } else {
      await gotoWindow(page, TMUX_SERVER, win.windowId);
    }
    await beat(page, 1_500);

    if (isMobile) await page.getByRole("button", { name: "Toggle navigation" }).click();
    const grid = page.getByRole("listbox", { name: /Workspaces/ });
    await grid.getByRole("option", { name: new RegExp(TMUX_SERVER) }).click();
    await beat(page, 2_000);

    await page.goto(`/${TMUX_SERVER}`);
    if (isMobile && (await page.locator("nav[aria-label='Groups']").isVisible())) {
      await page.getByRole("button", { name: "Toggle navigation" }).click();
    }
    for (const theme of THEMES) {
      const res = await page.request.post("/api/settings", { data: { theme } });
      expect(res.ok()).toBe(true);
      await page.reload();
      await expect(page.getByText("Workspace Overview")).toBeVisible({ timeout: READY_TIMEOUT });
      await beat(page, 1_200);
      await shoot(page, info, theme);
    }
  });
});
