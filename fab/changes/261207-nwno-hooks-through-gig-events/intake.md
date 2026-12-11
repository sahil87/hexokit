# Intake: Hooks through gig events (step KC)

**Change**: 261207-nwno-hooks-through-gig-events
**Created**: 2026-12-07

## Origin

> Execute step KC (Hooks through gig: xk agent setup calls gig events, installers deleted, doctor reads gig events status, closing docs and the regrowth guard) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-05-slim-xk-onto-gig.md. Read the whole plan first (Decisions and Rules bind you), then implement only the KC notes. Also read the gig plan's Reference at /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md. gig v0.5.3 is released and installed.

One-shot `/fab-new` invocation. The base branch is `261206-2f3x-agent-cli-facts-from-gig` (step KA, not yet merged to `main`), so KC builds on KA's `internal/gigfacts` client, seed cache and store.

Sources, in order of authority:

- hexokit plan `fab/plans/sahil/26-12-05-slim-xk-onto-gig.md` (main checkout). Its **Rules 1–8** and the **KC open decision** bind this change. KC's notes: two parts — (1) hooks, (2) closing docs and the guard.
- gig plan `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md`, § "Reference: the contracts" → **Events**.
- gig's memory for what actually shipped: `/home/sahil/code/sahil87/gig/docs/memory/resolution/lifecycle-events.md` (moment vocabulary, placeholders, installed-command shape, installers, `events.d` record, status semantics, and the Design Decision **"No `--adopt` flag; hexokit removes its own old entries"**).
- KA's intake `fab/changes/261206-2f3x-agent-cli-facts-from-gig/intake.md` for the `gigfacts` package KC extends.

Scope is **KC only**. KB (chats, resume/fork, launchers, `internal/transcript/`, prefix tables, the fork button) is out of scope and runs in parallel; KC touches different files except the regrowth guard's allowlist (see Part 2c).

## Why

`cmd/rk/agent_setup.go`, `agent_setup_markers.go` and `agent_setup_ownership.go` (~2,700 lines with `agent_registry.go`, plus ~3,800 lines of tests) are hexokit's private copy of "where each agent CLI keeps its hook config, what format it uses, which native event means what, and what its payload looks like". gig v0.5.3 now owns exactly that (`events:` on every definition; `gig events install|rm|status|ls`), including the behavior hexokit merged in PR #1270 (another tool's handlers survive install and removal). Keeping hexokit's copy means two installers that drift, a hexokit release for every new agent CLI or vendor event change, and a doctor check that re-implements per-CLI config parsing.

After KC:

- `xk agent setup` asks gig to install `xk agent hook` for every moment of every installed CLI; hexokit writes no agent CLI config itself except to remove entries an older `xk` wrote (one release, see the open decision).
- `xk agent hook` takes its per-CLI payload facts as flags written into the hook line at install time — gig is never run on a hook fire (Rule 1).
- `agent_registry.go` is gone; no table of agent CLIs remains in hexokit's hook path.
- `xk doctor` reads `gig events status --json` instead of parsing seven config formats.
- The specs, constitution and site docs say that gig is the third layer, and a test stops the CLI tables from growing back.

Rejected (by the plan, not reopened): running gig on a hook fire (Rule 1); keeping the installers "for one release" beyond the hand-over the open decision allows (Rule 4); a silent fallback to hexokit's installers when gig is missing or too old (Rule 3).

## What Changes

Paths are under `app/backend/` unless stated. Two parts, built in this order (Rule 7); each part's tests are written and committed first.

### Part 1 — Hooks through gig

#### 1a. The installed hook line

`xk agent setup` runs, through the one gig client (Rule 2 — a new function in `internal/gigfacts`, built on `gigsettings.Exec`; no second place builds a gig argv):

```
gig events install --by hexokit --json -- <rk> agent hook --agent {cli} --chat-field={chat_field} --mid-turn-sources={mid_turn_sources} --idle-field={idle_field} {moment}
```

