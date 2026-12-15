// Replay the same wire data against both builds to isolate unread handling.
// Backend detection is exercised separately with real CLI turns.
import { beat, expect, test } from "./_demo";
import { emitSessions, mockStateSocket } from "../e2e/_state-socket-mock";

const server = "default";
function sessions(state: string, cancelled = false) {
  const windows = ["claude", "gemini", "copilot", "agy"].map((agent, index) => {
    const agentState = index === 0 ? "idle" : state;
    return {
      windowId: `@${index + 1}`, index, name: agent, worktreePath: "/tmp/demo",
      activity: "idle", activityTimestamp: 0, isActiveWindow: index === 0,
      agentProvider: agent, agentState, agentSessionRef: agent,
      panes: [{
        paneId: `%${index + 1}`, paneIndex: 0, command: agent, cwd: "/tmp/demo",
        isActive: true, agentProvider: agent, agentSessionRef: agent, agentState,
        agentInterrupted: index !== 0 && cancelled,
      }],
    };
  });
  return JSON.stringify([{ name: "review", windows }]);
}

test("cancelled turns stay read and later answers turn green", async ({ page }, info) => {
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/servers", route => route.fulfill({ json: [{ name: server, sessionCount: 1 }] }));
  await page.route("**/api/windows/*/select*", route => route.fulfill({ json: { ok: true } }));
  await mockStateSocket(page, { sessions: sessions("active") });
  await page.goto(`/${server}/1`);
  if (info.project.name === "mobile") {
    await page.getByRole("button", { name: "Toggle navigation" }).click();
  }
  const nav = page.getByRole("navigation", { name: "Groups" });
  const running = nav.locator('[role="img"][data-execution="working"]');
  const unread = nav.getByTestId("row-unread-dot");
  await expect(running).toHaveCount(3);
  await beat(page, 1800);
  emitSessions(server, sessions("idle", true));
  await expect(running).toHaveCount(0);
  await expect(unread).toHaveCount(process.env.DEMO_VARIANT === "before" ? 3 : 0);
  await beat(page, 2400);
  emitSessions(server, sessions("active"));
  await expect(running).toHaveCount(3);
  await beat(page, 1800);
  emitSessions(server, sessions("idle"));
  await expect(unread).toHaveCount(3);
  await beat(page, 2200);
});
