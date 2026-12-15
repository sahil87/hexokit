/** Host-level system metrics snapshot from the backend SSE stream. */
export type MetricsSnapshot = {
  hostname: string;
  cpu: {
    samples: number[]; // ring buffer, 60 entries
    current: number;   // latest percentage 0-100
    cores: number;     // logical CPU count
  };
  memory: {
    used: number;  // bytes
    total: number; // bytes
  };
  load: {
    avg1: number;
    avg5: number;
    avg15: number;
    cpus: number;
  };
  disk: {
    used: number;  // bytes
    total: number; // bytes
  };
  uptime: number; // seconds
};

/** A single listening TCP service on the host (from the `event: services` SSE
 *  broadcast). `process`/`pid` are best-effort process attribution (lsof on
 *  both darwin and Linux) and absent when attribution is unavailable — e.g. a
 *  root-owned listener invisible to a non-root lsof still appears, bare. */
export type Service = {
  port: number;
  process?: string;
  pid?: number;
};

/** Host listening-services snapshot from the backend SSE stream. */
export type ServicesSnapshot = {
  services: Service[];
};

/** Reconciled context-window occupancy and generation throughput from
 *  `@rk_pane_context_usage`. */
export type PaneContextUsage = {
  usedTokens: number;
  capacityTokens?: number;
  percent?: number;
  outputTokens?: number;
  tps?: number;
  model?: string;
  effort?: string;
  observedAt: string;
  agentSession: string;
};

/** A single tmux pane within a window. */
export type PaneInfo = {
  /** Terminal command execution from tmux OSC 133 markers. */
  commandRunning?: boolean;
  agentState?: string;
  agentSessionRef?: string;
  agentResultId?: string;
  agentInterrupted?: boolean;
  lastTurnModel?: string;
  lastTurnEffort?: string;
  agentFailed?: boolean;
  paneId: string;
  paneIndex: number;
  cwd: string;
  command: string;
  isActive: boolean;
  gitBranch?: string;
  /** Reconciled agent CLI provider (`@rk_pane_agent_session` prefix, e.g. `claude`, `pi`). */
  agentProvider?: string;
  /** True when `cwd` no longer exists on disk (e.g. an archived worktree
   *  deleted out from under a still-live pane). The cwd row renders a
   *  "(deleted)" marker when set. */
  cwdMissing?: boolean;
  /** Reconciled context usage for this pane's live agent session. */
  contextUsage?: PaneContextUsage;
};

/** One note on a tracked item — the operator's per-item memory. `at` is unix
 *  seconds; `by` is `user` | `run` | `chat`. */
export type OperatorNote = {
  at: number;
  by: string;
  text: string;
};

/** One item of the operator's tracked list (rk's operator state file's
 *  `tracked:`, or fab's while no rk file exists — every kind, pane-bearing or
 *  not, done or not), stamped onto every session of the server like the tick
 *  facts. `windowId` is set when the item's pane resolves to a live window.
 *  Only the newest note and the note count ride the payload; the full list is
 *  `getOperatorNotes`. Display only. Absent on payloads from an older
 *  backend. */
export type OperatorTrackedItem = {
  id: string;
  kind?: string;
  refs?: string[];
  pane?: string;
  windowId?: string;
  repo?: string;
  session?: string;
  stage?: string;
  agent?: string;
  branch?: string;
  paused?: boolean;
  doneAt?: number;
  addedAt?: number;
  updatedAt?: number;
  latestNote?: OperatorNote;
  noteCount?: number;
};

