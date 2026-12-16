# Intake: Fast Host Linking — Standalone Tailnet Enroll, Terminal QR, Go Bootstrap Orchestrator & Best-Effort Autostart

**Change**: 261216-of4v-fast-hosts-link-bootstrap-qr
**Created**: 2026-12-16

## Origin

> Execute step H3 (Standalone tailnet.Enroll + terminal QR code + Go-orchestrated xk hosts link --bootstrap + best-effort xk daemon autostart on) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H3 Brief.

Initiated via `/fab-new` from step **H3** of the multi-repo plan `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` (written 2026-12-16). Step **H1** (`261216-42we-remove-ssh-host-bootstrap`) is already cherry-picked onto this branch (`d1c972ad8`), so `app/backend/cmd/xk/hosts.go` is free of SSH bootstrap code. All architectural decisions in the plan's *Decisions Already Taken* table bind this change without reopening.

## Why

Today, linking a fresh machine via `curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>` runs the entire toolkit installer (preflight, Homebrew/package bootstrap, tool installs, setup) *before* invoking `xk hosts link <fqdn>`. As a result:

1. **Human-blocked Tailscale sign-in arrives 5–10 minutes too late.** The user has to wait through full installation before ever seeing the Tailscale login URL, and the human sign-in + Let's Encrypt ACME certificate wait cannot overlap with toolkit installation.
2. **Headless / secondary machine onboarding lacks scannable QR login.** Users linking a remote Linux box or secondary machine from a phone already signed into Tailscale must manually transcribe or copy-paste the login URL because neither `xk tailscale on` nor `xk hosts link` renders a terminal QR code.
3. **Linked hosts do not survive reboots by default.** `xk hosts link` starts the daemon once, but does not attempt `xk daemon autostart on`, leaving remote machines offline after their first reboot unless the user remembers a separate command.
4. **Orchestrating parallel install + Tailscale enrollment in Bash is brittle.** Background `&` jobs, trap/signal races, orphaned subprocess trees, and log-tailing loops belong in Go with `signal.NotifyContext`, `Setpgid` process-group teardown, fail-fast cancellation, and deterministic unit tests.

Implementing H3 delivers the standalone in-process `tailnet.Enroll` engine, compact UTF-8 terminal QR rendering, Go-orchestrated `xk hosts link --bootstrap`, and best-effort daemon autostart so the follow-up `hexokit.com/link` wrapper (`L1`) can display a Tailscale login URL + QR code in ~5 seconds while toolkit installation completes in parallel and peer registration fires only once the real local daemon is healthy.

## What Changes

### 1. Compact UTF-8 Terminal QR Code Renderer (`app/backend/internal/termqr/`)

- Add a pure-Go, zero-CGO leaf package `app/backend/internal/termqr` wrapping `github.com/skip2/go-qrcode` (added to `app/backend/go.mod`).
- Expose `RenderUTF8(content string) (string, error)`:
  - Rejects empty `content` with a descriptive error.
  - Encodes `content` using `qrcode.Low` recovery level (minimizes matrix size for ~40–80 char Tailscale login URLs so the QR renders in ~15–19 terminal rows) and accesses the boolean module matrix via `q.Bitmap()`.
  - Uses a 2-module light quiet zone around the QR matrix and packs 2 vertical QR rows per terminal line using Unicode half-block characters (`▀` U+2580, `▄` U+2584, `█` U+2588, and space ` `) with light modules rendered as foreground ink (`█`/`▀`/`▄`) and dark modules as background (` `) so phone cameras scan reliably on dark terminals (and standard contrast on light terminals).
  - Every output line has identical rune width; no ANSI color escapes are required (pure UTF-8).
