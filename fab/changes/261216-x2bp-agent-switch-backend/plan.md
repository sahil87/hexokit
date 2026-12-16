# Plan: Mid-Conversation Agent Switching Backend (H1)

**Change**: 261216-x2bp-agent-switch-backend
**Intake**: `intake.md`

## Requirements

### Non-Goals

- Frontend `TabLauncherOverlay` Variant A2 preset strip, `⌘T`/`⌘D` wiring, `⌘K` switch palette actions, and Playwright UI evidence — deferred to step H2.
- Modifying the existing native `ChatFork` (`gig start session --fork <chat> --`) or `ChatResume` launch paths when `agent_preset == ""` and `CanFork` is true.
- Replacing or killing the source pane — switching and forking are strictly additive (always open a new tmux window).

### Design Decisions

#### Single `gig switch --prepare --json` Seam
**Decision**: Run `gig switch <ref> (--preset <p> | --cli <c>) --cwd <dir> --prepare --json` via `internal/riff.PrepareChatSwitch` (backed by `gigsettings.Exec` with `GigSwitchTimeout = 15s`, `TMUX`/`TMUX_PANE` stripped) rather than chaining `gig chat export` and `gig chat import` from HexoKit.
**Why**: `gig` owns chat formats, UUID minting, lineage records, resume argv templates, and prompt materialization (Constitution III); running `--prepare` before tmux window creation (or after `wt create` with rollback) surfaces failures cleanly with zero orphaned windows or worktrees.
**Rejected**: Spawning a tmux pane running interactive `gig switch` directly — errors would surface only inside a dead/broken tab, and `kimi` (`start_prompt == ""`) could not reuse HexoKit's background `deliverDaemonTask` readiness engine.
*Introduced by*: 261216-x2bp-agent-switch-backend

#### Typed `TransferMode` Closed Set and `env` Argv Composition
**Decision**: Define `riff.TransferMode` (`fork`, `native`, `canonical`, `prompt`) with `ParseTransferMode`, and compose `prepared.Env` + `prepared.Argv` via `shellq.QuoteArgv` (prefixing `env K=V ...` with validated `^[A-Za-z_][A-Za-z0-9_]*$` keys when `Env` is non-empty).
**Why**: Satisfies `code-quality.md` (closed sets are named types with `Parse`), `code-review.md` (`//exhaustive:enforce`), and Constitution I (zero raw shell interpolation).
**Rejected**: Bare string transfer modes and raw `KEY=VAL cmd` string concatenation.
*Introduced by*: 261216-x2bp-agent-switch-backend

### Backend Metadata: `gigsettings`, `gigfacts`, and `xk doctor`

#### R1: `gigsettings` Preset Session & CLI Capabilities
`gigsettings.Preset` SHALL include `Session *Applied` (`json:"session,omitempty"`) and `gigsettings.CLICan` SHALL include `Fork bool` (`json:"fork"`), `Export bool` (`json:"export"`), and `Import bool` (`json:"import"`), so `GET /api/gig/presets` forwards `gig preset ls --json` session triples and `gig clis --json` portability capabilities verbatim with zero extra subprocesses.

- **GIVEN** `gig preset ls --json` emits a preset row with `"session": {"cli": "codex", "model": "gpt-6.3-astra", "effort": "high"}` and `gig clis --json` emits `can.{fork,export,import}`
- **WHEN** `gigsettings.Client.List` decodes the responses
- **THEN** `Preset.Session` holds `{CLI: "codex", Model: "gpt-6.3-astra", Effort: "high"}` and `CLI.Can.{Fork,Export,Import}` match the JSON booleans
- **AND** a preset row omitting `"session"` or carrying `"session": null` decodes with `Preset.Session == nil` and omits `"session"` on re-marshal.

#### R2: `gigfacts.Facts.CanImport`
`gigfacts.Facts` SHALL export `CanImport(name string) bool` returning `true` if and only if `name` matches a known CLI definition with `Can.Import == true`.

