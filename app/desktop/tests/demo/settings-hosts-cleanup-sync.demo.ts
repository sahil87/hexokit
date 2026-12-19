/**
 * Shell demo: Desktop Shell remote display-name sync (`hosts:check` stale
 * `ip-10-12-4-88 → aws-02` refresh + `nameOverride` preservation + live
 * `hostIdentity.set`) and cleaned Settings → Hosts layout.
 *
 * Runs only under `just demo settings-hosts-cleanup-sync` on Linux/Xvfb.
 *
 * Shared setup: uses `_demo.ts`'s `{ app, configHome, hostPage }` fixture with
 * `--host-resolver-rules` mapping `peer-a.test` and `peer-b.test` to
 * `127.0.0.1`, starts two ephemeral `/api/health` servers (`aws-02` and
 * `aws-03`), and seeds `hosts.json` + `hosts.yaml` before opening Settings → Hosts.
 */
import { createServer, type Server as HttpServer } from "node:http";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { hostOrigins } from "../e2e/_shell";
import { beat, expect, pace, READY_TIMEOUT, test } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";

let autoServer: HttpServer | undefined;
let manualServer: HttpServer | undefined;
let autoOrigin = "";
let manualOrigin = "";

test.use({
  launchExtras: {
    args: ["--host-resolver-rules=MAP peer-a.test 127.0.0.1,MAP peer-b.test 127.0.0.1"],
  },
});

test.beforeAll(async () => {
  autoServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ status: "ok", hostname: "aws-02", version: "3.26.0", os: "linux" }));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => autoServer!.listen(0, "127.0.0.1", () => resolve()));
  const autoAddr = autoServer.address();
  if (!autoAddr || typeof autoAddr === "string") throw new Error("Failed to bind autoServer");
  autoOrigin = `http://peer-a.test:${autoAddr.port}`;

  manualServer = createServer((req, res) => {
    if (req.url === "/api/health") {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ status: "ok", hostname: "aws-03", version: "3.26.0", os: "linux" }));
      return;
    }
    res.writeHead(404);
    res.end();
  });
  await new Promise<void>((resolve) => manualServer!.listen(0, "127.0.0.1", () => resolve()));
  const manualAddr = manualServer.address();
  if (!manualAddr || typeof manualAddr === "string") throw new Error("Failed to bind manualServer");
  manualOrigin = `http://peer-b.test:${manualAddr.port}`;
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => (autoServer ? autoServer.close(() => resolve()) : resolve()));
  await new Promise<void>((resolve) => (manualServer ? manualServer.close(() => resolve()) : resolve()));
});

/**
 * Proves: Desktop Shell refreshes stale OS-derived names (`ip-10-12-4-88` →
 * `aws-02`) on `hosts:check` while keeping `nameOverride: true` aliases pinned,
 * and live-syncs `hostIdentity.set` updates to `hosts.json` + the strip.
 *
 * Steps:
 * 1. Seed `hosts.json` + `hosts.yaml` with `e2e A`, `ip-10-12-4-88`, and `my-alias` (`nameOverride: true`) and trigger window focus reconciliation.
 * 2. Open Settings → Hosts and run `Check reachability`; dwell as `ip-10-12-4-88` auto-heals to `aws-02` while `my-alias` remains pinned.
 * 3. Invoke `runkitShell.hostIdentity.set` with `live-a` on the PR build and verify `hosts.json` updates live.
 */
test("Desktop Shell remote name sync and nameOverride preservation", async ({
  app,
  configHome,
  hostPage: page,
}) => {
  const { a, b } = hostOrigins();
  writeFileSync(
    join(configHome, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hostsYamlSeeded: true,
      hosts: [
        { id: "e2e-a", name: "e2e A", url: a, nameOverride: true },
        { id: "e2e-b", name: "e2e B", url: b, nameOverride: true },
        { id: "auto-uuid", name: "ip-10-12-4-88", url: autoOrigin },
        { id: "manual-uuid", name: "my-alias", url: manualOrigin, nameOverride: true },
      ],
    }),
  );
  writeFileSync(
    join(configHome, "hosts.yaml"),
    `version: 1\nhosts:\n  - name: ip-10-12-4-88\n    url: ${autoOrigin}\n  - name: my-alias\n    url: ${manualOrigin}\n`,
  );
  await app.evaluate(({ BrowserWindow }) => {
    BrowserWindow.getAllWindows()[0]?.emit("focus");
  });

  await page.getByRole("button", { name: "Open settings" }).click();
  await pace(page);
  const settings = page.getByRole("dialog", { name: "Settings" });
  const tabName = BEFORE ? "Remote" : "Hosts";
  await settings.getByRole("tab", { name: tabName }).click();
  await beat(page, 1_200);

  if (BEFORE) {
    await beat(page, 1_500);
    return;
  }

  await expect(settings.getByTestId("other-host-row-aws-02")).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(settings.getByTestId("other-host-row-my-alias")).toBeVisible();
  await beat(page, 1_200);

  await page.evaluate(() =>
    (
      window.runkitShell as {
        hostIdentity?: { set: (p: { displayName: string; hasInstanceName?: boolean }) => Promise<unknown> };
      }
    ).hostIdentity?.set({ displayName: "live-a", hasInstanceName: true }),
  );
  await expect
    .poll(() => {
      const stored = JSON.parse(readFileSync(join(configHome, "hosts.json"), "utf8")) as {
        hosts: Array<{ id: string; name: string }>;
      };
      return stored.hosts.find((h) => h.id === "e2e-a")?.name;
    })
    .toBe("live-a");
  await beat(page, 1_500);
});
