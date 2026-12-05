/** Record Settings in the real Electron host view on the private demo display. */
import { clickViewZoom, hostOrigins, pageByOrigin, viewZoomLevel } from "../e2e/_shell";
import { beat, expect, READY_TIMEOUT, test as base } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

const test = base.extend({
  app: async ({ app }, use) => {
    const page = await pageByOrigin(app, hostOrigins().a, READY_TIMEOUT);
    await page.route("**/api/health", (route) => route.fulfill({
      json: { status: "ok", hostname: "ws-02", instanceName: "ws-02", os: "linux" },
    }));
    await page.reload();
    await expect(page.getByTestId("shell-titlebar-strip")).toContainText("ws-02", { timeout: READY_TIMEOUT });
    await use(app);
  },
});

test("desktop scope labels and live View menu zoom", async ({ app, hostPage: page }) => {
  await page.getByRole("button", { name: "Open settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  const strip = settings.getByRole("group", { name: "Where settings are stored" });
  await expect(strip).toHaveCount(BEFORE ? 0 : 1);
  if (!BEFORE) {
    await expect(strip.getByRole("button", { name: /HexoKit Desktop/ })).toBeVisible();
    await expect(settings.getByText("OS notifications for ws-02")).toBeVisible();
  }
  await beat(page, 1_400);

  const local = strip.getByRole("button", { name: "Only here" });
  if (!BEFORE) {
    await local.click();
    await expect(local).toHaveAttribute("aria-pressed", "true");
    await beat(page, 1_200);
  }
  await settings.getByRole("tab", { name: "Appearance" }).click();
  await expect(settings.getByRole("group", { name: "Host strip effect" })).toBeVisible();
  await settings.getByRole("button", { name: "Increase terminal font" }).scrollIntoViewIfNeeded();
  await beat(page, 1_300);
  if (!BEFORE) await local.click();

  // The Zoom group's App zoom row follows the View menu's zoom live; the base
  // lists the level read-only under All settings, so the pair shows the same
  // View-menu action repainting each.
  if (BEFORE) {
    await settings.getByRole("tab", { name: "All settings" }).click();
    await settings.getByRole("searchbox", { name: "Search settings" }).fill("Overall zoom");
  }
  const zoom = settings.getByRole("region", { name: BEFORE ? "Kept elsewhere" : "Zoom" });
  if (!BEFORE) await expect(zoom).toContainText("100%");
  await beat(page, 1_000);
  await clickViewZoom(app, "Zoom In");
  await expect.poll(() => viewZoomLevel(app, page)).toBeCloseTo(0.5);
  if (!BEFORE) await expect(zoom).toContainText("110%");
  await beat(page, 1_800);
});
