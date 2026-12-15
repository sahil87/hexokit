/**
 * Demo: Settings → Remote → Add via SSH (desktop and mobile). Before:
 * Other hosts renders the `Enable built-in Tailscale (--tailscale)` toggle.
 * After: `Add via SSH` enrolls directly into built-in Tailscale without a
 * checkbox, streams NDJSON progress with clickable Tailscale login links, and
 * registers the direct `tailnet` host.
 *
 * Runs only under `just demo ssh-tailscale-handoff` (optionally `--before`),
 * against the throwaway e2e rig, desktop and mobile.
 */
import { test, expect, beat } from "./_demo";

test.describe("ssh-tailscale-handoff web demo", () => {
  /**
   * Proves: Settings → Remote → Other hosts supports Add via SSH with live
   * streamed Tailscale login links on both desktop and mobile viewports.
   *
   * Steps:
   * 1. Intercept `POST /api/hosts/connect-ssh` and `GET /api/hosts` to drive
   *    an observable NDJSON bootstrap stream adding `freshbox`.
   * 2. Open `/?settings=remote` and click `Add via SSH`.
   * 3. Dwell on the form (Before shows the checkbox; After shows checkbox-free
   *    always-Tailscale bootstrap).
   * 4. Fill `user@freshbox`, click `Connect`, and dwell on the registered
   *    `freshbox` row.
   */
  test("Settings Remote Add via SSH flow", async ({ page }) => {
    let added = false;
    await page.route("**/api/hosts", async (route) => {
      if (route.request().method() !== "GET") return route.continue();
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({
          self: { hostname: "local-box", os: "linux" },
          hosts: added
            ? [
                {
                  name: "freshbox",
                  url: "https://hk-freshbox.tail1234.ts.net",
                  canonicalUrl: "https://hk-freshbox.tail1234.ts.net",
                  transport: "tailnet",
                },
              ]
            : [],
        }),
      });
    });

    await page.route("**/api/hosts/connect-ssh", async (route) => {
      added = true;
      await route.fulfill({
        status: 200,
        headers: { "Content-Type": "application/x-ndjson" },
        body: [
          JSON.stringify({ type: "progress", line: "connecting to freshbox…" }),
          JSON.stringify({ type: "progress", line: "Sign in: https://login.tailscale.com/a/demo123" }),
          JSON.stringify({ type: "progress", line: "direct access verified at https://hk-freshbox.tail1234.ts.net" }),
          JSON.stringify({
            type: "done",
            origin: "https://hk-freshbox.tail1234.ts.net",
            name: "freshbox",
            transport: "tailnet",
          }),
        ].join("\n") + "\n",
      });
    });

    await page.route("**/api/hosts/check", async (route) => {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ results: [] }),
      });
    });

    await page.goto("/?settings=remote");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog).toBeVisible({ timeout: 10_000 });
    await beat(page, 1_000);

    const linkBtn = dialog.getByRole("button", { name: "Link new host" });
    if ((await linkBtn.count()) > 0) {
      await linkBtn.scrollIntoViewIfNeeded();
      await linkBtn.click();
      const sshTab = dialog.getByTestId("link-host-tab-ssh");
      if ((await sshTab.count()) > 0) {
        await sshTab.click();
      }
    } else {
      const addSshBtn = dialog.getByRole("button", { name: "Add via SSH" });
      await addSshBtn.scrollIntoViewIfNeeded();
      await addSshBtn.click();
    }
    await beat(page, 1_000);

    const form = dialog.getByTestId("add-ssh-host-form");
    await form.getByLabel("SSH target").fill("user@freshbox");
    await beat(page, 800);

    await form.getByRole("button", { name: "Connect" }).click();
    await expect(dialog.getByTestId("other-host-row-freshbox")).toBeVisible({ timeout: 10_000 });
    await beat(page, 2_000);
  });
});
