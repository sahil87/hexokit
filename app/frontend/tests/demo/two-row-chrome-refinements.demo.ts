/**
 * Records Before (PR #1403 shipped two-row chrome) vs After (1A active host
 * square ring, 2A multi-surface tab/tile ownership split, 3A seamless Row 2
 * chrome) on desktop and mobile viewports.
 *
 * Uses mocked /ws/state + desktop-shell host list so the 6 colored host squares
 * (including adjacent purples with ws-03 active), 1-surface solo tty, and
 * 2-surface split (tty + web) replay deterministically on both builds.
 */
import { beat, expect, test } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";

const SHELL_SERVERS = [
  { id: "h1", name: "mac-mini", url: "https://mac-mini.ts.net", origin: "https://mac-mini.ts.net", accentColor: "#34c759", active: false, waiting: 0 },
  { id: "h2", name: "build-01", url: "https://build-01.ts.net", origin: "https://build-01.ts.net", accentColor: "#d4a72c", active: false, waiting: 2 },
  { id: "h3", name: "gpu-box", url: "https://gpu-box.ts.net", origin: "https://gpu-box.ts.net", accentColor: "#2d8a4e", active: false, waiting: 0 },
  { id: "h4", name: "ws-01", url: "https://ws-01.ts.net", origin: "https://ws-01.ts.net", accentColor: "#e9d5ff", active: false, waiting: 0 },
  { id: "h5", name: "ws-02", url: "https://ws-02.ts.net", origin: "https://ws-02.ts.net", accentColor: "#c084fc", active: false, waiting: 0 },
  { id: "h6", name: "ws-03", url: "http://localhost", origin: "http://localhost", accentColor: "#9b5de5", active: true, waiting: 0 },
];

function makeSessionsPayload() {
  return JSON.stringify([
    {
      name: "hexokit",
      windows: [
        {
          windowId: "@1",
          index: 0,
          name: "riff-dusky-wolf",
          worktreePath: "/home/sahil/code/sahil87/hexokit.worktrees/dusky-wolf",
          activity: "idle",
          isActiveWindow: true,
          activityTimestamp: 0,
          agentProvider: "pi",
          agentState: "idle",
          agentIdleDuration: "42s",
          webTabs: ["https://example.com"],
          webActive: 0,
          contextUsage: {
            usedTokens: 39_000,
            capacityTokens: 1_000_000,
            percent: 4,
            tps: 95,
            model: "gemini-4-neon",
            effort: "high",
            observedAt: "2026-12-15T12:00:00Z",
            agentSession: "pi:demo",
          },
          panes: [
            {
              paneId: "%1",
              paneIndex: 0,
              cwd: "/home/sahil/code/sahil87/hexokit.worktrees/dusky-wolf",
              command: "pi",
              isActive: true,
              gitBranch: "dusky-wolf",
              agentProvider: "pi",
              contextUsage: {
                usedTokens: 39_000,
                capacityTokens: 1_000_000,
                percent: 4,
                tps: 95,
                model: "gemini-4-neon",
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

test("two-row desktop chrome refinements: active host ring, multi-surface split, seamless corner", async ({ page }) => {
  const isDesktop = (page.viewportSize()?.width ?? 1280) >= 640;

  if (isDesktop) {
    await page.addInitScript((servers) => {
      const origin = window.location.origin;
      const list = servers.map((s) => (s.id === "h6" ? { ...s, url: origin, origin } : s));
      localStorage.setItem("hexokit-sidebar-width", "248");
      localStorage.setItem("hexokit-sidebar-open", "true");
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
  await page.route("**/api/windows/*/options*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await page.route("**/api/windows/*/select*", (route) =>
    route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
  );
  await mockStateSocket(page, { sessions: makeSessionsPayload() });

  await page.goto(`/${SERVER}/%401`);
  await expect(page.getByTestId("surface-tile-tty")).toBeVisible({ timeout: 15_000 });
  await beat(page, 1000);

  if (isDesktop) {
    // 1. Solo tty: inspect active host square ring + seamless corner + promoted Row 2 telemetry.
    const webBtn = page.getByRole("button", { name: "Web tile" });
    await expect(webBtn).toBeVisible();
    await beat(page, 900);

    // 2. Open second surface (Web tile) -> 2-surface split.
    await webBtn.click();
    await expect(page.getByTestId("surface-tile-web")).toBeVisible();
    await beat(page, 1400);

    // 3. Close second surface -> return to solo tty.
    await webBtn.click();
    await expect(page.getByTestId("surface-tile-web")).toBeHidden();
    await beat(page, 900);
  } else {
    // Mobile stays clean single-row chrome.
    await beat(page, 1000);
  }
});
