import { expect, test as base, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, rmSync } from "node:fs";
import type { RequestListener } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  createSession,
  killSession,
  listWindows,
  newWindow,
  setWindowOption,
  stampWebTab,
  TMUX_SERVER,
} from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, launchShell, pageByOrigin, seedHosts, startGuestStub, viewTree, type ViewZoomItem } from "./_shell";

export const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;

export async function showGuestTile(page: Page, session: string, url: string): Promise<void> {
  const name = "web-guest";
  newWindow(session, name);
  const window = listWindows(session).find((entry) => entry.name === name);
  if (!window) throw new Error("guest tile window is missing");
  stampWebTab(window.windowId, url);
  setWindowOption(window.windowId, "@rk_win_layout", "single:web");
  await page.goto(`${hostOrigins().a}/${TMUX_SERVER}/${encodeURIComponent(window.windowId)}`);
  await expect(page.getByTestId("web-native-placeholder")).toBeVisible({ timeout: READY_TIMEOUT });
}

export async function guestView(app: ElectronApplication, origin: string) {
  return (await viewTree(app)).find((view) => view.url.startsWith(`${origin}/`));
}

export const test = base.extend<{
  guestResponse: { serve: RequestListener } | undefined;
  tile: { app: ElectronApplication; host: Page; guestOrigin: string };
}>({
  guestResponse: [undefined, { option: true }],
  tile: async ({ guestResponse }, use) => {
    const guest = await startGuestStub(guestResponse?.serve);
    const session = `web-guest-${guest.port}`;
    const config = mkdtempSync(join(tmpdir(), "rk-web-guest-"));
    let app: ElectronApplication | undefined;
    try {
      createSession(session);
      seedHosts(config);
      app = await launchShell(config);
      const host = await pageByOrigin(app, hostOrigins().a, READY_TIMEOUT);
      await showGuestTile(host, session, guest.literalUrl);
      await expect.poll(async () => {
        const view = await guestView(app!, guest.origin);
        return view?.visible && view.bounds.width > 0;
      }, { timeout: READY_TIMEOUT }).toBe(true);
      await use({ app, host, guestOrigin: guest.origin });
    } finally {
      try {
        await app?.close();
      } finally {
        killSession(session);
        guest.server.close();
        rmSync(config, { recursive: true, force: true });
      }
    }
  },
});

/** Invoke the native menu item with the requested view focused. Read the placement
 *  in the same main-process turn, before the renderer can send new bounds. */
export async function clickHostZoom(
  app: ElectronApplication,
  host: Page,
  item: ViewZoomItem,
  guestId: number,
  focus: "host" | "guest" = "host",
) {
  const { windowId, hostId } = await app.evaluate(({ BrowserWindow, WebContentsView }, { hostUrl, guestId, focus }) => {
    const windows = BrowserWindow.getAllWindows();
    const layers = (win: Electron.BrowserWindow) =>
      win.contentView.children.filter((view) => view instanceof WebContentsView);
    const guestWindow = windows.find((win) => layers(win).some(
      (view) => view.webContents.id === guestId,
    ));
    const hostIn = (win: Electron.BrowserWindow) =>
      layers(win).find((view) => view.webContents.getURL() === hostUrl);
    const win = guestWindow && hostIn(guestWindow) ? guestWindow : windows.find(hostIn);
    const hostView = win && hostIn(win);
    if (!win || !hostView) throw new Error("host view is missing");
    (focus === "guest" ? guestWindow : win)?.focus();
    return { windowId: win.id, hostId: hostView.webContents.id };
  }, { hostUrl: host.url(), guestId, focus });

  const focusedId = focus === "guest" ? guestId : hostId;
  await expect.poll(() => app.evaluate(({ webContents }, id) => {
    webContents.fromId(id)?.focus();
    return webContents.getFocusedWebContents()?.id;
  }, focusedId)).toBe(focusedId);

  return app.evaluate(({ BrowserWindow, Menu, WebContentsView, webContents }, { windowId, hostId, item, guestId }) => {
    const win = BrowserWindow.fromId(windowId);
    const contents = webContents.fromId(hostId);
    const guest = BrowserWindow.getAllWindows().flatMap((window) => window.contentView.children)
      .find((view) => view instanceof WebContentsView && view.webContents.id === guestId);
    const menuItem = Menu.getApplicationMenu()?.items
      .find(({ label }) => label === "View")?.submenu?.items
      .find(({ label }) => label === item);
    if (!win || !contents || !(guest instanceof WebContentsView) || !menuItem) {
      throw new Error("host, guest or zoom menu item is missing");
    }
    menuItem.click();
    return {
      factor: contents.getZoomFactor(),
      guestFactor: guest.webContents.getZoomFactor(),
      bounds: guest.getBounds(),
      peers: BrowserWindow.getAllWindows().filter((window) => window !== win).flatMap((window) =>
        window.contentView.children
          .filter((view) => view instanceof WebContentsView && view.getVisible())
          .map((view) => ({ url: view.webContents.getURL(), bounds: view.getBounds() })),
      ),
    };
  }, { windowId, hostId, item, guestId });
}
