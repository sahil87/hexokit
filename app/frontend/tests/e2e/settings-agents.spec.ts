import { test, expect, type Page } from "@playwright/test";
import { openPalette } from "./_ready";
import { stubFabConfig } from "./_fab-config-stub";
import { stubGig, type StubGigPreset } from "./_gig-stub";
import { mockStateSocket } from "./_state-socket-mock";
import { agentPresetAddress, serializeSettingsAddress, settingsAnchorPath, SETTINGS_SEARCH_KEY } from "../../src/lib/settings-address";
import { DEFINITIONS, LEGACY_PRESET_ROW, SAVED_KIMI_MODEL } from "../../src/test-utils/gig-fixtures";

/**
 * Settings dialog — the Agents tab. Agent presets, the machine default, roles,
 * CLIs and models come from gig through the daemon's `/api/gig/*` routes; the
 * Dispatch section still reads and writes fab's machine config through
 * `/api/fab-config`. Both endpoints are stubbed at the browser with the
 * stateful `_gig-stub` and `_fab-config-stub` helpers, so no run can read or
 * write the developer's real `~/.config/gig/` or `~/.fab-kit/config.yaml`; the
 * daemon's wrappers have their own Go tests.
 *
 * Shared setup: every test installs the stubs BEFORE navigating (the Settings
 * dialog is mounted once at AppLayout, so the host page `/` is enough — no
 * tmux session is needed) and opens the dialog through the palette's
 * `Settings: Agents` entry. The tests that need workspace, group and tab
 * bindings navigate to a terminal route instead and mock `/api/servers`,
 * `/api/boards`, the terminals mux WebSocket and the state socket (a session
 * `dev` with one window `main`), because bindings are read from the streamed
 * state. The Spawn agent link also stubs the riff preflight. Arrival tests
 * hold the fab response to exercise loading. The phone tests run at 375px.
 * Most editor tests seed `mine` (extends claude, review on codex) through gig.
 * Unknown-role tests seed an obsolete key through the same stub, including
 * a repo preset at phone width.
 */

const SERVER = "default";
const MINE: StubGigPreset = {
  description: "My preset",
  extends: "claude",
  roles: { review: { cli: "codex" } },
};
const LEGACY: StubGigPreset = {
  description: LEGACY_PRESET_ROW.description,
  extends: LEGACY_PRESET_ROW.extends,
  roles: DEFINITIONS[LEGACY_PRESET_ROW.name].roles,
};
const STALE_ROLE_REFUSAL = 'roles.quick: "quick" is not a known role (known: session, worker, review, fast)';

async function openAgentsTab(page: Page, path = "/") {
  await page.goto(path);
  const palette = await openPalette(page);
  await palette.fill("Settings: Agents");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
}

/** A workspace, a group and a tab that all use `preset`, delivered the way the
 *  daemon streams them. */
async function mockBindings(page: Page, preset: string) {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
  await page.route("**/api/servers", (route) =>
    route.fulfill({ json: [{ name: SERVER, sessionCount: 1, agent_preset: preset }] }),
  );
  await mockStateSocket(page, {
    sessions: JSON.stringify([
      {
        name: "dev",
        agent_preset: preset,
        windows: [
          {
            windowId: "@1",
            index: 0,
            name: "main",
            worktreePath: "/tmp/repo",
            activity: "active",
            isActiveWindow: true,
            activityTimestamp: 0,
            agentPreset: preset,
          },
        ],
      },
    ]),
  });
}

/** A promise released by hand — `Promise.withResolvers` without Node 22
 *  (CI runs the Playwright driver on Node 20). */
function gate(): { promise: Promise<void>; resolve: () => void } {
  let resolve: () => void = () => {};
  const promise = new Promise<void>((done) => { resolve = done; });
  return { promise, resolve };
}

const settingsParam = (page: Page) => new URL(page.url()).searchParams.get("settings");
const editor = (page: Page) => page.getByTestId("preset-editor");
// The machine default's native <option>s share the role, so scope to the list.
const option = (page: Page, name: string) =>
  page.getByRole("listbox", { name: "Presets" }).getByRole("option", { name: new RegExp(`^${name}\\b(?!-)`) });
const nameForm = (page: Page) => page.getByTestId("preset-name-form");

