import { test, expect, type Page } from "@playwright/test";
import { openPalette, seedComposeStrip } from "./_ready";
import { mockStateSocket } from "./_state-socket-mock";

// Workspace & `hop` Repo Launcher v2 (`⌘N` H2 tap-vs-hold progressive
// disclosure, live measured `<aside aria-label="Sidebar">` spatial overlay,
// `Shell / Agent` boot modes, pure `1–9` quick-launch with `/` filter focus,
// Smart Filter git URL / path detection, always-on `↻ Scan` with `-p` preview,
// inline `×` registry removal, lazy worktree expansion, C1 terminal-first clone,
// and Host Overview `REPOS (HOP)` parity).
//
// Shared setup: fully mocked — no live tmux or host `hop.yaml` required.
// `mockBackend(page, hopStatus)` intercepts `/api/servers` (GET and POST),
// `/api/hop/repos` (supporting `?trees=1`), `/api/hop/scan`, `/api/hop/add`,
// `/api/hop/clone`, `/api/hop/rm`, `/api/hop/clone-workspace`, `/api/boards`,
// `/api/directories`, `/api/worktrees`, `/ws/terminals`, and `/ws/state`
// (serving workspace `hexokit` at `/home/u/code/sahil87/hexokit.worktrees/sunny-merlin`).
// `spoofMacShell(page)` sets `Navigator.prototype.platform = "MacIntel"` and
// `window.runkitShell` so `⌘N` (`create-server`) resolves live in Chromium.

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
        unpushed: 1,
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
  let repos = initialHopStatus === "ready" ? [...SAMPLE_REPOS] : [];
  const createdServers: Array<{ name: string; cwd?: string }> = [];
  const scanBodies: Array<Record<string, unknown>> = [];
  const rmBodies: Array<Record<string, unknown>> = [];
  const cloneWorkspaceBodies: Array<Record<string, unknown>> = [];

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
      const body = JSON.parse(route.request().postData() ?? "{}") as {
        name: string;
        cwd?: string;
      };
      createdServers.push(body);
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
  await page.route("**/api/hop/repos*", (route) => {
    const reqUrl = new URL(route.request().url());
    const withTrees = reqUrl.searchParams.get("trees") === "1";
    const list = repos.map((r) =>
      withTrees ? r : { name: r.name, path: r.path, url: r.url, group: r.group, cloned: r.cloned },
    );
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: hopStatus,
        repos: hopStatus === "ready" ? list : [],
      }),
    });
  });
  await page.route("**/api/hop/scan*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
    scanBodies.push(body);
    if (body.dryRun) {
      return route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          status: hopStatus,
          repos,
          output: "+ would add: acme/rocket",
          dryRun: true,
        }),
      });
    }
    hopStatus = "ready";
    repos = [...SAMPLE_REPOS];
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: "ready",
        repos,
        output: "registered 4",
      }),
    });
  });
  await page.route("**/api/hop/rm*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as { name: string };
    rmBodies.push(body);
    repos = repos.filter((r) => r.name !== body.name);
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        status: repos.length > 0 ? "ready" : "unconfigured",
        repos,
      }),
    });
  });
  await page.route("**/api/hop/clone-workspace*", async (route) => {
    const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
    cloneWorkspaceBodies.push(body);
    return route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, group: String(body.server ?? "clone"), windowId: "@1" }),
    });
  });
  await page.route("**/api/riff*", async (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ server: "fab-kit", session: "main", window: "agent", windowId: "@2" }),
    }),
  );

  await mockStateSocket(page, { sessions: sessionsPayload() });
  return { createdServers, scanBodies, rmBodies, cloneWorkspaceBodies };
}

test.beforeEach(async ({ page }) => {
  await seedComposeStrip(page, false);
});

