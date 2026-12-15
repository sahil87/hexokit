# Plan: Link New Host Command & Unified Remote Onboarding

**Change**: 261215-f1q3-link-new-host-command
**Intake**: `intake.md`

## Requirements

### Tailscale: Outbound `tsnet` Dialing

#### R1: Outbound `Dial` on `tailnet.Backend` and `tailnet.Manager`
`tailnet.Backend` (`app/backend/internal/tailnet/manager.go`) MUST expose `Dial(ctx context.Context, network, addr string) (net.Conn, error)`, implemented on `tsnetBackend` (`app/backend/internal/tailnet/backend_tsnet.go`) by delegating to `b.srv.Dial(ctx, network, addr)` (returning an error when `b.srv == nil`). `tailnet.Manager` MUST expose `CanDial() bool` and `DialContext(ctx context.Context, network, addr string) (net.Conn, error)`, acquiring `m.mu.RLock()` only long enough to check `m.status.State == StateReady` and capture `m.activeBackend` before dialing without holding the lock.

- **GIVEN** a `tailnet.Manager` whose embedded `tsnet` backend is in `StateReady`
- **WHEN** `CanDial()` and `DialContext(ctx, "tcp", "hk-peer.tail1234.ts.net:443")` are called
- **THEN** `CanDial()` returns `true` and `DialContext` invokes `backend.Dial` without holding `m.mu`
- **AND** when `tsnet` is not in `StateReady` (e.g. `StateOff`, `StateNeedsLogin`, `StateWaitingCert`, or closed), `CanDial()` returns `false` and `DialContext` returns a non-nil error without dialing.

#### R2: `tsnet`-Aware Host HTTP Client on `api.Server`
`api.Server` (`app/backend/api/hosts.go`, `app/backend/api/router.go`) SHALL provide a `hostsClient() *http.Client` helper used by `handleHostsAdd`, `handleHostsCheck`, `handleHostsUpdateURL`, and `handleHostsLink`. When `s.hostsHTTPClient` is non-nil (test injection seam), `hostsClient()` MUST return it directly. Otherwise it SHALL use a bounded `*http.Client` that refuses redirects (`http.ErrUseLastResponse`) and whose `http.Transport.DialContext` routes addresses whose lowercased hostname strictly ends with `.ts.net` (excluding bare `ts.net`) through `s.tailnet.DialContext` whenever `s.tailnet != nil && s.tailnet.CanDial()`, falling back to `(&net.Dialer{Timeout: 5 * time.Second}).DialContext` for all other hosts or when `tsnet` is inactive.

- **GIVEN** an `api.Server` with `s.tailnet` in `StateReady` and `s.hostsHTTPClient == nil`
- **WHEN** `handleHostsAdd`, `handleHostsCheck`, `handleHostsUpdateURL`, or `handleHostsLink` dials `https://hk-peer.tail1234.ts.net`
- **THEN** the transport dials via `s.tailnet.DialContext`
- **AND** dialing `http://127.0.0.1:6123` or `https://hexokit.example.com` uses the standard `net.Dialer`.

### Hosts & API: Local-Only Link Endpoint & Live SSE Signal

