import { test, expect } from "@playwright/test";
import { READY_TIMEOUT, gotoServerReady } from "./_ready";
import { TMUX_SERVER, TMUX_FAMILY, createSession, killServer, killSession } from "./_tmux";

/**
 * Behavioural contract for the unified `WORK` section's collapsible
 * multi-select workspace filter bar (`All` + single-line workspace chips),
 * Quiet Swatch workspace headers in multi-workspace views, single-workspace
 * header hiding, collapsed filter pill, persistence across reload, and compact
 * `10.5px` PANE/HOST register typography.
 *
 * Shared setup: `beforeAll` creates one session on the default e2e tmux
 * server (`E2E_TMUX_SERVER`) and a second tmux server (named inside this
 * worktree's socket family off the `TMUX_FAMILY` anchor with `process.pid`
 * embedded so the automatic post-sweep can parse it) with its own session —
 * two distinct servers are required so workspace filtering and Quiet Swatch
 * headers are observable. `afterAll` kills the session on the default server
 * and kills the second tmux server. All tests run at desktop 1024×768.
 */

const TMUX_SERVER_A = TMUX_SERVER;
const TMUX_SERVER_B = `${TMUX_FAMILY}scope-${process.pid}-${Date.now().toString().slice(-6)}`;
const SESSION_A = `e2e-scope-a-${Date.now()}`;
const SESSION_B = `e2e-scope-b-${Date.now()}`;
const DESKTOP_VIEWPORT = { width: 1024, height: 768 };

