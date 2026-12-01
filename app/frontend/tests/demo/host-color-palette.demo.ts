/**
 * Demo: Settings → Appearance → Host color in the browser, recorded for PR
 * evidence. The row is a fixed hue × lightness grid (13 hues × 4 steps plus
 * None) with a real-size preview square; the recording walks one hue through
 * its four lightness steps, picks another hue, clears with None and settles on
 * a final cell. On mobile the grid scrolls inside its row without page-level
 * horizontal overflow.
 *
 * Runs only under `just demo host-color-palette` (playwright.demo.config.ts —
 * testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812). Picks write the rig's own throwaway
 * settings file through the real `instance_color` API. The `--before` pass
 * runs the base ref, whose row is nine theme-derived swatches: the spec then
 * picks blue, violet, None and teal there.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";

test.describe("host-color-palette demo", () => {
  /**
   * Proves: a reviewer can see the host color picker offer fixed hue ×
   * lightness cells — the same hue at four distinct steps — with a preview,
   * None, and contained mobile scrolling.
   *
   * Steps:
   * 1. Load `/`, open Settings → Appearance from the palette, bring the Host
   *    color row into view; `beat()`.
   * 2. On the base ref pick blue, violet, None, teal with a `beat()` each and
   *    stop.
   * 3. Pick blue light → mid-light → mid-dark → dark; `beat()` each.
   * 4. Pick violet mid-light; `beat()`. Pick None; `beat()`.
   * 5. Pick teal mid-dark; `beat()`.
   */
  test("host color grid walks a hue's lightness steps, clears and repicks", async ({ page }) => {
    await page.goto("/");
    const palette = await openPalette(page);
    await palette.fill("Settings: Appearance");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("tab", { name: "Appearance" })).toHaveAttribute("aria-selected", "true");

    const grid = page.getByTestId("host-color-grid");
    if ((await grid.count()) === 0) {
      const row = page.getByRole("radiogroup", { name: "Host color" });
      await row.scrollIntoViewIfNeeded();
      await beat(page, 1_500);
      for (const name of [/^Color blue/, /^Color violet/]) {
        await row.getByRole("radio", { name }).click();
        await beat(page);
      }
      await page.getByRole("button", { name: "No host color" }).click();
      await beat(page);
      await row.getByRole("radio", { name: /^Color teal/ }).click();
      await beat(page, 1_500);
      return;
    }

    await page.getByTestId("host-strip-preview").scrollIntoViewIfNeeded();
    await beat(page, 1_500);
    const pick = async (name: string) => {
      const cell = grid.getByRole("radio", { name, exact: true });
      await cell.scrollIntoViewIfNeeded();
      await cell.click();
      await expect(cell).toHaveAttribute("aria-checked", "true");
      await beat(page);
    };
    for (const step of ["light", "mid-light", "mid-dark", "dark"]) await pick(`blue, ${step}`);
    await pick("violet, mid-light");
    await pick("None");
    await pick("teal, mid-dark");
    await beat(page, 500);
  });
});
