---
description: "Agent lifecycle, session identity, and context usage: the three-state tmux convention, @rk_pane_context_usage and @rk_pane_step_start, liveness reconciliation, window rollup and duration, the `xk agent hook` writer, hook placement delegated to gig (`gig events install --by hexokit`), and `xk agent teardown`. Covers Codex effective-reviewer and question projection, root ownership, bounded read-only runtime reconciliation, fallback limits, and unknown transition epochs."
type: memory
---
# Agent-State Tier (`@rk_pane_agent_state`)

The generic agent-lifecycle tier: a tmux **pane** user option that any agent
harness writes and HexoKit reads natively. (260705-dmex) The cross-repo
contract lives in [`docs/specs/agent-state.md`](../../specs/agent-state.md) (this
memory file records what run-kit actually implemented).

## Two-Tier Ownership Model

Agent status splits into two tiers with distinct owners:

- **Tier 1 — fab pipeline state** (change / stage / display-state): owned by the
  fab pipeline, derived natively per pane from `.fab-status.yaml` →
  `.status.yaml` (`internal/fabstatus` — see
  [tmux-sessions](/hexokit/tmux-sessions.md) § Fab-Tier Derivation). Stays
  fab's.
- **Tier 2 — generic agent-lifecycle state** (`active` / `waiting` / `idle`):
  owned by HexoKit, carried in the `@rk_pane_agent_state` tmux pane user option,
  written by agent-harness hooks for **any** agent (Claude, codex, copilot,
  gemini, opencode, …) in **any** directory under **any** workflow.

Per constitution **Principle X — Hooks Carry Only the Underivable**, hooks push
only ephemeral in-flight lifecycle state; everything derivable (PR links,
branches, worktrees) is derived server-side — which is why PR links use branch→PR
derivation (see [architecture](/hexokit/architecture.md)
§ Backend Libraries → `internal/prstatus`, § Branch→PR Derivation). (260705-dmex)

## The Convention

| Property | Value |
|----------|-------|
| Option | `@rk_pane_agent_state` (const `tmux.AgentStateOption`) |
| Scope | tmux **pane** user option (`set-option -p`) — a new scope class alongside window (`-w`), server (`-s`), and session-scoped options |
| Value | `"<state>:<epoch_seconds>"` |
| States | `active` (`tmux.AgentStateActive`) \| `waiting` (`tmux.AgentStateWaiting`) \| `idle` (`tmux.AgentStateIdle`) |
| Example | `waiting:1751790000` |

The epoch suffix is **mandatory** — readers compute the state's age from it
(idle/waiting rest durations, and `active`'s age as the downstream staleness
signal for a lost write). Values MAY carry a third `:<pid>` segment (the agent process's pid, for the
PID-liveness reconciler); the schema is `<state>:<epoch>[:<pid>]`, formatted by
the pure `formatAgentStateValue(state, epoch, pid)` in `cmd/xk/agent_hook.go`. The
option name and public state constants live in
`app/backend/internal/tmux/tmux.go` (`AgentStateOption`,
`AgentStateActive`/`Waiting`/`Idle`); `cmd/xk/agent_setup.go` and
`cmd/xk/agent_hook.go` alias them. `AgentState` is a named string type
(`type AgentState string`, with `String()`) whose zero value is
`AgentStateUnknown = ""`; `tmux.ParseAgentState(token) AgentState` maps any token
outside `active|waiting|idle` (including `""`) to `AgentStateUnknown`. The
`PaneInfo`/`WindowInfo` fields, `PaneAgentState`, `rollupAgentState` and the
operator pane snapshot all carry `tmux.AgentState`; "unknown" is compared against
`tmux.AgentStateUnknown`, never a bare `""`. The JSON wire is the plain string.
Same-spelled tokens in other domains (`WindowActivity*`, `FabDisplayState`, the
codex/fab status packages, the JS hook templates) are different sets and stay
untyped. The leaf `internal/codexstate` package carries
three private constants with the same wire tokens and does not import tmux.

**State semantics**: `active` = a turn is in progress without a known pending
human request; `waiting` = a **human** response is pending (permission prompt,
elicitation/question dialog), including an asynchronous question while other
work continues; `idle` = turn complete, at rest. `idle` is also
semantically true of a freshly started session, which is what the SessionStart
boot stamp exploits (see § Boot-Ready Signal).

## Backend Native Read (`internal/tmux`)

`#{@rk_pane_agent_state}` is field 8 (0-indexed) of the **12-field** `paneFormat`
`list-panes` format string (`window_id`, `pane_id`, `pane_index`,
`pane_current_path`, `pane_current_command`, `pane_active`, `#{@rk_agent_state}`,
`alternate_on`, `#{@rk_pane_agent_state}`, `#{@rk_pane_chat}`,
`#{@rk_pane_agent_session}`, `pane_pid`) —
**dual-read** with the retired unscoped name at field 6: `parsePanes` resolves
`agentStateRaw` as field 8 when non-empty else field 6 (lines with fewer than 12
fields are skipped). Field 11 (`pane_pid`) is the `xk mux panes` liveness-walk
root (`PaneInfo.PanePID`, `json:"-"`; see
[agent-messaging](/hexokit/agent-messaging.md)). It costs **zero extra subprocess** — it rides the existing
`list-panes` call `ListWindows` already issues per session. The same dual-read
applies to the agent-session fields: `agentSessionRaw` = field 10
(`#{@rk_pane_agent_session}`) when non-empty else field 9 (`#{@rk_pane_chat}`,
the fallback name carried for one release). (260904-bf1l-agent-session-identity-rename)

`PaneInfo` carries two serialized agent-state fields: `AgentState tmux.AgentState`
(`json:"agentState,omitempty"`, `active|waiting|idle`, empty = unknown) and
`AgentStateEpoch int64` (`json:"agentStateEpoch,omitempty"`, 0 = unknown), plus
the unserialized `AgentPID int` (`json:"-"` — the reconciled pid segment, 0 when
absent or stale, zeroed together with `AgentState`; the `xk mux panes`
liveness-walk cross-check pid). All are parsed and reconciled in `parsePanes`
(which skips a line with fewer than 12 fields):

- **`parseAgentState(raw string) (AgentState, int64, int)`** — pure helper. Trims, splits
  on the **last** `:` (defensive; state tokens never contain a colon so it equals
  a first-colon split for valid input), validates the state via `ParseAgentState`
  and the epoch via `strconv.ParseInt(base 10, 64)`. An empty value, a value
  lacking the colon, an unknown state token, or a non-integer epoch all yield
  `(AgentStateUnknown, 0, 0)` — degrades to unknown, never panics.
- **Shell-command reconciler** — applied in `parsePanes` right after parse: if
  `tmux.IsShellCommand(command)` (the pane's `#{pane_current_command}` is one of
  the set `shellCommands = {sh, bash, zsh, fish, dash, ksh, tcsh, csh, nu}`,
  matched case-sensitively — the ONE shell predicate, also read by the `xk mux
  send` unknown-state warning and as the `xk mux panes` liveness-walk trigger;
  see [agent-messaging](/hexokit/agent-messaging.md)),
  **both** `AgentState` and `AgentStateEpoch` are zeroed regardless of a leftover
  option value. This auto-clears a stranded `active` left by an Esc-interrupted or
  killed agent (the guppi lesson) — a real agent command like `claude` keeps its
  state. The reconcile decision itself lives in the shared
  **`agentStateStale(pid, command)`** helper: a pid-carrying value is trusted iff
  the agent process is alive (kill-0 liveness), and a legacy two-segment value
  falls back to the shell-command heuristic.

**Single-pane read for the `xk mux` verbs** — `PaneAgentState(ctx, paneID,
server) (AgentState, error)` (`internal/tmux/pane_target.go`) reads ONE pane's
`#{pane_current_command}` + `#{@rk_agent_state}` + `#{@rk_pane_agent_state}` via
`display-message -pt` (requesting both names), prefers the new name when
non-empty (`parsePaneFacts` field 4 over field 3 — the same new-wins rule
`parsePanes` applies to fields 9/6), parses via `parseAgentState`, and reconciles
through the SAME `agentStateStale` helper `parsePanes` applies — one reconcile
decision, never a divergent copy. An
absent, unparseable, or reconciled-away value reads as `""` (unknown, never
partial trust); a tmux failure (e.g. a dead pane) is the error return. It backs
the two first-party CLI readers of the convention: the **`xk mux send`
agent-state gate** and the **`xk mux await` observer** (both in
[agent-messaging](/hexokit/agent-messaging.md)).

### Codex waiting reconciliation

Both `ListWindows` and `PaneFactsCtx` apply `reconcileCodexWaiting` after the
normal state/identity liveness checks. Only panes with provider `codex` and
state `waiting` qualify. `internal/codexstatus` reads `thread/read` summaries
over the managed daemon's local Unix WebSocket at
`$CODEX_HOME/app-server-control/app-server-control.sock`, using the **rk
process's** `CODEX_HOME` or `~/.codex`. It does not discover per-pane home
overrides, start a daemon, resume a thread, subscribe, or mutate tmux or Codex.

A batch uses one connection, at most 32 distinct valid session UUIDs, a shared
300 ms deadline including the transcript projection, a 2 MiB message limit,
and a 64-message response loop bounding intervening notifications. A matching
thread can replace `waiting` with `active` only when `activeFlags` is explicitly
empty, or with `idle` when no flags are set. In either case its returned
transcript path must validate the same root session and prove that **no
question is pending** through the shared `internal/codexstate` projection.
Pending async or blocking questions preserve attention even when the runtime
reports active or idle. (a24w)

Standalone `--no-daemon`, unavailable/incompatible sockets, unknown
status/flags, missing or mismatched paths, invalid/incomplete/concurrently
appended transcripts, transcripts over the 8 MiB projection window, and IDs
outside the bounded batch leave hook state unchanged. Manual approval can
therefore remain waiting until a later lifecycle hook, such as `PostToolUse`.
The runtime fields and transcript format are version-sensitive; compatibility
is verified against Codex 0.164.0.

When this projection changes state, `AgentStateEpoch` becomes **0 (unknown)**
in both readers: the runtime summary supplies no transition timestamp.
Duration and idle-backoff consumers receive that same state/epoch pair and
cannot reuse the preceding permission-wait age. A subsequent native hook
supplies its own epoch. The underlying hook options remain unchanged, and
each read derives the result again without a durable marker, cache, watcher,
or client polling loop. (a24w)

## Window Rollup + Duration (`internal/sessions`)

`WindowInfo.AgentState` / `AgentIdleDuration` (JSON `agentState` /
`agentIdleDuration`) are a window-level rollup over the window's panes
(post-reconciler) computed rk-side in `FetchSessions`.

- **`rollupAgentState(panes []tmux.PaneInfo, nowUnix int64) (state tmux.AgentState, duration string)`**
  — pure helper (mirrors the `parseWindows`/`parsePanes`/`applyActiveWindow`
  split). Precedence `waiting > active > idle` via `agentStatePrecedence`
  (`waiting`=3, `active`=2, `idle`=1, unknown/empty=0) — the highest-ranked pane
  wins, so a split window with one `waiting` pane is a `waiting` window. Panes
  with no agent contribute nothing.
- **Duration** is computed from the winning pane's `AgentStateEpoch` for **any
  known state** with `epoch > 0` — `active` carries its age too, because a lost
  `idle` write on a live agent reads as a fresh `active` indefinitely (the
  pid-liveness reconciler trusts a live pid, so nothing else ever flags it);
  unknown produces `""`. The SPA renders the duration only for the two rest
  states (`waiting`/`idle`) — the machine surfaces (`xk mux panes`, `xk mux
  capture` — see [agent-messaging](/hexokit/agent-messaging.md)) carry it for
  `active` as well.
- **`tmux.FormatAgentDuration(elapsedSeconds int64) string`** — the `Ns`/`Nm`/`Nh`
  floor-division style (`<60s`→`Ns`, `<3600s`→`Nm`, else `Nh`;
  non-positive → `""`), byte-compatible with fab's duration-string format so the
  frontend surface is unchanged. It lives in `internal/tmux`, so the sessions
  rollup and the operator check's `agent_state` delta format durations through one function.

`FetchSessions` calls the rollup per window inside the enrichment loop
(`nowUnix := time.Now().Unix()` captured once for the whole loop).

## `xk agent hook` — Hook Logic in the Binary (`cmd/xk/agent_hook.go`)

The hook body gig installs into each CLI's config is a stable
*interface*: `gigfacts.HookArgv` builds `<rk> agent hook --agent {cli}
--chat-field={chat_field} --mid-turn-sources={mid_turn_sources}
--idle-field={idle_field} --hook-format=1 {moment}` and gig substitutes its
placeholders per CLI and moment at install time. Runtime logic lives in this Go
subcommand and its shared projection packages; binary-only fixes apply to
existing installed lines, and an ordinary xk upgrade needs no setup because the
line's format constant (`gigfacts.HookFormat`) changes only when the line does.
(260707-qfps) (a24w) The canonical invocation is `xk agent hook … <moment>` —
the `hook` member of the `agent` family (`agent.go`); the old root form
`xk agent-hook <state>` is a **permanent hidden alias** (never deprecated, never
warns — installed hook lines carry that literal frozen at install time, so it
must resolve silently forever; cli-layering delegation rule 3). Both instances
are factory-built (`newAgentHookCmd`) off the one `runAgentHook` core with the
flags bound per-instance, and both carry the complete never-fail machinery
below. (260815-r2wp-agent-family) `--agent` is gig's CLI name (any token
matching gig's grammar `^[a-z][a-z0-9-]*$`; a process name such as `kimi-code`
canonicalizes to the CLI through the seed cache). The positional is one of
gig's moments or a legacy token — see § Moment and Fact Resolution.

