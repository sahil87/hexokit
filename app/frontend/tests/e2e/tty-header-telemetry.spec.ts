import { test, expect, type Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";
import { READY_TIMEOUT } from "./_ready";

// Mock the state and terminal sockets so a plain shell, an agent with
// context and speed, and a split layout exercise the same desktop route.
// Mobile keeps its own header treatment.

const SERVER = "default";

const sessionsPayload = JSON.stringify([
  {
    name: "shell",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "boot-shell",
        worktreePath: "/tmp/hexokit",
        activity: "active",
        isActiveWindow: true,
        paneCommand: "zsh",
        activityTimestamp: 0,
        panes: [
          {
            paneId: "%1",
            paneIndex: 0,
            cwd: "/tmp/hexokit",
            command: "zsh",
            isActive: true,
          },
        ],
      },
    ],
  },
  {
    name: "agent-pi",
    windows: [
      {
        windowId: "@2",
        index: 0,
        name: "riff-jade-mammoth",
        worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth",
        activity: "active",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentProvider: "pi",
        agentState: "active",
        note: "waiting on API review",
        contextUsage: {
          usedTokens: 86000,
          capacityTokens: 200000,
          percent: 43,
          tps: 68,
          model: "google-vertex/gemini-2.5-pro",
          effort: "medium",
          observedAt: "2026-12-12T12:00:00Z",
          agentSession: "pi:sess-2",
        },
        panes: [
          {
            paneId: "%2",
            gitBranch: "feature/long-name-which-must-never-push-controls-out-of-the-toolbar",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth",
            command: "node",
            agentProvider: "pi",
            isActive: true,
          },
        ],
      },
    ],
  },
  {
    name: "agent-claude",
    windows: [
      {
        windowId: "@3",
        index: 0,
        name: "worker-claude",
        worktreePath: "/tmp/gone",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentProvider: "claude",
        agentState: "waiting",
        agentIdleDuration: "2m",
        layout: "h(tty,web)",
        webTabs: ["https://example.com"],
        webActive: 1,
        contextUsage: {
          usedTokens: 178000,
          capacityTokens: 200000,
          percent: 89,
          model: "claude-opus-4-6-20250929",
          effort: "high",
          observedAt: "2026-12-12T12:00:00Z",
          agentSession: "claude:sess-3",
        },
        panes: [
          { paneId: "%31", paneIndex: 0, cwd: "/tmp/hexokit", command: "zsh", isActive: false },
          {
            paneId: "%32",
            paneIndex: 1,
            cwd: "/tmp/gone",
            command: "claude",
            agentProvider: "claude",
            isActive: true,
            cwdMissing: true,
          },
          { paneId: "%33", paneIndex: 2, cwd: "/tmp/hexokit", command: "zsh", isActive: false },
        ],
      },
    ],
  },
]);

async function installMocks(page: Page) {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 3 }]),
    }),
  );
  await mockStateSocket(page, { sessions: sessionsPayload });
}

