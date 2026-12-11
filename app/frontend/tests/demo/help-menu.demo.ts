/**
 * Record the chevron menu's App section on the Host page of the throwaway rig,
 * on the desktop and mobile demo projects. The before pass shows the separate
 * `Help — HexoKit docs` row and the `Help topics` disclosure; the after pass
 * shows the one `Help` disclosure holding the docs link, a divider and the
 * topics. Nothing is clicked inside the group, so no page leaves the rig.
 */
import { beat, expect, test } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

test("Help folds the docs link into one disclosure", async ({ page }) => {
  await page.goto("/");
  const chevron = page.getByRole("button", { name: "More controls" });
  await expect(chevron).toBeVisible();
  await chevron.click();
  const menu = page.getByRole("menu", { name: "More controls" });
  await expect(menu).toBeVisible();
  await beat(page, 1_400);

  const name = BEFORE ? "Help topics" : "Help";
  const disclosure = menu.getByRole("menuitem", { name, exact: true });
  await disclosure.scrollIntoViewIfNeeded();
  await disclosure.hover();
  await beat(page, 900);
  await disclosure.click();
  await expect(disclosure).toHaveAttribute("aria-expanded", "true");
  const group = menu.getByRole("group", { name, exact: true });
  await expect(group).toBeVisible();
  if (!BEFORE) {
    await expect(group.getByRole("menuitem").first()).toHaveText(/^HexoKit docs/);
    await expect(group.getByRole("separator")).toHaveCount(1);
  }
  await beat(page, 2_200);
  await disclosure.click();
  await expect(disclosure).toHaveAttribute("aria-expanded", "false");
  await beat(page, 1_000);
});
