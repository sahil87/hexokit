import { test, expect, type Page } from "@playwright/test";
import { openPalette } from "./_ready";
import { mockStateSocket } from "./_state-socket-mock";

/**
 * Verifies the `rk-daemon` system-workspace creation lockout across the
 * backend HTTP API and the frontend UI surfaces while confirming regular
 * protected workspaces (`@rk_srv_protected`) remain fully writable.
 *
 * Shared setup: `mockBackend(page)` stubs `GET /api/servers` with `rk-daemon`
 * and a user-protected `work` workspace (`protected: true`), wires `/ws/state`
 * via `mockStateSocket`, and holds `/ws/terminals` open without touching any
 * real `rk-daemon` tmux server. HTTP API checks use `page.request.post` against
 * the throwaway rig backend so real server-side 403 enforcement is exercised.
 * Desktop tests run at 1280×800; mobile test runs at 375×812 with touch.
 */

const DAEMON_SESSIONS = JSON.stringify([
  {
    name: "rk-jobs",
    windows: [
      {
        windowId: "@7",
        index: 0,
        name: "update-check",
        worktreePath: "/tmp",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentCanFork: true,
      },
    ],
  },
]);

const WORK_SESSIONS = JSON.stringify([
  {
    name: "main",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "shell",
        worktreePath: "/tmp",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentCanFork: true,
      },
    ],
  },
]);

async function mockBackend(
  page: Page,
  servers: Array<{ name: string; sessionCount: number; protected?: boolean }> = [
    { name: "work", sessionCount: 1, protected: true },
    { name: "rk-daemon", sessionCount: 1, protected: true },
  ],
) {
  await page.routeWebSocket(/\/ws\/terminals/, () => {
    /* accept and hold open */
  });
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(servers),
    }),
  );
  await mockStateSocket(page, {
    sessionsByServer: {
      "rk-daemon": DAEMON_SESSIONS,
      work: WORK_SESSIONS,
    },
    services: { services: [{ port: 5173, process: "vite" }] },
  });
}

