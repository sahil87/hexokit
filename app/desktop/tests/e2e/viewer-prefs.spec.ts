/**
 * Each test uses a private Electron profile, default desktop viewport, and the
 * real throwaway rig served on two origins. A temporary tmux session supplies
 * the terminal. The migration test uses a blank same-origin fixture page
 * to set legacy localStorage values before the SPA boots. The APIs run on the rig.
 */
import { expect, test as base, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createSession, killSession } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, launchShell, pageByOrigin, seedHosts } from "./_shell";
import {
  dragSidebar, expectFont, openTerminal, READY_TIMEOUT, settingsDialog,
  sidebarHandle, switchHost, terminalPath,
} from "./_viewer-prefs";

const { a, b } = hostOrigins();
const test = base.extend<{ profile: string; path: string }>({
  profile: async ({}, use) => {
    const profile = mkdtempSync(join(tmpdir(), "rk-viewer-prefs-"));
    try {
      seedHosts(profile);
      await use(profile);
    } finally {
      rmSync(profile, { recursive: true, force: true });
    }
  },
  path: async ({}, use, info) => {
    const name = `viewer-prefs-${info.testId.slice(-12)}`;
    createSession(name, { windows: ["Viewer preferences"] });
    try {
      const path = terminalPath(name);
      expect(path).toMatch(/%40\d+$/);
      await use(path);
    } finally {
      killSession(name);
    }
  },
});

function diskPrefs(profile: string): unknown {
  try { return JSON.parse(readFileSync(join(profile, "prefs.json"), "utf8")); } catch { return null; }
}

async function selectPaletteEntry(page: Page, label: string): Promise<void> {
  await page.keyboard.press("Shift+Control+k");
  await page.getByPlaceholder("Type a command").fill(label);
  await page.getByRole("option").filter({ has: page.getByText(label, { exact: true }) }).click();
}

/**
 * Proves: font and sidebar changes made in the desktop UI reach a host that
 * was already open, including the saved sidebar toggle, section visibility,
 * panel collapse state, panel height, and groups scope.
 * Steps:
 * 1. Visit host B and return to host A.
 * 2. Step the terminal font twice, toggle the Pane section on, collapse Workspaces, resize the Boards panel height, flip the Groups scope to ALL, resize the sidebar, and close it using the top bar.
 * 3. Switch to B, open Appearance, and check the font and closed sidebar.
 * 4. Reopen the sidebar and check the saved width, Pane section visibility, collapsed WORK filter bar, resized Boards height, and ALL workspace filter state.
 */
test("font and sidebar preferences follow a switch to a warm host", async ({ profile, path }) => {
  const app = await launchShell(profile);
  try {
    const first = await pageByOrigin(app, a, READY_TIMEOUT);
    const second = await switchHost(app, first, b);
    await openTerminal(second, path);
    await switchHost(app, second, a);
    await openTerminal(first, path, "appearance/terminal-font");
    await expectFont(first, path, 13);
    const increase = settingsDialog(first).getByRole("button", { name: "Increase terminal font" });
    await increase.click({ clickCount: 2 });
    await expectFont(first, path, 15);
    await settingsDialog(first).getByRole("button", { name: "Close settings" }).click();

    await first.getByRole("button", { name: "Toggle Pane section" }).click();
    await first.getByTestId("work-filter-all").click();
    await first.getByRole("button", { name: "Toggle workspace filter" }).click();

    const boardsHandle = first.getByRole("separator", { name: "Resize Boards panel" });
    await expect(boardsHandle).toBeVisible();
    const hBox = await boardsHandle.boundingBox();
    if (!hBox) throw new Error("boards handle has no bounds");
    const hx = Math.round(hBox.x + hBox.width / 2);
    const hy = Math.round(hBox.y + hBox.height / 2);
    await first.mouse.move(hx, hy);
    await first.mouse.down();
    await first.mouse.move(hx, hy + 45, { steps: 8 });
    await first.mouse.up();

    const width = await dragSidebar(first, 65);
    await first.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(sidebarHandle(first)).toHaveCount(0);
    await expect.poll(() => diskPrefs(profile)).toMatchObject({
      viewer: {
        terminalFontSize: 15,
        sidebarWidth: width,
        sidebarOpen: false,
        sidebarSectionPane: true,
        panelServerOpen: false,
        sessionsScope: "all",
      },
    });

    await switchHost(app, first, b);
    await expect(sidebarHandle(second)).toHaveCount(0);
    await selectPaletteEntry(second, "Settings: Terminal font");
    await expectFont(second, path, 15);
    await settingsDialog(second).getByRole("button", { name: "Close settings" }).click();
    await second.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(sidebarHandle(second)).toHaveAttribute("aria-valuenow", String(width));
    await expect(second.getByRole("button", { name: "Toggle Pane section" })).toHaveAttribute("aria-pressed", "true");
    await expect(second.getByRole("button", { name: "Toggle workspace filter" })).toHaveAttribute("aria-expanded", "false");
    await expect(second.getByTestId("work-filter-pill")).toHaveCount(0);
    const savedBoardsHeight = await second.evaluate(() => localStorage.getItem("hexokit-panel-boards-height"));
    expect(Number(savedBoardsHeight)).toBeGreaterThanOrEqual(48);
  } finally {
    await app.close();
  }
});

