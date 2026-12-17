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
 * The autostart-failure test points RK_HOST/RK_PORT at its dead origin and
 * preloads `_recover-xk-stub.cjs`, which emulates a successful daemon start
 * and a failed registration without touching the host's real service manager.
 * The shll-install test points SHLL_HOME at a temp root holding an `rk` stub and
 * launches with the bare PATH of an app opened from the Dock.
 * Each case snapshots RK_HOST and RK_PORT and restores them in afterEach.
 */
import { test, expect, type ElectronApplication, type Page } from "@playwright/test";
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync, mkdirSync } from "node:fs";
import http from "node:http";
import net from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { attachedOrigin, findPage, hostOrigins, launchShell, userDataDir, viewTree } from "./_shell";

const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;
let app: ElectronApplication;
let configHome: string;
let deadOrigin: string;
let secondDeadOrigin: string;

/** The describe whose tests seed the stale-port primary fixture. */
const STALE_PORT_DESCRIBE = "stale-port recovery";
/** The describe whose failed host accepts connections but never answers. */
const UNRESPONSIVE_DESCRIBE = "unresponsive host";
/** The describe that exercises a failed boot registration after a successful start. */
const AUTOSTART_DESCRIBE = "autostart failure";
/** The describe whose only `rk` is in shll's managed bin dir, off PATH. */
const SHLL_INSTALL_DESCRIBE = "shll install";
/** The PATH macOS gives an app opened from the Dock or Finder. */
const GUI_PATH = "/usr/bin:/bin:/usr/sbin:/sbin";
let hungServer: { close: () => Promise<void> } | null = null;
let previousRkHost: string | undefined;
let previousRkPort: string | undefined;

/** A loopback server that accepts every connection and never responds — the
 *  stand-in for a black-holed host: Chromium alone would wait minutes. */
async function startHungServer(): Promise<{ origin: string; close: () => Promise<void> }> {
  const sockets = new Set<net.Socket>();
  const server = net.createServer((socket) => {
    sockets.add(socket);
    socket.on("close", () => sockets.delete(socket));
  });
  const port = await new Promise<number>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      if (address === null || typeof address === "string") reject(new Error("no hung-server address"));
      else resolve(address.port);
    });
  });
  return {
    origin: `http://127.0.0.1:${port}`,
    close: () => new Promise<void>((resolve) => {
      for (const socket of sockets) socket.destroy();
      server.close(() => resolve());
    }),
  };
}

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

/** Ids in the fixture's own hosts.json (the shell may rewrite its formatting). */
function storedHostIds(): string[] {
  const stored = JSON.parse(readFileSync(join(userDataDir(configHome), "hosts.json"), "utf8")) as {
    hosts: { id: string }[];
  };
  return stored.hosts.map((host) => host.id);
}

/**
 * A minimal `rk` on PATH for runners without the real CLI (CI's desktop lane
 * has none, so the shell would report "not installed"): `--version` and
 * `url` — all the running-daemon path calls — with `rk url` naming the rig's
 * 127.0.0.1 origin. The shell resolves the fixed shll and brew locations
 * FIRST, so a machine with rk installed uses the real binary (same answers
 * under the harness RK_PORT).
 */
function writeRkStub(binDir: string, origin: string): string {
  mkdirSync(binDir, { recursive: true });
  const stub = join(binDir, "rk");
  writeFileSync(stub, [
    "#!/bin/sh",
    'case "$1" in',
    '  --version) echo "hexokit version v0.0.0-e2e" ;;',
    `  url) echo "${origin}" ;;`,
    '  *) echo "rk e2e stub: unsupported: $*" >&2; exit 2 ;;',
    "esac",
    "",
  ].join("\n"));
  chmodSync(stub, 0o755);
  return binDir;
}

async function recoverPage(timeout = READY_TIMEOUT): Promise<Page> {
  const page = await findPage(app, (url) => url.includes("welcome.html?recover=1"), timeout);
  await expect(page.getByRole("heading", { name: "Fix it", exact: true })).toBeVisible({
    timeout: READY_TIMEOUT,
  });
  await page.waitForLoadState("load");
  return page;
}

