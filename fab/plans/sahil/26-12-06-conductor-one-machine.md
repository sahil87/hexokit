# Conductor on one machine

> Plan doc, written 2026-12-06 from a `/fab-discuss` session (branch `cosmic-serval`, main at
> b6e83f85). It follows `26-12-05-conductor.md` (the design record) and
> `26-12-05-conductor-groundwork.md`, whose four steps have all merged (G1 #1283 · G2 #1295 ·
> G3 #1292 · G4 #1296). This plan builds a working Conductor on a single machine. Everything between
> machines is left for the plan after it. "This repo" is hexokit; every step is here.

**Where we are.** A Conductor on one machine can already do everything it needs with verbs that
exist: create a workspace (`rk mux new`), start its operator (`rk operator -L`), subscribe to a plan
finishing (`rk cron add --once --wake-on plan-done`), set a timer (`--in`), and keep a note
(`rk context`). `--host` was run against a second machine on 2026-12-06 and works.

**What stops it today.**

1. **A plan-done report cannot reach it.** A cron entry delivers only to an agent on its own tmux
   server (`cron.GatherFacts` resolves every target on the entry's server). The event is raised on
   the workspace where the plan runs; the Conductor lives on another server.
2. **It cannot hand an operator a plan as itself.** The only chat lane into an operator frames the
   sender as the user (`[user → operator]`), and the operator then waits for a human "go" on the
   merge mode.
3. **There is no Conductor**: no launcher, no role, no instructions, no place in the dashboard.

---

## Goal

```
you ──▶ Conductor (rk-daemon server)
            │  rk mux new · rk operator -L · hand over the plan and merge mode
            ▼
        workspace W ── operator ── agents
            │  plan-done (cron entry on W, target on the Conductor's server)
            ▼
        Conductor wakes (fresh if it sat idle), reads its note, tells you or starts the next plan
```

**Done means:** on the throwaway rig, start a Conductor, give it a small plan, and see a workspace
and operator appear, the plan run, and the plan-done report arrive at the Conductor with no polling
and no human relay.

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice |
|---|---|
| Name and line | **Conductor.** The Operator owns plan execution. The Conductor owns execution placement and lifecycle |
| Kind and count | An agent, one per machine |
| Where it runs | The `rk-daemon` tmux server, subject to M2. If M2 fails, a dedicated protected server |
| What wakes it | Events and messages, never a polling loop |
| First events | Plan finished and a timer exist. "Something needs you" comes later |
| Memory | In notes (`rk context`), and it re-derives live state on waking, so its conversation can be discarded |
| Reset | Restart from notes once it has sat idle past a threshold. A 100k-token backstop follows when a context-usage reading exists; it is not in this plan |
| Dashboard | Two pre-made boards, **Conductors** and **Operators**, filled by role. An empty board shows how to start one. A pane takes its workspace's colour when it has one (`server_colors`). The Operators board replaces the operator's full page; the ⌘J drawer stays |
| Unit | An execution: one plan with its operator, in its own workspace |

Leaned towards, to confirm at M6's intake: the Conductor creates a new workspace for each plan.

Everything under a step's **Proposed design** is a proposal: confirm or change it at that step's
intake.

---

## M1 — a cron entry can deliver to another tmux server

**Proposed design.**

- `Target` gains an optional server. `rk cron add … --target-server <name>` names the tmux server
  the target is resolved and delivered on. The entry still lives on the server whose events and
  clock it uses.
- Same machine only. Target facts are gathered on the target server; delivery goes through the same
  injection engine with that server.
- `--if-absent` applies to the target server: `skip`, `notify`, or `respawn` with the entry's argv.
- The log line records the target server. The MCP `cron_add` row gains the input.

**Settle at intake.** The flag name. Whether `{server}` in a respawn argv means the entry's server or
the target's, and whether a second placeholder is needed. What orphan cleanup does with an entry
whose target server is gone.

**Evidence.** CLI transcripts before and after (`just demo <name> --before`, command list under
`app/backend/tests/demo/`).

---

## M2 — trial: an agent on the `rk-daemon` server

A short investigation, not a feature. Sessions on `rk-daemon` hold supervised processes today.

**Check.** Start an agent in a window there and confirm: agent hooks record its state and session;
`rk mux send|await|capture -L rk-daemon` work on it; `@rk_win_role` can be set; it can be pinned to a
board; how the dashboard lists it; and what `rk daemon restart` and `restart --full` do to it.

**Output.** The findings added to this plan under a "M2 result" heading, with one line: `rk-daemon`
is the Conductor's home, or it is not and the home is a dedicated protected server. M3 follows the
result.

### M2 result

Run on 2026-12-06 with the installed `rk` v3.28.4 (main is that tag plus this plan's commit), tmux
3.8 and Claude Code 2.1.332. No code changed.

**How it was run.** Two setups:

- **Live `rk-daemon` server**, for everything except restarts: a session `m2-trial` holding one
  Claude Code agent started with `rk tab new -L rk-daemon --session =m2-trial … -- claude …`. The
  session, its board pin and its cron entries were removed afterwards; the live daemon was never
  stopped or restarted.
- **Isolated scratch setup**, for stop and restart: a second daemon under `env -i` with a private
  `HOME`, XDG directories, `TMUX_TMPDIR` and port (the same isolation `just demo`'s CLI lane uses),
  torn down afterwards. The agent there was a stand-in: a long-running process named `claude` that
  stamps its state through the real `rk agent hook` command. A real agent was not carried across a
  restart.

**Checks.**

| Check | Result |
|---|---|
| Agent hooks record state and session | Yes. The pane carried `@rk_pane_agent_state idle:<epoch>:<pid>` and `@rk_pane_agent_session claude:<uuid>` at boot, and the idle epoch advanced after a turn. `rk mux process` detects the agent process and `rk mux inventory` lists the pane as `idle` |
| `rk mux send -L rk-daemon` | Yes: `delivered`, and `--await=idle` returned `idle` |
| `rk mux await -L rk-daemon` | Yes, for `--until idle`. `rk tab new --ready` reported `ready` on a normal boot; `--ready` fails on the folder-trust dialog (finding 4) |
| `rk mux capture -L rk-daemon` | Yes, by pane and by window id, including `--classify --json` |
| `@rk_win_role` can be set | Only as a raw tmux option today. `conductor` is stored and `rk tab show` prints it, but every typed reader drops it (finding 2) |
| Pinned to a board | Yes. `rk board pin <board> @N -L rk-daemon` links the window into `_rk-pin-N`, and `rk board show` lists it with server `rk-daemon`. `rk mux` still addresses the window by the same ids. Unpinning the last window removes the board |
| How the dashboard lists it | `GET /api/servers` returns `rk-daemon` with `protected: true, managed: true` and no rank. The frontend treats it as an infrastructure server: sorted last, dimmed, not reorderable. `GET /api/sessions?server=rk-daemon` lists the trial session beside `rk-daemon`, `rk-code-server`, `rk-gui` and `rk-jobs`, with the agent's state, provider and session reference. Read from the live API and the frontend source; not viewed in a browser |
| Cron delivery (not on M2's list, added because the Conductor is woken this way) | The daemon's tick covers `rk-daemon`. A one-shot `--in 15s --pane %N` entry was delivered one second late and the agent answered. The same entry with `--role conductor` logged `skipped-absent` (finding 2) |

**Stop and restart, on the isolated setup.**

| Action | Agent in its own session | Agent in the `rk-daemon` session |
|---|---|---|
| `rk daemon restart`, from outside tmux | Survives: same process, same state and session options, role, board pin and cron entry; the tmux server process is unchanged | Killed with the session |
| `rk daemon restart`, from a pane in the agent's session | Survives; the restart completes in 0.3 s | not run |
| `rk daemon stop`, then `rk daemon start` | Survives both. `rk board` fails while the daemon is down | not run |
| `rk daemon restart --full`, from a pane on `rk-daemon` | Refused: "refusing --full from inside the rk-daemon tmux server". Nothing changes | not run |
| `rk daemon restart --full`, from outside tmux | Killed with the server. The session and board pin are gone. The cron entry's file survives with a pane target that no longer exists | not run |

**Findings M3 has to account for.**

1. **The agent needs its own session, named explicitly.** `rk tab new -L rk-daemon` with no
   `--session` lands in the `rk-daemon` session beside `serve` (`session_rung: "server"`). A window
   there dies on every plain restart, and it makes that restart wait out the 12 s stop grace period
   and fall back to `kill-session` (12.1 s against 0.3 s).
2. **The role needs the typed constant before anything can use it.** The window-options API rejects
   `conductor` ("Role must be one of: operator"). A raw `conductor` value reads as no role in the
   sessions API and in cron's role lookup, so `--role conductor` cannot resolve until M3 adds the
   constant.
3. **A `_rk-`-prefixed session name does not hide the session by itself.** `rk mux sessions --all`
   labels it `reserved`, but `GET /api/sessions` still returns it as an ordinary session, and
   `rk mux panes` and `rk mux inventory` list its panes. The operator's
   session is hidden by a rule specific to `_rk-operator`; the Conductor's session needs its own.
4. **The user's home as working directory stops Claude Code at a trust dialog on every start.** The
   dialog says "This is your home folder, so Yes lasts for this session only", and its default
   choice is "No, exit". `rk tab new --ready` and `rk mux await --ready` do not classify it: they
   read the menu row as a draft and fail with "agent input holds unsent text". The trial agent was
   moved to an already-trusted directory. M3 needs a working directory whose trust persists; a
   respawn into the home directory (M5) would meet the same dialog.
5. **`--full` and a reboot end the Conductor, and nothing brings it back.** The snapshotter records
   `rk-daemon`, but recovery never offers it (`infraServerName` in `internal/snapshot/restorable.go`;
   `rk skill restore` says to leave it out). This fits the plan: the Conductor's memory is its note,
   and `rk conductor` or a cron entry with `--if-absent respawn` starts a new one. `--full` is a
   manual verb, and the Conductor cannot run it on its own server.
6. **Protection comes with the server.** `rk mux kill` on a pane there is refused without `--force`
   (observed), and `rk mux reap` skips the server (`internal/tmux/reaper.go`; not run). A dedicated
   server would have to be marked protected to get the same.

**Not tested.**

- A reboot, `rk update`'s restart and the dashboard's restart button (`POST /api/restart`). The last
  two go through the same sequencer as `rk daemon restart` without `--full`
  (`docs/memory/run-kit/daemon-lifecycle.md`); they were not run because they act on the installed
  binary and the live daemon.
- `rk role operator` on `rk-daemon`.
- Another agent CLI. Only Claude Code was started.

**`rk-daemon` is the Conductor's home.**

---

## M3 — `rk conductor`

**Proposed design.**

- `rk conductor [--json]` finds or creates the one Conductor on this machine and returns to it.
  Concurrent launches resolve to one, under a lock.
- A new launcher-owned role, `conductor`, as a typed `Role` constant beside `operator-run`. It is
  not user-settable and sits outside the role radio.
- The window lives in its own hidden session on the home server, as the operator's does in
  `_rk-operator`.
- Kickoff points the agent at `rk skill conductor` (M6). The agent launcher resolves through the
  same preset rules as the operator's.
- Its working directory is not a repository. Proposed: the user's home.
- A receipt (`--json`): server, window, pane, whether it was created.

`rk coordinator` in PR #1260 already does find-or-create, role marking and kickoff for one tmux
server and is a reference; it is not a base to build on.

**Settle at intake.** Whether `rk agent setup` installs a `/conductor` pointer as it does for the
operator. Whether the launcher gets an MCP row now or later.

**Evidence.** CLI transcripts; a recording once M7 shows it in the dashboard.

---

## M4 — the Conductor can hand an operator a plan

**Proposed design.**

- A new template in the closed `rk operator request` registry, for example `conductor-plan`:
  server-scoped, takes text. The daemon renders the framing: this is the Conductor on this machine,
  here is the plan path, here is the merge mode.
- The operator skill gains one paragraph: for this template, queue the plan in the stated mode
  without waiting for a human "go". Merge authority does not change: a held mode still merges only
  on the user's word.
- With no mode stated, the operator's own default applies.

**Settle at intake.** The template's name and exact text. Whether it is available only when a
Conductor exists on the machine.

**Evidence.** CLI transcripts.

---

## M5 — restart a target that has sat idle

**Proposed design.**

- A delivery option on a cron entry, for example `--fresh-after <duration>`. At fire time, if the
  resolved target has been idle longer than that, the tick retires it, runs the entry's respawn
  argv, and delivers to the new agent once it is ready.
- Never while the target is busy or waiting.
- The idle time comes from the agent-state epoch the tick already reads.

This is the idle half of the reset rule. The agent's part is in M6: write its note before it goes
idle.

**Settle at intake.** The default duration, chosen from the prompt-cache lifetime of the harness in
use, and whether it is a setting. What "retire" does when the window has other panes.

**Evidence.** CLI transcripts.

---

## M6 — `rk skill conductor`

The Conductor's instructions, as a skill topic (`docs/site/skill/conductor.md`, synced to the
embedded copy).

**Content.**

- **Role.** Place and manage executions. Never execute plan steps, never merge.
- **On waking.** Derive first (`rk mux inventory --json`, each workspace's autopilot status), then
  `rk context load conductor`. The note carries intent: which plans it was given and what comes next.
- **Start an execution.** `rk mux new`, `rk operator -L <ws> --dir <repo> --json`, then the M4
  request with the plan path and the mode the user gave.
- **Subscribe.** `rk cron add "<text>" -L <ws> --once --wake-on plan-done --group <g>
  --role conductor --target-server <home> --if-absent respawn …`, with M5's option.
- **Before going idle.** `rk context save --name conductor`.
- **Tell the user.** `rk notify`, once per fact.
- **Retire an execution.** Killing a workspace is destructive: confirm with the user, as the
  operator's confirmation tiers require.

**Settle at intake.** One workspace per plan, or reuse when the user says so.

**Evidence.** The end-to-end run from § Goal on the throwaway rig, as a `just demo` recording.

---

## M7 — the Conductors and Operators boards

**Proposed design.**

- Two pre-made boards whose members are derived from `@rk_win_role`, not from pins.
- An empty board shows help text: run `rk operator` (or `rk conductor`) in any tab to start one.
- A pane's border takes its workspace's colour when `server_colors` has one.
- The Operators board replaces the operator's full page (`app.tsx`, "the operator page"). The ⌘J
  drawer keeps `Terminal | Tasks | Activity | Cron`.

**Settle at intake.** Reserved names; that a pre-made board cannot be renamed or deleted; whether
other windows can be pinned to it; where the two boards sit in the sidebar's Boards section.

**Evidence.** `just demo`, desktop and mobile, before and after. The control-gallery baselines if
any Control classes change.

---

## Order

| # | Step | Depends on |
|---|---|---|
| M1 | Cron delivery to another tmux server | none |
| M2 | Trial: an agent on `rk-daemon` | none |
| M3 | `rk conductor` | M2 |
| M4 | Operator request template for the Conductor | none |
| M5 | Restart an idle target | M1 |
| M6 | `rk skill conductor` | M1, M3, M4, M5 |
| M7 | Boards | M3 |

M1, M2 and M4 can start at once.

## Out of scope

Leadership; the host list; delivery and hand-off between machines; a message lane between
Conductors; the "something needs you" event; the 100k-token backstop; the coordinator PRs
#1257–#1261.
