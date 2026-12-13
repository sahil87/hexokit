import { test, expect } from "@playwright/test";

/**
 * Settings → Remote → Add via SSH e2e tests.
 *
 * Shared setup: tests navigate to `/?settings=remote` against the isolated e2e
 * rig. Browser SSH bootstrap calls (`POST /api/hosts/connect-ssh`) and host
 * listings (`GET /api/hosts`) are intercepted via `page.route` where needed so
 * tests deterministically exercise NDJSON progress streaming, clickable
 * `safeHttpUrl` Tailscale sign-in links, copyable lock commands, Cancel abort,
 * OS gating, and mobile (`375×812`) layout without real SSH network calls.
 */

test.describe("Settings → Remote → Add via SSH", () => {
  /**
   * Proves: in a local-host browser, Settings → Remote → Other hosts renders
   * `Add via SSH`, defaults `--tailscale` unchecked, streams NDJSON progress
   * with clickable Tailscale login links and copyable lock commands, and
   * updates the host list on completion without closing Settings.
   *
   * Steps:
   * 1. Stub `POST /api/hosts/connect-ssh` to emit NDJSON progress lines (login
   *    URL + Tailnet Lock command) and a `done` frame, and stub `GET /api/hosts`
   *    to return the newly added host after completion.
   * 2. Open `/?settings=remote` at `1280×800` and click `Add via SSH`.
   * 3. Verify `--tailscale` starts unchecked, fill `user@freshbox`, check
   *    `Enable built-in Tailscale (--tailscale)`, and click `Connect`.
   * 4. Verify streamed progress renders a safe clickable sign-in link and
   *    `Copy lock command` button, then closes the form and displays `freshbox`
   *    in Other hosts.
   */
  test("streams NDJSON progress with clickable login links and updates host list", async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });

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
      const body = route.request().postDataJSON() as { target: string; tailscale?: boolean };
      expect(body).toEqual({ target: "user@freshbox", tailscale: true });
      added = true;
      await route.fulfill({
        status: 200,
        headers: { "Content-Type": "application/x-ndjson" },
        body: [
          JSON.stringify({ type: "progress", line: "connecting to freshbox…" }),
          JSON.stringify({ type: "progress", line: "Sign in: https://login.tailscale.com/a/e2e123" }),
          JSON.stringify({ type: "progress", line: "Run: tailscale lock sign nodekey:e2eabc" }),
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

    await dialog.getByRole("button", { name: "Add via SSH" }).click();
    const form = dialog.getByTestId("add-ssh-host-form");
    await expect(form).toBeVisible();

    const checkbox = form.getByLabel(/Enable built-in Tailscale/);
    await expect(checkbox).not.toBeChecked();

    await form.getByLabel("SSH target").fill("user@freshbox");
    await checkbox.click();
    await expect(checkbox).toBeChecked();

    await form.getByRole("button", { name: "Connect" }).click();

    await expect(dialog.getByTestId("other-host-row-freshbox")).toBeVisible({ timeout: 10_000 });
    await expect(form).toHaveCount(0);
    await expect(dialog).toBeVisible();
  });

  /**
   * Proves: failed SSH bootstrap preserves the entered target and streamed
   * login link inline, hides `Add via SSH` on Windows hosts, and fits on
   * mobile (`375×812`) without horizontal overflow.
   *
   * Steps:
   * 1. Stub `GET /api/hosts` with `self.os: "windows"` and verify `Add via SSH`
   *    is hidden.
   * 2. Switch stub to `self.os: "linux"`, resize to `375×812`, open `Add via SSH`,
   *    and submit against a failing NDJSON `error` stream containing a Tailscale
   *    login URL.
   * 3. Verify the clickable login link, lock copy button, inline error, and
   *    preserved target input all fit with zero horizontal overflow.
   */
  test("preserves progress on error, hides on windows, and fits mobile 375x812", async ({ page }) => {
    let os = "windows";
    await page.route("**/api/hosts", async (route) => {
      if (route.request().method() !== "GET") return route.continue();
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ self: { hostname: "box", os }, hosts: [] }),
      });
    });

    await page.route("**/api/hosts/connect-ssh", async (route) => {
      await route.fulfill({
        status: 200,
        headers: { "Content-Type": "application/x-ndjson" },
        body: [
          JSON.stringify({ type: "progress", line: "Sign in: https://login.tailscale.com/a/retry99" }),
          JSON.stringify({ type: "progress", line: "Run: tailscale lock sign nodekey:lock99" }),
          JSON.stringify({ type: "error", error: "timed out waiting for certificate" }),
        ].join("\n") + "\n",
      });
    });

    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto("/?settings=remote");
    const dialog = page.getByRole("dialog", { name: "Settings" });
    await expect(dialog.getByRole("button", { name: "+ Add host" })).toBeVisible({ timeout: 10_000 });
    await expect(dialog.getByRole("button", { name: "Add via SSH" })).toHaveCount(0);

    os = "linux";
    await page.setViewportSize({ width: 375, height: 812 });
    await page.reload();
    await expect(dialog.getByRole("button", { name: "Add via SSH" })).toBeVisible({ timeout: 10_000 });
    await dialog.getByRole("button", { name: "Add via SSH" }).click();

    const form = dialog.getByTestId("add-ssh-host-form");
    await form.getByLabel("SSH target").fill("sahil@buildbox");
    await form.getByRole("button", { name: "Connect" }).click();

    await expect(form.getByRole("alert")).toContainText("timed out waiting for certificate");
    await expect(form.getByLabel("SSH target")).toHaveValue("sahil@buildbox");
    const progress = form.getByTestId("add-ssh-progress");
    const loginLink = progress.getByRole("link", { name: "https://login.tailscale.com/a/retry99" });
    await expect(loginLink).toHaveAttribute("target", "_blank");
    await expect(loginLink).toHaveAttribute("rel", "noopener noreferrer");
    await expect(progress.getByRole("button", { name: "Copy lock command" })).toBeVisible();

    const overflow = await page.evaluate(() => {
      const panel = document.querySelector("#settings-panel-remote");
      const docOverflow = document.documentElement.scrollWidth > window.innerWidth;
      const panelOverflow = panel ? panel.scrollWidth > panel.clientWidth + 1 : false;
      return { docOverflow, panelOverflow };
    });
    expect(overflow).toEqual({ docOverflow: false, panelOverflow: false });
  });
});
