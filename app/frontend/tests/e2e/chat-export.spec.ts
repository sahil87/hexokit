import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { test, expect, type Page } from "@playwright/test";
import {
  connectedIndicator,
  openPalette,
  READY_TIMEOUT,
  resolveWindow,
} from "./_ready";
import {
  createSession,
  killSession,
  listWindows,
  paneIdForWindow,
  TMUX_SERVER,
} from "./_tmux";

// Verifies agent chat transcript (.md) and bundle (.tar.gz) export across
// More controls -> Export terminal output, the tty tile header export menu
// (shown in Zen mode when the top-bar terminalToolbar yields), and the
// command palette, along with server-derived agentCanExport gating.
//
// Shared setup: beforeAll writes a two-turn Claude fixture JSONL file under
// the active Claude config dir (and ~/.gig-stub/chats/claude for fixture-gig
// environments) BEFORE creating the isolated tmux session `e2e-cex-<ts>` with
// two windows (`agent` stamped with `@rk_pane_agent_session`, and `shell`
// unstamped). Creating the fixture file first ensures gig's ChatLocator probe
// never caches a miss. afterAll kills the session and removes the fixture
// directories. Desktop tests run at 1440x800; mobile coverage sets 375x812.

const TEST_SESSION = `e2e-cex-${Date.now()}`;
const AGENT_WINDOW = "agent";
const SHELL_WINDOW = "shell";
const CHAT_UUID = randomUUID();
const DESKTOP_VIEWPORT = { width: 1440, height: 800 };
const MOBILE_VIEWPORT = { width: 375, height: 812 };

const claudeBase = process.env.CLAUDE_CONFIG_DIR || join(homedir(), ".claude");
const claudeProjectDir = join(
  claudeBase,
  "projects",
  `-tmp-rk-e2e-cex-${Date.now()}`,
);
const stubChatFile = join(
  homedir(),
  ".gig-stub",
  "chats",
  "claude",
  `${CHAT_UUID}.jsonl`,
);

function buildFixtureTranscript(): string {
  const userTurn = JSON.stringify({
    type: "user",
    uuid: "11111111-1111-1111-1111-111111111111",
    sessionId: CHAT_UUID,
    timestamp: "2026-12-15T10:00:00Z",
    message: { role: "user", content: "Summarize the deployment checklist" },
  });
  const assistantTurn = JSON.stringify({
    type: "assistant",
    uuid: "22222222-2222-2222-2222-222222222222",
    parentUuid: "11111111-1111-1111-1111-111111111111",
    sessionId: CHAT_UUID,
    timestamp: "2026-12-15T10:00:01Z",
    message: {
      role: "assistant",
      content: [{ type: "text", text: "Checklist ready: lint, test, build." }],
    },
  });
  return `${userTurn}\n${assistantTurn}\n`;
}

async function waitForAgentCanExport(
  page: Page,
  session: string,
  windowName: string,
): Promise<string> {
  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline) {
    const res = await page.request.get(
      `/api/sessions?server=${encodeURIComponent(TMUX_SERVER)}`,
    );
    if (res.ok()) {
      const sessions = (await res.json()) as Array<{
        name: string;
        windows: Array<{ windowId: string; name: string; agentCanExport?: boolean }>;
      }>;
      const win = sessions
        .find((s) => s.name === session)
        ?.windows.find((w) => w.name === windowName);
      if (win?.agentCanExport) return win.windowId;
    }
    await page.waitForTimeout(250);
  }
  throw new Error(
    `window "${windowName}" did not become agentCanExport=true within 15s`,
  );
}

