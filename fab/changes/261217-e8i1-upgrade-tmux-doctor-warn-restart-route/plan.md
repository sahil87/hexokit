# Plan: Safe Detached `xk mux upgrade-tmux`, `[WARN]` Doctor Tier & Restart Route Preservation

**Change**: 261217-e8i1-upgrade-tmux-doctor-warn-restart-route
**Intake**: `intake.md`

## Requirements

### Backend CLI: Detached `xk mux upgrade-tmux`

#### R1: Command surface, validation, and MCP exclusion
`xk mux upgrade-tmux [<server> | --all] [--no-resume] [--yes] [--json]` SHALL be registered as a visible `mux` subcommand in `muxGroupServerOps` (`app/backend/cmd/xk/mux.go`, implemented in `app/backend/cmd/xk/upgrade_tmux.go`) with `usageArgs(cobra.MaximumNArgs(1))` and `muxRejectInheritedServerFlag` rejecting an explicitly-set inherited `-L/--server`. It SHALL require either a single validated `<server>` positional argument (`validate.ValidateServerName`) or `--all` (neither or both MUST exit `2` as a usage error). Internal detached-worker flags (`--_detached-run`, `--_include-daemon`, `--_delay-ms`) MUST be hidden from `--help` and `help-dump`. `"mux upgrade-tmux"` MUST be listed in `neverTools` in `app/backend/internal/mcp/policy.go` and excluded from `mcp.Table`.

- **GIVEN** a caller invokes `xk mux upgrade-tmux` with neither `<server>` nor `--all`, or with both `<server>` and `--all`, or with an invalid server name, or with `-L work`
- **WHEN** the command validates arguments
- **THEN** it exits `2` with an actionable usage error before probing tmux or touching snapshots

#### R2: Live version inspection and filtering
`xk mux upgrade-tmux` SHALL probe the installed `tmux` version via `tmux.CurrentVersion` and live servers via `tmux.ListServers` + `tmux.ServerVersion`, selecting only live servers whose running version is strictly older than the installed binary (`sv.OlderThan(binary)`) or differs in build tag when older. Under `--all`, test sockets (`tmux.IsTestServerName`) MUST be skipped. When a named `<server>` is not live, the command SHALL exit `1` with an actionable error. When zero target servers require an upgrade, the command SHALL print `All tmux servers are already on <ver>.` (or the `--json` envelope receipt with `detached: false` and empty `servers`) and exit `0` without prompting or mutating state.

- **GIVEN** installed `tmux` is `3.8a-hk3` and live servers are `work` (`3.8a`), `fresh` (`3.8a-hk3`), `rk-daemon` (`3.8a`), and `rk-test-foo` (`3.8a`)
- **WHEN** `xk mux upgrade-tmux --all --yes` runs
- **THEN** it selects `work` (non-daemon) and `rk-daemon` (daemon), skips `fresh` and `rk-test-foo`

- **GIVEN** all candidate servers are already on `3.8a-hk3`
- **WHEN** `xk mux upgrade-tmux --all` runs (even without `--yes` or TTY)
- **THEN** it prints `All tmux servers are already on 3.8a-hk3.` and exits `0`

#### R3: Interactive confirmation posture
Unless `--yes`/`-y` is passed, `xk mux upgrade-tmux` SHALL print the affected server list (versions and session/tab counts for non-daemon servers) and confirm with `Continue? [y/N]` on a TTY, matching `xk gui off`'s consent posture. When stdin is not a TTY and `--yes` is absent, it MUST fail fast (exit `1`) with an error naming `--yes` without blocking. Declining the TTY prompt MUST exit `1` (`aborted`) without taking snapshots or spawning the worker.

- **GIVEN** at least one server needs upgrading and stdin is not a TTY
- **WHEN** `xk mux upgrade-tmux --all` runs without `--yes`
- **THEN** it exits `1` naming `--yes` and spawns no detached worker

- **GIVEN** at least one server needs upgrading and stdin is a TTY answering `n`
- **WHEN** `xk mux upgrade-tmux --all` runs
- **THEN** it prints the affected server list with session/tab counts, exits `1`, and mutates nothing

