/**
 * Demo: the read-only daemon autostart row in Settings → General. Before: the
 * settings page says nothing about autostart (only the Host card row exists).
 * After: General → This host shows the autostart state with the exact
 * commands to turn it on and off, and the platform note (Linux enables
 * lingering and may ask for sudo; macOS starts at login only).
 *
 * Runs only under `just demo settings-autostart-row` (optionally `--before`),
 * against the throwaway e2e rig, desktop and mobile.
 *
 * Shared setup: `/api/daemon/autostart` is stubbed via `page.route` per
 * scenario so the recording never depends on (or touches) the host's service
 * manager. Settings opens through the top-bar gear.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";

type Scenario = { summary: string; platform: string };

const SCENARIOS: Scenario[] = [
  { summary: "off (lingering is off)", platform: "linux" },
  { summary: "on (boot)", platform: "linux" },
  { summary: "login only (not boot)", platform: "darwin" },
];

async function stubAutostart(page: Page, scenario: Scenario): Promise<void> {
  await page.unroute("**/api/daemon/autostart");
  await page.route("**/api/daemon/autostart", (route) =>
    route.fulfill({
      json: {
        supported: true,
        summary: scenario.summary,
        status: { platform: scenario.platform, registered: true, enabled: true, starts_at: "login", stale: false },
      },
    }),
  );
}

async function openSettings(page: Page) {
  await page.getByRole("button", { name: "Open settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible({ timeout: 10_000 });
  return dialog;
}

test.describe("settings autostart row demo", () => {
  /**
   * Proves: Settings → General shows the daemon autostart state read-only,
   * with copyable on/off commands and a per-platform note.
   *
   * Steps:
   * 1. For each scenario (Linux off, Linux on, macOS login only): stub the
   *    route, open `/`, open Settings via the top-bar gear, scroll the MCP endpoint
   *    row into view; `beat()`.
   * 2. Base build: there is no autostart row — `beat()` and stop after the
   *    first scenario.
   * 3. This build: assert the summary and both commands, scroll the row into
   *    view; `beat()`.
   */
  test("daemon autostart row in Settings → General", async ({ page }) => {
    for (const scenario of SCENARIOS) {
      await stubAutostart(page, scenario);
      await page.goto("/");
      const dialog = await openSettings(page);
      await dialog.getByTestId("settings-mcp-endpoint").scrollIntoViewIfNeeded();
      const state = dialog.getByTestId("settings-daemon-autostart-state");
      if ((await state.count()) === 0 && process.env.DEMO_VARIANT === "before") {
        await beat(page, 3_000);
        return;
      }
      await expect(state).toHaveText(scenario.summary);
      const row = dialog.getByTestId("settings-daemon-autostart");
      await expect(row).toContainText("rk daemon autostart on");
      await expect(row).toContainText("rk daemon autostart off");
      await row.scrollIntoViewIfNeeded();
      await beat(page, 2_500);
    }
  });
});
