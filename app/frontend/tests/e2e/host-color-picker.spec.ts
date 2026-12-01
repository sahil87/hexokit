import { expect, test, type Page } from "@playwright/test";
import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { gotoServerReady, openPalette } from "./_ready";
import { SETTINGS_PATH } from "./_settings";
import { TMUX_SERVER } from "./_tmux";

/**
 * Shared setup: each run uses the live throwaway server and snapshots the
 * settings file before exercising the real instance_color API. The snapshot is
 * restored verbatim after the test (or residue is removed when none existed),
 * protecting both the harness's temporary config and an interactive just-pw
 * rig. The test starts at desktop size and resizes the same page to 375×812 to
 * verify the responsive grid without creating host-global state. The clash
 * test alone injects a minimal desktop-shell bridge (`window.runkitShell` with
 * a `servers` group) through an init script so the picker sees other connected
 * hosts; its `accent` reports are no-ops and nothing outside the page changes.
 */
let snapshot: Buffer | undefined;
let existed = false;

async function openAppearance(page: Page) {
  const input = await openPalette(page);
  await input.fill("Settings: Appearance");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
}

async function storedColor(page: Page): Promise<unknown> {
  const response = await page.request.get("/api/settings");
  const body = (await response.json()) as { settings: { key: string; value: unknown }[] };
  return body.settings.find((entry) => entry.key === "instance_color")?.value ?? null;
}

test.beforeAll(() => {
  try {
    snapshot = readFileSync(SETTINGS_PATH);
    existed = true;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "ENOENT") throw error;
  }
});

test.afterAll(() => {
  try {
    if (existed && snapshot !== undefined) writeFileSync(SETTINGS_PATH, snapshot);
    else rmSync(SETTINGS_PATH, { force: true });
  } catch {
    // Restoration never masks the test result.
  }
});

/**
 * Proves: the Host color settings row exposes the complete fixed palette with
 * keyboard selection, a real-size preview, and durable canonical values; None
 * clears the value, and the 375px layout keeps overflow inside the picker.
 *
 * Steps:
 * 1. Open Settings → Appearance on the ready server and count 52 cells + None.
 * 2. Select blue mid-light, verify blue-2 persists and the preview uses its hex.
 * 3. Arrow down one step and press Enter; verify blue-3 persists.
 * 4. Select None and verify the setting clears.
 * 5. Resize to 375×812, scroll to rose light, select it, and verify rose-1.
 * 6. Assert neither the document nor body overflows the mobile viewport.
 */
test("fixed host palette selects by pointer and keyboard, clears, and fits mobile", async ({ page }) => {
  await gotoServerReady(page, TMUX_SERVER);
  await openAppearance(page);

  const grid = page.getByTestId("host-color-grid");
  await expect(grid.getByRole("radio")).toHaveCount(53);
  await grid.getByRole("radio", { name: "blue, mid-light" }).click();
  await expect.poll(() => storedColor(page)).toBe("blue-2");
  await expect(page.getByTestId("host-strip-preview").locator("span").first()).toHaveCSS(
    "background-color",
    "rgb(97, 176, 254)",
  );

  await grid.getByRole("radio", { name: "blue, mid-light" }).focus();
  await page.keyboard.press("ArrowDown");
  await expect(grid.getByRole("radio", { name: "blue, mid-dark" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect.poll(() => storedColor(page)).toBe("blue-3");

  await grid.getByRole("radio", { name: "None" }).click();
  await expect.poll(() => storedColor(page)).toBeNull();

  await page.setViewportSize({ width: 375, height: 812 });
  const rose = grid.getByRole("radio", { name: "rose, light" });
  await rose.scrollIntoViewIfNeeded();
  await rose.click();
  await expect.poll(() => storedColor(page)).toBe("rose-1");
  const overflow = await page.evaluate(() => ({
    document: document.documentElement.scrollWidth - window.innerWidth,
    body: document.body.scrollWidth - window.innerWidth,
  }));
  expect(overflow.document).toBeLessThanOrEqual(0);
  expect(overflow.body).toBeLessThanOrEqual(0);
});

/**
 * Proves: inside the desktop shell, a cell another connected host already uses
 * shows that host's strip number, picking that exact cell warns about the
 * clash, and a different lightness step of the same hue does not; a host whose
 * cached color is short-form hex never marks an unrelated cell as used.
 *
 * Steps:
 * 1. Inject a shell bridge listing this host, "lab" (blue mid-light) at strip
 *    position 2, and "edge" (cached as short hex #fff) at position 3.
 * 2. Open Settings → Appearance; blue mid-light is announced as used by lab
 *    and shows the number 2; red light is not marked used.
 * 3. Select blue mid-light: blue-2 persists and the clash notice names lab.
 * 4. Select blue mid-dark: blue-3 persists and the clash notice disappears.
 */
test("used cells show other hosts' numbers and only an exact cell clashes", async ({ page }) => {
  await page.addInitScript(() => {
    window.runkitShell = {
      version: "1",
      platform: "linux",
      servers: {
        list: async () => ({
          ok: true,
          servers: [
            { id: "self", name: "this", url: location.origin, active: true, current: true },
            { id: "lab", name: "lab", url: "http://lab.invalid", active: false, accentColor: "#61b0fe" },
            { id: "edge", name: "edge", url: "http://edge.invalid", active: false, accentColor: "#fff" },
          ],
        }),
        switch: async () => ({ ok: true }),
      },
      accent: { set: async () => ({ ok: true }) },
    };
  });
  await gotoServerReady(page, TMUX_SERVER);
  await openAppearance(page);

  const grid = page.getByTestId("host-color-grid");
  const used = grid.getByRole("radio", { name: "blue, mid-light, used by lab" });
  await expect(used).toHaveText("2");
  await expect(grid.getByRole("radio", { name: "red, light" })).toHaveText("");

  await used.click();
  await expect.poll(() => storedColor(page)).toBe("blue-2");
  await expect(page.getByRole("status").filter({ hasText: "Same color as lab." })).toBeVisible();

  await grid.getByRole("radio", { name: "blue, mid-dark" }).click();
  await expect.poll(() => storedColor(page)).toBe("blue-3");
  await expect(page.getByText(/Same color as/)).toHaveCount(0);
});
