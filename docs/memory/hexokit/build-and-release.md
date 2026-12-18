---
type: memory
description: "Tag-driven versioning, build-time main.version and main.telemetryRelease, GitHub Releases and desktop packaging, pinned shllai/tmux test manifest and CI lanes, What's new publishing on GitHub Pages, release post reminders, and frozen Homebrew bridge compatibility."
---
# Build & Release

**Domain**: run-kit

## Version Management

- Git tags of the form `vMAJOR.MINOR.PATCH` supply the release version. The release workflow strips the `v` and passes the version through `-X main.version=...`.
- `scripts/build.sh` uses the nearest reachable tag from `git describe --tags --abbrev=0`, strips the `v`, and falls back to `0.0.0-dev`.
- **Go variable**: `var version = "dev"` in `root.go` — defaults to `"dev"` for local `go build` without ldflags
- **Displayed by**: the `--version`/`-v` global flag (Cobra built-in — there is no `version` subcommand; `rk version` exits 1 `unknown command`); also read by `xk update` (shows current version, compares with latest via `brew info --json=v2`)
- **Version output string**: every invocation name (`xk --version`, `xk --version`) prints `hexokit version <v>` (dev builds: `hexokit version dev`). The string flows from Cobra's version template, which prints the root's display name (`Use: "hexokit"`), so it is invocation-name-agnostic — no per-name divergence. The first word is the root command name, which is also the formula (`sahil87/tap/hexokit`) and shll roster name; the shll version standard's `<word> version <rest>` parse is word-agnostic, so probes are unaffected (260709-gidk-swap-canonical-cli-name-run-kit, 260911-mvuv-hexokit-brand-surfaces)
- **Exposed to the web UI over the state socket**: `cmd/xk/serve.go` plumbs the ldflags `main.version` into `*api.Server` via `SetVersion(version, boot, selfManaged, started, port)` after `NewRouterAndServer`, which seeds the server-global `version` cached global slot (replayed once after `hello` — the version is fixed for the process lifetime). There is deliberately **no `GET /api/version`** (see § Design Decisions). Also fed to `internal/updatecheck.New(version, selfManaged)` (the running version is the HexoKit-row comparison source; `selfManaged` gates its self-match for both shll direct installs and Homebrew installs). See § State Socket (global-slot replay), § SSE Hub (`event: version`) and § API Server version/checker wiring below (260713-4zap-update-notify-one-click-upgrade, 260716-qf3j-state-socket, 261216-b2th)


## Build Pipeline

`scripts/build.sh` encapsulates the full production build (frontend-first for embed):

