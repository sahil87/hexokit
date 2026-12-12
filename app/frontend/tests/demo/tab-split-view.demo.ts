/**
 * Demo: Tab Split View — full-canvas interior drag-to-split (fixing the dead
 * center zone), VS Code Alt+click toggle, Chrome-style multi-select Split chip
 * (4-tab 2×2 grid), Option 4A sidebar cues, and Layout: Unsplit all.
 *
 * Desktop only because multi-tile SurfaceLayout and sidebar split gestures are
 * fine-pointer desktop workflows (mobile renders single-tile slot-A).
 */
import { test, expect, beat, desktopOnly } from "./_demo";
import { openPalette, resolveWindow, READY_TIMEOUT } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession, windowOption } from "../e2e/_tmux";

const DEMO_SESSION = "demo-tab-split-view";
const WINDOWS = ["host", "telemetry", "launcher", "core"];

function rowKey(windowId: string): string {
  return `${TMUX_SERVER}:${windowId}`;
}

test.describe("tab-split-view demo", () => {
  test.beforeAll(() => {
    createSession(DEMO_SESSION, { windows: WINDOWS });
  });

  test.afterAll(() => {
    killSession(DEMO_SESSION);
  });

  test("full-canvas drag, Alt+click toggle, 4-tab 2x2 grid split, and Unsplit all", async ({ page }, info) => {
    desktopOnly(info);
    await page.goto("/");
    const ids: Record<string, string> = {};
    for (const name of WINDOWS) {
      ids[name] = (await resolveWindow(page, TMUX_SERVER, DEMO_SESSION, name)).windowId;
    }
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(ids.host)}`);
    await expect(page.locator("[aria-label='Connected']")).toBeVisible({ timeout: READY_TIMEOUT });
    const row = (id: string) => page.locator(`[data-row-key="${rowKey(id)}"]`);
    await expect(row(ids.telemetry)).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 900);

    // 1. Drag `telemetry` straight into the interior of the terminal (outside
    //    the old 110px edge band — rejected as "No change" on base, splits on PR).
    const ttyBox = await page.getByTestId("surface-tile-tty").boundingBox();
    const rowBox = await row(ids.telemetry).boundingBox();
    expect(ttyBox).not.toBeNull();
    expect(rowBox).not.toBeNull();
    const dropX = ttyBox!.x + ttyBox!.width * 0.62;
    const dropY = ttyBox!.y + ttyBox!.height * 0.5;
    await page.mouse.move(rowBox!.x + rowBox!.width / 2, rowBox!.y + rowBox!.height / 2);
    await page.mouse.down();
    await page.mouse.move(dropX - 40, dropY, { steps: 8 });
    await page.mouse.move(dropX, dropY, { steps: 8 });
    await beat(page, 900);
    await page.mouse.up();
    await beat(page, 1_200);

    // 2. If the drag succeeded (PR build), showcase Alt+click unsplit,
    //    Chrome-style multi-select Split (4-tab 2x2 grid), and Unsplit all.
    if (windowOption(ids.host, "@rk_win_layout") === `h(tty,${ids.telemetry}/tty)`) {
      await row(ids.telemetry).locator("button").first().click({ modifiers: ["Alt"] });
      await expect.poll(() => windowOption(ids.host, "@rk_win_layout")).toBe("tty");
      await beat(page, 800);

      for (const name of ["telemetry", "launcher", "core"]) {
        await row(ids[name]).locator("button").first().click({ modifiers: ["ControlOrMeta"] });
        await beat(page, 350);
      }
      await beat(page, 700);
      await page.getByTestId("selection-split-btn").click();
      await expect
        .poll(() => windowOption(ids.host, "@rk_win_layout"))
        .toBe(`v(h(tty,${ids.telemetry}/tty),h(${ids.launcher}/tty,${ids.core}/tty))`);
      await beat(page, 1_800);

      const pal = await openPalette(page);
      await pal.fill("Layout: Unsplit all");
      await beat(page, 600);
      await page.getByRole("option", { name: /Layout: Unsplit all/ }).click();
      await expect.poll(() => windowOption(ids.host, "@rk_win_layout")).toBe("tty");
      await beat(page, 1_000);
    }
  });
});
