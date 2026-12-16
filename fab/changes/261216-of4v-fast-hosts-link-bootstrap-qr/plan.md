# Plan: Fast Host Linking — Standalone Tailnet Enroll, Terminal QR, Go Bootstrap Orchestrator & Best-Effort Autostart

**Change**: 261216-of4v-fast-hosts-link-bootstrap-qr
**Intake**: `intake.md`

## Requirements

### Terminal QR Renderer (`internal/termqr`) & CLI Prompt Wiring

#### R1: Compact UTF-8 half-block QR renderer
`app/backend/internal/termqr` MUST be a pure-Go, zero-CGO leaf package wrapping `github.com/skip2/go-qrcode` and exposing `RenderUTF8(content string) (string, error)`. `RenderUTF8` MUST reject empty strings, encode `content` at `qrcode.Low` recovery level with a 2-module light quiet zone, and pack 2 vertical QR rows per terminal row using Unicode half-block characters (`▀`, `▄`, `█`, ` `) with uniform rune width on every line and no ANSI escape sequences.

- **GIVEN** a Tailscale login URL such as `"https://login.tailscale.com/a/1234567890abcdef"`
- **WHEN** `termqr.RenderUTF8(url)` is called
- **THEN** it returns a non-empty multi-line UTF-8 string whose lines all have identical rune width, containing only `▀`, `▄`, `█`, and ` ` characters, with a 2-module quiet zone around the QR code and height `<= 25` terminal rows
- **AND** calling `termqr.RenderUTF8("")` returns a non-nil error

#### R2: TTY-gated QR display in Tailscale login progress
Whenever `pollTailscaleReady` (`app/backend/cmd/xk/tailscale.go`) or standalone enrollment progress (`app/backend/cmd/xk/hosts_link_bootstrap.go`) prints a new non-empty `AuthURL`, it MUST print the clickable URL to `sink.Notef` and MUST append the `termqr.RenderUTF8(authURL)` block if and only if stderr is an interactive TTY (detected via testable seam `isStderrTTYFn` using `term.IsTerminal` on `*os.File`, never bare `os.ModeCharDevice`) and `--quiet` is not enabled.

- **GIVEN** `isStderrTTYFn` returns `true` and `--quiet` is false
- **WHEN** `pollTailscaleReady` or `--bootstrap` enrollment observes a new `StateNeedsLogin` `AuthURL`
- **THEN** stderr contains both the login URL and the UTF-8 half-block QR code
- **AND** when `isStderrTTYFn` returns `false` or `-q`/`--quiet` is passed, stderr contains NO QR block (and under `-q` no progress chatter at all)

### Standalone Tailscale Enrollment (`internal/tailnet`)

#### R3: Standalone in-process `tailnet.Enroll`
`app/backend/internal/tailnet/enroll.go` MUST expose `Enroll(ctx context.Context, opts EnrollOptions) (Status, error)` while keeping `internal/tailnet` a pure leaf package with ZERO imports on `internal/settings` or `internal/tmux`. `Enroll` MUST create `opts.StateDir` with mode `0700`, start `Backend` (`tsnet.Server` in-process without `tmux`, daemon, HTTP server, or `ListenTLS`), watch `WatchBus` + `Status`, emit deduplicated `Status` transitions to `opts.OnProgress` (`StateStarting`, `StateNeedsLogin` calling `StartLoginInteractive` when initial `AuthURL` is empty, `StateNeedsApproval`, `StateTailnetLock`, `StateWaitingCert`, `StateReady`), provision the certificate via `EnsureCert` bounded by `CertTimeout` (default `90s`), and ALWAYS call `Backend.Close()` before returning (on success, error, or context cancellation) so the `<state>/tsnet` lock is released before any daemon starts.

- **GIVEN** an unenrolled `StateDir` and a `Backend` transitioning `NeedsLogin` (with `AuthURL`) → `Running` (with `CertDomains`) → `EnsureCert` OK
- **WHEN** `tailnet.Enroll(ctx, opts)` runs
- **THEN** `opts.OnProgress` receives `StateNeedsLogin` with `AuthURL`, `StateWaitingCert`, and `StateReady` with `URL == "https://<fqdn>"` and `CanonicalURL == "https://<fqdn>"`
- **AND** `Backend.Close()` is invoked before `Enroll` returns
- **AND** if `<state>/tsnet` is already enrolled (`Running` immediately with `CertDomains`), `Enroll` reaches `StateReady` without requiring interactive login
- **AND** if `ctx` is cancelled while waiting for login or certificate, `Enroll` closes `Backend` and returns `ctx.Err()`

