# Plan: Retire tmux Guard PATH Shim on Guarded sahil87/tmux & Bump Pin to 3.8a-hk5

**Change**: 261217-cg2a-retire-tmux-shim-on-guarded-tmux
**Intake**: `intake.md`

## Requirements

### HexoKit: Built-in Guard Capability Detection

#### R1: Detect built-in bare-`kill-server` guard on `sahil87/tmux >= 3.8a-hk4`
`internal/tmux` SHALL expose `BuiltinKillServerGuardFork = 4`, `(v Version) HasBuiltinKillServerGuard() bool`, package-level `HasBuiltinKillServerGuard(ver string) bool` (accepting either `tmux -V` output or a bare version token), and `VersionOfBinary(ctx context.Context, bin string) (Version, bool)` using `exec.CommandContext` with explicit argv `["-V"]`. A parsed version satisfies `HasBuiltinKillServerGuard` if and only if `v.Fork > 0` and either `v.Major > FloorMajor` or (`v.Major == FloorMajor && v.Minor >= FloorMinor && v.Fork >= BuiltinKillServerGuardFork`).

- **GIVEN** version strings `"3.8a-hk4"`, `"3.8a-hk5"`, `"tmux 3.8a-hk5"`, `"3.9-hk4"`, and `"4.0-hk1"`
- **WHEN** `HasBuiltinKillServerGuard` is called
- **THEN** it returns `true` for every one
- **GIVEN** stock or pre-guard strings `"3.8a"`, `"3.8a-hk3"`, `"3.9"`, `"4.0"`, `"next-3.9"`, and `""`
- **WHEN** `HasBuiltinKillServerGuard` is called
- **THEN** it returns `false` for every one

### HexoKit: `xk agent setup` Shim Retirement

#### R2: Skip installing and cleanly remove redundant `~/.local/share/rk/shims/tmux` when real `tmux` has built-in guard
During `xk agent setup` (non-`--uninstall`), when the resolved real `tmux` binary (`findRealTmux`, probed via `VersionOfBinary` behind an injectable test seam) satisfies `HasBuiltinKillServerGuard`:
- Setup SHALL NOT install `~/.local/share/rk/shims/tmux`.
- If `~/.local/share/rk/shims/tmux` is absent, setup SHALL report `tmux guard: built into tmux <ver> — redundant shim already absent.`
- If `~/.local/share/rk/shims/tmux` is an existing HexoKit-owned regular file (`hasShimOwnership(current, tmuxShimMarker)` or `tmux.SniffsAsShim(path)` on a regular file — never following symlinks), setup SHALL offer to remove it through the standard consent flow (`--yes` auto-approves, interactive prompts `Remove redundant tmux shim at <path>? [y/N] `, `--dry-run` previews without deleting), printing `tmux guard: built into tmux <ver> — removed redundant shim at <path>.` on removal.
- Non-HexoKit regular files and symlinks at `~/.local/share/rk/shims/tmux` SHALL be left untouched with an informational note.
- Setup SHALL continue installing `~/.local/share/rk/shims/rk-browser` (and `xdg-open` on Linux) and upserting the `# >>> rk tmux guard >>>` PATH block; retiring or skipping the `tmux` shim SHALL NOT block `inPlace` for the remaining browser shims.
- When the resolved real `tmux` does NOT satisfy `HasBuiltinKillServerGuard` (stock `tmux`, `< 3.8a-hk4`, or probe unknown), setup SHALL keep the existing `tmux` shim install path unchanged.
- `xk mux guard` and the permanent hidden root alias `xk tmux-guard` (`Hidden: true`, no `Deprecated`) SHALL remain intact.

