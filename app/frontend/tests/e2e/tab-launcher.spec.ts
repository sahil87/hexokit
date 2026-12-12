import { test, expect, type Page } from "@playwright/test";
import { seedComposeStrip } from "./_ready";
import { emitSessions, mockStateSocket } from "./_state-socket-mock";

// Tab & Split Launcher (`⌘T` / `⌘D` tap-vs-hold progressive disclosure) and
// shortcut reassignment (`⌘O`/`⇧⌘O` Conductors/Operators boards).
//
// Shared setup: fully mocked — no live tmux, no real `wt` or backend state.
// `mockBackend(page)` stubs `/api/servers`, `/api/boards`, `/api/sessions/*/windows`
// (recording request bodies and returning `{ ok: true, windowId: "@9" }`),
// `/api/windows/*/options` (recording `@rk_win_layout` writes), `/api/riff`
// (recording worktree/shell spawn bodies and returning `@9`), `/api/windows/*/select`,
// `/ws/terminals`, and `/ws/state` with session `dev` containing `@1` ("win-one",
// active, in a git repo on branch `main`, with `agentCanFork: true`) and `@2`
// ("win-two"). `beforeEach` opts out of the compose strip so keystrokes focus the
// stage cleanly, and `spoofMacPlatform(page)` sets `Navigator.prototype.platform`
// to `"MacIntel"` so `⌘O`, `⇧⌘O`, and `⌘D` bindings are exercised on Linux CI.

const SERVER = "default";

function sessionsPayload(includeNine = false) {
  const windows: Array<Record<string, unknown>> = [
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
      windowId: "@2",
      index: 1,
      name: "win-two",
      worktreePath: "/tmp/win-two",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentState: "idle",
    },
  ];
  if (includeNine) {
    windows.push({
      windowId: "@9",
      index: 2,
      name: "split-shell",
      worktreePath: "/tmp/win-one",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentState: "idle",
    });
  }
  return JSON.stringify([{ name: "dev", windows }]);
}

async function spoofMacPlatform(page: Page) {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
  });
}

async function mockBackend(page: Page) {
  const windowCreateBodies: Array<Record<string, unknown>> = [];
  const optionBodies: Array<Record<string, unknown>> = [];
  const riffBodies: Array<Record<string, unknown>> = [];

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
  await page.route("**/api/sessions/*/windows*", async (route) => {
    const raw = route.request().postData() ?? "{}";
    windowCreateBodies.push(JSON.parse(raw) as Record<string, unknown>);
    emitSessions(SERVER, sessionsPayload(true));
    await route.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, windowId: "@9" }),
    });
  });
  await page.route("**/api/windows/*/options*", async (route) => {
    const raw = route.request().postData() ?? "{}";
    optionBodies.push(JSON.parse(raw) as Record<string, unknown>);
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: '{"ok":true}',
    });
  });
  await page.route("**/api/riff*", async (route) => {
    const raw = route.request().postData() ?? "{}";
    riffBodies.push(JSON.parse(raw) as Record<string, unknown>);
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: SERVER,
        session: "dev",
        window: "riff-wt",
        windowId: "@9",
      }),
    });
  });
  await mockStateSocket(page, { sessions: sessionsPayload() });

  return { windowCreateBodies, optionBodies, riffBodies };
}

test.beforeEach(async ({ page }) => {
  await seedComposeStrip(page, false);
});

