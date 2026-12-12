/**
 * Before and after use the same mocked Host page (a released daemon version and
 * a stubbed `POST /api/restart`) on the isolated rig. The demo projects select
 * desktop and phone viewports. The before pass opens the overflow menu, which
 * has no restart row; the after pass shows the `Restart HexoKit…` row and its
 * confirm dialog, then confirms.
 */
import { beat, expect, test } from "./_demo";
import { mockRestartBackend } from "../e2e/_restart-menu";

test("restart row and confirm in the overflow menu", async ({ page }) => {
  const stub = await mockRestartBackend(page);
  await page.goto("/");
  await page.getByRole("button", { name: "More controls" }).click();
  const menu = page.getByRole("menu", { name: "More controls" });
  await expect(menu).toBeVisible();
  if (process.env.DEMO_VARIANT === "before") {
    await expect(menu.getByRole("menuitem", { name: /Restart HexoKit/ })).toHaveCount(0);
    await beat(page, 2500);
    return;
  }

  const row = menu.getByRole("menuitem", { name: /Restart HexoKit…/ });
  await expect(row).toBeVisible();
  await beat(page, 1600);
  await row.click();
  const dialog = page.getByRole("dialog", { name: "Restart HexoKit?" });
  await expect(dialog).toBeVisible();
  await beat(page);
  await dialog.getByRole("button", { name: "Restart" }).click();
  await expect(page.getByText("rk-jobs:restart is running")).toBeVisible();
  expect(stub.posts).toBe(1);
  await beat(page);
});
