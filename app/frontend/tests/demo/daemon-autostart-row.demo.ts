/**
 * Demo: the HexoKit system card's read-only autostart row. Before: an enabled
 * login-only registration misleadingly reads as on. After: the same missing
 * lingering state reads off, names the reason, and shows the CLI remediation.
 *
 * Runs only under `just demo daemon-autostart-row` (optionally `--before`),
 * against the throwaway e2e rig, once per project (desktop and mobile).
 *
 * Shared setup: fully mocked, mirroring `tests/e2e/host-system-card.spec.ts` —
 * `/api/servers` lists `rk-daemon`, the state socket carries a version slot
 * and a jobs session. `/api/daemon/autostart` is stubbed to the current
 * scenario's payload so the recording never depends on (or touches) the host's
 * service manager. Before shows the retired login-only summary; after cycles
 * through boot readiness and every off-reason remediation.
 */
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { mockStateSocket } from "../e2e/_state-socket-mock";

const STARTED = Math.floor(Date.now() / 1000) - 3 * 86_400;
let autostartSummary = "off (lingering is off)";

const DAEMON_SESSIONS = JSON.stringify([
  {
    name: "rk-jobs",
    windows: [
      {
        windowId: "@7",
        index: 0,
        name: "update-check",
        worktreePath: "/tmp",
        activity: "idle",
        isActiveWindow: true,
        activityTimestamp: 0,
      },
    ],
  },
]);

async function mockBackend(page: Page): Promise<void> {
  autostartSummary = process.env.DEMO_VARIANT === "before"
    ? "on (login only — enable lingering for boot)"
    : "off (lingering is off)";
  await page.routeWebSocket(/\/ws\/terminals/, () => {});
  await page.route("**/api/servers", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify([{ name: "rk-daemon", sessionCount: 1 }]),
    }),
  );
  await page.route("**/api/daemon/autostart", (route) =>
    route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        supported: true,
        summary: autostartSummary,
      }),
    }),
  );
  await mockStateSocket(page, {
    sessionsByServer: { "rk-daemon": DAEMON_SESSIONS },
    version: { version: "0.9.1", boot: "b1", brew: false, started: STARTED, port: 6123 },
  });
}

test.describe("daemon-autostart-row demo", () => {
  /**
   * Proves: a reviewer can see the HexoKit system card on the Host page gain
   * an `autostart` row that names the daemon's boot-survival state, with no
   * control attached.
   *
   * Steps:
   * 1. Install the mocked backend and open `/`; wait for the system card.
   * 2. `beat()` on the card so the daemon line and service rows register.
   * 3. Assert the autostart row reads the variant's summary; after also shows
   *    the off-prefix remediation. `beat()` on it.
   * 4. After only: reload through `on (boot)`, `off (lingering unknown)`, and
   *    `off (registered but disabled)`, asserting and dwelling on each state.
   */
  test("the system card shows the daemon's autostart state", async ({ page }) => {
    await mockBackend(page);
    await page.goto("/");

    const card = page.getByLabel("HexoKit system");
    await expect(card).toBeVisible({ timeout: 15_000 });
    await beat(page, 1_500);

    const row = card.getByTestId("system-card-autostart");
    if (process.env.DEMO_VARIANT === "before") {
      await expect(row).toContainText("on (login only — enable lingering for boot)");
    } else {
      await expect(row).toContainText("off (lingering is off) — rk daemon autostart on");
    }
    await row.scrollIntoViewIfNeeded();
    await beat(page, 3_000);

    if (process.env.DEMO_VARIANT !== "before") {
      for (const scenario of [
        { summary: "on (boot)", expected: "on (boot)" },
        { summary: "off (lingering unknown)", expected: "off (lingering unknown) — rk daemon autostart on" },
        { summary: "off (registered but disabled)", expected: "off (registered but disabled) — rk daemon autostart on" },
      ]) {
        autostartSummary = scenario.summary;
        await page.reload();
        const nextRow = card.getByTestId("system-card-autostart");
        await expect(nextRow).toContainText(scenario.expected);
        await nextRow.scrollIntoViewIfNeeded();
        await beat(page, 1_500);
      }
    }
  });
});
