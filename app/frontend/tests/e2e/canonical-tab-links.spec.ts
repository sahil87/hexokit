import { test, expect, type Page } from "@playwright/test";
import { emitTailscale, mockStateSocket } from "./_state-socket-mock";

// Canonical tab links, row flyout copy affordances, and Command Palette copy +
// Paste-to-Jump across desktop and mobile viewports.
//
// Shared setup:
// - Stubs `GET /api/health` (`hostname: "loom1"`, `canonicalUrl: "https://hk-loom1.tail1234.ts.net"`),
//   `GET /api/hosts` (peer host `loom2` at `https://hk-loom2.tail1234.ts.net`),
//   `GET /api/servers` (`default`), `GET /api/boards` (`[]`), `POST /api/windows/*/select*`,
//   `/ws/terminals`, and `/ws/state` via `mockStateSocket` with session `dev` containing
//   `@1` (`alpha-tab`, pane `%7`) and `@2` (`beta-tab`, pane `%8`).
// - Grants `clipboard-read` and `clipboard-write` permissions per test so real
//   `navigator.clipboard.readText()` assertions verify clipboard writes.
// - Mobile describe enables `hasTouch: true`, `375×812` viewport, and mocks
//   `(pointer: coarse)` via `matchMedia` (desktop Chromium cannot toggle the
//   hardware pointer media query natively).

const SERVER = "default";
const CANONICAL_SELF = "https://hk-loom1.tail1234.ts.net";
const CANONICAL_PEER = "https://hk-loom2.tail1234.ts.net";

const sessionsPayload = JSON.stringify([
  {
    name: "dev",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "alpha-tab",
        worktreePath: "/tmp/wt-alpha",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        panes: [{ paneId: "%7", paneIndex: 0, cwd: "/tmp/wt-alpha", command: "zsh", isActive: true }],
      },
      {
        windowId: "@2",
        index: 1,
        name: "beta-tab",
        worktreePath: "/tmp/wt-beta",
        activity: "idle",
        isActiveWindow: false,
        activityTimestamp: 0,
        panes: [{ paneId: "%8", paneIndex: 0, cwd: "/tmp/wt-beta", command: "zsh", isActive: true }],
      },
    ],
  },
]);

async function mockBackend(page: Page) {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/health", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: "ok",
        hostname: "loom1",
        instanceName: "loom1",
        canonicalUrl: CANONICAL_SELF,
      }),
    }),
  );
  await page.route("**/api/hosts", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        self: { hostname: "loom1", instanceName: "loom1", canonicalUrl: CANONICAL_SELF, os: "linux" },
        hosts: [
          {
            name: "loom2",
            url: CANONICAL_PEER,
            canonicalUrl: CANONICAL_PEER,
            transport: "tailnet",
            source: "hosts.yaml",
            readOnly: false,
          },
        ],
      }),
    }),
  );
  await mockStateSocket(page, {
    sessions: sessionsPayload,
    tailscale: {
      state: "ready",
      enabled: true,
      canonicalUrl: CANONICAL_SELF,
    },
  });
}

function mockCoarsePointer(page: Page) {
  return page.addInitScript(() => {
    const orig = window.matchMedia;
    window.matchMedia = function (q: string) {
      if (q === "(pointer: coarse)" || q === "(any-pointer: coarse)") {
        return {
          matches: true,
          media: q,
          addEventListener: () => {},
          removeEventListener: () => {},
          addListener: () => {},
          removeListener: () => {},
          onchange: null,
          dispatchEvent: () => true,
        } as MediaQueryList;
      }
      return orig.call(window, q);
    };
  });
}

/**
 * Proves: on a solo desktop terminal tab, Row 2 renders a directly visible
 * `Copy tab link` verb button (`top-bar-copy-link`) between `pane-segment` and
 * `Pop out Terminal` that copies the live canonical tab URL with checkmark +
 * toast feedback and falls back to `window.location.origin` when Tailscale clears.
 *
 * Steps:
 * 1. Grant clipboard permissions, mock the backend with live Tailscale canonicalUrl, and open `/default/1`.
 * 2. Assert `[data-testid="top-bar-copy-link"]` is directly visible in Row 2 positioned between `[data-testid="pane-segment"]` and `Pop out Terminal`.
 * 3. Click `top-bar-copy-link` and assert clipboard holds `https://hk-loom1.tail1234.ts.net/default/1`, checkmark icon appears, and toast confirms.
 * 4. Emit a `tailscale` signal clearing `canonicalUrl`, click `top-bar-copy-link` again, and assert clipboard holds `${window.location.origin}/default/1`.
 */
