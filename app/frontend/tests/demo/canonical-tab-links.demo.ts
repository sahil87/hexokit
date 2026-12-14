/**
 * Demo: Canonical tab link copying (Top Bar, Row Flyout / Mobile Rail) and
 * Command Palette Copy + Paste-to-Jump, recorded for PR evidence on desktop
 * and mobile.
 *
 * Runs only under `just demo canonical-tab-links` on the throwaway web rig.
 * Shared setup: `/api/health`, `/api/hosts`, `/api/servers`, `/api/boards`,
 * `/ws/terminals`, and `/ws/state` are mocked so the recording demonstrates
 * canonical Tailscale URLs (`hk-loom1.tail1234.ts.net`), short addresses, and
 * same-host Paste-to-Jump cleanly on both desktop and mobile viewports.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";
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

test.describe("canonical-tab-links web demo", () => {
  test("top bar, row flyout / mobile rail, and Cmd+K Paste-to-Jump", async ({ page, context }, info) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
    );
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
    );
    await page.route("**/api/health", (route) =>
      route.fulfill({
        json: {
          status: "ok",
          hostname: "loom1",
          instanceName: "loom1",
          canonicalUrl: CANONICAL_SELF,
        },
      }),
    );
    await page.route("**/api/hosts", (route) =>
      route.fulfill({
        json: {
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
        },
      }),
    );
    await mockStateSocket(page, {
      sessions: sessionsPayload,
      tailscale: { state: "ready", enabled: true, canonicalUrl: CANONICAL_SELF },
    });

    const mobile = info.project.name === "mobile";
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab alpha-tab" })).toBeVisible({
      timeout: 10_000,
    });
    await beat(page, 800);

    if (BEFORE) {
      if (mobile) {
        await page.getByRole("button", { name: "More controls" }).tap();
        await beat(page, 1_000);
        await page.keyboard.press("Escape");
      } else {
        await page.locator('[data-window-id="@2"]').hover();
        await beat(page, 1_000);
      }
      await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
      await page.getByPlaceholder(/^Type a command/).fill(`${CANONICAL_SELF}/${SERVER}/2`);
      await beat(page, 1_500);
      return;
    }

    if (mobile) {
      await page.getByRole("button", { name: "More controls" }).tap();
      const menu = page.getByRole("menu", { name: "More controls" });
      await expect(menu.getByRole("menuitem", { name: "Copy tab link" })).toBeVisible();
      await beat(page, 800);
      await menu.getByRole("menuitem", { name: "Copy tab link" }).tap();
      await beat(page, 800);

      await page.getByRole("button", { name: "Toggle navigation" }).tap();
      const drawer = page.getByRole("dialog", { name: "Navigation" });
      await expect(drawer).toBeVisible();
      const rail = drawer.locator('[data-window-id="@2"]').getByTestId("status-rail");
      const box = await rail.boundingBox();
      if (box) {
        await rail.tap({ position: { x: box.width - 8, y: box.height / 2 } });
      }
      await expect(page.getByTestId("row-flyout-link")).toBeVisible();
      await beat(page, 1_000);
      await page.getByTestId("row-flyout-copy-link-action").tap();
      await beat(page, 800);
    } else {
      const copyBtn = page.getByTestId("top-bar-copy-link");
      await expect(copyBtn).toBeVisible();
      await copyBtn.click();
      await expect(copyBtn.locator('[data-icon="copy-link-check"]')).toBeVisible();
      await beat(page, 1_000);

      await page.locator('[role="treeitem"][data-window-id="@2"]').hover();
      const card = page.getByTestId("row-flyout-card");
      await expect(card.getByTestId("row-flyout-link")).toBeVisible({ timeout: 10_000 });
      await beat(page, 800);
      await card.getByTestId("row-flyout-link-copy").click();
      await beat(page, 800);
    }

    await page.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
    const input = page.getByPlaceholder(/^Type a command/);
    await input.fill(`${CANONICAL_SELF}/${SERVER}/2`);
    await expect(
      page.getByRole("listbox", { name: "Commands" }).getByRole("option").first(),
    ).toContainText("Jump to loom1 › default › @2");
    await beat(page, 1_000);
    await input.press("Enter");
    await expect(page).toHaveURL(/\/default\/2$/);
    await beat(page, 1_200);
  });
});
