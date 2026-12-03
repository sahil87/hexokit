# Plan: Operator headless runs launch through `gig run`

**Change**: 261203-kddo-operator-headless-gig-run
**Intake**: `intake.md`

## Requirements

### Headless launcher: resolution through gig

#### R1: Headless launcher is `gig run`
`riff.ResolveHeadlessAgent(ctx, repoRoot, role, preset)` SHALL return the shell string `gig run <role> [--preset <P>]` (shell-quoted via `shellq.QuoteArgvBare`, role normalized so an empty role is `session`) whenever `gig who <role> [--preset P] --json` answers with a valid schema-1 envelope whose `can.run` is true and whose `command.run` is non-empty. It SHALL NOT render `command.run`, env references, or prompt modes itself.

- **GIVEN** gig answers `who quick --json` with `can.run: true`, `command.run: ["kimi"]`, `prompt: "flag:-p"`, and an env reference
- **WHEN** `ResolveHeadlessAgent(ctx, dir, "quick", "")` runs
- **THEN** it returns `'gig' 'run' 'quick'` in rk's bare-quoting form (no `--preset`, no `"$(cat)"`, no env assignment)

#### R2: The `--preset` passed to `gig run` is the one `who` accepted
The launcher SHALL carry `--preset <P>` exactly when the `who` call that produced the answer carried `--preset <P>`. After the stale-preset retry (first `who --preset P` exits non-zero with an exit error, the retry without `--preset` answers), the launcher SHALL carry no `--preset`. The reserved `none` SHALL map to gig's built-in `claude` in both the `who` call and the launcher (`whoPreset`).

- **GIVEN** gig accepts `--preset codex-review`
- **WHEN** `ResolveHeadlessAgent(ctx, dir, "quick", "codex-review")` runs
- **THEN** it returns `gig run quick --preset codex-review` (quoted)

- **GIVEN** gig refuses `--preset gone` (exit 1) and answers the retry
- **WHEN** `ResolveHeadlessAgent(ctx, dir, "quick", "gone")` runs
- **THEN** it returns `gig run quick` (quoted) with no `--preset`, after exactly 2 gig calls

- **GIVEN** the reserved pick `none`
- **WHEN** `ResolveHeadlessAgent(ctx, dir, "quick", "none")` runs and gig accepts `--preset claude`
- **THEN** it returns `gig run quick --preset claude` (quoted)

#### R3: Fallback to the default headless launcher
`ResolveHeadlessAgent` SHALL return `DefaultHeadlessLauncher` (`claude -p --dangerously-skip-permissions`) when gig is absent, every `who` attempt fails, times out, or answers malformed, or when the answer has `can.run: false` or an empty `command.run`. It SHALL never error.

- **GIVEN** gig answers with `can.run: false`
- **WHEN** `ResolveHeadlessAgent` runs
- **THEN** it returns `DefaultHeadlessLauncher` and logs the existing "gig role has no headless launcher" warning

- **GIVEN** gig is not on PATH
- **WHEN** `ResolveHeadlessAgent` runs
- **THEN** it returns `DefaultHeadlessLauncher`

#### R4: The copied prompt-mode contract is removed
`headlessLauncher`, the prompt-mode constants (`promptStdin`, `promptArgument`, `promptFlagPrefix`), `gigFlagRe`, and the now-unused `gigResult.Command.Prompt` field SHALL be removed. `launcherWithEnv`, `gigEnvNameRe`, `gigEnvValueRe`, and the env validation in `parseGigWho` SHALL remain (the interactive `ResolveAgent` still consumes them).

- **GIVEN** the change is applied
- **WHEN** `internal/riff` is grepped for `headlessLauncher`, `promptArgument`, `gigFlagRe`
- **THEN** no definitions or references remain, and `go vet` / build pass

#### R5: Interactive resolution is unchanged
`ResolveAgent` / `ResolveLauncher` SHALL keep their current behavior and output byte-for-byte (the launcher rebuilt from `command.start` + env), including the stale-preset retry.

- **GIVEN** the existing `ResolveAgent` tests
- **WHEN** the backend test suite runs
- **THEN** they pass unmodified

### Non-Goals

- Interactive launches (`rk riff`, operator chat, tutorial, autopilot, fork/resume → `gig start`) — the follow-up change `261203-m2g7-interactive-launch-gig-start`.
- Changing `internal/operatorloop`'s run-window wrap (`sh -c <launcher>`), stdin brief, process-group kill, or outcome capture — `gig run` is compatible as-is.
- Logging `who`'s resolved cli/model/effort in the run-exec header — deferred (see Assumptions).

### Design Decisions