test.describe("workspace & hop launcher v2", () => {
  /**
   * Proves: H2 tap-vs-hold restoration on desktop `⌘N`: quick tap (< 180 ms)
   * opens `NewSheet`, while holding `⌘N` past 180 ms shows the radial dial
   * inside a live-measured `<aside aria-label="Sidebar">` spatial highlight
   * and blooms at 700 ms (or on `ArrowDown`).
   *
   * Steps:
   * 1. Spoof macOS shell; mock backend with `hop` ready; navigate to `/hexokit/1`.
   * 2. Quick-press `Meta+KeyN` → assert `New` sheet dialog opens (not `WorkspaceLauncherOverlay`).
   * 3. Dismiss `New` sheet with `Escape`.
   * 4. Hold `Meta+KeyN` past 180 ms → assert `workspace-launcher-overlay` enters
   *    `holding` phase and `[data-testid="workspace-launcher-target-zone"]` matches
   *    `<aside aria-label="Sidebar">` bounding rect, then blooms at 700 ms.
   */
  test("H2 tap-vs-hold: tap opens NewSheet, hold shows live-measured sidebar dial and blooms at 700ms", async ({ page }) => {
    await spoofMacShell(page);
    await mockBackend(page, "ready");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();

    // Quick tap (< 180ms) -> NewSheet
    await page.keyboard.press("Meta+KeyN");
    const newSheet = page.getByRole("dialog", { name: "New" });
    await expect(newSheet).toBeVisible({ timeout: 2_000 });
    await page.keyboard.press("Escape");
    await expect(newSheet).toBeHidden();

    // Hold -> radial dial -> bloom
    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    const overlay = page.getByTestId("workspace-launcher-overlay");
    await expect(overlay).toHaveAttribute("data-phase", "holding", { timeout: 1_500 });

    const asideBox = await page.locator('aside[aria-label="Sidebar"]').boundingBox();
    const zoneBox = await page.getByTestId("workspace-launcher-target-zone").boundingBox();
    expect(asideBox).not.toBeNull();
    expect(zoneBox).not.toBeNull();
    expect(Math.abs(zoneBox!.x - asideBox!.x)).toBeLessThan(2);
    expect(Math.abs(zoneBox!.y - asideBox!.y)).toBeLessThan(2);
    expect(Math.abs(zoneBox!.width - asideBox!.width)).toBeLessThan(2);

    await expect(overlay).toHaveAttribute("data-phase", "bloomed", { timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");
  });

  /**
   * Proves: bloomed `WorkspaceLauncherOverlay` auto-focuses the Smart Filter
   * input immediately (retiring bare `1–9` quick-launch), trims redundant row
   * pills, exposes only `Shell ↔ Agent` in the `Tab` boot toggle, clears or
   * dismisses cleanly on `Escape` (single `Esc` on empty filter dismisses
   * immediately), and detects typed git URLs for C1 terminal-first clone
   * (`POST /api/hop/clone-workspace`).
   *
   * Steps:
   * 1. Spoof macOS shell; mock backend (`ready`); navigate to `/hexokit/1`.
   * 2. Hold `Meta+KeyN` to bloom `WorkspaceLauncherOverlay`.
   * 3. Verify the Smart Filter input is auto-focused immediately, `hexokit`
   *    omits `→ hexokit-2` and numbered keycaps, header toggle shows only
   *    `Shell` and `Agent` (`Tab` toggles `shell` → `agent`), typing `2` enters
   *    the filter input instead of launching row 2, first `Esc` clears text
   *    while keeping focus, and `ArrowDown` + `Enter` launches `fab-kit`.
   * 4. Re-open via palette (`Workspace: New Launcher`), verify the filter input
   *    is already focused without pressing `/`, verify single `Esc` on empty
   *    filter dismisses immediately, then re-open, type
   *    `git@github.com:acme/rocket.git`, and press `Enter` →
   *    `POST /api/hop/clone-workspace` fires with `url` and `group: "sahil87"`.
   */
  test("auto-focused filter input, retired 1-9, Shell/Agent toggle, single-Esc dismiss, and Smart Filter C1 URL clone", async ({ page }) => {
    await spoofMacShell(page);
    const { createdServers, cloneWorkspaceBodies } = await mockBackend(page, "ready");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("sunny-merlin").first()).toBeVisible();

    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyN");
    const overlay = page.getByTestId("workspace-launcher-overlay");
    await expect(overlay).toHaveAttribute("data-phase", "bloomed", { timeout: 2_000 });
    await page.keyboard.up("KeyN");
    await page.keyboard.up("Meta");

    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });
    const filterInput = dialog.getByLabel("Filter workspaces and hop repos");
    await expect(filterInput).toBeFocused();
    await expect(dialog.getByTestId("launcher-repo-hexokit")).toContainText("1 open");
    await expect(dialog.getByTestId("launcher-repo-hexokit")).not.toContainText("→ hexokit-2");

    const bootToggle = dialog.getByTestId("workspace-boot-mode-toggle");
    await expect(bootToggle).toContainText("Shell");
    await expect(bootToggle).toContainText("Agent");
    await expect(bootToggle).not.toContainText("Operator");

    await page.keyboard.press("Tab");
    await expect(overlay).toHaveAttribute("data-boot-mode", "agent");

    // Typing "2" goes directly into the focused filter input instead of launching item 2
    await page.keyboard.type("2");
    await expect(filterInput).toHaveValue("2");
    expect(createdServers).toHaveLength(0);

    // First Esc clears filter and keeps focus in input
    await page.keyboard.press("Escape");
    await expect(filterInput).toHaveValue("");
    await expect(filterInput).toBeFocused();

    // ArrowDown + Enter launches fab-kit
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");
    await expect.poll(() => createdServers.length).toBe(1);
    expect(createdServers[0]).toEqual({
      name: "fab-kit",
      cwd: "/home/u/code/sahil87/fab-kit",
    });

    // Re-open via palette (Meta+KeyK under Mac shell spoof): filter auto-focused, single Esc dismisses
    await page.keyboard.press("Meta+KeyK");
    const paletteInput = page.getByPlaceholder("Type a command");
    await expect(paletteInput).toBeVisible({ timeout: 3_000 });
    await paletteInput.fill("Workspace: New Launcher");
    await page.getByText("Workspace: New Launcher").first().click();
    await expect(dialog).toBeVisible();
    await expect(filterInput).toBeFocused();

    await page.keyboard.press("Escape");
    await expect(dialog).not.toBeVisible();

    // Re-open and type git URL directly without pressing / -> C1 clone-workspace
    await page.keyboard.press("Meta+KeyK");
    await expect(paletteInput).toBeVisible({ timeout: 3_000 });
    await paletteInput.fill("Workspace: New Launcher");
    await page.getByText("Workspace: New Launcher").first().click();
    await expect(filterInput).toBeFocused();
    await page.keyboard.type("git@github.com:acme/rocket.git");
    await expect(dialog.getByTestId("launcher-smart-url-action")).toBeVisible();
    await page.keyboard.press("Enter");

    await expect.poll(() => cloneWorkspaceBodies.length).toBe(1);
    expect(cloneWorkspaceBodies[0]).toMatchObject({
      server: "rocket",
      url: "git@github.com:acme/rocket.git",
      group: "sahil87",
    });
  });

  /**
   * Proves: always-on `↻ Scan` (with `-p` preview + `-g` group), lazy `⑂ N`
   * worktrees, inline `×` → `Confirm rm`, and Host Overview `REPOS (HOP)`
   * always-on `↻ Scan` all work cleanly.
   *
   * Steps:
   * 1. Mock backend (`ready`) in plain browser; navigate to `/`.
   * 2. Verify Host Overview `REPOS (HOP)` exposes `↻ Scan` toggle, click it,
   *    and run `Preview (-p)` → preview output renders without changing list.
   * 3. Open `Workspace: New Launcher` via `Cmd+K`, expand `⑂ 2` worktrees on
   *    `hexokit`, and run two-step `×` → `Confirm rm` on `planner` → `POST /api/hop/rm`
   *    removes `planner` in place.
   */
  test("always-on Scan (-p), lazy worktree expansion, inline rm, and Host Overview scan", async ({ page }) => {
    const { scanBodies, rmBodies } = await mockBackend(page, "ready");
    await page.goto("/");

    const hopSection = page.getByTestId("host-hop-section");
    await expect(hopSection).toBeVisible();
    await hopSection.getByTestId("host-hop-scan-toggle").click();
    const hostScanBar = hopSection.getByTestId("host-hop-scan-bar");
    await hostScanBar.getByRole("button", { name: "Preview (-p)" }).click();
    await expect.poll(() => scanBodies.length).toBe(1);
    expect(scanBodies[0]).toMatchObject({ dir: "~/code", dryRun: true });
    await expect(hostScanBar).toContainText("+ would add: acme/rocket");

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Workspace: New Launcher");
    await page.getByText("Workspace: New Launcher").first().click();

    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });
    await expect(dialog.getByTestId("launcher-wt-toggle-hexokit")).toBeVisible();
    await dialog.getByTestId("launcher-wt-toggle-hexokit").click();
    await expect(dialog.getByTestId("launcher-wt-row-hexokit-bright-lagoon")).toBeVisible();

    await dialog.getByTestId("launcher-rm-planner").click();
    await dialog.getByTestId("launcher-rm-confirm-planner").click();
    await expect.poll(() => rmBodies.length).toBe(1);
    expect(rmBodies[0]).toEqual({ name: "planner" });
    await expect(dialog.getByTestId("launcher-repo-planner")).toBeHidden();
  });
});
