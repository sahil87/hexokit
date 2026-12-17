# Plan: Prompt `tmuxctl` Control-Client Exit, Hung-Server Detection & Safe `doctor` Restart Note

**Change**: 261217-wkqc-tmuxctl-kill-server-exit-and-recovery
**Intake**: `intake.md`

## Requirements

### Non-Goals

- `shll` `_cycle-tmux` teardown reordering (`S1` in the master plan) — separate repository.
- Deflaking `TestListAllWindowsAndPanes_Equivalence` (`H2`) and pinning CI/test lanes to `sahil87/tmux` (`H3`) — separate changes.
- Marking `[6n6g]` done in `fab/backlog.md` — deferred until both `H1` (`hexokit`) and `S1` (`shll`) merge.

### Design Decisions

#### Immediate `%exit` Teardown with Bounded Process Reaping
**Decision**: Promote `%exit [reason]` from `IgnoredEvent` to a typed `ExitEvent{Reason string}` in `parser.go`, immediately break `readLoop`'s scan loop on `ExitEvent`, close the PTY/pipe handle, kill `cmd.Process`, and bound `cmd.Wait()` with a 2-second timeout.
**Why**: Under cross-version or PTY-attached `tmux -CC` teardown, `tmux` can emit `%exit` without the control client closing the PTY promptly, leaving `scanner.Scan()` blocked forever and keeping the dying tmux server pinned open on its socket. Bounding `cmd.Wait()` also satisfies Constitution § Process Execution so a wedged child can never stall `readLoop` or `Client.Close()`.
**Rejected**: Waiting for PTY EOF alone (the exact hang mechanism observed on stock 3.4 server + 3.8a-hk1 client); unbounded `cmd.Wait()` (blocks `Close()` and `Supervisor.Stop()` if a child ignores `SIGKILL` or gets stuck in uninterruptible sleep).
*Introduced by*: 261217-wkqc-tmuxctl-kill-server-exit-and-recovery

#### Hung-Server Detection Gated on Failed Session Recreation
**Decision**: In `internal/snapshot/restore.go`, detect a hung-exiting server only when `len(report.Sessions) == 0` and either a `createSession` error contains `"server exited unexpectedly"` or the socket file exists on disk (`ops.socketExists`) alongside a socket connection failure.
**Why**: A normal stale socket file with no live server is cleanly unlinked and replaced by `tmux new-session`; gating on actual recreation failure eliminates false positives while catching every hung-exiting server failure mode observed in `[6n6g]`.
**Rejected**: Failing pre-emptively whenever a socket file exists on disk after `listSessions` returns empty (would falsely reject normal stale sockets left behind after a crash or SIGKILL).
*Introduced by*: 261217-wkqc-tmuxctl-kill-server-exit-and-recovery

### Control-Mode Teardown (`internal/tmuxctl`)

#### R1: Parse `%exit` as Typed `ExitEvent`
`ParseLine` MUST parse `%exit` and `%exit <reason>` as `ExitEvent{Reason: <reason>}` (with empty `Reason` for bare `%exit`, preserving trailing reason text including spaces), rather than `IgnoredEvent{}`.

- **GIVEN** a control-mode line `"%exit"`
- **WHEN** `ParseLine("%exit")` is called
- **THEN** it returns `ExitEvent{Reason: ""}`

- **GIVEN** a control-mode line `"%exit server exited"`
- **WHEN** `ParseLine("%exit server exited")` is called
- **THEN** it returns `ExitEvent{Reason: "server exited"}`

#### R2: Prompt Control-Client Teardown & Bounded Reaping on `%exit`, EOF, or `Close()`
When `Client.readLoop` receives `ExitEvent`, it MUST immediately exit the `scanner.Scan()` loop without waiting for stream EOF, close `ptmx` (PTY or pipe), terminate `cmd.Process` (`Kill`), and reap it via a bounded `cmd.Wait()` (default 2 s timeout) so a stuck child never blocks `readLoop` or `Client.Close()`. On non-cancelled disconnect, `OnConnectionLost()` MUST be emitted and reconnect probes (`SetExitEmptyOff`, `stampServerOrigin`, feature probes, `probeAndFirstSession`, `resolveBootstrap`) MUST remain context-timed and decline dead sockets with `errServerDead` without resurrecting a killed server.

- **GIVEN** an open `Client` whose underlying stream delivers `"%begin 1 1 0\n%exit server exited\n"` and deliberately never sends EOF
- **WHEN** `readLoop` processes the `%exit` line
- **THEN** `readLoop` breaks immediately, closes `ptmx`, kills and reaps the subprocess, and invokes `sink.OnConnectionLost()` within 1 s

