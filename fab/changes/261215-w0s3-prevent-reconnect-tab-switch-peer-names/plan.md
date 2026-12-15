# Plan: Prevent Reconnect Tab Switching, Suspend Desktop Streams on Sleep/Lock, and Show Canonical Viewer Peer Names

**Change**: 261215-w0s3-prevent-reconnect-tab-switch-peer-names
**Intake**: `intake.md`

## Requirements

### Terminal Relay: Non-Mutating Reconnect and Resume

#### R1: Optional `noSelect` flag on `/ws/terminals` `open` op
The `/ws/terminals` WebSocket control protocol SHALL accept an optional boolean field `noSelect` (`json:"noSelect,omitempty"`) on the `open` control op. When `noSelect` is `true`, `attachStream` in `app/backend/api/terminals_ws.go` MUST still validate the window ID and resolve the target session (emitting `closed` `4004` if the window does not exist), MUST NOT call `SelectWindowInSession`, and SHALL attach the PTY directly to the resolved session so tmux's active window is never mutated. When `noSelect` is omitted or `false`, `attachStream` SHALL preserve existing `SelectWindowInSession` behavior.

- **GIVEN** a tmux session `hexokit` with active window `@60` and another window `@61`
- **WHEN** a client sends `{"op":"open","id":1,"server":"hexokit","windowId":"@61","cols":80,"rows":24,"noSelect":true}` on `/ws/terminals`
- **THEN** the server resolves session `hexokit` and attaches the PTY without calling `SelectWindowInSession`
- **AND** `hexokit`'s active window remains `@60`

- **GIVEN** a client sends `{"op":"open","id":1,"server":"hexokit","windowId":"@999","cols":80,"rows":24,"noSelect":true}` for a nonexistent window
- **WHEN** `attachStream` runs session resolution
- **THEN** the server emits a `closed` control event with code `4004`

#### R2: `RelayMux` sends `noSelect: true` on reconnects and suspension resumes
`RelayMux` in `app/frontend/src/lib/relay-mux.ts` SHALL track per-stream whether an initial `open` has been transmitted on an open WebSocket (`hasOpened`). Initial stream opens (`openStream` on an already-open socket, or the first `ws.onopen` for a stream opened while connecting) SHALL omit `noSelect`. Every subsequent socket-level reconnect (`ws.onopen` when `hasOpened` is `true`) and every suspension resume (`resumeSuspended`, whether sent immediately on an open socket or queued through `connect()` → `ws.onopen`) MUST include `"noSelect": true` on the `open` control op.

- **GIVEN** a live `RelayMux` stream opened on `@61` whose initial `open` omitted `noSelect`
- **WHEN** the WebSocket drops and reconnects (`ws.onopen`)
- **THEN** the re-issued `open` control op carries `"noSelect": true`

- **GIVEN** a `RelayMux` stream suspended via hidden-page or system-power suspension
- **WHEN** the stream resumes via `resumeSuspended()` (on either an open socket or after reconnecting a closed socket)
- **THEN** the re-issued `open` control op carries `"noSelect": true`

### Desktop Shell: Power Sleep and Lock-Screen Suspension

#### R3: Independent sleep and lock-screen state tracking in Desktop Shell
The Electron desktop shell SHALL track system sleep and screen lock independently (`{ sleeping: boolean, locked: boolean }`) in a pure helper `app/desktop/src/power-state.ts`, computing `suspended = sleeping || locked`. `app/desktop/src/main.ts` SHALL subscribe to `powerMonitor` events `"suspend"`, `"resume"`, `"lock-screen"`, and `"unlock-screen"` after `app.whenReady()`, and whenever the computed `suspended` boolean transitions, SHALL broadcast `"power:changed"` with `{ suspended }` to all live host `WebContentsView`s via `broadcastToHostViews`. `app/desktop/src/preload.ts` SHALL expose `runkitShell.power.onChange(handler)` returning an unsubscribe disposer.

- **GIVEN** a running desktop shell window with mounted host views
- **WHEN** `powerMonitor` emits `"suspend"` and then `"lock-screen"`
- **THEN** main broadcasts `"power:changed"` `{ suspended: true }` once on `"suspend"` and does not emit a duplicate transition on `"lock-screen"`

- **GIVEN** the desktop shell is both sleeping and locked (`sleeping: true, locked: true`)
- **WHEN** `powerMonitor` emits `"resume"` while still locked, and later emits `"unlock-screen"`
- **THEN** `suspended` remains `true` after `"resume"` (no broadcast) and transitions to `false` with a `"power:changed"` `{ suspended: false }` broadcast only on `"unlock-screen"`

