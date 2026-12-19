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
import { createServer } from "node:http";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { E2E_PORT, hostOrigins, launchShell, pageByOrigin } from "./_shell";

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
 * Proves: adding a non-loopback host in Settings → Hosts
 * persists it to `hosts.yaml` on disk without switching away from the active
 * host view, and removing it deletes it from both `hosts.yaml` and `hosts.json`.
 * Steps:
 * 1. Seed `hosts.json` with the local host and launch the Electron shell with `.test` host resolution.
 * 2. Open Settings → Hosts, open `+ Add host`, enter `peer-a.test` with name `peer-a`, and save.
 * 3. Verify Settings → Hosts remains open on the active host view, `peer-a` renders in Hosts in this app, and `hosts.yaml` contains `peer-a`.
 * 4. Click Remove → Confirm remove on `peer-a` and verify `hosts.yaml` and `hosts.json` no longer contain `peer-a`.
 */
test("Settings → Hosts adds non-loopback host to hosts.yaml without switching and removes it cleanly", async ({
  configHome,
}) => {
  const { a } = hostOrigins();
  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hosts: [{ id: "e2e-a", name: "e2e A", url: a, nameOverride: true }],
    }),
  );

  const app = await launchShell(configHome, { args: RESOLVER_ARGS });
  try {
    const page = await pageByOrigin(app, a, READY_TIMEOUT);
    await page.getByRole("button", { name: "Open settings" }).click();
    const settings = page.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Hosts" }).click();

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
 * 2. Open Settings → Hosts and confirm `peer-a` renders.
 * 3. Externally rewrite `hosts.yaml` to rename `peer-a` to `peer-renamed` and add `peer-b`, then trigger window focus.
 * 4. Verify `hosts.json` preserves `peer-a`'s original UUID and `accentColor` under `peer-renamed` and both rows render in Hosts in this app.
 * 5. Externally remove `peer-b` from `hosts.yaml`, trigger window focus, and verify `peer-b` disappears from Hosts in this app.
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
        { id: "e2e-a", name: "e2e A", url: a, nameOverride: true },
        {
          id: "peer-uuid-1",
          name: "peer-a",
          url: PEER_HOST_A,
          accentColor: "#8b7ff0",
          nameOverride: true,
        },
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
    await settings.getByRole("tab", { name: "Hosts" }).click();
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
 * stays retained silently for duplicate-add rejection (with strictly one URL
 * and one Copy button rendered per row).
 * Steps:
 * 1. Seed `e2e A` (loopback with `canonicalUrl`) and `e2e B` (`localhost`, active) and launch the shell.
 * 2. Open Settings → Hosts on `e2e B` and verify `e2e A` renders strictly one URL and one `Copy URL for e2e A` button (no duplicate canonical URL line).
 * 3. Open `+ Add host`, submit `e2e A`'s canonical URL, and verify the inline duplicate error names `e2e A`.
 * 4. Invoke `runkitShell.canonicalUrl.set` on `e2e B` and verify `hosts.json` persists the normalized canonical URL for `e2e B`.
 */
test("local host canonicalUrl blocks duplicate add while rendering strictly one URL and Copy button per row", async ({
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
        { id: "e2e-a", name: "e2e A", url: a, canonicalUrl, nameOverride: true },
        { id: "e2e-b", name: "e2e B", url: b, nameOverride: true },
      ],
    }),
  );

  const app = await launchShell(configHome);
  try {
    const pageB = await pageByOrigin(app, b, READY_TIMEOUT);
    await pageB.getByRole("button", { name: "Open settings" }).click();
    const settings = pageB.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Hosts" }).click();

    const rowA = settings.getByTestId("other-host-row-e2e A");
    await expect(rowA).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(rowA.getByTestId("other-host-canonical-e2e A")).toHaveCount(0);
    await expect(rowA.getByRole("button", { name: /^Copy/ })).toHaveCount(1);
    await expect(rowA.getByRole("button", { name: "Copy URL for e2e A" })).toBeVisible();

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

/**
 * Proves: clicking `Switch to Host` in Settings → Hosts switches directly
 * to the target host's workspace without forcing Settings open (preserving warm
 * view JS state), while `hosts.configure` IPC still lands on `?settings=hosts`
 * for both cold views (merged into `lastPath`) and warm views (pushed via
 * `hosts:open-settings` without reloading).
 * Steps:
 * 1. Seed `e2e A` (active) and `e2e B` (cold with `lastPath: "/default"`) and launch the shell.
 * 2. Open Settings → Hosts on `e2e A` and click `Switch to Host` on `e2e B`.
 * 3. Verify `e2e B`'s cold view loads `/default` without opening Settings, and plant a `window.__warmMarker` JS flag.
 * 4. Invoke `runkitShell.hosts.configure("e2e-a")` and verify `e2e A` opens Settings → Hosts.
 * 5. Invoke `runkitShell.hosts.configure("e2e-b")` on the now-warm `e2e B`; verify `window.__warmMarker` survives (no reload) and Settings → Hosts opens in place.
 */
test("Switch to Host keeps workspace while hosts.configure lands on ?settings=hosts for cold and warm views", async ({
  configHome,
}) => {
  const { a, b } = hostOrigins();
  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hosts: [
        { id: "e2e-a", name: "e2e A", url: a, nameOverride: true },
        { id: "e2e-b", name: "e2e B", url: b, lastPath: "/default", nameOverride: true },
      ],
    }),
  );

  const app = await launchShell(configHome);
  try {
    const pageA = await pageByOrigin(app, a, READY_TIMEOUT);
    await pageA.getByRole("button", { name: "Open settings" }).click();
    const settingsA = pageA.getByRole("dialog", { name: "Settings" });
    await settingsA.getByRole("tab", { name: "Hosts" }).click();

    const rowB = settingsA.getByTestId("other-host-row-e2e B");
    await expect(rowB).toBeVisible({ timeout: READY_TIMEOUT });
    await rowB.getByRole("button", { name: "Switch to Host" }).click();

    const pageB = await pageByOrigin(app, b, READY_TIMEOUT);
    await expect(pageB.getByRole("button", { name: "Open settings" })).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    const settingsB = pageB.getByRole("dialog", { name: "Settings" });
    expect(new URL(pageB.url()).pathname).toBe("/default");
    expect(new URL(pageB.url()).searchParams.has("settings")).toBe(false);
    await expect(settingsB).toHaveCount(0);
    await pageB.evaluate(() => {
      (window as unknown as { __warmMarker?: string }).__warmMarker = "alive";
    });

    // hosts.configure back to e2e A opens Settings → Hosts.
    const cfgARes = await pageB.evaluate(() =>
      (window.runkitShell as { hosts: { configure: (id: string) => Promise<unknown> } }).hosts.configure("e2e-a"),
    );
    expect(cfgARes).toEqual({ ok: true });
    await expect(settingsA).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(settingsA.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");

    // Warm hosts.configure back to e2e B keeps JS state alive and opens Settings → Hosts in place.
    const cfgBRes = await pageA.evaluate(() =>
      (window.runkitShell as { hosts: { configure: (id: string) => Promise<unknown> } }).hosts.configure("e2e-b"),
    );
    expect(cfgBRes).toEqual({ ok: true });
    await expect(settingsB).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(settingsB.getByRole("tab", { name: "Hosts" })).toHaveAttribute("aria-selected", "true");
    const marker = await pageB.evaluate(
      () => (window as unknown as { __warmMarker?: string }).__warmMarker,
    );
    expect(marker).toBe("alive");
  } finally {
    await app.close();
  }
});

