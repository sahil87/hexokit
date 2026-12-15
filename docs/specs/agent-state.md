# Agent-State Convention (`@rk_pane_agent_state`)

> The cross-repo contract for generic agent-lifecycle state. HexoKit is the
> writer (`xk agent setup` installs the hooks) and native reader (backend
> `internal/tmux`/`internal/sessions`); fab-kit's `fab pane send`/`pane map`
> become convention *readers* against this same option (fab-kit backlog
> `[ioku]`). This spec is the coordination point — implement against it, not
> against either repo's internals.

---

## Two-Tier Ownership

Agent status splits into two tiers with distinct owners:

- **Tier 1 — fab pipeline state** (change / stage / display-state): owned by the
  fab pipeline, read from `.status.yaml`. Stays fab's.
- **Tier 2 — generic agent-lifecycle state** (active / waiting / idle): owned by
  HexoKit, carried in the `@rk_pane_agent_state` tmux pane user option, written by
  agent-harness hooks for **any** agent (Claude, codex, copilot, gemini,
  opencode, …) in **any** directory under **any** workflow.

This inverts the previous model, where HexoKit consumed a Claude-only,
fab-root-coupled `_agents` pipeline via `fab pane map`. Per constitution
**Principle X — Hooks Carry Only the Underivable**, hooks push only ephemeral
in-flight lifecycle state; everything derivable (PR links, branches, worktrees)
is derived server-side.

---

## The Option

| Property | Value |
|----------|-------|
| Name | `@rk_pane_agent_state` |
| Scope | tmux **pane** user option (`set-option -p`) |
| Value | `"<state>:<epoch_seconds>[:<pid>]"` |
| States | `active` \| `waiting` \| `idle` |
| Example | `waiting:1751790000:48213` |

