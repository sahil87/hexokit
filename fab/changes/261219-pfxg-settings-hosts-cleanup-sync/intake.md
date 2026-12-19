# Intake: Settings → Hosts Cleanup, Safe Tailnet Rename, Remote Sync & Doctor Hooks Warning

**Change**: 261219-pfxg-settings-hosts-cleanup-sync
**Created**: 2026-12-19

## Origin

> User audited two live AWS hosts (`aws-01`, `aws-02`) from the HexoKit Desktop Shell on their laptop:
> 1. `aws-02` had no agent hooks installed even though `xk agent setup` had run earlier (before any agent CLIs were installed), and `xk doctor` reported `[ OK ]` with zero warnings.
> 2. `aws-02`'s name stayed stuck as its original EC2 hostname `ip-10-xx-xx-xx` on the laptop even after `hostnamectl set-hostname aws-02`, because remote host state does not cleanly sync back to the Desktop Shell.
> 3. On `Settings > Hosts`: `MCP endpoint` is duplicated twice; the `Hostname` (`tailscale.hostname`) field is finicky, collides with system `tailscaled` when users try to rename the host there (showing "Tailscale assigned `<name>-1` because `<name>` was already taken"), commits silently on blur while dropping TLS, and doesn't migrate the laptop's stored URL.
>
> Conversational exploration produced the interactive design study `docs/wiki/settings-hosts-polish-studies.html`. User reviewed the study and replied: "All good - proceed".

## Why

1. **Duplicate and noisy Settings → Hosts layout**: When Built-in Tailscale is ready, `SettingsRemoteThisHost` renders both a standalone `Canonical URL` row and an `MCP endpoint` row, and `SettingsRemotePanel` renders a second `MCP endpoint` row immediately below under `Connections`. On remote hosts, both `MCP endpoint` rows show the exact same label and URL, and the host's `*.ts.net` address appears four times on one screen. In Desktop Shell viewing a remote host, `Peers on <host>` also renders expanded right beneath `Hosts in this app`, stacking two host lists together.
2. **Dangerous, misleading `Hostname` field**: The host's display name (`instance_name`) is hidden behind `Edit` on the `THIS HOST` card, while row #2 under `This host` is labeled simply `Hostname` (`tailscale.hostname`). Users trying to rename the host type `aws-02` there — colliding with the VM's own system `tailscaled` node (`aws-02.ts.net`), triggering a `-1` suffix. Worse:
   - `app/backend/internal/tailnet/manager.go` (`Rename` at line 552, `ApplyConfig` at line 395) synchronously sets `cur.HostnameSuffixed = cur.AssignedHostname != desired` *before* Tailscale processes `SetHostname`, flashing a false "already taken" warning on every rename.
   - `TailscaleHostnameRow` uses `useTextSettingDraft` (`onBlur` auto-commit) with no confirmation, even though changing `tailscale.hostname` tears down the active TLS listener, re-provisions a Let's Encrypt certificate, and drops the viewer's connection.
   - In Desktop Shell, tearing down the old listener kills `/ws/state` before `event: tailscale` can deliver the new `canonicalUrl` to `ShellCanonicalUrlReporter`, stranding the laptop on the dead old URL.