- **GIVEN** a `Client` whose subprocess stalls during `cmd.Wait()` on teardown or `Close()`
- **WHEN** teardown runs
- **THEN** reaping returns once the bounded wait timeout elapses instead of blocking indefinitely

#### R3: Kill-Server-While-Attached Integration Coverage (`-CC` PTY and `-C` Pipe)
Integration tests in `app/backend/internal/tmuxctl/integration_test.go` MUST exercise `tmux -L <sock> kill-server` while `tmuxctl.Client` is attached under both the `-CC` PTY path (forcing stock features via the `probeServerFeaturesFn`/`probeBinaryFeaturesFn` seams) and the `-C` plain-pipe path (when `tmux.ProbeFeatures` advertises `NoPTY`, `NoTarget`, and `OptionNotify`).

- **GIVEN** a live isolated tmux server with an attached `tmuxctl.Client` (either `-CC` PTY or `-C` pipe)
- **WHEN** `tmux -L <sock> kill-server` runs
- **THEN** `OnConnectionLost` fires and the control-client subprocess exits within 1 s
- **AND** the tmux server process exits and its socket is no longer serving (unlinked or reporting dead via `IsServerGone`) within 2 s
- **AND** an immediate `tmux -L <sock> new-session -d -s revived` on the same socket name succeeds with a fresh server PID

### Hung-Server Diagnostics (`internal/snapshot`)

#### R4: Actionable Hung-Server Error on Snapshot Restore
When `restoreWithOptions` observes `len(report.Sessions) == 0` and either any `createSession` failure contains `"server exited unexpectedly"` or `ops.socketExists(server)` is true alongside a socket/connection error (`"error connecting to"`, `"failed to connect"`, `"Connection refused"`, `"no server running"`, `"server exited unexpectedly"`), it MUST return an actionable error stating that tmux server `<server>` appears hung on exit (often held open by an attached control client) and instructing the user to run `xk daemon stop`, wait for the server process/socket to exit, retry `xk mux snapshot restore <server>`, and run `xk daemon start`. Unrelated failures MUST retain `restore: no sessions could be recreated on %q`.

- **GIVEN** a dead server snapshot where `listSessions` returns empty, the socket exists on disk, and `createSession` fails with `"server exited unexpectedly"` (or a connection error)
- **WHEN** `restoreWithOptions` runs
- **THEN** it returns an error identifying the server as hung on exit and naming `xk daemon stop`, `xk mux snapshot restore <server>`, and `xk daemon start`

- **GIVEN** a dead server snapshot where `socketExists` is false and `createSession` fails with an unrelated error
- **WHEN** `restoreWithOptions` runs
- **THEN** it returns `restore: no sessions could be recreated on "<server>"`

### Safe Doctor Guidance (`cmd/xk`)

#### R5: Safe Copyable Restart Sequence in `xk doctor` Drift Notes
`tmuxDriftNotes` in `app/backend/cmd/xk/doctor.go` MUST emit a safe, copyable restart sequence for every running server older than the installed tmux binary:
- For non-daemon user servers (`server != daemon.ServerSocket`): `tmux %s installed but running server %q is %s — to upgrade safely (kills its sessions; pick a quiet moment): xk daemon stop && tmux -L %s kill-server && xk mux snapshot restore %s --resume && xk daemon start`
- For the daemon server (`server == daemon.ServerSocket`): `tmux %s installed but running server %q is %s — restart safely with: xk daemon restart --full`

- **GIVEN** an installed tmux binary newer than a running user server `"home"`
- **WHEN** `tmuxDriftNotes` runs
- **THEN** the emitted note contains the safe copyable sequence `xk daemon stop && tmux -L home kill-server && xk mux snapshot restore home --resume && xk daemon start`

- **GIVEN** an installed tmux binary newer than the running `"rk-daemon"` server
- **WHEN** `tmuxDriftNotes` runs
- **THEN** the emitted note contains `xk daemon restart --full`

## Tasks

### Phase 1: Core Implementation