### Go-Orchestrated `xk hosts link --bootstrap` (`cmd/xk`)

#### R4: Pre-flight validation, parallel orchestration, and process-group safety
`xk hosts link <peer>` (`app/backend/cmd/xk/hosts.go`, `hosts_link_bootstrap.go`) MUST add `--bootstrap` (documented bool flag, default `false`) and `--install-url` (hidden string flag, default `https://hexokit.com/install`). In `--bootstrap` mode, it MUST validate `<peer>` (`hosts.NormalizePeerOrigin`), `--name` (`hosts.ValidateName`), `--timeout > 0`, and `--install-url` (`http`/`https` with non-empty host) before spawning any subprocess or enrollment (exiting 2 via `usageError` on invalid input). It MUST wrap `ctx` with `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`, fetch the install script in Go via `http.Client` (bounded timeout and 5 MiB size cap, non-2xx error check) and pipe it into `exec.CommandContext(installCtx, "sh")` via `cmd.Stdin` (zero shell string interpolation) with `SysProcAttr{Setpgid: true}`, custom `cmd.Cancel` sending `syscall.Kill(-pgid, syscall.SIGTERM)`, and `WaitDelay: 5 * time.Second`, redirecting stdout and stderr to a temp log file (`os.CreateTemp("", "hexokit-install-*.log")`). It MUST run background install and foreground `tailnet.Enroll` in parallel: if the background install fails before `Enroll` finishes, it MUST immediately cancel `enrollCtx`, wait for `Enroll` to close `tsnet.Server`, print the last ~20 lines of the install log and log path to stderr, and return an error; if `Enroll` fails or `ctx` is cancelled, it MUST immediately cancel `installCtx` and wait for the installer process group to terminate before returning.

- **GIVEN** `xk hosts link hk-peer.tail1234.ts.net --bootstrap --install-url <url>` where the install script exits non-zero quickly while `Enroll` is waiting for login
- **WHEN** the command runs
- **THEN** `enrollCtx` is cancelled immediately, `Enroll` returns and closes its backend, the last ~20 lines of the install log and log path are printed to stderr, and the command returns non-zero without starting a daemon or calling `POST /api/hosts/link`

