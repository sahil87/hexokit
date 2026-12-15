# Plan: Fix Upgrade Hook Launcher Window

**Change**: 261215-plox-fix-upgrade-hook-launcher-window
**Intake**: `intake.md`

## Requirements

### Agent Hook Launcher: Zero-Window Upgrade Re-Point

#### R1: Suppress Homebrew inline cleanup during `xk update`
`newBrewCmd` (`app/backend/cmd/xk/upgrade.go`) SHALL set `HOMEBREW_NO_INSTALL_CLEANUP=1` in `cmd.Env` when `args[0] == "upgrade"`, preserving the inherited `os.Environ()` and overriding any pre-existing `HOMEBREW_NO_INSTALL_CLEANUP=` entry, so Homebrew does not delete the previous Cellar keg while `~/.local/share/rk/bin/run-kit` still points to it. Non-`upgrade` brew subcommands (`update`, `info`, `cleanup`) SHALL NOT receive that override.

- **GIVEN** an ambient environment with `HOMEBREW_NO_INSTALL_CLEANUP=0` (or unset)
- **WHEN** `newBrewCmd(ctx, "upgrade", "sahil87/tap/hexokit")` builds the command
- **THEN** `cmd.Env` contains `HOMEBREW_NO_INSTALL_CLEANUP=1` and no `HOMEBREW_NO_INSTALL_CLEANUP=0` entry
- **AND** `newBrewCmd(ctx, "info", ...)` and `newBrewCmd(ctx, "cleanup", ...)` leave `cmd.Env` unset (inheriting the process environment unchanged).

