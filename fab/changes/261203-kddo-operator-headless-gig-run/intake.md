# Intake: Operator headless runs launch through `gig run`

**Change**: 261203-kddo-operator-headless-gig-run
**Created**: 2026-12-03

## Origin

> Operator headless runs launch through `gig run` instead of a launcher string rk rebuilds from `gig who`.

Conversational. It came out of a `/fab-discuss` session that asked: "After the migration to gig, what does `rk riff` use internally, and what should it use internally?" The discussion found:

- rk asks gig only `gig who <role> [--preset P] --json`, then rebuilds the launch command itself. It shell-quotes `command.start` / `command.run`, adds `NAME="$REF"` env assignments in front, and maps gig's prompt modes onto `"$(cat)"`. gig is never involved in the actual launch.
- The recorded decision in `docs/memory/run-kit/rk-riff.md` ("Launcher resolution asks gig, and falls back to a default launcher without it", introduced by `261202-lous-hexokit-asks-gig`) rejected `gig start` / `gig run` as the launcher for two reasons: (1) the spawn path still needs `skill_prefix` and provider detection; (2) it needs a working fallback without gig. Neither reason holds. `gig who` and `gig run` work together rather than being alternatives: `who` stays for metadata (`can.run`, `skill_prefix`, `cli`), and the fallback is simply the branch where `who` failed.
- **Scope decision (user asked "operator, or operator and riff?")**: split by launch kind, in two sequential changes. **This change covers headless runs only** (`gig run`, the operator loop). Interactive launches (`rk riff` CLI and `POST /api/riff`, the operator chat in `cmd/rk/operator.go`, the tutorial, autopilot, resume/fork, plus replacing `LauncherCommandName` with gig's `result.cli`) move to `gig start` in a separate follow-up change. Why: the headless swap is small, has nothing visible in the UI (`No recording`), and proves out the "launch through gig, fall back without it" pattern. The interactive change touches agent task delivery and needs recordings covering every supported agent (Constitution § PR Evidence), so it would hold this change back.

## Why

**Problem.** `riff.ResolveHeadlessAgent` (`app/backend/internal/riff/gig.go`) copies gig's headless-launch contract inside rk:

- `headlessLauncher` re-implements gig's three prompt modes. `stdin` passes through; `argument` becomes `<run argv> "$(cat)"`; `flag:<name>` becomes `<run argv> <name> "$(cat)"`, with its own flag regex `gigFlagRe`.
- `launcherWithEnv` renders gig's `env` references as `NAME="$REF"` shell assignments, guarded by `gigEnvNameRe` / `gigEnvValueRe` in `parseGigWho`.
- It shell-quotes `command.run` with `shellq.QuoteArgvBare`.

gig already does all of this in `gig run`, plus things rk's copy does not do:
- gig's `argument` mode strips trailing newlines from stdin before passing it; rk's `"$(cat)"` strips them via command substitution, which is close but not the same contract.
- gig fails with exit 1 and names the variable when an env reference (`NAME: "$OTHER"`) is unset or empty. rk's rendering silently passes an empty value.
- gig forwards SIGINT/SIGTERM/SIGHUP/SIGQUIT and passes the agent's exit code through (128+N on signal death).
- Any future prompt mode, `{dir}`/`{role}` placeholder, or launch-time behavior gig adds needs no change in rk.

**If we don't fix it.** Each gig release that changes the launch contract risks rk launching a headless agent differently from `gig run` in the same directory. That breaks the toolkit rule that gig is "the one place" that knows how to start an agent (gig skill bundle; Constitution III — Wrap, Don't Reinvent).

**Why this approach.** Keep `gig who --json` as the metadata query: it still decides whether the role can run headless (`can.run`) and whether the preset is valid. Make the command that actually runs `gig run <role> [--preset P]`. Rejected: dropping `who` entirely and letting `gig run` fail at launch. That would lose the pre-launch `can.run` → `DefaultHeadlessLauncher` fallback and the stale-preset retry, and the failure would only surface inside the run window's log.

## What Changes

### `internal/riff/gig.go` — `ResolveHeadlessAgent` returns a `gig run` launcher

