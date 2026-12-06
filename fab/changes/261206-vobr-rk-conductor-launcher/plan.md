# Plan: `rk conductor` launcher (Conductor plan, step M3)

**Change**: 261206-vobr-rk-conductor-launcher
**Intake**: `intake.md`

## Requirements

Paths are relative to the repository root. "Home server" means the tmux server the Conductor lives on; its production value is `daemon.ServerSocket` (`"rk-daemon"`).

### Roles: the `conductor` window role

#### R1: `conductor` is a typed, stored-only role outside the radio
`internal/validate` MUST define `RoleConductor Role = "conductor"`. `ParseRole("conductor")` MUST fail with the unchanged message `Role must be one of: operator (or empty to clear)`. `ParseStoredRole("conductor")` MUST return `RoleConductor`. The role radio clear (`tmux.roleCarriersToClear`) MUST leave a `conductor` carrier untouched. The two launcher-owned roles (`operator-run`, `conductor`) MUST be recognised through one shared rule (a helper on `validate.Role` or one slice), not two separate string comparisons. No raw `validate.Role("conductor")` conversion may appear outside `internal/validate`.

- **GIVEN** a window on a server carries `@rk_win_role=conductor`
- **WHEN** another window on that server is given the `operator` role through `ClearWindowRoleExcept`
- **THEN** the `conductor` window keeps its role
- **AND** `ParseRole("conductor")` returns an error while `ParseStoredRole("conductor")` returns `RoleConductor`

### Sessions: the `_rk-conductor` session

#### R2: Session name and derived session role
`internal/tmux` MUST define `ConductorSessionName = "_rk-conductor"` and `SessionRoleConductor = "conductor"`, and `SessionRole("_rk-conductor")` MUST return `SessionRoleConductor`. Other `_rk-*` names keep their current classification.

- **GIVEN** a session named `_rk-conductor`
- **WHEN** `rk mux sessions --all` lists the server
- **THEN** its row carries role `conductor`

#### R3: The session is hidden while it holds only Conductor windows
`ProjectSession.Hidden` MUST be true for `_rk-conductor` when the session holds at least one window and every window carries role `conductor`, and false otherwise. The existing rule for `_rk-operator` MUST be unchanged. The session and its windows stay in the sessions payload.

- **GIVEN** `_rk-conductor` holds one window with role `conductor`
- **WHEN** the sessions projection is built
- **THEN** the session has `hidden: true`
- **AND** with a second window carrying no role, `hidden` is false

### tmux helpers

#### R4: Find the Conductor window by role
A helper in `internal/tmux/conductor.go` MUST take a server name and return the first window (tmux order) whose `@rk_win_role` is `conductor`, with that window's lowest-index pane, or report that none exists. It MUST NOT match on window name. The line parse MUST be a pure function.

- **GIVEN** a server with a window named `conductor` that carries no role and another window carrying role `conductor` with panes at index 1 and 0
- **WHEN** the find helper runs
- **THEN** it returns the role-carrying window and its index-0 pane

#### R5: Launch a window that is born role-stamped
A helper in `internal/tmux/conductor.go` MUST take a server name, a working directory and a shell string, ensure the `_rk-conductor` session exists, and create a detached window named `conductor` in it whose `@rk_win_role` is set to `conductor` in the **same tmux invocation** as the creation (the `LaunchOperatorRunWindow` / `buildRunWindowArgs` pattern). It MUST remove the placeholder window tmux created with a new session, MUST kill a half-created window on failure under a fresh bounded context, and MUST return the window id, pane id and session (`WindowBirth`). It MUST NOT set `remain-on-exit`. Every tmux call is an argv-slice exec with a bounded context. The argv builder MUST be a pure function.

- **GIVEN** a tmux server with no `_rk-conductor` session
- **WHEN** the launch helper runs
- **THEN** `_rk-conductor` holds exactly one window, named `conductor`, carrying role `conductor`
- **AND** the placeholder window is gone

### Command: `rk conductor`

#### R6: Daemon gate
`rk conductor` MUST check that the rk daemon is running before any tmux call. If it is not, it MUST exit 1 with a message that names the problem and the start command, and MUST NOT create a tmux server, session or window.

- **GIVEN** no daemon is running
- **WHEN** `rk conductor` runs
- **THEN** it exits 1 and no tmux command has been executed

#### R7: One Conductor per machine, under a lock
The command MUST create `<state home>/conductor` (mode `0700`) if missing, open it, and hold `filelock.Exclusive` on it from before the find until the launch has returned. If the find reports an existing Conductor, the command MUST report it with `created: false`, type nothing into it, and switch no tmux client. The lock wait is bounded by the setup context.

