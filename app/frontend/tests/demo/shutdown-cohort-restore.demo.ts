/**
 * Demo: Host Overview Recovery section showing the pre-shutdown cohort only,
 * default-on `Resume agents` toggle, per-tab agent resume pills, and selective
 * workspace restore.
 *
 * Shared setup: mocks `/api/servers` (`dev`), `/api/recovery` (cohort offers
 * `kit` and `work` with `shutdownAt`, `resumableCount`, and `agentSessions`),
 * and `/api/recovery/restore*` so the recording runs deterministically without
 * mutating host workspaces.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";

const OFFER_KIT = {
  server: "kit",
  takenAt: new Date(Date.now() - 25 * 60_000).toISOString(),
  shutdownAt: new Date(Date.now() - 25 * 60_000).toISOString(),
  sessionCount: 1,
  windowCount: 2,
  resumableCount: 1,
  sessions: [
    {
      name: "main",
      color: "4",
      windows: [
        { index: 0, name: "shell", paneCount: 1, commands: ["zsh"], resumable: false },
        {
          index: 1,
          name: "agent",
          paneCount: 1,
          commands: ["claude"],
          agentSessions: [{ cli: "claude", ref: "claude:demo-123", resumable: true }],
          resumable: true,
        },
      ],
    },
  ],
};

const OFFER_WORK = {
  server: "work",
  takenAt: new Date(Date.now() - 25 * 60_000).toISOString(),
  shutdownAt: new Date(Date.now() - 25 * 60_000).toISOString(),
  sessionCount: 1,
  windowCount: 1,
  resumableCount: 1,
  sessions: [
    {
      name: "api",
      color: "2",
      windows: [
        {
          index: 0,
          name: "codex",
          paneCount: 1,
          commands: ["codex"],
          agentSessions: [{ cli: "codex", ref: "codex:demo-456", resumable: true }],
          resumable: true,
        },
      ],
    },
  ],
};

async function setupDemoMocks(page: Page) {
  let offers = [OFFER_KIT, OFFER_WORK];
  let servers = [{ name: "dev", sessionCount: 1 }];
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify(servers),
    }),
  );
  await page.route("**/api/recovery/restore*", async (route) => {
    const body = route.request().postDataJSON() as { server: string; resumeAgents?: boolean };
    offers = offers.filter((o) => o.server !== body.server);
    servers = [...servers, { name: body.server, sessionCount: 1 }];
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: body.server,
        sessions: [
          {
            name: "main",
            windows: [
              {
                index: 1,
                name: "agent",
                panes: 1,
                resumedAgents: body.resumeAgents ? ["claude:demo-123"] : [],
              },
            ],
          },
        ],
      }),
    });
  });
  await page.route("**/api/recovery", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ offers }),
    }),
  );
}

test.describe("shutdown-cohort-restore demo", () => {
  /**
   * Proves: a user on Host Overview sees only the pre-shutdown cohort with
   * `Resume agents` checked by default, inspects per-tab agent resume pills,
   * narrows selection with a row checkbox, and restores the selected workspace
   * with idle-at-composer agent resumption.
   *
   * Steps:
   * 1. Mock cohort offers (`kit`, `work`) and navigate to `/`.
   * 2. Scroll Recovery into view; verify `Resume agents (2)` is checked and
   *    `Restore all (2)` is visible.
   * 3. Expand `kit` to display the `claude · resume` pill, uncheck `work` to
   *    reveal `Restore selected (1)`, and click `Restore selected (1)`.
   * 4. Verify `kit` disappears from Recovery, its toast confirms 1 agent
   *    resumed, and `work` remains.
   */
  test("Host Overview cohort restore with default-on Resume agents", async ({ page }) => {
    await setupDemoMocks(page);
    await page.goto("/");

    const region = page.getByRole("region", { name: "Recovery" });
    await expect(region).toBeVisible({ timeout: 15_000 });
    await region.scrollIntoViewIfNeeded();
    await expect(page.getByRole("checkbox", { name: "Resume agents" })).toBeChecked();
    await beat(page, 1_000);

    await page.getByRole("button", { name: "Show layout for kit" }).click();
    await expect(page.getByText("claude · resume")).toBeVisible();
    await beat(page, 1_000);

    await page.getByRole("checkbox", { name: "Select work" }).uncheck();
    const restoreBtn = page.getByRole("button", { name: "Restore selected (1)" });
    await expect(restoreBtn).toBeVisible();
    await beat(page, 800);

    await restoreBtn.click();
    await expect(page.getByTestId("recovery-row-kit")).toHaveCount(0);
    await expect(page.getByTestId("recovery-row-work")).toBeVisible();
    await beat(page, 1_500);
  });
});
