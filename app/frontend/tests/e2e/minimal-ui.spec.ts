/**
 * A real, isolated tmux session with a long-running pane on the e2e server.
 * Each case gets a fresh browser context and desktop viewport. Only the app
 * picker registry is stubbed. The session is removed after the file finishes.
 */
import { test, expect, type Locator, type Page } from "@playwright/test";
import { openPalette, READY_TIMEOUT, resolveWindow } from "./_ready";
import { TMUX_SERVER, createSession, killSession, paneIdForWindow, sendKeysToPane, sessionOption, setSessionOption, windowOption } from "./_tmux";

const session = `e2e-minimal-${Date.now()}`;
const desktop = { width: 1440, height: 860 };
const heading = (page: Page) => page.getByTestId("minimal-terminal-heading");

test.use({ viewport: desktop });
test.beforeAll(() => {
  createSession(session, { windows: [{ name: "example", command: "echo minimal-marker; sleep 900" }] });
});
test.afterAll(() => killSession(session));

async function openTerminal(page: Page, target = session) {
  const { windowId } = await resolveWindow(page, TMUX_SERVER, target, "example");
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.getByTestId("surface-tile-tty").locator(".xterm")).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(heading(page)).toBeVisible({ timeout: READY_TIMEOUT });
  return windowId;
}

/**
 * Proves: desktop terminals always use the agent tab, including after a
 * reload with the former preference disabled. Zen and mobile keep their UI.
 * Steps:
 * 1. Load a live terminal and inspect both rows and the terminal controls.
 * 2. Open Appearance and the command palette, then reload.
 * 3. Enter and exit Zen, resize to mobile and back, and check tmux options.
 */
