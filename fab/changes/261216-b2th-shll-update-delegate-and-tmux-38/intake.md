# Intake: Delegate `xk update` to `shll`, Bump `tmux >= 3.8` Floor, and Author `4.0` What's New

**Change**: 261216-b2th-shll-update-delegate-and-tmux-38
**Created**: 2026-12-16

## Origin

> Execute step H4 (Flip xk update to delegate CLI leg up to shll update hexokit preserving --allow-major + --post-swap, bump internal/tmux/version.go floor 3.4 -> 3.8, and author docs/whats-new/4.0/index.html) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H4 Brief.

Initiated via `/fab-new` executing Step **H4** of the multi-repo plan `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (Wave 4). All prerequisites are live:
- `RH1.5` (`v3.44.0` with `H3.5` major-update confirmation popup & `allowMajor` gate, commit `d46ee34df`)
- `RS1` (`shll` `v0.3.10` Option 2 direct GitHub Release installer/updater with managed `tmux >= 3.8`, `--allow-major` session-cycle guard, and `hexokit update --post-swap` hook probe)

Binding plan decisions carried forward verbatim (do not reopen):
- Flip delegation direction: `shll` owns binary download + SHA256 verification + atomic swap into `${XDG_DATA_HOME:-$HOME/.local/share}/shll/` + post-swap hook (`hexokit update --post-swap`); standalone `xk update` delegates **up** to `shll update hexokit`.
- Hard `tmux >= 3.8` version floor; `shll install` provisions managed static `tmux >= 3.8` when host `tmux` is absent or `< 3.8`.
- `H4` prepares HexoKit for the **`v4.0.0` MAJOR release** (`RH2`, `just release major`), including the `4.0` What's New post.

## Why

1. **`xk update` still assumes Homebrew is the sole install backend.** With `shll` `v0.3.10` (RS1) live, direct installs place HexoKit under `${XDG_DATA_HOME:-$HOME/.local/share}/shll/libexec/hexokit/<version>/hexokit` with stable symlinks in `shll/bin/{hexokit,xk,rk,run-kit}`. Today `xk update` only checks `selfpath.IsBrewInstalled` (`/Cellar/`), so on direct installs it prints "not installed via Homebrew" and does nothing, and `serve.go`'s `resolveBrewInstalled()` suppresses self update-checking, launcher repair, and the palette force-update entry for shll-managed daemons. Meanwhile `shll update` looks for `hexokit update --post-swap` to run HexoKit's daemon restart, desktop app update, and code-server update after swapping the binary; without `--post-swap`, `shll` falls back to `hexokit daemon restart --if-running` and skips the companion legs.
2. **Inconsistent `tmux` minor versions (`3.4`–`3.7`) across hosts.** `internal/tmux/version.go` still floors at `3.4`, and `internal/tmux/install_hint.go` still recommends `brew install tmux` / distro package managers that cannot deliver `tmux >= 3.8`. Now that `shll` provisions a managed static `tmux >= 3.8` binary on both Linux and macOS, HexoKit 4.0 can standardize on `tmux >= 3.8` and point remediation hints at `shll install`.
3. **Major release `v4.0.0` needs a What's New post.** `scripts/release.sh` checks `docs/whats-new/4.0/index.html` on `just release major`, and users upgrading to `4.0` need an in-app summary of direct Brew-free installs, managed `tmux >= 3.8`, fast host linking, and how layout snapshots restore windows after cycling sessions.

## What Changes

### 1. Recognize `shll`-Managed Installs in `internal/selfpath` and `cmd/xk/serve.go`

- **`app/backend/internal/selfpath/selfpath.go`**:
  - Add pure string helpers matching `IsBrewInstalled`/`StableFor`'s zero-stat design:
    - `IsShllInstalled(resolvedPath string) bool` — returns `true` when `resolvedPath` is under a shll-managed layout: either `<root>/libexec/hexokit/<ver>/<bin>` (the `filepath.EvalSymlinks` target of `<root>/bin/hexokit` → `../libexec/hexokit/current/hexokit` → `<ver>/hexokit`, covering both default `~/.local/share/shll` and custom `SHLL_HOME` roots) or `<root>/shll/bin/<bin>`.
    - `IsManagedInstalled(resolvedPath string) bool` — returns `IsShllInstalled(resolvedPath) || IsBrewInstalled(resolvedPath)`.
  - Extend `StableFor(resolved string) string`:
    - When `resolved` matches `<root>/libexec/hexokit/<...>`, return `<root>/bin/hexokit` (the version-stable symlink that survives `shll update`'s atomic `current` flip and pruning of old `libexec/hexokit/<ver>/` directories).
    - Existing Homebrew `/Cellar/<keg>/` mapping (`<prefix>/bin/<keg>`) and pass-through for all other paths remain unchanged.
  - Add unit tests in `app/backend/internal/selfpath/selfpath_test.go` covering `IsShllInstalled`, `IsManagedInstalled`, and `StableFor` for shll libexec paths (default `~/.local/share/shll` and custom `SHLL_HOME`), `shll/bin` paths, Homebrew Cellar paths, and dev build paths.
- **`app/backend/cmd/xk/serve.go`**:
  - Update `resolveBrewInstalled()` (or rename internally to `resolveManagedInstalled()`) to return `selfpath.IsManagedInstalled(selfPath)` so shll-managed daemons:
    1. Repair the rk-owned hook launcher symlink on startup (`repointLauncher(selfManaged)`).
    2. Match their own HexoKit row in `updatecheck.New(version, selfManaged)` (keeping update notifications and the major-update gate active on `v4.0.0+`).
    3. Keep the SSE `version` event's `brewInstalled` boolean `true` (preserving wire compatibility so the palette's force-update entry remains visible for managed installs).

### 2. Flip `xk update` to Delegate to `shll update hexokit` + Add `--post-swap` and `--allow-major`

- **`app/backend/cmd/xk/upgrade.go`** (conforming to `shll standards update` and verified against live `shll` `v0.3.10`):
  - **Flags on `updateCmd`**:
    - `--post-swap` (`bool`, default `false`): **MUST remain visible in `hexokit update --help` (NOT `MarkHidden`)** because `shll` `v0.3.10` (`shll standards update`) probes `hexokit update --help` for the literal token `--post-swap` before invoking it; hiding the flag would force `shll` onto its `daemon restart --if-running` fallback and silently skip the desktop and code-server legs.
    - `--allow-major` (`bool`, default `false`): forwarded to `shll update --allow-major hexokit` when delegating.
    - `--skip-brew-update` (`bool`, default `false`): kept accepted and present in `--help` for backward compatibility with older `shll` binaries; honored on the Homebrew fallback path and ignored as a no-op when delegating to `shll` or running `--post-swap`.
  - **Package-level seams for deterministic unit testing** (matching `runBrewFn`/`resolveExeFn`/`restartDaemonFn`):
    - `lookShllForUpdateFn` — defaults to `exec.LookPath("shll")`; if that fails on a shll-managed binary, checks `<shllRoot>/bin/shll` so a shll-managed `hexokit` invoked without `shll/bin` on ambient `PATH` still finds its sibling `shll`.
    - `runShllUpdateFn` — invokes `exec.CommandContext(ctx, shllPath, args...)` with a generous timeout (`shllUpdateTimeout = 30 * time.Minute`), graceful cancellation (`SIGTERM` + `30s` `WaitDelay`), and `brewStreams(quiet)` stream wiring:
      - **Never pass `--quiet` to `shll update`** — verified `shll` `v0.3.10` (`shll update --help`) has no `--quiet` flag and exits non-zero on unknown flags. Instead, `xk update --quiet` suppresses stdout (`io.Discard`) and buffers stderr to wrap diagnostics into the returned error on non-zero exit (Toolkit Principle 9, identical to `runBrewFn`).
    - `updateDaemonRunningFn` — defaults to `daemon.IsRunning`.
  - **Mode A — `--post-swap`**:
    - Skips the CLI binary download/delegation leg and executes ONLY the post-swap side effects on the current (newly swapped) binary:
      1. Resolve `resolved, err := resolveExeFn()` and derive `stableBin := selfpath.StableFor(resolved)`.
      2. Re-point any rk-owned hook launcher symlink via `repointLauncherTarget` (fast no-op when absent, foreign, or already targeting `resolved`).
      3. Check `updateDaemonRunningFn()`: if the daemon is currently running, call `restartDaemonFn(stableBin)` (returning a `CLI update: ...` error on failure); if the daemon is **not** running, skip restart cleanly (do NOT start a stopped daemon during `shll install` or `shll update`).
      4. Run `runUpdateDesktopLeg(ctx, sink)` (fail-independent; silent skip on unsupported OS or when no app is installed at the default root, including headless Linux with no existing install).
      5. Run `runUpdateCodeServerLeg(cmd, sink)` (best-effort; warnings only, never joins exit code).
      6. Return `errors.Join(cliErr, desktopErr)`.
  - **Mode B — Normal `xk update` (without `--post-swap`)**:
    - Resolve `resolved, err := resolveExeFn()`.
    - **Delegation branch (`selfpath.IsManagedInstalled(resolved)` AND `shll` found)**:
      - Build argv: `["update", "hexokit"]`, or `["update", "--allow-major", "hexokit"]` when `--allow-major` is set.
      - Run `runShllUpdateFn(ctx, shllPath, args...)` and return its error/exit code directly (`shll` handles downloading, SHA256 verification, atomic swap, legacy Homebrew formula cleanup, and invoking `hexokit update --post-swap`). Do NOT run duplicate outer desktop/code-server legs after delegating.
    - **Homebrew fallback branch (`shll` absent AND `selfpath.IsBrewInstalled(resolved)`)**:
      - Keep the existing Homebrew CLI leg (`brew update` unless `--skip-brew-update` → `brew info` → `brew upgrade` with `HOMEBREW_NO_INSTALL_CLEANUP=1` → launcher repoint → `brew cleanup` → `daemon.Restart`), plus `runUpdateDesktopLeg` and `runUpdateCodeServerLeg`.
    - **Unmanaged / dev build branch (neither shll-managed nor Homebrew, or shll-managed with `shll` missing)**:
      - Print manual-update guidance via `sink.Dataf` (pointing to `git pull && just build` or `curl -fsSL https://hexokit.com/install | sh`), exit 0 for the CLI leg, and still run `runUpdateDesktopLeg` and `runUpdateCodeServerLeg` (matching today's skip-and-continue semantics).
  - Update `updateCmd.Long` help text to document `shll update hexokit` delegation, `--post-swap`, `--allow-major`, the Homebrew fallback, and `--skip-brew-update`.
  - Add comprehensive unit tests in `app/backend/cmd/xk/upgrade_test.go`:
    - Shll-managed + `shll` on PATH → delegates to `shll update hexokit` (no brew calls, no duplicate desktop/code-server calls).
    - Homebrew-installed + `shll` on PATH → delegates to `shll update hexokit` (enabling migration off Homebrew).
    - `--allow-major` forwarded to `shll update --allow-major hexokit`.
    - `--quiet` suppresses/buffers `shll` streams without passing `--quiet` in argv; failed quiet delegation wraps buffered stderr.
    - `--skip-brew-update` accepted as no-op on shll delegation and `--post-swap`, still honored on Homebrew fallback.
    - `--post-swap` skips shll/brew download, repoints launcher, restarts daemon ONLY when `updateDaemonRunningFn()` is true (skips when false), runs desktop + code-server legs, preserves fail-independence between CLI and desktop legs.
    - `hexokit update --help` contains `--post-swap`, `--allow-major`, and `--skip-brew-update`.
    - Homebrew fallback when `shll` is absent preserves existing behavior.
    - Dev build prints updated manual-update guidance naming `https://hexokit.com/install` and skips CLI leg cleanly.
  - Add CLI demo file `app/backend/tests/demo/shll-update-delegate.demo` for Before/After CLI transcript PR evidence (Constitution § PR Evidence).

