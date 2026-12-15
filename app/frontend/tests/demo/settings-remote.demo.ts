/**
 * Demo: Settings → Remote tab (desktop and mobile). Before: the Settings rail
 * ends at Agents → Shortcuts → All settings with no Remote tab or Tailscale /
 * peer host UI. After: Settings → Remote displays This host (Tailscale status,
 * cert-gated Canonical URL & MCP endpoint) and Other hosts (+ Add host with
 * live /api/health probe preview, reachability dot), plus command-palette
 * entries (`Settings: Remote` and `Remote: Copy canonical URL`).
 *
 * Runs only under `just demo settings-remote` (optionally `--before`),
 * against the throwaway e2e rig, desktop and mobile.
 *
 * Shared setup: `/ws/state` is mocked with `mockStateSocket` to drive a
 * deterministic `waiting_cert` → `ready` Tailscale transition, while `/api/hosts*`
 * runs against the real rig backend and an ephemeral loopback `/api/health`
 * peer server. Any added host is removed at the end of the pass.
 */
import { createServer, type Server as HttpServer } from "node:http";
import { test, expect, beat } from "./_demo";
import { openPalette } from "../e2e/_ready";
import { emitTailscale, mockStateSocket } from "../e2e/_state-socket-mock";

const BEFORE = process.env.DEMO_VARIANT === "before";

let peerServer: HttpServer | undefined;
let peerOrigin = "";

test.describe("settings-remote demo", () => {
  test.beforeAll(async () => {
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
    if (!addr || typeof addr === "string") throw new Error("Failed to bind peer server");
    peerOrigin = `http://127.0.0.1:${addr.port}`;
  });

  test.afterAll(async () => {
    await new Promise<void>((resolve) => {
      if (!peerServer) return resolve();
      peerServer.close(() => resolve());
    });
  });

  /**
   * Proves: Settings → Remote manages embedded Tailscale state and peer hosts
   * cleanly on both desktop and mobile viewports alongside palette entries.
   *
   * Steps:
   * 1. Clean any prior `loom-2` host entry; mock `/ws/state` with
   *    `waiting_cert`; open `/` and open Settings via the palette.
   * 2. Base build: dwell on the Settings dialog showing no `Remote` tab, then
   *    stop.
   * 3. PR build: select `Remote`, show `waiting_cert`, then emit `ready` to
   *    reveal Canonical URL + MCP endpoint.
   * 4. Open `+ Add host`, fill the peer origin, wait for the live `/api/health`
   *    probe preview, save, and dwell on the reachable `loom-2` row.
   * 5. Open the command palette and filter `Remote` to show both palette
   *    entries, then clean up `loom-2`.
   */
  test("Settings Remote tab and palette actions", async ({ page }) => {
    await page.request.post("/api/hosts/remove", { data: { name: "loom-2" } }).catch(() => undefined);
    await mockStateSocket(page, {
      tailscale: {
        state: "waiting_cert",
        enabled: true,
        desiredHostname: "hk-loom",
        fqdn: "hk-loom.tail1234.ts.net",
        canonicalUrl: "",
      },
    });

    await page.goto("/");
    const input = await openPalette(page);
    await input.fill("Settings: Open");
    await page.keyboard.press("Enter");

    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_500);

    const remoteTab = dialog.getByRole("tab", { name: "Remote" });
    if (BEFORE || (await remoteTab.count()) === 0) {
      const legacyMcp = dialog.getByTestId("settings-mcp-endpoint");
      if ((await legacyMcp.count()) > 0) {
        await legacyMcp.scrollIntoViewIfNeeded();
      }
      await beat(page, 2_500);
      return;
    }

    await remoteTab.click();
    await expect(dialog.getByText("Provisioning HTTPS certificate…")).toBeVisible();
    await beat(page, 1_200);

    emitTailscale({
      state: "ready",
      enabled: true,
      desiredHostname: "hk-loom",
      fqdn: "hk-loom.tail1234.ts.net",
      account: "alice@example.com",
      tailnet: "tail1234.ts.net",
      canonicalUrl: "https://hk-loom.tail1234.ts.net",
    });
    await expect(dialog.getByTestId("remote-canonical-url")).toBeVisible();
    await beat(page, 1_200);

    const addButton = dialog.getByRole("button", { name: "+ Add host" });
    await addButton.scrollIntoViewIfNeeded();
    await addButton.click();
    await expect(dialog.getByTestId("add-host-form")).toContainText(/xk tailscale on/);
    await dialog.getByLabel("Host URL").fill(peerOrigin);
    await expect(dialog.getByTestId("add-host-probe-preview")).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_000);

    await dialog.getByRole("button", { name: "Save" }).click();
    const hostRow = dialog.getByTestId("other-host-row-loom-2");
    await expect(hostRow).toBeVisible({ timeout: 10_000 });
    await expect(hostRow.getByLabel("Reachable")).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_200);

    const linkBtn = dialog.getByRole("button", { name: "Link new host" });
    if ((await linkBtn.count()) > 0) {
      await linkBtn.scrollIntoViewIfNeeded();
      await linkBtn.click();
      const linkPanel = dialog.getByTestId("link-host-panel");
      await expect(linkPanel).toBeVisible();
      await beat(page, 1_000);
      await linkPanel.getByRole("button", { name: "Already installed" }).click();
      await beat(page, 800);
      const sshTab = linkPanel.getByTestId("link-host-tab-ssh");
      if ((await sshTab.count()) > 0) {
        await sshTab.click();
        await beat(page, 1_000);
      }
      const doneBtn = linkPanel.getByRole("button", { name: /Done|Cancel/ }).first();
      await doneBtn.click();
      await beat(page, 600);
    }

    const disclosure = dialog.getByTestId("settings-openai-mcp-disclosure");
    await disclosure.scrollIntoViewIfNeeded();
    await expect(disclosure).toHaveAttribute("aria-expanded", "false");
    await beat(page, 1_200);
    await disclosure.click();
    await expect(dialog.getByRole("switch", { name: "ChatGPT connector" })).toBeVisible();
    await dialog.getByTestId("settings-openai-mcp-status").scrollIntoViewIfNeeded();
    await beat(page, 1_500);
    await disclosure.click();
    await beat(page, 800);

    const paletteInput = await openPalette(page);
    await paletteInput.fill("Remote");
    await expect(page.getByRole("option", { name: "Remote: Copy canonical URL" })).toBeVisible();
    await beat(page, 2_000);

    await page.request.post("/api/hosts/remove", { data: { name: "loom-2" } }).catch(() => undefined);
  });
});