#### R5: Config persistence, live log streaming, installed-binary handoff, peer registration, and temp cleanup
Once `tailnet.Enroll` succeeds in `--bootstrap` mode, `xk hosts link --bootstrap` MUST persist `tailscale.enabled: true` into `~/.config/hexokit/config.yaml` via `settings.Update` (under the settings lock, Constitution II), print `✓ Tailscale ready (<canonicalURL>).` via `sink.Notef`, and if the background install is still running, print `Finishing HexoKit toolkit install...` and stream the install log live from byte 0 to `sink.chatter` until completion (deleting the temp log file on success, preserving and naming it on failure). After install succeeds, it MUST resolve the newly installed `xk` binary across `$HOME/.local/share/shll/bin`, `$HOME/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `/home/linuxbrew/.linuxbrew/bin`, and `PATH` while refusing any candidate resolving (via `filepath.EvalSymlinks`) to the current bootstrap binary or inside `HEXOKIT_BOOTSTRAP_TMP`. It MUST start the daemon via `<installed-xk> daemon start --if-not-running`, wait for local `/api/health` and `GET /api/tailscale/status` `StateReady`, run best-effort `<installed-xk> daemon autostart on` (non-fatal warning on failure), and ONLY THEN call local `POST /api/hosts/link` for bidirectional (or `--one-way`) registration. On exit, if `HEXOKIT_BOOTSTRAP_TMP` is set, it MUST remove that directory ONLY when it is a non-empty absolute path containing the running executable. Stdout MUST emit only the bare local canonical HTTPS URL (or the standard `--json` envelope).

- **GIVEN** `Enroll` finishes before the background install completes
- **WHEN** the background install finishes successfully and places a newly installed `xk` binary in `$HOME/.local/share/shll/bin/xk`
- **THEN** `tailscale.enabled: true` is persisted via `settings.Update`, the install log streams to `sink.chatter`, the installed `xk` binary (not the bootstrap binary) starts the daemon and runs best-effort `daemon autostart on`, `POST /api/hosts/link` is called ONLY after `/api/health` and `StateReady` are confirmed, the temp install log is removed, `HEXOKIT_BOOTSTRAP_TMP` (if containing the bootstrap exe) is cleaned up, and stdout prints only the local canonical HTTPS URL

### Best-Effort Daemon Autostart on Standard `xk hosts link`

#### R6: Best-effort autostart on standard (non-`--bootstrap`) `xk hosts link`
In `runHostsLink` (`app/backend/cmd/xk/hosts.go`), after the local daemon is healthy and Tailscale is ready, `xk hosts link` MUST invoke testable seam `hostsLinkAutostartFn(ctx)` whose default implementation resolves `autostartBackendFn()`, checks `Status(ctx).IsActive()` (returning `nil` silently when already active), and otherwise calls `On(ctx, autostart.OnOptions{Now: false})` under a bounded timeout (15 s). Any error from backend resolution, status check, or enable MUST emit a non-fatal note (`Note: could not enable daemon autostart (<err>); run 'xk daemon autostart on' manually if needed.`) to `sink.Notef` and MUST NOT fail the link.

- **GIVEN** a host where `autostartBackendFn` fails (e.g., container without systemd or unsupported OS)
- **WHEN** standard `xk hosts link hk-peer.tail1234.ts.net` runs
- **THEN** stderr includes the non-fatal autostart note (unless `--quiet`), `POST /api/hosts/link` still executes and succeeds, stdout prints the local canonical HTTPS URL, and the command exits 0

### CLI Demo Transcript & Verification

#### R7: CLI demo coverage and verification gates
`app/backend/tests/demo/` MUST include CLI demo coverage exercising the updated `xk hosts link` help and `--bootstrap` usage/validation surface so `just demo --before` produces clean Before/After transcripts, and all backend verification gates (`just lint`, `just test-backend-race`, `just build`, `just test-demo`) MUST pass.

- **GIVEN** the completed H3 implementation
- **WHEN** `just lint`, `just test-backend-race`, `just build`, and `just test-demo` run
- **THEN** all checks exit 0 with zero lint findings, race detector errors, or test failures

### Non-Goals

- `--auth-key-file` on `xk hosts link` — explicitly excluded per plan decisions (interactive onboarding only).
- Changing `https://hexokit.com/link` (`L1`, separate repo `hexokit-site`) or `https://hexokit.com/install` (`S1`, separate repo `shll`) — H3 stays install-strategy-agnostic by fetching `--install-url`.
- Frontend UI, Desktop Shell, or daemon HTTP API schema changes — existing `/api/hosts/link`, `/api/tailscale/status`, and `/api/health` contracts are reused unchanged.

### Design Decisions

#### Pure leaf `internal/termqr` with half-block UTF-8 packing
**Decision**: Implement terminal QR rendering as a pure-Go, zero-CGO leaf package (`internal/termqr`) wrapping `github.com/skip2/go-qrcode` at `qrcode.Low` with a 2-module quiet zone and half-block packing (`▀`, `▄`, `█`, ` `), gated at the CLI boundary via `isStderrTTYFn` (`term.IsTerminal`).
**Why**: Halves vertical height (~15–19 rows instead of 35+ rows) so both the login URL and scannable QR fit in a standard 24-row terminal without scrolling, keeps non-TTY logs and `--quiet` pipelines clean, and avoids CGO or ANSI color dependencies.
**Rejected**: Full-block double-width rendering (scrolls past 24-row terminals); emitting QR unconditionally on non-TTY streams (corrupts machine/log output).
*Introduced by*: 261216-of4v-fast-hosts-link-bootstrap-qr

#### Pure leaf `tailnet.Enroll` with caller-side `settings.Update`
**Decision**: Implement standalone enrollment in `internal/tailnet/enroll.go` without importing `internal/settings`, and persist `tailscale.enabled: true` in `cmd/xk/hosts_link_bootstrap.go` via `settings.Update` once `StateReady` is reached.
**Why**: Preserves the leaf-package invariant that prevents an `internal/settings` ↔ `internal/tailnet` import cycle while ensuring `config.yaml` is written under the sidecar settings lock (Constitution II) before the newly installed daemon boots.
**Rejected**: Calling `settings.Update` inside `internal/tailnet/enroll.go` (creates a circular import); leaving `tailscale.enabled` false until after daemon start (causes redundant restart/re-enrollment).
*Introduced by*: 261216-of4v-fast-hosts-link-bootstrap-qr

