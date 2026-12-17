# Plan: Pin Test, E2E, CLI-Demo, and CI Lanes to `sahil87/tmux`

**Change**: 261217-c5bx-pin-test-lanes-to-sahil87-tmux
**Intake**: `intake.md`

## Requirements

### Build & Release: Pinned `sahil87/tmux` Manifest & Fetcher

#### R1: Single Pin Manifest
The repository SHALL hold one pin manifest at `configs/tmux/pinned-version.env` defining `TMUX_VERSION` (`3.8a-hk3`) and the four platform SHA256 checksums (`SHA256_DARWIN_AMD64`, `SHA256_DARWIN_ARM64`, `SHA256_LINUX_AMD64`, `SHA256_LINUX_ARM64`) matching `sahil87/tmux` release `v3.8a-hk3`.

- **GIVEN** a clean checkout of the repository
- **WHEN** `configs/tmux/pinned-version.env` is sourced by POSIX/bash shell tooling
- **THEN** `TMUX_VERSION` equals `3.8a-hk3`
- **AND** all four platform checksum variables match the exact release `checksums.txt` digests.

#### R2: Idempotent, Fail-Closed Download, Verification, and Cache Script
`scripts/ensure-pinned-tmux.sh` SHALL read `configs/tmux/pinned-version.env`, detect OS (`linux`/`darwin`) and arch (`amd64`/`arm64`), cache the binary at `${RK_TMUX_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/hexokit/tmux}/${TMUX_VERSION}/bin/tmux`, verify SHA256 fail-closed (`sha256sum` or `shasum -a 256`) before installing atomically, and print only the cached `bin` directory path on stdout.

- **GIVEN** a valid cached binary whose `tmux -V` outputs `tmux ${TMUX_VERSION}`
- **WHEN** `scripts/ensure-pinned-tmux.sh` runs
- **THEN** it prints the cached `bin` directory path on stdout and exits `0` without touching the network.

- **GIVEN** an uncached version and a tarball whose SHA256 does not match the committed checksum
- **WHEN** `scripts/ensure-pinned-tmux.sh` runs
- **THEN** it exits non-zero, writes a diagnostic to stderr, and leaves no binary installed in the cache directory.

- **GIVEN** an uncached version and a valid tarball matching the committed checksum
- **WHEN** `scripts/ensure-pinned-tmux.sh` runs
- **THEN** it verifies the digest, extracts the `tmux` executable, confirms `tmux -V` equals `tmux ${TMUX_VERSION}`, installs it atomically into `<cache>/<version>/bin/tmux`, and prints `<cache>/<version>/bin` on stdout.

### Testing: `PATH`-Prepended Local Recipes, Demo Rig, and CI Lanes

#### R3: Local Test, E2E, and Setup Wiring via `PATH` Prepending
`just setup`, `just test-backend`, `just test-backend-race`, `just test-e2e`, `just test-desktop-e2e`, `just pw`, and `just test` SHALL invoke `scripts/ensure-pinned-tmux.sh` and prepend the returned `bin` directory to `PATH` (never hardcoding binary paths in Go tests or Playwright specs), skipping the prepend when `RK_TEST_STOCK_TMUX=1` is set. `justfile` recipes MUST remain thin one-liners delegating to `scripts/` (Constitution VIII).

- **GIVEN** a local developer machine with stock `/usr/bin/tmux` on `PATH`
- **WHEN** the developer runs `just setup`, `just test-backend`, `just test-backend-race`, `just test-e2e`, `just test-desktop-e2e`, or `just pw`
- **THEN** `tmux` resolves via `PATH` to the cached `sahil87/tmux` `3.8a-hk3` binary while unit tests that prepend fake `tmux` stubs onto `PATH` continue to override it cleanly.

- **GIVEN** `RK_TEST_STOCK_TMUX=1` is set in the environment
- **WHEN** a test script runs
- **THEN** it does not prepend the pinned `tmux` bin dir and uses the caller's `PATH`.