- **GIVEN** a host whose resolved real `tmux` reports `tmux 3.8a-hk5` and no `~/.local/share/rk/shims/tmux` exists
- **WHEN** `xk agent setup --yes` runs
- **THEN** `~/.local/share/rk/shims/tmux` is NOT created, output states the guard is built into `tmux 3.8a-hk5` and the shim is already absent, and `rk-browser` (plus `xdg-open` on Linux) and the PATH block ARE installed
- **GIVEN** a host whose resolved real `tmux` reports `tmux 3.8a-hk5` and an existing HexoKit-owned `~/.local/share/rk/shims/tmux` is present
- **WHEN** `xk agent setup --yes` runs
- **THEN** `~/.local/share/rk/shims/tmux` is removed, output states `removed redundant shim`, and `rk-browser` / `xdg-open` / PATH block remain intact
- **GIVEN** a host whose resolved real `tmux` reports `tmux 3.8a` (stock)
- **WHEN** `xk agent setup --yes` runs
- **THEN** `~/.local/share/rk/shims/tmux` is installed as before

### HexoKit: `xk shell-init` Conditional PATH Re-Assert

#### R3: Omit `shimPathReassert` in `xk shell-init` when `~/.local/share/rk/shims/tmux` is absent
`xk shell-init zsh` and `xk shell-init bash` SHALL omit `shimPathReassert` (the `_rk_shims` move-to-front loop) and its banner paragraph whenever `~/.local/share/rk/shims/tmux` is absent on disk (checked through an injectable test seam). When `~/.local/share/rk/shims/tmux` is present, `xk shell-init zsh|bash` SHALL still emit `shimPathReassert`, and its eval-time guard SHALL check `[ -e "$HOME/.local/share/rk/shims/tmux" ]` instead of `[ -d "$HOME/.local/share/rk/shims" ]` so cached shell-init output also becomes a no-op once the `tmux` shim is removed.

- **GIVEN** `~/.local/share/rk/shims/tmux` does not exist on disk (even if `~/.local/share/rk/shims/rk-browser` exists)
- **WHEN** `xk shell-init zsh` or `xk shell-init bash` runs
- **THEN** stdout contains completion and OSC 133 hooks and does NOT contain `_rk_shims` or the tmux-guard PATH re-assert block
- **GIVEN** `~/.local/share/rk/shims/tmux` exists on disk
- **WHEN** `xk shell-init zsh` or `xk shell-init bash` runs
- **THEN** stdout includes `shimPathReassert` guarded by `[ -e "$HOME/.local/share/rk/shims/tmux" ]`

### HexoKit: `xk doctor` Built-in Guard Diagnostics

#### R4: Report built-in guard status in `xk doctor` under `tmux guard`
The doctor check (renamed from `"tmux-guard shim"` to `"tmux guard"`, with `failLabel: "tmux guard"`) SHALL report:
- When `~/.local/share/rk/shims/tmux` is absent and `lookPath("tmux")` resolves to a binary whose version (probed via an injectable seam) satisfies `HasBuiltinKillServerGuard`: `OK: true`, `Note: "built-in (<ver>); PATH resolves directly to <path>"`.
- When `~/.local/share/rk/shims/tmux` is an existing HexoKit-owned regular file (`hasShimOwnership(content, tmuxShimMarker)` or `strings.Contains(content, "tmux-guard")`) and `findRealTmux(pathEnv, rkShimsDir(home))` resolves to a binary satisfying `HasBuiltinKillServerGuard`: `OK: true`, `Note: "built-in (<ver>); redundant shim still at <shimPath> (run 'xk agent setup' to remove)"`.
- For all other states (unreadable file at `shimPath`, stock `tmux` / `< 3.8a-hk4` / unknown version, foreign file at `shimPath`): existing verdicts and hints SHALL remain unchanged.

