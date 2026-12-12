/**
 * Demo: unified `run` (`pi · active`, `claude · waiting 2m`), `mdl`
 * (`gemini-4-argon · high`, `opus-4-6 · high`), and `ctx` (`39% · 388k/1M ·
 * 9t/s`, `85% · 170k/200k · 92t/s`) register rows in the sidebar PANE section
 * across desktop and mobile viewports.
 *
 * Shared setup: seeds `hexokit-sidebar-section-pane = "true"` and mocks
 * `/api/servers` and `/ws/state` with two agent sessions (`api/@1` running pi
 * on `google-vertex/gemini-4-argon` with `high` effort at 39% occupancy,
 * `exhausted/@2` running claude on `claude-opus-4-6` with `high` effort at 85%
 * red-threshold occupancy, each with `isActiveWindow: true` so neither route
 * reverts after the switch overlay window). Navigates to `@1` then `@2`
 * (opening the mobile navigation drawer only when not already open) so Before
 * shows separate `out`/`agt` rows without `mdl`, and After shows the unified
 * `run` row and `mdl ✦ <short-model> · <effort>` above `ctx`.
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
        name: "riff-mpt-p1",
        worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/mpt-p1",
        activity: "active",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentState: "active",
        agentProvider: "pi",
        contextUsage: {
          usedTokens: 388000,
          capacityTokens: 1000000,
          percent: 39,
          tps: 9.2,
          model: "google-vertex/gemini-4-argon",
          effort: "high",
          observedAt: "2026-12-12T05:07:46Z",
          agentSession: "pi:sess-1",
        },
        fabChange: "261212-12r9-pane-run-and-model-rows",
        fabStage: "apply",
        fabDisplayState: "active",
        panes: [
          {
            paneId: "%47",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/mpt-p1",
            command: "node",
            agentProvider: "pi",
            isActive: true,
            gitBranch: "261212-12r9-pane-run-and-model-rows",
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
        agentProvider: "claude",
        contextUsage: {
          usedTokens: 170000,
          capacityTokens: 200000,
          percent: 85,
          tps: 92.1,
          model: "claude-opus-4-6-20250929",
          effort: "high",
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
            agentProvider: "claude",
            isActive: true,
            gitBranch: "261212-q983-pane-context-stats-backend",
          },
        ],
      },
    ],
  },
]);

test.describe("pane-context-row demo", () => {
  test("shows run, mdl, and ctx register rows in normal and high-occupancy states", async ({ page }, info) => {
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
      await expect(page.getByTestId("register-context")).toBeVisible({ timeout: 10_000 });
      await beat(page, 1_500);
    }
  });
});
