# Plan: Automatic Short Host Label Default

**Change**: 261217-8dh7-short-host-label-default
**Intake**: `intake.md`

## Requirements

### Host Labeling: Short Host Label Helper

#### R1: Pure `shortHostLabel` normalization rule
The frontend (`app/frontend/src/lib/host-label.ts`), Desktop Shell (`app/desktop/src/hosts-yaml.ts` and import-free `app/desktop/src/welcome/welcome.ts`), and Go backend (`app/backend/cmd/xk/target_resolve.go`, `app/backend/internal/hosts/validate.go`) SHALL derive default short host labels from a hostname by trimming whitespace and taking the substring before the first `.`, while leaving IPv4 literals (e.g., `10.0.0.1`) and leading-dot strings (e.g., `.local`) intact and returning `""` for empty/whitespace-only inputs.

- **GIVEN** a dotted FQDN `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` or `"MacBook-Pro.local"`
- **WHEN** `shortHostLabel` runs
- **THEN** it returns `"dev-ws-sahil-04"` and `"MacBook-Pro"` respectively
- **AND** given `"10.0.0.1"`, `".local"`, `"loom2"`, or `"   "`, it returns `"10.0.0.1"`, `".local"`, `"loom2"`, and `""` respectively.

#### R2: Explicit `instanceName` and user-typed names are preserved verbatim
Every host-naming and display surface SHALL prefer an explicit `instanceName` (or user-typed `Name`) verbatim without stripping at dots, and SHALL apply `shortHostLabel` only when falling back to `hostname`.

- **GIVEN** a host with `instanceName: "My Box 2.0"` and `hostname: "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"`
- **WHEN** the host is probed, registered, displayed in UI surfaces, or queried via `xk whoami`
- **THEN** `"My Box 2.0"` is preserved verbatim
- **AND** when `instanceName` is empty/unset, `"dev-ws-sahil-04"` is used instead.

### Frontend UI: Add Host & Self Display Surfaces

#### R3: Add Host live probe placeholder and preview bar show short label
`AddHostForm` (`app/frontend/src/components/settings-remote-other-hosts.tsx`) SHALL compute `probedName` as `probe.health.instanceName || shortHostLabel(probe.health.hostname)` for both the `Name (optional)` input placeholder and the `data-testid="add-host-probe-preview"` bar.

- **GIVEN** Settings → Hosts `+ Add host` probes a remote host whose `/api/health` returns `{ status: "ok", hostname: "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal", os: "linux", version: "4.0.2" }` with no `instanceName`
- **WHEN** the probe resolves
- **THEN** the `Name (optional)` placeholder displays `dev-ws-sahil-04`
- **AND** the probe preview bar displays `dev-ws-sahil-04` alongside `linux · 4.0.2`.

#### R4: Self display surfaces default to `shortHostLabel(hostname)` while keeping raw `hostname` for non-display uses
`InstanceNameContext` (`app/frontend/src/contexts/instance-name-context.tsx`) SHALL keep `hostname` as the raw `/api/health` value and expose `displayName: instanceName ?? shortHostLabel(hostname)`. All self-display fallbacks — `useTabLinkContext` (`shortHostName`), `HostPanel`, `HostOverviewPage`, `StatusBar`, `SettingsRemotePanel` (`selfHostname` placeholder and clear-name label), `useHostEditRemove` (`selfPlaceholder` and clear-name label), and `TitlebarStrip` (`window.location.hostname` fallback) — SHALL apply `shortHostLabel` when `instanceName` is unset, while `SettingsRemoteThisHost`'s `rawHostname` hint, `useHostNameplate`'s `user@hostname`, SSH deeplinks, and accent-color hashing SHALL continue using the raw hostname.

- **GIVEN** a HexoKit instance with `instance_name` unset and `/api/health` + metrics reporting `hostname: "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"`
- **WHEN** the SPA renders
- **THEN** `useInstanceName().displayName`, browser title, top-bar nameplate, sidebar `HOST` panel, Host Overview, status bar, `useTabLinkContext().shortHostName`, and self-edit Name placeholder all display `dev-ws-sahil-04`
- **AND** `useInstanceName().hostname` remains `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` for SSH deeplinks, accent hashing, and `This host`'s `rawHostname` subtitle.

### Desktop Shell: Host Registration & Refresh

#### R5: Desktop Shell host-registration and refresh paths default blank names to `instanceName || shortHostLabel(hostname)`
`app/desktop/src/main.ts` (`hosts:add`, `servers:add-direct`, `hosts:check` name refresh, `startAndConnectLocal`, `restartAndConnectLocal`) and `app/desktop/src/welcome/welcome.ts` (`welcome:add-host`) SHALL derive default host names via `ping.instanceName || shortHostLabel(ping.hostname)` (falling back to `shortHostLabel(status.hostname)` or `normalized.origin` as applicable), while `sanitizeYamlHostName` in `app/desktop/src/hosts-yaml.ts` SHALL remain unchanged for explicit dotted names.

