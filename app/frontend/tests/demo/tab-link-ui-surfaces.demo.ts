/**
 * Demo: Canonical tab link surfacing across Status Bar, Sidebar PANE panel,
 * Split-view tile headers, Compose Strip `@tab` / `Insert tab link` picker,
 * Multi-select Copy links, and Workspace Overview preview tiles (desktop + mobile).
 *
 * Runs only under `just demo tab-link-ui-surfaces [--before]` on the throwaway rig.
 */
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const SERVER = "default";
const BEFORE = process.env.DEMO_VARIANT === "before";
const CANONICAL_SELF = "https://hk-loom1.tail1234.ts.net";

const sessionsPayload = JSON.stringify([
  {
    name: "dev",
    windows: [
      {
        windowId: "@1",
        index: 0,
        name: "alpha-tab",
        worktreePath: "/tmp/wt-alpha",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
        layout: "h(tty,@2/tty)",
        panes: [{ paneId: "%7", paneIndex: 0, cwd: "/tmp/wt-alpha", command: "zsh", isActive: true }],
      },
      {
        windowId: "@2",
        index: 1,
        name: "beta-tab",
        worktreePath: "/tmp/wt-beta",
        activity: "idle",
        isActiveWindow: false,
        activityTimestamp: 0,
        panes: [{ paneId: "%8", paneIndex: 0, cwd: "/tmp/wt-beta", command: "zsh", isActive: true }],
      },
    ],
  },
]);

test.describe("tab-link-ui-surfaces web demo", () => {
  test("PANE panel link row, Status Bar chip, split tile copy, and Compose @tab picker", async ({
    page,
    context,
  }, info) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.addInitScript(() => {
      localStorage.setItem("hexokit-compose-strip", "true");
    });
    await page.routeWebSocket(/\/ws\/terminals/, () => {});
    await page.route("**/api/windows/*/select*", (route) =>
      route.fulfill({ status: 200, contentType: "application/json", body: '{"ok":true}' }),
    );
    await page.route("**/api/boards", (route) => route.fulfill({ json: [] }));
    await page.route("**/api/servers", (route) =>
      route.fulfill({ json: [{ name: SERVER, sessionCount: 1 }] }),
    );
    await page.route("**/api/health", (route) =>
      route.fulfill({
        json: {
          status: "ok",
          hostname: "loom1",
          instanceName: "loom1",
          canonicalUrl: CANONICAL_SELF,
        },
      }),
    );
    await page.route("**/api/hosts", (route) =>
      route.fulfill({
        json: {
          self: { hostname: "loom1", instanceName: "loom1", canonicalUrl: CANONICAL_SELF, os: "linux" },
          hosts: [],
        },
      }),
    );
    await mockStateSocket(page, {
      sessions: sessionsPayload,
      tailscale: { state: "ready", enabled: true, canonicalUrl: CANONICAL_SELF },
    });

    const mobile = info.project.name === "mobile";
    await page.goto(`/${SERVER}/1`);
    await expect(page.getByRole("button", { name: "Rename tab alpha-tab" })).toBeVisible({
      timeout: 10_000,
    });
    await beat(page, 700);

    if (BEFORE) {
      if (!mobile) {
        const expandStatus = page.getByRole("button", { name: "Expand status bar" });
        if (await expandStatus.isVisible().catch(() => false)) await expandStatus.click();
        await beat(page, 700);
        await page.getByRole("button", { name: /Toggle Pane/i }).click();
        await beat(page, 900);
      }
      const composeInput = page.getByTestId("compose-strip-input");
      await composeInput.click();
      await composeInput.fill("Check @tab beta");
      await beat(page, 1_200);
      return;
    }

    if (mobile) {
      const insertBtn = page.getByTestId("compose-strip-insert-tab");
      await expect(insertBtn).toBeVisible();
      await insertBtn.tap();
      await beat(page, 700);
      const picker = page.getByTestId("compose-tab-picker");
      await expect(picker).toBeVisible();
      await picker.getByTestId("compose-tab-picker-option").nth(1).tap();
      await beat(page, 900);
      return;
    }

    // Desktop: Status Bar link chip
    await page.getByRole("button", { name: "Expand status bar" }).click();
    const statusBarLink = page
      .getByTestId("status-bar-window")
      .getByRole("button", { name: "Copy tab link" });
    await expect(statusBarLink).toBeVisible();
    await statusBarLink.click();
    await beat(page, 800);

    // Desktop: Sidebar PANE panel Opt A link row
    await page.getByRole("button", { name: /Toggle Pane/i }).click();
    await expect(page.getByTestId("pane-link-value")).toBeVisible();
    await page.getByTestId("pane-link-value").click();
    await beat(page, 800);

    // Desktop: Split-view foreign tile Copy tab link button
    await page.getByTestId("tile-header-copy-link").nth(1).click();
    await beat(page, 800);

    // Desktop: Compose Strip @tab caret mention picker
    const composeInput = page.getByTestId("compose-strip-input");
    await composeInput.click();
    await composeInput.fill("Check @tab beta");
    await beat(page, 800);
    await expect(page.getByTestId("compose-tab-picker")).toBeVisible();
    await composeInput.press("Enter");
    await beat(page, 1_000);
  });
});
