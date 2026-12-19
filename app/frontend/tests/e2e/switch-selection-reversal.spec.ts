import { test, expect, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { READY_TIMEOUT, gotoServerReady } from "./_ready";
import { TMUX_SERVER, createSession, killSession, listWindows } from "./_tmux";

/**
 * Stale and reordered tab selection reversals: verifies that delayed or
 * out-of-order `POST /api/windows/:id/select` confirmations and rapid
 * `A -> B -> A` switches never roll back a newer user selection on either
 * home + borrowed (`@N/tty` isolated) tiles or plain same-session tabs, while
 * genuine external tmux window changes continue to move the active tab.
 *
 * Shared setup: creates isolated tmux sessions on the worktree e2e server in
 * `beforeAll` (`isoHostSess` with two home tabs borrowing foreign `@N/tty`
 * tiles from `isoForSess`, plus `sameSess` with three tabs printing distinct
 * terminal markers) and kills them in `afterAll`. Individual tests intercept
 * `POST /api/windows/:id/select` with `page.route` to inject deterministic
 * out-of-order delays, then remove the route on completion. Assertions read
 * real rendered terminal buffers via `window.__rkTerminals` and real tmux
 * `#{window_id}` state.
 */

const TS = Date.now();
const ISO_HOST_SESS = `e2e-rev-host-${TS}`;
const ISO_FOR_SESS = `e2e-rev-for-${TS}`;
const SAME_SESS = `e2e-rev-same-${TS}`;

let hostA = "";
let hostB = "";
let isoA = "";
let isoB = "";
let swA = "";
let swB = "";
let swC = "";

function setWindowOption(windowId: string, option: string, value: string): void {
  execFileSync("tmux", ["-L", TMUX_SERVER, "set-option", "-w", "-t", windowId, option, value], {
    stdio: "ignore",
  });
}

function selectWindowExternally(windowId: string): void {
  execFileSync("tmux", ["-L", TMUX_SERVER, "select-window", "-t", windowId], {
    stdio: "ignore",
  });
}

function tmuxActiveWindow(session: string): string {
  return execFileSync(
    "tmux",
    ["-L", TMUX_SERVER, "display-message", "-p", "-t", `=${session}:`, "#{window_id}"],
    { stdio: ["ignore", "pipe", "ignore"] },
  )
    .toString()
    .trim();
}

function urlFor(windowId: string): RegExp {
  return new RegExp(`/${TMUX_SERVER}/(?:%40|@)?${windowId.slice(1)}(\\?.*)?$`);
}

async function waitForTerminalMarker(
  page: Page,
  windowId: string,
  marker: string,
): Promise<void> {
  await expect
    .poll(
      async () =>
        page.evaluate(
          ({ wid, needle }) => {
            const term = (
              window as unknown as {
                __rkTerminals?: Record<
                  string,
                  {
                    buffer: {
                      active: {
                        length: number;
                        getLine: (y: number) => { translateToString: (trim?: boolean) => string } | undefined;
                      };
                    };
                  }
                >;
              }
            ).__rkTerminals?.[wid];
            if (!term) return false;
            const buf = term.buffer.active;
            for (let y = 0; y < buf.length; y++) {
              if ((buf.getLine(y)?.translateToString(true) ?? "").includes(needle)) {
                return true;
              }
            }
            return false;
          },
          { wid: windowId, needle: marker },
        ),
      { timeout: READY_TIMEOUT },
    )
    .toBe(true);
}

test.describe("selection reversal prevention", () => {
  test.beforeAll(() => {
    createSession(ISO_FOR_SESS, {
      windows: [
        { name: "for-a", command: "sh -c 'printf \"\\nE2E_ISO_A_MARKER\\n\"; sleep 600'" },
        { name: "for-b", command: "sh -c 'printf \"\\nE2E_ISO_B_MARKER\\n\"; sleep 600'" },
      ],
    });
    const forWins = listWindows(ISO_FOR_SESS);
    isoA = forWins[0]!.windowId;
    isoB = forWins[1]!.windowId;

    createSession(ISO_HOST_SESS, {
      windows: [
        { name: "host-a", command: "sh -c 'printf \"\\nE2E_HOST_A_MARKER\\n\"; sleep 600'" },
        { name: "host-b", command: "sh -c 'printf \"\\nE2E_HOST_B_MARKER\\n\"; sleep 600'" },
      ],
    });
    const hostWins = listWindows(ISO_HOST_SESS);
    hostA = hostWins[0]!.windowId;
    hostB = hostWins[1]!.windowId;
    setWindowOption(hostA, "@rk_win_layout", `h(tty,${isoA}/tty)`);
    setWindowOption(hostB, "@rk_win_layout", `h(tty,${isoB}/tty)`);

    createSession(SAME_SESS, {
      windows: [
        { name: "sw-a", command: "sh -c 'printf \"\\nE2E_SW_A_MARKER\\n\"; sleep 600'" },
        { name: "sw-b", command: "sh -c 'printf \"\\nE2E_SW_B_MARKER\\n\"; sleep 600'" },
        { name: "sw-c", command: "sh -c 'printf \"\\nE2E_SW_C_MARKER\\n\"; sleep 600'" },
      ],
    });
    const sameWins = listWindows(SAME_SESS);
    swA = sameWins[0]!.windowId;
    swB = sameWins[1]!.windowId;
    swC = sameWins[2]!.windowId;
  });

  test.afterAll(() => {
    killSession(ISO_HOST_SESS);
    killSession(ISO_FOR_SESS);
    killSession(SAME_SESS);
  });

  /**
   * Proves: Rapid A -> B -> A switching between home tabs with borrowed
   * (`@N/tty` isolated) tiles never rolls back to B when B's `selectWindow`
   * POST is delayed behind A's newer POST, and A's borrowed terminal paints
   * its real marker cleanly.
   *
   * Steps:
   * 1. Navigate to `hostA` (which borrows `isoA/tty`) and verify its real
   *    borrowed terminal marker `E2E_ISO_A_MARKER` is rendered.
   * 2. Intercept `POST /api/windows/:id/select` for `hostB` with a deterministic
   *    release gate so `hostB`'s select stays in flight until `hostA`'s newer
   *    select finishes, forcing out-of-order server arrival.
   * 3. Click `hostB`, click `hostA`, wait for `hostA`'s select response, then
   *    release `hostB`'s delayed POST and capture its response payload.
   * 4. Assert the delayed `hostB` select was rejected as superseded, tmux
   *    remains on `hostA`, the URL stays on `hostA` without bouncing back to
   *    `hostB`, and `isoA`'s terminal still renders `E2E_ISO_A_MARKER`.
   */
  test("home + borrowed tiles resist delayed out-of-order select on rapid A -> B -> A", async ({ page }) => {
    const sidebar = await gotoServerReady(page, TMUX_SERVER, ISO_HOST_SESS);
    const expand = sidebar.getByRole("button", { name: `Expand ${ISO_HOST_SESS}`, exact: true });
    if (await expand.isVisible().catch(() => false)) {
      await expand.click();
    }

    await page.goto(`/${TMUX_SERVER}/${hostA.slice(1)}`);
    await expect(page).toHaveURL(urlFor(hostA), { timeout: READY_TIMEOUT });
    await waitForTerminalMarker(page, isoA, "E2E_ISO_A_MARKER");
    await expect.poll(() => tmuxActiveWindow(ISO_HOST_SESS), { timeout: READY_TIMEOUT }).toBe(hostA);

    const delayedB: { result: { ok?: boolean; superseded?: boolean } | null } = { result: null };
    let markBIntercepted!: () => void;
    const bIntercepted = new Promise<void>((r) => { markBIntercepted = r; });
    let releaseB!: () => void;
    const bReleaseGate = new Promise<void>((r) => { releaseB = r; });

    const encodedHostB = encodeURIComponent(hostB);
    const encodedHostA = encodeURIComponent(hostA);
    const routePattern = `**/api/windows/${encodedHostB}/select*`;
    await page.route(routePattern, async (route) => {
      markBIntercepted();
      await bReleaseGate;
      const resp = await route.fetch();
      delayedB.result = (await resp.json().catch(() => null)) as { ok?: boolean; superseded?: boolean } | null;
      await route.fulfill({ response: resp });
    });

    try {
      const rowA = sidebar.locator(`[data-window-id="${hostA}"]`).getByRole("button").first();
      const rowB = sidebar.locator(`[data-window-id="${hostB}"]`).getByRole("button").first();
      await rowB.click();
      await bIntercepted;
      await expect(page).toHaveURL(urlFor(hostB), { timeout: READY_TIMEOUT });

      const hostASelectDone = page.waitForResponse(
        (res) => res.url().includes(`/api/windows/${encodedHostA}/select`) && res.status() === 200,
        { timeout: READY_TIMEOUT },
      );
      await rowA.click();
      await hostASelectDone;
      await expect(page).toHaveURL(urlFor(hostA), { timeout: READY_TIMEOUT });

      // Now release B's delayed POST so it arrives strictly out of order after A's POST.
      releaseB();
      await expect.poll(() => delayedB.result, { timeout: READY_TIMEOUT }).not.toBeNull();
      expect(delayedB.result?.superseded).toBe(true);

      // URL, tmux active window, and borrowed tile marker must remain on hostA / isoA.
      await page.waitForTimeout(500);
      await expect(page).toHaveURL(urlFor(hostA));
      expect(tmuxActiveWindow(ISO_HOST_SESS)).toBe(hostA);
      await waitForTerminalMarker(page, isoA, "E2E_ISO_A_MARKER");
    } finally {
      releaseB();
      await page.unroute(routePattern);
    }
  });

  /**
   * Proves: Same-session rapid A -> B -> A switching resists a delayed
   * out-of-order select for B, paints A's real marker, and still follows a
   * subsequent genuine external `tmux select-window` to C.
   *
   * Steps:
   * 1. Navigate to `swA` in `sameSess` and confirm `E2E_SW_A_MARKER` paints.
   * 2. Hold `POST /api/windows/<swB>/select` behind a deterministic gate, click
   *    `swB`, click `swA`, wait for `swA`'s select response, then release `swB`.
   * 3. Verify `swB`'s delayed POST is marked superseded, the URL stays on
   *    `swA`, and `E2E_SW_A_MARKER` is rendered in `swA`'s terminal.
   * 4. Run an external `tmux select-window` to `swC` and assert the UI follows
   *    `swC` and renders `E2E_SW_C_MARKER`.
   */
  test("same-session rapid A -> B -> A resists stale rollback while following genuine external changes", async ({ page }) => {
    const sidebar = await gotoServerReady(page, TMUX_SERVER, SAME_SESS);
    const expand = sidebar.getByRole("button", { name: `Expand ${SAME_SESS}`, exact: true });
    if (await expand.isVisible().catch(() => false)) {
      await expand.click();
    }

    await page.goto(`/${TMUX_SERVER}/${swA.slice(1)}`);
    await expect(page).toHaveURL(urlFor(swA), { timeout: READY_TIMEOUT });
    await waitForTerminalMarker(page, swA, "E2E_SW_A_MARKER");
    await expect.poll(() => tmuxActiveWindow(SAME_SESS), { timeout: READY_TIMEOUT }).toBe(swA);

    const delayedB: { result: { ok?: boolean; superseded?: boolean } | null } = { result: null };
    let markBIntercepted!: () => void;
    const bIntercepted = new Promise<void>((r) => { markBIntercepted = r; });
    let releaseB!: () => void;
    const bReleaseGate = new Promise<void>((r) => { releaseB = r; });

    const encodedSwB = encodeURIComponent(swB);
    const encodedSwA = encodeURIComponent(swA);
    const routePattern = `**/api/windows/${encodedSwB}/select*`;
    await page.route(routePattern, async (route) => {
      markBIntercepted();
      await bReleaseGate;
      const resp = await route.fetch();
      delayedB.result = (await resp.json().catch(() => null)) as { ok?: boolean; superseded?: boolean } | null;
      await route.fulfill({ response: resp });
    });

    try {
      const rowA = sidebar.locator(`[data-window-id="${swA}"]`).getByRole("button").first();
      const rowB = sidebar.locator(`[data-window-id="${swB}"]`).getByRole("button").first();
      await rowB.click();
      await bIntercepted;
      await expect(page).toHaveURL(urlFor(swB), { timeout: READY_TIMEOUT });

      const swASelectDone = page.waitForResponse(
        (res) => res.url().includes(`/api/windows/${encodedSwA}/select`) && res.status() === 200,
        { timeout: READY_TIMEOUT },
      );
      await rowA.click();
      await swASelectDone;
      await expect(page).toHaveURL(urlFor(swA), { timeout: READY_TIMEOUT });

      releaseB();
      await expect.poll(() => delayedB.result, { timeout: READY_TIMEOUT }).not.toBeNull();
      expect(delayedB.result?.superseded).toBe(true);

      await page.waitForTimeout(500);
      await expect(page).toHaveURL(urlFor(swA));
      expect(tmuxActiveWindow(SAME_SESS)).toBe(swA);
      await waitForTerminalMarker(page, swA, "E2E_SW_A_MARKER");
    } finally {
      releaseB();
      await page.unroute(routePattern);
    }

    // Genuine external tmux change must still move the UI to swC.
    selectWindowExternally(swC);
    await expect(page).toHaveURL(urlFor(swC), { timeout: READY_TIMEOUT });
    await waitForTerminalMarker(page, swC, "E2E_SW_C_MARKER");
  });
});
