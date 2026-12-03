# Intake: Operator Chat Resolves gig's `orchestrator` Role

**Change**: 261203-55cg-operator-chat-orchestrator-role
**Created**: 2026-12-03

## Origin

Conversational, from a `/fab-discuss` session in this repo on 2026-12-03. The user's opening message:

> Currently when I start "rk operator" i get fable - probably because operator is linked to "session".
> Should we link "operator" to "worker" or "quick" instead? We don't need such highly capable costly
> models for the operator

What the discussion established:

- Only the `rk operator` **chat window** resolves gig's `session` role (the strongest model). The
  operator's **unattended runs** already resolve `quick` (`internal/operatorloop/runner.go`
  `launcherRole = riff.RoleQuick`) and stay there.
- `worker` and `quick` were both rejected for the chat: `worker` is tuned for implementation and moves
  to other vendors with the preset; `quick` is too light for a chat that can merge pull requests and
  writes instructions later runs follow, and would tie the chat's model to the headless runs'.
- A hexokit-registered `operator` role was rejected: a registered role follows the *worker's* CLI, so
  the chat would silently change vendor on any preset that moves the worker.
- **Chosen:** gig ships a fifth role, `orchestrator` (the user's name for it). It follows the
  session's CLI and has its own cheaper default in each CLI definition (worker's model, medium
  effort). That is the gig change `261203-tuht-ship-orchestrator-role`, merged and released first.
  This change points the operator chat at it.
- User, on scope: "oprator chat only. Fab pipeline session - nothing special about them - the remain
  the role \"sesion\" like any other agent chat."
- User, on the word: "Regarding the naming collision - clean it - reduce the use of the word
  orchestrator where we don't mean this orchestrator role."
- Interactive versus headless stays gig's verb (`gig start` / `gig run`), not a mode that picks a
  model.

## Why

