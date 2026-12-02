# Intake: hexokit asks gig

**Change**: 261202-lous-hexokit-asks-gig
**Created**: 2026-12-02

## Origin

> Execute step H1 (hexokit asks gig: spawn path, operator and tab naming, the context hook, tab-level preset storage) of the plan at /home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-01-gig-first-cut.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

This change is step **H1** of the cross-repo plan `/home/sahil/code/sahil87/gig/fab/plans/sahil/26-12-01-gig-first-cut.md`, a "gig first cut" plan. **Apply and review must read that whole plan.** Its **Decisions** table and **Rules for the operator** bind this change, and its Reference section, "the contracts", is the specification for gig's CLI. Only the H1 Brief is in scope. H2 (Settings > Agents, the preset choosers, the tab-level preset UI) and F2 (removing fab's agent config) are later steps and MUST NOT be pulled in.

The user started it as a one-shot `/fab-new`. The intake agent asked two questions:

1. **Where `gig hook add` runs** (plan § Open decisions, row H1). Answer: **`rk agent setup` only**. The daemon never writes gig's config on its own. `rk doctor` flags a missing hook and points to `rk agent setup`.
2. **Tab auto-naming and the `quick` role.** The Brief says "tab auto-naming use `quick`". The code launches no agent for auto-naming: the idle-transition tracker (`app/backend/api/auto_name.go`) sends a `fix-tab-name` request into the **operator chat pane** through `deliverOperatorRequest` (`app/backend/api/operator.go`), and that pane is the `session` agent. Answer: **leave auto-naming as is and note the mismatch in the PR**. The operator's unattended runs still move to `quick`.

Prerequisite state, checked at intake: `gig` is installed at `/home/linuxbrew/.linuxbrew/bin/gig`. `gig who --json` prints a `schema: 1` envelope. The four shipped roles are `session`, `worker`, `review` and `quick`. `gig hook ls --json` is empty. `fab --version` is 2.31.2, the R2 release. `gig who quick --preset nope --json` exits **1** with `{"schema":1,"error":{"code":"operational","message":"unknown preset \"nope\" (known: claude, claude-codex, claude-kimi, codex)"}}`.

## Why

**The problem.** Today hexokit asks **fab** how to start an agent. `internal/riff` runs `fab agent [tier] -o yaml` (falling back to `--print`) or `fab agent <tier> --headless -o yaml`. It hands the agent preset to fab through the environment variable `FAB_AGENT_PRESET`, and it stamps that variable on every pane of a spawned tab (`new-window -e FAB_AGENT_PRESET=<name>`), on the operator window and on the operator run window. This has three problems:

1. hexokit calls `fab agent` even in a repo without fab, so it depends on fab for something that isn't fab's job.
2. A preset reaches only processes hexokit spawned. A shell the user opens in a group with a preset ignores the group's preset, and so does any agent started from it. The plan calls this "the seam leaks".
3. The plan's Decisions move ownership of agent CLI definitions, roles and presets to `gig`. gig reads **no** preference from environment variables. It learns scope from a **context hook** instead. F1 (released in R2) already moved fab onto gig, so once hexokit stops passing `FAB_AGENT_PRESET`, fab's dispatched workers follow a group's preset only through gig's hook. The hook is therefore what keeps presets working at all.

**If we don't do this.** hexokit keeps calling `fab agent`, which F2 deletes. Spawned tabs keep the environment-variable seam that gig deliberately does not read, so after F2 a group's preset would stop applying to agents and their dispatched workers.

**Why this approach.** The plan fixes it: hexokit asks `gig who <role> --json` for the launcher, stores a tab's one-off preset as a tmux **window option** instead of an environment variable, and registers a **context hook** (`xk gig-context`). Any `gig` lookup inside a hexokit pane, whether from an agent, a fab worker or a hand-typed command, then sees the tab, group or workspace preset with no environment plumbing. Alternatives are closed by the plan's Decisions table: no environment overrides, and the hook runs with a 300 ms limit and no cache.

## What Changes

### 1. Spawn path: `internal/riff` resolves through `gig who`

Replace the `fab agent` resolution in `app/backend/internal/riff/riff.go`. Today that code is `ResolveAgent`, `ResolveLauncher`, `ResolveHeadlessAgent`, `runFabAgent`, `fabAgentCmd`, `fabAgentYAMLArgs`, `fabAgentArgs`, `fabAgentHeadlessArgs`, `parseFabAgentYAML` and `parseFabAgentOutput`. The replacement runs gig instead:

