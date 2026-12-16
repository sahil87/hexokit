import { test, expect, type Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";
import { openPalette } from "./_ready";

// Fully mocked host-page spec: `setupMajorUpdateMock` runs before each
// navigation — `/api/servers` returns `[]`, `/ws/terminals` is accepted and held
// silent, the state socket replays a released Homebrew daemon (`version:
// "3.44.0"`, `brew: true`) and a major `update-available` verdict (`hexokit
// 3.44.0 → 4.0.0`), `POST /api/updates/check` returns the same major verdict
// synchronously, and `POST /api/update` records parsed JSON request bodies and
// fulfills `202 updating` with a `watch` target so no real update or daemon
// restart ever executes on the rig. No host-global state is mutated.

type UpdateMockHandle = {
  posts: Array<{ force?: boolean; allowMajor?: boolean }>;
};

const MAJOR_UPDATE_PAYLOAD = {
  tools: [{ tool: "hexokit", current: "3.44.0", latest: "4.0.0", updateAvailable: true, notable: true }],
  key: "hexokit@4.0.0",
  current: "3.44.0",
  latest: "4.0.0",
};

const TEST_SESSIONS = JSON.stringify([
  {
    name: "main",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "shell",
        worktreePath: "/tmp",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
      },
    ],
  },
]);

async function setupMajorUpdateMock(page: Page): Promise<UpdateMockHandle> {
  const handle: UpdateMockHandle = { posts: [] };

  await page.routeWebSocket(/\/ws\/terminals/, () => {
    /* accept and hold open; send nothing */
  });
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: "test", sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/updates/check", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ...MAJOR_UPDATE_PAYLOAD, source: "released" }),
    }),
  );
  await page.route("**/api/update", async (route) => {
    const body = (route.request().postDataJSON() ?? {}) as {
      force?: boolean;
      allowMajor?: boolean;
    };
    handle.posts.push(body);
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
    sessions: TEST_SESSIONS,
    version: { version: "3.44.0", boot: "b1", brew: true },
    updateAvailable: MAJOR_UPDATE_PAYLOAD,
  });

  return handle;
}