- **GIVEN** a remote host with `hostname: "dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` and no `instanceName`
- **WHEN** added via Desktop Shell `hosts:add`, `servers:add-direct`, `welcome:add-host`, or refreshed via `hosts:check` from a URL-named entry, or auto-registered locally via `startAndConnectLocal` / `restartAndConnectLocal`
- **THEN** the stored name in both `hosts.json` and `hosts.yaml` is `"dev-ws-sahil-04"` (not the full FQDN or hyphenated FQDN)
- **AND** `sanitizeYamlHostName("My.Box/1!", "https://1.2.3.4", new Set())` continues to return `"my-box-1"`.

### Go CLI: `xk whoami` Default Name

#### R6: `xk whoami` defaults `Name` to `shortHostLabel(Hostname)` while keeping `Hostname` raw
`gatherWhoami` (`app/backend/cmd/xk/whoami.go`) SHALL keep `info.Hostname` as the raw OS/health hostname and default `info.Name` to `shortHostLabel(info.Hostname)` whenever `instanceName` is empty (both daemon-down and health-OK branches).

- **GIVEN** a machine with OS/health hostname `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` and `instance_name` unset
- **WHEN** `xk whoami` or `xk whoami --json` runs
- **THEN** `Name` is `"dev-ws-sahil-04"` and JSON `hostname` remains `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"`.

### Design Decisions

#### Preserve raw `/api/health` `hostname` and strip at display/registration call sites
**Decision**: Keep `/api/health`'s `hostname` field as the raw `os.Hostname()` and apply `shortHostLabel` at the default-label derivation sites (`InstanceNameContext`, `AddHostForm`, Desktop Shell registration, `xk whoami`).
**Why**: SSH deeplinks (`open-in-app.ts`), accent-color hash stability (`instance-accent.ts`), `HostDetails`'s `user@hostname` line (`use-host-nameplate.ts`), and `This host`'s `rawHostname` subtitle deliberately require the real machine hostname; shortening on `/api/health` would break SSH targets and shift existing instance colors.
**Rejected**: Stripping dots inside `api/health.go` (breaks SSH deeplinks and accent hashes) or stripping dots inside `sanitizeYamlHostName` (breaks explicit dotted names like `"My.Box/1!"`).
*Introduced by*: 261217-8dh7-short-host-label-default

## Tasks

### Phase 1: Core Implementation

- [x] T001 Create `app/frontend/src/lib/host-label.ts` (`shortHostLabel`) with colocated unit tests (`host-label.test.ts`), and update `app/frontend/src/contexts/instance-name-context.tsx` and `app/frontend/src/components/settings-remote-other-hosts.tsx` (`AddHostForm`) plus their unit tests <!-- R1 --> <!-- R2 --> <!-- R3 --> <!-- R4 -->
- [x] T002 [P] Update remaining frontend self-display fallback sites (`app/frontend/src/hooks/use-tab-link-context.ts`, `app/frontend/src/components/sidebar/host-panel.tsx`, `app/frontend/src/components/host-overview-page.tsx`, `app/frontend/src/components/status-bar.tsx`, `app/frontend/src/components/settings-remote-panel.tsx`, `app/frontend/src/components/desktop-shell/use-host-edit-remove.tsx`, `app/frontend/src/components/desktop-shell/titlebar-strip.tsx`) and add/update unit tests <!-- R2 --> <!-- R4 -->
- [x] T003 [P] Export `shortHostLabel` in `app/desktop/src/hosts-yaml.ts` (with tests in `app/desktop/src/hosts-yaml.test.ts`), update `app/desktop/src/main.ts` (`hosts:add`, `servers:add-direct`, `hosts:check`, `startAndConnectLocal`, `restartAndConnectLocal`) and `app/desktop/src/welcome/welcome.ts` (inline import-free helper) to derive default names via `shortHostLabel` <!-- R1 --> <!-- R2 --> <!-- R5 -->
- [x] T004 [P] Harden `shortHostLabel` in `app/backend/cmd/xk/target_resolve.go` and `DeriveName` in `app/backend/internal/hosts/validate.go` (IPv4 + leading-dot guards), update `gatherWhoami` in `app/backend/cmd/xk/whoami.go` to default `Name` to `shortHostLabel(info.Hostname)`, and add Go unit tests in `target_resolve_test.go`, `whoami_test.go`, and `validate_test.go` <!-- R1 --> <!-- R2 --> <!-- R6 -->

### Phase 2: Verification & PR Evidence

