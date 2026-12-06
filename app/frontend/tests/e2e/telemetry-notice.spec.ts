/**
 * Each case runs on the isolated Host page at a desktop or touch viewport.
 * The first two use the shared announcement fixture, which intercepts the
 * state socket, notice POSTs, and hosted release requests; dismissal updates
 * the mock's replay state. The third keeps the rig daemon's live state socket
 * and only presents its compiled notice as unread, so the copy under test is
 * the daemon's own. Settings reads use the rig's daemon. No host-global
 * settings are changed.
 */
import { expect, test } from "@playwright/test";
import { mockAnnouncements, showDaemonNotices, telemetryNotice } from "./_announcements";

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
     *    dashboard link, and shown mark.
     * 2. Follow Settings and verify the telemetry address and visible row.
     * 3. Check that the reader closed and reported dismissal.
     */
    test("shows the telemetry notice and links to its setting", async ({ page }) => {
      const fake = await mockAnnouncements(page, { slot: { entries: [telemetryNotice], whats_new: false } });
      await page.goto("/");

      const reader = page.getByRole("dialog", { name: "What's new" });
      await expect(reader.getByRole("heading", { name: telemetryNotice.title, exact: true })).toBeVisible();
      await expect(reader.getByText(telemetryNotice.body, { exact: true })).toBeVisible();
      await expect(reader.getByRole("link", { name: "Details and public numbers" })).toHaveAttribute("href", "https://telemetry.hexokit.com");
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

    /**
     * Proves: the notice this daemon ships states that every shll tool sends
     * under one shared ID, when sending starts, and how to turn it off for
     * every tool, and the Settings row it links to says the switch covers
     * HexoKit only. Nothing overflows the viewport.
     *
     * Steps:
     * 1. Load the Host page with the daemon's compiled notice presented as unread.
     * 2. Check the title, the facts in the body, and the dashboard link.
     * 3. Check that the page does not scroll sideways.
     * 4. Follow Settings and read the telemetry row's description.
     */
    test("the daemon's notice and Settings row describe the shared telemetry", async ({ page }) => {
      await showDaemonNotices(page);
      await page.goto("/");

      const reader = page.getByRole("dialog", { name: "What's new" });
      await expect(reader.getByRole("heading", { name: "HexoKit and the other shll tools send anonymous usage pings", exact: true })).toBeVisible();
      for (const fact of [
        "shll, fab-kit, gig, wt, idea, tu, hop",
        "a random ID shared by the shll tools on this machine",
        "Command-line tools report once",
        "HexoKit reports when a client first connects and again for each new kind of client, with the kinds connected",
        "HexoKit starts sending 24 hours after this notice first appears",
        "run shll telemetry disable or set DO_NOT_TRACK=1",
        "The Settings switch stops HexoKit's pings only",
      ]) {
        await expect(reader.getByText(fact)).toBeVisible();
      }
      await expect(reader.getByRole("link", { name: "Details and public numbers" })).toHaveAttribute("href", "https://telemetry.hexokit.com");
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

      await reader.getByRole("button", { name: "Settings", exact: true }).click();
      await expect(reader).toBeHidden();
      const settings = page.getByRole("dialog", { name: "Settings" });
      await expect(settings.getByRole("switch", { name: "telemetry.enabled", exact: true })).toBeInViewport();
      for (const fact of [
        "and again that day when a new kind of client connects",
        "a random ID shared by the shll tools on this machine",
        "Off stops HexoKit's pings only. To turn telemetry off for every shll tool, run shll telemetry disable or set DO_NOT_TRACK=1.",
      ]) {
        await expect(settings.getByText(fact).first()).toBeVisible();
      }
    });
  });
}
