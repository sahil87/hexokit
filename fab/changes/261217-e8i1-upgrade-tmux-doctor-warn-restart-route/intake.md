# Intake: Safe Detached `xk mux upgrade-tmux`, `[WARN]` Doctor Tier & Restart Route Preservation

**Change**: 261217-e8i1-upgrade-tmux-doctor-warn-restart-route
**Created**: 2026-12-17

## Origin

> Execute step H2 (Detached xk mux upgrade-tmux command; concise [WARN] doctor tier exit 0 for stale autostart and older tmux servers; frontend route preservation across daemon restart) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H2 Brief.

This change implements **Step H2** (Wave 1, parallel with `T1`, `S1`–`S3`, and `H1`) of the plan `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md`, derived from a live `v3.43.4` → `v4.0.5` upgrade walkthrough on `dev-ws-sahil-03`. All architectural decisions are locked in the plan's **Decisions Already Taken** and **Operator Execution Rules** sections; file ownership is disjoint from `H1` (`internal/selfpath/`, `internal/updatecheck/`, `api/update.go`, `api/restart.go`, `internal/daemon/jobs.go`, `cmd/xk/upgrade.go`) and Wave 2 `H3` (`cmd/xk/agent_setup.go`, `cmd/xk/doctor.go`'s tmux-guard row, `configs/tmux/pinned-version.env`).

## Why

Walking a live host through upgrading HexoKit to `v4.0.x` with managed `sahil87/tmux` (`3.8a-hk3`) exposed three concrete UX gaps in HexoKit itself:

1. **No safe single command to upgrade running stock-`3.8a` tmux servers onto `3.8a-hk*`:**
   After `shll update` installs managed `tmux 3.8a-hk3`, servers already running stock `3.8a` are not killed automatically (by design, to avoid interrupting active sessions). Today `xk doctor` instructs users to paste a 4-command chain:
   `xk daemon stop && tmux -L <server> kill-server && xk mux snapshot restore <server> --resume && xk daemon start`.
   If a user runs that chain from **inside** `<server>` or HexoKit's web terminal, `kill-server` kills their own shell mid-chain — leaving the server dead, unrestored, and the daemon stopped.
2. **`xk doctor` hides actionable upgrade/autostart hygiene under `[ OK ]` and dumps a multi-server wall of text:**
   When 6 workspace servers are still on stock `3.8a` (behind installed `3.8a-hk3`) or `hexokit-daemon.service` has a stale binary path, `xk doctor` prints 6 repeated multi-clause sentences and marks both rows `[ OK ]`, ending with `All checks passed.`. Users miss real hygiene items, while flipping those rows to `[FAIL]` would break exit-0 doctor contracts for advisory states.
3. **Daemon restart bounces open `/$server/$window` tabs back to Host Overview (`/`):**
   During `hexokit update --post-swap`, `Restart HexoKit…`, or `xk daemon restart`, `/ws/state` drops and reconnects. In `SessionProvider` (`app/frontend/src/contexts/session-context.tsx`), `onGone` and the 3s disconnect fallback call `fetchServers()`, while `AppShell` (`app/frontend/src/app.tsx`) evaluates `resolveServerView(server, servers, pendingServer, serversLoaded)` and `exitedExternally` with no reconnect grace window. A transiently empty or partial server list during daemon restart immediately flips `serverView` to `"not-found"` and calls `navigate({ to: "/", replace: true })` (or switches to another workspace), kicking the user off their active terminal tab.

Without these three fixes, users moving onto v4 and `sahil87/tmux` face self-killed shells during tmux upgrades, noisy/misleading doctor diagnostics, and disorienting route bounces on every daemon restart.

## What Changes

### 1. Detached `xk mux upgrade-tmux` (`app/backend/cmd/xk/upgrade_tmux.go`, registered in `app/backend/cmd/xk/mux.go`)

Add a new `mux` server-ops subcommand (registered in `muxGroupServerOps` in `newMuxCmd()`, with `muxRejectInheritedServerFlag` rejecting an explicitly-passed `-L/--server`, and NOT added to `mcp.Table` — add `"mux upgrade-tmux"` to `neverTools` in `internal/mcp/policy.go` so it is never exposed over MCP).

