/**
 * Each case runs on the isolated Host page at a desktop or touch viewport.
 * The shared announcement fixture intercepts the state socket, notice POSTs,
 * and hosted release requests. Dismissal updates the mock's replay state.
 * Settings reads use the rig's daemon. No host-global settings are changed.
 */
import { expect, test } from "@playwright/test";
import { mockAnnouncements, telemetryNotice } from "./_announcements";

for (const { name, width, height, touch } of [
  { name: "desktop", width: 1280, height: 800, touch: false },
  { name: "mobile", width: 375, height: 812, touch: true },
]) {
  test.describe(name, () => {
    test.use({ viewport: { width, height }, isMobile: touch, hasTouch: touch });

    /**
     * Proves: the notice opens with the approved copy and links. Its Settings
     * link dismisses the reader and takes the user to the telemetry switch.
     *
     * Steps:
     * 1. Load the Host page with an undismissed notice and verify the copy,
     *    documentation link, and shown mark.
     * 2. Follow Settings and verify the telemetry address and visible row.
     * 3. Check that the reader closed and reported dismissal.
     */
    test("shows the telemetry notice and links to its setting", async ({ page }) => {
      const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
      await page.goto("/");

      const reader = page.getByRole("dialog", { name: "What's new" });
      await expect(reader.getByRole("heading", { name: telemetryNotice.title, exact: true })).toBeVisible();
      await expect(reader.getByText(telemetryNotice.body, { exact: true })).toBeVisible();
      await expect(reader.getByRole("link", { name: "What is sent" })).toHaveAttribute("href", "https://hexokit.com/docs/telemetry/");
      await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);

      await reader.getByRole("button", { name: "Settings", exact: true }).click();
      await expect(page).toHaveURL((url) => url.searchParams.get("settings") === "all/telemetry.enabled");
      const settings = page.getByRole("dialog", { name: "Settings" });
      await expect(settings.getByRole("switch", { name: "telemetry.enabled", exact: true })).toBeInViewport();
      await expect(reader).toBeHidden();
      await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);
    });

    /**
     * Proves: the close button dismisses the notice across reloads. The notice
     * remains available on demand in What's new without writing another mark.
     *
     * Steps:
     * 1. Wait for the reader to mark the notice shown and close it.
     * 2. Confirm the dismiss mark and reload the page.
     * 3. Verify the reader stays closed, reopen it from the menu, and check
     *    that reading the notice from history leaves the marks alone.
     */
    test("remembers dismissal after closing the reader", async ({ page }) => {
      const fake = await mockAnnouncements(page, {
        slot: { entries: [telemetryNotice], whats_new: false },
        failList: true,
      });
      await page.goto("/");
      const reader = page.getByRole("dialog", { name: "What's new" });
      const marks = [`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`];
      await expect.poll(() => fake.mutations).toEqual(marks.slice(0, 1));
      await reader.getByRole("button", { name: "Close announcement" }).click();
      await expect.poll(() => fake.mutations).toEqual(marks);

      await page.reload();
      await expect(reader).toBeHidden();
      await page.getByRole("button", { name: "More controls" }).click();
      await page.getByRole("menuitem", { name: "What's new" }).click();
      await expect(reader.getByRole("heading", { name: telemetryNotice.title, exact: true })).toBeVisible();
      await reader.getByRole("button", { name: "Close announcement" }).click();
      await expect(reader).toBeHidden();
      expect(fake.mutations).toEqual(marks);
    });
  });
}
