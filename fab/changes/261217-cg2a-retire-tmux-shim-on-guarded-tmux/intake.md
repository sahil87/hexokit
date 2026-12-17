# Intake: Retire tmux Guard PATH Shim on Guarded sahil87/tmux & Bump Pin to 3.8a-hk5

**Change**: 261217-cg2a-retire-tmux-shim-on-guarded-tmux
**Created**: 2026-12-17

## Origin

> Execute step H3 (Retire ~/.local/share/rk/shims/tmux on guarded sahil87/tmux >= 3.8a-hk4, update xk agent setup / xk shell-init / xk doctor, and bump configs/tmux/pinned-version.env to 3.8a-hk5) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H3 Brief. Note: T1 shipped as v3.8a-hk5 (instead of v3.8a-hk4), so use these exact pin values for configs/tmux/pinned-version.env: TMUX_VERSION=3.8a-hk5, SHA256_DARWIN_AMD64=fbb83baadd0f9c506c98a840bc570388dfa875f6fbfeaca5d200bcc381245cce, SHA256_DARWIN_ARM64=5ec7ca39fadf3913f37c20a7e3ffc846365569e25a87dd52458fbb0351176163, SHA256_LINUX_AMD64=d73acb8d69f87c6cf33841089e4b3e32bd2117e28f223e5fb49af41cba49a5c2, SHA256_LINUX_ARM64=be214430453876cb2da146f1cb21901782856ced915dc10067d3439df1ebd50c. Run through /fab-fff.

One-shot operator execution of Wave 2 step **H3** from `fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md`. All design decisions are locked in the plan's *Decisions Already Taken* table and the H3 Brief; T1 (`sahil87/tmux` native bare-`kill-server` guard) has shipped as `v3.8a-hk5` with the exact release checksums provided above.

## Why

Today `which tmux` resolves to `~/.local/share/rk/shims/tmux`, a ~140-line `#!/bin/sh` wrapper that probes and execs `xk mux guard` (a Go binary) before `syscall.Exec`'ing the real `tmux` solely to refuse bare `tmux kill-server` (without `-L`/`-S`). Because both `~/.local/share/rk/shims/tmux` and `~/.local/share/shll/bin/tmux` provide `tmux`:

1. Every interactive shell startup runs fragile `_rk_shims` move-to-front `PATH` surgery via `xk shell-init` to keep the shim ahead of Homebrew / `shll/bin`.
2. Every `tmux` invocation pays double-exec overhead, argv-grammar maintenance, and exposure to dangling-symlink stalls during package upgrades.
3. Users debugging `which tmux` see `~/.local/share/rk/shims/tmux` instead of `~/.local/share/shll/bin/tmux`.

Now that `sahil87/tmux` ships the bare-`kill-server` guard natively (`>= 3.8a-hk4`, released as `v3.8a-hk5`), hosts running a guarded `sahil87/tmux` no longer need `~/.local/share/rk/shims/tmux` or the `xk shell-init` `PATH` re-assert loop. Retiring the `tmux` shim when the resolved `tmux` has the built-in guard — while keeping `~/.local/share/rk/shims/{rk-browser,xdg-open}`, the shared PATH block, `xk mux guard`, hidden `xk tmux-guard`, and the stock-`tmux` shim install path intact — eliminates the `PATH` collision and double-exec overhead without breaking stock-`tmux` hosts or pre-existing shims.

## What Changes

### 1. Built-in guard capability detection (`app/backend/internal/tmux/version.go`)

- Add `BuiltinKillServerGuardFork = 4` (minimum `-hk<N>` fork stamp on `tmux >= 3.8` that carries the native bare-`kill-server` guard).
- Add `(v Version) HasBuiltinKillServerGuard() bool`: returns `true` when `v.Fork > 0` and either `v.Major > FloorMajor` or (`v.Major == FloorMajor && v.Minor >= FloorMinor && v.Fork >= BuiltinKillServerGuardFork`). Stock `tmux` (`Fork == 0`, e.g. `3.8a`, `3.9`, `4.0`) and older fork builds (`3.8a-hk1`..`3.8a-hk3`) return `false`; `3.8a-hk4`, `3.8a-hk5`, `3.9-hk4`, `4.0-hk1` return `true`.
- Add package-level helper `HasBuiltinKillServerGuard(ver string) bool` accepting either `tmux -V` output (`"tmux 3.8a-hk5"`) or a bare version token (`"3.8a-hk5"`), returning `false` for empty or unparseable strings.
- Add `VersionOfBinary(ctx context.Context, bin string) (Version, bool)` running `exec.CommandContext(ctx, bin, "-V")` with explicit argv slice and parsing via `ParseVersion` (returns `(Version{}, false)` on any exec or parse failure). This lets `xk agent setup` and `xk doctor` probe a specific resolved `tmux` binary directly without routing through any shim on `PATH`.

