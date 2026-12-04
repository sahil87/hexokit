/**
 * Seeds two tmux groups with distinct terminal markers on the isolated rig.
 * Each page proxies the real terminals socket and can delay redraw frames
 * while the state socket and select POST keep flowing. Tests use reduced
 * motion from the e2e config. The touch case creates a 375 px mobile context.
 */
import { expect, test } from "@playwright/test";
import {
  clickSwitchTab, expectTabPainted, expectTabRoute, interceptSwitchNetwork,
  switchFixture, switchMask, waitingMessage,
} from "./_switch-network";

const fixture = switchFixture("switch-wait-e2e");

test.beforeAll(() => fixture.seed());
test.afterAll(() => fixture.clean());

/**
 * Proves: a cross-group switch keeps the old terminal covered while the relay
 * is slow, and the socket can respond to a probe without lifting the mask.
 *
 * Steps:
 * 1. Open the first tab and hold incoming terminal frames.
 * 2. Click the second tab and wait for the network message and probe.
 * 3. Release the frames and verify the second tab paints and the mask clears.
 */
test("a slow cross-group switch waits for the target redraw", async ({ page }) => {
  test.setTimeout(25_000);
  const network = await interceptSwitchNetwork(page);
  const { target } = await fixture.open(page);
  network.hold();
  const pings = network.pings();
  await clickSwitchTab(page, target);
  await expect(switchMask(page).getByRole("status", { name: "Switching tab" })).toBeVisible();
  await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
  await expect.poll(network.pings).toBeGreaterThan(pings);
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