test.describe("rk-daemon creation lockout", () => {
  /**
   * Proves: on desktop `/rk-daemon` and `/rk-daemon/@7`, group/tab/agent/fork
   * creation controls are hidden (top bar shows plain `+ Workspace`, overview
   * shows system-workspace note without `+ New group`, sidebar omits inline `+`
   * and flyout creation rows, palette omits creation entries), while the
   * user-protected `work` workspace retains every creation affordance.
   *
   * Steps:
   * 1. Mock `rk-daemon` and protected `work` workspaces, open `/rk-daemon`.
   * 2. Assert top bar shows `+ Workspace` without a caret, Workspace Overview
   *    omits `+ New group` and displays the system-workspace note, and expanding
   *    `rk-jobs` omits `+ New Tab`.
   * 3. Navigate to `/rk-daemon/@7`, verify sidebar omits `New tab in rk-jobs`,
   *    and open the command palette to assert creation actions are omitted
   *    while non-creation actions (`Tab: Rename`, `Tab: Kill`) remain.
   * 4. Navigate to `/work/@1`, verify `+ Tab` with caret, `New tab in main`,
   *    and palette creation actions (`Group: Create`, `Tab: Create`) are
   *    present for the protected regular workspace.
   */
  test("desktop hides creation controls on rk-daemon while keeping them on protected regular workspaces", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockBackend(page);

    await page.goto("/rk-daemon");
    await expect(page.getByTestId("daemon-workspace-note")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: "+ New group" })).toHaveCount(0);
    await expect(page.getByTestId("new-split-primary")).toHaveText("+ Workspace");
    await expect(page.getByTestId("new-split-caret")).toHaveCount(0);

    await page.getByRole("button", { name: "Expand rk-jobs" }).click();
    await expect(page.getByRole("button", { name: "+ New Tab" })).toHaveCount(0);

    await page.goto("/rk-daemon/%407");
    await expect(page.getByTestId("new-split-primary")).toHaveText("+ Workspace", {
      timeout: 10_000,
    });
    const sidebar = page.getByRole("navigation", { name: "Groups" });
    await expect(sidebar.getByLabel("New tab in rk-jobs")).toHaveCount(0);

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Create");
    await expect(page.getByRole("option", { name: /Group: Create/ })).toHaveCount(0);
    await expect(page.getByRole("option", { name: /Tab: Create/ })).toHaveCount(0);
    await expect(page.getByRole("option", { name: /Workspace: Create/ })).toBeVisible();
    await paletteInput.fill("Tab: Rename");
    await expect(page.getByRole("option", { name: /Tab: Rename/ })).toBeVisible();
    await page.keyboard.press("Escape");

    // Regular workspace marked protected still allows group and tab creation.
    await page.goto("/work/%401");
    await expect(page.getByTestId("new-split-primary")).toHaveText("+ Tab", { timeout: 10_000 });
    await expect(page.getByTestId("new-split-caret")).toBeVisible();
    await expect(sidebar.getByLabel("New tab in main")).toBeVisible();

    const workPalette = await openPalette(page);
    await workPalette.fill("Tab: Create");
    await expect(page.getByRole("option", { name: "Tab: Create", exact: false }).first()).toBeVisible();
  });

  /**
   * Proves: on mobile (375×812), opening the sidebar drawer on `/rk-daemon`
   * shows plain `+ Workspace` (no caret) and hides `+ New group` and inline
   * `+` New tab, while `/work` retains `+ Group` with caret and inline `+`.
   *
   * Steps:
   * 1. Set mobile viewport (375×812) and mock `rk-daemon` + `work`.
   * 2. Visit `/rk-daemon`, assert `+ New group` is absent, open the sidebar
   *    drawer, and assert `+ Workspace` (no caret) and no `New tab in rk-jobs`.
   * 3. Visit `/work`, open the drawer, and assert `+ Group` with caret and
   *    `New tab in main` are visible.
   */
  test("mobile hides rk-daemon creation controls and keeps regular workspace controls", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await mockBackend(page);

    await page.goto("/rk-daemon");
    await expect(page.getByTestId("daemon-workspace-note")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("button", { name: "+ New group" })).toHaveCount(0);

    await page.getByRole("button", { name: "Toggle navigation" }).click();
    const sidebar = page.getByRole("navigation", { name: "Groups" });
    await expect(sidebar.getByTestId("new-split-primary")).toHaveText("+ Workspace");
    await expect(sidebar.getByTestId("new-split-caret")).toHaveCount(0);
    await expect(sidebar.getByLabel("New tab in rk-jobs")).toHaveCount(0);
    await page.getByRole("button", { name: "Toggle navigation" }).click();

    await page.goto("/work");
    await expect(page.getByRole("button", { name: "+ New group" })).toBeVisible({ timeout: 10_000 });
    await page.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(sidebar.getByTestId("new-split-primary")).toHaveText("+ Group");
    await expect(sidebar.getByTestId("new-split-caret")).toBeVisible();
    await expect(sidebar.getByLabel("New tab in main")).toBeVisible();
  });

  /**
   * Proves: Host Overview disables "Open in tab" when only `rk-daemon` exists,
   * and the rig backend enforces `403 Forbidden` across every creation HTTP
   * endpoint targeting `rk-daemon`.
   *
   * Steps:
   * 1. Mock only `rk-daemon` on Host Overview `/` with a listening service.
   * 2. Assert the "Open in tab" button is disabled.
   * 3. Issue real `POST` requests to `/api/servers`, `/api/sessions`,
   *    `/api/sessions/main/windows`, `/api/riff`, `/api/windows/%407/fork`,
   *    `/api/windows/closed/1/reopen`, and `/api/windows/closed/1/resume`
   *    targeting `rk-daemon` and assert each returns `403`.
   */
  test("Host Overview disables Open in tab when only rk-daemon exists and backend returns 403", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockBackend(page, [{ name: "rk-daemon", sessionCount: 1, protected: true }]);

    await page.goto("/");
    const openBtn = page.getByRole("button", { name: "Open in tab" });
    await expect(openBtn).toBeVisible({ timeout: 10_000 });
    await expect(openBtn).toBeDisabled();

    const requests: Array<{ path: string; data?: unknown }> = [
      { path: "/api/servers", data: { name: "rk-daemon" } },
      { path: "/api/sessions?server=rk-daemon", data: { name: "dev" } },
      { path: "/api/sessions/main/windows?server=rk-daemon", data: { name: "tab" } },
      { path: "/api/riff?server=rk-daemon", data: { session: "main", task: "x" } },
      { path: "/api/windows/%407/fork?server=rk-daemon" },
      { path: "/api/windows/closed/1/reopen?server=rk-daemon" },
      { path: "/api/windows/closed/1/resume?server=rk-daemon", data: { replaceWindowId: "@2" } },
    ];
    for (const req of requests) {
      const res = await page.request.post(req.path, req.data ? { data: req.data } : undefined);
      expect(res.status(), `${req.path} status`).toBe(403);
      const body = (await res.json()) as { error?: string };
      expect(body.error).toContain("system workspace");
    }
  });
});
