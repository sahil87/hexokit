/**
 * Demo: a tab can carry its own agent preset. Its flyout card names the
 * effective preset and where it comes from (here the group's), the `Agent
 * preset…` row opens the same chooser a group has — `inherit` reads `uses
 * claude-codex (from group)` — picking a preset puts a marker on the tab row,
 * and `Tab: Clear Agent Preset` from the command palette removes it again.
 *
 * Runs only under `just demo tab-agent-preset` (playwright.demo.config.ts —
 * testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812; mobile uses the drawer and the status
 * rail instead of hover).
 *
 * Shared setup: everything the flow reads is stubbed in the browser. The
 * stateful `_gig-stub` supplies the machine list and default (and records the
 * window route's posts); `GET /api/riff/presets*` returns the group's
 * repo-scoped list; the window route stub pushes a fresh `sessions` event over
 * the mocked state socket, standing in for the backend's SSE repaint.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";
import { stubGig } from "../e2e/_gig-stub";
import { emitSessions, mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const PRESETS = [
  { name: "claude", description: "All roles on Claude", source: "shipped" },
  { name: "claude-codex", description: "Claude session, Codex workers", source: "shipped" },
  { name: "codex-review", description: "Only the review role on Codex", source: "user" },
];

function sessionsJson(tabPreset: string | undefined): string {
  return JSON.stringify([
    {
      name: "dev",
      agent_preset: "claude-codex",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "main",
          worktreePath: "/tmp/repo",
          activity: "active",
          isActiveWindow: true,
          activityTimestamp: 0,
          ...(tabPreset ? { agentPreset: tabPreset } : {}),
        },
      ],
    },
  ]);
}

async function openTabCard(page: Page, mobile: boolean) {
  const row = page.locator('[data-window-id="@1"]');
  const card = page.getByTestId("row-flyout-card");
  await expect(async () => {
    if (mobile) {
      await row.getByTestId("status-rail").tap();
    } else {
      await page.mouse.move(700, 500);
      await row.hover();
    }
    await expect(card).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 10_000 });
  return card;
}

test.describe("tab-agent-preset demo", () => {
  /**
   * Proves: a reviewer can watch a tab's preset line, chooser (inherit from
   * the group), set, row marker and palette clear.
   *
   * Steps:
   * 1. Install the stubs (the group uses `claude-codex`, the tab nothing);
   *    load `/default/1` (open the drawer on mobile).
   * 2. Open the tab's card; assert the line reads `claude-codex · from group`;
   *    `beat()`.
   * 3. Click `Agent preset…`; assert `inherit` reads `uses claude-codex (from
   *    group)`; `beat()`.
   * 4. Pick `codex-review`; assert the window route got it and the row shows
   *    the marker; `beat()`.
   * 5. Run `Tab: Clear Agent Preset` from the palette; assert the marker is
   *    gone; `beat()`.
   */
  test("a tab sets its own agent preset and clears it from the palette", async ({ page }, testInfo) => {
    const mobile = testInfo.project.name === "mobile";
    let tabPreset: string | undefined;

    await stubGig(page, {
      machineDefault: "claude",
      userPresets: { "codex-review": { description: "Only the review role on Codex", roles: { review: { cli: "codex" } } } },
      onWindowPreset: (post) => {
        tabPreset = post.body.agent_preset ?? undefined;
        void emitSessions(SERVER, sessionsJson(tabPreset));
      },
    });
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
    );
    await page.route("**/api/riff/presets*", (route) =>
      route.fulfill({ json: { riff_presets: [], roles: [], agent_presets: PRESETS } }),
    );
    await mockStateSocket(page, { sessions: sessionsJson(undefined) });

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible({ timeout: 10_000 });
    if (mobile) {
      await page.getByRole("button", { name: "Toggle navigation" }).tap();
      await expect(page.locator('[data-window-id="@1"]')).toBeVisible();
    }
    await beat(page);

    const card = await openTabCard(page, mobile);
    await expect(card.getByTestId("row-flyout-agent-preset")).toHaveText("agent preset: claude-codex · from group");
    await beat(page, 1_500);
    await card.getByTestId("row-flyout-agent-preset-action").click();
    const chooser = page.getByRole("radiogroup", { name: "Agent preset for main" });
    await expect(chooser.getByText("uses claude-codex (from group)")).toBeVisible();
    await beat(page, 1_800);
    await chooser.getByRole("radio", { name: /^codex-review/ }).click();
    await expect.poll(() => tabPreset).toBe("codex-review");
    await expect(page.locator('[data-window-id="@1"]').getByTestId("agent-preset-marker")).toHaveText("codex-review");
    await beat(page, 1_800);

    const palette = await openPalette(page);
    await palette.fill("Tab: Clear Agent Preset");
    await beat(page, 800);
    await page.keyboard.press("Enter");
    await expect.poll(() => tabPreset).toBeUndefined();
    await expect(page.locator('[data-window-id="@1"]').getByTestId("agent-preset-marker")).toHaveCount(0);
    await beat(page, 1_500);
  });
});
