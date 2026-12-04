/**
 * The mobile cases open a real 200×50 pinned window at 375×812 with a marked
 * pane border, output at the bottom, and a seeded terminal font. The header
 * case adds an operator window so the quake tongue is present during the tap.
 * The desktop case borrows a real pinned window into a four-column layout.
 * All cases use the isolated tmux socket, real API and relay, and a fixture
 * session that afterAll removes.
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
import { createSession, killSession, listWindows, newWindow, resizeWindow, setWindowOption, TMUX_SERVER, windowOption } from "./_tmux";

const SESSION = "e2e-pinned-window-fit";

const mobileViewport = { width: 375, height: 812 };
test.use({ viewport: mobileViewport, hasTouch: true, isMobile: true });
test.afterAll(() => killSession(SESSION));

/**
 * Proves: a phone viewer can tap Fit alongside the quake tongue and see the
 * terminal pane header that the pinned window clipped.
 *
 * Steps:
 * 1. Pin a real window, add an operator window, and open the pinned window on the phone viewport.
 * 2. Verify the tongue is present, the notice reports both sizes, and the header is clipped.
 * 3. Tap Fit and wait for the notice to disappear and the header to become visible.
 * 4. Verify the window inherits its sizing policy.
 */
test("Fit restores a clipped pane header on mobile", async ({ page }) => {
  const windowId = createPinnedFitWindow(SESSION);
  newWindow(SESSION, "operator");
  const operator = listWindows(SESSION).find(({ name }) => name === "operator");
  if (!operator) throw new Error("Operator fixture window is missing");
  setWindowOption(operator.windowId, "@rk_win_role", "operator");
  await openPinnedFitWindow(page, windowId);

  const fit = page.getByRole("button", { name: FIT_BUTTON_LABEL });
  await expect(page.getByTestId("quake-terminal-tongue")).toBeVisible();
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

test.describe("desktop split", () => {
  test.use({ viewport: { width: 980, height: 800 }, hasTouch: false, isMobile: false });

  /**
   * Proves: Fit stays fully inside a narrow borrowed terminal tile and a
   * pointer click releases that window's size pin.
   *
   * Steps:
   * 1. Put a pinned terminal in the last column of a four-column layout.
   * 2. Narrow the viewport and verify the text yields while Fit stays inside the tile.
   * 3. Click Fit at that width and verify the borrowed window's pin is released.
   */
  test("Fit stays clickable inside a narrow terminal split", async ({ page }) => {
    createSession(SESSION, { windows: ["layout", "pinned-window"] });
    const [layout, pinned] = listWindows(SESSION);
    resizeWindow(pinned.windowId, 200, 50);
    setWindowOption(layout.windowId, "@rk_win_layout", `h(tty,tty,tty,${pinned.windowId}/tty)`);
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(layout.windowId)}`);

    const tile = page.getByTestId(`surface-tile-tty-${pinned.windowId}`);
    const fit = tile.getByRole("button", { name: FIT_BUTTON_LABEL });
    const label = tile.getByText("Pinned 200×50", { exact: true });
    const view = tile.getByText(/this view \d+×\d+/);
    await expect(view).toBeVisible();
    await page.setViewportSize({ width: 736, height: 800 });
    await expect.poll(async () => (await tile.boundingBox())?.width ?? Infinity).toBeLessThan(125);
    await expect(view).toBeHidden();
    expect(await label.evaluate((label) => label.scrollWidth > label.clientWidth)).toBe(true);

    const tileBox = await tile.boundingBox();
    const fitBox = await fit.boundingBox();
    if (!tileBox || !fitBox) throw new Error("The terminal tile and Fit must have visible boxes");
    expect(fitBox.x).toBeGreaterThanOrEqual(tileBox.x);
    expect(fitBox.y).toBeGreaterThanOrEqual(tileBox.y);
    expect(fitBox.x + fitBox.width).toBeLessThanOrEqual(tileBox.x + tileBox.width);
    expect(fitBox.y + fitBox.height).toBeLessThanOrEqual(tileBox.y + tileBox.height);

    await fit.click();
    await expect(fit).toHaveCount(0, { timeout: READY_TIMEOUT });
    expect(windowOption(pinned.windowId, "window-size")).toBe("");
  });
});