#### R4: Renderer `RelayMux` suspends immediately on system sleep/lock and blocks Dark Wake reconnects
`app/frontend/src/lib/shell.ts` SHALL expose non-throwing, structurally-narrowed `canSubscribeShellPower()` and `onShellPowerChanged(handler)` helpers that degrade to `false` / no-op disposer in plain browsers and older desktop shells. `RelayMux` SHALL subscribe via `onShellPowerChanged` alongside its wake listeners (cleaning up on `close()`). On `{ suspended: true }`, `RelayMux` MUST cancel any pending reconnect timer and immediately suspend all live streams (`suspendLiveStreams()`). While `systemSuspended` is `true`, `RelayMux` MUST NOT connect, reconnect, probe liveness, or resume streams in response to `online`, `pageshow`, `visibilitychange`, or new `openStream` calls (new streams register in `suspended: true` state). On `{ suspended: false }`, `RelayMux` SHALL clear `systemSuspended` and resume suspended streams (with `noSelect: true`) + probe liveness ONLY when `document.visibilityState === "visible"` (or `document` is undefined).

- **GIVEN** a desktop-shell `RelayMux` with a live stream on `@61`
- **WHEN** `power:changed` `{ suspended: true }` arrives and macOS subsequently fires `window` `"online"` during a Dark Wake
- **THEN** the stream closes immediately on suspend and the `"online"` event opens no WebSocket and sends no `open` op

- **GIVEN** a `RelayMux` suspended by `{ suspended: true }` while the page is visible
- **WHEN** `power:changed` `{ suspended: false }` arrives
- **THEN** `RelayMux` reconnects and re-opens the stream with `"noSelect": true`

- **GIVEN** a `RelayMux` suspended by `{ suspended: true }` while the page is hidden (`visibilityState === "hidden"`)
- **WHEN** `power:changed` `{ suspended: false }` arrives
- **THEN** streams remain suspended until `visibilitychange` transitions to `"visible"`

### Viewer Identity: Canonical Machine Names

#### R5: Propagate Tailscale peer node identity through `tsnet` `WhoIsMiddleware`
`tailnet.CallerIdentity` in `app/backend/internal/tailnet/whois.go` SHALL include `ComputedName string` and `NodeName string` (FQDN with trailing `.` stripped). `tsnetBackend.WhoIs` in `app/backend/internal/tailnet/backend_tsnet.go` SHALL populate them from `res.Node.ComputedName` and `strings.TrimSuffix(res.Node.Name, ".")`. `WhoIsMiddleware` SHALL attach the authenticated `*CallerIdentity` to the request context and expose `CallerIdentityFromContext(ctx context.Context) (*CallerIdentity, bool)`.

- **GIVEN** an HTTP/WebSocket request authenticated by `WhoIsMiddleware` on the embedded `tsnet` listener
- **WHEN** a downstream handler calls `tailnet.CallerIdentityFromContext(r.Context())`
- **THEN** it receives the caller's `ComputedName` (e.g. `"macbook-pro"`) and `NodeName` (e.g. `"macbook-pro.bat-ordinal.ts.net"`) without issuing another lookup

#### R6: Resolve canonical viewer peer display names once at `/ws/terminals` upgrade
`handleTerminalsWS` in `app/backend/api/terminals_ws.go` SHALL resolve `tc.peer` once per WebSocket upgrade via a peer resolver (`app/backend/api/peer_resolver.go`) using the following precedence ladder (display-only, never authorization, never failing the upgrade):
1. Extract raw peer via `peerFromRequest(r)` (first hop of `X-Forwarded-For`, else `RemoteAddr` host).
2. Derive Tailscale peer `(computedName, fqdn)`: first from `tailnet.CallerIdentityFromContext(r.Context())`; else, if raw peer is a Tailscale IP (`100.64.0.0/10` IPv4 or `fd7a:115c:a1e0::/48` IPv6), look up via an in-memory TTL-cached `tailscale whois --json <ip>` subprocess (`exec.CommandContext` with 2 s timeout, argv slice — never shell strings; 5 min positive TTL, 1 min negative TTL, bounded cache size, concurrency-safe). If `Node.ComputedName` is empty, fall back to the first DNS label of `Node.Name`.
3. If `fqdn` is non-empty, best-effort read `hosts.yaml` (`s.hostsPath()` via `hosts.Load`, silent on missing/unreadable file): if any entry's `url` or `canonical_url` host matches `fqdn` (case-insensitive, trailing `.` trimmed), return that entry's `Name`.
4. Else if `computedName` is non-empty, return `computedName` (e.g. `"sahils-mac-mini"`, `"macbook-pro"`, `"iphone183"`).
5. Else if raw peer parses as a loopback IP (`127.0.0.1` / `::1`), return this daemon's own canonical name (`strings.TrimSpace(settings.Load().InstanceName)`, else short `s.hostname` before first `.`, else `"local"`).
6. Else return the raw peer string from `peerFromRequest(r)`.

