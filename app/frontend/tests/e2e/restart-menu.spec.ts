/**
 * Restart HexoKit… menu row e2e: the top-bar overflow menu offers a
 * `Restart HexoKit…` row in its App section, which asks for confirmation before
 * the daemon restart request is sent.
 *
 * Shared setup: `beforeEach` runs on the Host page with a fully mocked backend
 * (`mockRestartBackend`): the state socket reports a released daemon version
 * (`9.9.9`, so the non-dev row is offered), `/api/servers` is empty, the
 * terminal mux socket is accepted and held open, and `POST /api/restart` is
 * answered by a stub that counts requests — the rig must never restart a real
 * daemon. The default desktop viewport is used; the menu is the same on mobile.
 */
import { test, expect } from "@playwright/test";
import { mockRestartBackend, type RestartStub } from "./_restart-menu";

let stub: RestartStub;

test.beforeEach(async ({ page }) => {
  stub = await mockRestartBackend(page);
  await page.goto("/");
  await expect(page.getByLabel("HexoKit home")).toBeVisible();
});

/**
 * Proves: choosing `Restart HexoKit…` only opens a confirm dialog; confirming
 * sends exactly one restart request and offers a watch toast for the restart
 * job.
 *
 * Steps:
 * 1. Open the `More controls` menu and click `Restart HexoKit…`.
 * 2. Assert the `Restart HexoKit?` dialog is up and no request has been sent.
 * 3. Click `Restart`; assert the dialog closes and one `POST /api/restart` was
 *    made.
 * 4. Assert the `rk-jobs:restart is running` watch toast appears.
 */
test("confirming Restart HexoKit… sends one restart request", async ({ page }) => {
  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: /Restart HexoKit…/ }).click();

  const dialog = page.getByRole("dialog", { name: "Restart HexoKit?" });
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText("fresh environment from your login shell");
  expect(stub.posts).toBe(0);

  await dialog.getByRole("button", { name: "Restart" }).click();
  await expect(dialog).toBeHidden();
  await expect.poll(() => stub.posts).toBe(1);
  await expect(page.getByText("rk-jobs:restart is running")).toBeVisible();
});

/**
 * Proves: cancelling the confirm sends nothing — the row is safe to hit by
 * accident.
 *
 * Steps:
 * 1. Open the `More controls` menu and click `Restart HexoKit…`.
 * 2. Click `Cancel`; assert the dialog closes.
 * 3. Assert no `POST /api/restart` was made.
 */
test("cancelling the Restart HexoKit… confirm sends nothing", async ({ page }) => {
  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: /Restart HexoKit…/ }).click();

  const dialog = page.getByRole("dialog", { name: "Restart HexoKit?" });
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  // The row's click has long settled by the time the dialog is gone; one
  // round-trip through the page proves no request is in flight.
  await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 300)));
  expect(stub.posts).toBe(0);
});
