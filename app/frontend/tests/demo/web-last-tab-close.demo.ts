/**
 * Demo: closing the last tab in the web surface closes the web surface itself,
 * recorded Before vs After for PR evidence on both desktop (1280×800) and
 * mobile (375×812) viewports.
 *
 * Shared setup: `beforeAll` creates one session on the rig's isolated tmux
 * server; `afterAll` kills it. The window starts in `h(tty,web)` with two
 * stubbed web tabs (`/proxy/3001/`, `/proxy/3002/`). Closing tab 2 leaves
 * tab 1 open; closing tab 1 (the last tab) leaves the empty onboarding tile
 * open on Before (forcing a second click on the surface close button) and
 * closes the web surface immediately on After.
 */
import { test, expect, beat } from "./_demo";
import { connectedIndicator, resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import {
  TMUX_SERVER,
  createSession,
  killSession,
  newWindow,
  setWindowOption,
  stampWebTabs,
  windowOption,
} from "../e2e/_tmux";
import { stubProxyPorts } from "../e2e/_web-tile";
import type { Page } from "@playwright/test";

const DEMO_SESSION = "demo-web-last-tab-close";

const tab = (page: Page, n: number) => page.locator(`[data-testid="web-tab"][data-index="${n}"]`);

test.describe("web-last-tab-close demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION);
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  /**
   * Proves: closing the last tab in a multi-tile web surface leaves an empty
   * onboarding surface open on Before and closes the web surface immediately
   * on After (desktop split returns to full-width terminal; mobile returns to
   * the terminal view).
   * Steps:
   * 1. Seed a window with `h(tty,web)` and two web tabs; navigate.
   * 2. On mobile, switch to the Web surface so the web tab strip is visible.
   * 3. Close tab 2 — web surface stays open with tab 1.
   * 4. Close tab 1 (the last tab) — wait for `@rk_win_web_1` to clear and
   *    dwell so Before (empty onboarding tile) vs After (surface closed,
   *    terminal visible) is clear in the recording.
   */
  test("closing the last web tab closes the web surface", async ({ page }, testInfo) => {
    const isMobile = testInfo.project.name === "mobile";
    await stubProxyPorts(page, 3001, 3002);

    const winName = `web-close-${isMobile ? "m" : "d"}-${Date.now()}`;
    newWindow(DEMO_SESSION, winName);
    const id = (await resolveWindow(page, TMUX_SERVER, DEMO_SESSION, winName)).windowId;
    stampWebTabs(id, ["/proxy/3001/", "/proxy/3002/"], 2);
    setWindowOption(id, "@rk_win_layout", "h(tty,web)");

    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(id)}`);
    if (isMobile) {
      const webToggle = page.getByRole("banner").getByRole("button", { name: "Web tile" });
      await expect(webToggle).toBeVisible({ timeout: READY_TIMEOUT });
      await webToggle.click();
    } else {
      await expect(connectedIndicator(page)).toBeVisible({ timeout: READY_TIMEOUT });
    }

    await expect(page.getByTestId("surface-tile-web")).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.getByTestId("web-tab")).toHaveCount(2);
    await beat(page, 1_200);

    // Close tab 2: one tab remains, so the web surface stays open.
    await tab(page, 2).getByTestId("web-tab-close").click();
    await expect(page.getByTestId("web-tab")).toHaveCount(1);
    await expect(page.getByTestId("surface-tile-web")).toBeVisible();
    await beat(page, 1_200);

    // Close tab 1 (the last tab): Before leaves onboarding open; After closes
    // the web surface immediately so the user does not click × twice. On
    // 375px mobile the centered pull-down tongue's 36px hit box sits over a
    // 200px first tab's trailing ×, so dispatch click directly on mobile.
    const lastClose = tab(page, 1).getByTestId("web-tab-close");
    if (isMobile) {
      await lastClose.dispatchEvent("click");
    } else {
      await lastClose.click();
    }
    await expect
      .poll(() => windowOption(id, "@rk_win_web_1"), { timeout: READY_TIMEOUT })
      .toBe("");
    await beat(page, 2_000);
  });
});