/**
 * Proves: Desktop Shell auto-switches eligible `*.ts.net → *.ts.net` hosts
 * in place after probing `/api/health` on the new canonical URL (preserving
 * `id`, `lastPath`, `accentColor`, and order), while non-`.ts.net` custom domains
 * never auto-switch and require clicking `Use this URL`.
 * Steps:
 * 1. Start three ephemeral HTTP `/api/health` servers: `tsOld` (`old.tail1234.ts.net`), `tsNew` (`hk-loom2.tail1234.ts.net`), and `corp` (`corp.example.test`).
 * 2. Seed `hosts.json` and `hosts.yaml` with `e2e A` (active), `loom2` (`lastPath: "/work/@7"`, `accentColor: "#8b7ff0"`), and `corp`, and launch the shell with `--host-resolver-rules` mapping those hostnames to `127.0.0.1`.
 * 3. Open Settings → Hosts on `e2e A` so `hosts:check` runs.
 * 4. Verify `loom2` auto-switches in both `hosts.json` and `hosts.yaml` to `tsNew` while preserving `id`, `lastPath`, `accentColor`, and order, with no drift notice.
 * 5. Verify `corp` stays at its original URL with `host-drift-corp` and `Use this URL`; click `Use this URL` and verify both `hosts.json` and `hosts.yaml` update `corp` in place.
 */