#### R4: CLI Demo Rig `PATH` Order and Pinned Wiring
`scripts/demo.sh` SHALL prepend `$(scripts/ensure-pinned-tmux.sh)` to `PATH` (unless `RK_TEST_STOCK_TMUX=1`) before resolving `cli_tmux`, and `cli_rig_path` SHALL list `${cli_tmux%/*}` BEFORE `$CLI_SYSTEM_PATH` (`$1/bin:${cli_tmux%/*}:$CLI_SYSTEM_PATH:${cli_git%/*}`) so `/usr/bin/tmux` cannot shadow the pinned build. `scripts/test-demo.sh` SHALL verify both the wrapper-`PATH` teardown path and default pinned-`tmux` precedence.

- **GIVEN** `/usr/bin/tmux` exists alongside the pinned `sahil87/tmux` binary
- **WHEN** `just demo <name>` runs a CLI demo pass
- **THEN** `PATH` inside the CLI rig places `${cli_tmux%/*}` before `/usr/bin:/bin` so commands execute the pinned `tmux`.

#### R5: CI Pinned `tmux` Lanes and Stock-`tmux` Compatibility Lane
`.github/workflows/ci.yml` SHALL replace all four `sudo apt-get ... install -y tmux` steps (`backend-test`, `backend-checks`, `e2e`, `desktop`) with `actions/cache` keyed on `configs/tmux/pinned-version.env` + `scripts/ensure-pinned-tmux.sh` prepending to `$GITHUB_PATH`, run `just test-pinned-tmux` in `backend-checks`, add one lightweight `backend-stock-tmux` job (`apt-get tmux`, `RK_TEST_STOCK_TMUX=1`, `go test -race ./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...`), and require `backend-stock-tmux` in `ci-gate`.

- **GIVEN** a CI workflow run on a PR or `main`
- **WHEN** `backend-test`, `backend-checks`, `e2e`, and `desktop` run
- **THEN** each job caches and prepends pinned `sahil87/tmux` `3.8a-hk3` to `$GITHUB_PATH` with zero `apt-get install -y tmux` steps.

- **GIVEN** the same CI workflow run
- **WHEN** `backend-stock-tmux` runs
- **THEN** it installs stock `apt-get tmux`, sets `RK_TEST_STOCK_TMUX=1`, runs `go test -race ./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...`, and reports its status to `ci-gate`.

#### R6: CI Enforcement of Custom-Capability Integration Tests
In `app/backend/internal/tmuxctl/integration_test.go`, `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` and `TestIntegration_KillServerWhileAttached_NoPTY` MUST fail via `t.Fatalf` (not skip) when `tmux.ProbeFeatures` lacks `OptionNotify`, `NoTarget`, or `NoPTY` AND `CI=true` with `RK_TEST_STOCK_TMUX != "1"`; they SHALL continue to `t.Skipf` for local non-CI runs on stock `tmux` and for `RK_TEST_STOCK_TMUX=1`.

- **GIVEN** `CI=true` and `RK_TEST_STOCK_TMUX` unset (or != `1`)
- **WHEN** `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` or `TestIntegration_KillServerWhileAttached_NoPTY` runs against a stock `tmux` lacking `#{hexokit_features}`
- **THEN** the test fails via `t.Fatalf` rather than skipping.

- **GIVEN** `CI=true` and `RK_TEST_STOCK_TMUX=1` (or `CI` unset)
- **WHEN** either test runs against stock `tmux`
- **THEN** the test skips via `t.Skipf`.

#### R7: Context and Backlog Updates
`fab/project/context.md` SHALL document that `just setup` caches the pinned `sahil87/tmux` build from `configs/tmux/pinned-version.env`, and `fab/backlog.md` SHALL mark `[c5bx]` done (`- [x] [c5bx]`).

- **GIVEN** the change is ready for review
- **WHEN** `fab/backlog.md` and `fab/project/context.md` are inspected
- **THEN** `[c5bx]` is marked `- [x]` and `fab/project/context.md` § Testing notes the pinned `sahil87/tmux` setup step.

### Design Decisions