### 3. Bump `tmux` Floor `3.4` → `3.8` and Update Install/Upgrade Hints

- **`app/backend/internal/tmux/version.go`**:
  - Update constants:
    ```go
    FloorMajor = 3
    FloorMinor = 8
    FloorString = "3.8"
    ```
  - Update comments to reflect the `3.8` floor (eliminating `3.4`–`3.7` drift; `>=` comparison: `3.8` and `3.8a` pass silently; `3.7` and below are below floor).
- **`app/backend/internal/tmux/install_hint.go`**:
  - Make `shll install` (which provisions managed static `tmux >= 3.8`) the primary recommendation on `darwin` and `linux` instead of `brew install tmux` or distro package managers:
    - `InstallHint(goos, lookPath)`:
      - `darwin` / `linux`: if `lookPath("shll") == nil` → `"install with: shll install"`; else → `"install with: curl -fsSL https://hexokit.com/install | sh"` (installs `shll` + managed `tmux >= 3.8` with zero Homebrew/`sudo`).
      - Any other GOOS → `genericInstallHint` (`"install tmux and ensure it is on PATH"`).
    - `UpgradeHint(goos, lookPath, raw)`:
      - `darwin` / `linux`: if `lookPath("shll") == nil` → `"tmux " + raw + " is below the supported " + FloorString + " — upgrade with: shll install"`; else → `"tmux " + raw + " is below the supported " + FloorString + " — install shll (curl -fsSL https://hexokit.com/install | sh) then run: shll install"`.
      - Any other GOOS → `"tmux " + raw + " is below the supported " + FloorString + " — upgrade tmux to " + FloorString + " or newer"`.
      - Never recommends `apt` (preserving `TestUpgradeHint_NeverRecommendsApt`).