test.describe("tty tile header — Option B & pane/agent telemetry (desktop)", () => {
  test.beforeEach(async ({ page }) => {
    await installMocks(page);
  });

  /**
   * Proves: plain shells get a single identity without empty agent controls.
   * Steps:
   * 1. Open the shell fixture and check the unified tab and short folder.
   * 2. Check that neither an empty details button nor a second header exists.
   */
  test("shows one terminal identity on a plain shell", async ({ page }) => {
    await page.goto(`/${SERVER}/1`);
    const header = page.getByTestId("minimal-terminal-heading");
    await expect(header).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(header.getByTestId("status-cli-icon")).toHaveAttribute("data-cli", "terminal");
    await expect(header).toContainText("Terminal");
    await expect(header).toContainText("hexokit");
    await expect(header).not.toContainText("/tmp");
    await expect(header.getByRole("button", { name: /Agent details/ })).toHaveCount(0);
    await expect(page.getByTestId("tty-hdr-telemetry")).toHaveCount(0);
  });

  /**
   * Proves: solo Row 2 displays model + effort and the full `[bar] % · tokens · t/s`
   * context readout at wide desktop widths, opens Agent details via keyboard,
   * and folds progressively across narrower desktop widths without overflowing
   * Row 2 or pushing pane controls out of the bar.
   * Steps:
   * 1. Open `@2` at 1440×800 and assert `[Pi · gemini-2.5-pro · medium]`, `tty-hdr-ctx-bar`, `43%`, `86k/200k`, `68t/s`, branch, and folder are visible.
   * 2. Open Agent details with Enter, verify full telemetry values, and dismiss with Escape restoring focus.
   * 3. Narrow viewport through 1024, 800, 680, and 640px and assert `43%`, `pane-segment`, 36px header height, and zero horizontal overflow hold at every width.
   */
  test("agent details and context fit at desktop and narrow widths", async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 800 });
    await page.goto(`/${SERVER}/2`);
    const bar = page.getByRole("banner");
    const header = page.getByTestId("minimal-terminal-heading");
    await expect(header).toBeVisible({ timeout: READY_TIMEOUT });
    const button = header.getByRole("button", { name: "Agent details: Pi" });
    const model = button.getByText(/gemini-2.5-pro/);
    await expect(model).toBeVisible();
    await expect(button).toContainText("medium");
    await expect(header.getByTestId("tty-hdr-ctx-bar")).toBeVisible();
    await expect(header.getByTestId("tty-hdr-ctx")).toContainText("43%");
    await expect(header.getByTestId("tty-hdr-ctx-tokens")).toHaveText("86k/200k");
    await expect(header.getByTestId("tty-hdr-ctx-tps")).toHaveText("68t/s");
    await expect(header.getByRole("button", { name: "Copy git branch" })).toContainText("feature/");
    await expect(header.getByRole("button", { name: "Copy working directory path" })).toContainText("jade-mammoth");
    await button.press("Enter");
    const details = page.getByRole("dialog", { name: "Agent details" });
    for (const text of ["gemini-2.5-pro", "medium", "43%", "86k / 200k", "68 tok/s"]) {
      await expect(details).toContainText(text);
    }
    await page.keyboard.press("Escape");
    await expect(details).toBeHidden();
    await expect(button).toBeFocused();
    for (const width of [1024, 800, 680, 640]) {
      await page.setViewportSize({ width, height: 800 });
      await expect(header.getByText("43%")).toBeVisible();
      await expect(bar.getByTestId("pane-segment")).toBeVisible();
      await expect(page.locator("header")).toHaveCSS("height", "36px");
      await expect.poll(() => bar.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
    }
    await expect(model).toBeHidden();
    await expect(header.getByRole("button", { name: "Agent usage details: Pi" })).toBeVisible();
    expect(await header.getByRole("button", { name: /^Rename tab / }).evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true);
  });

  /**
   * Proves: Conditional alerts and high-severity states render properly on the
   * split tty tile header (Proper Case `Claude`, yellow `waiting 2m`, red `89%`
   * context with pill bar + `178k/200k` when wide and clean folding at 50/50
   * 1280px, `2/3` pane ordinal, no duplicated `tty-hdr-cwd` folder path —
   * deleted directory stays visible in Row 2) and right-side verb buttons +
   * trailing `▾` (`More terminal actions`) stay uncrushed (>=24px) and inside
   * the tile bounding box in a 50/50 split.
   *
   * Steps:
   * 1. Navigate to `@3` (waiting Claude agent, 89% context, 2/3 panes, cwdMissing, `h(tty,web)` split) at 1280×800.
   * 2. Assert both `surface-tile-tty` and `surface-tile-web` are visible (real 2-tile split) and Row 2 delegates agent telemetry to the tile.
   * 3. Assert Proper Case `Claude`, `waiting 2m`, `89%` (right-aligned before `pane-segment`), `2/3`, no `tty-hdr-cwd` on the split tile header, and Row 2 shows `deleted`.
   * 4. Assert every right-side verb button (including trailing `▾`) has rendered width >= 24px and stays within the tty tile's right edge, and `▾` exposes `Find in terminal`.
   * 5. Widen to 1760×800 so the 50/50 tty tile crosses the 720px threshold and assert `tty-hdr-ctx-bar` and `178k/200k` render inline symmetrically with solo Row 2.
   */
  test("surfaces waiting state, high context warning, multi-pane ordinal, and shared TTY ▾ menu without clipping split verbs", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`/${SERVER}/3`);
    const ttyTile = page.getByTestId("surface-tile-tty");
    await expect(ttyTile).toBeVisible();
    await expect(page.getByTestId("surface-tile-web")).toBeVisible();

    const header = ttyTile.locator("> div").first();
    await expect(header.getByTestId("status-cli-icon")).toHaveAttribute("data-cli", "claude");
    await expect(header).toContainText("Claude");
    await expect(header.getByTestId("tty-hdr-state")).toHaveText("waiting 2m");
    await expect(header.getByTestId("tty-hdr-model")).toContainText("opus-4-6");
    await expect(header.getByTestId("tty-hdr-ctx")).toContainText("89%");
    await expect(header.getByTestId("tty-hdr-panes")).toHaveText("2/3");
    await expect(header.getByTestId("tty-hdr-cwd")).toHaveCount(0);
    await expect(page.getByTestId("minimal-terminal-heading")).toContainText("deleted");
    await expect(page.getByTestId("minimal-terminal-heading").getByTestId("tty-hdr-ctx")).toHaveCount(0);
    await assertHeaderVerbsWithinBounds(ttyTile, header, 6);
    await header.getByRole("button", { name: "More terminal actions" }).click();
    const ttyMenu = page.getByRole("menu", { name: "More terminal actions" });
    await expect(ttyMenu.getByRole("menuitem", { name: "Find in terminal" })).toBeVisible();
    await page.keyboard.press("Escape");

    // Wide split tile (>= 720px) shows the full pill progress bar + token ratio.
    await page.setViewportSize({ width: 1760, height: 800 });
    await expect(header.getByTestId("tty-hdr-ctx-bar")).toBeVisible();
    await expect(header.getByTestId("tty-hdr-ctx-tokens")).toHaveText("178k/200k");
  });
});

