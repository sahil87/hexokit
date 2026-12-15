/**
 * Records Before (PR #1397 single-pip) vs After (two-tier 4x4 circular LED
 * dot-matrix Execution badges + R1 rightmost aligned green unread rail) on
 * desktop and mobile viewports.
 *
 * Uses mocked /ws/state snapshots so the exact 5 execution states (working,
 * waiting, failed, idle, unknown) + multi-PR rows (+2, +3 failing, 0 PR) +
 * live background result deliveries (unread) + tab-click read clearing replay
 * deterministically on both builds.
 */
import { beat, expect, test } from "./_demo";
import { emitSessions, mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

function makeWindows(resultRev: string) {
  return [
    {
      windowId: "@1",
      index: 0,
      name: "main-editor",
      worktreePath: "/tmp/main",
      activity: "idle",
      isActiveWindow: true,
      activityTimestamp: 0,
      agentProvider: "claude",
      agentState: "idle",
      prNumber: 1397,
      prUrl: "https://github.com/sahil87/hexokit/pull/1397",
      prState: "open",
      prChecks: "pass",
      panes: [
        {
          paneId: "%1",
          paneIndex: 0,
          cwd: "/tmp/main",
          command: "claude",
          isActive: true,
          agentProvider: "claude",
          agentSessionRef: "s-1",
          agentResultId: "base-1",
        },
      ],
    },
    {
      windowId: "@2",
      index: 1,
      name: "auth-refactor",
      worktreePath: "/tmp/auth",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentProvider: "codex",
      agentState: "idle",
      agentFailed: true,
      prNumber: 1401,
      prUrl: "https://github.com/sahil87/hexokit/pull/1401",
      prState: "open",
      prChecks: "fail",
      panes: [
        {
          paneId: "%2",
          paneIndex: 0,
          cwd: "/tmp/auth",
          command: "codex",
          isActive: true,
          agentProvider: "codex",
          agentSessionRef: "s-2",
          agentResultId: resultRev,
        },
      ],
    },
    {
      windowId: "@3",
      index: 2,
      name: "multi-pr-stack",
      worktreePath: "/tmp/stack",
      activity: "active",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentProvider: "claude",
      agentState: "active",
      prNumber: 1402,
      prUrl: "https://github.com/sahil87/hexokit/pull/1402",
      prState: "open",
      prChecks: "pass",
      prs: [
        { url: "https://github.com/sahil87/hexokit/pull/1402", number: 1402, state: "open", checks: "pass" },
        { url: "https://github.com/sahil87/hexokit/pull/1403", number: 1403, state: "open", checks: "pass" },
        { url: "https://github.com/sahil87/hexokit/pull/1404", number: 1404, state: "open", checks: "pass" },
      ],
      panes: [
        {
          paneId: "%3",
          paneIndex: 0,
          cwd: "/tmp/stack",
          command: "claude",
          isActive: true,
          agentProvider: "claude",
          agentSessionRef: "s-3",
          agentResultId: resultRev,
        },
      ],
    },
    {
      windowId: "@4",
      index: 3,
      name: "deploy-migration",
      worktreePath: "/tmp/deploy",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentProvider: "pi",
      agentState: "waiting",
      agentIdleDuration: "2m",
      panes: [
        {
          paneId: "%4",
          paneIndex: 0,
          cwd: "/tmp/deploy",
          command: "pi",
          isActive: true,
          agentProvider: "pi",
          agentSessionRef: "s-4",
          agentResultId: resultRev,
        },
      ],
    },
    {
      windowId: "@5",
      index: 4,
      name: "cross-repo-ci",
      worktreePath: "/tmp/ci",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentProvider: "claude",
      agentState: "idle",
      prNumber: 1405,
      prUrl: "https://github.com/sahil87/hexokit/pull/1405",
      prState: "open",
      prChecks: "pending",
      prs: [
        { url: "https://github.com/sahil87/hexokit/pull/1405", number: 1405, state: "open", checks: "pending" },
        { url: "https://github.com/sahil87/hexokit/pull/1406", number: 1406, state: "open", checks: "fail" },
        { url: "https://github.com/sahil87/hexokit/pull/1407", number: 1407, state: "open", checks: "pass" },
        { url: "https://github.com/sahil87/hexokit/pull/1408", number: 1408, state: "open", checks: "pass" },
      ],
      panes: [
        {
          paneId: "%5",
          paneIndex: 0,
          cwd: "/tmp/ci",
          command: "claude",
          isActive: true,
          agentProvider: "claude",
          agentSessionRef: "s-5",
          agentResultId: resultRev,
        },
      ],
    },
    {
      windowId: "@6",
      index: 5,
      name: "shared-daemon",
      worktreePath: "/tmp/daemon",
      activity: "idle",
      isActiveWindow: false,
      activityTimestamp: 0,
      agentProvider: "codex",
      panes: [
        {
          paneId: "%6",
          paneIndex: 0,
          cwd: "/tmp/daemon",
          command: "codex",
          isActive: true,
          agentProvider: "codex",
        },
      ],
    },
  ];
}

test("two-tier execution matrix and aligned unread rail", async ({ page }, info) => {
  test.setTimeout(60_000);
  const mobile = info.project.name === "mobile";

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
  await mockStateSocket(page, {
    sessions: JSON.stringify([{ name: "hexokit", windows: makeWindows("r1") }]),
  });

  await page.goto(`/${SERVER}/1`);
  if (mobile) {
    const toggle = page.getByRole("button", { name: "Toggle navigation" });
    await expect(toggle).toBeVisible({ timeout: 10_000 });
    await toggle.click();
  }
  const nav = page.getByRole("navigation", { name: "Groups" });
  await expect(nav.getByText("auth-refactor")).toBeVisible({ timeout: 10_000 });
  await beat(page, 1_500);

  // Deliver new background results on @2 (failed), @3 (working +2), @4 (waiting, 0 PR), @5 (idle +3).
  emitSessions(SERVER, JSON.stringify([{ name: "hexokit", windows: makeWindows("r2") }]));
  await beat(page, 2_500);

  // Click @2 ("auth-refactor", failed + unread) -> clears green unread while preserving red failure!
  await nav.getByText("auth-refactor").click();
  if (mobile) {
    await beat(page, 800);
    await page.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(nav.getByText("auth-refactor")).toBeVisible({ timeout: 5_000 });
  }
  await beat(page, 1_500);

  // Click @3 ("multi-pr-stack", working) -> verifies transparent badge cutout over selected row highlight!
  await nav.getByText("multi-pr-stack").click();
  if (mobile) {
    await beat(page, 800);
    await page.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(nav.getByText("multi-pr-stack")).toBeVisible({ timeout: 5_000 });
  }
  await beat(page, 1_500);

  // On After, open Settings → Appearance and cycle Status badge styles (Hexagon → 4×4 matrix → 3×3 matrix → Hexagon).
  if (process.env.DEMO_VARIANT !== "before") {
    const settingsBtn = page.getByRole("button", { name: "Open settings" });
    if (await settingsBtn.isVisible()) {
      await settingsBtn.click();
      await page.getByRole("tab", { name: "Appearance" }).click();
      const group = page.getByRole("group", { name: "Status badge style" });
      await expect(group).toBeVisible({ timeout: 5_000 });
      await beat(page, 1_000);
      await group.getByRole("button", { name: "4×4 matrix" }).click();
      await beat(page, 1_000);
      await group.getByRole("button", { name: "3×3 matrix" }).click();
      await beat(page, 1_000);
      await group.getByRole("button", { name: "Hexagon" }).click();
      await beat(page, 1_000);
    }
  }
});
