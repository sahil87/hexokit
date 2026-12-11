# Plan: Fresh-Environment Daemon Restart and a "Restart HexoKit" Menu Row

**Change**: 261211-d57i-fresh-env-daemon-restart
**Intake**: `intake.md`

## Requirements

### Daemon: Login-shell environment capture

#### R1: Capture a fresh login-shell environment
The daemon package SHALL provide `LoginEnv(ctx)` that runs the user's login shell (resolved from the directory service/passwd, fallback `$SHELL`, then `/bin/sh`) as `<shell> -lc <script>` under `exec.CommandContext` with argv slices, a 10 s timeout, `WaitDelay`, stdin `/dev/null`, `cmd.Dir` = home, from a near-empty allowlisted base env (HOME, USER, LOGNAME, SHELL, LANG, LC_*, TZ, minimal PATH, XDG_RUNTIME_DIR, XDG_SESSION_*, DBUS_SESSION_BUS_ADDRESS, TMPDIR, TMUX_TMPDIR, and the session-manager plumbing a fresh terminal gets without its profile: SSH_AUTH_SOCK, DISPLAY, WAYLAND_DISPLAY, XAUTHORITY). <!-- rework: cycle 1 — review should-fix (SSH_AUTH_SOCK/DISPLAY dropped from the live server env); intake § 1 item 2 session-plumbing rationale --> The script prints a NUL-terminated marker then `env -0`; only records after the marker are parsed.

- **GIVEN** a profile exporting `FRESH_VAR=1` and a caller env containing `CLAUDECODE=1`
- **WHEN** `LoginEnv` runs
- **THEN** the result contains `FRESH_VAR=1`, does not contain `CLAUDECODE`, and any profile output before the marker is ignored

#### R2: Filter the captured environment
The capture SHALL drop `TMUX`, `TMUX_PANE`, `PWD`, `OLDPWD`, `SHLVL`, `_`, empty names, the daemon's deployment-binding keys (`RK_PORT`, `RK_HOST`, `RK_CODE_SERVER_PORT`, `RK_DAEMON_LOG`), and on macOS the launchd-injected names.

- **GIVEN** records `TMUX=x`, `SHLVL=2`, `RK_PORT=9`, `KEEP=1`
- **WHEN** the filter runs
- **THEN** only `KEEP=1` remains

#### R3: Failure falls back without failing the start
On timeout, non-zero exit, missing marker, or an implausible result (no HOME or PATH, or no `tmux` resolvable on the captured PATH), `LoginEnv` SHALL return the current process env (minus the filtered keys) and a non-nil warning error; the start MUST NOT fail. A capture whose marker and records arrived intact SHALL count as success even when the shell's wait ends with `exec.ErrWaitDelay` (a profile that backgrounds a process holding stdout). <!-- rework: cycle 1 — review should-fix (tmux not resolvable) + nice-to-have (ErrWaitDelay) --> The CLI SHALL print `warning: could not read a fresh login environment (<reason>); the daemon keeps its previous environment` to stderr.

- **GIVEN** a login shell that hangs past the timeout
- **WHEN** `startSession` runs
- **THEN** the warning is printed, a live server's global env is left unchanged, and the session is still created

#### R13: Isolated callers keep their own environment
When the caller's `HOME` is not the account's home directory (the passwd / directory-service entry), the caller is an isolated rig or sandbox (the CLI demo rig sets `HOME=$rig/home` with stub binaries first on PATH). `LoginEnv` SHALL then skip the login shell and return the caller's environment, filtered per R2, with no warning; both the birth path and the live-server sync use it. A login shell there would read the rig's empty profile and strip the rig's PATH stubs and XDG isolation. <!-- rework: cycle 1 — review must-fix (birth path dropped the demo rig's stub PATH, so a rig daemon start ran the host's real tailscale) -->

