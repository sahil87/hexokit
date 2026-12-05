/**
 * Settings > Agents, recorded by `just demo preset-unknown-role --before` at
 * desktop 1280×800 and mobile 375×812. Before runs the base SPA. Both passes
 * run on the throwaway rig and stub the gig and fab routes before navigating,
 * so neither pass reads or writes the developer's presets.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig, unknownRoleRefusal } from "../e2e/_gig-stub";
import { SAVED_KIMI_MODEL } from "../../src/test-utils/gig-fixtures";

const PRESET = "opus-codex-kimi";
const OLD_ROLE = "quick";
const UPDATED_DESCRIPTION = "Opus session, Codex workers, Kimi for fast tasks";

test("find and repair the saved role gig no longer lists", async ({ page }) => {
  const before = process.env.DEMO_VARIANT === "before";
  const gig = await stubGig(page, {
    legacyWriteReply: before,
    userPresets: {
      [PRESET]: {
        description: "Opus session, Codex workers",
        roles: {
          session: { cli: "claude", model: "opus" },
          worker: { cli: "codex" },
          [OLD_ROLE]: { cli: "kimi", model: SAVED_KIMI_MODEL },
        },
      },
    },
  });
  await stubFabConfig(page);
  await page.goto("/");
  const palette = await openPalette(page);
  await palette.fill("Settings: Agents");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
  await page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: new RegExp(PRESET) }).click();

  const editor = page.getByTestId("preset-editor");
  const unknown = editor.getByTestId(`unknown-role-row-${OLD_ROLE}`);
  const fast = editor.getByTestId("role-row-fast");
  const fastCli = fast.getByLabel("fast CLI");
  await expect(fastCli).toBeEnabled();
  if (before) {
    await expect(unknown).toHaveCount(0);
    await fastCli.scrollIntoViewIfNeeded();
  } else {
    await expect(unknown).toContainText(SAVED_KIMI_MODEL);
    const note = editor.getByTestId("unknown-roles-note");
    await expect(note).toContainText("including rename and duplicate");
    await note.scrollIntoViewIfNeeded();
  }
  await beat(page, 1_500);

  await fastCli.selectOption("kimi");
  const refusal = (before ? fast : unknown).getByRole("alert");
  await expect(refusal).toHaveText(unknownRoleRefusal(OLD_ROLE).error);
  await refusal.scrollIntoViewIfNeeded();
  await beat(page, 2_500);
  if (before) return;

  const choice = unknown.getByLabel(`What to do with ${OLD_ROLE}`);
  await choice.selectOption({ label: "Move to fast" });
  const apply = editor.getByRole("button", { name: "Apply", exact: true });
  await apply.scrollIntoViewIfNeeded();
  await beat(page, 1_500);
  await apply.click();

  await expect(unknown).toHaveCount(0);
  await expect(fastCli).toHaveValue("kimi");
  const model = fast.getByLabel("fast model");
  await expect(model).toContainText(SAVED_KIMI_MODEL);
  expect(gig.userPreset(PRESET)?.roles?.fast).toEqual({ cli: "kimi", model: SAVED_KIMI_MODEL });
  await model.scrollIntoViewIfNeeded();
  await beat(page, 2_000);

  const description = editor.getByLabel("Description");
  await description.fill(UPDATED_DESCRIPTION);
  await description.press("Enter");
  await expect.poll(() => gig.userPreset(PRESET)?.description).toBe(UPDATED_DESCRIPTION);
  await expect(editor.getByRole("alert")).toHaveCount(0);
  await beat(page, 1_500);
});
