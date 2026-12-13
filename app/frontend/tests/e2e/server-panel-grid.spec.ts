import { test, expect } from "@playwright/test";
import { gotoServerReady } from "./_ready";
import { TMUX_SERVER, createSession, killSession } from "./_tmux";

/**
 * Behavioural contract for the headerless `WorkFilterBar` inside the `WORK`
 * section — single-line auto-width flex-wrap chips on desktop and a single-row
 * horizontal-scroll strip on mobile. Validates chip presence, active pressed
 * state, shared server flyout card anchored to the sidebar's right edge,
 * workspace overview card geometry, and mobile horizontal scroll layout.
 *
 * Shared setup: `beforeAll` creates two temporary sessions on the e2e tmux
 * server (`E2E_TMUX_SERVER`) so the active workspace chip displays a non-zero
 * window count; `afterAll` kills them.
 */

const MOBILE_VIEWPORT = { width: 375, height: 812 };
const DESKTOP_VIEWPORT = { width: 1024, height: 768 };
const SETUP_SESSIONS = [
  `e2e-sp-grid-${Date.now()}-a`,
  `e2e-sp-grid-${Date.now()}-b`,
];

test.describe("WORK Filter Bar Chips", () => {
  test.beforeAll(() => {
    for (const name of SETUP_SESSIONS) createSession(name);
  });

  test.afterAll(() => {
    for (const name of SETUP_SESSIONS) killSession(name);
  });

  /**
   * Proves: on desktop (1024×768), the `WORK` filter bar defaults open with
   * `[All <total>]` and single-line workspace chips; hovering a chip opens the
   * shared server flyout card with `Workspace <name>` and `tmux -L <name> · N groups`.
   *
   * Steps:
   * 1. Navigate to `/${TMUX_SERVER}` and wait for `Connected`.
   * 2. Assert `Toggle workspace filter` has `aria-expanded="true"` and
   *    `work-filter-bar` is visible.
   * 3. Locate the active workspace chip (`work-filter-chip-${TMUX_SERVER}`);
   *    assert `aria-pressed="true"` and no native `title` attribute.
   * 4. Hover the chip and assert `row-flyout-card` opens with `Workspace <name>`
   *    and `tmux -L <name> · N groups`.
   */
  test("Desktop: filter chips render with counts and shared server flyout card", async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER);

    const filterToggle = page.getByRole("button", { name: "Toggle workspace filter" });
    await expect(filterToggle).toBeVisible();
    await expect(filterToggle).toHaveAttribute("aria-expanded", "true");

    const group = page.getByRole("group", { name: "Workspace filter" });
    await expect(group).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("work-filter-all")).toBeVisible();

    const activeChip = page.getByTestId(`work-filter-chip-${TMUX_SERVER}`);
    await expect(activeChip).toBeVisible();
    await expect(activeChip).toHaveAttribute("aria-pressed", "true");
    await expect(activeChip).not.toHaveAttribute("title");

    await activeChip.hover();
    const card = page.getByTestId("row-flyout-card");
    await expect(card).toBeVisible();
    await expect(card.getByTestId("popup-title-bar")).toContainText(`Workspace ${TMUX_SERVER}`);
    await expect(card).toContainText(new RegExp(`tmux -L ${TMUX_SERVER} · \\d+ groups?`));
  });

  /**
   * Proves: on desktop the workspace overview floats as a card on the stage
   * ground, starting strictly to the right of the sidebar.
   *
   * Steps:
   * 1. Set viewport 1024×768; navigate to `/${TMUX_SERVER}` and wait for `Connected`.
   * 2. Locate `.rk-card-border` containing `Workspace Overview`.
   * 3. Assert its left edge is strictly right of the sidebar's right edge.
   */
  test("Desktop: workspace overview renders as a card beside the sidebar", async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER);

    const card = page
      .locator("main .rk-card-border")
      .filter({ hasText: "Workspace Overview" });
    await expect(card).toBeVisible();

    const cardBox = await card.boundingBox();
    const sidebarBox = await page.locator("aside[aria-label='Sidebar']").boundingBox();
    expect(cardBox).not.toBeNull();
    expect(sidebarBox).not.toBeNull();
    expect(cardBox!.x).toBeGreaterThan(sidebarBox!.x + sidebarBox!.width);
  });

  /**
   * Proves: hovering a workspace filter chip opens the shared server card at
   * the sidebar's right edge — never covering sibling filter chips — with the
   * notch vertically aligned to the hovered chip.
   *
   * Steps:
   * 1. Set viewport 1024×768; navigate to `/${TMUX_SERVER}` and wait for `Connected`.
   * 2. Hover the workspace chip and wait for `row-flyout-card`.
   * 3. Assert the card's left edge sits at or right of the sidebar's right edge
   *    and its arrow center aligns within the chip's vertical band.
   */
  test("Desktop: chip card opens at the sidebar's right edge, never over sibling chips", async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER);

    const group = page.getByRole("group", { name: "Workspace filter" });
    const chip = page.getByTestId(`work-filter-chip-${TMUX_SERVER}`);
    await chip.hover();
    const card = page.getByTestId("row-flyout-card");
    await expect(card).toBeVisible();

    const asideBox = (await page.locator('aside[aria-label="Sidebar"]').boundingBox())!;
    const groupBox = (await group.boundingBox())!;
    const chipBox = (await chip.boundingBox())!;
    const cardBox = (await card.boundingBox())!;
    expect(cardBox.x).toBeGreaterThanOrEqual(asideBox.x + asideBox.width - 1);
    expect(cardBox.x).toBeGreaterThanOrEqual(groupBox.x + groupBox.width - 1);
    expect(cardBox.y).toBeLessThan(chipBox.y + chipBox.height + 8);
    expect(cardBox.y + cardBox.height).toBeGreaterThan(chipBox.y - 8);

    const arrowBox = (await page.getByTestId("row-flyout-arrow").boundingBox())!;
    const arrowCenterY = arrowBox.y + arrowBox.height / 2;
    expect(arrowCenterY).toBeGreaterThanOrEqual(chipBox.y - 1);
    expect(arrowCenterY).toBeLessThanOrEqual(chipBox.y + chipBox.height + 1);
  });

  /**
   * Proves: on a 375×812 mobile viewport, the `WORK` filter bar lays out as a
   * single non-wrapping horizontal scrollable strip (`flex-wrap: nowrap`,
   * `overflow-x: auto`).
   *
   * Steps:
   * 1. Set viewport 375×812 and navigate to `/${TMUX_SERVER}`.
   * 2. Open the mobile sidebar drawer via `Toggle navigation`.
   * 3. Locate `Workspace filter` group and assert `flex-wrap` is `nowrap` and
   *    `overflow-x` is `auto` or `scroll`.
   */
  test("Mobile: filter bar renders as a single horizontal scrollable row", async ({ page }) => {
    await page.setViewportSize(MOBILE_VIEWPORT);
    await page.goto(`/${TMUX_SERVER}`);

    await page.getByRole("button", { name: "Toggle navigation" }).click();
    const sidebar = page.getByRole("navigation", { name: "Groups" });
    await expect(sidebar).toBeVisible();

    const group = sidebar.getByRole("group", { name: "Workspace filter" });
    await expect(group).toBeVisible();

    const styles = await group.evaluate((el) => {
      const s = getComputedStyle(el);
      return { flexWrap: s.flexWrap, overflowX: s.overflowX };
    });
    expect(styles.flexWrap).toBe("nowrap");
    expect(["auto", "scroll"]).toContain(styles.overflowX);
  });
});
