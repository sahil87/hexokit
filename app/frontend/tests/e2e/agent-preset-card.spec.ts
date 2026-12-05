import { test, expect, type Locator, type Page } from "@playwright/test";
import { stubGig } from "./_gig-stub";
import { stubFabConfig } from "./_fab-config-stub";
import { emitSessions, mockStateSocket } from "./_state-socket-mock";

// Agent-preset controls on the tab, group and workspace cards. Everything is
// browser-mocked: `/api/servers` and `/ws/state` carry the current workspace,
// group and tab presets, the stateful `_gig-stub` supplies gig's preset list
// and machine default (`claude`) and records the tab route's POSTs,
// `/api/riff/presets` supplies the group's repo-scoped list, and the group and
// workspace POST routes record bodies and update the mocked state. A user
// preset `codex-review` is seeded into the gig stub so every chooser can pick
// it. The coarse describe also stubs pointer media queries and opens the
// mobile drawer before using a row's status rail. No real gig, tmux, or
// machine config is touched.

const SERVER = "default";
const PRESETS = [
  { name: "claude", description: "All roles on Claude", source: "shipped" },
  { name: "codex-review", description: "Only the review role on Codex", source: "user" },
];

const CODEX_REVIEW = { description: "Only the review role on Codex", roles: { review: { cli: "codex" } } };

function sessionsJson(groupPreset: string | undefined, tabPreset?: string | undefined) {
  return JSON.stringify([
    {
      name: "dev",
      ...(groupPreset ? { agent_preset: groupPreset } : {}),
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

type ServerFlags = { protected?: boolean; managed?: boolean };

type BackendOptions = {
  workspacePreset?: string;
  groupPreset?: string;
  tabPreset?: string;
  serverFlags?: ServerFlags;
  /** False models a host without gig: no machine list, no repo list. */
  gigInstalled?: boolean;
};

async function mockBackend(page: Page, options: BackendOptions = {}) {
  let groupPreset = options.groupPreset;
  let tabPreset = options.tabPreset;
  let workspacePreset = options.workspacePreset;
  const gigInstalled = options.gigInstalled !== false;
  const groupPosts: Array<Record<string, unknown>> = [];
  const workspacePosts: Array<Record<string, unknown>> = [];

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      json: [
        {
          name: SERVER,
          sessionCount: 1,
          ...options.serverFlags,
          ...(workspacePreset ? { agent_preset: workspacePreset } : {}),
        },
      ],
    }),
  );
  const gig = await stubGig(page, {
    installed: gigInstalled,
    machineDefault: "claude",
    userPresets: { "codex-review": CODEX_REVIEW },
    onWindowPreset: (post) => {
      tabPreset = post.body.agent_preset ?? undefined;
      void emitSessions(SERVER, sessionsJson(groupPreset, tabPreset));
    },
  });
  await page.route("**/api/riff/presets*", (route) =>
    route.fulfill({ json: { riff_presets: [], roles: [], ...(gigInstalled ? { agent_presets: PRESETS } : {}) } }),
  );
  await page.route("**/api/sessions/dev/agent-preset*", async (route) => {
    const body = route.request().postDataJSON() as { agent_preset: string | null };
    groupPosts.push(body);
    groupPreset = body.agent_preset ?? undefined;
    await emitSessions(SERVER, sessionsJson(groupPreset, tabPreset));
    await route.fulfill({ json: { ok: true } });
  });
  await page.route("**/api/servers/agent-preset", async (route) => {
    const body = route.request().postDataJSON() as Record<string, unknown>;
    workspacePosts.push(body);
    workspacePreset = typeof body.agent_preset === "string" ? body.agent_preset : undefined;
    await route.fulfill({ json: { ok: true } });
  });
  await mockStateSocket(page, { sessions: sessionsJson(groupPreset, tabPreset) });
  return { groupPosts, workspacePosts, tabPosts: gig.windowPosts };
}

async function gotoTerminal(page: Page) {
  await page.goto(`/${SERVER}/1`);
  await expect(page.locator(`[data-session-row="${SERVER}:dev"]`)).toBeVisible({ timeout: 10_000 });
}

async function openGroupChooser(page: Page) {
  await page.mouse.move(700, 500);
  await page.locator(`[data-session-row="${SERVER}:dev"]`).hover();
  const card = page.getByTestId("row-flyout-card");
  await expect(card).toBeVisible();
  await card.getByTestId("row-flyout-agent-preset-action").click();
  await expect(card).toHaveCount(0);
  return page.getByRole("radiogroup", { name: "Agent preset for dev" });
}

const tabRow = (page: Page) => page.locator('[data-window-id="@1"]');

async function openTabCard(page: Page) {
  await page.mouse.move(700, 500);
  await tabRow(page).hover();
  const card = page.getByTestId("row-flyout-card");
  await expect(card).toBeVisible();
  return card;
}

async function openTabChooser(page: Page) {
  const card = await openTabCard(page);
  await card.getByTestId("row-flyout-agent-preset-action").click();
  await expect(card).toHaveCount(0);
  return page.getByRole("radiogroup", { name: "Agent preset for main" });
}

async function openWorkspaceChooser(page: Page) {
  await page.mouse.move(700, 500);
  const tile = page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ });
  await tile.hover();
  const card = page.getByTestId("row-flyout-card");
  await expect(card).toBeVisible();
  await card.getByTestId("row-flyout-agent-preset-action").click();
  await expect(card).toHaveCount(0);
  return page.getByRole("radiogroup", { name: "Agent preset for default" });
}

