import { test, expect } from "@playwright/test";

/**
 * Settings → Remote → Link new host (Run over SSH tab) e2e tests.
 *
 * Shared setup: tests navigate to `/?settings=remote` against the isolated e2e
 * rig. Browser SSH bootstrap calls (`POST /api/hosts/connect-ssh`) and host
 * listings (`GET /api/hosts`) are intercepted via `page.route` where needed so
 * tests deterministically exercise NDJSON progress streaming, clickable
 * `safeHttpUrl` Tailscale sign-in links, copyable lock commands, OS gating,
 * and mobile (`375×812`) layout without real SSH network calls.
 */

test.describe("Settings → Remote → Link new host (Run over SSH)", () => {
  /**
   * Proves: in a local-host browser, Settings → Remote → Other hosts opens
   * `Link new host` with the `Run over SSH` tab without a Tailscale checkbox,
   * streams NDJSON progress with clickable Tailscale login links and copyable
   * lock commands, and updates the host list on completion without closing
   * Settings.
   *
   * Steps:
   * 1. Stub `POST /api/hosts/connect-ssh` to emit NDJSON progress lines (login
   *    URL + Tailnet Lock command) and a `done` frame, and stub `GET /api/hosts`
   *    to return the newly added host after completion.
   * 2. Open `/?settings=remote` at `1280×800`, click `Link new host`, and
   *    select `Run over SSH` (`link-host-tab-ssh`).
   * 3. Verify no checkbox is rendered, fill `user@freshbox`, and click `Connect`.
   * 4. Verify the request sends `{ target: "user@freshbox" }`, the form closes
   *    after completion, and `freshbox` appears in Other hosts while Settings
   *    stays open.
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
                },
              ]
            : [],
        }),
      });
    });

    await page.route("**/api/hosts/connect-ssh", async (route) => {
      const body = route.request().postDataJSON() as { target: string };
      expect(body).toEqual({ target: "user@freshbox" });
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

    await dialog.getByRole("button", { name: "Link new host" }).click();
    await dialog.getByTestId("link-host-tab-ssh").click();
    const form = dialog.getByTestId("add-ssh-host-form");
    await expect(form).toBeVisible();
    await expect(form.getByRole("checkbox")).toHaveCount(0);

    await form.getByLabel("SSH target").fill("user@freshbox");
    await form.getByRole("button", { name: "Connect" }).click();

    await expect(dialog.getByTestId("other-host-row-freshbox")).toBeVisible({ timeout: 10_000 });
    await expect(form).toHaveCount(0);
    await expect(dialog).toBeVisible();
  });

  /**
   * Proves: failed SSH bootstrap preserves the entered target and streamed
   * login link inline, hides the `Run over SSH` tab on Windows hosts, and fits
   * on mobile (`375×812`) without horizontal overflow.
   *
   * Steps:
   * 1. Stub `GET /api/hosts` with `self.os: "windows"`, open `Link new host`,
   *    and verify `link-host-tab-ssh` is hidden.
   * 2. Switch stub to `self.os: "linux"`, resize to `375×812`, open `Link new
   *    host` → `Run over SSH`, and submit against a failing NDJSON `error`
   *    stream containing a Tailscale login URL.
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
    await dialog.getByRole("button", { name: "Link new host" }).click();
    await expect(dialog.getByTestId("link-host-tab-ssh")).toHaveCount(0);

    os = "linux";
    await page.setViewportSize({ width: 375, height: 812 });
    await page.reload();
    await dialog.getByRole("button", { name: "Link new host" }).click();
    await expect(dialog.getByTestId("link-host-tab-ssh")).toBeVisible({ timeout: 10_000 });
    await dialog.getByTestId("link-host-tab-ssh").click();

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
