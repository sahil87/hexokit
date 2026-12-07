# Intake: Desktop Daemon Start Through launchd

**Change**: 261207-6am4-desktop-daemon-start-launchd-coalition
**Created**: 2026-12-07

## Origin

> Desktop app's daemon Start should not make HexoKit.app the macOS "responsible" coalition for the daemon, tmux servers, and agents. Energy tab blames HexoKit for agent CPU.

The change came out of a conversation (`/fab-discuss`, then free-form). The user reported that many people complain that "HexoKit takes too much CPU". They asked whether macOS Activity Monitor blames HexoKit for the CPU and RAM used by the terminals and agents it spawns, or blames the subprocesses. The investigation and a throwaway-rig reproduction (below) found that it depends on the Activity Monitor tab, and that the desktop app's own daemon Start makes HexoKit.app the owner of every agent's energy use. The user approved the fix ("yes", then "proceed").

### Findings (verified 2026-12-07)

- **CPU and Memory tabs attribute per process.** Agents show as `claude`, `node`, `tmux` and `zsh`, each on its own row. tmux servers daemonize, so their parent becomes `launchd` (PID 1). Agents therefore never appear under HexoKit, even in "All Processes, Hierarchically".
- **The Energy tab groups by resource coalition.** A coalition is inherited on fork and **survives tmux daemonizing**: tmux servers with PPID 1 stay in the coalition of whoever started them.
- On the user's Mac (autostart on): coalition 51838 held only `HexoKit.app` and its Electron helpers. Coalition 3702, created by the `ai.shll.hexokit.daemon` LaunchAgent, held 90 processes: the `hexokit` daemon, all three tmux servers, every `claude` agent, code-server, a codex app-server, `caffeinate` and `gitstatusd`.
- **Reproduction:** a throwaway `Probe.app`, launched with `open`, ran `/opt/homebrew/bin/hexokit daemon start` as a child process (as the desktop app does). The rig used a scratch `HOME`, `XDG_STATE_HOME`, `RK_CONFIG_DIR`, `TMUX_TMPDIR` and `RK_PORT=21950`. A session was then created through `POST /api/sessions`. Every resulting process stayed in the probe app's coalition 54090, including after the app process was killed: the daemon (PID 18429), the `rk-daemon` tmux server (18428, PPID 1), the session's `default` tmux server created by the daemon (18731, PPID 1), and the pane shells (18757, 18736).
- **Attribution mechanism:** the desktop shell runs `rk daemon start` through `runRk` → `execFile` (`app/desktop/src/main.ts:2127`, in `startAndConnectLocal`). Every user who starts the daemon from the app therefore has all agent CPU charged to "HexoKit" in the Energy tab. This is the probable source of the complaints.
- The renderer can also legitimately cost CPU: `HexoKit Helper (Renderer)` / `(GPU)` redraw busy agents' terminal output. That cost is HexoKit's own and is out of scope here.

### Probe method (reuse for verification)

Read the coalition ID with `proc_pidinfo(pid, PROC_PIDCOALITIONINFO /* 20 */, 0, &info, sizeof info)`, where `struct proc_pidcoalitioninfo { uint64_t coalition_id[2]; uint64_t reserved1, reserved2, reserved3; }`. `coalition_id[0]` is the resource coalition. Compare the app PID against the daemon, the tmux servers and the pane PIDs. A note on the other API: `responsibility_get_pid_responsible_for_pid` returned "self" for every non-app-bundle process, so it is **not** a usable signal. Coalition IDs are.

## Why

1. **Problem:** after a user clicks Start (welcome card, dead-host recover page, or the Local Daemon menu), Activity Monitor's Energy tab and the macOS energy surfaces that group by app charge every agent's CPU to HexoKit. Agents such as Claude Code are CPU-heavy. HexoKit is blamed for work it only hosts, which produces "HexoKit uses too much CPU" complaints that are not about HexoKit's own processes.
2. **If we don't fix it:** the complaints continue. We can't tell real HexoKit regressions (renderer, daemon) from agent load, and users may quit or uninstall the app thinking it is the culprit. Quitting does not even help, because the coalition outlives the app process.
3. **Why this approach:** a process's coalition is fixed when it is spawned. Public APIs cannot move a process to another coalition later, and cannot pick one at spawn (`posix_spawnattr_setcoalition_np` is private and entitlement-gated). The supported way to get a fresh coalition is to have `launchd` spawn the process as a job. The autostart path already does this, and the 90-process coalition 3702 on the user's Mac shows that it keeps the daemon tree out of the app's coalition. The fix routes the desktop-initiated start through a launchd job as well.

## What Changes

### 1. A launchd-spawned start path in the rk CLI (darwin)