#### Prepend cached pinned `tmux` bin dir to `PATH` instead of hardcoding paths
**Decision**: Prepend `${cache}/${TMUX_VERSION}/bin` to `PATH` in recipes, harness scripts, and CI `$GITHUB_PATH`, leaving all Go code and test scripts calling `tmux` via `PATH`.
**Why**: ~48 Go unit tests put a fake `tmux` on `PATH` and 200+ call sites plus e2e scripts invoke `tmux` by name; hardcoding paths would break fake-tmux test isolation.
**Rejected**: Hardcoding an env var or absolute binary path inside `internal/tmux` or test helpers.
*Introduced by*: 261217-c5bx-pin-test-lanes-to-sahil87-tmux

#### Single pin manifest and fail-closed fetcher shared by local and CI
**Decision**: Commit `configs/tmux/pinned-version.env` (`TMUX_VERSION` + 4 platform SHA256s) and `scripts/ensure-pinned-tmux.sh` consumed by `just setup`, local test/e2e/demo scripts, and CI workflows.
**Why**: One source of truth keeps local and CI lanes identical, eliminates drift, and verifies downloads fail-closed before atomic installation.
**Rejected**: Duplicating version/checksums in `ci.yml` or installing stock `apt-get tmux` on Ubuntu runners.
*Introduced by*: 261217-c5bx-pin-test-lanes-to-sahil87-tmux

## Tasks

### Phase 1: Setup & Core Fetcher

- [x] T001 Create `configs/tmux/pinned-version.env` with exact `3.8a-hk3` pin/checksums, implement fail-closed `scripts/ensure-pinned-tmux.sh`, and add unit tests in `scripts/test-ensure-pinned-tmux.sh` <!-- R1, R2 -->

### Phase 2: Local Test, E2E, and CLI-Demo Wiring

- [x] T002 Wire `scripts/ensure-pinned-tmux.sh` `PATH` prepending (with `RK_TEST_STOCK_TMUX=1` opt-out) across `justfile`, `scripts/test-backend.sh`, `scripts/test-backend-race.sh`, `scripts/test-e2e.sh`, `scripts/pw.sh`, and `scripts/test-all.sh` <!-- R3 -->
- [x] T003 Wire `scripts/ensure-pinned-tmux.sh` into `scripts/demo.sh`, fix `cli_rig_path` to put `${cli_tmux%/*}` before `$CLI_SYSTEM_PATH`, and update `scripts/test-demo.sh` to verify both wrapper-`PATH` teardown and pinned-`tmux` precedence <!-- R4 -->

### Phase 3: CI Workflow & Backend Enforcement

- [x] T004 Update `.github/workflows/ci.yml` to replace all four `apt-get tmux` steps with cached `scripts/ensure-pinned-tmux.sh` + `$GITHUB_PATH`, run `just test-pinned-tmux` in `backend-checks`, and add `backend-stock-tmux` to jobs and `ci-gate` <!-- R5 -->
- [x] T005 Enforce custom-capability tests in CI inside `app/backend/internal/tmuxctl/integration_test.go` (`requireCustomCapabilities` + unit test `TestMustEnforceCustomCapabilities`), update `fab/project/context.md`, and mark `[c5bx]` done in `fab/backlog.md` <!-- R6, R7 -->

## Acceptance

### Functional Completeness

