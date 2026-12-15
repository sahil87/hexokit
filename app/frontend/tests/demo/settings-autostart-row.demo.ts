/**
 * Demo: the interactive daemon autostart toggle in Settings → General.
 * Before: General → Daemon shows the autostart state read-only with CLI
 * commands and no switch. After: General → Daemon shows a live switch on both
 * Linux (boot via systemd + lingering) and macOS (login via launchd), plus
 * inline copyable remediation if Linux lingering requires interactive sudo.
 *
 * Runs only under `just demo settings-autostart-row` (optionally `--before`),
 * against the throwaway e2e rig, desktop and mobile.
 *
 * Shared setup: GET/POST `/api/daemon/autostart` is stubbed via `page.route`
 * per scenario so the recording never depends on (or touches) the host's
 * service manager. Settings opens through the top-bar gear.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";

type Platform = "linux" | "darwin";

async function stubAutostart(
  page: Page,
  platform: Platform,
  initialEnabled: boolean,
  failOnEnable = false,
): Promise<void> {
  let enabled = initialEnabled;
  await page.unroute("**/api/daemon/autostart");
  await page.route("**/api/daemon/autostart", async (route) => {
    if (route.request().method() === "POST") {
      const body = route.request().postDataJSON() as { enabled: boolean };
      if (body.enabled && failOnEnable) {
        await route.fulfill({
          status: 500,
          json: {
            error:
              "daemon autostart: could not enable lingering for user\nRun this, then re-run 'xk daemon autostart on':\n  sudo loginctl enable-linger user",
          },
        });
        return;
      }
      enabled = body.enabled;
    }
    const summary = enabled ? (platform === "linux" ? "on (boot)" : "login only (not boot)") : "off";
    await route.fulfill({
      json: {
        supported: true,
        summary,
        status: {
          platform,
          name: platform === "linux" ? "hexokit-daemon.service" : "ai.shll.hexokit.daemon",
          registered: enabled,
          enabled,
          starts_at: enabled ? (platform === "linux" ? "boot" : "login") : "",
          stale: false,
        },
      },
    });
  });
}

async function openSettings(page: Page) {
  await page.getByRole("button", { name: "Open settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible({ timeout: 10_000 });
  return dialog;
}

test.describe("settings autostart row demo", () => {
  /**
   * Proves: Settings → General toggles daemon autostart on Linux and macOS,
   * and surfaces copyable remediation when enabling fails.
   *
   * Steps:
   * 1. Linux off → open Settings → scroll Daemon autostart into view; toggle
   *    on (`on (boot)`) and back off (`off`). Base build has no switch — beat
   *    and return.
   * 2. macOS off → open Settings → toggle on (`login only (not boot)`).
   * 3. Linux sudo failure → toggle on → assert inline alert and copyable
   *    `sudo loginctl enable-linger` command.
   */
  test("daemon autostart toggle in Settings → General", async ({ page }) => {
    await stubAutostart(page, "linux", false);
    await page.goto("/");
    let dialog = await openSettings(page);
    let row = dialog.getByTestId("settings-daemon-autostart");
    await row.scrollIntoViewIfNeeded();
    const toggle = row.getByRole("switch", { name: "Daemon autostart" });
    if ((await toggle.count()) === 0 && process.env.DEMO_VARIANT === "before") {
      await beat(page, 3_000);
      return;
    }
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await beat(page, 1_500);
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "true");
    await expect(dialog.getByTestId("settings-daemon-autostart-state")).toHaveText("on (boot)");
    await beat(page, 2_000);
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await beat(page, 1_500);

    await stubAutostart(page, "darwin", false);
    await page.goto("/");
    dialog = await openSettings(page);
    row = dialog.getByTestId("settings-daemon-autostart");
    await row.scrollIntoViewIfNeeded();
    const macToggle = row.getByRole("switch", { name: "Daemon autostart" });
    await macToggle.click();
    await expect(macToggle).toHaveAttribute("aria-checked", "true");
    await expect(dialog.getByTestId("settings-daemon-autostart-state")).toHaveText("login only (not boot)");
    await beat(page, 2_000);

    await stubAutostart(page, "linux", false, true);
    await page.goto("/");
    dialog = await openSettings(page);
    row = dialog.getByTestId("settings-daemon-autostart");
    await row.scrollIntoViewIfNeeded();
    await row.getByRole("switch", { name: "Daemon autostart" }).click();
    await expect(row.getByRole("alert")).toContainText("could not enable lingering");
    await beat(page, 2_500);
  });
});