- **GIVEN** a caller with `HOME=/tmp/rig/home` (not the account home) and `PATH=/tmp/rig/bin:/usr/bin`
- **WHEN** a daemon start births the rk-daemon server
- **THEN** the server's global `PATH` is `/tmp/rig/bin:/usr/bin`, no login shell runs, and no warning is printed
- **AND** a caller whose `HOME` is the account home still gets the login-shell environment

#### R4: Shared login-shell resolver
The directory-service/passwd login-shell parsing SHALL live in one shared package used by both autostart (launchd, systemd) and the daemon env capture.

### Daemon: Applying the environment

#### R5: Live server global env is replaced
When the rk-daemon tmux server is alive, `startSession` SHALL replace its global environment with the captured env plus the caller's raw RK_* deployment binding: `set-environment -g` for new/changed keys and `set-environment -gu` for keys absent from the capture (never `TMUX`/`TMUX_PANE`), applied through a 0600 temp file and `source-file` so no value appears in argv; the file is deleted afterwards. Values unrepresentable for tmux (invalid names, invalid UTF-8) are skipped with a debug log. The sync is best-effort with its own bounded context.

- **GIVEN** a live server with `STALE=old` and `CHANGED=old`, and a capture of `CHANGED=new NEW=1`
- **WHEN** `startSession` runs
- **THEN** the server global env has `CHANGED=new`, `NEW=1`, no `STALE`, and the new `rk serve` pane sees them

#### R6: Birth path uses the captured env
When no server is alive, the birthing `new-session` SHALL run with `cmd.Env` = captured env + RK_* binding, so an agent-shell caller's env never becomes the server's global env.

- **GIVEN** no server and a caller env with `CALLER_ONLY=1`
- **WHEN** `startSession` runs with a capture of `FRESH=1`
- **THEN** the serve pane sees `FRESH=1` and not `CALLER_ONLY`

#### R7: tmux value quoting round-trips
Values SHALL be rendered for tmux's config parser (double-quoted with `\\`, `\"`, `\$`, `\n`, `\r`, other control bytes as octal) such that spaces, quotes, `$`, `#`, `;`, `\`, and newlines round-trip exactly through `source-file`.

#### R8: Deployment binding keeps precedence
The caller's `RK_PORT` / `RK_HOST` / `RK_CODE_SERVER_PORT` (raw, non-empty) SHALL override anything from the profile; an unset/empty caller value removes the key from the server's global env (existing contract).

### CLI

#### R9: `--full` help and `daemon start` help
`rk daemon restart --help` SHALL explain the fresh login-shell environment and that already-running siblings keep their env until `--full`, and the `--full` paragraph SHALL lead with "resets the tmux server itself". `rk daemon start --help` SHALL carry a one-line mention.

### Frontend

#### R10: "Restart HexoKit…" overflow-menu row
The top-bar registry SHALL gain a menu-only `restart` entry (`menuGroup: "app"`, last App row above the version row) rendering a `menuitem` button labelled `Restart HexoKit…` that opens a confirm dialog (title `Restart HexoKit?`, primary `Restart`, secondary `Cancel`). Confirm calls `restartNow()` then `consumeUpdateWatchTarget`; errors toast. The row SHALL be hidden on dev builds.

- **GIVEN** a non-dev daemon
- **WHEN** the user opens the overflow menu, clicks `Restart HexoKit…`, and confirms
- **THEN** `POST /api/restart` fires once; Cancel fires nothing

#### R11: Palette label rename
The palette maintenance action `HexoKit: Restart Daemon` SHALL be renamed `HexoKit: Restart` and keep firing immediately with no confirm.

### Tests & evidence

#### R12: Test and demo coverage
Go unit tests, vitest tests, a Playwright e2e spec (route-stubbed `POST /api/restart`) and PR-evidence demo specs (CLI `.demo`, web `.demo.ts`) SHALL cover the above.

### Non-Goals
- Re-ensuring already-running siblings (code-server, gui) on a plain restart — `--full` remains the explicit way.
- A Settings → Agents hint linking to the restart action.