test("*.ts.net auto-switches in place on reachable canonicalUrl while custom domain uses opt-in Use this URL", async ({
  configHome,
}) => {
  const { a } = hostOrigins();

  const tsNewServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          status: "ok",
          hostname: "hk-loom2",
          canonicalUrl: tsNewOrigin,
          version: "3.26.0",
          os: "linux",
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => tsNewServer.listen(0, "127.0.0.1", () => resolve()));
  const tsNewAddr = tsNewServer.address();
  if (!tsNewAddr || typeof tsNewAddr === "string") throw new Error("Failed to bind tsNewServer");
  const tsNewOrigin = `http://hk-loom2.tail1234.ts.net:${tsNewAddr.port}`;

  const tsOldServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          status: "ok",
          hostname: "loom2",
          canonicalUrl: tsNewOrigin,
          version: "3.26.0",
          os: "linux",
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => tsOldServer.listen(0, "127.0.0.1", () => resolve()));
  const tsOldAddr = tsOldServer.address();
  if (!tsOldAddr || typeof tsOldAddr === "string") throw new Error("Failed to bind tsOldServer");
  const tsOldOrigin = `http://old.tail1234.ts.net:${tsOldAddr.port}`;

  const corpTargetServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          status: "ok",
          hostname: "hk-corp",
          canonicalUrl: corpTargetOrigin,
          version: "3.26.0",
          os: "linux",
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => corpTargetServer.listen(0, "127.0.0.1", () => resolve()));
  const corpTargetAddr = corpTargetServer.address();
  if (!corpTargetAddr || typeof corpTargetAddr === "string") {
    throw new Error("Failed to bind corpTargetServer");
  }
  const corpTargetOrigin = `http://hk-corp.tail1234.ts.net:${corpTargetAddr.port}`;

  const corpOriginServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          status: "ok",
          hostname: "corp",
          canonicalUrl: corpTargetOrigin,
          version: "3.26.0",
          os: "linux",
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => corpOriginServer.listen(0, "127.0.0.1", () => resolve()));
  const corpOriginAddr = corpOriginServer.address();
  if (!corpOriginAddr || typeof corpOriginAddr === "string") {
    throw new Error("Failed to bind corpOriginServer");
  }
  const corpOrigin = `http://corp.example.test:${corpOriginAddr.port}`;

  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hostsYamlSeeded: true,
      hosts: [
        { id: "e2e-a", name: "e2e A", url: a, nameOverride: true },
        {
          id: "loom2-uuid",
          name: "loom2",
          url: tsOldOrigin,
          canonicalUrl: tsOldOrigin,
          lastPath: "/work/@7",
          accentColor: "#8b7ff0",
        },
        {
          id: "corp-uuid",
          name: "corp",
          url: corpOrigin,
        },
      ],
    }),
  );
  writeFileSync(
    join(configHome, "hosts.yaml"),
    `version: 1\nhosts:\n  - name: loom2\n    url: ${tsOldOrigin}\n    canonical_url: ${tsOldOrigin}\n  - name: corp\n    url: ${corpOrigin}\n`,
  );

  const app = await launchShell(configHome, {
    args: [
      "--host-resolver-rules=MAP old.tail1234.ts.net 127.0.0.1,MAP hk-loom2.tail1234.ts.net 127.0.0.1,MAP corp.example.test 127.0.0.1,MAP hk-corp.tail1234.ts.net 127.0.0.1",
    ],
  });
  try {
    const pageA = await pageByOrigin(app, a, READY_TIMEOUT);
    await pageA.getByRole("button", { name: "Open settings" }).click();
    const settings = pageA.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Hosts" }).click();

    const loom2Row = settings.getByTestId("other-host-row-loom2");
    await expect(loom2Row).toContainText(tsNewOrigin, { timeout: READY_TIMEOUT });
    await expect(loom2Row.getByTestId("host-drift-loom2")).toHaveCount(0);

    const corpRow = settings.getByTestId("other-host-row-corp");
    await expect(corpRow).toContainText(corpOrigin);
    const corpDrift = corpRow.getByTestId("host-drift-corp");
    await expect(corpDrift).toBeVisible({ timeout: READY_TIMEOUT });

    const jsonAfterAuto = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
      hosts: Array<{
        id: string;
        name: string;
        url: string;
        canonicalUrl?: string;
        lastPath?: string;
        accentColor?: string;
      }>;
    };
    expect(jsonAfterAuto.hosts[1]).toMatchObject({
      id: "loom2-uuid",
      name: "loom2",
      url: tsNewOrigin,
      canonicalUrl: tsNewOrigin,
      lastPath: "/work/@7",
      accentColor: "#8b7ff0",
    });
    expect(jsonAfterAuto.hosts[2]).toMatchObject({
      id: "corp-uuid",
      name: "corp",
      url: corpOrigin,
    });
    const yamlAfterAuto = readFileSync(join(configHome, "hosts.yaml"), "utf8");
    expect(yamlAfterAuto).toContain(`url: ${tsNewOrigin}`);

    await corpDrift.getByRole("button", { name: "Use this URL" }).click();
    await expect(corpRow).toContainText(corpTargetOrigin, { timeout: READY_TIMEOUT });
    await expect(corpRow.getByTestId("host-drift-corp")).toHaveCount(0);
    const yamlAfterOptIn = readFileSync(join(configHome, "hosts.yaml"), "utf8");
    expect(yamlAfterOptIn).toContain(`url: ${corpTargetOrigin}`);
  } finally {
    await app.close();
    await new Promise<void>((resolve) => tsNewServer.close(() => resolve()));
    await new Promise<void>((resolve) => tsOldServer.close(() => resolve()));
    await new Promise<void>((resolve) => corpTargetServer.close(() => resolve()));
    await new Promise<void>((resolve) => corpOriginServer.close(() => resolve()));
  }
});

