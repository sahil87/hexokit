import { test, expect, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import { accessSync, constants, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, statSync, symlinkSync } from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join, resolve } from "node:path";
import { gotoWindow, openPalette, switchToWindow } from "./_ready";
import { createSession, killSession, listWindows, TMUX_SERVER } from "./_tmux";

/**
 * Each test starts two windows on the isolated rig server and removes the
 * session afterwards. The toast case installs the real opener in a temporary
 * home and launches it in a split on the rig. The rig's origin is restored
 * after the test. Browser routes supply iframe content and the external
 * frame-check response while tmux and the viewer state socket run normally.
 */
const session = `e2e-agent-link-${Date.now()}`;
const tabName = "Agent workspace";

test.describe.configure({ timeout: 30_000 });

const originOption = "@rk_srv_origin";

function tmux(args: string[]): string {
  if (!TMUX_SERVER.startsWith("rk-test-e2e-")) {
    throw new Error("Agent browser test requires the isolated e2e tmux socket");
  }
  return execFileSync("tmux", ["-L", TMUX_SERVER, ...args], {
    encoding: "utf8",
    timeout: 5_000,
  }).trim();
}

function resolveTmuxExecutable(): string {
  for (const dir of (process.env.PATH ?? "").split(delimiter)) {
    if (!dir) continue;
    const candidate = resolve(dir, "tmux");
    try {
      if (!statSync(candidate).isFile()) continue;
      accessSync(candidate, constants.X_OK);
      const head = readFileSync(candidate).subarray(0, 512).toString();
      if (head.includes("managed-by: rk agent-setup (tmux guard shim)") || head.includes("tmux-guard")) continue;
      return realpathSync(candidate);
    } catch {
      // Keep looking if an entry disappears or is inaccessible.
    }
  }
  throw new Error("The agent opener fixture needs a real tmux executable on PATH");
}

function installOpener(home: string) {
  const bin = join(home, "bin");
  mkdirSync(bin);
  symlinkSync(resolveTmuxExecutable(), join(bin, "tmux"));
  const rk = join(bin, "rk");
  const backend = resolve(process.cwd(), "../backend");
  execFileSync("go", ["build", "-o", rk, "./cmd/rk"], { cwd: backend, timeout: 25_000 });
  const path = [bin, join(backend, "internal/gigfacts/testdata"), "/usr/bin", "/bin"].join(delimiter);
  execFileSync(rk, ["agent", "setup", "--yes"], {
    env: { HOME: home, PATH: path },
    timeout: 5_000,
  });
  return { path, executable: join(home, ".local", "share", "rk", "shims", "rk-browser") };
}

function callingPane(windowId: string): string {
  return tmux(["display-message", "-p", "-t", windowId, "#{pane_id}"]);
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
 * 1. Install the opener in a temporary home, make Watching tmux's active window, open it and launch the shim in the agent tab.
 * 2. Click Show and assert the iframe renders the page in the calling tab.
 * 3. Return to the watching tab and reach the link again from the palette.
 */
test("agent link opens in its own tab and is reachable by toast and palette", async ({ page }) => {
  const [watching, agent] = listWindows(session);
  const home = mkdtempSync(join(tmpdir(), "rk-agent-browser-open-"));
  const priorOrigin = tmux(["show-options", "-sqv", originOption]);
  try {
    const opener = installOpener(home);
    // The session's last-created window is tmux's active one, and the viewer
    // follows tmux's active window. Select Watching first so a late follow
    // cannot move the viewer onto the calling tab, where no toast is shown.
    tmux(["select-window", "-t", watching.windowId]);
    await gotoWindow(page, TMUX_SERVER, watching.windowId);
    await expect(page.getByRole("button", { name: "Rename tab Watching" })).toBeVisible();
    await page.route("**/proxy/4321/**", (route) =>
      route.fulfill({ contentType: "text/html", body: "<h1>Agent's report</h1>" }),
    );
    tmux(["set-option", "-s", originOption, new URL(page.url()).origin]);
    tmux([
      "split-window", "-d", "-t", agent.windowId, "/usr/bin/env",
      `HOME=${home}`, `PATH=${opener.path}`, "BROWSER=rk-browser", opener.executable, ":4321",
    ]);

    const toast = page.getByTestId("toast-stack");
    await expect(toast).toContainText(`Agent opened localhost:4321 in ${tabName}`);
    await toast.getByRole("button", { name: "Show", exact: true }).click();
    const report = page.frameLocator('iframe[title="Proxied content"]').getByRole("heading", { name: "Agent's report" });
    const agentRoute = new RegExp(`/${agent.windowId.slice(1)}$`);
    await expect(page).toHaveURL(agentRoute);
    await expect(report).toBeVisible();

    await switchToWindow(page, watching.windowId);
    const palette = await openPalette(page);
    await palette.fill("Show last agent link");
    await palette.press("Enter");
    await expect(page).toHaveURL(agentRoute);
    await expect(report).toBeVisible();
  } finally {
    if (priorOrigin) {
      tmux(["set-option", "-s", originOption, priorOrigin]);
    } else {
      tmux(["set-option", "-su", originOption]);
    }
    rmSync(home, { recursive: true, force: true });
  }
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
