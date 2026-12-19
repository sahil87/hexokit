# Plan: Settings → Hosts Cleanup, Safe Tailnet Rename, Remote Sync & Doctor Hooks Warning

**Change**: 261219-pfxg-settings-hosts-cleanup-sync
**Intake**: `intake.md`

## Requirements

### UI: Settings → Hosts Layout & Deduplication

#### R1: Single MCP Endpoint & Compact Tailscale Status Card
`SettingsRemotePanel` (`app/frontend/src/components/settings-remote-panel.tsx`) SHALL render exactly ONE `MCP endpoint` row on `Settings → Hosts` — located under `Connections` with `scope="host"` and `data-testid="settings-mcp-endpoint"` — preferring `${status.canonicalUrl}/mcp` when `status.canonicalUrl` is non-empty and falling back to `mcpEndpointUrl()`. `SettingsRemoteThisHost` (`app/frontend/src/components/settings-remote-this-host.tsx`) SHALL NOT render a separate `MCP endpoint` row or a standalone `Canonical URL` row; instead, when `status.canonicalUrl` is non-empty, `TailscaleProgressStrip` SHALL render the verified HTTPS URL (`data-testid="remote-canonical-url"`) alongside a `CopyValueButton`. When `status.hostnameSuffixed && status.assignedHostname`, `TailscaleProgressStrip` SHALL also display a concise collision hint pointing to `Advanced Tailscale → Tailnet node name`.

- **GIVEN** a host with Built-in Tailscale in `ready` state at `https://hk-aws-02.bat-ordinal.ts.net`
- **WHEN** `Settings → Hosts` renders
- **THEN** exactly one `MCP endpoint` row exists (under `Connections`), showing `https://hk-aws-02.bat-ordinal.ts.net/mcp` with a Copy button
- **AND** `https://hk-aws-02.bat-ordinal.ts.net` with Copy renders inside `TailscaleProgressStrip` (`data-testid="remote-canonical-url"`), with no standalone `Canonical URL` or `remote-mcp-endpoint` row

