/**
 * Settings > Agents on desktop (1280×800) and mobile (375×812). The browser
 * stubs gig's preset list, reads and writes, fab's Dispatch config and the
 * host identity and state shown in the surrounding chrome.
 */
import { test, expect, beat } from "./_demo";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";
import { mockStateSocket } from "../e2e/_state-socket-mock";

/**
 * Proves: switching presets leaves the scrolled list and row focus in place.
 * Rename and Duplicate open in the editor header and take you to the saved
 * preset when you submit.
 *
 * Steps:
 * 1. Seed an editable `night-shift` preset and open the Presets section.
 * 2. Scroll the list to the top of the panel and choose `codex`, `claude-kimi`
 *    and `night-shift`. On the after build, verify scroll and focus stay put.
 * 3. Open Rename, change the name to `late-shift` and submit.
 * 4. Open Duplicate, check the prefilled name and submit. Check that the copy
 *    opens and keeps its source description.
 */
test("selects presets in place, then renames and duplicates in the header", async ({ page }) => {
  const before = process.env.DEMO_VARIANT === "before";
  const description = "Overnight runs";
  const gig = await stubGig(page, { userPresets: { "night-shift": { description } } });
  await stubFabConfig(page);
  await mockStateSocket(page);
  await page.route("**/api/health", (route) => route.fulfill({
    json: { status: "ok", hostname: "demo-host", instanceName: "demo-host", os: "linux" },
  }));
  await page.goto("/?settings=agents/presets");

  const panel = page.getByRole("tabpanel", { name: "Agents" });
  const list = page.getByRole("listbox", { name: "Presets" });
  const editor = page.getByTestId("preset-editor");
  await expect(list).toBeVisible();
  for (const name of ["codex", "claude-kimi", "night-shift"]) {
    const row = list.getByRole("option", { name: new RegExp(`^${name} `) });
    await list.evaluate((node) => node.scrollIntoView({ block: "start" }));
    await beat(page, 600);
    const top = await panel.evaluate((node) => node.scrollTop);
    expect(top).toBeGreaterThan(0);
    await row.click();
    await expect(editor).toContainText(`Editing ${name}`);
    if (!before) {
      await expect(row).toBeFocused();
      expect(await panel.evaluate((node) => node.scrollTop)).toBe(top);
    }
    await beat(page);
  }

  const form = (before ? page : editor).getByTestId("preset-name-form");
  const input = form.getByLabel("Preset name");
  await editor.getByRole("button", { name: "Rename", exact: true }).click();
  await expect(input).toHaveValue("night-shift");
  await beat(page);
  await input.fill("late-shift");
  await form.getByRole("button", { name: before ? "Rename" : "Save", exact: true }).click();
  await expect(editor).toContainText("Editing late-shift");
  await beat(page);

  await editor.getByRole("button", { name: "Duplicate", exact: true }).click();
  await expect(input).toHaveValue("late-shift-copy");
  const descriptionInput = form.getByLabel("Preset description");
  if (before) await expect(descriptionInput).toHaveValue(description);
  else await expect(descriptionInput).toHaveCount(0);
  await beat(page);
  await form.getByRole("button", { name: before ? "Duplicate" : "Create copy", exact: true }).click();
  await expect(editor).toContainText("Editing late-shift-copy");
  expect(gig.userPreset("late-shift-copy")?.description).toBe(description);
  await beat(page);
});
