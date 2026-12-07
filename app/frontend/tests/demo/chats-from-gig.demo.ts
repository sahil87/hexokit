/**
 * Demo: chats and launch from gig. ONE recording walks three user-visible
 * outcomes of the change, in order:
 *
 *  (b) A fresh riff spawn with a task on codex carries the task on the LAUNCH
 *      ARGV (gig's start_prompt "argument"), visible in the pane's start
 *      command. Before: the pane boots bare and the task is typed after boot.
 *  (a) Recently-closed "Resume agent" works for a non-Claude resumable CLI —
 *      the closed codex tab reopens on its conversation, FORKED to a fresh
 *      chat id (`gig start --fork codex:<id>`, codex can fork) and answers a
 *      follow-up. Before: the resume is refused (codex was rejected) and an
 *      error toast says so.
 *  (c) The fork affordance follows the server-derived `agentCanFork`
 *      capability: present on claude and codex rows, absent on a kimi row (the
 *      visible set with shipped facts is unchanged; the gate is the capability,
 *      not the provider name).
 *
 * One test, one video: `_demo.ts` names the recording after DEMO_NAME and the
 * project, so independent tests would overwrite each other. Scenarios run in
 * sequence on the same page, desktop and mobile alike, through the shared
 * `_fork-demo` navigation/flyout idioms.
 *
 * Runs under `just demo chats-from-gig [--before]` on the throwaway rig with
 * REAL agents (codex for (b)/(a); claude, codex and kimi windows for (c)).
 * Agents use their real user configuration for authentication; the fixture
 * answers trust dialogs and changes no agent configuration. Results are
 * written after every scenario to .demo/chats-from-gig-<variant>-results.json;
 * unavailable or failed scenarios carry an explicit unverified reason and never
 * count as passing.
 *
 * Shared setup: beforeAll creates one detached session `demo-chats-gig` on the
 * rig's isolated tmux server, ROOTED IN the scratch repo (the riff endpoint
 * derives its checkout from the session's active pane cwd); afterAll kills it
 * and removes the repo.
 */
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync } from "node:child_process";
import { setTimeout as delay } from "node:timers/promises";
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { listWindows, newWindow, paneIdForWindow, sendKeysToPane } from "../e2e/_tmux";
import {
  AGENTS,
  REPO_ROOT,
  TMUX_SERVER,
  binaryOnPath,
  capturePane,
  createSession,
  killSession,
  makeShortPrompt,
  terminalSees,
  waitForTurn,
  deliverViaSend,
  type AgentSpec,
} from "./_agent-injection";
import { git, openWindow, tmux } from "./_fork-demo";

const SESSION = "demo-chats-gig";
const VARIANT = process.env.DEMO_VARIANT ?? "after";

const codex = AGENTS.find((a) => a.name === "codex")!;
const claude = AGENTS.find((a) => a.name === "claude")!;
const kimi = AGENTS.find((a) => a.name === "kimi")!;

interface CaseResult {
  scenario: string;
  available: boolean;
  status?: number;
  startCommand?: string;
  replied?: boolean;
  forkRowVisible?: boolean;
  unverified?: string;
  tail?: string;
}

const results: { variant: string; cases: CaseResult[] } = { variant: VARIANT, cases: [] };

function recordResults(): void {
  const outDir = process.env.DEMO_OUT_DIR ?? join(REPO_ROOT, ".demo");
  mkdirSync(outDir, { recursive: true });
  writeFileSync(join(outDir, `chats-from-gig-${VARIANT}-results.json`), JSON.stringify(results, null, 2));
}

function record(result: CaseResult, ok: boolean): void {
  console.log(`chats-from-gig ${result.scenario}: ${ok ? "ok" : `unverified: ${result.unverified}`}`);
  recordResults();
}

function startCommand(paneId: string): string {
  return tmux(["display-message", "-p", "-t", paneId, "#{pane_start_command}"]);
}

/** Wait for an agent's composer, answering its trust dialog when shown. */
async function waitForComposer(agent: AgentSpec, paneId: string, timeoutMs = 90_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = capturePane(paneId);
    if (agent.trustPrompt?.test(last) && agent.trustKeys) sendKeysToPane(paneId, agent.trustKeys);
    else if (agent.ready.test(last)) return;
    await delay(500);
  }
  throw new Error(`${agent.name}: composer not ready in ${paneId}:\n${last.split("\n").slice(-12).join("\n")}`);
}