### Design Decisions

#### Daemon env comes from a fresh login shell, not the caller
**Decision**: Every daemon start captures `<shell> -lc` from an allowlisted base env and applies it to the rk-daemon tmux server (live: replace global env; dead: birth with it).
**Why**: The UI restart's caller is an rk-jobs window on the same stale server; an agent-shell CLI caller would leak `CLAUDECODE` etc.; matches the autostart precedent.
**Rejected**: caller env (stale or leaky); `-lic` (interactive-rc noise); argv `set-environment` (secrets visible to `ps`).
*Introduced by*: 261211-d57i-fresh-env-daemon-restart

## Tasks

### Phase 1: Backend foundation

- [x] T001 Extract login-shell parsing into `app/backend/internal/loginshell/loginshell.go` (+ test) and use it from `autostart/launchd.go` and `autostart/systemd.go`; export `autostart.InjectedEnvNames()` <!-- R4 -->
- [x] T002 Add `app/backend/internal/daemon/loginenv.go` (`LoginEnv`, base env, script, parser, filter, fallback, seams) with `loginenv_test.go` <!-- R1 R2 R3 -->
- [x] T003 Add tmux env-file rendering (quoting, diff, 0600 temp file + `source-file`) in `app/backend/internal/daemon/envsync.go` with `envsync_test.go` <!-- R5 R7 -->

### Phase 2: Wire into start

- [x] T004 Apply the captured env in `startSession` (`daemon.go`): live-server replace, birth via `cmd.Env`, RK_* precedence, warning output, fallback semantics; seam in `main_test.go`; integration tests on private sockets <!-- R3 R5 R6 R8 -->

### Phase 3: CLI

- [x] T005 Update `daemonRestartCmd.Long` and `daemon start` help in `app/backend/cmd/rk/daemon_restart.go` (+ start command file); add `app/backend/tests/demo/fresh-env-restart.demo` <!-- R9 -->

### Phase 4: Frontend

- [x] T006 Rename palette label in `app/frontend/src/lib/palette/update.ts` and update tests/specs referencing `Restart Daemon` <!-- R11 -->
- [x] T007 Add the `restart` registry entry in `components/top-bar.tsx`, `RestartMenuRow` + confirm dialog in `components/top-bar-overflow-menu.tsx`, with vitest tests <!-- R10 -->
- [x] T008 Add Playwright e2e spec `app/frontend/tests/e2e/restart-menu.spec.ts` and demo `app/frontend/tests/demo/restart-menu.demo.ts` <!-- R10 R12 -->

### Phase 5: Verification

- [x] T009 Run `just test-backend`, `just test-frontend`, `just lint`, the e2e spec; fix failures <!-- R12 -->

### Phase 6: Rework (cycle 1)

- [x] T010 Add the isolated-caller rule to `app/backend/internal/daemon/loginenv.go` (caller `HOME` ≠ account home from the passwd/directory-service lookup → return the R2-filtered caller env, no shell, no warning; seam the account-home lookup) with tests in `loginenv_test.go` and a `startenv_test.go` birth-path test asserting the rig PATH survives; extend the CLI demo isolation coverage (`just test-demo`) so a rig `rk daemon start` keeps the stub PATH in the rk-daemon server's global env <!-- R13 -->
- [x] T011 Add `SSH_AUTH_SOCK`, `DISPLAY`, `WAYLAND_DISPLAY`, `XAUTHORITY` to the passthrough allowlist in `app/backend/internal/daemon/loginenv.go` (+ test) <!-- R1 -->
- [x] T012 In `app/backend/internal/daemon/loginenv.go`: treat a captured PATH on which `tmux` does not resolve as implausible (fallback + warning), and accept a marker-complete capture when the wait returns `exec.ErrWaitDelay`; tests for both <!-- R3 -->
- [x] T013 [P] Fix the `RestartStub` doc comment in `app/frontend/tests/e2e/_restart-menu.ts` (it counts posts, it does not record bodies) and re-indent the `<header>` subtree inside the new fragment in `app/frontend/src/components/top-bar.tsx` <!-- R10 -->
- [x] T014 Re-run `just test-backend`, `just test-demo`, `just test-frontend`, `just lint`, `just test-e2e "restart-menu"`; fix failures (the two `internal/tmux` `TestLaunchConductorWindow*` failures are pre-existing on origin/main) <!-- R12 R13 -->