- **GIVEN** `~/.local/share/rk/shims/tmux` is absent and `lookPath("tmux")` resolves to `/home/u/.local/share/shll/bin/tmux` reporting `tmux 3.8a-hk5`
- **WHEN** `tmuxGuardShimCheck` runs
- **THEN** it returns `Name: "tmux guard"`, `OK: true`, `Note: "built-in (3.8a-hk5); PATH resolves directly to /home/u/.local/share/shll/bin/tmux"`
- **GIVEN** an rk-owned `~/.local/share/rk/shims/tmux` exists and `findRealTmux` resolves to a `tmux 3.8a-hk5` binary
- **WHEN** `tmuxGuardShimCheck` runs
- **THEN** it returns `Name: "tmux guard"`, `OK: true`, `Note: "built-in (3.8a-hk5); redundant shim still at <shimPath> (run 'xk agent setup' to remove)"`

### Build & Test Infrastructure: Pinned `sahil87/tmux` Version

#### R5: Bump `configs/tmux/pinned-version.env` to `3.8a-hk5`
`configs/tmux/pinned-version.env` SHALL pin `TMUX_VERSION=3.8a-hk5` with the four exact platform SHA256 digests:
- `SHA256_DARWIN_AMD64=fbb83baadd0f9c506c98a840bc570388dfa875f6fbfeaca5d200bcc381245cce`
- `SHA256_DARWIN_ARM64=5ec7ca39fadf3913f37c20a7e3ffc846365569e25a87dd52458fbb0351176163`
- `SHA256_LINUX_AMD64=d73acb8d69f87c6cf33841089e4b3e32bd2117e28f223e5fb49af41cba49a5c2`
- `SHA256_LINUX_ARM64=be214430453876cb2da146f1cb21901782856ced915dc10067d3439df1ebd50c`

- **GIVEN** the updated `configs/tmux/pinned-version.env`
- **WHEN** `just setup` runs `scripts/ensure-pinned-tmux.sh`
- **THEN** `tmux 3.8a-hk5` downloads, verifies its SHA256, caches cleanly, and passes `just test-backend-race` and `just test-demo`

### PR Evidence: CLI Demo Transcript

#### R6: Add CLI demo covering `xk doctor`, `xk shell-init`, and `xk agent setup` shim retirement
A CLI demo command list at `app/backend/tests/demo/retire-tmux-shim.demo` SHALL exercise `xk doctor`, `xk shell-init zsh` (confirming absence of `_rk_shims`), and `xk agent setup --yes` (both fresh and removing a pre-existing redundant `tmux` shim) against the pinned `3.8a-hk5` binary, passing `just test-demo` and producing Before/After transcripts via `just demo retire-tmux-shim --before`.

- **GIVEN** `app/backend/tests/demo/retire-tmux-shim.demo`
- **WHEN** `just test-demo` runs
- **THEN** all CLI demo suites pass without error

### Design Decisions

#### Probe the resolved real binary directly via `VersionOfBinary` rather than ambient `CurrentVersion`
**Decision**: Add `tmux.VersionOfBinary(ctx, bin)` to run `<bin> -V` against the resolved real tmux binary (`findRealTmux` or `lookPath`), behind package-level test seams in `cmd/xk`.
**Why**: When an old or dangling `~/.local/share/rk/shims/tmux` still sits at the front of `PATH`, probing via ambient `PATH` routes through the shim itself (risking a 3s stall or recursive guard call). Probing the resolved binary directly is fast, accurate, and keeps `agent_setup` and `doctor` unit tests pure over injected stubs.
**Rejected**: Calling `tmux.CurrentVersion` directly in `agent_setup` and `doctor` — would couple tests to host `PATH` and route through any stale shim on disk.
*Introduced by*: `261217-cg2a-retire-tmux-shim-on-guarded-tmux`

