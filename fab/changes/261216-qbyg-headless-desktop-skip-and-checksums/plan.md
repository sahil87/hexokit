# Plan: Headless Linux `rk-desktop` Skip and Release `checksums.txt`

**Change**: 261216-qbyg-headless-desktop-skip-and-checksums
**Intake**: `intake.md`

## Requirements

### CLI (`xk desktop`): Headless Linux Display Gate

#### R1: Testable Display-Environment Detection Seam
`app/backend/cmd/xk/desktop.go` SHALL expose a package-level testable seam `desktopHasDisplayFn = defaultDesktopHasDisplay` (mirroring `desktopGOOS`). `defaultDesktopHasDisplay` MUST return `true` when `desktopGOOS != "linux"`, and when `desktopGOOS == "linux"` MUST return `true` if and only if at least one of `DISPLAY`, `WAYLAND_DISPLAY`, or `XDG_CURRENT_DESKTOP` is non-empty in the process environment.

- **GIVEN** `desktopGOOS == "darwin"` and `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` are all unset
- **WHEN** `defaultDesktopHasDisplay()` is called
- **THEN** it returns `true`

- **GIVEN** `desktopGOOS == "linux"` and `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` are all unset
- **WHEN** `defaultDesktopHasDisplay()` is called
- **THEN** it returns `false`

- **GIVEN** `desktopGOOS == "linux"` and any single one of `DISPLAY`, `WAYLAND_DISPLAY`, or `XDG_CURRENT_DESKTOP` is non-empty while the other two are unset
- **WHEN** `defaultDesktopHasDisplay()` is called
- **THEN** it returns `true`

#### R2: Headless Linux Refusal and `--force` Override on `xk desktop install`
`app/backend/cmd/xk/desktop.go` SHALL define the sentinel error `errDesktopHeadlessLinux = fmt.Errorf("xk desktop requires a graphical display on Linux (no DISPLAY or WAYLAND_DISPLAY set; pass --force to install anyway)")`. In `runDesktopInstall`, flag validation via `desktopInstaller(cmd, sink)` MUST run first (preserving exit 2 for `--path ""`), and immediately afterward — before `ins.ResolveRelease(ctx, tag)` — if `!force && desktopGOOS == "linux" && !desktopHasDisplayFn()`, `runDesktopInstall` MUST return `errDesktopHeadlessLinux` (exit 1) without issuing any HTTP request. Passing `--force` MUST bypass the headless refusal and execute the normal install flow. `desktopInstallCmd`'s `--force` flag usage and `Long` help text SHALL document overriding both version state and the headless Linux check while leaving running-app handling unchanged; `desktopUpdateCmd`'s `--force` help SHALL remain scoped to version state only.

- **GIVEN** `desktopGOOS == "linux"` and `desktopHasDisplayFn()` returns `false`
- **WHEN** `xk desktop install` runs without `--force`
- **THEN** it exits with code 1 and error `xk desktop requires a graphical display on Linux (no DISPLAY or WAYLAND_DISPLAY set; pass --force to install anyway)`
- **AND** zero HTTP requests are made to the release API or asset endpoints

- **GIVEN** `desktopGOOS == "linux"` and `desktopHasDisplayFn()` returns `false`
- **WHEN** `xk desktop install --force` runs
- **THEN** the headless gate is bypassed and the normal release resolution and installation run to completion

- **GIVEN** `desktopGOOS == "linux"` and `desktopHasDisplayFn()` returns `false`
- **WHEN** `xk desktop install --path ""` runs
- **THEN** it exits with code 2 (usage error naming `--path`) before the headless refusal

#### R3: Headless Linux Refusal on Uninstalled `xk desktop status`
In `runDesktopStatus`, flag validation via `desktopInstaller(cmd, sink)` MUST run first (preserving exit 2 for `--path ""`), followed by the local disk probe `ins.InstalledVersion(ctx)`. When `installed == "" && desktopGOOS == "linux" && !desktopHasDisplayFn()`, `runDesktopStatus` MUST return `errDesktopHeadlessLinux` (exit 1) before calling `ins.ResolveRelease(ctx, "")` (zero HTTP requests). When an existing desktop install is present on disk (`installed != ""`), `runDesktopStatus` MUST proceed normally and print `Installed:` and `Latest:` (exit 0). `desktopStatusCmd.Long` SHALL document the headless Linux refusal behavior.

- **GIVEN** `desktopGOOS == "linux"`, `desktopHasDisplayFn()` returns `false`, and no desktop install exists on disk
- **WHEN** `xk desktop status` runs
- **THEN** it exits with code 1 and returns `errDesktopHeadlessLinux`
- **AND** zero HTTP requests are made

