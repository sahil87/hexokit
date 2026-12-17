# Intake: Resilient Update/Restart Binary Fallbacks, Honest RunJob, and Post-Swap Autostart Refresh

**Change**: 261217-h8nm-resilient-update-restart-and-autostart-refresh
**Created**: 2026-12-17

## Origin

> Execute step H1 (selfpath.ResolveShll() and selfpath.ResolveRestartHexokit() fallbacks; honest executable + liveness check in daemon.RunJob; auto-refresh stale active autostart in runUpdatePostSwap) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

Initiated as Wave 1 step **H1** of the cross-repo plan `fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md` (derived from a live `v3.43.4` → `v4.0.5` upgrade walkthrough on `dev-ws-sahil-03`). All design decisions in the plan's **Decisions Already Taken** table and **Operator Execution Rules** are locked and bind this change.

**Disjoint file ownership (Wave 1 parallel safety)**: H1 owns `app/backend/internal/selfpath/`, `app/backend/internal/updatecheck/`, `app/backend/api/update.go` (+ `update_test.go`), `app/backend/api/restart.go` (+ `restart_test.go`), `app/backend/internal/daemon/jobs.go` (+ `jobs_test.go`), and `app/backend/cmd/xk/upgrade.go` (+ `upgrade_test.go`). It MUST NOT touch files owned by parallel Wave 1/Wave 2 changes (`H2`: `cmd/xk/upgrade_tmux.go`, `cmd/xk/mux.go`, `cmd/xk/doctor.go`, frontend; `H3`: `cmd/xk/agent_setup.go`, `cmd/xk/shell_init.go`, `configs/tmux/pinned-version.env`).

## Why

Live upgrades from Homebrew-era HexoKit (`v3.43.4`) to `shll`-managed `v4.0.5` exposed three concrete dead-end failure modes inside the HexoKit backend:

1. **Running daemons lose `shll` on `PATH` and dead-end UI update checks (`502`):**
   A long-lived daemon started before a Brew → `shll` migration (or under a login/systemd environment that predates `~/.zshenv` `PATH` wiring) does not have `~/.local/share/shll/bin` on its `PATH`. Both `internal/updatecheck.defaultCheck` and `api/update.go`'s `lookShllFn` rely solely on `exec.LookPath("shll")`, causing `POST /api/updates/check` to fail with HTTP `502` (`update check unavailable — shll not found on PATH`) and `POST /api/update` to fall back to the obsolete Homebrew self-update path even though `~/.local/share/shll/bin/shll` is installed on disk.
2. **UI "Restart HexoKit…" silently succeeds (`202 Accepted`) while doing nothing when the old binary was deleted:**
   After a Brew → `shll` migration removes the Homebrew Cellar keg while the old daemon is still running, `POST /api/restart` resolves `os.Executable()` (which points to the deleted Cellar path) and hands it to `daemon.RunJob`. `RunJob` spawns a tmux window for the deleted path without checking that `argv[0]` is executable; the pane dies immediately before `set-option -w remain-on-exit on` and `pipe-pane` attach; `RunJob` treats the `can't find window` / `no such window` failure as a best-effort warning and returns `(target, true, nil)`. The HTTP handler then returns `202 Accepted` with zero UI error while the old daemon keeps running untouched.
3. **Enabled autostart survives Brew → `shll` migration pointing at a deleted binary:**
   `hexokit update --post-swap` re-points the hook launcher symlink and restarts a running daemon, but never checks or refreshes an active-but-stale OS autostart registration (`hexokit-daemon.service` on Linux / `ai.shll.hexokit.daemon.plist` on macOS). After moving from `/home/linuxbrew/.linuxbrew/bin/hexokit` to `~/.local/share/shll/bin/hexokit`, the machine's next reboot silently fails to start the daemon until the user manually runs `xk daemon autostart on`.

Fixing all three together makes an already-running daemon resilient across install-method migrations, ensures job-window spawn failures are reported honestly as HTTP `502`, and automatically heals active autostart registrations during every `shll`-driven upgrade.

## What Changes

### 1. Shared Binary Fallbacks (`app/backend/internal/selfpath/selfpath.go`)

Add two exported resolvers with clean, deterministic lookup ladders and an internal executable-file helper (`isExecutableFile(path string) bool`: `os.Stat(path)` succeeds — following symlinks — `!info.IsDir()`, and `info.Mode().Perm()&0o111 != 0`):

