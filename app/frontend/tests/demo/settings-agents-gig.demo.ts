/**
 * Demo: Settings > Agents on gig — edit a role of one of your presets (one
 * whole-preset write), see gig refuse a bad value inline, then rename and
 * delete presets that a workspace, a group and a tab use, with the confirms
 * naming every binding.
 *
 * Runs only under `just demo settings-agents-gig` (playwright.demo.config.ts —
 * testDir ./tests/demo), against the throwaway e2e rig, once per project
 * (desktop 1280x800, mobile 375x812).
 *
 * Shared setup: `/api/gig/*` and `/api/fab-config` are stubbed in the browser
 * (the stateful `_gig-stub` and `_fab-config-stub` helpers) so the recording
 * never touches the developer's real ~/.config/gig or ~/.fab-kit. The state
 * socket and `/api/servers` carry a workspace, a group and a tab that use the
 * presets, because the usage notes read the streamed state. Both projects open
 * the dialog with the palette's `Settings: Agents` entry.
 */
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";
import { stubFabConfig } from "../e2e/_fab-config-stub";
import { stubGig } from "../e2e/_gig-stub";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const REFUSAL = 'roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)';

const option = (page: import("@playwright/test").Page, name: string) =>
  page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: new RegExp(`^${name}\\b(?!-)`) });

test.describe("settings-agents-gig demo", () => {
  /**
   * Proves: a reviewer can watch a role edited through gig (and refused with
   * gig's own message), and a rename and a delete that name the workspace,
   * group and tab bindings they repoint or clear.
   *
   * Steps:
   * 1. Install the gig and fab stubs with presets `night-shift` and `scratch`,
   *    and a workspace, group and tab bound to them; load `/default/1`.
   * 2. Open Settings → Agents; open `night-shift`; `beat()`.
   * 3. Pick effort `high` on the review row; `beat()`.
   * 4. Change Extends and show the refusal naming review effort.
   * 5. Set fast CLI to kimi and show how the effort cell renders.
   * 6. Open Rename in the editor header; check the bindings and save
   *    `late-shift`; `beat()`.
   * 7. Open `scratch`, click Delete; assert the confirm names the bindings;
   *    confirm; assert `scratch` is gone; `beat()`.
   */
  test("editing a role, a refused write, then rename and delete with bindings", async ({ page }) => {
    const before = process.env.DEMO_VARIANT === "before";
    const gig = await stubGig(page, {
      legacyWriteReply: before,
      machineDefault: "claude",
      userPresets: {
        "night-shift": { description: "Overnight", extends: "claude", roles: { review: { cli: "codex" } } },
        scratch: { description: "Throwaway", roles: { worker: { cli: "codex" } } },
      },
    });
    await stubFabConfig(page, { systemPath: "/home/demo/.fab-kit/config.yaml" });
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1, agent_preset: "night-shift" }] }),
    );
    await mockStateSocket(page, {
      sessions: JSON.stringify([
        {
          name: "dev",
          agent_preset: "night-shift",
          windows: [
            {
              windowId: "@1",
              index: 0,
              name: "main",
              worktreePath: "/tmp/repo",
              activity: "active",
              isActiveWindow: true,
              activityTimestamp: 0,
              agentPreset: "scratch",
            },
          ],
        },
      ]),
    });

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible({ timeout: 10_000 });
    const palette = await openPalette(page);
    await palette.fill("Settings: Agents");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
    await option(page, "night-shift").click();
    const editor = page.getByTestId("preset-editor");
    await expect(editor).toContainText("Editing night-shift");
    await beat(page);

    const effort = editor.getByLabel("review effort");
    await effort.scrollIntoViewIfNeeded();
    await effort.selectOption("high");
    await expect(effort).toHaveValue("high");
    expect(gig.ops.at(-1)?.path).toBe("presets/put");
    await beat(page, 1_500);

    gig.refuseNextWrite(REFUSAL, "roles.review.effort");
    await editor.getByLabel("Extends").selectOption("claude-codex");
    const refusal = (before ? editor : page.getByTestId("role-row-review")).getByRole("alert");
    await expect(refusal).toHaveText(REFUSAL);
    await refusal.scrollIntoViewIfNeeded();
    await expect(effort).toHaveValue("high");
    await beat(page, 2_000);

    await editor.getByLabel("fast CLI").selectOption("kimi");
    const fast = page.getByTestId("role-row-fast");
    const noEffort = before ? fast.getByLabel("fast effort") : fast.getByLabel("this CLI takes no effort setting");
    if (before) await expect(noEffort).toBeDisabled();
    await expect(noEffort).toBeVisible();
    await noEffort.scrollIntoViewIfNeeded();
    await beat(page, 1_500);

    await editor.getByRole("button", { name: "Rename" }).click();
    const form = (before ? page : editor).getByTestId("preset-name-form");
    await expect(form).toContainText("workspace default");
    await expect(form).toContainText("group dev");
    await beat(page, 1_500);
    await form.getByLabel("Preset name").fill("late-shift");
    await form.getByRole("button", { name: before ? "Rename" : "Save", exact: true }).click();
    await expect(editor).toContainText("Editing late-shift");
    await beat(page, 1_500);

    await option(page, "scratch").click();
    await editor.getByRole("button", { name: "Delete" }).click();
    const confirm = page.getByRole("alertdialog", { name: "Delete preset" });
    await expect(confirm).toContainText("tab main");
    await beat(page, 2_000);
    await confirm.getByRole("button", { name: "Delete" }).click();
    await expect(option(page, "scratch")).toHaveCount(0);
    await beat(page, 1_500);
  });
});
