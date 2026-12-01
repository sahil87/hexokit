/**
 * Demo: fixed host colors in the desktop titlebar strip, recorded for PR
 * evidence. The strip holds the host under test plus six seeded hosts whose
 * cached colors form two "types" (three blue build hosts at lightness steps
 * 1–3, two violet GPU hosts, one teal database host). Settings → Appearance
 * shows the hue × lightness grid with the other hosts' strip numbers on the
 * cells they use; picking an exact used cell raises the clash advisory, and
 * picking the remaining blue step joins the build family without a clash.
 *
 * Runs only under `just demo host-color-palette` (app/desktop's
 * playwright.demo.config.ts — testDir ./tests/demo), against the throwaway e2e
 * rig; the `_demo.ts` fixture supplies the seeded config home, the launched
 * shell, the host page and the display recording. The seeded extra hosts are
 * never opened — their squares paint from the shell's cached `accentColor`.
 * The `--before` pass runs the base ref, whose Host color row is a single row
 * of nine theme-derived swatches: the spec then picks blue there (a hue-only
 * clash with every blue host) and closes.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";

const SEEDED = [
  { id: "build-1", name: "build 1", hex: "#92ddfe" },
  { id: "build-2", name: "build 2", hex: "#61b0fe" },
  { id: "build-3", name: "build 3", hex: "#1289e7" },
  { id: "gpu-1", name: "gpu 1", hex: "#98a2fd" },
  { id: "gpu-2", name: "gpu 2", hex: "#5152c1" },
  { id: "db-1", name: "db 1", hex: "#0e9b8f" },
];

// A multi-element array value must be wrapped as `[value, options]`:
// Playwright reads any array whose second element is an object as that tuple.
test.use({
  extraHosts: [
    SEEDED.map(({ id, name, hex }) => ({ id, name, url: `http://${id}.invalid`, accentColor: hex })),
    { scope: "test" },
  ],
});

test.describe("host color palette demo", () => {
  /**
   * Proves: in the Electron shell a host picks from fixed hue × lightness
   * cells, sees which cells other hosts use by their strip numbers, is warned
   * only on an exact-cell clash, and its square joins a same-hue family at a
   * different lightness step.
   *
   * Steps:
   * 1. Wait for the eight squares; `beat()`; hold Alt to show the digits.
   * 2. Open Settings → Appearance and bring the Host color row into view;
   *    `beat()`. On the base ref pick blue, `beat()`, close and stop.
   * 3. Pick blue mid-light (used by build 2, number 4): the clash advisory
   *    names it; `beat()`.
   * 4. Pick blue dark: no advisory; `beat()`.
   * 5. Close the dialog; `beat()`; hold Alt to show the blue family 1–4.
   */
  test("hue × lightness cells, used-cell numbers and exact-cell clash", async ({ hostPage }) => {
    const squares = hostPage.getByTestId("shell-host-square");
    await expect(squares).toHaveCount(2 + SEEDED.length, { timeout: READY_TIMEOUT });
    await beat(hostPage, 1_500);
    await hostPage.keyboard.down("Alt");
    await beat(hostPage, 1_500);
    await hostPage.keyboard.up("Alt");

    await hostPage.getByRole("button", { name: "Open settings" }).click();
    await hostPage.getByRole("tab", { name: "Appearance" }).click();
    const grid = hostPage.getByTestId("host-color-grid");
    if ((await grid.count()) === 0) {
      // Base ref: nine theme-derived swatches, hue-only usage.
      const blue = hostPage.getByRole("radio", { name: /^Color blue/ });
      await blue.scrollIntoViewIfNeeded();
      await beat(hostPage, 1_500);
      await blue.click();
      await pace(hostPage);
      await beat(hostPage, 2_000);
      await hostPage.keyboard.press("Escape");
      await beat(hostPage, 1_500);
      return;
    }
    await grid.scrollIntoViewIfNeeded();
    await beat(hostPage, 2_000);

    await grid.getByRole("radio", { name: "blue, mid-light, used by build 2" }).click();
    await expect(hostPage.getByText("Same color as build 2.", { exact: false })).toBeVisible();
    await beat(hostPage, 2_000);

    await grid.getByRole("radio", { name: "blue, dark" }).click();
    await expect(hostPage.getByText(/Same color as/)).toHaveCount(0);
    await beat(hostPage, 2_000);

    await hostPage.keyboard.press("Escape");
    await beat(hostPage, 1_500);
    await hostPage.keyboard.down("Alt");
    await beat(hostPage, 2_000);
    await hostPage.keyboard.up("Alt");
    await beat(hostPage);
  });
});
