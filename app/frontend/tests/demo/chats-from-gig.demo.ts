/**
 * Demo: chats and launch from gig. Three user-visible outcomes of the change:
 *
 *  (a) Recently-closed "Resume agent" works for a non-Claude resumable CLI —
 *      a closed codex tab reopens on its conversation (`gig start
 *      --resume codex:<id>`) and answers a follow-up. Before: the resume is
 *      a 404 (codex was rejected).
 *  (b) A fresh riff spawn with a task on codex carries the task on the LAUNCH
 *      ARGV (gig's start_prompt "argument"). Before: the pane booted bare and
 *      the task was typed after boot.
 *  (c) The fork affordance follows the server-derived `agentCanFork`
 *      capability: present on a claude row, absent on a kimi row (the visible
 *      set with shipped facts is unchanged; the gate is the capability, not
 *      the provider name).
 *
 * Runs under `just demo chats-from-gig [--before]` on the throwaway rig with
 * REAL agents (codex for (a)/(b); claude and kimi windows for (c)). Agents
 * use their real user configuration for authentication; the fixture answers
 * trust dialogs and changes no agent configuration. Results are written after
 * every case to .demo/chats-from-gig-<variant>-results.json; unavailable or
 * failed cases carry an explicit unverified reason and never count as
 * passing.
 *
 * Shared setup: beforeAll creates one detached session `demo-chats-gig` on the
 * rig's isolated tmux server; afterAll kills it and removes the scratch repo.
 */
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync } from "node:child_process";
import { setTimeout as delay } from "node:timers/promises";
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { gotoWindow } from "../e2e/_ready";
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
} from "./_agent-injection";

const SESSION = "demo-chats-gig";
const VARIANT = process.env.DEMO_VARIANT ?? "after";

const codex = AGENTS.find((a) => a.name === "codex")!;
const claude = AGENTS.find((a) => a.name === "claude")!;
const kimi = AGENTS.find((a) => a.name === "kimi")!;

