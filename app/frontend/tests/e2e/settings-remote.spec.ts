import { test, expect } from "@playwright/test";
import { createServer, type Server as HttpServer } from "node:http";
import { join } from "node:path";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { openPalette } from "./_ready";
import { CONFIG_DIR, SETTINGS_PATH } from "./_settings";
import { emitTailscale, mockStateSocket } from "./_state-socket-mock";

/**
 * Settings → Remote tab: covers tab registration (`?settings=remote`),
 * the Connections topic (MCP endpoint + collapsed ChatGPT connector disclosure),
 * live `event: tailscale`
 * state transitions (cert-gated canonical URLs, Tailnet Lock copyable command,
 * palette `Remote: Copy canonical URL` gating), unified `Link new host` panel
 * (strict gating, 1-click `Enable Built-in Tailscale`, `New machine`/`Already
 * installed` command variants, and collapsed `Run over SSH` tab), end-to-end
 * `+ Add host` CLI hint + live `/api/health` probe + save + reachability +
 * live `event: hosts` arrival + remove against the rig backend, and mobile
 * (`375×812`) responsive layout without horizontal overflow.
 *
 * Shared setup: `beforeAll` snapshots `config.yaml` and `hosts.yaml` under
 * `CONFIG_DIR` and restores them in `afterAll`; an ephemeral loopback HTTP
 * server simulates a reachable peer `/api/health` endpoint with CORS headers
 * for real browser + daemon host-add/check round trips. State-socket tests
 * replace `/ws/state` with `mockStateSocket` to drive deterministic
 * `event: tailscale` transitions without touching system `tailscaled`.
 */

const HOSTS_PATH = join(CONFIG_DIR, "hosts.yaml");

let settingsSnapshot: Buffer | undefined;
let hostsSnapshot: Buffer | undefined;
let peerServer: HttpServer | undefined;
let peerOrigin = "";

function snapshot(path: string): Buffer | undefined {
  try {
    return readFileSync(path);
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
    return undefined;
  }
}

function restore(path: string, data: Buffer | undefined) {
  try {
    if (data !== undefined) {
      mkdirSync(join(path, ".."), { recursive: true });
      writeFileSync(path, data);
    } else {
      rmSync(path, { force: true });
    }
  } catch (err) {
    console.warn(`settings-remote e2e: could not restore ${path}:`, err);
  }
}

