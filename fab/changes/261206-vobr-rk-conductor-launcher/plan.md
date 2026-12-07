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
A helper in `internal/tmux/conductor.go` MUST take a server name, a working directory and a shell string and create a detached window named `conductor` in the `_rk-conductor` session whose `@rk_win_role` is set to `conductor` in the **same tmux invocation** as the creation (the `buildRunWindowArgs` pattern). It MUST NOT leave a placeholder window, on success, failure or retry: when the session does not exist, the session is created with the Conductor window as its first window (one `new-session` invocation carrying the command and the role stamp), so no placeholder ever exists; when the session exists, the window is added to it. It MUST NOT be able to start a tmux server: every tmux call it makes runs with tmux's `-N` flag (never start the server), so a missing server is an error. After the creation invocation it MUST verify with one read, by the window id in the birth receipt and on the same tmux server instance that issued the receipt (the server's pid, captured with the receipt), that the receipt's window is still a member of `_rk-conductor` and carries the role. Membership is checked against `_rk-conductor` itself (a session-qualified read), so a window that tmux also shows in another session, as in a session group or a linked window, still verifies; a launch that fails this check (for example because a user's tmux hook moved or re-stamped windows mid-creation, or the server was replaced) is a failed launch. Every destructive cleanup command MUST be bound to that same server instance in the invocation that executes it (for example `if-shell -F` on the server pid), so a replacement server that reuses a window id is never touched. The helper's guarantees are evaluated at this verification read: what hooks or other clients do to the window after it is outside the helper's contract. One case is deferred and not required by this change: when the tmux server on the socket is replaced between the pre-launch listing and the creation and the client also times out before receiving a receipt, a role-carrying window can remain on the replacement server (see `## Deferred Findings`). On any failure it MUST leave no window carrying the `conductor` role, under a fresh bounded context, and it MUST destroy only a window whose ownership this invocation can establish: the receipt's window id, or a role-carrying window that was absent from its own pre-launch listing. A window that existed before the launch is never killed; if such a window ended up carrying the role, the role is unset. When the session exists, the new window takes any free index (the lowest unused one), so an occupied maximum index is not an error. It MUST return the window id, pane id and session (`WindowBirth`). It MUST NOT set `remain-on-exit`. Every tmux call is an argv-slice exec with a bounded context. The argv builders MUST be pure functions.

- **GIVEN** a tmux server with no `_rk-conductor` session
- **WHEN** the launch helper runs
- **THEN** `_rk-conductor` holds exactly one window, named `conductor`, carrying role `conductor`
- **AND** no placeholder window exists at any point
- **AND** with no tmux server on that socket, the helper returns an error and no server is started
- **AND** when the creation times out before printing a receipt in a session that already held an unrelated window, that window survives

### Command: `rk conductor`

#### R6: Daemon gate
`rk conductor` MUST check that the rk daemon is running before any other tmux call. If it is not, it MUST exit 1 with a message that names the problem and the start command, and MUST NOT create a tmux server, session or window. This holds for a daemon that stops between the check and the launch: the launch cannot start a server (R5), so the command then fails with exit 3 instead of creating one. The check MUST distinguish "the daemon session is absent" (exit 1) from "the tmux probe itself failed" (exit 3, with the tmux error): an error-preserving probe, not a bare boolean. Only tmux's own missing-server and missing-session diagnostics count as absence; a client that could not start (for example an exec failure whose text also says "No such file or directory") is a probe failure.

- **GIVEN** no daemon is running
- **WHEN** `rk conductor` runs
- **THEN** it exits 1 and no tmux command other than the probe has been executed
- **AND** when the probe's tmux call fails for another reason, the exit code is 3

#### R7: One Conductor per machine, under a lock
The command MUST create `<state home>/conductor` (mode `0700`) if missing as the working directory. It MUST hold `filelock.Exclusive` from before the find until the launch has returned, on a resource shared by every caller of the same home tmux server whatever their environment: the directory that holds that server's socket (not a path under the caller's state home, which differs between callers with different `XDG_STATE_HOME`). If the find reports an existing Conductor, the command MUST report it with `created: false`, type nothing into it, and switch no tmux client. The lock wait is bounded by the setup context.

