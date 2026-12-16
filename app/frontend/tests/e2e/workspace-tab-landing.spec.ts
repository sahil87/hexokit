import { test, expect } from "@playwright/test";
import { execFileSync } from "child_process";
import { TMUX_FAMILY, killServer } from "./_tmux";
import { READY_TIMEOUT, openPalette } from "./_ready";
import { mockStateSocket } from "./_state-socket-mock";

/**
 * End-to-end verification of workspace navigation improvements:
 * 1. Host Overview (`/`) keeps the persistent sidebar visible, orders
 *    `Workspaces` ahead of `Boards`, `Host Health`, and `Services`, and clicking
 *    an unvisited workspace tile lands directly in its tab via `defaultWindowId`.
 * 2. Creating a workspace from Host Overview lands straight in its live terminal
 *    tab (`/$server/$window`, never `/$server`).
 * 3. Killing the active workspace switches directly to the surviving MRU
 *    non-infra workspace's live tab (with a toast) instead of ejecting to `/`.
 * 4. Dead `/$server` bookmarks render `ServerNotFound` inside `<Shell>` with
 *    the sidebar and clickable quick-jump buttons for surviving workspaces.
 *
 * Shared setup: real-tmux tests use isolated sockets under `TMUX_FAMILY` and
 * tear them down in `afterAll`. Tests exercising non-infra workspace fallback
 * (which excludes `rk-test-*` sockets by design) stub `/api/servers` and
 * `/api/servers/kill` with regular workspace names `"alpha"` and `"beta"`.
 */

const RUN_ID = `${process.pid}-${Date.now().toString(36).slice(-4)}`;
const WS_A = `${TMUX_FAMILY}nav-a-${RUN_ID}`;
const WS_B = `${TMUX_FAMILY}nav-b-${RUN_ID}`;

function createTempServer(name: string): void {
  execFileSync("tmux", ["-L", name, "new-session", "-d", "-s", "main"], {
    stdio: "pipe",
  });
}