Current flow (keep the signature `ResolveHeadlessAgent(parent, repoRoot, role, preset string) string`):

```go
res, ok := resolveGig(parent, repoRoot, role, preset)   // gig who … --json, with stale-preset retry
if !ok { return DefaultHeadlessLauncher }
launcher, ok := headlessLauncher(res)                    // rebuilds command.run + env + prompt mode
if !ok { slog.Warn(...); return DefaultHeadlessLauncher }
return launcher
```

Target flow:

```go
res, usedPreset, ok := resolveGig(parent, repoRoot, role, preset)  // resolveGig also reports which --preset (if any) `who` accepted
if !ok { return DefaultHeadlessLauncher }
if !res.Can.Run || len(res.Command.Run) == 0 {
    slog.Warn("gig role has no headless launcher; using the default", "role", normalizeRole(role))
    return DefaultHeadlessLauncher
}
return shellq.QuoteArgvBare(gigRunArgv(role, usedPreset))
// gigRunArgv: ["gig", "run", normalizeRole(role)] + ["--preset", usedPreset] when usedPreset != ""
```

- **The preset passed to `gig run` MUST match what `who` accepted.** `resolveGig` tries `who --preset P` first. When gig refuses P (exit 1, stale/unknown), it retries without the preset. The launcher must follow the same branch: `--preset P` when the first attempt succeeded, no `--preset` when the retry answered. Otherwise `gig run --preset <stale>` would exit 1 in the run window. `resolveGig` (or a sibling) therefore returns the preset actually used.
- The reserved `none` keeps mapping to gig's built-in `claude` via `whoPreset`, for both the `who` call and the `run` argv.
- Role and preset are already identifier-validated (`validate.ValidateRole` / `ValidateAgentPresetName`). They are still shell-quoted through `shellq.QuoteArgvBare`, since the launcher is a shell string run as `sh -c <launcher>`.
- The binary is the bare `gig` (`gigBinary`), resolved from the run window's `PATH`, matching how the interactive launcher's command word resolves today.

### `internal/riff/gig.go` — delete the copied launch contract

Remove the parts only `headlessLauncher` uses: `headlessLauncher`, the prompt-mode constants `promptStdin` / `promptArgument` / `promptFlagPrefix`, and `gigFlagRe`. Keep `gigResult.Command.Prompt` / `Command.Run` / `Can.Run` only as far as the `can.run` check needs them; drop unused fields. **Keep** `launcherWithEnv`, `gigEnvNameRe` / `gigEnvValueRe` and the env validation in `parseGigWho`. The interactive `ResolveAgent` still uses them until the follow-up `gig start` change.

### `internal/operatorloop` — no structural change

`openRunWindow` (`runner.go`) still calls `resolveLauncherFn(ctx, cwd, launcherRole, preset)` and wraps the result as `<rk> <wrapperVerb> --server S --run ID -- sh -c <launcher>`. `runLauncher` (`exec.go`) still feeds the brief file on stdin, runs in its own process group (`Setpgid`, group SIGKILL on ceiling/cancel), and captures the `outcome:` line from stdout. `gig run` fits all of this: it reads the prompt from stdin, runs the agent in the same process group, forwards signals, and passes stdout, stderr and the exit code through. The `execHeader` line will now record `launcher=sh -c 'gig run quick --preset P'` instead of the expanded provider argv.

### Tests

- `internal/riff/gig_test.go`: rewrite `TestResolveHeadlessAgent_PromptModes`. Prompt modes are no longer rk's concern, so assert instead that every `can.run=true` answer yields `gig run <role> [--preset P]` whatever `command.prompt` says. Update `TestResolveHeadlessAgent_StalePresetRetries`: the expected launcher is now `gig run quick` (no `--preset`) rather than the retry's `claude -p`. Keep `TestResolveHeadlessAgent_CannotRunFallsBack` and the gig-missing → `DefaultHeadlessLauncher` case. Add: a successful `--preset P` resolution yields `gig run quick --preset P`; `none` yields `--preset claude`.
- `internal/testutil/gig.go` (the fake gig) may need a `run` subcommand only if an operatorloop test executes the launcher end to end. Check existing operatorloop tests.

