# Plan: hexokit asks gig

**Change**: 261202-lous-hexokit-asks-gig
**Intake**: `intake.md`

> Binding external context: the plan `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-01-gig-first-cut.md`. Its § Decisions, § Reference (the contracts) and § Rules for the operator apply to this change. Only the **H1** Brief is in scope.

## Requirements

### Spawn: launcher resolution through gig

#### R1: Interactive launcher from `gig who <role> --json`
`internal/riff` SHALL resolve the interactive launcher and skill prefix by running `gig who <role> [--preset <name>] --json` with `exec.CommandContext`, under a bounded timeout, with `cmd.Dir = repoRoot` (when non-empty), reading stdout only. It SHALL parse the envelope `{schema:1, result:{command:{start,run,prompt}, env, can, skill_prefix, cli, …}}`. It SHALL treat `schema != 1`, a missing `result`, or an empty `command.start` as failure. The launcher SHALL be `shellq.QuoteArgv(result.command.start)`, preceded by one `NAME="$REF"` assignment per `result.env` entry (names sorted). `SkillPrefix` SHALL be `result.skill_prefix`, and `/` when empty. hexokit SHALL NOT invoke `fab agent` anywhere.

- **GIVEN** a fake `gig` returning `command.start = ["codex","-m","gpt-6-astra"]` and `skill_prefix: "$"`
- **WHEN** `ResolveAgent(ctx, repo, "session", "")` runs
- **THEN** the launcher is `codex -m gpt-6-astra` and the prefix is `$`
- **AND** the fake gig recorded argv `who session --json`, with cwd = repo

- **GIVEN** `env: {"OPENAI_API_KEY": "$MOONSHOT_KEY"}` and `start = ["kimi","--auto"]`
- **WHEN** resolved
- **THEN** the launcher is `OPENAI_API_KEY="$MOONSHOT_KEY" kimi --auto`, and `LauncherCommandName` of it is `kimi`

#### R2: Headless launcher from `command.run` by prompt mode
`ResolveHeadlessAgent` SHALL build the launcher from `result.command.run`. When `prompt` is `stdin`, the launcher SHALL be the quoted argv. When `prompt` is `argument`, it SHALL be the quoted argv followed by ` "$(cat)"`. When `prompt` is `flag:<name>`, it SHALL be the quoted argv followed by ` <name> "$(cat)"`. The same leading env assignments as R1 SHALL apply. When `can.run` is false or `command.run` is empty, it SHALL return `DefaultHeadlessLauncher` and log a warning.

- **GIVEN** `run = ["kimi"]`, `prompt = "flag:-p"`
- **WHEN** `ResolveHeadlessAgent(ctx, dir, "quick", "")` runs
- **THEN** the launcher is `kimi -p "$(cat)"`

- **GIVEN** `can.run = false`
- **THEN** the result is `DefaultHeadlessLauncher`

#### R3: Preset passing, stale-name retry, hook isolation
The ladder name, when non-empty, SHALL be passed as `--preset <name>`. A name of `none` SHALL be passed as `--preset claude`. If gig exits non-zero while `--preset` was passed, resolution SHALL retry exactly once without `--preset` and log a warning naming the preset. The gig exec's environment SHALL NOT contain `TMUX_PANE` or `TMUX`, so the `hexokit` context hook never answers for the caller's own pane.

- **GIVEN** a fake gig that exits 1 for `--preset codex-review` and succeeds without it
- **WHEN** `ResolveAgent(ctx, repo, "session", "codex-review")` runs
- **THEN** the second call omits `--preset`, and its launcher is used

- **GIVEN** `TMUX_PANE=%9` and `TMUX=/tmp/x,1,0` in the process env
- **WHEN** gig is invoked
- **THEN** the env the fake gig recorded has neither variable

#### R4: gig-missing fallback
When gig is absent from `PATH`, times out, exits non-zero after the retry, or prints a malformed envelope, `ResolveAgent` SHALL return `{DefaultLauncher, "/"}` and `ResolveHeadlessAgent` SHALL return `DefaultHeadlessLauncher`. Resolution never errors.

- **GIVEN** `PATH` with no `gig`
- **WHEN** `ResolveAgent` and `ResolveHeadlessAgent` run
- **THEN** they return the defaults

### Removal of the environment-variable seam