/** A tmux session with its windows and optional fab enrichment. */
export type ProjectSession = {
  name: string;
  /** Color value descriptor: "4" for a single ANSI index, "1+3" for a blend. */
  sessionColor?: string;
  /** Tmux session id (`$N` form, from `#{session_id}`) — the canonical target
   *  handle. Absent on payloads from an older backend. */
  sessionId?: string;
  /** Session working directory (`#{session_path}`), raw. Absent on payloads
   *  from an older backend; display abbreviation is a frontend concern. */
  sessionPath?: string;
  /** A single bottom tmux status row, confirmed by the backend. */
  bottomStatus?: boolean;
  /** Row flair state: ""/absent (no flair) | "rain" | "scan" | "nyan" |
   *  "naruto" | "onepiece" | "pacman" | "matrix" | "aquarium" | "nemo" |
   *  "roadrunner" | "invaders" | "cube" | "warp" | "spidey" | "ironman" |
   *  "noon".
   *  Decoration only (FLAIR_STATES in themes.ts) — an ambient CSS-only overlay
   *  with no status semantics. */
  flair?: string;
  /** The group's agent preset (`@rk_ses_agent_preset`) on the wire key
   *  `agent_preset`; absent when unset. Read by the session flyout card. */
  agent_preset?: string;
  /** True for a nonempty `_rk-operator` session containing only operator or
   *  operator-run windows, or a nonempty `_rk-conductor` session containing only
   *  conductor windows. Session lists omit hidden sessions. The payload
   *  includes them and their windows for direct access. */
  hidden?: boolean;
  /** Size-arbitrating clients attached to this session, derived server-side
   *  from `tmux list-clients` (control-mode/ignore-size attaches and unsized
   *  clients excluded; group-copy attaches count against the leader row). The
   *  grid is the diagnostic payload — it identifies the clamping client.
   *  Absent on zero-viewer sessions and on payloads from an older backend.
   *  Identity keys are additive and optional: `kind` is "rk" (a relay-forked
   *  attach, enriched with the closed-set `device` tag and the display-only
   *  `peer`) or "tty" (tmux-only facts); `createdAt`/`lastActiveAt` are
   *  absolute unix seconds (never counters — the SSE hub dedups the sessions
   *  JSON), age/idle derived at render. An old-backend payload carries only
   *  width/height and must still render. */
  viewers?: {
    width: number;
    height: number;
    kind?: "rk" | "tty";
    pid?: number;
    device?: "phone" | "tablet" | "desktop" | "desktop-shell" | "unknown";
    peer?: string;
    createdAt?: number;
    lastActiveAt?: number;
  }[];
  /** Per-server operator-watchdog facts, stamped onto every session of the
   *  server by the FetchSessions join (one operator loop per server, so the
   *  value is identical across that server's sessions): `operatorLastTickAt`
   *  is the operator's last watchlist tick (unix seconds, 0/absent = never),
   *  `operatorStale` is the server-side derived staleness verdict (tick older
   *  than the watchlist stale threshold). Consumers read these verbatim —
   *  never re-derive the threshold client-side. Absent on payloads from an
   *  older backend. */
  operatorLastTickAt?: number;
  operatorStale?: boolean;
  /** The operator's whole tracked list (the operator state file's
   *  `tracked:` — every kind, pane-bearing or not, done or not), stamped onto
   *  every session of the server like the tick facts. The Tasks
   *  segment lists these; display only — nothing in rk acts on them. An
   *  empty array when the operator state file exists but tracks nothing;
   *  absent on payloads from an older backend or when the file is absent
   *  (fall back to the `monitored`-derived rows). */
  operatorTracked?: OperatorTrackedItem[];
  windows: WindowInfo[];
};

export type PrRef = {
  url: string;
  number: number;
  repo?: string;
  state?: "open" | "merged" | "closed";
  isDraft?: boolean;
  checks?: "pass" | "fail" | "pending" | "none";
  review?: "approved" | "changes_requested" | "review_required" | "none";
  fetchedAt?: string;
};

