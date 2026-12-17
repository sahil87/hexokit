# Plan: Resilient Update/Restart Binary Fallbacks, Honest RunJob, and Post-Swap Autostart Refresh

**Change**: 261217-h8nm-resilient-update-restart-and-autostart-refresh
**Intake**: `intake.md`

## Requirements

### Selfpath: Binary Fallback Resolvers

#### R1: `selfpath.ResolveShll()` Fallback Ladder
`selfpath.ResolveShll() (string, error)` SHALL locate an executable `shll` binary using the following strict order: (1) `exec.LookPath("shll")`, (2) `filepath.Join($SHLL_HOME, "bin", "shll")` when `SHLL_HOME` is non-empty, (3) `filepath.Join($XDG_DATA_HOME, "shll", "bin", "shll")` when `XDG_DATA_HOME` is non-empty or `filepath.Join($HOME, ".local", "share", "shll", "bin", "shll")` otherwise. Candidate paths in rungs (2) and (3) MUST be verified via `os.Stat` as non-directory files with at least one execute permission bit (`mode.Perm()&0o111 != 0`). When no rung resolves, `ResolveShll` SHALL return an error wrapping `exec.ErrNotFound`.

- **GIVEN** `shll` is not on `PATH` and an executable exists at `$SHLL_HOME/bin/shll`
- **WHEN** `selfpath.ResolveShll()` is called
- **THEN** it returns `$SHLL_HOME/bin/shll` with a nil error

- **GIVEN** `shll` is not on `PATH`, `SHLL_HOME` is unset, and an executable exists at `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll`
- **WHEN** `selfpath.ResolveShll()` is called
- **THEN** it returns that path with a nil error

- **GIVEN** `shll` is absent from `PATH`, `SHLL_HOME`, and the XDG data dir (or only a directory / non-executable file exists there)
- **WHEN** `selfpath.ResolveShll()` is called
- **THEN** it returns an error wrapping `exec.ErrNotFound`

#### R2: `selfpath.ResolveRestartHexokit()` Fallback Ladder
`selfpath.ResolveRestartHexokit(currentExe string) (string, error)` SHALL resolve an executable `hexokit` binary suitable for daemon restarts. When `currentExe` is non-empty, does not end in `" (deleted)"`, and passes the executable-file check (`os.Stat`, non-dir, execute bit), it SHALL compute `stable := StableFor(currentExe)` and return `stable` when `stable == currentExe` or `stable` is also an executable file. Otherwise it SHALL fall back in order to: (1) `$SHLL_HOME/bin/hexokit` (when `SHLL_HOME` is non-empty), (2) `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit`, (3) `exec.LookPath("hexokit")`. If all fallback rungs miss and `currentExe` itself was live (only `stable` was missing/dangling), it SHALL return `currentExe`; otherwise it SHALL return an error wrapping `exec.ErrNotFound`.

- **GIVEN** `currentExe` points to a deleted Homebrew Cellar keg (missing on disk or suffixed `" (deleted)"`) and `$HOME/.local/share/shll/bin/hexokit` is an executable binary
- **WHEN** `selfpath.ResolveRestartHexokit(currentExe)` is called
- **THEN** it returns `$HOME/.local/share/shll/bin/hexokit` with a nil error

- **GIVEN** `currentExe` is a live shll libexec binary whose `StableFor` symlink `<root>/bin/hexokit` is executable
- **WHEN** `selfpath.ResolveRestartHexokit(currentExe)` is called
- **THEN** it returns `<root>/bin/hexokit` with a nil error

- **GIVEN** `currentExe` is missing and no fallback candidate exists
- **WHEN** `selfpath.ResolveRestartHexokit(currentExe)` is called
- **THEN** it returns an error wrapping `exec.ErrNotFound`

### Update & Restart Wiring

