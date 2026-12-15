# Intake: Fix Upgrade Hook Launcher Window

**Change**: 261215-plox-fix-upgrade-hook-launcher-window
**Created**: 2026-12-15

## Origin

> Investigate and fix why xk mux send refused with "agent is active" on a freshly spawned pi agent pane (%72 in /home/sahil/code/sahil87/shll.worktrees/fleet-quail) even after the agent finished its turn ("Ready to discuss. What would you like to explore?" with an empty composer). Also check why xk mux await %72 --timeout 120 returned running immediately instead of waiting for idle.

Initiated as a one-shot `/fab-new` bug investigation and fix following an operator session where spawning a `pi` pane (`%72`, preset `discuss`) left `@rk_pane_agent_state` stuck on `active` for 3+ minutes after the turn finished, blocking `xk mux send` and causing `xk mux await` to time out with `running`.

### Forensic Root-Cause Findings

Verified directly from the session transcripts (`pi:01a27aed-f9bb-72d2-a5fd-e1d8f26027b8` on `%72`, operator session `pi:01a27480-c0da-7425-955b-9e1c12ec1a4d`), `~/.local/state/hexokit/logs/update.log`, and filesystem timestamps:

1. **Why `@rk_pane_agent_state` stayed `"active"` on `%72` after turn completion (the primary bug)**:
   - `18:19:05Z`: `xk riff` spawned `%72` (`pi`, PID `2356857`) with `/skill:fab-discuss`. Its last `active` write landed at `18:19:21Z` (last tool execution).
   - `18:19:27.928Z`: `%72` completed its turn (`stopReason: "stop"`, `"Ready to discuss. What would you like to explore?"`), and `pi` emitted `agent_settled` → `/home/sahil/.pi/agent/extensions/gig-hexokit.js` spawned `/home/sahil/.local/share/rk/bin/run-kit agent hook --agent pi ... idle`.
   - At that exact instant (`~18:19:26–28Z`), `shll update` → `xk update` (`v3.41.2 → v3.41.3`) was running `brew upgrade sahil87/tap/hexokit` (corroborated by `update.log` and `stat ~/.local/state/hexokit/desktop/3.41.3` Birth `18:19:33.724Z`).
   - `app/backend/cmd/xk/upgrade.go` ran `brew upgrade sahil87/tap/hexokit` **without** `HOMEBREW_NO_INSTALL_CLEANUP=1`, so Homebrew's inline `==> Cleanup` deleted `/home/linuxbrew/.linuxbrew/Cellar/hexokit/3.41.2/bin/hexokit` **before** `brew upgrade` exited — and several seconds before `daemon.Restart` shut down the old daemon, started the new `xk serve`, and executed `repointLauncher(true)` (`app/backend/cmd/xk/serve.go`).
   - Because `261207-nwno-hooks-through-gig-events` replaced the two-path `launcher || stable` shell chain with gig's single-argv `<launcher>` invocation (`~/.local/share/rk/bin/run-kit`), `~/.local/share/rk/bin/run-kit` was a **dangling symlink (`ENOENT`)** during that entire cleanup→daemon-restart window.
   - The `idle` hook spawn failed with `ENOENT` (silently swallowed by `child.on("error", () => {})` per the never-fail contract), stranding `@rk_pane_agent_state = active:<18:19:21>:2356857` while PID `2356857` remained live. Subsequent turns on `%72` (after `run-kit` was re-pointed) transitioned to `idle` normally.

2. **Why `xk mux await %72 --timeout 120` returned `running`**:
   - The operator transcript shows `xk mux await %72 --timeout 60` ran from `18:19:20.421Z` to `18:20:20.526Z` (`durationMs: 60103`) and `xk mux await %72 --timeout 120` ran from `18:20:25.509Z` to `18:22:25.706Z` (`durationMs: 120195`).
   - `xk mux await` did **not** return immediately — it polled `@rk_pane_agent_state` every 2 seconds for the full 120 seconds and timed out with `running` solely because `@rk_pane_agent_state` never left `active`.
   - However, inspecting `xk mux await --help` (invoked during the same incident at `18:20:23Z`) revealed a real CLI help bug: `mux_await.go` and `mux_send.go` wrap `` `running` `` in backticks inside the `--timeout` flag usage string, which `spf13/pflag`'s `UnquoteUsage` interprets as the flag's type placeholder — rendering `--timeout running` instead of `--timeout int`.

