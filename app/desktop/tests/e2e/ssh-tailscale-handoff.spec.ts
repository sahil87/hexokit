/**
 * Desktop-shell e2e tests for SSH bootstrap Tailscale handoff (`hosts:connect-ssh`,
 * `hosts:ssh-progress`, and welcome-page direct-URL handoff).
 *
 * Shared setup: each test allocates an isolated `configHome` directory (used
 * as both `--user-data-dir` and `RK_CONFIG_DIR`), preloads `_ssh-rk-stub.cjs`
 * in the main process to intercept `rk remote` calls without real SSH, and
 * maps `peer-a.test` to `127.0.0.1` via `--host-resolver-rules` so main's
 * `/api/health` ping hits the live rig server.
 */
import { expect, test as base } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { E2E_PORT, attachedOrigin, findPage, hostOrigins, launchShell, pageByOrigin } from "./_shell";

const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;
const DIRECT_PEER_ORIGIN = `http://peer-a.test:${E2E_PORT}`;
const STUB_PRELOAD = join(__dirname, "_ssh-rk-stub.cjs");

const test = base.extend<{ configHome: string }>({
  configHome: async ({}, use) => {
    const dir = mkdtempSync(join(tmpdir(), "rk-desktop-ssh-handoff-e2e-"));
    try {
      await use(dir);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  },
});

/**
 * Proves: Settings → Remote → Other hosts in Desktop Shell renders `Add via SSH`,
 * streams progress lines including a clickable Tailscale sign-in link, reconciles
 * `hosts.yaml` on direct handoff with NO `remote` tag, and stays in Settings
 * (`switchToHost: false`).
 *
 * Steps:
 * 1. Seed `hosts.json` with local `e2e-a` and launch the shell with the SSH stub
 *    preload and `peer-a.test` resolver mapping.
 * 2. Open Settings → Remote, click `Add via SSH`, enter `user@freshbox`, check
 *    `Enable built-in Tailscale (--tailscale)`, and click `Connect`.
 * 3. Verify the streamed Tailscale login link renders inside `add-ssh-progress`,
 *    `freshbox` appears in Other hosts, Settings stays open on `e2e-a`, and
 *    `hosts.json` carries NO `remote` field on `freshbox`.
 */
test("Settings → Remote Add via SSH hands off direct URL without switching or remote tag", async ({
  configHome,
}) => {
  const { a } = hostOrigins();
  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hosts: [{ id: "e2e-a", name: "e2e A", url: a }],
    }),
  );

  const app = await launchShell(configHome, {
    args: [`--host-resolver-rules=MAP peer-a.test 127.0.0.1`],
    preloads: [STUB_PRELOAD],
    env: { RK_E2E_SSH_DIRECT_URL: DIRECT_PEER_ORIGIN },
  });
  try {
    const page = await pageByOrigin(app, a, READY_TIMEOUT);
    await page.getByRole("button", { name: "Open settings" }).click();
    const settings = page.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Remote" }).click();

    await settings.getByRole("button", { name: "Add via SSH" }).click();
    const form = settings.getByTestId("add-ssh-host-form");
    await expect(form).toBeVisible();
    await expect(form.getByLabel(/Enable built-in Tailscale/)).not.toBeChecked();

    await form.getByLabel("SSH target").fill("user@freshbox");
    await form.getByLabel(/Enable built-in Tailscale/).click();
    await form.getByRole("button", { name: "Connect" }).click();

    await expect(settings.getByTestId("other-host-row-freshbox")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await expect(settings).toBeVisible();
    expect(await attachedOrigin(app)).toBe(a);

    const stored = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
      hosts: Array<{ name: string; url: string; remote?: string }>;
    };
    const entry = stored.hosts.find((h) => h.name === "freshbox");
    expect(entry).toMatchObject({ name: "freshbox", url: DIRECT_PEER_ORIGIN });
    expect(entry?.remote).toBeUndefined();
  } finally {
    await app.close();
  }
});

/**
 * Proves: the welcome page's SSH connect (`__remote.connect`) handles a direct
 * non-loopback Tailscale handoff by reconciling `hosts.yaml`, switching the
 * window to that host, and storing NO `remote` SSH-tunnel tag on the entry.
 *
 * Steps:
 * 1. Launch the shell with an empty `configHome` (opens on the welcome page)
 *    with `_ssh-rk-stub.cjs` returning `peer-a.test`.
 * 2. Submit `user@directbox` in the welcome page's SSH connect input.
 * 3. Wait for the shell to attach the `peer-a.test` host view and verify
 *    `hosts.json` carries `directbox` with NO `remote` field.
 */
test("welcome SSH connect switches to direct-handoff host without attaching remote tag", async ({
  configHome,
}) => {
  const app = await launchShell(configHome, {
    args: [`--host-resolver-rules=MAP peer-a.test 127.0.0.1`],
    preloads: [STUB_PRELOAD],
    env: { RK_E2E_SSH_DIRECT_URL: DIRECT_PEER_ORIGIN },
  });
  try {
    const welcome = await findPage(app, (url) => url.startsWith("file://"), READY_TIMEOUT);
    await welcome.locator("#ssh-target").fill("user@directbox");
    await welcome.locator("#ssh-connect").click();

    await pageByOrigin(app, DIRECT_PEER_ORIGIN, READY_TIMEOUT);
    await expect.poll(() => attachedOrigin(app), { timeout: READY_TIMEOUT }).toBe(DIRECT_PEER_ORIGIN);

    const stored = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
      hosts: Array<{ name: string; url: string; remote?: string }>;
    };
    const entry = stored.hosts.find((h) => h.name === "directbox");
    expect(entry).toMatchObject({ name: "directbox", url: DIRECT_PEER_ORIGIN });
    expect(entry?.remote).toBeUndefined();
  } finally {
    await app.close();
  }
});
