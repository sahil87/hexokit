/**
 * Before and after use the same mocked Host page (released Homebrew daemon
 * v3.44.0 with a pending major update to v4.0.0 and a stubbed `POST /api/update`)
 * on the isolated rig across both desktop and mobile viewports.
 * - Before: the update trigger renders green without a major indicator and fires
 *   `POST /api/update` immediately on click with zero confirmation.
 * - After: the update trigger renders amber (`(major)`), clicking opens
 *   `MajorUpdateConfirmDialog` (Cancel -> reopen -> Confirm), and only
 *   confirmation sends `{ allowMajor: true }`.
 */
import { beat, expect, test } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const MAJOR_UPDATE_PAYLOAD = {
  tools: [{ tool: "hexokit", current: "3.44.0", latest: "4.0.0", updateAvailable: true, notable: true }],
  key: "hexokit@4.0.0",
  current: "3.44.0",
  latest: "4.0.0",
};

test("major-version update amber warning and confirmation dialog", async ({ page }, testInfo) => {
  const posts: unknown[] = [];

  await page.routeWebSocket(/\/ws\/terminals/, () => {
    /* accept and hold open; send nothing */
  });
  await page.route("**/api/servers", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/update", async (route) => {
    posts.push(route.request().postDataJSON() ?? {});
    await route.fulfill({
      status: 202,
      contentType: "application/json",
      body: JSON.stringify({
        status: "updating",
        watch: { server: "rk-daemon", session: "rk-jobs", window: "update", window_id: "@5" },
      }),
    });
  });

  await mockStateSocket(page, {
    sessions: "[]",
    version: { version: "3.44.0", boot: "b1", brew: true },
    updateAvailable: MAJOR_UPDATE_PAYLOAD,
  });

  await page.goto("/");
  const isMobile = testInfo.project.name === "mobile";

  if (process.env.DEMO_VARIANT === "before") {
    const chip = page.getByRole("button", { name: "Update HexoKit: v3.44.0 → v4.0.0" });
    if (isMobile && !(await chip.isVisible().catch(() => false))) {
      await page.getByRole("button", { name: "More controls" }).click();
      const menu = page.getByRole("menu", { name: "More controls" });
      const row = menu.getByRole("menuitem", { name: /Update HexoKit: v3.44.0 → v4.0.0/ });
      await expect(row).toBeVisible();
      await beat(page, 1400);
      await row.click();
    } else {
      await expect(chip).toBeVisible();
      await beat(page, 1400);
      await chip.click();
    }
    await expect.poll(() => posts.length).toBe(1);
    await beat(page, 1400);
    return;
  }

  const triggerUpdateSurface = async () => {
    const chip = page.getByRole("button", {
      name: "Major update HexoKit: v3.44.0 → v4.0.0 — cycles all tmux sessions on this host",
    });
    if (isMobile && !(await chip.isVisible().catch(() => false))) {
      await page.getByRole("button", { name: "More controls" }).click();
      const menu = page.getByRole("menu", { name: "More controls" });
      const row = menu.getByRole("menuitem", {
        name: "Major update HexoKit: v3.44.0 → v4.0.0 — cycles all tmux sessions on this host",
      });
      await expect(row).toBeVisible();
      await beat(page, 1000);
      await row.click();
    } else {
      await expect(chip).toBeVisible();
      await beat(page, 1000);
      await chip.click();
    }
  };

  await triggerUpdateSurface();
  const dialog = page.getByRole("dialog", { name: "Major update: HexoKit v3.44.0 → v4.0.0" });
  await expect(dialog).toBeVisible();
  expect(posts).toHaveLength(0);
  await beat(page, 1400);

  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  expect(posts).toHaveLength(0);
  await beat(page, 800);

  await triggerUpdateSurface();
  await expect(dialog).toBeVisible();
  await beat(page, 1000);
  await dialog.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }).click();
  await expect(dialog).toBeHidden();
  await expect.poll(() => posts.length).toBe(1);
  expect(posts).toEqual([{ allowMajor: true }]);
  await expect(page.getByText("rk-jobs:update is running")).toBeVisible();
  await beat(page, 1400);
});
