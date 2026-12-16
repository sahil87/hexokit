import { test, expect, type Page } from "@playwright/test";
import { READY_TIMEOUT, gotoWindow, openPalette, resolveWindow } from "./_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "./_tmux";
import { pinWindow, trackPin, unpinAll } from "./_boards";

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
 * and B's whole server, after unpinning the board pin the board test makes
 * (`_boards.ts` registry). Tests that need ALL scope seed
 * `hexokit-panel-sessions-scope` with `addInitScript`; the others run on the
 * default CUR scope. Desktop tests use 1024×768; the mobile case runs in a
 * `touch` describe with `hasTouch` at 375×812.
 */

const TMUX_SERVER_A = TMUX_SERVER;
const TMUX_SERVER_B = `${TMUX_FAMILY}hdr-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = `e2e-hdr-a-${Date.now()}`;
const SESSION_B = `e2e-hdr-b-${Date.now()}`;
const BOARD = `e2e-hdr-board-${Date.now()}`;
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

  test.afterAll(async ({ request }) => {
    await unpinAll(request);
    killSession(SESSION_A, { server: TMUX_SERVER_A });
    killServer(TMUX_SERVER_B);
  });

  /**
   * Proves: when filtered to a single workspace (default `current` scope), the
   * redundant workspace header is hidden (groups render directly); in `all`
   * scope, clicking the current workspace's Quiet Swatch header name opens its
   * overview and browser Back returns to the tab.
   *
   * Steps:
   * 1. Set viewport 1024×768; open the first window of A's session on default
   *    single-workspace scope.
   * 2. Assert A's workspace header is hidden while its group renders directly.
   * 3. Click the `All` chip so Quiet Swatch workspace headers render.
   * 4. Click A's `Open {A} overview` button.
   * 5. Assert the URL is `/${A}` and `Workspace Overview` renders; Go back and
   *    assert the URL is the tab route again.
   */
  test("single-workspace hides header; ALL scope workspace name opens its overview", async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
    const tabPath = await openTabOfA(page);

    await expect(header(page, TMUX_SERVER_A)).toHaveCount(0);
    await page.getByTestId("work-filter-all").click();

    const hdr = header(page, TMUX_SERVER_A);
    await expect(hdr).toBeVisible();
    await hdr.getByRole("button", { name: new RegExp(`^Open ${TMUX_SERVER_A} overview`) }).click();

    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_A}$`));
    await expect(page.getByText("Workspace Overview")).toBeVisible();

    await page.goBack();
    await expect.poll(() => new URL(page.url()).pathname).toBe(tabPath);
  });

  /**
   * Proves: in ALL scope, another workspace's name opens THAT workspace's
   * overview (not its last tab) without writing B's saved fold state (once
   * B is current its group follows the current-workspace default), and its
   * chevron folds the group list without navigating.
   *
   * Steps:
   * 1. Seed scope `all`; set viewport 1024×768; open a tab of A.
   * 2. Read B's saved fold key (`hexokit-panel-sessions-{B}`).
   * 3. Click B's `Open {B} overview` button; assert the URL is `/${B}`,
   *    `Workspace Overview` renders, and B's saved fold key is unchanged.
   * 4. Read B's chevron `aria-expanded`, click it, and assert the value flips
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
    const foldKey = `hexokit-panel-sessions-${TMUX_SERVER_B}`;
    const savedBefore = await page.evaluate((k) => localStorage.getItem(k), foldKey);
    await hdrB.getByRole("button", { name: new RegExp(`^Open ${TMUX_SERVER_B} overview`) }).click();
    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_B}$`));
    await expect(page.getByText("Workspace Overview")).toBeVisible();
    expect(await page.evaluate((k) => localStorage.getItem(k), foldKey)).toBe(savedBefore);

    const chevron = header(page, TMUX_SERVER_B).getByRole("button", { name: /(Collapse|Expand) .* groups/ });
    const before = await chevron.getAttribute("aria-expanded");
    await chevron.click();
    await expect(chevron).toHaveAttribute("aria-expanded", before === "true" ? "false" : "true");
    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_B}$`));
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

  /**
   * Proves: `Workspace: Fold/Unfold` is omitted only on routes that mount no
   * sidebar (like `NotFoundPage` at `/board/x/y`), while routes that host the
   * persistent sidebar (`/` and `ServerNotFound`) list `Workspace: Fold/Unfold`
   * and `Workspace: Overview`.
   *
   * Steps:
   * 1. Seed `all` scope and desktop viewport.
   * 2. On `/board/x/y` (`NotFoundPage`), open the palette, filter `Fold/Unfold`,
   *    and assert no `Workspace: Fold/Unfold` option is listed.
   * 3. On `/` (`HostOverviewPage`) and an unknown workspace (`ServerNotFound`),
   *    open the palette and assert `Workspace: Fold/Unfold` options ARE listed,
   *    and on `/` assert `Workspace: Overview {B}` is listed.
   */
  test("Palette: no Fold/Unfold where no sidebar can host it", async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-panel-sessions-scope", "all");
    });
    await page.setViewportSize(DESKTOP_VIEWPORT);

    await page.goto("/board/x/y");
    await expect(page.getByText(/not found/i).first()).toBeVisible({ timeout: READY_TIMEOUT });
    let input = await openPalette(page);
    await input.fill("Fold/Unfold");
    await expect(page.getByRole("option", { name: /^Workspace: Fold\/Unfold/ }), "/board/x/y").toHaveCount(0);
    await page.keyboard.press("Escape");

    const sidebarPages = [
      { path: "/", ready: page.getByText(TMUX_SERVER_B).first() },
      { path: `/hdr-missing-${Date.now()}`, ready: page.getByText("Workspace not found") },
    ];
    for (const { path, ready } of sidebarPages) {
      await page.goto(path);
      await expect(ready).toBeVisible({ timeout: READY_TIMEOUT });

      input = await openPalette(page);
      await input.fill("Fold/Unfold");
      await expect(page.getByRole("option", { name: /^Workspace: Fold\/Unfold/ }).first(), path).toBeVisible();
      if (path === "/") {
        await input.fill(`Workspace: Overview ${TMUX_SERVER_B}`);
        await expect(
          page.getByRole("option", { name: new RegExp(`Workspace: Overview ${TMUX_SERVER_B}`) }),
        ).toHaveCount(1);
      }
      await page.keyboard.press("Escape");
    }
  });

  /**
   * Proves: on a tab in ALL scope, `Workspace: Fold/Unfold {B} groups` is
   * listed and folds B's group exactly like its chevron, without navigating.
   *
   * Steps:
   * 1. Seed scope `all`; set viewport 1024×768; open a tab of A.
   * 2. Read B's chevron `aria-expanded`.
   * 3. Run `Workspace: Fold/Unfold {B} groups` from the palette.
   * 4. Assert the chevron's `aria-expanded` flipped and the URL is unchanged.
   */
  test("Palette: Fold/Unfold folds another workspace's groups on a tab", async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-panel-sessions-scope", "all");
    });
    await page.setViewportSize(DESKTOP_VIEWPORT);
    const tabPath = await openTabOfA(page);

    const chevron = header(page, TMUX_SERVER_B).getByRole("button", { name: /(Collapse|Expand) .* groups/ });
    await expect(chevron).toBeVisible({ timeout: READY_TIMEOUT });
    const before = await chevron.getAttribute("aria-expanded");

    const input = await openPalette(page);
    await input.fill(`Workspace: Fold/Unfold ${TMUX_SERVER_B} groups`);
    await page.keyboard.press("Enter");

    await expect(chevron).toHaveAttribute("aria-expanded", before === "true" ? "false" : "true");
    await expect.poll(() => new URL(page.url()).pathname).toBe(tabPath);
  });

  /**
   * Proves: on a board with the sidebar closed, `Workspace: Fold/Unfold {B}
   * groups` opens the sidebar and then folds/unfolds B's group through the
   * real chevron's toggle — the mount-then-toggle path.
   *
   * Steps:
   * 1. Pin A's window to a board; seed scope `all` and the sidebar closed;
   *    set viewport 1024×768; open the board.
   * 2. Run `Workspace: Fold/Unfold {B} groups` from the palette.
   * 3. Assert the sidebar is shown and B — collapsed by default on a board —
   *    is now unfolded: its saved fold key is `true` and its chevron reads
   *    `aria-expanded="true"`.
   */
  test("Palette: Fold/Unfold on a board opens the closed sidebar and folds", async ({ page }) => {
    await page.goto(`/${TMUX_SERVER_A}`);
    const win = await resolveWindow(page, TMUX_SERVER_A, SESSION_A);
    await pinWindow(page.request, BOARD, TMUX_SERVER_A, win.windowId);
    trackPin({ board: BOARD, server: TMUX_SERVER_A, windowId: win.windowId });

    await page.addInitScript(() => {
      localStorage.setItem("hexokit-panel-sessions-scope", "all");
      localStorage.setItem("hexokit-sidebar-open", "false");
    });
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await page.goto(`/board/${BOARD}`);
    const sidebar = page.locator("aside[aria-label='Sidebar']");
    await expect(page.getByRole("button", { name: /Toggle (sidebar|navigation)/ }).first()).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(sidebar).toHaveCount(0);

    const input = await openPalette(page);
    await input.fill(`Workspace: Fold/Unfold ${TMUX_SERVER_B} groups`);
    await page.keyboard.press("Enter");

    await expect(sidebar).toBeVisible();
    const foldKey = `hexokit-panel-sessions-${TMUX_SERVER_B}`;
    await expect.poll(() => page.evaluate((k) => localStorage.getItem(k), foldKey)).toBe("true");
    await expect(
      header(page, TMUX_SERVER_B).getByRole("button", { name: /(Collapse|Expand) .* groups/ }),
    ).toHaveAttribute("aria-expanded", "true");
  });

  // Touch input (`hasTouch` flips Chromium's coarse-pointer media queries) so
  // the case exercises the phone layout and real taps, not mouse clicks.
  test.describe("touch", () => {
    test.use({ hasTouch: true, viewport: MOBILE_VIEWPORT });

    /**
     * Proves: on a phone in ALL scope, tapping the Quiet Swatch workspace name
     * opens the overview and closes the drawer, which would otherwise cover it.
     *
     * Steps:
     * 1. Seed `all` scope so Quiet Swatch workspace headers render on mobile.
     * 2. With touch input at 375×812, open a tab of A by URL and wait for the
     *    `Toggle navigation` button.
     * 3. Tap the drawer toggle; tap A's `Open {A} overview` button.
     * 4. Assert the URL is `/${A}` and the drawer (`nav[aria-label='Groups']`)
     *    is hidden.
     */
    test("Mobile: the workspace name opens the overview and closes the drawer", async ({ page }) => {
      await page.addInitScript(() => {
        localStorage.setItem("hexokit-panel-sessions-scope", "all");
      });
      await page.goto(`/${TMUX_SERVER_A}`);
      const win = await resolveWindow(page, TMUX_SERVER_A, SESSION_A);
      await page.goto(`/${TMUX_SERVER_A}/${encodeURIComponent(win.windowId)}`);
      const toggle = page.getByRole("button", { name: "Toggle navigation" });
      await expect(toggle).toBeVisible({ timeout: READY_TIMEOUT });

      await toggle.tap();
      await header(page, TMUX_SERVER_A)
        .getByRole("button", { name: new RegExp(`^Open ${TMUX_SERVER_A} overview`) })
        .tap();

      await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER_A}$`));
      await expect(page.locator("nav[aria-label='Groups']")).toBeHidden();
    });
  });
});
