# Plan: Embedded tsnet Substrate, Settings Keys, WhoIs Guard, SSE & Canonical URL (R1)

**Change**: 261212-xt9x-embedded-tsnet-substrate
**Intake**: `intake.md`

## Requirements

### Non-Goals

- CLI subcommands (`xk tailscale`, `xk whoami`, `xk doctor` row) — deferred to R2.
- Shared host-list store (`hosts.yaml`), `xk hosts`, `--host` lookup, `/api/hosts` — deferred to R3.
- Frontend `Settings → Remote` UI tab and palette entries — deferred to R4.
- Desktop Shell `hosts.yaml` alignment and `runkitShell` preload bridge — deferred to R5.
- Tailnet peer auto-discovery / scanning — explicitly excluded by plan Decisions.
- Changing `rk url` (stays strictly bind-derived) or `remotes.yaml` schema v1 — explicitly excluded.

### Design Decisions

#### Pure Leaf `internal/tailnet` Package
**Decision**: Keep `internal/tailnet` free of imports on `internal/settings` and `internal/tmux`; pass settings into `Manager` via a local `tailnet.Config` struct.
**Why**: `internal/settings` needs `tailnet.ValidateHostname` and `tailnet.ValidateControlURL` in its registry entries; importing `settings` from `tailnet` would create an import cycle (matching the `internal/openaimcp` and `internal/gui` leaf-package pattern).
**Rejected**: Duplicating DNS-label and control-URL validators in `internal/validate` and `internal/tailnet` (risks drift).
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

#### Value-Preserving `mcp.OriginPolicy.WithDynamicOrigins`
**Decision**: Add an optional `extra func() []string` field to `mcp.OriginPolicy` via `WithDynamicOrigins(fn func() []string) OriginPolicy`.
**Why**: Keeps `OriginPolicy` a backwards-compatible value type so every existing `NewOriginPolicy` caller and test stays untouched while allowing `rk serve` to feed `tsnet`'s live `ready` FQDN origin dynamically with zero restart.
**Rejected**: Replacing `OriginPolicy` with a mutex-backed pointer struct (forces churn across all call sites and tests) or recreating the entire MCP HTTP handler on every `tsnet` state transition.
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

#### `canonicalUrl` Carried on `/ws/state` via `event: tailscale`
**Decision**: Deliver live `canonicalUrl` to `/ws/state` clients via the host-global `event: tailscale` slot (replayed immediately after client `hello` and broadcast change-only on transitions), alongside optional `canonicalUrl` on `GET /api/health`.
**Why**: `api/state_ws.go` has no server→client `hello` frame (client sends `hello`, server immediately replays cached global slots), and `event: version` is static startup metadata while `canonicalUrl` changes live as `tsnet` turns on, renames, or stops.
**Rejected**: Adding a new server→client `hello` frame (protocol change) or mutating the static `event: version` slot.
*Introduced by*: 261212-xt9x-embedded-tsnet-substrate

### Tailscale Substrate: State Home & Dependency

#### R1: State-home asset directory and `tailscale.com` dependency
`app/backend/go.mod` SHALL add `tailscale.com` (`tsnet`, `client/local`, `ipn`, `tailcfg`). `internal/apphome` SHALL expose `TailnetDir() (string, error)` resolving `${XDG_STATE_HOME:-$HOME/.local/state}/<resolved>/tsnet` via `stateLeaf("tsnet")`. `internal/tailnet` SHALL create the directory with mode `0700` before starting `tsnet` so node private keys stay in the state home (never dotfiles-managed `~/.config`).

- **GIVEN** `XDG_STATE_HOME` set to a temporary directory
- **WHEN** `apphome.TailnetDir()` is called
- **THEN** it returns `<XDG_STATE_HOME>/hexokit/tsnet` (or legacy `run-kit/tsnet` on an unmigrated install per `apphome` dual-read rules)

### Tailscale Substrate: Types & Validation

