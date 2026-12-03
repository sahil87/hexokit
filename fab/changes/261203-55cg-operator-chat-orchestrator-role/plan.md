# Plan: Operator Chat Resolves gig's `orchestrator` Role

**Change**: 261203-55cg-operator-chat-orchestrator-role
**Intake**: `intake.md`

## Requirements

### Operator: Interactive launch

#### R1: Use gig's orchestrator role for the operator chat

The operator chat MUST resolve gig's `orchestrator` role and use the resulting launcher, provider and skill prefix. gig owns the choice of CLI, model and effort.

| Launch site | Role |
| --- | --- |
| `rk operator` chat window | `orchestrator` |
| Operator unattended runs | `quick` |
| Spawned agent tabs via `POST /api/riff` and `rk riff` | `session` or the spawn dialog's pick |
| Autopilot skill prefix and ordinary Fab pipeline sessions | `session` |
| `rk tutorial` | `quick` by default |

- **GIVEN** gig registers `orchestrator` and a new operator window is needed
- **WHEN** `rk operator` resolves the agent with the hidden session's preset ladder
- **THEN** the pane command uses `gig start orchestrator [--preset P] --` with the preset that answered
- **AND** the tmux role mark, window and session names, kickoff, and `--workers` keep their existing behavior

#### R2: Fall back to the session role on older gig releases

The operator MUST use `ResolveAgentOr` to ask gig for `orchestrator` and resolve `session` when a successful answer has `result.registered: false` or omits the key. It MUST emit one warning for the unknown role that names `gig update`. Any refused preset MUST be retried without the preset before using that lookup's answer. A failed lookup MUST continue to use the default Claude launcher. The general-purpose interactive and headless resolvers MUST retain their behavior for other callers.

- **GIVEN** a successful `orchestrator` lookup reports an unregistered role
- **WHEN** the operator resolves the launcher
- **THEN** one role warning is logged and a second lookup resolves `session` with the preset that the first lookup accepted, if any
- **AND** the fallback launcher uses the preset accepted by the session lookup and its provider and skill prefix

- **GIVEN** gig refuses the supplied preset and reports an unknown role on retry
- **WHEN** the operator falls back to `session`
- **THEN** the session lookup and resulting launcher omit the stale preset

- **GIVEN** gig is absent, fails, times out or returns a malformed answer
- **WHEN** lookup fails after the existing retry rules
- **THEN** the launcher, prefix and provider use the default Claude values

#### R6: Launch phases fit their callers' deadlines
`rk operator`'s work before the JSON receipt (the singleton probe, launcher resolution and window creation) SHALL run under one cumulative setup budget, `operatorSetupTimeout` = 15 s, whose last `operatorCreateReserve` = 5 s is reserved for window creation. Launcher resolution SHALL get the setup deadline minus the reserve; when that runs out, resolution degrades to the default launcher exactly as any gig timeout does (never an error). Window creation SHALL run under the setup context, not the resolution's, so slow lookups can never leave it an expired context. Resolution SHALL be abandoned at its deadline: the command stops waiting for the resolver the moment the resolution budget expires and proceeds with the default launcher, without waiting for a lookup subprocess to be reaped (`gigsettings` allows a killed subprocess a further `WaitDelay` to release inherited pipes), so window creation always starts with the full reserve left. Every subprocess stays individually bounded (each gig lookup by `riff.GigTimeout`, each tmux call by a context with a timeout). The cumulative worst case SHALL fit both callers with time to report: setup 15 s < `operatorStartReceiptTimeout` (30 s), and setup + kickoff (`operatorServerDeliverDeadline` 60 s in server mode, `operatorDeliverDeadline` 25 s interactively, each + `operatorCmdTimeout` 10 s) = 85 s < `operatorStartProcessTimeout` and `cron.DefaultRespawnTimeout` (90 s). The budgets are package-level vars so tests can shrink them (the `operatorDeliverDeadline` precedent); the comments state the arithmetic against the callers' bounds.

- **GIVEN** a refused preset and a gig that reports `orchestrator` as not registered, with every lookup slow enough that the three together exceed the resolution budget
- **WHEN** `rk operator -L <server>` runs
- **THEN** the operator window is created exactly once, with the launcher resolution reached before its budget ran out or the default launcher otherwise
- **AND** the command does not fail with `context deadline exceeded`, and the receipt is printed within the setup budget

### CLI and documentation: Role terminology

#### R3: Document the operator chat role

The operator's Go comment and CLI help MUST describe its `orchestrator` lookup. Help MUST describe the older-gig `session` fallback. The `DefaultRole` comment MUST describe its other consumers. README and published workflow docs MUST use accurate role wording and preserve the README's operator command row.

- **GIVEN** a reader checks `rk operator --help` or the operator's launch documentation
- **WHEN** the reader looks up which role the chat uses
- **THEN** the documentation identifies `orchestrator` and describes older-gig compatibility

#### R4: Use precise wording for other components

