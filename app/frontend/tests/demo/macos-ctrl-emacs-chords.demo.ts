/**
 * Demo: on macOS, plain `Ctrl+E` and `Ctrl+K` inside the docked Compose strip
 * no longer trigger `⌘E` (Fix tab name) or `⌘K` (Command Palette), while
 * genuine `⌘E` still dispatches Fix tab name.
 *
 * Runs under `just demo macos-ctrl-emacs-chords --before` on the desktop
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

test.describe("macos-ctrl-emacs-chords demo", () => {
  /**
   * Proves:
   * - Before: pressing `Ctrl+E` inside the docked Compose strip on macOS
   *   erroneously triggers `⌘E` ("Fix tab name", firing an operator request
   *   and toast), and `Ctrl+K` erroneously opens the Command Palette (`⌘K`).
   * - After: `Ctrl+E` and `Ctrl+K` pass through untouched so native macOS
   *   Cocoa Emacs/readline editing works, while genuine `⌘E` still fires
   *   "Fix tab name".
   *
   * Steps:
   * 1. Spoof macOS platform, enable the docked Compose strip, mock backend and
   *    `POST /api/windows/*\/operator-request`, open `/default/1`.
   * 2. Focus `compose-strip-input` and type draft text.
   * 3. Press `Control+KeyE` (`Ctrl+E`) — before fires Fix tab name toast;
   *    after stays untouched.
   * 4. Press `Control+KeyK` (`Ctrl+K`) — before opens Command Palette; after
   *    stays closed.
   * 5. On after, press `Meta+KeyE` (`⌘E`) — fires Fix tab name toast.
   */
  test("macOS Ctrl+E and Ctrl+K stay free for Cocoa Emacs chords while ⌘E still fires Fix tab name", async ({ page }, info) => {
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
    await composeInput.fill("hello world from emacs");
    await beat(page, 1_000);

    // Ctrl+E in Compose strip on macOS.
    await page.keyboard.press("Control+KeyE");
    if (BEFORE) {
      await expect.poll(() => operatorRequests).toBe(1);
      await expect(page.getByText("Sent to operator — tab will rename shortly")).toBeVisible();
      await beat(page, 1_500);
    } else {
      await beat(page, 1_000);
      expect(operatorRequests).toBe(0);
      await expect(page.getByText("Sent to operator — tab will rename shortly")).toHaveCount(0);
    }

    // Ctrl+K in Compose strip on macOS.
    await page.keyboard.press("Control+KeyK");
    if (BEFORE) {
      await expect(page.getByRole("dialog", { name: "Command palette" })).toBeVisible();
      await beat(page, 1_500);
    } else {
      await beat(page, 1_000);
      await expect(page.getByRole("dialog", { name: "Command palette" })).toHaveCount(0);

      // Genuine ⌘E still fires Fix tab name.
      await page.keyboard.press("Meta+KeyE");
      await expect.poll(() => operatorRequests).toBe(1);
      await expect(page.getByText("Sent to operator — tab will rename shortly")).toBeVisible();
      await beat(page, 1_500);
    }
  });
});
