/**
 * Before and after keep the rig's live state socket and present the daemon's
 * own compiled notice as unread. The base build shows that notice in the
 * What's-new reader; the strip build shows it inline under the top bar. Both
 * passes then follow the same Settings link and hold on the telemetry row.
 * The demo projects select desktop and phone viewports. Nothing on the rig is
 * changed.
 */
import { beat, expect, test } from "./_demo";
import { showDaemonNotices } from "../e2e/_announcements";

/**
 * Proves: the telemetry notice a viewer sees — in the reader before this
 * change and in the strip after — and the Settings row it links to state what
 * this build sends and how to turn it off.
 *
 * Steps:
 * 1. Open the Host page and hold on the build's own telemetry notice.
 * 2. Follow its Settings link and confirm the notice surface closes.
 * 3. Hold on the telemetry row and its description, then close Settings.
 */
test("telemetry notice and its Settings row on desktop and mobile", async ({ page }) => {
  await showDaemonNotices(page);
  await page.goto("/");

  if (process.env.DEMO_VARIANT === "before") {
    const reader = page.getByRole("dialog", { name: "What's new" });
    await expect(reader.getByRole("heading", { name: /usage pings/ })).toBeVisible();
    await expect(reader.getByText("24 hours after this notice first appears")).toBeVisible();
    await beat(page, 6000);
    await reader.getByRole("button", { name: "Settings", exact: true }).click();
    await expect(reader).toBeHidden();
  } else {
    const strip = page.getByRole("complementary", { name: "Notice" });
    await expect(strip.getByText(/usage pings/)).toBeVisible();
    await beat(page, 6000);
    await strip.getByRole("button", { name: "Details" }).click();
    await expect(strip.getByText("24 hours after this notice first appears")).toBeVisible();
    await beat(page, 5000);
    await strip.getByRole("button", { name: "Settings", exact: true }).click();
    await expect(strip).toBeHidden();
  }

  const settings = page.getByRole("dialog", { name: "Settings" });
  const toggle = settings.getByRole("switch", { name: "telemetry.enabled", exact: true });
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(toggle).toBeInViewport();
  await beat(page, 5000);
  await settings.getByRole("button", { name: "Close settings" }).click();
  await expect(settings).toBeHidden();
  await beat(page);
});
