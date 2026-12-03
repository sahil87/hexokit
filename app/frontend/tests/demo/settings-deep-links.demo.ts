/**
 * Demo: the Settings stage overlay and its URL deep links, recorded for PR
 * evidence on desktop and mobile.
 *
 * Runs only under `just demo settings-deep-links` on the throwaway web rig.
 * Shared setup: gig, fab, `/api/servers`, `/api/boards`, the terminals mux and
 * state socket are stubbed so the recording never touches real gig/fab files.
 * The streamed group and tab both use the user preset `night-shift`, which
 * gives either card’s preset chooser a named target for its Manage-presets footer.
 */
import { test, expect, beat } from "./_demo";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";
const option = (page: import("@playwright/test").Page, name: string) =>
  page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: new RegExp(`^${name}\\b(?!-)`) });

test.describe("settings-deep-links demo", () => {
  // The mobile project keeps its 375px viewport and touch input. Desktop
  // viewport semantics match the coarse-pointer card specs.
  test.use({ isMobile: false });

  /**
   * Proves: the gear opens a full-stage overlay, Back closes it, the preset
   * chooser deep-links to a named editor, and reload preserves that address.
   *
   * Steps:
   * 1. Seed gig/fab and the streamed `night-shift` bindings; open `/default/1`.
   * 2. Click the gear and dwell. Use Back on the overlay or Escape on the base dialog.
   * 3. Open the tab card by hovering on desktop, or the group card by tapping its status rail in mobile Navigation.
   * 4. Follow Manage presets to the editor. On base, dismiss the chooser and reach the editor via the gear and Agents tab.
   * 5. Reload and check whether Settings persists. In the overlay run, go Back to close.
   */
  test("gear overlay, chooser to named preset, Back close, and reload persistence", async ({ page }, info) => {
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

    const mobile = info.project.name === "mobile";
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible({ timeout: 10_000 });
    const gear = page.getByRole("button", { name: "Open settings" });
    if (mobile) await gear.tap();
    else await gear.click();
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible();
    if (!BEFORE) {
      await expect(dialog).toHaveClass(/absolute inset-0 z-30/);
      await expect(gear).toHaveAttribute("aria-pressed", "true");
    }
    await beat(page, 1_500);

    if (BEFORE) await page.keyboard.press("Escape");
    else await page.goBack();
    await expect(dialog).toHaveCount(0);

    const nav = page.getByRole("button", { name: "Toggle navigation" });
    const drawer = page.getByRole("dialog", { name: "Navigation" });
    const cardAction = page.getByTestId("row-flyout-agent-preset-action");
    const row = '[data-window-id="@1"]';
    if (mobile) {
      await nav.tap();
      await expect(drawer).toBeVisible({ timeout: 10_000 });
      const rail = drawer.locator(`[data-session-row="${SERVER}:dev"]`).getByTestId("status-rail");
      await expect(rail).toBeVisible({ timeout: 10_000 });
      await beat(page);
      const railBox = await rail.boundingBox();
      if (!railBox) throw new Error("The group’s status rail has no bounds");
      await expect(async () => {
        if (!await cardAction.isVisible()) {
          await rail.tap({ position: { x: railBox.width - 8, y: railBox.height / 2 }, timeout: 2_000 });
        }
        await expect(cardAction).toBeVisible({ timeout: 1_000 });
      }).toPass({ timeout: 8_000 });
      await cardAction.tap({ timeout: 10_000 });
    } else {
      await page.locator(row).hover({ timeout: 10_000 });
      await cardAction.click({ timeout: 10_000 });
    }
    const chooser = page.getByRole("radiogroup", { name: mobile ? "Agent preset for dev" : "Agent preset for main" });
    const manage = page.getByRole("button", { name: "Manage presets…" });
    if (BEFORE) {
      await expect(chooser).toBeVisible();
      await expect(manage).toHaveCount(0);
      await beat(page, 1_500);
      await page.keyboard.press("Escape");
      await expect(chooser).toHaveCount(0);
      if (mobile && await drawer.isVisible()) await nav.tap();
      await gear.click();
      await dialog.getByRole("tab", { name: "Agents" }).click();
      await option(page, "night-shift").click();
    } else {
      if (mobile) await manage.tap({ timeout: 10_000 });
      else await manage.click({ timeout: 10_000 });
    }
    await expect(option(page, "night-shift")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(page.getByTestId("preset-editor")).toContainText("Editing night-shift");
    await beat(page, 1_500);

    await page.reload();
    if (BEFORE) {
      await expect(gear).toBeVisible();
      await expect(dialog).toHaveCount(0);
      await beat(page, 1_500);
      return;
    }
    await expect(option(page, "night-shift")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(page.getByTestId("preset-editor")).toContainText("Editing night-shift");
    await beat(page, 1_500);

    await page.goBack();
    await expect(dialog).toHaveCount(0);
  });
});
