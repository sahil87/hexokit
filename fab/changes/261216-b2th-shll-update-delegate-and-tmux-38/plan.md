# Plan: Delegate `xk update` to `shll`, Bump `tmux >= 3.8` Floor, and Author `4.0` What's New

**Change**: 261216-b2th-shll-update-delegate-and-tmux-38
**Intake**: `intake.md`

## Requirements

### Self-Path & Daemon Install Detection

#### R1: Recognize `shll`-managed installs and derive stable paths
`internal/selfpath` SHALL provide pure, zero-stat helpers `IsShllInstalled(resolvedPath string) bool` and `IsManagedInstalled(resolvedPath string) bool`, and `StableFor(resolved string) string` SHALL map shll-managed versioned `libexec/hexokit/<ver>/...` paths to their version-stable `<root>/bin/hexokit` symlink while preserving existing Homebrew `/Cellar/<keg>/` mappings and pass-through behavior for all other paths.

- **GIVEN** a resolved executable path under `<root>/libexec/hexokit/4.0.0/hexokit` (default `~/.local/share/shll` or custom `SHLL_HOME`)
- **WHEN** `selfpath.IsShllInstalled`, `selfpath.IsManagedInstalled`, and `selfpath.StableFor` are called
- **THEN** `IsShllInstalled` and `IsManagedInstalled` both return `true`
- **AND** `StableFor` returns `<root>/bin/hexokit`

- **GIVEN** a resolved executable path under `<root>/shll/bin/hexokit`
- **WHEN** `selfpath.IsShllInstalled` and `selfpath.StableFor` are called
- **THEN** `IsShllInstalled` returns `true` and `StableFor` returns the path unchanged

- **GIVEN** a dev build path (e.g., `/home/u/code/hexokit/dist/hexokit`)
- **WHEN** `selfpath.IsShllInstalled`, `selfpath.IsBrewInstalled`, and `selfpath.IsManagedInstalled` are called
- **THEN** all three return `false` and `StableFor` returns the path unchanged

#### R2: Treat `shll`-managed daemons as managed at `xk serve` startup
`cmd/xk/serve.go` SHALL determine managed-install status via `selfpath.IsManagedInstalled(selfPath)` so shll-managed daemons repair the rk-owned hook launcher symlink on startup, match their own HexoKit update row in `updatecheck.New`, and advertise managed status in `apiServer.SetVersion` (keeping the existing SSE `brewInstalled` wire key unchanged).

- **GIVEN** a daemon running from `~/.local/share/shll/libexec/hexokit/4.0.0/hexokit`
- **WHEN** `resolveManagedInstalled()` (formerly `resolveBrewInstalled()`) runs during `xk serve` startup
- **THEN** it returns `true`, enabling launcher repoint, `updatecheck` self-matching, and palette force-update visibility

### CLI Update Delegation & Post-Swap Hook

#### R3: Delegate `xk update` up to `shll update hexokit` with `--allow-major` and `--quiet` support
When `xk update` runs without `--post-swap`, if the resolved binary is managed (`selfpath.IsManagedInstalled`) and `shll` is discoverable (via `exec.LookPath("shll")`, or `<shllRoot>/bin/shll` fallback for shll-managed binaries), `xk update` MUST delegate to `shll update hexokit` (adding `--allow-major` when `--allow-major` is set) using `exec.CommandContext` with explicit argument slices, a generous timeout (`30m`), and graceful cancellation (`SIGTERM` + `30s` `WaitDelay`), returning `shll`'s exit status without running duplicate outer desktop/code-server legs. Under `--quiet`, `xk update` MUST suppress child stdout and buffer child stderr (wrapping stderr into the returned error on non-zero exit) and MUST NOT pass `--quiet` to `shll update`.

- **GIVEN** a shll-managed or Homebrew-installed `hexokit` binary and `shll` present on `PATH`
- **WHEN** `xk update` runs
- **THEN** it invokes `shll update hexokit` (no `brew` calls, no duplicate desktop/code-server legs) and returns `shll`'s exit code

- **GIVEN** a managed binary with `shll` present
- **WHEN** `xk update --allow-major --quiet` runs
- **THEN** it invokes `shll update --allow-major hexokit` (without `--quiet` in argv), discards child stdout, buffers child stderr, and includes buffered stderr if `shll` exits non-zero

