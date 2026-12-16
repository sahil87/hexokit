/**
 * Demo: agent chat transcript (.md) and portable bundle (.tar.gz) export via
 * gig. Walks one scenario on both desktop (1280x800) and mobile (375x812):
 *
 *  - Before: on an alt-screen agent tab, `More controls -> Export terminal
 *    output` offers only buffer dumps and a disabled `Download pane history`
 *    row; the command palette has no agent chat export actions.
 *  - After: `More controls -> Export terminal output` and the command palette
 *    expose `Download chat transcript (.md)` and `Export chat bundle (.tar.gz)`,
 *    downloading real non-empty artifacts from `gig chat export` with a toast
 *    naming the minted snapshot ID.
 *
 * Runs via `just demo chat-export --before` on the isolated demo rig.
 */
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { openPalette, READY_TIMEOUT } from "../e2e/_ready";
import {
  createSession,
  killSession,
  listWindows,
  paneIdForWindow,
  TMUX_SERVER,
} from "../e2e/_tmux";

const SESSION = `demo-cex-${Date.now()}`;
const WINDOW_NAME = "claude";
const CHAT_UUID = randomUUID();

const claudeBase = process.env.CLAUDE_CONFIG_DIR || join(homedir(), ".claude");
const claudeProjectDir = join(
  claudeBase,
  "projects",
  `-tmp-rk-demo-cex-${Date.now()}`,
);
const stubChatFile = join(
  homedir(),
  ".gig-stub",
  "chats",
  "claude",
  `${CHAT_UUID}.jsonl`,
);

function buildDemoTranscript(): string {
  const userTurn = JSON.stringify({
    type: "user",
    uuid: "11111111-1111-1111-1111-111111111111",
    sessionId: CHAT_UUID,
    timestamp: "2026-12-15T10:00:00Z",
    message: {
      role: "user",
      content: "Summarize the deployment checklist and open issues.",
    },
  });
  const assistantTurn = JSON.stringify({
    type: "assistant",
    uuid: "22222222-2222-2222-2222-222222222222",
    parentUuid: "11111111-1111-1111-1111-111111111111",
    sessionId: CHAT_UUID,
    timestamp: "2026-12-15T10:00:01Z",
    message: {
      role: "assistant",
      content: [
        {
          type: "text",
          text: "Checklist ready: lint, backend race suite, vitest, and production build.",
        },
      ],
    },
  });
  return `${userTurn}\n${assistantTurn}\n`;
}

async function waitForDemoWindow(page: Page): Promise<string> {
  const deadline = Date.now() + 15_000;
  let fallbackId = "";
  while (Date.now() < deadline) {
    const res = await page.request.get(
      `/api/sessions?server=${encodeURIComponent(TMUX_SERVER)}`,
    );
    if (res.ok()) {
      const sessions = (await res.json()) as Array<{
        name: string;
        windows: Array<{
          windowId: string;
          name: string;
          conversationAvailable?: boolean;
          agentCanExport?: boolean;
        }>;
      }>;
      const win = sessions
        .find((s) => s.name === SESSION)
        ?.windows.find((w) => w.name === WINDOW_NAME);
      if (win) {
        fallbackId = win.windowId;
        if (win.agentCanExport || win.conversationAvailable) {
          return win.windowId;
        }
      }
    }
    await page.waitForTimeout(250);
  }
  if (fallbackId) return fallbackId;
  throw new Error(`demo window ${WINDOW_NAME} not found`);
}