- **GIVEN** two `rk conductor` processes start at the same time and no Conductor exists
- **WHEN** both finish
- **THEN** exactly one launch happened, one receipt says `created: true` and the other `created: false`, and both name the same window

#### R8: Agent resolution, launch and kickoff
On a miss the command MUST resolve the agent as the operator does (`riff.ResolveAgentPreset` aimed at `tmux.ConductorSessionName` on the home server with an empty original `$TMUX`; `riff.ResolveAgentOr` with an empty repo root, `riff.RoleOrchestrator` and fallback `riff.DefaultRole`; the bounded lookup of `resolveOperatorAgent`), launch with `riff.SkillPaneCommand(agent.Launcher, "")` in the Conductor's directory, and then, after releasing the lock and printing the receipt, type the kickoff through `deliverAgentKickoff` with `inject.ReadyOpts{Deadline: operatorServerDeliverDeadline, WaitThroughWalls: true, IsGone: isPaneGoneErr}`. The kickoff text is a named constant:

```
Run `rk skill conductor` and follow its output as your Conductor skill for this session. If the command fails, tell the user and stop.
```

A delivery failure MUST NOT change the exit code. It MUST print to stderr a note with the text to paste, followed by one line `kickoff: undelivered reason=<reason> prompt=%q dir=%q` using `kickoffReason`.

- **GIVEN** the daemon is running and no Conductor exists
- **WHEN** `rk conductor` runs and the kickoff delivery fails with a timeout
- **THEN** the window exists with role `conductor`, the exit code is 0, and stderr carries `kickoff: undelivered reason=timeout`

#### R9: Surface, receipt and exit codes
The command MUST be registered at the root as `conductor`, take no positional arguments, and have exactly one flag of its own, `--json`. With `--json` it MUST print exactly one document on stdout through the shared sink: `{"ok": true, "result": {"server", "window", "pane", "created"}}` with exactly those four result keys. Without `--json` it MUST print one line stating whether the Conductor was started or was already running, with window, pane and server, and a second line with the dashboard URL `resolveOrigin(ctx) + "/" + server + "/" + <window id without "@">`. Exit codes MUST be 0 success, 1 daemon not running, 2 usage error, 3 tmux subprocess failure, using the `riff.ExitCodeError` path of `runOperatorWithExitCode`, including the `--json` error envelope. The `Long` help MUST state what the Conductor is, where it lives, that the command is idempotent, the daemon precondition, the `--json` receipt, and the exit codes.

- **GIVEN** a Conductor already exists as window `@5`, pane `%7`
- **WHEN** `rk conductor --json` runs
- **THEN** stdout is one JSON document whose result is `{"server":"rk-daemon","window":"@5","pane":"%7","created":false}` and the exit code is 0

#### R10: Surfaces that do not change
`rk role` (tokens `operator|clear`), the window-options POST handler, `internal/mcp/policy.go`, `cmd/rk/agent_setup*.go`, `cmd/rk/skill.go` and `internal/cron` MUST NOT change in behavior. No `/conductor` pointer skill and no MCP tool are added.

- **GIVEN** this change is applied
- **WHEN** `POST /api/windows/{id}/options` sets `@rk_win_role` to `conductor`
- **THEN** it is rejected with the existing role error

### Docs, tests and evidence

#### R11: User-facing docs name the new verb and session
`README.md` MUST gain a command-table row for `rk conductor` and a note that the Conductor uses gig's `orchestrator` role. The `rk mux sessions` long help and `docs/site/skill/mux.md` MUST list the `conductor` session role (`_rk-conductor`), and the embedded copy `app/backend/cmd/rk/skill/mux.md` MUST be re-synced with `scripts/sync-skill.sh`. `docs/specs/ui-state.md` (reserved session names) and `docs/specs/cli-layering.md` (root verbs) MUST name the new session and verb where they tabulate such things. Changes to help output, `README.md` and `docs/site/` MUST be checked against `shll standards` (`help-dump`, `readme-extraction`, `skill`).

- **GIVEN** the change is applied
- **WHEN** `rk skill mux` is printed
- **THEN** its session-role list includes `conductor` (`_rk-conductor`) and the embed drift test passes

#### R12: The hidden session is verified in the dashboard
One Playwright e2e spec under `app/frontend/tests/e2e/` MUST prove that a `_rk-conductor` session whose only window carries role `conductor` is absent from the sidebar's session list while an ordinary session on the same server is present. It MUST carry the file header and per-test `Proves:` / `Steps:` intent comments the constitution requires.

