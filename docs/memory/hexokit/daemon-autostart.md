---
type: memory
description: "Daemon autostart: `xk daemon autostart on|off|status` starts once at boot. Linux proves login-shell tmux, installs the systemd user unit, and enables lingering (rolling back on failure); macOS registers a login-only LaunchAgent. Also `--via-launchd` on-demand macOS start. Status.Summary() feeds CLI, doctor, read-only Host card, and Settings → General → Daemon toggle (`GET/POST /api/daemon/autostart`)."
---
# Daemon Autostart

**Domain**: run-kit

## Overview

`xk daemon autostart on [--now] | off | status`, each with `--json` (the standard `{ok,result}` envelope), registers the HexoKit daemon with the OS's per-user service manager so it starts **once at boot**. On Linux `on` makes that true itself (lingering); macOS has no boot-capable backend yet, so its LaunchAgent starts at login and every surface says `login only (not boot)`. The OS never restarts the daemon: a crashed one stays down until `xk daemon start`. Off by default. Design and rationale: `fab/plans/sahil/26-11-11-rk-daemon-autostart.md`; spike evidence: `fab/plans/sahil/26-11-11-rk-daemon-autostart-s1-findings.md`. User docs: `docs/site/install.md` § Start at boot, and one line under Capabilities in the `xk skill` core bundle (`docs/site/skill.md`).

## Shared surface

- **Package** `internal/daemon/autostart` (`autostart.go`): the `Backend` interface (`On(ctx, OnOptions{Now, NonInteractive})`, `Off(ctx)`, `Status(ctx)`), the `Result` (`name`, `path`, `changed`, `started`, `hints`) and `Status` (`platform`, `manager`, `name`, `path`, `registered`, `enabled`, `starts_at` boot|login, `linger` Linux-only, `last_exit_code`, `last_result`, `rk_path`, `shell`, `stale`, `hints`) documents, active-state helpers `IsActiveSummary(summary string) bool` and `(s Status) IsActive() bool` (`summary != "" && !strings.HasPrefix(summary, "off")`, returning `true` for both Linux `on (boot)` and macOS `login only (not boot)`), and a GOOS registry: `Register(goos, ctor)` from each backend file's `init()`, `For(goos)` errors naming the platform when none is registered. No build tags: every backend compiles and tests on any host; the CLI picks one through the `autostartGOOS = runtime.GOOS` seam (`cmd/xk/daemon_autostart.go`, `autostartBackendFn` for tests). `OnOptions.NonInteractive` forces `sudo -n` on Linux even when `/dev/tty` opens (set by `POST /api/daemon/autostart`, which runs inside the daemon's tmux pane).
- **Start command**: every registration runs `<login shell> -lc "$(StartScript(rkPath, unsetEnv))"` → `exec [env -u V …] '<rk>' daemon start --if-not-running`. The login shell gives the daemon's tmux server (and every later agent) the environment a manual start from the user's profile would; `--if-not-running` (backed by `daemon.ErrAlreadyRunning`) makes a start against a live daemon a success while real failures stay the job's non-zero exit. `rkPath` is `selfpath.Stable()` — the brew-prefix symlink, never a Cellar keg.
- **Managed marker**: each generated file carries `autostart.ManagedMarker` ("Managed by xk daemon autostart") as a comment; `off` refuses to delete a file at the registration path that lacks it.
- **Invariants**: every verb is idempotent (`changed:false` is "already on/off"); `on` registers only (plus lingering on Linux), `--now` also starts through the service manager; `off` never stops a running daemon and never touches lingering; `on` is on only when it will start at boot, never reporting success for a login-only Linux registration; every subprocess is `exec.CommandContext` with an argv slice and a timeout.
- **Post-swap refresh (`hexokit update --post-swap`)**: after re-pointing the hook launcher, `runUpdatePostSwap` (`cmd/xk/upgrade.go`) queries `autostartBackendFn().Status(ctx)` under a 15 s timeout (`autostartRefreshTimeout`). When `st.IsActive() && st.Stale` (covering both Linux `on (boot)` and macOS `login only (not boot)`), it calls `b.On(ctx, OnOptions{Now: false, NonInteractive: true})`, printing `Refreshed daemon autostart registration.` to stderr chatter on success. Inactive or non-stale registrations are left untouched, unsupported platforms skip silently, and `Status`/`On` errors warn without failing `--post-swap`. (`261217-h8nm`)

## Status summary and visibility

`Status.Summary()` (`autostart.go`) is the one-line autostart state, a method on the platform-neutral `Status` that reads only its fields (`Registered`, `Enabled`, `StartsAt`, `Platform`, `Linger`). Six strings (exported `Summary*` constants); every non-on Linux state begins with `off`, so consumers prefix-match:

| Summary | Status |
|---|---|
| `on (boot)` | registered, enabled, `starts_at` boot (Linux: lingering on) |
| `login only (not boot)` | registered, enabled, `platform` darwin (LaunchAgent) |
| `off (lingering is off)` | Linux, registered, enabled, `linger` known and off |
| `off (lingering unknown)` | Linux, registered, enabled, `linger` unreadable |
| `off (registered but disabled)` | registered, not enabled |
| `off` | not registered |

