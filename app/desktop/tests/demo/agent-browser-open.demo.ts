/**
 * Demo: an agent on a headless host opens links while the user watches from
 * the desktop app, recorded for PR evidence (`just demo agent-browser-open`,
 * shell lane). The native web tile renders sites that refuse framing, so the
 * PR link appears as the real page here, where the web lane shows the tile's
 * Open-in-browser fallback.
 *
 * Shared setup: one session with an "Agent" tab on the rig's isolated server,
 * a real loopback report server, the tree's own `rk agent setup --yes` in a
 * temporary home, and the rig's covering origin pinned to host e2e-a and
 * restored afterwards (see frontend/tests/demo/_agent-opener.ts). The
 * `_demo.ts` fixture supplies the launched shell, the host page and the
 * display recording.
 */
import { test, beat } from "./_demo";
import { createSession, killSession, listWindows, TMUX_SERVER } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins } from "../e2e/_shell";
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
  type AgentHome,
  type ReportServer,
} from "../../../frontend/tests/demo/_agent-opener";
import type { ElectronApplication } from "@playwright/test";

const session = `demo-agent-link-shell-${Date.now()}`;
let agent: AgentHome;
let report: ReportServer;

// The build runs before the shell launches, so the recording opens on the
// agent tab almost at once rather than idling on the Host page.
test.beforeAll(async () => {
  test.setTimeout(180_000);
  agent = installAgentHome("../backend");
  report = await startReportServer();
});

test.afterAll(async () => {
  await report?.close();
  agent?.cleanup();
});

function guestShowing(app: ElectronApplication, match: { title?: string; urlPart?: string }): Promise<boolean> {
  return app.evaluate(({ webContents }, m) =>
    webContents.getAllWebContents().some((c) =>
      (m.title !== undefined && c.getTitle() === m.title) ||
      (m.urlPart !== undefined && c.getURL().includes(m.urlPart)),
    ), match);
}

/**
 * Proves: in the desktop app, links an agent opens on a headless host render
 * in the calling tab's native web tile, including GitHub, which refuses
 * framing. The base tree shows `BROWSER=` empty and `xdg-open: command not
 * found` instead.
 *
 * Steps:
 * 1. Install the opener, start the agent shell, open the Agent tab in the app.
 * 2. Run `echo "BROWSER=$BROWSER"`, then `xdg-open` on the local report.
 * 3. Run `xdg-open` on the PR link and let the native page load.
 */
test("agent links open in the desktop app's native web tile", async ({ app, hostPage }) => {
  test.setTimeout(240_000);
  createSession(session, { windows: [{ name: "Agent", command: agentShellCommand(agent) }] });
  const [agentTab] = listWindows(session);
  const origin = hostOrigins().a;
  const restoreOrigin = pinOrigin(origin);
  try {
    const pane = await agentPane(agentTab.windowId);
    await hostPage.goto(`${origin}/${TMUX_SERVER}/${agentTab.windowId.slice(1)}`);
    await hostPage.getByTestId("status-bar").locator("[aria-label='Connected']").waitFor({ timeout: 15_000 });
    await beat(hostPage, 1_500);

    await runInPane(pane, 'echo "BROWSER=$BROWSER"');
    await beat(hostPage, 1_500);

    await runInPane(pane, `xdg-open http://localhost:${report.port}/report`);
    await waitFor(
      async () => paneText(pane).includes("not found") || (await guestShowing(app, { title: REPORT_TITLE })),
      15_000,
    );
    await beat(hostPage, 2_500);

    await runInPane(pane, `xdg-open ${PR_URL}`);
    await waitFor(
      async () => paneText(pane).split("not found").length > 2 || (await guestShowing(app, { urlPart: "github.com" })),
      20_000,
    );
    await beat(hostPage, 4_000);
  } finally {
    restoreOrigin();
    killSession(session);
  }
});
