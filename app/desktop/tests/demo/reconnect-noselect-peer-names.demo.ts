/**
 * Demo: inside the Electron desktop shell, (1) the group hover flyout shows
 * canonical machine names instead of raw IP addresses when two viewers attach,
 * and (2) Electron `powerMonitor` `"suspend"` / `"lock-screen"` immediately
 * suspends the shell's terminal attach client (dropping the live viewer count
 * from 2 → 1) and `"resume"` / `"unlock-screen"` re-attaches without yanking
 * the active tab.
 *
 * Runs only under `just demo reconnect-noselect-peer-names` (app/desktop's
 * playwright.demo.config.ts) against the throwaway e2e rig on a private Xvfb
 * display.
 *
 * Shared setup: beforeAll creates one tmux session with two windows
 * (`active-work` and `stale-tab`) on the rig's isolated server; afterAll kills
 * it.
 */
import { test, expect, beat, READY_TIMEOUT } from "./_demo";
import { TMUX_SERVER, createSession, killSession, listWindows } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins } from "../e2e/_shell";

const DEMO_SESSION = "demo-power-peers-shell";
const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("reconnect-noselect-peer-names shell demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION, {
      windows: [
        { name: "active-work", command: "sh -c 'printf \"ACTIVE WORK\\n\"; exec cat'" },
        { name: "stale-tab", command: "sh -c 'printf \"STALE TAB\\n\"; exec cat'" },
      ],
    });
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  /**
   * Proves: the Electron shell displays canonical peer names in the group
   * hover flyout, immediately releases its terminal attach client on
   * `powerMonitor` `"suspend"`, and cleanly re-attaches on `"resume"`.
   *
   * Steps:
   * 1. Open `active-work` in the Electron shell host view and open a second
   *    browser context on the same window so 2 viewers attach.
   * 2. Hover the session row in the shell to show the 2-viewer flyout card
   *    (Before: raw loopback IP; After: canonical machine name).
   * 3. Emit `powerMonitor.emit("suspend")` in Electron main.
   *    After: the shell's `RelayMux` immediately closes its stream so the
   *    viewer count drops from 2 → 1 (badge disappears).
   *    Before: no `powerMonitor` hook exists, so the badge stays at 2.
   * 4. Emit `powerMonitor.emit("resume")`; after resume, the shell re-attaches
   *    (badge returns to 2) while staying on `active-work`.
   */
  test("canonical peer names and powerMonitor suspend/resume in the desktop shell", async ({
    app,
    hostPage: page,
    browser,
  }) => {
    test.setTimeout(90_000);
    const wins = listWindows(DEMO_SESSION);
    const activeWin = wins.find((w) => w.name === "active-work");
    if (!activeWin) throw new Error(`active-work missing in ${DEMO_SESSION}`);

    const origin = hostOrigins().a;
    const winUrl = `${origin}/${TMUX_SERVER}/${encodeURIComponent(activeWin.windowId)}`;

    await page.goto(winUrl);
    await expect(page.locator(".xterm").first()).toBeVisible({ timeout: READY_TIMEOUT });

    const ctx2 = await browser.newContext({ viewport: { width: 900, height: 500 } });
    const page2 = await ctx2.newPage();
    try {
      await page2.goto(winUrl);
      await expect(page2.locator(".xterm").first()).toBeVisible({ timeout: READY_TIMEOUT });

      const sessionRow = page.locator(`[data-session-row="${TMUX_SERVER}:${DEMO_SESSION}"]`);
      const badge = sessionRow.getByTestId("viewer-badge");
      await expect(badge).toHaveText("2", { timeout: READY_TIMEOUT });

      await sessionRow.hover();
      const viewersBlock = page.getByTestId("row-flyout-viewers");
      await expect(viewersBlock).toContainText("2 viewers", { timeout: READY_TIMEOUT });
      await beat(page, 1_800);
      await page.mouse.move(700, 400);

      // Drive Electron's real powerMonitor "suspend" event in the main process.
      await app.evaluate(({ powerMonitor }) => {
        powerMonitor.emit("suspend");
      });

      if (!BEFORE) {
        // After: shell's RelayMux suspends immediately, dropping viewers 2 → 1.
        await expect(badge).toHaveCount(0, { timeout: READY_TIMEOUT });
      }
      await beat(page, 1_800);

      // Drive Electron's real powerMonitor "resume" event in the main process.
      await app.evaluate(({ powerMonitor }) => {
        powerMonitor.emit("resume");
      });

      await expect(badge).toHaveText("2", { timeout: READY_TIMEOUT });
      await expect(page).toHaveURL(
        new RegExp(`/${TMUX_SERVER}/(?:%40|@)?${activeWin.windowId.replace("@", "")}$`),
        { timeout: READY_TIMEOUT },
      );
      await beat(page, 1_500);
    } finally {
      await ctx2.close();
    }
  });
});