#### Go `http.Client` script fetch piped to `sh` with `Setpgid` process-group teardown
**Decision**: Download the `--install-url` script in Go via `http.Client` and execute `exec.CommandContext(installCtx, "sh")` with `cmd.Stdin` + `SysProcAttr{Setpgid: true}` and negative-PGID `SIGTERM` cancellation rather than spawning `sh -c "curl ... | sh"`.
**Why**: Eliminates shell string interpolation (Constitution I), makes installer execution 100% unit-testable against `httptest.Server` without external `curl`, and guarantees cancellation / `Ctrl-C` reaps the entire installer child process tree.
**Rejected**: `sh -c 'curl -fsSL "$1" | sh'` (shell interpolation risk, requires external `curl` in tests); Bash `&` job orchestration in `hexokit.com/link` (brittle signal/trap/orphan handling).
*Introduced by*: 261216-of4v-fast-hosts-link-bootstrap-qr

## Tasks

### Phase 1: Setup

- [x] T001 Add `github.com/skip2/go-qrcode` dependency to `app/backend/go.mod` and `app/backend/go.sum` and implement `app/backend/internal/termqr/termqr.go` + `app/backend/internal/termqr/termqr_test.go` <!-- R1 --> <!-- rework: run go mod tidy so github.com/skip2/go-qrcode moves from indirect to direct require block -->

### Phase 2: Core Implementation

- [x] T002 [P] Implement standalone in-process `tailnet.Enroll` in `app/backend/internal/tailnet/enroll.go` and unit tests in `app/backend/internal/tailnet/enroll_test.go` (preserving leaf package boundary, guaranteed `Backend.Close()` on every exit path, already-enrolled short-circuit, and context cancellation) <!-- R3 --> <!-- rework: extract shared running-identity and Tailnet Lock sign-command helpers used by both manager.go and enroll.go, and decompose Enroll into focused helpers -->
- [x] T003 [P] Add `isStderrTTYFn` (`term.IsTerminal`) and shared `writeTailscaleAuthPrompt` helper in `app/backend/cmd/xk/tailscale.go` to render TTY-gated QR codes in `pollTailscaleReady`, plus unit tests in `app/backend/cmd/xk/tailscale_test.go` <!-- R2 --> <!-- rework: extract shared Tailscale progress reporter struct/method in tailscale.go used by both pollTailscaleReady and hosts_link_bootstrap.go -->
- [x] T004 Implement Go-orchestrated bootstrap flow (`runHostsLinkBootstrap`, `http.Client` script fetch + `sh` `Setpgid` process-group teardown, parallel `tailnet.Enroll` with fail-fast cancellation, `settings.Update`, live log streaming, installed-`xk` resolution excluding bootstrap binary, daemon start + readiness wait, best-effort autostart, peer registration, and guarded `HEXOKIT_BOOTSTRAP_TMP` cleanup) in `app/backend/cmd/xk/hosts_link_bootstrap.go` <!-- R4 --> <!-- R5 --> <!-- rework: reuse shared Tailscale progress reporter from tailscale.go, shared startLocalDaemonWithBin helper + timeout constants from hosts.go, decompose runHostsLinkBootstrap into focused helpers, simplify dead branch at log cleanup, and handle already-running daemon with !st.Enabled -->

### Phase 3: Integration & Edge Cases

- [x] T005 Wire `--bootstrap` and hidden `--install-url` flags into `hostsLinkCmd` and add best-effort `hostsLinkAutostartFn` (defaulting to `autostartBackendFn` status check + `On`) to standard `runHostsLink` in `app/backend/cmd/xk/hosts.go`; update `app/backend/cmd/xk/help_dump_test.go` if needed <!-- R4 --> <!-- R5 --> <!-- R6 --> <!-- rework: extract shared startLocalDaemonWithBin helper in hosts.go and defer cleanupBootstrapTmp() when --bootstrap is true before preflight validation -->
- [x] T006 Write comprehensive unit tests for `--bootstrap` orchestration (early install failure cancelling enroll, enroll-first live log tailing + handoff, install-first waiting for enroll, `Ctrl-C`/ctx cancel process-group cleanup, installed-binary resolution skipping bootstrap binary, `HEXOKIT_BOOTSTRAP_TMP` guard, TTY vs non-TTY vs `--quiet` QR) in `app/backend/cmd/xk/hosts_link_bootstrap_test.go` and standard `hosts link` best-effort autostart tests in `app/backend/cmd/xk/hosts_test.go` <!-- R2 --> <!-- R4 --> <!-- R5 --> <!-- R6 -->

### Phase 4: Polish

