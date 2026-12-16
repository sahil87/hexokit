import { test, expect } from "@playwright/test";
import { gotoServerReady, gotoWindow, resolveWindow, READY_TIMEOUT } from "./_ready";
import { TMUX_SERVER, createSession, killSession } from "./_tmux";

/**
 * Behavioural contract for the persistent `+ New` split button: its placement
 * in the sidebar head (and the head-less fallback), the route-varying instant
 * primary, the caret menu, the per-group `+` at rest, and the absence of the
 * retired create doors (the window switcher's footer, the Workspaces panel
 * `+`).
 *
 * Shared setup: `beforeAll` seeds one detached session on the isolated e2e
 * tmux server (so the sidebar has a group and `/$server` resolves a target);
 * `afterAll` kills it. Create requests are intercepted with
 * `page.route("**\/api/sessions*")` and fulfilled with a 201, so no test
 * mutates real tmux — the seam under test is the request the UI issues.
 * Desktop viewport (1024×768) except the mobile describe (375×812, touch).
 */

const SEED_SESSION = `e2e-newsplit-${process.pid}`;

test.describe("New split button (desktop)", () => {
  test.beforeAll(() => {
    createSession(SEED_SESSION);
  });
  test.afterAll(() => {
    killSession(SEED_SESSION);
  });

  /**
   * Proves: with the sidebar open, `+ New ▾` lives in Row 1 right and `Toggle navigation`
   * lives in Row 1 left while `SidebarHead` holds the unique `HexoKit home` anchor,
   * and clicking `+ New ▾ -> New tab` creates an unnamed tab.
   *
   * Steps:
   * 1. Intercept `POST /api/sessions/*\/windows*`, capturing the body.
   * 2. Open the seed group's first window's terminal route.
   * 3. Assert the trigger reads `+ New` inside Row 1 (`browser-host-strip`),
   *    `Toggle navigation` is visible in Row 1, and `HexoKit home` appears once.
   * 4. Open `+ New ▾` and click `New tab`; poll for the captured request; assert no `name`.
   */
  test("terminal route: + New menu creates an unnamed tab", async ({ page }) => {
    let body: Record<string, unknown> | null = null;
    await page.route("**/api/sessions/*/windows*", async (route) => {
      if (route.request().method() !== "POST") return route.fallback();
      body = route.request().postDataJSON() as Record<string, unknown>;
      return route.fulfill({ status: 201, contentType: "application/json", body: '{"ok":true}' });
    });
    await page.goto(`/${TMUX_SERVER}`);
    const win = await resolveWindow(page, TMUX_SERVER, SEED_SESSION);
    await gotoWindow(page, TMUX_SERVER, win.windowId);

    const row1 = page.getByTestId("browser-host-strip");
    const trigger = row1.getByTestId("new-split-caret");
    await expect(trigger).toHaveText("+ New");
    await expect(row1.getByRole("button", { name: "Toggle navigation" })).toBeVisible();
    await expect(page.getByTestId("sidebar-head").getByLabel("HexoKit home")).toBeVisible();
    await expect(page.getByLabel("HexoKit home")).toHaveCount(1);

    await trigger.click();
    await page.getByTestId("new-split-menu").getByRole("menuitem", { name: "New tab", exact: true }).click();
    await expect.poll(() => body, { timeout: 5_000 }).not.toBeNull();
    expect(body).not.toHaveProperty("name");
  });

  /**
   * Proves: `+ New ▾` opens the Creation Triad menu grouped into `IN <ws> › <group>`,
   * `WORKSPACES & GROUPS`, and `OTHER`; `New group` opens the name prompt, and
   * `Workspaces & repos…` opens `WorkspaceLauncherOverlay`.
   *
   * Steps:
   * 1. Open the seed group's first window's terminal route.
   * 2. Open `+ New ▾`; assert the Creation Triad headers and rows (`New tab`,
   *    `New tab… (launcher)`, `Split new tab…`, `Workspaces & repos…`, `New group`,
   *    `Tab at folder…`, `Web tab…`).
   * 3. Click `New group`; assert the `New group` name dialog opens, then close it.
   * 4. Reopen `+ New ▾` and click `Workspaces & repos…`; assert `WorkspaceLauncherOverlay` blooms.
   */
  test("caret menu shows Creation Triad; New group opens prompt and Workspaces & repos opens launcher", async ({ page }) => {
    await page.goto(`/${TMUX_SERVER}`);
    const win = await resolveWindow(page, TMUX_SERVER, SEED_SESSION);
    await gotoWindow(page, TMUX_SERVER, win.windowId);

    await page.getByTestId("new-split-caret").click();
    const menu = page.getByTestId("new-split-menu");
    await expect(menu).toContainText(`IN ${TMUX_SERVER} › ${SEED_SESSION}`);
    await expect(menu).toContainText("WORKSPACES & GROUPS");
    await expect(menu).toContainText("OTHER");
    for (const name of [
      "New tab",
      "New tab… (launcher)",
      "Split new tab…",
      "Workspaces & repos…",
      "New group",
      "Tab at folder…",
      "Web tab…",
    ]) {
      await expect(menu.getByRole("menuitem", { name, exact: true })).toBeVisible();
    }
    await menu.getByRole("menuitem", { name: /New group/ }).click();
    await expect(page.getByRole("dialog", { name: "New group" })).toBeVisible();
    await page.keyboard.press("Escape");

    await page.getByTestId("new-split-caret").click();
    await page.getByTestId("new-split-menu").getByRole("menuitem", { name: /Workspaces & repos…/ }).click();
    await expect(page.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "bloomed");
  });

  /**
   * Proves: on the server route the trigger reads `+ New`, the menu has no tab
   * rows, and `New group` opens the name prompt.
   *
   * Steps:
   * 1. Open `/$server`; assert the trigger reads `+ New`.
   * 2. Open `+ New ▾`; assert there is no `New tab` row and `New group` is visible.
   */
  test("server route: + New menu shows group and workspace rows without tab rows", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER, SEED_SESSION);

    const trigger = page.getByTestId("new-split-caret");
    await expect(trigger).toHaveText("+ New");
    await trigger.click();
    const menu = page.getByTestId("new-split-menu");
    await expect(menu.getByRole("menuitem", { name: "New tab", exact: true })).toHaveCount(0);
    await expect(menu.getByRole("menuitem", { name: /New group/ })).toBeVisible();
    await expect(menu.getByRole("menuitem", { name: /Workspaces & repos…/ })).toBeVisible();
  });

  /**
   * Proves: closing the sidebar hides `sidebar-head` and reveals the compact `[⬡]`
   * brand anchor in Row 2 while `+ New` stays stably anchored in Row 1 right.
   *
   * Steps:
   * 1. Open `/$server`; click `Toggle navigation` in Row 1 to close the sidebar.
   * 2. Assert `sidebar-head` disappears, `[⬡]` (`HexoKit home`) moves into `<header>`,
   *    and `+ New` remains in Row 1 (`browser-host-strip`).
   * 3. Click the toggle again; assert `sidebar-head` returns and `+ New` stays in Row 1.
   */
  test("sidebar closed: an icon-only split follows the hamburger", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER, SEED_SESSION);
    const row1 = page.getByTestId("browser-host-strip");
    const toggle = row1.getByRole("button", { name: "Toggle navigation" });
    await toggle.click();
    await expect(page.getByTestId("sidebar-head")).toHaveCount(0);
    await expect(page.locator("header").getByLabel("HexoKit home")).toBeVisible();
    await expect(row1.getByTestId("new-split-caret")).toHaveText("+ New");

    await toggle.click();
    await expect(page.getByTestId("sidebar-head")).toBeVisible();
    await expect(row1.getByTestId("new-split-caret")).toHaveText("+ New");
  });

  /**
   * Proves: each group row carries a `+` visible at rest that creates a tab in
   * THAT group, and the retired doors are gone — the window switcher has no
   * create footer and the Workspaces panel has no header `+`.
   *
   * Steps:
   * 1. Intercept `POST /api/sessions/*\/windows*`, capturing the URL.
   * 2. Open `/$server`; assert the seed group's `New tab in <group>` button is
   *    visible without hovering and no `New workspace` button exists.
   * 3. Click it; poll for the captured request and assert it targets the seed
   *    group.
   * 4. Open a window's terminal route, open `Switch tab`; assert no
   *    `+ New Tab` / `+ New Agent` items.
   */
  test("per-group + at rest creates in that group; retired doors are gone", async ({ page }) => {
    let url: string | null = null;
    await page.route("**/api/sessions/*/windows*", async (route) => {
      if (route.request().method() !== "POST") return route.fallback();
      url = route.request().url();
      return route.fulfill({ status: 201, contentType: "application/json", body: '{"ok":true}' });
    });
    await gotoServerReady(page, TMUX_SERVER, SEED_SESSION);

    const plus = page.getByRole("button", { name: `New tab in ${SEED_SESSION}` });
    await expect(plus).toBeVisible();
    await expect(page.getByRole("button", { name: "New workspace" })).toHaveCount(0);
    await plus.click();
    await expect.poll(() => url, { timeout: 5_000 }).toContain(`/api/sessions/${SEED_SESSION}/windows`);

    const win = await resolveWindow(page, TMUX_SERVER, SEED_SESSION);
    await gotoWindow(page, TMUX_SERVER, win.windowId);
    await expect(page.getByTestId("minimal-terminal-heading")).toBeVisible();
    await expect(page.getByLabel("Switch tab")).toHaveCount(0);
    await expect(page.getByRole("menuitem", { name: "+ New Tab" })).toHaveCount(0);
    await expect(page.getByRole("menuitem", { name: "+ New Agent" })).toHaveCount(0);
  });

  /**
   * Proves: the per-group `+` is operable from the keyboard — Enter and Space
   * on the focused button create a tab in that group and do NOT navigate (the
   * tree's row-activation handler must leave controls inside a row alone).
   *
   * Steps:
   * 1. Intercept `POST /api/sessions/*\/windows*`, counting requests.
   * 2. Open `/$server`; focus the seed group's `New tab in <group>` button.
   * 3. Press Enter; poll for one request; assert the URL is still `/$server`.
   * 4. Press Space; poll for the second request; assert the URL is unchanged.
   */
  test("per-group + activates from the keyboard without navigating", async ({ page }) => {
    let posts = 0;
    await page.route("**/api/sessions/*/windows*", async (route) => {
      if (route.request().method() !== "POST") return route.fallback();
      posts++;
      return route.fulfill({ status: 201, contentType: "application/json", body: '{"ok":true}' });
    });
    await gotoServerReady(page, TMUX_SERVER, SEED_SESSION);
    const plus = page.getByRole("button", { name: `New tab in ${SEED_SESSION}` });
    await plus.focus();
    await page.keyboard.press("Enter");
    await expect.poll(() => posts, { timeout: 5_000 }).toBe(1);
    await page.keyboard.press("Space");
    await expect.poll(() => posts, { timeout: 5_000 }).toBe(2);
    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER}/?$`));
  });

  /**
   * Proves: the Host page carries a plain `+ Workspace` button with no caret
   * that opens `WorkspaceLauncherOverlay` directly on desktop.
   *
   * Steps:
   * 1. Open `/`; wait for the top bar.
   * 2. Assert the button reads `+ Workspace` and there is no caret.
   * 3. Click it; assert `WorkspaceLauncherOverlay` opens in bloomed mode.
   */
  test("host page: + Workspace opens WorkspaceLauncherOverlay directly", async ({ page }) => {
    await page.goto("/");
    const primary = page.getByTestId("new-split-primary");
    await expect(primary).toHaveText("+ Workspace", { timeout: READY_TIMEOUT });
    await expect(page.getByTestId("new-split-caret")).toHaveCount(0);
    await primary.click();
    await expect(page.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "bloomed");
  });

  /**
   * Proves: holding the platform action modifier tier (`Shift+Control` on Linux)
   * for ≥320 ms displays zero-layout-shift completion keycap badges across Row 1
   * controls (`S`, `[`, `]`, `1`–`4`, etc.) and clears immediately on release.
   *
   * Steps:
   * 1. Open a terminal route and wait for Row 1 controls to mount.
   * 2. Hold `Control` + `Shift` for 400 ms; assert `modifier-hint-badge` overlays appear.
   * 3. Release `Shift` and `Control`; assert all `modifier-hint-badge` overlays vanish.
   */
  test("holding modifier tier for >=320ms shows zero-layout-shift completion keycap badges", async ({ page }) => {
    await page.goto(`/${TMUX_SERVER}`);
    const win = await resolveWindow(page, TMUX_SERVER, SEED_SESSION);
    await gotoWindow(page, TMUX_SERVER, win.windowId);

    await expect(page.getByTestId("modifier-hint-badge")).toHaveCount(0);
    await page.keyboard.down("Control");
    await page.keyboard.down("Shift");
    await expect(page.getByTestId("modifier-hint-badge").first()).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("Shift");
    await page.keyboard.up("Control");
    await expect(page.getByTestId("modifier-hint-badge")).toHaveCount(0);
  });
});

test.describe("New split button (mobile drawer)", () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true });

  test.beforeAll(() => {
    createSession(SEED_SESSION);
  });
  test.afterAll(() => {
    killSession(SEED_SESSION);
  });

  /**
   * Proves: below `sm` the top bar carries no New control; the drawer's brand
   * row does, at the coarse 40px height, with the caret menu available.
   *
   * Steps:
   * 1. Open `/$server` at 375×812; assert no split in the top bar.
   * 2. Open the drawer via `Toggle navigation`.
   * 3. Assert the split sits in the drawer's first row and is ≥ 40px tall.
   * 4. Open its caret; assert the menu box lies inside the viewport and the
   *    drawer, every row is hit-testable at its center, and clicking
   *    `Workspace…` (the right-most-reaching row) opens the New sheet.
   */
  test("the drawer's brand row carries the split at the coarse height", async ({ page }) => {
    await page.goto(`/${TMUX_SERVER}`);
    await expect(page.getByRole("button", { name: "Toggle navigation" })).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.locator("header").getByTestId("new-split")).toHaveCount(0);

    await page.getByRole("button", { name: "Toggle navigation" }).click();
    const sidebar = page.getByRole("navigation", { name: "Groups" });
    const split = sidebar.getByTestId("new-split");
    await expect(split).toBeVisible();
    const box = (await split.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(40);

    await sidebar.getByTestId("new-split-caret").click();
    const menu = sidebar.getByTestId("new-split-menu");
    await expect(menu.getByRole("menuitem", { name: /New group/ })).toBeVisible();

    const menuBox = (await menu.boundingBox())!;
    const drawerBox = (await sidebar.boundingBox())!;
    const viewport = page.viewportSize()!;
    expect(menuBox.x).toBeGreaterThanOrEqual(0);
    expect(menuBox.x + menuBox.width).toBeLessThanOrEqual(viewport.width);
    expect(menuBox.x).toBeGreaterThanOrEqual(drawerBox.x - 1);
    expect(menuBox.x + menuBox.width).toBeLessThanOrEqual(drawerBox.x + drawerBox.width + 1);
    // Every row's center hits the row itself, not a background element.
    for (const row of await menu.getByRole("menuitem").all()) {
      const box = (await row.boundingBox())!;
      const hit = await row.evaluate(
        (el, [x, y]) => el.contains(document.elementFromPoint(x, y)),
        [box.x + box.width / 2, box.y + box.height / 2],
      );
      expect(hit).toBe(true);
    }

    await menu.getByRole("menuitem", { name: /Workspaces & repos…/ }).click();
    await expect(page.getByRole("button", { name: "Workspace", exact: true, pressed: true })).toBeVisible();
  });
});
