/**
 * Demo: Compose Box Enter-key & append contract across desktop and mobile.
 *
 * Desktop demonstrates:
 *   1. `Shift+Enter` multi-line editing inside the compose card (with visible
 *      `Insert Alt+⏎` and `Send ⏎` keycap pills).
 *   2. `Alt+Enter` bracketed append into the terminal without sending.
 *   3. Empty `Enter` committing the staged multi-line input (`Alt+Enter` → `Enter`).
 *   4. Direct `Enter` and `Cmd/Ctrl+Enter` sends.
 *
 * Mobile demonstrates:
 *   1. `Send` button and soft-keyboard Return submitting directly.
 *   2. Touch `⏎` local-newline chip for multi-line compose.
 *
 * Runs under `just demo compose-enter` against the throwaway e2e rig on both
 * `desktop` (1280x800) and `mobile` (375x812) projects.
 */
import { test, expect, beat } from "./_demo";
import { resolveWindow } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession } from "../e2e/_tmux";

/**
 * Proves: the compose strip supports multi-line `Shift+Enter` → `Alt+Enter`
 * bracketed staging → empty `Enter` commit, direct `Enter` / `Cmd+Enter`
 * sends on desktop, and `Send` / Return + `⏎` local newline on mobile.
 *
 * Steps:
 * 1. Start a bash session with `PS1='❯ '` so bracketed paste staging and
 *    command execution are clearly visible in the terminal.
 * 2. Open the window, wait for `.xterm-screen` and the attached relay stream,
 *    and expand the compose strip if folded to its tongue.
 * 3. On desktop: compose two `echo` lines with `Shift+Enter`, stage them via
 *    `Alt+Enter` (without executing), commit with empty `Enter`, then send via
 *    plain `Enter` and `ControlOrMeta+Enter`.
 * 4. On mobile: send single-line commands via the `Send` button and Return,
 *    then compose a multi-line draft using the `⏎` local-newline chip.
 */
test("compose-enter", async ({ page }, testInfo) => {
  test.setTimeout(60_000);
  const session = `demo-compose-${testInfo.project.name}-${process.pid}`;
  createSession(session, {
    windows: [
      {
        name: "shell",
        command: ["env", "PS1=❯ ", "bash", "--norc", "--noprofile"],
      },
    ],
  });
  try {
    const win = await resolveWindow(page, TMUX_SERVER, session, "shell");
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(win.windowId)}`);
    await expect(page.locator(".xterm-screen")).toBeVisible({ timeout: 15_000 });
    await expect
      .poll(() => page.evaluate((id) => Boolean(window.__rkTerminals?.[id]), win.windowId))
      .toBe(true);
    await beat(page, 1_000);

    const mobile = testInfo.project.name === "mobile";
    const tongue = page.getByTestId("compose-tongue");
    if (await tongue.isVisible()) {
      await tongue.click();
    }
    const input = page.getByTestId("compose-strip-input");
    await input.click();

    if (mobile) {
      await input.pressSequentially('echo "hi"', { delay: 25 });
      await beat(page, 600);
      await page.getByTestId("compose-strip-send").click();
      await beat(page, 1_000);

      await input.click();
      await input.pressSequentially('echo "ok"', { delay: 25 });
      await beat(page, 600);
      await input.press("Enter");
      await beat(page, 1_000);

      await input.click();
      await input.pressSequentially("line 1", { delay: 25 });
      await page.getByTestId("compose-strip-newline").click();
      await input.pressSequentially("line 2", { delay: 25 });
      await beat(page, 1_200);
    } else {
      await input.pressSequentially('echo "staged 1"', { delay: 25 });
      await input.press("Shift+Enter");
      await input.pressSequentially('echo "staged 2"', { delay: 25 });
      await beat(page, 1_000);

      await input.press("Alt+Enter");
      await beat(page, 1_200);

      await input.press("Enter");
      await beat(page, 1_200);

      await input.pressSequentially('echo "direct enter"', { delay: 25 });
      await beat(page, 600);
      await input.press("Enter");
      await beat(page, 1_200);

      await input.pressSequentially('echo "cmd enter"', { delay: 25 });
      await beat(page, 600);
      await input.press("ControlOrMeta+Enter");
      await beat(page, 1_500);
    }
  } finally {
    killSession(session);
  }
});
