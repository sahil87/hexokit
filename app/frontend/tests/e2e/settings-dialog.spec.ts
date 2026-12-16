import { test, expect, type Page } from "@playwright/test";
import { readFileSync, writeFileSync, rmSync } from "node:fs";
import { gotoServerReady, openPalette, resolveWindow, seedStatusBarExpanded } from "./_ready";
import { SETTINGS_PATH } from "./_settings";
import { TMUX_SERVER, createSession, killSession, listWindows } from "./_tmux";
import { serializeSettingsAddress, SETTINGS_PLACES, SETTINGS_SEARCH_KEY } from "../../src/lib/settings-address";

/**
 * Settings dialog — the VS Code-style tabbed preference pane (General /
 * Appearance / Shortcuts, one `role="tablist"`: a left rail ≥480px, a
 * horizontal strip under the title below; riding a stage-filling absolute
 * overlay), mounted once at AppLayout so it opens on every route
 * (server routes AND `/board/$name`, which renders no AppShell), triggered
 * from the command palette and the top-bar gear, with a visible
 * scope strip and per-row storage marks inside Settings, and
 * host-scoped edits persisting through `/api/settings`. These tests prove the
 * intake-level behaviors:
 *   1. palette-open on a server route — General by default (name/SSH/
 *      notifications), Appearance carrying theme/accent/font,
 *   2. palette-open on /board/$name (the AppLayout mount's whole point —
 *      the board route renders no AppShell),
 *   3. top-bar gear open (the gear lives in the top-bar right cluster),
 *   4. a host-scoped edit (instance name) persists through the API.
 *   5. 375px: the horizontal tab strip fits, and the tall Shortcuts panel
 *      scrolls INSIDE the stage overlay.
 *   6. General shows the daemon autostart toggle backed by GET/POST
 *      `/api/daemon/autostart` (route stubbed, never touching the host's
 *      service manager), plus inline remediation when enabling fails.
 *
 * Shared setup: SETTINGS_PATH (from ./_settings) derives from RK_CONFIG_DIR
 * when set — under `just test-e2e` the harness points backend and specs at
 * a per-run temp config root, so the instance-name/auto_name writes through
 * the live API never touch the developer's real file. The `beforeAll`
 * snapshot / `afterAll` verbatim-restore (or delete-if-absent) pattern is
 * KEPT as the fallback for the interactive `just pw` lane, which runs
 * against a `just dev` rig with no RK_CONFIG_DIR — there SETTINGS_PATH is
 * the REAL ~/.config/hexokit/config.yaml and the snapshot still protects
 * it; under the harness the same snapshot/restore is a harmless no-op on
 * the temp file — the board-list-reorder.spec.ts pattern. `beforeAll` also
 * creates an `e2e-settings-<timestamp>` tmux session on `rk-test-e2e` with
 * one named window (`win-a`); `afterAll` kills it. A unique board name and
 * instance name are generated per run so reruns
 * don't collide. `openPaletteSettings` opens the palette through the shared
 * `openPalette` helper, which gates on the palette and retries — a chord
 * reaching a focused xterm is consumed, not merely delayed, so a single long
 * wait on the palette input could never recover. Control-level behavior
 * (input commit/cancel semantics, inline errors, theme selects, font stepper,
 * accent popover, roving-tabindex arrow nav) is exercised by unit tests
 * (`settings-dialog.test.tsx`, `settings-dialog-context.test.tsx`,
 * `instance-name-context.test.tsx`); these e2e tests focus on the mount-point,
 * trigger, layout, and persistence contracts that unit tests can't cover.
 * The current-host link test injects a shell bridge with a host list and
 * writable strip preferences. It uses the regular Chromium viewport.
 */

let settingsSnapshot: Buffer | undefined;
let settingsExisted = false;

const TEST_SESSION = `e2e-settings-${Date.now()}`;
// Board names are constrained to alphanumeric/-/_ — fresh per run.
const BOARD_NAME = `set${Date.now().toString().slice(-6)}`;
const TEST_INSTANCE_NAME = `e2e-name-${Date.now().toString().slice(-6)}`;

async function openPaletteSettings(page: Page) {
  const paletteInput = await openPalette(page);
  await paletteInput.fill("Settings: Open");
  await page.keyboard.press("Enter");
}

async function selectPaletteEntry(page: Page, label: string) {
  const palette = await openPalette(page);
  await palette.fill(label);
  await page.getByRole("option", { name: label, exact: true }).click();
}

function expectDialogOpen(page: Page) {
  return expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible({
    timeout: 10_000,
  });
}

// Read one stored setting from the registry-driven GET /api/settings (null
// when unset).
async function pollSetting(page: Page, key: string): Promise<unknown> {
  const res = await page.request.get("/api/settings");
  const body = (await res.json()) as { settings: Array<{ key: string; value: unknown }> };
  return body.settings.find((e) => e.key === key)?.value ?? null;
}

// Read the stored instance_name from the registry-driven GET /api/settings
// (null when unset).
async function pollInstanceName(page: Page): Promise<string | null> {
  const value = await pollSetting(page, "instance_name");
  return typeof value === "string" ? value : null;
}

