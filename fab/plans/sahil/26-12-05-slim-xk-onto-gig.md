# Slimming xk onto gig — what hexokit removes once gig holds the agent CLI facts

> Plan doc, written 2026-12-05 from a `/fab-discuss` session in hexokit. It is the hexokit half of
> a pair. The gig half is `fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md` in the gig
> repo (`/home/sahil/code/sahil87/gig`); it holds the complete map and the contracts, and this plan
> does not repeat them. **This plan assumes the gig half is built and released (its step RG).**
> It follows a sweep of hexokit at `a9180f3e`, the head of PR #1275, merged to `main` as `d48cee9`.
> The sweep did not cover `docs/memory/`. Where a line number here disagrees with the code, the
> code wins.

**Your involvement.** Four decisions under "Open decisions", each with a recommendation. One
release at the end (**RH**). Everything else is merged under whatever queue mode you confirm with
the operator.

**Revised 2026-12-05.** The first version of this plan had nine fab changes (K1 to K9). They are
now three: **KA**, **KB** and **KC**, one for each of the gig plan's three changes (GA, GB, GC).
Codex live state (the old K8) is parked with its gig counterpart.

**Problem.** `xk` (also installed as `rk` and `hexokit`) is too big, and part of that size is
knowledge about agent CLIs that has nothing to do with tmux, the daemon or the UI: where Claude
keeps a conversation, how Codex forks one, which file Kimi reads its hooks from. gig is the tool
that owns facts about agent CLIs. Once gig can answer these questions, hexokit's copies are
duplicates, and three of them are Claude-only where they did not need to be.

**After this plan** hexokit holds no table of agent CLIs. It asks gig, the same way it already
asks `gig who` for a launcher. About 3,200 lines of non-test Go leave the repo with their tests,
and about 500 more lines of patterns become data read from gig. Adding an agent CLI needs no
hexokit release. The one per-CLI reader left is Codex live state (see "Parked").

---

## What is removed and what changes

Paths are under `app/backend/`. Line counts are non-test Go and approximate.

| Area | Today | After | Lines out | Step |
|---|---|---|---|---|
| The provider table | `cmd/rk/agent_registry.go`: seven rows of binary, process name, payload fields | Deleted. Process names come from gig's facts; payload fields arrive as flags on the installed hook line | 154 | KA, KC |
| Agent process detection | A literal list in `internal/sessions/sessions.go:534`; a second list built in `cmd/rk/mux_process.go:99-115` | Both read `process` from gig's facts | ~30 | KA |
| Conversation lookup | `internal/transcript/`: six adapters | Deleted. Callers run `gig chat path` | 826 | KB |
| Resume and fork commands | Built by hand in `internal/riff/shell.go:59-72`; allowlist in `riff.go:363-376` | Deleted. The launch argv comes from `gig who --resume` or `--fork` | ~150 | KB |
| Fork gate | `api/fork.go:184` allows `claude` and `codex` by name | Allows any CLI whose `can.fork` is true | ~10 | KB |
| Resume, Claude only | `api/closed.go:243`, `cmd/rk/cron_respawn_session.go:59`, `internal/snapshot/restorable.go:59-64` | Any CLI whose `can.resume` is true | ~40 | KB |
| Fork button | `canForkWindow` in `app/frontend/src/components/sidebar/row-flyout-card.tsx:421-423` names providers | Reads a capability the server sends with the window | ~5 | KB |
| Hardcoded launchers | `claude --dangerously-skip-permissions` at `internal/riff/riff.go:58,62`; default prefix and provider at `gig.go:192` | Deleted. See the first open decision | ~40 | KB |
| Opening-prompt rule | `internal/riff/deliver.go:37-46`: only Claude takes a prompt argument | Reads `start_prompt` from `gig who --json` | ~20 | KB |
| Skill prefix by provider | `riff.go:363-376`, `cmd/rk/operator.go:544-552` | Uses `skill_prefix` from `gig who --json`, which hexokit already receives | ~20 | KB |
| Hook installers | `cmd/rk/agent_setup.go` (its per-CLI part), `agent_setup_markers.go`, `agent_setup_ownership.go` | Deleted. `xk agent setup` runs `gig events install --by hexokit` | ~1,900 | KC |
| Hook check in doctor | `cmd/rk/doctor.go:1291-1332` inspects each CLI's config | Reads `gig events status --json` | ~40 | KC |
| Operator skill directories | `cmd/rk/agent_setup_operator_skill.go` knows two directories | Asks `gig skills dirs`; the copy stays here | ~30 | KA |
| Screen patterns | Glyphs, walls and paste chips in `internal/promptscan/` and `internal/inject/` | The patterns come from gig's facts; the engines stay | ~500 as data | KA |
| Codex live state | `internal/codexstate/`, `internal/codexstatus/`, `internal/tmux/agent_codex.go` | Stays for now. Moves when gig gets `gig chat state` | — | parked |
| Per-CLI docs | The version matrix in `docs/site/agent-hooks.md`; Claude's file layout in `docs/site/skill/restore.md:61-136` | The matrix lives in gig's docs; the restore page uses `gig chat ls` and `gig start --resume` | — | KB, KC |

