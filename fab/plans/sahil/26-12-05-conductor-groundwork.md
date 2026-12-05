# Conductor groundwork — one-shot timer, plan-complete reporting, MCP client, `--host`

> Plan doc, written 2026-12-05 from a `/fab-discuss` session (branch `cosmic-serval`, main at
> d48cee9f). It builds four pieces that `26-12-05-conductor.md` lists as missing. Each is useful
> without a Conductor, and none of them builds the Conductor itself. "This repo" is hexokit; every
> step is here.

**Why these four.** The Conductor is an agent woken by events and messages, talking to other
machines over MCP. A re-check of main found four gaps under that design:

| Gap | On main today |
|---|---|
| A timer that fires once | Cron's schedule kinds are `every`, `backoff` and `cron`. None fires once |
| Reporting "plan complete" | `autopilot.Step` computes `Complete` and a summary for its caller. Nothing delivers it to anyone who asked |
| An MCP client | `rk` is only an MCP server (`rk mcp` stdio, `/mcp` HTTP) |
| Addressing another machine | The CLI resolves only the local daemon. There is no `--host` flag |

---

## Goal

```
rk cron add "…" --in 20m --role conductor                     G1  fires once, then is gone
rk cron add "…" --once --wake-on plan-done --group auth       G2  fires when that plan completes
rk mcp call inventory --host build-1                          G3  rk speaks MCP to another machine
rk mux panes -L work --json --host build-1                    G4  an ordinary verb, run over there
```

**The rule.** Nothing here adds a second system. A one-shot timer and a plan-complete report are
both cron entries, so they reuse cron's durable entry files, target resolution, delivery policies
and log. `--host` reaches only what the MCP allowlist already exposes.

---

## Decisions already taken (do not reopen at intake)

| Decision | Choice | Why |
|---|---|---|
| Wire between machines | MCP over HTTP, not SSH | HexoKit has to solve HTTP between machines anyway; the allowlist bounds a peer where SSH would give it a shell |
| Auth | None. Fenced by the tailnet | HexoKit is authless today; this plan does not change that |
| Who holds the MCP connection | `rk`, not the agent harness | Harness MCP config is static and per harness; the set of machines is not |
| Events, not polling | A subscriber is told once when something becomes true | The operator's billing history |
| First events | Plan finished, something needs you, a timer; a subscription fires once by default | Decided in the Conductor discussion. This plan builds the first and the third |

Everything under each step's **Proposed design** is a proposal: confirm or change it at that step's
intake.

---

## G1 — a timer that fires once

**Proposed design.**

- A fourth schedule kind, `once`, in `internal/cron/schema.go`, carrying an absolute time.
- `rk cron add "<prompt>" --in <duration>` or `--at <RFC 3339 time>`. `--in` is resolved to an
  absolute time when the entry is added, so a daemon restart does not move it.
