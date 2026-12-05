/**
 * Demo: one-shot timers and plan completion subscriptions. The create dialog's
 * schedule-kind segment offers `Once` with one duration input; the entry it
 * creates reads `once at <local date and time>` in the Cron List with the time
 * left until it fires, and after its single fire the entry is gone from the
 * list while the Cron Log keeps the line under the entry's name. The
 * subscription receives the payload and its event line in the target shell.
 *
 * Runs only under `just demo cron-once` (playwright.demo.config.ts — testDir
 * ./tests/demo), against the throwaway e2e rig, once per project (desktop
 * 1280x800 and mobile 375x812 via the operator route's Cron segment).
 * The `--before` pass runs the same spec against the base ref. When the base rejects the subscription
 * flags, the recording ends with the registry after the attempt. An older
 * base without the Once button ends at the create dialog instead.
 *
 * Shared setup: beforeAll seeds a detached session with one operator window.
 * The entries target its shell, which the when-idle policy treats as free.
 * Each project empties the registry, delivery log and events file under
 * the rig's per-run XDG_STATE_HOME. The desktop and mobile projects share
 * the rig, and the spec requires that state home before writing. The timer's
 * payload is an `echo` line, since it is typed into that shell. The demo
 * writes a completion event to the rig's file with the same record shape as
 * autopilot. afterAll kills the session and the rig removes the state home.
 */