#### R3: Daemon and CLI `shll` Lookup Wiring
`internal/updatecheck.defaultCheck`, `api/update.go` (`lookShllFn`), and `cmd/xk/upgrade.go` (`defaultLookShllForUpdate`) SHALL resolve `shll` through `selfpath.ResolveShll()` instead of bare `exec.LookPath("shll")`. `defaultCheck`'s error message when `shll` is missing SHALL continue to include `"shll not found on PATH"`. `defaultLookShllForUpdate` SHALL retain its sibling `<shllRoot>/bin/shll` fallback when `selfpath.ShllRootFor(resolved)` matches.

- **GIVEN** a running daemon whose `PATH` lacks `~/.local/share/shll/bin` while `~/.local/share/shll/bin/shll` is executable
- **WHEN** `updatecheck.defaultCheck` or `POST /api/update` resolves `shll`
- **THEN** it resolves `~/.local/share/shll/bin/shll` and runs `shll check-updates` / `shll update`

#### R4: Restart Handler Resilient Binary Resolution
`api.Server.handleRestart` (`app/backend/api/restart.go`) SHALL resolve the restart executable from `resolveSelfPathFn()` through a package-level seam `resolveRestartHexokitFn` defaulting to `selfpath.ResolveRestartHexokit`. When resolution fails, `handleRestart` SHALL respond with HTTP `502 Bad Gateway` and a descriptive error JSON payload without spawning a job window.

- **GIVEN** `resolveSelfPathFn` returns a deleted Homebrew Cellar path and `~/.local/share/shll/bin/hexokit` is executable
- **WHEN** `POST /api/restart` is called on a non-dev running daemon
- **THEN** `handleRestart` spawns `daemon.RunJob` with `[<shll>/bin/hexokit, "daemon", "restart"]` and responds `202 Accepted`

- **GIVEN** `resolveRestartHexokitFn` returns an error
- **WHEN** `POST /api/restart` is called
- **THEN** `handleRestart` responds `502 Bad Gateway` and does not call `runJobFn`

### Daemon: Honest `RunJob` Verification

#### R5: Pre-Spawn `argv[0]` Executable Validation
Before creating or spawning any tmux session/window, `daemon.RunJob` (`app/backend/internal/daemon/jobs.go`) SHALL validate `argv[0]` through a testable seam `jobValidateExe` (defaulting to `defaultValidateJobExe`): paths containing `"/"` MUST resolve via `os.Stat` to an existing non-directory executable file, and bare command names MUST resolve via `exec.LookPath`. Single-element shell-command strings (where `len(argv) == 1`, `argv[0]` contains whitespace or shell metacharacters ` \t\n;|&'"<>`, and `os.Stat(argv[0])` fails) SHALL be exempted so existing callers (`codeserver.go`, `openaimcp.go`) that pass quoted `install && start` chains continue to work. A validation failure MUST return `(target, false, err)` before any tmux mutation (which `api.runJobAndRespond` maps to HTTP `502`).

- **GIVEN** `argv` is `["/nonexistent/hexokit", "daemon", "restart"]`
- **WHEN** `daemon.RunJob` is called
- **THEN** it returns `(target, false, err)` naming the missing executable and executes zero tmux spawn commands

- **GIVEN** `argv` is `["'/abs/path/hexokit' code-server install && '/abs/path/hexokit' code-server start"]`
- **WHEN** `defaultValidateJobExe(argv)` is called
- **THEN** it returns `nil`

#### R6: Post-Spawn Vanished-Window Detection
In `daemon.RunJob` step 5, when `set-option -w -t <winTarget> remain-on-exit on` returns an error whose text indicates the spawned window or session already vanished (case-insensitive match on `"can't find window"`, `"no such window"`, `"can't find session"`, or `"no such session"`), `RunJob` MUST return `(target, false, err)` rather than logging a warning and returning `(target, true, nil)`. Other `set-option` errors (e.g. an unsupported option on older tmux) MUST keep the existing warn-only best-effort behavior.

- **GIVEN** a job command exits immediately on launch so `set-option -w -t =rk-jobs:=restart remain-on-exit on` fails with `can't find window: restart` (or `no such window` / `can't find session`)
- **WHEN** `daemon.RunJob` executes step 5
- **THEN** it returns `started=false` and a non-nil error (mapped by `POST /api/restart` to HTTP `502`)

