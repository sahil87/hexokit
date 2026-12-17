# Intake: Pin Test, E2E, CLI-Demo, and CI Lanes to `sahil87/tmux`

**Change**: 261217-c5bx-pin-test-lanes-to-sahil87-tmux
**Created**: 2026-12-17

## Origin

> Execute step H3 ([c5bx]: pin every HexoKit test/e2e/CLI-demo/CI lane to sahil87/tmux) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H3 Brief. Use these exact pin values for configs/tmux/pinned-version.env: TMUX_VERSION=3.8a-hk3, SHA256_DARWIN_AMD64=c6f96708d8e9cdd6debd48042a9681ba3dfdec2a8724ae48933f8723d01ed71d, SHA256_DARWIN_ARM64=904eea71de42ac5e9031302452409929008abacc2dd6797abc40c15024c24dd7, SHA256_LINUX_AMD64=18f027860f7a6d3c6c8435722217f615325dbf78c8633d28a6bb348aeffe829d, SHA256_LINUX_ARM64=ff4a0a1b0415551eabc66f3266c124db83ba6f54ac3759853c2db3de8bc849bb. Also mark [c5bx] done in fab/backlog.md in the same change. Run through /fab-fff.

One-shot operator execution of Wave 2 Step **H3** from `fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md` (`fab/backlog.md` item `[c5bx]`). All Wave 1 prerequisites (`H1` `#1463`, `H2` `#1464`, `S1` `shll#141`) and Gate `G1` (`sahil87/tmux` release `v3.8a-hk3` with all 4 platform tarballs and `checksums.txt`) are complete.

All architectural decisions are locked in the plan doc's Decisions Already Taken table and reproduced verbatim below.

## Why

1. **CI and local test lanes run arbitrary stock `tmux` instead of the `sahil87/tmux` build HexoKit ships.**
   - `.github/workflows/ci.yml` installs stock `tmux` via `apt-get` (`3.4` on Ubuntu 24.04) in four jobs (`backend-test`, `backend-checks`, `e2e`, `desktop`) — below HexoKit's `3.8` floor and not the custom `sahil87/tmux` build every `shll` install runs.
   - `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` (and `TestIntegration_KillServerWhileAttached_NoPTY`) in `app/backend/internal/tmuxctl/integration_test.go` auto-skip on stock `tmux`, so CI never exercises the `option-notify`, `no-target`, or `no-pty` code paths that production users rely on.
   - `scripts/demo.sh`'s `cli_rig_path` places `$CLI_SYSTEM_PATH` (`/usr/bin:/bin`) *before* `${cli_tmux%/*}`, silently shadowing any custom `tmux` with `/usr/bin/tmux` inside CLI demo transcripts.
   - Local test runs depend on whatever `tmux` binary happens to be on the developer's `PATH`.
2. **Consequence of not fixing:** Regressions in `sahil87/tmux` integration (`option-notify`, `no-target`, `no-pty`, anchor-free `-C` pipe control mode) go undetected in CI, local/CI parity stays broken, and CLI demos silently execute against stock `/usr/bin/tmux`.
3. **Why `PATH`-prepending + a single pin manifest + one stock-tmux lane:**
   - ~48 Go unit tests place a fake `tmux` on `PATH` and 200+ call sites plus the e2e scripts invoke `tmux` by name, so hardcoding a binary path would break fake-tmux tests. Prepending the cached pinned bin dir to `PATH` keeps `PATH` resolution intact.
   - A single committed manifest (`configs/tmux/pinned-version.env`) and one idempotent download/verify/cache script (`scripts/ensure-pinned-tmux.sh`) provide a fail-closed single source of truth shared across `just setup`, local test/e2e/demo recipes, and CI.
   - Retaining one lightweight stock-tmux CI job (`backend-stock-tmux` with `RK_TEST_STOCK_TMUX=1`) preserves compatibility coverage for upgraded daemons attaching to un-restarted stock tmux servers.

## What Changes

### 1. Pin Manifest (`configs/tmux/pinned-version.env`)

Create `configs/tmux/pinned-version.env` with these exact values (verified against `sahil87/tmux` `v3.8a-hk3` `checksums.txt`):

```env
TMUX_VERSION=3.8a-hk3
SHA256_DARWIN_AMD64=c6f96708d8e9cdd6debd48042a9681ba3dfdec2a8724ae48933f8723d01ed71d
SHA256_DARWIN_ARM64=904eea71de42ac5e9031302452409929008abacc2dd6797abc40c15024c24dd7
SHA256_LINUX_AMD64=18f027860f7a6d3c6c8435722217f615325dbf78c8633d28a6bb348aeffe829d
SHA256_LINUX_ARM64=ff4a0a1b0415551eabc66f3266c124db83ba6f54ac3759853c2db3de8bc849bb
```