Four surfaces print it verbatim:

- **CLI**: `xk daemon autostart status` prints `Autostart: <summary>`.
- **`xk doctor`**: a `daemon autostart` row (`OK: true`, exit 0), setting `Warn: true` (rendering `[WARN]`) when `Status.Stale` is true, with note fragments (stale, non-zero last exit, a remediation pointer) or `unavailable — <err>`. See [cli](/hexokit/architecture/cli.md) § `doctor`.
- **Host page**: `GET /api/daemon/autostart` (`api/autostart.go`) returns `{supported, summary, status | error}` and feeds a read-only `autostart` row on the HexoKit system card (mount-time fetch, staying in sync with in-page Settings mutations via `notifyDaemonAutostart`; every summary starting with `off` gets ` — xk daemon autostart on` appended; unavailable reads `unavailable — <err>` inline; the row is hidden when the fetch fails). See [api-and-sockets](/hexokit/api-and-sockets.md) and [sidebar](/hexokit/ui/sidebar.md) § HOST HEALTH Zone.
- **Settings → General → Daemon**: an interactive `Daemon autostart` toggle (`components/settings-autostart-row.tsx`) backed by `GET /api/daemon/autostart` and `POST /api/daemon/autostart` (`{"enabled": bool}`, serialized under `Server.autostartMu`, calling `On(OnOptions{NonInteractive: true})` or `Off()` then returning the refreshed status). Works on both Linux (boot via systemd + lingering) and macOS (login via LaunchAgent), keeps the OS service manager as the sole source of truth (no `config.yaml` key), renders an inline **Refresh** action when an enabled registration is `stale`, and surfaces inline error text plus copyable remediation commands (`sudo loginctl enable-linger <user>`, `xk daemon autostart on|off`) when non-interactive enable fails or an older daemon returns `405`. Directly below it inside the same Daemon topic, `DaemonAutostartRow` renders the `Autorestore on system restart` switch (`daemon.autorestore`) when supplied the Settings registry, gated on `isAutostartEnabled(autostart)` (which mirrors `Status.IsActive()` across Linux `on (boot)` and macOS `login only (not boot)`). See [dialogs-and-state](/hexokit/ui/dialogs-and-state.md) § Settings Overlay.

The CLI `status`, `doctor`, and Host system-card surfaces remain read-only. Settings → General → Daemon provides the interactive toggle on supported hosts, and Desktop recover mode provides a separate explicit boot opt-in on Linux (§ Desktop recovery opt-in). Doctor's row stays OK-shaped and adds `enable with 'xk daemon autostart on'` to every `off…` summary and `details: 'xk daemon autostart status'` to `login only (not boot)`.

## Linux (systemd)

`internal/daemon/autostart/systemd.go` registers for GOOS `linux`. Every package-level identifier carries a `systemd` prefix, because the macOS backend shares the package.

- **Unit**: `hexokit-daemon.service` at `<os.UserConfigDir()>/systemd/user/` (`~/.config/systemd/user/`, honoring `XDG_CONFIG_HOME`), rendered byte-stably:

  ```ini
  # Managed by xk daemon autostart — rewritten by `xk daemon autostart on`, removed by `off`. Do not edit.
  [Unit]
  Description=HexoKit daemon (started once at boot/login, not supervised)

  [Service]
  Type=oneshot
  RemainAfterExit=yes
  KillMode=process
  TimeoutStartSec=90
  ExecStart=<login shell> -lc "exec env -u 'INVOCATION_ID' -u 'JOURNAL_STREAM' -u 'MANAGERPID' -u 'SYSTEMD_EXEC_PID' -u 'MEMORY_PRESSURE_WATCH' -u 'MEMORY_PRESSURE_WRITE' '<rk>' daemon start --if-not-running"

  [Install]
  WantedBy=default.target
  ```

  This is S1's shape L7. `oneshot` plus `RemainAfterExit` makes the unit read `active (exited)` once `xk daemon start` returns. `KillMode=process` means neither `stop` nor a start timeout kills the tmux server the start births. There is no `Restart=` line, ever. `TimeoutStartSec=90` bounds a login profile that blocks; a oneshot unit has no start timeout by default. The `env -u` list strips the variables systemd injects, which would otherwise land in the rk-daemon tmux server's global environment and reach every agent.
