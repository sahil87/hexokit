/**
 * Demo: Settings occludes a native web tile in the Electron shell, recorded
 * for PR evidence.
 *
 * Runs only under `just demo settings-deep-links` (the desktop shell lane).
 * Shared setup: beforeAll creates a tmux session and starts a spec-owned
 * full-colour guest server; the `_demo.ts` fixture supplies the isolated
 * shell, host page, and whole-display recording. The guest is composited by a
 * native WebContentsView, so the display grab—not per-page video—is the proof.
 */
import http from "node:http";
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import {
  TMUX_SERVER,
  createSession,
  killSession,
  listWindows,
  newWindow,
  setWindowOption,
  stampWebTab,
} from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, viewTree, type ViewNode } from "../e2e/_shell";
import type { ElectronApplication, Page } from "@playwright/test";

const DEMO_SESSION = "demo-settings-deep-links";
const GUEST_HTML = `<!doctype html><html><head><title>settings guest</title></head>
<body style="margin:0;background:#7c3aed;color:#fff;display:flex;align-items:center;justify-content:center;height:100vh;font:700 42px/1.2 monospace;text-align:center">
NATIVE WEB TILE<br/>SETTINGS OCCLUSION</body></html>`;

let guestPort: number;
let stub: http.Server | undefined;

function guestUrl(): string {
  return `http://127.0.0.1:${guestPort}/`;
}

async function guestNode(app: ElectronApplication): Promise<ViewNode | null> {
  const tree = await viewTree(app);
  return tree.find((node) => node.url.startsWith(guestUrl())) ?? null;
}

async function pollGuest(app: ElectronApplication, pred: (node: ViewNode) => boolean): Promise<void> {
  await expect.poll(async () => {
    const node = await guestNode(app);
    return node !== null && pred(node);
  }, { timeout: READY_TIMEOUT }).toBe(true);
}

async function seedWindow(hostPage: Page, name: string): Promise<void> {
  newWindow(DEMO_SESSION, name);
  const found = listWindows(DEMO_SESSION).find((w) => w.name === name);
  if (!found) throw new Error(`window "${name}" not found in ${DEMO_SESSION}`);
  stampWebTab(found.windowId, guestUrl());
  setWindowOption(found.windowId, "@rk_win_layout", "single:web");
  await hostPage.goto(`${hostOrigins().a}/${TMUX_SERVER}/${encodeURIComponent(found.windowId)}`);
  await expect(hostPage.getByTestId("web-native-placeholder")).toBeVisible({ timeout: READY_TIMEOUT });
}

test.describe("settings-deep-links shell demo", () => {
  test.beforeAll(async () => {
    createSession(DEMO_SESSION);
    const server = http.createServer((_req, res) => {
      res.setHeader("Content-Type", "text/html");
      res.end(GUEST_HTML);
    });
    stub = server;
    await new Promise<void>((resolve, reject) => {
      server.once("error", reject);
      server.listen(0, "127.0.0.1", () => resolve());
    });
    const addr = server.address();
    if (addr === null || typeof addr === "string") throw new Error("guest stub bind returned no port");
    guestPort = addr.port;
  });

  test.afterAll(async () => {
    killSession(DEMO_SESSION);
    const server = stub;
    if (server) await new Promise<void>((resolve) => server.close(() => resolve()));
  });

  /**
   * Proves: opening Settings over a native web tile hides the composited
   * guest, and closing Settings reveals it again.
   *
   * Steps:
   * 1. Seed a native web window and wait for the guest to be visible.
   * 2. Click the Settings gear; assert the stage overlay and hidden guest.
   * 3. Dwell so the recording shows Settings without the guest painting over it.
   * 4. Close Settings; poll the guest visible again and dwell.
   */
  test("Settings hides and then restores the native web tile", async ({ app, hostPage }) => {
    await seedWindow(hostPage, `settings-${Date.now()}`);
    await pollGuest(app, (node) => node.visible && node.bounds.width > 0);
    await pace(hostPage);

    await hostPage.getByRole("button", { name: "Open settings" }).click();
    await expect(hostPage.getByRole("dialog", { name: "Settings" })).toBeVisible({ timeout: READY_TIMEOUT });
    await pollGuest(app, (node) => !node.visible);
    await beat(hostPage, 1_500);

    await hostPage.getByRole("button", { name: "Close settings" }).click();
    await pollGuest(app, (node) => node.visible);
    await beat(hostPage, 1_000);
  });
});