test.describe("Settings dialog — Agents tab", () => {
  /**
   * Proves: opening Agents reads cached models and marks stale data. Explicit
   * refresh updates the list, and a failed refresh reports gig's error while
   * keeping the last successful list visible.
   *
   * Steps:
   * 1. Install the gig and fab stubs, open Agents, and check the cached sources.
   * 2. Click Refresh models and check the updated freshness and gig warning.
   * 3. Fail the next refresh and check the error and the previous list.
   */
  test("reads cached models and refreshes only on request", async ({ page }) => {
    const gig = await stubGig(page);
    await stubFabConfig(page);
    await openAgentsTab(page);

    const models = page.getByRole("region", { name: "Models" });
    await expect(models.getByText(/claude.*fetched/)).toBeVisible();
    await expect(models.getByText(/codex.*fetched/)).toContainText("refresh due");
    await expect(models.getByText(/agy.*from its definition/)).toBeVisible();
    expect(gig.modelsRequests).toEqual(["GET"]);

    await models.getByRole("button", { name: "Refresh models" }).click();
    await expect(models.getByText(/claude: model discovery failed/)).toBeVisible();
    await expect(models.getByText(/codex.*fetched/)).not.toContainText("refresh due");

    gig.failNextRefresh("no CLI answered");
    await models.getByRole("button", { name: "Refresh models" }).click();
    await expect(models.getByRole("alert")).toHaveText("no CLI answered");
    await expect(models.getByText(/codex.*fetched/)).toBeVisible();
    await expect(models.getByText(/codex.*fetched/)).not.toContainText("refresh due");
    expect(gig.modelsRequests).toEqual(["GET", "POST", "POST"]);
  });

  /**
   * Proves: the palette's `Settings: Agents` entry opens the dialog on the
   * Agents tab, the rail reads General, Appearance, Agents, Remote, Shortcuts,
   * All settings, and the tab is gig's Use a preset and Presets sections plus
   * Dispatch — the editor shows gig's four roles and none of fab's agent
   * controls (no Leftover settings box, no Session or Worker CLI knobs).
   *
   * Steps:
   * 1. Stub gig and fab, load `/`, open the palette and run `Settings: Agents`.
   * 2. Assert the dialog is open with Agents selected and the rail order.
   * 3. Assert both preset boxes name gig's config home, and the section
   *    headings read Use a preset, Presets, Dispatch.
   * 4. Assert the editor lists gig's four role rows.
   * 5. Assert there is no leftover box, no Session/Worker CLI group and no
   *    `tool-default` option anywhere.
   */
  test("palette deep-links the Agents tab with gig's sections and no fab agent controls", async ({ page }) => {
    await stubGig(page);
    await stubFabConfig(page);
    await openAgentsTab(page);

    const tabs = page.getByRole("tablist", { name: "Settings sections" }).getByRole("tab");
    await expect(tabs).toHaveText(["General", "Appearance", "Agents", "Remote", "Shortcuts", "All settings"]);
    await expect(page.getByText("~/.config/gig/")).toHaveCount(2);
    await expect(page.getByRole("heading", { level: 3 })).toHaveText(["Use a preset", "Presets", "Dispatch"]);
    await expect(editor(page).getByTestId(/^role-row-/)).toHaveCount(4);
    for (const role of ["session", "worker", "review", "fast"]) {
      await expect(editor(page).getByTestId(`role-row-${role}`)).toBeVisible();
    }
    await expect(page.getByTestId("leftover-settings")).toHaveCount(0);
    await expect(page.getByRole("group", { name: "Session CLI" })).toHaveCount(0);
    await expect(page.getByRole("group", { name: "Worker CLI" })).toHaveCount(0);
    await expect(page.locator("option", { hasText: "tool default" })).toHaveCount(0);
  });

  /**
   * Proves: Machine default is one select that writes gig's machine default —
   * choosing a preset sends `use` with its name and tags it `default`, None
   * (gig's built-in default) sends `use` with null and removes the tag.
   *
   * Steps:
   * 1. Stub gig (no machine default) and fab; open the Agents tab.
   * 2. Assert the select reads None and its first option is `None — gig's
   *    built-in default (claude)`, and the others read `name — description`.
   * 3. Choose `claude-codex`; assert the `presets/use` op and that the list
   *    tags it `default`.
   * 4. Choose None; assert the op with a null name and no `default` tag left.
   */
  test("the machine default selects through gig's use and clear", async ({ page }) => {
    const gig = await stubGig(page);
    await stubFabConfig(page);
    await openAgentsTab(page);

    const preset = page.getByTestId("agent-preset-select");
    await expect(preset).toHaveValue("");
    await expect(preset.locator("option").first()).toHaveText("None — gig's built-in default (claude)");
    await expect(preset.locator("option", { hasText: /^claude-codex — / })).toHaveCount(1);

    await preset.selectOption("claude-codex");
    await expect(preset).toHaveValue("claude-codex");
    expect(gig.ops).toEqual([{ path: "presets/use", body: { name: "claude-codex" } }]);
    await expect(option(page, "claude-codex")).toContainText("default");

    await preset.selectOption("");
    await expect.poll(() => gig.ops.length).toBe(2);
    expect(gig.ops[1]).toEqual({ path: "presets/use", body: { name: null } });
    await expect(page.getByRole("listbox", { name: "Presets" }).getByText("default", { exact: true })).toHaveCount(0);
  });

  /**
   * Proves: the machine default select shows a default gig no longer lists as
   * `<name> (unknown)` so it can still be cleared, and the list groups built-in
   * and custom presets.
   *
   * Steps:
   * 1. Stub gig with a machine default `ghost` that is not listed.
   * 2. Open the Agents tab.
   * 3. Assert the select reads `ghost (unknown)`.
   * 4. Assert claude sits under `Built-in · read-only` and the user preset
   *    under `Custom`, with no per-row kind tag.
   */
  test("an unlisted machine default reads unknown and the list groups built-in and custom", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE }, machineDefault: "ghost" });
    await stubFabConfig(page);
    await openAgentsTab(page);

    const preset = page.getByTestId("agent-preset-select");
    await expect(preset.locator("option:checked")).toHaveText("ghost (unknown)");
    const list = page.getByRole("listbox", { name: "Presets" });
    await expect(list.getByText("Built-in · read-only")).toBeVisible();
    await expect(list.getByText("Custom", { exact: true })).toBeVisible();
    await expect(option(page, "claude")).toHaveAccessibleName("claude built-in read-only");
    await expect(option(page, "mine")).toHaveAccessibleName("mine custom");
  });

  /**
   * Proves: an editor field change is one whole-preset write — picking a
   * review effort sends the full definition (description, extends, every role)
   * with only that field changed, an unset cell shows what applies dimmed with
   * `↳`, and the role's reset drops its own settings in one more write.
   *
   * Steps:
   * 1. Stub gig with `mine` (extends claude, review on codex); open Agents and
   *    select `mine`.
   * 2. Assert the review model's first option reads `↳ inherit
   *    (gpt-5.6-sol)` and the effort select offers codex's efforts.
   * 3. Pick effort `medium`; assert the put carries description, extends and
   *    review {cli: codex, effort: medium}.
   * 4. Click Reset review; assert a put whose review role is gone and that the
   *    effort select is unset again.
   */
  test("editing a role puts the whole preset and shows what applies", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await openAgentsTab(page);
    await option(page, "mine").click();
    await expect(editor(page)).toContainText("Editing mine");

    await expect(editor(page).getByLabel("review model").locator("option").first()).toHaveText(/↳ inherit \(gpt-5\.6-sol\)/);
    const effort = editor(page).getByLabel("review effort");
    await expect(effort.locator("option")).toHaveText(["↳ xhigh", "low", "medium", "high", "xhigh"]);

    await effort.selectOption("medium");
    await expect(effort).toHaveValue("medium");
    expect(gig.ops).toEqual([
      {
        path: "presets/put",
        body: {
          name: "mine",
          preset: { description: "My preset", extends: "claude", roles: { review: { cli: "codex", effort: "medium" } } },
        },
      },
    ]);

    await editor(page).getByRole("button", { name: "Reset review", exact: true }).click();
    await expect.poll(() => gig.ops.length).toBe(2);
    const reset = gig.ops[1].body.preset as StubGigPreset;
    expect(reset.description).toBe("My preset");
    expect(reset.extends).toBe("claude");
    expect(reset.roles?.review).toBeUndefined();
    await expect(effort).toHaveValue("");
  });

  /**
   * Proves: the model list offers the effective CLI's models as `label · id`
   * in a widened desktop column, picking one writes it, and the effort options
   * include that model's additional efforts.
   *
   * Steps:
   * 1. Stub gig with `mine`; open Agents and select `mine`.
   * 2. Assert the review model select fills its widened column (> 240px) and
   *    offers gpt-5.6-sol and gpt-5.6-luna as `label · id` plus Custom….
   * 3. Pick gpt-5.6-luna; assert the put carries review.model.
   * 4. Assert the effort select adds luna's ultra to the CLI's efforts.
   */
  test("a model pick writes and adds the model's efforts", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await openAgentsTab(page);
    await option(page, "mine").click();

    const model = editor(page).getByLabel("review model");
    await expect(model.locator("option", { hasText: "GPT-5.6 Sol · gpt-5.6-sol" })).toHaveCount(1);
    await expect(model.locator("option", { hasText: "Custom…" })).toHaveCount(1);
    const modelBox = (await model.boundingBox())!;
    expect(modelBox.width).toBeGreaterThan(240);
    await model.selectOption("gpt-5.6-luna");
    await expect.poll(() => gig.ops.length).toBe(1);
    const sent = gig.ops[0].body.preset as StubGigPreset;
    expect(sent.roles?.review).toEqual({ cli: "codex", model: "gpt-5.6-luna" });
    await expect(editor(page).getByLabel("review effort").locator("option")).toHaveText(["↳ xhigh", "low", "medium", "high", "xhigh", "ultra"]);
  });

  /**
   * Proves: a CLI that lists no efforts shows a placeholder for the role.
   *
   * Steps:
   * 1. Stub gig with `mine`; open Agents and select `mine`.
   * 2. Set the worker CLI to kimi.
   * 3. Assert the worker's effort cell has the placeholder and no select.
   */
  test("a CLI without efforts has no effort select", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await openAgentsTab(page);
    await option(page, "mine").click();

    await editor(page).getByLabel("worker CLI").selectOption("kimi");
    await expect.poll(() => gig.ops.length).toBe(1);
    const worker = page.getByTestId("role-row-worker");
    await expect(worker.getByLabel("this CLI takes no effort setting")).toBeVisible();
    await expect(worker.getByRole("combobox", { name: "worker effort" })).toHaveCount(0);
  });

  /**
   * Proves: Extends is a select of the other listed presets plus (none), and
   * choosing one puts the whole preset with the new `extends`.
   *
   * Steps:
   * 1. Stub gig with `mine`; open Agents and select `mine`.
   * 2. Assert Extends reads claude and offers (none), claude-codex, … but not
   *    `mine` itself.
   * 3. Choose claude-codex; assert the put keeps description and roles and
   *    carries `extends: "claude-codex"`.
   * 4. Choose (none); assert the put has no `extends`.
   */
  test("Extends puts the whole preset with the new parent", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await openAgentsTab(page);
    await option(page, "mine").click();

    const extendsSelect = editor(page).getByLabel("Extends");
    await expect(extendsSelect).toHaveValue("claude");
    await expect(extendsSelect.locator("option", { hasText: /^mine$/ })).toHaveCount(0);
    await expect(extendsSelect.locator("option").first()).toHaveText("(none)");

    await extendsSelect.selectOption("claude-codex");
    await expect.poll(() => gig.ops.length).toBe(1);
    expect(gig.ops[0].body).toEqual({
      name: "mine",
      preset: { description: "My preset", extends: "claude-codex", roles: { review: { cli: "codex" } } },
    });

    await extendsSelect.selectOption("");
    await expect.poll(() => gig.ops.length).toBe(2);
    const cleared = gig.ops[1].body.preset as StubGigPreset;
    expect(cleared.extends).toBeUndefined();
    expect(cleared.roles).toEqual({ review: { cli: "codex" } });
  });

  /**
   * Proves: a refusal of an Extends change appears at the review effort cell
   * gig names. The editor keeps its values while the panel refreshes the list.
   *
   * Steps:
   * 1. Stub gig with `mine`; count `GET /api/gig/presets` requests; open
   *    Agents and select `mine`.
   * 2. Arm the stub to refuse the next write with gig's unsupported-effort
   *    message and field; change Extends.
   * 3. Assert the review effort cell contains the only alert, the stored
   *    preset is unchanged, and Extends and review effort keep their values.
   * 4. Assert the list was read again after the refusal.
   */
  test("a refusal appears on the named field and refreshes the list", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    let reads = 0;
    page.on("request", (req) => {
      if (req.method() === "GET" && new URL(req.url()).pathname === "/api/gig/presets") reads += 1;
    });
    await openAgentsTab(page);
    await option(page, "mine").click();
    await expect(editor(page)).toContainText("Editing mine");
    const before = reads;

    const message = 'roles.review.effort: CLI "codex" does not offer effort "bogus" (offers: low, medium, high, xhigh)';
    gig.refuseNextWrite(message, "roles.review.effort");
    const parent = editor(page).getByLabel("Extends");
    await parent.selectOption("claude-codex");

    const reviewEffort = page.getByTestId("role-row-review").getByRole("cell").filter({
      has: page.getByRole("combobox", { name: "review effort" }),
    });
    await expect(reviewEffort.getByRole("alert")).toHaveText(message);
    await expect(editor(page).getByRole("alert")).toHaveCount(1);
    await expect(parent).toHaveValue("claude");
    expect(gig.userPreset("mine")).toEqual(MINE);
    await expect(editor(page).getByLabel("review effort")).toHaveValue("");
    await expect.poll(() => reads).toBeGreaterThan(before);
  });

  for (const viewport of [
    { name: "desktop", size: { width: 1280, height: 800 } },
    { name: "phone", size: { width: 375, height: 812 } },
  ]) {
    /**
     * Proves: a preset can be created, edited, duplicated, renamed and deleted
     * from the Presets section, each step one gig request (a put, or one
     * duplicate / rename / delete), with the editor following the result.
     *
     * The flow runs at a desktop (1280x800) and a phone (375x812) viewport.
     *
     * Steps:
     * 1. Stub gig; set the viewport; open the Agents tab; click `+ New
     *    preset`.
     * 2. Type `night-shift` and a description; press Enter. Assert the single
     *    put holds only the description and that the editor reads `Editing
     *    night-shift` badged `custom`.
     * 3. Set the review CLI to codex; assert the put carries the description
     *    and review {cli: codex}.
     * 4. Open Duplicate in the editor header, check its prefilled name and
     *    submit with Create copy; assert the request, the copy's review CLI
     *    and the arrival focus on its Rename button.
     * 5. Open Rename in the header and save `late-shift`; assert the rename
     *    request and the list.
     * 6. Click Delete, confirm; assert the delete request, that `late-shift`
     *    is gone and the first preset is open.
     */
    test(`creates, edits, duplicates, renames and deletes a preset (${viewport.name})`, async ({ page }) => {
      const gig = await stubGig(page);
      await stubFabConfig(page);
      await page.setViewportSize(viewport.size);
      await openAgentsTab(page);

      await page.getByRole("button", { name: "+ New preset" }).click();
      await expect(page.getByLabel("Preset name")).toBeFocused();
      await page.getByLabel("Preset name").fill("night-shift");
      await page.getByLabel("Preset description").fill("Overnight runs");
      await page.keyboard.press("Enter");
      await expect(editor(page)).toContainText("Editing night-shift");
      await expect(editor(page)).toContainText("custom");
      expect(gig.ops).toEqual([{ path: "presets/put", body: { name: "night-shift", preset: { description: "Overnight runs" } } }]);

      await editor(page).getByLabel("review CLI").selectOption("codex");
      await expect(editor(page).getByLabel("review CLI")).toHaveValue("codex");
      expect(gig.ops.at(-1)).toEqual({
        path: "presets/put",
        body: { name: "night-shift", preset: { description: "Overnight runs", roles: { review: { cli: "codex" } } } },
      });

      await editor(page).getByRole("button", { name: "Duplicate" }).click();
      const duplicate = editor(page).getByRole("group", { name: "Duplicate night-shift" });
      await expect(duplicate.getByRole("textbox", { name: "Preset name" })).toHaveValue("night-shift-copy");
      await expect(duplicate.getByRole("textbox", { name: "Preset description" })).toHaveCount(0);
      await duplicate.getByRole("button", { name: "Create copy" }).click();
      await expect(editor(page)).toContainText("Editing night-shift-copy");
      await expect(editor(page).getByLabel("review CLI")).toHaveValue("codex");
      await expect(editor(page).getByRole("button", { name: "Rename" })).toBeFocused();
      expect(gig.ops.at(-1)).toEqual({
        path: "presets/duplicate",
        body: { from: "night-shift", to: "night-shift-copy", description: "Overnight runs" },
      });

      await editor(page).getByRole("button", { name: "Rename" }).click();
      const rename = editor(page).getByRole("group", { name: "Rename night-shift-copy" });
      await rename.getByRole("textbox", { name: "Preset name" }).fill("late-shift");
      await rename.getByRole("button", { name: "Save" }).click();
      await expect(editor(page)).toContainText("Editing late-shift");
      expect(gig.ops.at(-1)).toEqual({ path: "presets/rename", body: { from: "night-shift-copy", to: "late-shift" } });
      await expect(page.getByRole("listbox", { name: "Presets" }).getByRole("option")).toHaveCount(6);

      await editor(page).getByRole("button", { name: "Delete" }).click();
      await page.getByRole("alertdialog", { name: "Delete preset" }).getByRole("button", { name: "Delete" }).click();
      await expect.poll(() => gig.ops.at(-1)?.path).toBe("presets/delete");
      expect(gig.ops.at(-1)).toEqual({ path: "presets/delete", body: { name: "late-shift" } });
      await expect(option(page, "late-shift")).toHaveCount(0);
      await expect(editor(page)).toContainText("Viewing claude");
    });

    /**
     * Proves: selecting a preset in place preserves the scrolled panel and
     * leaves focus in the list, even with a form or confirmation open.
     *
     * Steps:
     * 1. Enable motion and open the deep link to `mine`. Verify the arrival
     *    flashes, wait for it to clear, then open the Rename form.
     * 2. Scroll the list into view and select `claude-codex`. Check the URL,
     *    editor, row focus, scroll position and absence of an arrival flash.
     * 3. Move to `claude-kimi` with ArrowDown without selecting it, then use
     *    Space and Enter to select the focused rows.
     * 4. Open Delete for `mine` and pick another row. Check that the confirm
     *    closes, focus stays on the row and nothing was written.
     */
    test(`selects presets in place in a scrolled panel (${viewport.name})`, async ({ page }) => {
      const gig = await stubGig(page, { userPresets: { mine: MINE } });
      await stubFabConfig(page);
      await page.setViewportSize(viewport.size);
      await page.emulateMedia({ reducedMotion: "no-preference" });
      await page.goto("/?settings=agents/preset/mine");
      const panel = page.getByRole("tabpanel", { name: "Agents" });
      const list = page.getByRole("listbox", { name: "Presets" });
      const flash = panel.locator(".rk-settings-anchor-flash");

      await expect(editor(page)).toHaveClass(/rk-settings-anchor-flash/);
      await expect(flash).toHaveCount(0);
      await editor(page).getByRole("button", { name: "Rename" }).click();
      await expect(editor(page).getByRole("group", { name: "Rename mine" })).toBeVisible();
      await list.evaluate((node) => node.scrollIntoView({ block: "start" }));
      const scrollTop = await panel.evaluate((node) => node.scrollTop);
      expect(scrollTop).toBeGreaterThan(0);
      await panel.evaluate((node) => {
        const watchFlash = new MutationObserver(() => {
          if (node.querySelector(".rk-settings-anchor-flash")) node.setAttribute("data-selection-flashed", "true");
        });
        watchFlash.observe(node, { attributes: true, attributeFilter: ["class"], childList: true, subtree: true });
      });

      const selected = option(page, "claude-codex");
      await selected.click();
      await expect.poll(() => settingsParam(page)).toBe("agents/preset/claude-codex");
      await expect(editor(page)).toContainText("Viewing claude-codex");
      await expect(editor(page)).toContainText("built-in · read-only");
      await expect(nameForm(page)).toHaveCount(0);
      await expect(selected).toBeFocused();
      expect(await panel.getAttribute("data-selection-flashed")).toBeNull();
      expect(await panel.evaluate((node) => node.scrollTop)).toBe(scrollTop);

      const next = option(page, "claude-kimi");
      await page.keyboard.press("ArrowDown");
      await expect(next).toBeFocused();
      await expect(selected).toHaveAttribute("aria-selected", "true");
      await page.keyboard.press("Space");
      await expect(next).toHaveAttribute("aria-selected", "true");
      await page.keyboard.press("ArrowUp");
      await page.keyboard.press("Enter");
      await expect(selected).toHaveAttribute("aria-selected", "true");

      await option(page, "mine").click();
      await editor(page).getByRole("button", { name: "Delete" }).click();
      const confirm = editor(page).getByRole("alertdialog", { name: "Delete preset" });
      await expect(confirm).toBeVisible();
      await next.click();
      await expect(confirm).toHaveCount(0);
      await expect(next).toBeFocused();
      expect(gig.ops).toEqual([]);
    });
  }

  /**
   * Proves: on a phone, choosing a visible row while a deep-link arrival is
   * moving the panel stops that scroll at the position shown at the click.
   *
   * Steps:
   * 1. Enable motion at 375px, hold the definition and open the `mine` link.
   * 2. Release the definition. While the panel is scrolling and the `claude`
   *    row is visible, click it and capture the panel's offset at that frame.
   * 3. Check the new URL, editor and row focus. After the animation window,
   *    verify the offset is still the captured value and there is no flash.
   */
  test("quiet selection stops a previous arrival mid-scroll on a phone", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await page.setViewportSize({ width: 375, height: 812 });
    await page.emulateMedia({ reducedMotion: "no-preference" });
    const read = gate();
    await page.route(/\/api\/gig\/presets\/show\?name=mine$/, async (route) => {
      await read.promise;
      await route.fallback();
    });

    await page.goto("/?settings=agents/preset/mine");
    const row = option(page, "claude");
    const panel = page.getByRole("tabpanel", { name: "Agents" });
    await expect(row).toBeVisible();
    const atClick = row.evaluate((button) => {
      const panel = button.closest<HTMLElement>('[role="tabpanel"]');
      if (!(button instanceof HTMLButtonElement) || !panel) throw new Error("Preset row is outside the panel");
      // A locator click would wait for the moving row to become stable.
      return new Promise<number>((resolve, reject) => {
        const deadline = performance.now() + 3_000;
        let previous = panel.scrollTop;
        const clickWhileMoving = () => {
          const top = panel.scrollTop;
          const row = button.getBoundingClientRect();
          const viewport = panel.getBoundingClientRect();
          if (top > previous && row.top >= viewport.top && row.bottom <= viewport.bottom &&
              panel.querySelector(".rk-settings-anchor-flash")) {
            button.click();
            resolve(top);
          } else if (performance.now() >= deadline) {
            reject(new Error("No visible list row during the smooth arrival"));
          } else {
            previous = top;
            requestAnimationFrame(clickWhileMoving);
          }
        };
        requestAnimationFrame(clickWhileMoving);
      });
    });
    read.resolve();
    const scrollTop = await atClick;
    expect(scrollTop).toBeGreaterThan(0);
    await expect.poll(() => settingsParam(page)).toBe("agents/preset/claude");
    await expect(editor(page)).toContainText("Viewing claude");
    await expect(row).toBeFocused();
    await expect(panel.locator(".rk-settings-anchor-flash")).toHaveCount(0);
    await page.waitForTimeout(700);
    expect(await panel.evaluate((node) => node.scrollTop)).toBe(scrollTop);
  });

  /**
   * Proves: reselecting the row a deep link already names keeps row focus
   * when the delayed definition publishes its editor anchor.
   *
   * Steps:
   * 1. With motion enabled, open the `mine` link while holding the definition.
   * 2. Click the selected `mine` row and verify the URL and row focus.
   * 3. Release the definition and check Rename is enabled, row focus remains,
   *    and the editor does not flash.
   */
  test("reselecting the showing preset cancels its pending arrival", async ({ page }) => {
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    const read = gate();
    await page.route(/\/api\/gig\/presets\/show\?name=mine$/, async (route) => {
      await read.promise;
      await route.fallback();
    });

    await page.goto("/?settings=agents/preset/mine");
    const row = option(page, "mine");
    const rename = editor(page).getByRole("button", { name: "Rename" });
    try {
      await expect(rename).toBeDisabled();
      await expect(row).toHaveAttribute("aria-selected", "true");
      await row.click();
      await expect(row).toBeFocused();
      expect(settingsParam(page)).toBe("agents/preset/mine");
    } finally {
      read.resolve();
    }
    await expect(rename).toBeEnabled();
    await expect(row).toBeFocused();
    await expect(editor(page)).not.toHaveClass(/rk-settings-anchor-flash/);
  });

  /**
   * Proves: reselecting the source row during a Rename write still opens the
   * renamed preset as a full arrival when the response succeeds.
   *
   * Steps:
   * 1. Open `mine` and submit `renamed` with the write response held.
   * 2. Reselect `mine` and confirm the form closes while its row keeps focus.
   * 3. Release the response and check the new address, selected row, and
   *    arrival focus on the renamed editor's Rename button.
   */
  test("reselecting the source during Rename preserves the completion arrival", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    const write = gate();
    const renameURL = "**/api/gig/presets/rename";
    await page.route(renameURL, async (route) => {
      await write.promise;
      await route.fallback();
    });

    await page.goto("/?settings=agents/preset/mine");
    const rename = editor(page).getByRole("button", { name: "Rename" });
    await rename.click();
    await nameForm(page).getByLabel("Preset name").fill("renamed");
    try {
      await Promise.all([
        page.waitForRequest(renameURL),
        nameForm(page).getByRole("button", { name: "Save" }).click(),
      ]);
      const row = option(page, "mine");
      await expect(row).toHaveAttribute("aria-selected", "true");
      await row.click();
      await expect(nameForm(page)).toHaveCount(0);
      await expect(row).toBeFocused();
    } finally {
      write.resolve();
    }
    await expect.poll(() => settingsParam(page)).toBe("agents/preset/renamed");
    await expect(option(page, "renamed")).toHaveAttribute("aria-selected", "true");
    await expect(editor(page)).toContainText("Editing renamed");
    await expect(rename).toBeFocused();
    expect(gig.ops).toEqual([{ path: "presets/rename", body: { from: "mine", to: "renamed" } }]);
  });

  /**
   * Proves: a built-in preset renders read-only with only Duplicate as custom
   * available, and that is the way to change one: the copy is editable and
   * keeps the built-in preset's extends and roles.
   *
   * Steps:
   * 1. Stub gig; open the Agents tab; open `claude-codex`.
   * 2. Assert the read-only tag and note, the disabled description, Extends
   *    and role controls, and no Rename / Delete.
   * 3. Open Duplicate as custom in the header and press Enter on the
   *    prefilled name; assert the duplicate request carries the built-in
   *    description.
   * 4. Assert the copy is `custom`, its description is editable, Extends reads
   *    claude and its worker CLI reads codex.
   */
  test("a built-in preset is read-only until it is duplicated", async ({ page }) => {
    const gig = await stubGig(page);
    await stubFabConfig(page);
    await openAgentsTab(page);

    await option(page, "claude-codex").click();
    await expect(editor(page)).toContainText("Viewing claude-codex");
    await expect(editor(page)).toContainText("built-in · read-only");
    await expect(editor(page).getByTestId("preset-editor-note")).toHaveText(
      "Built-in presets are read-only. Duplicate this one to change it.",
    );
    await expect(editor(page).getByLabel("Description")).toBeDisabled();
    await expect(editor(page).getByLabel("Extends")).toBeDisabled();
    await expect(editor(page).getByLabel("worker CLI")).toBeDisabled();
    await expect(editor(page).getByRole("button", { name: "Rename" })).toHaveCount(0);
    await expect(editor(page).getByRole("button", { name: "Delete" })).toHaveCount(0);

    await editor(page).getByRole("button", { name: "Duplicate as custom" }).click();
    await expect(editor(page).getByRole("group", { name: "Duplicate claude-codex" }).getByLabel("Preset name")).toHaveValue("claude-codex-copy");
    await page.keyboard.press("Enter");
    await expect(editor(page)).toContainText("Editing claude-codex-copy");
    expect(gig.ops[0]).toEqual({
      path: "presets/duplicate",
      body: { from: "claude-codex", to: "claude-codex-copy", description: "Session on Claude; workers on Codex" },
    });
    await expect(editor(page)).toContainText("custom");
    await expect(editor(page).getByLabel("Description")).toBeEnabled();
    await expect(editor(page).getByLabel("Extends")).toHaveValue("claude");
    await expect(editor(page).getByLabel("worker CLI")).toHaveValue("codex");
  });

  /**
   * Proves: a stale role is visible on load, receives gig's refusal, and can
   * be moved with the keyboard so ordinary field edits work again.
   *
   * Steps:
   * 1. Open an editable preset with an obsolete role and check the row and note.
   * 2. Change a known CLI and check the refusal and unchanged stored preset.
   * 3. Stage Move to fast and activate Apply by keyboard. Check the single put,
   *    the removed row and focus on fast CLI.
   * 4. Edit the description and check that gig saved it.
   */
  test("moves an unknown role to fast using the keyboard", async ({ page }) => {
    const name = LEGACY_PRESET_ROW.name;
    const gig = await stubGig(page, { userPresets: { [name]: LEGACY } });
    await stubFabConfig(page);
    await openAgentsTab(page);
    await option(page, name).click();
    const pane = editor(page);
    const row = pane.getByTestId("unknown-role-row-quick");
    const fast = pane.getByLabel("fast CLI");
    const apply = pane.getByRole("button", { name: "Apply", exact: true });
    await expect(row).toContainText(SAVED_KIMI_MODEL);
    await expect(pane.getByTestId("unknown-roles-note")).toContainText("including rename and duplicate");
    await expect(apply).toBeDisabled();
    expect(gig.ops).toHaveLength(0);

    await fast.selectOption("claude");
    await expect(row.getByRole("alert")).toHaveText(STALE_ROLE_REFUSAL);
    await expect(pane.getByRole("alert")).toHaveCount(1);
    expect(gig.userPreset(name)).toEqual(LEGACY);

    const choice = row.getByLabel("What to do with quick");
    await choice.focus();
    await page.keyboard.press("End");
    await expect(choice).toHaveValue("fast");
    expect(gig.ops).toHaveLength(1);
    await page.keyboard.press("Tab");
    await expect(apply).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(row).toHaveCount(0);
    await expect(fast).toHaveValue("kimi");
    await expect(fast).toBeFocused();
    const repaired = {
      ...LEGACY,
      roles: { worker: { cli: "codex" }, fast: { cli: "kimi", model: SAVED_KIMI_MODEL } },
    };
    expect(gig.ops.slice(1)).toEqual([{ path: "presets/put", body: { name, preset: repaired } }]);

    const description = pane.getByLabel("Description");
    await description.fill("Repaired preset");
    await description.press("Enter");
    await expect.poll(() => gig.userPreset(name)).toEqual({ ...repaired, description: "Repaired preset" });
  });

  /**
   * Proves: a phone user can reach the repair without sideways scrolling,
   * while a read-only preset shows its saved settings and explains them.
   *
   * Steps:
   * 1. Open a read-only repo preset at 375px. Check the row and read-only note.
   * 2. Submit its Duplicate form, then the editable preset's Rename form.
   *    Check gig's message in both forms and that no preset was changed.
   * 3. Check the editable role label, action, note and Apply fit within the
   *    table's visible width at its initial horizontal position.
   * 4. Select Remove and apply. Check the existing fast settings stay saved.
   */
  test("removes an unknown role on a phone and explains it on a read-only preset", async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    const name = LEGACY_PRESET_ROW.name;
    const repo = "repo-stale";
    const gig = await stubGig(page, { userPresets: { [name]: LEGACY }, repoPresets: { [repo]: LEGACY } });
    await stubFabConfig(page);
    await openAgentsTab(page);
    const pane = editor(page);
    const row = pane.getByTestId("unknown-role-row-quick");
    const note = pane.getByTestId("unknown-roles-note");
    const apply = pane.getByRole("button", { name: "Apply", exact: true });
    await option(page, repo).click();
    await expect(row.getByRole("rowheader")).toHaveText("quick (unknown)");
    await expect(note).toHaveText("gig does not know the roles marked (unknown), so their settings are ignored.");
    await expect(row.getByRole("combobox")).toHaveCount(0);
    await expect(apply).toHaveCount(0);

    await pane.getByRole("button", { name: "Duplicate as custom" }).click();
    await nameForm(page).getByLabel("Preset name").press("Enter");
    await expect(nameForm(page).getByRole("alert")).toHaveText(STALE_ROLE_REFUSAL);
    expect(gig.userPreset(`${repo}-copy`)).toBeUndefined();
    await nameForm(page).getByRole("button", { name: "Cancel" }).click();
    await option(page, name).click();
    await pane.getByRole("button", { name: "Rename" }).click();
    await nameForm(page).getByLabel("Preset name").fill("renamed");
    await nameForm(page).getByLabel("Preset name").press("Enter");
    await expect(nameForm(page).getByRole("alert")).toHaveText(STALE_ROLE_REFUSAL);
    expect(gig.userPreset("renamed")).toBeUndefined();
    expect(gig.userPreset(name)).toEqual(LEGACY);
    await nameForm(page).getByRole("button", { name: "Cancel" }).click();

    const choice = row.getByLabel("What to do with quick");
    const wrap = pane.getByTestId("role-table-wrap");
    await expect(wrap).toHaveJSProperty("scrollLeft", 0);
    const bounds = (await wrap.boundingBox())!;
    for (const locator of [row.getByText("quick (unknown)", { exact: true }), choice, note, apply]) {
      const box = (await locator.boundingBox())!;
      expect(box.x).toBeGreaterThanOrEqual(bounds.x);
      expect(box.x + box.width).toBeLessThanOrEqual(bounds.x + bounds.width + 1);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375);

    await choice.selectOption({ label: "Remove" });
    await apply.click();
    await expect(row).toHaveCount(0);
    expect(gig.userPreset(name)?.roles).toEqual({ worker: { cli: "codex" }, fast: { cli: "codex", effort: "low" } });
  });

  /**
   * Proves: the name form refuses a bad name, a reserved or taken one and an
   * empty description inline without sending anything, and Escape closes it.
   *
   * Steps:
   * 1. Stub gig; open the Agents tab; click `+ New preset`.
   * 2. Submit `night shift`, `none` and `claude` (each with a description);
   *    assert each message.
   * 3. Submit a valid name with no description; assert the description
   *    message.
   * 4. Press Escape; assert the form is gone and nothing was sent.
   */
  test("the name form refuses bad input inline and Escape closes it", async ({ page }) => {
    const gig = await stubGig(page);
    await stubFabConfig(page);
    await openAgentsTab(page);

    await page.getByRole("button", { name: "+ New preset" }).click();
    await page.getByLabel("Preset description").fill("A description");
    for (const [name, message] of [
      ["night shift", "Use letters, digits, - and _ only; no spaces."],
      ["none", '"none" is reserved; it means no preset.'],
      ["claude", "A preset named claude already exists."],
    ]) {
      await page.getByLabel("Preset name").fill(name);
      await page.keyboard.press("Enter");
      await expect(nameForm(page).getByRole("alert")).toHaveText(message);
    }
    await page.getByLabel("Preset name").fill("late-shift");
    await page.getByLabel("Preset description").fill("");
    await page.keyboard.press("Enter");
    await expect(nameForm(page).getByRole("alert")).toHaveText(
      "Add a one-line description; it is shown wherever the preset is picked.",
    );

    await page.keyboard.press("Escape");
    await expect(nameForm(page)).toHaveCount(0);
    await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
    expect(gig.ops).toEqual([]);
  });

  /**
   * Proves: the usage note and the Rename form name every binding of a preset
   * — the machine default, a workspace, a group and a tab — and rename is
   * gig's one `mv` request, after which the machine default follows the new
   * name.
   *
   * Steps:
   * 1. Stub gig with `mine` as the machine default; mock a workspace, a group
   *    `dev` and a tab `main` that all use `mine`; open Agents on a terminal
   *    route and select `mine`.
   * 2. Assert the usage note reads the machine default, workspace default,
   *    group dev and tab main.
   * 3. Open Rename in the editor header; check the note names the bindings
   *    and says they follow the new name. Escape, verify focus returns to
   *    Rename, then reopen it and submit `mine-2`.
   * 4. Assert the rename request, the editor on `mine-2` and the machine
   *    default select following it.
   */
  test("rename names the workspace, group and tab bindings", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE }, machineDefault: "mine" });
    await stubFabConfig(page);
    await mockBindings(page, "mine");
    await openAgentsTab(page, `/${SERVER}/1`);
    await option(page, "mine").click();

    const bindings = ["the machine default", "workspace default", "group dev", "tab main"];
    const usage = page.getByTestId("preset-usage-note");
    for (const binding of bindings) await expect(usage).toContainText(binding);

    const renameButton = editor(page).getByRole("button", { name: "Rename" });
    const renameForm = editor(page).getByRole("group", { name: "Rename mine" });
    await renameButton.click();
    for (const binding of bindings) await expect(renameForm).toContainText(binding);
    await expect(renameForm).toContainText("follow the new name");
    await page.keyboard.press("Escape");
    await expect(renameForm).toHaveCount(0);
    await expect(renameButton).toBeFocused();
    await renameButton.click();
    await page.getByLabel("Preset name").fill("mine-2");
    await page.keyboard.press("Enter");
    await expect(editor(page)).toContainText("Editing mine-2");
    expect(gig.ops.at(-1)).toEqual({ path: "presets/rename", body: { from: "mine", to: "mine-2" } });
    await expect(page.getByTestId("agent-preset-select")).toHaveValue("mine-2");
  });

  /**
   * Proves: the Delete confirm names every binding of a preset (machine
   * default, workspace, group, tab) and says they are cleared, and confirming
   * is gig's one `rm` request, after which the machine default is None.
   *
   * Steps:
   * 1. Stub gig with `mine` as the machine default; mock a workspace, a group
   *    `dev` and a tab `main` that all use `mine`; open Agents on a terminal
   *    route and select `mine`.
   * 2. Click Delete; assert the confirm names the four bindings and says they
   *    are cleared.
   * 3. Confirm; assert the delete request, that `mine` is gone from the list
   *    and that the machine default select reads None.
   */
  test("delete names the workspace, group and tab bindings and clears the machine default", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE }, machineDefault: "mine" });
    await stubFabConfig(page);
    await mockBindings(page, "mine");
    await openAgentsTab(page, `/${SERVER}/1`);
    await option(page, "mine").click();

    await editor(page).getByRole("button", { name: "Delete" }).click();
    const confirm = page.getByRole("alertdialog", { name: "Delete preset" });
    for (const binding of ["the machine default", "workspace default", "group dev", "tab main"]) {
      await expect(confirm).toContainText(binding);
    }
    await expect(confirm).toContainText("cleared");
    await confirm.getByRole("button", { name: "Delete" }).click();
    await expect.poll(() => gig.ops.at(-1)?.path).toBe("presets/delete");
    expect(gig.ops.at(-1)).toEqual({ path: "presets/delete", body: { name: "mine" } });
    await expect(option(page, "mine")).toHaveCount(0);
    await expect(page.getByTestId("agent-preset-select")).toHaveValue("");
  });

  /**
   * Proves: with gig missing the tab says so and how to install it, offers no
   * preset controls, and still renders the Dispatch section (fab is
   * installed).
   *
   * Steps:
   * 1. Stub gig as not installed and fab as installed; open the Agents tab.
   * 2. Assert the install line is shown verbatim.
   * 3. Assert the install line sits in a host-marked Presets box without preset controls.
   * 4. Assert the Dispatch section renders its dispatch mode row.
   */
  test("gig missing shows the install line and Dispatch still renders", async ({ page }) => {
    await stubGig(page, { installed: false });
    await stubFabConfig(page);
    await openAgentsTab(page);

    await expect(page.getByTestId("gig-not-installed")).toHaveText(
      "gig isn't installed on this host. Install it with `shll install gig` to manage agent presets here.",
    );
    await expect(page.getByTestId("use-preset-section")).toHaveCount(0);
    await expect(page.getByTestId("presets-section").locator("..")).toHaveAttribute("data-setting-scope", "host");
    await expect(page.getByTestId("agent-preset-select")).toHaveCount(0);
    await expect(page.getByTestId("dispatch-section")).toBeVisible();
    await expect(page.getByTestId("fab-row-dispatch.mode")).toBeVisible();
  });

  /**
   * Proves: a failed gig request keeps its error in the host-marked Presets
   * box with the gig config directory, while Dispatch remains available.
   *
   * Steps:
   * 1. Return HTTP 502 for the gig list, stub fab, and open the Agents tab.
   * 2. Check the alert, config directory and scope on the Presets box.
   * 3. Check that the Dispatch mode row still renders.
   */
  test("a gig list failure stays inside the host-marked Presets box", async ({ page }) => {
    await page.route("**/api/gig/presets", (route) => route.fulfill({ status: 502, body: "gig unavailable" }));
    await stubFabConfig(page);
    await openAgentsTab(page);

    const presets = page.getByRole("region", { name: "Presets" });
    await expect(presets.getByRole("alert")).toBeVisible();
    await expect(presets.getByText("~/.config/gig/")).toBeVisible();
    await expect(presets.locator("..")).toHaveAttribute("data-setting-scope", "host");
    await expect(page.getByTestId("fab-row-dispatch.mode")).toBeVisible();
  });

  /**
   * Proves: with fab missing the Dispatch section shows fab's not-installed
   * line while the gig sections still render and work.
   *
   * Steps:
   * 1. Stub gig as installed and fab as not installed; open the Agents tab.
   * 2. Assert Use a preset and Presets render.
   * 3. Assert the Dispatch section holds fab's not-installed message.
   */
  test("fab missing shows fab's line in Dispatch and the gig sections still render", async ({ page }) => {
    await stubGig(page);
    await stubFabConfig(page, { installed: false });
    await openAgentsTab(page);

    await expect(page.getByTestId("use-preset-section")).toBeVisible();
    await expect(page.getByTestId("presets-section")).toBeVisible();
    await expect(page.getByTestId("dispatch-section").getByTestId("fab-not-installed")).toContainText(
      "fab isn't installed on this host",
    );
    await expect(page.getByTestId("gig-not-installed")).toHaveCount(0);
  });

  /**
   * Proves: the Dispatch section keeps writing fab's `dispatch.*` keys through
   * `/api/fab-config` — choosing a mode sets it with a system provenance chip
   * and a reset link, and reset unsets it — independent of gig.
   *
   * Steps:
   * 1. Stub gig and fab; open the Agents tab.
   * 2. Assert the mode row shows `default` and no reset link.
   * 3. Click the `headless` chip; assert the POST `{"dispatch.mode":
   *    "headless"}`, the chip reads `system` and a reset link appears.
   * 4. Click reset; assert the POST nulls the key and the row is `default`.
   */
  test("Dispatch round-trips dispatch.mode through the fab config", async ({ page }) => {
    await stubGig(page);
    const posts = await stubFabConfig(page);
    await openAgentsTab(page);

    const row = page.getByTestId("fab-row-dispatch.mode");
    await expect(row.getByTestId("provenance-chip")).toHaveText("default");
    await expect(row.getByRole("button", { name: "Reset dispatch.mode" })).toHaveCount(0);

    await row.getByRole("button", { name: "headless" }).click();
    await expect(row.getByRole("button", { name: "headless" })).toHaveAttribute("aria-pressed", "true");
    await expect(row.getByTestId("provenance-chip")).toHaveText("system");
    expect(posts).toEqual([{ "dispatch.mode": "headless" }]);

    await row.getByRole("button", { name: "Reset dispatch.mode" }).click();
    await expect(row.getByTestId("provenance-chip")).toHaveText("default");
    expect(posts[1]).toEqual({ "dispatch.mode": null });
  });

  /**
   * Proves: a registered role gig lists beyond the four shipped ones gets its
   * own row in the editor, in gig's order after the shipped roles.
   *
   * Steps:
   * 1. Stub gig with a registered role `triage`; open the Agents tab.
   * 2. Assert the editor has five role rows, `triage` last.
   */
  test("a registered role appears after the shipped roles", async ({ page }) => {
    await stubGig(page, { registeredRoles: ["triage"] });
    await stubFabConfig(page);
    await openAgentsTab(page);

    const rows = editor(page).getByTestId(/^role-row-/);
    await expect(rows).toHaveCount(5);
    await expect(rows.last()).toHaveAttribute("data-testid", "role-row-triage");
  });

  /**
   * Proves: at 375px the tab fits — the dialog's page never scrolls
   * horizontally and the role table scrolls inside its own wrapper.
   *
   * Steps:
   * 1. Set a 375×812 viewport, stub gig and fab, open the Agents tab.
   * 2. Assert the document has no horizontal overflow.
   * 3. Assert the role table wrapper scrolls horizontally (its scrollWidth
   *    exceeds its clientWidth).
   */
  test("phone width keeps the role table scrolling inside its wrapper", async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await stubGig(page);
    await stubFabConfig(page);
    await openAgentsTab(page);

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    const wrap = page.getByTestId("role-table-wrap");
    await wrap.scrollIntoViewIfNeeded();
    const scrolls = await wrap.evaluate((el) => el.scrollWidth > el.clientWidth);
    expect(scrolls).toBe(true);
  });

  /**
   * Proves: the list sits beside the editor on a desktop viewport and stacks
   * above it on a phone, with no horizontal page scroll.
   *
   * Steps:
   * 1. Stub gig and fab; open the Agents tab at 1280px.
   * 2. Assert the editor starts to the right of the list.
   * 3. Resize to 375px; assert the editor sits below the list, at the list's
   *    left edge, and the page has no horizontal overflow.
   */
  test("the list stacks above the editor on a phone", async ({ page }) => {
    await stubGig(page);
    await stubFabConfig(page);
    await page.setViewportSize({ width: 1280, height: 800 });
    await openAgentsTab(page);

    const list = page.getByRole("listbox", { name: "Presets" });
    const side = async () => ({ list: (await list.boundingBox())!, editor: (await editor(page).boundingBox())! });
    const wide = await side();
    expect(wide.editor.x).toBeGreaterThan(wide.list.x + wide.list.width - 1);

    await page.setViewportSize({ width: 375, height: 812 });
    const narrow = await side();
    expect(narrow.editor.y).toBeGreaterThan(narrow.list.y + narrow.list.height - 1);
    expect(Math.abs(narrow.editor.x - narrow.list.x)).toBeLessThanOrEqual(12);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
  });

  /**
   * Proves: the palette reaches the Presets section: `Settings: New agent
   * preset…` opens the New form focused, and `Settings: Rename agent preset…`
   * offers only your presets (never a built-in one) and opens Rename for the
   * one picked.
   *
   * Steps:
   * 1. Stub gig with one user preset; load `/`; run `Settings: New agent
   *    preset…`.
   * 2. Assert the dialog is on Agents and the name input is focused.
   * 3. Close the dialog; run `Settings: Rename agent preset…`.
   * 4. Assert the sub-step lists `night-shift` but no built-in preset; pick it.
   * 5. Release the Agents load while still holding the preset definition.
   *    Check that the header form is in view and its name input owns focus.
   * 6. Release the definition and verify focus stays on the input and
   *    nothing was written.
   */
  test("palette entries open the New form and a preset's Rename form", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { "night-shift": { description: "Overnight runs" } } });
    await stubFabConfig(page);
    await page.clock.install();
    await page.goto("/");
    let palette = await openPalette(page);
    await palette.fill("Settings: New agent preset");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(page.getByLabel("Preset name")).toBeFocused();

    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);

    const fabGate = gate();
    const definitionGate = gate();
    await page.route("**/api/fab-config", async (route) => {
      await fabGate.promise;
      await route.fallback();
    });
    await page.route("**/api/gig/presets/show?*", async (route) => {
      await definitionGate.promise;
      await route.fallback();
    });
    palette = await openPalette(page);
    await palette.fill("Settings: Rename agent preset");
    await page.keyboard.press("Enter");
    await expect(page.getByRole("option", { name: /^night-shift/ })).toBeVisible({ timeout: 5_000 });
    await expect(page.getByRole("option", { name: /^claude/ })).toHaveCount(0);
    await page.getByRole("option", { name: /^night-shift/ }).click();
    try {
      await expect(page.getByRole("tabpanel", { name: "Agents" }).getByText("Loading…", { exact: true })).toBeVisible();
      await page.clock.pauseAt(new Date(Date.now() + 200));
    } finally {
      fabGate.resolve();
    }
    const form = editor(page).getByRole("group", { name: "Rename night-shift" });
    const input = form.getByRole("textbox", { name: "Preset name" });
    try {
      await expect(input).toHaveValue("night-shift");
      await page.clock.runFor(100);
      await expect(form).toBeInViewport();
      await expect(input).toBeFocused();
    } finally {
      definitionGate.resolve();
    }
    await expect(form.getByText("custom")).toBeVisible();
    await expect(input).toBeFocused();
    expect(gig.ops).toEqual([]);
  });

  /**
   * Proves: the palette action opens Agents with the Machine default select
   * focused once the panel has loaded.
   *
   * Steps:
   * 1. Stub gig and fab; load `/`; run `Settings: Agent preset…`.
   * 2. Assert the dialog is open on the Agents tab.
   * 3. Assert the Machine default select is visible and focused.
   */
  test("the palette action opens Agents with the machine default focused", async ({ page }) => {
    await stubGig(page);
    await stubFabConfig(page);
    await page.goto("/");
    const palette = await openPalette(page);
    await palette.fill("Settings: Agent preset…");
    await page.keyboard.press("Enter");

    await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole("tab", { name: "Agents" })).toHaveAttribute("aria-selected", "true");
    await expect(page.getByTestId("agent-preset-select")).toBeFocused();
  });

  /**
   * Proves: without gig every Settings agent-preset palette entry is hidden,
   * while the `Settings: Agents` tab entry itself stays.
   *
   * Steps:
   * 1. Stub gig as not installed and fab as installed; load `/`.
   * 2. Open the palette and search `Settings: `.
   * 3. Assert `Settings: Agents` is offered.
   * 4. Assert no `Settings:` entry mentions an agent preset.
   */
  test("the Settings agent-preset palette entries are hidden without gig", async ({ page }) => {
    await stubGig(page, { installed: false });
    await stubFabConfig(page);
    await page.goto("/");
    const palette = await openPalette(page);
    await palette.fill("Settings: ");
    await expect(page.getByRole("option", { name: "Settings: Agents" })).toBeVisible({ timeout: 5_000 });
    await expect(page.getByRole("option", { name: /^Settings: .*agent preset/i })).toHaveCount(0);
  });

  /**
   * Proves: a named-preset URL selects that editor, and reload restores the
   * same named place rather than falling back to the first preset.
   *
   * Steps:
   * 1. Stub gig with a user preset `mine` and fab; navigate directly to
   *    `?settings=agents/preset/mine`.
   * 2. Assert `mine` is selected and its editor is open.
   * 3. Reload and assert the same selection, editor, and URL.
   */
  test("a named-preset deep link selects the editor and survives reload", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await page.goto("/?settings=agents/preset/mine");
    await expect(option(page, "mine")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(editor(page)).toContainText("Editing mine");

    await page.reload();
    await expect(option(page, "mine")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(editor(page)).toContainText("Editing mine");
    expect(settingsParam(page)).toBe("agents/preset/mine");
  });

  /**
   * Proves: `agents/presets/new` is a shareable place that opens the New
   * preset form, while cancel returns to the generic list address.
   *
   * Steps:
   * 1. Stub gig and fab; navigate directly to `?settings=agents/presets/new`.
   * 2. Assert the New preset name input is visible and focused.
   * 3. Cancel and assert the form closes and the URL becomes `agents/presets`.
   */
  test("the New-preset address opens the form and Cancel returns to the list", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await page.goto("/?settings=agents/presets/new");
    await expect(page.getByLabel("Preset name")).toBeFocused({ timeout: 10_000 });

    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(nameForm(page)).toHaveCount(0);
    expect(settingsParam(page)).toBe("agents/presets");
  });

  /**
   * Proves: the preset chooser's Manage-presets footer closes the chooser and
   * opens the current preset's editor through the URL, not a pending intent.
   *
   * Steps:
   * 1. Stub gig with `mine`, fab, and streamed bindings; open the tab card's
   *    Agent preset chooser from its row.
   * 2. Click Manage presets and assert the chooser closes, Settings opens on
   *    `agents/preset/mine`, and the `mine` editor renders.
   * 3. Go Back and assert Settings closes.
   */
  test("Manage presets opens the current preset from the chooser and Back closes", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE }, machineDefault: "mine" });
    await stubFabConfig(page);
    await mockBindings(page, "mine");
    await page.goto(`/${SERVER}/1`);
    await page.locator('[data-window-id="@1"]').hover();
    const presetRow = page.getByTestId("row-flyout-agent-preset-action");
    await expect(presetRow).toBeVisible({ timeout: 10_000 });
    await presetRow.click();
    await page.getByRole("button", { name: "Manage presets…" }).click();

    await expect(page.getByRole("radiogroup", { name: "Agent preset for main" })).toHaveCount(0);
    await expect(option(page, "mine")).toHaveAttribute("aria-selected", "true", { timeout: 10_000 });
    await expect(editor(page)).toContainText("Editing mine");
    expect(settingsParam(page)).toBe("agents/preset/mine");

    await page.goBack();
    await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);
  });

  /**
   * Proves: a preset named "new" opens its own editor through its shareable URL.
   *
   * Steps:
   * 1. Seed a preset named "new" and follow the named-preset URL.
   * 2. Assert its editor and selection are visible and the create form is closed.
   */
  test("a preset named new has its own editor address", async ({ page }) => {
    await stubGig(page, { userPresets: { new: MINE } });
    await stubFabConfig(page);
    await page.goto("/?settings=agents/preset/new");
    await expect(option(page, "new")).toHaveAttribute("aria-selected", "true");
    await expect(editor(page)).toContainText("Editing new");
    await expect(nameForm(page)).toHaveCount(0);
  });

  /**
   * Proves: a built-in preset anchor lands on Duplicate as custom, its only action.
   *
   * Steps:
   * 1. Seed gig and open a built-in preset by name.
   * 2. Assert there is no Rename and Duplicate as custom holds focus.
   */
  test("a built-in preset deep link focuses Duplicate as custom", async ({ page }) => {
    await stubGig(page);
    await stubFabConfig(page);
    await page.goto("/?settings=agents/preset/claude");
    await expect(editor(page).getByRole("button", { name: "Rename" })).toHaveCount(0);
    await expect(editor(page).getByRole("button", { name: "Duplicate as custom" })).toBeFocused();
  });

  /**
   * Proves: a missing preset opens a keyboard-reachable list with no selection.
   *
   * Steps:
   * 1. Follow a stale named-preset address and wait for the loaded list.
   * 2. Check focus on its first option and verify no editor or selection.
   * 3. Use ArrowDown and Enter to open another preset with the keyboard.
   */
  test("a missing preset focuses the list without choosing an editor", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await page.goto("/?settings=agents/preset/missing");
    const list = page.getByRole("listbox", { name: "Presets" });
    await expect(list.getByRole("option").first()).toBeFocused();
    await expect(list.getByRole("option", { selected: true })).toHaveCount(0);
    await expect(editor(page)).toHaveCount(0);
    await page.keyboard.press("ArrowDown");
    await expect(list.getByRole("option").nth(1)).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(list.getByRole("option").nth(1)).toHaveAttribute("aria-selected", "true");
    await expect(editor(page)).toBeVisible();
  });

  /**
   * Proves: Delete traps focus and one Escape dismisses only its confirmation.
   *
   * Steps:
   * 1. Open the palette's Delete action and choose "mine".
   * 2. Check default focus on Cancel, Tab to Delete, then Shift+Tab to Cancel.
   * 3. Press Escape once and verify Settings stays open and no write was made.
   */
  test("the palette-driven delete confirm owns Tab and Escape", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await page.goto("/");
    const palette = await openPalette(page);
    await palette.fill("Settings: Delete agent preset");
    await page.getByRole("option", { name: "Settings: Delete agent preset…" }).click();
    await page.getByRole("dialog", { name: "Command palette" }).getByRole("option", { name: /^mine\b/ }).click();

    const confirm = page.getByRole("alertdialog", { name: "Delete preset" });
    const cancel = confirm.getByRole("button", { name: "Cancel" });
    const remove = confirm.getByRole("button", { name: "Delete" });
    await expect(cancel).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(remove).toBeFocused();
    await page.keyboard.press("Shift+Tab");
    await expect(cancel).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(confirm).toHaveCount(0);
    await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
    expect(gig.ops).toEqual([]);
  });

  /**
   * Proves: an armed Delete is dismissed when the palette opens a different preset.
   *
   * Steps:
   * 1. Load "mine" in its editor and open its Delete confirmation.
   * 2. Pick "another" through the palette's Edit agent preset command.
   * 3. Verify the new editor is visible, the confirmation is gone, and gig received no write.
   */
  test("a pending Delete cannot follow navigation to another preset", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE, another: MINE } });
    await stubFabConfig(page);
    await page.goto("/?settings=agents/preset/mine");
    await editor(page).getByRole("button", { name: "Delete" }).click();
    const confirm = page.getByRole("alertdialog", { name: "Delete preset" });
    await expect(confirm).toContainText("mine");

    const palette = await openPalette(page);
    await palette.fill("Settings: Edit agent preset");
    await page.getByRole("option", { name: "Settings: Edit agent preset…" }).click();
    await page.getByRole("dialog", { name: "Command palette" }).getByRole("option", { name: /^another\b/ }).click();
    await expect(editor(page)).toContainText("Editing another");
    await expect(confirm).toHaveCount(0);
    expect(gig.ops).toEqual([]);
  });

  /**
   * Proves: Edit presets closes Spawn agent and matches the palette for selected and inherited presets.
   *
   * Steps:
   * 1. Load a terminal with a group preset and open Spawn agent from the palette.
   * 2. Follow Edit presets with inheritance still selected. Check the dialog closes and the inherited editor opens.
   * 3. Repeat after selecting a different preset in Spawn agent.
   * 4. For each preset, check the palette's Edit agent preset entry reaches the same URL.
   */
  test("Spawn agent's Edit presets matches the selected or inherited palette destination", async ({ page }) => {
    await stubGig(page, { userPresets: { mine: MINE, another: MINE } });
    await stubFabConfig(page);
    await mockBindings(page, "mine");
    await page.route("**/api/riff/presets*", (route) => route.fulfill({ json: {
      agent_presets: [{ name: "mine" }, { name: "another" }],
      agent_preset_inherited: { name: "mine", from: "group" },
    } }));
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab main" })).toBeVisible();
    const spawn = page.getByRole("dialog", { name: "Spawn agent in dev" });
    const settings = page.getByRole("dialog", { name: "Settings" });
    const paletteDialog = page.getByRole("dialog", { name: "Command palette" });
    for (const { selected, name } of [{ selected: "", name: "mine" }, { selected: "another", name: "another" }]) {
      const address = serializeSettingsAddress(agentPresetAddress(name));
      const spawnSearch = await openPalette(page);
      await spawnSearch.fill("Agent: Spawn");
      await paletteDialog.getByRole("option", { name: "Agent: Spawn", exact: true }).click();

      const preset = spawn.getByRole("combobox", { name: "Agent preset" });
      await expect(preset).toHaveValue("");
      if (selected) await preset.selectOption(selected);
      await spawn.getByRole("button", { name: "Edit presets" }).click();
      await expect(spawn).toHaveCount(0);
      await expect.poll(() => settingsParam(page)).toBe(address);
      await expect(editor(page)).toContainText(`Editing ${name}`);
      await settings.getByRole("button", { name: "Close settings" }).click();
      await expect(settings).toHaveCount(0);

      const editSearch = await openPalette(page);
      await editSearch.fill("Settings: Edit agent preset");
      await paletteDialog.getByRole("option", { name: "Settings: Edit agent preset…" }).click();
      await paletteDialog.getByRole("option", { name: new RegExp(`^${name}\\b`) }).click();
      await expect.poll(() => settingsParam(page)).toBe(address);
      await settings.getByRole("button", { name: "Close settings" }).click();
      await expect(settings).toHaveCount(0);
    }
  });

  /**
   * Proves: abandoning a Settings visit before Agents loads discards its Delete action.
   *
   * Steps:
   * 1. Hold the fab response and pick "mine" through the palette's Delete action.
   * 2. Close Settings while Agents still shows Loading.
   * 3. Pick "mine" through Edit agent preset, release fab, and check that only the editor opens.
   */
  test("an abandoned Delete does not carry over while Agents is loading", async ({ page }) => {
    const gig = await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    const fabGate = gate();
    await page.route("**/api/fab-config", async (route) => {
      await fabGate.promise;
      await route.fallback();
    });
    await page.goto("/");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    const pick = async (action: "Delete" | "Edit") => {
      const palette = await openPalette(page);
      await palette.fill(`Settings: ${action} agent preset`);
      await page.getByRole("option", { name: `Settings: ${action} agent preset…` }).click();
      await page.getByRole("dialog", { name: "Command palette" }).getByRole("option", { name: /^mine\b/ }).click();
    };
    try {
      await pick("Delete");
      await expect(dialog.getByText("Loading…", { exact: true })).toBeVisible();
      await dialog.getByRole("button", { name: "Close settings" }).click();
      await expect(dialog).toHaveCount(0);
      await pick("Edit");
      await expect(dialog.getByText("Loading…", { exact: true })).toBeVisible();
    } finally {
      fabGate.resolve();
    }
    await expect(editor(page)).toContainText("Editing mine");
    await expect(dialog.getByRole("alertdialog", { name: "Delete preset" })).toHaveCount(0);
    expect(gig.ops).toEqual([]);
  });

  /**
   * Proves: a successful late Agents load still scrolls to, focuses, and flashes its named preset.
   *
   * Steps:
   * 1. Hold the fab response for 8.7 seconds and open the named preset URL in a short viewport.
   * 2. Hold the preset document and verify Rename is disabled while it loads.
   * 3. Release the document and check the editor flashes, focuses Rename and scrolls into view.
   */
  test("a named preset still receives arrival treatment after a late fab response", async ({ page }) => {
    test.setTimeout(25_000);
    await page.setViewportSize({ width: 1000, height: 380 });
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await stubGig(page, { userPresets: { mine: MINE } });
    await stubFabConfig(page);
    await page.route("**/api/fab-config", async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 8_700));
      await route.fallback();
    });
    const presetGate = gate();
    await page.route(/\/api\/gig\/presets\/show\?name=mine$/, async (route) => {
      await presetGate.promise;
      await route.fallback();
    });
    const place = agentPresetAddress("mine");
    const search = new URLSearchParams({ [SETTINGS_SEARCH_KEY]: serializeSettingsAddress(place) });
    await page.goto(`/?${search}`);
    const panel = page.getByRole("tabpanel", { name: "Agents" });
    await expect(panel.getByText("Loading…", { exact: true })).toBeVisible();
    const rename = editor(page).getByRole("button", { name: "Rename" });
    try {
      await expect(rename).toBeDisabled({ timeout: 12_000 });
    } finally {
      presetGate.resolve();
    }
    const selector = `[data-settings-anchor="${settingsAnchorPath(place)}"]`;
    await page.waitForFunction((anchor) => document.querySelector(anchor)?.classList.contains("rk-settings-anchor-flash"), selector, { timeout: 12_000 });
    await expect(rename).toBeFocused();
    await expect.poll(() => panel.evaluate((element) => element.scrollTop)).toBeGreaterThan(0);
  });

  test.describe("with a touch drawer", () => {
    test.use({ viewport: { width: 375, height: 812 }, hasTouch: true });

    /**
     * Proves: Settings takes focus and replaces the mobile navigation drawer
     * when opened from the gear or the preset chooser.
     *
     * Steps:
     * 1. Open Navigation, click the gear, and verify Settings owns focus.
     * 2. With Settings still open, reopen Navigation and tap the gear: the
     *    gear is a toggle, so Settings closes. Tap it again: Settings reopens,
     *    the drawer closes and Settings regains focus.
     * 3. Reopen Navigation and tap the group's status rail.
     * 4. Follow Manage presets (an in-place request while Settings is open)
     *    and verify the drawer closes and the editor takes focus.
     */
    test("gear and Manage presets dismiss the phone navigation drawer", async ({ page }) => {
      await stubGig(page, { userPresets: { mine: MINE }, machineDefault: "mine" });
      await stubFabConfig(page);
      await mockBindings(page, "mine");
      await page.goto(`/${SERVER}/1`);
      const drawer = page.getByRole("dialog", { name: "Navigation" });
      const nav = page.getByRole("button", { name: "Toggle navigation" });
      const dialog = page.getByRole("dialog", { name: "Settings" });
      const close = dialog.getByRole("button", { name: "Close settings" });
      const gear = page.getByRole("button", { name: "Open settings" });

      await nav.click();
      await expect(drawer).toBeVisible();
      await gear.tap();
      await expect(drawer).toHaveCount(0);
      await expect(close).toBeFocused();

      await nav.tap();
      await expect(drawer).toBeVisible();
      await gear.tap();
      await expect(dialog).toHaveCount(0);
      await gear.tap();
      await expect(drawer).toHaveCount(0);
      await expect(dialog).toBeVisible();
      await expect(close).toBeFocused();

      await nav.click();
      const rail = drawer.locator(`[data-session-row="${SERVER}:dev"]`).getByTestId("status-rail");
      const cardAction = page.getByTestId("row-flyout-agent-preset-action");
      await expect(rail).toBeVisible();
      await expect(async () => {
        if (!await cardAction.isVisible()) await rail.tap({ timeout: 2_000 });
        await expect(cardAction).toBeVisible({ timeout: 750 });
      }).toPass({ timeout: 4_000 });
      await cardAction.tap();
      await page.getByRole("button", { name: "Manage presets…" }).tap();
      await expect(drawer).toHaveCount(0);
      await expect(editor(page)).toContainText("Editing mine");
      await expect(editor(page).getByRole("button", { name: "Rename" })).toBeFocused();
      await close.tap();
    });
  });
});