- **GIVEN** two `rk conductor` processes start at the same time and no Conductor exists
- **WHEN** both finish
- **THEN** exactly one launch happened, one receipt says `created: true` and the other `created: false`, and both name the same window
- **AND** the same holds when the two processes have different `XDG_STATE_HOME` values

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
- **WHEN** `just demo conductor` runs with the real tmux resolved first on `PATH` (on a machine where rk's tmux guard shim comes first, `scripts/demo.sh` picks the shim and the rig has no real tmux: a known rig limitation outside this change; prefix `PATH` with the real tmux's directory and check the transcript for `tmux guard`)
- **THEN** a transcript is written to `.demo/conductor-cli.md` showing the daemon-down refusal, a created receipt, an already-running receipt, and the `conductor` session role

### Non-Goals

- The `rk skill conductor` topic, the core bundle's topic index and MCP's `skillTopicIDs` (plan step M6)
- Boards and any dashboard affordance for the Conductor (M7)
- A guard on `rk role clear` or the window-options API against clearing or replacing the `conductor` role
- Recovery after `rk daemon restart --full` or a reboot
- Teaching the readiness classifier about Claude Code's trust dialog

### Design Decisions

#### Conductor working directory in the state home
**Decision**: The Conductor's working directory is `<state home>/conductor`.
**Why**: Claude Code shows a trust dialog on every start in the user's home folder; trust for any other directory persists.
**Rejected**: The user's home (the plan's first proposal) — every respawn would stop at the dialog.
*Introduced by*: 261206-vobr-rk-conductor-launcher

#### Window born role-stamped, session born with it
**Decision**: The Conductor window is created and given its role in one tmux invocation. A missing `_rk-conductor` session is created with that window as its first window, and every launch call passes tmux `-N`.
**Why**: A launcher killed between create and stamp would otherwise leave an agent that no later `rk conductor` can find. Creating the session with the window means no placeholder can be stranded by a timeout. `-N` means a daemon that stops mid-launch cannot be replaced by a server holding only the Conductor.
**Rejected**: The operator's create-then-stamp sequence — it relies on the radio write path, which the Conductor does not use. The run window's ensure-session-then-kill-placeholder pattern — an interrupted launch leaves a stray shell window that makes the session visible.
*Introduced by*: 261206-vobr-rk-conductor-launcher