- The entry is due once its time has passed and the delivery log shows no fire for it. After the
  fire is logged, the tick removes the entry under the entry-file lock (#1271).
- A one-shot that fell due while no tick ran fires on the next tick, late. A timer that silently
  never fires is worse than a late one. The log line records how late.
- Targets, `--deliver` and `--if-absent` work as for any entry.

**Settle at intake.**

1. What a dropped one-shot does: with `--deliver skip-if-busy`, is a busy-pane drop final (log and
   remove) or does the entry wait? Proposed: default a `once` entry to `when-idle`, and treat a
   `skip-if-busy` drop as final.
2. A muted one-shot: proposed, it stays and fires when unmuted if its time has passed.
3. Whether a fired one-shot is removed or kept as a finished row. Proposed: removed; the log keeps
   the record.

**Surfaces.** `rk cron add|edit|list`, `POST /api/cron/*`, the MCP `cron_add` row and its drift
guard, the console's Cron List, `rk skill cron`, `docs/specs/cron.md`, and the
`docs/site/cron-schedule-kinds.md` explainer (four mechanisms become five).

**Evidence.** The Cron List shows a new kind, so this is observable in the UI: `just demo`, desktop
and mobile, before and after.

---

## G2 — reporting "plan complete"

**What "plan" and "complete" mean here.** A plan is an autopilot queue **group** (queue entries
carry `group`). Complete means every item in the group derives `QueueDone`. In the held merge modes
that is "PRs ready for your review", not "merged": the step's own summary reads
`Queue complete. N PRs ready for review`. The event name and its documentation must say this.

**Proposed design.**

- **The edge.** `autopilot.Step` already derives each item's state on every pass, at no model cost.
  Add a per-group "became complete" edge, reported once per group with a dedupe key in the engine
  file, the way escalate-once rows are.
- **The door.** The pass runs in `rk operator run exec`; the cron tick runs in the daemon. The pass
  appends one line per event to a per-server events file beside the cron files
  (`cron/<slug>.events`: time, kind, subject), under a lock. The existing wake marker is not
  enough: it holds one pending reason, and events must not overwrite each other.
- **The subscription is a cron entry.** `WakeOn` gains the event `plan-done`, with the group as its
  scope. The tick reads new event lines from a cursor (the wake cursor sidecar already exists) and
  fires the entries whose `wake_on` matches.
- **One-shot by default.** `--once` with no time and a `--wake-on` is a pure event subscription:
  it fires on the event and is removed, as in G1.
  `rk cron add "<text>" --once --wake-on plan-done --group <g> --role <role>`.
- **What arrives.** The entry's own text, then one line the daemon derives and appends: the event,
  server, group, item count and PR numbers. The subscriber does not supply those facts.
- **No subscriber, no change.** With no matching entry the event line is written and nothing else
  happens. The events file is bounded (keep the newest N lines).

**Settle at intake.**

1. The exact appended line, and whether it is a fixed format an agent can parse.
2. Whether one event name is enough, or held and auto-merge modes need `plan-ready` and
   `plan-merged` as separate events.
3. Queue entries with no group: one implicit group per server, or no event.
4. Whether `plan-done` may also be used on a repeating entry (fires on every plan), or only with
   `--once`.

**Surfaces.** `internal/autopilot` (edge and dedupe), `internal/cron` (events file, cursor,
`WakeOn` validation, evaluation), `rk cron add` flags, the MCP `cron_add` row, `rk skill cron` and
`rk skill operator`, `docs/specs/cron.md`.

**Evidence.** Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/` for the new `rk cron add` wake options. If the Cron List renders
the new wake event differently, cover it in G1's recording.

**Later, not here.** "Something needs you" is a second event through the same file. Delivery to a
subscriber on another machine is the Conductor plan's K8.

---

## G3 — an MCP client in `rk`

**Proposed design.**

- A new package `internal/mcpclient`: `tools/list` and `tools/call` over HTTP POST against another
  machine's `/mcp`.
- **Stateless.** The server issues no session, accepts `tools/call` without `initialize`, and
  answers `GET` with 405 (`internal/mcp/http.go`). The client must never need the GET stream. Check
  at intake whether the SDK already in `go.mod` (`github.com/modelcontextprotocol/go-sdk` v1.7.0)
  has a client that works this way; if not, a small JSON-RPC POST client is enough.
- **No `Origin` header.** The server's origin guard applies only when one is sent.
- **Verbs.** `rk mcp tools --host <h>` lists the remote tools and their input schemas.
  `rk mcp call <tool> --host <h> [--input '<json>' | --input -]` calls one. Bare `rk mcp` stays the
  stdio server.
- **Output.** The tool's result envelope on stdout, unchanged. Exit code from `ok`. The timeout sits
  just above the server's 45-second cap. An unreachable host is an operational error with a hint.

**Settle at intake.** Where `call` and `tools` sit in the command tree, against `shll standards`
(Constitution § Toolkit Standards).

**Tests.** Round-trip against the real `mcp.Server.HTTPHandler` inside `httptest`, so the client is
tested against the real policy table with no network.

**Evidence.** Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/`.

---

## G4 — `--host` on ordinary verbs

**Proposed design.**

- A persistent root flag, `--host <name|url>`. When set, the command does not run locally. `rk`
  finds the MCP policy row whose `Path` is the command's path, builds the tool input from the parsed
  flags, positionals and stdin by reading the row's `Args` in reverse, and calls the remote `/mcp`
  through G3.
- **The allowlist stays the boundary.** A command with no row is a usage error that points at
  `rk mcp tools --host <h>`. There is no remote shell and no new exposure.
- **Reversing the table is mostly mechanical.** Of 34 rows, one uses a `Format` template and one
  uses `OneOf`. A table-driven test walks every row: each must either round-trip
  (`BuildArgv(invert(argv)) == argv`) or be on an explicit call-only list reachable through
  `rk mcp call`.
- **Host resolution.** A full URL is used as given. A bare name resolves through `rk remote`'s
  store (`remote.File.Find`, then `Origin()`). An unknown name is a usage error that lists the
  known ones. The pushed host list from the Conductor plan (K7) becomes a third source later.
- **`-L` is required where the row takes a server.** Another machine has no "own server" to infer
  from `$TMUX`.
- **Output.** Over `--host` the output is the JSON envelope, with or without `--json`. Human tables
  are drawn by local code from local data; redrawing them from a remote envelope is a follow-up.

**Settle at intake.**

1. Whether envelope-only output is acceptable for v1, or `--host` should refuse without `--json`.
2. How `--host` relates to `RK_HOST` / `RK_PORT`, which already retarget the daemon's HTTP API.
   Proposed: unchanged and documented as a different door.

**Surfaces.** `cmd/rk/root.go`, `internal/mcp` (the inverse mapping beside `BuildArgv`), the core
skill bundle and `rk skill mux`, `docs/specs/mcp.md` (a client section), `docs/specs/cli-layering.md`.

**Evidence.** Include Before/After CLI transcripts via `just demo <name> --before` with a command list in `app/backend/tests/demo/`.

---

## Order

| # | Step | Depends on |
|---|---|---|
| G1 | One-shot timer | none |
| G2 | Plan-complete reporting | G1 (the `once` kind) |
| G3 | MCP client | none |
| G4 | `--host` | G3 |

Two independent tracks: G1 then G2, and G3 then G4. They touch no common files and can run in
parallel.

## Out of scope

The Conductor itself and its launcher; subscriptions that cross machines; the host list pushed by
the client; leadership; a message lane between agents; moving a context between machines; the
"something needs you" event; a context-usage reading.