**Never-fail contract — always exit 0.** Claude Code treats hook exit code 2 as
blocking and other non-zero exits as warnings, copilot's preToolUse command hooks
are fail-closed on non-zero exit (the wrapper's guaranteed exit 0 is what makes
the active mapping safe there) (nnqu), and `main`'s `execute()`
`os.Exit(1)`s on any error `rootCmd.Execute()` returns — so the command must
swallow **every** cobra parse-error class ITSELF, before it can propagate. Cobra
surfaces four distinct classes before `RunE`, each needing its own neutralizer:

- `RunE` always returns `nil` (arg-count is re-checked inside it → silent no-op).
- `Args: cobra.ArbitraryArgs` disables cobra's arg-count validation.
- `FParseErrWhitelist{UnknownFlags: true}` absorbs unknown flags.
- `SetFlagErrorFunc(… → nil)` (in `init()`) swallows KNOWN-flag parse errors
  (e.g. `--agent` present with its value missing) — the one class the other three
  miss.

Plus `SilenceErrors`/`SilenceUsage` so cobra prints nothing on any of these
paths. (Locked in by `TestAgentHookCmdNeverErrorsOnMalformedInvocation`.)

### Moment and Fact Resolution

There is no runtime registry and no table of agent CLIs in the hook path.
`agentHookMoment` is a named type with constants, `parseAgentHookMoment` and an
`//exhaustive:enforce` `token()` switch:

| Positional | Writes |
|------------|--------|
| `active`, `turn_start`, `tool_start`, `tool_end` | `active` |
| `waiting` | `waiting` |
| `idle`, `session_end` | `idle` |
| `stamp`, `session_start` | the session stamp plus the boot `idle` write (withheld on a mid-turn source) |
| anything else | silent no-op |

Each fire resolves three payload facts — the chat-id field, the mid-turn
sources, and the optional idle-gate field — by one rule (`resolveHookFacts`):
a **present** flag (`cmd.Flags().Changed`) is authoritative even when empty; an
**absent** flag is read from the seed cache's `events.payload` (a line an older
xk wrote carries no flags); with neither, the facts stay empty and
`midTurnKnown` is false. gig is never run on a hook fire. A fire with unknown
facts still writes the state and stamps nothing it cannot resolve: no chat id →
no session stamp; unknown mid-turn sources → the boot `idle` write is withheld
(fail-safe against clobbering a live `active`).

`cachedHookCLI` reads the seed cache once (`gigfacts.ReadCache`) and resolves
the CLI by name, then by process name (`LookupComm`) — so a hand-written
`--agent kimi-code` line still resolves to `kimi`. `canonicalAgentName` accepts
any token matching gig's grammar and uses the resolved CLI name as the
`@rk_pane_agent_session` prefix. An unknown or malformed `--agent` is a silent
no-op (exit 0, writes nothing). Process facts for the ancestor walk come from
the same cached CLI's `process` block.

**Flow** (`runAgentHook`, the testable core): (1) `$TMUX_PANE` guard — unset →
exit 0 with no subprocess; (2) parse the moment (unknown → no write) and resolve
the CLI from the cache; (3) canonicalize `--agent`; (4) read the stdin payload
once (`readHookInput`) and apply the gates (Codex lifecycle/ownership
projection, the idle-gate field, the mid-turn-source boot gate — see § Codex
Lifecycle Projection and § Agent Session Identity → Writer); (5) resolve the pid
via the ancestor walk; (6) write the pane option(s). Every failure path is
silent and returns without error.

**Comm-validated ancestor walk** (`resolveAgentPID(ctx, startPPID, proc gigfacts.Process)`, bound
**5**): walks up from `os.Getppid()` comparing each ancestor against the CLI's
gig process facts, returning the first match's pid or **0** (→ pid segment
omitted, never a wrong pid). An ancestor matches when its comm is one of the
CLI's `process.comm` names, or — gig's host rule, how a script CLI such as
gemini (a node script) is recognized — when its comm equals `process.host` and
the basename of its first argument (the SCRIPT path, argv[1]) equals
`process.binary`; the host rule takes precedence for an ancestor whose comm IS
the host, so a bare interpreter running another script never matches. With no
cache there are no process facts and the walk returns 0. The bound is **5**
because the delegation adds a wrapper layer
(`claude → hook shell → sh -c → rk`, and `sh` may
or may not exec the final `rk`). Raw `$PPID` is wrong here — harnesses spawn hooks
through an *ephemeral* shell that exits when the hook finishes, so `$PPID` records
that dead wrapper (the reader's PID-liveness check would then suppress every
value). Arguments are read with their boundaries intact — Linux
`/proc/<pid>/cmdline`, macOS `sysctl kern.procargs2` (native little-endian
argc, saved exec path, NUL padding, then the NUL-terminated argv; a space in a
script path stays one argument), other platforms a `ps` fallback that cannot
preserve spaces (a miss, never a wrong pid). The process-inspection primitives:

- **comm** (`processCommImpl`) **delegates to `resolveCommand`** in
  `daemon_portowner.go` (same package — Linux reads `/proc/<pid>/comm` with no
  subprocess, else shells to `ps -o comm=`), reused rather than re-implemented so
  the two comm-resolution sites can't drift.
- **ppid** (`processPPIDImpl`): Linux reads the `PPid:` line of
  `/proc/<pid>/status` (line-keyed, so the `/proc/<pid>/stat` comm-with-parens
  field-indexing hazard does NOT apply — via the pure `parseProcStatusPPID`);
  elsewhere `ps -o ppid= -p` via `exec.CommandContext` with `agentHookCmdTimeout`
  (5s). The `/proc` fast paths avoid ~4 subprocess spawns per hook fire on the
  common Linux host.
- All are indirected through package-level func-var seams (`processCommFn` /
  `processPPIDFn` / `processArgsFn`) so the walk is unit-testable without a
  real ancestor chain (mirrors `agentProcessAlive` / `findPortOwner`).

**Batched tmux I/O (`readHookPaneSnapshot` + `hookOptionBatch`)**: every hook
fire makes **0 `gig` calls** and at most **2 `tmux` invocations** (≤ 1 read + ≤ 1
write) (393a):

- **Read** (`readHookPaneSnapshot`): lazily executes at most **one**
  `tmux [-S <socket>] display-message -p -t <pane>` fetching
  `#{@rk_pane_agent_state}\t#{@rk_pane_agent_session}\t#{@rk_pane_context_usage}\t#{@rk_pane_step_start}`
  (only when `pid > 0` for `nestedPaneAgent` or on `stamp`/`session_start`
  session-rotation checks; 0 reads otherwise). Indirects through
  `agentHookTmuxOutput`.
- **Write** (`hookOptionBatch`): collects all pane-option writes and unsets for
  the fire in semantic order — `@rk_pane_agent_turn` (before state so
  cancellation evidence never races `idle`), dual-written
  `@rk_pane_agent_state`/`@rk_agent_state`, dual-written
  `@rk_pane_agent_session`/`@rk_pane_chat`, `@rk_pane_agent_result`, and
  `@rk_pane_step_start` / compaction & rotation unsets — and flushes them in
  **one** `tmux [-S <socket>]` exec chaining discrete `";"` argv elements (no
  shell — Constitution §I) via `agentHookTmuxRun` with a 5s timeout. The
  dual-write keeps both the scope-named option and the retired unscoped name
  current during the deprecation window.

