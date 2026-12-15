/**
 * Records Before (main) vs After (261215-xyz9) across all four chrome polish
 * fixes on desktop and mobile viewports:
 * 1. StatusBar expand/collapse (`›`/`‹`) — 6px jump vs pixel-locked left rail (1A)
 * 2. Row 1 Refresh button immediately left of `⋮` (2B)
 * 3. Row 1 host nameplate over `hex` strip — 2-line cramp vs 24px frosted pill + HostDetails metadata (3A)
 * 4. Slimmed Row 1 `⋮` + shared TTY `▾` menu & identical right cluster on Solo Row 2 and Split TTY tile header (4A)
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
          agentIdleDuration: "42s",
          webTabs: ["https://example.com"],
          webActive: 0,
          contextUsage: {
            usedTokens: 240_000,
            capacityTokens: 1_000_000,
            percent: 24,
            tps: 61,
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
                usedTokens: 240_000,
                capacityTokens: 1_000_000,
                percent: 24,
                tps: 61,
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

test("chrome polish: StatusBar rail lock, Row 1 Refresh & host pill, slim ⋮ and shared TTY ▾", async ({ page }) => {
  const isDesktop = (page.viewportSize()?.width ?? 1280) >= 640;

  if (isDesktop) {
    await page.addInitScript((servers) => {
      const origin = window.location.origin;
      const list = servers.map((s) => (s.id === "h2" ? { ...s, url: origin, origin } : s));
      localStorage.setItem("hexokit-sidebar-width", "236");
      localStorage.setItem("hexokit-sidebar-open", "true");
      localStorage.setItem("hexokit-status-bar-expanded", "false");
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
  await beat(page, 900);

  if (isDesktop) {
    // 1. Toggle StatusBar expand/collapse to highlight zero rail shift.
    await page.getByRole("button", { name: "Expand status bar" }).click();
    await expect(page.getByTestId("status-bar")).toBeVisible();
    await beat(page, 850);
    await page.getByRole("button", { name: "Collapse status bar" }).click();
    await beat(page, 700);

    // 2. Open HostDetails popover from the Row 1 host nameplate pill.
    await page.getByRole("button", { name: /Host details/ }).click();
    await beat(page, 950);
    await page.keyboard.press("Escape");
    await beat(page, 400);

    // 3. Open Row 1 `⋮` More controls to compare menu density.
    await page.getByRole("button", { name: "More controls" }).click();
    await beat(page, 1100);
    await page.keyboard.press("Escape");
    await beat(page, 400);

    // 4. Open solo TTY `▾` menu (After only).
    const soloTtyMore = page.getByRole("button", { name: "More terminal actions" });
    if (await soloTtyMore.count()) {
      await soloTtyMore.click();
      await beat(page, 1000);
      await page.keyboard.press("Escape");
      await beat(page, 400);
    }

    // 5. Open Web tile to show Split TTY tile header right-cluster parity + `▾` at end.
    await page.getByRole("button", { name: "Web tile" }).click();
    await expect(page.getByTestId("surface-tile-web")).toBeVisible();
    await beat(page, 900);
    const splitTtyMore = page.getByTestId("surface-tile-tty").getByRole("button", { name: "More terminal actions" });
    if (await splitTtyMore.count()) {
      await splitTtyMore.click();
      await beat(page, 1000);
      await page.keyboard.press("Escape");
    }
    await beat(page, 700);
  } else {
    // Mobile: confirm overflow menu preserves fallback rows cleanly.
    await page.getByRole("button", { name: "More controls" }).click();
    await beat(page, 1100);
    await page.keyboard.press("Escape");
    await beat(page, 600);
  }
});
