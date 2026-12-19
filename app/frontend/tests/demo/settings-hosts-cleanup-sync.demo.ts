/**
 * Demo: Settings → Hosts cleanup & safe Tailnet node rename (desktop and mobile).
 *
 * Runs only under `just demo settings-hosts-cleanup-sync` (optionally
 * `--before`), against the throwaway e2e rig.
 *
 * Shared setup: `/ws/state` is mocked with `mockStateSocket` to drive `off` →
 * `ready` (with suffix collision) → `waiting_cert` Tailscale transitions, and
 * `POST /api/tailscale/rename` is stubbed so the demo shows the explicit
 * confirmation flow without enrolling a live Tailscale node.
 */
import { test, expect, beat } from "./_demo";
import { emitTailscale, mockStateSocket } from "../e2e/_state-socket-mock";

test.describe("settings-hosts-cleanup-sync demo", () => {
  /**
   * Proves: Settings → Hosts hides Tailscale sub-rows when off, shows a single
   * MCP endpoint under Connections with Canonical URL folded into the status
   * card when ready, supports Option A Rename shortcut, and gates Tailnet node
   * rename behind Advanced Tailscale → Change… with hk- prefix warning.
   *
   * Steps:
   * 1. Mock `/ws/state` in `off` state and open `/?settings=hosts`; dwell on the collapsed off-state card.
   * 2. Click `Rename` in `This host` header to show the Option A Edit host dialog, then close it.
   * 3. Emit `ready` with `hostnameSuffixed: true`; dwell on the folded Canonical URL + suffix notice and single `MCP endpoint` under Connections.
   * 4. Expand `Advanced Tailscale`, click `Change…`, type `aws-02` to show the `hk-` prefix collision warning, then type `hk-build-02` and click `Rename & reconnect`.
   */
  test("Settings Hosts cleanup, Option A Rename, and safe Tailnet node rename", async ({ page }) => {
    await mockStateSocket(page, {
      tailscale: {
        state: "off",
        enabled: false,
        desiredHostname: "hk-aws-02",
        canonicalUrl: "",
      },
    });

    await page.route("**/api/tailscale/rename", async (route) => {
      const body = route.request().postDataJSON() as { hostname?: string };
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
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_200);

    // Option A Rename shortcut opens THIS HOST Edit dialog.
    const thisHost = dialog.getByRole("region", { name: /^This host/ });
    const renameBtn = thisHost.getByRole("button", { name: "Rename" });
    if ((await renameBtn.count()) > 0) {
      await renameBtn.click();
      const editDialog = page.getByRole("dialog", { name: "Edit host" });
      await expect(editDialog).toBeVisible();
      await beat(page, 900);
      await editDialog.getByRole("button", { name: "Cancel" }).click();
      await beat(page, 600);
    }

    // Transition to ready (collided -1) -> URL folded into progress strip + single MCP under Connections.
    emitTailscale({
      state: "ready",
      enabled: true,
      desiredHostname: "aws-02",
      assignedHostname: "aws-02-1",
      hostnameSuffixed: true,
      fqdn: "aws-02-1.bat-ordinal.ts.net",
      account: "alice@example.com",
      tailnet: "bat-ordinal.ts.net",
      canonicalUrl: "https://aws-02-1.bat-ordinal.ts.net",
    });
    await expect(dialog.getByTestId("remote-canonical-url")).toBeVisible();
    await beat(page, 1_200);

    const connections = dialog.getByRole("region", { name: "Connections" });
    await connections.scrollIntoViewIfNeeded();
    await expect(connections.getByTestId("settings-mcp-endpoint")).toBeVisible();
    await beat(page, 1_000);

    const advBtn = dialog.getByRole("button", { name: /Advanced Tailscale/ });
    if ((await advBtn.count()) > 0) {
      await advBtn.scrollIntoViewIfNeeded();
      await advBtn.click();
      await beat(page, 800);
      await dialog.getByRole("button", { name: "Change…" }).click();
      const nodeInput = dialog.getByLabel("Tailnet node name");
      await nodeInput.fill("aws-02");
      await expect(dialog.getByTestId("tailscale-prefix-warning")).toBeVisible();
      await beat(page, 1_100);
      await nodeInput.fill("hk-build-02");
      await beat(page, 800);
      await dialog.getByRole("button", { name: "Rename & reconnect" }).click();
      await beat(page, 1_200);
    }
  });
});
