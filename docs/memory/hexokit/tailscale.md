---
type: memory
description: "Embedded tsnet substrate in rk (internal/tailnet, standalone tailnet.Enroll), HTTP routes, /ws/state event: tailscale, internal/termqr TTY-gated QR prompts, xk tailscale and xk whoami CLI commands, and the verdict-neutral xk doctor tailscale row."
---
# Embedded Tailscale (`tsnet`)

**Domain**: run-kit

## Overview

`internal/tailnet` embeds `tailscale.com/tsnet` directly in `rk` so every HexoKit host can serve itself over HTTPS (`https://hk-<host>.<tailnet>.ts.net`) without system `tailscaled`, port-443 conflicts, or root privileges. The substrate is opt-in (`tailscale.enabled: false` by default) and serves the daemon's existing chi router over `tsnet.Server.ListenTLS("tcp", ":443")` behind a fail-closed `WhoIs` guard.

## Requirements

### Requirement: State-home asset storage and pure leaf package boundary
`apphome.TailnetDir()` resolves `${XDG_STATE_HOME:-$HOME/.local/state}/<resolved>/tsnet` (`stateLeaf("tsnet")`). `internal/tailnet` creates the directory with mode `0700` before starting `tsnet` so node private keys stay out of dotfiles-managed `~/.config`. `internal/tailnet` MUST remain a pure leaf package with zero imports on `internal/settings` or `internal/tmux`; `settings.Settings.TailscaleConfig()` projects configuration into `tailnet.Config`.

### Requirement: Closed-set State enum, Status snapshot, and validation
`tailnet.State` is a named closed set with `ParseState(string) (State, error)` covering `off`, `starting`, `needs_login`, `needs_approval`, `tailnet_lock`, `waiting_cert`, `ready`, and `error`. `Status` is the immutable wire snapshot carrying state, desired/assigned hostnames, suffix detection (`HostnameSuffixed`), `fqdn`, `url` (populated only in `StateReady`), `authUrl`, `lockCommand`, `account`, `tailnet`, `allowTailnetMembers`, `tagged`, `hostTailscaleServeUrl`, `canonicalUrl`, `error`, `hint`, and `docsUrl`.

- `ValidateHostname(s)` enforces a non-empty RFC 1123 single DNS label (`1..63` chars, `[a-z0-9-]`, starting and ending with `[a-z0-9]`, no dots).
- `DefaultHostname(osHostname)` derives `hk-<sanitized-first-label>` (lowercased, invalid runs collapsed to `-`, trimmed, capped at 63 chars, falling back to `"hk-host"`).
- `DefaultHostnameFrom(instanceName, osHostname)` derives `hk-<sanitized>` from `instanceName` first (replacing non-`[a-z0-9]` runes including dots and spaces with `-` without dot-splitting), falling back to `DefaultHostname(osHostname)` when `instanceName` sanitizes empty, then `"hk-host"`. Every output satisfies `ValidateHostname`.
- `ValidateControlURL(s)` enforces a bare `http`/`https` URL with a non-empty host and no whitespace, userinfo, query string, or fragment.

#### Scenario: Hostname derivation prefers `instance_name` over OS hostname
- **GIVEN** `instanceName` `"ws-03"` and `osHostname` `"Loom2.local"`
- **WHEN** `DefaultHostnameFrom(instanceName, osHostname)` runs
- **THEN** it returns `"hk-ws-03"`, which passes `ValidateHostname`
- **AND** when `instanceName` is empty or punctuation-only (`"!!!"`), it falls back to `"hk-loom2"`

