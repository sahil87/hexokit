/**
 * The desktop and mobile projects visit the Host page on the throwaway rig
 * and keep its live state socket. The rig seeds the daemon's telemetry notice
 * as dismissed, so the demo presents the daemon's own compiled notice as
 * unread in the notice strip: each pass therefore shows the copy of the build
 * it runs against. Nothing on the rig is changed.
 */
import { beat, expect, test } from "./_demo";
import { showDaemonNotices } from "../e2e/_announcements";

/**
 * Proves: the telemetry notice a viewer sees in the strip, its expanded
 * facts, and the Settings row it links to state what this build sends and how
 * to turn it off.
 *
 * Steps:
 * 1. Open the Host page and hold on the build's own telemetry notice strip.
 * 2. Expand Details and hold on the facts and links.
 * 3. Follow its Settings link and confirm the strip closes.
 * 4. Hold on the telemetry row and its description, then close Settings.
 */
test("telemetry notice strip and its Settings row on desktop and mobile", async ({ page }) => {
  await showDaemonNotices(page);
  await page.goto("/");
  const strip = page.getByRole("complementary", { name: "Notice" });
  await expect(strip.getByText(/usage pings/)).toBeVisible();
  await beat(page, 6000);

  await strip.getByRole("button", { name: "Details" }).click();
  await expect(strip.getByText("24 hours after this notice first appears")).toBeVisible();
  await beat(page, 5000);

  await strip.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(strip).toBeHidden();
  const settings = page.getByRole("dialog", { name: "Settings" });
  const toggle = settings.getByRole("switch", { name: "telemetry.enabled", exact: true });
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(toggle).toBeInViewport();
  await beat(page, 5000);
  await settings.getByRole("button", { name: "Close settings" }).click();
  await expect(settings).toBeHidden();
  await beat(page);
});