The server is targeted via `-S <socket>` derived from **`tmux.OriginalTMUX`, NOT
`os.Getenv("TMUX")`**: `internal/tmux`'s `init()` strips `$TMUX` from the process
(so the daemon's bare tmux calls hit the default socket), and importing that
package here triggers that strip; `OriginalTMUX` captures the caller's real socket
in a var initializer that runs before `init()`. This is the established seam —
same one `riff.go` / `context.go` use. Deriving `-S` from it (rather than relying
on the child re-exporting `$TMUX`) also survives hook contexts like
`tmux run-shell` that set `$TMUX_PANE` but not `$TMUX`. `tmuxSocketArgs` splits
the `<socket>,<pid>,<session>` `$TMUX` value on the first comma; empty/malformed →
bare invocation (default socket, best effort — the never-fail contract holds).

**Known gap — the tmux exec has the same upgrade-window class.** `xk agent hook`
execs `tmux` via PATH (through the tmux guard shim → brew symlink), so a **tmux**
upgrade re-opens the same dangling-binary window for the write itself that the
launcher-first hook line narrows for the rk binary. Not addressed — recorded as
the residual gap.

## Codex Lifecycle Projection

`cmd/xk/agent_hook_codex.go` passes Codex payload fields to
`internal/codexstate.HookState` before either state or identity is written.
The installed state token is a default refined by `hook_event_name`, tool
input/output, the current prompt, and the hook-supplied transcript's effective
turn context. The following behavior is verified against Codex 0.164.0. (a24w)

| Signal | Result |
|--------|--------|
| `PermissionRequest` | `waiting` only when the effective `turn_context.approvals_reviewer` is `user`; `auto_review` or unknown reviewer remains `active`, unless a known pending question requires `waiting` |
| `PreToolUse` for nonempty `request_user_input` in Plan mode | `waiting`; the blocking call remains pending across unrelated tool events until its matching call-ID result, `Stop`/`task_complete`, or explicit cancellation |
| `PostToolUse` for nonempty `request_user_input_async` with `accepted: true` | `waiting`; transcript `item_completed`/`AgentMessage` records with `delivery: async` carry the pending question IDs |
| Ordinary `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, or `Stop` while an async question is pending | `waiting`; ordinary steering text, unrelated tools, and turn completion do not dismiss it |
| A canonical `<send_user_message_question_reply>` payload | Clears only matching `questionItemId` entries; unanswered sibling questions retain `waiting` |
| `Interrupt` or `SessionEnd`; transcript `turn_aborted` | Explicit cancellation clears pending attention; interrupt/end hooks write `idle` |
| Root `SessionStart` | Startup/resume/clear stamp identity and idle; compact preserves in-flight state and can retain known pending-question attention |

`UserPromptSubmit` consumes its prompt directly as well as transcript replies.
The hook never emits allow/deny output, changes approval policy, or answers a
question. Claude retains its existing lifecycle mapping.

### Transcript bounds and ownership

`ReadContext` accepts an absolute regular-file path, opens it nonblocking,
reads at most 64 KiB for `session_meta`, and projects at most the last 8 MiB.
Confirmed `session_meta.source.subagent` sources and metadata/session-ID
mismatches suppress **both** state and identity writes, including ordinary
lifecycle events inherited from the parent pane environment. Root session
rotation and compaction remain supported. Separate non-subagent root
conversations sharing one pane/process are outside the verified ownership
result. (a24w)

Unknown context cannot establish human permission waiting. A positive pending
question within the projection can preserve attention; only a complete valid
root transcript can establish the absence of questions for read-side runtime
reconciliation. Invalid records, partial trailing lines, concurrent size
changes, or a truncated tail make that negative proof unavailable.

Actual isolated Codex integration covers automatic review and manual approval
resumption before tool completion; the manual test replays the initial hook
from the real approval request. Async questions/replies and child ownership
have deterministic production regressions based on observed payloads, without
a fresh live async-dialog or child-overwrite claim. Detailed test results and
coverage limits live in the change's `verification.md`. (a24w)

## `xk agent setup` — Hook Setup (`cmd/xk/agent_setup.go`)

`xk agent setup` (the `setup` member of the `agent` family in `agent.go`) is
the explicit opt-in
command that registers an agent harness's **user-global** hooks (through gig) so
any session of that agent, anywhere, reports state. The old root form
`xk agent-setup` survives as a **hidden deprecation alias** — a second
factory-built instance (`newAgentSetupCmd`) sharing the `runAgentSetup` core,
`Hidden` + cobra `Deprecated`, printing a one-line stderr pointer naming the new
form while running identically with the same flags and exit codes.
(260815-r2wp-agent-family) Modeled on guppi's explicit
`agent-setup` command rather than a silent sync ("explicit feels honest").

**Consent flags** (toolkit Principle 1/5): because it mutates user-global
harness config (`~/.claude/settings.json`, `$CODEX_HOME/hooks.json`, and the
other CLI configs gig writes), the confirmation is
gated through a `consent` struct (`yes` / `dryRun` / `stdinIsTTY`) resolved once
per run in the `RunE` and threaded through `runAgentSetup` → the hooks step and
every other artifact family. The single decision point is
`consent.authorizeWrite(out, reader, dryRunNote, promptSuffix) (bool, error)`:
(260717-c424)

- **`--dry-run`** → print the dry-run note, write nothing, return `(false, nil)`.
  Needs no consent, and **wins over `--yes`** (a preview must never mutate).
- **`--yes` / `-y`** → return `(true, nil)` without prompting (non-interactive consent).
- **neither, stdin is a TTY** → print `promptSuffix` and defer to the interactive
  `confirm()` `[y/N]` read.
- **neither, stdin is NOT a TTY** → **refuse**: return
  `(false, errNonInteractiveConsent)`, an error naming `--yes`, nothing written
  (a success-looking silent no-op is the exact agent trap Principle 1 targets;
  reference impl: `shll uninstall`).

The `promptSuffix` (`"Write these changes? [y/N] "` / `"Remove … directory? [y/N] "`)
is emitted **only** on the interactive path — the auto-answered `--yes`/`--dry-run`
paths never read it, so printing `[y/N] ` there would read as a hang in an agent's
transcript. The consent-context renderers (`renderHooksSummary` /
`renderArtifactDiff`) never append the suffix for this reason — only
`authorizeWrite` emits it.

**TTY detection uses `term.IsTerminal`, NOT a bare `os.ModeCharDevice` check**
(`isTerminal(r io.Reader)`): a char-device test alone classifies `/dev/null`
(`xk agent setup </dev/null` — the exact non-interactive shape an agent uses) as a
terminal, which would make the refusal silently not fire. A non-`*os.File` reader
(a test's `strings.Reader` or a pipe) is not a TTY, so tests default to the
non-interactive path unless they set `stdinIsTTY` explicitly. Pinned by
`TestIsTerminalRejectsNonTTYFiles`.

The command owns six artifact families.

- The **launcher pointer** at `~/.local/share/rk/bin/run-kit` targets the
  resolved Cellar binary. Setup writes it ahead of the hooks that use it.
- **Agent hooks** are placed by gig (`gig events install --by hexokit`; see
  below). Setup writes no agent CLI config itself; it only reports the entries an
  older xk wrote.
- **User-global shims** include `tmux`, `rk-browser`, and Linux `xdg-open`.
  Each install or update has a named consent summary. The opener lines use the
  `browser opener` prefix and name the shim. `--dry-run` shows the script diffs.
  The shared marker block prepends the shims directory and exports
  `BROWSER=rk-browser`. See [tmux guard](/hexokit/tmux-guard-shim.md) and
  [browser shim](/hexokit/browser-shim.md).
- The **GUI display block** evaluates `xk gui env` through the launcher pointer
  inside tmux panes, so enabled GUI displays reach new shells via `DISPLAY` and
  `RK_GUI_SOCKET`. See [GUI agent verbs](/hexokit/gui.md#agent-verbs).
- The **gig context hook** (`gig hook add hexokit -- xk gig-context`) is
  registered when gig is installed.
- The **`/operator` pointer skill** is installed by `agent_setup_operator_skill.go`.

The command surface is `xk agent setup` / `xk agent setup --uninstall`, and
`--uninstall` reverses every family. The
visual-display context-injection role belongs to the **`xk skill` bundle** (served
by the `skill` subcommand, aggregated by the coming `shll agent-setup`), described
in [cli](/hexokit/architecture/cli.md) § CLI Subcommands. `xk agent setup` places
exactly one skill, and it carries no content: the **`/operator` pointer skill**,
whose body tells the agent to run `xk skill operator` and follow it, so nothing
placed can go stale against the binary. Placement follows the toolkit's
two-tier rule over gig's data: the neutral
`~/.agents/skills/operator/SKILL.md` is always written, and each installed CLI
whose `gig skills dirs` rows lack the neutral root gets a copy at its first
user directory (with v0.5.3 that is claude, `$CLAUDE_CONFIG_DIR/skills` else
`~/.claude/skills`). Per-CLI copies add
`disable-model-invocation: true`; the neutral copy keeps to the portable
`name`/`description`/`metadata` fields. Placement is resolved by
`operatorSkillTarget(home, dirs)`; `operatorSkillPlacement(home, cli)` asks gig
for that CLI's directories, and `xk operator`'s kickoff checks the copy its
agent's CLI reads through the same function. Uninstall enumerates gig's current
definitions with a fresh `gig clis --json --full` read (not the identity
cache), so a definition added after the cache was written is still cleaned up. Ownership is the
`metadata: managed-by: rk agent setup` marker: a marker-less file at either path
(zero-byte included) is never written or removed. Install shows a one-line
summary (the full body under `--dry-run`) and asks; uninstall is ungated, removes
only `SKILL.md`, and prunes the directory only when empty. `xk operator` types
`/operator` only when the harness's copy is rk-owned
([cli](/hexokit/architecture/cli.md) § `xk operator` runs without fab).
(260717-agst)

### Hook Placement Through gig

The events client lives in `internal/gigfacts`; the steps are `agentInstallStep`
and `agentTeardownStep` in `agent_setup.go`. Setup runs
`gig events install --by hexokit --json -- <hookBin> agent hook …` (a dry run
first), and the real call names exactly the CLIs the preview approved
(`would-write`/`written`/`unchanged`) with `--cli`, so a CLI that appears on PATH
while the prompt is open is not rediscovered. `EventsInstall`, `EventsRemove` and
`EventsStatus` live in `gigfacts` and run through `gigsettings.Exec`; a non-zero
exit carrying a valid schema-1 envelope is data (gig exits 1 for a stale status
or a failed row while printing a usable result), and a missing gig is the
`gigsettings.ErrNotInstalled` sentinel with the install hint. `EventsTimeout`
(30 s) bounds install/rm, which rewrite up to seven config files.

The installed line is one argv — `<rk> agent hook --agent {cli}
--chat-field={chat_field} --mid-turn-sources={mid_turn_sources}
--idle-field={idle_field} --hook-format=1 {moment}` — with gig's placeholders
left verbatim; gig substitutes them per CLI and moment and builds the native
entry: a `/bin/sh -c` wrapper that discards output and always exits 0, with
agy's `{}` no-decision reply, and OpenCode's plugin spawning the argv directly.
There is no second path and no shell `||` chain: `<rk>` is a single absolute
path, the rk-owned launcher (`selfpath.LauncherFor(home)`) when the
launcher-pointer step reports it in place, else the `resolveRkPath()` stable
path. Both are `validateHookPath`-validated before gig is called. The line
carries no `$TMUX_PANE` shell short-circuit; `runAgentHook` returns on an empty
`$TMUX_PANE` (one extra process spawn per fire outside tmux, accepted).

`agentInstallStep` keeps setup's consent model: gig's dry run is the preview
(one line per CLI: path, action, moments), one prompt covers the write, and
nothing — the seed cache included — is written before consent. On consent the
seed is refreshed through `gigfacts.Reload` (always a fresh gig read, never the
cache) so a hand-edited CLI definition reaches the hook writer. A CLI gig
reports `failed` is printed with gig's reason, the remaining setup steps still
run, and `xk agent setup` exits non-zero with every reason joined. When every
row is `unchanged`/`skipped`/`absent` and gig's registration is present the step
says "agent hooks already installed — nothing to do" without prompting, though a
consented rerun still repairs a seed whose facts differ from gig's.

**Setup never edits the entries an older xk wrote.** When the legacy scan finds
any, setup's preview names their files and points at `xk agent teardown && xk
agent setup`; both sets fire until then and write the same state.

### Teardown

`xk agent teardown` (`agent_teardown.go`, also what `setup --uninstall`
runs for the hooks family) removes every hook hexokit installed, in two
independent halves under one preview and one prompt: gig's (`gig events rm --by
hexokit`) and the entries an older xk wrote. The old entries are recognized by
exactly what the old installers wrote:

- a handler command calling `agent hook --agent` or `agent-hook --agent`, or
  the exact released inline `@rk_agent_state` writes — anything carrying gig's
  `gig-events:` mark is gig's and never matched;
- Copilot's whole `hooks/run-kit.json`, OpenCode's `plugins/run-kit.js` (its
  `managed-by: rk agent-setup` header), and agy's `"run-kit"` key in
  `~/.gemini/config/hooks.json`;
- in Kimi's `config.toml`, every `[[hooks]]` table whose `command` decodes to
  exactly a command a released installer wrote for Kimi (`kimiReleasedHook`):
  the `$TMUX_PANE` guard, then one stable-path rung, or a
  `<home>/.local/share/rk/bin/run-kit` launcher rung plus a stable-path rung for
  the same state, each `"<absolute path>" agent hook --agent kimi
  <stamp|active|waiting|idle> 2>/dev/null`, then `|| true` — wherever the table
  sits, plus the `# >>> rk agent hooks >>>` / `# <<< rk agent hooks <<<` marker
  lines. Kimi rewrites its own config (dropping comments, hoisting `[[hooks]]`),
  so the same old tables can sit both unmarked at the top and inside a marked
  block; both go. The whole table goes, whatever keys Kimi added to it, header
  through its last key plus the blank lines after; other lines keep their exact
  bytes, line endings included. The count is the tables removed plus one per
  marker block that held none.

Only those entries are removed; the rest of each file is kept. Kimi's file is
read line by line with a TOML-aware scan (`agent_setup_legacy_toml.go`): it
follows basic, literal and multiline strings (so text inside them is never read
as a marker, header or key), bracket nesting by kind, decoded quoted keys and
header paths (`[["hooks"]]`, `"c\u006fmmand"`), and decodes every string escape.
A file the cleanup cannot edit safely is named and left **byte-identical** —
invalid JSON, a repeated JSON member, a symlinked or hard-linked whole file,
non-UTF-8 bytes, a non-regular or oversized file, an OpenCode plugin calling the
old invocation without the header, and for Kimi: run-kit markers that do not
pair into well-formed, non-nested blocks; TOML the scan cannot follow
(`errLegacyTOML`: an unterminated string, an invalid escape, an unbalanced or
mismatched bracket, a malformed header, a `[[hooks]]` table repeating its
`command`); or an old command whole-table removal cannot take cleanly
(`errLegacyByHand`: any remaining string value matching `legacyHookCommand` —
a lookalike that is not a released shape, an inline table, a command under
another table — an old table whose keys run past a marker line, or a `hooks.…`
sub-table belonging to a removed element). Repair advice names the retry under
the name the person ran (`hexokit`, `rk` or `xk`; `hexokit` otherwise).
Every change goes through one safe writer: `writeLegacyFile` (atomic replace of
the real file behind any symlink, mode kept) or `deleteLegacyFile` (a plain
regular single-link file only; the parent is never pruned). Reads go through
`internal/boundedfile` (non-blocking, regular-file, 4 MiB cap), so a FIFO or
device at a legacy path cannot hang the scan.

The halves are independent: the old entries are removed on consent even when gig
is missing or its preview failed, and a gig failure never undoes them. A CLI
whose gig config is a file the old-entry scan protected is kept out of the real
`gig events rm` (with `--cli`), and protection only grows — a file that becomes
unsafe while the prompt is open is re-scanned and added before the write. The
step reports whether gig's entries are confirmed gone; the launcher pointer is
removed on uninstall only when they are, because the installed line may exec it.

### Doctor

`xk doctor`'s `agent hooks` row (`agentHooksCheck`) is computed
from `gig events status --json` over an injected status reader (`eventsStatusFn`),
an injectable installed events-capable CLI reader (`installedEventCLIsFn`,
defaulting to `gigfacts.Read(ctx)` checking `cli.Installed && (len(cli.Events.Moments) > 0 || cli.Events.Path != "")`),
plus the legacy scan's findings (file reads only), so tests never depend on the host's gig:

| Situation | Row |
|-----------|-----|
| gig missing or below the floor | skipped-OK, naming the gig version row (one cause, one failure) |
| a stale, dangling or file-level (`""`/`"*"` tool) hexokit row | **FAIL**, naming the CLI and path with `re-run xk agent setup`; repair advice is chosen from the reported ownership |
| legacy entries still present | **FAIL** naming the count and paths, with `<name> agent teardown && <name> agent setup` under the invoked name |
| a recorded installed CLI with `present:false` | OK with a `WARNING: <cli> installed without hooks` |
| installed events-capable CLIs from `installedEventCLIsFn` uncovered by hexokit rows (and not already warned via `present:false`) | **WARN** (`OK: true, Warn: true`, exit `0`) naming `<N> installed CLI(s) without hooks (<sorted CLIs>) — run \`xk agent setup\`` (`installedEventCLIsFn` errors degrade cleanly to OK) |
| all hexokit rows current and all installed CLIs covered | OK naming the CLIs, `installed via gig: …` |
| no rows, no record, and zero uncovered installed CLIs | OK, `not installed (optional)` |

**Install-time path resolution** (`resolveRkPath()`): the stable path is
resolved once per `runAgentSetup` invocation. It prefers
`exec.LookPath("run-kit")` (a long alias the formula installs), then falls back
to `exec.LookPath("rk")`, then `os.Executable()`. Either LookPath hit yields the
STABLE Homebrew symlink (`/home/linuxbrew/.linuxbrew/bin/{run-kit,rk}` or
`/opt/homebrew/bin/{run-kit,rk}`, NOT the version-pinned Cellar path) — both
stable symlinks resolve to the same binary, so the order is functionally
equivalent, and the `resolveRkPath` test is order-agnostic (asserts only
non-empty + absolute). The `os.Executable()` fallback runs **without**
`filepath.EvalSymlinks` (resolution would pin the Cellar version). **Installed
hooks embedding `…/bin/rk` remain valid indefinitely**: `rk`
stays a real on-PATH symlink (per the canonical-swap invariants — see
[build-and-release](/hexokit/build-and-release.md) § Homebrew Distribution), so a hook
resolved to `/opt/homebrew/bin/rk` keeps working. (260709-gidk) Both candidate
executables — the `<stable>` result and the home-derived `<launcher>` path — are
run through `validateHookPath` before gig is called: a path containing any of
`' " $ ` backslash **fails the install with a clear error** —
reject-don't-escape (such paths never occur under Homebrew/conventional layouts,
so the error is essentially unreachable in practice and a caller — human at a
TTY or agent passing `--yes` — sees it and acts).

