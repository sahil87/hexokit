/**
 * Demo: the GROUPS-pane workspace header, recorded for PR evidence. On the
 * default CUR scope, clicking the workspace name opens the workspace overview
 * (the before pass: nothing visible happens — the whole header only folded a
 * group that CUR keeps open). On desktop the recording then switches to ALL
 * scope: another workspace's name opens that workspace's overview, and its
 * chevron still folds the group list. On mobile, tapping the name opens the
 * overview and closes the drawer.
 *
 * Runs only under `just demo workspace-header-overview`
 * (playwright.demo.config.ts — testDir ./tests/demo), against the throwaway
 * e2e rig, once per project (desktop 1280x800, mobile 375x812).
 *
 * Shared setup: beforeAll seeds one session on the rig's primary tmux server
 * (A) and a second tmux server (B, inside this worktree's socket family) with
 * its own session; afterAll kills both. The name is clicked through its text,
 * which exists on both the base ref (one toggle button) and this change (the
 * name button), so the same steps drive both passes.
 */
import { test, expect, beat } from "./_demo";
import { gotoWindow, openPalette, resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "../e2e/_tmux";
import { join } from "node:path";
import type { Page, TestInfo } from "@playwright/test";

const SERVER_A = TMUX_SERVER;
const SERVER_B = `${TMUX_FAMILY}demo-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = "demo-header-a";
const SESSION_B = "demo-header-b";

/** Save the sidebar as a still beside the video (desktop evidence that the
 *  header looks the same at rest). Skipped outside scripts/demo.sh. */
async function shootSidebar(page: Page, info: TestInfo, label: string): Promise<void> {
  const outDir = process.env.DEMO_OUT_DIR;
  const name = process.env.DEMO_NAME;
  if (!outDir || !name) return;
  const variant = process.env.DEMO_VARIANT;
  const file = `${name}${variant ? `-${variant}` : ""}-${info.project.name}-${label}.png`;
  await page.locator("aside[aria-label='Sidebar']").screenshot({ path: join(outDir, file) });
}

function header(page: Page, server: string) {
  return page.locator(`[data-server='${server}'][data-rail-row]`);
}

test.describe("workspace-header-overview demo", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: SERVER_A });
    createSession(SESSION_B, { server: SERVER_B });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: SERVER_A });
    killServer(SERVER_B);
  });

  /**
   * Proves: a reviewer can see the workspace name open the overview on CUR
   * scope (and on mobile close the drawer), and on desktop in ALL scope open
   * another workspace's overview while the chevron still folds.
   *
   * Steps:
   * 1. Open A's tab (mobile: by URL, then open the drawer; desktop: save a
   *    sidebar still); `beat()`.
   * 2. Click A's name in its header; `beat()`.
   * 3. Mobile stops here.
   * 4. Desktop: open A's tab again, switch the scope chip to ALL, save a
   *    sidebar still; `beat()`.
   * 5. Click B's name; `beat()`.
   * 6. Click B's chevron twice (fold, unfold); `beat()` each.
   * 7. Open the palette and type `Workspace: Overview`, then
   *    `Fold/Unfold`; `beat()` each (the before pass lists no such entries);
   *    close it.
   */
  test("workspace name opens the overview; chevron folds", async ({ page }, info) => {
    const isMobile = info.project.name === "mobile";
    await page.goto(`/${SERVER_A}`);
    const win = await resolveWindow(page, SERVER_A, SESSION_A);
    const tabUrl = `/${SERVER_A}/${encodeURIComponent(win.windowId)}`;
    if (isMobile) {
      await page.goto(tabUrl);
      await expect(page.getByRole("button", { name: "Toggle navigation" })).toBeVisible({ timeout: READY_TIMEOUT });
      await beat(page);
      await page.getByRole("button", { name: "Toggle navigation" }).click();
    } else {
      await gotoWindow(page, SERVER_A, win.windowId);
      await shootSidebar(page, info, "cur");
    }
    await beat(page, 1_500);

    await header(page, SERVER_A).getByText(SERVER_A, { exact: true }).click();
    await beat(page, 2_000);
    if (isMobile) return;

    await page.goto(tabUrl);
    await page.getByRole("button", { name: "Toggle groups scope" }).click();
    await expect(header(page, SERVER_B)).toBeVisible({ timeout: READY_TIMEOUT });
    await shootSidebar(page, info, "all");
    await beat(page, 1_500);

    await header(page, SERVER_B).getByText(SERVER_B, { exact: true }).click();
    await beat(page, 2_000);

    const chevron = header(page, SERVER_B).getByRole("button", { name: /(Collapse|Expand) .* groups/ });
    await chevron.click();
    await beat(page);
    await chevron.click();
    await beat(page, 1_500);

    const input = await openPalette(page);
    await input.fill("Workspace: Overview");
    await beat(page, 2_000);
    await input.fill("Fold/Unfold");
    await beat(page, 2_000);
    await page.keyboard.press("Escape");
    await beat(page);
  });
});
