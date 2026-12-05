/**
 * Before/after Electron zoom walkthrough on a private Xvfb display and
 * throwaway tmux rig. Linux uses the terminal stepper, since its registry
 * leaves the macOS Option+Command terminal chords unbound.
 */
import { createSession, killSession, listWindows, TMUX_SERVER } from "../../../frontend/tests/e2e/_tmux";
import { clickViewZoom, viewZoomLevel } from "../e2e/_shell";
import { beat, expect, test } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

/**
 * Proves: terminal text and app zoom have independent controls and app zoom
 * is available from both the overflow menu and Appearance settings.
 *
 * Steps:
 * 1. Start from a live terminal at Actual Size and open More controls.
 * 2. Step the terminal font and hold on the resulting menu.
 * 3. Step app zoom in via the new menu row or the base build's native View menu.
 * 4. Open Appearance and reset app zoom there, or use Actual Size on base.
 */
test("Independent terminal and app zoom controls", async ({ app, hostPage }) => {
  const session = `demo-zoom-preset-${Date.now()}`;
  createSession(session);
  try {
    const [{ windowId }] = listWindows(session);
    const origin = new URL(hostPage.url()).origin;
    await hostPage.goto(`${origin}/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
    const menu = hostPage.getByRole("menu", { name: "More controls" });
    const terminal = menu.getByRole("group", { name: "Terminal font size" });
    await hostPage.getByRole("button", { name: "More controls" }).click();
    await expect(terminal).toBeVisible();
    await beat(hostPage);

    const font = Number.parseInt(await terminal.locator("span").filter({ hasText: /^\d+px$/ }).innerText(), 10);
    await terminal.getByRole("button", { name: "Increase terminal font" }).click();
    await expect(terminal).toContainText(`${font + 1}px`);
    expect(await viewZoomLevel(app, hostPage)).toBeCloseTo(0);
    await beat(hostPage);

    const appZoom = menu.getByRole("group", { name: "App zoom" });
    if (BEFORE) await clickViewZoom(app, "Zoom In");
    else {
      await appZoom.getByRole("button", { name: "Zoom in" }).click();
      await expect(appZoom).toContainText("110%");
    }
    await expect.poll(() => viewZoomLevel(app, hostPage)).toBeCloseTo(0.5);
    await beat(hostPage);

    await (BEFORE ? menu : appZoom).getByRole("button", { name: BEFORE ? "Font settings" : "Zoom settings" }).click();
    const settings = hostPage.getByRole("dialog", { name: "Settings" });
    await expect(settings).toContainText(`${font + 1}px`);
    if (!BEFORE) await expect(settings.getByRole("region", { name: "Zoom", exact: true })).toContainText("110%");
    await beat(hostPage);
    if (BEFORE) await clickViewZoom(app, "Actual Size");
    else await settings.getByRole("button", { name: "Reset app zoom" }).click();
    await expect.poll(() => viewZoomLevel(app, hostPage)).toBeCloseTo(0);
    await expect(settings).toContainText(`${font + 1}px`);
    await beat(hostPage);
  } finally {
    killSession(session);
  }
});