```
gig who <role> [--preset <name>] --json        # Dir = repoRoot (gig substitutes {dir} = basename of its cwd)
```

- Run it with `exec.CommandContext` and a timeout of about 5 s (the existing `FabTimeout` budget, renamed or replaced by a gig timeout constant), as Constitution I and § Process Execution require. Read stdout only, through `Output()`, so stderr warnings can't pollute the JSON.
- **Strip `TMUX_PANE` (and `TMUX`) from the gig exec's environment.** The daemon, and `rk riff` run from a shell, usually live inside a tmux pane. If those variables were inherited, gig would run the `hexokit` context hook and answer with the *caller's* tab, group or workspace preset, not the spawn target's. hexokit computes the target's preset itself (§ 3) and passes it as `--preset`. Stripping guarantees the hook stays silent for daemon-side and CLI-side resolution.
- **Parse the envelope** `{ "schema": 1, "result": { "cli", "model", "effort", "command": { "start": [...], "run": [...], "prompt": "stdin|argument|flag:<name>" }, "env": { NAME: "$OTHER" }, "can": { "run": bool, … }, "skill_prefix": "…" } }`. Reject `schema != 1`, a missing `result`, and an empty `command.start`, and treat each as a failure.
- **Interactive launcher.** Build `ResolvedAgent{Launcher, SkillPrefix}` from `result.command.start`, shell-quoted with the existing `internal/shellq` helpers (`shellq.QuoteArgv`), and `result.skill_prefix` (an empty value reads as `/`). The launcher stays a shell string because every pane composer (`taskPaneShellString`, `paneShellString`, `buildSkillShellString`, `operatorShellCommand`) consumes one.
- **`env` entries.** gig validates every value as a `$NAME` reference. Render each as a leading shell assignment ahead of the argv, for example `OPENAI_API_KEY="$MOONSHOT_KEY" kimi --auto`, so the reference is resolved by the pane's shell, not the daemon's environment. Emit the names in sorted order so the output is deterministic. `LauncherCommandName` (`internal/riff/shell.go`) MUST skip leading `NAME=value` assignment tokens so provider detection still sees the binary. Fork-provider matching and `taskDeliveryMode` depend on it.
- **Headless launcher.** Build it from `result.command.run`. The result still runs as `sh -c '<launcher>'` with the prompt on stdin, as `operatorloop` uses it today. Map the prompt mode as follows:
  - `stdin` → `<quoted run argv>`
  - `argument` → `<quoted run argv> "$(cat)"`
  - `flag:<name>` → `<quoted run argv> <name> "$(cat)"`

  `can.run == false` or an empty `command.run` falls back to `DefaultHeadlessLauncher` and logs a warning.
- **Unknown or stale preset.** gig exits 1 when `--preset` names an undefined preset. In that case, retry **once without `--preset`**, so gig's own chain decides (user `config.yaml`, then the repo's `gig.yaml`, then `claude`), and log a `slog.Warn` naming the preset. This keeps today's semantics, where "a stale name still spawns" and the lookup falls through.
- **gig missing or failing.** If gig is not on `PATH`, exits non-zero after the retry, times out, or returns a malformed envelope, fall back silently to the existing floor: `DefaultLauncher` (`claude --dangerously-skip-permissions`) with prefix `/`, and `DefaultHeadlessLauncher` (`claude -p --dangerously-skip-permissions`) for headless. Resolution never errors, as today.
- **Remove the `fab agent` exec path entirely,** including the legacy `--print` retry and the `Tier`-named fab argv builders. hexokit MUST NOT invoke `fab agent` anywhere after this change. Delete the `fabconfig.BuiltinTiers`/`ReadTiers` tier reading (`app/backend/internal/fabconfig/fabconfig.go`) if nothing else uses it.
- Suggested signatures, open to change in the plan: `ResolveAgent(ctx, repoRoot, role, preset) ResolvedAgent`, `ResolveHeadlessAgent(ctx, repoRoot, role, preset) string`, with a pure `parseGigWho(stdout []byte, err error) (gigAgent, bool)` seam that tests can exercise in isolation.

### 2. Remove `FAB_AGENT_PRESET` everywhere

Remove the constant `AgentPresetEnv` / `AgentPresetEnvEntry` (`internal/riff/agentpreset.go`) and every use:

