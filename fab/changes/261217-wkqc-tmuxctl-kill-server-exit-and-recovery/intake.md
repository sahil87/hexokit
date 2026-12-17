# Intake: Prompt `tmuxctl` Control-Client Exit, Hung-Server Detection & Safe `doctor` Restart Note

**Change**: 261217-wkqc-tmuxctl-kill-server-exit-and-recovery
**Created**: 2026-12-17

## Origin

> Execute step H1 (Handle %exit immediately in internal/tmuxctl + bounded teardown on disconnect; add hung-server detection in internal/snapshot/restore.go; update xk doctor restart note; add kill-server-while-attached integration tests) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

Initiated via `/fab-new` from Step **H1** of the Wave 1 plan `fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md` (covering the `hexokit` side of backlog item **`[6n6g]`**). Companion steps `S1` (`shll` `_cycle-tmux` teardown order), `H2` (deflaking `TestListAllWindowsAndPanes_Equivalence`), and Wave 2 `H3` (pinned `sahil87/tmux` test lanes) are out of scope for this change.

Locked decisions from the plan (do not reopen):
- Promote `%exit` from `IgnoredEvent` to a typed `ExitEvent{Reason}` in `app/backend/internal/tmuxctl/parser.go`; on `ExitEvent`, immediately break `readLoop`, close PTY/pipes, and kill/reap `cmd.Process` with bounded teardown.

## Why

1. **The pain point**: Observed 2026-12-17 on Ubuntu 24.04 (daemon `v4.0.2`, client `tmux 3.8a-hk1`, `home` server on stock `3.4`): `tmux -L home kill-server` returned, yet the tmux server stayed alive 3+ seconds later with the daemon's `tmux -CC attach-session -t =home -f ignore-size` control client still attached. Every subsequent `tmux -L home new-session` failed with `server exited unexpectedly`, and `xk mux snapshot restore home` failed with the opaque `restore: no sessions could be recreated on "home"` until `xk daemon stop` freed the socket.
2. **Code root cause**:
   - In `app/backend/internal/tmuxctl/parser.go`, `case "exit":` maps `%exit [reason]` to `IgnoredEvent{}`, assuming `bufio.Scanner.Scan()` in `client.go` (`readLoop`) will immediately see EOF. When the attached `-CC` control client does not exit on its own after `%exit` (e.g., PTY-attached cross-version teardown), `scanner.Scan()` blocks indefinitely waiting for EOF, `readLoop` never closes `ptmx` or kills/reaps `cmd.Process`, and the dying tmux server waits indefinitely for that control client to disconnect — keeping its socket file alive so `Supervisor`'s fsnotify watcher never fires and no new server can start on that socket name.
   - Even when `scanner.Scan()` does return (disconnect or `Close()`), `readLoop` calls an unbounded `cmd.Wait()`, allowing a wedged child process to block `readLoop` and `Client.Close()`.
   - When a server *is* hung on exit (e.g., held by an older unpatched daemon or another control client), `app/backend/internal/snapshot/restore.go` collapses the failure into `restore: no sessions could be recreated on "<server>"`, hiding both cause and remedy.
   - `app/backend/cmd/xk/doctor.go:673` advises users to `restart your tmux server when convenient` without giving a safe daemon-stop-first restart sequence, leading users directly into killing a server while the daemon is attached.
3. **Why urgent**: Users will restart running tmux servers during the upcoming `sahil87/tmux` cutover (`G1`). Fixing `tmuxctl` teardown, `mux snapshot restore` diagnostics, and `xk doctor` guidance eliminates the hang on patched daemons and gives clear recovery instructions whenever a user encounters a hung-exiting server.

## What Changes

### 1. Promote `%exit` to `ExitEvent` and Bound Teardown (`app/backend/internal/tmuxctl/`)