#### Headless launches run `gig run`; `who` stays as the metadata pre-check
**Decision**: `ResolveHeadlessAgent` asks `gig who <role> [--preset P] --json` for `can.run` and preset validity, then returns `gig run <role> [--preset P]` as the launcher; the preset is the one `who` accepted (dropped after the stale-preset retry); `DefaultHeadlessLauncher` covers gig missing/failing/no-headless.
**Why**: gig owns the launch contract (env references with unset-variable errors, prompt modes incl. trailing-newline stripping, signal forwarding, exit-code passthrough); rk's copy drifted from it by construction (Constitution III). `who` and `run` compose — the pre-check keeps the gig-less fallback and the stale-preset retry deterministic before the run window opens.
**Rejected**: rebuilding `command.run` + env + `"$(cat)"` prompt plumbing in rk (the previous design — a second copy of gig's contract); launching `gig run` blind without `who` (loses the pre-launch `can.run` fallback and surfaces failures only inside the run log).
*Introduced by*: 261203-kddo-operator-headless-gig-run

## Tasks

### Phase 2: Core Implementation

- [x] T001 In `app/backend/internal/riff/gig.go`, make `resolveGig` also return the preset argument the answering `who` call carried (`""` after the stale-preset retry or when none was given); update `ResolveAgent` to the new signature without changing its output <!-- R2 -->
- [x] T002 In `app/backend/internal/riff/gig.go`, rewrite `ResolveHeadlessAgent` to return `shellq.QuoteArgvBare(["gig","run",normalizeRole(role)] + ["--preset", used]?)` when `can.run` and `command.run` are present, else `DefaultHeadlessLauncher` (keep the warning); add a small `gigRunArgv(role, preset)` helper; delete `headlessLauncher`, `promptStdin`/`promptArgument`/`promptFlagPrefix`, `gigFlagRe`, and `gigResult.Command.Prompt`; update doc comments <!-- R1 R3 R4 -->

### Phase 3: Integration & Edge Cases

- [x] T003 In `app/backend/internal/riff/gig_test.go`, replace `TestResolveHeadlessAgent_PromptModes` with a test asserting every `can.run=true` answer (stdin/argument/flag prompt modes, env references) yields the quoted `gig run quick` launcher with exactly one `who quick --json` call; update `TestResolveHeadlessAgent_StalePresetRetries` to expect `gig run quick` (no `--preset`); add cases for an accepted preset (`--preset codex-review`) and `none` → `--preset claude`; keep the cannot-run and gig-missing fallbacks <!-- R1 R2 R3 -->
- [x] T004 Run `just test-backend` and confirm `internal/riff`, `internal/operatorloop`, and the rest of the backend pass; grep `internal/riff` for the removed identifiers <!-- R4 R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ResolveHeadlessAgent` returns the quoted `gig run <role> [--preset P]` string for any valid `can.run=true` answer, independent of `command.prompt` and `env`
- [x] A-002 R2: The launcher's `--preset` matches the `who` call that answered — present on first-try success, absent after the stale-preset retry, `claude` for `none`
- [x] A-003 R3: gig missing, failing, malformed, or `can.run=false` yields `DefaultHeadlessLauncher`

### Behavioral Correctness

- [x] A-004 R1: The operator run window's command is `… run-exec … -- sh -c '<quoted gig run …>'` when gig answers; `internal/operatorloop` code is unchanged

### Removal Verification

- [x] A-005 R4: `headlessLauncher`, the prompt-mode constants, `gigFlagRe`, and `gigResult.Command.Prompt` are gone; `launcherWithEnv` and the env regexes remain and are still used by `ResolveAgent`

### Scenario Coverage

- [x] A-006 R2: Tests cover accepted preset, stale-preset retry, and `none`
- [x] A-007 R5: Existing `ResolveAgent` tests pass unmodified

### Edge Cases & Error Handling

- [x] A-008 R3: Timeout and malformed-envelope cases still fall back (covered by `TestResolveAgent_FallsBackToTheDefaultLauncher`'s headless assertions)

### Code Quality

- [x] A-009 Pattern consistency: New code follows the naming and structure of `internal/riff/gig.go` (`whoArgs`-style argv helper, doc comments stating constraints)
- [x] A-010 No unnecessary duplication: The run argv reuses `normalizeRole`, `whoPreset`, and `shellq.QuoteArgvBare`
- [x] A-011 Security: The launcher is built from an argv slice quoted by `internal/shellq`; no shell string concatenation of role/preset (Constitution I)
- [x] A-012 Comments: No comment narration or change-ID citations in code comments (code-quality.md § Anti-Patterns)
- [x] A-013 Tests: Changed behavior is covered by updated unit tests (code-quality.md § Principles)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — no additional existing code is redundant or unused; the copied headless launch contract was removed as planned.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Launcher is `gig run <role> [--preset P]` quoted by `shellq.QuoteArgvBare`, gated on `who`'s `can.run` | Intake decision (discussed) | S:90 R:85 A:90 D:90 |
| 2 | Confident | `resolveGig` returns the preset it actually used rather than recomputing it at the call site | Keeps the retry decision in one place; both callers share it | S:70 R:90 A:80 D:75 |
| 3 | Confident | Drop `gigResult.Command.Prompt` along with the prompt-mode constants | No remaining reader after `headlessLauncher` goes; gig owns prompt delivery | S:70 R:90 A:85 D:80 |
| 4 | Confident | Do not add `who`'s cli/model to the run-exec header in this change | Intake listed it as an open, optional nicety; keeps the change minimal and `operatorloop` untouched | S:55 R:90 A:65 D:60 |

4 assumptions (1 certain, 3 confident, 0 tentative).