- **GIVEN** the e2e rig's tmux server holds `_rk-conductor` with one `conductor`-role window
- **WHEN** the dashboard's sidebar renders that server
- **THEN** no session row named `_rk-conductor` is shown

#### R13: CLI evidence and isolation
`app/backend/tests/demo/conductor.demo` MUST exist as a command list for `just demo conductor --before`. No test or demo may address the live `rk-daemon` socket: any real-tmux use of that server name runs under a private `TMUX_TMPDIR`, and unit tests substitute the home-server seam.

- **GIVEN** the demo file
- **WHEN** `just demo conductor` runs
- **THEN** a transcript is written to `.demo/conductor-cli.md` showing the daemon-down refusal, a created receipt, an already-running receipt, and the `conductor` session role

### Non-Goals

- The `rk skill conductor` topic, the core bundle's topic index and MCP's `skillTopicIDs` (plan step M6)
- Boards and any dashboard affordance for the Conductor (M7)
- A guard on `rk role clear` or the window-options API against clearing or replacing the `conductor` role
- Recovery after `rk daemon restart --full` or a reboot
- Teaching the readiness classifier about Claude Code's trust dialog

### Design Decisions

#### Conductor working directory in the state home
**Decision**: The Conductor's working directory is `<state home>/conductor`, which also serves as the lock inode.
**Why**: Claude Code shows a trust dialog on every start in the user's home folder; trust for any other directory persists.
**Rejected**: The user's home (the plan's first proposal) — every respawn would stop at the dialog.
*Introduced by*: 261206-vobr-rk-conductor-launcher

#### Window born role-stamped
**Decision**: The Conductor window is created and given its role in one tmux invocation.
**Why**: A launcher killed between create and stamp would otherwise leave an agent that no later `rk conductor` can find.
**Rejected**: The operator's create-then-stamp sequence — it relies on the radio write path, which the Conductor does not use.
*Introduced by*: 261206-vobr-rk-conductor-launcher

#### No `/conductor` pointer and no MCP tool
**Decision**: `rk agent setup` installs no `/conductor` pointer, and the launcher has no MCP row.
**Why**: The role is launcher-owned, so a slash command typed in any tab would load the instructions into a non-Conductor. Nothing in this plan calls the launcher over MCP, and adding a tool later is additive.
**Rejected**: Shipping both now for symmetry with the operator — removing a placed skill file or a published tool later is breaking.
*Introduced by*: 261206-vobr-rk-conductor-launcher

## Tasks

### Phase 1: Setup

- [x] T001 Add `RoleConductor` and the shared launcher-owned rule to `app/backend/internal/validate/validate.go` (stored-only: `ParseStoredRole` accepts, `ParseRole` rejects with the unchanged message); extend `app/backend/internal/validate/validate_test.go` <!-- R1 -->
- [x] T002 In `app/backend/internal/tmux/tmux.go` add `ConductorSessionName`, make `roleCarriersToClear` skip launcher-owned roles through the shared rule, and update the `RoleOption` comment; in `app/backend/internal/tmux/session_facts.go` add `SessionRoleConductor` and the `SessionRole` case; extend the matching `_test.go` files <!-- R1 R2 -->

### Phase 2: Core Implementation

