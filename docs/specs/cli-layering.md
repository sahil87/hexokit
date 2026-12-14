# CLI Layering — Three Tools, Three Layers

> Decided 2026-08-15 (discussion session; alongside intake 260815-a5vf `rk send`/`rk await`);
> gig added as the agent-CLI-facts layer 2026-12-07.
> HexoKit (`rk`), fab-kit (`fab`) and gig are the **only three CLIs**, one per layer. A
> fourth "tmux management" binary was considered and rejected: the substrate verbs are only
> valuable with rk's conventions present (`@rk_pane_agent_state`, hooks, reconcilers), a
> fourth binary would add another axis of version skew and distribution overhead, and the
> hexokit rename already broadens rk's identity beyond the web dashboard. gig is a layer,
> not a peer of rk: it knows agent CLIs and nothing about tmux.

## The model

| Layer | Tool | Owns |
|-------|------|------|
| **Substrate** | `rk` | tmux conventions (the `@rk_*` option registry), agent instrumentation (`agent setup`, which delegates hook placement to `gig events install --by hexokit`; `agent teardown`, which removes every hook hexokit installed; and `agent hook`, the `@rk_pane_agent_state` lifecycle), pane interaction verbs (`mux send`/`mux await`; future `capture`/`kill`/`process`), server hygiene (guard shim, reaper, layout snapshots, tmux.conf scaffold) — with the daemon, web UI, and desktop shell as consumers of this layer, not its definition. The MCP proxy (`xk mcp`, the daemon's `/mcp` route — [mcp.md](mcp.md)) is one more consumer: a mechanical, allowlisted door onto the same verbs, never a second contract |
| **Agent CLI facts** | `gig` | who the agent CLIs are and how each behaves — roles, start/resume/fork argv, chats and transcripts, lifecycle events and their installers, skills directories, screen facts (composer glyphs, chips, walls, popups). gig knows nothing about tmux, panes or the dashboard |
| **Choreography** | `fab` | changes, stages, dispatch records, provider/profile resolution, confidence scoring, memory indexes, PR metadata — everything keyed to a change or a pipeline stage |

## Delegation rules

1. **Each tool delegates to the other for facts the other layer owns; neither reimplements the other's layer.** Both directions exist and both are correct: fab consumes substrate facts from rk (agent state, gated sends), rk consumes choreography facts from fab (`fab pane map` for the change/stage join in sessions) and any per-CLI fact from gig (`gig who <role> --json`, `gig clis --json --full`, `gig skills dirs`, `gig events install --by hexokit`). **rk asks gig for any per-CLI fact; it never keeps a table of agent CLIs.** The seed cache is how a hot path reads those facts without running gig — a cache, never a table of its own.
2. **fab → rk delegation is capability-probed**. Fab checks for the required rk commands before pane dispatch. If rk is missing or too old, Fab uses native dispatch.
3. **Machine-invoked entry points are contracts**: commands baked into installed artifacts (hook lines in agent settings, the guard PATH shim, shell rc sourcing) keep their invocation names working permanently — renames ship with hidden aliases, and installers write the new form going forward.
4. **What fab may assume of rk when present**: the `@rk_pane_agent_state` schema per [agent-state.md](agent-state.md); the `xk mux send`/`xk mux await` contracts (gate matrix, probe-verified delivery, report words) once 260815-a5vf ships; `xk notify`'s fail-silent contract.

## rk command surface — grouping plan

Root noise is reduced by two mechanisms: **families** (for human-facing verbs, mirroring `fab config`/`fab pane`) and **hiding** (for machine-invoked plumbing — zero migration cost). Only obvious groupings; flagship conversation verbs stay flat.

The persistent root flag `--host <name|url>` dispatches allowlisted verbs through a remote daemon's MCP endpoint. [Remote verb dispatch](mcp.md#--host-on-ordinary-verbs).

### The `xk mux` family (tmux substrate)

| Member | From | Cost |
|--------|------|------|
| `xk mux send` | new (260815-a5vf) | free — lands here directly, nothing shipped |
| `xk mux await` | new (260815-a5vf) | free |
| `xk mux inventory` | new live fleet query | all live servers by default; `-L` scopes one; substrate session/pane facts only |
| `xk mux reap` | `xk reaper` | rename + deprecation alias |
| `xk mux snapshot list\|show\|restore` | `xk snapshot …` | move + deprecation alias (3-level depth has `fab pane window-name` precedent) |
| `xk mux guard` | `xk tmux-guard` | move + **permanent hidden root alias** (installed PATH shims exec the literal name; `xk agent setup` writes the new form going forward) |
| `xk mux init-conf` | `xk init-conf` | move + deprecation alias (it scaffolds tmux.conf/tmux.d — a mux concern) |
| *(future)* `xk mux capture`, `xk mux kill`, `xk mux process`, `xk mux panes` | fab pane migration sweep | after a5vf proves the pattern |

**Why `mux`, not `pane` or `tmux`**: `pane` is too narrow for the server-level members (reap, snapshot, guard); `tmux` reads as if it runs tmux itself and collides with the guard fronting the real binary; `mux` is short, distinctive, and umbrella-wide.

### The `xk agent` family (instrumentation)

| Member | From | Cost |
|--------|------|------|
| `xk agent setup` | `xk agent-setup` | rename + deprecation alias (human-typed). Hook placement is delegated: `gig events install --by hexokit -- <rk> agent hook … {moment}` writes each installed CLI's config, and `gig events status` is the doctor's source |
| `xk agent teardown` | — | new: removes every hook hexokit installed — gig's (`gig events rm --by hexokit`) and the entries an older HexoKit wrote itself — after a preview and consent |
| `xk agent hook` | `xk agent-hook` | move + **permanent hidden root alias** (installed settings hooks carry the literal command line; setup writes the new form going forward) |

`role` stays at root — it marks the operator window, an operator-workflow verb, not instrumentation.

### The `xk code` family (editor commands)

| Member | From | Cost |
|--------|------|------|
| `xk code editors` | `xk code hosts` | Rename with a hidden deprecation alias |
| `--editor` on `xk code exec` and `xk code commands` | `--host` | Flag rename. The name `--host` is reserved for the root flag, so it has no local alias. |

### New families for API-only capabilities

Rule: **a capability that exists only as a daemon route gets a CLI verb before it gets
any other door** ([mcp.md](mcp.md) Principle 1) — the verb is the contract, the route is
its implementation. These verbs use the CLI's origin-resolution patterns to reach
the daemon.

| Member | Wraps | Shape |
|--------|-------|-------|
| `xk operator request <template> [--window @N] [--text] [--session] [--mode <m>] [--list] [--json]` | `POST /api/windows/{windowId}/operator-request`, `POST /api/operator-request` | Subcommand of the existing `operator` verb; `--list` prints the closed template registry; busy ⇒ `queued:true` in the receipt for templates without `chatDelivery` (`user-message` skips the busy gate and queue by design) — a door onto the existing request lane, not a new one |
| `xk board show [name] [--json]` · `pin <name> <@N>` · `unpin <name> <@N>` · `reorder <name> <@N> [--before] [--after]` | `GET /api/boards[/{name}]`, `POST /api/boards/{name}/pin\|unpin\|reorder` | Uses the `tab` window addressing grammar. `-L` fills the routes' `server` field. Pin and reorder reserve `conductors` and `operators` in any case. |
| `xk browse <url>` | `POST /api/windows/{windowId}/open-url` | Opens a link in the calling pane's tab through its server's stamped origin. Installed browser shims invoke this literal verb, so a future rename must retain a permanent silent alias. On macOS, direct `/usr/bin/open` calls open on the Mac host. |

### Hidden plumbing (visible today, machine-invoked)

`shell-init` (sourced from shell rc) becomes hidden; `help-dump` already is. The permanent aliases above (`agent-hook`, `tmux-guard`) are hidden. `skill` stays visible — agents discover it by name and the toolkit skill standard governs it.

### Stays flat (deliberately)

- **Conversation verbs**: `present`, `browse`, `notify`, `riff`.
- **`conductor`** starts or locates the machine's Conductor in `_rk-conductor` on the daemon's tmux server.
- **Lifecycle core**: `serve` (default), `daemon` (already a family), `url`, `status`, `doctor`, `update`.
- **Client families**: `desktop`, `code-server`, `remote` — already families; no super-family.
- **`mcp`** serves MCP over stdio for connectors (`ssh <box> xk mcp`). Use `xk mcp tools` to list a daemon's tools and `xk mcp call` to run one over HTTP. Both use the root `--host` flag and default to the local daemon. [MCP transports and client](mcp.md#client).
- **`board`**: a new flat family (see § New families for API-only capabilities) — flat like `tab`, whose `@N` grammar it shares.
- **`context`** is a flat root family. `save`, `load`, and `list` work directly with private handoff notes in the state home and need only the CLI.

Net effect at `rk -h`: ~23 visible root commands → ~15 after the grouping plan, ~17 once `mcp` and `board` land.

**Conformance**: every surface change above must pass the shll toolkit standards check (`shll standards` — help-dump, ten principles, skill topic pages) before landing.

## fab command surface — the split

| fab family | Layer | Disposition |
|------------|-------|-------------|
| `pane send`, `pane await` | substrate | superseded by `xk mux send`/`await` (260815-a5vf); operator + helper guidance migrate, then delete (fab-kit follow-up change) |
| `pane ready`, `pane deliver`, `pane capture`, `pane kill`, `pane process` | substrate mechanics | Fab retires its copies in the lx0f Fab follow-up after the rk release. Pane dispatch delegates to `xk mux await --ready`, `send`, `capture`, `kill` and `process`. All pane typing lives in rk. Missing or outdated rk selects native dispatch. |
| `pane open` | choreography | stays — provider/profile resolution from fab config |
| `pane map` | hybrid | long-term: rk owns enumeration (`xk mux panes`), fab enriches with change/stage; today rk's server consumes `fab pane map` for the join |
| `pane window-name` | mechanics generic, convention fab's | stays until the marker convention itself moves (rk's native channel is `@rk_win_flair` + status pyramid) |
| `change`, `status`, `dispatch`, `score`, `resolve`, `resolve-agent`, `preflight`, `log`, `memory-index`, `impact`, `pr-meta`, `batch`, `operator`, `agent`, `config`, workspace commands (`init`, `sync`, `setup`, `upgrade-repo`, `update`, `doctor`), `kit-path`, `skill`, `shell-init` | choreography / fab-internal | stay in fab |