- **Update affected tests**:
  - `app/backend/internal/tmux/version_test.go`: `3.4`, `3.6a`, `3.7` → `BelowFloor() == true`; `3.8`, `3.8a`, `3.9`, `4.0` → `BelowFloor() == false`.
  - `app/backend/internal/tmux/install_hint_test.go`: update expectations for `shll`-present / `shll`-absent on `darwin`/`linux`, fallback on other GOOS, and keep `TestUpgradeHint_NeverRecommendsApt`.
  - `app/backend/cmd/xk/doctor_test.go`: update at-floor (`3.8`) / above-floor (`3.8a` or `3.9`) fixtures and verify `3.7` emits the below-floor note.
  - `app/backend/internal/daemon/daemon_test.go`: update `TestCheckTmuxPresent_AtFloorAndUnknownStaySilent` fixtures from `3.4`/`3.6a` to `3.8`/`3.8a` and verify below-floor warning still fires for `< 3.8`.
  - Update inline comment in `app/backend/internal/daemon/daemon.go` referencing `3.4` → `3.8`.

### 4. Author `docs/whats-new/4.0/index.html`

- Create `docs/whats-new/4.0/index.html` conforming to `docs/whats-new/_README.md` and passing `TestWhatsNewSourceTree` plus `go run ./cmd/whats-new --source ../../docs/whats-new --check-post 4.0` (`present`):
  - `<title>` (≤ 80 code points), `<meta name="description">` (≤ 160 code points), `<meta name="robots" content="noindex">`, exact shared assets (`../_shared/banner.css`, `../_shared/banner.js` `defer`), no `<meta name="hexokit:status">`, zero external resources, under 1 MB.
  - Fits 660 × 420 reader viewport and 320 px mobile width; themed purely via `--bn-*` CSS variables (light + dark); meaningful resting state under `prefers-reduced-motion`.
  - Hand-drawn SVG sketch (wobbled inline SVG filter with crisp text outside the filtered group, matching `3.28`–`3.44` house style) depicting HexoKit 4.0's direct install + managed `tmux 3.8` + fast link flow.
  - Four `tooltag` items covering:
    1. **Direct, Brew-free installs** (`shll`, `hexokit`) — parallel SHA256-verified GitHub Release downloads and atomic swaps under `~/.local/share/shll/bin`, with `xk update` delegating up to `shll update hexokit`.
    2. **Managed `tmux >= 3.8`** (`shll`, `hexokit`) — standardized `3.8` floor provisioned automatically by `shll` with no `sudo` or Homebrew.
    3. **Fast host linking** (`hexokit`) — `curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>` shows the Tailscale login URL and terminal QR code in seconds while installing in parallel.
    4. **Workspace restore after session cycle** (`hexokit`) — workspaces are snapshotted before cycling onto `tmux 3.8`; restore windows via `xk mux snapshot offers` / `xk mux snapshot restore` (or the recovery dialog).
  - Voice rules: standalone, friendly/playful tone, exact facts, actor named (HexoKit / shll), no emoji, ends with a concrete command to try.

