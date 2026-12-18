import { test, expect, type Page } from "@playwright/test";
import { openPalette, seedComposeStrip } from "./_ready";
import { emitSessions, mockStateSocket } from "./_state-socket-mock";

// TabLauncherOverlay W1 Worktree (`wt`) options pill & 4-tab searchable popover.
//
// Shared setup: runs against mocked `/ws/state`, `/ws/terminals`, `/api/servers`,
// `/api/boards`, `/api/git/wt-targets`, `/api/riff`, and `/api/windows/*/fork`
// routes so no live tmux or `wt` process is required. `beforeEach` disables the
// compose strip so keyboard shortcuts reach the launcher directly.

const SERVER = "default";

const WT_TARGETS = {
  inGitRepo: true,
  repoRoot: "/home/user/repo.worktrees/arctic-treefrog",
  head: { branch: "arctic-treefrog", sha: "a91c4e2", detached: false, ahead: 3, behind: 1 },
  defaultBase: "origin/main",
  branches: [
    { name: "origin/main", kind: "remote", sha: "c8e12a0", subject: "Default remote branch" },
    {
      name: "feat/ws-backpressure",
      kind: "local",
      sha: "e51b309",
      subject: "WS backpressure fix",
      worktree: { name: "calm-badger", path: "/home/user/repo.worktrees/calm-badger" },
    },
    { name: "feat/new-branch", kind: "local", sha: "99a4b12", subject: "No worktree yet" },
  ],
  tags: [{ name: "v3.26.0", sha: "1c77f04", subject: "Release v3.26.0" }],
  prs: [
    { number: 1421, title: "feat(desktop): native web-tile zoom memory", branch: "feat/web-zoom", state: "open", ci: "pass", isFork: false },
    { number: 1398, title: "chore: add nix flake", branch: "contrib:nix", state: "open", ci: "pass", isFork: true },
  ],
};

function sessionsPayload(inGit = true) {
  return JSON.stringify([
    {
      name: "dev",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: inGit ? "arctic-treefrog" : "scratch",
          worktreePath: inGit ? "/home/user/repo.worktrees/arctic-treefrog" : "/tmp/scratch",
          activity: "active",
          isActiveWindow: true,
          activityTimestamp: 0,
          agentState: "idle",
          agentProvider: "claude",
          agentCanFork: true,
          agentCanExport: true,
          panes: [
            {
              paneId: "%1",
              paneIndex: 0,
              cwd: inGit ? "/home/user/repo.worktrees/arctic-treefrog" : "/tmp/scratch",
              command: "claude",
              isActive: true,
              ...(inGit ? { gitBranch: "arctic-treefrog" } : {}),
            },
          ],
        },
      ],
    },
  ]);
}

async function setupWtLauncherMocks(page: Page, inGit = true) {
  const riffBodies: Array<Record<string, unknown>> = [];
  const forkUrls: string[] = [];

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ json: { ok: true } }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
  );
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/git/wt-targets*", (route) =>
    route.fulfill({ json: inGit ? WT_TARGETS : { inGitRepo: false } }),
  );
  await page.route("**/api/riff*", async (route) => {
    const raw = route.request().postData() ?? "{}";
    riffBodies.push(JSON.parse(raw) as Record<string, unknown>);
    await route.fulfill({
      json: { server: SERVER, session: "dev", window: "riff-wt", windowId: "" },
    });
  });
  await page.route("**/api/windows/*/fork*", async (route) => {
    forkUrls.push(route.request().url());
    await route.fulfill({
      json: { server: SERVER, session: "dev", window: "fork-wt", windowId: "" },
    });
  });

  await mockStateSocket(page, { sessions: sessionsPayload(inGit) });
  return { riffBodies, forkUrls };
}

async function openTabLauncherFromPalette(page: Page) {
  const input = await openPalette(page);
  await input.fill("Tab: New Tab Launcher");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "New Tab" })).toBeVisible();
}

test.beforeEach(async ({ page }) => {
  await seedComposeStrip(page, false);
});

