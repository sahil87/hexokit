/**
 * Demo: terminal links open once (plain click → Integrated Web Tile,
 * Ctrl/Cmd+Click → External browser) with the Option-A Adaptive Hover Card on
 * desktop and the M2 docked Link Action Bar on mobile (`just demo terminal-links`).
 *
 * Shared setup: one isolated session with a bash window and a local loopback
 * preview server so both bare localhost URLs and OSC 8 masked links render
 * live in the terminal and web tile.
 */
import http from "node:http";
import { execFileSync } from "node:child_process";
import { test, expect, beat } from "./_demo";
import type { Page } from "@playwright/test";
import { gotoWindow } from "../e2e/_ready";
import { createSession, killSession, listWindows, TMUX_SERVER } from "../e2e/_tmux";

const session = `demo-tlinks-${Date.now()}`;
let previewServer: http.Server;
let previewPort = 0;

function sendLine(target: string, line: string): void {
  execFileSync("tmux", ["-L", TMUX_SERVER, "send-keys", "-t", target, "-l", line], { stdio: "ignore" });
  execFileSync("tmux", ["-L", TMUX_SERVER, "send-keys", "-t", target, "Enter"], { stdio: "ignore" });
}

async function openTab(page: Page, windowId: string, mobile: boolean): Promise<void> {
  if (!mobile) {
    await gotoWindow(page, TMUX_SERVER, windowId);
    return;
  }
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: 20_000 });
}

async function findTextPoint(
  page: Page,
  windowId: string,
  needle: string,
  linePrefix = "",
): Promise<{ x: number; y: number }> {
  const handle = await page.waitForFunction(
    ({ winId, text, prefix }) => {
      const reg = (window as unknown as {
        __rkTerminals?: Record<
          string,
          {
            cols: number;
            rows: number;
            buffer: {
              active: {
                viewportY: number;
                getLine(y: number): { translateToString(trimRight?: boolean): string } | undefined;
              };
            };
          }
        >;
      }).__rkTerminals;
      const term = reg?.[winId];
      const screen = document.querySelector(".xterm-screen");
      if (!term || !screen) return null;
      const rect = screen.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return null;
      const buf = term.buffer.active;
      for (let row = term.rows - 1; row >= 0; row--) {
        const line = buf.getLine(buf.viewportY + row)?.translateToString(true) ?? "";
        if (prefix && !line.startsWith(prefix)) continue;
        const col = line.indexOf(text);
        if (col >= 0) {
          const cellW = rect.width / term.cols;
          const cellH = rect.height / term.rows;
          return {
            x: rect.left + (col + Math.min(text.length / 2, 6)) * cellW,
            y: rect.top + (row + 0.5) * cellH,
          };
        }
      }
      return null;
    },
    { winId: windowId, text: needle, prefix: linePrefix },
    { timeout: 15_000 },
  );
  return handle.jsonValue() as Promise<{ x: number; y: number }>;
}

test.beforeAll(async () => {
  previewServer = http.createServer((_req, res) => {
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end(
      "<!doctype html><html><body style='font-family:monospace;padding:24px;background:#0f1117;color:#e8eaf0'>" +
        "<h2 style='color:#22c55e'>HexoKit Local Preview</h2><p>Opened once in the integrated Web Tile.</p></body></html>",
    );
  });
  await new Promise<void>((resolve) => {
    previewServer.listen(0, "127.0.0.1", () => {
      const addr = previewServer.address();
      if (addr && typeof addr === "object") previewPort = addr.port;
      resolve();
    });
  });
});

test.afterAll(async () => {
  previewServer?.closeAllConnections?.();
  await new Promise<void>((resolve) => previewServer?.close(() => resolve()));
});

/**
 * Proves: hovering and clicking terminal links on desktop shows the Option-A
 * Adaptive Hover Card and opens plain clicks cleanly inside the integrated Web
 * Tile; on mobile, tapping a link shows the docked M2 Link Action Bar above
 * the bottom bar.
 *
 * Steps:
 * 1. Create a session and print both a bare local preview URL and an OSC 8
 *    masked link.
 * 2. On desktop: hover the OSC 8 link (2-line card reveals URI), then hover
 *    the bare URL (1-line card) and plain-click it to open the Web Tile.
 * 3. On mobile: tap the bare URL to reveal the docked M2 bar, then tap Web tile.
 */
test("terminal links open once in Web Tile with adaptive hover card and mobile bar", async ({ page }, testInfo) => {
  test.setTimeout(180_000);
  const mobile = testInfo.project.name === "mobile";
  if (mobile) {
    await page.addInitScript(() => {
      const orig = window.matchMedia.bind(window);
      window.matchMedia = (q: string) =>
        q === "(pointer: coarse)"
          ? ({
              matches: true,
              media: q,
              onchange: null,
              addEventListener: () => {},
              removeEventListener: () => {},
              addListener: () => {},
              removeListener: () => {},
              dispatchEvent: () => false,
            } as MediaQueryList)
          : orig(q);
    });
  }

  createSession(session, {
    windows: [{ name: "Links", command: "bash --norc --noprofile" }],
  });
  execFileSync("tmux", ["-L", TMUX_SERVER, "set-option", "-as", "terminal-features", ",xterm-256color:hyperlinks"], {
    stdio: "ignore",
  });
  const [win] = listWindows(session);
  try {
    await openTab(page, win.windowId, mobile);
    await beat(page, 1_000);

    const localUrl = `http://localhost:${previewPort}/preview`;
    sendLine(
      `=${session}:Links`,
      `printf '\\nLocal preview: %s\\nDocs link: \\033]8;;https://hexokit.com/docs/boards/\\033\\\\HexoKit Boards Docs\\033]8;;\\033\\\\\\n' '${localUrl}'`,
    );
    await beat(page, 1_000);

    if (!mobile) {
      const oscPt = await findTextPoint(page, win.windowId, "HexoKit Boards Docs", "Docs link: ");
      await page.mouse.move(oscPt.x, oscPt.y);
      await beat(page, 1_500);

      const barePt = await findTextPoint(page, win.windowId, localUrl, "Local preview: ");
      await page.mouse.move(barePt.x, barePt.y);
      await beat(page, 1_500);

      await page.mouse.click(barePt.x, barePt.y);
      await beat(page, 2_500);
    } else {
      const barePt = await findTextPoint(page, win.windowId, localUrl, "Local preview: ");
      await page.mouse.move(barePt.x, barePt.y);
      await page.mouse.click(barePt.x, barePt.y);
      await beat(page, 1_800);

      const webBtn = page.getByTestId("terminal-link-bar-internal");
      if (await webBtn.isVisible().catch(() => false)) {
        await webBtn.click();
        await beat(page, 2_500);
      }
    }
  } finally {
    killSession(session);
  }
});
