/**
 * Records Before (dim text-text-secondary transparent Back/Forward chevrons
 * drowned out by the lit Row 1 hex-mesh accent band) vs After (24x24 chrome-
 * backed left Row 1 controls with primary-ink 2.25px chevrons) on desktop and
 * mobile viewports.
 */
import { beat, expect, test } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const SHELL_SERVERS = [
  { id: "h1", name: "mac-mini", url: "https://mac-mini.ts.net", origin: "https://mac-mini.ts.net", accentColor: "#34c759", active: false, waiting: 0 },
  { id: "h2", name: "ws-01", url: "https://ws-01.ts.net", origin: "https://ws-01.ts.net", accentColor: "#e9d5ff", active: false, waiting: 0 },
  { id: "h3", name: "ws-02", url: "https://ws-02.ts.net", origin: "https://ws-02.ts.net", accentColor: "#c084fc", active: false, waiting: 0 },
  { id: "h4", name: "ws-03", url: "http://localhost", origin: "http://localhost", accentColor: "#9b5de5", active: true, waiting: 0 },
];

const sessionsPayload = JSON.stringify([
  {
    name: "hexokit",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "remote_settings",
        worktreePath: "/home/sahil/code/sahil87/hexokit",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        agentProvider: "pi",
        agentState: "idle",
        panes: [
          {
            paneId: "%1",
            paneIndex: 0,
            cwd: "/home/sahil/code/sahil87/hexokit",
            command: "pi",
            isActive: true,
            gitBranch: "main",
          },
        ],
      },
    ],
  },
]);

test("Row 1 Back and Forward arrows stay crisp over the lit host-accent strip", async ({ page }) => {
  const isDesktop = (page.viewportSize()?.width ?? 1280) >= 640;

  if (isDesktop) {
    await page.addInitScript((servers) => {
      const origin = window.location.origin;
      const list = servers.map((s) => (s.id === "h4" ? { ...s, url: origin, origin } : s));
      localStorage.setItem("hexokit-theme", "default-dark");
      localStorage.setItem("hexokit-sidebar-width", "248");
      localStorage.setItem("hexokit-sidebar-open", "true");
      (window as unknown as Record<string, unknown>).runkitShell = {
        platform: "darwin",
        version: "3.42.0",
        titlebarInsets: { left: 72, right: 0, top: 32 },
        servers: {
          list: async () => ({ ok: true, servers: list }),
          switch: async () => ({ ok: true }),
          onChange: () => () => {},
        },
        prefs: {
          get: async () => ({ ok: true, prefs: { strip: { effect: "hex", motion: "slide" } } }),
          onChange: () => () => {},
        },
      };
    }, SHELL_SERVERS);
  }

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/health*", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ hostname: "ws-03", instanceName: "ws-03", os: "linux" }),
    }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: SERVER, sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/settings", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        settings: [
          { key: "theme", value: "default-dark" },
          { key: "instance_color", value: "#9b5de5" },
        ],
      }),
    }),
  );
  await mockStateSocket(page, { sessions: sessionsPayload });

  await page.goto(`/${SERVER}/%401`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 15_000 });
  await beat(page, 900);

  if (isDesktop) {
    const back = page.getByRole("button", { name: "Go back" });
    const forward = page.getByRole("button", { name: "Go forward" });
    await expect(back).toBeVisible();
    await expect(forward).toBeVisible();
    await back.hover();
    await beat(page, 900);
    await forward.hover();
    await beat(page, 900);
  } else {
    await beat(page, 900);
  }
});
