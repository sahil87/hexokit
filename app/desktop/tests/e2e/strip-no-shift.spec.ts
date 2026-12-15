/**
 * Desktop titlebar strip e2e: the host squares and the nameplate never move.
 * The key-hint pill's space is always reserved and digits render inside the
 * fixed 18px squares, so revealing the hints (band hover, the held chord, the
 * pill's own hover) and hovering a square change no geometry.
 *
 * Shared setup: `beforeEach` launches a FRESH shell per test over a fresh
 * `mkdtemp` XDG_CONFIG_HOME seeded with the two-host hosts.json (e2e-a
 * `127.0.0.1`, e2e-b `localhost`, both on the rig's port — cold start opens
 * exactly one window on e2e-a), so the developer's real config and any
 * running shell are untouched; `afterEach` closes the app and removes the
 * temp dir even on mid-test failure. The host page is the real SPA served by
 * the rig inside the shell, so the strip under test is the shipped one; the
 * two squares are the two seeded hosts. Layout is measured with
 * `getBoundingClientRect` on the live elements (jsdom has no layout, so this
 * lane is where the no-shift requirement is provable). The chord is Alt: the
 * rig runs on Linux, where the switch chord is Alt+digit and the pill reads
 * `Alt`. No state outside the shell's temp config home is written.
 */
import { test, expect, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { TMUX_SERVER } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, launchShell, pageByOrigin, seedHosts } from "./_shell";

/** Readiness gate budget (the frontend convention): wider on CI to absorb
 *  shared-runner latency. `_ready.ts` is NOT imported (two physical copies of
 *  Playwright in one process are refused), so the value is mirrored here. */
const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;

/** Sub-pixel layout rounding only — a real shift is at least a whole pixel. */
const EPSILON_PX = 0.01;

let app: ElectronApplication;
let configHome: string;
let page: Page;

interface Box {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** Bounding boxes of every host square (list order) and of the nameplate. */
async function strip(): Promise<{ squares: Box[]; nameplate: Box }> {
  return page.evaluate(() => {
    const box = (el: Element): Box => {
      const r = el.getBoundingClientRect();
      return { x: r.x, y: r.y, width: r.width, height: r.height };
    };
    const squares = [...document.querySelectorAll('[data-testid="shell-host-square"]')].map(box);
    const nameplate = document.querySelector('[data-testid="shell-nameplate"]');
    if (!nameplate) throw new Error("no nameplate");
    return { squares, nameplate: box(nameplate) };
  });
}

function expectSameLayout(actual: { squares: Box[]; nameplate: Box }, expected: { squares: Box[]; nameplate: Box }) {
  expect(actual.squares).toHaveLength(expected.squares.length);
  const flat = (s: { squares: Box[]; nameplate: Box }) =>
    [...s.squares, s.nameplate].flatMap((b) => [b.x, b.y, b.width, b.height]);
  const a = flat(actual);
  const e = flat(expected);
  a.forEach((v, i) => expect(Math.abs(v - e[i])).toBeLessThanOrEqual(EPSILON_PX));
}

async function digitsVisible(): Promise<boolean> {
  return page.evaluate(() => {
    const digits = [...document.querySelectorAll(".rk-strip-digit")];
    return digits.length > 0 && digits.every((d) => getComputedStyle(d).visibility === "visible");
  });
}

test.beforeEach(async () => {
  configHome = mkdtempSync(join(tmpdir(), "rk-desktop-strip-"));
  seedHosts(configHome);
  app = await launchShell(configHome);
  page = await pageByOrigin(app, hostOrigins().a, READY_TIMEOUT);
  await page.waitForLoadState("load");
  // Host squares mount in SidebarHead on sidebar-bearing routes.
  await page.goto(new URL(`/${TMUX_SERVER}`, hostOrigins().a).href);
  await expect(page.getByTestId("shell-host-square")).toHaveCount(2, { timeout: READY_TIMEOUT });
});

test.afterEach(async () => {
  await app.close();
  rmSync(configHome, { recursive: true, force: true });
});

/**
 * Proves: showing the key hints — hovering a square or holding the switch chord
 * — leaves every square and the nameplate exactly where they were at rest, while
 * the digits appear inside the squares.
 *
 * Steps:
 * 1. Wait for the two seeded host squares in `SidebarHead`; record the squares'
 *    and nameplate's bounding boxes at rest and assert the digits are hidden.
 * 2. Hover the first square; assert the boxes are unchanged.
 * 3. Park the pointer away, hold Alt; assert digits are visible and the boxes
 *    are unchanged; release Alt and assert the digits hide again.
 * 4. Move the pointer off; assert the boxes still equal the rest layout.
 */
test("square and nameplate positions are identical at rest, on hover, and with the chord held", async () => {
  const rest = await strip();
  expect(await digitsVisible()).toBe(false);

  await page.getByTestId("shell-host-square").first().hover();
  expectSameLayout(await strip(), rest);

  await page.mouse.move(400, 400);
  await page.keyboard.down("Alt");
  await expect.poll(digitsVisible).toBe(true);
  expectSameLayout(await strip(), rest);
  await page.keyboard.up("Alt");
  await expect.poll(digitsVisible).toBe(false);

  await page.mouse.move(400, 400);
  expectSameLayout(await strip(), rest);
});

/**
 * Proves: compact SidebarHead host squares are fixed 16×16 and the active host
 * renders its box-shadow ring cleanly without shifting geometry.
 *
 * Steps:
 * 1. Read each square's size, aria-current, and computed boxShadow; assert
 *    every square is 16×16, exactly one is current, and the active square
 *    paints a non-empty box-shadow ring.
 */
test("squares are fixed 16px and the active one renders a ring", async () => {
  const squares = page.getByTestId("shell-host-square");
  const sizes = await squares.evaluateAll((els) =>
    els.map((el) => {
      const r = el.getBoundingClientRect();
      return {
        w: r.width,
        h: r.height,
        current: el.getAttribute("aria-current") === "true",
        boxShadow: getComputedStyle(el).boxShadow,
      };
    }),
  );
  expect(sizes.every((s) => Math.abs(s.w - 16) <= EPSILON_PX && Math.abs(s.h - 16) <= EPSILON_PX)).toBe(true);
  const active = sizes.filter((s) => s.current);
  expect(active).toHaveLength(1);
  expect(active[0].boxShadow).not.toBe("none");
});