#### R4: Expose visible `--post-swap` hook on `xk update`
`xk update` MUST expose a `--post-swap` bool flag that appears in `hexokit update --help` (NOT `MarkHidden`, because `shll` `v0.3.10` probes `hexokit update --help` for `--post-swap`). When `--post-swap` is set, `xk update` MUST skip CLI binary download/delegation and execute only the post-swap side effects on the current binary: (1) repoint any rk-owned hook launcher symlink toward the current resolved binary, (2) restart the daemon via `daemon.Restart` with `selfpath.StableFor(resolved)` **only if `daemon.IsRunning()` is true**, (3) run `runUpdateDesktopLeg` (fail-independent, silent skip when not installed or unsupported OS), and (4) run best-effort `runUpdateCodeServerLeg` (warnings only, never failing the command).

- **GIVEN** `hexokit update --help` is invoked
- **WHEN** its help text is inspected
- **THEN** `--post-swap`, `--allow-major`, and `--skip-brew-update` all appear in the output

- **GIVEN** `xk update --post-swap` runs while the daemon is running
- **WHEN** `RunE` executes
- **THEN** neither `shll` nor `brew` is invoked, the hook launcher is repointed if present, `restartDaemonFn` is called with `selfpath.StableFor(resolved)`, and the desktop and code-server legs run

- **GIVEN** `xk update --post-swap` runs while the daemon is NOT running
- **WHEN** `RunE` executes
- **THEN** `restartDaemonFn` is NOT called, while launcher repoint, desktop leg, and code-server leg still run

#### R5: Preserve Homebrew fallback, `--skip-brew-update` compatibility, and dev-build guidance
When `shll` is absent and the binary is Homebrew-installed (`selfpath.IsBrewInstalled`), `xk update` SHALL execute the existing Homebrew CLI leg (honoring `--skip-brew-update`) plus the desktop and code-server legs. When `--skip-brew-update` is passed on the `shll` delegation or `--post-swap` paths, it SHALL be accepted as a no-op. For dev/unmanaged builds (or shll-managed builds where `shll` cannot be found), `xk update` SHALL print manual-update guidance naming `https://hexokit.com/install` and `git pull && just build` to stdout (exit 0 for the CLI leg) and continue to the desktop and code-server legs.

- **GIVEN** a Homebrew Cellar binary and `shll` NOT found
- **WHEN** `xk update --skip-brew-update` runs
- **THEN** `brew update` is skipped while `brew info`, `brew upgrade`, launcher repoint, `brew cleanup`, daemon restart, desktop leg, and code-server leg run as before

- **GIVEN** a dev build binary
- **WHEN** `xk update` runs
- **THEN** stdout prints manual-update guidance referencing `https://hexokit.com/install` and `git pull && just build`, exits 0 for the CLI leg, and runs the desktop and code-server legs

### tmux Version Floor & Hints

#### R6: Bump `tmux` version floor from `3.4` to `3.8`
`app/backend/internal/tmux/version.go` SHALL define `FloorMajor = 3`, `FloorMinor = 8`, and `FloorString = "3.8"`. `Version.BelowFloor()` SHALL keep `>=` semantics so `3.8` and `3.8a` are NOT below floor while `3.7` and older (including `3.4`–`3.6a`) ARE below floor.

- **GIVEN** `tmux 3.7` and `tmux 3.4`
- **WHEN** `ParseVersion(s).BelowFloor()` is evaluated
- **THEN** both return `true`

- **GIVEN** `tmux 3.8`, `tmux 3.8a`, and `tmux 4.0`
- **WHEN** `ParseVersion(s).BelowFloor()` is evaluated
- **THEN** all return `false`

#### R7: Recommend `shll install` in `tmux.InstallHint` and `tmux.UpgradeHint`
`app/backend/internal/tmux/install_hint.go` SHALL make `shll install` (which provisions managed static `tmux >= 3.8`) the primary remediation on `darwin` and `linux` instead of `brew install tmux` or distro package managers: when `lookPath("shll")` succeeds, recommend `shll install`; when `shll` is absent on `darwin`/`linux`, point to `curl -fsSL https://hexokit.com/install | sh` (and `shll install` for upgrade). Unsupported OSes SHALL retain their generic fallback messages, and `UpgradeHint` MUST never recommend `apt`.

- **GIVEN** `goos` is `darwin` or `linux` and `shll` is on `PATH`
- **WHEN** `InstallHint` and `UpgradeHint` are called
- **THEN** `InstallHint` returns `"install with: shll install"` and `UpgradeHint` returns `"tmux <raw> is below the supported 3.8 — upgrade with: shll install"`