#### Dual-gate `shimPathReassert`: omit at generation time AND check `shims/tmux` at eval time
**Decision**: `xk shell-init` omits `shimPathReassert` when `~/.local/share/rk/shims/tmux` does not exist on disk, and when emitted, the shell snippet checks `[ -e "$HOME/.local/share/rk/shims/tmux" ]` instead of `[ -d "$HOME/.local/share/rk/shims" ]`.
**Why**: Omitting the block keeps `xk shell-init` output clean on every host without the legacy shim; tightening the eval-time test ensures any previously cached `shell-init` snippet immediately becomes a no-op once `xk agent setup` deletes `~/.local/share/rk/shims/tmux` while `~/.local/share/rk/shims/` still exists for `rk-browser`/`xdg-open`.
**Rejected**: Only omitting at generation time (cached blobs would keep moving `shims` ahead of `shll/bin`), or only changing the eval-time test (fresh `xk shell-init` output would still carry the dead `_rk_shims` loop).
*Introduced by*: `261217-cg2a-retire-tmux-shim-on-guarded-tmux`

## Tasks

### Phase 1: Setup

- [x] T001 Bump `configs/tmux/pinned-version.env` to `TMUX_VERSION=3.8a-hk5` and the four supplied SHA256 digests <!-- R5 -->

### Phase 2: Core Implementation

- [x] T002 Add `BuiltinKillServerGuardFork`, `(Version).HasBuiltinKillServerGuard`, `HasBuiltinKillServerGuard`, and `VersionOfBinary` in `app/backend/internal/tmux/version.go` with unit tests in `app/backend/internal/tmux/version_test.go` <!-- R1 -->
- [x] T003 Update `applyManagedShims` / `applyTmuxShim` in `app/backend/cmd/xk/browser_shim.go` and `app/backend/cmd/xk/agent_setup.go` to skip installing and cleanly remove redundant rk-owned `~/.local/share/rk/shims/tmux` on guarded `tmux >= 3.8a-hk4` (preserving `rk-browser`, `xdg-open`, PATH block, stock-`tmux` fallback, and `xk mux guard` / hidden `xk tmux-guard`), with unit tests in `app/backend/cmd/xk/agent_setup_test.go` and `app/backend/cmd/xk/browser_shim_test.go` <!-- R2 -->
- [x] T004 Update `app/backend/cmd/xk/shell_init.go` (+ `shell_init_test.go`) to omit `shimPathReassert` when `~/.local/share/rk/shims/tmux` is absent and tighten its eval-time check to `[ -e "$HOME/.local/share/rk/shims/tmux" ]`, and update `app/backend/cmd/xk/doctor.go` (+ `doctor_test.go`) to rename the check to `"tmux guard"` and report built-in guard states <!-- R3, R4 -->

### Phase 3: Integration & Verification

- [x] T005 Add `app/backend/tests/demo/retire-tmux-shim.demo` and run `just setup`, `just lint`, `just test-backend-race`, and `just test-demo` to verify all tests and demo transcripts pass <!-- R5, R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `tmux.HasBuiltinKillServerGuard` and `(Version).HasBuiltinKillServerGuard` return `true` for `sahil87/tmux >= 3.8a-hk4` (`3.8a-hk4`, `3.8a-hk5`, `3.9-hk4`, `4.0-hk1`) and `false` for stock `tmux` (`3.8a`, `4.0`), `< 3.8a-hk4` (`3.8a-hk3`), and invalid strings; `VersionOfBinary` probes an explicit binary path via `exec.CommandContext`
- [x] A-002 R2: `xk agent setup` skips installing `~/.local/share/rk/shims/tmux` when the resolved real `tmux` has the built-in guard, removes an existing rk-owned `tmux` shim through the standard consent flow, and keeps `rk-browser`, `xdg-open`, and the PATH block intact
- [x] A-003 R3: `xk shell-init zsh|bash` omits `shimPathReassert` and its banner note when `~/.local/share/rk/shims/tmux` is absent, and emits `[ -e "$HOME/.local/share/rk/shims/tmux" ]`-guarded `shimPathReassert` when present
- [x] A-004 R4: `xk doctor` reports `[ OK ] tmux guard — built-in (<ver>); PATH resolves directly to <path>` when the shim is absent and PATH resolves to a guarded tmux, and `[ OK ] tmux guard — built-in (<ver>); redundant shim still at <shimPath> (run 'xk agent setup' to remove)` when an rk-owned shim is still present
- [x] A-005 R5: `configs/tmux/pinned-version.env` pins `TMUX_VERSION=3.8a-hk5` with all four exact SHA256 digests and `just setup` verifies and caches `tmux 3.8a-hk5`

