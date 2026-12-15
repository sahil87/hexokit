import { test, expect, type Page } from "@playwright/test";
import { openPalette, READY_TIMEOUT, resolveWindow as resolveWindowRaw } from "./_ready";
import { TMUX_SERVER, createSession, killSession } from "./_tmux";

// Terminal tile find-in-buffer e2e — the chord, More controls, and the
// palette action all open the shared FindBar over the primary tty tile;
// `@xterm/addon-search` searches the live xterm client buffer with
// decorations (buffer highlights + overview-ruler ticks); Enter/⇧Enter
// navigate with wrap; Escape closes and clears; the terminal-native Aa/`.*`
// toggles and the muted buffer-scope hint behave per contract.
//
// Shared setup: `beforeAll` creates one dedicated session `e2e-ttyfind-<ts>`
// (80×24) on the isolated e2e tmux socket whose single window prints exactly
// three `FAIL` lines followed by `sleep 300` — a fixed, countable
// client-buffer payload; `afterAll` kills the session (best-effort).
// `beforeEach` sets a wide desktop viewport (1440×800). `gotoTtyWindow(id)`
// deep-links the window's terminal route (default `single:tty` — ONE tile)
// and waits for the `.xterm-screen` element. `awaitPaneOutput(id)` polls the
// registered terminal's (`window.__rkTerminals`) active buffer until all
// three `FAIL` lines have streamed in — no fixed sleeps. `focusTerminal`
// clicks the xterm area and focuses the helper textarea so keydowns arrive
// through the genuine input path. The per-test timeout is 30s (60s on CI) —
// the snapshot poll + route load + buffer poll exceed the 10s default on a
// contended runner.

// Own session so this file never collides with other specs (fullyParallel off).
const TEST_SESSION = `e2e-ttyfind-${Date.now()}`;
const DESKTOP_VIEWPORT = { width: 1440, height: 800 };

// The pane's fixed payload: exactly three occurrences of "FAIL", printed once
// and then idled — the client-buffer content the search addon scans.
const PANE_COMMAND =
  "printf 'step-1 FAIL alpha\\nstep-2 FAIL beta\\nstep-3 FAIL gamma\\n'; sleep 300";

async function resolveWindowId(page: Page): Promise<string> {
  return (await resolveWindowRaw(page, TMUX_SERVER, TEST_SESSION)).windowId;
}

/** Deep-link the window's terminal route (default `single:tty` — ONE tile)
 *  and wait for the xterm surface. */
async function gotoTtyWindow(page: Page, windowId: string): Promise<void> {
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.locator(".xterm-screen")).toBeVisible({ timeout: READY_TIMEOUT });
}

/** Poll the registered terminal's buffer until all three FAIL lines landed —
 *  the relay attach + first-frame delay absorbed by polling, never a sleep. */
async function awaitPaneOutput(page: Page, windowId: string): Promise<void> {
  await expect
    .poll(
      () =>
        page.evaluate((wid) => {
          const term = window.__rkTerminals?.[wid];
          if (!term) return -1;
          const buf = term.buffer.active;
          let count = 0;
          for (let y = 0; y < buf.length; y++) {
            const line = buf.getLine(y)?.translateToString(true) ?? "";
            count += line.split("FAIL").length - 1;
          }
          return count;
        }, windowId),
      { timeout: READY_TIMEOUT },
    )
    .toBe(3);
}

/** Focus the terminal so keydowns arrive through the xterm helper textarea —
 *  the chord then rides the terminal seam's shifted-tier refusal up to the
 *  window dispatcher. */
async function focusTerminal(page: Page): Promise<void> {
  await page.locator("[role='application']").click();
  await page.locator(".xterm-helper-textarea").focus();
}

const findBar = (page: Page) => page.getByTestId("terminal-find-bar");
const findInput = (page: Page) => findBar(page).getByLabel("Find query");
const findCounter = (page: Page) => findBar(page).getByLabel("Match count");
async function openFind(page: Page) {
  await expect(page.getByTestId("minimal-terminal-heading")).toBeVisible();
  await page.getByRole("button", { name: "More terminal actions" }).click();
  await page.getByRole("menu", { name: "More terminal actions" }).getByRole("menuitem", { name: "Find in terminal" }).click();
}
/** The addon's buffer-highlight decoration elements (DOM decoration layer,
 *  rendered regardless of the WebGL/canvas renderer choice). */
const findDecorations = (page: Page) => page.locator(".xterm-find-result-decoration");