### 2. Retire redundant `tmux` shim in `xk agent setup` (`app/backend/cmd/xk/browser_shim.go`, `app/backend/cmd/xk/agent_setup.go`)

- Introduce an injectable seam `probeRealTmuxVersionFn` (defaulting to resolving the real `tmux` via `findRealTmux(os.Getenv("PATH"), rkShimsDir(home))` and probing it via `tmux.VersionOfBinary` with `tmux.TmuxTimeout`) so unit tests deterministically exercise both guarded (`>= 3.8a-hk4`) and stock/legacy (`< 3.8a-hk4` or unknown) `tmux` binaries.
- In `applyManagedShims` (install path, `uninstall == false`):
  - When the resolved real `tmux` binary satisfies `v.HasBuiltinKillServerGuard()`:
    - **Do not install `~/.local/share/rk/shims/tmux`.**
    - Inspect `~/.local/share/rk/shims/tmux` via `readShimEntry`:
      - If absent (`info == nil`): report `tmux guard: built into tmux <ver> — redundant shim already absent.\n` via `sink.Notef`.
      - If present as a regular file and owned by HexoKit (`hasShimOwnership(current, tmuxShimMarker) || tmux.SniffsAsShim(path)` — checked only on regular files so user symlinks are never touched):
        - Follow the standard consent flow (`cons.authorizeWrite`):
          - `--dry-run`: print `tmux guard: built into tmux <ver> — dry run — would remove redundant shim at <path>.` and leave the file untouched.
          - Interactive / `--yes`: prompt `Remove redundant tmux shim at <path>? [y/N] ` (auto-approved under `--yes`). On approval, remove the file (`os.Remove(path)`) and print `tmux guard: built into tmux <ver> — removed redundant shim at <path>.\n`. On decline, leave it and print `tmux guard: built into tmux <ver> — redundant shim left in place at <path>.\n`.
      - If present and not owned by HexoKit (foreign regular file or symlink) or unreadable: leave it untouched and print an informational note.
    - Continue installing `~/.local/share/rk/shims/rk-browser` (and `xdg-open` on Linux) and upserting the shared `# >>> rk tmux guard >>>` PATH block untouched — retiring the `tmux` shim never causes `inPlace` to fail for the browser shims or skips the PATH block.
  - When the resolved real `tmux` does NOT satisfy `HasBuiltinKillServerGuard` (stock `tmux`, `< 3.8a-hk4`, or probe error/unknown):
    - Keep the existing `tmux` shim installation flow unchanged.
- In `applyManagedShims` (`uninstall == true`): unchanged — still removes any owned `tmux`, `rk-browser`, and `xdg-open` shims and strips the PATH block.
- Keep `xk mux guard` and the permanent hidden root alias `xk tmux-guard` (`newTmuxGuardAliasCmd`, `Hidden: true`, no `Deprecated`) completely intact so pre-existing shims on disk and stock-`tmux` hosts never break.

### 3. Omit `shimPathReassert` in `xk shell-init` when `tmux` shim is absent (`app/backend/cmd/xk/shell_init.go`)

- Introduce an injectable seam `tmuxShimPresentFn` (defaulting to checking `os.UserHomeDir()` + `os.Lstat(tmuxShimPath(home)) == nil`).
- Update `emitsShimPathReassert(shell string) bool` to return `(shell == "zsh" || shell == "bash") && tmuxShimPresentFn()`.
  - When `~/.local/share/rk/shims/tmux` is absent, `xk shell-init zsh` and `xk shell-init bash` omit both the `shimPathReassert` block (`_rk_shims` move-to-front loop) and the banner paragraph describing it (`rk-browser` and `xdg-open` never collide with `shll/bin` or Homebrew).
  - When `~/.local/share/rk/shims/tmux` is present on disk, `xk shell-init zsh` and `xk shell-init bash` continue emitting `shimPathReassert`.
- Tighten the eval-time guard inside `shimPathReassert` from `[ -d "$HOME/.local/share/rk/shims" ]` to `[ -e "$HOME/.local/share/rk/shims/tmux" ]` so even a cached `shell-init` snippet becomes a no-op once `~/.local/share/rk/shims/tmux` is removed.

### 4. Update `xk doctor` tmux guard check (`app/backend/cmd/xk/doctor.go`)

