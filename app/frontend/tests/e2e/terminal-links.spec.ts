/**
 * Terminal link single-open, adaptive hover card (Option A), canonical tab
 * in-app jump, and mobile docked link bar (M2) e2e suite.
 *
 * Shared setup: `beforeAll` creates a dedicated session `e2e-tlink-<ts>` on
 * the isolated tmux server with a real loopback HTTP report server and three
 * windows (`links-<ts>` for interactive link tests, `adjacent-<ts>` for
 * stacked-row hover-card travel tests without a prior web split, and
 * `target-<ts>` as a canonical tab jump destination). `beforeEach` route-stubs
 * external URLs (`https://example.test/**`) with lightweight HTML pages and
 * replaces `window.open` with a recorder on `window.__openedUrls` so external
 * opens are observable without spawning real browser tabs.
 * Link cell coordinates are read directly from `window.__rkTerminals[windowId]`
 * (the dev/e2e terminal registry) and converted to `.xterm-screen` client px.
 */
import http from "node:http";
import { execFileSync } from "node:child_process";
import { test, expect, type Page } from "@playwright/test";
import { gotoWindow as gotoWindowRaw, resolveWindow as resolveWindowRaw } from "./_ready";
import { TMUX_SERVER, createSession, killSession, windowOption } from "./_tmux";

const STAMP = Date.now().toString().slice(-6);
const TEST_SESSION = `e2e-tlink-${STAMP}`;
const LINKS_WINDOW = `links-${STAMP}`;
const ADJACENT_WINDOW = `adjacent-${STAMP}`;
const TARGET_WINDOW = `target-${STAMP}`;

let reportServer: http.Server;
let reportPort = 0;

function sendLine(target: string, line: string): void {
  execFileSync("tmux", ["-L", TMUX_SERVER, "send-keys", "-t", target, "-l", line], {
    stdio: "ignore",
    timeout: 5_000,
  });
  execFileSync("tmux", ["-L", TMUX_SERVER, "send-keys", "-t", target, "Enter"], {
    stdio: "ignore",
    timeout: 5_000,
  });
}

async function stubWindowOpen(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const w = window as unknown as { __openedUrls: string[]; open: (url?: unknown) => null };
    w.__openedUrls = [];
    w.open = (url?: unknown) => {
      w.__openedUrls.push(String(url));
      return null;
    };
  });
}

function openedUrls(page: Page): Promise<string[]> {
  return page.evaluate(() => (window as unknown as { __openedUrls: string[] }).__openedUrls);
}

/** Find the pixel midpoint of `needle` (optionally inside a line starting with `linePrefix`) in xterm. */
async function findTextPointInTerminal(
  page: Page,
  windowId: string,
  needle: string,
  linePrefix?: string,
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
      // Scan bottom-up so the printed output wins over the echoed command line.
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
    { winId: windowId, text: needle, prefix: linePrefix ?? "" },
    { timeout: 15_000 },
  );
  return handle.jsonValue() as Promise<{ x: number; y: number }>;
}

test.beforeAll(async () => {
  reportServer = http.createServer((_req, res) => {
    res.writeHead(200, { "Content-Type": "text/html; charset=utf-8" });
    res.end("<!doctype html><html><title>Local Preview</title><body><h1>Local Preview Ready</h1></body></html>");
  });
  await new Promise<void>((resolve) => {
    reportServer.listen(0, "127.0.0.1", () => {
      const addr = reportServer.address();
      if (addr && typeof addr === "object") reportPort = addr.port;
      resolve();
    });
  });

  createSession(TEST_SESSION, {
    windows: [
      { name: LINKS_WINDOW, command: "bash --norc --noprofile" },
      { name: ADJACENT_WINDOW, command: "bash --norc --noprofile" },
      { name: TARGET_WINDOW, command: "bash --norc --noprofile" },
    ],
  });
  // Seed the managed tmux.conf's hyperlinks feature before the first client
  // attaches so OSC 8 passthrough is active on the initial attach.
  execFileSync("tmux", ["-L", TMUX_SERVER, "set-option", "-as", "terminal-features", ",xterm-256color:hyperlinks"], {
    stdio: "ignore",
    timeout: 5_000,
  });
});

test.afterAll(async () => {
  killSession(TEST_SESSION);
  reportServer.closeAllConnections?.();
  await new Promise<void>((resolve) => reportServer.close(() => resolve()));
});

test.beforeEach(async ({ page }) => {
  await page.route("https://example.test/**", (route) =>
    route.fulfill({ status: 200, contentType: "text/html", body: "<!doctype html><title>Example</title><h1>Example</h1>" }),
  );
  await stubWindowOpen(page);
});