- `--by hexokit` is the tool name; gig marks every entry `gig-events:hexokit` and records the argv in `~/.config/gig/events.d/hexokit.yaml`.
- The placeholders are gig's (`{cli}`, `{moment}`, `{chat_field}`, `{mid_turn_sources}` comma-joined, `{idle_field}`); gig substitutes them per CLI and moment at install time. A placeholder with no value becomes the empty string. The `--flag={placeholder}` form is used so an empty value stays attached to its flag (`--idle-field=`), never a dangling positional.
- `<rk>` (argv[0]) is a single absolute path, because gig's argv runs as one command (no shell `||` chain). It is the rk-owned **launcher** `selfpath.LauncherFor(home)` (`~/.local/share/rk/bin/run-kit`, targeting the resolved Cellar binary) when setup's launcher-pointer step reports it rk-owned; otherwise the stable brew-prefix path from `resolveRkPath()`. Both are still validated by `validateHookPath`. Precedent: code-bridge's `RK_BIN` uses the launcher alone for the same upgrade window (`docs/memory/run-kit/code-bridge.md`; the stable symlink dangles for the whole brew install phase, the launcher only between cleanup and the daemon's re-point at `rk serve` start).
- gig builds the actual entry: `/bin/sh -c '( <quoted argv> ) >/dev/null 2>&1; exit 0' gig-events:hexokit`, and for agy `printf "%s\n" '{}'` instead of `exit 0` (agy's `reply`). This replaces hexokit's two wrapper builders: the never-fail tail, the absolute `/bin/sh`, output discarding and agy's `{}` reply are gig's contract now. The `$TMUX_PANE` shell short-circuit is dropped; `runAgentHook` already returns on an empty `TMUX_PANE` (one extra process spawn per fire outside tmux, accepted).
- The tmux shim, the GUI launcher pointer and display block, the gig context hook and the operator skill are installed exactly as today (they are not agent CLI facts).

#### 1b. `xk agent hook` — flags and moment names

The hook writer (`cmd/rk/agent_hook.go`) gains three flags and accepts gig's moment names beside today's tokens. The never-fail machinery (ArbitraryArgs, unknown-flag whitelist, SetFlagErrorFunc → nil, RunE always nil, both the `agent hook` family member and the permanent hidden `agent-hook` alias) is unchanged.

| Flag | Meaning | Replaces |
|---|---|---|
| `--chat-field <name>` | the payload field holding the chat id | `agentRuntime.sessionIDField` and the fixed `session_id`/`sessionId`/`conversationId` struct fields |
| `--mid-turn-sources <a,b>` | SessionStart `source` values that fire mid-turn; the boot idle write is withheld for them | `agentRuntime.compactSource` / `hookSourceCompact` |
| `--idle-field <name>` | when non-empty, an idle write requires `payload[<name>] == true` (agy's `fullyIdle`) | `agentRuntime.idleRequiresFullyIdle` |

agy's other rule (`needsJSONOutput`) is gone entirely — gig's `reply` emits `{}`.

The payload is decoded once into a generic object (bounded read and TTY guard unchanged) so the chat field and idle field are looked up by name; the fields `codexstate` needs stay typed.

**Token mapping** (positional argument). Today's tokens keep their meaning; gig's moments map onto them:

| Positional | Writes |
|---|---|
| `active`, `waiting`, `idle` (today) | unchanged |
| `stamp` (today) | unchanged: session stamp + boot idle write unless the source is mid-turn |
| `session_start` | as `stamp` |
| `turn_start`, `tool_start`, `tool_end` | as `active` |
| `waiting` | as `waiting` |
| `idle`, `session_end` | as `idle` |
| anything else | silent no-op |

The moment→token mapping is a closed set (Code Quality: a named type with constants and a `Parse` function, an `//exhaustive:enforce` switch). Consequences of gig's mappings, accepted (they describe the CLIs, not a hexokit policy): Claude now also reports `PostToolUse` → active (leaves `waiting` after an approval), `StopFailure` → idle and `SessionEnd` → idle; Copilot and Kimi gain `postToolUse`/`PostToolUse` → active and session-end → idle; Kimi gains `Interrupt`/`StopFailure` → idle. The options written and their value schema are unchanged (plan non-goal).

**Fact resolution per fire** (no gig run, ever):

1. A flag that is **present** (`cmd.Flags().Changed`), even with an empty value, is authoritative — the line was written by `gig events install`.
2. A flag that is **absent** means the line was written by an older `xk` (`--agent <provider> <state>` only, the gen-3/gen-4 wrappers). The missing fact is read from the seed cache (`gigfacts.ReadCache()`): the CLI's `events.payload`. `gigfacts.CLI` gains `Events{Payload{ChatField string; MidTurnSources []string; IdleField string}}` decoded from `gig clis --json --full`, and the cache format version is bumped (`cacheVersion` 1 → 2) so a KA-era cache without `events` is refetched instead of trusted.
3. No flag and no cache entry: the state write still proceeds, the session stamp is skipped (no known chat field), and the stamp token's boot idle write is withheld (fail-safe, matching today's "unparseable payload withholds it"). The cache exists wherever `xk agent setup` (which calls `gigfacts.Load`) or the daemon has run.

**`--agent`** carries gig's CLI name. A comm name on a hand-written line (`kimi-code`) still canonicalizes to the CLI name through the cache (`LookupComm`), as KA does today. The provider allowlist (`registeredProvider`, `agentRuntimes`) goes: any token matching gig's name grammar `^[a-z][a-z0-9-]*$` is accepted and stamped as the `@rk_pane_agent_session` prefix. The flag's help text stops listing providers. The process walk keeps KA's comm/host rule from the cache (`processFactsFor` moves into `agent_hook.go`).

**Codex.** `codexHookState` (parked `internal/codexstate`) still runs for Codex. Its CLI name literal moves into `internal/codexstate` as an exported constant so `agent_hook.go` carries no CLI literal; codexstate receives the mapped token, and its own `"compact"` check stays (parked, allowlisted).

`agent_registry.go` is deleted. `agentBinaryOnPath`, `agentBinary`, `agentBinaryOnPathFn`, `providerBinary`, `providerRuntime`, `agentRuntimeForName`, `cachedCLI`, `lookupFactsCLI` and the hook-runtime methods go; what the hook writer still needs (cache lookups) lives in `agent_hook.go`. gig decides which CLIs are installed, so setup's per-binary PATH gate goes too.

#### 1c. The hand-over from `run-kit` entries (the KC open decision)

gig shipped **no `--adopt` flag** (gig's Constitution IV; recorded in gig's `lifecycle-events.md` Design Decisions: "hexokit removes its own old entries"). So the plan's fallback applies: **KC keeps hexokit's uninstaller for one release and runs it before `gig events install`.**

- New file `cmd/rk/agent_setup_legacy.go` holds only the removal half, with a header comment saying it is deleted one release after this change: the legacy target table (each old provider's config path and installer kind, as `agentRegistry` has them today: the three nested-JSON settings files, agy's named `run-kit` key, `$COPILOT_HOME/hooks/run-kit.json`, the kimi `config.toml` marker block, `~/.config/opencode/plugins/run-kit.js`), the ownership recognizers (`agent_setup_ownership.go`'s `rkHookGeneration` family, kept because they regenerate old wrapper strings to prove ownership, plus `markerFileOwned` and the kimi block markers), and the removal functions (`unmergeHooks`, `unmergeNamedHook`, owned-file removal, `removeMarkerBlock`). The legacy rk-display skill cleanup (`removeLegacySkill`) moves here too unless its one-release window has already elapsed, in which case it is deleted (check its introducing release in `git log` at apply).
- Install path: legacy removal (all targets, ungated on PATH), then `gig events install`. Uninstall path: legacy removal, then `gig events rm --by hexokit`.
- Deleted outright: every install builder — `mergeHooks`, `rkHookEntry`, `mergeNamedHook`, `agyNamedHookEntry`, `copilotHooks`/`copilotHooksFile`, `kimiHooks`/`kimiHooksBlock` body, `opencodePluginFile`, the event→state rows of `agentRegistry`, `postInstallNote` (gig prints each CLI's `note`), `renderHooksSummary`'s install half, `agentStateHookCommandJSON`'s install use. Whatever the recognizers still need to regenerate an old wrapper stays in the legacy file, renamed `legacy…`.
- PR #1270's contract (other tools' handlers survive) is gig's now; its install-side tests are deleted with the installers (gig carries equivalents). The removal-side tests that prove a foreign handler survives legacy removal stay with the legacy file.

#### 1d. Consent, dry-run and output

The hooks step keeps setup's consent model (`consent{yes, dryRun, stdinIsTTY}`, Toolkit Principles 1/5/9):

1. Preview: compute the legacy removals (in memory) and run `gig events install --by hexokit --dry-run --json -- …` (uninstall: `gig events rm --by hexokit --dry-run --json`).
2. If gig reports every CLI `unchanged`/`absent` and there is nothing legacy to remove → one chatter line ("agent hooks already installed — nothing to do") and no prompt.
3. Otherwise show a per-CLI summary on the data channel for the prompt and `--dry-run` (chatter under `--yes`): CLI, path, gig's action (`would-write`/`would-remove`), the moments it writes, and each legacy file to clean. Never print a config file's contents (gig's rule; hexokit's legacy preview shows only its own entries, as today's `--dry-run` JSON diff of the whole settings file is replaced by an entries-only summary).
4. On consent: write the legacy removals, then run the real `gig events install|rm --json`. Report each CLI's result and print gig's `note` per written CLI (chatter). `--dry-run` writes nothing.
5. A CLI gig reports `failed` is reported with gig's reason on stderr; the remaining setup steps (shim, GUI pointer, context hook, operator skill) still run, and `xk agent setup` exits non-zero at the end. gig's exit 1 with a valid envelope is data, not a transport error — the client parses stdout on exit 1 (`gigsettings.Exec` already returns stdout with the error).
6. gig missing or older than the floor: install stops with KA's error (`gig is required for <what>: install it with shll install (brew install sahil87/tap/gig)`) before writing anything. Uninstall without gig still runs the legacy removal (file-only) and then reports that gig-installed entries need gig to remove.

The gig call timeout for `events install`/`rm` is longer than the 5 s default (it rewrites up to seven files); use a named constant (e.g. 30 s).

#### 1e. `xk doctor` reads `gig events status`

`agentHooksCheck` (`cmd/rk/doctor.go:1291-1480` region: `agentHooksCheck`, `agentHooksStatus`, `jsonHooksStatus`, `markerFileHooksStatus`, `markerBlockHooksStatus`, `checkHookPaths`, `hookRkPaths`) is replaced by a check over `gig events status --json` (rows `{cli, tool, path, present, current, runnable, detail}`; exit 1 with a valid envelope when a row is stale or dangling — parsed, not treated as failure to run):

| Situation | Row |
|---|---|
| gig missing or too old | the `agent hooks` row is skipped-OK with a note naming the gig row (one cause, one failure — KA's gig row already fails) |
| a `hexokit` row present and not current (stale), or not runnable (dangling), or an error row (unreadable/malformed config, `..` path, conflict) attributed to hexokit or `*` | **FAIL**, hint names the CLI and path and says `re-run xk agent setup` (dangling: the hook's `xk` path no longer resolves) |
| legacy `run-kit` entries still present (found by the kept recognizers, file reads only) | **FAIL**: `<n> entries from an older xk in <path> — re-run xk agent setup to hand them to gig` (one release, with the legacy remover) |
| recorded, an installed CLI has `present: false` | OK with `WARNING: <cli> installed without hooks — run xk agent setup` |
| all hexokit rows current | OK, note `installed via gig: <cli list>; writes @rk_pane_agent_state + legacy name` |
| no hexokit rows and no record | OK, note `not installed (optional — install with xk agent setup)` |

Pure over an injected status reader in the existing check style so tests never depend on the host. The `onPath`/`agentBinaryOnPath` dependency goes.

#### 1f. What stays

- `xk agent hook` and its permanent `agent-hook` alias (cli-layering rule 3); every hook line already on users' machines keeps working.
- The `@rk_pane_agent_*` options, their value schema, the comm-validated pid walk, `internal/codexstate`/`codexstatus` (parked).
- `xk agent setup`'s name, flags (`--uninstall`, `--yes`, `--dry-run`, `--quiet`) and its non-hook steps.

#### 1g. Tests (Rule 5)

- `internal/testutil/gig.go`'s `GigStub` answers `events install|rm [--dry-run] --json` and `events status --json` with the shapes recorded below (including exit 1 + envelope for a stale status and a `failed` install row), and records argv so tests assert the exact install argv (placeholders verbatim).
- `xk agent hook`: every moment maps to its token; flags beat the cache; absent flags read the cache; no flags and no cache withhold the stamp boot write and skip the session stamp; `--chat-field=sessionId`/`conversationId` stamp from those fields; `--idle-field=fullyIdle` gates idle; `--mid-turn-sources=compact` withholds the boot write for `source=compact`; old `--agent claude stamp` lines behave as today; unknown moment no-ops; never-fail on every malformed invocation.
- Setup: install runs legacy removal before gig install; uninstall runs legacy removal and `gig events rm`; `--dry-run` passes `--dry-run` to gig and writes nothing; nothing-to-do path prints no prompt; non-TTY without `--yes` refuses; a gig `failed` row makes setup exit non-zero after the other steps ran; gig missing refuses install before any write; launcher vs stable argv[0].
- Legacy removal: existing removal tests kept (foreign handlers survive, marker-less files untouched, each generation recognized).
- Doctor: one table test per row in 1e.
- `gigfacts`: `events.payload` decodes; cache v1 is refused and refetched.
- e2e (`tests/e2e/_gig-stub.ts`): KC adds no HTTP route, so no change unless a spec drives `agent setup` (verify at plan time). `scripts/demo.sh`'s gig stub gains `events` answers if any demo runs `agent setup` or `doctor`.

#### 1h. Validation record (Rule 5)

Run 2026-12-07 against the installed gig (`gig --version` → `gig version v0.5.4`; `gig events` first shipped in **v0.5.3**, tag check `git tag --contains 367c086` → v0.5.3, v0.5.4, so KA's floor `v0.5.3` already covers KC — no floor change). Throwaway `HOME`/`XDG_*`, no real config touched; argv[0] was the stable path `/home/linuxbrew/.linuxbrew/bin/hexokit`.

`gig events install --by hexokit --json -- <rk> agent hook --agent '{cli}' '--chat-field={chat_field}' '--mid-turn-sources={mid_turn_sources}' '--idle-field={idle_field}' '{moment}'` → exit 0:

| CLI | action | installer | entries (moment → native event) |
|---|---|---|---|
| agy | written | named-json `~/.gemini/config/hooks.json` | session_start→SessionStart, turn_start→PreInvocation, idle→Stop (reply `{}`) |
| claude | written | nested-json `~/.claude/settings.json` | session_start→SessionStart, turn_start→UserPromptSubmit, tool_start→PreToolUse, tool_end→PostToolUse, waiting→Notification(`permission_prompt\|elicitation_dialog\|agent_needs_input`), idle→Notification(`idle_prompt`)/Stop/StopFailure, session_end→SessionEnd (9) |
| codex | written | nested-json `~/.codex/hooks.json` | session_start, turn_start, tool_start, tool_end, waiting→PermissionRequest, idle→Interrupt/Stop, session_end (8) |
| copilot | written | hook-file `~/.copilot/hooks/gig-hexokit.json` | 9 entries incl. waiting→permissionRequest + notification(`permission_prompt\|elicitation_dialog`), idle→notification(`agent_idle`)/agentStop |
| kimi | written | toml-block `~/.kimi-code/config.toml` | 9 entries, turn_start→TurnStarted, idle→Interrupt/Stop/StopFailure |
| opencode | written | opencode-plugin `~/.config/opencode/plugins/gig-hexokit.js` | session_start→session.created, turn_start→session.status(`busy`), waiting→permission.asked, idle→session.idle |
| gemini | skipped | — | `reason: not installed` |

Sample installed command (claude, session_start):

```
/bin/sh -c '( '\''/home/linuxbrew/.linuxbrew/bin/hexokit'\'' '\''agent'\'' '\''hook'\'' '\''--agent'\'' '\''claude'\'' '\''--chat-field=session_id'\'' '\''--mid-turn-sources=compact'\'' '\''--idle-field='\'' '\''session_start'\'' ) >/dev/null 2>&1; exit 0' gig-events:hexokit
```

Payload values substituted: claude/codex `session_id` + `compact`; gemini/kimi/opencode `session_id`; copilot `sessionId`; agy `conversationId` + idle field `fullyIdle`. The record `~/.config/gig/events.d/hexokit.yaml` held the argv with placeholders verbatim.

`gig events status --json` → exit 0, six rows `{cli, tool: hexokit, path, present: true, current: true, runnable: true, detail: ""}`. `gig events ls --json` → each installed CLI with its installer, `found: true`, `tools: [hexokit]`. `gig events rm --by hexokit --dry-run --json` → `would-remove` for the six, `absent` for gemini, exit 0.

Shell note for tests and demos: an unquoted `{moment}` before a redirection is eaten by zsh as a named-fd redirect; hexokit execs gig with an argv slice, so this matters only for hand-run commands and `.demo` files (quote the placeholders).

### Part 2 — Closing docs and the guard

#### 2a. Specs and constitution

- `docs/specs/cli-layering.md`: gig becomes the third layer — rk owns the tmux substrate, fab owns choreography, **gig owns agent CLI facts** (roles, start/resume/fork, chats, lifecycle events, skills dirs, screen facts). Title and model section updated from "Two Tools, Two Layers"; the delegation rules gain "rk asks gig for any per-CLI fact; it never keeps a table of agent CLIs"; `rk agent setup` is described as delegating hook placement to `gig events install --by hexokit`.
- `fab/project/constitution.md` Principle III ("Wrap, Don't Reinvent"): names gig beside fab-kit — agent CLI facts and hook installation MUST go through gig's commands via `internal/gigfacts`/`internal/gigsettings`; HexoKit SHALL NOT keep its own table of agent CLIs. Version 3.0.0 → **3.1.0** (a material expansion of a principle), Last Amended 2026-12-07.
- `docs/specs/agent-state.md` § "Per-Agent Event-Mapping Registry": replaced by the moment→token table (1b) and a pointer to gig for which native event is each moment; the `rk agent setup` description and the SessionStart-row text updated to `session_start`/`stamp`.

#### 2b. Site docs

`docs/site/agent-hooks.md` keeps what a hook writes (`@rk_pane_agent_state`, `@rk_pane_agent_session`), the Codex human-attention section (parked codexstate), honest gaps that are hexokit's, and the shared contract; it replaces the capability matrix (per-CLI verified versions, install targets, native events) with the moment→state table and a link to gig's "Supported agent CLIs" page (`gig/docs/site/clis.md` § Lifecycle events, published under shll.ai's gig section) and `gig events status` for what is installed. Checked against the toolkit standards governing docs/site (Constitution § Toolkit Standards).

#### 2c. The regrowth guard

A Go test (new package, e.g. `internal/agentnameguard`, beside `internal/exhaustiveguard`) parses every non-test `.go` file under `app/backend/` with `go/parser` and fails when a **string literal whose trimmed, lower-cased value equals an agent CLI name** appears outside the allowlist.

- **Names** come from KA's committed fixture of `gig clis --json --full` (`internal/gigfacts/testdata/clis-full.json`): every `name`, `process.binary` and `process.comm` entry (today `agy antigravity claude claude-code codex copilot gemini kimi kimi-code opencode`). The guard holds no list of its own.
- **Exact equality**, not substring: table rows (`provider: "claude"`, `case "claude", "codex"`) are what the guard exists to catch; prose in help text and import paths (`"rk/internal/codexstate"`) are not tables. Import specs are skipped.
- **Excluded trees**: `_test.go`, `internal/testutil/`, any `testdata/`, `internal/gigfacts/gigfactstest/`.
- **Allowlist**: per file (or directory) with a one-line reason. Expected at KC's base:
  - parked, permanent until `gig chat state`: `internal/codexstate/`, `internal/codexstatus/`, `internal/tmux/agent_codex.go`;
  - KB-owned, each with reason `removed by KB`: `internal/transcript/`, `internal/riff/riff.go`, `internal/riff/shell.go`, `internal/riff/gig.go`, `api/fork.go`, `cmd/rk/cron_respawn_session.go`, `internal/snapshot/restorable.go`;
  - one release: `cmd/rk/agent_setup_legacy.go` (reason: the run-kit hand-over).
  The exact list is whatever the guard finds at apply time after KC's deletions; anything else found is fixed, not allowlisted.
- **A stale allowlist entry fails too** (path missing, or no longer carrying a literal), so the list only shrinks: KB removes its own rows when it deletes those sites. Whichever of KB and KC merges second reconciles the allowlist.

## Affected Memory

- `run-kit/agent-state`: (modify) `rk agent setup` delegates hook placement to `gig events install --by hexokit`; the installed line shape and single argv[0] (launcher); `xk agent hook`'s three flags, moment names and token mapping, fact resolution (flag → cache → fail-safe); the run-kit hand-over (legacy remover for one release); the event-mapping registry section rewritten
- `run-kit/architecture/cli`: (modify) `xk agent setup` hooks step through gig (consent, dry-run, failure handling, gig required); `xk agent hook` flags; doctor's `agent hooks` row from `gig events status`
- `run-kit/architecture/backend-packages`: (modify) `agent_registry.go` removed; `gigfacts` gains the events client calls and `events.payload` in the cache (cache v2); `agent_setup_legacy.go`; the new name guard package
- `run-kit/build-and-release`: (modify) the upgrade-window paragraph: hooks now exec the launcher alone (gig's argv is single-command)
- `run-kit/code-bridge`: (modify) only where it cites "the hook wrapper's two-path design"
- `run-kit/architecture/testing`: (modify) the regrowth guard and its allowlist rules
- `run-kit/toolkit-standards`: (modify) only if it restates the agent setup surface

## Impact

- **Go**: `cmd/rk/agent_setup.go` (hooks step rewritten; registry table and builders removed), `agent_setup_markers.go` and `agent_setup_ownership.go` (removal half moves to `agent_setup_legacy.go`, rest deleted), `agent_registry.go` (deleted), `agent_hook.go` (flags, moments, cache facts), `agent_hook_codex.go`, `doctor.go` (hook check), `internal/gigfacts` (events calls, `events.payload`, cache v2), `internal/codexstate` (exported CLI-name constant), new guard package.
- **Tests**: `agent_setup_test.go` (3,064 lines) and `agent_setup_markers_test.go` mostly deleted with the installers, removal tests kept; `agent_hook_test.go`, `doctor_test.go`, `internal/testutil/gig.go`, `gigfacts` tests updated.
- **Docs**: `docs/specs/cli-layering.md`, `docs/specs/agent-state.md`, `docs/site/agent-hooks.md`, `fab/project/constitution.md`, memory per Affected Memory.
- **Users**: re-running `xk agent setup` after upgrading moves their hooks from `run-kit` marks to `gig-events:hexokit` marks (copilot/opencode files are renamed `gig-hexokit.*`); Codex asks to re-trust the new hooks (gig prints its note). Old lines keep working until then.
- **PR evidence**: Rule 6 says `No evidence: internal refactor`, but `xk agent setup` and `xk doctor` print differently, and Constitution § PR Evidence requires Before/After CLI transcripts for changed command output. The constitution outranks the plan: carry a `just demo` CLI transcript (`app/backend/tests/demo/agent-setup-gig.demo`: `agent setup --dry-run` and the doctor `agent hooks` row, on the rig's stubbed gig), with the validation described.

## Open Questions

- None blocking. The KC open decision is resolved by gig's shipped behavior (no `--adopt`), triggering the plan's own fallback.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is KC only; base branch is KA's `261206-2f3x-agent-cli-facts-from-gig` | Explicit in the request; plan Rule 7 | S:95 R:90 A:95 D:95 |
| 2 | Certain | Keep hexokit's uninstaller for one release and run it before `gig events install` (and before `gig events rm` on uninstall) | Plan's KC open decision names this fallback; gig shipped no `--adopt` and recorded "hexokit removes its own old entries" | S:90 R:70 A:90 D:90 |
| 3 | Certain | No gig version floor change: `gig events` first shipped in v0.5.3, KA's floor | Verified with `git tag --contains` on gig's events commit | S:85 R:90 A:95 D:95 |
| 4 | Confident | Installed argv: `<rk> agent hook --agent {cli} --chat-field={chat_field} --mid-turn-sources={mid_turn_sources} --idle-field={idle_field} {moment}` | Plan names the flags' facts; gig's placeholders verified live; `--flag=` keeps empty values attached | S:75 R:60 A:85 D:75 |
| 5 | Confident | argv[0] is the rk-owned launcher when setup reports it owned, else the stable path | gig's argv is single-command, losing the two-path shell fallback; the launcher has the smaller upgrade hole and is code-bridge's precedent | S:55 R:70 A:75 D:60 |
| 6 | Confident | gig moments map to today's tokens: session_start→stamp, turn_start/tool_start/tool_end→active, waiting→waiting, idle/session_end→idle; accept the extra native events gig maps | Plan: "accepts gig's moment names beside today's state words"; codex/gemini already map SessionEnd→idle; options and values unchanged | S:70 R:75 A:80 D:70 |
| 7 | Confident | Absent flag → seed cache `events.payload`; no flag and no cache → state write proceeds, session stamp skipped, boot idle write withheld; cache version bumped to 2 | Plan: old lines read missing facts from the seed cache with no gig run; fail-safe mirrors today's unparseable-payload rule | S:75 R:75 A:80 D:70 |
| 8 | Confident | Provider allowlist removed; any `--agent` token matching `^[a-z][a-z0-9-]*$` is accepted, comm names canonicalized via cache | "The rest of agent_registry.go goes"; gig's name grammar is the validation | S:65 R:75 A:75 D:65 |
| 9 | Confident | Setup keeps the consent model; preview via gig `--dry-run --json` plus legacy removals; a gig `failed` row is reported, other steps still run, exit non-zero at the end | Toolkit Principles 1/5/9 already implemented in setup; gig treats CLIs independently | S:60 R:75 A:75 D:65 |
| 10 | Confident | Doctor `agent hooks` row from `gig events status --json` per the 1e table, exit 1 parsed as data, skipped when gig is missing | Plan names the source; one cause one failure follows KA's gig row; status semantics from gig memory | S:75 R:80 A:80 D:70 |
| 11 | Confident | Regrowth guard: exact-equality string literals vs names from KA's gig fixture; per-file allowlist with reasons; stale entries fail; KB sites allowlisted as "removed by KB" | Plan: "string literal… outside a short allowlist"; exact match avoids help-text noise; KB runs in parallel | S:70 R:85 A:75 D:65 |
| 12 | Certain | Constitution III names gig; version 3.1.0 | Plan KC notes; minor bump for a material principle expansion | S:85 R:85 A:80 D:75 |
| 13 | Confident | Carry a `just demo` CLI transcript despite Rule 6's "No evidence" | Setup and doctor output change; Constitution § PR Evidence outranks the plan | S:55 R:85 A:75 D:60 |
| 14 | Confident | Codex's CLI-name literal moves into `internal/codexstate` as an exported constant | Keeps the hook writer literal-free; codexstate is parked and allowlisted | S:60 R:90 A:80 D:70 |
| 15 | Confident | `removeLegacySkill` moves to the legacy file unless its one-release window has elapsed, then it is deleted | Same lifetime rule as the hand-over; decided from git history at apply | S:50 R:85 A:70 D:60 |

15 assumptions (4 certain, 11 confident, 0 tentative, 0 unresolved).