test("solo desktop terminal tab renders Copy tab link button in Row 2 with live copy and origin fallback", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await mockBackend(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByRole("group", { name: "Tab: alpha-tab" })).toBeVisible({ timeout: 10_000 });

  const paneSegment = page.getByTestId("pane-segment");
  const copyBtn = page.getByTestId("top-bar-copy-link");
  const popOutBtn = page.getByRole("button", { name: "Pop out Terminal" });
  await expect(paneSegment).toBeVisible();
  await expect(copyBtn).toBeVisible();
  await expect(popOutBtn).toBeVisible();

  const [segBox, copyBox, popBox] = await Promise.all([
    paneSegment.boundingBox(),
    copyBtn.boundingBox(),
    popOutBtn.boundingBox(),
  ]);
  expect(segBox).not.toBeNull();
  expect(copyBox).not.toBeNull();
  expect(popBox).not.toBeNull();
  expect(segBox!.x + segBox!.width).toBeLessThanOrEqual(copyBox!.x + 1);
  expect(copyBox!.x + copyBox!.width).toBeLessThanOrEqual(popBox!.x + 1);

  await copyBtn.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );
  await expect(copyBtn.locator('[data-icon="copy-link-check"]')).toBeVisible();
  await expect(page.getByText(`Copied ${CANONICAL_SELF}/${SERVER}/1`)).toBeVisible();

  emitTailscale({ state: "off", enabled: false, canonicalUrl: "" });
  await copyBtn.click();
  const expectedFallback = await page.evaluate(() => `${window.location.origin}/default/1`);
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(expectedFallback);
});

/**
 * Proves: clicking the terminal-mode Row 2 Copy-Link button copies the live
 * canonical tab URL with toast feedback, and clearing canonicalUrl via
 * `event: tailscale` falls back immediately to `window.location.origin`.
 *
 * Steps:
 * 1. Grant clipboard permissions, mock the backend with live Tailscale canonicalUrl, and open `/default/1`.
 * 2. Click `top-bar-copy-link` on Row 2 and assert clipboard holds `https://hk-loom1.tail1234.ts.net/default/1` and toast confirms.
 * 3. Emit a `tailscale` signal clearing `canonicalUrl`, click `top-bar-copy-link` again, and assert clipboard holds `${window.location.origin}/default/1`.
 */
test("Copy tab link on Row 2 copies live canonical URL and falls back to origin when tailscale clears", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await mockBackend(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByRole("group", { name: "Tab: alpha-tab" })).toBeVisible({ timeout: 10_000 });

  const copyBtn = page.getByTestId("top-bar-copy-link");
  await expect(copyBtn).toBeVisible();
  await copyBtn.click();

  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );
  await expect(page.getByText(`Copied ${CANONICAL_SELF}/${SERVER}/1`)).toBeVisible();

  emitTailscale({ state: "off", enabled: false, canonicalUrl: "" });
  await copyBtn.click();

  const expectedFallback = await page.evaluate(() => `${window.location.origin}/default/1`);
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(expectedFallback);
});

/**
 * Proves: hovering a non-selected sidebar window row reveals the `link` register
 * (short address + inline Copy button) and `Copy tab link` action row, and
 * clicking either copies the canonical URL without selecting the underlying row.
 *
 * Steps:
 * 1. Grant clipboard permissions and open `/default/2` so `@1` is unselected.
 * 2. Hover `[data-window-id="@1"]` until `[data-testid="row-flyout-card"]` appears.
 * 3. Assert `[data-testid="row-flyout-link"]` shows `loom1/default/@1` and click `[data-testid="row-flyout-link-copy"]`.
 * 4. Verify clipboard holds `https://hk-loom1.tail1234.ts.net/default/1` and URL remains `/default/2`.
 * 5. Click `[data-testid="row-flyout-copy-link-action"]` and verify card closes while URL remains `/default/2`.
 */
