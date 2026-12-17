# Intake: Automatic Short Host Label Default

**Change**: 261217-8dh7-short-host-label-default
**Created**: 2026-12-17

## Origin

> Screenshot of Settings → Hosts `+ Add host` form showing Host URL `https://hk-dev-ws-sahil-04.bat-ordinal.ts.net`, Name (optional) placeholder `dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal`, and probe preview bar `dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal linux · 4.0.2`.
>
> User: "Pick up a short label automatically - the string before the first dot."
> Discussion: Presented two scope options — Option 1 (everywhere a host is named or displayed by default) vs Option 2 (add-host flows only). User chose Option 1: "Lets do option 1" → "yes proceed".

## Why

Cloud VMs and managed Linux/macOS boxes commonly report an FQDN from `os.Hostname()` (e.g., `dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal` or `MacBook-Pro.local`). While the Go backend's `hosts.DeriveName()` (`internal/hosts/validate.go`) and `tailnet.DefaultHostname()` (`internal/tailnet/validate.go`) already strip everything from the first `.` onward when deriving default labels, the frontend UI, Desktop Shell host-registration paths, and `xk whoami` do not:

1. **Settings → Hosts `+ Add host` preview lies**: `AddHostForm` renders the full FQDN in both the `Name (optional)` placeholder and the live probe preview bar, even though browser-mode `POST /api/hosts/add` saves the short label via `hosts.DeriveName()`.
2. **Desktop Shell persists the full FQDN**: `hosts:add`, `servers:add-direct`, `hosts:check` name refresh, local auto-connect (`connectLocalHost` / `startAndConnectLocal`), and the welcome page (`welcome.ts`) pass raw `ping.hostname` into `addHost()`. When synced to `hosts.yaml`, `sanitizeYamlHostName` turns every dot into a hyphen (`dev-ws-sahil-04-asia-south1-a-c-dev2-k8s-internal`), which `reconcileHostsYaml()` then writes back into `hosts.json`.
3. **Self display surfaces render the full FQDN when `instance_name` is unset**: `InstanceNameContext.displayName`, browser tab title, top-bar nameplate, sidebar `HOST` panel, Host Overview `HOST HEALTH`, desktop status bar, short tab links (`useTabLinkContext().shortHostName`), self-edit placeholders, and `xk whoami`'s `Name` field all fall back to raw `hostname`.

Meanwhile, `/api/health`'s `hostname` field itself MUST stay untouched (raw OS hostname) because SSH deeplinks (`open-in-app.ts`), accent-color hash fallbacks (`instance-accent.ts`), `HostDetails`'s `user@hostname` subtitle (`use-host-nameplate.ts`), and `This host`'s `rawHostname` hint (`settings-remote-this-host.tsx`) deliberately require the real machine hostname.

## What Changes

### 1. Shared `shortHostLabel` rule (all three layers: Frontend TS, Desktop Shell TS, Go CLI)

