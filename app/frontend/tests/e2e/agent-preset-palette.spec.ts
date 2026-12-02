import { test, expect, type Page } from "@playwright/test";
import { openPalette } from "./_ready";
import { stubGig } from "./_gig-stub";
import { mockStateSocket } from "./_state-socket-mock";

// Tab, group and workspace agent presets from the command palette — `Tab: Set
// Agent Preset…`, `Tab: Clear Agent Preset`, `Group: Set Agent Preset…`,
// `Group: Clear Agent Preset`, `Workspace: Set Agent Preset…`, `Workspace:
// Clear Agent Preset`. Set opens the palette's single-select chooser (one row
// per preset plus `none`) and POSTs the matching route; Clear exists only
// while the entity carries a preset; every action is hidden when gig is not
// installed. The tab actions act on the current tab.
//
// Shared setup: fully mocked — no tmux, no wt, no gig, no real backend.
// Injected via page.route: `**/api/servers` → a single server `default`
// (carrying `agent_preset` when a test sets one); `/ws/state` (via
// mockStateSocket) → session `dev` with one active window `@1` "main" (the
// session carries `agent_preset` and the window `agentPreset` when a test sets
// them); the stateful `_gig-stub` → gig's machine-wide preset list (shipped
// presets plus a seeded user preset `codex-review`; `installed: false` models a
// host without gig) and the tab route, which it records; `**/api/riff/presets*`
// → the group chooser's repo-scoped list; the group and workspace POST routes
// capture their bodies and answer `{ok:true}`; the terminals mux WebSocket
// (`/ws/terminals`) is stubbed. Trailing `*` globs because the client's
// withServer appends `?server=`.

const SERVER = "default";

const PRESETS = [
  { name: "claude", description: "All roles on Claude", source: "built-in" },
  { name: "codex-review", description: "Only the review role on Codex", source: "built-in" },
];

type Mock = {
  /** The group's current agent preset (session payload), if any. */
  groupPreset?: string;
  /** The workspace's current agent preset (servers payload), if any. */
  workspacePreset?: string;
  /** The current tab's own agent preset (window payload), if any. */
  tabPreset?: string;
  /** False models a host without gig. */
  gig?: boolean;
};

async function mockBackend(page: Page, mock: Mock) {
  const groupPosts: Record<string, unknown>[] = [];
  const workspacePosts: Record<string, unknown>[] = [];
  const presets = mock.gig !== false;

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([
        { name: SERVER, sessionCount: 1, ...(mock.workspacePreset ? { agent_preset: mock.workspacePreset } : {}) },
      ]),
    }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        ...(mock.groupPreset ? { agent_preset: mock.groupPreset } : {}),
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "main",
            worktreePath: "/tmp/repo",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
            ...(mock.tabPreset ? { agentPreset: mock.tabPreset } : {}),
          },
        ],
      },
    ]),
  });
  const gig = await stubGig(page, {
    installed: presets,
    machineDefault: "claude",
    userPresets: { "codex-review": { description: "Only the review role on Codex", roles: { review: { cli: "codex" } } } },
  });
  await page.route("**/api/riff/presets*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ riff_presets: [], roles: [], ...(presets ? { agent_presets: PRESETS } : {}) }),
    }),
  );
  await page.route("**/api/sessions/dev/agent-preset*", async (route) => {
    groupPosts.push(route.request().postDataJSON() as Record<string, unknown>);
    await route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' });
  });
  await page.route("**/api/servers/agent-preset", async (route) => {
    workspacePosts.push(route.request().postDataJSON() as Record<string, unknown>);
    await route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' });
  });
  return { groupPosts: () => groupPosts, workspacePosts: () => workspacePosts, tabPosts: () => gig.windowPosts };
}

async function gotoTerminal(page: Page) {
  await page.goto(`/${SERVER}/1`);
  await expect(page.getByText("main").first()).toBeVisible({ timeout: 10_000 });
}

/** Type `query` into the palette; the result rows are its `option`s. */
async function searchPalette(page: Page, query: string) {
  const input = await openPalette(page);
  await input.fill(query);
}