async function expectWorkspaceTileGeometry(page: Page) {
  const tile = page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ });
  const name = tile.getByText("default", { exact: true });
  const marker = tile.getByTestId("agent-preset-marker");
  await expect(name).toBeVisible();
  await expect(marker).toBeVisible();
  const tileBox = (await tile.boundingBox())!;
  const nameBox = (await name.boundingBox())!;
  const markerBox = (await marker.boundingBox())!;
  expect(nameBox.width).toBeGreaterThan(0);
  expect(markerBox.width).toBeGreaterThan(0);
  for (const box of [nameBox, markerBox]) {
    expect(box.x).toBeGreaterThanOrEqual(tileBox.x);
    expect(box.x + box.width).toBeLessThanOrEqual(tileBox.x + tileBox.width + 0.5);
    expect(box.y).toBeGreaterThanOrEqual(tileBox.y);
    expect(box.y + box.height).toBeLessThanOrEqual(tileBox.y + tileBox.height + 0.5);
  }
}

function mockCoarsePointer(page: Page) {
  return page.addInitScript(() => {
    const original = window.matchMedia;
    window.matchMedia = function (query: string) {
      if (query === "(pointer: coarse)" || query === "(any-pointer: coarse)") {
        return {
          matches: true,
          media: query,
          addEventListener: () => {},
          removeEventListener: () => {},
          addListener: () => {},
          removeListener: () => {},
          onchange: null,
          dispatchEvent: () => true,
        } as MediaQueryList;
      }
      return original.call(window, query);
    };
  });
}

