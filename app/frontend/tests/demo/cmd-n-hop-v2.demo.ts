/**
 * Demo: `⌘N` + `hop` Workspace Launcher v2 (`H2` 700ms hold dial, live measured
 * `<aside>` spatial overlay, `Shell / Agent` boot modes, pure `1–9` + `/` filter,
 * Smart Filter URL/path detection, always-on `↻ Scan` with `-p` preview,
 * lazy `⑂ N` worktrees, and inline `×` removal).
 *
 * Runs under `just demo cmd-n-hop-v2 [--before]` on the throwaway rig.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat, desktopOnly } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "hexokit";

const SAMPLE_REPOS = [
  {
    name: "hexokit",
    path: "/home/u/code/sahil87/hexokit",
    url: "git@github.com:sahil87/hexokit.git",
    group: "sahil87",
    cloned: true,
    worktrees: [
      { name: "main", path: "/home/u/code/sahil87/hexokit", dirty: false, unpushed: 0 },
      {
        name: "bright-lagoon",
        path: "/home/u/code/sahil87/hexokit.worktrees/bright-lagoon",
        dirty: true,
        unpushed: 2,
      },
    ],
  },
  {
    name: "fab-kit",
    path: "/home/u/code/sahil87/fab-kit",
    url: "git@github.com:sahil87/fab-kit.git",
    group: "sahil87",
    cloned: true,
  },
  {
    name: "planner",
    path: "/home/u/code/sahil87/planner",
    url: "git@github.com:sahil87/planner.git",
    group: "sahil87",
    cloned: false,
  },
  {
    name: "loom",
    path: "/home/u/code/wvrdz/loom",
    url: "git@github.com:wvrdz/loom.git",
    group: "wvrdz",
    cloned: true,
  },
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
  let repos = [...SAMPLE_REPOS];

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
      body: JSON.stringify({ directories: ["/home/u/scratch/demo"] }),
    }),
  );
  await page.route("**/api/servers", async (route) => {
    if (route.request().method() === "POST") {
      return route.fulfill({
        status: 201,
        contentType: "application/json",
        body: JSON.stringify({ ok: true, group: "main", windowId: "@1" }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1, defaultWindowId: "@1" }]),
    });
  });
  await page.route("**/api/hop/repos*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ status: "ready", repos }),
    }),
  );
  await page.route("**/api/hop/scan*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as { dryRun?: boolean };
    if (body.dryRun) {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          status: "ready",
          repos,
          output: "+ would add: acme/rocket\n~ already registered: sahil87/hexokit",
          dryRun: true,
        }),
      });
    }
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ status: "ready", repos, output: "registered 4" }),
    });
  });
  await page.route("**/api/hop/rm*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as { name: string };
    repos = repos.filter((r) => r.name !== body.name);
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ status: "ready", repos }),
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

test.describe("cmd-n-hop-v2 demo", () => {
  /**
   * Proves:
   * - `⌘N` tap opens `NewSheet`; `⌘N` hold shows the live-measured sidebar dial
   *   and blooms into v2 with `Shell / Agent` toggle, clean row diet, lazy `⑂ 2`
   *   worktrees, always-on `↻ Scan` with `-p` preview, and Smart Filter URL card.
   *
   * Steps:
   * 1. Tap `Meta+KeyN` → `NewSheet` opens; press `Escape` to close.
   * 2. Hold `Meta+KeyN` through the 700 ms dial into bloomed v2.
   * 3. Toggle `Tab` (`Shell / Agent`), expand `⑂ 2` worktrees on `hexokit`,
   *    open `↻ Scan` and click `Preview (-p)`, then type a git URL in `/` Smart Filter.
   */
  test("⌘N H2 tap/hold, measured overlay, Shell/Agent, Scan -p, worktrees, and Smart Filter", async ({ page }, info) => {
    desktopOnly(info);
    await spoofMacShell(page);
    await seedComposeStrip(page, false);
    await mockBackend(page);

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();
    await beat(page, 600);

    // 1. Tap -> NewSheet
    await page.keyboard.press("Meta+KeyN");
    await expect(page.getByRole("dialog", { name: "New" })).toBeVisible({ timeout: 2_000 });
    await beat(page, 500);
    await page.keyboard.press("Escape");

    // 2. Hold -> radial dial -> bloomed
    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    const overlay = page.getByTestId("workspace-launcher-overlay");
    await expect(overlay).toHaveAttribute("data-phase", "holding", { timeout: 1_500 });
    await expect(overlay).toHaveAttribute("data-phase", "bloomed", { timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");
    await beat(page, 700);

    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });

    // 3. Toggle Shell / Agent & expand worktrees
    await page.keyboard.press("Tab");
    await beat(page, 400);
    await dialog.getByTestId("launcher-wt-toggle-hexokit").click();
    await beat(page, 600);

    // 4. Always-on Scan with -p preview
    await dialog.getByTestId("launcher-scan-toggle").click();
    await dialog.getByTestId("launcher-scan-drawer").getByRole("button", { name: "Preview (-p)" }).click();
    await expect(dialog.getByTestId("launcher-scan-preview")).toBeVisible();
    await beat(page, 700);
    await dialog.getByTestId("launcher-scan-toggle").click();

    // 5. Smart Filter URL mode
    await page.keyboard.press("Slash");
    await dialog.getByLabel("Filter workspaces and hop repos").fill("git@github.com:acme/rocket.git");
    await expect(dialog.getByTestId("launcher-smart-url-action")).toBeVisible();
    await beat(page, 800);
  });
});
