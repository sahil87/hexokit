import { expect, test, type Page } from "@playwright/test";
import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { gotoServerReady, openPalette } from "./_ready";
import { SETTINGS_PATH } from "./_settings";
import { TMUX_SERVER } from "./_tmux";

/**
 * Shared setup: each run uses the live throwaway server and snapshots the
 * settings file before exercising the real instance_color API. The snapshot is
 * restored verbatim after the test (or residue is removed when none existed),
 * protecting both the harness's temporary config and an interactive just-pw
 * rig. The test starts at desktop size and resizes the same page to 375×812 to
 * verify the responsive grid without creating host-global state.
 */
let snapshot: Buffer | undefined;
let existed = false;

async function openAppearance(page: Page) {
  const input = await openPalette(page);
  await input.fill("Settings: Appearance");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
}

async function storedColor(page: Page): Promise<unknown> {
  const response = await page.request.get("/api/settings");
  const body = (await response.json()) as { settings: { key: string; value: unknown }[] };
  return body.settings.find((entry) => entry.key === "instance_color")?.value ?? null;
}

test.beforeAll(() => {
  try {
    snapshot = readFileSync(SETTINGS_PATH);
    existed = true;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
  }
});

test.afterAll(() => {
  try {
    if (existed && snapshot !== undefined) writeFileSync(SETTINGS_PATH, snapshot);
    else rmSync(SETTINGS_PATH, { force: true });
  } catch {
    // Restoration never masks the test result.
  }
});

/**
 * Proves: the Host color settings row exposes the complete fixed palette with
 * keyboard selection, a real-size preview, and durable canonical values; None
 * clears the value, and the 375px layout keeps overflow inside the picker.
 *
 * Steps:
 * 1. Open Settings → Appearance on the ready server and count 52 cells + None.
 * 2. Select blue mid-light, verify blue-2 persists and the preview uses its hex.
 * 3. Arrow down one step and press Enter; verify blue-3 persists.
 * 4. Select None and verify the setting clears.
 * 5. Resize to 375×812, scroll to rose light, select it, and verify rose-1.
 * 6. Assert neither the document nor body overflows the mobile viewport.
 */
test("fixed host palette selects by pointer and keyboard, clears, and fits mobile", async ({ page }) => {
  await gotoServerReady(page, TMUX_SERVER);
  await openAppearance(page);

  const grid = page.getByTestId("host-color-grid");
  await expect(grid.getByRole("radio")).toHaveCount(53);
  await grid.getByRole("radio", { name: "blue, mid-light" }).click();
  await expect.poll(() => storedColor(page)).toBe("blue-2");
  await expect(page.getByTestId("host-strip-preview").locator("span").first()).toHaveCSS(
    "background-color",
    "rgb(97, 176, 254)",
  );

  await grid.getByRole("radio", { name: "blue, mid-light" }).focus();
  await page.keyboard.press("ArrowDown");
  await expect(grid.getByRole("radio", { name: "blue, mid-dark" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect.poll(() => storedColor(page)).toBe("blue-3");

  await grid.getByRole("radio", { name: "None" }).click();
  await expect.poll(() => storedColor(page)).toBeNull();

  await page.setViewportSize({ width: 375, height: 812 });
  const rose = grid.getByRole("radio", { name: "rose, light" });
  await rose.scrollIntoViewIfNeeded();
  await rose.click();
  await expect.poll(() => storedColor(page)).toBe("rose-1");
  const overflow = await page.evaluate(() => ({
    document: document.documentElement.scrollWidth - window.innerWidth,
    body: document.body.scrollWidth - window.innerWidth,
  }));
  expect(overflow.document).toBeLessThanOrEqual(0);
  expect(overflow.body).toBeLessThanOrEqual(0);
});