The epoch segment is **mandatory** — readers compute the state's age from it
(Reader rule 2). The pid segment is the **agent process's pid** and SHOULD be written by all
current writers (resolved inside the `xk agent hook` binary via the
comm-validated ancestor walk of Writer rule 5 — never raw `$PPID`, which records
the harness's ephemeral hook-wrapper shell, not the agent); it feeds the
PID-liveness reconciler (Reader rule 3). Readers MUST
tolerate its absence (legacy two-segment values). A malformed value — wrong
segment count, unknown state, non-integer epoch, or a malformed/non-positive
pid — is wholly unknown; readers never partially trust it.

### State semantics

| State | Meaning |
|-------|---------|
| `active` | A turn is in progress (the agent is working). |
| `waiting` | The agent is blocked on a **human** — a permission prompt, an elicitation/question dialog. This is the highest-urgency, most notification-worthy state. |
| `idle` | The turn is complete; the agent is at rest. |

---

## Current Context Usage (`@rk_pane_context_usage`)

At turn boundaries (`idle`, `tool_start`, `waiting`, `session_end`), `xk agent hook` queries `gig chat stats <cli>:<id> --json` for the pane's reconciled `<cli>:<id>` session reference and stamps `@rk_pane_context_usage` (`<used>|<capacity>|<tps>|<observed_unix>|<pid>|<session_ref>|<model>[|<output>]`). On `turn_start`, `tool_end`, and `active`, `xk agent hook` stamps `@rk_pane_step_start` (`<epoch_ms>:<pid>`) so that when `gig chat stats` reports `output_tokens` without a native `tps`, `xk agent hook` computes step-level TPS (`output_tokens / step_elapsed_seconds`).

Readers (`internal/tmux`, `internal/sessions`, `xk mux panes --json`, `xk status --json`) reconcile `@rk_pane_context_usage` against the same PID-liveness and session-identity rules as `@rk_pane_agent_state` and `@rk_pane_agent_session`. When valid, `PaneInfo` and `WindowInfo` carry `contextUsage` (`camelCase` on `/api/sessions` and `/ws/state`) and `xk mux panes --json` / `xk status --json` carry `context_usage` (`snake_case`: `used_tokens`, optional `capacity_tokens`, optional `percent`, optional `output_tokens`, optional `tps`, optional `model`, `observed_at`, `agent_session`).

---

## Writer Rules

Hook commands that write the option MUST:

1. **Self-locate via `$TMUX_PANE`** — the harness sets it for the pane the agent
   runs in.
2. **No-op outside tmux** — `[ -n "$TMUX_PANE" ] || exit 0` (a hook may fire when
   the agent is not inside a tmux pane).
3. **Never fail the agent** — every path exits 0 (`… 2>/dev/null || true`); a
   broken hook must never break the agent's turn.
4. **Never require the HexoKit *server*, and never fail or block the agent** —
   the hook body SHOULD be the stable `xk agent hook` interface (a thin wrapper
   installed into harness config; all logic lives in the rk binary). The
   `@rk_pane_agent_state` write happens inside the binary via
   `tmux set-option -pt "$TMUX_PANE" @rk_pane_agent_state "<state>:<epoch>[:<pid>]"`;
   no HexoKit **server** need be running at hook-fire time. *(The earlier form
   of this rule banned the rk **binary** too — "depend on nothing but tmux",
   written in reaction to the old `fab hook` model that died outside a fab root.
   That ban is **lifted**: the rule's real intent — hooks must never fail,
   block, or slow the agent, and must not require the HexoKit server — is
   preserved, but the logic now living in the binary is what lets a hook fix
   reach running agents on `brew upgrade rk` with no settings churn and no
   session restarts. Rationale: hook logic was formerly frozen twice — once in
   `~/.claude/settings.json` at install time, once in the harness's
   session-start snapshot — so the #320 PID-liveness reconciler and the frozen
   pid-writing hook skewed between #320 and #321 and suppressed agent state
   fleet-wide. Delegating to the binary removes that freeze.)* If the binary is
   missing at fire time the hook is a silent no-op (the wrapper's trailing
   `|| true`) — for a DEAD agent that is acceptable, because the PID-liveness
   reconciler already clears its state. For a LIVE agent it is not: a lost
   `idle` write leaves a stale `active` that every reader trusts while the pid
   lives, so the pane reads busy indefinitely with no downstream signal. That
   is why the installed line carries ONE binary path chosen for the smallest
   upgrade hole (see the canonical command below): the rk-owned launcher
   symlink, whose target is the Cellar binary — `brew upgrade` deletes it only
   in cleanup, AFTER the new keg is linked, so it is live exactly during the
   unlink→install→link window in which the Homebrew stable symlink dangles.
   gig's argv runs as a single command, so the old two-path `||` fallback is
   gone; when the launcher is not rk-owned the stable path is embedded instead.
   To prevent Homebrew's inline post-link cleanup from deleting the old Cellar
   keg before the launcher moves, `xk update` runs `brew upgrade` with
   `HOMEBREW_NO_INSTALL_CLEANUP=1`, atomically re-points the rk-owned launcher
   symlink to the newly linked Cellar binary immediately after `brew upgrade`
   succeeds, and only then runs best-effort `brew cleanup` (skipping cleanup if
   re-pointing an old-keg symlink failed). `xk serve` still re-points the
   launcher at daemon start as the recovery path for a manual `brew upgrade`.
5. **Carry the agent pid, resolved by a comm-validated ancestor walk in the
   binary** — NOT raw `$PPID`: harnesses spawn hook commands through an
   *ephemeral* intermediate shell that exits when the hook finishes (measured
   with Claude Code — raw `$PPID` recorded that dead wrapper, so liveness
   suppressed every value). `xk agent hook` walks up from `getppid()` (bounded,
   **5 hops** — the delegation adds a wrapper layer: `claude → hook shell →
   sh -c → rk`, and `sh` may or may not exec the final command) until the
   process name equals one of the agent's comm names, or — gig's `host` rule for a
   script CLI — the process is the interpreter named by `process.host` and its
   first argument's basename is the CLI's `process.binary`. The comm list and
   the host rule come from gig's agent-CLI facts in the **seed cache**
   (`$XDG_STATE_HOME/hexokit/gig-facts.json`), read by `--agent`'s provider
   token with no gig run; with no cache the walk validates nothing. The walk
   omits the pid segment entirely when it cannot validate an ancestor — a
   two-segment value that degrades to the reader's legacy fallback, never a
   wrong pid. This is what lets readers trust
   state on *wrapped launches*, where `#{pane_current_command}` reads as a shell
   while the agent runs inside it.

Agent **process names** are gig's facts, not a hexokit table: `process.binary`
and `process.comm` for every defined CLI feed one lowercase set, installed
through `proctree.SetAgentCommNames` wherever facts load, and both the process
walk (`xk mux process`, `xk mux panes`, the operator check) and the sessions
command-pane test ask that one set. `process.host` is never a member — a bare
`node` is not agent evidence; a node-hosted CLI is caught by the bounded
cmdline-token fallback and the hook writer's host rule. A CLI gig adds is
detected without a hexokit release.

Canonical command — the line `gig events install --by hexokit` writes. gig
substitutes its placeholders per CLI and moment at install time (`{chat_field}`,
`{mid_turn_sources}` comma-joined, `{idle_field}`; an empty value stays attached
to its flag), and owns the never-fail tail, the absolute `/bin/sh` and agy's
`{}` reply:

```sh
/bin/sh -c '( "<rk>" agent hook --agent <cli> --chat-field=<field> --mid-turn-sources=<sources> --idle-field=<field> <moment> ) >/dev/null 2>&1; exit 0' gig-events:hexokit
```

`<rk>` is the rk-owned launcher `~/.local/share/rk/bin/run-kit` (target: the
resolved Cellar binary, live through the brew unlink→link window; `xk serve`
re-points it at daemon start after an upgrade) when `xk agent setup`'s pointer
step reports it in place, else the stable brew-prefix path (`resolveRkPath` — an
absolute path with no shell-active characters). A single argv runs as one
command, so there is no shell `||` fallback: the launcher's smaller upgrade hole
is the reason it is preferred.

A hook line written by an older `xk` carries only `--agent <provider> <state>`.
It keeps working: the writer reads the missing per-CLI facts from the seed cache
(`gig-facts.json`, which `xk agent setup` or the daemon writes) and never runs
gig on a fire.

The old root form `xk agent-hook <state>` is a **permanent hidden alias** of
`xk agent hook` (delegation rule 3 of
[`cli-layering.md`](cli-layering.md)): installed hook lines frozen with the
`agent-hook` literal keep working unmodified **forever** — the alias is never
deprecated, never warns, and carries the same never-fail contract — while gig
writes the `agent hook` family form going forward. Existing
installs are not proactively migrated; they roll over on the next setup re-run.

A line with no `--agent` is a **documented silent no-op**: every
installer-generated line carries the flag (gig substitutes the CLI name into
`--agent {cli}`), so an absent flag means a hand-written invocation, and the
writer writes nothing rather than guessing a CLI.

All logic — the comm-validated ancestor walk, the value formatting, the
`tmux set-option` write — lives in `xk agent hook`, which always exits 0 on
every path (a hook must never fail or block the agent; Claude Code reads a
non-zero hook exit as a warning and exit code 2 as blocking). The subcommand
targets the pane's own tmux server via the socket captured from `$TMUX` before
the process strips it, so it works regardless of whether the hook context
re-exports `$TMUX`.

> **Migration**: `xk agent setup` installs through gig and never edits the
> entries an older `xk` wrote itself under the HexoKit mark — it reports them,
> and so does doctor. `xk agent teardown && xk agent setup` moves a machine
> once: teardown removes every hook hexokit installed (gig's, via `gig events
> rm --by hexokit`, and the old ones, found by their `agent hook --agent` /
> `agent-hook --agent` invocation or inline `@rk_agent_state` write, the
> run-kit file names, Kimi markers and agy key) after a preview and consent.
> Existing sessions keep their old lines until they restart (harnesses
> snapshot hook config at session start).
> **Upgrades need no setup.** Hook *logic* ships in the rk binary and takes
> effect on `brew upgrade rk`. The installed line carries `--hook-format=N`,
> which changes only when the line itself does, so re-running setup after an
> upgrade finds every entry unchanged and writes nothing (no Codex `/hooks`
> re-trust, no restarts). Only a new hook format or a changed native-event
> mapping (gig's) needs a setup re-run.

---

## Reader Rules

1. **Absent option** — state is unknown unless a verified runtime supplies it.
2. **Duration from epoch** — readers compute the state's age from the epoch
   suffix for ANY known state, `active` included (an aged `active` is the only
   staleness signal when an `idle` write was lost on a live agent); they MAY
   apply staleness heuristics on top. Display surfaces MAY still render the
   duration only for `waiting`/`idle`.
3. **Reconciler** — clears stranded state from dead agents, in two forms:
   - **PID liveness (primary — pid-carrying values)**: the agent process must be alive (`kill(pid, 0)`; `ESRCH` = dead → treat as no
     agent; `EPERM` counts as alive). The pane's command name is IRRELEVANT for
     these values — a wrapped launch (`#{pane_current_command}` = `bash` while
     the agent runs inside a non-exec'ing wrapper) reports correctly, and a
     killed/crashed agent clears precisely.
   - **Shell-command fallback (legacy two-segment values only)**: a pane whose
     `#{pane_current_command}` is a plain shell (`bash` \| `zsh` \| `fish` \|
     `sh` \| `dash`) is treated as having **no agent**, regardless of a leftover
     option value (the guppi lesson). Known false negative: wrapped launches —
     which is why the pid form is preferred.
   The runtime checks below can correct stale hook state while the agent
   is still alive.
4. **Window rollup** — the displayed precedence is `waiting > failed > active > idle`.
   A runtime failure is a separate display flag. The hook wire tokens stay
   unchanged. `statusPaneId` selects the provider, model and usage for this
   status. Sending and forking still use the active agent pane.

### Runtime checks and attention

- A nested hook cannot replace its parent when the recorded owner PID is an
  ancestor of the new agent. A shared Codex app-server can retain the pane
  environment of its first launcher. HexoKit ignores its inherited hook route
  and discards older stamps from that process, including telemetry.
- An explicit `codex resume <thread-uuid>` in the terminal foreground can
  supply a missing binding. A directory or title alone cannot establish it.
  For identified threads, HexoKit reads the local app-server summary and
  checks the matching transcript for pending questions and completed turns.
  When runtime data is unavailable, a valid hook remains the fallback.
  The last recorded model and effort can be shown without live token metrics.
- After `/new` or an in-app switch, the original resume argument may describe
  another conversation. For foreground Codex panes, tmux reports whether
  the title has the standard spinner or the visible UI shows a running or
  interrupted turn. A running indicator takes priority over an earlier
  interruption. These hints can correct execution without assigning an ID.
  Waiting and error states retain priority. Custom titles and localized or
  hidden indicators can leave execution unknown.
- On Gemini and Copilot turn start, `@rk_pane_agent_turn` records the owner,
  start time in milliseconds and, for Gemini, a relative transcript path.
  If no stop hook fires, a matching Gemini cancellation message or Copilot
  abort event can settle that turn. HexoKit checks the session header and
  the last 64 KiB of the log under the provider's session directory.
- An agy `Stop` with `terminationReason=USER_CANCELED` ends the foreground
  turn even when background jobs remain. Other stops still require
  `fullyIdle=true`. The pane records `cancelled|agy:<session>` until the next
  turn or ordinary stop.
- Claude Code's interactive registry under `$CLAUDE_CONFIG_DIR/sessions`
  (default `~/.claude/sessions`) can correct a hook when the foreground PID,
  pane ID and session ID match. The registry's `busy` status means active.
  Missing or unfamiliar data leaves the hook intact.
- Plain terminal execution comes from tmux's `pane_command_running`. Interactive
  Bash 4.4+ and Zsh sessions using `xk shell-init` emit OSC 133 command boundaries.
  With no markers, output still drives the activity text but cannot light the
  working dot.
- A `Stop` hook with a nonempty `last_assistant_message` records
  `@rk_pane_agent_result` as `<unix-nanoseconds>|<provider>:<session>`.
  Codex can also supply a completed turn ID from its transcript. The browser
  compares result IDs by pane and conversation, treating the first snapshot as
  a baseline. New work can temporarily hide unread status. Viewing the tab
  clears it. Other integrations without result events retain the observed
  transition fallback. A pane marked `agentInterrupted` skips that fallback
  without clearing a previously unread result. Read history remains local to
  the browser.


---

## Lifecycle

Pane options die with the pane — there is **no GC, no state file, no cross-pane
ambiguity**. An option lives on exactly one pane of exactly one tmux server.
Killing the pane (or the server) removes it.

---

## Naming / Deprecation window

The canonical names are `@rk_pane_agent_state` and `@rk_pane_agent_session`.
The retired unscoped `@rk_agent_state` is dual-read for one release window,
and the agent-session key dual-reads its retired previous name `@rk_pane_chat`
the same way; the retired unscoped `@rk_chat` is **closed out** for the
agent-session key — no longer written, no longer read, its CopyOnly migration
row kept (ordered before the `@rk_pane_chat` row) so stale values chain forward
(`@rk_chat` → `@rk_pane_chat` → `@rk_pane_agent_session`) in a single sweep
pass (tmux format expansion resolves `#{@foo}` by walking pane → window →
session → global, so scope is encoded in the name — see
`fab/project/context.md` § Conventions).

During the window:

- **`xk agent hook` writes BOTH names** (one `;`-chained tmux invocation per
  fire) — installed rk binaries of any vintage, and fab-kit (which reads only
  the retired name until its new-then-old read ships), keep working.
- **Readers prefer the new name and fall back to the retired one** — the
  `list-panes` `paneFormat` carries both fields (new wins), `PaneFactsCtx`
  requests both, and `IsEphemeralServer`/`IsProtectedServer` dual-read their
  server-scoped pair the same way.
- **The migration sweep copies forward, never back** — `MigrateLegacyOptions`
  copies the retired pane names onto the new ones (CopyOnly rows: the retired
  pane name is never unset at pane scope; wrong-scope strays are purged) and
  migrates the server keys (`@rk_ephemeral`/`@rk_protected`) fully.
- **`xk doctor`'s `agent hooks` row** reads `gig events status`: a stale or
  dangling hexokit row FAILS with the CLI, path and a re-run hint, and any
  entry still bearing the HexoKit mark FAILS naming its count and path.

Removal of everything below is a follow-up change, **no sooner than one release
after the fab-kit dual-read change ships** and the operator's fleet shows
`xk doctor` `agent hooks` OK everywhere for about a week of updates:

1. The `Legacy*Option` constants (`internal/tmux/tmux.go`).
2. Old-name fallback reads: the server predicates' second `show-option`;
   `paneFormat`'s legacy fields and the new-wins preference in `parsePanes`;
   `PaneFactsCtx`'s legacy field.
3. The dual-write second `set-option` in `xk agent hook`.
4. The CopyOnly semantics on the two pane migration rows (they become
   unset-only for one further release, then are deleted).
5. `cmd/xk/agent_setup_legacy.go` as a whole — the removal of the entries an
   older xk installed — with teardown's legacy half, setup's old-entry note
   and the doctor `agent hooks` row's legacy-entry check (`legacyFindings`).
   `xk agent teardown` itself and the row stay; they then cover gig's entries.

---

## Moment → write mapping

`xk agent setup` no longer knows which native event each CLI reports. gig maps
every CLI's events onto a fixed moment vocabulary — `session_start`,
`turn_start`, `tool_start`, `tool_end`, `waiting`, `idle`, `session_end` — and
`gig events install --by hexokit` writes the caller's command for every moment.
Which native event and matcher a CLI uses is gig's definition — see gig's
[Supported agent CLIs](https://hexokit.com/gig/clis/#lifecycle-events) page, § Lifecycle events.
`gig events status` reports what is installed, current and runnable.

`xk agent hook` maps each moment to the write it performs:

| Positional (moment or legacy token) | Writes |
|-------------------------------------|--------|
| `active`, `waiting`, `idle` | `@rk_pane_agent_state active/waiting/idle:<now>[:<pid>]` |
| `stamp`, `session_start` | `@rk_pane_agent_session` stamp **plus** `@rk_pane_agent_state idle:<now>[:<pid>]` — the boot-ready signal (§ Boot-ready) — via token `stamp`; the idle write is withheld for a mid-turn source and when the facts are unknown |
| `turn_start`, `tool_start`, `tool_end` | as `active` |
| `session_end` | as `idle` |
| anything else | silent no-op |

The stamp token's idle write is withheld for a CLI's `mid_turn_sources`
(`events.payload`) because a SessionStart carrying that source fires mid-turn —
an `idle` there would clobber a live `active`. The stamp lands within seconds of
session start and re-stamps on every session-id rotation. The options written and
their value schema are unchanged.

### Hook writer flags and fact resolution

The installed line passes three per-CLI facts as flags, so a fire never runs gig:

| Flag | Meaning |
|------|---------|
| `--chat-field <name>` | the payload field holding the chat id |
| `--mid-turn-sources <a,b>` | SessionStart sources that fire mid-turn |
| `--idle-field <name>` | a payload boolean required for ordinary idle writes (agy's `fullyIdle`, except explicit cancellation) |

Per fact: a **present** flag is authoritative, even with an empty value. An
**absent** flag means the line was written by an older `xk`, and the fact is read
from the seed cache's `events.payload`. With neither a flag nor a cache entry the
state write still proceeds, the session stamp is skipped (no chat field is known)
and the stamp token's boot idle write is withheld — fail-safe, matching the
unparseable-payload rule.

`--agent` carries gig's CLI name. Any token matching gig's name grammar
(`^[a-z][a-z0-9-]*$`) is accepted; a process name on a hand-written line
(`kimi-code`) is canonicalized to the CLI name through the seed cache and
stamped as the prefix. The provider allowlist is gone — gig decides which CLIs
exist.

### Codex

`internal/codexstate` still projects Codex's live state (parked until gig gains
`gig chat state`). It receives the mapped token and keeps its own transcript
rules, including the SessionStart `source=compact` gate.

---

## Boot-ready

"Safe to type into a freshly spawned agent" is a derived readiness signal, not
a new state: a pane is **boot-ready** when its reconciled
`@rk_pane_agent_state` is present (any of `idle`/`waiting`/`active` — presence
means the agent's hooks fired, so its TUI finished booting) OR, for hook-less
agents, when the pane's captured screen is non-blank and byte-identical across
two consecutive polls (~600ms apart, bounded by a ~25s deadline — the
capture-settle fallback).

The `session_start` moment is what makes state-present true at boot: it stamps
`idle` (semantically true of a freshly started/resumed session) in addition to
the session stamp, which also **clears a stale `waiting`/`active` left in the
pane by a previous agent**. The idle write ships in the `xk agent hook` binary,
so it reaches running fleets on upgrade with no settings churn; it is withheld
for a mid-turn source and when the mid-turn facts are unknown.

The primitive lives in `internal/inject` (`AwaitReady` / `DeliverWhenReady` —
the spawn-then-deliver composite), exposed on the CLI as `xk mux await --ready`
(report: `ready %N (state)` / `ready %N (settled)`). For hook-less agents the
documented composition is:

```sh
xk mux await --ready %5 && xk mux send --force %5 '<prompt>'
```

(`send` stays gated on agent state, which a hook-less pane never has; `--force`
is the documented pairing.) Caveat: a settled first-run dialog can false-fire
the settle signal — the delivery engine's echo probe catches it (ProbeFailure →
the caller degrades), so readiness is a heuristic, not a proof.

---

## Agent Session Identity (`@rk_pane_agent_session`)

A second pane user option, written by the **same** `xk agent hook` binary on the
same hook fires, ties a pane to the **live** agent session running in it.
It is the key every transcript-coupled feature resolves a pane by: operator
actuation (transcript reads), fork and closed-session resume, auto-naming, and
agent-targeted send (`POST /api/windows/{id}/send` with `target:"agent"`) all
start from this option — without it none of them has a session to address (the
pane stays the agent's parent process — Constitution VI).

**Why a hook (not derivation).** Claude Code sessions are disk-owned: every
session persists to `~/.claude/projects/<cwd-slug>/<session-id>.jsonl`, and any
process in the cwd can resume by id. But *multiple transcripts share a cwd*, so
"which session is live in this pane" is underivable from disk, tmux, or git — it
exists only in the hook input JSON, which is exactly the class of fact
**Principle X** reserves for hooks.

### The Option

| Property | Value |
|----------|-------|
| Name | `@rk_pane_agent_session` (const `tmux.AgentSessionOption`) |
| Scope | tmux **pane** user option (`set-option -p`) |
| Value | `"<provider>:<session-ref>"` |
| Example | `claude:6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37` |

- **`<provider>`** — gig's CLI name (`[a-z][a-z0-9-]*`; a process name on a
  hand-written line is canonicalized through the seed cache). The backend
  **routes** on this prefix; the frontend **gates** on
  presence. The value is split on the **first** colon (providers never contain a
  colon; a ref might in principle, so everything after the first colon is the ref
  verbatim).
- **`<session-ref>`** — a provider-defined opaque reference. For `claude` it is
  the **session UUID** (not the transcript path — the path is derivable from the
  UUID by glob, so Principle X says carry only the UUID). The option name is
  declared **once** in `internal/tmux` (`AgentSessionOption`); `cmd/xk/agent_hook.go`
  aliases it (one source of truth per binary, A-021).

### Writer Rules

Identical never-fail contract to `@rk_pane_agent_state` (self-locate via `$TMUX_PANE`,
no-op outside tmux, every path exits 0, no rk **server** required, all logic in
the `xk agent hook` binary, `-S <socket>` targeting via `tmux.OriginalTMUX`).
Beyond that:

1. **Read the hook stdin JSON** — `xk agent hook` reads its stdin (the payload
   every hook event receives): a **TTY-guarded** (`os.ModeCharDevice` — a manual
   terminal invocation never blocks), **bounded** (`io.LimitReader`, ~1 MiB),
   **single-object** (`json.Decoder.Decode` — returns after one object, no
   dependence on stdin EOF) parsed once into a generic object, so the chat id is
   read from the CLI's `--chat-field` (`session_id` for most, `sessionId` for
   Copilot, `conversationId` for agy). Every failure mode
   (absent/malformed/oversized/no stdin) is silent: no session stamp, and the
   `@rk_pane_agent_state` write still proceeds.
2. **Stamp on every fire that yields a chat id** — on each `active`/
   `waiting`/`idle` fire the binary writes `@rk_pane_agent_state` **and** (if the
   stdin carried a valid chat id) `@rk_pane_agent_session = <agent>:<chat-id>`,
   dual-written with the retired previous name `@rk_pane_chat` for the deprecation
   window (`@rk_chat` is no longer written). Every-
   fire (not `SessionStart`-only) is required because **session ids rotate on
   `/clear` and `/compact`**, so a one-time stamp goes stale; it also stamps
   already-running agents on `brew upgrade rk` with zero settings churn.
3. **Stamp mode (token `stamp`, moment `session_start`)** — writes
   `@rk_pane_agent_session` on every fire that yields a chat id, and — when the
   parsed payload's `source` is not one of the CLI's mid-turn sources, and the
   mid-turn facts are known — additionally writes `@rk_pane_agent_state
   idle:<epoch>[:<pid>]` under the Writer Rules above (comm-validated pid walk,
   pid omitted when the walk fails). An unparseable payload withholds both the
   idle write (fail-safe) and the session stamp.
4. **Validated before write** — the chat id is checked (non-empty, no
   whitespace/control chars) with the same rule the reader applies to a ref, so a
   value the reader would reject is never written.

### Reader Rules

1. **Absent → no agent session** — render nothing (no agent, or an agent whose
   harness has no session stamp yet).
2. **Malformed → wholly unknown** — a value missing the colon, with an empty or
   invalid provider, or with an empty/whitespace/control ref parses to `("","")`;
   it is never partially trusted. A **well-formed but unknown** provider
   (e.g. `codex:…`) is **not** rejected — presence-gating is provider-agnostic.
   `PaneInfo` carries the pre-split `AgentProvider` /
   `AgentSessionRef` (parsed once in Go via `parseAgentSessionRef`), so no consumer
   re-splits the raw value.
3. **Reconciliation** — a dead agent must not leave a live-looking session ref. The
   reader reconciles `@rk_pane_agent_session` in `parsePanes`, colocated with the agent-state
   reconciler, using the **same pane's `@rk_pane_agent_state`** for liveness (the session option
   carries no pid of its own):
   - agent-state carried a pid (3-segment): the session identity requires a live owner PID and the runtime checks above
     (the existing `agentProcessAlive` check) — a dead pid zeroes **both** the
     agent-state **and** the agent-session fields.
   - otherwise (no agent-state yet, or a legacy 2-segment value): the
     shell-command fallback — a plain-shell/htop pane never surfaces a session identity.
   Accepted false negative (mirrors the agent-state legacy fallback): a *wrapped*
   launch that `SessionStart` stamped but which has no pid-bearing agent-state yet
   suppresses the identity until the first state write lands a pid — it self-heals at the
   first prompt.
4. **No disk validation** — the reconciler does **not** resolve the referenced
   chat. A live agent's conversation exists by construction; the
   transcript-reading consumers (operator actuation, fork, closed-resume,
   auto-name) surface an unresolvable chat naturally through gig's chat
   locator (`internal/gigfacts`), which the derive tick reads through its
   in-memory cache — never a gig run on the tick.
5. **Rides the existing read** — `#{@rk_pane_agent_session}` and `#{@rk_pane_chat}` ride the
   `list-panes` `paneFormat` (dual-read window, new field wins; the closed-out
   `@rk_chat` generation is no longer carried); they cost **zero extra subprocess**. The window
   rollup (active pane's session if set, else the first pane carrying one) plus the
   per-pane truth both ride the existing `GET /api/sessions` and SSE
   `event: sessions` payloads (no new endpoint, no new event type).

### Lifecycle

Pane options die with the pane — **no GC, no state file**. An option lives on
exactly one pane of exactly one tmux server; killing the pane (or the server)
removes it. Reader-side reconciliation is the only clearing path — there is
deliberately **no** writer-side clear and **no `SessionEnd` registration**:
reader reconciliation is mandatory anyway (crash/kill paths), so a `SessionEnd`
clear would add a settings entry without removing any reader logic.

### Migration

Two independent migration seams, mirroring the `@rk_pane_agent_state` split:

- **Every-fire stamping** is **binary-only** — it ships in `xk agent hook` and
  reaches already-running agents on `brew upgrade rk` with **no settings churn and
  no session restarts** (the `260707-qfps` indirection dividend; the installed
  wrappers already pipe stdin through to the binary).
- **SessionStart's row** belongs to the installed line, so a running session
  keeps its old entries until it restarts (harnesses snapshot hook config at
  session start). Until then, running agents still get
  `@rk_pane_agent_session` from the every-fire stamping on their existing
  `active`/`waiting`/`idle` hooks — the start row only advances *when* the first
  stamp lands (within seconds of start, before any prompt).
