/**
 * Demo: the Settings dialog's Agents tab — gig's machine default and fab-kit's
 * Dispatch settings edited from the dashboard. The recording opens the tab from
 * the command palette, picks the machine default (the Presets list tags it
 * `default`), changes the dispatch mode (provenance chip flips default →
 * system, reset link appears) and resets it.
 *
 * Runs only under `just demo agents-settings` (playwright.demo.config.ts —
 * testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812).
 *
 * Shared setup: `/api/gig/*` and `/api/fab-config` are stubbed in the browser
 * (the stateful `_gig-stub` and `_fab-config-stub` helpers) so the recording
 * never touches the developer's real ~/.config/gig or ~/.fab-kit; the daemon's
 * wrappers are covered by their Go tests. Both projects open the dialog with
 * the palette chord (`Settings: Agents`).
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";

test.describe("agents-settings demo", () => {
  /**
   * Proves: a reviewer can see the Agents tab set gig's machine default and
   * edit fab's dispatch mode with its provenance and reset.
   *
   * Steps:
   * 1. Install the stateful gig and fab-config stubs; load `/`.
   * 2. Open Settings → Agents from the palette; `beat()`.
   * 3. Pick `claude-codex` as the machine default; assert the Presets list
   *    tags it `default`; `beat()`.
   * 4. Pick `pane` dispatch mode; assert the system chip and reset link;
   *    `beat()`; reset it; `beat()`.
   */
  test("agents tab sets the machine default and edits the dispatch mode", async ({ page }) => {
    await stubGig(page, { machineDefault: "claude" });
    await stubFabConfig(page, { systemPath: "/home/demo/.fab-kit/config.yaml" });

    await page.goto("/");
    const palette = await openPalette(page);
    await palette.fill("Settings: Agents");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
    await beat(page);

    const preset = page.getByTestId("agent-preset-select");
    await preset.selectOption("claude-codex");
    await expect(
      page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: /^claude-codex\b/ }),
    ).toContainText("default");
    await beat(page, 1_500);

    const mode = page.getByTestId("fab-row-dispatch.mode");
    await mode.scrollIntoViewIfNeeded();
    await mode.getByRole("button", { name: "pane" }).click();
    await expect(mode.getByRole("button", { name: "pane" })).toHaveAttribute("aria-pressed", "true");
    await expect(mode.getByTestId("provenance-chip")).toHaveText("system");
    await beat(page);
    await mode.getByRole("button", { name: "Reset dispatch.mode" }).click();
    await expect(mode.getByTestId("provenance-chip")).toHaveText("default");
    await beat(page, 1_500);
  });
});