- `internal/riff/riff.go`: `fabAgentCmd`, which sets `cmd.Env`.
- `internal/riff/shell.go`: `presetEnvArgs`, which adds `-e FAB_AGENT_PRESET=<name>` to `new-window`, `split-window` and the `new-window -P -F` capture argv. Spawn argvs go back to having no `-e`.
- `internal/operatorloop/runner.go` `openRunWindow`: the run window's `env`.
- `cmd/rk/operator.go`: `windowEnv` for the operator window.
- `cmd/rk/riff.go` help text (line ~103): "every pane of the window runs with FAB_AGENT_PRESET set to it".
- `internal/validate/validate.go:518`: a comment.

`internal/fabsysconfig` reads `FAB_AGENT_PRESET` only as an `origin: env` provenance row from `fab config`. That belongs to Settings > Agents, which is H2 territory, so leave it unless removing it is forced. Update the tests that assert the variable is present (`riff_test.go`, `agentpreset_test.go`, `cmd/rk/riff_test.go`, `cmd/rk/operator_test.go`, `internal/tmux/operator_run_test.go`, `internal/operatorloop/runner_test.go`) so they assert it is **absent**.

### 3. The preset ladder that feeds `--preset`

Every fresh-spawn caller still resolves the preset once through `riff.ResolveAgentPreset` / `PickAgentPreset`. Today's ladder is explicit pick, then the group's `@rk_ses_agent_preset`, then the workspace's `@rk_srv_agent_preset`, then nothing. Resume and fork spawns still resolve nothing. The resulting name is passed to `gig who` as `--preset <name>`. Nothing yields `--preset` omitted, which leaves gig's chain (config, repo, `claude`) to decide. Group and workspace values are **not** stamped onto the new tab. Only an explicit one-off pick is (§ 5), so a later change to the group's preset still flows to the tab.

The reserved name **`none`** comes from the spawn dialog's `NO_AGENT_PRESET` option ("none — no preset, even the machine default"). gig has no `none` preset. Map it to gig's built-in default by passing `--preset claude` in the spawn path, and have the hook (§ 6) answer `claude` when the stored value is `none`. <!-- assumed: "none" maps to gig's built-in `claude` preset — closest equivalent of "no preset, even the machine default"; the chooser itself is reworked in H2 -->

### 4. Roles

Hexokit's fab "tiers" (`default`, `doing`, `fast`, `operator`, `review` plus the repo's `agent.tiers`) give way to gig roles:

| Launch site | File | Today | gig role |
|---|---|---|---|
| Spawned agent tab (dialog, `POST /api/riff`) | `api/riff.go` → `riff.Spawn` | the dialog's tier, default `default` | the dialog's role, default **`session`** |
| `rk riff` CLI spawn | `cmd/rk/riff.go:387` | `""` (fab default tier) | **`session`** |
| Autopilot spawn skill prefix | `internal/autopilot/spawn.go:422` | `""` | **`session`** |
| Operator chat window | `cmd/rk/operator.go` `operatorTier = "operator"` | `operator` | **`session`** |
| Operator unattended run (headless) | `internal/operatorloop/runner.go` `launcherTier = "operator"` | `operator` headless | **`quick`** headless |
| Tab auto-naming | `api/auto_name.go` → operator chat | no launch, delivered into the operator chat | **unchanged**, noted in the PR (asked, see Origin) |
| `rk tutorial` tour agent | `cmd/rk/tutorial.go` `--tier fast` | `fast` | **`quick`** (see Assumptions) |

**Spawn dialog's Agent Tier field.** `GET /api/riff/presets` (`api/riff.go` around line 304) currently returns `tiers` from `fabconfig.ReadTiers`, gated on `fabconfig.IsFabProject`. Replace that with the role names from `gig role ls --json`. The output is `{"schema":1,"result":[{"name","source","by","about"},…]}`; keep the names in gig's order, shipped roles first. The list is no longer gated on a fab project, because gig applies to any repo. When gig is missing or fails, return `[]`, which hides the field as it does today. Rename the wire field and request body field from `tier` to `role`. In `app/frontend/src/components/spawn-agent-dialog.tsx`, relabel the field "Agent Role:" with `aria-label="Agent role"`, set the default to `session`, and send `role`. <!-- assumed: rename tier→role on the API body and preflight JSON, with the dialog label to match; the backend accepts the old `tier` key for one release only if cheap --> Validate the role server-side with the gig name rule `^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`, through `validate.ValidateTier` renamed or reused. An unregistered role is not an error: gig warns and resolves it as a worker.

