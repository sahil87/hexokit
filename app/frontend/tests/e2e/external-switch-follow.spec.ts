import { test, expect, type Page, type Request } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { CONFIRMATION_WINDOW_MS } from "../../src/lib/switch-overlay";
import { READY_TIMEOUT, gotoWindow, resolveWindow, seedComposeStrip } from "./_ready";
import { TMUX_SERVER, capturePane, createSession, killSession, listClients, listWindows, newWindow } from "./_tmux";

/**
 * External tmux window switches: on the home-tab terminal route the URL,
 * centered heading and Compose target follow tmux's active window, so a switch
 * made outside the UI (`tmux select-window`, `rk riff`'s `new-window`) moves
 * all of them and a Compose send lands in the window the terminal is showing.
 *
 * Shared setup: a `beforeEach` recreates the dedicated session
 * `e2e-follow-<ts>` on the isolated e2e server with two windows (`efs-a`,
 * `efs-b`), each running `cat` so submitted text echoes into that window's pane
 * and can be read back with `capture-pane`; `afterAll` kills it. Creating
 * the session leaves `efs-b` active, so deep-linking to `efs-a` is a cold
 * deep-link to a NON-active window (the page aligns tmux to the URL first).
 * The Compose strip is seeded ON before navigation; the external switch is
 * driven on the rig's tmux socket via `execFileSync` argument arrays. The
 * window id is the router's terminal segment (`@N`, percent-encoded or bare
 * `N` depending on who wrote the URL), so URL assertions match `windowId.slice(1)`
 * with an optional `@`/`%40` prefix.
 *
 * The cold deep-link starts a switch overlay that holds the URL on `efs-a`
 * until a snapshot confirms it. Each test waits for tmux itself to report
 * `efs-a` active before switching externally, and allows the follow up to the
 * overlay's bound: when tmux's `efs-a` and the external switch land in one
 * snapshot, the overlay never sees its confirmation and releases the URL at
 * its deadline.
 *
 * The page selects `efs-a` in tmux by two asynchronous routes: its terminal
 * stream selects the window on the server before attaching a client, and the
 * page POSTs a select when its first snapshot names another window. A select
 * that lands after the external switch puts tmux back on `efs-a` for good, so
 * the alignment wait also requires the terminal client to be attached and no
 * select request to be in flight (a `beforeEach` listener counts them).
 */

const TEST_SESSION = `e2e-follow-${Date.now()}`;

const SELECT_REQUEST = /\/api\/windows\/[^/]+\/select/;
/** The page's `POST /api/windows/:id/select` requests still in flight. */
let pendingSelects = 0;

/** A verified overlay ignores a snapshot that reports the pre-switch window
 *  (it may predate the select), so following an external switch back to that
 *  window can wait for the overlay deadline. */
const EXTERNAL_FOLLOW_TIMEOUT_MS = CONFIRMATION_WINDOW_MS + 5_000;

function selectWindowExternally(windowId: string): void {
  execFileSync("tmux", ["-L", TMUX_SERVER, "select-window", "-t", windowId], {
    stdio: "ignore",
  });
}

/** tmux's active window for `session` (tmux-side truth, not the UI's view). */
function tmuxActiveWindow(session: string): string {
  return execFileSync(
    "tmux",
    ["-L", TMUX_SERVER, "display-message", "-p", "-t", `=${session}:`, "#{window_id}"],
    { stdio: ["ignore", "pipe", "ignore"] },
  ).toString().trim();
}

function urlFor(windowId: string): RegExp {
  return new RegExp(`/${TMUX_SERVER}/(?:%40|@)?${windowId.slice(1)}(\\?.*)?$`);
}

/** Wait until the page shows `name` as the route's window: URL and centered
 *  heading. The Compose target is the window the URL names — it is proven by
 *  where a send lands, not by a label (the in-tile dock folds the label away). */
async function expectFollowed(page: Page, windowId: string, name: string, timeout?: number): Promise<void> {
  await expect(page).toHaveURL(urlFor(windowId), { timeout });
  await expect(page.getByRole("button", { name: `Rename tab ${name}` })).toBeVisible();
}

/** Wait until the cold deep-link's alignment has reached tmux. The terminal
 *  stream selects the window before it attaches its client, so an attached
 *  client means that select has landed. */
async function expectAligned(windowId: string): Promise<void> {
  await expect
    .poll(() => listClients().some((client) => client.session === TEST_SESSION), { timeout: READY_TIMEOUT })
    .toBe(true);
  await expect.poll(() => pendingSelects).toBe(0);
  await expect.poll(() => tmuxActiveWindow(TEST_SESSION)).toBe(windowId);
}

