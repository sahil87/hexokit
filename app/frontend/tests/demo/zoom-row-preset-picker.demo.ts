/**
 * Demo: the overflow menu's one-line Terminal and App zoom rows, the Settings ›
 * Appearance › Zoom group, the names-only grouped agent preset chooser, and the
 * Built-in / Custom preset list, recorded for PR evidence on desktop and mobile.
 *
 * Runs only under `just demo zoom-row-preset-picker` on the throwaway web rig,
 * once per project (desktop 1280x800, mobile 375x812). Passing `--before`
 * records the base ref through the same steps: the new controls are asserted
 * only on the changed build, the shared navigation (menu, chooser, Settings)
 * runs on both so the pair shows the same workflow.
 *
 * Shared setup: gig, fab, `/api/servers`, `/api/boards`, the terminals mux and
 * the state socket are stubbed so the recording never touches real gig or fab
 * files. The streamed tab uses the user preset `night-shift`; the gig stub
 * supplies the built-in presets and three user presets. The browser has no
 * desktop bridge, so App zoom renders its read-only browser variant here; the
 * live stepper is covered by the shell demo `app-zoom-stepper`.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";
/** A 12px label on one line is ~16px tall; a wrapped one is at least twice that. */
const ONE_LINE_MAX_PX = 20;
const option = (page: Page, name: string) =>
  page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: new RegExp(`^${name}\\b(?!-)`) });

test.describe("zoom-row-preset-picker demo", () => {
  // The mobile project keeps its 375px viewport and touch input; desktop
  // semantics match the coarse-pointer card specs.
  test.use({ isMobile: false });

  /**
   * Proves: the Terminal row fits one line beside a new App zoom row and its
   * cog opens the Zoom settings; the preset chooser lists names only in
   * groups and reaches the Agents list, which shows built-ins read-only
   * apart from custom presets.
   *
   * Steps:
   * 1. Seed gig/fab and a streamed tab on `night-shift`; open `/default/1`.
   * 2. Open More controls; step the terminal font up once; hold on the View rows.
   * 3. Click the zoom cog (base: the Font settings link) and hold on Settings›Appearance; close.
   * 4. Open the tab's preset chooser (hover its card on desktop, group card on mobile); on desktop hover a
   *    row to show the description card; hold.
   * 5. Open Settings›Agents (desktop: the `,` key; mobile: the header cog; base: gear → Agents tab).
   * 6. Select the built-in `claude`; hold on its Viewing header and Duplicate as custom button.
   */
  test("zoom rows, grouped preset chooser and built-in preset list", async ({ page }, info) => {
    const mobile = info.project.name === "mobile";
    await stubGig(page, {
      machineDefault: "night-shift",
      userPresets: {
        "night-shift": { description: "Overnight", roles: { review: { cli: "codex" } } },
        "claude-cc": { description: "the built-in default", roles: { worker: { cli: "claude" } } },
        "opus-nexus-kimi": { description: "Opus session, Kimi workers", roles: { worker: { cli: "claude" } } },
      },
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
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible({ timeout: 10_000 });
    await beat(page);

    const tap = (locator: ReturnType<Page["locator"]>) => (mobile ? locator.tap() : locator.click());
    await tap(page.getByRole("button", { name: "More controls" }));
    const menu = page.getByRole("menu", { name: "More controls" });
    await expect(menu).toBeVisible();
    const fontGroup = menu.getByRole("group", { name: "Terminal font size" });
    await expect(fontGroup).toBeVisible();
    if (!BEFORE) {
      await expect(menu.getByRole("group", { name: "App zoom" })).toBeVisible();
      for (const [group, text] of [["Terminal font size", "Terminal"], ["App zoom", "App zoom"]]) {
        const label = (await menu.getByRole("group", { name: group }).getByText(text, { exact: true }).boundingBox())!;
        expect(label.height).toBeLessThanOrEqual(ONE_LINE_MAX_PX);
      }
    }
    await beat(page, 1_500);
    await tap(fontGroup.getByRole("button", { name: "Increase terminal font" }));
    await beat(page, 1_200);

    const settings = page.getByRole("dialog", { name: "Settings" });
    await tap(menu.getByRole("button", { name: BEFORE ? "Font settings" : "Zoom settings" }));
    await expect(settings).toBeVisible();
    if (!BEFORE) await expect(settings.getByRole("region", { name: "Zoom" })).toBeVisible();
    await beat(page, 1_800);
    await tap(settings.getByRole("button", { name: "Close settings" }));
    await expect(settings).toHaveCount(0);

    const nav = page.getByRole("button", { name: "Toggle navigation" });
    const drawer = page.getByRole("dialog", { name: "Navigation" });
    const cardAction = page.getByTestId("row-flyout-agent-preset-action");
    if (mobile) {
      await nav.tap();
      await expect(drawer).toBeVisible({ timeout: 10_000 });
      const rail = drawer.locator(`[data-session-row="${SERVER}:dev"]`).getByTestId("status-rail");
      await expect(rail).toBeVisible({ timeout: 10_000 });
      const railBox = await rail.boundingBox();
      if (!railBox) throw new Error("The group's status rail has no bounds");
      await expect(async () => {
        if (!(await cardAction.isVisible())) {
          await rail.tap({ position: { x: railBox.width - 8, y: railBox.height / 2 }, timeout: 2_000 });
        }
        await expect(cardAction).toBeVisible({ timeout: 1_000 });
      }).toPass({ timeout: 8_000 });
      await cardAction.tap({ timeout: 10_000 });
    } else {
      await page.locator('[data-window-id="@1"]').hover({ timeout: 10_000 });
      await cardAction.click({ timeout: 10_000 });
    }
    const chooser = page.getByRole("radiogroup", { name: mobile ? "Agent preset for dev" : "Agent preset for main" });
    await expect(chooser).toBeVisible();
    await beat(page, 1_500);
    if (!BEFORE && !mobile) {
      await chooser.getByRole("radio", { name: /^claude-codex/ }).hover();
      await expect(page.getByRole("tooltip").filter({ hasText: "claude-codex" })).toBeVisible();
      await beat(page, 1_800);
    }

    if (BEFORE) {
      await page.keyboard.press("Escape");
      await expect(chooser).toHaveCount(0);
      if (mobile && (await drawer.isVisible())) await nav.tap();
      await page.getByRole("button", { name: "Open settings" }).click();
      await settings.getByRole("tab", { name: "Agents" }).click();
    } else if (mobile) {
      await page.getByRole("button", { name: "Manage presets", exact: true }).tap();
    } else {
      await chooser.getByRole("radio", { name: /^night-shift/ }).focus();
      await page.keyboard.press(",");
    }
    await expect(option(page, "night-shift")).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_500);

    await tap(option(page, "claude"));
    await expect(option(page, "claude")).toHaveAttribute("aria-selected", "true");
    if (!BEFORE) {
      const editor = page.getByTestId("preset-editor");
      await expect(editor).toContainText("Viewing claude");
      await expect(editor.getByRole("button", { name: "Duplicate as custom" })).toBeVisible();
    }
    await beat(page, 2_000);
  });
});
