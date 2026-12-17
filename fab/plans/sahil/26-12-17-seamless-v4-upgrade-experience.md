# Seamless v4 Upgrade Experience & Native `tmux` Guard (`shll` + `hexokit` + `sahil87/tmux`)

> Plan doc, written 2026-12-17 from a live upgrade walkthrough on `dev-ws-sahil-03` (`v3.43.4` → `v4.0.5`)
> during a `/fab-discuss` session in `hexokit`.
> Spans **`shll`** (`/home/sahil/code/sahil87/shll`), **`hexokit`** (`/home/sahil/code/sahil87/hexokit`),
> and **`sahil87/tmux`** (`hexokit` branch).
>
> **Status (2026-12-17).** Ready for operator execution. All 6 Wave 1 changes (`T1`, `S1`, `S2`, `S3`, `H1`, `H2`)
> touch disjoint files/repos and run in **full parallel**, followed by Wave 2 (`H3` once `T1` cuts `v3.8a-hk4`)
> and Wave 3 releases (`R1`, `R2`).

---

## Problem (Observed Live on `ws-03` & Test Hosts)

Walking a live `v3.43.4` host (`dev-ws-sahil-03`) through the UI and CLI upgrade to `v4.0.5` surfaced
seven concrete failure modes:

1. **Multi-run `shll update` trap (2–3 runs required, with no hint to re-run):**
   When `shll update` updates `shll (self)` (e.g. `0.3.11 → 0.3.16`), the *old* in-memory `shll` process keeps
   running for the rest of the command. It skips steps introduced by the newer `shll` (such as managed
   `tmux 3.8a-hk3` added in `0.3.12`) and still prints `Done — 9 of 9 tools succeeded`. Users must guess
   to run `shll update` 2–3 times until it converges.
2. **UI "Check for updates" falsely reports `"All tools up to date"` when managed `tmux` is missing/behind:**
   `shll check-updates --json` sweeps `shll` + roster tools only and omits managed `tmux`. Immediately after
   upgrading `hexokit` to `4.0.5` on `shll 0.3.16`, `POST /api/updates/check` returned `{"tools":[]}` and
   the UI toasted `All tools up to date` while `shll update --dry-run` still wanted to install `tmux 3.8a-hk3`.
3. **Non-interactive / login shells miss `~/.local/share/shll/bin`:**
   `shll setup shell` writes `# >>> shll >>>` (`PATH` + `eval "$(shll shell-init ...)"`) only to `~/.zshrc`
   (interactive shells), not `~/.zshenv` / `~/.profile`. Non-interactive SSH (`ssh host 'xk ...'`),
   systemd's `zsh -lc` autostart unit, and long-lived daemons started before migration cannot find `shll`
   (`POST /api/updates/check` → HTTP `502`: `update check unavailable — shll not found on PATH`).
4. **UI "Restart HexoKit…" silently succeeds (`202 Accepted`) while doing nothing when the old binary was deleted:**
   `POST /api/restart` resolves `os.Executable()` — after a Brew → `shll` migration removes the Cellar keg,
   `daemon.RunJob` spawns a tmux job window for the deleted path, the window vanishes before `remain-on-exit`
   and `pipe-pane` attach, `RunJob` swallows the warning, and HTTP replies `202` with zero UI error while the
   old daemon keeps running.
5. **Sessions vanish mid-update on `< 3.8` hosts and land in Recovery instead of returning cleanly:**
   - First, without `shll` self-re-exec, `hexokit 4.0.x` can restart before `tmux 3.8a-hk3` is installed.
   - Second, `shll _cycle-tmux` (`cycle_tmux.go`) saves a snapshot, stops the daemon, kills `< 3.8` servers,
     and restarts the daemon, **without restoring the cycled servers** — leaving the sidebar empty (Recovery
     offers only) unless `daemon.autorestore` happened to be enabled on a fresh boot.
   - Third, for servers already on stock `3.8a` (not `< 3.8`), there is no single safe command to upgrade them
     to `3.8a-hk3`: telling users to run
     `xk daemon stop && tmux -L <server> kill-server && xk mux snapshot restore <server> --resume && xk daemon start`
     **kills their own shell** if invoked from inside `<server>` or HexoKit's web terminal!
6. **Stale systemd / LaunchAgent autostart survives Brew → `shll` migration broken:**
   `hexokit update --post-swap` re-points the hook launcher and restarts the daemon, but never refreshes an
   enabled-but-stale `hexokit-daemon.service` still pointing at deleted `/home/linuxbrew/.linuxbrew/bin/hexokit`.
7. **Doctor hides actionable issues under `[ OK ]`, agent hooks churn needlessly, and restart bounces the active tab:**
   - `xk doctor` prints a 6-server wall of repeated text for `3.8a` vs `3.8a-hk3` and `registration stale` for
     autostart, yet marks both `[ OK ]` and concludes `All checks passed.`.
   - `shll update` tears down and re-installs all 6 agent harnesses' hooks via `gig events rm` + `install` even
     when only `tmux` changed.
   - A daemon restart bounces an open `/$server/$window` tab back to Host Overview (`/`).