### 2. Download, Verify, and Cache Script (`scripts/ensure-pinned-tmux.sh`) + Unit Test (`scripts/test-ensure-pinned-tmux.sh`)

Create `scripts/ensure-pinned-tmux.sh` (`chmod +x`):
- Reads `configs/tmux/pinned-version.env` (overrideable via `RK_TMUX_PIN_FILE` for tests).
- Detects OS (`Linux` → `linux`, `Darwin` → `darwin`) and architecture (`x86_64|amd64` → `amd64`, `aarch64|arm64` → `arm64`); fails closed with a clear stderr error on unsupported platforms.
- Resolves cache directory `${RK_TMUX_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/hexokit/tmux}/${TMUX_VERSION}/bin`.
- **Cache hit fast path**: if `$bin_dir/tmux` is executable and `"$bin_dir/tmux" -V` outputs `tmux ${TMUX_VERSION}`, prints `$bin_dir` on stdout and exits `0` without network access.
- **Download & verify path**:
  - Downloads `${RK_TMUX_DOWNLOAD_BASE_URL:-https://github.com/sahil87/tmux/releases/download}/v${TMUX_VERSION}/tmux-${TMUX_VERSION}-${os}-${arch}.tar.gz` into a private temp dir (`mktemp -d`, cleaned via `EXIT` trap) with `curl -fsSL --retry 3 --connect-timeout 20 --max-time 120`.
  - Computes SHA256 using `sha256sum` (Linux) or `shasum -a 256` (macOS) and compares **fail-closed** against `SHA256_<OS>_<ARCH>` from the manifest; exits non-zero without installing on mismatch or missing checksum.
  - Extracts tarball (verified layout for `v3.8a-hk3`: single top-level member `tmux`, with fallback to `bin/tmux` if ever nested), verifies `"$extracted" -V` equals `tmux ${TMUX_VERSION}`, installs atomically into `$bin_dir/tmux` (write temp file inside `$bin_dir` + `chmod 0755` + `mv -f`), and prints `$bin_dir` on stdout.
  - All progress/diagnostic messages go to stderr so stdout is strictly the cached `bin` directory path (`PATH="$(scripts/ensure-pinned-tmux.sh):$PATH"`).

Create `scripts/test-ensure-pinned-tmux.sh` (`chmod +x`) testing:
- Cache hit skips network (even with an unreachable download URL / fake `curl` that fails if invoked).
- Checksum mismatch fails closed (non-zero exit, nothing installed in cache).
- Valid local `file://` tarball downloads, verifies SHA256, extracts atomically, checks `tmux -V`, and prints the cached `bin` dir on stdout.
- Version mismatch on an existing cached binary triggers re-download / repair.

### 3. Wire Pinned `tmux` First on `PATH` Across Local Recipes & Scripts

Never hardcode the binary path in Go code or specs — prepend the cached bin dir to `PATH` (honoring `RK_TEST_STOCK_TMUX=1` to skip prepending when explicitly testing stock `tmux`):

- **`justfile`** (Constitution VIII Thin Justfile — keep recipes concise one-liners delegating to `scripts/`):
  - `setup`: also call `scripts/ensure-pinned-tmux.sh >/dev/null` so `just setup` downloads, verifies, and caches the pinned build.
  - `test-backend` → `scripts/test-backend.sh` (prepends `$(scripts/ensure-pinned-tmux.sh)` to `PATH` unless `RK_TEST_STOCK_TMUX=1`, then `cd app/backend && env -u TMUX -u TMUX_PANE go test ./...`).
  - `test-backend-race` → `scripts/test-backend-race.sh` (same `PATH` prepending, then `env -u TMUX -u TMUX_PANE go test -race -json ./... | node ../../scripts/go-test-progress.mjs`).
  - Add `test-pinned-tmux` recipe delegating to `scripts/test-ensure-pinned-tmux.sh`.
- **`scripts/test-e2e.sh`**: prepend `$(scripts/ensure-pinned-tmux.sh)` to `PATH` unless `RK_TEST_STOCK_TMUX=1` (covers `just test-e2e`, `just test-desktop-e2e`, web `just demo`, and shell `just demo`).
- **`scripts/pw.sh`**: prepend `$(scripts/ensure-pinned-tmux.sh)` to `PATH` unless `RK_TEST_STOCK_TMUX=1`.
- **`scripts/demo.sh`**:
  - Prepend `$(scripts/ensure-pinned-tmux.sh)` to `PATH` unless `RK_TEST_STOCK_TMUX=1` (before `configure_cli_rig` runs `type -P tmux`).
  - **Fix `cli_rig_path` (line 405)**: change
    ```bash
    printf '%s\n' "$1/bin:$CLI_SYSTEM_PATH:${cli_tmux%/*}:${cli_git%/*}"
    ```
    to
    ```bash
    printf '%s\n' "$1/bin:${cli_tmux%/*}:$CLI_SYSTEM_PATH:${cli_git%/*}"
    ```
    so `${cli_tmux%/*}` precedes `/usr/bin:/bin` and stock `/usr/bin/tmux` cannot shadow the pinned build.
