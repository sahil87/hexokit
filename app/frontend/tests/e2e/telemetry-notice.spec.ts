/**
 * Each case runs on the isolated Host page at a desktop or touch viewport with
 * the shared announcement fixture, which intercepts the state socket, notice
 * POSTs, and hosted release requests; dismissal updates the mock's replay
 * state. Hosted previews are disabled so the compiled notice is the only
 * announcement surface. Settings reads and the Turn off case use the rig's
 * daemon, which restores the initial telemetry preference even on failure. No
 * host-global settings are changed beyond that restored preference.
 */
import { expect, test, type Page } from "@playwright/test";
import { mockAnnouncements, telemetryNotice } from "./_announcements";

const KEY = "telemetry.enabled";

async function telemetryEnabled(page: Page): Promise<boolean | undefined> {
  const res = await page.request.get("/api/settings");
  expect(res.ok()).toBe(true);
  const body: { settings: Array<{ key: string; value: unknown }> } = await res.json();
  const value = body.settings.find((entry) => entry.key === KEY)?.value;
  return typeof value === "boolean" ? value : undefined;
}

for (const { name, width, height, touch } of [
  { name: "desktop", width: 1280, height: 800, touch: false },
  { name: "mobile", width: 375, height: 812, touch: true },
]) {
  test.describe(name, () => {
    test.use({ viewport: { width, height }, isMobile: touch, hasTouch: touch });

    /**
     * Proves: the notice renders as an inline strip under the top bar with a
     * 2 px yellow left edge, reports itself shown once, and Details expands
     * the approved copy and links in place without opening the reader.
     *
     * Steps:
     * 1. Load the Host page with an undismissed notice and no hosted previews.
     * 2. Check the strip sits under the top bar, carries the yellow edge, and the page does not scroll sideways.
     * 3. Verify no What's-new reader opens and the shown mark was sent once.
     * 4. Expand Details and verify the body facts, dashboard link, and Settings link.
     */
    test("shows the telemetry notice strip under the top bar", async ({ page }) => {
      const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
      await page.goto("/");

      const strip = page.getByRole("complementary", { name: "Notice" });
      await expect(strip).toBeVisible();
      await expect(strip).toContainText(telemetryNotice.title);
      await expect(page.getByRole("dialog", { name: "What's new" })).toBeHidden();
      await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);
      expect(fake.requests()).toBe(0);

      const layout = await page.evaluate(() => {
        const bar = document.querySelector("header")!.getBoundingClientRect();
        const self = document.querySelector("[data-notice-strip]")!.getBoundingClientRect();
        const style = getComputedStyle(document.querySelector("[data-notice-strip]")!);
        return {
          barBottom: bar.bottom,
          stripTop: self.top,
          stripWidth: self.width,
          leftWidth: style.borderLeftWidth,
          leftColor: style.borderLeftColor,
          bottomColor: style.borderBottomColor,
        };
      });
      expect(layout.stripTop).toBeGreaterThanOrEqual(layout.barBottom - 1);
      expect(layout.stripWidth).toBeGreaterThanOrEqual(width - 1);
      expect(layout.leftWidth).toBe("2px");
      expect(layout.leftColor).not.toBe(layout.bottomColor);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

      await strip.getByRole("button", { name: "Details" }).click();
      await expect(strip.getByText("Command-line tools report once.")).toBeVisible();
      await expect(strip.getByRole("link", { name: "Details and public numbers" }))
        .toHaveAttribute("href", "https://telemetry.hexokit.com");
      await expect(strip.getByRole("button", { name: "Settings", exact: true })).toBeVisible();
      expect(fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);
    });

    /**
     * Proves: the strip's Settings link opens the telemetry switch and
     * dismisses the notice.
     *
     * Steps:
     * 1. Load the Host page with an undismissed notice and expand it.
     * 2. Follow Settings and verify the telemetry address and visible row.
     * 3. Check that the strip cleared and the dismissal was reported.
     */
    test("the notice's Settings link opens the telemetry switch and dismisses", async ({ page }) => {
      const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
      await page.goto("/");
      const strip = page.getByRole("complementary", { name: "Notice" });
      await strip.getByRole("button", { name: "Details" }).click();
      await strip.getByRole("button", { name: "Settings", exact: true }).click();

      await expect(page).toHaveURL((url) => url.searchParams.get("settings") === "all/telemetry.enabled");
      const settings = page.getByRole("dialog", { name: "Settings" });
      await expect(settings.getByRole("switch", { name: "telemetry.enabled", exact: true })).toBeInViewport();
      await expect(strip).toBeHidden();
      await expect.poll(() => fake.mutations)
        .toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);
    });

    /**
     * Proves: Got it removes the strip and the dismissal survives a reload,
     * with no What's-new reader ever opening.
     *
     * Steps:
     * 1. Load the Host page with an undismissed notice.
     * 2. Press Got it and confirm the strip clears and the dismiss mark is written.
     * 3. Reload and verify the strip stays gone.
     */
    test("Got it dismisses the strip for later loads", async ({ page }) => {
      const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
      await page.goto("/");
      const strip = page.getByRole("complementary", { name: "Notice" });
      await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);
      await strip.getByRole("button", { name: "Got it" }).click();
      await expect(strip).toBeHidden();
      await expect.poll(() => fake.mutations)
        .toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);

      await page.reload();
      await expect(strip).toBeHidden();
      await expect(page.getByRole("dialog", { name: "What's new" })).toBeHidden();
    });

    /**
     * Proves: Turn off for HexoKit flips the persisted preference and then
     * dismisses the notice.
     *
     * Steps:
     * 1. Read the initial telemetry preference from the rig and load the Host page with an undismissed notice.
     * 2. Press Turn off for HexoKit.
     * 3. Verify the preference is off, the strip cleared, and the dismissal was reported.
     * 4. Restore the starting preference in a finally block.
     */
    test("Turn off for HexoKit flips the switch and dismisses", async ({ page }) => {
      const initial = await telemetryEnabled(page);
      expect(typeof initial).toBe("boolean");
      try {
        const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
        await page.goto("/");
        const strip = page.getByRole("complementary", { name: "Notice" });
        await strip.getByRole("button", { name: "Turn off for HexoKit" }).click();

        await expect.poll(() => telemetryEnabled(page)).toBe(false);
        await expect(strip).toBeHidden();
        await expect.poll(() => fake.mutations)
          .toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);
      } finally {
        const restored = await page.request.post("/api/settings", { data: { [KEY]: initial } });
        expect(restored.ok()).toBe(true);
      }
    });
  });
}
