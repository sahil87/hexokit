import type { OperatorNote, ProjectSession } from "@/types";
import { narrowTailscaleSignal, type TailscaleSignal } from "@/lib/tailscale-signal";

export type { ProjectSession };

/** Append ?server= to a URL (handles existing query params). */
function withServer(url: string, server: string): string {
  const sep = url.includes("?") ? "&" : "?";
  return `${url}${sep}server=${encodeURIComponent(server)}`;
}

/** In-flight GET request deduplication map. */
const inFlight = new Map<string, Promise<Response>>();

/** Deduplicate concurrent GET requests to the same URL. Non-GET requests pass through. */
export async function deduplicatedFetch(url: string, init?: RequestInit): Promise<Response> {
  const method = init?.method?.toUpperCase() ?? "GET";
  if (method !== "GET") return fetch(url, init);

  const existing = inFlight.get(url);
  if (existing) return existing.then(r => r.clone());

  const promise = fetch(url, init).finally(() => inFlight.delete(url));
  inFlight.set(url, promise);
  return promise.then(r => r.clone());
}

export class ApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code?: string,
    public readonly windowId?: string,
    public readonly field?: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

/** Throw an error from a JSON error response, falling back to status text. */
export async function throwOnError(res: Response): Promise<never> {
  const data: unknown = await res.json().catch(() => null);
  let message = `Request failed: ${res.status}`;
  let code: string | undefined;
  let windowId: string | undefined;
  let field: string | undefined;
  if (typeof data === "object" && data !== null) {
    if ("error" in data && typeof data.error === "string") message = data.error;
    if ("code" in data && typeof data.code === "string") code = data.code;
    if ("windowId" in data && typeof data.windowId === "string") windowId = data.windowId;
    if ("field" in data && typeof data.field === "string") field = data.field;
  }
  throw new ApiError(message, res.status, code, windowId, field);
}

export interface HealthResponse {
  status: string;
  hostname: string;
  /** Optional SSH alias (the ssh_host setting) remote clients use to reach this
   *  host. Feeds the Open button's editor ssh-remote deeplinks (used verbatim
   *  when set); absent when unset (remote clients then derive
   *  `${sshUser}@${location.hostname}`). */
  sshHost?: string;
  /** The username the daemon runs as (os/user.Current, derived server-side).
   *  Composes the derived deeplink host when ssh_host is unset; absent
   *  when the lookup failed (the `user@` prefix is omitted then). */
  sshUser?: string;
  /** The daemon's operating system (`runtime.GOOS`: darwin, linux, windows),
   *  derived server-side; absent on older daemons. */
  os?: string;
  /** Optional instance display-name override (settings.yaml `instance_name`).
   *  Display surfaces prefer it over `hostname`; absent when unset. The real
   *  hostname stays authoritative for the accent hash and SSH deeplinks. */
  instanceName?: string;
  /** Optional canonical HTTPS URL (tsnet ready URL or host tailscale serve URL). */
  canonicalUrl?: string;
  /** Daemon version string when reported. */
  version?: string;
  /** Configured host color (`instance_color` setting) when set. */
  instanceColor?: string;
  /** The daemon's startup-bound listen port. Always emitted by current
   *  daemons; optional here so an older/unexpected response degrades rather
   *  than throws (the native web tile derives its loopback origin from it). */
  tunnel?: number;
}

