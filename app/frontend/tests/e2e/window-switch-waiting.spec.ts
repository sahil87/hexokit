/**
 * Seeds two tmux groups with distinct terminal markers on the isolated rig.
 * Each page proxies the real terminals socket and can delay redraw frames
 * while the state socket and select POST keep flowing. Tests use reduced
 * motion from the e2e config. The foreign-tile case sets a window layout on
 * the rig and restores it afterwards. The touch case uses a 375 px viewport.
 */
import { expect, test } from "@playwright/test";
import { setWindowOption } from "./_tmux";
import {
  clickSwitchTab, expectTabPainted, expectTabRoute, interceptSwitchNetwork,
  switchFixture, switchMask, waitingMessage,
} from "./_switch-network";

const fixture = switchFixture("switch-wait-e2e");
// Covers the 3 s close timer and the initial 1 s reconnect backoff.
const PROBE_AND_RECONNECT_BUDGET_MS = 4500;

test.beforeAll(() => fixture.seed());
test.afterAll(() => fixture.clean());

/**
 * Proves: a cross-group switch keeps the old terminal covered while the relay
 * is slow, and the socket can respond to a probe without lifting the mask.
 *
 * Steps:
 * 1. Open the first tab and hold incoming terminal frames.
 * 2. Click the second tab and wait for the network message and probe reply.
 * 3. Keep frames held past the close and reconnect timers. Verify the mask and
 *    connection remain in place.
 * 4. Release frames and verify the second tab paints and the mask clears.
 */
test("a slow cross-group switch waits for the target redraw", async ({ page }) => {
  test.setTimeout(25_000);
  const network = await interceptSwitchNetwork(page);
  const { target } = await fixture.open(page);
  network.hold();
  const pings = network.pings();
  const pongs = network.pongs();
  const connections = network.connections();
  await clickSwitchTab(page, target);
  await expect(switchMask(page).getByRole("status", { name: "Switching tab" })).toBeVisible();
  await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
  await expect.poll(network.pings).toBeGreaterThan(pings);
  await expect.poll(network.pongs).toBeGreaterThan(pongs);
  await page.waitForTimeout(PROBE_AND_RECONNECT_BUDGET_MS);
  await expect(waitingMessage(page, target)).toBeVisible();
  expect(network.connections()).toBe(connections);
  network.release();
  await expectTabPainted(page, target);
  await expect(switchMask(page)).toHaveCount(0);
});

/**
 * Proves: browser back and forward between live tty tabs wait for the redraw.
 *
 * Steps:
 * 1. Open the first tab and switch to the second on a healthy socket.
 * 2. Hold terminal frames, go back, verify waiting, and release the redraw.
 * 3. Repeat in the forward direction.
 */
test("browser history holds the mask until redraw in both directions", async ({ page }) => {
  test.setTimeout(35_000);
  const network = await interceptSwitchNetwork(page);
  const { origin, target } = await fixture.open(page);
  await clickSwitchTab(page, target);
  await expectTabPainted(page, target);

  network.hold();
  await page.goBack();
  await expectTabRoute(page, origin);
  await expect(waitingMessage(page, origin)).toBeVisible({ timeout: 8_000 });
  network.release();
  await expectTabPainted(page, origin);
  await expect(switchMask(page)).toHaveCount(0);

  network.hold();
  await page.goForward();
  await expectTabRoute(page, target);
  await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
  network.release();
  await expectTabPainted(page, target);
  await expect(switchMask(page)).toHaveCount(0);
});

/**
 * Proves: a tab whose layout contains only a foreign terminal can display
 * that terminal without waiting for bytes from an absent local tty.
 *
 * Steps:
 * 1. Open the origin, then move its tty to the destination and wait for the
 *    origin to show the away placeholder.
 * 2. Click the destination and verify its foreign terminal is displayed.
 * 3. Keep the route open past the switch window, then verify the terminal's
 *    marker is visible and the route remains uncovered.
 */
test("a foreign-only tty can paint without a switch mask", async ({ page }) => {
  test.setTimeout(25_000);
  const { origin, target } = await fixture.open(page);
  setWindowOption(target.id, "@rk_win_layout", `${origin.id}/tty`);
  try {
    await expect(page.getByText(`Terminal is in tab ${target.name}`)).toBeVisible();
    await clickSwitchTab(page, target);
    await expect(page.getByTestId("tile-home").filter({ hasText: origin.name })).toBeVisible();
    await page.waitForTimeout(5500);
    await expectTabPainted(page, origin);
    await expect(switchMask(page)).toHaveCount(0);
  } finally {
    setWindowOption(target.id, "@rk_win_layout", "tty");
  }
});

test.describe("touch", () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true, isMobile: true });

  /**
   * Proves: a touch user can leave a stalled switch through the mask's Back
   * button and see the previous tab repaint.
   *
   * Steps:
   * 1. Open the first tab, hold the relay, and switch from the mobile drawer.
   * 2. Wait for the Back button and tap it.
   * 3. Release frames and verify the previous tab paints and clears the mask.
   */
  test("Back returns to the previous tab on a touch viewport", async ({ page }) => {
    test.setTimeout(25_000);
    const network = await interceptSwitchNetwork(page);
    const { origin, target } = await fixture.open(page);
    network.hold();
    await clickSwitchTab(page, target, true);
    await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
    await switchMask(page).getByRole("button", { name: `Back to ${origin.name}` }).tap();
    await expectTabRoute(page, origin);
    network.release();
    await expectTabPainted(page, origin);
    await expect(switchMask(page)).toHaveCount(0);
  });
});
