/**
 * The desktop and mobile projects visit the Host page with a mocked state
 * socket, notice POSTs, and release feed. The base has an empty registry.
 * The after pass changes the real preference on the throwaway daemon and
 * restores it before the next project runs.
 */
import { beat, expect, test } from "./_demo";
import { mockAnnouncements, telemetryNotice } from "../e2e/_announcements";

/**
 * Proves: a new viewer sees the usage notice and can use its Settings link
 * to turn telemetry off. The base opens the same Host page without a notice.
 *
 * Steps:
 * 1. Open the Host page and record the first view on each build.
 * 2. In the after pass, follow Settings and confirm the reader closes.
 * 3. Turn off telemetry, show the saved switch state, then close Settings.
 */
test("telemetry notice and opt-out on desktop and mobile", async ({ page }) => {
  const before = process.env.DEMO_VARIANT === "before";
  const fake = await mockAnnouncements(page, {
    slot: { entries: before ? [] : [telemetryNotice], whats_new: false },
  });
  await page.goto("/");
  const reader = page.getByRole("dialog", { name: "What's new" });
  if (before) {
    await expect(page.getByRole("button", { name: "More controls" })).toBeVisible();
    await expect(reader).toBeHidden();
    await beat(page, 2200);
    return;
  }

  await expect(reader.getByRole("heading", { name: telemetryNotice.title, exact: true })).toBeVisible();
  await expect(reader.getByText(telemetryNotice.body, { exact: true })).toBeVisible();
  await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`]);
  await beat(page, 3000);
  await reader.getByRole("button", { name: "Settings", exact: true }).click();
  await expect(reader).toBeHidden();
  await expect.poll(() => fake.mutations).toEqual([`${telemetryNotice.id}/shown`, `${telemetryNotice.id}/dismiss`]);

  const settings = page.getByRole("dialog", { name: "Settings" });
  const toggle = settings.getByRole("switch", { name: "telemetry.enabled", exact: true });
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(toggle).toBeInViewport();
  await beat(page, 1600);
  try {
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await beat(page, 2000);
    await settings.getByRole("button", { name: "Close settings" }).click();
    await expect(settings).toBeHidden();
    await beat(page);
  } finally {
    const response = await page.request.post("/api/settings", { data: { "telemetry.enabled": true } });
    expect(response.ok()).toBe(true);
  }
});
