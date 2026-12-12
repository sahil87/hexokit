/**
 * Demo: the Settings chord (⇧Ctrl+, on Linux; ⌘, on mac) pressed twice.
 * Before: the second press does nothing and Settings stays open. After: the
 * second press closes Settings, the same as the top-bar gear.
 *
 * Runs only under `just demo settings-chord-toggle` (optionally `--before`),
 * against the throwaway e2e rig. Desktop only — the chord is a hardware
 * keyboard affordance with no mobile surface.
 *
 * Shared setup: fully mocked, mirroring `tests/e2e/shortcut-registry.spec.ts`
 * — one server `default`, session `dev` with tab `@1` over the stubbed
 * `/ws/state`, and a `/ws/terminals` stub that never delivers bytes.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat, desktopOnly } from "./_demo";
import { seedComposeStrip } from "../e2e/_ready";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";

async function mockBackend(page: Page): Promise<void> {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        windows: [{
          windowId: "@1",
          index: 0,
          name: "win-one",
          worktreePath: "/tmp/win-one",
          activity: "active",
          isActiveWindow: true,
          activityTimestamp: 0,
          agentState: "idle",
        }],
      },
    ]),
  });
}

test.describe("settings-chord-toggle demo", () => {
  /**
   * Proves: a second press of the Settings chord closes Settings (after);
   * on the base build it leaves Settings open.
   *
   * Steps:
   * 1. Mock the backend; open `/default/1`; `beat()`.
   * 2. Press Shift+Ctrl+, → Settings opens on General; `beat()`.
   * 3. Switch to the Appearance tab; `beat()`.
   * 4. Press Shift+Ctrl+, again → before: still open; after: closed; `beat()`.
   */
  test("settings chord opens then closes", async ({ page }, info) => {
    desktopOnly(info);
    await seedComposeStrip(page, false);
    await mockBackend(page);
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("win-one").first()).toBeVisible();
    await beat(page, 1_200);

    const settings = page.getByRole("dialog", { name: "Settings" });
    await page.keyboard.press("Shift+Control+Comma");
    await expect(settings).toBeVisible();
    await beat(page, 1_200);

    await settings.getByRole("tab", { name: "Appearance" }).click();
    await beat(page, 1_000);

    await page.keyboard.press("Shift+Control+Comma");
    await expect(settings).toHaveCount(BEFORE ? 1 : 0);
    await beat(page, 1_500);
  });
});