- Rename the check from `"tmux-guard shim"` to `"tmux guard"` (with `failLabel: "tmux guard"`).
- Introduce an injectable version-probe seam `doctorTmuxBinaryVersionFn` (defaulting to `tmux.VersionOfBinary` with `tmux.TmuxTimeout`) so `tmuxGuardShimCheck` remains pure over injected inputs in unit tests.
- Add built-in guard reporting:
  - When `~/.local/share/rk/shims/tmux` is absent: look up `resolved, err := lookPath("tmux")`. If `err == nil` and `doctorTmuxBinaryVersionFn(resolved)` satisfies `v.HasBuiltinKillServerGuard()`, report:
    - `OK: true`, `Note: fmt.Sprintf("built-in (%s); PATH resolves directly to %s", v.Raw, resolved)` → renders as `[ OK ] tmux guard — built-in (<ver>); PATH resolves directly to <path>`.
  - When `~/.local/share/rk/shims/tmux` exists as an rk-owned regular file (`hasShimOwnership(content, tmuxShimMarker) || strings.Contains(content, "tmux-guard")`): resolve the real tmux behind it via `realBin, err := findRealTmux(pathEnv, rkShimsDir(home))`. If `err == nil` and `doctorTmuxBinaryVersionFn(realBin)` satisfies `v.HasBuiltinKillServerGuard()`, report:
    - `OK: true`, `Note: fmt.Sprintf("built-in (%s); redundant shim still at %s (run 'xk agent setup' to remove)", v.Raw, shimPath)` → renders as `[ OK ] tmux guard — built-in (<ver>); redundant shim still at <shimPath> (run 'xk agent setup' to remove)`.
  - In all other states (unreadable file at `shimPath`, stock `tmux` / `< 3.8a-hk4` / unknown version, foreign file at `shimPath`): preserve the existing check logic and verdicts unchanged.

### 5. Bump pinned test tmux to `3.8a-hk5` (`configs/tmux/pinned-version.env`)

Update `configs/tmux/pinned-version.env` to the exact `v3.8a-hk5` release values:

```env
TMUX_VERSION=3.8a-hk5
SHA256_DARWIN_AMD64=fbb83baadd0f9c506c98a840bc570388dfa875f6fbfeaca5d200bcc381245cce
SHA256_DARWIN_ARM64=5ec7ca39fadf3913f37c20a7e3ffc846365569e25a87dd52458fbb0351176163
SHA256_LINUX_AMD64=d73acb8d69f87c6cf33841089e4b3e32bd2117e28f223e5fb49af41cba49a5c2
SHA256_LINUX_ARM64=be214430453876cb2da146f1cb21901782856ced915dc10067d3439df1ebd50c
```

### 6. Tests & CLI Demo Evidence

- Unit tests:
  - `app/backend/internal/tmux/version_test.go`: table tests for `HasBuiltinKillServerGuard` and `Version.HasBuiltinKillServerGuard` (`3.8a`, `3.8a-hk3`, `3.8a-hk4`, `3.8a-hk5`, `3.9-hk4`, `4.0`, `4.0-hk1`, `tmux 3.8a-hk5`, invalid/empty) plus `VersionOfBinary`.
  - `app/backend/cmd/xk/agent_setup_test.go` & `browser_shim_test.go`: test `applyManagedShims` / `applyTmuxShim` when real `tmux` is `>= 3.8a-hk4` (skips install when absent, removes rk-owned shim with `--yes` / interactive consent, preserves foreign/symlink file, `--dry-run` preview, keeps `rk-browser` + `xdg-open` + PATH block intact) vs stock `tmux` (installs `tmux` shim as before).
  - `app/backend/cmd/xk/shell_init_test.go`: test `xk shell-init zsh|bash` omits `shimPathReassert` when `~/.local/share/rk/shims/tmux` is absent, emits it when present, and eval-time guard gates on `$HOME/.local/share/rk/shims/tmux`.
  - `app/backend/cmd/xk/doctor_test.go`: test `tmux guard` built-in state (absent shim → `built-in (<ver>); PATH resolves directly to <path>`; redundant rk-owned shim → `built-in (<ver>); redundant shim still at ... (run 'xk agent setup' to remove)`) alongside existing stock-tmux shim tests.
- CLI demo evidence (Constitution § PR Evidence):
  - Add `app/backend/tests/demo/retire-tmux-shim.demo` exercising `xk doctor`, `xk shell-init zsh`, and `xk agent setup --yes` (with and without a pre-existing redundant `tmux` shim) against the pinned `3.8a-hk5` tmux, and collect Before/After transcripts via `just demo retire-tmux-shim --before`.