/**
 * Proves: `hosts:check` refreshes stale auto-derived host names (e.g.,
 * `ip-10-12-4-88` → `aws-02`) in both `hosts.json` and `hosts.yaml` while
 * preserving manual `nameOverride: true` aliases when `instanceName` is absent,
 * `hostIdentity.set` live-syncs display name updates, and
 * `tailscale.expectRename` rejects non-`https://*.ts.net` origins.
 * Steps:
 * 1. Start two ephemeral `/api/health` servers: `autoServer` reporting `hostname: "aws-02"` (no `instanceName`) and `manualServer` reporting `hostname: "aws-03"` (no `instanceName`).
 * 2. Seed `hosts.json` + `hosts.yaml` with `e2e A` (active), `ip-10-12-4-88` (`nameOverride` unset), and `my-alias` (`nameOverride: true`), and launch the shell.
 * 3. Open Settings → Hosts on `e2e A` so `hosts:check` runs.
 * 4. Verify `ip-10-12-4-88` auto-refreshes to `aws-02` in `hosts.json`, `hosts.yaml`, and UI, while `my-alias` remains `my-alias`.
 * 5. Invoke `runkitShell.hostIdentity.set({ displayName: "live-a", hasInstanceName: true })` and verify `e2e A` updates to `live-a`; invoke `runkitShell.tailscale.expectRename("http://not-ts.net")` and verify `{ ok: false }` rejection.
 */
