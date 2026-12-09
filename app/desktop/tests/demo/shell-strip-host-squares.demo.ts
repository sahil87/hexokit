/**
 * Demo: the desktop titlebar strip's host squares, nameplate and lit band,
 * recorded for PR evidence. Shows the squares (one per seeded host) with the
 * active host's ring and the nameplate naming it, the hover preview of the
 * other host, the Alt key-hint pill and digits appearing without anything
 * moving, a click switching hosts with the light moving to the new square, a
 * drag reordering the squares (digits renumbering live), Settings → Appearance
 * giving BOTH hosts a color (a host with no color gets no light, so every
 * later arrival is only visible on a colored host), and then:
 *
 * - the seeded pre-glint `sweep` preference producing its arrival (slide plus
 *   one crossing highlight) on a host switch that precedes every motion and
 *   glint write — the same seeded store on both lanes, so the Before and After
 *   recordings show the identical legacy arrival;
 * - stepping the strip through its lit effects (including Harlequin and Rays),
 *   each across the full 1280px band with the dialog closed;
 * - stepping the five arrival motions with a host switch each (the arrival
 *   plays on the newly shown view, so the driven page flips host every
 *   switch);
 * - toggling the Glint highlight off and back on, recording an arrival after
 *   each toggle (bare, then one highlight crossing).
 *
 * Runs only under `just demo shell-strip-host-squares` (app/desktop's
 * playwright.demo.config.ts — testDir ./tests/demo), against the throwaway e2e
 * rig; the `_demo.ts` fixture supplies the seeded config home and prefs, the
 * launched shell, the host page and the display recording. The `--before` pass
 * runs the base ref, where the strip lacks the new effect cards, motion chips
 * and Glint checkbox: the effect/motion steps degrade to the host switch alone
 * (each optional control is picked only when present), and the Glint block
 * requires the checkbox on the After lane only. The macOS-only parts (⌥⌘ pill,
 * traffic-light inset) are not recordable on this Linux display.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import { hostOrigins, pageByOrigin } from "../e2e/_shell";

const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("shell strip host squares demo", () => {
  // A pre-glint store: motion `sweep` with no glint key. The base shell renders
  // it directly; the new shell resolves it as slide + glint on (the identical
  // arrival), and normalizes it only on the first motion/glint write.
  test.use({ seedPrefs: { version: 1, strip: { effect: "glow", motion: "sweep" } } });

  /**
   * Proves: in the Electron shell the strip shows one square per host with the
   * active host named in the nameplate, the squares reveal their digits under
   * the Alt chord without shifting, a click switches hosts, a drag reorders the
   * squares; a stored legacy `sweep` preference renders the same arrival on
   * both builds; and the strip effect, arrival motion and Glint highlight can
   * all be changed from Settings — each motion's arrival (and the glint
   * crossing, or its absence when toggled off) plays on the following host
   * switch.
   *
   * Steps:
   * 1. Wait for the seeded host page; `beat()`. On the base ref (no squares)
   *    show the centred label and stop.
   * 2. Hover the second square to preview its host in the nameplate; `beat()`.
   * 3. Hold Alt to reveal the digits; `beat()`; release.
   * 4. Drag the second square left of the first; `beat()`.
   * 5. Give host A a blue Host color under Appearance; close; `beat()`.
   * 6. Switch to host B and give it the same color (so every later arrival is
   *    lit), then switch back to A; `beat()` — this arrival is the seeded
   *    legacy `sweep`: slide from B's square plus one crossing highlight, on
   *    both builds.
   * 7. For each other lit effect (Halftone, Hex mesh, Scanlines, Edge light,
   *    Harlequin, Rays, then back to Glow): open Settings, pick the effect
   *    under Appearance → This app (skipped when the base ref lacks the card),
   *    close the dialog so the whole band is unobscured; `beat()`.
   * 8. For each motion chip (Cut, Fade, Slide, Flash, Wipe — skipped when
   *    absent on the base ref): pick it, close the dialog, switch hosts so the
   *    arrival plays on the newly shown view; `beat()`. The driven page flips
   *    to the switched host each time.
   * 9. Open Appearance; on the After lane require the Glint highlight
   *    checkbox, uncheck it, close, switch hosts — the arrival is bare; open,
   *    check it again, close, switch — one highlight crosses the band;
   *    `beat()` each. The base ref shows a plain switch.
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
    const origins = hostOrigins();
    let page = hostPage;
    let showing = origins.a;
    const switchHost = async () => {
      await page.locator('[data-testid="shell-host-square"]:not([aria-current="true"])').click();
      showing = showing === origins.a ? origins.b : origins.a;
      page = await pageByOrigin(app, showing, READY_TIMEOUT);
      await beat(page, 1_800);
    };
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
    const pickBlue = async () => {
      await openAppearance();
      await page.getByRole("radio", { name: "blue, mid-light" }).click();
      await pace(page);
      await page.keyboard.press("Escape");
      await beat(page, 1_800);
    };

    // Host colors are per host, and an uncolored host draws no light — color
    // both before any arrival the recording needs to show.
    await pickBlue();
    await switchHost();
    await pickBlue();
    await switchHost(); // the seeded legacy sweep arrival, landing lit on A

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

    await openAppearance();
    if (BEFORE) {
      await page.keyboard.press("Escape");
      await switchHost();
    } else {
      const glint = page.getByLabel("Glint highlight", { exact: true });
      await expect(glint).toBeVisible();
      await glint.uncheck();
      await pace(page);
      await page.keyboard.press("Escape");
      await switchHost(); // bare arrival: no highlight crosses

      await openAppearance();
      await page.getByLabel("Glint highlight", { exact: true }).check();
      await pace(page);
      await page.keyboard.press("Escape");
      await switchHost(); // one highlight crosses the band
    }
  });
});
