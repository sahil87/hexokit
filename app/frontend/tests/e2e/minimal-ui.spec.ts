/**
 * A real, isolated tmux session with a long-running pane on the e2e server.
 * Each case gets a fresh browser context and desktop viewport. Only the app
 * picker registry is stubbed. The session is removed after the file finishes.
 */
import { test, expect, type Locator, type Page } from "@playwright/test";
import { READY_TIMEOUT, resolveWindow } from "./_ready";
import { TMUX_SERVER, createSession, killSession, paneIdForWindow, sessionOption, windowOption } from "./_tmux";

const session = `e2e-minimal-${Date.now()}`;
const desktop = { width: 1440, height: 860 };
const heading = (page: Page) => page.getByTestId("minimal-terminal-heading");

test.use({ viewport: desktop });
test.beforeAll(() => {
  createSession(session, { windows: [{ name: "example", command: "echo minimal-marker; sleep 900" }] });
});
test.afterAll(() => killSession(session));

async function openTerminal(page: Page) {
  const { windowId } = await resolveWindow(page, TMUX_SERVER, session, "example");
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.getByTestId("surface-tile-tty").locator(".xterm")).toBeVisible({ timeout: READY_TIMEOUT });
  return windowId;
}

async function toggle(page: Page, wasOn: boolean) {
  await page.getByRole("button", { name: "Open settings", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("tab", { name: "Appearance" }).click();
  const control = dialog.getByRole("switch", { name: "Minimal UI" });
  await expect(control).toBeChecked({ checked: wasOn });
  await expect(dialog.getByText("Less clutter. More room for your terminal.")).toBeVisible();
  await control.press("Space");
  await expect(control).toBeChecked({ checked: !wasOn });
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
}

/**
 * Proves: switching layouts preserves the running terminal and shared tmux
 * options. The viewer remembers both choices and Zen retains its exit.
 * Steps:
 * 1. Open a fresh window and record its terminal, dimensions and tmux options.
 * 2. Enable Minimal UI in Appearance. Check the merged bar and live terminal.
 * 3. Reload, enter and exit Zen, then resize to mobile and back.
 * 4. Turn the setting off, reload and check the original controls return.
 */
test("Minimal UI is opt-in, persistent and reversible", async ({ page }) => {
  // Budget for the initial connection and two independent reloads.
  test.setTimeout(3 * READY_TIMEOUT + 15_000);
  const id = await openTerminal(page);
  const status = page.getByTestId("status-bar");
  const history = page.getByRole("banner").getByRole("button", { name: /^Go (back|forward)$/ });
  await expect(history).toHaveCount(2);
  const tty = page.getByTestId("surface-tile-tty");
  await expect(status).toBeVisible();
  await expect(tty.getByTestId("pane-segment")).toBeVisible();
  const terminal = await tty.locator(".xterm").elementHandle();
  const height = await tty.evaluate(el => el.clientHeight);
  const options = () => [sessionOption(session, "status"), windowOption(id, "pane-border-status")];
  const before = options();

  await toggle(page, false);
  await expect(heading(page)).toBeVisible();
  await expect(status).toBeHidden();
  await expect(history).toHaveCount(0);
  await expect(page.getByRole("banner")).toHaveCSS("height", "40px");
  await expect(heading(page)).toHaveCSS("font-size", "13px");
  await expect(heading(page)).toHaveCSS("column-gap", "22px");
  await expect(heading(page).getByRole("button", { name: "Copy working directory path" }).locator("svg")).toHaveCSS("width", "16px");
  await expect(page.getByRole("banner").getByTestId("pane-segment")).toBeVisible();
  await expect(page.getByRole("button", { name: "Switch tab" })).toBeHidden();
  await expect(tty.getByTestId("tty-hdr-telemetry")).toBeHidden();
  await expect(page.getByTestId("compose-strip")).toBeVisible();
  await expect(page.getByRole("button", { name: "Pop out Terminal" })).toBeVisible();
  await expect.poll(() => tty.evaluate(el => el.clientHeight)).toBeGreaterThan(height);
  expect(await terminal.evaluate(el => el.isConnected)).toBe(true);
  expect(options()).toEqual(before);

  await page.reload();
  await expect(heading(page)).toBeVisible({ timeout: READY_TIMEOUT });
  await page.keyboard.press("Shift+Control+Enter");
  await page.getByTestId("status-bar-exit-zen").click();
  await expect(heading(page)).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(heading(page)).toBeHidden();
  await page.setViewportSize(desktop);
  await expect(heading(page)).toBeVisible();
  await toggle(page, true);
  await expect(status).toBeVisible();
  await expect(history).toHaveCount(2);
  await page.reload();
  await expect(tty.getByTestId("pane-segment")).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(heading(page)).toBeHidden();
  await expect(page.getByRole("button", { name: "Switch tab" })).toBeVisible();
});

/**
 * Proves: moved actions still target the live primary terminal.
 * Steps:
 * 1. Enable Minimal UI and check host details, menu rows and the active ID.
 * 2. Copy the pane ID and open terminal search from More controls.
 * 3. Expand Export with the keyboard and download a real snapshot.
 */
test("More controls keeps terminal actions available", async ({ page, context }) => {
  test.setTimeout(35_000);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const id = await openTerminal(page);
  await toggle(page, false);
  await page.getByRole("button", { name: /Host details/ }).click();
  await expect(page.getByRole("dialog", { name: "Host details" })).toBeVisible();
  await page.keyboard.press("Escape");
  const more = page.getByRole("button", { name: "More controls" });
  const menu = page.getByRole("menu", { name: "More controls" });
  await more.click();
  for (const label of ["Operator", "Layout", "Refresh page", "What's new", "Find in terminal", "Export terminal output"]) {
    await expect(menu).toContainText(label);
  }
  const paneId = paneIdForWindow(id);
  const copy = menu.getByRole("menuitem", { name: /Copy pane ID/ });
  await expect(copy).toContainText(paneId);
  await copy.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(paneId);
  await more.click();
  await menu.getByRole("menuitem", { name: "Find in terminal" }).click();
  await expect(page.getByPlaceholder("Find in terminal")).toBeFocused();
  await page.keyboard.press("Escape");
  await more.click();
  await menu.getByRole("menuitem", { name: "Export terminal output" }).press("ArrowRight");
  const download = page.waitForEvent("download");
  await menu.getByRole("menuitem", { name: /Download snapshot/ }).click();
  expect((await download).suggestedFilename()).toMatch(/\.html$/);
  await expect(menu).toBeHidden();
});

/**
 * Proves: the app chooser remains separate from More controls, and pane
 * actions stay with their tile when a second surface is added.
 * Steps:
 * 1. Supply two local app targets, then open the terminal in Minimal UI.
 * 2. Open the chooser, check both targets and dismiss it.
 * 3. Toggle the Web tile on and off and check the toolbar owns exactly one
 *    pane segment in single-tile mode and none in the split layout.
 */
test("Open in and per-tile controls survive layout changes", async ({ page }) => {
  test.setTimeout(45_000);
  await page.route("**/api/open-apps", route => route.fulfill({ json: [
    { id: "code", label: "VS Code", default: true },
    { id: "cursor", label: "Cursor" },
  ] }));
  await openTerminal(page);
  await toggle(page, false);
  const bar = page.getByRole("banner");
  const chooseApp = bar.getByRole("button", { name: "Open in… (choose app)" });
  const paneActions = bar.getByTestId("pane-segment");
  await expect(paneActions).toHaveCSS("height", "28px");
  await expect(chooseApp).toBeVisible();
  const left = (button: Locator) => button.evaluate(el => el.getBoundingClientRect().left);
  expect(await left(bar.getByRole("button", { name: "Web tile" }))).toBeLessThan(await left(paneActions));
  expect(await left(paneActions)).toBeLessThan(await left(chooseApp));
  await chooseApp.click();
  const picker = page.getByRole("menu", { name: "Open in app" });
  await expect(picker).toContainText("VS Code");
  await expect(picker).toContainText("Cursor");
  await page.keyboard.press("Escape");

  const web = bar.getByRole("button", { name: "Web tile" });
  const pane = page.getByTestId("pane-segment");
  await web.click();
  await expect(page.getByTestId("surface-tile-web")).toBeVisible();
  await expect(page.getByTestId("surface-tile-tty").getByTestId("pane-segment")).toBeVisible();
  await expect(bar.getByTestId("pane-segment")).toHaveCount(0);
  await expect(heading(page)).toBeVisible();
  await web.click();
  await expect(bar.getByTestId("pane-segment")).toBeVisible();
  await expect(pane).toHaveCount(1);
});