#### R2: Closed-set `State` enum, `Status` snapshot, and hostname/control-URL validation
`internal/tailnet` SHALL define a named closed-set `State` type with constants `StateOff` (`"off"`), `StateStarting` (`"starting"`), `StateNeedsLogin` (`"needs_login"`), `StateNeedsApproval` (`"needs_approval"`), `StateTailnetLock` (`"tailnet_lock"`), `StateWaitingCert` (`"waiting_cert"`), `StateReady` (`"ready"`), and `StateError` (`"error"`), plus `ParseState(string) (State, error)`.
`ValidateHostname(string) string` SHALL accept RFC 1123 lowercase single DNS labels (1–63 chars, `[a-z0-9-]`, starting and ending with `[a-z0-9]`, no dots) and return an error message string otherwise.
`DefaultHostname(osHostname string) string` SHALL derive `hk-<sanitized-first-label>` (lowercase, invalid runs collapsed to `-`, trimmed, capped at 63 chars, falling back to `"hk-host"`).
`ValidateControlURL(string) string` SHALL accept bare `http`/`https` URLs with a non-empty host and no userinfo, query, or fragment, and return an error message string otherwise.

- **GIVEN** `osHostname = "Loom2.local"`
- **WHEN** `DefaultHostname(osHostname)` runs
- **THEN** it returns `"hk-loom2"`
- **AND** `ValidateHostname("hk-loom2")` returns `""` while `ValidateHostname("Bad.Name")` and `ValidateHostname("-bad")` return non-empty error messages

### Tailscale Substrate: WhoIs Access Control

#### R3: Fail-closed `WhoIs` middleware scoped strictly to the `tsnet` listener
`WhoIsMiddleware` SHALL guard the HTTP server bound to `tsnet`'s `:443` TLS listener and SHALL NOT be attached to the daemon's loopback/main chi router. Every request arriving over `tsnet` MUST pass a bounded-timeout `WhoIs` lookup (`5 s`):
1. Lookup error or nil caller → `403 Forbidden` JSON `{"error":"tailnet identity unavailable"}` (fail-closed).
2. Tagged enrolled node (`self.Tagged == true`) → admit any tailnet-identified caller (`caller.UserID != 0 || caller.Tagged`).
3. `allowMembers() == true` (`tailscale.allow_tailnet_members: true`) → admit any tailnet-identified caller (`caller.UserID != 0 || caller.Tagged`).
4. Default (owner-only) → admit ONLY when `self.UserID != 0 && caller.UserID == self.UserID`; otherwise `403 Forbidden` JSON `{"error":"forbidden: tailscale access restricted to node owner"}`.

- **GIVEN** a non-tagged node owned by `UserID: 100` with `allowMembers = false`
- **WHEN** a request arrives from `UserID: 200` over the `tsnet` listener
- **THEN** `WhoIsMiddleware` responds `403` and does not invoke `next`
- **AND** when `allowMembers` flips to `true`, a request from `UserID: 200` passes to `next`
- **AND** a request from `UserID: 100` passes under both settings

### Tailscale Substrate: Cert-Gated State Machine & Manager

