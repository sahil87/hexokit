/**
 * Demo for the desktop and mobile rig. The base shows Settings and the
 * palette search before the telemetry controls are available. The feature
 * shows the Settings opt-out and palette opt-in on the isolated daemon.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";

const BEFORE = process.env.DEMO_VARIANT === "before";

/**
 * Proves: the Settings switch and palette change the same telemetry preference.
 *
 * Steps:
 * 1. Navigate to Host, then open Settings.
 * 2. Verify the row on this build and turn it off in the after variant.
 * 3. Search for telemetry in the palette while Settings stays open.
 * 4. In the after variant, enable telemetry and verify the Settings switch.
 */
test("telemetry controls in Settings and the palette", async ({ page }) => {
  await page.goto("/");
  const input = await openPalette(page);
  await input.fill("Settings: Open");
  await page.getByRole("option", { name: /^Settings: Open(?: |$)/ }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("switch", { name: "Easter eggs" })).toBeVisible();
  const toggle = dialog.getByRole("switch", { name: "Anonymous usage telemetry" });
  if (BEFORE) {
    await expect(toggle).toHaveCount(0);
  } else {
    await expect(toggle).toHaveAttribute("aria-checked", "true");
    await toggle.scrollIntoViewIfNeeded();
    await beat(page, 1500);
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
  }
  await beat(page, 1500);
  await (await openPalette(page)).fill("Telemetry");
  if (BEFORE) {
    await expect(page.getByRole("option", { name: /^Telemetry:/ })).toHaveCount(0);
  } else {
    const enable = page.getByRole("option", { name: "Telemetry: Enable", exact: true });
    await expect(enable).toBeVisible();
    await beat(page, 1500);
    await enable.click();
    await expect(toggle).toHaveAttribute("aria-checked", "true");
  }
  await beat(page, 1500);
});