## Why

1. **Pain point**: Every `xk update` (and `shll update` / web one-click update, which delegate to `xk update`) currently creates a multi-second window where `~/.local/share/rk/bin/run-kit` is a dangling symlink pointing at a deleted Homebrew Cellar keg. Any agent across the entire machine (Claude, Codex, Pi, OpenCode, Copilot, Kimi, agy) that fires an `idle` or `waiting` hook during that window silently loses the write.
2. **Consequence of not fixing**: Per `docs/specs/agent-state.md`, a lost `idle` write on a live agent is unrecoverable until the agent runs another turn — its PID stays alive, so the PID-liveness reconciler trusts the stale `active` stamp forever. `xk mux send` refuses to message the idle agent, `xk mux await` burns its entire timeout and reports `running`, and the dashboard/operator treat the finished agent as perpetually busy.
3. **Why this approach over alternatives**:
   - Keeping `~/.local/share/rk/bin/run-kit` as an rk-owned **symlink** preserves the existing ownership contract across `internal/selfpath`, `cmd/xk/agent_setup.go`, and `cmd/xk/serve.go` (a regular file there is treated as user-owned/foreign and never touched) and avoids adding an extra `/bin/sh` hop to `agentHookAncestorHops` (5).
   - Suppressing Homebrew's inline cleanup (`HOMEBREW_NO_INSTALL_CLEANUP=1`) during `brew upgrade`, atomically re-pointing `~/.local/share/rk/bin/run-kit` to the newly linked Cellar binary immediately after `brew upgrade` succeeds, and only then running best-effort `brew cleanup sahil87/tap/hexokit` eliminates 100% of the dangling-launcher window during `xk update` / `shll update` with zero hook-line churn and zero cross-repo `gig` changes.
   - Fixing the backticked `` `running` `` in `--timeout`'s flag description in `mux_await.go` and `mux_send.go` eliminates the misleading `--timeout running` type hint in `--help` and `help-dump`.

## What Changes

### 1. Zero-window launcher re-point during `xk update` (`app/backend/cmd/xk/upgrade.go` & `app/backend/cmd/xk/serve.go`)

- **Suppress inline cleanup on `brew upgrade`**:
  - In `newBrewCmd(ctx, args...)` (`app/backend/cmd/xk/upgrade.go`), when `len(args) > 0 && args[0] == "upgrade"`, configure `cmd.Env` from `os.Environ()` with `HOMEBREW_NO_INSTALL_CLEANUP=1` (replacing any pre-existing `HOMEBREW_NO_INSTALL_CLEANUP=` entry so an ambient `0` cannot re-enable inline cleanup).
  - Keep existing graceful cancellation (`SIGTERM` + `brewCancelGrace`) for mutating subcommands (`update`, `upgrade`, and `cleanup` as well if appropriate, or keep `cleanup` bounded by its own `brewCleanupTimeout` constant — e.g., `5 * time.Minute` — with `SIGTERM` + `brewCancelGrace`).
  - In `runBrewFn`, route `cleanup` output through `brewStreams(quiet)` (streaming `stdout` + `stderr` when non-quiet, suppressing chatter and buffering `stderr` under `--quiet`, matching `upgrade`).

- **Shared launcher re-point helper**:
  - Extract the core ownership-checked atomic re-point logic currently in `repointLauncher(brewDaemon bool)` (`app/backend/cmd/xk/serve.go`) into a shared helper (e.g., `repointLauncherTo(target string) launcherRepointOutcome` or `repointLauncherTarget(target string) (safeToCleanup bool, err error)`), keeping `serve.go`'s `repointLauncher(brewDaemon bool)` calling it with `serveResolveSelf()` and preserving all existing `serve_launcher_test.go` seams (`serveLauncherPath`, `serveResolveSelf`, `serveLstat`, `serveReadlink`, `serveReplaceSymlink`).
  - Exact ownership rules (unchanged):
    - Absent launcher (`os.IsNotExist`): leave absent — safe to clean up old keg.
    - Non-symlink (`info.Mode()&os.ModeSymlink == 0`): foreign, leave untouched — safe to clean up old keg.
    - Symlink already pointing to `target`: no-op — safe to clean up old keg.
    - Symlink pointing elsewhere: atomically swap via `selfpath.ReplaceSymlink(target, launcher)` — safe to clean up old keg only if `ReplaceSymlink` succeeds (or the existing link did not point at the old keg being cleaned up).