#### R4: Pre-detach snapshot, `Setsid` detached spawn, and `[6n6g]` teardown/restore order
Before spawning the detached worker, `xk mux upgrade-tmux` SHALL capture and persist fresh layout snapshots (`snapshot.CaptureServer` + `store.Write`) for every target non-daemon server, aborting fail-closed (exit `1`) if any capture or write fails. It SHALL then spawn `<hexokit> mux upgrade-tmux --_detached-run ...` with `SysProcAttr{Setsid: true}`, explicit argument slice (Constitution §I — never a shell string), and stdout/stderr redirected to `<apphome.LogsDir()>/upgrade-tmux.log`, release the child, and print the immediate feedback line (or standard `--json` envelope receipt with `detached`, `target_version`, `servers`, `resume`, `log_path`).

The detached `--_detached-run` worker SHALL wait a brief startup delay (default `500 ms`), load `gigfacts` resumability predicates (`installSnapshotResumableFromCache`), and execute the safe `[6n6g]` sequence:
1. Record `daemon.IsRunning()` and call `daemon.Stop()` so control-mode clients detach cleanly.
2. Call `tmux.KillServer(s)` for each target non-daemon server.
3. If `rk-daemon` is behind (`--_include-daemon`), call `tmux.KillServer(daemon.ServerSocket)`.
4. Poll bounded (up to `5 s`) until each killed server stops answering and remove any lingering dead socket file in `tmux.SocketDir()`.
5. Restore each killed non-daemon server from its latest stored snapshot via `snapshot.RestoreWithOptions(ctx, s, snap, snapshot.RestoreOptions{ResumeAgents: !noResume})` under a bounded per-server timeout, continuing past individual server failures so remaining servers still restore.
6. If the daemon was running before step 1 or `rk-daemon` was upgraded, call `daemon.Start()`.

- **GIVEN** `work` and `notes` are older non-daemon servers and `rk-daemon` is older
- **WHEN** the detached worker runs with default resume enabled
- **THEN** operations execute in strict order: `daemon.Stop` → `KillServer(work)` → `KillServer(notes)` → `KillServer(rk-daemon)` → socket wait → `RestoreWithOptions(work, ResumeAgents: true)` → `RestoreWithOptions(notes, ResumeAgents: true)` → `daemon.Start`

- **GIVEN** restoring `work` fails during the detached worker run
- **WHEN** `notes` is also in the target list
- **THEN** the worker logs the `work` error, still restores `notes`, and still restarts the daemon

### Backend CLI: `xk doctor` `[WARN]` Tier

#### R5: Advisory `[WARN]` tier, rendering, and exit-0 contract
`doctorCheck` (`app/backend/cmd/xk/doctor.go`) SHALL gain `Warn bool` (`json:"warn,omitempty"`). A check with `OK: true, Warn: true` MUST NOT set `report.OK = false` and MUST keep `xk doctor`'s exit code at `0`. In human output (`runDoctor`), `OK && Warn` rows SHALL render `  [WARN] <name> — <note>` via `sink.Notef` (wrapping `[WARN]` in amber ANSI `\x1b[33m[WARN]\x1b[0m` ONLY when stderr is a TTY and `NO_COLOR` is unset; plain `[WARN]` otherwise). When `report.OK` is true and warning count `W > 0`, the summary line SHALL print `All checks passed (<W> warning(s)).`; when `W == 0`, it SHALL print `All checks passed.`.

- **GIVEN** all checks have `OK: true` and 2 checks have `Warn: true`
- **WHEN** `xk doctor` runs on a non-TTY stderr
- **THEN** those 2 rows print `  [WARN] <name> — <note>`, the summary prints `All checks passed (2 warning(s)).`, and the process exits `0`

- **GIVEN** the same report with `--json`
- **WHEN** `xk doctor --json` runs
- **THEN** the envelope has `"ok": true`, `result.ok: true`, `"warn": true` on the 2 warning checks, and `warn` omitted on non-warning checks

