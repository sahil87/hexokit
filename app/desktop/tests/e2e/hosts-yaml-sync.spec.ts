/**
 * Desktop-shell e2e tests for `~/.config/hexokit/hosts.yaml` alignment,
 * focus/demand reconciliation, and `canonicalUrl` self-dedupe/copy.
 *
 * Shared setup: each test allocates a private temp `configHome` directory
 * (used as both `--user-data-dir` and `RK_CONFIG_DIR` via `launchShell`),
 * launches the Electron shell at the default desktop viewport against the
 * throwaway e2e rig, maps `.test` peer hostnames to `127.0.0.1` via
 * Chromium's `--host-resolver-rules` so non-loopback add/probe hits the real
 * rig `/api/health`, and cleans up `configHome` after closing the app.
 */
import { expect, test as base } from "@playwright/test";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { E2E_PORT, hostOrigins, launchShell, pageByOrigin, seedHosts } from "./_shell";

const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;
const PEER_HOST_A = `http://peer-a.test:${E2E_PORT}`;
const PEER_HOST_B = `http://peer-b.test:${E2E_PORT}`;
const RESOLVER_ARGS = [
  `--host-resolver-rules=MAP peer-a.test 127.0.0.1,MAP peer-b.test 127.0.0.1`,
];

const test = base.extend<{ configHome: string }>({
  configHome: async ({}, use) => {
    const dir = mkdtempSync(join(tmpdir(), "rk-desktop-hosts-yaml-e2e-"));
    try {
      await use(dir);
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  },
});

/**
 * Proves: adding a non-loopback host in Settings → Remote → Other hosts
 * persists it to `hosts.yaml` on disk without switching away from the active
 * host view, and removing it deletes it from both `hosts.yaml` and `hosts.json`.
 * Steps:
 * 1. Seed `hosts.json` with the local host and launch the Electron shell with `.test` host resolution.
 * 2. Open Settings → Remote, open `+ Add host`, enter `peer-a.test` with name `peer-a`, and save.
 * 3. Verify Settings → Remote remains open on the active host view, `peer-a` renders in Other hosts, and `hosts.yaml` contains `peer-a`.
 * 4. Click Remove → Confirm remove on `peer-a` and verify `hosts.yaml` and `hosts.json` no longer contain `peer-a`.
 */
test("Settings → Remote adds non-loopback host to hosts.yaml without switching and removes it cleanly", async ({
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

  const app = await launchShell(configHome, { args: RESOLVER_ARGS });
  try {
    const page = await pageByOrigin(app, a, READY_TIMEOUT);
    await page.getByRole("button", { name: "Open settings" }).click();
    const settings = page.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Remote" }).click();

    await settings.getByRole("button", { name: "+ Add host" }).click();
    await settings.getByLabel("Host URL").fill(PEER_HOST_A);
    await settings.getByLabel("Name (optional)").fill("peer-a");
    await expect(settings.getByTestId("add-host-probe-preview")).toBeVisible({ timeout: READY_TIMEOUT });
    await settings.getByRole("button", { name: "Save" }).click();

    await expect(settings.getByTestId("other-host-row-peer-a")).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(settings).toBeVisible();
    expect(page.url()).toContain(a);

    const yamlAfterAdd = readFileSync(join(configHome, "hosts.yaml"), "utf8");
    expect(yamlAfterAdd).toContain("name: peer-a");
    expect(yamlAfterAdd).toContain(`url: ${PEER_HOST_A}`);

    const row = settings.getByTestId("other-host-row-peer-a");
    await row.getByRole("button", { name: "Remove" }).click();
    await row.getByRole("button", { name: "Confirm remove" }).click();

    await expect(settings.getByTestId("other-host-row-peer-a")).toHaveCount(0);
    const yamlAfterRemove = readFileSync(join(configHome, "hosts.yaml"), "utf8");
    expect(yamlAfterRemove).not.toContain("peer-a");
    const jsonAfterRemove = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
      hosts: Array<{ name: string }>;
    };
    expect(jsonAfterRemove.hosts.map((h) => h.name)).toEqual(["e2e A"]);
  } finally {
    await app.close();
  }
});

/**
 * Proves: external edits and deletions in `hosts.yaml` reconcile into Desktop
 * Shell on window focus while preserving `id` and `accentColor` metadata for
 * renamed entries matched by URL.
 * Steps:
 * 1. Seed `hosts.json` (with `peer-a` carrying an `accentColor` and `hostsYamlSeeded: true`) and matching `hosts.yaml`, then launch the shell.
 * 2. Open Settings → Remote and confirm `peer-a` renders.
 * 3. Externally rewrite `hosts.yaml` to rename `peer-a` to `peer-renamed` and add `peer-b`, then trigger window focus.
 * 4. Verify `hosts.json` preserves `peer-a`'s original UUID and `accentColor` under `peer-renamed` and both rows render in Other hosts.
 * 5. Externally remove `peer-b` from `hosts.yaml`, trigger window focus, and verify `peer-b` disappears from Other hosts.
 */
test("external hosts.yaml rename, add, and removal reconcile on window focus preserving host metadata", async ({
  configHome,
}) => {
  const { a } = hostOrigins();
  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hostsYamlSeeded: true,
      hosts: [
        { id: "e2e-a", name: "e2e A", url: a },
        { id: "peer-uuid-1", name: "peer-a", url: PEER_HOST_A, accentColor: "#8b7ff0" },
      ],
    }),
  );
  writeFileSync(
    join(configHome, "hosts.yaml"),
    `version: 1\nhosts:\n  - name: peer-a\n    url: ${PEER_HOST_A}\n`,
  );

  const app = await launchShell(configHome, { args: RESOLVER_ARGS });
  try {
    const page = await pageByOrigin(app, a, READY_TIMEOUT);
    await page.getByRole("button", { name: "Open settings" }).click();
    const settings = page.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Remote" }).click();
    await expect(settings.getByTestId("other-host-row-peer-a")).toBeVisible();

    writeFileSync(
      join(configHome, "hosts.yaml"),
      `version: 1\nhosts:\n  - name: peer-renamed\n    url: ${PEER_HOST_A}\n  - name: peer-b\n    url: ${PEER_HOST_B}\n`,
    );
    await app.evaluate(({ BrowserWindow }) => {
      BrowserWindow.getAllWindows()[0]?.emit("focus");
    });

    await expect(settings.getByTestId("other-host-row-peer-renamed")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await expect(settings.getByTestId("other-host-row-peer-b")).toBeVisible();

    const jsonAfterRename = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
      hosts: Array<{ id: string; name: string; accentColor?: string }>;
    };
    const renamedEntry = jsonAfterRename.hosts.find((h) => h.name === "peer-renamed");
    expect(renamedEntry).toMatchObject({ id: "peer-uuid-1", accentColor: "#8b7ff0" });

    writeFileSync(
      join(configHome, "hosts.yaml"),
      `version: 1\nhosts:\n  - name: peer-renamed\n    url: ${PEER_HOST_A}\n`,
    );
    await app.evaluate(({ BrowserWindow }) => {
      BrowserWindow.getAllWindows()[0]?.emit("focus");
    });

    await expect(settings.getByTestId("other-host-row-peer-b")).toHaveCount(0, {
      timeout: READY_TIMEOUT,
    });
  } finally {
    await app.close();
  }
});

