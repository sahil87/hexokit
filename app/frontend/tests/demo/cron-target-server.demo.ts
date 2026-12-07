/**
 * Records a daemon tick delivering a one-shot to a role window on a second
 * tmux server. The same flow runs on the desktop and mobile viewports through
 * the operator window's Cron tab.
 *
 * beforeAll creates sessions on the primary server and a second socket in the
 * throwaway rig's family. afterAll removes both demo sessions. The CLI uses
 * the rig's XDG_STATE_HOME. Both projects share that state, so each entry is
 * identified by its add receipt and the rig removes the state at teardown.
 * Both panes run bash with a prompt glyph that unattended delivery recognizes.
 * The target's shell prints the message when the daemon submits the payload.
 * The Before pass checks the CLI rejection and the absence of a matching entry.
 */
import { spawnSync } from "node:child_process";
import { join, resolve } from "node:path";
import { test, expect, beat } from "./_demo";
import { resolveWindow } from "../e2e/_ready";
import {
  TMUX_FAMILY,
  TMUX_SERVER,
  capturePane,
  createSession,
  killServer,
  killSession,
  paneIdForWindow,
  setWindowOption,
} from "../e2e/_tmux";

const ENTRY_SESSION = "demo-cron-entry";
const TARGET_SESSION = "demo-cron-target";
const TARGET_SERVER = `${TMUX_FAMILY}home`;
const ENTRY_NAME = "Cross-server reminder";
const PAYLOAD = "echo Cross-server delivery received";
const SHELL = ["env", "PS1=❯ ", "PROMPT_COMMAND=", "HISTFILE=/dev/null", "bash", "--noprofile", "--norc", "-i"];
const READY_TIMEOUT = 30_000;
// A due entry fires on the daemon's 30-second cadence, with room for a slow tick.
const FIRE_TIMEOUT = 90_000;

test.describe("cron target server demo", () => {
  test.setTimeout(150_000);

  test.beforeAll(() => {
    if (!process.env.XDG_STATE_HOME || !process.env.E2E_TMUX_FAMILY) {
      throw new Error("Run this demo through just demo with the isolated rig");
    }
    createSession(ENTRY_SESSION, { windows: [{ name: "operator", command: SHELL }] });
    createSession(TARGET_SESSION, { server: TARGET_SERVER, windows: [{ name: "conductor", command: SHELL }] });
  });

  test.afterAll(() => {
    killSession(ENTRY_SESSION);
    killServer(TARGET_SERVER);
  });

  /**
   * Proves: Cron List names the second tmux server, then the daemon submits the
   * payload in the second server's target pane and logs it on the entry server.
   *
   * Steps:
   * 1. Stamp the operator and conductor roles on the two rig windows.
   * 2. Add the one-shot through the CLI and open the entry server's Cron List.
   * 3. Check the target label. On the base, verify the usage error and absence
   *    of an entry.
   * 4. Open the second server's terminal and wait for the daemon's delivery.
   * 5. Confirm the delivery record names that server and pane.
   */
  test("a cron entry delivers into another tmux server", async ({ page }) => {
    const entry = await resolveWindow(page, TMUX_SERVER, ENTRY_SESSION, "operator");
    const target = await resolveWindow(page, TARGET_SERVER, TARGET_SESSION, "conductor");
    setWindowOption(entry.windowId, "@rk_win_role", "operator");
    setWindowOption(target.windowId, "@rk_win_role", "conductor", { server: TARGET_SERVER });

    const appRoot = process.env.RK_E2E_APP_ROOT ?? resolve(process.cwd(), "../..");
    const add = spawnSync(
      join(appRoot, "app/backend/tmp/rk"),
      [
        "cron", "add", PAYLOAD, "--name", ENTRY_NAME, "--in", "20s", "--deliver", "immediate",
        "--role", "conductor", "--target-server", TARGET_SERVER, "-L", TMUX_SERVER,
      ],
      { encoding: "utf8", timeout: 5_000, env: { ...process.env, TMUX: "", TMUX_PANE: "" } },
    );
    if (add.error) throw add.error;

    await page.goto(`/${TMUX_SERVER}/${entry.windowId.slice(1)}?tab=cron`);
    const list = page.getByTestId("cron-list");
    await expect(list).toBeVisible({ timeout: READY_TIMEOUT });
    if (process.env.DEMO_VARIANT === "before") {
      expect(add.status).toBe(2);
      expect(add.stderr).toContain("unknown flag: --target-server");
      await expect(list.getByText(ENTRY_NAME, { exact: true })).toHaveCount(0);
      await beat(page, 2_500);
      return;
    }

    expect(add.status, add.stderr).toBe(0);
    const id = add.stdout.trim().split(" ")[0];
    expect(id).toMatch(/^[a-z0-9]{4}$/);
    const row = list.getByTestId(`cron-list-row-${id}`);
    await expect(row.getByText(ENTRY_NAME, { exact: true })).toBeVisible({ timeout: READY_TIMEOUT });
    const chip = row.getByText(`role: conductor @ ${TARGET_SERVER}`, { exact: true });
    await chip.scrollIntoViewIfNeeded();
    await expect(chip).toBeVisible();
    await beat(page, 2_500);

    const pane = paneIdForWindow(target.windowId, { server: TARGET_SERVER });
    await page.goto(`/${TARGET_SERVER}/${target.windowId.slice(1)}`);
    await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: READY_TIMEOUT });
    await expect.poll(() => capturePane(pane, { server: TARGET_SERVER, scrollback: true }), { timeout: FIRE_TIMEOUT })
      .toMatch(/\nCross-server delivery received\s*\n/);
    await beat(page, 3_000);

    const res = await page.request.get(`/api/cron?server=${encodeURIComponent(TMUX_SERVER)}`);
    expect(res.ok()).toBe(true);
    const body = (await res.json()) as { deliveries: Array<{ entry: string }> };
    expect(body.deliveries.find((delivery) => delivery.entry === id)).toMatchObject({
      target: pane,
      targetServer: TARGET_SERVER,
      outcome: "delivered",
    });
  });
});