async function assertHeaderVerbsWithinBounds(
  ttyTile: ReturnType<Page["getByTestId"]>,
  header: ReturnType<ReturnType<Page["getByTestId"]>["locator"]>,
  minButtons = 5,
) {
  const tileBox = await ttyTile.boundingBox();
  expect(tileBox).not.toBeNull();
  const buttons = header.getByRole("button");
  const count = await buttons.count();
  expect(count).toBeGreaterThanOrEqual(minButtons);
  for (let i = 0; i < count; i++) {
    const box = await buttons.nth(i).boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(23.5);
    expect(box!.x + box!.width).toBeLessThanOrEqual(tileBox!.x + tileBox!.width + 0.5);
  }
}

test.describe("tty tile header — mobile unaffected", () => {
  test.use({ hasTouch: true, viewport: { width: 375, height: 812 } });

  test.beforeEach(async ({ page }) => {
    await installMocks(page);
  });

  /**
   * Proves: Mobile viewports continue to suppress desktop tile headers and
   * render no tty header telemetry elements.
   *
   * Steps:
   * 1. Navigate to `@2` on a 375×812 touch viewport.
   * 2. Assert the tty tile is visible and no `tty-hdr-state` / `tty-hdr-model` / `tty-hdr-ctx` elements exist.
   */
  test("renders no tile header telemetry on mobile", async ({ page }) => {
    await page.goto(`/${SERVER}/2`);
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();
    await expect(page.getByTestId("tty-hdr-state")).toHaveCount(0);
    await expect(page.getByTestId("tty-hdr-model")).toHaveCount(0);
    await expect(page.getByTestId("tty-hdr-ctx")).toHaveCount(0);
    await expect(page.getByTestId("tty-hdr-cwd")).toHaveCount(0);
  });
});
