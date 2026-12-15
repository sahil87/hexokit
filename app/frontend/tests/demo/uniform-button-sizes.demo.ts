/**
 * Records Before (main) vs After (261215-yofq) for uniform button heights:
 * 1. Row 1 right cluster with live UpdateChip (28px outlier vs uniform 24px)
 *    and Row 2 PaneSegment (28px outlier vs uniform 24px matching CopyLink/PopOut/▾)
 * 2. Settings → Appearance (Theme mode, Status badge, Zoom steppers + Reset:
 *    24/26/30px mixed vs uniform 28px)
 * 3. Settings → Hosts (`variant: "chip"` 33px cramped px-1 buttons vs uniform 28px)
 */
import { beat, expect, test } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const SHELL_SERVERS = [
  { id: "h1", name: "mac-mini", url: "https://mac-mini.ts.net", origin: "https://mac-mini.ts.net", accentColor: "#34c759", active: false, waiting: 0 },
  { id: "h2", name: "ws-03", url: "http://localhost", origin: "http://localhost", accentColor: "#9b5de5", active: true, waiting: 0 },
];

function makeSessionsPayload() {
  return JSON.stringify([
    {
      name: "hexokit",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "gilded-anole",
          worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/gilded-anole",
          activity: "idle",
          isActiveWindow: true,
          activityTimestamp: 0,
          agentProvider: "pi",
          agentState: "idle",
          agentIdleDuration: "18s",
          webTabs: ["https://example.com"],
          webActive: 0,
          contextUsage: {
            usedTokens: 320_000,
            capacityTokens: 1_000_000,
            percent: 32,
            tps: 34,
            model: "claude-opus-4-7",
            effort: "high",
            observedAt: "2026-12-15T12:00:00Z",
            agentSession: "pi:demo",
          },
          panes: [
            {
              paneId: "%8",
              paneIndex: 0,
              cwd: "/home/sahil/code/sahil87/hexokit.worktrees/gilded-anole",
              command: "pi",
              isActive: true,
              gitBranch: "gilded-anole",
              agentProvider: "pi",
              contextUsage: {
                usedTokens: 320_000,
                capacityTokens: 1_000_000,
                percent: 32,
                tps: 34,
                model: "claude-opus-4-7",
                effort: "high",
                observedAt: "2026-12-15T12:00:00Z",
                agentSession: "pi:demo",
              },
            },
          ],
        },
      ],
    },
  ]);
}

test("uniform button heights across Row 1, Row 2, and Settings", async ({ page }) => {
  const isDesktop = (page.viewportSize()?.width ?? 1280) >= 640;

  if (isDesktop) {
    await page.addInitScript((servers) => {
      const origin = window.location.origin;
      const list = servers.map((s) => (s.id === "h2" ? { ...s, url: origin, origin } : s));
      localStorage.setItem("hexokit-sidebar-width", "236");
      localStorage.setItem("hexokit-sidebar-open", "true");
      localStorage.setItem("hexokit-strip-effect", "hex");
      (window as unknown as Record<string, unknown>).runkitShell = {
        platform: "darwin",
        version: "3.42.0",
        titlebarInsets: { left: 72, right: 0, top: 32 },
        servers: {
          list: async () => list,
          select: async () => ({ ok: true }),
          onChange: () => () => {},
        },
      };
    }, SHELL_SERVERS);
  }

  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/health*", (route) =>
    route.fulfill({ json: { hostname: "ws-03", instanceName: "ws-03", os: "linux" } }),
  );
  await page.route("**/api/servers", (route) =>
    route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
  );
  await page.route("**/api/open-apps", (route) =>
    route.fulfill({ json: [{ id: "code", label: "VS Code", default: true }] }),
  );
  await page.route("**/api/hosts", (route) =>
    route.fulfill({
      json: {
        hosts: [
          { name: "ws-03", url: "https://ws-03.ts.net", self: true },
          { name: "mac-mini", url: "https://mac-mini.ts.net" },
        ],
      },
    }),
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
  await page.route("**/api/windows/*/options*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await mockStateSocket(page, {
    sessions: makeSessionsPayload(),
    version: { version: "3.41.4", boot: "demo", brew: true },
    updateAvailable: {
      tools: [{ tool: "run-kit", current: "3.41.4", latest: "3.42.0" }],
      key: "run-kit:3.42.0",
      current: "3.41.4",
      latest: "3.42.0",
    },
  });

  await page.goto(`/${SERVER}/%401`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 15_000 });
  // 1. Hold on Row 1 (UpdateChip + controls) and Row 2 (PaneSegment + verbs)
  await beat(page, 1400);

  // 2. Open Settings -> Appearance (Theme mode, Status badge, Zoom steppers + Reset)
  const settingsBtn = page.getByRole("button", { name: "Open settings" });
  if (await settingsBtn.count()) {
    await settingsBtn.click();
  } else {
    await page.getByRole("button", { name: "More controls" }).click();
    await page.getByRole("menuitem", { name: "Settings" }).click();
  }
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("tab", { name: "Appearance" }).click();
  await beat(page, 1200);

  // 3. Settings -> Hosts (Switch to Host, Edit, Edit URL, + Add host)
  await dialog.getByRole("tab", { name: "Hosts" }).click();
  await beat(page, 1200);

  // 4. Settings -> General (Notifications buttons + inputs)
  await dialog.getByRole("tab", { name: "General" }).click();
  await beat(page, 1000);
});