The specified cron comments MUST call the tick coordinator the “tick driver”. Riff comments MUST use “fan-out caller” or “caller”. Mux sessions help, comments, and the skill topic MUST use “external tools” or “caller” as appropriate, with byte-identical published and embedded skill copies. The tmux comments MUST say “the window's role”. The architecture, design, and short-term-goal specs MUST use the replacement phrases in the intake.

- **GIVEN** a reader searches for the noun in the affected source and docs
- **WHEN** they inspect the reworded references
- **THEN** the operator chat retains the role noun in the specified help and comments, and each other edited reference describes the thing it means
- **AND** the activity forms, tagline, product names, competitive-landscape category references, and history retain their wording

### Verification: Launcher evidence

#### R5: Verify the role selection and fallback

Backend tests MUST exercise the role and preset lookup, the fallback cases and warning, and the operator seam and pane command. Apply MUST run the requested lint, backend tests and production build and verify actual pane commands on throwaway tmux servers using released gig and a fake older gig. The PR description MUST use the no-recording explanation from the intake and include the verification results.

- **GIVEN** the changed rk binary, a gig release with the role, and a fake older gig
- **WHEN** a fresh operator is opened in a throwaway tmux server with each gig on PATH
- **THEN** the recorded pane commands contain `gig start orchestrator --` and `gig start session --`, respectively

### Non-Goals

- Frontend changes, gig configuration or version enforcement, and a new doctor row.
- Changes to unattended runs, tab auto-naming, other agent launchers, or Fab's skills.
- Changes to memory during apply. Hydrate owns the affected memory topics and terminology review.

## Tasks

### Phase 1: Setup

- [x] T001 Run fresh-worktree setup with `just setup` from `justfile`. <!-- R5 -->

### Phase 2: Core Implementation

- [x] T002 Add the role, registration field and shared interactive launcher composition in `app/backend/internal/riff/gig.go`. Add an opt-out from registration to the canned envelope in `app/backend/internal/testutil/gig.go`. <!-- R2 -->
- [x] T003 Implement the opt-in fallback in `app/backend/internal/riff/gig.go` and cover role, preset, warning and failure paths in `app/backend/internal/riff/gig_test.go`. <!-- R2 --> <!-- rework: the warning-capture test in gig_test.go restores slog.Default() only; the temporary logger also redirects the standard log writer and clears its flags, so later tests write into this subtest's buffer — save and restore log.Writer() and log.Flags() in cleanup too -->
- [x] T004 Use the fallback resolver and role in `app/backend/cmd/rk/operator.go`. Update `app/backend/cmd/rk/operator_test.go` to check the seam arguments and composed launch command. <!-- R1 --> <!-- rework: runOperator shares one operatorCmdTimeout context between the gig lookups (now up to three: refused preset, unregistered orchestrator, session) and tmux window creation, so slow lookups leave window creation an expired context ("tmux new-window failed: context deadline exceeded") — give the gig resolution and the window creation independent bounded budgets under the caller's context, and add a regression test for the slow-lookup sequence -->
- [x] T008 Replace the three independent pre-receipt timeouts in `app/backend/cmd/rk/operator.go` with the single setup budget and creation reserve of R6 (resolution under the setup deadline minus the reserve; window creation under the setup context). Rewrite the timing comments with the arithmetic against the API and cron bounds. In `app/backend/cmd/rk/operator_test.go`, cover the slow three-lookup sequence in server mode with shrunken budgets, and assert after `runOperator` returns that exactly one new-window call was recorded. <!-- R6 --> <!-- rework: cycle 2, revise plan — cycle 1 gave probe, resolution and creation 10 s + 15 s + 10 s, which is 35 s against the 30 s receipt bound and 105 s with kickoff against the 90 s process bounds --> <!-- rework: cycle 3, fix code — the resolver call is synchronous, so a lookup subprocess that holds inherited stdout/stderr keeps it running up to gigsettings' WaitDelay past the resolution deadline and eats the creation reserve (new-window started at 11.06 s, a 4.5 s creation was killed at 15.02 s); abandon resolution at its deadline instead of waiting for it to return, and add a regression backed by a real subprocess that holds its pipes -->

### Phase 3: Polish

- [x] T005 Update the operator comment and help in `app/backend/cmd/rk/operator.go`, the default role comment in `app/backend/internal/riff/gig.go`, and the launch notes in `README.md` and `docs/site/workflows.md` after checking the toolkit standards. <!-- R3 -->
- [x] T006 Apply the wording table to `app/backend/internal/cron/dir.go`, `app/backend/internal/cron/tick.go`, `app/backend/internal/cron/evaluate.go`, `app/backend/internal/cron/evaluate_test.go`, `app/backend/internal/riff/riff.go`, `app/backend/internal/riff/shell.go`, `app/backend/internal/riff/riff_test.go`, `app/backend/cmd/rk/mux_sessions.go`, `app/backend/internal/tmux/tmux.go`, `docs/specs/architecture.md`, `docs/specs/design.md`, `docs/specs/short-term-goal.md`, and `docs/site/skill/mux.md`. Run `scripts/sync-skill.sh` to refresh `app/backend/cmd/rk/skill/mux.md`. <!-- R4 -->

### Phase 4: Verification

