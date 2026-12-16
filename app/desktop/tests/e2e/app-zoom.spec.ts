/**
 * Each test launches the real Electron shell on the throwaway rig with
 * a temporary userData profile and two hostnames on the same rig port.
 * The drawer test emulates a narrow viewport. All requests use the rig.
 * Relaunches reuse the test's profile, and every test cleans up its own
 * profile and any tmux session it creates.
 */
import { expect, test as base, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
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
  const detailsBtn = page.getByRole("button", { name: /Host details/ });
  await expect(detailsBtn).toBeVisible({ timeout: READY_TIMEOUT });
  const inactive = page.locator('[data-testid="shell-host-square"]:not([aria-current="true"])');
  if ((await page.locator("aside").count()) > 0) {
    await expect(inactive.first()).toBeVisible({ timeout: READY_TIMEOUT });
  } else if ((await inactive.count()) === 0) {
    await detailsBtn.click();
  }
  await inactive.last().click();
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

/**
 * Proves: a host page steps the app zoom through the bridge — in, out and
 * reset move every host view's level by the menu's step — and a malformed
 * step is refused without changing the zoom.
 * Steps:
 * 1. Launch the shell and call `view.change("in")` twice from the host page.
 * 2. Call out and reset, checking Chromium's level after each.
 * 3. Send an unknown step and check the refusal and the unchanged level.
 */
test("view.change steps and resets the app zoom and refuses an unknown step", async ({ shell }) => {
  const { app, host } = shell;
  const change = (step: string) => host.evaluate((value) => Reflect.get(window, "runkitShell").view.change(value), step);

  expect(await change("in")).toEqual({ ok: true });
  await expectZoom(app, host, 0.5);
  expect(await change("in")).toEqual({ ok: true });
  await expectZoom(app, host, 1);
  expect(await change("out")).toEqual({ ok: true });
  await expectZoom(app, host, 0.5);
  expect(await change("reset")).toEqual({ ok: true });
  await expectZoom(app, host, 0);
  expect(await change("bogus")).toEqual({ ok: false, error: "Invalid request" });
  await expectZoom(app, host, 0);
});

/**
 * Proves: the overflow menu's App zoom stepper and Settings › Appearance ›
 * Zoom row change the whole-app zoom, while the Terminal stepper changes only
 * terminal text and leaves the app zoom alone.
 * Steps:
 * 1. Wait for the daemon to list a new window, open it, wait for its tab heading and Connected status, and open the More controls menu.
 * 2. Step App zoom up and read the percentage and Chromium's level.
 * 3. Step the Terminal row up and check the app zoom is unchanged.
 * 4. Open Zoom settings from the cog and use the App zoom row's Zoom out and Reset.
 */
test("menu and Settings steppers drive app zoom; the terminal stepper does not", async ({ shell }) => {
  const { app, host } = shell;
  const session = `app-zoom-stepper-${Date.now()}`;
  try {
    createSession(session);
    const [{ windowId }] = listWindows(session);
    // The SPA redirects a window route the daemon has not streamed yet, so wait
    // until the daemon lists the window before navigating.
    await expect
      .poll(
        () =>
          host.evaluate(async ({ server, id }) => {
            const res = await fetch(`/api/sessions?server=${encodeURIComponent(server)}`);
            if (!res.ok) return false;
            const sessions: { windows: { windowId: string }[] }[] = await res.json();
            return sessions.some((entry) => entry.windows.some((win) => win.windowId === id));
          }, { server: TMUX_SERVER, id: windowId }),
        { timeout: READY_TIMEOUT },
      )
      .toBe(true);
    await host.goto(`${a}/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
    await expect(host.getByRole("group", { name: /^Tab: / })).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(host.locator(":is([data-testid=status-bar], [data-testid=shell-nameplate]) [aria-label='Connected']")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await host.getByRole("button", { name: "More controls" }).click();
    const menu = host.getByRole("menu", { name: "More controls" });
    const appZoom = menu.getByRole("group", { name: "App zoom" });
    await expect(appZoom).toContainText("100%");

    await appZoom.getByRole("button", { name: "Zoom in" }).click();
    await expectZoom(app, host, 0.5);
    await expect(appZoom).toContainText("110%");

    const terminal = menu.getByRole("group", { name: "Terminal font size" });
    await terminal.getByRole("button", { name: "Increase terminal font" }).click();
    await expect(terminal).toContainText("14px");
    await expectZoom(app, host, 0.5);

    await menu.getByRole("button", { name: "Zoom settings" }).first().click();
    const zoom = host.getByRole("dialog", { name: "Settings" }).getByRole("region", { name: "Zoom" });
    await expect(zoom).toContainText("110%");
    await zoom.getByRole("button", { name: "Zoom out" }).click();
    await expectZoom(app, host, 0);
    await zoom.getByRole("button", { name: "Zoom in" }).click();
    await zoom.getByRole("button", { name: "Zoom in" }).click();
    await expectZoom(app, host, 1);
    await zoom.getByRole("button", { name: "Reset app zoom" }).click();
    await expectZoom(app, host, 0);
    await expect(zoom).toContainText("100%");
  } finally {
    killSession(session);
  }
});
