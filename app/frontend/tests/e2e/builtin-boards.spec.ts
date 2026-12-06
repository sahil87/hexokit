/**
 * Uses the real daemon, state socket and relay on the isolated Playwright rig.
 * Each test seeds its own detached group and restores its workspace color on
 * teardown. Both desktop and phone viewports drive the same Boards sidebar.
 */
import { expect, test } from "@playwright/test";
import type { SettingsEntry } from "../../src/api/client";
import { gotoServerReady, openPalette, READY_TIMEOUT } from "./_ready";
import { createSession, killSession, listWindows, setWindowOption, TMUX_SERVER } from "./_tmux";

const ROLE_OPTION = "@rk_win_role";
const GROUP = "e2e-role-boards";
const CONDUCTOR = "board-conductor";
const OPERATOR = "board-operator";

test.beforeEach(() => {
  createSession(GROUP, { windows: [CONDUCTOR, OPERATOR] });
});

test.afterEach(() => {
  killSession(GROUP);
});

for (const mobile of [false, true]) {
  /**
   * Proves: the built-in boards lead the sidebar and update as roles change.
   * Role panes omit pin controls, and the pin API refuses the reserved name.
   * Steps:
   * 1. Open the workspace and inspect the first two board rows.
   * 2. Open Conductors and verify its empty-board help.
   * 3. Stamp the Conductor window and check its pane and header.
   * 4. Clear the role and verify the help returns on the same page.
   * 5. Attempt to pin the window to Operators through the daemon.
   */
  test(`${mobile ? "mobile" : "desktop"} role boards reflect live tmux roles`, async ({ page }) => {
    const conductor = listWindows(GROUP).find((window) => window.name === CONDUCTOR)!;
    if (mobile) {
      await page.setViewportSize({ width: 390, height: 844 });
      await page.goto(`/${TMUX_SERVER}`);
      await page.getByRole("button", { name: "Toggle navigation" }).click();
    } else {
      await gotoServerReady(page, TMUX_SERVER, GROUP);
    }
    const sidebar = page.getByRole("navigation", { name: "Groups" });
    const conductorsName = /^Conductors, \d+ members?$/;
    const conductors = sidebar.getByRole("button", { name: conductorsName });
    const rows = sidebar.getByRole("list")
      .filter({ has: page.getByRole("button", { name: conductorsName }) })
      .getByRole("listitem");
    await expect(rows.nth(0)).toHaveText(/^Conductors/);
    await expect(rows.nth(1)).toHaveText(/^Operators/);
    expect(await conductors.getAttribute("draggable")).toBeNull();
    await conductors.click();
    await expect(page).toHaveURL("/board/conductors");
    const help = page.locator("code").filter({ hasText: /^rk conductor$/ });
    await expect(help).toBeVisible({ timeout: READY_TIMEOUT });

    setWindowOption(conductor.windowId, ROLE_OPTION, "conductor");
    const pane = page.getByRole("group", { name: `board pane ${CONDUCTOR}` });
    await expect(pane).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(pane.getByTestId("board-header")).toContainText(TMUX_SERVER);
    await expect(pane.getByRole("button", { name: /unpin/i })).toHaveCount(0);
    expect(await pane.getByTestId("board-header").getAttribute("draggable")).toBeNull();

    setWindowOption(conductor.windowId, ROLE_OPTION, "");
    await expect(pane).toHaveCount(0, { timeout: READY_TIMEOUT });
    await expect(help).toBeVisible({ timeout: READY_TIMEOUT });

    const response = await page.request.post("/api/boards/operators/pin", {
      data: { server: TMUX_SERVER, windowId: conductor.windowId },
    });
    expect(response.status()).toBe(400);
    expect(await response.json()).toMatchObject({ error: expect.stringContaining("built-in board filled by role") });
  });
}

/**
 * Proves: the idle workspace border comes from stored color, green takes
 * precedence on focus, and the role pane's Kill confirmation focuses Cancel.
 * Steps:
 * 1. Stamp two operator windows and set the rig workspace color.
 * 2. Open Operators, change the workspace color from the sidebar, and focus the second pane.
 * 3. Open Kill through the palette and check the safe default action.
 * 4. Clear the rig's workspace color.
 */
test("idle board panes use workspace color and role-pane Kill focuses Cancel", async ({ page }) => {
  const windows = listWindows(GROUP);
  for (const window of windows) setWindowOption(window.windowId, ROLE_OPTION, "operator");

  const setColor = (color: string | null) => page.request.post("/api/settings", {
    data: { server_colors: { [TMUX_SERVER]: color } },
  });
  const { settings }: { settings: SettingsEntry[] } = await (await page.request.get("/api/settings")).json();
  const colors = settings.find(({ key }) => key === "server_colors")?.value;
  const previous = colors && typeof colors === "object"
    ? Object.entries(colors).find(([name]) => name === TMUX_SERVER)?.[1]
    : null;
  try {
    expect((await setColor("4")).ok()).toBe(true);
    await page.goto("/board/operators");
    const pane = page.getByRole("group", { name: `board pane ${OPERATOR}` });
    await expect(pane).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(pane).toHaveAttribute("style", /border-color:/);
    const originalBorder = await pane.evaluate((el) => getComputedStyle(el).borderTopColor);

    const workspace = page.getByRole("listbox", { name: "Workspaces" })
      .getByRole("option", { name: new RegExp(TMUX_SERVER) });
    await workspace.hover();
    await page.getByTestId("row-flyout-color-action").click();
    const colorPost = page.waitForResponse((response) =>
      new URL(response.url()).pathname === "/api/settings" && response.request().method() === "POST",
    );
    await page.getByRole("listbox", { name: "Color picker" })
      .getByRole("option", { name: "Color red", exact: true }).click();
    expect((await colorPost).ok()).toBe(true);
    await expect.poll(() => pane.evaluate((el) => getComputedStyle(el).borderTopColor))
      .not.toBe(originalBorder);

    await pane.getByTestId("board-header").click();
    await expect(pane).toHaveClass(/border-accent-green/);
    await expect(pane).not.toHaveAttribute("style", /border-color:/);

    const palette = await openPalette(page);
    await palette.fill("Board: Kill Focused Pane");
    await page.getByRole("option", { name: "Board: Kill Focused Pane" }).click();
    const dialog = page.getByRole("dialog", { name: `Kill ${OPERATOR}?` });
    await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
    await expect(dialog.getByRole("button", { name: "Unpin instead" })).toHaveCount(0);
  } finally {
    await setColor(typeof previous === "string" ? previous : null);
  }
});