test.describe("agent preset cards", () => {
  /**
   * Proves: the group card resolves inheritance, opens a keyboard-accessible
   * chooser, and set / none / inherit update the existing route and own-only
   * row marker.
   *
   * Steps:
   * 1. Open the group card and assert the machine-default line and hint.
   *    Open the chooser and assert it sits fully inside the viewport (it is
   *    wider than the sidebar row it anchors to).
   * 2. Arrow to codex-review and press Enter; assert its POST and marker.
   * 3. Pick none; assert its POST and literal none marker.
   * 4. Pick inherit; assert a null POST and the marker disappears.
   */
  test("group chooser supports keyboard set, none and inherit with row-marker updates", async ({ page }) => {
    test.setTimeout(30_000);
    const { groupPosts } = await mockBackend(page);
    await gotoTerminal(page);

    await page.locator(`[data-session-row="${SERVER}:dev"]`).hover();
    const card = page.getByTestId("row-flyout-card");
    await expect(card.getByTestId("row-flyout-agent-preset")).toHaveText(
      "agent preset: claude · machine default",
    );
    await card.getByTestId("row-flyout-agent-preset-action").click();
    const chooser = page.getByRole("radiogroup", { name: "Agent preset for dev" });
    await expect(chooser.getByRole("radio", { name: /^codex-review/ })).toBeVisible();
    await expect(chooser.getByRole("radio", { name: /inherit/ })).toBeFocused();
    const chooserBox = (await chooser.boundingBox())!;
    const viewport = page.viewportSize()!;
    expect(chooserBox.x).toBeGreaterThanOrEqual(0);
    expect(chooserBox.x + chooserBox.width).toBeLessThanOrEqual(viewport.width);
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ArrowDown");
    await expect(chooser.getByRole("radio", { name: /^codex-review/ })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect.poll(() => groupPosts.length).toBe(1);
    expect(groupPosts[0]).toEqual({ agent_preset: "codex-review" });
    const groupRow = page.locator(`[data-session-row="${SERVER}:dev"]`);
    await expect(groupRow.getByTestId("agent-preset-marker")).toHaveText("codex-review");

    let next = await openGroupChooser(page);
    await next.getByRole("radio", { name: /^none/ }).click();
    await expect.poll(() => groupPosts.length).toBe(2);
    expect(groupPosts[1]).toEqual({ agent_preset: "none" });
    await expect(groupRow.getByTestId("agent-preset-marker")).toHaveText("none");

    next = await openGroupChooser(page);
    await next.getByRole("radio", { name: /inherit/ }).click();
    await expect.poll(() => groupPosts.length).toBe(3);
    expect(groupPosts[2]).toEqual({ agent_preset: null });
    await expect(groupRow.getByTestId("agent-preset-marker")).toHaveCount(0);
  });

  /**
   * Proves: the workspace tile's shared card offers the same chooser and sends
   * set / none / inherit to the workspace route with the workspace name.
   *
   * Steps:
   * 1. Open the workspace card and assert its machine-default line. Open the
   *    chooser and assert it sits fully inside the viewport (it is wider than
   *    the tile it anchors to).
   * 2. Pick codex-review; assert the route body and own-preset tile marker.
   * 3. Pick none; assert the route body and literal none marker.
   * 4. Pick inherit; assert the null body and marker removal.
   */
  test("workspace chooser supports set, none and inherit", async ({ page }) => {
    test.setTimeout(30_000);
    const { workspacePosts } = await mockBackend(page);
    await gotoTerminal(page);

    await page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ }).hover();
    const card = page.getByTestId("row-flyout-card");
    await expect(card.getByTestId("row-flyout-agent-preset")).toHaveText(
      "agent preset: claude · machine default",
    );
    await card.getByTestId("row-flyout-agent-preset-action").click();
    const first = page.getByRole("radiogroup", { name: "Agent preset for default" });
    await expect(first).toBeVisible();
    const firstBox = (await first.boundingBox())!;
    expect(firstBox.x).toBeGreaterThanOrEqual(0);
    expect(firstBox.x + firstBox.width).toBeLessThanOrEqual(page.viewportSize()!.width);
    await first.getByRole("radio", { name: /^codex-review/ }).click();
    await expect.poll(() => workspacePosts.length).toBe(1);
    expect(workspacePosts[0]).toEqual({ name: SERVER, agent_preset: "codex-review" });
    const tile = page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ });
    await expect(tile.getByTestId("agent-preset-marker")).toHaveText("codex-review");

    let next = await openWorkspaceChooser(page);
    await next.getByRole("radio", { name: /^none/ }).click();
    await expect.poll(() => workspacePosts.length).toBe(2);
    expect(workspacePosts[1]).toEqual({ name: SERVER, agent_preset: "none" });
    await expect(tile.getByTestId("agent-preset-marker")).toHaveText("none");

    next = await openWorkspaceChooser(page);
    await next.getByRole("radio", { name: /inherit/ }).click();
    await expect.poll(() => workspacePosts.length).toBe(3);
    expect(workspacePosts[2]).toEqual({ name: SERVER, agent_preset: null });
    await expect(tile.getByTestId("agent-preset-marker")).toHaveCount(0);
  });

  /**
   * Proves: a desktop Workspaces tile keeps both the workspace name and its
   * own-preset chip rendered instead of collapsing either one.
   *
   * Steps:
   * 1. Use a 1280×720 viewport and a workspace with own codex-review.
   * 2. Locate the workspace name and marker on its tile.
   * 3. Assert both have non-zero width and stay inside the tile's box.
   */
  test("desktop tile keeps the workspace name and preset marker visible", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await mockBackend(page, { workspacePreset: "codex-review" });
    await gotoTerminal(page);
    await expectWorkspaceTileGeometry(page);
  });
});

