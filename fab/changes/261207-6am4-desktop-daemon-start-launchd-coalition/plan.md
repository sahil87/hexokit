# Plan: Desktop Daemon Start Through launchd

**Change**: 261207-6am4-desktop-daemon-start-launchd-coalition
**Intake**: `intake.md`

## Requirements

### CLI: launchd-spawned daemon start (macOS)

#### R1: `--via-launchd` start job
On macOS, `rk daemon start --via-launchd` MUST start the daemon through a one-off launchd job in the user's `gui/<uid>` domain, never as a child of the calling process. The job SHALL:
- use the label `ai.shll.hexokit.daemon-start`, distinct from autostart's `ai.shll.hexokit.daemon`
- be described by a plist at `<state home>/launchd/ai.shll.hexokit.daemon-start.plist` (`apphome.StateDir()`), never under `~/Library/LaunchAgents/`, so it never loads at login
- carry the autostart `ManagedMarker` comment and the same body shape as the autostart plist: `ProgramArguments = [<login shell>, -lc, StartScript(rkPath, launchdInjectedEnv)]` (which runs `rk daemon start --if-not-running`), `RunAtLoad true`, `AbandonProcessGroup true`, no `KeepAlive`, and stdout and stderr to `<logs dir>/daemon-start.log`; unlike the autostart plist it also sets `EnvironmentVariables` → `PATH` to the calling process's `PATH` (when non-empty), so the desktop's Homebrew-augmented PATH still finds tmux
- be run with `launchctl bootstrap gui/<uid> <plist>` when not loaded, `launchctl kickstart gui/<uid>/<label>` when loaded with an identical plist, and `bootout` then `bootstrap` when loaded with a stale plist

- **GIVEN** macOS and a stopped daemon
- **WHEN** `rk daemon start --via-launchd` runs
- **THEN** the plist is written (or kept) at the state-home path and the job runs exactly once
- **AND** the daemon process and its `rk-daemon` tmux server belong to a launchd-created resource coalition, not the caller's

#### R2: Wait for the job and report its outcome
After triggering the job, the command MUST wait (bounded, ≤ 25 s so it fits inside the desktop's 30 s `RK_DAEMON_TIMEOUT_MS`) until `launchctl print` shows the job has completed a run newer than the trigger (`runs` above the pre-trigger baseline and `state = not running`). It SHALL exit 0 when `last exit code = 0`, relaying the run's new log output (the bytes appended since the trigger) to stdout. On a non-zero exit code or timeout, it SHALL fail with an error that names the exit code (or the timeout), includes the tail of this run's log output, and names the log path.

- **GIVEN** the job's `rk daemon start` fails (e.g. the port is held)
- **WHEN** `rk daemon start --via-launchd` waits for it
- **THEN** the command exits non-zero with the job's exit code and its log lines (e.g. the port-probe refusal) in the error

#### R3: Flag semantics and validation
- `--via-launchd` on a non-darwin platform MUST fail fast with an actionable error (`--via-launchd is only available on macOS`) and exit non-zero without touching launchd.
- `--via-launchd` and `--force` on `daemon start` MUST be mutually exclusive (cobra usage error): the job runs a fixed `--if-not-running` start, so port reclaim cannot ride it.
- When the daemon is already running, `start --via-launchd` MUST behave like plain `start`: `ErrAlreadyRunning`, or exit 0 with `run-kit daemon already running` under `--if-not-running`. This check happens in-process before any launchd call.

- **GIVEN** Linux
- **WHEN** `rk daemon start --via-launchd` runs
- **THEN** it exits non-zero with the macOS-only error and runs no `launchctl`

#### R4: `daemon restart --via-launchd`
`rk daemon restart` MUST accept `--via-launchd` (macOS only, same validation as R3). Its stop, `--full` kill-server and `--force` steps stay in-process, and only the start step goes through the R1/R2 job. `daemon.Restart` gains an injectable start function on `RestartOptions` to carry this. `--full`'s remote-tunnel reconnect is unchanged.

- **GIVEN** macOS and a running daemon
- **WHEN** `rk daemon restart --full --via-launchd` runs
- **THEN** the old daemon and `rk-daemon` tmux server are stopped and killed in-process, and the new server is born through the launchd job

### Desktop: macOS Start and Restart avoid the app's coalition

#### R5: Desktop passes `--via-launchd` on macOS when rk supports it
On `process.platform === "darwin"`, the desktop shell's Start (`startAndConnectLocal`) and Restart (`restartAndConnectLocal`, full and plain) MUST invoke `rk daemon start|restart … --via-launchd`, provided the installed rk advertises the flag in `rk daemon <start|restart> --help` (toolkit principle №7: probe, don't assume). When the probe doesn't find it (an older rk), or the platform is not darwin, the shell MUST fall back to today's args unchanged. Arg selection SHALL be a pure function in `src/local-daemon.ts`, covered by `local-daemon.test.ts`.

- **GIVEN** the macOS desktop app and an rk whose `daemon start --help` lists `--via-launchd`
- **WHEN** the user clicks Start
- **THEN** the shell runs `rk daemon start --via-launchd`
- **AND** on Linux, or with an older rk, it runs `rk daemon start`