#### R4: Cert-gated `Manager` lifecycle, diagnostics, and live operations
`tailnet.Manager` SHALL wrap an injectable `Backend` seam (with a real `*tsnet.Server` + `*local.Client` implementation in `backend_tsnet.go`) and drive the explicit state machine:
- Off by default (`Enabled: false` → `StateOff`, zero Tailscale network activity).
- Fail-soft startup: starting `tsnet` runs asynchronously so a Tailscale outage, auth requirement, or cert error NEVER prevents the local loopback daemon from serving.
- `NeedsLogin` → `StateNeedsLogin` with `AuthURL`.
- `NeedsMachineAuth` → `StateNeedsApproval` with remediation `Hint` and `DocsURL: "https://login.tailscale.com/admin/machines"`.
- Unsigned Tailnet Lock node → `StateTailnetLock` with `LockCommand: "tailscale lock sign <nodeKey>"` and `Hint`.
- `Running` with empty `CertDomains` → `StateError` with MagicDNS/HTTPS hint and `DocsURL: "https://login.tailscale.com/admin/dns"`.
- `Running` with cert domain → `StateWaitingCert` (never `StateReady` and `URL` stays empty until `CertPair` succeeds and TLS `:443` listener is serving) → `StateReady` with `URL: "https://<fqdn>"`, `FQDN`, `AssignedHostname`, `HostnameSuffixed`, `Account`, `Tailnet`, `Tagged`.
- `ApplyConfig` handles live `Enabled` toggle (off stops server without deleting state dir), live `AllowTailnetMembers` flip without restart, live `Hostname` rename when signed in (updating FQDN/cert/status), and `ControlURL` change via backend restart.
- `Login(ctx, authKey)` requires `Enabled == true` (returns `ErrDisabled` otherwise), triggers interactive auth or one-shot `authKey` without persisting or logging `authKey`.
- `Logout(ctx)` calls backend logout, stops the server, removes enrolled node state inside the state dir, and transitions to `StateOff`.
- `Rename(ctx, hostname)` applies the validated hostname (or derived default when empty) live when signed in and refreshes status/cert.
- `Retry(ctx)` requires `Enabled == true` and re-runs readiness/cert provisioning or restarts a halted backend.
- `OnStatusChange(func(Status))` fires on every change. `Close(ctx)` shuts down the TLS `http.Server` and `tsnet.Server` cleanly within context deadline.

- **GIVEN** a fake `Backend` transitioning `NeedsLogin` → `Running` (cert pending) → `CertPair` success
- **WHEN** `Manager.ApplyConfig` enables `tsnet`
- **THEN** `Status` reports `StateNeedsLogin` (with `AuthURL`, empty `URL`) → `StateWaitingCert` (empty `URL`) → `StateReady` (populated `URL` and `CanonicalURL`)
- **AND** if `AssignedHostname` is `"hk-box-1"` while `DesiredHostname` is `"hk-box"`, `HostnameSuffixed` is `true`

### Tailscale Substrate: Host `tailscale serve` Fallback

#### R5: Best-effort host `tailscale serve` detector and `CanonicalURL` precedence
`DetectHostTailscaleServe(ctx, listenPort)` SHALL probe `tailscale serve status --json` using `exec.CommandContext` with a `3 s` timeout and explicit argv slice (Constitution I), gated on `exec.LookPath("tailscale")`, with an injectable runner seam for unit tests. It SHALL match an HTTPS (`:443`) handler whose proxy target points at `127.0.0.1:<listenPort>`, `localhost:<listenPort>`, or `[::1]:<listenPort>` and return `"https://<fqdn>"`. Any error, timeout, missing binary, or non-match SHALL return `""` silently (DEBUG log only).
`Status.CanonicalURL` precedence MUST be: `tsnet` `StateReady` `URL` → cached `HostTailscaleServeURL` → `""`.

- **GIVEN** `tsnet` is `StateOff` and `tailscale serve status --json` reports `https://box.tail1234.ts.net:443` proxying to `http://127.0.0.1:6123`
- **WHEN** the daemon listens on port `6123`
- **THEN** `Status.HostTailscaleServeURL` and `Status.CanonicalURL` both equal `"https://box.tail1234.ts.net"`
- **AND** when `tsnet` transitions to `StateReady` with `"https://hk-box.tail1234.ts.net"`, `Status.CanonicalURL` switches to `"https://hk-box.tail1234.ts.net"`

### Configuration: Settings Registry Keys

#### R6: Four `tailscale.*` settings keys in `internal/settings`
`internal/settings` SHALL register `tailscale.enabled` (`bool`, default `false`), `tailscale.hostname` (`string`, default `""`, validated by `tailnet.ValidateHostname`), `tailscale.allow_tailnet_members` (`bool`, default `false`), and `tailscale.control_url` (`string`, default `""`, validated by `tailnet.ValidateControlURL`) in `category: "connectivity"`, `ui: true`, `live: true`. Defaults MUST be omitted on serialization; malformed values MUST be dropped on tolerant parse and rejected with `400` on JSON apply; `null` or whitespace-only string MUST reset to default.