- [x] T007 Add/update CLI demo script in `app/backend/tests/demo/hosts-link-bootstrap.demo` covering `xk hosts link --help` and `--bootstrap` usage/validation errors, and verify all gates (`just lint`, `just test-backend-race`, `just build`, `just test-demo`) pass cleanly <!-- R7 --> <!-- rework: re-verify all gates and go mod tidy -diff after deduplication rework -->

## Execution Order

- T001 blocks T003 and T004 (both import `hexokit/internal/termqr`).
- T002 blocks T004 (`hosts_link_bootstrap.go` calls `tailnet.Enroll`).
- T003 and T004 block T005 and T006.
- T005 and T006 block T007.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `app/backend/internal/termqr/termqr.go` exposes `RenderUTF8(string) (string, error)` using pure-Go `github.com/skip2/go-qrcode` (`qrcode.Low`, 2-module quiet zone, UTF-8 half-block packing `▀`/`▄`/`█`/` `) with zero CGO and uniform line widths *(verified in `termqr.go` + `just test-backend-race`)*
- [x] A-002 R2: Both `pollTailscaleReady` (`cmd/xk/tailscale.go`) and `--bootstrap` enrollment (`cmd/xk/hosts_link_bootstrap.go`) print the login URL and render the UTF-8 QR code on stderr ONLY when stderr is a TTY (`isStderrTTYFn` using `term.IsTerminal`) and `--quiet` is off *(verified in `tailscale.go`, `hosts_link_bootstrap.go`, and unit tests)*
- [x] A-003 R3: `app/backend/internal/tailnet/enroll.go` exposes `Enroll(ctx, EnrollOptions)` running `Backend` in-process without `tmux`, daemon, or `ListenTLS`, preserving `internal/tailnet`'s pure leaf boundary (zero `internal/settings`/`internal/tmux` imports), and closing `Backend` on every return path *(verified in `enroll.go` + `enroll_test.go`)*
- [x] A-004 R4: `xk hosts link` accepts `--bootstrap` and hidden `--install-url` (default `https://hexokit.com/install`), validates all inputs before spawning, fetches the install script via Go `http.Client` piped to `exec.CommandContext(installCtx, "sh")` with `Setpgid` process-group teardown, and fails fast if the install fails during `Enroll` *(verified in `hosts.go`, `hosts_link_bootstrap.go`, `help_dump_test.go`, `hosts_link_bootstrap_test.go`)*
- [x] A-005 R5: Upon `Enroll` readiness, `--bootstrap` persists `tailscale.enabled: true` via `settings.Update`, streams remaining install logs live to `sink.chatter`, resolves the newly installed `xk` binary (never the bootstrap binary), starts the daemon, waits for `/api/health` and `StateReady`, runs best-effort `<installed-xk> daemon autostart on`, registers on `<peer>` via local `POST /api/hosts/link` ONLY after daemon readiness, and cleans up temp log (on success) + guarded `HEXOKIT_BOOTSTRAP_TMP` *(verified in `hosts_link_bootstrap.go` + `hosts_link_bootstrap_test.go`)*
- [x] A-006 R6: Standard (non-`--bootstrap`) `xk hosts link` runs best-effort autostart via `hostsLinkAutostartFn` (skipping when `Status().IsActive()`, enabling otherwise, warning without failing on error) *(verified in `hosts.go` + `hosts_test.go`)*

### Behavioral Correctness

- [x] A-007 R2: Non-TTY stderr and `-q`/`--quiet` runs of `xk tailscale on` and `xk hosts link` never emit QR characters to stderr, and stdout still emits only the bare canonical HTTPS URL (or `--json` envelope) *(verified in `tailscale_test.go` + `hosts_link_bootstrap_test.go`)*
- [x] A-008 R5: Peer registration (`POST /api/hosts/link`) never executes if the background install fails, if installed `xk` cannot be resolved, or if the local daemon fails to reach `/api/health` + `StateReady` *(verified in `hosts_link_bootstrap_test.go`)*

### Scenario Coverage

- [x] A-009 R1: `internal/termqr/termqr_test.go` verifies non-empty output, empty-input error, uniform line widths, quiet zone, and compact height (`<= 25` lines) *(verified)*
- [x] A-010 R3: `internal/tailnet/enroll_test.go` covers interactive `NeedsLogin` → `StateReady`, already-enrolled short-circuit, `NeedsMachineAuth`, `StateTailnetLock`, missing `CertDomains` error, `EnsureCert` error, and `ctx` cancellation closing `Backend` *(verified)*
- [x] A-011 R4: `cmd/xk/hosts_link_bootstrap_test.go` exercises early install failure cancelling `Enroll`, enroll-first live log tailing, install-first waiting for `Enroll`, `Ctrl-C`/context cancellation tearing down the installer process group, installed-binary resolution skipping bootstrap exe, and `HEXOKIT_BOOTSTRAP_TMP` guard *(verified)*
- [x] A-012 R6: `cmd/xk/hosts_test.go` verifies standard `xk hosts link` autostart no-op when already active, enable when inactive, and non-fatal warning when autostart fails *(verified)*

