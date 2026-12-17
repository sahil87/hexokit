/**
 * Demo: Desktop shell `not-installed` recovery and Welcome page install command
 * URL cutover from `https://hexokit.com/install` to `https://shll.ai/install`.
 *
 * Shared setup: beforeEach reserves a closed loopback port and seeds `hosts.json`
 * + `windows.json` with that dead local host plus a healthy recording host on
 * the rig; `launchExtras` preloads `_not-installed-xk-stub.cjs` so the shell
 * deterministically sees `rk` as uninstalled without touching the host machine.
 * Authored for the Linux/Xvfb `just demo` shell lane.
 */
import { test, expect, beat, READY_TIMEOUT } from "./_demo";
import { findPage, hostOrigins, userDataDir } from "../e2e/_shell";
import http from "node:http";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

test.use({
  launchExtras: {
    preloads: [join(__dirname, "..", "e2e", "_not-installed-xk-stub.cjs")],
  },
});

test.beforeEach(async ({ configHome }) => {
  const server = http.createServer();
  const port = await new Promise<number>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      if (address === null || typeof address === "string") reject(new Error("no dead-port address"));
      else resolve(address.port);
    });
  });
  await new Promise<void>((resolve) => server.close(() => resolve()));
  const deadOrigin = `http://127.0.0.1:${port}`;
  const dir = userDataDir(configHome);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "hosts.json"), JSON.stringify({
    version: 1,
    activeId: "dead",
    hosts: [
      { id: "dead", name: "This Machine", url: deadOrigin, accentColor: "#5b8af0" },
      { id: "recorder", name: "Recording host", url: hostOrigins().a },
    ],
  }));
  writeFileSync(join(dir, "windows.json"), JSON.stringify({
    version: 1,
    windows: [
      { hostId: "dead", route: "", bounds: { width: 1000, height: 760 } },
      { hostId: null, route: "", bounds: { width: 1000, height: 760 } },
      { hostId: "recorder", route: "", bounds: { width: 1000, height: 760 } },
    ],
  }));
});

test.describe("shll-ai install url demo", () => {
  /**
   * Proves: When the local HexoKit CLI is not installed, both the dead-host
   * recovery screen (`recover.ts`) and the Welcome local-daemon hint
   * (`welcome.html`) display the canonical install one-liner.
   *
   * Steps:
   * 1. Wait for the failed local host to land on `welcome.html?recover=1` and
   *    bring that window to front.
   * 2. Assert the `not-installed` headline and expected install command
   *    (`https://hexokit.com/install` on `--before`, `https://shll.ai/install`
   *    on after) and dwell so the reviewer can read it.
   * 3. Bring the plain Welcome Host Hub window (`welcome.html` without
   *    `?recover=1`) to front, assert `#local-hint` displays the matching
   *    install one-liner, and dwell.
   */
  test("not-installed recovery and welcome hint show canonical install URL", async ({ app, hostPage }) => {
    await beat(hostPage);
    const expectedCmd = process.env.DEMO_VARIANT === "before"
      ? "curl -fsSL https://hexokit.com/install | sh"
      : "curl -fsSL https://shll.ai/install | sh";

    const recoverPage = await findPage(app, (url) => url.includes("welcome.html?recover=1"), READY_TIMEOUT);
    await recoverPage.waitForLoadState("load");
    await recoverPage.bringToFront();

    await expect(recoverPage.getByText(/HexoKit daemon isn't installed/i)).toBeVisible({ timeout: READY_TIMEOUT });
    const recoverInstall = recoverPage.locator("#recover-install");
    await expect(recoverInstall).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(recoverInstall).toHaveText(expectedCmd);
    await beat(recoverPage, 1_500);

    const welcomePage = await findPage(
      app,
      (url) => url.endsWith("/welcome.html") && !url.includes("recover=1"),
      READY_TIMEOUT,
    );
    await welcomePage.waitForLoadState("load");
    await welcomePage.bringToFront();

    const localHint = welcomePage.locator("#local-hint");
    await expect(localHint).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(localHint).toContainText(expectedCmd);
    await beat(welcomePage, 1_500);
  });
});