test.describe("Terminal links — desktop single-open, adaptive hover card, and canonical jump", () => {
  /**
   * Proves: hovering a bare URL shows the 1-line Option-A hover card (no URI
   * header), hovering an OSC 8 masked link shows the 2-line URI header, plain
   * click opens ONCE in the integrated Web Tile (zero window.open calls),
   * Ctrl+Click opens ONCE externally via window.open, and plain-clicking a
   * same-host canonical tab URL jumps in-app instead of opening a web tab.
   *
   * Steps:
   * 1. Resolve both windows and open the `links` window.
   * 2. Print a bare local preview URL, an OSC 8 masked external link, and a
   *    canonical tab URL pointing at the `target` window.
   * 3. Hover the bare URL; assert the 1-line hover card appears without a URI
   *    header row. Plain-click it; assert the web tile opens the proxied local
   *    preview and `window.open` was not called.
   * 4. Hover the OSC 8 link; assert the 2-line hover card reveals its real URI.
   *    Ctrl+Click it; assert `window.open` records the URI exactly once.
   * 5. Plain-click the canonical tab URL; assert the route navigates in-app to
   *    the target window without adding a web tab.
   */
  test("plain click opens in Web Tile, modifier-click opens externally, Option-A card adapts, and canonical URL jumps in-app", async ({
    page,
  }) => {
    const linksWin = (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION, LINKS_WINDOW)).windowId;
    const targetWin = (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION, TARGET_WINDOW)).windowId;
    await gotoWindowRaw(page, TMUX_SERVER, linksWin);

    const origin = new URL(page.url()).origin;
    const localUrl = `http://localhost:${reportPort}/preview`;
    const oscUrl = "https://example.test/pr/1394";
    const canonicalUrl = `${origin}/${TMUX_SERVER}/${targetWin}`;

    sendLine(
      `=${TEST_SESSION}:${LINKS_WINDOW}`,
      `printf '\\nBARE %s\\nOSC \\033]8;;%s\\033\\\\View PR 1394\\033]8;;\\033\\\\\\nTAB %s\\n' '${localUrl}' '${oscUrl}' '${canonicalUrl}'`,
    );

    // 1. Bare URL hover → Option-A 1-line card (no URI header), then plain click → Web Tile.
    const barePt = await findTextPointInTerminal(page, linksWin, localUrl, "BARE ");
    await page.mouse.move(barePt.x, barePt.y);
    const card = page.getByTestId("terminal-link-card");
    await expect(card).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("terminal-link-card-uri")).toHaveCount(0);
    await expect(page.getByTestId("terminal-link-open-internal")).toHaveText("Web tile");

    await page.mouse.click(barePt.x, barePt.y);
    await expect.poll(() => windowOption(linksWin, "@rk_win_layout")).toBe("h(tty,web)");
    await expect.poll(() => windowOption(linksWin, "@rk_win_web_1")).toContain(`/proxy/${reportPort}/preview`);
    await expect(page.locator('iframe[title="Proxied content"]')).toBeVisible({ timeout: 10_000 });
    expect(await openedUrls(page)).toEqual([]);

    // 2. OSC 8 link hover → Option-A 2-line card showing real URI; Ctrl+Click → external once.
    // Wait for the split-layout resize to settle before reading post-split coordinates.
    await page.waitForTimeout(250);
    const oscPt = await findTextPointInTerminal(page, linksWin, "View PR 1394", "OSC ");
    await page.mouse.move(oscPt.x, oscPt.y);
    await expect(card).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("terminal-link-card-uri")).toContainText(oscUrl);

    await page.keyboard.down("Control");
    try {
      await page.mouse.click(oscPt.x, oscPt.y);
    } finally {
      await page.keyboard.up("Control");
    }
    await expect.poll(() => openedUrls(page)).toEqual([oscUrl]);

    // 3. Canonical HexoKit tab URL → plain click jumps in-app to targetWin.
    const tabPt = await findTextPointInTerminal(page, linksWin, canonicalUrl, "TAB ");
    await page.mouse.move(tabPt.x, tabPt.y);
    await expect(page.getByTestId("terminal-link-open-internal")).toHaveText("Jump to tab");
    await page.mouse.click(tabPt.x, tabPt.y);

    const targetSeg = targetWin.replace(/^@/, "");
    await expect(page).toHaveURL(new RegExp(`/${TMUX_SERVER}/${targetSeg}$`), { timeout: 10_000 });
    expect(await openedUrls(page)).toEqual([oscUrl]);
  });

  /**
   * Proves: when two links sit on consecutive rows (one directly above the
   * other), moving the pointer upward from the lower link into its hover card
   * does not get hijacked by the upper link — both straight-up travel through
   * the bridged gap and hovering near the right end of a wide lower link keep
   * the lower link's card open so its buttons remain clickable.
   *
   * Steps:
   * 1. Open the `adjacent` window and print two OSC 8 links on directly
   *    adjacent rows (`TOP` immediately above `BOT`, where `BOT` has a long
   *    label).
   * 2. Hover the lower link (`BOT`) near its right half until its hover card
   *    appears displaying `https://example.test/bottom`.
   * 3. Move the pointer smoothly upward in small steps from the lower link
   *    into the hover card's `Open` button and wait longer than the close-grace
   *    window so any spurious leave timer would have fired.
   * 4. Assert the card still shows `https://example.test/bottom` and clicking
   *    `Open` dispatches `https://example.test/bottom` (never `top`).
   */
  test("moving up into a hover card over an adjacent upper link does not hijack the popup", async ({ page }) => {
    const adjacentWin = (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION, ADJACENT_WINDOW)).windowId;
    await gotoWindowRaw(page, TMUX_SERVER, adjacentWin);

    const topUrl = "https://example.test/top";
    const botUrl = "https://example.test/bottom";

    sendLine(
      `=${TEST_SESSION}:${ADJACENT_WINDOW}`,
      `printf '\\nTOP \\033]8;;%s\\033\\\\https://example.test/very-long-upper-link-right-above-target\\033]8;;\\033\\\\\\nBOT \\033]8;;%s\\033\\\\https://example.test/very-long-lower-link-target-underneath\\033]8;;\\033\\\\\\n' '${topUrl}' '${botUrl}'`,
    );

    // Hover near the right half of the lower link so horizontal cursor-covering
    // anchoring and the vertical hit-bridge are both exercised.
    const botPt = await findTextPointInTerminal(page, adjacentWin, "target-underneath", "BOT ");
    await page.mouse.move(botPt.x, botPt.y);

    const card = page.getByTestId("terminal-link-card");
    await expect(card).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("terminal-link-card-uri")).toContainText(botUrl);

    // Move upward step-by-step from the lower link into the card's Open button.
    const openBtn = page.getByTestId("terminal-link-open-external");
    const openBox = await openBtn.boundingBox();
    expect(openBox).not.toBeNull();
    const targetX = openBox!.x + openBox!.width / 2;
    const targetY = openBox!.y + openBox!.height / 2;
    await page.mouse.move(targetX, targetY, { steps: 12 });
    // Dwell past the 150ms close-grace & retarget timers to verify the card
    // stays open (no spurious mouseleave close or upper-link hijack).
    await page.waitForTimeout(250);

    await expect(page.getByTestId("terminal-link-card-uri")).toContainText(botUrl);
    await page.mouse.click(targetX, targetY);
    await expect.poll(() => openedUrls(page)).toEqual([botUrl]);
  });
});