- **GIVEN** `desktopGOOS == "linux"`, `desktopHasDisplayFn()` returns `false`, and a desktop install already exists on disk (`current` symlink resolves to `3.20.7`)
- **WHEN** `xk desktop status` runs
- **THEN** it exits with code 0 and prints `Installed: v3.20.7` and `Latest:` normally

- **GIVEN** `desktopGOOS == "linux"` and `desktopHasDisplayFn()` returns `false`
- **WHEN** `xk desktop status --path ""` runs
- **THEN** it exits with code 2 (usage error naming `--path`)

### Release CI: Checksums Manifest

#### R4: Generate and Upload `dist/checksums.txt` in `.github/workflows/release.yml`
In `.github/workflows/release.yml`'s `release` job, immediately after the `Cross-compile` step builds the four `dist/hexokit-{os}-{arch}.tar.gz` tarballs, the workflow MUST generate `dist/checksums.txt` via `(cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)` so each line contains the SHA256 digest and relative tarball filename (`hexokit-<os>-<arch>.tar.gz`). The `Create GitHub Release` (`softprops/action-gh-release`) step MUST upload `dist/checksums.txt` alongside `dist/*.tar.gz`.

- **GIVEN** `.github/workflows/release.yml` finishes the `Cross-compile` step producing `dist/hexokit-{darwin,linux}-{arm64,amd64}.tar.gz`
- **WHEN** the checksum generation and `Create GitHub Release` steps execute
- **THEN** `dist/checksums.txt` contains SHA256 lines for all four `hexokit-*.tar.gz` tarballs using relative filenames (no `dist/` path prefix)
- **AND** `softprops/action-gh-release` uploads both `dist/*.tar.gz` and `dist/checksums.txt`

### PR Evidence: CLI Demo Transcript

#### R5: Headless Linux CLI Demo Spec
`app/backend/tests/demo/headless-desktop-skip.demo` SHALL exercise `xk desktop install --help`, `xk desktop status`, and `xk desktop install` under the demo harness's cleared environment (where `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` are unset) so `just demo headless-desktop-skip --before` produces Before/After text transcripts per Constitution § PR Evidence.

- **GIVEN** the CLI demo harness runs `app/backend/tests/demo/headless-desktop-skip.demo` with a cleared environment on Linux
- **WHEN** `xk desktop status` and `xk desktop install` execute
- **THEN** both exit with code 1 and print `errDesktopHeadlessLinux` on stderr without contacting GitHub

### Non-Goals

- Modifying `xk desktop update`, `xk desktop uninstall`, or `xk update`'s `runUpdateDesktopLeg` — existing installs on headless Linux remain updatable/uninstallable, and `runUpdateDesktopLeg` already silently skips absent installs.
- Modifying `shll` (`isRkDesktopRefusal`) — handled in Step S1 of the cross-repo plan in the `shll` repository.
- Modifying `hexokit-site` or cutting a release — handled in Steps RH1 and L1.

### Design Decisions

