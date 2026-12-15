/**
 * Sanitized Codex 0.164.0 hook/rollout replay against the real rk binary and
 * throwaway tmux rig. This is deterministic integration evidence, not a live
 * Codex invocation. A harmless executable named codex/claude owns each pane,
 * giving the production hook a real, live, comm-validated parent process.
 * No state option is set by the fixture: only rk's installed hook mappings
 * write lifecycle state. `rk agent setup` installs them through gig's
 * `events install` (played by the fixture gig on PATH), and each fire runs
 * the installed argv exactly as written — the executable included, verified
 * to resolve inside the throwaway rig, so a dangling launcher fails the spec.
 * All agent configuration lives under a fresh temp dir.
 */
import { execFileSync } from "node:child_process";
import { appendFileSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, sep } from "node:path";
import { expect, type Locator, type Page } from "@playwright/test";
import { TMUX_SERVER, killSession } from "./_tmux";
import { READY_TIMEOUT } from "./_ready";

const SESSION_ID = "11111111-1111-4111-8111-111111111111";
const TURN_ID = "22222222-2222-4222-8222-222222222222";
const QUESTION_CALL = "call_color_preference";
const QUESTIONS = [{ title: "Do you prefer red or blue?", options: ["Red", "Blue"] }];

const runnerSource = `package main
import (
  "bytes"
  "context"
  "encoding/json"
  "fmt"
  "net"
  "net/http"
  "os"
  "os/exec"
  "path/filepath"
  "time"
  "github.com/gorilla/websocket"
)
type request struct { Sequence int; Args []string; Payload json.RawMessage; Label string }
func main() {
  dir := os.Args[1] // os.Args[2] names the agent; the installed argv carries it
  if len(os.Args) > 3 {
    socket := filepath.Join(os.Args[3], "app-server-control", "app-server-control.sock")
    if err := os.MkdirAll(filepath.Dir(socket), 0700); err != nil { panic(err) }
    listener, err := net.Listen("unix", socket)
    if err != nil { panic(err) }
    defer listener.Close()
    upgrader := websocket.Upgrader{}
    server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
      conn, err := upgrader.Upgrade(w, r, nil)
      if err != nil { return }
      defer conn.Close()
      conn.SetReadLimit(4096)
      for {
        _ = conn.SetReadDeadline(time.Now().Add(5*time.Second))
        var call struct { ID json.RawMessage; Method string; Params struct { ThreadID string } }
        if conn.ReadJSON(&call) != nil { return }
        if len(call.ID) == 0 { continue }
        var result any = map[string]any{}
        if call.Method == "thread/read" {
          data, err := os.ReadFile(filepath.Join(dir, "runtime.json"))
          if err != nil { return }
          var status any
          if json.Unmarshal(data, &status) != nil { return }
          result = map[string]any{"thread": map[string]any{"id": call.Params.ThreadID, "path": filepath.Join(dir, "rollout.jsonl"), "status": status}}
        } else if call.Method != "initialize" { return }
        _ = conn.SetWriteDeadline(time.Now().Add(time.Second))
        if conn.WriteJSON(map[string]any{"id": call.ID, "result": result}) != nil { return }
      }
    })}
    go func() { _ = server.Serve(listener) }()
  }
  for {
    data, err := os.ReadFile(filepath.Join(dir, "request.json"))
    if err != nil { time.Sleep(20*time.Millisecond); continue }
    var r request
    if json.Unmarshal(data, &r) != nil { panic("invalid fixture request") }
    if err := os.Remove(filepath.Join(dir, "request.json")); err != nil { panic(err) }
    fmt.Printf("\\033[2J\\033[HHook event replay (not a live agent)\\n\\n%s\\n", r.Label)
    result := "ok"
    if len(r.Args) > 0 {
      // The installed argv's own executable runs, so a dangling launcher
      // fails the fire instead of the rig's binary papering over it.
      ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
      cmd := exec.CommandContext(ctx, r.Args[0], r.Args[1:]...)
      cmd.Stdin = bytes.NewReader(r.Payload)
      out, err := cmd.CombinedOutput()
      cancel()
      if err != nil || len(out) != 0 { result = fmt.Sprintf("hook: %v %s", err, out) }
    }
    if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("done-%d", r.Sequence)), []byte(result), 0600); err != nil { panic(err) }
  }
}
`;

