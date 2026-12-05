/**
 * Demo: the top-bar Settings gear as a toggle, recorded for PR evidence.
 * Before: a second click on the latched gear does nothing — Settings stays
 * open. After: the second click closes Settings and the gear unlatches.
 *
 * Runs only under `just demo settings-gear-toggle` (optionally `--before`),
 * against the throwaway e2e rig, once per project (desktop and mobile).
 *
 * Shared setup: `/api/servers`, the terminals mux and the state socket are
 * stubbed so the Host page renders deterministically.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("settings-gear-toggle demo", () => {
  /**
   * Proves: clicking the latched top-bar gear closes Settings (after), where
   * it previously left Settings open (before).
   *
   * Steps:
   * 1. Stub the backend; open Host Overview (`/`).
   * 2. Click the gear; dwell on the open Settings overlay with the gear latched.
   * 3. Click the gear again; dwell. After: Settings is closed and the gear is
   *    unpressed. Before: Settings is still open.
   */
  test("clicking the gear again closes Settings", async ({ page }) => {
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: "default", sessionCount: 0 }] }),
    );
    await mockStateSocket(page, {});
    await page.goto("/");

    const gear = page.getByRole("button", { name: "Open settings" });
    await expect(gear).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_200);

    await gear.click();
    await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
    await beat(page, 1_500);

    await gear.click();
    await beat(page, 1_500);
    if (!BEFORE) {
      await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);
      await expect(gear).toHaveAttribute("aria-pressed", "false");
    }
    await beat(page, 1_000);
  });
});
