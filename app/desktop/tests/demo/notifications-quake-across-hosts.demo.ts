/**
 * Records a fresh Electron profile on the shell fixture's private Xvfb display.
 * Both host squares point at distinct origins on the same throwaway rig, with
 * demo identities supplied by the health endpoint for the titlebar, the
 * Settings strip and the status bar. A temporary tmux terminal gives the quake
 * glass a visible surface beneath it.
 */
import type { Page } from "@playwright/test";
import { createSession, killSession } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, pageByOrigin } from "../e2e/_shell";
import { openTerminal, READY_TIMEOUT, settingsDialog, switchHost, terminalPath } from "../e2e/_viewer-prefs";
import { beat, expect, pace, test as base } from "./_demo";

const before = process.env.DEMO_VARIANT === "before";
const { a, b } = hostOrigins();

async function useDemoIdentity(page: Page, name: string): Promise<void> {
  await page.route("**/api/health", (route) =>
    route.fulfill({ json: { status: "ok", hostname: name, instanceName: name, os: "linux" } }),
  );
  await page.reload();
  await expect(page.getByTestId("shell-titlebar-strip")).toContainText(name, { timeout: READY_TIMEOUT });
}

const test = base.extend({
  app: async ({ app }, use) => {
    const first = await pageByOrigin(app, a, READY_TIMEOUT);
    await useDemoIdentity(first, "demo-host-a");
    const other = await switchHost(app, first, b);
    await useDemoIdentity(other, "demo-host-b");
    await switchHost(app, other, a);
    await use(app);
  },
});
const notifications = (page: Page) => settingsDialog(page).getByRole("region", { name: "Notifications" });
const closeSettings = (page: Page) => settingsDialog(page).getByRole("button", { name: "Close settings" }).click();

async function showOpacity(page: Page) {
  await settingsDialog(page).getByRole("tab", { name: "Appearance" }).click();
  const slider = settingsDialog(page).getByRole("slider", { name: "Quake terminal opacity" });
  await slider.scrollIntoViewIfNeeded();
  return slider;
}

async function showNotifications(page: Page) {
  await settingsDialog(page).getByRole("tab", { name: "General" }).click();
  await notifications(page).scrollIntoViewIfNeeded();
}

/**
 * Proves: enabling notifications and adjusting quake opacity on the first
 * host is reflected on the second host when both use the desktop app store.
 * Steps:
 * 1. Show the starting opacity on A, then move it to 50%.
 * 2. Show A's Notifications row and enable it.
 * 3. Switch to B and show its notification status, opacity and quake glass.
 */
test("notifications and opacity follow the second host", async ({ app, hostPage }) => {
  const session = "notifications-quake-demo";
  createSession(session, { windows: ["Notification and quake settings"] });
  try {
    const path = terminalPath(session);
    await openTerminal(hostPage, path);
    await hostPage.getByRole("button", { name: "Open settings" }).click();
    const slider = await showOpacity(hostPage);
    await expect(slider).toHaveValue("0.95");
    await beat(hostPage);
    await slider.press("Home");
    await expect(slider).toHaveValue("0.5");
    await beat(hostPage);
    await showNotifications(hostPage);
    await expect(notifications(hostPage).getByRole("status")).toHaveText("Not enabled");
    await beat(hostPage);
    await notifications(hostPage).getByRole("button", { name: "Enable notifications" }).click();
    await expect(notifications(hostPage).getByRole("status")).toHaveText("Enabled on this device");
    await beat(hostPage);
    await closeSettings(hostPage);

    const other = await switchHost(app, hostPage, b);
    await openTerminal(other, path);
    await expect(other.getByTestId("shell-nameplate-name")).toHaveText("e2e B");
    await expect(other.getByTestId("shell-titlebar-strip")).toContainText("demo-host-b", { timeout: READY_TIMEOUT });
    await pace(other);
    await other.getByRole("button", { name: "Open settings" }).click();
    await showNotifications(other);
    const scope = before ? "local" : "app";
    await expect(notifications(other).locator(`[data-setting-scope="${scope}"]`)).toBeVisible();
    await expect(notifications(other).getByRole("status")).toHaveText(before ? "Not enabled" : "Enabled on this device");
    await beat(other, 1_500);

    const otherSlider = await showOpacity(other);
    await expect(otherSlider).toHaveValue(before ? "0.95" : "0.5");
    await expect(settingsDialog(other).getByText(before ? "hexokit-quake-terminal-opacity" : "viewer.quakeOpacity")).toBeVisible();
    await beat(other, 1_500);
    await closeSettings(other);
    await other.getByTestId("quake-launcher").click();
    await expect(other.getByRole("dialog", { name: "Quake terminal" }))
      .toHaveAttribute("style", new RegExp(`${before ? 95 : 50}%, transparent`));
    await beat(other, 1_500);
  } finally {
    killSession(session);
  }
});