test.beforeAll(() => {
  const jsonl = buildFixtureTranscript();
  mkdirSync(claudeProjectDir, { recursive: true });
  writeFileSync(join(claudeProjectDir, `${CHAT_UUID}.jsonl`), jsonl);
  mkdirSync(join(homedir(), ".gig-stub", "chats", "claude"), {
    recursive: true,
  });
  writeFileSync(stubChatFile, jsonl);

  createSession(TEST_SESSION, {
    windows: [
      { name: SHELL_WINDOW, command: "echo shell-tab; sleep 300" },
      { name: AGENT_WINDOW, command: "echo agent-tab; sleep 300" },
    ],
  });
  const win = listWindows(TEST_SESSION).find((w) => w.name === AGENT_WINDOW);
  if (!win) throw new Error(`${AGENT_WINDOW} window missing after createSession`);
  const paneId = paneIdForWindow(win.windowId);
  execFileSync("tmux", [
    "-L",
    TMUX_SERVER,
    "set-option",
    "-p",
    "-t",
    paneId,
    "@rk_pane_agent_session",
    `claude:${CHAT_UUID}`,
  ]);
});

test.afterAll(() => {
  killSession(TEST_SESSION);
  rmSync(claudeProjectDir, { recursive: true, force: true });
  rmSync(stubChatFile, { force: true });
});

/**
 * Proves: on a solo agent tab (`agentCanExport: true`), `More terminal actions ->
 * Export terminal output` shows `Download chat transcript (.md)` and `Export
 * chat bundle (.tar.gz)` and each triggers a real non-empty download with a
 * toast naming the snapshot ID.
 *
 * Steps:
 * 1. Set desktop viewport and poll `/api/sessions` until the `agent` window
 *    resolves `agentCanExport: true`.
 * 2. Navigate to the `agent` window route and wait for `Connected` and
 *    `surface-tile-tty`.
 * 3. Open `More terminal actions -> Export terminal output` and assert both agent
 *    chat export rows are visible.
 * 4. Click `Download chat transcript (.md)`, wait for the `.md` download,
 *    verify non-empty Markdown content and the `Exported chat <id>` toast.
 * 5. Reopen `More terminal actions -> Export terminal output`, click `Export chat
 *    bundle (.tar.gz)`, wait for the `.tar.gz` download, and verify gzip
 *    magic bytes (`0x1f 0x8b`).
 */
test("agent tab exports Markdown transcript and .tar.gz bundle from More terminal actions", async ({
  page,
}) => {
  test.setTimeout(30_000);
  await page.setViewportSize(DESKTOP_VIEWPORT);
  const windowId = await waitForAgentCanExport(page, TEST_SESSION, AGENT_WINDOW);

  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(connectedIndicator(page)).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({
    timeout: READY_TIMEOUT,
  });

  await page.getByRole("button", { name: "More terminal actions" }).click();
  await page.getByRole("menuitem", { name: "Export terminal output" }).click();
  const menu = page.getByRole("menu", { name: "More terminal actions" });
  const chatMd = menu.getByRole("menuitem", {
    name: "Download chat transcript (.md)",
  });
  const chatBundle = menu.getByRole("menuitem", {
    name: "Export chat bundle (.tar.gz)",
  });
  await expect(chatMd).toBeVisible();
  await expect(chatBundle).toBeVisible();

  const mdDownloadPromise = page.waitForEvent("download");
  await chatMd.click();
  const mdDownload = await mdDownloadPromise;
  expect(mdDownload.suggestedFilename()).toMatch(
    new RegExp(`^${TEST_SESSION}-${AGENT_WINDOW}-\\d{6}-\\d{6}\\.md$`),
  );
  const mdPath = await mdDownload.path();
  const mdBody = readFileSync(mdPath!, "utf8");
  expect(mdBody).toContain("# Chat Export ");
  expect(mdBody).toMatch(/Checklist ready|Hello agent/);
  await expect(
    page.getByText(/Exported chat \d{6}-[0-9a-z]{6}/).first(),
  ).toBeVisible({ timeout: READY_TIMEOUT });

  await page.getByRole("button", { name: "More terminal actions" }).click();
  await page.getByRole("menuitem", { name: "Export terminal output" }).click();
  const bundlePromise = page.waitForEvent("download");
  await menu
    .getByRole("menuitem", { name: "Export chat bundle (.tar.gz)" })
    .click();
  const bundleDownload = await bundlePromise;
  expect(bundleDownload.suggestedFilename()).toMatch(
    new RegExp(`^${TEST_SESSION}-${AGENT_WINDOW}-\\d{6}-\\d{6}\\.tar\\.gz$`),
  );
  const bundlePath = await bundleDownload.path();
  const bundleBytes = readFileSync(bundlePath!);
  expect(bundleBytes.length).toBeGreaterThan(10);
  expect(bundleBytes[0]).toBe(0x1f);
  expect(bundleBytes[1]).toBe(0x8b);
});