### Requirement: Fail-closed WhoIs guard on the tsnet listener
`WhoIsMiddleware` wraps ONLY the `http.Server` bound to `tsnet.Server.ListenTLS("tcp", ":443")` — the daemon's loopback listener is untouched. Every `tsnet` request undergoes a `5 s` bounded `WhoIs` lookup:
1. Missing lookup, error, nil caller, or zero identity returns `403 {"error":"tailnet identity unavailable"}`.
2. Tagged self nodes (`self.Tagged`) and `allow_tailnet_members: true` admit any tailnet-identified caller (`caller.UserID != 0 || caller.Tagged`).
3. Owner-only default admits ONLY when `self.UserID != 0 && caller.UserID == self.UserID`; otherwise logs `callerTagged` and returns HTTP `403` using content negotiation (`wantsHTML(r)`):
   - **JSON** (`/api/*`, `/mcp`, `/ws/*`, empty/`*/*` `Accept`, `text/html;q=0`, or `Accept` preferring `application/json`): returns `403` `application/json` with `"error": "forbidden: tailscale access restricted to node owner"` and an additive `"hint"` (tailored to tagged callers with both the Tailscale admin console URL and `xk settings set tailscale.allow_tailnet_members true`, or directing untagged non-owner callers to `xk settings set tailscale.allow_tailnet_members true`).
   - **HTML** (non-API/MCP/WS requests whose `Accept` prefers `text/html`): returns `403` `text/html; charset=utf-8` with `X-Content-Type-Options: nosniff`, rendering a self-contained, zero-script, zero-external-asset, dark/light-aware monospace page via package-compiled `html/template` with HTML-escaped caller/owner identities, tagged vs. untagged cause copy, and both remediation options without guessing Tailscale tag names. (261215-t3lt-tailscale-whois-403-and-short-link)

`WhoIsMiddleware` tags each admitted request context with both a per-request completion channel (`tsnetRequestKey{}`) closed when `ServeHTTP` returns — allowing `tsnet`-originated mutations (`ApplyConfig`, `Logout`, `Login`, `Rename`, `Retry`) to flush their `200 OK` response before tearing down or restarting the `tsnet` TLS server — and the authenticated `*CallerIdentity` (carrying `UserID`, `LoginName`, `Tagged`, `ComputedName`, and dot-trimmed `NodeName` populated from `res.Node` in `tsnetBackend.WhoIs`), readable by downstream handlers via `tailnet.CallerIdentityFromContext(ctx)` (consumed by `/ws/terminals` peer-name resolution in `api/peer_resolver.go`).

#### Scenario: Owner-only default vs tailnet members and tagged-caller 403 negotiation
- **GIVEN** a non-tagged node owned by `UserID: 100` with `tailscale.allow_tailnet_members: false`
- **WHEN** a request arrives from `UserID: 200` or a tagged device over the `tsnet` listener
- **THEN** `WhoIsMiddleware` responds `403` without invoking `next`, serving self-contained HTML for browser `Accept: text/html` navigations on `/` and JSON (`error` + `hint`) for `/api/*`, `/mcp`, `/ws/*`, and non-HTML clients
- **AND** flipping `allow_tailnet_members` to `true` admits the caller immediately without restarting the backend

### Requirement: Cert-gated Manager lifecycle and live operations
`tailnet.Manager` wraps an injectable `Backend` seam (`backend_tsnet.go` adapts `*tsnet.Server` + `*local.Client`, reading `TailnetLockStatus` and `WhoIs`) and runs the state machine asynchronously so Tailscale outages, login prompts, or ACME errors never block or fail the loopback daemon:

