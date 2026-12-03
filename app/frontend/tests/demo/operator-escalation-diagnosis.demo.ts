/**
 * Records the Tasks escalation diagnosis in the desktop drawer and on the
 * mobile operator page. The before pass shows the same note as a run-on action.
 * Both passes use the throwaway rig's own tmux socket and operator state file.
 */
import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { stringify } from "yaml";
import { READY_TIMEOUT, openPalette, resolveWindow } from "../e2e/_ready";
import { TMUX_SERVER, createSession, killSession, setWindowOption } from "../e2e/_tmux";
import { test, expect, beat } from "./_demo";

const SESSION = `demo-escalation-${process.pid}`;
const STATE_HOME = process.env.XDG_STATE_HOME?.trim();
const BEFORE = process.env.DEMO_VARIANT === "before";
const ACTION = "resolve the conflict on PR #1236 by hand";
const DIAGNOSIS = [
  "tried: fix request to pane %12 (gone), then one rebase round onto origin/main in the temporary worktree",
  "conflicts: app/backend/internal/operator/brief_rules.md",
  "           docs/memory/run-kit/operator-brief.md",
  "checks: 3 passed before the conflict; none ran on the rebased head",
];
const SINGLE_ACTION = "spawn interrupted: no pane";

test.beforeAll(() => {
  if (!STATE_HOME || !process.env.E2E_TMUX_SERVER) {
    throw new Error("Escalation diagnosis demo requires the isolated state home and tmux socket from just demo");
  }
  createSession(SESSION, { windows: ["worker", "operator"] });
  const socket = execFileSync("tmux", ["-L", TMUX_SERVER, "display-message", "-p", "#{socket_path}"], {
    encoding: "utf8",
    timeout: 5_000,
  }).trim();
  // Match cron.FabOperatorSlug, which keys the ledger by socket path.
  const slug = socket.replaceAll("-", "--").replace(/^\//, "").replaceAll("/", "-");
  const dir = join(STATE_HOME, "hexokit", "operator");
  const now = Date.now();
  const tracked = [
    { id: "pr-1236", text: [`escalated: ${ACTION}`, ...DIAGNOSIS].join("\n"), minutesAgo: 7 },
    { id: "pr-41", text: `escalated: ${SINGLE_ACTION}`, minutesAgo: 3 },
  ].map(({ id, text, minutesAgo }) => {
    const at = new Date(now - minutesAgo * 60_000).toISOString();
    return { id, kind: "task", probe: { mode: "none" }, notes: [{ at, by: "run", text }], added_at: at, updated_at: at };
  });
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, `${slug}.yaml`), stringify({ tracked, branch_map: {} }), { mode: 0o600 });
});

test.afterAll(() => {
  if (STATE_HOME && process.env.E2E_TMUX_SERVER) killSession(SESSION);
});

test("Tasks previews the diagnosis and expands it on demand", async ({ page }, testInfo) => {
  const operator = await resolveWindow(page, TMUX_SERVER, SESSION, "operator");
  setWindowOption(operator.windowId, "@rk_win_role", "operator");

  if (testInfo.project.name === "mobile") {
    await page.goto(`/${TMUX_SERVER}/${operator.windowId.replace(/^@/, "")}?tab=tasks`);
  } else {
    const worker = await resolveWindow(page, TMUX_SERVER, SESSION, "worker");
    await page.goto(`/${TMUX_SERVER}/${encodeURIComponent(worker.windowId)}`);
    await expect(page.getByTestId("status-bar").locator("[aria-label='Connected']")).toBeVisible({
      timeout: READY_TIMEOUT,
    });
    await beat(page);
    const palette = await openPalette(page);
    await palette.fill("Show tasks");
    await beat(page, 600);
    await palette.press("Enter");
  }

  const band = page.getByTestId("needs-you-band");
  await expect(band).toBeVisible({ timeout: READY_TIMEOUT });
  await expect(band).toContainText("Needs you · 2");
  const multiline = band.locator('[data-item-id="pr-1236"]');
  const single = band.locator('[data-item-id="pr-41"]');
  const toggle = multiline.getByTestId("needs-you-detail-toggle");
  const detail = multiline.getByTestId("needs-you-detail");
  await expect(single.getByText(SINGLE_ACTION, { exact: true })).toBeVisible();
  await expect(single.getByTestId("needs-you-detail-toggle")).toHaveCount(0);

  if (BEFORE) {
    await expect(multiline).toContainText([ACTION, ...DIAGNOSIS].join(" "));
    await expect(toggle).toHaveCount(0);
    await beat(page, 3_000);
    return;
  }

  await expect(multiline.getByText(ACTION, { exact: true })).toBeVisible();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(detail).toHaveText(DIAGNOSIS[0]);
  await beat(page, 2_000);
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(detail).toHaveText(DIAGNOSIS.join("\n"));
  await expect.poll(() => band.evaluate((node) => node.scrollWidth - node.clientWidth)).toBe(0);
  await beat(page, 3_000);
  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(detail).toHaveText(DIAGNOSIS[0]);
  await beat(page, 2_000);
});
