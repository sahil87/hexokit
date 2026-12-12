# HexoKit skill: mux

Depth for one job: **driving panes from the substrate** — creating scratch tmux servers, delivering a message into another agent's tmux pane, waiting for its response, inspecting what a pane is showing, checking what runs in it, and removing it — from inside a tmux pane HexoKit manages. This is a static topic page (`xk skill mux`); the [core bundle](../skill.md) covers when to reach for HexoKit at all. Everything here is byte-identical on every invocation.

For own-pane workflows, gate with `command -v xk >/dev/null 2>&1 && [ -n "$TMUX_PANE" ] || exit 0`. Fleet inventory works outside a pane and needs only `xk`.

## `xk mux new` — create a scratch tmux server

```sh
xk mux new scratch1                    # detached server on socket scratch1
xk mux new scratch2 --ephemeral        # … and mark it @rk_srv_ephemeral 1
```

Creates a detached tmux server listening on socket `<name>` with one session named `<name>`, through HexoKit's server-birth path (sanitized environment, home-anchored CWD). This is the sanctioned way to create a scratch server — never improvise with raw `tmux -L <name> new-session`. `--ephemeral` marks the new server `@rk_srv_ephemeral 1` before the command returns: the server opts out of layout-snapshot coverage and into the `xk mux reap --ephemeral` bulk-cleanup sweep (the create/reap convention — scratch servers are created with `xk mux new <name> --ephemeral` and bulk-cleaned with `xk mux reap --ephemeral`). If the mark fails, the just-created server is killed — a `--ephemeral` invocation never leaves an unmarked server behind.

**Collision**: a live server already answering on `<name>` refuses (exit 1, nothing touched); a dead or stale socket proceeds. stdout carries exactly one report line: `created <name>`. Exit codes: 0 success, 1 operational (collision, tmux failure, mark failure), 2 usage. `--json` prints the receipt `{"report":"created","server","ephemeral"}` inside the standard envelope instead. The per-server layout-snapshot store behind the recovery flow is inspectable with `xk mux snapshot list [<server>] [--json]` — disk-derived, zero tmux probes; under `--json` the rows ride the envelope as `{"ok":true,"result":[{server, taken_at, died_at, audited_kill, sessions, windows, history_count}]}`, newest-first with `died_at: null` on the live latest and `[]` when the store is empty; the 10-row cap and `--all` are display-only, and `-L` is rejected (usage, exit 2) — the positional filter is the only server input.

## `xk mux send` — deliver a message to an agent

```sh
xk mux send %5 "summarize the diff and report back"   # pane target, literal message
xk mux send %5 - < prompt.md                          # multi-line payload via stdin
xk mux send @3 "hi"                                   # window target → its agent pane
xk mux send =work:editor "hi"                         # exact session:window
xk mux send %5 "yes, go ahead" --answer               # answer a WAITING agent's question
xk mux send %5 --key Enter                            # raw tmux key names (no paste/probe)
```

**Targets**: `%N` (pane), `@N` (window — resolves to the pane carrying `@rk_pane_agent_state`, falling back to the active pane), `=session:window` (exact). Bare `session:window` names are rejected (tmux resolves bare names against windows first — a window named like a session would hijack the target). `-L <server>` targets another tmux server (default: your own, from `$TMUX`).