/** Poll the pane's reconciled agent-session identity (the hooks stamp it). */
async function waitForIdentity(paneId: string, prefix: string, timeoutMs = 20_000): Promise<string> {
  const deadline = Date.now() + timeoutMs;
  let identity = "";
  while (Date.now() < deadline) {
    identity = tmux(["show-option", "-pvq", "-t", paneId, "@rk_pane_agent_session"]);
    if (identity.startsWith(prefix)) return identity;
    await delay(500);
  }
  throw new Error(`no ${prefix} identity on ${paneId} (last: ${identity || "unset"})`);
}

/** Open a window row's flyout card: hover on desktop; drawer + rail tap on
 *  mobile (the _fork-demo idiom, without its fork-row assertion). The drawer
 *  toggle runs ONLY when the row is not already visible — on mobile a second,
 *  unconditional tap would close the drawer the previous card left open. */
async function openFlyout(page: Page, windowId: string, mobile: boolean) {
  const row = page.locator(`[role='treeitem'][data-window-id='${windowId}']`);
  if (mobile) {
    const visible = await row.isVisible().catch(() => false);
    if (!visible) await page.getByRole("button", { name: "Toggle navigation" }).tap();
    await expect(row).toBeVisible({ timeout: 10_000 });
    await row.getByTestId("status-rail").tap();
  } else {
    await row.hover();
  }
  const card = page.getByTestId("row-flyout-card");
  await expect(card).toBeVisible();
  // The card must belong to the row just targeted: a retarget after a hover /
  // rail tap is asynchronous, and asserting the next state (fork present or
  // absent) against a card still showing the previous row would read the wrong
  // window.
  await expect(card).toContainText(windowId);
  return card;
}

/** Kill a window through the flyout's Kill tab action and its confirmation. */
async function killViaFlyout(page: Page, windowId: string, mobile: boolean): Promise<void> {
  const card = await openFlyout(page, windowId, mobile);
  const kill = card.getByTestId("row-flyout-kill-action");
  if (mobile) await kill.tap();
  else await kill.click();
  const confirm = page.locator("[role='dialog'] button:has-text('Kill')");
  if (mobile) await confirm.tap();
  else await confirm.click();
  await expect(page.locator(`[role='treeitem'][data-window-id='${windowId}']`)).toHaveCount(0, { timeout: 15_000 });
}

/** Reopen the top of the recently-closed ring from the `+ Tab` caret menu. */
async function reopenClosed(page: Page, mobile: boolean): Promise<void> {
  if (mobile) await page.getByRole("button", { name: "Toggle navigation" }).tap();
  const caret = page.getByTestId("new-split-caret");
  if (mobile) await caret.tap();
  else await caret.click();
  const row = page.getByTestId("new-split-menu").getByText("Reopen closed tab");
  if (mobile) await row.tap();
  else await row.click();
}

