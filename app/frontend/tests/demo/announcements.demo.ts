/**
 * Before and after use the same mocked slot, release list, post frame and
 * POST responses on the isolated rig. The demo projects select desktop and
 * phone viewports. The before pass holds the unchanged Host page.
 */
import { beat, expect, test } from "./_demo";
import { mockAnnouncements, newestTitle, olderTitle } from "../e2e/_announcements";

test("announcement preview and reader on desktop and phone", async ({ page }, info) => {
  await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  if (process.env.DEMO_VARIANT === "before") {
    await expect(page.getByRole("button", { name: "More controls" })).toBeVisible();
    await expect(preview).toHaveCount(0);
    await beat(page, 2500);
    return;
  }

  await expect(preview).toHaveAttribute("data-announcement-preview", info.project.name === "mobile" ? "ticker" : "card");
  await beat(page, 1600);
  await preview.getByRole("button", { name: "Read" }).click();
  const reader = page.getByRole("dialog", { name: "What's new" });
  await expect(reader.frameLocator("iframe").getByRole("heading", { name: newestTitle })).toBeVisible();
  await beat(page);
  await reader.getByRole("button", { name: "Older announcement" }).click();
  await expect(reader.frameLocator("iframe").getByRole("heading", { name: olderTitle })).toBeVisible();
  await beat(page);
  await reader.getByRole("button", { name: "Close announcement" }).click();
  await expect(preview).toBeHidden();
  await beat(page);
});