- **GIVEN** decoded `gigfacts.Facts` from `gig clis --json --full`
- **WHEN** `facts.CanImport(name)` is called for `claude`, `codex`, `pi`, `copilot` vs `agy`, `opencode`, `kimi`, `gemini`, `""`, or `"unknown"`
- **THEN** it returns `true` for `claude`, `codex`, `pi`, `copilot` and `false` for all others.

#### R3: `xk doctor` `gig` Minimum Version Floor
`app/backend/cmd/xk/doctor_gig.go` SHALL pin `minGigVersion` to `"v0.5.17"` (the release tag shipping `gig switch --prepare --json` and `preset ls --json` `session` metadata), and all companion version-floor tests, test fixtures, and `doctor-gig-version.demo` SHALL reflect `"v0.5.17"`.

- **GIVEN** an installed `gig` reporting `v0.5.16` vs `v0.5.17`
- **WHEN** `gigVersionCheck()` runs
- **THEN** `v0.5.16` (and `v0.5.17-rc.1`) fails with a hint naming `v0.5.17`, and `v0.5.17` (and `v0.5.17+local-build`) passes.

### Spawn Engine: `internal/riff` `ChatSwitch` Seam

#### R4: `ChatSwitch`, `TransferMode`, `PrepareChatSwitch`, and Safe Composition
`internal/riff` SHALL:
1. Extend `ChatMode` with `ChatSwitch ChatMode = "switch"` and update `ParseChatMode` to accept `resume`, `fork`, and `switch`.
2. Export closed-set `TransferMode` (`TransferModeFork`, `TransferModeNative`, `TransferModeCanonical`, `TransferModePrompt`) and `ParseTransferMode(raw string) (TransferMode, error)`.
3. Export `PreparedChatSwitch` and `PrepareChatSwitch(ctx, repoRoot, chatRef, agentPreset, fallbackCLI, targetDir string) (*PreparedChatSwitch, error)` invoking `gig switch` through `gigsettings.Exec` (Constitution I — explicit argv slice, `GigSwitchTimeout = gigsettings.RefreshTimeout`, `TMUX`/`TMUX_PANE` stripped):
   - `--preset <resolvedPreset>` when `agentPreset != ""` (resolving reserved `"none"` via `whoPreset`);
   - `--cli <fallbackCLI>` when `agentPreset == ""` (or resolved preset empty);
   - always passing `--cwd <targetDir> --prepare --json`.
4. Validate `chatRef` (`gigfacts.ValidChatRef`), `targetDir` (non-empty), and `agentPreset` charset (`validate.ValidateAgentPresetName`) before exec; map missing `gig` to `ErrGigMissing` (`gigMissingErr`), exit 1/2 refusals to `ValidationErr` (extracting schema-1 `error.message` when present), and unreadable/wrong-schema/empty-argv/invalid-mode/invalid-env-key responses to `SubprocessErr`.
5. Compose `prepared.Argv` and `prepared.Env` via a pure `switchLauncher` helper using `shellq.QuoteArgv` (prefixing `"env"` + sorted validated `KEY=VALUE` args when `Env` is non-empty).

- **GIVEN** a valid `chatRef`, `agentPreset: "codex"`, and `targetDir: "/repo-wt"`
- **WHEN** `PrepareChatSwitch` runs against a `gig` returning a schema-1 `canonical` envelope
- **THEN** `gig` is invoked with `["switch", chatRef, "--preset", "codex", "--cwd", "/repo-wt", "--prepare", "--json"]` in `Dir: repoRoot`
- **AND** `PreparedChatSwitch` carries parsed `Mode: TransferModeCanonical`, `CLI`, `Argv`, `Env`, `StartPrompt`, `Prompt`, `ExportID`, `Chat`, `Path`, and `Cwd`.

- **GIVEN** `PrepareChatSwitch` receives `agentPreset: ""` and `fallbackCLI: "agy"`
- **WHEN** `PrepareChatSwitch` executes
- **THEN** `gig` is invoked with `["switch", chatRef, "--cli", "agy", "--cwd", targetDir, "--prepare", "--json"]`.

