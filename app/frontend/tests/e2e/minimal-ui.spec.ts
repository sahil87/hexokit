/**
 * A real, isolated tmux session with a long-running pane on the e2e server.
 * Each case gets a fresh browser context and desktop viewport. Only the app
 * picker registry is stubbed. The session is removed after the file finishes.
 */
import { test, expect, type Locator, type Page } from "@playwright/test";
import { openPalette, READY_TIMEOUT, resolveWindow } from "./_ready";
import { mockStateSocket } from "./_state-socket-mock";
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
 * Proves: desktop terminals always use the two-row chrome (32px Row 1 + 36px Row 2)
 * including after a reload with the former preference disabled. Zen and mobile keep their UI.
 * Steps:
 * 1. Load a live terminal and inspect Row 1 (32px, history arrows, + Tab, Open, ⋮) and Row 2 (36px).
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
  await expect(page.getByTestId("browser-host-strip")).toHaveCSS("height", "32px");
  await expect(heading(page)).toBeVisible();
  await expect(status).toBeHidden();
  await expect(history).toHaveCount(2);
  await expect(page.locator("header")).toHaveCSS("height", "36px");
  await expect(page.locator("header")).toHaveCSS("border-bottom-width", "0px");
  await expect(page.getByTestId("sidebar-head")).toHaveCSS("border-right-width", "0px");
  await expect(heading(page)).toHaveCSS("font-size", "13px");
  await expect(heading(page)).toHaveCSS("column-gap", "14px");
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
        await input("\x13:");
        await expect.poll(rows).toMatchObject([{}, { text: expect.stringMatching(/^:\s*$/), visible: true }]);
        await input("check-prompt");
        await expect.poll(rows).toMatchObject([{}, { text: expect.stringMatching(/^:check-prompt\s*$/), visible: true }]);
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
 * Proves: Row 1 promotes Refresh immediately left of `⋮`, Row 1 `⋮` omits
 * per-pane TTY tools, TAB duplicates, and Expand status bar, and the TTY
 * surface's `▾` overflow menu (`More terminal actions`) owns Copy pane ID,
 * Find in terminal, and Export terminal output against the live primary terminal.
 * Steps:
 * 1. Open the terminal and verify single-line Host details pill + popover metadata.
 * 2. Assert Row 1 `Refresh page` is in-bar directly left of `More controls` (`⋮`),
 *    and `More controls` keeps VIEW/APP rows while omitting TTY tools, TAB duplicates,
 *    and `Expand status bar`.
 * 3. Open `More terminal actions` (`▾`) on the TTY bar, copy the active pane ID,
 *    open terminal Find, and expand Export to download a real `.html` snapshot.
 */
test("More controls is slimmed and TTY ▾ keeps terminal actions available", async ({ page, context }) => {
  test.setTimeout(35_000);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const id = await openTerminal(page);
  await page.getByRole("button", { name: /Host details/ }).click();
  const hostDialog = page.getByRole("dialog", { name: "Host details" });
  await expect(hostDialog).toBeVisible();
  await expect(hostDialog.getByTestId("host-details-meta")).toBeVisible();
  await page.keyboard.press("Escape");

  const strip = page.getByTestId("browser-host-strip");
  const refresh = strip.getByRole("button", { name: "Refresh page" });
  const more = strip.getByRole("button", { name: "More controls" });
  await expect(refresh).toBeVisible();
  const refreshBox = (await refresh.boundingBox())!;
  const moreBox = (await more.boundingBox())!;
  expect(refreshBox.x).toBeLessThan(moreBox.x);

  const menu = page.getByRole("menu", { name: "More controls" });
  await more.click();
  for (const label of ["Fixed width", "Operator", "What's new"]) {
    await expect(menu).toContainText(label);
  }
  for (const omitted of [
    "Expand status bar",
    "Find in terminal",
    "Export terminal output",
    "Copy pane ID",
    "Split horizontal",
    "Rename tab",
    "Copy tab link",
    "Close pane",
    "Layout",
  ]) {
    await expect(menu).not.toContainText(omitted);
  }
  await page.keyboard.press("Escape");

  const ttyMore = page.getByRole("button", { name: "More terminal actions" });
  const ttyMenu = page.getByRole("menu", { name: "More terminal actions" });
  await ttyMore.click();
  const paneId = paneIdForWindow(id);
  const copy = ttyMenu.getByRole("menuitem", { name: /Copy pane ID/ });
  await expect(copy).toContainText(paneId);
  await copy.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(paneId);

  await ttyMore.click();
  await ttyMenu.getByRole("menuitem", { name: "Find in terminal" }).click();
  await expect(page.getByPlaceholder("Find in terminal")).toBeFocused();
  await page.keyboard.press("Escape");

  await ttyMore.click();
  await ttyMenu.getByRole("menuitem", { name: "Export terminal output" }).click();
  const download = page.waitForEvent("download");
  await ttyMenu.getByRole("menuitem", { name: /Download snapshot/ }).click();
  expect((await download).suggestedFilename()).toMatch(/\.html$/);
  await expect(ttyMenu).toBeHidden();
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
  await expect(paneActions).toHaveCSS("height", "24px");
  await expect(bar.getByTestId("top-bar-copy-link")).toHaveCSS("height", "24px");
  await expect(bar.getByRole("button", { name: "More terminal actions" })).toHaveCSS("height", "24px");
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
  // 2A multi-surface delegation: Row 2 drops model/usage telemetry and surfaces LayoutChip.
  await expect(heading(page).locator(".rk-terminal-model")).toHaveCount(0);
  await expect(page.getByTestId("row2-split-layout-chip")).toBeVisible();
  await web.click();
  await expect(bar.getByTestId("pane-segment")).toBeVisible();
  await expect(page.getByTestId("row2-split-layout-chip")).toHaveCount(0);
  await expect(pane).toHaveCount(1);
});