8. **Redundant `tmux` PATH shim (`~/.local/share/rk/shims/tmux`) now that we ship `sahil87/tmux`:**
   - Today `which tmux` resolves to `~/.local/share/rk/shims/tmux`, a 140-line `#!/bin/sh` wrapper that spawns
     `run-kit mux guard` (a Go binary) before `syscall.Exec`'ing the real `tmux` solely to refuse bare
     `tmux kill-server` (no `-L`/`-S`).
   - Because both `~/.local/share/rk/shims/tmux` and `~/.local/share/shll/bin/tmux` provide `tmux`, every
     shell rc file (`~/.zshenv`, `~/.zshrc`, `shll setup shell`, `xk shell-init`) has to perform fragile
     `_rk_shims` move-to-front `PATH` surgery, `internal/tmux/binary.go` has to sniff 512 bytes of candidates
     to avoid fork loops, and users debugging `which tmux` see the shim instead of `~/.local/share/shll/bin/tmux`.
   - Now that `shll` distributes our own **`sahil87/tmux`** fork to every v4 user, the bare-`kill-server`
     guard belongs natively inside `sahil87/tmux` (zero double-exec, zero grammar drift, zero `PATH` collision
     with `shll/bin`; `~/.local/share/rk/shims/` remains solely for `rk-browser` + `xdg-open`).

---

## Goal

Make upgrading **any** HexoKit machine to `v4.0.x` + `tmux 3.8a-hk3` a **single-command, self-healing, zero-dead-end** experience:
1. One `shll update --allow-major` (or UI update on `v3.44+` / `v4.x`) converges in **one invocation** via
   `shll` self-re-exec, refreshes autostart automatically, restores cycled `< 3.8` sessions automatically, and
   exposes managed `tmux` in `check-updates`.
2. A single detached CLI command **`xk mux upgrade-tmux [<server>|--all]`** lets users safely move remaining
   stock `3.8a` workspaces onto `3.8a-hk3` at a quiet moment — **even from inside HexoKit's web terminal or a
   tmux pane on that server** — without self-killing mid-chain.
