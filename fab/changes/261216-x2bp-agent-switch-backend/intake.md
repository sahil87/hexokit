# Intake: Mid-Conversation Agent Switching Backend (H1)

**Change**: 261216-x2bp-agent-switch-backend
**Created**: 2026-12-16

## Origin

> Execute step H1 (Backend: gigsettings preset/CLI fields, gigfacts.CanImport, riff gig switch --prepare --json seam + kimi typed delivery, POST /api/windows/{id}/fork agent_preset + widened canExport gate, stubs) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-mid-conversation-agent-switching.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

Initiated as Step **H1** of the two-repo plan `fab/plans/sahil/26-12-16-mid-conversation-agent-switching.md` (`G1 → RG → H1 → H2`). `G1` (`gig switch --prepare --json` + enriched `gig preset ls --json` with `session: {cli, model, effort}`) and `RG` (`gig v0.5.17` installed on this host) are complete. This change delivers **only H1** (HexoKit backend + test/e2e stubs); the `⌘T`/`⌘D` Variant A2 preset strip and `⌘K` switch actions ship separately in **H2**.

### Binding Plan Decisions (do not reopen)

- **100% additive destination model**: Switching or forking never kills or replaces the active pane — every action opens a new tmux window in the same directory (`where=checkout`) or a new worktree (`where=worktree`), leaving the source agent untouched.
- **Target vocabulary is gig presets**: Picking a preset resolves `{cli, model, effort}` for the `session` role and stamps `@rk_win_agent_preset` on the new tab so sub-agents (`worker`, `review`, `fast`) spawned from the tab inherit the preset.
- **HexoKit ↔ gig execution seam is `gig switch --prepare --json`**: HexoKit runs export + import before opening a tmux window (in checkout mode) or after `wt create` with rollback on failure (in worktree mode), surfaces 4xx/5xx failures cleanly with zero orphaned windows/worktrees, and routes `mode == "prompt" && start_prompt == ""` (`kimi`) through the existing `deliverDaemonTask` typed-delivery path.
- **Existing native `ChatFork` fast path stays intact**: When `agent_preset == ""` and `Facts.CanFork(src.Provider)` is true (`claude`, `codex`, `pi`), `POST /api/windows/{windowId}/fork` keeps `ChatMode: riff.ChatFork` (`gig start session --fork <chat> --`) untouched.

## Why

`gig v0.5.17` now ships top-level `gig switch` (including `--prepare --json` across `native`, `canonical`, and `prompt` transfer modes) and enriches `gig preset ls --json` with each preset's resolved `session: {cli, model, effort}` triple, while `gig clis --json` already emits `can.{fork,export,import}`.

Today HexoKit's backend still blocks mid-conversation agent switching in three places:

1. **Preset & CLI capability metadata is truncated at the Go decode boundary**: `internal/gigsettings` drops `Preset.Session` and `CLICan.{Fork,Export,Import}` when forwarding `GET /api/gig/presets`, and `internal/gigfacts` exposes `CanResume`/`CanFork`/`CanExport` but not `CanImport`. Without these fields, the H2 UI cannot display resolved `{cli, model, effort}` or transfer fidelity (`native`/`canonical`/`prompt`) without extra subprocesses.
2. **The spawn engine (`internal/riff`) only knows `ChatResume` and `ChatFork`**: It has no seam to call `gig switch --prepare --json`, compose a prepared `{argv, env}` safely into pane 0, roll back a freshly created worktree on prepare failure, stamp `@rk_win_agent_preset` on switched tabs, or trigger post-boot typed delivery for prompt-mode CLIs with empty `start_prompt` (`kimi`).
3. **`POST /api/windows/{windowId}/fork` only accepts same-CLI native forks**: It rejects `agent_preset` (no param), gates strictly on `CanFork` (blocking `agy`, `copilot`, `opencode`, and `kimi`, which all have `can.export: true`), names every window `<source>-fork`, and omits `mode` and `targetCli` from its response.

