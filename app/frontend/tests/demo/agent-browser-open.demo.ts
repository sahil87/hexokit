/**
 * Demo: an agent on a headless host opens links, recorded for PR evidence on
 * the desktop and mobile web projects (`just demo agent-browser-open`).
 *
 * Shared setup: one session with an "Agent" tab and a "Watching" tab on the
 * rig's isolated server; a real loopback report server; the tree's own
 * `rk agent setup --yes` in a temporary home; the rig's covering origin
 * pinned to this viewer and restored afterwards (see `_agent-opener.ts`).
 * The agent pane is a bash with no DISPLAY. Commands reach it through
 * `tmux send-keys`, so the terminal shows them being typed and run.
 */
import { test, expect, beat } from "./_demo";
import type { Page } from "@playwright/test";
import { gotoWindow } from "../e2e/_ready";
import { createSession, killSession, listWindows, TMUX_SERVER } from "../e2e/_tmux";
import {
  agentPane,
  agentShellCommand,
  installAgentHome,
  paneText,
  pinOrigin,
  PR_URL,
  REPORT_TITLE,
  runInPane,
  startReportServer,
  waitFor,
  watchingShellCommand,
  type AgentHome,
  type ReportServer,
} from "./_agent-opener";

const session = `demo-agent-link-${Date.now()}`;
let agent: AgentHome;
let report: ReportServer;

test.beforeAll(async () => {
  test.setTimeout(180_000);
  agent = installAgentHome("../backend");
  report = await startReportServer();
});

test.afterAll(async () => {
  await report?.close();
  agent?.cleanup();
});

/** The Connected dot is desktop chrome; mobile waits for the terminal. */
async function openTab(page: Page, windowId: string, mobile: boolean): Promise<void> {
  if (!mobile) {
    await gotoWindow(page, TMUX_SERVER, windowId);
    return;
  }
  await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(windowId)}`);
  await expect(page.locator(".xterm").first()).toBeVisible({ timeout: 20_000 });
}

/**
 * Proves: links an agent opens on a headless host reach the viewer — a local
 * report renders in the calling tab's web tile, a site that refuses framing
 * shows the tile's Open-in-browser fallback, and an open from another tab
 * raises the Show toast. The base tree shows `BROWSER=` empty and
 * `xdg-open: command not found` instead.
 *
 * Steps:
 * 1. Install the opener, start the agent shell, open the Agent tab.
 * 2. Run `echo "BROWSER=$BROWSER"`, then `xdg-open` on the local report.
 * 3. Run `xdg-open` on the PR link (GitHub refuses framing).
 * 4. Switch to Watching, open the report again from the agent, click Show.
 */
test("agent links open in the viewer instead of failing on the host", async ({ page }, testInfo) => {
  test.setTimeout(240_000);
  const mobile = testInfo.project.name === "mobile";
  createSession(session, {
    windows: [
      { name: "Agent", command: agentShellCommand(agent) },
      { name: "Watching", command: watchingShellCommand(agent) },
    ],
  });
  const [agentTab, watching] = listWindows(session);
  let restoreOrigin = () => {};
  try {
    const pane = await agentPane(agentTab.windowId);
    await openTab(page, agentTab.windowId, mobile);
    restoreOrigin = pinOrigin(new URL(page.url()).origin);
    await beat(page, 1_500);

    await runInPane(pane, 'echo "BROWSER=$BROWSER"');
    await beat(page, 1_500);

    await runInPane(pane, `xdg-open http://localhost:${report.port}/report`);
    const frame = page.frameLocator('iframe[title="Proxied content"]');
    await waitFor(
      async () =>
        paneText(pane).includes("not found") ||
        (await frame.getByRole("heading", { name: REPORT_TITLE }).isVisible()),
      15_000,
    );
    await beat(page, 2_500);

    await runInPane(pane, `xdg-open ${PR_URL}`);
    await waitFor(
      async () =>
        paneText(pane).split("not found").length > 2 ||
        (await page.getByTestId("web-tile-error").isVisible()),
      15_000,
    );
    await beat(page, 2_500);

    await openTab(page, watching.windowId, mobile);
    await beat(page);
    await runInPane(pane, `xdg-open http://localhost:${report.port}/report#summary`, 200);
    const show = page.getByTestId("toast-stack").getByRole("button", { name: "Show", exact: true });
    if (await waitFor(() => show.isVisible(), 8_000)) {
      await beat(page, 1_500);
      await show.click();
    }
    await beat(page, 3_000);
  } finally {
    restoreOrigin();
    killSession(session);
  }
});
