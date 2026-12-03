/**
 * The browser demo records desktop and mobile. A spec-owned proxy route
 * serves the same hash-updating page used by the shell demo and slows
 * reloads so the frame edge is visible while loading. The session belongs
 * to the demo rig and is cleaned up after recording.
 */
import { beat, expect, test } from "./_demo";
import { READY_TIMEOUT, resolveWindow } from "../e2e/_ready";
import {
  createSession,
  killSession,
  newWindow,
  setWindowOption,
  stampWebTab,
  TMUX_SERVER,
} from "../e2e/_tmux";
import { WEB_SLOT_PAGE, WEB_SLOT_RELOAD_DELAY_MS } from "./_web-slot-page";

const SESSION = "demo-web-tile-alignment";
const URL = "/proxy/3001/";

test.beforeAll(() => createSession(SESSION));
test.afterAll(() => killSession(SESSION));

/**
 * Proves: the top and bottom edges of the embedded page can be compared
 * during its timed hash changes and during a real reload.
 * Steps:
 * 1. Open the demo page in a single web tile.
 * 2. Watch the step count progress through timed hash changes.
 * 3. Refresh the tile and let the delayed response finish.
 */
test("web tile stays aligned through hash steps and reload", async ({ page }) => {
  let reloading = false;
  await page.route(`**${URL}`, async (route) => {
    if (reloading && route.request().isNavigationRequest()) {
      await new Promise((resolve) => setTimeout(resolve, WEB_SLOT_RELOAD_DELAY_MS));
    }
    await route.fulfill({ contentType: "text/html", body: WEB_SLOT_PAGE });
  });
  newWindow(SESSION, "alignment");
  const { windowId } = await resolveWindow(page, TMUX_SERVER, SESSION, "alignment");
  setWindowOption(windowId, "@rk_win_layout", "single:web");
  stampWebTab(windowId, URL);
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  const tile = page.getByTestId("surface-tile-web");
  const frame = tile.frameLocator('iframe[title="Proxied content"]');
  await expect(frame.getByRole("heading", { name: "Web tile alignment" })).toBeVisible({
    timeout: READY_TIMEOUT,
  });
  await expect(frame.locator("#step")).toHaveText("Step 4 / 8");
  await beat(page);

  reloading = true;
  await tile.getByRole("button", { name: "Refresh", exact: true }).click();
  const progress = tile.getByTestId("web-load-progress");
  await expect(progress).toBeAttached();
  await expect(progress).toHaveCount(0);
  await expect(frame.getByRole("heading", { name: "Web tile alignment" })).toBeVisible();
  await beat(page);
});