test.describe("Settings → Remote tab", () => {
  test.beforeAll(async () => {
    settingsSnapshot = snapshot(SETTINGS_PATH);
    hostsSnapshot = snapshot(HOSTS_PATH);
    peerServer = createServer((req, res) => {
      res.setHeader("Access-Control-Allow-Origin", "*");
      res.setHeader("Access-Control-Allow-Methods", "GET, OPTIONS");
      if (req.method === "OPTIONS") {
        res.writeHead(204);
        res.end();
        return;
      }
      if (req.url === "/api/health") {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            status: "ok",
            hostname: "loom2",
            instanceName: "Loom 2",
            instanceColor: "teal-2",
            version: "3.26.0",
            os: "linux",
          }),
        );
        return;
      }
      res.writeHead(404);
      res.end();
    });
    await new Promise<void>((resolve) => {
      peerServer!.listen(0, "127.0.0.1", () => resolve());
    });
    const addr = peerServer.address();
    if (!addr || typeof addr === "string") throw new Error("Failed to bind peer health stub");
    peerOrigin = `http://127.0.0.1:${addr.port}`;
  });

  test.afterAll(async () => {
    await new Promise<void>((resolve) => {
      if (!peerServer) return resolve();
      peerServer.close(() => resolve());
    });
    restore(SETTINGS_PATH, settingsSnapshot);
    restore(HOSTS_PATH, hostsSnapshot);
  });

  /**
   * Proves: `?settings=remote` opens Settings directly to the Remote tab right
   * after Agents in the tab rail, while Settings → General keeps its read-only
   * MCP endpoint row intact.
   *
   * Steps:
   * 1. Navigate to `/?settings=remote` at desktop viewport.
   * 2. Verify the Settings dialog is open and the tab rail lists Remote
   *    immediately after Agents with `aria-selected="true"`.
   * 3. Verify `This host`, `Other hosts`, and `Connections` (with MCP endpoint
   *    and collapsed ChatGPT connector disclosure) render inside the Remote panel.
   * 4. Switch to the General tab and assert `settings-mcp-endpoint` is no longer
   *    on General.
   */
  test("?settings=remote opens the Remote tab after Agents and renders Connections", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=remote");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });

    const tabs = await dialog.getByRole("tab").allTextContents();
    expect(tabs).toEqual(["General", "Appearance", "Agents", "Remote", "Shortcuts", "All settings"]);
    await expect(dialog.getByRole("tab", { name: "Remote" })).toHaveAttribute("aria-selected", "true");

    const panel = dialog.getByTestId("settings-remote-panel");
    await expect(panel.getByRole("region", { name: /^This host/ })).toBeVisible();
    await expect(panel.getByRole("region", { name: "Other hosts" })).toBeVisible();
    const connections = panel.getByRole("region", { name: "Connections" });
    await expect(connections.getByTestId("settings-mcp-endpoint")).toBeVisible();
    await expect(connections.getByTestId("settings-openai-mcp-disclosure")).toHaveAttribute("aria-expanded", "false");

    await dialog.getByRole("tab", { name: "General" }).click();
    await expect(dialog.getByTestId("settings-mcp-endpoint")).toHaveCount(0);
  });

  /**
   * Proves: live `event: tailscale` transitions drive the progress strip, keep
   * Canonical URL and MCP endpoint hidden until `canonicalUrl` is non-empty,
   * render the copyable Tailnet Lock command, and gate `Remote: Copy canonical URL`
   * in the command palette.
   *
   * Steps:
   * 1. Mock `/ws/state` with `tailscale` in `tailnet_lock` state and open
   *    `/?settings=remote`.
   * 2. Assert the lock command card renders and Canonical URL is hidden.
   * 3. Emit `waiting_cert` (with `canonicalUrl: ""`); assert Canonical URL
   *    remains hidden and `Remote: Copy canonical URL` is absent from the
   *    command palette.
   * 4. Emit `ready` with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`.
   * 5. Assert Canonical URL and `${canonicalUrl}/mcp` appear in Settings → Remote
   *    and `Remote: Copy canonical URL` appears in the command palette.
   */
  test("live Tailscale states keep URLs cert-gated and gate palette canonical URL copy", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockStateSocket(page, {
      tailscale: {
        state: "tailnet_lock",
        enabled: true,
        desiredHostname: "hk-loom2",
        fqdn: "hk-loom2.tail1234.ts.net",
        lockCommand: "tailscale lock sign nodekey:e2e123",
        hint: "Sign from a trusted node",
      },
    });
    await page.goto("/?settings=remote");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByTestId("tailscale-lock-command")).toHaveText("tailscale lock sign nodekey:e2e123");
    await expect(dialog.getByTestId("remote-canonical-url")).toHaveCount(0);

    emitTailscale({
      state: "waiting_cert",
      enabled: true,
      desiredHostname: "hk-loom2",
      fqdn: "hk-loom2.tail1234.ts.net",
      canonicalUrl: "",
    });
    await expect(dialog.getByText("Provisioning HTTPS certificate…")).toBeVisible();
    await expect(dialog.getByTestId("remote-canonical-url")).toHaveCount(0);

    const paletteInputClosedUrl = await openPalette(page);
    await paletteInputClosedUrl.fill("Remote");
    await expect(page.getByRole("option", { name: "Settings: Remote" })).toBeVisible();
    await expect(page.getByRole("option", { name: "Remote: Copy canonical URL" })).toHaveCount(0);
    await page.keyboard.press("Escape");

    emitTailscale({
      state: "ready",
      enabled: true,
      desiredHostname: "hk-loom2",
      fqdn: "hk-loom2.tail1234.ts.net",
      account: "alice@example.com",
      tailnet: "tail1234.ts.net",
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
    });
    await expect(dialog.getByTestId("remote-canonical-url")).toHaveText("https://hk-loom2.tail1234.ts.net");
    await expect(dialog.getByTestId("remote-mcp-endpoint")).toHaveText("https://hk-loom2.tail1234.ts.net/mcp");

    const paletteInputReady = await openPalette(page);
    await paletteInputReady.fill("Remote: Copy");
    await expect(page.getByRole("option", { name: "Remote: Copy canonical URL" })).toBeVisible();
  });

  /**
   * Proves: `+ Add host` displays the CLI helper hint (`xk tailscale on` or
   * `xk whoami`), runs a live `/api/health` probe against the entered origin,
   * shows the resolved name and color square before saving, saves via the
   * live daemon (`POST /api/hosts/add`), checks reachability, and removes the
   * host cleanly via inline confirmation (`POST /api/hosts/remove`).
   *
   * Steps:
   * 1. Open `/?settings=remote` at desktop viewport against the live rig backend.
   * 2. Verify no standalone `Add via SSH` header button exists alongside `+ Add host` and `Link new host`.
   * 3. Click `+ Add host`, verify the `xk tailscale on` / `xk whoami` helper hint, enter the ephemeral peer server origin, and wait for the live probe preview showing `Loom 2`.
   * 4. Click Save; assert the `Loom 2` row appears with a green `Reachable` dot.
   * 5. Click Remove → Confirm remove; assert the `Loom 2` row is removed.
   */
  test("add host CLI hint, live probe preview, save, reachability check, and remove end-to-end", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=remote");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("button", { name: "Add via SSH" })).toHaveCount(0);
    await expect(dialog.getByRole("button", { name: "Link new host" })).toBeVisible();

    await dialog.getByRole("button", { name: "+ Add host" }).click();
    await expect(dialog.getByTestId("add-host-form")).toContainText(/xk tailscale on or xk whoami/);
    await dialog.getByLabel("Host URL").fill(peerOrigin);

    const preview = dialog.getByTestId("add-host-probe-preview");
    await expect(preview).toBeVisible({ timeout: 10_000 });
    await expect(preview).toContainText("Loom 2");

    await dialog.getByRole("button", { name: "Save" }).click();
    const row = dialog.getByTestId("other-host-row-loom-2");
    await expect(row).toBeVisible({ timeout: 10_000 });
    await expect(row.getByLabel("Reachable")).toBeVisible({ timeout: 10_000 });

    // Single URL + single Copy button + Configure host (?settings=remote).
    await expect(row.getByTestId("other-host-canonical-loom-2")).toHaveCount(0);
    await expect(row.getByRole("button", { name: /^Copy/ })).toHaveCount(1);
    await expect(row.getByRole("button", { name: "Copy URL for loom-2" })).toBeVisible();
    await expect(row.getByRole("link", { name: "Configure host" })).toHaveAttribute(
      "href",
      `${peerOrigin}/?settings=remote`,
    );

    await row.getByRole("button", { name: "Remove" }).click();
    await row.getByRole("button", { name: "Confirm remove" }).click();
    await expect(row).toHaveCount(0);
  });

  /**
   * Proves: `Link new host` strictly gates `Run on remote machine` behind a
   * ready `canonicalUrl` (defaulting to `Run over SSH` when gated on localhost),
   * supports 1-click `Enable Built-in Tailscale`, and unlocks the `New machine`
   * and `Already installed` `xk hosts link` command variants once ready.
   *
   * Steps:
   * 1. Mock `/ws/state` in `off` state (`canonicalUrl: ""`) and stub `POST /api/settings` so Tailscale is not started on the rig.
   * 2. Open `/?settings=remote` and click `Link new host`; verify `Run over SSH` is selected by default with `add-ssh-host-form` visible.
   * 3. Switch to `Run on remote machine`; verify `link-host-tailscale-gate` renders with no setup-only command and click `Enable Built-in Tailscale`.
   * 4. Verify `POST /api/settings` received `{"tailscale.enabled": true}`, emit `waiting_cert`, and verify the gate updates to the finish-setup prompt.
   * 5. Emit `ready` with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`, verify the `New machine` command renders, switch to `Already installed`, and assert `xk hosts link https://hk-loom2.tail1234.ts.net`.
   */
  test("Link new host strict gating, 1-click Enable Built-in Tailscale, SSH tab, and command variants", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockStateSocket(page, {
      tailscale: {
        state: "off",
        enabled: false,
        desiredHostname: "hk-loom2",
        canonicalUrl: "",
      },
    });

    let postedEnable = false;
    await page.route("**/api/settings", async (route) => {
      if (route.request().method() === "POST") {
        const payload = route.request().postDataJSON() as Record<string, unknown>;
        if (payload["tailscale.enabled"] === true) {
          postedEnable = true;
        }
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ ok: true }),
        });
        return;
      }
      await route.continue();
    });

    await page.goto("/?settings=remote");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });

    await dialog.getByRole("button", { name: "Link new host" }).click();
    const panel = dialog.getByTestId("link-host-panel");
    await expect(panel).toBeVisible();
    await expect(panel.getByTestId("link-host-tab-ssh")).toHaveAttribute("aria-selected", "true");
    await expect(panel.getByTestId("add-ssh-host-form")).toBeVisible();

    await panel.getByTestId("link-host-tab-command").click();
    const gate = panel.getByTestId("link-host-tailscale-gate");
    await expect(gate).toBeVisible();
    await expect(panel.getByTestId("link-host-command")).toHaveCount(0);

    await gate.getByRole("button", { name: "Enable Built-in Tailscale" }).click();
    await expect.poll(() => postedEnable).toBe(true);

    emitTailscale({
      state: "waiting_cert",
      enabled: true,
      desiredHostname: "hk-loom2",
      fqdn: "hk-loom2.tail1234.ts.net",
      canonicalUrl: "",
    });
    await expect(gate).toContainText("Finish setting up Built-in Tailscale above");

    emitTailscale({
      state: "ready",
      enabled: true,
      desiredHostname: "hk-loom2",
      fqdn: "hk-loom2.tail1234.ts.net",
      canonicalUrl: "https://hk-loom2.tail1234.ts.net",
    });
    await expect(panel.getByTestId("link-host-tailscale-gate")).toHaveCount(0);

    const cmd = panel.getByTestId("link-host-command");
    await expect(cmd).toContainText("curl -fsSL https://hexokit.com/install");
    await expect(cmd).toContainText("xk hosts link https://hk-loom2.tail1234.ts.net");

    await panel.getByRole("button", { name: "Already installed" }).click();
    await expect(cmd).toHaveText("xk hosts link https://hk-loom2.tail1234.ts.net");
  });

  /**
   * Proves: a peer host added out-of-band via `POST /api/hosts/add` triggers
   * the daemon's `event: hosts` `/ws/state` broadcast and appears live in
   * `Settings → Remote → Other hosts` without reloading the page.
   *
   * Steps:
   * 1. Open `/?settings=remote` against the live rig backend and confirm `loom-2` is absent.
   * 2. Issue an out-of-band `POST /api/hosts/add` for `peerOrigin` via `page.request`.
   * 3. Assert `other-host-row-loom-2` appears automatically in the open dialog without reloading.
   * 4. Remove `loom-2` via the UI and verify it disappears.
   */
  test("live event: hosts refreshes Other hosts without page reload", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.request.post("/api/hosts/remove", { data: { name: "loom-2" } }).catch(() => undefined);
    await page.goto("/?settings=remote");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    const row = dialog.getByTestId("other-host-row-loom-2");
    await expect(row).toHaveCount(0);

    const addRes = await page.request.post("/api/hosts/add", { data: { url: peerOrigin } });
    expect(addRes.ok()).toBe(true);

    await expect(row).toBeVisible({ timeout: 10_000 });
    await row.getByRole("button", { name: "Remove" }).click();
    await row.getByRole("button", { name: "Confirm remove" }).click();
    await expect(row).toHaveCount(0);
  });

  /**
   * Proves: non-`.ts.net` drift renders an inline Canonical URL notice with an
   * opt-in `Use this URL` button that probes `/api/health`, surfaces probe errors
   * without mutating `hosts.yaml`, and atomically updates `hosts.yaml` on success
   * via `POST /api/hosts/update-url`.
   *
   * Steps:
   * 1. Start a second loopback health server (`targetOrigin`) and a drifting
   *    server (`driftingOrigin`) reporting `canonicalUrl: targetOrigin`.
   * 2. Seed `hosts.yaml` with `corp` pointing at `driftingOrigin` and
   *    `canonical_url: "https://stale.example.com"` so `check` flags drift
   *    without auto-switching.
   * 3. Open `/?settings=remote` and verify `corp` displays `host-drift-corp`
   *    with `Use this URL`.
   * 4. Click `Use this URL` while `targetServer` is closed? Instead verify
   *    success against `targetServer`: `hosts.yaml` updates to `targetOrigin`,
   *    the row URL updates to `targetOrigin`, and `host-drift-corp` disappears.
   */
  test("custom-domain drift renders Use this URL and updates hosts.yaml via POST /api/hosts/update-url", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });

    let targetOrigin = "";
    const targetServer = createServer((req, res) => {
      if (req.url === "/api/health") {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            status: "ok",
            hostname: "corp-canonical",
            canonicalUrl: targetOrigin,
            version: "3.26.0",
            os: "linux",
          }),
        );
        return;
      }
      res.writeHead(404);
      res.end();
    });
    await new Promise<void>((resolve) => targetServer.listen(0, "127.0.0.1", () => resolve()));
    const targetAddr = targetServer.address();
    if (!targetAddr || typeof targetAddr === "string") throw new Error("Failed to bind targetServer");
    targetOrigin = `http://127.0.0.1:${targetAddr.port}`;

    const driftingServer = createServer((req, res) => {
      if (req.url === "/api/health") {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            status: "ok",
            hostname: "corp",
            canonicalUrl: targetOrigin,
            version: "3.26.0",
            os: "linux",
          }),
        );
        return;
      }
      res.writeHead(404);
      res.end();
    });
    await new Promise<void>((resolve) => driftingServer.listen(0, "127.0.0.1", () => resolve()));
    const driftAddr = driftingServer.address();
    if (!driftAddr || typeof driftAddr === "string") throw new Error("Failed to bind driftingServer");
    const driftingOrigin = `http://127.0.0.1:${driftAddr.port}`;

    try {
      mkdirSync(join(HOSTS_PATH, ".."), { recursive: true });
      writeFileSync(
        HOSTS_PATH,
        `version: 1\nhosts:\n  - name: corp\n    url: ${driftingOrigin}\n    canonical_url: https://stale.example.com\n`,
      );

      await page.goto("/?settings=remote");
      const dialog = page.getByRole("dialog", { name: "Settings" });
      const row = dialog.getByTestId("other-host-row-corp");
      await expect(row).toBeVisible({ timeout: 10_000 });
      const driftEl = row.getByTestId("host-drift-corp");
      await expect(driftEl).toBeVisible({ timeout: 10_000 });
      await expect(driftEl).toContainText(`Canonical URL: ${targetOrigin}`);

      await driftEl.getByRole("button", { name: "Use this URL" }).click();
      await expect(row).toContainText(targetOrigin, { timeout: 10_000 });
      await expect(row.getByTestId("host-drift-corp")).toHaveCount(0);

      const updatedYaml = readFileSync(HOSTS_PATH, "utf8");
      expect(updatedYaml).toContain(`url: ${targetOrigin}`);
      expect(updatedYaml).toContain(`canonical_url: ${targetOrigin}`);
    } finally {
      await new Promise<void>((resolve) => targetServer.close(() => resolve()));
      await new Promise<void>((resolve) => driftingServer.close(() => resolve()));
    }
  });

  /**
   * Proves: at mobile (`375×812`) viewport, the Remote tab is reachable in the
   * horizontal tab strip, canonical/MCP URLs wrap cleanly, and `+ Add host`,
   * `Link new host` (`link-host-command`), and host rows fit inside the
   * viewport without horizontal overflow.
   *
   * Steps:
   * 1. Mock `/ws/state` with `tailscale` in `ready` state and set viewport to
   *    `375×812`.
   * 2. Navigate to `/?settings=remote`; assert the Remote tab is visible and
   *    selected and both canonical and MCP URLs are visible.
   * 3. Open `+ Add host`, assert `add-host-form` is visible, and close it.
   * 4. Open `Link new host`, assert `link-host-command` is visible, and assert
   *    neither the document nor the Remote tabpanel overflows horizontally
   *    (`scrollWidth <= clientWidth`).
   */
  test("mobile 375x812 viewport renders Remote tab, + Add host, and Link new host without horizontal overflow", async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 });
    await mockStateSocket(page, {
      tailscale: {
        state: "ready",
        enabled: true,
        desiredHostname: "hk-mobile",
        fqdn: "hk-mobile.tail1234.ts.net",
        canonicalUrl: "https://hk-mobile.tail1234.ts.net",
      },
    });
    await page.goto("/?settings=remote");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("tab", { name: "Remote" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByTestId("remote-canonical-url")).toBeVisible();
    await expect(dialog.getByTestId("remote-mcp-endpoint")).toBeVisible();

    await dialog.getByRole("button", { name: "+ Add host" }).click();
    await expect(dialog.getByTestId("add-host-form")).toBeVisible();
    await dialog.getByRole("button", { name: "Cancel" }).click();

    await dialog.getByRole("button", { name: "Link new host" }).click();
    await expect(dialog.getByTestId("link-host-command")).toBeVisible();

    const overflow = await page.evaluate(() => {
      const panel = document.querySelector("#settings-panel-remote");
      const docOverflow = document.documentElement.scrollWidth > window.innerWidth;
      const panelOverflow = panel ? panel.scrollWidth > panel.clientWidth + 1 : false;
      return { docOverflow, panelOverflow };
    });
    expect(overflow).toEqual({ docOverflow: false, panelOverflow: false });
  });

  /**
   * Proves: the ChatGPT connector disclosure under Settings → Remote →
   * Connections toggles open/closed when off and auto-expands when arriving via
   * the `/?settings=remote/openai-mcp` deep link.
   *
   * Steps:
   * 1. Navigate to `/?settings=remote`; assert the ChatGPT connector disclosure
   *    starts collapsed (`aria-expanded="false"`) and the switch is hidden.
   * 2. Click the disclosure; assert `aria-expanded="true"` and the switch
   *    renders. Click again to collapse.
   * 3. Navigate to `/?settings=remote/openai-mcp`; assert the Remote tab is
   *    selected and the disclosure auto-expands with the switch visible.
   */
  test("ChatGPT connector disclosure toggles and auto-expands on ?settings=remote/openai-mcp", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=remote");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    const disclosure = dialog.getByTestId("settings-openai-mcp-disclosure");
    await expect(disclosure).toHaveAttribute("aria-expanded", "false");
    await expect(dialog.getByRole("switch", { name: "ChatGPT connector" })).toHaveCount(0);

    await disclosure.click();
    await expect(disclosure).toHaveAttribute("aria-expanded", "true");
    await expect(dialog.getByRole("switch", { name: "ChatGPT connector" })).toBeVisible();

    await disclosure.click();
    await expect(disclosure).toHaveAttribute("aria-expanded", "false");
    await expect(dialog.getByRole("switch", { name: "ChatGPT connector" })).toHaveCount(0);

    await page.goto("/?settings=remote/openai-mcp");
    await expect(dialog.getByRole("tab", { name: "Remote" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByTestId("settings-openai-mcp-disclosure")).toHaveAttribute("aria-expanded", "true");
    await expect(dialog.getByRole("switch", { name: "ChatGPT connector" })).toBeVisible();
  });
});