- **`app/backend/internal/tmuxctl/parser.go`**:
  - Add a new typed event implementing `Event`:
    ```go
    // ExitEvent is emitted when tmux control mode is exiting (`%exit [reason]`).
    type ExitEvent struct {
    	Reason string
    }
    func (ExitEvent) isEvent() {}
    ```
  - Change `case "exit":` in `ParseLine` from `return IgnoredEvent{}` to `return ExitEvent{Reason: rest}` (preserving any trailing reason text verbatim; empty `Reason` for bare `%exit`).
  - Update `parser_test.go` to add tests for `%exit`, `%exit server exited`, `%exit` with multi-word reason, and update any existing test that previously asserted `%exit` produced `IgnoredEvent{}`.

- **`app/backend/internal/tmuxctl/client.go`**:
  - In `readLoop`, handle `case ExitEvent:` inside the `for scanner.Scan()` loop by immediately breaking out of the scan loop (labeled `break scanLoop`) without waiting for PTY/pipe EOF.
  - Extract/harden the post-scan teardown path (used on `ExitEvent`, EOF/HUP, scanner error, and `Close()`):
    1. Stop the context-cancel watcher (`close(stopWatcher); <-watcherDone`) so pipe/PTY fds are never closed concurrently with `cmd.Wait()`.
    2. Close `ptmx` (works identically for `writeGuardedPTY` on `-CC` and `pipeReadWriteCloser` on `-C`).
    3. If `cmd.Process != nil`, terminate the child (`_ = cmd.Process.Kill()`) and reap it with a **bounded** `cmd.Wait()` (e.g., helper `reapProcessBounded(cmd, teardownWaitTimeout)` with a ~1–2 s timeout running `cmd.Wait()` in a goroutine and returning on wait completion or timer expiry, logging at `slog.Debug`/`slog.Warn` if the wait times out). A hung child must never block `readLoop` or `Client.Close()`.
  - Keep disconnect semantics intact: if `c.ctx.Err() != nil`, return cleanly; otherwise emit `c.sink.OnConnectionLost()`, clear `cmd`/`ptmx`, and let the reconnect FSM back off.
  - Audit and verify reconnect dial probes (`productionDial`: `tmux.SetExitEmptyOff`, `stampServerOrigin`, `probeServerFeaturesFn`, `probeBinaryFeaturesFn`, `probeAndFirstSession`, `resolveBootstrap`) to confirm:
    - Every subprocess call carries a strict context timeout (Constitution § Process Execution).
    - A dying/dead socket (including `"server exited unexpectedly"`, already in `tmux.IsServerGone`) resolves to `errServerDead` and never resurrects a killed server via `createAnchor`.
  - Add unit tests in `app/backend/internal/tmuxctl/client_test.go`:
    - Receiving `%exit` / `%exit server exited` on an open stream (writer deliberately does NOT close/EOF) immediately breaks `readLoop`, closes `ptmx`, kills/reaps the subprocess, and fires `OnConnectionLost()`.
    - Abrupt EOF/HUP (no `%exit`) tears down promptly and fires `OnConnectionLost()`.
    - Bounded wait does not hang `readLoop` or `Client.Close()` when `cmd.Wait()` is slow/stalled (via a test-overridable timeout constant or subprocess stub).

- **`app/backend/internal/tmuxctl/integration_test.go`**:
  - Add kill-server-while-attached integration tests exercising `tmux -L <sock> kill-server` while `tmuxctl.Client` is attached under **both**:
    1. **The `-CC` PTY path** (using the existing `probeServerFeaturesFn` / `probeBinaryFeaturesFn` seams to return zero `tmux.Features{}` so the stock `-CC` PTY path is exercised deterministically even when `sahil87/tmux` is on `PATH`), and
    2. **The `-C` plain-pipe path** (when `tmux.ProbeFeatures` advertises `NoPTY` + `NoTarget` + `OptionNotify`; skipped cleanly on stock tmux).
  - For each path, assert:
    1. `OnConnectionLost` fires and the control-client subprocess exits promptly (< 1 s).
    2. The tmux server exits and its socket file under `tmux.SocketDir()` disappears (< 2 s).
    3. An immediate `tmux -L <sock> new-session -d -s revived` on the same socket name succeeds cleanly.