1. **`ResolveShll() (string, error)`**:
   Checks in strict order:
   1. `exec.LookPath("shll")`
   2. `filepath.Join(shllHome, "bin", "shll")` when `os.Getenv("SHLL_HOME")` is non-empty and `isExecutableFile` passes
   3. `filepath.Join(xdgDataHome, "shll", "bin", "shll")` where `xdgDataHome` is `os.Getenv("XDG_DATA_HOME")` when non-empty, else `filepath.Join(home, ".local", "share")` (from `os.UserHomeDir()`), when `isExecutableFile` passes
   - Returns an error wrapping `exec.ErrNotFound` when none of the rungs resolve.
   - Note: keep env/home/LookPath testable cleanly via standard `t.Setenv("PATH", ...)`, `t.Setenv("SHLL_HOME", ...)`, `t.Setenv("XDG_DATA_HOME", ...)`, `t.Setenv("HOME", ...)` (no leaky globals).

2. **`ResolveRestartHexokit(currentExe string) (string, error)`**:
   Resolves a live, executable HexoKit binary path suitable for `POST /api/restart` (`<hexokit> daemon restart`):
   1. **Live `currentExe` fast path**: when `currentExe != ""` AND `!strings.HasSuffix(currentExe, " (deleted)")` AND `isExecutableFile(currentExe)`:
      - Compute `stable := StableFor(currentExe)`.
      - If `stable == currentExe` OR `isExecutableFile(stable)`: return `stable, nil`.
      - (When `currentExe` is live on disk — e.g. an old Cellar keg not yet cleaned up — but its derived `stable` symlink such as `<brewPrefix>/bin/hexokit` is missing/dangling after `brew unlink`, fall through to step 2 so a newly installed `shll` binary wins; if step 2 finds nothing, return `currentExe, nil` as last resort since `currentExe` itself is executable.)
   2. **Migration fallback ladder** (reached when `currentExe` is empty, ends in `" (deleted)"`, fails `isExecutableFile` — e.g. vanished Brew Cellar keg — or its derived `stable` symlink is missing):
      1. `filepath.Join(shllHome, "bin", "hexokit")` when `os.Getenv("SHLL_HOME")` is non-empty and `isExecutableFile` passes
      2. `filepath.Join(xdgDataHome, "shll", "bin", "hexokit")` (`${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit`) when `isExecutableFile` passes
      3. `exec.LookPath("hexokit")`
   3. If step 1 had a live `currentExe` (only `stable` was missing) and step 2 found nothing, return `currentExe, nil`.
   4. Otherwise return a clear error (wrapping `exec.ErrNotFound`) naming that no executable `hexokit` binary could be found.

### 2. Wire `ResolveShll` & `ResolveRestartHexokit` into Daemon Update/Restart Paths

- **`app/backend/internal/updatecheck/updatecheck.go`**:
  - In `defaultCheck`, replace `exec.LookPath("shll")` with `selfpath.ResolveShll()` (behind a small package var seam if helpful for unit testing, or tested via `t.Setenv`).
  - Keep the error message carrying `"shll not found on PATH"` (e.g. `shll not found on PATH or in shll install directories`) so existing callers and error-text assertions remain compatible.
- **`app/backend/api/update.go`**:
  - Change default `lookShllFn` from `func() (string, error) { return exec.LookPath("shll") }` to `selfpath.ResolveShll`.
- **`app/backend/api/restart.go`**:
  - Add a package-var seam `resolveRestartHexokitFn = selfpath.ResolveRestartHexokit` (defaulting to `selfpath.ResolveRestartHexokit`), or call it on `selfPath` from `resolveSelfPathFn()` in `handleRestart`:
    ```go
    selfPath, err := resolveSelfPathFn()
    if err != nil {
        writeError(w, http.StatusInternalServerError, "could not determine executable path")
        return
    }
    restartPath, err := resolveRestartHexokitFn(selfPath)
    if err != nil {
        writeError(w, http.StatusBadGateway, "could not resolve executable hexokit binary for restart — "+err.Error())
        return
    }
    s.runJobAndRespond(w, r, "restarting", "restart", []string{restartPath, "daemon", "restart"})
    ```
  - Note on `api/restart_test.go` & `api/update_test.go` `withSeams`: existing tests pass synthetic non-existent paths like `"/usr/local/bin/run-kit"` to `withSeams`. Stubbing `resolveRestartHexokitFn` to pass through `selfPath` inside `withSeams` (while adding dedicated tests that exercise the real `selfpath.ResolveRestartHexokit` fallback and `502` error path) ensures existing seam-based tests stay isolated from the host's `$HOME` and `$PATH`.
