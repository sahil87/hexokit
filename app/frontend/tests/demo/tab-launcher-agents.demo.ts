/**
 * Demo: Tab & Split Launcher fork status across all 8 supported agents
 * (claude, codex, pi, agy, copilot, gemini, kimi, opencode), plus an untracked
 * live agent pane and a plain shell.
 *
 * Runs under `just demo tab-launcher-agents --before --desktop-only` on the
 * throwaway rig.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat, desktopOnly } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

type AgentTab = {
  id: string;
  index: number;
  name: string;
  command: string;
  provider?: string;
  canFork?: boolean;
  paneAvailable?: boolean;
  wantDisabled: boolean;
  wantHereText: string;
  wantWtText: string;
};

const AGENT_TABS: readonly AgentTab[] = [
  { id: "@1", index: 0, name: "claude-tab", command: "claude", provider: "claude", canFork: true, paneAvailable: true, wantDisabled: false, wantHereText: "Branch claude chat here", wantWtText: "Fresh worktree + claude fork" },
  { id: "@2", index: 1, name: "codex-tab", command: "codex", provider: "codex", canFork: true, paneAvailable: true, wantDisabled: false, wantHereText: "Branch codex chat here", wantWtText: "Fresh worktree + codex fork" },
  { id: "@3", index: 2, name: "pi-tab", command: "pi", provider: "pi", canFork: true, paneAvailable: true, wantDisabled: false, wantHereText: "Branch pi chat here", wantWtText: "Fresh worktree + pi fork" },
  { id: "@4", index: 3, name: "agy-tab", command: "agy", provider: "agy", canFork: false, paneAvailable: true, wantDisabled: true, wantHereText: "agy cannot fork", wantWtText: "agy cannot fork" },
  { id: "@5", index: 4, name: "copilot-tab", command: "copilot", provider: "copilot", canFork: false, paneAvailable: true, wantDisabled: true, wantHereText: "copilot cannot fork", wantWtText: "copilot cannot fork" },
  { id: "@6", index: 5, name: "gemini-tab", command: "gemini", provider: "gemini", canFork: false, paneAvailable: true, wantDisabled: true, wantHereText: "gemini cannot fork", wantWtText: "gemini cannot fork" },
  { id: "@7", index: 6, name: "kimi-tab", command: "kimi", provider: "kimi", canFork: false, paneAvailable: true, wantDisabled: true, wantHereText: "kimi cannot fork", wantWtText: "kimi cannot fork" },
  { id: "@8", index: 7, name: "opencode-tab", command: "opencode", provider: "opencode", canFork: false, paneAvailable: true, wantDisabled: true, wantHereText: "opencode cannot fork", wantWtText: "opencode cannot fork" },
  { id: "@9", index: 8, name: "codex-untracked", command: "codex", canFork: false, paneAvailable: true, wantDisabled: true, wantHereText: "session not tracked", wantWtText: "session not tracked" },
  { id: "@10", index: 9, name: "plain-shell", command: "zsh", canFork: false, paneAvailable: false, wantDisabled: true, wantHereText: "no active agent", wantWtText: "no active agent" },
];

async function spoofMacPlatform(page: Page): Promise<void> {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
  });
}

async function mockBackend(page: Page): Promise<string[]> {
  const forkUrls: string[] = [];
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/windows/*/options*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/windows/*/fork*", (route) => {
    forkUrls.push(route.request().url());
    return route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: SERVER,
        session: "agents",
        window: "forked",
        windowId: "@99",
      }),
    });
  });
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );

  const windows = AGENT_TABS.map((tab) => ({
    windowId: tab.id,
    index: tab.index,
    name: tab.name,
    worktreePath: "/tmp/repo",
    activity: "idle",
    isActiveWindow: tab.index === 0,
    activityTimestamp: 0,
    agentState: tab.provider ? "idle" : undefined,
    agentProvider: tab.provider,
    agentCanFork: tab.canFork,
    agentPaneAvailable: tab.paneAvailable,
    panes: [
      {
        paneId: `%${tab.index + 1}`,
        paneIndex: 0,
        cwd: "/tmp/repo",
        command: tab.command,
        isActive: true,
        gitBranch: "main",
      },
    ],
  }));

  await mockStateSocket(page, { sessions: JSON.stringify([{ name: "agents", windows }]) });
  return forkUrls;
}

test.describe("tab-launcher-agents demo", () => {
  /**
   * Proves:
   * - Opening the New Tab launcher across all 8 supported CLIs shows enabled
   *   provider-aware fork subtitles for `claude`, `codex`, and `pi`, shows
   *   `<cli> cannot fork` for `agy`, `copilot`, `gemini`, `kimi`, and
   *   `opencode`, shows `session not tracked` for an untracked live agent pane,
   *   and shows `no active agent` only on plain shells.
   *
   * Steps:
   * 1. Spoof macOS platform; seed sessions with one tab per supported agent, an
   *    untracked `codex` pane, and a plain `zsh` shell.
   * 2. Navigate to each tab, hold `⌘D` to bloom the 2×3 launcher matrix, pause
   *    so each card's subtitle/disabled state is clearly legible, and verify
   *    every tab's Fork cells match the expected copy and enabled state.
   */
  test("fork cards across claude, codex, pi, agy, copilot, gemini, kimi, opencode, untracked, and shell", async ({ page }, info) => {
    desktopOnly(info);
    await spoofMacPlatform(page);
    await seedComposeStrip(page, false);
    const forkUrls = await mockBackend(page);

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("claude-tab").first()).toBeVisible();
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible();
    await beat(page, 400);

    const mismatches: string[] = [];

    for (const tab of AGENT_TABS) {
      if (tab.index > 0) {
        await page
          .getByRole("treeitem", { name: new RegExp(`\\b${tab.name}\\b`) })
          .getByRole("button", { name: new RegExp(`\\b${tab.name}\\b`) })
          .first()
          .click();
        await expect(page.getByRole("group", { name: `Tab: ${tab.name}` })).toBeVisible();
        await beat(page, 250);
      }

      await page.keyboard.down("Meta");
      await page.keyboard.down("KeyD");
      const dialog = page.getByRole("dialog", { name: "Split View — New Tab" });
      await expect(dialog).toBeVisible({ timeout: 2_500 });
      await page.keyboard.up("KeyD");
      await page.keyboard.up("Meta");
      await beat(page, 700);

      const forkHere = page.getByTestId("launcher-option-fork-here");
      const forkWt = page.getByTestId("launcher-option-fork-wt");
      const hereText = (await forkHere.textContent()) ?? "";
      const wtText = (await forkWt.textContent()) ?? "";
      const hereDisabled = await forkHere.isDisabled();
      const wtDisabled = await forkWt.isDisabled();

      if (hereDisabled !== tab.wantDisabled || wtDisabled !== tab.wantDisabled) {
        mismatches.push(`${tab.name}: disabled=(${hereDisabled},${wtDisabled}), want ${tab.wantDisabled}`);
      }
      if (!hereText.includes(tab.wantHereText)) {
        mismatches.push(`${tab.name} fork-here: got ${JSON.stringify(hereText)}, want ${JSON.stringify(tab.wantHereText)}`);
      }
      if (!wtText.includes(tab.wantWtText)) {
        mismatches.push(`${tab.name} fork-wt: got ${JSON.stringify(wtText)}, want ${JSON.stringify(tab.wantWtText)}`);
      }

      if (tab.id === "@2" || tab.id === "@3") {
        // Exercise launching a fork on codex (@2) and pi (@3).
        await page.keyboard.press("3");
        await expect(dialog).toBeHidden();
        await beat(page, 350);
      } else {
        await page.keyboard.press("Escape");
        await expect(dialog).toBeHidden();
      }
    }

    expect(forkUrls.length).toBe(2);
    expect(mismatches).toEqual([]);
  });
});