test.describe("Workspace tab landing & Host Overview sidebar", () => {
  test.afterAll(() => {
    for (const s of [WS_A, WS_B]) {
      killServer(s);
    }
  });

  /**
   * Proves: Host Overview (`/`) mounts the persistent sidebar, orders
   * Workspaces above Boards, Host Health, and Services, shows group/tab counts
   * on workspace tiles, and clicking an unvisited workspace tile lands directly
   * in its live tab (`/$server/$window`).
   *
   * Steps:
   * 1. Start a fresh tmux workspace `WS_A` that this browser has never visited.
   * 2. Open `/` at desktop width; assert the sidebar `<aside>` and top-bar
   *    sidebar toggle are visible.
   * 3. Assert the zone heading order places `Workspaces` ahead of `Boards`,
   *    `Host Health`, and `Services`.
   * 4. Click `WS_A`'s tile in the `Workspaces` region and assert the URL lands
   *    directly on `/{WS_A}/{N}` (not bare `/{WS_A}`).
   */
  test("Host Overview keeps the sidebar visible, orders Workspaces first, and cold-switches straight to a tab", async ({
    page,
  }) => {
    createTempServer(WS_A);
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/");

    await expect(page.locator("aside")).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.getByRole("button", { name: "Toggle navigation" })).toBeVisible();

    const h2Texts = await page.locator("h2").allTextContents();
    const wsIdx = h2Texts.indexOf("Workspaces");
    const boardsIdx = h2Texts.indexOf("Boards");
    const healthIdx = h2Texts.indexOf("Host Health");
    const servicesIdx = h2Texts.indexOf("Services");
    expect(wsIdx).toBeGreaterThanOrEqual(0);
    expect(boardsIdx).toBeGreaterThan(wsIdx);
    expect(healthIdx).toBeGreaterThan(boardsIdx);
    expect(servicesIdx).toBeGreaterThan(healthIdx);

    const workspacesZone = page.getByRole("region", { name: "Workspaces" });
    const tile = workspacesZone.getByRole("button", { name: new RegExp(WS_A) });
    await expect(tile).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(tile).toContainText("1 group · 1 tab");

    await tile.click();
    await expect(page).toHaveURL(new RegExp(`/${WS_A}/\\d+(?:$|[/?#])`), {
      timeout: READY_TIMEOUT,
    });
  });

  /**
   * Proves: creating a workspace from Host Overview lands directly in its
   * initial live terminal tab (`/$server/$window`) with no intermediate
   * `/$server` overview entry in browser Back history.
   *
   * Steps:
   * 1. Open `/` at desktop width and click `+ New workspace`.
   * 2. Enter `WS_B` and click `Create`.
   * 3. Assert the URL lands directly on `/{WS_B}/{N}` and renders the live
   *    `.xterm` terminal.
   * 4. Press browser Back and assert the URL returns directly to `/`.
   */
  test("creating a workspace from Host Overview lands directly in its live tab", async ({
    page,
  }) => {
    test.setTimeout(45_000);
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/");

    await page.getByRole("button", { name: "+ New workspace" }).click();
    const nameInput = page.getByRole("textbox", { name: "Workspace name" });
    await expect(nameInput).toBeVisible({ timeout: READY_TIMEOUT });
    await nameInput.fill(WS_B);
    await page.getByRole("button", { name: "Create", exact: true }).click();

    await expect(page).toHaveURL(new RegExp(`/${WS_B}/\\d+(?:$|[/?#])`), {
      timeout: READY_TIMEOUT,
    });
    await expect(page.locator(".xterm")).toBeVisible({ timeout: READY_TIMEOUT });

    await page.goBack();
    await expect(page).toHaveURL(/\/(?:$|[?#])/, { timeout: READY_TIMEOUT });
  });

  /**
   * Proves: killing the currently viewed workspace via `ServerDialogs`
   * navigates directly to the surviving MRU non-infra workspace's landing tab
   * with a descriptive toast instead of ejecting to `/`.
   *
   * Steps:
   * 1. Stub `/api/servers` with non-infra workspaces `alpha` (`defaultWindowId: "@2"`)
   *    and `beta` (`defaultWindowId: "@0"`), and stub `/api/servers/kill`.
   * 2. Seed `hexokit-recent-servers` with `["beta", "alpha"]` and open `/beta/0`.
   * 3. Open the command palette, trigger `Workspace: Kill beta`, and confirm.
   * 4. Assert the URL replaces directly to `/alpha/2` and the toast
   *    `Killed "beta" — switched to "alpha"` is visible.
   */
  test("killing the current workspace switches directly to the surviving MRU workspace tab", async ({
    page,
  }) => {
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-recent-servers", JSON.stringify(["beta", "alpha"]));
    });
    await page.routeWebSocket("**/ws/terminals", () => {});
    await mockStateSocket(page, {
      sessionsByServer: {
        beta: JSON.stringify([
          {
            name: "main",
            windows: [
              {
                index: 0,
                windowId: "@0",
                name: "shell",
                worktreePath: "/tmp/beta",
                activity: "idle",
                isActiveWindow: true,
                activityTimestamp: 0,
              },
            ],
          },
        ]),
        alpha: JSON.stringify([
          {
            name: "main",
            windows: [
              {
                index: 0,
                windowId: "@2",
                name: "shell",
                worktreePath: "/tmp/alpha",
                activity: "idle",
                isActiveWindow: true,
                activityTimestamp: 0,
              },
            ],
          },
        ]),
      },
    });
    let killed = false;
    await page.route("**/api/servers", async (route) => {
      if (route.request().method() !== "GET") {
        await route.continue();
        return;
      }
      const list = killed
        ? [{ name: "alpha", sessionCount: 1, windowCount: 1, defaultWindowId: "@2", managed: true }]
        : [
            { name: "alpha", sessionCount: 1, windowCount: 1, defaultWindowId: "@2", managed: true },
            { name: "beta", sessionCount: 1, windowCount: 1, defaultWindowId: "@0", managed: true },
          ];
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify(list),
      });
    });
    await page.route("**/api/servers/kill", async (route) => {
      killed = true;
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true }),
      });
    });

    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/beta/0");
    await expect(page.locator("aside")).toBeVisible({ timeout: READY_TIMEOUT });

    const search = await openPalette(page);
    await search.fill("Workspace: Kill beta");
    await page.keyboard.press("Enter");

    const confirmBtn = page.getByRole("button", { name: "Kill", exact: true });
    await expect(confirmBtn).toBeVisible({ timeout: READY_TIMEOUT });
    await confirmBtn.click();

    await expect(page).toHaveURL(/\/alpha\/2(?:$|[/?#])/, {
      timeout: READY_TIMEOUT,
    });
    await expect(
      page.getByText('Killed "beta" — switched to "alpha"'),
    ).toBeVisible({ timeout: READY_TIMEOUT });
  });

  /**
   * Proves: opening a dead/unknown `/$server` URL keeps the sidebar visible
   * inside `<Shell>` and offers clickable quick-jump buttons for surviving
   * non-infra workspaces alongside the link to `/`.
   *
   * Steps:
   * 1. Stub `/api/servers` with surviving non-infra workspace `alpha` (`defaultWindowId: "@5"`).
   * 2. Navigate directly to `/missing-workspace`.
   * 3. Assert `Workspace not found`, the sidebar `<aside>`, and the `alpha`
   *    quick-jump button are visible.
   * 4. Click `alpha` and assert the URL switches straight to `/alpha/5`.
   */
  test("ServerNotFound keeps the sidebar visible and offers surviving workspace quick-jump buttons", async ({
    page,
  }) => {
    await page.route("**/api/servers", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([
          { name: "alpha", sessionCount: 1, windowCount: 1, defaultWindowId: "@5", managed: true },
        ]),
      });
    });

    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/missing-workspace");

    await expect(
      page.getByRole("heading", { name: "Workspace not found" }),
    ).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.locator("aside")).toBeVisible();

    const jumpBtn = page.getByRole("button", { name: "alpha", exact: true });
    await expect(jumpBtn).toBeVisible({ timeout: READY_TIMEOUT });
    await jumpBtn.click();

    await expect(page).toHaveURL(/\/alpha\/5(?:$|[/?#])/, {
      timeout: READY_TIMEOUT,
    });
  });
});
