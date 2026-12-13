/**
 * Demo: Sidebar Density (10.5px PANE/HOST registers) & Unified WORK Filter Bar,
 * recorded for PR evidence on both desktop (1280×800) and mobile (375×812).
 *
 * Before (merge base): standalone 2-row WORKSPACES panel, GROUPS & TABS header
 * with ALL/CUR chip, full-bleed colored workspace slabs in ALL mode, 4-button
 * section rail, and 12px / 16px PANE & HOST register rows.
 *
 * After (PR head): unified WORK section with headerless flex-wrap filter chips
 * (horizontal scroll on mobile), multi-select filtering, dismissible collapsed
 * active-filter pill, Quiet Swatch workspace headers with right-aligned counts
 * and indented groups (hidden when 1 workspace filtered), 3-button section
 * rail, and compact 10.5px / 14px PANE & HOST register rows.
 *
 * Shared setup: beforeAll seeds one session on the rig's primary tmux server
 * (A) and a second tmux server (B) inside this worktree's socket family;
 * afterAll kills both. The spec branches cleanly on the presence of
 * `work-filter-toggle` so the same file drives both Before and After passes.
 */
import { test, expect, beat } from "./_demo";
import { gotoWindow, resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "../e2e/_tmux";

const SERVER_A = TMUX_SERVER;
const SERVER_B = `${TMUX_FAMILY}demo-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = "demo-work-a";
const SESSION_B = "demo-work-b";

test.describe("sidebar-density-work-filter demo", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: SERVER_A });
    createSession(SESSION_B, { server: SERVER_B });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: SERVER_A });
    killServer(SERVER_B);
  });

  /**
   * Proves: desktop and mobile sidebars show the Before vs After contrast for
   * compact 10.5px PANE/HOST registers, the unified WORK header + collapsible
   * multi-select workspace filter bar, Quiet Swatch tree headers, and the
   * 3-button section rail.
   *
   * Steps:
   * 1. Open A's terminal window (on mobile, open the sidebar drawer).
   * 2. Toggle Pane and Host sections on via the section rail so both register
   *    panels are visible; pause with `beat()`.
   * 3. Widen to All workspaces (`work-filter-all` on After; `Toggle groups
   *    scope` on Before) so multi-workspace headers are visible; `beat()`.
   * 4. On After (desktop): narrow to A (single-workspace header hides), add B
   *    (multi-select `2 selected` + Quiet Swatch headers), collapse the filter
   *    bar to reveal the `[2 workspaces ×]` pill, and clear via `×`; `beat()`
   *    between each transition.
   */
  test("compact PANE/HOST registers and unified WORK filter bar", async ({ page }, info) => {
    test.setTimeout(90_000);
    const isMobile = info.project.name === "mobile";

    await page.goto(`/${SERVER_A}`);
    const win = await resolveWindow(page, SERVER_A, SESSION_A);
    const tabUrl = `/${SERVER_A}/${encodeURIComponent(win.windowId)}`;

    if (isMobile) {
      await page.goto(tabUrl);
      const navToggle = page.getByRole("button", { name: "Toggle navigation" });
      await expect(navToggle).toBeVisible({ timeout: READY_TIMEOUT });
      await beat(page);
      await navToggle.click();
    } else {
      await gotoWindow(page, SERVER_A, win.windowId);
    }

    // Turn on PANE and HOST so the 10.5px vs 12px register typography is clearly visible.
    await page.getByRole("button", { name: "Toggle Pane section" }).click();
    await page.getByRole("button", { name: "Toggle Host section" }).click();
    await beat(page, 1_800);

    const hasNewFilter = (await page.getByTestId("work-filter-toggle").count()) > 0;

    if (!hasNewFilter) {
      // Before pass: widen via legacy Toggle groups scope chip to show full-bleed slabs.
      await page.getByRole("button", { name: "Toggle groups scope" }).click();
      await beat(page, 2_000);
      return;
    }

    // After pass: show All workspaces (Quiet Swatch headers + indented groups).
    await page.getByTestId("work-filter-all").click();
    await expect(page.locator(`[data-server='${SERVER_B}']`)).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 1_800);

    if (isMobile) {
      await page.getByTestId("work-filter-toggle").click();
      await beat(page, 1_200);
      await page.getByTestId("work-filter-toggle").click();
      await beat(page, 1_200);
      return;
    }

    // Narrow to A (hides single workspace header), then multi-select A + B.
    await page.getByTestId(`work-filter-chip-${SERVER_A}`).click();
    await page.mouse.move(640, 400);
    await expect(page.locator(`[data-server='${SERVER_A}']`)).toHaveCount(0);
    await beat(page, 1_200);

    await page.getByTestId(`work-filter-chip-${SERVER_B}`).click();
    await page.mouse.move(640, 400);
    await expect(page.getByTestId("work-filter-count")).toHaveText("2 selected");
    await beat(page, 1_500);

    // Collapse filter pane -> dismissible `[2 workspaces ×]` pill in WORK header.
    await page.getByTestId("work-filter-toggle").click();
    await page.mouse.move(640, 400);
    await expect(page.getByTestId("work-filter-pill")).toBeVisible();
    await beat(page, 1_500);

    // Clear filter via × -> returns to All without reopening pane.
    await page.getByRole("button", { name: "Clear workspace filter" }).click();
    await page.mouse.move(640, 400);
    await expect(page.getByTestId("work-filter-pill")).toHaveCount(0);
    await beat(page, 1_500);
  });
});