#### Refusal token stability for cross-repo `shll` classification
**Decision**: Reuse a single sentinel error `errDesktopHeadlessLinux` containing `"requires a graphical display on Linux"` for both `xk desktop install` and uninstalled `xk desktop status`, returned before any network call.
**Why**: `shll`'s `delegatedInstallState` probes `rk desktop status` and classifies refusal errors by substring match rather than hardcoding OS/env checks in `shll`, letting headless Linux VMs skip the 100+ MB AppImage download with zero network traffic while keeping `status` informative if the user explicitly installed the app earlier via `--force`.
**Rejected**: Exiting 0 with a custom stdout marker on `status` (breaks `shll`'s existing exit-1 refusal convention and would mislead human callers expecting an error on headless `install`), or gating `status` even when an install already exists on disk (hides version info from users who used `--force`).
*Introduced by*: 261216-qbyg-headless-desktop-skip-and-checksums

## Tasks

### Phase 1: Core Implementation

- [x] T001 Implement `desktopHasDisplayFn`, `defaultDesktopHasDisplay`, `errDesktopHeadlessLinux`, headless Linux gates in `runDesktopInstall` and `runDesktopStatus`, and updated help/flag text in `app/backend/cmd/xk/desktop.go` <!-- R1, R2, R3 -->
- [x] T002 Update `withLinuxDesktopStub` and `TestDesktopRegisteredWithChildrenAndFlags`, and add headless/display unit tests in `app/backend/cmd/xk/desktop_test.go`; verify with `just lint` and `just test-backend` <!-- R1, R2, R3 -->

### Phase 2: Release CI & CLI Demo

- [x] T003 [P] Generate `dist/checksums.txt` and upload it alongside `dist/*.tar.gz` in `.github/workflows/release.yml` <!-- R4 -->
- [x] T004 [P] Add `app/backend/tests/demo/headless-desktop-skip.demo` and verify with `just test-demo` and `just build` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `desktopHasDisplayFn` / `defaultDesktopHasDisplay` exists in `app/backend/cmd/xk/desktop.go`, always returns `true` for non-`linux`, and checks `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` on `linux`
- [x] A-002 R2: `xk desktop install` on headless Linux without `--force` exits 1 with `errDesktopHeadlessLinux` and makes zero HTTP requests; `--force` bypasses the check and installs normally
- [x] A-003 R3: `xk desktop status` on headless Linux when not installed exits 1 with `errDesktopHeadlessLinux` and makes zero HTTP requests; when an install exists on disk it reports `Installed:` and `Latest:` with exit 0
- [x] A-004 R4: `.github/workflows/release.yml` generates `dist/checksums.txt` via `(cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)` after `Cross-compile` and attaches `dist/checksums.txt` in `softprops/action-gh-release`
- [x] A-005 R5: `app/backend/tests/demo/headless-desktop-skip.demo` exists and passes `just test-demo`

### Behavioral Correctness

- [x] A-006 R2: `desktopInstallCmd`'s `--force` flag usage and `Long` help text document overriding both version state and the headless Linux check (without altering running-app handling), while `desktopUpdateCmd.Long` remains scoped to version state only
- [x] A-007 R3: `desktopStatusCmd.Long` documents the headless Linux refusal when no desktop app is installed

### Scenario Coverage

- [x] A-008 R1: Unit tests in `app/backend/cmd/xk/desktop_test.go` exercise `defaultDesktopHasDisplay` across `DISPLAY`, `WAYLAND_DISPLAY`, `XDG_CURRENT_DESKTOP`, all-unset Linux, and unset macOS
- [x] A-009 R2: Unit tests cover headless Linux `install` refusal (zero API/asset hits), `install --force` override, graphical Linux `install`, and macOS unchanged
- [x] A-010 R3: Unit tests cover headless Linux `status` refusal when absent (zero HTTP hits) and normal status reporting when an existing install is present on disk

### Edge Cases & Error Handling

- [x] A-011 R2: On headless Linux, `xk desktop install --path ""` and `xk desktop status --path ""` exit 2 (usage error) before the operational headless refusal
- [x] A-012 R1: `withLinuxDesktopStub` stubs `desktopHasDisplayFn` so existing Linux lifecycle tests pass deterministically on headless CI runners without display env vars

### Code Quality

- [x] A-013 Pattern consistency: New seam, sentinel error, and comments follow surrounding `app/backend/cmd/xk/desktop.go` idioms and carry no comment narration or change-ID citations
- [x] A-014 No unnecessary duplication: Both `runDesktopInstall` and `runDesktopStatus` share the single `desktopHasDisplayFn` seam and `errDesktopHeadlessLinux` sentinel
- [x] A-015 Verification gates: `just lint`, `just test-backend`, `just test-demo`, and `just build` all pass cleanly

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Exact sentinel error string `"xk desktop requires a graphical display on Linux (no DISPLAY or WAYLAND_DISPLAY set; pass --force to install anyway)"` | Specified verbatim in H2 plan brief; substring `"requires a graphical display on Linux"` is matched by `shll` S1 | S:95 R:90 A:95 D:95 |
| 2 | Certain | Display probe checks `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` on `linux`, always `true` on `darwin`/non-`linux` | Specified in H2 plan brief; mirrors existing `desktopGOOS` seam | S:95 R:90 A:95 D:95 |
| 3 | Certain | `dist/checksums.txt` generated via `(cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)` and attached alongside `dist/*.tar.gz` | Specified in H2 plan brief; relative paths match GitHub Release asset filenames | S:95 R:95 A:95 D:95 |
| 4 | Certain | `--path ""` usage-error validation precedes headless refusal in both `runDesktopInstall` and `runDesktopStatus` | Matches `runDesktopUninstall` exit-2-before-operational-refusal pattern | S:70 R:90 A:90 D:85 |
| 5 | Confident | Update `desktopInstallCmd`'s `--force` usage/help and `TestDesktopRegisteredWithChildrenAndFlags` while leaving `desktopUpdateCmd` scoped to version state only | `desktopInstallCmd` already has `--force` and `desktop_test.go` asserts its `Long` copy | S:60 R:85 A:80 D:75 |
| 6 | Confident | Keep `xk desktop update`, `xk desktop uninstall`, and `xk update`'s `runUpdateDesktopLeg` without a headless Linux gate | Plan H2 scopes refusal to `install` and uninstalled `status`; existing headless installs remain manageable | S:60 R:80 A:80 D:75 |

6 assumptions (4 certain, 2 confident, 0 tentative).
