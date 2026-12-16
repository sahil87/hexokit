# Intake: Headless Linux `rk-desktop` Skip and Release `checksums.txt`

**Change**: 261216-qbyg-headless-desktop-skip-and-checksums
**Created**: 2026-12-16

## Origin

> Execute step H2 (Skip rk-desktop on headless Linux with --force override + upload checksums.txt in .github/workflows/release.yml) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H2 Brief.

Initiated as a one-shot step execution from the operator-ready multi-repo plan `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (Wave 1, Step **H2**, disjoint from Wave 1 siblings H1 and T1). All architectural decisions for H2 are already locked in the plan's **Decisions Already Taken** and **Step Specifications → H2** sections and MUST NOT be reopened.

## Why

Two independent friction points block fast, direct, Brew-free host installation and linking across headless Linux hosts:

1. **Headless Linux hosts wastefully download a 100+ MB Electron AppImage.**
   When `shll install` or `xk desktop install` runs on a headless Linux VM or remote server (no graphical display environment), `xk desktop status` currently reports `Installed: not installed` (exit 0) and `xk desktop install` downloads and extracts the ~127 MB Electron AppImage anyway. Returning a documented, stable refusal error on headless Linux when no graphical display is present lets both `xk desktop install` (unless `--force` is passed) and `shll`'s `delegatedInstallState` probe skip `rk-desktop` cleanly with zero network traffic, while still reporting status normally if a desktop install already exists on disk.
2. **GitHub Releases lack a `checksums.txt` manifest for `hexokit` tarballs.**
   Downstream direct installers — both `https://hexokit.com/link` (Step L1) and `shll`'s Option 2 direct binary installer/updater (Step S1) — verify SHA256 digests of `hexokit-{os}-{arch}.tar.gz` before executing or swapping binaries. Publishing `dist/checksums.txt` alongside `dist/*.tar.gz` in `.github/workflows/release.yml` provides the fail-closed verification surface required before the `RH1` release gate.

## What Changes

### 1. Headless Linux Detection & Refusal in `app/backend/cmd/xk/desktop.go`

- **Testable display-detection seam**: Add a package-level seam var following the existing `desktopGOOS` / `newDesktopInstallerFn` idiom:
  ```go
  // desktopHasDisplayFn reports whether the host has a graphical display
  // environment. Package-level seam (mirrors desktopGOOS) so tests can
  // exercise headless and graphical Linux deterministically on any host.
  var desktopHasDisplayFn = defaultDesktopHasDisplay

  func defaultDesktopHasDisplay() bool {
      if desktopGOOS != "linux" {
          return true
      }
      return os.Getenv("DISPLAY") != "" ||
          os.Getenv("WAYLAND_DISPLAY") != "" ||
          os.Getenv("XDG_CURRENT_DESKTOP") != ""
  }
  ```
  - On `darwin` (and any non-`linux` platform): always returns `true`.
  - On `linux`: returns `true` when any of `DISPLAY`, `WAYLAND_DISPLAY`, or `XDG_CURRENT_DESKTOP` is non-empty; otherwise `false`.

- **Stable refusal sentinel**: Define a documented package-level sentinel error whose substring `"requires a graphical display on Linux"` is a cross-repo contract matched by `shll`'s `isRkDesktopRefusal` probe (Step S1):
  ```go
  var errDesktopHeadlessLinux = fmt.Errorf("xk desktop requires a graphical display on Linux (no DISPLAY or WAYLAND_DISPLAY set; pass --force to install anyway)")
  ```
  Operational failure — exit code 1.

- **`xk desktop install` (`runDesktopInstall`)**:
  - Keep existing `--force` bool flag (`desktopInstallCmd.Flags().Bool("force", ...)`).
  - Validate flags via `desktopInstaller(cmd, sink)` first (so `--path ""` stays exit 2 usage error on every platform, matching `runDesktopUninstall`).
  - Before calling `ins.ResolveRelease(ctx, tag)` (ensuring **zero** network requests), gate headless Linux:
    ```go
    if !force && desktopGOOS == "linux" && !desktopHasDisplayFn() {
        return errDesktopHeadlessLinux
    }
    ```
  - When `--force` is passed on headless Linux, skip the refusal and proceed with release resolution and installation normally.
  - Update `desktopInstallCmd`'s `--force` flag usage string and `desktopInstallCmd.Long` to reflect that `--force` overrides both version state (reinstall even when already installed) and the headless Linux display check, while still not changing how a running app is handled (quit, swap, relaunch). Keep `desktopUpdateCmd`'s `--force` help scoped to version state only.

