# Intake: Chats and launch from gig (step KB)

**Change**: 261207-0upn-chats-launch-from-gig
**Created**: 2026-12-07

## Origin

> Execute step KB (Chats and launch from gig: internal/transcript deleted, resume and fork from gig, fork button reads a capability, launchers and prefix tables removed) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-05-slim-xk-onto-gig.md. Read the whole plan first (Decisions and Rules bind you), then implement only the KB notes. Also read the gig plan's Reference at /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md. gig v0.5.3 is released and installed.
>
> After /fab-new creates the change, run `fab status set-base-branch <new-change> 261206-2f3x-agent-cli-facts-from-gig`.

One-shot `/fab-new` invocation. Sources:

- hexokit plan: `fab/plans/sahil/26-12-05-slim-xk-onto-gig.md` (main checkout). Its **Rules** (1–8), **Open decisions** and **KB notes** bind this change.
- gig plan: `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-05-agent-cli-facts-from-hexokit.md` § "Reference: the contracts" (definition keys `chat`, `start_prompt`, `can.fork`; § Chat commands).
- gig's own memory for exact semantics: `/home/sahil/code/sahil87/gig/docs/memory/resolution/agent-cli-definitions.md` § `chat` and `start_prompt`, `docs/memory/cli/commands.md` § `gig chat path` / `gig chat ls` / `gig who`, `docs/memory/cli/json-envelope.md`.
- KA (`261206-2f3x-agent-cli-facts-from-gig`, this change's base branch) built `internal/gigfacts` (client, seed cache, daemon store), `cmd/rk/gig_facts.go` (`loadGigFacts`, `applyGigFacts`, `installHint`), the fixture `internal/gigfacts/testdata/{clis-full.json,gig}`, and raised doctor's floor to `v0.5.3`. KB builds on those; read KA's `intake.md` and its code before planning.

Scope is **KB only**. KC (hook installers, `xk agent hook` flags, doctor's hook check, the payload half of `agent_registry.go`, closing docs, the regrowth guard) and the parked items (Codex live state, `xk context` to gig, context usage, `--workers`) are out of scope.

## Why

hexokit still holds three kinds of agent-CLI knowledge that gig now publishes:

1. **Where a chat is stored.** `internal/transcript/` (six adapters, ~826 lines of non-test Go plus ~800 of tests and fixtures) re-implements per-CLI path layouts that gig ports verbatim behind `gig chat path`.
2. **How to resume and fork.** `internal/riff/shell.go` builds `--resume <uuid>`, `--resume <uuid> --fork-session` and `codex fork <uuid>` by hand; `riff.go` allowlists `claude`/`codex`; and three sites (`api/closed.go`, `cmd/rk/cron_respawn_session.go`, `internal/snapshot/restorable.go`) hardcode Claude. gig now says, per CLI, `can.resume`/`can.fork` and the argv (`gig who --resume|--fork <cli>:<id>`): six of seven shipped CLIs can resume and two can fork, but hexokit resumes only Claude ("Claude-only by accident", gig plan Problem 3).
3. **How to launch.** A hardcoded `claude --dangerously-skip-permissions` floor when gig is missing, a Claude-only opening-prompt rule, and a codex `$` skill-prefix table in the fork fallback.

If this is not done, supporting a CLI's resume or opening prompt still needs a hexokit release, the transcript adapters drift from gig's readers, and a user without gig silently gets a Claude launcher they may not have.

Approach (plan, not reopened): callers ask gig through the one client; the derive tick never runs gig (Rule 1); old code is deleted in this change (Rule 4); a missing gig is one clear error, never a silent Claude fallback (Rule 3 and the "gig becomes required" open decision).

## What Changes

Paths are under `app/backend/` unless stated. Built in three parts, in this order (Rule 7); each part's tests are written and committed first.

### Facts KB adds to `internal/gigfacts` (prerequisite for all parts)

Extend the decoded subset of `gig clis --json --full` (unknown fields still ignored):

```go
type CLI struct {
    // … KA fields (Name, Installed, Process, Skills, Screen) …
    Can         Can    `json:"can"`
    Chat        Chat   `json:"chat"`
    StartPrompt string `json:"start_prompt"` // "", "argument" or "flag:<name>"
}
type Can  struct { Resume bool `json:"resume"`; Fork bool `json:"fork"` }
type Chat struct {
    ID     string     `json:"id"`     // RE2; gig wraps it as a full-string match
    Locate ChatLocate `json:"locate"`
}
type ChatLocate struct {
    Reader string   `json:"reader"` // agy, claude, codex, gemini, kimi
    Export []string `json:"export"` // opencode: an export argv (path is materialized, lives an hour)
}
```

Derived views (pure, unit-tested): `Facts.CLI(name) (CLI, bool)`, `Facts.CanResume(name)`, `Facts.CanFork(name)`, `Facts.Locates(name) (reader bool, export bool)`, and `Facts.ResumableComm(command string) bool` (the first word's basename resolves through `LookupComm` to a CLI with `can.resume`).

**Bump `cacheVersion` 1 → 2** in `internal/gigfacts/cache.go`, so a KA-era seed cache (which lacks `can`/`chat`/`start_prompt`) is refused and re-read instead of answering "can fork: false" until the next gig upgrade.

Move the install-hint sentence (`gig is required for %s: install it with shll install (brew install sahil87/tap/gig)`) from `cmd/rk/gig_facts.go` into `internal/gigfacts` as an exported `InstallHint(what string) string` so `internal/riff` can use the same sentence; `cmd/rk`'s `installHint` delegates.

### Part 1 — Chat lookup: `internal/transcript/` deleted, its three callers moved

#### 1a. The chat client and the locator cache (`internal/gigfacts`)

- `ChatPath(ctx, ref string) (ChatLocation, error)` runs `gig chat path <ref> --json` through the shared runner `gigsettings.Exec`, timeout `gigsettings.RefreshTimeout` (15 s — covers OpenCode's export, which hexokit bounded at 15 s). `ChatLocation` is `{Chat, CLI, ID, Path, Kind}` from the schema-1 `result`; `Kind` is a named type (`ChatKindFile`, `ChatKindExport`, `ParseChatKind`). Error classes:
  - gig missing → `gigsettings.ErrNotInstalled`;
  - exit 2 (malformed reference, unknown CLI, id failing `chat.id`) → `ErrInvalidChat`;
  - exit 1 → `ErrChatNotFound`. (gig also exits 1 for "cannot locate <cli> chats"; callers check `Facts.Locates` first so that case never reaches gig.)
  - wrong schema or undecodable → a plain error.
- Before any gig run, the reference must pass hexokit's **provider-agnostic floor** `^[a-z][a-z0-9-]*:[A-Za-z0-9_-]{1,128}$` (Constitution I: nothing path-, glob- or shell-bearing reaches an argv); otherwise `ErrInvalidChat`. gig then enforces each CLI's own `chat.id` grammar.
- **`ChatLocator`** — the in-memory cache the daemon holds (the KB open decision on the derive tick, recommendation adopted), one per daemon, beside KA's facts store:
  - `Path(ctx, ref)` (request paths): a cached `kind: file` path answers with no gig run; otherwise runs `ChatPath` synchronously. A `file` result is cached **for the life of the daemon** (a chat's file does not move once it exists). An `export` result is **never cached** (gig's export file is valid for one hour). A not-found result records the miss time.
  - `Available(ref) bool` (the derive tick — never blocks, never runs gig on the caller's goroutine):
    - CLI with no `chat.locate` (copilot) → `false`;
    - CLI whose locate is `export` (opencode) → `true` iff the CLI is `installed` and the id matches its `chat.id` — today's cheap OpenCode `ConversationChecker` rule, now from facts, and the export never runs on the tick;
    - `reader` CLIs → a cached file path is `true`; otherwise schedule a background `ChatPath` (single-flight per ref, at most 4 in flight) and return `false` for now; a miss is not retried for **30 seconds**. The next derive picks up the result.
  - Facts refresh does not clear found paths (paths do not change); it does clear misses.

#### 1b. The three callers

| Caller | Today | After |
|---|---|---|
| `internal/sessions/sessions.go` `deriveConversationAvailable` (~l.553-577), on every derive tick | `transcript.Lookup` / `ConversationChecker` / `transcript.Path` | `locator.Available(provider + ":" + ref)`. The locator reaches `sessions` through a setter installed by the daemon (mirroring KA's engine setters); unset → `false`. Field name and JSON (`conversationAvailable,omitempty`) unchanged |
| `api/operator.go` — corpus rows (~l.863, one per window in one request) | `transcript.Path` per window | `locator.Path(ctx, ref)` per window: cached file paths cost nothing; an OpenCode window runs gig's export once per request, which is what it costs today |
| `api/operator.go` — `deliverOperatorRequest` (~l.990, l.1003) and `writeTranscriptError` (~l.1025), handler mapping (~l.1127) | `transcript.ErrNoAdapter` / `ErrInvalidRef` / `ErrTranscriptNotFound` | Check `Facts.Locates` first → 404 `gig cannot locate "<cli>" chats` (replaces "no adapter for provider"); then `locator.Path`; `ErrInvalidChat` → 404 "malformed agent session ref for this window"; `ErrChatNotFound` → 404 "transcript not found for session"; `ErrNotInstalled` → 500 with the install hint; other → 500 |
| `cmd/rk/context_facts.go:61` (`xk context save`, one-shot CLI — may run gig) | `transcript.FileBackedPath` (refuses materialized exports) | `gigfacts.ChatPath` under the existing `contextTranscriptTimeout`; stamp `facts.Transcript` only for `kind: file` (an export path expires in an hour and must not be saved into a durable note — today's behavior). A deadline still prints the skip note; gig missing prints `transcript path capture skipped: <install hint>` and the save proceeds (a context save must not fail on an optional fact) |

#### 1c. Deletions

- `internal/transcript/` entirely: `adapter.go`, `agy.go`, `claude.go`, `codex.go`, `gemini.go`, `kimi.go`, `opencode.go`, their tests, `file_backed_test.go` and `testdata/`.
- `cmd/rk/agent_codex_e2e_test.go` imports `transcript`; rework it to the fake gig or drop the transcript half of the test.
- `internal/sessions/sessions_test.go` `TestDeriveConversationAvailable` (~l.985-1030) is rewritten against a locator built on the fake gig.

#### 1d. The restore skill page

`docs/site/skill/restore.md` § 4 (l.~61-80, Claude's `~/.claude/sessions` and `~/.claude/projects` layout, `jq` over transcripts) and § "Before a planned update or restart" (l.~124-136) are rewritten on `gig chat ls --cwd <dir> --json` (rows `{chat, cli, id, path, cwd, modified, live}`; `live: true` means a running process still holds it — never resume those twice) and `gig chat path`. § 5's launch line `claude --dangerously-skip-permissions --resume <uuid>` becomes `gig start --resume <cli>:<id>` (the CLI that wrote the chat; `gig who --resume … --json` shows the argv first). The page keeps its "check on the box before relying on it" posture and never shows reading a transcript's content through gig (gig never prints content). Check the page against `shll standards` (it is under `docs/site/`).

### Part 2 — Resume and fork from gig

#### 2a. The riff seam (`internal/riff`)

- `Options` drops `ResumeSessionRef`, `ForkProvider` and `ResumePlain`; it gains:

  ```go
  Chat     string   // a chat reference "<cli>:<id>" (the pane's @rk_pane_agent_session, verbatim)
  ChatMode ChatMode // ChatResume or ChatFork; required when Chat is set
  ```

  `ChatMode` is a named type with constants and `ParseChatMode` (code-quality rule on closed sets).
- When `Chat` is set, `SpawnObserved`:
  1. checks the provider-agnostic reference floor (same regex as 1a) → `ValidationErr` before any subprocess;
  2. runs `gig who session --resume|--fork <chat> --json` in `RepoRoot` (no `--preset`: resume and fork still skip the preset ladder and stamp nothing, as today). Exit 1 ("<cli> cannot resume|fork a chat") or exit 2 (bad id, unknown CLI) → `ValidationErr` carrying gig's message; gig missing → the install-hint error (see Part 3);
  3. builds the launcher `gig start session --resume|--fork <chat> --` with `shellq.QuoteArgvBare` (the reference is bare-safe after the floor; the `--` keeps the task/skill positional working). `SkillPrefix`, `StartPrompt`, `Provider` (basename of `command.start[0]`) and `CLI` come from that `gig who` answer.
- Deleted: `sessionUUIDRe`, `forkLauncherCommand`, `resumeForkLauncher` (`shell.go:42-72`), the `ForkProvider` allowlist and the fallback agent with `SkillPrefix = "$"` for codex (`riff.go:359-386`), and the "older resume consumers carry Claude IDs" gate. The `EffectiveSpec` comment about the absent resume fields is updated.

#### 2b. Capability gates (Constitution X: derived server-side from facts the daemon holds)

The daemon's facts store (KA) is reachable from `api.Server` through a getter wired in `serve` (e.g. `SetGigFacts(func() gigfacts.Facts)`), nil-safe like the other optional wiring (no facts → nothing is resumable or forkable).

| Site | Today | After |
|---|---|---|
| `api/fork.go:184` | `src.Provider` must be `claude` or `codex`; ref must match the Claude UUID regex | `Facts.CanFork(src.Provider)`, else 404 `cannot fork a "<cli>" chat — <cli> cannot fork chats` (still distinct from the no-agent 404); ref must pass the floor, else 404 "malformed agent session ref for this window". `Spawn` gets `Chat: provider+":"+ref, ChatMode: ChatFork`. `forkSessionUUIDRe` and `forkProviderClaude` deleted |
| `api/closed.go:243` (Recently-closed "Resume agent") | provider must be `claude`; UUID regex; spawns in fork mode (`--resume <id> --fork-session`, "byte-for-byte the fork wiring") | `Facts.CanResume(rec.AgentProvider)`, else 404 `cannot resume a "<cli>" chat — <cli> cannot resume chats`; floor check. `ChatMode: ChatFork` when the CLI has `can.fork` (claude, codex — Claude's pre-change behavior; a fork cannot put two agents on one chat id), otherwise `ChatResume` (user decision 2026-12-07, revising the earlier plain-resume-for-all choice). Idempotence of closed-window and cron resume against duplicate agents is a separate change |
| `cmd/rk/cron_respawn_session.go:59` | `cronSessionResumeProvider = "claude"`; `cronSessionUUIDRe` | the record's provider must have `can.resume` in the facts the daemon holds, else the existing fail-silent `respawn-failed` escalation (message names the CLI); floor check replaces `cronSessionUUIDRe`. `ChatMode: ChatResume` (plain resume, as today: the entry targets this chat id, and a fork's fresh id would orphan it) |
| `internal/snapshot/restorable.go:59-64` (`OfferWindow.Resumable`) | `isClaudeCommand` (first word's basename is exactly `claude`) | any pane's recorded command resolves through `process` facts (`LookupComm`, the first word's basename) to a CLI with `can.resume`. `internal/snapshot` stays pure: a setter (`SetResumableCommand(func(string) bool)`) applied with the facts; unset → `false`. The snapshot keeps recording the command name and never the chat id. The JSON field and the restore report text (`was running: claude`) are unchanged |

Comments that justify the exact-cwd fork root by Claude's transcript layout stay true and stay (the handler does not branch on the CLI).

#### 2c. The fork button reads a capability (frontend)

- `sessions` derives `AgentCanFork` on `tmux.WindowInfo` (JSON `agentCanFork,omitempty`) from the window's rolled-up provider and the facts (same setter path as 1b; no gig run). Same rollup as `agentProvider`, so a window shows it exactly when the server would accept the fork.
- `app/frontend/src/types.ts` and `src/api/client.ts` gain `agentCanFork?: boolean`; `canForkWindow` (`src/components/sidebar/row-flyout-card.tsx:421-423`) becomes `win.agentCanFork === true`. The palette (`src/lib/palette/fork.ts`) already calls `canForkWindow`, so flyout/palette parity holds. Stale comments naming `agentProvider === "claude"` (`window-row.tsx:158`, `sidebar/index.tsx:191`, `types.ts:273-274`) are updated.
- With gig v0.5.3's facts the visible set is unchanged (claude and codex fork); a user definition that adds `chat.fork` makes the button appear with no hexokit release.

### Part 3 — Launcher cleanup

#### 3a. No hardcoded launchers; gig is required (open decision, recommendation adopted)

- Delete `DefaultLauncher` and `DefaultHeadlessLauncher` (`internal/riff/riff.go:58,62`), `defaultResolvedAgent` and `DefaultResolvedAgent()` (`internal/riff/gig.go:205-210`).
- `ResolveAgent`, `ResolveAgentOr`, `ResolveLauncher` return `(…, error)`; `ResolveHeadlessAgent` returns `(string, error)`. Errors:
  - gig missing → `errors.New(gigfacts.InstallHint("starting an agent"))` (wrapping `ErrGigMissing` so callers can `errors.Is`);
  - gig failing, timing out or answering malformed → an error naming the role and gig's message (no fallback);
  - a role whose CLI has no headless form (`can.run` false or no `command.run`) → an error naming the role.
  - The existing stale-preset retry (exit 1 with a preset → retry without it) stays.
- Callers and what they do with the error:

| Caller | Behavior on error |
|---|---|
| `riff.SpawnObserved` | returns it before any subprocess; `ExitPrecondition` class for gig missing (CLI exit 1), `ExitSubprocess` otherwise; API maps via `riffStatusForError` (500 with the message) |
| `cmd/rk/riff.go:393` | exits non-zero with the message; help text at `riff.go:79` and `:99` stops promising the `claude --dangerously-skip-permissions` default and says gig is required |
| `cmd/rk/tutorial.go:120,183` | exits non-zero with the hint; help at `tutorial.go:74` updated |
| `cmd/rk/operator.go:520-541` `resolveOperatorAgent` / `operatorResolveAgentFn` | lookup deadline or gig error fails `xk operator` with the message instead of a Claude default |
| `internal/autopilot/spawn.go:24` `resolveAgentFn` | the autopilot spawn fails with the error (surfaced the way autopilot surfaces other spawn failures) |
| `internal/operatorloop/runner.go:38` `resolveLauncherFn` | that loop run fails with the error recorded; no Claude headless floor |

#### 3b. The opening-prompt rule reads `start_prompt`

- `gigResult` decodes `start_prompt`; `ResolvedAgent` and `EffectiveSpec` carry a named type `StartPrompt` (`StartPromptNone`, `StartPromptArgument`, `StartPromptFlag` + flag name; `ParseStartPrompt`). A flag name must match `^--?[A-Za-z0-9][A-Za-z0-9-]*$`, else it parses as none.
- `taskDeliveryMode(startPrompt, task)` (`internal/riff/deliver.go:37-46`) replaces the `provider == "claude"` test:
  - `argument` → positional: `<launcher> '<task>'` (today's Claude composition);
  - `flag:<name>` → positional with the flag: `<launcher> <name> '<task>'`;
  - none → typed post-boot delivery (today's non-Claude path, unchanged).
- `taskPaneShellString` / `buildSkillShellString` compose the flag form; the launcher already ends with gig's `--`, so the flag and the task reach the agent.
- Visible effect with gig v0.5.3: **codex** (`argument`), **agy** (`flag:--prompt-interactive`), **copilot** (`flag:--interactive`) and **opencode** (`flag:--prompt`) move from typed delivery to the launch argv; kimi and gemini stay typed; claude unchanged. The plan traces `cmd/rk/tutorial.go`'s `SkillPaneCommand` caller and switches it to the same rule.

#### 3c. Skill-prefix tables

- The codex `$` fallback in `riff.go:373-376` goes with 2a (the resume/fork `gig who` answer carries `skill_prefix`).
- `cmd/rk/operator.go:544-552` (`operatorKickoff`) already renders with `agent.SkillPrefix` from gig after KA; the plan verifies no per-provider prefix literal remains (`grep '"\$"'` in non-test Go must find none outside `internal/testutil`).

### Tests (Rule 5)

- `internal/gigfacts/testdata/gig` (KA's fixture script) and `internal/testutil/gig.go` (`GigStub`) answer `chat path <ref> --json` (found / exit 1 / exit 2 / an `export` row) and `who <role> --resume|--fork <ref> --json` (argv ending in the resume/fork args, `skill_prefix`, `start_prompt`, `chat`; exit 1 for a CLI without the capability) with the shapes recorded below.
- New `gigfacts` tests: decode of `can`/`chat`/`start_prompt`; `CanResume`/`CanFork`/`ResumableComm`; `ChatPath` error mapping; the floor regex; `ChatLocator` (file cached forever, export never cached, miss retried after 30 s with an injected clock, single-flight, `Available` never blocks); cache version 2 refuses a version-1 file.
- riff tests: launcher strings for resume/fork per CLI from the stub; capability refusal is a validation error before any subprocess; floor refusal; `StartPrompt` composition (argument, flag, none); every `ResolveAgent*` error path (missing gig → hint, malformed, no headless form).
- api tests: fork/closed gates by capability (a `kimi` window → fork 404, closed resume accepted; `gemini` → both 404), floor 404, the operator 404/500 mapping.
- cron respawn tests: a `kimi` record respawns; a `gemini` record escalates naming the CLI.
- snapshot tests: `Resumable` for `claude`, `/path/codex --x`, `kimi-code` (comm), not for `gemini` or `vim`.
- Frontend: `canForkWindow` unit test on `agentCanFork`; palette fork entry parity test.
- `tests/e2e/_gig-stub.ts` and the e2e/demo rig gig (KA's mechanism) gain the `who --resume|--fork` and `chat path` answers where a spec needs them.

### PR evidence (Rule 6, Constitution § PR Evidence)

KB changes what a user can do and needs `just demo` recordings, desktop and mobile:

- **Web**: (a) Recently-closed **Resume agent** for a non-Claude CLI that can resume (e.g. codex or kimi) — Before: 404 toast; After: the agent reopens on its chat; (b) a fresh riff spawn with a task on **codex** — Before: typed after boot; After: on the launch argv; (c) the fork action present for a claude/codex window and absent for a kimi window (unchanged set, now from `agentCanFork`). Real agents where correctness depends on the CLI (the `riff-gig-start.demo.ts` precedent); list scenarios, agents and any blocked coverage.
- **CLI**: `app/backend/tests/demo/<name>.demo` — `rk riff` (and `rk tutorial` if practical) with no gig on PATH: Before falls back to Claude; After exits 1 with the install hint.

### Validation record (Rule 5: the changed calls run once against the released gig)

Run 2026-12-07 against the installed gig (`gig version v0.5.4`; v0.5.3 already carries GA, GB and GC — `chat`, `who --resume/--fork` — so doctor's `v0.5.3` floor from KA stays). Facts under a throwaway `HOME` (`gig clis --json --full`, shipped definitions only):

| CLI | installed | can.resume | can.fork | chat.locate | chat.resume | chat.fork | start_prompt | skill_prefix |
|---|---|---|---|---|---|---|---|---|
| agy | yes | true | false | reader agy | `--conversation {id}` | — | `flag:--prompt-interactive` | `/` |
| claude | yes | true | true | reader claude (+ live) | `--resume {id}` | `--resume {id} --fork-session` | `argument` | `/` |
| codex | yes | true | true | reader codex | `resume {id}` | `fork {id}` | `argument` | `$` |
| copilot | yes | true | false | — | `--resume={id}` | — | `flag:--interactive` | `/` |
| gemini | no | false | false | reader gemini | — | — | — | `/` |
| kimi | yes | true | false | reader kimi | `--session {id}` | — | — | `/` |
| opencode | yes | true | false | export `opencode session export --sanitize -- {id}` | `--session {id}` | — | `flag:--prompt` | `/` |

`chat.id` grammars: claude and gemini lowercase UUID; agy, codex, copilot UUID any case; kimi `session_<lowercase UUID>`; opencode `ses_<12 hex><14 alnum>` — all inside hexokit's floor `[A-Za-z0-9_-]{1,128}`. KA's committed fixture `internal/gigfacts/testdata/clis-full.json` already carries these `can`/`chat`/`start_prompt` values.

Calls (real HOME; paths and ids only, no chat content was read):

```
gig chat ls --limit 3 --json            → schema 1; rows {chat, cli, id, path, cwd, modified, live};
                                           warnings: "skipping opencode: its chats are exported, not listed"
gig chat path claude:<real id> --json   → schema 1; result keys chat, cli, id, kind, path; kind "file"; exit 0
gig chat path claude:00000000-…-000000000000  → "chat … not found", exit 1
gig chat path claude:../etc             → "invalid chat id", exit 2
gig chat path copilot:<uuid>            → "gig cannot locate copilot chats", exit 1
gig who --fork kimi:session_<uuid> --json   → "kimi cannot fork a chat (no chat.fork in its definition)", exit 1
gig who --resume gemini:<uuid> --json   → "gemini cannot resume a chat (no chat.resume in its definition)", exit 1
gig who --resume claude:x --cli codex   → "--cli codex conflicts with the chat's CLI claude", exit 2
gig who worker --resume claude:<uuid> --json
   → cli claude; command.start [claude --permission-mode bypassPermissions -n <dir> --model … --effort high --resume <uuid>];
     chat "claude:<uuid>"; skill_prefix "/"; start_prompt "argument"; can.resume/fork true
gig who --fork codex:<uuid> --json      → command.start […codex flags… fork <uuid>]; skill_prefix "$"; start_prompt "argument"
gig who --resume kimi:session_<uuid> --json → command.start [kimi --auto --session session_<uuid>]; no start_prompt
```

`gig start --help` confirms `--resume`/`--fork` on `start` with the same checks; gig never checks that the chat exists.

## Affected Memory

- `run-kit/rk-riff`: (modify) resume/fork seam is `Options.Chat` + `ChatMode` through `gig who|start --resume|--fork`; no hardcoded launchers, gig required; opening-prompt rule from `start_prompt` (argument / flag / typed); prefix fallback removed
- `run-kit/api-and-sockets`: (modify) fork and closed-resume gates read `can.fork`/`can.resume`; the reference floor replaces the UUID regex; new 404 messages; operator transcript errors via gig
- `run-kit/agent-send`: (modify) `internal/transcript` sections replaced by gig's chat locator (`gigfacts.ChatPath`, `ChatLocator`)
- `run-kit/agent-state`: (modify) transcript-reading consumers now go through the chat locator
- `run-kit/tmux-sessions`: (modify) `conversationAvailable` derived from the locator cache (async, 30 s miss retry); new `agentCanFork` window field
- `run-kit/layout-snapshots`: (modify) `Resumable` from process facts + `can.resume`; closed-window resume for any resumable CLI
- `run-kit/cron`: (modify) session respawn gated on `can.resume`, not Claude
- `run-kit/ui/status-signals`: (modify) fork affordance gated on `agentCanFork`
- `run-kit/ui/keyboard-and-palette`: (modify) palette fork entry gating wording
- `run-kit/architecture/backend-packages`: (modify) `internal/transcript` removed; `gigfacts` gains chat facts, `ChatPath`, `ChatLocator`, `InstallHint`; riff resolver signatures return errors
- `run-kit/architecture/cli`: (modify) `rk riff`, `rk tutorial`, `rk operator` require gig (no Claude fallback); `xk context save` transcript via `gig chat path`
- `_shared/removed-domains`: (modify) only if its `internal/transcript` pointer needs a note that the package is gone

## Impact

- **Go**: `internal/gigfacts` (facts, cache version, chat client, locator, hint); `internal/riff/{riff,gig,shell,deliver}.go`; `internal/sessions/sessions.go`; `internal/snapshot/restorable.go`; `api/{fork,closed,operator,router}.go` and the `serve` wiring; `cmd/rk/{context_facts,cron_respawn_session,riff,tutorial,operator,gig_facts}.go`; `internal/autopilot/spawn.go`; `internal/operatorloop/runner.go`; `internal/transcript/` deleted.
- **Frontend**: `src/types.ts`, `src/api/client.ts`, `src/components/sidebar/row-flyout-card.tsx` (+ comments in `window-row.tsx`, `sidebar/index.tsx`), tests.
- **Specs/docs**: `docs/specs/agent-messaging.md` (its `internal/transcript` mention), `docs/specs/api.md` where it states fork/closed-resume gates, `docs/site/skill/restore.md`, CLI help for `riff`/`tutorial`; toolkit standards check for help and `docs/site/` changes.
- **Dependencies**: gig ≥ v0.5.3 (unchanged floor). No new Go module.
- **Line count**: about −1,000 lines of non-test Go (transcript 826, resume/fork ~150, launchers/prefix ~60), plus their tests and fixtures; the locator adds back ~200.

## Open Questions

None. The closed-window resume mode was decided by the user (assumption 19, revised 2026-12-07).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is KB's three parts only; KC and parked items untouched | User: "implement only the KB notes"; plan Rule 7 | S:95 R:85 A:95 D:95 |
| 2 | Certain | `internal/transcript/` deleted with its tests and fixtures in this change | Plan table and Rule 4 | S:95 R:70 A:95 D:95 |
| 3 | Certain | gig is required for starting an agent: hardcoded Claude launchers deleted, resolvers return errors with the install hint | Plan open decision (KA, KB) recommendation, user did not object; Rule 3 | S:85 R:65 A:85 D:85 |
| 4 | Certain | Base branch is KA (`261206-2f3x-agent-cli-facts-from-gig`); KB reuses KA's client, store, fixture and setters | User instruction; plan "Depends on KA" | S:95 R:90 A:95 D:95 |
| 5 | Confident | Derive tick uses an in-memory locator: file paths cached for daemon life, misses retried after 30 s, lookups run off the tick (single-flight, ≤4 in flight); exports never run on the tick | Plan open decision recommendation plus Rule 1 ("not on the session derive tick") | S:75 R:80 A:75 D:70 |
| 6 | Confident | OpenCode (export locate) availability = installed + id matches `chat.id`, from facts, no export | Preserves today's cheap `ConversationChecker` rule; running an export per window would be a hot-path cost | S:70 R:85 A:80 D:70 |
| 7 | Confident | Request paths (operator) run `gig chat path` synchronously through the locator; export paths never cached | Plan: operator lookup is "on a request"; gig's export lives one hour | S:75 R:85 A:80 D:70 |
| 8 | Confident | `xk context save` stamps only `kind: file` paths and does not fail when gig is missing | Today's `FileBackedPath` refuses materialized exports; a note must not hold an expiring path | S:70 R:85 A:80 D:75 |
| 9 | Confident | Riff resume/fork goes through `Options.Chat` + named `ChatMode`; launcher is `gig start session --resume|--fork <chat> --` after a `gig who … --json` preflight | Plan: "launch argv comes from gig who --resume or --fork"; hexokit already launches through `gig start` so gig names the session from the pane's cwd | S:75 R:75 A:80 D:70 |
| 10 | Confident | A provider-agnostic reference floor `^[a-z][a-z0-9-]*:[A-Za-z0-9_-]{1,128}$` replaces the three Claude UUID regexes; gig enforces each CLI's `chat.id` | Constitution I needs a local guard before argv composition; per-CLI grammars (kimi `session_`, opencode `ses_`) are gig's | S:70 R:80 A:80 D:70 |
| 11 | Confident | Fork, closed-resume, cron-respawn and snapshot gates read `can.fork`/`can.resume` from the facts the daemon holds; no gig run per request | Plan KB note 2; facts already in memory since KA | S:80 R:80 A:85 D:80 |
| 12 | Confident | Fork button reads a new `agentCanFork` window field derived server-side | Plan: "Reads a capability the server sends with the window"; Constitution X (derivation server-side) | S:80 R:85 A:80 D:75 |
| 13 | Confident | Snapshot `Resumable` maps the recorded command's basename through `process` facts to `can.resume`; snapshot stays pure via a setter | Plan KB note 2 wording; KA's setter pattern | S:80 R:85 A:80 D:80 |
| 14 | Confident | Opening prompt: `argument` → positional, `flag:<name>` → `<name> '<task>'` positional, none → typed; codex, agy, copilot, opencode move to positional | Plan: "Reads start_prompt from gig who --json"; gig's values verified on the installed CLIs | S:75 R:80 A:75 D:70 |
| 15 | Confident | `gigfacts` cache version bumped to 2 | A KA-era cache lacks `can`/`chat` and would be trusted until the next gig upgrade | S:70 R:90 A:85 D:80 |
| 16 | Confident | Install-hint sentence moves into `gigfacts.InstallHint` so riff and cmd/rk share one sentence | Rule 2 spirit (one place); avoids a second copy of the hint | S:65 R:90 A:80 D:70 |
| 17 | Confident | `ChatPath` uses `gigsettings.RefreshTimeout` (15 s) | OpenCode's export needs the 15 s hexokit used; 5 s would fail it | S:65 R:90 A:80 D:70 |
| 18 | Confident | PR evidence: web demos (closed resume for a non-Claude CLI, codex positional task, fork gating) and a CLI transcript for `rk riff` without gig | Rule 6 and Constitution § PR Evidence | S:75 R:85 A:80 D:75 |
| 19 | Certain | Recently-closed "Resume agent" forks for CLIs with `can.fork` (claude, codex) and plain-resumes for resume-only CLIs; resume idempotence (closed-window and cron) is a separate change | Asked twice — user first chose plain resume for all; after three review cycles showed duplicate-agent safety needs its own change, user chose fork-where-possible and KB-only scope (2026-12-07) | S:95 R:80 A:90 D:95 |

19 assumptions (5 certain, 14 confident, 0 tentative, 0 unresolved).