test.beforeEach(async ({}, testInfo) => {
  previousRkHost = process.env.RK_HOST;
  previousRkPort = process.env.RK_PORT;
  // Decided from the title path, not a describe-scoped hook: Playwright runs
  // this outer hook FIRST, so a flag set by an inner hook would be too late.
  const stalePrimaryFixture = testInfo.titlePath.includes(STALE_PORT_DESCRIBE);
  if (testInfo.titlePath.includes(UNRESPONSIVE_DESCRIBE)) {
    const hung = await startHungServer();
    hungServer = hung;
    deadOrigin = hung.origin;
  } else {
    deadOrigin = await reserveDeadOrigin();
  }
  secondDeadOrigin = await reserveDeadOrigin();
  configHome = mkdtempSync(join(tmpdir(), "rk-desktop-recover-"));
  const dir = userDataDir(configHome);
  mkdirSync(dir, { recursive: true });
  const healthyHost = {
    id: "healthy",
    name: "Healthy alternate",
    url: hostOrigins().b,
  };
  const otherDeadHost = { id: "other-dead", name: "Other dead", url: secondDeadOrigin };
  const failedHost = { id: "dead", name: "Dead local", url: deadOrigin, accentColor: "#5b8af0" };
  writeFileSync(join(dir, "hosts.json"), JSON.stringify({
    version: 1,
    activeId: stalePrimaryFixture ? "healthy" : "dead",
    hosts: stalePrimaryFixture
      ? [failedHost, otherDeadHost, healthyHost]
      : [failedHost, healthyHost, otherDeadHost],
  }));
  if (stalePrimaryFixture) {
    writeFileSync(join(dir, "windows.json"), JSON.stringify({
      version: 1,
      windows: [{ hostId: "dead", route: "", bounds: { width: 1000, height: 760 } }],
    }));
  }
  const autostartFixture = testInfo.titlePath.includes(AUTOSTART_DESCRIBE);
  if (autostartFixture) {
    process.env.RK_HOST = "127.0.0.1";
    process.env.RK_PORT = new URL(deadOrigin).port;
  }
  let launch: Parameters<typeof launchShell>[1] = {};
  if (autostartFixture) {
    launch = { preloads: [join(__dirname, "_recover-xk-stub.cjs")], env: { RK_E2E_DEAD_ORIGIN: deadOrigin } };
  } else if (stalePrimaryFixture) {
    const binDir = writeRkStub(join(configHome, "rk-stub-bin"), hostOrigins().a);
    launch = { env: { PATH: `${binDir}:${process.env.PATH ?? ""}` } };
  } else if (testInfo.titlePath.includes(SHLL_INSTALL_DESCRIBE)) {
    const shllHome = join(configHome, "shll");
    writeRkStub(join(shllHome, "bin"), deadOrigin);
    launch = { env: { SHLL_HOME: shllHome, PATH: GUI_PATH } };
  }
  app = await launchShell(configHome, launch);
});