- **Quoting**: the `-lc` script is one double-quoted ExecStart word. `systemdEscape` escapes `\` → `\\`, `"` → `\"`, `%` → `%%` (specifiers) and `$` → `$$` (env expansion). Both paths must be absolute, with no control characters and no backslash. A newline would inject unit directives, and fish unescapes backslashes inside single quotes. The shell, which is ExecStart's unquoted first word, must also contain no whitespace or quotes.
- **Login shell**: field 7 of `getent passwd <user>` (covers NSS/LDAP), not `$SHELL`. An empty field means `/bin/sh` (passwd(5)). `$SHELL` is used only when passwd has no entry, and `/bin/sh` is the last resort. A shell that is not executable, or is `nologin` or `false`, makes `on` fail. It is resolved at `on` time, so a later `chsh` shows up as `stale`.
- **Presence check**: `systemctl` on PATH and `/run/systemd/system` present (sd_booted). Otherwise every verb fails with `daemon autostart: systemd not found — on Linux, autostart needs a systemd user manager (systemctl --user)` before running any subprocess.
- **`on`** (boot or nothing):
  1. **tmux check**, before anything is written. On a shll install with its own tmux (`tmux.ManagedBinary`) it passes with no subprocess, because HexoKit runs that binary directly. Otherwise the login-shell probe runs: `<login shell> -lc 'command -v tmux'` through `exec.CommandContext` with a 30 s bound and a clean service-like environment (`HOME`, `USER`, `LOGNAME`, `SHELL`, and systemd's default user-manager `PATH` `/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`), not rk's own, so only what the login profile adds counts. A non-zero exit or timeout fails `on` with nothing installed and an error naming the profile file (`systemdProfileHint`: bash `~/.bash_profile` or `~/.profile`, zsh `~/.zprofile`) and, for Homebrew on Linux, `eval "$(/home/linuxbrew/.linuxbrew/bin/brew shellenv)"`. `status` never re-runs the probe; a unit that fails at boot surfaces through `last_exit_code`.
  2. Refuse a file at the unit path that lacks the marker.
  3. Write atomically (`fsatomic`, 0644) only when the bytes differ, then run `systemctl --user daemon-reload`, only after a write.
  4. Run `enable` unless `is-enabled` already says `enabled`. Never `enable --now`.
  5. **Ensure lingering.** Read `loginctl show-user <user> -p Linger --value`; `yes` ends the step with no further subprocess. Otherwise try in order, re-reading `Linger` after each and stopping at the first `yes` (a zero exit that leaves `Linger` not `yes` counts as failure): unprivileged `loginctl enable-linger <user>` (5 s; polkit's `set-self-linger` is open by default on Ubuntu 26.04), then `sudo loginctl enable-linger <user>` with the terminal attached and a 2 min bound when a controlling terminal opens (`/dev/tty`), or `sudo -n loginctl enable-linger <user>` (5 s) without one. The username comes from `user.Current()`; the argv is fixed.
  6. **Rollback on failure**: `systemctl --user disable`, remove the file when it carries the marker, `daemon-reload`. This also removes a registration an earlier `on` had left login-only: nothing stays installed. `on` then exits non-zero with the last attempt's error, the line `nothing was installed`, and `sudo loginctl enable-linger <user>` as the command to run before re-running `on`. A rollback error is appended without hiding the lingering failure.
  7. With `--now`, run `systemctl --user restart` (120 s bound) only after lingering is verified. A bare `start` on an `active (exited)` RemainAfterExit unit is a no-op, while `restart` re-runs ExecStart, and with `--if-not-running` that is a success that touches nothing when the daemon is up.

  `changed` = the file was written, the unit was not yet enabled, or lingering was newly enabled. A second `on` with the unit enabled and `Linger=yes` runs no `enable-linger` call and reports `changed:false`. `Result.Hints` carries only the login-profile caveat.
- **`off`**: refuse a marker-less file. Otherwise run `disable` (no `--now`), remove the file, and run `daemon-reload`. It never runs `stop` and leaves lingering on, since other services may rely on it. When no file exists here but `is-enabled` says `enabled` (a copy on another user-unit search path, often a user manager whose `XDG_CONFIG_HOME` differs from rk's), it runs only `disable` and hints that the other file was left in place. With no file and nothing enabled, it is a `changed:false` no-op.
- **`status`**: each field and its source.
  - `registered`: the file exists and carries the marker. A foreign or unreadable file adds a hint.
  - `enabled`: from `is-enabled`. Its non-zero exit for `disabled`/`not-found` is an answer, not a failure.
  - `last_result` / `last_exit_code`: from `systemctl --user show -p Result -p ExecMainStatus -p ExecMainStartTimestampMonotonic`. Both are empty or null when the start timestamp is 0, because `Result` reads `success` even for a unit that never ran.
  - `linger`: from `loginctl show-user <user> -p Linger --value`. It is null when logind can't answer, with a hint.
  - `starts_at`: `boot` when registered, enabled and lingering; `login` when lingering is off or unknown, which `Summary()` renders as an `off (lingering …)` state.
  - `stale`: a fresh render differs from the file. A moved rk path or a `chsh` surfaces here, with a re-run-`on` hint.
  - Hints: when lingering is off or unknown, re-run `xk daemon autostart on` or run `sudo loginctl enable-linger <user>`, plus the per-shell profile caveat. zsh reads `~/.zprofile`, not `~/.zshrc`; bash reads `~/.bash_profile`/`~/.profile`, not `~/.bashrc`. PATH, credentials and `TMUX_TMPDIR` exports belong in the login profile, since an rc-only `TMUX_TMPDIR` splits the tmux socket path.

  A failing probe degrades its field instead of failing the verb.
- **Timing**: with lingering the user manager, and so the unit, starts at boot with nobody logged in. Without it the manager starts at the user's first login and stopping it at the last logout tears the daemon down even under `KillMode=process`; that is why `on` treats lingering as part of registration and `status` never calls such a state on.
- **Seams**: the `systemd` struct holds `run` (argv + per-call timeout: 10 s systemctl, 5 s loginctl/getent, 120 s restart), `runEnv` (the probe, with an explicit `cmd.Env`), `runTTY` (sudo with stdin/stdout/stderr attached), `hasTTY`, `configDir`, `username`, `lookPath`, `booted`, `rkPath`, `getenv` and `executable`. Tests drive all three verbs with fake runners and a temp config dir, so no real systemctl, loginctl, sudo, getent or login shell runs.
- **Cancellation**: every subprocess is cancelled with SIGTERM (`cmd.Cancel`), not the default SIGKILL, and `WaitDelay` (3 s) bounds `Wait` after a timeout, so a login profile that backgrounds a process holding stdout cannot hang it. sudo restores the terminal's echo mode on SIGTERM; a SIGKILL during its password prompt would leave echo off.
- **Verified on Ubuntu** (Parallels VMs, restored from a snapshot, never the host or fleet):
  - 24.04: `on` writes the unit and is idempotent; a reboot with lingering starts the daemon with no login; the tmux global environment matches a manual interactive start, with no systemd variables; `off` on an active unit leaves the daemon running; `on --now` against a running daemon starts no second one.
  - 26.04 ARM64 (systemd 259, `on` build): over non-interactive ssh with lingering off, `on` enables lingering unprivileged and `status` reads `on (boot)`; on a fresh one-liner bash install whose `~/.profile` lacks `brew shellenv`, `on` exits 1 naming the profile and installs nothing, and succeeds once the line is added; a real reboot with nobody logged in brings up the daemon (`127.0.0.1:6123`, the `rk-daemon` tmux sessions); with a polkit rule denying `set-self-linger` and no passwordless sudo, `on` over ssh exits 1 naming `sudo -n` and `sudo loginctl enable-linger <user>`, leaving no unit and nothing enabled; `off` removes the unit and leaves `Linger=yes`.

## macOS (launchd)

`internal/daemon/autostart/launchd.go` registers for `darwin`. It is a per-user **LaunchAgent** in the `gui/<uid>` domain, so `starts_at` is always `login` and `Summary()` reports `login only (not boot)`. A boot-time LaunchDaemon with `UserName` does start the daemon as the user with nobody logged in, but the daemon and its agents never get the user's login keychain, even after a later GUI login, so macOS stays login-only ([spike](../../wiki/macos-boot-autostart-spike.md)).

- **Identity**: label `ai.shll.hexokit.daemon`; plist `~/Library/LaunchAgents/ai.shll.hexokit.daemon.plist`; service target `gui/<uid>/ai.shll.hexokit.daemon`.
- **Plist**: the `ManagedMarker` comment; `ProgramArguments = [<login shell>, -lc, StartScript(rkPath, launchdInjectedEnv)]`, which strips `XPC_SERVICE_NAME`, `XPC_FLAGS` and `OSLogRateLimit` (launchd sets them in every agent; unstripped they reach the tmux server's global environment and every agent, and `OSLogRateLimit` throttles their logging); `RunAtLoad` and `AbandonProcessGroup` true; **no `KeepAlive`**; stdout and stderr go to `<state home>/logs/autostart.log` (`apphome.LogsDir()`). It is rendered by hand with `encoding/xml` text escaping, so the output is byte-stable and `stale` is a plain byte comparison.
- **Login shell**: `dscl . -read /Users/<user> UserShell`, falling back to `/bin/zsh`. `$SHELL` is never read.
- **`on`**:
  - Ensures `~/Library/LaunchAgents` and the logs dir exist on every run. launchd does not create the log file's directory, and a missing one fails the job before the shell starts.
  - Writes the plist only when it differs.
  - Runs `launchctl enable <service>`, which clears a stale disable override and neither loads nor starts the job.
  - Never bootstraps without `--now`. With `--now`:
    - not loaded → `bootstrap gui/<uid> <plist>` (`RunAtLoad` runs it);
    - loaded with a changed plist → `bootout` then `bootstrap`;
    - loaded and unchanged → `kickstart <service>` (no `-k`).
  - Refuses to overwrite a plist that lacks the marker.
  - Without `--now` the hint says the daemon starts at the next login, not at boot.
- **`off`**: refuses a foreign plist, otherwise `bootout` if loaded and delete the plist. It never stops the daemon: the job's shell has already exited after its single run, and the tmux server lives in its own session.
- **`status`**:
  - `enabled` comes from `launchctl print-disabled gui/<uid>`; `=> disabled` (macOS 13+) and `=> true` (older releases) both count as disabled.
  - `last_exit_code` / `last_result` are parsed from `launchctl print <service>`'s `last exit code = N[: signal]` line. `(never exited)` → `never run`; an unknown service → `not loaded`.
  - A foreign plist reports `registered: false` with a hint to remove it.
  - Hints cover: disabled, stale, a failed last start (naming the log), and for zsh/bash the profile-vs-rc caveat (`~/.zprofile` but not `~/.zshrc`; `~/.bash_profile` but not `~/.bashrc`). fish gets no caveat because it reads `config.fish` for login shells.
- **Seams**: one `run(ctx, name, args…) → (out, exitCode, err)` (production: `exec.CommandContext`, 10 s timeout), plus `homeDir`, `uid`, `username`, `rkPath` and `logsDir` fields. Tests drive every verb on Linux with a recording fake and `t.TempDir()` homes.
- **Shared job helpers**: label, plist rendering and service targets are parameterized (`launchdPlist(label, shell, script, logPath, pathEnv)`, `serviceFor(label)`, `printServiceFor(ctx, label)`). `launchdJob{label, plistPath, plist, logPath, writer}` with `install` (read the owned plist, ensure the plist and log directories, write when the bytes differ; a marker-less file is refused naming `writer`) and `trigger` (bootstrap / kickstart / bootout+bootstrap) is the one write-and-run path, used by `On` and by the on-demand start job. The autostart plist is rendered with an empty `pathEnv`, so it carries no `EnvironmentVariables` and its bytes do not depend on the caller.
- **Verified on macOS 27.2** (A5, a Parallels VM with auto-login):
  - a reboot starts the daemon at login (job exits 0; the tmux server reparents to PID 1 and outlives it, with `AbandonProcessGroup`);
  - `off` boots the job out and leaves the daemon running;
  - `on --now` against a running daemon re-runs the job and starts no second daemon;
  - five back-to-back `off` / `on --now` cycles hit no `Bootstrap failed: 5`;
  - the daemon's environment matches an interactive login start (same PATH and Homebrew variables, plus launchd's `TMPDIR` and `SSH_AUTH_SOCK`, which a Terminal has too); the tmux socket is `/private/tmp/tmux-<uid>/` either way, since tmux ignores `TMPDIR`.
- **Not a boot start**: after a reboot with nobody logged in at the GUI the `gui/<uid>` domain is absent and the daemon stays down; `status` therefore reports `login only (not boot)`, never on.
- **Unverified on a real Mac**: the tmux server outliving the job without `AbandonProcessGroup`; a real logout and second login; `launchctl enable` failing in an SSH-only session that has no `gui/<uid>` domain.

## macOS on-demand start job (`--via-launchd`)

`xk daemon start --via-launchd` and `xk daemon restart --via-launchd` (macOS only) start the daemon through a one-off launchd job, so the daemon, its tmux server and every agent are born in a launchd-created resource coalition instead of the caller's. macOS charges energy to the coalition a process was born into; coalitions are inherited on fork and survive tmux daemonizing and the parent's exit, so a daemon started as a child of the desktop app puts every agent in that app's coalition and Activity Monitor's Energy tab blames the app for agent CPU. The code is `internal/daemon/autostart/launchd_start.go` (`StartViaLaunchd(ctx)`, `launchdStart`), beside the LaunchAgent backend whose helpers it reuses.

- **Identity**: label `ai.shll.hexokit.daemon-start`, distinct from autostart's `ai.shll.hexokit.daemon`; plist `<state home>/launchd/ai.shll.hexokit.daemon-start.plist`, **never** under `~/Library/LaunchAgents`, so it never loads at login and registers no login item. Output goes to `<state home>/logs/daemon-start.log`.
- **Plist**: the autostart shape (the `ManagedMarker` comment; `[<login shell>, -lc, StartScript(rkPath, launchdInjectedEnv)]`, which runs `xk daemon start --if-not-running`; `RunAtLoad` and `AbandonProcessGroup` true; no `KeepAlive`) plus `EnvironmentVariables` → `PATH` set to the calling process's `PATH` when it is non-empty, XML-escaped. The caller's PATH matters because a launchd job otherwise starts with launchd's minimal PATH, which loses the Homebrew dirs the desktop shell appends, and tmux would not be found. Only `PATH` is carried; `RK_PORT`, `TMUX_TMPDIR` and the rest follow the login-shell model of autostart. A caller with a different `PATH` rewrites the plist and reloads the job.
- **Trigger**: `install` writes the plist when changed, then not loaded → `bootstrap gui/<uid> <plist>`; loaded and unchanged → `kickstart`; loaded and stale → `bootout` then `bootstrap`. A loaded, unchanged job already at `state = running` is neither kickstarted nor counted in the run baseline (`runs - 1`), so the wait completes on that in-flight run.
- **Wait**: the call records the log size and the pre-trigger `runs`, then polls `launchctl print <service>` every 250 ms until `runs` exceeds the baseline and the job's own `state` (the first `state =` line; nested endpoint lines are ignored) is `not running`. `last exit code` is parsed with `launchdLastExit`. The whole call (plist planning including `dscl`, every `launchctl` call and the wait) shares one 25 s context, so it fits inside the desktop's 30 s `RK_DAEMON_TIMEOUT_MS`. Exit 0 returns the log bytes appended since the trigger, which the CLI prints. A non-zero exit fails with `daemon start job exited <code>`, the last 20 log lines of this run and the log path; a missed deadline fails with `did not finish within 25s`, the same tail and the path.
- **Preconditions** (in `cmd/xk/daemon_start.go`, before any launchd call): off darwin the flag fails with `--via-launchd is only available on macOS`; on `start` it is mutually exclusive with `--force` (the job runs a fixed `--if-not-running` start, so port reclaim cannot ride it); a running daemon is decided in-process (`ErrAlreadyRunning`, or exit 0 printing `HexoKit daemon already running` under `--if-not-running`). Seams: `viaLaunchdGOOS`, `daemonIsRunningFn`, `startViaLaunchdFn`.
- **Seams**: `launchdStart` embeds `*launchd` (run, homeDir, uid, username, rkPath, logsDir) and adds `stateDir`, `now`, `sleep` and `pathEnv`. Tests drive it with a scripted fake `launchctl` and temp state and log directories; none reaches a real launchd, home directory or `launchctl`.
- **Verified**: on a throwaway rig a child of a scratch-plist job got a coalition different from the caller's and survived `bootout` (`AbandonProcessGroup`). The coalition id is read with `proc_pidinfo(pid, PROC_PIDCOALITIONINFO /* 20 */, …)`, `coalition_id[0]`; `responsibility_get_pid_responsible_for_pid` is not a usable signal because it reports "self" for every non-bundle process. The flag itself has not been exercised against the real `gui/<uid>` domain in the pipeline.

## Desktop recovery opt-in

The desktop shell's stopped local recover page on Linux shows the unchecked **Start at boot** checkbox beside **Start the daemon** (`canAutostartAtBoot` gates it: Linux only, hidden on macOS because its LaunchAgent is login-only). When checked, main runs `xk daemon autostart on` through `runRk` with an argument slice and timeout after the daemon starts and answers health. The run has no TTY, so rk takes unprivileged `enable-linger`, then `sudo -n`; no password prompt can hang it. The OS service manager starts the daemon at boot; the app never starts it on its own initiative. A registration failure — the login-shell tmux probe, or lingering refused — appears in a warning dialog (`The daemon started, but start at boot could not be enabled`, detail = rk's error with the exact `sudo loginctl enable-linger <user>` command) parented on the sender window after the successful connect, and does not undo that start/connect. Recover mode offers no Off control; `xk daemon autostart off` remains the disable path. See [desktop shell](/hexokit/desktop-shell.md) § Local Daemon Control.

Starting from both the app and launchd ends with one daemon: `xk daemon start` refuses a second one and the agent's `--if-not-running` reads that as success. A start race between the two can still record a non-zero `last exit code` while the daemon ends up running.

## Design Decisions

#### Non-interactive autostart refresh during `--post-swap`
**Decision**: `runUpdatePostSwap` queries `autostartBackendFn().Status` under a 15 s timeout and calls `On(ctx, OnOptions{Now: false, NonInteractive: true})` only when `st.IsActive() && st.Stale`, treating any failure as a non-fatal warning.
**Why**: `hexokit update --post-swap` runs unattended inside `shll update` or a daemon `rk-jobs:update` pane where a `sudo` prompt would hang; `st.IsActive()` already implies lingering is enabled on Linux, so `NonInteractive: true` prevents any interactive stall while automatically healing units whose binary path moved (e.g. Brew → `shll` migration), and reusing `autostartBackendFn` avoids duplicate seams.
**Rejected**: Introducing a second autostart backend seam in `upgrade.go`; omitting `NonInteractive: true` (risks hanging on strict polkit if lingering state races); failing `--post-swap` on an autostart refresh error after the binary swap already succeeded.
*Introduced by*: 261217-h8nm-resilient-update-restart-and-autostart-refresh

#### Support both Linux boot and macOS login autostart for autorestore
**Decision**: Both `autostart.Status.IsActive()` (backend) and `isAutostartEnabled()` (frontend) treat Linux `on (boot)` and macOS `login only (not boot)` as active autostart registrations (`summary != "" && !strings.HasPrefix(summary, "off")`).
**Why**: Users with LaunchAgent login autostart on macOS expect autorestore after reboot and login just like Linux users with systemd boot and lingering autostart, and sharing the exact summary predicate guarantees backend and frontend never disagree.
**Rejected**: Linux-only autorestore (excludes macOS users who already have the Settings Daemon autostart switch); duplicating platform field checks separately in Go and TypeScript (risks drift).
*Introduced by*: 261215-e3us-daemon-autorestore-on-reboot

#### A separate, non-login launchd job for user-initiated starts
**Decision**: User-initiated starts run through `ai.shll.hexokit.daemon-start`, a launchd job whose plist lives in the state home and is bootstrapped on demand, so the daemon and every tmux server and agent it spawns get a launchd-owned resource coalition. `On` and the start job share one install/trigger helper.
**Why**: The only supported way to get a fresh coalition is for launchd to spawn the process. The autostart job already does that, but registering it registers a login item, which is a separate opt-in. The start job is the same mechanism without the registration, and sharing the helper keeps one write-and-run path for both plists.
**Rejected**: Requiring the autostart LaunchAgent (a login item); `posix_spawnattr_setcoalition_np` (private and entitlement-gated); `launchctl submit` (deprecated, KeepAlive by default); a second copy of `On`'s write and trigger logic.
*Introduced by*: 261207-6am4-desktop-daemon-start-launchd-coalition

#### Settings autostart toggle keeps the OS service manager as sole source of truth
**Decision**: The Host page's HexoKit system card stays read-only, while **Settings → General → Daemon** exposes an interactive toggle backed directly by `GET/POST /api/daemon/autostart` (no `config.yaml` settings-registry key). `POST /api/daemon/autostart` calls `autostart.Backend.On` with `OnOptions{NonInteractive: true}` or `Off()` on both Linux and macOS and returns the refreshed status; failures (such as strict Linux polkit requiring an interactive `sudo` password for lingering) roll back cleanly and display the error plus copyable remediation commands inline.
**Why**: Autostart state lives in the OS service manager (`systemd`/`launchd`), not `config.yaml` — avoiding a registry key preserves a single source of truth without drift. Enabling from Settings works directly on macOS and on Linux hosts where unprivileged `loginctl enable-linger` or passwordless `sudo -n` succeeds; forcing `NonInteractive: true` prevents an HTTP call inside the daemon's tmux pane (where `/dev/tty` opens) from hanging on an unseen `sudo` prompt, while still surfacing the exact `sudo loginctl enable-linger <user>` fallback when needed.
**Rejected**: A `daemon_autostart` `config.yaml` settings-registry entry (second drifting source of truth); keeping Settings permanently read-only when macOS and polkit-open Linux hosts require no password; interactive `sudo` from an HTTP handler (blocks 2 min in the daemon's tmux pane).

#### Desktop recover Start carries an explicit boot opt-in on Linux
**Decision**: The stopped local recover page on Linux offers an unchecked **Start at boot** checkbox; a checked, successful Start invokes `xk daemon autostart on`, and registration failure is shown in a sender-window-parented warning dialog (`…start at boot could not be enabled`, detail = rk's error with the manual sudo command) without undoing the connection. macOS shows no checkbox.
**Why**: The checkbox addresses reboot recovery while keeping daemon startup user-initiated and OS-owned. A healthy daemon is the primary result, so a secondary registration error must remain visible without rolling it back. The label promises boot, which only the Linux backend delivers.
**Rejected**: A Host system-card mutation or settings-registry toggle (remote state mutation and a second source of truth); app-initiated startup; a macOS checkbox labelled login (the surface would again offer something other than boot); hiding the option behind a status probe; reporting registration failure only on a page that successful healing navigates away.
*Introduced by*: 261201-l2uq-desktop-dead-host-recovery-page; boot-only label: 261202-h8s5-autostart-on-means-boot

#### One `Status.Summary()` feeds CLI, doctor and UI
**Decision**: The state vocabulary is a method on `autostart.Status`; the CLI status text, the doctor row and the API's `summary` all call it.
**Why**: Three surfaces must say the same thing. `Status.Platform` (already populated by both backends) separates macOS login-only from Linux lingering states, so no extra API field is needed and every non-on Linux summary starts with `off` for prefix matching.
**Rejected**: Deriving the label separately in the frontend from raw fields (a second copy of the rules in TypeScript); a new `Status` field for the macOS case.
*Introduced by*: 261111-whzt-daemon-autostart-visibility; vocabulary: 261202-h8s5-autostart-on-means-boot

#### `on` enables lingering itself
**Decision**: Linux `on` ensures lingering (unprivileged `loginctl enable-linger`, then `sudo` with a TTY or `sudo -n` without) and rolls everything back with a non-zero exit when it cannot. `status` is on only for an enabled unit with lingering. There is no `--boot` flag.
**Why**: An `on` that succeeds while the daemon stays down after an unattended reboot is a false promise: on a headless box login-only means never. Lingering is not necessarily a privileged step `on` must leave to the user: polkit's `org.freedesktop.login1.set-self-linger` is open on Ubuntu 26.04 (systemd 259), so unprivileged `enable-linger` succeeds over ssh and from a desktop session. One command that either works or leaves nothing is the honest contract; the sudo fallback covers stricter polkit policies.
**Rejected**: Printing the `loginctl enable-linger` command as a hint and reporting a login-only registration as on (a dishonest state); a `--boot` flag (a second command shape and a copy-paste step for the common case).
*Introduced by*: 261202-h8s5-autostart-on-means-boot

#### `on` fails when the daemon would not find tmux
**Decision**: Linux `on` accepts shll's own tmux, else runs the login-shell tmux probe in a clean service-like environment, before installing anything, and fails when neither resolves.
**Why**: A bash login shell reads `~/.profile`, and an installer that writes `brew shellenv` only into `.bashrc` leaves tmux off the unit's PATH, so even with lingering the daemon dies at boot with `tmux not found`. rk usually runs from an interactive shell whose PATH already has Homebrew, so only a minimal environment shows what the unit will see. Failing before any write keeps "nothing installed" true.
**Rejected**: A warning with a successful `on` (reproduces the dishonest success); leaving it out of scope (the boot start would still silently fail); re-running the probe in `status` (read-only and cheap; a failed boot already shows as `last_exit_code`).
*Introduced by*: 261202-h8s5-autostart-on-means-boot

#### Subprocesses cancel with SIGTERM
**Decision**: Every autostart subprocess is cancelled with SIGTERM and a bounded `WaitDelay`.
**Why**: sudo restores the terminal's echo mode on SIGTERM. The default SIGKILL on a context timeout mid-password-prompt leaves the user's terminal with echo off.
**Rejected**: The default `exec.CommandContext` SIGKILL; no `WaitDelay` (a profile that backgrounds a process holding stdout would block `Wait` forever).
*Introduced by*: 261202-h8s5-autostart-on-means-boot

#### Linux unit name `hexokit-daemon.service`
**Decision**: The systemd user unit is `hexokit-daemon.service`.
**Why**: `off` must find the unit forever. The product name (the `hexokit` state/config homes and brew keg) is stable, while the binary name has drifted (rk ↔ run-kit). `rk-daemon` already names the tmux socket and session.
**Rejected**: `rk-daemon.service`, which is ambiguous next to the tmux socket/session of the same name and tied to the binary name.
*Introduced by*: 261111-rreg-linux-daemon-autostart-systemd

#### `--now` re-runs the oneshot with `systemctl --user restart`
**Decision**: `on` registers only. `--now` adds `restart`.
**Why**: A bare `start` on an already `active (exited)` RemainAfterExit unit does nothing, while `restart` re-runs ExecStart. Under `KillMode=process` with `--if-not-running`, S1 verified that a restart with the daemon up kills nothing and reads as success.
**Rejected**: `enable --now` / `start` (a silent no-op on an active unit); starting by default (gives `on` side effects and breaks the symmetry with `off` never stopping).
*Introduced by*: 261111-rreg-linux-daemon-autostart-systemd

#### Idempotent start flag instead of grepping status text
**Decision**: Registrations run `xk daemon start --if-not-running`, backed by the `daemon.ErrAlreadyRunning` sentinel.
**Why**: `xk daemon start` exits 1 against a live daemon, and `xk daemon status` exits 0 either way. S1's L7 worked around that with `start || status | grep "^Daemon: *running"`, which ties the unit to display text. The flag keeps L7's semantics (success when the daemon is up, failure when rk is missing) without depending on output text.
**Rejected**: L7's grep (couples the unit to display text); `ExecStart=-…` (S1's L6, which hides real failures such as a missing rk).
*Introduced by*: 261111-rreg-linux-daemon-autostart-systemd

#### Login shell from passwd, resolved at `on` time
**Decision**: The Linux backend takes the shell from `getent passwd` field 7, writes it as an absolute path, and reports drift as `stale`.
**Why**: `$SHELL` reflects whatever shell ran rk, not the account's login shell. An absolute path can be validated (executable, not `nologin`/`false`, unquoted-safe) and compared byte-for-byte in `status`.
**Rejected**: systemd's `%s` specifier, which follows `chsh` automatically but can't be validated or reported, and silently runs a `nologin` shell; `$SHELL`, which is the wrong source.
*Introduced by*: 261111-rreg-linux-daemon-autostart-systemd

#### Bootstrap only with --now on macOS
**Decision**: `on` writes and enables the LaunchAgent. Only `on --now` runs `launchctl bootstrap` (or `kickstart` when the job is already loaded).
**Why**: With `RunAtLoad`, a bootstrap runs the job immediately, so an unconditional bootstrap would start the daemon on every `on`, breaking the shared "register only unless `--now`" contract. launchd loads `~/Library/LaunchAgents` at login anyway.
**Rejected**: Bootstrapping on every `on`, which is the plan brief's literal wording.
*Introduced by*: 261111-qdxp-macos-daemon-autostart-launchagent

#### Shared surface as one byte-identical commit, backends self-register
**Decision**: The platform-neutral code (the interface, documents, registry, CLI and start script) ships as one commit carried unchanged by both platform PRs. Each backend lives in its own file, registers from `init()`, prefixes every package-level identifier with its manager name (`launchd…`, `systemd…`), and uses no build tags.
**Why**: The Linux and macOS backends were built in parallel. With an identical shared commit, whichever PR merges second drops it on rebase (same patch-id). Self-registration keeps each PR compiling on its own. Prefixed names keep the two files from colliding inside one package. Without build tags, both backends are tested on Linux CI.
**Rejected**: `_darwin.go`/`_linux.go` build tags, because the macOS backend would then never compile or run in CI. A shared selector that names both constructors, because each PR would fail to compile without the other.
*Introduced by*: 261111-qdxp-macos-daemon-autostart-launchagent