- **GIVEN** an empty `config.yaml`
- **WHEN** `settings.Load()` runs
- **THEN** `TailscaleEnabled` is `false`, `TailscaleHostname` is `""`, `TailscaleAllowTailnetMembers` is `false`, and `TailscaleControlURL` is `""`
- **AND** applying `{"tailscale.hostname": "Bad.Host"}` fails validation without mutating settings

### API & Sockets: HTTP Routes, Settings Side Effects, SSE & Health

#### R7: `/api/tailscale/*` routes and `POST /api/settings` live reconciliation
`api/router.go` SHALL register `GET /api/tailscale/status` and `POST /api/tailscale/{login,logout,rename,retry}` (uniform HTTP verb per Constitution IX).
- `POST /api/tailscale/login` and `POST /api/tailscale/retry` MUST return `409 Conflict` when `tailscale.enabled` is false (never implicitly flipping the switch).
- `POST /api/tailscale/logout` MUST clear enrolled node state and persist `tailscale.enabled: false` before responding `200` (Constitution II).
- `POST /api/tailscale/rename` MUST validate `hostname` via `tailnet.ValidateHostname` (`400` on invalid, zero writes), persist `tailscale.hostname` before responding `200`, and apply live via `Manager.Rename`.
- `POST /api/settings` touching any `tailscale.*` key MUST invoke `applyTailscaleSettings(current)` after durable save (best-effort: errors log WARN and response remains `200`).

- **GIVEN** `tailscale.enabled` is `false`
- **WHEN** a client sends `POST /api/tailscale/login` or `POST /api/tailscale/retry`
- **THEN** the server responds `409 Conflict` and `tailscale.enabled` remains `false`
- **AND** when a client sends `POST /api/settings` with `{"tailscale.enabled": true}`
- **THEN** `config.yaml` persists `tailscale.enabled: true` and `applyTailscaleSettings` invokes `ApplyConfig`

#### R8: `/ws/state` `event: tailscale` slot and `GET /api/health` `canonicalUrl`
`sseHub` SHALL maintain a host-global `cachedTailscaleJSON` slot (`setTailscaleStatus`), broadcasting `event: tailscale` change-only and replaying it in `replayGlobalSlots` immediately after client `hello`.
`GET /api/health` SHALL include `"canonicalUrl"` when `Status.CanonicalURL` is non-empty and omit `"canonicalUrl"` when empty (zero per-request subprocess execution).

- **GIVEN** `tsnet` transitions to `StateReady` with URL `"https://hk-loom2.tail1234.ts.net"`
- **WHEN** a new `/ws/state` client sends `hello` and a client calls `GET /api/health`
- **THEN** `/ws/state` replays `event: tailscale` carrying `"state":"ready"` and `"canonicalUrl":"https://hk-loom2.tail1234.ts.net"`
- **AND** `GET /api/health` includes `"canonicalUrl":"https://hk-loom2.tail1234.ts.net"`
- **AND** when both `tsnet` and host `tailscale serve` are inactive, `GET /api/health` omits `"canonicalUrl"`

### MCP: Dynamic Origin Allowlist

#### R9: `OriginPolicy.WithDynamicOrigins` for live `tsnet` FQDN
`mcp.OriginPolicy` SHALL provide `WithDynamicOrigins(fn func() []string) OriginPolicy`. `Allows(origin)` and `Origins()` SHALL include normalized origins returned by `fn()` alongside static origins. While `tsnet` is `StateReady` with FQDN `<fqdn>`, the wired callback SHALL return `["https://<fqdn>:443"]`; while not `StateReady`, it SHALL return `nil`, keeping startup `LiveTailnetIdentity` derivation unchanged.

- **GIVEN** an `OriginPolicy` built with static origins and a dynamic callback returning `["https://hk-loom2.tail1234.ts.net:443"]`
- **WHEN** `Allows("https://hk-loom2.tail1234.ts.net")` is called
- **THEN** it returns `true`
- **AND** after the callback switches to `["https://hk-renamed.tail1234.ts.net:443"]`, the old origin returns `false` and the new origin returns `true`

### Daemon Lifecycle: Serve Wiring & External Settings Watch