test.describe("Agent preset palette actions", () => {
  /**
   * Proves: `Group: Set Agent Preset…` lists the group's presets plus `none` in a
   * chooser, and choosing one POSTs the group route with that name.
   *
   * Steps:
   * 1. Mock the backend (no preset set yet); gotoTerminal.
   * 2. Open the palette, search `Group: Set Agent Preset`, press Enter.
   * 3. Assert the chooser lists claude, codex-review and none.
   * 4. Click `codex-review`.
   * 5. Assert exactly one POST reached the group route with
   *    { agent_preset: "codex-review" }.
   */
  test("Group: Set Agent Preset… chooses a preset and POSTs the group route", async ({ page }) => {
    const { groupPosts } = await mockBackend(page, {});
    await gotoTerminal(page);

    await searchPalette(page, "Group: Set Agent Preset");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("option", { name: /^claude/ })).toBeVisible({ timeout: 5_000 });
    await expect(page.getByRole("option", { name: /^none/ })).toBeVisible();
    await page.getByRole("option", { name: /^codex-review/ }).click();

    await expect.poll(() => groupPosts().length).toBe(1);
    expect(groupPosts()[0]).toEqual({ agent_preset: "codex-review" });
  });

  /**
   * Proves: `Group: Clear Agent Preset` appears only while the group has a
   * preset, and running it POSTs the group route with a null name.
   *
   * Steps:
   * 1. Mock the backend with the group carrying `claude`; gotoTerminal.
   * 2. Open the palette, search `Group: Clear Agent Preset`; assert the row
   *    is offered and press Enter.
   * 3. Assert the group route received { agent_preset: null }.
   * 4. Reload against a group with no preset (fresh mock); assert the Clear
   *    row is absent while `Group: Set Agent Preset…` remains.
   */
  test("Group: Clear Agent Preset exists only when the group has one and POSTs null", async ({ page }) => {
    const set = await mockBackend(page, { groupPreset: "claude" });
    await gotoTerminal(page);

    await searchPalette(page, "Group: Clear Agent Preset");
    await expect(page.getByRole("option", { name: "Group: Clear Agent Preset" })).toBeVisible({ timeout: 5_000 });
    await page.keyboard.press("Enter");
    await expect.poll(() => set.groupPosts().length).toBe(1);
    expect(set.groupPosts()[0]).toEqual({ agent_preset: null });

    await page.unrouteAll({ behavior: "ignoreErrors" });
    await mockBackend(page, {});
    await page.reload();
    await expect(page.getByText("main").first()).toBeVisible({ timeout: 10_000 });
    await searchPalette(page, "Agent Preset");
    await expect(page.getByRole("option", { name: "Group: Set Agent Preset…" })).toBeVisible({ timeout: 5_000 });
    await expect(page.getByRole("option", { name: "Group: Clear Agent Preset" })).toHaveCount(0);
  });

  /**
   * Proves: the workspace pair works the same way against the server route —
   * Set chooses a preset (including `none`) and Clear (offered because the
   * workspace carries one) POSTs null.
   *
   * Steps:
   * 1. Mock the backend with the workspace carrying `claude`; gotoTerminal.
   * 2. Search `Workspace: Set Agent Preset`, Enter, click `none`.
   * 3. Assert the server route received { name: "default", agent_preset: "none" }.
   * 4. Search `Workspace: Clear Agent Preset`, Enter.
   * 5. Assert the server route then received { name: "default", agent_preset: null }.
   */
  test("Workspace: Set and Clear Agent Preset POST the server route", async ({ page }) => {
    const { workspacePosts } = await mockBackend(page, { workspacePreset: "claude" });
    await gotoTerminal(page);

    await searchPalette(page, "Workspace: Set Agent Preset");
    await page.keyboard.press("Enter");
    await page.getByRole("option", { name: /^none/ }).click();
    await expect.poll(() => workspacePosts().length).toBe(1);
    expect(workspacePosts()[0]).toEqual({ name: SERVER, agent_preset: "none" });

    await searchPalette(page, "Workspace: Clear Agent Preset");
    await expect(page.getByRole("option", { name: "Workspace: Clear Agent Preset" })).toBeVisible();
    await page.keyboard.press("Enter");
    await expect.poll(() => workspacePosts().length).toBe(2);
    expect(workspacePosts()[1]).toEqual({ name: SERVER, agent_preset: null });
  });

  /**
   * Proves: `Tab: Set Agent Preset…` lists the group's presets plus `none` in a
   * chooser, and choosing one POSTs the current tab's window route with the
   * tab's id and that name.
   *
   * Steps:
   * 1. Mock the backend (the tab has no preset); gotoTerminal.
   * 2. Open the palette, search `Tab: Set Agent Preset`, press Enter.
   * 3. Assert the chooser lists claude, codex-review and none.
   * 4. Click `codex-review`.
   * 5. Assert exactly one POST reached the window route for `@1` with
   *    { agent_preset: "codex-review" }.
   */
  test("Tab: Set Agent Preset… chooses a preset and POSTs the window route", async ({ page }) => {
    const { tabPosts } = await mockBackend(page, {});
    await gotoTerminal(page);

    await searchPalette(page, "Tab: Set Agent Preset");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("option", { name: /^claude/ })).toBeVisible({ timeout: 5_000 });
    await expect(page.getByRole("option", { name: /^none/ })).toBeVisible();
    await page.getByRole("option", { name: /^codex-review/ }).click();

    await expect.poll(() => tabPosts().length).toBe(1);
    expect(tabPosts()[0]).toMatchObject({ windowId: "@1", body: { agent_preset: "codex-review" } });
  });

  /**
   * Proves: `Tab: Clear Agent Preset` appears only while the current tab has a
   * preset of its own, and running it POSTs the window route with a null name.
   *
   * Steps:
   * 1. Mock the backend with the tab carrying `codex-review`; gotoTerminal.
   * 2. Open the palette, search `Tab: Clear Agent Preset`; assert the row is
   *    offered and press Enter.
   * 3. Assert the window route received { agent_preset: null } for `@1`.
   * 4. Reload against a tab with no preset of its own (the group has one);
   *    assert the Clear row is absent while `Tab: Set Agent Preset…` remains.
   */
  test("Tab: Clear Agent Preset exists only when the tab has its own and POSTs null", async ({ page }) => {
    const set = await mockBackend(page, { tabPreset: "codex-review" });
    await gotoTerminal(page);

    await searchPalette(page, "Tab: Clear Agent Preset");
    await expect(page.getByRole("option", { name: "Tab: Clear Agent Preset" })).toBeVisible({ timeout: 5_000 });
    await page.keyboard.press("Enter");
    await expect.poll(() => set.tabPosts().length).toBe(1);
    expect(set.tabPosts()[0]).toMatchObject({ windowId: "@1", body: { agent_preset: null } });

    await page.unrouteAll({ behavior: "ignoreErrors" });
    await mockBackend(page, { groupPreset: "claude" });
    await page.reload();
    await expect(page.getByText("main").first()).toBeVisible({ timeout: 10_000 });
    await searchPalette(page, "Agent Preset");
    await expect(page.getByRole("option", { name: "Tab: Set Agent Preset…" })).toBeVisible({ timeout: 5_000 });
    await expect(page.getByRole("option", { name: "Tab: Clear Agent Preset" })).toHaveCount(0);
  });

  /**
   * Proves: without gig every tab, group and workspace agent-preset action is
   * hidden — Set and Clear alike — even when each entity carries a stored
   * preset.
   *
   * Steps:
   * 1. Mock the backend with gig missing and a stored preset on the tab,
   *    group and workspace; gotoTerminal.
   * 2. Open the palette, search `Agent Preset`.
   * 3. Assert no `Tab:`, `Group:` or `Workspace:` agent-preset action is
   *    offered.
   */
  test("hides every tab, group and workspace action when gig is missing", async ({ page }) => {
    await mockBackend(page, { gig: false, tabPreset: "stale", groupPreset: "stale", workspacePreset: "stale" });
    await gotoTerminal(page);

    await searchPalette(page, "Agent Preset");
    await expect(page.getByRole("option", { name: /^(Tab|Group|Workspace): (Set|Clear) Agent Preset/ })).toHaveCount(0);
  });
});
