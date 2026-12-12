/**
 * Demo: multi-PR tab list across the sidebar row, row flyout card, PANE panel,
 * status bar, command palette, and mobile drawer/rail.
 *
 * Shared setup: seeds `hexokit-sidebar-section-pane = "true"` and mocks
 * `/api/servers` and `/ws/state` with a multi-PR tab (`swift-mink` `@1`) that
 * carries a primary open PR (`#1340`), a failing cross-repo open PR
 * (`fab-kit#512`), and three done PRs (`#1331` merged, `#1339` merged, `#1336`
 * closed). In the Before build only the scalar `prNumber`/`prUrl` is rendered;
 * in the After build the row and status bar render the red `+1` open-PR badge,
 * the PANE panel and flyout card render the indented PR list with `+3 done ▸`
 * expansion, and the command palette lists every PR.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const sessionsPayload = JSON.stringify([
  {
    name: "hexokit",
    sessionId: "$1",
    sessionPath: "/home/sahil/code/sahil87/hexokit",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "swift-mink",
        worktreePath: "/home/sahil/code/sahil87/hexokit",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentState: "idle",
        agentIdleDuration: "2m",
        fabChange: "261212-cvkd-multi-pr-tab-list",
        fabStage: "review",
        fabDisplayState: "active",
        prUrl: "https://github.com/sahil87/hexokit/pull/1340",
        prNumber: 1340,
        prState: "open",
        prChecks: "pending",
        prs: [
          {
            url: "https://github.com/sahil87/hexokit/pull/1340",
            number: 1340,
            state: "open",
            checks: "pending",
          },
          {
            url: "https://github.com/sahil87/fab-kit/pull/512",
            number: 512,
            repo: "fab-kit",
            state: "open",
            checks: "fail",
            review: "changes_requested",
          },
          {
            url: "https://github.com/sahil87/hexokit/pull/1331",
            number: 1331,
            state: "merged",
          },
          {
            url: "https://github.com/sahil87/hexokit/pull/1339",
            number: 1339,
            state: "merged",
          },
          {
            url: "https://github.com/sahil87/hexokit/pull/1336",
            number: 1336,
            state: "closed",
          },
        ],
        panes: [
          {
            paneId: "%1",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit",
            command: "claude",
            isActive: true,
            gitBranch: "261212-cvkd-multi-pr-tab-list",
          },
          {
            paneId: "%2",
            paneIndex: 1,
            cwd: "/home/sahil/code/sahil87/hexokit.worktrees/wt-2",
            command: "zsh",
            isActive: false,
            gitBranch: "261212-jgnd-pr-refresh-budget",
          },
        ],
      },
    ],
  },
]);

test.describe("multi-pr-tabs demo", () => {
  test("renders multi-PR badge, expandable flyout and PANE list, and palette entries", async ({
    page,
  }, info) => {
    const isMobile = info.project.name === "mobile";
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-sidebar-section-pane", "true");
    });
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
    );
    await page.route("**/api/boards", (route) =>
      route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
    );
    await page.route("**/api/servers", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
      }),
    );
    await mockStateSocket(page, { sessions: sessionsPayload });

    await page.goto(`/${SERVER}/1`);
    if (isMobile) {
      const toggle = page.getByRole("button", { name: "Toggle navigation" });
      await expect(toggle).toBeVisible({ timeout: 10_000 });
      if (!(await page.getByRole("dialog").isVisible())) {
        await toggle.click();
      }
    }

    await expect(page.getByTestId("register-output")).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_200);

    // Expand +3 done ▸ in the PANE panel when present (After build).
    const paneMore = page.getByTestId("pr-more-done");
    if ((await paneMore.count()) > 0) {
      await paneMore.click();
      await beat(page, 1_000);
    }

    if (!isMobile) {
      const row = page.locator("[role='treeitem'][data-window-id='@1']");
      await row.hover();
      const flyout = page.getByTestId("row-flyout-card");
      await expect(flyout).toBeVisible({ timeout: 5_000 });
      await beat(page, 1_000);

      const flyoutMore = page.getByTestId("row-flyout-pr-more-done");
      if ((await flyoutMore.count()) > 0) {
        await flyoutMore.click();
        await beat(page, 1_000);
      }
    }
  });
});
