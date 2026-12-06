/**
 * The desktop and mobile projects visit the Host page on the throwaway rig
 * and keep its live state socket. The rig seeds the daemon's telemetry notice
 * as dismissed, so the demo presents the daemon's own compiled notice as
 * unread: each pass therefore shows the copy of the build it runs against.
 * Nothing on the rig is changed.
 */
import { beat, expect, test } from "./_demo";
import { showDaemonNotices } from "../e2e/_announcements";

/**
 * Proves: the telemetry notice a viewer sees, and the Settings row it links
 * to, state what this build sends and how to turn it off.
 *
 * Steps:
 * 1. Open the Host page and hold on the build's own telemetry notice.
 * 2. Follow its Settings link and confirm the reader closes.
 * 3. Hold on the telemetry row and its description, then close Settings.
 */
test("telemetry notice and its Settings row on desktop and mobile", async ({ page }) => {
  await showDaemonNotices(page);
  await page.goto("/");
  const reader = page.getByRole("dialog", { name: "What's new" });
  await expect(reader.getByRole("heading", { name: /usage pings/ })).toBeVisible();
  await expect(reader.getByText("24 hours after this notice first appears")).toBeVisible();
  await beat(page, 6000);

  await reader.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(reader).toBeHidden();
  const settings = page.getByRole("dialog", { name: "Settings" });
  const toggle = settings.getByRole("switch", { name: "telemetry.enabled", exact: true });
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(toggle).toBeInViewport();
  await beat(page, 5000);
  await settings.getByRole("button", { name: "Close settings" }).click();
  await expect(settings).toBeHidden();
  await beat(page);
});