test.describe("chat-export demo", () => {
  test.beforeAll(() => {
    const jsonl = buildDemoTranscript();
    mkdirSync(claudeProjectDir, { recursive: true });
    writeFileSync(join(claudeProjectDir, `${CHAT_UUID}.jsonl`), jsonl);
    mkdirSync(join(homedir(), ".gig-stub", "chats", "claude"), {
      recursive: true,
    });
    writeFileSync(stubChatFile, jsonl);

    createSession(SESSION, {
      windows: [
        {
          name: WINDOW_NAME,
          command:
            "printf '\\033[?1049h\\033[2J\\033[HClaude Code (demo)\\n\\n> Summarize the deployment checklist\\nChecklist ready: lint, backend race suite, vitest, and build.\\n'; sleep 300",
        },
      ],
    });
    const win = listWindows(SESSION).find((w) => w.name === WINDOW_NAME);
    if (!win) throw new Error("demo window missing after createSession");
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
    killSession(SESSION);
    rmSync(claudeProjectDir, { recursive: true, force: true });
    rmSync(stubChatFile, { force: true });
  });

  /**
   * Proves: desktop and mobile views show the agent chat export options after
   * the change (absent before) and produce real `.md` and `.tar.gz` downloads.
   *
   * Steps:
   * 1. Wait for the seeded alt-screen `claude` window and navigate to it.
   * 2. Desktop: open `More controls -> Export terminal output`, dwell to show
   *    the menu, download `.md` and `.tar.gz` when present, then open the
   *    command palette to show `Agent: Download/Export chat`.
   * 3. Mobile: open the command palette, filter `Agent:`, dwell, and trigger
   *    the `.md` download when present.
   */
  test("agent chat export transcript and bundle", async ({ page }, testInfo) => {
    test.setTimeout(60_000);
    const mobile = testInfo.project.name === "mobile";
    const windowId = await waitForDemoWindow(page);

    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
    await expect(page.getByTestId("surface-tile-tty")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await beat(page, 800);

    if (!mobile) {
      await page.getByRole("button", { name: "More terminal actions" }).click();
      const menu = page.getByRole("menu", { name: "More terminal actions" });
      const disclosure = menu.getByRole("menuitem", { name: "Export terminal output" });
      if (await disclosure.isVisible().catch(() => false)) {
        await disclosure.click();
      }
      await beat(page, 1_200);

      const chatMd = menu.getByRole("menuitem", {
        name: "Download chat transcript (.md)",
      });
      if (await chatMd.isVisible().catch(() => false)) {
        const mdPromise = page.waitForEvent("download");
        await chatMd.click();
        const mdDownload = await mdPromise;
        expect(mdDownload.suggestedFilename()).toMatch(/\.md$/);
        await expect(
          page.getByText(/Exported chat \d{6}-[0-9a-z]{6}/).first(),
        ).toBeVisible({ timeout: READY_TIMEOUT });
        await beat(page, 1_000);

        await page.getByRole("button", { name: "More terminal actions" }).click();
        if (await disclosure.isVisible().catch(() => false)) {
          await disclosure.click();
        }
        const bundlePromise = page.waitForEvent("download");
        await menu
          .getByRole("menuitem", { name: "Export chat bundle (.tar.gz)" })
          .click();
        const bundleDownload = await bundlePromise;
        expect(bundleDownload.suggestedFilename()).toMatch(/\.tar\.gz$/);
        await beat(page, 1_000);
      } else {
        await page.keyboard.press("Escape");
      }

      const palette = await openPalette(page);
      await palette.fill("Agent: ");
      await beat(page, 1_200);
      return;
    }

    const palette = await openPalette(page);
    await palette.fill("Agent: ");
    await beat(page, 1_200);
    const chatMdOpt = page.getByRole("option", {
      name: "Agent: Download chat transcript (Markdown)",
    });
    if (await chatMdOpt.isVisible().catch(() => false)) {
      const mdPromise = page.waitForEvent("download");
      await chatMdOpt.click();
      const mdDownload = await mdPromise;
      expect(mdDownload.suggestedFilename()).toMatch(/\.md$/);
      await expect(
        page.getByText(/Exported chat \d{6}-[0-9a-z]{6}/).first(),
      ).toBeVisible({ timeout: READY_TIMEOUT });
      await beat(page, 1_000);
    }
  });
});
