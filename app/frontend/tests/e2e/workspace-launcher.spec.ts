import { test, expect, type Page } from "@playwright/test";
import { openPalette, seedComposeStrip } from "./_ready";
import { mockStateSocket } from "./_state-socket-mock";

// Workspace & `hop` Repo Launcher (`⌘N` tap-vs-hold progressive disclosure,
// Design 2 two-pane launcher, always-create auto-unique workspace semantics,
// 1-click scan onboarding, Host Overview `REPOS (HOP)`, and `Cmd+K` parity).
//
// Shared setup: fully mocked — no live tmux or host `hop.yaml` required.
// `mockBackend(page, hopStatus)` intercepts `/api/servers` (GET and POST),
// `/api/hop/repos`, `/api/hop/scan`, `/api/hop/clone`, `/api/operator/start`,
// `/api/sessions/*/windows`, `/api/boards`, `/api/directories`, `/api/worktrees`,
// `/ws/terminals`, and `/ws/state` (serving workspace `hexokit` at
// `/home/u/code/sahil87/hexokit.worktrees/sunny-merlin`). `spoofMacShell(page)`
// sets `Navigator.prototype.platform = "MacIntel"` and `window.runkitShell` so
// `⌘N` (`create-server`) resolves live in Playwright's Chromium browser.

const SERVER = "hexokit";

const SAMPLE_REPOS = [
  {
    name: "hexokit",
    path: "/home/u/code/sahil87/hexokit",
    url: "git@github.com:sahil87/hexokit.git",
    group: "sahil87",
    cloned: true,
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

function sessionsPayload() {
  return JSON.stringify([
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
  ]);
}

async function spoofMacShell(page: Page) {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
    window.runkitShell = { version: "1", platform: "darwin" };
  });
}

async function mockBackend(
  page: Page,
  initialHopStatus: "ready" | "unconfigured" | "missing" = "ready",
) {
  let hopStatus = initialHopStatus;
  const createdServers: Array<{ name: string; cwd?: string }> = [];
  const scanBodies: Array<Record<string, unknown>> = [];
  const cloneBodies: Array<Record<string, unknown>> = [];
  const operatorStarts: Array<Record<string, unknown>> = [];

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
      const body = JSON.parse(route.request().postData() ?? "{}") as {
        name: string;
        cwd?: string;
      };
      createdServers.push(body);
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
  await page.route("**/api/hop/scan*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
    scanBodies.push(body);
    hopStatus = "ready";
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: "ready",
        repos: SAMPLE_REPOS,
        output: "registered 4",
      }),
    });
  });
  await page.route("**/api/hop/clone*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
    cloneBodies.push(body);
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        ok: true,
        repo: { ...SAMPLE_REPOS[2], cloned: true },
      }),
    });
  });
  await page.route("**/api/operator/start*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
    operatorStarts.push(body);
    return route.fulfill({
      status: 202,
      contentType: "application/json",
      body: JSON.stringify({ windowId: "@7", server: "fab-kit" }),
    });
  });

  await mockStateSocket(page, { sessions: sessionsPayload() });
  return { createdServers, scanBodies, cloneBodies, operatorStarts };
}

test.beforeEach(async ({ page }) => {
  await seedComposeStrip(page, false);
});