#### R3: Loopback-Only `POST /api/hosts/link` Endpoint
`api.Server` MUST register `POST /api/hosts/link` (uniform POST per Constitution IX) enforcing `isLoopbackRemoteAddr(r.RemoteAddr) && strings.TrimSpace(r.Header.Get("X-Forwarded-For")) == ""` (returning `403 Forbidden` otherwise to prevent SSRF pivoting). On a valid loopback request (`{peerUrl, name?, oneWay?}`, body capped at 16 KiB):
1. It MUST normalize `peerUrl` via `hosts.NormalizeOrigin` and validate optional `name` via `hosts.ValidateName` (`400 Bad Request` on invalid input).
2. It MUST require a non-empty local `s.canonicalURL()` (`409 Conflict` with an actionable `'xk tailscale on'` hint when empty) and refuse linking a host to itself via `hosts.IsSelf` (`409 Conflict`).
3. It MUST send `POST <peerOrigin>/api/hosts/add` with `{"url": selfCanonical, "name": name}` using `s.hostsClient()` under a bounded timeout (15 s), refusing redirects and capping response reads at 64 KiB, mapping peer `400`/`409` errors cleanly and transport/5xx failures to `502 Bad Gateway`.
4. Unless `oneWay` is `true`, it SHALL also register `peerOrigin` into local `hosts.yaml` idempotently (probing `<peerOrigin>/api/health` via `s.hostsClient()`, refusing `IsSelf`, upserting via `hosts.Update`), recording any non-fatal local registration issue in `warning` without failing the already-completed peer registration, and returning `200 OK` with `{selfUrl, selfName, peerUrl, peerName, mutual, existingOnPeer, existingLocally, warning?}`.

- **GIVEN** a request to `POST /api/hosts/link` arriving over `tsnet` or with a non-empty `X-Forwarded-For` header
- **WHEN** `handleHostsLink` runs
- **THEN** it responds `403 Forbidden` without making any outbound HTTP call.

- **GIVEN** a loopback request `POST /api/hosts/link` with `{"peerUrl": "https://hk-a.tail1234.ts.net"}` on a daemon whose `canonicalURL()` is `https://hk-b.tail1234.ts.net`
- **WHEN** `handleHostsLink` runs with `oneWay: false`
- **THEN** it posts `{"url": "https://hk-b.tail1234.ts.net"}` to `https://hk-a.tail1234.ts.net/api/hosts/add`
- **AND** it probes `https://hk-a.tail1234.ts.net/api/health`, saves `hk-a` to local `hosts.yaml`, emits `event: hosts`, and returns `200 OK` with `mutual: true`.

#### R4: Host-Global `event: hosts` SSE Broadcast
`sseHub` (`app/backend/api/sse.go`) and `api.Server` (`app/backend/api/router.go`) MUST expose `NotifyHostsChanged()` which increments a monotonic `hostsGen uint64` counter under `h.mu` and broadcasts a global `event: hosts` frame (`{"gen":<N>}`) to all connected `/ws/state` subscribers. `handleHostsAdd` (when `hosts.yaml` changed), `handleHostsRemove`, `handleHostsUpdateURL`, and `handleHostsLink` (when local `hosts.yaml` changed) MUST call `s.NotifyHostsChanged()`.

- **GIVEN** a client connected to `/ws/state`
- **WHEN** a remote host registers itself via `POST /api/hosts/add` (adding or updating an entry in `hosts.yaml`)
- **THEN** `/ws/state` broadcasts `event: hosts` with `{"gen": 1}` (and monotonically increasing `gen` on subsequent mutations)
- **AND** a no-op idempotent `POST /api/hosts/add` that does not modify `hosts.yaml` does not emit a spurious `event: hosts` frame.

### CLI: `xk hosts link` & Bidirectional SSH Bootstrap

