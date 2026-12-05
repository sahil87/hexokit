/**
 * Each test uses a private Electron profile, default desktop viewport, and the
 * real throwaway rig served on two origins. A temporary tmux session supplies
 * the terminal. The migration test uses a blank same-origin fixture page
 * to set legacy localStorage values before the SPA boots. The APIs run on the rig.
 */
import { expect, test as base, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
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
 * was already open, including the saved sidebar toggle.
 * Steps:
 * 1. Visit host B and return to host A.
 * 2. Step the terminal font twice, resize the sidebar, and close it using the top bar.
 * 3. Switch to B, open Appearance, and check the font and closed sidebar.
 * 4. Reopen the sidebar and check the saved width.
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
    const width = await dragSidebar(first, 65);
    await first.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(sidebarHandle(first)).toHaveCount(0);
    await expect.poll(() => diskPrefs(profile)).toMatchObject({
      viewer: { terminalFontSize: 15, sidebarWidth: width, sidebarOpen: false },
    });

    await switchHost(app, first, b);
    await expect(sidebarHandle(second)).toHaveCount(0);
    await selectPaletteEntry(second, "Settings: Terminal font");
    await expectFont(second, path, 15);
    await settingsDialog(second).getByRole("button", { name: "Close settings" }).click();
    await second.getByRole("button", { name: "Toggle navigation" }).click();
    await expect(sidebarHandle(second)).toHaveAttribute("aria-valuenow", String(width));
  } finally {
    await app.close();
  }
});

async function openAppearance(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Open settings" }).click();
  await settingsDialog(page).getByRole("tab", { name: "Appearance" }).click();
}

async function setLegacyPrefs(page: Page, fontSize: number, sidebarWidth: number): Promise<void> {
  const fixture = new URL("/__viewer-prefs-fixture", page.url()).href;
  await page.route(fixture, (route) => route.fulfill({ contentType: "text/html", body: "<!doctype html><title>Legacy viewer</title>" }));
  await page.goto(fixture);
  await page.evaluate(({ fontSize, sidebarWidth }) => {
    localStorage.setItem("hexokit-terminal-font-size", String(fontSize));
    localStorage.setItem("hexokit-sidebar-width", String(sidebarWidth));
  }, { fontSize, sidebarWidth });
  await page.unroute(fixture);
}

/**
 * Proves: app preferences seed from the first legacy host, override another
 * origin's conflicting cache, and survive a full shell relaunch.
 * Steps:
 * 1. Install different legacy caches for the two origins and open A.
 * 2. Check that its font and sidebar width reach the prefs file.
 * 3. Switch to B and check the shared values override its legacy values.
 * 4. Relaunch the same profile and check the saved values again.
 */
test("the first legacy values win and survive relaunch", async ({ profile, path }) => {
  let app: ElectronApplication | undefined = await launchShell(profile);
  try {
    const first = await pageByOrigin(app, a, READY_TIMEOUT);
    await setLegacyPrefs(first, 18, 286);
    await openTerminal(first, path);
    await expect.poll(() => diskPrefs(profile)).toMatchObject({
      version: 1, viewer: { terminalFontSize: 18, sidebarWidth: 286 },
    });
    await openAppearance(first);
    await expectFont(first, path, 18);
    await settingsDialog(first).getByRole("button", { name: "Close settings" }).click();

    const second = await switchHost(app, first, b);
    await setLegacyPrefs(second, 22, 350);
    await openTerminal(second, path);
    await openAppearance(second);
    await expectFont(second, path, 18);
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
    await settingsDialog(restored).getByRole("button", { name: "Close settings" }).click();
    await expect(sidebarHandle(restored)).toHaveAttribute("aria-valuenow", "286");
  } finally {
    await app?.close();
  }
});