- [x] T007 Run `just lint`, `just test-backend` and `just build` from `justfile`. Check both launch paths using the built `rk` on throwaway tmux servers and record the PR evidence in this plan. <!-- R5 --> <!-- rework: re-run just lint, just test-backend and just build after the fix --> <!-- rework: cycle 2 — re-run just lint, just test-backend and just build --> <!-- rework: cycle 3 — re-run just lint, just test-backend and just build -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: The operator asks for `orchestrator` and launches through gig with the resulting provider, prefix and preset.
- [ ] A-002 R2: An unregistered answer selects the session launcher and emits one actionable role warning.
- [ ] A-003 R3: Operator help and launch docs explain the chat's role and older-gig compatibility.
- [ ] A-004 R4: The terminology in the intake's wording table is updated and both mux skill files are byte-identical.
- [ ] A-005 R5: Lint, backend tests, production build and both isolated pane-command checks pass.

### Behavioral Correctness

- [ ] A-006 R1: Other launch sites retain their documented roles, and the operator's names, role mark, kickoff, preset ladder and `--workers` behave as before.
- [ ] A-007 R2: The general-purpose resolvers keep their existing behavior, including for unregistered spawn-dialog choices.
- [ ] A-008 R4: The specified references to the operator chat, product terminology and historical material retain their wording.

### Scenario Coverage

- [ ] A-009 R5: Backend tests check both resolver paths and the CLI seam and pane command, and the PR evidence records the isolated real-gig and older-gig runs.

### Edge Cases & Error Handling

- [ ] A-010 R2: An omitted `registered` key takes the compatibility path, and unavailable gig or failed or malformed lookup uses the default launcher.
- [ ] A-011 R2: A refused preset is retried before the role decision and the launch matches the answering lookup.
- [ ] A-017 R6: Probe, launcher resolution and window creation share one 15 s setup budget with 5 s reserved for creation; the worst case is 15 s before the receipt and 85 s in total, inside the 30 s and 90 s caller bounds.
- [ ] A-018 R6: A slow refused-preset, unregistered-role sequence still creates exactly one operator window and never fails with an expired context; a test asserts it after `runOperator` returns.

### Code Quality

- [ ] A-012: New code follows surrounding naming, structure and best-effort error handling.
- [ ] A-013: Interactive launch assembly and preset retry logic are reused.
- [ ] A-014: Functions stay focused, and comments document contracts.
- [ ] A-015: Backend tests cover the new role selection and compatibility behavior.

### Security

- [ ] A-016 R2: Gig lookups use the existing argument-slice runner with bounded contexts. Pane launchers use the shared argv quoting path.

## Notes

PR evidence text from the intake:

> No recording: the change alters the gig role the operator chat's launcher resolves; no UI or shell surface renders differently

- `just lint`, `just test-backend` and `just build` passed. The backend suite passed on retry after an Xtigervnc banner timeout in its first run.
- The riff tests cover registered, unregistered, missing-registration and failed lookups, including preset retry and the compatibility warning. The operator tests check the requested role, fallback and composed pane command.
- Running the built `rk operator` on an isolated tmux server with gig v0.3.0 produced `gig start orchestrator --`. A stub Claude executable received the kickoff and the `sonnet` and `medium` arguments from gig.
- On a second isolated server, a fake older gig reported `registered: false` for `orchestrator`. The pane command was `gig start session --`, the stub provider received the kickoff, and rk emitted one warning naming `gig update`.
- Rework verification passed with `just lint`, `just test-backend` and `just build`. The timeout regression reproduced the shared deadline before the fix and verified a fresh tmux deadline afterward. The rebuilt CLI opened the operator with `gig start session --` on an isolated server after three 3.7-second lookups against a fake older gig and a stale workspace preset. The released-gig launch also passed.
- The second rework passed lint, the full backend suite on retry after an API package failure, and the production build. The server-mode regression verified the resolution cutoff, creation reserve, one new window and a receipt within the shared setup budget. The rebuilt CLI passed the released-gig and older-gig launch checks on isolated tmux servers. In the slow older-gig case, three 3.7-second lookups exhausted the lookup budget and the default launcher still opened the marked operator window, printed its receipt and delivered kickoff.
- The third rework passed lint, the full backend suite and the production build. The subprocess regression verified that creation starts with its reserve while an abandoned gig lookup still holds inherited pipes, and records exactly one new window. On isolated tmux servers, released gig and a responsive older-gig stub launched `orchestrator` and `session`, respectively. With a stale preset, a slow older-gig stub and a 4.5-second window creation, the previous binary was killed during creation. The rebuilt CLI opened the marked window with the default launcher, printed a successful receipt and delivered kickoff.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|---|---|---|---|
| 1 | Confident | Place the role note below the README command table and beside preset inheritance in the workflow docs | Those sections already document the operator command and how it chooses a preset | S:65 R:95 A:75 D:70 |
| 2 | Confident | Use a stub provider for the released-gig pane check | The acceptance target is the actual tmux pane command, and a stub observes the provider exec without starting a live agent session | S:70 R:90 A:75 D:65 |

2 assumptions (0 certain, 2 confident, 0 tentative).
