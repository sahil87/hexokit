/**
 * These tests use a disposable tmux session in the Playwright rig. Browser
 * cases size the viewport directly and only stub the old shell's bridge or
 * the macOS navigator platform. The board test removes its pin on exit.
 */
import { expect, test, type Page } from "@playwright/test";
import { pinWindow, unpinWindow } from "./_boards";
import { resolveWindow } from "./_ready";
import { createSession, killSession, TMUX_SERVER } from "./_tmux";

const SESSION = `zoom-controls-${Date.now()}`;
const WINDOW_NAME = "zoom-verification";

test.beforeAll(() => createSession(SESSION, { windows: [WINDOW_NAME] }));

async function openTerminal(page: Page): Promise<string> {
  const { windowId } = await resolveWindow(page, TMUX_SERVER, SESSION, WINDOW_NAME);
  await page.goto(`/${TMUX_SERVER}/${windowId.slice(1)}`);
  await expect(page.getByRole("button", { name: `Rename tab ${WINDOW_NAME}` })).toBeVisible();
  return windowId;
}

test.afterAll(() => killSession(SESSION));

for (const width of [1280, 375]) {
  /**
   * Proves: both browser zoom rows fit on one line, and the terminal cog
   * reaches Zoom while the browser's own zoom remains a read-only hint.
   *
   * Steps:
   * 1. Open More controls and compare the row labels, controls and bounds.
   * 2. Step the terminal font; check the menu and both browser keycaps.
   * 3. Open Zoom settings and check the read-only browser message.
   */
  test(`browser zoom controls fit at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 800 });
    await openTerminal(page);
    await page.getByRole("button", { name: "More controls" }).click();
    const menu = page.getByRole("menu", { name: "More controls" });
    const terminal = menu.getByRole("group", { name: "Terminal font size" });
    const app = menu.getByRole("group", { name: "App zoom" });

    await expect(terminal).toBeVisible();
    await expect(app).toBeVisible();
    for (const row of [terminal, app]) {
      expect(await row.evaluate((element) => {
        const rect = element.getBoundingClientRect();
        return [...element.children].every((child) => {
          const box = child.getBoundingClientRect();
          return box.left >= rect.left && box.right <= rect.right && box.left >= 0 && box.right <= innerWidth;
        });
      })).toBe(true);
    }
    const previous = Number.parseInt(await terminal.locator('[aria-live="polite"]').innerText(), 10);
    await terminal.getByRole("button", { name: "Increase terminal font" }).click();
    await expect(terminal).toContainText(`${previous + 1}px`);
    await expect(app.getByText("browser", { exact: true })).toBeVisible();
    await expect(app.locator("kbd")).toHaveCount(2);
    await expect(app.getByRole("button")).toHaveCount(0);

    await terminal.getByRole("button", { name: "Zoom settings" }).click();
    await expect(menu).toHaveCount(0);
    const zoom = page.getByRole("region", { name: "Zoom", exact: true });
    await expect(zoom.getByText("Your browser controls this")).toBeVisible();
    await expect(zoom).toContainText(`${previous + 1}px`);
  });
}

/**
 * Proves: a shell with a zoom subscription but without the change method
 * receives the View-menu fallback in Settings and no app zoom buttons.
 *
 * Steps:
 * 1. Inject the older bridge and open the terminal overflow menu.
 * 2. Verify app zoom offers only keycaps and open the terminal row's cog.
 * 3. Check Settings directs the user to the View menu.
 */
test("older desktop bridge shows read-only app zoom", async ({ page }) => {
  await page.addInitScript(() => {
    window.runkitShell = { version: "1", platform: "linux", view: { onZoomChanged: () => () => {} } };
  });
  await openTerminal(page);
  await page.getByRole("button", { name: "More controls" }).click();
  const menu = page.getByRole("menu", { name: "More controls" });
  const app = menu.getByRole("group", { name: "App zoom" });
  await expect(app).not.toContainText("browser");
  await expect(app.locator("kbd")).toHaveCount(2);
  await expect(app.getByRole("button")).toHaveCount(0);

  await menu.getByRole("button", { name: "Zoom settings" }).click();
  const zoom = page.getByRole("region", { name: "Zoom", exact: true });
  await expect(zoom.getByText("Use the View menu")).toBeVisible();
  await expect(zoom.getByRole("button", { name: "Zoom in", exact: true })).toHaveCount(0);
});

/**
 * Proves: the macOS registry chords reach the focused terminal and board
 * dispatchers. The terminal font preference changes independently of page zoom.
 *
 * Steps:
 * 1. Use a macOS navigator platform and focus the live window terminal.
 * 2. Press Option+Command+= and check the updated font preference.
 * 3. Pin the window, open the board and focus the pinned terminal.
 * 4. Step the font down and reset it. Compare the browser device pixel ratio.
 */
test("mac terminal zoom chords work from focused window and board panes", async ({ page }) => {
  await page.addInitScript(() => Object.defineProperty(navigator, "platform", { get: () => "MacIntel" }));
  const board = "zoom-chords";
  const font = () => page.evaluate(() => localStorage.getItem("hexokit-terminal-font-size"));
  const windowId = await openTerminal(page);
  const ratio = await page.evaluate(() => devicePixelRatio);
  await page.locator(".xterm-helper-textarea").first().focus();
  await page.keyboard.press("Alt+Meta+Equal");
  await expect.poll(font).toBe("14");

  await pinWindow(page.request, board, TMUX_SERVER, windowId);
  try {
    await page.goto(`/board/${board}`);
    await page.locator(".xterm-helper-textarea").first().focus();
    await page.keyboard.press("Alt+Meta+Minus");
    await expect.poll(font).toBe("13");
    await page.keyboard.press("Alt+Meta+Digit0");
    await expect.poll(font).toBeNull();
    expect(await page.evaluate(() => devicePixelRatio)).toBe(ratio);
  } finally {
    await unpinWindow(page.request, board, TMUX_SERVER, windowId);
  }
});
