/**
 * The shell demo fixture launches isolated Electron on a private Xvfb
 * display and records its native guest layer. The spec uses the rig's
 * tmux socket and a loopback guest page that hashes on a timer and delays
 * reload responses so the progress line can be seen.
 */
import { beat, expect, READY_TIMEOUT, test } from "./_demo";
import { createSession, killSession } from "../../../frontend/tests/e2e/_tmux";
import { WEB_SLOT_PAGE, WEB_SLOT_RELOAD_DELAY_MS } from "../../../frontend/tests/demo/_web-slot-page";
import { findPage, startGuestStub, type GuestStub } from "../e2e/_shell";
import { clickHostZoom, guestView, showGuestTile } from "../e2e/_web-guest";

const SESSION = "demo-web-tile-alignment";
let stub: GuestStub | undefined;

test.beforeAll(async () => {
  createSession(SESSION);
  let loaded = false;
  stub = await startGuestStub(async (request, response) => {
    if (request.url !== "/") {
      response.writeHead(404).end();
      return;
    }
    if (loaded) await new Promise((resolve) => setTimeout(resolve, WEB_SLOT_RELOAD_DELAY_MS));
    loaded = true;
    response.setHeader("Content-Type", "text/html");
    response.setHeader("Cache-Control", "no-store");
    response.end(WEB_SLOT_PAGE);
  });
});

test.afterAll(async () => {
  killSession(SESSION);
  if (stub) await new Promise<void>((resolve) => stub!.server.close(() => resolve()));
});

/**
 * Proves: the native page edge can be compared during timed hash changes,
 * real loads and app zoom. The bright border outlines the guest surface.
 * Steps:
 * 1. Open the page in a single web tile and watch several timed hash steps.
 * 2. Refresh the tile and let the delayed document load finish.
 * 3. Use the host's View menu to zoom in and out, then return to Actual
 *    Size. Pause at each zoom level to show placement.
 */
test("native tile through hash steps, reload and app zoom", async ({ app, hostPage }) => {
  const { origin, literalUrl } = stub!;
  await showGuestTile(hostPage, SESSION, literalUrl);
  const page = await findPage(app, (url) => url.startsWith(literalUrl), READY_TIMEOUT);
  await expect(page.locator("#step")).toHaveText("Step 4 / 8");
  await beat(hostPage);

  const tile = hostPage.getByTestId("surface-tile-web");
  const spinner = tile.getByTestId("web-tab-spinner");
  await tile.getByRole("button", { name: "Refresh", exact: true }).click();
  // The unfixed shell can pulse the spinner again on the next hash tick.
  await expect(spinner).toBeVisible();
  await expect(spinner).toHaveCount(0);
  await beat(hostPage);

  const guestId = (await guestView(app, origin))!.id!;
  for (const [item, level] of [
    ["Zoom In", 0.5],
    ["Actual Size", 0],
    ["Zoom Out", -0.5],
    ["Actual Size", 0],
  ] as const) {
    const { factor } = await clickHostZoom(app, hostPage, item, guestId);
    expect(factor).toBeCloseTo(1.2 ** level);
    await beat(hostPage);
  }
});
