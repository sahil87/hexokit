/**
 * Records Before (main) vs After for TTY context progress bar, token ratio, and
 * model/effort symmetry across both solo Row 2 (`TerminalHeading`) and split
 * TTY tile headers (`SurfaceLayout`):
 * 1. Solo TTY (`@1`, 25% · 253k/1M · 29t/s, `medium` effort): Before shows
 *    `Pi · gemini-4-neon` and `25% · 29 t/s`; After shows `Pi · gemini-4-neon · medium`
 *    and `[===-----] 25% · 253k/1M · 29t/s`, opening Agent details on click.
 * 2. Split TTY (`@2`, `h(tty,web)` with sidebar collapsed so the split TTY tile
 *    exceeds 720px; 89% · 178k/200k · 44t/s, `high` effort): After shows the
 *    matching red progress bar + `89% · 178k/200k · 44t/s` in the TTY tile
 *    header while Row 2 delegates telemetry cleanly.
 */
import { beat, expect, test } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const sessionsPayload = JSON.stringify([
  {
    name: "hexokit",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "glossy-thrush",
        worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/glossy-thrush",
        activity: "active",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentProvider: "pi",
        agentState: "active",
        contextUsage: {
          usedTokens: 253_000,
          capacityTokens: 1_000_000,
          percent: 25,
          tps: 29,
          model: "google-vertex/gemini-4-neon",
          effort: "medium",
          observedAt: "2026-12-17T08:50:00Z",
          agentSession: "pi:demo-1",
        },
        panes: [
          {
            paneId: "%1",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/glossy-thrush",
            command: "pi",
            agentProvider: "pi",
            gitBranch: "glossy-thrush",
            isActive: true,
          },
        ],
      },
      {
        windowId: "@2",
        index: 1,
        name: "worker-claude",
        worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/worker-claude",
        activity: "idle",
        isActiveWindow: false,
        activityTimestamp: 0,
        agentProvider: "claude",
        agentState: "waiting",
        agentIdleDuration: "2m",
        layout: "h(tty,web):62,38",
        webTabs: ["https://example.com"],
        webActive: 1,
        contextUsage: {
          usedTokens: 178_000,
          capacityTokens: 200_000,
          percent: 89,
          tps: 44,
          model: "claude-opus-4-6-20250929",
          effort: "high",
          observedAt: "2026-12-17T08:50:00Z",
          agentSession: "claude:demo-2",
        },
        panes: [
          {
            paneId: "%2",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/worker-claude",
            command: "claude",
            agentProvider: "claude",
            gitBranch: "worker-claude",
            isActive: true,
          },
        ],
      },
    ],
  },
]);

test("TTY context bar & header telemetry symmetry across solo Row 2 and split TTY tile", async ({ page }) => {
  const isDesktop = (page.viewportSize()?.width ?? 1280) >= 640;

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
  await mockStateSocket(page, { sessions: sessionsPayload });

  // 1. Solo TTY (Unified Row 2)
  await page.goto(`/${SERVER}/%401`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 15_000 });
  await beat(page, 1_100);

  if (isDesktop) {
    // Open Agent details popover from the usage pill
    await page.getByRole("button", { name: "Agent usage details: Pi" }).click();
    await expect(page.getByRole("dialog", { name: "Agent details" })).toBeVisible();
    await beat(page, 950);
    await page.keyboard.press("Escape");
    await beat(page, 400);

    // 2. Split TTY (`h(tty,web):62,38` with sidebar collapsed so the TTY tile is >720px)
    await page.getByRole("button", { name: "Toggle navigation" }).click();
    await beat(page, 350);
    await page.goto(`/${SERVER}/%402`);
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByTestId("surface-tile-web")).toBeVisible({ timeout: 15_000 });
    await beat(page, 1_200);

    await page.getByTestId("surface-tile-tty").getByRole("button", { name: "Agent usage details: Claude" }).click();
    await expect(page.getByRole("dialog", { name: "Agent details" })).toBeVisible();
    await beat(page, 950);
    await page.keyboard.press("Escape");
    await beat(page, 500);
  }
});
