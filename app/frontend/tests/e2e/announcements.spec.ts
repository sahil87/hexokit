/**
 * Announcement workflows run on the isolated rig's Host page. Each case
 * installs a mock state socket, POST handlers and route stubs for every release
 * site request before navigation. The mobile case sets a 375 × 812 viewport.
 * Each test gets a new browser context and no host-global settings are changed.
 */
import { expect, test } from "@playwright/test";
import { mockAnnouncements, newestTitle, notice, olderTitle } from "./_announcements";
import { openPalette } from "./_ready";

/**
 * Proves: the desktop card opens the matching post, and history can be
 * navigated from both the parent dialog and the focused sandboxed frame.
 *
 * Steps:
 * 1. Navigate with a current, older and future post, then open the card.
 * 2. Check the iframe contract and verify the post was marked read.
 * 3. Use the older button, then ArrowRight from inside the frame.
 * 4. Refocus the newest frame, press Escape and verify the card is gone.
 */
test("desktop card reads and pages through hosted posts", async ({ page }) => {
  const fake = await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toHaveAttribute("data-announcement-preview", "card");
  await expect(preview).toContainText(newestTitle);
  const aboveStatus = await preview.evaluate((card) => {
    const status = document.querySelector(".rk-status-bar");
    return !status || card.getBoundingClientRect().bottom < status.getBoundingClientRect().top;
  });
  expect(aboveStatus).toBe(true);
  await preview.getByRole("button", { name: "Read" }).click();

  const dialog = page.getByRole("dialog", { name: "What's new" });
  const iframe = dialog.locator("iframe");
  await expect(iframe).toHaveAttribute("title", newestTitle);
  await expect(iframe).toHaveAttribute("sandbox", "allow-scripts allow-popups allow-popups-to-escape-sandbox");
  await expect(iframe).toHaveAttribute("referrerpolicy", "no-referrer");
  await expect(iframe).toHaveAttribute("src", /\/3\.27\/#mode=(light|dark)&bg=[0-9a-f]{6}/);
  await expect.poll(() => fake.mutations).toEqual(["posts/3.27/read"]);
  await expect(dialog.getByText("2 of 2")).toBeVisible();

  await dialog.getByRole("button", { name: "Older announcement" }).click();
  await expect(iframe).toHaveAttribute("title", olderTitle);
  await dialog.frameLocator("iframe").getByRole("button", { name: "Focus post" }).press("ArrowRight");
  await expect(iframe).toHaveAttribute("title", newestTitle);

  await dialog.frameLocator("iframe").getByRole("button", { name: "Focus post" }).press("Escape");
  await expect(dialog).toBeHidden();
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.27/read"]);
});

/**
 * Proves: the phone ticker fits the viewport and its dismiss control clears
 * the announcement. The overflow menu can still open the reader on demand.
 *
 * Steps:
 * 1. Open the Host page at 375 px and check the ticker and page width.
 * 2. Dismiss the ticker using its control and verify the read mark.
 * 3. Open What's new from the overflow menu and verify a fresh list request.
 */
test("mobile ticker fits and Help reopens the reader on demand", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  const fake = await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toHaveAttribute("data-announcement-preview", "ticker");
  await expect(preview).toContainText(newestTitle);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);

  await preview.getByRole("button", { name: "Dismiss announcement" }).click();
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.27/read"]);

  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: "What's new" }).click();
  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(dialog.locator("iframe")).toHaveAttribute("title", newestTitle);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
  expect(fake.requests()).toBe(2);
  expect(fake.mutations).toEqual(["posts/3.27/read"]);
});

/**
 * Proves: the palette can dismiss a visible announcement using the same mark.
 *
 * Steps:
 * 1. Wait for the desktop announcement card.
 * 2. Invoke Announcements: Dismiss through the command palette.
 * 3. Confirm the card clears and the post is marked read once.
 */
test("palette dismissal updates the host mark", async ({ page }) => {
  const fake = await mockAnnouncements(page);
  await page.goto("/");
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview).toBeVisible();
  const search = await openPalette(page);
  await search.fill("Announcements: Dismiss");
  await search.press("Enter");
  await expect(preview).toBeHidden();
  expect(fake.mutations).toEqual(["posts/3.27/read"]);
});

/**
 * Proves: a must-see notice opens once during page load even with hosted
 * previews disabled, and subsequent eligible notices stay in the small form.
 *
 * Steps:
 * 1. Load a host with a notice and the feed setting off.
 * 2. Verify the native dialog reports shown and follow its settings link.
 * 3. Confirm the URL and dismissal mark, and close the settings overlay.
 * 4. Inject a new notice and verify it appears as a small form.
 */
test("must-see notice opens on load and later notices use the preview", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { entries: [notice], whats_new: false } });
  await page.goto("/");
  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(dialog.getByRole("heading", { name: notice.title })).toBeVisible();
  await expect.poll(() => fake.mutations).toEqual([`${notice.id}/shown`]);
  expect(fake.requests()).toBe(0);
  await dialog.getByRole("button", { name: "Host settings" }).click();
  await expect(page).toHaveURL(/\?settings=general/);
  await expect(dialog).toBeHidden();
  await expect.poll(() => fake.mutations).toEqual([`${notice.id}/shown`, `${notice.id}/dismiss`]);
  await page.keyboard.press("Escape");
  await expect(page).not.toHaveURL(/\?settings=/);
  fake.updateSlot({ entries: [{ ...notice, id: "another-notice", title: "A later notice" }] });
  const preview = page.getByRole("complementary", { name: "Announcement" });
  await expect(preview.getByText("A later notice")).toBeVisible();
  await expect(dialog).toBeHidden();
});

/**
 * Proves: a failed ambient fetch stays quiet, while Help explains the
 * failure, retains native history and offers the archive link.
 *
 * Steps:
 * 1. Load with a failed list and a dismissed notice in history.
 * 2. Confirm the ambient fetch occurred without a small form.
 * 3. Open What's new from Help and check the archive link and notice.
 */
test("feed failure is quiet until Help opens the reader", async ({ page }) => {
  const fake = await mockAnnouncements(page, { slot: { entries: [{ ...notice, dismissed: true }] }, failList: true });
  await page.goto("/");
  await expect.poll(fake.requests).toBe(1);
  await expect(page.getByRole("complementary", { name: "Announcement" })).toBeHidden();
  await page.getByRole("button", { name: "More controls" }).click();
  await page.getByRole("menuitem", { name: "What's new" }).click();
  const dialog = page.getByRole("dialog", { name: "What's new" });
  await expect(dialog.getByText("Could not load what's new")).toBeVisible();
  await expect(dialog.getByRole("link", { name: "Open archive" })).toHaveAttribute("href", "https://releases.hexokit.com/");
  await expect(dialog.getByRole("heading", { name: notice.title })).toBeVisible();
  expect(fake.mutations).toEqual([]);
});