test.describe("tab agent preset", () => {
  /**
   * Proves: a tab with no preset of its own shows the group's preset on its
   * card, offers the Agent preset… row after Change color…, and offers no
   * clear row because the tab has nothing to clear.
   *
   * Steps:
   * 1. Mock a group on codex-review and a tab with no preset; open the tab's
   *    card.
   * 2. Assert the line reads `agent preset: codex-review · from group`.
   * 3. Assert the Agent preset… row sits below Change color… and the clear
   *    row is absent.
   */
  test("the tab card shows the inherited preset and the Agent preset… row", async ({ page }) => {
    await mockBackend(page, { groupPreset: "codex-review" });
    await gotoTerminal(page);

    const card = await openTabCard(page);
    await expect(card.getByTestId("row-flyout-agent-preset")).toHaveText("agent preset: codex-review · from group");
    const color = (await card.getByTestId("row-flyout-color-action").boundingBox())!;
    const action = card.getByTestId("row-flyout-agent-preset-action");
    await expect(action).toBeVisible();
    expect((await action.boundingBox())!.y).toBeGreaterThan(color.y);
    await expect(card.getByTestId("row-flyout-clear-agent-preset-action")).toHaveCount(0);
  });

  for (const scenario of [
    { name: "group", options: { groupPreset: "codex-review", workspacePreset: "claude" }, uses: "→ codex-review · group" },
    { name: "workspace", options: { workspacePreset: "codex-review" }, uses: "→ codex-review · workspace" },
    { name: "machine default", options: {}, uses: "→ claude · machine default" },
  ]) {
    /**
     * Proves: the tab chooser's inherit entry resolves down the ladder tab >
     * group > workspace > machine default and names the rung it falls to.
     *
     * Steps:
     * 1. Mock only the rungs for this scenario (group beats workspace beats
     *    gig's machine default `claude`); open the tab's chooser.
     * 2. Assert the inherit entry is checked and its description reads the
     *    expected `uses <name> (<rung>)`.
     */
    test(`the tab chooser's inherit entry falls to the ${scenario.name}`, async ({ page }) => {
      await mockBackend(page, scenario.options);
      await gotoTerminal(page);

      const chooser = await openTabChooser(page);
      const inherit = chooser.getByRole("radio", { name: /inherit/ });
      await expect(inherit).toBeChecked();
      await expect(inherit).toContainText(scenario.uses);
    });
  }

  /**
   * Proves: the tab chooser lists the group's repo-scoped presets plus none,
   * and set / none / inherit post the window route with the window id and the
   * name, null for inherit, with the row marker following the tab's own
   * preset.
   *
   * Steps:
   * 1. Mock a tab with no preset; open the tab's chooser and assert it lists
   *    inherit, claude, codex-review and none.
   * 2. Pick codex-review; assert the window POST and the tab row's marker.
   * 3. Pick none; assert the POST and the literal none marker.
   * 4. Pick inherit; assert a null POST and that the marker disappears.
   */
  test("the tab chooser sets, opts out and inherits through the window route", async ({ page }) => {
    test.setTimeout(30_000);
    const { tabPosts } = await mockBackend(page);
    await gotoTerminal(page);
    await expect(tabRow(page).getByTestId("agent-preset-marker")).toHaveCount(0);

    let chooser = await openTabChooser(page);
    await expect(chooser.getByRole("radio")).toHaveCount(4);
    await chooser.getByRole("radio", { name: /^codex-review/ }).click();
    await expect.poll(() => tabPosts.length).toBe(1);
    expect(tabPosts[0]).toMatchObject({ windowId: "@1", body: { agent_preset: "codex-review" } });
    await expect(tabRow(page).getByTestId("agent-preset-marker")).toHaveText("codex-review");

    chooser = await openTabChooser(page);
    await chooser.getByRole("radio", { name: /^none/ }).click();
    await expect.poll(() => tabPosts.length).toBe(2);
    expect(tabPosts[1]).toMatchObject({ windowId: "@1", body: { agent_preset: "none" } });
    await expect(tabRow(page).getByTestId("agent-preset-marker")).toHaveText("none");

    chooser = await openTabChooser(page);
    await chooser.getByRole("radio", { name: /inherit/ }).click();
    await expect.poll(() => tabPosts.length).toBe(3);
    expect(tabPosts[2]).toMatchObject({ windowId: "@1", body: { agent_preset: null } });
    await expect(tabRow(page).getByTestId("agent-preset-marker")).toHaveCount(0);
  });

  /**
   * Proves: a tab that has its own preset shows it on the card as set here,
   * offers Clear agent preset, and clearing posts null and removes the marker.
   *
   * Steps:
   * 1. Mock a tab with its own codex-review under a group on claude; assert
   *    the tab row's marker reads codex-review.
   * 2. Open the tab's card; assert the line reads `agent preset: codex-review ·
   *    set here` and the clear row is offered.
   * 3. Click Clear agent preset; assert the window POST carries null.
   * 4. Assert the marker is gone.
   */
  test("a tab with its own preset can clear it from its card", async ({ page }) => {
    const { tabPosts } = await mockBackend(page, { tabPreset: "codex-review", groupPreset: "claude" });
    await gotoTerminal(page);
    await expect(tabRow(page).getByTestId("agent-preset-marker")).toHaveText("codex-review");

    const card = await openTabCard(page);
    await expect(card.getByTestId("row-flyout-agent-preset")).toHaveText("agent preset: codex-review · set here");
    await card.getByTestId("row-flyout-clear-agent-preset-action").click();
    await expect.poll(() => tabPosts.length).toBe(1);
    expect(tabPosts[0]).toMatchObject({ windowId: "@1", body: { agent_preset: null } });
    await expect(tabRow(page).getByTestId("agent-preset-marker")).toHaveCount(0);
  });

  /**
   * Proves: without gig no tab, group or workspace card shows an agent-preset
   * line, Agent preset… row or clear row, even for rows that carry a stored
   * preset.
   *
   * Steps:
   * 1. Mock gig as not installed with a stored preset on the tab, group and
   *    workspace.
   * 2. Open the tab card; wait for the machine list read; assert none of the
   *    three elements render.
   * 3. Repeat on the group row and the workspace tile.
   */
  test("the choosers hide on every card when gig is missing", async ({ page }) => {
    await mockBackend(page, {
      gigInstalled: false,
      tabPreset: "codex-review",
      groupPreset: "codex-review",
      workspacePreset: "codex-review",
    });
    const listed = page.waitForResponse(
      (res) => res.request().method() === "GET" && new URL(res.url()).pathname === "/api/gig/presets",
    );
    await gotoTerminal(page);

    const hidden = async (card: Locator) => {
      await expect(card).toBeVisible();
      await listed;
      for (const id of ["row-flyout-agent-preset", "row-flyout-agent-preset-action", "row-flyout-clear-agent-preset-action"]) {
        await expect(card.getByTestId(id)).toHaveCount(0);
      }
    };
    await hidden(await openTabCard(page));
    await page.mouse.move(700, 500);
    await page.locator(`[data-session-row="${SERVER}:dev"]`).hover();
    await hidden(page.getByTestId("row-flyout-card"));
    await page.mouse.move(700, 500);
    await page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ }).hover();
    await hidden(page.getByTestId("row-flyout-card"));
  });
});