- **GIVEN** a `/ws/terminals` upgrade from Tailscale IPv6 `fd7a:115c:a1e0::b334:b54` via `X-Forwarded-For` where `tailscale whois --json` reports `ComputedName: "macbook-pro"` and `Name: "macbook-pro.bat-ordinal.ts.net."`
- **WHEN** `hosts.yaml` has no matching entry
- **THEN** `tc.peer` resolves to `"macbook-pro"` (surfaced in `sessions[].viewers[].peer` and `terminals: liveness deadline expired` logs)

- **GIVEN** the same upgrade when `hosts.yaml` has an entry named `"work-mbp"` with `canonical_url: "https://macbook-pro.bat-ordinal.ts.net"`
- **WHEN** the peer resolver runs
- **THEN** `tc.peer` resolves to `"work-mbp"`

- **GIVEN** a `/ws/terminals` upgrade from `127.0.0.1` or `::1` on a daemon with `InstanceName: "ws-02"` (or unset and `hostname: "ws-02.local"`)
- **WHEN** the peer resolver runs
- **THEN** `tc.peer` resolves to `"ws-02"`

- **GIVEN** a `/ws/terminals` upgrade from a non-Tailscale LAN IP `192.168.1.50` or when `tailscale` CLI fails/is unavailable
- **WHEN** the peer resolver runs
- **THEN** `tc.peer` falls back to the raw IP without invoking `tailscale` for non-Tailscale IPs and without failing the WebSocket upgrade

### Design Decisions

#### `noSelect: true` on Reconnect/Resume Rather Than Removing `SelectWindowInSession` Globally
**Decision**: Gate `SelectWindowInSession` in `terminals_ws.go` behind `!op.NoSelect` and emit `noSelect: true` from `RelayMux` on reconnects (`hasOpened === true`) and suspension resumes (`resumeSuspended()`).
**Why**: Preserves initial-open selection for cold deep-links (before the first SSE snapshot), cross-session clicks (preventing a stale-window frame from tripping the View Transition first-write gate if `/ws/terminals` beats `POST /select`), and `quake-terminal` on legacy multi-window sessions, while completely stopping passive reconnects from mutating tmux's active window.
**Rejected**: Removing `SelectWindowInSession` unconditionally from `terminals_ws.go` (introduces initial-paint races on cross-session switches and cold deep-links) or forcing `_rk-iso-*` isolated sessions for every viewer (changes cross-device/tmux-native active-window mirroring semantics).
*Introduced by*: 261215-w0s3-prevent-reconnect-tab-switch-peer-names

#### Independent Sleep and Lock Flags in `power-state.ts`
**Decision**: Track `{ sleeping, locked }` separately in `app/desktop/src/power-state.ts` and broadcast `"power:changed"` `{ suspended: sleeping || locked }` only on effective transitions.
**Why**: On macOS, waking from sleep while the screen is still locked fires `resume` before `unlock-screen`; collapsing them into a single boolean would prematurely reconnect streams while locked. Keeping the reducer pure makes every interleaving trivially unit-testable under `node:test`.
**Rejected**: Single boolean toggled by all four events (breaks `suspend` → `lock-screen` → `resume` → `unlock-screen` ordering).
*Introduced by*: 261215-w0s3-prevent-reconnect-tab-switch-peer-names

#### Tailscale `ComputedName` with `hosts.yaml` Override for Viewer Peer Names
**Decision**: Resolve viewer `peer` once at `/ws/terminals` upgrade via `hosts.yaml` FQDN match → `tsnet` `WhoIs` `ComputedName` → TTL-cached `tailscale whois --json` `ComputedName` → loopback self-name → raw IP.
**Why**: Viewer-only devices (iPhone, iPad, MacBook Pro) are not always in `hosts.yaml`, and iOS/iPadOS report `HostName: "localhost"` while `ComputedName` is always the clean MagicDNS label (`sahils-mac-mini`, `macbook-pro`, `iphone183`). Resolving once at upgrade adds zero SSE hot-path cost and requires no client-side headers.
**Rejected**: `hosts.yaml`-only lookup (misses viewer-only devices and hosts without `hosts.yaml`), raw `HostName` (returns `"localhost"` for iPhones/iPads), or trusting a client-supplied hostname header.
*Introduced by*: 261215-w0s3-prevent-reconnect-tab-switch-peer-names