- [x] T003 [P] Generalise the hidden rule in `app/backend/internal/sessions/sessions.go` (function and the `Hidden` field comment) to cover `_rk-conductor`; extend the truth-table test in `app/backend/internal/sessions/` <!-- R3 -->
- [x] T004 [P] Create `app/backend/internal/tmux/conductor.go` with the find helper and its pure parser, plus unit tests in `app/backend/internal/tmux/conductor_test.go` <!-- R4 -->
- [x] T005 Add the launch helper and its pure argv builder to `app/backend/internal/tmux/conductor.go`; unit-test the builder and add one real-tmux test on a test socket (the repo's `rk-test-…` socket naming) asserting one role-stamped window and no placeholder <!-- R5 -->
- [x] T006 Create `app/backend/cmd/rk/conductor.go`: seams, daemon gate, directory and lock, find, agent resolution, launch, receipt (JSON and human with dashboard URL), kickoff with the undelivered line, exit-code handling, `Long` help; register `conductorCmd` beside `operatorCmd` in `app/backend/cmd/rk/root.go` <!-- R6 R7 R8 R9 -->
- [x] T007 Create `app/backend/cmd/rk/conductor_test.go`: daemon down exits 1 with no tmux call; hit prints `created:false` and delivers nothing; create prints the receipt and delivers once with the exact kickoff text and server-mode options; delivery miss exits 0 with the `kickoff: undelivered` line; `--json` result has exactly four keys; tmux failure maps to exit 3; two concurrent runs on a real lock directory launch once <!-- R6 R7 R8 R9 -->

### Phase 3: Integration & Edge Cases

- [x] T008 Add a test that the unchanged surfaces still reject the role: `rk role conductor` is an unknown action and `parseClosedSetOp` rejects `conductor` (`app/backend/cmd/rk/role_test.go`, `app/backend/api/windows_test.go` or the nearest existing test files) <!-- R10 -->
- [x] T009 Update the `rk mux sessions` long help in `app/backend/cmd/rk/mux_sessions.go` and the session-role list in `docs/site/skill/mux.md`; run `scripts/sync-skill.sh` so `app/backend/cmd/rk/skill/mux.md` matches <!-- R11 -->
- [x] T010 [P] Update `README.md` (command-table row, `orchestrator` note), `docs/specs/ui-state.md` (reserved session names) and `docs/specs/cli-layering.md` (root verbs); check against `shll standards help-dump`, `readme-extraction` and `skill`; fix any command-surface or help-dump test the new verb trips <!-- R11 -->
- [x] T011 [P] Add `app/frontend/tests/e2e/conductor-session-hidden.spec.ts` (model: `operator-session-promotion.spec.ts` and the `_tmux.ts` helpers) with the required intent comments; run it with `just test-e2e "conductor-session-hidden"` after `just setup` <!-- R12 -->
- [x] T012 [P] Add `app/backend/tests/demo/conductor.demo` (daemon-down refusal; start a daemon inside the rig; `rk conductor --json` twice; `rk mux sessions --all -L rk-daemon`; `rk tab show` on the window; `rk cron add … --in 1h --role conductor -L rk-daemon` and `rk cron list -L rk-daemon`; stop the daemon) and run `just demo conductor` to confirm it produces a transcript <!-- R13 -->

### Phase 4: Polish

- [x] T013 Run the verification gates and fix what they find: `just lint`; `GOFLAGS=-p=2 just test-backend` in the background with no source edits while it runs; `just test-demo`; from `app/frontend`, the type check through the repo's `just` recipes <!-- R1 R5 R9 -->

## Execution Order

- T001 blocks T002; T002 blocks T003, T004 and T005
- T004 and T005 edit the same new file: do T004 first
- T006 needs T004 and T005; T007 needs T006
- T012 needs T006 (the demo runs the built binary)
- T013 runs last

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `validate.RoleConductor` exists; `ParseStoredRole("conductor")` returns it and `ParseRole("conductor")` fails with the unchanged message
- [ ] A-002 R1: The launcher-owned roles are recognised through one shared rule used by both `ParseStoredRole` and the radio clear
- [ ] A-003 R2: `tmux.ConductorSessionName` is `_rk-conductor` and `SessionRole` returns `conductor` for it
- [ ] A-004 R3: The hidden rule returns true for an all-`conductor` `_rk-conductor` session and the `Hidden` field comment describes both sessions
- [ ] A-005 R4: The find helper exists in `internal/tmux/conductor.go`, takes the server as a parameter, and returns window id and lowest-index pane
- [ ] A-006 R5: The launch helper creates the window and stamps the role in one tmux invocation and returns a `WindowBirth`
- [ ] A-007 R6: `rk conductor` checks the daemon before any tmux call
- [ ] A-008 R7: The command creates `<state home>/conductor` with mode `0700` and holds `filelock.Exclusive` on it from find through launch
- [ ] A-009 R8: Agent resolution uses the orchestrator role with the session fallback and the preset ladder aimed at `tmux.ConductorSessionName`
- [ ] A-010 R8: The kickoff text is the named constant given in R8 and is typed after boot, never passed as a positional prompt
- [ ] A-011 R9: `conductor` is a root command with `--json` as its only own flag and a `Long` help covering the items R9 lists
- [ ] A-012 R11: `README.md`, the `rk mux sessions` help, `docs/site/skill/mux.md` and its embedded copy, `docs/specs/ui-state.md` and `docs/specs/cli-layering.md` name the new verb or session
- [ ] A-013 R12: `app/frontend/tests/e2e/conductor-session-hidden.spec.ts` exists with the required file header and `Proves:` / `Steps:` comments
- [ ] A-014 R13: `app/backend/tests/demo/conductor.demo` exists and `just demo conductor` produces a transcript

### Behavioral Correctness

- [ ] A-015 R1: `roleCarriersToClear` no longer returns a `conductor` carrier, and still returns an `operator` carrier and skips `operator-run`
- [ ] A-016 R3: The `_rk-operator` hidden truth table is unchanged

### Scenario Coverage

- [ ] A-017 R5: A real-tmux test shows `_rk-conductor` holding exactly one role-stamped window with the placeholder gone
- [ ] A-018 R7: A test with two concurrent runs shows exactly one launch and matching window ids in both receipts
- [ ] A-019 R8: A test shows a failed kickoff delivery leaves exit code 0 and prints `kickoff: undelivered reason=`
- [ ] A-020 R9: A test shows the `--json` result has exactly the keys `server`, `window`, `pane`, `created`
- [ ] A-021 R12: The e2e spec passes under `just test-e2e`

### Edge Cases & Error Handling

- [ ] A-022 R4: A window merely named `conductor` with no role is not matched
- [ ] A-023 R5: A failed creation kills any half-created window and returns an error
- [ ] A-024 R6: With the daemon down the command exits 1 and the test's tmux seams record no call
- [ ] A-025 R7: A hit types nothing into the existing Conductor
- [ ] A-026 R9: A tmux failure exits 3, and under `--json` writes the error envelope
- [ ] A-027 R3: An empty or mixed `_rk-conductor` session is not hidden

### Code Quality

- [ ] A-028 Pattern consistency: New code follows the naming, seam and error patterns of `cmd/rk/operator.go` and `internal/tmux/operator_run.go`
- [ ] A-029 No unnecessary duplication: `resolveOperatorAgent`, `deliverAgentKickoff`, `kickoffReason`, `isPaneGoneErr`, `ensureSessionCapturingPlaceholder`, `buildCreateWindowWithCommandArgs`, `appendOptionOps` and `parseWindowBirth` are reused, not copied
- [ ] A-030 Subprocess discipline: every tmux call is an argv-slice `exec.CommandContext` with a timeout, through `internal/tmux`; no inline tmux command construction in `cmd/rk`
- [ ] A-031 Closed sets: the role enters only through the typed constant or `Parse*`; no raw conversion outside `internal/validate`; any new `switch` over a typed enum passes `just lint`
- [ ] A-032 No magic strings: the session name, window name, kickoff text and directory leaf are named constants
- [ ] A-033 Functions stay focused: no new function over 50 lines without a clear reason
- [ ] A-034 Comments state constraints, not narration, and cite no change ids or PR numbers
- [ ] A-035 Tests cover the added behavior and ride `just` recipes

### Security

- [ ] A-036 R8: The only shell string is riff's launcher composition; no user-provided value enters it (the command has no `--workers` or `--dir`)
- [ ] A-037 R10: `ParseRole` and the window-options handler still reject `conductor`; `rk role` still accepts only `operator|clear`
- [ ] A-038 R13: No test or demo addresses the live `rk-daemon` socket

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Local backend runs on this machine are load-flaky in `rk/api` websocket tests and `TestMCPEndToEnd`; a failure in a package this change does not touch is reported as it is, not fixed
- A fresh worktree has no `app/frontend/node_modules`; `just setup` comes before any e2e run
- In the demo rig `claude` is a stub that exits, so the kickoff reports `undelivered` after the 60 s readiness wait; that is expected

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | On a hit the receipt's pane is the window's lowest-index pane | The intake states it; the launcher creates one pane, and a user split does not change which pane the launcher made | S:70 R:85 A:75 D:70 |
| 2 | Confident | The daemon probe is `daemon.IsRunning()` behind a seam, and the message names `rk daemon start` | The exported probe the sibling gates sit on; `rk daemon start` is the verb `rk doctor` advertises | S:55 R:90 A:80 D:70 |
| 3 | Confident | The home server reaches the command through a package-level seam variable defaulting to `daemon.ServerSocket` | Lets unit tests and the real-tmux test avoid the live socket; matches the operator's seam style | S:65 R:90 A:85 D:75 |
| 4 | Confident | The demo proves role addressability with a one-shot `--in 1h` cron entry that never fires during the run | Shows `--role conductor` is accepted and listed without waiting on a tick | S:50 R:90 A:70 D:60 |
| 5 | Tentative | The demo starts a daemon inside the CLI rig with `rk daemon start` and stops it at the end | M2 ran a scratch daemon under the same isolation; if the rig's sentinel port refuses, the demo shows the refusal and the created/hit receipts are covered by unit tests | S:40 R:85 A:50 D:45 |

5 assumptions (0 certain, 4 confident, 1 tentative).
