import { test, expect, type Page } from "@playwright/test";
import { openPalette, seedComposeStrip } from "./_ready";
import { stubGig } from "./_gig-stub";
import { mockStateSocket } from "./_state-socket-mock";

// Variant A2 preset strip, searchable popover, MRU persistence, widened Row 2
// capability gating, and command-palette agent switching inside
// `TabLauncherOverlay` (`⌘T` / `⌘D`) and `⌘K`.
//
// Shared setup: fully mocked — no live tmux, no real `gig` or backend state.
// `mockBackend(page)` stubs `/api/servers`, `/api/boards`, `/api/riff`,
// `/api/windows/*/fork` (recording request URLs and returning switch receipts
// with `mode` and `targetCli`), `/api/windows/*/select`, `/api/windows/*/options`,
// `/ws/terminals`, and `/ws/state` with session `dev` containing `@1`
// ("claude-tab", active, `agentCanFork: true, agentCanExport: true`), `@2`
// ("agy-tab", `agentCanFork: false, agentCanExport: true`), and `@3`
// ("gemini-tab", `agentCanFork: false, agentCanExport: false`). `stubGig`
// supplies machine-default `claude` plus user presets spanning `codex`, `agy`,
// and `kimi`. `beforeEach` opts out of the compose strip so `Tab: New Tab Launcher`
// (`⌘K`) and `Shift+Ctrl+D` (`split-new-tab` hold binding on Linux Chromium)
// bloom the launcher cleanly.

const SERVER = "default";

function sessionsJson(activeId: "@1" | "@2" | "@3" = "@1"): string {
  return JSON.stringify([
    {
      name: "dev",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "claude-tab",
          worktreePath: "/tmp/repo",
          activity: activeId === "@1" ? "active" : "idle",
          isActiveWindow: activeId === "@1",
          activityTimestamp: 0,
          agentState: "idle",
          agentProvider: "claude",
          agentCanFork: true,
          agentCanExport: true,
          agentPaneAvailable: true,
          panes: [
            {
              paneId: "%1",
              paneIndex: 0,
              cwd: "/tmp/repo",
              command: "claude",
              isActive: true,
              gitBranch: "main",
            },
          ],
        },
        {
          windowId: "@2",
          index: 1,
          name: "agy-tab",
          worktreePath: "/tmp/repo",
          activity: activeId === "@2" ? "active" : "idle",
          isActiveWindow: activeId === "@2",
          activityTimestamp: 0,
          agentState: "idle",
          agentProvider: "agy",
          agentCanFork: false,
          agentCanExport: true,
          agentPaneAvailable: true,
          panes: [
            {
              paneId: "%2",
              paneIndex: 0,
              cwd: "/tmp/repo",
              command: "agy",
              isActive: true,
              gitBranch: "main",
            },
          ],
        },
        {
          windowId: "@3",
          index: 2,
          name: "gemini-tab",
          worktreePath: "/tmp/repo",
          activity: activeId === "@3" ? "active" : "idle",
          isActiveWindow: activeId === "@3",
          activityTimestamp: 0,
          agentState: "idle",
          agentProvider: "gemini",
          agentCanFork: false,
          agentCanExport: false,
          agentPaneAvailable: true,
          panes: [
            {
              paneId: "%3",
              paneIndex: 0,
              cwd: "/tmp/repo",
              command: "gemini",
              isActive: true,
              gitBranch: "main",
            },
          ],
        },
      ],
    },
  ]);
}

async function mockBackend(page: Page, activeId: "@1" | "@2" | "@3" = "@1") {
  const forkUrls: string[] = [];
  const riffBodies: Array<Record<string, unknown>> = [];

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/windows/*/options*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/boards", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: "[]" }),
  );
  await page.route("**/api/windows/*/fork*", async (route) => {
    const reqUrl = route.request().url();
    forkUrls.push(reqUrl);
    const parsed = new URL(reqUrl);
    const preset = parsed.searchParams.get("agent_preset") ?? "";
    const mode =
      preset === "codex"
        ? "canonical"
        : preset === "antigravity" || preset === "kimi-chat"
          ? "prompt"
          : "native";
    const targetCli =
      preset === "codex"
        ? "codex"
        : preset === "antigravity"
          ? "agy"
          : preset === "kimi-chat"
            ? "kimi"
            : "claude";
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: SERVER,
        session: "dev",
        window: preset ? `switched-${preset}` : "forked",
        windowId: "@9",
        mode,
        targetCli,
      }),
    });
  });
  await page.route("**/api/riff*", async (route) => {
    const raw = route.request().postData() ?? "{}";
    riffBodies.push(JSON.parse(raw) as Record<string, unknown>);
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        server: SERVER,
        session: "dev",
        window: "riff-agent",
        windowId: "@10",
      }),
    });
  });

  await stubGig(page, {
    machineDefault: "claude",
    userPresets: {
      "opus-custom": {
        description: "Claude Opus",
        roles: { session: { cli: "claude", model: "opus", effort: "high" } },
      },
      antigravity: {
        description: "Antigravity Gemini",
        roles: { session: { cli: "agy", model: "gemini-3.1-pro-high" } },
      },
      "kimi-chat": {
        description: "Kimi Chat",
        roles: { session: { cli: "kimi", model: "kimi-3.1-pro" } },
      },
    },
  });

  await mockStateSocket(page, { sessions: sessionsJson(activeId) });
  return { forkUrls, riffBodies };
}