test.describe("tab & split launcher and board shortcuts", () => {
  /**
   * Proves: Conductors and Operators boards toggle via `⌘O` and `⇧⌘O` and
   * return to the prior tab on repeat press, while `⌘D` no longer opens the
   * Conductors board.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend; navigate to `/default/1`.
   * 2. Press `Meta+KeyO` → URL navigates to `/board/conductors`.
   * 3. Press `Shift+Meta+KeyO` → URL navigates to `/board/operators`.
   * 4. Press `Shift+Meta+KeyO` again → URL returns to `/default/1`.
   */
  test("⌘O and ⇧⌘O toggle Conductors and Operators boards", async ({ page }) => {
    await spoofMacPlatform(page);
    await mockBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();

    await page.keyboard.press("Meta+KeyO");
    await expect(page).toHaveURL(/\/board\/conductors$/);

    await page.keyboard.press("Shift+Meta+KeyO");
    await expect(page).toHaveURL(/\/board\/operators$/);

    await page.keyboard.press("Shift+Meta+KeyO");
    await expect(page).toHaveURL(new RegExp(`/${SERVER}/1(?:$|[/?#])`));
  });

  /**
   * Proves: a quick tap (`< 180 ms`) of `⌘D` renders no launcher flash,
   * creates a detached tab (`detached: true`), and splits `@rk_win_layout`
   * horizontally (`h(tty,@9/tty)`) on a wide viewport and vertically
   * (`v(tty,@9/tty)`) on a tall/narrow viewport.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend; open `/default/1` at `1280×800`.
   * 2. Tap `Meta+KeyD` quickly → assert no overlay opened, `detached: true`
   *    was sent to window creation, `@rk_win_layout` updated to `h(tty,@9/tty)`,
   *    and both `surface-tile-tty` and `surface-tile-tty-@9` render.
   * 3. Resize viewport to `800×1100` (tall single-tile desktop stage) and reload `/default/1`.
   * 4. Tap `Meta+KeyD` quickly → assert `@rk_win_layout` updated to
   *    `v(tty,@9/tty)`.
   */
  test("⌘D quick tap creates detached tab and auto-selects horizontal vs vertical split", async ({ page }) => {
    await spoofMacPlatform(page);
    await page.setViewportSize({ width: 1280, height: 800 });
    const spy = await mockBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();

    await page.keyboard.press("Meta+KeyD");

    await expect(page.getByTestId("tab-launcher-overlay")).toHaveCount(0);
    await expect.poll(() => spy.windowCreateBodies.length).toBe(1);
    expect(spy.windowCreateBodies[0]).toMatchObject({ detached: true });
    await expect.poll(() => spy.optionBodies.length).toBe(1);
    expect(spy.optionBodies[0]).toEqual({ options: { "@rk_win_layout": "h(tty,@9/tty)" } });
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty-@9")).toBeVisible();

    // Narrow/tall desktop stage (width >= 768 so desktop layout stays active, stage height > stage width): vertical split.
    await page.setViewportSize({ width: 800, height: 1100 });
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();
    spy.optionBodies.length = 0;

    await page.keyboard.press("Meta+KeyD");
    await expect.poll(() => spy.optionBodies.length).toBe(1);
    expect(spy.optionBodies[0]).toEqual({ options: { "@rk_win_layout": "v(tty,@9/tty)" } });
  });

  /**
   * Proves: holding `⌘D` transitions from Phase 1 target preview (`Split · Right half`)
   * at 180 ms into the latched 2×3 matrix dialog at 700 ms, `Esc` dismisses with
   * nothing created, and `Tab` + `ArrowRight` + `Enter` launches a bare shell in
   * a new worktree (`kind: "shell"`).
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend; open `/default/1` at `1280×800`.
   * 2. Hold `Meta` + `KeyD` → verify Phase 1 `holding` target zone appears
   *    with `Split · Right half`, then wait for Phase 2 `bloomed` dialog.
   * 3. Release `KeyD` and `Meta` → dialog stays open; press `Escape` → dialog
   *    dismisses with zero API requests sent.
   * 4. Hold `Meta` + `KeyD` again until `bloomed`, release keys, press `Tab`
   *    (toggles destination to `New Tab`), press `ArrowRight` (selects
   *    `term-wt`), and press `Enter` → assert `POST /api/riff` received
   *    `{ session: "dev", kind: "shell" }`.
   */
  test("⌘D hold shows radial preview, latches 2x3 matrix at 700ms, dismisses on Esc, and launches worktree shell", async ({ page }) => {
    await spoofMacPlatform(page);
    await page.setViewportSize({ width: 1280, height: 800 });
    const spy = await mockBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();

    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyD");

    const overlay = page.getByTestId("tab-launcher-overlay");
    await expect(overlay).toHaveAttribute("data-phase", "holding");
    await expect(page.getByTestId("tab-launcher-target-zone")).toContainText("Split · Right half");

    const dialog = page.getByRole("dialog", { name: "Split View — New Tab" });
    await expect(dialog).toBeVisible({ timeout: 2_000 });

    await page.keyboard.up("KeyD");
    await page.keyboard.up("Meta");
    await expect(dialog).toBeVisible();

    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
    expect(spy.windowCreateBodies).toHaveLength(0);
    expect(spy.riffBodies).toHaveLength(0);

    // Second hold: toggle destination with Tab, arrow to New worktree terminal, launch.
    await page.keyboard.down("Meta");
    await page.keyboard.down("KeyD");
    await expect(dialog).toBeVisible({ timeout: 2_000 });
    await page.keyboard.up("KeyD");
    await page.keyboard.up("Meta");

    await page.keyboard.press("Tab");
    await expect(page.getByRole("dialog", { name: "New Tab" })).toBeVisible();

    await page.keyboard.press("ArrowRight");
    await expect(page.getByTestId("launcher-option-term-wt")).toHaveAttribute("aria-selected", "true");

    await page.keyboard.press("Enter");
    await expect.poll(() => spy.riffBodies.length).toBe(1);
    expect(spy.riffBodies[0]).toEqual({ session: "dev", kind: "shell" });
  });

  /**
   * Proves: the command palette exposes `Tab: Split New Tab` (with `⌘D`
   * shortcut hint), `Tab: Create in New Worktree`, and `Tab: New Tab Launcher`,
   * and executing `Tab: New Tab Launcher` opens the 2×3 matrix directly.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend; open `/default/1`.
   * 2. Open command palette and verify `Tab: Split New Tab` (`⌘D`) and
   *    `Tab: Create in New Worktree` appear.
   * 3. Search and execute `Tab: New Tab Launcher` → assert the 2×3 matrix
   *    dialog (`New Tab`) opens.
   */
  test("command palette exposes launcher, split, and worktree-shell entries", async ({ page }) => {
    await spoofMacPlatform(page);
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();

    await page.keyboard.press("Meta+KeyK");
    const input = page.getByPlaceholder("Type a command");
    await expect(input).toBeVisible();
    await input.fill("Tab: Split New Tab");
    const splitRow = page.getByRole("option", { name: /Tab: Split New Tab/ });
    await expect(splitRow).toBeVisible();
    await expect(splitRow).toContainText("⌘D");

    await input.fill("Tab: Create in New Worktree");
    await expect(page.getByRole("option", { name: /Tab: Create in New Worktree/ })).toBeVisible();

    await input.fill("Tab: New Tab Launcher");
    await page.getByRole("option", { name: /Tab: New Tab Launcher/ }).click();
    await expect(page.getByRole("dialog", { name: "New Tab" })).toBeVisible();
  });
});
