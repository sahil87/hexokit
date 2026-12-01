/**
 * Demo: the sidebar's color/label pickers stay on screen. On desktop, the
 * first workspace tile's color picker (right-aligned to a tile narrower than
 * the picker) and, at the minimum sidebar width, a tab row's label picker
 * (wider than the sidebar, inside the tree's scroller). On mobile, the tab
 * row's label picker opened from its status rail in the drawer.
 *
 * Runs under `just demo popover-viewport-fit` on desktop and mobile, with
 * `--before` for the base. Everything is stubbed in the browser:
 * `/api/servers` lists three workspaces so the first tile sits at the
 * sidebar's left edge, and the state socket carries one group with one tab.
 * The minimum sidebar width is seeded through its localStorage key before a
 * reload. A caption names each step.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const sessionsJson = JSON.stringify([
  {
    name: "dev",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "main",
        worktreePath: "/tmp/repo",
        activity: "active",
        isActiveWindow: true,
        activityTimestamp: 0,
      },
    ],
  },
]);

async function caption(page: Page, text: string): Promise<void> {
  await page.evaluate((t) => {
    let el = document.getElementById("demo-caption");
    if (!el) {
      el = document.createElement("div");
      el.id = "demo-caption";
      Object.assign(el.style, {
        position: "fixed",
        right: "8px",
        bottom: "8px",
        maxWidth: "420px",
        zIndex: "2147483647",
        background: "rgba(0, 0, 0, 0.85)",
        color: "#fff",
        font: "12px/1.45 monospace",
        padding: "8px 10px",
        borderRadius: "6px",
        whiteSpace: "pre-wrap",
        pointerEvents: "none",
      });
      document.body.appendChild(el);
    }
    el.textContent = t;
  }, text);
}

async function stubBackend(page: Page): Promise<void> {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      json: [
        { name: SERVER, sessionCount: 1 },
        { name: "alpha", sessionCount: 0 },
        { name: "beta", sessionCount: 0 },
      ],
    }),
  );
  await mockStateSocket(page, { sessions: sessionsJson });
}

/**
 * Caption the open picker's box against the viewport, and whether both far
 * corners hit the picker itself (an overflow-clipping ancestor hides them even
 * when the box is inside the viewport).
 */
async function captionPicker(page: Page, label: string, name: string): Promise<void> {
  const picker = page.getByRole("listbox", { name });
  const box = (await picker.boundingBox())!;
  const width = page.viewportSize()!.width;
  const cornersVisible = await picker.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const hits = (x: number, y: number) => {
      const hit = document.elementFromPoint(x, y);
      return hit != null && el.contains(hit);
    };
    return hits(r.left + 2, r.top + 2) && hits(r.right - 2, r.bottom - 2);
  });
  const onScreen = box.x >= 0 && box.x + box.width <= width && cornersVisible;
  await caption(
    page,
    `${label}\npicker x = ${Math.round(box.x)}..${Math.round(box.x + box.width)} · viewport 0..${width}\n` +
      `corners visible: ${cornersVisible ? "yes" : "no"} → ${onScreen ? "fully on screen" : "CLIPPED"}`,
  );
}

test.describe("popover-viewport-fit demo", () => {
  /**
   * Proves: a reviewer can see each sidebar picker open fully inside the
   * viewport — the first workspace tile's color picker at the default
   * sidebar width and a tab row's label picker at the minimum width on
   * desktop, and the tab row's label picker from the drawer on mobile.
   *
   * Steps:
   * 1. Desktop: hover the first workspace tile, run Change color…, caption
   *    the picker's box; `beat()`; Escape.
   * 2. Desktop: seed the minimum sidebar width, reload, hover the tab row,
   *    run Change color…, caption the picker's box; `beat()`.
   * 3. Mobile: open the drawer, tap the tab row's status rail, tap Change
   *    color…, caption the picker's box; `beat()`.
   */
  test("sidebar pickers open on screen", async ({ page }, testInfo) => {
    await stubBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible({ timeout: 10_000 });

    if (testInfo.project.name === "mobile") {
      await page.getByRole("button", { name: "Toggle navigation" }).tap();
      const row = page.locator('[data-window-id="@1"]');
      await expect(row).toBeVisible();
      await beat(page);
      await row.getByTestId("status-rail").tap();
      await page.getByTestId("row-flyout-color-action").tap();
      await expect(page.getByRole("listbox", { name: "Label picker" })).toBeVisible();
      await captionPicker(page, "Tab row label picker (mobile drawer)", "Label picker");
      await beat(page, 2_500);
      return;
    }

    const tile = page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ });
    await caption(page, "Workspace tile → Change color…");
    await tile.hover();
    await page.getByTestId("row-flyout-color-action").click();
    await expect(page.getByRole("listbox", { name: "Color picker" })).toBeVisible();
    await captionPicker(page, "Workspace tile color picker (first tile)", "Color picker");
    await beat(page, 2_500);
    await page.keyboard.press("Escape");

    await page.evaluate(() => window.localStorage.setItem("hexokit-sidebar-width", "160"));
    await page.reload();
    const tabRow = page.locator('[data-window-id="@1"]');
    await expect(tabRow).toBeVisible({ timeout: 10_000 });
    await caption(page, "Minimum sidebar width (160 px) · tab row → Change color…");
    await beat(page);
    await page.mouse.move(900, 600);
    await tabRow.hover();
    await page.getByTestId("row-flyout-color-action").click();
    await expect(page.getByRole("listbox", { name: "Label picker" })).toBeVisible();
    await captionPicker(page, "Tab row label picker (160 px sidebar)", "Label picker");
    await beat(page, 2_500);
  });
});