test("desktop terminal layout needs no setting or palette command", async ({ page }) => {
  test.setTimeout(3 * READY_TIMEOUT + 15_000);
  await page.addInitScript(() => localStorage.setItem("hexokit-minimal-ui", "false"));
  const id = await openTerminal(page);
  const status = page.getByTestId("status-bar");
  const history = page.getByRole("banner").getByRole("button", { name: /^Go (back|forward)$/ });
  const tty = page.getByTestId("surface-tile-tty");
  const options = () => [sessionOption(session, "status"), windowOption(id, "pane-border-status")];
  const before = options();
  await expect(page.getByTestId("browser-host-strip")).toHaveCSS("height", "28px");
  await expect(heading(page)).toBeVisible();
  await expect(status).toBeHidden();
  await expect(history).toHaveCount(0);
  await expect(page.locator("header")).toHaveCSS("height", "40px");
  await expect(heading(page)).toHaveCSS("font-size", "13px");
  await expect(heading(page)).toHaveCSS("column-gap", "22px");
  await expect(heading(page).getByRole("button", { name: "Copy working directory path" }).locator("svg")).toHaveCSS("width", "16px");
  await expect(page.getByRole("banner").getByTestId("pane-segment")).toBeVisible();
  await expect(page.getByRole("button", { name: "Switch tab" })).toBeHidden();
  await expect(tty.getByTestId("tty-hdr-telemetry")).toBeHidden();
  await expect(page.getByTestId("compose-strip")).toBeVisible();
  await expect(page.getByRole("button", { name: "Pop out Terminal" })).toBeVisible();
  await page.getByRole("button", { name: "Open settings", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("tab", { name: "Appearance" }).click();
  await expect(dialog.getByRole("switch", { name: "Minimal UI" })).toHaveCount(0);
  await page.keyboard.press("Escape");
  const input = await openPalette(page);
  await input.fill("minimal ui");
  await expect(page.getByRole("option", { name: /Minimal UI/ })).toHaveCount(0);
  await page.keyboard.press("Escape");
  await page.reload();
  await expect(heading(page)).toBeVisible({ timeout: READY_TIMEOUT });
  await expect.poll(() => bottomRows(page, id)).toMatchObject([{}, { visible: false }]);
  await page.keyboard.press("Shift+Control+Enter");
  await page.getByTestId("status-bar-exit-zen").click();
  await expect(heading(page)).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(heading(page)).toBeHidden();
  await page.setViewportSize(desktop);
  await expect(heading(page)).toBeVisible();
  expect(options()).toEqual(before);
});

// Read the live xterm buffer and hit-test the screen. The tmux row still
// exists in the PTY but must be entirely outside the visible terminal.
async function bottomRows(page: Page, id: string) {
  return page.evaluate(windowId => {
    const term = window.__rkTerminals?.[windowId];
    const screen = term?.element?.querySelector(".xterm-screen");
    if (!term || !screen) return [];
    const { x, y, height } = screen.getBoundingClientRect();
    const rowHeight = height / term.rows;
    const buffer = term.buffer.active;
    return [term.rows - 2, term.rows - 1].map(row => ({
      text: buffer.getLine(buffer.viewportY + row)?.translateToString(true) ?? "",
      visible: screen.contains(document.elementFromPoint(x + 10, y + row * rowHeight + 1)),
    }));
  }, id);
}

/**
 * Proves: the viewer hides only the tmux status row while the sidebar
 * supplies navigation. The last line of shell output stays available.
 * Steps:
 * 1. Open the terminal on a session with a known status setting.
 * 2. Print on the last shell line and check its text and visibility.
 * 3. Open and dismiss the tmux prompt, then toggle the sidebar.
 */
for (const status of ["on", "off"]) {
  test(`The terminal respects tmux status ${status} and keeps the last shell line`, async ({ page }) => {
    test.setTimeout(35_000);
    const target = `${session}-${status}`;
    createSession(target, { windows: [{ name: "example", command:
      "stty -echo; while read -r msg; do printf '\\033[999;1H%s' \"$msg\"; done" }] });
    try {
      setSessionOption(target, "status", status);
      const id = await openTerminal(page, target);
      const rows = () => bottomRows(page, id);
      const lastLine = { text: "last-line", visible: true };
      if (status === "on") {
        await expect.poll(rows).toMatchObject([{}, { text: expect.stringMatching(/example.*\d\d:\d\d/), visible: false }]);
      }
      sendKeysToPane(paneIdForWindow(id), ["last-line", "Enter"]);
      await expect.poll(rows).toMatchObject(status === "on" ? [lastLine, { visible: false }] : [{}, lastLine]);
      if (status === "on") {
        // Send the managed tmux prefix (C-s) directly to the live terminal.
        const input = (keys: string) => page.evaluate(({ id, keys }) => {
          window.__rkTerminals![id].input(keys);
        }, { id, keys });
        await input("\x13:check-prompt");
        await expect.poll(rows).toMatchObject([{}, { text: ":check-prompt", visible: true }]);
        await input("\x1b");
        await expect.poll(rows).toMatchObject([lastLine, { visible: false }]);
      }
      const navigation = page.getByRole("button", { name: "Toggle navigation" });
      await navigation.click();
      await expect.poll(rows).toMatchObject([{}, { visible: true }]);
      await navigation.click();
      await expect.poll(rows).toMatchObject([{}, { visible: status === "off" }]);
      expect(sessionOption(target, "status")).toBe(status);
    } finally {
      killSession(target);
    }
  });
}

/**
 * Proves: moved actions still target the live primary terminal.
 * Steps:
 * 1. Open the terminal and check host details, menu rows and the active ID.
 * 2. Copy the pane ID and open terminal search from More controls.
 * 3. Expand Export with the keyboard and download a real snapshot.
 */
test("More controls keeps terminal actions available", async ({ page, context }) => {
  test.setTimeout(35_000);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const id = await openTerminal(page);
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
 * 1. Supply two local app targets, then open the terminal.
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
  const bar = page.getByRole("banner");
  const strip = page.getByTestId("browser-host-strip");
  const chooseApp = strip.getByRole("button", { name: "Open in… (choose app)" });
  const paneActions = bar.getByTestId("pane-segment");
  await expect(paneActions).toHaveCSS("height", "28px");
  await expect(chooseApp).toBeVisible();
  const bounds = (button: Locator) => button.evaluate(el => el.getBoundingClientRect().toJSON());
  const webBounds = await bounds(strip.getByRole("button", { name: "Web tile" }));
  expect(webBounds.right).toBeLessThan((await bounds(chooseApp)).left);
  expect(webBounds.bottom).toBeLessThanOrEqual((await bounds(paneActions)).top);
  await chooseApp.click();
  const picker = page.getByRole("menu", { name: "Open in app" });
  await expect(picker).toContainText("VS Code");
  await expect(picker).toContainText("Cursor");
  await page.keyboard.press("Escape");

  const web = strip.getByRole("button", { name: "Web tile" });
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
