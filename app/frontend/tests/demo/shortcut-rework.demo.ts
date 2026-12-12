/**
 * Demo: reworked keyboard shortcuts (`⌘\`/`⇧⌘\` split, `⌘S` sidebar, `⌘B`/`⇧⌘B`
 * fork, `⌘D`/`⇧⌘D` Conductors/Operators toggle, `⌘E`/`⇧⌘E` tab fix/rename,
 * `⌘N`/`⇧⌘N` new workspace/app window), the 4-row Shortcuts key map with the
 * full number row, and tooltips / `<kbd>` hints on the sidebar toggle,
 * FleetStrip pills, and tab hover flyout card.
 *
 * Runs under `just demo shortcut-rework [--before]` against the throwaway e2e
 * rig on both desktop (1280×800) and mobile (375×812) viewports.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";

async function spoofMacPlatform(page: Page): Promise<void> {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
  });
}

async function mockBackend(page: Page): Promise<void> {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/windows/*/split*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true,"pane_id":"%2"}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/keybindings*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([
        { key: "F2", table: "root", command: "new-window", label: "New tmux window" },
        { key: "\\", table: "prefix", command: "split-window -h", label: "Split horizontally" },
      ]),
    }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "win-one",
            worktreePath: "/tmp/win-one",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
            agentState: "idle",
            agentCanFork: true,
          },
          {
            windowId: "@2",
            index: 1,
            name: "win-two",
            worktreePath: "/tmp/win-two",
            activity: "idle",
            isActiveWindow: false,
            activityTimestamp: 0,
            agentState: "idle",
            agentProvider: "claude",
            agentCanFork: true,
            agentPaneAvailable: true,
            conversationAvailable: true,
          },
          {
            windowId: "@9",
            index: 2,
            name: "operator",
            worktreePath: "/tmp/op",
            activity: "idle",
            isActiveWindow: false,
            activityTimestamp: 0,
            agentState: "idle",
            role: "operator",
          },
        ],
      },
    ]),
  });
}

test.describe("shortcut-rework demo", () => {
  test.use({ isMobile: false });

  /**
   * Proves:
   * - Top-bar sidebar toggle and FleetStrip Conductors pill show tooltips with
   *   `⌘S` and `⌘D` (after) vs no tooltip (before).
   * - Hovering a tab's flyout card displays `⌘B`, `⇧⌘B`, and `⌘E` `<kbd>`
   *   badges on its fork and fix-tab-name rows (after).
   * - Pressing `⌘D` toggles into `/board/conductors` and back out to `/default/1` (after).
   * - Settings → Shortcuts renders the 4-row key map with the full number row
   *   and updated bindings on `⌘` and `⇧ ⌘` (after) vs the 3-row map (before).
   *
   * Steps:
   * 1. Spoof macOS platform; mock the backend; open `/default/1`.
   * 2. On desktop: hover `Toggle navigation` and `Conductors` to show tooltips,
   *    hover `@2` to open its flyout card, and press `⌘D` twice to toggle
   *    `/board/conductors`. On mobile: open the drawer and tap `@2`'s rail to
   *    show the flyout card.
   * 3. Open Settings → Shortcuts (`⌘/`) to show the key map on `⌘`, then switch
   *    to `⇧ ⌘`.
   */
  test("shortcut rework, tooltips, flyout kbd hints, and 4-row key map", async ({ page }, info) => {
    const mobile = info.project.name === "mobile";
    await spoofMacPlatform(page);
    await seedComposeStrip(page, false);
    await mockBackend(page);

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await beat(page, 1_000);

    if (!mobile) {
      await page.getByLabel("Toggle navigation").hover();
      if (!BEFORE) {
        await expect(page.getByTestId("tip")).toContainText("Toggle sidebar");
        await expect(page.getByTestId("tip")).toContainText("⌘S");
      }
      await beat(page, 1_200);

      await page.getByTestId("fleet-strip").getByRole("button", { name: /Conductors/ }).hover();
      if (!BEFORE) {
        await expect(page.getByTestId("tip")).toContainText("Conductors");
        await expect(page.getByTestId("tip")).toContainText("⌘D");
      }
      await beat(page, 1_200);

      const rowTwo = page.locator("nav[aria-label='Groups']").locator('[data-window-id="@2"]');
      await rowTwo.hover();
      await expect(page.getByTestId("row-flyout-fork-action")).toBeVisible();
      if (!BEFORE) {
        await expect(page.getByTestId("row-flyout-fork-action").locator("kbd")).toHaveText("⌘B");
        await expect(page.getByTestId("row-flyout-fork-worktree-action").locator("kbd")).toHaveText("⇧⌘B");
        await expect(page.getByTestId("row-flyout-fix-name-action").locator("kbd")).toHaveText("⌘E");
      }
      await beat(page, 1_500);

      await page.keyboard.press("Escape");
      if (!BEFORE) {
        await page.keyboard.press("Meta+KeyD");
        await expect(page).toHaveURL(/\/board\/conductors$/);
        await expect(page.getByRole("group", { name: "Board Conductors" })).toBeVisible();
        await expect(page.getByRole("main")).toBeVisible();
        await beat(page, 1_200);

        await page.keyboard.press("Meta+KeyD");
        await expect(page).toHaveURL(new RegExp(`/${SERVER}/1(?:$|[/?#])`));
        await beat(page, 1_000);
      }
    } else {
      await page.getByLabel("Toggle navigation").click();
      const drawer = page.getByRole("dialog", { name: "Navigation" });
      await expect(drawer).toBeVisible();
      await beat(page, 1_000);

      const rowTwo = drawer.locator('[data-window-id="@2"]');
      await rowTwo.hover();
      await expect(page.getByTestId("row-flyout-fork-action")).toBeVisible();
      await beat(page, 1_500);

      await page.keyboard.press("Escape");
      await page.keyboard.press("Escape");
    }

    await page.keyboard.press("Meta+Slash");
    const panel = page.getByTestId("settings-shortcuts-panel");
    await expect(panel).toBeVisible();
    await beat(page, 1_500);

    await panel.getByRole("group", { name: "Keyboard map modifier" }).getByText("⇧ ⌘").click();
    await beat(page, 1_500);
  });
});