- `Enabled: false` → `StateOff`, zero `tsnet` startup or Tailscale network traffic.
- `NeedsLogin` → `StateNeedsLogin` with `authUrl`.
- `NeedsMachineAuth` → `StateNeedsApproval` with `docsUrl` pointing to `https://login.tailscale.com/admin/machines`.
- Unsigned Tailnet Lock node → `StateTailnetLock` with `lockCommand: "tailscale lock sign <nodeKey>"`.
- `Running` with empty `CertDomains` → `StateError` with MagicDNS/HTTPS hint and `docsUrl: "https://login.tailscale.com/admin/dns"`.
- `Running` with cert domain → `StateWaitingCert` (`url` stays empty) until `EnsureCert` (`90 s` timeout) and `ListenTLS("tcp", ":443")` succeed → `StateReady` with `url: "https://<fqdn>"` and `canonicalUrl: "https://<fqdn>"`.
- `ApplyConfig`: handles live `Enabled` toggle (disable shuts down server/listener without calling `Logout` or deleting `<state>/tsnet`), live `AllowTailnetMembers` flip without restart, live `Hostname` rename when signed in (computing effective `hk-*` hostnames so `""` ↔ derived default is a no-op, resets pass the derived default rather than `""`, and `HostnameSuffixed` clears to `false` whenever `desired` changes until post-`SetHostname` evaluation runs), and `ControlURL` changes via backend restart. Halted supervisors (`isDoneClosed(runDone)`) restart cleanly on re-apply.
- `SetInstanceName(instanceName)`: initializes `defaultHostname` from `ManagerOptions.InstanceName` via `DefaultHostnameFrom` (populated from `settings.Load().InstanceName` in `setupTailscale`) and accepts live `instance_name` updates from `POST /api/settings` and `watchTailscaleSettings`. Updates `defaultHostname` and emits updated `StateOff` status ONLY when `tsnet` is off and pre-enrollment (`!m.cfg.Enabled && isDoneClosed(m.runDone) && m.status.State == StateOff && !hasEnrolledState(m.stateDir)`, checking for non-empty `tailscaled.state`); when `tsnet` is running or already enrolled, it is a strict no-op and never invokes `backend.SetHostname` or mutates live `DesiredHostname`.
- `Login(ctx, authKey)`: returns `ErrDisabled` (`409`) when disabled; accepts optional one-shot `authKey` without persisting to `config.yaml` or logging.
- `Logout(ctx)`: invokes `backend.Logout`, shuts down the TLS server and backend, deletes enrolled state under `<state>/tsnet`, and transitions to `StateOff` (persisting `tailscale.enabled: false` via `POST /api/tailscale/logout`).
- `Rename(ctx, hostname)`: validates, updates `DesiredHostname` (empty reverts to derived default), clears `HostnameSuffixed` to `false` when `desired` changes (leaving `HostnameSuffixed = true` exclusively to post-`SetHostname` `extractRunningIdentity` snapshot evaluation), invokes `SetHostname`, and refreshes status/cert live. (261219-pfxg-settings-hosts-cleanup-sync)
- `Retry(ctx)`: returns `ErrDisabled` when disabled; re-evaluates readiness or restarts a halted backend.
- `Close(ctx)`: sets closed, stops the active supervisor, and waits for pending detached post-request teardowns bounded by `ctx`.
- `Backend.Dial(ctx, network, addr)` (`tsnetBackend.Dial` delegating to `b.srv.Dial`) and `Manager.CanDial()` / `Manager.DialContext(ctx, network, addr)`: acquire `m.mu.RLock()` only to verify `!m.closed && m.cfg.Enabled && m.status.State == StateReady && m.backend != nil` and capture the active backend, releasing `m.mu` before dialing (`ErrDisabled` / `ErrNotReady` when inactive).

### Requirement: Standalone in-process enrollment (`tailnet.Enroll`)
`internal/tailnet/enroll.go` exposes `Enroll(ctx context.Context, opts EnrollOptions) (Status, error)` to run embedded `tsnet` enrollment in-process without `tmux`, a running daemon, an HTTP server, or `ListenTLS`, while keeping `internal/tailnet` a pure leaf package with zero imports on `internal/settings` or `internal/tmux`. `Enroll` creates `opts.StateDir` with mode `0700`, starts `Backend` (`newTSNetBackend` by default), subscribes to `WatchBus` + `Status` (with `100 ms` fallback polling when `WatchBus` is unavailable), emits deduplicated `Status` transitions via `opts.OnProgress` (`StateStarting`, `StateNeedsLogin` calling `StartLoginInteractive` once if initial `AuthURL` is empty, `StateNeedsApproval`, `StateTailnetLock`, `StateWaitingCert`, `StateReady`), shares `extractRunningIdentity` and `tailnetLockSignCommand` with `Manager`, provisions the HTTPS certificate via `EnsureCert` bounded by `CertTimeout` (default `90 s`), short-circuits when `<state>/tsnet` is already enrolled without requiring interactive login, and ALWAYS calls `Backend.Close()` via `defer` on every return path (success, error, or context cancellation) so `<state>/tsnet` file locks release before any daemon starts. (261216-of4v-fast-hosts-link-bootstrap-qr)