test.describe("agent preset cards on coarse pointers", () => {
  test.use({ hasTouch: true, viewport: { width: 375, height: 812 } });

  /**
   * Proves: a 375px touch viewport can open the group card from its status
   * rail and use the same anchored chooser without viewport overflow.
   *
   * Steps:
   * 1. Open the mobile drawer and tap the group row's status rail.
   * 2. Tap Agent preset… and assert the chooser and touch-sized entries.
   * 3. Assert the chooser stays inside the viewport and pick none.
   * 4. Assert the group route receives the reserved opt-out value.
   */
  test("mobile rail opens a viewport-contained chooser", async ({ page }) => {
    test.setTimeout(30_000);
    const { groupPosts } = await mockBackend(page);
    await mockCoarsePointer(page);
    await page.goto(`/${SERVER}/1`);
    await page.getByRole("button", { name: "Toggle navigation" }).tap();
    const row = page.locator(`[data-session-row="${SERVER}:dev"]`);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await row.getByTestId("status-rail").tap();
    await page.getByTestId("row-flyout-agent-preset-action").tap();

    const chooser = page.getByRole("radiogroup", { name: "Agent preset for dev" });
    await expect(chooser).toBeVisible();
    const none = chooser.getByRole("radio", { name: /^none/ });
    expect((await none.boundingBox())!.height).toBeGreaterThanOrEqual(36);
    const box = (await chooser.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(375);
    expect(box.y + box.height).toBeLessThanOrEqual(812);
    await none.tap();
    await expect.poll(() => groupPosts.length).toBe(1);
    expect(groupPosts[0]).toEqual({ agent_preset: "none" });
  });

  /**
   * Proves: the 375px mobile Workspaces tile also keeps both the workspace
   * name and own-preset chip rendered inside the tile.
   *
   * Steps:
   * 1. Mock a coarse pointer and a workspace with own codex-review.
   * 2. Open the mobile drawer and locate the tile's name and marker.
   * 3. Assert both have non-zero width and stay inside the tile's box.
   */
  test("mobile tile keeps the workspace name and preset marker visible", async ({ page }) => {
    await mockBackend(page, { workspacePreset: "codex-review" });
    await mockCoarsePointer(page);
    await page.goto(`/${SERVER}/1`);
    await page.getByRole("button", { name: "Toggle navigation" }).tap();
    await expectWorkspaceTileGeometry(page);
  });

  /**
   * Proves: on the 375px mobile Workspaces tile, a workspace that is both
   * protected and external still shows its own-preset chip — the shield and
   * external glyphs fill the name line, so the chip must stay visible on the
   * count row instead of being clipped off the tile.
   *
   * Steps:
   * 1. Mock a coarse pointer and a protected, unmanaged (external) workspace
   *    with own codex-review.
   * 2. Open the mobile drawer and assert both glyphs render on the tile.
   * 3. Assert the name and marker have non-zero width inside the tile's box.
   * 4. Assert the marker sits on its own row below the name, with at least
   *    three characters' worth of visible width.
   */
  test("mobile protected external tile keeps its preset marker visible", async ({ page }) => {
    await mockBackend(page, { workspacePreset: "codex-review", serverFlags: { protected: true, managed: false } });
    await mockCoarsePointer(page);
    await page.goto(`/${SERVER}/1`);
    await page.getByRole("button", { name: "Toggle navigation" }).tap();
    const tile = page.getByRole("listbox", { name: "Workspaces" }).getByRole("option", { name: /default/ });
    await expect(tile.getByTestId(`shield-${SERVER}`)).toBeVisible();
    await expect(tile.getByTestId(`external-${SERVER}`)).toBeVisible();
    await expectWorkspaceTileGeometry(page);
    const nameBox = (await tile.getByText(SERVER, { exact: true }).boundingBox())!;
    const markerBox = (await tile.getByTestId("agent-preset-marker").boundingBox())!;
    expect(markerBox.y).toBeGreaterThanOrEqual(nameBox.y + nameBox.height - 0.5);
    expect(markerBox.width).toBeGreaterThanOrEqual(18);
  });

  /**
   * Proves: a 375px touch viewport can open a tab's card from its status rail
   * and use the same anchored chooser without viewport overflow, and picking
   * none posts the window route.
   *
   * Steps:
   * 1. Open the mobile drawer and tap the tab row's status rail.
   * 2. Tap Agent preset… and assert the chooser and touch-sized entries.
   * 3. Assert the chooser stays inside the viewport and pick none.
   * 4. Assert the window route receives the reserved opt-out value.
   */
  test("mobile rail opens the tab chooser inside the viewport", async ({ page }) => {
    test.setTimeout(30_000);
    const { tabPosts } = await mockBackend(page);
    await mockCoarsePointer(page);
    await page.goto(`/${SERVER}/1`);
    await page.getByRole("button", { name: "Toggle navigation" }).tap();
    const row = tabRow(page);
    await expect(row).toBeVisible({ timeout: 10_000 });
    await row.getByTestId("status-rail").tap();
    await page.getByTestId("row-flyout-agent-preset-action").tap();

    const chooser = page.getByRole("radiogroup", { name: "Agent preset for main" });
    await expect(chooser).toBeVisible();
    const none = chooser.getByRole("radio", { name: /^none/ });
    expect((await none.boundingBox())!.height).toBeGreaterThanOrEqual(36);
    const box = (await chooser.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(375);
    expect(box.y + box.height).toBeLessThanOrEqual(812);
    await none.tap();
    await expect.poll(() => tabPosts.length).toBe(1);
    expect(tabPosts[0]).toMatchObject({ windowId: "@1", body: { agent_preset: "none" } });
  });
});

/**
 * Proves: compact grouped rows expose their descriptions on hover and
 * keyboard focus, and all three management controls reach Agents settings.
 *
 * Steps:
 * 1. Open the tab chooser and check Built-in and Custom headings and radio order.
 * 2. Hover a preset and check the description card and accessible description.
 * 3. Focus another choice using the arrow keys and use comma to open Settings.
 * 4. Repeat using the header cog and the pinned footer.
 */
test("compact preset chooser keeps three ways into Agents settings", async ({ page }) => {
  test.slow();
  await mockBackend(page, { groupPreset: "claude" });
  await stubFabConfig(page);
  await gotoTerminal(page);
  const chooser = await openTabChooser(page);
  await expect(chooser.getByText("Built-in", { exact: true })).toBeVisible();
  await expect(chooser.getByText("Custom", { exact: true })).toBeVisible();
  const inherit = chooser.getByRole("radio", { name: /^inherit/ });
  const builtIn = chooser.getByRole("radio", { name: "claude", exact: true });
  const custom = chooser.getByRole("radio", { name: "codex-review", exact: true });
  const description = page.getByTestId("preset-description-card");
  await expect(inherit).toBeFocused();
  await expect(custom).toHaveAccessibleDescription("Only the review role on Codex");
  await custom.hover();
  await expect(description).toHaveText(/codex-review.*Only the review role on Codex/);
  await page.keyboard.press("ArrowDown");
  await expect(builtIn).toBeFocused();
  await expect(description).toHaveText(/claude.*All roles on Claude/);
  await page.keyboard.press("ArrowUp");
  await page.keyboard.press("ArrowUp");
  await expect(chooser.getByRole("radio", { name: /^none/ })).toBeFocused();

  const dialog = page.getByRole("dialog", { name: "Settings" });
  for (const method of ["comma", "header", "footer"]) {
    if (method !== "comma") await openTabChooser(page);
    await expect(chooser).toBeVisible();
    if (method === "comma") await page.keyboard.press(",");
    else await page.getByRole("button", { name: method === "header" ? "Manage presets" : "Manage presets…", exact: true }).click();
    await expect(chooser).toHaveCount(0);
    await expect(dialog.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
    await expect.poll(() => new URL(page.url()).searchParams.get("settings")).toBe("agents/preset/claude");
    await dialog.getByRole("button", { name: "Close settings" }).click();
  }
});
