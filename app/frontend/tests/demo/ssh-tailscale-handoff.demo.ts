/**
 * Demo: Settings → Remote → Add via SSH (desktop and mobile). Before:
 * Other hosts offers only `+ Add host` with no SSH bootstrap option. After:
 * local-host browser renders `Add via SSH`, defaults `--tailscale` unchecked,
 * streams NDJSON progress with clickable Tailscale login links and copyable
 * Tailnet Lock commands, and registers the direct `tailnet` host.
 *
 * Runs only under `just demo ssh-tailscale-handoff` (optionally `--before`),
 * against the throwaway e2e rig, desktop and mobile.
 */
import { test, expect, beat } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

test.describe("ssh-tailscale-handoff web demo", () => {
  /**
   * Proves: Settings → Remote → Other hosts supports Add via SSH with live
   * streamed Tailscale login links on both desktop and mobile viewports.
   *
   * Steps:
   * 1. Intercept `POST /api/hosts/connect-ssh` and `GET /api/hosts` to drive
   *    an observable NDJSON bootstrap stream adding `freshbox`.
   * 2. Open `/?settings=remote`.
   * 3. Base build: dwell showing only `+ Add host`, then stop.
   * 4. PR build: click `Add via SSH`, fill `user@freshbox`, toggle `--tailscale`,
   *    click `Connect`, dwell on the streamed login URL + `freshbox` row.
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
                  source: "hosts",
                  readOnly: false,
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
    await beat(page, 1_200);

    const addSshBtn = dialog.getByRole("button", { name: "Add via SSH" });
    if (BEFORE || (await addSshBtn.count()) === 0) {
      await beat(page, 2_500);
      return;
    }

    await addSshBtn.scrollIntoViewIfNeeded();
    await addSshBtn.click();
    await beat(page, 600);

    const form = dialog.getByTestId("add-ssh-host-form");
    await form.getByLabel("SSH target").fill("user@freshbox");
    await beat(page, 600);
    await form.getByLabel(/Enable built-in Tailscale/).click();
    await beat(page, 1_000);

    await form.getByRole("button", { name: "Connect" }).click();
    await expect(dialog.getByTestId("other-host-row-freshbox")).toBeVisible({ timeout: 10_000 });
    await beat(page, 2_000);
  });
});
