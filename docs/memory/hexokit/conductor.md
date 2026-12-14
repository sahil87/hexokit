---
type: memory
description: "Machine-wide Conductor on the rk-daemon tmux server. Covers the launcher (role-based lookup, daemon precondition, socket-directory locking, verified window creation and cleanup, agent selection and kickoff, receipts, restarts), the Conductors board, and the `rk skill conductor` instructions (one workspace per plan, plan-done subscription, note, notify, retire)."
---
# Conductor

**Domain**: run-kit

## Overview

The Conductor places and manages work across workspaces on one machine. `rk conductor` locates or starts its agent in tmux. The launcher creates a detached window named `conductor` in `_rk-conductor` on the `rk-daemon` server. The stored window option `@rk_win_role=conductor` identifies the Conductor. See [session roles and visibility](/hexokit/tmux-sessions.md#hidden-agent-sessions).

## Requirements

### Requirement: Daemon gate and singleton lookup

The command MUST first call `daemon.ProbeRunningSession`, a bounded `tmux -N` session listing on `rk-daemon` that prefers the exact `rk-daemon` session name and accepts the legacy `rk` name. Tmux's missing-server and missing-session diagnostics mean absence. Other probe errors, including failure to execute tmux, retain their diagnostic. An absent daemon session produces a message naming `rk daemon start`.

The command creates `<state home>/conductor` with mode `0700` when missing. It MUST hold an exclusive `flock` on `tmux.SocketDir()` from before lookup through creation, verification, and any cleanup. The directory is `tmux-<uid>` under `TMUX_TMPDIR`, defaulting to `/tmp` when unset. Lock acquisition is bounded by the setup context. `FindConductorWindow` returns the first role carrier in tmux listing order and its lowest-index pane. Lookup uses the role across the home server, so a surviving shell or a renamed or moved role carrier still resolves. A hit reports `created: false`, leaves the pane untouched, and leaves the client's current tmux target in place.

#### Scenario: Concurrent invocations

- **GIVEN** the daemon is running, no window carries the role, and two callers use different state homes with the same tmux socket
- **WHEN** both invoke `rk conductor --json`
- **THEN** both receipts identify the same window, one with `created: true` and one with `created: false`

### Requirement: Verify detached window creation

`tmux.LaunchConductorWindow` MUST use `-N` for each tmux call. The creation batch starts with an exact `has-session` check for the probed daemon session. It creates `_rk-conductor` with the Conductor as its first window or adds the window at the lowest free index in the existing session. The creation and role stamp run in the same invocation. Pane exit follows normal tmux behavior, with `remain-on-exit` left to the existing settings.

The birth receipt carries the server PID, session, window ID, and pane ID. A single read targeted at the receipt's window ID in `_rk-conductor` MUST confirm the ID, server PID, session membership, and `conductor` role. A linked or grouped window still verifies while it belongs to `_rk-conductor`. The verification read defines the boundary of the launch contract.

After a failed creation or verification, cleanup uses a fresh bounded context and deduplicates windows by ID. With a receipt, cleanup can kill its window if the ID was absent from the pre-launch listing and remove misplaced role stamps on other windows. Without a receipt, it can kill role carriers absent from the pre-launch listing and unset the role on pre-existing windows that carry it. Every mutation checks the server PID inside the tmux request through `if-shell -F`, using the receipt PID when available and the pre-launch PID otherwise.

### Requirement: Agent resolution and kickoff

On a miss, preset resolution uses the `_rk-conductor` group on `rk-daemon`, then the server preset, then the gig default. The bounded agent lookup uses an empty repository root and resolves gig's `orchestrator` role. An unregistered role falls back to `session`, and gig lookup failure uses the default launcher. The window runs `riff.SkillPaneCommand(agent.Launcher, "")` in the Conductor working directory, with an interactive shell fallback.

After releasing the lock and issuing a `created: true` receipt, the launcher sends the following text using the shared agent kickoff delivery. It waits through interactive gates up to the server-mode readiness deadline and stops if the pane disappears.

```text
Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop.
```

Delivery failure leaves the launch successful and prints the pasteable prompt and `kickoff: undelivered reason=<reason> prompt=%q dir=%q` on stderr. Reasons are `parked`, `narrow`, `gone`, `timeout`, and `send-error`. The launcher is CLI-only. The kickoff calls `rk skill conductor`, which prints the Conductor's instructions (§ The Conductor's instructions).