## Affected Memory

- `hexokit/architecture/cli`: (modify) Document flipped `xk update` delegation up to `shll update hexokit`, `--post-swap` hook (launcher repoint, if-running daemon restart, desktop/code-server legs), `--allow-major`, `--skip-brew-update` compat no-op, Homebrew fallback when `shll` is absent, and updated `doctor` tmux `3.8` floor / `shll install` hints.
- `hexokit/architecture/tmux-runner`: (modify) Update tmux version floor from `3.4` to `3.8` and `InstallHint`/`UpgradeHint` to recommend `shll install` / `https://hexokit.com/install`.
- `hexokit/daemon-lifecycle`: (modify) Update tmux version-floor precheck / startup warning documentation from `3.4` to `3.8`, and note `selfpath.IsManagedInstalled` (shll + Homebrew) for serve-time launcher repair and updatecheck self-matching.
- `hexokit/build-and-release`: (modify) Update `xk update` / `selfpath` distribution references from Homebrew-only to shll direct installs + Homebrew fallback.
- `hexokit/toolkit-standards`: (modify) Reflect conformance with revised `shll standards update` (upward delegation to `shll update hexokit`, `--post-swap` visible in `--help`, `--allow-major`, `--skip-brew-update` compat).
- `hexokit/configuration`: (modify) Update any tmux floor references (`3.4` → `3.8`) if present.

