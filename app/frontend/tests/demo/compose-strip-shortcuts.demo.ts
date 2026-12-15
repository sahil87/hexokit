/**
 * Demo: keyboard shortcuts (`⌘E` fix tab name, `⇧⌘E` inline tab rename)
 * firing while the docked Compose strip `<textarea>` owns focus, while staying
 * suppressed inside real form inputs (the inline tab rename `<input>`).
 *
 * Runs under `just demo compose-strip-shortcuts [--before]` on the desktop
 * viewport (hardware keyboard chords are desktop-only).
 */
import type { Page } from "@playwright/test";
import { test, expect, beat, desktopOnly } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";

async function spoofMacPlatform(page: Page): Promise<void> {
  await page.addInitScript(() => {
    Object.defineProperty(Navigator.prototype, "platform", {
      get: () => "MacIntel",
      configurable: true,
    });
  });
}

async function mockBackend(page: Page): Promise<void> {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "win-one",
            worktreePath: "/tmp/win-one",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
            agentState: "idle",
            agentProvider: "claude",
            agentPaneAvailable: true,
            conversationAvailable: true,
          },
          {
            windowId: "@9",
            index: 1,
            name: "operator",
            worktreePath: "/tmp/op",
            activity: "idle",
            isActiveWindow: false,
            activityTimestamp: 0,
            agentState: "idle",
            role: "operator",
          },
        ],
      },
    ]),
  });
}

test.describe("compose-strip-shortcuts demo", () => {
  /**
   * Proves:
   * - Pressing `⌘E` while the docked Compose strip `<textarea>` is focused
   *   dispatches `window-fix-name-operator` (after: shows confirmation toast)
   *   instead of being silently suppressed (before: no toast / no request).
   * - Pressing `⇧⌘E` while the docked Compose strip `<textarea>` is focused
   *   enters inline tab rename (after) instead of being suppressed (before).
   * - Pressing `⌘E` inside the inline rename `<input>` stays suppressed.
   *
   * Steps:
   * 1. Spoof macOS platform, enable the docked Compose strip, mock backend and
   *    `POST /api/windows/*\/operator-request`, open `/default/1`.
   * 2. Focus `compose-strip-input` and type draft text to make focus visible.
   * 3. Press `Meta+KeyE` (`⌘E`) — after shows the operator toast; before does
   *    nothing.
   * 4. Press `Shift+Meta+KeyE` (`⇧⌘E`) — after opens and focuses the inline
   *    `Tab name` `<input>`; before does nothing.
   * 5. On after, press `Meta+KeyE` inside `Tab name` `<input>` to confirm form
   *    inputs stay suppressed.
   */
  test("⌘E and ⇧⌘E fire from focused docked compose strip", async ({ page }, info) => {
    desktopOnly(info);
    await spoofMacPlatform(page);
    await seedComposeStrip(page, true);
    await mockBackend(page);

    let operatorRequests = 0;
    await page.route("**/api/windows/*/operator-request*", async (route) => {
      operatorRequests += 1;
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true }),
      });
    });

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();

    const composeInput = page.getByTestId("compose-strip-input");
    await expect(composeInput).toBeVisible();
    await composeInput.click();
    await expect(composeInput).toBeFocused();
    await composeInput.fill("drafting a prompt...");
    await beat(page, 1_000);

    // ⌘E from focused Compose strip.
    await page.keyboard.press("Meta+KeyE");
    if (BEFORE) {
      await beat(page, 1_500);
      expect(operatorRequests).toBe(0);
    } else {
      await expect.poll(() => operatorRequests).toBe(1);
      await expect(page.getByText("Sent to operator — tab will rename shortly")).toBeVisible();
      await beat(page, 1_500);
    }

    // ⇧⌘E from focused Compose strip.
    await page.keyboard.press("Shift+Meta+KeyE");
    if (BEFORE) {
      await beat(page, 1_500);
      await expect(page.getByLabel("Tab name")).toHaveCount(0);
    } else {
      const renameInput = page.getByLabel("Tab name");
      await expect(renameInput).toBeVisible();
      await expect(renameInput).toBeFocused();
      await beat(page, 1_500);

      // Inside real form input, ⌘E stays suppressed.
      await page.keyboard.press("Meta+KeyE");
      await beat(page, 1_000);
      expect(operatorRequests).toBe(1);
    }
  });
});