- **`app/backend/cmd/xk/upgrade.go`**:
  - In `defaultLookShllForUpdate(resolved string)`, check `selfpath.ResolveShll()` first, and on miss keep the sibling `filepath.Join(root, "bin", "shll")` check when `selfpath.ShllRootFor(resolved)` succeeds (covering custom `SHLL_HOME` installs invoked without `SHLL_HOME` in the environment).

### 3. Fail-Closed `daemon.RunJob` Executable & Liveness Verification (`app/backend/internal/daemon/jobs.go`)

Make `RunJob` fail honestly instead of returning `(target, true, nil)` on a dead or unexecutable launch:

1. **Pre-spawn `argv[0]` executable validation** (behind a package-var seam `jobValidateExe = defaultValidateJobExe`, mirroring `jobDaemonRunning`/`jobRunTmux` so existing seam-stubbed tests in `jobs_test.go` that pass synthetic `[]string{"shll", "update"}` stay deterministic while dedicated unit tests exercise `defaultValidateJobExe`):
   - Runs after window-name and non-empty-`argv` validation and before spawning tmux windows (or right after the daemon gate — before spawning so a missing binary never creates an empty/vanishing tmux window or `rk-jobs` session).
   - **Important caller compatibility**: `codeserver.go` (`spawnCodeServerInstallJob`) and `openaimcp.go` (`spawnOpenAIMCPInstallJob`) pass a **single-element shell command string** to `RunJob`, e.g. `[]string{"'/abs/path/hexokit' code-server install && '/abs/path/hexokit' code-server start"}`, which tmux passes to `sh -c`.
   - Therefore `defaultValidateJobExe(argv []string) error`:
     - When `len(argv) == 1` and `isShellCommandString(argv[0])` (contains whitespace or shell syntax characters ` \t\n;|&'"<>` and does not itself `os.Stat` as an existing file): skip direct `argv[0]` stat/LookPath validation (the post-spawn vanished-window check below still guards immediate crash).
     - Otherwise validate `exe := argv[0]`:
       - If `strings.Contains(exe, "/")`: verify via `os.Stat(exe)` that it exists, is not a directory, and has an executable bit (`info.Mode().Perm()&0o111 != 0`); return a clear error naming `exe` on failure.
       - Else (bare command name): verify via `exec.LookPath(exe)`; return a clear error naming `exe` on failure.
   - `runJobAndRespond` in `api/update.go` already maps any `RunJob` error to HTTP `502 Bad Gateway` with the error message — zero handler duplication needed.

