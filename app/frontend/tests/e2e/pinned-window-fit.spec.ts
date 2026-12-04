/**
 * Each case creates a 200×50 pinned window on the isolated e2e tmux socket
 * with a marked pane border and output at the bottom. Both use a 375×812
 * touch viewport, a seeded terminal font, and the real API and relay.
 * The resize case changes the viewport on the same page, and afterAll
 * removes the fixture session.
 */
import { expect, test } from "@playwright/test";
import {
  createPinnedFitWindow,
  FIT_BUTTON_LABEL,
  FIT_PANE_HEADER,
  openPinnedFitWindow,
  visibleTerminalText,
} from "./_pinned-window-fit";
import { READY_TIMEOUT } from "./_ready";
import { killSession, windowOption } from "./_tmux";

const SESSION = "e2e-pinned-window-fit";

const mobileViewport = { width: 375, height: 812 };
test.use({ viewport: mobileViewport, hasTouch: true, isMobile: true });
test.afterAll(() => killSession(SESSION));

/**
 * Proves: a phone viewer can release the tmux size pin and see the terminal
 * pane header that the pinned window clipped.
 *
 * Steps:
 * 1. Pin a real window and open it on the phone viewport.
 * 2. Verify the notice reports the pinned and viewer sizes and the header is clipped.
 * 3. Tap Fit and wait for the notice to disappear and the header to become visible.
 * 4. Verify the window inherits its sizing policy.
 */
test("Fit restores a clipped pane header on mobile", async ({ page }) => {
  const windowId = createPinnedFitWindow(SESSION);
  await openPinnedFitWindow(page, windowId);

  const fit = page.getByRole("button", { name: FIT_BUTTON_LABEL });
  await expect(page.getByText("Pinned 200×50", { exact: true })).toBeVisible();
  await expect(page.getByText(/this view \d+×\d+/)).toBeVisible();
  expect(await visibleTerminalText(page, windowId)).not.toContain(FIT_PANE_HEADER);

  await fit.tap();
  await expect(fit).toHaveCount(0, { timeout: READY_TIMEOUT });
  await expect.poll(() => visibleTerminalText(page, windowId), { timeout: READY_TIMEOUT }).toContain(FIT_PANE_HEADER);
  expect(windowOption(windowId, "window-size")).toBe("");
});

/**
 * Proves: the Fit notice stays mounted across viewport resizes while the
 * window stays pinned. The informational view grid follows the terminal.
 *
 * Steps:
 * 1. Open the pinned tab and observe whether the Fit button is removed.
 * 2. Widen the viewer and verify the view grid updates.
 * 3. Restore the starting viewport and wait for the starting grid.
 * 4. Verify Fit stayed mounted and the window is still pinned at 200×50.
 */
test("Fit stays shown while a pinned viewer resizes", async ({ page }) => {
  const windowId = createPinnedFitWindow(SESSION);
  await openPinnedFitWindow(page, windowId);

  const fit = page.getByRole("button", { name: FIT_BUTTON_LABEL });
  const view = page.getByText(/this view \d+×\d+/);
  await expect(view).toBeVisible();
  const initialView = await view.innerText();
  const monitor = await fit.evaluateHandle((button) => {
    let removed = false;
    const observer = new MutationObserver((records) => {
      removed ||= records.some(({ removedNodes }) =>
        Array.from(removedNodes).some((node) => node.contains(button)),
      );
    });
    observer.observe(document.body, { childList: true, subtree: true });
    return {
      stop() {
        observer.disconnect();
        return removed;
      },
    };
  });

  await page.setViewportSize({ ...mobileViewport, width: 430 });
  await expect(view).not.toHaveText(initialView);
  await expect(view).toBeVisible();
  await page.setViewportSize(mobileViewport);
  await expect(view).toHaveText(initialView);

  expect(await monitor.evaluate((observer) => observer.stop())).toBe(false);
  await monitor.dispose();
  await expect(fit).toBeVisible();
  await expect(page.getByText("Pinned 200×50", { exact: true })).toBeVisible();
  expect(windowOption(windowId, "window-size")).toBe("manual");
});