#### Singleton lock on the tmux socket directory
**Decision**: The find-or-create section is serialised by `flock` on the directory holding the home server's socket.
**Why**: Every caller of one tmux server shares that directory. A lock under the state home is private to callers with the same `XDG_STATE_HOME`, and an autostarted daemon's environment can differ from a user's shell.
**Rejected**: Locking `<state home>/conductor` (the intake's first design) — two callers with different state homes both launched.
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
- [x] T005 Add the launch helper and its pure argv builders to `app/backend/internal/tmux/conductor.go` per R5 (session created with the Conductor window as its first window when absent, else `new-window`; role stamped in the same invocation; tmux `-N` on every call; failure cleanup by an identity that survives rename, leaving no role-stamped window); unit-test the builders and the failure cleanup, and add real-tmux tests on a test socket asserting one role-stamped window, no placeholder, and an error with no server started when the socket has no server <!-- R5 --> <!-- rework: manual: verification must accept a window that is a member of _rk-conductor even when a session group or link also shows it in another session -->
- [x] T006 Create `app/backend/cmd/rk/conductor.go`: seams, daemon gate, directory and lock, find, agent resolution, launch, receipt (JSON and human with dashboard URL), kickoff with the undelivered line, exit-code handling, `Long` help; register `conductorCmd` beside `operatorCmd` in `app/backend/cmd/rk/root.go` <!-- R6 R7 R8 R9 --> <!-- rework: cycle 2: the daemon probe counts only tmux missing-server/missing-session diagnostics as absence -->
- [x] T007 Create `app/backend/cmd/rk/conductor_test.go`: daemon down exits 1 with no tmux call; hit prints `created:false` and delivers nothing; create prints the receipt and delivers once with the exact kickoff text and server-mode options; delivery miss exits 0 with the `kickoff: undelivered` line; `--json` result has exactly four keys; tmux failure maps to exit 3; two concurrent runs on a real lock directory launch once <!-- R6 R7 R8 R9 --> <!-- rework: cycle 2: tests for the probe classification and the launch failure paths as seen from the command -->

### Phase 3: Integration & Edge Cases

- [x] T008 Add a test that the unchanged surfaces still reject the role: `rk role conductor` is an unknown action and `parseClosedSetOp` rejects `conductor` (`app/backend/cmd/rk/role_test.go`, `app/backend/api/windows_test.go` or the nearest existing test files) <!-- R10 -->
- [x] T009 Update the `rk mux sessions` long help in `app/backend/cmd/rk/mux_sessions.go` and the session-role list in `docs/site/skill/mux.md`; run `scripts/sync-skill.sh` so `app/backend/cmd/rk/skill/mux.md` matches <!-- R11 -->
- [x] T010 [P] Update `README.md` (command-table row, `orchestrator` note), `docs/specs/ui-state.md` (reserved session names) and `docs/specs/cli-layering.md` (root verbs); check against `shll standards help-dump`, `readme-extraction` and `skill`; fix any command-surface or help-dump test the new verb trips <!-- R11 -->
- [x] T011 [P] Add `app/frontend/tests/e2e/conductor-session-hidden.spec.ts` (model: `operator-session-promotion.spec.ts` and the `_tmux.ts` helpers) with the required intent comments; run it with `just test-e2e "conductor-session-hidden"` after `just setup` <!-- R12 --> <!-- rework: also assert the sessions payload still contains the seeded window in a session marked hidden; update the hidden/role comments in app/frontend/src/types.ts -->
- [x] T012 [P] Add `app/backend/tests/demo/conductor.demo` (daemon-down refusal; start a daemon inside the rig; `rk conductor --json` twice; `rk mux sessions --all -L rk-daemon`; `rk tab show` on the window; `rk cron add … --in 1h --role conductor -L rk-daemon` and `rk cron list -L rk-daemon`; stop the daemon) and run `just demo conductor` to confirm it produces a transcript <!-- R13 -->

### Phase 4: Polish

- [x] T013 Run the verification gates and fix what they find: `just lint`; `GOFLAGS=-p=2 just test-backend` in the background with no source edits while it runs; `just test-demo`; from `app/frontend`, the type check through the repo's `just` recipes <!-- R1 R5 R9 --> <!-- rework: cycle 3: re-run the gates for the touched packages -->

## Execution Order

- T001 blocks T002; T002 blocks T003, T004 and T005
- T004 and T005 edit the same new file: do T004 first
- T006 needs T004 and T005; T007 needs T006
- T012 needs T006 (the demo runs the built binary)
- T013 runs last

## Acceptance

### Functional Completeness

- [x] A-001 R1: `validate.RoleConductor` exists; `ParseStoredRole("conductor")` returns it and `ParseRole("conductor")` fails with the unchanged message — `TestParseStoredRole` checks the exact public error and the stored value.
- [x] A-002 R1: The launcher-owned roles are recognised through one shared rule used by both `ParseStoredRole` and the radio clear — `ParseStoredRole` and `roleCarriersToClear` both use `IsLauncherOwned`.
- [x] A-003 R2: `tmux.ConductorSessionName` is `_rk-conductor` and `SessionRole` returns `conductor` for it — `TestSessionRole` covers `_rk-conductor`.
- [x] A-004 R3: The hidden rule returns true for an all-`conductor` `_rk-conductor` session and the `Hidden` field comment describes both sessions — `TestAgentSessionHidden` covers one and multiple Conductor windows.
- [x] A-005 R4: The find helper exists in `internal/tmux/conductor.go`, takes the server as a parameter, and returns window id and lowest-index pane — `TestParseConductorPanes` covers window order and numeric pane indices.
- [x] A-006 R5: The launch helper creates the window and stamps the role in one tmux invocation, passes tmux `-N` on every call, and returns a `WindowBirth` — The launcher creates and stamps the window in one batch and passes `-N` on every call. The session-group test returned a birth receipt for `_rk-conductor` and found its stamped window ID in both group members. An explicit link also verified until the window was unlinked from `_rk-conductor`.
- [x] A-007 R6: `rk conductor` checks the daemon before any tmux call — `ProbeRunningSession` runs first. `TestConductorDaemonStopsDuringLaunch` covers a subsequent stop of either the daemon session or the whole server.
- [x] A-008 R7: The command creates `<state home>/conductor` with mode `0700` and holds `filelock.Exclusive` on the home server's socket directory from find through launch — `TestConductorCreate` checks mode `0700` and lock release before kickoff. `TestConductorDistinctStateHomes` confirms that both processes use the same socket-directory lock.
- [x] A-009 R8: Agent resolution uses the orchestrator role with the session fallback and the preset ladder aimed at `tmux.ConductorSessionName` — `TestConductorCreate` checks the server, session, empty repo root and both gig roles.
- [x] A-010 R8: The kickoff text is the named constant given in R8 and is typed after boot, never passed as a positional prompt — The create test checks the exact prompt, shell command and delivery order.
- [x] A-011 R9: `conductor` is a root command with `--json` as its only own flag and a `Long` help covering the items R9 lists — Root registration, `cobra.NoArgs`, the single local flag and the help text match R9.
- [x] A-012 R11: `README.md`, the `rk mux sessions` help, `docs/site/skill/mux.md` and its embedded copy, `docs/specs/ui-state.md` and `docs/specs/cli-layering.md` name the new verb or session — Checked the command and role lists, `TestSkillTopicsMatchCanonical` and the help-dump test.
- [x] A-013 R12: `app/frontend/tests/e2e/conductor-session-hidden.spec.ts` exists with the required file header and `Proves:` / `Steps:` comments — The header and intent blocks describe the seeded sessions, both viewports and the desktop payload assertion.
- [x] A-014 R13: `app/backend/tests/demo/conductor.demo` exists and `just demo conductor` produces a transcript — With the real tmux first on `PATH` as revised R13 specifies, the demo recorded exit 1 with the daemon down, then `created: true` and `created: false` for `@3/%3` and the `conductor` session role.

### Behavioral Correctness

- [x] A-015 R1: `roleCarriersToClear` no longer returns a `conductor` carrier, and still returns an `operator` carrier and skips `operator-run` — `TestRoleCarriersToClear` covers all three roles and an unknown value.
- [x] A-016 R3: The `_rk-operator` hidden truth table is unchanged — The existing operator cases pass in `TestAgentSessionHidden`.

### Scenario Coverage

- [x] A-017 R5: Real-tmux tests show `_rk-conductor` holding exactly one role-stamped window with no placeholder, and an error with no server started when the socket has no server — `TestLaunchConductorWindow`, `TestLaunchConductorWindowMissingServer` and the interrupted-launch retry test all passed on private sockets. The fresh-session branch creates the final window directly.
- [x] A-018 R7: Tests with two concurrent runs, with the same and with different `XDG_STATE_HOME`, show exactly one launch and matching window ids in both receipts — `TestConductorConcurrent` and `TestConductorDistinctStateHomes` passed. Two real processes using separate state homes returned the same window and pane with exactly one creation.
- [x] A-019 R8: A test shows a failed kickoff delivery leaves exit code 0 and prints `kickoff: undelivered reason=` — The timeout case of `TestConductorCreate` checks stderr and success.
- [x] A-020 R9: A test shows the `--json` result has exactly the keys `server`, `window`, `pane`, `created` — `TestConductorHit` and `TestConductorCreate` decode one document and check all four result keys.
- [x] A-021 R12: The e2e spec passes under `just test-e2e` — Both desktop and mobile cases passed. The desktop case also found the seeded window ID with role `conductor` in a session marked `hidden: true` in the API response.

### Edge Cases & Error Handling

- [x] A-022 R4: A window merely named `conductor` with no role is not matched — `TestLaunchConductorWindow` confirms a same-named unmarked tab is a miss.
- [x] A-023 R5: A failed creation returns an error, leaves no window carrying the role (except in the deferred server-replaced-before-receipt case R5 names), kills only a window this invocation created, and never kills a window that existed before the launch — The timeout test preserved the unmarked notes window in both group members. Rollback removed the moved receipt window, cleared a misdirected stamp, and preserved the windows and roles on a server that replaced the original after receipt delivery. The pre-receipt replacement and timeout case is recorded under Deferred Findings.
- [x] A-024 R6: With the daemon session absent the command exits 1 and the test's find and launch seams record no call; a daemon that stops before the launch yields exit 3 and no new server — `TestConductorDaemonDown` and both real-tmux cases of `TestConductorDaemonStopsDuringLaunch` passed. Losing either the session or socket during lookup produced exit 3 and no new window.
- [x] A-025 R7: A hit types nothing into the existing Conductor — `TestConductorHit` rejects unexpected launch and delivery calls.
- [x] A-026 R9: A tmux failure exits 3, and under `--json` writes the error envelope — `TestConductorDaemonProbeFailure` verified exit 3 and the JSON error envelope for both the protocol mismatch and the missing delegate. The daemon diagnostic tests passed.
- [x] A-027 R3: An empty or mixed `_rk-conductor` session is not hidden — `TestAgentSessionHidden` covers empty and mixed sessions.

### Code Quality

- [x] A-028 Pattern consistency: New code follows the naming, seam and error patterns of `cmd/rk/operator.go` and `internal/tmux/operator_run.go` — The operator exit handler, bounded tmux runner, role operation and receipt parser are shared. The new rollback behavior is covered under A-023.
- [x] A-029 No unnecessary duplication: `resolveOperatorAgent`, `deliverAgentKickoff`, `kickoffReason`, `isPaneGoneErr`, `appendOptionOps` and `parseWindowBirth` are reused, not copied (the launch creates the session or window directly, so the placeholder helper and the shared new-window builder do not apply) — The command uses the four shared agent and kickoff helpers. The launcher calls `appendOptionOps` to stamp or clear the role and `parseWindowBirth` to read the receipt.
- [x] A-030 Subprocess discipline: every tmux call is an argv-slice `exec.CommandContext` with a timeout, through `internal/tmux`; no inline tmux command construction in `cmd/rk` — The new probe and create batch use bounded contexts and argv slices. Cleanup has its own timeout, and the launch helper passes `-N` to tmux.
- [x] A-031 Closed sets: the role enters only through the typed constant or `Parse*`; no raw conversion outside `internal/validate`; any new `switch` over a typed enum passes `just lint` — The role enters through `internal/validate`. `just lint` reported zero issues.
- [x] A-032 No magic strings: the session name, window name, kickoff text and directory leaf are named constants — The four literals have named constants at their owning call sites.
- [x] A-033 Functions stay focused: no new function over 50 lines without a clear reason — Production functions stay within the limit. The concurrency test keeps the shared fixture and two receipts together.
- [x] A-034 Comments state constraints, not narration, and cite no change ids or PR numbers — Reviewed the added comments and test intent blocks.
- [x] A-035 Tests cover the added behavior and ride `just` recipes — The full `internal/tmux` suite passed through `just test-backend` on private sockets, including all 13 Conductor tests. They cover grouped-session launch, grouped timeout cleanup, rejection of a moved window, and server replacement after receipt delivery.

### Security

- [x] A-036 R8: The only shell string is riff's launcher composition; no user-provided value enters it (the command has no `--workers` or `--dir`) — The command passes the resolved launcher and an empty prompt to `riff.SkillPaneCommand`. The directory is a separate tmux argument.
- [x] A-037 R10: `ParseRole` and the window-options handler still reject `conductor`; `rk role` still accepts only `operator|clear` — `TestRoleUnknownTokenErrors` and `TestWindowOptionsRoleInvalid` reject `conductor`.
- [x] A-038 R13: No test or demo addresses the live `rk-daemon` socket — The process tests use private tmux directories and test socket names. The CLI demo uses its private `TMUX_TMPDIR`. Review checks ran on isolated sockets and loopback networks.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`
- Local backend runs on this machine are load-flaky in `rk/api` websocket tests and `TestMCPEndToEnd`; a failure in a package this change does not touch is reported as it is, not fixed
- A fresh worktree has no `app/frontend/node_modules`; `just setup` comes before any e2e run
- In the demo rig `claude` is a stub that exits, so the kickoff reports `undelivered` after the 60 s readiness wait; that is expected

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `app/backend/internal/tmux/conductor.go:97` — When the tmux server on the socket is replaced after the pre-launch listing and the launch client times out before receiving a receipt, cleanup is bound to the first server's pid and skips the replacement, which can keep a newly created window carrying the `conductor` role. Suggested fix: guard creation on the pre-launch server pid in the same tmux invocation. Deferred by the user on 2026-12-06 (downgraded from must-fix): the case needs a server swap and a client timeout inside one launch.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | On a hit the receipt's pane is the window's lowest-index pane | The intake states it; the launcher creates one pane, and a user split does not change which pane the launcher made | S:70 R:85 A:75 D:70 |
| 2 | Confident | The daemon probe is `daemon.IsRunning()` behind a seam, and the message names `rk daemon start` | The exported probe the sibling gates sit on; `rk daemon start` is the verb `rk doctor` advertises | S:55 R:90 A:80 D:70 |
| 3 | Confident | The home server reaches the command through a package-level seam variable defaulting to `daemon.ServerSocket` | Lets unit tests and the real-tmux test avoid the live socket; matches the operator's seam style | S:65 R:90 A:85 D:75 |
| 4 | Confident | The demo proves role addressability with a one-shot `--in 1h` cron entry that never fires during the run | Shows `--role conductor` is accepted and listed without waiting on a tick | S:50 R:90 A:70 D:60 |
| 5 | Tentative | The demo starts a daemon inside the CLI rig with `rk daemon start` and stops it at the end | M2 ran a scratch daemon under the same isolation; if the rig's sentinel port refuses, the demo shows the refusal and the created/hit receipts are covered by unit tests | S:40 R:85 A:50 D:45 |

5 assumptions (0 certain, 4 confident, 1 tentative).