#### R10: Fail-soft `rk serve` integration, external-edit watch, and graceful shutdown
`cmd/rk/serve.go` SHALL construct `tailnet.Manager`, wire `OnStatusChange` to `apiServer.SetTailscaleStatus`, attach `apiServer.SetTailnet`, pass `manager.MCPAllowedOrigins` into `wireMCP`, start `manager` fail-soft from `settings.Load()`, run a `settings.Stamp()` watch goroutine (5 s interval) so external `config.yaml` edits reconcile `tailscale.*` live (Constitution II), and invoke `manager.Close(shutdownCtx)` during graceful shutdown.

- **GIVEN** a running daemon where `config.yaml` is edited externally to flip `tailscale.enabled` from `true` to `false`
- **WHEN** the settings watch detects a `settings.Stamp()` change
- **THEN** `Manager.ApplyConfig` reconciles to the updated `tailscale.*` settings without restarting the daemon

## Tasks

### Phase 1: Setup

- [x] T001 Add `tailscale.com` dependency to `app/backend/go.mod` / `go.sum` and add `apphome.TailnetDir()` in `app/backend/internal/apphome/apphome.go` with tests in `app/backend/internal/apphome/apphome_test.go` <!-- R1 -->

### Phase 2: Core Implementation

- [x] T002 Create `app/backend/internal/tailnet/types.go` and `app/backend/internal/tailnet/validate.go` (closed-set `State` + `ParseState`, `Status`, `Config`, `ValidateHostname`, `DefaultHostname`, `ValidateControlURL`) with unit tests in `app/backend/internal/tailnet/validate_test.go` <!-- R2 -->
- [x] T003 [P] Create `app/backend/internal/tailnet/whois.go` (`CallerIdentity`, `SelfIdentity`, `WhoIsLookup`, `WhoIsMiddleware`) with unit tests in `app/backend/internal/tailnet/whois_test.go` <!-- R3 -->
- [x] T004 [P] Create `app/backend/internal/tailnet/serve_detect.go` (`DetectHostTailscaleServe` with 3 s timeout and injectable runner seam) with unit tests in `app/backend/internal/tailnet/serve_detect_test.go` <!-- R5 -->
- [x] T005 Create `app/backend/internal/tailnet/manager.go` and `app/backend/internal/tailnet/backend_tsnet.go` (`Backend` interface, real `*tsnet.Server` + `*local.Client` adapter, cert-gated state machine, actionable error hints, live `ApplyConfig`/`Login`/`Logout`/`Rename`/`Retry`/`Close`, `OnStatusChange`, `MCPAllowedOrigins`) with unit tests in `app/backend/internal/tailnet/manager_test.go` <!-- R4 -->
- [x] T006 Register `tailscale.enabled`, `tailscale.hostname`, `tailscale.allow_tailnet_members`, and `tailscale.control_url` in `app/backend/internal/settings/settings.go` and update `app/backend/internal/settings/registry_test.go` and `app/backend/internal/settings/settings_test.go` <!-- R6 -->
- [x] T007 [P] Add `OriginPolicy.WithDynamicOrigins` in `app/backend/internal/mcp/origin.go` with unit tests in `app/backend/internal/mcp/origin_test.go` <!-- R9 -->

### Phase 3: Integration & Edge Cases

- [x] T008 Add host-global `event: tailscale` slot in `app/backend/api/sse.go` (`setTailscaleStatus`, `replayGlobalSlots`) and additive `canonicalUrl` in `app/backend/api/health.go` with tests in `app/backend/api/sse_test.go` and `app/backend/api/health_test.go` <!-- R8 -->
- [x] T009 Implement `app/backend/api/tailscale.go` (`GET /api/tailscale/status`, `POST /api/tailscale/{login,logout,rename,retry}`, `applyTailscaleSettings`), register routes in `app/backend/api/router.go`, wire `POST /api/settings` side effects in `app/backend/api/settings.go`, and add tests in `app/backend/api/tailscale_test.go` and `app/backend/api/settings_test.go` <!-- R7 -->
- [x] T010 Wire `tailnet.Manager` in `app/backend/cmd/rk/serve.go` (fail-soft start, `OnStatusChange` → SSE hub, `wireMCP` dynamic origins, `settings.Stamp()` watch goroutine, graceful shutdown) with tests in `app/backend/cmd/rk/serve_tailscale_test.go` <!-- R10 -->