### 5. Tab-level preset: `@rk_win_agent_preset`

Add a window-scoped user option, following the naming convention (`@rk_<scope>_<name>`, scope `win` = `-w`) and the flair/note pattern:

- **Constant** in `internal/tmux/tmux.go`: `WindowAgentPresetOption = "@rk_win_agent_preset"`, beside `SessionAgentPresetOption` and `ServerAgentPresetOption`.
- **Registry row** in `docs/memory/run-kit/tmux-sessions.md` § Server-Scoped User Options, the option registry table: window (`-w`), its setter, its readers and its meaning. It is a new key, so no `MigrateLegacyOptions` row is needed.
- **Setters** in `internal/tmux`: `SetWindowAgentPreset(ctx, server, windowID, name)` and `UnsetWindowAgentPreset(ctx, server, windowID)` (or equivalent `WindowOptionOp`s), validating the name with `validate.ValidateAgentPresetName`.
- **State the UI receives.** Add the option to the window list format (`tmux.go` around lines 2002–2016) and to `WindowInfo` as `AgentPreset string \`json:"agentPreset,omitempty"\`` (match the existing window JSON casing), then carry it through SSE to the frontend `types.ts` window type. H1 adds no rendering; H2 builds the tab UI.
- **Layout snapshots.** Add it to the capture format (`internal/tmux/layout.go` `layoutWindowFormat`), the `snapshot.Window` struct (`internal/snapshot/snapshot.go`, `AgentPreset string \`json:"agentPreset,omitempty"\``), the capture mapping, and `restore.go`'s `add(tmux.WindowAgentPresetOption, win.AgentPreset)`. A snapshot round trip must preserve it. Older snapshots without the field restore with no option set.
- **Spawn stamps a one-off pick.** When the spawn's **explicit** pick (dialog `agentPreset`, `rk riff --agent-preset`) is non-empty, set `@rk_win_agent_preset=<name>` on the new window right after creation. This replaces the `-e FAB_AGENT_PRESET` stamping. Set it either in the same tmux batch as other window options (the autopilot `WindowOptionOp` pattern) or with `set-option -w -t <windowID>` immediately after `new-window -P`, before the agent can make its first `gig` call where possible. Group or workspace inherited names are **not** stamped. A stamp failure is a best-effort warning; the window exists.
- **Hand-set values** failing the identifier allowlist are skipped with a warning, matching `PickAgentPreset`.

### 6. The context hook: hidden `xk gig-context`

Add a hidden cobra command (`Hidden: true`, like `shell-init` and `operator_hooks`) named `gig-context`, in a new file `app/backend/cmd/rk/gig_context.go`. Contract, from the plan Reference § The context hook:

- gig runs it with no shell, using the caller's environment and working directory, and writes `{"role": "<R>", "cwd": "<dir>"}` on stdin. The command may ignore stdin, but must drain or tolerate it.
- It reads `$TMUX_PANE`. If `TMUX_PANE` or `TMUX` is unset (outside tmux), it **prints nothing and exits 0**.
- It runs **one** direct tmux query against the pane, **not** the daemon (no HTTP, no `rk serve` dependency). The tmux socket comes from `$TMUX` through the existing socket-arg helper (`tmuxSocketArgs(originalTMUX)` / `cliServerLabel` in `cmd/rk`). The query is `display-message -p -t "$TMUX_PANE"` with a format reading `#{@rk_win_agent_preset}`, `#{@rk_ses_agent_preset}`, the window name, the session name, and the server-scoped `@rk_srv_agent_preset`. If a format can't see the `-s` server option, use a second `show-option -sv @rk_srv_agent_preset`, still with no daemon call.
- Precedence: **tab**, then **group**, then **workspace**. The first non-empty value that passes `validate.ValidateAgentPresetName` wins. A stored `none` answers `claude` (§ 3).
- Output, a single JSON line on stdout, exit 0:
  ```json
  {"preset": "claude-codex", "source": "tab <window name>"}
  {"preset": "claude-codex", "source": "group <session name>"}
  {"preset": "claude-codex", "source": "workspace <server name>"}
  ```
  The server name is the socket label `cliServerLabel` derives, `default` for the default socket.