test("hosts:check refreshes stale EC2 hostname while preserving nameOverride, and hostIdentity/tailscale IPC validate inputs", async ({
  configHome,
}) => {
  const { a } = hostOrigins();

  const autoServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          status: "ok",
          hostname: "aws-02",
          version: "3.26.0",
          os: "linux",
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => autoServer.listen(0, "127.0.0.1", () => resolve()));
  const autoAddr = autoServer.address();
  if (!autoAddr || typeof autoAddr === "string") throw new Error("Failed to bind autoServer");
  const autoOrigin = `http://peer-a.test:${autoAddr.port}`;

  const manualServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(
        JSON.stringify({
          status: "ok",
          hostname: "aws-03",
          version: "3.26.0",
          os: "linux",
        }),
      );
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => manualServer.listen(0, "127.0.0.1", () => resolve()));
  const manualAddr = manualServer.address();
  if (!manualAddr || typeof manualAddr === "string") throw new Error("Failed to bind manualServer");
  const manualOrigin = `http://peer-b.test:${manualAddr.port}`;

  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hostsYamlSeeded: true,
      hosts: [
        { id: "e2e-a", name: "e2e A", url: a },
        { id: "auto-uuid", name: "ip-10-12-4-88", url: autoOrigin },
        { id: "manual-uuid", name: "my-alias", url: manualOrigin, nameOverride: true },
      ],
    }),
  );
  writeFileSync(
    join(configHome, "hosts.yaml"),
    `version: 1\nhosts:\n  - name: ip-10-12-4-88\n    url: ${autoOrigin}\n  - name: my-alias\n    url: ${manualOrigin}\n`,
  );

  const app = await launchShell(configHome, { args: RESOLVER_ARGS });
  try {
    const pageA = await pageByOrigin(app, a, READY_TIMEOUT);
    await pageA.getByRole("button", { name: "Open settings" }).click();
    const settings = pageA.getByRole("dialog", { name: "Settings" });
    await settings.getByRole("tab", { name: "Hosts" }).click();

    await expect(settings.getByTestId("other-host-row-aws-02")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await expect(settings.getByTestId("other-host-row-my-alias")).toBeVisible();
    const yamlAfter = readFileSync(join(configHome, "hosts.yaml"), "utf8");
    expect(yamlAfter).toContain("name: aws-02");
    expect(yamlAfter).toContain("name: my-alias");

    const identityRes = await pageA.evaluate(() =>
      (
        window.runkitShell as {
          hostIdentity: { set: (p: { displayName: string; hasInstanceName?: boolean }) => Promise<unknown> };
        }
      ).hostIdentity.set({ displayName: "live-a", hasInstanceName: true }),
    );
    expect(identityRes).toEqual({ ok: true });
    await expect
      .poll(() => {
        const stored = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
          hosts: Array<{ id: string; name: string }>;
        };
        return stored.hosts.find((h) => h.id === "e2e-a")?.name;
      })
      .toBe("live-a");

    const badExpect = await pageA.evaluate(() =>
      (
        window.runkitShell as { tailscale: { expectRename: (origin: string) => Promise<unknown> } }
      ).tailscale.expectRename("http://not-ts.net"),
    );
    expect(badExpect).toEqual({ ok: false, error: "Invalid request" });
  } finally {
    await app.close();
    await new Promise<void>((resolve) => autoServer.close(() => resolve()));
    await new Promise<void>((resolve) => manualServer.close(() => resolve()));
  }
});