test.afterEach(async () => {
  await app?.close();
  await hungServer?.close();
  hungServer = null;
  if (previousRkHost === undefined) delete process.env.RK_HOST;
  else process.env.RK_HOST = previousRkHost;
  if (previousRkPort === undefined) delete process.env.RK_PORT;
  else process.env.RK_PORT = previousRkPort;
  previousRkHost = undefined;
  previousRkPort = undefined;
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
 * Proves: the folded add-host control unfolds the shared URL form in the
 * Other-host section before This host, and Escape folds it without navigating
 * away from recovery.
 *
 * Steps:
 * 1. Open recover mode and assert the add form starts hidden.
 * 2. Activate + Add a host… and assert the URL form appears inside #recover-other.
 * 3. Press Escape and assert the form folds while recover mode remains.
 */
test("add host unfolds and Escape folds the shared form", async () => {
  const page = await recoverPage();
  await expect(page.locator("#connect-form")).toBeHidden();
  await expect(page.locator("#ssh")).toHaveCount(0);
  await page.locator("#recover-add-toggle").click();
  await expect(page.locator("#connect-form")).toBeVisible();
  await expect(page.locator("#url")).toBeFocused();
  await expect(page.locator("#recover-other #connect-form")).toBeVisible();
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

test.describe(SHLL_INSTALL_DESCRIBE, () => {
  /**
   * Proves: an `rk` that exists only in shll's managed bin dir is found by an
   * app with no shell PATH, so a stopped daemon offers Start instead of
   * claiming HexoKit is not installed.
   *
   * Steps:
   * 1. Launch (via the outer hook's title-path check) with SHLL_HOME holding
   *    the only reachable `rk` stub and the Dock's bare PATH.
   * 2. Assert the recover headline says the daemon isn't running.
   * 3. Assert the primary action is Start the daemon, with no install command.
   */
  test("an rk installed by shll is found without a shell PATH", async () => {
    const page = await recoverPage();
    await expect(page.locator("#recover-headline")).toContainText("The HexoKit daemon isn't running on", {
      timeout: READY_TIMEOUT,
    });
    await expect(page.locator("#recover-primary")).toHaveText("Start the daemon");
    await expect(page.locator("#recover-install")).toBeHidden();
  });
});

test.describe(STALE_PORT_DESCRIBE, () => {
  /**
   * Proves: the stale-port primary re-points the failed registration to the
   * already-running configured daemon and attaches the UPDATED origin when a
   * different healthy host is the cosmetic active/fallback host. The healthy
   * cosmetic-active alternate remains listed because exclusion uses `current`.
   *
   * Steps:
   * 1. Seed (before launch, via the outer hook's title-path check) a healthy
   *    cosmetic-active host, a restored window on the failed host, and an
   *    `rk` stub on PATH for runners without the CLI; assert
   *    the failed window's recover page lists the healthy alternate, then
   *    open an independent failed view through the shell:new-window bridge.
   * 2. Switch the first window to the healthy alternate through its
   *    servers.switch bridge and record its focus event, then click the
   *    second window's real recover primary button (Start at boot unchecked).
   * 3. Assert no replacement load requests the stale origin, the failed ID is
   *    re-pointed, and a configured-origin SPA attaches without a duplicate
   *    registration.
   */
  test("stale-port primary attaches the updated configured origin", async () => {
    const page = await recoverPage();
    await expect(page.locator("#recover-headline")).toContainText("Nothing answers at");
    await expect(page.locator("#recover-primary")).toHaveText(`Use :${new URL(hostOrigins().a).port}`);
    await expect(page.locator('[data-host-id="healthy"]')).toHaveClass(/answering/, { timeout: READY_TIMEOUT });
    const failedWindowId = await app.evaluate(({ BrowserWindow }) =>
      BrowserWindow.getAllWindows().find((win) =>
        win.contentView.children.some((view) =>
          "webContents" in view && view.webContents.getURL().includes("welcome.html?recover=1")))?.id ?? null);
    expect(failedWindowId).not.toBeNull();
    await page.evaluate(async () => {
      const shell = (window as unknown as { runkitShell?: { windows?: { newWindow?: () => Promise<unknown> } } }).runkitShell;
      const newWindow = shell?.windows?.newWindow;
      if (!newWindow) throw new Error("shell:new-window bridge missing");
      const result = await newWindow();
      if (typeof result === "object" && result !== null && "ok" in result && result.ok !== true) {
        throw new Error(JSON.stringify(result));
      }
    });
    await expect.poll(() => app.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows().length),
    { timeout: READY_TIMEOUT }).toBe(2);
    const secondWindowId = await app.evaluate(({ BrowserWindow }, id) =>
      BrowserWindow.getAllWindows().find((win) => win.id !== id)?.id ?? null, failedWindowId);
    expect(secondWindowId).not.toBeNull();
    await expect.poll(() => app.evaluate(({ BrowserWindow }, id) =>
      BrowserWindow.fromId(id)?.contentView.children.map((view) =>
        "webContents" in view ? view.webContents.getURL() : "plain"), secondWindowId),
    { timeout: READY_TIMEOUT }).toContainEqual(expect.stringContaining("welcome.html?recover=1"));
    const switched = await page.evaluate(async () => {
      const shell = (window as unknown as { runkitShell?: { servers?: { switch?: (id: string) => Promise<unknown> } } }).runkitShell;
      const switchHost = shell?.servers?.switch;
      if (!switchHost) throw new Error("servers.switch bridge missing");
      return await switchHost("healthy");
    });
    expect(switched).toEqual({ ok: true });
    await app.evaluate(({ BrowserWindow }, id) => BrowserWindow.fromId(id)?.emit("focus"), failedWindowId);
    await expect.poll(() => JSON.parse(readFileSync(join(userDataDir(configHome), "hosts.json"), "utf8")).activeId)
      .toBe("healthy");
    await expect.poll(() => app.evaluate(({ BrowserWindow }, id) =>
      BrowserWindow.fromId(id)?.contentView.children.some((view) =>
        "webContents" in view && view.getVisible() && view.webContents.getURL().startsWith("http://localhost:")),
    failedWindowId), { timeout: READY_TIMEOUT }).toBe(true);
    await app.evaluate(({ webContents }) => {
      const history: string[] = [];
      Reflect.set(globalThis, "__recoverLoadUrls", history);
      const first = webContents.getAllWebContents()[0];
      const prototype = Object.getPrototypeOf(first) as { loadURL: (url: string, options?: Electron.LoadURLOptions) => Promise<void> };
      const original = prototype.loadURL;
      Reflect.set(prototype, "loadURL", function (this: Electron.WebContents, url: string, options?: Electron.LoadURLOptions) {
        history.push(url);
        return original.call(this, url, options);
      });
    });
    // Both windows hold a recover view at the same URL; mark the second
    // window's view so its Playwright page can be told apart, then click its
    // real primary button.
    await app.evaluate(async ({ BrowserWindow }, id) => {
      const view = BrowserWindow.fromId(id)?.contentView.children.find((child) =>
        "webContents" in child && child.webContents.getURL().includes("welcome.html?recover=1"));
      if (!view || !("webContents" in view)) throw new Error("second recover view missing");
      await view.webContents.executeJavaScript("window.__e2eSecondRecover = true");
    }, secondWindowId);
    let secondPage: Page | undefined;
    for (const candidate of app.windows()) {
      if (!candidate.url().includes("welcome.html?recover=1")) continue;
      if (await candidate.evaluate(() => Reflect.get(window, "__e2eSecondRecover") === true)) {
        secondPage = candidate;
      }
    }
    if (!secondPage) throw new Error("second recover page not found");
    await expect(secondPage.locator("#recover-autostart")).toContainText("Start at boot");
    await expect(secondPage.locator("#recover-autostart-input")).not.toBeChecked();
    await secondPage.locator("#recover-primary").click();
    await expect.poll(() => app.evaluate(({ BrowserWindow }, id) =>
      BrowserWindow.fromId(id)?.contentView.children.map((view) => ({
        url: "webContents" in view ? view.webContents.getURL() : "",
        visible: view.getVisible(),
      })), secondWindowId), { timeout: READY_TIMEOUT }).toContainEqual({
        url: hostOrigins().a + "/", visible: true,
      });
    const history = await app.evaluate(() =>
      Reflect.get(globalThis, "__recoverLoadUrls") as string[] | undefined);
    expect(history, JSON.stringify(history)).toContain(hostOrigins().a);
    expect(history).not.toContain(deadOrigin);
    const stored = JSON.parse(readFileSync(join(userDataDir(configHome), "hosts.json"), "utf8")) as {
      hosts: { id: string; url: string }[];
    };
    expect(stored.hosts.find((host) => host.id === "dead")?.url).toBe(hostOrigins().a);
    expect(stored.hosts.filter((host) => host.url === hostOrigins().a)).toHaveLength(1);
  });
});

test.describe(AUTOSTART_DESCRIBE, () => {
  test.skip(process.platform !== "linux", "Start at boot is offered only on Linux");

  /**
   * Proves: a failed Start at boot registration does not undo the successful
   * daemon connection, and the native warning carries the exact rk recovery
   * command instead of a generic registration failure. Linux only: the
   * checkbox is hidden on other platforms.
   *
   * Steps:
   * 1. Launch the stopped-local recover page with the rk stub preload, check
   *    Start at boot, and intercept the native warning dialog.
   * 2. Click Start the daemon and assert the new healthy origin stays attached.
   * 3. Assert the warning says start at boot could not be enabled and includes
   *    `sudo loginctl enable-linger parallels` from rk's error detail.
   */
  test("failed boot registration keeps the daemon connection and shows the rk error detail", async () => {
    const page = await recoverPage();
    await expect(page.locator("#recover-primary")).toHaveText("Start the daemon");
    await expect(page.locator("#recover-autostart")).toContainText("Start at boot");
    await app.evaluate(({ dialog }) => {
      Reflect.set(globalThis, "__recoverAutostartWarning", null);
      dialog.showMessageBox = async (_win, options) => {
        Reflect.set(globalThis, "__recoverAutostartWarning", options);
        return { response: 0 };
      };
    });
    await page.locator("#recover-autostart-input").check();
    await page.locator("#recover-primary").click();

    await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(deadOrigin);
    const warning = await app.evaluate(() =>
      Reflect.get(globalThis, "__recoverAutostartWarning") as { message: string; detail: string } | null);
    if (warning === null) throw new Error("autostart warning dialog was not shown");
    expect(warning.message).toBe("The daemon started, but start at boot could not be enabled");
    expect(warning.detail).toContain("sudo loginctl enable-linger parallels");
  });
});

test.describe(UNRESPONSIVE_DESCRIBE, () => {
  /**
   * Proves: a host that accepts the connection but never answers (the
   * black-holed-host case) shows the "Connecting to <host>…" overlay on top
   * of the window while it waits, then gets the recover page from the shell's
   * load watchdog within seconds — instead of a blank window until Chromium's
   * own multi-minute timeout — and the overlay leaves with the handover.
   *
   * Steps:
   * 1. Seed (via the outer hook's title-path check) the failed active host at
   *    a loopback server that accepts and never responds, then launch.
   * 2. Assert the topmost visible view becomes the connecting overlay naming
   *    the failed host.
   * 3. Wait for the real recover page with a budget well under Chromium's
   *    connect/response timeouts; assert the overlay is gone from the tree.
   * 4. Assert the page renders with the healthy alternate listed and the
   *    failed host excluded.
   */
  test("an unresponsive host shows the connecting overlay, then the recover page", async () => {
    const started = Date.now();
    const topmost = async (): Promise<string> => {
      const tree = await viewTree(app);
      const top = [...tree].reverse().find((view) => view.visible);
      return top ? decodeURIComponent(top.url) : "";
    };
    await expect.poll(topmost, { timeout: READY_TIMEOUT }).toContain("Connecting to Dead local…");
    const page = await recoverPage(25_000);
    expect(Date.now() - started).toBeLessThan(25_000);
    await expect.poll(async () => (await viewTree(app)).filter((view) => view.url.startsWith("data:")))
      .toHaveLength(0);
    await expect(page.locator("#recover-hosts-list")).not.toContainText("Dead local");
    await expect(page.locator('[data-host-id="healthy"]')).toHaveClass(/answering/, { timeout: READY_TIMEOUT });
  });
});

/**
 * Proves: a recover page cannot mutate OTHER registrations through the SPA
 * servers bridge — remove (both variants), set-url, rename and reorder are
 * refused for a recover sender, while the read-side list stays allowed.
 *
 * Steps:
 * 1. Open recover mode on the dead host.
 * 2. Call servers.list, then each servers mutator against the healthy host's
 *    id through the page's real runkitShell bridge.
 * 3. Assert list succeeds, every mutator returns Not allowed, and hosts.json
 *    is unchanged (parsed — the shell may rewrite its formatting).
 */
test("recover page cannot mutate other hosts through the servers bridge", async () => {
  const page = await recoverPage();
  const storePath = join(userDataDir(configHome), "hosts.json");
  const before: unknown = JSON.parse(readFileSync(storePath, "utf8"));
  const results = await page.evaluate(async () => {
    type Servers = {
      list: () => Promise<unknown>;
      remove: (id: string) => Promise<unknown>;
      removeConfirmed: (id: string) => Promise<unknown>;
      setUrl: (id: string, url: string) => Promise<unknown>;
      rename: (id: string, name: string) => Promise<unknown>;
      reorder: (id: string, toIndex: number) => Promise<unknown>;
    };
    const servers = (window as unknown as { runkitShell?: { servers?: Servers } }).runkitShell?.servers;
    if (!servers) throw new Error("servers bridge missing");
    return {
      list: await servers.list(),
      remove: await servers.remove("healthy"),
      removeConfirmed: await servers.removeConfirmed("healthy"),
      setUrl: await servers.setUrl("healthy", "http://127.0.0.1:9"),
      rename: await servers.rename("healthy", "Renamed"),
      reorder: await servers.reorder("healthy", 0),
    };
  });
  expect(results.list).toMatchObject({ ok: true });
  const refused = { ok: false, error: "Not allowed" };
  expect(results.remove).toEqual(refused);
  expect(results.removeConfirmed).toEqual(refused);
  expect(results.setUrl).toEqual(refused);
  expect(results.rename).toEqual(refused);
  expect(results.reorder).toEqual(refused);
  expect(JSON.parse(readFileSync(storePath, "utf8"))).toEqual(before);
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
  expect(storedHostIds()).toContain("dead");
  await page.locator("#recover-remove-confirm").click();
  await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(hostOrigins().b);
  expect(storedHostIds()).not.toContain("dead");
});
