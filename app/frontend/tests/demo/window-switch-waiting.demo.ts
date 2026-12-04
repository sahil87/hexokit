/**
 * Records the same cross-group tabs before and after the fix. The isolated
 * rig's real terminals connection is delayed or black-holed independently of
 * the state connection. Desktop uses Esc and mobile taps the mask's Back button.
 */
import { beat, expect, test } from "./_demo";
import {
  clickSwitchTab, expectTabPainted, expectTabRoute, interceptSwitchNetwork,
  switchFixture, switchMask, waitingMessage,
} from "../e2e/_switch-network";

const fixture = switchFixture("switch-wait-demo");

test.beforeAll(() => fixture.seed());
test.afterAll(() => fixture.clean());

test("switch tabs over a stalled terminals connection", async ({ page }, info) => {
  test.setTimeout(95_000);
  const before = process.env.DEMO_VARIANT === "before";
  const mobile = info.project.name === "mobile";
  const network = await interceptSwitchNetwork(page);
  const { origin, target } = await fixture.open(page);
  await beat(page);

  // Slow relay: the state snapshot arrives, while the target redraw is held.
  network.hold();
  await clickSwitchTab(page, target, mobile);
  if (before) {
    await expect(switchMask(page)).toBeVisible({ timeout: 4_000 });
    await expect(switchMask(page)).toHaveCount(0, { timeout: 8_000 });
    await expectTabPainted(page, target, origin.marker);
  } else {
    await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
  }
  await beat(page, 1_500);
  network.release();
  await expectTabPainted(page, target);
  await beat(page);

  // Browser Back requests the first tab again while the relay is slow.
  network.hold();
  await page.goBack();
  await expectTabRoute(page, origin);
  if (before) await beat(page, 6_000);
  else await expect(waitingMessage(page, origin)).toBeVisible({ timeout: 8_000 });
  await beat(page);
  network.release();
  await expectTabPainted(page, origin);
  await beat(page);

  // Let the wait continue until the user returns through the mask controls.
  network.hold();
  await clickSwitchTab(page, target, mobile);
  if (before) {
    await beat(page, 6_000);
    network.release();
    await expectTabPainted(page, target);
    await clickSwitchTab(page, origin, mobile);
  } else {
    await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
    await beat(page);
    if (mobile) {
      await switchMask(page).getByRole("button", { name: `Back to ${origin.name}` }).tap();
    } else {
      await page.locator(".xterm-helper-textarea").first().focus();
      await page.keyboard.press("Escape");
    }
    await expectTabRoute(page, origin);
    network.release();
  }
  await expectTabPainted(page, origin);
  await beat(page);

  // Dead relay: only a new connection can deliver this redraw.
  const connections = network.connections();
  network.blackHole();
  await clickSwitchTab(page, target, mobile);
  if (before) {
    await beat(page, 10_000);
    expect(network.connections()).toBe(connections);
    await expectTabPainted(page, target, origin.marker);
  } else {
    await expect(waitingMessage(page, target)).toBeVisible({ timeout: 8_000 });
    await expect.poll(network.connections, { timeout: 8_000 }).toBeGreaterThan(connections);
    await expectTabPainted(page, target);
    await expect(switchMask(page)).toHaveCount(0);
  }
  await beat(page, 1_500);
});