- **GIVEN** `set-option ... remain-on-exit on` fails with an unrelated error such as `tmux 3.1: unknown option`
- **WHEN** `daemon.RunJob` executes step 5
- **THEN** it logs a warning and returns `(target, true, nil)`

### CLI: Post-Swap Autostart Refresh

#### R7: Automatic Refresh of Stale Active Autostart in `runUpdatePostSwap`
Inside `runUpdatePostSwap` (`app/backend/cmd/xk/upgrade.go`), after re-pointing the hook launcher, HexoKit SHALL query `autostartBackendFn().Status(ctx)` under a 15-second bounded timeout (`autostartRefreshTimeout = 15 * time.Second`). When `st.IsActive() && st.Stale` is true (covering both Linux `on (boot)` and macOS `login only (not boot)`), it SHALL call `b.On(ctx, autostart.OnOptions{Now: false, NonInteractive: true})`, printing `Refreshed daemon autostart registration.` via `sink.Notef` on success. When autostart is inactive or not stale, it MUST NOT call `On`. Unsupported platforms SHALL be skipped silently; `Status()` or `On()` errors SHALL log a warning via `sink.Notef` and MUST NOT fail `--post-swap`.

- **GIVEN** `hexokit update --post-swap` runs on a host where `autostart.Status` reports `IsActive() == true` and `Stale == true`
- **WHEN** `runUpdatePostSwap` executes
- **THEN** it calls `b.On` with `OnOptions{Now: false, NonInteractive: true}` and prints `Refreshed daemon autostart registration.` to stderr chatter

- **GIVEN** `hexokit update --post-swap` runs when autostart is `off` (even if `Stale == true`) or active and `!Stale`
- **WHEN** `runUpdatePostSwap` executes
- **THEN** it does not call `b.On`

- **GIVEN** `b.Status` or `b.On` returns an error during `hexokit update --post-swap`
- **WHEN** `runUpdatePostSwap` executes
- **THEN** it prints a warning to stderr chatter and returns `nil` (exit 0) when all other legs succeed

### Non-Goals

- Modifying `cmd/xk/doctor.go`, `cmd/xk/mux.go`, `cmd/xk/upgrade_tmux.go`, `cmd/xk/agent_setup.go`, `cmd/xk/shell_init.go`, frontend code, or `configs/tmux/pinned-version.env` (owned by Wave 1 `H2` and Wave 2 `H3`).
- Adding new HTTP routes, CLI flags, or configuration keys.

### Design Decisions

