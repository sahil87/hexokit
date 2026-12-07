/**
 * Demo for the desktop and mobile rig, on the isolated daemon with no route
 * stubs. Both passes run the same steps, so the recording shows each build's
 * wording for the Settings row and the palette action. The starting
 * preference is restored through the API even if a step fails.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";

/**
 * Proves: the Settings row says what the telemetry switch covers, and the
 * palette action changes the same preference.
 *
 * Steps:
 * 1. Navigate to Host, then open Settings from the palette.
 * 2. Check the build's wording for what Off stops, hold on the telemetry
 *    row and its description, then turn it off.
 * 3. Search for telemetry in the palette while Settings stays open.
 * 4. Choose the enable action and verify the Settings switch follows.
 */
test("telemetry controls in Settings and the palette", async ({ page }) => {
  await page.goto("/");
  const input = await openPalette(page);
  await input.fill("Settings: Open");
  await page.getByRole("option", { name: /^Settings: Open(?: |$)/ }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible();
  const toggle = dialog.getByRole("switch", { name: "Anonymous usage telemetry" });
  try {
    await expect(toggle).toHaveAttribute("aria-checked", "true");
    await toggle.scrollIntoViewIfNeeded();
    await expect(dialog.getByText(process.env.DEMO_VARIANT === "before"
      ? "Off stops HexoKit's pings only."
      : "Off turns telemetry off for HexoKit only: it sends nothing, and the other tools stay on.")).toBeVisible();
    await beat(page, 5000);
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await beat(page, 1500);
    await (await openPalette(page)).fill("Telemetry");
    const enable = page.getByRole("option", { name: /^Telemetry: Enable/ });
    await expect(enable).toBeVisible();
    await beat(page, 2500);
    await enable.click();
    await expect(toggle).toHaveAttribute("aria-checked", "true");
    await beat(page, 1500);
  } finally {
    const response = await page.request.post("/api/settings", { data: { "telemetry.enabled": true } });
    expect(response.ok()).toBe(true);
  }
});
