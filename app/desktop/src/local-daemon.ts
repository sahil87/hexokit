/**
 * Local-daemon pure logic — rk binary candidate resolution, GUI-PATH
 * augmentation, daemon-status/menu decisions, `rk --version` output parsing,
 * session-count parsing, and rk-invocation error classification. (The
 * per-platform "This Mac"/"This Machine" heading lives inline in welcome.ts,
 * which is deliberately import-free.)
 *
 * Deliberately electron-free (the `hosts.ts` / `window-open.ts` precedent):
 * filesystem access is injected (`exists` predicate) so the module is fully
 * covered by the sibling `local-daemon.test.ts` under plain `node --test`.
 *
 * The impure glue — execFile invocations, health pings, IPC — lives in
 * `main.ts`. The posture is a standing constraint: the shell runs `rk` ONLY
 * for explicit user-initiated actions (`rk daemon` start/stop/restart, the
 * Restart-to-Update menu click's `rk desktop update`) and read-only detection
 * (`rk url`, `rk --version`, `rk daemon status --json`, `rk desktop status`);
 * it never auto-starts the daemon and never auto-updates itself
 * (Constitution VI — viewer shell).
 */

import { posix } from "node:path";

/** Detection result shape returned over the `daemon:status` channel. */
export type DaemonStatus =
  | { installed: false }
  | {
      installed: true;
      state: "stopped" | "wedged";
      /** From `rk --version`, without the leading "v"; null when unparseable. */
      version: string | null;
      /** Config-derived local origin from `rk url` (never hardcoded). */
      origin: string;
    }
  | {
      installed: true;
      state: "running";
      version: string | null;
      origin: string;
      /** Hostname the health ping returned (names the auto-registered entry). */
      hostname: string;
      /** From `GET {origin}/api/sessions`; null when the fetch/parse failed. */
      sessions: number | null;
    };

export type DaemonAction = "start" | "restart" | "restart-full" | "stop";

/** Menu-relevant projection of the detected daemon state. */
export interface DaemonMenuInfo {
  state: "running" | "stopped" | "wedged";
  /** Bare version from `rk --version`; null when unparseable. */
  version: string | null;
  /** Explicit lifecycle action currently running, if any. */
  action: DaemonAction | null;
}

export interface DaemonMenuItemModel {
  label: string;
  enabled: boolean;
}

export interface DaemonMenuModel {
  statusLabel: string;
  start: DaemonMenuItemModel;
  restart: DaemonMenuItemModel;
  restartFull: DaemonMenuItemModel;
  stop: DaemonMenuItemModel;
}

/**
 * Pure Daemon menu decision. An action in flight overlays the
 * detected state: its item gets progress copy and every lifecycle verb is
 * disabled until the action settles.
 */
export function daemonMenuModel(info: DaemonMenuInfo): DaemonMenuModel {
  const status =
    info.state === "running"
      ? "● running"
      : info.state === "wedged"
        ? "◐ not responding"
        : "○ stopped";
  const versionSuffix = info.version !== null ? ` · v${info.version}` : "";
  const start = { label: info.action === "start" ? "Starting…" : "Start", enabled: false };
  const restart = {
    label: info.action === "restart" ? "Restarting…" : "Restart",
    enabled: false,
  };
  const restartFull = {
    label: info.action === "restart-full" ? "Restarting (full)…" : "Restart Full",
    enabled: false,
  };
  const stop = { label: info.action === "stop" ? "Stopping…" : "Stop", enabled: false };
  if (info.action === null) {
    start.enabled = info.state === "stopped";
    restart.enabled = true;
    restartFull.enabled = true;
    stop.enabled = info.state !== "stopped";
  }
  return { statusLabel: `${status}${versionSuffix}`, start, restart, restartFull, stop };
}

/** The environment variables that relocate shll's managed root. */
export interface ShllEnv {
  SHLL_HOME?: string | undefined;
  XDG_DATA_HOME?: string | undefined;
}

/**
 * The bin directory of shll's managed installs. Must match shll's own
 * resolution order (`ManagedHomeWithEnv` in sahil87/shll): `$SHLL_HOME`, then
 * `$XDG_DATA_HOME/shll`, then `~/.local/share/shll`. Null where shll has no
 * installs.
 */
export function shllBinDir(platform: string, env: ShllEnv, homeDir: string): string | null {
  if (platform !== "darwin" && platform !== "linux") return null;
  const shllHome = env.SHLL_HOME?.trim();
  if (shllHome) return posix.join(shllHome, "bin");
  const dataHome = env.XDG_DATA_HOME?.trim();
  if (dataHome) return posix.join(dataHome, "shll", "bin");
  return posix.join(homeDir, ".local", "share", "shll", "bin");
}

/**
 * Per-platform brew bin directories. Windows has no rk daemon/tmux
 * concept — no dirs, local section suppressed.
 */