- [ ] A-001 R1: `configs/tmux/pinned-version.env` exists and holds `TMUX_VERSION=3.8a-hk3` and all four exact SHA256 checksums for `darwin-amd64`, `darwin-arm64`, `linux-amd64`, and `linux-arm64`.
- [ ] A-002 R2: `scripts/ensure-pinned-tmux.sh` downloads, verifies SHA256 fail-closed, extracts atomically into `${RK_TMUX_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/hexokit/tmux}/${TMUX_VERSION}/bin/tmux`, confirms `tmux -V`, and prints only the cached `bin` directory on stdout.
- [ ] A-003 R3: `just setup`, `just test-backend`, `just test-backend-race`, `just test-e2e`, `just test-desktop-e2e`, `just pw`, and `just test` prepend the pinned `tmux` bin dir to `PATH` (skipping when `RK_TEST_STOCK_TMUX=1`) without hardcoding binary paths, and `justfile` recipes remain thin delegations to `scripts/`.
- [ ] A-004 R4: `scripts/demo.sh` prepends pinned `tmux` to `PATH` (unless `RK_TEST_STOCK_TMUX=1`) and `cli_rig_path` places `${cli_tmux%/*}` before `$CLI_SYSTEM_PATH`.
- [ ] A-005 R5: `.github/workflows/ci.yml` replaces all four `apt-get tmux` steps (`backend-test`, `backend-checks`, `e2e`, `desktop`) with `actions/cache` + `scripts/ensure-pinned-tmux.sh` (`$GITHUB_PATH`), runs `just test-pinned-tmux` in `backend-checks`, adds `backend-stock-tmux` (`apt-get tmux`, `RK_TEST_STOCK_TMUX=1`, `go test -race ./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...`), and requires `backend-stock-tmux` in `ci-gate`.
- [ ] A-006 R6: `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` and `TestIntegration_KillServerWhileAttached_NoPTY` in `app/backend/internal/tmuxctl/integration_test.go` fail via `t.Fatalf` when custom features are absent under `CI=true` (unless `RK_TEST_STOCK_TMUX=1`) and skip otherwise.
- [ ] A-007 R7: `fab/project/context.md` § Testing mentions pinned `sahil87/tmux` caching via `just setup` and `fab/backlog.md` marks `[c5bx]` done (`- [x]`).

### Scenario Coverage

- [ ] A-008 R2: `scripts/test-ensure-pinned-tmux.sh` passes, proving cache-hit skips network, checksum mismatch fails closed with nothing installed, valid tarball downloads/verifies/installs atomically, and cached version mismatch triggers re-download.
- [ ] A-009 R3: `just lint`, `just test-backend-race`, `just test-pinned-tmux`, `just test-demo`, and `just test-release` pass with pinned `tmux 3.8a-hk3` on `PATH` and `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` + `TestIntegration_KillServerWhileAttached_NoPTY` PASS (not SKIP).
- [ ] A-010 R6: `TestMustEnforceCustomCapabilities` in `app/backend/internal/tmuxctl/integration_test.go` verifies the `(CI, RK_TEST_STOCK_TMUX)` decision matrix.

### Edge Cases & Error Handling

- [ ] A-011 R2: `scripts/ensure-pinned-tmux.sh` cleans up temporary download/extract directories via `EXIT` trap on both success and failure, and handles concurrent invocations safely via atomic temp-file rename inside the target `bin` directory.
- [ ] A-012 R4: `scripts/test-demo.sh` passes both its guard-shim wrapper teardown test and its pinned-`tmux` precedence assertion.

### Code Quality

- [ ] A-013 Pattern consistency: New shell scripts use `set -euo pipefail`, quote expansions safely, follow neighboring `scripts/` conventions, and Go code passes `just lint` (`golangci-lint`).
- [ ] A-014 No unnecessary duplication: `scripts/ensure-pinned-tmux.sh` is the sole manifest reader/downloader, and `requireCustomCapabilities` is shared by both custom-capability integration tests.

### Security

- [ ] A-015 R2: `scripts/ensure-pinned-tmux.sh` verifies SHA256 fail-closed against `configs/tmux/pinned-version.env` before extracting or executing the downloaded archive, and exits non-zero if neither `sha256sum` nor `shasum` is available.

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Support `RK_TMUX_PIN_FILE` and `RK_TMUX_DOWNLOAD_BASE_URL` env overrides in `scripts/ensure-pinned-tmux.sh` | Enables hermetic offline unit testing in `scripts/test-ensure-pinned-tmux.sh` using `file://` URLs without mutating repo files or hitting GitHub | S:90 R:95 A:95 D:95 |
| 2 | Confident | Run `test-pinned-tmux` as a phase in `scripts/test-all.sh` and a step in CI `backend-checks` | Keeps the new fetcher script's fail-closed verification continuously tested locally and in CI with <1s runtime | S:85 R:95 A:90 D:90 |

2 assumptions (1 certain, 1 confident, 0 tentative).