- **GIVEN** `gig switch` exits `1` or `2` with a schema-1 error envelope
- **WHEN** `PrepareChatSwitch` executes
- **THEN** it returns a `ValidationErr` containing gig's error message.

#### R5: `SpawnObserved` `ChatSwitch` Orchestration, Rollback, Preset Stamping, and `kimi` Typed Delivery
`riff.SpawnObserved` SHALL handle `opts.ChatMode == ChatSwitch` (via `//exhaustive:enforce` switches over `ChatMode`) as follows:
1. Validate `opts.Chat`, `opts.ChatMode`, and (when non-empty) `opts.AgentPreset` charset before any subprocess. Do NOT run the group/workspace preset ladder when `opts.AgentPreset == ""`.
2. In **checkout mode** (`Where == "checkout"`), run `PrepareChatSwitch` with `targetDir = opts.RepoRoot` **before** opening any tmux window; on error, return immediately with zero tmux calls.
3. In **worktree mode** (`Where == "worktree"` or `""`), run `wt create` first, compute `windowRoot = worktreeWindowRoot(created.Path, opts.WorktreeSubdir)`, run any caller `prepare` hook, then run `PrepareChatSwitch` with `targetDir = windowRoot`; if `PrepareChatSwitch` fails, call `rollbackWorktree(spec, created.Path)` and return the joined error (preserving `*ExitCodeError` unwrapping).
4. Compose pane 0 with `spec.Launcher = switchLauncher(prepared.Argv, prepared.Env)`, wrapped in `shellq.WithShellFallback(shellq.Interactive(...))`.
5. Stamp `@rk_win_agent_preset` on the new window when `opts.AgentPreset != ""` (leaving `ChatFork`/`ChatResume` unstamped).
6. When `prepared.Mode == TransferModePrompt && prepared.StartPrompt == StartPromptNone && prepared.Prompt != ""` (e.g., `kimi`), launch pane 0 bare and schedule `deliverDaemonTask` with `prepared.Prompt` (without running `ApplySkillPrefix` on `prepared.Prompt`); otherwise leave pane 0 task empty so `deliverDaemonTask` is a no-op.
7. Populate `Result.TransferMode` (`TransferModeFork` for `ChatFork`; `prepared.Mode` for `ChatSwitch`) and `Result.TargetCLI` (`agent.CLIName()` for `ChatFork`/`ChatResume`/fresh agent; `prepared.CLI` for `ChatSwitch`).

- **GIVEN** `Spawn` with `ChatMode: ChatSwitch`, `Where: "checkout"`, `AgentPreset: "codex"`
- **WHEN** `PrepareChatSwitch` fails
- **THEN** `Spawn` returns the error and issues zero `tmux` commands.

- **GIVEN** `Spawn` with `ChatMode: ChatSwitch`, `Where: "worktree"`, `WorktreeSubdir: "app/backend"`, `AgentPreset: "codex"`
- **WHEN** `wt create` succeeds and `PrepareChatSwitch` fails
- **THEN** `PrepareChatSwitch` received `--cwd <worktree>/app/backend` (or `<worktree>` if absent) and `wt delete --non-interactive <wtName>` is called to roll back the worktree with zero tmux windows opened.

- **GIVEN** `Spawn` with `ChatMode: ChatSwitch` returning `mode: "prompt"`, `start_prompt: ""`, `prompt: "Load transcript..."` (`kimi`)
- **WHEN** the window opens
- **THEN** pane 0 runs the bare `prepared.Argv` launcher and `deliverTaskAsyncFn` is invoked with `prepared.Prompt`.

- **GIVEN** `Spawn` with `ChatMode: ChatSwitch` returning `mode: "prompt"`, `start_prompt: "flag:--prompt"`, `prompt: "Load transcript..."` (`opencode`)
- **WHEN** the window opens
- **THEN** pane 0 runs `prepared.Argv` (which already carries the flag/prompt) and `deliverTaskAsyncFn` is NOT invoked.

### HTTP API: `POST /api/windows/{windowId}/fork`

