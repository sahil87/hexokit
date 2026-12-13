import { test, expect, type Page } from "@playwright/test";
import { mockStateSocket } from "./_state-socket-mock";

// Fully mocked (no tmux/gh) — injects `/api/servers` and `/ws/state` via
// `page.route` and `mockStateSocket`, with `/ws/terminals` stubbed to a no-op
// WebSocket and `**/api/windows/*/select*` returning 200. Exercises the desktop
// `tty` tile header's Option B leading slot (`StatusDot` replaces the duplicate
// `>_` surface glyph), Proper Case agent label, Hybrid passive pane/agent
// telemetry strip (`state`, `mdl`, `ctx`, conditional `panes` / `note`),
// right-aligned short-form `cwd` with folder icon + unified deleted-worktree
// state, live width-based priority folding, and mobile non-regression (mobile
// renders no tile header chrome).
//
// Shared setup: one server `default` with three sessions (each window marked
// `isActiveWindow: true` so route navigation does not bounce):
//   - `@1` plain active shell (`zsh`, no agent) — verifies single `>_` icon,
//     `Terminal · zsh · flowing`, and right-aligned `cwd`
//   - `@2` active Pi agent (`google-vertex/gemini-2.5-pro`, `medium` effort,
//     43% · 86k/200k · 68t/s, note, home-prefixed worktree cwd) — verifies
//     Proper Case `Pi` label, full Hybrid telemetry + right-aligned `cwd` at
//     desktop width, width-based priority folding (including `cwd` below 680px),
//     and unclipped right-side verb buttons in narrowed layouts
//   - `@3` waiting Claude agent (`claude-opus-4-6`, `high` effort, 89% red
//     context, 2/3 panes, `cwdMissing: true`, split layout `h(tty,web)`) —
//     verifies waiting/red hues, multi-pane ordinal, unified right-aligned red
//     deleted `cwd` (exempt from the <680px fold), and that all right-side verb
//     buttons remain >=24px wide and within the tile bounding box in a 50/50
//     desktop split
//
// No host-global state is mutated.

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
   * Proves: A plain-shell tty window renders a single terminal icon via
   * StatusDot (no duplicate `>_` text glyph), the `Terminal` label, shell
   * output telemetry, and the right-aligned `cwd` readout with no agent-only
   * segments.
   *
   * Steps:
   * 1. Navigate to `@1` (plain active `zsh` shell) at 1280×800 desktop viewport.
   * 2. Assert the tty tile header carries one `status-cli-icon` with `data-cli="terminal"` and no `>_` text.
   * 3. Assert the leading label reads `Terminal`, `tty-hdr-state` reads `zsh · flowing`, and right-aligned `tty-hdr-cwd` shows `hexokit`.
   * 4. Assert model, context, multi-pane, cwd-deleted, and note elements are absent.
   */
  test("renders single terminal icon without duplicate >_ on plain shell", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`/${SERVER}/1`);
    const ttyTile = page.getByTestId("surface-tile-tty");
    await expect(ttyTile).toBeVisible();

    const header = ttyTile.locator("> div").first();
    await expect(header.getByTestId("status-cli-icon")).toHaveAttribute("data-cli", "terminal");
    await expect(header).not.toContainText(">_");
    await expect(header).toContainText("Terminal");
    await expect(header.getByTestId("tty-hdr-state")).toHaveText("zsh · flowing");
    await expect(header.getByTestId("tty-hdr-cwd")).toBeVisible();
    await expect(header.getByTestId("tty-hdr-cwd-base")).toHaveText("hexokit");
    await expect(header.getByTestId("tty-hdr-model")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-ctx")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-panes")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-cwd-deleted")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-note")).toHaveCount(0);
  });

  /**
   * Proves: An active agent tty window displays its Proper Case CLI name,
   * passive Hybrid telemetry (`state`, `mdl`, `ctx` with bar/tokens/tps, and
   * `note`), right-aligned basename-first `cwd` with folder icon, and folds
   * lower-priority segments (including `cwd` below 680px) cleanly as viewport
   * width narrows.
   *
   * Steps:
   * 1. Navigate to `@2` (`pi` active agent with model, effort, context, t/s, note, worktree cwd) at 1280×800.
   * 2. Assert no `>_` text glyph, Proper Case `Pi` label, all Hybrid telemetry testids, and right-aligned `tty-hdr-cwd` (`~/code/sahil87/hexokit.worktrees/` + `jade-mammoth`) positioned right of telemetry and left of verbs.
   * 3. Assert telemetry and `cwd` spans include zero `<button>` elements (passive, drag-safe).
   * 4. Narrow the viewport to 680×800 so the tty tile narrows below fold thresholds and verify `note`, `cwd`, and `t/s` fold away while state/context stay visible and right-side verbs remain within bounds.
   */
  test("renders Proper Case agent telemetry and folds lower-priority segments as width narrows", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`/${SERVER}/2`);
    const ttyTile = page.getByTestId("surface-tile-tty");
    await expect(ttyTile).toBeVisible();

    const header = ttyTile.locator("> div").first();
    await expect(header.getByTestId("status-cli-icon")).toHaveAttribute("data-cli", "pi");
    await expect(header).not.toContainText(">_");
    await expect(header).toContainText("Pi");
    await expect(header.getByTestId("tty-hdr-state")).toHaveText("active");
    await expect(header.getByTestId("tty-hdr-model")).toContainText("gemini-2.5-pro");
    await expect(header.getByTestId("tty-hdr-model")).toContainText("medium");
    await expect(header.getByTestId("tty-hdr-model")).toHaveAttribute("title", "google-vertex/gemini-2.5-pro · medium");
    await expect(header.getByTestId("tty-hdr-ctx")).toContainText("43%");
    await expect(header.getByTestId("tty-hdr-ctx-bar")).toBeVisible();
    await expect(header.getByTestId("tty-hdr-ctx-tokens")).toHaveText("86k/200k");
    await expect(header.getByTestId("tty-hdr-ctx-tps")).toHaveText("68t/s");
    await expect(header.getByTestId("tty-hdr-note")).toHaveText("waiting on API review");

    const cwd = header.getByTestId("tty-hdr-cwd");
    await expect(cwd).toBeVisible();
    await expect(cwd).toHaveAttribute(
      "title",
      "/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth",
    );
    await expect(header.getByTestId("tty-hdr-cwd-parent")).toHaveText("~/code/sahil87/hexokit.worktrees/");
    await expect(header.getByTestId("tty-hdr-cwd-base")).toHaveText("jade-mammoth");
    const telemetryBox = await header.getByTestId("tty-hdr-telemetry").boundingBox();
    const cwdBox = await cwd.boundingBox();
    const firstVerbBox = await header.getByRole("button").first().boundingBox();
    expect(telemetryBox && cwdBox && firstVerbBox).toBeTruthy();
    expect(cwdBox!.x).toBeGreaterThan(telemetryBox!.x + telemetryBox!.width);
    expect(cwdBox!.x + cwdBox!.width).toBeLessThan(firstVerbBox!.x);

    // Telemetry and cwd stay strictly passive (no buttons inside telemetry/cwd nodes).
    await expect(header.getByTestId("tty-hdr-model").locator("button")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-ctx").locator("button")).toHaveCount(0);
    await expect(cwd.locator("button")).toHaveCount(0);

    // Narrow viewport (desktop breakpoint >= 640px, sidebar open → tile ~440px wide):
    // note, cwd (<680px), and t/s fold away while state + ctx% remain, and all
    // right-side verb buttons remain >=24px wide and strictly inside the tile's right edge.
    await page.setViewportSize({ width: 680, height: 800 });
    await expect(header.getByTestId("tty-hdr-note")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-cwd")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-ctx-tps")).toHaveCount(0);
    await expect(header.getByTestId("tty-hdr-state")).toHaveText("active");
    await expect(header.getByTestId("tty-hdr-ctx")).toContainText("43%");
    await assertHeaderVerbsWithinBounds(ttyTile, header);
  });

  /**
   * Proves: Conditional alerts and high-severity states render properly on the
   * tty tile header (Proper Case `Claude`, yellow `waiting 2m`, red `89%`
   * context, `2/3` pane ordinal, and unified right-aligned red deleted `cwd`
   * exempt from the <680px fold) and right-side verb buttons (Find, Export,
   * Split H/V, Close pane, Pop out, Expand, Close) stay uncrushed (>=24px) and
   * inside the tile bounding box in a 50/50 split.
   *
   * Steps:
   * 1. Navigate to `@3` (waiting Claude agent, 89% context, 2/3 panes, cwdMissing, `h(tty,web)` split) at 1280×800.
   * 2. Assert both `surface-tile-tty` and `surface-tile-web` are visible (real 2-tile split).
   * 3. Assert Proper Case `Claude`, `waiting 2m`, `89%`, `2/3`, and unified right-aligned `tty-hdr-cwd` + `tty-hdr-cwd-deleted` (`deleted`) remain visible even in the ~515px split tile.
   * 4. Assert every right-side verb button (Find, Export, Split H/V, Close pane, Pop out, Expand, Close) has rendered width >= 24px and stays within the tty tile's right edge.
   */
  test("surfaces waiting state, high context warning, multi-pane ordinal, and unified deleted cwd without clipping split verbs", async ({ page }) => {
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
    await expect(header.getByTestId("tty-hdr-cwd")).toBeVisible();
    await expect(header.getByTestId("tty-hdr-cwd-base")).toHaveText("gone");
    await expect(header.getByTestId("tty-hdr-cwd-deleted")).toHaveText("deleted");
    await assertHeaderVerbsWithinBounds(ttyTile, header, 8);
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