### Behavioral Correctness

- [x] A-006 R2: When the resolved real `tmux` is stock (`3.8a`) or `< 3.8a-hk4`, `xk agent setup` still installs `~/.local/share/rk/shims/tmux`, and `xk mux guard` plus permanent hidden root alias `xk tmux-guard` remain intact
- [x] A-007 R6: `app/backend/tests/demo/retire-tmux-shim.demo` exists and `just test-demo` passes alongside `just lint` and `just test-backend-race`

### Scenario Coverage

- [x] A-008 R1: Unit tests in `app/backend/internal/tmux/version_test.go` cover `HasBuiltinKillServerGuard` boundary versions and `VersionOfBinary`
- [x] A-009 R2: Unit tests in `app/backend/cmd/xk/agent_setup_test.go` and `browser_shim_test.go` cover guarded-tmux absent shim, guarded-tmux redundant shim removal (`--yes`, interactive decline, `--dry-run`), foreign/symlink preservation, and stock-tmux install
- [x] A-010 R3: Unit tests in `app/backend/cmd/xk/shell_init_test.go` cover `shimPathReassert` omission when `tmux` shim is absent, emission when present, and eval-time gating on `shims/tmux`
- [x] A-011 R4: Unit tests in `app/backend/cmd/xk/doctor_test.go` cover built-in absent-shim, built-in redundant-shim, and all pre-existing stock-tmux shim states

### Edge Cases & Error Handling

- [x] A-012 R2: A symlink or non-HexoKit file at `~/.local/share/rk/shims/tmux` is never deleted by `xk agent setup` even when `tmux >= 3.8a-hk4`
- [x] A-013 R4: An unreadable file at `~/.local/share/rk/shims/tmux` still fails `xk doctor` even when `tmux >= 3.8a-hk4`

### Code Quality

- [x] A-014 Pattern consistency: New code follows naming, test-seam, and error-handling conventions of `internal/tmux` and `cmd/xk`
- [x] A-015 No unnecessary duplication: Existing `readShimEntry`, `hasShimOwnership`, `findRealTmux`, and `ParseVersion` helpers are reused
- [x] A-016 Process execution safety: Every new subprocess call uses `exec.CommandContext` with explicit argv slices and caller-owned timeout (no shell strings)
- [x] A-017 Go lint clean: `just lint` passes with zero warnings or errors

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds built-in guard retirement while deliberately retaining the legacy `tmux` shim, `xk mux guard`, hidden `xk tmux-guard`, and conditional `shimPathReassert` for stock-`tmux` hosts and pre-existing shims.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Guard threshold is `sahil87/tmux >= 3.8a-hk4` (`Fork >= 4` on `3.8+`, or `Major > 3 && Fork > 0`), and `pinned-version.env` pins to `3.8a-hk5` | Locked by plan H3 Brief and user prompt override | S:98 R:95 A:98 D:98 |
| 2 | Confident | Doctor check is named `"tmux guard"` (with `failLabel: "tmux guard"`) across both built-in and legacy-shim states | Matches H3 Brief output `[ OK ] tmux guard — built-in (<ver>); ...`; no external consumer keys on `"tmux-guard shim"` | S:80 R:90 A:85 D:80 |
| 3 | Confident | Both `xk shell-init` generation and `shimPathReassert`'s eval-time guard check `~/.local/share/rk/shims/tmux` | Satisfies H3 Brief omission requirement and prevents cached shell-init snippets from moving `rk/shims` ahead of `shll/bin` after shim removal | S:82 R:90 A:85 D:80 |

3 assumptions (1 certain, 2 confident, 0 tentative).
