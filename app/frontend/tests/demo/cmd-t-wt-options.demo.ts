/**
 * Demo: W1 Column-2 Worktree (`wt`) Options Pill & 4-Tab Searchable Popover in
 * `TabLauncherOverlay` (`⌘T` / `⌘D`), demonstrating the uniform `HEAD (<branch>)`
 * default across fresh and forked worktrees (`4`/`5`/`6`), overriding via `W`
 * (`origin/main ↻`, `#N` PR auto-switch), and existing-worktree reuse in Checkout.
 *
 * Runs under `just demo cmd-t-wt-options --desktop-only` (desktop-only surface
 * because `TabLauncherOverlay` is mounted only when `!isMobile`).
 *
 * Shared setup: all tmux, SSE, git wt-targets, and riff routes are stubbed in
 * the browser via `mockStateSocket` and `page.route` so recordings never touch
 * live user sessions.
 */
import { test, expect, beat } from "./_demo";
import { openPalette, seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const WT_TARGETS = {
  inGitRepo: true,
  repoRoot: "/home/user/hexokit.worktrees/arctic-treefrog",
  head: { branch: "arctic-treefrog", sha: "a91c4e2", detached: false, ahead: 3, behind: 1 },
  defaultBase: "origin/main",
  branches: [
    { name: "origin/main", kind: "remote", sha: "c8e12a0", subject: "Default remote branch" },
    {
      name: "feat/ws-backpressure",
      kind: "local",
      sha: "e51b309",
      subject: "WS backpressure fix",
      worktree: { name: "calm-badger", path: "/home/user/hexokit.worktrees/calm-badger" },
    },
    { name: "feat/cron-backoff-ui", kind: "local", sha: "99a4b12", subject: "Cron backoff UI" },
  ],
  tags: [{ name: "v3.26.0", sha: "1c77f04", subject: "Release v3.26.0" }],
  prs: [
    { number: 1421, title: "feat(desktop): native web-tile zoom memory", branch: "feat/web-zoom", state: "open", ci: "pass", isFork: false },
    { number: 1398, title: "chore: add nix flake", branch: "contrib:nix", state: "open", ci: "pass", isFork: true },
  ],
};

function sessionsJson() {
  return JSON.stringify([
    {
      name: "dev",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "arctic-treefrog",
          worktreePath: "/home/user/hexokit.worktrees/arctic-treefrog",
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
              cwd: "/home/user/hexokit.worktrees/arctic-treefrog",
              command: "claude",
              isActive: true,
              gitBranch: "arctic-treefrog",
            },
          ],
        },
      ],
    },
  ]);
}

test.describe("cmd-t-wt-options demo", () => {
  /**
   * Proves: On desktop, `TabLauncherOverlay` renders the W1 Column-2 header
   * pill (`HEAD (arctic-treefrog) [W]`) uniformly across fresh and forked
   * worktrees, supports 4-tab `W` navigation including `#N` PR entry and
   * existing-worktree reuse, and launches with the chosen worktree options.
   *
   * Steps:
   * 1. Skip on mobile (`TabLauncherOverlay` is desktop-only). Stub routes and load `/default/1`.
   * 2. Open `Tab: New Tab Launcher` from the palette; pause on the `HEAD (arctic-treefrog)` default across the pill and cards `4`/`5`/`6`.
   * 3. Press `W` to open the 4-tab popover, type `#1421` to demonstrate PR auto-switch, inspect `Checkout` (`in calm-badger`), pick it, and press `5` to launch.
   */
  test("desktop W1 worktree pill and 4-tab popover flow", async ({ page }, testInfo) => {
    if (testInfo.project.name === "mobile") {
      test.skip(true, "TabLauncherOverlay is desktop-only (!isMobile)");
    }

    await seedComposeStrip(page, false);
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
    );
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ json: { ok: true } }),
    );
    await page.route("**/api/git/wt-targets*", (route) =>
      route.fulfill({ json: WT_TARGETS }),
    );
    const riffBodies: Array<Record<string, unknown>> = [];
    await page.route("**/api/riff*", async (route) => {
      riffBodies.push(JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>);
      await route.fulfill({
        json: { server: SERVER, session: "dev", window: "calm-badger", windowId: "" },
      });
    });

    await mockStateSocket(page, { sessions: sessionsJson() });
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("arctic-treefrog").first()).toBeVisible();
    await beat(page, 600);

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Tab: New Tab Launcher");
    await page.keyboard.press("Enter");
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("HEAD (arctic-treefrog)");
    await beat(page, 900);

    await page.keyboard.press("w");
    await expect(page.getByTestId("launcher-wt-popover")).toBeVisible();
    await beat(page, 600);

    await page.getByTestId("launcher-wt-search").fill("#1421");
    await expect(page.getByTestId("launcher-wt-tab-pr")).toHaveAttribute("aria-selected", "true");
    await beat(page, 700);

    await page.getByTestId("launcher-wt-search").fill("");
    await page.getByTestId("launcher-wt-tab-checkout").click();
    await expect(page.getByTestId("launcher-wt-item-co-feat/ws-backpressure")).toContainText(
      "in calm-badger",
    );
    await beat(page, 700);

    await page.getByTestId("launcher-wt-item-co-feat/ws-backpressure").click();
    await expect(page.getByTestId("launcher-wt-pill")).toContainText("in calm-badger");
    await beat(page, 700);

    await page.keyboard.press("5");
    await expect.poll(() => riffBodies.length).toBe(1);
    expect(riffBodies[0]).toEqual({
      session: "dev",
      windowId: "@1",
      where: "checkout",
      cwd: "/home/user/hexokit.worktrees/calm-badger",
    });
    await beat(page, 600);
  });
});
