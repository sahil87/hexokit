/**
 * Restart HexoKit… menu row on a dev build: the row is not offered, matching
 * the palette's dev gate and the backend's 409 on `/api/restart`.
 *
 * Shared setup: the Host page with the mocked backend from
 * `mockRestartBackend`, with the state socket reporting the `dev` daemon
 * version. `POST /api/restart` is stubbed; the rig never restarts a real
 * daemon.
 */
import { test, expect } from "@playwright/test";
import { mockRestartBackend } from "./_restart-menu";

/**
 * Proves: a dev daemon's overflow menu has no `Restart HexoKit…` row.
 *
 * Steps:
 * 1. Load the Host page against a daemon reporting version `dev`.
 * 2. Open the `More controls` menu; assert the App section's `Help` row is
 *    present (the menu rendered) and `Restart HexoKit…` is absent.
 */
test("dev build hides the Restart HexoKit… row", async ({ page }) => {
  await mockRestartBackend(page, "dev");
  await page.goto("/");
  await page.getByRole("button", { name: "More controls" }).click();
  const menu = page.getByRole("menu", { name: "More controls" });
  await expect(menu.getByRole("menuitem", { name: /Help/ }).first()).toBeVisible();
  await expect(menu.getByRole("menuitem", { name: /Restart HexoKit/ })).toHaveCount(0);
});
