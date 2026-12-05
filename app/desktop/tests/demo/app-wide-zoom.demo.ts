/**
 * The shell demo fixture launches Electron with a fresh profile on a
 * private 1280×800 Xvfb display. Both hostnames serve the same throwaway
 * rig, so differences in the titlebar come from zoom. The View menu item
 * is invoked through Electron so the same action runs on both builds.
 * The renderer gets demo health and recovery data before recording so the
 * overview and nameplate show fixture identities.
 */
import type { Page } from "@playwright/test";
import { attachedOrigin, clickViewZoom, hostOrigins, pageByOrigin, viewZoomLevel } from "../e2e/_shell";
import { beat, expect, pace, READY_TIMEOUT, test as base } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";
const { a, b } = hostOrigins();

const test = base.extend({
  app: async ({ app }, use) => {
    await app.context().route("**/api/health", (route) => {
      const hostname = new URL(route.request().url()).origin === a ? "demo-host-a" : "demo-host-b";
      return route.fulfill({ json: { status: "ok", hostname, instanceName: hostname, os: "linux" } });
    });
    await app.context().route("**/api/recovery", (route) => route.fulfill({ json: { offers: [] } }));
    const host = await pageByOrigin(app, a, READY_TIMEOUT);
    await host.reload();
    await expect(host.getByTestId("shell-titlebar-strip")).toContainText("demo-host-a");
    await use(app);
  },
});

function squareWidthOnScreen(page: Page): Promise<number> {
  return page.getByTestId("shell-host-square").first().evaluate((button) =>
    button.getBoundingClientRect().width * devicePixelRatio,
  );
}

/**
 * Proves: the second host opens with the same visual scale and titlebar
 * square size as the first host after a View-menu zoom.
 * Steps:
 * 1. Show the first host at Actual Size.
 * 2. Invoke Zoom In twice and hold on its enlarged titlebar.
 * 3. Click the second host's titlebar square and hold on its scale.
 *    The base opens at Actual Size and the changed shell keeps the enlarged scale.
 */
test("Zoom In follows a switch between hostnames", async ({ app, hostPage }) => {
  await expect(hostPage.getByTestId("shell-host-square")).toHaveCount(2, { timeout: READY_TIMEOUT });
  await expect(hostPage.getByTestId("shell-nameplate-name")).toHaveText("e2e A");
  await beat(hostPage);

  await clickViewZoom(app, "Zoom In");
  await pace(hostPage);
  await clickViewZoom(app, "Zoom In");
  await expect.poll(() => viewZoomLevel(app, hostPage)).toBeCloseTo(1);
  await beat(hostPage, 1_500);
  const widthA = await squareWidthOnScreen(hostPage);

  await hostPage.locator('[data-testid="shell-host-square"]:not([aria-current="true"])').click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(b);
  const other = await pageByOrigin(app, b, READY_TIMEOUT);
  await expect(other.getByTestId("shell-nameplate-name")).toHaveText("e2e B");
  await expect(other.getByTestId("shell-titlebar-strip")).toContainText("demo-host-b");
  await expect.poll(() => viewZoomLevel(app, other)).toBeCloseTo(BEFORE ? 0 : 1);
  await beat(other, 1_500);

  const widthB = await squareWidthOnScreen(other);
  if (BEFORE) {
    expect(widthB).toBeLessThan(widthA - 1);
  } else {
    expect(Math.abs(widthA - widthB)).toBeLessThanOrEqual(1);
  }
});