test.describe("Terminal tile — find in buffer (260819-zqf9)", () => {
  // Setup per test (snapshot poll + route load + buffer poll) exceeds the
  // 10s default budget on a contended runner.
  test.setTimeout(process.env.CI ? 60_000 : 30_000);

  test.beforeAll(() => {
    createSession(TEST_SESSION, {
      windows: [{ name: "find", command: PANE_COMMAND }],
    });
  });

  test.afterAll(() => {
    killSession(TEST_SESSION);
  });

  test.beforeEach(async ({ page }) => {
    await page.setViewportSize(DESKTOP_VIEWPORT);
  });

  /**
   * Proves: the full find flow on a tty tile — the shifted-tier chord the
   * Linux rig resolves (⇧Ctrl+F; ⌘F on mac) opens the bar under terminal
   * focus via the terminal seam's refusal rule, the counter tracks the
   * addon's `onDidChangeResults`, navigation wraps, decorations render (and
   * the overview ruler exists at all — the constructor `overviewRuler`
   * option), the buffer-scope note appears once a search has run, and
   * Escape closes the bar, clears every decoration, and returns focus to
   * the pane.
   *
   * Steps:
   * 1. Resolve the window, open its terminal route, wait for the pane
   *    payload.
   * 2. Focus the terminal; press `Shift+Control+f`; assert the find bar is
   *    visible with its input focused.
   * 3. Fill `FAIL`; assert the counter reads `1/3`.
   * 4. Assert find decorations exist in the DOM decoration layer (a count
   *    poll — the elements size with the render loop) and the
   *    `.xterm-decoration-overview-ruler` element renders.
   * 5. Assert the `Search scope` note reads `… since attach`.
   * 6. Press Enter three times: counter reads `2/3`, `3/3`, then wraps to
   *    `1/3`; press `Shift+Enter`: reads `3/3`.
   * 7. Press Escape: the bar is gone, no find decorations remain, and the
   *    xterm helper textarea holds focus again.
   */
  test("(a) the chord opens the bar over real pane output; query counts + decorates; Enter navigates with wrap; Escape clears", async ({
    page,
  }) => {
    const windowId = await resolveWindowId(page);
    await gotoTtyWindow(page, windowId);
    await awaitPaneOutput(page, windowId);

    // Wait for the desktop Agent Bar + initial hideTmuxStatus fit to settle
    // before reading rowsBeforeFind so FindBar's 35px shrink is observable.
    await expect(page.getByTestId("minimal-terminal-heading")).toBeVisible({ timeout: READY_TIMEOUT });
    await expect
      .poll(
        () =>
          page.evaluate((wid) => {
            const term = window.__rkTerminals?.[wid];
            if (!term) return false;
            const bottom = term.buffer.active.getLine(term.rows - 1)?.translateToString(true) ?? "";
            return bottom.includes(":find");
          }, windowId),
        { timeout: 5_000 },
      )
      .toBe(true);
    const rowsBeforeFind = await page.evaluate(
      (wid) => window.__rkTerminals?.[wid]?.rows ?? 0,
      windowId,
    );
    await focusTerminal(page);
    await page.keyboard.press("Shift+Control+f");
    await expect(findBar(page)).toBeVisible({ timeout: 5_000 });
    await expect(findInput(page)).toBeFocused();

    // Wait for FindBar's 35px layout reflow (fitAndSync → ws.resize → tmux
    // repaint of the bottom status row) to complete before searching, so
    // tmux's SIGWINCH redraw does not clear the active match selection mid-test.
    await expect
      .poll(
        () =>
          page.evaluate(
            ({ wid, prevRows }) => {
              const term = window.__rkTerminals?.[wid];
              if (!term || term.rows >= prevRows) return false;
              const bottom = term.buffer.active.getLine(term.rows - 1)?.translateToString(true) ?? "";
              return bottom.includes(":find");
            },
            { wid: windowId, prevRows: rowsBeforeFind },
          ),
        { timeout: 5_000 },
      )
      .toBe(true);

    // Three occurrences in the pane payload.
    await findInput(page).fill("FAIL");
    await expect(findCounter(page)).toHaveText("1/3");

    // Decorations: buffer highlights land in the DOM decoration layer (the
    // elements size with the render loop, so count/attach is the honest
    // signal — not visibility), and the overview ruler exists at all only
    // because the Terminal constructor carries the `overviewRuler` width
    // option.
    await expect
      .poll(() => findDecorations(page).count(), { timeout: 5_000 })
      .toBeGreaterThan(0);
    await expect(page.locator(".xterm-decoration-overview-ruler")).toHaveCount(1);

    // The buffer-scope hint appears once a search has run.
    await expect(findBar(page).getByLabel("Search scope")).toHaveText(/since attach/);

    // Enter advances with wrap; Shift+Enter retreats.
    await findInput(page).press("Enter");
    await expect(findCounter(page)).toHaveText("2/3");
    await findInput(page).press("Enter");
    await expect(findCounter(page)).toHaveText("3/3");
    await findInput(page).press("Enter");
    await expect(findCounter(page)).toHaveText("1/3");
    await findInput(page).press("Shift+Enter");
    await expect(findCounter(page)).toHaveText("3/3");

    // Escape closes the bar, clears every decoration, and returns focus to
    // the pane.
    await findInput(page).press("Escape");
    await expect(findBar(page)).toHaveCount(0);
    await expect(findDecorations(page)).toHaveCount(0);
    await expect(page.locator(".xterm-helper-textarea")).toBeFocused();
  });

  /**
   * Proves: the TTY `▾` menu (`More terminal actions`) opens Find and hands
   * focus to its input.
   * Steps:
   * 1. Open a terminal and wait for pane output.
   * 2. Choose Find in terminal from `More terminal actions` and check that the menu closes.
   * 3. Press Escape to dismiss the search bar.
   */
  test("(b) TTY overflow menu opens Find and Escape closes it", async ({
    page,
  }) => {
    const windowId = await resolveWindowId(page);
    await gotoTtyWindow(page, windowId);
    await awaitPaneOutput(page, windowId);

    await openFind(page);
    await expect(findInput(page)).toBeFocused();
    await expect(page.getByRole("menu", { name: "More terminal actions" })).toBeHidden();
    await findInput(page).press("Escape");
    await expect(findBar(page)).toHaveCount(0);
  });

  /**
   * Proves: the palette discovery surface — the action exists while the
   * rendered layout includes a tty tile and opens the bar through the same
   * `terminal-find:open` seam as the chord.
   *
   * Steps:
   * 1. Open the terminal route; wait for the pane payload.
   * 2. Open the palette (`openPalette`); fill `Terminal: Find`; assert the `Terminal: Find`
   *    option is visible; click it.
   * 3. Assert the find bar is visible.
   */
  test("(c) the `Terminal: Find` palette entry opens the bar (registry id-join hint)", async ({
    page,
  }) => {
    const windowId = await resolveWindowId(page);
    await gotoTtyWindow(page, windowId);
    await awaitPaneOutput(page, windowId);

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Terminal: Find");
    const option = page.getByRole("option", { name: /Terminal: Find/ });
    await expect(option).toBeVisible({ timeout: 10_000 });
    await option.click();
    await expect(findBar(page)).toBeVisible({ timeout: 5_000 });
  });

  /**
   * Proves: the edge contracts — a no-match query floors the counter at
   * `0/0` with navigation a no-op, and a malformed pattern under the `.*`
   * regex toggle is caught (addon throw → `false`) without breaking the
   * bar, which then recovers on a plain query.
   *
   * Steps:
   * 1. Open the terminal route; open the bar from More controls.
   * 2. Fill `ZZZZZ`; assert `0/0`; press Enter; assert still `0/0`.
   * 3. Click the `Match regex` toggle; fill `([`; assert the bar stays
   *    visible and the counter reads `0/0`.
   * 4. Toggle regex off; fill `FAIL`; assert the counter reads `1/3`.
   */
  test("(d) zero-match reads 0/0; an invalid regex does not throw and the bar recovers", async ({
    page,
  }) => {
    const windowId = await resolveWindowId(page);
    await gotoTtyWindow(page, windowId);
    await awaitPaneOutput(page, windowId);

    await openFind(page);
    await expect(findBar(page)).toBeVisible({ timeout: 5_000 });

    // No-match query: the counter floors at 0/0 and navigation no-ops.
    await findInput(page).fill("ZZZZZ");
    await expect(findCounter(page)).toHaveText("0/0");
    await findInput(page).press("Enter");
    await expect(findCounter(page)).toHaveText("0/0");

    // Regex toggle + malformed pattern: the addon's throw is caught — the bar
    // stays open and functional.
    await findBar(page).getByLabel("Match regex").click();
    await findInput(page).fill("([");
    await expect(findBar(page)).toBeVisible();
    await expect(findCounter(page)).toHaveText("0/0");

    // Recovery: regex off, a real query finds again.
    await findBar(page).getByLabel("Match regex").click();
    await findInput(page).fill("FAIL");
    await expect(findCounter(page)).toHaveText("1/3");
  });
});