The **launcher's own target** is resolved separately from the path in the hook
line: `filepath.EvalSymlinks(rkPath)` of the validated PATH-found stable
symlink — the resolved Cellar binary — falling back to `rkPath` unchanged when
it does not resolve. The running setup binary's own location is deliberately
not trusted: a dev-worktree `bin/hexokit agent setup` still points the machine's
launcher at the installed Homebrew binary (the same posture `resolveRkPath`
takes). The serve-time re-point, which runs from the installed daemon, uses
`selfpath.Resolve()` instead.

## Setup Structure — Hooks Step, then the User-Global Blocks (`runAgentSetup`)

`runAgentSetup` resolves the home dir, `$ZDOTDIR`, the absolute rk path, and
the launcher path once at its boundary (both paths `validateHookPath`-validated
before anything is written, so everything below stays pure over injected
paths), then runs:

1. **The launcher pointer step** (`installLauncherPointer`, its own consent
   prompt, `launcher:`-prefixed messages) — links `~/.local/share/rk/bin/run-kit`
   → `filepath.EvalSymlinks(rkPath)` (the resolved Cellar binary; falls back to
   `rkPath` unchanged when it does not resolve). It runs FIRST, ahead of the
   hooks step, the shim, and the gui block (artifact before the
   things that exec it — the tmux-shim ordering precedent), because the
   installed hook line execs it first. A declined or foreign pointer never
   blocks the hooks — the line then carries the stable path alone. The
   flow is the pointer flow the gui display artifact established: probe →
   consent → `MkdirAll` after consent → re-probe → atomic replace via
   `selfpath.ReplaceSymlink` (temp symlink + rename, stale-temp sweep); an
   already-current symlink is a no-op; a symlink with any other target (a moved
   install, a dangling brew-rename leftover, an older install's stable-path
   target) is relinked on consent; a non-symlink is foreign and left untouched.
   Its verdict (`guiPointerState`: InPlace / Foreign / Declined) is threaded
   into step 4 and selects the hook line's executable: a foreign pointer leaves
   `launcherPath` empty and the line carries the stable path. Skipped entirely
   on uninstall.
2. **The hooks step** — `agentHooksStep`: install through gig (or, on
   `--uninstall`, the same `agentTeardownStep` teardown `xk agent teardown`
   runs). Its failure is accumulated and returned after the later steps, never
   aborting them; its result (whether gig's entries are confirmed gone) gates
   the launcher pointer's removal at step 4.
3. **`applyTmuxShim`** calls `applyManagedShims` once after the hooks step. It applies
   the tmux and browser scripts before the shared PATH block, which requires
   all platform shims to be in place. See the
   [install/uninstall contract](/hexokit/tmux-guard-shim.md#requirement-rk-agent-setup-installuninstall-contract).
4. **`applyGuiDisplayBlocks`** — the user-global gui display artifact: the
   marker-owned `# >>> rk gui display >>>` block, applied
   once **after** `applyTmuxShim` into the same startup-file set
   (`tmuxGuardStartupFiles(home, zdotdir)`) with the same
   consent/diff/dry-run/uninstall machinery. It uses the launcher step's
   verdict to decide whether to write the block. Setup writes it only
   when the pointer is in place (fresh,
   current, or a dry-run preview), and a foreign non-symlink at the pointer
   path strips any existing block, so a startup file never execs a non-rk file.
   The block body is a `$HOME`-relative constant — byte-identical on every
   host — and the validated rk path lives only in the pointer, so dotfile-synced
   startup files converge. On uninstall it strips the blocks first, then removes
   the pointer LAST (`removeLauncherPointer`, after the hooks and the gui block
   that reference it) and only when the hooks step confirms gig's entries gone,
   running with `rkPath=""` (removal
   needs no path). See [gui](/hexokit/gui.md) § Agent verbs. (bbv1) (r7v8)
5. **`applyGigContextHook`** (`agent_setup_gig_hook.go`) — `gig hook add hexokit
   -- xk gig-context` when gig is installed (`gig hook rm hexokit` on uninstall),
   its own consent, 10 s bound; a gig failure is a note and never aborts the
   other steps.
6. **`applyOperatorSkill`** — the `/operator` pointer skill (above).

Each step runs **independently** — its own consent decision and no-op report —
so declining or no-op-ing one does not skip the others.

## Lifecycle

Pane options die with the pane — **no GC, no state file, no cross-pane
ambiguity**. An option lives on exactly one pane of exactly one tmux server;
killing the pane (or the server) removes it. This is why the shell-command
reconciler is the only cleanup needed: a killed agent's pane either dies (option
gone) or reverts to a shell (reconciler zeros it).

## Migration — Clean Swap, No Dual-Source Fallback

The fab tier carries only fab pipeline state: the native derivation yields
`change`/`stage`/`display_state` (not `agent_state`, `agent_idle_duration`,
`pr_url`, or `pr_number`), and the window rollup priority is change-bound >
first-seen.
See [backend-packages](/hexokit/architecture/backend-packages.md) § `internal/sessions`.

There is **no dual-source fallback**: until `xk agent setup` has been run on a
machine, agent columns read unknown (`—`). Accepted for a single-operator
deployment — rollout is "deploy rk, run `xk agent setup` once per machine"
(fallback code would contradict minimal-surface §IV and would linger). fab-kit
keeps writing `.fab-runtime.yaml` `_agents` until its own reader-side change
(fab-kit backlog `[ioku]`) lands — harmless coexistence, run-kit simply stops
reading the old sink.

## UI Surfacing

The `agentState` three-state value is a first-class UI input across every surface
(design authority `docs/specs/status-pyramid.md`, palette v3). (260706-y1ar) What consumes it:

- **`StatusDot` (two-family ladder)**: a fresh `agentState` on a
  non-fab window drives the **warm ad-hoc-agent family** — yellow
  (vs the cool fab family blue/green, vs the gray floor). Shape is liveness:
  `agentState === "active"` is solid (mid-turn); `idle` and `waiting` are
  rings (at rest). A `waiting` window of ANY tier gets an **additive
  signal-yellow pulsing halo** over that ring base (core hue +
  shape untouched — never a hue-flip). See
  [ui/status-signals](/hexokit/ui/status-signals.md) § Status Dot. (18ot)
- **Row Minimalism**: the sidebar window row carries no trailing stage-word +
  duration cluster — its status signals are the `StatusDot` plus an owned-PR
  rest glyph (§ Window rows).
- **Unified `run` register and status-bar `agt` segment**: the PANE panel's `run` register (`getRunLine`) renders `<cli> · <agentState [duration]>` when `agentState` is present (falling back to `<cmd> · <flowing | idle dur>` on plain shell panes), and the status bar's `agt` segment (`getAgentLine`) renders compact `<agentState [duration]>`. (261212-12r9)
- **Attention rollups + nav**: `waiting` counts propagate as `WaitingBadge` chips
  (session row, Host-page server tile, board header, and — since
  `260708-4li7-sidebar-server-tile-waiting-badge` — the sidebar SERVER-panel
  server tile, the fourth badge surface), a pulsing board-pane seam, and the
  `Agent: Next waiting` command-palette navigation (§ Attention Surfacing). See
  [ui/status-signals](/hexokit/ui/status-signals.md) § Attention Surfacing for the surface
  list and the sidebar tile's inline-flex placement (distinct from the Host-page
  tile's absolute top-right, to avoid the sidebar tile's hover-action cluster).
- **Web Push on sustained waiting**: the SSE hub fires one push per sustained
  (≥15s) waiting episode — see [architecture](/hexokit/architecture.md)
  § Web Push on Sustained Waiting.

These surfaces consume the window-level rollup + `waiting > active > idle`
precedence + the `tmux.FormatAgentDuration` value documented above. The rollup
populates the duration for `active` too; the SPA renders it only for the two
rest states (every consumer gates on `agentState === "waiting" || "idle"`, so
rendered output is unchanged), while the machine surfaces carry it for `active`
as the staleness signal.

## Boot-Ready Signal

"Safe to type into a freshly spawned agent" is a **derived readiness signal, not
a new state**. A pane is **boot-ready** when:

- **State-present** (preferred): its reconciled `@rk_pane_agent_state` is
  present (any of `idle`/`waiting`/`active`) — presence means the agent's hooks
  fired, so its TUI finished booting. The `session_start` moment's `idle`
  stamp (see § Hook Entry: the `session_start` moment) is what makes this true at
  boot for hooked agents, with no new state value and no schema change (agy,
  which has no session-start event, reaches state-presence on its first
  PreInvocation `active` fire). (nnqu)
- **Capture-settle** (fallback for agents without installed hooks): the pane's
  captured screen is non-blank and byte-identical
  across two consecutive polls (~600ms apart, bounded by a ~25s deadline).

The primitive lives in `internal/inject` (`AwaitReady` polls both signals,
first hit wins; `DeliverWhenReady` is the spawn-then-deliver composite —
readiness wait, then the engine's verified send) and is exposed on the CLI as
`xk mux await --ready` — see [agent-messaging](/hexokit/agent-messaging.md)
§ `xk mux await` observer and [architecture](/hexokit/architecture.md)
§ Backend Libraries → `internal/inject`. Between the state signal and the
sentinel probe sits a geometry floor: a settled pane below 80×20
(`inject.ReadyMinCols`×`inject.ReadyMinRows`) in either dimension classifies
`narrow` — the probe cannot be trusted at that size — instead of being probed.
Ahead of both signals, a capture carrying Claude Code's right-aligned
`Not logged in · Run /login` notice classifies **parked**: a state stamped by
an unauthenticated boot is not boot-readiness, because the agent cannot act on
a delivery. The notice paints 2–20 s after boot (after the SessionStart `idle`
stamp), so the check only sees a wall already drawn. For hook-less agents the documented
composition is `xk mux await --ready %5 && xk mux send --force %5 '<prompt>'`
(`send` stays gated on agent state, which a hook-less pane never has; `--force`
is the documented pairing). Caveat: a settled **first-run dialog** can
false-fire the settle signal — the delivery engine's echo probe catches it
(`ProbeFailure` → the caller degrades), so readiness is a heuristic, not a
proof.

## Agent Session Identity (`@rk_pane_agent_session`)

A **second** pane user option, written by the **same** `xk agent hook` binary on
the same hook fires, ties a pane to the **live** agent session running in
it. It keys every agent-session-identity consumer: the operator-request seam's
`TranscriptPath` fact derivation, fork/resume's session-ref resolution,
auto-name dispatch, the agent-pane rollup (`sessions.ResolveAgentPane`) behind
`/send`'s `target:"agent"` mode, and the operator feature gates. The scope here
is backend + hooks + spec. The
cross-repo contract is in [`docs/specs/agent-state.md`](../../specs/agent-state.md)
§ Agent Session Identity; this section records what run-kit actually implemented.
(260713-nh86)

**Why a hook, not derivation.** Claude Code sessions are disk-owned — each
persists to `~/.claude/projects/<cwd-slug>/<session-id>.jsonl` and any process in
the cwd can resume by id — but *multiple transcripts share a cwd*, so "which
session is live in this pane" is underivable from disk/tmux/git. It exists only
in the hook input JSON, exactly the class of fact **Principle X** reserves for
hooks.

### The Convention

| Property | Value |
|----------|-------|
| Option | `@rk_pane_agent_session` (const `tmux.AgentSessionOption`) |
| Scope | tmux **pane** user option (`set-option -p`) |
| Value | `"<provider>:<session-ref>"` |
| Example | `claude:6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37` |

- **`<provider>`** — a lowercase token (`[a-z][a-z0-9_-]*`) equal to gig's CLI
  definition name for the agent (e.g. `claude`, `codex`, `copilot`, `kimi`), as
  resolved by the hook writer from the seed cache. The backend routes on this
  prefix; the frontend gates on presence. (nnqu)
- **`<session-ref>`** — a provider-defined opaque reference. For `claude` it is
  the **session UUID only** — NOT the transcript path (the path is derivable from
  the UUID by glob, so Principle X says carry only the UUID; a colon-free value
  also keeps parsing trivial). Other CLIs carry their native session
  identifier (copilot's camelCase `sessionId`, agy's protojson `conversationId`,
  opencode's `ses_…` id) — the writer stamps whatever the payload field named by
  the line's `--chat-field` (or the cache's `events.payload.chat_field`) yields;
  per-provider transcript/conversation resolution is
  documented in [agent-send](/hexokit/agent-send.md). (nnqu) The value is split on the **first** colon
  (providers never contain a colon; a ref might in principle, so the tail is the
  ref verbatim).
- `tmux.AgentSessionOption = "@rk_pane_agent_session"` is declared **once** in
  `internal/tmux/tmux.go`; `cmd/xk/agent_hook.go` aliases it
  (`agentSessionOption = tmux.AgentSessionOption`) rather than
  re-declaring — one source of truth per binary (A-021), same discipline as
  `AgentStateOption`. The retired previous name survives as
  `tmux.LegacyAgentSessionOption = "@rk_pane_chat"` — the dual-read fallback and
  dual-write second name for one release. (260904-bf1l-agent-session-identity-rename)

### Reader: parse + reconcile (`internal/tmux`)

- **`paneFormat` carries the agent-session field `#{@rk_pane_agent_session}` as field 10**,
  dual-read with the fallback `#{@rk_pane_chat}` at field 9 — new wins;
  `parsePanes`'s skip-guard is `< 12` (field 11 is `pane_pid`). Zero extra
  subprocess — it rides the existing per-session `list-panes` call.
- **`PaneInfo` carries `AgentProvider string`** (`json:"agentProvider,omitempty"`)
  **and `AgentSessionRef string`** (`json:"agentSessionRef,omitempty"`), parsed once
  in Go so no consumer re-splits the raw value.
- **`parseAgentSessionRef(raw) (provider, ref string)`** — pure helper: trims,
  splits on the first colon, validates the provider via `isAgentProvider`
  (`[a-z][a-z0-9_-]*`, non-empty) and the ref via `isAgentSessionRef` (non-empty,
  no whitespace/control). Any
  violation ⇒ `("", "")` (wholly unknown, mirroring `parseAgentState` tolerance).
  A well-formed **unregistered** provider (e.g. `codex:…`) is NOT rejected —
  presence-gating is provider-agnostic.
- **Agent-session reconciliation shares agent-state's per-pane liveness decision.**
  `@rk_pane_agent_session` carries **no pid of its own** (the two-segment schema is fixed), so
  liveness comes from the **same pane's agent-state option** (either name —
  the new-wins-resolved raw value), written by the same
  binary on the same fires. The `parsePanes` reconciler uses a single shared
  `stale` boolean:
  - agent-state carries a pid (3-segment): `stale = !agentProcessAlive(pid)`.
  - otherwise (no agent-state yet, or a legacy 2-segment value):
    `stale = isShellCommand(command)`.
  - when `stale`, **both** the agent-state fields **and** the agent-session
    fields are zeroed. A dead pid zeroes both; a plain-shell/htop pane never
    surfaces an agent session.
  Accepted **false-negative class** (mirrors the agent-state legacy fallback): a
  *wrapped* launch (`pane_current_command` = `bash` with claude inside) that
  `SessionStart` stamped but which has no pid-bearing agent-state yet suppresses
  the session identity until the first state write lands a pid — it self-heals
  at the first prompt. A live pid-bearing agent under a `bash` wrapper keeps its
  session identity (liveness wins over the shell heuristic).
  (260904-bf1l-agent-session-identity-rename)
