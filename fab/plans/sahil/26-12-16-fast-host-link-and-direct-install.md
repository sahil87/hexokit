# Fast Host Linking, Direct Binary Installs & `tmux >= 3.8`

> Plan doc, written 2026-12-16 from a `/fab-discuss` session in `hexokit` (HEAD `4ecdc48d5`).
> Spans **`hexokit`** (`/home/sahil/code/sahil87/hexokit`), **`hexokit-site`**
> (`/home/sahil/code/sahil87/hexokit-site`), **`shll`** (`/home/sahil/code/sahil87/shll`),
> and the six sibling CLI repos (`fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop` under
> `/home/sahil/code/sahil87/`).
>
> **Status (2026-12-16, revised).**
> - **Completed:** `H1` (#1441), `H2` (#1440), `H3` (#1442), `RH1` (`v3.43.4`), `L1` (`hexokit-site` #28 — fast ~5s Tailscale login is LIVE), `T1` (`shll` #136/#137 + `tmux-v3.8a` release).
> - **Next parallel wave:** **`H3.5`** (`hexokit` major-update confirmation popup & `allowMajor` gate → `RH1.5` `v3.44.0`) **in parallel with `S1`** (`shll` Option 2 direct installer + `--allow-major` / session-cycle guard → `RS1`).
> - **Breaking transition:** `H4` (`tmux >= 3.8` floor + `shll update` delegation) MUST ship as **`v4.0.0` (`just release major`)** only *after* `RH1.5` (`v3.44.0`) and `RS1` are live, so no existing user accidentally loses live tmux sessions via a silent one-click update.

---

## Problem

1. **Tailscale login arrives 5–10 minutes too late during host linking.**
   Today `curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>` runs `hexokit.com/install`
   (preflight → Homebrew bootstrap → `brew install shll` → 7 sequential `brew install` calls +
   100+ MB `rk-desktop` download → `shll update`) *before* calling `xk hosts link <fqdn>`. The only
   human-blocked step in the entire flow — signing into Tailscale — happens after the user has
   already walked away, and all the human/ACME wait happens strictly sequentially instead of
   overlapping with toolkit installation.
2. **Homebrew downloads hang and bloat fresh-machine installs.**
   Every toolkit tool (`shll`, `hexokit`, `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop`) is already a
   prebuilt static binary on GitHub Releases, and `rk-desktop` + `code-server` already bypass
   Homebrew. Keeping Homebrew in the critical path causes CDN/API hangs, requires passwordless
   `sudo` + `build-essential` on Linux, runs 7 separate Ruby/brew invocations, unlinks kegs for
   minutes during upgrades, and downloads a 100+ MB Electron AppImage even onto headless Linux VMs.
3. **Run over SSH (`xk hosts bootstrap` + Settings tab) is unnecessary complexity.**
   With fast one-command remote linking (`curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>`),
   the separate SSH bootstrap codepath (`internal/hosts/bootstrap.go`, `POST /api/hosts/connect-ssh`,
   Desktop Shell `connectShellSsh` IPC, and `Run over SSH` UI tab) is no longer needed.
4. **Inconsistent `tmux` minor versions across hosts.**
   HexoKit currently floors `tmux` at `3.4` (`internal/tmux/version.go`), forcing workarounds for
   behavior differences across `3.4`–`3.7`. Standardizing on `tmux >= 3.8` eliminates minor-version
   drift — and requires a managed prebuilt `tmux >= 3.8` binary under direct installs since stock
   Linux distros and macOS do not ship `3.8+`.

---

## Goal

```bash
# 1. Link a brand-new host from Settings -> Hosts -> Link new host:
curl -fsSL https://hexokit.com/link | sh -s -- hk-mac.tail1234.ts.net
#   ~0-4s : thin POSIX wrapper fetches SHA256-verified static `hexokit` binary and execs it
#   ~5s   : Go (`xk hosts link --bootstrap`) prints Tailscale login URL + terminal QR code
#           while running `curl -fsSL https://hexokit.com/install | sh` in a background goroutine
#   done  : once Tailscale + install finish -> starts daemon -> best-effort `xk daemon autostart on`
#           -> registers bidirectionally on peer ONLY after local daemon is healthy

# 2. Direct, Brew-free toolkit install & update (no sudo, no Homebrew CDN stalls, ~10-15s):
curl -fsSL https://hexokit.com/install | sh
shll install    # parallel SHA256-verified GitHub Release downloads + managed tmux >= 3.8 + setup
shll update     # parallel direct upgrades + atomic rename(2) + post-swap hooks + legacy brew cleanup
xk update       # delegates up to `shll update hexokit` (preserving daemon restart / desktop / code-server)
```

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Parallel orchestration runtime | **Go (`xk hosts link --bootstrap`)**, NOT Bash | Avoids brittle Bash `&` jobs, log-tailing loops, signal/trap races, and orphaned child processes; gives `signal.NotifyContext` + `Setpgid` cleanup, fail-fast error propagation, and Go unit tests |
| `hexokit.com/link` vs `hexokit.com/install` | `hexokit.com/link` fetches bare static `hexokit` (when `xk` absent) and `exec`s `xk hosts link --bootstrap "$@"`; **`xk` delegates toolkit install to `https://hexokit.com/install`** | Keeps `https://hexokit.com/install` as the single source of truth for install strategy (Homebrew today → Direct Downloads once `S1` ships) with zero changes to `link` or `xk` when install strategy changes |
| Peer registration timing | Register on `<peer>` **only after the real local daemon is running and healthy** | Prevents the peer's Settings → Hosts UI from displaying a red/unreachable host while installation is still finishing |
| Tailscale login UX | Print **both** the login URL and a **compact UTF-8 terminal QR code** (TTY / non-quiet) | Lets users scan with a phone already signed into Tailscale when linking headless boxes or secondary machines |
| `--auth-key-file` on `link` | **Skip** | Not needed for interactive host linking |
| Run over SSH removal | **Remove completely**: Settings UI tab + `AddSshHostForm`, `POST /api/hosts/connect-ssh`, Desktop Shell `connectShellSsh` IPC, `xk hosts bootstrap` CLI, and `internal/hosts/bootstrap.go` | Simplifies host onboarding to one clean path (`Run on remote machine` + `+ Add host`) |
| Daemon autostart during `link` | Run **`xk daemon autostart on` best-effort** (warn on failure, never fail the link) | Linked remote hosts survive reboots automatically on systemd/launchd machines while still succeeding inside containers without systemd |
| Headless Linux `rk-desktop` | **Skip `rk-desktop` on Linux when `DISPLAY` and `WAYLAND_DISPLAY` are both unset** (unless `--force`) | Avoids downloading and extracting a 100+ MB Electron AppImage onto headless cloud VMs and remote servers |
| `shll` install/update strategy | **Option 2 — Direct GitHub Release downloads** in `shll` (parallel HTTP with retries, SHA256 verification, atomic `rename(2)` swap into `~/.local/share/shll/bin`), replacing Homebrew as primary backend | Eliminates Homebrew CDN hangs, 5–10 min Linuxbrew/CLT bootstraps, Linux `sudo`/`build-essential` prerequisites, and multi-minute brew unlink windows |
| `<tool> update` delegation | **Flip delegation direction:** `shll` owns binary download + atomic swap + optional `PostUpdate` hook (`hexokit update --post-swap`); each sub-tool's `<tool> update` delegates **up** to `shll update <tool>` | Keeps standalone `<tool> update` working after leaving Homebrew while avoiding per-tool download duplication and keeping `hexokit`'s daemon restart / desktop / code-server legs intact |
| `tmux` version policy | **Hard floor `tmux >= 3.8`** — use existing `PATH` `tmux` if `>= 3.8`, otherwise `shll` installs a managed SHA256-verified prebuilt static `tmux >= 3.8` binary into `~/.local/share/shll/bin/tmux` | Eliminates minor-version divergence across hosts; zero `sudo`/apt/Homebrew required even on older Linux distros or fresh macOS |
| Major release & session-cycling warning | **`H4` ships as HexoKit `v4.0.0` (`just release major`)**, preceded by **`H3.5` (`v3.44.0`)** adding an explicit confirmation popup on all UI update triggers + `allowMajor` backend gate, **and** paired with `shll update --allow-major` refusal guard in `S1` | Moving existing hosts onto managed `tmux >= 3.8` requires cycling running tmux servers (losing live sessions). `v3.44.0`'s popup warns users to proceed *only* when ready to cycle all sessions on that computer, while `shll`'s `--allow-major` guard protects users still on `< v3.44.0` from an accidental one-click wipe |

---

## Execution Plan, Dependencies & Parallelism

### Master Table

| ID | Repo | Summary | Depends On | Size | Status / Gate |
|---|---|---|---|---|---|
| **H1** | `hexokit` | Remove Run over SSH completely (UI, `/api/hosts/connect-ssh`, Desktop Shell IPC, `xk hosts bootstrap`, `internal/hosts/bootstrap.go`) | — | M | **DONE** (#1441) |
| **H2** | `hexokit` | Skip `rk-desktop` on headless Linux (`--force` override) + upload `checksums.txt` in `.github/workflows/release.yml` | — | S | **DONE** (#1440) |
| **T1** | `shll` | Add CI workflow building & publishing static/self-contained `tmux >= 3.8` tarballs (`linux/darwin` × `amd64/arm64`) + `checksums.txt` as `tmux-v3.8a` GitHub Release | — | M | **DONE** (`shll` #136/#137, `tmux-v3.8a` released) |
| **H3** | `hexokit` | Standalone `tailnet.Enroll` (no `tmux`/daemon) + terminal QR code + Go-orchestrated `xk hosts link --bootstrap` (delegating to `hexokit.com/install`) + best-effort `xk daemon autostart on` | `H1` | L | **DONE** (#1442) |
| **RH1** | `hexokit` | Cut `hexokit` release (`v3.43.4` with `H1`+`H2`+`H3` + `checksums.txt`) | `H2`, `H3` | S | **DONE** (`v3.43.4`) |
| **L1** | `hexokit-site` | Update `https://hexokit.com/link` to thin SHA256-verified static `hexokit` bootstrapper calling `exec "$xk_bin" hosts link --bootstrap "$@"` | `RH1` | S | **DONE** (`hexokit-site` #28 — fast login LIVE) |
| **H3.5** | `hexokit` | **Major-version update confirmation popup + `allowMajor` gate**: amber/warning major-bump styling on `UpdateChip`, explicit `MajorUpdateConfirmDialog` on all UI update triggers warning that all tmux sessions on the host will cycle, `allowMajor` check in `POST /api/update` forwarding `--allow-major` to `shll update` | — | M | **NEXT (parallel with `S1`)** |
| **RH1.5** | `hexokit` | Cut **`v3.44.0`** minor release so existing `v3.x` users receive the major-version confirmation popup *before* `v4.0.0` ever publishes | `H3.5` | S | **Release gate (minor)** |
| **S1** | `shll` | Option 2 Direct GitHub Release installer/updater (parallel downloads, SHA256 verify, atomic swap, managed `tmux >= 3.8`, `PostUpdate` hook, headless `rk-desktop` skip token, legacy Brew keg cleanup, **`--allow-major` guard + snapshot-before-cycle + detached session cycle**, direct `scripts/install.sh` preserving `main "$@"` anchor, `checksums.txt` in `release.yml`, updated `standards/update.md` + `install-composition.md`) | `T1` *(done)* | XL | **NEXT (parallel with `H3.5`)** |
| **RS1** | `shll` | Cut `shll` release (with `checksums.txt` + new `scripts/install.sh`) and trigger `hexokit-site` deploy so `https://hexokit.com/install` switches to Option 2 | `S1` | S | **Release gate** — **Direct installs LIVE here!** |
| **H4** | `hexokit` | Flip `xk update` to delegate CLI leg up to `shll update hexokit` (preserving `--allow-major` + `--post-swap`) + bump `internal/tmux/version.go` floor `3.4` → `3.8` + author `docs/whats-new/4.0/index.html` | `RH1.5`, `RS1` | M | **Wave 4 (parallel with `U1`–`U6`)** |
| **RH2** | `hexokit` | Cut **`v4.0.0` MAJOR release** (`just release major`) — triggers major-update confirmation popup on `v3.44.0+` and `--allow-major` guard on older `v3.x` | `H4` | S | **Release gate (MAJOR `v4.0.0`)** |
| **U1** | `fab-kit` | Flip `fab-kit update` to delegate up to `shll update fab-kit` (keep `/Cellar/` brew fallback when `shll` absent) + include `brew-*.tar.gz` in release checksums | `RS1` | S | **Wave 4 (parallel)** |
| **U2** | `gig` | Flip `gig update` to delegate up to `shll update gig` + upload `checksums.txt` in `release.yml` | `RS1` | S | **Wave 4 (parallel)** |
| **U3** | `wt` | Flip `wt update` to delegate up to `shll update wt` + upload `checksums.txt` in `release.yml` | `RS1` | S | **Wave 4 (parallel)** |
| **U4** | `idea` | Flip `idea update` to delegate up to `shll update idea` + upload `checksums.txt` in `release.yml` | `RS1` | S | **Wave 4 (parallel)** |
| **U5** | `tu` | Flip `tu update` to delegate up to `shll update tu` + upload `checksums.txt` in `release.yml` | `RS1` | S | **Wave 4 (parallel)** |
| **U6** | `hop` | Flip `hop update` to delegate up to `shll update hop` + upload `checksums.txt` in `release.yml` | `RS1` | S | **Wave 4 (parallel)** |

### Dependency Graph

```
COMPLETED                                             NEXT WAVE (parallel)                         RELEASE        WAVE 4 (7 repos in parallel!)
─────────                                             ────────────────────                         ───────        ─────────────────────────────
[H1 ✓] ─▶ [H3 ✓] ─▶ [RH1 v3.43.4 ✓] ─▶ [L1 ✓]        [H3.5: major-update popup & allowMajor] ──▶ [RH1.5 v3.44.0] ──┐
[H2 ✓] ──────────────┘                                                                                             ├──▶ [H4: xk update + tmux 3.8 + 4.0 whats-new] ─▶ [RH2: v4.0.0 MAJOR]
                                                                                                                   │
[T1 tmux-v3.8a ✓] ──────────────────────────────────▶ [S1: shll Option 2 + --allow-major guard] ──▶ [RS1] ─────────┴──▶ [U1..U6: 6 sub-tools update delegation]
```

### Parallelism & Shared-File Notes for Operator

- **Completed (`H1`, `H2`, `H3`, `RH1`, `L1`, `T1`)**: Do not re-run.
- **Next parallel wave (`H3.5` + `S1`)**: Completely independent repos (`hexokit` vs `shll`) — dispatch simultaneously right now!
- **Strict ordering gate before `v4.0.0`**: `RH1.5` (`v3.44.0` minor release) and `RS1` (`shll` release with `--allow-major` guard) **MUST both be published before `RH2` (`v4.0.0` major release)** so no existing user hits an unguarded major update.
- **Wave 4 (`H4` + `U1`–`U6`)**: Seven independent repos, zero cross-dependencies — fan out in one parallel wave once `RS1` (and `RH1.5` for `H4`) are published. `RH2` (`just release major`) cuts **`v4.0.0`** immediately after `H4` merges.

---

## Step Specifications (Operator-Ready)

### H1 — `hexokit`: Remove Run over SSH & `xk hosts bootstrap`

**Target repo:** `/home/sahil/code/sahil87/hexokit`
**Proposed change slug:** `remove-ssh-host-bootstrap`

1. **Backend (`app/backend/`):**
   - Delete `app/backend/internal/hosts/bootstrap.go` and `app/backend/internal/hosts/bootstrap_test.go`.
   - Remove `hostsBootstrapCmd`, `hostsBootstrapFn`, `runHostsBootstrap`, `hostsBootstrapJSONResult`, and `bootstrap` references from `hostsCmd.Long` / `Example` in `app/backend/cmd/xk/hosts.go` and its tests in `hosts_test.go`.
   - Remove `POST /api/hosts/connect-ssh` route from `app/backend/api/router.go`, handler from `app/backend/api/hosts.go`, and tests from `app/backend/api/hosts_test.go`.
   - Check `cmd/xk/help_dump_test.go` or any CLI/skill docs referencing `hosts bootstrap` and update cleanly.
2. **Desktop Shell (`app/desktop/`):**
   - Remove `connectShellSsh` / `onShellSshProgress` IPC handlers and preload bindings from `app/desktop/src/main.ts` and `app/desktop/src/preload.ts`.
   - Delete `app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts` (or remove SSH-bootstrap assertions if it tests other things — inspect first).
3. **Frontend (`app/frontend/`):**
   - In `app/frontend/src/components/settings-remote-other-hosts.tsx`:
     - Remove `AddSshHostForm`, `SshProgressLine`, `PROGRESS_URL_PATTERN`, `LOCK_COMMAND_PATTERN`, `canAddViaSsh` prop, and the `Run on remote machine` / `Run over SSH` tab strip from `LinkHostPanel`.
     - `LinkHostPanel` renders the `Run on remote machine` flow directly (either the `New machine` | `Already installed` command box when `linkTargetCanonicalUrl !== ""`, or the Built-in Tailscale gate when empty).
   - Remove `connectSshHost` from `app/frontend/src/api/client.ts` (+ `client.test.ts`), and `connectShellSsh` / `onShellSshProgress` wrappers from `app/frontend/src/lib/shell.ts` (+ `shell.test.ts`).
   - Remove `canAddViaSsh` plumbing from `app/frontend/src/components/settings-remote-panel.tsx`.
   - Delete `app/frontend/tests/e2e/settings-remote-ssh.spec.ts` and `app/frontend/tests/demo/ssh-tailscale-handoff.demo.ts`; update `settings-remote-panel.test.tsx` and `settings-remote.spec.ts`.
4. **Verification & PR evidence:**
   - `just lint`, `just test-backend`, `just test-frontend`, `just test-e2e "settings-remote"`, desktop compile/tests, `just build`.
   - `just demo` Before/After showing Settings → Hosts → `Link new host` opening the command panel directly without the SSH tab (desktop + mobile) + shell recording if `app/desktop/src/` touched.
   - Hydrate `docs/memory/hexokit/hosts.md`, `api-and-sockets.md`, `desktop-shell.md`, `ui/dialogs-and-state.md`.

---

### H2 — `hexokit`: Headless Linux `rk-desktop` Skip + Release `checksums.txt`

**Target repo:** `/home/sahil/code/sahil87/hexokit`
**Proposed change slug:** `headless-desktop-skip-and-checksums`

1. **Headless Linux detection in `app/backend/cmd/xk/desktop.go`:**
   - Add a testable seam `desktopHasDisplayFn = defaultDesktopHasDisplay`:
     - On `darwin`: always `true`.
     - On `linux`: `true` when `os.Getenv("DISPLAY") != ""` or `os.Getenv("WAYLAND_DISPLAY") != ""` or `os.Getenv("XDG_CURRENT_DESKTOP") != ""`.
   - Define a stable, documented refusal sentinel constant (e.g., `errDesktopHeadlessLinux = fmt.Errorf("xk desktop requires a graphical display on Linux (no DISPLAY or WAYLAND_DISPLAY set; pass --force to install anyway)")`).
   - On `xk desktop install`: add `--force` bool flag. When `!force && desktopGOOS == "linux" && !desktopHasDisplayFn()`, return `errDesktopHeadlessLinux` (exit 1) **without** making network requests.
   - On `xk desktop status`: when `desktopGOOS == "linux" && !desktopHasDisplayFn()` and desktop is **not** already installed, exit 1 with `errDesktopHeadlessLinux` (so `shll`'s `delegatedInstallState` probe classifies it as `installRefused` and skips cleanly with a note!). If an existing desktop install *is* already present on disk, `status` still reports its installed version normally.
   - Add unit tests in `app/backend/cmd/xk/desktop_test.go` covering headless Linux skip, `--force` override, Linux with `DISPLAY` / `WAYLAND_DISPLAY`, and macOS unchanged.
2. **Release `checksums.txt` in `.github/workflows/release.yml`:**
   - Right after the `Cross-compile` loop builds the 4 `dist/hexokit-{os}-{arch}.tar.gz` tarballs, generate `dist/checksums.txt`:
     ```bash
     (cd dist && sha256sum hexokit-*.tar.gz > checksums.txt)
     ```
   - Add `dist/checksums.txt` to `softprops/action-gh-release` `files:` alongside `dist/*.tar.gz`.
3. **Verification:**
   - `just lint`, `just test-backend`, `just build`.
   - CLI demo transcript (`just demo`) if `xk desktop` output changes.
   - Hydrate `docs/memory/hexokit/build-and-release.md` and `docs/memory/hexokit/desktop-shell.md`.

---

### H3 — `hexokit`: Standalone Tailscale Enroll, Terminal QR, Go `xk hosts link --bootstrap` & Best-Effort Autostart

**Target repo:** `/home/sahil/code/sahil87/hexokit` (after `H1` merges)
**Proposed change slug:** `fast-hosts-link-bootstrap-qr`

1. **Terminal QR code renderer (`app/backend/internal/termqr/`):**
   - Pure Go, compact UTF-8 half-block QR renderer (uses `▀`, `▄`, `█`, ` ` — 2 vertical QR modules per terminal row so a Tailscale login URL renders in ~15–19 lines instead of 35+).
   - Use a small, zero-CGO Go QR encoder library (e.g. `rsc.io/qr` or `skip2/go-qrcode`) wrapped in a pure helper `RenderUTF8(url string) string` with unit tests verifying non-empty output, quiet zone, and deterministic line widths.
   - Render QR code in stderr progress whenever `pollTailscaleReady` or standalone `Enroll` prints a new `st.AuthURL` **and** stderr is a TTY (check via seam `isStderrTTYFn`, always suppressed under `--quiet` and non-TTY streams so machine/log parsers stay clean).
2. **Standalone `tailnet.Enroll` (`app/backend/internal/tailnet/enroll.go`):**
   - Runs embedded `tsnet.Server` directly in-process using the **real** `apphome.TailnetDir()` (`0700`) and `DefaultHostnameFrom(cfg.InstanceName, osHostname)` — **no `tmux`, no daemon, no HTTP server required**.
   - Reuses the exact same `Backend` interface / `tsnetBackend` state machine:
     - Starts `tsnet.Server`, watches bus / status for `NeedsLogin` (calls `onProgress` with `AuthURL`), `NeedsMachineAuth`, `TailnetLock`, `WaitingCert` (`EnsureCert` with `defaultCertTimeout`), until `StateReady` (producing `https://<fqdn>`).
     - Respects `ctx` cancellation cleanly (stops `tsnet.Server` on cancel).
     - Once `StateReady`, **closes `tsnet.Server` cleanly** before returning (so `<state>/tsnet` lock is completely released before any daemon ever starts!), and persists `tailscale.enabled: true` into `~/.config/hexokit/config.yaml` via `settings.Patch` (under the settings lock, Constitution II).
   - Also short-circuits gracefully if `<state>/tsnet` is already enrolled and reaches `StateReady` without needing interactive login.
   - Unit tests with fake `Backend` covering: interactive login URL emission, Tailnet Lock / approval notes, cert readiness, context cancellation cleanup, and error propagation.
3. **Go-orchestrated `xk hosts link --bootstrap` (`app/backend/cmd/xk/hosts_link_bootstrap.go` + `hosts.go`):**
   - Add hidden/documented `--bootstrap` flag (and `--install-url` hidden test seam defaulting to `https://hexokit.com/install`) on `xk hosts link <peer>`.
   - **Pre-flight validation first:** normalize `<peer>` via `hosts.NormalizePeerOrigin`, validate `--name`, `--timeout > 0` before spawning anything.
   - **Signal & process-group safety:** wrap `ctx` with `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`. Launch the background install command (`sh -c 'curl -fsSL "$1" | sh' -- <install-url>`, or fetch body in Go HTTP client and pipe to `exec.CommandContext(installCtx, "sh")` — **prefer fetching the script in Go via `http.Client` and piping to `sh` via `cmd.Stdin`!** Zero shell string interpolation, Constitution I compliant, testable with `httptest`!) with `SysProcAttr{Setpgid: true}` and custom `cmd.Cancel` sending `SIGTERM` to `-pgid` (+ `WaitDelay: 5s`), redirecting both stdout & stderr to a temp log file (e.g., `os.CreateTemp("", "hexokit-install-*.log")`).
   - **Parallel execution:**
     - **Goroutine A (background install):** downloads install script via Go `http.Client`, runs `sh` writing to the log file, closes `installDone` channel and records `installErr`.
     - **Goroutine B (foreground enrollment):** runs `tailnet.Enroll(enrollCtx, ...)` streaming login URL + terminal QR code + approval/cert status to `sink.Notef` (~5s from command start!).
     - **Fail-fast `select`:** while waiting for `Enroll`, if `installDone` closes with `installErr != nil`, immediately cancel `enrollCtx`, print the last ~20 lines of the install log to stderr, and return a clear error (so a fast preflight failure like missing sudo aborts immediately instead of letting the user sign in to a dead install).
   - **Join & stream tail:** once `Enroll` returns `StateReady`:
     - Print `✓ Tailscale ready (<canonicalURL>).`
     - If `installDone` is not yet closed, print `Finishing HexoKit toolkit install…` and stream the log file live from byte 0 (or from current offset, showing phase lines) until `installDone` closes.
     - If `installErr != nil`, dump the log tail and return the error.
   - **Hand off to the newly installed `xk` binary:**
     - Resolve installed `xk` across `~/.local/share/shll/bin`, `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `/home/linuxbrew/.linuxbrew/bin`, and `PATH` (refusing to resolve back to the temp bootstrap binary!).
     - Start the daemon via `<installed-xk> daemon start --if-not-running` (reusing `hostsLinkDaemonStartFn` seam).
     - Wait for local `/api/health` + `StateReady` on the real daemon (fast — enrollment & cert are already cached on disk!).
     - Run best-effort autostart: `<installed-xk> daemon autostart on` — on failure, print a non-fatal warning (`Note: could not enable daemon autostart (<err>); run 'xk daemon autostart on' manually if needed.`) and continue.
     - **Only now** (once local daemon is healthy and `StateReady`), call local `POST /api/hosts/link` for bidirectional peer registration!
     - Remove the temp bootstrap binary/dir if invoked from a temp path (or let caller clean up; clean up temp log file on success, keep path printed on failure).
4. **Best-effort autostart on standard (non-`--bootstrap`) `xk hosts link`:**
   - After starting the daemon and confirming Tailscale readiness in `runHostsLink`, also attempt best-effort `autostart` (`autostartBackendFn` → `Status()` check; if off, call `Enable` / `daemon autostart on`, warning without failing on unsupported/container hosts). Gate behind a package seam `hostsLinkAutostartFn` so tests stay isolated from systemd/launchd!
5. **Verification:**
   - Unit tests for: `termqr`, `tailnet.Enroll`, `hosts_link_bootstrap` (background fails early → cancels enroll; enroll finishes first → tails install log → starts installed binary → autostart best-effort → registers peer; install finishes first → waits for enroll → completes; `Ctrl-C` cancels both cleanly).
   - `just lint`, `just test-backend-race`, `just build`, CLI demo transcript (`just demo`).
   - Hydrate `docs/memory/hexokit/hosts.md` and `docs/memory/hexokit/tailscale.md`.

---

### RH1 — Release Gate: `hexokit`

- Run `just release patch` (or `minor`) on `hexokit/main` after `H1`, `H2`, `H3` merge.
- Verify GitHub Release publishes all 4 `hexokit-{os}-{arch}.tar.gz` tarballs **and** `checksums.txt`.

---

### L1 — `hexokit-site`: Fast Thin `https://hexokit.com/link` Script

**Target repo:** `/home/sahil/code/sahil87/hexokit-site` (depends on `RH1`)

1. Update `sites/astro-starlight-terminal1/public/link`:
   - Keep everything inside `main() { ... }; main "$@"` (truncated-download guard).
   - Prepend standard user + brew bin paths to `PATH`: `"$HOME/.local/share/shll/bin:$HOME/.local/bin:$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin"`.
   - If `command -v xk >/dev/null 2>&1`: immediately `exec xk hosts link "$@"`.
   - Otherwise:
     - Map `uname -s` (`Darwin` → `darwin`, `Linux` → `linux`) and `uname -m` (`x86_64|amd64` → `amd64`, `arm64|aarch64` → `arm64`), failing cleanly on unsupported OS/arch.
     - Create `tmp=$(mktemp -d)` with cleanup trap (note: `exec` replaces the shell, so pass the temp dir path via env e.g. `HEXOKIT_BOOTSTRAP_TMP="$tmp"` for `xk hosts link --bootstrap` to remove on exit!).
     - Download `hexokit-${os}-${arch}.tar.gz` and `checksums.txt` from `https://github.com/sahil87/hexokit/releases/latest/download/`.
     - Verify SHA256 using `sha256sum` or `shasum -a 256` (fail closed on mismatch or missing tool).
     - Extract `hexokit` into `"$tmp"` and `exec "$tmp/hexokit" hosts link --bootstrap "$@"`.
   - **Never hardcodes Homebrew or `shll`** — `xk hosts link --bootstrap` delegates full installation to `https://hexokit.com/install`.
2. Add/update unit tests in `hexokit-site` (POSIX sh syntax check `sh -n`, checksum mismatch rejection, already-installed `xk` fast path, missing args exit 2).
3. Merge and verify `https://hexokit.com/link` deploys cleanly.

---

### H3.5 — `hexokit`: Major-Version Update Confirmation Popup & `allowMajor` Gate

**Target repo:** `/home/sahil/code/sahil87/hexokit` (runs immediately in parallel with `S1`)
**Proposed change slug:** `major-update-confirm-dialog`

1. **Major-version detection helper (`app/backend/internal/updatecheck/` + `app/frontend/src/lib/palette/update.ts`):**
   - Backend (`updatecheck.go`): export `IsMajorIncrease(installed, latest string) bool` using `parseMajorMinor` (`lMaj > iMaj`) and `HasSelfMajorIncrease(tools []ToolVerdict) bool` (true when any `isSelfTool(t.Tool)` row has `IsMajorIncrease(t.Current, t.Latest)`).
   - Frontend (`lib/palette/update.ts`): pure exported helper `isMajorIncrease(current: string, latest: string): boolean` + `findMajorHexokitUpdate(tools: UpdateTool[]): { current: string; latest: string } | null` matching `SELF_TOOL_NAMES` (`hexokit`, `rk`, `run-kit`).
   - Expose `majorHexokitUpdate` (and `isMajorUpdate: boolean`) from `useUpdateNotification()` (`contexts/session-context.tsx`) derived over the effective `tools` feed — zero new SSE fields required since `current` and `latest` already ride every `UpdateTool` row!
2. **Backend API gate (`app/backend/api/update.go`):**
   - Extend `updateRequest` with additive `AllowMajor bool \`json:"allowMajor"\``.
   - In `handleUpdate`: when `hexokit` has a pending major increase (`updatecheck.HasSelfMajorIncrease(...)`) and `!req.AllowMajor`:
     - Reject with `409 Conflict` and a clear JSON error: `"HexoKit v<latest> is a major release that requires cycling all tmux sessions on this host — confirm the major-update dialog (or pass allowMajor: true) only when ready."`
   - When `req.AllowMajor` is `true` and spawning `shll update`: pass `--allow-major` in the `shll update` argv (`shll update --allow-major <matched...>` or `shll update --allow-major` for force). When `shll` is absent and spawning `rk update`, pass `--allow-major` if needed or proceed on confirmed self-update.
   - Unit tests in `app/backend/api/update_test.go` covering: minor/patch unchanged (`allowMajor: false` succeeds), major bump without `allowMajor` returns `409`, major bump with `allowMajor: true` forwards `--allow-major` to `shll update`.
3. **Frontend client & context (`app/frontend/src/api/client.ts`, `contexts/session-context.tsx`):**
   - Extend `triggerUpdate(opts?: { allowMajor?: boolean })` and `triggerForceUpdate(opts?: { allowMajor?: boolean })` to include `allowMajor: true` in the `POST /api/update` body when passed.
   - Thread `allowMajor` through `updateNow` / `forceUpdateNow` on `SessionContext`.
4. **Explicit `MajorUpdateConfirmDialog` & warning chip (`app/frontend/src/components/major-update-dialog.tsx`, `hooks/use-update-click.ts`, `components/top-bar.tsx`, `components/top-bar-overflow-menu.tsx`, `hooks/use-global-palette-actions.ts`, `hooks/use-update-check.ts`):**
   - **Warning styling on `UpdateChip`:** when `isMajorUpdate` is true, style the chip with `border-signal-yellow text-signal-yellow` (amber warning instead of green) and label `⬆ v{latest} (major)` (or `⬆ updates (N) · major` for multi-tool sets containing a major HexoKit jump) with tooltip naming the major transition and session-cycling warning.
   - **Single shared modal (`MajorUpdateConfirmDialog`) mounted once at the layout level** (via a small context/callback or `useUpdateClick` state, registering with `useOverlayPresence` so native web-tile guests hide cleanly behind it in Desktop Shell!):
     - **Every UI update entry point** routes through this confirmation whenever `majorHexokitUpdate !== null`:
       1. Top-bar `UpdateChip` click
       2. Overflow-menu version row update click
       3. Command palette `HexoKit: Update Now` (`use-global-palette-actions.ts`)
       4. Check-updates result toast `"Update Now"` action (`use-update-check.ts`)
     - Dialog content (clear, unmissable):
       - Title: `Major update: HexoKit v{current} → v{latest}`
       - Body:
         - *"This major release requires `tmux >= 3.8` and **will cycle all running tmux sessions and agents on this computer**."*
         - *"HexoKit will snapshot your workspaces first so you can restore windows afterwards, but all live terminal processes and active agent runs on this host will stop."*
         - *"Only continue when you are ready to cycle every session on this computer."*
       - Actions: **`Cancel`** (initial focus, Escape dismisses) and **`Cycle sessions & update to v{latest}`** (explicit warning/danger button that calls `updateNow({ allowMajor: true })` / `forceUpdateNow({ allowMajor: true })`).
     - Non-major updates (`major(latest) == major(current)`) keep their exact existing one-click behavior with zero extra clicks!
5. **Verification & PR evidence:**
   - Backend unit tests (`updatecheck_test.go`, `update_test.go`), frontend unit tests (`palette/update.test.ts`, `top-bar.update-chip.test.tsx`, `major-update-dialog.test.tsx`), Playwright e2e test verifying the amber major chip + modal intercept + cancel + confirmed `allowMajor: true` POST (with Proves/Steps JSDoc comments per Constitution).
   - `just demo` Before/After recording (desktop + mobile) showing clicking the major update chip opens the confirmation popup instead of firing immediately.
   - `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e`, `just build`.
   - Hydrate `docs/memory/hexokit/ui/updates-and-notifications.md` and `docs/memory/hexokit/api-and-sockets.md`.

---

### RH1.5 — Release Gate: `hexokit` `v3.44.0` (Minor Release — Pre-Requisite for `v4.0.0`)

- Run `just release minor` on `hexokit/main` after `H3.5` merges → publishes **`v3.44.0`**.
- **Must ship before `RH2` (`v4.0.0`)** so existing `v3.x` users upgrade cleanly to `v3.44.0` first and have the major-update confirmation modal live in their browser/Desktop Shell when `v4.0.0` arrives.

---

### T1 — `shll`: Static / Self-Contained `tmux >= 3.8` Build & Release Workflow *(DONE)*

**Target repo:** `/home/sahil/code/sahil87/shll` (Wave 1 — parallel with `H1`/`H2`)

1. Add `.github/workflows/tmux-build.yml` (`workflow_dispatch` with `tmux_version` input defaulting to `3.8a`):
   - Matrix of 4 native builds (no fragile cross-CGO):
     - `linux-amd64` (`ubuntu-latest`, Alpine/musl container compiling `libevent`, `ncurses` + terminfo fallback, `utf8proc`, `tmux` with `--enable-static` → verify `ldd` reports `not a dynamic executable` and `./tmux -V` prints `tmux 3.8a`).
     - `linux-arm64` (`ubuntu-24.04-arm`, same static musl build).
     - `darwin-arm64` (`macos-14` / arm64, linking `.a` archives of `libevent` + `ncurses` + `utf8proc` so `otool -L` depends only on macOS system `/usr/lib/libSystem.B.dylib`, ad-hoc `codesign --force --sign -`).
     - `darwin-amd64` (`macos-13` / intel, or `macos-15-intel` / universal, same static `.a` link + ad-hoc codesign).
   - Package each as `tmux-{version}-{os}-{arch}.tar.gz` containing `tmux` (plus minimal terminfo dir if needed for bare containers without `/usr/share/terminfo` — verify `tmux -V` and `tmux new-session -d` work on a clean Debian/Alpine container!).
   - Generate `checksums.txt` (`sha256sum tmux-*.tar.gz > checksums.txt`) and publish as GitHub Release tagged `tmux-v{version}` (e.g., `tmux-v3.8a`) in `sahil87/shll` with `prerelease: false` and **`make_latest: false`** (critical! Never let a `tmux-v*` release hijack `sahil87/shll`'s `releases/latest` pointer for `shll`!).
2. Run workflow once after merge and verify all 4 tarballs + `checksums.txt` on `tmux-v3.8a` release, plus confirm `sahil87/shll/releases/latest` still points at `shll`'s latest release!

---

### S1 — `shll`: Option 2 Direct GitHub Release Installer/Updater + Managed `tmux >= 3.8`

**Target repo:** `/home/sahil/code/sahil87/shll` (depends on `T1` release for integration)
**Proposed change slug:** `direct-github-release-installer`

#### 1. Managed Install Layout (zero Homebrew, zero `sudo`)
- Root: `${XDG_DATA_HOME:-$HOME/.local/share}/shll` (overrideable via `SHLL_HOME` for tests):
  - `bin/` — user-facing entrypoints on `PATH` (prepended by `shll shell-init` and `install.sh` rc line).
  - `libexec/<tool>/<version>/` — extracted release directory per tool version (needed for multi-file bundles like `tu`!).
  - `libexec/<tool>/current` — relative symlink flipped atomically (`symlink` + `rename(2)`), with old version pruned after swap (keeping previous version or cleaning up cleanly).
  - `bin/<cmd>` → symlink to `../libexec/<tool>/current/<bin>` (atomic `rename(2)` swap = **< 1 ms**, zero dangling-path upgrade window!).
- **Exact Roster Packaging Table** (verified against every repo's `.github/formula-template.rb`):

  | Roster Tool | Repo | Release Tarball Pattern | Binaries / Layout | Symlinks in `bin/` | Post-Swap Hook |
  |---|---|---|---|---|---|
  | `shll` (self) | `sahil87/shll` | `shll-{os}-{arch}.tar.gz` | `shll` | `shll` | — |
  | `hexokit` | `sahil87/hexokit` | `hexokit-{os}-{arch}.tar.gz` | `hexokit` | `hexokit`, `xk`, `rk`, `run-kit` | `hexokit update --post-swap` *(fallback: `hexokit daemon restart --if-running` if `--post-swap` unsupported)* |
  | `rk-desktop` | `sahil87/hexokit` | *(delegated)* | `xk desktop install` / `update` | *(managed by `xk desktop`)* | — |
  | `fab-kit` | `sahil87/fab-kit` | `brew-{os}-{arch}.tar.gz` | `fab`, `fab-kit` | `fab`, `fab-kit` | — |
  | `gig` | `sahil87/gig` | `gig-{os}-{arch}.tar.gz` | `gig` | `gig` | — |
  | `wt` | `sahil87/wt` | `wt-{os}-{arch}.tar.gz` | `wt` | `wt` | — |
  | `idea` | `sahil87/idea` | `idea-{os}-{arch}.tar.gz` | `idea` | `idea` | — |
  | `tu` | `sahil87/tu` | `tu-go-{os}-{arch}.tar.gz` | `tu`, `vendor/`, `tu.default.conf` (all in `libexec/tu/<ver>/`) | `tu` → `../libexec/tu/current/tu` | — |
  | `hop` | `sahil87/hop` | `hop-{os}-{arch}.tar.gz` | `hop` | `hop` | — |

#### 2. Download, Verification & Concurrency Engine (`src/internal/releases/`)
- Query GitHub Releases latest API (`https://api.github.com/repos/sahil87/<repo>/releases/latest`, honoring `GITHUB_TOKEN` / `GH_TOKEN` if present to avoid unauthenticated rate limits, and falling back cleanly to `https://hexokit.com/versions.json` + `https://github.com/sahil87/<repo>/releases/download/v<ver>/...` if GitHub API is rate-limited!).
- **Strict SHA256 verification:** check GitHub Release asset `digest` (`sha256:<hex>`) first, or `checksums.txt` asset when using the `versions.json` fallback; **fail closed** on mismatch or missing digest.
- **Bounded retries:** HTTP client with per-request connect/header timeout (30s) + body read timeout (5m) + 3 retries with exponential backoff on 5xx / transient network errors (no indefinite CDN hangs!).
- **Parallelism:** download and verify all target tools concurrently (bounded worker pool, e.g. concurrency 4) with clean progress reporting, then perform atomic swaps cleanly.

#### 3. Managed `tmux >= 3.8` Provisioning
- Probe `tmux -V` on `PATH` (excluding `~/.local/share/shll/bin/tmux` when checking system tmux, or checking existing managed tmux version too).
- If any `tmux` on `PATH` is already `>= 3.8`: reuse it (no download).
- Otherwise: fetch `tmux-3.8a-{os}-{arch}.tar.gz` from `sahil87/shll` release `tmux-v3.8a`, verify SHA256 against `checksums.txt` / asset digest, install atomically into `libexec/tmux/3.8a/` + `bin/tmux`.
- Surface `tmux` version & source (system vs shll-managed) in `shll doctor`.

#### 4. Headless Linux `rk-desktop` Skip
- Extend `isRkDesktopRefusal` in `src/cmd/shll/tools.go` to also recognize `H2`'s headless Linux refusal token (`"requires a graphical display on Linux"`), so `shll install` and `shll update` skip `rk-desktop` cleanly with a note on headless Linux VMs!

#### 5. `shll install`, `shll update`, `shll uninstall` & Legacy Homebrew Cleanup
- **`shll install`**:
  - Ensures `tmux >= 3.8`, downloads & installs every absent roster tool in parallel, runs delegated `rk-desktop` (if graphical), runs `shll setup shell` + `shll setup agent --yes`.
  - No `brew` prerequisite at all!
- **`shll update [tool...]`**:
  - Works with no args (whole roster + `shll` self) or named targets (e.g. `shll update hexokit`, called by sub-tool delegation!).
  - Single parallel pass: upgrades outdated tools + installs missing ones (when whole roster), atomically swaps binaries, runs `PostUpdate` hook (`hexokit update --post-swap` or fallback `hexokit daemon restart --if-running`), runs `rk-desktop` update (if installed), refreshes placed agent skills.
  - **Major-version & tmux session-cycling guard (`--allow-major` flag):**
    - Add `--allow-major` bool flag on `shll update`.
    - Before swapping `hexokit` across a **major version boundary** (`major(latest) > major(installed)`, e.g. `3.x → 4.x`) **OR** before installing managed `tmux 3.8+` while any live tmux server on the host is running `< 3.8`:
      - If `--allow-major` is **NOT** passed: **refuse without mutating `hexokit` or `tmux`** (exit non-zero with a clear, prompt-free message on stderr — conforming to `standards/update.md`'s no-interactive-prompt rule: *"HexoKit v4.0.0 is a major release requiring tmux >= 3.8 and will cycle all running tmux sessions on this computer. Run `shll update --allow-major` (or confirm the major-update prompt in HexoKit) only when you are ready to cycle all sessions."*). Note: on a brand-new machine with no existing `hexokit` and no running tmux servers (`shll install` / fresh `hexokit.com/install`), the guard does NOT trigger.
      - If `--allow-major` **IS** passed:
        1. Best-effort pre-cycle snapshot: if `xk` is installed and daemon is running, trigger a fresh layout snapshot (`xk mux snapshot` / clean `xk daemon stop` or snapshot flush) so recovery offers are saved on disk.
        2. Download & atomically swap managed `tmux >= 3.8` (if system tmux `< 3.8`) and all target binaries into `~/.local/share/shll/bin`.
        3. **Detached session cycle:** if live `< 3.8` tmux servers exist (including `rk-daemon`, which may host the very `rk-jobs` pane running `shll update`!), spawn a **detached** (`SysProcAttr{Setsid: true}`) helper step that waits briefly, cleanly stops old `< 3.8` tmux servers / restarts `rk-daemon` on the new `tmux >= 3.8` + new `hexokit` binary so killing the old `rk-daemon` never terminates the upgrade mid-flight!
  - **Legacy Homebrew migration:** when `brew` is present and `brew list --versions sahil87/tap/<tool>` finds a legacy tap formula for a tool now installed into `shll/bin`, uninstall the legacy Homebrew tap formula (`brew uninstall --ignore-dependencies sahil87/tap/<tool>`) — printing a clear migration note — so stale `/opt/homebrew/bin/<tool>` symlinks never shadow `~/.local/share/shll/bin/<tool>`!
- **`shll uninstall`**: removes managed `libexec/` + `bin/` entries (and legacy brew formulas if any remain).
- **`shll shell-init <shell>`**: prepends `~/.local/share/shll/bin` to `PATH` (idempotently, before any tool init blocks, and keeping `rk tmux guard` ahead of `shll/bin` so the tmux-guard shim remains first on `PATH` — preserve the `rk doctor` tmux-guard ordering invariant!).

#### 6. Direct `scripts/install.sh` (`https://hexokit.com/install` & `https://shll.ai/install`)
- Replace the 550-line Homebrew/apt/sudo/CLT bootstrapper with a clean ~90-line POSIX `sh` script:
  - Preflight: check `curl` and `tar` only (zero `sudo`, zero `git`, zero `build-essential`, zero Homebrew!).
  - Detect `os`/`arch`, download `shll-{os}-{arch}.tar.gz` + `checksums.txt` from `https://github.com/sahil87/shll/releases/latest/download/`, verify SHA256 (`sha256sum` or `shasum -a 256`), install into `${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin/shll`.
  - Add `export PATH="${XDG_DATA_HOME:-$HOME/.local/share}/shll/bin:$PATH"` to current process `PATH` (and let `shll setup shell` persist it in the user's rc file — making sure the rc line works on fresh shells before `shll shell-init` runs!).
  - Run ONE unified converge step: `exec "$SHLL_BIN" update` (or `install` when fresh — since `shll update` installs missing + upgrades outdated + runs setup, one pass handles both fresh installs and re-runs with zero redundant double work!).
  - **CRITICAL INVARIANT:** Keep `main "$@"` verbatim as the **last non-empty line** of `scripts/install.sh` so `hexokit-site`'s `scripts/check-install.mjs` deploy guard passes unchanged!
- Update `shll`'s `.github/workflows/release.yml` to also upload `checksums.txt` alongside `shll-{os}-{arch}.tar.gz`.
- Update `src/cmd/shll/standards/update.md` and `src/cmd/shll/standards/install-composition.md` to document Option 2 (direct release installs, flipped `<tool> update` → `shll update <tool>` delegation, `PostUpdate` hooks, managed `tmux >= 3.8`).

---

### RS1 — Release Gate: `shll` + `hexokit-site` Deploy

- Tag & release `shll` with `S1` (confirming `shll-{os}-{arch}.tar.gz` + `checksums.txt` on GitHub Releases).
- Trigger `hexokit-site` deploy workflow (which pulls `shll/scripts/install.sh` → `https://hexokit.com/install` and runs `check-install.mjs`).
- Smoke-test `curl -fsSL https://hexokit.com/install | sh` and `curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>` end-to-end on a clean Linux container (no Homebrew, no `sudo`, no `tmux`) and macOS!

---

### H4 — `hexokit`: Delegate `xk update` to `shll` + `--post-swap` Hook + `tmux >= 3.8` Floor + `4.0` What's New

**Target repo:** `/home/sahil/code/sahil87/hexokit` (depends on `RH1.5` and `RS1`)
**Proposed change slug:** `shll-update-delegate-and-tmux-38`

1. **`xk update` (`app/backend/cmd/xk/upgrade.go` + `internal/selfpath/`):**
   - Add hidden flag `--post-swap` on `updateCmd`: skips the CLI binary-download leg and runs ONLY the post-swap side effects on the current (newly swapped) binary:
     1. Hook-launcher symlink check/repoint (`repointLauncherAfterUpgrade` — fast no-op when stable path is `shll/bin/hexokit`).
     2. `daemon.Restart` (if daemon is currently running, using the resolved binary path).
     3. Desktop leg (`runUpdateDesktopLeg`, skipped on headless Linux / when not installed).
     4. Code-server leg (`runUpdateCodeServerLeg`, best-effort).
   - Add `--allow-major` bool flag on `updateCmd` and forward it when delegating to `shll update hexokit`.
   - For normal `xk update` (without `--post-swap`):
     - If `shll` is found on `PATH` and this binary is shll-managed (or under `~/.local/share/shll/`): exec/delegate to `shll update hexokit` (passing `--quiet` and `--allow-major` if set; `shll` handles downloading, swapping, and invoking `hexokit update --post-swap`!).
     - Else if `selfpath.IsBrewInstalled(resolved)`: keep existing Homebrew fallback (or if `shll` is on `PATH`, let `shll update hexokit` migrate off Homebrew cleanly!).
     - Else (dev build / `just build`): print manual-update guidance as today.
   - Keep `--skip-brew-update` accepted as a no-op flag for backward compatibility with older `shll` binaries.
2. **Bump `tmux` version floor to `3.8` (`app/backend/internal/tmux/`):**
   - Update `app/backend/internal/tmux/version.go`: `FloorMajor = 3`, `FloorMinor = 8`, `FloorString = "3.8"`.
   - Update `app/backend/internal/tmux/install_hint.go` to suggest `shll install` (which provisions managed `tmux >= 3.8`) as the primary fix instead of `brew install tmux`.
   - Update unit tests in `internal/tmux/version_test.go`, `internal/daemon/daemon_test.go`, and memory docs (`architecture/tmux-runner.md`, `configuration.md`, `build-and-release.md`).
3. **Author What's New post for `4.0` (`docs/whats-new/4.0/index.html`):**
   - Required by `scripts/release.sh` major-bump post check and surfaces in the in-app What's New reader: highlights direct Brew-free installs, managed `tmux >= 3.8`, fast ~5s host linking, and how saved layout snapshots restore windows after cycling sessions.
4. **Verification:**
   - `just lint`, `just test-backend-race`, `just test-frontend`, `just build`.

---

### RH2 — Release Gate: `hexokit` **`v4.0.0` MAJOR Release**

- Preconditions: **`RH1.5` (`v3.44.0`)** and **`RS1` (`shll` Option 2 with `--allow-major` guard)** are BOTH live, and `H4` is merged to `hexokit/main`.
- Run **`just release major`** → tags & publishes **`v4.0.0`**!
- Existing `v3.44.0` users see the amber `⬆ v4.0.0 (major)` chip and must explicitly confirm the session-cycling warning popup before upgrading; older `v3.x` users are protected by `shll update`'s `--allow-major` refusal guard.

---

### U1–U6 — Six Sibling CLI Repos: Delegate `<tool> update` to `shll` + Upload `checksums.txt`

**Target repos (all 6 in parallel after `RS1`):**
- **U1**: `/home/sahil/code/sahil87/fab-kit` (`fab-kit update`; also add `brew-*.tar.gz` to `SHA256SUMS` / `checksums.txt` in `.github/workflows/release.yml`)
- **U2**: `/home/sahil/code/sahil87/gig` (`gig update` + `checksums.txt` in `.github/workflows/release.yml`)
- **U3**: `/home/sahil/code/sahil87/wt` (`wt update` + `checksums.txt` in `.github/workflows/release.yml`)
- **U4**: `/home/sahil/code/sahil87/idea` (`idea update` + `checksums.txt` in `.github/workflows/release.yml`)
- **U5**: `/home/sahil/code/sahil87/tu` (`tu update` + `checksums.txt` in `.github/workflows/release.yml`)
- **U6**: `/home/sahil/code/sahil87/hop` (`hop update` + `checksums.txt` in `.github/workflows/release.yml`)

**Identical pattern for each (`U1`–`U6`):**
1. In `<tool> update`:
   - If `shll` is on `PATH` and the current binary is shll-managed (under `shll/libexec` or `shll/bin`) or Homebrew-installed (so `shll` migrates it): run `exec.CommandContext(ctx, shllPath, "update", "<tool>")` streaming stdio cleanly and returning its exit code.
   - If `shll` is **not** on `PATH` and binary is under `/Cellar/`: keep the existing Homebrew fallback so standalone Homebrew-only installs don't break.
   - Otherwise (dev build): print manual-update guidance and exit 0.
   - Retain `--skip-brew-update` flag (no-op when delegating to `shll`) so older `shll` versions calling `<tool> update --skip-brew-update` never error on unknown flag.
2. In `.github/workflows/release.yml`: generate and attach `checksums.txt` covering all platform `.tar.gz` assets.
3. Run each repo's test suite and merge.

---

## End-to-End Verification Checklist (Post-Rollout)

- [ ] **Fresh Linux container (no Homebrew, no `sudo`, no `tmux`, no `DISPLAY`):**
  - `curl -fsSL https://hexokit.com/link | sh -s -- <peer-fqdn>`
  - Tailscale login URL + UTF-8 QR code appear within **~5 seconds**.
  - `shll` installs all CLI tools + managed `tmux >= 3.8` in parallel without touching Homebrew or `sudo`.
  - `rk-desktop` is skipped cleanly (no 100+ MB AppImage download).
  - Daemon starts on managed `tmux 3.8a`, autostart warns cleanly (no systemd) without failing, host registers bidirectionally on `<peer>` **after** local daemon is healthy.
- [ ] **Fresh macOS machine (no Homebrew):**
  - `curl -fsSL https://hexokit.com/link | sh -s -- <peer-fqdn>`
  - Tailscale login URL + QR code appear in **~5 seconds** while `shll` installs CLI tools + managed `tmux >= 3.8` + `rk-desktop` in the background.
  - LaunchAgent autostart enables automatically.
- [ ] **Existing `v3.44.0` user upgrading to `v4.0.0` (major release + session-cycling protection):**
  - Top-bar chip renders amber warning state (`⬆ v4.0.0 (major)`).
  - Clicking the chip, overflow menu update row, palette `HexoKit: Update Now`, or check-updates toast action opens `MajorUpdateConfirmDialog` warning that all tmux sessions on this computer will cycle; Cancel leaves everything untouched.
  - Unconfirmed `POST /api/update` (without `allowMajor: true`) returns `409`.
  - Confirming passes `allowMajor: true` → `shll update --allow-major`: snapshots live workspaces, installs managed `tmux >= 3.8` + direct binaries into `~/.local/share/shll/bin`, uninstalls legacy `sahil87/tap/*` kegs, detaches the session cycle + daemon restart onto `tmux 3.8a`, and preserves `rk doctor` tmux-guard PATH ordering.
- [ ] **Older `v3.x` (`< v3.44.0`) user clicking old one-click chip:**
  - `shll update` refuses without `--allow-major`, prints clear instructions naming `--allow-major` + session cycling, and leaves running tmux sessions intact.
- [ ] **Settings → Hosts UI:**
  - `Link new host` opens `Run on remote machine` directly with zero `Run over SSH` tab; `xk hosts bootstrap` and `/api/hosts/connect-ssh` are gone.
