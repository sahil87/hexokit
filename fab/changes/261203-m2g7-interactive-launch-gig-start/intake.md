# Intake: Interactive agent launches run through `gig start`

**Change**: 261203-m2g7-interactive-launch-gig-start
**Created**: 2026-12-03

## Origin

> Interactive agent launches (rk riff, operator chat, tutorial, fork/resume) run through `gig start`; provider detection comes from `gig who` instead of parsing the launcher string.

Conversational. It came out of a `/fab-discuss` session ("After the migration to gig, what does `rk riff` use internally, and what should it use internally?"). This is the **second of two sequential changes**. The first, `261203-kddo-operator-headless-gig-run`, moves operator headless runs to `gig run` and should land first. It establishes the "keep `who` for metadata, launch through gig, fall back to the claude default without gig" pattern and rewrites the memory Design Decision that rejected `gig start` / `gig run`. The user chose to split by launch kind: headless first because it is small and has nothing visible in the UI; interactive second because it changes how a task reaches the agent in its terminal and needs PR recordings for every supported agent.

## Why

**Problem.** Every interactive spawn asks `gig who <role> [--preset P] --json` and then rebuilds the start command in rk. `ResolveAgent` (`app/backend/internal/riff/gig.go`) shell-quotes `command.start`, adds `NAME="$REF"` env assignments in front (`launcherWithEnv`), and returns that string as `ResolvedAgent.Launcher`. Downstream code then **parses the string** to learn which provider it is: `LauncherCommandName` takes the first non-assignment word's basename and decides from it:

- **task delivery** (`deliver.go` `taskDeliveryMode`): `claude` gets the task as a positional argument; anything else gets it typed in after boot;
- **resume/fork** (`shell.go` `resumeForkLauncher`, `riff.go` ~L366–375): claude `--resume <id> [--fork-session]`, codex `fork <id>`, anything else refused;
- **operator skill path** (`cmd/rk/operator.go` ~L514): whether the claude skill pointer is checked.

Three problems:
1. rk duplicates gig's launch contract: argv quoting, env-reference rendering, and the no-shell/PATH rules. Each gig release that changes `start` can make rk launch differently from `gig start` in the same directory (Constitution III).
2. Provider detection is a string-parsing gate that is "deliberately naive about shell grammar". An `env FOO=1` prefix or an unusual definition reads as the wrong provider.
3. The **fork path bypasses gig**. When the resolved launcher's provider differs from the conversation's provider, `riff.go` replaces the launcher with a bare `claude` or `codex`. That drops the preset's model, effort and env.

**Why this approach.** `gig who` stays as the pre-launch metadata query. rk needs `skill_prefix`, the provider, and the "did gig answer at all" signal before the pane exists, to render skill values, pick the delivery mode, and validate resume. The pane command becomes `gig start <role> [--preset P] -- <extra args>`. Rejected: dropping `who` and launching blind with `gig start`. rk could then no longer render skill prefixes or choose the delivery mode, and a gig-less machine would get a pane that fails instead of the claude default.

## What Changes

### `ResolvedAgent` carries the provider; the launcher becomes `gig start`

```go
type ResolvedAgent struct {
    Launcher    string // shell string; the pane command's head
    SkillPrefix string // from who's skill_prefix ("/" when empty)
    Provider    string // basename of who's command.start[0] ("claude", "codex", …); "claude" on the fallback
}
```

- When `who` answers: `Launcher = shellq.QuoteArgvBare(["gig","start",role] + ["--preset",usedPreset]?) + " --"`. The trailing `--` makes every appended argument (task, resume flags) reach the agent unchanged, per `gig start [role] [-- args...]`. `usedPreset` is the preset `who` actually accepted. After the stale-preset retry it is empty, the same rule as in the headless change (share the helper). `none` maps to `--preset claude` (`whoPreset`).
- When `who` fails or gig is missing: `defaultResolvedAgent` stays `{Launcher: DefaultLauncher, SkillPrefix: "/", Provider: "claude"}`.
- **Provider = `path.Base(command.start[0])`**, not `result.cli`. The binary decides which flags work (`--resume` is a property of the `claude` binary). A user CLI definition named e.g. `claude-work` that runs `claude` should keep claude's positional delivery and resume. This keeps today's `LauncherCommandName` meaning without parsing a shell string.

### Consumers switch from `LauncherCommandName(launcher)` to `agent.Provider`