### 2. Hung-Server Detection in `mux snapshot restore` (`app/backend/internal/snapshot/restore.go`)

- Add an injectable `socketExists func(server string) bool` seam to `restoreOps`, wired in `productionRestoreOps()` to check `os.Stat(filepath.Join(tmux.SocketDir(), socketName))` (mapping `""` to `"default"` and verifying the path exists, e.g. `err == nil`).
- Track `createSession` / `createSessionWithCommand` failure errors during the restore loop in `restoreWithOptions`.
- When `len(report.Sessions) == 0` (no sessions could be recreated on `server`), check whether the failure matches a hung-exiting server:
  - Helper `looksLikeHungServer(server string, createErrs []error, ops restoreOps) bool`:
    - Returns `true` if any create error contains `"server exited unexpectedly"`, OR if `ops.socketExists != nil && ops.socketExists(server)` and any create error indicates a socket/server connection failure (`"error connecting to"`, `"failed to connect"`, `"Connection refused"`, `"no server running"`, `"server exited unexpectedly"`).
- When `looksLikeHungServer` returns `true`, return a clear, actionable error instead of `restore: no sessions could be recreated on %q`, e.g.:
  ```
  restore: tmux server %q appears hung on exit (often held open by an attached control client) — run `xk daemon stop`, wait for the server process/socket to exit, retry `xk mux snapshot restore %s`, then run `xk daemon start`
  ```
- When `looksLikeHungServer` is `false`, preserve the existing `restore: no sessions could be recreated on %q` error verbatim so unrelated failures keep their current behavior.
- Add unit tests in `app/backend/internal/snapshot/restore_test.go` covering:
  - Existing socket + `createSession` returning `"server exited unexpectedly"` → returns hung-server diagnostic naming the server and recovery commands.
  - Existing socket + `createSession` returning socket connection error (`"error connecting to ..."`) → returns hung-server diagnostic.
  - `createSession` returning `"server exited unexpectedly"` even when `socketExists` is false/nil → returns hung-server diagnostic.
  - Absent socket + unrelated `createSession` error → preserves `restore: no sessions could be recreated on "<server>"`.
  - Normal restore succeeding even if a stale socket existed beforehand → succeeds cleanly (no false positive).

### 3. Safe Restart Procedure in `xk doctor` (`app/backend/cmd/xk/doctor.go`)