/** Stage a marker into the focused pane through the Compose strip (`Alt+Enter`,
 *  bracketed insert-without-submit; `cat` echoes the pasted bytes directly
 *  without a TUI composer prompt) and return it. */
async function sendViaCompose(page: Page, label: string): Promise<string> {
  const marker = `${label}${Date.now()}`;
  const input = page.getByTestId("compose-strip-input");
  await input.fill(marker);
  await input.press("Alt+Enter");
  await expect(input).toHaveValue("");
  return marker;
}

test.describe("Viewed window follows tmux", () => {
  test.beforeEach(async ({ page }) => {
    createSession(TEST_SESSION, {
      windows: [
        { name: "efs-a", command: "cat" },
        { name: "efs-b", command: "cat" },
      ],
    });
    await seedComposeStrip(page, true);
    pendingSelects = 0;
    const settled = (request: Request) => {
      if (SELECT_REQUEST.test(request.url())) pendingSelects--;
    };
    page.on("request", (request) => {
      if (SELECT_REQUEST.test(request.url())) pendingSelects++;
    });
    page.on("requestfinished", settled);
    page.on("requestfailed", settled);
  });

  test.afterAll(() => {
    killSession(TEST_SESSION);
  });

  /**
   * Proves: after a cold deep-link to a non-active tab, a `tmux select-window`
   * made outside the UI moves the URL and heading to the newly active window,
   * and a Compose send lands in that window — not the one the page first
   * opened.
   *
   * Steps:
   * 1. Resolve `efs-a` and `efs-b` (tmux leaves `efs-b` active).
   * 2. Deep-link to `efs-a`; assert URL and heading name `efs-a`, and poll
   *    until the page's terminal client is attached, no select request is in
   *    flight, and tmux reports `efs-a` active (the page aligned tmux to the
   *    URL).
   * 3. Run `tmux select-window` to `efs-b` on the rig's socket.
   * 4. Assert URL and heading follow to `efs-b`, within the switch overlay's
   *    bound.
   * 5. Send a marker through Compose; assert it appears in `efs-b`'s pane and
   *    not in `efs-a`'s.
   */
  test("an external select-window moves URL and heading and redirects Compose", async ({ page }) => {
    test.setTimeout(60_000);
    const a = (await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "efs-a")).windowId;
    const b = (await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "efs-b")).windowId;

    await gotoWindow(page, TMUX_SERVER, a);
    await expectFollowed(page, a, "efs-a");
    await expectAligned(a);

    selectWindowExternally(b);
    await expectFollowed(page, b, "efs-b", EXTERNAL_FOLLOW_TIMEOUT_MS);

    const marker = await sendViaCompose(page, "EFSEL");
    await expect.poll(() => capturePane(b), { timeout: 10_000 }).toContain(marker);
    expect(capturePane(a)).not.toContain(marker);
  });

  /**
   * Proves: a window created outside the UI (what `rk riff` does) becomes the
   * viewed window — URL and heading follow it, and a Compose send reaches the
   * new window rather than the tab `rk riff` was typed in.
   *
   * Steps:
   * 1. Resolve `efs-a`; deep-link to it, assert URL and heading name
   *    `efs-a`, and poll until the page's terminal client is attached, no
   *    select request is in flight, and tmux reports `efs-a` active.
   * 2. Run `tmux new-window` named `efs-riff` on the rig's socket (it becomes
   *    the session's active window).
   * 3. Resolve `efs-riff`; assert URL and heading follow it, within the switch
   *    overlay's bound.
   * 4. Send a marker through Compose; assert it appears in `efs-riff`'s pane
   *    and not in `efs-a`'s.
   */
  test("a window created externally becomes the viewed window and Compose target", async ({ page }) => {
    test.setTimeout(60_000);
    const a = (await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "efs-a")).windowId;

    await gotoWindow(page, TMUX_SERVER, a);
    await expectFollowed(page, a, "efs-a");
    await expectAligned(a);

    newWindow(TEST_SESSION, "efs-riff", { command: "cat" });
    const riff = listWindows(TEST_SESSION).find((w) => w.name === "efs-riff")?.windowId;
    expect(riff).toBeDefined();
    await expectFollowed(page, riff!, "efs-riff", EXTERNAL_FOLLOW_TIMEOUT_MS);

    const marker = await sendViaCompose(page, "EFRIFF");
    await expect.poll(() => capturePane(riff!), { timeout: 10_000 }).toContain(marker);
    expect(capturePane(a)).not.toContain(marker);
  });
});
