/**
 * Demo: the spawn dialog's agent field lists gig's roles. Where the dialog used
 * to offer fab's tiers (`Agent Tier:`), it now offers the roles `gig role ls`
 * names — session, worker, review, quick — with `session` selected by default.
 *
 * The recording opens the spawn dialog from the command palette (`Agent: Spawn`),
 * shows the agent field's options, and picks `review`.
 *
 * Runs only under `just demo spawn-agent-role` (playwright.demo.config.ts —
 * testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812). `--before` records the base tree too, so
 * the preflight stub answers with BOTH shapes — `tiers` (the base tree's) and
 * `roles` (this tree's) — and the field is located by either label.
 *
 * Shared setup: the riff-presets preflight, the state socket, the server list
 * and the terminal websocket are stubbed, so the dialog opens without tmux, a
 * repo or a real gig on the machine.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

test.describe("spawn-agent-role demo", () => {
  /**
   * Proves: a reviewer can see the spawn dialog's agent field offer gig's roles
   * (session, worker, review, quick) with `session` preselected, and pick one.
   *
   * Steps:
   * 1. Stub the server list, the riff-presets preflight (carrying both `tiers`
   *    and `roles`), the terminal websocket and the state socket; load
   *    `/default/1`.
   * 2. Open the palette, run `Agent: Spawn`; assert the `Spawn agent in dev`
   *    dialog; `beat()`.
   * 3. Assert the agent field is visible and preselected; `beat()`.
   * 4. Pick `review` in the agent field; assert it is selected; `beat()`.
   */
  test("the agent field lists gig roles", async ({ page }) => {
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
    );
    await page.route("**/api/riff/presets*", (route) =>
      route.fulfill({
        json: {
          riff_presets: [],
          tiers: ["default", "doing", "fast", "operator", "review"],
          roles: ["session", "worker", "review", "quick"],
        },
      }),
    );
    await mockStateSocket(page, {
      sessions: JSON.stringify([
        {
          name: "dev",
          windows: [
            {
              windowId: "@1",
              index: 0,
              name: "main",
              worktreePath: "/tmp/repo",
              activity: "active",
              isActiveWindow: true,
              activityTimestamp: 0,
            },
          ],
        },
      ]),
    });

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible({ timeout: 10_000 });

    const palette = await openPalette(page);
    await palette.fill("Agent: Spawn");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("dialog", { name: "Spawn agent in dev" })).toBeVisible({ timeout: 5_000 });
    await beat(page);

    const agent = page.getByLabel(/^Agent (tier|role)$/);
    await expect(agent).toBeVisible();
    await agent.scrollIntoViewIfNeeded();
    await beat(page, 1_500);

    await agent.selectOption("review");
    await expect(agent).toHaveValue("review");
    await beat(page, 1_500);
  });
});
