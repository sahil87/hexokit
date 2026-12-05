/**
 * The tile fixture starts a literal loopback page and an isolated Electron
 * shell on the throwaway tmux rig. The test measures host CSS from the SPA
 * and live guest bounds in DIP from Electron's main process.
 */
import { expect, type Page } from "@playwright/test";
import { hostOrigins, pageByOrigin, type ViewNode } from "./_shell";
import { clickHostZoom, guestView, READY_TIMEOUT, test } from "./_web-guest";

type Rect = ViewNode["bounds"];
const EDGE_TOLERANCE_DIP = 1;

function maximumEdgeError(bounds: Rect, slot: Rect, factor: number): number {
  return Math.max(
    Math.abs(bounds.x - slot.x * factor),
    Math.abs(bounds.y - slot.y * factor),
    Math.abs(bounds.x + bounds.width - (slot.x + slot.width) * factor),
    Math.abs(bounds.y + bounds.height - (slot.y + slot.height) * factor),
  );
}

function cssSlot(page: Page): Promise<Rect> {
  return page.getByTestId("web-native-placeholder").evaluate((el) => {
    const { x, y, width, height } = el.getBoundingClientRect();
    return { x, y, width, height };
  });
}

/**
 * Proves: app zoom re-places the native guest using its stored CSS slot
 * immediately, then keeps every edge aligned after layout, hide/show and
 * a host switch. A bounds update while hidden leaves the guest hidden.
 * Steps:
 * 1. Measure the guest at Actual Size.
 * 2. Invoke the native zoom menu at +0.5, -0.5 and Actual Size. Check the
 *    guest in the menu's main-process turn, then after the host reflows.
 * 3. Zoom in and open the web tile menu. Send a different bounds rect
 *    while the guest is hidden, then restore the measured rect and close.
 * 4. Switch to the second host and back, and check the restored guest.
 */
test("app zoom keeps the native guest aligned to its slot", async ({ tile }) => {
  const { app, host, guestOrigin } = tile;
  const slot = host.getByTestId("web-native-placeholder");
  const guest = () => guestView(app, guestOrigin);
  const guestId = (await guest())!.id!;
  const expectAligned = async (factor: number) => {
    await expect.poll(async () => {
      const view = await guest();
      if (!view?.visible) return Infinity;
      return maximumEdgeError(view.bounds, await cssSlot(host), factor);
    }, { timeout: READY_TIMEOUT }).toBeLessThanOrEqual(EDGE_TOLERANCE_DIP);
  };

  await expectAligned(1);
  const widthAtActualSize = await host.evaluate(() => innerWidth);
  for (const [item, level] of [
    ["Zoom In", 0.5],
    ["Actual Size", 0],
    ["Zoom Out", -0.5],
    ["Actual Size", 0],
  ] as const) {
    const before = await cssSlot(host);
    const { factor, bounds } = await clickHostZoom(app, host, item, guestId);
    expect(factor).toBeCloseTo(1.2 ** level);
    expect(maximumEdgeError(bounds, before, factor)).toBeLessThanOrEqual(EDGE_TOLERANCE_DIP);
    await expect.poll(async () => {
      const width = await host.evaluate(() => innerWidth);
      return Math.abs(width - widthAtActualSize / factor);
    }).toBeLessThanOrEqual(1);
    await expectAligned(factor);
  }

  const { factor } = await clickHostZoom(app, host, "Zoom In", guestId);
  await expectAligned(factor);
  await host.getByTestId("surface-tile-web").getByRole("button", { name: "More actions" }).click();
  const menu = host.getByTestId("web-overflow-menu");
  await expect(menu).toBeVisible();
  await expect.poll(async () => (await guest())?.visible).toBe(false);
  const parked = (await guest())!.bounds;
  const key = (await slot.getAttribute("data-tab-key"))!;
  const sendBounds = (rect: Rect) => host.evaluate(({ key, rect }) =>
    Reflect.get(window, "runkitShell").web.bounds(key, rect.x, rect.y, rect.width, rect.height),
  { key, rect });
  const css = await cssSlot(host);
  expect(await sendBounds({ ...css, x: css.x + 10 })).toEqual({ ok: true });
  expect(await guest()).toMatchObject({ visible: false, bounds: parked });
  expect(await sendBounds(css)).toEqual({ ok: true });
  await host.keyboard.press("Escape");
  await expect(menu).toBeHidden();
  await expectAligned(factor);

  await host.evaluate(() => Reflect.get(window, "runkitShell").servers.switch("e2e-b"));
  const other = await pageByOrigin(app, hostOrigins().b, READY_TIMEOUT);
  await expect.poll(async () => (await guest())?.visible).toBe(false);
  await other.evaluate(() => Reflect.get(window, "runkitShell").servers.switch("e2e-a"));
  await expectAligned(factor);
});