- [x] T005 Run all quality gates (`just lint`, `just test-backend`, `just test-frontend`, desktop tests in `app/desktop`, frontend `tsc --noEmit`) and create/run Playwright web demo spec (`app/frontend/tests/demo/short-host-label.demo.ts`) and CLI demo (`app/backend/tests/demo/short-host-label.demo`) to verify user-visible behavior <!-- R3 --> <!-- R4 --> <!-- R5 --> <!-- R6 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `shortHostLabel` is implemented consistently in frontend (`app/frontend/src/lib/host-label.ts`), Desktop Shell (`app/desktop/src/hosts-yaml.ts` and `app/desktop/src/welcome/welcome.ts`), and Go CLI (`app/backend/cmd/xk/target_resolve.go`, `app/backend/internal/hosts/validate.go`), stripping from the first `.` while preserving IPv4 literals and leading-dot strings.
- [x] A-002 R2: Explicit `instanceName` values (including ones containing dots) and user-typed Names are preserved verbatim across all frontend, Desktop Shell, and CLI surfaces.
- [x] A-003 R3: `AddHostForm` displays `instanceName || shortHostLabel(hostname)` in both the `Name (optional)` placeholder and the `add-host-probe-preview` bar.
- [x] A-004 R4: `InstanceNameContext.displayName` and all frontend self-display fallbacks (`use-tab-link-context`, `host-panel`, `host-overview-page`, `status-bar`, `settings-remote-panel`, `use-host-edit-remove`, `titlebar-strip`) render `shortHostLabel(hostname)` when `instanceName` is unset, while `hostname` / `rawHostname` / SSH deeplinks / accent hashing retain the raw hostname.
- [x] A-005 R5: Desktop Shell `hosts:add`, `servers:add-direct`, `hosts:check`, `startAndConnectLocal`, `restartAndConnectLocal`, and `welcome:add-host` default blank names to `instanceName || shortHostLabel(hostname)` without changing `sanitizeYamlHostName` behavior for explicit dotted names.
- [x] A-006 R6: `xk whoami` (text and `--json`) defaults `Name` to `shortHostLabel(Hostname)` when `instance_name` is unset while keeping `Hostname` raw.

### Scenario Coverage

- [x] A-007 R1: Unit tests in frontend (`host-label.test.ts`), Desktop Shell (`hosts-yaml.test.ts`), and Go (`target_resolve_test.go`, `validate_test.go`) exercise dotted FQDNs, `.local`, plain hostnames, IPv4 literals, leading-dot strings, and whitespace.
- [x] A-008 R3: Frontend unit tests and Playwright demo verify Settings → Hosts `+ Add host` probing a dotted FQDN host shows the short label in both the placeholder and preview card.
- [x] A-009 R4: Frontend unit tests verify `InstanceNameContext`, `host-panel`, `status-bar`, `use-tab-link-context`, and `settings-remote-panel` render the short label by default while keeping raw `hostname` / `rawHostname`.
- [x] A-010 R6: Go unit tests in `whoami_test.go` verify dotted FQDN defaults `Name` to the short label while preserving raw `Hostname` (both daemon-down and health-OK paths) and preserving explicit `instanceName`.

### Edge Cases & Error Handling

- [x] A-011 R1: IPv4 addresses (e.g. `10.0.0.1`) and leading-dot strings (`.local`) are not truncated to an empty string or first octet.
- [x] A-012 R5: `welcome.ts` remains strictly import-free (compiles cleanly with Desktop Shell build) and `hosts-yaml.test.ts` existing `sanitizeYamlHostName("My.Box/1!", ...)` test passes unchanged.

### Code Quality

- [x] A-013 Pattern consistency: TypeScript and Go changes follow existing module conventions, type narrowing, and test colocation, with no duplicated helpers inside the same package/bundle.
- [x] A-014 Verification gates: `just lint`, `just test-backend`, `just test-frontend`, `cd app/frontend && npx tsc --noEmit`, and `cd app/desktop && npm test` (or `pnpm test`) all pass cleanly. — *Verified `just lint`, `just test-frontend` (346 files / 7476 tests), `tsc --noEmit`, Desktop Shell `pnpm run compile && pnpm test` (415 tests), and all touched Go packages/tests (`./internal/hosts/...` and `TestWhoami|TestResolveCLITarget|TestIsSelf|TestHosts|TestTarget` in `./cmd/xk`, including `-race`); unrelated pre-existing Linux-only and darwin temp-path Go tests fail on macOS.*

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Frontend `shortHostLabel` lives in `app/frontend/src/lib/host-label.ts` as a single shared utility imported by all SPA consumers | Avoids duplicating the dot-stripping helper across 9 frontend files | S:90 R:95 A:95 D:95 |
| 2 | Certain | `app/desktop/src/welcome/welcome.ts` keeps an inline `shortHostLabel` copy because `welcome.ts` is deliberately import-free for standalone browser compilation | Documented constraint in `app/desktop/src/local-daemon.ts` line 6 | S:90 R:95 A:95 D:95 |

2 assumptions (2 certain, 0 confident, 0 tentative, 0 unresolved).

## Deletion Candidates

- `app/backend/cmd/xk/target_resolve.go:137-139` (`shortHostLabel`) — 3-line pass-through wrapper around `hosts.ShortHostLabel`; callers in `target_resolve.go` and `whoami.go` can call `hosts.ShortHostLabel` directly.

## Deferred Findings

- scope — `app/frontend/src/components/settings-dialog.tsx:494` — `SettingsScopeProvider` passes `hostName={displayName || window.location.hostname || "this host"}`, which can briefly show a raw dotted `window.location.hostname` in `SettingsScopeStrip` / `NotificationRow` before `InstanceNameContext` resolves `displayName`; applying `shortHostLabel(window.location.hostname)` would prevent that initial-render fallback.