/**
 * Proves: when the tty tile header renders (`View: Enter Zen Mode` yields the
 * top-bar terminalToolbar), its unified `More terminal actions` overflow menu
 * exposes both agent chat export rows and triggers a real `.md` download.
 *
 * Steps:
 * 1. Set desktop viewport and wait for `agentCanExport: true` on `agent`.
 * 2. Navigate to `agent` and wait for `Connected` and `surface-tile-tty`.
 * 3. Enter Zen Mode via the command palette (`View: Enter Zen Mode`) so the
 *    tty tile header chrome mounts.
 * 4. Click the tty tile header `More terminal actions` button, expand
 *    `Export terminal output`, and assert both agent rows are visible.
 * 5. Click `Download chat transcript (.md)` and assert a `.md` download completes.
 */
test("tty tile header overflow menu exposes agent chat export rows", async ({
  page,
}) => {
  test.setTimeout(30_000);
  await page.setViewportSize(DESKTOP_VIEWPORT);
  const windowId = await waitForAgentCanExport(page, TEST_SESSION, AGENT_WINDOW);

  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(connectedIndicator(page)).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(
    page
      .locator("nav[aria-label='Groups']")
      .locator(`button[aria-label='Navigate to ${TEST_SESSION}']`),
  ).toBeVisible({ timeout: READY_TIMEOUT });
  const ttyTile = page.getByTestId("surface-tile-tty");
  await expect(ttyTile).toBeVisible({ timeout: READY_TIMEOUT });

  const palette = await openPalette(page);
  await palette.fill("View: Enter Zen Mode");
  await page.getByRole("option", { name: "View: Enter Zen Mode" }).click();

  const overflowBtn = ttyTile.getByRole("button", { name: "More terminal actions" });
  await expect(overflowBtn).toBeVisible({ timeout: READY_TIMEOUT });
  await overflowBtn.click();
  const menu = page.getByTestId("tty-overflow-menu");
  await menu.getByRole("menuitem", { name: "Export terminal output" }).click();
  await expect(
    menu.getByRole("menuitem", { name: "Download chat transcript (.md)" }),
  ).toBeVisible();
  await expect(
    menu.getByRole("menuitem", { name: "Export chat bundle (.tar.gz)" }),
  ).toBeVisible();

  const mdPromise = page.waitForEvent("download");
  await menu.getByRole("menuitem", { name: "Download chat transcript (.md)" }).click();
  const mdDownload = await mdPromise;
  expect(mdDownload.suggestedFilename()).toMatch(/\.md$/);
});

/**
 * Proves: the command palette exposes `Agent: Download chat transcript
 * (Markdown)` and `Agent: Export chat bundle (.tar.gz)` on an exportable
 * agent tab and triggers a real `.md` download.
 *
 * Steps:
 * 1. Set desktop viewport, wait for `agentCanExport: true`, and navigate to
 *    the `agent` window route.
 * 2. Open the command palette and filter by `Agent:`.
 * 3. Assert both `Agent: Download chat transcript (Markdown)` and
 *    `Agent: Export chat bundle (.tar.gz)` are visible.
 * 4. Click `Agent: Download chat transcript (Markdown)` and assert a `.md`
 *    download completes.
 */
test("command palette exposes agent chat export entries on agent tab", async ({
  page,
}) => {
  test.setTimeout(30_000);
  await page.setViewportSize(DESKTOP_VIEWPORT);
  const windowId = await waitForAgentCanExport(page, TEST_SESSION, AGENT_WINDOW);

  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({
    timeout: READY_TIMEOUT,
  });

  const paletteInput = await openPalette(page);
  await paletteInput.fill("Agent:");
  const mdOption = page.getByRole("option", {
    name: "Agent: Download chat transcript (Markdown)",
  });
  const bundleOption = page.getByRole("option", {
    name: "Agent: Export chat bundle (.tar.gz)",
  });
  await expect(mdOption).toBeVisible();
  await expect(bundleOption).toBeVisible();

  const downloadPromise = page.waitForEvent("download");
  await mdOption.click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toMatch(/\.md$/);
});

