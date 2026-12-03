/**
 * A throwaway tmux session hosts one web tile. The proxy route serves a
 * same-origin iframe and holds its reload response until the test has
 * measured the loading layout. The runner emulates reduced motion.
 */
import { expect, test } from "@playwright/test";
import { READY_TIMEOUT, resolveWindow } from "./_ready";
import {
  createSession,
  killSession,
  newWindow,
  setWindowOption,
  stampWebTab,
  TMUX_SERVER,
} from "./_tmux";

const SESSION = "e2e-web-load-progress";
const PROXY_PATH = "/proxy/3001/";

test.beforeAll(() => createSession(SESSION));
test.afterAll(() => killSession(SESSION));

/**
 * Proves: a loading line sits inside the tile immediately above the frame
 * without changing the frame's geometry, with the find bar closed or open.
 * Under reduced motion the fill holds still at full width.
 * Steps:
 * 1. Load a same-origin web tile and let its initial load finish.
 * 2. For each find bar state, measure the idle frame and start a gated reload.
 * 3. Compare the loading frame's box and check the track's placement and fill.
 * 4. Release the reload and compare the frame again after the line unmounts.
 */
test("web load progress stays above a stationary frame", async ({ page }) => {
  let pendingReload: Promise<void> | undefined;
  await page.route(`**${PROXY_PATH}`, async (route) => {
    if (route.request().isNavigationRequest()) await pendingReload;
    await route.fulfill({
      contentType: "text/html",
      body: "<!doctype html><title>Progress test</title><p>Web tile content</p>",
    });
  });

  newWindow(SESSION, "progress");
  const { windowId } = await resolveWindow(page, TMUX_SERVER, SESSION, "progress");
  setWindowOption(windowId, "@rk_win_layout", "single:web");
  stampWebTab(windowId, PROXY_PATH);
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.frameLocator('iframe[title="Proxied content"]').getByText("Web tile content"))
    .toBeVisible({ timeout: READY_TIMEOUT });

  const tile = page.getByTestId("surface-tile-web");
  const frame = tile.getByTestId("web-zoom-frame-wrapper");
  const progress = tile.getByTestId("web-load-progress");
  await expect(progress).toHaveCount(0);

  for (const findOpen of [false, true]) {
    if (findOpen) await tile.getByRole("button", { name: "Find in page" }).click();
    const before = (await frame.boundingBox())!;
    const tileBox = (await tile.boundingBox())!;
    const findBar = tile.getByTestId("web-find-bar");
    if (findOpen) {
      const bar = (await findBar.boundingBox())!;
      expect(bar.y + bar.height).toBe(before.y);
    } else {
      await expect(findBar).toHaveCount(0);
    }

    let release!: () => void;
    pendingReload = new Promise((resolve) => { release = resolve; });
    try {
      await tile.getByRole("button", { name: "Refresh", exact: true }).click();
      const track = progress.locator(".rk-web-progress-track");
      await expect(track).toBeVisible();
      expect(await frame.boundingBox()).toEqual(before);
      const line = (await track.boundingBox())!;
      expect(line).toEqual({ x: before.x, y: before.y - 2, width: before.width, height: 2 });
      expect(line.x).toBeGreaterThanOrEqual(tileBox.x);
      expect(line.x + line.width).toBeLessThanOrEqual(tileBox.x + tileBox.width);
      expect(line.y).toBeGreaterThanOrEqual(tileBox.y);
      const style = await track.evaluate((el) => {
        const fill = getComputedStyle(el, "::after");
        return {
          pointerEvents: getComputedStyle(el).pointerEvents,
          animation: fill.animationName,
          opacity: fill.opacity,
          fullWidth: Math.abs(parseFloat(fill.width) - el.getBoundingClientRect().width) < 0.1,
        };
      });
      expect(style).toEqual({ pointerEvents: "none", animation: "none", opacity: "0.35", fullWidth: true });
    } finally {
      release();
    }

    await expect(progress).toHaveCount(0);
    expect(await frame.boundingBox()).toEqual(before);
  }
});
