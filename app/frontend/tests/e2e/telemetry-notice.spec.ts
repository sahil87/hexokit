/**
 * Each case runs on the isolated Host page with the shared announcement
 * fixture, which intercepts the state socket, notice POSTs, and hosted release
 * requests; dismissal updates the mock's replay state. The desktop and touch
 * cases run at their own viewports and use the fixture; the small-phone case
 * sets 360×640, and the palette and shown-once cases use the default viewport.
 * Hosted previews are disabled so the compiled notice is the only
 * announcement surface. Settings reads and the Turn off case use the rig's
 * daemon, which restores the initial telemetry preference even on failure. The
 * wording case uses no fixture: it passes the live state socket through and
 * presents the daemon's own compiled notice as unread, and its dismissal
 * changes nothing on the rig, where that notice is seeded dismissed. No
 * host-global settings are changed beyond that restored preference.
 */
import { expect, test, type Page } from "@playwright/test";
import { mockAnnouncements, showDaemonNotices, telemetryNotice } from "./_announcements";
import { openPalette } from "./_ready";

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

    /**
     * Proves: the notice this build's daemon compiles in limits its 24-hour
     * wait to HexoKit's own pings, and it and the Settings row it links to
     * both say the switch turns telemetry off for HexoKit, not that it stops
     * HexoKit's pings only: with the switch off the daemon also stops sending
     * the pings the other shll tools record.
     *
     * Steps:
     * 1. Present the daemon's own notice as unread and load the Host page.
     * 2. Expand Details and check the sentences about the 24 hours and the Settings switch.
     * 3. Follow Settings and check the telemetry row's description.
     */
    test("the daemon's notice and the Settings row say what the switch covers", async ({ page }) => {
      await showDaemonNotices(page);
      await page.goto("/");
      const strip = page.getByRole("complementary", { name: "Notice" });
      await strip.getByRole("button", { name: "Details" }).click();
      await expect(strip.getByText("HexoKit's own pings wait 24 hours after this notice first appears.")).toBeVisible();
      await expect(strip.getByText("The Settings switch turns it off for HexoKit.")).toBeVisible();
      await expect(strip.getByText("pings only")).toHaveCount(0);

      await strip.getByRole("button", { name: "Settings", exact: true }).click();
      const settings = page.getByRole("dialog", { name: "Settings" });
      await expect(settings.getByText("HexoKit also sends the daily pings the other shll tools record on this machine.")).toBeVisible();
      await expect(settings.getByText("Off turns telemetry off for HexoKit only: it sends nothing, and the other tools stay on.")).toBeVisible();
    });
  });
}

/**
 * Proves: at a small phone viewport the expanded strip stacks its controls
 * under a full-width title, caps the body, and leaves the stage taller than
 * zero.
 *
 * Steps:
 * 1. Load the Host page at 360×640 with an undismissed notice.
 * 2. Expand Details and wait for the body.
 * 3. Measure the stage height, the body height, the title width, and the control row's position.
 * 4. Verify the stage is positive, the body is capped, the title spans the strip, and the controls sit below it.
 */
test("the expanded strip leaves the stage visible on a small phone", async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 640 });
  await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
  await page.goto("/");
  const strip = page.getByRole("complementary", { name: "Notice" });
  await strip.getByRole("button", { name: "Details" }).click();
  await expect(strip.getByText("Command-line tools report once.")).toBeVisible();

  const metrics = await page.evaluate(() => {
    const stripEl = document.querySelector("[data-notice-strip]")!;
    const body = document.querySelector("[data-notice-strip-body]")!;
    const title = document.querySelector("[data-notice-strip-title]")!;
    const control = stripEl.querySelector("button")!;
    return {
      stageHeight: document.querySelector(".rk-app-stage")!.getBoundingClientRect().height,
      stripHeight: stripEl.getBoundingClientRect().height,
      bodyHeight: body.getBoundingClientRect().height,
      viewport: window.innerHeight,
      titleWidth: title.getBoundingClientRect().width,
      titleBottom: title.getBoundingClientRect().bottom,
      controlTop: control.getBoundingClientRect().top,
    };
  });
  expect(metrics.stageHeight).toBeGreaterThan(0);
  expect(metrics.stripHeight).toBeLessThan(metrics.viewport);
  expect(metrics.bodyHeight).toBeLessThanOrEqual(metrics.viewport * 0.4 + 1);
  expect(metrics.titleWidth).toBeGreaterThanOrEqual(300);
  expect(metrics.controlTop).toBeGreaterThanOrEqual(metrics.titleBottom - 1);
});

/**
 * Proves: each notice is reported shown once per page load, even after the
 * strip switches to another notice and back.
 *
 * Steps:
 * 1. Load with the telemetry notice and confirm its single shown mark.
 * 2. Deliver a newer unread notice first in the slot and confirm its shown mark.
 * 3. Dismiss the newer notice so the strip returns to the telemetry notice.
 * 4. Verify the telemetry notice is displayed again with no repeated shown mark.
 */
test("reports each notice shown once per page load", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
  await page.goto("/");
  const strip = page.getByRole("complementary", { name: "Notice" });
  const newer = { ...telemetryNotice, id: "newer-notice", title: "A newer notice" };
  await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);

  fake.updateSlot({ entries: [newer, telemetryNotice] });
  await expect(strip).toContainText(newer.title);
  await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`, `${newer.id}/shown`]);

  fake.updateSlot({ entries: [{ ...newer, dismissed: true }, telemetryNotice] });
  await expect(strip).toContainText(telemetryNotice.title);
  await page.waitForTimeout(300);
  expect(fake.mutations).toEqual([`${telemetryNotice.id}/shown`, `${newer.id}/shown`]);
});

/**
 * Proves: the palette's notice settings action opens the telemetry switch and
 * dismisses the notice, matching the strip's Settings link.
 *
 * Steps:
 * 1. Load with an undismissed telemetry notice.
 * 2. Choose Notice: Open settings from the palette.
 * 3. Verify the telemetry address, the cleared strip, and the dismissal mark.
 */
test("the palette opens the notice's settings and dismisses", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
  await page.goto("/");
  const search = await openPalette(page);
  await search.fill("Notice: Open settings");
  await page.getByRole("option").filter({ has: page.getByText("Notice: Open settings", { exact: true }) }).click();

  await expect(page).toHaveURL((url) => url.searchParams.get("settings") === "all/telemetry.enabled");
  await expect(page.getByRole("complementary", { name: "Notice" })).toBeHidden();
  await expect.poll(() => fake.mutations)
    .toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);
});