test.describe("workspace & hop launcher", () => {
  /**
   * Proves: a quick tap (`< 180 ms`) of `⌘N` renders zero radial dial flash
   * and opens the `hop`-powered `NewSheet` at Workspace level with `Repos (hop)`.
   *
   * Steps:
   * 1. Spoof macOS shell; mock backend with `hop` ready; navigate to `/hexokit/1`.
   * 2. Quick-press `Meta+KeyN` → assert `workspace-launcher-overlay` never opens,
   *    the `New` dialog opens with `Workspace` pressed, and `Repos (hop)` lists
   *    `~/code/sahil87/fab-kit`.
   */
  test("tap ⌘N opens hop-powered NewSheet at Workspace level with zero dial flash", async ({ page }) => {
    await spoofMacShell(page);
    await mockBackend(page, "ready");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();

    await page.keyboard.press("Meta+KeyN");
    await expect(page.getByTestId("workspace-launcher-overlay")).toHaveCount(0);

    const dialog = page.getByRole("dialog", { name: "New" });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("button", { name: /^Workspace/ })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    await expect(dialog.getByRole("group", { name: "Repos (hop)" })).toBeVisible();
    await expect(dialog.getByRole("option", { name: /~\/code\/sahil87\/fab-kit/ })).toBeVisible();
  });

  /**
   * Proves: holding `⌘N` reveals the radial clock dial (`180–700 ms`), blooms
   * Design 2 at `700 ms`, always creates an auto-uniqued workspace (`hexokit-2`)
   * on `Enter` even when `hexokit` is already open, and jumps to `hexokit` on
   * `Jump ↗`.
   *
   * Steps:
   * 1. Spoof macOS shell; mock backend with `hop` ready; navigate to `/hexokit/1`.
   * 2. Hold `Meta+KeyN` through `holding` (`◫` radial dial) until the Design 2
   *    dialog blooms (`New Workspace and Containers`); release keys.
   * 3. Verify `hexokit` shows `1 open` and `→ hexokit-2`. Click `Jump ↗` →
   *    navigates to `/hexokit/1` without creating a workspace.
   * 4. Re-open bloomed launcher via `Meta+KeyN` hold and press `Enter` →
   *    `POST /api/servers` receives `{ name: "hexokit-2", cwd: "/home/u/code/sahil87/hexokit" }`.
   */
  test("hold ⌘N shows radial dial, blooms Design 2, always creates hexokit-2 on Enter, and jumps on Jump ↗", async ({ page }) => {
    await spoofMacShell(page);
    const { createdServers } = await mockBackend(page, "ready");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();

    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    await expect(page.getByTestId("workspace-launcher-overlay")).toHaveAttribute("data-phase", "holding");
    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });
    await expect(dialog).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");

    const hexokitRow = dialog.getByTestId("launcher-repo-hexokit");
    await expect(hexokitRow).toContainText("1 open");
    await expect(hexokitRow).toContainText("→ hexokit-2");

    await hexokitRow.getByRole("button", { name: "Jump ↗" }).click();
    await expect(dialog).toBeHidden();
    expect(createdServers).toHaveLength(0);

    // Re-open via hold and press Enter to verify always-create hexokit-2.
    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    await expect(dialog).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");

    await page.keyboard.press("Enter");
    await expect.poll(() => createdServers.length).toBe(1);
    expect(createdServers[0]).toEqual({
      name: "hexokit-2",
      cwd: "/home/u/code/sahil87/hexokit",
    });
  });

  /**
   * Proves: when `hop` is `unconfigured`, holding `⌘N` opens on `⚡ Setup hop`,
   * clicking `Scan with hop` calls `POST /api/hop/scan` and transitions live
   * to `ready`, and toggling `Tab` to `Operator` passes `dir` to
   * `POST /api/operator/start` upon creating `fab-kit`.
   *
   * Steps:
   * 1. Spoof macOS shell; mock backend with `hop` `unconfigured`; open `/hexokit/1`.
   * 2. Hold `Meta+KeyN` until Design 2 blooms on `⚡ Setup hop`.
   * 3. Click `Scan with hop` → `POST /api/hop/scan` fires (`~/code`) and `sahil87`
   *    repo rows appear live.
   * 4. Press `Tab` twice (`Shell → Agent → Operator`), select `fab-kit`, and
   *    click it → `POST /api/servers` creates `fab-kit` and `POST /api/operator/start`
   *    receives `{ dir: "/home/u/code/sahil87/fab-kit" }`.
   */
  test("1-click scan transitions unconfigured -> ready and Operator boot mode starts operator with dir", async ({ page }) => {
    await spoofMacShell(page);
    const { createdServers, scanBodies, operatorStarts } = await mockBackend(
      page,
      "unconfigured",
    );
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();

    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });
    await expect(dialog).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");

    await expect(dialog.getByTestId("rail-__setup")).toHaveAttribute("aria-selected", "true");
    await dialog.getByRole("button", { name: "Scan with hop" }).click();

    await expect.poll(() => scanBodies.length).toBe(1);
    expect(scanBodies[0]).toEqual({ dir: "~/code" });
    await expect(dialog.getByTestId("launcher-repo-fab-kit")).toBeVisible();

    await page.keyboard.press("Tab");
    await page.keyboard.press("Tab");
    await expect(page.getByTestId("workspace-launcher-overlay")).toHaveAttribute(
      "data-boot-mode",
      "operator",
    );

    await dialog.getByTestId("launcher-repo-fab-kit").click();
    await expect.poll(() => createdServers.length).toBe(1);
    expect(createdServers[0]).toEqual({
      name: "fab-kit",
      cwd: "/home/u/code/sahil87/fab-kit",
    });
    await expect.poll(() => operatorStarts.length).toBe(1);
    expect(operatorStarts[0]).toEqual({ dir: "/home/u/code/sahil87/fab-kit" });
  });

  /**
   * Proves: Host Overview (`/`) displays `REPOS (HOP)` with `N open` badges and
   * `Cmd+K` palette exposes `Workspace: New Launcher` and `Hop: Open Repo…` in a
   * plain browser host (Constitution V fallback).
   *
   * Steps:
   * 1. Mock backend (`hop` ready) in a plain browser (no `runkitShell` spoof);
   *    navigate to `/`.
   * 2. Assert `Repos (hop)` section renders `hexokit` (`1 open`) and `planner`
   *    (`not cloned`).
   * 3. Open `Cmd+K` palette (`Shift+Control+k`), search `Workspace: New Launcher`,
   *    and trigger it → Design 2 launcher opens.
   */
  test("Host Overview renders REPOS (HOP) and Cmd+K palette opens Workspace: New Launcher", async ({ page }) => {
    await mockBackend(page, "ready");
    await page.goto("/");

    const hopSection = page.getByTestId("host-hop-section");
    await expect(hopSection).toBeVisible();
    await expect(hopSection).toContainText("1 open");
    await expect(hopSection).toContainText("not cloned");

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Workspace: New Launcher");
    await page.getByText("Workspace: New Launcher").first().click();

    await expect(
      page.getByRole("dialog", { name: "New Workspace and Containers" }),
    ).toBeVisible();
  });
});