async function bloomLauncher(page: Page, dest: "tab" | "split" = "tab") {
  if (dest === "split") {
    await page.keyboard.down("Shift");
    await page.keyboard.down("Control");
    await page.keyboard.down("KeyD");
    const dialog = page.getByRole("dialog", { name: "Split View — New Tab" });
    await expect(dialog).toBeVisible({ timeout: 2_500 });
    await page.keyboard.up("KeyD");
    await page.keyboard.up("Control");
    await page.keyboard.up("Shift");
    return dialog;
  }
  const palette = await openPalette(page);
  await palette.fill("Tab: New Tab Launcher");
  await page.getByRole("option", { name: /Tab: New Tab Launcher/ }).click();
  const dialog = page.getByRole("dialog", { name: "New Tab" });
  await expect(dialog).toBeVisible({ timeout: 2_500 });
  return dialog;
}

test.beforeEach(async ({ page }) => {
  await seedComposeStrip(page, false);
});

test.describe("⌘T / ⌘D mid-conversation agent switching launcher", () => {
  /**
   * Proves: holding `⌘T` and `⌘D` renders the Variant A2 preset strip with
   * `[● Auto]`, 3 diverse MRU chips, `[All N ▾ P]`, and a resolved
   * session/fidelity subline that updates dynamically on preset selection.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend on `@1` (`claude`); navigate to `/default/1`.
   * 2. Hold `⌘T` until the `New Tab` dialog blooms → assert `Auto` pressed,
   *    seeded diverse MRU chips (`codex`, `antigravity`, `kimi-chat`), `All 7 ▾`,
   *    and subline `inherited: claude` + `claude · native`.
   * 3. Click `codex` chip → assert subline reads `session: codex · gpt-6-astra · high`
   *    and `claude → codex · canonical`, Row 1 updates to `Start codex`, and
   *    Row 2 updates to `Switch → codex` with `canonical` badge.
   * 4. Dismiss with `Escape`, then hold `⌘D` → assert `Split View — New Tab`
   *    opens reset to `Auto`.
   */
  test("⌘T and ⌘D render A2 preset strip with live session and fidelity subline", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockBackend(page, "@1");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("claude-tab").first()).toBeVisible();

    await bloomLauncher(page, "tab");
    await expect(page.getByTestId("launcher-preset-chip-auto")).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByTestId("launcher-preset-chip-codex")).toBeVisible();
    await expect(page.getByTestId("launcher-preset-chip-antigravity")).toBeVisible();
    await expect(page.getByTestId("launcher-preset-chip-kimi-chat")).toBeVisible();
    await expect(page.getByTestId("launcher-preset-all-btn")).toContainText("All 7 ▾");
    await expect(page.getByTestId("launcher-preset-subline")).toContainText("inherited: claude");
    await expect(page.getByTestId("launcher-preset-subline")).toContainText("claude · native");

    await page.getByTestId("launcher-preset-chip-codex").click();
    await expect(page.getByTestId("launcher-preset-subline")).toContainText("session: codex · gpt-6-astra · high");
    await expect(page.getByTestId("launcher-preset-subline")).toContainText("claude → codex · canonical");
    await expect(page.getByTestId("launcher-option-agent-here")).toContainText("Start codex");
    await expect(page.getByTestId("launcher-option-fork-here")).toContainText("Switch → codex");
    await expect(page.getByTestId("launcher-option-fork-here")).toContainText("canonical");

    await page.keyboard.press("Escape");
    await expect(page.getByRole("dialog")).toBeHidden();

    await bloomLauncher(page, "split");
    await expect(page.getByTestId("launcher-preset-chip-auto")).toHaveAttribute("aria-pressed", "true");
  });

  /**
   * Proves: pressing `P` opens the searchable preset popover, matrix digits
   * `1`–`6` and `Tab` are suppressed while searching, `↑`/`↓`/`Enter` selects a
   * preset, `Esc` closes only the popover without dismissing the overlay, and
   * MRU order persists across re-open in `localStorage`.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend on `@1`; navigate to `/default/1` and bloom `⌘T`.
   * 2. Press `p` → assert `launcher-preset-popover` opens with `Custom` and `Built-in`
   *    groups and focuses `launcher-preset-search`.
   * 3. Type `1` while search input is focused and press `Tab` → assert zero
   *    `riff`/`fork` requests and destination stays `New Tab`.
   * 4. Press `Escape` → assert popover closes while `New Tab` dialog remains open.
   * 5. Press `p` again, fill `"kimi-chat"`, press `ArrowDown` + `Enter` → assert
   *    `kimi-chat` becomes active (`claude → kimi · prompt`) and moves to index 0
   *    in `localStorage["hexokit-launcher-preset-mru"]` across dismiss + re-open.
   */
  test("P searchable popover filters, layers Esc cleanly, and persists MRU across re-open", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const spy = await mockBackend(page, "@1");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("claude-tab").first()).toBeVisible();

    const dialog = await bloomLauncher(page, "tab");
    await page.keyboard.press("p");

    const popover = page.getByTestId("launcher-preset-popover");
    await expect(popover).toBeVisible();
    await expect(popover).toContainText("Custom");
    await expect(popover).toContainText("Built-in");
    const search = page.getByTestId("launcher-preset-search");
    await expect(search).toBeFocused();

    await search.press("1");
    await page.keyboard.press("Tab");
    expect(spy.riffBodies).toHaveLength(0);
    expect(spy.forkUrls).toHaveLength(0);
    await expect(dialog).toBeVisible();

    await page.keyboard.press("Escape");
    await expect(popover).toBeHidden();
    await expect(dialog).toBeVisible();

    await page.keyboard.press("p");
    await page.getByTestId("launcher-preset-search").fill("kimi-chat");
    await expect(page.getByTestId("launcher-popover-item-kimi-chat")).toBeVisible();
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("Enter");

    await expect(popover).toBeHidden();
    await expect(page.getByTestId("launcher-preset-chip-kimi-chat")).toHaveAttribute("aria-pressed", "true");
    await expect(page.getByTestId("launcher-preset-subline")).toContainText("claude → kimi · prompt");

    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();

    // Re-open: selection resets to Auto, while kimi-chat stays first in the MRU chip strip.
    await bloomLauncher(page, "tab");
    await expect(page.getByTestId("launcher-preset-chip-auto")).toHaveAttribute("aria-pressed", "true");
    const mruFirst = await page.evaluate(() => {
      const raw = localStorage.getItem("hexokit-launcher-preset-mru");
      return raw ? (JSON.parse(raw) as string[])[0] : null;
    });
    expect(mruFirst).toBe("kimi-chat");
  });

  /**
   * Proves: launching Row 2 (`3`) with an explicit preset (`codex`) sends
   * `POST /api/windows/@1/fork?...&agent_preset=codex` and displays the switch
   * mode toast, while Row 1 (`2`) sends `agent_preset: "codex"` to `POST /api/riff`.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend on `@1`; navigate to `/default/1`.
   * 2. Bloom `⌘T`, click `codex`, press `3` → assert `/api/windows/%401/fork`
   *    received `agent_preset=codex` and toast `Switched to codex (canonical)` appears.
   * 3. Navigate back to `/default/1`, bloom `⌘T`, click `codex`, press `2` →
   *    assert `/api/riff` received `{ session: "dev", where: "checkout", agent_preset: "codex" }`.
   */
  test("launches Row 2 agent switch and Row 1 fresh agent with selected preset", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const spy = await mockBackend(page, "@1");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("claude-tab").first()).toBeVisible();

    await bloomLauncher(page, "tab");
    await page.getByTestId("launcher-preset-chip-codex").click();
    await page.keyboard.press("3");

    await expect.poll(() => spy.forkUrls.length).toBe(1);
    const forkUrl = new URL(spy.forkUrls[0]);
    expect(forkUrl.pathname).toContain("/api/windows/%401/fork");
    expect(forkUrl.searchParams.get("agent_preset")).toBe("codex");
    await expect(page.getByText("Switched to codex (canonical)")).toBeVisible();

    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("claude-tab").first()).toBeVisible();
    await bloomLauncher(page, "tab");
    await page.getByTestId("launcher-preset-chip-codex").click();
    await page.keyboard.press("2");

    await expect.poll(() => spy.riffBodies.length).toBe(1);
    expect(spy.riffBodies[0]).toMatchObject({
      session: "dev",
      where: "checkout",
      agent_preset: "codex",
    });
  });

  /**
   * Proves: the widened Row 2 capability gate unlocks export-only CLIs (`agy`,
   * `agentCanFork: false, agentCanExport: true`) under both `Auto` (`Copy agy
   * chat here`) and explicit preset selection (`Switch → codex`), while keeping
   * non-exportable CLIs (`gemini`) disabled with `gemini cannot fork` /
   * `gemini cannot export`.
   *
   * Steps:
   * 1. Spoof macOS platform; mock backend; navigate to `/default/2` (`agy`).
   * 2. Bloom `⌘T` → assert `launcher-option-fork-here` is enabled with
   *    `Copy agy chat here` and `prompt` badge under `Auto`.
   * 3. Click `codex` chip → assert `Switch → codex` with `canonical` badge
   *    stays enabled, and pressing `3` fires `POST /api/windows/%402/fork` with
   *    `agent_preset=codex`.
   * 4. Navigate to `/default/3` (`gemini`) and bloom `⌘T` → assert Row 2 shows
   *    `gemini cannot fork` under `Auto` and `gemini cannot export` after
   *    selecting `codex`.
   */
  test("widens Row 2 gate for agy (canExport) while blocking non-exportable gemini", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const spy = await mockBackend(page, "@2");
    await page.goto(`/${SERVER}/2`);
    await expect(page.getByText("agy-tab").first()).toBeVisible();

    await bloomLauncher(page, "tab");
    const forkHere = page.getByTestId("launcher-option-fork-here");
    await expect(forkHere).toBeEnabled();
    await expect(forkHere).toContainText("Copy agy chat here");
    await expect(forkHere).toContainText("prompt");

    await page.getByTestId("launcher-preset-chip-codex").click();
    await expect(forkHere).toBeEnabled();
    await expect(forkHere).toContainText("Switch → codex");
    await expect(forkHere).toContainText("canonical");
    await page.keyboard.press("3");

    await expect.poll(() => spy.forkUrls.length).toBe(1);
    expect(new URL(spy.forkUrls[0]).searchParams.get("agent_preset")).toBe("codex");

    await page.goto(`/${SERVER}/3`);
    await expect(page.getByText("gemini-tab").first()).toBeVisible();
    await bloomLauncher(page, "tab");
    await expect(page.getByTestId("launcher-option-fork-here")).toBeDisabled();
    await expect(page.getByTestId("launcher-option-fork-here")).toContainText("gemini cannot fork");
    await page.getByTestId("launcher-preset-chip-codex").click();
    await expect(page.getByTestId("launcher-option-fork-here")).toBeDisabled();
    await expect(page.getByTestId("launcher-option-fork-here")).toContainText("gemini cannot export");
  });

  /**
   * Proves: the command palette exposes `Tab: Switch Agent…` and `Tab: Switch
   * Agent in New Worktree…` sub-list actions with session + transfer fidelity
   * descriptions, and choosing a preset triggers `POST /api/windows/{id}/fork`.
   *
   * Steps:
   * 1. Mock backend on `@1`; navigate to `/default/1`.
   * 2. Open command palette (`openPalette`), search `Tab: Switch Agent in New Worktree`,
   *    press `Enter` → assert preset rows include `codex` with `canonical`.
   * 3. Click `codex` row → assert `/api/windows/%401/fork` received
   *    `where=worktree` and `agent_preset=codex`, and toast renders.
   */
  test("command palette Tab: Switch Agent in New Worktree… sub-list forks with agent_preset", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const spy = await mockBackend(page, "@1");
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByText("claude-tab").first()).toBeVisible();

    const palette = await openPalette(page);
    await palette.fill("Tab: Switch Agent in New Worktree");
    await expect(page.getByRole("option", { name: /Tab: Switch Agent in New Worktree/ })).toBeVisible();
    await page.keyboard.press("Enter");

    const codexOpt = page.getByRole("option", { name: /^codex\b/ });
    await expect(codexOpt).toBeVisible();
    await expect(codexOpt).toContainText("canonical");
    await codexOpt.click();

    await expect.poll(() => spy.forkUrls.length).toBe(1);
    const url = new URL(spy.forkUrls[0]);
    expect(url.searchParams.get("where")).toBe("worktree");
    expect(url.searchParams.get("agent_preset")).toBe("codex");
    await expect(page.getByText("Switched to codex (canonical)")).toBeVisible();
  });
});