import { spawnSync } from "node:child_process";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import type { Locator, Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { resolveWindow } from "../e2e/_ready";
import {
  TMUX_SERVER,
  capturePane,
  createSession,
  killSession,
  paneIdForWindow,
  setWindowOption,
} from "../e2e/_tmux";

const OPERATOR_SESSION = `demo-cron-once-op-${process.pid}`;

/** The timer that stays in the registry for the recording. */
const LONG_TIMER = {
  name: "re-check the deploy",
  payload: "re-check the deploy and report",
  fireIn: "20m",
};

/** The timer that fires on camera. Its payload lands in a plain shell. Long
 *  enough that its row is on screen before the first tick that can fire it. */
const SHORT_TIMER = {
  name: "stretch reminder",
  payload: "echo one-shot timer fired",
  fireIn: "30s",
};

const PLAN = {
  name: "auth plan finished",
  group: "auth",
  payload: "echo Auth plan completed",
  pr: "https://github.com/example/repo/pull/42",
};

// The daemon's cron tick runs every 30 s, so the short timer is logged within
// one tick of falling due; the budget allows a second tick on a loaded rig.
const FIRE_TIMEOUT = 90_000;
const READY_TIMEOUT = 30_000;

// The base-ref pass may lack the subscription flags or the Once button.
const BEFORE_VARIANT = "before";

// How long the page gets to repaint by itself before the spec re-opens the
// cron console on the operator route. The registry refetches on the next
// sessions event, and on this rig nothing else is happening to produce one.
const REPAINT_TIMEOUT = 8_000;

function stateHome(): string {
  const home = process.env.XDG_STATE_HOME;
  if (!home || home.trim() === "") {
    throw new Error("cron-once demo: XDG_STATE_HOME is unset — run it through `just demo`, never against a real state home");
  }
  return home;
}

function cronStatePath(ext: string): string {
  return join(stateHome(), "hexokit", "cron", `${TMUX_SERVER}.${ext}`);
}

function resetCronState(): void {
  mkdirSync(join(stateHome(), "hexokit", "cron"), { recursive: true });
  writeFileSync(cronStatePath("yaml"), "entries: []\n", { mode: 0o600 });
  writeFileSync(cronStatePath("log"), "", { mode: 0o600 });
  writeFileSync(cronStatePath("events"), "", { mode: 0o600 });
}

function subscribeToPlan() {
  const appRoot = process.env.RK_E2E_APP_ROOT ?? resolve(process.cwd(), "../..");
  return spawnSync(
    join(appRoot, "app/backend/tmp/rk"),
    ["cron", "add", PLAN.payload, "-L", TMUX_SERVER, "--name", PLAN.name,
      "--once", "--wake-on", "plan-done", "--group", PLAN.group, "--role", "operator"],
    {
      encoding: "utf8",
      timeout: 5_000,
      env: { ...process.env, XDG_STATE_HOME: stateHome(), TMUX: "", TMUX_PANE: "" },
    },
  );
}

function publishPlanCompletion(): void {
  const now = Math.floor(Date.now() / 1_000);
  const event = {
    id: `plan-done:${PLAN.group}:${now}`,
    ts: now,
    kind: "plan-done",
    group: PLAN.group,
    items: 2,
    prs: [PLAN.pr],
  };
  appendFileSync(cronStatePath("events"), JSON.stringify(event) + "\n");
}

/** Open `+ New entry` and return the dialog and its schedule-kind segment. */
async function openCreateDialog(page: Page): Promise<{ dialog: Locator; kinds: Locator }> {
  await page.getByTestId("cron-list-new").click();
  const dialog = page.getByRole("dialog", { name: "New cron entry" });
  await expect(dialog).toBeVisible({ timeout: READY_TIMEOUT });
  return { dialog, kinds: dialog.getByRole("group", { name: "Schedule kind" }) };
}

/** Fill the open dialog as a one-shot and submit it. */
async function submitOneShot(
  page: Page,
  dialog: Locator,
  timer: { name: string; payload: string; fireIn: string },
): Promise<void> {
  await dialog.getByRole("textbox", { name: "Payload" }).fill(timer.payload);
  await dialog.getByRole("textbox", { name: "Name" }).fill(timer.name);
  await dialog.getByRole("button", { name: "Once", exact: true }).click();
  await beat(page, 1_200);
  await dialog.getByRole("textbox", { name: "Fire in" }).fill(timer.fireIn);
  await beat(page, 1_500);
  await dialog.getByRole("button", { name: "Create entry" }).click();
  await expect(dialog).toHaveCount(0, { timeout: READY_TIMEOUT });
}

/** True once the daemon has logged a delivery line under `name`. */
async function deliveryLogged(page: Page, name: string): Promise<boolean> {
  const res = await page.request.get(`/api/cron?server=${encodeURIComponent(TMUX_SERVER)}`);
  if (!res.ok()) return false;
  const body = (await res.json()) as { deliveries?: Array<{ name?: string }> };
  return (body.deliveries ?? []).some((d) => d.name === name);
}

test.describe("cron-once demo", () => {
  // The timer and subscription each wait for a daemon tick on camera.
  test.setTimeout(240_000);

  test.beforeAll(async () => {
    createSession(OPERATOR_SESSION, { windows: ["operator"] });
  });

  test.afterAll(() => {
    killSession(OPERATOR_SESSION);
  });

  /**
   * Proves: the create dialog's kind segment offers `Once`; a one-shot made
   * with it shows in the Cron List as `once at <local date and time>` with
   * the time left, held `when-idle` by default; and a one-shot that falls due
   * fires one time, leaves the list, and stays in the Cron Log under its
   * name. A plan subscription shows its group, delivers the event into the
   * shell, and leaves one delivery outcome. The base uses the same timer flow
   * and rejects the subscription flags.
   *
   * Steps:
   * 1. Stamp the operator window's role and empty the rig's cron registry and
   *    delivery log.
   * 2. Open the operator window's route with `?tab=cron` and dwell on the
   *    registry before any timer exists.
   * 3. Click `+ New entry`; `beat()` on the dialog's schedule-kind segment.
   *    (Base ref: no `Once` button — `beat()`, press Escape, stop.)
   * 4. Fill the payload and name, pick `Once` (the delivery segment moves to
   *    `When idle`), type `20m`, click `Create entry`; `beat()` on the new
   *    row's `once at …` sentence, `in …` and `when-idle` marker.
   * 5. Create a second one-shot the same way with `30s`; `beat()` on both
   *    rows.
   * 6. Wait for the daemon to log its fire, then for its `delivered` line in
   *    the Cron Log (re-opening the console on the operator route if the page
   *    has not repainted by itself); assert its registry row is gone while the
   *    20-minute timer's row remains; `beat()`.
   * 7. Invoke cron add with the plan subscription flags and show its row.
   *    On the base, assert the usage refusal and show the existing registry.
   * 8. Open the operator terminal, append the event, and observe the shell
   *    running the payload and receiving the event line.
   * 9. Return to Cron List and Cron Log to verify removal and delivery.
   */
  test("One-shot timers and plan subscriptions fire once and leave a delivery record", async ({ page }) => {
    const op = await resolveWindow(page, TMUX_SERVER, OPERATOR_SESSION, "operator");
    setWindowOption(op.windowId, "@rk_win_role", "operator");
    resetCronState();

    const operatorUrl = `/${TMUX_SERVER}/${op.windowId.replace(/^@/, "")}`;
    const operatorCronUrl = `${operatorUrl}?tab=cron`;
    await page.goto(operatorCronUrl);

    const list = page.getByTestId("cron-list");
    await expect(list).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page, 1_500);

    const first = await openCreateDialog(page);
    await beat(page, 2_500);
    const onceButton = first.kinds.getByRole("button", { name: "Once", exact: true });
    if (process.env.DEMO_VARIANT === BEFORE_VARIANT && await onceButton.count() === 0) {
      await page.keyboard.press("Escape");
      await expect(first.dialog).toHaveCount(0, { timeout: READY_TIMEOUT });
      await beat(page, 1_500);
      return;
    }
    await expect(onceButton).toBeVisible();

    const rowNamed = (name: string) =>
      list.locator('[data-testid^="cron-list-row-"]').filter({ hasText: name });

    /** Wait for a locator to repaint by itself; failing that, re-open the
     *  cron console on the operator route, which fetches on mount. */
    const repaintOrReopen = async (target: Locator): Promise<void> => {
      const repainted = await target
        .first()
        .waitFor({ state: "visible", timeout: REPAINT_TIMEOUT })
        .then(() => true)
        .catch(() => false);
      if (!repainted) await page.goto(operatorCronUrl);
      await expect(target.first()).toBeVisible({ timeout: READY_TIMEOUT });
    };

    await submitOneShot(page, first.dialog, LONG_TIMER);
    const longRow = rowNamed(LONG_TIMER.name);
    await repaintOrReopen(longRow);
    await expect(longRow).toContainText("once at ");
    await expect(longRow).toContainText(/in \d+m/);
    await expect(longRow.getByTestId("cron-list-deliver")).toHaveText("when-idle");
    await beat(page, 3_000);

    const second = await openCreateDialog(page);
    await submitOneShot(page, second.dialog, SHORT_TIMER);
    await repaintOrReopen(rowNamed(SHORT_TIMER.name));
    await beat(page, 2_500);

    await expect
      .poll(() => deliveryLogged(page, SHORT_TIMER.name), { timeout: FIRE_TIMEOUT })
      .toBe(true);
    const firedLine = page
      .getByTestId("cron-log")
      .locator('[data-testid^="cron-delivery-row-"]')
      .filter({ hasText: SHORT_TIMER.name });
    await repaintOrReopen(firedLine);
    await expect(firedLine.first()).toContainText("delivered");
    await expect(rowNamed(SHORT_TIMER.name)).toHaveCount(0, { timeout: READY_TIMEOUT });
    await expect(rowNamed(LONG_TIMER.name)).toBeVisible();
    await firedLine.first().scrollIntoViewIfNeeded();
    await beat(page, 3_000);

    const subscription = subscribeToPlan();
    if (subscription.error) throw subscription.error;
    if (process.env.DEMO_VARIANT === BEFORE_VARIANT) {
      expect(subscription.status).toBe(2);
      expect(subscription.stderr).toContain("unknown flag: --once");
      await expect(rowNamed(PLAN.name)).toHaveCount(0);
      await longRow.scrollIntoViewIfNeeded();
      await beat(page, 2_500);
      return;
    }
    expect(subscription.status, subscription.stderr).toBe(0);
    expect(subscription.stdout).toContain("once on plan-done auth");
    const planRow = rowNamed(PLAN.name);
    await repaintOrReopen(planRow);
    await expect(planRow).toContainText("once, when plan auth is done");
    await planRow.scrollIntoViewIfNeeded();
    await beat(page, 3_000);

    const pane = paneIdForWindow(op.windowId);
    await page.goto(operatorUrl);
    await expect(page.locator(".xterm-screen").first()).toBeVisible({ timeout: READY_TIMEOUT });
    await beat(page);
    publishPlanCompletion();
    await expect.poll(() => capturePane(pane, { scrollback: true }), { timeout: FIRE_TIMEOUT })
      .toContain("[rk event] plan-done");
    await expect.poll(async () => {
      const res = await page.request.get(`/api/cron?server=${encodeURIComponent(TMUX_SERVER)}`);
      const body = (await res.json()) as {
        entries?: Array<{ name?: string }>;
        deliveries?: Array<{ name?: string; reason?: string; event?: string; outcome?: string }>;
      };
      return {
        present: body.entries?.some((entry) => entry.name === PLAN.name),
        delivery: body.deliveries?.find((line) => line.name === PLAN.name),
      };
    }, { timeout: READY_TIMEOUT }).toMatchObject({
      present: false,
      delivery: {
        outcome: "delivered",
        reason: "event:plan-done",
        event: expect.stringMatching(/^plan-done:auth:/),
      },
    });

    await expect.poll(() => capturePane(pane, { scrollback: true }), { timeout: READY_TIMEOUT })
      .toMatch(/\nAuth plan completed\s*\n/);
    await beat(page, 3_000);

    await page.goto(operatorCronUrl);
    await expect(list).toBeVisible({ timeout: READY_TIMEOUT });
    await expect(planRow).toHaveCount(0);
    const planDelivery = page.getByTestId("cron-log")
      .locator('[data-testid^="cron-delivery-row-"]')
      .filter({ hasText: PLAN.name });
    await repaintOrReopen(planDelivery);
    await expect(planDelivery).toContainText("delivered");
    await planDelivery.scrollIntoViewIfNeeded();
    await beat(page, 3_000);
  });
});
