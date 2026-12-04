/**
 * The demo rig serves the base and changed builds on separate passes. Each
 * project opens an isolated real 200×50 tmux window with a pane header and
 * output anchored at the bottom. The viewport comes from the desktop/mobile
 * demo projects. The fixture seeds the same terminal font in every run, and
 * afterAll kills the session. Both builds use their real API and relay.
 */
import { beat, expect, test } from "./_demo";
import {
  createPinnedFitWindow,
  FIT_BUTTON_LABEL,
  FIT_PANE_HEADER,
  openPinnedFitWindow,
  visibleTerminalText,
} from "../e2e/_pinned-window-fit";
import { READY_TIMEOUT } from "../e2e/_ready";
import { killSession } from "../e2e/_tmux";

const SESSION = "demo-pinned-window-fit";

test.afterAll(() => killSession(SESSION));

/**
 * Proves: the pinned pane opens with a clipped header on both builds. The
 * changed build offers Fit and shows the header after the action.
 *
 * Steps:
 * 1. Open the pinned tab and pause on the clipped terminal.
 * 2. On the base build, show the tab with the header clipped.
 * 3. On the changed build, click or tap Fit and pause on the restored pane header.
 */
test("release a terminal window size pin", async ({ page }, info) => {
  const windowId = createPinnedFitWindow(SESSION);
  await openPinnedFitWindow(page, windowId);
  expect(await visibleTerminalText(page, windowId)).not.toContain(FIT_PANE_HEADER);
  await beat(page, 2_000);

  const fit = page.getByRole("button", { name: FIT_BUTTON_LABEL });
  if (process.env.DEMO_VARIANT === "before") {
    await expect(fit).toHaveCount(0);
    return;
  }

  if (info.project.name === "mobile") await fit.tap();
  else await fit.click();
  await expect(fit).toHaveCount(0, { timeout: READY_TIMEOUT });
  await expect.poll(() => visibleTerminalText(page, windowId), { timeout: READY_TIMEOUT }).toContain(FIT_PANE_HEADER);
  await beat(page, 2_000);
});