test.describe("Terminal links — mobile coarse-pointer M2 docked bar", () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true });

  /**
   * Proves: on a coarse-pointer mobile viewport, tapping a terminal link does
   * not immediately open a browser; instead it opens the docked M2
   * `TerminalLinkBar` with Web tile, Open, and Copy buttons, and tapping Open
   * executes once and dismisses the bar.
   *
   * Steps:
   * 1. Open the `links` window on a 375×812 touch viewport and emulate
   *    `(pointer: coarse)` media so coarse-pointer gating activates.
   * 2. Print a bare URL and tap its terminal coordinates.
   * 3. Assert `terminal-link-bar` appears (no desktop hover card) and no open
   *    fired yet.
   * 4. Tap `Open` in the bar; assert `window.open` records the URI once and
   *    the bar dismisses.
   */
  test("tapping a link opens the M2 docked link action bar and dispatches once on selection", async ({
    page,
  }) => {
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

    const linksWin = (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION, LINKS_WINDOW)).windowId;
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(linksWin)}`);
    await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: 15_000 });

    const mobileUrl = "https://example.test/mobile-m2";
    sendLine(`=${TEST_SESSION}:${LINKS_WINDOW}`, `printf '\\nMOBILE %s\\n' '${mobileUrl}'`);

    const pt = await findTextPointInTerminal(page, linksWin, mobileUrl);
    await page.mouse.move(pt.x, pt.y);
    await page.mouse.click(pt.x, pt.y);

    const bar = page.getByTestId("terminal-link-bar");
    await expect(bar).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("terminal-link-card")).toHaveCount(0);
    await expect(page.getByTestId("terminal-link-bar-uri")).toHaveText(mobileUrl);
    expect(await openedUrls(page)).toEqual([]);

    await page.getByTestId("terminal-link-bar-external").click();
    await expect(bar).toHaveCount(0);
    await expect.poll(() => openedUrls(page)).toEqual([mobileUrl]);
  });
});
