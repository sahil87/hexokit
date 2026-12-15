/**
 * Demo: (1) a sleeping/offline second viewer reconnecting `/ws/terminals` with
 * a stale tab no longer yanks the active viewer away (Before: yanked from
 * `active-work` to `stale-tab`; After: stays on `active-work` via
 * `noSelect: true`), and (2) the group hover flyout displays the canonical
 * machine name instead of a raw loopback/IPv6 address.
 *
 * Runs only under `just demo reconnect-noselect-peer-names` against the
 * throwaway e2e rig on both desktop (1280×800) and mobile (375×812).
 *
 * Shared setup: beforeAll seeds one session with two windows (`active-work`
 * and `stale-tab`) on the rig's isolated tmux server; afterAll kills it.
 */
import { test, expect, beat } from "./_demo";
import { resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession } from "../e2e/_tmux";

const DEMO_SESSION = "demo-reconnect-peers";
const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("reconnect-noselect-peer-names demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION, {
      windows: [
        { name: "active-work", command: "sh -c 'printf \"ACTIVE WORK TAB\\n\"; exec cat'" },
        { name: "stale-tab", command: "sh -c 'printf \"STALE TAB\\n\"; exec cat'" },
      ],
    });
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  /**
   * Proves: a second viewer that went offline while on `stale-tab` does not
   * yank the active viewer off `active-work` when it comes back online, and
   * the group hover flyout displays the canonical machine name rather than a
   * raw IP address.
   *
   * Steps:
   * 1. Open `stale-tab` on Page 1 and in a second context (`ctx2`), verifying
   *    both relay streams attach.
   * 2. On desktop, hover the session row to show the 2-viewer flyout card
   *    (Before: raw loopback IP; After: canonical machine name).
   * 3. Take `ctx2` offline (simulating a sleeping second device stuck on
   *    `stale-tab`), then switch Page 1 to `active-work`.
   * 4. Bring `ctx2` back online (simulating Dark Wake / reconnect); wait for
   *    `ctx2` to re-attach.
   * 5. On After, assert Page 1 remains on `active-work`; on Before, show the
   *    reproduced yank back to `stale-tab`.
   */
  test("stale viewer reconnect preserves active tab and flyout shows canonical peer names", async ({
    page,
    browser,
  }, testInfo) => {
    test.setTimeout(90_000);
    const isMobile = testInfo.project.name === "mobile";

    await page.goto(`/${TMUX_SERVER}`);
    const activeWin = await resolveWindow(page, TMUX_SERVER, DEMO_SESSION, "active-work");
    const staleWin = await resolveWindow(page, TMUX_SERVER, DEMO_SESSION, "stale-tab");

    const staleUrl = `/${TMUX_SERVER}/${encodeURIComponent(staleWin.windowId)}`;
    await page.goto(staleUrl);
    await expect(page.locator(".xterm").first()).toBeVisible({ timeout: READY_TIMEOUT });

    // Second viewer opens stale-tab in its own browser context.
    const ctx2 = await browser.newContext({ viewport: { width: 900, height: 500 } });
    const page2 = await ctx2.newPage();
    try {
      await page2.goto(staleUrl);
      await expect(page2.locator(".xterm").first()).toBeVisible({ timeout: READY_TIMEOUT });

      // Wait for both viewers to show on the session row.
      const navToggle = page.getByRole("button", { name: "Toggle navigation" });
      const sidebar = isMobile
        ? page.getByRole("dialog", { name: "Navigation" })
        : page.locator("aside");
      if (isMobile) {
        await navToggle.click();
        await expect(sidebar).toBeVisible({ timeout: READY_TIMEOUT });
      }
      const sessionRow = sidebar.locator(`[data-session-row="${TMUX_SERVER}:${DEMO_SESSION}"]`);
      const badge = sessionRow.getByTestId("viewer-badge");
      await expect(badge).toHaveText("2", { timeout: READY_TIMEOUT });

      if (!isMobile) {
        await sessionRow.hover();
        const viewersBlock = page.getByTestId("row-flyout-viewers");
        await expect(viewersBlock).toContainText("2 viewers", { timeout: READY_TIMEOUT });
        if (!BEFORE) {
          const health = (await (await page.request.get("/api/health")).json()) as {
            instanceName?: string;
            hostname?: string;
          };
          const expectedPeer =
            health.instanceName?.trim() || health.hostname?.trim().split(".")[0] || "local";
          await expect(viewersBlock).toContainText(expectedPeer, { timeout: READY_TIMEOUT });
        }
        await beat(page, 1_800);
        // Move pointer off the row so the flyout closes cleanly.
        await page.mouse.move(600, 400);
      } else {
        await beat(page, 1_000);
        await navToggle.click();
      }

      // Take ctx2 offline while it is parked on stale-tab (sleeping laptop).
      await ctx2.setOffline(true);
      await page.waitForTimeout(500);

      // Page 1 switches to active-work while ctx2 is offline.
      if (isMobile) {
        await navToggle.click();
        await expect(sidebar).toBeVisible({ timeout: READY_TIMEOUT });
      }
      const activeIdPattern = new RegExp(
        `/${TMUX_SERVER}/(?:%40|@)?${activeWin.windowId.replace("@", "")}$`,
      );
      await sidebar.getByRole("button", { name: /active-work/ }).first().click();
      await expect(page).toHaveURL(activeIdPattern, {
        timeout: READY_TIMEOUT,
      });
      await beat(page, 1_200);

      // Bring ctx2 back online so its RelayMux reconnects with stale-tab.
      await ctx2.setOffline(false);
      await page.waitForTimeout(3_000);

      if (!BEFORE) {
        // After: noSelect: true keeps Page 1 right on active-work.
        await expect(page).toHaveURL(activeIdPattern, { timeout: READY_TIMEOUT });
      }
      await beat(page, 1_800);
    } finally {
      await ctx2.close();
    }
  });
});