- `deliver.go` `taskDeliveryMode` and `shell.go` `taskPaneShellString`: these take the launcher string today. Thread the provider through. `EffectiveSpec` gains `Provider` next to `Launcher`/`SkillPrefix`, or the delivery decision is made once at the spec seam. Positional composition stays `<launcher> '<task>'`, which is now `gig start session --preset P -- '<task>'`.
- `shell.go` `resumeForkLauncher(launcher, provider, ref, plain)`: appends after the launcher's `--`. Claude: `--resume <id>` or `--resume <id> --fork-session`. Codex: `fork <id>`. Codex's argument order is unchanged from today: rk already composes `codex <flags> fork <id>`, and `gig start -- fork <id>` yields the same `codex <start flags> fork <id>`.
- `riff.go` fork override (~L366): when `agent.Provider != opts.ForkProvider`, **re-resolve through gig with `--cli <ForkProvider>`** instead of a bare binary. That gives `who --cli <p>` metadata and a `gig start <role> --cli <p> --` launcher, so model, effort and env follow gig's CLI entry for the role. If that `who` fails, fall back to today's bare `claude`/`codex` launcher.
- `riff.go` ~L374 ("cannot resume a Claude conversation with launcher …") and `cmd/rk/operator.go` ~L514 (skill-path check): use `agent.Provider`.
- `LauncherCommandName` is deleted if nothing else uses it after the switch. It is used today only by the sites above (grep confirmed: riff.go, deliver.go, shell.go, cmd/rk/operator.go).

### Call sites (all inherit the new launcher through `ResolveAgent` / `ResolveLauncher`)

- `rk riff` CLI (`cmd/rk/riff.go` ~L386) and `POST /api/riff` (`api/riff.go` → `riff.Spawn`).
- Operator chat (`cmd/rk/operator.go` `operatorShellCommand`): `FAB_AGENT_WORKERS=<w> gig start session … --` works unchanged. The env assignment applies to gig and is inherited by the agent it replaces itself with.
- Tutorial (`cmd/rk/tutorial.go`, role `quick`): launches the launcher bare and then types the kickoff. Unchanged apart from the launcher string.
- Autopilot (`internal/autopilot/spawn.go`): consumes only `SkillPrefix`. No change.

### Delete the copied launch contract

Once headless (first change) and interactive both launch through gig, `launcherWithEnv`, `gigEnvNameRe` / `gigEnvValueRe` and the env validation in `parseGigWho` have no consumer (gig owns env references) and are removed. `parseGigWho` keeps the schema/result checks and requires a non-empty `command.start` (needed for `Provider`).

### Behavior differences to expect (document in memory, cover in tests)

- **Agent session name.** Claude's start argv carries `-n <name>`, which gig derives from the working directory. Today `who` runs in the daemon with `Dir=RepoRoot`, so a riff into a worktree gets `-n <repo>`. With `gig start` running in the pane, the name comes from the pane's cwd, i.e. the worktree (`-n <worktree>`). This is arguably more correct; call it out in the PR.
- **Context hooks.** With `--preset` passed, gig skips hooks, the same as today. When rk's ladder (explicit > group > workspace) yields nothing, `gig start` runs without `--preset`, so the `xk gig-context` hook runs in the pane (tab > group > workspace), then the machine default, then `gig.yaml`. Today the daemon-side `who` has no `TMUX_PANE`, so the hook never answers there. The new path is a superset (it adds tab-level), not a conflict. The `who` metadata call, however, still resolves without the hook. If a hook names a preset whose provider differs from the hook-less answer, `Provider` / `SkillPrefix` could disagree with the agent that actually starts. Mitigation: when rk's ladder is empty, read the tab/group/workspace facts the way the hook does and pass the result as `--preset` to both calls. Alternatively accept the gap; decide at apply (see Open Questions).
- **Process.** `gig start` replaces itself with the agent (same PID), so `pane_current_command` and the agent-state hooks see the agent as before. `pane_start_command` now begins with `gig start`. Its only reader is code-server's pane check (`internal/daemon/codeserver.go`), which does not look at agent panes.

### Tests

- `internal/riff/gig_test.go`: `ResolveAgent` yields `gig start <role> [--preset P] --` plus `Provider` from `command.start[0]`; stale-preset retry drops `--preset`; gig missing → default with `Provider: "claude"`.
- `internal/riff/shell_test.go` / `deliver_test.go` / `riff_test.go`: delivery mode and resume/fork composition keyed on `Provider` (claude positional; codex typed; codex `-- fork <id>`; claude `-- --resume <id> --fork-session '<task>'`); fork override re-resolves with `--cli`.
- `internal/testutil/gig.go` (fake gig): extend if any test runs the composed pane command end to end.
- e2e/demo: a riff spawn with a task for **each supported agent** (claude positional, codex typed), plus a fork, to satisfy Constitution § PR Evidence ("Changes to shared agent delivery MUST cover all supported agents").