/**
 * Proves: a local loopback host's `canonicalUrl` persists via `canonicalUrl.set`,
 * exposes `Copy canonical URL` from another host view, and blocks re-adding
 * that `canonicalUrl` as a duplicate entry.
 * Steps:
 * 1. Seed `e2e A` (loopback with `canonicalUrl`) and `e2e B` (`localhost`, active) and launch the shell.
 * 2. Open Settings → Remote on `e2e B` and verify `e2e A` renders its canonical URL and `Copy canonical URL for e2e A` button.
 * 3. Open `+ Add host`, submit `e2e A`'s canonical URL, and verify the inline duplicate error names `e2e A`.
 * 4. Invoke `runkitShell.canonicalUrl.set` on `e2e B` and verify `hosts.json` persists the normalized canonical URL for `e2e B`.
 */
test("local host canonicalUrl exposes Copy canonical URL on remote views and blocks duplicate add", async ({
  configHome,
}) => {
  const { a, b } = hostOrigins();
  const canonicalUrl = "https://hk-macbook.tail1234.ts.net";
  const canonicalUrlB = "https://hk-box-b.tail1234.ts.net";
  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-b",
      hosts: [
        { id: "e2e-a", name: "e2e A", url: a, canonicalUrl },
        { id: "e2e-b", name: "e2e B", url: b },
      ],
    }),
  );

  const app = await launchShell(configHome);
  try {
    const pageB = await pageByOrigin(app, b, READY_TIMEOUT);
    await pageB.getByRole("button", { name: "Open settings" }).click();
    const settings = pageB.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Remote" }).click();

    const rowA = settings.getByTestId("other-host-row-e2e A");
    await expect(rowA).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(rowA.getByTestId("other-host-canonical-e2e A")).toHaveText(canonicalUrl);
    await expect(rowA.getByRole("button", { name: "Copy canonical URL for e2e A" })).toBeVisible();

    await settings.getByRole("button", { name: "+ Add host" }).click();
    await settings.getByLabel("Host URL").fill(canonicalUrl);
    await settings.getByLabel("Name (optional)").fill("mac-dup");
    await settings.getByRole("button", { name: "Save" }).click();

    await expect(settings.getByRole("alert")).toContainText(`Already registered as "e2e A" (${a})`);

    const setRes = await pageB.evaluate(
      (url) =>
        (window.runkitShell as { canonicalUrl: { set: (u: string) => Promise<unknown> } }).canonicalUrl.set(url),
      canonicalUrlB,
    );
    expect(setRes).toEqual({ ok: true });
    await expect
      .poll(() => {
        const stored = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
          hosts: Array<{ id: string; canonicalUrl?: string }>;
        };
        return stored.hosts.find((h) => h.id === "e2e-b")?.canonicalUrl;
      })
      .toBe(canonicalUrlB);
  } finally {
    await app.close();
  }
});