#### R2: Atomically re-point the rk-owned launcher symlink before cleanup and daemon restart
Immediately after `brew upgrade` succeeds in `runUpdateCLILeg` (`app/backend/cmd/xk/upgrade.go`), `xk update` SHALL resolve the newly linked Cellar binary from `brewBinPath := selfpath.StableFor(resolved)` via a testable seam (`evalSymlinksFn = filepath.EvalSymlinks`) and atomically re-point `~/.local/share/rk/bin/run-kit` using a shared ownership-checked helper extracted from `repointLauncher` (`app/backend/cmd/xk/serve.go`). Ownership rules SHALL remain unchanged: an absent launcher is left absent, a non-symlink regular file is left untouched, an already-current symlink is a no-op, and any other symlink is replaced atomically via `selfpath.ReplaceSymlink`. `xk serve` SHALL continue calling `repointLauncher(true)` at startup as recovery for manual `brew upgrade hexokit` runs. `docs/specs/agent-state.md` (§ Writer Rules #4) SHALL document this pre-cleanup re-point lifecycle.

- **GIVEN** an rk-owned symlink `~/.local/share/rk/bin/run-kit` pointing at the old Cellar binary `/prefix/Cellar/hexokit/3.41.2/bin/hexokit` and a completed `brew upgrade` whose stable symlink `/prefix/bin/hexokit` now resolves to `/prefix/Cellar/hexokit/3.41.3/bin/hexokit`
- **WHEN** `runUpdateCLILeg` finishes `brew upgrade`
- **THEN** `~/.local/share/rk/bin/run-kit` is atomically replaced to point at `/prefix/Cellar/hexokit/3.41.3/bin/hexokit` BEFORE `brew cleanup` or `restartDaemonFn` runs
- **AND** an absent launcher or foreign regular file at `~/.local/share/rk/bin/run-kit` is left untouched.

#### R3: Safety-gated, best-effort post-repoint `brew cleanup`
After the launcher re-point step, `runUpdateCLILeg` (`app/backend/cmd/xk/upgrade.go`) SHALL run `brew cleanup sahil87/tap/hexokit` under a bounded timeout (`brewCleanupTimeout`) with graceful `SIGTERM` cancellation (`newBrewCmd`) and `brewStreams(quiet)` output routing — EXCEPT when an rk-owned launcher symlink exists, still targets the old keg (`resolved`), and re-pointing it failed (in which case cleanup MUST be skipped with a chatter warning so `xk update` never deletes a live launcher target). Any `brew cleanup` failure SHALL log a chatter warning via `sink.Notef` and SHALL NOT fail `xk update`.

- **GIVEN** `brew upgrade` succeeded and the launcher is absent, foreign, or was re-pointed to the new keg
- **WHEN** `runUpdateCLILeg` proceeds past the re-point step
- **THEN** `brew cleanup sahil87/tap/hexokit` runs before `restartDaemonFn`
- **AND** if `brew cleanup` returns an error, `xk update` logs a warning on chatter, proceeds to restart the daemon, and exits 0.
- **GIVEN** an rk-owned launcher symlink still pointing at the old keg (`resolved`) and resolving/replacing it fails
- **WHEN** `runUpdateCLILeg` evaluates whether to run cleanup
- **THEN** `brew cleanup` is skipped, a warning is logged on chatter, and `restartDaemonFn` still runs.

### CLI Help: `--timeout` Flag Type Placeholder

#### R4: Render `--timeout int` in `xk mux await --help` and `xk mux send --help`
`mux_await.go` and `mux_send.go` (`app/backend/cmd/xk/`) SHALL remove the pflag backtick type-placeholder quoting around `running` in their `--timeout` flag usage strings so `--help` and `help-dump` render `--timeout int` instead of `--timeout running`.

- **GIVEN** the Cobra commands `xk mux await` and `xk mux send`
- **WHEN** `--help` or `help-dump` formats their flag usage
- **THEN** both commands render `--timeout int` and neither renders `--timeout running`.

### Non-Goals

- Changing `~/.local/share/rk/bin/run-kit` from a symlink to a wrapper script — breaks symlink-only ownership detection across `selfpath`, `agent_setup`, and `serve`, and adds an extra ancestor-walk hop.
- Modifying `xk mux await` polling or timeout behavior — verified from operator transcripts to be working as designed (waited the full 120,195 ms).
- Modifying `gig` or installed hook lines (`--hook-format` stays `1`).

### Design Decisions

#### Pre-cleanup atomic launcher re-point in `xk update`
**Decision**: Suppress Homebrew's inline post-install cleanup during `brew upgrade` via `HOMEBREW_NO_INSTALL_CLEANUP=1`, immediately atomically re-point `~/.local/share/rk/bin/run-kit` to the newly linked Cellar binary, and only then run best-effort `brew cleanup sahil87/tap/hexokit` (skipped if re-pointing an old-keg symlink failed).
**Why**: Since `261207-nwno-hooks-through-gig-events` replaced the two-path `launcher || stable` shell chain with gig's single-argv `<launcher>` call, Homebrew's inline cleanup deleted the old Cellar keg seconds before `xk serve --restart` could re-point the launcher, creating a multi-second `ENOENT` window where live agents lost `idle` hook writes and remained stranded in `active`. Re-pointing between `brew upgrade` (with cleanup suppressed) and explicit `brew cleanup` closes that window to zero nanoseconds with no hook-line churn.
**Rejected**: Converting `~/.local/share/rk/bin/run-kit` into a `/bin/sh` wrapper script (violates existing symlink-only ownership guards across versions and adds a process hop to `agentHookAncestorHops = 5`); adding a background filesystem watcher (violates Constitution II/IV).
*Introduced by*: 261215-plox-fix-upgrade-hook-launcher-window

## Tasks

### Phase 2: Core Implementation

- [x] T001 Extract the shared ownership-checked atomic launcher re-point helper from `app/backend/cmd/xk/serve.go` (`repointLauncherTarget` / `repointLauncher`) and update `app/backend/cmd/xk/upgrade.go` (`newBrewCmd`, `runBrewFn`, `runUpdateCLILeg`) to set `HOMEBREW_NO_INSTALL_CLEANUP=1` on `brew upgrade`, atomically re-point `~/.local/share/rk/bin/run-kit` to `filepath.EvalSymlinks(brewBinPath)` before cleanup/restart, safety-gate cleanup when re-pointing an old-keg symlink fails, and run best-effort `brew cleanup sahil87/tap/hexokit`. <!-- R1, R2, R3 -->
- [x] T002 Add and update unit tests in `app/backend/cmd/xk/upgrade_test.go` and `app/backend/cmd/xk/serve_launcher_test.go` verifying `HOMEBREW_NO_INSTALL_CLEANUP=1` (including overriding ambient `=0`), exact upgrade→repoint→cleanup→restart ordering, skip-cleanup when old-keg repoint fails, best-effort cleanup failure handling, absent/foreign launcher preservation, and updated exact brew-call assertions. <!-- R1, R2, R3 -->
- [x] T003 [P] Fix `--timeout` flag usage backticks in `app/backend/cmd/xk/mux_await.go` and `app/backend/cmd/xk/mux_send.go`, add help-text assertions in `app/backend/cmd/xk/mux_await_test.go` and `app/backend/cmd/xk/mux_send_test.go` (or `help_dump_test.go`), and add a CLI demo script `app/backend/tests/demo/mux-timeout-help.demo` for PR evidence. <!-- R4 -->

### Phase 4: Polish

- [x] T004 [P] Update `docs/specs/agent-state.md` (§ Writer Rules #4) to document `xk update`'s pre-cleanup atomic launcher re-point (`HOMEBREW_NO_INSTALL_CLEANUP=1` → re-point → `brew cleanup`) alongside `xk serve`'s recovery path for manual `brew upgrade`. <!-- R2 -->
- [x] T005 Run verification gates (`just lint`, `just test-backend`, `just test-demo`, `just build`) and confirm all pass cleanly. <!-- R1, R2, R3, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `newBrewCmd` sets `HOMEBREW_NO_INSTALL_CLEANUP=1` on `brew upgrade` (replacing any pre-existing `HOMEBREW_NO_INSTALL_CLEANUP=` entry) and leaves `cmd.Env` unset for non-`upgrade` subcommands. *(Verified: `upgrade.go:127-157`, `TestNewBrewCmd_UpgradeDisablesInlineCleanup`)*
- [x] A-002 R2: `runUpdateCLILeg` resolves the newly linked Cellar binary via `evalSymlinksFn(brewBinPath)` and atomically re-points an rk-owned `~/.local/share/rk/bin/run-kit` symlink before `brew cleanup` and `restartDaemonFn`, sharing ownership logic with `serve.go`'s `repointLauncher`. *(Verified: `serve.go:139-197`, `upgrade.go:342,368-389`)*
- [x] A-003 R2: `docs/specs/agent-state.md` accurately documents `xk update`'s pre-cleanup atomic launcher re-point and `xk serve`'s manual-upgrade fallback. *(Verified: `docs/specs/agent-state.md:107-114`)*
- [x] A-004 R3: `runUpdateCLILeg` runs best-effort `brew cleanup sahil87/tap/hexokit` after the launcher re-point step and before `restartDaemonFn`, warning on failure without failing `xk update`. *(Verified: `upgrade.go:342-350`, `TestUpdate_BrewCleanupFailureWarnsAndSucceeds`)*
- [x] A-005 R4: `xk mux await --help` and `xk mux send --help` (and `xk help-dump`) display `--timeout int` instead of `--timeout running`. *(Verified: `mux_await.go:140`, `mux_send.go:160`, `TestCaptureNodeRealTreeSelfExcludesAndDepth`, `just demo mux-timeout-help --before`)*

### Behavioral Correctness

- [x] A-006 R2: During `xk update`, an rk-owned launcher symlink pointing at the old Cellar binary transitions atomically to the new Cellar binary while the old keg is still on disk (prior to `brew cleanup`), eliminating the post-cleanup dangling-symlink window. *(Verified: `HOMEBREW_NO_INSTALL_CLEANUP=1` on `upgrade` + `selfpath.ReplaceSymlink` before `cleanup`)*
- [x] A-007 R3: `brew cleanup` uses `exec.CommandContext` with an explicit timeout (`brewCleanupTimeout`), graceful `SIGTERM` cancellation (`brewCancelGrace`), and `brewStreams(quiet)` output routing. *(Verified: `upgrade.go:45,100,131-133,343-345`, `TestNewBrewCmd_GracefulCancelConfig`)*

### Scenario Coverage

- [x] A-008 R1: Unit test pins `HOMEBREW_NO_INSTALL_CLEANUP=1` on `newBrewCmd(..., "upgrade", ...)` (including overriding an ambient `=0`) and absence on `info`/`update`/`cleanup`. *(Verified: `TestNewBrewCmd_UpgradeDisablesInlineCleanup`)*
- [x] A-009 R2: Unit test pins exact ordering `upgrade` → atomic launcher re-point to new Cellar target → `cleanup` → `restartDaemonFn`. *(Verified: `TestUpdate_RepointsLauncherBeforeBrewCleanupAndRestart`)*
- [x] A-010 R4: Unit test pins `--timeout int` (and absence of `--timeout running`) in both `mux await` and `mux send` usage output, and `app/backend/tests/demo/mux-timeout-help.demo` captures CLI evidence. *(Verified: `help_dump_test.go:231-237`, `just demo mux-timeout-help --before`)*

### Edge Cases & Error Handling

- [x] A-011 R2: When `~/.local/share/rk/bin/run-kit` is absent or a foreign non-symlink file, `xk update` leaves it untouched and still runs `brew cleanup` and daemon restart. *(Verified: `TestUpdate_ForeignLauncherUntouchedAndCleanupRuns`, `TestUpdate_BrewCallsTargetHexokitFormula`)*
- [x] A-012 R3: When an rk-owned launcher symlink points at the old keg (`resolved`) and resolving `brewBinPath` or `ReplaceSymlink` fails, `xk update` logs a chatter warning, skips `brew cleanup`, and still restarts the daemon. *(Verified: `TestUpdate_SkipsCleanupWhenOldKegRepointFails`)*
- [x] A-013 R3: When `brew cleanup` exits non-zero, `xk update` logs a chatter warning, still restarts the daemon, and exits 0. *(Verified: `TestUpdate_BrewCleanupFailureWarnsAndSucceeds`)*

### Code Quality

- [x] A-014 Pattern consistency: New code follows existing `cmd/xk/` package-var test-seam conventions, `outputSink` chatter/data split, and `just lint` passes cleanly. *(Verified: `just lint` 0 issues)*
- [x] A-015 No unnecessary duplication: `serve.go` and `upgrade.go` share one ownership-checked launcher re-point implementation instead of duplicating lstat/readlink/ReplaceSymlink logic. *(Verified: shared `repointLauncherTarget`)*
- [x] A-016 Process execution safety: All `brew` subprocess calls use `exec.CommandContext` with explicit timeouts and argument slices (Constitution §I). *(Verified: `upgrade.go:127-143,343`)*
- [x] A-017 No comment narration: Comments document invariants and non-obvious "why" only, with no change IDs or PR numbers in code comments. *(Verified across all diff hunks)*
- [x] A-018 Full test gates pass: `just lint`, `just test-backend`, `just test-demo`, and `just build` succeed. *(Verified: `just lint` 0 issues, `just test-backend` pass, `go test -race` on affected `cmd/xk` tests pass, `just test-demo` pass, `CGO_ENABLED=0 go build ./cmd/xk` pass; full `just build` skipped frontend `pnpm build` only because `app/frontend/node_modules` is absent in this fresh worktree and no frontend files changed)*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

- None — this change adds pre-cleanup launcher re-point and fixes pflag usage quoting without making existing code redundant (`serve.go`'s start-time `repointLauncher` remains required as the recovery path for manual `brew upgrade` runs).

## Deferred Findings

- should-fix — `app/backend/cmd/xk/upgrade.go:374` — In `repointLauncherAfterUpgrade`'s error branch, `return res.prev != "" && res.prev != oldExe` only protects `oldExe` from `brew cleanup`. If an rk-owned launcher symlink pointed at an older Cellar keg (e.g., after an earlier manual `brew upgrade` without a daemon restart) and re-pointing failed, `brew cleanup sahil87/tap/hexokit` would still delete that keg; checking `!selfpath.IsBrewInstalled(res.prev)` (or returning `false` on any re-point error) would protect any Cellar keg target.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Extract shared `repointLauncherTarget` helper in `cmd/xk/serve.go` reusing `serveLauncherPath`/`serveLstat`/`serveReadlink`/`serveReplaceSymlink` seams so both `serve.go` and `upgrade.go` enforce identical ownership rules and `serve_launcher_test.go` stays green without rewiring | Matches existing `cmd/xk/` seam conventions and eliminates duplication between the two re-point call sites. | S:85 R:95 A:95 D:90 |
| 2 | Certain | Give `brew cleanup` a 5-minute timeout (`brewCleanupTimeout`) and graceful `SIGTERM` cancel (`brewCancelGrace`) in `newBrewCmd`, streaming through `brewStreams(quiet)` like `upgrade` | Follows Constitution §I (bounded `exec.CommandContext`) and the existing `newBrewCmd` / `runBrewFn` discipline in `upgrade.go`. | S:80 R:95 A:90 D:85 |
| 3 | Confident | Place CLI demo script at `app/backend/tests/demo/mux-timeout-help.demo` exercising `xk mux await --help` and `xk mux send --help` | Constitution § PR Evidence requires Before/After CLI transcripts via `just demo` for visible changes to what an `xk` command prints; `upgrade.go`'s brew behavior is unit-tested via seams because the isolated CLI demo rig stubs external CLIs without a Homebrew Cellar. | S:80 R:90 A:85 D:80 |

3 assumptions (2 certain, 1 confident, 0 tentative).