type HookRow = { matcher?: string; hooks: Array<{ command?: string }> };
type HookConfig = { hooks: Record<string, HookRow[]> };
type State = "active" | "waiting" | "idle";

const INSTALLED = /^\/bin\/sh -c '\( (.*) \) >\/dev\/null 2>&1; exit 0' gig-events:hexokit$/;
const QUOTE = "'\\''";

// The wrapper an older xk installed itself (the Before side of a demo built
// from a base ref): its first rung names the executable, agent and state.
const LEGACY_WRAPPER = /^\/bin\/sh -c '\[ -n "\$TMUX_PANE" \] \|\| exit 0; "(\/[^"]+)" agent hook --agent ([a-z][a-z0-9-]*) (active|waiting|idle|stamp) /;

// installedArgs recovers the argv an installed command runs — the executable
// (argv[0], the launcher or stable path setup chose) included — or [] when the
// command is not hexokit's `agent hook` line for this agent. It reads gig's
// quoted line and, for a recording built from an older ref, the old wrapper.
// The pane's runner execs argv[0] itself, so a dangling install fails the fire.
function installedArgs(command: string, agent: string): string[] {
  const legacy = command.match(LEGACY_WRAPPER);
  if (legacy) {
    const [, executable, name, state] = legacy;
    return name === agent ? [executable, "agent", "hook", "--agent", name, state] : [];
  }
  const body = command.match(INSTALLED)?.[1];
  if (!body?.startsWith(QUOTE) || !body.endsWith(QUOTE)) return [];
  const argv = body.slice(QUOTE.length, -QUOTE.length).split(`${QUOTE} ${QUOTE}`);
  const [, verb, sub, flag, name] = argv;
  return verb === "agent" && sub === "hook" && flag === "--agent" && name === agent ? argv : [];
}

function tmux(args: string[]): string {
  return execFileSync("tmux", ["-L", TMUX_SERVER, ...args], { encoding: "utf8", timeout: 5_000 }).trim();
}

export class HookReplay {
  readonly directory = mkdtempSync(join(tmpdir(), "rk-codex-replay-"));
  readonly session: string;
  readonly transcript: string;
  readonly windowId: string;
  private sequence = 0;
  private readonly mappings: HookConfig;
  private readonly runtimeSocket?: string;

  constructor(readonly agent: "codex" | "claude" = "codex", runtimeReplay = false) {
    if (!TMUX_SERVER.startsWith("rk-test-")) throw new Error("hook replay requires an isolated rk-test-* socket");
    this.session = `hook-replay-${agent}`;
    const root = process.env.RK_E2E_APP_ROOT ?? resolve(process.cwd(), "../..");
    const bin = join(this.directory, "bin");
    const home = join(this.directory, "home");
    mkdirSync(bin);
    mkdirSync(home);
    this.transcript = join(this.directory, "rollout.jsonl");
    const binary = join(bin, "rk");
    execFileSync("go", ["build", "-o", binary, "./cmd/xk"], { cwd: join(root, "app/backend"), timeout: 30_000 });
    const source = join(this.directory, "fixture.go");
    writeFileSync(source, runnerSource);
    execFileSync("go", ["build", "-o", join(bin, "codex"), source], { cwd: join(root, "app/backend"), timeout: 30_000 });
    copyFileSync(join(bin, "codex"), join(bin, "claude"));
    // Setup is intentionally confined to this new home, including all optional
    // provider and shell-startup overrides inherited from the developer shell.
    const gigFixture = resolve(process.cwd(), "../backend/internal/gigfacts/testdata");
    const env = {
      ...process.env, HOME: home, ZDOTDIR: home,
      CODEX_HOME: join(home, ".codex"), COPILOT_HOME: join(home, ".copilot"),
      KIMI_CODE_HOME: join(home, ".kimi"), CLAUDE_CONFIG_DIR: join(home, ".claude"),
      XDG_CONFIG_HOME: join(home, ".config"), XDG_DATA_HOME: join(home, ".local/share"),
      XDG_STATE_HOME: join(home, ".local/state"), PATH: `${bin}:${gigFixture}:/usr/bin:/bin`,
    };
    execFileSync(binary, ["agent", "setup", "--yes"], { env, timeout: 30_000, stdio: "pipe" });
    const config = agent === "codex" ? join(home, ".codex/hooks.json") : join(home, ".claude/settings.json");
    this.mappings = JSON.parse(readFileSync(config, "utf8"));
    killSession(this.session);
    // Multiple command arguments use tmux's direct-exec form, not sh -c.
    const runtimeHome = process.env.RK_CODEX_REPLAY_HOME;
    if (runtimeReplay && (!runtimeHome || runtimeHome !== process.env.CODEX_HOME || !runtimeHome.startsWith(join(tmpdir(), "rk-test-codex-")))) {
      throw new Error("runtime replay requires an explicit isolated RK_CODEX_REPLAY_HOME=CODEX_HOME");
    }
    if (runtimeReplay && runtimeHome) this.runtimeSocket = join(runtimeHome, "app-server-control/app-server-control.sock");
    this.setRuntimeStatus("active");
    // The pane would otherwise inherit the rig server's environment: hand it
    // the throwaway state home so every hook fire reads the seed setup wrote.
    this.windowId = tmux(["new-session", "-d", "-P", "-F", "#{window_id}", "-s", this.session,
      "-e", `XDG_STATE_HOME=${env.XDG_STATE_HOME}`,
      "-n", `${agent}-replay`, "-c", this.directory, "-x", "100", "-y", "28",
      join(bin, agent), this.directory, agent, ...(runtimeReplay && runtimeHome ? [runtimeHome] : [])]);
    this.resetTranscript("auto_review");
  }

