/**
 * Desktop-shell e2e tests for `hosts:open-path` / `hosts:navigate` cold and
 * warm cross-host jumps, `⌘K` Paste-to-Jump inside the shell, and canonical
 * tab URL deep-link click interception.
 *
 * Shared setup:
 * - `beforeAll` creates a temporary tmux session on `TMUX_SERVER` with two
 *   windows (`alpha`, `beta`) so real `/<server>/<N>` routes resolve on the
 *   throwaway rig; `afterAll` kills the session.
 * - Each test allocates an isolated `configHome` temp directory seeded with
 *   two registered hosts (`e2e-a` at `127.0.0.1:<E2E_PORT>` and `e2e-b` at
 *   `localhost:<E2E_PORT>` with `canonicalUrl: http://peer-b.test:<E2E_PORT>`),
 *   launches the compiled Electron shell with `--host-resolver-rules` mapping
 *   `peer-b.test` to `127.0.0.1`, and stubs `shell.openExternal` in main so
 *   unregistered-origin external fallback is recorded without spawning a browser.
 */
import { test, expect, type ElectronApplication } from "@playwright/test";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  TMUX_SERVER,
  createSession,
  killSession,
  listWindows,
  newWindow,
} from "../../../frontend/tests/e2e/_tmux";
import { E2E_PORT, attachedOrigin, hostOrigins, launchShell, pageByOrigin } from "./_shell";

const READY_TIMEOUT = process.env.CI ? 20_000 : 10_000;
const TEST_SESSION = `e2e-tab-deeplink-${Date.now()}`;
const PEER_B_CANONICAL = `http://peer-b.test:${E2E_PORT}`;
const RESOLVER_ARGS = [`--host-resolver-rules=MAP peer-b.test 127.0.0.1`];

let win1Num: string;
let win2Num: string;
let app: ElectronApplication | undefined;
let configHome: string | undefined;

function seedTwoHostStore(dir: string): void {
  const { a, b } = hostOrigins();
  writeFileSync(
    join(dir, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hosts: [
        { id: "e2e-a", name: "host-a", url: a, nameOverride: true },
        {
          id: "e2e-b",
          name: "host-b",
          url: b,
          canonicalUrl: PEER_B_CANONICAL,
          nameOverride: true,
        },
      ],
    }),
  );
}

async function installOpenExternalSpy(electronApp: ElectronApplication): Promise<void> {
  await electronApp.evaluate(({ shell }) => {
    const g = globalThis as { __externalOpened?: string[] };
    g.__externalOpened = [];
    shell.openExternal = async (url: string) => {
      g.__externalOpened?.push(url);
    };
  });
}

async function readExternalOpened(electronApp: ElectronApplication): Promise<string[]> {
  return electronApp.evaluate(
    () => (globalThis as { __externalOpened?: string[] }).__externalOpened ?? [],
  );
}

test.beforeAll(() => {
  createSession(TEST_SESSION);
  newWindow(TEST_SESSION, "alpha");
  newWindow(TEST_SESSION, "beta");
  const wins = listWindows(TEST_SESSION);
  const w1 = wins.find((w) => w.name === "alpha");
  const w2 = wins.find((w) => w.name === "beta");
  if (!w1 || !w2) throw new Error("Failed to seed two tmux windows for tab-deeplink e2e");
  win1Num = w1.windowId.replace(/^@/, "");
  win2Num = w2.windowId.replace(/^@/, "");
});

test.afterAll(() => {
  killSession(TEST_SESSION);
});

test.afterEach(async () => {
  if (app) {
    await app.close();
    app = undefined;
  }
  if (configHome) {
    rmSync(configHome, { recursive: true, force: true });
    configHome = undefined;
  }
});

/**
 * Proves: `runkitShell.hosts.openPath` loads `host.url + path` on a cold
 * target view, and on a subsequent warm jump pushes `hosts:navigate` via
 * TanStack Router without reloading the target document.
 *
 * Steps:
 * 1. Seed `e2e-a` and `e2e-b`, launch the shell, and wait for `e2e-a` to mount.
 * 2. Invoke `runkitShell.hosts.openPath("e2e-b", "/<server>/<win2>")` (cold view), wait for `e2e-b` page at `/<server>/<win2>`, and plant `window.__warmToken = "alive"`.
 * 3. Switch back to `e2e-a` via `runkitShell.hosts.switch("e2e-a")`.
 * 4. Invoke `runkitShell.hosts.openPath("e2e-b", "/<server>/<win1>")` (warm view), wait for `e2e-b` to attach at `/<server>/<win1>`, and assert `window.__warmToken === "alive"`.
 */
