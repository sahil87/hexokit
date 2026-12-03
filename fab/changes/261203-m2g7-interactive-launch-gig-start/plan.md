# Plan: Interactive agent launches run through `gig start`

**Change**: 261203-m2g7-interactive-launch-gig-start
**Intake**: `intake.md`

## Requirements

### Launcher resolution: interactive launches through gig

#### R1: The interactive launcher is `gig start`
`riff.ResolveAgent(ctx, repoRoot, role, preset)` SHALL return a `ResolvedAgent{Launcher, SkillPrefix, Provider}` whose `Launcher` is `shellq.QuoteArgvBare(["gig","start",normalizeRole(role)] + ["--preset", used]? + ["--"])` whenever `gig who` answers (schema 1, non-empty `command.start`). `used` is the preset the answering `who` call carried (`resolveGig`'s second return, from the headless change): absent after the stale-preset retry, `claude` for the reserved `none`. The trailing `--` is always present, so appended arguments (task, resume/fork arguments) reach the agent unchanged. `riff.ResolveLauncher` returns this launcher.

- **GIVEN** gig answers `who session --preset codex-review --json`
- **WHEN** `ResolveAgent(ctx, dir, "session", "codex-review")` runs
- **THEN** `Launcher` is `gig start session --preset codex-review --`

- **GIVEN** gig refuses `--preset gone` and answers the retry
- **WHEN** `ResolveAgent(ctx, dir, "session", "gone")` runs
- **THEN** `Launcher` is `gig start session --` (no `--preset`)

#### R2: The provider comes from gig's answer, not from parsing a string
`ResolvedAgent.Provider` SHALL be `path.Base(result.command.start[0])` from `gig who`. `SkillPrefix` stays `result.skill_prefix` (`/` when empty). On fallback (gig absent, every `who` failing, timeout, malformed envelope), `ResolveAgent` SHALL return `defaultResolvedAgent` = `{Launcher: DefaultLauncher, SkillPrefix: "/", Provider: "claude"}`.

- **GIVEN** gig answers with `command.start: ["/opt/bin/codex", "-m", "x"]`, `skill_prefix: "$"`
- **WHEN** `ResolveAgent` runs
- **THEN** `Provider` is `codex` and `SkillPrefix` is `$`

- **GIVEN** gig is not on PATH
- **WHEN** `ResolveAgent` runs
- **THEN** it returns `{claude --dangerously-skip-permissions, "/", "claude"}`

#### R3: Task delivery is keyed on the provider
`EffectiveSpec` SHALL carry `Provider`. Both spec-finalization seams (`riff.SpawnObserved` and `cmd/rk/riff.go`) set it from `agent.Provider`. `taskDeliveryMode` and the pane-0 composition (`taskPaneShellString`) SHALL decide positional vs typed delivery from `spec.Provider == "claude"`, not from the launcher string. Positional composition stays `<launcher> '<task>'`, which is now `gig start session [--preset P] -- '<task>'`. An empty `Provider` SHALL be treated as non-claude (typed delivery, the provider-agnostic path).

- **GIVEN** a spec with `Provider: "claude"` and a skill task
- **WHEN** pane 0 is composed
- **THEN** the task rides the launcher argv after the `--`

- **GIVEN** a spec with `Provider: "codex"` and a skill task
- **WHEN** pane 0 is composed
- **THEN** the launcher runs bare and the task is typed after boot

#### R4: Resume and fork compose after the launcher, keyed on the provider
`resumeForkLauncher(launcher, provider, ref, plain)` SHALL append after the launcher. Claude: ` --resume <id>` (plain) or ` --resume <id> --fork-session`. Codex (fork only): ` fork <id>`. Any other provider: refused with the existing validation error. Malformed or empty refs leave the launcher unchanged, as today. The "cannot resume a Claude conversation with launcher …" guard in `SpawnObserved` SHALL test `agent.Provider != "claude"`.

- **GIVEN** a claude agent with launcher `gig start session --`
- **WHEN** a fork of session `<uuid>` is composed
- **THEN** the launcher is `gig start session -- --resume <uuid> --fork-session`

#### R5: A cross-provider fork re-resolves through gig with `--cli`
When `opts.ForkProvider` differs from `agent.Provider`, `SpawnObserved` SHALL re-resolve with `gig who <role> [--preset P] --cli <ForkProvider> --json`. On success, with the re-resolved `Provider == ForkProvider`, it SHALL use `gig start <role> [--preset P] --cli <ForkProvider> --` and that answer's `SkillPrefix`. Otherwise it SHALL fall back to today's bare launcher `{Launcher: ForkProvider, Provider: ForkProvider, SkillPrefix: "/" or "$" for codex}`. `whoArgs` and the launcher builder gain an optional `cli` argument for this.

- **GIVEN** the role resolves to claude and the fork source is a codex conversation
- **WHEN** `SpawnObserved` runs with `ForkProvider: "codex"`
- **THEN** gig is asked `who session --cli codex --json`, and the pane runs `gig start session --cli codex -- fork <uuid>`

#### R6: Other interactive call sites use the provider
`cmd/rk/operator.go`'s operator-skill check SHALL use `agent.Provider == "claude"`. The operator chat (`operatorShellCommand`) and `rk tutorial` SHALL launch the new launcher string unchanged in shape: `FAB_AGENT_WORKERS=<w> ` prefix for the chat, bare launcher plus typed kickoff for both. The autopilot (`internal/autopilot`) needs no change (it reads only `SkillPrefix`).

- **GIVEN** the operator chat resolves to claude via gig
- **WHEN** `rk operator` opens its window
- **THEN** the window command runs `gig start session [--preset P] --` (bare, kickoff typed) and the skill check uses `Provider`

#### R7: The copied launch contract is removed
`LauncherCommandName`, `launcherAssignmentRe`, `launcherWithEnv`, `gigEnvNameRe`, `gigEnvValueRe`, the env validation in `parseGigWho`, and `gigResult.Env` SHALL be removed once no consumer remains. `parseGigWho` keeps the schema, result, and non-empty `command.start` checks.

- **GIVEN** the change is applied
- **WHEN** `app/backend` is grepped for `LauncherCommandName`, `launcherWithEnv`, `gigEnvValueRe`
- **THEN** nothing remains, and the backend builds and tests green

### Non-Goals

- Headless launches, already moved to `gig run` by `261203-kddo-operator-headless-gig-run`.
- Changing rk's preset ladder or the `xk gig-context` hook. rk passes the ladder's pick as `--preset`; when the ladder yields nothing, the hook in the pane reads the same tab/group/workspace options and also yields nothing, so the metadata `who` and the in-pane `start` agree.
- Suppressing the Claude `-n <dir>` session-name shift: gig's `{dir}` placeholder is now the pane's cwd (the worktree), not the repo root.

### Design Decisions

#### Interactive launches run `gig start`; `who` supplies the provider and skill prefix
**Decision**: `ResolveAgent` returns `gig start <role> [--preset P] [--cli C] --` as the launcher and carries `Provider` (basename of `command.start[0]`) and `SkillPrefix` from the same `gig who` answer; delivery mode, resume/fork composition and the operator-skill check key on `Provider`.
**Why**: gig owns how an agent starts (argv, env references, placeholders); rk's rebuilt copy drifted from it by construction (Constitution III). The provider comes from gig's structured answer instead of a word-split of a shell string, and the binary basename (not the CLI-definition name) is what decides flag support such as `--resume`.
**Rejected**: keeping `launcherWithEnv` + `LauncherCommandName` (a second copy of gig's contract plus a naive string gate); using `result.cli` as the provider (a user definition wrapping `claude` under another name would lose positional delivery and resume); `gig start` without `who` (no skill prefix, provider or gig-less fallback before the pane exists).
*Introduced by*: 261203-m2g7-interactive-launch-gig-start

## Tasks

### Phase 2: Core Implementation

- [x] T001 In `app/backend/internal/riff/gig.go`: add `Provider` to `ResolvedAgent` and `defaultResolvedAgent` (`"claude"`); add an optional `cli` argument to `whoArgs` and an internal `resolveAgent(ctx, repoRoot, role, preset, cli string) (ResolvedAgent, bool)`; build the launcher with a `gigStartArgv(role, preset, cli)` helper (`gig start <role> [--preset P] [--cli C] --`) quoted by `shellq.QuoteArgvBare`; `ResolveAgent` keeps its signature and falls back to `defaultResolvedAgent` <!-- R1 R2 -->
- [x] T002 In `app/backend/internal/riff/riff.go` (`EffectiveSpec`, `SpawnObserved`): add `EffectiveSpec.Provider`; set it at the seam; replace both `LauncherCommandName(agent.Launcher)` checks with `agent.Provider`; implement the R5 cross-provider fork re-resolve with the bare-binary fallback <!-- R3 R4 R5 -->
- [x] T003 In `app/backend/internal/riff/shell.go` and `app/backend/internal/riff/deliver.go`: `resumeForkLauncher(launcher, provider, ref, plain)`; `taskDeliveryMode(provider, task)`; `taskPaneShellString` and the typed-delivery call sites (`deliver.go` ~L140, ~L168) read `spec.Provider`; update doc comments that describe the `LauncherCommandName` gate <!-- R3 R4 -->
- [x] T004 In `app/backend/cmd/rk/riff.go` set `spec.Provider = agent.Provider`; in `app/backend/cmd/rk/operator.go` (~L514) use `agent.Provider == "claude"`; confirm `app/backend/cmd/rk/tutorial.go` and `operatorShellCommand` need no shape change <!-- R3 R6 -->
- [x] T005 In `app/backend/internal/riff/gig.go` and `shell.go`: delete `LauncherCommandName`, `launcherAssignmentRe`, `launcherWithEnv`, `gigEnvNameRe`/`gigEnvValueRe`, the env check in `parseGigWho`, and `gigResult.Env`; fix imports <!-- R7 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Update unit tests: `internal/riff/gig_test.go` (launcher shape, `Provider` from `command.start[0]` incl. an absolute path, preset/retry/`none`, `--cli`, fallback with `Provider: "claude"`; drop the `LauncherCommandName` and env-rendering tests), `internal/riff/riff_test.go` / `shell_test.go` / `deliver_test.go` (delivery mode and resume/fork composition keyed on `Provider`; cross-provider fork re-resolve and its fallback), `cmd/rk/operator_test.go` and `cmd/rk/tutorial_test.go` (launcher string expectations), and any `internal/autopilot` test asserting launcher strings. Run `just test-backend` <!-- R1 R2 R3 R4 R5 R6 R7 -->
- [x] T007 Add a PR-evidence demo `app/frontend/tests/demo/riff-gig-start.demo.ts`, following `agent-injection-matrix.demo.ts` / `_agent-injection.ts` (constitution intent comments; real agents on the rig's isolated tmux; trust dialog handling). It spawns a tab through the production `POST /api/riff` with a task for each available supported agent (claude via positional delivery, codex via typed delivery, selected by agent preset `claude` / `codex`) and asserts the agent's reply token in the pane, plus one fork of the claude tab. Record with `just demo riff-gig-start --desktop-only` (and `--before` for the base). If an agent is unavailable on the box, record it as unverified. Never report a skipped case as passing <!-- R3 R4 R5 -->

## Execution Order

- T001 blocks T002–T006
- T005 runs after T002–T004 (removal once consumers are migrated)
- T007 runs last, against the finished build

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ResolveAgent` returns `gig start <role> [--preset P] --` (quoted) for any valid answer; `ResolveLauncher` returns the same launcher
- [x] A-002 R2: `Provider` is the basename of `command.start[0]`; the fallback is `{DefaultLauncher, "/", "claude"}`
- [x] A-003 R3: Delivery mode is decided from `spec.Provider`; both spec seams set it
- [x] A-004 R4: Claude resume/fork and codex fork compose after the launcher's `--`; other providers are refused
- [x] A-005 R5: A cross-provider fork re-resolves with `--cli` and falls back to the bare binary when that fails or answers another provider
- [x] A-006 R6: The operator-skill check uses `Provider`; operator chat and tutorial launch the new launcher

### Behavioral Correctness

- [x] A-007 R1: The stale-preset retry drops `--preset` from the launcher; `none` launches `--preset claude`

### Removal Verification

- [x] A-008 R7: `LauncherCommandName`, `launcherAssignmentRe`, `launcherWithEnv`, the env regexes, the env check in `parseGigWho`, and `gigResult.Env` are gone with no dead references

### Scenario Coverage

- [x] A-009 R3: Unit tests cover claude positional and non-claude typed delivery with the new launcher
- [x] A-010 R5: Unit tests cover the cross-provider fork re-resolve and its fallback
- [x] A-011 R3: The `riff-gig-start` demo exists, follows the intent-comment rule, and its results (per agent: delivered and replied, or unverified with reason) are recorded for the PR body

### Edge Cases & Error Handling

- [x] A-012 R2: gig absent, timing out, or answering malformed still spawns with the claude default and positional delivery
- [x] A-013 R4: Malformed or empty resume refs leave the launcher unchanged

### Code Quality

- [x] A-014 Pattern consistency: New helpers mirror `whoArgs` / `gigRunArgv` in shape and naming
- [x] A-015 No unnecessary duplication: One argv builder for `gig start`; `normalizeRole`, `whoPreset` and `resolveGig` are reused
- [x] A-016 Security: Every launcher is an argv slice quoted by `internal/shellq`; the fork ref still passes `sessionUUIDRe` before composition (Constitution I)
- [x] A-017 Comments: No comment narration or change-ID citations; doc comments describing the removed string gate are rewritten
- [x] A-018 Tests: Changed behavior is covered by updated unit tests; `just test-backend` passes

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — the planned launcher/env rendering and provider-string parsing helpers are already removed; no additional redundant code was found.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Trailing `--` is always appended to the `gig start` launcher | Verified against gig v0.2.0 with a fake CLI: `gig start session --` with no args equals plain `gig start session`; args after `--` arrive verbatim | S:85 R:90 A:90 D:85 |
| 2 | Confident | Provider = basename of `command.start[0]`, fallback `claude` | Intake decision; the binary decides flag support | S:70 R:80 A:75 D:70 |
| 3 | Confident | No extra hook/metadata reconciliation: rk passes its ladder pick as `--preset`, and an empty ladder means the in-pane hook (same tab/group/workspace options) is also empty | Resolves the intake's tentative item: a fresh window's tab option is stamped only from the explicit pick, so hook and ladder see the same values | S:65 R:80 A:70 D:65 |
| 4 | Confident | Empty `spec.Provider` means typed delivery | Matches today's "cannot positively identify claude → typed" gate semantics | S:70 R:85 A:80 D:75 |
| 5 | Confident | The Claude `-n` session name follows the pane cwd (worktree), documented rather than worked around | Verified: gig's `{dir}` is the cwd basename; intake accepted it | S:60 R:80 A:70 D:60 |
| 6 | Tentative | PR evidence via a new real-agent `riff-gig-start` demo, desktop-only (the change is in how the agent launches inside the pane, not in layout) | Constitution requires all-agent coverage for shared delivery; mobile adds no signal for a backend launch change | S:50 R:75 A:55 D:50 |

6 assumptions (1 certain, 4 confident, 1 tentative).
