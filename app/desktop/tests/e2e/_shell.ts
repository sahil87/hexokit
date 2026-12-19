/**
 * Desktop-lane fixture module: launches the Electron shell per test against
 * this worktree's derived e2e rig, with state isolation through a per-test
 * userData directory and no test seam in the app.
 *
 * Constraints the code cannot show:
 *
 * - Linux honors XDG_CONFIG_HOME for appData; macOS does not, so the launcher
 *   passes `--user-data-dir=<configHome>` explicitly. That switch sets
 *   `app.getPath("userData")` to `<configHome>` itself on EVERY platform (it
 *   overrides the `<appData>/hexokit-desktop/` derivation). Seeding a two-host `hosts.json`
 *   there gives a real host switch against ONE rig (two origins: `localhost`
 *   and `127.0.0.1` on the same port) and keeps the developer's real userData
 *   — and the single-instance lock a running installed shell holds — untouched.
 *   `RK_DESKTOP_URL` is never set: its sentinel host is single-host and
 *   cannot exercise a switch.
 * - `--no-sandbox` is required on userns-restricted runners (CI's
 *   ubuntu-latest, xvfb boxes); it is confined to this launcher and never
 *   reaches scripts/dev-desktop.sh or packaging.
 * - Registry claims (z-order, visibility, bounds) are read from Electron's
 *   own objects (`win.contentView.children`, `View.getVisible()`,
 *   `View.getBounds()`, `webContents.getURL()`) through
 *   `electronApp.evaluate` — `src/main.ts` exports nothing for tests; a hook
 *   would test the hook.
 * - Guest classification: the seeded e2e-a host IS the lane's local daemon
 *   (`rk url` under the harness env — `RK_PORT` set, `RK_HOST` unset —
 *   resolves `http://127.0.0.1:<E2E_PORT>`, e2e-a's origin), so its web mode
 *   is `direct` and its guests load the stub's LITERAL URL
 *   (`http://127.0.0.1:<stubPort>/`) straight from the guest session — no
 *   `/proxy/<port>/` hop. A guest is therefore identified by its literal
 *   loopback URL; host views are identified by origin (e2e-b stays
 *   `localhost`-named, so the two origins remain distinct).
 * - `launchShell`'s optional `appDir` override launches ANOTHER checkout's
 *   compiled shell with THAT tree's own Electron binary (the shell demo
 *   lane's --before pass, where the old build is part of "before"). It never
 *   alters the default path: no override means this tree, byte-identical
 *   behavior for the e2e lane.
 * - `unresolvableHostRig` simulates a public front end the SHELL resolves but
 *   the rk SERVER cannot (a Tailscale Service name, split-horizon DNS): a
 *   `.test` name mapped to loopback in both of the shell's resolvers —
 *   Chromium's `--host-resolver-rules` (renderer, `net.fetch` probe) and the
 *   `_host-map.cjs` preload (the main process's Node tunnel client, which
 *   Chromium's rules never reach). The Go server dials from the rig host,
 *   where the name does not exist — exactly a remote host's failure shape.
 */
