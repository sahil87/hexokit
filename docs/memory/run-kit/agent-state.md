---
description: "Agent lifecycle and session identity: the three-state tmux convention, liveness reconciliation, window rollup and duration, seven-harness runtime registry, hook binary and installer, and process facts from gig (comm lists and the host rule via the facts cache). Covers Codex effective-reviewer and question projection, root ownership, bounded read-only runtime reconciliation, fallback limits, and unknown transition epochs."
type: memory
---
# Agent-State Tier (`@rk_pane_agent_state`)

The generic agent-lifecycle tier: a tmux **pane** user option that any agent
harness writes and run-kit reads natively. (260705-dmex) The cross-repo
contract lives in [`docs/specs/agent-state.md`](../../specs/agent-state.md) (this
memory file records what run-kit actually implemented).

## Two-Tier Ownership Model

Agent status splits into two tiers with distinct owners:

- **Tier 1 — fab pipeline state** (change / stage / display-state): owned by the
  fab pipeline, derived natively per pane from `.fab-status.yaml` →
  `.status.yaml` (`internal/fabstatus` — see
  [tmux-sessions](/run-kit/tmux-sessions.md) § Fab-Tier Derivation). Stays
  fab's.
- **Tier 2 — generic agent-lifecycle state** (`active` / `waiting` / `idle`):
  owned by run-kit, carried in the `@rk_pane_agent_state` tmux pane user option,
  written by agent-harness hooks for **any** agent (Claude, codex, copilot,
  gemini, opencode, …) in **any** directory under **any** workflow.

Per constitution **Principle X — Hooks Carry Only the Underivable**, hooks push
only ephemeral in-flight lifecycle state; everything derivable (PR links,
branches, worktrees) is derived server-side — which is why PR links use branch→PR
derivation (see [architecture](/run-kit/architecture.md)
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
the pure `formatAgentStateValue(state, epoch, pid)` in `cmd/rk/agent_hook.go`. The
option name and public state constants live in
`app/backend/internal/tmux/tmux.go` (`AgentStateOption`,
`AgentStateActive`/`Waiting`/`Idle`); `cmd/rk/agent_setup.go` and
`cmd/rk/agent_hook.go` alias them. `AgentState` is a named string type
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
fields are skipped). Field 11 (`pane_pid`) is the `rk mux panes` liveness-walk
root (`PaneInfo.PanePID`, `json:"-"`; see
[agent-messaging](/run-kit/agent-messaging.md)). It costs **zero extra subprocess** — it rides the existing
`list-panes` call `ListWindows` already issues per session. The same dual-read
applies to the agent-session fields: `agentSessionRaw` = field 10
(`#{@rk_pane_agent_session}`) when non-empty else field 9 (`#{@rk_pane_chat}`,
the fallback name carried for one release). (260904-bf1l-agent-session-identity-rename)

`PaneInfo` carries two serialized agent-state fields: `AgentState tmux.AgentState`
(`json:"agentState,omitempty"`, `active|waiting|idle`, empty = unknown) and
`AgentStateEpoch int64` (`json:"agentStateEpoch,omitempty"`, 0 = unknown), plus
the unserialized `AgentPID int` (`json:"-"` — the reconciled pid segment, 0 when
absent or stale, zeroed together with `AgentState`; the `rk mux panes`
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
  matched case-sensitively — the ONE shell predicate, also read by the `rk mux
  send` unknown-state warning and as the `rk mux panes` liveness-walk trigger;
  see [agent-messaging](/run-kit/agent-messaging.md)),
  **both** `AgentState` and `AgentStateEpoch` are zeroed regardless of a leftover
  option value. This auto-clears a stranded `active` left by an Esc-interrupted or
  killed agent (the guppi lesson) — a real agent command like `claude` keeps its
  state. The reconcile decision itself lives in the shared
  **`agentStateStale(pid, command)`** helper: a pid-carrying value is trusted iff
  the agent process is alive (kill-0 liveness), and a legacy two-segment value
  falls back to the shell-command heuristic.

**Single-pane read for the `rk mux` verbs** — `PaneAgentState(ctx, paneID,
server) (AgentState, error)` (`internal/tmux/pane_target.go`) reads ONE pane's
`#{pane_current_command}` + `#{@rk_agent_state}` + `#{@rk_pane_agent_state}` via
`display-message -pt` (requesting both names), prefers the new name when
non-empty (`parsePaneFacts` field 4 over field 3 — the same new-wins rule
`parsePanes` applies to fields 9/6), parses via `parseAgentState`, and reconciles
through the SAME `agentStateStale` helper `parsePanes` applies — one reconcile
decision, never a divergent copy. An
absent, unparseable, or reconciled-away value reads as `""` (unknown, never
partial trust); a tmux failure (e.g. a dead pane) is the error return. It backs
the two first-party CLI readers of the convention: the **`rk mux send`
agent-state gate** and the **`rk mux await` observer** (both in
[agent-messaging](/run-kit/agent-messaging.md)).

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
  states (`waiting`/`idle`) — the machine surfaces (`rk mux panes`, `rk mux
  capture` — see [agent-messaging](/run-kit/agent-messaging.md)) carry it for
  `active` as well.
- **`tmux.FormatAgentDuration(elapsedSeconds int64) string`** — the `Ns`/`Nm`/`Nh`
  floor-division style (`<60s`→`Ns`, `<3600s`→`Nm`, else `Nh`;
  non-positive → `""`), byte-compatible with fab's duration-string format so the
  frontend surface is unchanged. It lives in `internal/tmux`, so the sessions
  rollup and the operator check's `agent_state` delta format durations through one function.

`FetchSessions` calls the rollup per window inside the enrichment loop
(`nowUnix := time.Now().Unix()` captured once for the whole loop).

## `rk agent hook` — Hook Logic in the Binary (`cmd/rk/agent_hook.go`)

The hook body installed into harness settings is a stable
*interface* (`agentStateHookCommand` above). Runtime logic lives in this Go
subcommand and its shared projection packages; binary-only fixes apply to
existing installed commands. Event-mapping changes require `rk agent setup`
and the harness's activation steps. (260707-qfps) (a24w) The canonical
invocation is `rk agent hook --agent <name> <state>` — the `hook` member of the
`agent` family (`agent.go`); the old root form `rk agent-hook <state>` is a
**permanent hidden alias** (never deprecated, never warns — installed
settings.json hook lines carry that literal frozen at install time, so it must
resolve silently forever; cli-layering delegation rule 3). Both instances are
factory-built (`newAgentHookCmd`) off the one `runAgentHook` core with the
`--agent` flag bound per-instance, and both carry the complete never-fail
machinery below. (260815-r2wp-agent-family) `<state>` ∈ `active | waiting |
idle`, `--agent` selects the harness
whose runtime descriptor drives pid resolution and payload parsing (default
`claude`; the flag help lists all seven providers). (nnqu)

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

**Runtime registry** (`cmd/rk/agent_registry.go`, shared by the hook writer, the
installer, and `rk doctor`): one `agentRuntime` descriptor per provider —
claude, codex, gemini, copilot, kimi, opencode, agy — carrying only the hook
payload shape: `provider` (the canonical wire token: the
`@rk_pane_agent_session` prefix and the transcript registry key),
`sessionIDField`, `compactSource`, `needsJSONOutput`, and
`idleRequiresFullyIdle`. Process facts — `binary`, `comm`, `host` — are gig's
(`internal/gigfacts`): the hook writer's ancestor walk reads them from the seed
cache, and the installer's PATH gate (`agentBinaryOnPath`) and display binary
(`providerBinary`) read `process.binary` through `gigfacts.Load` (one-shot
verbs). The payload's session-identity field is per-provider: `session_id` for
claude/codex/gemini/kimi/opencode, camelCase `sessionId` for copilot, protojson
`conversationId` for agy (the descriptor's `sessionIDField` picks the
authoritative field). `agentRuntimeForName` resolves a provider token directly,
or a comm name through `gigfacts.ReadCache()` + `LookupComms`: every CLI
carrying the name is tried in gig's order and the first with a registered hook
runtime wins, so a custom definition extending a provider (a-kimi over kimi)
cannot hide it. An unknown `--agent` is a silent no-op (exit 0, writes
nothing). Runtime handling and installation are orthogonal axes: a provider
resolves in the runtime registry with **no** installer entry. (nnqu)
(261206-2f3x-agent-cli-facts-from-gig)