Delivering H1 unlocks cross-preset mid-conversation switching and same-CLI branching for export-capable CLIs at the API/engine layer, pins the `gig v0.5.17` doctor floor, and updates both backend and e2e gig stubs so H2 can build the `⌘T`/`⌘D` UI cleanly on top.

## What Changes

### 1. `internal/gigsettings`, `internal/gigfacts`, and `xk doctor` Floor

#### `app/backend/internal/gigsettings/types.go`
- Extend `Preset` with:
  ```go
  Session *Applied `json:"session,omitempty"`
  ```
  so `GET /api/gig/presets` passes each preset's resolved `session` `{cli, model, effort}` straight from `gig preset ls --json` to the SPA with zero extra subprocesses (`nil`/omitted if absent).
- Extend `CLICan` with:
  ```go
  Fork   bool `json:"fork"`
  Export bool `json:"export"`
  Import bool `json:"import"`
  ```
  matching the fields `gig clis --json` already emits alongside `Run`, `Effort`, `Resume`, and `Native`.

#### `app/backend/internal/gigfacts/gigfacts.go`
- Add `CanImport`:
  ```go
  // CanImport reports whether the named CLI can import a chat natively/canonically (can.import).
  func (f Facts) CanImport(name string) bool {
      cli, ok := f.CLI(name)
      return ok && cli.Can.Import
  }
  ```
  alongside `CanResume`, `CanFork`, and `CanExport` (`Can.Import` is already decoded on `gigfacts.Can` and present in `testdata/clis-full.json`).

#### `app/backend/cmd/xk/doctor_gig.go` (and companion version-floor tests/fixtures)
- Bump `minGigVersion` from `"v0.5.3"` to `"v0.5.17"` (the release tag from `RG` that adds `gig switch --prepare --json` and `preset ls --json` `session` metadata), updating the comment on `minGigVersion` to name the new commands/fields.
- Update tests/fixtures asserting the old `v0.5.3` floor (`app/backend/cmd/xk/doctor_test.go`, `app/backend/cmd/xk/doctor_agent_hooks_test.go`, `app/backend/cmd/xk/agent_hooks_step_test.go`, `app/backend/cmd/xk/main_test.go`, `app/backend/internal/gigfacts/testdata/gig`, and `app/backend/tests/demo/doctor-gig-version.demo`) so the suite stays green against the `v0.5.17` floor.

### 2. `internal/riff` — `ChatSwitch`, `TransferMode`, and `PrepareChatSwitch` Seam

#### Closed-set types (`app/backend/internal/riff/gig.go`)
- Extend `ChatMode` with `ChatSwitch`:
  ```go
  const (
      ChatResume ChatMode = "resume"
      ChatFork   ChatMode = "fork"
      ChatSwitch ChatMode = "switch"
  )
  ```
  Update `ParseChatMode` to accept `ChatResume`, `ChatFork`, and `ChatSwitch`, listing all three in its error message. Keep `ChatMode.flag()` used only on `ChatResume`/`ChatFork` (`gig who`/`gig start`).
- Add a named closed-set `TransferMode` type (Code Quality § Go backend closed sets):
  ```go
  type TransferMode string

  const (
      TransferModeFork      TransferMode = "fork"
      TransferModeNative    TransferMode = "native"
      TransferModeCanonical TransferMode = "canonical"
      TransferModePrompt    TransferMode = "prompt"
  )

  func ParseTransferMode(raw string) (TransferMode, error)
  ```
  `ParseTransferMode` accepts `"fork"`, `"native"`, `"canonical"`, and `"prompt"`, returning an error naming the valid values for anything else.
- Add `TransferMode TransferMode` and `TargetCLI string` fields to `riff.Result` (`app/backend/internal/riff/riff.go`).
  - For `ChatFork`: `Result.TransferMode = TransferModeFork`, `Result.TargetCLI = agent.CLIName()`.
  - For `ChatSwitch`: `Result.TransferMode = prepared.Mode` (parsed via `ParseTransferMode`), `Result.TargetCLI = prepared.CLI`.
  - For `ChatResume` and fresh agent spawns: `Result.TransferMode = ""`, `Result.TargetCLI = agent.CLIName()`.