/**
 * Proves: on a non-agent shell tab (`agentCanExport` false/absent), neither
 * `More controls -> Export terminal output` nor the command palette offer
 * agent chat export rows, leaving the existing four terminal export rows intact.
 *
 * Steps:
 * 1. Set desktop viewport, resolve the `shell` window, and navigate to its
 *    route.
 * 2. Open `More controls -> Export terminal output` and assert the 4 existing
 *    terminal export rows render and zero agent chat export rows exist.
 * 3. Close the menu, open the command palette, and assert no `Agent: Download
 *    chat` / `Agent: Export chat` options exist.
 */
test("non-agent shell tab omits agent chat export rows and palette entries", async ({
  page,
}) => {
  test.setTimeout(30_000);
  await page.setViewportSize(DESKTOP_VIEWPORT);
  const shellWin = await resolveWindow(page, TMUX_SERVER, TEST_SESSION, SHELL_WINDOW);

  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(shellWin.windowId)}`);
  await expect(connectedIndicator(page)).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({
    timeout: READY_TIMEOUT,
  });

  await page.getByRole("button", { name: "More terminal actions" }).click();
  await page.getByRole("menuitem", { name: "Export terminal output" }).click();
  const moreMenu = page.getByRole("menu", { name: "More terminal actions" });
  for (const name of [
    "Download snapshot",
    "Download transcript",
    "Copy visible screen",
    "Download pane history",
  ]) {
    await expect(
      moreMenu.getByRole("menuitem", { name: new RegExp(name) }),
    ).toBeVisible();
  }
  await expect(
    moreMenu.getByRole("menuitem", { name: /Download chat transcript/ }),
  ).toHaveCount(0);
  await expect(
    moreMenu.getByRole("menuitem", { name: /Export chat bundle/ }),
  ).toHaveCount(0);
  await page.keyboard.press("Escape");

  const paletteInput = await openPalette(page);
  await paletteInput.fill("chat");
  await expect(
    page.getByRole("option", { name: /Agent: (Download|Export) chat/ }),
  ).toHaveCount(0);
});

/**
 * Proves: on a mobile viewport (375x812), the command palette exposes both
 * `Agent: Download chat transcript (Markdown)` and `Agent: Export chat bundle
 * (.tar.gz)` on an exportable agent tab and triggers a real `.md` download.
 *
 * Steps:
 * 1. Set mobile viewport (375x812) and wait for `agentCanExport: true` on
 *    the `agent` window.
 * 2. Navigate to the `agent` window route and wait for `surface-tile-tty`.
 * 3. Open the command palette and filter by `Agent:`.
 * 4. Assert both agent chat export entries are visible; click `Agent: Download
 *    chat transcript (Markdown)` and verify the `.md` download completes.
 */
test("mobile command palette exposes agent chat export and downloads Markdown", async ({
  page,
}) => {
  test.setTimeout(30_000);
  await page.setViewportSize(MOBILE_VIEWPORT);
  const windowId = await waitForAgentCanExport(page, TEST_SESSION, AGENT_WINDOW);

  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({
    timeout: READY_TIMEOUT,
  });

  const paletteInput = await openPalette(page);
  await paletteInput.fill("Agent:");
  const chatMd = page.getByRole("option", {
    name: "Agent: Download chat transcript (Markdown)",
  });
  const chatBundle = page.getByRole("option", {
    name: "Agent: Export chat bundle (.tar.gz)",
  });
  await expect(chatMd).toBeVisible();
  await expect(chatBundle).toBeVisible();

  const downloadPromise = page.waitForEvent("download");
  await chatMd.click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toMatch(/\.md$/);
});