test.describe("Sidebar — WORK workspace filter & density", () => {
  test.beforeAll(() => {
    createSession(SESSION_A, { server: TMUX_SERVER_A });
    createSession(SESSION_B, { server: TMUX_SERVER_B });
  });

  test.afterAll(() => {
    killSession(SESSION_A, { server: TMUX_SERVER_A });
    killServer(TMUX_SERVER_B);
  });

  /**
   * Proves: default single-workspace mode hides the redundant workspace header
   * and shows only A's groups; clicking `All` shows Quiet Swatch headers for A
   * and B; multi-select clicking A then B filters to A + B with `2 selected`,
   * collapsing the filter bar shows a dismissible pill, and clicking `×`
   * clears back to `All`.
   *
   * Steps:
   * 1. Set desktop viewport and navigate to `/${TMUX_SERVER_A}`; wait for `Connected`.
   * 2. Assert A's filter chip is pressed, `[data-server='A']` and `[data-server='B']`
   *    headers are absent (single-workspace header hidden), and A's group row is visible.
   * 3. Click `All`; assert `All` is pressed and Quiet Swatch headers for A and B appear.
   * 4. Click A's chip to narrow back to A (headers hide), then click B's chip to
   *    multi-select A + B; assert `2 selected` and both headers appear.
   * 5. Click `Toggle workspace filter` to collapse the pane; assert the filter
   *    bar unmounts and the `[2 workspaces ×]` pill renders in the `WORK` header.
   * 6. Click `Clear workspace filter` (`×`); assert the pill disappears and `All`
   *    is restored.
   */
  test("default hides single-workspace header; All, multi-select, and collapsed pill work end-to-end", async ({
    page,
  }) => {
    test.setTimeout(30_000);
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER_A);

    const chipA = page.getByTestId(`work-filter-chip-${TMUX_SERVER_A}`);
    const chipB = page.getByTestId(`work-filter-chip-${TMUX_SERVER_B}`);
    const allChip = page.getByTestId("work-filter-all");

    await expect(chipA).toHaveAttribute("aria-pressed", "true", { timeout: 10_000 });
    await expect(allChip).toHaveAttribute("aria-pressed", "false");
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toHaveCount(0);
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toHaveCount(0);
    await expect(page.locator(`[data-session-row='${TMUX_SERVER_A}:${SESSION_A}']`)).toBeVisible();

    // Widen to All: Quiet Swatch workspace headers appear for both A and B.
    await allChip.click();
    await expect(allChip).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toBeVisible();
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toBeVisible({ timeout: 10_000 });

    // Narrow to A (header hides), then add B (multi-select: 2 selected, headers visible).
    await chipA.click();
    await expect(chipA).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toHaveCount(0);

    await chipB.click();
    await expect(chipA).toHaveAttribute("aria-pressed", "true");
    await expect(chipB).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByTestId("work-filter-count")).toHaveText("2 selected");
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toBeVisible();
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toBeVisible();

    // Collapse the filter pane -> dismissible pill surfaces in the WORK header.
    const filterToggle = page.getByRole("button", { name: "Toggle workspace filter" });
    await filterToggle.click();
    await expect(filterToggle).toHaveAttribute("aria-expanded", "false");
    await expect(page.getByTestId("work-filter-bar")).toHaveCount(0);
    await expect(page.getByTestId("work-filter-pill")).toContainText("2 workspaces");

    // Clear via pill × -> restores All without reopening the pane.
    await page.getByRole("button", { name: "Clear workspace filter" }).click();
    await expect(page.getByTestId("work-filter-pill")).toHaveCount(0);
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toBeVisible();
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toBeVisible();
  });

  /**
   * Proves: selecting `All` and collapsing the filter bar both persist across
   * a full page reload (`hexokit-panel-sessions-scope` + `hexokit-panel-server`).
   *
   * Steps:
   * 1. Navigate to `/${TMUX_SERVER_A}`, click `All`, and wait for B's Quiet Swatch header.
   * 2. Collapse the filter bar via `Toggle workspace filter`.
   * 3. Reload the page and wait for `Connected`.
   * 4. Assert the filter bar stays collapsed (`aria-expanded="false"`) and both
   *    A and B workspace headers remain visible.
   */
  test("All scope and filter-pane collapse persist across reload", async ({ page }) => {
    test.setTimeout(30_000);
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER_A);

    await page.getByTestId("work-filter-all").click();
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toBeVisible({ timeout: 10_000 });

    const filterToggle = page.getByRole("button", { name: "Toggle workspace filter" });
    await filterToggle.click();
    await expect(filterToggle).toHaveAttribute("aria-expanded", "false");

    await page.reload({ waitUntil: "domcontentloaded" });
    await expect(page.getByTestId("status-bar").locator("[aria-label='Connected']")).toBeVisible({
      timeout: READY_TIMEOUT,
    });

    await expect(page.getByRole("button", { name: "Toggle workspace filter" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    await expect(page.getByTestId("work-filter-bar")).toHaveCount(0);
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toBeVisible();
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toBeVisible({ timeout: 10_000 });
  });

  /**
   * Proves: on a board route (`/board/conductors`), the `WORK` filter bar
   * narrows to the remembered workspace (`hexokit-server`) by default and
   * widens to all workspaces when `All` is clicked.
   *
   * Steps:
   * 1. Navigate to `/${TMUX_SERVER_A}` so `hexokit-server` records A.
   * 2. Click `Conductors` in the fleet strip to navigate to `/board/conductors`.
   * 3. Assert A's filter chip is pressed and A's group row renders without a
   *    workspace header while B's header is absent.
   * 4. Click `All`; assert Quiet Swatch headers for both A and B appear.
   * 5. Click A's chip; assert B's header disappears again.
   */
  test("WORK filter bar continues to filter workspaces when on a board route", async ({
    page,
  }) => {
    test.setTimeout(30_000);
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER_A);
    await expect(page.locator(`[data-session-row='${TMUX_SERVER_A}:${SESSION_A}']`)).toBeVisible({
      timeout: 10_000,
    });

    await page.getByRole("button", { name: /^Conductors/ }).click();
    await expect(page).toHaveURL(/\/board\/conductors$/);

    const chipA = page.getByTestId(`work-filter-chip-${TMUX_SERVER_A}`);
    const allChip = page.getByTestId("work-filter-all");
    await expect(chipA).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toHaveCount(0);

    await allChip.click();
    await expect(allChip).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(`[data-server='${TMUX_SERVER_A}']`)).toBeVisible();
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toBeVisible({ timeout: 10_000 });

    await chipA.click();
    await expect(chipA).toHaveAttribute("aria-pressed", "true");
    await expect(page.locator(`[data-server='${TMUX_SERVER_B}']`)).toHaveCount(0);
  });

  /**
   * Proves: toggling PANE and HOST sections on renders their register rows at
   * the compact `10.5px` computed font size and `14px` line-height.
   *
   * Steps:
   * 1. Navigate to `/${TMUX_SERVER_A}` at desktop viewport.
   * 2. Toggle Pane and Host sections on via the 3-button section rail.
   * 3. Measure computed `fontSize` and `lineHeight` on the HOST `cpu` row and
   *    assert `10.5px` and `14px`.
   */
  test("PANE and HOST sidebar panels render at compact 10.5px / 14px register typography", async ({
    page,
  }) => {
    test.setTimeout(30_000);
    await page.setViewportSize(DESKTOP_VIEWPORT);
    await gotoServerReady(page, TMUX_SERVER_A);

    await page.getByRole("button", { name: "Toggle Pane section" }).click();
    await page.getByRole("button", { name: "Toggle Host section" }).click();

    const cpuLabel = page.locator("nav[aria-label='Groups']").getByText("cpu", { exact: true });
    await expect(cpuLabel).toBeVisible({ timeout: 10_000 });
    const metricsStyle = await cpuLabel.evaluate((el) => {
      const s = getComputedStyle(el);
      return { fontSize: s.fontSize, lineHeight: s.lineHeight };
    });
    expect(metricsStyle.fontSize).toBe("10.5px");
    expect(metricsStyle.lineHeight).toBe("14px");
  });
});