- Verify via `just setup`, `just lint`, `just test-backend-race`, `just test-demo`.

## Affected Memory

- `hexokit/tmux-guard-shim`: (modify) Document built-in bare-`kill-server` guard detection (`HasBuiltinKillServerGuard`, `>= 3.8a-hk4`), `xk agent setup` retirement/removal of `~/.local/share/rk/shims/tmux` while preserving `rk-browser`/`xdg-open` and stock-`tmux` fallback, conditional `xk shell-init` `shimPathReassert` emission, and the updated `xk doctor` `tmux guard` built-in diagnostic rows.
- `hexokit/build-and-release`: (modify) Update pinned `sahil87/tmux` test manifest reference if version-specific details are noted.

## Impact

- `app/backend/internal/tmux/version.go` & `version_test.go`
- `app/backend/cmd/xk/browser_shim.go` & `browser_shim_test.go`
- `app/backend/cmd/xk/agent_setup.go` & `agent_setup_test.go`
- `app/backend/cmd/xk/shell_init.go` & `shell_init_test.go`
- `app/backend/cmd/xk/doctor.go` & `doctor_test.go`
- `configs/tmux/pinned-version.env`
- `app/backend/tests/demo/retire-tmux-shim.demo` (new) and any existing `.demo` files checked by `just test-demo`
- `docs/memory/hexokit/tmux-guard-shim.md` (and `docs/memory/hexokit/build-and-release.md` if applicable)

## Open Questions

None — all design decisions and exact pin values are locked in `fab/plans/sahil/26-12-17-seamless-v4-upgrade-experience.md` and the operator prompt.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Guard capability threshold is `sahil87/tmux >= 3.8a-hk4` (`Fork >= 4` on `>= 3.8`, or `Major > 3 && Fork > 0`), while `configs/tmux/pinned-version.env` pins to `3.8a-hk5` with the four exact SHA256 digests supplied by the user | Explicitly specified in the plan's H3 Brief and the user's prompt override noting T1 shipped as `v3.8a-hk5` | S:98 R:95 A:98 D:98 |
| 2 | Certain | Keep `~/.local/share/rk/shims/{rk-browser,xdg-open}`, the shared `# >>> rk tmux guard >>>` PATH block, `xk mux guard`, hidden `xk tmux-guard`, and stock-`tmux` shim installation unchanged | Explicitly specified in the plan's Decisions table and H3 Brief; browser shims and pre-existing shims depend on them | S:95 R:90 A:95 D:95 |
| 3 | Confident | Rename the doctor check `Name` (and `failLabel`) from `"tmux-guard shim"` to `"tmux guard"` and format the redundant-shim path with `shimPath` (matching every other row in `tmuxGuardShimCheck`) | Plan H3 Brief specifies `[ OK ] tmux guard — built-in (<ver>); ...`; repo grep confirms no external consumer depends on `"tmux-guard shim"` and all existing `tmuxGuardShimCheck` hints interpolate `shimPath` | S:80 R:90 A:85 D:80 |
| 4 | Confident | `xk shell-init` omits `shimPathReassert` at generation time when `~/.local/share/rk/shims/tmux` is absent AND tightens `shimPathReassert`'s eval-time guard from `[ -d "$HOME/.local/share/rk/shims" ]` to `[ -e "$HOME/.local/share/rk/shims/tmux" ]` | Satisfies the H3 Brief ("omit `shimPathReassert` whenever `~/.local/share/rk/shims/tmux` is absent") while ensuring cached shell-init outputs also stop doing `_rk_shims` surgery once `xk agent setup` removes the `tmux` shim | S:82 R:90 A:85 D:80 |
| 5 | Confident | Check ownership on regular files only (`info.Mode().IsRegular()` + `hasShimOwnership` / `tmux.SniffsAsShim`) before removing an existing `~/.local/share/rk/shims/tmux`, preserving symlinks and foreign user files | Mirrors the established `readShimEntry` / `removeManagedShim` ownership contract in `docs/memory/hexokit/tmux-guard-shim.md` | S:85 R:90 A:90 D:88 |
| 6 | Certain | Add a CLI demo at `app/backend/tests/demo/retire-tmux-shim.demo` and run `just demo retire-tmux-shim --before` for PR Evidence | Constitution § PR Evidence mandates Before/After CLI transcripts via `just demo` for changes to what `xk` commands print | S:90 R:95 A:95 D:95 |

6 assumptions (3 certain, 3 confident, 0 tentative, 0 unresolved).
