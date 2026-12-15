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
 * Proves: clicking the terminal-mode top-bar Copy-Link button copies the live
 * canonical tab URL with checkmark + toast feedback, and clearing canonicalUrl
 * via `event: tailscale` falls back immediately to `window.location.origin`.
 *
 * Steps:
 * 1. Grant clipboard permissions, mock the backend with live Tailscale canonicalUrl, and open `/default/1`.
 * 2. Choose Copy tab link in More controls and assert clipboard holds `https://hk-loom1.tail1234.ts.net/default/1`, menu closes, and toast confirms.
 * 3. Emit a `tailscale` signal clearing `canonicalUrl`, click the Copy-Link button again, and assert clipboard holds `${window.location.origin}/default/1`.
 */
test("Copy tab link in More controls copies live canonical URL and falls back to origin when tailscale clears", async ({
  page,
  context,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await mockBackend(page);
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByRole("group", { name: "Tab: alpha-tab" })).toBeVisible({ timeout: 10_000 });

  const more = page.getByRole("button", { name: "More controls" });
  await more.click();
  const copyBtn = page.getByRole("menuitem", { name: "Copy tab link" });
  await expect(copyBtn).toBeVisible();
  await copyBtn.click();

  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(
    `${CANONICAL_SELF}/${SERVER}/1`,
  );
  await expect(copyBtn).toBeHidden();
  await expect(page.getByText(`Copied ${CANONICAL_SELF}/${SERVER}/1`)).toBeVisible();

  emitTailscale({ state: "off", enabled: false, canonicalUrl: "" });
  await more.click();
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
 * Proves: command palette registers `Tab: Copy Canonical Link` and
 * `Tab: Copy Short Address`, and Paste-to-Jump routes same-host URLs/shorthand
 * in-place, pane `%N` refs to their owning tab, registered remote aliases via
 * `window.open`, and unknown aliases to a disabled hint row.
 *
 * Steps:
 * 1. Grant clipboard permissions, stub `window.open`, and open `/default/1`.
 * 2. Open Command Palette, run `Tab: Copy Short Address` then `Tab: Copy Canonical Link`, asserting clipboard values.
 * 3. Re-open palette, paste `https://hk-loom1.tail1234.ts.net/default/2`, verify top `Jump to loom1 › default › @2` row, press Enter, and assert route moves to `/default/2`.
 * 4. Re-open palette, paste `default/%7`, press Enter, and assert pane lookup navigates back to `/default/1`.
 * 5. Re-open palette, paste `unknown/work/@9`, assert disabled row with `Unknown host "unknown" — add in Settings → Remote`; replace with `loom2/work/@9`, press Enter, and assert `window.open` is called with `https://hk-loom2.tail1234.ts.net/work/9`.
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
  await input.fill("Tab: Copy Canonical Link");
  await page.getByRole("option", { name: /Tab: Copy Canonical Link/ }).click();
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
  await expect(firstOption).toContainText('Unknown host "unknown" — add in Settings → Remote');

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
