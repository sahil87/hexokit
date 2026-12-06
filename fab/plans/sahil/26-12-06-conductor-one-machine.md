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