test.describe("Major-version update confirmation dialog", () => {
  /**
   * Proves: a pending major HexoKit update renders the top-bar UpdateChip in
   * amber major styling, intercepts clicks with `MajorUpdateConfirmDialog`
   * focusing `Cancel`, aborts cleanly on Escape and Cancel without sending
   * `POST /api/update`, and sends `{ allowMajor: true }` after confirmation.
   *
   * Steps:
   * 1. Install the major-update mock, navigate to `/`, and assert the amber
   *    `⬆ v4.0.0 (major)` chip is visible with the session-cycling label.
   * 2. Click the chip, assert `MajorUpdateConfirmDialog` opens with `Cancel`
   *    focused and zero `POST /api/update` calls sent.
   * 3. Press `Escape` to dismiss the dialog, assert zero `POST /api/update` calls
   *    and the chip remains idle.
   * 4. Reopen the dialog and click `Cancel`, asserting zero `POST /api/update` calls.
   * 5. Reopen the dialog and click `Cycle sessions & update to v4.0.0`,
   *    asserting `POST /api/update` receives `{ allowMajor: true }` once.
   */
  test("top-bar major UpdateChip requires confirmation and sends allowMajor: true", async ({
    page,
  }) => {
    const mock = await setupMajorUpdateMock(page);
    await page.goto("/");

    const chip = page.getByRole("button", {
      name: "Major update HexoKit: v3.44.0 → v4.0.0 — cycles all tmux sessions on this host",
    });
    await expect(chip).toBeVisible();
    await expect(chip).toContainText("⬆ v4.0.0 (major)");
    await expect(chip).toHaveClass(/border-signal-yellow/);

    await chip.click();
    const dialog = page.getByRole("dialog", { name: "Major update: HexoKit v3.44.0 → v4.0.0" });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
    expect(mock.posts).toHaveLength(0);

    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    expect(mock.posts).toHaveLength(0);
    await expect(chip).toContainText("⬆ v4.0.0 (major)");

    await chip.click();
    await expect(dialog).toBeVisible();
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
    expect(mock.posts).toHaveLength(0);

    await chip.click();
    await expect(dialog).toBeVisible();
    await dialog.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByText("rk-jobs:update is running")).toBeVisible();
    expect(mock.posts).toEqual([{ allowMajor: true }]);
  });

  /**
   * Proves: selecting `HexoKit: Update Now` from the command palette opens
   * `MajorUpdateConfirmDialog` before posting, sends nothing on Cancel, and
   * sends `{ force: true, allowMajor: true }` on Confirm.
   *
   * Steps:
   * 1. Install the major-update mock and navigate to `/`.
   * 2. Open the command palette, filter to `HexoKit: Update Now`, and select it.
   * 3. Assert the confirmation dialog opens with zero `POST /api/update` calls,
   *    then click `Cancel` and confirm still zero calls.
   * 4. Re-open the palette, select `HexoKit: Update Now`, and click
   *    `Cycle sessions & update to v4.0.0`.
   * 5. Assert `POST /api/update` received `{ force: true, allowMajor: true }`.
   */
  test("command palette HexoKit: Update Now confirms before sending force + allowMajor", async ({
    page,
  }) => {
    const mock = await setupMajorUpdateMock(page);
    await page.goto("/");
    await expect(
      page.getByRole("button", {
        name: "Major update HexoKit: v3.44.0 → v4.0.0 — cycles all tmux sessions on this host",
      }),
    ).toBeVisible();

    let input = await openPalette(page);
    await input.fill("HexoKit: Update Now");
    await page.getByRole("option", { name: /HexoKit: Update Now/ }).click();

    const dialog = page.getByRole("dialog", { name: "Major update: HexoKit v3.44.0 → v4.0.0" });
    await expect(dialog).toBeVisible();
    expect(mock.posts).toHaveLength(0);

    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toBeHidden();
    expect(mock.posts).toHaveLength(0);

    input = await openPalette(page);
    await input.fill("HexoKit: Update Now");
    await page.getByRole("option", { name: /HexoKit: Update Now/ }).click();
    await expect(dialog).toBeVisible();
    await dialog.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }).click();
    await expect.poll(() => mock.posts.length).toBe(1);
    expect(mock.posts).toEqual([{ force: true, allowMajor: true }]);
  });

  /**
   * Proves: triggering `"Update Now"` from the check-updates result toast opens
   * `MajorUpdateConfirmDialog` before posting and only sends
   * `{ force: true, allowMajor: true }` after confirmation.
   *
   * Steps:
   * 1. Install the major-update mock and navigate to `/`.
   * 2. Open the command palette, run `HexoKit: Check for Updates`, and wait for
   *    the info toast carrying `Update Now`.
   * 3. Click `Update Now` on the toast, assert `MajorUpdateConfirmDialog` opens
   *    with zero `POST /api/update` calls, and confirm with
   *    `Cycle sessions & update to v4.0.0`.
   * 4. Assert `POST /api/update` received `{ force: true, allowMajor: true }`.
   */
  test("check-updates toast Update Now confirms before sending force + allowMajor", async ({
    page,
  }) => {
    const mock = await setupMajorUpdateMock(page);
    await page.goto("/");
    await expect(
      page.getByRole("button", {
        name: "Major update HexoKit: v3.44.0 → v4.0.0 — cycles all tmux sessions on this host",
      }),
    ).toBeVisible();

    const input = await openPalette(page);
    await input.fill("HexoKit: Check for Updates");
    await page.getByRole("option", { name: "HexoKit: Check for Updates", exact: true }).click();

    const toastAction = page.getByRole("button", { name: "Update Now" });
    await expect(toastAction).toBeVisible();
    await toastAction.click();

    const dialog = page.getByRole("dialog", { name: "Major update: HexoKit v3.44.0 → v4.0.0" });
    await expect(dialog).toBeVisible();
    expect(mock.posts).toHaveLength(0);

    await dialog.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }).click();
    await expect.poll(() => mock.posts.length).toBe(1);
    expect(mock.posts).toEqual([{ force: true, allowMajor: true }]);
  });

  /**
   * Proves: at a mobile viewport on a terminal route where the update chip
   * overflows into the `More controls` menu, the overflow attention dot and
   * version row render in amber major warning styling, and clicking the row
   * opens `MajorUpdateConfirmDialog` before sending `{ allowMajor: true }`.
   *
   * Steps:
   * 1. Set viewport to 375×812, install the major-update mock, and navigate to `/test/1`.
   * 2. Assert the `overflow-attention` badge is visible with `bg-signal-yellow`.
   * 3. Open `More controls`, assert the amber `HexoKit v3.44.0 → v4.0.0 (major) ⬆`
   *    menuitem is visible, and click it.
   * 4. Assert `MajorUpdateConfirmDialog` opens with zero `POST /api/update` calls,
   *    then confirm and assert `{ allowMajor: true }` was sent.
   */
  test("mobile overflow-menu major row renders amber and confirms before allowMajor", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    const mock = await setupMajorUpdateMock(page);
    await page.goto("/test/1");

    const badge = page.getByTestId("overflow-attention");
    await expect(badge).toBeVisible();
    await expect(badge).toHaveClass(/bg-signal-yellow/);

    await page.getByRole("button", { name: "More controls" }).click();
    const menu = page.getByRole("menu", { name: "More controls" });
    const row = menu.getByRole("menuitem", {
      name: "Major update HexoKit: v3.44.0 → v4.0.0 — cycles all tmux sessions on this host",
    });
    await expect(row).toBeVisible();
    await expect(row).toContainText("HexoKit v3.44.0 → v4.0.0 (major) ⬆");
    await expect(row).toHaveClass(/text-signal-yellow/);

    await row.click();
    const dialog = page.getByRole("dialog", { name: "Major update: HexoKit v3.44.0 → v4.0.0" });
    await expect(dialog).toBeVisible();
    expect(mock.posts).toHaveLength(0);

    await dialog.getByRole("button", { name: "Cycle sessions & update to v4.0.0" }).click();
    await expect.poll(() => mock.posts.length).toBe(1);
    expect(mock.posts).toEqual([{ allowMajor: true }]);
  });
});
