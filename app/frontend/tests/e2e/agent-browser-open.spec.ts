import { test, expect, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { gotoWindow, openPalette, switchToWindow } from "./_ready";
import { createSession, killSession, listWindows, TMUX_SERVER } from "./_tmux";

/**
 * Each test starts two windows on the isolated rig server and removes the
 * session afterwards. Browser-level
 * routes supply the framed content and the external frame check response,
 * while the real POST, tmux options, state socket and viewer navigation run
 * end to end against the rig.
 */
const session = `e2e-agent-link-${Date.now()}`;
const tabName = "Agent workspace";

function callingPane(windowId: string): string {
  return execFileSync("tmux", ["-L", TMUX_SERVER, "display-message", "-p", "-t", windowId, "#{pane_id}"], {
    encoding: "utf8",
    timeout: 5_000,
  }).trim();
}

async function openForAgent(page: Page, windowId: string, url: string) {
  const response = await page.request.post(`/api/windows/${windowId}/open-url`, {
    data: { url, pane: callingPane(windowId), server: TMUX_SERVER },
  });
  expect(response.status(), await response.text()).toBe(200);
  expect(await response.json()).toEqual({ ok: true, shown: true });
}

test.beforeEach(() => createSession(session, { windows: ["Watching", tabName] }));
test.afterEach(() => killSession(session));

/**
 * Proves: an agent link is shown in the calling tab's web surface, and the
 * toast's Show action and the palette can reach it from another tab.
 *
 * Steps:
 * 1. Open the Watching tab, stub the iframe content and post the agent's open.
 * 2. Click Show and assert the iframe renders the page in the calling tab.
 * 3. Return to the watching tab and reach the link again from the palette.
 */
test("agent link opens in its own tab and is reachable by toast and palette", async ({ page }) => {
  const [watching, agent] = listWindows(session);
  await gotoWindow(page, TMUX_SERVER, watching.windowId);
  await page.route("**/proxy/4321/**", (route) =>
    route.fulfill({ contentType: "text/html", body: "<h1>Agent's report</h1>" }),
  );
  await openForAgent(page, agent.windowId, ":4321");

  const toast = page.getByTestId("toast-stack");
  await expect(toast).toContainText(`Agent opened localhost:4321 in ${tabName}`);
  await toast.getByRole("button", { name: "Show", exact: true }).click();
  const report = page.frameLocator('iframe[title="Proxied content"]').getByRole("heading", { name: "Agent's report" });
  await expect(report).toBeVisible();

  await switchToWindow(page, watching.windowId);
  const palette = await openPalette(page);
  await palette.fill("Show last agent link");
  await palette.press("Enter");
  await expect(report).toBeVisible();
});

/**
 * Proves: an external agent link opened on the current tab reaches the
 * iframe engine's refusal surface and its existing browser escape hatch.
 *
 * Steps:
 * 1. Navigate to the calling tab and stub a framing refusal.
 * 2. Post the external link for that tab.
 * 3. Assert the refusal, the in-tile fallback button and the absence of a toast.
 */
test("an agent link that refuses framing reaches the browser fallback", async ({ page }) => {
  const [, agent] = listWindows(session);
  await gotoWindow(page, TMUX_SERVER, agent.windowId);
  await page.route("/api/frame-check*", (route) =>
    route.fulfill({ json: { reachable: true, embeddable: false, status: 200, reason: "X-Frame-Options: DENY" } }),
  );
  await page.route("https://refuses-frame.example/**", (route) => route.abort());
  await openForAgent(page, agent.windowId, "https://refuses-frame.example/report");
  const error = page.getByTestId("web-tile-error");
  await expect(error).toContainText("refuses-frame.example refuses embedding");
  await expect(error.getByRole("button", { name: "Open in browser" })).toBeVisible();
  await expect(page.getByText(`Agent opened refuses-frame.example in ${tabName}`)).toHaveCount(0);
});