test("desktop row flyout link register and Copy tab link action copy canonical URL without selecting row", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await mockBackend(page);
  await page.goto(`/${SERVER}/2`);
  await expect(page.getByRole("group", { name: "Tab: beta-tab" })).toBeVisible({ timeout: 10_000 });

  const row1 = page.locator('[role="treeitem"][data-window-id="@1"]');
  await row1.hover();
  const card = page.getByTestId("row-flyout-card");
  await expect(card).toBeVisible({ timeout: 10_000 });

  await expect(card.getByTestId("row-flyout-link")).toContainText("loom1/default/@1");
  await card.getByTestId("row-flyout-link-copy").click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );
  await expect(page).toHaveURL(/\/default\/2$/);

  await card.getByTestId("row-flyout-copy-link-action").click();
  await expect(card).toHaveCount(0);
  await expect(page).toHaveURL(/\/default\/2$/);
});

/**
 * Proves: command palette registers `Tab: Copy Tab Link` and
 * `Tab: Copy Short Address`, and Paste-to-Jump routes same-host URLs/shorthand
 * in-place, pane `%N` refs to their owning tab, registered remote aliases via
 * `window.open`, and unknown aliases to a disabled hint row.
 *
 * Steps:
 * 1. Grant clipboard permissions, stub `window.open`, and open `/default/1`.
 * 2. Open Command Palette, run `Tab: Copy Short Address` then `Tab: Copy Tab Link`, asserting clipboard values.
 * 3. Re-open palette, paste `https://hk-loom1.tail1234.ts.net/default/2`, verify top `Jump to loom1 › default › @2` row, press Enter, and assert route moves to `/default/2`.
 * 4. Re-open palette, paste `default/%7`, press Enter, and assert pane lookup navigates back to `/default/1`.
 * 5. Re-open palette, paste `unknown/work/@9`, assert disabled row with `Unknown host "unknown" — add in Settings → Hosts`; replace with `loom2/work/@9`, press Enter, and assert `window.open` is called with `https://hk-loom2.tail1234.ts.net/work/9`.
 */
test("command palette copies tab links and resolves Paste-to-Jump across same-host, pane lookup, and remote hosts", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.addInitScript(() => {
    const calls: string[] = [];
    (window as unknown as { __openedUrls: string[] }).__openedUrls = calls;
    window.open = ((url?: string | URL) => {
      if (url !== undefined) calls.push(String(url));
      return null;
    }) as typeof window.open;
  });
  await mockBackend(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByRole("group", { name: "Tab: alpha-tab" })).toBeVisible({ timeout: 10_000 });

  await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
  const input = page.getByPlaceholder(/^Type a command/);
  await input.fill("Tab: Copy Short Address");
  await page.getByRole("option", { name: /Tab: Copy Short Address/ }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe("loom1/default/@1");

  await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
  await input.fill("Tab: Copy Tab Link");
  await page.getByRole("option", { name: /Tab: Copy Tab Link/ }).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );

  await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
  await input.fill(`${CANONICAL_SELF}/default/2`);
  const firstOption = page.getByRole("listbox", { name: "Commands" }).getByRole("option").first();
  await expect(firstOption).toContainText("Jump to loom1 › default › @2");
  await input.press("Enter");
  await expect(page).toHaveURL(/\/default\/2$/);

  await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
  await input.fill("default/%7");
  await expect(firstOption).toContainText("Jump to default › %7");
  await input.press("Enter");
  await expect(page).toHaveURL(/\/default\/1$/);

  await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
  await input.fill("unknown/work/@9");
  await expect(firstOption).toHaveAttribute("aria-disabled", "true");
  await expect(firstOption).toContainText('Unknown host "unknown" — add in Settings → Hosts');

  await input.fill("loom2/work/@9");
  await expect(firstOption).toContainText("Jump to loom2 › work › @9");
  await input.press("Enter");
  await expect
    .poll(() => page.evaluate(() => (window as unknown as { __openedUrls: string[] }).__openedUrls))
    .toEqual([`${CANONICAL_PEER}/work/9`]);
});