/**
 * Proves: Row 1 remains anchored across terminal, workspace, board, and host
 * routes with identical left-to-right control order, `[⬡]` appears when the
 * sidebar closes, and expanding/collapsing StatusBar via `›`/`‹` keeps
 * `SectionRail` pixel-locked (`ΔY = 0px`, `ΔX = 0px`) with zero left-panel
 * height shift.
 * Steps:
 * 1. Load a terminal route; verify Row 1 controls, Refresh button, and `⋮` trigger.
 * 2. Measure `SectionRail`'s bounding box collapsed, click `›` to expand StatusBar,
 *    assert zero vertical or horizontal shift (`|ΔY| <= 1`, `|ΔX| <= 1`), and verify
 *    persistence across reload.
 * 3. Collapse the sidebar to verify left-aligned `‹` on StatusBar and `Gear → Refresh → ⋮`
 *    order in Row 1, collapse StatusBar, then verify Workspace, Board, and Host `/`
 *    Row 1 portals (`[+ Group]` / `[+ Workspace]` and no sidebar toggle on `/`).
 */
test("Row 1 stays persistent across routes and StatusBar expands/collapses via › and ‹ with zero rail shift", async ({ page }) => {
  test.setTimeout(45_000);
  await openTerminal(page);
  const strip = page.getByTestId("browser-host-strip");
  await expect(strip.getByRole("button", { name: "Toggle navigation" })).toBeVisible();
  await expect(strip.getByRole("button", { name: "Go back" })).toBeVisible();
  await expect(strip.getByRole("button", { name: "Go forward" })).toBeVisible();
  await expect(strip.getByTestId("new-split-primary")).toHaveText("+ Tab");
  await expect(strip.getByRole("button", { name: "Refresh page" })).toBeVisible();
  await expect(strip.getByRole("button", { name: "More controls" }).locator('[data-icon="more-vertical"]')).toBeVisible();

  await expect(page.getByTestId("status-bar")).toHaveCount(0);
  const railBefore = (await page.getByTestId("section-rail").boundingBox())!;
  await page.getByRole("button", { name: "Expand status bar" }).click();
  await expect(page.getByTestId("status-bar")).toBeVisible();
  const railAfter = (await page.getByTestId("section-rail").boundingBox())!;
  expect(Math.abs(railAfter.y - railBefore.y)).toBeLessThanOrEqual(1);
  expect(Math.abs(railAfter.x - railBefore.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(railAfter.width - railBefore.width)).toBeLessThanOrEqual(1);

  await page.reload();
  await expect(page.getByTestId("status-bar")).toBeVisible({ timeout: READY_TIMEOUT });

  // Collapse sidebar while StatusBar is expanded -> left-aligned ‹ on StatusBar and Gear → Refresh → ⋮.
  await strip.getByRole("button", { name: "Toggle navigation" }).click();
  await expect(page.locator("header").getByRole("link", { name: "HexoKit home" })).toBeVisible();
  const gearBox = (await strip.getByRole("button", { name: "Open settings" }).boundingBox())!;
  const refreshBox = (await strip.getByRole("button", { name: "Refresh page" }).boundingBox())!;
  const moreBox = (await strip.getByRole("button", { name: "More controls" }).boundingBox())!;
  expect(gearBox.x).toBeLessThan(refreshBox.x);
  expect(refreshBox.x).toBeLessThan(moreBox.x);

  const collapsedControls = page.getByTestId("status-bar-collapsed-controls");
  await expect(collapsedControls).toBeVisible();
  await collapsedControls.getByRole("button", { name: "Collapse status bar" }).click();
  await expect(page.getByTestId("status-bar")).toHaveCount(0);

  // Reopen sidebar and verify Expand/Collapse round-trip via rail › / ‹.
  await strip.getByRole("button", { name: "Toggle navigation" }).click();
  await page.getByRole("button", { name: "Expand status bar" }).click();
  await expect(page.getByTestId("status-bar")).toBeVisible();
  await page.getByRole("button", { name: "Collapse status bar" }).click();
  await expect(page.getByTestId("status-bar")).toHaveCount(0);

  // Workspace, Board, and Host / routes all keep Row 1 at 32px.
  await page.goto(`/${TMUX_SERVER}`);
  await expect(strip).toHaveCSS("height", "32px");
  await expect(strip.getByTestId("new-split-primary")).toHaveText("+ Group");
  await expect(page.locator("header")).toHaveCSS("height", "36px");

  await page.goto("/board/operators");
  await expect(strip).toHaveCSS("height", "32px");
  await expect(strip.getByTestId("new-split-primary")).toHaveText("+ Tab");
  await expect(page.locator("header")).toHaveCSS("height", "36px");

  await page.goto("/");
  await expect(strip).toHaveCSS("height", "32px");
  await expect(strip.getByRole("button", { name: "Toggle navigation" })).toHaveCount(0);
  await expect(strip.getByTestId("new-split-primary")).toHaveText("+ Workspace");
  await expect(page.locator("header")).toHaveCSS("height", "36px");
});

/**
 * Proves: clicking the tab name enters inline rename without shifting the
 * pinned StatusDot or tab name text horizontally, and clicking both the
 * `[CLI · model]` chip and the live usage pill opens Agent details.
 * Steps:
 * 1. Mock `/api/sessions` with an active pane carrying provider, model, and usage.
 * 2. Open the terminal and record bounding boxes of `minimal-terminal-status-dot`
 *    and the `Rename tab` button.
 * 3. Click `Rename tab`, assert the status dot and input x-positions match within 1px,
 *    then press Escape.
 * 4. Click `[CLI · model]` chip and `Agent usage details`, asserting the Agent details
 *    dialog opens from both triggers.
 */
test("Agent Bar keeps StatusDot pinned during inline rename and opens Agent details from chip and usage", async ({ page }) => {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: "default", sessionCount: 1 }]),
    }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "work",
        windows: [
          {
            windowId: "@9",
            index: 0,
            name: "review-ashish-ui-pr",
            worktreePath: "/tmp/hexokit",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
            agentProvider: "pi",
            agentState: "active",
            contextUsage: {
              usedTokens: 110_000,
              capacityTokens: 1_000_000,
              percent: 11,
              tps: 68,
              model: "claude-opus-4-6",
              effort: "high",
              observedAt: "2026-12-15T00:00:00Z",
            },
            panes: [
              {
                paneId: "%9",
                paneIndex: 0,
                cwd: "/tmp/hexokit",
                command: "pi",
                agentProvider: "pi",
                isActive: true,
              },
            ],
          },
        ],
      },
    ]),
  });

  await page.goto("/default/%409");
  await expect(heading(page)).toBeVisible({ timeout: READY_TIMEOUT });
  const dot = heading(page).getByTestId("minimal-terminal-status-dot");
  const renameBtn = heading(page).getByRole("button", { name: "Rename tab review-ashish-ui-pr" });
  await expect(renameBtn).toBeVisible();
  const dotBefore = (await dot.boundingBox())!;
  const btnBefore = (await renameBtn.boundingBox())!;

  await renameBtn.click();
  const input = heading(page).getByRole("textbox", { name: "Tab name" });
  await expect(input).toBeVisible();
  const dotAfter = (await dot.boundingBox())!;
  const inputBox = (await input.boundingBox())!;
  expect(Math.abs(dotAfter.x - dotBefore.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(inputBox.x - btnBefore.x)).toBeLessThanOrEqual(1);
  await page.keyboard.press("Escape");

  await heading(page).getByRole("button", { name: "Agent details: Pi" }).click();
  const dialog = page.getByRole("dialog", { name: "Agent details" });
  await expect(dialog).toContainText("opus-4-6");
  await expect(dialog).toContainText("68 tok/s");
  await page.keyboard.press("Escape");

  await heading(page).getByRole("button", { name: "Agent usage details: Pi" }).click();
  await expect(page.getByRole("dialog", { name: "Agent details" })).toContainText("11%");
});

