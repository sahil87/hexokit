/**
 * Demo: the Autorestore on system restart row in Settings → General → Daemon.
 * Before: General → Daemon shows only Daemon autostart (no autorestore row).
 * After: General → Daemon shows Autorestore on system restart disabled with
 * "Requires Daemon autostart to be enabled." while autostart is off, enables
 * and commits `daemon.autorestore` once autostart is turned on (both Linux
 * `on (boot)` and macOS `login only (not boot)`), and preserves the stored
 * preference when autostart is turned back off.
 *
 * Runs only under `just demo daemon-autorestore` (optionally `--before`),
 * against the throwaway e2e rig, desktop and mobile.
 *
 * Shared setup: GET/POST `/api/daemon/autostart` is stubbed via `page.route`
 * per scenario so the recording never touches the host's service manager.
 * Settings opens through the top-bar gear.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";

type Platform = "linux" | "darwin";

async function stubAutostart(
  page: Page,
  platform: Platform,
  initialEnabled: boolean,
): Promise<void> {
  let enabled = initialEnabled;
  await page.unroute("**/api/daemon/autostart");
  await page.route("**/api/daemon/autostart", async (route) => {
    if (route.request().method() === "POST") {
      const body = route.request().postDataJSON() as { enabled: boolean };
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

test.describe("daemon autorestore row demo", () => {
  /**
   * Proves: Settings → General → Daemon gates Autorestore on system restart on
   * Daemon autostart across Linux and macOS and preserves the stored toggle
   * when autostart turns off.
   *
   * Steps:
   * 1. Linux off → open Settings → show Autorestore disabled with helper note
   *    (on base build without the row, dwell and return).
   * 2. Toggle Daemon autostart on (`on (boot)`) → enable Autorestore.
   * 3. Toggle Daemon autostart off → Autorestore disables while retaining its
   *    checked state.
   * 4. Switch stub to macOS (`login only (not boot)`) → reopen Settings →
   *    show macOS copy and interactive Autorestore toggle.
   */
  test("Autorestore on system restart in Settings → General → Daemon", async ({ page }) => {
    await page.request.post("/api/settings", { data: { "daemon.autorestore": false } }).catch(() => {});
    try {
      await stubAutostart(page, "linux", false);
      await page.goto("/");
      let dialog = await openSettings(page);
      const autostartRow = dialog.getByTestId("settings-daemon-autostart");
      await autostartRow.scrollIntoViewIfNeeded();

      const autorestoreToggle = dialog.getByTestId("settings-daemon-autorestore-toggle");
      if ((await autorestoreToggle.count()) === 0 && process.env.DEMO_VARIANT === "before") {
        await beat(page, 3_000);
        return;
      }

      await autorestoreToggle.scrollIntoViewIfNeeded();
      await expect(autorestoreToggle).toBeDisabled();
      await beat(page, 1_500);

      // Enable Daemon autostart → Autorestore becomes enabled; flip it on.
      const linuxAutostart = autostartRow.getByRole("switch", { name: "Daemon autostart" });
      await linuxAutostart.click();
      await expect(autorestoreToggle).toBeEnabled();
      await beat(page, 1_000);
      await autorestoreToggle.click();
      await expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");
      await beat(page, 1_500);

      // Turn Daemon autostart back off → Autorestore disables, keeps checked state.
      await linuxAutostart.click();
      await expect(autorestoreToggle).toBeDisabled();
      await expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");
      await beat(page, 1_500);

      // macOS login-only autostart also enables Autorestore with platform copy.
      await stubAutostart(page, "darwin", true);
      await page.goto("/");
      dialog = await openSettings(page);
      const macAutorestore = dialog.getByTestId("settings-daemon-autorestore-toggle");
      await macAutorestore.scrollIntoViewIfNeeded();
      await expect(macAutorestore).toBeEnabled();
      await expect(macAutorestore).toHaveAttribute("aria-checked", "true");
      await expect(dialog.getByText(/after a reboot and login\./)).toBeVisible();
      await beat(page, 2_000);
    } finally {
      await page.request.post("/api/settings", { data: { "daemon.autorestore": false } }).catch(() => {});
    }
  });
});