#### R2: Off-State Collapse, Collapsed Peers Disclosure & Option A Rename Shortcut
In `SettingsRemoteThisHost`:
1. When `!enabled && status.state === "off"`, Tailscale-only configuration rows (`Access control` and `Advanced Tailscale`) SHALL be hidden; only the `Built-in Tailscale` toggle, any active coexistence banner (`status.hostTailscaleServeUrl`), and a concise off-state hint SHALL render.
2. When `showPeers` is true (Desktop Shell viewing a remote host), `RemotePeersSubsection` SHALL render inside a collapsed-by-default disclosure button (`▸ Peer hosts on <hostName> (<count>)`) that expands on click to reveal `+ Share from this computer` and the peers list.
3. Under Option A, the `This host (<hostName>)` section header SHALL provide a compact `Rename` button (wired through `SettingsRemotePanel` to open the `THIS HOST` card's `Edit` dialog in `SettingsRemoteOtherHosts`) so display-name editing has a single edit surface with no duplicate text inputs.

- **GIVEN** Built-in Tailscale is disabled (`enabled: false`, `state: "off"`)
- **WHEN** `Settings → Hosts` renders
- **THEN** `Access control` and `Advanced Tailscale` are not rendered
- **AND** when viewing a remote host in Desktop Shell, `Peer hosts on <hostName>` renders collapsed by default and expands on click
- **AND** clicking `Rename` in the `This host` header opens the `THIS HOST` card's `Edit` dialog

### Backend & UI: Safe Tailnet Node Rename

#### R3: No Premature `HostnameSuffixed` Before Control-Plane Evaluation
In `app/backend/internal/tailnet/manager.go`, `Manager.Rename` and `Manager.ApplyConfig` SHALL NOT synchronously set `cur.HostnameSuffixed = (cur.AssignedHostname != desired)` before Tailscale processes `SetHostname`. Whenever `desired` changes (`hostnameChanged` in `ApplyConfig`, or `desired != cur.DesiredHostname` in `Rename`), `cur.HostnameSuffixed` SHALL be cleared to `false`. Only post-`SetHostname` snapshot evaluation (`extractRunningIdentity`) SHALL set `HostnameSuffixed = true` when Tailscale actually assigns a hostname differing from `desired`.

- **GIVEN** an active Tailscale node with `AssignedHostname == "hk-aws-02"` and `DesiredHostname == "hk-aws-02"`
- **WHEN** `Manager.Rename(ctx, "hk-build-02")` is called
- **THEN** the immediate status transition before control-plane evaluation has `DesiredHostname == "hk-build-02"` and `HostnameSuffixed == false`
- **AND** if Tailscale later evaluates with `AssignedHostname == "hk-build-02-1"`, `HostnameSuffixed` becomes `true`

#### R4: Explicit Confirmation Flow for `Tailnet node name` Inside `Advanced Tailscale`
In `SettingsRemoteThisHost`, `tailscale.hostname` SHALL live inside `TailscaleAdvancedDisclosure` (labeled `▸ Advanced Tailscale` with a collapsed summary hint showing the active node name), relabeled **`Tailnet node name`** (`Changes the *.ts.net URL (not the display name)`). It SHALL render the current node name read-only with a **`Change…`** button — never committing silently on `onBlur`. Clicking `Change…` SHALL reveal an inline confirmation panel with:
- an input (`id="settings-tailscale-hostname"`) prefilled with the current node name,
- an inline prefix warning whenever the trimmed non-empty draft does not begin with `hk-` (case-insensitive) warning of system `tailscaled` `-1` suffixing,
- a reconnect warning (noting URL change, brief reconnect, and Desktop Shell auto-migration when in shell),
- explicit **`Rename & reconnect`** (disabled when unchanged or submitting) and **`Cancel`** buttons.

- **GIVEN** `Built-in Tailscale` is enabled and `Advanced Tailscale` is expanded
- **WHEN** the user opens `Tailnet node name → Change…`, types `aws-02`, and blurs the input without clicking `Rename & reconnect`
- **THEN** `POST /api/tailscale/rename` is NOT called
- **AND** the inline `hk-` prefix collision warning is displayed
- **WHEN** the user enters `hk-build-02` and clicks `Rename & reconnect`
- **THEN** in Desktop Shell `expectShellTailscaleRename("https://hk-build-02.<tailnet>")` is called before `postTailscaleRename("hk-build-02")`

#### R5: Desktop Shell URL Handoff on Tailnet Node Rename (`tailscale:expect-rename`)
Desktop Shell (`app/desktop/src/preload.ts`, `app/desktop/src/main.ts`) and `app/frontend/src/lib/shell.ts` SHALL expose an additive IPC bridge method `runkitShell.tailscale.expectRename(expectedOrigin: string)` (`tailscale:expect-rename`) wrapped by `expectShellTailscaleRename(expectedOrigin)`. Main SHALL validate `isHostsSender(event)` and strict `https://*.ts.net` origin (`isTsnetOrigin` + `https:`), resolve the sender's `hostId`, and start at most one bounded background handoff poller per `hostId` (polling `pingServer(expectedOrigin, HEALTH_TIMEOUT_MS)` every 1500 ms for up to 30 s, cancelling any prior watcher for that `hostId` and cleaning up on host removal or quit). Upon a successful health probe, main SHALL call `migrateHostUrl(userDataDir(), hostId, expectedOrigin, resolveHostsYamlPath(), ping.canonicalUrl ?? expectedOrigin)`, clear stale proxy state, rebuild menus and notify views (`notifyServersChanged` + `notifyHostsChanged`), and reload/re-attach live views for `hostId` onto the migrated origin.

- **GIVEN** a Desktop Shell view showing a remote `*.ts.net` host
- **WHEN** the SPA invokes `expectShellTailscaleRename("https://hk-build-02.bat-ordinal.ts.net")` before calling `postTailscaleRename`
- **THEN** once `https://hk-build-02.bat-ordinal.ts.net/api/health` responds `ok` within 30 s, Desktop Shell migrates `hosts.yaml` and `hosts.json` in place (preserving `id`, `name`, `accentColor`, order) and reloads the open view onto the new origin

### Desktop Shell & Frontend: Remote → Laptop Display Name Sync

#### R6: Auto-Refresh Cached Host Names with `nameOverride` Guard
In `app/desktop/src/hosts.ts` and `app/desktop/src/main.ts`:
1. `HostEntry` SHALL support an additive optional `nameOverride?: boolean` field at schema version 1 (tolerantly parsed like `canonicalUrl`/`accentColor`).
2. `addHost` SHALL set `nameOverride: true` only when the user explicitly supplied a manual name that differs from the probed `instanceName || shortHostLabel(hostname)` (or when adding an unreachable host offline with a manual name). Self-host rename (`setHostName` from `handleRenameSelf`) SHALL NOT lock `nameOverride: true` (and clears it when explicitly syncing host-owned identity).
3. `refreshCachedHostName` SHALL accept an optional `{ forceInstanceName?: boolean }` option: it updates the cached name in `hosts.yaml` and `hosts.json` (collision-safe) when `forceInstanceName` is true OR `!entry.nameOverride`.
4. `hosts:check` in `app/desktop/src/main.ts` SHALL derive `reportedName = ping.instanceName || shortHostLabel(ping.hostname)` (matching Go's `hosts.DeriveName`) and pass `{ forceInstanceName: Boolean(ping.instanceName) }` to `refreshCachedHostName`.

- **GIVEN** a remote host initially registered with auto-derived EC2 hostname `ip-10-12-4-88` (`nameOverride` unset) whose OS hostname is later changed to `aws-02` (`instanceName` unset)
- **WHEN** `hosts:check` probes `/api/health`
- **THEN** `hosts.yaml` and `hosts.json` update the host's cached name from `ip-10-12-4-88` to `aws-02`
- **AND** a host explicitly added with a custom local alias (`nameOverride: true`) keeps its custom alias when `ping.instanceName` is absent

#### R7: Live SPA → Desktop Shell Host Display Name Reporter (`host-identity:set`)
Desktop Shell (`app/desktop/src/preload.ts`, `app/desktop/src/main.ts`) and `app/frontend/src/lib/shell.ts` SHALL expose an additive IPC channel `host-identity:set` (`runkitShell.hostIdentity.set({ displayName: string, hasInstanceName?: boolean })`), keeping `canonical-url:set` backward-compatible. Main SHALL validate `isHostsSender(event)` and `displayName` (trimmed non-empty string ≤ 128 chars), resolve the sender's `hostId`, invoke `refreshCachedHostName(..., { forceInstanceName: hasInstanceName })`, and on `changed === true` call `rebuildMenu()`, `notifyServersChanged()`, and `notifyHostsChanged()`. `ShellCanonicalUrlReporter` (`app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx`) SHALL observe `useOptionalInstanceName()` and call `setShellHostIdentity` whenever the resolved display name (`instanceName || shortHostLabel(hostname)`) resolves or changes.

- **GIVEN** a remote host whose `instance_name` or OS hostname changes while viewed in Desktop Shell
- **WHEN** `ShellCanonicalUrlReporter` observes the updated `displayName`
- **THEN** it invokes `setShellHostIdentity` once per distinct value
- **AND** Desktop Shell updates `hosts.yaml` and `hosts.json`, rebuilds the menu, and notifies open views

### Backend CLI: `xk doctor` Agent Hooks Drift Warning

#### R8: `xk doctor` Warns When Installed Events-Capable Agent CLIs Lack Hooks
In `app/backend/cmd/xk/doctor.go`, `agentHooksCheck` SHALL consult an injectable seam `installedEventCLIsFn` (defaulting to `gigfacts.Read(ctx)`, collecting sorted CLI names where `cli.Installed` is true and the CLI defines events support via `cli.Events`). Whenever `gig` is present/valid and one or more installed events-capable CLIs are absent from the installed-hooks set (and not already warned via `!row.Present`), `agentHooksCheck` SHALL keep `check.OK = true` (preserving exit code `0` for optional hooks) and set `check.Warn = true` (`[WARN]`), noting the count, uncovered CLI list, and ``run `xk agent setup` ``. If `installedEventCLIsFn` returns an error or empty slice, `agentHooksCheck` SHALL degrade cleanly to the existing `[ OK ]` note.

- **GIVEN** a host with `pi` and `claude` installed on `PATH` (`gigfacts.Read` reports `Installed: true` with events) and `gig events status` returns `[]`
- **WHEN** `xk doctor` runs
- **THEN** the `agent hooks` row prints `[WARN]` (`OK: true, Warn: true`) naming `claude, pi` and `xk agent setup`, and `xk doctor` exits `0`
- **AND** when 0 events-capable CLIs are installed and `gig events status` returns `[]`, `agent hooks` remains `[ OK ]` (`Warn: false`)

### Non-Goals

- **`shll update` unconditional agent-setup refresh** — lives in the separate `shllai/shll-cli` repository (`src/cmd/shll/update.go`) and is out of scope for this change.

### Design Decisions

#### Single `MCP endpoint` under `Connections` with Tailscale URL folded into the status card
**Decision**: Remove `Canonical URL` and `MCP endpoint` rows from `SettingsRemoteThisHost`, render the verified URL + Copy inside `TailscaleProgressStrip`, and keep one `MCP endpoint` row under `Connections` that prefers `${status.canonicalUrl}/mcp`.
**Why**: Eliminates the exact duplicate `MCP endpoint` row on remote hosts and reduces 4× URL repetition to a single canonical display in the Tailscale card plus the MCP URL under `Connections`.
**Rejected**: Keeping separate local and remote MCP rows labeled differently (confusing on remote hosts where origin and canonical URL are identical).
*Introduced by*: 261219-pfxg-settings-hosts-cleanup-sync

#### Explicit `Change…` confirmation under `Advanced Tailscale` + `tailscale:expect-rename` IPC handoff
**Decision**: Relabel `tailscale.hostname` to `Tailnet node name`, move it into `▸ Advanced Tailscale` behind an explicit `Change… → Rename & reconnect` flow with non-`hk-` prefix warning, clear `HostnameSuffixed` during pending rename in `Manager.Rename`/`ApplyConfig`, and pre-register the expected origin with Desktop Shell via `tailscale:expect-rename`.
**Why**: Prevents users from confusing Tailnet node name with host display name, prevents accidental collisions with system `tailscaled`, eliminates the false-positive suffix warning flash, and prevents Desktop Shell views from stranding on the torn-down TLS listener.
**Rejected**: Leaving `tailscale.hostname` as an `onBlur` input at the top of `This host` (caused accidental renames, collisions, and broken sessions).
*Introduced by*: 261219-pfxg-settings-hosts-cleanup-sync

#### `HostEntry.nameOverride` + live `host-identity:set` reporter
**Decision**: Derive peer names from `ping.instanceName || shortHostLabel(ping.hostname)` in both `hosts:check` and live `host-identity:set` IPC, gated by `!entry.nameOverride` (with `instance_name` always winning when explicitly set).
**Why**: Fixes stale EC2 `ip-10-xx-xx-xx` names after OS hostname changes and aligns Desktop Shell with Go's `hosts.DeriveName` while still honoring explicit local aliases typed during offline/manual add.
**Rejected**: Only updating when `host.name === host.url` (permanently stranded renamed hosts on their boot hostname).
*Introduced by*: 261219-pfxg-settings-hosts-cleanup-sync

## Tasks

### Phase 1: Backend — Tailnet Rename & Doctor Warning

- [x] T001 [P] Fix premature `HostnameSuffixed` in `Manager.Rename` and `Manager.ApplyConfig` (`app/backend/internal/tailnet/manager.go`) and add unit tests in `app/backend/internal/tailnet/manager_test.go` <!-- R3 -->
- [x] T002 [P] Add uncovered installed-CLI `[WARN]` detection via `installedEventCLIsFn` / `gigfacts.Read` in `agentHooksCheck` (`app/backend/cmd/xk/doctor.go`) and add unit tests in `app/backend/cmd/xk/doctor_agent_hooks_test.go` <!-- R8 -->

### Phase 2: Desktop Shell — `nameOverride`, `host-identity:set` & `tailscale:expect-rename`

- [x] T003 Add optional `nameOverride?: boolean` to `HostEntry` and update `parseHostList`, `addHost`, `setHostName`, and `refreshCachedHostName` (`forceInstanceName` option) in `app/desktop/src/hosts.ts` with unit tests in `app/desktop/src/hosts.test.ts` <!-- R6 -->
- [x] T004 Wire `nameOverride` in `hosts:add` / `welcome:add-host`, fix `hosts:check` name derivation (`ping.instanceName || shortHostLabel(ping.hostname)`), and add `host-identity:set` + `tailscale:expect-rename` bounded handoff poller in `app/desktop/src/preload.ts` and `app/desktop/src/main.ts` (plus unit tests for pure handoff/validation helpers) <!-- R5, R6, R7 -->

### Phase 3: Frontend — Bridge Wrappers, Identity Reporter & `Settings > Hosts` Redesign

- [x] T005 [P] Add `setShellHostIdentity` and `expectShellTailscaleRename` bridge wrappers in `app/frontend/src/lib/shell.ts` with unit tests in `app/frontend/src/lib/shell.test.ts` <!-- R5, R7 -->
- [x] T006 Extend `ShellCanonicalUrlReporter` (`app/frontend/src/components/desktop-shell/canonical-url-reporter.tsx`) to report live resolved display name (`instanceName || shortHostLabel(hostname)`) via `setShellHostIdentity`, with unit tests in `app/frontend/src/components/desktop-shell/canonical-url-reporter.test.tsx` <!-- R7 -->
- [x] T007 Redesign `SettingsRemoteThisHost`, `SettingsRemotePanel`, and `SettingsRemoteOtherHosts` (`app/frontend/src/components/settings-remote-this-host.tsx`, `settings-remote-panel.tsx`, `settings-remote-other-hosts.tsx`): deduplicate `MCP endpoint` into `Connections` with `scope="host"`, fold `Canonical URL` + Copy + suffix notice into `TailscaleProgressStrip`, hide Tailscale sub-rows when off, collapse `Peer hosts` behind a disclosure, add Option A `Rename` header shortcut, and move `Tailnet node name` inside `Advanced Tailscale` with explicit `Change… → Rename & reconnect`, `hk-` prefix warning, and `expectShellTailscaleRename` handoff <!-- R1, R2, R4, R5 -->
- [x] T008 Update and expand frontend unit tests (`app/frontend/src/components/settings-remote-panel.test.tsx`, `app/frontend/src/components/settings-dialog.test.tsx`) and affected Playwright e2e specs (`app/frontend/tests/e2e/`, `app/desktop/tests/e2e/`) with Test Intent Comments per Constitution <!-- R1, R2, R4, R5, R6, R7 -->

### Phase 4: Docs, Verification & PR Evidence Prep

- [x] T009 [P] Add Wiki index entry for `docs/wiki/settings-hosts-polish-studies.html` in `docs/specs/index.md` <!-- R1 -->
- [x] T010 Run full verification gates (`just lint`, `just test-backend`, `just test-frontend`, `app/desktop` compile + `node --test`, `just test-e2e`, `just build`) and author demo specs for PR evidence (`app/frontend/tests/demo/`, `app/desktop/tests/demo/`, `app/backend/tests/demo/`) <!-- R1, R2, R3, R4, R5, R6, R7, R8 -->

## Execution Order

- T001 and T002 are independent backend tasks and can run in parallel.
- T003 blocks T004 (`hosts.ts` store changes precede `main.ts` / `preload.ts` IPC handlers).
- T005 blocks T006 and T007 (`shell.ts` wrappers precede reporter and settings UI).
- T007 blocks T008 (UI tests and e2e specs follow component implementation).
- T010 runs last after all implementation and tests are in place.

## Acceptance

### Functional Completeness

- [x] A-001 R1: `Settings → Hosts` renders exactly one `MCP endpoint` row (under `Connections`, `scope="host"`, preferring `${status.canonicalUrl}/mcp`) and folds `Canonical URL` + Copy into `TailscaleProgressStrip` with no standalone `Canonical URL` or duplicate `remote-mcp-endpoint` row
- [x] A-002 R2: When Built-in Tailscale is off (`state === "off"`), `Access control` and `Advanced Tailscale` are hidden; on remote hosts in Desktop Shell, `Peer hosts on <host>` renders collapsed by default and expands on click; `This host` header carries a `Rename` button opening the `THIS HOST` card `Edit` dialog
- [x] A-003 R3: `Manager.Rename` and `Manager.ApplyConfig` clear `HostnameSuffixed` while a hostname change is pending and never flash `HostnameSuffixed: true` before control-plane evaluation
- [x] A-004 R4: `Tailnet node name` lives inside `▸ Advanced Tailscale`, requires explicit `Change… → Rename & reconnect` confirmation (no `onBlur` commit), displays an inline `hk-` prefix collision warning for non-`hk-` drafts, and invokes `expectShellTailscaleRename` before `postTailscaleRename` in Desktop Shell
- [x] A-005 R5: `runkitShell.tailscale.expectRename` (`tailscale:expect-rename`) validates strict `https://*.ts.net` origin, runs a bounded 30 s per-host poller, migrates `hosts.yaml` + `hosts.json` via `migrateHostUrl`, and reloads live views onto the new origin
- [x] A-006 R6: `HostEntry.nameOverride` is preserved in `hosts.json` v1; `hosts:check` derives `ping.instanceName || shortHostLabel(ping.hostname)` and refreshes auto-derived cached names (fixing stale `ip-10-xx-xx-xx`) while preserving explicit manual local aliases when `instanceName` is absent
- [x] A-007 R7: `host-identity:set` IPC + `ShellCanonicalUrlReporter` live-sync the active host's resolved display name from SPA to Desktop Shell (`hosts.yaml`, `hosts.json`, menu, views)
- [x] A-008 R8: `xk doctor` `agent hooks` row emits `[WARN]` (`OK: true, Warn: true`) naming uncovered installed events-capable CLIs and `xk agent setup` while exiting `0`

### Behavioral Correctness

- [x] A-009 R3: Post-rename control-plane evaluation still sets `HostnameSuffixed: true` when Tailscale assigns a suffixed hostname (e.g., `aws-02-1` for desired `aws-02`), surfaced in both `TailscaleProgressStrip` and `Tailnet node name`
- [x] A-010 R6: `hosts:check` and `host-identity:set` always refresh cached name when the host explicitly sets `instance_name` (subject to collision avoidance), and never oscillate with `hosts.yaml` slug sanitization

### Removal Verification

- [x] A-011 R1: No `remote-mcp-endpoint` row or standalone `Canonical URL` `PreferenceRow` remains in `SettingsRemoteThisHost`, and no silent `onBlur` `useTextSettingDraft` remains on `TailscaleHostnameRow`

### Scenario Coverage

- [x] A-012 R1: Unit and e2e tests cover `Settings → Hosts` with Tailscale ready, off, and suffixed, verifying single `MCP endpoint`, collapsed peers disclosure, and Option A `Rename` shortcut
- [x] A-013 R4: Unit tests cover `Tailnet node name` blur-does-not-commit, non-`hk-` prefix warning, and `Rename & reconnect` invoking `expectShellTailscaleRename` prior to `postTailscaleRename`
- [x] A-014 R6: Desktop `node --test` suite covers `nameOverride` persistence, auto-derived `ip-10-xx-xx-xx → aws-02` refresh, manual alias preservation, and `forceInstanceName` override
- [x] A-015 R8: `doctor_agent_hooks_test.go` covers 0-hooks + installed CLIs (`Warn: true`), partial-hooks + newly installed CLI (`Warn: true`), 0-hooks + 0 installed CLIs (`Warn: false`), and all-covered (`Warn: false`)

### Edge Cases & Error Handling

- [x] A-016 R5: `tailscale:expect-rename` rejects non-`https://*.ts.net` origins and unauthorized senders, cancels prior in-flight watchers for the same `hostId`, stops cleanly on timeout/host-removal/quit without leaking timers, and degrades gracefully in browser / older shells
- [x] A-017 R8: `agentHooksCheck` degrades cleanly to `[ OK ]` when `installedEventCLIsFn` returns an error, without failing `xk doctor`

### Code Quality

- [x] A-018 Pattern consistency: New Go, frontend, and desktop code follows surrounding naming, IPC validation, and test conventions (`just lint`, `tsc --noEmit`, `app/desktop` compile all clean)
- [x] A-019 No unnecessary duplication: Reuses `gigfacts.Read`, `migrateHostUrl`, `refreshCachedHostName`, `shortHostLabel`, `isTsnetOrigin`, and `CopyValueButton`
- [x] A-020 Subprocess & IPC security: No shell string execution in Go (`exec.CommandContext` only); all new Desktop Shell IPC channels gate on `isHostsSender` and strictly validate input types, lengths, and origins
- [x] A-021 Test intent comments: Every added or modified Playwright e2e `test()` carries a valid `Proves:` + `Steps:` JSDoc block per Constitution § Test Intent Comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- None — this change adds new functionality and refactors `Settings → Hosts` without making existing code redundant.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Preserve `data-testid="remote-canonical-url"` on the `<code>` element folded into `TailscaleProgressStrip` | Minimizes selector churn while removing the standalone `Canonical URL` row | S:85 R:95 A:95 D:90 |
| 2 | Certain | Use `cli.Installed && (len(cli.Events.Moments) > 0 || cli.Events.Path != "")` (inspecting exact `gigfacts.Events` fields in `app/backend/internal/gigfacts/gigfacts.go`) to identify installed events-capable CLIs without hardcoding CLI names | Enforces Constitution III (Wrap, Don't Reinvent — gig owns agent CLI facts) | S:85 R:95 A:95 D:90 |
| 3 | Confident | Poll `expectedOrigin/api/health` every 1500 ms for up to 30 s in `tailscale:expect-rename` | Balances responsive reconnect (typical ACME/tsnet switch is 3–12 s) against bounded background load and clean timeout | S:75 R:90 A:85 D:80 |
| 4 | Confident | Keep `canonical-url:set` IPC channel alongside new `host-identity:set` channel | Preserves backward compatibility between newer shells and older SPAs (and vice versa) | S:85 R:95 A:95 D:90 |

4 assumptions (2 certain, 2 confident, 0 tentative).
