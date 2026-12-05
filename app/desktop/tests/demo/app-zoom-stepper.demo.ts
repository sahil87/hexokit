/**
 * Demo: in the Electron shell the overflow menu's App zoom stepper and the
 * Settings › Appearance › Zoom row change the whole-app zoom through the
 * bridge, while the Terminal stepper changes only terminal text. Recorded for
 * PR evidence on the private demo display.
 *
 * Runs only under `just demo app-zoom-stepper` (app/desktop's
 * playwright.demo.config.ts — testDir ./tests/demo) against the throwaway e2e
 * rig; the `_demo.ts` fixture supplies the seeded config home, the launched
 * shell, the host page and the display recording. The `--before` pass runs
 * the base ref, which has no App zoom row: the spec then shows the one-line
 * problem row (Terminal font beside its Font settings link) and the Settings
 * Terminal group.
 *
 * The mac-only ⌥⌘= / ⌥⌘− / ⌥⌘0 terminal-zoom chords cannot be exercised on
 * this Linux display (the chord is keyless off-mac), so the terminal stepper is
 * driven from the menu.
 *
 * Shared setup: beforeAll creates one tmux session on the rig's isolated
 * server; afterAll kills it.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import { TMUX_SERVER, createSession, killSession, listWindows } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, viewZoomLevel } from "../e2e/_shell";

const DEMO_SESSION = "demo-zoom-row-shell";
const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("app-zoom-stepper shell demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION);
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  /**
   * Proves: App zoom steps from the menu and from Settings and repaints in
   * both, the terminal stepper leaves the app zoom alone, and Reset returns
   * to 100%.
   *
   * Steps:
   * 1. Open the seeded window in the host page and the More controls menu.
   *    Base ref: show the Terminal font row and its Font settings link, open
   *    Font settings, `beat()` and stop.
   * 2. Click App zoom `+` twice; poll Chromium's zoom level to 1 and read 120%.
   * 3. Click the Terminal `+`; read 14px and check the app zoom level is unchanged.
   * 4. Click the cog; in Settings › Zoom click Zoom out (110%), then Reset app
   *    zoom (100%).
   */
  test("the menu and Settings steppers change app zoom; the terminal stepper does not", async ({ app, hostPage: page }) => {
    const first = listWindows(DEMO_SESSION)[0];
    if (!first) throw new Error(`no window in ${DEMO_SESSION}`);
    await page.goto(`${hostOrigins().a}/${TMUX_SERVER}/${encodeURIComponent(first.windowId)}`);
    await expect(page.getByTestId("status-bar").locator("[aria-label='Connected']")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await beat(page);

    await page.getByRole("button", { name: "More controls" }).click();
    const menu = page.getByRole("menu", { name: "More controls" });
    const terminal = menu.getByRole("group", { name: "Terminal font size" });
    await expect(terminal).toBeVisible();
    await beat(page, 1_500);

    if (BEFORE) {
      await menu.getByRole("button", { name: "Font settings" }).click();
      await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
      await beat(page, 1_800);
      return;
    }

    const appZoom = menu.getByRole("group", { name: "App zoom" });
    await expect(appZoom).toContainText("100%");
    await appZoom.getByRole("button", { name: "Zoom in" }).click();
    await pace(page);
    await appZoom.getByRole("button", { name: "Zoom in" }).click();
    await expect.poll(() => viewZoomLevel(app, page)).toBeCloseTo(1);
    await expect(appZoom).toContainText("120%");
    await beat(page, 1_500);

    await terminal.getByRole("button", { name: "Increase terminal font" }).click();
    await expect(terminal).toContainText("14px");
    expect(await viewZoomLevel(app, page)).toBeCloseTo(1);
    await beat(page, 1_500);

    await menu.getByRole("button", { name: "Zoom settings" }).first().click();
    const zoom = page.getByRole("dialog", { name: "Settings" }).getByRole("region", { name: "Zoom" });
    await expect(zoom).toContainText("120%");
    await beat(page, 1_200);
    await zoom.getByRole("button", { name: "Zoom out" }).click();
    await expect.poll(() => viewZoomLevel(app, page)).toBeCloseTo(0.5);
    await expect(zoom).toContainText("110%");
    await beat(page, 1_200);
    await zoom.getByRole("button", { name: "Reset app zoom" }).click();
    await expect.poll(() => viewZoomLevel(app, page)).toBeCloseTo(0);
    await expect(zoom).toContainText("100%");
    await beat(page, 1_800);
  });
});
