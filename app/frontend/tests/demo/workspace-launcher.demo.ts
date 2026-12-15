/**
 * Demo: superpowered `⌘N` tap-vs-hold Workspace & `hop` Repo Launcher.
 *
 * Runs under `just demo workspace-launcher [--before]` on the throwaway rig.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat, desktopOnly } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "hexokit";

const SAMPLE_REPOS = [
  { name: "hexokit", path: "/home/u/code/sahil87/hexokit", url: "", group: "sahil87", cloned: true },
  { name: "fab-kit", path: "/home/u/code/sahil87/fab-kit", url: "", group: "sahil87", cloned: true },
  { name: "gig", path: "/home/u/code/sahil87/gig", url: "", group: "sahil87", cloned: true },
  { name: "planner", path: "/home/u/code/sahil87/planner", url: "", group: "sahil87", cloned: false },
  { name: "loom", path: "/home/u/code/wvrdz/loom", url: "", group: "wvrdz", cloned: true },
];

async function spoofMacShell(page: Page): Promise<void> {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
    window.runkitShell = { version: "1", platform: "darwin" };
  });
}

async function mockBackend(page: Page): Promise<void> {
  let hopStatus: "unconfigured" | "ready" = "unconfigured";

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/worktrees*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ repo: "", worktrees: [] }),
    }),
  );
  await page.route("**/api/directories*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ directories: [] }),
    }),
  );
  await page.route("**/api/servers", async (route) => {
    if (route.request().method() === "POST") {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true, group: "main" }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    });
  });
  await page.route("**/api/hop/repos*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: hopStatus,
        repos: hopStatus === "ready" ? SAMPLE_REPOS : [],
      }),
    }),
  );
  await page.route("**/api/hop/scan*", (route) => {
    hopStatus = "ready";
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: "ready",
        repos: SAMPLE_REPOS,
        output: "registered 5",
      }),
    });
  });
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "sunny-merlin",
            worktreePath: "/home/u/code/sahil87/hexokit.worktrees/sunny-merlin",
            gitRoot: "/home/u/code/sahil87/hexokit",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
          },
        ],
      },
    ]),
  });
}

test.describe("workspace-launcher demo", () => {
  /**
   * Proves:
   * - Holding `⌘N` displays the sidebar spatial highlight + radial clock dial
   *   and latches open Design 2.
   * - 1-click `Scan with hop` transitions `unconfigured` → `ready` live, and
   *   `Tab` cycles boot modes across `Shell / Agent / Operator`.
   *
   * Steps:
   * 1. Spoof macOS shell; mock backend (`unconfigured`); navigate to `/hexokit/1`.
   * 2. Hold `Meta+KeyN` into Design 2, run `Scan with hop`, filter/browse groups,
   *    cycle `Tab` boot modes, and showcase `→ hexokit-2`.
   */
  test("⌘N hold dial, 1-click hop scan, and Design 2 group-by-group picker", async ({ page }, info) => {
    desktopOnly(info);
    await spoofMacShell(page);
    await seedComposeStrip(page, false);
    await mockBackend(page);

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();
    await beat(page, 700);

    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    await expect(page.getByTestId("workspace-launcher-overlay")).toHaveAttribute(
      "data-phase",
      "holding",
    );
    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });
    await expect(dialog).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");
    await beat(page, 800);

    await dialog.getByRole("button", { name: "Scan with hop" }).click();
    await expect(dialog.getByTestId("launcher-repo-hexokit")).toBeVisible();
    await beat(page, 800);

    await page.keyboard.press("Tab");
    await beat(page, 500);
    await page.keyboard.press("Tab");
    await beat(page, 500);
    await dialog.getByTestId("rail-wvrdz").click();
    await beat(page, 600);
    await dialog.getByTestId("rail-sahil87").click();
    await beat(page, 900);
  });
});