- When no option is set, a tmux error occurs or the pane is gone, it **prints nothing and exits 0**. gig treats empty output as "nothing to say". The command must never print to stdout on error paths. It may log to stderr.
- **Latency.** It must answer well inside gig's **300 ms** limit, so it gets a context timeout of about 200 ms on the tmux exec. Avoid cobra or root-command work that touches the network, config migration or the daemon on this path. Check that `rootCmd`'s `PersistentPreRun` hooks are skipped or cheap for it.
- Tests: tab beats group beats workspace; silence outside tmux (no `TMUX_PANE`); silence when nothing is set; an invalid stored name is skipped; the `none` mapping; the timeout path prints nothing.

### 7. `rk agent setup` registers the hook; `rk doctor` reports it

- **`rk agent setup`** (`app/backend/cmd/rk/agent_setup.go`) gains a step that runs `gig hook add hexokit -- xk gig-context` through `exec.CommandContext` with a timeout. The command is idempotent because `add` replaces a hook of the same name. It runs only from `rk agent setup`, never at daemon start (asked, see Origin). If gig is not on `PATH`, print a one-line note (`gig not installed — skipped context hook registration`) and continue; setup still succeeds. A gig failure is reported on stderr in setup's existing style and does not fail the other artifact families. Follow the existing dry-run and uninstall conventions if setup has them. For example, an uninstall or `--remove` mode runs `gig hook rm hexokit`.
- **`rk doctor`** (`app/backend/cmd/rk/doctor.go`) gains a `gig context hook` row built from `gig hook ls --json`. Entries are `{"name","argv","path"}`. The row has these states, each with a unit test using a fake `gig` on `PATH` (`testutil.WriteStub`):
  - gig not installed → OK row with a note `gig not installed — skipped`, not a failure.
  - hook `hexokit` registered with argv `["xk","gig-context"]` → OK.
  - hook `hexokit` absent → FAIL, hint `run rk agent setup`.
  - hook `hexokit` present with a different argv → FAIL, hint `run rk agent setup to re-register`.
  - `gig hook ls` errors or prints malformed JSON → FAIL, with gig's message in the hint.

### 8. Old preset names

A stored preset name gig does not define still shows as "unknown", as today. The frontend `agentPresetLabel` marks names missing from the list. gig's shipped presets are `claude`, `codex`, `claude-codex` and `claude-kimi`; fab's old `codex-review` and `codex-workers` are gone. The PR body MUST note that group or workspace options still holding those names now resolve through the stale-preset fallback in § 1.

### 9. Docs, help and skill (plan Rule 7)

In the same change, update:

- the `rk agent setup` long help, plus the `rk riff --agent-preset` help that drops the FAB_AGENT_PRESET wording;
- the help-dump expectations (`cmd/rk/help_dump.go` tests or golden files);
- `app/backend/cmd/rk/skill/` and `docs/site/` wherever they describe `fab agent` resolution or `FAB_AGENT_PRESET`, then run the repo's skill sync recipe if one exists;
- `README.md` if it mentions either;
- the memory files listed below.

The skill page MUST NOT describe a command that does not exist.

### 10. Tests first, separately committed (plan Rule 5)

All failing tests are written and committed **first**, in a separate commit whose message starts with `test:`. The implementation follows in later commits. The minimum set is the Brief's "Behavior to test":

- the hook's tab, group and workspace order, and its silence outside tmux;
- a spawn with a one-off pick stamps `@rk_win_agent_preset` and passes **no** environment variable (no `-e`, no `FAB_AGENT_PRESET` on the gig exec);
- each role mapping: spawn → `session`, operator chat → `session`, operator run → `quick` headless, tutorial → `quick`, dialog role passthrough;
- the gig-missing fallback (`DefaultLauncher` / `DefaultHeadlessLauncher`, prefix `/`);
- a snapshot round trip of the tab option;
- the doctor row's states.

Go tests use a **fake `gig`** stub on `PATH` that records its argv, environment and cwd and returns canned envelopes. Add tests for the `--preset` stale retry, `TMUX_PANE` stripping, prompt-mode headless composition, `env` assignment rendering, and `LauncherCommandName` skipping assignments. No test touches the real `~/.config/gig/` (point `$HOME` at a temp dir) or a live hexokit or tmux server (Rule 6).

### 11. PR evidence (plan Rule 9, Constitution § PR Evidence)

