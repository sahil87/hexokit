/**
 * Demo: Canonical tab link Paste-to-Jump and deep-link click interception
 * across hosts in the Electron shell, recorded for PR evidence.
 *
 * Runs only under `just demo canonical-tab-links` (the desktop shell lane).
 * Shared setup: beforeAll creates two tmux windows on `TMUX_SERVER` and
 * afterAll removes them; `_demo.ts` launches the isolated two-host Electron
 * shell (`e2e-a` at `127.0.0.1` and `e2e-b` at `localhost`) and records the
 * whole private Xvfb display.
 */
import { beat, expect, openPalette, pace, READY_TIMEOUT, test } from "./_demo";
import {
  TMUX_SERVER,
  createSession,
  killSession,
  listWindows,
  newWindow,
} from "../../../frontend/tests/e2e/_tmux";
import { attachedOrigin, hostOrigins } from "../e2e/_shell";

const BEFORE = process.env.DEMO_VARIANT === "before";
const DEMO_SESSION = `demo-tab-links-${Date.now()}`;
let win1Num = "0";
let win2Num = "1";

test.describe("canonical-tab-links shell demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION);
    newWindow(DEMO_SESSION, "alpha");
    newWindow(DEMO_SESSION, "beta");
    const wins = listWindows(DEMO_SESSION);
    const w1 = wins.find((w) => w.name === "alpha");
    const w2 = wins.find((w) => w.name === "beta");
    if (!w1 || !w2) throw new Error("Failed to seed tmux windows for shell demo");
    win1Num = w1.windowId.replace(/^@/, "");
    win2Num = w2.windowId.replace(/^@/, "");
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  test("Paste-to-Jump and canonical tab URL deep-link switch hosts in-shell", async ({
    app,
    hostPage,
  }) => {
    const { a, b } = hostOrigins();
    await hostPage.goto(`${a}/${TMUX_SERVER}/${win1Num}`);
    await expect(hostPage.getByRole("button", { name: "Rename tab alpha" })).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await beat(hostPage, 800);

    const input = await openPalette(hostPage);
    await pace(hostPage);
    await input.fill(`${b}/${TMUX_SERVER}/${win2Num}`);
    await beat(hostPage, 1_000);

    if (BEFORE) {
      // Before: Paste-to-Jump does not exist; the palette reports no results.
      await beat(hostPage, 1_200);
      return;
    }

    await expect(
      hostPage.getByRole("listbox", { name: "Commands" }).getByRole("option").first(),
    ).toContainText(`Jump to e2e B › ${TMUX_SERVER} › @${win2Num}`);
    await input.press("Enter");
    await expect.poll(() => attachedOrigin(app)).toBe(b);
    await beat(hostPage, 1_200);

    // Click / window.open a canonical tab link back to e2e-a: intercepted in-shell.
    await hostPage.evaluate(
      (url) => {
        window.open(url, "_blank");
      },
      `${a}/${TMUX_SERVER}/${win1Num}`,
    );
    await expect.poll(() => attachedOrigin(app)).toBe(a);
    await expect(hostPage).toHaveURL(new RegExp(`/${TMUX_SERVER}/${win1Num}$`), {
      timeout: READY_TIMEOUT,
    });
    await beat(hostPage, 1_200);
  });
});