3. The UI never dead-ends on a stale `PATH` or deleted binary, preserves the open tab across daemon restarts,
   and `xk doctor` clearly distinguishes `[WARN]` (advisory, exit 0) from `[ OK ]`.

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| `shll` self-update handoff | Swap `shll (self)` **first** before any other tool, print one clear handoff line, and `syscall.Exec` `<home>/bin/shll` with original `os.Args` + `SHLL_REEXEC=1` guard (max 1 re-exec; non-exec fallback prints an explicit `Action required: re-run 'shll update'` notice) | Eliminates the 2–3× `shll update` loop permanently so newly shipped updater logic (`tmux`, `_cycle-tmux`, new roster items) runs on the very first invocation |
| Managed `tmux` in `check-updates` | Emit a `tmux` row in `shll check-updates` and `--json` (`name: "tmux"`, `installed: "<managed-or-system>"`, `latest: "<target-hk-ver>"`, `update_available: true` when managed `tmux` is absent or behind) | Stops HexoKit's UI from falsely toasting `"All tools up to date"` when `tmux 3.8a-hk3` still needs installation |
| Shell `PATH` wiring & `~/.zshrc` simplification (`shll` `S2` + `hexokit` `H3`) | Split `shll setup shell` into (1) a 1-line PATH-only `# >>> shll path >>>` block in `~/.zshenv` (zsh) / `~/.profile` or `~/.bash_profile` (bash), and (2) a **1-line** `# >>> shll >>>` block in `~/.zshrc` / `~/.bashrc` containing *only* `eval "$(shll shell-init <shell>)"`. Drop all `_rk_shims` move-to-front string surgery from `~/.zshrc`, `shll shell-init`, and (in `H3`, when `~/.local/share/rk/shims/tmux` is absent) `xk shell-init` | Eliminates 3× duplicated `_rk_shims` `PATH` surgery on every shell startup, reduces `~/.zshrc` from 8 noisy lines to 1 clean line, and gives `zsh -lc` (systemd autostart), non-interactive SSH, and daemons `shll`/`xk`/`tmux` on `PATH` automatically. Keep `eval "$(shll shell-init ...)"` because interactive shells still need `wt()`/`hop()` `cd` wrappers, OSC 133 hooks, and completions |
| Automatic restore in `_cycle-tmux` (`shll`) | After `hexokit daemon start --if-not-running` succeeds in `runCycleTmux`, invoke `hexokit mux snapshot restore <server> --resume` for each cycled non-daemon server (bounded per-server timeout, best-effort) | Prevents cycled `< 3.8` workspaces from disappearing into Recovery offers until the user manually clicks Restore |
| Conditional `shll setup agent` | In `shll update` (non-`--setup`), run `refreshPlacedAgentSkills` only when `shll`, `hexokit`, `gig`, or `fab-kit` actually swapped (or `--setup` was passed) | Eliminates unnecessary hook teardown/reinstall churn on `tmux`-only or unrelated tool updates |
| `shll` & `hexokit` binary fallback in daemon (`hexokit`) | Add `selfpath.ResolveShll()` (`LookPath("shll")` → `$SHLL_HOME/bin/shll` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll`) and `selfpath.ResolveStableHexokit()` (verifies `os.Stat` on `os.Executable()`; if missing/deleted, prefers `~/.local/share/shll/bin/hexokit` → `LookPath("hexokit")`) | Guarantees an already-running daemon never dead-ends UI update checks (`502`) or restarts (`202` no-op) after a Brew → `shll` migration |
| Honest `daemon.RunJob` verification (`hexokit`) | Validate `argv[0]` resolves to an executable file before spawning, and fail with an error (`502`) if the spawned window has already vanished when applying `remain-on-exit` | Prevents `POST /api/restart` / `POST /api/update` from returning `202 Accepted` on a dead/unexecutable spawn |
| Auto-refresh stale autostart (`hexokit`) | In `runUpdatePostSwap`, if `autostartBackend.Status(ctx)` reports `IsActive() && Stale`, automatically call `autostartBackend.On(ctx, autostart.OnOptions{Now: false})` (best-effort, warn on failure) | Prevents broken boot autostart after moving from `/home/linuxbrew/.linuxbrew/bin/hexokit` to `~/.local/share/shll/bin/hexokit` |
| Safe detached `xk mux upgrade-tmux` (`hexokit`) | Add `xk mux upgrade-tmux [<server>\|--all] [--no-resume] [--yes]` backed by a detached helper (`Setsid`, surviving `kill-server` on the caller's own server) that saves snapshots, stops daemon, kills target non-`3.8a-hk*` servers, waits for socket unlink, restores each with `--resume` (default on), and restarts daemon (`rk-daemon` cycled via `--full` when behind) | Gives users a single safe one-liner that works even when run *inside* a tmux pane or HexoKit web terminal — replacing the fragile 4-command `&&` chain |
| `xk doctor` `[WARN]` tier (`hexokit`) | Add advisory `[WARN]` rendering (exit code remains `0` — non-fatal) for stale autostart registration and running servers behind the installed `tmux` version; collapse multi-server tmux mismatch into one concise summary pointing at `xk mux upgrade-tmux --all` | Surfaces actionable hygiene issues cleanly without breaking exit-0 doctor contracts or dumping a 6-server wall of text |
| Route preservation on daemon restart (`hexokit`) | On SSE disconnect/reconnect (daemon bounce), hold the current `/$server/$window` route through a bounded reconnect grace window (~15 s) instead of redirecting to `/` on transient empty/reconnecting server lists | Keeps users on their active terminal tab across `hexokit update --post-swap` and `Restart HexoKit…` |
| Native `kill-server` guard in `sahil87/tmux` (`T1` + `H3`) | Move the bare-`kill-server` (no `-L`/`-S`) refusal into `sahil87/tmux` (`v3.8a-hk4`) honoring `RK_TMUX_GUARD=off` (and scrubbing `RK_TMUX_GUARD` from new server global env). When `xk agent setup` detects a guarded `sahil87/tmux` (`>= 3.8a-hk4`), it **removes `~/.local/share/rk/shims/tmux`** (leaving `rk-browser` and `xdg-open` in `~/.local/share/rk/shims/` untouched). Keep `xk mux guard` / hidden `xk tmux-guard` in `hexokit` as legacy fallback for stock `tmux` / pre-setup shims | Eliminates double-exec overhead, argv-grammar drift, dangling-symlink outages, and `shll/bin` vs `rk/shims` `PATH` collisions so `which tmux` resolves cleanly to `~/.local/share/shll/bin/tmux` |

---

## Execution Plan, Dependencies & Parallelism

### Master Table

| ID | Repo | Summary | Depends On | Size | Wave |
|---|---|---|---|---|---|
| **T1** | `sahil87/tmux` (`hexokit` branch) | Implement native CLI bare-`kill-server` guard (refuse `kill-server` when `label == NULL && path == NULL && getenv("RK_TMUX_GUARD") != "off"`, scrub `RK_TMUX_GUARD` before server start, add `hexokit-features` tests), stamp & publish **`v3.8a-hk4`** (4-platform static tarballs + `checksums.txt`) | — | S | **Wave 1 (parallel)** |
| **S1** | `shll` | Self-update re-exec (`SHLL_REEXEC=1`, swap `shll` first & `syscall.Exec` new binary with original args) + conditional `refreshPlacedAgentSkills` (skip when only `tmux` / non-agent tools changed) | — | M | **Wave 1 (parallel)** |
| **S2** | `shll` | Add managed `tmux` row to `shll check-updates` / `--json`; split `shll setup shell` into 1-line PATH block in `~/.zshenv`/`~/.profile` + 1-line `eval "$(shll shell-init <shell>)"` in `~/.zshrc`/`~/.bashrc`; drop duplicated `_rk_shims` PATH surgery from `shell_setup.go` & `shell_init.go` | — | M | **Wave 1 (parallel)** |
| **S3** | `shll` | Restore cycled non-daemon servers (`hexokit mux snapshot restore <server> --resume`) at the end of `runCycleTmux` + tighten `--allow-major` refusal copy | — | S | **Wave 1 (parallel)** |
| **H1** | `hexokit` | `selfpath.ResolveShll()` & `selfpath.ResolveStableHexokit()` fallbacks in `updatecheck` / `api/update.go` / `api/restart.go`; honest executable + liveness check in `daemon.RunJob`; auto-refresh stale active autostart in `runUpdatePostSwap` | — | M | **Wave 1 (parallel)** |
| **H2** | `hexokit` | Detached `xk mux upgrade-tmux [<server>\|--all] [--no-resume] [--yes]` command (safe from inside tmux); concise `[WARN]` doctor tier (exit 0) for stale autostart & older tmux servers; frontend route preservation across daemon restart | — | M | **Wave 1 (parallel)** |
| **H3** | `hexokit` | Retire `~/.local/share/rk/shims/tmux` when resolved `tmux` has built-in guard (`>= 3.8a-hk4`): `xk agent setup` removes the redundant `tmux` shim (keeping `rk-browser` + `xdg-open` and keeping `xk mux guard` for stock-tmux fallback), `xk shell-init` drops `shimPathReassert` when the `tmux` shim is absent, `xk doctor` reports `[ OK ] tmux guard — built-in (<ver>)`, bump `configs/tmux/pinned-version.env` to `3.8a-hk4` | `T1` released (`v3.8a-hk4`) | S | **Wave 2** |
| **R1** | `shll` | Bump `TmuxReleaseTag` fallback to `v3.8a-hk4` if desired & cut next `shll` release (`v0.3.17`) once `S1` + `S2` + `S3` merge to `main` | `S1`, `S2`, `S3` | XS | **Wave 3 (parallel)** |
| **R2** | `hexokit` | Cut next `hexokit` release (`v4.0.6` / `v4.1.0`) once `H1` + `H2` + `H3` merge to `main`; trigger `shll` `pages.yml` `workflow_dispatch` so `shll.ai/versions.json` reflects all new releases immediately | `H1`, `H2`, `H3` | XS | **Wave 3 (parallel)** |

### Dependency Graph

```
Wave 1 (ALL 6 in parallel — zero file overlap!)                Wave 2 (post-T1)                      Wave 3 (Release)
───────────────────────────────────────────────                ────────────────                      ────────────────
[T1: sahil87/tmux native kill-server guard → v3.8a-hk4] ─────▶ [H3: hexokit retire rk/shims/tmux  ─┐
                                                                on >=hk4 + bump pinned-version]    │
[S1: shll self-re-exec + conditional agent setup]       ─┐                                         │
[S2: shll tmux check-updates + ~/.zshenv PATH]          ─┼─────────────────────────────────────────┼▶ [R1: release shll]
[S3: shll _cycle-tmux auto-restore + copy]              ─┘                                         │
                                                                                                   │
[H1: hexokit ResolveShll/Restart/RunJob/autostart]      ─┐                                         │
[H2: hexokit upgrade-tmux + doctor WARN + route]        ─┴─────────────────────────────────────────┴▶ [R2: release hexokit +
                                                                                                       refresh versions.json]
```

### Operator Execution Rules

1. **Autonomy**: All design decisions are locked above. Dispatch `T1` (`sahil87/tmux`, `hexokit` branch), `S1`–`S3` (`/home/sahil/code/sahil87/shll`), and `H1`–`H2` (`/home/sahil/code/sahil87/hexokit`) in **full parallel** in Wave 1 using separate worktrees via `/fab-fff` (`T1` in `sahil87/tmux` is a direct PR against `hexokit` branch + tag release).
2. **Disjoint file ownership (verified)**:
   - `sahil87/tmux`: `T1` owns `tmux.c` + `regress/hexokit-features*` on branch `hexokit`.
   - `shll`: `S1` owns `src/cmd/shll/update.go`; `S2` owns `src/cmd/shll/check_updates.go` + `src/cmd/shll/shell_setup.go` + `src/cmd/shll/shell_init.go`; `S3` owns `src/cmd/shll/cycle_tmux.go`. No overlapping edits.
   - `hexokit`: `H1` owns `internal/selfpath/`, `internal/updatecheck/`, `api/update.go`, `api/restart.go`, `internal/daemon/jobs.go`, `cmd/xk/upgrade.go`; `H2` owns `cmd/xk/upgrade_tmux.go` (new), `cmd/xk/mux.go`, `cmd/xk/doctor.go`, and the frontend reconnect route guard; `H3` runs in Wave 2 after `T1` publishes `v3.8a-hk4` (owns `cmd/xk/agent_setup.go`, `cmd/xk/doctor.go`'s tmux-guard row, and `configs/tmux/pinned-version.env`).
3. **PR Evidence (Constitution § PR Evidence)**:
   - `H2` changes `xk doctor` output and adds `xk mux upgrade-tmux` → include CLI demo transcripts via `just demo` (`app/backend/tests/demo/`).
   - `H2`'s frontend route-preservation fix changes observable web-UI behavior → include Playwright e2e coverage and a `just demo` web recording (desktop + mobile) or document exact Playwright verification per Constitution.
4. **Release Gate (`R1`, `R2`)**: Once `T1` publishes `v3.8a-hk4` and `H3` merges, cut `R1` (`shll`) and `R2` (`hexokit`) in parallel, then verify `https://shll.ai/versions.json` lists the new versions (`shll`, `hexokit`, `tmux`).

---

## Step Specifications (Operator-Ready)

### T1 — `sahil87/tmux` (`hexokit` branch): Native Bare-`kill-server` Guard → `v3.8a-hk4`

**Target repo:** `sahil87/tmux` (branch `hexokit`, Wave 1 — parallel with `S1`–`S3`, `H1`–`H2`)

1. **Native CLI bare-`kill-server` guard (`tmux.c`):**
   - In `main()`, after CLI flag parsing (`label` for `-L`, `path` for `-S`) and before sending the CLI command list to the server (so interactive `Prefix : kill-server` inside an attached client is unaffected):
     - Read `const char *guard = getenv("RK_TMUX_GUARD");` and always `unsetenv("RK_TMUX_GUARD")` immediately after reading it (so a per-invocation `RK_TMUX_GUARD=off tmux new-session -d` never bakes the bypass into a new server's global environment).
     - When `label == NULL && path == NULL && (guard == NULL || strcmp(guard, "off") != 0)`:
       - Parse/inspect the CLI command list (`argc`/`argv` after `--` / flags using tmux's own command-list parser or `cmd_entry` resolution). If any command in the chain resolves to `&cmd_kill_server_entry`:
         - Print to `stderr`:
           ```
           tmux: BLOCKED: kill-server without an explicit -L/-S socket (TMUX_TMPDIR is ignored when $TMUX is set).
           Re-run with an explicit socket:  tmux -L <name> kill-server
           Or bypass once:                  RK_TMUX_GUARD=off tmux kill-server
           ```
         - Exit `1` without connecting to any server.
2. **Feature tests (`regress/hexokit-features*`):**
   - Cover all guard cases: bare `tmux kill-server` blocked (exit 1), `tmux kill-ser` prefix blocked, `tmux display \; kill-server` chained blocked, `tmux -L <sock> kill-server` allowed, `tmux -S <path> kill-server` allowed, `tmux send-keys "kill-server"` allowed, `RK_TMUX_GUARD=off tmux kill-server` allowed, and `RK_TMUX_GUARD=off tmux -L <sock> new-session -d` does NOT leak `RK_TMUX_GUARD` into `show-environment -g`.
3. **Stamp & release `v3.8a-hk4`:**
   - Stamp version `3.8a-hk4`, push tag `v3.8a-hk4`, verify the 4-platform static CI release workflow publishes tarballs + `checksums.txt` and mark `v3.8a-hk4` as Latest release.

---

### S1 — `shll`: Self-Update Re-Exec & Conditional Agent Setup

**Target repo:** `/home/sahil/code/sahil87/shll` (Wave 1)
**Proposed change slug:** `update-self-reexec-and-scoped-agent-setup`

1. **Self-update first + `syscall.Exec` handoff (`src/cmd/shll/update.go`):**
   - When `shll (self)` is present in the resolved swap list **and** `os.Getenv("SHLL_REEXEC") != "1"` **and** not `--dry-run`:
     - Download, SHA256-verify, and atomically swap **only `shll (self)`** first (leaving all other targets untouched).
     - Print a clear one-line handoff message to stdout:
       `Updated shll <before> -> <after> — re-running with the new shll to finish updating...`
     - Exec the newly installed binary (`filepath.Join(releases.BinDir(home), "shll")`) via a testable `reexecSelfFn` seam (production Unix: `syscall.Exec(newBin, os.Args, append(os.Environ(), "SHLL_REEXEC=1"))`; non-Unix fallback: print `Action required: shll updated itself — re-run 'shll update' to complete the remaining updates.` and exit 0).
   - Ensure the `--allow-major` gate does **not** block a `shll (self)`-only upgrade when `shll` itself is outdated, OR if the user passed `shll update` without `--allow-major`, let the new `shll` evaluate `--allow-major` after handoff so the user gets the *newest* `shll`'s refusal message and flags on the very first run!
   - Guard against infinite re-exec: when `SHLL_REEXEC=1` is already set, proceed through normal update execution without re-execing again (even if versions somehow look mismatched).
2. **Gate `refreshPlacedAgentSkills` (`src/cmd/shll/update.go`):**
   - Track whether any agent-relevant tool (`shll`, `hexokit`, `gig`, `fab-kit`) actually swapped during the run (or `migratedFromBrew == true`).
   - In non-`--setup` runs, skip `refreshPlacedAgentSkills` when none of those changed (e.g. a `tmux`-only or `tu`/`hop`-only update). Always run when `--setup` is explicitly passed.
3. **Tests (`src/cmd/shll/update_test.go`):**
   - Verify `reexecSelfFn` is called with the new `<home>/bin/shll`, original args (including `--allow-major` / scoped tool names), and `SHLL_REEXEC=1`, and that remaining tools are NOT swapped by the old process before handoff.
   - Verify `SHLL_REEXEC=1` disables re-exec and completes normally.
   - Verify `refreshPlacedAgentSkills` is skipped on a `tmux`-only swap and runs when `hexokit`/`gig`/`fab-kit`/`shll` swaps.

---

### S2 — `shll`: Managed `tmux` in `check-updates` & Login-Shell `PATH` Wiring

**Target repo:** `/home/sahil/code/sahil87/shll` (Wave 1, parallel with `S1`, `S3`)
**Proposed change slug:** `check-updates-tmux-and-login-path-wiring`

1. **Surface managed `tmux` in `shll check-updates` (`src/cmd/shll/check_updates.go`):**
   - Add a managed `tmux` target to `check-updates` (both human table and `--json` schema 1):
     - Installed version: `releases.InstalledVersion(home, "tmux", "tmux")` when managed; if absent, report the system `tmux -V` normalized version (or `"none"` if missing) with `update_available: true` so both human output and `--json` consumers see that managed `sahil87/tmux` is not yet installed.
     - Latest version: target `sahil87/tmux` release tag from the manifest / GitHub release (`releases.TmuxRepo`, e.g. `3.8a-hk3`).
     - `update_available: true` whenever managed `tmux` is absent or behind `latest`; `notify: "minor"` and `notable: true` on the `released` backend so HexoKit's UI surfaces the update chip and stops toasting `"All tools up to date"`.
   - Ensure `shll check-updates --json` remains additive/compatible with schema 1 (existing HexoKit `internal/updatecheck` already consumes arbitrary `tools[]` rows and forwards matching tool names to `shll update`).
2. **Simplify & split `shll setup shell` + `shll shell-init` (`src/cmd/shll/shell_setup.go`, `src/cmd/shll/shell_init.go`):**
   - For **zsh**:
     - Write a minimal 1-line, zero-subshell PATH-only block (`# >>> shll path >>>` / `# <<< shll path <<<`) into **`~/.zshenv`**:
       ```sh
       # >>> shll path >>>
       case ":$PATH:" in *":${SHLL_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/shll}/bin:"*) ;; *) export PATH="${SHLL_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/shll}/bin:$PATH" ;; esac
       # <<< shll path <<<
       ```
     - Reduce the **`~/.zshrc`** `# >>> shll >>>` block to literally **1 line** (migrating existing multi-line `_shll_bin` + `_rk_shims` blocks in place during `shll update` via `ensureUpdateShellWiring`):
       ```sh
       # >>> shll >>>
       eval "$(shll shell-init zsh)"
       # <<< shll <<<
       ```
   - For **bash**:
     - Write the same 1-line PATH-only block into **`~/.profile`** (or `~/.bash_profile` if it exists and doesn't source `~/.profile`) and keep `# >>> shll >>>` in **`~/.bashrc`** as `eval "$(shll shell-init bash)"`.
   - In **`shll shell-init`** (`src/cmd/shll/shell_init.go`):
     - Drop the redundant 6-line `# ── shll ──` `_shll_bin` + `_rk_shims` PATH-surgery preamble (once `T1`+`H3` retire `rk/shims/tmux`, `shll/bin` and `rk/shims` have zero colliding binary names; keep at most a 1-line idempotent `shll/bin` guard if someone calls `eval "$(shll shell-init ...)"` without `~/.zshenv`, and zero `_rk_shims` string surgery).
   - Make `shll setup shell --uninstall` cleanly remove both `# >>> shll path >>>` and `# >>> shll >>>` blocks.
3. **Tests:**
   - Unit tests in `check_updates_test.go` covering: managed `tmux` absent (system `3.8a` present → `update_available: true`), managed `tmux` behind (`3.8a-hk1` → `3.8a-hk3`), managed `tmux` current (`update_available: false`).
   - Unit tests in `shell_setup_test.go` and `shell_init_test.go` covering: fresh install writes 1-line `~/.zshenv` PATH block + 1-line `~/.zshrc` `eval` block, idempotent re-run, in-place migration of existing verbose `~/.zshrc` blocks during `shll update`, no `_rk_shims` surgery in `shll shell-init` output, and clean `--uninstall`.

---

### S3 — `shll`: Auto-Restore Cycled Sessions in `_cycle-tmux` & Accurate Major Copy

**Target repo:** `/home/sahil/code/sahil87/shll` (Wave 1, parallel with `S1`, `S2`)
**Proposed change slug:** `cycle-tmux-auto-restore-and-copy`

1. **Auto-restore cycled non-daemon servers (`src/cmd/shll/cycle_tmux.go`):**
   - In `runCycleTmux`, after `hexokit daemon start --if-not-running` completes (and after `--post-swap` if requested):
     - For each server `s` in `nonDaemon` (every user workspace server that `_cycle-tmux` just killed):
       - Run `opts.hexokit mux snapshot restore <s> --resume` under a bounded per-server timeout (e.g. 45 s) with `pathEnv` (`<home>/bin` prepended so it creates the new server on `tmux 3.8a-hk*`).
       - Treat per-server restore errors as non-fatal (continue restoring remaining servers; snapshot remains in HexoKit's Recovery UI as fallback).
2. **Accurate refusal & progress copy (`src/cmd/shll/cycle_tmux.go`):**
   - Update `majorRefusalHexokitFmt` so it clearly notes the sessions are snapshotted, cycled, and restored automatically, and avoids promising a UI major-update dialog that doesn't exist on older pre-`3.44` daemons (e.g.: `Run 'shll update --allow-major' when ready (live sessions are snapshotted and restored automatically; expect a brief disconnect).`).
   - Update `detachedCycleNoteFmt` to reflect restore: `note: cycling & restoring < 3.8 tmux servers (%s) in background...`.
3. **Tests (`src/cmd/shll/cycle_tmux_test.go`):**
   - Assert exact command ordering: `daemon stop` → `kill-server` (non-daemon, then `rk-daemon`) → socket wait → `daemon start --if-not-running` → `--post-swap` → `mux snapshot restore <s> --resume` for each non-daemon server (never `rk-daemon`).
   - Assert a failing restore on server 1 still restores server 2.

---

### H1 — `hexokit`: Resilient `shll`/Restart Lookup, Honest `RunJob` & `post-swap` Autostart Refresh

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 1, parallel with `S1`–`S3`, `H2`)
**Proposed change slug:** `resilient-update-restart-and-autostart-refresh`

1. **Shared binary fallbacks (`app/backend/internal/selfpath/`):**
   - Add `ResolveShll() (string, error)`: checks `exec.LookPath("shll")` first; on miss, checks `$SHLL_HOME/bin/shll`, `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll` (verifying regular/symlink executable file via `os.Stat`). Wire into `internal/updatecheck/updatecheck.go` and `api/update.go` (`lookShllFn`).
   - Add `ResolveRestartHexokit(currentExe string) (string, error)`: if `currentExe` exists on disk (`os.Stat`) and is not a deleted Linux `/proc/self/exe` (`(deleted)` suffix) or vanished Brew Cellar keg, return `selfpath.StableFor(currentExe)`. Otherwise fall back to `$SHLL_HOME/bin/hexokit` → `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/hexokit` → `exec.LookPath("hexokit")`. Wire into `api/restart.go` (`handleRestart`).
2. **Fail-closed `daemon.RunJob` (`app/backend/internal/daemon/jobs.go`):**
   - Before spawning the tmux window, verify `argv[0]` resolves to an existing executable (`os.Stat` for path containing `/`, else `exec.LookPath`), returning a clear error (which `runJobAndRespond` maps to HTTP `502` instead of `202`).
   - When `set-option -w -t <winTarget> remain-on-exit on` fails with `no such window` / `can't find window` (indicating the spawned command died immediately on launch), return an error rather than logging a warning and returning `(target, true, nil)`.
3. **Refresh stale autostart in `hexokit update --post-swap` (`app/backend/cmd/xk/upgrade.go`):**
   - Inside `runUpdatePostSwap`, after re-pointing the hook launcher: query `autostartBackend.Status(ctx)`. When `st.IsActive() && st.Stale` (autostart is enabled, but the registered systemd unit / LaunchAgent points to an old or deleted binary path), automatically call `autostartBackend.On(ctx, autostart.OnOptions{Now: false})` under a bounded timeout (15 s). Log a clear note on refresh (`Refreshed daemon autostart registration.`) and a non-fatal warning on failure (never fail `--post-swap`).
4. **Tests:**
   - Unit tests for `ResolveShll`, `ResolveRestartHexokit` (including deleted Cellar path fallback to `~/.local/share/shll/bin/hexokit`), `RunJob` rejecting missing `argv[0]` and vanished job windows (`502` in `api/restart_test.go`), and `runUpdatePostSwap` refreshing stale-active autostart while leaving `off` or non-stale registrations untouched (`cmd/xk/upgrade_test.go`).
5. **Verify:** `just lint`, `just test-backend-race`.

---

### H2 — `hexokit`: Safe Detached `xk mux upgrade-tmux`, `[WARN]` Doctor Tier & Restart Route Preservation

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 1, parallel with `S1`–`S3`, `H1`)
**Proposed change slug:** `upgrade-tmux-verb-doctor-warn-and-restart-route`

1. **Detached `xk mux upgrade-tmux` (`app/backend/cmd/xk/upgrade_tmux.go`, registered in `cmd/xk/mux.go`):**
   - CLI: `xk mux upgrade-tmux [<server> | --all] [--no-resume] [--yes] [--json]` (plus hidden `--_detached-run` internal worker).
   - Behavior:
     1. Inspect live tmux servers and compare each server's `#{version}` against the installed `tmux -V` (e.g. `3.8a-hk3`). Filter to servers whose version differs (skip already-current servers cleanly with `All tmux servers are already on <ver>.`).
     2. Require either `<server>` or `--all` (exit 2 on neither/both). Unless `--yes`, print the affected server list + session/tab count and confirm on TTY (refuse non-TTY without `--yes`, exit 1 — matching `xk gui off` confirm posture).
     3. Save fresh layout snapshots for every target non-daemon server before touching anything.
     4. Spawn a **detached** (`SysProcAttr{Setsid: true}`, stdio redirected to `<logsDir>/upgrade-tmux.log`) child running `<hexokit> mux upgrade-tmux --_detached-run ...` after a short delay (500 ms) so the command **safely survives being run from inside `<server>` or HexoKit's web terminal**!
     5. The detached worker executes the safe `[6n6g]` teardown order:
        - `daemon.Stop()` (detaches all control clients cleanly first)
        - For each target non-daemon server: `tmux -L <s> kill-server`
        - If `rk-daemon` is behind: `tmux -L rk-daemon kill-server`
        - Bounded poll (up to 5 s) for killed socket files to unlink
        - For each killed non-daemon server: `snapshot.RestoreWithOptions(..., Resume: !noResume)` on the newly resolved `tmux` binary (`~/.local/share/shll/bin/tmux`)
        - `daemon.Start()` (starts `rk-daemon` on the new `tmux` binary)
     6. Print clear immediate feedback (`Upgrading tmux servers (<list>) in background (log: <path>). Open terminals will briefly disconnect and restore automatically.`) or JSON receipt under `--json`.
2. **Concise `[WARN]` tier in `xk doctor` (`app/backend/cmd/xk/doctor.go`):**
   - Add an optional `Warn bool` field on `doctorCheck` rendering `[WARN]` (amber on TTY) while keeping `OK: true` and process exit code **`0`** (advisory, never breaking scripts).
   - Mark two existing advisory states as `Warn: true`:
     - Stale autostart registration (`registration stale — re-run 'xk daemon autostart on'`)
     - Running tmux servers behind the installed `tmux` version — collapse the per-server wall of text into one concise summary:
       `<ver>; <N> running server(s) on older tmux (<server1>: <v1>, <server2>: <v2>, …) — upgrade at a quiet moment with: xk mux upgrade-tmux --all`
   - Update doctor summary line: when `OK` for all checks with `W > 0` warnings, print `All checks passed (<W> warning(s)).`.
3. **Preserve active tab route across daemon restart (`app/frontend/src/`):**
   - Identify the redirect/fallback logic that navigates `/$server/$window` → `/` when the SSE `/ws/state` stream reconnects with an empty or transiently unavailable server list during a daemon restart.
   - Hold the current route during a reconnecting state (bounded grace window ~15 s / until the first settled server snapshot arrives after reconnect) so an open terminal tab stays put and transparently reconnects its terminal WebSocket once the daemon is back up.
4. **Tests & PR Evidence:**
   - Unit + integration tests for `xk mux upgrade-tmux` (including running on throwaway `rk-test-*` sockets, confirming server version check, confirm prompt, detached order, and `--no-resume`), `doctor_test.go` (`[WARN]` rendering + exit 0), and Playwright e2e test for route preservation across a simulated SSE disconnect/reconnect.
   - CLI demo transcript (`app/backend/tests/demo/`) for `xk doctor` + `xk mux upgrade-tmux --help`, and `just demo` web recording for restart route preservation.
5. **Verify:** `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`.

---

### H3 — `hexokit`: Retire `~/.local/share/rk/shims/tmux` on Guarded `sahil87/tmux` & Bump Pin (`3.8a-hk4`)

**Target repo:** `/home/sahil/code/sahil87/hexokit` (Wave 2 — blocked on `T1` publishing `v3.8a-hk4`)
**Proposed change slug:** `retire-tmux-shim-on-guarded-tmux`

1. **Detect built-in guard capability (`app/backend/internal/tmux/`):**
   - Add a small helper (e.g. `HasBuiltinKillServerGuard(ver string) bool`, true for `sahil87/tmux` builds `>= 3.8a-hk4`, or parsed from `-hk<N>` where `N >= 4`).
2. **Retire the redundant `tmux` shim in `xk agent setup` & `xk shell-init` (`app/backend/cmd/xk/agent_setup.go`, `app/backend/cmd/xk/shell_init.go`):**
   - When the resolved real `tmux` binary satisfies `HasBuiltinKillServerGuard`:
     - Skip installing `~/.local/share/rk/shims/tmux`; if an rk-owned `tmux` shim already exists there (verified by `tmux.SniffsAsShim`), remove it cleanly (with `--yes` / standard consent flow) while leaving `~/.local/share/rk/shims/{rk-browser,xdg-open}` and the PATH block intact.
     - Print `tmux guard: built into tmux <ver> — removed redundant shim at ~/.local/share/rk/shims/tmux` (or `already absent`).
   - In `xk shell-init` (`shell_init.go`): omit the `shimPathReassert` (`_rk_shims` move-to-front loop) whenever `~/.local/share/rk/shims/tmux` is absent (only emit it when the legacy `tmux` shim is present on disk — `rk-browser` and `xdg-open` never collide with `shll/bin` or Homebrew).
   - When the host is still running stock `tmux` (no built-in guard): keep the existing shim installation path unchanged.
   - Keep `xk mux guard` and the permanent hidden `xk tmux-guard` alias intact in `hexokit` so pre-existing shims on disk never break.
3. **Update `xk doctor` (`app/backend/cmd/xk/doctor.go`):**
   - When the resolved `tmux` satisfies `HasBuiltinKillServerGuard` and `~/.local/share/rk/shims/tmux` is absent, report `[ OK ] tmux guard — built-in (<ver>); PATH resolves directly to <path>`.
   - When `HasBuiltinKillServerGuard` is true and the old shim is still present, report `[ OK ] tmux guard — built-in (<ver>); redundant shim still at ~/.local/share/rk/shims/tmux (run 'xk agent setup' to remove)`.
4. **Update pinned test tmux (`configs/tmux/pinned-version.env`):**
   - Bump `TMUX_VERSION` and the 4 platform SHA256s to `3.8a-hk4` (from `T1`'s `checksums.txt`) so CI and local tests exercise the native guard build.
5. **Tests & Docs:**
   - Unit tests for `HasBuiltinKillServerGuard`, `xk agent setup` shim-removal when `>= hk4` vs install when stock, and `doctor_test.go`.
   - Update `docs/memory/hexokit/tmux-guard-shim.md` during hydrate.
6. **Verify:** `just setup`, `just lint`, `just test-backend-race`, `just test-demo`.

---

## Final User Update Note (After `R1` + `R2` Ship)

Once Wave 1 (`S1`–`S3`, `H1`–`H2`) and Wave 2 (`R1`–`R2`) are released, users on **every** starting state get a short, safe update note:

### Standard upgrade (most users — `v3.x` or `v4.0.x`)
```sh
shll update --allow-major
```
- If `shll` itself is older (`< 0.3.17`), it upgrades itself first and hands off automatically (for users still on `shll <= 0.3.16`, running `shll update --allow-major` **one final time** after `shll` self-updates upgrades `shll` onto the re-exec build and finishes everything).
- Any `< 3.8` tmux servers are automatically snapshotted, cycled onto `tmux 3.8a-hk3`, and restored with `--resume`.
- Open a new terminal (or `source ~/.zshenv && source ~/.zshrc`) once to refresh `PATH`.

### Optional: upgrading existing `3.8a` workspace servers onto `3.8a-hk3` (at a quiet moment)
Instead of the fragile 4-command chain (which kills your own shell if run inside a workspace):
```sh
xk mux upgrade-tmux --all
```
(Or for one workspace at a time: `xk mux upgrade-tmux <workspace>`.) Safe to run even from inside HexoKit's web terminal or a tmux pane — it snapshots, restarts the tmux server on `3.8a-hk3`, and restores your tabs & idle agents automatically.