- Update `tmuxDriftNotes` at `app/backend/cmd/xk/doctor.go:673` so the version-drift note gives a safe, copyable restart sequence instead of telling the user to blindly restart the server while the daemon is attached:
  - For user servers (`server != daemon.ServerSocket`):
    `tmux %s installed but running server %q is %s — to upgrade safely (kills its sessions; pick a quiet moment): xk daemon stop && tmux -L %s kill-server && xk mux snapshot restore %s --resume && xk daemon start`
    *(Note: `xk mux snapshot save` does not exist in `cmd/xk/snapshot.go`; the running daemon's `Snapshotter` persists snapshots automatically, so omitting a nonexistent subcommand keeps the copyable sequence valid and executable.)*
  - For the daemon server (`server == daemon.ServerSocket`, i.e. `"rk-daemon"`):
    `tmux %s installed but running server %q is %s — restart safely with: xk daemon restart --full`
    *(Because `rk-daemon` is an excluded infra server that is not restored via `xk mux snapshot restore`, and `xk daemon restart --full` is the documented verb to reset the `rk-daemon` tmux server.)*
- Update matching assertions in `app/backend/cmd/xk/doctor_test.go`.
- Update/add CLI demo coverage (`app/backend/tests/demo/doctor-tmux-fork-drift.demo` or a dedicated demo) and produce Before/After CLI demo transcripts via `just demo` per Constitution § PR Evidence for the changed `xk doctor` output.

### 4. Verification

- `just lint`
- `just test-backend-race`
- `just test-demo`
- `just demo doctor-tmux-fork-drift --before` (CLI Before/After transcript for `xk doctor` drift note change)

## Affected Memory

- `hexokit/daemon-lifecycle`: (modify) Document `%exit` → `ExitEvent` immediate teardown and bounded `cmd.Wait()` reaping in `tmuxctl.Client.readLoop` across both `-CC` PTY and `-C` pipe paths.
- `hexokit/layout-snapshots`: (modify) Document hung-exiting server detection and actionable recovery error in `internal/snapshot/restore.go` when session recreation fails on a stuck socket.
- `hexokit/architecture/cli`: (modify) Update `xk doctor` `tmuxDriftNotes` documented note text to reflect the safe daemon-stop-first restart sequence (and `xk daemon restart --full` for `rk-daemon`).

## Impact

- `app/backend/internal/tmuxctl/parser.go`, `parser_test.go`
- `app/backend/internal/tmuxctl/client.go`, `client_test.go`
- `app/backend/internal/tmuxctl/integration_test.go`
- `app/backend/internal/snapshot/restore.go`, `restore_test.go`
- `app/backend/cmd/xk/doctor.go`, `doctor_test.go`
- `app/backend/tests/demo/doctor-tmux-fork-drift.demo` (or new CLI demo if needed)
- No frontend, desktop shell, HTTP API, or MCP schema changes.

## Open Questions

None — all design decisions are locked by the H1 brief in `fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md` and verified against the live codebase.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Promote `%exit` to `ExitEvent{Reason string}` in `parser.go` and break `readLoop` immediately on `ExitEvent` | Explicitly locked in plan doc `26-12-17-tmux-kill-hang-and-test-pin.md` § Decisions Already Taken & § H1 Brief | S:95 R:90 A:95 D:95 |
| 2 | Certain | Bound `cmd.Wait()` during `readLoop` teardown (both disconnect and `Close()`) with a short timeout (e.g. 2 s) after closing PTY/pipes and killing `cmd.Process` | Explicitly required by H1 Brief & Constitution § Process Execution ("Zombie processes from hung tmux commands MUST NOT block the server") | S:90 R:95 A:90 D:90 |
| 3 | Certain | Exercise both `-CC` PTY (via existing `probeServerFeaturesFn`/`probeBinaryFeaturesFn` seams) and `-C` pipe (when supported) in `integration_test.go` `kill-server` tests | Explicitly specified in H1 Brief; both feature probe seams already exist in `client.go:349-352` | S:95 R:95 A:95 D:95 |
| 4 | Certain | Omit nonexistent `xk mux snapshot save` from `xk doctor`'s drift restart note and use `xk daemon stop && tmux -L <server> kill-server && xk mux snapshot restore <server> --resume && xk daemon start` (and `xk daemon restart --full` when `server == "rk-daemon"`) | Verified in `cmd/xk/snapshot.go` that `xk mux snapshot` only exposes `list`, `offers`, `show`, `restore` (snapshots are captured continuously by the running daemon's `Snapshotter`), and `rk-daemon` is excluded from snapshots in `internal/snapshot/restorable.go` with `xk daemon restart --full` as its documented server reset | S:75 R:90 A:90 D:80 |
| 5 | Certain | Trigger hung-server diagnostic in `restoreWithOptions` only when `len(report.Sessions) == 0` AND either a `createSession` error contains `"server exited unexpectedly"` or `socketExists(server)` is true alongside a socket/connection error | Prevents false positives on normal stale sockets that `tmux new-session` cleanly replaces while catching every hung-exiting server failure mode observed in `[6n6g]` | S:85 R:90 A:90 D:85 |
| 6 | Certain | Leave `fab/backlog.md` `[6n6g]` unchecked until companion `shll` step `S1` also merges | Explicitly stated in plan doc § Operator Execution Rules #4 ("Mark `[6n6g]` done in `fab/backlog.md` once both H1 and S1 are merged") | S:95 R:95 A:95 D:95 |

6 assumptions (6 certain, 0 confident, 0 tentative, 0 unresolved).