#### R6: `agent_preset` Parameter, Widened `CanExport` Gate, Window Naming, and Response Fields
`handleWindowFork` (`app/backend/api/fork.go`) SHALL:
1. Accept optional `agent_preset` query parameter; when non-empty, validate charset via `validate.ValidateAgentPresetName` (`400` before `FetchSessions`).
2. Read `facts := s.factsSnapshot().Facts` once per request and apply the capability gate:
   - `agent_preset != ""`: require `facts.CanExport(src.Provider)` (`404` naming the provider if false); set `ChatMode: riff.ChatSwitch`, `AgentPreset: agentPreset`.
   - `agent_preset == ""`: if `facts.CanFork(src.Provider)` keep `ChatMode: riff.ChatFork`; else if `facts.CanExport(src.Provider)` set `ChatMode: riff.ChatSwitch`, `AgentPreset: ""`; else `404` (`cannot fork or export a %q chat`).
3. When `agent_preset != ""`, validate preset membership via `s.checkPresetMembership(r.Context(), agentPreset, gitRoot)` (`400` before `s.riff.Spawn`).
4. Set `WindowNameBase` to `src.WindowName + "-fork"` when `agent_preset == ""`, or `<src.WindowName>-<agentPreset>` (length-capped to `validate.MaxNameLength` bytes with valid UTF-8 via pure `forkWindowNameBase`) when `agent_preset != ""`.
5. Include additive `"mode": string(res.TransferMode)` (when non-empty) and `"targetCli": res.TargetCLI` (when non-empty) in the 200 JSON response body.

- **GIVEN** a `claude` window and `POST /api/windows/%407/fork?server=work&agent_preset=codex`
- **WHEN** `codex` is a known preset and `claude` has `can.export: true`
- **THEN** `s.riff.Spawn` receives `ChatMode: ChatSwitch`, `AgentPreset: "codex"`, `WindowNameBase: "<window>-codex"`, and the 200 response includes `"mode"` and `"targetCli"`.

- **GIVEN** an `agy` window (`can.fork: false, can.export: true`) and `POST /api/windows/%407/fork?server=work` (no `agent_preset`)
- **WHEN** handled
- **THEN** `s.riff.Spawn` receives `ChatMode: ChatSwitch`, `AgentPreset: ""`, `WindowNameBase: "<window>-fork"` and returns 200.

- **GIVEN** a `gemini` window (`can.fork: false, can.export: false`)
- **WHEN** `POST /api/windows/%407/fork` is called with or without `agent_preset`
- **THEN** the handler returns `404` without invoking `s.riff.Spawn`.

- **GIVEN** an invalid `agent_preset` charset (`../bad`) or unknown preset name (`no-such-preset`)
- **WHEN** `POST /api/windows/%407/fork` is called
- **THEN** the handler returns `400` without invoking `s.riff.Spawn`.

### Test Infrastructure & Stubs

#### R7: Backend and E2E `gig` Stubs
1. `app/backend/internal/testutil/gig.go` SHALL support scripting `gig switch <source> ... --prepare --json` via `GigSwitch` and `GigStub.Switch` (emitting schema-1 success and refusal envelopes, recording calls in `gig-calls.log`), and support `session: {cli, model, effort}` on preset list stubs.
2. `app/frontend/tests/e2e/_gig-stub.ts` SHALL include `fork`, `export`, and `import` booleans on each CLI's `can` object and `session: resolve("session", p)` on every preset row returned by `GET /api/gig/presets`.

- **GIVEN** a Go test configuring `testutil.GigStub{Switch: ...}`
- **WHEN** `riff.PrepareChatSwitch` or `riff.Spawn` invokes `gig switch`
- **THEN** the stub returns the scripted schema-1 JSON envelope (or refusal exit 1/2) and records the exact argv in `ReadGigCalls`.

- **GIVEN** an e2e spec using `stubGig(page)`
- **WHEN** the page fetches `GET /api/gig/presets`
- **THEN** every preset row carries `session: {cli, model, effort}` and every CLI row carries `can.{fork,export,import}`.

## Tasks

### Phase 1: Setup & Metadata