1. **The problem.** `rk operator` launches the chat through `gig start session`, so it runs on whatever
   the preset gives a session: the strongest model at high effort (Fable 5.2 high in the user's
   preset, opus high on gig's default). The chat coordinates agents and keeps the tracked-item ledger;
   it does no implementation work and does not need that tier. Its context is long-lived and tab
   auto-naming requests are delivered into it, so every turn is paid for at the top rate.
2. **If we don't fix it.** Every HexoKit install keeps paying session rates for its coordinating chat,
   and the only way down is to make the whole preset's `session` cheaper, which also downgrades every
   ordinary agent tab.
3. **Why this approach.** gig is the only owner of "which CLI, model and effort for this role"
   (Constitution III: wrap, don't reinvent). The fix is to ask gig for the right role, not to pick a
   model in rk. The role now exists in gig; hexokit's part is one role name plus a safe answer for a
   gig that predates it.

## What Changes

### 1. The operator chat resolves `orchestrator`

`app/backend/internal/riff/gig.go` gains the role constant next to the two it has:

```go
// RoleOrchestrator is the role of the operator chat: a conversation that
// coordinates other agents. gig resolves it on the session's CLI with a
// lighter model.
RoleOrchestrator = "orchestrator"
```

`app/backend/cmd/rk/operator.go`: `operatorRole = riff.DefaultRole` becomes
`operatorRole = riff.RoleOrchestrator`. The chat pane's launcher becomes
`gig start orchestrator [--preset <P>] --` (it is `gig start session …` today).

Nothing else changes role:

| Launch site | Role | Changed? |
|---|---|---|
| `rk operator` chat window | `orchestrator` | **yes** (was `session`) |
| Operator unattended runs (`operatorloop`) | `quick` | no |
| Spawned agent tabs (`POST /api/riff`, `rk riff`) | `session` (or the dialog's pick) | no |
| Autopilot skill prefix | `session` | no |
| `rk tutorial` | `quick` (`--role` default) | no |

The `@rk_win_role=operator` window mark, the `operator` window name, the `_rk-operator` session, the
kickoff, the agent-preset ladder aimed at the hidden operator session and `--workers` are untouched.
"Role" there means the tmux window role; this change is only about the gig role name.

### 2. An older gig: fall back to `session`

A gig released before the role exists answers `gig who orchestrator --json` with exit 0,
`result.registered: false`, a warning, and the **worker's** CLI and model. Launching that would put
the chat on the wrong agent. So:

- `gigResult` (the parsed `result` of `gig who --json`) reads `registered` (`bool`).
- The operator's resolution asks for `orchestrator`; when gig answers **and** reports
  `registered: false`, it resolves `session` instead and launches `gig start session …`, logging one
  warning (`slog.Warn`, in the style of the existing "gig refused the agent preset" line) that says
  gig does not know the `orchestrator` role and names `gig update`.
- A missing `registered` key reads as `false`, which takes the same safe path.
- Everything else about resolution is unchanged: the stale-preset retry (a refused `--preset` is
  retried once without it), the never-errors floor (gig absent, failing, timing out or malformed gives
  the default Claude launcher), and the preset that the answering lookup used is the preset the
  launcher carries.

Shape: a small function in `internal/riff` beside `ResolveAgent`, for example

```go
// ResolveAgentOr resolves role, or fallback when gig answers that it does not
// know role (a gig older than the role, which would resolve it as a worker).
func ResolveAgentOr(ctx context.Context, repoRoot, role, fallback, preset string) ResolvedAgent
```

used by `rk operator` through its existing `operatorResolveAgentFn` seam. `ResolveAgent`,
`ResolveLauncher` and `ResolveHeadlessAgent` keep their behavior for every other caller (a spawn
dialog pick of a role gig does not know still resolves the way it does today).

`internal/testutil/gig.go`'s canned `GigWho` envelope gains a way to say "not registered" whose zero
value keeps today's meaning (registered), so existing tests are unaffected.

### 3. Help and comments that name the role

- `cmd/rk/operator.go`: the file comment ("running the session-role launcher", "`gig who session
  --json`") and the command's `Long` help ("running the session-role agent", "resolved via 'gig who
  session --json'") say `orchestrator`, and the help gains one sentence on the older-gig fallback.
- `internal/riff/gig.go`: the `DefaultRole` comment stops listing the operator chat.
- `README.md` and `docs/site/`: any sentence that says the operator chat uses the session role. The
  `rk operator` command-table row ("the server-wide orchestrator agent tab") stays: that is this role.
- CLI help is governed by the toolkit standards (`shll standards`); check them before editing help
  output, README or `docs/site/` (Constitution § Toolkit Standards).

### 4. Stop using "orchestrator" for anything but this role

The noun now names a gig role and the operator chat that plays it. Everywhere else it is replaced.
Verb and activity forms ("orchestrates", "orchestration"), HexoKit's tagline ("agent orchestration
dashboard" / "framework"), product names ("Agent Orchestrator", `docs/ao/`), the product-category
phrase in `docs/wiki/competitive-landscape.md`, `fab/changes/**`, `fab/plans/**` and
`docs/memory/**/log*.md` are left alone.

| Where | Today | Becomes (wording may vary, meaning may not) |
|---|---|---|
| `internal/cron/dir.go`, `tick.go`, `evaluate.go`, `evaluate_test.go` | "the tick orchestrator" | "the tick driver" |
| `internal/riff/riff.go`, `shell.go`, `riff_test.go` | "the fan-out orchestrator", "the orchestrator constructs/can target" | "the fan-out caller", "the caller" |
| `cmd/rk/mux_sessions.go` comment and `--help` text | "external orchestrators consume", "the spawn-candidate set an orchestrator wants" | "external tools consume", "the spawn-candidate set a caller wants" |
| `cmd/rk/skill/mux.md` and its published copy `docs/site/skill/mux.md` | "the candidate set an orchestrator picking a spawn target wants" | "the candidate set a caller picking a spawn target wants" |
| `internal/tmux/tmux.go` (`RoleOption`, `Role` field comments) | "the window's orchestration role" | "the window's role" |
| `docs/specs/architecture.md` | "called directly by the orchestrator agent" | "called directly by the operator agent" |
| `docs/specs/design.md` | "HexoKit is a terminal orchestrator." | "HexoKit is a terminal-first tool for running agents." |
| `docs/specs/short-term-goal.md` | "An orchestrator inspired from ao and fab-kit to run agent sessions" | "A tool inspired by ao and fab-kit to run agent sessions" |

Kept, because they mean this role: `cmd/rk/operator.go` ("the server-wide orchestrator agent tab",
"pins it as the server's orchestrator"), `cmd/rk/role.go` ("the orchestrator window the sidebar
pins"), `README.md`'s `rk operator` row.

Memory files that use the noun for something else get the same rewording at hydrate:
`run-kit/cron`, `run-kit/architecture/cli`, `run-kit/ui/sidebar`, `run-kit/tmux-sessions`,
`run-kit/rk-riff`, `run-kit/ui/keyboard-and-palette`, `run-kit/architecture/testing`,
`run-kit/agent-messaging` (check each use: one that means the operator stays).

The skill topic copies must stay identical where a test compares them (`cmd/rk/skill/*.md` and
`docs/site/skill/*.md`); follow whatever sync step the repo uses.

### 5. Tests

- `internal/riff`: `orchestrator` registered → launcher `gig start orchestrator --` (and with
  `--preset P` when the ladder supplies one); gig answers `registered: false` → launcher
  `gig start session …`, one warning; `registered` key absent → same; gig absent or malformed → the
  default launcher, as today; the stale-preset retry still happens before the fallback decision.
- `cmd/rk/operator_test.go`: `rk operator` asks its resolve seam for `orchestrator` with `session` as
  the fallback; the composed pane command carries the resolved launcher.
- No test for other launch sites changes, and none should need to.

### 6. PR evidence

Nothing renders differently in the dashboard or the desktop shell: the change is which gig role the
operator pane's launcher names. The PR body states
`No recording: the change alters the gig role the operator chat's launcher resolves; no UI or shell surface renders differently`
and describes the validation: the unit tests above, plus one run of `rk operator` on a throwaway tmux
server (never the user's) showing the pane command is `gig start orchestrator --` against the released
gig, and `gig start session --` against a gig that does not know the role (a fake `gig` on `PATH`).

### Non-Goals

- Not moving the operator's headless runs off `quick`, and not giving them their own role.
- Not moving tab auto-naming out of the operator chat (it would be a separate change).
- Not changing `rk tutorial`'s default role.
- No `rk doctor` row and no minimum-gig-version check: the fallback covers an older gig.
- No change to fab pipeline sessions or ordinary agent tabs: they stay on `session`.
- No frontend change. The spawn dialog and Settings > Agents list roles from `gig role ls --json`,
  so they show the fifth role once gig is updated.
- fab-kit's own use of the word "orchestrator" is a separate change in the fab-kit repo; the deployed
  copies under `.claude/skills/` and `.agents/skills/` are not edited here.

## Affected Memory

- `run-kit/rk-riff`: (modify) "Roles per launch site" (operator chat → `orchestrator`, with the older-gig fallback to `session`), the `ResolveAgentOr` seam and `gigResult.registered`, the role constants; reword non-role uses of "orchestrator"
- `run-kit/cron`: (modify) the `rk operator` launcher description (`session`-role → `orchestrator`-role); "tick orchestrator" → "tick driver"
- `run-kit/architecture/cli`: (modify) the `operator` command row and its design decision naming the role; reword non-role uses
- `run-kit/tmux-sessions`: (modify) wording only
- `run-kit/ui/sidebar`: (modify) wording only
- `run-kit/ui/keyboard-and-palette`: (modify) wording only
- `run-kit/architecture/testing`: (modify) wording only
- `run-kit/agent-messaging`: (modify) wording only

## Impact

- **Code**: `app/backend/internal/riff/gig.go` (constant, `registered`, `ResolveAgentOr`),
  `app/backend/cmd/rk/operator.go` (role, seam, help), `app/backend/internal/testutil/gig.go`;
  comment-only edits in `internal/cron`, `internal/riff`, `internal/tmux`, `cmd/rk/mux_sessions.go`.
- **Docs**: `README.md`, `docs/site/skill/mux.md` + `cmd/rk/skill/mux.md`, `docs/specs/{architecture,design,short-term-goal}.md`, the memory files above.
- **Behavior**: with gig ≥ the release that ships `orchestrator`, a newly opened operator chat runs on
  the session's CLI at the lighter default (claude sonnet medium on gig's default preset, unless the
  preset assigns `orchestrator`). With an older gig, or none, it behaves exactly as today. An operator
  window that is already open keeps its model until it is closed and reopened.
- **Dependencies**: gig's `orchestrator` role (change `261203-tuht-ship-orchestrator-role` in the gig
  repo). No hard version floor.

## Open Questions

None.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The operator chat resolves gig's `orchestrator` role | Discussed — user chose a new shipped gig role over `worker`, `quick` and a registered role, and named it | S:95 R:85 A:95 D:95 |
| 2 | Certain | Operator unattended runs stay on `quick` | Discussed — user confirmed "headless … stuck to gig's quick, conversation goes to a new role" | S:90 R:85 A:90 D:90 |
| 3 | Certain | Fab pipeline sessions and ordinary agent tabs stay on `session` | Discussed — user: "nothing special about them - the remain the role session" | S:95 R:85 A:95 D:95 |
| 4 | Certain | On a gig that reports the role as not registered, resolve `session` instead | Discussed — proposed twice in the discussion ("retry as session when gig reports the role as unknown") and accepted; an older gig would otherwise launch the worker's CLI | S:80 R:85 A:90 D:85 |
| 5 | Certain | The noun "orchestrator" is removed wherever it does not mean this role | Discussed — user: "reduce the use of the word orchestrator where we don't mean this orchestrator role" | S:85 R:90 A:85 D:80 |
| 6 | Confident | Verb/activity forms, the product tagline, product names, the competitive-landscape category term, change history, plans and memory logs keep the word | The instruction targets the noun used for other things; the tagline and product names are identity, and history is not rewritten | S:55 R:90 A:70 D:60 |
| 7 | Confident | The fallback lives in a new `ResolveAgentOr` used only by `rk operator`; other callers keep `ResolveAgent` | Only the operator asks for a role an older gig lacks; changing `ResolveAgent` would alter spawn-dialog picks | S:55 R:85 A:80 D:70 |
| 8 | Confident | The fallback logs one warning naming `gig update`, and adds no `rk doctor` row | Matches the existing stale-preset warning; a doctor row was not requested | S:50 R:90 A:75 D:65 |
| 9 | Confident | A missing `registered` key is treated as not registered | The safe side: it launches `session`, which is today's behavior | S:50 R:90 A:80 D:80 |
| 10 | Confident | "tick orchestrator" becomes "tick driver"; riff's and mux's "orchestrator" becomes "caller"/"tool" | Plain words for what each is; comment and help text only | S:45 R:95 A:75 D:60 |
| 11 | Confident | Three spec files get one-phrase rewordings although specs are human-curated | The user asked for the cleanup in this repo, and each edit is a single phrase that keeps the sentence's meaning | S:55 R:90 A:65 D:60 |
| 12 | Confident | No recording in the PR; validation is unit tests plus a throwaway-rig `rk operator` run | Constitution § PR Evidence exempts changes with nothing observable in the UI or shell | S:60 R:85 A:80 D:75 |
| 13 | Confident | Tab auto-naming stays delivered into the operator chat | Raised in the discussion as a separate saving; the user did not ask for it | S:60 R:85 A:75 D:75 |

13 assumptions (5 certain, 8 confident, 0 tentative, 0 unresolved).