/** A single tmux window within a session. */
export type WindowInfo = {
  windowId: string;
  width?: number;
  height?: number;
  sizePinned?: boolean;
  index: number;
  name: string;
  worktreePath: string;
  activity: "active" | "idle";
  isActiveWindow: boolean;
  paneCommand?: string;
  activityTimestamp: number;
  /** Color value from the `@rk_win_color` window option — a legacy numeric/blend
   *  descriptor ("4" / "1+3"); the backend only validates/stores this vocabulary
   *  (ValidateColorValue). Family names ("orange") are frontend read aliases that
   *  resolve 1:1 to a family (resolveFamily) — the picker maps them back to the
   *  legacy descriptor at the write seam (familyToLegacy). Drives the row's hue
   *  (label axis). */
  color?: string;
  /** Left-gutter marker state from `@rk_win_marker`: `<mode>[:<stage>]`, with
   *  manual, auto, or blocked mode and stage 1–3; empty means no marker. An
   *  independent label axis from `color` — see docs/specs/themes.md. */
  marker?: string;
  /** Row flair state, from the `@rk_win_flair` window option: ""/absent (no
   *  flair) | "rain" | "scan" | "nyan" | "naruto" | "onepiece" | "pacman" |
   *  "matrix" | "aquarium" | "nemo" | "roadrunner" | "invaders" | "cube" |
   *  "warp" | "spidey" | "ironman" | "noon". Decoration
   *  only (FLAIR_STATES in themes.ts) — an ambient CSS-only overlay with no
   *  status semantics. */
  flair?: string;
  /** Role read from `@rk_win_role`. The sidebar pins the server's single
   *  `operator` window. The launcher owns the `operator-run` and `conductor`
   *  roles. Empty or absent means the window has no role. */
  role?: string;
  /** Free-text one-line status note, from the `@rk_win_note` window option —
   *  user/agent-authored annotation (the marker/flair user-preference class,
   *  not derived state). Absent when the option is unset (degrade-to-absent:
   *  no note row renders anywhere). Rendered with its relative age; notes
   *  older than 24h render dimmed (faded, never hidden or auto-expired). */
  note?: string;
  /** Unix-seconds write time from the note's epoch prefix (`<epoch>:<text>`
   *  schema); absent/0 for tolerant-parse notes (text-only, no age shown). */
  noteEpoch?: number;
  /** The tab's own agent preset, from the `@rk_win_agent_preset` window option
   *  (a one-off pick made when the tab was spawned). Absent when unset; the
   *  group's and the workspace's presets are separate scopes. */
  agentPreset?: string;
  /** Generic agent-lifecycle state from the `@rk_pane_agent_state` pane option:
   *  `active` (turn in progress) | `waiting` (blocked on a human — permission
   *  prompt / question dialog) | `idle` (at rest). Empty/absent = unknown.
   *  Window-level rollup with precedence `waiting > active > idle`. See
   *  docs/specs/agent-state.md. */
  agentState?: string;
  /** Agent-state duration (e.g. `2m`), computed server-side from the option's
   *  epoch for any known state (`active` included); consumers render it only
   *  for the `idle` and `waiting` rest states. Empty for unknown states. */
  agentIdleDuration?: string;
  /** The split that contributed this status. Actions still target the active pane. */
  statusPaneId?: string;
  agentFailed?: boolean;
  /** Window-level rollup of the panes' reconciled context usage (active pane
   *  first, else first set). */
  contextUsage?: PaneContextUsage;
  fabChange?: string;
  fabStage?: string;
  /** Pipeline state of the displayed stage from `fab pane map` `display_state`
   *  (`active`/`ready`/`done`/`failed`/`pending`/`skipped`); absent when fab
   *  reports null or omits the field (fab < 2.1.7). */
  fabDisplayState?: string;
  /** PR URL / number from `fab pane map` (Layer 1 — filesystem, cheap). */
  prUrl?: string;
  prNumber?: number;
  /** Live PR status from the in-memory prstatus collector (Layer 3 — attached
   *  by the SSE hub only for change-bound windows). */
  prState?: "open" | "merged" | "closed";
  prChecks?: "pass" | "fail" | "pending" | "none";
  prReview?: "approved" | "changes_requested" | "review_required" | "none";
  prIsDraft?: boolean;
  /** ISO timestamp (RFC3339) of when the joined PR status was last fetched by
   *  the viewer-wide collector. Collector-join-owned (set on a URL hit, absent
   *  on a miss); surfaced as the row flyout card's "checked Xs ago" freshness line. */
  prFetchedAt?: string;
  /** Deduplicated pull requests associated with this tab (primary PR at index
   *  0, followed by other open PRs — failing first — then merged/closed PRs). */
  prs?: PrRef[];
  /** The tab's surface layout, from the `@rk_win_layout` window option
   *  (`<shape>:<surface>[,<surface>…]`). Empty/absent renders `single:tty`.
   *  Read-side is tolerant: the raw value rides through unvalidated (validation
   *  is write-side; consumers parse). */
  layout?: string;
  /** Where each of this window's surfaces is currently held when borrowed into
   *  another tab: surface kind (`tty`/`web`/`code`) → holder window id (e.g.
   *  `@7`). Derived server-side from every window's parsed layout (a foreign
   *  leaf `@A/<kind>` in window W's layout sets `A.awayIn[kind] = W`);
   *  absent when nothing is away (the backend's omitempty) and on payloads
   *  from an older backend. */
  awayIn?: Record<string, string>;
  /** The dense `@rk_win_web_<n>` family: slots 1..N walked in order, stopping
   *  at the first empty (a hand-written gap degrades to the prefix). Index 0 is
   *  tmux slot 1. */
  webTabs?: string[];
  /** The server-derived repo-relative display prefix of each `webTabs` slot's
   *  serve root, index-aligned with `webTabs` (`internal/sessions`
   *  `deriveWebPath`): `""` = no prefix, `"docs/wiki"` in-repo,
   *  `"loom:docs/wiki"` for a repo other than the window's. Absent when no slot
   *  has one and on older backends; a length mismatch with `webTabs` means
   *  "no prefix" (see `alignedWebPaths`). */
  webPaths?: string[];
  /** The 1-based index into `webTabs` the web surface shows, from
   *  `@rk_win_web_active`. 0/absent when no tabs; a non-numeric or out-of-range
   *  stored value clamps to 1 backend-side (degrade, never error). */
  webActive?: number;
  /** The absolute folder the code surface opens, from `@rk_win_code_root`.
   *  Empty/absent when unset. */
  codeRoot?: string;
  /** The window's code folder, derived server-side from the active pane's cwd
   *  (`internal/sessions` `deriveGitRoot`): the git toplevel when inside a
   *  repo, else the raw cwd itself; empty/absent only when no cwd is
   *  resolvable at all. The per-window half of the code lens/surface
   *  availability gate (`hasCode`); keyed by the resolved folder so editor
   *  state follows the code. */
  gitRoot?: string;
  /** Window-level rollup of the panes' `@rk_pane_agent_session` pane option
   *  (active-pane-first, else first pane) — the window's agent session
   *  identity. `agentProvider` is the routing key (e.g. `claude`);
   *  `agentSessionRef` is the provider session id. Both are emitted by the
   *  backend on every `/api/sessions` response and SSE `sessions` event
   *  (rollupAgentSession, internal/sessions/sessions.go). Empty/absent = no
   *  agent session for this window. */
  agentProvider?: string;
  agentSessionRef?: string;
  /** Server-derived fork capability (deriveAgentCanFork, internal/sessions):
   *  true when the window's rolled-up agent CLI can fork a chat (gig's
   *  can.fork fact) — the gate for the fork action, so the affordance shows
   *  exactly when the fork endpoint would accept the request. Absent = false
   *  (the frontend never infers it from the provider name). */
  agentCanFork?: boolean;
  /** Server-derived export capability (deriveAgentCanExport, internal/sessions):
   *  true when the window's rolled-up agent identity has a locatable
   *  conversation and its CLI supports gig chat export (gig's can.export fact).
   *  Absent = false. */
  agentCanExport?: boolean;
  /** A recognized agent pane can supply visible output for Fix tab name. */
  agentPaneAvailable?: boolean;
  /** Server-derived conversation-access capability (deriveConversationAvailable,
   *  internal/sessions): true when the window's reconciled agent identity
   *  resolves to a readable conversation — the daemon's chat locator (gig's
   *  chat facts) answers for it. Annotate tab requires this capability.
   *  Absent = false. */
  conversationAvailable?: boolean;
  /** True when the ACTIVE pane's application is on tmux's alternate screen
   *  (rollup of the pane's `alternate_on`, derived server-side in
   *  FetchSessions). Alt-screen panes have no scrollback, so a server-side
   *  `capture-pane -S -` history capture is structurally empty for them — the
   *  export menu disables its "full history" row and the palette omits the
   *  action while this is true. The backend emits it on every window (false =
   *  normal screen); optional here only for partial test fixtures — consumers
   *  treat absent as false. */
  altScreen?: boolean;
  /** Operator-watchlist tier: FetchSessions joins the operator state file's
   *  tracked list (rk's, fab's while no rk file exists) onto each window by
   *  pane ID. `monitored` is true when any pane matches a watchlist entry;
   *  the remaining fields are that entry's identity facets (change key,
   *  stage, repo, branch, agent). All absent on unwatched windows and on
   *  payloads from an older backend. */
  monitored?: boolean;
  monitoredChange?: string;
  monitoredStage?: string;
  monitoredRepo?: string;
  monitoredBranch?: string;
  monitoredAgent?: string;
  /** Done-trail marker from the `@rk_win_owner` window option — a closed set,
   *  currently only "operator" (the operator finished with this window).
   *  Absent when unset and on payloads from an older backend. Feeds the `opr`
   *  register's done head only when the window is NOT on the watchlist —
   *  `monitored` wins over `owner` (getOperatorParts in sidebar/registers.ts).
   *  Carries no status-dot semantics. */
  owner?: "operator";
  panes?: PaneInfo[];
};
