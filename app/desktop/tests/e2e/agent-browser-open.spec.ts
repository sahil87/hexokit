/**
 * A throwaway Electron profile connects to the isolated rk rig, with a fresh
 * tmux window for the agent. A real loopback HTTP server advertises a frame
 * refusal. No browser routes are stubbed because the native guest performs
 * its own network loads. The shell, tmux session and HTTP server are closed
 * after the test.
 */
import { expect, test } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createSession, killSession, listWindows, TMUX_SERVER } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, launchShell, pageByOrigin, seedHosts, startGuestStub } from "./_shell";

/**
 * Proves: an agent link opens in the desktop app's native web tile, including
 * a page that sends X-Frame-Options: DENY.
 *
 * Steps:
 * 1. Start the refusing page and navigate the desktop viewer to the agent tab.
 * 2. Submit the real open-url request for the pane in that tab.
 * 3. Assert the native web tile appears and Chromium loads the page's title.
 */
test("native tile renders an agent link that refuses framing", async () => {
  const session = `e2e-agent-native-${Date.now()}`;
  const home = mkdtempSync(join(tmpdir(), "rk-desktop-agent-link-"));
  const title = "Agent report with frame refusal";
  const guest = await startGuestStub((_req, res) => {
    res.writeHead(200, { "Content-Type": "text/html", "X-Frame-Options": "DENY" });
    res.end(`<!doctype html><title>${title}</title><p>Agent report</p>`);
  });
  try {
    createSession(session, { windows: ["Agent workspace"] });
    const [{ windowId }] = listWindows(session);
    const pane = execFileSync("tmux", ["-L", TMUX_SERVER, "display-message", "-p", "-t", windowId, "#{pane_id}"], {
      encoding: "utf8",
      timeout: 5_000,
    }).trim();
    seedHosts(home);
    const app = await launchShell(home);
    try {
      const origin = hostOrigins().a;
      const page = await pageByOrigin(app, origin, 15_000);
      await page.goto(`${origin}/${TMUX_SERVER}/${windowId.slice(1)}`);
      await expect(page.locator(":is([data-testid=status-bar], [data-testid=shell-nameplate]) [aria-label='Connected']")).toBeVisible();
      const response = await page.request.post(`${origin}/api/windows/${windowId}/open-url`, {
        data: { url: guest.literalUrl, pane, server: TMUX_SERVER },
      });
      expect(response.status(), await response.text()).toBe(200);
      await expect(page.getByTestId("web-native-placeholder")).toBeVisible();
      await expect.poll(() => app.evaluate(({ webContents }, expected) =>
        webContents.getAllWebContents().some((contents) => contents.getTitle() === expected), title,
      )).toBe(true);
    } finally {
      await app.close();
    }
  } finally {
    killSession(session);
    await new Promise<void>((resolve) => guest.server.close(() => resolve()));
    rmSync(home, { recursive: true, force: true });
  }
});