/**
 * Proves: Row 1 right-cluster controls (including UpdateChip + dismiss `×`)
 * and Row 2 right-side controls (PaneSegment + CopyLink + PopOut + TTY `▾`)
 * all sit on a uniform 24px height axis, while Settings buttons, toggles, and
 * zoom steppers sit on a uniform 28px height axis (with `⋮` menu steppers
 * unaffected at 28px).
 * Steps:
 * 1. Mock a live `updateAvailable` payload so `UpdateChip` mounts in Row 1 alongside
 *    `+ Tab`, surface toggles, `Open`, `Refresh`, and `More controls`.
 * 2. Assert every Row 1 right-cluster control (including `UpdateChip` and its dismiss `×`)
 *    and every Row 2 right-side control (`PaneSegment`, `CopyLink`, `PopOut`, `▾`)
 *    renders at 24px height (±1px).
 * 3. Open `More controls` (`⋮`) and assert its `Terminal font` stepper button stays 28px.
 * 4. Open Settings → Appearance and Settings → Hosts and assert Theme mode toggles,
 *    Status badge toggles, Zoom steppers + Reset, and `+ Add host` all render at 28px (±1px).
 */
test("Row 1 & Row 2 controls render uniformly at 24px and Settings controls render uniformly at 28px", async ({ page }) => {
  test.setTimeout(35_000);
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/servers", (route) =>
    route.fulfill({ json: [{ name: "default", sessionCount: 1 }] }),
  );
  await page.route("**/api/open-apps", (route) =>
    route.fulfill({ json: [{ id: "code", label: "VS Code", default: true }] }),
  );
  await mockStateSocket(page, {
    version: { version: "3.41.4", boot: "e2e", brew: true },
    updateAvailable: {
      tools: [{ tool: "run-kit", current: "3.41.4", latest: "3.42.0" }],
      key: "run-kit:3.42.0",
      current: "3.41.4",
      latest: "3.42.0",
    },
    sessions: JSON.stringify([
      {
        name: "work",
        windows: [
          {
            windowId: "@9",
            index: 0,
            name: "uniform-height",
            worktreePath: "/tmp/hexokit",
            activity: "idle",
            isActiveWindow: true,
            activityTimestamp: 0,
            webTabs: ["https://example.com"],
            webActive: 0,
            panes: [{ paneId: "%9", paneIndex: 0, cwd: "/tmp/hexokit", command: "zsh", isActive: true }],
          },
        ],
      },
    ]),
  });

  await page.goto("/default/%409");
  const strip = page.getByTestId("browser-host-strip");
  const bar = page.getByRole("banner");
  const updateBtn = strip.getByRole("button", { name: /^Update HexoKit:/ });
  await expect(updateBtn).toBeVisible({ timeout: READY_TIMEOUT });

  const expectHeight = async (loc: Locator, target: number) => {
    const box = (await loc.boundingBox())!;
    expect(box).not.toBeNull();
    expect(Math.abs(box.height - target)).toBeLessThanOrEqual(1);
  };

  // Row 1 controls — all 24px (including UpdateChip and its dismiss ×)
  await expectHeight(strip.getByTestId("new-split"), 24);
  await expectHeight(strip.getByTestId("surface-toggles").locator("> span").first(), 24);
  await expectHeight(strip.getByRole("button", { name: /Open in/ }).first().locator(".."), 24);
  await expectHeight(updateBtn, 24);
  await expectHeight(strip.getByRole("button", { name: "Dismiss update notice" }), 24);
  await expectHeight(strip.getByRole("button", { name: "Refresh page" }), 24);
  await expectHeight(strip.getByRole("button", { name: "More controls" }), 24);

  // Row 2 right controls — all 24px
  await expectHeight(bar.getByTestId("pane-segment"), 24);
  await expectHeight(bar.getByTestId("top-bar-copy-link"), 24);
  await expectHeight(bar.getByRole("button", { name: "Pop out Terminal" }), 24);
  await expectHeight(bar.getByRole("button", { name: "More terminal actions" }), 24);

  // Overflow menu steppers remain 28px (unaffected by Row 1's 24px rule)
  await strip.getByRole("button", { name: "More controls" }).click();
  await expectHeight(page.getByRole("menu", { name: "More controls" }).getByRole("button", { name: "Increase terminal font" }), 28);
  await page.keyboard.press("Escape");

  // Settings — Appearance toggles, Zoom steppers + Reset, and Hosts buttons all 28px
  await page.getByRole("button", { name: "Open settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("tab", { name: "Appearance" }).click();
  await expectHeight(dialog.getByRole("button", { name: "Dark", exact: true }), 28);
  await expectHeight(dialog.getByRole("button", { name: "Increase terminal font" }), 28);
  await expectHeight(dialog.getByRole("button", { name: "Reset terminal font" }), 28);

  await dialog.getByRole("tab", { name: "Hosts" }).click();
  await expectHeight(dialog.getByRole("button", { name: /\+ Add host/ }), 28);
});