- [x] T001 [P] Add `Session *Applied` to `Preset` and `Fork`/`Export`/`Import` to `CLICan` in `app/backend/internal/gigsettings/types.go`, and add decoding/marshaling tests in `app/backend/internal/gigsettings/gigsettings_test.go` <!-- R1 -->
- [x] T002 [P] Export `Facts.CanImport(name string) bool` in `app/backend/internal/gigfacts/gigfacts.go` and add unit tests across all fixture CLIs and unknown/empty names in `app/backend/internal/gigfacts/gigfacts_test.go` <!-- R2 -->
- [x] T003 [P] Bump `minGigVersion` to `"v0.5.17"` in `app/backend/cmd/xk/doctor_gig.go` and update version-floor assertions and fixtures in `app/backend/cmd/xk/doctor_test.go`, `app/backend/cmd/xk/doctor_agent_hooks_test.go`, `app/backend/cmd/xk/agent_hooks_step_test.go`, `app/backend/cmd/xk/main_test.go`, `app/backend/internal/gigfacts/testdata/gig`, and `app/backend/tests/demo/doctor-gig-version.demo` <!-- R3 -->
- [x] T004 [P] Add `GigSwitch` and `switch)` handling to `app/backend/internal/testutil/gig.go` and add `session` to preset rows plus `can.{fork,export,import}` to `CLIS` in `app/frontend/tests/e2e/_gig-stub.ts` <!-- R7 -->

### Phase 2: Core Implementation

- [x] T005 Extend `ChatMode` with `ChatSwitch`, add closed-set `TransferMode` + `ParseTransferMode`, add `PreparedChatSwitch`, `PrepareChatSwitch`, and pure `switchLauncher` in `app/backend/internal/riff/gig.go`, with unit tests in `app/backend/internal/riff/gig_test.go` <!-- R4 -->
- [x] T006 Implement `ChatSwitch` orchestration in `SpawnObserved` in `app/backend/internal/riff/riff.go` (checkout pre-window prepare, worktree post-`wt create` prepare + `rollbackWorktree`, `@rk_win_agent_preset` stamping, `kimi` prompt-mode typed delivery via `deliverDaemonTask`, `Result.{TransferMode,TargetCLI}`), with unit tests in `app/backend/internal/riff/riff_test.go` and `app/backend/internal/riff/agentpreset_test.go` <!-- R5 -->

### Phase 3: Integration & Edge Cases

- [x] T007 Extend `handleWindowFork` in `app/backend/api/fork.go` with optional `agent_preset` validation (`ValidateAgentPresetName` + `CheckPickedPreset`), widened single-snapshot `CanExport` gate, `forkWindowNameBase` naming helper, and additive `"mode"`/`"targetCli"` response fields, with handler tests in `app/backend/api/fork_test.go` <!-- R6 -->

### Phase 4: Verification

- [x] T008 Run `just lint`, `just test-backend`, `just test-backend-race`, and verify `gig preset ls --json`, `gig clis --json`, and `gig switch --prepare --json` against the installed `gig v0.5.17` binary <!-- R4 -->

## Execution Order

- T001, T002, T003, and T004 are independent and may run in parallel.
- T004 blocks T005 and T006 (riff unit tests rely on `testutil.GigStub.Switch`).
- T005 blocks T006; T006 blocks T007; T007 blocks T008.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `gigsettings.Preset` decodes and marshals `Session *Applied` (`json:"session,omitempty"`) and `gigsettings.CLICan` decodes and marshals `Fork`, `Export`, and `Import` booleans
- [x] A-002 R2: `gigfacts.Facts.CanImport` is exported and returns accurate results across all shipped CLIs (`claude`/`codex`/`pi`/`copilot` true; `agy`/`opencode`/`kimi`/`gemini`/unknown/empty false)
- [x] A-003 R3: `doctor_gig.go` sets `minGigVersion = "v0.5.17"` and all doctor/version-floor tests and fixtures pass against the new floor
- [x] A-004 R4: `riff.ChatSwitch`, `riff.TransferMode` + `ParseTransferMode`, `PrepareChatSwitch`, and `switchLauncher` are implemented and invoke `gig switch` via `gigsettings.Exec` with explicit argv slices
- [x] A-005 R5: `riff.SpawnObserved` supports `ChatSwitch` in both checkout and worktree modes, stamps `@rk_win_agent_preset` when `AgentPreset != ""`, routes `kimi` (`mode == "prompt" && start_prompt == ""`) to `deliverDaemonTask`, and populates `Result.{TransferMode,TargetCLI}`
- [x] A-006 R6: `POST /api/windows/{windowId}/fork` supports optional `agent_preset`, widens Auto forks to `CanExport` → `ChatSwitch`, names switched tabs `<source>-<agentPreset>`, and returns additive `"mode"` and `"targetCli"`
- [x] A-007 R7: `app/backend/internal/testutil/gig.go` stubs `gig switch --prepare --json` and `app/frontend/tests/e2e/_gig-stub.ts` emits preset `session` and CLI `can.{fork,export,import}`

