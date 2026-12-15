# Plan: Settings → Hosts, Self-Owned Host Identity, and Titlebar Popover Retirement

**Change**: 261215-eq86-settings-hosts-self-owned-identity
**Intake**: `intake.md`

## Requirements

### Settings Navigation & Address Compatibility

#### R1: Rename Settings Remote Tab to Hosts with Legacy Alias Compatibility
The Settings navigation SHALL replace the `"Remote"` tab with `"Hosts"` (`SETTINGS_TABS` uses `"hosts"` in place of `"remote"`), and `parseSettingsAddress` MUST preserve backwards compatibility by remapping legacy `"remote"` (and `"remote/other-hosts"`, `"remote/this-host"`, `"remote/mcp"`, `"remote/openai-mcp"`), `"general/ssh-host"`, and `"general/instance-name"` addresses to their new `tab: "hosts"` equivalents.

- **GIVEN** a user opens Settings from the UI or navigates to `/?settings=hosts`
- **WHEN** the Settings overlay renders
- **THEN** the left navigation rail displays `"Hosts"` (not `"Remote"`) and selects the Hosts panel
- **GIVEN** a legacy bookmark, link, or older desktop shell opens `/?settings=remote` or `/?settings=remote/other-hosts` or `/?settings=general/ssh-host`
- **WHEN** `parseSettingsAddress` parses the search parameter
- **THEN** it resolves to `tab: "hosts"` with the corresponding updated section anchor (`"list"`, `"this-host"`, `"ssh-host"`, `"mcp"`, `"openai-mcp"`)

### Settings → General Cleanup

