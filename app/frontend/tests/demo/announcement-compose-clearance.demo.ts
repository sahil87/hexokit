/**
 * Before and after open the same terminal window with the compose strip on and
 * the same mocked 3.27 slot, release list and post frame. The real state
 * socket passes through with only its announcements slot replaced, so the
 * terminal is live. The pane runs bash with a neutral prompt. The corner card
 * is desktop-only (phones get the ticker), so this demo runs with
 * --desktop-only.
 */
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { beat, expect, test } from "./_demo";
import { liveStateSocketWithSlot, mockAnnouncements, newestTitle } from "../e2e/_announcements";
import { resolveWindow, seedComposeStrip } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession } from "../e2e/_tmux";

const session = `demo-announce-compose-${Date.now()}`;

test.beforeAll(() => {
  const rc = join(mkdtempSync(join(tmpdir(), "rk-demo-")), "bashrc");
  writeFileSync(rc, "PS1='$ '\n");
  createSession(session, { windows: [{ name: "agent", command: ["bash", "--rcfile", rc, "-i"] }] });
});
test.afterAll(() => killSession(session));

test("the What's-new card sits above the compose strip", async ({ page }) => {
  await seedComposeStrip(page, true);
  await mockAnnouncements(page, { injectSlot: liveStateSocketWithSlot(page) });
  const { windowId } = await resolveWindow(page, TMUX_SERVER, session);
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`, { waitUntil: "domcontentloaded" });
  await expect(page.locator(".xterm-screen")).toBeVisible({ timeout: 15_000 });
  const input = page.getByTestId("compose-strip-input");
  await expect(input).toBeVisible();
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toContainText(newestTitle);
  await beat(page, 2000);

  await input.click();
  for (const line of ["fix the failing check", "then push"]) {
    await input.pressSequentially(line, { delay: 40 });
    await input.press("Shift+Enter");
  }
  await beat(page, 2000);
});
