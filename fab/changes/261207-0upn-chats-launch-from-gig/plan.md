# Plan: Chats and launch from gig (step KB)

**Change**: 261207-0upn-chats-launch-from-gig
**Intake**: `intake.md`

## Requirements

### gigfacts: Chat and capability facts

#### R1: Decode `can`, `chat`, `start_prompt` and expose derived views
`internal/gigfacts` SHALL extend its decoded subset of `gig clis --json --full` with `Can` (`resume`, `fork`), `Chat` (`id` RE2 pattern, `locate` `{reader | export}`) and `StartPrompt` (raw `""` / `argument` / `flag:<name>` string), unknown fields still ignored, and SHALL expose pure derived views: `Facts.CLI(name) (CLI, bool)`, `Facts.CanResume(name) bool`, `Facts.CanFork(name) bool`, `Facts.Locates(name) (reader, export bool)`, and `Facts.ResumableComm(command string) bool` (the first word's basename resolves through `LookupComm` to a CLI with `can.resume`).

- **GIVEN** the committed v0.5.3 fixture `internal/gigfacts/testdata/clis-full.json`
- **WHEN** the facts are decoded and the views queried
- **THEN** claude/codex report `CanFork` true, kimi/codex/claude/agy/copilot/opencode report `CanResume` true, gemini reports neither; copilot's `Locates` is (false, false), opencode's is (false, true), claude's is (true, false); `ResumableComm("kimi-code --auto")` is true (comm alias) and `ResumableComm("vim")` is false

#### R2: Seed-cache version bump
`internal/gigfacts/cache.go` SHALL bump `cacheVersion` from 1 to 2, so a KA-era seed cache (whose rows lack `can`/`chat`/`start_prompt`) is refused and re-read through gig instead of answering capability questions as false until the next gig upgrade.

- **GIVEN** a seed cache written with `"cache": 1`
- **WHEN** `LoadCache` reads it
- **THEN** it fails with `ErrCacheUnusable`, and `Load` falls through to a gig read

#### R3: One exported install hint
The install-hint sentence SHALL live in `internal/gigfacts` as exported `InstallHint(what string) string`; `cmd/rk/gig_facts.go`'s `installHint` SHALL delegate to it so riff and cmd/rk share one sentence.

- **GIVEN** `gigfacts.InstallHint("starting an agent")`
- **WHEN** rendered
- **THEN** it is byte-identical to `cmd/rk`'s current `installHint("starting an agent")`

### gigfacts: The chat client

#### R4: `ChatPath` with the provider-agnostic reference floor
`internal/gigfacts` SHALL provide `ChatPath(ctx, ref string) (ChatLocation, error)` running `gig chat path <ref> --json` through the shared runner `gigsettings.Exec` with timeout `gigsettings.RefreshTimeout` (15 s — covers OpenCode's export). `ChatLocation` is `{Chat, CLI, ID, Path, Kind}`; `Kind` is a named type (`ChatKindFile`, `ChatKindExport`, `ParseChatKind`). Before any gig run the reference MUST pass hexokit's provider-agnostic floor `^[a-z][a-z0-9-]*:[A-Za-z0-9_-]{1,128}$` (Constitution I: nothing path-, glob- or shell-bearing reaches an argv), else `ErrInvalidChat`; the floor is exported (`ValidChatRef`) for the API/riff/cron gates. Error classes: gig missing → `gigsettings.ErrNotInstalled`; exit 2 (malformed reference, unknown CLI, id failing `chat.id`) → `ErrInvalidChat`; exit 1 → `ErrChatNotFound` (callers check `Facts.Locates` first so gig's "cannot locate" exit 1 never reaches this path); wrong schema or undecodable output → a plain error.

- **GIVEN** the fake gig answering `chat path claude:<uuid> --json` with `{chat, cli, id, kind:"file", path}`
- **WHEN** `ChatPath` runs
- **THEN** it returns the decoded location with `Kind == ChatKindFile`
- **GIVEN** refs `claude:../etc`, `claude:` and `claude:<200-char id>`
- **WHEN** `ChatPath` is called
- **THEN** each fails the floor and returns `ErrInvalidChat` with no gig run
- **GIVEN** the fake gig exiting 2 and exiting 1 respectively
- **WHEN** `ChatPath` is called
- **THEN** exit 2 maps to `ErrInvalidChat` and exit 1 maps to `ErrChatNotFound`

### gigfacts: The chat locator

#### R5: The daemon's in-memory locator
`internal/gigfacts` SHALL provide `ChatLocator`, one per daemon, holding a facts getter (never a copied `Facts` value):

- `Path(ctx, ref) (ChatLocation, error)` (request paths): a cached `kind: file` result answers with no gig run; otherwise `ChatPath` runs synchronously. A `file` result is cached for the life of the daemon; an `export` result is never cached (gig's export file is valid one hour).
- `Available(ref) bool` (the derive tick — never blocks, never runs gig on the caller's goroutine): a CLI with no `chat.locate` (copilot) → false; an `export` CLI (opencode) → true iff the CLI is `installed` and the id matches its `chat.id` grammar (compiled as a full-string match, gig's wrapping rule); a `reader` CLI → a cached file path is true, otherwise a background `ChatPath` is scheduled (single-flight per ref, at most 4 in flight) and false is returned for now. A miss is not retried for 30 seconds. A ref failing the floor is false.
- `FactsRefreshed()` clears misses but never found paths; the facts themselves are read through the getter so a refresh reaches the locator with no second wiring.
- The locator takes an injected clock so the 30-second miss rule and single-flight limits are unit-testable without sleeps.

- **GIVEN** a reader ref resolved once through `Path`
- **WHEN** `Available` is called repeatedly
- **THEN** it answers true from the cache with zero further gig runs, and a facts refresh keeps the cached path
- **GIVEN** a ref whose background lookup missed
- **WHEN** `Available` is called again within 30 s
- **THEN** it stays false and schedules no second gig run
- **GIVEN** more than 4 distinct uncached reader refs
- **WHEN** `Available` is called for each in one tick
- **THEN** at most 4 background lookups are in flight and every call returns immediately
- **GIVEN** an opencode ref
- **WHEN** `Available` is called
- **THEN** it answers from facts alone (installed + id grammar) and never runs the export

### sessions: Window derivations

#### R6: `conversationAvailable` and `agentCanFork` from the locator and facts
`internal/sessions/sessions.go`'s `deriveConversationAvailable` SHALL ask `locator.Available(provider + ":" + ref)` instead of `internal/transcript`, reached through a setter installed by the daemon (unset → false); the field name and JSON (`conversationAvailable,omitempty`) are unchanged. `sessions` SHALL additionally derive `AgentCanFork` on `tmux.WindowInfo` (JSON `agentCanFork,omitempty`) from the window's rolled-up provider and the facts (same rollup as `agentProvider`, so a window shows the flag exactly when the server would accept the fork), through a facts seam that is also unset-safe (no facts → nothing forkable).

- **GIVEN** a window whose provider is `kimi` with a resolvable chat, on a daemon with facts and a wired locator
- **WHEN** the session is derived
- **THEN** `ConversationAvailable` is true and `AgentCanFork` is false
- **GIVEN** an unwired locator or facts seam (tests, a CLI-verb process)
- **WHEN** the derivations run
- **THEN** both are false, never an error

### api: Operator transcript paths

#### R7: Operator corpus and subject transcripts through the locator
`api/operator.go`'s corpus rows (one per window per request) SHALL resolve each window's transcript path via `locator.Path(ctx, provider+":"+ref)` (a cached file path costs nothing; an OpenCode window runs gig's export once per request, as today); `deliverOperatorRequest` and `writeTranscriptError` SHALL map the new error vocabulary: a provider whose `Facts.Locates` is (false, false) → 404 `gig cannot locate "<cli>" chats` (replacing "no adapter for provider"); `ErrInvalidChat` → 404 "malformed agent session ref for this window"; `ErrChatNotFound` → 404 "transcript not found for session"; `gigsettings.ErrNotInstalled` → 500 carrying the install hint; any other error → 500. A capability-based 404 (`gig cannot locate`) SHALL require facts from a successful read: while the daemon holds no usable facts, the last facts-load error is kept and the transcript path answers 500 with it (the install hint when gig is missing, gig's failure otherwise). Field names and JSON are unchanged; best-effort fills still degrade to path-less rows.

- **GIVEN** a subject window on `gemini` (facts say no locate capability)
- **WHEN** a template requiring the transcript runs
- **THEN** the response is 404 `gig cannot locate "gemini" chats` and gig is never run
- **GIVEN** a subject window on `kimi` whose chat gig cannot find
- **WHEN** the request runs
- **THEN** the response is 404 "transcript not found for session"

### CLI: `xk context save`

#### R8: Transcript stamp via `gig chat path`
`cmd/rk/context_facts.go` SHALL replace `transcript.FileBackedPath` with `gigfacts.ChatPath` under the existing `contextTranscriptTimeout`, stamping `facts.Transcript` only for `kind: file` (an export path expires in an hour and must not be saved into a durable note — today's behavior). A deadline still prints the skip note; a missing gig prints `transcript path capture skipped: <install hint>` and the save proceeds (a context save must not fail on an optional fact).

- **GIVEN** an opencode session ref
- **WHEN** `xk context save` runs in its pane
- **THEN** no transcript path is stamped (export kind) and the save succeeds
- **GIVEN** no gig on PATH
- **WHEN** `xk context save` runs
- **THEN** the note prints the install hint and the save still succeeds

### Deletion: `internal/transcript/`

#### R9: The transcript package is gone
`app/backend/internal/transcript/` SHALL be deleted entirely (adapters, tests, fixtures), and no non-test Go outside it SHALL import it. Its four importers are moved by R6, R7, R8 and the `agent_codex_e2e_test.go` rework; `TestDeriveConversationAvailable` is rewritten against a locator built on the fake gig.

- **GIVEN** the tree after the change
- **WHEN** `grep -r 'internal/transcript' app/backend` runs over non-test Go
- **THEN** only deletions remain: the directory does not exist and nothing imports it

### riff: The chat seam

#### R10: Resume and fork through gig
`internal/riff`'s `Options` SHALL drop `ResumeSessionRef`, `ForkProvider` and `ResumePlain` and gain `Chat string` (a chat reference `"<cli>:<id>"`) and `ChatMode ChatMode` (named type, constants `ChatResume`/`ChatFork`, `ParseChatMode`; required when `Chat` is set). When `Chat` is set, `SpawnObserved` SHALL: (1) check the provider-agnostic floor (R4's shared `ValidChatRef`) → `ValidationErr` before any subprocess; (2) run `gig who session --resume|--fork <chat> --json` in `RepoRoot` with no `--preset` (resume and fork skip the preset ladder and stamp no agent preset, as today); exit 1 or exit 2 → `ValidationErr` carrying gig's message; gig missing → the R16 install-hint error; (3) build the launcher `gig start session --resume|--fork <chat> --` with `shellq.QuoteArgvBare` (the reference is bare-safe after the floor; the trailing `--` keeps the task/skill positional working), taking `SkillPrefix`, `StartPrompt`, `Provider` (basename of `command.start[0]`) and `CLI` from that `gig who` answer. Deleted in the same change: `sessionUUIDRe`, `forkLauncherCommand`, `resumeForkLauncher`, the `ForkProvider` allowlist, the fallback agent with codex `SkillPrefix = "$"`, and the "older resume consumers carry Claude IDs" gate; the `EffectiveSpec` comment about the absent resume fields is updated.

- **GIVEN** `Options{Chat: "codex:<uuid>", ChatMode: ChatFork, …}` against the fake gig
- **WHEN** `SpawnObserved` runs
- **THEN** the pane shell string is built on `gig start session --fork codex:<uuid> --` (bare-quoted), the codex `$` prefix is taken from the `gig who` answer, and no `gig who` preset retry runs
- **GIVEN** `Chat: "kimi:session_<uuid>", ChatMode: ChatFork` (kimi cannot fork)
- **WHEN** `SpawnObserved` runs against the fake gig's exit 1
- **THEN** a `ValidationErr` carrying gig's message is returned before any subprocess
- **GIVEN** `Chat: "claude:../etc"` (floor failure)
- **WHEN** `SpawnObserved` runs
- **THEN** a `ValidationErr` is returned with no gig run and no subprocess

### api & cmd: Capability gates

#### R11: The fork gate reads `can.fork`
`api/fork.go` SHALL gate on `Facts.CanFork(src.Provider)` — reachable from `api.Server` through a `SetGigFacts(func() gigfacts.Facts)` getter wired in `serve` (nil-safe like the other optional wiring: no facts → nothing forkable) — returning 404 `cannot fork a "<cli>" chat — <cli> cannot fork chats` otherwise (still distinct from the no-agent 404); the ref must pass the floor, else 404 "malformed agent session ref for this window". `Spawn` receives `Chat: provider+":"+ref, ChatMode: ChatFork`. `forkSessionUUIDRe` and `forkProviderClaude` are deleted.

- **GIVEN** a `kimi` window with a reconciled session
- **WHEN** the fork endpoint is called
- **THEN** the response is 404 naming kimi and its missing capability, and the engine is never invoked
- **GIVEN** a `codex` window with a well-formed ref
- **WHEN** the fork endpoint is called
- **THEN** the engine receives `Chat: "codex:<ref>", ChatMode: ChatFork`

#### R12: Closed-window resume forks where the CLI can, else resumes
`api/closed.go` SHALL gate on `Facts.CanResume(rec.AgentProvider)` (every CLI that can fork can also resume), else 404 `cannot resume a "<cli>" chat — <cli> cannot resume chats`; the ref must pass the floor. The mode is `ChatFork` when `Facts.CanFork(rec.AgentProvider)` (claude, codex — Claude's pre-change behavior, and a fork can never put two agents on one chat id), otherwise `ChatResume` (user decision 2026-12-07, superseding intake assumption 19's plain-resume-for-all). The handler otherwise keeps its pre-change flow (reopen placeholder → spawn → re-stamp the record's `@rk_win_*` set → kill the placeholder directly → drop the record); idempotence of closed-window and cron resume against duplicate agents is out of scope here and belongs to a separate change.

- **GIVEN** a closed record on `gemini`
- **WHEN** the resume endpoint is called
- **THEN** the response is 404 naming gemini
- **GIVEN** a closed record on `claude` or `codex`
- **WHEN** the resume endpoint is called
- **THEN** the spawn carries `Chat: "<cli>:<ref>", ChatMode: ChatFork`
- **GIVEN** a closed record on `kimi` (resumable, cannot fork)
- **WHEN** the resume endpoint is called
- **THEN** the spawn carries `Chat: "kimi:<ref>", ChatMode: ChatResume` and succeeds

#### R13: Cron session respawn reads `can.resume`
`cmd/rk/cron_respawn_session.go` SHALL replace `cronSessionResumeProvider` and `cronSessionUUIDRe` with: the record's provider must have `can.resume` in the facts the daemon holds (`gigFactsStore`), else the existing fail-silent `respawn-failed` escalation whose message names the CLI; the ref must pass the floor; the spawn carries `ChatMode: ChatResume` (plain resume, as today — the entry targets this chat id, and a fork's fresh id would orphan it).

- **GIVEN** a `kimi` session-target fire with a matching closed record
- **WHEN** the respawn runs
- **THEN** it spawns through `Chat: "kimi:<ref>", ChatMode: ChatResume` and delivers the payload
- **GIVEN** a `gemini` record
- **WHEN** the respawn runs
- **THEN** the escalation notify names gemini and the outcome is `respawn-failed`, nothing created

#### R14: Snapshot `Resumable` from process facts
`internal/snapshot/restorable.go` SHALL replace `isClaudeCommand` with a setter-applied predicate: any pane's recorded command resolves through `process` facts (`LookupComm` on the first word's basename) to a CLI with `can.resume`. `internal/snapshot` stays pure — `SetResumableCommand(func(string) bool)`, unset → false — applied by the daemon with the facts (gigfacts' `ResumableComm`). The JSON field and the restore report text (`was running: claude`) are unchanged.

- **GIVEN** facts applied and commands `claude`, `/path/codex --x`, `kimi-code`
- **WHEN** offers are built
- **THEN** each marks the window `Resumable`
- **GIVEN** commands `gemini` or `vim`, or no setter applied
- **WHEN** offers are built
- **THEN** the window is not `Resumable`

### Frontend: The fork button reads a capability

#### R15: `agentCanFork` end to end
`app/frontend/src/types.ts` and `src/api/client.ts` SHALL gain `agentCanFork?: boolean`; `canForkWindow` (`src/components/sidebar/row-flyout-card.tsx`) SHALL become `win.agentCanFork === true`; the palette (`src/lib/palette/fork.ts`) keeps parity through the same predicate; stale comments naming `agentProvider === "claude"` (`window-row.tsx` ~l.158, `sidebar/index.tsx` ~l.191, `types.ts` ~l.273) are updated. With gig v0.5.3's facts the visible set is unchanged (claude and codex fork); a user definition that adds `chat.fork` makes the button appear with no hexokit release.

- **GIVEN** a window carrying `agentCanFork: true`
- **WHEN** the flyout and palette render
- **THEN** both offer the fork actions
- **GIVEN** a window with `agentProvider: "codex"` but no `agentCanFork` (a stubbed or stale payload)
- **WHEN** the flyout renders
- **THEN** no fork affordance appears — the capability, not the provider name, gates

### riff: gig is required (launcher cleanup)

#### R16: No hardcoded launchers; resolvers return errors
`internal/riff` SHALL delete `DefaultLauncher` and `DefaultHeadlessLauncher` (`riff.go`), `defaultResolvedAgent` and `DefaultResolvedAgent()` (`gig.go`). `ResolveAgent`, `ResolveAgentOr`, `ResolveLauncher` SHALL return `(…, error)` and `ResolveHeadlessAgent` `(string, error)` with this taxonomy: gig missing → an error whose text is `gigfacts.InstallHint("starting an agent")` wrapping `ErrGigMissing` (so callers can `errors.Is`); gig failing, timing out or answering malformed → an error naming the role and gig's message (no fallback); a role whose CLI has no headless form (`can.run` false or no `command.run`) → an error naming the role. The existing stale-preset retry (exit 1 with a preset → retry without it) stays. Callers: `riff.SpawnObserved` returns the error before any subprocess — `ExitPrecondition` class for gig missing (CLI exit 1), `ExitSubprocess` otherwise, the API mapping via `riffStatusForError` (500 with the message); `cmd/rk/riff.go` exits non-zero with the message and its help text (`:79`, `:99`) stops promising the Claude default and says gig is required; `cmd/rk/tutorial.go` exits non-zero with the hint (help at `:74` updated); `cmd/rk/operator.go`'s `resolveOperatorAgent`/`operatorResolveAgentFn` fails `xk operator` with the message instead of a Claude default; `internal/autopilot/spawn.go`'s `resolveAgentFn` fails the spawn with the error (surfaced the way autopilot surfaces other spawn failures); `internal/operatorloop/runner.go`'s `resolveLauncherFn` fails that loop run with the error recorded — no Claude headless floor anywhere.

- **GIVEN** no gig on PATH
- **WHEN** `rk riff --skill /x` runs (an agent spawn)
- **THEN** it exits non-zero with the install hint and creates nothing; a command-only riff (`--cmd` panes) still works
- **GIVEN** gig present but a role whose CLI has no headless form
- **WHEN** the operator loop resolves its launcher
- **THEN** that run is recorded failed with an error naming the role, and no `claude -p` floor runs
- **GIVEN** `grep -rn 'dangerously-skip-permissions' app/backend` over non-test Go after the change
- **WHEN** it runs
- **THEN** no hardcoded launcher constant remains in `internal/riff`

### riff: The opening-prompt rule reads `start_prompt`

#### R17: Delivery mode from `start_prompt`
`internal/riff`'s `gigResult` SHALL decode `start_prompt`; `ResolvedAgent` and `EffectiveSpec` SHALL carry a named type `StartPrompt` (`StartPromptNone`, `StartPromptArgument`, `StartPromptFlag` + flag name; `ParseStartPrompt`), a flag name matching `^--?[A-Za-z0-9][A-Za-z0-9-]*$` else it parses as none. `taskDeliveryMode(startPrompt, task)` (`deliver.go`) SHALL replace the `provider == "claude"` test: `argument` → positional (`<launcher> '<task>'`, today's Claude composition); `flag:<name>` → positional with the flag (`<launcher> <name> '<task>'`); none → typed post-boot delivery (today's non-Claude path, unchanged). `taskPaneShellString`/`buildSkillShellString` compose the flag form; the launcher already ends with gig's `--`, so the flag and the task reach the agent. `cmd/rk/tutorial.go`'s `SkillPaneCommand` caller switches to the same rule. Visible effect with gig v0.5.3: codex (`argument`), agy (`flag:--prompt-interactive`), copilot (`flag:--interactive`) and opencode (`flag:--prompt`) move from typed delivery to the launch argv; kimi and gemini stay typed; claude unchanged.

- **GIVEN** a codex spawn with a task
- **WHEN** the pane shell string is composed
- **THEN** the task rides the launcher argv positionally and no typed delivery is scheduled
- **GIVEN** a kimi spawn with a task
- **WHEN** composition runs
- **THEN** the pane is bare and the task is typed post-boot (unchanged)
- **GIVEN** an agy spawn with a task
- **WHEN** composition runs
- **THEN** the argv carries `--prompt-interactive '<task>'`

#### R18: Skill-prefix tables gone
The codex `$` fallback goes with R10 (the resume/fork `gig who` answer carries `skill_prefix`); `cmd/rk/operator.go`'s `operatorKickoff` already renders with `agent.SkillPrefix`. No per-provider prefix literal SHALL remain: `grep -rn '"\$"'` over non-test Go finds nothing outside `internal/testutil`.

- **GIVEN** the tree after the change
- **WHEN** the grep runs
- **THEN** no provider-prefix literal remains in production Go

### Docs, help and standards

#### R19: Docs move with the code
`docs/site/skill/restore.md` § 4 (Claude's `~/.claude/sessions` / `~/.claude/projects` layout, `jq` over transcripts) and § "Before a planned update or restart" SHALL be rewritten on `gig chat ls --cwd <dir> --json` (rows `{chat, cli, id, path, cwd, modified, live}`; `live: true` means a running process still holds it — never resume those twice) and `gig chat path`; § 5's launch line `claude --dangerously-skip-permissions --resume <uuid>` becomes `gig start --resume <cli>:<id>` (the CLI that wrote the chat; `gig who --resume … --json` shows the argv first). The page keeps its "check on the box before relying on it" posture and never shows reading a transcript's content through gig (gig never prints content). CLI help for `rk riff` / `rk tutorial` states gig is required. `docs/specs/*` lines that restate the moved behavior are updated: `docs/specs/agent-messaging.md` (its `internal/transcript` mention), `docs/specs/agent-state.md` (adapter-era reader wording), `docs/specs/cron.md` (the `claude -p` launcher and `claude --resume` respawn lines), `docs/specs/api.md` where it restates fork/closed-resume/operator-transcript behavior. `docs/site/` and help changes are checked against `shll standards` (`readme-extraction`, `help-dump`). `docs/memory/` is NOT touched (hydrate owns it).

- **GIVEN** the rewritten restore page
- **WHEN** checked against `shll standards readme-extraction`
- **THEN** every link/image rule holds (closure, absolute externals) and no command mentioned contradicts the binary's help

### Tests, rigs and demo assets

#### R20: The fake gig answers the new commands; tests run through just
The fakes SHALL answer the new commands: `internal/testutil/gig.go` (`GigStub`) and `internal/gigfacts/testdata/gig` gain `chat path <ref> --json` (found / exit 1 / exit 2 / an `export` row) and `who <role> --resume|--fork <ref> --json` (argv ending in the resume/fork args, `skill_prefix`, `start_prompt`, `chat`; exit 1 for a CLI without the capability); `tests/e2e/_gig-stub.ts` and the e2e/demo rig gig gain the answers where a spec needs them; `scripts/demo.sh`'s rig gig keeps the isolation probe contract. New tests cover: gigfacts decode/views (R1), cache version 2 (R2), `ChatPath` mapping and floor (R4), `ChatLocator` behavior with an injected clock (R5), sessions derivations (R6), operator mapping (R7), context facts (R8), riff launcher strings and refusals (R10, R17), every `ResolveAgent*` error path (R16), api fork/closed gates (R11, R12), cron respawn (R13), snapshot `Resumable` (R14), and frontend `canForkWindow`/palette parity (R15). All test runs go through `just` recipes (`just lint`, `just test-backend`, `cd app/frontend && npx tsc --noEmit`, `VITEST_MAX_WORKERS=3 just test-frontend`, `just pw test <name>` / `just test-e2e "<filter>"`), never `go test`/`pnpm test`/`playwright` directly; tests run gig only through the fakes, never the host's gig. The PR-evidence assets are added (recordings run at ship time): the CLI demo list `app/backend/tests/demo/riff-gig-required.demo` (`rk riff` with no gig on PATH) and a web demo spec under `app/frontend/tests/demo/` covering the intake's scenarios — closed-window resume for a non-Claude resumable CLI, a codex spawn's positional task, and the fork affordance present for claude/codex and absent for kimi.

- **GIVEN** the fake gig configured with a codex fork answer
- **WHEN** a riff test resolves the fork launcher
- **THEN** the composition and the recorded gig argv are both asserted without touching the host's gig
- **GIVEN** the full verification pass
- **WHEN** `just lint`, `just test-backend`, `npx tsc --noEmit`, `VITEST_MAX_WORKERS=3 just test-frontend` and the fork/closed/riff-touching e2e specs run
- **THEN** all pass, with any environment-attributable failures re-run and identified (known local quirks: `compose-strip.spec.ts:213`, `TestTerminals_IsoSharedSessionSurvivesFirstClientDeath`, `TestSSEHubDeduplication`, `TestMCPEndToEnd`)

### Non-Goals

- KC scope — hook installers (`agent_setup.go`'s per-CLI part, markers, ownership), `xk agent hook` flags, doctor's hook check, the payload half of `agent_registry.go`, closing docs (`cli-layering.md` gig layer, constitution III, `agent-hooks.md` matrix), the regrowth guard — a change of its own.
- Parked items — Codex live state (`internal/codexstate/`, `internal/codexstatus/`, `internal/tmux/agent_codex.go` stay), `xk context` moving to gig, context usage (`gig chat usage`), `xk operator --workers`.
- No gig change, no doctor floor change (v0.5.3 stays), no new Go module, no `docs/memory/` edits, no `@rk_pane_agent_session` option or hook-payload change.
- No commit, push or PR from apply — the sequencer owns them.

### Design Decisions

#### The locator reads facts through a getter, not a copy
**Decision**: `ChatLocator` is constructed with a `func() Facts` getter (production: `gigFactsStore.Get`) and a `FactsRefreshed()` hook that clears misses only. Found paths are never cleared.
**Why**: A copied `Facts` value would need re-wiring on every refresh and could go stale between refreshes; a getter is always current, and the one invariant the intake states (paths survive refresh, misses do not) is a single small method.
**Rejected**: Passing facts per call (`Available(facts, ref)`) — the derive-tick call site would grow a second input it does not own; embedding the store — gigfacts' own cache.go already owns store concerns.
*Introduced by*: 261207-0upn-chats-launch-from-gig

#### The reference floor lives once
**Decision**: The provider-agnostic floor regex and its `ValidChatRef` export live in `internal/gigfacts`; `ChatPath`, riff's seam, and the api/cron gates all call it. The three Claude UUID regexes (`sessionUUIDRe`, `forkSessionUUIDRe`, `cronSessionUUIDRe`) are deleted, not replaced per-site.
**Why**: Constitution I needs a local guard before argv composition; one floor in the one client package (Plan Rule 2's spirit) cannot drift between the four gates that previously held three private copies.
**Rejected**: Keeping per-site regexes "for defense in depth" — they encoded one CLI's id shape and were the Claude-only accident this change removes; gig enforces each CLI's own `chat.id` behind the floor.
*Introduced by*: 261207-0upn-chats-launch-from-gig

#### Resume/fork resolve their own agent answer
**Decision**: When `Options.Chat` is set, riff runs `gig who session --resume|--fork <chat> --json` (no preset) and builds both the launcher (`gig start session …`) and the agent facts (prefix, start prompt, provider, CLI) from that one answer; the ordinary `ResolveAgent` path is skipped entirely.
**Why**: The chat's CLI selects the agent (gig's contract — a role that resolves elsewhere still resumes the chat's CLI), so a preset-ladder answer could disagree with the chat; asking once with the reference is the single source.
**Rejected**: Resolving the role first and patching the resume args onto it (today's shape) — it is what forced the provider allowlist and the Claude UUID gate.
*Introduced by*: 261207-0upn-chats-launch-from-gig

### Deprecated Requirements

#### R21 (one chat, one agent through a tmux resume marker)
**Reason**: Added in rework cycle 3; the final review showed duplicate-agent safety for closed-window and cron resume needs coordination beyond this change (check-then-spawn races, recycled tmux ids, cron delivery). User decision 2026-12-07: restore KB-only scope.
**Migration**: closed-window resume forks where the CLI can (R12), so claude/codex retries cannot share a chat id; resume idempotence for closed-window and cron resume moves to a separate change. The `@rk_win_resume_of` key, `riff.Options.ResumeOf`, `tmux.ListResumePanes`/`FindResumedChat`, the in-memory per-record resume state and the cron pre-spawn check are removed.

#### Transcript adapters
**Reason**: gig publishes the same layouts behind `gig chat path` (ported reader-for-reader); hexokit's six adapters were a drifting duplicate.
**Migration**: `internal/gigfacts` `ChatPath` + `ChatLocator` (R4, R5).

#### Claude-only resume and fork gates
**Reason**: "Claude-only by accident" — gig states per CLI that six of seven shipped CLIs can resume and two can fork.
**Migration**: `can.resume`/`can.fork` facts at every gate (R10–R14).

#### Hardcoded Claude launchers
**Reason**: A user without gig silently got a Claude launcher they may not have; the toolkit's install-composition standard asks for a probe and a hint, not a private fallback.
**Migration**: gig required — resolvers return errors carrying `gigfacts.InstallHint` (R16).

#### Claude-only positional task delivery
**Reason**: Which CLIs take an opening prompt is a per-CLI fact gig already publishes.
**Migration**: `start_prompt` → `taskDeliveryMode` (R17).

## Tasks

### Phase 1: Prerequisite facts (gigfacts)

- [x] T001 Write failing tests then implement the chat-facts decode and derived views in `app/backend/internal/gigfacts/gigfacts.go` (+ `gigfacts_test.go`): `Can`, `Chat` (`ID`, `Locate{Reader, Export}`), `StartPrompt` fields on `CLI`; `Facts.CLI`, `CanResume`, `CanFork`, `Locates`, `ResumableComm` — decode asserted against the committed fixture (claude/codex fork, six resume, gemini neither, copilot no-locate, opencode export; `ResumableComm` over `claude`, `/path/codex`, `kimi-code`, `gemini`, `vim`) <!-- R1 -->
- [x] T002 Bump `cacheVersion` 1 → 2 in `app/backend/internal/gigfacts/cache.go` and add the refusing test (a version-1 cache doc → `ErrCacheUnusable`; `Load` falls through to gig) <!-- R2 -->
- [x] T003 Move the install-hint sentence into `internal/gigfacts` as exported `InstallHint(what string) string` (new file `app/backend/internal/gigfacts/hint.go`); make `cmd/rk/gig_facts.go`'s `installHint` and `gigRequiredFormat` delegate; add the byte-identity test <!-- R3 -->

### Phase 2: Part 1 — chat lookup

- [x] T004 Extend the fakes first: `internal/testutil/gig.go` `GigStub` gains scripted `chat path <ref> --json` answers (found file / export row / exit 1 / exit 2) and `who <role> --resume|--fork <ref> --json` answers (start argv ending in the resume/fork args, `skill_prefix`, `start_prompt`, `chat`; exit 1 without the capability); `app/backend/internal/gigfacts/testdata/gig` gains the same defaults from the fixture's rows; `gigfactstest` gains whatever row fields the fixtures need <!-- R20 -->
- [x] T005 Write failing tests then implement `ChatPath`, `ChatLocation`, `ChatKind` (`ChatKindFile`/`ChatKindExport`/`ParseChatKind`), the exported floor `ValidChatRef` and error mapping (`ErrInvalidChat`, `ErrChatNotFound`) in `app/backend/internal/gigfacts/chat.go` — through `gigsettings.Exec` with `RefreshTimeout`; tests over the fake gig for every error class and the no-gig-run floor refusals <!-- R4 -->
- [x] T006 Write failing tests then implement `ChatLocator` in `app/backend/internal/gigfacts/locator.go`: `NewChatLocator(facts func() Facts, clock func() time.Time)`, `Path`, `Available` (no-locate/export/reader rules, background single-flight ≤4, 30 s miss retry), `FactsRefreshed`; tests with an injected clock and a counting fake gig <!-- R5 -->
- [x] T007 Rework `app/backend/internal/sessions/sessions.go`: `deriveConversationAvailable` → locator seam (`SetConversationLocator`), new `agentCanFork` derivation from a facts seam (`SetAgentFacts`) on `tmux.WindowInfo` (field + JSON `agentCanFork,omitempty` in `internal/tmux/tmux.go`); rewrite `TestDeriveConversationAvailable` against a locator on the fake gig; add the `AgentCanFork` derivation test <!-- R6 -->
- [x] T008 Rework `app/backend/api/operator.go`: corpus rows via `locator.Path`; `deliverOperatorRequest` gates on `Facts.Locates` (404 `gig cannot locate "<cli>" chats`); `writeTranscriptError` maps `ErrInvalidChat`/`ErrChatNotFound`/`ErrNotInstalled`(+hint)/other; add `SetChatLocator` + `SetGigFacts` on `Server` (`api/router.go` or the gig_presets.go setter file); update `api/operator_test.go` for the new vocabulary <!-- R7 R11 -->
- [x] T009 Rework `app/backend/cmd/rk/context_facts.go` to `gigfacts.ChatPath` under `contextTranscriptTimeout` (stamp only `kind: file`; deadline note unchanged; gig-missing note with `gigfacts.InstallHint` and the save proceeds); update its tests <!-- R8 -->
- [x] T010 Delete `app/backend/internal/transcript/` entirely; rework `app/backend/cmd/rk/agent_codex_e2e_test.go` (keep the hook flow, resolve the rollout assertion through the fake gig's `chat path` or drop the transcript half); fix every remaining import <!-- R9 -->
- [x] T011 Wire the daemon: `app/backend/cmd/rk/gig_facts_daemon.go` constructs the locator over `gigFactsStore.Get` and clears misses on refresh; `serve.go`/`NewRouterAndServer` path installs `sessions.SetConversationLocator`/`SetAgentFacts`, `apiServer.SetChatLocator`/`SetGigFacts`; a seam-level test covers the wiring nil-safety <!-- R5 R6 R11 -->

### Phase 3: Part 2 — resume and fork from gig

- [x] T012 Write failing tests then rework the riff seam (`app/backend/internal/riff/{riff,gig,shell}.go` + tests): `ChatMode` named type + `ParseChatMode`; `Options.Chat`/`ChatMode` replace `ResumeSessionRef`/`ForkProvider`/`ResumePlain`; `SpawnObserved` chat path (floor → `gig who session --resume|--fork` preflight → `gig start session …` launcher, prefix/provider/CLI/start-prompt from the answer); delete `sessionUUIDRe`, `forkLauncherCommand`, `resumeForkLauncher`, the allowlist, the codex `$` fallback agent and the older-consumers gate; update the `EffectiveSpec` comment; rewrite `TestSpawn_Resume*`/fork-composition tests on the fake gig <!-- R10 -->
- [x] T013 Rework `app/backend/api/fork.go`: `Facts.CanFork` gate (404 `cannot fork a "<cli>" chat — <cli> cannot fork chats`), floor gate, `Chat`/`ChatFork` into `Spawn`; delete `forkSessionUUIDRe` and `forkProviderClaude`; update `api/fork_test.go` (kimi 404, codex accepted, malformed ref 404, no-facts degrade) <!-- R11 -->
- [x] T014 Rework `app/backend/api/closed.go`: `Facts.CanResume` gate (404 `cannot resume a "<cli>" chat — <cli> cannot resume chats`), floor gate, `ChatMode: ChatResume` for every CLI; rewrite the "byte-for-byte the fork wiring" comments; update `api/closed_test.go` (gemini 404, codex resume accepted, claude now plain-resume) <!-- R12 -->
- [x] T015 Rework `app/backend/cmd/rk/cron_respawn_session.go`: `can.resume` from `gigFactsStore` (escalation message names the CLI), floor gate replaces `cronSessionUUIDRe`, `Chat`/`ChatResume` into the spawn, delete `cronSessionResumeProvider`; update its tests (kimi respawns, gemini escalates) <!-- R13 -->
- [x] T016 Rework `app/backend/internal/snapshot/restorable.go`: `SetResumableCommand` setter replaces `isClaudeCommand` (unset → false); apply it from the daemon facts wiring (`gig_facts_daemon.go`/`serve.go` via `gigfacts.Facts.ResumableComm`); update snapshot tests (`claude`, `/path/codex --x`, `kimi-code` resumable; `gemini`, `vim` not) <!-- R14 -->
- [x] T017 Frontend: `app/frontend/src/types.ts` + `src/api/client.ts` gain `agentCanFork?: boolean`; `canForkWindow` → `win.agentCanFork === true` (`row-flyout-card.tsx`); update stale comments in `window-row.tsx`, `sidebar/index.tsx`, `types.ts`; update/extend `row-flyout-card.test.tsx` (`canForkWindow` on the new field) and `src/lib/palette/fork.test.ts` (parity) <!-- R15 -->

### Phase 4: Part 3 — launcher cleanup

- [x] T018 Write failing tests then make the resolvers error-bearing (`app/backend/internal/riff/gig.go` + tests): delete `DefaultLauncher`, `DefaultHeadlessLauncher` (`riff.go`), `defaultResolvedAgent`, `DefaultResolvedAgent()`; `ResolveAgent`/`ResolveAgentOr`/`ResolveLauncher` → `(…, error)`, `ResolveHeadlessAgent` → `(string, error)` with the R16 taxonomy (gig missing → `gigfacts.InstallHint("starting an agent")` wrapping `ErrGigMissing`; failure/timeout/malformed → role-naming error; no headless form → role-naming error); `SpawnObserved` returns resolver errors before any subprocess (`ExitPrecondition` for gig missing, `ExitSubprocess` otherwise); rework every caller — `cmd/rk/riff.go` (exit + help text at `:79`/`:99` says gig is required), `cmd/rk/tutorial.go` (exit + help at `:74`), `cmd/rk/operator.go` `resolveOperatorAgent`, `internal/autopilot/spawn.go`, `internal/operatorloop/runner.go` — and their tests <!-- R16 -->
- [x] T019 Write failing tests then implement `StartPrompt` (`app/backend/internal/riff/`): `ParseStartPrompt` (flag grammar `^--?[A-Za-z0-9][A-Za-z0-9-]*$` else none); `gigResult` decodes `start_prompt`; `ResolvedAgent`/`EffectiveSpec` carry it; `taskDeliveryMode(startPrompt, task)` replaces the provider test; `buildSkillShellString`/`taskPaneShellString` compose the flag form; `SkillPaneCommand` becomes mode-aware and `cmd/rk/tutorial.go` switches its kickoff to the same rule (operator stays typed/bare); set `spec.StartPrompt` on both the CLI and daemon composition paths; tests for argument/flag/none per CLI <!-- R17 -->
- [x] T020 Verify no prefix table regrew: `grep -rn '"\$"' app/backend` over non-test Go finds nothing outside `internal/testutil`; `operatorKickoff` confirmed rendering via `agent.SkillPrefix` <!-- R18 -->

### Phase 5: Rigs, e2e, docs and demo assets

- [x] T021 Rig and e2e updates: `app/frontend/tests/e2e/_gig-stub.ts` and the rig gig (`scripts/demo.sh`, `scripts/test-e2e.sh` fixture path) carry the `who --resume|--fork` and `chat path` answers where a spec needs them; update the e2e specs touching fork/closed/riff (`row-flyout.spec.ts`, `new-split-fork.spec.ts` — fork rows now gate on the server-sent `agentCanFork` in stubbed payloads) and run them green via `just pw test <name>` <!-- R20 -->
- [x] T022 Rewrite `docs/site/skill/restore.md` § 4 and § "Before a planned update or restart" on `gig chat ls --cwd` / `gig chat path`, and § 5's launch line to `gig start --resume <cli>:<id>`; keep the page's posture and the never-print-content rule; check against `shll standards readme-extraction` <!-- R19 -->
- [x] T023 Update the specs that restate moved behavior: `docs/specs/agent-messaging.md` (`internal/transcript` mention), `docs/specs/agent-state.md` (adapter-era wording at the reader rules / session-identity sections), `docs/specs/cron.md` (`claude -p` launcher line ~363, `claude --resume` respawn lines ~414), `docs/specs/api.md` where it restates fork/closed-resume/operator-transcript behavior <!-- R19 -->
- [x] T024 Add the PR-evidence assets (recordings run at ship): `app/backend/tests/demo/riff-gig-required.demo` (CLI: `rk riff` with an agent pane and no gig on PATH — exits 1 with the install hint; keep the demo.sh isolation-probe contract in mind) and a web demo spec `app/frontend/tests/demo/chats-from-gig.demo.ts` covering the intake's scenarios — recently-closed Resume agent for a non-Claude resumable CLI, a codex spawn's positional task, fork affordance present (claude/codex) and absent (kimi) — modeled on `_fork-demo.ts`/`riff-gig-start.demo.ts` with file-header + per-test intent comments <!-- R20 -->

### Phase 6: Verification

- [x] T025 Run the full gates through just: `just lint`, `just test-backend`, `cd app/frontend && npx tsc --noEmit`, `VITEST_MAX_WORKERS=3 just test-frontend`, and the e2e specs touching fork/closed-resume/riff (`just pw test row-flyout`, `just pw test new-split-fork`, and any closed/resume spec); re-run the known-flaky set before attributing any failure to the change <!-- R20 -->

### Phase 7: Restore KB-only scope (user decision 2026-12-07)

- [x] T026 Remove the R21 machinery and the cycle-1/2 resume-idempotence state: `@rk_win_resume_of` (`tmux.ResumeOfOption`, `ResumeMarker`, `ValidResumeMarker`, `SetWindowResumeOfArgv`), `tmux.ListResumePanes`/`FindResumedChat`, `riff.Options.ResumeOf` and the chained marker stamp, the API re-stamp, the per-record in-memory resume lock/state and its verified-placeholder logic in `app/backend/api/closed.go`, and the cron pre-spawn marker/chat check in `app/backend/cmd/rk/cron_respawn_session.go` — with their tests. `closed.go` returns to its pre-change flow with only the capability gate, the floor and the Chat/ChatMode wiring <!-- R12 R13 -->
- [x] T027 Closed-window resume mode: `ChatFork` when `Facts.CanFork`, else `ChatResume`, gate on `Facts.CanResume`; tests for claude/codex (fork), kimi (resume), gemini (404); rewrite the handler comments and the api memory-facing comments accordingly <!-- R12 -->
- [x] T028 Write failing tests then keep the last facts-load error in `app/backend/internal/gigfacts/cache.go`'s store while no usable facts exist and map it to 500 on the operator transcript path in `app/backend/api/operator.go` <!-- R7 -->
- [x] T030 R7: read the capability set and the facts-load status from ONE coherent store snapshot on the operator transcript path, so a facts publish between two reads cannot yield a capability 404 <!-- R7 -->
- [x] T029 Fix the fixture gig's `notfound` to name the requested reference (`app/backend/internal/gigfacts/testdata/gig`) <!-- R20 -->
- [x] T031 Update the web demo's closed-resume scenario to match R12 (codex forks; demo a resume-only CLI's plain resume only if the rig supports it) and re-run the gates through just (lint, test-backend, test-backend-race for api/cmd-rk/riff/tmux/gigfacts, tsc, affected e2e) <!-- R20 -->

## Execution Order

- Phases execute in order (the intake's Rule 7: prerequisite facts → Part 1 → Part 2 → Part 3).
- Within Phase 2: T004 (fakes) blocks T005–T007; T007–T009 (caller moves) block T010 (deletion); T011 wires what T005–T007 built.
- Within Phase 3: T012 blocks T013–T015 (the engine seam the gates feed).
- T018 and T019 are independent of each other but both touch `internal/riff` — run sequentially.
- T021 runs after T017 (the frontend field it stubs) and after Phase 4 (the help/launcher text it may show).

## Acceptance

### Functional Completeness

- [x] A-001 R1: gigfacts decodes `can`/`chat`/`start_prompt` and every derived view (`CLI`, `CanResume`, `CanFork`, `Locates`, `ResumableComm`) is implemented and unit-tested against the committed fixture
- [x] A-002 R2: a version-1 seed cache is refused; `cacheVersion` is 2
- [x] A-003 R3: `gigfacts.InstallHint` is the one sentence and `cmd/rk` delegates to it
- [x] A-004 R4: `ChatPath` resolves through the shared runner with the floor, `ChatKind` named type, and every error class mapped and tested
  - Wrong-identity responses are rejected. A second lookup for the requested chat did not return a path cached for a different chat.
- [x] A-005 R5: `ChatLocator` caches file paths for daemon life, never caches exports, retries misses after 30 s, bounds background lookups at 4 single-flight, and never blocks `Available`
- [x] A-006 R6: `conversationAvailable` derives from the locator (JSON unchanged) and `agentCanFork` derives from facts on the window payload, both unset-safe
- [x] A-007 R7: operator corpus rows and subject transcripts resolve via the locator with the new 404/500 vocabulary
  - An operator request captured the failing store snapshot and returned 500 while the first usable facts were published. The next request returned 202.
- [x] A-008 R8: `xk context save` stamps only `kind: file` paths and never fails on a missing gig
- [x] A-009 R10: riff's `Chat`+`ChatMode` seam resolves resume/fork through `gig who`/`gig start` with validation before any subprocess
- [x] A-010 R11: the fork endpoint gates on `can.fork` with the new 404 message and passes `Chat`/`ChatFork` to the engine
- [x] A-011 R12: the closed-resume endpoint gates on `can.resume` and picks `ChatFork` when `can.fork`, else `ChatResume`
  - The handler read the facts once and forked Claude even when a refresh disabled both capabilities immediately after that read. The regression passed under the race detector.
- [x] A-012 R13: cron session respawn gates on `can.resume` from the daemon's facts, escalating with the CLI named
- [x] A-013 R14: snapshot `Resumable` maps recorded commands through process facts via a pure setter; JSON and report text unchanged
- [x] A-014 R15: `agentCanFork` reaches the frontend and gates flyout and palette identically
- [x] A-015 R16: no hardcoded launcher remains; every resolver returns errors per the taxonomy and every caller surfaces them (no Claude floor anywhere)
- [x] A-016 R17: `start_prompt` drives delivery mode — codex/agy/copilot/opencode positional, kimi/gemini typed, claude unchanged — and tutorial follows the same rule
- [x] A-017 R19: restore.md, CLI help and the touched specs describe the gig-based behavior
  - The public and embedded restore guides match, including the legacy pane option, pane coordinates, and the systemd and UI recovery instructions from #1323.
- [x] A-018 R20: the fakes answer the new commands and the demo assets exist
  - A missing Codex transcript now produces exit 1 in an empty fixture home. The demo checks the actual positional task fragment and the Claude, Codex and Kimi fork actions. Consecutive mobile flyouts passed an independent browser test.
  - With a delayed HTTP 200, the desktop and mobile browser probes checked the Codex fork command and chat identity in the returned tmux window. Both also observed the refusal toast after a delayed 404. The probes used a stand-in process. Live-agent recordings run at ship time.
### Behavioral Correctness

- [x] A-019 R12: Claude's closed-window resume stays a fork (`ChatFork`), asserted in api tests
  - TestClosedResumeSuccess passed with Claude's captured chat reference and ChatFork.
- [x] A-020 R17: a codex spawn's task now rides the launch argv (no typed delivery scheduled), asserted in riff tests
- [x] A-021 R11: a codex/kimi window's fork availability matches `can.fork` exactly (kimi 404 where it previously could pass provider checks it never could, codex unchanged)

- [x] A-045 R12: closed-window resume forks for claude/codex, resumes for kimi, and 404s for gemini; the handler keeps its pre-change flow
  - The API tests confirmed forks for Claude and Codex, plain resume for Kimi, and 404 for Gemini. A missing record returned 404 with malformed JSON, an empty object, and a valid replacement window, matching the lookup order on main.
- [x] A-049 R7: before any successful facts read, a failing installed gig yields 500 (not the capability 404) on the operator transcript path
  - With no usable facts, an installed gig returning exit 1 produced HTTP 500 with the load failure on the operator transcript path.
- [x] A-046 Removal: no `@rk_win_resume_of`, `ListResumePanes`, `FindResumedChat`, `Options.ResumeOf` or per-record resume state remains in non-test Go
  - Verified removal of the tmux marker, listing and lookup, riff resume field, HTTP per-record state, and cron reuse branch. The checkout guard, post-spawn cleanup and cron delivery follow the main-branch paths.
- [x] A-047 R7: capability set and facts-load status come from one store snapshot on the transcript path
  - The transcript decision uses one locked Store.Snapshot. The HTTP interleaving probe and store tests passed under the race detector.

### Removal Verification

- [x] A-022 R9: `app/backend/internal/transcript/` does not exist and nothing imports it
- [x] A-023 R10: `sessionUUIDRe`, `forkLauncherCommand`, `resumeForkLauncher`, the fork allowlist, the codex `$` fallback and the older-consumers gate are gone from `internal/riff`
- [x] A-024 R11 R12 R13: `forkSessionUUIDRe`, `forkProviderClaude`, `cronSessionUUIDRe`, `cronSessionResumeProvider` are gone
- [x] A-025 R14: `isClaudeCommand` is gone from `internal/snapshot`
- [x] A-026 R16: `DefaultLauncher`, `DefaultHeadlessLauncher`, `defaultResolvedAgent`, `DefaultResolvedAgent()` are gone
- [x] A-027 R18: `grep -rn '"\$"'` over non-test Go finds nothing outside `internal/testutil`
### Scenario Coverage

- [x] A-028 R4 R5: found-file, export, exit-1 and exit-2 `chat path` answers; the locator's cache-forever / never-cache-export / 30 s miss rules exercised with an injected clock
- [x] A-029 R10: resume and fork launcher strings per CLI from the stub (claude resume, codex fork, kimi resume) asserted end to end in riff tests
- [x] A-030 R11 R12: api tests cover kimi-fork 404, gemini-both-404, codex accepted on both surfaces, and the malformed-ref 404
- [x] A-031 R13: a `kimi` record respawns and a `gemini` record escalates naming the CLI
- [x] A-032 R14: snapshot tests cover `claude`, `/path/codex --x`, `kimi-code` (comm) resumable and `gemini`/`vim` not
- [x] A-033 R15: `canForkWindow` unit test on `agentCanFork` and the palette fork-entry parity test pass

### Edge Cases & Error Handling

- [x] A-034 R4: refs failing the floor (`../`, empty, overlong, shell-bearing) are refused locally with no gig run at every entry (ChatPath, riff, fork, closed, cron)
- [x] A-035 R5 R6: an unwired locator/facts seam (tests, CLI processes) yields false everywhere, never an error; the derive tick never runs gig on its goroutine
- [x] A-036 R7 R16: gig missing maps to 500 + install hint on the operator transcript path, and to a clean non-zero CLI exit on `rk riff`/`rk tutorial`, with nothing created
  - The missing-gig CLI demo exited 1 with the install hint, and its command-only control exited 0.
- [x] A-037 R17: a `start_prompt` flag name failing the grammar parses as none (typed delivery)

### Code Quality

- [x] A-038 Pattern consistency: named types with `Parse` functions for the new closed sets (`ChatMode`, `ChatKind`, `StartPrompt`); setters take the types; existing seam/setter patterns (proctree, KA's engine setters) followed
- [x] A-039 No unnecessary duplication: every gig call goes through the shared runner (`gigsettings.Exec`); the floor regex and install hint each exist once
- [x] A-040 Comments state constraints (invariants, cross-file contracts), never narrate or cite change IDs
- [x] A-041 New features and bug fixes carry tests; UI-affecting changes carry e2e coverage where possible

### Security

- [x] A-042 R4 R10: no path-, glob- or shell-bearing bytes reach a gig argv or the launcher string — the floor precedes every composition (Constitution I)
- [x] A-043 R5: the derive tick never runs gig (Constitution II / Plan Rule 1); `ChatPath` runs only on request paths, the one-shot CLI verb, and the locator's bounded background lookups
- [x] A-044 R11 R12: capability gates derive server-side from facts the daemon holds (Constitution X) — no client-supplied capability is trusted

## Notes

- Tests are written first within each part (Plan Rule 7 / gig-plan Rule 7); the sequencer owns commits, so "committed first" is honored as "written and failing before the part's implementation".
- Known local environment quirks to re-run before blaming the change: `app/frontend/tests/e2e/compose-strip.spec.ts:213` (passes in CI), `TestTerminals_IsoSharedSessionSurvivesFirstClientDeath`, `TestSSEHubDeduplication`, `TestMCPEndToEnd` (intermittent). CI runs Node 20 — avoid Node 22+ APIs in test/tooling code.
- PR evidence recordings (`just demo`) run at ship time; apply only adds the command list and demo specs (T024).

## Deletion Candidates

- `app/backend/internal/riff/riff.go — EffectiveSpec.Provider` — Task delivery now reads StartPrompt. The CLI and daemon still assign the provider field, but production code no longer reads it. ResolvedAgent.Provider still serves CLIName().
- `app/backend/internal/riff/gig.go — private cli override in resolveAgent, resolveGig, whoArgs and gigStartArgv` — The provider-pinned fork resolver was its last production caller with a nonempty value. Chat forks now use their own --fork argv.
- `app/backend/internal/gigfacts/cache.go — Store.LastError` — The transcript route now uses Snapshot. Only tests call this separate status getter and can assert Snapshot().Err directly.

## Deferred Findings

- should-fix — `app/frontend/tests/demo/chats-from-gig.demo.ts:285` — If the Resume agent toast expires before the click or tap succeeds, the demo catches the gesture error but leaves the response promise pending. Its timeout can end the recording during a later scenario. Await the response and gesture together with `Promise.all`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | `ChatLocator` holds a `func() Facts` getter (production: `gigFactsStore.Get`) plus a `FactsRefreshed()` hook that clears misses only | The intake fixes the caching rules but not the shape; a getter is always current and matches KA's store design | S:75 R:85 A:85 D:75 |
| 2 | Confident | `internal/sessions` gains two seams — `SetConversationLocator` (Availability) and `SetAgentFacts` (facts getter) — both daemon-wired, unset → false | Mirrors KA's engine-setter pattern; intake names "a setter installed by the daemon" for the locator and "the same setter path" for the fork flag | S:70 R:85 A:80 D:70 |
| 3 | Confident | The floor regex and `ValidChatRef` live once in `internal/gigfacts`; api/riff/cron call it rather than holding copies | One client (Plan Rule 2); the three UUID regexes it replaces were per-site drift | S:80 R:85 A:85 D:80 |
| 4 | Confident | The chat preflight runs `gig who session --resume\|--fork <chat> --json` (session role, no preset) and the launcher is `gig start session …` | Intake specifies both argv shapes verbatim; gig's contract makes the chat's CLI authoritative | S:85 R:80 A:85 D:85 |
| 5 | Confident | `SkillPaneCommand` becomes mode-aware (a `StartPrompt` parameter); `cmd/rk/tutorial.go` switches its kickoff to the rule, `cmd/rk/operator.go` stays typed/bare (passes `StartPromptNone`) | The intake names only tutorial's caller; operator's kickoff is a rendered skill invocation typed post-boot today | S:70 R:75 A:75 D:65 |
| 6 | Confident | Demo asset names: `app/backend/tests/demo/riff-gig-required.demo` (CLI) and `app/frontend/tests/demo/chats-from-gig.demo.ts` (web) | The intake fixes the scenarios, not the names; the `<name>.demo`/`<name>.demo.ts` conventions are fixed by the harness | S:65 R:90 A:80 D:70 |
| 7 | Confident | `agent_codex_e2e_test.go` keeps its hook-flow coverage and resolves the rollout assertion through the fake gig's `chat path` answer (dropping the transcript half only if the fake cannot express it) | The intake allows either; keeping coverage is the stronger reading | S:65 R:80 A:75 D:65 |
| 8 | Confident | `xk context save`'s `contextTranscriptTimeout` (1 s) stays the caller's deadline over `ChatPath`'s 15 s runner timeout | Today's `FileBackedPath` behaves the same way (ctx deadline caps the lookup); the intake says "under the existing contextTranscriptTimeout" | S:75 R:85 A:80 D:75 |

8 assumptions (0 certain, 8 confident, 0 tentative).