## Execution Order

- T001 → T002 → T003 → T004; T006 independent of backend; T007 after T006.
- T010 → T011 → T012 → T014; T013 independent.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `LoginEnv` captures a profile-exported var from a real login shell, ignoring pre-marker noise and caller-only vars — verified: `TestLoginEnv_RealLoginShell` (real `/bin/sh -l`, profile noise, CLAUDECODE/TMUX/RK_PORT excluded; TestMain ties the account home to HOME so the capture path runs)
- [x] A-002 R2: The filter drops TMUX*/PWD/OLDPWD/SHLVL/_/empty names/RK deployment keys (+ launchd names on macOS) — verified: `TestFilterLoginEnv`, `TestFilterLoginEnv_DarwinDropsLaunchdNames`
- [x] A-003 R3: Timeout/exit/missing-marker/implausible results fall back with a warning and the start still succeeds — verified: `TestLoginEnv_FallbackOnFailure`, `TestLoginEnv_TimeoutFallsBack`, `TestStartSession_CaptureFailureKeepsServerEnv`; tmux-not-on-PATH case added (re-review)
- [x] A-004 R4: Autostart and daemon share one login-shell parser package — verified: `internal/loginshell` (`ParseDscl`/`ParsePasswd`) used by launchd.go, systemd.go and `daemon.lookupLoginShell`
- [x] A-005 R5: A live server's global env is replaced (set/changed/unset) via 0600 temp file + `source-file`, file removed — verified: `TestSyncServerGlobalEnv_RoundTrip` (real tmux, STALE unset, temp file removed), `TestWriteEnvFile_OwnerOnly`
- [x] A-006 R6: A fresh-born server's global env is the captured env, not the caller's — verified: `TestStartSession_BirthUsesCapturedEnv`
- [x] A-007 R7: Quoting round-trips spaces, quotes, `$`, `#`, `;`, `\`, newline — verified: `TestTmuxQuote` + real-tmux round-trip of space/quotes/`$`/`#`/`;`/`\`/newline/control bytes
- [x] A-008 R8: Caller RK_* binding overrides profile values — verified: `TestStartSession_CallerBindingBeatsProfile`, `TestWithDeploymentBinding`
- [x] A-009 R9: Help text updated for restart and start — verified: `daemon_restart.go` Long + `--full` flag text, `daemon_start.go` one-liner; `fresh-env-restart.demo`
- [x] A-010 R10: Menu row renders in the App section above the version row, hidden on dev, confirm gates the restart — verified: `top-bar.restart.test.tsx`; e2e `restart-menu.spec.ts` (2) + `restart-menu-dev.spec.ts` (1) pass
- [x] A-011 R11: Palette label is `HexoKit: Restart` — verified: `update.ts` label + `update.test.ts`

- [x] A-018 R13: A caller whose `HOME` is not the account home keeps its own environment (filtered per R2) with no login shell and no warning, on both the birth path and the live-server sync — verified: `TestLoginEnv_IsolatedCallerKeepsOwnEnv`, `TestIsolatedCaller`, `TestStartSession_IsolatedCallerKeepsRigPath` (birth path); live-server sync consumes the same nil-warning result via `applyDaemonEnv`
- [x] A-019 R1: `SSH_AUTH_SOCK`, `DISPLAY`, `WAYLAND_DISPLAY`, `XAUTHORITY` pass through from the caller into the login-shell base env — verified: `loginEnvPassthrough` extended; `TestLoginBaseEnv_Allowlist`