### Requirement: Host tailscale serve coexistence probe and CanonicalURL precedence
`DetectHostTailscaleServe(ctx, listenPort)` probes `tailscale serve status --json` using `exec.CommandContext` with a `3 s` timeout and explicit argv slice (`exec.LookPath("tailscale")` gated), matching `:443` `Web` (or `Foreground.*.Web`) handlers whose `"/"` `Proxy` targets `127.0.0.1:<listenPort>`, `localhost:<listenPort>`, or `[::1]:<listenPort>`. Missing binary, errors, timeouts, and non-matches return `""` silently (DEBUG log). `Manager` probes at `Start` and refreshes on state transitions (`ApplyConfig` disable, `Logout`, `evaluateBackend`) so `GET /api/health` never executes subprocesses. `Status.CanonicalURL` precedence is `tsnet` `StateReady` `URL` → `HostTailscaleServeURL` → `""`.

### Requirement: `xk tailscale` and `xk whoami` CLI commands and `xk doctor` row
`app/backend/cmd/xk/tailscale.go` provides the `tailscale` subcommand tree (`on`, `off`, `logout`, `status`, `rename`) talking to the running daemon over HTTP at `resolveOrigin(ctx)` with bounded timeouts, client-side validation (exit `2` via `usageArgs` / `usageError`), and `outputSink.Envelope` for `--json` wrapping `tailnet.Status`:

- `on [--hostname NAME] [--auth-key-file FILE] [--control-url URL] [--allow-tailnet-members] [--no-wait] [--timeout DURATION] [--json]`: sends `POST /api/settings` with `"tailscale.enabled": true` and only explicitly changed optional keys; reads auth keys strictly from a file or stdin (`"-"`, 64 KiB cap) and posts them to `POST /api/tailscale/login` without logging or persisting; polls `GET /api/tailscale/status` via shared `tailscaleProgressReporter` (`//exhaustive:enforce` over `tailnet.State`, also used by `xk hosts link --bootstrap`) until `tailnet.StateReady` (streaming deduplicated login URL, Tailnet Lock command, approval URL, and cert wait notes to stderr, and appending a compact UTF-8 half-block QR block from `internal/termqr.RenderUTF8` via `writeTailscaleAuthPrompt` if and only if `isStderrTTYFn` returns `true` using `term.IsTerminal` on `*os.File` and `--quiet` is off) and prints the ready URL on stdout (unless `--no-wait`). (261216-of4v-fast-hosts-link-bootstrap-qr)
- `off [--json]`: posts `{"tailscale.enabled": false}` to `/api/settings` (preserving `<state>/tsnet` node keys) idempotently.
- `logout [--json]`: non-interactively posts to `/api/tailscale/logout` to sign out and clear enrolled node state.
- `status [--json]`: queries `GET /api/tailscale/status` and degrades gracefully (exit `0`) to local `settings.Load()` state (`DefaultHostnameFrom(cur.InstanceName, host)` when `tailscale.hostname` is unset) with an `'xk daemon start'` hint when the daemon is unreachable.
- `rename <name> [--json]`: validates the RFC 1123 DNS label client-side and posts `{"hostname": name}` to `/api/tailscale/rename`.

`app/backend/cmd/xk/whoami.go` exposes `xk whoami [--json]` with closed-set `whoamiTransport` (`tsnet` | `tailscale-serve` | `local-only`, enforced by `parseWhoamiTransport` / `UnmarshalText`), probing `/api/health` and `/api/tailscale/status` under a `3 s` bound and degrading to `local-only` (exit `0`) when the daemon is stopped. When `instance_name` is unset, `Name` defaults to `shortHostLabel(Hostname)` (first DNS label before `.`, preserving IP literals and explicit `instance_name` values verbatim) while JSON `hostname` preserves the raw OS/health hostname. Non-JSON output writes only the bare canonical URL to stdout (`Dataf`, empty when `local-only`) and labeled metadata (`MCP`, `Name`, `Transport`) to stderr (`Notef`, dropped by `-q`/`--quiet` without changing exit codes), while `xk url` remains strictly bind-derived. (261217-8dh7-short-host-label-default)