### What does not change

- `xk agent hook` still writes the pane's state and chat identity into tmux options. Hook lines
  already installed on users' machines keep working, by `docs/specs/cli-layering.md` rule 3.
- `xk agent setup` keeps its name and keeps installing the tmux shim, the GUI pointer and the gig
  context hook.
- The injection engine, spawning, the operator, cron and autopilot.
- `xk gig-context`, the Settings > Agents page and `internal/gigsettings`: they already go
  through gig's commands.

---

## Rules for this plan

1. **gig is never run on a hot path.** Not on a hook fire, and not on the session derive tick.
   - A hook fire gets its per-CLI facts from flags that `gig events install` wrote into the hook
     line.
   - The daemon reads `gig clis --json --full` once into memory and keeps a copy on disk as a
     startup seed cache (Constitution II: never authoritative, safe to delete).
   - A one-shot CLI verb may run gig directly.
2. **One client.** Every call goes through one package beside `internal/gigsettings`, with the
   shared runner and timeout. No second place builds a gig argv.
3. **Version floor.** `xk doctor` requires the gig release that carries the commands a step uses
   (`cmd/rk/doctor_gig.go` holds the floor, `v0.5.0` today). KA raises it to the RG release. A gig that is
   too old is one clear error naming the version, not a silent fallback to old code.
4. **Delete in the same change.** A step that moves a caller to gig removes the old code and its
   tests in that change. Nothing is kept "for one release" except the hook hand-over named in the
   open decisions.
5. **Tests use the fake gig.** `internal/testutil/gig.go` and `tests/e2e/_gig-stub.ts` gain the
   new commands with the shapes in the gig plan's Reference. Each step's intake also runs the
   changed calls once against the released gig and records what came back.
6. **PR evidence.** KB changes what a user can do (resume and fork for more CLIs) and needs
   `just demo` recordings. KA and KC change no behavior: `No recording: internal refactor`, with
   the validation described.
7. **One fab change per step**, in a fresh worktree off `main`, started with `/fab-new` from the
   step's row, its notes below and the gig plan's Reference. Each step is built in the parts its
   notes list, in that order.
8. **Docs with the code.** Each step updates the specs, site pages and memory it touches. KC also
   carries the closing docs listed in its notes.

---

## Steps and dependencies

Three fab changes and one release.

| ID | Step | Needs from gig | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **KA** | Facts from gig: the client and its cache; the provider table's process facts deleted and the two process lists read gig; skill directories from `gig skills dirs`; screen patterns from gig's facts | GA | RG | L | open decision |
| **KB** | Chats and launch from gig: `internal/transcript/` deleted and its three callers moved; the restore skill page rewritten; resume and fork from gig, with the three Claude-only sites and the fork gate following `can`; the fork button reads a capability; hardcoded launchers, the opening-prompt rule and the prefix tables removed | GB | KA | XL | open decision |
| **KC** | Hooks through gig: `xk agent setup` and `--uninstall` call `gig events`; the installers deleted; doctor reads `gig events status`. Then the closing docs, the constitution and a guard against regrowth | GC | KA | XL | open decision |
| **RH** | Release hexokit | — | KB, KC merged | S | **user action** |

```
RG ─ KA ─┬─ KB ─┐
         └─ KC ─┴─ RH
```

Every step waits on **RG**, the gig release. KB and KC touch different files and can run side by
side once KA is merged. KC is the largest deletion.

### Notes per step

**KA.** Three parts.

1. *The client and cache.* The seed cache is one JSON file under the state home. It is refreshed
   when the daemon starts and when the installed gig's version changes. Deleting it changes
   nothing but the first read. The process facts in `agent_registry.go` go, and
   `sessions.go:534` and `mux_process.go:99-115` read gig's `process`.
2. *Skill directories.* `agent_setup_operator_skill.go` asks `gig skills dirs`.
3. *Screen patterns.* `internal/promptscan/` and `internal/inject/` take their per-CLI patterns
   from the facts. The engines and their tests stay.

