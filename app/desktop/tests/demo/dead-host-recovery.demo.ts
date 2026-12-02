/**
 * Demo: recover from a dead saved host without opening a terminal or the SPA.
 * A loopback port is closed before launch so the shell takes its real failed-
 * load path. RK_HOST/RK_PORT point the local daemon lookup at that same dead
 * origin, making this a stopped-local recovery with the autostart checkbox.
 * The after pass shows Start at boot, healthy/unreachable alternates, folded
 * add forms, inline edit, and confirmed removal. The base-compatible branch
 * records Also start at login (or the older Retry-only interstitial).
 *
 * Shared setup: beforeEach reserves a closed port, seeds that host plus a
 * healthy alternate, and opens a second recording window on the real rig so
 * the display recorder has its usual healthy starting page;
 * afterEach restores RK_HOST/RK_PORT; the shell and fixture cleanup stay in
 * `_demo.ts`, which also owns display recording and pacing. This spec is
 * authored for the Linux/Xvfb `just demo`
 * lane and does not attempt macOS recording.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import { findPage, hostOrigins, userDataDir } from "../e2e/_shell";
import http from "node:http";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

let deadOrigin = "";
let previousRkHost: string | undefined;
let previousRkPort: string | undefined;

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
  deadOrigin = `http://127.0.0.1:${port}`;
  previousRkHost = process.env.RK_HOST;
  previousRkPort = process.env.RK_PORT;
  process.env.RK_HOST = "127.0.0.1";
  process.env.RK_PORT = String(port);
  const dir = userDataDir(configHome);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "hosts.json"), JSON.stringify({
    version: 1,
    activeId: "dead",
    hosts: [
      { id: "dead", name: "This Mac (stale)", url: deadOrigin, accentColor: "#5b8af0" },
      { id: "healthy", name: "Healthy alternate", url: hostOrigins().b },
      { id: "recorder", name: "Recording host", url: hostOrigins().a },
    ],
  }));
  writeFileSync(join(dir, "windows.json"), JSON.stringify({
    version: 1,
    windows: [
      { hostId: "dead", route: "", bounds: { width: 1000, height: 760 } },
      { hostId: "recorder", route: "", bounds: { width: 1000, height: 760 } },
    ],
  }));
});

test.afterEach(() => {
  if (previousRkHost === undefined) delete process.env.RK_HOST;
  else process.env.RK_HOST = previousRkHost;
  if (previousRkPort === undefined) delete process.env.RK_PORT;
  else process.env.RK_PORT = previousRkPort;
});

test.describe("dead-host recovery demo", () => {
  /**
   * Proves: a failed host offers recovery actions and a route to another host;
   * editing and removal work from the shell-owned page itself.
   *
   * Steps:
   * 1. Launch the unreachable saved host and record the resulting failure page.
   *    On the base ref, assert Retry and stop.
   * 2. Assert the three recovery sections, the unchecked autostart label for
   *    this variant, healthy alternate, and folded form.
   * 3. Unfold + Add a host…, show the SSH/URL controls, then fold with Escape.
   * 4. Open Edit address, show the saved URL, and cancel with Escape.
   * 5. Open and cancel Remove, then switch to the healthy alternate.
   */
  test("a dead host can switch, unfold add forms, edit, or be removed", async ({ app, hostPage }) => {
    await beat(hostPage);
    const page = await findPage(app, (url) =>
      url.includes("interstitial.html") || url.includes("welcome.html?recover=1"), READY_TIMEOUT);
    await page.waitForLoadState("load");
    await page.bringToFront();
    await beat(page);

    if (page.url().includes("interstitial.html")) {
      await expect(page.getByRole("button", { name: "Retry", exact: true })).toBeVisible();
      await beat(page);
      return;
    }

    await expect(page.getByRole("heading", { name: "Fix it", exact: true })).toBeVisible();
    const autostartLabel = process.env.DEMO_VARIANT === "before" ? "Also start at login" : "Start at boot";
    await expect(page.locator("#recover-autostart")).toContainText(autostartLabel);
    await expect(page.locator("#recover-autostart-input")).not.toBeChecked();
    await beat(page);
    await expect(page.getByRole("heading", { name: "Or open another host" })).toBeVisible();
    await expect(page.getByRole("heading", { name: "This host", exact: true })).toBeVisible();
    await expect(page.locator('[data-host-id="healthy"]')).toHaveClass(/answering/, { timeout: READY_TIMEOUT });
    await expect(page.locator("#connect-form")).toBeHidden();
    await beat(page);

    await page.locator("#recover-add-toggle").click();
    await expect(page.locator("#ssh-target")).toBeVisible();
    await expect(page.locator("#url")).toBeVisible();
    await pace(page);
    await beat(page);
    await page.keyboard.press("Escape");
    await expect(page.locator("#connect-form")).toBeHidden();

    await page.locator("#recover-edit-toggle").click();
    await expect(page.locator("#recover-edit-url")).toHaveValue(deadOrigin);
    await beat(page);
    await page.keyboard.press("Escape");
    await expect(page.locator("#recover-edit-form")).toBeHidden();

    await page.locator("#recover-remove-toggle").click();
    await expect(page.locator("#recover-confirm-remove")).toBeVisible();
    await beat(page);
    await page.locator("#recover-remove-cancel").click();
    await expect(page.locator("#recover-confirm-remove")).toBeHidden();

    await page.locator("#recover-hosts-list .host-row").filter({ hasText: "Healthy alternate" }).click();
    const healthy = await findPage(app, (url) => url.startsWith(`${hostOrigins().b}/`), READY_TIMEOUT);
    await expect(healthy.getByTestId("shell-host-square")).toHaveCount(3, { timeout: READY_TIMEOUT });
    await beat(healthy, 1_500);
  });
});