### Behavioral Correctness

- [x] A-008 R5: Existing `ChatFork` fast path (`agent_preset == ""` and `CanFork == true`) still launches via `gig start session --fork <chat> --`, stamps no `@rk_win_agent_preset`, and populates `Result.TransferMode == TransferModeFork`
- [x] A-009 R6: Same-CLI branching for non-native-fork exportable CLIs (`agy`, `opencode`, `kimi`, `copilot`) with no `agent_preset` uses `ChatSwitch` with `AgentPreset: ""` and `<source>-fork` naming
- [x] A-010 R5: Prompt-mode switches with non-empty `StartPrompt` (`opencode`, `agy`) launch `prepared.Argv` directly and do NOT schedule `deliverDaemonTask`

### Scenario Coverage

- [x] A-011 R5: Unit tests exercise checkout-mode `ChatSwitch`, worktree-mode `ChatSwitch` (including `WorktreeSubdir`), worktree rollback on prepare failure, `@rk_win_agent_preset` stamping, and `kimi` typed delivery
- [x] A-012 R6: Handler tests in `api/fork_test.go` exercise cross-preset switches (`claude` → `codex`, `claude` → `opencode-muse`), `agy` same-CLI switch, worktree switch, and `mode`/`targetCli` response fields
- [x] A-013 R4: Live verification against installed `gig v0.5.17` confirms schema-1 compatibility for `gig preset ls --json`, `gig clis --json`, and `gig switch --prepare --json`

### Edge Cases & Error Handling

- [x] A-014 R4: `PrepareChatSwitch` maps missing `gig` to `ErrGigMissing`, exit 1/2 refusals to `ValidationErr` (HTTP 400), and unreadable JSON / wrong schema / empty argv / invalid mode / invalid env key to `SubprocessErr` (HTTP 500)
- [x] A-015 R5: Failed checkout `ChatSwitch` creates zero tmux windows; failed worktree `ChatSwitch` rolls back the created worktree via `wt delete --non-interactive` and preserves `*ExitCodeError` status mapping
- [x] A-016 R6: `handleWindowFork` rejects invalid `agent_preset` charset (400 before `FetchSessions`), unknown preset name via `CheckPickedPreset` (400 before `Spawn`), and non-exportable source `gemini` (404 before `Spawn`)

### Code Quality

- [x] A-017 Pattern consistency: New code follows existing `internal/riff`, `internal/gigsettings`, `internal/gigfacts`, and `api/fork.go` conventions and passes `just lint`, `just test-backend`, and `just test-backend-race`
- [x] A-018 Closed-set enum discipline: `TransferMode` is a named type with `ParseTransferMode` (no raw casts outside `internal/riff`), and switches over `ChatMode` carry `//exhaustive:enforce` with no `default`
- [x] A-019 No unnecessary duplication: Reuses `gigsettings.Exec`, `shellq.QuoteArgv`/`Interactive`/`WithShellFallback`, `whoPreset`, `checkPresetMembership`, `rollbackWorktree`, and `deliverDaemonTask`

### Security