### Requirement: Receipt and exit codes

`rk conductor [--json]` takes zero positional arguments. Its default output reports whether it started or found the Conductor and includes the window, pane, and server. The second line prints `Open it: <url>` using `resolveCanonicalOrigin(ctx)` (canonical HTTPS `<canonicalUrl>/<server>/<N>` when ready, else `<resolveOrigin>/<server>/<N>`). `--json` emits one shared-envelope document with `server`, `window`, `pane`, `created`, and `url` in the result, for example `{"ok":true,"result":{"server":"rk-daemon","window":"@5","pane":"%7","created":false,"url":"http://127.0.0.1:6123/rk-daemon/5"}}`. Command errors reported by `RunE` use the shared JSON error envelope in JSON mode. (261214-845a)

| Exit | Meaning |
|------|---------|
| `0` | Existing or created window, including an undelivered kickoff |
| `1` | Daemon session absent or local setup failure |
| `2` | Usage error |
| `3` | Tmux probe, lookup, creation, or verification failure |

### Requirement: Session lifetime and addressing

`rk daemon stop` and a plain `rk daemon restart` leave the Conductor's sibling session alive. `rk daemon restart --full` kills the shared server and its windows. After a full restart or reboot, a caller can recreate the Conductor with `rk conductor` once the daemon is available. See [daemon lifecycle](/hexokit/daemon-lifecycle.md).

`rk mux sessions --all` reports the session role `conductor`. `rk cron add ... --role conductor -L rk-daemon` can target its window. The dashboard’s Conductors board at `/board/conductors` includes the window by its `conductor` role, including while `_rk-conductor` is hidden from the sidebar. The receipt URL opens the window directly. See [built-in boards](/hexokit/ui/boards.md#built-in-boards).

### Requirement: The Conductor's instructions

`rk skill conductor` prints a static topic page (canonical `docs/site/skill/conductor.md`, within the 150-line topic budget) that the Conductor agent follows. It MUST state:

- **Role and limits.** The Conductor places and manages executions (one plan, its own operator, its own workspace). It never executes plan steps, spawns workers, merges, or edits repositories. Events and messages wake it; it never polls, sleeps while waiting, or creates a repeating cron entry. Changes inside an execution go to the user and that workspace's operator. It never types into an operator's or worker's pane and never uses the `user-message` request; `rk operator request conductor-plan` is its only lane into an operator.
- **Confirmation tiers.** Read-only derivation needs no confirmation; creating a workspace, starting its operator, handing over a plan, subscribing and setting a timer are announced; killing a workspace or removing someone else's cron entry needs the user's confirmation.
- **On waking** (kickoff, user message, a delivery ending `[rk event] plan-done`, or a timer): derive live state first (`rk mux inventory --json`, `rk operator autopilot status -L <ws> --json`, `rk cron list -L <ws> --json`), then `rk context load conductor` (exit 1 means a first start), reconcile with live state winning, act, and save the note.
- **Start an execution**, on the user's instruction naming the plan. `<slug>` (the plan file's name without date prefix and extension) is both the workspace name and the autopilot group. Order: `rk mux new <slug>`; `rk operator autopilot status -L <slug> --json` (group already listed means an old queue: stop and ask, because queue state is kept per server name and outlives `kill-server`); `rk operator -L <slug> --dir <repo> --json` with the repo defaulting to the plan file's git root; the subscription `rk cron add "<wake text>" -L <slug> --once --wake-on plan-done --group <slug> --role conductor --target-server rk-daemon --if-absent respawn --respawn rk --respawn conductor --fresh-after 1h`; then `rk operator request conductor-plan -L <slug> --text <plan> [--mode <mode>]`, with `--mode` only when the user named one. A failed hand-over removes the subscription. A live-name clash is asked, not suffixed. An operator kickoff reported `kickoff: undelivered` is told to the user.
- **Reuse** of a workspace only when the user names it, recorded `created: no` and never retired.
- **Plan done**: confirm through autopilot status, show the PRs (ready for review, not merged), tell the user once, mark the execution done, start the next lined-up plan, offer retirement.
- **Timers**: one-shot `--in`/`--at` entries on `rk-daemon` with the same respawn and `--fresh-after 1h`, only when the user asks for a time.
- **The note**: the whole note is saved with `rk context save --name conductor` at the end of every turn that changed anything, in a fixed shape (Executions table with workspace, operator canonical tab URL from `xk operator --json`, plan, group, repo, mode, created, subscription, state and start time; Lined up; Waiting on the user; Told the user; Standing instructions). Handoffs, status answers, and attention notifications cite the execution's operator canonical tab URL. (261214-a5fo)
- **Tell the user**: `rk notify "<line>" --title Conductor` once per fact, deduplicated through the note's Told-the-user list.
- **Retire**: only a `created: yes` workspace, after the user confirms, with no `active` or `waiting` agent, by `tmux -L <workspace> kill-server`.