test.describe("Settings dialog", () => {
  test.beforeAll(() => {
    // Snapshot the settings file at SETTINGS_PATH before the suite mutates it
    // via POST /api/settings (instance_name key); restored verbatim after.
    // Under `just test-e2e` this is the harness's per-run temp file (no-op
    // protection); under `just pw` it is the developer's REAL config.
    try {
      settingsSnapshot = readFileSync(SETTINGS_PATH);
      settingsExisted = true;
    } catch (err) {
      // Only ENOENT means "no file to restore". Any other read error means
      // the file EXISTS but couldn't be snapshotted — rethrow so afterAll
      // never deletes the developer's real settings on a failed snapshot.
      if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
      settingsSnapshot = undefined;
      settingsExisted = false;
    }

    createSession(TEST_SESSION, { windows: ["win-a"] });
  });

  test.afterAll(() => {
    // Restore the settings snapshot even if tests failed.
    try {
      if (settingsExisted && settingsSnapshot !== undefined) {
        writeFileSync(SETTINGS_PATH, settingsSnapshot);
      } else {
        rmSync(SETTINGS_PATH, { force: true });
      }
    } catch {
      // Best-effort
    }
    killSession(TEST_SESSION);
  });

  /**
   * Proves: the "Settings: Open" palette action opens the single
   * AppLayout-mounted dialog on a server route ON THE GENERAL TAB (the
   * default), the General tab shows its topic-grouped controls (Behaviour,
   * Notifications) without Identity, clicking the Appearance tab reveals its
   * controls (accent color, the inline theme picker — a trigger naming the
   * active theme that opens a search-field popover listing themes with both
   * preferred slots checked — and terminal font), and Escape is layered: with
   * the theme popover open it closes only the popover; a second Escape closes
   * the dialog (keyboard-first contract).
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e` and wait for the Connected indicator.
   * 2. `openPalette` → type `Settings: Open` → Enter.
   * 3. Assert the `Settings` dialog is visible with the General tab
   *    `aria-selected`.
   * 4. Assert the browser scope strip, Behaviour switch, and Notifications topic render,
   *    while Identity (`Instance name` / `SSH host`) is absent from General.
   * 5. Click the Appearance tab; assert the `Host color` swatch radiogroup
   *    and the theme trigger render while the Themes listbox stays hidden
   *    (collapsed at rest); click the trigger and assert the search combobox
   *    and listbox open with exactly two `Current theme` checks (the dark and
   *    light preferred slots); assert the `Increase terminal font` button
   *    renders.
   * 6. Press Escape; assert the theme popover closed while the dialog stayed
   *    open; press Escape again and assert the dialog is gone.
   */
  test("palette opens the dialog on the General tab; the Appearance tab carries the rest (260818-bncw)", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER);

    await openPaletteSettings(page);
    await expectDialogOpen(page);

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("tab", { name: "General" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    const scopes = dialog.getByRole("group", { name: "Where settings are stored" });
    await expect(scopes.getByRole("button")).toHaveCount(2);
    await expect(scopes.getByRole("button", { name: "This browser" })).toBeVisible();
    await expect(dialog.getByRole("region", { name: "Identity" })).toHaveCount(0);
    await expect(dialog.getByLabel("Instance name")).toHaveCount(0);
    await expect(dialog.getByLabel("SSH host")).toHaveCount(0);
    await expect(dialog.getByRole("switch", { name: "Auto-name tabs" })).toBeVisible();
    await expect(dialog.getByRole("region", { name: "Notifications" })).toBeVisible();

    // The Appearance tab has topic groups with their own marks. The theme control is the
    // shared searchable picker (260819-qkow): at rest a trigger names the
    // ACTIVE theme; clicking it opens the search field with the list in a
    // popover, where both preferred slots (dark + light) carry a check.
    await dialog.getByRole("tab", { name: "Appearance" }).click();
    await expect(dialog.getByRole("radiogroup", { name: "Host color" })).toBeVisible();
    const themeTrigger = dialog.getByTestId("theme-picker-trigger");
    await expect(themeTrigger).toBeVisible();
    await expect(dialog.getByRole("listbox", { name: "Themes" })).not.toBeVisible();
    await themeTrigger.click();
    await expect(dialog.getByRole("combobox", { name: "Search themes" })).toBeVisible();
    await expect(dialog.getByRole("listbox", { name: "Themes" })).toBeVisible();
    await expect(dialog.getByLabel("Current theme")).toHaveCount(2);
    await expect(dialog.getByRole("button", { name: "Increase terminal font" })).toBeVisible();

    // Escape is layered: with the theme popover open it closes the POPOVER
    // and the dialog stays; a second Escape closes the dialog (keyboard-first
    // contract).
    await page.keyboard.press("Escape");
    await expect(dialog.getByRole("listbox", { name: "Themes" })).not.toBeVisible();
    await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog", { name: "Settings" })).not.toBeVisible();
  });

  /**
   * Proves: Settings is an absolute stage overlay rather than a centered
   * `max-w-sm` dialog; the ONE tablist markup renders
   * with roving tabindex (the active tab is the list's only Tab stop); each
   * setting is a preference row — a `min-[480px]:grid-cols-[190px_1fr]` grid
   * (label column left, control column right); and the Notifications row
   * renders with a browser scope mark on the
   * General tab with its test-send button and setup-guide link. Status text
   * varies by browser permission state, so only state-independent contents
   * are asserted here (state-by-state behavior is unit-tested).
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e` and wait for the Connected indicator.
   * 2. Open the dialog via the palette (`Settings: Open`).
   * 3. Assert the dialog carries `absolute inset-0 z-30` and not `max-w-sm`.
   * 4. Assert the tablist (`Settings sections`) renders and the General tab
   *    has `tabindex="0"` while Appearance has `tabindex="-1"`.
   * 5. Resolve a representative preference row's closest `.grid` ancestor (`#settings-auto-name`)
   *    and assert its class contains `min-[480px]:grid-cols-[190px_1fr]`.
   * 6. Assert the `Notifications` label, the `Send test notification` button,
   *    and the `Setup & troubleshooting guide` link (notifications doc, new
   *    tab) are visible.
   * 7. Press Escape; assert the dialog is gone.
   */
  test("stage-overlay preference-pane layout with the Notifications row", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER);

    await openPaletteSettings(page);
    await expectDialogOpen(page);
    const dialog = page.getByRole("dialog", { name: "Settings" });

    // The overlay fills the stage rather than sharing Dialog's centered card.
    await expect(dialog).toHaveClass(/absolute inset-0 z-30/);
    await expect(dialog).not.toHaveClass(/max-w-sm/);

    // One tablist markup — the desktop left rail (a vertical tablist at this
    // viewport) with roving tabindex (the active tab is the one Tab stop).
    const tablist = dialog.getByRole("tablist", { name: "Settings sections" });
    await expect(tablist).toBeVisible();
    await expect(tablist.getByRole("tab", { name: "General" })).toHaveAttribute("tabindex", "0");
    await expect(tablist.getByRole("tab", { name: "Appearance" })).toHaveAttribute(
      "tabindex",
      "-1",
    );

    // Preference-row grid: each setting is a `190px 1fr` two-column grid at
    // desktop width (label column left, control column right — one vertical
    // rule). Checked on a representative row (Auto-name tabs).
    const rowClass = await dialog
      .locator("#settings-auto-name")
      .evaluate((el) => el.closest(".grid")?.className ?? "");
    expect(rowClass).toContain("min-[480px]:grid-cols-[190px_1fr]");

    // Notifications row (moved from the retired top-bar bell) lives under the
    // This-device scope on the General tab: label, subscribed-gated test
    // button, and the setup guide link. Status text varies by browser
    // permission state, so only the state-independent contents are asserted.
    await expect(dialog.getByRole("region", { name: "Notifications" })).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Send test notification" })).toBeVisible();
    const guide = dialog.getByRole("link", { name: /Setup & troubleshooting guide/ });
    await expect(guide).toBeVisible();
    await expect(guide).toHaveAttribute("href", /docs\/site\/notifications\.md/);
    await expect(guide).toHaveAttribute("target", "_blank");

    await page.keyboard.press("Escape");
    await expect(dialog).not.toBeVisible();
  });

  /**
   * Proves: on a short mobile viewport the stage overlay does not clip: the
   * panel's border box fits entirely inside the viewport; the SAME
   * tablist markup renders as the horizontal strip under the title with all
   * three tabs reachable; the page gains no horizontal overflow; and the tall
   * Shortcuts tab's PANEL (not the dialog) is the scroll container
   * (`scrollHeight > clientHeight` on the tabpanel), with its last element
   * (the reset-all footer) reachable by scrolling within it. The `Connected`
   * readiness gate is deliberately not used — at a mobile viewport the
   * sidebar (which hosts the dot) is an unmounted drawer, so the top-bar
   * chevron is the readiness signal.
   *
   * Steps:
   * 1. Set the viewport to 375×667 and navigate to `/rk-test-e2e`; wait for
   *    the top-bar `More controls` chevron.
   * 2. Open the dialog via the palette (`Settings: Open`).
   * 3. Assert the dialog `boundingBox()` lies fully within
   *    `[0,0]–[375,667]`.
   * 4. Assert all three tabs (General / Appearance / Shortcuts) are visible
   *    in the strip, and `document.documentElement` has no horizontal
   *    overflow.
   * 5. Click the Shortcuts tab; assert `settings-shortcuts-panel` is visible
   *    and the tabpanel's `scrollHeight > clientHeight`.
   * 6. `scrollIntoViewIfNeeded()` the `reset all` button; assert it is
   *    visible and its box sits inside the viewport.
   */
  test("short viewport (375x667): the tab strip fits and the tall Shortcuts panel scrolls internally", async ({ page }) => {
    // Each tab panel owns its own scroll, so a tall tab scrolls inside the
    // stage overlay instead of clipping off-screen with no scroll path.
    await page.setViewportSize({ width: 375, height: 667 });
    await page.goto(`/${TMUX_SERVER}`);
    // No [aria-label='Connected'] gate here: the dot lives in the sidebar
    // footer, and at a mobile viewport the drawer (and dot) is unmounted.
    // The top-bar chevron is the readiness signal instead.
    await expect(page.getByRole("button", { name: "More controls" })).toBeVisible({
      timeout: 10_000,
    });

    await openPaletteSettings(page);
    await expectDialogOpen(page);
    const dialog = page.getByRole("dialog", { name: "Settings" });

    // Geometry: the panel's border box fits entirely inside the viewport.
    const box = await dialog.boundingBox();
    expect(box).toBeTruthy();
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.y).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(375);
    expect(box!.y + box!.height).toBeLessThanOrEqual(667);

    // The same tablist markup is the horizontal strip under the title at
    // <480px — all three tabs reachable.
    for (const label of ["General", "Appearance", "Shortcuts"]) {
      await expect(dialog.getByRole("tab", { name: label })).toBeVisible();
    }
    // … and the page itself never gains horizontal overflow.
    const pageOverflow = await page.evaluate(
      () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
    );
    expect(pageOverflow).toBe(false);

    // The Shortcuts tab is the tall panel: its TAB PANEL (not the dialog)
    // overflows and scrolls, and its last element (the reset-all footer) is
    // reachable by scrolling within it.
    await dialog.getByRole("tab", { name: "Shortcuts" }).click();
    await expect(page.getByTestId("settings-shortcuts-panel")).toBeVisible();
    const tabpanel = dialog.getByRole("tabpanel");
    const overflows = await tabpanel.evaluate((el) => el.scrollHeight > el.clientHeight);
    expect(overflows).toBe(true);
    const resetAll = dialog.getByRole("button", { name: "reset all" });
    await resetAll.scrollIntoViewIfNeeded();
    await expect(resetAll).toBeVisible();
    const resetBox = await resetAll.boundingBox();
    expect(resetBox).toBeTruthy();
    expect(resetBox!.y).toBeGreaterThanOrEqual(0);
    expect(resetBox!.y + resetBox!.height).toBeLessThanOrEqual(667);
  });

  /**
   * Proves: at 375px the browser scope strip is a single row with accessible
   * descriptions. Keyboard spotlight follows the viewer across tabs and
   * dims rows without disabling them, even on the stacked layout.
   *
   * Steps:
   * 1. Set a narrow viewport and reduced motion, and open Settings on General.
   * 2. Check that the scope buttons share a horizontal row and retain their descriptions.
   * 3. Tab to the local scope and press Space. Check the host row is dimmed with a gutter and remains editable.
   * 4. Switch to Appearance and confirm a local row stays visible. Press Enter to clear the spotlight.
   */
  test("browser scope spotlight is keyboard operable on narrow screens", async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 667 });
    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto(`/${TMUX_SERVER}?settings=general`);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    const strip = dialog.getByRole("group", { name: "Where settings are stored" });
    const host = strip.getByRole("button", { name: /this host/ });
    const local = strip.getByRole("button", { name: "This browser" });
    await expect(local).toHaveAccessibleDescription(/saved in this browser for .+ · not shared/);
    const hostBox = await host.boundingBox();
    const localBox = await local.boundingBox();
    expect(hostBox?.y).toBe(localBox?.y);
    expect(localBox?.x).toBeGreaterThan(hostBox!.x);

    await host.focus();
    await page.keyboard.press("Tab");
    await expect(local).toBeFocused();
    await page.keyboard.press("Space");
    await expect(local).toHaveAttribute("aria-pressed", "true");
    const switchControl = dialog.getByRole("switch", { name: "Auto-name tabs" });
    const row = dialog.getByRole("region", { name: "Behaviour" }).locator("[data-setting-scope]").first();
    await expect(row).toHaveCSS("opacity", "0.28");
    await expect(row).toHaveCSS("padding-left", "22px");
    await expect(row).toHaveCSS("transition-property", "none");
    await expect(switchControl).toBeEnabled();

    await dialog.getByRole("tab", { name: "Appearance" }).click();
    await expect(dialog.locator("[data-setting-scope=local]").first()).toHaveCSS("opacity", "1");
    await expect(dialog.locator("[data-setting-scope=host]").first()).toHaveCSS("opacity", "0.28");
    await local.focus();
    await page.keyboard.press("Enter");
    await expect(local).toHaveAttribute("aria-pressed", "false");
    await expect(dialog.locator("[data-setting-scope=host]").first()).toHaveCSS("opacity", "1");
  });

  /**
   * Proves: the dialog is reachable on the board route — the whole point of
   * the AppLayout mount, since `/board/$name` does not render AppShell and
   * mounts its own palette (`boardRouteActions`) — and the BOARD shell's
   * `shortcuts-overlay` chord handler resolves the same layout-global entry:
   * ⇧Ctrl+/ switches the open dialog to the Shortcuts tab and re-firing
   * closes it. On the sessionless board route the macro add flow stays gated
   * off and the TMUX section renders its "No workspace running" empty
   * state.
   *
   * Steps:
   * 1. Read `win-a`'s `#{window_id}` via `tmux list-windows -F` and
   *    `POST /api/boards/<name>/pin` so the board exists.
   * 2. Navigate to `/board/<name>` (`domcontentloaded`); wait for the `win-a`
   *    pane header.
   * 3. `openPalette` → type `Settings: Open` → Enter.
   * 4. Assert the `Settings` dialog is visible with both scope sections.
   * 5. Press Shift+Ctrl+/ → the dialog stays open on the Shortcuts tab
   *    (`settings-shortcuts-panel` visible); assert the add-flow button is
   *    absent and the TMUX empty state renders.
   * 6. Press Shift+Ctrl+/ again → the dialog closes.
   * 7. Finally: `POST /api/boards/<name>/unpin` so the board does not outlive
   *    the run.
   */
  test("palette opens the same dialog on /board/$name (no AppShell there)", async ({ page }) => {
    test.setTimeout(30_000);
    // Pin win-a via the API so the board exists (the deterministic path the
    // boards-pin-flow spec established).
    const winId = listWindows(TEST_SESSION).find((w) => w.name === "win-a")?.windowId;
    expect(winId).toBeTruthy();
    const pinRes = await page.request.post(`/api/boards/${BOARD_NAME}/pin`, {
      data: { server: TMUX_SERVER, windowId: winId },
    });
    expect(pinRes.ok()).toBeTruthy();

    try {
      await page.goto(`/board/${BOARD_NAME}`, { waitUntil: "domcontentloaded" });
      await expect(page.getByText("win-a").first()).toBeVisible({ timeout: 10_000 });

      await openPaletteSettings(page);
      await expectDialogOpen(page);
      const dialog = page.getByRole("dialog", { name: "Settings" });
      await expect(dialog.getByRole("button", { name: "This browser" })).toBeVisible();
      await expect(dialog.getByRole("region", { name: "Behaviour" })).toBeVisible();

      // The board shell's `shortcuts-overlay` chord handler resolves the same
      // global entry: ⇧Ctrl+/ switches the open dialog to the Shortcuts tab
      // here too, and re-firing closes (260818-bncw three-state toggle).
      await page.keyboard.press("Shift+Control+Slash");
      await expect(dialog.getByRole("tab", { name: "Shortcuts" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
      await expect(page.getByTestId("settings-shortcuts-panel")).toBeVisible();
      // Board route: no session context — the add flow stays gated off and
      // the TMUX section renders its empty state, not a crash/spinner.
      await expect(
        page.getByText("+ bind a key to a palette action or riff preset…"),
      ).toHaveCount(0);
      await expect(page.getByTestId("tmux-section").getByText("No workspace running")).toBeVisible();
      await page.keyboard.press("Shift+Control+Slash");
      await expect(dialog).toHaveCount(0);
    } finally {
      // Unpin so the board (and its _rk-pin-* session) does not outlive the run.
      await page.request
        .post(`/api/boards/${BOARD_NAME}/unpin`, {
          data: { server: TMUX_SERVER, windowId: winId },
        })
        .catch(() => {});
    }
  });

  /**
   * Proves: the top-bar right-cluster gear is a working trigger on server
   * routes, named by `aria-label` + the tier-1 `Tip` system — it carries NO
   * native `title=` attribute.
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e` and wait for the Connected indicator.
   * 2. Locate the `Open settings` button (the in-bar top-bar gear); assert it
   *    is visible and has no `title` attribute.
   * 3. Click it; assert the `Settings` dialog is visible.
   */
  test("top-bar gear opens the dialog (Tip-named, no native title)", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER);

    // The gear is a top-bar right-cluster chip since 260812-d1at (in-bar at
    // the default desktop viewport; the aria-hidden fit probe copy is excluded
    // from role queries, so this resolves the in-bar chip).
    const gear = page.getByRole("button", { name: "Open settings" });
    await expect(gear).toBeVisible({ timeout: 10_000 });
    // Tip system: no native title attribute on the gear.
    await expect(gear).not.toHaveAttribute("title");

    await gear.click();
    await expectDialogOpen(page);
  });

  /**
   * Proves: the top-bar gear is a toggle — while Settings is open (gear
   * latched), clicking it again closes the overlay, removes the `settings`
   * search key, and leaves focus on the gear.
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e`; click the gear; assert Settings is open,
   *    the gear is pressed, and the URL carries `settings=general`.
   * 2. Click the gear again; assert the overlay is gone, the gear is no longer
   *    pressed, the URL has no `settings` key, and the gear holds focus.
   */
  test("clicking the top-bar gear again closes Settings", async ({ page }) => {
    await seedStatusBarExpanded(page);
    await gotoServerReady(page, TMUX_SERVER);
    const gear = page.getByRole("button", { name: "Open settings" });
    await expect(gear).toBeVisible({ timeout: 10_000 });

    await gear.click();
    await expectDialogOpen(page);
    await expect(gear).toHaveAttribute("aria-pressed", "true");
    expect(new URL(page.url()).searchParams.get("settings")).toBe("general");

    await gear.click();
    await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);
    await expect(gear).toHaveAttribute("aria-pressed", "false");
    expect(new URL(page.url()).searchParams.has("settings")).toBe(false);
    await expect(gear).toBeFocused();
  });

  /**
   * Proves: a This-host edit round-trips through the live backend: committing
   * the Name field in the Hosts self-row `Edit` modal POSTs `/api/settings`
   * (the `instance_name` key), the stored setting reflects the value, the
   * status bar's host segment prefers the override live (no reload), and
   * clearing the field clears the setting.
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e`; open the dialog via the top-bar gear and switch to `Hosts`.
   * 2. Open `Edit` on `self-host-row`, fill the Name input with the unique test name, and click Save.
   * 3. Poll `GET /api/settings` until its `instance_name` entry carries the test name.
   * 4. Assert the status bar's host segment (`status-bar-host`) shows the test name.
   * 5. Open `Edit` on `self-host-row` again, clear the Name input, and click Save.
   * 6. Poll `GET /api/settings` until its `instance_name` entry returns `null`.
   */
  test("editing the instance name persists a host-scoped value (and clears)", async ({ page }) => {
    await seedStatusBarExpanded(page);
    await gotoServerReady(page, TMUX_SERVER);

    await page.getByRole("button", { name: "Open settings" }).click();
    await expectDialogOpen(page);
    await page.getByRole("tab", { name: "Hosts" }).click();

    const selfRow = page.getByTestId("self-host-row");
    await selfRow.getByRole("button", { name: "Edit" }).click();
    const editDialog = page.getByRole("dialog", { name: "Edit host" });
    await editDialog.getByRole("textbox", { name: "Name" }).fill(TEST_INSTANCE_NAME);
    await editDialog.getByRole("button", { name: "Save" }).click();

    // The commit POSTs to the host — the stored setting is the contract.
    await expect
      .poll(
        async () => {
          const name = await pollInstanceName(page);
          return name;
        },
        { timeout: 5_000 },
      )
      .toBe(TEST_INSTANCE_NAME);

    // The status bar's host segment prefers the override, live (no reload) —
    // the desktop home for the hostname since the HOST panel went drawer-only
    // (260814-ldbs; the drawer panel keeps the same live behavior on mobile).
    await expect(
      page.getByTestId("status-bar-host").getByText(TEST_INSTANCE_NAME),
    ).toBeVisible({ timeout: 5_000 });

    // Clearing the field clears the setting.
    await selfRow.getByRole("button", { name: "Edit" }).click();
    const editDialog2 = page.getByRole("dialog", { name: "Edit host" });
    await editDialog2.getByRole("textbox", { name: "Name" }).fill("");
    await editDialog2.getByRole("button", { name: "Save" }).click();
    await expect
      .poll(
        async () => {
          const name = await pollInstanceName(page);
          return name;
        },
        { timeout: 5_000 },
      )
      .toBeNull();
  });

  /**
   * Proves: the fourth tab is the registry-driven everything-table,
   * palette-reachable via the `Settings: All` deep-link: its search is a
   * substring filter that hides emptied category headers; the
   * `requires restart` badge is driven by the GET payload's `live` flag
   * (visible on `log_level`, absent on `auto_name` now that it is live); and
   * a table write — toggling `auto_name` — persists through
   * `POST /api/settings`, verified by polling `GET /api/settings` both
   * directions. `$HOME` is not isolated in e2e, so the write lands in the
   * developer's real config.yaml — the suite's beforeAll/afterAll
   * snapshot/restore covers it byte-identically.
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e` and wait for the Connected indicator.
   * 2. `openPalette` → type `Settings: All` → Enter; assert the dialog opens with
   *    the All settings tab `aria-selected` and `settings-all-panel` visible.
   * 3. Fill the search field with `log`; assert `setting-row-log_level` stays
   *    visible, `setting-row-auto_name` is gone, and the emptied `Behavior`
   *    category header hides.
   * 4. Assert `restart-badge-log_level` is visible while
   *    `restart-badge-auto_name` does not exist.
   * 5. Search `auto_name`; read the row switch's `aria-checked` as the
   *    initial value, click it, and poll `GET /api/settings` until the stored
   *    `auto_name` equals the negation.
   * 6. Click the switch back and poll `GET /api/settings` until the stored
   *    value round-trips to the initial one (afterAll restores the raw config
   *    bytes regardless).
   */
  test("the All-settings tab toggles auto_name through the live API, with live-driven restart badges (260823-5r41)", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER);

    // The All-settings tab is the registry-driven table: open it via the
    // "Settings: All" palette deep-link (openSettings("all")).
    const paletteInput = await openPalette(page);
    await paletteInput.fill("Settings: All");
    await page.keyboard.press("Enter");
    await expectDialogOpen(page);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("tab", { name: "All settings" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    const panel = page.getByTestId("settings-all-panel");
    await expect(panel).toBeVisible();

    // Search is a substring filter over key/description/category; emptied
    // category headers hide (Advanced keeps only log_level).
    await panel.getByRole("searchbox", { name: "Search settings" }).fill("log");
    await expect(panel.getByTestId("setting-row-log_level")).toBeVisible();
    await expect(panel.getByTestId("setting-row-auto_name")).toHaveCount(0);
    await expect(panel.getByText("Behavior", { exact: true })).toHaveCount(0);

    // The "requires restart" badge rides the GET payload's live flag:
    // log_level (live:false) carries it, auto_name (live:true since this
    // change) does not.
    await expect(panel.getByTestId("restart-badge-log_level")).toBeVisible();
    await expect(panel.getByTestId("restart-badge-auto_name")).toHaveCount(0);

    // Toggle auto_name in the table and assert persistence through GET.
    await panel.getByRole("searchbox", { name: "Search settings" }).fill("auto_name");
    const toggle = panel.getByTestId("setting-row-auto_name").getByRole("switch", {
      name: "auto_name",
    });
    const initial = (await toggle.getAttribute("aria-checked")) === "true";
    await toggle.click();
    await expect
      .poll(() => pollSetting(page, "auto_name"), { timeout: 5_000 })
      .toBe(!initial);

    // Restore the prior value so a failed-after-this-point run leaves
    // config.yaml with only a committed toggle for the afterAll snapshot
    // restore to cover (it restores the raw bytes verbatim regardless).
    await toggle.click();
    await expect
      .poll(() => pollSetting(page, "auto_name"), { timeout: 5_000 })
      .toBe(initial);
  });

  /**
   * Proves: the General tab's curated `Easter eggs` switch (Behaviour,
   * directly after Auto-name tabs) persists through the live API: clicking it
   * POSTs the negation of its current value which `GET /api/settings` then
   * serves back, and clicking again round-trips to the initial value. The
   * initial `aria-checked` is read, not assumed — interactive `just pw` runs
   * against the developer's real config, which may already carry
   * `easter_eggs: false`. The restore runs in a `finally` so the per-run
   * config root is left as found even on failure.
   *
   * Steps:
   * 1. Navigate to `/rk-test-e2e` and wait for the Connected indicator.
   * 2. Open the dialog via the top-bar gear; assert the General tab is
   *    selected and read the `Easter eggs` switch's `aria-checked` as the
   *    initial value.
   * 3. Click the switch; poll `GET /api/settings` until its `easter_eggs`
   *    entry reads the negation.
   * 4. Finally: if the switch moved, click it back and poll
   *    `GET /api/settings` until the entry reads the initial value again.
   */
  test("the General tab's Easter eggs switch persists through the live API (and restores)", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER);

    await page.getByRole("button", { name: "Open settings" }).click();
    await expectDialogOpen(page);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("tab", { name: "General" })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    const toggle = dialog.locator("#settings-easter-eggs");
    const initial = (await toggle.getAttribute("aria-checked")) === "true";

    try {
      await toggle.click();
      await expect
        .poll(() => pollSetting(page, "easter_eggs"), { timeout: 5_000 })
        .toBe(!initial);
    } finally {
      // Restore the prior value so the run leaves the config root as found.
      if ((await toggle.getAttribute("aria-checked")) === (initial ? "false" : "true")) {
        await toggle.click();
        await expect
          .poll(() => pollSetting(page, "easter_eggs"), { timeout: 5_000 })
          .toBe(initial);
      }
    }
  });

  /**
   * Proves: Settings → General → Daemon renders an interactive autostart
   * switch backed by GET/POST `/api/daemon/autostart` that turns autostart on
   * and off on supported hosts, and surfaces inline copyable remediation when
   * enabling fails (e.g., Linux lingering requiring interactive sudo).
   * `/api/daemon/autostart` is stubbed via `page.route` so the test never
   * depends on (or touches) the host's systemd/launchd state.
   *
   * Steps:
   * 1. Stub GET and POST `/api/daemon/autostart` starting at Linux `off`;
   *    navigate to `/rk-test-e2e` and wait for Connected.
   * 2. Open Settings via the top-bar gear; assert General is selected and the
   *    Daemon autostart switch starts unchecked with state `off`.
   * 3. Click the switch; assert POST `{ enabled: true }` flips the switch to
   *    checked and updates the state text to `on (boot)`.
   * 4. Click the switch again; assert POST `{ enabled: false }` flips it back
   *    to unchecked (`off`).
   * 5. Configure the next POST to fail with a lingering sudo error, click the
   *    switch, and assert the switch stays unchecked while the inline alert
   *    and copyable `sudo loginctl enable-linger` command appear.
   */
  test("General toggles daemon autostart and shows inline remediation on failure", async ({ page }) => {
    let enabled = false;
    let failNextEnable = false;
    await page.route("**/api/daemon/autostart", async (route) => {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON() as { enabled: boolean };
        if (body.enabled && failNextEnable) {
          await route.fulfill({
            status: 500,
            json: {
              error:
                "daemon autostart: could not enable lingering for tester\nRun this, then re-run 'xk daemon autostart on':\n  sudo loginctl enable-linger tester",
            },
          });
          return;
        }
        enabled = body.enabled;
      }
      await route.fulfill({
        json: enabled
          ? {
              supported: true,
              summary: "on (boot)",
              status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
            }
          : {
              supported: true,
              summary: "off",
              status: { platform: "linux", registered: false, enabled: false, starts_at: "", linger: false, stale: false },
            },
      });
    });
    await gotoServerReady(page, TMUX_SERVER);
    await page.getByRole("button", { name: "Open settings" }).click();
    await expectDialogOpen(page);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");

    const row = dialog.getByTestId("settings-daemon-autostart");
    const toggle = row.getByRole("switch", { name: "Daemon autostart" });
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await expect(dialog.getByTestId("settings-daemon-autostart-state")).toHaveText("off");
    await expect(dialog.getByText(/enables lingering for your user/)).toBeVisible();

    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "true");
    await expect(dialog.getByTestId("settings-daemon-autostart-state")).toHaveText("on (boot)");

    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await expect(dialog.getByTestId("settings-daemon-autostart-state")).toHaveText("off");

    failNextEnable = true;
    await toggle.click();
    await expect(toggle).toHaveAttribute("aria-checked", "false");
    await expect(row.getByRole("alert")).toContainText("could not enable lingering for tester");
    await expect(row.getByRole("button", { name: "Copy sudo loginctl enable-linger tester" })).toBeVisible();
    await expect(row.getByRole("button", { name: "Copy xk daemon autostart on" })).toBeVisible();
  });

  /**
   * Proves: Settings → General → Daemon renders the `Autorestore on system
   * restart` row disabled with helper text while Daemon autostart is off,
   * enables it when Daemon autostart turns on (Linux `on (boot)`), persists
   * `daemon.autorestore` through `/api/settings`, and preserves the stored
   * preference without clearing it when Daemon autostart turns back off.
   *
   * Steps:
   * 1. Stub GET and POST `/api/daemon/autostart` starting at Linux `off`;
   *    navigate to `/rk-test-e2e` and open Settings via the top-bar gear.
   * 2. Assert `settings-daemon-autorestore-toggle` is disabled, `aria-checked`
   *    is `false`, and `"Requires Daemon autostart to be enabled."` is visible.
   * 3. Click `Daemon autostart` to turn it on (`on (boot)`); assert the
   *    autorestore switch becomes enabled and the helper note disappears.
   * 4. Click the autorestore switch; poll `GET /api/settings` until
   *    `daemon.autorestore` is `true` and assert `aria-checked="true"`.
   * 5. Click `Daemon autostart` to turn it off; assert the autorestore switch
   *    disables while keeping `aria-checked="true"` and `daemon.autorestore`
   *    remains `true` in `GET /api/settings`.
   * 6. Finally: turn autostart back on and reset `daemon.autorestore` to
   *    `false` so the config root stays clean.
   */
  test("General gates Autorestore on system restart on Daemon autostart and preserves stored preference", async ({ page }) => {
    test.setTimeout(30_000);
    let autostartEnabled = false;
    await page.route("**/api/daemon/autostart", async (route) => {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON() as { enabled: boolean };
        autostartEnabled = body.enabled;
      }
      await route.fulfill({
        json: autostartEnabled
          ? {
              supported: true,
              summary: "on (boot)",
              status: { platform: "linux", registered: true, enabled: true, starts_at: "boot", linger: true, stale: false },
            }
          : {
              supported: true,
              summary: "off",
              status: { platform: "linux", registered: false, enabled: false, starts_at: "", linger: false, stale: false },
            },
      });
    });

    await gotoServerReady(page, TMUX_SERVER);
    await page.getByRole("button", { name: "Open settings" }).click();
    await expectDialogOpen(page);
    const dialog = page.getByRole("dialog", { name: "Settings" });

    const autostartToggle = dialog.getByTestId("settings-daemon-autostart").getByRole("switch", { name: "Daemon autostart" });
    const autorestoreRow = dialog.getByTestId("settings-daemon-autorestore");
    const autorestoreToggle = dialog.getByTestId("settings-daemon-autorestore-toggle");

    const initialStored = (await pollSetting(page, "daemon.autorestore")) === true;

    try {
      await expect(autostartToggle).toHaveAttribute("aria-checked", "false");
      await expect(autorestoreToggle).toBeDisabled();
      await expect(autorestoreToggle).toHaveAttribute("aria-checked", String(initialStored));
      await expect(autorestoreRow).toContainText("Requires Daemon autostart to be enabled.");

      await autostartToggle.click();
      await expect(autostartToggle).toHaveAttribute("aria-checked", "true");
      await expect(autorestoreToggle).toBeEnabled();
      await expect(autorestoreRow).not.toContainText("Requires Daemon autostart to be enabled.");

      if (initialStored) {
        await autorestoreToggle.click();
        await expect.poll(() => pollSetting(page, "daemon.autorestore"), { timeout: 5_000 }).toBe(false);
      }
      await autorestoreToggle.click();
      await expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");
      await expect.poll(() => pollSetting(page, "daemon.autorestore"), { timeout: 5_000 }).toBe(true);

      await autostartToggle.click();
      await expect(autostartToggle).toHaveAttribute("aria-checked", "false");
      await expect(autorestoreToggle).toBeDisabled();
      await expect(autorestoreToggle).toHaveAttribute("aria-checked", "true");
      await expect(autorestoreRow).toContainText("Requires Daemon autostart to be enabled.");
      expect(await pollSetting(page, "daemon.autorestore")).toBe(true);
    } finally {
      await page.request
        .post("/api/settings", { data: { "daemon.autorestore": initialStored } })
        .catch(() => {});
    }
  });

  /**
   * Proves: opening pushes the settings search entry so Back closes the
   * overlay, while a direct deep link resolves its row and survives reload.
   *
   * Steps:
   * 1. Navigate to the workspace, open the gear, and assert General plus the
   *    gear's pressed state.
   * 2. Go Back and assert the overlay and `settings` search key are gone.
   * 3. Navigate directly to `?settings=appearance/host-color`; assert the
   *    Appearance row is visible and focused within the host-color grid.
   * 4. Reload and assert the same address and row remain.
   */
  test("Back closes a pushed open, and a deep link resolves and survives reload", async ({ page }) => {
    await gotoServerReady(page, TMUX_SERVER);
    const gear = page.getByRole("button", { name: "Open settings" });
    await gear.click();
    await expectDialogOpen(page);
    await expect(gear).toHaveAttribute("aria-pressed", "true");

    await page.goBack();
    await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);
    expect(page.url()).not.toContain("settings=");

    await page.goto(`/${TMUX_SERVER}?settings=appearance/host-color`);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    const grid = dialog.getByRole("radiogroup", { name: "Host color" });
    await expect(grid).toBeVisible();
    await expect.poll(() => grid.evaluate((el) => el.contains(document.activeElement))).toBe(true);

    await page.reload();
    await expect(dialog.getByRole("tab", { name: "Appearance" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByRole("radiogroup", { name: "Host color" })).toBeVisible();
    expect(new URL(page.url()).searchParams.get("settings")).toBe("appearance/host-color");
  });

  /**
   * Proves: an unknown settings tab normalizes to General rather than
   * producing a route error or leaving the overlay closed.
   *
   * Steps:
   * 1. Navigate to each invalid settings value on the workspace.
   * 2. Assert Settings opens with General selected and its host controls.
   */
  test("invalid literal settings values open General", async ({ page }) => {
    const dialog = page.getByRole("dialog", { name: "Settings" });
    for (const value of ["not-a-tab", "123", "false"]) {
      await page.goto(`/${TMUX_SERVER}?settings=${value}`);
      await expect(dialog).toBeVisible({ timeout: 10_000 });
      await expect(dialog.getByRole("tab", { name: "General" })).toHaveAttribute("aria-selected", "true");
      await expect(dialog.getByRole("switch", { name: "Auto-name tabs" })).toBeVisible();
    }
  });

  /**
   * Proves: a Shortcuts deep address resolves its binding row after the
   * asynchronous panel mounts, without a bespoke focus request.
   *
   * Steps:
   * 1. Navigate to `?settings=shortcuts/quake-terminal`.
   * 2. Assert the Shortcuts tab and the `data-actionid=quake-terminal` row
   *    are visible and the row receives focus through its rebind control.
   */
  test("a shortcuts deep address focuses its binding row", async ({ page }) => {
    await page.goto(`/${TMUX_SERVER}?settings=shortcuts/quake-terminal`);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    const row = dialog.locator('[data-actionid="quake-terminal"]');
    await expect(row).toBeVisible();
    await expect(row.getByRole("button", { name: "Change binding for Quake terminal" })).toBeFocused();
  });

  /**
   * Proves: a registry key with an extra path segment opens the unfiltered
   * All settings tab.
   *
   * Steps:
   * 1. Follow an All settings address with a key and an extra segment.
   * 2. Wait for another registry row and check that search remains empty.
   */
  test("a partial registry address leaves All settings unfiltered", async ({ page }) => {
    await page.goto("/?settings=all/gui.enabled/extra");
    await expect(page.getByTestId("setting-row-auto_name")).toBeVisible();
    await expect(page.getByRole("searchbox", { name: "Search settings" })).toHaveValue("");
  });

  /**
   * Proves: an in-place jump from unfiltered All settings keeps focus on the filtered GUI switch.
   *
   * Steps:
   * 1. Open All settings on the test terminal and wait for the unfiltered registry.
   * 2. Run GUI: Settings through the palette.
   * 3. Check the URL, filtered search, and focus on the GUI switch after the other rows disappear.
   */
  test("an in-place All settings jump keeps the GUI switch focused", async ({ page }) => {
    const win = await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "win-a");
    const path = `/${TMUX_SERVER}/${win.windowId.slice(1)}`;
    const search = new URLSearchParams({ [SETTINGS_SEARCH_KEY]: serializeSettingsAddress(SETTINGS_PLACES.all) });
    await page.goto(`${path}?${search}`);
    const query = page.getByRole("searchbox", { name: "Search settings" });
    const unrelated = page.getByTestId("setting-row-auto_name");
    const guiSwitch = page.getByTestId(`setting-row-${SETTINGS_PLACES.gui.section}`).getByRole("switch");
    await expect(unrelated).toBeAttached();
    await expect(guiSwitch).toBeAttached();
    await expect(query).toHaveValue("");

    const palette = await openPalette(page);
    await palette.fill("GUI: Settings");
    await page.getByRole("option", { name: "GUI: Settings" }).click();

    await expect.poll(() => new URL(page.url()).searchParams.get(SETTINGS_SEARCH_KEY)).toBe(serializeSettingsAddress(SETTINGS_PLACES.gui));
    await expect(query).toHaveValue(SETTINGS_PLACES.gui.section);
    await expect(unrelated).toHaveCount(0);
    await expect(guiSwitch).toBeFocused();
  });

  /**
   * Proves: the Terminal row's zoom-settings cog closes the overflow menu and reaches the palette entry's destination.
   *
   * Steps:
   * 1. Open the terminal's More controls menu and click the Zoom settings cog.
   * 2. Verify the menu closes and the URL points to the Zoom group.
   * 3. Close Settings, run the Settings: Zoom palette entry, and verify the same URL.
   */
  test("Zoom settings closes More controls and matches the palette destination", async ({ page }) => {
    const win = await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "win-a");
    await page.goto(`/${TMUX_SERVER}/${win.windowId.slice(1)}`);
    const dialog = page.getByRole("dialog", { name: "Settings" });
    const menu = page.getByRole("menu", { name: "More controls" });
    const address = serializeSettingsAddress(SETTINGS_PLACES.zoom);

    await page.getByRole("button", { name: "More controls" }).click();
    await menu.getByRole("button", { name: "Zoom settings" }).click();
    await expect(menu).toHaveCount(0);
    await expect.poll(() => new URL(page.url()).searchParams.get(SETTINGS_SEARCH_KEY)).toBe(address);

    await dialog.getByRole("button", { name: "Close settings" }).click();
    await expect(dialog).toHaveCount(0);
    await selectPaletteEntry(page, "Settings: Zoom");
    await expect.poll(() => new URL(page.url()).searchParams.get(SETTINGS_SEARCH_KEY)).toBe(address);
  });

  /**
   * Proves: clicking the active square in the titlebar host strip is a no-op
   * (no popover opens), while the self row's color square in `Settings → Hosts`
   * opens `HostSwatchPopover` whose `More in Settings` link opens `Appearance →
   * Host color` matching the palette (`Settings: Host color` / `Host: Change Color…`),
   * and `Settings: Strip appearance` opens `Appearance → Titlebar`.
   *
   * Steps:
   * 1. Install the desktop bridge with the host list, `servers.add`, and writable strip preferences.
   * 2. Click the active host square in `shell-host-squares`; assert no popover opens.
   * 3. Open `HostMenu` via the `+` square and click `Add Host…`; assert `HostMenu` closes and `Settings → Hosts` opens with `add-host-form` expanded, then close Settings.
   * 4. Open `Settings: Hosts` via the palette, click `self-host-color-square`, click
   *    `More in Settings`, and verify the URL updates to `SETTINGS_PLACES.hostColor`.
   * 5. Close Settings and verify `Settings: Strip appearance`, `Settings: Host color`,
   *    `Host: Change Color…`, `Host: Edit…`, and `Host: Remove…` open the matching Settings addresses.
   */
  test("active titlebar square is a no-op; HostMenu Add Host and self-row color popover open canonical Settings", async ({ page }) => {
    await page.addInitScript(() => {
      window.runkitShell = {
        version: "1",
        platform: "linux",
        servers: {
          list: async () => ({
            ok: true,
            servers: [
              { id: "self", name: "this host", url: location.origin, active: true, current: true },
              { id: "other", name: "other host", url: "http://other.invalid", active: false },
            ],
          }),
          switch: async () => ({ ok: true }),
          add: async () => ({ ok: true }),
        },
        prefs: {
          get: async () => ({ ok: true, prefs: { effect: "glow", motion: "slide" } }),
          set: async () => ({ ok: true }),
        },
      };
    });
    await page.goto(`/${TMUX_SERVER}`);
    const activeSquare = page.locator('[data-testid="shell-host-square"][aria-current="true"]');
    await expect(activeSquare).toBeVisible();
    await activeSquare.click();
    await expect(page.getByRole("group", { name: "Current host actions" })).toHaveCount(0);
    await expect(page.getByRole("group", { name: "Host color picker" })).toHaveCount(0);

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await page.getByTestId("shell-host-add").click();
    const hostMenu = page.getByRole("menu", { name: "Switch host" });
    await expect(hostMenu).toBeVisible();
    await hostMenu.getByRole("menuitem", { name: "Add Host…" }).click();
    await expect(hostMenu).toHaveCount(0);
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByTestId("add-host-form")).toBeVisible();
    await dialog.getByRole("button", { name: "Close settings" }).click();
    await expect(dialog).toHaveCount(0);

    await selectPaletteEntry(page, "Settings: Hosts");
    await expect(dialog).toBeVisible();
    await dialog.getByTestId("self-host-color-square").click();
    const swatchPopover = dialog.getByRole("group", { name: "Host color picker" });
    await expect(swatchPopover).toBeVisible();
    await swatchPopover.getByRole("button", { name: "More in Settings", exact: true }).click();
    await expect(swatchPopover).toHaveCount(0);
    await expect.poll(() => new URL(page.url()).searchParams.get(SETTINGS_SEARCH_KEY)).toBe(
      serializeSettingsAddress(SETTINGS_PLACES.hostColor),
    );
    await dialog.getByRole("button", { name: "Close settings" }).click();
    await expect(dialog).toHaveCount(0);

    for (const { palette, place } of [
      { palette: "Settings: Strip appearance", place: SETTINGS_PLACES.strip },
      { palette: "Settings: Host color", place: SETTINGS_PLACES.hostColor },
      { palette: "Host: Change Color…", place: SETTINGS_PLACES.hostColor },
      { palette: "Host: Edit…", place: SETTINGS_PLACES.hostsList },
      { palette: "Host: Remove…", place: SETTINGS_PLACES.hostsList },
    ]) {
      const address = serializeSettingsAddress(place);
      await selectPaletteEntry(page, palette);
      await expect.poll(() => new URL(page.url()).searchParams.get(SETTINGS_SEARCH_KEY)).toBe(address);
      await dialog.getByRole("button", { name: "Close settings" }).click();
      await expect(dialog).toHaveCount(0);
    }
  });

  /**
   * Proves: automatic legacy-layout translation leaves a terminal route's
   * Settings address and fragment intact.
   *
   * Steps:
   * 1. Resolve the test window and navigate with both legacy view and Settings search.
   * 2. Wait until the legacy key disappears, then check the path, fragment and Appearance tab.
   */
  test("legacy layout translation preserves a combined Settings deep link", async ({ page }) => {
    const win = await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "win-a");
    const path = `/${TMUX_SERVER}/${win.windowId.slice(1)}`;
    await page.route("**/api/windows/*/options*", (route) => route.fulfill({ json: { ok: true } }));
    await page.goto(`${path}?view=web&settings=appearance/theme#marker`);
    await expect.poll(() => new URL(page.url()).searchParams.has("view")).toBe(false);
    const url = new URL(page.url());
    expect(url.pathname).toBe(path);
    expect(url.hash).toBe("#marker");
    expect(url.searchParams.get("settings")).toBe("appearance/theme");
    await expect(page.getByRole("tab", { name: "Appearance" })).toHaveAttribute("aria-selected", "true");
  });

  /**
   * Proves: opening Settings from the palette leaves the desktop status bar
   * reachable, and closing Settings restores the terminal's focus.
   *
   * Steps:
   * 1. Open the test terminal with compose disabled and wait for xterm.
   * 2. Use the palette to open Settings. Check its bottom edge and the status bar hit target.
   * 3. Close Settings and check the terminal textarea takes focus.
   */
  test("desktop Settings stops at the status bar and returns palette focus to xterm", async ({ page }) => {
    const win = await resolveWindow(page, TMUX_SERVER, TEST_SESSION, "win-a");
    await seedStatusBarExpanded(page);
    await page.addInitScript(() => localStorage.setItem("hexokit-compose-strip", "false"));
    await page.goto(`/${TMUX_SERVER}/${win.windowId.slice(1)}`);
    const terminal = page.locator(".xterm-helper-textarea");
    await expect(terminal).toBeFocused({ timeout: 10_000 });
    await openPaletteSettings(page);

    const dialog = page.getByRole("dialog", { name: "Settings" });
    const status = page.getByRole("region", { name: "Status bar" });
    await expect(dialog).toBeVisible();
    const overlay = await dialog.boundingBox();
    const bar = await status.boundingBox();
    expect(overlay && bar && Math.abs(overlay.y + overlay.height - bar.y)).toBeLessThan(1);
    expect(await status.evaluate((element) => {
      const rect = element.getBoundingClientRect();
      return element.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2));
    })).toBe(true);

    await dialog.getByRole("button", { name: "Close settings" }).click();
    await expect(terminal).toBeFocused();
  });

  /**
   * Proves: on Host Overview with the desktop status bar expanded, Settings
   * stops at the status bar and the bar keeps its own hit target.
   *
   * Steps:
   * 1. Seed the expanded status bar and load Host Overview (`/`) with a deep link that opens Settings.
   * 2. Check the overlay's bottom edge meets the status bar's top edge.
   * 3. Check the point at the bar's centre hits the bar, not Settings.
   */
  test("desktop Settings stops at the status bar on Host Overview", async ({ page }) => {
    await seedStatusBarExpanded(page);
    await page.goto("/?settings=general");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    const status = page.getByRole("region", { name: "Status bar" });
    await expect(dialog).toBeVisible();
    await expect(status).toBeVisible();
    const overlay = await dialog.boundingBox();
    const bar = await status.boundingBox();
    expect(overlay && bar && Math.abs(overlay.y + overlay.height - bar.y)).toBeLessThan(1);
    expect(await status.evaluate((element) => {
      const rect = element.getBoundingClientRect();
      return element.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2));
    })).toBe(true);
  });

  /**
   * Proves: Settings open, tab switching and close preserve the Not Found
   * route's full pathname and fragment.
   *
   * Steps:
   * 1. Load an unmatched board URL with a fragment and check the fallback.
   * 2. Open Settings, switch to Appearance, and close it.
   * 3. Check the pathname, fragment and independent search key after each change.
   */
  test("Settings stays on the same Not Found URL", async ({ page }) => {
    const path = "/board/x/y";
    const checkUrl = async (settings: string | null) => {
      await expect.poll(() => {
        const url = new URL(page.url());
        return [url.pathname, url.hash, url.searchParams.get("keep"), url.searchParams.get("settings")];
      }).toEqual([path, "#marker", "yes", settings]);
    };
    await page.goto(`${path}?keep=yes#marker`);
    const notFound = page.getByText("Page not found");
    await expect(notFound).toBeVisible();
    await page.getByRole("button", { name: "Open settings" }).click();
    await checkUrl("general");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await dialog.getByRole("tab", { name: "Appearance" }).click();
    await checkUrl("appearance");
    await dialog.getByRole("button", { name: "Close settings" }).click();
    await checkUrl(null);
    await expect(notFound).toBeVisible();
  });
});