### Edge Cases & Error Handling

- [x] A-012 R5: Invalid env names and invalid UTF-8 values are skipped, not fatal — verified: `TestPlanEnvSync` (bad names, `BASH_FUNC_*`, invalid UTF-8 skipped)
- [x] A-013 R3: A sync failure never fails the start — verified: `TestStartSession_SyncFailureDoesNotFailStart`

- [x] A-020 R3: A captured PATH that cannot resolve `tmux` falls back with the warning instead of being applied — verified: `TestLoginEnv_FallbackOnFailure/tmux_not_on_the_captured_PATH`, `TestOnPath`
- [x] A-021 R3: A marker-complete capture whose wait returns `exec.ErrWaitDelay` is accepted, not treated as a failure — verified: `TestLoginEnv_AcceptsCaptureAfterWaitDelay` (lingering child, bounded by the wait delay); `parseLoginEnv` rejects a truncated listing (no trailing NUL)

### Scenario Coverage

- [x] A-014 R12: Go, vitest, and Playwright tests pass; demo specs exist — verified: `just test-frontend` 7074 pass, `just lint` 0 issues, `just test-e2e "restart-menu"` 3 pass; `just test-backend` fails only in untouched `internal/tmux` (`TestLaunchConductorWindowTimeoutBeforeBirthPreservesNotes`, `TestLaunchConductorWindowLeavesReplacementServerAlone`) — both fail identically on `origin/main` (pre-existing, unrelated); demo specs exist

- [x] A-022 R13: The CLI demo rig's stub PATH survives a rig `rk daemon start` into the rk-daemon server's global env (covered by `just test-demo` or an equivalent isolation test) — verified: `scripts/test-demo.sh` asserts `PATH=$rig/bin:/usr/bin:/bin:…` from `tmux -L rk-daemon show-environment -g PATH` after a rig `rk daemon start`; `just test-demo` passes

### Code Quality

- [x] A-015 Pattern consistency: seam-var idiom, exec.CommandContext with timeouts, no comment narration — verified: package-var seams, `exec.CommandContext` with bounded contexts throughout
- [x] A-016 No unnecessary duplication: login-shell parsing and tmux env helpers reused — verified: login-shell parsing shared; `tmux.ServerGlobalEnv` reused

### Security

- [x] A-017 R5: Env values never appear in a tmux command's argv — verified: values only via 0600 file + `source-file` (live) or `cmd.Env` (birth); argv carries only RK_* binding as before

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)

## Deletion Candidates

None — this change adds new functionality without making existing code redundant (the one redundancy it created, `autostart.systemdPasswdShell`, was already removed in favor of `loginshell.ParsePasswd`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Strip RK_PORT/RK_HOST/RK_CODE_SERVER_PORT/RK_DAEMON_LOG from the capture and re-apply the caller's raw binding | Keeps the existing -e + raw-mirror contract; autostart's login shell already makes profile exports part of the caller env | S:60 R:85 A:85 D:75 |
| 2 | Confident | On capture failure a live server's global env is left untouched; only a birth uses the fallback env | The warning says "keeps its previous environment"; applying the process env would leak an agent shell | S:60 R:85 A:80 D:70 |
| 3 | Confident | tmux values double-quoted with `\\ \" \$ \n \r` + octal for other control bytes; invalid names/UTF-8 skipped | tmux's own cmd-parse escape set; BASH_FUNC_* style names cannot be represented | S:55 R:85 A:80 D:65 |
| 4 | Confident | Temp env file under `$XDG_RUNTIME_DIR` else `os.TempDir()` (os.CreateTemp, 0600) | Matches the intake's allowed locations; no state-home dependency | S:55 R:90 A:80 D:70 |
| 5 | Confident | Reuse `tmux.ServerGlobalEnv` for the current global env | Existing helper already parses `show-environment -g` | S:60 R:90 A:90 D:85 |

5 assumptions (0 certain, 5 confident, 0 tentative).