## Affected Memory

- `run-kit/rk-riff`: (modify) Update the Design Decision "Launcher resolution asks gig, and falls back to a default launcher without it". Headless launches now run `gig run <role> [--preset P]`, with `who` kept for the `can.run` check and the stale-preset retry; the "Rejected: using gig start/gig run" clause is replaced by its rebuttal (`who` and `run` work together; the fallback is the who-failed branch); interactive launches still rebuild `command.start` pending the follow-up change. Update any prose describing `ResolveHeadlessAgent`'s prompt-mode mapping.
- `run-kit/architecture/backend-packages`: (modify) if it describes `internal/riff`'s headless launcher or prompt-mode handling.

## Impact

- **Code**: `app/backend/internal/riff/gig.go` (`ResolveHeadlessAgent`, `resolveGig`, deletions), `app/backend/internal/riff/gig_test.go`. `internal/operatorloop` behavior is unchanged at the call site; its tests should be unaffected apart from any that assert the launcher string.
- **Only caller**: `operatorloop/runner.go:38` (`resolveLauncherFn = riff.ResolveHeadlessAgent`). No other package uses `ResolveHeadlessAgent`, `headlessLauncher` or the prompt-mode constants.
- **Runtime dependency**: the run window needs a gig with the `run` subcommand (gig ≥ v0.2.0; installed: v0.2.0). When gig is missing, `who` fails → `DefaultHeadlessLauncher`, as today.
- **Evidence**: no UI-visible change → PR body states `No recording: operator headless launcher internals; no UI or shell surface changes`, plus the Go test results.

## Open Questions

- Should `execHeader` also record what `who` resolved (cli/model/effort), now that the logged launcher no longer shows the provider argv? It would keep run logs as useful for diagnosis as today.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is headless (operator loop) only; interactive launches (riff, operator chat, tutorial, autopilot, fork/resume → `gig start`) are a separate follow-up change | Discussed — user asked "operator or operator and riff"; agreed split by launch kind, headless first | S:90 R:85 A:90 D:90 |
| 2 | Certain | Keep `gig who --json` before launch for `can.run` and the stale-preset retry; launch with `gig run` | Discussed — `who` and `run` work together; this rebuts the memory's recorded rejection | S:85 R:80 A:85 D:85 |
| 3 | Certain | Keep `DefaultHeadlessLauncher` when gig is missing, `who` fails, or `can.run` is false | Discussed — fallback is the who-failed branch; preserves today's behavior on gig-less machines | S:85 R:85 A:90 D:90 |
| 4 | Confident | The `--preset` given to `gig run` is exactly the one `who` accepted (dropped after a stale-preset retry) | Avoids `gig run --preset <stale>` exiting 1 in the run window; a minor divergence is possible if the run window's context hook answers differently from the daemon-side `who` (hook-less), which is acceptable | S:70 R:80 A:75 D:70 |
| 5 | Certain | Delete `headlessLauncher`, the prompt-mode constants and `gigFlagRe`; keep `launcherWithEnv` and the env regexes for the interactive path | Only `headlessLauncher` uses the former (grep confirmed); `ResolveAgent` still needs the latter until the `gig start` change | S:75 R:85 A:85 D:80 |
| 6 | Confident | No change to `operatorloop`'s `sh -c` wrap, stdin brief, process-group kill or outcome capture | `gig run` reads stdin, forwards signals, passes exit codes and stdout through — compatible with `runLauncher` as written | S:70 R:80 A:75 D:80 |
| 7 | Certain | PR states `No recording:` (no UI-observable change) | Constitution § PR Evidence exempts internal backend behavior with nothing observable in UI/shell | S:80 R:90 A:85 D:85 |
| 8 | Confident | Whether `execHeader` should log `who`'s resolved cli/model/effort | Diagnostic nicety; not discussed; easy to add or skip | S:40 R:85 A:50 D:50 |

8 assumptions (5 certain, 3 confident, 0 tentative, 0 unresolved).