test.describe("tab launcher W1 worktree options", () => {
  /**
   * Proves: Under Auto, all Column-2 worktree launches (`4`/`5`/`6`) default
   * uniformly to current checkout `HEAD` (`HEAD (arctic-treefrog)`), sending
   * `windowId` and omitting `worktreeBase`/`worktreeFetch`, while `origin/main`
   * stays one pick away inside `W`.
   *
   * Steps:
   * 1. Mock git targets inside feature worktree `arctic-treefrog` with `defaultBase: "origin/main"`.
   * 2. Open `Tab: New Tab Launcher`; verify pill, card `4`, card `5`, and card `6` all show `HEAD (arctic-treefrog)` and pill `title` carries the full untruncated label.
   * 3. Press `5` → verify `POST /api/riff` sends `session: "dev"` and `windowId: "@1"` with no `worktreeBase` or `worktreeFetch`.
   * 4. Reopen launcher, open `W`, pick `origin/main`, verify pill switches to `origin/main ↻`, and press `5` → verify `POST /api/riff` sends `worktreeBase: "origin/main"` and `worktreeFetch: true`.
   * 5. Reopen launcher and press `6` → verify `POST /api/windows/@1/fork` uses `where=worktree` with no explicit `worktreeBase` override.
   */
  test("Auto defaults all worktrees to current checkout HEAD (<branch>) and lets W override to origin/main ↻", async ({
    page,
  }) => {
    const { riffBodies, forkUrls } = await setupWtLauncherMocks(page, true);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("arctic-treefrog").first()).toBeVisible();

    await openTabLauncherFromPalette(page);
    const pill = page.getByTestId("launcher-wt-pill");
    await expect(pill).toContainText("HEAD (arctic-treefrog)");
    await expect(pill).toHaveAttribute("title", "HEAD (arctic-treefrog) — Worktree target options (W)");
    await expect(page.getByTestId("launcher-option-term-wt")).toContainText("HEAD (arctic-treefrog)");
    await expect(page.getByTestId("launcher-option-agent-wt")).toContainText("HEAD (arctic-treefrog)");
    await expect(page.getByTestId("launcher-option-fork-wt")).toContainText("HEAD (arctic-treefrog)");

    await page.keyboard.press("5");
    await expect.poll(() => riffBodies.length).toBe(1);
    expect(riffBodies[0]).toEqual({
      session: "dev",
      windowId: "@1",
    });

    await openTabLauncherFromPalette(page);
    await page.keyboard.press("w");
    await page.getByTestId("launcher-wt-item-base-origin/main").click();
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("origin/main ↻");
    await page.keyboard.press("5");
    await expect.poll(() => riffBodies.length).toBe(2);
    expect(riffBodies[1]).toMatchObject({
      session: "dev",
      windowId: "@1",
      worktreeBase: "origin/main",
      worktreeFetch: true,
    });

    await openTabLauncherFromPalette(page);
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("HEAD (arctic-treefrog)");
    await page.keyboard.press("6");
    await expect.poll(() => forkUrls.length).toBe(1);
    expect(forkUrls[0]).toContain("where=worktree");
    expect(forkUrls[0]).not.toContain("worktreeBase=");
  });

  /**
   * Proves: Pressing `W` opens the 4-tab searchable popover, typing `#<digits>`
   * auto-switches to `PR #`, fork PRs render disabled, `Reset Auto` restores
   * `HEAD (<branch>)`, and `Esc` closes the popover before dismissing the launcher.
   *
   * Steps:
   * 1. Open launcher; press `W` → verify `launcher-wt-popover` opens with search focused and all 4 tabs visible.
   * 2. Switch to `PR #` tab → verify fork PR `#1398` is disabled with `fork (use checkout)`.
   * 3. Switch back to `New off base`, type `#1500` in search → verify auto-switch to `PR #`, press `Enter` → pill shows `PR #1500`.
   * 4. Reopen `W`, click `Reset Auto` → pill restores `HEAD (arctic-treefrog)`; reopen `W`, press `Esc` once → popover closes while launcher stays open; press `Esc` again → launcher closes.
   */
  test("4-tab W popover supports #N auto-switch, fork-PR guard, Reset Auto, and two-step Esc", async ({
    page,
  }) => {
    const { riffBodies } = await setupWtLauncherMocks(page, true);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("arctic-treefrog").first()).toBeVisible();

    await openTabLauncherFromPalette(page);
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("HEAD (arctic-treefrog)");

    await page.keyboard.press("w");
    await expect(page.getByTestId("launcher-wt-popover")).toBeVisible();
    await expect(page.getByTestId("launcher-wt-search")).toBeFocused();
    await expect(page.getByTestId("launcher-wt-tab-base")).toBeVisible();
    await expect(page.getByTestId("launcher-wt-tab-checkout")).toBeVisible();
    await expect(page.getByTestId("launcher-wt-tab-pr")).toBeVisible();
    await expect(page.getByTestId("launcher-wt-tab-temp")).toBeVisible();

    await page.getByTestId("launcher-wt-tab-pr").click();
    await expect(page.getByTestId("launcher-wt-item-pr-1398")).toBeDisabled();
    await expect(page.getByTestId("launcher-wt-item-pr-1398")).toContainText("fork (use checkout)");

    await page.getByTestId("launcher-wt-tab-base").click();
    await page.getByTestId("launcher-wt-search").fill("#1500");
    await expect(page.getByTestId("launcher-wt-tab-pr")).toHaveAttribute("aria-selected", "true");
    await page.keyboard.press("Enter");
    await expect(page.getByTestId("launcher-wt-popover")).toBeHidden();
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("PR #1500");

    await page.keyboard.press("w");
    await expect(page.getByTestId("launcher-wt-reset-auto")).toBeVisible();
    await page.getByTestId("launcher-wt-reset-auto").click();
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("HEAD (arctic-treefrog)");

    await page.keyboard.press("w");
    await expect(page.getByTestId("launcher-wt-popover")).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByTestId("launcher-wt-popover")).toBeHidden();
    await expect(page.getByRole("dialog", { name: "New Tab" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog", { name: "New Tab" })).toBeHidden();

    // Launch PR #1500 via key 5
    await openTabLauncherFromPalette(page);
    await page.keyboard.press("w");
    await page.getByTestId("launcher-wt-search").fill("#1500");
    await page.keyboard.press("Enter");
    await page.keyboard.press("5");
    await expect.poll(() => riffBodies.length).toBe(1);
    expect(riffBodies[0]).toMatchObject({
      session: "dev",
      worktreePr: "1500",
    });
  });

  /**
   * Proves: Selecting an already-checked-out branch in Checkout reuses the
   * existing worktree (`where: "checkout"` + `cwd`), and Temp mode forwards
   * `worktreeTemp` + `worktreeInit`.
   *
   * Steps:
   * 1. Open launcher, press `W`, open `Checkout`, select `feat/ws-backpressure` badged `in calm-badger`.
   * 2. Verify Column 2 header reads `Existing WT · calm-badger` and pill reads `in calm-badger`.
   * 3. Press `5` → verify `POST /api/riff` sends `where: "checkout"` and `cwd: "/home/user/repo.worktrees/calm-badger"`.
   * 4. Reopen launcher, open `W`, switch to `Temp`, select `v3.26.0`, reopen `W`, toggle `--init`, click `Apply ↵`, and press `4` → verify `POST /api/riff` sends `kind: "shell"`, `worktreeTemp: "v3.26.0"`, and `worktreeInit: true`.
   */
  test("Checkout reuses existing worktree and Temp mode launches detached shell with --init", async ({
    page,
  }) => {
    const { riffBodies } = await setupWtLauncherMocks(page, true);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("arctic-treefrog").first()).toBeVisible();

    await openTabLauncherFromPalette(page);
    await page.keyboard.press("w");
    await page.getByTestId("launcher-wt-tab-checkout").click();
    const existingItem = page.getByTestId("launcher-wt-item-co-feat/ws-backpressure");
    await expect(existingItem).toContainText("in calm-badger");
    await existingItem.click();

    await expect(page.getByText("Existing WT · calm-badger")).toBeVisible();
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("in calm-badger");
    await page.keyboard.press("5");
    await expect.poll(() => riffBodies.length).toBe(1);
    expect(riffBodies[0]).toEqual({
      session: "dev",
      windowId: "@1",
      where: "checkout",
      cwd: "/home/user/repo.worktrees/calm-badger",
    });

    await openTabLauncherFromPalette(page);
    await page.keyboard.press("w");
    await page.getByTestId("launcher-wt-tab-temp").click();
    await page.getByTestId("launcher-wt-item-temp-v3.26.0").click();
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("temp v3.26.0");

    await page.keyboard.press("w");
    await page.getByTestId("launcher-wt-temp-init-check").check();
    await page.getByTestId("launcher-wt-apply").click();
    await page.keyboard.press("4");
    await expect.poll(() => riffBodies.length).toBe(2);
    expect(riffBodies[1]).toMatchObject({
      session: "dev",
      kind: "shell",
      worktreeTemp: "v3.26.0",
      worktreeInit: true,
    });
  });

  /**
   * Proves: Non-git workspaces hide the W1 pill and disable Column 2 cards.
   *
   * Steps:
   * 1. Mock session `dev` with a non-git window `/tmp/scratch`.
   * 2. Open `Tab: New Tab Launcher` → verify `launcher-wt-pill` is absent and `launcher-option-term-wt` is disabled with `"not a git repo"`.
   */
  test("non-git workspace hides W1 pill", async ({ page }) => {
    await setupWtLauncherMocks(page, false);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("scratch").first()).toBeVisible();
    await emitSessions(SERVER, sessionsPayload(false));

    await openTabLauncherFromPalette(page);
    await expect(page.getByTestId("launcher-wt-pill")).toBeHidden();
    await expect(page.getByTestId("launcher-option-term-wt")).toBeDisabled();
    await expect(page.getByTestId("launcher-option-term-wt")).toContainText("not a git repo");
  });
});
