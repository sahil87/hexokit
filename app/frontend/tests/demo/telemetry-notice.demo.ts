/**
 * Before and after keep the rig's live state socket and present the daemon's
 * own compiled notice as unread, so each pass shows its build's wording. Both
 * passes expand the strip under the top bar, follow its Settings link and
 * hold on the telemetry row. The demo projects select desktop and phone
 * viewports. Nothing on the rig is changed.
 */
import { beat, expect, test } from "./_demo";
import { showDaemonNotices } from "../e2e/_announcements";

const before = process.env.DEMO_VARIANT === "before";

/**
 * Proves: the telemetry notice and the Settings row it links to state what
 * this build's Settings switch covers.
 *
 * Steps:
 * 1. Open the Host page and hold on the build's own telemetry notice.
 * 2. Expand Details, check the sentence about the Settings switch, and hold.
 * 3. Follow its Settings link and confirm the strip closes.
 * 4. Check the telemetry row's statement of what Off stops, hold, then close Settings.
 */
test("telemetry notice and its Settings row on desktop and mobile", async ({ page }) => {
  await showDaemonNotices(page);
  await page.goto("/");

  const strip = page.getByRole("complementary", { name: "Notice" });
  await expect(strip.getByText(/usage pings/)).toBeVisible();
  await beat(page, 3000);
  await strip.getByRole("button", { name: "Details" }).click();
  const covers = strip.getByText(before
    ? "The Settings switch stops HexoKit's pings only."
    : "The Settings switch turns it off for HexoKit.");
  await expect(covers).toBeVisible();
  await covers.scrollIntoViewIfNeeded();
  await beat(page, 6000);
  await strip.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(strip).toBeHidden();

  const settings = page.getByRole("dialog", { name: "Settings" });
  const toggle = settings.getByRole("switch", { name: "telemetry.enabled", exact: true });
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(toggle).toBeInViewport();
  await expect(settings.getByText(before
    ? "Off stops HexoKit's pings only."
    : "Off turns telemetry off for HexoKit only: it sends nothing, and the other tools stay on.")).toBeVisible();
  await beat(page, 6000);
  await settings.getByRole("button", { name: "Close settings" }).click();
  await expect(settings).toBeHidden();
  await beat(page);
});