#### CLI Surface & Validation
```
xk mux upgrade-tmux [<server> | --all] [--no-resume] [--yes] [--json]
```
Plus a hidden internal worker flag `--_detached-run` (hidden from `--help` and `help-dump`) and a hidden `--_targets` / positional-args pass-through so the detached child executes the teardown/restore sequence out-of-process.

- **Arguments & flags**:
  - `Args`: `usageArgs(cobra.MaximumNArgs(1))` (pre-wrapped at construction because root's init loop only wraps direct children).
  - Require **either** a single `<server>` positional argument **or** `--all` — neither or both is a usage error (exit `2`, via `usageError`).
  - When `<server>` is given, validate via `validate.ValidateServerName(server)` before any tmux/filesystem call (exit `2` on invalid name).
  - `--no-resume` (`bool`, default `false`): pass `ResumeAgents: false` to `snapshot.RestoreWithOptions` (default restores with `ResumeAgents: true`, matching `--resume` on `xk mux snapshot restore`).
  - `--yes` / `-y` (`bool`, default `false`): skip interactive confirmation (required when stdin is not a TTY).
  - `--json` (`bool`, default `false`): emit a single standard `outputSink.Envelope` JSON receipt to stdout (Toolkit Principle 2).
  - `--_detached-run` (`bool`, hidden): internal worker mode spawned by the foreground command; also accepts `--_delay-ms <int>` (hidden, default `500`, overrideable in tests) and `--_log <path>` (hidden) as needed so tests can drive the worker directly without sleeping unnecessarily.

#### Version Inspection & Filtering
1. Probe the on-disk `tmux` binary via `tmux.CurrentVersion(ctx)` (through a package-level seam `upgradeTmuxCurrentVersionFn`). If the binary version cannot be determined, fail fast with an actionable operational error (exit `1`).
2. Enumerate live tmux servers via `tmux.ListServers(ctx)` (seam `upgradeTmuxListServersFn`).
   - If `<server>` was named and is not live, return an actionable operational error (exit `1`, e.g., `tmux server "<server>" is not running`).
   - If `--all` was passed, inspect every live server (skipping `rk-test-*` test sockets so a running test suite is never killed).
3. For each candidate server, probe its live version via `tmux.ServerVersion(ctx, name)` (seam `upgradeTmuxServerVersionFn`) and compare against the installed binary version.
   - Select servers whose running version differs from (is behind / `sv.OlderThan(binary)` or differs from `binary.Raw` — specifically `sv.OlderThan(binary)` per `tmux.Version.OlderThan` where stock `3.8a` is older than `3.8a-hk3` and `3.8a-hk1` is older than `3.8a-hk3`, and also `sv.Raw != binary.Raw` when both parse so a server on a different build upgrades cleanly; skip servers where `sv.Raw == binary.Raw` or `!sv.OlderThan(binary)` when newer). Specifically per the plan brief: compare each server's `#{version}` against installed `tmux -V`, filtering to servers whose version differs / is older than the installed binary.
   - Separate targets into `nonDaemon` user servers and `daemonBehind bool` (`daemon.ServerSocket` = `"rk-daemon"`).
   - If zero servers need upgrading, print `All tmux servers are already on <ver>.` (or JSON receipt `{upgraded: [], skipped: [...], target_version: "<ver>", detached: false}` under `--json`) and exit `0` without prompting or touching anything.

#### Interactive Confirmation (matching `xk gui off` posture)
- Unless `--yes` is set:
  - Query session and tab (window) counts for each target non-daemon server (best-effort via `tmux.ListSessions` / `tmux.ListWindows` or `snapshot.CaptureServer` preview) so the confirmation clearly shows the blast radius.
  - If stdin is not a TTY (`!upgradeTmuxStdinTTYFn(cmd.InOrStdin())`), refuse immediately with exit `1` and an actionable error naming `--yes` (e.g., `refusing to upgrade tmux servers without a TTY — re-run with --yes`).
  - On a TTY, print the affected server list (each server's name, current version → target version, and session/tab count; note `rk-daemon` if it is also behind), state that sessions will be snapshotted, briefly disconnected, and restored (`with agent resume` unless `--no-resume`), and prompt `Continue? [y/N]`. On decline, exit `1` (`aborted`) touching nothing.

#### Pre-Detach Snapshot & Detached Spawn
1. Before spawning the detached worker, resolve the snapshot store (`newSnapshotStore()`) and capture + write fresh layout snapshots (`snapshot.CaptureServer` + `store.Write`) for every target **non-daemon** server. If capturing a target non-daemon server fails, abort before killing anything (fail-closed — never destroy a server whose layout could not be snapshotted).
2. Resolve the log file path: `filepath.Join(logsDir, "upgrade-tmux.log")` via `apphome.LogsDir()` (creating the directory if needed).
3. Resolve the current `hexokit` executable (`os.Executable()` / `selfpath.StableFor` via seam `upgradeTmuxExecutableFn`) and spawn a **detached** child process:
   - `SysProcAttr: &syscall.SysProcAttr{Setsid: true}` (survives `SIGHUP` and `tmux kill-server` killing the caller's pane/session/server).
   - `Stdin: nil` (`/dev/null`), `Stdout` and `Stderr` redirected to `<logsDir>/upgrade-tmux.log` (opened with `O_CREATE|O_WRONLY|O_APPEND`, mode `0600`).
   - Argv: `<hexokit> mux upgrade-tmux --_detached-run [--no-resume] [--_include-daemon] <server1> [<server2> ...]` (explicit argument slice via `exec.Command` — Constitution §I: never a shell string).
   - Start (`cmd.Start()`) and immediately `Release()` the child without waiting for teardown to finish.
4. Print immediate feedback and exit `0`:
   - Human (stderr/stdout per Toolkit Principle 2 — data receipt on stdout via `sink.Dataf`):
     `Upgrading tmux servers (<list>) in background (log: <path>). Open terminals will briefly disconnect and restore automatically.`
   - `--json`: standard `sink.Envelope` receipt on stdout:
     ```json
     {
       "ok": true,
       "result": {
         "detached": true,
         "target_version": "3.8a-hk3",
         "servers": ["work", "rk-daemon"],
         "resume": true,
         "log_path": "/home/user/.local/state/hexokit/logs/upgrade-tmux.log"
       }
     }
     ```

#### Detached Worker Teardown & Restore Order (`--_detached-run`)
Runs inside the `Setsid` detached child with timestamped progress logged to stdout/stderr (`upgrade-tmux.log`):
1. Sleep briefly (`500 ms` default, configurable via hidden `--_delay-ms` for tests) so the parent CLI has flushed output and exited before its enclosing tmux server is killed.
2. Load `installSnapshotResumableFromCache(ctx)` so `snapshot.RestoreWithOptions` knows which agent CLIs are resumable from `gigfacts`.
3. Execute the safe `[6n6g]` teardown order:
   - **Step A**: Remember whether the daemon was running (`daemon.IsRunning()`). Call `daemon.Stop()` so all `tmuxctl` control-mode clients detach cleanly before any `kill-server` runs (prevents hung-on-exit tmux servers).
   - **Step B**: For each target **non-daemon** server `s`, call `tmux.KillServer(s)` (all tmux calls via `internal/tmux`, Constitution §I).
   - **Step C**: If `rk-daemon` is in the upgrade set (`--_include-daemon`), call `tmux.KillServer(daemon.ServerSocket)` (equivalent to cycling `rk-daemon` like `--full`).
   - **Step D**: Bounded poll (up to `5 s`, e.g. `100 ms` interval) waiting for every killed server's socket to stop answering / unlink (probe via `tmux.ServerAlive` / socket stat; if dead socket file lingers after server stops answering, remove the stale socket file via `os.Remove(filepath.Join(tmux.SocketDir(), s))` so the new server binds cleanly).
   - **Step E**: For each killed **non-daemon** server `s`, load its freshly saved latest snapshot from `store.LoadLatest(s)` and run `snapshot.RestoreWithOptions(restoreCtx, s, snap, snapshot.RestoreOptions{ResumeAgents: !noResume})` under a bounded per-server timeout (e.g. `60 s`, matching `api/recovery.go`). Continue restoring remaining servers if one server fails (log the error; snapshot remains intact in Recovery).
   - **Step F**: If the daemon was running before Step A (or `rk-daemon` was upgraded), call `daemon.Start()` to bring `rk-daemon` back up on the new `tmux` binary.

All side-effecting calls in `upgrade_tmux.go` sit behind package-level seams (`upgradeTmuxCurrentVersionFn`, `upgradeTmuxListServersFn`, `upgradeTmuxServerVersionFn`, `upgradeTmuxCaptureFn`, `upgradeTmuxKillServerFn`, `upgradeTmuxWaitSocketFn`, `upgradeTmuxRestoreFn`, `upgradeTmuxDaemonIsRunningFn`, `upgradeTmuxDaemonStopFn`, `upgradeTmuxDaemonStartFn`, `upgradeTmuxSpawnDetachedFn`, `upgradeTmuxStdinTTYFn`) so unit tests verify every branch deterministically, alongside live-tmux integration tests on throwaway `rk-test-*` sockets.

### 2. Concise `[WARN]` Tier in `xk doctor` (`app/backend/cmd/xk/doctor.go`)

#### Data Model & Rendering
- Add `Warn bool` (`json:"warn,omitempty"`) to `doctorCheck`:
  ```go
  type doctorCheck struct {
      Name string `json:"name"`
      OK   bool   `json:"ok"`
      Warn bool   `json:"warn,omitempty"`
      Hint string `json:"hint,omitempty"`
      Note string `json:"note,omitempty"`
      failLabel string
  }
  ```
  - **Exit code contract**: A check with `OK: true, Warn: true` does **NOT** flip `report.OK` to `false`. `xk doctor` exits **`0`** when all checks are `OK` (even with warnings), preserving exit-0 script compatibility.
  - **`--json` compatibility**: Additive `warn` boolean field with `omitempty` (absent when `false`), keeping `ok: true` and `checks[].ok: true`.
  - **Human rendering (`runDoctor`)**:
    - Detect whether `stderr` is a TTY (`isTerminalWriter(stderr)` — checking `*os.File` char-device mode, mirroring `isTerminal` on `io.Reader` and respecting `NO_COLOR`).
    - When `c.OK && c.Warn`: render `  [WARN] %s — %s\n` (with `[WARN]` wrapped in amber ANSI `\x1b[33m[WARN]\x1b[0m` **only** when stderr is a TTY and `NO_COLOR` is unset; plain `[WARN]` on pipes/non-TTY/demos/tests). Under `--quiet`, `[WARN]` chatter drops like `[ OK ]` (or wait — let's check Principle 9: `runDoctor` uses `sink.Notef` for `[ OK ]` and ungated `stderr` only for `[FAIL]`; routing `[WARN]` through `sink.Notef` keeps `--quiet` silent on exit-0 runs).
    - Summary line at the end of `runDoctor`:
      - When `!report.OK`: returns error (`one or more dependency checks failed`, exit `1`) — unchanged.
      - When `report.OK` and warning count `W > 0`: `sink.Notef("\nAll checks passed (%d warning(s)).\n", W)` (or exact singular/plural? Note the plan explicitly specifies: `All checks passed (<W> warning(s)).` — match the plan's exact string `All checks passed (%d warning(s)).`).
      - When `report.OK` and `W == 0`: `sink.Notef("\nAll checks passed.\n")` — unchanged.

#### Two Advisory States Promoted to `Warn: true`
1. **Stale autostart registration (`autostartCheck`)**:
   - When `s.Stale` is `true`, set `check.Warn = true` alongside the existing note fragment `registration stale — re-run 'xk daemon autostart on'`.
   - Non-stale states (`off`, `on (boot)`, `login only (not boot)`, `unavailable`) keep `Warn: false`.
2. **Older running tmux servers (`tmuxVersionCheck` / `tmuxDriftNotes`)**:
   - Replace the per-server wall of text in `tmuxDriftNotes(binary)` with a single concise summary when 1 or more live servers are strictly older (`sv.OlderThan(binary)`):
     - Set `check.Warn = true` on the `tmux` `doctorCheck`.
     - Format the summary in `check.Note` as:
       `<ver>; <N> running server(s) on older tmux (<server1>: <v1>, <server2>: <v2>, …) — upgrade at a quiet moment with: xk mux upgrade-tmux --all`
     - Cap/sort server order deterministically (preserving `ListServers` sorted order). If ONLY `rk-daemon` is older, `<N> running server(s) on older tmux (rk-daemon: <v1>) — upgrade at a quiet moment with: xk mux upgrade-tmux --all` (or `xk daemon restart --full` works too; `xk mux upgrade-tmux --all` handles both user servers and `rk-daemon` uniformly in one command!).
     - When zero servers are older (no drift), `check.Warn` stays `false` and `check.Note` remains `<ver>` (or below-floor hint).
     - Update existing `doctor_test.go` assertions for the new concise drift summary and `[WARN]` rendering, and update `app/backend/tests/demo/doctor-tmux-fork-drift.demo` if its grep pattern needs adjustment (note: `grep '\] tmux —'` already matches BOTH `[ OK ] tmux —` and `[WARN] tmux —`!).

### 3. Frontend Route Preservation Across Daemon Restart (`app/frontend/src/`)

#### Root Cause & Design
Currently, when an open `/$server/$window` (or `/$server`) tab experiences a daemon restart:
1. `/ws/state` (`StateSocket`) drops (`onConnectionChange(false)`), and either:
   - the shutting-down daemon emits `gone` (`onGone(key)`) or the 3s disconnect fallback fires `fetchServers()`, OR
   - the socket reconnects (`onConnectionChange(true)`) while the restarted daemon's `/api/servers` transiently returns `[]` or a partial list (e.g. while tmux servers are still restoring or being enumerated).
2. `SessionProvider` sets `servers` to the transient empty/partial list while `serversLoaded` remains `true`.
3. `AppShell` (`app.tsx`) computes `serverView = resolveServerView(server, servers, pendingServer, serversLoaded)` → `"not-found"`, sees `wasLiveServerRef.current === server` → `exitedExternally === true`, and immediately executes `navigate({ to: "/", replace: true })` + `addToast('Workspace "<server>" closed')`.

#### Grace Window Mechanism
- Define a named constant `RECONNECT_ROUTE_GRACE_MS = 15_000` (15 seconds).
- Track a **reconnecting / reconnect-grace** state in `SessionProvider` (`app/frontend/src/contexts/session-context.tsx`) exposed on `SessionContextValue` (e.g. `reconnecting: boolean`, defaulting to `false` in test helpers):
  - **Entry**:
    - Once the socket has connected at least once (`hasConnectedOnceRef.current === true`), any socket drop (`onConnectionChange(false)`) enters the reconnecting state (`setReconnecting(true)`) and starts/refreshes a bounded `RECONNECT_ROUTE_GRACE_MS` (15 s) grace timer (kept alive while the socket stays down, and once `onConnectionChange(true)` reconnects, starts a fresh bounded post-reconnect settle window / triggers `fetchServers()` so a restored server list arrives).
    - Specifically:
      - While the socket is **disconnected** after having been connected: `reconnecting` is `true` (holding the route so a disconnect never bounces the user to `/`).
      - When the socket **reconnects** (`onConnectionChange(true)` after a disconnect): trigger `eventRef.current.fetchServers()` so the server list refreshes immediately against the new daemon, and keep `reconnecting` true for up to `RECONNECT_ROUTE_GRACE_MS` (15 s) OR until the first settled post-reconnect server snapshot arrives containing the currently viewed server (or a non-empty settled snapshot after reconnect if we're not on a missing server — specifically: hold the route while disconnected, and after reconnect hold until either `currentServer` is present in `servers` OR the 15 s grace window expires).
      - **Important**: Distinguish a genuine live `server-gone` (socket stays connected, never dropped, backend sends `op: "gone"` for a killed workspace) from a daemon restart (socket drops and reconnects)! When the socket is healthy and connected (`!reconnecting`), a live `onGone` + `fetchServers()` still auto-switches immediately to the fallback workspace / `/` — zero regression on genuine workspace kill/exit.
- Update `resolveServerView` (and/or `AppShell`'s guard in `app.tsx`):
  - Add an optional `reconnecting = false` parameter to `resolveServerView(server, servers, pendingServer, serversLoaded, reconnecting = false)`:
    - If `servers.some((s) => s.name === server)` → `"view"`.
    - If `server === pendingServer` → `"waiting"`.
    - If `reconnecting` (and `wasLiveServerRef` saw this server, or while reconnecting on any `/$server` route) → `"view"` (hold the route — do NOT return `"not-found"` and do NOT trigger `exitedExternally` or redirect to `/`).
    - If `serversLoaded` → `"not-found"`.
    - Otherwise → `"view"`.
  - Also verify `computeKillRedirect` in `app.tsx` / `lib/navigation.ts`: it already returns `null` when `!isConnected` (and during reconnect before the server's slice re-acks with `sessionsReceived`, `isConnected` is false or `sessions` shouldn't trigger a spurious kill redirect — verify `exitedExternally` and `computeKillRedirect` both stay silent while `reconnecting` is true and the server hasn't re-acked yet).
  - Verify `applyVersion` reload guard (`session-context.tsx`): when a daemon restarts with a new `boot` or `version`, `location.reload()` reloads the **same** URL (`/$server/$window`) — and because `exitedExternally` did NOT bounce the URL to `/` before the reload, the browser reloads right back onto `/$server/$window`! And when the daemon reconnects with the same version/boot (e.g. `dev` mode or simulated SSE/WS drop without process swap), the tab stays put on `/$server/$window` and `RelayMux` transparently reconnects its terminal WebSocket.
  - Also check `fetchServers()` on transient network error: it already catches and preserves existing `servers`, and with `reconnecting` held across the drop + post-reconnect grace window, even a transiently empty `[]` response from `/api/servers` right after restart will not bounce the tab for up to 15 s (and the periodic/reconnect `fetchServers` retry during the grace window, e.g. on socket reconnect and on `ack`, picks up the servers as soon as they appear).

### 4. Tests & PR Evidence

- **Backend unit & integration tests**:
  - `app/backend/cmd/xk/upgrade_tmux_test.go`:
    - Usage validation: neither `<server>` nor `--all` (exit 2), both `<server>` and `--all` (exit 2), invalid server name (exit 2), inherited `-L` rejected (exit 2).
    - Version comparison: already-current servers skipped cleanly with exit 0; stock `3.8a` vs `3.8a-hk3` selected; `rk-daemon` flagged when behind; `rk-test-*` skipped under `--all`.
    - Confirmation posture: non-TTY without `--yes` exits 1 naming `--yes`; TTY decline exits 1 without spawning; `--yes` skips prompt.
    - Pre-detach snapshot failure aborts fail-closed without spawning or killing.
    - Detached spawn invokes `Setsid: true` with log redirect and prints receipt (human + `--json`).
    - Detached worker (`--_detached-run`) verifies exact `[6n6g]` teardown order: `daemon.Stop` → `KillServer(nonDaemon)` → `KillServer(rk-daemon)` (only when behind) → socket wait → `RestoreWithOptions(ResumeAgents: true|false)` → `daemon.Start`, plus per-server restore error resilience (server 1 failing still restores server 2 and restarts daemon).
    - Live-tmux integration test on throwaway `rk-test-*` socket(s) exercising snapshot capture → kill → socket wait → restore (`--resume` and `--no-resume`) end-to-end.
  - `app/backend/cmd/xk/doctor_test.go`:
    - `[WARN]` rendering on non-TTY (plain `[WARN]`) and TTY (amber ANSI, suppressed under `NO_COLOR`).
    - Exit code remains `0` when checks have `OK: true, Warn: true`.
    - Summary line prints `All checks passed (<W> warning(s)).` when `W > 0`, and `All checks passed.` when `W == 0`.
    - `--json` includes `"warn": true` on warning checks, omits `warn` on clean checks, keeps top-level `ok: true` and `result.ok: true`.
    - `autostartCheck`: `Stale: true` sets `Warn: true`; non-stale keeps `Warn: false`.
    - `tmuxVersionCheck` / `tmuxDriftNotes`: multiple older servers collapse into one concise summary pointing at `xk mux upgrade-tmux --all` with `Warn: true`; zero older servers keeps `Warn: false`.
  - `app/backend/internal/mcp/policy_test.go`: verify `mcp.Resolve` stays green and `mux upgrade-tmux` is not exposed.
- **Frontend unit & Playwright e2e tests**:
  - `app/frontend/src/app.test.tsx`: `resolveServerView` holds `"view"` while `reconnecting: true` even when `serversLoaded: true` and `servers` is empty; flips to `"not-found"` once `reconnecting` ends and server is still absent.
  - `app/frontend/src/contexts/session-context.test.tsx`: socket drop sets `reconnecting: true`; reconnect triggers `fetchServers()` and holds `reconnecting` through the 15 s grace window until target server reappears or timer expires; live `onGone` without disconnect does NOT enter `reconnecting` and still flips promptly.
  - Playwright e2e spec in `app/frontend/tests/e2e/` (with `Proves:` / `Steps:` JSDoc per Constitution § Test Intent Comments): open `/$server/$window`, simulate `/ws/state` disconnect + transient empty `/api/servers` + reconnect returning the server, prove the browser stays on `/$server/$window` (never redirected to `/`) and terminal reconnects cleanly, while a genuine live workspace kill still redirects as before.
- **PR Evidence (`just demo` — Constitution § PR Evidence)**:
  - CLI demo transcript: `app/backend/tests/demo/upgrade-tmux-doctor-warn.demo` covering `xk doctor` (concise `[WARN]` output on older tmux server + exit 0) and `xk mux upgrade-tmux --help` (and `--all` dry/no-op check).
  - Web demo recording: `app/frontend/tests/demo/restart-route-preserve.demo.ts` (desktop + mobile) demonstrating `/$server/$window` route preservation across a simulated daemon restart / WS reconnect.
- **Verification gates**: `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just test-e2e`.

## Affected Memory

- `hexokit/architecture/cli`: (modify) Document the new `xk mux upgrade-tmux` command (detached `Setsid` teardown/restore order, flags, confirmation posture, JSON receipt, `neverTools` MCP exclusion) and the updated `xk doctor` `[WARN]` tier (exit 0, amber TTY / plain non-TTY rendering, summary warning count, concise multi-server tmux drift summary pointing at `xk mux upgrade-tmux --all`, and `Warn: true` on stale autostart).
- `hexokit/daemon-autostart`: (modify) Note that `xk doctor`'s `daemon autostart` row renders `[WARN]` (exit 0, `OK: true, Warn: true`) when `Status.Stale` is true.
- `hexokit/ui/routes-and-shell`: (modify) Document the 15 s reconnect route-preservation grace window in `SessionProvider` / `resolveServerView` so daemon restarts do not bounce open `/$server/$window` tabs back to `/` on transient empty/reconnecting server lists while preserving immediate fallback on live `server-gone`.

## Impact

- **Backend CLI**:
  - `app/backend/cmd/xk/upgrade_tmux.go` (new) + `app/backend/cmd/xk/upgrade_tmux_test.go` (new)
  - `app/backend/cmd/xk/mux.go` (register `newMuxUpgradeTmuxCmd()` in `muxGroupServerOps`, update `Short`/`Long` help)
  - `app/backend/cmd/xk/doctor.go` + `app/backend/cmd/xk/doctor_test.go` (`Warn bool` on `doctorCheck`, `[WARN]` rendering, summary warning count, `autostartCheck` stale warn, concise `tmuxDriftNotes`)
  - `app/backend/internal/mcp/policy.go` (add `"mux upgrade-tmux"` to `neverTools`)
  - `app/backend/tests/demo/upgrade-tmux-doctor-warn.demo` (new) + verify `app/backend/tests/demo/doctor-tmux-fork-drift.demo`
- **Frontend SPA**:
  - `app/frontend/src/contexts/session-context.tsx` + `app/frontend/src/contexts/session-context.test.tsx` (`reconnecting` state + 15 s bounded grace window + reconnect `fetchServers`)
  - `app/frontend/src/app.tsx` + `app/frontend/src/app.test.tsx` (`resolveServerView` / `exitedExternally` respecting `reconnecting`)
  - `app/frontend/tests/e2e/restart-route-preserve.spec.ts` (new)
  - `app/frontend/tests/demo/restart-route-preserve.demo.ts` (new)
- **No overlap** with Wave 1 `H1` or Wave 2 `H3` files.
- **No new routes, no database, no shell strings** (Constitution §I, §II, §IV, §VI).

## Open Questions

None — all design decisions for H2 are locked in `/home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md` (§ Decisions Already Taken and § Step Specifications — H2).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Add `xk mux upgrade-tmux <server>` / `--all` (`--no-resume`, `--yes`, `--json`) backed by a `Setsid`-detached internal `--_detached-run` worker logging to `<logsDir>/upgrade-tmux.log` | Locked in plan Decisions & H2 Brief; survives `kill-server` on caller's own server or web terminal | S:95 R:85 A:95 D:95 |
| 2 | Certain | Execute `[6n6g]` teardown/restore order: snapshot before detach → `daemon.Stop()` → `tmux kill-server` on non-daemon targets → `tmux kill-server` on `rk-daemon` if behind → wait up to 5 s for socket unlink → `snapshot.RestoreWithOptions(..., ResumeAgents: !noResume)` → `daemon.Start()` | Locked in plan H2 Brief; prevents hung tmux servers held by control clients and restores agents on new tmux binary | S:95 R:85 A:95 D:95 |
| 3 | Certain | Confirmation posture matches `xk gui off`: interactive `[y/N]` prompt on TTY showing affected servers and session/tab counts; non-TTY without `--yes` fails fast (exit 1) naming `--yes`; invalid/conflicting args exit 2 | Locked in plan H2 Brief and Toolkit CLI Principle 1 & 4 | S:90 R:90 A:95 D:95 |
| 4 | Certain | Exclude `xk mux upgrade-tmux` from `mcp.Table` (add to `neverTools`) | Destructive server-lifecycle command that stops the daemon and kills tmux servers; mirrors `daemon` / `update` / `mux guard` exclusion in `internal/mcp/policy.go` | S:80 R:95 A:95 D:90 |
| 5 | Certain | Add `Warn bool` (`json:"warn,omitempty"`) to `doctorCheck`, rendering `[WARN]` (amber ANSI on TTY unless `NO_COLOR`, plain otherwise) while keeping `OK: true` and exit code `0`, with summary `All checks passed (<W> warning(s)).` when `W > 0` | Locked in plan Decisions & H2 Brief; advisory warnings must never break exit-0 doctor scripts | S:95 R:90 A:95 D:95 |
| 6 | Certain | Mark exactly two advisory states `Warn: true` in `xk doctor`: stale autostart (`s.Stale`) and running tmux servers older than installed `tmux` (collapsed into one concise summary pointing at `xk mux upgrade-tmux --all`) | Locked in plan H2 Brief; leaves unrelated informational rows unchanged and avoids overlap with H3's tmux-guard row | S:95 R:90 A:95 D:95 |
| 7 | Certain | Hold `/$server/$window` (and `/$server`) route in `SessionProvider` + `resolveServerView` across `/ws/state` disconnect/reconnect for a bounded 15 s grace window (clearing once the viewed server appears in a post-reconnect snapshot or timer expires), while keeping live connected `server-gone` fallback immediate | Locked in plan Decisions & H2 Brief; prevents daemon restart from bouncing open tabs to `/` without regressing external workspace close handling | S:90 R:85 A:90 D:90 |
| 8 | Confident | Skip `rk-test-*` sockets when `xk mux upgrade-tmux --all` enumerates live servers | Matches codebase `tmux.IsTestServerName` exclusion across snapshotter and daemon so `--all` never kills concurrent test rigs | S:60 R:85 A:85 D:75 |
| 9 | Confident | Under `--quiet`, `xk doctor` drops `[WARN]` rows and the warning summary along with `[ OK ]` rows via `sink.Notef` (only `[FAIL]` rows survive `--quiet`) | Follows Toolkit Principle 9 & existing `runDoctor` contract where exit-0 runs are silent under `--quiet` and only failures write to ungated stderr | S:55 R:85 A:80 D:70 |

9 assumptions (7 certain, 2 confident, 0 tentative, 0 unresolved).