The spawn dialog's field changes from tier to role, which is visible in the UI. Required evidence:

- Playwright verification of the spawn dialog;
- `just demo` before and after recordings on desktop and mobile, showing the Agent Role field listing gig roles;
- a spawned tab whose one-off pick stamps the option, verified through the rig and not a live `rk serve`.

The PR body lists the scenarios, notes the auto-naming mismatch (§ 4) and the renamed shipped presets (§ 8), and states anything unverified.

## Affected Memory

- `run-kit/rk-riff`: (modify) launcher resolution moves from `fab agent … -o yaml`/`--print`/`--headless` to `gig who <role> --json`. It covers role names instead of tiers, the `--preset` pass with stale-name retry, `TMUX_PANE` stripping, the gig-missing fallback, the explicit pick stamped on `@rk_win_agent_preset` instead of `-e FAB_AGENT_PRESET`, and the dialog's role field from `gig role ls`.
- `run-kit/operator-loop`: (modify) the run launcher resolves `gig who quick --json` (headless, prompt-mode composition). The run window carries no `FAB_AGENT_PRESET`.
- `run-kit/operator-autopilot`: (modify) the skill prefix comes from `gig who session`, not `fab agent default`.
- `run-kit/tmux-sessions`: (modify) registry row for `@rk_win_agent_preset`; window state field.
- `run-kit/layout-snapshots`: (modify) the window capture and restore carry `agentPreset`.
- `run-kit/architecture/cli`: (modify) the hidden `gig-context` command, `rk agent setup` hook registration, and the `rk doctor` gig-hook row.
- `run-kit/configuration`: (modify) remove the `FAB_AGENT_PRESET` handoff wording and describe the gig context hook as the scope seam.
- `run-kit/ui/dialogs-and-state`: (modify) the spawn dialog's Agent Role field.
- `run-kit/api-and-sockets`: (modify) `/api/riff` body `role` and preflight `roles`.

## Impact

- **Backend Go**:
  - `internal/riff`: `riff.go`, `agentpreset.go`, `shell.go` and their tests.
  - `internal/operatorloop/runner.go`.
  - `internal/autopilot/spawn.go`.
  - `internal/tmux`: `tmux.go`, `layout.go`, and the setters.
  - `internal/snapshot`: `snapshot.go`, `restore.go`, and the capture.
  - `internal/fabconfig`: tier reading, possibly deleted.
  - `internal/validate`.
  - `api`: `riff.go` preflight and body, plus the window JSON.
  - `cmd/rk`: `riff.go`, `operator.go`, `tutorial.go`, `agent_setup.go`, `doctor.go`, new `gig_context.go`, and help-dump.
- **Frontend**: `spawn-agent-dialog.tsx` and its tests, `api/client.ts` (the `RiffPreflight` type with `roles`), `types.ts` (the window `agentPreset`).
- **External dependency**: `gig` on `PATH` (optional; everything degrades without it). The CLI and `--json` envelope are the only contract (plan Decisions).
- **Not touched**: Settings > Agents, `internal/fabsysconfig`, the preset choosers and the group/workspace preset endpoints (all H2); fab-kit; gig. Nothing installs, restarts, or edits real user config (Rule 10).

## Open Questions