test.describe("mobile coarse-pointer copy-link flows", () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true });

  /**
   * Proves: at 375px with coarse touch pointers, `Copy tab link` is reachable
   * from both the top-bar overflow menu's Tab section and the sidebar status-rail
   * flyout card.
   *
   * Steps:
   * 1. Enable coarse pointer media mock, grant clipboard permissions, and open `/default/1`.
   * 2. Open the top-bar overflow menu (`More controls`), verify `Copy tab link` appears under `Tab`, and tap it to copy canonical URL.
   * 3. Open the mobile Navigation drawer, tap `@2`'s `status-rail` to open its flyout card, verify `row-flyout-link` and `row-flyout-copy-link-action`, and tap `Copy tab link`.
   */
  test("mobile overflow menu and coarse status-rail flyout copy canonical tab URLs", async ({
    page,
    context,
  }) => {
    await mockCoarsePointer(page);
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await mockBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab alpha-tab" })).toBeVisible({ timeout: 10_000 });

    await page.getByRole("button", { name: "More controls" }).tap();
    const menu = page.getByRole("menu", { name: "More controls" });
    await expect(menu.getByText("Tab", { exact: true })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Copy tab link" }).tap();
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
      `${CANONICAL_SELF}/${SERVER}/1`,
    );

    await page.getByRole("button", { name: "Toggle navigation" }).tap();
    const drawer = page.getByRole("dialog", { name: "Navigation" });
    await expect(drawer).toBeVisible();
    const rail2 = drawer.locator('[data-window-id="@2"]').getByTestId("status-rail");
    const box = await rail2.boundingBox();
    if (!box) throw new Error("Missing status-rail bounds");
    await rail2.tap({ position: { x: box.width - 8, y: box.height / 2 } });

    const card = page.getByTestId("row-flyout-card");
    await expect(card).toBeVisible();
    await expect(card.getByTestId("row-flyout-link")).toContainText("loom1/default/@2");
    await card.getByTestId("row-flyout-copy-link-action").tap();
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
      `${CANONICAL_SELF}/${SERVER}/2`,
    );
  });
});

/**
 * Proves: Desktop Status Bar displays the clickable short-address `link` chip
 * copying the canonical tab URL, Sidebar `PANE` panel exposes the Opt A `link`
 * register row above `tmx` copying the canonical URL, Compose Strip supports
 * `@tab` mention insertion and `Insert tab link` picker, and Workspace Overview
 * preview tiles expose hover-revealed copy-link buttons without navigating.
 *
 * Steps:
 * 1. Grant clipboard permissions, enable the Compose Strip, and open `/default/1`.
 * 2. Expand the desktop status bar, click the Status Bar `Copy tab link` chip, and verify the canonical URL is copied.
 * 3. Toggle the sidebar `PANE` section visible, verify `pane-link-value` displays `loom1/default/@1`, click it, and verify canonical URL is copied.
 * 4. Type `Check @tab beta` in the Compose Strip, press Enter to insert `@2`'s canonical URL, and verify the draft text contains `https://hk-loom1.tail1234.ts.net/default/2`.
 * 5. Navigate to Workspace Overview `/default`, expand group `dev`, click `window-tile-copy-link-@2`, and verify canonical URL is copied while remaining on `/default`.
 */
test("status bar link chip, PANE panel link row, Compose @tab picker, and overview tile copy", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.addInitScript(() => {
    localStorage.setItem("hexokit-compose-strip", "true");
  });
  await mockBackend(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByRole("group", { name: "Tab: alpha-tab" })).toBeVisible({ timeout: 10_000 });

  // 1. Desktop Status Bar short-address link chip
  await page.getByRole("button", { name: "Expand status bar" }).click();
  const statusBarLink = page
    .getByTestId("status-bar-window")
    .getByRole("button", { name: "Copy tab link" });
  await expect(statusBarLink).toContainText("loom1/default/@1");
  await statusBarLink.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );

  // 2. Sidebar PANE panel Opt A link row
  await page.getByRole("button", { name: /Toggle Pane/i }).click();
  const paneLink = page.getByTestId("pane-link-value");
  await expect(paneLink).toHaveText("loom1/default/@1");
  await paneLink.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );

  // 3. Compose Strip @tab caret mention picker
  const composeInput = page.getByTestId("compose-strip-input");
  await composeInput.click();
  await composeInput.fill("Check @tab beta");
  const picker = page.getByTestId("compose-tab-picker");
  await expect(picker).toBeVisible();
  await expect(picker.getByTestId("compose-tab-picker-option").first()).toContainText("beta-tab");
  await composeInput.press("Enter");
  await expect(picker).toHaveCount(0);
  await expect(composeInput).toHaveValue(`Check ${CANONICAL_SELF}/${SERVER}/2 `);

  // 4. Workspace Overview preview tile hover copy without navigating
  await page.goto(`/${SERVER}`);
  await page.getByRole("button", { name: "Expand dev" }).click();
  const tileCopy = page.getByTestId("window-tile-copy-link-@2");
  await tileCopy.click({ force: true });
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/2`,
  );
  await expect(page).toHaveURL(/\/default$/);
});

/**
 * Proves: Split-view tile headers render per-tile `Copy surface link` buttons
 * copying each tile's canonical surface URL (`#tty`) without duplicating a
 * Row 2 `top-bar-copy-link` button, and multi-select `SelectionIndicator` copies
 * all selected canonical tab URLs.
 *
 * Steps:
 * 1. Mock a split layout `h(tty,@2/tty)` on `@1` and open `/default/1`.
 * 2. Assert `top-bar-copy-link` is absent from Row 2 while 2 `tile-header-copy-link` buttons render.
 * 3. Click `tile-header-copy-link` on the foreign `@2` tile and assert clipboard carries `@2`'s `#tty` canonical surface URL.
 * 4. Shift-select `@1` and `@2` in the sidebar, click `selection-copy-links-btn`, and assert both canonical tab URLs are copied newline-separated.
 */