- [x] T001 Promote `%exit` to `ExitEvent{Reason string}` in `app/backend/internal/tmuxctl/parser.go`, immediately break `readLoop` on `ExitEvent` and add bounded `cmd.Wait()` reaping in `app/backend/internal/tmuxctl/client.go`, audit reconnect dial probe timeouts/dead-server handling, and add unit tests in `app/backend/internal/tmuxctl/parser_test.go` and `app/backend/internal/tmuxctl/client_test.go` <!-- R1, R2 -->
- [x] T002 [P] Add injectable `socketExists` seam and hung-exiting server detection in `app/backend/internal/snapshot/restore.go` and unit tests in `app/backend/internal/snapshot/restore_test.go` <!-- R4 -->
- [x] T003 [P] Update `tmuxDriftNotes` in `app/backend/cmd/xk/doctor.go` with safe restart sequences (user servers vs `rk-daemon`) and update assertions in `app/backend/cmd/xk/doctor_test.go` <!-- R5 -->

### Phase 2: Integration & Verification

- [x] T004 Add kill-server-while-attached integration tests for both `-CC` PTY and `-C` plain-pipe paths in `app/backend/internal/tmuxctl/integration_test.go`, verify `app/backend/tests/demo/doctor-tmux-fork-drift.demo`, and run `just lint`, `just test-backend-race`, and `just test-demo` <!-- R3, R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `ParseLine` returns `ExitEvent{Reason}` for `%exit` and `%exit <reason>` and unit tests verify both forms
- [x] A-002 R2: `Client.readLoop` breaks immediately on `ExitEvent`, closes PTY/pipes, kills `cmd.Process`, and bounds `cmd.Wait()` on disconnect and `Close()`
- [x] A-003 R3: `integration_test.go` tests `kill-server` while attached for both `-CC` PTY and `-C` pipe paths, asserting `< 1s` disconnect/client exit, `< 2s` server PID exit + dead socket, and clean immediate `new-session` with a fresh server PID
- [x] A-004 R4: `restoreWithOptions` detects a hung-exiting server and returns an actionable error naming `xk daemon stop`, `xk mux snapshot restore <server>`, and `xk daemon start`
- [x] A-005 R5: `tmuxDriftNotes` emits the safe copyable restart sequence for user servers and `xk daemon restart --full` for `rk-daemon`

### Behavioral Correctness

- [x] A-006 R2: Reconnect dial probes remain strictly context-timed and never resurrect a dead socket (`errServerDead` via `tmux.IsServerGone`)
- [x] A-007 R4: Non-hung restore failures preserve `restore: no sessions could be recreated on %q` and normal restores over a stale socket still succeed

### Scenario Coverage

- [x] A-008 R2: Unit test proves `%exit` on a non-EOF stream triggers immediate `OnConnectionLost` and teardown, and bounded wait returns when a child process stalls
- [x] A-009 R4: Unit tests cover socket-exists + `"server exited unexpectedly"`, socket-exists + connection error, `"server exited unexpectedly"` alone, and non-hung fallback
- [x] A-010 R5: `doctor_test.go` verifies the updated drift sentences for user servers (including `"default"`) and `"rk-daemon"`, and `just test-demo` passes

### Edge Cases & Error Handling

- [x] A-011 R2: Abrupt EOF/HUP without `%exit` and `Client.Close()` both tear down cleanly with bounded reaping and pass under `-race`

### Code Quality

- [x] A-012 Pattern consistency: New code follows surrounding Go idioms, injectable test seams, and comment discipline (no comment narration or change IDs in comments)
- [x] A-013 No unnecessary duplication: Reuses `tmux.SocketDir()`, `tmux.IsServerGone`, `daemon.ServerSocket`, and existing `probeServerFeaturesFn`/`probeBinaryFeaturesFn` seams
- [x] A-014 Process execution & timeouts: All subprocess calls use `exec.CommandContext` with explicit argument slices and bounded timeouts; `just lint` and `just test-backend-race` pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use a 2-second default teardown wait timeout (`teardownWaitTimeout = 2 * time.Second`, test-overridable var) for bounded `cmd.Wait()` in `client.go` | Long enough for normal killed child reaping (milliseconds) while matching `serverProbeTimeout` (2 s) and keeping `Client.Close()` well within `serve.go`'s 5 s `supervisor.Stop` budget | S:85 R:95 A:90 D:90 |
| 2 | Certain | Wire `socketExists` in `productionRestoreOps()` using `filepath.Join(tmux.SocketDir(), server)` (treating `""` as `"default"`) and `os.Stat` | Matches `internal/tmux` socket path convention (`SocketDir()` + socket name) without spawning a tmux subprocess against a potentially hung socket | S:90 R:95 A:95 D:95 |

2 assumptions (2 certain, 0 confident, 0 tentative).
