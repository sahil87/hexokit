---
type: memory
description: "Embedded tsnet substrate in rk (internal/tailnet): state-home node keys, closed-set State enum and hostname/control-URL validation, fail-closed WhoIs middleware on the tsnet TLS listener, cert-gated readiness state machine, host tailscale serve coexistence probe, canonicalUrl precedence, HTTP routes, and /ws/state event: tailscale."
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
- `ValidateControlURL(s)` enforces a bare `http`/`https` URL with a non-empty host and no whitespace, userinfo, query string, or fragment.

#### Scenario: Hostname derivation from OS hostname
- **GIVEN** `osHostname` `"Loom2.local"`
- **WHEN** `DefaultHostname(osHostname)` runs
- **THEN** it returns `"hk-loom2"`, which passes `ValidateHostname`

### Requirement: Fail-closed WhoIs guard on the tsnet listener
`WhoIsMiddleware` wraps ONLY the `http.Server` bound to `tsnet.Server.ListenTLS("tcp", ":443")` — the daemon's loopback listener is untouched. Every `tsnet` request undergoes a `5 s` bounded `WhoIs` lookup:
1. Missing lookup, error, nil caller, or zero identity returns `403 {"error":"tailnet identity unavailable"}`.
2. Tagged self nodes (`self.Tagged`) and `allow_tailnet_members: true` admit any tailnet-identified caller (`caller.UserID != 0 || caller.Tagged`).
3. Owner-only default admits ONLY when `self.UserID != 0 && caller.UserID == self.UserID`; otherwise returns `403 {"error":"forbidden: tailscale access restricted to node owner"}`.

`WhoIsMiddleware` tags each admitted request context with a per-request completion channel (`tsnetRequestKey{}`) closed when `ServeHTTP` returns, allowing `tsnet`-originated mutations (`ApplyConfig`, `Logout`, `Login`, `Rename`, `Retry`) to flush their `200 OK` response before tearing down or restarting the `tsnet` TLS server.

#### Scenario: Owner-only default vs tailnet members
- **GIVEN** a non-tagged node owned by `UserID: 100` with `tailscale.allow_tailnet_members: false`
- **WHEN** a request arrives from `UserID: 200` over the `tsnet` listener
- **THEN** `WhoIsMiddleware` responds `403` without invoking `next`
- **AND** flipping `allow_tailnet_members` to `true` admits `UserID: 200` immediately without restarting the backend

### Requirement: Cert-gated Manager lifecycle and live operations
`tailnet.Manager` wraps an injectable `Backend` seam (`backend_tsnet.go` adapts `*tsnet.Server` + `*local.Client`, reading `TailnetLockStatus` and `WhoIs`) and runs the state machine asynchronously so Tailscale outages, login prompts, or ACME errors never block or fail the loopback daemon:

- `Enabled: false` → `StateOff`, zero `tsnet` startup or Tailscale network traffic.
- `NeedsLogin` → `StateNeedsLogin` with `authUrl`.
- `NeedsMachineAuth` → `StateNeedsApproval` with `docsUrl` pointing to `https://login.tailscale.com/admin/machines`.
- Unsigned Tailnet Lock node → `StateTailnetLock` with `lockCommand: "tailscale lock sign <nodeKey>"`.
- `Running` with empty `CertDomains` → `StateError` with MagicDNS/HTTPS hint and `docsUrl: "https://login.tailscale.com/admin/dns"`.
- `Running` with cert domain → `StateWaitingCert` (`url` stays empty) until `EnsureCert` (`90 s` timeout) and `ListenTLS("tcp", ":443")` succeed → `StateReady` with `url: "https://<fqdn>"` and `canonicalUrl: "https://<fqdn>"`.
- `ApplyConfig`: handles live `Enabled` toggle (disable shuts down server/listener without calling `Logout` or deleting `<state>/tsnet`), live `AllowTailnetMembers` flip without restart, live `Hostname` rename when signed in (computing effective `hk-*` hostnames so `""` ↔ derived default is a no-op and resets pass the derived default rather than `""`), and `ControlURL` changes via backend restart. Halted supervisors (`isDoneClosed(runDone)`) restart cleanly on re-apply.
- `Login(ctx, authKey)`: returns `ErrDisabled` (`409`) when disabled; accepts optional one-shot `authKey` without persisting to `config.yaml` or logging.
- `Logout(ctx)`: invokes `backend.Logout`, shuts down the TLS server and backend, deletes enrolled state under `<state>/tsnet`, and transitions to `StateOff` (persisting `tailscale.enabled: false` via `POST /api/tailscale/logout`).
- `Rename(ctx, hostname)`: validates, updates desired hostname (empty reverts to derived default), invokes `SetHostname`, and refreshes status/cert live.
- `Retry(ctx)`: returns `ErrDisabled` when disabled; re-evaluates readiness or restarts a halted backend.
- `Close(ctx)`: sets closed, stops the active supervisor, and waits for pending detached post-request teardowns bounded by `ctx`.

### Requirement: Host tailscale serve coexistence probe and CanonicalURL precedence
`DetectHostTailscaleServe(ctx, listenPort)` probes `tailscale serve status --json` using `exec.CommandContext` with a `3 s` timeout and explicit argv slice (`exec.LookPath("tailscale")` gated), matching `:443` `Web` (or `Foreground.*.Web`) handlers whose `"/"` `Proxy` targets `127.0.0.1:<listenPort>`, `localhost:<listenPort>`, or `[::1]:<listenPort>`. Missing binary, errors, timeouts, and non-matches return `""` silently (DEBUG log). `Manager` probes at `Start` and refreshes on state transitions (`ApplyConfig` disable, `Logout`, `evaluateBackend`) so `GET /api/health` never executes subprocesses. `Status.CanonicalURL` precedence is `tsnet` `StateReady` `URL` → `HostTailscaleServeURL` → `""`.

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