- Wire TTY-gated QR rendering into CLI stderr progress:
  - Add testable seam `isStderrTTYFn = defaultIsStderrTTY` in `app/backend/cmd/xk/` using `term.IsTerminal(int(f.Fd()))` when the writer is an `*os.File` (matching `agent_setup.go`'s `isTerminal` idiom, never bare `os.ModeCharDevice`).
  - Add shared helper `writeTailscaleAuthPrompt(sink outputSink, isTTY bool, authURL string)` used by both `pollTailscaleReady` (`app/backend/cmd/xk/tailscale.go`) and standalone `Enroll` progress output (`app/backend/cmd/xk/hosts_link_bootstrap.go`).
  - Always print the clickable login URL text line via `sink.Notef`; when `isTTY` is true (and `--quiet` is off, since `sink.Notef` discards under `--quiet`), also render and print the compact UTF-8 QR block beneath the URL. On non-TTY streams or under `-q`/`--quiet`, the QR code is never emitted so machine/log parsers stay clean.

### 2. Standalone In-Process `tailnet.Enroll` (`app/backend/internal/tailnet/enroll.go`)

- Keep `internal/tailnet` a pure leaf package — **zero imports on `internal/settings` or `internal/tmux`** (preserving the package boundary documented in `docs/memory/hexokit/tailscale.md`).
- Add `EnrollOptions` and `Enroll(ctx context.Context, opts EnrollOptions) (Status, error)` in `app/backend/internal/tailnet/enroll.go`:
  ```go
  type EnrollOptions struct {
      StateDir    string
      Hostname    string
      ControlURL  string
      Logger      *slog.Logger
      NewBackend  func(BackendOptions) Backend // defaults to newTSNetBackend
      CertTimeout time.Duration                // defaults to defaultCertTimeout (90s)
      OnProgress  func(Status)                 // called on deduplicated state/URL/lock transitions
  }
  ```
- Behavior:
  - Requires non-empty `StateDir` and ensures the directory exists with mode `0700` (`os.MkdirAll` + `os.Chmod`).
  - Starts `Backend` (`tsnet.Server` in-process) directly — **no `tmux`, no daemon, no HTTP server, no `ListenTLS`**.
  - Always closes `Backend` cleanly via `defer` before returning (on success, error, or context cancellation) so `<state>/tsnet`'s file lock is completely released before any daemon process starts.
  - Subscribes to `backend.WatchBus(ctx)` and evaluates `backend.Status(ctx)` using the same state machine semantics as `Manager`:
    - `NoState`/`Starting`: emits `StateStarting`.
    - `NeedsLogin`: emits `StateNeedsLogin` with `AuthURL` (preferring `snap.AuthURL`, falling back to `ev.BrowseToURL`); if `AuthURL` is empty on first `NeedsLogin`, calls `backend.StartLoginInteractive(ctx)` once to prompt URL generation.
    - `NeedsMachineAuth`: if `TailnetLockEnabled && !NodeKeySigned`, emits `StateTailnetLock` with `LockCommand: "tailscale lock sign <nodeKey>"`; otherwise emits `StateNeedsApproval` with `DocsURL: adminMachinesURL`.
    - `Running`:
      - If `TailnetLockEnabled && !NodeKeySigned`, emits `StateTailnetLock` and keeps waiting for signing or cancellation.
      - If `len(CertDomains) == 0`, returns an actionable error naming MagicDNS/HTTPS settings and `adminDNSURL`.
      - Otherwise computes `fqdn`, `assigned`, `suffixed` (`assigned != "" && desired != "" && assigned != desired`), `account`, `tailnet`, emits `StateWaitingCert`, and runs `backend.EnsureCert(certCtx, fqdn)` bounded by `CertTimeout` (and parent `ctx`).
      - Once `EnsureCert` succeeds, emits `StateReady` with `URL: "https://" + fqdn` and `CanonicalURL: "https://" + fqdn`, closes the backend cleanly, and returns that `Status` with `nil` error.
    - `Stopped` / unexpected state: returns a clear error (including `lastErr` if present).
  - Short-circuits gracefully when `<state>/tsnet` is already enrolled: transitions directly through `Running` → `EnsureCert` → `StateReady` without requiring interactive login.
  - Respects `ctx` cancellation cleanly at every wait point (`Start`, `WatchBus`, `Status`, `EnsureCert`) and closes `Backend` before returning `ctx.Err()`.

### 3. Go-Orchestrated `xk hosts link --bootstrap` (`app/backend/cmd/xk/hosts_link_bootstrap.go` & `hosts.go`)

- Add flags to `hostsLinkCmd` in `app/backend/cmd/xk/hosts.go`:
  - `--bootstrap` (bool, default `false`): orchestrates standalone Tailscale enrollment in parallel with background toolkit installation from `--install-url`.
  - `--install-url` (string, default `https://hexokit.com/install`, marked hidden via `MarkHidden("install-url")`): overrideable test seam for the install script URL.
  - Do NOT add `--auth-key-file` (explicitly skipped per plan decisions).
- Pre-flight validation (runs before spawning install or enrollment, returning exit 2 via `usageError` on failure):
  - Normalize `<peer>` via `hosts.NormalizePeerOrigin(args[0])`.
  - Validate optional `--name` via `hosts.ValidateName`.
  - Validate `--timeout > 0`.
  - When `--bootstrap` is set, validate `--install-url` parses as an `http` or `https` URL with a non-empty host.
- Signal handling & process-group safety (Constitution I compliant):
  - Wrap `ctx` with `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`.
  - Create a temp install log file via `os.CreateTemp("", "hexokit-install-*.log")`.
  - Fetch the install script body in Go using an `http.Client` (injectable seam `bootstrapHTTPClientFn`, bounded timeout & 5 MiB body cap, failing on non-2xx status) and execute `exec.CommandContext(installCtx, "sh")` with `cmd.Stdin = bytes.NewReader(scriptBody)` — **zero shell string interpolation**, fully testable via `httptest.Server`.
  - Configure `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}` with custom `cmd.Cancel` sending `syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)` and `cmd.WaitDelay = 5 * time.Second` so child processes in the installer's process group terminate cleanly on cancellation / `Ctrl-C`.
  - Direct both `cmd.Stdout` and `cmd.Stderr` of the installer subprocess to the temp log file.
- Parallel orchestration:
  - **Goroutine A (background install)**: fetches script + runs `sh` writing to the temp log file, stores `installErr`, closes `installDone`.
  - **Goroutine B (foreground enrollment)**: resolves `apphome.TailnetDir()` and desired hostname (`settings.Load()` → `TailscaleHostname`, else `tailnet.DefaultHostnameFrom(cur.InstanceName, osHostname)`), runs `tailnet.Enroll(enrollCtx, ...)` (bounded by `--timeout`, injectable seam `bootstrapEnrollFn`) streaming progress (`StateStarting`, `StateNeedsLogin` with URL + TTY QR code, `StateNeedsApproval`, `StateTailnetLock`, `StateWaitingCert`) to `sink.Notef`.
  - **Fail-fast `select`** while waiting for enrollment:
    - If `installDone` closes with `installErr != nil` before `Enroll` finishes: immediately cancel `enrollCtx`, wait for the `Enroll` goroutine to exit cleanly (releasing `<state>/tsnet`), print the last ~20 lines of the install log plus the preserved log path to stderr, and return a clear error.
    - If `Enroll` fails (or `ctx` is cancelled by `Ctrl-C`): immediately cancel `installCtx`, wait for `installDone` to tear down the installer process group, and return the error.
- Join, persist config & stream install log tail:
  - Once `Enroll` returns `StateReady`:
    - Persist `tailscale.enabled: true` into `~/.config/hexokit/config.yaml` via `settings.Update` (under the sidecar settings lock, Constitution II; injectable seam `bootstrapEnableTailscaleFn` defaulting to `settings.Update`).
    - Emit `✓ Tailscale ready (<canonicalURL>).` via `sink.Notef`.
    - If `installDone` is not yet closed: emit `Finishing HexoKit toolkit install...` via `sink.Notef` and stream the install log file live from byte 0 to `sink.chatter` (polling briefly until `installDone` closes, then draining any remaining unread bytes so `--quiet` still suppresses chatter).
    - If `installErr != nil`: print the last ~20 lines of the log file (if not already streamed) and the preserved log path to stderr, and return the error.
    - On install success, remove the temp log file (`os.Remove`).
- Handoff to the newly installed `xk` binary & peer registration:
  - Resolve the newly installed `xk` binary via seam `resolveInstalledXKFn` searching candidate locations in order:
    1. `$HOME/.local/share/shll/bin/xk` (and `hexokit`)
    2. `$HOME/.local/bin/xk` (and `hexokit`)
    3. `/opt/homebrew/bin/xk`
    4. `/usr/local/bin/xk`
    5. `/home/linuxbrew/.linuxbrew/bin/xk`
    6. `exec.LookPath("xk")` / `exec.LookPath("hexokit")`
    Rejecting any candidate whose `filepath.EvalSymlinks` resolved path matches the current bootstrap executable or lies inside `HEXOKIT_BOOTSTRAP_TMP`.
  - Start the real local daemon using the resolved installed binary (`<installed-xk> daemon start --if-not-running`, via seam `bootstrapDaemonStartFn`, 60 s timeout) and wait for local `/api/health`.
  - Query `GET /api/tailscale/status` and wait for `StateReady` via `pollTailscaleReady` (fast — node state and HTTPS cert are already cached on disk).
  - Run best-effort autostart using the resolved installed binary: `<installed-xk> daemon autostart on` (bounded 15 s timeout, via seam `bootstrapAutostartFn`). On failure, print non-fatal warning `Note: could not enable daemon autostart (<err>); run 'xk daemon autostart on' manually if needed.` to `sink.Notef` and continue.
  - **Only after** the local daemon is healthy and `StateReady`, call local `POST /api/hosts/link` for bidirectional (or `--one-way`) peer registration.
  - Clean up `HEXOKIT_BOOTSTRAP_TMP` on exit (in a `defer`): remove only when non-empty, absolute, and verified to contain the running bootstrap executable (safety guard against mis-set environment variables).
  - Output contract matches standard `xk hosts link`: progress to stderr (`sink.Notef`), bare local canonical HTTPS URL to stdout (`sink.Dataf("%s\n", res.SelfURL)`), or standard `--json` envelope (`sink.Envelope(res, nil)`).

### 4. Best-Effort Daemon Autostart on Standard `xk hosts link`

- In `runHostsLink` (non-`--bootstrap` path in `app/backend/cmd/xk/hosts.go`), after the local daemon is healthy and Tailscale is ready (prior to or alongside completing the link, before returning success):
  - Invoke package seam `hostsLinkAutostartFn(ctx)` (defaulting to `defaultHostsLinkAutostart`).
  - `defaultHostsLinkAutostart(ctx)`:
    - Resolves `b, err := autostartBackendFn()`.
    - Calls `st, err := b.Status(ctx)` (bounded by 15 s timeout); if `st.IsActive()` is already true, returns `nil` silently (idempotent no-op).
    - Otherwise calls `b.On(ctx, autostart.OnOptions{Now: false})`.
    - On any error (unsupported platform, container without systemd, polkit refusal, missing tmux in login shell), `runHostsLink` emits `Note: could not enable daemon autostart (<err>); run 'xk daemon autostart on' manually if needed.` via `sink.Notef` and continues without failing the link.
- Keep all existing `hosts_test.go` tests isolated from real OS service managers by stubbing `hostsLinkAutostartFn` in test helpers, and add dedicated unit tests covering active no-op, inactive → enable, and failure → non-fatal warning.

### 5. Verification & PR Evidence

- Unit tests:
  - `app/backend/internal/termqr/termqr_test.go`: non-empty output, empty-input error, uniform line widths, quiet zone present, compact row count (`<= 25` rows for a standard Tailscale login URL).
  - `app/backend/internal/tailnet/enroll_test.go`: fake `Backend` tests covering interactive `NeedsLogin` URL emission + transition to `StateReady`, already-enrolled short-circuit, `NeedsMachineAuth` & `StateTailnetLock` progress notes, missing `CertDomains` error, `EnsureCert` error, `ctx` cancellation closing backend cleanly, and guaranteed `Backend.Close()` on both success and failure.
  - `app/backend/cmd/xk/hosts_link_bootstrap_test.go` + `app/backend/cmd/xk/hosts_test.go` + `app/backend/cmd/xk/tailscale_test.go`:
    - Background install fails early → cancels `Enroll` immediately, dumps log tail, returns error without starting daemon or registering peer.
    - `Enroll` finishes first → persists `tailscale.enabled: true`, tails live install log until completion, resolves installed `xk` (skipping bootstrap binary), starts daemon, runs best-effort autostart, registers peer only after daemon healthy.
    - Install finishes first → waits for `Enroll`, then hands off cleanly.
    - `Ctrl-C` / context cancellation → cancels both `Enroll` and installer process group cleanly with no lingering child processes.
    - TTY vs non-TTY vs `--quiet` QR rendering in both `pollTailscaleReady` and `--bootstrap`.
    - Standard `xk hosts link` best-effort autostart (already active no-op, enables when off, warns without failing when unsupported/errored).
    - `HEXOKIT_BOOTSTRAP_TMP` cleanup guard (removes when exe is inside tmp dir; refuses when exe is outside).
- CLI demo transcript (`app/backend/tests/demo/hosts-link-bootstrap.demo` or updated `hosts-link.demo` via `just demo --before`) capturing Before/After CLI help/validation output per Constitution § PR Evidence.
- Run `just lint`, `just test-backend-race`, `just build`, and `just test-demo`.

## Affected Memory

- `hexokit/hosts`: (modify) Document `--bootstrap` / hidden `--install-url` flags on `xk hosts link`, Go parallel orchestration (`tailnet.Enroll` + `http.Client` install script piped to `sh` with `Setpgid` + fail-fast + log tailing + installed-binary handoff + `HEXOKIT_BOOTSTRAP_TMP` cleanup), and best-effort `xk daemon autostart on` in both standard and `--bootstrap` `xk hosts link`.
- `hexokit/tailscale`: (modify) Document standalone `tailnet.Enroll` (`internal/tailnet/enroll.go`), `internal/termqr` compact UTF-8 half-block QR renderer, and TTY-gated QR display in `pollTailscaleReady` and standalone enrollment prompts.

## Impact

- **New packages/files**:
  - `app/backend/internal/termqr/termqr.go` & `termqr_test.go`
  - `app/backend/internal/tailnet/enroll.go` & `enroll_test.go`
  - `app/backend/cmd/xk/hosts_link_bootstrap.go` & `hosts_link_bootstrap_test.go`
  - `app/backend/tests/demo/hosts-link-bootstrap.demo` (or updated `hosts-link.demo`)
- **Modified files**:
  - `app/backend/go.mod`, `app/backend/go.sum` (add pure-Go `github.com/skip2/go-qrcode`)
  - `app/backend/cmd/xk/hosts.go` & `hosts_test.go`
  - `app/backend/cmd/xk/tailscale.go` & `tailscale_test.go`
  - `app/backend/cmd/xk/help_dump_test.go` (if asserting flag coverage)
  - `docs/memory/hexokit/hosts.md`, `docs/memory/hexokit/tailscale.md`
- **No frontend or desktop shell changes**: pure backend/CLI change; existing daemon HTTP endpoints (`/api/hosts/link`, `/api/tailscale/status`, `/api/health`) and `hosts.yaml` schema remain unchanged.
- **Cross-repo coordination**: Aligns with `L1` (`hexokit-site`'s `https://hexokit.com/link`), which sets `HEXOKIT_BOOTSTRAP_TMP="$tmp"` and `exec`s `"$tmp/hexokit" hosts link --bootstrap "$@"`, and remains install-strategy-agnostic by delegating to `https://hexokit.com/install`.

## Open Questions

None — all architectural, UX, security, and cross-repo contracts are locked by `fab/plans/sahil/26-12-16-fast-host-link-and-direct-install.md` and the HexoKit Constitution.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Orchestrate `xk hosts link --bootstrap` in Go, delegating toolkit install to `https://hexokit.com/install` fetched via `http.Client` and piped to `sh` via `cmd.Stdin` with `Setpgid` process-group cancellation | Locked by plan `26-12-16-fast-host-link-and-direct-install.md` § Decisions & H3 Brief and Constitution I (no shell string interpolation, explicit `exec.CommandContext` argv) | S:95 R:85 A:95 D:95 |
| 2 | Certain | Register on `<peer>` via local `POST /api/hosts/link` only after the real installed daemon is running, healthy, and `StateReady` | Locked by plan § Decisions & H3 Brief so peer's Settings → Hosts UI never displays an unreachable host mid-install | S:95 R:85 A:95 D:95 |
| 3 | Certain | Keep `internal/tailnet` a pure leaf package (no `internal/settings` import); `cmd/xk` persists `tailscale.enabled: true` via `settings.Update` under the sidecar settings lock after `tailnet.Enroll` reaches `StateReady` | Locked by Constitution II and `docs/memory/hexokit/tailscale.md` leaf-package invariant (avoids `internal/settings` ↔ `internal/tailnet` import cycle) | S:90 R:90 A:95 D:95 |
| 4 | Certain | Render both login URL and compact UTF-8 half-block QR code on stderr TTY only (suppressed on non-TTY and `--quiet`), using `term.IsTerminal` behind a testable seam | Locked by plan § Decisions & H3 Brief and existing `agent_setup.go` `isTerminal` idiom + Toolkit Principle 9 (`outputSink`) | S:95 R:90 A:95 D:90 |
| 5 | Certain | Run best-effort `daemon autostart on` (warn on failure, never fail link) on both `--bootstrap` and standard `xk hosts link`, gated behind testable seams | Locked by plan § Decisions & H3 Brief; keeps tests isolated from systemd/launchd and supports containers without systemd | S:95 R:90 A:95 D:95 |
| 6 | Certain | Skip `--auth-key-file` on `xk hosts link` | Explicitly locked by plan § Decisions ("`--auth-key-file` on `link`: Skip") | S:95 R:95 A:95 D:95 |
| 7 | Confident | Use `github.com/skip2/go-qrcode` (pure Go, zero-CGO, zero transitive deps) behind `internal/termqr` with `qrcode.Low` + 2-module quiet zone | Plan suggests `rsc.io/qr` or `skip2/go-qrcode`; `skip2/go-qrcode` is pure Go, exposes `Bitmap() [][]bool` cleanly, and is encapsulated inside `internal/termqr` so it is trivially swappable | S:75 R:90 A:80 D:65 |
| 8 | Confident | Clean up `HEXOKIT_BOOTSTRAP_TMP` on exit only when it is a non-empty absolute path containing the running bootstrap executable | Aligns with plan `L1` contract (`HEXOKIT_BOOTSTRAP_TMP="$tmp"`) while failing safe against an accidentally mis-set env var (Constitution I) | S:75 R:85 A:80 D:70 |
| 9 | Confident | Document `--bootstrap` in `xk hosts link --help` and hide `--install-url` (`MarkHidden`) as an internal/test seam | Plan specifies "hidden/documented `--bootstrap` flag (and `--install-url` hidden test seam defaulting to `https://hexokit.com/install`)"; documenting `--bootstrap` improves discoverability while keeping `--install-url` out of user help | S:70 R:90 A:80 D:65 |

9 assumptions (6 certain, 3 confident, 0 tentative, 0 unresolved).