async function openAppearance(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Open settings" }).click();
  await settingsDialog(page).getByRole("tab", { name: "Appearance" }).click();
}

const opacitySlider = (page: Page) => settingsDialog(page).getByRole("slider", { name: "Quake terminal opacity" });
const notificationRow = (page: Page) => settingsDialog(page).getByRole("region", { name: "Notifications" });

async function setLegacyPrefs(
  page: Page,
  prefs: { fontSize: number; sidebarWidth: number; quakeOpacity: number; shellNotifications: boolean },
): Promise<void> {
  const fixture = new URL("/__viewer-prefs-fixture", page.url()).href;
  await page.route(fixture, (route) => route.fulfill({ contentType: "text/html", body: "<!doctype html><title>Legacy viewer</title>" }));
  await page.goto(fixture);
  await page.evaluate(({ fontSize, sidebarWidth, quakeOpacity, shellNotifications }) => {
    localStorage.setItem("hexokit-terminal-font-size", String(fontSize));
    localStorage.setItem("hexokit-sidebar-width", String(sidebarWidth));
    localStorage.setItem("runkit-operator-console-opacity", String(quakeOpacity));
    if (shellNotifications) localStorage.setItem("hexokit-shell-notifications", "on");
    else localStorage.removeItem("hexokit-shell-notifications");
  }, prefs);
  await page.unroute(fixture);
}

/**
 * Proves: app preferences seed from the first legacy host, override another
 * origin's conflicting cache, and survive a full shell relaunch.
 * Steps:
 * 1. Install different legacy caches for the two origins and open A.
 * 2. Check that its font, sidebar width, opacity and notification opt-in reach the prefs file.
 * 3. Switch to B and check the shared values override its legacy values.
 * 4. Relaunch the same profile and check the saved values again.
 */