- **Upgrade-leg sequence in `runUpdateCLILeg` (`app/backend/cmd/xk/upgrade.go`)**:
  1. `brew update --quiet` (unless `--skip-brew-update`)
  2. `brew info --json=v2 sahil87/tap/hexokit` → version check
  3. `brew upgrade sahil87/tap/hexokit` (runs with `HOMEBREW_NO_INSTALL_CLEANUP=1` so the old Cellar keg stays live while `~/.local/share/rk/bin/run-kit` still points to it)
  4. `sink.Dataf("Updated to v%s.\n", latest)`
  5. Derive `brewBinPath := selfpath.StableFor(resolved)` and resolve the newly linked Cellar binary via a testable seam (`evalSymlinksFn = filepath.EvalSymlinks`):
     - Re-point the rk-owned launcher symlink **immediately** to the resolved new Cellar path (before cleanup and before daemon restart).
     - **Safety invariant**: if an rk-owned launcher symlink exists and currently points at the old keg (`resolved`), and resolving `brewBinPath` or `ReplaceSymlink` fails, log a warning via `sink.Notef` and **skip `brew cleanup`** so `xk update` never deletes a Cellar binary that `~/.local/share/rk/bin/run-kit` still targets.
  6. When safe to clean up, run best-effort `runBrewFn(cleanupCtx, "cleanup", selfpath.BrewFormula)`. A cleanup failure logs a warning via `sink.Notef` and **never fails `xk update`** (the CLI upgrade itself succeeded).
  7. Restart daemon via `restartDaemonFn(brewBinPath)` (unchanged; `xk serve`'s `repointLauncher(true)` remains as the recovery path for manual `brew upgrade hexokit`).

- **Test updates & new unit tests (`app/backend/cmd/xk/upgrade_test.go`, `app/backend/cmd/xk/serve_launcher_test.go`)**:
  - Pin that `newBrewCmd(ctx, "upgrade", ...)` sets `HOMEBREW_NO_INSTALL_CLEANUP=1` (including overriding an ambient `HOMEBREW_NO_INSTALL_CLEANUP=0`) while `info` / `update` / `cleanup` do not set it.
  - Pin the exact ordering during `runUpdateCLILeg`: `upgrade` → atomic launcher re-point to new Cellar binary → `cleanup` → `restartDaemonFn`.
  - Pin the safety invariant: if launcher re-point fails while the launcher still points at the old keg, `brew cleanup` is skipped and `xk update` still warns and restarts the daemon.
  - Pin that a `brew cleanup` failure warns on chatter and does NOT fail `xk update`.
  - Pin that when the launcher is absent or a foreign regular file, it is untouched and `brew cleanup` still runs.
  - Update existing `TestUpdate_BrewCallsTargetHexokitFormula` (and any other exact-brew-call assertions in `upgrade_test.go`) to account for the trailing `{"cleanup", "sahil87/tap/hexokit"}` call.

### 2. Fix `--timeout` type placeholder in `xk mux await --help` and `xk mux send --help`

- In `app/backend/cmd/xk/mux_await.go`:
  - Change `--timeout` usage string from `` "Seconds before reporting `running` (0 = wait indefinitely)" `` to `"Seconds before reporting running (0 = wait indefinitely)"`.
- In `app/backend/cmd/xk/mux_send.go`:
  - Change `--timeout` usage string from `` "Seconds the --await phase may run before reporting `running` (0 = indefinite)" `` to `"Seconds the --await phase may run before reporting running (0 = indefinite)"`.
- Add/update a unit test (in `mux_await_test.go` / `mux_send_test.go` or `help_dump_test.go`) asserting that neither `mux await` nor `mux send` renders `--timeout running` in its usage string (both render `--timeout int`).

### 3. Spec & CLI Demo Evidence

- Update `docs/specs/agent-state.md` (§ Writer Rules #4) to document that `xk update` suppresses Homebrew's inline cleanup (`HOMEBREW_NO_INSTALL_CLEANUP=1`), atomically re-points `~/.local/share/rk/bin/run-kit` to the newly linked Cellar binary immediately after `brew upgrade`, and only then runs `brew cleanup` — leaving zero dangling window during `xk update` / `shll update`, with `xk serve`'s start-time re-point remaining as the recovery path for manual `brew upgrade`.
- Add/run a CLI demo (`app/backend/tests/demo/`) per Constitution § PR Evidence for the visible CLI help output change (`xk mux await --help` / `xk mux send --help` `--timeout int` fix) and/or unit-verified upgrade behavior.

## Affected Memory

- `hexokit/agent-state`: (modify) Update launcher upgrade-window lifecycle and Design Decision ("The hook line execs one executable") to reflect `xk update`'s pre-cleanup atomic launcher re-point (`HOMEBREW_NO_INSTALL_CLEANUP=1` → re-point → `brew cleanup` → daemon restart).
- `hexokit/architecture/cli`: (modify) Update the `update` row in CLI Subcommands to document `HOMEBREW_NO_INSTALL_CLEANUP=1` on `brew upgrade`, immediate atomic launcher re-point before best-effort `brew cleanup`, and the safety guard skipping cleanup if re-point fails.
- `hexokit/architecture/backend-packages`: (modify) Update the `internal/selfpath` launcher note where it describes when the launcher is re-pointed across Homebrew cleanup.

## Impact

- **Backend CLI**: `app/backend/cmd/xk/upgrade.go`, `app/backend/cmd/xk/serve.go`, `app/backend/cmd/xk/mux_await.go`, `app/backend/cmd/xk/mux_send.go`, plus unit tests in `upgrade_test.go`, `serve_launcher_test.go`, `mux_await_test.go`, `mux_send_test.go`, and `help_dump_test.go`.
- **Specs & Memory**: `docs/specs/agent-state.md`, `docs/memory/hexokit/agent-state.md`, `docs/memory/hexokit/architecture/cli.md`, `docs/memory/hexokit/architecture/backend-packages.md`.
- **No changes required to**: `gig`, installed hook lines (`--hook-format` stays `1`, no `xk agent setup` re-run or agent restarts needed), `xk mux await` polling/timeout logic (verified working as designed), frontend, or desktop shell.

## Open Questions

None — root cause was verified directly from session transcripts, `update.log`, and filesystem timestamps.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep `~/.local/share/rk/bin/run-kit` as an rk-owned symlink and close the upgrade dangling window in `xk update` (`HOMEBREW_NO_INSTALL_CLEANUP=1` → atomic re-point → `brew cleanup` → daemon restart) | Forensic evidence proved the lost `idle` write on `%72` occurred during `brew upgrade`'s inline cleanup before daemon restart; symlink-only ownership is enforced across `selfpath`, `agent_setup`, and `serve`, and a script wrapper would break foreign-file detection and add an ancestor-walk hop. | S:85 R:85 A:90 D:85 |
| 2 | Certain | Make post-repoint `brew cleanup` best-effort (warn, never fail `xk update`) and skip cleanup if an rk-owned launcher symlink could not be re-pointed away from the old keg | Preserves `xk update`'s exit contract once the upgrade succeeds and guarantees we never delete a Cellar binary that `~/.local/share/rk/bin/run-kit` still targets. | S:75 R:90 A:85 D:85 |
| 3 | Certain | Keep `xk mux await` observer/timeout behavior unchanged and fix only the `--timeout running` pflag backtick bug in `mux_await.go` and `mux_send.go` | Operator transcript timestamps confirmed `xk mux await %72 --timeout 120` ran the full 120,195 ms and timed out solely due to the stranded `active` state; `--timeout running` in `--help` was a real pflag bug observed during the same incident. | S:85 R:95 A:90 D:90 |
| 4 | Confident | Accept that a manual `brew upgrade hexokit` run outside `xk update` continues to recover on the next `xk serve` start rather than adding a watcher or altering `gig`'s single-argv hook contract | `xk update`, `shll update`, and the web Update button all route through `cmd/xk/upgrade.go`; Constitution II/III/IV discourage background watchers and cross-repo hook churn. | S:65 R:85 A:80 D:75 |

4 assumptions (3 certain, 1 confident, 0 tentative, 0 unresolved).