test("split-view tile header copy and multi-select copy links", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await mockBackend(page);
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "alpha-tab",
            worktreePath: "/tmp/wt-alpha",
            activity: "idle",
            isActiveWindow: true,
            activityTimestamp: 0,
            layout: "h(tty,@2/tty)",
            panes: [{ paneId: "%7", paneIndex: 0, cwd: "/tmp/wt-alpha", command: "zsh", isActive: true }],
          },
          {
            windowId: "@2",
            index: 1,
            name: "beta-tab",
            worktreePath: "/tmp/wt-beta",
            activity: "idle",
            isActiveWindow: false,
            activityTimestamp: 0,
            panes: [{ paneId: "%8", paneIndex: 0, cwd: "/tmp/wt-beta", command: "zsh", isActive: true }],
          },
        ],
      },
    ]),
    tailscale: { state: "ready", enabled: true, canonicalUrl: CANONICAL_SELF },
  });

  await page.goto(`/${SERVER}/1`);
  const copyButtons = page.getByTestId("tile-header-copy-link");
  await expect(copyButtons).toHaveCount(2, { timeout: 10_000 });
  await expect(page.getByTestId("top-bar-copy-link")).toHaveCount(0);
  await copyButtons.nth(1).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/2#tty`,
  );

  // Multi-select `@1` and `@2` and copy both links
  await page.locator('[data-window-id="@1"]').click({ modifiers: ["Meta"] });
  await page.locator('[data-window-id="@2"]').click({ modifiers: ["Meta"] });
  const copyAllBtn = page.getByTestId("selection-copy-links-btn");
  await expect(copyAllBtn).toBeVisible();
  await copyAllBtn.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1\n${CANONICAL_SELF}/${SERVER}/2`,
  );
});

/**
 * Proves: Navigating to a canonical surface URL (`#web/<n>` or `#code`) auto-shows
 * an absent surface, selects the addressed web tab slot, and clears the hash
 * from the browser URL bar.
 *
 * Steps:
 * 1. Stub `@1` with `layout: "tty"`, `gitRoot`, and 2 web tabs (`webActive: 1`), plus `/options` and `/web/2/select` POST routes.
 * 2. Open `/default/1#web/2`, assert `/options` receives `h(tty,web)` and `/web/2/select` fires, `surface-tile-web` renders, and `location.hash` clears.
 * 3. Reset to `layout: "tty"` and open `/default/1#code`, assert `/options` receives `h(tty,code)`, `surface-tile-code` renders, and `location.hash` clears.
 */