#### R6: Stale autostart and concise older-tmux drift warnings
`autostartCheck` SHALL set `Warn: true` when `s.Stale` is true (keeping `Warn: false` for all non-stale states). `tmuxVersionCheck` / `tmuxDriftNotes` SHALL collapse all running tmux servers strictly older than the installed binary into ONE concise summary clause and set `Warn: true` on the `tmux` row:
`<ver>; <N> running server(s) on older tmux (<server1>: <v1>, <server2>: <v2>, …) — upgrade at a quiet moment with: xk mux upgrade-tmux --all`
When zero live servers are older, `Warn` MUST remain `false` and the note MUST remain `<ver>` (or below-floor hint).

- **GIVEN** installed tmux is `3.8a-hk3` and running servers `alpha` (`3.8a`), `beta` (`3.8a`), and `rk-daemon` (`3.8a-hk1`) are older while `gamma` (`3.8a-hk3`) is current
- **WHEN** `tmuxVersionCheck()` runs
- **THEN** it returns `OK: true, Warn: true` with note `3.8a-hk3; 3 running server(s) on older tmux (alpha: 3.8a, beta: 3.8a, rk-daemon: 3.8a-hk1) — upgrade at a quiet moment with: xk mux upgrade-tmux --all`

- **GIVEN** `autostart.Status{Registered: true, Enabled: true, StartsAt: StartsAtBoot, Stale: true}`
- **WHEN** `autostartCheck` runs
- **THEN** it returns `OK: true, Warn: true` with `registration stale — re-run 'xk daemon autostart on'` in `Note`

### Frontend SPA: Route Preservation Across Daemon Restart

#### R7: Bounded reconnect route-preservation grace window
`SessionProvider` (`app/frontend/src/contexts/session-context.tsx`) SHALL expose `reconnecting: boolean` governed by a named constant `RECONNECT_ROUTE_GRACE_MS = 15_000`. After the state socket has connected at least once (`hasConnectedOnce`), any socket disconnect (`onConnectionChange(false)`) SHALL set `reconnecting` to `true`. On socket reconnect (`onConnectionChange(true)` after a disconnect), `SessionProvider` SHALL call `fetchServers()` to refresh the server list and keep `reconnecting` true until either (a) the currently viewed `currentServer` is present in `servers` (or no server route is active and a settled non-empty/post-reconnect fetch landed) or (b) the `15_000 ms` grace timer expires. While `reconnecting` is `true`, `resolveServerView` (`app/frontend/src/app.tsx`) SHALL return `"view"` (never `"not-found"`) and `AppShell` SHALL NOT trigger `exitedExternally` or redirect `/$server/$window` (or `/$server`) to `/`. A genuine live `server-gone` while the socket remains connected (`!reconnecting`) MUST continue to trigger immediate fallback navigation.

- **GIVEN** a user is viewing `/work/0` on a connected `/ws/state` socket
- **WHEN** the daemon restarts (`/ws/state` drops, `/api/servers` transiently returns `[]`, then `/ws/state` reconnects and `/api/servers` returns `work` within 15 s)
- **THEN** the browser remains on `/work/0`, never redirects to `/`, never toasts `Workspace "work" closed`, and reconnects the terminal cleanly

- **GIVEN** a user is viewing `/work/0` and `/ws/state` drops and reconnects, but `work` never returns within 15 s
- **WHEN** the `15_000 ms` reconnect grace window expires
- **THEN** `reconnecting` clears to `false` and the normal external-exit / `ServerNotFound` fallback runs

- **GIVEN** a user is viewing `/work/0` on a healthy connected `/ws/state` socket (no disconnect)
- **WHEN** `work` exits externally and the backend sends `gone` followed by `/api/servers` omitting `work`
- **THEN** `reconnecting` remains `false` and `AppShell` immediately navigates to the fallback workspace or `/`

### Verification & PR Evidence

