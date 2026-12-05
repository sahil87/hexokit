/**
 * Record a group rename from the open terminal on desktop and mobile.
 * beforeAll creates one named tab on the isolated tmux rig, and afterAll
 * removes both possible group names. The before pass holds past the 12-second
 * safety poll so the overview bounce is visible. The after pass shows the
 * working terminal with the renamed group in the navigation.
 */
import { beat, expect, test } from "./_demo";
import { openPalette, READY_TIMEOUT } from "../e2e/_ready";
import { createSession, killSession, listWindows, TMUX_SERVER } from "../e2e/_tmux";

const GROUP = "before_rename";
const RENAMED = "after_rename";
const HOLD_PAST_SAFETY_POLL = 14_000;

test.beforeAll(() => {
  createSession(GROUP, {
    windows: [{ name: "working-tab", command: ["sh", "-c", "printf 'Working tab\\n'; exec cat"] }],
  });
});

test.afterAll(() => {
  killSession(GROUP);
  killSession(RENAMED);
});

/**
 * Proves: renaming the open terminal's group previously bounced to the
 * workspace overview. With the fix, the renamed group keeps its terminal open.
 *
 * Steps:
 * 1. Open the fixture tab and hold on the visible terminal.
 * 2. Open the palette, choose Group: Rename, and submit the new name.
 * 3. Before: hold beyond the safety poll and verify the workspace overview.
 *    After: verify the original URL and open terminal.
 * 4. Show the renamed group in the navigation, then return to the final view.
 */
test("rename the viewed group", async ({ page }, testInfo) => {
  const mobile = testInfo.project.name === "mobile";
  const [{ windowId }] = listWindows(GROUP);
  const terminal = page.locator(".xterm").first();
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(terminal).toBeVisible({ timeout: READY_TIMEOUT });
  const originalURL = page.url();
  await beat(page);

  const palette = await openPalette(page);
  await palette.fill("Group: Rename");
  await page.getByRole("option", { name: /^Group: Rename( —|$)/ }).click();
  await page.getByRole("textbox", { name: "Group name" }).fill(RENAMED);
  await beat(page);
  await page.getByRole("button", { name: "Rename", exact: true }).click();

  const before = process.env.DEMO_VARIANT === "before";
  if (before) {
    await beat(page, HOLD_PAST_SAFETY_POLL);
    await expect(page).toHaveURL(new URL(`/${TMUX_SERVER}`, originalURL).href);
    await expect(terminal).toHaveCount(0);
  }

  const toggle = page.getByRole("button", { name: "Toggle navigation" });
  if (mobile) await toggle.click();
  await expect(page.locator(`[data-session-row="${TMUX_SERVER}:${RENAMED}"]`)).toBeVisible();
  await beat(page, 2_000);
  if (mobile) await toggle.click();
  await beat(page, 2_000);
  if (!before) {
    await expect(page).toHaveURL(originalURL);
    await expect(terminal).toBeVisible();
  }
});
