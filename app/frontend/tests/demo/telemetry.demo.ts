/**
 * Demo for the desktop and mobile rig. The base shows Settings and the
 * palette search before the telemetry controls are available. The feature
 * shows the Settings opt-out and palette opt-in on the isolated daemon.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";

/**
 * Proves: the Settings switch and palette change the same telemetry preference.
 *
 * Steps:
 * 1. Navigate to Host, then open Settings.
 * 2. Show the row when present and turn it off.
 * 3. Open the palette and search for telemetry, then turn it back on when offered.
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
  const rowPresent = await toggle.waitFor({ timeout: 2000 }).then(() => true, () => false);
  if (rowPresent) {
    await toggle.scrollIntoViewIfNeeded();
    await beat(page, 1500);
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
  }
  await beat(page, 1500);
  await dialog.getByRole("button", { name: "Close settings" }).click();
  await (await openPalette(page)).fill("Telemetry");
  if (rowPresent) {
    const enable = page.getByRole("option", { name: "Telemetry: Enable", exact: true });
    await expect(enable).toBeVisible();
    await beat(page, 1500);
    await enable.click();
  }
  await beat(page, 1500);
});
