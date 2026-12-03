/**
 * Demo: the Settings stage overlay and its URL deep links, recorded for PR
 * evidence on desktop and mobile.
 *
 * Runs only under `just demo settings-deep-links` on the throwaway web rig.
 * Shared setup: gig, fab, `/api/servers`, `/api/boards`, the terminals mux and
 * state socket are stubbed so the recording never touches real gig/fab files.
 * The streamed group and tab both use the user preset `night-shift`, which
 * gives the preset chooser a named target for its Manage-presets footer.
 */
import { test, expect, beat } from "./_demo";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const option = (page: import("@playwright/test").Page, name: string) =>
  page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: new RegExp(`^${name}\\b(?!-)`) });

test.describe("settings-deep-links demo", () => {
  /**
   * Proves: the gear opens a full-stage overlay, Back closes it, the preset
   * chooser deep-links to a named editor, and reload preserves that address.
   *
   * Steps:
   * 1. Seed gig/fab and the streamed `night-shift` bindings; open `/default/1`.
   * 2. Click the gear; assert the absolute overlay and pressed gear; dwell.
   * 3. Go Back and assert Settings closes.
   * 4. Open the tab card's preset chooser and Manage presets; assert the
   *    chooser closes and `night-shift` opens in its editor; dwell.
   * 5. Reload and assert the same named place remains; go Back to close.
   */
  test("gear overlay, chooser to named preset, Back close, and reload persistence", async ({ page }) => {
    await stubGig(page, {
      machineDefault: "claude",
      userPresets: { "night-shift": { description: "Overnight", roles: { review: { cli: "codex" } } } },
    });
    await stubFabConfig(page, { systemPath: "/home/demo/.fab-kit/config.yaml" });
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1, agent_preset: "night-shift" }] }),
    );
    await mockStateSocket(page, {
      sessions: JSON.stringify([
        {
          name: "dev",
          agent_preset: "night-shift",
          windows: [
            {
              windowId: "@1",
              index: 0,
              name: "main",
              worktreePath: "/tmp/repo",
              activity: "active",
              isActiveWindow: true,
              activityTimestamp: 0,
              agentPreset: "night-shift",
            },
          ],
        },
      ]),
    });

    await page.goto(`/${SERVER}/1`);
    const gear = page.getByRole("button", { name: "Open settings" });
    await gear.click();
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toHaveClass(/absolute inset-0 z-30/);
    await expect(gear).toHaveAttribute("aria-pressed", "true");
    await beat(page, 1_500);

    await page.goBack();
    await expect(dialog).toHaveCount(0);

    await page.locator('[data-window-id="@1"]').hover();
    await page.getByTestId("row-flyout-agent-preset-action").click();
    await page.getByRole("button", { name: "Manage presets…" }).click();
    await expect(option(page, "night-shift")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(page.getByTestId("preset-editor")).toContainText("Editing night-shift");
    await beat(page, 1_500);

    await page.reload();
    await expect(option(page, "night-shift")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(page.getByTestId("preset-editor")).toContainText("Editing night-shift");
    await beat(page, 1_500);

    await page.goBack();
    await expect(dialog).toHaveCount(0);
  });
});
