/**
 * Demo: the desktop titlebar strip's host squares, nameplate and lit band,
 * recorded for PR evidence. Shows the squares (one per seeded host) with the
 * active host's ring and the nameplate naming it, the hover preview of the
 * other host, the Alt key-hint pill and digits appearing without anything
 * moving, a click switching hosts with the light moving to the new square, a
 * drag reordering the squares (digits renumbering live), and Settings →
 * Appearance giving the host a color and then stepping the strip through its
 * lit effects (including Harlequin and Rays), each shown across the full
 * 1280px band with the dialog closed; then stepping the five arrival motions
 * with a host switch each (the arrival plays on the newly shown view, so the
 * driven page flips host every switch), and toggling the Glint highlight off
 * and back on.
 *
 * Runs only under `just demo shell-strip-host-squares` (app/desktop's
 * playwright.demo.config.ts — testDir ./tests/demo), against the throwaway e2e
 * rig; the `_demo.ts` fixture supplies the seeded config home, the launched
 * shell, the host page and the display recording. The `--before` pass runs the
 * base ref, where the strip lacks the new effect cards, motion chips and Glint
 * checkbox: those steps degrade to the host switch alone (each optional
 * control is picked only when present). The macOS-only parts (⌥⌘ pill,
 * traffic-light inset) are not recordable on this Linux display.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import { hostOrigins, pageByOrigin } from "../e2e/_shell";

test.describe("shell strip host squares demo", () => {
  /**
   * Proves: in the Electron shell the strip shows one square per host with the
   * active host named in the nameplate, the squares reveal their digits under
   * the Alt chord without shifting, a click switches hosts, a drag reorders the
   * squares, and the strip effect, arrival motion and Glint highlight can all
   * be changed from Settings — each motion's arrival (and the glint crossing,
   * or its absence when toggled off) plays on the following host switch.
   *
   * Steps:
   * 1. Wait for the seeded host page; `beat()`. On the base ref (no squares)
   *    show the centred label and stop.
   * 2. Hover the second square to preview its host in the nameplate; `beat()`.
   * 3. Hold Alt to reveal the digits; `beat()`; release.
   * 4. Drag the second square left of the first; `beat()`.
   * 5. Open Settings with the top bar's settings button and pick a blue Host
   *    color under Appearance (the seeded hosts have none, and a host with no
   *    color gets no light); close the dialog; `beat()` on the default Glow.
   * 6. For each other lit effect (Halftone, Hex mesh, Scanlines, Edge light,
   *    Harlequin, Rays, then back to Glow): open Settings, pick the effect
   *    under Appearance → This app (skipped when the base ref lacks the card),
   *    close the dialog so the whole band is unobscured; `beat()`.
   * 7. For each motion chip (Cut, Fade, Slide, Flash, Wipe — skipped when
   *    absent on the base ref): pick it, close the dialog, switch hosts so the
   *    arrival plays on the newly shown view; `beat()`. The driven page flips
   *    to the switched host each time.
   * 8. Toggle the Glint highlight checkbox off (skipped when absent on the
   *    base ref), switch hosts — the arrival is bare; toggle it back on,
   *    switch again — one highlight crosses the band; `beat()` each.
   */
  test("squares, hover preview, key hints, reorder, effect, motions, glint and switch", async ({ app, hostPage }) => {
    // The motion/glint steps each end in a host switch, and only the newly
    // shown view plays the arrival — the spec runs long by design.
    test.setTimeout(240_000);
    const squares = hostPage.getByTestId("shell-host-square");
    if ((await squares.count()) === 0) {
      // Base ref: the strip is the centred label.
      await expect(hostPage.getByTestId("shell-titlebar-strip")).toBeVisible();
      await beat(hostPage);
      return;
    }
    await expect(squares).toHaveCount(2, { timeout: READY_TIMEOUT });
    await expect(hostPage.getByTestId("shell-nameplate-name")).toHaveText("e2e A");
    await beat(hostPage);

    await squares.nth(1).hover();
    await expect(hostPage.getByTestId("shell-nameplate-name")).toContainText("e2e B");
    await beat(hostPage);
    await hostPage.mouse.move(500, 300);

    await hostPage.keyboard.down("Alt");
    await beat(hostPage);
    await hostPage.keyboard.up("Alt");

    const second = await squares.nth(1).boundingBox();
    const first = await squares.nth(0).boundingBox();
    if (second && first) {
      await hostPage.mouse.move(second.x + 9, second.y + 9);
      await hostPage.mouse.down();
      await hostPage.mouse.move(first.x - 2, first.y + 9, { steps: 12 });
      await pace(hostPage);
      await hostPage.mouse.up();
    }
    await beat(hostPage);

    // The view the shell currently shows; a host switch flips it (the hidden
    // view's page never receives the clicks).
    let page = hostPage;
    const openAppearance = async () => {
      // The rig's renderer occasionally stalls the click-stability check on
      // this button after a long dialog sequence; one paced retry keeps the
      // recording going.
      const settings = page.getByRole("button", { name: "Open settings" });
      try {
        await settings.click({ timeout: 15_000 });
      } catch {
        await pace(page);
        await settings.click({ timeout: 15_000 });
      }
      await page.getByRole("tab", { name: "Appearance" }).click();
    };
    await openAppearance();
    await page.getByRole("radio", { name: "blue, mid-light" }).click();
    await pace(page);
    await page.keyboard.press("Escape");
    await beat(page, 1_800);

    for (const effect of ["Halftone", "Hex mesh", "Scanlines", "Edge light", "Harlequin", "Rays", "Glow"]) {
      await openAppearance();
      const card = page.getByRole("button", { name: effect, exact: true });
      if (await card.count()) {
        await card.click();
        await pace(page);
      }
      await page.keyboard.press("Escape");
      await beat(page, 1_800);
    }

    // Switch to the other host so each chosen arrival plays on the band; the
    // driven page becomes the newly shown view (tracked by origin — a page
    // handle re-acquired after a switch is never the same object).
    const origins = hostOrigins();
    let showing = origins.a;
    const switchHost = async () => {
      await page.locator('[data-testid="shell-host-square"]:not([aria-current="true"])').click();
      showing = showing === origins.a ? origins.b : origins.a;
      page = await pageByOrigin(app, showing, READY_TIMEOUT);
      await beat(page, 1_800);
    };

    for (const motion of ["Cut", "Fade", "Slide", "Flash", "Wipe"]) {
      await openAppearance();
      const chip = page.getByRole("button", { name: motion, exact: true });
      if (await chip.count()) {
        await chip.click();
        await pace(page);
      }
      await page.keyboard.press("Escape");
      await switchHost();
    }

    const glint = () => page.getByLabel("Glint highlight", { exact: true });
    if (await glint().count()) {
      await openAppearance();
      await glint().uncheck();
      await pace(page);
      await page.keyboard.press("Escape");
      await switchHost(); // bare arrival: no highlight crosses

      await openAppearance();
      await glint().check();
      await pace(page);
      await page.keyboard.press("Escape");
      await switchHost(); // one highlight crosses the band
    } else {
      await switchHost();
    }
  });
});