## Tasks

### Phase 1: Core Backend & Desktop Shell

- [x] T001 Add optional `noSelect` boolean to `controlIn`/`openOp` and skip `SelectWindowInSession` when `op.NoSelect` is true in `app/backend/api/terminals_ws.go`, with unit and live-tmux relay tests in `app/backend/api/terminals_ws_test.go` and `app/backend/api/terminals_relay_test.go` <!-- R1 -->
- [x] T002 [P] Propagate `ComputedName`/`NodeName` and `CallerIdentityFromContext` in `app/backend/internal/tailnet/whois.go`, `app/backend/internal/tailnet/backend_tsnet.go`, and `app/backend/internal/tailnet/whois_test.go`; implement TTL-cached canonical peer-name resolution in `app/backend/api/peer_resolver.go` and `app/backend/api/peer_resolver_test.go`, and wire it into `Server` (`app/backend/api/router.go`) and `handleTerminalsWS` (`app/backend/api/terminals_ws.go`) <!-- R5, R6 -->
- [x] T003 [P] Implement pure sleep/lock reducer in `app/desktop/src/power-state.ts` and `app/desktop/src/power-state.test.ts`; subscribe to Electron `powerMonitor` (`suspend`/`resume`/`lock-screen`/`unlock-screen`) broadcasting `"power:changed"` via `broadcastToHostViews` in `app/desktop/src/main.ts`; expose `runkitShell.power.onChange` in `app/desktop/src/preload.ts` <!-- R3 -->

### Phase 2: Frontend Integration

- [x] T004 Add structurally-narrowed `canSubscribeShellPower`/`onShellPowerChanged` in `app/frontend/src/lib/shell.ts` and `app/frontend/src/lib/shell.test.ts`; update `RelayMux` in `app/frontend/src/lib/relay-mux.ts` and `app/frontend/src/lib/relay-mux.test.ts` to track `hasOpened`, send `noSelect: true` on reconnect and suspension resume, and suspend immediately / block Dark Wake reconnects on `systemSuspended` <!-- R2, R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `openOp` decodes optional `noSelect`; `attachStream` skips `SelectWindowInSession` when `op.NoSelect` is `true` while still resolving the session and returning `4004` for nonexistent windows
- [x] A-002 R2: `RelayMux` omits `noSelect` on initial `open` (including when queued before `ws.onopen`) and sends `noSelect: true` on every socket reconnect and every suspension resume
- [x] A-003 R3: `app/desktop/src/power-state.ts` tracks `sleeping` and `locked` independently; `main.ts` hooks `powerMonitor` `suspend`/`resume`/`lock-screen`/`unlock-screen` and broadcasts `"power:changed"` via `broadcastToHostViews` on effective transitions; `preload.ts` exposes `runkitShell.power.onChange`
- [x] A-004 R4: `app/frontend/src/lib/shell.ts` exposes non-throwing `canSubscribeShellPower`/`onShellPowerChanged`; `RelayMux` immediately suspends live streams on `suspended: true`, blocks Dark Wake (`online`/`pageshow`/`visibilitychange`/`connect`/`openStream`) while suspended, and resumes (with `noSelect: true`) on `suspended: false` only when visible
- [x] A-005 R5: `tailnet.CallerIdentity` carries `ComputedName` and `NodeName` from `tsnetBackend.WhoIs`, and `WhoIsMiddleware` exposes it via `tailnet.CallerIdentityFromContext`
- [x] A-006 R6: `handleTerminalsWS` resolves `tc.peer` once at upgrade via `hosts.yaml` FQDN match → `tsnet` WhoIs `ComputedName` → TTL-cached `tailscale whois --json` `ComputedName` → loopback self-name → raw IP fallback

### Behavioral Correctness

- [x] A-007 R1: Live tmux relay test confirms a reconnect `open` with `noSelect: true` targeting a non-active window `@B` leaves session active window on `@A`
- [x] A-008 R2: `RelayMux` unit tests verify initial open has no `noSelect`, post-drop reconnect sends `noSelect: true`, and post-suspension resume (both on open socket and after socket close) sends `noSelect: true`
- [x] A-009 R3: `power-state.test.ts` covers `suspend` → `lock-screen` → `resume` → `unlock-screen` interleavings and verifies no duplicate transitions