- **`xk desktop status` (`runDesktopStatus`)**:
  - Validate flags via `desktopInstaller(cmd, sink)` first (preserving exit 2 for `--path ""`).
  - Probe local disk state via `installed, err := ins.InstalledVersion(ctx)` (no network).
  - When `installed == "" && desktopGOOS == "linux" && !desktopHasDisplayFn()`, return `errDesktopHeadlessLinux` (exit 1) **before** calling `ins.ResolveRelease(ctx, "")` (zero network requests). This lets `shll`'s `delegatedInstallState` probe classify headless Linux as `installRefused` and skip cleanly with a note.
  - When `installed != ""` (an existing desktop install is already present on disk), proceed normally to `ins.ResolveRelease(ctx, "")` and print the full status report (`Installed: v...`, `Latest: v...`, update state) with exit 0.
  - Update `desktopStatusCmd.Long` (and `desktopCmd.Long` if helpful) to document the headless Linux behavior cleanly for `xk help-dump`.

- **Unchanged commands**:
  - `xk desktop update`: unchanged (errors with `HexoKit is not installed ...` when absent; updates an existing install normally).
  - `xk desktop uninstall`: unchanged (uninstalling an existing install on headless Linux continues to work).
  - `xk update` (`runUpdateDesktopLeg` in `app/backend/cmd/xk/upgrade.go`): unchanged (silently skips when `installed == ""`, updates when installed).

### 2. Unit Tests in `app/backend/cmd/xk/desktop_test.go`

- Update `withLinuxDesktopStub` to pin `desktopHasDisplayFn = func() bool { return true }` (with `t.Cleanup` restoring the original) so existing Linux lifecycle tests remain deterministic on headless CI runners (`ubuntu-latest` has no display env vars set).
- Update `TestDesktopRegisteredWithChildrenAndFlags` so `desktopUpdateCmd.Long` continues asserting `version state ONLY` while `desktopInstallCmd.Long` asserts its updated `--force` scope (version state + headless Linux override, not running-app handling).
- Add unit tests covering:
  - Headless Linux `xk desktop install` without `--force`: returns `errDesktopHeadlessLinux`, exit code 1, zero API or asset HTTP requests.
  - Headless Linux `xk desktop install --force`: downloads and installs normally (exit 0).
  - `defaultDesktopHasDisplay()` on Linux with each of `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` set individually (clearing the others via `t.Setenv`) returns `true`; with all three empty returns `false`.
  - Linux with display present (`DISPLAY=":0"`, `WAYLAND_DISPLAY="wayland-0"`, `XDG_CURRENT_DESKTOP="GNOME"`): `xk desktop install` and `xk desktop status` proceed without `--force`.
  - Headless Linux `xk desktop status` when **not installed**: returns `errDesktopHeadlessLinux`, exit code 1, zero HTTP requests.
  - Headless Linux `xk desktop status` when **already installed** on disk: reports `Installed: v...` and `Latest: v...` normally (exit 0).
  - Headless Linux `--path ""` on `install` and `status`: still returns exit 2 usage error before the headless refusal.
  - macOS (`desktopGOOS = "darwin"`) with all display env vars unset: `defaultDesktopHasDisplay()` returns `true` and `install`/`status` behave unchanged.

### 3. Release `checksums.txt` in `.github/workflows/release.yml`

- Right after the `Cross-compile` loop builds the 4 `dist/hexokit-{os}-{arch}.tar.gz` tarballs, generate `dist/checksums.txt` using relative tarball filenames:
  ```yaml
      - name: Generate checksums
        run: (cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)
  ```
- Add `dist/checksums.txt` to the `Create GitHub Release` (`softprops/action-gh-release`) step's `files:` input alongside `dist/*.tar.gz`:
  ```yaml
      - name: Create GitHub Release
        uses: softprops/action-gh-release@76df9a0d4636bcedaa4271df5a97749b18adabf5 # v3.0.6
        with:
          tag_name: ${{ steps.version.outputs.tag }}
          files: |
            dist/*.tar.gz
            dist/checksums.txt
          generate_release_notes: true
          previous_tag: ${{ steps.release-base.outputs.base_tag }}
  ```

### 4. CLI PR Evidence Demo (`app/backend/tests/demo/`)