test("the first legacy values win and survive relaunch", async ({ profile, path }) => {
  let app: ElectronApplication | undefined = await launchShell(profile);
  try {
    const first = await pageByOrigin(app, a, READY_TIMEOUT);
    await setLegacyPrefs(first, { fontSize: 18, sidebarWidth: 286, quakeOpacity: 0.75, shellNotifications: true });
    await openTerminal(first, path);
    await expect.poll(() => diskPrefs(profile)).toMatchObject({
      version: 1, viewer: { terminalFontSize: 18, sidebarWidth: 286, quakeOpacity: 0.75, shellNotifications: true },
    });
    await openAppearance(first);
    await expectFont(first, path, 18);
    await settingsDialog(first).getByRole("button", { name: "Close settings" }).click();

    const second = await switchHost(app, first, b);
    await setLegacyPrefs(second, { fontSize: 22, sidebarWidth: 350, quakeOpacity: 0.9, shellNotifications: false });
    await openTerminal(second, path);
    await openAppearance(second);
    await expectFont(second, path, 18);
    await expect(opacitySlider(second)).toHaveValue("0.75");
    await settingsDialog(second).getByRole("tab", { name: "General" }).click();
    await expect(notificationRow(second).getByRole("status")).toHaveText("Enabled on this device");
    await settingsDialog(second).getByRole("button", { name: "Close settings" }).click();
    await expect(sidebarHandle(second)).toHaveAttribute("aria-valuenow", "286");
    await expect.poll(() => second.evaluate(() => localStorage.getItem("hexokit-terminal-font-size"))).toBe("18");

    await app.close();
    app = undefined;
    app = await launchShell(profile);
    const restored = await pageByOrigin(app, b, READY_TIMEOUT);
    await openTerminal(restored, path);
    await openAppearance(restored);
    await expectFont(restored, path, 18);
    await expect(opacitySlider(restored)).toHaveValue("0.75");
    await settingsDialog(restored).getByRole("tab", { name: "General" }).click();
    await expect(notificationRow(restored).getByRole("status")).toHaveText("Enabled on this device");
    await settingsDialog(restored).getByRole("button", { name: "Close settings" }).click();
    await expect(sidebarHandle(restored)).toHaveAttribute("aria-valuenow", "286");
  } finally {
    await app?.close();
  }
});

/**
 * Proves: changing opacity and enabling notifications on one host updates a
 * warm host's Settings and quake glass without reopening its dismissed drawer.
 * Steps:
 * 1. Open host B at 375px, then dismiss its open navigation drawer and return to A.
 * 2. Adjust opacity and enable notifications in A's Settings.
 * 3. Return to B and check the drawer remains dismissed and the new values reached its cache.
 * 4. Restore the desktop viewport and check both app-scoped Settings rows and the quake glass.
 */
test("notifications and quake opacity follow a host switch without reopening navigation", async ({ profile, path }) => {
  writeFileSync(join(profile, "prefs.json"), JSON.stringify({ version: 1, viewer: { sidebarOpen: true } }));
  const app = await launchShell(profile);
  try {
    const first = await pageByOrigin(app, a, READY_TIMEOUT);
    const second = await switchHost(app, first, b);
    const desktopViewport = await second.evaluate(() => ({ width: innerWidth, height: innerHeight }));
    await second.setViewportSize({ width: 375, height: 800 });
    await second.goto(new URL(path, b).href);
    const drawer = second.getByRole("dialog", { name: "Navigation" });
    await expect(drawer).toBeVisible();
    await second.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
    await switchHost(app, second, a);

    await openTerminal(first, path);
    await openAppearance(first);
    await expect(opacitySlider(first)).toHaveValue("0.95");
    await opacitySlider(first).fill("0.65");
    await settingsDialog(first).getByRole("tab", { name: "General" }).click();
    await notificationRow(first).getByRole("button", { name: "Enable notifications" }).click();
    await expect(notificationRow(first).getByRole("status")).toHaveText("Enabled on this device");
    await settingsDialog(first).getByRole("button", { name: "Close settings" }).click();

    await switchHost(app, first, b);
    await expect.poll(() => second.evaluate(() => [
      localStorage.getItem("hexokit-quake-terminal-opacity"),
      localStorage.getItem("hexokit-shell-notifications"),
    ])).toEqual(["0.65", "on"]);
    await expect(drawer).toHaveCount(0);
    await second.setViewportSize(desktopViewport);
    await openAppearance(second);
    await expect(opacitySlider(second)).toHaveValue("0.65");
    await expect(settingsDialog(second).getByText("viewer.quakeOpacity").locator("xpath=ancestor::*[@data-setting-scope][1]"))
      .toHaveAttribute("data-setting-scope", "app");
    await settingsDialog(second).getByRole("tab", { name: "General" }).click();
    await expect(notificationRow(second).getByRole("status")).toHaveText("Enabled on this device");
    await expect(notificationRow(second).locator('[data-setting-scope="app"]')).toContainText("viewer.shellNotifications");
    await settingsDialog(second).getByRole("button", { name: "Close settings" }).click();
    await second.getByRole("button", { name: "More controls" }).click();
    await second.getByRole("menuitem", { name: "Operator", exact: true }).click();
    await expect(second.getByRole("dialog", { name: "Quake terminal" }))
      .toHaveAttribute("style", /color-mix\(in srgb, var\(--color-bg-primary\) 65%, transparent\)/);
  } finally {
    await app.close();
  }
});

