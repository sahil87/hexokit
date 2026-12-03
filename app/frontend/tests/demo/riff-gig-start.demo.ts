/**
 * Demo: interactive riff launches through `gig start` with real Claude and
 * Codex agents. Each available provider is selected by its gig preset and
 * receives a task through the production POST /api/riff endpoint: Claude gets
 * it positionally, Codex by post-boot typed delivery. A successful Claude run
 * is also forked through POST /api/windows/{id}/fork and receives a follow-up.
 *
 * Runs under `just demo riff-gig-start --desktop-only [--before]` on the
 * throwaway rig. Shared setup creates one detached session on the isolated
 * tmux server, rooted in this repository through its initial pane. Agents use
 * their real user configuration for authentication; the fixture answers the
 * folder-trust dialog when shown and changes no agent configuration. The
 * browser follows each spawned window. Results are written after every case
 * to .demo/riff-gig-start-<variant>-results.json; unavailable or failed cases
 * carry an explicit unverified reason and never count as passing.
 */
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import type { Page } from "@playwright/test";
import { test, expect, beat } from "./_demo";
import { gotoWindow } from "../e2e/_ready";
import { paneIdForWindow, sendKeysToPane } from "../e2e/_tmux";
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
  type AgentWindow,
} from "./_agent-injection";
import { tmux } from "./_fork-demo";

const SESSION = "demo-riff-gig-start";
const VARIANT = process.env.DEMO_VARIANT ?? "after";

interface CaseResult {
  agent: string;
  preset: string;
  available: boolean;
  spawnStatus?: number;
  startCommand?: string;
  replied: boolean;
  unverified?: string;
  tail?: string;
}

interface ForkResult {
  attempted: boolean;
  status?: number;
  startCommand?: string;
  replied: boolean;
  unverified?: string;
  tail?: string;
}

interface Results {
  variant: string;
  agents: CaseResult[];
  claudeFork: ForkResult;
}

const results: Results = {
  variant: VARIANT,
  agents: [],
  claudeFork: { attempted: false, replied: false },
};

function recordResults(): void {
  const outDir = process.env.DEMO_OUT_DIR ?? join(REPO_ROOT, ".demo");
  mkdirSync(outDir, { recursive: true });
  writeFileSync(join(outDir, `riff-gig-start-${VARIANT}-results.json`), JSON.stringify(results, null, 2));
}

async function waitForComposer(agent: AgentSpec, win: AgentWindow, timeoutMs = 90_000): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    last = capturePane(win.paneId);
    if (agent.dismiss?.test(last)) sendKeysToPane(win.paneId, ["Escape"]);
    if (agent.trustPrompt?.test(last) && agent.trustKeys) {
      sendKeysToPane(win.paneId, agent.trustKeys);
    }
    if (agent.ready.test(last)) return;
    await delay(500);
  }
  throw new Error(`${agent.name}: composer not ready — ${last.split("\n").slice(-12).join("\n")}`);
}

function startCommand(paneId: string): string {
  return tmux(["display-message", "-p", "-t", paneId, "#{pane_start_command}"]);
}

async function spawnWithTask(page: Page, agent: AgentSpec, token: string): Promise<{ win: AgentWindow; status: number }> {
  const response = await page.request.post(`/api/riff?server=${encodeURIComponent(TMUX_SERVER)}`, {
    data: {
      session: SESSION,
      where: "checkout",
      agent_preset: agent.name,
      task: makeShortPrompt(token),
    },
  });
  const status = response.status();
  if (status !== 200) throw new Error(`POST /api/riff: ${status} ${await response.text()}`);
  const body = (await response.json()) as { windowId: string };
  return { win: { windowId: body.windowId, paneId: paneIdForWindow(body.windowId) }, status };
}

