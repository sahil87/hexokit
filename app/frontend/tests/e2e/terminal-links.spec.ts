/**
 * Terminal link single-open, adaptive hover card (Option A), canonical tab
 * in-app jump, and mobile docked link bar (M2) e2e suite.
 *
 * Shared setup: `beforeAll` creates a dedicated session `e2e-tlink-<ts>` on
 * the isolated tmux server with a real loopback HTTP report server and four
 * windows (`links-<ts>` for interactive link tests, `adjacent-<ts>` for
 * stacked-row hover-card travel tests without a prior web split, `files-<ts>`
 * for cursor & clickable file-path tests on a clean tty layout, and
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
const FILES_WINDOW = `files-${STAMP}`;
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
      { name: FILES_WINDOW, command: "bash --norc --noprofile" },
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

  /**
   * Proves: under tmux `mouse on` (`.xterm.enable-mouse-events`), plain
   * terminal text renders the I-beam cursor (`cursor: text`), hovering a
   * clickable file path switches to `cursor: pointer`, hovering a file path
   * renders `Open in Code` + `Copy` without `Open`, a URL containing a
   * file-like suffix stays a URL (non-collision), missing files return real
   * backend 404 without mutating layout, and valid two-phase `code-open`
   * expands the `code` tile and sends `{ path, line, col }`.
   *
   * Steps:
   * 1. Open the clean `files` window and print plain text, a URL containing a
   *    `.tsx:42` tail, a missing file path, and `app/frontend/src/app.tsx:42:10`.
   * 2. Verify `.xterm.enable-mouse-events` is present and computed `cursor`
   *    over plain text is `text`.
   * 3. Hover the URL with a file-like path; assert computed `cursor` is
   *    `pointer` and the hover card shows `Web tile` (not `Open in Code`).
   * 4. Hover `app/frontend/src/app.tsx:42:10`; assert computed `cursor` is
   *    `pointer` and the hover card renders `Open in Code` and `Copy` with no
   *    external `Open` button.
   * 5. Click the missing path without route stubs; assert the real backend
   *    returns `File not found` toast with `Copy` and leaves `@rk_win_layout`
   *    unchanged.
   * 6. Stub `code-open` to return `editor_not_ready` on `waitMs: 0` then `ok`
   *    on `waitMs: 10000`, click `app/frontend/src/app.tsx:42:10`, and assert
   *    both requests and `@rk_win_layout` expanding to `h(tty,code)`.
   */
  test("I-beam over mouse-enabled xterm, pointer on link hover, file-path card, URL non-collision, and code-open routing", async ({
    page,
  }) => {
    const filesWin = (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION, FILES_WINDOW)).windowId;
    await gotoWindowRaw(page, TMUX_SERVER, filesWin);

    const urlWithFile = "https://example.test/org/repo/blob/main/src/app.tsx:42";
    const missingFile = "nonexistent/missing-file.ts:9";
    const validFile = "app/frontend/src/app.tsx:42:10";

    sendLine(
      `=${TEST_SESSION}:${FILES_WINDOW}`,
      `printf '\\nPLAIN_TEXT_HERE\\nURL %s\\nMISS %s\\nFILE %s\\n' '${urlWithFile}' '${missingFile}' '${validFile}'`,
    );

    const xtermEl = page.locator(".xterm.enable-mouse-events").first();
    const screenEl = xtermEl.locator(".xterm-screen").first();
    await expect(xtermEl).toBeVisible({ timeout: 10_000 });

    const plainPt = await findTextPointInTerminal(page, filesWin, "PLAIN_TEXT_HERE");
    await page.mouse.move(plainPt.x, plainPt.y);
    const plainCursor = await xtermEl.evaluate((el) => getComputedStyle(el).cursor);
    const plainScreenCursor = await screenEl.evaluate((el) => getComputedStyle(el).cursor);
    expect(plainCursor).toBe("text");
    expect(plainScreenCursor).toBe("text");

    // URL containing a file-like path must remain a URL link (non-collision).
    const urlPt = await findTextPointInTerminal(page, filesWin, urlWithFile, "URL ");
    await page.mouse.move(urlPt.x, urlPt.y);
    await expect.poll(() => screenEl.evaluate((el) => getComputedStyle(el).cursor)).toBe("pointer");
    const card = page.getByTestId("terminal-link-card");
    await expect(card).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("terminal-link-open-internal")).toHaveText("Web tile");

    // File path hover shows cursor: pointer and Open in Code + Copy (no Open external).
    const filePt = await findTextPointInTerminal(page, filesWin, validFile, "FILE ");
    await page.mouse.move(filePt.x, filePt.y);
    await expect.poll(() => screenEl.evaluate((el) => getComputedStyle(el).cursor)).toBe("pointer");
    await expect(page.getByTestId("terminal-link-open-internal")).toHaveText("Open in Code");
    await expect(page.getByTestId("terminal-link-open-external")).toHaveCount(0);
    await expect(page.getByTestId("terminal-link-copy")).toHaveText("Copy");

    // Real backend 404 check on missing path: dismiss the open card first, then
    // click the missing path and verify layout stays unchanged with a toast.
    await page.mouse.move(plainPt.x, plainPt.y);
    await expect(card).toHaveCount(0, { timeout: 2_000 });
    const missPt = await findTextPointInTerminal(page, filesWin, missingFile, "MISS ");
    await page.mouse.move(missPt.x, missPt.y);
    await expect.poll(() => screenEl.evaluate((el) => getComputedStyle(el).cursor)).toBe("pointer");
    await page.mouse.click(missPt.x, missPt.y);
    await expect(page.getByText("File not found: nonexistent/missing-file.ts")).toBeVisible({ timeout: 5_000 });
    expect(await windowOption(filesWin, "@rk_win_layout")).toBe("");

    // Two-phase code-open routing: waitMs:0 editor_not_ready → expand code → waitMs:10000 ok.
    const codeOpenCalls: Array<{ path?: string; line?: number; col?: number; waitMs?: number }> = [];
    await page.route("**/api/windows/*/code-open*", async (route) => {
      const payload = route.request().postDataJSON() as {
        path?: string;
        line?: number;
        col?: number;
        waitMs?: number;
      };
      codeOpenCalls.push(payload);
      if (codeOpenCalls.length === 1) {
        await route.fulfill({
          status: 503,
          contentType: "application/json",
          body: JSON.stringify({ code: "editor_not_ready", error: "code editor is not open for this tab" }),
        });
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true, resolvedPath: "/repo/app/frontend/src/app.tsx", lineSupported: true }),
      });
    });

    await page.mouse.move(filePt.x, filePt.y);
    await page.mouse.click(filePt.x, filePt.y);
    await expect.poll(() => codeOpenCalls.length, { timeout: 5_000 }).toBe(2);
    expect(codeOpenCalls[0]).toEqual({ path: "app/frontend/src/app.tsx", line: 42, col: 10, waitMs: 0 });
    expect(codeOpenCalls[1]).toEqual({ path: "app/frontend/src/app.tsx", line: 42, col: 10, waitMs: 10000 });
    await expect.poll(() => windowOption(filesWin, "@rk_win_layout")).toBe("h(tty,code)");
    expect(await openedUrls(page)).toEqual([]);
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

  /**
   * Proves: on a coarse-pointer mobile viewport, tapping a clickable file path
   * opens the docked M2 `TerminalLinkBar` with `Open in Code` and `Copy`
   * (omitting `Open`), and tapping `Open in Code` posts to `code-open` and
   * dismisses the bar.
   *
   * Steps:
   * 1. Open `files` window on the 375×812 touch viewport with `(pointer: coarse)`
   *    emulation and stub `code-open` to return 200 ok.
   * 2. Print `src/app.tsx:42:10` and tap its coordinates.
   * 3. Assert `terminal-link-bar` displays `Open in Code` and `Copy` with no
   *    external `Open` button.
   * 4. Tap `Open in Code`; assert the bar dismisses and `code-open` received
   *    `{ path: "src/app.tsx", line: 42, col: 10 }`.
   */
  test("tapping a file path opens the M2 bar with Open in Code and Copy (no Open external)", async ({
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

    const codeOpenCalls: Array<{ path?: string; line?: number; col?: number }> = [];
    await page.route("**/api/windows/*/code-open*", async (route) => {
      codeOpenCalls.push(route.request().postDataJSON() as { path?: string; line?: number; col?: number });
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true, resolvedPath: "/repo/src/app.tsx", lineSupported: true }),
      });
    });

    const filesWin = (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION, FILES_WINDOW)).windowId;
    await page.request.post(`/api/windows/${encodeURIComponent(filesWin)}/options?server=${encodeURIComponent(TMUX_SERVER)}`, {
      data: { options: { "@rk_win_layout": "tty" } },
    });
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(filesWin)}`);
    await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: 15_000 });

    const fileToken = "src/app.tsx:42:10";
    sendLine(`=${TEST_SESSION}:${FILES_WINDOW}`, `printf '\\nMFILE %s\\n' '${fileToken}'`);

    const pt = await findTextPointInTerminal(page, filesWin, fileToken, "MFILE ");
    await page.mouse.move(pt.x, pt.y);
    await page.mouse.click(pt.x, pt.y);

    const bar = page.getByTestId("terminal-link-bar");
    await expect(bar).toBeVisible({ timeout: 5_000 });
    await expect(page.getByTestId("terminal-link-bar-uri")).toHaveText(fileToken);
    await expect(page.getByTestId("terminal-link-bar-internal")).toHaveText("Open in Code");
    await expect(page.getByTestId("terminal-link-bar-external")).toHaveCount(0);
    await expect(page.getByTestId("terminal-link-bar-copy")).toHaveText("Copy");

    await page.getByTestId("terminal-link-bar-internal").click();
    await expect(bar).toHaveCount(0);
    await expect.poll(() => codeOpenCalls).toEqual([{ path: "src/app.tsx", line: 42, col: 10, waitMs: 0 }]);
  });
});