2. **Post-spawn vanished-window detection on `remain-on-exit`**:
   - In step 5 of `RunJob`, when `jobRunTmux(cmdCtx, "set-option", "-w", "-t", winTarget, "remain-on-exit", "on")` returns an error:
     - Check `isVanishedJobWindowErr(err)` (case-insensitive substring match against `"can't find window"`, `"no such window"`, `"can't find session"`, `"no such session"` — covering both `new-window` in an existing `rk-jobs` session and `new-session` when the job was the session's sole window and exited immediately).
     - When `isVanishedJobWindowErr(err)` is true: **return `(target, false, fmt.Errorf("job window %q exited immediately on launch: %w", window, err))`** instead of logging a warning and returning `(target, true, nil)`.
     - For any other `set-option` failure (e.g. an older tmux reporting `unknown option`, as pinned by `TestRunJobPostSpawnOptionFailuresAreBestEffort`), keep the existing warn-only best-effort behavior.

### 4. Auto-Refresh Stale Active Autostart in `hexokit update --post-swap` (`app/backend/cmd/xk/upgrade.go`)

Inside `runUpdatePostSwap`, after re-pointing the hook launcher symlink (and independent of whether the daemon is currently running, since an installed-but-stopped daemon with active autostart still boots on the next reboot):

- Add a helper `refreshStaleAutostart(ctx context.Context, sink outputSink)` using the existing package-level `autostartBackendFn` seam from `cmd/xk/daemon_autostart.go` (no duplicate seam) and a bounded timeout constant `autostartRefreshTimeout = 15 * time.Second`:
  1. Resolve `b, err := autostartBackendFn()`. If unsupported platform / error, return silently (unsupported platforms are not a warning).
  2. Derive `asCtx, cancel := context.WithTimeout(ctx, autostartRefreshTimeout); defer cancel()`.
  3. Query `st, err := b.Status(asCtx)`. On error: log a non-fatal warning `sink.Notef("warning: could not check daemon autostart status: %v\n", err)` and return.
  4. Only when `st.IsActive() && st.Stale`:
     - Call `_, err := b.On(asCtx, autostart.OnOptions{Now: false, NonInteractive: true})`.
     - On success: log `sink.Notef("Refreshed daemon autostart registration.\n")`.
     - On error: log a non-fatal warning `sink.Notef("warning: could not refresh stale daemon autostart registration: %v\n", err)`.
  5. When `!st.IsActive()` (autostart is `off` or lingering off) OR `!st.Stale` (already pointing at the current binary/shell): do nothing (never call `On`).
- Strictly best-effort: never join errors into `cliErr` or fail `--post-swap`.
- Update existing `TestUpdate_PostSwap_*` tests in `app/backend/cmd/xk/upgrade_test.go` to stub `autostartBackendFn` so no unit test touches the host's real systemd/launchd service manager.

### 5. Tests & Verification

- **`app/backend/internal/selfpath/selfpath_test.go`**:
  - `ResolveShll`: PATH hit wins over `SHLL_HOME` and XDG; PATH miss falls back to `$SHLL_HOME/bin/shll`; `SHLL_HOME` miss falls back to `$XDG_DATA_HOME/shll/bin/shll` and `$HOME/.local/share/shll/bin/shll`; non-executable file or directory is skipped; all missing returns error.
  - `ResolveRestartHexokit`: live normal binary returns itself; live Cellar/shll-libexec binary with live `StableFor` symlink returns `StableFor`; deleted Cellar path (missing on disk) and `" (deleted)"`-suffixed path fall back to `$SHLL_HOME/bin/hexokit` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit` → `LookPath("hexokit")`; live `currentExe` with missing `StableFor` prefers `shll` fallback when present else returns live `currentExe`; all missing returns error.
- **`app/backend/internal/updatecheck/updatecheck_test.go`**:
  - Test that `defaultCheck` finds `shll` via `SHLL_HOME` / `XDG_DATA_HOME` fallback when `PATH` has no `shll`.
- **`app/backend/api/restart_test.go` & `app/backend/api/update_test.go`**:
  - `handleRestart` falls back to `~/.local/share/shll/bin/hexokit` when `resolveSelfPathFn` returns a deleted Cellar path, and returns `502` when no executable binary resolves.
  - `handleRestart` returns `502` when `RunJob` rejects a missing executable or vanished job window.
- **`app/backend/internal/daemon/jobs_test.go`**:
  - `RunJob` rejects missing absolute/relative `argv[0]`, non-executable file, directory, and missing bare command on `PATH` before issuing any tmux spawn commands.
  - `RunJob` accepts single-element shell-command strings (the `codeserver.go` / `openaimcp.go` `'<exe>' ... && '<exe>' ...` shape).
  - `RunJob` returns `(target, false, err)` when `remain-on-exit` fails with `can't find window`, `no such window`, `can't find session`, or `no such session`, while still returning `(target, true, nil)` on non-liveness option errors (`unknown option`).
  - Integration test on a scratch tmux socket verifying a missing executable path fails cleanly.
- **`app/backend/cmd/xk/upgrade_test.go`**:
  - `runUpdatePostSwap` calls `On(Now: false, NonInteractive: true)` and logs `Refreshed daemon autostart registration.` when `Status` reports `IsActive() && Stale` (both Linux `on (boot)` and macOS `login only (not boot)`).
  - `runUpdatePostSwap` does NOT call `On` when autostart is `off` (even if `Stale: true`) or when active and `!Stale`.
  - `runUpdatePostSwap` warns and still exits 0 when `Status()` or `On()` fails.
- **Verification gates**: `just lint`, `just test-backend-race`.

## Affected Memory

- `hexokit/architecture/backend-packages`: (modify) Document `selfpath.ResolveShll()`, `selfpath.ResolveRestartHexokit()`, and `updatecheck.defaultCheck` using `selfpath.ResolveShll()` instead of bare `exec.LookPath("shll")`.
- `hexokit/daemon-lifecycle`: (modify) Update `daemon.RunJob` (`rk-jobs` sibling session) semantics to document pre-spawn `argv[0]` executable validation (with the single-element shell-chain carve-out) and fail-closed vanished-window detection on `remain-on-exit`, plus `POST /api/restart` routing through `selfpath.ResolveRestartHexokit` and `POST /api/update` routing through `selfpath.ResolveShll`.
- `hexokit/daemon-autostart`: (modify) Document automatic best-effort refresh of stale active autostart registrations during `hexokit update --post-swap` (`OnOptions{Now: false, NonInteractive: true}`, 15 s timeout).
- `hexokit/toolkit-standards`: (modify) Note `--post-swap`'s stale active autostart refresh alongside launcher re-point and daemon restart in the `update` subcommand contract.

## Impact

- **Backend packages touched**:
  - `app/backend/internal/selfpath/` (`selfpath.go`, `selfpath_test.go`)
  - `app/backend/internal/updatecheck/` (`updatecheck.go`, `updatecheck_test.go`)
  - `app/backend/api/` (`update.go`, `restart.go`, `restart_test.go`, `update_test.go`)
  - `app/backend/internal/daemon/` (`jobs.go`, `jobs_test.go`)
  - `app/backend/cmd/xk/` (`upgrade.go`, `upgrade_test.go`)
- **HTTP API impact**: No route or schema changes. `POST /api/updates/check` and `POST /api/update` succeed when `shll` lives in `$SHLL_HOME/bin` or `~/.local/share/shll/bin` off `PATH`; `POST /api/restart` recovers automatically from a deleted binary path and returns `502` instead of a silent `202` when spawn verification fails.
- **CLI impact**: `hexokit update --post-swap` refreshes stale active autostart registrations (printing one chatter note to stderr on refresh; silent when not active or not stale; non-fatal warning on failure).
- **No frontend or desktop-shell changes**: zero UI or Electron code touched.

## Open Questions

None — all design decisions are locked in `fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | `selfpath.ResolveShll()` checks `LookPath("shll")` → `$SHLL_HOME/bin/shll` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll` and is wired into `updatecheck.defaultCheck`, `api/update.go` (`lookShllFn`), and `cmd/xk/upgrade.go` (`defaultLookShllForUpdate`, retaining its sibling `<shllRoot>/bin/shll` fallback). | Explicitly specified in plan Decisions & H1 Brief §1; preserves custom-root sibling lookup already tested in `upgrade_test.go`. | S:95 R:90 A:95 D:95 |
| 2 | Certain | `selfpath.ResolveRestartHexokit(currentExe)` validates `currentExe` (no `" (deleted)"` suffix, executable via `os.Stat`) and returns `StableFor(currentExe)` when live, otherwise falls back to `$SHLL_HOME/bin/hexokit` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit` → `LookPath("hexokit")` (falling back to live `currentExe` only if `StableFor` is dangling and no fallback exists); wired into `api/restart.go` via a testable seam (`resolveRestartHexokitFn`). | Explicitly specified in plan Decisions & H1 Brief §1; seam keeps existing synthetic-path tests in `api/restart_test.go` isolated from host `$HOME`/`$PATH`. | S:95 R:90 A:90 D:90 |
| 3 | Certain | `daemon.RunJob` validates `argv[0]` as an existing executable before spawning (behind a `jobValidateExe` seam) while exempting single-element shell-command strings (containing whitespace/shell metacharacters, matching `codeserver.go` and `openaimcp.go`'s `install && start` chains), and fails closed when `set-option ... remain-on-exit on` fails with a vanished window/session error (`can't find window`, `no such window`, `can't find session`, `no such session`), keeping other option errors warn-only. | Explicitly specified in plan Decisions & H1 Brief §2; inspecting all `RunJob` callers revealed `codeserver.go` and `openaimcp.go` pass single-element shell chains, and `TestRunJobPostSpawnOptionFailuresAreBestEffort` pins warn-only behavior for non-liveness option errors. | S:90 R:85 A:90 D:85 |
| 4 | Certain | `runUpdatePostSwap` reuses `cmd/xk`'s existing `autostartBackendFn` seam under a 15 s timeout, calls `On(ctx, autostart.OnOptions{Now: false, NonInteractive: true})` only when `st.IsActive() && st.Stale`, prints `Refreshed daemon autostart registration.` to stderr chatter on success, and warns without failing `--post-swap` on error. | Explicitly specified in plan Decisions & H1 Brief §3; `NonInteractive: true` prevents any chance of hanging on a sudo prompt inside an unattended or job-window `--post-swap` run, and `IsActive()` already implies lingering is enabled on Linux. | S:95 R:90 A:95 D:90 |
| 5 | Confident | PR evidence for H1 uses `No evidence: internal backend binary-resolution fallbacks, job-window error-path hardening, and service-manager-gated --post-swap refresh have no observable UI changes or reproducible throwaway-rig CLI transcript delta (covered by Go unit and race tests)` per the plan's Operator Execution Rules §3, which assigns `just demo` evidence to H2. | Plan Operator Execution Rules §3 scopes CLI/web `just demo` evidence to H2; H1 adds no new CLI subcommands or happy-path output changes in an isolated rig without an active stale OS service registration. | S:75 R:80 A:75 D:70 |

5 assumptions (4 certain, 1 confident, 0 tentative, 0 unresolved).
