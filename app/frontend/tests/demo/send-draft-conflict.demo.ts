/**
 * Demo: a send from the dashboard never lands on top of an unsent draft in the
 * agent's input. The pane shows an agent-style input (`❯ `) that already holds
 * text the person typed but did not submit. Sending a different message from
 * the compose strip is refused with a conflict toast that says how to recover;
 * the terminal draft stays as it was and the strip keeps the unsent message.
 * On the base ref the same send is pasted after the terminal draft and
 * submitted, so the recording shows the two texts merged into one submission.
 *
 * Runs only under `just demo send-draft-conflict` (playwright.demo.config.ts —
 * testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800 and mobile 375x812). The `--before` pass runs the same
 * spec against the base ref; it records rather than asserts, so the base's
 * different outcome still produces a recording.
 *
 * Shared setup: each project creates its own detached session whose single
 * window prints an agent-style prompt with a typed draft and then `cat`s its
 * input, so whatever the send route delivers is echoed into the pane. The
 * session is killed afterwards.
 */
import { test, expect, beat } from "./_demo";
import { resolveWindow } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession } from "../e2e/_tmux";

const PANE_DRAFT = "terminal draft awaiting review";
const DASHBOARD_MESSAGE = "dashboard message awaiting send";

/**
 * Proves: a dashboard send into a pane whose input holds an unsent draft is
 * refused with recovery guidance, leaving both the terminal draft and the
 * compose-strip message untouched.
 *
 * Steps:
 * 1. Create a session whose pane shows `❯ terminal draft awaiting review`.
 * 2. Open its window and wait for the terminal stream; on desktop unfold the
 *    compose strip if it shows only its tongue, on mobile use the bottom bar's
 *    compose box.
 * 3. Type a different message and send it (desktop Ctrl/Cmd+Enter, mobile the
 *    Send button).
 * 4. Hold on the result: the conflict toast, the untouched terminal draft and
 *    the message still in the strip (base ref: the merged submission).
 */
test("send-draft-conflict", async ({ page }, testInfo) => {
  test.setTimeout(60_000);
  const session = `demo-draft-${testInfo.project.name}-${process.pid}`;
  createSession(session, {
    windows: [
      {
        name: "agent",
        command: ["sh", "-c", `printf '❯ ${PANE_DRAFT}'; exec cat`],
      },
    ],
  });
  try {
    const win = await resolveWindow(page, TMUX_SERVER, session, "agent");
    // The status bar is desktop-only, so readiness is the terminal itself:
    // the xterm screen and its attached relay stream.
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(win.windowId)}`);
    await expect(page.locator(".xterm-screen")).toBeVisible({ timeout: 15_000 });
    await expect
      .poll(() => page.evaluate((id) => Boolean(window.__rkTerminals?.[id]), win.windowId))
      .toBe(true);
    await beat(page, 1_500);

    // Desktop shows the compose strip open or folded to its tongue; the mobile
    // bottom bar always shows its compose box with a Send button.
    const mobile = testInfo.project.name === "mobile";
    const tongue = page.getByTestId("compose-tongue");
    if (!mobile && (await tongue.isVisible())) {
      await tongue.click();
    }
    const input = page.getByRole("textbox", { name: "Compose text to send to terminal" });
    await input.click();
    await input.pressSequentially(DASHBOARD_MESSAGE, { delay: 25 });
    await beat(page, 800);

    if (mobile) {
      await page.getByRole("button", { name: "Send text" }).click();
    } else {
      await input.press("ControlOrMeta+Enter");
    }
    await beat(page, 3_500);
  } finally {
    killSession(session);
  }
});
