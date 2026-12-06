# Conductor — an agent per machine that places and moves executions

> Plan doc, written 2026-12-05 from a `/fab-discuss` session (branch `cosmic-serval`) that began as an
> evaluation of the coordinator stack, PRs #1257–#1261 by ashish-kumar-noon. It records the shape
> agreed in that discussion and what is still open. It is a design record, not yet a step-by-step
> build plan: § Open questions lists what is left to settle before an intake. Related: `26-12-05-agent-context.md`
> and `rk context` (change `261205-5g9b-rk-context-save-load`, merged as #1275), which this design leans on.
> Claims about what exists were re-checked against main at d48cee9f; see § Checked on main.

> **Status (2026-12-06).** Four of the items under § What is missing have shipped through
> `26-12-05-conductor-groundwork.md`: the one-shot timer (#1283), plan-complete reporting (#1295), the
> MCP client (#1292) and `--host` (#1296, run against a second machine). The next plan is
> `26-12-06-conductor-one-machine.md`, which covers K1–K6.

**Problem.** The operator executes one plan in one workspace. Nothing sits above it: when several
plans run across several workspaces and several machines, you decide by hand where each one runs,
start each workspace and operator yourself, and move work yourself when a machine fills up or goes
away. The coordinator stack tried to fill this gap, but as a second system beside the operator, with
its own roles, records and authority model, and with the multi-machine part left as prose.

**The line between the two.** The Operator owns plan execution. The Conductor owns execution
placement and lifecycle: which machine and workspace an execution runs in, starting it, retiring it,
and moving it.

---

## Shape

```
        Machine A (leader)                    Machine B
   ┌──────────────────────────┐        ┌──────────────────────────┐
   │  Conductor  ◀── MCP over HTTP ──▶  Conductor                 │
   │   │        │             │        │   │        │             │
   │ Operator  Operator       │        │ Operator  Operator       │
   │  plan 1    plan 2        │        │  plan 3    plan 4        │
   │   │        │             │        │   │        │             │
   │ agents    agents         │        │ agents    agents         │
   └──────────────────────────┘        └──────────────────────────┘
```

An **execution** is one plan with the operator running it, in its own workspace.

---

## Decided

| Topic | Decision |
|---|---|
| Name | **Conductor**, not "coordinator" |
| Kind | An **agent**, not a mechanical service |
| Count | One per machine. Conductors on different machines are peers |
| Where it runs | On the `rk-daemon` tmux server: one per machine by construction, kill-protected, survives `rk serve` restarts, and outside every workspace it might retire |
| What wakes it | **Events and messages, never a polling loop** (the operator's billing history). Events are subscriptions that the operator side manages |
| Memory | In files, so its conversation can be reset at any time |
| Between machines | **MCP over HTTP**, not SSH. For an SSH-only host the existing `rk remote` tunnel carries the HTTP |
| Auth | None. HexoKit stays authless, fenced by the tailnet |
| Reachability | Not every tailnet allows calls in both directions. A Conductor should sit on a host with a published tailnet service |
| Leader | One Conductor leads and decides placement. It stays on an always-on host; whichever Conductor you talk to forwards placement requests to it. No automatic takeover, no election |
| Changing the leader | A command (working name `rk conductor lead --host B`), also a palette action; chat only calls the same command. Never a setting |
| "This host sleeps" | A per-host setting. It only makes the lead command warn or refuse |
| Who records the leader | Every host stores the highest leadership counter it has seen and who holds it. Every message carries the sender's counter, so a stale leader steps down on first contact |
| Reports | Addressed to "the leader" and resolved at delivery, so anything queued while a leader was down reaches the new one |
| Unit that moves | Usually a whole execution; sometimes a single item |
| First events | Three: plan finished, something needs you, a timer. A subscription fires once by default |
| Reset | Both rules. Main rule: restart from notes once the Conductor has been idle long enough that its conversation is no longer cached. Backstop: restart at **100k tokens** |
| Dashboard | Two pre-made boards, **Conductors** and **Operators**, filled automatically by role. An empty board shows help text (type `rk operator` / `rk conductor` in any tab to start one). A pane takes the border colour of its workspace when the workspace has one (the `server_colors` setting) |
| Conductors board | Holds one pane per machine for now. More than one Conductor per machine becomes possible later, if Conductors get names |
| Operator page | The Operators board replaces the operator's full page. The ⌘J drawer stays as it is, with `Terminal | Tasks | Activity | Cron` |
| Context | A summary note, not a transcript: `rk context save|load|list`, on main since #1275 (one host only, 64 KiB body, no MCP tool). Moving one between hosts comes later, over MCP |

Discussed and leaned towards, but not explicitly confirmed:

- **Two diagrams were compared**: peer Conductors, and a separate network-wide Orchestrator over
  per-machine Supervisors. The discussion went on with peer Conductors plus a leader, which makes the
  Orchestrator a role any Conductor can hold. The second diagram was never explicitly rejected.
- **One operator per plan.** The diagram implies the Conductor creates a workspace for each plan.
  Today an operator belongs to a tmux server, so this changes how plans map to workspaces.
- **Promotion.** "Promote any agent" was said of the operator; it was read here as "to a Conductor".
  tmux cannot move a live window between servers, so promotion onto `rk-daemon` means: save a context
  note, start a fresh agent there, load the note. Promoting in place (role tag only) also works.
- **Host list.** The client is the only thing that knows the hosts. Proposed: the client pushes its
  list to each daemon, which stores it, so a Conductor can read it with no client connected.
- **Memory location.** Proposed: the state home, beside the operator ledgers, not the config home.

---

## What already exists

| Need | Already there |
|---|---|
| Start a workspace, start its operator, hand it work, read load | MCP tools `new_server`, `operator`, `operator_request`, `inventory`, `status` |
| Wake an agent by role on a schedule | Cron entries with `--role` targets |
| React to an agent going idle or waiting | Cron `--wake-on agent-state-change`; operator ledger items with `done_when` |
| Know a plan finished | The autopilot step result reports `Complete` once every item in the queue is done |
| Deliver text into an agent safely, queue when busy | The gated injection engine and the operator request lane |
| A note an agent can save and reload | `rk context`, on main (#1275) |
| A launcher that finds or creates one tagged agent and kicks it off | `rk coordinator` in #1260, scoped per server |

Worth keeping from the coordinator stack as rules: a delivery receipt is not an acknowledgment; a
message from another agent never grants authority; a counter fences a stale holder.

## What is missing

1. **Delivery upward.** Every trigger today wakes the same workspace's operator. Nothing reports an
   event to a subscriber outside that workspace.
2. **A one-shot timer.** Cron's schedule kinds are `every`, `backoff` and `cron`; none fires once.
3. **A peer message lane.** `rk operator request user-message` frames everything as the user
   speaking. A message from another Conductor needs its sender named by the receiving daemon.
4. **An MCP client in `rk`.** `rk` is only an MCP server today. The agent should call `rk`; `rk`
   speaks MCP to the other host.
5. **A durable outbox per subscriber**, so events survive a restart or a sleeping peer and can be
   drained in whichever direction the tailnet allows. Draining from the dialing side needs a pull
   tool, because `/mcp` has no push stream (§ Checked on main).
6. **The host list**, with an address that works from the host reading it and a reachability probe.
7. **Leadership state and the lead command.**
8. **Hand-off of an execution**: release on one host, accept on another, one owner at a time.
9. **A put-only MCP tool for a context note.** A note is at most 64 KiB, so one call carries it.

## Proposed order (to revisit once the open questions are settled)

| # | Step | Scope |
|---|---|---|
| K1 | `rk conductor`: one tagged Conductor per machine on `rk-daemon`, kickoff, skill topic | One machine |
| K2 | "Start an execution" as one verb: workspace, operator, plan | One machine |
| K3 | Events: subscriptions, outbox, delivery to a role, one-shot timer | One machine |
| K4 | `rk conductor send`, sender stamped by the daemon | One machine |
| K5 | Memory and reset, done by the delivery step | One machine |
| K6 | The Conductors and Operators boards | One machine |
| K7 | MCP client in `rk`; host list; reachability probe | Between machines |
| K8 | Cross-host messages and events | Between machines |
| K9 | Leadership: counter, lead command, sleeps setting, forwarding | Between machines |
| K10 | Hand-off of an execution, with its context note | Between machines |

K1–K6 give a Conductor that manages several workspaces on one machine. That is useful alone and
tests events and reset before any network is involved.

---

## Open questions

The three questions this plan first listed (events, reset, dashboard) are answered in § Decided.
What they leave open:

1. **The size backstop needs a number to read.** The 100k rule depends on a context-usage reading,
   which is not on main (#1258 is unmerged and was scoped out of `rk context`). The idle rule needs
   nothing new and can ship first.
2. **The subscription command itself**: its name and flags, where a subscription is stored, and the
   exact text the Conductor receives.
3. **Rules for a pre-made board**: reserved names, whether you can pin other windows to it, and
   that it cannot be renamed or deleted.

## Checked on main (d48cee9f, 2026-12-05)

| Claim | Result |
|---|---|
| `rk context` exists | Yes: `save`, `load`, `list`, 64 KiB body limit. It has no MCP tool, only a skill topic |
| A context-usage reading exists | No. Nothing on main reports it; #1258 is still open and unchanged since 4 Dec |
| Cron can fire once | No. Kinds are `every`, `backoff`, `cron` |
| Something reports "plan complete" outward | No. The autopilot step computes `Complete` and a summary for its caller, and escalations go to you as a notification. Nothing delivers to a subscriber |
| `/mcp` can push to a connected client | **No.** The server is stateless and answers `GET` and `DELETE` with 405. A pair that can dial in only one direction therefore needs a pull tool (a wait bounded by the 45-second timeout), or stream support added |
| A request can be aimed at another host's daemon | Partly. The CLI resolves only the local daemon and has no `--host` flag, but `RK_HOST` / `RK_PORT` override the target for verbs that go through the daemon's HTTP API. That is not MCP |
| `rk` has an MCP client | No |
| A workspace has a colour | Yes: the `server_colors` setting |
| The coordinator PRs | #1257–#1261 are all still open. #1260 and #1261 still carry the cron-lock and hook hunks that merged separately as #1271 and #1270, so they need a rebase |

## Not yet verified

- Whether an interactive agent on the `rk-daemon` server works with agent hooks, role handling and
  board pinning. Sessions there hold supervised processes today. No guard against it was found in
  the operator or role code, but it has not been tried.
