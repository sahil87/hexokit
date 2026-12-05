/**
 * Shared scene for the agent-browser-open demos (web lane here, shell lane in
 * app/desktop/tests/demo). A demo records whatever the tree under test does,
 * so every step tolerates both outcomes: the base tree has no browser shims,
 * the change tree routes the open into the calling tab.
 *
 * The opener is installed for real — `rk agent setup --yes` from the tree
 * being recorded (RK_E2E_APP_ROOT in the --before pass) into a temporary
 * home — and the agent shell runs in the rig's isolated tmux server with no
 * DISPLAY, as on a headless host. Every pane the demo shows runs a bash whose
 * rc file sets a neutral prompt last — Debian's bash reads /etc/bash.bashrc
 * even under --rcfile, and a user@host prompt or the user's own shell
 * config must never reach a public recording.
 */
import { execFileSync } from "node:child_process";
import http from "node:http";
import { accessSync, appendFileSync, constants, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, statSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { delimiter, join, resolve } from "node:path";
import { TMUX_SERVER } from "../e2e/_tmux";

export const ORIGIN_OPTION = "@rk_srv_origin";
export const REPORT_TITLE = "Nightly agent report";
export const PR_URL = "https://github.com/sahil87/hexokit/pull/1266";

const REPORT_HTML = `<!doctype html><html><head><title>${REPORT_TITLE}</title></head>
<body style="margin:0;font:16px/1.5 system-ui,sans-serif;background:#0f172a;color:#e2e8f0">
<main style="max-width:640px;margin:48px auto;padding:0 24px">
<h1 style="font-size:32px;margin:0 0 8px">${REPORT_TITLE}</h1>
<p style="color:#94a3b8;margin:0 0 24px">Opened by the agent with xdg-open, routed into this tab.</p>
<ul style="padding-left:20px"><li>Build: passed</li><li>Tests: 6,870 passed</li><li>Lint: 0 issues</li></ul>
</main></body></html>`;

export function rigTmux(args: string[]): string {
  if (!TMUX_SERVER.startsWith("rk-test-e2e-")) {
    throw new Error("The agent opener demo requires the isolated e2e tmux socket");
  }
  return execFileSync("tmux", ["-L", TMUX_SERVER, ...args], { encoding: "utf8", timeout: 5_000 }).trim();
}

function realTmux(): string {
  for (const dir of (process.env.PATH ?? "").split(delimiter)) {
    if (!dir) continue;
    const candidate = resolve(dir, "tmux");
    try {
      if (!statSync(candidate).isFile()) continue;
      accessSync(candidate, constants.X_OK);
      const head = readFileSync(candidate).subarray(0, 512).toString();
      if (head.includes("managed-by: rk agent-setup") || head.includes("tmux-guard")) continue;
      return realpathSync(candidate);
    } catch {
      // Keep looking if an entry disappears or is inaccessible.
    }
  }
  throw new Error("The agent opener demo needs a real tmux executable on PATH");
}

export interface AgentHome {
  home: string;
  path: string;
  cleanup: () => void;
}

const NEUTRAL_PROMPT = "unset PROMPT_COMMAND\nPS1='$ '\n";

/** Build rk from the recorded tree and run its own `rk agent setup --yes` in a
 *  temporary home. `cwdBackend` is the backend dir relative to the lane's cwd. */
export function installAgentHome(cwdBackend: string): AgentHome {
  const home = mkdtempSync(join(tmpdir(), "rk-agent-opener-demo-"));
  const bin = join(home, "bin");
  mkdirSync(bin);
  symlinkSync(realTmux(), join(bin, "tmux"));
  const appRoot = process.env.RK_E2E_APP_ROOT;
  const backend = appRoot ? join(appRoot, "app", "backend") : resolve(process.cwd(), cwdBackend);
  execFileSync("go", ["build", "-o", join(bin, "rk"), "./cmd/rk"], { cwd: backend, timeout: 120_000 });
  const path = [bin, "/usr/bin", "/bin"].join(delimiter);
  execFileSync(join(bin, "rk"), ["agent", "setup", "--yes"], { env: { HOME: home, PATH: path }, timeout: 10_000 });
  appendFileSync(join(home, ".bashrc"), NEUTRAL_PROMPT.replace("'$ '", "'agent$ '"));
  writeFileSync(join(home, "watching.rc"), NEUTRAL_PROMPT.replace("'$ '", "'watching$ '"));
  return { home, path, cleanup: () => rmSync(home, { recursive: true, force: true }) };
}

/** tmux window commands for the two demo tabs: the agent shell reads the
 *  installed startup block, the watching shell only a neutral prompt. */
export function agentShellCommand(agent: AgentHome): string[] {
  return [
    "/usr/bin/env", "-u", "DISPLAY", "-u", "WAYLAND_DISPLAY",
    `HOME=${agent.home}`, `PATH=${agent.path}`, "TERM=xterm-256color",
    "bash", "--rcfile", join(agent.home, ".bashrc"), "-i",
  ];
}

export function watchingShellCommand(agent: AgentHome): string[] {
  return [
    "/usr/bin/env", `HOME=${agent.home}`, "PATH=/usr/bin:/bin", "TERM=xterm-256color",
    "bash", "--rcfile", join(agent.home, "watching.rc"), "-i",
  ];
}

/** The agent tab's pane, once its shell shows the prompt. */
export async function agentPane(windowId: string): Promise<string> {
  const pane = rigTmux(["display-message", "-p", "-t", windowId, "#{pane_id}"]);
  await waitFor(() => paneText(pane).includes("agent$"), 10_000);
  return pane;
}

export function paneText(pane: string): string {
  return rigTmux(["capture-pane", "-p", "-t", pane]);
}

/** Type a command into the agent pane the way a person would, then run it. */
export async function runInPane(pane: string, command: string, pauseMs = 700): Promise<void> {
  rigTmux(["send-keys", "-t", pane, "-l", command]);
  await new Promise((r) => setTimeout(r, pauseMs));
  rigTmux(["send-keys", "-t", pane, "Enter"]);
}

/** Poll until `done` holds or the deadline passes. A demo records either
 *  outcome, so a timeout is not an error. */
export async function waitFor(done: () => boolean | Promise<boolean>, timeoutMs: number): Promise<boolean> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      if (await done()) return true;
    } catch {
      // A transient read failure is retried until the deadline.
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  return false;
}

export interface ReportServer {
  port: number;
  close: () => Promise<void>;
}

/** A real loopback server for the agent's local report: the web lane reaches
 *  it through the rig's port proxy, the shell's native guest loads it itself. */
export async function startReportServer(): Promise<ReportServer> {
  const server = http.createServer((_req, res) => {
    res.setHeader("Content-Type", "text/html");
    res.end(REPORT_HTML);
  });
  await new Promise<void>((resolveListen, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => resolveListen());
  });
  const addr = server.address();
  if (addr === null || typeof addr === "string") throw new Error("report server bind returned no port");
  return { port: addr.port, close: () => new Promise((r) => server.close(() => r())) };
}

/** Point the rig server's covering origin at the viewer the demo drives, and
 *  return a restore function. */
export function pinOrigin(origin: string): () => void {
  const prior = rigTmux(["show-options", "-sqv", ORIGIN_OPTION]);
  rigTmux(["set-option", "-s", ORIGIN_OPTION, origin]);
  return () => {
    if (prior) rigTmux(["set-option", "-s", ORIGIN_OPTION, prior]);
    else rigTmux(["set-option", "-su", ORIGIN_OPTION]);
  };
}
