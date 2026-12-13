/**
 * Demo: Right-aligned basename-first `cwd` with 12px folder icon in the
 * desktop `tty` tile header, plus unified deleted-worktree state.
 *
 * Shared setup: mocks `/api/servers` and `/ws/state` with three windows:
 *   - `@1` plain `zsh` shell in `/home/sahil/code/sahil87/hexokit` — Before
 *     shows empty right rail; After shows right-aligned `~/code/sahil87/hexokit`
 *     with folder icon
 *   - `@2` active Pi agent in `/home/sahil/code/sahil87/hexokit.worktrees/jade-mammoth` —
 *     Before shows telemetry on the left and empty right rail; After balances
 *     the header with right-aligned `…/hexokit.worktrees/jade-mammoth`
 *   - `@3` waiting Claude agent with `cwdMissing: true` — Before shows a
 *     left-side red `cwd deleted` pill; After unifies it into the right-aligned
 *     red `cwd` slot with an inline `deleted` tag
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const sessionsPayload = JSON.stringify([
  {
    name: "shell",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "hexokit-shell",
        worktreePath: "/home/sahil/code/sahil87/hexokit",
        activity: "idle",
        isActiveWindow: true,
        paneCommand: "zsh",
        activityTimestamp: 0,
        panes: [
          {
            paneId: "%1",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit",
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
        contextUsage: {
          usedTokens: 86000,
          capacityTokens: 200000,
          percent: 43,
          tps: 68,
          model: "google-vertex/gemini-2.5-pro",
          effort: "medium",
          observedAt: "2026-12-13T00:00:00Z",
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
        name: "worker-deleted",
        worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/archived-branch",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentProvider: "claude",
        agentState: "waiting",
        agentIdleDuration: "2m",
        contextUsage: {
          usedTokens: 178000,
          capacityTokens: 200000,
          percent: 89,
          model: "claude-opus-4-6-20250929",
          effort: "high",
          observedAt: "2026-12-13T00:00:00Z",
          agentSession: "claude:sess-3",
        },
        panes: [
          { paneId: "%31", paneIndex: 0, cwd: "/home/sahil/code/sahil87/hexokit", command: "zsh", isActive: false },
          {
            paneId: "%32",
            paneIndex: 1,
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/archived-branch",
            command: "claude",
            agentProvider: "claude",
            isActive: true,
            cwdMissing: true,
          },
        ],
      },
    ],
  },
]);

test.describe("tty-header-right-cwd demo", () => {
  test("walks shell, active Pi agent, and deleted-worktree Claude agent headers", async ({ page }) => {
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

    for (const winSegment of ["1", "2", "3"]) {
      await page.goto(`/${SERVER}/${winSegment}`);
      await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 10_000 });
      await beat(page, 1_500);
    }
  });
});