- **No disk validation** — the reconciler does NOT stat
  `~/.claude/projects/**/<ref>.jsonl`. Per-pane-per-poll filesystem I/O guarding a
  pathological case; a live agent's transcript exists by construction, and the
  transcript-reading consumers (operator actuation, fork, closed-resume,
  auto-name) surface a missing transcript naturally as a read error.

### Writer: `xk agent hook` stdin-JSON seam + session stamp (`cmd/xk/agent_hook.go`)

The hook reads the session identity from the harness's hook JSON on stdin (the
field varies per CLI — the resolved facts' `chatField`, from the line's
`--chat-field` flag or the seed cache). The positional moment supplies the
default state and the process tree supplies the pid. Codex refines that state
and validates ownership through the shared transcript projection before writing
either option; other gates include the mid-turn source and the idle field. The
stdin seam:

- **`readHookInput(r io.Reader) (hookInput, bool)`** — the conservative stdin parse:
  - **TTY guard** — if `r` is an `*os.File` in char-device mode
    (`os.ModeCharDevice`), it is NOT read, so a manual `xk agent hook` invocation
    in a terminal never blocks on stdin.
  - **Bounded** — reads through `io.LimitReader(r, hookStdinReadLimit)` where
    `hookStdinReadLimit = 1 << 20` (~1 MiB), so a hung/pathological producer can't
    stall the agent's turn.
  - **Single object** — `json.Decoder.Decode` into `hookInput`, which keeps the
    object's fields as raw values and is looked up **by name** (`stringField`,
    `boolField`) for the chat id and the idle field, plus the typed `source` and
    the Codex fields (`transcript_path`, `hook_event_name`, `turn_id`,
    `tool_name`, `tool_use_id`, `tool_input`, `tool_response`, `prompt`). It
    returns after ONE complete JSON object, with no dependence
    on stdin EOF (which the harness docs don't guarantee). Unknown JSON keys are
    tolerated; a value one typed field cannot hold degrades that field alone.
    (nnqu)
  - **Validated** — `isValidSessionID` (non-empty, no whitespace/control) mirrors
    the reader's `isAgentSessionRef` so a value the reader would reject is never
    stamped.
    (The rule is duplicated in the hook binary because the reader's
    `isAgentSessionRef` is unexported — small and stable, deliberate.)
  - Injected via the `hookStdinFn` package-var seam (`func() io.Reader { return
    os.Stdin }`) so tests supply an in-memory reader.
  - Every failure path returns a zero `hookInput` with `false` (no stamp, no boot
    write) — never an error.
- **`writeAgentSession` / `writeAgentSessionImpl`** (behind the
  `writeAgentSessionFn` seam, mirroring
  `writeAgentStateFn`): **one** `tmux [-S <socket>]` exec carrying two
  `;`-chained `set-option` commands as discrete argv elements —
  `set-option -pt <pane> @rk_pane_agent_session <provider>:<sessionID> ;
  set-option -pt
  <pane> @rk_pane_chat <provider>:<sessionID>` (tmux command chaining, no shell;
  the same dual-write-as-one-exec shape as the agent-state write, via the shared
  `dualWritePaneOption` helper) —
  via `exec.CommandContext` + `agentHookCmdTimeout` (5s),
  socket derived from **`tmux.OriginalTMUX`** (not `os.Getenv("TMUX")`, same
  reason as the agent-state write — see § Target the pane's server). `provider` is
  the resolved CLI's canonical name from gig's facts (never a process comm —
  kimi's comm is `kimi-code` but its CLI name is `kimi`) and `sessionID` a
  pre-validated discrete argv
  element — nothing user-derived is interpolated into a shell string
  (Constitution I). Errors are swallowed (never-fail).
- **Token dispatch** — `runAgentHook` takes a **token** param.
  `writeState := isAgentState(token)`; a token that is neither a canonical
  state nor `agentHookStampToken` is a silent no-op. Codex projection can reject
  the event or replace its token before this write ordering:
  1. `active|waiting|idle` → resolve pid via the ancestor walk, `writeAgentState`,
     **then** stamp `@rk_pane_agent_session` (dual-written with `@rk_pane_chat`)
     if stdin yielded a session id. The session stamp is
     **ordered after** the agent-state write, so the reader always has the pid it
     needs to judge agent-session liveness.
  2. **stamp token** (`agentHookStampToken = "stamp"`; gig's `session_start`
     maps to it) → stamp `@rk_pane_agent_session` (`@rk_pane_chat`), **and** —
     when the parsed stdin payload's `source` is not one of the CLI's mid-turn
     sources — write `@rk_pane_agent_state idle:<epoch>[:<pid>]` (the
     boot-ready write: a CLI's SessionStart fires on `startup`/`resume`/`clear`
     and, for some CLIs, a mid-turn compaction source, where an `idle` write
     would clobber a live `active`; CLIs with no mid-turn source never trip the
     gate). Unknown facts (no flag, no cache) withhold the idle write, and an
     unparseable payload withholds both writes (fail-safe against the mid-turn
     clobber, and no session id can be decoded). The idle write doubles as a
     **stale-state clear**, overwriting a `waiting`/`active` left in the pane by
     a previous agent.
  3. anything else → no-op.
- **idle-field gate** — when the resolved facts name an idle field (agy's
  `fullyIdle`), an `idle` write lands only when the payload's field is `true`:
  agy's loop termination can leave background tasks running, so anything less
  stays unknown rather than manufacturing an at-rest signal; the identity stamp
  still proceeds. (nnqu)
- **Stamp on every accepted fire that yields a session id** (states and the stamp
  token alike), with Codex ownership rejection suppressing the entire fire.
  **Session ids rotate on `/clear` and
  `/compact`** (a one-time stamp goes stale mid-pane-lifetime); every-fire refresh
  also stamps already-running agents on `brew upgrade rk` with zero settings churn
  (the `260707-qfps` indirection dividend — the installed wrappers already pipe
  stdin through to the binary).
- The never-fail/always-exit-0 contract
  (`TestAgentHookCmdNeverErrorsOnMalformedInvocation`) holds — the stdin
  seam adds no new error path.

### Hook Entry: the `session_start` moment (`cmd/xk/agent_setup.go`)

gig installs a `session_start` entry for every CLI whose definition carries a
session-start event (claude/codex/gemini/kimi `SessionStart`, copilot
`sessionStart`, opencode `session.created` via the plugin; **agy has no
session-start event** — its identity lands on the first PreInvocation `active`
fire). The entry writes:

| Moment | Writes |
|--------|--------|
| `session_start` (token `stamp`) | `@rk_pane_agent_session`/`@rk_pane_chat` stamp **plus** `@rk_pane_agent_state idle:<epoch>[:<pid>]`, the idle write withheld when `source` is one of the CLI's mid-turn sources |

- **SessionStart's idle write is the boot-ready signal** (see § Boot-Ready
  Signal): `idle` is semantically true of a freshly started/resumed session, and
  the stamp lands within seconds of session start — **before any prompt is
  submitted** (the acceptance bar) — and re-stamps on every session-id rotation.
  It also **clears a stale `waiting`/`active`** left in the pane by a previous
  agent. The write ships inside the `xk agent hook` binary, so it reaches
  running fleets on `brew upgrade rk` with no settings churn (the § Migration
  binary-vs-settings split); which sources are mid-turn comes from the flags gig
  wrote into the line, or from the seed cache for a line an older xk wrote.
- **Session-end handling is provider-specific**: Claude has no SessionEnd entry;
  Codex and Gemini map it to idle. Session identity remains subject to the
  reader's process-liveness reconciliation; an idle write does not delete it.

### Surfacing: window rollup (`internal/sessions`)

- **`WindowInfo` carries `AgentProvider`/`AgentSessionRef`** (JSON tags
  `agentProvider`/`agentSessionRef`), filled
  in `FetchSessions` beside the `rollupAgentState` call by the pure
  **`rollupAgentSession(panes) (provider, ref string)`** helper, which delegates
  to **`ResolveAgentPane(panes) (provider, ref, paneID string)`** so the rule
  lives in one place: the **active pane's**
  reconciled agent session if set, else the **first pane** (in tmux pane order)
  carrying one; `("", "")` when none. `ResolveAgentPane` also returns the agent
  pane's id — the correct injection target for agent-send (a window target routes
  to the active pane, which in a split may not be the agent pane). Deterministic
  — the common case is one agent pane per
  window; a later change can revisit the multi-pane rule without a backend
  contract break because **per-pane truth also ships** on
  `PaneInfo.AgentProvider/AgentSessionRef`. (260904-bf1l-agent-session-identity-rename)
- Both `GET /api/sessions` and the SSE `event: sessions` payload carry these
  fields via the existing `ProjectSession` marshal — **per window
  and per pane** — with no new endpoint and no new SSE event type. See
  [api-and-sockets](/hexokit/api-and-sockets.md) § API Layer.

### Lifecycle

Same as the agent-state tier: pane options die with the pane — **no GC, no state
file**. Reader-side reconciliation is the only clearing path (there is
deliberately no writer-side clear and no `SessionEnd` row, per above).

### Deprecation Ledger

The retired unscoped agent-state name `@rk_agent_state` is dual-read
(`paneFormat` field 6, `PaneFactsCtx`'s legacy field, preferring
the scope-named field new-wins) and dual-written (`xk agent hook`'s `;`-chained
second `set-option`), and the migration table holds its pane row as `CopyOnly`
until the follow-up removal change lands. The agent-session key's generations
sit one step further along: the unscoped `@rk_chat` generation is closed for
this key — it is neither written nor read — and `@rk_pane_chat`
(`tmux.LegacyAgentSessionOption`) is the dual-read fallback (`paneFormat` field
9, under field 10 new-wins) and the dual-write second name for one release. The
migration table carries the key's two `CopyOnly` pane rows in chain order —
`@rk_chat` → `@rk_pane_chat`, then `@rk_pane_chat` → `@rk_pane_agent_session` —
so a pane holding only `@rk_chat` chains forward transitively in ONE sweep pass
(each row re-reads the carrier); the sweep is idempotent and the chained copy is
pinned by a test. The hook writer and the daemon reader upgrade atomically per
host (the gen-3 hook text names no option — it calls `xk agent hook`), which is
what makes the `@rk_chat` close-out safe; no `xk doctor` migration row.
(260904-bf1l-agent-session-identity-rename) The agent-state removal change is
gated on fab-kit shipping
its new-then-old pane read (the daemon cannot dictate when other machines' fab-kit
reads the new name) with a fleet-clean `xk doctor` `agent hooks` row for about a
week of updates; it removes the exported `LegacyAgentStateOption`/
`LegacyAgentSessionOption`
constants, the legacy format fields and parser fallbacks, the dual-write second
`set-option`, the `CopyOnly` rows (unset-only for one further release, then
deleted), and `xk agent teardown`'s gen-1 recogniser `rkHookMarker` (bound to
`tmux.LegacyAgentStateOption`, in `agent_setup_legacy.go`, deleted one release
on). The run-kit checklist lives in
[tmux-sessions](/hexokit/tmux-sessions.md) § Deprecation Ledger; the cross-repo
contract + gate is reproduced in
[`docs/specs/agent-state.md`](../../specs/agent-state.md) § Naming / Deprecation
window.