  close(): void {
    killSession(this.session);
    if (this.runtimeSocket) rmSync(this.runtimeSocket, { force: true });
    rmSync(this.directory, { recursive: true, force: true });
  }

  setRuntimeStatus(type: "active" | "idle", activeFlags: string[] = []): void {
    const pending = join(this.directory, "runtime-pending.json");
    writeFileSync(pending, JSON.stringify({ type, ...(type === "active" ? { activeFlags } : {}) }));
    renameSync(pending, join(this.directory, "runtime.json"));
  }

  record(type: string, payload: Record<string, unknown>): void {
    appendFileSync(this.transcript, `${JSON.stringify({ timestamp: new Date().toISOString(), type, payload })}\n`);
  }

  resetTranscript(reviewer: "user" | "auto_review", mode: "default" | "plan" = "default"): void {
    writeFileSync(this.transcript, "");
    this.record("session_meta", { id: SESSION_ID, source: "cli", cli_version: "0.164.0", cwd: this.directory });
    this.record("turn_context", { turn_id: TURN_ID, approvals_reviewer: reviewer, approval_policy: "on-request", collaboration_mode: { mode } });
  }

  async fire(event: string, label: string, extra: Record<string, unknown> = {}): Promise<void> {
    const row = this.mappings.hooks[event]?.find((entry) => !entry.matcher ||
      entry.matcher.split("|").includes(String(extra.notification_type ?? extra.tool_name ?? "")));
    const command = row?.hooks[0]?.command;
    const args = command ? installedArgs(command, this.agent) : [];
    if (command && args.length === 0) throw new Error(`unrecognized installed hook: ${event}`);
    if (args.length > 0) {
      // The installed executable must exist (realpathSync throws on a dangling
      // launcher) and resolve inside the throwaway rig — a path pointing at
      // the developer machine's rk means setup embedded the wrong binary.
      const resolved = realpathSync(args[0]);
      if (!resolved.startsWith(this.directory + sep)) {
        throw new Error(`installed hook executable ${args[0]} resolves outside the rig (${resolved})`);
      }
    }
    const sequence = ++this.sequence;
    const payload = {
      session_id: SESSION_ID, turn_id: TURN_ID, transcript_path: this.transcript,
      cwd: this.directory, hook_event_name: event, permission_mode: "default", ...extra,
    };
    const pending = join(this.directory, "pending.json");
    writeFileSync(pending, JSON.stringify({ Sequence: sequence, Args: args, Payload: payload, Label: label }));
    renameSync(pending, join(this.directory, "request.json"));
    const done = join(this.directory, `done-${sequence}`);
    await expect.poll(() => existsSync(done), { timeout: 12_000 }).toBe(true);
    expect(readFileSync(done, "utf8")).toBe("ok");
  }