Add a way for `rk daemon start` to hand the actual start to launchd, so the daemon and its tmux server are born in a launchd-owned coalition instead of the caller's. Proposed surface: a flag on `rk daemon start`, e.g. `--via-launchd` (exact name decided at plan time against `shll standards` CLI rules). On non-darwin it is accepted and behaves as a plain start, or it errors. Pick the option the toolkit standards favor.

Mechanism: reuse the `internal/daemon/autostart` launchd backend's building blocks (`launchdPlist`, `StartScript`, `launchctl` wrapper, `launchdInjectedEnv` stripping, `domain()`/`service()`), but use a **separate, non-boot job**:

- Label: e.g. `ai.shll.hexokit.daemon-start`, distinct from autostart's `ai.shll.hexokit.daemon`.
- Plist location: **not** `~/Library/LaunchAgents/`, so it never loads at login. It goes in the state home, e.g. `$XDG_STATE_HOME/hexokit/launchd/ai.shll.hexokit.daemon-start.plist`. It carries the `ManagedMarker` comment. Constitution II allows rk-managed assets in the state home.
- Plist body: the same shape as autostart's: `ProgramArguments = [<login shell>, -lc, <StartScript(rk, launchdInjectedEnv)>]`, which runs `rk daemon start --if-not-running`. Plus `RunAtLoad true`, `AbandonProcessGroup true` (so the tmux server outlives the job's shell), no `KeepAlive`, and stdout/stderr to a log in `apphome.LogsDir()` (e.g. `daemon-start.log`).
- Run: `launchctl bootstrap gui/<uid> <plist>` when the job isn't loaded. When it is already loaded with the same plist, use `launchctl kickstart gui/<uid>/<label>`. When it is loaded with a stale plist, boot it out and bootstrap again. This mirrors `launchd.On`'s `--now` switch.
- Wait: launchd runs the job asynchronously. The CLI then waits for the daemon to be up, with the same readiness check `rk daemon start` already uses or a health probe, under a bounded timeout. Exit 0 on success. On failure, exit non-zero with the tail of the job log in the error, so the desktop's existing error surface shows something useful.
- Env: the job runs with launchd's environment plus the login shell's (`-lc`), **not** the caller's. This is the same env model as autostart. The `launchdRCHint` caveat about keeping PATH and TMUX_TMPDIR in `~/.zprofile` applies.

### 2. Desktop shell uses it on macOS

In `app/desktop/src/main.ts`, on `process.platform === "darwin"`:

- `startAndConnectLocal` (`runRk(["daemon", "start"], …)` at ~2127) → `runRk(["daemon", "start", "--via-launchd"], …)`.
- `restartAndConnectLocal` with `full === true` (`["daemon", "restart", "--full"]` at ~2159) kills and recreates the whole `rk-daemon` tmux server, so it has the same problem. It needs the same launchd route, e.g. `rk daemon restart --full --via-launchd`, or a stop followed by a launchd start. Plain (non-full) restart sends C-c plus a fresh `rk serve` into the existing tmux pane. The tmux server and its coalition are kept, so it needs no change.
- Linux and Windows keep the current `execFile` path unchanged.

The shell remains a viewer (Constitution VI and desktop-shell § Local Daemon Control). The launchd job runs exactly once per explicit user action. It has no `KeepAlive`, nothing supervises it, and nothing restarts it.

### 3. Tests and verification

- Go unit tests for the new path follow the launchd backend's injectable-`run` pattern (`launchd_test.go`): plist contents, the label and path outside LaunchAgents, the bootstrap / kickstart / bootout+bootstrap branches, the timeout and the log tail on failure.
- Desktop: a unit test, if `runRk` arg selection is factored into a testable pure function, so that darwin selects the launchd variant.
- Manual coalition check on macOS with the probe method above. After Start from a built HexoKit.app on an isolated rig, the daemon, `rk-daemon` tmux server, session tmux server and pane PIDs must have a coalition ID ≠ the app's.
- PR evidence: CLI help and output changes need `just demo` Before/After transcripts (`app/backend/tests/demo/<name>.demo`). The desktop behavior is macOS-only, so it takes `No evidence: macOS-only shell behavior not recordable by just demo`, plus the documented coalition-probe verification.

## Affected Memory

- `run-kit/daemon-autostart`: (modify) document the separate non-boot launchd start job (label, plist location in the state home, run and wait semantics, env model) beside the LaunchAgent, and how the two differ (no login load and no LaunchAgents entry). If plan-time placement puts it in daemon-lifecycle instead, note that here.
- `run-kit/daemon-lifecycle`: (modify) `rk daemon start` / `restart --full` gain the launchd-spawned variant on macOS, and the coalition rationale (Energy-tab attribution).
- `run-kit/desktop-shell`: (modify) § Local Daemon Control: on macOS, Start and full restart go through the launchd variant, and why (coalition inheritance). The § Subprocess discipline wording still holds.