/**
 * Proves: zooming one window also places visible guests in another window
 * showing the same host, before either SPA can send a new rect.
 * Steps:
 * 1. Duplicate the host window on the same route and wait for its guest.
 * 2. Measure the duplicate's CSS slot and invoke Zoom In on the original.
 * 3. Compare the unfocused guest's bounds to its scaled slot in that turn.
 */
test("shared host zoom re-places guests in both windows", async ({ tile }) => {
  const { app, host, guestOrigin } = tile;
  const originalGuestId = (await guestView(app, guestOrigin))!.id!;
  const duplicate = app.waitForEvent("window", {
    predicate: (page) => page !== host && page.url().startsWith(`${hostOrigins().a}/`),
  });
  expect(await host.evaluate(() => Reflect.get(window, "runkitShell").windows.newWindow()))
    .toEqual({ ok: true });
  const peer = await duplicate;
  await expect(peer.getByTestId("web-native-placeholder")).toBeVisible({ timeout: READY_TIMEOUT });
  await expect.poll(() => app.evaluate(({ BrowserWindow, WebContentsView }, origin) =>
    BrowserWindow.getAllWindows().filter((win) => win.contentView.children.some((view) =>
      view instanceof WebContentsView && view.getVisible() && view.getBounds().width > 0 &&
      view.webContents.getURL().startsWith(`${origin}/`),
    )).length, guestOrigin),
  { timeout: READY_TIMEOUT }).toBe(2);

  const peerSlot = await cssSlot(peer);
  const { factor, peers } = await clickHostZoom(app, host, "Zoom In", originalGuestId);
  expect(factor).toBeCloseTo(1.2 ** 0.5);
  const peerGuest = peers.find(({ url }) => url.startsWith(`${guestOrigin}/`));
  expect(peerGuest).toBeDefined();
  expect(maximumEdgeError(peerGuest!.bounds, peerSlot, factor)).toBeLessThanOrEqual(EDGE_TOLERANCE_DIP);
});

/**
 * Proves: app zoom re-places a visible guest even when another hostname
 * has focus, and View menu zoom leaves the tile's magnification intact
 * even when the guest itself has focus.
 * Steps:
 * 1. Set a distinct tile zoom and open another window on the second hostname.
 * 2. Zoom in on the second host and check the first guest's bounds in the menu turn.
 * 3. Focus the guest, use Actual Size, and check its placement and magnification again.
 */
test("app zoom re-places guests across hostnames and preserves tile zoom", async ({ tile }) => {
  const { app, host, guestOrigin } = tile;
  const guestId = (await guestView(app, guestOrigin))!.id!;
  const tileZoom = 1.25;
  const key = await host.getByTestId("web-native-placeholder").getAttribute("data-tab-key");
  expect(await host.evaluate(({ key, tileZoom }) =>
    Reflect.get(window, "runkitShell").web.zoom(key, tileZoom), { key, tileZoom },
  )).toEqual({ ok: true });

  const duplicate = app.waitForEvent("window", {
    predicate: (page) => page !== host && page.url().startsWith(`${hostOrigins().a}/`),
  });
  expect(await host.evaluate(() => Reflect.get(window, "runkitShell").windows.newWindow()))
    .toEqual({ ok: true });
  expect(await (await duplicate).evaluate(() => Reflect.get(window, "runkitShell").servers.switch("e2e-b")))
    .toEqual({ ok: true });
  const other = await pageByOrigin(app, hostOrigins().b, READY_TIMEOUT);

  const initialSlot = await cssSlot(host);
  const zoomed = await clickHostZoom(app, other, "Zoom In", guestId);
  expect(zoomed.factor).toBeCloseTo(1.2 ** 0.5);
  expect(zoomed.guestFactor).toBeCloseTo(tileZoom);
  expect(maximumEdgeError(zoomed.bounds, initialSlot, zoomed.factor)).toBeLessThanOrEqual(EDGE_TOLERANCE_DIP);
  await expect.poll(async () => {
    const slot = await cssSlot(host);
    const current = await app.evaluate(({ BrowserWindow, WebContentsView }, id) =>
      BrowserWindow.getAllWindows().flatMap((win) => win.contentView.children)
        .find((view) => view instanceof WebContentsView && view.webContents.id === id)?.getBounds(),
    guestId);
    return current ? maximumEdgeError(current, slot, zoomed.factor) : Infinity;
  }).toBeLessThanOrEqual(EDGE_TOLERANCE_DIP);

  const zoomedSlot = await cssSlot(host);
  const reset = await clickHostZoom(app, host, "Actual Size", guestId, "guest");
  expect(reset.factor).toBeCloseTo(1);
  expect(reset.guestFactor).toBeCloseTo(tileZoom);
  expect(maximumEdgeError(reset.bounds, zoomedSlot, reset.factor)).toBeLessThanOrEqual(EDGE_TOLERANCE_DIP);
});