### Non-Goals

- Changing terminal `rk daemon start` defaults: the flag is opt-in (intake Open Question 1, left open).
- Carrying the caller's env (`RK_PORT`, `TMUX_TMPDIR`) into the job: the job uses the autostart login-shell env model, except that `PATH` (and only `PATH`) comes from the caller (intake Open Question 2).
- `rk remote connect`'s coalition, renderer CPU, and Linux cgroups.

### Design Decisions

#### A separate, non-login launchd job for user-initiated starts
**Decision**: Desktop-initiated starts run through `ai.shll.hexokit.daemon-start`, a launchd job whose plist lives in the state home and is bootstrapped on demand, so the daemon and every tmux server and agent it spawns get a launchd-owned resource coalition.
**Why**: macOS charges a process's energy use to the resource coalition it was born into. Coalitions are inherited on fork and survive tmux daemonizing and the parent app's exit. A daemon started as an Electron child put every agent in HexoKit.app's coalition, so the Energy tab blamed HexoKit for agent CPU. The only supported way to get a fresh coalition is for launchd to spawn the process (verified 2026-12-07: a scratch-plist job's child got coalition 55046, separate from the caller's 3702, and survived `bootout`).
**Rejected**: requiring the autostart LaunchAgent (it would register a login item, which is a separate opt-in); `posix_spawnattr_setcoalition_np` (private and entitlement-gated); `launchctl submit` (deprecated, KeepAlive by default).
*Introduced by*: 261207-6am4-desktop-daemon-start-launchd-coalition

## Tasks

### Phase 1: Setup

- [x] T001 Parametrize the launchd label in `app/backend/internal/daemon/autostart/launchd.go`: `launchdPlist(label, shell, script, logPath)` and a `serviceFor(label)` helper beside `service()`. Keep autostart behavior byte-identical (existing `launchd_test.go` stays green) <!-- R1 --> <!-- rework: extract one shared write-if-changed + bootstrap/kickstart/bootout+bootstrap helper on *launchd used by both On and the start job (review must-fix: duplicated-logic) -->

### Phase 2: Core Implementation

- [x] T002 Add `app/backend/internal/daemon/autostart/launchd_start.go`: a `launchdStart` type with injectable `run`, `homeDir`, `uid`, `username`, `rkPath`, `logsDir`, `stateDir`, `sleep`/clock and `readLogFrom` seams; an exported `StartViaLaunchd(ctx) (output string, err error)` implementing R1 (plist write when changed, bootstrap / kickstart / bootout+bootstrap) and R2 (record the log offset and `runs` baseline, poll `launchctl print` with a ≤ 25 s budget, then parse `runs`, `state` and `last exit code`, reusing `launchdLastExit`) <!-- R1 R2 --> <!-- rework: call the shared helper; carry the caller PATH into the start-job plist as EnvironmentVariables (desktop Homebrew PATH parity); treat a still-running loaded job as the awaited run (baseline runs-1, no false timeout); bound the whole Start with one context deadline incl. dscl and launchctl; neutral refusal text for a foreign plist -->
- [x] T003 Add `app/backend/internal/daemon/autostart/launchd_start_test.go` covering the plist path, label, marker and body; the three load branches; success with log relay; non-zero exit with log tail; and timeout <!-- R1 R2 -->
- [x] T004 Add `--via-launchd` to `app/backend/cmd/rk/daemon_start.go`: the darwin gate (via a `goosFn`-style seam), mutual exclusion with `--force`, the in-process `daemon.IsRunning()` pre-check honoring `--if-not-running`, and a `startViaLaunchdFn` seam; update the command's Long help. Tests in `app/backend/cmd/rk/daemon_test.go`, or a new sibling test file following the existing seam pattern <!-- R3 -->
- [x] T005 Add `Start func() error` to `daemon.RestartOptions` in `app/backend/internal/daemon/restart.go` (used instead of the default start when set), plus a test in `restart_test.go`; add `--via-launchd` to `app/backend/cmd/rk/daemon_restart.go` (darwin gate, wiring the launchd start) with tests in `daemon_restart_test.go` <!-- R4 -->

### Phase 3: Integration & Edge Cases

- [x] T006 Add a pure `daemonActionArgs(action, platform, helpText)` (or similarly named) helper to `app/desktop/src/local-daemon.ts`, returning the args for start / restart / restart-full with `--via-launchd` appended only on darwin when the help text advertises it, with cases in `app/desktop/src/local-daemon.test.ts` <!-- R5 -->
- [x] T007 Wire `app/desktop/src/main.ts`: `startAndConnectLocal` and `restartAndConnectLocal` probe `rk daemon <start|restart> --help` (with `RK_QUERY_TIMEOUT_MS`) on darwin only and pass the helper's args to `runRk` <!-- R5 -->

### Phase 4: Polish