#### R5: No `FAB_AGENT_PRESET`
hexokit SHALL NOT set or pass `FAB_AGENT_PRESET` anywhere: not on the resolver exec, not as `-e` on `new-window` or `split-window` or the `new-window -P` capture, not on the operator window, and not on the operator run window. `AgentPresetEnv`/`AgentPresetEnvEntry`/`presetEnvArgs` SHALL be removed. `internal/fabsysconfig` (Settings, H2) is exempt.

- **GIVEN** a spawn whose ladder resolves `claude-codex`
- **WHEN** the tmux argv is built
- **THEN** no argv contains `-e` or `FAB_AGENT_PRESET`

### Roles

#### R6: Role mapping per launch site
Spawned agent tabs (API spawn, `rk riff` CLI, autopilot skill prefix) SHALL resolve role `session`, with the dialog's role passed through when given. The operator chat window SHALL resolve `session`. Operator unattended runs SHALL resolve headless `quick`. `rk tutorial` SHALL resolve `quick`, and its flag becomes `--role`, default `quick`. Tab auto-naming is unchanged: it is delivered into the operator chat and launches nothing.

- **GIVEN** a fake gig recording argv
- **WHEN** each site resolves
- **THEN** the recorded role is `session` (spawn, CLI riff, autopilot, operator chat) or `quick` (operator run, tutorial)