#### Single-element shell-command exemption in `RunJob` pre-spawn validation
**Decision**: `defaultValidateJobExe` skips direct `argv[0]` stat/LookPath validation when `len(argv) == 1`, `argv[0]` contains whitespace or shell metacharacters, and `os.Stat(argv[0])` fails; post-spawn vanished-window detection on `remain-on-exit` still catches immediate crashes.
**Why**: `spawnCodeServerInstallJob` (`codeserver.go`) and `spawnOpenAIMCPInstallJob` (`openaimcp.go`) pass single-element shell chains (`'<exe>' ... && '<exe>' ...`) to `RunJob`, which tmux runs via `sh -c`. Naive `os.Stat(argv[0])` on any string containing `/` would break both managed install jobs.
**Rejected**: Refactoring `codeserver.go` and `openaimcp.go` (outside H1's disjoint file ownership and unnecessary when `RunJob` already documents its `sh -c` boundary); shell-lexing `argv[0]` in Go (brittle and unnecessary given post-spawn liveness verification).
*Introduced by*: 261217-h8nm-resilient-update-restart-and-autostart-refresh

#### Non-interactive autostart refresh during `--post-swap`
**Decision**: `runUpdatePostSwap` passes `autostart.OnOptions{Now: false, NonInteractive: true}` under a 15 s timeout and reuses `cmd/xk`'s existing `autostartBackendFn` seam.
**Why**: `hexokit update --post-swap` runs unattended inside `shll update` or a daemon `rk-jobs:update` pane where a `sudo` prompt would hang; `st.IsActive()` already implies lingering is enabled on Linux, so `NonInteractive: true` is safe defense-in-depth and reusing `autostartBackendFn` avoids duplicate seams.
**Rejected**: Introducing a separate `upgradeAutostartBackendFn` seam (duplicates `daemon_autostart.go`); omitting `NonInteractive: true` (risks hanging on strict polkit if lingering state races).
*Introduced by*: 261217-h8nm-resilient-update-restart-and-autostart-refresh

## Tasks

### Phase 1: Core Binary Fallbacks

- [x] T001 Implement `ResolveShll()`, `ResolveRestartHexokit(currentExe string)`, and shared `isExecutableFile` helper in `app/backend/internal/selfpath/selfpath.go`, with comprehensive unit tests in `app/backend/internal/selfpath/selfpath_test.go` <!-- R1, R2 -->

### Phase 2: Wiring & Fail-Closed Job Verification

- [x] T002 Wire `selfpath.ResolveShll` into `app/backend/internal/updatecheck/updatecheck.go` and `app/backend/api/update.go`, wire `selfpath.ResolveRestartHexokit` (via `resolveRestartHexokitFn` seam) into `app/backend/api/restart.go`, and add unit tests in `app/backend/internal/updatecheck/updatecheck_test.go`, `app/backend/api/update_test.go`, and `app/backend/api/restart_test.go` <!-- R3, R4 -->
- [x] T003 [P] Add pre-spawn `argv[0]` executable validation (`jobValidateExe` seam + single-element shell-command carve-out) and post-spawn vanished-window detection on `remain-on-exit` in `app/backend/internal/daemon/jobs.go`, with unit and scratch-socket tests in `app/backend/internal/daemon/jobs_test.go` <!-- R5, R6 -->
- [x] T004 [P] Wire `selfpath.ResolveShll` into `defaultLookShllForUpdate` and add best-effort stale active autostart refresh (`refreshStaleAutostart`, 15 s timeout, `Now: false, NonInteractive: true`) in `runUpdatePostSwap` in `app/backend/cmd/xk/upgrade.go`, updating existing `--post-swap` tests to stub `autostartBackendFn` and adding refresh/skip/error tests in `app/backend/cmd/xk/upgrade_test.go` <!-- R3, R7 -->

### Phase 3: Verification

- [x] T005 Run `just lint` and `just test-backend-race` and confirm all backend linters and race-enabled tests pass cleanly <!-- R1, R2, R3, R4, R5, R6, R7 -->

## Execution Order

- T001 blocks T002 and T004 (both import the new `selfpath` resolvers).
- T003 is independent and can run alongside T001–T004.
- T005 runs after T001–T004 complete.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `selfpath.ResolveShll()` resolves `LookPath("shll")` → `$SHLL_HOME/bin/shll` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll`, checking executable non-dir status via `os.Stat`, and wraps `exec.ErrNotFound` on total miss
- [x] A-002 R2: `selfpath.ResolveRestartHexokit(currentExe)` returns `StableFor(currentExe)` for live non-deleted executables when live, otherwise falls back through `$SHLL_HOME/bin/hexokit` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit` → `LookPath("hexokit")` (falling back to live `currentExe` if only `StableFor` is missing), and wraps `exec.ErrNotFound` on total miss
- [x] A-003 R3: `updatecheck.defaultCheck`, `api/update.go` (`lookShllFn`), and `cmd/xk/upgrade.go` (`defaultLookShllForUpdate`) use `selfpath.ResolveShll` (with `defaultLookShllForUpdate` retaining its `<shllRoot>/bin/shll` sibling check)
- [x] A-004 R4: `api/restart.go` (`handleRestart`) resolves its restart binary through `resolveRestartHexokitFn` (defaulting to `selfpath.ResolveRestartHexokit`) and responds `502` on resolution failure
- [x] A-005 R5: `daemon.RunJob` validates `argv[0]` before spawning tmux windows/sessions (with the single-element shell-command carve-out for `codeserver.go`/`openaimcp.go`) and returns an error on missing/non-executable `argv[0]`
- [x] A-006 R6: `daemon.RunJob` returns `(target, false, err)` when `set-option ... remain-on-exit on` fails with a vanished window/session error, while keeping non-liveness option errors warn-only
- [x] A-007 R7: `runUpdatePostSwap` queries `autostartBackendFn().Status` under a 15 s timeout and calls `On(Now: false, NonInteractive: true)` only when `st.IsActive() && st.Stale`, logging `Refreshed daemon autostart registration.` on success and warning non-fatally on error

### Behavioral Correctness

- [x] A-008 R4: `POST /api/restart` recovers automatically to `~/.local/share/shll/bin/hexokit` when `resolveSelfPathFn` returns a deleted Homebrew Cellar path, and returns `502` when `RunJob` fails due to a missing binary or vanished window
- [x] A-009 R3: `updatecheck.defaultCheck` finds `shll` via `$SHLL_HOME` / `$XDG_DATA_HOME` fallback when `PATH` has no `shll` and preserves `"shll not found on PATH"` in its missing-binary error

### Scenario Coverage

- [x] A-010 R1: Unit tests in `app/backend/internal/selfpath/selfpath_test.go` exercise every rung and skip condition (directory, non-executable file) of `ResolveShll` and `ResolveRestartHexokit` (including `" (deleted)"` suffix and vanished Cellar keg)
- [x] A-011 R5: Unit and scratch-socket tests in `app/backend/internal/daemon/jobs_test.go` cover missing/non-executable `argv[0]`, single-element shell chain acceptance, vanished-window `remain-on-exit` failure, and non-liveness warn-only preservation
- [x] A-012 R7: Unit tests in `app/backend/cmd/xk/upgrade_test.go` cover stale active autostart refresh (Linux and macOS active states), inactive/non-stale skip, and non-fatal `Status`/`On` error handling without touching the host's real service manager

### Edge Cases & Error Handling

- [x] A-013 R2: `ResolveRestartHexokit` handles `" (deleted)"` suffixes, dangling `StableFor` symlinks when `currentExe` is still live, and directories/non-executable files in fallback locations without false positives
- [x] A-014 R7: `runUpdatePostSwap` skips silently when `autostartBackendFn()` reports an unsupported platform and never leaks host service-manager calls in existing `TestUpdate_PostSwap_*` tests

### Code Quality

- [x] A-015 Pattern consistency: New helpers, seams, and tests follow existing package conventions (`selfpath`, `updatecheck`, `api`, `daemon`, `cmd/xk`) and stay strictly within H1's disjoint file ownership
- [x] A-016 No unnecessary duplication: Shared `isExecutableFile` / `shllBinCandidates` helpers avoid duplicated `SHLL_HOME` / XDG path logic in `selfpath`, and `upgrade.go` reuses `autostartBackendFn` from `daemon_autostart.go`
- [x] A-017 Go subprocess and timeout discipline: No shell strings in `exec.CommandContext`; `refreshStaleAutostart` bounds its context with a 15 s timeout (`autostartRefreshTimeout`)
- [x] A-018 Lint and race-free test suite: `just lint` and `just test-backend-race` pass with zero failures

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Single-element shell-command strings in `RunJob` (`len(argv) == 1` with whitespace/shell metacharacters where `os.Stat(argv[0])` fails) bypass pre-spawn `argv[0]` stat/LookPath validation. | Required by existing `codeserver.go` and `openaimcp.go` callers that pass `'<exe>' install && '<exe>' start` chains; post-spawn vanished-window check still guards immediate crashes. | S:90 R:85 A:95 D:90 |
| 2 | Certain | `runUpdatePostSwap` passes `NonInteractive: true` alongside `Now: false` to `autostart.Backend.On` and reuses `autostartBackendFn` from `daemon_autostart.go`. | Prevents any possibility of hanging on a sudo prompt inside unattended/job-window `--post-swap` runs while keeping zero duplicate seams. | S:95 R:90 A:95 D:90 |

2 assumptions (2 certain, 0 confident, 0 tentative).