3. **Broken remote → laptop display-name sync**: `app/desktop/src/main.ts:3658` (`hosts:check`) only refreshes a cached host name from `ping.hostname` when `host.name === host.url`, so once an EC2 VM is registered as `ip-10-xx-xx-xx` and later renamed via `hostnamectl set-hostname aws-02`, Desktop Shell never updates the cached name (unlike Go's `hosts.CheckAndAutoSwitch` in `app/backend/internal/hosts/probe.go`, which derives `instanceName || ShortHostLabel(hostname)`). Additionally, unlike `accentColor` and `canonicalUrl`, there is no live SPA → Desktop Shell IPC reporter for host display name.
4. **Silent agent-hooks drift in `xk doctor`**: When `xk agent setup` runs on a fresh host before agent CLIs are installed (or when a new CLI is installed later), `gig events status` returns `[]` (no rows), and `xk doctor` prints `[ OK ] agent hooks — not installed (optional — install with 'xk agent setup')` with zero warnings even when supported CLIs are installed on `PATH`.

## What Changes

Design authority: `docs/wiki/settings-hosts-polish-studies.html` (Option A for display-name placement, `Tailnet node name` inside `▸ Advanced Tailscale`, and cached-name refresh with `nameOverride` guard).

### 1. Declutter `Settings > Hosts` & Deduplicate MCP (`app/frontend/src/components/`)

- **`SettingsRemoteThisHost` (`settings-remote-this-host.tsx`)**:
  - Remove the standalone `Canonical URL` `PreferenceRow` (`remote-canonical-url`) and the duplicate `MCP endpoint` `PreferenceRow` (`remote-mcp-endpoint`).
  - Fold the verified HTTPS URL (`status.canonicalUrl`) + `CopyValueButton` (`label="Copy canonical URL"`) directly into `TailscaleProgressStrip` when `status.canonicalUrl !== ""` (preserving `data-testid="remote-canonical-url"` on the `<code>` element inside the strip so tests/selectors stay clear).
  - When `status.hostnameSuffixed && status.assignedHostname`, show a concise suffix notice inside `TailscaleProgressStrip` pointing to `Advanced Tailscale → Tailnet node name`.
  - **Hide Tailscale-only rows when off**: when `!enabled && status.state === "off"`, hide `Access control` and `Advanced Tailscale`, showing only the `Built-in Tailscale` toggle, optional coexistence banner (`hostTailscaleServeUrl`), and a concise off-state hint card.
  - **Option A display-name entry point**: add a compact `Rename` button in the `This host (<name>)` section header (or pass an `onRequestRenameSelf` callback from `SettingsRemotePanel`) that opens the `THIS HOST` card's `Edit` dialog so there is a single edit surface for `instance_name` with zero duplicate inputs.
  - **Collapse `RemotePeersSubsection` by default**: render `▸ Peer hosts on <hostName> (<count>)` as a `ScopeRow` disclosure button (collapsed by default), expanding on click to show the existing `+ Share from this computer` picker and peers list.
- **`SettingsRemotePanel` (`settings-remote-panel.tsx`)**:
  - Keep a **single** `MCP endpoint` row under `SettingsTopic label="Connections"`.
  - `McpEndpointRow` takes `canonicalUrl?: string` (from `status.canonicalUrl`) and displays `canonicalUrl ? `${canonicalUrl}/mcp` : mcpEndpointUrl()`, with `scope="host"`, `data-testid="settings-mcp-endpoint"`, and `CopyValueButton`.
  - Keep `OpenAIMCPDisclosure` immediately below it in `Connections`.

### 2. Safe Tailnet Node Rename — Backend, Frontend & Desktop Shell

- **Backend (`app/backend/internal/tailnet/manager.go`)**:
  - In `Manager.Rename` (around line 552) and `Manager.ApplyConfig` (around line 395): do **not** synchronously set `cur.HostnameSuffixed = cur.AssignedHostname != desired` while a hostname change is in flight. Instead, when `desired` changes (`hostnameChanged` in `ApplyConfig`, or `desired != cur.DesiredHostname` in `Rename`), set `cur.HostnameSuffixed = false`. Only `extractRunningIdentity` (after Tailscale's control plane reports the updated node snapshot) sets `HostnameSuffixed = true` when `assigned != "" && desired != "" && assigned != desired`.
  - Update/add unit tests in `app/backend/internal/tailnet/manager_test.go` covering: immediate status returned by `Rename()` has `HostnameSuffixed == false` before control-plane evaluation; subsequent evaluation with a suffixed assigned hostname sets `HostnameSuffixed == true`.
- **Frontend (`app/frontend/src/components/settings-remote-this-host.tsx`)**:
  - Move `TailscaleHostnameRow` inside `TailscaleAdvancedDisclosure` (labeled `▸ Advanced Tailscale` with a compact summary hint showing the current node name when collapsed, e.g., `(node: hk-aws-02)`).
  - Relabel the row from `Hostname` to **`Tailnet node name`** with sublabel `Changes the *.ts.net URL (not the display name)` and `meta="tailscale.hostname"`.
  - Replace silent `onBlur` (`useTextSettingDraft`) with a read-only display of the active node name (`status.assignedHostname || status.desiredHostname || fallbackPlaceholder`) + a **`Change…`** button.
  - Clicking `Change…` opens an inline confirmation panel with:
    - Text input (`id="settings-tailscale-hostname"`) prefilled with the current value (`value` from registry or `status.desiredHostname`).
    - Live prefix warning when the trimmed draft is non-empty and does **not** start with `hk-` (case-insensitive): explains that if system `tailscaled` already uses that name on the tailnet, Tailscale will suffix it to `<draft>-1`.
    - Brief impact notice: changing the node name changes this host's HTTPS URL and briefly reconnects active sessions (and in Desktop Shell, notes that the app will auto-migrate to the new URL).
    - Explicit **`Rename & reconnect`** (disabled while unchanged or in-flight) and **`Cancel`** buttons. Never commits on blur.
    - When `Rename & reconnect` is clicked in Desktop Shell and `status.tailnet` is non-empty, call `expectShellTailscaleRename(expectedOrigin)` (`https://${effectiveDesired}.${status.tailnet}`) **before** calling `postTailscaleRename(...)`.
  - Note: keep `status.hostnameSuffixed` warning visible inside `Tailnet node name` when a real collision occurs.
- **Desktop Shell (`app/desktop/src/preload.ts`, `app/desktop/src/main.ts`, `app/frontend/src/lib/shell.ts`)**:
  - Expose additive bridge method `runkitShell.tailscale.expectRename(expectedOrigin: string)` → IPC `tailscale:expect-rename`.
  - Add wrapper `expectShellTailscaleRename(expectedOrigin: string): Promise<boolean>` in `app/frontend/src/lib/shell.ts` (no-op returning `false` in browser or older shells).
  - In `app/desktop/src/main.ts`:
    - Validate sender via `isHostsSender(event)` and validate `expectedOrigin` is a strict `https://*.ts.net` origin (`isTsnetOrigin` + `https:`).
    - Resolve the sender's `hostId` via `findViewByWebContentsId`. Start a bounded background handoff poller (at most one active watcher per `hostId` — a new call replaces any prior watcher; cleaned up on host removal or app quit) that probes `pingServer(expectedOrigin, HEALTH_TIMEOUT_MS)` every 1500 ms for up to 30 s.
    - Once `ping.ok` succeeds: call `migrateHostUrl(userDataDir(), hostId, expectedOrigin, resolveHostsYamlPath(), ping.canonicalUrl ?? expectedOrigin)`, refresh `rebuildMenu()` + `notifyServersChanged()` + `notifyHostsChanged()`, clear old proxy state (`hostProxyStates.delete` / `closeHostProxyListener`), and reload/re-attach any live view for `hostId` onto the migrated origin so the window seamlessly reconnects to the new URL.

### 3. Remote → Laptop Display Name Sync (`app/desktop/`, `app/frontend/`)

- **Desktop Shell Store (`app/desktop/src/hosts.ts`)**:
  - Add additive optional field `nameOverride?: boolean` to `HostEntry` (schema remains `version: 1`).
  - Set `nameOverride: true` in `addHost` options (`AddHostOptions.nameOverride`) ONLY when the user explicitly typed a manual custom name during `hosts:add` or `welcome:add-host` that differs from the probed `instanceName || shortHostLabel(hostname)` (or when adding an unreachable host offline with a manual name).
  - When `setHostName` is called via `handleRenameSelf` (which simultaneously updates remote `instance_name`), do **not** lock `nameOverride: true` (or clear `nameOverride` since the host itself now owns that name).
  - Export a helper (or update `refreshCachedHostName` with an optional `{ forceInstanceName?: boolean }` option) so:
    - If `forceInstanceName` is true (host explicitly set `instance_name`), always refresh cached name (subject to collision check).
    - Otherwise (derived from OS `hostname`), refresh cached name whenever `!entry.nameOverride`.
- **Desktop Shell Main (`app/desktop/src/main.ts`, `app/desktop/src/preload.ts`)**:
  - Fix `hosts:check` (`app/desktop/src/main.ts:3658`): change
    ```ts
    const reportedName =
      ping.instanceName ?? (host.name === host.url ? shortHostLabel(ping.hostname) : undefined);
    ```
    to derive `ping.instanceName || shortHostLabel(ping.hostname)` (matching Go's `hosts.DeriveName`), passing `forceInstanceName: Boolean(ping.instanceName)` into `refreshCachedHostName` so auto-derived names like `ip-10-xx-xx-xx` update to `aws-02` automatically while manual `nameOverride` aliases remain preserved.
  - Add additive IPC channel `host-identity:set` (`runkitShell.hostIdentity.set({ displayName: string, hasInstanceName?: boolean })`), keeping `canonical-url:set` unchanged for backward compatibility.
  - Main validates `isHostsSender(event)` and `displayName` (trimmed non-empty string ≤ 128 chars), resolves sender `hostId`, calls `refreshCachedHostName(..., { forceInstanceName: hasInstanceName })`, and on `changed === true` calls `rebuildMenu()`, `notifyServersChanged()`, and `notifyHostsChanged()`.
- **Frontend (`app/frontend/src/lib/shell.ts`, `app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx`)**:
  - Add `setShellHostIdentity(payload: { displayName: string; hasInstanceName?: boolean }): Promise<boolean>` in `app/frontend/src/lib/shell.ts`.
  - Extend `ShellCanonicalUrlReporter` (`canonical-url-reporter.tsx`) to also observe `useOptionalInstanceName()` (`displayName`, `instanceName`, `hostname`) and call `setShellHostIdentity` whenever the resolved display name changes (deduped via ref, skipping empty strings).
  - Ensure `SettingsRemotePanel` refreshes its `shellServers` list on `hosts:changed` (already wired via `onShellHostsChanged`).

### 4. Companion `xk doctor` Agent Hooks Drift Warning (`app/backend/cmd/xk/doctor.go`)

- In `agentHooksCheck` (`app/backend/cmd/xk/doctor.go`):
  - Add an injectable seam `installedEventCLIsFn` (defaulting to reading `gigfacts.Read(ctx)` and collecting sorted CLI names where `cli.Installed && len(cli.Events.Moments) > 0` or `cli.Events.Path != ""` — exact check matching `gig`'s events-capable definition in `internal/gigfacts`).
  - When `gig` is present and valid, compute `uncovered` = installed events-capable CLIs that are **not** present in `installed` (and not already warned via `!row.Present`).
  - If `len(uncovered) > 0`:
    - Keep `check.OK = true` (agent hooks remain optional per contract — never fail `xk doctor` exit code), and set `check.Warn = true` (`[WARN]`) with a clear note naming the uncovered CLIs and the remedy:
      - When `len(installed) == 0`: `not installed; <N> installed CLI(s) without hooks (<cli list>) — run \`xk agent setup\``
      - When `len(installed) > 0`: `installed via gig: <installed>; <N> installed CLI(s) without hooks (<uncovered>) — run \`xk agent setup\``
  - When `installedEventCLIsFn` errors (or returns empty), degrade gracefully to the existing `[ OK ]` note so doctor never flakes or breaks when `gig` facts can't be read.
  - Add unit tests in `app/backend/cmd/xk/doctor_agent_hooks_test.go` covering: (a) 0 hooks installed + installed CLIs on PATH → `OK: true, Warn: true` naming the CLIs; (b) partial hooks installed + newly installed CLI uncovered → `OK: true, Warn: true`; (c) 0 hooks + 0 installed CLIs → `OK: true, Warn: false` (`not installed (optional...)`); (d) all installed CLIs covered → `OK: true, Warn: false`.

### 5. Out of Scope (Separate Repo)

- `shll update` unconditionally running `refreshPlacedAgentSkills` lives in `shllai/shll-cli` (`src/cmd/shll/update.go`) and is tracked separately outside this repository.

## Affected Memory

- `hexokit/tailscale`: (modify) Document the `Manager.Rename` / `ApplyConfig` `HostnameSuffixed` pending-clear invariant (only post-eval snapshots set `HostnameSuffixed = true`) and the safe `Tailnet node name` UI flow inside `Advanced Tailscale` with Desktop Shell `tailscale:expect-rename` URL handoff.
- `hexokit/desktop-shell`: (modify) Document `HostEntry.nameOverride`, the `hosts:check` `instanceName || shortHostLabel(hostname)` refresh rule, the `host-identity:set` live SPA → Shell reporter channel, and the `tailscale:expect-rename` bounded handoff poller.
- `hexokit/ui/dialogs-and-state`: (modify) Document the cleaned-up `Settings > Hosts` layout: single `MCP endpoint` under `Connections`, URL folded into `TailscaleProgressStrip`, off-state collapse, collapsed `Peer hosts` disclosure, Option A `Rename` header shortcut, and `Advanced Tailscale → Tailnet node name` explicit confirmation flow.
- `hexokit/daemon-lifecycle`: (modify) Document `xk doctor`'s `[WARN]` state on `agent hooks` when installed events-capable CLIs lack HexoKit hooks.
- `hexokit/agent-state`: (modify) Cross-reference the `xk doctor` uncovered-CLI warning rule in the Doctor subsection.

## Impact

- **Backend (Go)**:
  - `app/backend/internal/tailnet/manager.go`, `manager_test.go`
  - `app/backend/cmd/xk/doctor.go`, `doctor_agent_hooks_test.go`
- **Frontend (React / TS)**:
  - `app/frontend/src/components/settings-remote-panel.tsx`, `settings-remote-panel.test.tsx`
  - `app/frontend/src/components/settings-remote-this-host.tsx`
  - `app/frontend/src/components/settings-remote-other-hosts.tsx` (support controlled self-edit trigger from `This host` header `Rename` button)
  - `app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx`, `canonical-url-reporter.test.tsx`
  - `app/frontend/src/lib/shell.ts`, `shell.test.ts`
  - `app/frontend/tests/e2e/` (update any Settings → Hosts e2e selectors affected by removing duplicate MCP / moving Tailnet node name into Advanced)
- **Desktop Shell (Electron / TS)**:
  - `app/desktop/src/hosts.ts`, `hosts.test.ts`
  - `app/desktop/src/preload.ts`
  - `app/desktop/src/main.ts`
  - `app/desktop/tests/e2e/` & `app/desktop/tests/demo/` (shell PR evidence required by Constitution § PR Evidence since `app/desktop/src/` is touched, plus web demo + CLI demo for `xk doctor`)
- **Docs**:
  - `docs/wiki/settings-hosts-polish-studies.html` (already created as design study)
  - `docs/specs/index.md` (add Wiki entry for `settings-hosts-polish-studies.html`)

## Open Questions

None — all three design questions from `docs/wiki/settings-hosts-polish-studies.html` were reviewed and approved ("All good - proceed") with the study's recommended defaults.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use Option A for Display Name placement (single `Edit` on `THIS HOST` card + compact `Rename` button in `This host` header) | Discussed — presented as recommended default in `docs/wiki/settings-hosts-polish-studies.html` and approved by user ("All good - proceed") | S:90 R:90 A:90 D:90 |
| 2 | Certain | Move `tailscale.hostname` inside `▸ Advanced Tailscale` labeled `Tailnet node name` with explicit `Change…` → `Rename & reconnect` confirmation (no `onBlur` commit) and non-`hk-` prefix warning | Discussed — presented in design study and approved by user; prevents accidental system `tailscaled` collision and mid-session TLS drop | S:95 R:85 A:90 D:90 |
| 3 | Certain | Keep a single `MCP endpoint` row under `Connections` (preferring `${status.canonicalUrl}/mcp` when Tailscale is ready, else `mcpEndpointUrl()`) and fold `Canonical URL` + Copy into `TailscaleProgressStrip` | Discussed — eliminates exact duplicate `MCP endpoint` row and 4× URL repetition; approved in design study | S:95 R:95 A:95 D:95 |
| 4 | Certain | Collapse `Peers on <host>` behind a `▸ Peer hosts on <host> (N)` disclosure by default and hide Tailscale sub-rows when `Built-in Tailscale` is off | Discussed — eliminates stacked host lists on remote hosts and reduces off-state clutter; approved in design study | S:90 R:95 A:90 D:90 |
| 5 | Certain | Sync remote display names to Desktop Shell via `host-identity:set` IPC + `hosts:check` deriving `ping.instanceName || shortHostLabel(ping.hostname)`, preserving manual local aliases with optional `HostEntry.nameOverride` | Discussed — matches Go's `hosts.DeriveName` (`CheckAndAutoSwitch`) while fixing the `ip-10-xx-xx-xx` stale-name bug; approved in design study | S:90 R:85 A:90 D:85 |
| 6 | Certain | Add `tailscale:expect-rename` IPC handoff in Desktop Shell (bounded 30 s poll of `expectedOrigin/api/health`, then `migrateHostUrl` + view reload) paired with clearing premature `HostnameSuffixed` in `tailnet/manager.go` | Discussed — closes both the false-positive suffix warning bug (`manager.go:552`) and the stranded-view URL drop on Tailscale rename; approved in design study | S:90 R:80 A:90 D:85 |
| 7 | Certain | Make `xk doctor`'s `agent hooks` row emit `[WARN]` (`OK: true, Warn: true`) when installed events-capable CLIs from `gigfacts.Read` lack HexoKit hooks | Discussed — fixes the false `[ OK ]` seen on `aws-02` while preserving hooks-are-optional exit-0 contract; uses gig as single source of CLI facts per Constitution III | S:90 R:90 A:95 D:90 |
| 8 | Confident | Keep `shll update` changes out of this change because `shll-cli` is a separate repository | Separate git repo (`~/code/shllai/shll-cli`); HexoKit's side (`xk doctor` warning) ships here | S:80 R:95 A:95 D:90 |

8 assumptions (7 certain, 1 confident, 0 tentative, 0 unresolved).
