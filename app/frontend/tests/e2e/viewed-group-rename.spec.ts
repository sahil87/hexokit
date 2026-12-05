/**
 * Group renames keep the viewed tab open on both desktop and mobile.
 * Each test seeds one group and tab on the isolated tmux rig and removes both
 * possible group names afterward. The browser receives live state; the test
 * observes the state socket because the sidebar can optimistically show the
 * new name before tmux's snapshot arrives.
 */
import { expect, test, type Page } from "@playwright/test";
import { openPalette, READY_TIMEOUT } from "./_ready";
import { createSession, killSession, listWindows, renameSession, TMUX_SERVER } from "./_tmux";

const GROUP = "rename_origin";
const NEW_GROUP = "rename_destination";
const RENAME_TIMEOUT = 4_000;

async function openViewedTab(page: Page, mobile: boolean) {
  const [{ windowId }] = listWindows(GROUP);
  let receivedRename = false;
  page.on("websocket", (socket) => {
    if (new URL(socket.url()).pathname !== "/ws/state") return;
    socket.on("framereceived", ({ payload }) => {
      if (typeof payload !== "string") return;
      const message = JSON.parse(payload);
      if (message.op === "event" && message.type === "sessions" && message.key === TMUX_SERVER) {
        receivedRename ||= message.data.some((
          session: { name: string; windows: { windowId: string }[] },
        ) => session.name === NEW_GROUP && session.windows.some((window) => window.windowId === windowId));
      }
    });
  });
  const terminal = page.locator(".xterm").first();
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(terminal).toBeVisible({ timeout: READY_TIMEOUT });
  const url = page.url();

  return async function expectRenamed() {
    await expect.poll(() => receivedRename, { timeout: RENAME_TIMEOUT }).toBe(true);
    const toggle = page.getByRole("button", { name: "Toggle navigation" });
    if (mobile) await toggle.click();
    await expect(page.locator(`[data-session-row="${TMUX_SERVER}:${NEW_GROUP}"]`)).toBeVisible();
    if (mobile) await toggle.click();
    await expect(page).toHaveURL(url);
    await expect(terminal).toBeVisible();
  };
}

for (const mobile of [false, true]) {
  test.describe(mobile ? "mobile" : "desktop", () => {
    test.use({
      viewport: mobile ? { width: 375, height: 812 } : { width: 1280, height: 800 },
      isMobile: mobile,
      hasTouch: mobile,
    });

    test.beforeEach(() => {
      createSession(GROUP, { windows: ["working-tab"] });
    });

    test.afterEach(() => {
      killSession(GROUP);
      killSession(NEW_GROUP);
    });

    /**
     * Proves: an external tmux rename reaches the browser promptly and the
     * terminal remains on the same tab.
     *
     * Steps:
     * 1. Open the fixture tab and wait for the terminal.
     * 2. Rename the group directly on the isolated tmux socket.
     * 3. Check that the real snapshot and sidebar show the new group and the
     *    original URL still shows the terminal.
     */
    test("an external group rename keeps the viewed tab", async ({ page }) => {
      test.setTimeout(30_000);
      const expectRenamed = await openViewedTab(page, mobile);

      renameSession(GROUP, NEW_GROUP);

      await expectRenamed();
    });

    /**
     * Proves: the in-app group rename survives the handoff from the optimistic
     * label to the real snapshot, keeping the terminal on the same tab.
     *
     * Steps:
     * 1. Open the fixture tab and wait for the terminal.
     * 2. Run Group: Rename from the palette and submit the new name.
     * 3. Check that the real snapshot and sidebar show the new group and the
     *    original URL still shows the terminal.
     */
    test("an in-app group rename keeps the viewed tab", async ({ page }) => {
      test.setTimeout(30_000);
      const expectRenamed = await openViewedTab(page, mobile);

      const palette = await openPalette(page);
      await palette.fill("Group: Rename");
      await page.getByRole("option", { name: /^Group: Rename( —|$)/ }).click();
      await page.getByRole("textbox", { name: "Group name" }).fill(NEW_GROUP);
      await page.getByRole("button", { name: "Rename", exact: true }).click();

      await expectRenamed();
    });
  });
}
