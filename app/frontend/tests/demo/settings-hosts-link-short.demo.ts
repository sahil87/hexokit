/**
 * Demo: Settings → Hosts short Link New Host command and clarified Access
 * control copy (desktop and mobile). Before: Link New Host shows a 193-char
 * shell one-liner with full https:// URL and Access control reads "Only my
 * Tailscale account" / "Tailnet members" without an untagged-host note.
 * After: Link New Host uses `https://hexokit.com/link` with bare `*.ts.net`
 * FQDN, and Access control reads "Owner only" / "Tailnet ACLs" with explicit
 * tagged-device guidance.
 *
 * Runs only under `just demo settings-hosts-link-short` (optionally `--before`),
 * against the throwaway e2e rig, once per project (desktop and mobile).
 *
 * Shared setup: `/ws/state` is mocked with `mockStateSocket` in `ready` state
 * (`canonicalUrl: "https://hk-mac-mini.bat-ordinal.ts.net"`, `tagged: false`,
 * `allowTailnetMembers: false`) and `POST /api/settings` is intercepted to
 * accept `tailscale.allow_tailnet_members` toggles without mutating host state.
 */
import { test, expect, beat } from "./_demo";
import { emitTailscale, mockStateSocket } from "../e2e/_state-socket-mock";

test.describe("settings-hosts-link-short demo", () => {
  /**
   * Proves: Settings → Hosts renders the shortened `https://hexokit.com/link`
   * onboarding command (New machine + Already installed) and clarified Access
   * control labels/notes cleanly on both desktop and mobile viewports.
   *
   * Steps:
   * 1. Mock `/ws/state` with Tailscale `ready` (`canonicalUrl` on `*.ts.net`)
   *    and stub `POST /api/settings` for `tailscale.allow_tailnet_members`.
   * 2. Navigate to `/?settings=hosts` and open `Link new host`.
   * 3. Dwell on the `New machine` command, switch to `Already installed`, dwell,
   *    and close `Link new host`.
   * 4. Scroll to the `Access control` group, dwell on the default owner-only
   *    state, click the second toggle button to switch to Tailnet ACLs, and
   *    dwell on the updated state.
   */
  test("Link new host short command and Access control copy", async ({ page }) => {
    let allowMembers = false;
    await mockStateSocket(page, {
      tailscale: {
        state: "ready",
        enabled: true,
        desiredHostname: "hk-mac-mini",
        fqdn: "hk-mac-mini.bat-ordinal.ts.net",
        canonicalUrl: "https://hk-mac-mini.bat-ordinal.ts.net",
        account: "sahil@example.com",
        tailnet: "bat-ordinal.ts.net",
        tagged: false,
        allowTailnetMembers: false,
      },
    });
    await page.route("**/api/settings", async (route) => {
      if (route.request().method() === "POST") {
        const payload = route.request().postDataJSON() as Record<string, unknown>;
        if (typeof payload["tailscale.allow_tailnet_members"] === "boolean") {
          allowMembers = payload["tailscale.allow_tailnet_members"];
          emitTailscale({
            state: "ready",
            enabled: true,
            desiredHostname: "hk-mac-mini",
            fqdn: "hk-mac-mini.bat-ordinal.ts.net",
            canonicalUrl: "https://hk-mac-mini.bat-ordinal.ts.net",
            account: "sahil@example.com",
            tailnet: "bat-ordinal.ts.net",
            tagged: false,
            allowTailnetMembers: allowMembers,
          });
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
    await beat(page, 1_000);

    await dialog.getByRole("button", { name: "Link new host" }).click();
    const panel = dialog.getByTestId("link-host-panel");
    const cmd = panel.getByTestId("link-host-command");
    await expect(cmd).toBeVisible();
    await cmd.scrollIntoViewIfNeeded();
    await beat(page, 2_000);

    await panel.getByRole("button", { name: "Already installed" }).click();
    await beat(page, 1_500);

    await panel.getByRole("button", { name: "Done" }).click();
    await beat(page, 600);

    const accessGroup = dialog.getByRole("group", { name: "Access control" });
    await accessGroup.scrollIntoViewIfNeeded();
    await expect(accessGroup).toBeVisible();
    await beat(page, 2_000);

    const buttons = accessGroup.getByRole("button");
    await buttons.nth(1).click();
    await beat(page, 2_000);
  });
});