  async askAsync(): Promise<void> {
    this.record("response_item", { type: "function_call", name: "request_user_input_async", call_id: QUESTION_CALL, arguments: JSON.stringify({ questions: QUESTIONS }) });
    await this.fire("PreToolUse", "Submitting a question", { tool_name: "request_user_input_async", tool_use_id: QUESTION_CALL, tool_input: { questions: QUESTIONS } });
    this.record("event_msg", { type: "item_completed", turn_id: TURN_ID, item: { type: "AgentMessage", id: QUESTION_CALL, delivery: "async", questions: QUESTIONS } });
    this.record("response_item", { type: "function_call_output", call_id: QUESTION_CALL, output: '{"accepted":true}' });
    await this.fire("PostToolUse", "Question pending: red or blue?", { tool_name: "request_user_input_async", tool_use_id: QUESTION_CALL, tool_input: { questions: QUESTIONS }, tool_response: '{"accepted":true}' });
  }

  async answerAsync(): Promise<void> {
    const prompt = `<send_user_message_question_reply>\n${JSON.stringify([{ answer: "Red", question: QUESTIONS[0].title, questionItemId: JSON.stringify(["request_user_input_async", QUESTION_CALL, 0]) }])}\n</send_user_message_question_reply>`;
    this.record("response_item", { type: "message", role: "user", content: [{ type: "input_text", text: prompt }] });
    await this.fire("UserPromptSubmit", "Question answered; work resumes", { prompt });
  }

  async steerWhileQuestionPending(): Promise<void> {
    const prompt = "Continue checking the implementation while I consider the question.";
    this.record("response_item", { type: "message", role: "user", content: [{ type: "input_text", text: prompt }] });
    await this.fire("UserPromptSubmit", "Unrelated follow-up; question still pending", { prompt });
  }

  async askBlocking(): Promise<void> {
    this.record("response_item", { type: "function_call", name: "request_user_input", call_id: QUESTION_CALL, arguments: JSON.stringify({ questions: QUESTIONS }) });
    await this.fire("PreToolUse", "Blocking question pending: red or blue?", { tool_name: "request_user_input", tool_use_id: QUESTION_CALL, tool_input: { questions: QUESTIONS } });
  }

  async answerBlocking(): Promise<void> {
    this.record("response_item", { type: "function_call_output", call_id: QUESTION_CALL, output: '{"answers":{"color":{"answers":["Red"]}}}' });
    await this.fire("PostToolUse", "Blocking question answered; work resumes", { tool_name: "request_user_input", tool_use_id: QUESTION_CALL });
  }
}

/** Open the real session's sidebar row on desktop or in the mobile drawer. */
export async function replayDot(page: Page, replay: HookReplay, mobile: boolean): Promise<Locator> {
  await page.goto(`/${TMUX_SERVER}/${replay.windowId.slice(1)}`);
  await expect(page.getByRole("button", { name: "Toggle navigation" })).toBeVisible({ timeout: READY_TIMEOUT });
  if (mobile) await page.getByRole("button", { name: "Toggle navigation" }).click();
  const nav = page.getByRole("navigation", { name: "Groups" });
  const dot = nav.locator(`[data-window-id="${replay.windowId}"] [role="img"]`).first();
  await expect(dot).toBeVisible({ timeout: READY_TIMEOUT });
  return dot;
}

/** Checks the real SSE-rendered execution matrix badge and CSS animation. */
export async function expectReplayState(dot: Locator, state: State): Promise<void> {
  const expectedExecution = state === "active" ? "working" : state;
  await expect.poll(() => dot.evaluate((element) => {
    const matrix = element.querySelector('[data-testid="status-matrix"]');
    return matrix?.getAttribute("data-execution") ?? element.getAttribute("data-execution");
  }), { timeout: READY_TIMEOUT }).toBe(expectedExecution);
  await expect.poll(() => dot.evaluate((element, expectedState) => {
    if (expectedState === "waiting") {
      const hi = element.querySelector(".rk-dm-wait-hi");
      return hi ? getComputedStyle(hi).animationName : "none";
    }
    if (expectedState === "active") {
      const work = element.querySelector(".rk-dm-work");
      return work ? getComputedStyle(work).animationName : "none";
    }
    return "none";
  }, state), { timeout: READY_TIMEOUT }).toBe(
    state === "waiting" ? "rk-dm-wait-hi" : state === "active" ? "rk-dm-work" : "none",
  );
}