test("hosts:open-path loads cold host views directly and navigates warm host views without reload", async () => {
  const { a, b } = hostOrigins();
  configHome = mkdtempSync(join(tmpdir(), "rk-desktop-deeplink-"));
  seedTwoHostStore(configHome);
  app = await launchShell(configHome, { args: RESOLVER_ARGS });

  const pageA = await pageByOrigin(app, a, READY_TIMEOUT);
  await expect(pageA.getByTestId("shell-titlebar-strip")).toBeVisible({ timeout: READY_TIMEOUT });

  const coldPath = `/${TMUX_SERVER}/${win2Num}`;
  const coldRes = await pageA.evaluate(
    ([hostId, path]) =>
      (
        window as unknown as {
          runkitShell: { hosts: { openPath: (id: string, p: string) => Promise<unknown> } };
        }
      ).runkitShell.hosts.openPath(hostId, path),
    ["e2e-b", coldPath],
  );
  expect(coldRes).toEqual({ ok: true });

  const pageB = await pageByOrigin(app, b, READY_TIMEOUT);
  await expect(pageB).toHaveURL(new RegExp(`/${TMUX_SERVER}/${win2Num}$`), {
    timeout: READY_TIMEOUT,
  });
  await expect(pageB.getByTestId("shell-titlebar-strip")).toBeVisible({ timeout: READY_TIMEOUT });
  await expect.poll(() => attachedOrigin(app!)).toBe(b);
  await pageB.evaluate(() => {
    (window as unknown as { __warmToken?: string }).__warmToken = "alive";
  });

  await pageB.evaluate(() =>
    (
      window as unknown as { runkitShell: { hosts: { switch: (id: string) => Promise<unknown> } } }
    ).runkitShell.hosts.switch("e2e-a"),
  );
  await expect.poll(() => attachedOrigin(app!)).toBe(a);

  const warmPath = `/${TMUX_SERVER}/${win1Num}`;
  const warmRes = await pageA.evaluate(
    ([hostId, path]) =>
      (
        window as unknown as {
          runkitShell: { hosts: { openPath: (id: string, p: string) => Promise<unknown> } };
        }
      ).runkitShell.hosts.openPath(hostId, path),
    ["e2e-b", warmPath],
  );
  expect(warmRes).toEqual({ ok: true });

  await expect.poll(() => attachedOrigin(app!)).toBe(b);
  await expect(pageB).toHaveURL(new RegExp(`/${TMUX_SERVER}/${win1Num}$`), {
    timeout: READY_TIMEOUT,
  });
  expect(await pageB.evaluate(() => (window as unknown as { __warmToken?: string }).__warmToken)).toBe(
    "alive",
  );
});

/**
 * Proves: clicking or opening a registered host's canonical tab URL in a host
 * view routes internally via `openHostPath` without calling `shell.openExternal`,
 * whereas an unregistered origin falls through to `shell.openExternal`.
 *
 * Steps:
 * 1. Launch shell with `e2e-a` and `e2e-b` (`canonicalUrl: http://peer-b.test:<port>`) and spy on `shell.openExternal`.
 * 2. From `e2e-a`, trigger `window.open("http://peer-b.test:<port>/<server>/<win2>#%1")` and assert `e2e-b` attaches at `/<server>/<win2>` with zero `openExternal` calls.
 * 3. From `e2e-b`, trigger `window.open("https://unregistered.example/hexokit/99")` and assert `openExternal` receives that URL while `e2e-b` remains attached.
 * 4. Open `⌘K` on `e2e-b`, paste `host-a/<server>/@<win1>`, press Enter, and assert `e2e-a` re-attaches at `/<server>/<win1>`.
 */
test("canonical tab URL clicks route in-shell for registered hosts, open externally for unregistered origins, and Paste-to-Jump switches host", async () => {
  const { a, b } = hostOrigins();
  configHome = mkdtempSync(join(tmpdir(), "rk-desktop-deeplink-"));
  seedTwoHostStore(configHome);
  app = await launchShell(configHome, { args: RESOLVER_ARGS });
  await installOpenExternalSpy(app);

  const pageA = await pageByOrigin(app, a, READY_TIMEOUT);
  await pageA.goto(`${a}/${TMUX_SERVER}/${win1Num}`);
  await expect(pageA.getByRole("group", { name: "Tab: alpha" })).toBeVisible({
    timeout: READY_TIMEOUT,
  });

  await pageA.evaluate(
    (url) => {
      window.open(url, "_blank");
    },
    `${PEER_B_CANONICAL}/${TMUX_SERVER}/${win2Num}#%1`,
  );

  const pageB = await pageByOrigin(app, b, READY_TIMEOUT);
  await expect.poll(() => attachedOrigin(app!)).toBe(b);
  await expect(pageB).toHaveURL(new RegExp(`/${TMUX_SERVER}/${win2Num}$`), {
    timeout: READY_TIMEOUT,
  });
  await expect(pageB.getByRole("group", { name: "Tab: beta" })).toBeVisible({
    timeout: READY_TIMEOUT,
  });
  expect(await readExternalOpened(app)).toEqual([]);

  await pageB.evaluate(() => {
    window.open("https://unregistered.example/hexokit/99", "_blank");
  });
  await expect
    .poll(() => readExternalOpened(app!))
    .toEqual(["https://unregistered.example/hexokit/99"]);
  expect(await attachedOrigin(app)).toBe(b);

  const input = pageB.getByPlaceholder(/^Type a command/);
  await expect(async () => {
    await pageB.evaluate(() => document.dispatchEvent(new CustomEvent("palette:open")));
    await expect(input).toBeVisible({ timeout: 1_000 });
  }).toPass({ timeout: READY_TIMEOUT });
  await input.fill(`host-a/${TMUX_SERVER}/@${win1Num}`);
  const firstOption = pageB.getByRole("listbox", { name: "Commands" }).getByRole("option").first();
  await expect(firstOption).toContainText(`Jump to host-a › ${TMUX_SERVER} › @${win1Num}`, {
    timeout: READY_TIMEOUT,
  });
  await input.press("Enter");

  await expect.poll(() => attachedOrigin(app!)).toBe(a);
  await expect(pageA).toHaveURL(new RegExp(`/${TMUX_SERVER}/${win1Num}$`), {
    timeout: READY_TIMEOUT,
  });
});