#### R7: Spawn dialog role list from `gig role ls`
`GET /api/riff/presets` SHALL return `roles: [<names>]` from `gig role ls --json` (`result[].name`, gig's order), not gated on a fab project, and `[]` when gig is missing or fails. `POST /api/riff` SHALL accept `role` (validated by the gig name rule `^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`). The `tier` field and `fabconfig.ReadTiers` reading SHALL be removed. The dialog SHALL label the field "Agent Role:", use `aria-label="Agent role"`, default to `session`, send `role`, and hide the field when the list is empty.

- **GIVEN** a fake gig whose `role ls --json` lists session, worker, review, quick
- **WHEN** the preflight is fetched
- **THEN** `roles` equals those four names in order

- **GIVEN** the dialog is open with roles listed
- **WHEN** the user picks `review` and spawns
- **THEN** the request body carries `role: "review"`

### Tab-level preset storage

#### R8: `@rk_win_agent_preset` window option
A window-scoped option `@rk_win_agent_preset` (const `tmux.WindowAgentPresetOption`) SHALL exist. It SHALL have setters in `internal/tmux` that validate the name, appear in the window list format and in `WindowInfo` as JSON `agentPreset` (omitempty), reach the frontend window type, and be registered in `docs/memory/run-kit/tmux-sessions.md`'s option registry.

- **GIVEN** a window with `@rk_win_agent_preset=claude-kimi`
- **WHEN** sessions are fetched
- **THEN** that window's `WindowInfo.AgentPreset` is `claude-kimi`

#### R9: Spawn stamps a one-off pick
A spawn whose **explicit** pick (dialog `agentPreset`, or `rk riff --agent-preset`) is non-empty SHALL set `@rk_win_agent_preset=<pick>` on the new window. Inherited group or workspace names SHALL NOT be stamped. Resume and fork spawns stamp nothing. A stamp failure is a warning, not a spawn failure.

- **GIVEN** a spawn with explicit pick `claude-codex`
- **WHEN** the window is created
- **THEN** a `set-option -w … @rk_win_agent_preset claude-codex` (or equivalent) runs against that window, and no `-e` env is passed

- **GIVEN** a spawn with no explicit pick whose group sets `codex`
- **THEN** no tab option is written

#### R10: Snapshot round trip
Layout snapshot capture SHALL record the window's `@rk_win_agent_preset` as `agentPreset`. Restore SHALL re-set it. A snapshot without the field SHALL restore with the option unset.

- **GIVEN** a captured window with `agentPreset: "codex"`
- **WHEN** the restore ops are built
- **THEN** they include `@rk_win_agent_preset = codex`

### The context hook

#### R11: Hidden `gig-context` command
A hidden command `gig-context` (`Hidden: true`, `app/backend/cmd/rk/gig_context.go`) SHALL do the following:

- Read `$TMUX_PANE` and `$TMUX`. If either is empty, print nothing and exit 0.
- Query tmux directly, never the daemon, through `internal/tmux` helpers, with a ~200 ms context timeout. The query targets the pane's tab option, group option and workspace (server-scoped) option, the window name, the session name, and the server label.
- Print exactly one JSON line `{"preset":"<name>","source":"tab <window>"|"group <session>"|"workspace <server>"}` for the first non-empty, allowlist-valid value in that order. A stored `none` answers `claude`.
- Print nothing and exit 0 when nothing is set, a value is invalid, or tmux fails or times out.
- Tolerate stdin, the `{"role","cwd"}` JSON gig writes, without requiring it.

- **GIVEN** a pane whose window has `claude-codex` and whose session has `codex`
- **WHEN** `rk gig-context` runs inside it
- **THEN** stdout is `{"preset":"claude-codex","source":"tab <window name>"}`

- **GIVEN** no `TMUX_PANE`
- **THEN** stdout is empty and the exit code is 0

### Setup and doctor

#### R12: `rk agent setup` registers the hook
`rk agent setup` SHALL run `gig hook add hexokit -- xk gig-context` (and `gig hook rm hexokit` under `--uninstall`). It runs through `exec.CommandContext` with a timeout and honors `--dry-run`, which writes nothing and reports the command. When gig is not on `PATH` it SHALL print a one-line skip note and continue. A gig failure SHALL be reported on stderr and SHALL NOT abort the other setup artifacts. The daemon SHALL NOT register the hook.

- **GIVEN** a fake gig on `PATH`
- **WHEN** `rk agent setup --yes` runs
- **THEN** the fake gig recorded `hook add hexokit -- xk gig-context`

#### R13: `rk doctor` gig context hook row
`rk doctor` SHALL report a `gig context hook` row from `gig hook ls --json`, with these states:

| State | Result |
|---|---|
| gig not installed | OK, with a note that it was skipped |
| `hexokit` registered with argv `["xk","gig-context"]` | OK |
| `hexokit` absent | FAIL, hint `run rk agent setup` |
| `hexokit` with a different argv | FAIL, hint to re-register via `rk agent setup` |
| `ls` error or malformed JSON | FAIL, gig's message in the hint |

- **GIVEN** each state's fake gig
- **WHEN** the check runs
- **THEN** OK, FAIL and the hint match the table

### Process and docs

#### R14: Tests first, separately committed
Failing tests covering R1–R13 SHALL be committed first, in a commit whose message starts with `test:`, before any implementation commit. Go tests SHALL use a fake `gig` stub on `PATH` with `$HOME` at a temp dir. No test touches the real `~/.config/gig/` or a live hexokit or tmux server.

- **GIVEN** the branch history
- **WHEN** inspected
- **THEN** a `test:` commit precedes the implementation commits and contains only test files (plus the minimal stubs needed to compile, if unavoidable)

#### R15: Docs and help updated with the code
Help text (`rk riff --agent-preset`, `rk agent setup`, `rk tutorial --role`), help-dump expectations, the `rk` skill bundle (`app/backend/cmd/rk/skill/`, `docs/site/skill*`) and `README.md` SHALL drop `FAB_AGENT_PRESET` and `fab agent` launcher wording, and SHALL describe gig resolution where they describe launcher resolution. No doc SHALL describe a command that does not exist.

- **GIVEN** the repo after apply
- **WHEN** grepping non-test, non-fab, non-memory sources for `FAB_AGENT_PRESET`
- **THEN** only `internal/fabsysconfig` (H2-owned) matches

#### R16: Spawn-path preset list and membership through gig
The spawn path SHALL list presets with `gig preset ls --json` (`result[]` of `{name, source, description, extends?, default}`), through a helper in `internal/riff/gig.go` beside `ListRoles` that strips `TMUX_PANE`/`TMUX` in the same way. It is used in three places:

- The spawn dialog preflight's `agent_presets`, emitted in the existing `{name, description, source}` shape. The field is omitted when gig is missing or fails, as it is today.
- The explicit-pick membership check in `api/riff.go` (`checkPresetMembership`).
- The explicit-pick membership check in `cmd/rk/riff.go` (`checkRiffAgentPreset`).

`none` is always accepted. When gig is missing or the list fails, the membership check SHALL be skipped and the stale-preset retry (R3) covers the spawn. The spawn path SHALL NOT call `fab agent presets` (or any `fab agent` subcommand). `internal/fabsysconfig` stays only for Settings > Agents (H2).

- **GIVEN** a fake gig whose `preset ls --json` lists `claude` and `claude-codex`
- **WHEN** `rk riff --agent-preset claude-codex` runs, or POST /api/riff carries `agent_preset: claude-codex`
- **THEN** the pick is accepted, the spawn proceeds, and the new window gets `@rk_win_agent_preset=claude-codex`
- **AND** a pick of `nope` is rejected with the existing validation error, naming the known presets

- **GIVEN** no gig on `PATH`
- **WHEN** a pick is made
- **THEN** no membership check runs and the spawn proceeds

#### R17: Doctor tests stay off the real gig
The package test setup SHALL stub the doctor's gig seam (`gigHooksFn`), so that `runDoctorChecks()` in existing tests never runs the real `gig` or reads the real `~/.config/gig/`. The gig-hook tests keep exercising the real seam against the fake gig.

- **GIVEN** `cmd/rk` tests run on a machine with gig installed and no hook registered
- **WHEN** the existing doctor tests call `runDoctorChecks()`
- **THEN** no real `gig` process runs and their verdicts do not depend on the machine

### Non-Goals

- Settings > Agents, the preset choosers, the tab-level preset UI (flyout, palette, tab row), and rename or delete repointing are H2.
- Routing tab auto-naming to a `quick` launch: it launches nothing today (decided at intake).
- Registering the hook at daemon start (decided at intake).
- Any change to fab-kit or gig.

### Design Decisions

#### Daemon-side gig lookups pass `--preset` and strip the pane env
**Decision**: The spawn path computes the target's preset (explicit, then group, then workspace) itself, passes it as `--preset`, and strips `TMUX_PANE`/`TMUX` from the gig exec.
**Why**: The daemon and the `rk riff` CLI run inside some tmux pane. The context hook would otherwise answer with the caller's tab, group or workspace preset, not the spawn target's.
**Rejected**: Relying on the hook from the daemon. It reads the wrong pane, and the target pane doesn't exist yet at resolution time.
*Introduced by*: 261202-lous-hexokit-asks-gig

#### Launcher stays a shell string built from gig's argv
**Decision**: Shell-quote `command.start`/`command.run` into the existing launcher string, with env references rendered as leading `NAME="$REF"` assignments and prompt modes mapped onto `"$(cat)"`.
**Why**: Every pane composer and the operator-run wrapper consume a shell string. gig's env values are `$NAME` references meant to resolve in the caller's (pane's) shell.
**Rejected**: Using `gig start`/`gig run` as the launcher. The spawn path still needs `skill_prefix` and provider detection, and needs a working fallback when gig is missing.
*Introduced by*: 261202-lous-hexokit-asks-gig

## Tasks

### Phase 1: Tests first (single `test:` commit)

- [x] T001 Write failing Go tests for gig resolution in `app/backend/internal/riff/` (replace the `fab agent` parsing tests in `riff_test.go`/`agentpreset_test.go`): envelope parsing, start launcher + env assignments, headless prompt modes, `can.run=false`, `--preset` passing and `none`→`claude`, stale-preset retry, `TMUX_PANE`/`TMUX` stripping, gig-missing fallback, `LauncherCommandName` skipping assignments, argv without `-e`/`FAB_AGENT_PRESET`, explicit-pick tab option stamping vs no stamping for inherited. Use `testutil.WriteStub` fake `gig` recording argv/env/cwd. <!-- R1 R2 R3 R4 R5 R9 -->
- [x] T002 [P] Write failing tests for role mapping and env removal at the call sites: `internal/operatorloop/runner_test.go` (headless `quick`, no env), `cmd/rk/operator_test.go` (operator chat `session`, no `-e`), `cmd/rk/riff_test.go` (CLI spawn `session`, `--agent-preset` stamps the tab option, no env), `internal/tmux/operator_run_test.go`, `internal/autopilot` (skill prefix via `session`), `cmd/rk/tutorial` (`--role`, default `quick`). <!-- R5 R6 -->
- [x] T003 [P] Write failing tests for `api/riff.go`: preflight `roles` from fake `gig role ls --json` (and `[]` when gig is missing), `POST /api/riff` with `role` passes through and validates. Frontend `spawn-agent-dialog.test.tsx`: "Agent Role" field lists roles, defaults to `session`, sends `role`, hides on empty list; `api/client.test.ts` for the `roles` mapping. <!-- R7 -->
- [x] T004 [P] Write failing tests for `@rk_win_agent_preset`: `internal/tmux` setter/unset arg shapes and validation, the window list parse into `WindowInfo.AgentPreset`, the snapshot capture parse and restore ops (`internal/snapshot`), and a round trip. <!-- R8 R10 -->
- [x] T005 [P] Write failing tests for `cmd/rk/gig_context_test.go`: tab > group > workspace order and source text, silence outside tmux, silence when unset, an invalid name skipped, `none`→`claude`, the tmux failure/timeout path silent. Use an isolated test tmux socket or a seam over the tmux query, never the user's server. <!-- R11 -->
- [x] T006 [P] Write failing tests for `rk agent setup` hook registration (add, `--uninstall` rm, `--dry-run` no call, gig missing note, gig failure non-fatal) and the `rk doctor` `gig context hook` row's five states, using a fake `gig`. <!-- R12 R13 -->
- [x] T007 Commit all failing tests alone, with a message starting `test:` (e.g. `test: hexokit asks gig — resolver, hook, tab preset, setup/doctor`). Run `git add` only for test files plus any minimal compile-only stubs. <!-- R14 -->

### Phase 2: Core implementation

- [x] T008 Replace the `fab agent` resolver in `app/backend/internal/riff/riff.go` with gig: `runGig` (CommandContext, timeout, Dir, env with `TMUX_PANE`/`TMUX` stripped), pure `parseGigWho`, launcher/headless composition per R1/R2, `--preset` with `none`→`claude` and the one-shot no-preset retry (R3), defaults on failure (R4). Delete `fabAgent*`, `parseFabAgentYAML`, `parseFabAgentOutput`, and the `--print` retry. Rename the `tier` params to `role`. Update `LauncherCommandName` in `shell.go` to skip leading `NAME=…` assignments. <!-- R1 R2 R3 R4 -->
- [x] T009 Remove `AgentPresetEnv`/`AgentPresetEnvEntry` (`internal/riff/agentpreset.go`) and `presetEnvArgs` (`internal/riff/shell.go`). Remove the env from `internal/operatorloop/runner.go` and `cmd/rk/operator.go`, and the `env` plumbing to `launchWindowFn`/`createMarkedOperatorWindow` if it becomes unused. Fix comments in `internal/validate/validate.go`. <!-- R5 -->
- [x] T010 Add `WindowAgentPresetOption = "@rk_win_agent_preset"` and its setters/unsetters to `app/backend/internal/tmux/tmux.go`. Add it to the window list format and `WindowInfo` (`agentPreset` JSON), and to the layout capture format in `internal/tmux/layout.go`. <!-- R8 -->
- [x] T011 Snapshot: add `AgentPreset` to `internal/snapshot/snapshot.go` `Window` with capture mapping, and `add(tmux.WindowAgentPresetOption, win.AgentPreset)` in `restore.go`. <!-- R10 -->
- [x] T012 Spawn stamps an explicit pick: in `internal/riff` (spawn path, after the window id is known), set `@rk_win_agent_preset` through `internal/tmux` when `opts.AgentPreset` (explicit) is non-empty. Not for inherited names, and not for resume/fork. A failure is a warning. <!-- R9 -->
- [x] T013 Role mapping: `cmd/rk/riff.go` → `session`; `cmd/rk/operator.go` `operatorTier` → role `session`; `internal/operatorloop/runner.go` `launcherTier` → `quick`; `internal/autopilot/spawn.go` → `session`; `cmd/rk/tutorial.go` flag `--tier` → `--role` (default `quick`); `riff.Options.Tier` → `Role` (empty → `session`). <!-- R6 -->
- [x] T014 `app/backend/api/riff.go`: preflight `roles` from `gig role ls --json` (a small helper in `internal/riff` or a new `internal/gig`-style package, reused by doctor if natural). Body `role`, validated with the gig name rule (rename or replace `validate.ValidateTier`). Remove `fabconfig.ReadTiers`/`BuiltinTiers`/`IsFabProject` use there, and delete them from `internal/fabconfig` if unused. <!-- R7 -->
- [x] T015 Frontend: `app/frontend/src/api/client.ts` (`RiffPreflight.roles`, spawn body `role`), `app/frontend/src/types.ts` (window `agentPreset?: string`), `app/frontend/src/components/spawn-agent-dialog.tsx` ("Agent Role:", `aria-label="Agent role"`, default `session`, hidden when empty). <!-- R7 R8 -->
- [x] T016 New hidden command `app/backend/cmd/rk/gig_context.go` per R11. Add any read helper to `internal/tmux` (no inline tmux argv in `cmd`). Make sure root persistent pre-run work is skipped or cheap for this command, and confirm latency well under 300 ms. <!-- R11 -->
- [x] T017 `cmd/rk/agent_setup.go`: gig hook registration step per R12. `cmd/rk/doctor.go`: `gig context hook` row per R13, wired into `runDoctorChecks`. <!-- R12 R13 -->

### Phase 3: Integration & verification

- [x] T018 Run `just test-backend` and `just test-frontend` (and `cd app/frontend && npx tsc --noEmit`). Fix failures until everything from T001–T006 passes. Grep the backend and frontend for leftover `fab agent` launcher calls, `FAB_AGENT_PRESET` (outside `internal/fabsysconfig`), and `tiers`. <!-- R1 R2 R3 R4 R5 R6 R7 R8 R9 R10 R11 R12 R13 -->
- [x] T019 Update e2e/Playwright specs that reference the "Agent Tier" field (`app/frontend/tests/e2e/`), keeping the Test Intent Comment rule (Proves/Steps JSDoc). Add a `just demo` spec `app/frontend/tests/demo/spawn-agent-role.demo.ts` that opens the spawn dialog and shows the Agent Role list. Run `just test-e2e` for the touched specs. <!-- R7 -->

### Phase 4: Docs

- [x] T020 Update help text (`cmd/rk/riff.go` `--agent-preset`, `agent_setup.go`, `tutorial.go`), help-dump expectations (`cmd/rk/help_dump_test.go` or its goldens), the skill bundle (`app/backend/cmd/rk/skill/`, `docs/site/skill.md`, `docs/site/skill/`, run the repo's skill-sync recipe if present) and `README.md` to drop `FAB_AGENT_PRESET`/`fab agent` launcher wording and describe gig resolution. <!-- R15 -->

### Phase 5: Rework (cycle 1)

<!-- rework: review must-fix — spawn path still used `fab agent presets --json` (now gig-enveloped, undecodable), so every one-off pick was rejected; doctor tests ran the real gig -->
- [x] T021 Write failing tests first and commit them alone with a `test:` message. Cover: `riff.ListPresets` (or similar) parsing `gig preset ls --json` with env stripping; `api/riff.go` preflight `agent_presets` from a fake gig (omitted without gig); `checkPresetMembership` and `checkRiffAgentPreset` accept a gig-listed name, reject an unknown one naming the known presets, accept `none`, and skip the check without gig; an end-to-end CLI `rk riff --agent-preset claude-codex` with a fake gig that stamps `@rk_win_agent_preset` with no `fab` call (a fake `fab` that fails if invoked); `TestMain` stubbing `gigHooksFn`. <!-- R16 R17 -->
- [x] T022 Implement the gig preset lister in `app/backend/internal/riff/gig.go`. Switch `api/riff.go` (`addAgentPresetFields`, `checkPresetMembership`) and `cmd/rk/riff.go` (`checkRiffAgentPreset`) from `fabsysconfig.ListAgentPresets` to it. Remove the now-unused spawn-path fab preset plumbing, leaving `internal/fabsysconfig` for Settings. <!-- R16 -->
- [x] T023 Stub `gigHooksFn` in `app/backend/cmd/rk/main_test.go` `TestMain`, as `autostartStatusFn` is (return `ErrGigMissing`). <!-- R17 -->
- [x] T024 [P] Fix the stale inline comment in `app/frontend/tests/e2e/spawn-agent.spec.ts` (~240), which says the role defaults to "default" when the assertion expects "session". Make `riff.GigHookArgv` a function returning a fresh slice (`internal/riff/gig.go:44` and its callers in doctor and setup). Add a one-line comment at `internal/riff/gig.go:195` tying the `%q` env rendering to `gigEnvValueRe`'s `$NAME`-only rule. Recheck that `docs/site/skill.md`, `cmd/rk/skill/skill.md` and `rk riff --help` match the gig preset check. <!-- R15 R16 -->
- [x] T025 Run `just test-backend`, `just test-frontend` and `just test-e2e spawn-agent`, and grep that no `fab agent` exec remains in the spawn path (`api/riff.go`, `cmd/rk/riff.go`, `internal/riff`). Commit the implementation (`fix: …`). <!-- R16 R17 -->

## Execution Order

- T001–T006 are written first; T007 commits them alone before any Phase 2 work.
- T008 blocks T012 and T013. T010 blocks T011, T012 and T016. T014 blocks T015.
- T018 follows all of Phase 2; T019 follows T015.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ResolveAgent` runs `gig who <role> [--preset P] --json` (cwd = repo) and builds the launcher from `command.start` with env assignments and `skill_prefix`; no `fab agent` exec remains in hexokit. (The spawn path's list and checks now run `gig preset ls --json` via `riff.ListPresets`/`riff.CheckPickedPreset`; the only `fab agent` exec left is `internal/fabsysconfig`, which serves Settings > Agents and is H2/F2-owned by R16.)
- [x] A-002 R2: `ResolveHeadlessAgent` builds from `command.run` per prompt mode (stdin, argument, flag), with `can.run=false` → `DefaultHeadlessLauncher`.
- [x] A-003 R3: The ladder name is passed as `--preset` (`none`→`claude`); a non-zero exit with `--preset` retries once without it; the gig exec env lacks `TMUX_PANE`/`TMUX`.
- [x] A-004 R4: gig missing, malformed, timed out or failing yields `DefaultLauncher`/`/` and `DefaultHeadlessLauncher`.
- [x] A-005 R6: Spawn, CLI riff, autopilot and operator chat resolve `session`; operator run and tutorial resolve `quick`; auto-naming is unchanged.
- [x] A-006 R7: The preflight returns `roles` from `gig role ls` (`[]` without gig); the API accepts `role`; the dialog shows "Agent Role:", defaults to `session`, and sends `role`.
- [x] A-007 R8: `@rk_win_agent_preset` has a constant, setters, a list-format field, a `WindowInfo.AgentPreset` JSON field, a frontend type and a registry row.
- [x] A-008 R9: An explicit pick is stamped on the new window's option; inherited names are not; resume/fork stamp nothing. (End to end: `TestRiffAgentPresetPassThrough/explicit_pick` lists presets through a fake gig, stamps `@rk_win_agent_preset`, and a fake `fab` fails the test if invoked; `TestRiffAgentPresetWithoutAGigListSkipsTheCheck` covers the no-list case.)
- [x] A-009 R10: Snapshot capture and restore round-trip `agentPreset`; a legacy snapshot restores without it.
- [x] A-010 R11: `gig-context` answers tab > group > workspace with the specified source text and stays silent outside tmux, when unset, or on error, without calling the daemon.
- [x] A-011 R12: `rk agent setup` registers (or under `--uninstall` removes) the `hexokit` hook through gig, honors `--dry-run`, and degrades with a note when gig is missing.
- [x] A-012 R13: The doctor row reports the five states with the specified OK/FAIL and hints.

### Removal Verification

- [x] A-013 R5: No non-test code outside `internal/fabsysconfig` sets or mentions `FAB_AGENT_PRESET`; `AgentPresetEnv*` and `presetEnvArgs` are deleted; spawn, operator and run tmux argvs carry no `-e`.
- [x] A-014 R7: The `tier` request field, the `tiers` preflight field and the `fabconfig` tier reading are gone (or tier reading remains only with a live caller).

### Scenario Coverage

- [x] A-015 R14: The branch history shows a `test:` commit containing the failing tests that precedes all implementation commits; every Brief "Behavior to test" item (hook order and silence, one-off pick stamps with no env var, each role mapping, gig-missing fallback, snapshot round trip, doctor states) has a test. (d6451cc1 carries tests plus compile-only stubs; later commits only adapt test signatures, except `shellq_bare_test.go`, which came with its new helper. Rework cycle 1 repeats the order: 7be655e4 `test:` (tests, `testutil` gig stub support, and a compile-only `riff.ListPresets` stub) precedes 905440a5 `fix:`, which touches tests only to restore the real gig seam inside `setupSandbox` and to gofmt an import block.)
- [x] A-016 R11: The hook test proves latency-bounded failure (a timeout or unreachable tmux prints nothing, exit 0).

### Edge Cases & Error Handling

- [x] A-017 R3: A stale preset name (e.g. old `codex-review`) still spawns an agent via the retry.
- [x] A-018 R9: A tab-option stamp failure logs a warning and the spawn succeeds.
- [x] A-019 R12: A gig failure during `rk agent setup` does not abort the other setup artifacts.
- [x] A-027 R16: The spawn-path preset list and the explicit-pick membership checks (API and CLI) come from `gig preset ls --json`. A gig-listed pick spawns and stamps `@rk_win_agent_preset`, and without gig the check is skipped. The spawn path makes no `fab agent` call. (`internal/riff/gig.go` `ListPresets`/`CheckPresetMember`/`CheckPickedPreset`; `api/riff.go` `addAgentPresetFields`, `api/agent_preset.go` `checkPresetMembership`, `cmd/rk/riff.go` `checkRiffAgentPreset`; tests in `internal/riff/gig_test.go`, `api/riff_test.go`, `api/agent_preset_test.go`, `cmd/rk/riff_test.go`.)
- [x] A-028 R17: `cmd/rk` tests never run the real `gig`, because `gigHooksFn` is stubbed in `TestMain`. (`cmd/rk/main_test.go`; proven by `TestDoctorChecksDoNotRunGigByDefault`; `setupSandbox` restores `riff.GigHooks` for the gig-hook tests.)

### Code Quality

- [x] A-020 Pattern consistency: New code follows the naming and structural patterns of surrounding code (`internal/tmux` setters, doctor check shape, hidden cobra commands).
- [x] A-021 No unnecessary duplication: `shellq`, `testutil.WriteStub`, `validate`, the existing tmux option helpers and the socket-arg helpers are reused.
- [x] A-022: Every subprocess uses `exec.CommandContext` with a timeout and argument slices, with no shell strings (constitution I).
- [x] A-023: All tmux interaction goes through `internal/tmux`, with no inline tmux argv in `cmd/` or `api/`.
- [x] A-024: No god functions (>50 lines without reason); named constants for gig argv, the hook name and timeouts; no comment narration or change-ID citations.
- [x] A-025: The Playwright tests touched carry Proves/Steps intent comments.

### Security

- [x] A-026 R11: Preset names read from tmux options or gig output pass the identifier allowlist before use; the hook never shells out.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- PR evidence (Constitution § PR Evidence, plan Rule 9): before/after `just demo spawn-agent-role --before` on desktop and mobile; the PR notes the auto-naming mismatch and the renamed shipped presets (`codex-review`/`codex-workers` gone).

## Deletion Candidates

- `app/backend/internal/tmux/tmux.go` `SetWindowAgentPreset` / `UnsetWindowAgentPreset` — nothing in production calls them (the spawn stamp uses `SetWindowAgentPresetArgv` through `riff.runTmuxArgv`). R8 requires them and H2's tab UI is their intended consumer, so keep them for now.
- `app/backend/internal/fabsysconfig/fabsysconfig.go:683-711` `ListAgentPresets` / `runPresetsIn` and `PresetNone` (`:715`) — no production caller remains after the spawn path moved to `riff.ListPresets`; only `fabsysconfig_test.go` uses them. Drop with H2/F2 (Settings keeps its own `fab agent presets` read through `Client.Read`).
- `app/backend/internal/fabsysconfig/fabsysconfig.go:717` `CheckPresetMember` — duplicated by `internal/riff/gig.go:379` `CheckPresetMember` (same rule and message, over `GigPreset`); the fab copy now serves only the Settings `agent.preset` write, which H2 moves to gig.
- `app/backend/internal/testutil/gig.go` `gigRecordedEnv` entry `FAB_AGENT_PRESET` — only used to assert the variable is absent. Drop it with F2, once nothing could set it.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Retry without `--preset` on any non-zero gig exit when `--preset` was given (not only on "unknown preset") | gig's exit 1 covers both unknown preset and unknown CLI; a retry is harmless and keeps spawns working | S:55 R:85 A:75 D:65 |
| 2 | Confident | The `tier` → `role` rename on API and dialog has no back-compat alias | Single-client API (the SPA ships with the daemon); intake marked an alias optional | S:55 R:80 A:70 D:65 |
| 3 | Confident | The `gig role ls` and `gig who` helpers live in `internal/riff` (or a small new package) and are shared by api and doctor | Avoids duplicating exec/parse code across api and cmd | S:60 R:85 A:75 D:70 |

3 assumptions (0 certain, 3 confident, 0 tentative).
