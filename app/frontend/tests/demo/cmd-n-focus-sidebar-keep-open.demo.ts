/**
 * Demo: Cmd+N Workspace Launcher filter auto-focus & sidebar workspace tree
 * keep-open across cross-workspace tab navigation.
 *
 * Works identically on merge-base (Before: typing after bloom does not enter
 * the unfocused filter input; clicking a tab in Workspace B auto-collapses
 * Workspace A) and PR head (After: filter input is immediately focused so
 * typing filters directly without `/`, single `Esc` dismisses on empty filter,
 * and Workspace A stays expanded after switching to a tab in Workspace B).
 *
 * Runs under `just demo cmd-n-focus-sidebar-keep-open --before` on both
 * desktop and mobile viewports.
 */
import { test, expect, beat } from "./_demo";
import { gotoServerReady, seedComposeStrip } from "../e2e/_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "../e2e/_tmux";

const SERVER_A = TMUX_SERVER;
const SERVER_B = `${TMUX_FAMILY}demo-ko-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = `demo-ko-a-${Date.now()}`;
const SESSION_B = `demo-ko-b-${Date.now()}`;

const SAMPLE_REPOS = [
  {
    name: "hexokit",
    path: "/home/u/code/shllai/hexokit",
    url: "git@github.com:shllai/hexokit.git",
    group: "shllai",
    cloned: true,
  },
  {
    name: "fab-kit",
    path: "/home/u/code/shllai/fab-kit",
    url: "git@github.com:shllai/fab-kit.git",
    group: "shllai",
    cloned: true,
  },
  {
    name: "loom",
    path: "/home/u/code/wvrdz/loom",
    url: "git@github.com:wvrdz/loom.git",
    group: "wvrdz",
    cloned: true,
  },
];

test.describe("cmd-n-focus-sidebar-keep-open demo", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: SERVER_A, windows: ["alpha-tab"] });
    createSession(SESSION_B, { server: SERVER_B, windows: ["beta-tab"] });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: SERVER_A });
    killServer(SERVER_B);
  });

  /**
   * Proves:
   * - Opening the Workspace Launcher auto-focuses the Smart Filter input so
   *   typing immediately filters repos without pressing `/` first, and single
   *   `Esc` dismisses on an empty filter.
   * - Navigating to a tab in a second workspace keeps the previous workspace
   *   tree expanded in the left sidebar instead of auto-collapsing it.
   *
   * Steps:
   * 1. Seed `all` scope, mock `/api/hop/repos`, and navigate to `/${SERVER_A}`.
   * 2. On desktop (or mobile drawer), expand `${SERVER_B}` and click `beta-tab`
   *    — observe whether `${SERVER_A}` remains expanded (Before: collapses;
   *    After: stays expanded).
   * 3. Open the Workspace Launcher (`+ New` -> `Workspaces & repos…`), dwell
   *    on the cursor/focus state, type `loom` directly without pressing `/`,
   *    then press `Escape` to clear and `Escape` again to dismiss.
   */
  test("sidebar workspace keep-open and Cmd+N filter auto-focus", async ({ page }, info) => {
    const isMobile = info.project.name === "mobile";
    await seedComposeStrip(page, false);
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-panel-sessions-scope", "all");
    });
    await page.route("**/api/hop/repos*", (route) =>
      route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ status: "ready", repos: SAMPLE_REPOS }),
      }),
    );

    if (isMobile) {
      await page.goto(`/${SERVER_A}`);
      await expect(page.getByRole("button", { name: "Toggle navigation" })).toBeVisible({
        timeout: 15_000,
      });
      await beat(page, 500);
      await page.getByRole("button", { name: "Toggle navigation" }).click();
      await beat(page, 500);
    } else {
      await gotoServerReady(page, SERVER_A);
      await beat(page, 600);
    }

    // 1. Expand Server B and click into beta-tab — observe Server A's tree state.
    const expandB = page.locator(`[data-server='${SERVER_B}'] button[aria-label*='Expand']`);
    await expect(expandB).toBeVisible({ timeout: 10_000 });
    await expandB.click();
    await beat(page, 500);

    const betaTab = page.getByRole("navigation", { name: "Groups" }).getByText("beta-tab").first();
    await expect(betaTab).toBeVisible({ timeout: 10_000 });
    await betaTab.click();
    await expect(page).toHaveURL(new RegExp(`/${SERVER_B}/\\d+(?:$|[/?#])`));
    await beat(page, 700);

    if (isMobile) {
      await page.getByRole("button", { name: "Toggle navigation" }).click();
      await beat(page, 900);
      return;
    }

    // 2. Desktop: open Workspace Launcher via + New split caret -> Workspaces & repos…
    const newCaret = page.getByTestId("new-split-caret").first();
    await expect(newCaret).toBeVisible({ timeout: 10_000 });
    await newCaret.click();
    await beat(page, 400);
    await page
      .getByTestId("new-split-menu")
      .getByRole("menuitem", { name: /Workspaces & repos/i })
      .click();

    const dialog = page.getByRole("dialog", { name: "New Workspace and Containers" });
    await expect(dialog).toBeVisible({ timeout: 5_000 });
    await beat(page, 600);

    // 3. Immediately type without clicking the input or pressing `/`
    await page.keyboard.type("loom");
    await beat(page, 900);

    // 4. Press Escape to clear (After) and Escape again to dismiss
    await page.keyboard.press("Escape");
    await beat(page, 500);
    await page.keyboard.press("Escape");
    await beat(page, 500);
  });
});