#### R5: `xk hosts link` CLI Subcommand
`app/backend/cmd/xk/hosts.go` MUST add `hosts link <peer-url> [--name NAME] [--one-way] [--timeout DURATION] [--json]` under `hostsCmd` with `usageArgs(cobra.ExactArgs(1))` and `outputSink`:
1. Validate `<peer-url>` (`hosts.NormalizeOrigin`) and optional `--name` (`hosts.ValidateName`) client-side (exit 2 on usage error).
2. Probe local daemon `/api/health` at `resolveOrigin(ctx)`; when unreachable, run `<self-exe> daemon start` via `exec.CommandContext` (60 s timeout, explicit argv slice, no shell string) and emit progress notes to stderr (`sink.Notef`).
3. Query local `GET /api/tailscale/status`; if `canonicalUrl == ""`, enable built-in Tailscale (`POST /api/settings` `{"tailscale.enabled": true}`) and poll `GET /api/tailscale/status` until `StateReady` (reusing `tailscale.go`'s deduplicated polling loop, bounded by `--timeout`, default 5 m, streaming login URLs / Tailnet Lock / approval / cert notes to stderr).
4. Call local `POST /api/hosts/link` with `{peerUrl, name, oneWay}`.
5. Emit progress notes to stderr (suppressed under `-q`/`--quiet`) and either the bare local canonical HTTPS URL to stdout (`sink.Dataf`) or the standard `--json` envelope (`outputSink.Envelope`). `xk tailscale` SHALL remain the sole Tailscale command name (no `tsnet` alias).

- **GIVEN** a fresh host where the daemon is stopped and Built-in Tailscale is off
- **WHEN** the user runs `xk hosts link https://hk-a.tail1234.ts.net`
- **THEN** the CLI starts the local daemon, enables Built-in Tailscale and waits for `StateReady`, calls local `POST /api/hosts/link`, and prints this host's canonical HTTPS URL to stdout.

- **GIVEN** an invalid URL or invalid `--name` passed to `xk hosts link`
- **WHEN** `xk hosts link` runs
- **THEN** it exits with status code 2 without starting the daemon or mutating settings.

#### R6: Best-Effort Bidirectional Peer-Back in `xk hosts bootstrap`
In `app/backend/internal/hosts/bootstrap.go`, after `Bootstrap` probes `<remoteCanonical>/api/health` successfully and saves the remote entry locally, if `opts.SelfCanonicalURL != ""` (normalized via `hosts.NormalizeOrigin`), `Bootstrap` SHALL send a best-effort `POST <remoteCanonical>/api/hosts/add` with `{"url": selfCanonical}` using `opts.HTTPClient` (5 s timeout, redirects refused, body capped at 64 KiB). A failure of this peer-back call MUST NOT fail the bootstrap and SHALL append a non-fatal note to `BootstrapResult.Warning`.

- **GIVEN** `hosts.Bootstrap` runs with `opts.SelfCanonicalURL` set to `https://hk-a.tail1234.ts.net` and the remote host reaches `https://hk-b.tail1234.ts.net`
- **WHEN** the remote `/api/health` probe succeeds
- **THEN** `Bootstrap` sends `POST https://hk-b.tail1234.ts.net/api/hosts/add` with `{"url": "https://hk-a.tail1234.ts.net"}`
- **AND** if that peer-back call fails, `Bootstrap` still succeeds, keeps the local `hosts.yaml` entry, and records a non-fatal warning.

### Frontend UI: Unified `Settings → Remote → Other hosts` & Live Refresh

#### R7: Live `event: hosts` Subscription in `SessionContext` and `SettingsRemotePanel`
`app/frontend/src/contexts/session-context.tsx` MUST handle `event: hosts` frames from `/ws/state`, maintain a `hostsGen` counter in context, and export `useHostsGen(): number`. `app/frontend/src/components/settings-remote-panel.tsx` MUST watch `useHostsGen()` and, whenever `hostsGen` advances past its initial observed value:
- On `surface === "browser"` or `isRemoteShellHost`: call `loadHostEntries()` (and `runReachabilityCheck()` on browser).
- On `surface === "shell"` when viewing the local host (`!isRemoteShellHost`): call `refreshShellServers()` so Desktop Shell reconciles `hosts.yaml` via `hosts:list` without modifying `app/desktop/src/`.

- **GIVEN** `Settings → Remote` is open in the browser or on the local host in Desktop Shell
- **WHEN** `/ws/state` delivers `event: hosts` with `{"gen": 1}`
- **THEN** `SettingsRemotePanel` re-fetches host entries (or `refreshShellServers()` on local Desktop Shell) and renders the newly registered host without a page reload.

#### R8: Consolidated `Link new host` Panel with Strict Gating & `+ Add host` CLI Hint
`app/frontend/src/components/settings-remote-other-hosts.tsx` and `settings-remote-panel.tsx` MUST consolidate **Other hosts** onboarding into exactly two action buttons: **`+ Add host`** and **`Link new host`** (retiring the separate top-level `Add via SSH` button):
1. **`+ Add host`** (`AddHostForm`): retains live `/api/health` probe + save and adds a one-line helper text under the Host URL field pointing users to `xk tailscale on` or `xk whoami` on the other machine.
2. **`Link new host`** (`LinkHostPanel`, `data-testid="link-host-panel"`):
   - When `canAddViaSsh` is true, renders two mode tabs: **`Run on remote machine`** (`data-testid="link-host-tab-command"`) and **`Run over SSH`** (`data-testid="link-host-tab-ssh"`). When `canAddViaSsh` is false, renders the **Run on remote machine** view directly without a tab strip.
   - Default active tab SHALL be `Run on remote machine` when `linkTargetCanonicalUrl !== ""`, and `Run over SSH` when `linkTargetCanonicalUrl === ""` and `canAddViaSsh` is true.
   - `linkTargetCanonicalUrl` is derived in `SettingsRemotePanel` as `status.canonicalUrl` on browser or local Desktop Shell, and the local host entry's `canonicalUrl` from `shellServers` when Desktop Shell views a remote host.
   - **Strict gating on `Run on remote machine`**:
     - When `linkTargetCanonicalUrl !== ""`: renders a `New machine` | `Already installed` variant toggle (default `New machine`), displays the copyable command (`(command -v xk >/dev/null || curl -fsSL https://hexokit.com/install | sh -s -- hexokit) && PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/home/linuxbrew/.linuxbrew/bin" xk hosts link <linkTargetCanonicalUrl>` for `New machine`; `xk hosts link <linkTargetCanonicalUrl>` for `Already installed`) with a `CopyValueButton`, plus a live-arrival note.
     - When `linkTargetCanonicalUrl === ""`: renders a strict gate card (`data-testid="link-host-tailscale-gate"`) with NO setup-only fallback command. When configuring the local host (`surface === "browser"` or `!isRemoteShellHost`), offers a 1-click **`Enable Built-in Tailscale`** button if `tailscale.enabled` is false (committing `tailscale.enabled: true`), or a progress note if already enabled and still initializing. When Desktop Shell views a remote host whose local machine has no canonical URL, explains that auto-link requires Built-in Tailscale on this computer and points to **Run over SSH** (if available) or **`+ Add host`**.
   - **`Run over SSH`**: renders `AddSshHostForm` inline inside `LinkHostPanel` (preserving `data-testid="add-ssh-host-form"`, `add-ssh-target`, `add-ssh-progress`, and streaming progress/login URLs/lock commands).

- **GIVEN** `Settings → Remote → Other hosts` on a host with `canonicalUrl: "https://hk-loom2.tail1234.ts.net"`
- **WHEN** the user clicks `Link new host`
- **THEN** `LinkHostPanel` opens on `Run on remote machine` with the `New machine` command containing `xk hosts link https://hk-loom2.tail1234.ts.net` and a copy button, and switching to `Already installed` shows `xk hosts link https://hk-loom2.tail1234.ts.net`.

- **GIVEN** `Settings → Remote → Other hosts` on a local host with `canonicalUrl: ""` and `tailscale.enabled: false`
- **WHEN** the user opens `Link new host` and selects `Run on remote machine` (defaulting to `Run over SSH` first when `canAddViaSsh` is true)
- **THEN** `data-testid="link-host-tailscale-gate"` renders with no copyable setup command and an `Enable Built-in Tailscale` button that commits `tailscale.enabled: true`.

### Documentation & Toolkit Conformance

#### R9: CLI Help Dump, Embedded Skill Docs, and PR Evidence Specs
`app/backend/cmd/xk/help_dump_test.go` (and any golden help-dump fixtures) and `app/backend/cmd/xk/skill/` MUST document `xk hosts link` in conformance with `shll standards`. A CLI demo spec at `app/backend/tests/demo/hosts-link.demo` and web demo coverage in `app/frontend/tests/demo/settings-remote.demo.ts` MUST exercise the new CLI command and unified `Link new host` UI for `just demo --before`.

- **GIVEN** `just test-backend` and `just test-demo` run against the updated binary
- **WHEN** the help-dump and CLI demo tests execute
- **THEN** `xk hosts --help` and `xk hosts link --help` match the golden expectations and the CLI demo transcript captures `xk hosts link` behavior cleanly.

### Non-Goals

- Adding a `xk tsnet` alias — user explicitly decided to keep `xk tailscale` only.
- Short-lived pairing tokens or pairing state on the peer host — owner-only `tsnet` `WhoIsMiddleware` already authenticates the callback without introducing mutable state (Constitution II).
- Modifying `app/desktop/src/` or `runkitShell` IPC contracts — existing `hosts:list` → `reconcileHostsYaml()` suffices when triggered by `event: hosts`.
- Setup-only fallback commands in the gated `Run on remote machine` tab — strict gating was explicitly chosen.

### Design Decisions

#### Outbound `tsnet` dialing inside the daemon for `hostsClient()` and `POST /api/hosts/link`
**Decision**: Expose `Dial` on `tailnet.Backend` and `DialContext`/`CanDial` on `tailnet.Manager`, route `*.ts.net` dials in `api.Server.hostsClient()` through `tailnet.Manager` when `tsnet` is ready, and execute `xk hosts link`'s peer callback through loopback-only `POST /api/hosts/link` on the local daemon.
**Why**: Hosts running embedded `tsnet` without system `tailscaled` cannot resolve or reach `*.ts.net` peers from OS `net/http` (neither for B→A link registration nor for A→B `/api/health` probing). Keeping `POST /api/hosts/link` strictly loopback-only (`isLoopbackRemoteAddr` + empty `X-Forwarded-For`) prevents remote callers from pivoting outbound HTTP requests through the daemon (Constitution I).
**Rejected**: Exposing an open loopback HTTP/CONNECT proxy for `tsnet` (unnecessary attack surface) or requiring system `tailscaled` for `xk hosts link` (breaks bare container/VM onboarding).
*Introduced by*: 261215-f1q3-link-new-host-command

#### Tokenless bidirectional link over `tsnet` `WhoIs`
**Decision**: Authenticate `POST <peer>/api/hosts/add` from `xk hosts link` solely through the peer's existing `tsnet` `WhoIsMiddleware` (owner-only by default), and register both directions by default (`--one-way` opt-out).
**Why**: Produces a short, non-expiring, secret-free copyable command safe for clipboard and shell history, requires zero ephemeral pairing state on the peer (Constitution II), and ensures Conductors and `--host` work symmetrically on both hosts.
**Rejected**: Short-lived in-memory pairing tokens (adds expiry friction, clipboard secrets, and daemon state without narrowing the `tsnet` threat model).
*Introduced by*: 261215-f1q3-link-new-host-command

#### Strictly gated `Link new host` panel unifying remote command and SSH
**Decision**: Collapse `Add via SSH` into a single `Link new host` panel alongside `Run on remote machine`, strictly gating the copyable auto-link command behind a non-empty `canonicalUrl` (with 1-click `Enable Built-in Tailscale` on the local host) and defaulting to `Run over SSH` when gated and SSH is available.
**Why**: Reduces **Other hosts** to two clear concepts (`+ Add host` for already-configured URLs vs `Link new host` for remote setup+link) and ensures the copyable command always completes all three steps instead of silently dropping Step 3.
**Rejected**: Keeping three separate onboarding buttons or emitting a degraded setup-only command in the copy tab when `canonicalUrl` is empty.
*Introduced by*: 261215-f1q3-link-new-host-command

## Tasks

### Phase 1: Outbound `tsnet` Dialing & SSE Host Signal

- [x] T001 Add `Dial(ctx, network, addr)` to `tailnet.Backend` in `app/backend/internal/tailnet/manager.go`, implement it on `tsnetBackend` in `app/backend/internal/tailnet/backend_tsnet.go`, add `CanDial()` and `DialContext()` on `tailnet.Manager`, and add unit tests in `app/backend/internal/tailnet/manager_test.go` <!-- R1 -->
- [x] T002 [P] Add `hostsGen` + `notifyHostsChanged()` (`event: hosts`) to `sseHub` in `app/backend/api/sse.go`, expose `Server.NotifyHostsChanged()` in `app/backend/api/router.go`, and add SSE tests in `app/backend/api/sse_test.go` <!-- R4 -->

### Phase 2: Backend Host Link API, CLI & Bidirectional Bootstrap

- [x] T003 Add `s.hostsClient()` (`*.ts.net` routing via `s.tailnet.DialContext` when ready, seam-preserving when `s.hostsHTTPClient != nil`), wire `s.NotifyHostsChanged()` into `handleHostsAdd`/`Remove`/`UpdateURL`, and implement loopback-only `POST /api/hosts/link` in `app/backend/api/hosts.go` and `app/backend/api/router.go`, with comprehensive unit tests in `app/backend/api/hosts_test.go` <!-- R2 --> <!-- rework: also call s.NotifyHostsChanged() on handleHostsConnectSSH success -->
- [x] T004 Refactor reusable Tailscale readiness polling helper in `app/backend/cmd/xk/tailscale.go` and implement `xk hosts link <peer-url> [--name NAME] [--one-way] [--timeout DURATION] [--json]` in `app/backend/cmd/xk/hosts.go` (auto-starting daemon if down, auto-enabling Tailscale if needed, calling local `POST /api/hosts/link`, honoring `-q` and `--json`), with unit tests in `app/backend/cmd/xk/hosts_test.go` <!-- R5 -->
- [x] T005 [P] Add best-effort bidirectional peer-back (`POST <remoteCanonical>/api/hosts/add` when `opts.SelfCanonicalURL != ""`) in `app/backend/internal/hosts/bootstrap.go` and unit tests in `app/backend/internal/hosts/bootstrap_test.go` <!-- R6 -->

### Phase 3: Frontend Live Refresh & Unified `Link new host` UI

- [x] T006 Handle `event: hosts` in `app/frontend/src/contexts/session-context.tsx` (exporting `useHostsGen()`), add unit tests in `app/frontend/src/contexts/session-context.test.tsx`, and wire `useHostsGen()` refresh in `app/frontend/src/components/settings-remote-panel.tsx` (browser `loadHostEntries` + reachability check, local Desktop Shell `refreshShellServers`, remote Desktop Shell `loadHostEntries`) <!-- R7 -->
- [x] T007 Consolidate `SettingsRemoteOtherHosts` in `app/frontend/src/components/settings-remote-other-hosts.tsx` and props in `app/frontend/src/components/settings-remote-panel.tsx` into `+ Add host` (with CLI hint) and `Link new host` (`LinkHostPanel` with `Run on remote machine` strict gate + `New machine`/`Already installed` command toggle + `Run over SSH` tab + default-tab logic), updating unit tests in `app/frontend/src/components/settings-remote-panel.test.tsx` <!-- R8 -->

### Phase 4: Integration Tests, Docs & Demo Specs

- [x] T008 Update Playwright e2e coverage in `app/frontend/tests/e2e/settings-remote.spec.ts` (with Constitution-compliant JSDoc intent comments) covering `+ Add host` CLI hint, strictly gated `Link new host`, 1-click `Enable Built-in Tailscale`, ready command variants & copy, collapsed `Run over SSH` tab, and live `event: hosts` row arrival <!-- R7 --> <!-- rework: update mobile overflow JSDoc intent comment in settings-remote.spec.ts and update app/desktop/tests/e2e/ssh-tailscale-handoff.spec.ts + app/desktop/tests/demo/ssh-tailscale-handoff.demo.ts for Link new host -> Run over SSH -->
- [x] T009 [P] Update CLI help-dump fixtures/tests in `app/backend/cmd/xk/help_dump_test.go`, embedded skill docs in `app/backend/cmd/xk/skill/`, CLI demo spec `app/backend/tests/demo/hosts-link.demo`, and web demo spec `app/frontend/tests/demo/settings-remote.demo.ts`, then run `just lint`, `just test-backend`, `just test-demo`, `just test-frontend`, `just test-e2e "settings-remote"`, and `just build` <!-- R9 --> <!-- rework: fix settings-remote.demo.ts --before early return and unguarded xk tailscale on assertion -->

## Execution Order

- T001 and T002 run first (parallelizable) and unblock T003.
- T003 unblocks T004 (shared `POST /api/hosts/link` contract) and T006 (`event: hosts` contract).
- T005 is independent of T003–T004 and can run in parallel.
- T006 unblocks T007; T007 unblocks T008 and the web demo portion of T009.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `tailnet.Backend` exposes `Dial`, `tsnetBackend.Dial` delegates to `tsnet.Server.Dial`, and `tailnet.Manager` exposes `CanDial()` and lock-free `DialContext()` returning an error when not `StateReady`
- [x] A-002 R2: `api.Server.hostsClient()` routes `*.ts.net` dials through `s.tailnet.DialContext` when ready, falls back to standard `net.Dialer` otherwise, refuses redirects, and preserves the `s.hostsHTTPClient` test seam across `handleHostsAdd`, `handleHostsCheck`, `handleHostsUpdateURL`, and `handleHostsLink`
- [x] A-003 R3: `POST /api/hosts/link` registers the local canonical URL on `<peerUrl>/api/hosts/add`, registers `<peerUrl>` locally unless `oneWay: true`, emits `event: hosts` when local `hosts.yaml` changes, and returns the documented JSON response
- [x] A-004 R4: `sseHub` broadcasts `event: hosts` with monotonic `{"gen": N}` on `hosts.yaml` mutations from `/api/hosts/{add,remove,update-url,link}` and omits broadcasts on no-op idempotent adds
- [x] A-005 R5: `xk hosts link <peer-url>` validates args (exit 2), auto-starts the local daemon if stopped, auto-enables Built-in Tailscale and waits for `StateReady` if canonical URL is absent, calls local `POST /api/hosts/link`, and honors `-q` and `--json`
- [x] A-006 R6: `hosts.Bootstrap` sends a best-effort `POST <remoteCanonical>/api/hosts/add` with `opts.SelfCanonicalURL` when non-empty, recording any peer-back error as a non-fatal warning
- [x] A-007 R7: `SessionContext` exposes `useHostsGen()` updated by `event: hosts`, and `SettingsRemotePanel` automatically refreshes browser hosts, remote Desktop Shell peers, or local Desktop Shell `refreshShellServers()` on increment
- [x] A-008 R8: `Settings → Remote → Other hosts` consolidates onboarding into `+ Add host` (with `xk tailscale on` / `xk whoami` hint) and `Link new host` (`Run on remote machine` strictly gated on `linkTargetCanonicalUrl` + `New machine`/`Already installed` toggle, and collapsed `Run over SSH` tab defaulting active when gated and SSH is available)
- [x] A-009 R9: CLI help dumps, skill docs, `app/backend/tests/demo/hosts-link.demo`, and `app/frontend/tests/demo/settings-remote.demo.ts` are updated and verified

### Behavioral Correctness

- [x] A-010 R8: The separate top-level `Add via SSH` button is removed from `SettingsRemoteOtherHosts` and replaced by the `Run over SSH` tab inside `Link new host`
- [x] A-011 R5: No `xk tsnet` CLI alias exists; `xk tailscale` remains the sole Tailscale command tree

### Scenario Coverage

- [x] A-012 R1: Unit tests in `internal/tailnet/manager_test.go` verify `CanDial` and `DialContext` across `StateReady`, `StateOff`, `StateWaitingCert`, and closed manager states
- [x] A-013 R3: Unit tests in `api/hosts_test.go` cover `POST /api/hosts/link` bidirectional success, `--one-way` (`oneWay: true`), idempotent re-link, missing local `canonicalUrl` (409), self-link refusal (409), peer conflict (409), and unreachable peer (502)
- [x] A-014 R5: Unit tests in `cmd/xk/hosts_test.go` cover `xk hosts link` text, `-q`, `--json`, usage exit 2, daemon auto-start, and Tailscale auto-enable polling
- [x] A-015 R7: Frontend unit tests and Playwright e2e tests in `settings-remote.spec.ts` exercise live `event: hosts` host arrival, strict gating, 1-click `Enable Built-in Tailscale`, command variants, and `Run over SSH` tab

### Edge Cases & Error Handling

- [x] A-016 R3: Non-fatal local `hosts.yaml` registration failure after peer registration succeeds returns `200 OK` with a populated `warning` rather than failing or hiding the completed peer registration
- [x] A-017 R8: In Desktop Shell viewing a remote host whose local machine has no `canonicalUrl`, `Link new host` derives `linkTargetCanonicalUrl` from the local host entry in `shellServers`, keeps `Run on remote machine` strictly gated without an Enable button targeting the remote host, and defaults to `Run over SSH` when available

### Code Quality

- [x] A-018 Pattern consistency: New Go and TypeScript code follows surrounding conventions (named seams, `controlClass`, `CopyValueButton`, `ScopeRow`, `SettingsTopic`, JSDoc test intent comments in Playwright specs)
- [x] A-019 No unnecessary duplication: `xk hosts link` reuses `tailscale.go`'s status polling helper and `LinkHostPanel` reuses `AddSshHostForm`
- [x] A-020 Process execution & lint: All Go subprocess calls use `exec.CommandContext` with explicit argv slices and timeouts; `just lint`, `just test-backend`, `just test-demo`, `just test-frontend`, `just test-e2e "settings-remote"`, and `just build` pass cleanly
- [x] A-021 No unintended Desktop Shell edits: `app/desktop/src/` remains untouched

### Security

- [x] A-022 R3: `POST /api/hosts/link` rejects non-loopback `RemoteAddr` and non-empty `X-Forwarded-For` with `403 Forbidden` before performing any outbound request, refuses HTTP redirects, and caps request/response bodies

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality without making existing code redundant

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Expose `POST /api/hosts/link` strictly on loopback and route `*.ts.net` dials through `tailnet.Manager.DialContext` | Required by intake § 1–2 and Constitution I (prevent remote SSRF pivoting while enabling embedded-`tsnet` outbound linking) | S:95 R:90 A:95 D:95 |
| 2 | Confident | Carry `{"gen": N}` as the `event: hosts` payload rather than the full host list | Minimizes wire coupling, avoids duplicating `/api/hosts` serialization, and cleanly triggers Desktop Shell's existing `listShellHosts()` → `reconcileHostsYaml()` path | S:85 R:95 A:90 D:90 |
| 3 | Confident | Reuse `tailscale.go`'s deduplicated `waitForTailscaleReady` polling loop inside `xk hosts link` with a shared `--timeout` flag (default 5 m) | Avoids duplicating the `//exhaustive:enforce` 8-state `tailnet.State` switch across two CLI files | S:85 R:95 A:95 D:90 |
| 4 | Confident | Reuse `handleHostsAdd`'s upsert logic via an internal helper in `api/hosts.go` for `handleHostsLink`'s local peer registration | Guarantees identical normalization, self-dedupe, idempotency, and collision handling between `POST /api/hosts/add` and `POST /api/hosts/link` | S:90 R:95 A:95 D:95 |

4 assumptions (1 certain, 3 confident, 0 tentative).