function brewBinDirs(platform: string): string[] {
  switch (platform) {
    case "darwin":
      return ["/opt/homebrew/bin", "/usr/local/bin"];
    case "linux":
      return ["/home/linuxbrew/.linuxbrew/bin", "/usr/local/bin"];
    default:
      return [];
  }
}

/**
 * Fixed rk binary candidates per platform, checked BEFORE any PATH lookup:
 * GUI-launched Electron does not inherit the login-shell PATH on macOS (it
 * gets `/usr/bin:/bin:…`), so neither a shll-managed nor a Homebrew-installed
 * `rk` resolves via PATH there. Linux GUI sessions have the same trap. shll
 * comes first: a Homebrew copy beside it is a leftover of the older install.
 */
export function rkCandidatePaths(platform: string, shllBin: string | null): string[] {
  const dirs = brewBinDirs(platform);
  return (shllBin === null ? dirs : [shllBin, ...dirs]).map((dir) => `${dir}/rk`);
}

/**
 * Add shll's and the platform's brew bin dirs to a PATH when missing — the spawn-site
 * half of the GUI PATH trap: resolving the rk BINARY via `rkCandidatePaths`
 * is not enough, because the spawned rk inherits Electron's GUI PATH
 * (`/usr/bin:/bin:…` on macOS) and its own `exec.LookPath("tmux")` then
 * fails. `main.ts` `runRk` passes the augmented PATH as an env override, and
 * the tmux server tree started by `rk daemon start` inherits it wholesale.
 * The brew dirs are appended so they never shadow system binaries. shll's dir
 * is prepended: it holds only the toolkit's own commands, and its managed
 * tmux must win over a system or Homebrew one.
 * Dirs already present are not duplicated; win32/unknown platforms (and a
 * PATH that already carries every dir) pass through unchanged.
 */
export function augmentPath(
  platform: string,
  currentPath: string | undefined,
  shllBin: string | null,
): string {
  const path = currentPath ?? "";
  const present = new Set(path.split(":").filter((p) => p !== ""));
  const before = shllBin !== null && !present.has(shllBin) ? [shllBin] : [];
  const after = brewBinDirs(platform).filter((dir) => !present.has(dir));
  if (path === "") return [...before, ...after].join(":");
  // Reuse an existing trailing separator rather than doubling it — "::" is an
  // empty PATH segment, which POSIX resolves as the current directory.
  const base = after.length > 0 && path.endsWith(":") ? path.slice(0, -1) : path;
  return [...before, base, ...after].join(":");
}

/**
 * Resolve the rk binary: first existing fixed candidate, else the bare "rk"
 * PATH fallback (whose absence surfaces as ENOENT at invocation time — the
 * not-installed signal).
 */
export function resolveRkBinary(
  candidates: string[],
  exists: (path: string) => boolean,
): string {
  return candidates.find((candidate) => exists(candidate)) ?? "rk";
}

/**
 * Parse `rk --version` output ("run-kit version v3.12.7") to the bare version
 * ("3.12.7"). Returns null on anything unrecognizable — callers omit the
 * version fragment rather than erroring (it is cosmetic).
 */
export function parseRkVersion(output: string): string | null {
  const match = /\bv?(\d+\.\d+\.\d+[^\s]*)/.exec(output);
  return match ? match[1] : null;
}

/**
 * Parse the `GET /api/sessions` response body to a session count. The
 * endpoint returns a JSON array of sessions; anything else is null (the
 * detail line degrades to the origin alone — never an error state).
 */
export function parseSessionCount(body: unknown): number | null {
  return Array.isArray(body) ? body.length : null;
}

/**
 * Parse the read-only `rk daemon status --json` running bit. Current rk wraps
 * the report in an envelope (`{"ok":true,"result":{daemon:…,port:…}}` /
 * `{"ok":false,"error":…}`); an older rk behind a newer shell emits the bare
 * report (`{"daemon":{…},"port":{…}}`). The envelope form is detected by a
 * boolean `ok`; `ok:false` yields null (the daemon detail line degrades,
 * never an error state).
 */
export function parseDaemonStatusRunning(output: string): boolean | null {
  let value: unknown;
  try {
    value = JSON.parse(output);
  } catch {
    return null;
  }
  if (typeof value !== "object" || value === null) return null;
  let report: unknown = value;
  if ("ok" in value && typeof value.ok === "boolean") {
    if (!value.ok) return null;
    report = "result" in value ? value.result : undefined;
  }
  if (typeof report !== "object" || report === null || !("daemon" in report)) return null;
  const daemon = report.daemon;
  if (typeof daemon !== "object" || daemon === null || !("running" in daemon)) return null;
  return typeof daemon.running === "boolean" ? daemon.running : null;
}

/**
 * Classify an `rk daemon start` failure as "daemon already running"
 * (internal/daemon.Start() errors on a live daemon). User intent behind
 * starting is to get in, so this failure mode is already-started SUCCESS —
 * the flow proceeds to the health poll.
 */