### Scenario Coverage

- [x] A-010 R4: `relay-mux.test.ts` verifies `setSystemSuspended(true)` immediately sends `close`, ignores subsequent `online` / `pageshow` / `visibilitychange → visible` / `probeLiveness` events, and `setSystemSuspended(false)` resumes with `noSelect: true` when visible and stays suspended when hidden
- [x] A-011 R6: `peer_resolver_test.go` verifies every rung of the resolution ladder (`hosts.yaml` match, `tsnet` context identity, cached host `tailscale whois --json` for IPv4 CGNAT and IPv6 Tailscale ULA, negative-cache / missing-CLI fallback, loopback self-name via `InstanceName` and short `hostname`, non-Tailscale IP passthrough without invoking subprocess)

### Edge Cases & Error Handling

- [x] A-012 R4: `openStream` invoked while `systemSuspended` is `true` registers the stream suspended without opening a WebSocket, and opens it once system resumes while visible
- [x] A-013 R6: `tailscale whois` failure, malformed JSON, timeout, or absent binary never fails `/ws/terminals` upgrade and degrades cleanly to the raw IP; concurrent upgrades are race-free under `go test -race`

### Code Quality

- [x] A-014 Pattern consistency: New Go and TypeScript code follows surrounding conventions (named types/guards, no `as` casts in `shell.ts`, `exec.CommandContext` with timeout and explicit argv slices)
- [x] A-015 No unnecessary duplication: Reuses `broadcastToHostViews` in `main.ts`, `hosts.Load` in `peer_resolver.go`, and `suspendLiveStreams`/`resumeSuspended` in `relay-mux.ts`
- [x] A-016 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, and desktop build/unit tests (`cd app/desktop && npm run build && npm test`) all pass *(verified via `just lint`, `just test-backend`, `go test -race ./api ./internal/tailnet`, `just test-frontend`, `tsc --noEmit`, and `just test-desktop-unit`)*

### Security

- [x] A-017 R6: Host `tailscale whois` invokes `exec.CommandContext` with explicit argument slice (`"whois"`, `"--json"`, `ip.String()`) and a 2 s timeout after strict `netip.ParseAddr` + Tailscale prefix validation — never shell strings and never passing unvalidated `X-Forwarded-For` text to a subprocess (Constitution §I)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this change adds new functionality without making existing code redundant.

## Deferred Findings

- should-fix — `app/backend/api/peer_resolver.go:206` — `resolvePeerName` passes `r.Context()` into `lookupTailscaleIP` after `upgrader.Upgrade(w, r, nil)` in `terminals_ws.go:374`, contradicting `terminals_ws.go:363`'s own post-hijack context note; rooting the bounded 2 s subprocess context from `context.WithoutCancel(r.Context())` or `context.Background()` avoids spurious `context canceled` negative-cache entries if a server/wrapper cancels `r.Context()` on hijack.
- should-fix — `app/backend/api/peer_resolver_test.go:21` — `execTailscaleWhoIs` (`app/backend/api/peer_resolver.go:84-106`) is bypassed by the injected `whoisFn` in all subtests; add a unit test (e.g., stub `tailscale` binary on `PATH` or extracted JSON parser) covering valid JSON, empty `ComputedName` falling back to `firstDNSLabel(Node.Name)`, and malformed JSON.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Confident | Bound the in-memory peer-resolver cache to 256 entries (evicting expired entries or resetting on cap) so untrusted `X-Forwarded-For` values cannot grow memory unboundedly | Constitution §I/§II — in-memory cache must stay bounded even under spoofed display headers | S:80 R:95 A:95 D:90 |
| 2 | Confident | Skip `SelectWindowInSession` unconditionally when `op.NoSelect` is `true` (not just for home sessions) | Pin and iso sessions only ever hold a single window which is already active, so skipping avoids an unnecessary tmux subprocess on reconnect for all session kinds | S:85 R:95 A:95 D:90 |
| 3 | Confident | Normalize loopback `InstanceName` / short `hostname` fallback to `"local"` only when both `InstanceName` and `Server.hostname` are empty | Matches existing `/api/health` identity convention while guaranteeing a non-empty display label on loopback | S:80 R:95 A:90 D:85 |

3 assumptions (0 certain, 3 confident, 0 tentative).