- **`scripts/test-demo.sh`**:
  - Prepend `$(scripts/ensure-pinned-tmux.sh)` to `PATH` at startup so the `demo-real-tmux` symlink targets the pinned build.
  - Copy `configs/tmux/pinned-version.env` and `scripts/ensure-pinned-tmux.sh` into `$fixture`.
  - Update the `path=` and `PATH=` assertions to expect `$rig/bin:${tmux_bin%/*}:/usr/bin:/bin:${git_bin%/*}`.
  - Run the fake `bin/tmux` guard-shim wrapper teardown fixture with `RK_TEST_STOCK_TMUX=1` so `$fixture/bin/tmux` stays first on `PATH`, and add an assertion (without `RK_TEST_STOCK_TMUX=1`) proving `just demo` resolves the pinned `sahil87/tmux` directory ahead of `/usr/bin:/bin`.
- **`scripts/test-all.sh`**: invokes `just test-backend`, `just test-release`, `just test-demo`, `just test-frontend`, `just test-e2e`; also run `just test-pinned-tmux` (or include it in `test-release-suite.sh` / as a quick phase — running `scripts/test-ensure-pinned-tmux.sh` as a fast phase or under `test-pinned-tmux` ensures local `just test` covers it too).

### 4. CI Workflow (`.github/workflows/ci.yml`)

- Replace all four `sudo apt-get ... install -y tmux` steps (`backend-test`, `backend-checks`, `e2e`, `desktop`) with:
  - `actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0` caching `~/.cache/hexokit/tmux` with key `pinned-tmux-v1-${{ runner.os }}-${{ runner.arch }}-${{ hashFiles('configs/tmux/pinned-version.env') }}`.
  - A step `Install pinned tmux` running:
    ```bash
    bin_dir="$(scripts/ensure-pinned-tmux.sh)"
    echo "$bin_dir" >> "$GITHUB_PATH"
    "$bin_dir/tmux" -V
    ```
- In `backend-checks`: add a step `Test pinned tmux script` running `just test-pinned-tmux`.
- Add a new lightweight job **`backend-stock-tmux`**:
  - Name: `Backend (stock tmux compat)`
  - Runs on `ubuntu-latest`, sets up Go + dedicated race cache (reusing the `go-race-v1` cache key), installs stock `tmux` via `apt-get` (with the existing bounded timeout + `Acquire::Retries`/`Timeout` opts), copies `configs/tmux/default.conf` to `app/backend/build/tmux.conf`, and runs:
    ```bash
    cd app/backend && env -u TMUX -u TMUX_PANE RK_TEST_STOCK_TMUX=1 go test -race ./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...
    ```
- Update `ci-gate`: add `backend-stock-tmux` to `needs` and its result verification block so stock-tmux compatibility is also merge-gated.

### 5. Enforce Custom-Capability Tests in CI (`app/backend/internal/tmuxctl/integration_test.go`)

- Add a helper `requireCustomCapabilities(t *testing.T, desc string)` backed by a testable predicate `mustEnforceCustomCapabilities()`:
  ```go
  func mustEnforceCustomCapabilities() bool {
      return os.Getenv("CI") == "true" && os.Getenv("RK_TEST_STOCK_TMUX") != "1"
  }
  ```
- When `!feats.OptionNotify || !feats.NoTarget || !feats.NoPTY`:
  - If `mustEnforceCustomCapabilities()` is true: call `t.Fatalf(...)` so CI fails loudly if a lane silently regresses to stock `tmux`.
  - Otherwise: call `t.Skipf(...)` (preserving local runs on stock `tmux` and the explicit `backend-stock-tmux` CI lane).
- Call `requireCustomCapabilities` in `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` and in `runKillServerWhileAttachedTest` (when `!forceStockPTY`, i.e. `TestIntegration_KillServerWhileAttached_NoPTY`).
- Add a unit test `TestMustEnforceCustomCapabilities` covering `(CI, RK_TEST_STOCK_TMUX)` combinations.

### 6. Docs & Backlog

