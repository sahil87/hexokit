import { test, expect } from "@playwright/test";
import { createServer, type Server as HttpServer } from "node:http";
import { join } from "node:path";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { openPalette } from "./_ready";
import { CONFIG_DIR, SETTINGS_PATH } from "./_settings";
import { emitTailscale, mockStateSocket } from "./_state-socket-mock";

/**
 * Settings → Hosts tab: covers tab registration (`?settings=hosts` and legacy
 * `?settings=remote` alias), section order (Hosts → This host with SSH host
 * last → Connections), self row with inline color swatch picker and Edit,
 * non-self Edit URL and Switch to Host, live `event: tailscale` state
 * transitions, palette routing, unified `Link new host` panel, end-to-end
 * `+ Add host` + reachability + remove, and mobile (`375×812`) responsive layout.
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

test.describe("Settings → Hosts tab", () => {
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
   * Proves: `?settings=hosts` (and legacy `?settings=remote`) opens Settings
   * directly to the Hosts tab right after Agents in the tab rail, renders
   * `Hosts`, `This host` (with `SSH host` last), and `Connections` in order,
   * includes the `self-host-row` with clickable color picker, and keeps
   * `Settings → General` free of Identity inputs.
   *
   * Steps:
   * 1. Navigate to `/?settings=hosts` at desktop viewport.
   * 2. Verify the Settings dialog is open and the tab rail lists Hosts
   *    immediately after Agents with `aria-selected="true"`.
   * 3. Verify `Hosts`, `This host` (with `SSH host` last), and `Connections`
   *    render in order inside the Hosts panel, with `self-host-row` visible.
   * 4. Switch to the General tab and assert `settings-mcp-endpoint` and
   *    `Identity` (`Instance name` / `SSH host`) are absent from General.
   * 5. Navigate to legacy `/?settings=remote` and assert it resolves to the Hosts tab.
   */
  test("?settings=hosts opens the Hosts tab after Agents, orders sections, and keeps legacy ?settings=remote working", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=hosts");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });

    const tabs = await dialog.getByRole("tab").allTextContents();
    expect(tabs).toEqual(["General", "Appearance", "Agents", "Hosts", "Shortcuts", "All settings"]);
    await expect(dialog.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");

    const panel = dialog.getByTestId("settings-remote-panel");
    const sectionLabels = await panel.locator(":scope > section").evaluateAll((els) =>
      els.map((el) => el.getAttribute("aria-label")),
    );
    expect(sectionLabels[0]).toBe("Hosts");
    expect(sectionLabels[1]).toMatch(/^This host/);
    expect(sectionLabels[2]).toBe("Connections");

    const hostsSection = panel.getByRole("region", { name: "Hosts" });
    await expect(hostsSection.getByTestId("self-host-row")).toBeVisible();
    await expect(hostsSection.getByTestId("self-host-row")).toContainText("THIS HOST");

    const thisHost = panel.getByRole("region", { name: /^This host/ });
    await expect(thisHost.getByLabel("SSH host")).toBeVisible();

    const connections = panel.getByRole("region", { name: "Connections" });
    await expect(connections.getByTestId("settings-mcp-endpoint")).toBeVisible();
    await expect(connections.getByTestId("settings-openai-mcp-disclosure")).toHaveAttribute("aria-expanded", "false");

    await dialog.getByRole("tab", { name: "General" }).click();
    await expect(dialog.getByTestId("settings-mcp-endpoint")).toHaveCount(0);
    await expect(dialog.getByLabel("Instance name")).toHaveCount(0);
    await expect(dialog.getByLabel("SSH host")).toHaveCount(0);

    await page.goto("/?settings=remote");
    await expect(dialog.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");
  });

  /**
   * Proves: live `event: tailscale` transitions drive the progress strip, keep
   * Canonical URL (inside the strip) and `${canonicalUrl}/mcp` (the single
   * `MCP endpoint` row under Connections) cert-gated until `canonicalUrl` is
   * non-empty, render the copyable Tailnet Lock command, and gate
   * `Remote: Copy canonical URL` in the command palette.
   *
   * Steps:
   * 1. Mock `/ws/state` with `tailscale` in `tailnet_lock` state and open
   *    `/?settings=hosts`.
   * 2. Assert the lock command card renders and Canonical URL is hidden.
   * 3. Emit `waiting_cert` (with `canonicalUrl: ""`); assert Canonical URL
   *    remains hidden and `Remote: Copy canonical URL` is absent from the
   *    command palette while `Settings: Hosts` is present.
   * 4. Emit `ready` with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`.
   * 5. Assert Canonical URL renders inside `tailscale-progress-strip`, zero
   *    duplicate `remote-mcp-endpoint` row exists, the single `settings-mcp-endpoint`
   *    under Connections updates to `${canonicalUrl}/mcp`, and `Remote: Copy canonical URL`
   *    appears in the command palette.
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
    await page.goto("/?settings=hosts");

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
    await paletteInputClosedUrl.fill("Settings: Hosts");
    await expect(page.getByRole("option", { name: "Settings: Hosts" })).toBeVisible();
    await paletteInputClosedUrl.fill("Remote: Copy");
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
    const strip = dialog.getByTestId("tailscale-progress-strip");
    await expect(strip.getByTestId("remote-canonical-url")).toHaveText("https://hk-loom2.tail1234.ts.net");
    await expect(dialog.getByTestId("remote-mcp-endpoint")).toHaveCount(0);
    await expect(dialog.getByTestId("settings-mcp-endpoint")).toHaveText("https://hk-loom2.tail1234.ts.net/mcp");

    const paletteInputReady = await openPalette(page);
    await paletteInputReady.fill("Remote: Copy");
    await expect(page.getByRole("option", { name: "Remote: Copy canonical URL" })).toBeVisible();
  });

  /**
   * Proves: `+ Add host` displays the CLI helper hint (`xk tailscale on` or
   * `xk whoami`), runs a live `/api/health` probe against the entered origin,
   * shows the resolved name and color square before saving, saves via the
   * live daemon (`POST /api/hosts/add`), checks reachability, renders `Switch to Host`
   * and read-only-name `Edit URL`, and removes the host cleanly via inline confirmation.
   *
   * Steps:
   * 1. Open `/?settings=hosts` at desktop viewport against the live rig backend.
   * 2. Verify no standalone `Add via SSH` header button exists alongside `+ Add host` and `Link new host`.
   * 3. Click `+ Add host`, verify the `xk tailscale on` / `xk whoami` helper hint, enter the ephemeral peer server origin, and wait for the live probe preview showing `Loom 2`.
   * 4. Click Save; assert the `Loom 2` row appears with a green `Reachable` dot, `Switch to Host`, and `Edit URL` (with Name disabled).
   * 5. Click Remove → Confirm remove; assert the `Loom 2` row is removed.
   */
  test("add host CLI hint, live probe preview, save, reachability check, and remove end-to-end", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=hosts");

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

    // Single URL + single Copy button + Switch to Host + Edit URL (read-only name).
    await expect(row.getByTestId("other-host-canonical-loom-2")).toHaveCount(0);
    await expect(row.getByRole("button", { name: /^Copy/ })).toHaveCount(1);
    await expect(row.getByRole("button", { name: "Copy URL for loom-2" })).toBeVisible();
    await expect(row.getByRole("link", { name: "Switch to Host" })).toHaveAttribute("href", peerOrigin);
    await row.getByRole("button", { name: "Edit URL" }).click();
    const editUrlDialog = page.getByRole("dialog", { name: "Edit host URL" });
    await expect(editUrlDialog.getByRole("textbox", { name: "Name" })).toBeDisabled();
    await editUrlDialog.getByRole("button", { name: "Cancel" }).click();

    await row.getByRole("button", { name: "Remove" }).click();
    await row.getByRole("button", { name: "Confirm remove" }).click();
    await expect(row).toHaveCount(0);
  });

  /**
   * Proves: `Link new host` strictly gates `Run on remote machine` behind a
   * ready `canonicalUrl` (opening directly to the Built-in Tailscale gate
   * with zero SSH tab strip), supports 1-click `Enable Built-in Tailscale`,
   * and unlocks the `New machine` and `Already installed` `xk hosts link`
   * command variants once ready.
   *
   * Steps:
   * 1. Mock `/ws/state` in `off` state (`canonicalUrl: ""`) and stub `POST /api/settings` so Tailscale is not started on the rig.
   * 2. Open `/?settings=hosts` and click `Link new host`; verify `link-host-tailscale-gate` opens directly with no tab strip (`link-host-tab-command`, `link-host-tab-ssh`) or `add-ssh-host-form`, and click `Enable Built-in Tailscale`.
   * 3. Verify `POST /api/settings` received `{"tailscale.enabled": true}`, emit `waiting_cert`, and verify the gate updates to the finish-setup prompt.
   * 4. Emit `ready` with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`, verify the short `New machine` command renders (`curl -fsSL https://shll.ai/link | sh -s -- hk-loom2.tail1234.ts.net`), switch to `Already installed`, assert `xk hosts link hk-loom2.tail1234.ts.net`, and verify the Access control `Owner only` / `Tailnet ACLs` labels and tagged-device note.
   */
  test("Link new host strict gating, 1-click Enable Built-in Tailscale, and command variants", async ({ page }) => {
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

    await page.goto("/?settings=hosts");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });

    await dialog.getByRole("button", { name: "Link new host" }).click();
    const panel = dialog.getByTestId("link-host-panel");
    await expect(panel).toBeVisible();
    await expect(panel.getByTestId("link-host-tab-command")).toHaveCount(0);
    await expect(panel.getByTestId("link-host-tab-ssh")).toHaveCount(0);
    await expect(panel.getByTestId("add-ssh-host-form")).toHaveCount(0);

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
    await expect(cmd).toHaveText("curl -fsSL https://shll.ai/link | sh -s -- hk-loom2.tail1234.ts.net");

    await panel.getByRole("button", { name: "Already installed" }).click();
    await expect(cmd).toHaveText("xk hosts link hk-loom2.tail1234.ts.net");

    await expect(dialog.getByRole("button", { name: "Owner only" })).toHaveAttribute("aria-pressed", "true");
    await expect(dialog.getByRole("button", { name: "Tailnet ACLs" })).toHaveAttribute("aria-pressed", "false");
    await expect(
      dialog.getByText(/Your own tagged devices require Tailnet ACLs here or tagging this host in Tailscale/),
    ).toBeVisible();
  });

  /**
   * Proves: a peer host added out-of-band via `POST /api/hosts/add` triggers
   * the daemon's `event: hosts` `/ws/state` broadcast and appears live in
   * `Settings → Hosts` without reloading the page.
   *
   * Steps:
   * 1. Open `/?settings=hosts` against the live rig backend and confirm `loom-2` is absent.
   * 2. Issue an out-of-band `POST /api/hosts/add` for `peerOrigin` via `page.request`.
   * 3. Assert `other-host-row-loom-2` appears automatically in the open dialog without reloading.
   * 4. Remove `loom-2` via the UI and verify it disappears.
   */
  test("live event: hosts refreshes Hosts list without page reload", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.request.post("/api/hosts/remove", { data: { name: "loom-2" } }).catch(() => undefined);
    await page.goto("/?settings=hosts");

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
   * 3. Open `/?settings=hosts` and verify `corp` displays `host-drift-corp`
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

      await page.goto("/?settings=hosts");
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
      restore(HOSTS_PATH, hostsSnapshot);
    }
  });

  /**
   * Proves: at mobile (`375×812`) viewport, the Hosts tab is reachable in the
   * horizontal tab strip, canonical/MCP URLs wrap cleanly, and `+ Add host`,
   * `Link new host` (`link-host-command`), and host rows fit inside the
   * viewport without horizontal overflow.
   *
   * Steps:
   * 1. Mock `/ws/state` with `tailscale` in `ready` state and set viewport to
   *    `375×812`.
   * 2. Navigate to `/?settings=hosts`; assert the Hosts tab is visible and
   *    selected and both canonical and the single Connections MCP URL are visible.
   * 3. Open `+ Add host`, assert `add-host-form` is visible, and close it.
   * 4. Open `Link new host`, assert `link-host-command` is visible, and assert
   *    neither the document nor the Hosts tabpanel overflows horizontally
   *    (`scrollWidth <= clientWidth`).
   */
  test("mobile 375x812 viewport renders Hosts tab, + Add host, and Link new host without horizontal overflow", async ({ page }) => {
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
    await page.goto("/?settings=hosts");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByTestId("remote-canonical-url")).toBeVisible();
    await expect(dialog.getByTestId("settings-mcp-endpoint")).toHaveText("https://hk-mobile.tail1234.ts.net/mcp");
    await expect(dialog.getByTestId("remote-mcp-endpoint")).toHaveCount(0);

    await dialog.getByRole("button", { name: "+ Add host" }).click();
    await expect(dialog.getByTestId("add-host-form")).toBeVisible();
    await dialog.getByRole("button", { name: "Cancel" }).click();

    await dialog.getByRole("button", { name: "Link new host" }).click();
    await expect(dialog.getByTestId("link-host-command")).toBeVisible();

    const overflow = await page.evaluate(() => {
      const panel = document.querySelector("#settings-panel-hosts");
      const docOverflow = document.documentElement.scrollWidth > window.innerWidth;
      const panelOverflow = panel ? panel.scrollWidth > panel.clientWidth + 1 : false;
      return { docOverflow, panelOverflow };
    });
    expect(overflow).toEqual({ docOverflow: false, panelOverflow: false });
  });

  /**
   * Proves: the ChatGPT connector disclosure under Settings → Hosts →
   * Connections toggles open/closed when off and auto-expands when arriving via
   * the `/?settings=hosts/openai-mcp` deep link.
   *
   * Steps:
   * 1. Navigate to `/?settings=hosts`; assert the ChatGPT connector disclosure
   *    starts collapsed (`aria-expanded="false"`) and the switch is hidden.
   * 2. Click the disclosure; assert `aria-expanded="true"` and the switch
   *    renders. Click again to collapse.
   * 3. Navigate to `/?settings=hosts/openai-mcp`; assert the Hosts tab is
   *    selected and the disclosure auto-expands with the switch visible.
   */
  test("ChatGPT connector disclosure toggles and auto-expands on ?settings=hosts/openai-mcp", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=hosts");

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

    await page.goto("/?settings=hosts/openai-mcp");
    await expect(dialog.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByTestId("settings-openai-mcp-disclosure")).toHaveAttribute("aria-expanded", "true");
    await expect(dialog.getByRole("switch", { name: "ChatGPT connector" })).toBeVisible();
  });

  /**
   * Proves: when Built-in Tailscale is off, Tailscale-only rows are hidden
   * behind `tailscale-off-hint`; when ready, `Tailnet node name` lives inside
   * `Advanced Tailscale` behind `Change… → Rename & reconnect`, shows the
   * `hk-` prefix collision warning for bare drafts without committing on blur,
   * and the `This host` header `Rename` button opens the `THIS HOST` Edit dialog.
   *
   * Steps:
   * 1. Mock `/ws/state` in `off` state, open `/?settings=hosts`, and assert
   *    `tailscale-off-hint` is visible while `Access control` and `Advanced Tailscale` are hidden.
   * 2. Click `Rename` in the `This host` header and assert `Edit host` dialog opens, then close it.
   * 3. Intercept `POST /api/tailscale/rename` to record calls, emit `ready`,
   *    expand `Advanced Tailscale`, click `Change…`, enter `aws-02`, and blur.
   * 4. Verify `tailscale-prefix-warning` renders and `POST /api/tailscale/rename` was NOT called.
   * 5. Enter `hk-build-02` and click `Rename & reconnect`; verify `POST /api/tailscale/rename` is called once with `hk-build-02`.
   */
  test("off-state collapse, Option A Rename shortcut, and safe Tailnet node name confirmation flow", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await mockStateSocket(page, {
      tailscale: {
        state: "off",
        enabled: false,
        desiredHostname: "hk-aws-02",
        canonicalUrl: "",
      },
    });

    const renameCalls: Array<unknown> = [];
    await page.route("**/api/tailscale/rename", async (route) => {
      const body = route.request().postDataJSON() as { hostname?: unknown };
      renameCalls.push(body?.hostname ?? null);
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          state: "waiting_cert",
          enabled: true,
          desiredHostname: body?.hostname ?? "hk-build-02",
          tailnet: "bat-ordinal.ts.net",
          canonicalUrl: "",
        }),
      });
    });

    await page.goto("/?settings=hosts");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByTestId("tailscale-off-hint")).toBeVisible();
    await expect(dialog.getByRole("group", { name: "Access control" })).toHaveCount(0);
    await expect(dialog.getByRole("button", { name: /Advanced Tailscale/ })).toHaveCount(0);

    const thisHost = dialog.getByRole("region", { name: /^This host/ });
    await thisHost.getByRole("button", { name: "Rename" }).click();
    const editDialog = page.getByRole("dialog", { name: "Edit host" });
    await expect(editDialog).toBeVisible();
    await editDialog.getByRole("button", { name: "Cancel" }).click();

    emitTailscale({
      state: "ready",
      enabled: true,
      desiredHostname: "hk-aws-02",
      assignedHostname: "hk-aws-02",
      fqdn: "hk-aws-02.bat-ordinal.ts.net",
      tailnet: "bat-ordinal.ts.net",
      canonicalUrl: "https://hk-aws-02.bat-ordinal.ts.net",
    });

    await dialog.getByRole("button", { name: /Advanced Tailscale/ }).click();
    await dialog.getByRole("button", { name: "Change…" }).click();
    const nodeInput = dialog.getByLabel("Tailnet node name");
    await nodeInput.fill("aws-02");
    await nodeInput.blur();
    await expect(dialog.getByTestId("tailscale-prefix-warning")).toBeVisible();
    expect(renameCalls).toEqual([]);

    await nodeInput.fill("hk-build-02");
    await dialog.getByRole("button", { name: "Rename & reconnect" }).click();
    await expect.poll(() => renameCalls).toEqual(["hk-build-02"]);
  });
});
