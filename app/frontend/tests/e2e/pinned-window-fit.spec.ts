/**
 * A dedicated session on the isolated e2e tmux socket holds one 200×50 pinned
 * window with a marked pane border and output at the bottom. The test uses a
 * 375×812 touch viewport and a seeded terminal font so the viewer is shorter
 * than the window. afterAll removes the session. The page uses the real API
 * and relay.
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

test.use({ viewport: { width: 375, height: 812 }, hasTouch: true, isMobile: true });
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
