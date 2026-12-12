/**
 * Demo: superpowered `⌘T` & `⌘D` tap-vs-hold tab and split launcher plus
 * `⌘O`/`⇧⌘O` board shortcuts.
 *
 * Runs under `just demo tab-launcher [--before]` on the throwaway rig.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat, desktopOnly } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

async function spoofMacPlatform(page: Page): Promise<void> {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
  });
}

async function mockBackend(page: Page): Promise<void> {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/sessions/*/windows*", (route) =>
    route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, windowId: "@9" }),
    }),
  );
  await page.route("**/api/windows/*/options*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/riff*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: SERVER,
        session: "dev",
        window: "riff-wt",
        windowId: "@9",
      }),
    }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "win-one",
            worktreePath: "/tmp/win-one",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
            agentState: "idle",
            agentProvider: "claude",
            agentCanFork: true,
            panes: [
              {
                paneId: "%1",
                paneIndex: 0,
                cwd: "/tmp/win-one",
                command: "claude",
                isActive: true,
                gitBranch: "main",
              },
            ],
          },
          {
            windowId: "@9",
            index: 1,
            name: "split-shell",
            worktreePath: "/tmp/win-one",
            activity: "idle",
            isActiveWindow: false,
            activityTimestamp: 0,
            agentState: "idle",
          },
        ],
      },
    ]),
  });
}

test.describe("tab-launcher demo", () => {
  /**
   * Proves:
   * - Holding `⌘D` displays the dashed split target preview + radial clock dial
   *   and latches open the 2×3 launcher matrix at 700 ms.
   * - Arrow navigation + `Enter` launches a split terminal side-by-side in
   *   `@rk_win_layout`.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend; navigate to `/default/1`.
   * 2. Hold `Meta+KeyD` through the radial dial into the bloomed 2×3 matrix,
   *    browse options with arrow keys, and launch `Start new terminal` into split view.
   */
  test("⌘D hold preview, bloomed 2x3 matrix, and side-by-side split launch", async ({ page }, info) => {
    desktopOnly(info);
    await spoofMacPlatform(page);
    await seedComposeStrip(page, false);
    await mockBackend(page);

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();
    await beat(page, 800);

    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyD");
    await expect(page.getByTestId("tab-launcher-overlay")).toHaveAttribute("data-phase", "holding");
    const dialog = page.getByRole("dialog", { name: "Split View — New Tab" });
    await expect(dialog).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("KeyD");
    await page.keyboard.up("Meta");
    await beat(page, 900);

    await page.keyboard.press("ArrowRight");
    await beat(page, 600);
    await page.keyboard.press("ArrowLeft");
    await beat(page, 600);
    await page.keyboard.press("Enter");

    await expect(page.getByTestId("surface-tile-tty-@9")).toBeVisible();
    await beat(page, 1_200);
  });
});