### Edge Cases & Error Handling

- [x] A-013 R4: Invalid `<peer>`, invalid `--name`, non-positive `--timeout`, or invalid `--install-url` returns exit code 2 (`usageError`) before starting install or enrollment *(verified in `hosts_link_bootstrap_test.go` + `hosts-link-bootstrap.demo`)*
- [x] A-014 R5: On install failure, the temp install log file is preserved on disk and its path + trailing ~20 lines are reported to stderr; on success, the temp install log file is removed *(verified in `hosts_link_bootstrap_test.go`)*

### Code Quality

- [x] A-015 Pattern consistency: New Go code follows existing `cmd/xk` seams, `outputSink`, `//exhaustive:enforce` on `tailnet.State` switches, `settings.Update` sidecar locking, and `just lint` passes with zero warnings *(verified: `just lint` 0 issues, `just test-backend-race` PASS, `just test-demo` PASS)*
- [x] A-016 No unnecessary duplication: Shared auth prompt + QR formatting is centralized in one helper used by both `pollTailscaleReady` and `--bootstrap`; `tailnet.Enroll` reuses `Backend` / `newTSNetBackend` and `tailnet` constants without duplicating `tsnet` setup *(verified after rework: shared `tailscaleProgressReporter`, `startLocalDaemonWithBin`, `extractRunningIdentity`, and `tailnetLockSignCommand`)*

### Security

- [x] A-017 R4: All subprocess invocations use `exec.CommandContext` with explicit argument slices and timeouts (no shell string interpolation); `HEXOKIT_BOOTSTRAP_TMP` is only removed after validating it is an absolute path containing the running executable *(verified)*

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant

## Deferred Findings

- should-fix — `docs/memory/hexokit/architecture/backend-packages.md` — Missing cross-reference: add an entry for the new `internal/termqr` leaf package during hydrate (in addition to updating `docs/memory/hexokit/hosts.md` and `docs/memory/hexokit/tailscale.md`).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `github.com/skip2/go-qrcode` at `qrcode.Low` with a 2-module quiet zone and half-block UTF-8 packing inside `internal/termqr` | Pure Go, zero CGO, fits Tailscale login URLs in ~17 terminal rows, cleanly isolated behind `internal/termqr` | S:80 R:90 A:85 D:75 |
| 2 | Certain | Keep `internal/tailnet/enroll.go` free of `internal/settings` imports and persist `tailscale.enabled: true` from `cmd/xk/hosts_link_bootstrap.go` via `settings.Update` | Prevents circular import (`settings` imports `tailnet`) and honors Constitution II sidecar lock | S:90 R:90 A:95 D:95 |
| 3 | Confident | Cap downloaded install script size at 5 MiB with a 30 s HTTP fetch timeout and stream the install log via 100 ms polling from byte 0 once `Enroll` completes | Prevents unbounded memory/hang on network stalls while keeping log streaming responsive and simple in Go stdlib without `fsnotify` race edge cases | S:75 R:90 A:85 D:75 |
| 4 | Confident | Validate `HEXOKIT_BOOTSTRAP_TMP` by requiring it to be non-empty, absolute, and a parent directory of the resolved `os.Executable()` path before calling `os.RemoveAll` | Safely honors `L1`'s cleanup contract while preventing accidental deletion if `HEXOKIT_BOOTSTRAP_TMP` is ever set to an unrelated path | S:75 R:85 A:80 D:75 |
| 5 | Confident | Resolve installed `xk` checking both `xk` and `hexokit` names across `~/.local/share/shll/bin`, `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `/home/linuxbrew/.linuxbrew/bin`, then `PATH`, rejecting any symlink target matching the current bootstrap executable or inside `HEXOKIT_BOOTSTRAP_TMP` | Matches both shll Option 2 (`~/.local/share/shll/bin`) and current Homebrew install paths while preventing infinite self-invocation | S:80 R:85 A:85 D:75 |

5 assumptions (2 certain, 3 confident, 0 tentative).