**The gate** (reads the target's `@rk_pane_agent_state`):

| state | plain | `--answer` |
|-------|-------|------------|
| unknown (no/unparseable state) | warn + send — the warning names a non-shell foreground (… foreground process `htop` running; sending ungated) | warn + send (same naming) |
| `idle` | send | send |
| `waiting` | refuse | send — this send IS the answer |
| `active` | refuse | refuse — never interrupt a working agent |

`--force` skips the gate (existence still checked). Refusals name the state on stderr, exit 1. Every delivery — text paste and `--key` sends alike, including `--force` — first clears an active pane mode (probes `#{pane_in_mode}`, one `send-keys -X cancel`; a scrolled pane's copy-mode would otherwise eat the bytes — no manual `copy-mode -q` needed); a guard failure aborts before anything is delivered (exit 1).

**Delivery** checks the composer for an unsent draft before pasting, including with `--force`. An occupied composer refuses with `draft_present`. Submit or clear the draft in the pane before resending. Text mode uses bracketed paste and sends Enter only after the paste echoes and the recognized input still matches it. After Enter, a cleared composer or a transition to active confirms delivery. A stable frame that still holds the paste permits one bounded recovery. If confirmation is unavailable, inspect the pane before resending to avoid a duplicate. `--no-enter` stages a verified paste. `--raw` pastes into a shell or other pane without a composer check, probe or appended Enter. The state gate still applies. In a Claude select menu, use `--key Enter` to pick the highlighted option or `--key Down`/`--key Up` to move.

**stdout is one report line**. `delivered %N` confirms submission, `unverified %N` means confirmation was unavailable (exit 1), `staged %N` is `--no-enter`, `pasted %N` is `--raw`, and `sent %N` is `--key`. With `--await`, stdout carries the await report word. With `--json`, success is `{"ok":true,"result":{"report","target","server","enter","await"?}}` and failure is `{"ok":false,"error":{"code","message","hint"?,"reason"?}}`. Only `delivered` sets `enter:true`. Injection reasons include `draft_present`, `composer_unrecognized`, `composer_changed`, `probe_failure`, `staged_send_failure` and `submit_unverified`. Exit codes are 0 for success, 1 for operational failure, and 2 for usage.

## `xk mux await` — wait for an agent's state

```sh
xk mux await %5                          # block until the pane's agent is idle
xk mux await %5 --until idle,waiting     # wake on finish OR a question back
xk mux await %5 --file /tmp/result.json  # OR-compose a file-appearance signal
xk mux await %5 --ready                  # wait for BOOT: `ready %5 (state)`, `ready %5 (echo)`, `settled %5`, `parked %5`, or `narrow %5 (54x14)`
xk mux await %5 --timeout 120            # give up waiting after 120s
xk mux await %5 --notify                 # Web Push yourself/the human on wake
```

**stdout is one report word**: the reached `--until` state (default `idle`), `file`, `running` (timeout expired — exit 0; the timeout bounds YOU, never the pane), or `gone` (the pane died — exit 1). With `--json`, stdout instead carries exactly one envelope document: `{"ok":true,"result":{"report","target"?,"elapsed_ms","detail"?,"hint"?}}` — the same word inside `result`, `target` omitted for the bare words `file`/`running`, `detail` only for `ready` (`state`/`echo`) and `narrow` (`WxH`), `hint:"call again"` on `running`; `gone` is `{"ok":false,"error":{"code":"operational","reason":"gone",…}}`, still exit 1. The first check runs before any sleep, so an already-fired signal returns immediately. An uninstrumented pane (no `@rk_pane_agent_state`) with no `--file` errors immediately — there is nothing to wait on.

`--after-active` requires observing `active` before the requested state counts. `--ready` classifies boot readiness. Hook state reports `ready %N (state)`. A settled, recognized empty composer can receive a sentinel. Its exact echo and verified cleanup with one Ctrl-U report `ready %N (echo)`. If a capture fails or cleanup is uncertain, inspect the pane for staged input. A stable screen without an identified composer reports `settled %N` without typing. Claude Code's `Not logged in · Run /login` notice reports `parked %N` with the notice on stderr. Below the 80×20 probe floor, the report is `narrow %N (WxH)` with the resize remedy on stderr. Check the report before delivering. After `ready %N (echo)` on a hookless agent, use `xk mux send --force %N '<prompt>'`. Inspect a `settled` pane with `xk mux capture` before acting. The timeout reports `running`. `--ready` is mutually exclusive with `--until`, `--file`, `--after-active`, and `--any`.

### Any-of fleet wait (`--any`)

```sh
xk mux await --any %1 %5 %9 --until waiting,idle --timeout 600
xk mux await --any %1 @3 =work:editor --until idle   # full target grammar per pane
xk mux await --any %1 %5 --file /tmp/result.json     # OR-composed, unchanged
```

With `--any` the observer watches one-or-more panes on the one resolved server and wakes on the FIRST to fire — block until any of several agents needs attention instead of polling each in turn. All flags compose unchanged. stdout stays ONE line with the report word first: `waiting %5`/`idle %2`/`active %9` (exit 0), bare `file` or `running` (exit 0), `gone %5` (exit 1). Two targets resolving to the same pane are a usage error (exit 2). Without `--any` exactly one target is required and the report stays the bare single word.

**Fleet-wake protocol** — what `--any` guarantees and what the caller (e.g. a monitoring agent) must do:
1. **Arm only against not-currently-waiting panes** (caller). HexoKit does NOT filter already-waiting targets — an already-fired `--until` state returns immediately by design, so excluding them is the caller's job; a level-triggered re-arm against a still-waiting pane would busy-loop.
2. **The arm-gap is closed** (HexoKit guarantee). The first sweep runs before any sleep, so a state that changed between your last read and the arm fires immediately.
3. **Re-arm after resume/`/clear`** (caller). Awaits are foreground children of the caller; a resumed session loses them and must re-arm.
4. **Kill + re-arm on target-set changes** (caller). The `gone %N` wake plus duplicate-target rejection make stale sets self-announcing.
5. **Debounce re-arms against waiting↔active flap** (caller). One invocation wakes once; wait a minimum interval before re-arming.

## Ask-and-wait in one call

```sh
xk mux send %5 "review this plan" --await                  # deliver, then block for idle|waiting
xk mux send %5 "review this plan" --await=idle --timeout 600
```

After the probe-gated Enter, the verb first watches for the peer to flip to `active` (bounded ~10s grace — closing the stale-state race), then awaits the state set (default `idle,waiting`). The final stdout line is the await report word. Each CLI call is a tool-use round trip — prefer this composed form over a separate `send` + `await`.

## `xk mux capture` — read a pane's screen

```sh
xk mux capture %5                 # last 50 lines, header + content
xk mux capture @3 --lines 200     # window target → its agent pane
xk mux capture %5 --raw           # captured text only, byte-identical
xk mux capture %5 --json          # JSON with metadata
```

Captures the last N lines of scrollback (`-l/--lines`, default 50) as **plain text — no ANSI escapes**; content is never trimmed. The default output is a header block:

```
--- pane %5 ---
cwd: /home/x/code/repo | agent: idle (5m)
---
<content>
```

The context line carries only substrate facts — the pane's cwd and its **reconciled** `@rk_pane_agent_state` (a stale or dead-pid value reads as absent) with a duration for every known state, `active` included (an aged `active` is how a lost idle write shows up); empty parts are omitted, and the line disappears when nothing resolved. `--json` emits `{"ok":true,"result":{"pane", "lines", "content", "cwd", "agent_state", "agent_state_duration"}}` (`agent_*` are `null` when uninstrumented). `--json` and `--raw` are mutually exclusive. A missing pane or tmux failure is exit 1 with tmux's diagnostic; bad targets/flags are exit 2. **`--classify`** (`xk mux capture %5 --lines 20 --classify --json`) answers "is this pane sitting on a prompt?" from the screen text alone — the fallback for a **hook-less pane**, whose `@rk_pane_agent_state` never flips to `waiting` when the agent asks something. It scans exactly the captured window (pass `--lines 20` for a tight tail), bottom-most line first, for `select_menu` (a live arrow-key menu — footer hint near the bottom, nothing composer-like below it, a `❯ N.` cursor row above — checked right after the guards and answered with keys) and then the seven mechanical text classes — `question_mark` (last line ends in `?`), `yes_no` (`[y/N]`, `(yes/no)`), `action_word` (`Allow?`/`Approve?`/`Confirm?`/`Proceed?`), `imperative_question` (`Do you want to…`/`Should I…`/`Would you like…`), `colon_prompt` (line ends in `:`), `enumerated_options` (`1) … 2) …`), `press_key` (`Press any key`/`hit enter`) — after two guards: a blank screen and a bare `>` turn-boundary prompt in the last two lines both mean "no question". The human output gains one `question:` header line — `question: yes_no — Proceed? [Y/n]` or `question: none (turn_boundary|blank_capture|no_indicator)`; `--json` gains a fixed-shape `"questions": {"indicator", "snippet", "reason"}` object inside `result` (plus `"input": "keys"` and `"highlighted": N` for a `select_menu`) (`snippet` is `""` and `reason` non-null exactly when `indicator` is `none`; the key is absent without the flag), followed by `"composer"`: `{"text", "ghost"}` read from an attribute-preserving capture of the harness's input line, or `null` when no composer line was found — `ghost: true` marks a suggestion or placeholder drawn by the harness. `xk mux send` refuses a recognized draft. Inspect the capture when `composer` is `null`. Any pane classifies regardless of agent state — candidate selection is the caller's policy — and **HexoKit never answers what it finds**: a match is detection input, exit 0 either way. To respond, re-capture first (the screen may have moved), then use the write channel: `xk mux send %5 'y' --answer` for text, `xk mux send %5 --key Enter` / `--key Down` for keys. `--classify` and `--raw` are mutually exclusive (exit 2) — raw output is byte-identical to tmux by contract and carries no annotation.

## `xk mux kill` — remove a pane, gated

```sh
xk mux kill %12
xk mux kill %12 --force        # skip both gates (agent-state + protected server)
xk mux kill @3                 # window target → its agent pane
```

**Two gates**, both skipped by `--force` (target existence still validated). **Agent-state** (reads the target's reconciled `@rk_pane_agent_state`): `active` and `waiting` **refuse** — the refusal names the state on stderr, exits 1, and touches nothing (never kill a working agent, never drop a pane holding a pending human question); `idle` and uninstrumented panes are killed. **Protected server**: a pane on a protected server (`rk-daemon` by derivation, or any server marked `@rk_srv_protected 1`) is refused the same way — the refusal names the protected server on stderr. Success prints exactly one stdout line: `killed %N` (`--json` prints the receipt `{"report":"killed","target":"%N"}`). A missing pane or tmux failure is exit 1. `--force` is CLI-only — it is not exposed over the MCP `kill` tool.

## `xk mux process` — what runs in a pane

```sh
xk mux process %5
xk mux process %5 --json
```

Discovers the pane's process tree (the shell's `#{pane_pid}` and its descendants) and prints it as indented `PID comm [class]` lines under a `Pane %5 (PID 1234)` header, with a trailing `Agent process detected.` when an agent is present. Classification: `agent` when the comm basename — or the basename of either of the first two command-line tokens (the bounded fallback that catches node-hosted CLIs such as `gemini`; a third token never counts, so prompt text in argv is not evidence) — names an agent: the process names gig's CLI definitions publish (`process.binary` and each `process.comm`, e.g. `claude`/`claude-code`, `agy`/`antigravity`, `kimi`/`kimi-code`) — `process.host` interpreters such as `node` are never agent evidence; `node`; `git` (`git`, `gh`); else `other` (tag omitted). **Agent-state cross-check**: when the pane's `@rk_pane_agent_state` carries a live pid, that tree node is `agent` regardless of comm (e.g. an agent behind a wrapper) — instrumentation beats heuristics. `--json` emits `{"ok":true,"result":{"pane", "pane_pid", "processes": [{pid, ppid, comm, cmdline, classification, children}], "has_agent"}}`.

## `xk mux inventory` / `panes` / `sessions` — live enumeration

```sh
xk mux inventory --json      # all live servers; -L scopes one, --agents-only filters, --limit caps returned panes
xk mux panes                 # one row per pane (aligned table; --json wraps the array: {"ok":true,"result":[…]})
xk mux sessions --all        # one row per session; default lists user-facing only, --all adds labeled infrastructure
```

`inventory` (MCP tool `inventory`) returns `{observed_at, partial, servers:[{server, sessions, panes, pane_count, truncated, error}]}` in the standard envelope: live discovery, up to four concurrent reads, 5s per server/30s overall, default limit 500 (1–5000) panes per server after filtering. Check `partial`/`error`/`truncated` before treating rows as complete; server failures preserve healthy rows on exit 0, discovery failures exit 1, usage exits 2. Agent filtering uses evidence and excludes exited shells; unknown state stays null. Pass server + pane/window id on later calls; ids are server-local. No task text or git/PR readiness is inferred. Enumeration queries take no target argument. `panes` lists every pane of every session exactly once; HexoKit's internal sessions (`_rk-pin-*` pin-sessions, `_rk-iso-*` iso sessions, the `_rk-ctl` anchor) are excluded, so a pinned or isolated window appears via its home session only. Rows carry **substrate facts only**: `session`, `session_id`, `window_index`, `window_id`, `window_name`, `window_active`, `pane`, `pane_index`, `pane_active`, `command`, `cwd`, `agent_state`, `agent_state_duration`, `has_agent` — in that order, plus an optional trailing `context_usage` object on `--json` when the pane has a reconciled `@rk_pane_context_usage` measurement — and no change/stage fields (choreography enrichment is fab's layer). `agent_state`/`agent_state_duration` are `null` for uninstrumented panes; the duration is populated for every known state, `active` included — an `active` that keeps ageing with no stage or PR delta is the lost-write signal (the SPA renders it only for the two rest states). **`has_agent` is liveness, not instrumentation** — `agent_state` can hold a value after its agent exits (a legacy two-segment value has no pid to reconcile), so "is an agent process still in this pane?" is answered by `has_agent`, from the same pane-pid process-tree walk as `xk mux process` (comm/cmdline classification plus the agent-state pid cross-check). It is tri-state and lazy: when the foreground `command` is a shell (`sh` `bash` `zsh` `fish` `dash` `ksh` `tcsh` `csh` `nu`) the walk runs and yields `true` (an agent node in the tree) or `false`; a shell row whose walk failed (no pane pid, unreadable tree) is `null`; any other foreground (`node`, `claude`, `htop`, …) is skipped and `null` — not evaluated, not "no agent". Only a shell foreground leaves the question open (an agent TUI owning the tty is not a candidate for "exited"; a shell may be a wrapper over a live agent or what an exited agent left behind), so the walk cost is bounded to those rows. The consumer's exited predicate is `command is a shell && has_agent == false`; a `null` on a shell row is missing evidence and the consumer decides how to fail. The walk never fails the enumeration and writes nothing to stderr; `has_agent` is `--json`-only — the table's columns are unchanged. This row schema is the primary declaration of the pane identity-key contract fab's `fab pane map` re-emits (`pane` + `server` context and `window_id` are the identity keys; `session`/`window_index` are display columns).
`sessions` rows carry `name`, `role`, `attached`, `windows`, `path`, `grouped`. The role derives from the session **name** at request time — `user` for ordinary sessions; `pin` (`_rk-pin-*`), `iso` (`_rk-iso-*`), `control` (`_rk-ctl`), `operator` (`_rk-operator`), `conductor` (`_rk-conductor`), or `reserved` (any other `_rk-*` name — the prefix is HexoKit's reserved namespace, so filtering on `role != "user"` stays correct when new infrastructure kinds appear). By default only `user` sessions list — the candidate set a caller picking a spawn target wants; `--all` shows everything labeled. Session-group copies fold onto their leader (one row, `grouped: true`), and `attached` counts real sized viewers credited to the leader — the dashboard's own control-mode attaches never inflate it. Both consume `-L <server>` (default: yours, from `$TMUX`); an alive server with nothing to list exits 0 (`"result": []` under `--json`); no server on the socket is exit 1 with tmux's diagnostic; a stray argument is exit 2.

### Run on another machine with `--host`

Discover servers with `xk mux inventory --json --host build-1`, then list panes with `xk mux panes -L work --json --host build-1`. JSON verbs require `--json`. Pass `-L <server>` for server-scoped verbs and give pane-scoped verbs an explicit target. The remote has no calling pane to infer.

## Gotchas

- All five pane-scoped verbs share the same target grammar — `%N`, `@N`, `=session:window` (bare `session:window` rejected) — and the same `-L <server>` flag (default: your own server, from `$TMUX`).
- Scratch-server convention: create with `xk mux new <name> --ephemeral`, bulk-clean with `xk mux reap --ephemeral`; never bare `tmux kill-server` — a bare `tmux kill-server` (no `-L`/`-S`) is refused machine-wide by the HexoKit tmux guard shim — use `tmux -L <name> kill-server` for scratch servers (`xk mux guard` is the verb the shim execs). Protected servers (`rk-daemon` always; any server marked `@rk_srv_protected 1`) are skipped by `xk mux reap` unconditionally — even under `--ephemeral` or a prefix match (protected beats ephemeral) — and refuse `xk mux kill` without `--force`.
- `--answer` and `--force` are mutually exclusive. `--await` requires submission and cannot combine with `--no-enter` or `--raw`. `--key` and `--raw` are separate delivery modes; `--key` sends key names raw (no paste, no probe — keys have no echo to verify). Invalid pairs exit 2.
- `send --await` on an UNINSTRUMENTED pane (no `@rk_pane_agent_state`): the message still delivers and `delivered %N` prints; the wait then applies its own rule — if the pane still has no state, the command errors "nothing observable to wait on" (exit 1). The delivery is never rolled back or hidden by a failed wait.
- `await --notify` fires on EVERY report — including `running` (timeout) and `gone` (pane died), not just a reached state. That is deliberate: you asked to be woken when the wait ends, however it ends.
- `await --any`: `gone %N` names the dead pane and exits 1 (armed panes get immediate death detection; re-arm minus the dead pane); a fired signal in the same sweep beats a death; an uninstrumented member fails the whole arm on the first sweep, exit 1; all targets share one `-L` server, and two targets resolving to the same pane are exit 2.
- Local mux verbs talk directly to tmux and work while `xk serve` is down. Remote calls through `--host` need the remote daemon.
- Local waits default to 300 seconds and accept `--timeout 0` for an indefinite wait. Over `--host`, `await` defaults to 40 seconds and accepts 1–40 seconds.