`app/backend/cmd/xk/doctor.go` includes a verdict-neutral (`OK: true`) `"tailscale"` row immediately after `"mcp route"`, backed by `tailscaleDoctorStatusFn` (`2 s` HTTP probe, stubbed in `main_test.go`) and pure `tailscaleDoctorCheckFrom` (`//exhaustive:enforce` over all 8 `tailnet.State` values plus host `tailscale serve` coexistence and daemon-down disabled/enabled branches) (261212-9ep1-tailscale-whoami-cli-doctor).

#### Scenario: `xk whoami -q` and `xk tailscale on` cert-gated output
- **GIVEN** a running daemon whose `tsnet` listener reaches `StateReady` at `https://hk-loom2.tail1234.ts.net`
- **WHEN** `xk whoami -q` runs
- **THEN** stdout is `https://hk-loom2.tail1234.ts.net\n`, stderr is empty, and exit code is `0`
- **AND** `xk tailscale on` emits that URL to stdout only once `StateReady` is reached

## Design Decisions

### Pure leaf `internal/tailnet` package
**Decision**: Keep `internal/tailnet` free of imports on `internal/settings` and `internal/tmux`; pass settings in via `tailnet.Config` produced by `settings.Settings.TailscaleConfig()`.
**Why**: `internal/settings` imports `tailnet.ValidateHostname` and `tailnet.ValidateControlURL` for its registry entries; importing `settings` back would create an import cycle (matching `internal/openaimcp` and `internal/gui`).
**Rejected**: Duplicating DNS-label and control-URL validators in `internal/validate` and `internal/tailnet` (risks drift).
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

### Cert-gated readiness over listener-first
**Decision**: Keep `Status.State` at `StateWaitingCert` with empty `URL` until `EnsureCert` (`CertPair`) and `ListenTLS` both succeed.
**Why**: Reporting `ready` before Let's Encrypt certificate provisioning completes causes immediate TLS failures on first load.
**Rejected**: Marking `ready` as soon as `ipn.Running` is reached (exposes unprovisioned endpoints).
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

### Request-completion-deferred teardown on `tsnet`-originated mutations
**Decision**: `WhoIsMiddleware` tags request contexts with a completion channel; mutations arriving over `tsnet` detach server/backend teardown (and defer post-request `triggerEval` / `Logout` cleanup) until `ServeHTTP` finishes, with `pendingTeardown` serializing any subsequent supervisor start against `<state>/tsnet`.
**Why**: Calling `http.Server.Shutdown` synchronously from inside a handler running on that same `http.Server` self-deadlocks for the full shutdown timeout and drops the HTTP `200 OK` response before it flushes.
**Rejected**: Synchronous shutdown on all callers (deadlocks `tsnet`-hosted Settings/tailscale control requests); immediately closing `tsnet.Server` without waiting for `ServeHTTP` (truncates the `200 OK` response).
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

### HTTP-to-daemon control for `xk tailscale` with read-only offline fallback
**Decision**: Mutating `xk tailscale` verbs (`on`, `off`, `logout`, `rename`) talk to the running daemon over HTTP at `resolveOrigin(ctx)` and fail operationally naming `'xk daemon start'` when unreachable, while read-only surfaces (`xk tailscale status`, `xk whoami`, `xk doctor` `tailscale` row) degrade cleanly to local config/state when the daemon is stopped.
**Why**: `tsnet` runs in-process inside the daemon, so enrollment, auth URLs, ACME cert readiness, and `WhoIs` listeners only exist while the daemon runs, whereas read-only checks match Toolkit Principle 8 and sibling status commands.
**Rejected**: Writing `config.yaml` directly from `xk tailscale on|off` when the daemon is stopped (splits write semantics between live HTTP and offline file writes and cannot surface login URLs or cert readiness).
*Introduced by*: 261212-9ep1-tailscale-whoami-cli-doctor