/**
 * Proves: every host gets the two-row 32+36 terminal layout across a full
 * relaunch, host squares live in SidebarHead with hover-peek into Row 1, and
 * closing the sidebar reveals the quick host-switcher inside HostDetails.
 * Steps:
 * 1. Visit host A and inspect Row 1 (32px, controls) and Row 2 (36px, SidebarHead squares).
 * 2. Hover the inactive square to verify Row 1 nameplate peek, then relaunch.
 * 3. Visit the terminal, verify Row 1 history arrows, open HostDetails, and close sidebar
 *    to verify the quick host-switcher strip inside HostDetails.
 * 4. Switch to host B and verify the same layout.
 */
test("desktop terminal layout survives relaunch and host switches", async ({ profile, path }) => {
  test.setTimeout(90_000);
  const first = await launchShell(profile);
  try {
    const page = await pageByOrigin(first, a, READY_TIMEOUT);
    await openTerminal(page, path);
    const strip = page.getByTestId("shell-titlebar-strip");
    await expect(strip).toHaveCSS("height", "32px");
    await expect(strip.getByRole("button", { name: "More controls" })).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.getByRole("banner").getByTestId("pane-segment")).toBeVisible();
    await expect(page.getByRole("banner")).toHaveCSS("height", "36px");
    const head = page.getByTestId("sidebar-head");
    await expect(head.getByTestId("shell-host-square")).toHaveCount(2);
    await head.locator('[data-testid="shell-host-square"]:not([aria-current="true"])').hover();
    await expect(page.getByTestId("shell-nameplate-name")).toHaveText("→ e2e B");
    await page.mouse.move(400, 400);
  } finally {
    await first.close();
  }

  const app = await launchShell(profile);
  try {
    const page = await pageByOrigin(app, a, READY_TIMEOUT);
    await openTerminal(page, path);
    // The xterm canvas can mount before the first live window snapshot.
    await expect(page.getByTestId("minimal-terminal-heading")).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(page.getByTestId("shell-titlebar-strip").getByRole("button", { name: /^Go (back|forward)$/ })).toHaveCount(2);
    await expect(page.locator('[data-np-shown="userMachine"]')).toHaveCount(0);
    await expect(page.locator('[data-np-shown="os"]')).toHaveCount(0);
    const host = page.getByRole("button", { name: /Host details/ });
    await host.click();
    const details = page.getByRole("dialog", { name: "Host details" });
    await expect(details).toBeVisible();
    await expect(details.getByTestId("host-details-meta")).toBeVisible();
    const bottom = await host.evaluate(el => el.getBoundingClientRect().bottom);
    await expect.poll(() => details.evaluate(el => el.getBoundingClientRect().top)).toBeGreaterThanOrEqual(bottom);
    await page.keyboard.press("Escape");

    // Closing the sidebar exposes the quick host-switcher strip inside HostDetails.
    await page.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(page.getByTestId("sidebar-head")).toHaveCount(0);
    await host.click();
    await expect(page.getByTestId("host-details-quick-switcher").getByTestId("shell-host-square")).toHaveCount(2);
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Toggle navigation" }).click();

    const second = await switchHost(app, page, b);
    await openTerminal(second, path);
    await expect(second.getByTestId("minimal-terminal-heading")).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(second.getByTestId("status-bar")).toHaveCount(0);
  } finally {
    await app.close();
  }
});
