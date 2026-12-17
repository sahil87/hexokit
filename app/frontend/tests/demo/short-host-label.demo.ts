/**
 * Demo: Automatic short host label default (substring before first dot) when
 * probing a dotted FQDN peer in Settings → Hosts `+ Add host` and displaying
 * a dotted FQDN self host without `instance_name` (desktop and mobile).
 *
 * Before: the self row, `Name (optional)` placeholder, and live probe preview
 * bar all render the full FQDN
 * `dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal`.
 * After: all three render `dev-ws-sahil-04` while keeping the raw FQDN intact
 * as `This host`'s secondary hint.
 *
 * Runs only under `just demo short-host-label` (optionally `--before`),
 * against the throwaway e2e rig, once per project (desktop and mobile).
 *
 * Shared setup: local `/api/health` and peer
 * `https://hk-dev-ws-sahil-04.bat-ordinal.ts.net/api/health` are intercepted
 * via `page.route` to return a dotted cloud-VM FQDN with no `instanceName`.
 */
import { test, expect, beat } from "./_demo";

const FQDN_PEER_URL = "https://hk-dev-ws-sahil-04.bat-ordinal.ts.net";
const FQDN_HOSTNAME = "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal";

test.describe("short-host-label demo", () => {
  /**
   * Proves: Settings → Hosts `+ Add host` and self host display surfaces
   * automatically derive the short label before the first dot from a dotted
   * FQDN when `instance_name` is unset, on both desktop and mobile viewports.
   *
   * Steps:
   * 1. Stub local `/api/health` and the remote peer's `/api/health` to return
   *    a dotted FQDN hostname with no `instanceName`.
   * 2. Navigate to `/?settings=hosts` and dwell on the self host row.
   * 3. Click `+ Add host`, enter the remote peer's Tailscale URL, and wait
   *    for the live probe preview card.
   * 4. Focus the `Name (optional)` input and dwell so both the placeholder and
   *    the probe preview bar are clearly visible.
   */
  test("Settings → Hosts short label on self row and + Add host probe", async ({ page }) => {
    await page.route("**/api/health", async (route) => {
      const url = route.request().url();
      if (url.startsWith(FQDN_PEER_URL)) {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          headers: { "access-control-allow-origin": "*" },
          body: JSON.stringify({
            status: "ok",
            hostname: FQDN_HOSTNAME,
            os: "linux",
            version: "4.0.2",
          }),
        });
        return;
      }
      const response = await route.fetch();
      const body = (await response.json()) as Record<string, unknown>;
      delete body.instanceName;
      body.hostname = FQDN_HOSTNAME;
      await route.fulfill({
        response,
        contentType: "application/json",
        body: JSON.stringify(body),
      });
    });

    await page.goto("/?settings=hosts");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_500);

    await dialog.getByRole("button", { name: "+ Add host" }).click();
    const urlInput = dialog.getByLabel("Host URL");
    await expect(urlInput).toBeVisible();
    await urlInput.fill(FQDN_PEER_URL);

    const preview = dialog.getByTestId("add-host-probe-preview");
    await expect(preview).toBeVisible({ timeout: 5_000 });
    await preview.scrollIntoViewIfNeeded();
    await dialog.getByLabel("Name (optional)").focus();
    await beat(page, 2_500);
  });
});