- **GIVEN** `goos` is `darwin` or `linux` and `shll` is NOT on `PATH`
- **WHEN** `InstallHint` and `UpgradeHint` are called
- **THEN** both direct the user to `curl -fsSL https://hexokit.com/install | sh` and neither mentions `apt`

### What's New `4.0` Post

#### R8: Author valid `docs/whats-new/4.0/index.html` for the `v4.0.0` major release
`docs/whats-new/4.0/index.html` SHALL conform to every rule in `docs/whats-new/_README.md` (required `<title>` ≤ 80 chars, `<meta name="description">` ≤ 160 chars, `<meta name="robots" content="noindex">`, exact `../_shared/banner.css` and `../_shared/banner.js` `defer`, no `hexokit:status`, zero external resources, under 1 MB, `--bn-*` light/dark theming, meaningful `prefers-reduced-motion` resting state, fits 660×420 and 320 px, self-contained SVG graphic, no emoji, ends with a concrete command) and highlight: (1) direct Brew-free `shll` installs & `xk update` delegation, (2) managed `tmux >= 3.8`, (3) fast ~5s host linking with QR code, and (4) restoring snapshotted workspaces after session cycling (`xk mux snapshot offers` / `restore`). It MUST pass `TestWhatsNewSourceTree` and `go run ./cmd/whats-new --source ../../docs/whats-new --check-post 4.0` (`present`).

- **GIVEN** `docs/whats-new/4.0/index.html` exists
- **WHEN** `TestWhatsNewSourceTree` and `go run ./cmd/whats-new --source ../../docs/whats-new --check-post 4.0` execute
- **THEN** the test passes and the checker outputs `present`

### Design Decisions

#### Visible `--post-swap` flag (not hidden)
**Decision**: Register `--post-swap` as a visible flag on `updateCmd` rather than calling `MarkHidden("post-swap")`.
**Why**: Live `shll` `v0.3.10` (already shipped in RS1) and `shll standards update` probe `hexokit update --help` for the literal string `--post-swap` to decide whether to invoke the post-swap hook or fall back to `hexokit daemon restart --if-running`. Hiding the flag would silently skip desktop and code-server updates on every `shll update`.
**Rejected**: `updateCmd.Flags().MarkHidden("post-swap")` — breaks `shll` `v0.3.10`'s `--help` capability probe.
*Introduced by*: 261216-b2th-shll-update-delegate-and-tmux-38

#### Handle `--quiet` on `shll` child streams instead of passing `--quiet`
**Decision**: Suppress/buffer child stdio via `brewStreams(quiet)` when delegating `xk update --quiet` to `shll update hexokit` rather than passing `--quiet` in argv.
**Why**: `shll` `v0.3.10` (`shll update --help`) defines no `--quiet` flag and fails on unknown flags; stream-level gating preserves Toolkit Principle 9 (data + errors survive, chatter suppressed) identically to `runBrewFn`.
**Rejected**: Forwarding `--quiet` to `shll update` — exits non-zero with `unknown flag: --quiet`.
*Introduced by*: 261216-b2th-shll-update-delegate-and-tmux-38

### Non-Goals

- Cutting the `v4.0.0` release tag (`RH2` is a separate post-merge release gate).
- Modifying `shll` (`S1`/`RS1` already live) or sibling CLI repos (`U1`–`U6`).
- Renaming the SSE `version` wire field `brewInstalled` or modifying frontend components.

## Tasks

### Phase 1: Self-Path & Daemon Managed-Install Detection

- [x] T001 Extend `app/backend/internal/selfpath/selfpath.go` with `IsShllInstalled`, `IsManagedInstalled`, and shll `libexec/hexokit/` mapping in `StableFor`, add unit tests in `app/backend/internal/selfpath/selfpath_test.go`, and wire `app/backend/cmd/xk/serve.go` (`resolveBrewInstalled` → `IsManagedInstalled`) with test coverage in `app/backend/cmd/xk/serve_launcher_test.go` <!-- R1 --> <!-- R2 -->

### Phase 2: `xk update` Delegation & `--post-swap` Hook

- [x] T002 Implement `shll update hexokit` delegation, `--allow-major`, visible `--post-swap` (launcher repoint, if-running daemon restart, desktop leg, best-effort code-server leg), quiet stdio gating, Homebrew fallback, and updated dev-build guidance/help in `app/backend/cmd/xk/upgrade.go`, add comprehensive unit tests in `app/backend/cmd/xk/upgrade_test.go`, and add CLI demo `app/backend/tests/demo/shll-update-delegate.demo` <!-- R3 --> <!-- R4 --> <!-- R5 -->