export function isDaemonAlreadyRunning(message: string): boolean {
  return /daemon already running/i.test(message);
}

/**
 * Classify an `execFile` rejection as the timeout kill: node enforces the
 * `timeout` option by SIGTERM-killing the child, which surfaces as
 * `signal: "SIGTERM"` with `code: null` (a normal failure carries an exit
 * code and no signal; ENOENT carries the string code "ENOENT"). The
 * raw-callback `execFile` form attaches no `stderr` to the error — unlike
 * the promisified one — so without an explicit branch a timeout surfaces as
 * node's generic "Command failed: /abs/path/rk …" message: a leaked binary
 * path saying nothing about time.
 */
export function isExecTimeout(err: unknown): boolean {
  if (typeof err !== "object" || err === null) return false;
  const signal = "signal" in err ? err.signal : undefined;
  const code = "code" in err ? err.code : undefined;
  return signal === "SIGTERM" && code === null;
}

/** The launchd-spawn flag of `rk daemon start|restart`; macOS only. */
export const VIA_LAUNCHD_FLAG = "--via-launchd";

/**
 * Args for the explicit daemon lifecycle verbs. On macOS the shell asks rk to
 * spawn the daemon through launchd, so the daemon, its tmux server and every
 * agent land in a launchd-owned resource coalition instead of the app's (the
 * Energy tab otherwise bills agent CPU to HexoKit). The flag is only added
 * when the installed rk advertises it in the verb's `--help` — an older rk
 * rejects unknown flags — so a missing or unreadable help text (`null`) and
 * every other platform get today's args unchanged.
 */
export function daemonActionArgs(
  action: Exclude<DaemonAction, "stop">,
  platform: string,
  helpText: string | null,
): string[] {
  const args =
    action === "start"
      ? ["daemon", "start"]
      : action === "restart"
        ? ["daemon", "restart"]
        : ["daemon", "restart", "--full"];
  if (platform === "darwin" && helpText !== null && helpAdvertisesFlag(helpText, VIA_LAUNCHD_FLAG)) {
    args.push(VIA_LAUNCHD_FLAG);
  }
  return args;
}

function helpAdvertisesFlag(helpText: string, flag: string): boolean {
  return new RegExp(`(^|[^A-Za-z0-9-])${flag}(?![A-Za-z0-9-])`).test(helpText);
}

function userFacingRkCommand(args: string[]): string {
  const visibleArgs = args.filter((arg) => arg !== "--full" && arg !== VIA_LAUNCHD_FLAG);
  return visibleArgs.length === 0 ? "xk" : `xk ${visibleArgs.join(" ")}`;
}

function reportsUnsupportedFullFlag(message: string): boolean {
  if (!message.includes("--full")) return false;
  return (
    /\b(?:unknown|unrecognized|unsupported|invalid|unexpected)\s+(?:flag|option|argument)\b[^\n]*--full\b/i.test(message) ||
    /\bflag provided but not defined\b[^\n]*--full\b/i.test(message) ||
    /\b(?:flag|option|argument)\b[^\n]*--full\b[^\n]*\bnot (?:defined|recognized|supported)\b/i.test(message)
  );
}

function sanitizeRkFailureText(message: string, binary: string): string {
  let safe = message.trim();
  if (binary !== "xk") safe = safe.split(binary).join("xk");
  safe = safe.replace(/(^|[^A-Za-z0-9_-])--full(?=$|[^A-Za-z0-9_-])/g, "$1");
  if (safe.includes("--full")) return "";
  return safe
    .split("\n")
    .map((line) => line.replace(/[ \t]{2,}/g, " ").replace(/[ \t]+`/g, "`").trimEnd())
    .join("\n")
    .trim();
}

/** The user-facing timeout message — public command label, never private flags or paths. */
export function rkTimeoutMessage(args: string[], timeoutMs: number): string {
  return `\`${userFacingRkCommand(args)}\` timed out after ${Math.round(timeoutMs / 1000)}s`;
}

/** Convert an execFile failure into text that is safe for dialogs and renderer error rows. */
export function rkInvocationErrorMessage(
  err: unknown,
  args: string[],
  timeoutMs: number,
  binary: string,
  callbackStderr?: string,
): string {
  if (isExecTimeout(err)) return rkTimeoutMessage(args, timeoutMs);
  let stderr = callbackStderr?.trim() ?? "";
  if (
    stderr === "" &&
    typeof err === "object" &&
    err !== null &&
    "stderr" in err &&
    typeof err.stderr === "string"
  ) {
    stderr = err.stderr.trim();
  }
  if (stderr !== "") {
    if (args.includes("--full") && reportsUnsupportedFullFlag(stderr)) {
      return `\`${userFacingRkCommand(args)}\` requires a newer HexoKit version; update HexoKit and try again`;
    }
    const sanitized = sanitizeRkFailureText(stderr, binary);
    if (sanitized !== "") return sanitized;
  }
  return `\`${userFacingRkCommand(args)}\` failed`;
}
