/**
 * Each test launches the real Electron shell on the throwaway rig with
 * a temporary userData profile and two hostnames on the same rig port.
 * The drawer test emulates a narrow viewport. The bounds tests seed the
 * saved app zoom level. All requests use the rig.
 * Relaunches reuse the test's profile, and every test cleans up its own
 * profile and any tmux session it creates.
 */
import { expect, test as base, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { ZOOM_LEVEL_MAX, ZOOM_LEVEL_MIN } from "../../src/prefs";
import { createSession, killSession, listWindows, TMUX_SERVER } from "../../../frontend/tests/e2e/_tmux";
import {
  attachedOrigin,
  clickViewZoom,
  findPage,
  hostOrigins,
  launchShell,
  pageByOrigin,
  seedHosts,
  viewZoomLevel,
} from "./_shell";

const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;
const { a, b } = hostOrigins();

const test = base.extend<{
  profile: string;
  shell: { app: ElectronApplication; host: Page };
}>({
  profile: async ({}, use) => {
    const profile = mkdtempSync(join(tmpdir(), "rk-app-zoom-"));
    try {
      seedHosts(profile);
      await use(profile);
    } finally {
      rmSync(profile, { recursive: true, force: true });
    }
  },
  shell: async ({ profile }, use) => {
    const app = await launchShell(profile);
    try {
      await use({ app, host: await pageByOrigin(app, a, READY_TIMEOUT) });
    } finally {
      await app.close();
    }
  },
});

function expectZoom(app: ElectronApplication, page: Page, level: number) {
  return expect.poll(() => viewZoomLevel(app, page), { timeout: READY_TIMEOUT }).toBeCloseTo(level);
}

async function switchHost(app: ElectronApplication, page: Page, origin: string): Promise<Page> {
  await page.locator('[data-testid="shell-host-square"]:not([aria-current="true"])').click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(origin);
  return pageByOrigin(app, origin, READY_TIMEOUT);
}

async function setChromiumZoom(app: ElectronApplication, page: Page, level: number): Promise<void> {
  await app.evaluate(({ webContents }, { url, level }) => {
    const contents = webContents.getAllWebContents().find((view) => view.getURL() === url);
    if (!contents) throw new Error(`missing contents for ${url}`);
    contents.setZoomLevel(level);
  }, { url: page.url(), level });
}

/**
 * Proves: Zoom In and Actual Size apply across distinct hostnames and to a
 * host which is detached at the time of the action.
 * Steps:
 * 1. Visit both hosts at Actual Size and switch back to the first.
 * 2. Zoom in, check both levels, and switch to the second host.
 * 3. Use Actual Size, check both levels, and switch back to the first host.
 */
test("View menu zoom and reset follow the user across hostnames", async ({ shell }) => {
  const { app, host } = shell;
  const other = await switchHost(app, host, b);
  await expectZoom(app, host, 0);
  await expectZoom(app, other, 0);
  await switchHost(app, other, a);

  await clickViewZoom(app, "Zoom In");
  await expectZoom(app, host, 0.5);
  await expectZoom(app, other, 0.5);
  await switchHost(app, host, b);

  await clickViewZoom(app, "Actual Size");
  await expectZoom(app, host, 0);
  await expectZoom(app, other, 0);
  await switchHost(app, other, a);
});

/**
 * Proves: the SPA zoom controls share the native View menu's durable
 * app-wide level while terminal text keeps its separate preference.
 *
 * Steps:
 * 1. Open a terminal at Actual Size and visit both hosts.
 * 2. Check the App zoom tooltip against the platform, then step in and
 *    check both renderers, the live percentage and saved preference.
 * 3. Step only terminal text and check the app level stays put.
 * 4. Open Zoom settings with the app cog, check focus, and reset app zoom.
 * 5. Use the native View menu and check the Settings readout updates.
 * 6. Find editable App zoom in All settings by its store name and live value.
 */
test("menu and Settings app zoom step and reset the real shell", async ({ shell, profile }) => {
  const { app, host } = shell;
  const session = `app-zoom-controls-${Date.now()}`;
  createSession(session);
  try {
    const [{ windowId }] = listWindows(session);
    await host.goto(`${a}/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
    const other = await switchHost(app, host, b);
    await switchHost(app, other, a);
    await host.getByRole("button", { name: "More controls" }).click();
    const menu = host.getByRole("menu", { name: "More controls" });
    const appZoom = menu.getByRole("group", { name: "App zoom" });
    const terminal = menu.getByRole("group", { name: "Terminal font size" });
    await expect(appZoom).toContainText("100%");
    const zoomIn = appZoom.getByRole("button", { name: "Zoom in" });
    await zoomIn.hover();
    const tooltip = host.getByRole("tooltip").filter({ hasText: "Zoom in" });
    await expect(tooltip).toBeVisible();
    if (process.platform === "darwin") await expect(tooltip.locator("kbd")).toHaveText("⌘=");
    else await expect(tooltip.locator("kbd")).toHaveCount(0);
    await zoomIn.click();
    await expect(appZoom).toContainText("110%");
    await expectZoom(app, host, 0.5);
    await expectZoom(app, other, 0.5);
    expect(JSON.parse(readFileSync(join(profile, "prefs.json"), "utf8"))).toMatchObject({
      view: { zoomLevel: 0.5 },
    });

    const before = Number.parseInt(await terminal.locator('[aria-live="polite"]').innerText(), 10);
    await terminal.getByRole("button", { name: "Increase terminal font" }).click();
    await expect(terminal).toContainText(`${before + 1}px`);
    await expect(appZoom).toContainText("110%");

    await appZoom.getByRole("button", { name: "Zoom settings" }).click();
    await expect(menu).toHaveCount(0);
    const zoom = host.getByRole("region", { name: "Zoom", exact: true });
    await expect(zoom).toContainText("110%");
    await expect(zoom.getByRole("button", { name: "Zoom out" })).toBeFocused();
    expect(new URL(host.url()).searchParams.get("settings")).toBe("appearance/zoom/app");
    const appPreference = zoom.locator('[data-settings-anchor="zoom/app"]');
    if (process.platform === "darwin") await expect(appPreference.locator("kbd")).toHaveText(["⌘=", "⌘−", "⌘0"]);
    else await expect(appPreference.locator("kbd")).toHaveCount(0);
    await zoom.getByRole("button", { name: "Reset app zoom" }).click();
    await expect(zoom).toContainText("100%");
    await expectZoom(app, other, 0);
    await expect(zoom).toContainText(`${before + 1}px`);
    await clickViewZoom(app, "Zoom Out");
    await expect(zoom).toContainText("91%");

    await host.getByRole("tab", { name: "All settings" }).click();
    const query = host.getByRole("searchbox", { name: "Search settings" });
    const appPreferences = host.getByRole("region", { name: "App preferences" });
    await query.fill("HexoKit Desktop");
    await expect(appPreferences).toContainText("91%");
    await query.fill("91%");
    await expect(appPreferences.getByRole("button", { name: "Zoom in" })).toBeVisible();
    await clickViewZoom(app, "Actual Size");
    await expect(appPreferences).toHaveCount(0);
    await query.fill("100%");
    await expect(appPreferences).toContainText("100%");
  } finally {
    killSession(session);
  }
});

for (const { bound, level, disabled, enabled, percentage } of [
  { bound: "minimum", level: ZOOM_LEVEL_MIN, disabled: "Zoom out", enabled: "Zoom in", percentage: "25%" },
  { bound: "maximum", level: ZOOM_LEVEL_MAX, disabled: "Zoom in", enabled: "Zoom out", percentage: "471%" },
]) {
  /**
   * Proves: the App zoom cog lands focus on an enabled control after
   * Settings reads the saved zoom level at either clamp bound.
   *
   * Steps:
   * 1. Seed the saved level, launch Electron and open a terminal.
   * 2. Open More controls and follow the App zoom cog.
   * 3. Wait for the saved percentage and verify the enabled button has
   *    focus while the button that would step past the limit is disabled.
   */
  test(`App zoom cog focuses the enabled stepper at the saved ${bound}`, async ({ profile }) => {
    writeFileSync(join(profile, "prefs.json"), JSON.stringify({
      version: 1,
      view: { zoomLevel: level },
      viewer: { sidebarOpen: false },
    }));
    const app = await launchShell(profile);
    const session = `app-zoom-focus-${bound}-${Date.now()}`;
    const windowName = "zoom-focus";
    try {
      createSession(session, { windows: [windowName] });
      const [{ windowId }] = listWindows(session);
      const host = await pageByOrigin(app, a, READY_TIMEOUT);
      await host.goto(`${a}/${TMUX_SERVER}/${windowId.slice(1)}`);
      await expect(host.getByRole("button", { name: `Rename tab ${windowName}` })).toBeVisible();
      await expectZoom(app, host, level);

      await host.getByRole("button", { name: "More controls" }).click();
      const menu = host.getByRole("menu", { name: "More controls" });
      const appZoom = menu.getByRole("group", { name: "App zoom" });
      await appZoom.getByRole("button", { name: "Zoom settings" }).click();
      await expect(menu).toHaveCount(0);

      const zoom = host.getByRole("region", { name: "Zoom", exact: true });
      await expect(zoom).toContainText(percentage);
      await expect(zoom.getByRole("button", { name: disabled, exact: true })).toBeDisabled();
      await expect(zoom.getByRole("button", { name: enabled, exact: true })).toBeEnabled();
      await expect(zoom.getByRole("button", { name: enabled, exact: true })).toBeFocused();
    } finally {
      await app.close();
      killSession(session);
    }
  });
}

/**
 * Proves: a host page listening only to shared preferences keeps its
 * dismissed navigation drawer closed during a View-menu zoom.
 * Steps:
 * 1. Seed an open sidebar, launch the shell and open a terminal at 375px.
 * 2. Dismiss the drawer with Escape and observe preference snapshots.
 * 3. Use Zoom In, check Chromium's level, and verify the page receives no
 *    preference snapshot and the drawer stays closed.
 */
test("View menu zoom leaves a dismissed drawer closed without a prefs snapshot", async ({ profile }) => {
  writeFileSync(join(profile, "prefs.json"), JSON.stringify({ version: 1, viewer: { sidebarOpen: true } }));
  const app = await launchShell(profile);
  const session = `app-zoom-drawer-${Date.now()}`;
  try {
    createSession(session);
    const [{ windowId }] = listWindows(session);
    const host = await pageByOrigin(app, a, READY_TIMEOUT);
    await host.setViewportSize({ width: 375, height: 800 });
    await host.goto(`${a}/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
    const drawer = host.getByRole("dialog", { name: "Navigation" });
    await expect(drawer).toBeVisible();

    await host.keyboard.press("Escape");
    await expect(drawer).toHaveCount(0);
    await host.evaluate(() => {
      const snapshots: unknown[] = [];
      Reflect.get(window, "runkitShell").prefs.onChange((snapshot: unknown) => snapshots.push(snapshot));
      Reflect.set(window, "testZoomPrefsSnapshots", snapshots);
    });

    await clickViewZoom(app, "Zoom In");
    await expectZoom(app, host, 0.5);
    await host.evaluate(() => new Promise<void>((resolve) => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    expect(await host.evaluate(() => Reflect.get(window, "testZoomPrefsSnapshots"))).toEqual([]);
    await expect(drawer).toHaveCount(0);
  } finally {
    await app.close();
    killSession(session);
  }
});

/**
 * Proves: on restart, the persisted app preference takes precedence over
 * the Chromium hostname level. A legacy profile opens at Actual Size.
 * Steps:
 * 1. Zoom in and read the saved version 1 prefs file.
 * 2. Set a conflicting Chromium level, close the shell, and relaunch the same profile.
 * 3. Set another conflicting Chromium level and remove the app preference before
 *    the next launch. Check that the host opens at Actual Size.
 */
test("zoom persists across restart and takes precedence over Chromium", async ({ profile }) => {
  const prefsFile = join(profile, "prefs.json");
  let app = await launchShell(profile);
  try {
    let host = await pageByOrigin(app, a, READY_TIMEOUT);
    await clickViewZoom(app, "Zoom In");
    expect(JSON.parse(readFileSync(prefsFile, "utf8"))).toMatchObject({
      version: 1,
      view: { zoomLevel: 0.5 },
    });
    await setChromiumZoom(app, host, 1.5);
    await expectZoom(app, host, 1.5);
    await app.close();

    app = await launchShell(profile);
    host = await pageByOrigin(app, a, READY_TIMEOUT);
    await expectZoom(app, host, 0.5);
    await setChromiumZoom(app, host, 1.5);
    await app.close();
    rmSync(prefsFile);

    app = await launchShell(profile);
    await expectZoom(app, await pageByOrigin(app, a, READY_TIMEOUT), 0);
  } finally {
    await app.close();
  }
});

/**
 * Proves: first visits, reloads, and newly opened popouts use the app level
 * when their main document commits.
 * Steps:
 * 1. Zoom in on the first host and visit the second host for the first time.
 * 2. Give the second hostname a different Chromium level and reload its page.
 * 3. Give the hostname a different level again, open a popout, and check its level.
 */
test("a first visit, reload and popout use the app level", async ({ shell }) => {
  const { app, host } = shell;
  const session = `app-zoom-popout-${Date.now()}`;
  createSession(session);
  try {
    await clickViewZoom(app, "Zoom In");
    const other = await switchHost(app, host, b);
    await expectZoom(app, other, 0.5);

    await setChromiumZoom(app, other, 1.5);
    await expectZoom(app, other, 1.5);
    await other.reload();
    await expectZoom(app, other, 0.5);

    const [{ windowId }] = listWindows(session);
    const route = `/${TMUX_SERVER}/${encodeURIComponent(windowId)}?pop=tty`;
    await setChromiumZoom(app, other, 1.5);
    expect(await other.evaluate((route) =>
      Reflect.get(window, "runkitShell").windows.popout({ route }), route,
    )).toMatchObject({ ok: true });
    const popout = await findPage(app, (url) => url.startsWith(b) && url.includes("?pop=tty"), READY_TIMEOUT);
    await expectZoom(app, popout, 0.5);
  } finally {
    killSession(session);
  }
});

/**
 * Proves: the View menu controls the welcome page, including after a navigation commit.
 * Steps:
 * 1. Launch a profile with no registered hosts and wait for the welcome page.
 * 2. Zoom in from welcome, change its Chromium zoom, and reload it.
 * 3. Check that the welcome page returns to the app zoom.
 */
test("the welcome page uses the same zoom preference", async ({ profile }) => {
  rmSync(join(profile, "hosts.json"));
  const app = await launchShell(profile);
  try {
    const welcome = await findPage(app, (url) => url.endsWith("/welcome.html"), READY_TIMEOUT);
    await clickViewZoom(app, "Zoom In");
    await expectZoom(app, welcome, 0.5);
    await setChromiumZoom(app, welcome, 1.5);
    await welcome.reload();
    await expectZoom(app, welcome, 0.5);
  } finally {
    await app.close();
  }
});