`TestSkillTopicCommandsResolve` resolves every `rk` command and flag in the page's fenced blocks against the live command tree, `TestConductorTopicRules` pins the subscription flags, the hand-over, note and notify commands, the old-queue and subscribe-first rules, and the absence of repeating schedules and `rk mux send`, and `TestSkillCanonicalTabURLCoverage` pins the Executions `Operator` URL column and canonical tab URL guidance. (261214-a5fo)

#### Scenario: A plan finishes

- **GIVEN** the Conductor started an execution for `26-12-07-demo-plan.md` and subscribed on workspace `demo-plan`
- **WHEN** autopilot publishes `plan-done` for group `demo-plan`
- **THEN** the daemon's cron tick delivers the wake text with `[rk event] plan-done server=demo-plan group=demo-plan …` to the Conductor's pane on `rk-daemon` with no polling, and the one-shot is consumed

## Known Limitation

If the tmux server is replaced between the pre-launch listing and window creation, and the creation client times out before it receives a birth receipt, cleanup uses the pre-launch server PID. It skips the replacement server, where a newly stamped Conductor window can remain.

## Design Decisions

### One workspace per plan, named after the plan's slug

**Decision**: The Conductor creates a new workspace for each plan, named with the plan file's slug, which is also the autopilot group. It reuses a workspace only when the user names one, and never retires a reused workspace.
**Why**: Each execution gets one operator, one autopilot state and one plan-done subscription, and the user, operator and subscription share one name. The operator queues a Conductor's plan under that slug.
**Rejected**: Reusing workspaces by default, which makes retiring one execution touch another; suffixing a clashing name automatically, when the clash may be the same plan started by hand.
*Introduced by*: 261207-0zkl-conductor-skill-topic

### Subscribe before handing over the plan

**Decision**: The plan-done subscription is created before `rk operator request conductor-plan` and removed if the hand-over fails.
**Why**: A subscription sees only events recorded at or after its creation.
**Rejected**: Handing over first, which leaves a gap the event could fall into.
*Introduced by*: 261207-0zkl-conductor-skill-topic

### Working directory in the state home

**Decision**: The agent starts in `<state home>/conductor`.
**Why**: The stable working directory lets Claude Code retain its trust decision across launches.
**Rejected**: The user's home directory, where Claude Code asks for trust on every start.
*Introduced by*: 261206-vobr-rk-conductor-launcher

### Lock the tmux socket directory

**Decision**: All callers lock the directory that holds the home server's socket.
**Why**: Callers sharing a tmux server resolve the same socket directory, including callers with different `XDG_STATE_HOME` values.
**Rejected**: A lock in the state home, which would allow callers with different state homes to launch concurrently.
*Introduced by*: 261206-vobr-rk-conductor-launcher

### Create the session with a role-stamped window

**Decision**: A missing session starts with the Conductor window. One tmux batch checks the daemon session, creates the window, and stamps the role. Each launch call uses `-N`.
**Why**: A separate create and stamp can leave a window that lookup cannot find. `-N` prevents the launch from starting a server when the daemon disappears.
**Rejected**: A placeholder session window that could survive an interruption and expose the session in the sidebar.
*Introduced by*: 261206-vobr-rk-conductor-launcher