## Affected Memory

- `run-kit/rk-riff`: (modify) Launcher resolution: interactive launches run `gig start <role> [--preset P] --`, provider from `who`'s `command.start[0]` basename, fork re-resolves with `--cli`, delivery/resume keyed on `Provider`; the remaining "rebuilds `command.start`" text goes; record the session-name (`-n`) cwd shift and the hook/metadata note. Update or retire the `LauncherCommandName` gate prose.
- `run-kit/architecture/backend-packages`: (modify) `internal/riff`'s gig seam (no env rendering; `ResolvedAgent.Provider`).
- `run-kit/architecture/cli`: (modify) if it describes `rk riff` / `rk operator` / `rk tutorial` launcher composition.

## Impact

- **Code**: `app/backend/internal/riff/{gig,shell,deliver,riff,spec}.go` + tests; `app/backend/cmd/rk/{riff,operator,tutorial}.go`; `app/backend/api/riff.go` only if the spec shape changes. `internal/autopilot` is untouched.
- **User-visible**: the agent that starts in a spawned tab should be the same (same CLI/model/effort), except the Claude session name follows the worktree. Task delivery and fork go through a new path, so PR evidence needs `just demo` recordings (desktop + mobile web) of a riff with a task per supported agent and a fork.
- **Dependency**: panes need gig ≥ v0.2.0 (`start`). The gig-missing fallback is unchanged.
- **Ordering**: land after `261203-kddo-operator-headless-gig-run` and reuse its "preset `who` accepted" helper.

## Open Questions

- When rk's preset ladder is empty, should rk add the tab level and pass the result as `--preset` to both `who` and `start`? That would guarantee metadata and the launched agent agree. The alternative is letting the in-pane hook decide `start` alone.
- Does `gig start <role> --` with **no** trailing args behave as plain `gig start <role>`? Verify on gig v0.2.0 before relying on an always-trailing `--`. Otherwise append `--` only when there are extra args.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope: all interactive launches (riff CLI + API, operator chat, tutorial, fork/resume); headless is the separate earlier change | Discussed — user chose the split by launch kind | S:90 R:85 A:90 D:90 |
| 2 | Certain | Keep `gig who --json` for metadata; launch via `gig start`; claude default when gig is missing or fails | Discussed — `who` and `start` work together; rebuts the recorded rejection | S:85 R:80 A:85 D:85 |
| 3 | Confident | Provider = basename of `command.start[0]`, not `result.cli` | The binary decides flag support; keeps today's `LauncherCommandName` meaning for wrapper definitions; a refinement of the discussion's "use result.cli" | S:65 R:80 A:70 D:65 |
| 4 | Confident | The fork override re-resolves through gig with `--cli <provider>` instead of a bare binary | Fixes the dropped model/effort/env; bare-binary fallback kept when `who` fails | S:65 R:80 A:70 D:70 |
| 5 | Confident | Launcher ends with `--` so task and resume args pass through unchanged | `gig start [role] [-- args...]` contract; empty-trailing-`--` behavior to verify | S:70 R:85 A:70 D:70 |
| 6 | Confident | Accept the Claude `-n` session name following the pane cwd (worktree) instead of the repo root | gig derives it from the working directory; more accurate for worktree tabs; documented, not suppressed | S:60 R:80 A:65 D:60 |
| 7 | Confident | Remove `launcherWithEnv`, the env regexes and `LauncherCommandName` once no consumer remains | gig owns env references; grep shows provider gating only at the sites being migrated | S:70 R:80 A:80 D:75 |
| 8 | Certain | PR evidence: `just demo` recordings of a riff with a task per supported agent plus a fork | Constitution § PR Evidence — shared agent delivery must cover all supported agents | S:75 R:85 A:80 D:80 |
| 9 | Tentative | How to keep the `who` metadata consistent with the hook-resolved preset when rk's ladder is empty | Not discussed; two workable options (pass rk-derived `--preset` incl. tab, or accept the gap) | S:40 R:70 A:45 D:35 |

9 assumptions (3 certain, 5 confident, 1 tentative, 0 unresolved).