### Phase 4: Verification

- [x] T011 Run verification gates (`just lint`, `just test-backend`, `just build`) and resolve any lint, race, or build issues <!-- R10 --> <!-- rework: re-verify after rework fixes -->

## Execution Order

- T001 blocks T005 (needs `tailscale.com` in `go.mod` and `apphome.TailnetDir()`).
- T002 blocks T003, T004, T005, T006.
- T003, T004, and T007 are parallelizable once T002 lands.
- T005 and T006 block T008 and T009; T007, T008, and T009 block T010; T010 blocks T011.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `tailscale.com` is in `app/backend/go.mod` and `apphome.TailnetDir()` resolves `<state>/tsnet` with unit test coverage
- [x] A-002 R2: `tailnet.State` is a named closed-set type with all 8 states and `ParseState`; `ValidateHostname`, `DefaultHostname`, and `ValidateControlURL` enforce RFC 1123 single DNS labels and bare HTTP(S) control URLs
- [x] A-003 R3: `WhoIsMiddleware` wraps only the `tsnet` listener and enforces fail-closed owner-only default, `allow_tailnet_members` opt-in, and tagged-node admission
- [x] A-004 R4: `tailnet.Manager` implements cert-gated readiness (`ready` + `url` only after `CertPair` succeeds), fail-soft startup, actionable diagnostics (MagicDNS/HTTPS disabled, Tailnet Lock signing command, admin approval, hostname suffixing), and live `ApplyConfig`/`Login`/`Logout`/`Rename`/`Retry`/`Close`
- [x] A-005 R5: `DetectHostTailscaleServe` detects active host `tailscale serve` HTTPS proxy targeting the daemon's listen port under a 3 s timeout and feeds `HostTailscaleServeURL` + `CanonicalURL` fallback
- [x] A-006 R6: `tailscale.enabled`, `tailscale.hostname`, `tailscale.allow_tailnet_members`, and `tailscale.control_url` are registered in `internal/settings` (`connectivity`, `ui: true`, `live: true`, safe defaults, omitted when default)
- [x] A-007 R7: `GET /api/tailscale/status`, `POST /api/tailscale/{login,logout,rename,retry}`, and `POST /api/settings` live `tailscale.*` side effects are registered and working
- [x] A-008 R8: `/ws/state` carries `event: tailscale` (replayed after `hello`, broadcast change-only) and `GET /api/health` emits additive `canonicalUrl` with precedence `tsnet` ready → host `tailscale serve` → omitted
- [x] A-009 R9: `mcp.OriginPolicy.WithDynamicOrigins` dynamically allows `https://<assigned-fqdn>:443` while `tsnet` is `ready` without disturbing startup `LiveTailnetIdentity` derivation when `tsnet` is off
- [x] A-010 R10: `cmd/rk/serve.go` wires `tailnet.Manager` fail-soft, connects SSE and `/mcp` dynamic origins, runs a `settings.Stamp()` watch goroutine, and closes cleanly on shutdown

### Behavioral Correctness

- [x] A-011 R6: Existing installs with no `tailscale.*` keys in `config.yaml` remain `tailscale.enabled: false` with zero `tsnet` startup or network calls; `rk url` and `remotes.yaml` are unchanged
- [x] A-012 R7: `POST /api/tailscale/login` and `POST /api/tailscale/retry` return `409` while `tailscale.enabled` is false; `POST /api/tailscale/logout` clears enrolled state and persists `tailscale.enabled: false` before responding `200`
- [x] A-013 R9: Renaming `tsnet` to a new FQDN updates `/mcp` `OriginPolicy` live so the new `https://<new-fqdn>:443` is allowed and the old FQDN is rejected

### Scenario Coverage