export async function getHealth(): Promise<HealthResponse> {
  const res = await deduplicatedFetch("/api/health");
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** The backend's autostart report (`autostart.Status`, snake_case JSON tags),
 *  narrowed to the fields clients read. */
export interface DaemonAutostartStatus {
  /** `linux` / `darwin` — the backend that answered. */
  platform?: string;
  name?: string;
  registered: boolean;
  enabled: boolean;
  starts_at: string;
  linger?: boolean;
  stale: boolean;
  hints?: string[];
}

/** GET/POST /api/daemon/autostart. `summary` is the daemon's one-line state
 *  string (the same text `xk doctor` prints); `supported: false` carries
 *  `error` instead of `status`. */
export interface DaemonAutostartResponse {
  supported: boolean;
  summary: string;
  status?: DaemonAutostartStatus;
  error?: string;
}

export async function getDaemonAutostart(): Promise<DaemonAutostartResponse> {
  const res = await deduplicatedFetch("/api/daemon/autostart");
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function setDaemonAutostart(enabled: boolean): Promise<DaemonAutostartResponse> {
  const res = await fetch("/api/daemon/autostart", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ enabled }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** One host-detected launch target from GET /api/open-apps (wt registry).
 *  `default` is wt's detected-default marker (absent unless true). */
export interface OpenApp {
  id: string;
  label: string;
  kind?: string;
  default?: boolean;
}

/**
 * Fetch the host app registry for the Open button's "on host" section.
 * Fail-silent end to end (mirrors the server's own degradation): any network
 * error, non-200, or non-array body resolves to `[]` — an absent/old wt on
 * the host must never surface as a client error.
 */
export async function getOpenApps(): Promise<OpenApp[]> {
  try {
    const res = await deduplicatedFetch("/api/open-apps");
    if (!res.ok) return [];
    const body: unknown = await res.json();
    return Array.isArray(body) ? (body as OpenApp[]) : [];
  } catch {
    return [];
  }
}

/**
 * Launch a host app on a folder via POST /api/open. `path` must be a
 * server-derived pane cwd / worktree path — the backend validates it against
 * live tmux state and rejects anything else.
 */
export async function openInApp(
  server: string,
  path: string,
  app: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/open", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ path, app }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function getSessions(server: string): Promise<ProjectSession[]> {
  const res = await deduplicatedFetch(withServer("/api/sessions", server));
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function setSessionOrder(server: string, order: string[]): Promise<void> {
  const res = await fetch(withServer("/api/sessions/order", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ order }),
  });
  if (!res.ok) await throwOnError(res);
}

export async function createSession(
  server: string,
  name: string,
  cwd?: string,
): Promise<{ ok: boolean }> {
  const body: Record<string, string> = { name };
  if (cwd) body.cwd = cwd;
  const res = await fetch(withServer("/api/sessions", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function renameSession(
  server: string,
  session: string,
  name: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/sessions/${encodeURIComponent(session)}/rename`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** The deterministic order keys the sort-windows verb accepts (backend allowlist). */
export type SortWindowsBy = "status" | "created" | "name";

/** The applied window-ID order + how many moves it took. */
export interface SortWindowsResult {
  order: string[];
  moved: number;
}

export async function sortSessionWindows(
  server: string,
  session: string,
  by: SortWindowsBy[],
): Promise<SortWindowsResult> {
  const res = await fetch(
    withServer(`/api/sessions/${encodeURIComponent(session)}/sort-windows`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ by }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function killSession(server: string, session: string): Promise<{ ok: boolean }> {
  const res = await fetch(withServer(`/api/sessions/${encodeURIComponent(session)}/kill`, server), {
    method: "POST",
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function createWindow(
  server: string,
  session: string,
  name?: string,
  cwd?: string,
  webUrl?: string,
  detached = false,
): Promise<{ ok: boolean; windowId?: string }> {
  // `name` is optional: omitting it (or passing an empty string) tells the
  // backend to let tmux auto-name the window to its folder basename via
  // automatic-rename-format. Explicit names (renames, iframe windows) are
  // still sent. Matches the existing omit-when-absent handling for cwd/webUrl.
  const body: Record<string, unknown> = {};
  if (name) body.name = name;
  if (cwd) body.cwd = cwd;
  // The web arm: a URL creates an iframe window pointed at it. The backend
  // keeps these body field names this release (the options write is its job).
  if (webUrl) {
    body.rkType = "iframe";
    body.rkUrl = webUrl;
  }
  if (detached) body.detached = true;
  const res = await fetch(withServer(`/api/sessions/${encodeURIComponent(session)}/windows`, server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- Recently-closed windows (the per-server kill-seam record ring) ---

/** One pane of a closed window's kill-time capture. */
export interface ClosedWindowPane {
  id: string;
  index: number;
  cwd?: string;
  command?: string;
  active?: boolean;
}

/** One entry on a server's recently-closed ring: the window as captured before
 *  the kill, plus any agent identity the active pane carried. The frontend
 *  reads only `window.name`, `session`, and the agent session identity pair —
 *  the rest round-trips to the reopen/resume routes untouched. */
export interface ClosedWindow {
  id: string;
  /** RFC3339 kill timestamp. */
  closedAt: string;
  server: string;
  session: string;
  window: {
    index: number;
    id: string;
    name: string;
    active?: boolean;
    layout?: string;
    color?: string;
    rkLayout?: string;
    webTabs?: string[];
    webRoots?: string[];
    webActive?: number;
    codeRoot?: string;
    marker?: string;
    flair?: string;
    role?: string;
    note?: string;
    panes: ClosedWindowPane[];
  };
  /** Agent session identity of the active pane at kill time. Absent when the
   *  window carried none. */
  agentProvider?: string;
  agentRef?: string;
}

export async function killWindow(
  server: string,
  windowId: string,
): Promise<{ ok: boolean; closed?: ClosedWindow }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/kill`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** List a server's recently-closed ring, newest-first. */
export async function listClosedWindows(server: string): Promise<ClosedWindow[]> {
  const res = await deduplicatedFetch(withServer("/api/windows/closed", server));
  if (!res.ok) await throwOnError(res);
  const data = (await res.json()) as { closed?: ClosedWindow[] };
  return data.closed ?? [];
}

/** Reopen a closed record as a fresh-shell window (same session/name/cwd/
 *  options). Returns the riff-shaped spawn result so the caller navigates as
 *  it does after a fork. Throws an HttpError carrying the status: 409 names
 *  the vanished owning session (the record is dropped server-side), 404 an
 *  unknown record id. */
export async function reopenClosedWindow(
  server: string,
  id: string,
): Promise<RiffSpawnResult> {
  const res = await fetch(
    withServer(`/api/windows/closed/${encodeURIComponent(id)}/reopen`, server),
    { method: "POST" },
  );
  if (!res.ok) {
    const data = await res.json().catch(() => ({}));
    throw new HttpError(res.status, (data as { error?: string }).error ?? `Request failed: ${res.status}`);
  }
  return res.json();
}

/** Drop a closed record without reopening it (toast dismissed, resume
 *  declined). Idempotent by contract; callers tolerate a 404. */
export async function dismissClosedWindow(
  server: string,
  id: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/closed/${encodeURIComponent(id)}/dismiss`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Resume the record's captured agent into a NEW window, replacing the
 *  just-reopened fresh-shell window (`replaceWindowId`, killed server-side).
 *  Throws on a non-ok response: 400 for a non-repo cwd, 404 when the record
 *  carries no resolvable claude agent ref. */
export async function resumeClosedWindow(
  server: string,
  id: string,
  replaceWindowId: string,
): Promise<RiffSpawnResult> {
  const res = await fetch(
    withServer(`/api/windows/closed/${encodeURIComponent(id)}/resume`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ replaceWindowId }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function moveWindow(
  server: string,
  windowId: string,
  targetIndex: number,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/move`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ targetIndex }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function moveWindowsBefore(
  server: string,
  windowIds: string[],
  beforeWindowId: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/windows/move-block", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ windowIds, beforeWindowId }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function moveWindowToSession(
  server: string,
  windowId: string,
  targetSession: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/move-to-session`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ targetSession }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function fitWindow(
  server: string,
  windowId: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/fit`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function renameWindow(
  server: string,
  windowId: string,
  name: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/rename`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** An HTTP error carrying the response status, so callers can branch on it. */
export class HttpError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = "HttpError";
    this.status = status;
  }
}

export type WindowSendMode = "submit" | "insert-line" | "raw" | "enter";

/**
 * Carries compose intent only: `mode` selects the server-side injection
 * strategy, and the server re-resolves the window's active pane per request —
 * or, with `target: "agent"` (selection broadcast / quake operator compose),
 * the window's AGENT pane via the @rk_pane_agent_session rollup, failing
 * closed (404) when no pane carries an agent session. `opts.append` allows
 * `target: "agent"` interactive human compose (quake drawer) to append onto
 * existing composer drafts while default active-pane compose always allows
 * appending. Non-OK responses become `ApiError`s whose `code` separates
 * staged-but-unsent text from an unconfirmed submit because those outcomes
 * require opposite resend advice.
 */
export async function sendToWindow(
  server: string,
  windowId: string,
  text: string,
  mode: WindowSendMode,
  target?: "agent",
  opts?: { append?: boolean },
): Promise<{ ok: boolean }> {
  const body: {
    text: string;
    mode: WindowSendMode;
    target?: "agent";
    append?: boolean;
  } = { text, mode };
  if (target === "agent") body.target = target;
  if (opts?.append) body.append = true;
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/send`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * Hand the server's operator window a templated work item ABOUT the subject
 * window (`windowId`) — the operator actuation seam's one consumer-facing
 * call. The body carries the closed-set
 * template id plus, when non-empty, the user's `text` (admitted only on
 * templates the backend declares acceptsText — e.g. the user-message chat
 * template, which wraps it in a server-derived source envelope; chat templates
 * also skip the busy gate and the queue, so they never resolve a queued
 * outcome). Every other prompt fact is derived server-side; busy non-chat
 * requests resolve as a queued outcome; `throwOnError` keeps structured
 * validation, queue-full, and delivery errors on the throwing path. The
 * eventual result (e.g. a rename) arrives via the normal SSE derive tick.
 */
export async function sendOperatorRequest(
  server: string,
  windowId: string,
  template: string,
  text?: string,
): Promise<OperatorRequestResult> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/operator-request`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(text ? { template, text } : { template }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return parseOperatorRequestResult(res);
}

export type OperatorRequestResult =
  | { outcome: "delivered" }
  | { outcome: "queued" };

function isQueuedOperatorResponse(value: unknown): value is { queued: true } {
  return typeof value === "object" && value !== null && "queued" in value && value.queued === true;
}

function isDeliveredOperatorResponse(value: unknown): value is { ok: true } {
  return typeof value === "object" && value !== null && "ok" in value && value.ok === true;
}

async function parseOperatorRequestResult(res: Response): Promise<OperatorRequestResult> {
  const body: unknown = await res.json();
  if (res.status === 202 && isQueuedOperatorResponse(body)) {
    return { outcome: "queued" };
  }
  if (res.status === 200 && isDeliveredOperatorResponse(body)) {
    return { outcome: "delivered" };
  }
  throw new Error("Invalid operator-request response");
}

/**
 * Server-scoped half of the operator actuation seam — the template has no
 * subject window (spawn-task, find-discussion), so the body additionally
 * carries the user's typed `text` (admitted only on templates the backend
 * declares acceptsText, capped and delimited there). Same shape as
 * sendOperatorRequest: `withServer` + `throwOnError`, with a delivered/queued
 * result for successful responses. The optional `session` scopes the
 * template's facts to one session (admitted only on templates the backend
 * declares acceptsSession; included in the body only when non-empty).
 */
export async function sendServerOperatorRequest(
  server: string,
  template: string,
  text: string,
  session?: string,
): Promise<OperatorRequestResult> {
  const res = await fetch(withServer("/api/operator-request", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(session ? { template, text, session } : { template, text }),
  });
  if (!res.ok) await throwOnError(res);
  return parseOperatorRequestResult(res);
}

/**
 * Start the server's operator via POST /api/operator/start — the daemon
 * execs its own binary as `rk operator -L <server> --json` and answers once
 * the receipt line parses. The optional `windowId` names the window the user
 * is viewing; the daemon derives its pane cwd server-side and passes it as
 * `--dir`, so the operator starts where the user is. A 409 with code
 * `operator_exists` (an operator appeared between the UI's pre-check and the
 * launch) rejects as an ApiError carrying `code` and `windowId` so callers
 * can treat it as success and navigate to the reported window.
 */
export type OperatorStartResult = { windowId: string; server: string };

export async function startOperator(
  server: string,
  target?: string | { window?: string; dir?: string },
): Promise<OperatorStartResult> {
  const body: Record<string, string> = {};
  if (typeof target === "string") {
    if (target) body.window = target;
  } else if (target) {
    if (target.window) body.window = target.window;
    if (target.dir) body.dir = target.dir;
  }
  const res = await fetch(withServer("/api/operator/start", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export type ChatExportFormat = "md" | "tar.gz";

export interface WindowChatExportResult {
  blob: Blob;
  exportId: string | null;
}

/**
 * Snapshot and download the window's agent chat conversation via
 * POST /api/windows/{windowId}/chat-export as Markdown or a portable .tar.gz
 * bundle, returning the downloaded Blob and minted X-Gig-Export-Id header.
 */
export async function exportWindowChat(
  server: string,
  windowId: string,
  format: ChatExportFormat,
): Promise<WindowChatExportResult> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/chat-export`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ format }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return {
    blob: await res.blob(),
    exportId: res.headers.get("X-Gig-Export-Id"),
  };
}

/** The typed result of the code-workspace derivation GET. `no-root` is the
 *  409 shape (the window's `@rk_win_code_root` read empty at request time) —
 *  a resolved status the caller re-drives on the next payload change, never a
 *  throw. */
export type CodeWorkspaceResult =
  | { status: "ok"; path: string; root: string }
  | { status: "no-root" };

/**
 * Derive (on demand) the window's tab-keyed `.code-workspace` file and return
 * its path: GET /api/windows/{windowId}/code-workspace. The handler is the
 * single writer of workspace files, so this read-shaped GET fires only when a
 * code tile is about to mount (or after an editor-initiated folder
 * navigation). A 409 resolves to `{ status: "no-root" }`; every other non-ok
 * response throws as usual.
 */
export async function fetchCodeWorkspace(
  server: string,
  windowId: string,
): Promise<CodeWorkspaceResult> {
  const res = await deduplicatedFetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/code-workspace`, server),
  );
  if (res.status === 409) return { status: "no-root" };
  if (!res.ok) await throwOnError(res);
  const data = (await res.json()) as { path?: string; root?: string };
  if (!data.path || !data.root) {
    throw new Error("Invalid code-workspace response: missing path/root");
  }
  return { status: "ok", path: data.path, root: data.root };
}

/** The typed result of the code-bridge status GET. `unavailable` covers any
 *  non-2xx (including an old backend's 404) and any thrown fetch/parse error —
 *  the first-boot rescue reads it as "not installed" and fails closed. */
export type CodeBridgeResult =
  | { status: "ok"; installed: boolean; startedAt: string; emptyBootAt: string }
  | { status: "unavailable" };

/**
 * Read the window's code-bridge status: GET
 * /api/windows/{windowId}/code-bridge. Issued at the decision points of a
 * code-tile mount generation (baseline at src adoption, verdict at the rescue
 * wait's expiry, plus at most one re-check). NEVER throws — the rescue
 * decision treats every failure as `{ status: "unavailable" }`, so a caller
 * without the route (an old backend) silently disables the rescue rather than
 * erroring. `emptyBootAt` defaults to "" for an older backend that predates
 * the field.
 */
export async function fetchCodeBridge(
  server: string,
  windowId: string,
): Promise<CodeBridgeResult> {
  try {
    const res = await deduplicatedFetch(
      withServer(`/api/windows/${encodeURIComponent(windowId)}/code-bridge`, server),
    );
    if (!res.ok) return { status: "unavailable" };
    const data = (await res.json()) as {
      installed?: boolean;
      startedAt?: string;
      emptyBootAt?: string;
    };
    return {
      status: "ok",
      installed: data.installed === true,
      startedAt: typeof data.startedAt === "string" ? data.startedAt : "",
      emptyBootAt: typeof data.emptyBootAt === "string" ? data.emptyBootAt : "",
    };
  } catch {
    return { status: "unavailable" };
  }
}

export interface CodeOpenRequest {
  path: string;
  line?: number;
  col?: number;
  waitMs?: number;
}

export type CodeOpenResult =
  | { status: "ok"; resolvedPath: string; lineSupported: boolean }
  | { status: "not_found"; message: string }
  | { status: "is_directory"; resolvedPath?: string; message: string }
  | { status: "code_server_unavailable"; resolvedPath?: string; message: string }
  | { status: "bridge_not_installed"; resolvedPath?: string; message: string }
  | { status: "editor_not_ready"; resolvedPath?: string; message: string }
  | { status: "error"; message: string };

/**
 * Resolve a terminal file reference on the daemon and open it in the tab's
 * code-server editor via `rk-code-bridge`: POST /api/windows/{windowId}/code-open.
 * Maps all structured backend verdicts into a discriminated union rather than
 * throwing so callers can drive two-phase code-tile expansion cleanly.
 */
export async function openFileInCode(
  server: string,
  windowId: string,
  req: CodeOpenRequest,
): Promise<CodeOpenResult> {
  try {
    const res = await fetch(
      withServer(`/api/windows/${encodeURIComponent(windowId)}/code-open`, server),
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          path: req.path,
          ...(req.line !== undefined ? { line: req.line } : {}),
          ...(req.col !== undefined ? { col: req.col } : {}),
          ...(req.waitMs !== undefined ? { waitMs: req.waitMs } : {}),
        }),
      },
    );
    const data = (await res.json().catch(() => null)) as {
      ok?: boolean;
      resolvedPath?: string;
      lineSupported?: boolean;
      error?: string;
      code?: string;
    } | null;

    if (res.ok) {
      return {
        status: "ok",
        resolvedPath: typeof data?.resolvedPath === "string" ? data.resolvedPath : req.path,
        lineSupported: data?.lineSupported === true,
      };
    }

    const message = typeof data?.error === "string" ? data.error : `HTTP ${res.status}`;
    const resolvedPath = typeof data?.resolvedPath === "string" ? data.resolvedPath : undefined;
    switch (data?.code) {
      case "not_found":
        return { status: "not_found", message };
      case "is_directory":
        return { status: "is_directory", resolvedPath, message };
      case "code_server_unavailable":
        return { status: "code_server_unavailable", resolvedPath, message };
      case "bridge_not_installed":
        return { status: "bridge_not_installed", resolvedPath, message };
      case "editor_not_ready":
        return { status: "editor_not_ready", resolvedPath, message };
      default:
        return { status: "error", message };
    }
  } catch (err) {
    return {
      status: "error",
      message: err instanceof Error && err.message ? err.message : "Failed to open file in Code",
    };
  }
}

/**
 * The shared gui status document (`GET /api/gui/{id}`) — the same shape
 * `rk gui status --json` emits. Host-global (no server param, the
 * `/api/settings` precedent). `reason` carries the not-running explanation
 * the empty state renders verbatim; `apps` + `uptime_seconds` feed the
 * off-confirm dialog. `wm` is the window-manager stamp (`""` when bare or
 * disabled); `wm_hint` is the package-manager-aware install line, present
 * only when enabled ∧ reachable ∧ bare (the backend's omitempty) — the
 * frontend never hardcodes a package name. `locked` is the host-side
 * resolution pin (`rk gui lock`); `geometry` is the host's `gui.geometry`
 * setting — a fixed `WxH` desktop size or `auto` (follow the focused
 * viewer's tile), `""` when disabled. `human_input_ago_ms` is the age of
 * the last relayed human input, omitted when none was seen (omitempty).
 */
/** One window-manager/desktop candidate the server derived from PATH (`kind`
 *  is `session` for session starters, `wm` for bare window managers).
 *  `installed: false` marks a known-but-missing desktop (Linux only), with
 *  `hint` carrying its install line — wording only, never executed. */
export type GuiWMCandidate = {
  name: string;
  label: string;
  kind: "wm" | "session";
  installed: boolean;
  hint?: string;
};

export type GuiStatus = {
  id: string;
  enabled: boolean;
  backend: string;
  reachable: boolean;
  display: string;
  width: number;
  height: number;
  viewers: number;
  wm: string;
  locked: boolean;
  geometry: string;
  human_input_ago_ms?: number;
  wm_hint?: string;
  /** WM/desktop candidates, derived from PATH on every read and never stored;
   *  the server always serializes an array (`[]`, never null). Installed rows
   *  come first, then the known-but-missing desktops with their install hints
   *  (Linux only). Optional here only for old daemons that predate the field. */
  wm_candidates?: GuiWMCandidate[];
  socket: string;
  session: string;
  reason: string;
  apps: { name: string; count: number }[];
  uptime_seconds: number;
};

/**
 * GET /api/gui/{id} — the one-shot status read. Fires only on transitions
 * (the gui tile's unreachable flip) and dialog opens — never polled; the
 * state socket is the reachability authority.
 */
export async function fetchGuiStatus(id = "host"): Promise<GuiStatus> {
  const res = await deduplicatedFetch(`/api/gui/${encodeURIComponent(id)}`);
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * POST /api/gui/{id}/restart (kill + ensure). Resolves `{ ok: true }` on 200;
 * a 409 (`gui disabled`) resolves `{ ok: false, disabled: true }` — the empty
 * state renders "gui turned off" rather than an error toast. Every other
 * non-ok response throws as usual.
 */
export async function restartGui(
  id = "host",
): Promise<{ ok: true } | { ok: false; disabled: true }> {
  const res = await deduplicatedFetch(`/api/gui/${encodeURIComponent(id)}/restart`, {
    method: "POST",
  });
  if (res.status === 409) return { ok: false, disabled: true };
  if (!res.ok) await throwOnError(res);
  return { ok: true };
}

/**
 * POST /api/code-server/restart — the code lens empty state's restart: kill +
 * re-ensure the daemon-managed code-server (the binary is re-resolved, a
 * missing one spawns the install job). Resolves the outcome on 200; any
 * non-ok response throws with the server's error text.
 */
export type CodeServerRestartResult = { status: "started" | "installing" | "external" };

export async function restartCodeServer(): Promise<CodeServerRestartResult> {
  const res = await deduplicatedFetch("/api/code-server/restart", { method: "POST" });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * POST /api/openai-mcp/key: save (non-empty) or clear ("") the ChatGPT
 * connector's runtime API key (docs/specs/openai-mcp.md § Settings). Resolves
 * `keySet` only: the daemon never returns the key. A malformed key throws
 * with the server's validation message.
 */
export async function saveOpenAIMCPKey(key: string): Promise<{ keySet: boolean }> {
  const res = await fetch("/api/openai-mcp/key", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ key }),
  });
  if (!res.ok) await throwOnError(res);
  const body = (await res.json()) as { keySet?: unknown };
  return { keySet: body.keySet === true };
}

/**
 * POST /api/openai-mcp/restart: kill and re-ensure the connector's
 * tunnel-client. A 409 (connector off) resolves `{ok: false, off: true}`;
 * other non-ok responses throw with the server's error text.
 */
export async function restartOpenAIMCP(): Promise<{ ok: true } | { ok: false; off: true }> {
  const res = await deduplicatedFetch("/api/openai-mcp/restart", { method: "POST" });
  if (res.status === 409) return { ok: false, off: true };
  if (!res.ok) await throwOnError(res);
  return { ok: true };
}

/** The two launcher roles (spec docs/specs/gui.md § Agent verbs / § Protocol
 *  and relay — the allowlisted `POST /api/gui/{id}/launch` body). */
export type GuiLaunchApp = "terminal" | "browser";

/** The launch endpoint's parsed body: a ladder miss resolves `ok: false` with
 *  the server-built install hint (a 200 by design — the caller toasts the
 *  hint through the success path; only non-2xx throws). */
export type GuiLaunchResult =
  | { ok: true; app: GuiLaunchApp; argv0: string; pid: number }
  | { ok: false; app: GuiLaunchApp; hint: string };

/**
 * POST /api/gui/{id}/launch with body `{"app": app}`. Resolves the parsed
 * body on any 2xx — including the `ok: false` ladder-miss answer; non-2xx
 * (409 `gui disabled`/not-running, 500 start failure) throws via the shared
 * `throwOnError` path.
 */
export async function launchGuiApp(
  app: GuiLaunchApp,
  id = "host",
): Promise<GuiLaunchResult> {
  const res = await deduplicatedFetch(`/api/gui/${encodeURIComponent(id)}/launch`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ app }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * POST /api/gui/{id}/resize with body `{"geometry": geometry}` — the fixed
 * `WxH` desktop size or `auto`. Resolves the parsed 200 body (`was` is the
 * previous setting value); non-2xx (400 out-of-range, 409 disabled or not
 * running, 500 xrandr failure) throws via the shared `throwOnError` path —
 * the server's message becomes the toast.
 */
export async function resizeGui(
  geometry: string,
  id = "host",
): Promise<{ ok: true; geometry: string; was: string }> {
  const res = await deduplicatedFetch(`/api/gui/${encodeURIComponent(id)}/resize`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ geometry }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * POST /api/gui/{id}/ping with an empty body — a no-op timing endpoint: the
 * gui stats overlay times this round trip as its RTT sample. Resolves on any
 * 2xx; non-2xx throws via the shared `throwOnError` path.
 */
export async function pingGui(id = "host"): Promise<void> {
  const res = await deduplicatedFetch(`/api/gui/${encodeURIComponent(id)}/ping`, {
    method: "POST",
  });
  if (!res.ok) await throwOnError(res);
}

export async function splitWindow(
  server: string,
  windowId: string,
  horizontal: boolean,
  cwd?: string,
): Promise<{ ok: boolean; pane_id: string }> {
  const body: Record<string, unknown> = { horizontal };
  if (cwd) body.cwd = cwd;
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/split`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function closePane(
  server: string,
  windowId: string,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/close-pane`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * Partial-merge window options via the unified POST /options endpoint. Each
 * value is a string (set) or null (unset); absent keys are left untouched. The
 * server-side allowlist covers the `@rk_win_*` family (`color`, `layout`,
 * `web_<n>`, `web_active`, `code_root`, `role`, `flair`, `note`, …) plus the
 * retired write-compat keys the backend translates for one release. The whole
 * merge is applied as one atomic chained tmux invocation.
 */
export async function setWindowOptions(
  server: string,
  windowId: string,
  options: Record<string, string | null>,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/options`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ options }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- Cross-tab layout verbs (borrow/return a surface leaf between windows) ---

/** Body for POST /api/layout/borrow. `to` is the window adopting the leaf,
 *  `leaf` the address being moved (`@A/<kind>`), `tree` the adopting window's
 *  new layout tree (already containing the leaf — the server validates it and
 *  chains the current holder's tree-minus-leaf write with it). */
export type LayoutBorrowBody = {
  to: string;
  leaf: string;
  tree: string;
};

/** Body for POST /api/layout/return. `from` is the window currently holding
 *  the leaf; the server recomputes both trees from current tmux state, so the
 *  client sends no tree. A leaf not present in `from` is a 409. */
export type LayoutReturnBody = {
  from: string;
  leaf: string;
};

/** Move a surface leaf into window `to`, unholding it from its current holder
 *  in one chained server-side write. Non-2xx (400 invalid ids/tree, 409
 *  conflicts) rejects via the shared throwOnError path. */
export async function borrowLayout(
  server: string,
  body: LayoutBorrowBody,
): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/layout/borrow", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Send a held surface leaf back to its home window. Non-2xx (409 leaf not
 *  held by `from`) rejects via the shared throwOnError path. */
export async function returnLayout(
  server: string,
  body: LayoutReturnBody,
): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/layout/return", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * Append a web tab to the window's tab family via
 * POST /api/windows/{windowId}/web (201). `target` is the stored address
 * (callers pass the normalized form). A non-2xx rejects with the server's
 * `error` text verbatim — the family-cap 409 message must reach the UI.
 */
export async function addWebTab(
  server: string,
  windowId: string,
  target: string,
): Promise<{ index: number; existed: boolean; url: string }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/web`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ target }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * Remove web tab `n` (the 1-based tmux slot) via
 * POST /api/windows/{windowId}/web/{n}/remove. A non-2xx rejects with the
 * server's `error` text verbatim.
 */
export async function removeWebTab(
  server: string,
  windowId: string,
  n: number,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/web/${n}/remove`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * Select web tab `n` (the 1-based tmux slot) via
 * POST /api/windows/{windowId}/web/{n}/select. A non-2xx rejects with the
 * server's `error` text verbatim.
 */
export async function selectWebTab(
  server: string,
  windowId: string,
  n: number,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/web/${n}/select`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/**
 * Move web tab `n` (the 1-based tmux slot) to position `to` via
 * POST /api/windows/{windowId}/web/{n}/move (body {"to": m}). A non-2xx
 * rejects with the server's `error` text verbatim.
 */
export async function moveWebTab(
  server: string,
  windowId: string,
  n: number,
  to: number,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/web/${n}/move`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ to }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** The GET /api/frame-check response — the backend probe's derived verdict
 *  on whether an absolute external URL can be framed. */
export interface FrameCheckResult {
  reachable: boolean;
  embeddable: boolean;
  status: number;
  reason: string;
}

/**
 * Probe an absolute external URL for frame-refusal headers. Host-global read
 * — no `server` param (the probe targets external hosts, never a tmux
 * server). Fail-silent: a network error resolves to the unreachable shape so
 * the tile renders its connection-error state instead of throwing.
 */
export async function checkFrame(url: string): Promise<FrameCheckResult> {
  try {
    const res = await deduplicatedFetch(`/api/frame-check?url=${encodeURIComponent(url)}`);
    if (!res.ok) throw new Error(`frame-check failed: ${res.status}`);
    return res.json();
  } catch (e) {
    return {
      reachable: false,
      embeddable: false,
      status: 0,
      reason: e instanceof Error ? e.message : "frame-check request failed",
    };
  }
}

/** Per-tab client identifier and monotonic sequence sent with `selectWindow`
 *  requests so the server drops delayed out-of-order HTTP requests from this
 *  tab without affecting other viewers or changing the caller signature. */
const SELECT_CLIENT_ID =
  typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
    ? crypto.randomUUID()
    : `tab-${Math.random().toString(36).slice(2)}-${Date.now().toString(36)}`;
let nextSelectClientSeq = 0;

/** Response body of `POST /api/windows/{id}/select`. `activeWindow`,
 *  `selectRev`, and `selectEpoch` are absent on older daemons — callers treat
 *  missing fields gracefully. */
export type SelectWindowResult = {
  ok: boolean;
  activeWindow?: string;
  selectRev?: number;
  selectEpoch?: string;
  superseded?: boolean;
};

export async function selectWindow(
  server: string,
  windowId: string,
): Promise<SelectWindowResult> {
  const clientSeq = ++nextSelectClientSeq;
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/select`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ clientId: SELECT_CLIENT_ID, clientSeq }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function selectPane(
  server: string,
  windowId: string,
  paneId: string,
): Promise<{ ok: boolean; paneId?: string }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/select-pane`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ paneId }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function getDirectories(prefix: string): Promise<string[]> {
  const res = await deduplicatedFetch(`/api/directories?prefix=${encodeURIComponent(prefix)}`);
  if (!res.ok) return [];
  const data = await res.json();
  return data.directories ?? [];
}

export type WorktreeEntry = { path: string; branch: string };
export type WorktreesResponse = { repo: string; worktrees: WorktreeEntry[] };

/** The git worktrees of `path`'s repo. A non-repo folder, an invalid path, or a
 *  failed request all read as "no worktrees" — the New sheet just omits the
 *  section. */
export async function getWorktrees(path: string): Promise<WorktreesResponse> {
  const empty: WorktreesResponse = { repo: "", worktrees: [] };
  if (!path) return empty;
  const res = await deduplicatedFetch(`/api/worktrees?path=${encodeURIComponent(path)}`);
  if (!res.ok) return empty;
  const data = await res.json();
  return { repo: data.repo ?? "", worktrees: data.worktrees ?? [] };
}

export async function reloadTmuxConfig(server: string): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/tmux/reload-config", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  if (!res.ok) await throwOnError(res);
  return { ok: true };
}

export async function initTmuxConf(): Promise<{ ok: boolean }> {
  const res = await fetch("/api/tmux/init-conf", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  if (!res.ok) await throwOnError(res);
  return { ok: true };
}

/** Trigger an on-demand refresh of BOTH server-side PR pollers — the viewer-wide
 *  collector (90s cadence) and the branch→PR refresher (30s cadence). The server
 *  responds 202 immediately and runs the refreshes on a detached goroutine; the
 *  refreshed statuses arrive via the normal SSE sessions stream (~2.5s cadence),
 *  never in this response body. The server is the single frequency choke point
 *  (coalescing + a min-interval throttle), so this is safe to over-fire — any
 *  extra call is coalesced/throttled server-side and still 202s. Best-effort /
 *  fire-and-forget: callers ignore the result. Server-independent (both pollers
 *  are global). */
/** The tri-state outcome of a manual status refresh, from the 202 body:
 *  - `started`   — a new pass began; a `status-refresh` completion event will follow.
 *  - `coalesced` — a pass is already in flight; ITS completion event will follow.
 *  - `throttled` — nothing started (within the server's min-interval); NO event will come. */
export type RefreshStatusOutcome = "started" | "coalesced" | "throttled";

export async function refreshStatus(): Promise<{ status: RefreshStatusOutcome }> {
  const res = await fetch("/api/status/refresh", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  if (!res.ok) await throwOnError(res);
  // Parse the tri-state body. Default an unknown/missing/legacy value (an older
  // daemon returns the opaque {"status":"refreshing"}) to "started" so the
  // caller still spins-until-event — the safe superset behavior.
  const body = (await res.json().catch(() => ({}))) as { status?: string };
  const status =
    body.status === "coalesced" || body.status === "throttled" ? body.status : "started";
  return { status };
}

/** Where a daemon-managed job window lives: the `watch` key of
 *  the POST /api/update and /api/restart responses. `window_id` is the tmux
 *  `@N` id — the terminal route param the client navigates to. */
export type UpdateWatchTarget = { server: string; session: string; window: string; window_id: string };

/** The resolved result of an update/restart trigger. `status` is the server's
 *  verbatim status string (`"updating"` / `"restarting"` on a fresh spawn,
 *  `"already-running"` when a live job window exists — a RESOLVED result, not
 *  an error). `watch` is absent against an old daemon that predates the
 *  job-window mechanism (tolerant parse). */
export type UpdateTriggerResult = { status: string; watch?: UpdateWatchTarget };

/** Tolerant parse of the trigger response body: a missing/malformed `watch`
 *  key resolves with `watch: undefined` (old-daemon compat); a missing status
 *  resolves as "". */
function parseUpdateTriggerResult(body: unknown): UpdateTriggerResult {
  const b = (typeof body === "object" && body !== null ? body : {}) as Record<string, unknown>;
  const w = (typeof b.watch === "object" && b.watch !== null ? b.watch : {}) as Record<string, unknown>;
  const watch: UpdateWatchTarget | undefined =
    typeof w.server === "string" &&
    typeof w.session === "string" &&
    typeof w.window === "string" &&
    typeof w.window_id === "string"
      ? { server: w.server, session: w.session, window: w.window, window_id: w.window_id }
      : undefined;
  return { status: typeof b.status === "string" ? b.status : "", watch };
}

export type UpdateTriggerOptions = { allowMajor?: boolean };

/** Trigger a one-click self-upgrade of the daemon: POST /api/update. The server
 *  runs the update in a managed job window on the rk-daemon tmux server
 *  and answers 202 with a `watch` target (200 already-running
 *  when a job window is live). Best-effort from the caller's view — the ensuing
 *  daemon restart drops the SSE connection, and the reconnect's differing
 *  `version` event drives the tab reload. Rejects on a non-2xx (e.g. 409
 *  daemon-down / not-brew / no-update / major-gate) so the chip can surface
 *  the failure. Server-independent (the daemon is one process). */
export async function triggerUpdate(opts?: UpdateTriggerOptions): Promise<UpdateTriggerResult> {
  const res = await fetch("/api/update", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(opts?.allowMajor ? { allowMajor: true } : {}),
  });
  if (!res.ok) await throwOnError(res);
  return parseUpdateTriggerResult(await res.json().catch(() => ({})));
}

/** One tool's verdict from an on-demand update check: `updateAvailable` =
 *  installed < latest; `notable` = the bump crosses the tool's notify
 *  threshold. The endpoint lists only tools with a pending update. */
export type UpdateCheckTool = {
  tool: string;
  current: string;
  latest: string;
  updateAvailable: boolean;
  notable: boolean;
};

/** The parsed POST /api/updates/check response: the full per-tool verdict list,
 *  the composite dismissal key over the notable set, and the backend `source`
 *  the report self-identified (`"released"`/`"github"`; defensively `""` on an
 *  old daemon that omits it). */
export type UpdateCheckResult = { tools: UpdateCheckTool[]; key: string; source: string };

/** A validated wire row from POST /api/updates/check: the three identifying
 *  fields are verified present; the verdict flags are still optional (an old
 *  daemon omits them) and are normalized to booleans by the caller. */
type UpdateCheckWireTool = {
  tool: string;
  current: string;
  latest: string;
  updateAvailable?: boolean;
  notable?: boolean;
};

/** Run an on-demand update check: POST /api/updates/check. The default
 *  (source-less) call runs one inline `shll check-updates` pass against the
 *  released manifest (also converging the cached verdict + SSE slot the chip
 *  reads); passing `"github"` requests shll's GitHub release-tags backend
 *  (POST body `{"source":"github"}`) — a side-channel query the daemon answers
 *  without touching the cached verdict. Returns the fresh verdict synchronously
 *  (~1-2s) with the echoed report `source`. Rejects on a non-2xx (502 when the
 *  check itself fails — e.g. shll missing, or an older shll without `--source`
 *  support — or 409 on a dev build) with the server's error message, so the
 *  palette check commands can raise an honest error toast. */
export async function checkForUpdates(source?: "github"): Promise<UpdateCheckResult> {
  const res = await fetch("/api/updates/check", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(source ? { source } : {}),
  });
  if (!res.ok) await throwOnError(res);
  const body = (await res.json()) as {
    tools?: {
      tool?: string;
      current?: string;
      latest?: string;
      updateAvailable?: boolean;
      notable?: boolean;
    }[];
    key?: string;
    source?: string;
  };
  const tools: UpdateCheckTool[] = (Array.isArray(body.tools) ? body.tools : [])
    .filter(
      (t): t is UpdateCheckWireTool =>
        typeof t.tool === "string" && typeof t.current === "string" && typeof t.latest === "string",
    )
    .map((t) => ({
      tool: t.tool,
      current: t.current,
      latest: t.latest,
      updateAvailable: t.updateAvailable === true,
      notable: t.notable === true,
    }));
  return {
    tools,
    key: typeof body.key === "string" ? body.key : "",
    source: typeof body.source === "string" ? body.source : "",
  };
}

/** Force a self-upgrade regardless of the update checker's qualifying snapshot:
 *  POST /api/update with `{"force":true}`. The server skips the qualify check
 *  (but still requires a brew install) and runs the update in the managed job
 *  window, so a patch release — unreachable via the qualifying-gated
 *  `triggerUpdate()` — is installable from the web. Same result contract as
 *  `triggerUpdate()` (watch target; already-running is a resolved result).
 *  Rejects on a non-2xx (e.g. 409 not-brew). */
export async function triggerForceUpdate(opts?: UpdateTriggerOptions): Promise<UpdateTriggerResult> {
  const res = await fetch("/api/update", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(opts?.allowMajor ? { force: true, allowMajor: true } : { force: true }),
  });
  if (!res.ok) await throwOnError(res);
  return parseUpdateTriggerResult(await res.json().catch(() => ({})));
}

/** Restart the daemon: POST /api/restart. The server runs `rk daemon restart`
 *  in the managed `restart` job window (no brew requirement).
 *  Best-effort — the restart drops the SSE connection, and the reconnect's
 *  differing `boot` id drives the reload guard even when the version is
 *  unchanged. Same result contract as `triggerUpdate()`. Rejects on a non-2xx
 *  (e.g. 409 on a dev build or a down daemon). Server-independent (the daemon
 *  is one process). */
export async function triggerRestart(): Promise<UpdateTriggerResult> {
  const res = await fetch("/api/restart", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  if (!res.ok) await throwOnError(res);
  return parseUpdateTriggerResult(await res.json().catch(() => ({})));
}

export async function uploadFile(
  server: string,
  session: string,
  file: File,
  window?: string,
): Promise<{ ok: boolean; path: string }> {
  const formData = new FormData();
  formData.append("file", file);
  if (window) formData.append("window", window);

  const res = await fetch(withServer(`/api/sessions/${encodeURIComponent(session)}/upload`, server), {
    method: "POST",
    body: formData,
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- Color management ---

export async function setWindowColor(
  server: string,
  windowId: string,
  color: string | null,
): Promise<{ ok: boolean }> {
  // @rk_win_color is a color-value descriptor string ("4" / "1+3") on the
  // unified /options contract; null clears it.
  return setWindowOptions(server, windowId, {
    "@rk_win_color": color,
  });
}

/** Set (or clear) the window's left-gutter marker via the unified /options
 *  contract. `marker` uses `<mode>[:<stage>]`, with manual, auto, or blocked
 *  mode and stage 1–3; null or "" clears it. Mirrors setWindowColor. */
export async function setWindowMarker(
  server: string,
  windowId: string,
  marker: string | null,
): Promise<{ ok: boolean }> {
  return setWindowOptions(server, windowId, {
    "@rk_win_marker": marker == null || marker === "" ? "" : marker,
  });
}

/** Set (or clear) the window's role via the unified /options contract.
 *  `role` is "operator"; null OR "" clears it (the server treats an empty
 *  @rk_win_role as unset). Setting "operator" clears the role from every other
 *  window on the server (radio semantics, enforced backend-side). Mirrors
 *  setWindowMarker. */
export async function setWindowRole(
  server: string,
  windowId: string,
  role: string | null,
): Promise<{ ok: boolean }> {
  return setWindowOptions(server, windowId, {
    "@rk_win_role": role == null || role === "" ? "" : role,
  });
}

/** Set (or clear) the window's flair overlay via the unified /options
 *  contract. `flair` is one of "nyan"/"naruto"/"onepiece"; null OR "" clears
 *  it (the server treats an empty @rk_win_flair as unset). Mirrors
 *  setWindowMarker. */
export async function setWindowFlair(
  server: string,
  windowId: string,
  flair: string | null,
): Promise<{ ok: boolean }> {
  return setWindowOptions(server, windowId, {
    "@rk_win_flair": flair == null || flair === "" ? "" : flair,
  });
}

/** Set (or clear) the window's one-line status note via the unified /options
 *  contract. `note` is bare free text — the server stamps the
 *  "<unix-epoch>:" prefix at write time (server owns the clock). null OR ""
 *  clears it (the server treats an empty @rk_win_note as unset). Mirrors
 *  setWindowMarker. */
export async function setWindowNote(
  server: string,
  windowId: string,
  note: string | null,
): Promise<{ ok: boolean }> {
  return setWindowOptions(server, windowId, {
    "@rk_win_note": note == null || note === "" ? "" : note,
  });
}

export async function setSessionColor(
  server: string,
  session: string,
  color: string | null,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/sessions/${encodeURIComponent(session)}/color`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ color }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Set (or clear) the session's flair overlay. `flair` is one of
 *  "nyan"/"naruto"/"onepiece"; null/empty clears it. Mirrors setSessionColor. */
export async function setSessionFlair(
  server: string,
  session: string,
  flair: string | null,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/sessions/${encodeURIComponent(session)}/flair`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ flair }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Set (or clear) the group's agent preset (`@rk_ses_agent_preset`). `name` is a
 *  preset gig lists for the group's repo, or "none"; null clears. A 400 carries
 *  the reason (unknown preset). */
export async function setSessionAgentPreset(
  server: string,
  session: string,
  name: string | null,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/sessions/${encodeURIComponent(session)}/agent-preset`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ agent_preset: name }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Set (or clear) the workspace's agent preset (`@rk_srv_agent_preset`); `name`
 *  is a preset in gig's machine-wide list, or "none"; null clears. */
export async function setServerAgentPreset(
  server: string,
  name: string | null,
): Promise<{ ok: boolean }> {
  const res = await fetch("/api/servers/agent-preset", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: server, agent_preset: name }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Set (or clear) a tab's own agent preset (`@rk_win_agent_preset`). `name` is a
 *  preset gig lists for the tab's group repo, or "none"; null clears. */
export async function setWindowAgentPreset(
  server: string,
  windowId: string,
  name: string | null,
): Promise<{ ok: boolean }> {
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/agent-preset`, server),
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ agent_preset: name }),
    },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- Server management ---

export type ServerInfo = {
  name: string;
  sessionCount: number;
  /** Total window count across the server's sessions (summed server-side from
   *  `#{session_windows}`; group copies excluded). Optional mirroring `rank` —
   *  the backend always sends it, but test fixtures may omit it. */
  windowCount?: number;
  /** User-defined display rank (@rk_srv_rank). null/undefined when unset —
   *  unranked servers sort after ranked ones within the regular class. */
  rank?: number | null;
  /** True when the server carries the @rk_srv_ephemeral scratch mark. Optional
   *  mirroring `rank`/`windowCount` — the backend always sends it, but test
   *  fixtures may omit it. Within the regular class, ephemeral servers sort
   *  after non-ephemeral ones as a tie-break below rank. */
  ephemeral?: boolean;
  /** True when the server is kill-guarded: rk-daemon by derivation, or any
   *  server carrying the @rk_srv_protected mark. Optional mirroring `ephemeral` —
   *  the backend always sends it, but test fixtures may omit it. */
  protected?: boolean;
  /** True when the server is rk-managed: rk-daemon by derivation, or any
   *  server carrying the @rk_srv_managed provenance mark (rk-born or adopted).
   *  Optional mirroring `protected` — an old backend omitting the field must
   *  render NO external treatment, so consumers gate on `managed === false`,
   *  never on absence. */
  managed?: boolean;
  /** The workspace's agent preset (@rk_srv_agent_preset); absent when unset. */
  agent_preset?: string;
  /** Active tmux window ID ("@N") of the server's first visible session,
   *  derived server-side from ListSessions so cold switches land in a tab. */
  defaultWindowId?: string;
  /** Working directory (#{session_path}) of the server's first visible session. */
  path?: string;
};

/** The tmux server socket hosting the run-kit daemon itself (infrastructure,
 *  not a workspace). Mirrors the backend `ServerSocket` constant
 *  (app/backend/internal/daemon/daemon.go). */
export const DAEMON_SERVER = "rk-daemon";
// Mirrors backend IsTestServerName (app/backend/internal/tmux/tmux.go:1342) —
// the one frontend home of the "rk-test-" literal.
const TEST_SERVER_PREFIX = "rk-test-";

/** True for infrastructure servers (the daemon socket and any test socket),
 *  which are de-emphasized and sorted last in every server list. */
export function isInfraServer(name: string): boolean {
  return name === DAEMON_SERVER || name.startsWith(TEST_SERVER_PREFIX);
}

/** True when the server is external (not started/managed by run-kit). Gates on
 *  `managed === false` exactly — an absent field (old backend mid-deploy) is
 *  unknown, NOT external, and renders no treatment. */
export function isExternalServer(info: ServerInfo | undefined): boolean {
  return info?.managed === false;
}

/** Sort comparator: regular servers first (alphabetical), then infrastructure
 *  servers (alphabetical within their class). Plain lexicographic (not
 *  localeCompare) to mirror the backend's `sort.Strings` byte order within each
 *  class, keeping the regular-server segment byte-identical to today. */
export function compareServers(a: ServerInfo, b: ServerInfo): number {
  const ai = isInfraServer(a.name);
  const bi = isInfraServer(b.name);
  if (ai !== bi) return ai ? 1 : -1;
  return a.name < b.name ? -1 : a.name > b.name ? 1 : 0;
}

/** Rank-aware sort comparator. Effective key: (infra-class, rank, ephemeral, name).
 *
 *  Infra servers (`isInfraServer`) stay pinned last as a class and IGNORE rank
 *  and ephemeral entirely (their intra-class order is byte-alphabetical,
 *  unchanged). Within the regular class: ranked servers sort by rank
 *  ascending; a ranked server sorts before any unranked one; at equal rank
 *  (or both unranked), ephemeral servers sink below non-ephemeral ones, then
 *  byte-order name. Rank outranks ephemeral — a deliberately dragged
 *  ephemeral tile keeps its placement; scratch servers are agent-created and
 *  unranked in practice, so they still sink. This wraps `compareServers` so
 *  the infra-last + byte-order semantics (and their tests) are preserved
 *  verbatim — rank and ephemeral are secondary keys inserted only inside the
 *  regular class. An all-regular-unranked-unmarked list is byte-alphabetical,
 *  identical to `compareServers`. */
export function compareServersRanked(a: ServerInfo, b: ServerInfo): number {
  const ai = isInfraServer(a.name);
  const bi = isInfraServer(b.name);
  // Cross-class or both-infra: defer entirely to compareServers (infra ignore
  // rank/ephemeral; the class pin and byte-order intra-infra ordering are
  // unchanged).
  if (ai !== bi || (ai && bi)) return compareServers(a, b);
  // Both regular: rank is the primary key.
  const ar = a.rank ?? null;
  const br = b.rank ?? null;
  if (ar !== br) {
    if (ar === null) return 1; // unranked sorts after ranked
    if (br === null) return -1;
    return ar - br;
  }
  // Same rank (both null, or an unlikely duplicate rank): ephemeral sinks.
  const ae = a.ephemeral ?? false;
  const be = b.ephemeral ?? false;
  if (ae !== be) return ae ? 1 : -1;
  // Byte-order name.
  return a.name < b.name ? -1 : a.name > b.name ? 1 : 0;
}

export async function listServers(): Promise<ServerInfo[]> {
  const res = await deduplicatedFetch("/api/servers");
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Create a workspace. A non-empty `cwd` starts its first group in that folder
 *  (named after it); without one the backend births the legacy "0" group at $HOME. */
export async function createServer(
  name: string,
  cwd?: string,
): Promise<{ ok: boolean; group?: string; color?: string; windowId?: string }> {
  const res = await fetch("/api/servers", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(cwd ? { name, cwd } : { name }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function killServer(name: string, force = false): Promise<{ ok: boolean }> {
  const res = await fetch("/api/servers/kill", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, force }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Set or clear the @rk_srv_protected mark on a server — the Protect/Unprotect
 *  toggle. rk-daemon is rejected backend-side (400: its protection is derived,
 *  not togglable). The backend wakes the SSE hub so covered clients repaint
 *  without waiting for the safety poll. */
export async function setServerProtected(
  name: string,
  protected_: boolean,
): Promise<{ ok: boolean }> {
  const res = await fetch("/api/servers/protect", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, protected: protected_ }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Adopt an external (unmarked) server into run-kit management — the backend
 *  stamps @rk_srv_managed and sources the managed conf (rolling back the stamp
 *  when the reload fails). Idempotent: an already-managed target returns 200
 *  {"status":"already-managed"}; there is no un-adopt verb. The backend wakes
 *  the SSE hub so covered clients repaint without waiting for the safety
 *  poll. */
export async function adoptServer(name: string): Promise<{ status: string }> {
  const res = await fetch("/api/servers/adopt", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Persist the user-defined server display order. The backend writes rank i to
 *  the i-th listed server and broadcasts a server-global `event: server-order`.
 *  Server-independent (like listServers/createServer/killServer) — the order
 *  spans the whole /api/servers list, not one server. */
export async function setServerOrder(order: string[]): Promise<void> {
  const res = await fetch("/api/servers/order", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ order }),
  });
  if (!res.ok) await throwOnError(res);
}

// --- Host recovery (reboot-orphaned snapshot offers) ---

/** One captured agent conversation inside a recovery offer window. */
export type RecoveryOfferAgentSession = {
  cli: string;
  ref: string;
  resumable: boolean;
};

/** One recorded window inside a recovery offer's stored layout tree. */
export type RecoveryWindow = {
  index: number;
  name: string;
  paneCount: number;
  /** Former per-pane commands — display-only; restore semantics are server-side. */
  commands: string[];
  /** Captured @rk_pane_agent_session references in pane-index order. */
  agentSessions?: RecoveryOfferAgentSession[];
  /** True when any recorded pane has a resumable agent session (or, on legacy
   *  snapshots without agentSessions, a resumable former command). */
  resumable: boolean;
};

/** One recorded session inside a recovery offer. `color` is the raw
 *  @rk_ses_color descriptor ("4" / "1+3"), absent when unset. */
export type RecoverySession = {
  name: string;
  color?: string;
  windows: RecoveryWindow[];
};

/** A restorable snapshot offer: a server in the pre-shutdown active cohort
 *  whose socket is not currently running. Carries the full layout tree
 *  inline so the row expansion needs no second request. */
export type RecoveryOffer = {
  server: string;
  /** RFC3339 snapshot timestamp — fallback when `shutdownAt` is absent. */
  takenAt: string;
  /** RFC3339 pre-shutdown timestamp from `.last-shutdown.json`. */
  shutdownAt?: string;
  sessionCount: number;
  windowCount: number;
  /** Count of panes with a resumable captured agent session. */
  resumableCount?: number;
  sessions: RecoverySession[];
};

export type RecoveryRestoredWindow = {
  index: number;
  name: string;
  panes: number;
  formerCommands?: string[];
  resumedAgents?: string[];
  notResumed?: string[];
  notes?: string[];
};

export type RecoveryRestoredSession = {
  name: string;
  windows: RecoveryRestoredWindow[];
};

/** The restore engine's report body (recreated sessions/windows, resumed
 *  agents, skipped items, notes, former commands). */
export type RecoveryRestoreReport = {
  server?: string;
  sessions?: RecoveryRestoredSession[];
  skipped?: string[];
  notes?: string[];
  [key: string]: unknown;
};

/** List restorable snapshot offers. Server-global — no `server` param. */
export async function getRecoveryOffers(): Promise<RecoveryOffer[]> {
  const res = await deduplicatedFetch("/api/recovery");
  if (!res.ok) await throwOnError(res);
  const data = (await res.json()) as { offers?: RecoveryOffer[] };
  return data.offers ?? [];
}

/** Restore one offered server from its snapshot. Body-addressed (mirrors
 *  POST /api/servers/kill), synchronous server-side; rejects with the
 *  engine's refusal message on a non-ok status (e.g. server already alive). */
export async function restoreRecoveryServer(
  server: string,
  opts?: { resumeAgents?: boolean },
): Promise<RecoveryRestoreReport> {
  const res = await fetch("/api/recovery/restore", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ server, resumeAgents: opts?.resumeAgents ?? false }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Dismiss one offer (tombstones the snapshot server-side; idempotent). */
export async function dismissRecoveryServer(server: string): Promise<{ ok: boolean }> {
  const res = await fetch("/api/recovery/dismiss", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ server }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export interface Keybinding {
  key: string;
  table: string;
  command: string;
  label: string;
}

export async function getKeybindings(server: string): Promise<Keybinding[]> {
  const res = await deduplicatedFetch(withServer("/api/keybindings", server));
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- Settings (global, not per-server) ---
// One registry-driven endpoint pair serves every settings key: GET returns
// registry metadata + current values, POST is a partial merge (present keys
// set, null unsets). All getters share one deduplicated GET so the mount-time
// burst collapses into a single request; setters post only the keys they own.

/** One registry row as served by GET /api/settings. `options` is present only
 *  on enum kinds (the entry's legal values, in display order). */
export interface SettingsEntry {
  key: string;
  kind: string;
  default: string;
  description: string;
  category: string;
  ui: boolean;
  live: boolean;
  options?: string[];
  value: unknown;
}

export async function getSettingsEntries(): Promise<SettingsEntry[]> {
  const res = await deduplicatedFetch("/api/settings");
  if (!res.ok) await throwOnError(res);
  const data: { settings: SettingsEntry[] } = await res.json();
  return data.settings;
}

function settingValue(entries: SettingsEntry[], key: string): unknown {
  return entries.find((e) => e.key === key)?.value;
}

function stringSetting(value: unknown): string {
  return typeof value === "string" ? value : "";
}

function nullableStringSetting(value: unknown): string | null {
  return typeof value === "string" ? value : null;
}

function mapSetting(value: unknown): Record<string, string> {
  if (value === null || typeof value !== "object" || Array.isArray(value)) return {};
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(value)) {
    if (typeof v === "string") out[k] = v;
  }
  return out;
}

export async function markAnnouncement(id: string, action: "shown" | "dismiss" | "read"): Promise<void> {
  const segment = encodeURIComponent(id);
  const path = action === "read" ? `posts/${segment}/read` : `${segment}/${action}`;
  const res = await fetch(`/api/announcements/${path}`, { method: "POST" });
  if (!res.ok) await throwOnError(res);
}

export async function postSettings(patch: Record<string, unknown>): Promise<void> {
  const res = await fetch("/api/settings", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  if (!res.ok) await throwOnError(res);
}

// --- fab-kit system config (the Settings dialog's Agents tab: Dispatch) ---

/** Provenance tier of a fab config value. `project` never occurs (the daemon
 *  runs fab from $HOME) but renders as a read-only chip if it ever does. */
export type FabOrigin = "default" | "env" | "system" | "project";

export type FabField = {
  value: string | number | boolean | null;
  origin: FabOrigin;
  originDetail?: string;
  /** The system-tier value hidden behind an env winner. */
  systemValue?: string | number | boolean | null;
  description?: string;
};

/** fab's machine config as the Dispatch section sees it: the `dispatch.*`
 *  fields only. Agent presets, roles and CLIs belong to gig. */
export type FabConfigDocument =
  | { installed: false }
  | {
      installed: true;
      systemPath: string;
      fields: Record<string, FabField>;
      /** fab stderr warning lines: on every read, plus write warnings on a POST. */
      warnings?: string[];
    };

/** Re-reads fab on every call (never deduplicated: the tab's freshness rule). */
export async function getFabConfig(): Promise<FabConfigDocument> {
  const res = await fetch("/api/fab-config");
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Partial merge: present keys set, `null` unsets. Resolves to the fresh document. */
export async function postFabConfig(
  patch: Record<string, string | number | boolean | null>,
): Promise<FabConfigDocument> {
  const res = await fetch("/api/fab-config", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(patch),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- gig agent presets (the Settings dialog's Agents tab: Use a preset, Presets) ---

/** Resolved CLI, model, and effort for a single gig role. */
export type GigApplied = {
  cli: string;
  model: string;
  effort: string;
};

/** One row of `gig preset ls`. `repo` rows cannot appear from the daemon's
 *  $HOME view but are read-only if they do. */
export type GigPresetRow = {
  name: string;
  source: "shipped" | "user" | "repo" | (string & {});
  description?: string;
  extends?: string;
  default: boolean;
  builtin?: boolean;
  session?: GigApplied;
};

/** A preset as the choosers, the spawn dialog and the palette list it. */
export type FabAgentPreset = {
  name: string;
  description?: string;
  /** shipped | user | repo — gig's source, as `gig preset ls` reports it. */
  source: string;
  session?: GigApplied;
};

export type GigRole = { name: string; source: string; by: string[]; about: string };

export type GigCli = {
  name: string;
  source: string;
  description?: string;
  /** `effort` lists the efforts the CLI accepts; absent when it takes none. */
  can: {
    run: boolean;
    effort?: string[];
    resume: boolean;
    fork?: boolean;
    export?: boolean;
    import?: boolean;
    native: boolean;
  };
};

export type GigPresetsDocument =
  | { installed: false }
  | {
      installed: true;
      presets: GigPresetRow[];
      /** The preset gig's config.yaml names; "" when none. */
      machine_default: string;
      roles: GigRole[];
      clis: GigCli[];
      warnings?: string[];
    };

/** One role's own settings in a preset; every field is optional. */
export type GigRoleSetting = { cli?: string; model?: string; effort?: string };

/** What `gig preset put` takes (and replaces the whole preset with). */
export type GigPresetBody = {
  description?: string;
  extends?: string;
  roles?: Record<string, GigRoleSetting>;
};

/** Gig's preset document. Unresolved roles are absent from applies and options. */
export type GigPresetDefinition = {
  name: string;
  source: string;
  path?: string;
  default: boolean;
  editable: boolean;
  description?: string;
  extends?: string;
  roles: Record<string, GigRoleSetting>;
  applies: Record<string, { cli: string; model: string; effort: string }>;
  options: Record<string, { efforts: string[] }>;
  warnings?: string[];
};

export type GigPresetWrite = {
  presets: GigPresetRow[];
  machine_default: string;
  preset?: GigPresetDefinition;
  warnings?: string[];
};

export type GigModel = { id: string; label?: string; efforts?: string[]; default?: boolean; source?: string };

export type GigCliModels = { cli: string; discovery?: string; from?: string; fetched_at?: string; models: GigModel[] };

export type GigModelsDocument = { models: GigCliModels[]; warnings?: string[] };

async function gigRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const res = init ? await fetch(path, init) : await fetch(path);
  if (!res.ok) await throwOnError(res);
  return res.json();
}

function gigPost(path: string, body: Record<string, unknown>): Promise<GigPresetWrite> {
  return gigRequest(`/api/gig/presets/${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
}

/** `gig preset ls`, `role ls` and `clis`, re-read on every call: gig's files
 *  are the only copy. `{installed:false}` when gig is not on PATH. */
export function getGigPresets(): Promise<GigPresetsDocument> {
  return gigRequest("/api/gig/presets");
}

/** One preset's definition and what applies per role. */
export function showGigPreset(name: string): Promise<GigPresetDefinition> {
  return gigRequest(`/api/gig/presets/show?name=${encodeURIComponent(name)}`);
}

/** Read gig's cached models or CLI definitions without running discovery. */
export function getGigModels(): Promise<GigModelsDocument> {
  return gigRequest("/api/gig/models");
}

/** Run gig model discovery and return the updated list with any warnings. */
export function refreshGigModels(): Promise<GigModelsDocument> {
  return gigRequest("/api/gig/models/refresh", { method: "POST" });
}

/** Replace the whole preset `name` (creating it when new). A refusal rejects
 *  with gig's message. */
export function putGigPreset(name: string, preset: GigPresetBody): Promise<GigPresetWrite> {
  return gigPost("put", { name, preset });
}

/** Copy any preset (shipped included) to a new user preset. */
export function duplicateGigPreset(from: string, to: string, description: string): Promise<GigPresetWrite> {
  return gigPost("duplicate", { from, to, description });
}

/** Rename a user preset; tab, group and workspace options naming it follow. */
export function renameGigPreset(from: string, to: string): Promise<GigPresetWrite> {
  return gigPost("rename", { from, to });
}

/** Delete a user preset; tab, group and workspace options naming it are cleared. */
export function deleteGigPreset(name: string): Promise<GigPresetWrite> {
  return gigPost("delete", { name });
}

/** Set the machine default; `null` clears it (gig's built-in applies). */
export function setGigMachineDefault(name: string | null): Promise<GigPresetWrite> {
  return gigPost("use", { name });
}

// --- Theme settings ---

export async function getThemePreference(): Promise<{
  theme: string;
  themeDark: string;
  themeLight: string;
}> {
  const entries = await getSettingsEntries();
  return {
    theme: stringSetting(settingValue(entries, "theme")) || "system",
    themeDark: stringSetting(settingValue(entries, "theme_dark")),
    themeLight: stringSetting(settingValue(entries, "theme_light")),
  };
}

export async function setThemePreference(prefs: {
  theme?: string;
  themeDark?: string;
  themeLight?: string;
}): Promise<void> {
  const patch: Record<string, unknown> = {};
  if (prefs.theme !== undefined) patch.theme = prefs.theme;
  if (prefs.themeDark !== undefined) patch.theme_dark = prefs.themeDark;
  if (prefs.themeLight !== undefined) patch.theme_light = prefs.themeLight;
  if (Object.keys(patch).length === 0) return;
  await postSettings(patch);
}

// --- Server color settings ---

export async function getServerColor(server: string): Promise<string | null> {
  const entries = await getSettingsEntries();
  return mapSetting(settingValue(entries, "server_colors"))[server] ?? null;
}

export async function getAllServerColors(): Promise<Record<string, string>> {
  const entries = await getSettingsEntries();
  return mapSetting(settingValue(entries, "server_colors"));
}

export async function setServerColor(server: string, color: string | null): Promise<void> {
  await postSettings({ server_colors: { [server]: color } });
}

// --- Server flair settings (a server→flair map on the instance-global settings store) ---

export async function getAllServerFlairs(): Promise<Record<string, string>> {
  const entries = await getSettingsEntries();
  return mapSetting(settingValue(entries, "server_flairs"));
}

export async function setServerFlair(server: string, flair: string | null): Promise<void> {
  await postSettings({ server_flairs: { [server]: flair } });
}

// --- Instance accent color (per-instance "host color", scalar) ---

/** The explicit fixed cell or legacy host-color alias, or null when unset.
 *  Shell-only initial assignment is handled by InstanceAccentProvider. */
export async function getInstanceColor(): Promise<string | null> {
  const entries = await getSettingsEntries();
  return nullableStringSetting(settingValue(entries, "instance_color"));
}

export async function setInstanceColor(color: string | null): Promise<void> {
  await postSettings({ instance_color: color });
}

export async function initInstanceColor(color: string): Promise<string> {
  const res = await fetch("/api/settings/instance-color/init", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ value: color }),
  });
  if (!res.ok) await throwOnError(res);
  const body: { value: string } = await res.json();
  return body.value;
}

// --- SSH host + instance name (host-scoped scalar settings) ---

/** The stored SSH destination SETTING (alias or user@host), or null when
 *  unset. This is the raw setting the settings dialog edits — the EFFECTIVE
 *  value (the same setting; the sole source) rides getHealth().sshHost. */
export async function getSSHHost(): Promise<string | null> {
  const entries = await getSettingsEntries();
  return nullableStringSetting(settingValue(entries, "ssh_host"));
}

export async function setSSHHost(host: string | null): Promise<void> {
  await postSettings({ ssh_host: host });
}

/** The stored instance display-name override, or null when unset (display
 *  surfaces then fall back to the health-reported hostname). */
export async function getInstanceName(): Promise<string | null> {
  const entries = await getSettingsEntries();
  return nullableStringSetting(settingValue(entries, "instance_name"));
}

export async function setInstanceName(name: string | null): Promise<void> {
  await postSettings({ instance_name: name });
}

// --- Web Push ---

/** Fetch the server's VAPID public key (base64url) for pushManager.subscribe. */
export async function getVapidPublicKey(): Promise<string> {
  const res = await deduplicatedFetch("/api/push/vapid-public-key");
  if (!res.ok) await throwOnError(res);
  const data: { key: string } = await res.json();
  return data.key;
}

/** POST a browser PushSubscription (its JSON form) to the server's store. */
export async function subscribePush(subscription: PushSubscriptionJSON): Promise<void> {
  const res = await fetch("/api/push/subscribe", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(subscription),
  });
  if (!res.ok) await throwOnError(res);
}

// --- Riff (web-UI agent spawn) ---

/** A riff preset summary for the spawn dialog's dropdown, mirroring the backend
 *  `GET /api/riff/presets` shape. `layout` is the empty string when unset. */
export type RiffPreset = {
  name: string;
  layout: string;
  paneCount: number;
};

/** The response of a successful spawn — enough to navigate to the new window. */
export type RiffSpawnResult = {
  server: string;
  session: string;
  window: string;
  windowId: string;
};

/** Where a spawn's window is rooted: a fresh isolated worktree (default) or the
 *  session's existing checkout (no worktree created). Mirrors the mockup-v2
 *  `where` body field. */
export type RiffWhere = "worktree" | "checkout";

/** The spawn dialog's preflight fetch — riff presets + the available gig roles,
 *  both from the single `GET /api/riff/presets`. `roles` is the names
 *  `gig role ls` lists (shipped roles first), `[]` when gig is missing. */
export type RiffPreflight = {
  riffPresets: RiffPreset[];
  roles: string[];
  /** The presets `gig preset ls` lists; absent when gig is missing or fails —
   *  the dialog then hides its field. */
  agentPresets?: FabAgentPreset[];
  /** The preset a spawn would use with no explicit pick, and which option it
   *  comes from; absent when neither the group nor the workspace sets one. */
  agentPresetInherited?: { name: string; from: "group" | "workspace" };
};

/** The mockup-v2 spawn-shaping options. All optional and additive over the
 *  shipped `{task, riff_preset}` — omitted fields fall back to the backend defaults
 *  (worktree isolation, auto-named worktree, session role). */
export type WorktreeLaunchOpts = {
  worktreeBase?: string;
  worktreeFetch?: boolean;
  worktreeBranch?: string;
  checkoutBranch?: string;
  worktreePr?: string;
  worktreeTemp?: string;
  worktreeNoInit?: boolean;
  worktreeInit?: boolean;
  cwd?: string;
};

export type SpawnRiffOptions = WorktreeLaunchOpts & {
  task?: string;
  riffPreset?: string;
  where?: RiffWhere;
  worktreeName?: string;
  /** gig role the launcher resolves (sent as `role`); the default `session` is omitted. */
  role?: string;
  /** Explicit agent-preset pick (sent as `agent_preset`); omit to inherit the
   *  group's, then the workspace's. "none" opts out of every preset. */
  agentPreset?: string;
  /** Optional tmux window ID (`@N`) whose checkout supplies the repo root / HEAD. */
  windowId?: string;
  /** `"shell"` spawns a bare interactive shell without invoking gig; omit / `"agent"` spawns an agent. */
  kind?: "agent" | "shell";
  /** Pass `-d` to `tmux new-window` so the session's active window stays unchanged. */
  detached?: boolean;
};

/** Spawn a riff agent window in `session`'s repo. `opts.task` (optional) becomes
 *  the agent's boot task (auto-submits); an empty task spawns a blank agent
 *  session. `opts.riffPreset` selects a riff preset (sent as `riff_preset`); `opts.where` chooses worktree
 *  (default) vs. the existing checkout; `opts.worktreeName` names the worktree
 *  (worktree mode only); `opts.role` picks the gig role. Each field is
 *  omitted from the POST body when unset/default, so a defaults-only call is
 *  byte-identical to the shipped two-field path. On success the caller navigates
 *  to `/$server/$windowId`. Throws on a non-ok response (a 400 carries a
 *  human-readable message, e.g. non-repo cwd). */
export async function spawnRiff(
  server: string,
  session: string,
  opts: SpawnRiffOptions = {},
): Promise<RiffSpawnResult> {
  const body: Record<string, unknown> = { session };
  if (opts.windowId) body.windowId = opts.windowId;
  if (opts.task) body.task = opts.task;
  if (opts.riffPreset) body.riff_preset = opts.riffPreset;
  // "worktree" is the backend default — omit it to keep the shipped path's body.
  if (opts.where && opts.where !== "worktree") body.where = opts.where;
  if (opts.worktreeName) body.worktreeName = opts.worktreeName;
  if (opts.worktreeBase) body.worktreeBase = opts.worktreeBase;
  if (opts.worktreeFetch) body.worktreeFetch = true;
  if (opts.worktreeBranch) body.worktreeBranch = opts.worktreeBranch;
  if (opts.checkoutBranch) body.checkoutBranch = opts.checkoutBranch;
  if (opts.worktreePr) body.worktreePr = opts.worktreePr;
  if (opts.worktreeTemp) body.worktreeTemp = opts.worktreeTemp;
  if (opts.worktreeNoInit) body.worktreeNoInit = true;
  if (opts.worktreeInit) body.worktreeInit = true;
  if (opts.cwd) body.cwd = opts.cwd;
  // "session" resolves the same role as an omitted value — omit it so the
  // defaults-only body matches the shipped path exactly.
  if (opts.role && opts.role !== "session") body.role = opts.role;
  if (opts.agentPreset) body.agent_preset = opts.agentPreset;
  if (opts.kind && opts.kind !== "agent") body.kind = opts.kind;
  if (opts.detached) body.detached = true;
  const res = await fetch(withServer("/api/riff", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export interface WtHeadInfo {
  branch: string;
  sha: string;
  detached: boolean;
  ahead: number;
  behind: number;
}

export interface WtWorktreeRef {
  name: string;
  path: string;
}

export interface WtBranchEntry {
  name: string;
  kind: "local" | "remote";
  sha: string;
  subject?: string;
  worktree?: WtWorktreeRef;
}

export interface WtTagEntry {
  name: string;
  sha: string;
  subject?: string;
}

export interface WtPrEntry {
  number: number;
  title?: string;
  branch: string;
  state: string;
  ci?: string;
  isFork?: boolean;
}

export type WtTargetsResponse =
  | { inGitRepo: false }
  | {
      inGitRepo: true;
      repoRoot: string;
      head: WtHeadInfo;
      defaultBase: string;
      branches: WtBranchEntry[];
      tags: WtTagEntry[];
      prs: WtPrEntry[];
    };

export async function getWtTargets(
  server: string,
  session: string,
  windowId?: string,
): Promise<WtTargetsResponse> {
  const params = new URLSearchParams();
  params.set("session", session);
  if (windowId) params.set("windowId", windowId);
  const res = await deduplicatedFetch(
    withServer(`/api/git/wt-targets?${params.toString()}`, server),
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Where a conversation fork opens: the source's own directory (`checkout`,
 *  the default) or a new worktree on a new branch started at the source's HEAD
 *  (`worktree`). */
export type ForkWhere = "checkout" | "worktree";

/** Transfer fidelity reported by `POST /api/windows/{id}/fork` when routing
 *  through `gig switch --prepare --json` or native fork. */
export type ForkTransferMode = "fork" | "native" | "canonical" | "prompt";

/** Response shape of `POST /api/windows/{windowId}/fork`. */
export type ForkWindowResult = RiffSpawnResult & {
  worktreePath?: string;
  mode?: ForkTransferMode;
  targetCli?: string;
};

/** Fork or switch the window's agent conversation into a NEW window in the
 *  SAME session — in the same directory, or (`where: "worktree"`) in a new
 *  worktree + branch. Window-keyed and body-less: the backend derives
 *  the session, the agent session ref, the directory, and the new window's name
 *  server-side from `windowId` alone — the client never supplies a session ref.
 *  When `agentPreset` is non-empty, passes `agent_preset` to switch into that
 *  preset via `gig switch`. Returns riff's spawn result plus optional
 *  `worktreePath`, `mode`, and `targetCli`. */
export async function forkWindow(
  server: string,
  windowId: string,
  where: ForkWhere = "checkout",
  detached = false,
  agentPreset?: string,
  wtOpts?: WorktreeLaunchOpts,
): Promise<ForkWindowResult> {
  const params = new URLSearchParams();
  if (where === "worktree") params.set("where", "worktree");
  if (detached) params.set("detached", "true");
  if (agentPreset) params.set("agent_preset", agentPreset);
  if (wtOpts) {
    if (wtOpts.worktreeBase) params.set("worktreeBase", wtOpts.worktreeBase);
    if (wtOpts.worktreeFetch) params.set("worktreeFetch", "true");
    if (wtOpts.worktreeBranch) params.set("worktreeBranch", wtOpts.worktreeBranch);
    if (wtOpts.checkoutBranch) params.set("checkoutBranch", wtOpts.checkoutBranch);
    if (wtOpts.worktreePr) params.set("worktreePr", wtOpts.worktreePr);
    if (wtOpts.worktreeTemp) params.set("worktreeTemp", wtOpts.worktreeTemp);
    if (wtOpts.worktreeNoInit) params.set("worktreeNoInit", "true");
    if (wtOpts.worktreeInit) params.set("worktreeInit", "true");
    if (wtOpts.cwd) params.set("cwd", wtOpts.cwd);
  }
  const qs = params.toString();
  const query = qs ? `?${qs}` : "";
  const res = await fetch(
    withServer(`/api/windows/${encodeURIComponent(windowId)}/fork${query}`, server),
    { method: "POST" },
  );
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Fetch the spawn dialog's preflight for `session`'s repo: the riff presets
 *  (YAML source order; [] when none) and the gig roles (`gig role ls`, [] when
 *  gig is missing). Throws on a non-ok response (e.g. 400 for a non-repo cwd);
 *  the dialog treats a failure as "no riff presets, role `session` only" and
 *  still allows a task-only spawn. */
export async function getRiffPresets(
  server: string,
  session: string,
): Promise<RiffPreflight> {
  const res = await deduplicatedFetch(
    withServer(`/api/riff/presets?session=${encodeURIComponent(session)}`, server),
  );
  if (!res.ok) await throwOnError(res);
  const data: {
    riff_presets?: RiffPreset[];
    roles?: string[];
    agent_presets?: FabAgentPreset[];
    agent_preset_inherited?: { name: string; from: "group" | "workspace" };
  } = await res.json();
  return {
    riffPresets: data.riff_presets ?? [],
    roles: data.roles ?? [],
    agentPresets: data.agent_presets,
    agentPresetInherited: data.agent_preset_inherited,
  };
}

// --- Cron (the operator clock: entries + derived fire facts + delivery log) ---

/** One cron schedule on the wire (the on-disk YAML's kind + params, camelCase).
 *  Which param fields are populated depends on `kind`: every → `interval`,
 *  backoff → `min`/`max`, cron → `expr`, once → `at`. */
export interface CronSchedule {
  kind: string;
  interval?: string;
  min?: string;
  max?: string;
  expr?: string;
  /** The one-shot's fire time (unix seconds). Read shape always carries it for
   *  kind `once`; a create/edit body sends it OR `in`, never both. */
  at?: number;
  /** Request-only: a Go duration ("20m") the server resolves to `at` against
   *  its own clock. Never present on a read. */
  in?: string;
}

/** Optional wake-on-event clause (`wake_on` in the entry file). */
export interface CronWakeOn {
  event: string;
  group?: string;
  scope?: string;
  debounce?: string;
}

/** One cron entry as GET /api/cron serves it: the intent fields plus the
 *  derived facts. `lastFired` is unix seconds, 0 = never; `nextFire` is
 *  present only when the evaluator computed one (absent = "unknown"). On a
 *  timed one-shot `nextFire` equals `schedule.at` until the fire is logged,
 *  then it is absent. */
export interface CronEntry {
  id: string;
  name?: string;
  /** Present (`"operator-loop"`) on the target-less operator-loop entry: it
   *  fires a daemon function rather than typing `payload` into a `target`, so
   *  both are empty on it. */
  run?: string;
  schedule: CronSchedule;
  wakeOn?: CronWakeOn;
  target: { kind: string; role?: string; session?: string; pane?: string; server?: string };
  payload: string;
  deliver?: string;
  ifAbsent?: string;
  /** Respawn argv for `ifAbsent: "respawn"` — present only when stored. */
  respawn?: string[];
  pinned?: boolean;
  /** Effective mute state — the stored flag OR an unexpired lease, resolved
   *  server-side. Consumers key dimming on this without knowing about leases. */
  muted?: boolean;
  /** Mute-lease expiry (unix seconds), present only while a lease is stored —
   *  check it against the fetch time: an expired value means the entry is
   *  already unmuted (the server reports `muted: false` then). */
  mutedUntil?: number;
  lastFired: number;
  nextFire?: number;
  rung?: number;
  orphaned?: boolean;
  /** Orphan facts, present only while `orphaned` is true and the evaluator
   *  derived them: `orphanedSince` is when the target went absent (unix
   *  seconds), `expiresAt` is when the orphan TTL reaps the entry. */
  orphanedSince?: number;
  expiresAt?: number;
}

/** One delivery-log line from GET /api/cron's `deliveries` array
 *  (most-recent-first, capped server-side). `name` is joined from the entry
 *  when it still exists, else it is the name the log line itself recorded (a
 *  fired `once` entry is removed, and its line keeps the name) — empty for
 *  any other since-deleted entry. */
export interface CronDelivery {
  ts: number;
  entry: string;
  name?: string;
  target: string;
  targetServer?: string;
  reason: string;
  outcome: string;
  /** Whole seconds between a `once` entry's scheduled time and the tick that
   *  wrote this line; present only when positive. */
  late?: number;
  event?: string;
  /** Operator-loop run id behind a `ran`/`run-failed`/`run-lost` outcome;
   *  `runLog` is that run's log file path and `transcript` the provider
   *  transcript path — each present only while the run record still exists. */
  run?: string;
  runLog?: string;
  transcript?: string;
}

export interface CronListResponse {
  entries: CronEntry[];
  deliveries: CronDelivery[];
}

/** GET /api/cron?server=<slug> — the one read endpoint for everything cron on
 *  a server (entries + derived fire facts + recent deliveries). Tolerant
 *  parse: absent arrays read as empty. */
export async function getCron(server: string): Promise<CronListResponse> {
  const res = await deduplicatedFetch(withServer("/api/cron", server));
  if (!res.ok) await throwOnError(res);
  const data = (await res.json()) as { entries?: CronEntry[]; deliveries?: CronDelivery[] };
  return { entries: data.entries ?? [], deliveries: data.deliveries ?? [] };
}

function isOperatorNote(v: unknown): v is OperatorNote {
  return (
    typeof v === "object" &&
    v !== null &&
    "at" in v &&
    typeof v.at === "number" &&
    "by" in v &&
    typeof v.by === "string" &&
    "text" in v &&
    typeof v.text === "string"
  );
}

/** GET /api/operator/notes?server=<slug>&id=<item-id> — every note of one
 *  tracked item, oldest → newest. Rejects with an ApiError on 400/404 (an
 *  unknown item or no operator state file); malformed notes are dropped. */
export async function getOperatorNotes(server: string, id: string): Promise<OperatorNote[]> {
  const res = await deduplicatedFetch(
    `${withServer("/api/operator/notes", server)}&id=${encodeURIComponent(id)}`,
  );
  if (!res.ok) await throwOnError(res);
  const data: unknown = await res.json();
  const notes = typeof data === "object" && data !== null && "notes" in data ? data.notes : null;
  return Array.isArray(notes) ? notes.filter(isOperatorNote) : [];
}

/** POST /api/operator/notes {server, id, text} — append a `by: user` note to
 *  one tracked item of rk's operator state file. Resolves with the stored note
 *  (trimmed text); a validation failure (empty, over the cap), an unknown item
 *  or a server without an rk state file rejects with the server's message. */
export async function postOperatorNote(
  server: string,
  id: string,
  text: string,
): Promise<OperatorNote> {
  const res = await fetch("/api/operator/notes", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ server, id, text }),
  });
  if (!res.ok) await throwOnError(res);
  const data: unknown = await res.json();
  const note = typeof data === "object" && data !== null && "note" in data ? data.note : null;
  if (!isOperatorNote(note)) throw new Error("malformed note receipt");
  return note;
}

/** One condition or event a fire's check reported, keyed by item id. `kind`
 *  selects which of the optional fields the check set (the backend emits
 *  exactly that set per kind). */
export interface OperatorCheckDelta {
  kind: string;
  id: string;
  pane?: string;
  age?: string;
  from?: string | null;
  to?: string | null;
  duration?: string | null;
  dep?: string;
  error?: string;
  command?: string | null;
  found?: string | null;
  instruction?: string;
  at?: string;
  fields?: Record<string, { from: unknown; to: unknown }>;
}

/** A non-gating check observation (e.g. a paused item's failure streak). */
export interface OperatorCheckNotice {
  id: string;
  kind: string;
  error: string;
  failures: number;
}

/** The check record joined to an Activity row; `items` counts distinct item
 *  ids across `changes` and `open`. */
export interface OperatorActivityCheck {
  checked_at: string;
  changed: boolean;
  changes: OperatorCheckDelta[];
  open: OperatorCheckDelta[];
  notices: OperatorCheckNotice[];
  items: number;
}

/** A reason the fire's judgment set dropped because its kind had gone quiet on
 *  the item; `quiet` is the consecutive quiet-run count that tripped it. */
export interface OperatorSuppression {
  id: string;
  kind: string;
  reason: string;
  quiet: number;
}

/** The run record joined to an Activity row. `pass.actions` > 0 with no
 *  `outcome` is a mechanical-only pass. */
export interface OperatorActivityRun {
  id: string;
  pass?: { actions: number; escalations?: string[]; busy?: boolean; error?: string };
  suppressed?: OperatorSuppression[];
  outcome?: string;
  lost?: string;
  exit_code?: number;
  started_at?: string;
  ended_at?: string;
  duration_s: number;
  has_brief: boolean;
  has_log: boolean;
}

/** One fire. `reason` is the raw fire reason (`schedule`, `wake`,
 *  `trigger:<why>`), `outcome` the raw loop-line outcome ("" while the run is
 *  in flight), `rung` the backoff-ladder position at the line. */
export interface OperatorActivityRow {
  ts: number;
  entry: string;
  reason: string;
  outcome: string;
  rung: number;
  fire?: string;
  running?: boolean;
  check?: OperatorActivityCheck;
  run?: OperatorActivityRun;
}

export interface OperatorActivityResponse {
  server: string;
  in_flight: { id: string; started_at: string } | null;
  rows: OperatorActivityRow[];
}

/** GET /api/operator/activity?server=<slug> — the operator loop's fires,
 *  newest first, each joined with its check and run records. Tolerant parse:
 *  absent rows read as empty. */
export async function getOperatorActivity(server: string): Promise<OperatorActivityResponse> {
  const res = await deduplicatedFetch(withServer("/api/operator/activity", server));
  if (!res.ok) await throwOnError(res);
  const data = (await res.json()) as Partial<OperatorActivityResponse>;
  return { server: data.server ?? server, in_flight: data.in_flight ?? null, rows: data.rows ?? [] };
}

/** One run file's text and whether the server cut it at its cap. */
export interface OperatorRunFile {
  text: string;
  truncated: boolean;
}

/** GET /api/operator/runs/<server>/<id>/brief|log — the raw contents (a brief's
 *  head, a log's tail) with `X-Rk-Truncated` read into `truncated`. Rejects
 *  with an ApiError on 404 (a pruned run) or 400. */
export async function getOperatorRunFile(
  server: string,
  id: string,
  kind: "brief" | "log",
): Promise<OperatorRunFile> {
  const res = await fetch(
    `/api/operator/runs/${encodeURIComponent(server)}/${encodeURIComponent(id)}/${kind}`,
  );
  if (!res.ok) await throwOnError(res);
  return { text: await res.text(), truncated: res.headers.get("X-Rk-Truncated") === "true" };
}

/** POST /api/operator/wake {server[, reason]} — the trigger door: the next cron
 *  tick runs one check (and a run only if something changed). An omitted
 *  reason is `manual` server-side. */
export async function postOperatorWake(server: string, reason?: string): Promise<void> {
  const res = await fetch("/api/operator/wake", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(reason ? { server, reason } : { server }),
  });
  if (!res.ok) await throwOnError(res);
}

/** Body for POST /api/cron/create — the `rk cron add` schema fields in
 *  camelCase. `target` defaults server-side only through validation, so the
 *  caller always sends one (the dialog targets role "operator"). A `once`
 *  schedule carries exactly one of `in` / `at`, and an absent `deliver` on it
 *  is stored as `when-idle` (`immediate` for every other kind). */
export interface CronCreateBody {
  name?: string;
  schedule: CronSchedule;
  target: CronEntry["target"];
  payload: string;
  deliver?: string;
  ifAbsent?: string;
  pinned?: boolean;
}

/** POST /api/cron/create — 201 with the created entry (assigned id included);
 *  a validation failure rejects with the server's 400 error text. */
export async function createCron(server: string, body: CronCreateBody): Promise<CronEntry> {
  const res = await fetch(withServer("/api/cron/create", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** POST /api/cron/mute — `{id, muted}`, plus `for` when `forDuration` is
 *  given: a Go duration string setting a mute lease that expires on its own.
 *  Absent keeps the flag-only behavior (also the shape for unmute, which
 *  clears any stored lease server-side). 404 on an unknown id. */
export async function muteCron(
  server: string,
  id: string,
  muted: boolean,
  forDuration?: string,
): Promise<{ ok: boolean }> {
  const body: { id: string; muted: boolean; for?: string } = { id, muted };
  if (forDuration !== undefined) body.for = forDuration;
  const res = await fetch(withServer("/api/cron/mute", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** Body for POST /api/cron/edit — only the fields being changed, alongside
 *  `id`. `respawn: []` clears the stored argv. A `once` schedule here re-arms
 *  the entry (same `in` / `at` rule as create); omit `schedule` to keep the
 *  stored time. */
export interface CronEditBody {
  id: string;
  name?: string;
  schedule?: CronSchedule;
  deliver?: string;
  ifAbsent?: string;
  respawn?: string[];
}

/** POST /api/cron/edit — 200 with the updated entry; 400 carries the server's
 *  validation text; 409 when a cron tick is in progress (retryable). */
export async function editCron(server: string, body: CronEditBody): Promise<CronEntry> {
  const res = await fetch(withServer("/api/cron/edit", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** POST /api/cron/pin — `{id, pinned}`, mirroring mute's contract exactly.
 *  404 on an unknown id. */
export async function pinCron(
  server: string,
  id: string,
  pinned: boolean,
): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/cron/pin", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ id, pinned }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

/** POST /api/cron/delete — `{id}`. 404 on an unknown id. */
export async function deleteCron(server: string, id: string): Promise<{ ok: boolean }> {
  const res = await fetch(withServer("/api/cron/delete", server), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ id }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

// --- Embedded Tailscale (tsnet) ---

export async function getTailscaleStatus(): Promise<TailscaleSignal> {
  const res = await fetch("/api/tailscale/status");
  if (!res.ok) await throwOnError(res);
  return narrowTailscaleSignal(await res.json());
}

export async function postTailscaleLogin(authKey?: string): Promise<TailscaleSignal> {
  const res = await fetch("/api/tailscale/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(authKey ? { authKey } : {}),
  });
  if (!res.ok) await throwOnError(res);
  return narrowTailscaleSignal(await res.json());
}

export async function postTailscaleLogout(): Promise<TailscaleSignal> {
  const res = await fetch("/api/tailscale/logout", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  if (!res.ok) await throwOnError(res);
  return narrowTailscaleSignal(await res.json());
}

export async function postTailscaleRename(hostname: string | null): Promise<TailscaleSignal> {
  const res = await fetch("/api/tailscale/rename", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ hostname }),
  });
  if (!res.ok) await throwOnError(res);
  return narrowTailscaleSignal(await res.json());
}

export async function postTailscaleRetry(): Promise<TailscaleSignal> {
  const res = await fetch("/api/tailscale/retry", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({}),
  });
  if (!res.ok) await throwOnError(res);
  return narrowTailscaleSignal(await res.json());
}

// --- Unified Remote Hosts (~/.config/hexokit/hosts.yaml) ---

export type HostTransport = "tailnet" | "https" | "http";

export interface HostSelfInfo {
  hostname: string;
  instanceName?: string;
  canonicalUrl?: string;
  version?: string;
  os: string;
}

export interface HostListEntry {
  name: string;
  url: string;
  canonicalUrl?: string;
  transport: HostTransport;
}

export interface HostsListResponse {
  self: HostSelfInfo;
  hosts: HostListEntry[];
}

export interface HostAddRequest {
  url: string;
  name?: string;
  noProbe?: boolean;
}

export interface HostAddResponse {
  host: HostListEntry;
  probed: boolean;
  existing: boolean;
  warning?: string;
}

export interface HostCheckResult {
  name: string;
  url: string;
  transport: HostTransport;
  reachable: boolean;
  version?: string;
  canonicalUrl?: string;
  storedCanonicalUrl?: string;
  drift: boolean;
  autoSwitched?: boolean;
  previousUrl?: string;
  latencyMs?: number;
  error?: string;
}

function isObjectRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parseHostTransport(value: unknown): HostTransport | null {
  switch (value) {
    case "tailnet":
    case "https":
    case "http":
      return value;
    default:
      return null;
  }
}

function parseHostSelfInfo(value: unknown): HostSelfInfo {
  if (!isObjectRecord(value)) return { hostname: "", os: "" };
  return {
    hostname: typeof value.hostname === "string" ? value.hostname : "",
    ...(typeof value.instanceName === "string" ? { instanceName: value.instanceName } : {}),
    ...(typeof value.canonicalUrl === "string" ? { canonicalUrl: value.canonicalUrl } : {}),
    ...(typeof value.version === "string" ? { version: value.version } : {}),
    os: typeof value.os === "string" ? value.os : "",
  };
}

function parseHostListEntry(value: unknown): HostListEntry | null {
  if (!isObjectRecord(value)) return null;
  const transport = parseHostTransport(value.transport);
  if (typeof value.name !== "string" || typeof value.url !== "string" || transport === null) {
    return null;
  }
  return {
    name: value.name,
    url: value.url,
    ...(typeof value.canonicalUrl === "string" ? { canonicalUrl: value.canonicalUrl } : {}),
    transport,
  };
}

function parseHostCheckResult(value: unknown): HostCheckResult | null {
  if (!isObjectRecord(value)) return null;
  const transport = parseHostTransport(value.transport);
  if (typeof value.name !== "string" || typeof value.url !== "string" || transport === null) {
    return null;
  }
  return {
    name: value.name,
    url: value.url,
    transport,
    reachable: value.reachable === true,
    ...(typeof value.version === "string" ? { version: value.version } : {}),
    ...(typeof value.canonicalUrl === "string" ? { canonicalUrl: value.canonicalUrl } : {}),
    ...(typeof value.storedCanonicalUrl === "string" ? { storedCanonicalUrl: value.storedCanonicalUrl } : {}),
    drift: value.drift === true,
    ...(value.autoSwitched === true ? { autoSwitched: true } : {}),
    ...(typeof value.previousUrl === "string" ? { previousUrl: value.previousUrl } : {}),
    ...(typeof value.latencyMs === "number" && Number.isFinite(value.latencyMs) ? { latencyMs: value.latencyMs } : {}),
    ...(typeof value.error === "string" ? { error: value.error } : {}),
  };
}

export async function getHosts(): Promise<HostsListResponse> {
  const res = await fetch("/api/hosts");
  if (!res.ok) await throwOnError(res);
  const data: unknown = await res.json();
  if (!isObjectRecord(data)) return { self: { hostname: "", os: "" }, hosts: [] };
  const rawHosts = Array.isArray(data.hosts) ? data.hosts : [];
  return {
    self: parseHostSelfInfo(data.self),
    hosts: rawHosts.map(parseHostListEntry).filter((entry): entry is HostListEntry => entry !== null),
  };
}

export async function addHost(req: HostAddRequest): Promise<HostAddResponse> {
  const res = await fetch("/api/hosts/add", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function removeHost(name: string): Promise<{ removed: boolean; name: string }> {
  const res = await fetch("/api/hosts/remove", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

export async function checkHosts(req?: {
  name?: string;
  names?: string[];
}): Promise<{ results: HostCheckResult[] }> {
  const res = await fetch("/api/hosts/check", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req ?? {}),
  });
  if (!res.ok) await throwOnError(res);
  const data: unknown = await res.json();
  const rawResults = isObjectRecord(data) && Array.isArray(data.results) ? data.results : [];
  return {
    results: rawResults
      .map(parseHostCheckResult)
      .filter((entry): entry is HostCheckResult => entry !== null),
  };
}

export async function updateHostUrl(req: {
  name: string;
  url: string;
}): Promise<{ host: HostListEntry }> {
  const res = await fetch("/api/hosts/update-url", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}

const REMOTE_HEALTH_PROBE_TIMEOUT_MS = 5000;

/** Normalize a user-supplied URL to a safe HTTP(S) origin without credentials. */
export function normalizeRemoteOrigin(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) throw new Error("Enter a host URL");
  let parsed: URL;
  try {
    parsed = new URL(trimmed);
  } catch {
    throw new Error("Enter a valid http:// or https:// URL");
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    throw new Error("Host URL must use http:// or https://");
  }
  if (parsed.username !== "" || parsed.password !== "") {
    throw new Error("Host URL must not include credentials");
  }
  if (parsed.origin === "null") {
    throw new Error("Enter a valid http:// or https:// URL");
  }
  return parsed.origin;
}

/** Validate an external URL for safe http/https navigation (blocks javascript: etc). */
export function safeHttpUrl(raw: string): string | null {
  if (!raw) return null;
  try {
    const parsed = new URL(raw);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
    if (parsed.pathname === "/" && !parsed.search && !parsed.hash) return parsed.origin;
    return parsed.toString();
  } catch {
    return null;
  }
}

function isHealthResponseBody(data: unknown): data is HealthResponse {
  return (
    typeof data === "object" &&
    data !== null &&
    "status" in data &&
    data.status === "ok" &&
    "hostname" in data &&
    typeof data.hostname === "string"
  );
}

/**
 * Probe `GET <origin>/api/health` directly from the browser for live `+ Add host`
 * preview. Normalizes the origin, enforces a 5 s timeout + optional AbortSignal,
 * and requires HTTP 200 with `status === "ok"`.
 */
export async function probeRemoteHealth(
  origin: string,
  signal?: AbortSignal,
): Promise<HealthResponse> {
  const normalized = normalizeRemoteOrigin(origin);
  if (signal?.aborted) {
    throw new DOMException("Aborted", "AbortError");
  }
  const controller = new AbortController();
  const onAbort = () => controller.abort(signal?.reason);
  signal?.addEventListener("abort", onAbort, { once: true });
  const timer = setTimeout(() => controller.abort(new Error("Health probe timed out")), REMOTE_HEALTH_PROBE_TIMEOUT_MS);
  try {
    const res = await fetch(`${normalized}/api/health`, {
      headers: { Accept: "application/json" },
      signal: controller.signal,
    });
    if (!res.ok) {
      throw new Error(`Health probe returned HTTP ${res.status}`);
    }
    const data: unknown = await res.json();
    if (!isHealthResponseBody(data)) {
      throw new Error("Unexpected /api/health response");
    }
    return data;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", onAbort);
  }
}

// --- hop personal repo registry (Constitution III) ---

export type HopStatus = "missing" | "unconfigured" | "ready";

export interface HopWorktree {
  name: string;
  path: string;
  dirty: boolean;
  unpushed: number;
}

export interface HopRepo {
  name: string;
  path: string;
  url: string;
  group: string;
  cloned: boolean;
  worktrees?: HopWorktree[];
}

export interface HopReposResponse {
  status: HopStatus;
  configPath?: string;
  repos: HopRepo[];
}

export interface HopScanOptions {
  depth?: number;
  group?: string;
  dryRun?: boolean;
}

export interface HopScanResponse extends HopReposResponse {
  output?: string;
  dryRun?: boolean;
}

export interface HopCloneResponse {
  ok: boolean;
  repo: HopRepo;
}

export type CloneHopTarget =
  | string
  | { name: string }
  | { url: string; group?: string; overrideName?: string };

export interface CloneHopWorkspaceRequest {
  server: string;
  name?: string;
  url?: string;
  group?: string;
  bootMode?: "shell" | "agent";
}

function isHopStatus(value: unknown): value is HopStatus {
  return value === "missing" || value === "unconfigured" || value === "ready";
}

function parseHopWorktree(raw: unknown): HopWorktree | null {
  if (!isObjectRecord(raw)) return null;
  if (typeof raw.name !== "string" || typeof raw.path !== "string") {
    return null;
  }
  return {
    name: raw.name,
    path: raw.path,
    dirty: raw.dirty === true,
    unpushed: typeof raw.unpushed === "number" ? raw.unpushed : 0,
  };
}

function parseHopRepo(raw: unknown): HopRepo | null {
  if (!isObjectRecord(raw)) return null;
  if (
    typeof raw.name !== "string" ||
    typeof raw.path !== "string" ||
    typeof raw.group !== "string"
  ) {
    return null;
  }
  let worktrees: HopWorktree[] | undefined;
  if (Array.isArray(raw.worktrees)) {
    const parsed: HopWorktree[] = [];
    for (const item of raw.worktrees) {
      const wt = parseHopWorktree(item);
      if (wt) parsed.push(wt);
    }
    if (parsed.length > 0) {
      worktrees = parsed;
    }
  }
  return {
    name: raw.name,
    path: raw.path,
    url: typeof raw.url === "string" ? raw.url : "",
    group: raw.group,
    cloned: raw.cloned === true,
    ...(worktrees ? { worktrees } : {}),
  };
}

function parseHopReposResponse(raw: unknown): HopReposResponse {
  if (!isObjectRecord(raw) || !isHopStatus(raw.status)) {
    return { status: "missing", repos: [] };
  }
  const repos: HopRepo[] = [];
  if (Array.isArray(raw.repos)) {
    for (const item of raw.repos) {
      const repo = parseHopRepo(item);
      if (repo) repos.push(repo);
    }
  }
  return {
    status: raw.status,
    ...(typeof raw.configPath === "string" && raw.configPath !== ""
      ? { configPath: raw.configPath }
      : {}),
    repos,
  };
}

/**
 * Fetch the local `hop` registry status & repo list via GET /api/hop/repos.
 * Degrades cleanly to `{ status: "missing", repos: [] }` on 404/network error
 * so older daemons or offline states never break workspace creation sheets.
 */
export async function getHopRepos(opts?: { trees?: boolean }): Promise<HopReposResponse> {
  try {
    const url = opts?.trees ? "/api/hop/repos?trees=1" : "/api/hop/repos";
    const res = await deduplicatedFetch(url);
    if (!res.ok) return { status: "missing", repos: [] };
    const body: unknown = await res.json();
    return parseHopReposResponse(body);
  } catch {
    return { status: "missing", repos: [] };
  }
}

export async function scanHopRepos(
  dir: string,
  depthOrOpts?: number | HopScanOptions,
): Promise<HopScanResponse> {
  const opts: HopScanOptions =
    typeof depthOrOpts === "number" ? { depth: depthOrOpts } : (depthOrOpts ?? {});
  const payload: { dir: string; depth?: number; group?: string; dryRun?: boolean } = { dir };
  if (opts.depth !== undefined) payload.depth = opts.depth;
  if (opts.group) payload.group = opts.group;
  if (opts.dryRun !== undefined) payload.dryRun = opts.dryRun;
  const res = await fetch("/api/hop/scan", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!res.ok) await throwOnError(res);
  const raw: unknown = await res.json();
  const parsed = parseHopReposResponse(raw);
  const output = isObjectRecord(raw) && typeof raw.output === "string" ? raw.output : undefined;
  const dryRun = isObjectRecord(raw) && raw.dryRun === true ? true : undefined;
  return {
    ...parsed,
    ...(output !== undefined ? { output } : {}),
    ...(dryRun !== undefined ? { dryRun } : {}),
  };
}

export async function addHopRepo(dir: string, group?: string): Promise<HopScanResponse> {
  const payload: { dir: string; group?: string } = { dir };
  if (group) payload.group = group;
  const res = await fetch("/api/hop/add", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!res.ok) await throwOnError(res);
  const raw: unknown = await res.json();
  const parsed = parseHopReposResponse(raw);
  const output = isObjectRecord(raw) && typeof raw.output === "string" ? raw.output : undefined;
  return output !== undefined ? { ...parsed, output } : parsed;
}

export async function cloneHopRepo(target: CloneHopTarget): Promise<HopCloneResponse> {
  const payload = typeof target === "string" ? { name: target } : target;
  const res = await fetch("/api/hop/clone", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!res.ok) await throwOnError(res);
  const raw: unknown = await res.json();
  if (!isObjectRecord(raw) || raw.ok !== true) {
    throw new Error("Invalid /api/hop/clone response");
  }
  const repo = parseHopRepo(raw.repo);
  if (!repo) {
    throw new Error("Invalid /api/hop/clone repo payload");
  }
  return { ok: true, repo };
}

export async function removeHopRepo(name: string): Promise<HopReposResponse> {
  const res = await fetch("/api/hop/rm", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  });
  if (!res.ok) await throwOnError(res);
  const raw: unknown = await res.json();
  return parseHopReposResponse(raw);
}

export async function cloneHopWorkspace(
  req: CloneHopWorkspaceRequest,
): Promise<{ ok: boolean; group?: string; color?: string; windowId?: string }> {
  const res = await fetch("/api/hop/clone-workspace", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });
  if (!res.ok) await throwOnError(res);
  return res.json();
}