- [x] T008 Document the flag: `README.md` (the troubleshooting/daemon area: one line on `--via-launchd` and Activity Monitor Energy attribution) and the `app/backend/tests/demo/daemon-start-via-launchd.demo` CLI demo command list (`hexokit daemon start --help`, `hexokit daemon restart --help`). Do not run `--via-launchd` itself in the demo, because it would touch the real launchd domain <!-- R3 R4 -->

## Execution Order

- T001 blocks T002; T002 blocks T003, T004 and T005
- T006 blocks T007

## Acceptance

### Functional Completeness

- [x] A-001 R1: On macOS `--via-launchd` writes the `ai.shll.hexokit.daemon-start` plist under `<state home>/launchd/` (never `~/Library/LaunchAgents/`) with the marker, `RunAtLoad`, `AbandonProcessGroup`, no `KeepAlive`, and the login-shell `StartScript`
- [x] A-002 R2: The command waits for the job's new run and returns the run's exit status, relaying this run's log output on success and its tail plus the log path on failure or timeout
- [x] A-003 R3: The non-darwin gate, the `--force` exclusion and the already-running pre-check behave as specified
- [x] A-004 R4: `daemon restart --via-launchd` (plain and `--full`) routes only the start step through the job
- [x] A-005 R5: The desktop passes `--via-launchd` only on darwin and only when rk's help advertises it

### Behavioral Correctness

- [x] A-006 R1: Without `--via-launchd`, `daemon start` and `daemon restart` behave exactly as before, and the autostart plist bytes are unchanged

### Scenario Coverage

- [x] A-007 R1: Unit tests exercise bootstrap (not loaded), kickstart (loaded, unchanged) and bootout+bootstrap (loaded, stale)
- [ ] A-008 R1: A manual macOS check shows the daemon, `rk-daemon` tmux server and pane PIDs in a coalition different from the caller's after `--via-launchd` (probe method in intake § Probe method), or the PR records why it was not run — not met yet: the manual coalition probe or the PR note is a ship-stage step, not reviewable in the diff

### Edge Cases & Error Handling

- [x] A-009 R2: Timeout and non-zero exit produce actionable errors (what failed, the log path) and never hang beyond the bounded budget
- [x] A-010 R5: An rk without the flag (help probe miss) or a failed probe falls back to today's args

### Code Quality

- [x] A-011 Pattern consistency: New Go code follows the launchd backend's injectable-seam style and the cmd package's `*Fn` seam vars; desktop logic stays electron-free in `local-daemon.ts`
- [x] A-012 No unnecessary duplication: Plist rendering, the launchctl wrapper, `StartScript`, `launchdInjectedEnv` and `launchdLastExit` are reused, not copied
- [x] A-013 Process execution: Every subprocess uses `exec.CommandContext` with an argument slice and a timeout (Go), or `execFile` with a timeout (desktop)
- [x] A-014 Magic values: The label, plist subdir, log name, poll interval and wait budget are named constants
- [x] A-015 Comments state constraints only (no narration, no change IDs)
- [x] A-016 Tests cover the new behavior (Go unit tests and desktop node tests)

### Security

- [x] A-017 R1: The plist path, rk path and shell are XML-escaped (`launchdEscape`) and the start script is shell-quoted (`StartScript`); no user input reaches a shell string

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `fab/changes/261207-6am4-desktop-daemon-start-launchd-coalition/plan.md` R1 / Non-Goals — the start-job plist now carries the caller's PATH as `EnvironmentVariables` (`launchd.go` `launchdPlist` pathEnv, `launchd_start.go` `job`), but R1 still says "the same body shape as the autostart plist" and the Non-Goals say the job "uses the autostart login-shell env model". Amend both so hydrate records that PATH (only) comes from the caller

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | The flag is named `--via-launchd` and is macOS-only, with a fail-fast error elsewhere | Explicit about the mechanism; principle №4 fail-fast; desktop only passes it on darwin | S:60 R:70 A:70 D:60 |
| 2 | Confident | The desktop also passes the flag on plain (non-full) restart | If stop leaves the `rk-daemon` server with no sessions, the next start may birth a new server from the caller; routing every desktop start through launchd is simpler and never worse | S:60 R:80 A:75 D:65 |
| 3 | Certain | The desktop probes `--help` for the flag before using it | Toolkit principle №7 (probe advertised flags); the desktop and rk versions can differ | S:85 R:85 A:90 D:85 |
| 4 | Confident | Wait on the job's completion via `launchctl print` (`runs`, `state`, `last exit code`) with a ≤ 25 s budget, not on HTTP health | Plain `daemon start` returns after creating the tmux session without waiting on health, and the desktop already waits on health afterwards; 25 s fits inside the desktop's 30 s timeout | S:65 R:80 A:75 D:65 |
| 5 | Confident | The start-job code lives in `internal/daemon/autostart` beside the launchd backend | It reuses that file's unexported helpers; autostart does not import `internal/daemon`, so there is no import cycle | S:60 R:80 A:75 D:60 |
| 6 | Confident | `--force` with `--via-launchd` on `start` is a usage error | The job runs a fixed `--if-not-running` start; restart's `--force` runs in-process before the start step, so it composes there | S:60 R:85 A:75 D:65 |

6 assumptions (1 certain, 5 confident, 0 tentative).