- [x] A-014 R4: Unit tests in `internal/tailnet/manager_test.go` exercise all state-machine transitions, cert-gated readiness, MagicDNS/HTTPS error hint + DNS link, Tailnet Lock signing command, admin approval, hostname suffixing, and live rename/toggle/logout without live Tailscale
- [x] A-015 R3: Unit tests in `internal/tailnet/whois_test.go` exercise owner allowed, non-owner denied, `allow_tailnet_members` allowed, tagged node allowed, and lookup failure fail-closed `403`
- [x] A-016 R5: Unit tests in `internal/tailnet/serve_detect_test.go` and `api/health_test.go` verify `canonicalUrl` precedence (`tsnet` ready > host `tailscale serve` > omitted) and fail-silent probe behavior
- [x] A-017 R8: Unit tests in `api/sse_test.go` and `api/tailscale_test.go` verify `event: tailscale` replay on connect, change-only broadcast, and every `/api/tailscale/*` + `POST /api/settings` path

### Edge Cases & Error Handling

- [x] A-018 R4: If `tsnet` fails to start or Tailscale is unreachable at daemon boot, the loopback daemon starts and serves normally with `Status.State == StateError`
- [x] A-019 R7: Malformed `tailscale.hostname` or `tailscale.control_url` returns `400` with zero writes on `POST /api/settings` and `POST /api/tailscale/rename`, and is dropped tolerantly on `config.yaml` parse

### Code Quality

- [x] A-020 Pattern consistency: New code follows existing Go package, seam-injection, error-handling, and test conventions (`internal/openaimcp`, `api/openaimcp.go`, `api/sse.go`)
- [x] A-021 No unnecessary duplication: Reuses `apphome`, `settings` registry helpers, and `sseHub` global-slot patterns
- [x] A-022 Exhaustive switches and closed sets: Switches over `tailnet.State` pass `just lint` (`exhaustive` / `exhaustiveguard`), and no bare strings bypass `ParseState`
- [x] A-023 Verification gates green: `just lint`, `just test-backend`, and `just build` pass cleanly (verified `GOTOOLCHAIN=go1.26.11` golangci-lint = 0 issues, `go test -race -count=1` on all touched packages green, and `just build` green; bare `just lint` hits pre-existing local `go1.27.4` vs `scripts/lint.sh` `go1.26.11` mismatch, and untouched `internal/tmux` `TestLaunchConductorWindow*` fails independently in this environment)

### Security

- [x] A-024 R1: Every subprocess call (`DetectHostTailscaleServe`) uses `exec.CommandContext` with explicit argv slices and bounded timeout (3 s); `tsnet` state dir uses `0700`; one-shot `authKey` is never persisted to `config.yaml` or logged
- [x] A-025 R7: Uniform HTTP verb preserved — `/api/tailscale/*` mutations use `POST` only and CORS `AllowedMethods` remains `[GET, POST, OPTIONS]`

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Pure leaf `internal/tailnet` package taking `tailnet.Config` (no import on `internal/settings` or `internal/tmux`) | Prevents import cycle since `internal/settings` imports `internal/tailnet` for validators; matches `internal/openaimcp` and `internal/gui` | S:90 R:85 A:95 D:95 |
| 2 | Certain | Cert provisioning timeout bounded at `90 s` and `WhoIs` lookup bounded at `5 s` | Prevents hung ACME or LocalClient calls from wedging state transitions or HTTP requests (Constitution Process Execution) | S:75 R:90 A:85 D:85 |
| 3 | Confident | `POST /api/tailscale/login` accepts optional `{"authKey":"..."}` (empty body or `{}` allowed) and passes `authKey` one-shot to backend without logging or saving to `config.yaml` | Supports both interactive browser login (R4) and R2's `xk tailscale on --auth-key-file` without putting secrets in `config.yaml` | S:80 R:85 A:85 D:80 |
| 4 | Certain | `DetectHostTailscaleServe` runs at startup and on `Manager` state transitions (not per `/api/health` request) | Keeps `GET /api/health` sub-millisecond and subprocess-free while staying current across `tsnet` state changes | S:85 R:90 A:90 D:90 |

4 assumptions (3 certain, 1 confident, 0 tentative).