test("surface URL arrival auto-shows #web/<n> and #code and clears URL hash", async ({ page }) => {
  await mockBackend(page);
  const postedOptions: Array<Record<string, string | null>> = [];
  let webSelect2Count = 0;

  await page.route("**/api/windows/*/options*", async (route) => {
    const body = route.request().postDataJSON() as { options?: Record<string, string | null> };
    if (body.options) postedOptions.push(body.options);
    await route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' });
  });
  await page.route("**/api/windows/*/web/2/select*", async (route) => {
    webSelect2Count++;
    await route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' });
  });
  await page.route("**/api/windows/*/code-workspace*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ path: "/tmp/wt-alpha/.code-workspace", root: "/tmp/wt-alpha" }),
    }),
  );
  await page.route("**/api/windows/*/code-bridge*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"installed":false}' }),
  );

  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "alpha-tab",
            worktreePath: "/tmp/wt-alpha",
            gitRoot: "/tmp/wt-alpha",
            activity: "idle",
            isActiveWindow: true,
            activityTimestamp: 0,
            layout: "tty",
            webTabs: ["https://a.test", "https://b.test"],
            webActive: 1,
            panes: [{ paneId: "%7", paneIndex: 0, cwd: "/tmp/wt-alpha", command: "zsh", isActive: true }],
          },
        ],
      },
    ]),
    tailscale: { state: "ready", enabled: true, canonicalUrl: CANONICAL_SELF },
  });

  await page.goto(`/${SERVER}/1#web/2`);
  await expect(page.getByTestId("surface-tile-web")).toBeVisible({ timeout: 10_000 });
  await expect.poll(() => postedOptions.some((o) => o["@rk_win_layout"] === "h(tty,web)")).toBe(true);
  await expect.poll(() => webSelect2Count).toBe(1);
  await expect.poll(() => page.evaluate(() => window.location.hash)).toBe("");

  await page.goto("about:blank");
  await page.goto(`/${SERVER}/1#code`);
  await expect(page.getByTestId("surface-tile-code")).toBeVisible({ timeout: 10_000 });
  await expect.poll(() => postedOptions.some((o) => o["@rk_win_layout"] === "h(tty,code)")).toBe(true);
  await expect.poll(() => page.evaluate(() => window.location.hash)).toBe("");
});

/**
 * Proves: Tile-header Copy Link emits `#tty` and `#web/<active>` on split layouts,
 * and on solo non-`tty` layouts (`code`) renders both the top-bar tab Copy Link
 * (`/{server}/{N}`) and the tile-header surface Copy Link (`/{server}/{N}#code`).
 *
 * Steps:
 * 1. Stub `h(tty,web)` with 2 web tabs (`webActive: 2`) on `@1`, open `/default/1`, and verify `tile-header-copy-link` copies `#tty` and `#web/2`.
 * 2. Stub solo `layout: "code"` on `@1`, reload `/default/1`, and verify `top-bar-copy-link` copies the bare tab URL while `tile-header-copy-link` copies `#code`.
 */
test("tile-header surface copy link on split tty+web and solo code tiles", async ({ page, context }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await mockBackend(page);
  await page.route("**/api/windows/*/code-workspace*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ path: "/tmp/wt-alpha/.code-workspace", root: "/tmp/wt-alpha" }),
    }),
  );
  await page.route("**/api/windows/*/code-bridge*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"installed":false}' }),
  );

  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "alpha-tab",
            worktreePath: "/tmp/wt-alpha",
            gitRoot: "/tmp/wt-alpha",
            activity: "idle",
            isActiveWindow: true,
            activityTimestamp: 0,
            layout: "h(tty,web)",
            webTabs: ["https://a.test", "https://b.test"],
            webActive: 2,
            panes: [{ paneId: "%7", paneIndex: 0, cwd: "/tmp/wt-alpha", command: "zsh", isActive: true }],
          },
        ],
      },
    ]),
    tailscale: { state: "ready", enabled: true, canonicalUrl: CANONICAL_SELF },
  });

  await page.goto(`/${SERVER}/1`);
  const splitCopyBtns = page.getByTestId("tile-header-copy-link");
  await expect(splitCopyBtns).toHaveCount(2, { timeout: 10_000 });
  await splitCopyBtns.nth(0).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1#tty`,
  );
  await splitCopyBtns.nth(1).click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1#web/2`,
  );

  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "alpha-tab",
            worktreePath: "/tmp/wt-alpha",
            gitRoot: "/tmp/wt-alpha",
            activity: "idle",
            isActiveWindow: true,
            activityTimestamp: 0,
            layout: "code",
            panes: [{ paneId: "%7", paneIndex: 0, cwd: "/tmp/wt-alpha", command: "zsh", isActive: true }],
          },
        ],
      },
    ]),
    tailscale: { state: "ready", enabled: true, canonicalUrl: CANONICAL_SELF },
  });

  await page.goto(`/${SERVER}/1`);
  const topBarCopy = page.getByTestId("top-bar-copy-link");
  const tileCopy = page.getByTestId("tile-header-copy-link");
  await expect(topBarCopy).toBeVisible({ timeout: 10_000 });
  await expect(tileCopy).toHaveCount(1);

  await topBarCopy.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );
  await tileCopy.click();
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1#code`,
  );
});
