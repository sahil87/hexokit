/**
 * The shared shell fixture records a private 1280×800 display with a fresh
 * Electron profile. Both origins serve the same rig and tmux terminal, with
 * demo identities supplied by the health endpoint for the titlebar and status bar.
 */
import type { Page } from "@playwright/test";
import { createSession, killSession } from "../../../frontend/tests/e2e/_tmux";
import { hostOrigins, pageByOrigin } from "../e2e/_shell";
import {
  dragSidebar, expectFont, openTerminal, READY_TIMEOUT, settingsDialog, sidebarHandle, switchHost,
  terminalPath, windowIdFromPath,
} from "../e2e/_viewer-prefs";
import { beat, expect, pace, test as base } from "./_demo";

const BEFORE = process.env.DEMO_VARIANT === "before";
const { a, b } = hostOrigins();
const SAMPLE = ["HexoKit viewer preferences", "", "The same terminal is open on both hosts."];

async function useDemoIdentity(page: Page, name: string): Promise<void> {
  await page.route("**/api/health", (route) =>
    route.fulfill({ json: { status: "ok", hostname: name, instanceName: name, os: "linux" } }),
  );
  await page.reload();
  await expect(page.getByTestId("shell-titlebar-strip")).toContainText(name, { timeout: READY_TIMEOUT });
}

const test = base.extend({
  app: async ({ app }, use) => {
    const first = await pageByOrigin(app, a, READY_TIMEOUT);
    await useDemoIdentity(first, "demo-host-a");
    const other = await switchHost(app, first, b);
    await useDemoIdentity(other, "demo-host-b");
    await switchHost(app, other, a);
    await use(app);
  },
});

async function waitForSample(page: Page, path: string) {
  await expect.poll(() => page.evaluate(({ id, marker }) => {
    const buffer = window.__rkTerminals?.[id]?.buffer.active;
    if (!buffer) return false;
    for (let line = 0; line < buffer.length; line++) {
      if (buffer.getLine(line)?.translateToString(true).includes(marker)) return true;
    }
    return false;
  }, { id: windowIdFromPath(path), marker: SAMPLE[0] }), { timeout: READY_TIMEOUT }).toBe(true);
}

/**
 * Proves: left-panel section visibility, panel collapse state, groups scope,
 * and sidebar width follow a host switch in the desktop app, whereas on the
 * base build only sidebar width and font followed while the left-panel panes
 * reset to their per-origin defaults.
 * Steps:
 * 1. Open the terminal on host A.
 * 2. Toggle the Pane section on, collapse Workspaces, flip the Groups scope to ALL, and widen the sidebar.
 * 3. Switch via the host square to host B and show that the left panel's panes and scope match on the new build.
 */
test("left-panel panes and sidebar width follow a host switch", async ({ app, hostPage }) => {
  const session = "viewer-prefs-demo";
  createSession(session, {
    windows: [{
      name: "Viewer preferences",
      command: [process.execPath, "-e", "console.log(process.argv[1]); process.stdin.resume()", SAMPLE.join("\n")],
    }],
  });
  try {
    const path = terminalPath(session);
    await openTerminal(hostPage, path);
    await waitForSample(hostPage, path);
    await beat(hostPage);

    await hostPage.getByRole("button", { name: "Toggle Pane section" }).click();
    await pace(hostPage);
    await hostPage.getByRole("complementary", { name: "Sidebar" }).getByRole("button", { name: "Workspaces", exact: true }).click();
    await pace(hostPage);
    await hostPage.getByRole("button", { name: "Toggle groups scope" }).click();
    await pace(hostPage);
    const width = await dragSidebar(hostPage, 95);
    await beat(hostPage);

    const other = await switchHost(app, hostPage, b);
    await openTerminal(other, path);
    await expect(other.getByTestId("shell-nameplate-name")).toHaveText("e2e B");
    await expect(other.getByTestId("shell-titlebar-strip")).toContainText("demo-host-b", { timeout: READY_TIMEOUT });
    await expect(sidebarHandle(other)).toHaveAttribute("aria-valuenow", String(width));
    await expect(other.getByRole("button", { name: "Toggle Pane section" })).toHaveAttribute(
      "aria-pressed",
      BEFORE ? "false" : "true",
    );
    await expect(
      other.getByRole("complementary", { name: "Sidebar" }).getByRole("button", { name: "Workspaces", exact: true }),
    ).toHaveAttribute("aria-expanded", BEFORE ? "true" : "false");
    await expect(other.getByRole("button", { name: "Toggle groups scope" })).toHaveText(BEFORE ? "CUR" : "ALL");
    await waitForSample(other, path);
    await beat(other, 1_500);
  } finally {
    killSession(session);
  }
});