### Migration — two independent seams

Mirrors the agent-state binary-vs-settings split:

- **Every-fire stamping is binary-only** — it ships in `xk agent hook` and reaches
  already-running agents on `brew upgrade rk` with **no settings churn and no
  session restarts** (gig's installed line pipes stdin through).
- **A new event registration is an event-mapping change** and follows the
  established rule: **one `xk agent setup` re-run + session restarts** (harnesses
  snapshot hook config at session start). Until that re-run lands, running agents
  still get `@rk_pane_agent_session` (dual-written with `@rk_pane_chat`) from the
  every-fire stamping on their existing
  `active`/`waiting`/`idle` hooks; a session-start entry only advances *when* the
  first stamp lands (within seconds of start, before any prompt).

## Daemon-Derived Pane Options (`@rk_pane_git_*`)

A third group of `@rk_pane_*` options carries **git info for the tmux pane
border**, and unlike the agent-state/agent-session tiers it is **written by the
HexoKit daemon, not by an agent harness hook**:

| Option | Const | Value |
|--------|-------|-------|
| `@rk_pane_git_branch` | `tmux.PaneGitBranchOption` | the pane cwd's git branch (or the grace/detached last-known branch, or empty) |
| `@rk_pane_git_worktree` | `tmux.PaneGitWorktreeOption` | the worktree badge glyph string (`tmux.PaneGitWorktreeBadge`) when the pane's git root lies under a `worktrees`/`.worktrees` dir, else empty |
| `@rk_pane_pathtail` | `tmux.PanePathTailOption` | the last two segments of the pane cwd |

- **Writer**: the snapshotter (`internal/snapshot`) stamps these every tick for
  every covered server via `tmux.SetPaneOption` (`set-option -p`), **only-on-change**
  (a per-server→per-pane last-stamped cache; a value equal to the last stamp
  issues no write; entries are pruned when a pane closes or a server drops out of
  coverage; a `set-option` error is logged and never aborts the tick, and the
  last-stamped cache is committed **per option only after that write succeeds**,
  so a failed stamp is re-attempted next tick rather than recorded as done).
  Stamping
  is on the snapshotter tick, not the SSE poll, so it is **subscriber-independent**
  — a native-terminal-only pane with no browser watching still gets its border
  populated.
- **Derivation**: branch/worktree come from the shared `internal/gitinfo`
  resolver (the same TTL-cached, subprocess-free `.git/HEAD` reader the web
  sidebar uses via `gitinfo.ResolveBranches`), so the **border matches the
  sidebar**; `gitinfo.PathTail` and `gitinfo.IsWorktree` supply the other two.
- **Reader**: the managed `pane-border-format` reads them directly as
  `#{@rk_pane_git_branch}` / `#{@rk_pane_git_worktree}` / `#{@rk_pane_pathtail}`;
  see [configuration](/hexokit/configuration.md) § the embedded conf's
  `pane-border-format`. There is no backend native-read parse of these — they
  exist solely to feed the border, replacing per-draw `#()` shell jobs. (s9fw)

## Design Decisions

### Operator skill goes where a CLI does not already read the neutral directory
**Decision**: always write `~/.agents/skills`; add a per-CLI copy at the first user directory of each installed CLI whose gig skill directories lack it.
**Why**: reproduces the two placements the toolkit needed from gig's data and extends to any CLI gig adds, with no per-CLI literal in rk; uninstall reads gig's current definitions afresh so a CLI added later is still cleaned up.
**Rejected**: writing a copy into every CLI's directory (duplicate skills for CLIs that also read `~/.agents/skills`); enumerating uninstall from the identity cache (a definition added after the cache write would be left behind).
*Introduced by*: 261206-2f3x-agent-cli-facts-from-gig

### Reconciler at `parsePanes` time (`internal/tmux`), rollup at `internal/sessions`
**Decision**: parse + shell-command reconcile the option in the pure `parsePanes`
helper (which already has both the pane command and the option value on one line);
compute the window-level rollup + duration in `internal/sessions` pure helpers.
**Why**: keeps each rule colocated with its data and unit-testable, mirroring the
existing `parseWindows`/`parsePanes` / sessions-enrichment split. `AgentState`/
`AgentIdleDuration` are already window-level JSON fields consumed by the frontend,
and the sessions package already owns the per-window pane enrichment loop.
**Rejected**: reconciling in `internal/sessions` (would duplicate the shell-name
set and split the rule from its data); computing the rollup in `internal/tmux`
(window-level rollup is enrichment, not raw tmux parsing).
*Introduced by*: `260705-dmex-generic-agent-state-tier`

### Explicit `xk agent setup` opt-in, not silent sync
**Decision**: an explicit installer command that shows a diff and asks for
confirmation before mutating user-global config, with `--uninstall`. Every artifact
— the gig hooks step (and `xk agent teardown`), the user-global tmux guard shim
under `applyTmuxShim`, the gui display pointer and block under
`applyGuiDisplayBlocks`, the gig context hook, and the operator skill — runs its
own consent through the shared `consent`/`authorizeWrite` seam, so declining or
no-op-ing one does not skip the others.
**Why**: it mutates user-global state (`~/.claude/settings.json`, the shims dir,
shell startup files) — the user chose "explicit feels honest" over agentdock's
silent sync. Delimiting owned PATH blocks and letting gig own each CLI's config
preserve user additions across installation and removal.
**Rejected**: silent background sync (surprising for a user-config mutation);
per-project install (defeats the "any session anywhere" goal — the whole point is
user-global registration).
*Introduced by*: `260705-dmex-generic-agent-state-tier`

### Teardown claims only what the old installers wrote
**Decision**: `xk agent teardown` removes an old entry only when it is exactly a
shape a released xk wrote: a handler calling `agent hook --agent` or `agent-hook
--agent` without gig's `gig-events:` mark, one of the exact released inline
`@rk_agent_state` commands, Copilot's `hooks/run-kit.json`, OpenCode's
`plugins/run-kit.js` with its managed-by header, a Kimi `[[hooks]]` table whose
command is exactly a released Kimi hook (wherever the table sits) with the HexoKit
marker lines, or agy's `"run-kit"` key. Everything else in each file is kept, and
a file it cannot edit safely is named and left byte-identical.
**Why**: teardown edits a user-global file other tools also write. A looser rule
deletes an entry rk did not write — another tool's handler, or the user's own
command that wraps or mentions an rk hook. The preview shows exactly what goes,
so the person confirms a concrete list rather than a promise.
**Rejected**: marker substrings with whole-group removal (deletes foreign
handlers and user wrappers); recognizing shapes no release wrote, such as a bare
`tmux set-option` write (a hand-written command is the user's).
*Introduced by*: `261207-nwno-hooks-through-gig-events`

### Kimi old hooks are judged by content, not by the marker block
**Decision**: Kimi's old entries are the `[[hooks]]` tables whose decoded
command is exactly a released Kimi hook command, wherever they sit, removed as
whole lines with every other byte kept; the HexoKit marker lines go with them.
The launcher rung is matched by its `/.local/share/rk/bin/run-kit` suffix, on
the standing assumptions that such tables are hexokit-written (no hand-added
lookalikes) and no home directory is `/`.
**Why**: Kimi rewrites its own `config.toml` — dropping comments and hoisting
`[[hooks]]` to the top — so after one rewrite and one more old install the same
old tables sit both unmarked and inside a fresh marked block. A marker-bounded
cleanup refused that file, and the refusal also kept gig's Kimi row out of
`gig events rm`, so teardown left Kimi untouched. `legacyHookCommand`'s
substring test is too loose to delete unmarked tables on (it matches a person's
notification text), so only released shapes are claimed and lookalikes are
refused for the person.
**Rejected**: a TOML parse and re-marshal (reformats the person's file);
widening the marker rule to adjacent tables (fails when Kimi reorders);
refusing any file holding `"""`/`'''` (blocks ordinary Kimi configs).
*Introduced by*: `261211-epda-kimi-legacy-hooks-content-match`

### Doctor reads gig's status; the legacy scan adds what gig cannot see
**Decision**: the `agent hooks` doctor row is computed from `gig events status
--json` over an injected reader, and the legacy scan contributes only its own
findings (old entries still present, files it could not read safely).
**Why**: gig owns the entries, so its status is the truth for installed, current
and runnable; re-deriving per-CLI config parsing in doctor would be the second
implementation the change exists to delete. The legacy scan is the one thing gig
cannot report — entries under a mark gig never wrote.
**Rejected**: parsing each CLI's config in doctor (a copy of the installers);
trusting only the legacy scan (blind to gig's own staleness and dangling paths).
*Introduced by*: `261207-nwno-hooks-through-gig-events`

### Non-interactive consent: `--yes`/`--dry-run` + non-TTY refusal (not a silent decline)
**Decision**: gate every `xk agent setup` write through a `consent` struct
(`yes`/`dryRun`/`stdinIsTTY`) and one `authorizeWrite` decision point:
`--dry-run` shows the diff and writes nothing (and **wins over `--yes`**),
`--yes`/`-y` writes without prompting, a TTY with neither flag reads `[y/N]`, and
a **non-TTY with neither flag REFUSES** with an error naming `--yes` (nothing
written). Detect the TTY with `term.IsTerminal`, not a bare `os.ModeCharDevice`
check.
**Why**: toolkit Principle 1 requires a warranted confirmation be satisfiable
by a flag AND a non-TTY invocation refuse rather than hang or silently succeed —
the prior behavior (a non-TTY invocation hit EOF on the `[y/N]` read and silently
declined, exiting 0) is a success-looking no-op, the exact agent trap the
principle targets (an agent "installs" the hooks, gets exit 0, and nothing
happened). Principle 5 requires a destructive write support `--dry-run`, and a
dry-run that could still write would break its accurate-preview promise, so
dry-run wins under contradictory intent. `term.IsTerminal` (a real ioctl) is
required because `os.ModeCharDevice` classifies `/dev/null` — the exact
`xk agent setup </dev/null` shape an agent uses — as a terminal, which would make the
refusal silently not fire. The `[y/N]` prompt suffix is emitted only on the
interactive path so the auto-answered paths don't dangle an unread prompt that
reads as a hang in a transcript.
**Rejected**: keeping the silent EOF-decline (the agent trap); a `--dry-run` that
still writes when combined with `--yes` (violates the preview promise); a bare
`os.ModeCharDevice` TTY check (false-classifies `/dev/null`, refusal never fires).
*Introduced by*: `260717-c424-toolkit-standards-conformance`

### Consent context is a semantic summary; full bodies are `--dry-run`-only
**Decision**: on the interactive and `--yes` paths every `xk agent setup` pending
write renders a semantic summary — gig's per-CLI preview rows (path, action,
moments) plus the legacy files to clean, a one-line tmux-shim summary, the exact
3-line PATH block plus placement — and the full current+proposed bodies render
only under `--dry-run`. Each render site branches locally on `cons.dryRun`; the
writer stays `cons.diffWriter(sink)`, so channel routing and the `--yes --quiet`
silent-success net effect are untouched. Counts come from gig's reported rows and
the rendered script, never literals.
**Why**: a fresh run printed ~230 lines before the first `[y/N]` prompt, drowning
the consent question the output exists to support (and `shll agent-setup`
aggregates runs per tool, multiplying the noise). The full dump protected
nothing: gig preserves everything it did not write, and for user-authored
startup files the honest unit of change is the owned block, not the user's file
echoed back.
**Rejected**: a unified-diff rendering (needs new diff machinery contra
Constitution III for less legibility than the semantic form); a new `--verbose`
flag (extra surface for what `--dry-run` already provides); hardcoded entry
counts (drift the moment a CLI definition changes).
*Introduced by*: `260812-7a58-condense-agent-setup-consent-output`

### The operator skill is a marker-owned whole file; capability content stays in the binary
**Decision**: the `/operator` pointer skill is a whole file rk owns outright (no
merge), recognized by the `metadata: managed-by: rk agent setup` marker; a
marker-less file at either placement is never written or removed.
**Why**: the marker gates the removal so a user rewrite that drops it is left
untouched, without any out-of-band ownership manifest (Constitution §II — no
persistent state store). The pointer carries no content — it tells the agent to
run `xk skill operator` — so the capability content ships in the binary and
reaches agents on `brew upgrade rk` with no skill-file churn (the **same
anti-freeze principle as `xk agent hook`**).
**Rejected**: tracking ownership in a manifest/state file (Constitution §II);
embedding the recipe/server-URL/pane-identity in a skill body (re-freezes the
exact content `xk skill operator` exists to keep current); a SessionStart hook /
CLAUDE.md pointer / launch-time `--append-system-prompt` injection / MCP
`display_html` tool (all rejected in intake — compaction cost, passivity, missing
hand-launched agents, and Constitution §IV minimal surface respectively).
*Introduced by*: `260714-popk-rk-display-skill-agent-setup` (repurposed for the operator pointer by `260717-agst`)

### Public convention constants and the Codex leaf package
**Decision**: `cmd/xk/agent_setup.go` aliases `tmux.LegacyAgentStateOption` /
`tmux.AgentStateOption` +
`tmux.AgentState*` rather than re-declaring `"@rk_agent_state"` and the state
literals locally; `cmd/xk/agent_hook.go` (the writer) likewise aliases the same
`tmux.AgentState*` constants and resolves the CLI through `internal/gigfacts`.
`internal/codexstate` holds three matching private
wire-token constants and exports `CLIName` so the hook writer carries no Codex
literal.
**Why**: the hook and the convention share the public constants, while the leaf
Codex projection must avoid an import cycle with its tmux consumer.
**Rejected**: independent constants; importing tmux from codexstate; a CLI-name
literal in `agent_hook.go`.
*Introduced by*: 260705-dmex-generic-agent-state-tier; 261026-a24w-fix-codex-waiting-indicator; 261207-nwno-hooks-through-gig-events

### Stable interface in settings, logic in the binary (`xk agent hook`)
**Decision**: gig installs a thin, never-changing line that delegates to the
`xk agent hook` subcommand (also permanently invocable as the hidden root alias
`agent-hook`); put ALL logic (moment mapping, per-fire fact resolution,
comm-validated ancestor walk, value formatting, `tmux set-option` write) in the
Go binary.
**Why**: a hook logic fix reaches every running agent on `brew upgrade rk`, with
no settings churn and no session restarts. An inlined one-liner would be frozen
twice (in `~/.claude/settings.json` at install time and in the harness's
session-start snapshot), letting a binary-updated reconciler and a settings-frozen
writer skew and suppress agent state fleet-wide.
**Rejected**: keep raw one-liners + drift detection (a doctor check / UI
surfacing — mitigates *discovery* of the skew, not the fleet-wide migration
itself); binary-if-present + pure-tmux fallback inline (the fallback string IS
the frozen logic being removed, and doubles the surface). No
pure-tmux fallback when the binary is missing: silence is acceptable because the
PID-liveness reconciler already clears state from dead agents and a stranded
value clears when the agent/pane dies; the residual live-idle-agent case (a lost
write on a still-running agent) is surfaced instead by `active`'s exposed age on
the machine surfaces.
*Migration*: *logic* changes need no re-setup or restart. Event-registration
changes need one `xk agent setup` re-run plus session restarts (the mapping lives
in the harness configs gig writes).
*Introduced by*: `260707-qfps-rk-agent-hook-indirection`

### Installed moments map to fixed state tokens; lifecycle projection stays in the binary
**Decision**: gig's moments map to hexokit's tokens — `session_start`→`stamp`,
`turn_start`/`tool_start`/`tool_end`→`active`, `waiting`→`waiting`,
`idle`/`session_end`→`idle` — and the binary applies the payload gates (the
mid-turn source, the idle field, and Codex's effective reviewer, question and
ownership facts) before writing state or identity.
**Why**: the moment vocabulary describes the CLIs (gig's), while what each
moment writes is hexokit's policy. A raw Codex permission event precedes reviewer
selection and does not prove a human dialog. The stable command shape supports
binary logic updates; a new registration still needs setup and harness
activation.
**Rejected**: treating every permission check as human waiting; using global
configuration in place of effective per-turn context; embedding lifecycle
projection in generated shell commands.
*Introduced by*: 260707-qfps-rk-agent-hook-indirection; 261026-a24w-fix-codex-waiting-indicator; 261207-nwno-hooks-through-gig-events

### Reject (don't escape) shell-unsafe rk paths; the stable path never Cellar-pins
**Decision**: resolve the stable path via `LookPath("run-kit")` →
`LookPath("rk")` →
`os.Executable()` without `EvalSymlinks`, and `validateHookPath`-reject any path
containing `' " $ ` backslash with a clear install-time error rather than escaping
it or silently falling back to bare `rk`. The `<launcher>` path is the deliberate
complement: it DOES resolve to the Cellar binary, via `EvalSymlinks(rkPath)` —
see § Design Decisions → The hook line execs one executable.
**Why**: hook-env PATH is untrustworthy, so the absolute path must be embedded;
`EvalSymlinks` on the stable path would pin the version-locked Cellar path and
re-freeze the hook
(defeating the whole change); escaping would have to survive several nested
quoting layers (shell-in-JSON — fragile to write and review); a bare-`rk`
fallback reintroduces the PATH dependency the absolute path exists to remove. Such
paths never occur under Homebrew/conventional layouts, so the install-time error is
essentially unreachable, and whatever caller triggered the install — a human at a
TTY or an agent passing `--yes` — sees the error and can act.
*Introduced by*: `260707-qfps-rk-agent-hook-indirection`

### The hook line execs one executable: the launcher when rk owns it
**Decision**: the installed line names a single absolute executable — the
rk-owned launcher (Cellar-targeted) when the launcher-pointer step reports it in
place, else the brew stable symlink from `resolveRkPath()`. During `xk update`,
`brew upgrade` runs with `HOMEBREW_NO_INSTALL_CLEANUP=1`, `xk update` atomically
re-points the rk-owned launcher symlink (`repointLauncherTarget`) to the newly
linked Cellar binary (`filepath.EvalSymlinks(brewBinPath)`) before running
best-effort `brew cleanup` (skipping cleanup if re-pointing an old-keg symlink
fails), and `xk serve` retains its start-time `repointLauncher(true)` as
recovery for manual `brew upgrade`.
**Why**: gig's installed argv runs as ONE command without a shell `||` fallback.
Homebrew unlinks the stable symlink before the network-bound install phase and
relinks in `finish`, while the old Cellar target stays on disk under
`HOMEBREW_NO_INSTALL_CLEANUP=1` until `xk update` atomically swaps the launcher
symlink onto the new Cellar binary and then cleans up the superseded keg —
eliminating the cleanup-to-restart dangling window. code-server's `RK_BIN` uses
the same launcher for the same window. A foreign or declined pointer falls back
to the stable path. Exposing `active`'s age on the machine surfaces is the
defense in depth against any lost write that still slips through.
**Rejected**: a second path in the argv (gig's argv is a single command; a shell
chain would re-freeze logic in settings); converting the launcher symlink into a
`/bin/sh` wrapper script (breaks symlink-only ownership guards across versions
and adds a hop to `agentHookAncestorHops`); inline `tmux set-option` fallback
(re-freezes option name/format); Cellar path pinned as the only path at install
(re-freezes the hook).
*Introduced by*: 260916-la8z-hook-launcher-upgrade-window; 261207-nwno-hooks-through-gig-events; 261215-plox-fix-upgrade-hook-launcher-window

### The launcher's install-time target resolves the PATH-found stable symlink
**Decision**: the launcher's target at install time is
`filepath.EvalSymlinks(rkPath)` (fallback: `rkPath` unchanged), not the running
setup binary's `selfpath.Resolve()`; the serve-time re-point (which runs from
the installed daemon) uses `selfpath.Resolve()`.
**Why**: `bin/hexokit agent setup` from a dev worktree is routine here, and
`resolveRkPath` deliberately does not trust the running binary's location — the
machine's launcher must point at the installed Homebrew binary regardless of
which build ran the installer.
**Rejected**: `selfpath.Resolve()` of the setup binary (points the machine's
hooks at a dev build that will vanish).
*Introduced by*: 260916-la8z-hook-launcher-upgrade-window

### Session-ref = the session UUID only (not the transcript path)
**Decision**: `@rk_pane_agent_session`'s `<session-ref>` for `claude` is the session UUID
alone, not the transcript path and not both.
**Why**: the UUID is the official identity for the SDK read APIs, and the
transcript path is **resolvable** from the UUID (gig's `chat path` maps
`claude:<uuid>` to the conversation file), so **Principle X**
("hooks carry only the underivable") says carry only the UUID. A colon-free value
also keeps the first-colon split trivial.
**Rejected**: stamping the full path (redundant with the UUID, and path is
resolvable); stamping both (schema bloat, two sources to keep in sync).
*Introduced by*: `260713-nh86-chat-session-identity`

### Liveness borrowed from the same pane's agent-state option (no pid on `@rk_pane_agent_session`)
**Decision**: `@rk_pane_agent_session` carries no pid segment; the agent-session
reconciler reuses the
same pane's agent-state pid/shell reconciler outcome (a single shared `stale`
boolean in `parsePanes`) rather than adding a second liveness source.
**Why**: one liveness signal per pane, written by the same binary on the same
fires — a dead agent must zero BOTH agent-state and agent-session fields, and it
does so from one
decision. The reconciler restructure (`agentPID > 0 ? !alive : isShellCommand`
→ `stale`, then zero both field-sets when `stale`) keeps the two tiers provably in
lockstep.
**Rejected**: adding a `:<pid>` segment to `@rk_pane_agent_session` (schema bloat + a duplicate,
potentially-skewing liveness source); a separate agent-session-only liveness heuristic.
*Introduced by*: `260713-nh86-chat-session-identity`

### Accepted-event identity stamps and SessionStart boot state
**Decision**: every accepted hook event carrying a valid session ID stamps
`@rk_pane_agent_session` and `@rk_pane_chat`. Root SessionStart events stamp idle
except during compaction; Codex ownership rejection suppresses both writes.
SessionEnd idle mappings are provider-specific and do not delete identity.
**Why**: session rotation needs repeated identity stamps, startup needs a
boot-ready state, and compaction must preserve an in-flight turn. Process
liveness reconciliation covers crashes and killed agents independently of hooks.
**Rejected**: SessionStart-only identity stamping; idle stamps during compaction;
a separate ready state or boot option; trusting a child event to own its parent's
pane merely because it inherits the tmux environment.
*Introduced by*: 260713-nh86-chat-session-identity; 260903-4czh-boot-ready-spawn-inject; 261026-a24w-fix-codex-waiting-indicator

### Bounded, TTY-guarded, single-object stdin parse; validated before write
**Decision**: `readHookInput` is TTY-guarded (`os.ModeCharDevice` — a manual
terminal invocation is never read), bounded (`io.LimitReader`, ~1 MiB), decodes a
**single** JSON object (`json.Decoder.Decode`, no EOF dependence), and validates
the payload's session-identity field
with the same rule the reader applies to a ref before stamping.
Every failure is silent — no stamp — and the agent-state write still proceeds.
**Why**: the harness docs don't guarantee stdin EOF semantics, so a single-object
Decode (not `io.ReadAll`) is the correct primitive; the TTY guard keeps a manual
`xk agent hook` from blocking; the bound guards a hung producer; validating before
write keeps a value the reader would reject from ever being stamped (writer/reader
symmetry). This preserves the tested never-fail contract with no new error path.
**Rejected**: `io.ReadAll` to EOF (can block indefinitely — no EOF guarantee);
stamping the raw `session_id` unvalidated (a whitespace/control value the
reconciler would silently drop).
*Introduced by*: `260713-nh86-chat-session-identity`

### Claude Task-tool events carry root identity
**Decision**: Claude stamps identity on all registered events, including
PreToolUse during Task-tool activity. This rule is scoped to Claude; Codex
checks its own transcript ownership before any write.
**Why**: the observed 1,489 Claude subagent transcript files carry the parent
session UUID on sidechain lines. Codex has a distinct subagent source and
session identity, so the same ownership assumption does not apply there.
**Rejected**: restricting Claude identity stamps to prompt/start/stop events;
generalizing Claude's payload ownership to every provider.
*Introduced by*: 260713-nh86-chat-session-identity; 261026-a24w-fix-codex-waiting-indicator

### Window rollup: active pane first, else first set; per-pane truth also ships
**Decision**: `ResolveAgentPane(panes)` returns the active pane's agent session
(provider, ref, and pane id) if set, else the
first pane (in tmux order) carrying one; `rollupAgentSession(panes)` delegates to
it, discarding the pane id. The per-pane `AgentProvider`/
`AgentSessionRef` are serialized alongside the window rollup.
**Why**: additive JSON with consumers not yet built (cheap to revise later), the
common case is one agent pane per window, and shipping per-pane truth means a
later multi-pane rule change needs no backend contract break. Mirrors
`rollupAgentState`'s active-first precedence and pure-helper shape.
**Rejected**: a window-only rollup with no per-pane fields (would force a contract
break to revisit the multi-pane rule).
*Introduced by*: `260713-nh86-chat-session-identity`

### Agent-session identity does not require a transcript file
**Decision**: the identity reconciler does NOT stat
`~/.claude/projects/**/<ref>.jsonl`. Codex waiting-state reconciliation has a
separate bounded transcript requirement; unavailable context leaves hook state
unchanged without discarding identity.
**Why**: it would add per-pane-per-poll filesystem I/O to guard a pathological
case; a live agent's transcript exists by construction, and the transcript-reading
consumers (operator actuation, fork, closed-resume, auto-name) surface a missing
transcript naturally as a read error. Keeps agent-session
identity derived purely from tmux pane options at request time (Constitution II).
**Rejected**: stat-on-reconcile (I/O cost with no correctness gain for the live
case).
*Introduced by*: `260713-nh86-chat-session-identity`

### One bounded Codex projection for hooks and runtime reads
**Decision**: `internal/codexstate` projects effective reviewer, root ownership,
and pending async/blocking questions from a 64 KiB metadata head and 8 MiB tail.
Known pending questions survive unrelated work; only matching replies or explicit
lifecycle completion/cancellation resolve the corresponding question kind.
**Why**: automatic reviewers are autonomous work, and async questions can coexist
with an active thread. Shared projection keeps hook writes and read-side
reconciliation consistent without a second durable question schema.
**Rejected**: global reviewer guesses; ordinary user text as question dismissal;
timeouts or frontend-only pulse suppression; unbounded transcript scans.
*Introduced by*: 261026-a24w-fix-codex-waiting-indicator

### Manual approval resumption uses a read-only runtime summary
**Decision**: waiting Codex panes can derive active/idle from bounded managed-daemon
`thread/read` summaries only with a matching root transcript proving no pending
question. Failure preserves the hook value; reads perform no state writes.
**Why**: PermissionRequest has no matching approval-answer hook, while PostToolUse
can arrive after a long resumed command. Runtime activity alone cannot disprove
an unanswered question.
**Rejected**: waiting until tool completion as the only resume signal; resuming or
subscribing to threads; a background watcher, cache, or client polling loop.
*Introduced by*: 261026-a24w-fix-codex-waiting-indicator

### Derived state without a transition time carries epoch zero
**Decision**: both tmux read paths clear the epoch to zero when runtime
reconciliation replaces waiting with active/idle. Later hooks restore native
timestamps.
**Why**: a runtime summary has no transition time. Reusing the waiting epoch
would invent elapsed duration and could prematurely trigger idle backoff.
**Rejected**: retaining the old waiting age; inventing a read-time timestamp;
persisting a parallel transition clock.
*Introduced by*: 261026-a24w-fix-codex-waiting-indicator

### Target the pane's server via `tmux.OriginalTMUX`, not `$TMUX`
**Decision**: derive the `-S <socket>` server-targeting prefix from
`tmux.OriginalTMUX`, not `os.Getenv("TMUX")`.
**Why**: `internal/tmux`'s `init()` unsets `$TMUX` on import (so the daemon's bare
tmux calls hit the default socket); `OriginalTMUX` captures the caller's real
socket in a var initializer that runs before that `init()`. It is the established
seam (same as `riff.go` / `context.go`). Deriving `-S` from it also survives hook
contexts like `tmux run-shell` that set `$TMUX_PANE` but not `$TMUX`.
*Introduced by*: `260707-qfps-rk-agent-hook-indirection`

### Factory-built command instances for both agent verbs
**Decision**: the `setup` and `hook` commands are built by factory functions
(`newAgentSetupCmd` / `newAgentHookCmd`) returning fresh `*cobra.Command`
instances — one family member under `agentCmd`, one root alias each — with flag
variables bound per-instance; the shared logic stays in the `runAgentSetup` /
`runAgentHook` cores.
**Why**: a cobra command object cannot have two parents; two hand-declared
near-identical literals would drift (especially the hook's four-part never-fail
machinery, which must be provably identical on both forms).
**Rejected**: cobra `Aliases` (only aliases a name at the same tree level,
cannot span root↔family); a root alias that shells out or re-dispatches to the
family member (needless indirection, breaks flag passthrough).
*Introduced by*: `260815-r2wp-agent-family`

### Deprecation alias hidden; permanent alias silent
**Decision**: the `agent-setup` root alias is `Hidden: true` + cobra
`Deprecated` (a one-line stderr pointer naming `xk agent setup`, then runs
normally with identical flags and exit codes); the `agent-hook` root alias is
`Hidden: true` with NO `Deprecated` and no warning of any kind, comment-marked
permanent so no future cleanup sweep removes it.
**Why**: the cli-layering spec's root-count target and § Hidden plumbing hide
aliases; cobra's `Deprecated` gives the standard warn-and-run behavior for the
human-typed form; the machine-invoked form must stay byte-silent — the
never-fail contract means a deprecation line on stderr would leak into hook
contexts that don't redirect stderr.
**Rejected**: a visible deprecated twin (defeats the grouping); any warning on
`agent-hook` (contract violation — installed hook lines carry the literal
forever).
*Introduced by*: `260815-r2wp-agent-family`

### Dual-write both pane names in one chained exec
**Decision**: `xk agent hook` writes both `@rk_pane_agent_state`/`@rk_agent_state`
(and both agent-session names, `@rk_pane_agent_session`/`@rk_pane_chat`) inside
its single `;`-chained tmux exec (`hookOptionBatch`) — discrete argv elements,
no shell.
**Why**: fab-kit reads only the legacy unscoped agent-state name until its
new-then-old read
ships; the migration copies old→new, never new→old, so a write-side switch would
blind fab's pane map. The agent-session pair keeps the fallback name readable by
pre-upgrade daemon binaries during the window.
**Rejected**: switch writers to the new name only (breaks fab-kit until its
new-then-old read ships); keep legacy-only writes (defers the whole scope-rename
window another release's worth of stragglers).
*Introduced by*: 260828-5jlp-tmux-option-dual-read-external-keys

### Agent-session identifier spellings
**Decision**: Go fields `AgentProvider`/`AgentSessionRef` (JSON
`agentProvider`/`agentSessionRef`), resolver `ResolveAgentPane`, operator
template flag `requiresAgentSessionRef`, frontend fork gate
`FORKABLE_AGENT_PROVIDER`.
**Why**: the shortest spellings that keep the provider/ref pair visually
parallel to the option name `@rk_pane_agent_session`.
**Rejected**: `AgentSessionProvider`/`sessionProvider` — longer without
disambiguating (exactly one provider/ref pair per pane).
*Introduced by*: `260904-bf1l-agent-session-identity-rename`

### gig owns hook placement; hexokit keeps only the writer
**Decision**: `xk agent setup` installs hooks only through `gig events install --by
hexokit` and reads status through `gig events status`; the hook writer resolves
its per-CLI facts from the installed line's flags or gig's seed cache. No table of
agent CLIs, config formats or native events remains in hexokit.
**Why**: hook placement needs intimate knowledge of every agent CLI, which gig
now owns (Constitution III) — a new CLI or vendor event needs a gig update, not a
hexokit release. Keeping the writer in the binary keeps hook *logic* fixes free of
settings churn.
**Rejected**: keeping a private installer for one release as a fallback (Rule 4);
running gig on a hook fire (a fire must never spawn gig — the flags and the seed
cache carry the facts).
*Introduced by*: 261207-nwno-hooks-through-gig-events

### Old hooks are removed by an explicit teardown, not by setup
**Decision**: `xk agent setup` only installs through gig; it never edits an entry
an older xk wrote, and names those files with `xk agent teardown && xk agent
setup`. `xk agent teardown` removes every hook hexokit installed — gig's through
`gig events rm`, and the old entries found by their released shapes — after a
preview and consent.
**Why**: an automatic hand-over inside setup had to prove ownership of entries in
other tools' configs with no person in the loop, and each review round found
another edge case (aliases, races, customized or copied entries, value types). An
explicit, previewed command can use a simple greppable rule: the person sees
exactly what goes and confirms it.
**Rejected**: the automatic hand-over in setup — first removal-before-install with
snapshot/restore, then install-first with per-file approval, then shape checks,
then exact regeneration — each correct only as far as its edge cases were
anticipated.
*Introduced by*: 261207-nwno-hooks-through-gig-events

### The hook line carries a format version, not the release version
**Decision**: the installed argv carries `--hook-format=<N>` (`gigfacts.HookFormat`),
bumped only when the line changes. `xk agent hook` declares the flag and reads
nothing from it.
**Why**: gig compares installed entries exactly, so a release version in the line
would rewrite every entry on each upgrade — Codex would ask to re-trust its hooks
and harnesses would need restarts — although nothing about the hook changed. A
format constant gives the same grep handle and keeps an upgrade a no-op; gig's
`gig-events:hexokit` mark identifies the owner.
**Rejected**: `--version=<xk release>` (churn on every release); teaching gig to
ignore a version token (a caller-specific rule, which gig's Constitution IV
forbids); leaving the flag undeclared on the hook (it would fall through as an
argument and turn every fire into a no-op).
*Introduced by*: 261207-nwno-hooks-through-gig-events

### agy telemetry never answers decisions
**Decision**: gig does not hook agy's PreToolUse/PostToolUse, and Stop's idle
write requires the payload's `fullyIdle` (the line's `--idle-field=fullyIdle`);
gig's agy entry replies `{}` (no-decision JSON).
**Why**: agy's tool-permission hooks are decision contracts; emitting allow/deny
for telemetry would hijack user permissions, and a stop with background tasks
running is not at rest.
**Rejected**: mapping a permission event to `waiting` (no honest signal exists);
treating every Stop as idle.
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection

## Context Usage and Step TPS (`@rk_pane_context_usage`, `@rk_pane_step_start`)

Context usage and step-level throughput split cleanly between the hook hot path (ephemeral timestamps and clears only, 0 `gig` calls) and the daemon's async `daemon.ChatStatsWorker` (`app/backend/internal/daemon/chatstats.go`) (393a):

- **Hook-side bracketing & clears (`cmd/xk/agent_hook.go`)**: On `turn_start`, `tool_end`, and `active`, `xk agent hook` stamps `<epoch_ms>:<pid>` into `@rk_pane_step_start` (`tmux.PaneStepStartOption`) inside its single batched write. On `session_start` / `stamp` with `source == "clear"`, a mid-turn source (`compact`), or a `<cli>:<id>` differing from the pane's existing `@rk_pane_context_usage` session reference, `xk agent hook` unsets `@rk_pane_context_usage` and `@rk_pane_step_start` inside the same batched write. On `idle`, `tool_start`, `waiting`, and `session_end`, the hook invokes zero `gig` commands and leaves `@rk_pane_step_start` intact for the daemon worker to consume.
- **Daemon async derivation (`daemon.ChatStatsWorker`)**: Wired into `sseHub.pollServerUnit` (`ObserveWindows`, non-blocking) and post-fold/reap `Retain`, with `NotifyPane(server, paneID)` exposed for direct single-pane refresh. A semaphore caps concurrent `gigfacts.ChatStats` queries (default `4`), per-`(server, paneID)` in-flight tracking coalesces overlapping bursts through a unified `runPaneLoop`, and steady-state observations with unchanged `(sessionRef, agentPID, state, stateEpoch, stepStartMS)` (including pre-populated daemon-start panes with no pending step start) trigger zero `gig` calls. Queries trigger on `idle`/`waiting` observations, mid-turn `tool_start` (`active` epoch advances while `@rk_pane_step_start` stays unchanged), transitions to `unknown` while a live `(agentPID, ref)` remains, or `NotifyPane`.
- **TPS calculation, stamping, and error handling**: `ChatStatsWorker` calls `gigfacts.ChatStats(ctx, ref)` over `internal/stdioexec`'s warm `gig serve --stdio` pool and writes pane options via `tmux.SetPaneOption` / `tmux.UnsetPaneOption` over `internal/tmux`'s persistent `tmux -C` command pipe, firing `OnStamped(server)` (wired to `apiServer.WakeSSE`) so connected clients receive updated context usage without waiting for the safety poll. Native `*stats.TPS > 0` wins; otherwise step-level TPS computes `round1(output_tokens / (elapsed_ms / 1000.0))` when `stepPID == pid` and elapsed duration lies in `[200ms, 600_000ms]` (preferring `observedTime - stepStart` when in range and `<= now`, falling back to `now - stepStart`); repeat observations of the same `(observed_unix, pid, session_ref)` after `@rk_pane_step_start` is cleared preserve existing TPS across 7-, 8-, and 9-segment values. On `ErrChatStatsUnavailable`, `@rk_pane_context_usage` is unset and `OnStamped` fires; on `ErrInvalidChat` (older `gig`) or transient errors, existing `@rk_pane_context_usage` remains untouched.
- **Read and reconciliation (`internal/tmux`, `internal/sessions`, `cmd/xk`)**: `#{@rk_pane_context_usage}` is field 12 (`<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>[|<output>[|<effort>]]`) and `#{@rk_pane_step_start}` is field 17 of `paneFormat`, parsed into `PaneInfo.ContextUsage *PaneContextUsage` (`UsedTokens`, `CapacityTokens`, `Percent`, `OutputTokens`, `TPS`, `Model`, `Effort`, `ObservedAt`, `AgentSession`) plus unserialized `ContextUsageRaw` and `StepStartRaw` (`json:"-"`) for the daemon worker. `parsePanes` zeroes `ContextUsage`, `ContextUsageRaw`, and `StepStartRaw` whenever the agent PID is stale/dead (and zeroes `ContextUsage` when PID or `AgentSession` mismatches). `sessions.FetchSessions` rolls `ContextUsage` up to `WindowInfo.ContextUsage` (active pane first, else first set), and `xk mux panes --json` and `xk status --json` project the `snake_case` `CLIContextUsage` (`ToCLI()`) under `context_usage`. (261212-q983) (261212-12r9) (393a)

### Daemon async `ChatStatsWorker` over warm pipes instead of hook-time `gig chat stats`
**Decision**: Keep `@rk_pane_step_start` stamped and compaction/session-change clears inside `xk agent hook`'s single batched tmux write (0 `gig` calls), and run `gigfacts.ChatStats` asynchronously inside `daemon.ChatStatsWorker` over `internal/stdioexec` (`gig serve --stdio`) and `internal/tmux` (`tmux -C`), waking SSE on stamp.
**Why**: Constitution Principle III forbids spawning `gig` on hook or derive-tick hot paths; a short-lived hook process cannot reuse the daemon's warm `gig --stdio` and `tmux -C` pipes, whereas the daemon async worker rides both (~0.2–0.5 ms), deduplicates steady-state polls, bounds concurrency, and keeps `@rk_pane_step_start` timestamps exact (Constitution Principle X).
**Rejected**: Running `gig chat stats` synchronously inside `xk agent hook` (cold-forks `gig` on every turn/tool boundary and violates Constitution III); running `gig` synchronously inside `sessions.FetchSessions` (blocks SSE derive ticks).
*Introduced by*: 261216-393a-agent-hook-batch-and-daemon-chatstats