test.describe("riff gig-start demo", () => {
  test.setTimeout(1_200_000);

  test.beforeAll(() => {
    createSession(SESSION);
  });

  test.afterAll(() => {
    killSession(SESSION);
  });

  /**
   * Proves: production riff spawns launch the selected real provider through
   * gig, deliver a task using that provider's delivery mode, and produce the
   * requested reply. The Claude source is forked through the production fork
   * endpoint and the fork answers a new prompt. Missing binaries, trust/login
   * walls, absent session hooks, and failed replies are recorded as unverified.
   *
   * Steps:
   * 1. Create an isolated session and select each available claude/codex preset.
   * 2. POST /api/riff with a unique reply-token task, open the new terminal,
   *    answer trust dialogs, inspect its start command, and await the reply.
   * 3. Persist each provider's outcome, including any unverified reason.
   * 4. Read the Claude pane's reconciled session identity, POST its fork,
   *    inspect the resumed start command, and send a second unique task.
   * 5. Await the fork's reply and persist the fork outcome.
   */
  test("real agents launch through gig and answer riff tasks", async ({ page }) => {
    let claude: AgentWindow | undefined;

    for (const agent of AGENTS.filter((a) => a.name === "claude" || a.name === "codex")) {
      const token = `GIG-START-${agent.name.toUpperCase()}-${VARIANT.toUpperCase()}`;
      const result: CaseResult = { agent: agent.name, preset: agent.name, available: false, replied: false };
      results.agents.push(result);
      if (!binaryOnPath(agent.binary)) {
        result.unverified = `binary '${agent.binary}' not on PATH`;
        recordResults();
        continue;
      }
      result.available = true;

      try {
        const spawned = await spawnWithTask(page, agent, token);
        result.spawnStatus = spawned.status;
        const win = spawned.win;
        if (agent.name === "claude") claude = win;
        await gotoWindow(page, TMUX_SERVER, win.windowId);
        await beat(page);
        await waitForComposer(agent, win);
        result.startCommand = startCommand(win.paneId);
        if (VARIANT === "before") {
          expect(result.startCommand).not.toContain("gig start");
        } else {
          expect(result.startCommand).toContain(`gig start session --preset ${agent.name} --`);
        }
        const observation = await waitForTurn(win.paneId, token, 0, 1, 240_000);
        result.replied = observation.tokens >= 1;
        result.tail = observation.tailText.slice(-800);
        if (!result.replied) result.unverified = "no reply token observed before the timeout";
        if (result.replied) {
          await expect.poll(() => terminalSees(page, win.windowId, token), { timeout: 15_000 }).toBe(true);
          await beat(page);
        }
      } catch (err) {
        result.unverified = String(err).slice(0, 1_000);
      }
      console.log(`riff-gig-start ${agent.name}: ${result.replied ? "replied" : `unverified: ${result.unverified}`}`);
      recordResults();
    }

    if (!claude) {
      results.claudeFork.unverified = "Claude did not spawn, so no fork was attempted";
      recordResults();
      return;
    }

    results.claudeFork.attempted = true;
    try {
      let identity = "";
      const identityDeadline = Date.now() + 15_000;
      while (Date.now() < identityDeadline) {
        identity = tmux(["show-option", "-pvq", "-t", claude.paneId, "@rk_pane_agent_session"]);
        if (identity.startsWith("claude:")) break;
        await delay(500);
      }
      if (!identity.startsWith("claude:")) {
        throw new Error("Claude pane has no reconciled @rk_pane_agent_session identity");
      }
      const response = await page.request.post(
        `/api/windows/${encodeURIComponent(claude.windowId)}/fork?server=${encodeURIComponent(TMUX_SERVER)}`,
      );
      results.claudeFork.status = response.status();
      if (response.status() !== 200) throw new Error(`fork: ${response.status()} ${await response.text()}`);
      const body = (await response.json()) as { windowId: string };
      const fork = { windowId: body.windowId, paneId: paneIdForWindow(body.windowId) };
      const claudeSpec = AGENTS.find((agent) => agent.name === "claude")!;
      await gotoWindow(page, TMUX_SERVER, fork.windowId);
      await waitForComposer(claudeSpec, fork);
      results.claudeFork.startCommand = startCommand(fork.paneId);
      if (VARIANT === "before") {
        expect(results.claudeFork.startCommand).not.toContain("gig start");
        expect(results.claudeFork.startCommand).toContain(" --resume ");
      } else {
        expect(results.claudeFork.startCommand).toContain("gig start session -- --resume ");
      }

      const token = `GIG-FORK-CLAUDE-${VARIANT.toUpperCase()}`;
      await deliverViaSend(page, TMUX_SERVER, fork.windowId, makeShortPrompt(token));
      const observation = await waitForTurn(fork.paneId, token, 0, 1, 240_000);
      results.claudeFork.replied = observation.tokens >= 1;
      results.claudeFork.tail = observation.tailText.slice(-800);
      if (!results.claudeFork.replied) results.claudeFork.unverified = "no fork reply token observed before the timeout";
      if (results.claudeFork.replied) {
        await expect.poll(() => terminalSees(page, fork.windowId, token), { timeout: 15_000 }).toBe(true);
        await beat(page);
      }
    } catch (err) {
      results.claudeFork.unverified = String(err).slice(0, 1_000);
    }
    console.log(`riff-gig-start claude fork: ${results.claudeFork.replied ? "replied" : `unverified: ${results.claudeFork.unverified}`}`);
    recordResults();
  });
});