- [x] A-020 R4: Every subprocess call uses `exec.CommandContext` with explicit argv slices and bounded timeouts (`GigSwitchTimeout`), validates `chatRef`/`agentPreset`/env keys before execution, and quotes all `prepared.Argv`/`prepared.Env` tokens via `shellq.QuoteArgv` (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- Backend-only change: PR evidence uses `No evidence: backend API and spawn seam — UI evidence ships in H2` with Go test + live `gig v0.5.17` verification transcript in PR body.

## Deletion Candidates

- `app/backend/internal/riff/riff.go:628-630` (`if opts.Chat != ""` guard inside `spawnAgentPreset`) — `SpawnObserved` now calls `spawnAgentPreset` only in the `opts.Chat == ""` branch, leaving this guard reachable only from `TestSpawnAgentPreset`
- `app/backend/internal/riff/riff.go:565-571` (`if lerr != nil` rollback block after `switchLauncher`) — `PrepareChatSwitch` already rejects empty `Argv` and invalid `Env` keys (`gig.go:369-376`), so `switchLauncher` cannot error on a `PrepareChatSwitch` result

## Deferred Findings

- should-fix — `app/backend/internal/riff/gig.go:322-400` — `reuse-existing-utility`: `PrepareChatSwitch` and `switchEnvelopeError` hand-roll schema-1 JSON envelope decoding instead of reusing `gigsettings.DecodeEnvelope` / `gigsettings.DecodeResult` (`app/backend/internal/gigsettings/client.go:125-142`)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `gig switch --prepare --json` as the sole HexoKit ↔ gig switching seam and keep `ChatFork` fast path when `agent_preset == ""` and `CanFork` is true | Locked by plan `26-12-16-mid-conversation-agent-switching.md` § Decisions and H1 specification | S:95 R:85 A:95 D:95 |
| 2 | Certain | Bump `minGigVersion` in `app/backend/cmd/xk/doctor_gig.go` to `v0.5.17` and update companion version-floor tests/fixtures | `RG` released `gig v0.5.17` (verified locally) and H1 pins to the `RG` release tag | S:95 R:90 A:95 D:95 |
| 3 | Certain | Define `TransferMode` as a named closed-set type with `ParseTransferMode` and enforce exhaustive switches on `ChatMode` | Required by `fab/project/code-quality.md` and `fab/project/code-review.md` | S:90 R:90 A:95 D:95 |
| 4 | Confident | Bound `PrepareChatSwitch` with `GigSwitchTimeout = gigsettings.RefreshTimeout` (15 s) via `gigsettings.Exec` | Matches `gigfacts.ChatExport`'s 15 s bound for OpenCode export while staying well inside `riffSpawnTimeout` (90 s) | S:65 R:85 A:80 D:70 |
| 5 | Confident | Compose `prepared.Env` + `prepared.Argv` via `shellq.QuoteArgv` (`env K=V ...` with validated env keys when `Env` non-empty) wrapped in `shellq.WithShellFallback(shellq.Interactive(...))` | Follows Constitution I (zero shell interpolation) and existing `internal/riff/shell.go` conventions | S:75 R:85 A:85 D:65 |
| 6 | Confident | Resolve `agent_preset == "none"` via `whoPreset` and skip group/workspace preset ladder when `agent_preset == ""` on `ChatSwitch` | Consistent with `CheckPickedPreset` accepting `"none"` and guarantees `agent_preset == ""` routes to `--cli <src.Provider>` | S:70 R:80 A:80 D:75 |
| 7 | Confident | Cap `<sourceWindowName>-<agentPreset>` at `validate.MaxNameLength` (128 bytes, valid UTF-8) via `forkWindowNameBase` | Prevents tmux name-length failures on long source window names while preserving `resolveWindowName` collision suffixing | S:65 R:85 A:80 D:75 |
| 8 | Confident | Omit `"mode"` and `"targetCli"` from `POST /api/windows/{windowId}/fork` JSON response when empty on `riff.Result` | Additive contract preserving existing mock-engine unit tests while populating both fields on real spawns | S:70 R:90 A:80 D:70 |

8 assumptions (3 certain, 5 confident, 0 tentative).