- Per Constitution § PR Evidence ("Changes to what an `xk`, `rk`, or `hexokit` command prints or how it exits MUST carry Before/After text transcripts produced by `just demo` with a command list at `app/backend/tests/demo/<name>.demo`"), add `app/backend/tests/demo/headless-desktop-skip.demo` exercising `xk desktop install`, `xk desktop status`, and `xk desktop install --help` in the demo harness's cleared environment (where `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` are unset).

## Affected Memory

- `hexokit/build-and-release`: (modify) Document `dist/checksums.txt` generation (`sha256sum hexokit-*.tar.gz`) and upload alongside `dist/*.tar.gz` in `.github/workflows/release.yml`.
- `hexokit/desktop-shell`: (modify) Document headless Linux detection (`DISPLAY`/`WAYLAND_DISPLAY`/`XDG_CURRENT_DESKTOP`), the `errDesktopHeadlessLinux` refusal on `xk desktop install` (`--force` override) and `xk desktop status` (when not installed).
- `hexokit/architecture/cli`: (modify) Update the `desktop` row with `desktopHasDisplayFn`, `errDesktopHeadlessLinux`, `install --force` headless override, and `status` headless refusal when not installed.

## Impact

- `app/backend/cmd/xk/desktop.go` — display seam, `errDesktopHeadlessLinux`, headless gates in `runDesktopInstall` and `runDesktopStatus`, updated `Long`/flag help text.
- `app/backend/cmd/xk/desktop_test.go` — `withLinuxDesktopStub` seam update, help-text assertion update, new headless/display unit tests.
- `.github/workflows/release.yml` — `dist/checksums.txt` generation and release upload.
- `app/backend/tests/demo/headless-desktop-skip.demo` — CLI demo spec for Before/After PR evidence.
- Verification gates: `just lint`, `just test-backend`, `just test-demo`, `just build`, `just demo headless-desktop-skip --before`.
- Zero overlap with Wave 1 sibling changes H1 (`hosts`/Settings/desktop-IPC) and T1 (`shll`).

## Open Questions

None — all design decisions, error wording, env vars, flag semantics, and release workflow details are explicitly specified in the H2 brief of `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Refusal sentinel `errDesktopHeadlessLinux` uses exact wording `"xk desktop requires a graphical display on Linux (no DISPLAY or WAYLAND_DISPLAY set; pass --force to install anyway)"` | Explicitly specified in the H2 plan brief; substring `"requires a graphical display on Linux"` is the cross-repo refusal token consumed by `shll` S1 | S:95 R:90 A:95 D:95 |
| 2 | Certain | Headless detection checks `DISPLAY`, `WAYLAND_DISPLAY`, and `XDG_CURRENT_DESKTOP` on `linux` via `desktopHasDisplayFn` seam, and always returns `true` on `darwin` / non-linux | Explicitly specified in the H2 plan brief; mirrors the existing `desktopGOOS` testability seam in `desktop.go` | S:95 R:90 A:95 D:95 |
| 3 | Certain | `.github/workflows/release.yml` generates `dist/checksums.txt` via `(cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)` and uploads it alongside `dist/*.tar.gz` | Explicitly specified in the H2 plan brief; uses relative filenames inside `dist/` so `sha256sum -c` / `awk` lookups match asset basenames | S:95 R:95 A:95 D:95 |
| 4 | Certain | `--path ""` usage-error validation (`desktopInstaller`) runs before the headless Linux refusal in both `runDesktopInstall` and `runDesktopStatus` | Matches existing `runDesktopUninstall` convention (usage errors exit 2 precede operational refusals exit 1) | S:70 R:90 A:90 D:85 |
| 5 | Confident | Update `desktopInstallCmd`'s `--force` flag usage, `Long` text, and `TestDesktopRegisteredWithChildrenAndFlags` to document overriding both version state and headless Linux check, keeping `desktopUpdateCmd` scoped to version state only | `desktopInstallCmd` already defines `--force` and `desktop_test.go` asserts its `Long` copy; updating `install` keeps help-dump accurate without changing `update` | S:60 R:85 A:80 D:75 |
| 6 | Confident | Leave `xk desktop update`, `xk desktop uninstall`, and `xk update`'s `runUpdateDesktopLeg` without a headless Linux gate | Plan H2 scopes the gate to `install` and uninstalled `status`; existing installs on headless Linux remain updatable/uninstallable and `runUpdateDesktopLeg` already silently skips absent installs | S:60 R:80 A:80 D:75 |

6 assumptions (4 certain, 2 confident, 0 tentative, 0 unresolved).
