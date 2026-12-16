/**
 * Demo: Mid-conversation agent switching via Variant A2 in `TabLauncherOverlay`
 * (`⌘T` / `⌘D`), searchable preset popover (`P`), widened `agy` export-fork
 * gating, and command-palette `Tab: Switch Agent…` parity across desktop
 * (1280×800) and mobile (375×812).
 *
 * Runs under `just demo cmd-t-agent-switch [--before]` (playwright.demo.config.ts)
 * against the throwaway rig.
 *
 * Shared setup: all tmux, SSE, gig, and fork routes are stubbed in the browser
 * via `stubGig`, `mockStateSocket`, and `page.route` so recordings never touch
 * live user sessions or `~/.config/gig/`.
 */
import { test, expect, beat } from "./_demo";
import { openPalette, seedComposeStrip } from "../e2e/_ready";
import { stubGig } from "../e2e/_gig-stub";
import { emitSessions, mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

function sessionsJson(opts: { includeSwitched?: boolean; activeId?: string } = {}): string {
  const activeId = opts.activeId ?? "@1";
  const windows: Array<Record<string, unknown>> = [
    {
      windowId: "@1",
      index: 0,
      name: "claude-tab",
      worktreePath: "/tmp/repo",
      activity: activeId === "@1" ? "active" : "idle",
      isActiveWindow: activeId === "@1",
      activityTimestamp: 0,
      agentState: "idle",
      agentProvider: "claude",
      agentCanFork: true,
      agentCanExport: true,
      agentPaneAvailable: true,
      panes: [
        {
          paneId: "%1",
          paneIndex: 0,
          cwd: "/tmp/repo",
          command: "claude",
          isActive: true,
          gitBranch: "main",
        },
      ],
    },
    {
      windowId: "@2",
      index: 1,
      name: "agy-tab",
      worktreePath: "/tmp/repo",
      activity: activeId === "@2" ? "active" : "idle",
      isActiveWindow: activeId === "@2",
      activityTimestamp: 0,
      agentState: "idle",
      agentProvider: "agy",
      agentCanFork: false,
      agentCanExport: true,
      agentPaneAvailable: true,
      panes: [
        {
          paneId: "%2",
          paneIndex: 0,
          cwd: "/tmp/repo",
          command: "agy",
          isActive: true,
          gitBranch: "main",
        },
      ],
    },
  ];
  if (opts.includeSwitched) {
    windows.push({
      windowId: "@9",
      index: 2,
      name: "switched-codex",
      worktreePath: "/tmp/repo",
      activity: activeId === "@9" ? "active" : "idle",
      isActiveWindow: activeId === "@9",
      activityTimestamp: 0,
      agentState: "idle",
      agentProvider: "codex",
      agentCanFork: true,
      agentCanExport: true,
      agentPreset: "codex",
      panes: [
        {
          paneId: "%9",
          paneIndex: 0,
          cwd: "/tmp/repo",
          command: "codex",
          isActive: true,
          gitBranch: "main",
        },
      ],
    });
  }
  return JSON.stringify([{ name: "dev", windows }]);
}

test.describe("cmd-t-agent-switch demo", () => {
  /**
   * Proves: on desktop, `⌘T` opens the Variant A2 preset strip, `P` searches
   * presets, switching from `claude` to `codex` creates a new tab with
   * canonical fidelity; on mobile, the sidebar flyout unlocks fork on `agy`
   * and `⌘K` `Tab: Switch Agent…` switches `agy` → `codex`.
   *
   * Steps:
   * 1. Install `stubGig`, `mockStateSocket`, and fork/select/riff route stubs.
   * 2. Desktop (`1280×800`): load `/default/1`, hold `⌘T` to bloom Variant A2,
   *    open searchable popover via `P`, filter `"codex"`, select `codex`, and
   *    press `3` to launch the additive canonical switch.
   * 3. Mobile (`375×812`): load `/default/2` (`agy`), open the drawer and tap
   *    the status rail to show widened fork actions, then open the palette and
   *    run `Tab: Switch Agent…` → `codex`.
   */
  test("desktop ⌘T A2 switch and mobile ⌘K switch + widened agy fork", async ({ page }, testInfo) => {
    const mobile = testInfo.project.name === "mobile";
    await seedComposeStrip(page, false);

    const forkUrls: string[] = [];
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
    );
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ json: { ok: true } }),
    );
    await page.route("**/api/windows/*/fork*", async (route) => {
      forkUrls.push(route.request().url());
      await emitSessions(SERVER, sessionsJson({ includeSwitched: true, activeId: "@9" }));
      await route.fulfill({
        json: {
          server: SERVER,
          session: "dev",
          window: "switched-codex",
          windowId: "@9",
          mode: "canonical",
          targetCli: "codex",
        },
      });
    });

    await stubGig(page, {
      machineDefault: "claude",
      userPresets: {
        "opus-custom": {
          description: "Claude Opus",
          roles: { session: { cli: "claude", model: "opus", effort: "high" } },
        },
        antigravity: {
          description: "Antigravity Gemini",
          roles: { session: { cli: "agy", model: "gemini-3.1-pro-high" } },
        },
        "kimi-chat": {
          description: "Kimi Chat",
          roles: { session: { cli: "kimi", model: "kimi-3.1-pro" } },
        },
      },
    });

    if (!mobile) {
      await mockStateSocket(page, { sessions: sessionsJson({ activeId: "@1" }) });
      await page.goto(`/${SERVER}/1`);
      await expect(page.getByText("claude-tab").first()).toBeVisible({ timeout: 10_000 });
      await beat(page, 800);

      // Hold split-new-tab launcher chord (Shift+Ctrl+D on Linux) to bloom launcher, then toggle Tab to New Tab.
      await page.keyboard.down("Shift");
      await page.keyboard.down("Control");
      await page.keyboard.down("KeyD");
      const splitDialog = page.getByRole("dialog", { name: "Split View — New Tab" });
      await expect(splitDialog).toBeVisible({ timeout: 2_500 });
      await page.keyboard.up("KeyD");
      await page.keyboard.up("Control");
      await page.keyboard.up("Shift");
      await beat(page, 800);
      await page.keyboard.press("Tab");
      await expect(page.getByRole("dialog", { name: "New Tab" })).toBeVisible();
      await beat(page, 1_000);

      // Open searchable popover with P, filter codex, select it.
      await page.keyboard.press("p");
      const search = page.getByTestId("launcher-preset-search");
      await expect(search).toBeVisible();
      await search.fill("codex");
      await beat(page, 900);
      await page.getByTestId("launcher-popover-item-codex").click();
      await expect(page.getByTestId("launcher-preset-subline")).toContainText("claude → codex · canonical");
      await beat(page, 1_200);

      // Press 3 to switch conversation additively into a new codex tab.
      await page.keyboard.press("3");
      await expect.poll(() => forkUrls.length).toBe(1);
      await expect(page.getByText("Switched to codex (canonical)")).toBeVisible();
      await beat(page, 1_500);
      return;
    }

    // Mobile (375×812): widened flyout fork for agy + ⌘K Tab: Switch Agent…
    await mockStateSocket(page, { sessions: sessionsJson({ activeId: "@2" }) });
    await page.goto(`/${SERVER}/2`);
    await expect(page.getByRole("button", { name: "Rename tab agy-tab" })).toBeVisible({
      timeout: 10_000,
    });
    await beat(page, 800);

    await page.getByRole("button", { name: "Toggle navigation" }).tap();
    const agyRow = page.locator('[data-window-id="@2"]');
    await expect(agyRow).toBeVisible();
    await agyRow.getByTestId("status-rail").tap();
    await expect(page.getByTestId("row-flyout-fork-action")).toBeVisible();
    await beat(page, 1_200);

    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog", { name: "Navigation" })).toBeHidden();
    const palette = await openPalette(page);
    await palette.fill("Tab: Switch Agent");
    await beat(page, 800);
    await page.getByRole("option", { name: "Tab: Switch Agent…" }).click();
    await expect(page.getByRole("option", { name: /^codex\b/ })).toBeVisible();
    await beat(page, 900);
    await page.getByRole("option", { name: /^codex\b/ }).click();
    await expect.poll(() => forkUrls.length).toBe(1);
    await expect(page.getByText("Switched to codex (canonical)")).toBeVisible();
    await beat(page, 1_500);
  });
});