1. `cd app/frontend && pnpm build` — produces `app/frontend/dist/` from two Vite entries: `index.html` (the SPA) and `viewer.html` (the `/present` document viewer shell — `app/frontend/src/viewer/`, served by the Go backend from the embedded FS; see [api-and-sockets](/hexokit/api-and-sockets.md) § API Layer → `/present/{server}/{roothash}/*`). Chunk splitting: `xterm` chunk for `@xterm/xterm`, `@xterm/addon-fit`, `@xterm/addon-web-links`; `router` chunk for `@tanstack/react-router`; plus lazy-loaded component chunks for `CommandPalette`, `ThemeSelector`, `NewSheet`. The viewer's format code stays in lazy chunks — markdown rendering (markdown-it) with mermaid loaded only when a document carries a ` ```mermaid ` fence, and the excalidraw renderer on the pinned `@excalidraw/utils@0.1.4` utility-only package (exact pin; no editor/React code in its import graph) loaded only for `.excalidraw` URLs. Every viewer asset is same-origin embedded build output — no CDN, no remote fonts: the utils bundle inlines every font family (including the CJK Xiaolai subsets) as base64 woff2 data URIs, which is what makes that lazy chunk ~19.6MB (§ Design Decisions). `zustand` is bundled as a production dependency. (260908-krov-present-viewer-shell)
2. Copy `app/frontend/dist/` → `app/backend/build/frontend/` (Go embed cannot reference `../` paths)
3. Resolve the version from the nearest reachable Git tag (`git describe --tags --abbrev=0`, fallback `0.0.0-dev`).
4. Build and package the code-bridge extension (`pnpm install --frozen-lockfile && pnpm run build && pnpm run package -- <version>` in `app/code-bridge/`) and copy the VSIX and a `VERSION` sidecar into `app/backend/build/codebridge/`. [Code bridge distribution](/hexokit/code-bridge.md#distribution)
5. `CGO_ENABLED=0 go build -ldflags "-X main.version=${VERSION}" -o ../../dist/rk ./cmd/xk`

Output: `dist/hexokit` — single static binary with embedded frontend assets, the code-bridge VSIX, tmux config, and baked-in version.

`justfile` recipes: `build` delegates to `scripts/build.sh`, `release` delegates to `scripts/release.sh`; `setup` also installs the `app/code-bridge` pnpm deps alongside the frontend's.

**Desktop-shell build** — a separate, self-contained pipeline for the Electron viewer shell (`app/desktop`, see [desktop-shell](/hexokit/desktop-shell.md)), independent of `scripts/build.sh` and the Go binary: `just dev-desktop` → `scripts/dev-desktop.sh` (pnpm install when `node_modules` is missing, tsc compile, `pnpm exec electron .`; `RK_DESKTOP_URL=http://…` loads a URL directly without persisting it) and `just build-desktop [mac|win|linux]` → `scripts/build-desktop.sh` (target from the optional argument, else derived from `uname -s`; verifies the committed `app/desktop/build/icon.png` exists, `pnpm install --frozen-lockfile`, compile, `electron-builder --mac|--win|--linux --publish never --config.extraMetadata.version=$VERSION` with `$VERSION` from `git describe --tags --abbrev=0`, fallback `0.0.0-dev`), producing ad-hoc-signed per-arch DMGs, an NSIS installer, or AppImages (x64 + arm64 — the sole Linux format) in `app/desktop/release/` (gitignored). Each platform's package can only be built on that platform's host. The scripts are the *local* path; releases build the same artifacts on native runners through the `desktop-macos`/`desktop-linux`/`desktop-windows` jobs with inline steps rather than `scripts/build-desktop.sh` (see § Release Flow & CI/CD).


## Release Flow & CI/CD

The release script `scripts/release.sh` requires a clean worktree on a branch. It computes the next `patch`, `minor`, or `major` version from the highest version-sorted `v*` tag, with `v0.0.0` as the fallback. It creates `v{version}` at HEAD and pushes the tag to `origin`. A tag push triggers the release workflow.

Minor and major bumps check `docs/whats-new/<MAJOR.MINOR>/index.html` for the exact upcoming minor before tagging. A missing folder produces the nonblocking reminder `warning: no what's-new post for X.Y (docs/whats-new/X.Y/). Releasing anyway.` A checker failure produces a separate nonblocking `could not check` warning. Patch bumps skip the post check, and the script modifies no tracked files. `scripts/test-release.sh` runs the warnings against fake Git, and `scripts/test-latest-release-tag.sh` runs the tag lookup against real Git; `scripts/test-release-suite.sh` runs both through `just test-release`, which runs in both `just test` and backend CI.

**GitHub Actions** (`.github/workflows/release.yml`): two triggers — `v*` tag push (allowed from any ref) and `workflow_dispatch` with a `bump` choice input (guarded to `main` by the `release` job's `if:`). Four jobs: `release` (ubuntu) plus three desktop-packaging jobs — `desktop-macos` (macOS), `desktop-linux` (ubuntu), and `desktop-windows` (Windows).

**`release` job** steps: checkout → setup Go (from `go.mod`) → setup Node 24 + pnpm → install frontend deps → build frontend → copy dist to backend → build and package the code-bridge extension with the release version → copy the VSIX + `VERSION` sidecar into `app/backend/build/codebridge/` → cross-compile 4 targets → generate `dist/checksums.txt` → create GitHub Release with tarballs and checksums. The PR CI workflow (`.github/workflows/ci.yml`) carries a `Code bridge (tsc + node --test)` job (`pnpm install --frozen-lockfile`, `npx tsc --noEmit`, `pnpm test` in `app/code-bridge/`) wired into the ci-gate's required-jobs list (`needs: [backend, frontend, e2e, code-bridge]`).

Cross-compile targets: `darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64`. Each target built with `CGO_ENABLED=0` and ldflags. Output: `hexokit-{os}-{arch}.tar.gz` tarballs plus `dist/checksums.txt` (`(cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)`, using relative tarball basenames) uploaded to GitHub Release via `softprops/action-gh-release`. (261216-qbyg-headless-desktop-skip-and-checksums)

The `release` job in `.github/workflows/release.yml` stamps `-X main.version=<version>` and `-X main.telemetryRelease=true` into each released backend binary. `main.telemetryRelease` marks an official release build and carries no URL: the shared shll telemetry library supplies the endpoint. Usage telemetry is off in any binary without the stamp. `scripts/build.sh` stamps only `main.version` (the latest tag with its `v` prefix stripped), so `just build`, `just up`, and `just prod` binaries carry a numeric version and still send nothing, as do `just dev`, a bare `go build`, and the demo and e2e rigs. Official release builds also have to pass the telemetry gates. [Anonymous usage telemetry](/hexokit/telemetry.md#requirement-delivery-eligibility)

**Job-level `tag`/`version` outputs**: the `release` job promotes its `Extract version from tag` step (`id: version`) outputs to job outputs — `tag: ${{ steps.version.outputs.tag }}`, `version: ${{ steps.version.outputs.version }}`. That step already resolves both trigger paths (tag-push via `${GITHUB_REF#refs/tags/}`, workflow_dispatch via `steps.create_tag.outputs.tag` — the tag `scripts/release.sh` just created), so downstream jobs get the authoritative tag/version regardless of how the run started.

**Desktop-packaging jobs** — `desktop-macos`, `desktop-linux`, `desktop-windows`, all `needs: release`, appended after the `release` job. Each packages the Electron viewer shell (`app/desktop`, see [desktop-shell](/hexokit/desktop-shell.md)) on a **native runner** (no wine cross-compilation) and attaches its artifacts to the release the `release` job just published:

| Job | Runner | Build flag | Artifacts uploaded |
|-----|--------|-----------|--------------------|
| `desktop-macos` | macos-latest | `--mac` (+ `CSC_IDENTITY_AUTO_DISCOVERY: "false"`) | `release/*.dmg` |
| `desktop-linux` | ubuntu-latest | `--linux` | `release/*.AppImage` |
| `desktop-windows` | windows-latest | `--win` | `release/*.exe` |

**Desktop artifact naming**: the packages carry electron-builder's global `artifactName` `hexokit-desktop-${version}-${arch}.${ext}` (see [desktop-shell](/hexokit/desktop-shell.md) § Packaging), and the upload globs are extension-based (`*.dmg` / `*.AppImage` / `*.deb` / `*.exe`), so the workflow is indifferent to the prefix. `xk desktop`'s release resolution matches `hexokit-desktop-` first and falls back to the legacy `run-kit-desktop-` prefix, so a release carrying either naming installs (260911-mvuv-hexokit-brand-surfaces).

The **shared step shape** (identical across all three, same pinned action SHAs):

1. **Checkout at `ref: ${{ needs.release.outputs.tag }}`** — never `github.ref`. On workflow_dispatch the tag is created *inside* the `release` job, so the triggering ref points at pre-bump `main`; the desktop jobs must check out the tag they are packaging. No `fetch-depth: 0` — the version rides the job output, so no step needs git history.
2. **setup-node 24 + pnpm**, on the same pinned action SHAs the `release` job uses (checkout v7, setup-node v7, pnpm/action-setup v6). Node 22.12 or newer is required by the desktop package itself: `app/desktop/package.json` declares `engines.node >=22.12.0`, matched by the lockfile's `electron@43` / `@electron/rebuild@4` constraints. pnpm only *warns* on an engine mismatch (nothing sets `engine-strict`), so a runner below that floor would fail late — after the release and tap have published.
3. **`pnpm install --frozen-lockfile` → `pnpm run compile`** in `app/desktop`.
4. **`pnpm exec electron-builder --<platform> --publish never --config.extraMetadata.version="${{ needs.release.outputs.version }}"`**. The version comes from the release job's output rather than `git describe` (which a shallow CI checkout cannot be trusted for), so every desktop artifact's version equals the server-binary version by construction.
5. **`gh release upload "${{ needs.release.outputs.tag }}" <glob> --clobber`** with `GH_TOKEN: ${{ github.token }}` — appends to the release `softprops` already created, without touching the generated notes. The workflow-level `permissions: contents: write` covers it, and `gh` is preinstalled on all three GitHub-hosted runner images.

**Per-job specifics:**

- **`desktop-macos` signing + verification.** `identity: null` in `electron-builder.yml` makes electron-builder skip signing; the `afterPack: ./after-pack.js` hook supplies the ad-hoc signature (`codesign --force --deep --sign -` on the packed `.app`, before the DMG is assembled); the `CSC_IDENTITY_AUTO_DISCOVERY: "false"` env var keeps electron-builder from hunting for signing certs on the runner. The job then hard-gates on **`codesign --verify --deep --strict` + `codesign -dv` over `app/desktop/release/mac*/*.app`** — the signature lives on the `.app` bundle, not the DMG container. An unsigned arm64 app is killed at launch, so a build that silently loses its ad-hoc signature fails the job loudly. The strict verify matters: a bare `-dv` accepts the Electron prebuilt's residual linker signature (no sealed resources), which is exactly the state `identity: null` ships without the afterPack hook — the v3.12.2 run failed here, catching the unsigned x64 app. **This gate is mac-only by design**: Windows ships unsigned (SmartScreen friction accepted) and Linux needs no signing, so there is no launch-blocking invariant to assert on either — the win/linux jobs each carry an inline comment saying so, and the `after-pack.js` hook self-guards on `electronPlatformName !== "darwin"` so those packs never reach `codesign` at all.
- **`desktop-windows` shell.** `defaults.run.shell: bash` at job level so the shared `cd app/desktop && …` step bodies work byte-identically on a Windows runner (bash ships on `windows-latest`); without it the default PowerShell would fork the step shape.

None of the three carries an extra `if:` (skip propagates through `needs: release` when the release job's `main` guard skips it) or `continue-on-error` — a packaging failure turns the workflow red *after* the GitHub Release has published, by design.

**Help-tree publish to shll.ai — pull, not push:** the release job does not publish the help tree. shll.ai's integration model is **pull**: shll.ai runs `xk help-dump` itself on a schedule and captures the output; there is no push step in CI (see § Design Decisions). CI carries no `SHLLAI_TOKEN` or `HOMEBREW_TAP_TOKEN` reference. (260603-iak3-teardown-shllai-publish-ci, 261217-tyy3-shll-ai-urls-drop-tap-ci) The hidden `xk help-dump` subcommand is the single contract surface shll.ai pulls from (see `## CLI Subcommands`). The `release` job's final step is **Create GitHub Release**; releases distribute directly from GitHub Release tarballs (`hexokit-{os}-{arch}.tar.gz`, single `hexokit` member) and `checksums.txt` consumed by `shll` via `https://shll.ai/versions.json`.

## Pinned Test `tmux`

Test, e2e, CLI-demo, and CI lanes run against the pinned `shllai/tmux` release declared in `configs/tmux/pinned-version.env` (`TMUX_VERSION=3.8a-hk5` plus `SHA256_DARWIN_AMD64`, `SHA256_DARWIN_ARM64`, `SHA256_LINUX_AMD64`, and `SHA256_LINUX_ARM64`). `scripts/ensure-pinned-tmux.sh` reads that manifest, caches the verified binary under `${RK_TMUX_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/hexokit/tmux}/${TMUX_VERSION}/bin/tmux`, verifies SHA256 fail-closed (`sha256sum` or `shasum -a 256`) before atomic extraction, confirms `tmux -V` matches `tmux ${TMUX_VERSION}`, and prints the cached `bin` directory on stdout for `PATH` prepending. (261217-c5bx-pin-test-lanes-to-sahil87-tmux, 261217-cg2a-retire-tmux-shim-on-guarded-tmux, 261218-6xt7-shllai-org-migration)

To bump the pinned `tmux` version, update `TMUX_VERSION` and the four SHA256 digests in `configs/tmux/pinned-version.env` from `https://github.com/shllai/tmux/releases/download/v<TMUX_VERSION>/checksums.txt`. CI jobs (`backend-test`, `backend-checks`, `e2e`, `desktop`) key `actions/cache` on `configs/tmux/pinned-version.env` and append `scripts/ensure-pinned-tmux.sh` output to `$GITHUB_PATH`. A separate `backend-stock-tmux` job installs Ubuntu's stock `apt-get tmux` with `RK_TEST_STOCK_TMUX=1` and runs `go test -race ./internal/tmux/... ./internal/tmuxctl/... ./internal/sessions/...` to cover compatibility with un-restarted stock servers; `ci-gate` requires both pinned and stock lanes. [Testing architecture](/hexokit/architecture/testing.md#pinned-shllaitmux-test-harness)


## What's new publishing

`.github/workflows/pages.yml` publishes the archive and feed for `https://releases.hexokit.com/` independently of binary releases. It runs on pushes to `main` that change `docs/whats-new/`, the generator command or its `internal/announce` package, the backend Go module files, `scripts/latest-release-tag.sh`, or the workflow; it also runs when the Release workflow completes successfully, and on manual dispatch, both against `main`. Every build checks out full history, resolves the newest plain `vMAJOR.MINOR.PATCH` tag through `scripts/latest-release-tag.sh` (version sort, so `v3.29.10` beats `v3.29.1`; prerelease and malformed tags are skipped), and runs `go run ./cmd/whats-new --output ../../_site --released-through "$latest"` from `app/backend`. The build publishes the welcome post and every release post whose minor is at or below that version; a repository with no qualifying tag fails closed with `no release tag found`. The deploy job publishes `_site/` through the `github-pages` environment. [Hosted post authoring](/hexokit/announcements.md#hosted-post-authoring)

`just whats-new-preview` builds the generator and serves its upcoming-inclusive tree from a temporary directory on a free loopback port: every release post plus the templates. The preview server emits `Access-Control-Allow-Origin: *` and `Cache-Control: no-store`. It prints a command to start `just dev` with `VITE_WHATS_NEW_BASE` pointed at that tree. Open Help → What's new in the dev app to review upcoming posts and templates. Templates use preview-only `0.0-templateN` IDs that skip collisions with authored post IDs. The preview script removes its temporary directory on exit.

## Homebrew Distribution (Frozen Migration Bridge)

**Frozen tap bridge**: `Formula/hexokit.rb` in `sahil87/homebrew-tap` is frozen read-only at `v3.44.0` (`shll` at `0.3.12`) as the stepping stone for legacy Homebrew installs so older users step through `v3.44.0`'s `MajorUpdateConfirmDialog` before migrating onto direct `shll` installs (`v4.0.0+`). This repository carries no `.github/formula-template.rb` and release CI makes no pushes to `sahil87/homebrew-tap`. (261217-tyy3-shll-ai-urls-drop-tap-ci) **Sequencing dependency** (out of this repo's scope, but binding): `sahil87/homebrew-tap` carries `formula_renames.json` chaining `"rk": "run-kit"` and `"run-kit": "hexokit"`, with no `Formula/rk.rb` or `Formula/run-kit.rb`, so existing `rk` and `run-kit` installs upgrade via brew's rename redirect.

Canonical install flow: `curl -fsSL https://shll.ai/install | sh` (direct GitHub Release downloads via `shll`). Update: `xk update` (delegates to `shll update hexokit`, retaining Cellar fallback when `shll` is absent).

**The formula declares no runtime `depends_on`.** code-server backs the `code` lens, but rk owns that install itself — a digest-verified standalone tarball under `<state>/code-server/bin/` (`<state>` = the state home, `${XDG_STATE_HOME:-~/.local/state}/hexokit/`), acquired on first daemon start via the `rk-jobs` install window or manually via `xk code-server install` (§ Daemon Lifecycle → the `rk-code-server` sibling session) — so the formula does not depend on Homebrew's code-server formula (see § Design Decisions). The managed install is one `<version>/` directory per release plus a relative `current` symlink; after `xk code-server install`/`update` flips `current`, `internal/versionprune` prunes the bin root to the flipped-to version plus the previous one (the pre-flip `current` target; with no flip history, the highest semver version dir strictly below current — symlinked/regular-file version-named entries are unmanaged, never rollback candidates) — best-effort, non-version entries ignored, the previous version kept as rollback headroom. tmux is likewise undeclared — a host-provides assumption. (260813-oid2-own-code-server-install, 3ht0)

**Command names — `hexokit` long name, `xk` primary short name, `rk` alias**: the formula's real binary is `hexokit`; `xk` is the primary short name surfaced in the UI, README, and `docs/site/` (including the embedded skill bundle), while `rk` and `run-kit` remain permanently supported aliases — all four invocation names are fully interchangeable (rationale in § Design Decisions). What the naming model entails:

- **Formula real-vs-alias**: `def install` does `bin.install "hexokit"` then `bin.install_symlink bin/"hexokit" => "xk"`, `=> "rk"`, and `=> "run-kit"` — the tarball's `hexokit` member is installed as the real binary, and `xk`, `rk`, `run-kit` become symlinks back. The formula class is `Hexokit`, published as `Formula/hexokit.rb`; the `test do` block asserts all four of `#{bin}/hexokit`, `xk`, `rk`, `run-kit` `--version` match `"hexokit version"` (the `--version` flag, NOT a `version` subcommand; see § Version Management).
- **Cobra root**: `Use: "hexokit"` + matching `Short` (static string, not argv[0]-dynamic — see § Design Decisions). Version output prints `hexokit version <v>` for every invocation name.
- **help-dump**: `tool` follows the root name (`hexokit`; `schema_version` stays `1`) — see § CLI Subcommands (`help-dump` row).
- **Brew keg detection is hexokit-primary with a legacy `run-kit` keg**: `internal/selfpath.BrewKegs` is `hexokit`, `run-kit` — a resolved path under either `/Cellar/<keg>/` is a brew install, and the daemon-restart / `RK_BIN` stable path is that keg's own `<prefix>/bin/<keg>`. `xk update` queries and upgrades `selfpath.BrewFormula` (`sahil87/tap/hexokit`); the retired `/Cellar/rk/` keg is not recognized (see § Design Decisions).
- **Shell completion binds all four invocation names** (zsh/bash): cobra generates completion for the root name `hexokit` only, so `shell_init.go` appends `compdef _hexokit rk` / `xk` / `run-kit` (zsh) and `complete … -F __start_hexokit rk` / `… xk` / `… run-kit` lines (bash) so every invocation name — `rk`, the `xk` alias (D16), and the legacy `run-kit` — keeps tab completion. fish/powershell keep cobra's single-name binding.

**Invariants — substrate stays `rk`**: the Go module path is `module hexokit`, CLI entrypoint is `cmd/xk/`, local build output is `dist/hexokit`, and release tarballs are `hexokit-{os}-{arch}.tar.gz` (single `hexokit` member). Substrate identifiers stay `rk`: `RK_*` env vars, `@rk_*` tmux options, `rk-daemon` and sibling socket/session names, `rk-browser`, `rk-code-bridge`, `ai.shll.run-kit`, and the `rk` on-PATH compatibility symlink. `rk` stays a real on-PATH executable name **indefinitely** — installed hooks embed `/opt/homebrew/bin/rk` and older scripts gate on `command -v rk`. All four invocation names (`hexokit`, `xk`, `rk`, `run-kit`) are fully interchangeable for every subcommand; the tap-repo `formula_renames.json` chain (`rk` → `run-kit` → `hexokit`) is what lets pre-existing installs upgrade (see § Homebrew Distribution).
**Upgrade-window path liveness** — Homebrew's `install_formula` phases are: **unlink** the old keg FIRST, then the network-dependent install phase (tap "newer version available" lookup, `compute_dependencies`/`install_dependencies`, pour — Homebrew 6 makes an un-timed `api.github.com` call inside tap upgrades, so this phase is minutes, not milliseconds), **link** the new keg in `finish`, and delete the old keg in **cleanup**, after the new link. Which rk path is live in each phase is the fact every `internal/selfpath` resolver audience derives from: the brew-prefix stable symlink (`<prefix>/bin/<keg>`) **dangles for the whole install phase**, while the old keg's Cellar binary keeps working **until cleanup** — so the rk-owned launcher (Cellar-targeted) is live exactly when the stable symlink is not, and the stable symlink covers the gap between cleanup and the daemon's next launcher re-point. The installed hook line names ONE of them — the launcher when the launcher-pointer step reports it in place, else the stable path (gig's argv is a single command, so there is no shell fallback), and code-server's `RK_BIN` names the launcher for the same window (see [agent-state](/hexokit/agent-state.md) § Hook Placement Through gig → Install-time path resolution, and [backend-packages](/hexokit/architecture/backend-packages.md) § `internal/selfpath`).


## Design Decisions

### Prebuilt binaries over build-from-source Homebrew formula
**Decision**: Ship cross-compiled binaries via GitHub Release.
**Why**: Zero build dependencies on the user's machine (no Go, Node.js, pnpm). Faster install.
**Rejected**: Build-from-source formula (like tu), which requires all build tools.
*Introduced by*: 260317-ukyz-homebrew-deployment

### Desktop packages ride the release train as dependent jobs, not a separate workflow
**Decision**: `desktop-macos`, `desktop-linux`, and `desktop-windows` all sit in `release.yml` behind `needs: release`, consume the release job's `tag`/`version` outputs, and upload to the release the same run created. Steps are inline rather than a call to `scripts/build-desktop.sh`.
**Why**: One trigger surface and one version source keeps every desktop artifact's version identical to the server-binary version by construction, and `needs:` supplies both the ordering guarantee (the GitHub Release exists before upload) and free skip-propagation when the release job's `main` guard skips it. Inline steps because the script derives its version from `git describe`, which a shallow CI checkout cannot be trusted for, and its icon-existence check is redundant against a committed icon.
**Rejected**: A standalone desktop workflow (needs its own trigger, its own tag resolution, and a way to wait for the release to exist); `continue-on-error` on the jobs (a silently missing artifact is worse than a red run — the server artifacts and tap have already published either way, and neither is ever rolled back).
*Introduced by*: 260729-5uae-desktop-shell-release-ci

### One job per desktop platform on a native runner, sharing a single step shape
**Decision**: Three sibling jobs rather than one matrix job or a wine cross-compile from the ubuntu runner; `desktop-windows` sets `defaults.run.shell: bash` so the shared `cd app/desktop && …` step bodies are byte-identical across all three.
**Why**: The jobs are only *mostly* alike — mac adds a signing env var and the `codesign --verify --deep --strict` hard gate, and each uploads a different artifact glob — so a matrix would need per-leg conditionals for the mac-only steps, which is the shape a matrix is supposed to remove. Native runners keep each platform's packaging on its own toolchain with no emulation layer to debug, and runner minutes are not a constraint here.
**Rejected**: A `strategy.matrix` over runner+flag (the mac-only signing/verify steps force `if:` conditionals per leg); wine cross-compilation of the Windows target from ubuntu (one fewer job, a whole extra failure surface); PowerShell on the Windows job (forks the step bodies from its two siblings).
*Introduced by*: 260730-ler1-desktop-windows-linux-packaging

### `embed.FS` with copy step over restructuring repo
**Decision**: Copy `app/frontend/dist/` into `app/backend/build/frontend/` at build time.
**Why**: Go's `//go:embed` cannot reference files outside the package directory. Simple build-time operation.
**Rejected**: Colocating frontend output with Go source (breaks dev workflow).
*Introduced by*: 260317-ukyz-homebrew-deployment

### Static `exportToSvg` over the interactive excalidraw viewer
**Decision**: `.excalidraw` documents render to a static SVG via the pinned `@excalidraw/utils@0.1.4` `exportToSvg` export in a lazy chunk; the compile-time contract is a locally declared typed adapter (`ExcalidrawUtils`/`ExcalidrawSceneInput`) because the package's own d.ts references unresolvable sibling type packages.
**Why**: The viewer is read-only; the editor bundle is heavy and adds interactivity nobody asked for, and the exact-version pin plus local adapter keep the runtime signature fixed. The built graph contains zero editor code (no React/radix), and the upgrade path to an interactive viewer stays open.
**Rejected**: The full `@excalidraw/excalidraw` editor/viewer embed — weight and scope. (The registry `latest` dist-tag points at a test build; 0.1.4 is the pinned stable.)
*Introduced by*: 260908-krov-present-viewer-shell

### Viewer assets fully embedded — inlined fonts, no CDN
**Decision**: Everything the viewer loads is same-origin embedded build output; the excalidraw utils bundle's fonts (including CJK Xiaolai unicode-range subsets) ride as base64 woff2 data URIs inside the lazy chunk, making it ~19.6MB.
**Why**: Remote hosts and the desktop shell must work offline, and the intake's all-assets-same-origin constraint admits no CDN fallback. The size is acceptable because the chunk loads only for `.excalidraw` URLs via dynamic import — markdown and the SPA never pay it.
**Rejected**: CDN font fallbacks (violates the offline contract); shipping font files through `public/` copies plus an asset-path mechanism (extra build wiring for assets the bundle already carries); a hard bundle-size budget (none exists).
*Introduced by*: 260908-krov-present-viewer-shell

### Version injection at build time
**Decision**: The build injects its selected version through `-X main.version=...`.
**Why**: Release tagging supplies the version without a source edit.
**Rejected**: A Go constant that changes for each release.
*Introduced by*: 260317-ukyz-homebrew-deployment

### Version rides the state socket; no `GET /api/version`
**Decision**: The ldflags version is seeded into the server-global `version` slot and replayed once after `hello` over the state socket; there is no dedicated HTTP endpoint.
**Why**: The socket connect is the moment the client needs it, and the reconnect after a `xk update`-driven daemon restart delivers a *different* version, which is exactly the signal the frontend's auto-reload guard keys on.
**Rejected**: A `GET /api/version` endpoint; the SSE stream as the transport (the state socket carries it).
*Introduced by*: 260713-4zap-update-notify-one-click-upgrade, 260716-qf3j-state-socket

### Help-tree publish to shll.ai is pull, not push
**Decision**: shll.ai runs `xk help-dump` itself on a schedule; the release job carries no publish step and no `SHLLAI_TOKEN`.
**Why**: A push step would be redundant work and a redundant attack surface — dual writers to `help/run-kit.json` could race.
**Rejected**: A push step in which each toolkit CLI produces its help JSON in CI and PRs it into shll.ai.
*Introduced by*: 260603-iak3-teardown-shllai-publish-ci

### Formula declares no runtime `depends_on`
**Decision**: Neither code-server nor tmux is a formula dependency; rk installs code-server itself (digest-verified standalone tarball under `<state>/code-server/bin/`), tmux is host-provided.
**Why**: Homebrew's code-server formula is deprecated and pinned upstream since it bundles non-FOSS `@github/copilot` from 4.113.0; depending on it would make `brew install run-kit` itself fail when upstream disables it.
**Rejected**: `depends_on "code-server"` in the formula.
*Introduced by*: 260813-oid2-own-code-server-install

### Command names: `hexokit` real binary, `rk` canonical short name
**Decision**: `hexokit` is the long command name (formula `Formula/hexokit.rb`, class `Hexokit`, real binary `hexokit`, with `rk`, `xk`, `run-kit` symlinks); `rk` is the canonical, permanently-supported short name. Internals (module path, `cmd/xk/`, `RK_*`, socket/session names, build outputs, tarball names) stay `rk`.
**Why**: The Homebrew-core unqualified-install conflict that would otherwise force the short name does not apply — the shll meta-CLI always installs fully qualified. `rk` stays on PATH indefinitely because installed `xk agent setup` hooks embed `/opt/homebrew/bin/rk` and fab-kit skills gate on `command -v rk`.
**Rejected**: Keeping `rk` as the canonical name; dropping the `rk` alias.
*Introduced by*: 260926-tza7-hexokit-formula-release, 260709-gidk-swap-canonical-cli-name-run-kit, 260707-ook7-run-kit-command-alias

### Static Cobra `Use` string, not argv[0]-dynamic
**Decision**: `Use: "hexokit"` + matching `Short` are static strings.
**Why**: help-dump determinism — shll.ai regenerates the help JSON on a schedule and its output must not depend on which name invoked the CLI.
**Rejected**: argv[0]-dynamic `Use`.
*Introduced by*: 260709-gidk-swap-canonical-cli-name-run-kit

### Hexokit-primary keg detection with a legacy `run-kit` keg fallback
**Decision**: `internal/selfpath` recognizes the `hexokit` keg first and the `run-kit` keg as a fallback, each mapping to its own `<prefix>/bin/<keg>` stable symlink; `xk update` targets `sahil87/tap/hexokit`. The `/Cellar/rk/` keg is not recognized.
**Why**: The binary ships only in the `hexokit` formula, so the hexokit keg is what it must recognize. The `run-kit` keg is kept because a binary stranded there by an incomplete brew rename migration would otherwise lose self-update and hand out a version-pinned `RK_BIN`. `/Cellar/rk/` needs nothing: an old binary runs its own old logic and brew's `formula_renames` redirects its upgrade.
**Rejected**: An exclusive `/Cellar/hexokit/` marker — a few lines cheaper, but an unmigrated keg would silently lose self-update.
*Introduced by*: 260926-tza7-hexokit-formula-release, 260709-gidk-swap-canonical-cli-name-run-kit