### Phase 3: `tmux >= 3.8` Floor & Hints

- [x] T003 [P] Bump `FloorMajor`/`FloorMinor`/`FloorString` to `3.8` in `app/backend/internal/tmux/version.go`, update `InstallHint` and `UpgradeHint` to recommend `shll install` / `https://hexokit.com/install` in `app/backend/internal/tmux/install_hint.go`, update `app/backend/internal/daemon/daemon.go` floor comment, and update tests in `app/backend/internal/tmux/version_test.go`, `app/backend/internal/tmux/install_hint_test.go`, `app/backend/cmd/xk/doctor_test.go`, and `app/backend/internal/daemon/daemon_test.go` <!-- R6 --> <!-- R7 -->

### Phase 4: What's New `4.0` Post & Verification

- [x] T004 [P] Author `docs/whats-new/4.0/index.html` following `docs/whats-new/_README.md` (SVG sketch, `--bn-*` theming, reduced-motion resting state, 4 `tooltag` items covering Brew-free installs, managed `tmux >= 3.8`, fast host linking, and layout snapshot restore) and verify with `cmd/whats-new --check-post 4.0` and `TestWhatsNewSourceTree` <!-- R8 -->
- [x] T005 Run full verification gates (`just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, `just build`) and confirm zero regressions <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R6 --> <!-- R7 --> <!-- R8 -->

## Execution Order

- T001 blocks T002 (`upgrade.go` depends on `selfpath.IsShllInstalled`, `selfpath.IsManagedInstalled`, and `selfpath.StableFor`)
- T003 and T004 are independent and may run alongside T001–T002
- T005 runs last after T001–T004

## Acceptance

### Functional Completeness

- [x] A-001 R1: `selfpath.IsShllInstalled`, `selfpath.IsManagedInstalled`, and `selfpath.StableFor` handle shll `libexec/hexokit/<ver>/...`, `shll/bin/...`, Homebrew `/Cellar/<keg>/`, and dev paths with unit tests passing
- [x] A-002 R2: `cmd/xk/serve.go` uses `selfpath.IsManagedInstalled` so shll-managed daemons run launcher repair, `updatecheck` self-matching, and advertise managed status via `SetVersion`
- [x] A-003 R3: `xk update` delegates managed installs (shll or Homebrew) to `shll update [--allow-major] hexokit` when `shll` is found, handles `--quiet` via child streams without passing `--quiet` to `shll`, and does not run duplicate outer desktop/code-server legs
- [x] A-004 R4: `hexokit update --help` lists `--post-swap`, `--allow-major`, and `--skip-brew-update`; `xk update --post-swap` skips CLI downloads, repoints the hook launcher, restarts the daemon only when `daemon.IsRunning()` is true, and runs the desktop and code-server legs
- [x] A-005 R5: When `shll` is absent, Homebrew Cellar installs still execute the existing Homebrew fallback (honoring `--skip-brew-update`), and dev builds print updated manual-update guidance naming `https://hexokit.com/install` and exit 0 for the CLI leg
- [x] A-006 R6: `internal/tmux/version.go` defines `FloorMajor = 3`, `FloorMinor = 8`, `FloorString = "3.8"`, and `BelowFloor()` returns `true` for `<= 3.7` and `false` for `>= 3.8`
- [x] A-007 R7: `tmux.InstallHint` and `tmux.UpgradeHint` recommend `shll install` when `shll` is on PATH and `curl -fsSL https://hexokit.com/install | sh` when absent on `darwin`/`linux`, preserve generic fallbacks on other OSes, and never recommend `apt`
- [x] A-008 R8: `docs/whats-new/4.0/index.html` covers Brew-free installs, managed `tmux >= 3.8`, fast host linking, and snapshot restore, passes `TestWhatsNewSourceTree`, and reports `present` from `go run ./cmd/whats-new --source ../../docs/whats-new --check-post 4.0`

### Behavioral Correctness

- [x] A-009 R3: `runShllUpdateFn` builds `exec.CommandContext` with explicit argv slices, 30m timeout, and graceful `SIGTERM` + 30s `WaitDelay` cancellation (no shell strings, no `SIGKILL` mid-transaction)
- [x] A-010 R4: `xk update --post-swap` with a stopped daemon skips `restartDaemonFn` completely while still running desktop and code-server legs
- [x] A-011 R6: `doctor_test.go` and `daemon_test.go` verify `3.8`/`3.8a` pass silently at/above floor and `< 3.8` emits the shared `UpgradeHint`

### Scenario Coverage

- [x] A-012 R3: `upgrade_test.go` tests shll-managed delegation, Homebrew-to-shll migration delegation, `--allow-major` forwarding, `--quiet` stdout suppression + stderr error wrapping, and `--skip-brew-update` no-op compatibility
- [x] A-013 R4: `upgrade_test.go` tests `--post-swap` with daemon running vs stopped, launcher repoint, fail-independent CLI+desktop error joining, and best-effort code-server warning isolation
- [x] A-014 R5: `app/backend/tests/demo/shll-update-delegate.demo` exercises the changed CLI surface cleanly via `just test-demo`

### Edge Cases & Error Handling

- [x] A-015 R3: A shll-managed binary invoked when `shll` is not on ambient `PATH` resolves sibling `<shllRoot>/bin/shll` before falling back to unmanaged guidance
- [x] A-016 R7: `UpgradeHint` never recommends `apt` even when `apt-get` is the only package manager on `PATH`

### Code Quality

- [x] A-017 Pattern consistency: New helpers, seams, and tests follow existing `internal/selfpath`, `cmd/xk/upgrade.go`, and `internal/tmux` conventions (no god functions, no comment narration)
- [x] A-018 No unnecessary duplication: Existing helpers (`brewStreams`, `repointLauncherTarget`, `runUpdateDesktopLeg`, `runUpdateCodeServerLeg`) are reused rather than duplicated
- [x] A-019 Verification gates: `just lint`, `just test-backend-race`, `just test-demo`, `just test-frontend`, and `just build` all pass

### Security

- [x] A-020 R3: All new subprocess invocations use `exec.CommandContext` with explicit argument slices and bounded timeouts — zero shell string interpolation (Constitution I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality and retains the Homebrew fallback path and `--skip-brew-update` flag required by R5 (legacy `linuxPackageManagers` in `install_hint.go` was already removed in this diff).

## Deferred Findings

- scope — `app/backend/api/update.go:42,339` — When `shll` is absent from ambient `PATH` on a shll-managed daemon, `lookShllFn` only checks `exec.LookPath("shll")` (no sibling `<shllRoot>/bin/shll` fallback) and `handleSelfUpdate` gates on `selfpath.IsBrewInstalled(selfPath)`, returning 409 "hexokit was not installed via Homebrew" despite `serve.go` advertising managed status via `selfpath.IsManagedInstalled`. Consider aligning `api/update.go` with the sibling shll lookup and managed-install messaging in a follow-up.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Register `--post-swap` as a visible flag in `hexokit update --help` (not `MarkHidden`) | Live `shll` v0.3.10 probes `hexokit update --help` for `--post-swap` per `shll standards update`; hiding it would silently break desktop/code-server updates | S:95 R:90 A:100 D:100 |
| 2 | Certain | Handle `--quiet` via child stdio suppression/buffering without passing `--quiet` to `shll update` | Live `shll` v0.3.10 `shll update` has no `--quiet` flag and fails on unknown flags | S:95 R:95 A:100 D:100 |
| 3 | Certain | Guard `--post-swap` daemon restart with `daemon.IsRunning()` | `daemon.Restart` unconditionally starts a stopped daemon; gating matches H4 brief and `shll`'s `daemon restart --if-running` fallback | S:90 R:90 A:95 D:95 |
| 4 | Certain | Wire `serve.go` managed-install detection through `selfpath.IsManagedInstalled` and map `libexec/hexokit/` → `bin/hexokit` in `StableFor` | Prevents shll-installed v4.0.0 daemons from pinning pruned version dirs or suppressing self update-checks | S:90 R:85 A:95 D:95 |
| 5 | Confident | Skip duplicate outer desktop/code-server legs when delegating to `shll update hexokit` | `shll` invokes `hexokit update --post-swap` on swap, which already runs both legs; matches `shll standards update` | S:75 R:85 A:80 D:75 |
| 6 | Confident | Point `tmux.InstallHint` / `UpgradeHint` at `shll install` (when present) and `https://hexokit.com/install` (when absent) | Matches H4 brief and eliminates Homebrew/apt recommendations that cannot deliver `tmux >= 3.8` | S:70 R:90 A:80 D:65 |
| 7 | Confident | Author `docs/whats-new/4.0/index.html` in the established wobbled SVG-sketch house style | Consistent with `3.28`–`3.44`, self-contained `--bn-*` themed, passes `TestWhatsNewSourceTree` | S:65 R:95 A:80 D:65 |

7 assumptions (4 certain, 3 confident, 0 tentative).