- Does a tmux format string from a pane target expand a server-scoped (`set -s`) user option such as `#{@rk_srv_agent_preset}`? If not, the hook makes a second `show-option -sv` call. Apply verifies this against the test socket; it doesn't change the contract.
- Does `rootCmd` run any persistent pre-run work (config load, legacy-home migration) that would cost latency on the hidden `gig-context` path? Apply measures it and bypasses the work if needed.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Scope is the H1 Brief only. H2 (Settings, choosers, tab-level preset UI) and F2 are out | User instruction plus the plan's step table | S:95 R:85 A:95 D:95 |
| 2 | Certain | Roles: spawned tabs → `session`, operator chat → `session`, operator unattended runs → `quick` | Stated verbatim in the H1 Brief | S:95 R:80 A:90 D:95 |
| 3 | Certain | `gig hook add hexokit -- xk gig-context` runs from `rk agent setup` only, never at daemon start; doctor flags a missing hook | Asked. User chose the recommended option, resolving the plan's H1 open decision | S:95 R:80 A:90 D:95 |
| 4 | Certain | Tab auto-naming stays delivered into the operator chat; there is no `quick` launch to repoint. The PR notes the mismatch | Asked. User chose to leave it and note it in the PR | S:95 R:85 A:90 D:95 |
| 5 | Certain | Tests first in a separate `test:` commit; Go tests use a fake `gig`; no real `~/.config/gig` or live hexokit | Plan Rules 5 and 6 bind every step, including hexokit's | S:95 R:70 A:95 D:95 |
| 6 | Certain | Remove every `FAB_AGENT_PRESET` from launcher resolution, tab `new-window`/`split-window`, the operator window and the operator run; hexokit no longer calls `fab agent` | Brief, plus the plan's no-environment-overrides decision | S:95 R:75 A:90 D:90 |
| 7 | Confident | The spawn path strips `TMUX_PANE`/`TMUX` from the `gig who` exec and passes the hexokit-computed ladder name as `--preset` | The daemon and CLI run inside some pane; the hook would otherwise answer for the caller's tab, not the target's | S:60 R:80 A:80 D:75 |
| 8 | Confident | When `--preset <name>` exits 1 (stale or unknown preset), retry once without `--preset`, then fall back to `DefaultLauncher` | Preserves today's "a stale name still spawns" semantics; gig exits 1 on an unknown `--preset` (verified) | S:55 R:85 A:75 D:70 |
| 9 | Confident | The launcher shell string is `shellq.QuoteArgv(command.start)`; `env` renders as leading `NAME="$REF"` assignments; `LauncherCommandName` skips assignments | Pane composers consume a shell string; gig validates env values as `$NAME` references meant for the caller's environment | S:50 R:80 A:75 D:65 |
| 10 | Confident | Headless launcher from `command.run` by prompt mode: stdin as is, `argument` adds `"$(cat)"`, `flag:<n>` adds `<n> "$(cat)"`; `can.run=false` → `DefaultHeadlessLauncher` | `operatorloop` runs `sh -c '<launcher>'` with the brief on stdin; the plan defines the three prompt modes | S:55 R:80 A:75 D:70 |
| 11 | Certain | Only an explicit one-off pick is stamped on `@rk_win_agent_preset`; inherited group or workspace names are not | Brief: "A one-off pick … is written to the new tab's option". Stamping inherited names would freeze them | S:80 R:80 A:80 D:80 |
| 12 | Certain | The hook resolves the tmux socket from `$TMUX` and the pane from `$TMUX_PANE` with one direct tmux query (~200 ms ctx timeout); the workspace name is the socket label | Brief: no daemon call, well inside 300 ms; reuses the existing `tmuxSocketArgs`/`cliServerLabel` helpers | S:75 R:85 A:80 D:80 |
| 13 | Certain | The dialog's role list comes from `gig role ls --json` names in gig's order, no longer gated on a fab project; gig missing → `[]` hides the field | Brief: "lists `gig role ls` instead of fab's tiers"; gig is repo-agnostic | S:80 R:85 A:80 D:75 |
| 14 | Confident | Doctor row states: gig missing (OK, skipped), registered (OK), absent (FAIL → `rk agent setup`), wrong argv (FAIL), `ls` error (FAIL) | Brief requires a doctor row and tests of its states; mirrors the existing agent-hooks check style | S:65 R:85 A:75 D:70 |
| 15 | Confident | Rename the spawn API and preflight field `tier` → `role` (dialog label "Agent Role") with default `session` | Brief only says the field lists gig roles; renaming keeps vocabulary honest but touches the API contract | S:45 R:70 A:60 D:50 |
| 16 | Confident | `rk tutorial`'s `--tier fast` becomes role `quick` (flag renamed `--role`) | The Brief doesn't name the tutorial; `fast` is fab's alias for the cheap role, and the plan's F1 maps fab names onto gig roles | S:35 R:80 A:55 D:50 |
| 17 | Confident | Reserved `none` maps to gig's built-in `claude` preset, both in `--preset` and in the hook's answer | gig has no `none`; `claude` is gig's built-in default, the closest match to "no preset, even the machine default" | S:35 R:80 A:55 D:45 |
| 18 | Confident | Delete `fabconfig.BuiltinTiers`/`ReadTiers` if unused after the change; leave `internal/fabsysconfig` (Settings, H2) alone | Avoids dead code without reaching into H2 territory | S:60 R:85 A:75 D:70 |

18 assumptions (9 certain, 9 confident, 0 tentative, 0 unresolved).
