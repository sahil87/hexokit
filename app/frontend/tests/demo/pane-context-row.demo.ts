/**
 * Demo: single-line `ctx` register row (`43% · 86k/200k · 68t/s` and `85% ·
 * 170k/200k · 92t/s`) in the sidebar PANE section across desktop and mobile
 * viewports.
 *
 * Shared setup: seeds `hexokit-sidebar-section-pane = "true"` and mocks
 * `/api/servers` and `/ws/state` with two agent sessions (`api/@1` normal 43%
 * occupancy, `exhausted/@2` high 85% red-threshold occupancy, each with
 * `isActiveWindow: true` so neither route reverts after the switch overlay
 * window). Navigates to `@1` then `@2` (opening the mobile navigation drawer
 * only when not already open) so Before shows the PANE section without `ctx`
 * and After shows the `ctx` row in both states.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const sessionsPayload = JSON.stringify([
  {
    name: "api",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "worker-api",
        worktreePath: "/home/sahil/code/sahil87/hexokit",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentState: "idle",
        agentIdleDuration: "1m",
        contextUsage: {
          usedTokens: 86136,
          capacityTokens: 200000,
          percent: 43,
          tps: 68.4,
          model: "claude-opus-4-6",
          observedAt: "2026-12-12T05:07:46Z",
          agentSession: "claude:sess-1",
        },
        fabChange: "261212-fsu4-pane-panel-ctx-register-row",
        fabStage: "apply",
        fabDisplayState: "active",
        panes: [
          {
            paneId: "%1",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit",
            command: "claude",
            isActive: true,
            gitBranch: "261212-fsu4-pane-panel-ctx-register-row",
          },
        ],
      },
    ],
  },
  {
    name: "exhausted",
    windows: [
      {
        windowId: "@2",
        index: 0,
        name: "worker-exhausted",
        worktreePath: "/home/sahil/code/sahil87/hexokit",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentState: "waiting",
        agentIdleDuration: "2m",
        contextUsage: {
          usedTokens: 170000,
          capacityTokens: 200000,
          percent: 85,
          tps: 92.1,
          model: "claude-opus-4-6",
          observedAt: "2026-12-12T05:08:10Z",
          agentSession: "claude:sess-2",
        },
        fabChange: "261212-q983-pane-context-stats-backend",
        fabStage: "review",
        fabDisplayState: "ready",
        panes: [
          {
            paneId: "%2",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit",
            command: "claude",
            isActive: true,
            gitBranch: "261212-q983-pane-context-stats-backend",
          },
        ],
      },
    ],
  },
]);

test.describe("pane-context-row demo", () => {
  test("shows single-line ctx register row in normal and high-occupancy states", async ({ page }, info) => {
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
    });
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
    );
    await page.route("**/api/servers", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([{ name: SERVER, sessionCount: 2 }]),
      }),
    );
    await mockStateSocket(page, { sessions: sessionsPayload });

    for (const winSegment of ["1", "2"]) {
      await page.goto(`/${SERVER}/${winSegment}`);
      if (info.project.name === "mobile") {
        const toggle = page.getByRole("button", { name: "Toggle navigation" });
        await expect(toggle).toBeVisible({ timeout: 10_000 });
        if (!(await page.getByRole("dialog").isVisible())) {
          await toggle.click();
        }
      }
      await expect(page.getByTestId("register-output")).toBeVisible({ timeout: 10_000 });
      await beat(page, 1_500);
    }
  });
});