### `xk whoami` stdout-data / stderr-metadata split with `-q` root shorthand
**Decision**: `xk whoami` writes only the bare canonical URL to stdout (`Dataf`, empty when `local-only`) and labeled metadata (`MCP`, `Name`, `Transport`) to stderr (`Notef`), paired with `-q` as the shorthand for root's persistent `--quiet` flag.
**Why**: Both `url=$(xk whoami -q)` and `url=$(xk whoami)` capture the canonical URL without parsing labels, `--quiet` suppresses metadata without changing exit codes (Toolkit Principle 9), and `-q` has zero shorthand conflicts across `cmd/xk/`.
**Rejected**: Printing multi-line labeled output on stdout and altering format under `--quiet` (violates Principle 2's stdout-is-data rule and breaks bare command substitution).
*Introduced by*: 261212-9ep1-tailscale-whoami-cli-doctor

### Pure leaf `internal/termqr` with half-block UTF-8 packing
**Decision**: Implement terminal QR rendering as a pure-Go, zero-CGO leaf package (`internal/termqr`) wrapping `github.com/skip2/go-qrcode` at `qrcode.Low` with a 2-module light quiet zone and half-block UTF-8 packing (`▀`, `▄`, `█`, ` `), gated at the CLI boundary via `isStderrTTYFn` (`term.IsTerminal`).
**Why**: Halves vertical height (~15–19 rows instead of 35+ rows) so both the login URL and scannable QR fit in a standard 24-row terminal without scrolling, keeps non-TTY logs and `--quiet` pipelines clean, and avoids CGO or ANSI color dependencies.
**Rejected**: Full-block double-width rendering (scrolls past 24-row terminals); emitting QR unconditionally on non-TTY streams (corrupts machine/log output).
*Introduced by*: 261216-of4v-fast-hosts-link-bootstrap-qr

### Pure leaf `tailnet.Enroll` with caller-side `settings.Update`
**Decision**: Implement standalone enrollment in `internal/tailnet/enroll.go` without importing `internal/settings`, and persist `tailscale.enabled: true` in `cmd/xk/hosts_link_bootstrap.go` via `settings.Update` once `StateReady` is reached.
**Why**: Preserves the leaf-package invariant that prevents an `internal/settings` ↔ `internal/tailnet` import cycle while ensuring `config.yaml` is written under the sidecar settings lock (Constitution II) before the newly installed daemon boots.
**Rejected**: Calling `settings.Update` inside `internal/tailnet/enroll.go` (creates a circular import); leaving `tailscale.enabled` false until after daemon start (causes redundant restart/re-enrollment).
*Introduced by*: 261216-of4v-fast-hosts-link-bootstrap-qr

### Content-negotiated non-owner 403 over raw JSON or relaxing owner-only default
**Decision**: Keep `WhoIsMiddleware` fail-closed owner-only by default and negotiate self-contained `html/template` HTML vs. backward-compatible JSON (+ additive `hint`) on non-owner 403 rejections.
**Why**: Admitting tagged callers by default exposes untagged developer laptops on shared tailnets with `tagOwners` and wide-open ACLs; content negotiation gives browsers and Desktop Shell actionable remediation while preserving JSON contracts on `/api/*`, `/mcp`, `/ws/*`, and CLI callers.
**Rejected**: Auto-admitting `caller.Tagged` (security regression on shared tailnets); guessing a tag like `tag:dev` (org-specific taxonomies vary); returning HTML unconditionally (breaks API/CLI JSON parsers).
*Introduced by*: 261215-t3lt-tailscale-whois-403-and-short-link

### Clear `HostnameSuffixed` on pending hostname changes
**Decision**: Clear `Status.HostnameSuffixed` to `false` in `Manager.Rename` and `Manager.ApplyConfig` whenever `desired` changes, leaving `HostnameSuffixed = true` exclusively to post-`SetHostname` `extractRunningIdentity` evaluation.
**Why**: Comparing the new `desired` against the pre-rename `AssignedHostname` before Tailscale processes `SetHostname` reports a false-positive collision warning on every rename (and returns `HostnameSuffixed: true` immediately over `tsnet`-deferred calls).
**Rejected**: Setting `cur.HostnameSuffixed = cur.AssignedHostname != desired` synchronously during `Rename` / `ApplyConfig`.
*Introduced by*: 261219-pfxg-settings-hosts-cleanup-sync