#### `PreparedChatSwitch` & `PrepareChatSwitch` (`app/backend/internal/riff/gig.go`)
- Add `PreparedChatSwitch`:
  ```go
  type PreparedChatSwitch struct {
      Mode        TransferMode      // native | canonical | prompt
      ExportID    string            // stored export id (e.g. 261215-k8m2p4)
      CLI         string            // resolved target CLI name
      Model       string            // resolved target model
      Effort      string            // resolved target effort
      Chat        string            // target <cli>:<uuid> in native/canonical modes; "" in prompt mode
      Path        string            // target session file or transcript.md path
      Cwd         string            // resolved target working directory
      Argv        []string          // launch argv built by gig switch --prepare
      Env         map[string]string // extra environment entries for the target launch
      StartPrompt StartPrompt       // parsed via ParseStartPrompt
      Prompt      string            // handoff prompt text in prompt mode ("" otherwise)
  }
  ```
- Add `PrepareChatSwitch(ctx context.Context, repoRoot, chatRef, agentPreset, fallbackCLI, targetDir string) (*PreparedChatSwitch, error)`:
  - Validates `chatRef` with `gigfacts.ValidChatRef(chatRef)` (returns `ValidationErr` if invalid) and rejects empty `targetDir` (returns `ValidationErr`).
  - Resolves `agentPreset`: if `agentPreset != ""`, validate charset with `validate.ValidateAgentPresetName(agentPreset)` (returning `ValidationErr` on failure) and pass through `whoPreset(ctx, repoRoot, agentPreset)` so reserved `"none"` resolves to gig's built-in preset name.
  - Constructs explicit argv slice (Constitution I — never shell strings):
    - When resolved preset is non-empty:
      `[]string{"switch", chatRef, "--preset", preset, "--cwd", targetDir, "--prepare", "--json"}`
    - When `agentPreset == ""` (or `whoPreset` fell back to empty):
      requires non-empty `fallbackCLI` (else returns `ValidationErr`) and builds:
      `[]string{"switch", chatRef, "--cli", fallbackCLI, "--cwd", targetDir, "--prepare", "--json"}`
  - Executes through `gigsettings.Exec` with `Dir: repoRoot` and `Timeout: GigSwitchTimeout` (`gigsettings.RefreshTimeout` = 15 s, matching `gigfacts.ChatExport` so OpenCode export + import never hits the 5 s metadata timeout while staying well inside `riffSpawnTimeout` = 90 s; `TMUX` and `TMUX_PANE` stripped by `gigsettings.Exec`).
  - Error mapping:
    - `errors.Is(err, ErrGigMissing)` → `gigMissingErr()` (maps to 500 via `riffStatusForError`)
    - `*gigsettings.ExitError` with `Code == 2` (usage error) or `Code == 1` carrying a schema-1 error envelope → `ValidationErr("xk riff: gig switch refused: %v", exitErr)` (extracting `error.message` from the schema-1 envelope when present so the caller gets gig's clean message; maps to 400 via `riffStatusForError`)
    - Any other exec failure / timeout / invalid JSON / wrong schema / empty `argv` / invalid `mode` (only `native`, `canonical`, `prompt` accepted for `switch`) → `SubprocessErr` (maps to 500).
  - Decodes the schema-1 `gig switch --prepare --json` envelope:
    ```json
    {
      "schema": 1,
      "result": {
        "mode": "canonical",
        "export_id": "261215-k8m2p4",
        "origin": { "cli": "claude", "id": "6f1c2a9e-...", "cwd": "/repo" },
        "cli": "codex",
        "model": "gpt-6.3-astra",
        "effort": "high",
        "chat": "codex:9a12b3c4-...",
        "path": "/home/user/.codex/sessions/.../rollout-...-9a12b3c4.jsonl",
        "cwd": "/repo-wt",
        "argv": ["codex", "resume", "9a12b3c4-...", "-m", "gpt-6.3-astra"],
        "env": {},
        "start_prompt": "argument",
        "prompt": null,
        "transcript_path": "...",
        "summary_path": null
      },
      "warnings": []
    }
    ```
    Note: JSON `null` for `chat` or `prompt` decodes cleanly to `""` in Go `string` fields (or via `*string` deref).

#### Safe argv + env composition (`app/backend/internal/riff/gig.go` & `shell.go`)
- Add a pure helper `switchLauncher(argv []string, env map[string]string) (string, error)`:
  - Validates `len(argv) > 0` and validates every key in `env` against `^[A-Za-z_][A-Za-z0-9_]*$` (Constitution I — rejects invalid env key names with `SubprocessErr`).
  - When `len(env) == 0`: returns `shellq.QuoteArgv(argv)`.
  - When `len(env) > 0`: sorts keys deterministically, builds `cmdArgv := append([]string{"env"}, sorted "K=V"...)` followed by `argv...`, and returns `shellq.QuoteArgv(cmdArgv)` so every env assignment and argument is single-quoted as a literal word — zero shell interpolation.
- Pane 0 passes through existing `taskPaneShellString` → `buildSkillShellString` → `shellq.WithShellFallback(shellq.Interactive(spec.Launcher))`.

#### `SpawnObserved` orchestration for `ChatSwitch` (`app/backend/internal/riff/riff.go`)
- Update chat validation in `SpawnObserved`:
  - Accept `ChatResume`, `ChatFork`, and `ChatSwitch` (using `//exhaustive:enforce` on `switch opts.ChatMode`).
  - On `ChatSwitch`, validate `opts.AgentPreset` charset via `validate.ValidateAgentPresetName` when non-empty BEFORE any subprocess (`wt create` or `gig switch`). Do **not** run the group/workspace preset ladder (`ResolveAgentPreset`) when `opts.AgentPreset == ""` — empty `AgentPreset` means Auto / same-CLI switch via `--cli <srcProvider>`.
  - Fallback CLI for `ChatSwitch` when `opts.AgentPreset == ""` is the provider prefix before `:` in `opts.Chat` (already validated by `gigfacts.ValidChatRef`).
- Execution ordering:
  - **Checkout mode (`opts.isCheckout()`):**
    1. Run `PrepareChatSwitch(ctx, opts.RepoRoot, opts.Chat, opts.AgentPreset, fallbackCLI, opts.RepoRoot)` **before** opening any tmux window.
    2. Failure returns immediately (`ValidationErr` or `SubprocessErr`) with zero tmux calls and zero orphaned windows.
  - **Worktree mode (`!opts.isCheckout()`):**
    1. Skip `gig who` before `wt create` (validation of `Chat`, `ChatMode`, `AgentPreset` charset, `WorktreeSubdir`, `RiffPreset` still runs before `wt create`).
    2. Run `runWtCreate(ctx, spec, spec.Passthrough)` so `created.Path` exists.
    3. Compute `windowRoot = worktreeWindowRoot(created.Path, opts.WorktreeSubdir)`.
    4. Run caller `prepare(ctx, created.Path)` hook if provided (existing rollback on error).
    5. Run `PrepareChatSwitch(ctx, opts.RepoRoot, opts.Chat, opts.AgentPreset, fallbackCLI, windowRoot)`.
    6. If `PrepareChatSwitch` fails, call `rollbackWorktree(spec, created.Path)` and return `Result{WorktreePath: created.Path}, errors.Join(switchErr, rollbackErr)` so no orphaned worktree is left behind. Note: when wrapping `switchErr` with `errors.Join`, `errors.As(err, &ece)` still preserves `*ExitCodeError` for `riffStatusForError`!
- Spec finalization for `ChatSwitch` (once `prepared` is returned):
  - `spec.Launcher` = `switchLauncher(prepared.Argv, prepared.Env)`.
  - `spec.Provider` = `path.Base(prepared.Argv[0])`.
  - `spec.StartPrompt` = `prepared.StartPrompt`.
  - `@rk_win_agent_preset` stamping: set `spec.AgentPreset = opts.AgentPreset` whenever `opts.AgentPreset != ""` (same `stampAgentPreset` behavior as fresh `riff.Spawn`; `ChatResume` and `ChatFork` continue to leave `spec.AgentPreset = ""`).
  - Pane 0 / `kimi` typed delivery:
    - When `prepared.Mode == TransferModePrompt && prepared.StartPrompt == StartPromptNone && prepared.Prompt != ""` (e.g., `kimi`):
      set `spec.Panes = []PaneSpec{{Kind: PaneKindSkill, Value: prepared.Prompt}}`.
      Because `spec.StartPrompt == StartPromptNone`, `taskDeliveryMode(StartPromptNone, prepared.Prompt)` evaluates to `deliveryTyped`: `taskPaneShellString` launches `spec.Launcher` bare (wrapped in `shellq.WithShellFallback(shellq.Interactive(...))`), and after `spawnRiffReturningName` succeeds, `deliverDaemonTask(spec, name, paneID)` schedules the existing 40 s background `deliverTaskAsyncFn` typed-delivery path with `prepared.Prompt`!
      Do **not** pass `prepared.Prompt` through `ApplySkillPrefix` (it is a generated handoff prompt, not a slash skill).
    - For all other `ChatSwitch` cases (`native`, `canonical`, or `prompt` with non-empty `StartPrompt` where `gig switch --prepare` already embedded the prompt into `prepared.Argv`):
      set `spec.Panes = []PaneSpec{{Kind: PaneKindSkill, Value: ""}}` so `taskDeliveryMode` is `deliveryNone` and `deliverDaemonTask` is a no-op.
- Existing `ChatFork` and `ChatResume` paths remain completely untouched (except `Result.TransferMode = TransferModeFork` for `ChatFork` and `Result.TargetCLI = agent.CLIName()`).

### 3. `POST /api/windows/{windowId}/fork` (`app/backend/api/fork.go`)

- **Query parameters**:
  ```
  POST /api/windows/{windowId}/fork?server=<name>[&where=checkout|worktree][&detached=true|false][&agent_preset=<name>]
  ```
  Endpoint remains window-keyed and body-less (Constitution IX & X).
- **Early validation (400 before any subprocess / `FetchSessions`)**:
  - `parseWindowID`, `rejectDaemonWorkspaceCreate`, `where`, `detached` (unchanged).
  - Read `agentPreset := r.URL.Query().Get("agent_preset")`. When `agentPreset != ""`, validate charset via `validate.ValidateAgentPresetName(agentPreset)` → `400` on failure before `resolveForkSource`.
- **Single coherent facts snapshot + widened capability gate**:
  - After `resolveForkSource` locates the window and confirms `src.Provider != ""`, read `facts := s.factsSnapshot().Facts` once (coherent within the request):
    - **When `agentPreset != ""`**:
      - Require `facts.CanExport(src.Provider)`. If false → `404` (`fmt.Sprintf("cannot export a %q chat — %s cannot export chats", src.Provider, src.Provider)`).
      - Set `chatMode = riff.ChatSwitch`, `opts.AgentPreset = agentPreset`.
    - **When `agentPreset == ""`**:
      - If `facts.CanFork(src.Provider)`: keep `chatMode = riff.ChatFork` (unchanged native fast path).
      - Else if `facts.CanExport(src.Provider)`: set `chatMode = riff.ChatSwitch` (with `opts.AgentPreset = ""`, falling back to `--cli <src.Provider>` inside `riff`), unlocking same-CLI chat branching for `copilot`, `agy`, `opencode`, and `kimi`.
      - Else: `404` (`fmt.Sprintf("cannot fork or export a %q chat — %s cannot fork or export chats", src.Provider, src.Provider)`).
  - Keep `gigfacts.ValidChatRef(src.Provider + ":" + src.Ref)` check (`404` on malformed ref) and `config.FindGitRoot(src.Cwd)` check (`400` if not in a git repo).
  - **Preset membership check**: when `agentPreset != ""`, call `s.checkPresetMembership(r.Context(), agentPreset, gitRoot)` (which delegates to `riff.CheckPickedPreset`) → `400` before `s.riff.Spawn` if the preset is unknown (matching `POST /api/riff` in `api/riff.go`).
- **Window naming base**:
  - When `agentPreset == ""`: keep `src.WindowName + "-fork"` (`forkWindowNameSuffix`).
  - When `agentPreset != ""`: `<src.WindowName>-<agentPreset>`, sanitized/capped via a pure helper `forkWindowNameBase(windowName, agentPreset string) string` (respecting `validate.MaxNameLength`, preserving valid UTF-8, and letting `riff`'s `resolveWindowName` apply `-2`, `-3`, … collision suffixing).
- **Additive 200 JSON response fields**:
  ```json
  {
    "server": "work",
    "session": "dev",
    "window": "feature-work-codex",
    "windowId": "@9",
    "worktreePath": "/path/to/wt",
    "mode": "canonical",
    "targetCli": "codex"
  }
  ```
  Include `"mode"` when `res.TransferMode != ""` and `"targetCli"` when `res.TargetCLI != ""` (additive — existing keys `server`, `session`, `window`, `windowId`, optional `worktreePath` are unchanged).

### 4. Test & E2E Stubs, Unit Tests, and Verification

- **`app/backend/internal/testutil/gig.go`**:
  - Add `GigSwitch` struct + `JSON()` helper modeling `gig switch --prepare --json` (fields: `Mode`, `ExportID`, `CLI`, `Model`, `Effort`, `Chat`, `Path`, `Cwd`, `Argv`, `Env`, `StartPrompt`, `Prompt`, `Exit`, `Message`, `Raw`).
  - Add `Switch map[string]GigSwitch` on `GigStub` (keyed by `<source>` ref, or `<source>|<preset>` / `<source>|--cli:<cli>` or a clean key + default fallback matching `WhoResume`/`WhoFork`'s pattern) and emit the `switch)` case arm in `writeGig` that parses `$2` (source), `--preset`, `--cli`, `--cwd`, and returns scripted JSON envelopes or refusals (exit 1/2 with schema-1 error envelope on stdout + message on stderr).
  - Support `session: {cli, model, effort}` in preset list test fixtures/helpers where applicable.
- **`app/frontend/tests/e2e/_gig-stub.ts`**:
  - Extend `CliDef.can` with `fork: boolean; export: boolean; import: boolean` (accurate per CLI: `claude`/`codex`: `fork: true, export: true, import: true`; `agy`/`kimi`: `fork: false, export: true, import: false`).
  - Extend `rows()` in `stubGig` to include `session: resolve("session", p)` on every preset row (shipped, user, and repo) so `GET /api/gig/presets` matches `gig v0.5.17`'s `preset ls --json` shape.
- **Go unit & handler tests**:
  - `app/backend/internal/gigsettings/gigsettings_test.go`: decoding `Preset.Session` (present and omitted/null) and `CLICan.{Fork,Export,Import}`.
  - `app/backend/internal/gigfacts/gigfacts_test.go`: `Facts.CanImport` across all 8 fixture CLIs and unknown/empty names.
  - `app/backend/internal/riff/gig_test.go` & `riff_test.go` & `agentpreset_test.go`:
    - `ParseChatMode` (`resume`, `fork`, `switch`, invalid) and `ParseTransferMode` (`fork`, `native`, `canonical`, `prompt`, invalid).
    - `PrepareChatSwitch` argv building (`--preset` vs `--cli`, `"none"` → built-in preset), schema-1 decoding (native/canonical/prompt, `env`, null `chat`/`prompt`), refusal exit 1/2 → `ValidationErr`, missing gig → `ErrGigMissing`, invalid schema/empty argv/invalid env key → `SubprocessErr`.
    - `Spawn` with `ChatSwitch` in checkout mode (runs `gig switch` before tmux; failure creates zero windows; stamps `@rk_win_agent_preset` when `AgentPreset != ""`; omits stamp when `AgentPreset == ""`; returns `TransferMode` and `TargetCLI`).
    - `Spawn` with `ChatSwitch` in worktree mode (runs `wt create` first, passes `windowRoot` incl. `WorktreeSubdir` as `--cwd` to `gig switch`, rolls back worktree via `wt delete` if `gig switch` fails).
    - `Spawn` with `ChatSwitch` in `kimi` prompt mode (`mode: "prompt"`, `start_prompt: ""`, `prompt: "..."`): launches pane 0 bare and triggers `deliverTaskAsyncFn` with `prepared.Prompt`; prompt mode with non-empty `start_prompt` (`opencode`/`agy`) does NOT trigger typed delivery.
  - `app/backend/api/fork_test.go`:
    - Invalid `agent_preset` charset → 400 (engine not called, `FetchSessions` not called).
    - Unknown `agent_preset` failing `CheckPickedPreset` → 400 (engine not called).
    - Non-exportable source (`gemini`) with `agent_preset` → 404 (engine not called).
    - Non-forkable, non-exportable source (`gemini`) without `agent_preset` → 404 naming fork/export.
    - Non-forkable, exportable source (`agy` / `opencode` / `kimi` / `copilot`, `canFork=false, canExport=true`) without `agent_preset` → 200 with `ChatMode: riff.ChatSwitch`, `AgentPreset: ""`, `WindowNameBase: "<name>-fork"`.
    - Cross-preset switch (`claude` → `agent_preset=codex`, `claude` → `agent_preset=opencode-muse`) in both `checkout` and `worktree` modes → 200 with `ChatMode: riff.ChatSwitch`, `AgentPreset: "<preset>"`, `WindowNameBase: "<name>-<preset>"`, response carrying `"mode"` and `"targetCli"`.
    - Existing same-CLI native fork (`claude` / `codex` without `agent_preset`) stays `ChatMode: riff.ChatFork` and returns `"mode": "fork"` / `"targetCli"` when populated by the engine.
- **Verification gates**: `just lint`, `just test-backend`, `just test-backend-race`, plus a manual smoke check against the live `gig v0.5.17` binary (`gig preset ls --json` and `gig switch --prepare --json`).
- **PR Evidence**: Backend-only change (`No evidence: backend API and spawn seam — UI evidence ships in H2`), with Go test results and live `gig v0.5.17` verification transcript in the PR body.

## Affected Memory

- `hexokit/xk-riff`: (modify) Document `ChatSwitch` mode, `TransferMode` closed set, `PrepareChatSwitch` (`gig switch --prepare --json`), checkout vs worktree preparation order with rollback, `@rk_win_agent_preset` stamping on switch, `kimi` prompt-mode typed delivery, and `Result.{TransferMode,TargetCLI}`
- `hexokit/api-and-sockets`: (modify) Document `POST /api/windows/{windowId}/fork` optional `agent_preset` param, widened `canExport` gate, `<source>-<agentPreset>` window naming, additive `mode`/`targetCli` response fields, and enriched `GET /api/gig/presets` (`Preset.Session`, `CLICan.{Fork,Export,Import}`)
- `hexokit/architecture/backend-packages`: (modify) Document `gigfacts.Facts.CanImport`, `gigsettings` `Preset.Session` / `CLICan.{Fork,Export,Import}`, and `internal/riff` `ChatSwitch` / `PrepareChatSwitch`
- `hexokit/architecture/cli`: (modify) Update `xk doctor` `gig version` row to reflect the `v0.5.17` minimum version floor

## Impact

- **Go backend**:
  - `app/backend/internal/gigsettings/types.go`, `gigsettings_test.go`
  - `app/backend/internal/gigfacts/gigfacts.go`, `gigfacts_test.go`, `testdata/gig`
  - `app/backend/cmd/xk/doctor_gig.go`, `doctor_test.go`, `doctor_agent_hooks_test.go`, `agent_hooks_step_test.go`, `main_test.go`
  - `app/backend/tests/demo/doctor-gig-version.demo`
  - `app/backend/internal/riff/gig.go`, `riff.go`, `gig_test.go`, `riff_test.go`, `agentpreset_test.go`
  - `app/backend/api/fork.go`, `fork_test.go`
  - `app/backend/internal/testutil/gig.go`
- **Frontend e2e stub only** (no SPA runtime changes in H1):
  - `app/frontend/tests/e2e/_gig-stub.ts`
- **External dependency**: requires `gig >= v0.5.17` (already released and installed on this host).

## Open Questions

None — all architectural and API decisions are locked by `fab/plans/sahil/26-12-16-mid-conversation-agent-switching.md` and the existing `internal/riff` / `api/fork.go` conventions.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `gig switch --prepare --json` as the sole HexoKit ↔ gig switching seam and keep `ChatFork` fast path when `agent_preset == ""` and `CanFork` is true | Locked by plan `26-12-16-mid-conversation-agent-switching.md` § Decisions and H1 specification | S:95 R:85 A:95 D:95 |
| 2 | Certain | Bump `minGigVersion` in `app/backend/cmd/xk/doctor_gig.go` to `v0.5.17` and update version-floor test fixtures | `RG` released `gig v0.5.17` (verified locally via `gig --version`) and H1 requires pinning to the `RG` release tag | S:95 R:90 A:95 D:95 |
| 3 | Certain | Define `TransferMode` as a named closed-set type with `ParseTransferMode` (`fork`, `native`, `canonical`, `prompt`) and enforce exhaustive switches on `ChatMode` | Required by `fab/project/code-quality.md` (closed sets must be named types with `Parse`) and `fab/project/code-review.md` (`//exhaustive:enforce`) | S:90 R:90 A:95 D:95 |
| 4 | Confident | Bound `PrepareChatSwitch` with `GigSwitchTimeout = gigsettings.RefreshTimeout` (15 s) via `gigsettings.Exec` (stripping `TMUX`/`TMUX_PANE`) | Matches `gigfacts.ChatExport`'s 15 s timeout for OpenCode export subprocesses while staying well inside `riffSpawnTimeout` (90 s) and honoring Constitution I | S:65 R:85 A:80 D:70 |
| 5 | Confident | Compose `prepared.Env` + `prepared.Argv` via `shellq.QuoteArgv` (with `env K=V ...` when `env` is non-empty and keys validated against `^[A-Za-z_][A-Za-z0-9_]*$`) wrapped in `shellq.WithShellFallback(shellq.Interactive(...))` | Follows Constitution I (zero raw shell interpolation) and existing `internal/riff/shell.go` interactive + shell-fallback conventions | S:75 R:85 A:85 D:65 |
| 6 | Confident | Map `agent_preset == "none"` through `whoPreset` to gig's built-in preset and skip the group/workspace preset ladder when `agent_preset == ""` on `ChatSwitch` | Consistent with `CheckPickedPreset` accepting `"none"` and ensures `agent_preset == ""` always means Auto / same-CLI switch via `--cli <src.Provider>` | S:70 R:80 A:80 D:75 |
| 7 | Confident | Cap `<sourceWindowName>-<agentPreset>` at `validate.MaxNameLength` (128 bytes, valid UTF-8) via a pure `forkWindowNameBase` helper, letting `resolveWindowName` handle `-2`/`-3` collisions | `agentPreset` already passes `ValidateAgentPresetName` (safe charset); capping prevents tmux name-length errors on long source window names | S:65 R:85 A:80 D:75 |
| 8 | Confident | Omit `"mode"` and `"targetCli"` in `POST /api/windows/{windowId}/fork` JSON response only when empty on `riff.Result` | Additive contract: real spawns always populate both fields while existing mock-engine unit tests with minimal `riff.Result` fixtures remain valid | S:70 R:90 A:80 D:70 |

8 assumptions (3 certain, 5 confident, 0 tentative, 0 unresolved).
