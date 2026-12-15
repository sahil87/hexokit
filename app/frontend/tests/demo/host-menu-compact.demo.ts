/**
 * Records Before (main) vs After (261215-jk1t) for the desktop-shell HostMenu:
 * 1. Compact menu typography & row density (`text-xs`, 28px rows vs oversized `text-sm` 36px rows)
 * 2. New `Edit Hosts` footer action routing directly to Settings → Hosts
 */
import { beat, expect, test } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const SHELL_SERVERS = [
  { id: "h1", name: "Sahils-Mac-mini.local", url: "http://127.0.0.1:6123", origin: "http://127.0.0.1:6123", accentColor: "#2d8a4e", active: false, waiting: 0 },
  { id: "h2", name: "agent1", url: "https://hexokit-agent1.ts.net", origin: "https://hexokit-agent1.ts.net", accentColor: "#d4a72c", active: false, waiting: 0 },
  { id: "h3", name: "ws-01", url: "https://ws-01.bat-ordinal.ts.net", origin: "https://ws-01.bat-ordinal.ts.net", accentColor: "#e9d5ff", active: false, waiting: 0 },
  { id: "h4", name: "ws-02", url: "https://ws-02.bat-ordinal.ts.net", origin: "https://ws-02.bat-ordinal.ts.net", accentColor: "#c084fc", active: false, waiting: 0 },
  { id: "h5", name: "ws-03", url: "http://localhost", origin: "http://localhost", accentColor: "#9b5de5", active: true, waiting: 0 },
  { id: "h6", name: "dev-ws-sahil-04", url: "https://hk-ws04.ts.net", origin: "https://hk-ws04.ts.net", accentColor: "#7c3aed", active: false, waiting: 0 },
];

function makeSessionsPayload() {
  return JSON.stringify([
    {
      name: "hexokit",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "riff-fix-mux-send",
          worktreePath: "/home/sahil/code/sahil87/hexokit",
          activity: "idle",
          isActiveWindow: true,
          activityTimestamp: 0,
          agentProvider: "pi",
          agentState: "idle",
          panes: [{ paneId: "%1", paneIndex: 0, cwd: "/home/sahil/code/sahil87/hexokit", command: "pi", isActive: true }],
        },
      ],
    },
  ]);
}

test("compact HostMenu density and Edit Hosts action", async ({ page }) => {
  const isDesktop = (page.viewportSize()?.width ?? 1280) >= 640;

  await page.addInitScript((servers) => {
    const origin = window.location.origin;
    const list = servers.map((s) => (s.id === "h5" ? { ...s, url: origin, origin } : s));
    localStorage.setItem("hexokit-sidebar-width", "248");
    localStorage.setItem("hexokit-sidebar-open", "true");
    localStorage.setItem("hexokit-strip-effect", "hex");
    (window as unknown as Record<string, unknown>).runkitShell = {
      platform: "darwin",
      version: "3.42.0",
      titlebarInsets: { left: 72, right: 0, top: 32 },
      servers: {
        list: async () => list,
        select: async () => ({ ok: true }),
        add: async () => ({ ok: true }),
        onChange: () => () => {},
      },
    };
  }, SHELL_SERVERS);

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/health*", (route) =>
    route.fulfill({ json: { hostname: "ws-03", instanceName: "ws-03", os: "linux" } }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
  );
  await page.route("**/api/settings", (route) =>
    route.fulfill({
      json: {
        settings: [
          { key: "theme", value: "default-dark" },
          { key: "instance_color", value: "#9b5de5" },
        ],
      },
    }),
  );
  await page.route("**/api/hosts", (route) =>
    route.fulfill({ json: { hosts: [{ name: "ws-03", url: "https://ws-03.bat-ordinal.ts.net", self: true }] } }),
  );
  await mockStateSocket(page, { sessions: makeSessionsPayload() });

  await page.goto(`/${SERVER}/%401`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 15_000 });
  await beat(page, 700);

  if (isDesktop) {
    // Open HostMenu from the `+` button in SidebarHead
    const hostMenuBtn = page.getByRole("button", { name: "Host menu" });
    await expect(hostMenuBtn).toBeVisible();
    await hostMenuBtn.click();
    await expect(page.getByRole("menu", { name: "Switch host" })).toBeVisible();
    await beat(page, 1400);

    // Click Edit Hosts (After only) to navigate straight into Settings → Hosts
    const editHosts = page.getByRole("menuitem", { name: "Edit Hosts" });
    if (await editHosts.count()) {
      await editHosts.click();
      await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
      await beat(page, 1200);
    }
  } else {
    await beat(page, 900);
  }
});