import { _electron, type ElectronApplication, type Page } from "@playwright/test";
import { execFileSync } from "node:child_process";
import http from "node:http";
import { mkdirSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { harnessPort } from "../../../frontend/tests/e2e/_harness";

/** The rig's Vite port, set only by the harness (scripts/test-e2e.sh). Never
 *  reads the ambient RK_PORT: direnv exports it into every shell, so a bare
 *  `playwright test` resolves the policy's fail-closed sentinel instead (the
 *  frontend config's convention — see the frontend's _harness.ts). The
 *  desktop lane is single-rig (workers: 1, no per-worker rewrite), so a
 *  module-level capture here is safe. */
export const E2E_PORT = harnessPort();

const DESKTOP_DIR = join(__dirname, "..", "..");

/** The two host origins the seeded hosts.json registers — same rig, two
 *  origins, so `servers:switch` is a real host switch. e2e-a carries the
 *  127.0.0.1 form deliberately: `rk url` under the harness env (`RK_PORT`
 *  set, `RK_HOST` unset) prints `http://127.0.0.1:<E2E_PORT>`, so e2e-a is
 *  the host the shell's local-daemon detection (`localDaemonOrigin`)
 *  resolves as THIS machine's daemon — web mode `direct`, literal-URL
 *  guests. */
export function hostOrigins(): { a: string; b: string } {
  return {
    a: `http://127.0.0.1:${E2E_PORT}`,
    b: `http://localhost:${E2E_PORT}`,
  };
}

/** The isolated launch's userData directory — where hosts.json lives.
 *  `--user-data-dir` makes it `configHome` itself on every platform. */
export function userDataDir(configHome: string): string {
  return configHome;
}

/** Seed the isolated userData store with the two-host list (activeId e2e-a).
 *  With no windows.json beside it, the shell's cold start opens exactly one
 *  window on e2e-a. An extra host may carry a cached `accentColor`, so its
 *  square paints without the host ever being opened. */
export function seedHosts(
  configHome: string,
  extraHosts: { id: string; name: string; url: string; accentColor?: string }[] = [],
): void {
  const origins = hostOrigins();
  const dir = userDataDir(configHome);
  mkdirSync(dir, { recursive: true });
  writeFileSync(
    join(dir, "hosts.json"),
    JSON.stringify({
      version: 1,
      activeId: "e2e-a",
      hosts: [
        { id: "e2e-a", name: "e2e A", url: origins.a, nameOverride: true },
        { id: "e2e-b", name: "e2e B", url: origins.b, nameOverride: true },
        ...extraHosts,
      ],
    }),
  );
}

/** Extra launch inputs a rig adds on top of the default shell launch. */
export interface LaunchExtras {
  /** Extra Electron/Chromium switches, appended after the defaults. */
  args?: string[];
  /** Extra main-process `-r` preloads, prepended before the app entry. */
  preloads?: string[];
  /** Extra environment for the shell process. */
  env?: Record<string, string>;
}

/** The unresolvable-origin rig: a host whose origin the shell resolves but
 *  the rk server cannot. `host` is the seedable host entry (id `e2e-unres`),
 *  `launch` the extras to hand `launchShell`. The origin serves the rig's
 *  own Vite port, so the host page is the real SPA. */
export const UNRESOLVABLE_HOST_NAME = "rk-demo.test";

export function unresolvableHostRig(): {
  host: { id: string; name: string; url: string };
  launch: LaunchExtras;
} {
  return {
    host: {
      id: "e2e-unres",
      name: "e2e Unresolvable",
      url: `http://${UNRESOLVABLE_HOST_NAME}:${E2E_PORT}`,
    },
    launch: {
      args: [`--host-resolver-rules=MAP ${UNRESOLVABLE_HOST_NAME} 127.0.0.1`],
      preloads: [join(__dirname, "_host-map.cjs")],
      env: { RK_E2E_HOST_MAP: `${UNRESOLVABLE_HOST_NAME}=127.0.0.1` },
    },
  };
}

/** Launch the compiled shell (package.json main = dist/main.js) with the
 *  per-test isolated config home. `opts.appDir` redirects the launch at
 *  another checkout's compiled shell, run with that checkout's OWN Electron
 *  binary (resolved through its installed `electron` package, whose main
 *  export is the executable path) — the shell demo lane's --before pass.
 *  With no override, this tree's launch is byte-identical to before.
 *
 *  Constraint: Playwright injects its electron loader require-hook
 *  (`-r …/playwright-core/lib/server/electron/loader.js`, which bridges
 *  `app.whenReady()` for the node-side handle) only when IT resolves the
 *  executable — an explicit `executablePath` skips the injection and the
 *  launch then waits forever, so the override prepends the hook itself. The
 *  loader comes from THIS tree's playwright-core (the driving copy). */
export function launchShell(
  configHome: string,
  opts: { appDir?: string } & LaunchExtras = {},
): Promise<ElectronApplication> {
  const preloads = (opts.preloads ?? []).flatMap((file) => ["-r", file]);
  const userData = `--user-data-dir=${configHome}`;
  const env = { ...process.env, RK_CONFIG_DIR: configHome, ...opts.env, XDG_CONFIG_HOME: configHome };
  if (!opts.appDir) {
    return _electron.launch({
      args: [...preloads, ".", "--no-sandbox", userData, ...(opts.args ?? [])],
      cwd: DESKTOP_DIR,
      env,
    });
  }
  const requireFromAppDir = createRequire(join(opts.appDir, "package.json"));
  // playwright-core is not directly resolvable from app/desktop under pnpm's
  // strict layout; resolve it through @playwright/test's real path.
  const requireFromPwTest = createRequire(
    createRequire(join(DESKTOP_DIR, "package.json")).resolve("@playwright/test/package.json"),
  );
  const loader = join(
    dirname(requireFromPwTest.resolve("playwright-core/package.json")),
    "lib",
    "server",
    "electron",
    "loader.js",
  );
  return _electron.launch({
    args: ["-r", loader, ...preloads, ".", "--no-sandbox", userData, ...(opts.args ?? [])],
    cwd: opts.appDir,
    executablePath: requireFromAppDir("electron"),
    env,
  });
}

/** Find a surfaced Page by URL predicate: existing windows first, then wait
 *  for new window events until the deadline. Throws on exhaustion — the
 *  caller's assertion message names what was being awaited. */
export async function findPage(
  app: ElectronApplication,
  match: (url: string) => boolean,
  timeoutMs: number,
): Promise<Page> {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    for (const page of app.windows()) {
      if (match(page.url())) return page;
    }
    const remaining = deadline - Date.now();
    if (remaining <= 0) {
      throw new Error(`no Playwright page matched within ${timeoutMs}ms`);
    }
    await app.waitForEvent("window", { timeout: remaining }).catch(() => null);
  }
}

