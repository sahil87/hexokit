/**
 * Desktop and 375 px mobile before/after walkthrough. Gig and fab data, the
 * terminal socket and the session list are stubbed. No real preset is edited.
 */
import type { Page } from "@playwright/test";
import { beat, expect, test } from "./_demo";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const BEFORE = process.env.DEMO_VARIANT === "before";
const SERVER = "default";

async function seedPresets(page: Page) {
  await stubGig(page, {
    machineDefault: "night-shift",
    userPresets: {
      "night-shift": { description: "Quieter defaults for overnight work", roles: { review: { cli: "codex" } } },
    },
  });
  await stubFabConfig(page);
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/servers", (route) => route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }));
  await mockStateSocket(page, {
    sessions: JSON.stringify([{
      name: "dev",
      agent_preset: "night-shift",
      windows: [{ windowId: "@1", index: 0, name: "main", worktreePath: "/tmp/repo", activity: "active", isActiveWindow: true }],
    }]),
  });
}

async function openPresetChooser(page: Page, mobile: boolean) {
  const action = page.getByTestId("row-flyout-agent-preset-action");
  if (mobile) {
    const navigation = page.getByRole("dialog", { name: "Navigation" });
    await page.getByRole("button", { name: "Toggle navigation" }).click();
    const rail = navigation.locator(`[data-session-row="${SERVER}:dev"]`).getByTestId("status-rail");
    const box = await rail.boundingBox();
    if (!box) throw new Error("Missing group status rail");
    await expect(async () => {
      if (!(await action.isVisible())) await rail.tap({ position: { x: box.width - 8, y: box.height / 2 } });
      await expect(action).toBeVisible({ timeout: 1_000 });
    }).toPass({ timeout: 8_000 });
    await action.tap();
  } else {
    await page.locator('[data-window-id="@1"]').hover();
    await action.click();
  }
  return page.getByRole("radiogroup", { name: mobile ? "Agent preset for dev" : "Agent preset for main" });
}

test.use({ isMobile: false });

/**
 * Proves: the menu and Settings expose both zoom scopes, and the compact
 * grouping and pinned management controls make presets easier to browse.
 *
 * Steps:
 * 1. Open More controls, increase the terminal font and open its Settings link.
 * 2. Show the Appearance controls and return to the terminal.
 * 3. Open the preset chooser from a tab card or the mobile group card.
 * 4. Show the description on focus and open Agents from the chooser.
 * 5. Select a built-in preset and show the read-only editor and duplicate form.
 */
test("Zoom controls and grouped preset management", async ({ page }, info) => {
  await seedPresets(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible();
  const menu = page.getByRole("menu", { name: "More controls" });
  const settings = page.getByRole("dialog", { name: "Settings" });
  await page.getByRole("button", { name: "More controls" }).click();
  await beat(page);
  await menu.getByRole("button", { name: "Increase terminal font" }).click();
  await menu.getByRole("button", { name: BEFORE ? "Font settings" : "Zoom settings" }).click();
  await expect(settings).toBeVisible();
  if (!BEFORE) await expect(settings.getByText("Your browser controls this")).toBeVisible();
  await beat(page);
  await settings.getByRole("button", { name: "Close settings" }).click();

  const chooser = await openPresetChooser(page, info.project.name === "mobile");
  await expect(chooser).toBeVisible();
  await beat(page);
  if (!BEFORE) {
    await chooser.getByRole("radio", { name: "claude", exact: true }).focus();
    await page.keyboard.press("ArrowDown");
    await expect(page.getByTestId("preset-description-card")).toBeVisible();
    await beat(page);
  }
  await page.getByRole("button", { name: "Manage presets…", exact: true }).click();
  const list = settings.getByRole("listbox", { name: "Presets" });
  await expect(list).toBeVisible();
  await beat(page);
  await list.getByRole("option", { name: /^claude\b(?!-)/ }).click();
  const editor = settings.getByTestId("preset-editor");
  await expect(editor).toContainText(BEFORE ? "Editing claude" : "Viewing claude");
  await beat(page);
  await editor.getByRole("button", { name: BEFORE ? "Duplicate" : "Duplicate as custom", exact: true }).click();
  await expect(editor.getByRole("group", { name: "Duplicate claude" })).toBeVisible();
  await beat(page);
});
