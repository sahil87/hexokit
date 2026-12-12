/**
 * Demo: TTY tile header Option B (removing the duplicate `>_` terminal glyph)
 * and Hybrid passive pane/agent telemetry strip (`state`, `mdl`, `ctx` with
 * mini bar + tokens + t/s, multi-pane ordinal, `cwd deleted`, and tab `note`).
 *
 * Shared setup: mocks `/api/servers` and `/ws/state` with three windows:
 *   - `@1` plain active `zsh` shell — Before shows two `>_` icons
 *     (`>_ >_ Terminal`); After shows a single `>_` icon + `Terminal · zsh · flowing`
 *   - `@2` active Pi agent (`google-vertex/gemini-2.5-pro · medium`, 43% ·
 *     86k/200k · 68t/s, note) — Before shows `[Pi] >_ Terminal` + ~700px empty
 *     bar; After shows `[Pi] Pi · active | ✦ gemini-2.5-pro · medium | [bar]
 *     43% · 86k/200k · 68t/s | note`
 *   - `@3` waiting Claude agent (`claude-opus-4-6 · high`, 89% red context,
 *     2/3 panes, `cwdMissing: true`) — After shows waiting yellow state, red
 *     89% bar, `2/3`, and `cwd deleted`
 *
 * Desktop-only tile header chrome (`!mobile`), so the demo walks `@1` → `@2` →
 * `@3` on desktop (and visits `@2` on mobile to show no regression).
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
        name: "boot-shell",
        worktreePath: "/home/sahil/code/sahil87/hexokit",
        activity: "active",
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
        worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/gone",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentProvider: "claude",
        agentState: "waiting",
        agentIdleDuration: "2m",
        monitored: true,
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
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/gone",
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

test.describe("tty-header-telemetry demo", () => {
  test("walks plain shell, active Pi agent, and waiting high-ctx Claude agent headers", async ({ page }) => {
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