## Execution plan

Each part is **one fab change**, sized for a single pipeline run, and names its repo — the
operator coordinates across both repos on one tmux server. Parts marked *(released)* gate on
the dependency being **shipped in a release** (brew-installable), not merely merged: the
consuming repo's agents run the installed binary. Every HexoKit part that touches the CLI
surface intrinsically includes the standards audit (`shll standards`), the help-dump test,
and `xk skill` topic-page updates — not listed per-row.

| # | Part | Repo | Delivers | Depends on |
|---|------|------|----------|------------|
| 1 | `mux` family + send/await | run-kit | `xk mux` parent (shared `-L`), `xk mux send`, `xk mux await` — **merged as 260815-a5vf (PR #617)** | — |
| 2 | `agent` family | run-kit | **in flight as 260815-r2wp-agent-family** (apply + review done) — `xk agent setup`/`xk agent hook`; `agent-hook` stays as permanent hidden alias (installed hook lines); setup writes the new form | — (parallel-safe with 1; overlaps on `root.go` + help-dump test — sequence or rebase) |
| 3 | `mux` consolidation, low-risk | run-kit | `mux reap` (← `reaper`), `mux snapshot` (← `snapshot`), `mux init-conf` (← `init-conf`), deprecation aliases; hide `shell-init` | 1 |
| 4 | guard move | run-kit | `mux guard` (← `tmux-guard`) with permanent hidden root alias; `xk agent setup` regenerates shims to the new form; doctor states updated | 1 (light overlap with 2 in `agent setup`) |
| 5 | `fab pane send`/`await` retirement | fab-kit | `fab-operator` + `_cli-agents`/`_cli-external` migrate to `xk mux send` and `xk mux await`. The lx0f Fab follow-up retires the dispatch-internal builders | 1 *(released)* |
| 6 | substrate twins | run-kit | `xk mux capture`, `xk mux kill`, `xk mux process` — mechanics ported/twinned from fab pane, agent-state-aware where applicable | 1 |
| 7 | guidance re-point | fab-kit | `_cli-external`/`_cli-agents` point capture/kill/process at rk. The lx0f Fab follow-up retires duplicate pane mechanics and delegates pane dispatch to rk with native fallback | 5, 6, 9 *(released)* |
| 8 | pane-map split | run-kit + fab-kit | `xk mux panes` (native enumeration + agent state); rk's server drops the cached `fab pane map` join in `sessions.go` (kills the StatusDot 5s-lag class); fab enriches enumeration with change/stage | 6 |
| 9 | Delivery robustness | HexoKit | Draft protection, confirmed submissions, per-server paste locking and `xk mux send --raw` (lx0f HexoKit half) | — |

Sequencing summary: **1 → {3, 4, 6} in any order; 2 anytime; 5 after 1 releases; 7 after 5+6+9 release; 8 last.**
Parts not yet drafted enter the pipeline via `/fab-draft` (queue without activating) or the
backlog, whichever the operator is driving from.

## Non-goals

- No fourth binary, ever, for this layer split. gig owns agent CLI facts and nothing else; rk does not grow a copy of them.
- No big-bang rename of shipped rk commands — every move ships with its alias per rule 3.
- No rk reimplementation of provider/profile resolution (that is fab's; riff keeps delegating).
- No MCP tool that is not an `rk` verb; the MCP server is a consumer of this layer, not a third layer ([mcp.md](mcp.md)).