## Impact

- `app/backend/cmd/rk/daemon_start.go` (flag, wait-for-ready), and the `restart --full` command file.
- `app/backend/internal/daemon/autostart/launchd.go`: factor shared plist and launchctl helpers so the start job reuses them without registering a login item. Alternatively, a sibling file in `internal/daemon` uses them.
- `app/desktop/src/main.ts`: `startAndConnectLocal`, `restartAndConnectLocal`, and the `recover:use-local` path, which starts first and only then optionally registers autostart without `--now`.
- Help text, `rk help-dump`, the embedded skill bundle, and possibly `docs/site` if the flag is user-visible. This is a toolkit-standards surface check.
- Related and out of scope: `rk remote connect` from the app (`runRkStreaming`, ~2278 / ~2356) may start the `rk-remotes` tmux server under the app's coalition. Those are SSH tunnels, low CPU. Note it, don't fix it here.
- Not affected: CPU and Memory tab attribution (already per process), and the Linux desktop. Linux has an analogous cgroup or scope question, but no Energy-tab equivalent was reported.

## Open Questions

- Should the launchd route also become the default for `rk daemon start` run from a terminal on macOS? Today a terminal start puts every agent in Terminal's, iTerm's or VS Code's coalition. The cost is that the daemon would stop inheriting the caller's shell env (direnv-exported `RK_PORT`, `TMUX_TMPDIR`), which is a behavior change for CLI users.
- Env parity: should the job plist carry selected caller env vars (e.g. `RK_PORT`, `TMUX_TMPDIR`, `RK_CONFIG_DIR`) as `EnvironmentVariables`, so a desktop Start uses the same port and socket dir the app resolved? Or rely on the login shell, as autostart does?
- Flag name and non-darwin behavior (no-op versus error), to settle against `shll standards`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The root cause is coalition inheritance from the desktop app's `execFile` of `rk daemon start`, and it survives tmux daemonizing and app exit | Verified on a throwaway rig in this conversation (probe app coalition 54090 held the daemon, both tmux servers and pane shells after the app was killed) | S:95 R:90 A:95 D:90 |
| 2 | Confident | Fix by having launchd spawn the start as a job instead of the Electron child | Discussed: the user approved "go through launchd". Coalitions can't be reassigned through public APIs; `posix_spawnattr_setcoalition_np` is private and entitlement-gated (rejected) | S:85 R:70 A:80 D:75 |
| 3 | Confident | Use a separate non-boot job (own label, plist in the state home) rather than reusing or requiring the autostart LaunchAgent | Discussed as the open choice; I recommended against tying Start to autostart, because autostart is an explicit opt-in that registers a login item. The user said "proceed" without choosing explicitly | S:55 R:65 A:60 D:45 |
| 4 | Confident | Scope the launchd route to the desktop app on macOS through an opt-in CLI flag; terminal `rk daemon start` behavior is unchanged | Making it the default would change env inheritance for CLI users (direnv `RK_PORT`, `TMUX_TMPDIR`); left as an open question | S:45 R:60 A:55 D:40 |
| 5 | Confident | Implement the launchd mechanics in the Go CLI, not in Electron | Constitution III and the desktop-shell rule: the shell only invokes `rk`. The autostart launchd backend already owns plist and launchctl logic to reuse | S:70 R:70 A:85 D:75 |
| 6 | Confident | `restart --full` needs the same treatment; plain restart does not | `--full` recreates the `rk-daemon` tmux server, so it gets a new coalition from its caller. Plain restart keeps the existing tmux server (pane C-c plus a fresh `rk serve`) | S:70 R:80 A:85 D:80 |
| 7 | Confident | The job uses the login-shell env model (`<shell> -lc StartScript`), like autostart, and strips `launchdInjectedEnv` | Reuses the proven autostart pattern. The env-parity question for `RK_PORT` / `TMUX_TMPDIR` is listed under Open Questions | S:60 R:70 A:70 D:60 |
| 8 | Certain | The shell stays a viewer: one job run per explicit user action, no KeepAlive, no supervision | Constitution VI and desktop-shell § Local Daemon Control | S:90 R:85 A:95 D:90 |
| 9 | Certain | macOS-only desktop behavior is verified with a coalition-ID probe and declared `No evidence: macOS-only shell behavior…`; CLI surface changes carry `just demo` transcripts | Constitution § PR Evidence | S:75 R:85 A:85 D:75 |
| 10 | Confident | `rk remote connect` coalition attribution is out of scope | Low-CPU SSH tunnels, not reported as a problem; noted in Impact | S:65 R:85 A:75 D:70 |

10 assumptions (3 certain, 7 confident, 0 tentative, 0 unresolved).