## Impact

- **Go Backend**:
  - `app/backend/internal/selfpath/selfpath.go`, `selfpath_test.go`
  - `app/backend/cmd/xk/upgrade.go`, `upgrade_test.go`
  - `app/backend/cmd/xk/serve.go` (and `serve_test.go` if covering `resolveBrewInstalled` / `repointLauncher`)
  - `app/backend/cmd/xk/doctor_test.go`
  - `app/backend/internal/tmux/version.go`, `version_test.go`, `install_hint.go`, `install_hint_test.go`
  - `app/backend/internal/daemon/daemon.go`, `daemon_test.go`
  - `app/backend/tests/demo/shll-update-delegate.demo` (CLI Before/After transcript)
- **What's New**:
  - `docs/whats-new/4.0/index.html` (validated by `TestWhatsNewSourceTree` and `cmd/whats-new --check-post 4.0`)
- **Non-goals / Out of Scope**:
  - Does NOT cut the `v4.0.0` tag (`RH2` is a separate post-merge release gate).
  - Does NOT modify `shll` (`S1`/`RS1` already shipped) or sibling CLI repos (`U1`–`U6`).
  - Does NOT change the SSE `version` wire field name `brewInstalled` or frontend UI components.

## Open Questions

None — all decisions are bound by `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` and verified against live `shll` `v0.3.10` and `shll standards update`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Register `--post-swap` as a visible flag in `hexokit update --help` (not `MarkHidden`) | Verified against live `shll` v0.3.10 binary and `shll standards update`: `shll update` probes `hexokit update --help` for `--post-swap` and falls back to `daemon restart --if-running` if absent | S:95 R:90 A:100 D:100 |
| 2 | Certain | Handle `--quiet` on `shll update` delegation via child stdio suppression/buffering rather than passing `--quiet` to `shll` | Verified `shll` v0.3.10 `shll update --help` defines no `--quiet` flag; passing it would fail with unknown-flag error. Reusing `brewStreams(quiet)` preserves Toolkit Principle 9 and error diagnostics | S:95 R:95 A:100 D:100 |
| 3 | Certain | Gate daemon restart in `--post-swap` on `daemon.IsRunning()` | H4 brief specifies restarting daemon only if currently running; `daemon.Restart` unconditionally starts a stopped daemon, so guarding with `updateDaemonRunningFn()` prevents starting a stopped daemon during `shll install`/`update` | S:90 R:90 A:95 D:95 |
| 4 | Certain | Add `selfpath.IsShllInstalled` / `IsManagedInstalled`, map `libexec/hexokit/<ver>/...` → `bin/hexokit` in `StableFor`, and wire `serve.go` to `IsManagedInstalled` | Without this, shll-installed `v4.0.0` daemons would pin pruned version dirs in `daemon.Restart`/`RK_BIN` and suppress `updatecheck` self-matching, launcher repair, and palette force-update | S:90 R:85 A:95 D:95 |
| 5 | Confident | On `shll update hexokit` delegation, return `shll`'s exit code without running duplicate outer desktop/code-server legs | When `shll` swaps `hexokit`, it invokes `hexokit update --post-swap` which already runs both legs; returning `shll`'s exit code matches `shll standards update` and avoids running desktop/code-server updates twice | S:75 R:85 A:80 D:75 |
| 6 | Confident | Recommend `shll install` when `shll` is on PATH and `https://hexokit.com/install` when `shll` is absent in `tmux.InstallHint` / `UpgradeHint` (never `apt`) | H4 brief designates `shll install` as the primary fix for `tmux >= 3.8`; `https://hexokit.com/install` is the single Brew-free installer when `shll` is absent, and `TestUpgradeHint_NeverRecommendsApt` remains satisfied | S:70 R:90 A:80 D:65 |
| 7 | Confident | Author `docs/whats-new/4.0/index.html` using the hand-drawn SVG sketch style matching `3.28`–`3.44` | Consistent with recent posts, self-contained HTML/CSS/SVG using `--bn-*` tokens, fits 660×420 and 320 px, passes `TestWhatsNewSourceTree` and `cmd/whats-new --check-post 4.0` | S:65 R:95 A:80 D:65 |

7 assumptions (4 certain, 3 confident, 0 tentative, 0 unresolved).