#### R8: Automated tests and `just demo` PR evidence
Unit, integration, and Playwright e2e tests SHALL cover all added/changed behavior (`upgrade_tmux_test.go`, `doctor_test.go`, `session-context.test.tsx`, `app.test.tsx`, `app/frontend/tests/e2e/restart-route-preserve.spec.ts` with Constitution `Proves:`/`Steps:` JSDoc). Committed `just demo` inputs SHALL exist for CLI transcripts (`app/backend/tests/demo/upgrade-tmux-doctor-warn.demo`) and web recordings (`app/frontend/tests/demo/restart-route-preserve.demo.ts`). All verification gates (`just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just test-e2e`) MUST pass.

- **GIVEN** the completed H2 implementation on an isolated worktree rig
- **WHEN** `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, and `just test-e2e` run
- **THEN** all checks pass with zero regressions

### Non-Goals
- Do not touch Wave 1 `H1` files (`internal/selfpath/`, `internal/updatecheck/`, `api/update.go`, `api/restart.go`, `internal/daemon/jobs.go`, `cmd/xk/upgrade.go`) or Wave 2 `H3` files (`cmd/xk/agent_setup.go`, `doctor.go`'s tmux-guard row, `configs/tmux/pinned-version.env`) — disjoint Wave 1 ownership.
- Do not add a new HTTP endpoint or WebSocket frame type for route preservation — client-side reconnect grace over existing `/ws/state` + `GET /api/servers` suffices.
- Do not expose `xk mux upgrade-tmux` over MCP — destructive daemon/tmux teardown is CLI-only.

### Design Decisions

#### Detached `Setsid` self-re-invocation for `xk mux upgrade-tmux`
**Decision**: `xk mux upgrade-tmux` captures snapshots synchronously in the foreground process, then spawns `<hexokit> mux upgrade-tmux --_detached-run ...` with `SysProcAttr{Setsid: true}` and stdio redirected to `<logsDir>/upgrade-tmux.log`.
**Why**: Running `tmux kill-server` synchronously from a pane inside the target server (or HexoKit's web terminal) kills the caller's shell mid-chain, leaving sessions unrestored and the daemon stopped. Synchronous pre-detach snapshotting guarantees fail-closed abort before any server is killed, while `Setsid` insulates teardown and restore from `SIGHUP` and tmux process-group teardown.
**Rejected**: Spawning via `daemon.RunJob` on `rk-daemon` (would die when `rk-daemon` itself is cycled or stopped by `daemon.Stop()`).
*Introduced by*: 261217-e8i1-upgrade-tmux-doctor-warn-restart-route

#### Additive `Warn bool` on `doctorCheck` with exit-0 preservation
**Decision**: Represent advisory warnings as `OK: true, Warn: true` on `doctorCheck` (`json:"warn,omitempty"`), rendering `[WARN]` (amber on TTY unless `NO_COLOR`) and `All checks passed (<W> warning(s)).` while leaving `report.OK` true and process exit code `0`.
**Why**: Existing callers and scripts rely on `xk doctor` exiting `0` when all hard dependencies are satisfied; promoting stale autostart and older-tmux drift to `[FAIL]` would break CI/scripts, while leaving them `[ OK ]` hides actionable upgrade hygiene.
**Rejected**: Introducing a third exit code (breaks Toolkit CLI Principle 4's `0`/`1`/`2` contract) or keeping `[ OK ]` with a `WARNING:` prefix in the note (still visually buried under green `[ OK ]` and `All checks passed.`).
*Introduced by*: 261217-e8i1-upgrade-tmux-doctor-warn-restart-route

#### Client-side 15 s reconnect grace window in `SessionProvider`
**Decision**: Track `reconnecting` in `SessionProvider` after the first established `/ws/state` connection, holding `resolveServerView` on `"view"` across disconnects and for up to `RECONNECT_ROUTE_GRACE_MS` (15 s) post-reconnect until the viewed server appears in `/api/servers` or the timer expires, while keeping live connected `onGone` transitions immediate.
**Why**: Daemon restarts drop `/ws/state` and can briefly serve an empty or partial `/api/servers` list before tmux sockets settle; distinguishing post-disconnect recovery from a live connected `gone` event eliminates restart route bounces without delaying real workspace-close fallback.
**Rejected**: Delaying every `server-gone` by 15 s unconditionally (makes genuine workspace kills feel broken/sluggish).
*Introduced by*: 261217-e8i1-upgrade-tmux-doctor-warn-restart-route

## Tasks

### Phase 1: Backend `xk mux upgrade-tmux`

- [x] T001 Implement detached `xk mux upgrade-tmux` (`app/backend/cmd/xk/upgrade_tmux.go`), register it in `muxGroupServerOps` in `app/backend/cmd/xk/mux.go`, and add `"mux upgrade-tmux"` to `neverTools` in `app/backend/internal/mcp/policy.go` <!-- R1, R2, R3, R4 -->
- [x] T002 Add comprehensive unit and live-tmux (`rk-test-*`) integration tests in `app/backend/cmd/xk/upgrade_tmux_test.go` covering validation, version filtering, confirmation posture, pre-detach snapshot fail-closed, detached `Setsid` spawn, `[6n6g]` teardown/restore order, `--no-resume`, and per-server restore failure resilience <!-- R1, R2, R3, R4, R8 -->

### Phase 2: Backend `xk doctor` `[WARN]` Tier

- [x] T003 [P] Add `Warn bool` (`json:"warn,omitempty"`), TTY-gated amber `[WARN]` rendering, warning count summary line, `autostartCheck` stale `Warn: true`, and concise multi-server `tmuxDriftNotes` pointing at `xk mux upgrade-tmux --all` in `app/backend/cmd/xk/doctor.go`, and update/expand `app/backend/cmd/xk/doctor_test.go` <!-- R5, R6, R8 -->

### Phase 3: Frontend Route Preservation Across Daemon Restart

- [x] T004 [P] Add `RECONNECT_ROUTE_GRACE_MS = 15_000` and `reconnecting` state (with post-reconnect `fetchServers()` refresh and bounded grace timer) in `app/frontend/src/contexts/session-context.tsx`, wire `reconnecting` into `resolveServerView` and `exitedExternally` in `app/frontend/src/app.tsx`, and add unit tests in `app/frontend/src/contexts/session-context.test.tsx` and `app/frontend/src/app.test.tsx` <!-- R7, R8 -->

### Phase 4: E2E, Demo Evidence & Verification

- [x] T005 Add Playwright e2e spec `app/frontend/tests/e2e/restart-route-preserve.spec.ts` (with `Proves:`/`Steps:` JSDoc), CLI demo `app/backend/tests/demo/upgrade-tmux-doctor-warn.demo`, and web demo `app/frontend/tests/demo/restart-route-preserve.demo.ts`, then run `just setup` (if needed), `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, and `just test-e2e` <!-- R8 -->