**KB.** Three parts.

1. *Chat lookup.* The three callers of `internal/transcript`:
   - `internal/sessions/sessions.go:567-577` asks, on every derive tick, whether a window's
     conversation exists. This is the hot path of the step: see the open decision.
   - `api/operator.go:782,905,918` renders a transcript path into an operator prompt, on a
     request.
   - `cmd/rk/context_facts.go:61` stamps the path into a saved context.
2. *Resume and fork.* A window is resumable when the CLI its pane ran has `can.resume`. The pane's
   command name is matched to a CLI through `process` in gig's facts. The snapshot records the
   command name, as it does today, and never the chat id.
3. *Launcher cleanup.* The hardcoded launchers, the opening-prompt rule and the prefix tables.

**KC.** Two parts.

1. *Hooks.* `xk agent setup` becomes: run `gig events install --by hexokit -- xk agent hook …`
   with the per-CLI placeholders, then install the tmux shim and the GUI pointer as today.
   - `xk agent hook` gains flags for the facts it used to look up (the chat id field, the
     mid-turn start source, agy's two rules) and accepts gig's moment names beside today's state
     words. The rest of `agent_registry.go` goes.
   - A hook line written by an older `xk` passes only `--agent <provider> <state>`. It keeps
     working by reading the missing facts from the seed cache file, with no gig run.
   - The behavior from PR #1270 (other tools' handlers survive install and removal) is gig's
     contract after this step. Its tests move to gig with the installers.
2. *Closing docs and the guard.*
   - `docs/specs/cli-layering.md` gains gig as a third layer: rk owns the tmux substrate, fab owns
     choreography, gig owns agent CLI facts.
   - Constitution III ("Wrap, Don't Reinvent") names gig beside fab-kit.
   - `docs/site/agent-hooks.md` keeps what a hook writes and links to gig for what each CLI
     supports.
   - A test fails when an agent CLI's name appears as a string literal in non-test Go outside a
     short allowlist, so the tables cannot grow back unnoticed. `internal/codexstate` and
     `internal/codexstatus` are on that allowlist while they stay.

---

## Open decisions

Resolved at each step's intake. Each has a recommendation, which stands unless the user says
otherwise.

| Step | Decision | Recommendation |
|---|---|---|
| KA, KB | Whether gig becomes required. Today `xk riff` falls back to a hardcoded Claude launcher when gig is missing | Required for anything that starts or inspects an agent. Without gig those commands stop with an install hint. The shll suite installs both, and the toolkit's install-composition standard asks for a runtime probe and a hint, not a private fallback |
| KA | When the facts cache is refreshed while the daemon runs | At daemon start, when gig's version changes, and from a "refresh" action on Settings > Agents. A user who edits a CLI definition by hand uses the action or restarts |
| KB | How the derive tick learns that a conversation exists without running gig each tick | Cache per chat reference in memory: a found path is kept for the life of the daemon, a miss is retried after 30 seconds. A chat's path does not change once it exists |
| KC | How entries installed under the old `run-kit` mark are handed to gig | gig's `--adopt run-kit` flag (the gig plan's GC decision). If gig does not get the flag, KC keeps hexokit's uninstaller for one release and runs it before `gig events install` |

## Parked

- **Codex live state.** `internal/codexstate/`, `internal/codexstatus/` and
  `internal/tmux/agent_codex.go` (568 lines) read what a Codex agent is doing from its own files
  and socket. They move when gig gets `gig chat state`, which the gig plan parks because the read
  runs when a waiting Codex pane is looked at and gig would be executed there.
- **`xk context` to gig.** The gig plan parks handoff notes. If they move, `xk context` becomes a
  thin wrapper that passes the pane's agent and chat reference to gig, or is removed.
- **Context usage.** The reading proposed in PR #1258 is per-CLI transcript parsing. It should be
  `gig chat usage`, called from hexokit, and not a parser in this repo. PR #1258 belongs to
  another author; this plan does not touch it.
- **`xk operator --workers <provider>`** (`cmd/rk/operator.go:648-650`) sets `FAB_AGENT_WORKERS`.
  It predates presets and likely duplicates what a gig preset decides. Check with fab-kit before
  removing it.

## Non-goals

- No change to what a hook writes, to the `@rk_pane_agent_*` options or to how the UI shows agent
  state.
- No gig change. Anything gig is missing goes back to the gig plan.
- No move of tmux work into gig. gig's constitution forbids it knowing about tmux or HexoKit.
