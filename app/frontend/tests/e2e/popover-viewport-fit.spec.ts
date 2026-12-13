import { test, expect, type Locator, type Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";

// Viewport fit for the sidebar's color/label popovers. Everything is
// browser-mocked: `/api/servers` lists three workspaces so the tile grid puts
// the first tile at the sidebar's left edge (the anchor whose right-aligned
// popover used to land off screen), and `/ws/state` carries one group with one
// tab for the group header, group row, and tab row pickers. The sidebar width
// is seeded through its localStorage key before load: the default width, and
// the minimum, which is narrower than the 190 px swatch popover. No real tmux
// is touched.

const SERVER = "default";
const SIDEBAR_WIDTH_KEY = "hexokit-sidebar-width";
const SIDEBAR_MIN_WIDTH = 160;

function sessionsJson() {
  return JSON.stringify([
    {
      name: "dev",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "main",
          worktreePath: "/tmp/repo",
          activity: "active",
          isActiveWindow: true,
          activityTimestamp: 0,
        },
      ],
    },
  ]);
}

async function mockBackend(page: Page, sidebarWidth?: number) {
  await page.addInitScript(
    ([key, width]) => {
      window.localStorage.setItem("hexokit-panel-sessions-scope", "all");
      if (width != null) window.localStorage.setItem(key as string, String(width));
    },
    [SIDEBAR_WIDTH_KEY, sidebarWidth ?? null],
  );
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      json: [
        { name: SERVER, sessionCount: 1 },
        { name: "alpha", sessionCount: 0 },
        { name: "beta", sessionCount: 0 },
      ],
    }),
  );
  await mockStateSocket(page, { sessions: sessionsJson() });
}

async function gotoTerminal(page: Page) {
  await page.goto(`/${SERVER}/1`);
  await expect(page.locator(`[data-session-row="${SERVER}:dev"]`)).toBeVisible({ timeout: 10_000 });
}

/** Hover `anchor`, run the card's Change color… row, return the open popover. */
async function openFromCard(page: Page, anchor: Locator, name: "Color picker" | "Label picker") {
  await page.mouse.move(900, 600);
  await anchor.hover();
  const card = page.getByTestId("row-flyout-card");
  await expect(card).toBeVisible();
  await card.getByTestId("row-flyout-color-action").click();
  await expect(card).toHaveCount(0);
  const popover = page.getByRole("listbox", { name });
  await expect(popover).toBeVisible();
  return popover;
}

/** The popover's box lies fully inside the viewport and is not clipped by an ancestor. */
async function expectFullyOnScreen(page: Page, popover: Locator) {
  const box = (await popover.boundingBox())!;
  const viewport = page.viewportSize()!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.y).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
  expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
  // Both far corners must hit the popover itself: an overflow-clipping
  // ancestor (the sidebar tree's scroller) would hide them even when the
  // box is inside the viewport.
  const hits = await popover.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const probe = (x: number, y: number) => {
      const hit = document.elementFromPoint(x, y);
      return hit != null && el.contains(hit);
    };
    return [probe(r.left + 2, r.top + 2), probe(r.right - 2, r.bottom - 2)];
  });
  expect(hits).toEqual([true, true]);
}

const workspaceChip = (page: Page) => page.getByTestId(`work-filter-chip-${SERVER}`);
const groupHeader = (page: Page) => page.locator(`[data-server="${SERVER}"][data-rail-row]`);
const groupRow = (page: Page) => page.locator(`[data-session-row="${SERVER}:dev"]`);
const tabRow = (page: Page) => page.locator('[data-window-id="@1"]');

for (const sidebarWidth of [undefined, SIDEBAR_MIN_WIDTH]) {
  const label = sidebarWidth == null ? "default sidebar width" : "minimum sidebar width";

  test.describe(`sidebar popovers stay on screen (${label})`, () => {
    /**
     * Proves: the workspace filter chip's color popover, opened from the chip
     * inside the WORK filter bar, sits fully inside the viewport — it is wider
     * than the chip it anchors to.
     *
     * Steps:
     * 1. Load the terminal page with three workspaces in ALL scope.
     * 2. Hover the workspace chip and run the card's Change color… row.
     * 3. Assert the color picker is inside the viewport and unclipped.
     */
    test("workspace chip color popover", async ({ page }) => {
      await mockBackend(page, sidebarWidth);
      await gotoTerminal(page);
      await expectFullyOnScreen(page, await openFromCard(page, workspaceChip(page), "Color picker"));
    });

    /**
     * Proves: the workspace group header's label popover sits fully inside
     * the viewport.
     *
     * Steps:
     * 1. Load the terminal page.
     * 2. Hover the group header and run the card's Change color… row.
     * 3. Assert the label picker is inside the viewport and unclipped.
     */
    test("workspace group header label popover", async ({ page }) => {
      await mockBackend(page, sidebarWidth);
      await gotoTerminal(page);
      await expectFullyOnScreen(page, await openFromCard(page, groupHeader(page), "Label picker"));
    });

    /**
     * Proves: the group row's label popover sits fully inside the viewport
     * and is not clipped by the sidebar tree's scroller.
     *
     * Steps:
     * 1. Load the terminal page.
     * 2. Hover the group row and run the card's Change color… row.
     * 3. Assert the label picker is inside the viewport and unclipped.
     */
    test("group row label popover", async ({ page }) => {
      await mockBackend(page, sidebarWidth);
      await gotoTerminal(page);
      await expectFullyOnScreen(page, await openFromCard(page, groupRow(page), "Label picker"));
    });

    /**
     * Proves: the tab row's label popover sits fully inside the viewport and
     * is not clipped by the sidebar tree's scroller.
     *
     * Steps:
     * 1. Load the terminal page.
     * 2. Hover the tab row and run the card's Change color… row.
     * 3. Assert the label picker is inside the viewport and unclipped.
     */
    test("tab row label popover", async ({ page }) => {
      await mockBackend(page, sidebarWidth);
      await gotoTerminal(page);
      await expectFullyOnScreen(page, await openFromCard(page, tabRow(page), "Label picker"));
    });
  });
}
