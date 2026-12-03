import { test, expect, type Page } from "@playwright/test";
import { READY_TIMEOUT, gotoWindow, openPalette, resolveWindow } from "./_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "./_tmux";

/**
 * Behavioural contract for the GROUPS-pane workspace header's two targets:
 * the `▼` chevron folds the workspace's group list, the workspace name opens
 * that workspace's `/$server` overview — any workspace, not only the current
 * one — and the palette's `Workspace: Overview {name}` reaches the same place.
 *
 * Shared setup: `beforeAll` creates one session on the default e2e tmux server
 * (A) and a second tmux server (B, named inside this worktree's socket family
 * off the `TMUX_FAMILY` anchor with `process.pid` embedded so the automatic
 * post-sweep can parse it) with its own session; two servers are needed so
 * another workspace's header exists in ALL scope. `afterAll` kills A's session
 * and B's whole server. Tests that need ALL scope seed
 * `hexokit-panel-sessions-scope` with `addInitScript`; the others run on the
 * default CUR scope. Desktop tests use 1024×768; the mobile test uses 375×812.
 */

const TMUX_SERVER_A = TMUX_SERVER;
const TMUX_SERVER_B = `${TMUX_FAMILY}hdr-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = `e2e-hdr-a-${Date.now()}`;
const SESSION_B = `e2e-hdr-b-${Date.now()}`;
const DESKTOP_VIEWPORT = { width: 1024, height: 768 };
const MOBILE_VIEWPORT = { width: 375, height: 812 };

function header(page: Page, server: string) {
  return page.locator(`[data-server='${server}'][data-rail-row]`);
}

async function openTabOfA(page: Page): Promise<string> {
  await page.goto(`/${TMUX_SERVER_A}`);
  const win = await resolveWindow(page, TMUX_SERVER_A, SESSION_A);
  await gotoWindow(page, TMUX_SERVER_A, win.windowId);
  return new URL(page.url()).pathname;
}

test.describe("Sidebar — workspace header opens the overview", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: TMUX_SERVER_A });
    createSession(SESSION_B, { server: TMUX_SERVER_B });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: TMUX_SERVER_A });
    killServer(TMUX_SERVER_B);
  });

  /**
   * Proves: on the default CUR scope, the current workspace's header has no
   * collapse chevron (its group is always open), and clicking the workspace
   * name opens the workspace overview; Back returns to the tab.
   *
   * Steps:
   * 1. Set viewport 1024×768; open the first window of A's session.
   * 2. Assert A's header has no `Collapse/Expand {A} groups` button.
   * 3. Click A's `Open {A} overview` button.
   * 4. Assert the URL is `/${A}` and `Workspace Overview` renders.
   * 5. Go back; assert the URL is the tab route again.
   */
  test("CUR scope: the current workspace's name opens its overview", async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
    const tabPath = await openTabOfA(page);

    const hdr = header(page, TMUX_SERVER_A);
    await expect(hdr.getByRole("button", { name: /(Collapse|Expand) .* groups/ })).toHaveCount(0);
    await hdr.getByRole("button", { name: new RegExp(`^Open ${TMUX_SERVER_A} overview`) }).click();

    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_A}$`));
    await expect(page.getByText("Workspace Overview")).toBeVisible();

    await page.goBack();
    await expect.poll(() => new URL(page.url()).pathname).toBe(tabPath);
  });

  /**
   * Proves: in ALL scope, another workspace's name opens THAT workspace's
   * overview (not its last tab), and its chevron folds the group list
   * without navigating.
   *
   * Steps:
   * 1. Seed scope `all`; set viewport 1024×768; open a tab of A.
   * 2. Click B's `Open {B} overview` button; assert the URL is `/${B}` and
   *    `Workspace Overview` renders.
   * 3. Read B's chevron `aria-expanded`, click it, and assert the value flips
   *    while the URL stays `/${B}`.
   */
  test("ALL scope: another workspace's name opens its overview; its chevron only folds", async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-panel-sessions-scope", "all");
    });
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await openTabOfA(page);

    const hdrB = header(page, TMUX_SERVER_B);
    await expect(hdrB).toBeVisible({ timeout: READY_TIMEOUT });
    await hdrB.getByRole("button", { name: new RegExp(`^Open ${TMUX_SERVER_B} overview`) }).click();
    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_B}$`));
    await expect(page.getByText("Workspace Overview")).toBeVisible();

    const chevron = header(page, TMUX_SERVER_B).getByRole("button", { name: /(Collapse|Expand) .* groups/ });
    const before = await chevron.getAttribute("aria-expanded");
    await chevron.click();
    await expect(chevron).toHaveAttribute("aria-expanded", before === "true" ? "false" : "true");
    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_B}$`));
  });

  /**
   * Proves: on a phone the workspace name opens the overview and closes the
   * drawer, which would otherwise cover it.
   *
   * Steps:
   * 1. Set viewport 375×812; open a tab of A by URL and wait for the
   *    `Toggle navigation` button.
   * 2. Open the drawer; tap A's `Open {A} overview` button.
   * 3. Assert the URL is `/${A}` and the drawer (`nav[aria-label='Groups']`)
   *    is hidden.
   */
  test("Mobile: the workspace name opens the overview and closes the drawer", async ({ page }) => {
    await page.setViewportSize(MOBILE_VIEWPORT);
    await page.goto(`/${TMUX_SERVER_A}`);
    const win = await resolveWindow(page, TMUX_SERVER_A, SESSION_A);
    await page.goto(`/${TMUX_SERVER_A}/${encodeURIComponent(win.windowId)}`);
    const toggle = page.getByRole("button", { name: "Toggle navigation" });
    await expect(toggle).toBeVisible({ timeout: READY_TIMEOUT });

    await toggle.click();
    await header(page, TMUX_SERVER_A)
      .getByRole("button", { name: new RegExp(`^Open ${TMUX_SERVER_A} overview`) })
      .click();

    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_A}$`));
    await expect(page.locator("nav[aria-label='Groups']")).toBeHidden();
  });

  /**
   * Proves: the palette reaches any workspace's overview —
   * `Workspace: Overview {name}` is the keyboard path for the header name.
   *
   * Steps:
   * 1. Set viewport 1024×768; open a tab of A.
   * 2. Open the palette, type `Workspace: Overview {B}`, press Enter.
   * 3. Assert the URL is `/${B}` and `Workspace Overview` renders.
   */
  test("Palette: Workspace: Overview opens another workspace's overview", async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await openTabOfA(page);

    const input = await openPalette(page);
    await input.fill(`Workspace: Overview ${TMUX_SERVER_B}`);
    await page.keyboard.press("Enter");

    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_B}$`));
    await expect(page.getByText("Workspace Overview")).toBeVisible();
  });
});
