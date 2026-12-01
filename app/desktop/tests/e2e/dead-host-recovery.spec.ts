/**
 * Dead-host recovery e2e: an unreachable active host loads welcome recover
 * mode in its persistent view, with healthy and unreachable alternates.
 *
 * Shared setup: beforeEach reserves a loopback port with no listener, writes
 * an isolated hosts.json with that dead host active, the real rig as healthy
 * alternate, and another dead URL host, then launches the compiled shell.
 * afterEach closes the shell and removes the temp config home. All tests use
 * the real recover page produced by the main-frame failure, never a direct
 * file:// navigation or a mocked bridge. Dots and actions are exercised through
 * Playwright; persistence assertions read only the fixture's own hosts.json.
 */
import { test, expect, type ElectronApplication, type Page } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync, mkdirSync } from "node:fs";
import http from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { attachedOrigin, findPage, hostOrigins, launchShell, userDataDir } from "./_shell";

const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;
let app: ElectronApplication;
let configHome: string;
let deadOrigin: string;
let secondDeadOrigin: string;

async function reserveDeadOrigin(): Promise<string> {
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
  return `http://127.0.0.1:${port}`;
}

async function recoverPage(): Promise<Page> {
  const page = await findPage(app, (url) => url.includes("welcome.html?recover=1"), READY_TIMEOUT);
  await expect(page.getByRole("heading", { name: "Fix it", exact: true })).toBeVisible({
    timeout: READY_TIMEOUT,
  });
  await page.waitForLoadState("load");
  return page;
}

test.beforeEach(async () => {
  deadOrigin = await reserveDeadOrigin();
  secondDeadOrigin = await reserveDeadOrigin();
  configHome = mkdtempSync(join(tmpdir(), "rk-desktop-recover-"));
  const dir = userDataDir(configHome);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "hosts.json"), JSON.stringify({
    version: 1,
    activeId: "dead",
    hosts: [
      { id: "dead", name: "Dead local", url: deadOrigin, accentColor: "#5b8af0" },
      { id: "healthy", name: "Healthy alternate", url: hostOrigins().b },
      { id: "other-dead", name: "Other dead", url: secondDeadOrigin },
    ],
  }));
  app = await launchShell(configHome);
});

test.afterEach(async () => {
  await app?.close();
  rmSync(configHome, { recursive: true, force: true });
});

/**
 * Proves: a real failed main-frame load renders the three-part recover page
 * with the failed host excluded, one healthy and one unreachable dot, and the
 * add form folded by default.
 *
 * Steps:
 * 1. Launch the dead active host and wait for recover mode.
 * 2. Assert Fix it, alternate hosts, This host, and primary focus are present.
 * 3. Assert only the two alternate rows appear and their dots settle differently.
 * 4. Assert the add form is folded and the primary button has initial focus.
 */
test("recover mode lists alternate hosts with one-shot reachability", async () => {
  const page = await recoverPage();
  await expect(page.getByRole("heading", { name: "Or open another host" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "This host", exact: true })).toBeVisible();
  await expect(page.locator("#recover-hosts-list .host-row")).toHaveCount(2);
  await expect(page.locator("#recover-hosts-list")).not.toContainText("Dead local");
  await expect(page.locator('[data-host-id="healthy"]')).toHaveClass(/answering/, { timeout: READY_TIMEOUT });
  await expect(page.locator('[data-host-id="other-dead"]')).toHaveClass(/unreachable/, { timeout: READY_TIMEOUT });
  await expect(page.locator("#connect-form")).toBeHidden();
  await expect(page.locator("#recover-primary")).toBeFocused();
});

/**
 * Proves: the folded add-host control unfolds the shared URL and SSH forms,
 * and Escape folds them again without navigating away from recovery.
 *
 * Steps:
 * 1. Open recover mode and assert the add form starts hidden.
 * 2. Activate + Add a host… and assert the URL and SSH controls appear.
 * 3. Press Escape and assert the form folds while recover mode remains.
 */
test("add host unfolds and Escape folds the shared forms", async () => {
  const page = await recoverPage();
  await page.locator("#recover-add-toggle").click();
  await expect(page.locator("#connect-form")).toBeVisible();
  await expect(page.locator("#url")).toBeFocused();
  await expect(page.locator("#ssh-target")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.locator("#connect-form")).toBeHidden();
  await expect(page.locator("#recover-add-toggle")).toBeFocused();
});

/**
 * Proves: clicking an alternate host switches the failed window to that
 * host's real SPA rather than modifying the failed registration.
 *
 * Steps:
 * 1. Open recover mode and wait for the healthy alternate row.
 * 2. Click Healthy alternate.
 * 3. Assert the attached origin is the rig and the recover page is covered.
 */
test("an alternate host row switches the sender window", async () => {
  const page = await recoverPage();
  await page.locator("#recover-hosts-list .host-row").filter({ hasText: "Healthy alternate" }).click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(hostOrigins().b);
});

/**
 * Proves: Edit address saves the new origin through the sender-scoped recover
 * action and loads it in the same window.
 *
 * Steps:
 * 1. Open recover mode and activate Edit address.
 * 2. Replace the dead URL with the healthy rig origin and submit Save and retry.
 * 3. Assert the healthy SPA attaches and the failed registration now stores that origin.
 */
test("edit address saves and retries the failed host", async () => {
  const page = await recoverPage();
  await page.locator("#recover-edit-toggle").click();
  await expect(page.locator("#recover-edit-url")).toBeFocused();
  await page.locator("#recover-edit-url").fill(hostOrigins().b);
  await page.locator("#recover-edit-save").click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(hostOrigins().b);
  const stored = JSON.parse(readFileSync(join(userDataDir(configHome), "hosts.json"), "utf8")) as {
    hosts: { id: string; url: string }[];
  };
  expect(stored.hosts.find((host) => host.id === "dead")?.url).toBe(hostOrigins().b);
});

/**
 * Proves: Remove requires an in-page confirmation and then removes the failed
 * registration, falling back to the remaining host through the shared tail.
 *
 * Steps:
 * 1. Open recover mode and click Remove Dead local; assert the host is still stored.
 * 2. Confirm removal.
 * 3. Assert the healthy host attaches and hosts.json no longer contains dead.
 */
test("confirmed removal deletes the failed host and falls back", async () => {
  const page = await recoverPage();
  await page.locator("#recover-remove-toggle").click();
  await expect(page.locator("#recover-confirm-remove")).toBeVisible();
  const storePath = join(userDataDir(configHome), "hosts.json");
  expect(readFileSync(storePath, "utf8")).toContain('"id":"dead"');
  await page.locator("#recover-remove-confirm").click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(hostOrigins().b);
  expect(readFileSync(storePath, "utf8")).not.toContain('"id":"dead"');
});