interface CaseResult {
  case: string;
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

function tmux(args: string[]): string {
  return execFileSync("tmux", ["-L", TMUX_SERVER, ...args], { stdio: ["ignore", "pipe", "pipe"] }).toString().trim();
}

function git(cwd: string, args: string[]): string {
  return execFileSync("git", ["-C", cwd, "-c", "user.email=demo@rk", "-c", "user.name=demo", ...args], {
    stdio: ["ignore", "pipe", "pipe"],
  }).toString().trim();
}

function startCommand(paneId: string): string {
  return tmux(["display-message", "-p", "-t", paneId, "#{pane_start_command}"]);
}

/** Wait for an agent's composer, answering its trust dialog when shown. */
async function waitForComposer(ready: RegExp, trustPrompt?: RegExp, trustKeys?: string[], paneId = "", timeoutMs = 90_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = capturePane(paneId);
    if (trustPrompt?.test(last) && trustKeys) sendKeysToPane(paneId, trustKeys);
    else if (ready.test(last)) return;
    await delay(500);
  }
  throw new Error(`composer not ready in ${paneId}:\n${last.split("\n").slice(-12).join("\n")}`);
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

test.describe("chats from gig demo", () => {
  test.setTimeout(1_200_000);

  let root = "";

  test.beforeAll(() => {
    // A scratch repo so the spawned/forked windows never touch a real
    // checkout; the session is rooted in it through its initial pane.
    root = mkdtempSync(join(tmpdir(), "rk-chats-gig-"));
    const repo = join(root, "acme-api");
    mkdirSync(repo, { recursive: true });
    writeFileSync(join(repo, "server.ts"), "export const serve = () => true;\n");
    git(root, ["init", "-q", "-b", "main", repo]);
    git(repo, ["add", "."]);
    git(repo, ["commit", "-q", "-m", "seed"]);
    createSession(SESSION);
  });

  test.afterAll(() => {
    killSession(SESSION);
    execFileSync("rm", ["-rf", root]);
  });

  /**
   * Proves: closing a codex tab and choosing "Resume agent" from the reopen
   * toast reopens the SAME conversation through `gig start --resume` and the
   * resumed agent answers a follow-up — the capability (gig's can.resume),
   * not the provider name, gates. Before: the resume request is a 404 naming
   * codex.
   *
   * Steps:
   * 1. Open a codex window in the scratch repo, wait for its composer, seed
   *    one turn (so a conversation exists), and read the pane's reconciled
   *    `codex:` identity.
   * 2. Kill the window through the row flyout's Kill action (the UI path that
   *    records it on the recently-closed ring), then use the `+ Tab` caret
   *    menu's "Reopen closed tab" row — the toast offers "Resume agent".
   * 3. Click "Resume agent"; on After the browser navigates to the resumed
   *    window whose start command names `gig start --resume codex:<id>`; on
   *    Before an error toast names codex.
   * 4. Send a follow-up with a unique token and await the reply.
   */
  test("recently-closed resume reopens a codex chat", async ({ page }) => {
    const result: CaseResult = { case: "closed-resume codex", available: false };
    results.cases.push(result);
    if (!binaryOnPath(codex.binary)) {
      result.unverified = `binary '${codex.binary}' not on PATH`;
      recordResults();
      return;
    }
    result.available = true;
    try {
      newWindow(SESSION, "codex-tab", { cwd: join(root, "acme-api"), command: codex.binary });
      const win = listWindows(SESSION).find((w) => w.name === "codex-tab")!;
      const paneId = paneIdForWindow(win.windowId);
      await waitForComposer(codex.ready, codex.trustPrompt, codex.trustKeys, paneId);
      const identity = await waitForIdentity(paneId, "codex:");

      const seedToken = `CHATS-SEED-${VARIANT.toUpperCase()}`;
      sendKeysToPane(paneId, ["-l", makeShortPrompt(seedToken)]);
      await delay(800);
      sendKeysToPane(paneId, ["Enter"]);
      const seed = await waitForTurn(paneId, seedToken, 0, 1, 240_000);
      result.tail = seed.tailText.slice(-400);

      // Kill through the flyout's Kill action (the recording surface a user
      // sees), then reopen from the caret menu and click the toast's action.
      await gotoWindow(page, TMUX_SERVER, win.windowId);
      await beat(page);
      const row = page.locator(`[role='treeitem'][data-window-id='${win.windowId}']`);
      await row.hover();
      const card = page.getByTestId("row-flyout-card");
      await expect(card).toBeVisible();
      await card.getByTestId("row-flyout-kill-action").click();
      // The protected-kill confirm (an agent window) — confirm it.
      const confirm = page.getByRole("button", { name: /^Kill/ }).last();
      await confirm.click();
      await expect(row).toHaveCount(0, { timeout: 15_000 });

      await page.getByTestId("new-split-caret").click();
      await page.getByTestId("new-split-menu").getByText("Reopen closed tab").click();
      const resumeButton = page.getByRole("button", { name: "Resume agent" });
      await expect(resumeButton).toBeVisible({ timeout: 15_000 });
      await beat(page);
      await resumeButton.click();

      if (VARIANT === "before") {
        // The codex record cannot resume: the toast surfaces the 404.
        await expect(page.getByText(/codex/).last()).toBeVisible({ timeout: 15_000 });
        result.status = 404;
        result.unverified = "Before: codex cannot resume (the pre-change gate)";
      } else {
        await expect(page.locator(".xterm").first()).toBeVisible({ timeout: 30_000 });
        // The resumed window is a fresh pane: find it by its start command.
        const resumed = listWindows(SESSION).find((w) => {
          const cmd = startCommand(paneIdForWindow(w.windowId));
          return cmd.includes("gig start") && cmd.includes("--resume") && cmd.includes(identity);
        });
        if (!resumed) throw new Error(`no resumed window carrying ${identity}`);
        result.startCommand = startCommand(paneIdForWindow(resumed.windowId));
        expect(result.startCommand).toContain("gig start session --resume");
        expect(result.startCommand).toContain(identity);
        const resumedPane = paneIdForWindow(resumed.windowId);
        await waitForComposer(codex.ready, codex.trustPrompt, codex.trustKeys, resumedPane);

        const token = `CHATS-RESUME-${VARIANT.toUpperCase()}`;
        await deliverViaSend(page, TMUX_SERVER, resumed.windowId, makeShortPrompt(token));
        const observation = await waitForTurn(resumedPane, token, 0, 1, 240_000);
        result.replied = observation.tokens >= 1;
        result.tail = observation.tailText.slice(-400);
        if (!result.replied) result.unverified = "no reply token observed before the timeout";
        else await expect.poll(() => terminalSees(page, resumed.windowId, token), { timeout: 15_000 }).toBe(true);
        await beat(page);
      }
    } catch (err) {
      result.unverified = String(err).slice(0, 1_000);
    }
    console.log(`chats-from-gig closed-resume codex: ${result.replied ? "replied" : `unverified: ${result.unverified}`}`);
    recordResults();
  });

  /**
   * Proves: a fresh riff spawn with a task on codex carries the task on the
   * launch argv (gig's start_prompt fact), visible as the quoted task inside
   * the pane's start command. Before: the start command ends at gig's `--`
   * and the task was typed after boot.
   *
   * Steps:
   * 1. POST /api/riff with the codex preset and a unique-token task.
   * 2. Read the new pane's start command: After embeds the token; Before does
   *    not.
   * 3. Open the window, wait for the composer, and await the reply.
   */
  test("a codex riff task rides the launch argv", async ({ page }) => {
    const result: CaseResult = { case: "codex positional task", available: false };
    results.cases.push(result);
    if (!binaryOnPath(codex.binary)) {
      result.unverified = `binary '${codex.binary}' not on PATH`;
      recordResults();
      return;
    }
    result.available = true;
    try {
      const token = `CHATS-ARGV-${VARIANT.toUpperCase()}`;
      const response = await page.request.post(`/api/riff?server=${encodeURIComponent(TMUX_SERVER)}`, {
        data: { session: SESSION, where: "checkout", agent_preset: codex.name, task: makeShortPrompt(token) },
      });
      result.status = response.status();
      if (response.status() !== 200) throw new Error(`POST /api/riff: ${response.status()} ${await response.text()}`);
      const body = (await response.json()) as { windowId: string };
      const paneId = paneIdForWindow(body.windowId);
      result.startCommand = startCommand(paneId);
      if (VARIANT === "before") {
        expect(result.startCommand).not.toContain(token);
      } else {
        expect(result.startCommand).toContain("gig start session --preset codex --");
        expect(result.startCommand).toContain(token);
      }
      await gotoWindow(page, TMUX_SERVER, body.windowId);
      await beat(page);
      await waitForComposer(codex.ready, codex.trustPrompt, codex.trustKeys, paneId);
      const observation = await waitForTurn(paneId, token, 0, 1, 240_000);
      result.replied = observation.tokens >= 1;
      result.tail = observation.tailText.slice(-400);
      if (!result.replied) result.unverified = "no reply token observed before the timeout";
      else await expect.poll(() => terminalSees(page, body.windowId, token), { timeout: 15_000 }).toBe(true);
      await beat(page);
    } catch (err) {
      result.unverified = String(err).slice(0, 1_000);
    }
    console.log(`chats-from-gig codex argv task: ${result.replied ? "replied" : `unverified: ${result.unverified}`}`);
    recordResults();
  });

  /**
   * Proves: the fork affordance follows the server-derived agentCanFork
   * capability — a claude row offers the fork actions, a kimi row does not
   * (kimi cannot fork; its chat is resumable only). No conversation turn is
   * needed: the gate reads the pane's reconciled identity and the facts.
   *
   * Steps:
   * 1. Open claude and kimi windows, wait for their composers, and let the
   *    hooks stamp their identities (claude:… / kimi:…).
   * 2. Hover each row: the claude card shows the fork rows, the kimi card
   *    shows none. Caption the pair.
   */
  test("the fork affordance follows agentCanFork", async ({ page }) => {
    const result: CaseResult = { case: "fork gating", available: false };
    results.cases.push(result);
    const missing = [claude, kimi].filter((a) => !binaryOnPath(a.binary)).map((a) => a.binary);
    if (missing.length > 0) {
      result.unverified = `binaries not on PATH: ${missing.join(", ")}`;
      recordResults();
      return;
    }
    result.available = true;
    try {
      const cwd = join(root, "acme-api");
      newWindow(SESSION, "claude-row", { cwd, command: `${claude.binary} --model haiku` });
      newWindow(SESSION, "kimi-row", { cwd, command: kimi.binary });
      const windows = listWindows(SESSION);
      const claudeWin = windows.find((w) => w.name === "claude-row")!;
      const kimiWin = windows.find((w) => w.name === "kimi-row")!;
      const claudePane = paneIdForWindow(claudeWin.windowId);
      const kimiPane = paneIdForWindow(kimiWin.windowId);
      await waitForComposer(claude.ready, claude.trustPrompt, claude.trustKeys, claudePane);
      await waitForComposer(kimi.ready, kimi.trustPrompt, kimi.trustKeys, kimiPane);
      await waitForIdentity(claudePane, "claude:");
      await waitForIdentity(kimiPane, "kimi:");

      const claudeRow = page.locator(`[role='treeitem'][data-window-id='${claudeWin.windowId}']`);
      await claudeRow.hover();
      const claudeCard = page.getByTestId("row-flyout-card");
      await expect(claudeCard).toBeVisible();
      await expect(claudeCard.getByTestId("row-flyout-fork-action")).toBeVisible({ timeout: 15_000 });
      result.forkRowVisible = true;
      await beat(page);

      const kimiRow = page.locator(`[role='treeitem'][data-window-id='${kimiWin.windowId}']`);
      await kimiRow.hover();
      const kimiCard = page.getByTestId("row-flyout-card");
      await expect(kimiCard).toBeVisible();
      await expect(kimiCard.getByTestId("row-flyout-fork-action")).toHaveCount(0);
      await beat(page);
    } catch (err) {
      result.unverified = String(err).slice(0, 1_000);
    }
    console.log(`chats-from-gig fork gating: ${result.forkRowVisible ? "claude yes, kimi no" : `unverified: ${result.unverified}`}`);
    recordResults();
  });
});
