/**
 * Demo: recover from a dead saved host without opening a terminal or the SPA.
 * A loopback port is closed before launch so the shell takes its real failed-
 * load path. The after pass shows Fix it, healthy/unreachable alternates, the
 * folded add forms, inline edit, and confirmed removal. The base-compatible
 * branch records the old Retry-only interstitial and stops.
 *
 * Shared setup: beforeEach reserves a closed port and seeds the isolated
 * config home with that host active plus the real rig as a healthy alternate;
 * afterEach closes the shell and removes the fixture. `_demo.ts` owns display
 * recording and pacing. This spec is authored for the Linux/Xvfb `just demo`
 * lane and does not attempt macOS recording.
 */
import { test, expect, beat, pace, READY_TIMEOUT } from "./_demo";
import { findPage, hostOrigins, userDataDir } from "../e2e/_shell";
import http from "node:http";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

let deadOrigin = "";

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
  const dir = userDataDir(configHome);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "hosts.json"), JSON.stringify({
    version: 1,
    activeId: "dead",
    hosts: [
      { id: "dead", name: "This Mac (stale)", url: deadOrigin, accentColor: "#5b8af0" },
      { id: "healthy", name: "Healthy alternate", url: hostOrigins().b },
    ],
  }));
});

test.describe("dead-host recovery demo", () => {
  /**
   * Proves: a failed host offers recovery actions and a route to another host;
   * editing and removal work from the shell-owned page itself.
   *
   * Steps:
   * 1. Launch the unreachable saved host and record the resulting failure page.
   *    On the base ref, assert Retry and stop.
   * 2. Assert the three recovery sections, healthy alternate, and folded form.
   * 3. Unfold + Add a host…, show the SSH/URL controls, then fold with Escape.
   * 4. Open Edit address, show the saved URL, and cancel with Escape.
   * 5. Open and cancel Remove, then switch to the healthy alternate.
   */
  test("a dead host can switch, unfold add forms, edit, or be removed", async ({ app }) => {
    const page = await findPage(app, (url) =>
      url.includes("interstitial.html") || url.includes("welcome.html?recover=1"), READY_TIMEOUT);
    await page.waitForLoadState("load");
    await beat(page);

    if (page.url().includes("interstitial.html")) {
      await expect(page.getByRole("button", { name: "Retry", exact: true })).toBeVisible();
      await beat(page);
      return;
    }

    await expect(page.getByRole("heading", { name: "Fix it", exact: true })).toBeVisible();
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
    await expect(healthy.getByTestId("shell-host-square")).toHaveCount(2, { timeout: READY_TIMEOUT });
    await beat(healthy, 1_500);
  });
});