#### R2: Remove Identity Section from General and Relocate SSH Host
`GeneralPanel` SHALL remove its `Identity` topic (`Instance name` and `SSH host` inputs) and retain `Daemon` (autostart), `Behaviour` (Auto-name tabs, PR watch, Easter eggs, Anonymous usage telemetry, What's new), and `Notifications`. The `SSH host` (`ssh_host`) setting MUST move to the **last** row inside `Hosts → This host`, anchored at `SETTINGS_PLACES.sshHost` (`{ tab: "hosts", section: "ssh-host" }`).

- **GIVEN** the user opens `Settings → General`
- **WHEN** the General panel renders
- **THEN** neither `Instance name` nor `SSH host` appears in General, while `Daemon`, `Behaviour`, and `Notifications` remain present
- **GIVEN** the user triggers an editor SSH-host deep link (e.g., from `OpenButton` → `SETTINGS_PLACES.sshHost`)
- **WHEN** Settings opens
- **THEN** it navigates to `Settings → Hosts` and scrolls to the `SSH host` row at the bottom of `This host`

### Settings → Hosts Layout & Full Host Directory

#### R3: Hosts Tab Section Order and Friendly This-Host Header
The `Settings → Hosts` panel MUST render its three topics in this exact order:
1. **`Hosts in this app`** (desktop shell, app-scoped hexagon rail) / **`Hosts`** (browser, host-scoped purple rail), anchored at `SETTINGS_PLACES.hostsList` (`hosts/list`).
2. **`This host (<displayName>)`** (host-scoped purple rail), anchored at `SETTINGS_PLACES.hostsThisHost` (`hosts/this-host`), displaying the friendly display name (`instanceName || hostName`) in the heading, with raw hostname/FQDN shown as subtle secondary text when different, and `SSH host` placed as the last row after `Advanced` and `Peers on <displayName>`.
3. **`Connections`** (`MCP endpoint` + collapsible `ChatGPT connector`).

- **GIVEN** a user opens `Settings → Hosts` in desktop shell or browser
- **WHEN** the panel renders
- **THEN** the host directory appears first, `This host (<displayName>)` appears second with `SSH host` as its final row, and `Connections` appears third

#### R4: Show Self in Hosts List with Inline Color Picker and Row Actions
The hosts directory MUST include **all** registered hosts **including self**:
- In **desktop shell**, `SettingsRemotePanel` MUST NOT filter out `isSelfHost(s)`; the active host row MUST carry a `THIS HOST` badge and subtle accent-tinted highlight.
- In **browser mode**, a leading `self` row (`isSelf: true`, current origin, `displayName`, current `instance_color`, reachable) MUST appear above the `hosts.yaml` peer rows.
- On the **self row**, clicking the color square MUST toggle a compact inline `HostSwatchPopover` anchored to that square, allowing immediate `instance_color` selection; `Edit` MUST open the Edit dialog for self; `Copy` copies the URL; `Remove` is shown in desktop shell (with inline confirmation, switching away on confirm) and omitted in browser mode; `Switch to Host` MUST NOT appear on self.
- On **non-self rows**, the color square MUST be display-only; `Switch to Host` MUST replace `Configure host` (switching directly to that host in shell via `switchShellHostEntry`/`switchShellServer`, or opening its root origin URL in browser); `Edit URL` MUST replace name editing; `Copy`, `Remove`, and canonical-URL drift banners MUST remain functional.

- **GIVEN** a user opens `Settings → Hosts` while viewing host `ws-02` in the desktop shell
- **WHEN** the `Hosts in this app` list renders
- **THEN** `ws-02` appears in the list badged `THIS HOST` with a clickable color square, `Edit`, `Copy`, and `Remove` (no `Switch to Host`), while every other registered host displays `Switch to Host`, `Edit URL`, `Copy`, and `Remove`
- **GIVEN** the user clicks the color square on the `THIS HOST` row
- **WHEN** the inline `HostSwatchPopover` opens and the user picks a color
- **THEN** `instance_color` updates immediately via `useInstanceAccent().setColor`

### Self-Owned Host Identity (`instance_name`) & Peer Sync

#### R5: Self-Owned Name Editing and Read-Only Peer Name
Only the active (**self**) host SHALL own and allow editing its `instance_name`:
- Editing the **self** row MUST allow editing **Host name** (persisting `instance_name` via `setInstanceName` to `config.yaml`, and in desktop shell immediately syncing the shell registration label via `renameShellHost` so the titlebar nameplate and `hosts.json`/`hosts.yaml` update at once) and **URL** (editable in desktop shell via `setShellHostUrl`; disabled/read-only with current-origin note in browser mode).
- Editing a **non-self** row (`Edit URL`) MUST display **Host name** as read-only (`disabled`) with guidance that the remote host owns its name, and allow editing **URL** only (in shell via `setShellHostEntryUrl` / `setShellHostUrl`; in browser via `updateHostUrl`).

- **GIVEN** the user clicks `Edit` on the `THIS HOST` row in desktop shell and saves a new name `"ws-02-gpu"`
- **WHEN** the form submits
- **THEN** `setInstanceName("ws-02-gpu")` persists `instance_name` to the host's `config.yaml` AND `renameShellHost` syncs the cached label in `hosts.json`/`hosts.yaml`
- **GIVEN** the user clicks `Edit URL` on a non-self host row
- **WHEN** the Edit modal opens
- **THEN** the Host name field is disabled with ownership guidance and only the URL field is editable

#### R6: Automatic Cached Name Refresh from `/api/health` (Go Backend & Desktop Shell)
Other hosts SHALL treat stored `name` entries in `hosts.yaml` and `hosts.json` as a cached copy of each host's self-owned `instance_name` (or short hostname fallback) for offline display and `xk --host <name>` lookup, and MUST refresh that cached name automatically on reachability probes when unambiguous (no name collision):
- **Go backend (`app/backend/internal/hosts/`)**: `CheckAndAutoSwitch` MUST refresh a reachable entry's stored `name` in `hosts.yaml` when `DeriveName(info)` produces a valid name differing from the stored name and no other entry in `hosts.yaml` already uses that name (on collision, keep the existing stored name untouched).
- **Desktop shell (`app/desktop/src/main.ts` & `hosts.ts`)**: `hosts:check` MUST refresh a reachable host's cached `name` in `hosts.json` (and synced `hosts.yaml`) when `ping.instanceName || ping.hostname` produces a changed name (preserving uniqueness on collision).

- **GIVEN** peer host `B` is registered in `hosts.yaml` as `"old-name"` and `B`'s `/api/health` now returns `instanceName: "new-name"` with no colliding entry named `"new-name"`
- **WHEN** `CheckAndAutoSwitch` (Go) or `hosts:check` (Desktop Shell) probes `B`
- **THEN** `B`'s cached `name` updates atomically to `"new-name"` while preserving its URL, `canonical_url`, and list order
- **GIVEN** another host in `hosts.yaml` is already named `"new-name"`
- **WHEN** the probe runs
- **THEN** no entry is overwritten or corrupted and `"old-name"` is preserved

### Titlebar Strip, HostMenu, and Command Palette

#### R7: Retire HostActionsPopover and Make Active Titlebar Square a No-Op
`HostActionsPopover` (`app/frontend/src/components/desktop-shell/host-actions-popover.tsx`) MUST be retired and deleted. Clicking the active host square in `HostSquares` MUST be a **no-op** (background squares still switch hosts; drag and keyboard reorder and hover nameplate preview remain intact). `HostSwatchPopover` MUST remain available for `Settings → Hosts` and `SwatchPopover`.

- **GIVEN** the desktop shell titlebar displays host squares with host `A` active
- **WHEN** the user clicks host `A`'s square (or presses Enter/Space on it)
- **THEN** no popover opens and no navigation occurs
- **WHEN** the user clicks background host `B`'s square
- **THEN** the shell switches to host `B` as before

#### R8: HostMenu Unified Add Routing and Self-Owned Row Edit
In `HostMenu` (`app/frontend/src/components/desktop-shell/host-menu.tsx`):
- Clicking `+ Add Host…` MUST close the menu and open `Settings → Hosts` with the Add host form expanded (`openSettings(SETTINGS_PLACES.addHost)`), instead of mounting the legacy bare URL-only `HostFormDialog`.
- Row hover Edit in `HostMenu` MUST follow R5 (editing self updates `instance_name` + shell label + URL; editing non-self edits URL only with name read-only).

- **GIVEN** the user opens `HostMenu` from the `+` button in the titlebar and clicks `+ Add Host…`
- **WHEN** the action runs
- **THEN** the menu closes, `Settings → Hosts` opens, and the inline `+ Add host` form (with `/api/health` probe preview) is immediately open

#### R9: Command Palette Host & Settings Actions
Update `app/frontend/src/lib/palette/remote.ts` and `app/frontend/src/hooks/use-global-palette-actions.ts`:
- Replace `Settings: Remote` with `Settings: Hosts` (`id: "settings-hosts"`, opening `SETTINGS_PLACES.hosts`).
- Route `Host: Change Color…` to `openSettings(SETTINGS_PLACES.hostColor)` (`Settings → Appearance → Host color`).
- Route `Host: Edit…` and `Host: Remove…` to `openSettings(SETTINGS_PLACES.hostsList)` (`Settings → Hosts`).
- Remove the retired `HOST_ACTIONS_OPEN_EVENT`, `HOST_EDIT_OPEN_EVENT`, and `HOST_REMOVE_OPEN_EVENT` document custom events from `shell-strip.ts` and `shell-hosts-context.tsx`.

- **GIVEN** a user opens the Command Palette (`Cmd+K`)
- **WHEN** they select `Settings: Hosts`, `Host: Change Color…`, `Host: Edit…`, or `Host: Remove…`
- **THEN** each command opens the corresponding canonical Settings destination (`Hosts`, `Appearance → Host color`, or `Hosts → list`) without dispatching retired popover events

### Design Decisions

#### Self-owned `instance_name` with cached peer copies
**Decision**: Only a host itself edits its `instance_name` (`config.yaml`); other hosts only edit a peer's URL and cache the peer's `name` in `hosts.yaml`/`hosts.json` from `/api/health`, refreshing it automatically on probe when collision-free.
**Why**: Eliminates the split-brain between daemon `instance_name` and local registration labels, mirrors the existing self-owned `instance_color` model, and keeps offline titlebar rendering and instant `xk --host <name>` CLI resolution fast with zero extra network calls.
**Rejected**: Letting every client maintain its own local alias override for every remote host (creates drift and two competing "Name" settings in the UI); removing `name` from `hosts.yaml` entirely (would break `xk --host <name>` and offline display).
*Introduced by*: 261215-eq86-settings-hosts-self-owned-identity

#### Retire `HostActionsPopover` and make Settings → Hosts the single canonical host manager
**Decision**: Delete `HostActionsPopover`, make clicking the active host square in the titlebar a no-op, route `HostMenu`'s `+ Add Host…` and palette host actions into Settings, and expose self + inline `HostSwatchPopover` + unified `Edit` directly in `Settings → Hosts`.
**Why**: Restores Constitution Principle IV (single canonical Settings surface) and eliminates the inverted authority where transient top-bar popovers could perform edits Settings could not.
**Rejected**: Keeping `HostActionsPopover` alongside full CRUD in Settings (duplicates UI and leaves split-brain entry points); moving `This host` networking into `General` (breaks the `Link new host` ↔ `Built-in Tailscale` co-location and bloats `General`).
*Introduced by*: 261215-eq86-settings-hosts-self-owned-identity

### Deprecated Requirements

#### Active-square `HostActionsPopover` on Desktop Shell Titlebar
**Reason**: Superseded by full host CRUD (including self and inline `HostSwatchPopover`) inside `Settings → Hosts` and full host color / strip appearance inside `Settings → Appearance`.
**Migration**: Click `Settings → Hosts` (or run `Host: Change Color…` / `Host: Edit…` / `Host: Remove…` from the Command Palette).

#### `Settings → General → Identity` (`Instance name` and `SSH host`)
**Reason**: Unified into `Settings → Hosts`: `Instance name` is now edited via `Edit` on the `THIS HOST` row, and `SSH host` sits last under `Hosts → This host`.
**Migration**: Legacy addresses `general/instance-name` and `general/ssh-host` redirect automatically to `hosts/list` and `hosts/ssh-host`.

## Tasks

### Phase 1: Setup & Address / Store Contracts

- [x] T001 Update `app/frontend/src/lib/settings-address.ts` and `app/frontend/src/lib/settings-address.test.ts` to rename tab `"remote"` → `"hosts"`, add `hosts`, `hostsList`, `addHost`, `hostsThisHost`, move `sshHost` under `hosts`, remove `instanceName`, and map legacy `"remote*"`, `"general/ssh-host"`, `"general/instance-name"` addresses cleanly <!-- R1 -->
- [x] T002 [P] Update `app/backend/internal/hosts/store.go`, `app/backend/internal/hosts/probe.go`, and their unit tests (`store_test.go`, `probe_test.go`) so `CheckAndAutoSwitch` refreshes cached peer `name` in `hosts.yaml` from `/api/health` (`DeriveName`) when changed and collision-free <!-- R6 -->
- [x] T003 [P] Update `app/desktop/src/hosts.ts`, `app/desktop/src/main.ts`, and `app/desktop/src/hosts.test.ts` to target `{ settingsTab: "hosts" }` in `hosts:configure` and refresh cached host `name` from `ping.instanceName || ping.hostname` during `hosts:check` (preserving uniqueness on collision) <!-- R1, R6 -->

### Phase 2: Core Frontend Settings & Host Edit Flows

- [x] T004 Update `app/frontend/src/components/settings-dialog.tsx` to rename the tab label to `"Hosts"`, remove the `Identity` topic (`Instance name` + `SSH host`) from `GeneralPanel`, and pass the active Settings address into `SettingsRemotePanel` so `SETTINGS_PLACES.addHost` auto-expands the Add form <!-- R1, R2, R8 -->
- [x] T005 Update `app/frontend/src/components/host-form-dialog.tsx`, `app/frontend/src/components/host-form-dialog.test.tsx`, and `app/frontend/src/components/desktop-shell/use-host-edit-remove.tsx` to support self-owned name editing (`nameEditable` / `urlEditable` flags, read-only name guidance for non-self hosts, and self-rename persisting `instance_name` via `setInstanceName` alongside `renameShellHost` in desktop shell) <!-- R5 -->
- [x] T006 Update `app/frontend/src/components/settings-remote-this-host.tsx` to display friendly `displayName` in the `This host (<displayName>)` heading (with raw FQDN secondary when different) and render the relocated `SSH host` (`ssh_host`, anchored at `SETTINGS_PLACES.sshHost`) as the final row <!-- R2, R3 -->
- [x] T007 Update `app/frontend/src/components/settings-remote-panel.tsx` and `app/frontend/src/components/settings-remote-other-hosts.tsx` to: (a) place `Hosts in this app` / `Hosts` first, `This host` second, `Connections` third; (b) include the `self` row in both desktop shell and browser mode with a `THIS HOST` badge; (c) make the self color square toggle an inline `HostSwatchPopover`; (d) replace `Configure host` with `Switch to Host` on non-self rows; (e) wire `Edit` (self) and `Edit URL` (non-self) dialogs and self-removal; and (f) auto-open `+ Add host` when arriving at `SETTINGS_PLACES.addHost` <!-- R3, R4, R5, R8 -->

### Phase 3: Titlebar Strip Retirement, HostMenu, & Command Palette

- [x] T008 Retire `HostActionsPopover`: delete `app/frontend/src/components/desktop-shell/host-actions-popover.tsx` and `host-actions-popover.test.tsx`; update `app/frontend/src/components/desktop-shell/host-squares.tsx`, `shell-hosts-context.tsx`, `titlebar-strip.tsx`, and `app/frontend/src/lib/shell-strip.ts` so clicking the active host square is a no-op and retired `HOST_ACTIONS_OPEN_EVENT` / `HOST_EDIT_OPEN_EVENT` / `HOST_REMOVE_OPEN_EVENT` seams are removed <!-- R7 -->
- [x] T009 Update `app/frontend/src/components/desktop-shell/host-menu.tsx` so `+ Add Host…` closes the menu and navigates to `SETTINGS_PLACES.addHost`, and row hover Edit follows R5 (self edits name + URL; non-self edits URL only) <!-- R5, R8 -->
- [x] T010 Update `app/frontend/src/lib/palette/remote.ts`, `app/frontend/src/lib/palette/remote.test.ts`, `app/frontend/src/hooks/use-global-palette-actions.ts`, and `app/frontend/src/hooks/use-global-palette-actions.test.tsx` to rename `Settings: Remote` → `Settings: Hosts` and route `Host: Change Color…`, `Host: Edit…`, and `Host: Remove…` directly to canonical Settings destinations <!-- R9 -->

### Phase 4: Tests, Demos, & Docs Verification

- [x] T011 Update unit tests (`settings-dialog.test.tsx`, `settings-remote-panel.test.tsx`, `titlebar-strip.test.tsx`, `settings-deep-link-controls.test.tsx`) and Playwright e2e / demo specs (`app/frontend/tests/e2e/settings-dialog.spec.ts`, `settings-remote.spec.ts`, `settings-remote-ssh.spec.ts`, `openai-mcp.spec.ts`, `app/desktop/tests/e2e/hosts-yaml-sync.spec.ts`, `ssh-tailscale-handoff.spec.ts`, and affected demo specs including retiring/updating `host-square-actions.demo.ts`); add `docs/wiki/settings-hosts-studies.html` to `docs/specs/index.md`; run full verification (`just lint`, `just test-backend`, `just test-frontend`, `tsc --noEmit`, targeted Playwright e2e) <!-- R1, R2, R3, R4, R5, R6, R7, R8, R9 -->

## Execution Order

- T001 blocks T004, T006, T007, T009, T010 (shared `SETTINGS_PLACES` contract).
- T005 blocks T007 and T009 (shared self-owned Edit modal props & `useHostEditRemove`).
- T002 and T003 are independent of frontend tasks and can run in parallel with T001/T004–T010.
- T011 runs after T001–T010 complete.

## Acceptance

### Functional Completeness

- [x] A-001 R1: Settings navigation shows `"Hosts"` instead of `"Remote"`, `SETTINGS_TABS` uses `"hosts"`, and `parseSettingsAddress` remaps legacy `"remote*"`, `"general/ssh-host"`, and `"general/instance-name"` addresses to their `tab: "hosts"` equivalents
- [x] A-002 R2: `GeneralPanel` contains no `Identity` section (`Instance name` / `SSH host`), retains `Daemon`, `Behaviour`, and `Notifications`, and `SSH host` appears as the last setting inside `Hosts → This host`
- [x] A-003 R3: `Settings → Hosts` renders topics in exact order: `Hosts in this app` / `Hosts` first, `This host (<displayName>)` second (with friendly display name in heading and `SSH host` last), and `Connections` third
- [x] A-004 R4: Both desktop shell and browser modes show the `self` row badged `THIS HOST` inside the hosts list; clicking self's color square toggles an inline `HostSwatchPopover`; non-self rows render `Switch to Host`, `Edit URL`, `Copy`, and `Remove`; self renders `Edit`, `Copy`, and (in shell) `Remove` without `Switch to Host`
- [x] A-005 R5: Editing self updates `instance_name` (and syncs shell registration label + URL in shell, read-only URL in browser); editing a non-self host keeps Name read-only with ownership guidance and updates URL only
- [x] A-006 R6: `CheckAndAutoSwitch` (Go) and `hosts:check` (Desktop Shell) automatically refresh a reachable host's cached `name` from `/api/health` when changed and collision-free, preserving order and leaving collisions untouched
- [x] A-007 R7: `host-actions-popover.tsx` and its test are deleted; clicking the active square in `HostSquares` is a no-op; background square switching, hover preview, and drag/keyboard reordering still work
- [x] A-008 R8: Clicking `+ Add Host…` in `HostMenu` closes the menu and opens `Settings → Hosts` with the inline `+ Add host` form expanded; `HostMenu` row edit follows R5
- [x] A-009 R9: Command palette exposes `Settings: Hosts`, routes `Host: Change Color…` to `Appearance → Host color`, and routes `Host: Edit…` / `Host: Remove…` to `Settings → Hosts`

### Behavioral Correctness

- [x] A-010 R4: Switching hosts via `Switch to Host` in desktop shell switches directly to the target host (without forcing `?settings=remote`) and moves the `THIS HOST` badge cleanly without hiding any host from the app list
- [x] A-011 R1: `hosts:configure` in `app/desktop/src/main.ts` opens `{ settingsTab: "hosts" }` and legacy `?settings=remote` URLs still land on the Hosts tab

### Removal Verification

- [x] A-012 R7: Zero remaining imports or references to `HostActionsPopover`, `HOST_ACTIONS_OPEN_EVENT`, `HOST_EDIT_OPEN_EVENT`, or `HOST_REMOVE_OPEN_EVENT` in `app/frontend/src/`
- [x] A-013 R2: Zero remaining references to `SETTINGS_PLACES.instanceName` or the `General → Identity` section in `app/frontend/src/`

### Scenario Coverage

- [x] A-014 R6: Go unit tests verify `CheckAndAutoSwitch` refreshes cached peer `name` on unambiguous change and skips refresh on name collision; Desktop unit tests verify `hosts:check` name sync and `hosts:configure` tab target
- [x] A-015 R1, R2, R3, R4, R5, R7, R8, R9: Frontend unit tests and Playwright e2e specs cover the renamed `Hosts` tab, self row + inline color picker, self `Edit` vs non-self `Edit URL`, `Switch to Host`, `SSH host` relocation, active-square no-op, `HostMenu` `+ Add Host…` routing, and palette routing

### Edge Cases & Error Handling

- [x] A-016 R5: Editing self with an empty name clears `instance_name` (falls back to hostname) without leaving an invalid blank registration name in `hosts.json`/`hosts.yaml`; malformed URLs display inline validation errors without saving
- [x] A-017 R4: Removing the active (self) host in desktop shell requires inline confirmation and transitions cleanly away from the removed host without crashing

### Code Quality

- [x] A-018 Pattern consistency: All touched Go, TypeScript, and React files follow surrounding naming, `controlClass` / `PreferenceRow` / `ScopeRow` conventions, and pass `just lint`, `just test-backend`, `tsc --noEmit`, and `just test-frontend`
- [x] A-019 No unnecessary duplication: Reuses `HostSwatchPopover`, `HostFormDialog`, `useHostEditRemove`, `TextSetting`, and `SETTINGS_PLACES` rather than duplicating picker/modal/routing logic
- [x] A-020 Test intent comments: Every modified or added Playwright e2e `test()` carries accurate `Proves:` and `Steps:` JSDoc comments per Constitution § Test Intent Comments

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

- `app/frontend/src/components/host-form-dialog.tsx` (`AddModeProps` and `mode === "add"` branch, plus `describe("HostFormDialog — add mode", ...)` in `host-form-dialog.test.tsx`) — `HostMenu` was the sole production caller of `<HostFormDialog mode="add" />`; `+ Add Host…` now routes to `SETTINGS_PLACES.addHost` (inline `AddHostForm`), leaving add mode unused in production
- `app/frontend/src/lib/shell.ts:940-954` (`canConfigureShellHost`, `configureShellHost`) — `SettingsRemoteOtherHosts`'s retired `Configure host` button was the sole production caller; now replaced by `Switch to Host` (`switchShellHostEntry` / `switchShellServer`), leaving both frontend wrappers unused (the `hosts:configure` IPC in `app/desktop/src/main.ts` remains tested directly)

## Deferred Findings

- should-fix — `app/desktop/src/main.ts:3867-3879` & `app/desktop/src/hosts.ts:713-715` — `hosts:check` only falls back to `ping.hostname` when `host.name === host.url`, so clearing a peer's `instance_name` does not revert its cached name in Desktop Shell (unlike Go's `CheckAndAutoSwitch`); additionally, when `ping.hostname` is an FQDN (e.g. `loom2.local`), `refreshCachedHostName` passes the full string to `sanitizeYamlHostName` (`loom2-local`) instead of stripping to the first DNS label (`loom2`) as Go's `DeriveName` does, risking oscillation if both run against the same `hosts.yaml`
- should-fix — `app/frontend/src/components/settings-remote-panel.tsx:329,436` — Clearing self's `instance_color` to `null` falls back to the stale cached `s.accentColor` (`instanceAccentCtx?.color ?? s.accentColor`) in Desktop Shell instead of rendering cleared/none, and `onSelectSelfColor` does not call `registry.syncEntryValue?.("instance_color", color)` (so the All-settings tab retains the pre-clear fetched value on a clear)
- should-fix — `app/frontend/src/components/settings-remote-panel.test.tsx:1544-1595` — Add unit-test assertions covering (a) clearing self's name to `""` in Desktop Shell syncing `renameShellHost` to the hostname fallback (never `""`) and (b) inline-confirmed `Remove` on `self-host-row` in Desktop Shell invoking `hosts.remove`
- should-fix — `docs/specs/openai-mcp.md:42,90`, `docs/memory/hexokit/ui/visual-design.md:280`, `docs/memory/hexokit/api-and-sockets.md:228`, `app/desktop/src/main.ts:3683`, `app/desktop/src/preload.ts:40` — Residual references to `Settings → Remote` / `Other hosts` / `HostActionsPopover` outside the 5 memory files listed in `intake.md` (update during hydrate / docs cleanup)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Keep `settings-remote-panel.tsx`, `settings-remote-other-hosts.tsx`, and `settings-remote-this-host.tsx` filenames (or thin aliases) unless renaming is cleaner | Minimizes git churn across imports while exposing updated UI labels (`Hosts`), `SETTINGS_PLACES.hosts*`, and `data-testid`s cleanly | S:85 R:90 A:90 D:85 |
| 2 | Confident | When editing self's name to empty string in desktop shell, persist `instance_name: null` to `config.yaml` and sync the shell registration label to `hostname` | Prevents `hosts.yaml` / `hosts.json` from receiving an empty name while letting `instance_name` revert to the host's default hostname | S:85 R:90 A:90 D:85 |
| 3 | Confident | `HostMenu` hover Edit pencil on a non-self row opens `HostFormDialog` in URL-only mode (`nameEditable: false`), consistent with R5 | Keeps every UI edit surface enforcing the self-owned name rule without special-casing `HostMenu` | S:85 R:90 A:90 D:85 |

3 assumptions (1 certain, 2 confident, 0 tentative).