## Execution Order

- T001 blocks T002
- T003 and T004 are independent of T001–T002
- T005 runs after T001–T004 are implemented

## Acceptance

### Functional Completeness

- [x] A-001 R1: `xk mux upgrade-tmux` is registered under `mux` Server ops, rejects invalid/conflicting args and inherited `-L` with exit `2`, hides internal worker flags, and is listed in `internal/mcp/policy.go` `neverTools`
- [x] A-002 R2: `xk mux upgrade-tmux` compares live server `#{version}` against installed `tmux -V`, skips already-current servers and `rk-test-*` under `--all`, errors exit `1` on unknown `<server>`, and exits `0` cleanly when all servers are already current
- [x] A-003 R3: `xk mux upgrade-tmux` prompts with server list + session/tab counts on TTY without `--yes`, refuses non-TTY without `--yes` (exit `1` naming `--yes`), and aborts cleanly on decline
- [x] A-004 R4: `xk mux upgrade-tmux` captures fresh snapshots fail-closed before detaching, spawns a `Setsid` detached worker logging to `<logsDir>/upgrade-tmux.log`, emits human/JSON receipt, and executes `[6n6g]` teardown/restore order (`daemon.Stop` → kill non-daemon → kill `rk-daemon` if behind → 5 s socket wait → `RestoreWithOptions` with `!noResume` → `daemon.Start`)
- [x] A-005 R5: `doctorCheck` has `Warn bool` (`json:"warn,omitempty"`), `xk doctor` renders `[WARN]` (amber on TTY unless `NO_COLOR`, plain otherwise), prints `All checks passed (<W> warning(s)).` when `W > 0`, and exits `0`
- [x] A-006 R6: `autostartCheck` sets `Warn: true` on `s.Stale` and `tmuxVersionCheck` collapses older servers into one concise summary pointing at `xk mux upgrade-tmux --all` with `Warn: true`
- [x] A-007 R7: `SessionProvider` exposes `reconnecting` with a 15 s bounded grace window (`RECONNECT_ROUTE_GRACE_MS = 15_000`), refreshes servers on reconnect, and `resolveServerView` / `AppShell` preserve `/$server/$window` across daemon restart without regressing immediate live `server-gone` fallback