Define a pure helper `shortHostLabel(hostname: string): string` (matching Go's existing `shortHostLabel` in `app/backend/cmd/xk/target_resolve.go`, hardened for IPv4 literals and leading dots):

- Trim leading and trailing whitespace.
- If empty, return `""`.
- If the trimmed string is an IPv4 literal (`^\d+(?:\.\d+){3}$` in TS; `net.ParseIP(host) != nil` in Go), return it unchanged (never truncate `10.0.0.1` to `10`).
- Find the index of the first `.`. If `dot > 0`, return the substring before the first `.` (`host.slice(0, dot)` / `host[:dot]`).
- Otherwise (no dot, or leading dot `dot === 0`), return the trimmed string unchanged.
- **Explicit `instanceName` preservation**: NEVER pass an explicit user-configured `instanceName` or user-typed Name through `shortHostLabel` — only apply it when falling back to `hostname`.

Examples:
- `"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal"` → `"dev-ws-sahil-04"`
- `"MacBook-Pro.local"` → `"MacBook-Pro"`
- `"loom2"` → `"loom2"`
- `"10.0.0.1"` → `"10.0.0.1"`
- `".local"` → `".local"`
- `"  "` → `""`

### 2. Frontend Web & Shell SPA (`app/frontend/src/`)

- Add `shortHostLabel(hostname: string): string` in a small shared utility module (e.g., `app/frontend/src/lib/host-label.ts`, exported + unit tested).
- **`AddHostForm`** (`app/frontend/src/components/settings-remote-other-hosts.tsx`):
  - Compute `probedName` as:
    ```ts
    const probedName =
      probe.kind === "ok"
        ? probe.health.instanceName || shortHostLabel(probe.health.hostname)
        : "";
    ```
  - Feeds both the `Name (optional)` placeholder and the live probe preview bar (`data-testid="add-host-probe-preview"`).
- **`InstanceNameContext`** (`app/frontend/src/contexts/instance-name-context.tsx`):
  - Keep `hostname` as the raw `/api/health` hostname (unchanged contract for SSH deeplinks, accent hashing, `rawHostname`).
  - Derive `displayName: instanceName ?? shortHostLabel(hostname)`.
- **Self display fallbacks across UI components**:
  - `app/frontend/src/hooks/use-tab-link-context.ts`: `shortHostName = (instance?.instanceName || shortHostLabel(instance?.hostname ?? "")).trim()`.
  - `app/frontend/src/components/sidebar/host-panel.tsx`: `{instanceName ?? shortHostLabel(metrics.hostname)}`.
  - `app/frontend/src/components/host-overview-page.tsx`: `{instanceName ?? shortHostLabel(hostMetrics.hostname)}`.
  - `app/frontend/src/components/status-bar.tsx`: `const hostName = instanceName ?? (metrics?.hostname ? shortHostLabel(metrics.hostname) : null);`.
  - `app/frontend/src/components/settings-remote-panel.tsx`: derive `effectiveShortHostname = shortHostLabel(instanceNameCtx?.hostname || hostName)` for `selfHostname` (self-edit dialog placeholder) and `nextLabel` on clearing `instance_name`, while keeping `rawHostname={instanceNameCtx?.hostname}` on `SettingsRemoteThisHost` so the full FQDN still appears as a secondary subtitle when it differs from `hostName`.
  - `app/frontend/src/components/desktop-shell/use-host-edit-remove.tsx`: use `shortHostLabel(instanceNameCtx.hostname)` for `nextLabel` when clearing self's `instance_name` and for `selfPlaceholder`.
  - `app/frontend/src/components/desktop-shell/titlebar-strip.tsx`: `name: displayName || shortHostLabel(window.location.hostname)`.

### 3. Desktop Shell (`app/desktop/src/`)

- Export `shortHostLabel(hostname: string): string` from `app/desktop/src/hosts-yaml.ts` (keeping `sanitizeYamlHostName` unchanged for explicit names with dots like `"My.Box/1!"` → `"my-box-1"`, which already has dedicated unit test coverage).
- **`app/desktop/src/main.ts`**:
  - `hosts:add`: `const displayName = parsed.name || ping.instanceName || shortHostLabel(ping.hostname) || normalized.origin;`
  - `servers:add-direct`: `parsed.name.trim() || ping.instanceName || shortHostLabel(ping.hostname)`
  - `hosts:check` name refresh: `const reportedName = ping.instanceName ?? (host.name === host.url ? shortHostLabel(ping.hostname) : undefined);`
  - `connectLocalHost` / `startAndConnectLocal`: derive default local host name as `ping.instanceName || shortHostLabel(ping.hostname)` (and `shortHostLabel(status.hostname)` in the already-running branch; also check if `status` carries `instanceName` or derive cleanly from `shortHostLabel`).
- **`app/desktop/src/welcome/welcome.ts`**:
  - `welcome:add-host` blank Name fallback: `els.nameInput.value.trim() || pingInstanceName || shortHostLabel(ping.hostname)` (using an inline or shared `shortHostLabel` helper since `welcome.ts` compiles for the welcome renderer).

### 4. Go CLI (`app/backend/cmd/xk/`)

- Harden `shortHostLabel(host string) string` in `app/backend/cmd/xk/target_resolve.go`: return trimmed `host` unchanged when `net.ParseIP(host) != nil` or `dot <= 0`; otherwise return `host[:dot]`.
- **`app/backend/cmd/xk/whoami.go`**:
  - In `gatherWhoami`, keep `info.Hostname` as the raw OS/health hostname, and default `info.Name` to `shortHostLabel(info.Hostname)` whenever `instanceName` is empty (both offline fallback and health-OK branch).
- Also align `app/backend/internal/hosts/validate.go` `DeriveName` IPv4/leading-dot guard if needed (already uses `strings.IndexByte(h, '.')`, verify `net.ParseIP` / `dot > 0` consistency).

## Affected Memory

- `hexokit/ui/routes-and-shell`: (modify) Document that `InstanceNameContext.displayName`, `HOST` panel, Host Overview, status bar, and `useTabLinkContext().shortHostName` default to `shortHostLabel(hostname)` (string before first dot, IPv4-safe) while `hostname` stays raw.
- `hexokit/ui/dialogs-and-state`: (modify) Document that `AddHostForm`'s live `/api/health` preview and `Name (optional)` placeholder, plus self-edit placeholders, use `instanceName || shortHostLabel(hostname)`.
- `hexokit/desktop-shell`: (modify) Document that `hosts:add`, `servers:add-direct`, `hosts:check`, local auto-connect, and `welcome:add-host` default blank names to `instanceName || shortHostLabel(hostname)`.
- `hexokit/tailscale`: (modify) Document that `xk whoami`'s default `Name` (when `instance_name` is unset) uses `shortHostLabel(hostname)` while `Hostname` keeps the raw OS hostname.

## Impact

- **Frontend**: `app/frontend/src/lib/host-label.ts` (new + test), `settings-remote-other-hosts.tsx`, `instance-name-context.tsx`, `use-tab-link-context.ts`, `host-panel.tsx`, `host-overview-page.tsx`, `status-bar.tsx`, `settings-remote-panel.tsx`, `use-host-edit-remove.tsx`, `titlebar-strip.tsx`, plus colocated unit tests.
- **Desktop Shell**: `app/desktop/src/hosts-yaml.ts`, `app/desktop/src/main.ts`, `app/desktop/src/welcome/welcome.ts`, plus unit tests (`hosts-yaml.test.ts`, `hosts.test.ts`, etc.).
- **Backend CLI**: `app/backend/cmd/xk/target_resolve.go`, `app/backend/cmd/xk/whoami.go`, `app/backend/cmd/xk/whoami_test.go`, `app/backend/cmd/xk/target_resolve_test.go`.
- **No API schema changes**: `/api/health`, `/api/hosts`, `/api/settings` JSON schemas remain unchanged; `hostname` continues to return the raw OS hostname.
- **PR Evidence**: Web UI Playwright demo (`app/frontend/tests/demo/`) showing `+ Add host` probing a dotted FQDN host and displaying the short label; CLI demo (`app/backend/tests/demo/`) if `xk whoami` output changes; macOS-only / Linux-Xvfb note for Desktop Shell if running on macOS.

## Open Questions

None — all design and scope questions were resolved during discussion.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Option 1 scope: shorten default host labels across Add Host, Desktop Shell registration, self UI display surfaces, and `xk whoami` Name | Discussed — user explicitly chose Option 1 over Option 2 (Add Host only) | S:95 R:85 A:90 D:95 |
| 2 | Certain | Shortening rule is substring before the first `.`, preserving IPv4 literals and non-empty fallback on leading `.`, and never altering explicit `instanceName` | Discussed — user specified "the string before the first dot"; matches existing `hosts.DeriveName()` and `tailnet.DefaultHostname()` conventions | S:95 R:95 A:95 D:95 |
| 3 | Certain | `/api/health` `hostname` field remains raw OS hostname; SSH deeplinks, accent-color hashing, `HostDetails` `user@hostname`, and `This host` `rawHostname` subtitle stay raw | Codebase constraint — `instance-name-context.tsx` and `api/health.go` document that SSH deeplinks and accent hashes must key on real hostname | S:90 R:90 A:95 D:95 |
| 4 | Certain | Keep `sanitizeYamlHostName` unchanged for explicit dotted names (e.g. `"My.Box/1!"` → `"my-box-1"`); apply `shortHostLabel` at the `ping.hostname` fallback call sites before `addHost` | Existing `hosts-yaml.test.ts` explicitly asserts `"My.Box/1!"` → `"my-box-1"`; applying `shortHostLabel` only to raw `hostname` fallbacks preserves explicit names and fixes FQDN registration | S:85 R:90 A:95 D:90 |
| 5 | Confident | `xk whoami` defaults `info.Name` to `shortHostLabel(info.Hostname)` while preserving `info.Hostname` raw | Consistent with Option 1 ("everywhere a host is shown by default"); `whoami.go` already separates `Name` (display) from `Hostname` (OS) | S:80 R:90 A:85 D:85 |

5 assumptions (4 certain, 1 confident, 0 tentative, 0 unresolved).
