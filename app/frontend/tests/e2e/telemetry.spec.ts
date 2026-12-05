/**
 * Settings and palette share the live telemetry preference on desktop and mobile.
 * Both viewports use the isolated rig's real backend and registry, with no route
 * stubs or tmux fixtures. Each test restores the initial preference through
 * the API even if an assertion fails.
 */
import { expect, test, type Page } from "@playwright/test";
import { openPalette, READY_TIMEOUT } from "./_ready";

const KEY = "telemetry.enabled";

async function telemetryEnabled(page: Page): Promise<boolean | undefined> {
  const res = await page.request.get("/api/settings");
  expect(res.ok()).toBe(true);
  const body: { settings: Array<{ key: string; value: unknown }> } = await res.json();
  const value = body.settings.find((entry) => entry.key === KEY)?.value;
  return typeof value === "boolean" ? value : undefined;
}

async function chooseAction(page: Page, label: string) {
  const input = await openPalette(page);
  await input.fill(label);
  await page.getByRole("option").filter({ has: page.getByText(label, { exact: true }) }).click();
}

for (const { name, viewport, hasTouch } of [
  { name: "desktop", viewport: { width: 1280, height: 800 }, hasTouch: false },
  { name: "mobile", viewport: { width: 375, height: 812 }, hasTouch: true },
]) {
  test.describe(name, () => {
    test.use({ viewport, hasTouch });
    test.setTimeout(2 * READY_TIMEOUT);

    /**
     * Proves: the Settings switch updates the persisted telemetry preference
     * and the palette offers the reverse action for the current value.
     *
     * Steps:
     * 1. Read the initial value from the rig and navigate to the host page.
     * 2. Open Settings with the palette and check the telemetry switch.
     * 3. Flip the switch and wait for the daemon to serve the new value.
     * 4. Close Settings, choose the opposite palette action and verify persistence.
     * 5. Reopen Settings and verify the switch reflects the palette write.
     * 6. Restore the starting preference in a finally block.
     */
    test("telemetry preference round-trips through Settings and the palette", async ({ page }) => {
      const initial = await telemetryEnabled(page);
      expect(typeof initial).toBe("boolean");

      try {
        await page.goto("/");
        await chooseAction(page, "Settings: Open");
        const dialog = page.getByRole("dialog", { name: "Settings" });
        const toggle = dialog.getByRole("switch", { name: "Anonymous usage telemetry" });
        await expect(toggle).toHaveAttribute("aria-checked", String(initial));
        await toggle.click();
        await expect.poll(() => telemetryEnabled(page)).toBe(!initial);

        await dialog.getByRole("button", { name: "Close settings" }).click();
        await chooseAction(page, initial ? "Telemetry: Enable" : "Telemetry: Disable");
        await expect.poll(() => telemetryEnabled(page)).toBe(initial);

        await chooseAction(page, "Settings: Open");
        await expect(toggle).toHaveAttribute("aria-checked", String(initial));
      } finally {
        const restored = await page.request.post("/api/settings", { data: { [KEY]: initial } });
        expect(restored.ok()).toBe(true);
      }
    });
  });
}
