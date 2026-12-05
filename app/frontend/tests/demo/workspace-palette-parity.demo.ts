/**
 * Demo: palette parity for the GROUPS-pane workspace header, recorded for PR
 * evidence. Desktop: on a board with the sidebar closed, the palette offers
 * `Workspace: Fold/Unfold {B} groups` (it opens the sidebar and unfolds B) and
 * `Workspace: Overview {B}` (it opens B's overview). The before pass lists
 * neither on a board: overview entries were AppShell-only and there was no
 * fold entry. Mobile: with the drawer open on a tab, `Workspace: Overview {A}`
 * opens the overview and closes the drawer (the before pass leaves the drawer
 * covering the page).
 *
 * Runs only under `just demo workspace-palette-parity`
 * (playwright.demo.config.ts — testDir ./tests/demo), against the throwaway
 * e2e rig, once per project (desktop 1280x800, mobile 375x812).
 *
 * Shared setup: beforeAll seeds one session on the rig's primary tmux server
 * (A) and a second tmux server (B, inside this worktree's socket family) with
 * its own session; the desktop pass pins A's window to a board. afterAll
 * unpins it (`_boards.ts` registry) and kills both. Scope `all` and a closed
 * sidebar are seeded with `addInitScript`. An entry is only selected when it
 * is listed, so the before pass never sends the palette's `Ask operator`
 * fallback.
 */
import { test, expect, beat } from "./_demo";
import { openPalette, resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "../e2e/_tmux";
import { pinWindow, trackPin, unpinAll } from "../e2e/_boards";
import { join } from "node:path";
import type { Page, TestInfo } from "@playwright/test";

const SERVER_A = TMUX_SERVER;
const SERVER_B = `${TMUX_FAMILY}pal-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = "demo-palette-a";
const SESSION_B = "demo-palette-b";
const BOARD = `demo-palette-${Date.now()}`;

/** Save a still beside the video. Skipped outside scripts/demo.sh. */
async function shoot(page: Page, info: TestInfo, label: string): Promise<void> {
  const outDir = process.env.DEMO_OUT_DIR;
  const name = process.env.DEMO_NAME;
  if (!outDir || !name) return;
  const variant = process.env.DEMO_VARIANT;
  await page.screenshot({ path: join(outDir, `${name}${variant ? `-${variant}` : ""}-${info.project.name}-${label}.png`) });
}

/** Type `query` into a fresh palette; select the exact `label` entry if it is
 *  listed, else close the palette. Returns whether it was selected. */
async function runIfListed(page: Page, info: TestInfo, query: string, label: string, still: string): Promise<boolean> {
  const input = await openPalette(page);
  await input.fill(query);
  await beat(page, 1_500);
  await shoot(page, info, `${still}-palette`);
  const option = page.getByRole("option", { name: new RegExp(`^${label.replace(/[/]/g, "\\/")}`) });
  if ((await option.count()) === 0) {
    await page.keyboard.press("Escape");
    return false;
  }
  await option.first().click();
  return true;
}

test.describe("workspace-palette-parity demo", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: SERVER_A });
    createSession(SESSION_B, { server: SERVER_B });
  });

  test.afterAll(async ({ request }) => {
    await unpinAll(request);
    killSession(SESSION_A, { server: SERVER_A });
    killServer(SERVER_B);
  });

  /**
   * Proves: a reviewer can see the workspace Fold/Unfold and Overview palette
   * entries work on a board (desktop) and the Overview entry close the drawer
   * (mobile).
   *
   * Steps:
   * 1. Seed scope `all` and a closed sidebar; resolve A's window.
   * 2. Mobile: open A's tab, open the drawer, run `Workspace: Overview {A}`;
   *    `beat()`; save stills of the palette and the result; stop.
   * 3. Desktop: pin A's window to a board and open it; `beat()`.
   * 4. Run `Workspace: Fold/Unfold {B} groups` if listed; `beat()`.
   * 5. Run `Workspace: Overview {B}` if listed; `beat()`.
   *    Each step saves a still of the palette and of the result.
   */
  test("workspace palette entries on a board and on mobile", async ({ page }, info) => {
    const isMobile = info.project.name === "mobile";
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-panel-sessions-scope", "all");
      localStorage.setItem("hexokit-sidebar-open", "false");
    });
    await page.goto(`/${SERVER_A}`);
    const win = await resolveWindow(page, SERVER_A, SESSION_A);

    if (isMobile) {
      await page.goto(`/${SERVER_A}/${encodeURIComponent(win.windowId)}`);
      const toggle = page.getByRole("button", { name: "Toggle navigation" });
      await expect(toggle).toBeVisible({ timeout: READY_TIMEOUT });
      await toggle.click();
      await beat(page, 1_500);
      await runIfListed(page, info, `Workspace: Overview ${SERVER_A}`, `Workspace: Overview ${SERVER_A}`, "overview");
      await beat(page, 2_500);
      await shoot(page, info, "overview-result");
      return;
    }

    await pinWindow(page.request, BOARD, SERVER_A, win.windowId);
    trackPin({ board: BOARD, server: SERVER_A, windowId: win.windowId });
    await page.goto(`/board/${BOARD}`);
    await expect(page.getByRole("button", { name: "Switch board" })).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 1_500);

    await runIfListed(page, info, `Fold/Unfold ${SERVER_B}`, `Workspace: Fold/Unfold ${SERVER_B} groups`, "fold");
    await beat(page, 2_500);
    await shoot(page, info, "fold-result");
    await runIfListed(page, info, `Workspace: Overview ${SERVER_B}`, `Workspace: Overview ${SERVER_B}`, "overview");
    await beat(page, 2_500);
    await shoot(page, info, "overview-result");
  });
});