### Behavioral Correctness

- [x] A-008 R6: Existing `doctor-tmux-fork-drift.demo` and `doctor_test.go` pass with the new concise `[WARN]` drift format and no multi-server wall of text remains
- [x] A-009 R7: A simulated `/ws/state` disconnect + transient empty `/api/servers` + reconnect keeps the browser on `/$server/$window`, whereas a live connected `server-gone` still redirects immediately

### Scenario Coverage

- [x] A-010 R4: Live-tmux integration test on throwaway `rk-test-*` sockets exercises snapshot → kill → socket wait → restore (`--resume` and `--no-resume`) end-to-end
- [x] A-011 R8: Playwright e2e spec `app/frontend/tests/e2e/restart-route-preserve.spec.ts` passes with `Proves:` and `Steps:` JSDoc comments, and demo inputs `upgrade-tmux-doctor-warn.demo` and `restart-route-preserve.demo.ts` exist and pass

### Edge Cases & Error Handling

- [x] A-012 R4: A pre-detach snapshot capture failure aborts `xk mux upgrade-tmux` without spawning the detached worker or killing any server; a single server restore failure inside the detached worker does not prevent restoring remaining servers or restarting the daemon
- [x] A-013 R7: After the 15 s reconnect grace window expires with the viewed server still absent, `reconnecting` clears and normal not-found/external-exit handling resumes

### Code Quality

- [x] A-014 Pattern consistency: New Go and TypeScript code follows neighboring patterns (`cmd/xk/` seams, `outputSink`, `usageArgs`, `SessionProvider` refs/timers) with focused functions and no unnecessary duplication
- [x] A-015 Process execution & security: Every new subprocess call uses `exec.CommandContext` (or explicit argv slice for detached `Setsid` spawn) with no shell string construction, and all server names validate through `validate.ValidateServerName`
- [x] A-016 Verification gates: `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, and `just test-e2e` all pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Detached worker accepts hidden `--_detached-run`, `--_include-daemon`, and `--_delay-ms` flags on `xk mux upgrade-tmux` (all marked `Hidden: true` so `help-dump` and `--help` exclude them) | Keeps worker self-contained in the same subcommand with testable zero-sleep delay seam without polluting public CLI contract | S:90 R:95 A:95 D:95 |
| 2 | Confident | `SessionProvider` triggers `fetchServers()` immediately on post-disconnect reconnect (`onConnectionChange(true)`) and schedules a bounded retry (e.g. every 2 s while `reconnecting` and `currentServer` is still absent from `servers`, cleared when found or at 15 s) so a daemon whose tmux enumeration lags slightly behind WS listen still recovers the tab before grace expiry | Avoids leaving the tab waiting the full 15 s if the first post-reconnect `/api/servers` raced ahead of socket discovery; clears immediately once server reappears | S:65 R:90 A:85 D:75 |
| 3 | Confident | `xk mux upgrade-tmux --_detached-run` removes a lingering dead socket file (`os.Remove(filepath.Join(tmux.SocketDir(), s))`) once `tmux.ServerAlive` reports the killed server dead | Mirrors `internal/tmux/reaper.go` and `internal/snapshot/integration_test.go` because tmux does not always unlink a killed server's socket file immediately | S:70 R:90 A:90 D:85 |

3 assumptions (1 certain, 2 confident, 0 tentative).
