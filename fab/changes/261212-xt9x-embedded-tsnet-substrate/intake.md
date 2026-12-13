# Intake: Embedded tsnet Substrate, Settings Keys, WhoIs Guard, SSE & Canonical URL (R1)

**Change**: 261212-xt9x-embedded-tsnet-substrate
**Created**: 2026-12-12

## Origin

> Execute step R1 (Embedded tsnet substrate, settings keys, WhoIs, SSE + /mcp origin + canonicalUrl) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-12-tsnet-remote-hosts.md. Read the whole plan first (Decisions and Rules bind you), then implement only the R1 Brief.

Initiated from the multi-step plan `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` (derived from a 2026-12-12 `/fab-discuss` session). This change implements **Step R1** exclusively — the backend-only foundation for Phase 1 (`tsnet` + Manual Mode). Downstream steps R2 (`xk tailscale` / `xk whoami` / `xk doctor`), R3 (`hosts.yaml` / `xk hosts` / `--host`), R4 (`Settings → Remote` UI), and R5 (Desktop Shell alignment) are separate fab changes and strictly out of scope here.

**Binding decisions from the plan (do not reopen):**
- Embed `tailscale.com/tsnet` directly in `rk`; the ~20–35 MB binary size increase is accepted.
- Off by default (`tailscale.enabled: false`); zero breakage for existing `tailscale serve`, `RK_HOST`/`RK_PORT`, `remotes.yaml`, Desktop `hosts.json`, or `rk url` (which stays strictly bind-derived).
- Explicit hosts only — no tailnet peer auto-discovery/scanning.
- Default `tsnet` hostname is `hk-<short-hostname>` when `tailscale.hostname` is unset (avoids colliding with the host's own system `tailscaled` node); user can customize to any valid DNS label and rename live.
- Default access control on the `tsnet` listener is owner-only via `lc.WhoIs` (`caller.UserID == self.UserID`), with opt-in `tailscale.allow_tailnet_members` (and tagged nodes admitting any tailnet caller); loopback/local listeners are untouched.
- Cert-gated readiness: do not report `ready` or advertise the `tsnet` URL until Let's Encrypt HTTPS certificate provisioning succeeds.

## Why

Connecting HexoKit hosts across devices (browser/phone, Desktop Shell, `xk --host`, and multi-machine Conductors) is currently brittle because a daemon has no stable, self-known off-box HTTPS address:

1. **Manual `tailscale serve` drift**: users wire `tailscale serve` by hand; port changes (`3000` → `6123`), port-443 conflicts with other services, forgotten `--bg`, and disabled MagicDNS/HTTPS toggles break remote access silently.
2. **No canonical self-address**: `rk url` returns the local bind (`http://127.0.0.1:6123`); `os.Hostname()` is non-routable; `internal/mcp` probes `tailscale status --json` (`LiveTailnetIdentity`) once at startup and discards it everywhere outside `/mcp`'s Origin allowlist.
3. **Host-daemon dependency**: bare containers and VMs without a root/systemd `tailscaled` daemon cannot expose HexoKit over Tailscale at all.

Embedding `tailscale.com/tsnet` inside `rk` gives every HexoKit host its own zero-privilege HTTPS tailnet identity (`https://hk-<host>.<tailnet>.ts.net`), guarded by Tailscale `WhoIs` identity verification, with live state pushed to clients over `/ws/state`, dynamic `/mcp` origin allowlisting, and a canonical URL surfaced on `GET /api/health` and `/ws/state` for downstream CLI (R2/R3), Web UI (R4), and Desktop Shell (R5) consumers.

## What Changes

### 1. State-Home Carve-Out (`internal/apphome`)

Add `apphome.TailnetDir() (string, error)` returning `stateLeaf("tsnet")` (`${XDG_STATE_HOME:-$HOME/.local/state}/hexokit/tsnet`), beside `OpenAIMCPDir()`, `VAPIDPath()`, and `CodeServerBinDir()`. This sits under the Constitution II rk-managed asset carve-out (not a source of truth for tmux session state; kept in the state home rather than the config home because `tsnet` node keys are private secrets and `~/.config` is often dotfiles-managed). Created with mode `0700`.

### 2. New Package `internal/tailnet/`

Pure leaf package (must NOT import `internal/settings` or `internal/tmux` so `internal/settings` can import `internal/tailnet` for validators without import cycles — matching `internal/openaimcp` and `internal/gui`).

#### 2a. Dependency (`app/backend/go.mod`)

Add `tailscale.com` (`tailscale.com/tsnet`, `tailscale.com/client/local`, `tailscale.com/ipn`, `tailscale.com/tailcfg`).

#### 2b. Closed-Set `State` Enum & `Status` Snapshot

Per `fab/project/code-quality.md`, define a named closed-set `State` type with constants and `ParseState(s string) (State, error)`:

```go
type State string

const (
	StateOff           State = "off"
	StateStarting      State = "starting"
	StateNeedsLogin    State = "needs_login"
	StateNeedsApproval State = "needs_approval"
	StateTailnetLock   State = "tailnet_lock"
	StateWaitingCert   State = "waiting_cert"
	StateReady         State = "ready"
	StateError         State = "error"
)
```

`Status` is the immutable wire snapshot serialized for `event: tailscale`, `GET /api/tailscale/status`, and `POST /api/tailscale/*` responses:

```go
type Status struct {
	State                 State  `json:"state"`
	Enabled               bool   `json:"enabled"`
	DesiredHostname       string `json:"desiredHostname,omitempty"`
	AssignedHostname      string `json:"assignedHostname,omitempty"`
	HostnameSuffixed      bool   `json:"hostnameSuffixed,omitempty"`
	FQDN                  string `json:"fqdn,omitempty"`
	URL                   string `json:"url,omitempty"`                   // populated ONLY when State == StateReady
	AuthURL               string `json:"authUrl,omitempty"`               // populated in StateNeedsLogin
	LockCommand           string `json:"lockCommand,omitempty"`           // e.g. "tailscale lock sign nodekey:..."
	Account               string `json:"account,omitempty"`               // enrolled user LoginName or "tagged"
	Tailnet               string `json:"tailnet,omitempty"`               // MagicDNS suffix / tailnet name
	AllowTailnetMembers   bool   `json:"allowTailnetMembers"`
	Tagged                bool   `json:"tagged,omitempty"`
	HostTailscaleServeURL string `json:"hostTailscaleServeUrl,omitempty"` // active host `tailscale serve` HTTPS URL if detected
	CanonicalURL          string `json:"canonicalUrl,omitempty"`          // Ready URL -> HostTailscaleServeURL -> ""
	Error                 string `json:"error,omitempty"`
	Hint                  string `json:"hint,omitempty"`
	DocsURL               string `json:"docsUrl,omitempty"`
}
```

#### 2c. Validation & Hostname Derivation

- `ValidateHostname(s string) string`: validates a non-empty RFC 1123 single DNS label — 1..63 chars, lowercase ASCII `[a-z0-9-]`, starts and ends with `[a-z0-9]`, no dots. Returns `""` when valid, or an actionable error message string when invalid (matches `settings.validatedScalar` / `openaimcp.ValidateTunnelID`).
- `DefaultHostname(osHostname string) string`: extracts the first label before `.`, lowercases, replaces invalid character runs with `-`, trims leading/trailing `-`, prefixes `hk-` (truncating total length to <= 63 chars and trimming trailing `-`), and falls back to `"hk-host"` if nothing remains.
- `ValidateControlURL(s string) string`: validates a non-empty Headscale / custom control server URL — `url.Parse` must yield `http` or `https` scheme, non-empty `Host`, no `User` (userinfo), no `RawQuery`, no `Fragment`. Returns `""` when valid, or an error message string when invalid.

#### 2d. `WhoIs` Guard Middleware

`WhoIsMiddleware(lookup WhoIsLookup, selfFn func() SelfIdentity, allowMembers func() bool, logger *slog.Logger, next http.Handler) http.Handler`:

- Applied **only** to the `http.Server` serving the `tsnet` TLS listener (`srv.ListenTLS("tcp", ":443")`). The daemon's loopback/main `http.Server` is completely untouched.
- `WhoIsLookup`: `func(ctx context.Context, remoteAddr string) (*CallerIdentity, error)` where `CallerIdentity{UserID int64, LoginName string, Tagged bool}` and `SelfIdentity{UserID int64, LoginName string, Tagged bool}`.
- Enforcement rules (fail-closed):
  1. Look up caller via `lookup` under a bounded timeout (`whoIsTimeout = 5 * time.Second`). On error or nil identity → `403 Forbidden`, `Content-Type: application/json`, `{"error":"tailnet identity unavailable"}`, WARN log.
  2. If `self.Tagged` is true (a tagged node has no single human owner) → admit any tailnet-identified caller (`caller.UserID != 0 || caller.Tagged`).
  3. If `allowMembers()` is true (`tailscale.allow_tailnet_members: true`) → admit any tailnet-identified caller (`caller.UserID != 0 || caller.Tagged`).
  4. Default (owner-only): admit **only** when `self.UserID != 0 && caller.UserID == self.UserID`. Otherwise → `403 Forbidden`, `Content-Type: application/json`, `{"error":"forbidden: tailscale access restricted to node owner"}`, WARN log naming the caller login/user ID.
- Protects every route reachable on the `tsnet` listener (SPA, `/api/*`, `/ws/*`, `/mcp`).

#### 2e. Cert-Gated State Machine & `Manager`

`Manager` owns the lifecycle of the embedded `tsnet` server, HTTP/TLS listener, state machine, and status broadcasts. It wraps a seam-injected `Backend` interface (real implementation backed by `*tsnet.Server` + `*local.Client`; fake implementation for unit tests so no live Tailscale network is needed):

- **Config struct**: `Config{Enabled bool, Hostname string, AllowTailnetMembers bool, ControlURL string}`.
- **Startup (fail-soft)**:
  - When `Enabled == false`: state is `StateOff`; no `tsnet.Server` is started and no network calls are made to Tailscale.
  - When `Enabled == true`: starts asynchronously inside a supervisor goroutine so `rk serve`'s loopback listener NEVER stalls or fails if Tailscale is unreachable, unauthenticated, or misconfigured. State begins at `StateStarting`.
- **State classification & actionable diagnostics**:
  - `NeedsLogin` (or interactive login URL available via `StartLoginInteractive` / IPN bus `BrowseToURL`) → `StateNeedsLogin` with `AuthURL`.
  - `NeedsMachineAuth` → `StateNeedsApproval` with `Hint` pointing to Tailscale Admin → Machines approval and `DocsURL: "https://login.tailscale.com/admin/machines"`.
  - Tailnet Lock enabled (`TKAEnabled`) and node key unsigned → `StateTailnetLock` with exact copyable `LockCommand: "tailscale lock sign " + nodeKey` and remediation `Hint`.
  - `Running`:
    - Determine `FQDN` (trimmed of trailing `.`), `AssignedHostname` (first DNS label), `HostnameSuffixed` (`AssignedHostname != "" && AssignedHostname != desiredHostname`), `Account` (`LoginName` or `"tagged"`), `Tailnet` (MagicDNS suffix), `Tagged`.
    - Check `CertDomains`: if empty (MagicDNS or HTTPS certificates disabled on the tailnet) → `StateError` with `Error: "HTTPS certificates are not enabled on this tailnet"`, `Hint: "Enable MagicDNS and HTTPS certificates in Tailscale DNS settings, then retry."`, `DocsURL: "https://login.tailscale.com/admin/dns"`.
    - Otherwise enter `StateWaitingCert`: trigger cert provisioning (`CertPair(ctx, fqdn)` under a bounded timeout, e.g. 90 s) and bind `ListenTLS("tcp", ":443")` + serve `WhoIsMiddleware(..., router)`.
    - Only AFTER `CertPair` succeeds and the TLS listener is accepting → transition to `StateReady` with `URL: "https://" + fqdn` and `CanonicalURL: "https://" + fqdn`.
    - If `CertPair` or `ListenTLS` fails → `StateError` with actionable `Error`, `Hint`, and `DocsURL` when applicable.
- **Live reconciliation & control operations**:
  - `ApplyConfig(ctx, cfg)`:
    - `Enabled` false → true: starts backend.
    - `Enabled` true → false: gracefully shuts down TLS `http.Server` and closes `tsnet.Server` **without** logging out or deleting `<state>/tsnet` state, transitions to `StateOff`.
    - `AllowTailnetMembers` changed: updates atomic/locked flag live immediately with zero restart and emits updated `Status`.
    - `Hostname` changed while enabled: applies live via `SetHostname` / `EditPrefs` when signed in (updating desired hostname, refreshing status and cert for the new FQDN so `URL`, `FQDN`, `CanonicalURL`, and `/mcp` dynamic origin update seamlessly); if not yet started/signed-in, updates desired hostname for enrollment.
    - `ControlURL` changed while enabled: restarts the backend cleanly against the new control server.
  - `Login(ctx, authKey string) (Status, error)`: returns `ErrDisabled` when `Enabled == false`; triggers interactive login (or passes one-shot `authKey` on startup without ever persisting or logging `authKey`), waits briefly (bounded) for an `AuthURL` or state transition if in `starting`/`needs_login`, and returns current `Status`.
  - `Logout(ctx) (Status, error)`: invokes `lc.Logout(ctx)` when active, shuts down the TLS `http.Server` and `tsnet.Server`, removes enrolled node state files inside `<state>/tsnet` so the next enable requires fresh enrollment, and transitions to `StateOff`.
  - `Rename(ctx, hostname string) (Status, error)`: applies new hostname (empty reverts to derived `hk-<short-hostname>`), live via `SetHostname` when signed in, refreshes cert/status, and returns updated `Status`.
  - `Retry(ctx) (Status, error)`: returns `ErrDisabled` when `Enabled == false`; re-evaluates readiness / re-attempts cert provisioning or restarts the backend if halted in `StateError`, and returns updated `Status`.
  - `Close(ctx) error`: bounded graceful shutdown of the TLS `http.Server` and `tsnet.Server` when `rk serve` exits.
  - `OnStatusChange(fn func(Status))`: callback fired on every state/field change (wired to SSE hub broadcast and dynamic `/mcp` origin updates).

#### 2f. Host `tailscale serve` Coexistence Detector

`DetectHostTailscaleServe(ctx context.Context, listenPort int) string` (with an injectable command-runner seam for unit tests; Constitution I: `exec.CommandContext` with 3 s timeout and explicit argv slice):

- Checks `exec.LookPath("tailscale")`; returns `""` if absent.
- Executes `tailscale serve status --json`.
- Parses `Web` map (`"<fqdn>:443"` → `Handlers["/"].Proxy`) looking for a proxy target pointing at `http://127.0.0.1:<listenPort>`, `http://localhost:<listenPort>`, or `http://[::1]:<listenPort>` (with or without trailing `/`).
- Returns `"https://" + strings.TrimSuffix(fqdn, ".")` when matched, else `""`.
- Best-effort and fail-silent: any error, timeout, or non-matching JSON logs at DEBUG and returns `""`.
- Probed at startup and refreshed on `Manager` state transitions (cached in `Manager` so `GET /api/health` never blocks on a subprocess per request).
- Feeds `Status.HostTailscaleServeURL` (for R4's coexistence banner) and `Status.CanonicalURL` fallback precedence: `tsnet` ready `URL` → `HostTailscaleServeURL` → `""`.

### 3. Settings Registry Keys (`internal/settings`)

Add four scalar keys to `Settings`, `registry`, and tests (`registry_test.go`, `settings_test.go`, `api/settings_test.go`), placed after `openai_mcp.tunnel_id` in `category: "connectivity"`, `ui: true`, `live: true`:

| Key | Kind | Default | Validation / Persistence |
|-----|------|---------|--------------------------|
| `tailscale.enabled` | `bool` | `false` | Tolerant `strconv.ParseBool` on parse; emitted only when `true` (`tailscale.enabled: true`); `boolValue(..., false)` on apply. |
| `tailscale.hostname` | `string` | `""` | `tailnet.ValidateHostname` (RFC 1123 lowercase DNS label, 1–63 chars); malformed dropped on parse, `400` on apply; empty/`null` unsets to derived `hk-<short-hostname>`. |
| `tailscale.allow_tailnet_members` | `bool` | `false` | Tolerant `strconv.ParseBool` on parse; emitted only when `true`; `boolValue(..., false)` on apply. |
| `tailscale.control_url` | `string` | `""` | `tailnet.ValidateControlURL` (bare `http`/`https` URL with host, no userinfo/query/fragment); malformed dropped on parse, `400` on apply; empty/`null` unsets. |

### 4. HTTP API, Settings Side Effects & `/ws/state` (`api/`)

#### 4a. Routes (`api/tailscale.go`, registered in `api/router.go`)

Uniform HTTP verb per Constitution IX (read = `GET`, all mutations = `POST`):

- `GET /api/tailscale/status` → `200` JSON `tailnet.Status` (returns default `StateOff` snapshot when manager is unwired).
- `POST /api/tailscale/login` — optional JSON body `{"authKey":"..."}` (empty body or `{}` allowed). Returns `409` if `tailscale.enabled` is false (never flips the switch implicitly), `400` on malformed JSON, `200` with `tailnet.Status` on success. Never logs or echoes `authKey`.
- `POST /api/tailscale/logout` — calls `Manager.Logout`, persists `tailscale.enabled: false` to `config.yaml` (durable before acknowledged per Constitution II), broadcasts updated `event: tailscale`, returns `200` with `tailnet.Status`.
- `POST /api/tailscale/rename` — JSON body `{"hostname":"<label>"}` (`""` or `null` resets to derived default). Validates via `tailnet.ValidateHostname` (`400` on invalid, nothing written), persists `tailscale.hostname` to `config.yaml` (durable before acknowledged), applies live via `Manager.Rename`, returns `200` with `tailnet.Status`.
- `POST /api/tailscale/retry` — returns `409` if `tailscale.enabled` is false; otherwise invokes `Manager.Retry` and returns `200` with `tailnet.Status`.

All routes talk to `Server` through a clean `tailnetController` interface / seam so `api/tailscale_test.go` exercises every route and `POST /api/settings` side effect without live Tailscale.

#### 4b. `POST /api/settings` Live Side Effects (`api/settings.go`)

When a validated `POST /api/settings` patch writes any `tailscale.*` key (`tailscale.enabled`, `tailscale.hostname`, `tailscale.allow_tailnet_members`, `tailscale.control_url`), invoke `s.applyTailscaleSettings(current)` after durable save (best-effort: errors log at WARN and the response stays `200`; `event: tailscale` carries the resulting state — matching `gui.enabled` and `openai_mcp.enabled`).

#### 4c. `/ws/state` `event: tailscale` Global Slot (`api/sse.go`)

Add a host-global `cachedTailscaleJSON` slot to `sseHub` (same shape as `cachedGuiJSON` and `cachedOpenAIMCPJSON`):

- `setTailscaleStatus(st tailnet.Status)` marshals `st`, compares against `h.cachedTailscaleJSON`, and on change updates the cache and calls `h.broadcastGlobalLocked(hubEvent{kind: kindGlobal, typ: "tailscale", data: str})`.
- `replayGlobalSlots(sc)` replays `event: tailscale` right after `hello` (alongside `gui`, `openai-mcp`, `version`, etc.) whenever `h.cachedTailscaleJSON != ""`.
- Because `api/state_ws.go` has no server→client `hello` frame (client sends `hello`, server replays global slots immediately), replaying `event: tailscale` (which carries `canonicalUrl`) right after `hello` and broadcasting on change delivers both initial and live-updated `canonicalUrl` to every connected client.

#### 4d. `GET /api/health` Additive `canonicalUrl` (`api/health.go`)

Add optional `"canonicalUrl"` string field to `handleHealth`'s JSON body (omitted when empty):

- Reads `s.canonicalURL()` (from the wired `tailnet.Manager`'s cached `Status().CanonicalURL`, falling back to `""` when unwired).
- Precedence: `tsnet` ready URL (`State == StateReady`) → detected active host `tailscale serve` URL → omitted when local-only.
- Zero per-request subprocess execution (reads cached status under lock).

### 5. Dynamic `/mcp` Origin Allowlist (`internal/mcp/origin.go`)

Extend `OriginPolicy` with an additive, backwards-compatible dynamic-origins hook:

```go
func (p OriginPolicy) WithDynamicOrigins(fn func() []string) OriginPolicy
```

- `OriginPolicy.Allows(origin)` checks loopback → static `p.allowed[norm]` → if `p.extra != nil`, normalizes each origin returned by `p.extra()` and checks exact match.
- `OriginPolicy.Origins()` returns the deduplicated, sorted union of static `p.allowed` and normalized `p.extra()` entries.
- When `tsnet` is `StateReady` with `FQDN` `hk-loom2.tail1234.ts.net`, the callback wired by `rk serve` returns `["https://hk-loom2.tail1234.ts.net:443"]`.
- When `tsnet` is off or not ready, the callback returns `nil`, leaving existing startup `LiveTailnetIdentity` / `DeriveAllowedOrigins` behavior byte-identical.
- When `tsnet` renames to a new FQDN and reaches `ready`, the new origin is immediately allowed and the old origin is immediately revoked with zero daemon restart.

### 6. Daemon Wiring (`cmd/rk/serve.go`)

- Construct `tailnet.Manager` in `serveCmd` with `apphome.TailnetDir()`, the daemon's `router`, `cfg.Port`, `os.Hostname()`, and `logger`.
- Wire `manager.OnStatusChange` to `apiServer.SetTailscaleStatus` (which updates the SSE hub's `event: tailscale` slot).
- Wire `apiServer.SetTailnet(manager)` (feeding `/api/tailscale/*`, `POST /api/settings`, and `/api/health`'s `canonicalUrl`).
- Wire `policy = policy.WithDynamicOrigins(manager.MCPAllowedOrigins)` in `wireMCP`.
- Start `manager` fail-soft with `settings.Load()`'s initial `tailscale.*` config (no-op when `tailscale.enabled == false`, plus best-effort startup host `tailscale serve` probe).
- Run a lightweight `settings.Stamp()` watch goroutine (mirroring `daemon.WatchOpenAIMCPSettings` at a 5 s cadence) so external `config.yaml` edits or dotfiles syncs reconcile `tailscale.*` live (Constitution II — external writes win).
- On `ctx.Done()`, gracefully shut down `manager.Close(shutdownCtx)` alongside the main loopback `http.Server`.

## Affected Memory

- `run-kit/tailscale`: (new) Embedded `tsnet` substrate (`internal/tailnet`), state machine, cert-gated readiness, `WhoIs` guard, host `tailscale serve` coexistence detector, settings reconciliation, HTTP routes, and `/ws/state` `event: tailscale` slot.
- `run-kit/configuration`: (modify) Add `tailscale.enabled`, `tailscale.hostname`, `tailscale.allow_tailnet_members`, and `tailscale.control_url` registry keys and `$XDG_STATE_HOME/hexokit/tsnet/` (`apphome.TailnetDir()`) state-home asset carve-out.
- `run-kit/api-and-sockets`: (modify) Document `GET /api/tailscale/status`, `POST /api/tailscale/{login,logout,rename,retry}`, `GET /api/health` optional `canonicalUrl`, `/ws/state` `event: tailscale` host-global slot, and `POST /api/settings` live `tailscale.*` side effects.
- `run-kit/mcp`: (modify) Document `OriginPolicy.WithDynamicOrigins` dynamic `https://<assigned-fqdn>:443` allowlisting while `tsnet` is `ready`.
- `run-kit/daemon-lifecycle`: (modify) Document fail-soft `tsnet` manager startup, `settings.Stamp()` watch reconciliation, and graceful shutdown in `rk serve`.

## Impact

- **Dependencies**: adds `tailscale.com` to `app/backend/go.mod` / `go.sum` (~20–35 MB binary size increase, accepted in plan Decisions).
- **Packages created**: `app/backend/internal/tailnet/` (`tailnet.go`, `whois.go`, `validate.go`, `serve_detect.go`, `backend_tsnet.go`, `*_test.go`), `app/backend/api/tailscale.go`, `app/backend/api/tailscale_test.go`.
- **Packages modified**:
  - `app/backend/internal/apphome/apphome.go` (+ `apphome_test.go`)
  - `app/backend/internal/settings/settings.go` (+ `registry_test.go`, `settings_test.go`)
  - `app/backend/internal/mcp/origin.go` (+ `origin_test.go`)
  - `app/backend/api/health.go` (+ `health_test.go`)
  - `app/backend/api/settings.go` (+ `settings_test.go`)
  - `app/backend/api/sse.go` (+ `sse_test.go`)
  - `app/backend/api/router.go`
  - `app/backend/cmd/rk/serve.go` (+ `serve_test.go`)
- **UI / CLI / Desktop impact**: None in R1 (backend-only). Existing `GET /api/settings` consumers see the 4 new `connectivity` keys automatically via the registry; `GET /api/health` adds an optional `canonicalUrl` field omitted when local-only; `rk url` and `remotes.yaml` are completely untouched.
- **Verification**: Backend-only Go unit tests (under `-race` via `just test-backend` / `just lint` / `just build`) covering state machine transitions, cert-gated readiness, actionable error hints (MagicDNS/HTTPS disabled, Tailnet Lock, admin approval, hostname suffixing), `WhoIs` guard (owner vs tailnet member vs tagged node vs lookup failure), hostname/control-URL validation and derivation, host `tailscale serve` detection, settings registry round-trip and live reconciliation, HTTP endpoints, SSE `event: tailscale` replay & broadcast, dynamic `/mcp` origin allowlist, and `/api/health` `canonicalUrl` precedence — all seam-injected, zero live Tailscale network required.

## Open Questions

None — all architectural decisions are settled in `fab/plans/sahil/26-12-12-tsnet-remote-hosts.md` and the two R1 intake items have explicit proposed resolutions aligned with downstream steps R2–R5.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Embed `tailscale.com/tsnet` with `tailscale.enabled: false` default, `hk-<short-hostname>` default label, owner-only `WhoIs` default, and cert-gated `ready` | Locked in plan Decisions table (`fab/plans/sahil/26-12-12-tsnet-remote-hosts.md`); do not reopen | S:95 R:70 A:95 D:95 |
| 2 | Confident | `tailscale.hostname` edits apply live via `SetHostname` / `EditPrefs` when already signed in | Matches plan R1 "Settle at intake" #1 proposal, `live: true` registry metadata, and `gui.geometry`/`openai_mcp.tunnel_id` live-apply precedent | S:75 R:80 A:80 D:75 |
| 3 | Certain | Detect active host `tailscale serve` pointing at the daemon's listen port via bounded `tailscale serve status --json` (3 s timeout, fail-silent, cached) for `canonicalUrl` fallback and coexistence status | Matches plan R1 "Settle at intake" #2 proposal, required by R2 `xk whoami` (`tailscale-serve` transport) and R4 coexistence banner; mirrors `mcp.LiveTailnetIdentity` | S:80 R:85 A:85 D:80 |
| 4 | Certain | Carry `canonicalUrl` on `/ws/state` via the host-global `event: tailscale` slot (replayed immediately after client `hello` and broadcast on state change) | `api/state_ws.go` has no server→client `hello` frame (`hello` is client→server followed by `replayGlobalSlots`); `event: version` is static startup metadata whereas `canonicalUrl` changes live on `tsnet` transitions | S:80 R:85 A:90 D:85 |
| 5 | Certain | Expose read-only `GET /api/tailscale/status` alongside `POST /api/tailscale/{login,logout,rename,retry}` | Uniform HTTP verb (Constitution IX: reads are GET, mutations are POST); needed by R2 `xk tailscale status` HTTP client and clean inspection without opening `/ws/state` | S:75 R:90 A:85 D:80 |
| 6 | Confident | `POST /api/tailscale/logout` clears enrolled node state under `<state>/tsnet` AND sets `tailscale.enabled: false` in `config.yaml` before acknowledging | Prevents an explicitly signed-out host from immediately popping back into `needs_login` on the next daemon restart; honors Constitution II durable-before-acknowledged | S:70 R:85 A:75 D:70 |
| 7 | Certain | Extend `mcp.OriginPolicy` with `WithDynamicOrigins(func() []string)` keeping `OriginPolicy` a backwards-compatible value type | Preserves all existing `NewOriginPolicy` callers and tests untouched while enabling zero-restart dynamic `https://<fqdn>:443` updates on `tsnet` ready/rename/off | S:85 R:90 A:95 D:90 |
| 8 | Certain | Add `settings.Stamp()` watch in `rk serve` to reconcile external `config.yaml` edits to `tailscale.*` | Mirrors `daemon.WatchOpenAIMCPSettings` and honors Constitution II (external writes win); safe in dev/e2e rigs because `tailscale.enabled` defaults to `false` under isolated `RK_CONFIG_DIR` | S:75 R:85 A:90 D:85 |

8 assumptions (6 certain, 2 confident, 0 tentative, 0 unresolved).
