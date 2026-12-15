/** Record the browser Settings overlay on the desktop and mobile throwaway rigs. */
import type { SettingsEntry } from "../../src/api/client";
import { test, expect, beat } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

test("browser scope strip and margin marks", async ({ page }) => {
  await page.route("**/api/health", (route) => route.fulfill({
    json: { status: "ok", hostname: "ws-02", instanceName: "ws-02", os: "linux" },
  }));
  await page.route("**/api/settings", async (route) => {
    const response = await route.fetch();
    const payload: { settings: SettingsEntry[] } = await response.json();
    await route.fulfill({
      response,
      json: { ...payload, settings: payload.settings.map((entry) =>
        entry.key === "instance_color" ? { ...entry, value: "purple-3" } : entry) },
    });
  });
  await page.goto("/?settings=general");

  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings.getByRole("switch", { name: "Auto-name tabs" })).toBeVisible();
  const strip = settings.getByRole("group", { name: "Where settings are stored" });
  await expect(strip).toHaveCount(BEFORE ? 0 : 1);
  await beat(page, 1_400);

  const local = strip.getByRole("button", { name: "This browser" });
  if (!BEFORE) {
    await local.click();
    await expect(local).toHaveAttribute("aria-pressed", "true");
    await expect(settings.getByRole("switch", { name: "Auto-name tabs" }).locator("..").locator("..")).toHaveCSS("opacity", "0.28");
    await beat(page, 1_200);
  }
  await settings.getByRole("tab", { name: "Appearance" }).click();
  const font = settings.getByRole("button", { name: "Increase terminal font" });
  await expect(font).toBeVisible();
  await font.scrollIntoViewIfNeeded();
  await beat(page, 1_300);
  if (!BEFORE) {
    await local.click();
    await expect(local).toHaveAttribute("aria-pressed", "false");
    await beat(page, 1_200);
  }

  await settings.getByRole("tab", { name: "All settings" }).click();
  await settings.getByRole("searchbox", { name: "Search settings" }).fill("sidebar width");
  await expect(settings.getByRole("region", { name: "Kept elsewhere" })).toHaveCount(BEFORE ? 0 : 1);
  await beat(page, 1_400);
});