test.describe("chats from gig demo", () => {
  test.setTimeout(1_500_000);

  let root = "";
  let repo = "";

  test.beforeAll(() => {
    // A scratch repo so the spawned/forked windows never touch a real
    // checkout; the session is rooted in it through its initial pane.
    root = mkdtempSync(join(tmpdir(), "rk-chats-gig-"));
    repo = join(root, "acme-api");
    mkdirSync(repo, { recursive: true });
    writeFileSync(join(repo, "server.ts"), "export const serve = () => true;\n");
    git(root, ["init", "-q", "-b", "main", repo]);
    git(repo, ["add", "."]);
    git(repo, ["commit", "-q", "-m", "seed"]);
    // Root the session in the scratch repo: POST /api/riff derives its
    // checkout (and the repo gate) from the session's active pane cwd.
    createSession(SESSION, { cwd: repo });
  });

  test.afterAll(() => {
    killSession(SESSION);
    execFileSync("rm", ["-rf", root]);
  });

  /**
   * Proves: a riff task on codex rides the launch argv; the closed codex tab
   * reopens on a FORKED chat (`gig start --fork`) and answers a follow-up; the
   * fork affordance shows on claude and codex rows and not on a kimi row
   * (server-derived agentCanFork).
   *
   * Steps:
   * 1. (b) POST /api/riff with the codex preset and a unique-token task; read
   *    the pane's start command (After: the token is in it; Before: not),
   *    open the window on one page, and await the reply.
   * 2. (a) Kill that window through the flyout's Kill tab confirmation, reopen
   *    it from the `+ Tab` caret menu, and click the toast's "Resume agent":
   *    After asserts the resumed window's `gig start session --fork
   *    codex:<id>` and a follow-up reply; Before asserts the refusal toast.
   * 3. (c) Open claude, codex and kimi windows, let the hooks stamp their
   *    identities, and open each row's card: fork rows on claude and codex,
   *    none on kimi.
   */
  test("codex launches, resumes and gates the fork affordance through gig", async ({ page }, info) => {
    const mobile = info.project.name === "mobile";
    if (!binaryOnPath(codex.binary)) {
      results.cases.push({ scenario: "all", available: false, unverified: `binary '${codex.binary}' not on PATH` });
      recordResults();
      return;
    }

    // --- (b) a codex riff task rides the launch argv -------------------------
    const spawn = { scenario: "codex positional task", available: true, replied: false } as CaseResult;
    results.cases.push(spawn);
    let subject: { windowId: string; paneId: string } | undefined;
    try {
      // Precondition: the shared session really is rooted in the scratch repo
      // (the endpoint derives its checkout from this pane's cwd).
      const [initial] = listWindows(SESSION);
      const sessionPane = paneIdForWindow(initial.windowId);
      expect(tmux(["display-message", "-p", "-t", sessionPane, "#{pane_current_path}"])).toBe(repo);

      const token = `CHATS-ARGV-${VARIANT.toUpperCase()}`;
      // The prompt deliberately SPLITS the token (makeShortPrompt), so the
      // joined token never appears in the launch argv and stays reserved for
      // the reply. Assert on a distinctive fragment of the actual task.
      const prompt = makeShortPrompt(token);
      const taskFragment = "Reply only with the concatenation";
      const response = await page.request.post(`/api/riff?server=${encodeURIComponent(TMUX_SERVER)}`, {
        data: { session: SESSION, where: "checkout", agent_preset: codex.name, task: prompt },
      });
      spawn.status = response.status();
      if (response.status() !== 200) throw new Error(`POST /api/riff: ${response.status()} ${await response.text()}`);
      const body = (await response.json()) as { windowId: string };
      const win = { windowId: body.windowId, paneId: paneIdForWindow(body.windowId) };
      subject = win;
      spawn.startCommand = startCommand(win.paneId);
      if (VARIANT === "before") {
        expect(spawn.startCommand).not.toContain(taskFragment);
      } else {
        expect(spawn.startCommand).toContain("gig start session --preset codex --");
        expect(spawn.startCommand).toContain(taskFragment);
      }
      await openWindow(page, win.windowId, mobile);
      await beat(page);
      await waitForComposer(codex, win.paneId);
      const observation = await waitForTurn(win.paneId, token, 0, 1, 240_000);
      spawn.replied = observation.tokens >= 1;
      spawn.tail = observation.tailText.slice(-400);
      if (!spawn.replied) spawn.unverified = "no reply token observed before the timeout";
      else await expect.poll(() => terminalSees(page, win.windowId, token), { timeout: 15_000 }).toBe(true);
      await beat(page);
    } catch (err) {
      spawn.unverified = String(err).slice(0, 1_000);
    }
    record(spawn, spawn.replied === true);

    // --- (a) closed-window resume for codex ----------------------------------
    const resume = { scenario: "closed-resume codex", available: true, replied: false } as CaseResult;
    results.cases.push(resume);
    if (!subject) {
      resume.unverified = "the codex spawn failed, so there was no conversation to close";
      record(resume, false);
    } else {
      try {
        // (b) may have failed before it navigated; the flyout needs the page
        // on the server's terminal route.
        await openWindow(page, subject.windowId, mobile);
        const identity = await waitForIdentity(subject.paneId, "codex:");
        await killViaFlyout(page, subject.windowId, mobile);
        await reopenClosed(page, mobile);
        const resumeButton = page.getByRole("button", { name: "Resume agent" });
        await expect(resumeButton).toBeVisible({ timeout: 15_000 });
        await beat(page);
        // Start waiting for the resume POST BEFORE clicking: the request runs
        // asynchronously while the reopened shell's terminal is already
        // visible, so scanning tmux right after the click can miss the spawn.
        // Await the response and the gesture together: a gesture that fails
        // (the toast expired) rejects at once instead of leaving the response
        // wait to time out on its own.
        const [resumeResponseValue] = await Promise.all([
          page.waitForResponse(
            (r) =>
              r.request().method() === "POST" &&
              /\/api\/windows\/closed\/[^/]+\/resume$/.test(new URL(r.url()).pathname),
            { timeout: 30_000 },
          ),
          mobile ? resumeButton.tap() : resumeButton.click(),
        ]);
        const resumeResponse = Promise.resolve(resumeResponseValue);

        if (VARIANT === "before") {
          // The codex record cannot resume: the toast surfaces the refusal.
          expect((await resumeResponse).status()).toBe(404);
          await expect(page.getByText(/cannot resume/).last()).toBeVisible({ timeout: 15_000 });
          resume.status = 404;
          resume.unverified = "Before: codex cannot resume (the pre-change gate)";
          record(resume, false);
        } else {
          const response = await resumeResponse;
          resume.status = response.status();
          expect(response.status()).toBe(200);
          const { windowId } = (await response.json()) as { windowId: string };
          const resumedPane = paneIdForWindow(windowId);
          resume.startCommand = startCommand(resumedPane);
          expect(resume.startCommand).toContain("gig start session --fork");
          expect(resume.startCommand).toContain(identity);
          await waitForComposer(codex, resumedPane);

          const token = `CHATS-RESUME-${VARIANT.toUpperCase()}`;
          await deliverViaSend(page, TMUX_SERVER, windowId, makeShortPrompt(token));
          const observation = await waitForTurn(resumedPane, token, 0, 1, 240_000);
          resume.replied = observation.tokens >= 1;
          resume.tail = observation.tailText.slice(-400);
          if (!resume.replied) resume.unverified = "no reply token observed before the timeout";
          else await expect.poll(() => terminalSees(page, windowId, token), { timeout: 15_000 }).toBe(true);
          await beat(page);
          record(resume, resume.replied);
        }
      } catch (err) {
        resume.unverified = String(err).slice(0, 1_000);
        record(resume, false);
      }
    }

    // --- (c) the fork affordance follows agentCanFork ------------------------
    const fork = { scenario: "fork gating", available: true, forkRowVisible: false } as CaseResult;
    results.cases.push(fork);
    const missing = [claude, codex, kimi].filter((a) => !binaryOnPath(a.binary)).map((a) => a.binary);
    if (missing.length > 0) {
      fork.unverified = `binaries not on PATH: ${missing.join(", ")}`;
      record(fork, false);
      return;
    }
    try {
      const rowSpecs: Array<{ agent: AgentSpec; row: string; canFork: boolean }> = [
        { agent: claude, row: "claude-row", canFork: true },
        { agent: codex, row: "codex-row", canFork: true },
        { agent: kimi, row: "kimi-row", canFork: false },
      ];
      for (const { agent, row } of rowSpecs) {
        newWindow(SESSION, row, { cwd: repo, command: agent.binary });
      }
      // The hooks stamp each pane's reconciled identity; the fork row is gated
      // on the server-derived facts for THAT identity.
      const windows = new Map(listWindows(SESSION).map((w) => [w.name, w]));
      for (const { agent, row } of rowSpecs) {
        const win = windows.get(row)!;
        const pane = paneIdForWindow(win.windowId);
        await waitForComposer(agent, pane);
        await waitForIdentity(pane, `${agent.name}:`);
      }

      // The page must be on the server's terminal route for the sidebar's
      // flyout rows to be present (desktop and mobile alike).
      await openWindow(page, windows.get(rowSpecs[0].row)!.windowId, mobile);
      for (const { row, canFork } of rowSpecs) {
        const win = windows.get(row)!;
        const card = await openFlyout(page, win.windowId, mobile);
        if (canFork) {
          await expect(card.getByTestId("row-flyout-fork-action")).toBeVisible({ timeout: 15_000 });
          fork.forkRowVisible = true;
        } else {
          await expect(card.getByTestId("row-flyout-fork-action")).toHaveCount(0);
        }
        await beat(page);
      }
      record(fork, true);
    } catch (err) {
      fork.unverified = String(err).slice(0, 1_000);
      record(fork, false);
    }
  });
});