- Update `fab/project/context.md` § Testing to mention that `just setup` caches the pinned `sahil87/tmux` binary (`configs/tmux/pinned-version.env`).
- Mark `[c5bx]` done (`- [x] [c5bx] ...`) in `fab/backlog.md`.
- Hydrate `docs/memory/hexokit/build-and-release.md` and `docs/memory/hexokit/architecture/testing.md` during the hydrate stage.

## Affected Memory

- `hexokit/build-and-release`: (modify) document `configs/tmux/pinned-version.env`, `scripts/ensure-pinned-tmux.sh`, how to bump the pinned `sahil87/tmux` version, and the CI pinned-tmux vs `backend-stock-tmux` lanes
- `hexokit/architecture/testing`: (modify) document the pinned `sahil87/tmux` PATH-prepending harness across `just setup`/`test-backend`/`test-backend-race`/`test-e2e`/`test-desktop-e2e`/`pw`/`demo`, `cli_rig_path` ordering, `RK_TEST_STOCK_TMUX=1`, `just test-pinned-tmux`, and CI custom-capability enforcement

## Impact

- **New files**:
  - `configs/tmux/pinned-version.env`
  - `scripts/ensure-pinned-tmux.sh`
  - `scripts/test-ensure-pinned-tmux.sh`
  - `scripts/test-backend.sh`
  - `scripts/test-backend-race.sh`
- **Modified files**:
  - `justfile`
  - `scripts/test-all.sh`
  - `scripts/test-e2e.sh`
  - `scripts/pw.sh`
  - `scripts/demo.sh`
  - `scripts/test-demo.sh`
  - `.github/workflows/ci.yml`
  - `app/backend/internal/tmuxctl/integration_test.go`
  - `fab/project/context.md`
  - `fab/backlog.md`
  - `docs/memory/hexokit/build-and-release.md` (hydrate)
  - `docs/memory/hexokit/architecture/testing.md` (hydrate)
- **No production binary or web/desktop UI behavior changes** (`No evidence: test/CI infrastructure and pinned test tmux only — no user-facing CLI, web UI, or desktop shell changes`).

## Open Questions

None — all design decisions and exact pin values are locked by `fab/plans/sahil/26-12-17-tmux-kill-hang-and-test-pin.md` and the user prompt.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Prepend cached pinned `tmux` bin dir to `PATH` rather than hardcoding binary paths | Locked in plan Decisions table; ~48 unit tests put fake `tmux` on `PATH` and 200+ call sites invoke `tmux` by name | S:95 R:90 A:95 D:95 |
| 2 | Certain | Use `TMUX_VERSION=3.8a-hk3` and exact 4 platform SHA256s in `configs/tmux/pinned-version.env` | Supplied verbatim in user prompt and verified against live `sahil87/tmux` `v3.8a-hk3` `checksums.txt` | S:100 R:95 A:100 D:100 |
| 3 | Certain | Extract single top-level `tmux` member from `sahil87/tmux` release tarball into `<cache>/<ver>/bin/tmux` | Verified live against `tmux-3.8a-hk3-linux-amd64.tar.gz` (`tar -tzf` returns `tmux`; `tmux -V` outputs `tmux 3.8a-hk3`) | S:95 R:95 A:95 D:95 |
| 4 | Certain | Honor `RK_TEST_STOCK_TMUX=1` to skip pinned-tmux `PATH` prepending and relax CI custom-capabilities fail-hard back to `t.Skipf` | Locked in plan Decisions table (`backend-stock-tmux` lane) and provides one uniform opt-out across Go tests and scripts | S:90 R:90 A:90 D:90 |
| 5 | Confident | Enforce CI custom-capabilities gate on both `TestIntegration_TmuxCustomCapabilities_OptionChangedLatency` and `TestIntegration_KillServerWhileAttached_NoPTY` | Both tests check the identical `OptionNotify`/`NoTarget`/`NoPTY` feature triad in `integration_test.go`; sharing `requireCustomCapabilities` prevents either from silently skipping in CI | S:80 R:95 A:90 D:85 |
| 6 | Confident | Delegate `just test-backend` and `just test-backend-race` to `scripts/test-backend.sh` and `scripts/test-backend-race.sh` | Follows Constitution VIII (Thin Justfile — logic and conditionals belong in `scripts/`, justfile recipes stay one-liners) | S:85 R:95 A:95 D:90 |
| 7 | Confident | Add `backend-stock-tmux` to `ci-gate`'s `needs` list | Matches `.github/workflows/ci.yml`'s `ci-gate` contract where every required CI job feeds the single aggregate merge gate | S:80 R:95 A:90 D:85 |

7 assumptions (4 certain, 3 confident, 0 tentative, 0 unresolved).