/** The host view's Page by origin (e2e-a `127.0.0.1`, e2e-b `localhost`). */
export function pageByOrigin(
  app: ElectronApplication,
  origin: string,
  timeoutMs: number,
): Promise<Page> {
  return findPage(app, (url) => url.startsWith(`${origin}/`), timeoutMs);
}

export type ViewZoomItem = "Zoom In" | "Zoom Out" | "Actual Size";

export function clickViewZoom(app: ElectronApplication, item: ViewZoomItem): Promise<void> {
  return app.evaluate(({ Menu }, label) => {
    const zoom = Menu.getApplicationMenu()?.items
      .find((entry) => entry.label === "View")?.submenu?.items
      .find((entry) => entry.label === label);
    if (!zoom) throw new Error(`missing View menu item: ${label}`);
    zoom.click();
  }, item);
}

export function viewZoomLevel(app: ElectronApplication, page: Page): Promise<number | undefined> {
  return app.evaluate(({ webContents }, url) =>
    webContents.getAllWebContents().find((contents) => contents.getURL() === url)?.getZoomLevel(),
  page.url());
}

/** One contentView child, read through Electron's own objects. `id`/`url`
 *  are null/"" for a child with no webContents (a plain View). */
export interface ViewNode {
  id: number | null;
  url: string;
  visible: boolean;
  bounds: { x: number; y: number; width: number; height: number };
}

/** The first window's contentView children, bottom → top (array index IS
 *  z-order). */
export function viewTree(app: ElectronApplication): Promise<ViewNode[]> {
  return app.evaluate(({ BrowserWindow }) => {
    const win = BrowserWindow.getAllWindows()[0];
    if (!win) return [];
    return win.contentView.children.map((view) => {
      const wc = "webContents" in view ? (view as Electron.WebContentsView).webContents : null;
      return {
        id: wc ? wc.id : null,
        url: wc ? wc.getURL() : "",
        visible: view.getVisible(),
        bounds: view.getBounds(),
      };
    });
  });
}

/** The lane's guest content: a `node:http` stub on an ephemeral loopback
 *  port serving a titled page. A real listener is required — guest requests
 *  originate in the shell's per-host `persist:rk-web:<hostId>` partition,
 *  never the host page, so a `page.route` stub cannot serve them. */
export interface GuestStub {
  server: http.Server;
  port: number;
  /** Absolute stamped form: `http://127.0.0.1:<port>/`. */
  origin: string;
  /** The LITERAL URL a `direct`-mode guest loads: the stamped absolute
   *  loopback slot passes `toNativeSrc` through unchanged (no `/proxy/<port>/`
   *  hop), so the guest URL is the stub origin verbatim. */
  literalUrl: string;
}

export const GUEST_TITLE = "rk e2e guest";

export function startGuestStub(serve?: http.RequestListener): Promise<GuestStub> {
  const server = http.createServer(serve ?? ((_req, res) => {
    res.setHeader("Content-Type", "text/html");
    res.end(
      `<!doctype html><html><head><title>${GUEST_TITLE}</title></head><body><p>guest</p></body></html>`,
    );
  }));
  return new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const addr = server.address();
      if (addr === null || typeof addr === "string") {
        server.close();
        reject(new Error("guest stub bind returned no port"));
        return;
      }
      resolve({
        server,
        port: addr.port,
        origin: `http://127.0.0.1:${addr.port}`,
        literalUrl: `http://127.0.0.1:${addr.port}/`,
      });
    });
  });
}

/** Press a chord as a REAL X key event on the rig's display (`DISPLAY`).
 *  Constraint the code cannot show: Playwright's `keyboard.press` dispatches
 *  over CDP directly into the renderer, which never reaches Electron's native
 *  menu accelerators — a menu-accelerator chord can only be proven by an event
 *  entering at the X server. `_xkey.py` drives XTest through libX11/libXtst
 *  (ctypes), so the rig needs no xdotool. `key` and `modifiers` are X keysym
 *  names (`Next`, `Alt_L`); modifiers press first, release last. */
export function pressXChord(key: string, ...modifiers: string[]): void {
  execFileSync("python3", ["-I", join(__dirname, "_xkey.py"), key, ...modifiers], {
    timeout: XCHORD_TIMEOUT_MS,
  });
}

/** Budget for one injected chord — a hung X connection must fail the test, not stall the lane. */
const XCHORD_TIMEOUT_MS = 5_000;

/** The origin of the host view ATTACHED to the first window — the topmost
 *  visible http(s) view. Warm host views outlive a switch (hidden, still
 *  loaded) and each marks only its OWN host current, so a view's page state
 *  cannot say where the window went; the attached view's visibility can. */
export async function attachedOrigin(app: ElectronApplication): Promise<string | null> {
  const tree = await viewTree(app);
  const attached = [...tree].reverse().find((v) => v.visible && /^https?:/.test(v.url));
  return attached ? new URL(attached.url).origin : null;
}