**Flow** (`runAgentHook`, the testable core): (1) `$TMUX_PANE` guard — unset →
exit 0 with no subprocess (defense in depth; the wrapper also short-circuits on
it); (2) validate `<state>` via the aliased `isAgentState` (unknown → no write);
(3) resolve the agent's runtime descriptor from the shared runtime registry via
`agentRuntimeForName(agent)` — by provider token or comm name through the
cache (unknown `--agent` → no write); (4) read the stdin payload once (`readHookInput`) and
apply the per-provider gates (Codex lifecycle/ownership projection, the agy
`idleRequiresFullyIdle` gate and the stamp token's `compactSource` gate — see
§ Codex Lifecycle Projection and § Agent Session Identity → Writer); (5)
resolve the pid via the ancestor walk; (6) write the pane option. Every failure
path is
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

**Write** (`writeAgentStateImpl`): **one** `tmux [-S <socket>]` exec carrying two
`;`-chained `set-option` commands as discrete argv elements —
`set-option -pt <pane> @rk_pane_agent_state <value> ; set-option -pt <pane>
@rk_agent_state <value>` (tmux command chaining, no shell — Constitution §I) —
via `exec.CommandContext` with a 5s timeout — value formatted by the pure
`formatAgentStateValue`. The dual-write exists because fab-kit reads only the
retired unscoped pane name until its new-then-old read ships; the
`writeAgentSessionImpl` stamp dual-writes its two option names through the same
shape. The
server is targeted via `-S <socket>` derived from **`tmux.OriginalTMUX`, NOT
`os.Getenv("TMUX")`**: `internal/tmux`'s `init()` strips `$TMUX` from the process
(so the daemon's bare tmux calls hit the default socket), and importing that
package here triggers that strip; `OriginalTMUX` captures the caller's real socket
in a var initializer that runs before `init()`. This is the established seam —
same one `riff.go` / `context.go` use. Deriving `-S` from it (rather than relying
on the child re-exporting `$TMUX`) also survives hook contexts like
`tmux run-shell` that set `$TMUX_PANE` but not `$TMUX`. `tmuxSocketArgs` splits
the `<socket>,<pid>,<session>` `$TMUX` value on the first comma; empty/malformed →
bare invocation (default socket, best effort — the wrapper's `|| true` holds).

**Known gap — the tmux exec has the same upgrade-window class.** `rk agent hook`
execs `tmux` via PATH (through the tmux guard shim → brew symlink), so a **tmux**
upgrade re-opens the same dangling-binary window for the write itself that the
two-path wrapper closes for the rk binary. Not addressed — recorded as the
residual gap.

## Codex Lifecycle Projection

`cmd/rk/agent_hook_codex.go` passes Codex payload fields to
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

## `rk agent setup` — Hook Installer (`cmd/rk/agent_setup.go`)

`rk agent setup` (the `setup` member of the `agent` family in `agent.go`) is
the explicit opt-in
installer that writes into an agent harness's **user-global** config so any
session of that agent, anywhere, reports state. The old root form
`rk agent-setup` survives as a **hidden deprecation alias** — a second
factory-built instance (`newAgentSetupCmd`) sharing the `runAgentSetup` core,
`Hidden` + cobra `Deprecated`, printing a one-line stderr pointer naming the new
form while running identically with the same flags and exit codes.
(260815-r2wp-agent-family) Modeled on guppi's explicit
`agent-setup` command rather than a silent sync ("explicit feels honest").

**Consent flags** (toolkit Principle 1/5): because it mutates user-global
harness config (`~/.claude/settings.json`, `$CODEX_HOME/hooks.json`, and the
other registry targets), the confirmation is
gated through a `consent` struct (`yes` / `dryRun` / `stdinIsTTY`) resolved once
per run in the `RunE` and threaded through `runAgentSetup` → `applyAgentConfig`
→ `applyAgentHooks` / `removeLegacySkill`. The single decision point is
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
(`rk agent setup </dev/null` — the exact non-interactive shape an agent uses) as a
terminal, which would make the refusal silently not fire. A non-`*os.File` reader
(a test's `strings.Reader` or a pipe) is not a TTY, so tests default to the
non-interactive path unless they set `stdinIsTTY` explicitly. Pinned by
`TestIsTerminalRejectsNonTTYFiles`.

The installer owns five artifact families.

- The **launcher pointer** at `~/.local/share/rk/bin/run-kit` targets the
  resolved Cellar binary. Setup writes it ahead of the hooks that use it.
- **Per-agent hooks and plugins** use the three installer kinds below.
- **User-global shims** include `tmux`, `rk-browser`, and Linux `xdg-open`.
  Each install or update has a named consent summary. The opener lines use the
  `browser opener` prefix and name the shim. `--dry-run` shows the script diffs.
  The shared marker block prepends the shims directory and exports
  `BROWSER=rk-browser`. See [tmux guard](/run-kit/tmux-guard-shim.md) and
  [browser shim](/run-kit/browser-shim.md).
- The **GUI display block** evaluates `rk gui env` through the launcher pointer
  inside tmux panes, so enabled GUI displays reach new shells via `DISPLAY` and
  `RK_GUI_SOCKET`. See [GUI agent verbs](/run-kit/gui.md#agent-verbs).
- The **`/operator` pointer skill** is installed by `agent_setup_operator_skill.go`.

The command surface is `rk agent setup` / `rk agent setup --uninstall`, and
`--uninstall` reverses every family. The
visual-display context-injection role belongs to the **`rk skill` bundle** (served
by the `skill` subcommand, aggregated by the coming `shll agent-setup`), described
in [cli](/run-kit/architecture/cli.md) § CLI Subcommands. `rk agent setup` places
exactly one skill, and it carries no content: the **`/operator` pointer skill**,
whose body tells the agent to run `rk skill operator` and follow it, so nothing
placed can go stale against the binary. Placement follows the toolkit's
two-tier rule over gig's data: the neutral
`~/.agents/skills/operator/SKILL.md` is always written, and each installed CLI
whose `gig skills dirs` rows lack the neutral root gets a copy at its first
user directory (with v0.5.3 that is claude, `$CLAUDE_CONFIG_DIR/skills` else
`~/.claude/skills`). Per-CLI copies add
`disable-model-invocation: true`; the neutral copy keeps to the portable
`name`/`description`/`metadata` fields. Placement is resolved by
`operatorSkillTarget(home, dirs)`; `operatorSkillPlacement(home, cli)` asks gig
for that CLI's directories, and `rk operator`'s kickoff checks the copy its
agent's CLI reads through the same function. Uninstall enumerates gig's current
definitions with a fresh `gig clis --json --full` read (not the identity
cache), so a definition added after the cache was written is still cleaned up. Ownership is the
`metadata: managed-by: rk agent setup` marker: a marker-less file at either path
(zero-byte included) is never written or removed. Install shows a one-line
summary (the full body under `--dry-run`) and asks; uninstall is ungated, removes
only `SKILL.md`, and prunes the directory only when empty. `rk operator` types
`/operator` only when the harness's copy is rk-owned
([cli](/run-kit/architecture/cli.md) § `rk operator` runs without fab). The
other skill trace is a **one-release legacy cleanup** that removes a stale
`rk-display` copy left by an older run-kit (see § Legacy `rk-display` Cleanup).
(260717-agst)

**Per-agent installer registry** (`agentRegistry(home) []agentConfig`): one entry
per supported harness — **Claude Code** (`~/.claude/settings.json`), **Codex**
(`$CODEX_HOME/hooks.json`, default `~/.codex`), **Gemini CLI**
(`~/.gemini/settings.json`), **GitHub Copilot CLI**
(`$COPILOT_HOME/hooks/run-kit.json`, default `~/.copilot`), **Kimi Code**
(`$KIMI_CODE_HOME/config.toml`, default `~/.kimi-code`), **OpenCode**
(`~/.config/opencode/plugins/run-kit.js`), and **Antigravity CLI** (`agy`,
`~/.gemini/config/hooks.json`). Each `agentConfig`
carries a display `name`, the registry provider token (the installed
wrapper's `--agent` value), an **installer kind** with its target path(s), an
ordered `[]agentHook` (event + optional matcher + fixed state token), and a
`postInstallNote` naming the harness-side activation step (below). Installs are
**PATH-gated** (a harness whose `process.binary` — read from gig's facts
through `gigfacts.Load`, probed through the `agentBinaryOnPathFn` seam — is not
on PATH is skipped with a note); uninstalls are **ungated** so removal still
works after the harness itself is gone. The command's Long help (`agentSetupLong`) names every supported
harness and its config target (kept honest by
`TestAgentSetupLongListsEveryProvider`). (nnqu)

**Three installer kinds** (`installerKind`) share the one consent/diff/dry-run/
uninstall machinery: (nnqu)

- **jsonHooksMerge** — a nested
  `hooks → <Event> → [{matcher?, hooks:[{type:"command", command}]}]` merge
  preserving everything non-rk: claude, codex, gemini. The agy variant
  (`namedHooksDoc`, targeting `~/.gemini/config/hooks.json`) handles a document
  whose top level is named hooks: rk owns exactly the `run-kit` key, holding
  flat PreInvocation/Stop handler arrays.
- **markerFile** — a whole marker-owned file, the native one-file-per-source
  shape: copilot's hooks file (mode **0600**, flat camelCase entries, matcher on
  the entry) and opencode's JS plugin (mode **0644** — over opencode's event
  stream, the only hook surface; the plugin pipes each event payload to
  `rk agent hook` itself). Ownership is **every-entry**
  (`markerFileOwned`, `cmd/rk/agent_setup_markers.go`): a managed-by comment
  marker means rk-authored outright; a JSON hooks file is rk-owned only when it
  parses AND every hook entry's command carries an rk marker. A mixed user+rk
  file is never overwritten or removed — install and uninstall both leave it
  byte-exact with a narrated skip.
- **markerBlock** — kimi's `$KIMI_CODE_HOME/config.toml`: a marker-owned
  `[[hooks]]` block upserted/removed via the shared
  `upsertMarkerBlock`/`markerBlockBounds` machinery (no TOML parser; only the
  four documented fields `event`/`matcher`/`command`/`timeout` are emitted —
  unknown fields fail the whole config load; surrounding content is preserved
  byte-exactly). Dry-run previews render **only the managed block region**,
  never unrelated config values (credentials never printed).

The Claude event→state mapping:

| Event | Matcher | State |
|-------|---------|-------|
| `UserPromptSubmit` | — | `active` |
| `PreToolUse` | — | `active` (heartbeat; also covers subagent tool churn) |
| `Notification` | `permission_prompt\|elicitation_dialog\|agent_needs_input` | `waiting` |
| `Notification` | `idle_prompt` | `idle` (backstop — `Stop` doesn't fire on every turn-end path, e.g. Esc-interrupt) |
| `Stop` | — | `idle` |

The other six harnesses (the verified per-harness capability matrix — versions,
mechanisms, install targets, identity fields, transcript support, activation —
lives in [`docs/site/agent-hooks.md`](../../site/agent-hooks.md)): (nnqu)

- **codex**: UserPromptSubmit/PreToolUse/PostToolUse→active,
  PermissionRequest→waiting, Interrupt/Stop/SessionEnd→idle,
  SessionStart→stamp (sources startup\|resume\|clear\|compact). These are
  installed default tokens; § Codex Lifecycle Projection defines the effective
  reviewer, question, and ownership gates. PostToolUse/Interrupt coverage
  requires those entries to be installed and trusted through Codex `/hooks`.
- **gemini**: BeforeAgent/BeforeTool→active, Notification(ToolPermission)→waiting
  (**observability-only** — Gemini permission prompts cannot be answered by hooks,
  but the event fires before the prompt), AfterAgent/SessionEnd→idle,
  SessionStart→stamp (sources startup\|resume\|clear only — no mid-turn compact
  source).
- **copilot** (camelCase event names): sessionStart→stamp,
  userPromptSubmitted/preToolUse→active, permissionRequest and
  notification(permission_prompt\|elicitation_dialog)→waiting,
  notification(agent_idle)/agentStop→idle. Identity + lifecycle **only** — no
  transcript adapter (a session's identity does not determine a conversation
  file), so transcript-backed actions stay gated off; see
  [agent-send](/run-kit/agent-send.md).
- **kimi**: SessionStart→stamp, TurnStarted/PreToolUse→active,
  PermissionRequest→waiting, Stop→idle.
- **opencode**: session.created→stamp, session.status busy→active,
  permission.updated→waiting, session.idle→idle — via the installed JS plugin,
  which resolves every event's session through the SDK (`client.session.get`)
  and ignores any with a `parentID` (child/subagent sessions never reach rk;
  resumed roots work with no new session.created). The plugin no-ops outside
  tmux (`TMUX_PANE` unset) and swallows every error.
- **agy**: PreInvocation→active + identity stamp, Stop→idle (fullyIdle-gated).
  There is **no waiting signal** (PreToolUse/PostToolUse are deliberately not
  hooked — their contract answers permission decisions, and telemetry must never
  emit allow/deny) and **no SessionStart event** (identity lands on the first
  model invocation).

Subagent/child harness events (Codex SubagentStart/Stop, Kimi
SubagentStart/Stop, Copilot subagentStart/Stop) are registered by **no**
installer — enforced by a registry-wide assertion test. Codex also suppresses
ordinary lifecycle events with a confirmed subagent transcript source;
OpenCode filters `parentID` in its plugin. These guards do not establish
ownership between independent non-subagent Codex roots sharing a pane. (nnqu) (a24w)

**Post-install activation** (`postInstallNote`, printed on install whenever the
harness has a step rk cannot perform): the native activation steps stay **user
actions** — Codex skips non-managed hooks until trusted (the user runs `codex`,
opens `/hooks`, and trusts the run-kit entries; until then the hooks are
installed but **INACTIVE**); Gemini, Kimi, and agy read hook config at session
start (restart or new session); Copilot loads hook config at CLI start; OpenCode
loads plugins at startup. (nnqu)

**Doctor aggregation**: `rk doctor`'s `agent hooks` row (`agentHooksCheck`)
aggregates across **every** registry agent — per-agent generation
classification including marker-file/marker-block presence and staleness —
instead of returning after the first entry. (nnqu) For the JSON-hooks agents
(`jsonHooksStatus`) the row inspects exactly what setup would replace or
remove, because its failure hints say "re-run `rk agent setup`": the handlers
`rkEntryCommands` returns for each matcher group of Claude, Codex and Gemini,
and the commands under agy's `run-kit` key. Each command's generation comes
from `rkHookGeneration` and its binary paths from `installerHookPaths`, both
read off the recognized wrapper, so text inside a quoted path changes neither.
A user-owned command, a handler of another type and another tool's named hook
are not rk installs and never fail the row. (my1f) The path check is
**multi-path**: a two-path wrapper carries two paths. For the marker-file and
marker-block agents `hookRkPaths` extracts every double-quoted token immediately
before each ` agent hook ` occurrence, and the
opencode plugin is parsed for both of its consts via `extractRkHookCommands`.
The row **fails only when every embedded path dangles**; a dangling launcher
with a live stable path (the expected state between brew cleanup and the next
daemon start) or a dangling stable path with a live launcher passes with an
advisory note (`launcher <path> dangling — re-run rk agent setup`), and a
single-path wrapper passes with the note `single-path wrapper — re-run rk agent
setup to add the launcher fallback`. There are three generations — the
two-path shape is generation 3, like the single-path `agent hook` wrapper.
An agent with no rk artifacts whose harness binary is on PATH (the installer's
`agentBinaryOnPath` gate, injected as the check's `onPath` seam) turns the row
WARN-shaped — still OK, with a `WARNING: <name> (<binary>) on PATH without
hooks — run \`rk agent setup\`` note — because its pane state can never arrive;
with no agent CLI on PATH the row keeps the optional "not installed" note
([daemon-lifecycle](/run-kit/daemon-lifecycle.md) § `rk doctor` `agent hooks` row).

**Hook command** (`agentStateHookCommand(launcherPath, stablePath, state, provider)`): a **stable
delegating wrapper** that keeps all logic in the rk binary (see § `rk agent hook`
above) —

```sh
/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "<launcher>" agent hook --agent claude <state> 2>/dev/null || "<stable>" agent hook --agent claude <state> 2>/dev/null || true'
```

Two machine-derived absolute paths, each covering the other's upgrade hole:
**`<launcher>`** is the rk-owned launcher symlink (`selfpath.LauncherFor(home)` =
`~/.local/share/rk/bin/run-kit`), whose target is the resolved Cellar binary —
live through Homebrew's unlink→install→link window, in which the brew-prefix
symlink dangles (see [build-and-release](/run-kit/build-and-release.md)
§ Homebrew Distribution). **`<stable>`** is the `resolveRkPath()` result (the
brew-prefix stable symlink), re-linked in Homebrew's `finish` — it covers the
gap between the old keg's cleanup and the daemon's next re-point of the
launcher. The `||` chain advances **only on exec failure** (127/126): `rk agent
hook` itself always exits 0, so a binary that runs is never retried on the
second path. Both paths are validated by `validateHookPath` before any file is
written, and both sit double-quoted inside the single-quoted `sh -c` body. The
brew daemon re-points the launcher at every `rk serve` start — see
[daemon-lifecycle](/run-kit/daemon-lifecycle.md) § `rk serve` Wiring.

The single-path and two-path wrappers are both third-generation installer commands. Rerunning setup replaces recognized wrappers with the current generated form. Harnesses load the updated hooks at session start. (my1f)

The interpreter is absolute like both rk paths: hooks fire under the
harness's environment, and a bare `sh` fails on sessions whose PATH lacks /bin.

The `$TMUX_PANE` guard stays in the wrapper as a cheap short-circuit (no binary
spawn outside tmux); `|| true` preserves the never-fail contract even if both
binaries are missing or moved (silent no-op is acceptable — the PID-liveness
reconciler clears stranded values, and `active`'s exposed age flags the
live-idle-agent case). state and provider are fixed registry literals;
the only machine-derived interpolations are the two paths, closed by
`validateHookPath` (below). Delegating to the binary means hook *logic* changes
ship with the binary on `brew upgrade rk`, no settings churn, no session
restarts. (260707-qfps) Every installer kind carries the same two-path fallback
in its own syntax: the JSON hooks merge and copilot's marker-owned file embed
the shell wrapper verbatim, kimi's TOML block embeds it through
`tomlBasicString`, and the opencode plugin declares `const RK` (launcher) plus
`const RK_FALLBACK` (stable) and retries **only on a spawn-level exec failure**
(the child `error` event — the exact equivalent of the shell's 127, since a
spawned process's non-zero exit never retries).

**agy wrapper variant** (`agentStateHookCommandJSON`): agy's hooks.json handler
contract parses stdout as a JSON result object, so this variant runs the
identical two-path report (braced `{ … || …; }` group) and then echoes `{}` — a
well-formed **no-decision** result (an empty object carries no allow/deny/continue field,
so native permission and termination behavior is preserved exactly). It always
exits 0 — the trailing echo is the last command. (nnqu)

**Install-time path resolution** (`resolveRkPath()`): the `<stable>` path
embedded in the wrapper is resolved once per `runAgentSetup` invocation. It prefers
`exec.LookPath("run-kit")` (a long alias the formula installs), then falls back to
`exec.LookPath("rk")`, then `os.Executable()`. Either LookPath hit yields the
STABLE Homebrew symlink (`/home/linuxbrew/.linuxbrew/bin/{run-kit,rk}` or
`/opt/homebrew/bin/{run-kit,rk}`, NOT the version-pinned Cellar path) — both
stable symlinks resolve to the same binary, so the order is functionally
equivalent, and the `resolveRkPath` test is order-agnostic (asserts only
non-empty + absolute). The `os.Executable()` fallback runs **without**
`filepath.EvalSymlinks` (resolution would pin the Cellar version and re-freeze the
hook's stable path). **Installed hooks embedding `…/bin/rk` remain valid indefinitely**: `rk`
stays a real on-PATH symlink (per the canonical-swap invariants — see
[build-and-release](/run-kit/build-and-release.md) § Homebrew Distribution), so a hook
resolved to `/opt/homebrew/bin/rk` keeps working. (260709-gidk) Before any merge
BOTH paths — the `<stable>` result and the home-derived `<launcher>` path — are
run through `validateHookPath`: a path containing any of `' " $ ` backslash (all
shell-active inside the wrapper's double-in-single quoting) **fails the install
with a clear error** — reject-don't-escape (escaping would have to survive three
nested quoting layers; such paths never occur under Homebrew/conventional
layouts, so the error is essentially unreachable in practice and a caller — human
at a TTY or agent passing `--yes` — sees it and acts).

The **launcher's own target** is resolved separately from the path embedded in
the wrapper: `filepath.EvalSymlinks(rkPath)` of the validated PATH-found stable
symlink — the resolved Cellar binary — falling back to `rkPath` unchanged when
it does not resolve. The running setup binary's own location is deliberately
not trusted: a dev-worktree `bin/rk agent setup` still points the machine's
launcher at the installed Homebrew binary (the same posture `resolveRkPath`
takes). The serve-time re-point, which runs from the installed daemon, uses
`selfpath.Resolve()` instead.

**jsonHooksMerge install** (`mergeHooks`/`unmergeHooks`, pure functions over
`map[string]any` so tests skip the filesystem/prompt):

- Merges under the nested shape
  `hooks → <Event> → [ { matcher?, hooks: [ { type:"command", command } ] } ]`
  (the claude/codex/gemini targets). The agy `namedHooksDoc` variant merges into
  a document whose top level is named hooks: rk owns exactly the `run-kit` key,
  holding flat PreInvocation/Stop handler arrays. (nnqu)
- For Claude, Codex and Gemini, setup matches individual handlers against complete installer commands (`rkHandlerCommand` → `rkHookGeneration` in `agent_setup_ownership.go`). A handler is rk's only when its `type` is absent or `command` and its command equals, in full, a wrapper form a release wrote: the inline `tmux set-option` state write (generation 1: plain, with `$PPID`, or with the Claude ancestor walk), the `agent-hook` delegate under `sh` or `/bin/sh` (generation 2), or the single-path or two-path `agent hook` wrapper, plain or with the JSON result (generation 3). The wrapper must name a registry provider token (a process name such as `node` does not count) and a state token, and embed a binary path its releases accepted: absolute with none of `' " $ ` \`, and for the two-path forms also free of control characters. Everything else is user-owned: a command that reads the legacy state option, a wrapper with a shell operation added before, after or inside it, a bare `tmux set-option` write, a hand-edited wrapper. Setup leaves a user-owned handler in place and installs its own beside it.
- Setup removes managed handlers once per touched event, then appends the configured entries. Uninstall removes managed handlers from every event and prunes groups and containers that empty as a result; an event whose array was already empty stays. In mixed groups, user handlers retain their content and order, and the group's matcher and other fields survive. Dry runs preview the same merge. (my1f)
- `TestHookOwnershipCoversEveryReleasedWrapper` pins each released form as a string literal, so a change to the generators cannot drop an installed form out of recognition; a form that falls out is left in place beside the new hook and every event writes state twice. A new wrapper form adds a literal case there.
- **Consent context + confirm before write**: `applyAgentHooks` (the hooks step
  `applyAgentConfig` runs — see § Installer Structure) renders a **semantic
  per-entry summary** on the interactive and `--yes` paths (`renderHooksSummary`:
  one `+ {event} ({matcher}) → {state}` line per registry row — the SessionStart
  row displays as `session stamp + idle (boot-ready)` — plus a preservation note and a replace/remove
  count computed by `countRkEntries` over the CURRENT settings, never hardcoded;
  the uninstall form is a single `- removes N rk-owned hook entries` line). The
  **full** `current` vs `proposed` sorted-indented-JSON bodies render only under
  `--dry-run` (the shared `renderArtifactDiff` helper — the explicitly-requested
  preview data). A no-op (identical) is reported and skipped without prompting;
  otherwise the write decision routes through `consent.authorizeWrite` (see the
  § `rk agent setup` consent flags above) — `--dry-run` skips the write,
  `--yes`/`-y` writes without prompting, an interactive TTY reads a `[y/N]` answer
  (`confirm`, default No) from the injected `io.Reader` (testable without a TTY),
  and a non-TTY invocation with neither flag **refuses** (error naming `--yes`,
  nothing written). On confirm, `writeSettings` writes mode **0600** (matching
  user-config sensitivity), creating `~/.claude/` via `MkdirAll` if absent. The
  legacy-skill cleanup (`removeLegacySkill`) is gated through the same
  `authorizeWrite` seam, so `--yes` authorizes the `os.RemoveAll` of the legacy
  `rk-display/` directory and `--dry-run` leaves it in place.

**Tolerant read** (`readSettings`): a missing, empty, or all-whitespace settings
file is treated as an empty object (never an error — install must work on a fresh
machine). A genuinely malformed (non-empty, non-JSON) file **surfaces an error
without writing** — anti-clobber: silently treating it as empty would overwrite
user config. Setup rewrites the whole file, so `decodeJSONObject` keeps every
number as written (`json.Number`): an integer beyond 2^53 or a value such as
`1e400` in another tool's settings reaches disk unchanged. `cloneJSONMap` and
the doctor JSON-hooks row decode through the same function. (my1f)

## Installer Structure — Per-Agent Loop, then the User-Global Blocks (`runAgentSetup`)

`runAgentSetup` resolves the home dir, `$ZDOTDIR`, the absolute rk path, and
the launcher path once at its boundary (both paths `validateHookPath`-validated
before anything is written, so everything below stays pure over injected
paths), then runs:

1. **The launcher pointer step** (`installLauncherPointer`, its own consent
   prompt, `launcher:`-prefixed messages) — links `~/.local/share/rk/bin/run-kit`
   → `filepath.EvalSymlinks(rkPath)` (the resolved Cellar binary; falls back to
   `rkPath` unchanged when it does not resolve). It runs FIRST, ahead of every
   per-agent hook install, the shim, and the gui block (artifact before the
   things that exec it — the tmux-shim ordering precedent), because the
   installed hook wrappers exec it first. A declined or foreign pointer never
   blocks the hooks — the wrapper's second path covers a missing launcher. The
   flow is the pointer flow the gui display artifact established: probe →
   consent → `MkdirAll` after consent → re-probe → atomic replace via
   `selfpath.ReplaceSymlink` (temp symlink + rename, stale-temp sweep); an
   already-current symlink is a no-op; a symlink with any other target (a moved
   install, a dangling brew-rename leftover, an older install's stable-path
   target) is relinked on consent; a non-symlink is foreign and left untouched.
   Its verdict (`guiPointerState`: InPlace / Foreign / Declined) is threaded
   into step 4. Skipped entirely on uninstall.
2. **The per-agent loop** — `applyAgentConfig` for each registry row.
3. **`applyTmuxShim`** calls `applyManagedShims` once after the loop. It applies
   the tmux and browser scripts before the shared PATH block, which requires
   all platform shims to be in place. See the
   [install/uninstall contract](/run-kit/tmux-guard-shim.md#requirement-rk-agent-setup-installuninstall-contract).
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
   that reference it), running with `rkPath=""` (removal
   needs no path). See [gui](/run-kit/gui.md) § Agent verbs. (bbv1) (r7v8)

`applyAgentConfig` is the thin per-agent wrapper, running in order:

1. **The installer-kind dispatch** — `applyAgentHooks` (jsonHooksMerge),
   `applyAgentMarkerFile` (markerFile), or `applyAgentMarkerBlock` (markerBlock),
   as described above. Always runs. On install, the agent's `postInstallNote` is
   printed (chatter) whenever the harness has an activation step rk cannot
   perform. (nnqu)
2. **`removeLegacySkill`** — the one-release cleanup of the legacy `rk-display`
   skill (below). Runs only when the agent's `skillsDir` is non-empty.

Each step runs **independently** — its own tolerant read, diff/prompt, and no-op
report — so declining or no-op-ing one does not skip the others. `agentConfig`
carries a `skillsDir string` field; the Claude Code registry row sets it to
`filepath.Join(home, ".claude", "skills")`, and an **empty `skillsDir` means "no
legacy skill to clean for that agent"** — only the hooks install runs (every
non-claude row leaves it empty). `skillsDir` exists
**solely to locate the legacy skill for cleanup**.

### Legacy `rk-display` Cleanup (`removeLegacySkill`, one release only)

`removeLegacySkill` is a **cleanup-only** flow that removes a stale
user-global Claude Code skill at `{skillsDir}/rk-display/SKILL.md` (so
`~/.claude/skills/rk-display/SKILL.md` for Claude Code) left by an older run-kit
that once installed it. The visual-display context-injection role belongs to the
**`rk skill` bundle**, aggregated by the coming `shll agent-setup`. (260717-agst)

- **Runs on BOTH the install and uninstall passes.** `removeLegacySkill` is called
  from `applyAgentConfig` regardless of `--uninstall`. Rationale: re-running plain
  `rk agent setup` is the documented upgrade action (`docs/site/install.md`), so
  most machines only ever reach the install path — a cleanup gated on `--uninstall`
  would never fire for them, stranding the file forever.
- **Uniform behavior across both passes** (keyed on the file's state, not the mode):
  - **Absent** file → **silent** in both modes. A fresh machine produces zero
    rk-display output.
  - **Marker-less** (user-rewritten) file → **left untouched with a skip note** (rk
    only removes files it owns).
  - **Marker-owned** file → **offer removal** (confirm prompt), then `os.RemoveAll`
    the whole `rk-display/` directory. Confirmed first because it deletes the entire
    directory, including any user-added files within it.
- **Recognition machinery**: the marker constants `rkDisplaySkillDir`/`rkDisplaySkillFile`/
  `skillManagedByMarker`, the tolerant `readSkill` (missing → empty, never an
  error), and the whole-file `skillHasMarker` predicate (the whole-file analogue of
  `isRkEntry` — rk owns the entire file, so a `managed-by: rk agent-setup`
  frontmatter-marker presence check gates the destructive removal). No content
  literal exists — the cleanup only LOCATEs and RECOGNIZEs, never writes.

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
See [backend-packages](/run-kit/architecture/backend-packages.md) § `internal/sessions`.

There is **no dual-source fallback**: until `rk agent setup` has been run on a
machine, agent columns read unknown (`—`). Accepted for a single-operator
deployment — rollout is "deploy rk, run `rk agent setup` once per machine"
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
  [ui/status-signals](/run-kit/ui/status-signals.md) § Status Dot. (18ot)
- **Row Minimalism**: the sidebar window row carries no trailing stage-word +
  duration cluster — its status signals are the `StatusDot` plus an owned-PR
  rest glyph (§ Window rows).
- **L1 `agt` register**: the five-register view (out/agt/fab/PR/opr) renders
  `waiting <dur>` on its own line, never muted by flowing output (the pierce
  rule), on BOTH register surfaces — the PANE panel and the row-hover flyout
  card (§ Pane panel five-register view, § Row-hover register flyout card).
- **Attention rollups + nav**: `waiting` counts propagate as `WaitingBadge` chips
  (session row, Host-page server tile, board header, and — since
  `260708-4li7-sidebar-server-tile-waiting-badge` — the sidebar SERVER-panel
  server tile, the fourth badge surface), a pulsing board-pane seam, and the
  `Agent: Next waiting` command-palette navigation (§ Attention Surfacing). See
  [ui/status-signals](/run-kit/ui/status-signals.md) § Attention Surfacing for the surface
  list and the sidebar tile's inline-flex placement (distinct from the Host-page
  tile's absolute top-right, to avoid the sidebar tile's hover-action cluster).
- **Web Push on sustained waiting**: the SSE hub fires one push per sustained
  (≥15s) waiting episode — see [architecture](/run-kit/architecture.md)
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
  fired, so its TUI finished booting. The SessionStart registry row's `idle`
  stamp (see § Installer: SessionStart registry row) is what makes this true at
  boot for registry agents, with no new state value and no schema change (agy,
  which has no session-start event, reaches state-presence on its first
  PreInvocation `active` fire). (nnqu)
- **Capture-settle** (fallback for agents without installed hooks): the pane's
  captured screen is non-blank and byte-identical
  across two consecutive polls (~600ms apart, bounded by a ~25s deadline).

The primitive lives in `internal/inject` (`AwaitReady` polls both signals,
first hit wins; `DeliverWhenReady` is the spawn-then-deliver composite —
readiness wait, then the engine's verified send) and is exposed on the CLI as
`rk mux await --ready` — see [agent-messaging](/run-kit/agent-messaging.md)
§ `rk mux await` observer and [architecture](/run-kit/architecture.md)
§ Backend Libraries → `internal/inject`. Between the state signal and the
sentinel probe sits a geometry floor: a settled pane below 80×20
(`inject.ReadyMinCols`×`inject.ReadyMinRows`) in either dimension classifies
`narrow` — the probe cannot be trusted at that size — instead of being probed.
Ahead of both signals, a capture carrying Claude Code's right-aligned
`Not logged in · Run /login` notice classifies **parked**: a state stamped by
an unauthenticated boot is not boot-readiness, because the agent cannot act on
a delivery. The notice paints 2–20 s after boot (after the SessionStart `idle`
stamp), so the check only sees a wall already drawn. For hook-less agents the documented
composition is `rk mux await --ready %5 && rk mux send --force %5 '<prompt>'`
(`send` stays gated on agent state, which a hook-less pane never has; `--force`
is the documented pairing). Caveat: a settled **first-run dialog** can
false-fire the settle signal — the delivery engine's echo probe catches it
(`ProbeFailure` → the caller degrades), so readiness is a heuristic, not a
proof.

## Agent Session Identity (`@rk_pane_agent_session`)

A **second** pane user option, written by the **same** `rk agent hook` binary on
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

- **`<provider>`** — a lowercase token (`[a-z][a-z0-9_-]*`) equal to the runtime
  registry's canonical provider token — one of `claude`, `codex`, `gemini`,
  `copilot`, `kimi`, `opencode`, `agy` (`cmd/rk/agent_registry.go`).
  The backend routes on this prefix; the frontend gates on presence. (nnqu)
- **`<session-ref>`** — a provider-defined opaque reference. For `claude` it is
  the **session UUID only** — NOT the transcript path (the path is derivable from
  the UUID by glob, so Principle X says carry only the UUID; a colon-free value
  also keeps parsing trivial). Other providers carry their native session
  identifier (copilot's camelCase `sessionId`, agy's protojson `conversationId`,
  opencode's `ses_…` id) — the writer stamps whatever the payload's per-provider
  `sessionIDField` yields; per-provider transcript/conversation resolution is
  documented in [agent-send](/run-kit/agent-send.md). (nnqu) The value is split on the **first** colon
  (providers never contain a colon; a ref might in principle, so the tail is the
  ref verbatim).
- `tmux.AgentSessionOption = "@rk_pane_agent_session"` is declared **once** in
  `internal/tmux/tmux.go`; `cmd/rk/agent_hook.go` aliases it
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
  presence-gating is provider-agnostic; adapters are additive.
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

### Writer: `rk agent hook` stdin-JSON seam + session stamp (`cmd/rk/agent_hook.go`)

The hook reads the session identity from the harness's hook JSON on stdin (the
field varies per provider — the runtime descriptor's `sessionIDField` picks the
authoritative one). The positional token supplies the default state and the
process tree supplies the pid. Codex refines that state and validates ownership
through the shared transcript projection before writing either option; other
provider gates include compaction and agy's `fullyIdle`. The stdin seam:

- **`readHookInput(r io.Reader) (hookInput, bool)`** — the conservative stdin parse:
  - **TTY guard** — if `r` is an `*os.File` in char-device mode
    (`os.ModeCharDevice`), it is NOT read, so a manual `rk agent hook` invocation
    in a terminal never blocks on stdin.
  - **Bounded** — reads through `io.LimitReader(r, hookStdinReadLimit)` where
    `hookStdinReadLimit = 1 << 20` (~1 MiB), so a hung/pathological producer can't
    stall the agent's turn.
  - **Single object** — `json.Decoder.Decode` into `hookInput` (fields
    `session_id` / `sessionId` / `conversationId` / `source` / `fullyIdle`, plus
    Codex `transcript_path`, `hook_event_name`, `turn_id`, `tool_name`,
    `tool_use_id`, `tool_input`, `tool_response`, and `prompt`)
    returns after ONE complete JSON object, with no dependence
    on stdin EOF (which the harness docs don't guarantee). Unknown JSON keys are
    tolerated. The provider's runtime descriptor picks the authoritative
    session-identity field (`rt.hookSessionID(in)`). (nnqu)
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
  the runtime registry's canonical provider token (never a process comm —
  kimi's comm is `kimi-code` but its provider token is `kimi`) and `sessionID` a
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
  2. **stamp token** (`agentHookStampToken = "stamp"`) → stamp
     `@rk_pane_agent_session`
     (`@rk_pane_chat`), **and** — when the parsed stdin payload's `source` does
     NOT equal the provider's **`compactSource`** — write
     `@rk_pane_agent_state idle:<epoch>[:<pid>]` (the
     boot-ready write: claude's SessionStart fires on
     `startup`/`resume`/`clear`/`compact`,
     and `compact` fires **mid-turn**, where an `idle` write would clobber a live
     `active`; providers with no mid-turn source never trip the gate). An
     unparseable payload withholds both writes: the idle write
     (fail-safe against the mid-turn clobber) and the session stamp (no session id
     can be decoded). This is the token the
     SessionStart row uses; the idle write doubles as a **stale-state clear**,
     overwriting a `waiting`/`active` left in the pane by a previous agent.
  3. anything else → no-op.
- **agy payload gates** — an `idle` write lands only when the Stop payload
  carries `fullyIdle: true` (`idleRequiresFullyIdle`: agy's loop termination can
  leave background tasks running, so anything less stays unknown rather than
  manufacturing an at-rest signal); the identity stamp still proceeds. (nnqu)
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

### Installer: SessionStart registry row (`cmd/rk/agent_setup.go`)

Every harness with a session-start event carries a stamp row in its installer
entry (claude/codex/gemini/kimi `SessionStart`, copilot `sessionStart`, opencode
`session.created` via the plugin; **agy has no session-start event** — its
identity lands on the first PreInvocation `active` fire). (nnqu) The claude row:

| Event | Matcher | Writes |
|-------|---------|--------|
| `SessionStart` | — | `@rk_pane_agent_session`/`@rk_pane_chat` stamp **plus** `@rk_pane_agent_state idle:<epoch>[:<pid>]` (token `stamp`; the idle write is withheld when `source` equals the provider's `compactSource`) |

- The installed command uses the standard `agentStateHookCommand(launcherPath, stablePath, state, provider)`
  wrapper — the positional-token `state` parameter carries the
  `stamp` literal from `h.state = agentHookStampToken`, producing
  `/bin/sh -c '[ -n "$TMUX_PANE" ] || exit 0; "<launcher>" agent hook --agent claude stamp 2>/dev/null || "<stable>" agent hook --agent claude stamp 2>/dev/null || true'`.
  Setup recognizes the complete stamp wrapper during reinstallation and removal.
- **SessionStart's idle write is the boot-ready signal** (see § Boot-Ready
  Signal): `idle` is semantically true of a freshly started/resumed session, and
  the stamp lands within seconds of session start — **before any prompt is
  submitted** (the acceptance bar) — and re-stamps on every session-id rotation.
  It also **clears a stale `waiting`/`active`** left in the pane by a previous
  agent. The write is gated on the hook payload's `source` against the provider's
  `compactSource` because a mid-turn compaction source (claude/codex `compact`)
  fires **mid-turn** — an `idle` write there would clobber a
  live `active` state; the other sources (`startup`/`resume`/`clear`) all
  stamp it. The idle write ships inside the `rk agent hook` binary, so it reaches
  running fleets on `brew upgrade rk` with no settings churn (the § Migration
  binary-vs-settings split).
- **Session-end handling is provider-specific**: Claude has no SessionEnd row;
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
  [api-and-sockets](/run-kit/api-and-sockets.md) § API Layer.

### Lifecycle

Same as the agent-state tier: pane options die with the pane — **no GC, no state
file**. Reader-side reconciliation is the only clearing path (there is
deliberately no writer-side clear and no `SessionEnd` row, per above).

### Deprecation Ledger

The retired unscoped agent-state name `@rk_agent_state` is dual-read
(`paneFormat` field 6, `PaneFactsCtx`'s legacy field, preferring
the scope-named field new-wins) and dual-written (`rk agent hook`'s `;`-chained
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
host (the gen-3 hook text names no option — it calls `rk agent hook`), which is
what makes the `@rk_chat` close-out safe; no `rk doctor` migration row.
(260904-bf1l-agent-session-identity-rename) The agent-state removal change is
gated on fab-kit shipping
its new-then-old pane read (the daemon cannot dictate when other machines' fab-kit
reads the new name) with a fleet-clean `rk doctor` `agent hooks` row for about a
week of updates; it removes the exported `LegacyAgentStateOption`/
`LegacyAgentSessionOption`
constants, the legacy format fields and parser fallbacks, the dual-write second
`set-option`, the `CopyOnly` rows (unset-only for one further release, then
deleted), and `rk agent setup`'s gen-1 recogniser `rkHookMarker` (bound to
`tmux.LegacyAgentStateOption`). The run-kit checklist lives in
[tmux-sessions](/run-kit/tmux-sessions.md) § Deprecation Ledger; the cross-repo
contract + gate is reproduced in
[`docs/specs/agent-state.md`](../../specs/agent-state.md) § Naming / Deprecation
window.

### Migration — two independent seams

Mirrors the agent-state binary-vs-settings split:

- **Every-fire stamping is binary-only** — it ships in `rk agent hook` and reaches
  already-running agents on `brew upgrade rk` with **no settings churn and no
  session restarts** (the installed wrappers already pipe stdin through).
- **The `SessionStart` registry row is an event-mapping change** and follows the
  established rule: **one `rk agent setup` re-run + session restarts** (harnesses
  snapshot hook config at session start). Until that re-run lands, running agents
  still get `@rk_pane_agent_session` (dual-written with `@rk_pane_chat`) from the
  every-fire stamping on their existing
  `active`/`waiting`/`idle` hooks; the SessionStart row only advances *when* the
  first stamp lands (within seconds of start, before any prompt).

## Daemon-Derived Pane Options (`@rk_pane_git_*`)

A third group of `@rk_pane_*` options carries **git info for the tmux pane
border**, and unlike the agent-state/agent-session tiers it is **written by the
run-kit daemon, not by an agent harness hook**:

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
  see [configuration](/run-kit/configuration.md) § the embedded conf's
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

### Explicit `rk agent setup` opt-in, not silent sync
**Decision**: an explicit installer command that shows a diff and asks for
confirmation before mutating user-global config, with `--uninstall`. Every artifact
— the per-agent hooks merge and the cleanup-only `removeLegacySkill` under
`applyAgentConfig`, the user-global tmux guard shim under `applyTmuxShim`, and
the user-global gui display pointer and block under `applyGuiDisplayBlocks` —
runs its own diff-and-confirm through the shared `consent`/`authorizeWrite` seam,
so declining or no-op-ing one does not skip the others.
**Why**: it mutates user-global state (`~/.claude/settings.json`, the shims dir,
shell startup files) — the user chose "explicit feels honest" over agentdock's
silent sync. Matching complete nested JSON hook commands and delimiting owned PATH blocks preserve user additions across installation and removal.
**Rejected**: silent background sync (surprising for a user-config mutation);
per-project install (defeats the "any session anywhere" goal — the whole point is
user-global registration).
*Introduced by*: `260705-dmex-generic-agent-state-tier`

### Hook ownership is whole-command equality with a released wrapper
**Decision**: in the nested hooks shape a handler is rk's only when its command
equals, in full, a wrapper form a release wrote (`rkHookGeneration`). Removal is
per handler, so a matcher group keeps every handler that is not rk's.
**Why**: setup edits a user-global file other tools also write. Anything looser
deletes a handler rk did not write: another tool's handler sharing a group, or
the user's own command that wraps or mentions an rk hook.
**Rejected**: marker substrings with whole-group removal (deletes foreign
handlers and user wrappers on every run and on uninstall); recognizing shapes
no release wrote, such as a bare `tmux set-option` write (a hand-written
command is the user's, and claiming it deletes it).
*Introduced by*: `261205-my1f-preserve-foreign-hook-handlers`

### Doctor reuses setup's ownership and traversal
**Decision**: the JSON-hooks doctor row collects commands the way setup does
(`rkEntryCommands` per matcher group; only the `run-kit` entry of agy's
document) and takes each command's generation and binary paths from the
recognized wrapper (`rkHookGeneration`, `installerHookPaths`).
**Why**: the row's stale and dangling hints tell the user to re-run
`rk agent setup`, which only helps for commands setup will replace. One
definition of ownership keeps the two from disagreeing, and values read off the
wrapper form cannot be changed by text inside a quoted path.
**Rejected**: marker substrings over every `command` string in the file (a user
command mentioning `@rk_agent_state`, another tool's named hook, or a path
containing a marker fails or mislabels the row, and setup leaves all of them in
place).
*Introduced by*: `261205-my1f-preserve-foreign-hook-handlers`

### Non-interactive consent: `--yes`/`--dry-run` + non-TTY refusal (not a silent decline)
**Decision**: gate every `rk agent setup` write through a `consent` struct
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
`rk agent setup </dev/null` shape an agent uses — as a terminal, which would make the
refusal silently not fire. The `[y/N]` prompt suffix is emitted only on the
interactive path so the auto-answered paths don't dangle an unread prompt that
reads as a hang in a transcript.
**Rejected**: keeping the silent EOF-decline (the agent trap); a `--dry-run` that
still writes when combined with `--yes` (violates the preview promise); a bare
`os.ModeCharDevice` TTY check (false-classifies `/dev/null`, refusal never fires).
*Introduced by*: `260717-c424-toolkit-standards-conformance`

### Consent context is a semantic summary; full bodies are `--dry-run`-only
**Decision**: on the interactive and `--yes` paths every `rk agent setup` pending
write renders a semantic summary — the per-entry hooks list with computed
replace/remove counts, a one-line tmux-shim summary, the exact 3-line PATH block
plus placement — and the full current+proposed bodies render only under
`--dry-run`. Each render site branches locally on `cons.dryRun`; the writer stays
`cons.diffWriter(sink)`, so channel routing and the `--yes --quiet` silent-success
net effect are untouched. Counts derive from the actual current settings
(`countRkEntries`) and the rendered script, never literals.
**Why**: a fresh run printed ~230 lines before the first `[y/N]` prompt, drowning
the consent question the output exists to support (and `shll agent-setup`
aggregates runs per tool, multiplying the noise). The full dump protected
nothing: rk never overwrites marker-less files, so the diff only ever showed
rk-owned or fresh content — and for user-authored startup files the honest unit
of change is the owned block, not the user's file echoed back.
**Rejected**: a unified-diff rendering (needs new diff machinery contra
Constitution III for less legibility than the semantic form); a new `--verbose`
flag (extra surface for what `--dry-run` already provides); hardcoded entry
counts (drift the moment the registry grows).
*Introduced by*: `260812-7a58-condense-agent-setup-consent-output`

### Whole-file skill ownership by frontmatter marker; thin pointer, not embedded recipe
**Decision**: the legacy `rk-display` skill is a whole file rk owns outright (no
merge), recognized by the `managed-by: rk agent-setup` frontmatter marker checked
by `skillHasMarker`. `removeLegacySkill` uses that marker to gate the destructive
directory removal (`os.RemoveAll` on `rk-display/`).
**Why**: the marker is the whole-file analogue of `isRkEntry` — it gates the
destructive removal so a user rewrite that drops the marker is left untouched,
without any out-of-band ownership manifest (Constitution §II — no persistent state
store). The visual-display capability content ships in the binary via the `rk skill`
bundle / `rk context` rather than a frozen skill file (the **same anti-freeze
principle as `rk agent hook`**): capability content reaches agents on
`brew upgrade rk` with no skill-file churn.
**Rejected**: tracking ownership in a manifest/state file (Constitution §II);
embedding the recipe/server-URL/pane-identity in a skill body (re-freezes the exact
content `rk context` exists to keep current); a SessionStart hook / CLAUDE.md
pointer / launch-time `--append-system-prompt` injection / MCP `display_html` tool
(all rejected in intake — compaction cost, passivity, missing hand-launched agents,
and Constitution §IV minimal surface respectively).
*Introduced by*: `260714-popk-rk-display-skill-agent-setup` (marker-recognition
repurposed for cleanup by `260717-agst`)

### Public convention constants and the Codex leaf package
**Decision**: `cmd/rk/agent_setup.go` aliases `tmux.LegacyAgentStateOption` /
`tmux.AgentStateOption` +
`tmux.AgentState*` rather than re-declaring `"@rk_agent_state"` and the state
literals locally; `cmd/rk/agent_hook.go` (the writer) likewise aliases the same
`tmux.AgentState*` constants and resolves providers through the shared runtime
registry (`agent_registry.go`). `internal/codexstate` holds three matching private
wire-token constants.
**Why**: the installer and hook share the public convention, while the leaf
Codex projection must avoid an import cycle with its tmux consumer.
**Rejected**: independent installer constants; importing tmux from codexstate.
*Introduced by*: 260705-dmex-generic-agent-state-tier; 261026-a24w-fix-codex-waiting-indicator

### Stable interface in settings, logic in the binary (`rk agent hook`)
**Decision**: install a thin, never-changing wrapper into harness settings that
delegates to the `rk agent hook` subcommand (also permanently invocable as the
hidden root alias `agent-hook`); put ALL logic (comm-validated
ancestor walk, value formatting, `tmux set-option` write) in the Go binary.
**Why**: a hook logic fix reaches every running agent on `brew upgrade rk`, with
no settings churn and no session restarts. An inlined one-liner would be frozen
twice (in `~/.claude/settings.json` at install time and in the harness's
session-start snapshot), letting a binary-updated reconciler and a settings-frozen
writer skew and suppress agent state fleet-wide.
**Rejected**: keep raw one-liners + drift detection (a doctor check / UI
surfacing — mitigates *discovery* of the skew, not the fleet-wide migration
itself); dual-path hook (binary-if-present + pure-tmux fallback inline — the
fallback string IS the frozen logic being removed, and doubles the surface; the
shipped two-path form is launcher-vs-stable — two SPELLINGS of the same binary
delegation, not an inline-logic fallback). No
pure-tmux fallback when the binary is missing: silence is acceptable because the
PID-liveness reconciler already clears state from dead agents and a stranded
value clears when the agent/pane dies; the residual live-idle-agent case (a lost
write on a still-running agent) is surfaced instead by `active`'s exposed age on
the machine surfaces.
*Migration*: *logic* changes need no re-setup or restart. Matcher / event-mapping
changes still need re-setup + restart (that mapping lives in the settings matchers).
*Introduced by*: `260707-qfps-rk-agent-hook-indirection`

### Installed event defaults with provider-specific lifecycle projection
**Decision**: settings map events to fixed state tokens plus `--agent <provider>`.
The binary applies provider-specific payload gates; Codex uses effective
transcript reviewer, question, and ownership facts before writing state/identity.
**Why**: a raw Codex permission event precedes reviewer selection and does not
prove a human dialog. The stable command shape supports binary logic updates;
additional event registrations still require installation and activation.
**Rejected**: treating every permission check as human waiting; using global
configuration in place of effective per-turn context; embedding lifecycle
projection in generated shell commands.
*Introduced by*: 260707-qfps-rk-agent-hook-indirection; 261026-a24w-fix-codex-waiting-indicator

### Reject (don't escape) shell-unsafe rk paths; the wrapper's stable path never Cellar-pins
**Decision**: resolve the wrapper's `<stable>` path via `LookPath("run-kit")` →
`LookPath("rk")` →
`os.Executable()` without `EvalSymlinks`, and `validateHookPath`-reject any path
containing `' " $ ` backslash with a clear install-time error rather than escaping
it or silently falling back to bare `rk`. The `<launcher>` path is the deliberate
complement: it DOES resolve to the Cellar binary, via `EvalSymlinks(rkPath)` —
see § Design Decisions → Two paths in the wrapper, each covering the other's hole.
**Why**: hook-env PATH is untrustworthy, so the absolute path must be embedded;
`EvalSymlinks` on the stable path would pin the version-locked Cellar path and
re-freeze the hook
(defeating the whole change); escaping would have to survive three nested quoting
layers (shell-in-shell-in-JSON — fragile to write and review); a bare-`rk`
fallback reintroduces the PATH dependency the absolute path exists to remove. Such
paths never occur under Homebrew/conventional layouts, so the install-time error is
essentially unreachable, and whatever caller triggered the install — a human at a
TTY or an agent passing `--yes` — sees the error and can act.
*Introduced by*: `260707-qfps-rk-agent-hook-indirection`

### Two paths in the wrapper, each covering the other's hole
**Decision**: the hook wrapper execs the rk-owned launcher (Cellar-targeted)
first and the brew stable symlink second; the `||` chain advances only on exec
failure because `rk agent hook` always exits 0.
**Why**: Homebrew unlinks the stable symlink before the network-bound install
phase and relinks in `finish`, but deletes the old keg only in cleanup after
link; the launcher is live exactly when the stable symlink is not, and the
stable symlink covers the moment after cleanup before the daemon re-points.
Exposing `active`'s age on the machine surfaces is the defense in depth against
any lost write that still slips through.
**Rejected**: inline `tmux set-option` fallback (re-freezes option name/format
into settings.json); retry-with-sleep (covers seconds, not the multi-minute
network-dependent window); Cellar path pinned as the wrapper's only path at
install (re-freezes the hook).
*Introduced by*: 260916-la8z-hook-launcher-upgrade-window

### The launcher's install-time target resolves the PATH-found stable symlink
**Decision**: the launcher's target at install time is
`filepath.EvalSymlinks(rkPath)` (fallback: `rkPath` unchanged), not the running
setup binary's `selfpath.Resolve()`; the serve-time re-point (which runs from
the installed daemon) uses `selfpath.Resolve()`.
**Why**: `bin/rk agent setup` from a dev worktree is routine here, and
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
transcript path is **derivable** from the UUID (the filename IS the UUID —
`~/.claude/projects/<cwd-slug>/<uuid>.jsonl`, findable by glob), so **Principle X**
("hooks carry only the underivable") says carry only the UUID. A colon-free value
also keeps the first-colon split trivial.
**Rejected**: stamping the full path (redundant with the UUID, and path is
derivable); stamping both (schema bloat, two sources to keep in sync).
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
`rk agent hook` from blocking; the bound guards a hung producer; validating before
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
`Deprecated` (a one-line stderr pointer naming `rk agent setup`, then runs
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
**Decision**: `rk agent hook` writes both `@rk_pane_agent_state`/`@rk_agent_state`
(and both agent-session names, `@rk_pane_agent_session`/`@rk_pane_chat`) in one
`;`-chained tmux exec (the shared `dualWritePaneOption` helper) — discrete argv
elements, no shell.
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

### Runtime registry split from installer shape
**Decision**: one runtime descriptor per provider in `cmd/rk/agent_registry.go`
referenced by the hook writer; installer entries add config placement/format on
top; a provider can exist in the runtime registry without an installer.
**Why**: hook firing must not depend on whether the harness was installed through
`rk agent setup` — runtime handling and installation are orthogonal axes, and
coupling writer resolution to installer entries would reject any provider lacking
a Claude-shaped config target.
**Rejected**: a new `internal/harness` package (hook, setup, and doctor all live
in `cmd/rk`; extraction removes no concrete coupling).
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection

### Three installer kinds over one Claude-shaped merge
**Decision**: jsonHooksMerge / markerFile / markerBlock, all sharing the existing
consent/diff/ownership machinery.
**Why**: the verified native formats fall into exactly these three shapes.
**Rejected**: a TOML parser dependency for kimi (only documented fields are
emitted; marker blocks preserve user content byte-exactly) and JSON-merging into
a foreign copilot file (its hooks dir is one-file-per-source — whole-file
ownership is the native shape).
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection

### agy telemetry never answers decisions
**Decision**: agy's PreToolUse/PostToolUse are not hooked and Stop's idle write
requires `fullyIdle`; the wrapper emits `{}` (no-decision JSON).
**Why**: agy's tool-permission hooks are decision contracts; emitting allow/deny
for telemetry would hijack user permissions, and a stop with background tasks
running is not at rest.
**Rejected**: mapping a permission event to `waiting` (no honest signal exists);
treating every Stop as idle.
*Introduced by*: 260908-nnqu-fix-agent-neutral-detection
